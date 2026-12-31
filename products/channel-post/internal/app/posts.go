package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mrjvadi/products/channel-post/internal/bus"
	"github.com/mrjvadi/products/channel-post/internal/domain"
	"github.com/mrjvadi/products/channel-post/internal/schedule"
	"github.com/mrjvadi/products/channel-post/internal/telegram"
)

// CreateContent validates and stores an immutable post body.
func (s *Service) CreateContent(ctx context.Context, instanceID string, actorID int64, c domain.Content) (domain.Content, error) {
	if _, err := s.Actor(instanceID, actorID, domain.PermCompose); err != nil {
		return domain.Content{}, err
	}
	if !s.limiter.allow(instanceID+":compose:"+fmt.Sprint(actorID), 20, 0.5, s.now()) {
		return domain.Content{}, ErrRateLimit
	}
	if err := ValidateContent(c); err != nil {
		return domain.Content{}, err
	}
	if CountButtons(c) > s.Limits(ctx, instanceID).ButtonsPerPost {
		return domain.Content{}, ErrLimit
	}
	c.ID = s.Store.NextID(instanceID, "ct")
	c.InstanceID = instanceID
	c.CreatedBy = actorID
	c.CreatedAt = s.now()
	return c, s.Store.PutContent(c)
}

// SaveTemplate stores a content as a reusable template (plan cap applies).
func (s *Service) SaveTemplate(ctx context.Context, instanceID string, actorID int64, name, contentID string) (domain.Template, error) {
	if _, err := s.Actor(instanceID, actorID, domain.PermTemplates); err != nil {
		return domain.Template{}, err
	}
	if name == "" {
		return domain.Template{}, ErrInvalid
	}
	if _, err := s.Store.Content(instanceID, contentID); err != nil {
		return domain.Template{}, err
	}
	if len(s.Store.Templates(instanceID)) >= s.Limits(ctx, instanceID).Templates {
		return domain.Template{}, ErrLimit
	}
	t := domain.Template{ID: s.Store.NextID(instanceID, "tp"), InstanceID: instanceID,
		Name: name, ContentID: contentID, CreatedBy: actorID, CreatedAt: s.now(), UpdatedAt: s.now()}
	return t, s.Store.PutTemplate(t)
}

// PublishRequest is one publish action. ScheduledAt nil = send now.
type PublishRequest struct {
	ContentID      string
	TemplateID     string
	ChannelIDs     []string
	ScheduledAt    *time.Time
	DeleteAfterSec int64
	IdempotencyKey string
	Source         string
	Vars           map[string]string
}

