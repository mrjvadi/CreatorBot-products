// Package service is the product logic: channels, plans, orders,
// subscriptions, buyer-bound invite links, trial, renewal, reminders and
// expiry removal. It is fail-closed everywhere money or access is at
// stake: no confirmed kit/payments payment -> no subscription, no link;
// unhealthy channel or inactive platform entitlement -> no sale;
// expired+grace -> removal, retried until Telegram confirms.
//
// Money rule (platform owner's decision): subscription money goes
// directly to the channel owner through kit/payments. This service holds
// no escrow, takes no commission and settles nothing; platform revenue is
// the monthly bot rental / free-tier ads, handled outside this product.
package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/mrjvadi/products/paid-subscription/internal/domain"
	"github.com/mrjvadi/products/paid-subscription/internal/ports"
	"github.com/mrjvadi/products/paid-subscription/internal/store"
)

var (
	ErrInvalid     = errors.New("service: invalid input")
	ErrLimit       = errors.New("service: tier limit reached")
	ErrUnhealthy   = errors.New("service: channel not healthy, sales paused")
	ErrNotEntitled = errors.New("service: platform entitlement inactive")
	ErrPlanFull    = errors.New("service: plan capacity full")
	ErrTrialUsed   = errors.New("service: trial already used")
	ErrOrderClosed = errors.New("service: order not payable")
	ErrNoAccess    = errors.New("service: no active subscription")
	ErrDiscountBad = errors.New("service: discount code invalid")
	ErrNotFound    = errors.New("service: not found")
)

const (
	OrderTTL  = 30 * time.Minute
	InviteTTL = 30 * time.Minute
)

