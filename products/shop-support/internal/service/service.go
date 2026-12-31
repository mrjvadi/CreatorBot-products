// Package service is the shop-support business logic: catalog, cart,
// orders, support tickets, channel import and CRM events. It depends only
// on ports (NATS bus, kit/payments adapter, plan, extractor) and the
// store; Telegram and HTTP live in the bot/panel packages.
package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mrjvadi/products/shop-support/internal/domain"
	"github.com/mrjvadi/products/shop-support/internal/ports"
	"github.com/mrjvadi/products/shop-support/internal/store"
)

// Errors are stable and safe to map to localized user text.
var (
	ErrNotFound    = errors.New("shop: not found")
	ErrOutOfStock  = errors.New("shop: out of stock")
	ErrPlanLimit   = errors.New("shop: plan limit reached")
	ErrPlanUnknown = errors.New("shop: plan unavailable") // fail-closed
	ErrInvalid     = errors.New("shop: invalid input")
	ErrForbidden   = errors.New("shop: forbidden")
	ErrState       = errors.New("shop: wrong state")
)

// Resource caps (independent of plan): abuse and runaway-cost guards.
const (
	MaxCartLines    = 50
	MaxQtyPerLine   = 100
	MaxTicketMsgs   = 200
	MaxStockPerItem = 10000
)

// Service wires the dependencies.
type Service struct {
	Store     *store.Memory
	Bus       ports.Bus
	Plans     ports.PlanProvider
	Pay       ports.PayEngine
	Extractor ports.Extractor
	Now       func() time.Time
}

// New builds a Service with a real clock.
func New(st *store.Memory, bus ports.Bus, plans ports.PlanProvider, pay ports.PayEngine, ex ports.Extractor) *Service {
	return &Service{Store: st, Bus: bus, Plans: plans, Pay: pay, Extractor: ex, Now: time.Now}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// emit publishes a CRM event on NATS. Event ids are instance+type+ref+
// timestamp so consumers can dedupe; publishing failure never blocks the
// buyer's flow but is returned to callers that care (none in MVP paths
// where money already moved — those log upstream).
func (s *Service) emit(ctx context.Context, ev ports.Event) {
	ev.EventID = fmt.Sprintf("%s:%s:%s:%d", ev.InstanceID, ev.Type, ev.RefID, s.now().UnixNano())
	_ = s.Bus.Publish(ctx, ev.Type, ev)
}

// plan reads the subscription plan, fail-closed: any error or inactive
// plan blocks selling actions (checkout, publishing). Browsing and
// support stay available so buyers are never stranded.
func (s *Service) plan(ctx context.Context, instance string) (ports.Plan, error) {
	p, err := s.Plans.Plan(ctx, instance)
	if err != nil || !p.Active {
		return ports.Plan{}, ErrPlanUnknown
	}
	return p, nil
}

// Plan exposes the plan for display (free tier => platform ads required;
// the bot shows ads through the existing ads network, never a
// "mandatory ads" label to the buyer).
func (s *Service) Plan(ctx context.Context, instance string) (ports.Plan, error) {
	return s.plan(ctx, instance)
}

// TouchBuyer upserts the CRM record on any buyer interaction.
func (s *Service) TouchBuyer(instance string, telegramID int64, lang string) domain.Buyer {
	now := s.now()
	b, ok := s.Store.Buyer(instance, telegramID)
	if !ok {
		b = domain.Buyer{InstanceID: instance, TelegramID: telegramID, Lang: lang, FirstSeen: now}
	}
	b.LastSeen = now
	if lang != "" {
		b.Lang = lang
	}
	s.Store.PutBuyer(b)
	return b
}

// Buyers lists CRM records of one instance (panel).
func (s *Service) Buyers(instance string) []domain.Buyer { return s.Store.Buyers(instance) }

// Settings returns grouped settings; UpdateSettings replaces them after
// validation. Same model in bot and panel.
func (s *Service) Settings(instance string) domain.Settings { return s.Store.Settings(instance) }

func (s *Service) UpdateSettings(instance string, set domain.Settings) error {
	if set.Shop.Currency == "" || len(set.Shop.Currency) > 8 {
		return ErrInvalid
	}
	if len(set.Support.CannedReplies) > 50 {
		return ErrInvalid
	}
	s.Store.PutSettings(instance, set)
	return nil
}