// Publish creates a publication + one delivery per destination. It is
// idempotent on IdempotencyKey: a double-tap returns the same publication
// instead of posting twice. Immediate publishes are delivered by
// DeliverPending (called by the worker loop and right after publish).
func (s *Service) Publish(ctx context.Context, instanceID string, actorID int64, req PublishRequest) (domain.Publication, error) {
	perm := domain.PermSend
	if req.ScheduledAt != nil {
		perm = domain.PermSchedule
	}
	if _, err := s.Actor(instanceID, actorID, perm); err != nil {
		return domain.Publication{}, err
	}
	if req.IdempotencyKey != "" {
		if existing, err := s.Store.PublicationByIdempotency(instanceID, req.IdempotencyKey); err == nil {
			return existing, nil
		}
	}
	content, err := s.Store.Content(instanceID, req.ContentID)
	if err != nil {
		return domain.Publication{}, err
	}
	if err := ValidateContent(content); err != nil {
		return domain.Publication{}, err
	}
	if len(req.ChannelIDs) == 0 {
		return domain.Publication{}, ErrInvalid
	}
	limits := s.Limits(ctx, instanceID)
	if req.DeleteAfterSec > 0 && req.DeleteAfterSec > int64(limits.AutoDeleteDays)*86400 {
		return domain.Publication{}, ErrLimit
	}
	if req.ScheduledAt != nil {
		active := 0
		for _, p := range s.Store.Publications(instanceID) {
			if p.State == domain.PubQueued && p.ScheduledAt != nil {
				active++
			}
		}
		if active >= limits.ScheduledActive {
			return domain.Publication{}, ErrLimit
		}
	}
	// Every destination must belong to this instance and be postable.
	seen := map[string]bool{}
	for _, chID := range req.ChannelIDs {
		if seen[chID] {
			return domain.Publication{}, ErrInvalid
		}
		seen[chID] = true
		ch, err := s.Store.Channel(instanceID, chID)
		if err != nil {
			return domain.Publication{}, err
		}
		if ch.State != domain.ChannelOK || !ch.CanPost {
			return domain.Publication{}, fmt.Errorf("%w: channel %s not postable", ErrInvalid, ch.Title)
		}
		if req.DeleteAfterSec > 0 && !ch.CanDelete {
			return domain.Publication{}, fmt.Errorf("%w: channel %s lacks delete right", ErrInvalid, ch.Title)
		}
	}
	if req.IdempotencyKey == "" {
		req.IdempotencyKey = newID()
	}
	if req.Source == "" {
		req.Source = "manual"
		if req.ScheduledAt != nil {
			req.Source = "scheduled"
		}
	}
	pub := domain.Publication{
		ID: s.Store.NextID(instanceID, "pb"), InstanceID: instanceID,
		ContentID: req.ContentID, TemplateID: req.TemplateID, Source: req.Source,
		State: domain.PubQueued, ScheduledAt: req.ScheduledAt,
		DeleteAfterSec: req.DeleteAfterSec, IdempotencyKey: req.IdempotencyKey,
		CreatedBy: actorID, CreatedAt: s.now(),
	}
	if err := s.Store.PutPublication(pub); err != nil {
		return domain.Publication{}, err
	}
	for _, chID := range req.ChannelIDs {
		d := domain.Delivery{ID: s.Store.NextID(instanceID, "dl"), InstanceID: instanceID,
			PublicationID: pub.ID, ChannelID: chID, State: domain.DeliveryPending}
		if err := s.Store.PutDelivery(d); err != nil {
			return domain.Publication{}, err
		}
	}
	s.audit(instanceID, actorID, "post.publish", pub.ID)
	return pub, nil
}

// CancelPublication cancels a queued publication (not yet sending).
func (s *Service) CancelPublication(instanceID string, actorID int64, pubID string) error {
	if _, err := s.Actor(instanceID, actorID, domain.PermSchedule); err != nil {
		return err
	}
	pub, err := s.Store.Publication(instanceID, pubID)
	if err != nil {
		return err
	}
	if pub.State != domain.PubQueued {
		return ErrInvalid
	}
	pub.State = domain.PubCancelled
	if err := s.Store.PutPublication(pub); err != nil {
		return err
	}
	for _, d := range s.Store.DeliveriesOf(instanceID, pubID) {
		if d.State == domain.DeliveryPending {
			d.State = domain.DeliveryFailed
			d.LastErrorKind = "cancelled"
			_ = s.Store.PutDelivery(d)
		}
	}
	s.audit(instanceID, actorID, "post.cancel", pubID)
	return nil
}

// deliverySender is implemented by clients that bake the delivery id into
// callback data (the real HTTP client).
type deliverySender interface {
	SendForDelivery(ctx context.Context, msg telegram.Outgoing, deliveryID string) ([]int64, error)
}

// DeliverPending sends every due, claimable delivery of the instance.
// Claim-before-send + classified errors give: no duplicates on restart,
// 429 waits, permanent failures stop, unknown outcomes are reported and
// never blindly retried.
func (s *Service) DeliverPending(ctx context.Context, instanceID string) (sent, failed int) {
	now := s.now()
	for _, d := range s.Store.AllDeliveries(instanceID) {
		if d.State != domain.DeliveryPending {
			continue
		}
		pub, err := s.Store.Publication(instanceID, d.PublicationID)
		if err != nil || pub.State == domain.PubCancelled || pub.State == domain.PubMissed {
			continue
		}
		if pub.ScheduledAt != nil && now.Before(*pub.ScheduledAt) {
			continue // not due yet
		}
		if !s.Store.ClaimDelivery(instanceID, d.ID, now) {
			continue // another worker owns it
		}
		if s.deliverOne(ctx, instanceID, pub, d) {
			sent++
		} else {
			failed++
		}
		s.refreshPublicationState(instanceID, pub.ID)
	}
	return sent, failed
}