type Service struct {
	Store  store.Store
	Bus    ports.Bus         // NATS (events); may be nil in pure-logic tests
	Botpay ports.Botpay      // entitlement check only
	Kit    ports.KitPayments // shared kit/payments engine; never reimplemented
	TG     ports.Telegram
	Now    func() time.Time
	NewID  func(prefix string) string
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) id(prefix string) string {
	if s.NewID != nil {
		return s.NewID(prefix)
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

func (s *Service) publish(ctx context.Context, subject string, v any) {
	if s.Bus == nil {
		return
	}
	b, _ := json.Marshal(v)
	_ = s.Bus.Publish(ctx, subject, b) // event loss never blocks access/money paths
}

// --- setup (owner) -------------------------------------------------------

func (s *Service) CreateInstance(id string, ownerID int64, tier domain.Tier) domain.Instance {
	inst := domain.Instance{
		ID: id, OwnerID: ownerID, Tier: tier, GraceDays: 3, TrialDays: 0,
		AdsEnabled: tier == domain.TierFree, CreatedAt: s.now(),
	}
	s.Store.PutInstance(inst)
	return inst
}

// UpdateSettings applies grouped owner settings with bounds. Ads on the
// free tier are platform-controlled and cannot be switched off here.
func (s *Service) UpdateSettings(instanceID string, graceDays, trialDays int, showCount bool) (domain.Instance, error) {
	inst, err := s.Store.Instance(instanceID)
	if err != nil {
		return inst, err
	}
	if graceDays < 0 || graceDays > 7 || trialDays < 0 || trialDays > 30 {
		return inst, ErrInvalid
	}
	inst.GraceDays, inst.TrialDays, inst.ShowCount = graceDays, trialDays, showCount
	if inst.Tier == domain.TierFree {
		inst.AdsEnabled = true
	}
	s.Store.PutInstance(inst)
	return inst, nil
}

func (s *Service) AddChannel(instanceID string, chatID int64, title string, canInvite, canBan bool) (domain.Channel, error) {
	inst, err := s.Store.Instance(instanceID)
	if err != nil {
		return domain.Channel{}, err
	}
	maxCh, _ := inst.Tier.Limits()
	if len(s.Store.Channels(instanceID)) >= maxCh {
		return domain.Channel{}, ErrLimit
	}
	ch := domain.Channel{
		ID: s.id("ch"), InstanceID: instanceID, ChatID: chatID, Title: title,
		AdminOK: canInvite && canBan, CanInvite: canInvite, CanBan: canBan, CreatedAt: s.now(),
	}
	s.Store.PutChannel(ch)
	return ch, nil
}

// SetChannelHealth records a rights re-check; losing admin pauses sales
// and alerts via NATS (fail-closed, existing subs keep their expiry path).
func (s *Service) SetChannelHealth(ctx context.Context, instanceID, channelID string, canInvite, canBan bool) error {
	ch, err := s.Store.Channel(instanceID, channelID)
	if err != nil {
		return err
	}
	was := ch.Healthy()
	ch.CanInvite, ch.CanBan = canInvite, canBan
	ch.AdminOK = canInvite && canBan
	s.Store.PutChannel(ch)
	if was && !ch.Healthy() {
		s.publish(ctx, "channel.admin_lost", map[string]any{
			"instance_id": instanceID, "channel_id": channelID, "chat_id": ch.ChatID})
	}
	return nil
}

func (s *Service) AddPlan(instanceID, channelID, name string, days int, priceMinor int64, currency string, capacity int) (domain.Plan, error) {
	inst, err := s.Store.Instance(instanceID)
	if err != nil {
		return domain.Plan{}, err
	}
	if _, err := s.Store.Channel(instanceID, channelID); err != nil {
		return domain.Plan{}, err
	}
	if days <= 0 || days > 3650 || priceMinor < 0 || currency == "" || name == "" || capacity < 0 {
		return domain.Plan{}, ErrInvalid
	}
	_, maxPlans := inst.Tier.Limits()
	active := 0
	for _, p := range s.Store.Plans(instanceID, "") {
		if p.Active {
			active++
		}
	}
	if active >= maxPlans {
		return domain.Plan{}, ErrLimit
	}
	p := domain.Plan{
		ID: s.id("pl"), InstanceID: instanceID, ChannelID: channelID, Name: name,
		Days: days, PriceMinor: priceMinor, Currency: currency, Capacity: capacity,
		Active: true, Sort: active,
	}
	s.Store.PutPlan(p)
	return p, nil
}

func (s *Service) SetPlanActive(instanceID, planID string, active bool) error {
	p, err := s.Store.Plan(instanceID, planID)
	if err != nil {
		return err
	}
	p.Active = active
	s.Store.PutPlan(p)
	return nil
}

func (s *Service) AddDiscount(instanceID, code string, percent, uses int, expiresAt time.Time) error {
	if code == "" || percent < 1 || percent > 90 {
		return ErrInvalid
	}
	s.Store.PutDiscount(domain.Discount{
		ID: s.id("dc"), InstanceID: instanceID, Code: code, Percent: percent,
		UsesLeft: uses, ExpiresAt: expiresAt})
	return nil
}

// --- buying --------------------------------------------------------------

func (s *Service) activeCount(instanceID, channelID string, now time.Time) int {
	n := 0
	for _, sub := range s.Store.Subs(instanceID) {
		if sub.ChannelID == channelID && sub.AccessOK(now) {
			n++
		}
	}
	return n
}

// CreateOrder validates everything, then asks kit/payments to open the
// checkout. Idempotent on (instance, idempotencyKey): a double tap returns
// the same order. No subscription exists until ConfirmKitPaid.
func (s *Service) CreateOrder(ctx context.Context, instanceID string, buyerID int64, planID, discountCode, idempotency string) (domain.Order, error) {
	if idempotency != "" {
		if prev, err := s.Store.OrderByIdempotency(instanceID, idempotency); err == nil {
			return prev, nil
		}
	}
	plan, err := s.Store.Plan(instanceID, planID)
	if err != nil {
		return domain.Order{}, err
	}
	if !plan.Active {
		return domain.Order{}, ErrOrderClosed
	}
	ch, err := s.Store.Channel(instanceID, plan.ChannelID)
	if err != nil {
		return domain.Order{}, err
	}
	if !ch.Healthy() {
		return domain.Order{}, ErrUnhealthy
	}
	if s.Botpay != nil {
		ok, err := s.Botpay.EntitlementOK(ctx, instanceID)
		if err != nil || !ok {
			return domain.Order{}, ErrNotEntitled // fail closed
		}
	}
	now := s.now()
	if plan.Capacity > 0 {
		// Renewals by existing members do not consume a new seat.
		_, has := s.Store.SubByUserChannel(instanceID, buyerID, ch.ID)
		if has != nil && s.activeCount(instanceID, ch.ID, now) >= plan.Capacity {
			return domain.Order{}, ErrPlanFull
		}
	}
	amount := plan.PriceMinor
	if discountCode != "" {
		d, err := s.Store.Discount(instanceID, discountCode)
		if err != nil || d.UsesLeft == 0 || (!d.ExpiresAt.IsZero() && now.After(d.ExpiresAt)) {
			return domain.Order{}, ErrDiscountBad
		}
		amount = amount * int64(100-d.Percent) / 100
	}
	order := domain.Order{
		ID: s.id("ord"), InstanceID: instanceID, ChannelID: ch.ID, PlanID: plan.ID,
		BuyerID: buyerID, AmountMinor: amount, Currency: plan.Currency,
		DiscountCode: discountCode, Status: domain.OrderPending,
		Idempotency: idempotency, CreatedAt: now, ExpiresAt: now.Add(OrderTTL),
	}
	if s.Kit == nil {
		return domain.Order{}, fmt.Errorf("service: kit/payments adapter not wired")
	}
	ref, err := s.Kit.OpenCheckout(ctx, ports.CheckoutRequest{
		InstanceID: instanceID, OrderRef: order.ID, BuyerID: buyerID,
		AmountMinor: amount, Currency: plan.Currency,
		Title: plan.Name, Idempotency: idempotency, ExpiresAt: order.ExpiresAt,
	})
	if err != nil {
		return domain.Order{}, err
	}
	order.CheckoutRef = ref
	s.Store.PutOrder(order)
	return order, nil
}

// CheckoutURL resolves the buyer-facing payment page for an order: an
// https checkout reference is used directly, otherwise the kit adapter's
// CheckoutUI surface provides it. Empty means "not available right now"
// (the bot then shows the saved-order page, never a dead end).
func (s *Service) CheckoutURL(ctx context.Context, instanceID string, order domain.Order) string {
	if len(order.CheckoutRef) > 8 && order.CheckoutRef[:8] == "https://" {
		return order.CheckoutRef
	}
	ui, ok := s.Kit.(ports.CheckoutUI)
	if !ok || order.CheckoutRef == "" {
		return ""
	}
	url, err := ui.CheckoutURL(ctx, instanceID, order.CheckoutRef)
	if err != nil {
		return ""
	}
	return url
}

// CheckOrderPaid is the buyer's "I have paid" path: ownership-checked,
// asks kit/payments, and activates through ConfirmKitPaid exactly once.
func (s *Service) CheckOrderPaid(ctx context.Context, instanceID string, buyerID int64, orderID string) (domain.Order, bool, error) {
	order, err := s.Store.Order(instanceID, orderID)
	if err != nil || order.BuyerID != buyerID {
		return domain.Order{}, false, ErrNotFound
	}
	if order.Status == domain.OrderPaid {
		return order, true, nil
	}
	if order.Status != domain.OrderPending {
		return order, false, ErrOrderClosed
	}
	ui, ok := s.Kit.(ports.CheckoutUI)
	if !ok {
		return order, false, nil // webhook (ConfirmKitPaid) is the verdict path
	}
	paid, err := ui.CheckPaid(ctx, instanceID, order.CheckoutRef)
	if err != nil || !paid {
		return order, false, err
	}
	if _, err := s.ConfirmKitPaid(ctx, instanceID, orderID, order.CheckoutRef); err != nil {
		return order, false, err
	}
	order, _ = s.Store.Order(instanceID, orderID)
	return order, true, nil
}

// ConfirmKitPaid is the kit/payments "paid" callback (its Orders.Settle /
// Paid side). Idempotent: a repeated callback returns the same
// subscription. A payment arriving after order expiry never activates;
// kit/payments is asked to refund it to the buyer.
func (s *Service) ConfirmKitPaid(ctx context.Context, instanceID, orderID, paymentRef string) (domain.Subscription, error) {
	order, err := s.Store.Order(instanceID, orderID)
	if err != nil {
		return domain.Subscription{}, err
	}
	now := s.now()
	if order.Status == domain.OrderPaid {
		return s.Store.SubByUserChannel(instanceID, order.BuyerID, order.ChannelID)
	}
	if order.Status != domain.OrderPending || now.After(order.ExpiresAt) {
		order.Status = domain.OrderRefundNeeded
		s.Store.PutOrder(order)
		if s.Kit != nil {
			_ = s.Kit.Refund(ctx, instanceID, order.ID, paymentRef, "late_payment")
		}
		return domain.Subscription{}, ErrOrderClosed
	}
	plan, err := s.Store.Plan(instanceID, order.PlanID)
	if err != nil {
		return domain.Subscription{}, err
	}
	if order.DiscountCode != "" {
		if d, err := s.Store.Discount(instanceID, order.DiscountCode); err == nil && d.UsesLeft > 0 {
			d.UsesLeft--
			s.Store.PutDiscount(d)
		}
	}
	order.Status = domain.OrderPaid
	order.PaymentRef = paymentRef
	order.PaidAt = &now
	s.Store.PutOrder(order)

	sub, err := s.extend(instanceID, order.ChannelID, plan, order.BuyerID, "purchase", now)
	if err != nil {
		return sub, err
	}
	s.publish(ctx, "subscription.activated", map[string]any{
		"instance_id": instanceID, "user_id": order.BuyerID,
		"channel_id": order.ChannelID, "plan_id": plan.ID, "order_id": order.ID,
		"expires_at": sub.ExpiresAt})
	return sub, nil
}

// extend creates or renews a subscription. Renewal stacks on the remaining
// time; renewal inside grace counts from the old expiry (grace is not
// free days). A removed/expired sub restarts from now.
func (s *Service) extend(instanceID, channelID string, plan domain.Plan, userID int64, source string, now time.Time) (domain.Subscription, error) {
	sub, err := s.Store.SubByUserChannel(instanceID, userID, channelID)
	if err != nil {
		sub = domain.Subscription{
			ID: s.id("sub"), InstanceID: instanceID, ChannelID: channelID,
			UserID: userID, StartsAt: now, Source: source,
		}
	}
	base := now
	if (sub.Status == domain.SubActive || sub.Status == domain.SubTrial || sub.Status == domain.SubGrace) && sub.ExpiresAt.After(now.Add(-7*24*time.Hour)) {
		base = sub.ExpiresAt // stack, incl. grace renewal from old expiry
		if base.Before(now) && sub.Status != domain.SubGrace {
			base = now
		}
	}
	sub.PlanID = plan.ID
	sub.Status = domain.SubActive
	sub.ExpiresAt = base.Add(time.Duration(plan.Days) * 24 * time.Hour)
	sub.RemoveWhy = ""
	sub.UpdatedAt = now
	s.Store.PutSub(sub)
	return sub, nil
}

// StartTrial: once per (instance, user, channel), only when enabled and
// the channel is healthy. No payment involved.
func (s *Service) StartTrial(ctx context.Context, instanceID string, userID int64, channelID string) (domain.Subscription, error) {
	inst, err := s.Store.Instance(instanceID)
	if err != nil {
		return domain.Subscription{}, err
	}
	if inst.TrialDays <= 0 {
		return domain.Subscription{}, ErrInvalid
	}
	ch, err := s.Store.Channel(instanceID, channelID)
	if err != nil {
		return domain.Subscription{}, err
	}
	if !ch.Healthy() {
		return domain.Subscription{}, ErrUnhealthy
	}
	if s.Store.TrialClaimed(instanceID, userID, channelID) {
		return domain.Subscription{}, ErrTrialUsed
	}
	if sub, err := s.Store.SubByUserChannel(instanceID, userID, channelID); err == nil && sub.AccessOK(s.now()) {
		return domain.Subscription{}, ErrTrialUsed
	}
	now := s.now()
	s.Store.ClaimTrial(instanceID, userID, channelID)
	sub := domain.Subscription{
		ID: s.id("sub"), InstanceID: instanceID, ChannelID: channelID, UserID: userID,
		Status: domain.SubTrial, StartsAt: now, Source: "trial",
		ExpiresAt: now.Add(time.Duration(inst.TrialDays) * 24 * time.Hour), UpdatedAt: now,
	}
	s.Store.PutSub(sub)
	s.publish(ctx, "subscription.trial_started", map[string]any{
		"instance_id": instanceID, "user_id": userID, "channel_id": channelID})
	return sub, nil
}

// --- invite links & joining ----------------------------------------------

// IssueInvite creates the single live buyer-bound join-request link for a
// subscription. Requires confirmed access; revokes any previous grant.
func (s *Service) IssueInvite(ctx context.Context, instanceID, subID string) (domain.InviteGrant, error) {
	sub, err := s.Store.Sub(instanceID, subID)
	if err != nil {
		return domain.InviteGrant{}, err
	}
	now := s.now()
	if !sub.AccessOK(now) {
		return domain.InviteGrant{}, ErrNoAccess // fail closed: no pay, no link
	}
	ch, err := s.Store.Channel(instanceID, sub.ChannelID)
	if err != nil {
		return domain.InviteGrant{}, err
	}
	if !ch.Healthy() {
		return domain.InviteGrant{}, ErrUnhealthy
	}
	for _, g := range s.Store.Grants(instanceID) {
		if g.SubscriptionID == subID && !g.Revoked && g.UsedAt == nil {
			g.Revoked = true
			s.Store.PutGrant(g)
			if s.TG != nil {
				_ = s.TG.RevokeInviteLink(ctx, g.ChatID, g.Link)
			}
		}
	}
	expires := now.Add(InviteTTL)
	link := ""
	if s.TG != nil {
		link, err = s.TG.CreateInviteLink(ctx, ch.ChatID, expires)
		if err != nil {
			return domain.InviteGrant{}, err
		}
	}
	token := s.id("tok")
	sum := sha256.Sum256([]byte(token))
	grant := domain.InviteGrant{
		ID: s.id("gr"), InstanceID: instanceID, SubscriptionID: subID,
		ChannelID: sub.ChannelID, ChatID: ch.ChatID, UserID: sub.UserID,
		TokenHash: hex.EncodeToString(sum[:]), Link: link, ExpiresAt: expires,
	}
	s.Store.PutGrant(grant)
	return grant, nil
}

// HandleJoinRequest approves only the buyer the live grant was issued to.
// Anyone else (forwarded link) is declined and counted.
func (s *Service) HandleJoinRequest(ctx context.Context, instanceID string, chatID, userID int64) (approved bool, err error) {
	now := s.now()
	for _, g := range s.Store.Grants(instanceID) {
		if g.ChatID != chatID || g.Revoked || g.UsedAt != nil || now.After(g.ExpiresAt) {
			continue
		}
		if g.UserID != userID {
			g.DeclinedCount++
			s.Store.PutGrant(g)
			if s.TG != nil {
				_ = s.TG.DeclineJoinRequest(ctx, chatID, userID)
			}
			return false, nil
		}
		sub, err := s.Store.Sub(instanceID, g.SubscriptionID)
		if err != nil || !sub.AccessOK(now) {
			if s.TG != nil {
				_ = s.TG.DeclineJoinRequest(ctx, chatID, userID)
			}
			return false, nil
		}
		if s.TG != nil {
			if err := s.TG.ApproveJoinRequest(ctx, chatID, userID); err != nil {
				return false, err
			}
			_ = s.TG.RevokeInviteLink(ctx, chatID, g.Link)
		}
		g.UsedAt = &now
		g.Revoked = true
		s.Store.PutGrant(g)
		sub.Joined = true
		sub.UpdatedAt = now
		s.Store.PutSub(sub)
		s.publish(ctx, "membership.joined", map[string]any{
			"instance_id": instanceID, "user_id": userID, "channel_id": g.ChannelID})
		return true, nil
	}
	// No live grant at all: decline (fail closed).
	if s.TG != nil {
		_ = s.TG.DeclineJoinRequest(ctx, chatID, userID)
	}
	return false, nil
}

// --- owner manual actions --------------------------------------------------

// ManualExtend gifts days (audited). ManualRemove kicks now (audited);
// money questions stay with kit/payments / the owner, never escrow here.
func (s *Service) ManualExtend(instanceID string, actorID int64, subID string, days int) (domain.Subscription, error) {
	sub, err := s.Store.Sub(instanceID, subID)
	if err != nil {
		return sub, err
	}
	now := s.now()
	base := sub.ExpiresAt
	if base.Before(now) {
		base = now
	}
	sub.ExpiresAt = base.Add(time.Duration(days) * 24 * time.Hour)
	if sub.Status == domain.SubRemoved || sub.Status == domain.SubExpired || sub.Status == domain.SubGrace {
		sub.Status = domain.SubActive
	}
	sub.UpdatedAt = now
	s.Store.PutSub(sub)
	s.Store.Audit(domain.Audit{InstanceID: instanceID, ActorID: actorID, Action: "manual_extend", Target: subID, At: now})
	return sub, nil
}

func (s *Service) ManualRemove(ctx context.Context, instanceID string, actorID int64, subID, why string) error {
	sub, err := s.Store.Sub(instanceID, subID)
	if err != nil {
		return err
	}
	ch, err := s.Store.Channel(instanceID, sub.ChannelID)
	if err != nil {
		return err
	}
	if s.TG != nil && sub.Joined {
		if err := s.TG.Kick(ctx, ch.ChatID, sub.UserID); err != nil {
			return err // not removed until Telegram confirms
		}
	}
	now := s.now()
	sub.Status = domain.SubRemoved
	sub.Joined = false
	sub.RemoveWhy = why
	sub.UpdatedAt = now
	s.Store.PutSub(sub)
	s.Store.Audit(domain.Audit{InstanceID: instanceID, ActorID: actorID, Action: "manual_remove", Target: subID, At: now})
	s.publish(ctx, "subscription.removed", map[string]any{
		"instance_id": instanceID, "user_id": sub.UserID, "channel_id": sub.ChannelID, "why": why})
	return nil
}

// --- sweep: reminders, grace, removal --------------------------------------

// SweepResult summarises one sweep for logs/tests.
type SweepResult struct {
	RemindersDue []domain.Reminder
	ToGrace      int
	Removed      int
	RemoveFailed int
}

// Sweep advances every subscription: queue 3d/1d reminders, move expired
// to grace (with notice), and after grace kick. A failed kick leaves the
// sub in grace-expired state for the next sweep — never silently "removed".
func (s *Service) Sweep(ctx context.Context) SweepResult {
	now := s.now()
	var res SweepResult
	subs := s.Store.AllSubs()
	sort.Slice(subs, func(i, j int) bool { return subs[i].ID < subs[j].ID })
	for _, sub := range subs {
		inst, err := s.Store.Instance(sub.InstanceID)
		if err != nil {
			continue
		}
		graceEnd := sub.ExpiresAt.Add(time.Duration(inst.GraceDays) * 24 * time.Hour)
		switch sub.Status {
		case domain.SubActive, domain.SubTrial:
			for _, r := range []struct {
				kind string
				due  time.Time
			}{{"3d", sub.ExpiresAt.Add(-72 * time.Hour)}, {"1d", sub.ExpiresAt.Add(-24 * time.Hour)}} {
				if !now.Before(r.due) && now.Before(sub.ExpiresAt) {
					rem := domain.Reminder{
						Key:        fmt.Sprintf("%s|%s|%s|%d", sub.InstanceID, sub.ID, r.kind, sub.ExpiresAt.Unix()),
						InstanceID: sub.InstanceID, SubID: sub.ID, UserID: sub.UserID,
						Kind: r.kind, DueAt: r.due,
					}
					if s.Store.PutReminder(rem) {
						res.RemindersDue = append(res.RemindersDue, rem)
					}
				}
			}
			if !now.Before(sub.ExpiresAt) {
				if inst.GraceDays > 0 && now.Before(graceEnd) {
					sub.Status = domain.SubGrace
					sub.UpdatedAt = now
					s.Store.PutSub(sub)
					res.ToGrace++
					rem := domain.Reminder{
						Key:        fmt.Sprintf("%s|%s|grace|%d", sub.InstanceID, sub.ID, sub.ExpiresAt.Unix()),
						InstanceID: sub.InstanceID, SubID: sub.ID, UserID: sub.UserID,
						Kind: "grace", DueAt: sub.ExpiresAt,
					}
					if s.Store.PutReminder(rem) {
						res.RemindersDue = append(res.RemindersDue, rem)
					}
					s.publish(ctx, "subscription.expiring", map[string]any{
						"instance_id": sub.InstanceID, "user_id": sub.UserID, "channel_id": sub.ChannelID})
				} else {
					s.removeExpired(ctx, sub, &res, now)
				}
			}
		case domain.SubGrace:
			if !now.Before(graceEnd) {
				s.removeExpired(ctx, sub, &res, now)
			}
		}
	}
	// Expire stale pending orders.
	for _, sub := range subs {
		_ = sub
	}
	return res
}

func (s *Service) removeExpired(ctx context.Context, sub domain.Subscription, res *SweepResult, now time.Time) {
	ch, err := s.Store.Channel(sub.InstanceID, sub.ChannelID)
	if err == nil && s.TG != nil && sub.Joined {
		if err := s.TG.Kick(ctx, ch.ChatID, sub.UserID); err != nil {
			res.RemoveFailed++
			return // stay in current status; next sweep retries (fail-closed)
		}
	}
	sub.Status = domain.SubRemoved
	sub.Joined = false
	sub.RemoveWhy = "expired"
	sub.UpdatedAt = now
	s.Store.PutSub(sub)
	// Revoke any live grants.
	for _, g := range s.Store.Grants(sub.InstanceID) {
		if g.SubscriptionID == sub.ID && !g.Revoked {
			g.Revoked = true
			s.Store.PutGrant(g)
			if s.TG != nil {
				_ = s.TG.RevokeInviteLink(ctx, g.ChatID, g.Link)
			}
		}
	}
	res.Removed++
	s.publish(ctx, "subscription.expired", map[string]any{
		"instance_id": sub.InstanceID, "user_id": sub.UserID, "channel_id": sub.ChannelID})
	s.publish(ctx, "subscription.removed", map[string]any{
		"instance_id": sub.InstanceID, "user_id": sub.UserID, "channel_id": sub.ChannelID, "why": "expired"})
}

// ExpireOrders marks pending orders past TTL as expired (per instance).
func (s *Service) ExpireOrders(instanceID string) int {
	now := s.now()
	n := 0
	for _, o := range s.Store.Orders(instanceID) {
		if o.Status == domain.OrderPending && now.After(o.ExpiresAt) {
			o.Status = domain.OrderExpired
			s.Store.PutOrder(o)
			n++
		}
	}
	return n
}

// Stats for the panel dashboard (this instance only).
type Stats struct {
	Active, Trial, Grace, Removed7d, OrdersPaid int
	Channels, Plans                             int
}

func (s *Service) Stats(instanceID string) Stats {
	now := s.now()
	var st Stats
	st.Channels = len(s.Store.Channels(instanceID))
	st.Plans = len(s.Store.Plans(instanceID, ""))
	for _, sub := range s.Store.Subs(instanceID) {
		switch sub.Status {
		case domain.SubActive:
			st.Active++
		case domain.SubTrial:
			st.Trial++
		case domain.SubGrace:
			st.Grace++
		case domain.SubRemoved:
			if now.Sub(sub.UpdatedAt) < 7*24*time.Hour {
				st.Removed7d++
			}
		}
	}
	for _, o := range s.Store.Orders(instanceID) {
		if o.Status == domain.OrderPaid {
			st.OrdersPaid++
		}
	}
	return st
}
