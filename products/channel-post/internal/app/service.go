// Package app is the product logic: channels, posts, scheduling, ads
// placement and the anonymous inbox. It depends only on interfaces
// (store, bus, pay, telegram) so every external system is mocked in tests.
package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/mrjvadi/products/channel-post/internal/bus"
	"github.com/mrjvadi/products/channel-post/internal/domain"
	"github.com/mrjvadi/products/channel-post/internal/pay"
	"github.com/mrjvadi/products/channel-post/internal/store"
	"github.com/mrjvadi/products/channel-post/internal/telegram"
)

// Errors the UI maps to localised, actionable messages. Raw errors never
// reach the user.
var (
	ErrForbidden = errors.New("app: forbidden")
	ErrLimit     = errors.New("app: plan limit reached")
	ErrInvalid   = errors.New("app: invalid input")
	ErrRateLimit = errors.New("app: rate limited")
	ErrNotFound  = store.ErrNotFound
)

// AdsProvider asks the platform ad network which campaign (if any) is
// active for this bot right now (ads.bot_status_check). It returns
// placement data only — never money. Settlement/escrow is deliberately
// not implemented in this product (see README decisions).
type AdsProvider interface {
	ActiveAd(ctx context.Context, instanceID string) (text, url string, ok bool, err error)
}

// BusAdsProvider implements AdsProvider over NATS.
type BusAdsProvider struct{ Bus bus.Bus }

// ActiveAd queries ads-bot.
func (p BusAdsProvider) ActiveAd(ctx context.Context, instanceID string) (string, string, bool, error) {
	var out struct {
		Active bool   `json:"active"`
		Text   string `json:"button_text"`
		URL    string `json:"button_url"`
	}
	err := p.Bus.Request(ctx, bus.SubjectAdsBotStatusCheck, map[string]any{"instance_id": instanceID}, &out)
	if err != nil {
		return "", "", false, err
	}
	return out.Text, out.URL, out.Active && out.URL != "", nil
}

// StaticAds is a fixed AdsProvider for tests/demo.
type StaticAds struct {
	Text, URL string
	OK        bool
	Err       error
}

// ActiveAd returns the fixed ad.
func (s StaticAds) ActiveAd(context.Context, string) (string, string, bool, error) {
	return s.Text, s.URL, s.OK, s.Err
}

// Service wires the product together. One Service serves exactly one
// instance in production; tests may share one across instances to prove
// isolation, since every call carries the instanceID explicitly.
type Service struct {
	Store store.Store
	Bus   bus.Bus
	Pay   pay.Gateway
	TG    telegram.Client
	Ads   AdsProvider
	// Salt hashes anonymous-inbox sender ids. From instance environment;
	// never stored in the database, never shown anywhere.
	Salt string
	Now  func() time.Time

	limiter *rateLimiter
}

// New builds a Service with defaults.
func New(st store.Store, b bus.Bus, p pay.Gateway, tg telegram.Client, ads AdsProvider, salt string) *Service {
	return &Service{Store: st, Bus: b, Pay: p, TG: tg, Ads: ads, Salt: salt,
		Now: time.Now, limiter: newRateLimiter()}
}

func (s *Service) now() time.Time { return s.Now().UTC() }

func (s *Service) event(ctx context.Context, subject, instanceID string, data map[string]any) {
	// Events are best-effort notifications (CRM/stats); a bus failure must
	// not roll back the user's action, and consumers dedupe on EventID.
	_ = s.Bus.Publish(ctx, subject, bus.Event{
		EventID: newID(), InstanceID: instanceID, OccurredAt: s.now(), Data: data})
}

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Plan reads the subscription plan, failing closed to free on any error:
// a platform outage must never silently grant paid limits.
func (s *Service) Plan(ctx context.Context, instanceID string) domain.Plan {
	info, err := s.Pay.Plan(ctx, instanceID)
	if err != nil {
		return domain.PlanFree
	}
	if info.ExpiresAt != nil && s.now().After(*info.ExpiresAt) {
		return domain.PlanFree // expired subscription = free caps, data kept
	}
	return info.Plan
}

