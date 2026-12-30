package payment

import (
	"context"
	"errors"
	"strings"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/kit/payments/card"
	"github.com/mrjvadi/products/uploader/internal/pay"
)

// errOldCard: an earlier version saved a card number the engine cannot take.
var errOldCard = errors.New("payment: the earlier card number is not usable")

// takeBack applies to the engine what an earlier version changed in the old
// rows since they were last written, once. Rows never written or read before
// are no change: they are only remembered.
func (s *Service) takeBack(ctx context.Context) error {
	was, err := s.remembered(ctx)
	if err != nil {
		return err
	}
	now, err := s.es.SettingsByKeys(ctx, mirroredKeys())
	if err != nil {
		return err
	}
	if err := s.secretMarks(ctx, now); err != nil {
		return err
	}
	// where money goes first, so that the switches below meet the new payee
	if err := s.takeBackPayees(ctx, was, now); err != nil {
		return err
	}
	cardChanged, err := s.takeBackCard(ctx, was, now)
	if errors.Is(err, errOldCard) {
		// money must not go on to the card the owner replaced
		s.c.Log.Error("the card saved by an earlier version is not usable: card payments are switched off")
		now[keyOn(pay.Card)], cardChanged = b01(false), true
	} else if err != nil {
		return err
	}
	if err := s.takeBackSwitches(ctx, was, now, cardChanged); err != nil {
		return err
	}
	all := map[string]string{}
	for _, k := range mirroredKeys() {
		// a key mark is absent when the keys cannot be read now
		if v, ok := now[k]; ok || !strings.HasPrefix(k, secretPrefix) {
			all[k] = v
		}
	}
	return s.remember(ctx, all)
}

// takeBackSwitches applies the methods an earlier version switched on or off;
// a new card number brings the card's switch with it.
func (s *Service) takeBackSwitches(ctx context.Context, was, now map[string]string, cardChanged bool) error {
	for _, m := range pay.Offered {
		old, known := was[keyOn(m)]
		changed := known && old != now[keyOn(m)]
		if !changed && (m != pay.Card || !cardChanged) {
			continue
		}
		on := now[keyOn(m)] == "1"
		if err := s.editMethod(ctx, m, func(in *payments.MethodInput) { in.Enabled = on }); err != nil {
			return err
		}
		if on && m.Gateway() {
			if err := s.switchOnlineOnce(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

// takeBackCard brings the engine's cards in line with the earlier version's
// single card; changed says its number is another one now.
func (s *Service) takeBackCard(ctx context.Context, was, now map[string]string) (changed bool, err error) {
	old, known := was[KeyCardNumber]
	number, holder := strings.TrimSpace(now[KeyCardNumber]), strings.TrimSpace(now[KeyCardHolder])
	changed = known && old != now[KeyCardNumber]
	if !changed && (!known || was[KeyCardHolder] == now[KeyCardHolder] || number == "") {
		return false, nil
	}
	cards, err := s.eng.Cards(ctx)
	if err != nil {
		return false, err
	}
	if number == "" {
		return true, s.dropCard(ctx, cards, old)
	}
	n, err := card.Parse(number)
	if err != nil {
		return false, errOldCard
	}
	if err := s.useCard(ctx, cards, n, holder); err != nil {
		return false, err
	}
	if changed && cardDigits(old) != n {
		err = s.dropCard(ctx, cards, old)
	}
	return changed, err
}

// useCard makes number the first card on the list, adding it if it is new.
func (s *Service) useCard(ctx context.Context, cards []payments.Card, number, holder string) error {
	if _, found, err := s.method(ctx, pay.Card); err != nil {
		return err
	} else if !found {
		if err := s.editMethod(ctx, pay.Card, func(*payments.MethodInput) {}); err != nil {
			return err
		}
	}
	in := payments.CardInput{Number: number, Holder: holder, Enabled: true}
	for _, c := range cards {
		if c.Number == number {
			in = payments.CardInput{ID: c.ID, Holder: holder, Bank: c.Bank, DailyCap: c.DailyCap, Enabled: true}
		}
	}
	id, err := s.eng.SaveCard(ctx, in)
	if err != nil {
		return errOf(err)
	}
	if in.ID != 0 {
		id = in.ID
	}
	return errOf(s.eng.OrderCards(ctx, []int64{id}))
}

// dropCard removes (or, once shown, switches off) the card with that number.
func (s *Service) dropCard(ctx context.Context, cards []payments.Card, number string) error {
	for _, c := range cards {
		if c.Number == cardDigits(number) {
			_, err := s.eng.RemoveCard(ctx, c.ID)
			return errOf(err)
		}
	}
	return nil
}

// cardDigits is a typed card number as the engine stores it.
func cardDigits(typed string) string {
	if n, err := card.Parse(typed); err == nil {
		return n
	}
	return strings.TrimSpace(typed)
}
