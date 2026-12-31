// Package service is the use-case layer: one AI request end to end.
//
// Order of operations is the product's safety contract:
//  1. validate instance, tier, input size, content, rate limits;
//  2. exact-match cache for the same user's repeated question (free);
//  3. atomically reserve one credit — fail-closed, no credit means
//     the provider is never called;
//  4. call the provider (mock here; ai-gateway over NATS in production)
//     with the tier token ceilings and a timeout;
//  5. settle on success, refund on any failure. Both idempotent, so a
//     retry or redelivered update never double-charges.
package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/mrjvadi/products/ai-credit/internal/ai"
	"github.com/mrjvadi/products/ai-credit/internal/botpay"
	"github.com/mrjvadi/products/ai-credit/internal/ledger"
	"github.com/mrjvadi/products/ai-credit/internal/model"
	"github.com/mrjvadi/products/ai-credit/internal/natsbus"
	"github.com/mrjvadi/products/ai-credit/internal/ratelimit"
)

var (
	ErrTierUnavailable = errors.New("service: tier unavailable")
	ErrRateLimited     = errors.New("service: rate limited")
	ErrBusy            = errors.New("service: too many concurrent requests")
	ErrSubscription    = errors.New("service: subscription inactive")
	ErrUnknownInstance = errors.New("service: unknown instance")
)

// AskRequest is one end-user AI request.
type AskRequest struct {
	InstanceID string
	UserID     int64
	Tier       model.Tier
	Prompt     string
	// IdempotencyKey is instance-scoped by the ledger; callers pass
	// e.g. "upd:<telegram update_id>".
	IdempotencyKey string
}

// AskResult is the answer plus the remaining balance of that tier.
type AskResult struct {
	Text        string
	Tier        model.Tier
	BalanceLeft int
	Cached      bool
	Duplicate   bool // same idempotency key seen before; not re-charged
}

// Service wires the ledger, provider, bus and settings together.
// Settings are per instance; every operation is instance-scoped.
type Service struct {
	Ledger   *ledger.Ledger
	Provider ai.Provider
	Bus      natsbus.Bus   // may be nil in tests
	Botpay   botpay.Client // nil = fail-closed: no entitlement, no service
	Specs    map[model.Tier]model.TierSpec
	Limiter  *ratelimit.Limiter
	Timeout  time.Duration
	Now      func() time.Time

	mu        sync.Mutex
	settings  map[string]model.Settings
	history   map[string][]ai.Message // instance\x00user\x00tier
	cache     map[string]string       // instance\x00user\x00tier\x00hash -> answer
	langs     map[string]string       // instance\x00user -> lang
	reports   []Report
	creditReq map[string]bool // instance\x00user\x00day: owner already notified
}

// Report is a user report on an answer (metadata only, no answer text
// beyond what the reviewer needs is stored by the platform queue).
type Report struct {
	InstanceID string
	UserID     int64
	Tier       model.Tier
	At         time.Time
}

func New(l *ledger.Ledger, p ai.Provider) *Service {
	return &Service{
		Ledger:   l,
		Provider: p,
		Specs:    model.DefaultTierSpecs(),
		Limiter:  ratelimit.New(10, time.Minute, 3),
		Timeout:  60 * time.Second,
		Now:      time.Now,
		settings: map[string]model.Settings{},
		history:  map[string][]ai.Message{},
		cache:    map[string]string{},
		langs:    map[string]string{},
	}
}

func key(parts ...string) string {
	s := ""
	for i, p := range parts {
		if i > 0 {
			s += "\x00"
		}
		s += p
	}
	return s
}

// RegisterInstance installs (or replaces) one instance's settings.
func (s *Service) RegisterInstance(st model.Settings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings[st.InstanceID] = st
}

// Settings returns one instance's settings.
func (s *Service) Settings(instanceID string) (model.Settings, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.settings[instanceID]
	return st, ok
}

