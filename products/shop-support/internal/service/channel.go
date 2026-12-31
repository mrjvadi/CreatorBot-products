package service

import (
	"context"

	"github.com/mrjvadi/products/shop-support/internal/domain"
	"github.com/mrjvadi/products/shop-support/internal/ports"
)

// LinkChannel connects the owner's own shop channel. Both conditions are
// mandatory: the bot must be an admin of the channel (verified by the
// caller via getChatAdministrators / my_chat_member) and the owner must
// have confirmed ownership. There is no import from channels the owner
// does not control, and no unsolicited messaging — ever.
func (s *Service) LinkChannel(ctx context.Context, instance string, channelID int64, botIsAdmin, ownerConfirmed bool) error {
	if channelID == 0 || !botIsAdmin || !ownerConfirmed {
		return ErrForbidden
	}
	s.Store.PutChannelLink(domain.ChannelLink{
		InstanceID: instance, ChannelID: channelID,
		BotIsAdmin: true, OwnerConfirmed: true, LinkedAt: s.now(),
	})
	s.emit(ctx, ports.Event{InstanceID: instance, Type: "shop.channel.connected", RefID: "channel"})
	return nil
}

// IngestChannelPost turns one new channel_post update into a product
// DRAFT. It only accepts posts from a linked channel where the bot is
// admin; duplicates (re-delivered updates) return the existing draft.
// The draft is never published automatically.
func (s *Service) IngestChannelPost(ctx context.Context, instance string, channelID, postID int64, postText string) (domain.ImportDraft, error) {
	link, ok := s.Store.ChannelLink(instance, channelID)
	if !ok || !link.BotIsAdmin || !link.OwnerConfirmed {
		return domain.ImportDraft{}, ErrForbidden
	}
	if existing, ok := s.Store.DraftByPost(instance, channelID, postID); ok {
		return existing, nil
	}
	ex, err := s.Extractor.Extract(ctx, instance, postText)
	if err != nil {
		return domain.ImportDraft{}, err
	}
	// Schema-validate extractor output: untrusted post text must not be
	// able to smuggle a negative/absurd price or empty title through.
	if ex.Title == "" || (ex.Price != nil && *ex.Price < 0) {
		return domain.ImportDraft{}, ErrInvalid
	}
	d := domain.ImportDraft{
		ID: s.Store.NextID(instance, "d"), InstanceID: instance,
		ChannelID: channelID, PostID: postID, Title: ex.Title, Desc: ex.Desc,
		Price: ex.Price, Currency: ex.Currency, Missing: ex.Missing,
		Status: "pending", CreatedAt: s.now(),
	}
	if d.Currency == "" {
		d.Currency = s.Settings(instance).Shop.Currency
	}
	s.Store.PutDraft(d)
	s.emit(ctx, ports.Event{InstanceID: instance, Type: "shop.import.draft_ready", RefID: d.ID})
	return d, nil
}

// Drafts lists import drafts for the owner's approval queue.
func (s *Service) Drafts(instance, status string) []domain.ImportDraft {
	return s.Store.Drafts(instance, status)
}

// ApproveDraft publishes a draft as a product. The owner supplies/confirms
// price, stock and delivery at approval time; a draft without a price
// cannot be published until the owner sets one.
func (s *Service) ApproveDraft(ctx context.Context, instance, draftID string, price *int64, stock int, delivery string) (domain.Product, error) {
	d, ok := s.Store.Draft(instance, draftID)
	if !ok {
		return domain.Product{}, ErrNotFound
	}
	if d.Status != "pending" {
		return domain.Product{}, ErrState
	}
	finalPrice := d.Price
	if price != nil {
		finalPrice = price
	}
	if finalPrice == nil {
		return domain.Product{}, ErrInvalid // owner must set the price
	}
	p, err := s.CreateProduct(ctx, instance, ProductInput{
		TitleFA: d.Title, DescFA: d.Desc, Price: *finalPrice,
		Currency: d.Currency, Stock: stock, Delivery: delivery, Publish: true,
	})
	if err != nil {
		return domain.Product{}, err
	}
	p.Source = domain.SourceChannel
	p.SourceChannelID = d.ChannelID
	p.SourcePostID = d.PostID
	s.Store.PutProduct(p)
	d.Status = "approved"
	d.ProductID = p.ID
	s.Store.PutDraft(d)
	return p, nil
}

// RejectDraft discards a draft.
func (s *Service) RejectDraft(instance, draftID string) error {
	d, ok := s.Store.Draft(instance, draftID)
	if !ok {
		return ErrNotFound
	}
	d.Status = "rejected"
	s.Store.PutDraft(d)
	return nil
}