// Limits returns the caps currently in force for the instance.
func (s *Service) Limits(ctx context.Context, instanceID string) domain.Limits {
	return domain.LimitsFor(s.Plan(ctx, instanceID))
}

// EnsureOwner registers the instance owner on first start and creates
// default settings (fa, Asia/Tehran, inbox on with a fresh link code).
func (s *Service) EnsureOwner(instanceID string, ownerTelegramID int64) error {
	if _, err := s.Store.Admin(instanceID, ownerTelegramID); err != nil {
		if err := s.Store.PutAdmin(domain.Admin{InstanceID: instanceID, TelegramID: ownerTelegramID,
			IsOwner: true, Perms: map[domain.Perm]bool{}, Lang: "fa", CreatedAt: s.now()}); err != nil {
			return err
		}
	}
	if _, err := s.Store.Settings(instanceID); err != nil {
		return s.Store.PutSettings(domain.Settings{
			InstanceID: instanceID, Lang: "fa", Timezone: "Asia/Tehran",
			InboxEnabled: true, InboxCode: newID()[:12], MissedPolicy: "send_late_6h",
			UpdatedAt: s.now()})
	}
	return nil
}

// Actor resolves a telegram user to an admin of this instance and checks
// the required permission. Unknown users and missing perms both fail.
func (s *Service) Actor(instanceID string, telegramID int64, perm domain.Perm) (domain.Admin, error) {
	a, err := s.Store.Admin(instanceID, telegramID)
	if err != nil {
		return domain.Admin{}, ErrForbidden
	}
	if perm != "" && !a.Has(perm) {
		return domain.Admin{}, ErrForbidden
	}
	return a, nil
}

// AddAdmin grants an admin a subset of the granter's own permissions
// (nobody can give more than they have). Plan admin cap applies.
func (s *Service) AddAdmin(ctx context.Context, instanceID string, granterID, targetID int64, perms []domain.Perm) error {
	granter, err := s.Actor(instanceID, granterID, domain.PermAdmins)
	if err != nil {
		return err
	}
	if targetID <= 0 {
		return ErrInvalid
	}
	if len(s.Store.Admins(instanceID)) >= s.Limits(ctx, instanceID).Admins {
		if _, err := s.Store.Admin(instanceID, targetID); err != nil {
			return ErrLimit
		}
	}
	grant := map[domain.Perm]bool{}
	for _, p := range perms {
		if !granter.Has(p) {
			return ErrForbidden
		}
		grant[p] = true
	}
	if err := s.Store.PutAdmin(domain.Admin{InstanceID: instanceID, TelegramID: targetID,
		Perms: grant, Lang: "fa", CreatedAt: s.now()}); err != nil {
		return err
	}
	s.audit(instanceID, granterID, "admin.add", fmt.Sprint(targetID))
	return nil
}

// RemoveAdmin removes an admin (never the owner).
func (s *Service) RemoveAdmin(instanceID string, actorID, targetID int64) error {
	if _, err := s.Actor(instanceID, actorID, domain.PermAdmins); err != nil {
		return err
	}
	target, err := s.Store.Admin(instanceID, targetID)
	if err != nil {
		return err
	}
	if target.IsOwner {
		return ErrForbidden
	}
	if err := s.Store.DeleteAdmin(instanceID, targetID); err != nil {
		return err
	}
	s.audit(instanceID, actorID, "admin.remove", fmt.Sprint(targetID))
	return nil
}