// UpdateSettings validates and stores panel edits for one instance.
// The instance id inside the payload can never redirect the edit to
// another instance: the path instance always wins.
func (s *Service) UpdateSettings(instanceID string, st model.Settings) error {
	if _, ok := s.Settings(instanceID); !ok {
		return ErrUnknownInstance
	}
	if st.DailyFreeQuota < 0 || st.DailyFreeQuota > 100 ||
		st.DailyUserCap < 0 || st.DailyUserCap > 10000 ||
		st.DailyCostCapMicroUSD < 0 {
		return fmt.Errorf("service: settings out of range")
	}
	for t, n := range st.MonthlyAllowance {
		if !t.Valid() || n < 0 || n > 1_000_000 {
			return fmt.Errorf("service: allowance out of range")
		}
	}
	st.InstanceID = instanceID
	s.RegisterInstance(st)
	return nil
}

// SetTierKillSwitch is the platform emergency stop for one tier,
// across all instances. Reserved credit is untouched; new requests
// on the tier are refused before reserving.
func (s *Service) SetTierKillSwitch(tier model.Tier, enabled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	spec := s.Specs[tier]
	spec.Enabled = enabled
	s.Specs[tier] = spec
}

// GrantMonthlyPool grants the rent-included allowance to the instance
// pool owner account (userID 0 = pool). Idempotent per period:
// granting the same period twice adds nothing.
func (s *Service) GrantMonthlyPool(instanceID, period string) error {
	st, ok := s.Settings(instanceID)
	if !ok {
		return ErrUnknownInstance
	}
	for tier, n := range st.MonthlyAllowance {
		s.Ledger.Grant(instanceID, 0, tier, n, model.SourceMonthlyPool,
			"monthly:"+period+":"+string(tier), time.Time{})
	}
	return nil
}

// EnsureDailyQuota grants today's free quota to a user if not yet
// granted today (idempotent per day). The quota expires at day end.
func (s *Service) EnsureDailyQuota(instanceID string, userID int64) {
	st, ok := s.Settings(instanceID)
	if !ok || st.DailyFreeQuota <= 0 {
		return
	}
	now := s.Now()
	day := now.Format("2006-01-02")
	end := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location())
	s.Ledger.Grant(instanceID, userID, model.TierChatLight, st.DailyFreeQuota,
		model.SourceDailyQuota, fmt.Sprintf("daily:%d:%s", userID, day), end)
}

// OwnerGrant moves credit from the instance pool to a user. It is a
// credit transfer inside the bot, never a money movement: the pool
// must actually hold the credit (fail-closed), and the grant is
// idempotent by ref.
func (s *Service) OwnerGrant(instanceID string, userID int64, tier model.Tier, amount int, ref string) error {
	if amount <= 0 {
		return fmt.Errorf("service: amount must be positive")
	}
	// Reserve from the pool account, then grant to the user. If the
	// pool is empty, Reserve fails and nothing is minted.
	resKey := "owner-grant:" + ref
	for i := 0; i < amount; i++ {
		_, err := s.Ledger.Reserve(ledger.ReserveRequest{
			InstanceID: instanceID, Key: fmt.Sprintf("%s:%d", resKey, i),
			UserID: 0, Tier: tier,
		})
		if err != nil {
			// Roll back the partial take so a failed grant is atomic.
			for j := 0; j < i; j++ {
				_ = s.Ledger.Refund(instanceID, fmt.Sprintf("%s:%d", resKey, j))
			}
			return err
		}
	}
	for i := 0; i < amount; i++ {
		_ = s.Ledger.Settle(instanceID, fmt.Sprintf("%s:%d", resKey, i), 0, "")
	}
	s.Ledger.Grant(instanceID, userID, tier, amount, model.SourceOwnerGrant,
		"grant:"+ref, time.Time{})
	return nil
}

// Balances returns a user's per-tier balance in one instance,
// after ensuring today's free quota exists.
func (s *Service) Balances(instanceID string, userID int64) map[model.Tier]int {
	s.EnsureDailyQuota(instanceID, userID)
	return s.Ledger.Balances(instanceID, userID)
}

// DailyFreeLeft estimates today's remaining free quota (light tier
// balance capped by the quota) for display.
func (s *Service) DailyFreeLeft(instanceID string, userID int64) int {
	st, ok := s.Settings(instanceID)
	if !ok {
		return 0
	}
	left := s.Balances(instanceID, userID)[model.TierChatLight]
	if left > st.DailyFreeQuota {
		left = st.DailyFreeQuota
	}
	return left
}

