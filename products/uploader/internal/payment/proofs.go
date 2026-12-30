package payment

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
)

var hashRe = regexp.MustCompile(`^[A-Za-z0-9+/=_-]{16,128}$`)

// ErrDuplicateRef means the reference was used by another payment.
var ErrDuplicateRef = errors.New("this reference was already submitted")

// ErrReceiptRequired means a card-to-card payment is proved by a photo of the
// receipt, not by typed text.
var ErrReceiptRequired = fmt.Errorf("%w: send a photo of the receipt", ErrInvalid)

// SubmitReceipt records the receipt photo (or image document) a card payer
// sent, and shows it to the admins. The same picture (by Telegram's
// file_unique_id) is refused a second time.
func (s *Service) SubmitReceipt(ctx context.Context, id, user int64, fileID, uniqueID, kind string) (store.Payment, error) {
	if fileID == "" || uniqueID == "" || (kind != "photo" && kind != "document") {
		return store.Payment{}, invalid("the receipt looks wrong")
	}
	p0, err := s.c.Store.Payment(ctx, id)
	if err != nil {
		return store.Payment{}, err
	}
	if p0.TelegramID != user || p0.Method != pay.Card || !takesProof(p0) || s.eng == nil {
		return store.Payment{}, ErrNotFound
	}
	if _, err := s.eng.SubmitReceipt(ctx, id, user, fileID, uniqueID, kind); err != nil {
		return store.Payment{}, proofError(err)
	}
	return s.c.Store.Payment(ctx, id)
}

// Submit records the payer's transaction hash on their pending crypto payment
// and tells the admins. A hash used before is refused.
func (s *Service) Submit(ctx context.Context, id, user int64, ref string) (store.Payment, error) {
	ref = strings.TrimSpace(ref)
	p0, err := s.c.Store.Payment(ctx, id)
	if err != nil {
		return store.Payment{}, err
	}
	if p0.TelegramID != user || !p0.Method.Manual() || !takesProof(p0) || s.eng == nil {
		return store.Payment{}, ErrNotFound
	}
	if p0.Method == pay.Card {
		return store.Payment{}, ErrReceiptRequired
	}
	if !hashRe.MatchString(ref) {
		return store.Payment{}, invalid("the reference looks wrong")
	}
	if _, err := s.eng.SubmitHash(ctx, id, user, ref); err != nil {
		return store.Payment{}, proofError(err)
	}
	return s.c.Store.Payment(ctx, id)
}

// proofError: a payment that takes no proof any more is not the payer's to
// attach to.
func proofError(err error) error {
	err = errOf(err)
	if errors.Is(err, store.ErrNotPending) {
		return ErrNotFound
	}
	return err
}