// ConnectChannel registers (or refreshes) a chat where the bot became
// admin — driven by my_chat_member updates. Plan channel cap applies to
// new channels; refreshing an existing one always works.
func (s *Service) ConnectChannel(ctx context.Context, instanceID string, actorID, chatID int64, title, username string, kind domain.ChannelKind, canPost, canDelete bool) (domain.Channel, error) {
	if chatID == 0 || title == "" {
		return domain.Channel{}, ErrInvalid
	}
	if kind != domain.KindGroup {
		kind = domain.KindChannel
	}
	existing, err := s.Store.ChannelByChat(instanceID, chatID)
	if err == nil {
		existing.Title, existing.Username = title, username
		existing.CanPost, existing.CanDelete = canPost, canDelete
		existing.State = domain.ChannelOK
		existing.UpdatedAt = s.now()
		return existing, s.Store.PutChannel(existing)
	}
	if len(s.Store.Channels(instanceID)) >= s.Limits(ctx, instanceID).Channels {
		return domain.Channel{}, ErrLimit
	}
	settings, _ := s.Store.Settings(instanceID)
	ch := domain.Channel{
		ID: s.Store.NextID(instanceID, "ch"), InstanceID: instanceID, ChatID: chatID,
		Title: title, Username: username, Kind: kind, State: domain.ChannelOK,
		CanPost: canPost, CanDelete: canDelete, Timezone: settings.Timezone,
		AddedBy: actorID, CreatedAt: s.now(), UpdatedAt: s.now(),
	}
	if err := s.Store.PutChannel(ch); err != nil {
		return domain.Channel{}, err
	}
	s.event(ctx, bus.SubjectChannelConnected, instanceID, map[string]any{
		"chat_id": chatID, "title": title, "username": username})
	return ch, nil
}

// MarkChannelLost records that the bot lost admin rights in a chat.
func (s *Service) MarkChannelLost(ctx context.Context, instanceID string, chatID int64, reason string) error {
	ch, err := s.Store.ChannelByChat(instanceID, chatID)
	if err != nil {
		return err
	}
	ch.State = domain.ChannelLost
	ch.CanPost, ch.CanDelete = false, false
	ch.UpdatedAt = s.now()
	if err := s.Store.PutChannel(ch); err != nil {
		return err
	}
	s.event(ctx, bus.SubjectChannelLost, instanceID, map[string]any{"chat_id": chatID, "reason": reason})
	return nil
}

// DisconnectChannel removes a channel after explicit confirmation in the
// UI. Queued deliveries to it are cancelled by the deliverer seeing the
// channel gone.
func (s *Service) DisconnectChannel(instanceID string, actorID int64, channelID string) error {
	if _, err := s.Actor(instanceID, actorID, domain.PermChannels); err != nil {
		return err
	}
	if err := s.Store.DeleteChannel(instanceID, channelID); err != nil {
		return err
	}
	s.audit(instanceID, actorID, "channel.disconnect", channelID)
	return nil
}

// UpdateSettings applies grouped settings changes (language, timezone,
// signature, inbox toggle, missed policy). Rotating the inbox code
// invalidates the old public link immediately.
func (s *Service) UpdateSettings(instanceID string, actorID int64, mutate func(*domain.Settings)) (domain.Settings, error) {
	if _, err := s.Actor(instanceID, actorID, domain.PermSettings); err != nil {
		return domain.Settings{}, err
	}
	st, err := s.Store.Settings(instanceID)
	if err != nil {
		return domain.Settings{}, err
	}
	mutate(&st)
	if st.Lang != "en" {
		st.Lang = "fa"
	}
	if _, err := time.LoadLocation(st.Timezone); err != nil {
		return domain.Settings{}, ErrInvalid
	}
	st.UpdatedAt = s.now()
	if err := s.Store.PutSettings(st); err != nil {
		return domain.Settings{}, err
	}
	s.audit(instanceID, actorID, "settings.update", "")
	return st, nil
}

// RotateInboxCode issues a fresh anonymous-inbox link code.
func (s *Service) RotateInboxCode(instanceID string, actorID int64) (string, error) {
	st, err := s.UpdateSettings(instanceID, actorID, func(st *domain.Settings) {
		st.InboxCode = newID()[:12]
	})
	return st.InboxCode, err
}

func (s *Service) audit(instanceID string, actor int64, action, target string) {
	s.Store.AddAudit(domain.AuditEntry{InstanceID: instanceID, Actor: actor,
		Action: action, Target: target, At: s.now()})
}

// SenderHash derives the stored, non-reversible sender identity.
func (s *Service) SenderHash(instanceID string, telegramID int64) string {
	sum := sha256.Sum256([]byte(s.Salt + "|" + instanceID + "|" + fmt.Sprint(telegramID)))
	return hex.EncodeToString(sum[:])
}