func (s *Service) deliverOne(ctx context.Context, instanceID string, pub domain.Publication, d domain.Delivery) bool {
	now := s.now()
	fail := func(kind string, state domain.DeliveryState, retryAt *time.Time) bool {
		d.State, d.LastErrorKind, d.RetryAfter = state, kind, retryAt
		_ = s.Store.PutDelivery(d)
		return false
	}
	ch, err := s.Store.Channel(instanceID, d.ChannelID)
	if err != nil {
		return fail("channel_gone", domain.DeliveryFailed, nil)
	}
	if ch.State != domain.ChannelOK || !ch.CanPost {
		return fail("not_admin", domain.DeliveryFailed, nil)
	}
	content, err := s.Store.Content(instanceID, pub.ContentID)
	if err != nil {
		return fail("content_gone", domain.DeliveryFailed, nil)
	}
	buttons, err := s.buttonsWithAds(ctx, instanceID, ch, content)
	if err != nil {
		// Free tier: the platform ad is mandatory. If the ad network
		// cannot be asked, wait and retry — never post ad-free by accident
		// and never show the owner a "mandatory ads" control.
		retry := now.Add(5 * time.Minute)
		return fail("ads_unavailable", domain.DeliveryPending, &retry)
	}
	settings, _ := s.Store.Settings(instanceID)
	text := RenderTemplate(content.Text, ch.Title, nil, now.Format("2006-01-02"))
	if ch.Signature != "" {
		text += "\n\n" + ch.Signature
	} else if settings.Signature != "" {
		text += "\n\n" + settings.Signature
	}
	msg := telegram.Outgoing{ChatID: ch.ChatID, Text: text, Media: content.Media,
		Buttons: buttons, Silent: content.Silent, ProtectContent: content.ProtectContent,
		PremiumEmoji: settings.PremiumEmoji}
	var ids []int64
	if ds, ok := s.TG.(deliverySender); ok {
		ids, err = ds.SendForDelivery(ctx, msg, d.ID)
	} else {
		ids, err = s.TG.Send(ctx, msg)
	}
	if err != nil {
		var rl *telegram.RateLimitError
		switch {
		case errors.As(err, &rl):
			retry := now.Add(rl.RetryAfter)
			return fail("rate_limited", domain.DeliveryPending, &retry)
		case errors.Is(err, telegram.ErrNotAdmin):
			_ = s.MarkChannelLost(ctx, instanceID, ch.ChatID, "send_forbidden")
			return fail("not_admin", domain.DeliveryFailed, nil)
		case errors.Is(err, telegram.ErrUnknown):
			return fail("unknown", domain.DeliveryUnknown, nil)
		default:
			return fail("permanent", domain.DeliveryFailed, nil)
		}
	}
	d.State = domain.DeliverySent
	d.MessageIDs = ids
	d.SentAt = &now
	d.RetryAfter = nil
	d.LastErrorKind = ""
	if pub.DeleteAfterSec > 0 {
		del := now.Add(time.Duration(pub.DeleteAfterSec) * time.Second)
		d.DeleteAt = &del
	}
	_ = s.Store.PutDelivery(d)
	s.event(ctx, bus.SubjectPostPublished, instanceID, map[string]any{
		"channel_id": ch.ID, "publication_id": pub.ID, "has_ad_button": len(buttons) > len(content.Buttons)})
	return true
}

func (s *Service) refreshPublicationState(instanceID, pubID string) {
	pub, err := s.Store.Publication(instanceID, pubID)
	if err != nil || pub.State == domain.PubCancelled || pub.State == domain.PubMissed {
		return
	}
	ds := s.Store.DeliveriesOf(instanceID, pubID)
	sent, failed, open := 0, 0, 0
	for _, d := range ds {
		switch d.State {
		case domain.DeliverySent, domain.DeliveryDeleted:
			sent++
		case domain.DeliveryFailed, domain.DeliveryUnknown:
			failed++
		default:
			open++
		}
	}
	switch {
	case open > 0 && sent+failed > 0:
		pub.State = domain.PubSending
	case open > 0:
		pub.State = domain.PubQueued
	case failed == 0:
		pub.State = domain.PubDone
	case sent == 0:
		pub.State = domain.PubFailed
	default:
		pub.State = domain.PubPartial
	}
	_ = s.Store.PutPublication(pub)
}

