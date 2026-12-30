package payment

import (
	"context"
	"errors"
	"strings"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/kit/payments/card"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/uploader/internal/pay"
)

// GatewayKeys are the earlier store of merchant keys, still written for a
// rollback.
type GatewayKeys interface {
	GatewaySecret(ctx context.Context, box *secretbox.Box, method string) (string, error)
	GatewaySecretsSet(ctx context.Context) (map[string]bool, error)
	PutGatewaySecret(ctx context.Context, box *secretbox.Box, method, value string) error
	DeleteGatewaySecret(ctx context.Context, method string) error
}

// keyField is the form field a gateway keeps its merchant key in.
var keyField = map[pay.Method]string{pay.Zarinpal: "merchant_id", pay.Zibal: "merchant"}

// method is the engine's method of a kind; ok is false when there is none.
func (s *Service) method(ctx context.Context, m pay.Method) (payments.Method, bool, error) {
	x, err := s.eng.Method(ctx, string(m))
	if errors.Is(err, payments.ErrNotFound) {
		return payments.Method{}, false, nil
	}
	return x, err == nil, err
}

// editMethod changes one method, creating it (switched off) if there is none.
// Switching on one that is not configured yet leaves it off: the old setting
// remembers the wish and SetSecret or the address brings it on.
func (s *Service) editMethod(ctx context.Context, m pay.Method, change func(*payments.MethodInput)) error {
	old, _, err := s.method(ctx, m)
	if err != nil {
		return err
	}
	in := payments.MethodInput{Kind: string(m), Label: old.Label, Enabled: old.Enabled, Min: old.Min, Max: old.Max,
		Note: old.Note, MinAccountDays: old.MinAccountDays, AutoApproveMinutes: old.AutoApproveMinutes,
		Values: map[string]string{}, Version: old.Version}
	change(&in)
	_, err = s.eng.SaveMethod(ctx, in)
	if errors.Is(err, payments.ErrInvalid) && in.Enabled {
		in.Enabled = false
		_, err = s.eng.SaveMethod(ctx, in)
	}
	return errOf(err)
}

// patchValues are the methods a patch touches, with the fields it changes.
func patchValues(p SettingsPatch) map[pay.Method]map[string]string {
	values := map[pay.Method]map[string]string{}
	touch := func(m pay.Method) map[string]string {
		if values[m] == nil {
			values[m] = map[string]string{}
		}
		return values[m]
	}
	if p.TONAddress != nil {
		touch(pay.TONWal)[payments.FieldAddress] = strings.TrimSpace(*p.TONAddress)
	}
	if p.TRONAddress != nil {
		touch(pay.TRONWal)[payments.FieldAddress] = strings.TrimSpace(*p.TRONAddress)
	}
	if p.ZarinpalSandbox != nil {
		touch(pay.Zarinpal)["sandbox"] = b01(*p.ZarinpalSandbox)
	}
	for m := range p.On {
		touch(m)
	}
	if p.CardNumber != nil || p.CardHolder != nil {
		touch(pay.Card)
	}
	return values
}

// checkTypedCard refuses a number that cannot be a card; "" removes the card.
func checkTypedCard(number *string) error {
	if number == nil || strings.TrimSpace(*number) == "" {
		return nil
	}
	if _, err := card.Parse(strings.TrimSpace(*number)); err != nil {
		return invalid("the card number is wrong")
	}
	return nil
}

// applyMethods brings the engine's methods in line with a settings patch.
func (s *Service) applyMethods(ctx context.Context, p SettingsPatch) error {
	if s.eng == nil {
		return nil
	}
	values := patchValues(p)
	for _, m := range pay.Offered {
		v, touched := values[m]
		if !touched {
			continue
		}
		if m == pay.Card {
			if err := checkTypedCard(p.CardNumber); err != nil {
				return err
			}
		}
		if err := s.applyMethod(ctx, m, v, p); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) applyMethod(ctx context.Context, m pay.Method, values map[string]string, p SettingsPatch) error {
	on, chosen := p.On[m]
	if !chosen {
		v, err := s.c.Store.Setting(ctx, keyOn(m))
		if err != nil {
			return err
		}
		on = v == "1"
	}
	err := s.editMethod(ctx, m, func(in *payments.MethodInput) {
		in.Values = values
		if chosen || in.Version == 0 {
			in.Enabled = on
		}
	})
	if err != nil {
		return err
	}
	if m == pay.Card {
		if err := s.applyCard(ctx, p.CardNumber, p.CardHolder); err != nil {
			return err
		}
	}
	if chosen && on && m.Gateway() {
		return s.switchOnlineOnce(ctx)
	}
	return nil
}

// applyCard makes the chat's single card the first one of the list.
func (s *Service) applyCard(ctx context.Context, number, holder *string) error {
	cards, err := s.eng.Cards(ctx)
	if err != nil {
		return err
	}
	first := firstEnabled(cards)
	if number != nil && strings.TrimSpace(*number) == "" {
		if first == nil {
			return nil
		}
		_, err = s.eng.RemoveCard(ctx, first.ID)
		return errOf(err)
	}
	name := ""
	if first != nil {
		name = first.Holder
	}
	if holder != nil {
		name = strings.TrimSpace(*holder)
	}
	if number != nil {
		n, _ := card.Parse(*number)
		if first == nil || first.Number != n {
			return s.replaceCard(ctx, cards, first, n, name)
		}
	}
	if first == nil || first.Holder == name {
		return nil
	}
	_, err = s.eng.SaveCard(ctx, payments.CardInput{ID: first.ID, Holder: name, Bank: first.Bank, DailyCap: first.DailyCap, Enabled: true})
	return errOf(err)
}

// replaceCard drops the card shown so far and puts number in its place.
func (s *Service) replaceCard(ctx context.Context, cards []payments.Card, first *payments.Card, number, holder string) error {
	if first != nil {
		if _, err := s.eng.RemoveCard(ctx, first.ID); err != nil {
			return errOf(err)
		}
	}
	return s.useCard(ctx, cards, number, holder)
}

// switchOnlineOnce turns the online gateways' switch on if the owner never
// touched it: they are switching a gateway on.
func (s *Service) switchOnlineOnce(ctx context.Context) error {
	v, err := s.c.Store.Setting(ctx, onlineSwitch)
	if err != nil || v != "" {
		return err
	}
	return s.c.Store.SetSetting(ctx, onlineSwitch, "1")
}
