package service

import (
	"context"
	"strings"

	"github.com/mrjvadi/products/shop-support/internal/domain"
	"github.com/mrjvadi/products/shop-support/internal/ports"
	"github.com/mrjvadi/products/shop-support/internal/security"
)

// OpenTicket creates a support ticket for a buyer, optionally linked to
// one of their own orders.
func (s *Service) OpenTicket(ctx context.Context, instance string, buyer int64, subject, text, orderID string) (domain.Ticket, error) {
	subject, err := security.CleanText(subject, 120)
	if err != nil {
		return domain.Ticket{}, ErrInvalid
	}
	text, err = security.CleanText(text, 4000)
	if err != nil {
		return domain.Ticket{}, ErrInvalid
	}
	if orderID != "" {
		if _, err := s.Order(instance, orderID, buyer); err != nil {
			return domain.Ticket{}, err // cannot attach someone else's order
		}
	}
	now := s.now()
	t := domain.Ticket{
		ID: s.Store.NextID(instance, "t"), InstanceID: instance, BuyerID: buyer,
		Subject: subject, OrderID: orderID, Status: domain.TicketOpen,
		Priority: "normal", CreatedAt: now, UpdatedAt: now,
		Messages: []domain.TicketMessage{{From: "buyer", Text: text, At: now}},
	}
	s.Store.PutTicket(t)
	s.TouchBuyer(instance, buyer, "")
	s.emit(ctx, ports.Event{InstanceID: instance, Type: "shop.ticket.opened", BuyerID: buyer, RefID: t.ID})
	return t, nil
}

// ReplyTicket appends a message. from is "buyer" (ownership enforced) or
// "owner" (panel/bot admin path). Owner replies are delivered to the
// buyer as a NEW Telegram message by the caller (durable result).
func (s *Service) ReplyTicket(ctx context.Context, instance, ticketID, from string, buyer int64, text string) (domain.Ticket, error) {
	t, ok := s.Store.Ticket(instance, ticketID)
	if !ok || (from == "buyer" && t.BuyerID != buyer) {
		return domain.Ticket{}, ErrNotFound
	}
	if t.Status == domain.TicketClosed {
		return domain.Ticket{}, ErrState
	}
	if len(t.Messages) >= MaxTicketMsgs {
		return domain.Ticket{}, ErrInvalid
	}
	text, err := security.CleanText(text, 4000)
	if err != nil {
		return domain.Ticket{}, ErrInvalid
	}
	t.Messages = append(t.Messages, domain.TicketMessage{From: from, Text: text, At: s.now()})
	t.UpdatedAt = s.now()
	if from == "owner" {
		t.Status = domain.TicketAnswered
	} else {
		t.Status = domain.TicketOpen
	}
	s.Store.PutTicket(t)
	if from == "owner" {
		s.emit(ctx, ports.Event{InstanceID: instance, Type: "shop.ticket.answered", BuyerID: t.BuyerID, RefID: t.ID})
	}
	return t, nil
}

// CloseTicket closes a ticket; the buyer may then rate it (CSAT 1..5).
func (s *Service) CloseTicket(ctx context.Context, instance, ticketID string) (domain.Ticket, error) {
	t, ok := s.Store.Ticket(instance, ticketID)
	if !ok {
		return domain.Ticket{}, ErrNotFound
	}
	t.Status = domain.TicketClosed
	t.UpdatedAt = s.now()
	s.Store.PutTicket(t)
	s.emit(ctx, ports.Event{InstanceID: instance, Type: "shop.ticket.closed", BuyerID: t.BuyerID, RefID: t.ID})
	return t, nil
}

// RateTicket records the buyer's CSAT score on their closed ticket.
func (s *Service) RateTicket(instance, ticketID string, buyer int64, score int) error {
	t, ok := s.Store.Ticket(instance, ticketID)
	if !ok || t.BuyerID != buyer {
		return ErrNotFound
	}
	if score < 1 || score > 5 || t.Status != domain.TicketClosed {
		return ErrInvalid
	}
	t.CSAT = score
	s.Store.PutTicket(t)
	return nil
}

// Tickets lists tickets (buyer=0 => owner inbox).
func (s *Service) Tickets(instance string, buyer int64) []domain.Ticket {
	return s.Store.Tickets(instance, buyer)
}

// Ticket returns one ticket with ownership enforcement for buyers.
func (s *Service) Ticket(instance, ticketID string, buyer int64) (domain.Ticket, error) {
	t, ok := s.Store.Ticket(instance, ticketID)
	if !ok || (buyer != 0 && t.BuyerID != buyer) {
		return domain.Ticket{}, ErrNotFound
	}
	return t, nil
}

// SplitSubject splits a buyer's single message into subject + body:
// first line is the subject when the message has more than one line.
func SplitSubject(text string) (subject, body string) {
	text = strings.TrimSpace(text)
	if i := strings.Index(text, "\n"); i > 0 {
		return strings.TrimSpace(text[:i]), strings.TrimSpace(text[i+1:])
	}
	if len([]rune(text)) > 60 {
		return string([]rune(text)[:60]) + "…", text
	}
	return text, text
}