// Tick runs the scheduler + sweeper once: missed-policy for overdue
// one-off posts, recurrence runs (latest only, no burst of backlog),
// auto-delete of expired posts, then delivery of everything due.
func (s *Service) Tick(ctx context.Context, instanceID string) {
	now := s.now()
	settings, _ := s.Store.Settings(instanceID)
	for _, pub := range s.Store.Publications(instanceID) {
		if pub.State == domain.PubQueued && pub.ScheduledAt != nil && now.After(*pub.ScheduledAt) {
			if schedule.DecideMissed(settings.MissedPolicy, *pub.ScheduledAt, now) == schedule.MarkMissed {
				pub.State = domain.PubMissed
				_ = s.Store.PutPublication(pub)
				s.audit(instanceID, 0, "post.missed", pub.ID)
			}
		}
	}
	for _, rec := range s.Store.Recurrences(instanceID) {
		if rec.State != "active" || now.Before(rec.NextRunAt) {
			continue
		}
		s.runRecurrence(ctx, instanceID, rec, now)
	}
	s.SweepDeletes(ctx, instanceID)
	s.DeliverPending(ctx, instanceID)
}

func (s *Service) runRecurrence(ctx context.Context, instanceID string, rec domain.Recurrence, now time.Time) {
	tpl, err := s.Store.Template(instanceID, rec.TemplateID)
	if err != nil {
		rec.State = "done"
		_ = s.Store.PutRecurrence(rec)
		return
	}
	// Only the latest missed run fires; backlog never bursts.
	_, err = s.Publish(ctx, instanceID, rec.CreatedBy, PublishRequest{
		ContentID: tpl.ContentID, TemplateID: tpl.ID, ChannelIDs: rec.ChannelIDs,
		DeleteAfterSec: rec.DeleteAfterSec, Source: "recurring",
		IdempotencyKey: fmt.Sprintf("rec:%s:%d", rec.ID, rec.NextRunAt.Unix())})
	if err == nil {
		rec.RunsDone++
	}
	rec.LastRunAt = &now
	next, err := schedule.NextRun(rec.Rule, now)
	if err != nil || (rec.Rule.MaxRuns > 0 && rec.RunsDone >= rec.Rule.MaxRuns) {
		rec.State = "done"
	} else {
		rec.NextRunAt = next
	}
	_ = s.Store.PutRecurrence(rec)
}

// CreateRecurrence registers a repeating post (paid plans; free cap is 0).
func (s *Service) CreateRecurrence(ctx context.Context, instanceID string, actorID int64, templateID string, channelIDs []string, rule domain.RecurrenceRule, deleteAfterSec int64) (domain.Recurrence, error) {
	if _, err := s.Actor(instanceID, actorID, domain.PermSchedule); err != nil {
		return domain.Recurrence{}, err
	}
	if _, err := s.Store.Template(instanceID, templateID); err != nil {
		return domain.Recurrence{}, err
	}
	active := 0
	for _, r := range s.Store.Recurrences(instanceID) {
		if r.State == "active" {
			active++
		}
	}
	if active >= s.Limits(ctx, instanceID).Recurrences {
		return domain.Recurrence{}, ErrLimit
	}
	if rule.StartAt.IsZero() {
		rule.StartAt = s.now()
	}
	next, err := schedule.NextRun(rule, s.now().Add(-time.Second))
	if err != nil {
		return domain.Recurrence{}, ErrInvalid
	}
	rec := domain.Recurrence{ID: s.Store.NextID(instanceID, "rc"), InstanceID: instanceID,
		TemplateID: templateID, ChannelIDs: channelIDs, Rule: rule,
		DeleteAfterSec: deleteAfterSec, NextRunAt: next, State: "active",
		CreatedBy: actorID, CreatedAt: s.now()}
	return rec, s.Store.PutRecurrence(rec)
}