// Ask runs one AI request through the full reserve/settle contract.
func (s *Service) Ask(ctx context.Context, req AskRequest) (AskResult, error) {
	st, ok := s.Settings(req.InstanceID)
	if !ok {
		return AskResult{}, ErrUnknownInstance
	}
	spec, ok := s.Specs[req.Tier]
	if !ok || !spec.Enabled || !st.TierAllowed(req.Tier) {
		return AskResult{}, ErrTierUnavailable
	}
	if ai.EstimateTokens(req.Prompt) > spec.MaxInputTokens {
		return AskResult{}, ai.ErrTooLong
	}
	if err := ai.FilterInput(req.Prompt); err != nil {
		s.flagAbuse(req)
		return AskResult{}, err
	}
	if s.Botpay == nil {
		return AskResult{}, ErrSubscription // fail-closed: wiring missing
	}
	sub, err := s.Botpay.Subscription(ctx, req.InstanceID)
	if err != nil || !sub.Active || sub.InstanceID != req.InstanceID ||
		(!sub.PaidUntil.IsZero() && s.Now().After(sub.PaidUntil)) {
		return AskResult{}, ErrSubscription // fail-closed
	}

	// Duplicate delivery: same key already settled -> same answer,
	// no second charge, no second provider call.
	if prev, found := s.Ledger.Get(req.InstanceID, req.IdempotencyKey); found &&
		prev.Status == ledger.StatusSettled {
		return AskResult{
			Text: prev.Result, Tier: req.Tier, Duplicate: true,
			BalanceLeft: s.Ledger.Balance(req.InstanceID, req.UserID, req.Tier),
		}, nil
	}

	// Exact-match cache: same user, same instance, same tier, same
	// question, no history. Free, and never shared across users.
	hist := s.getHistory(req)
	cacheKey := ""
	if len(hist) == 0 {
		sum := sha256.Sum256([]byte(req.Prompt))
		cacheKey = key(req.InstanceID, fmt.Sprint(req.UserID), string(req.Tier), hex.EncodeToString(sum[:]))
		s.mu.Lock()
		answer, hit := s.cache[cacheKey]
		s.mu.Unlock()
		if hit {
			return AskResult{
				Text: answer, Tier: req.Tier, Cached: true,
				BalanceLeft: s.Ledger.Balance(req.InstanceID, req.UserID, req.Tier),
			}, nil
		}
	}

	limitKey := key(req.InstanceID, fmt.Sprint(req.UserID))
	if !s.Limiter.Allow(limitKey) {
		return AskResult{}, ErrRateLimited
	}
	release, ok := s.Limiter.Acquire(limitKey)
	if !ok {
		return AskResult{}, ErrBusy
	}
	defer release()

	s.EnsureDailyQuota(req.InstanceID, req.UserID)

	// Atomic reserve. From here on, every failure refunds.
	if _, err := s.Ledger.Reserve(ledger.ReserveRequest{
		InstanceID: req.InstanceID, Key: req.IdempotencyKey,
		UserID: req.UserID, Tier: req.Tier,
		WorstCostMicroUSD:    spec.WorstCostMicroUSD,
		DailyUserCap:         st.DailyUserCap,
		DailyCostCapMicroUSD: st.DailyCostCapMicroUSD,
	}); err != nil {
		if errors.Is(err, ledger.ErrNoCredit) {
			s.publish(natsbus.SubjectCreditExhausted, map[string]any{
				"instance_id": req.InstanceID, "user_id": req.UserID, "tier": req.Tier,
			})
		}
		return AskResult{}, err
	}

	callCtx, cancel := context.WithTimeout(ctx, s.Timeout)
	defer cancel()
	resp, err := s.Provider.Complete(callCtx, ai.Request{
		InstanceID: req.InstanceID, Tier: req.Tier,
		History:         ai.TrimHistory(hist, req.Prompt, spec.MaxInputTokens),
		Prompt:          req.Prompt,
		MaxInputTokens:  spec.MaxInputTokens,
		MaxOutputTokens: spec.MaxOutputTokens,
	})
	if err == nil {
		err = ai.FilterOutput(resp.Text)
	}
	if err != nil {
		_ = s.Ledger.Refund(req.InstanceID, req.IdempotencyKey)
		if errors.Is(err, ai.ErrContentBlocked) {
			s.flagAbuse(req)
		}
		return AskResult{}, err
	}

	if err := s.Ledger.Settle(req.InstanceID, req.IdempotencyKey, resp.ActualCostMicroUSD, resp.Text); err != nil {
		return AskResult{}, err
	}
	s.appendHistory(req, resp.Text)
	if cacheKey != "" {
		s.mu.Lock()
		s.cache[cacheKey] = resp.Text
		s.mu.Unlock()
	}
	s.publish(natsbus.SubjectUsageSettled, map[string]any{
		"instance_id": req.InstanceID, "user_id": req.UserID, "tier": req.Tier,
		"input_tokens": resp.InputTokens, "output_tokens": resp.OutputTokens,
		"cost_micro_usd": resp.ActualCostMicroUSD,
	})
	return AskResult{
		Text: resp.Text, Tier: req.Tier,
		BalanceLeft: s.Ledger.Balance(req.InstanceID, req.UserID, req.Tier),
	}, nil
}

func (s *Service) publish(subject string, payload any) {
	if s.Bus == nil {
		return
	}
	_ = s.Bus.Publish(context.Background(), subject, payload)
}

func (s *Service) flagAbuse(req AskRequest) {
	s.publish(natsbus.SubjectAbuseFlagged, map[string]any{
		"instance_id": req.InstanceID, "user_id": req.UserID, "tier": req.Tier,
	})
}

// NewChat clears a user's conversation memory in one instance/tier.
func (s *Service) NewChat(instanceID string, userID int64, tier model.Tier) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.history, key(instanceID, fmt.Sprint(userID), string(tier)))
}

// RequestCredit records a user's request to buy/get credit from the
// bot owner. It moves no money and grants no credit: pack checkout is
// disabled pending the owner's decision (see internal/payments), so
// the owner arranges payment directly and grants credit from the
// panel (OwnerGrant). One notification per user per day, so tapping
// the button repeatedly cannot spam the owner. Returns false when a
// request for today was already recorded.
func (s *Service) RequestCredit(instanceID string, userID int64, tier model.Tier) bool {
	day := s.Now().UTC().Format("2006-01-02")
	k := key(instanceID, fmt.Sprint(userID), day)
	s.mu.Lock()
	if s.creditReq == nil {
		s.creditReq = map[string]bool{}
	}
	if s.creditReq[k] {
		s.mu.Unlock()
		return false
	}
	s.creditReq[k] = true
	s.mu.Unlock()
	s.publish(natsbus.SubjectCreditRequested, map[string]any{
		"instance_id": instanceID, "user_id": userID, "tier": tier,
	})
	return true
}

// ReportAnswer records a user report and notifies the review queue.
func (s *Service) ReportAnswer(instanceID string, userID int64, tier model.Tier) {
	s.mu.Lock()
	s.reports = append(s.reports, Report{InstanceID: instanceID, UserID: userID, Tier: tier, At: s.Now()})
	s.mu.Unlock()
	s.publish(natsbus.SubjectAbuseFlagged, map[string]any{
		"instance_id": instanceID, "user_id": userID, "tier": tier, "kind": "user_report",
	})
}

// Reports returns reports of exactly one instance (panel).
func (s *Service) Reports(instanceID string) []Report {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Report
	for _, r := range s.reports {
		if r.InstanceID == instanceID {
			out = append(out, r)
		}
	}
	return out
}

// Lang / SetLang keep the per-user language inside the instance.
func (s *Service) Lang(instanceID string, userID int64) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l, ok := s.langs[key(instanceID, fmt.Sprint(userID))]; ok {
		return l
	}
	if st, ok := s.settings[instanceID]; ok && st.DefaultLang != "" {
		return st.DefaultLang
	}
	return "fa"
}

func (s *Service) SetLang(instanceID string, userID int64, lang string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.langs[key(instanceID, fmt.Sprint(userID))] = lang
}

func (s *Service) getHistory(req AskRequest) []ai.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.history[key(req.InstanceID, fmt.Sprint(req.UserID), string(req.Tier))]
	return append([]ai.Message(nil), h...)
}

func (s *Service) appendHistory(req AskRequest, answer string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := key(req.InstanceID, fmt.Sprint(req.UserID), string(req.Tier))
	h := append(s.history[k],
		ai.Message{Role: "user", Text: req.Prompt},
		ai.Message{Role: "assistant", Text: answer})
	if len(h) > 20 { // bounded memory; token trimming happens per call
		h = h[len(h)-20:]
	}
	s.history[k] = h
}