// SweepDeletes executes due auto-deletes. Already-gone messages are final,
// never retried forever.
func (s *Service) SweepDeletes(ctx context.Context, instanceID string) int {
	now := s.now()
	deleted := 0
	for _, d := range s.Store.AllDeliveries(instanceID) {
		if d.State != domain.DeliverySent || d.DeleteAt == nil || now.Before(*d.DeleteAt) {
			continue
		}
		if s.deleteDelivery(ctx, instanceID, d) == nil {
			deleted++
		}
	}
	return deleted
}

// DeletePublished manually deletes a sent post from its channel
// (confirmation happens in the UI before this is called).
func (s *Service) DeletePublished(ctx context.Context, instanceID string, actorID int64, deliveryID string) error {
	if _, err := s.Actor(instanceID, actorID, domain.PermSend); err != nil {
		return err
	}
	d, err := s.Store.Delivery(instanceID, deliveryID)
	if err != nil {
		return err
	}
	if d.State != domain.DeliverySent {
		return ErrInvalid
	}
	if err := s.deleteDelivery(ctx, instanceID, d); err != nil {
		return err
	}
	s.audit(instanceID, actorID, "post.delete", deliveryID)
	return nil
}

func (s *Service) deleteDelivery(ctx context.Context, instanceID string, d domain.Delivery) error {
	ch, err := s.Store.Channel(instanceID, d.ChannelID)
	if err != nil {
		return err
	}
	for _, mid := range d.MessageIDs {
		// A message already deleted by another admin is a final state.
		_ = s.TG.Delete(ctx, ch.ChatID, mid)
	}
	now := s.now()
	d.State = domain.DeliveryDeleted
	d.DeletedAt = &now
	return s.Store.PutDelivery(d)
}

// RecordClick counts a callback-button press. Admins' own clicks are not
// counted; per-user rate limit + window dedupe keep stats honest.
func (s *Service) RecordClick(instanceID, deliveryID, key string, telegramID int64) bool {
	if _, err := s.Store.Admin(instanceID, telegramID); err == nil {
		return false
	}
	d, err := s.Store.Delivery(instanceID, deliveryID)
	if err != nil || d.State != domain.DeliverySent {
		return false
	}
	now := s.now()
	if !s.limiter.allow(fmt.Sprintf("%s:click:%d:%s", instanceID, telegramID, deliveryID), 5, 0.1, now) {
		return false
	}
	for _, c := range s.Store.Clicks(instanceID, now.Add(-time.Minute)) {
		if c.DeliveryID == deliveryID && c.ButtonKey == key && c.TelegramID == telegramID {
			return false // dedupe window
		}
	}
	s.Store.AddClick(domain.Click{InstanceID: instanceID, DeliveryID: deliveryID,
		ButtonKey: key, TelegramID: telegramID, At: now})
	return true
}

// Stats is the honest MVP statistic: delivery + clicks. Channel views are
// not available from the Bot API and are never fabricated.
type Stats struct {
	Sent, Failed, Clicks, UniqueClickers int
}

// StatsSince aggregates delivery and click counts.
func (s *Service) StatsSince(instanceID string, since time.Time) Stats {
	var st Stats
	for _, d := range s.Store.AllDeliveries(instanceID) {
		if d.SentAt != nil && !d.SentAt.Before(since) {
			st.Sent++
		}
		if d.State == domain.DeliveryFailed || d.State == domain.DeliveryUnknown {
			st.Failed++
		}
	}
	uniq := map[int64]bool{}
	for _, c := range s.Store.Clicks(instanceID, since) {
		st.Clicks++
		uniq[c.TelegramID] = true
	}
	st.UniqueClickers = len(uniq)
	return st
}

// Preview sends the exact post to the admin's own chat before publishing.
func (s *Service) Preview(ctx context.Context, instanceID string, actorID int64, contentID string) error {
	if _, err := s.Actor(instanceID, actorID, domain.PermCompose); err != nil {
		return err
	}
	content, err := s.Store.Content(instanceID, contentID)
	if err != nil {
		return err
	}
	settings, _ := s.Store.Settings(instanceID)
	_, err = s.TG.Send(ctx, telegram.Outgoing{ChatID: actorID, Text: content.Text,
		Media: content.Media, Buttons: content.Buttons, PremiumEmoji: settings.PremiumEmoji})
	return err
}
