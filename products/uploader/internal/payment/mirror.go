package payment

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/uploader/internal/pay"
)

// The engine keeps the real data. The rows an earlier version reads are a copy,
// so that a rollback finds the same methods on and the same card, and what was
// copied is remembered, so that a change the earlier version made is told apart
// from a stale copy (takeback.go).

// mirrorKey is the settings row holding what was last written to, or read
// from, the old rows.
const mirrorKey = "pay.mirrored"

// mirroredKeys are what is remembered: the old rows kept in step, and a mark
// of each merchant key.
func mirroredKeys() []string {
	keys := []string{KeyCardNumber, KeyCardHolder, KeyTONAddr, KeyTRONAddr, KeyZPSandbox}
	for _, m := range pay.Offered {
		keys = append(keys, keyOn(m))
		if _, ok := keyField[m]; ok {
			keys = append(keys, secretMark(m))
		}
	}
	return keys
}

func (s *Service) remembered(ctx context.Context) (map[string]string, error) {
	raw, err := s.c.Store.Setting(ctx, mirrorKey)
	out := map[string]string{}
	if err != nil || raw == "" {
		return out, err
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("payment: read the mirrored settings: %w", err)
	}
	return out, nil
}

func (s *Service) remember(ctx context.Context, rows map[string]string) error {
	all, err := s.remembered(ctx)
	if err != nil {
		return err
	}
	for _, k := range mirroredKeys() {
		if v, ok := rows[k]; ok {
			all[k] = v
		}
	}
	raw, err := json.Marshal(all)
	if err != nil {
		return err
	}
	return s.c.Store.SetSetting(ctx, mirrorKey, string(raw))
}

// writeOld writes old rows and then remembers them: a stop in between leaves a
// row that differs from the memory only by what the engine holds already.
func (s *Service) writeOld(ctx context.Context, rows map[string]string) error {
	for _, k := range slices.Sorted(maps.Keys(rows)) {
		if err := s.c.Store.SetSetting(ctx, k, rows[k]); err != nil {
			return err
		}
	}
	return s.remember(ctx, rows)
}

// mirrorMethod writes the rows of an old method other than the card: whether
// it is on, and its address or sandbox flag. An earlier version knows nothing
// of the online switch, so a gateway that switch keeps back reads as off there,
// and a wallet without an address is off.
func (s *Service) mirrorMethod(ctx context.Context, m pay.Method) error {
	x, found, err := s.method(ctx, m)
	if err != nil || !found {
		return err
	}
	on := x.Enabled && (!m.Gateway() || s.Switched(ctx, payments.FeatureOnline))
	rows := map[string]string{}
	if key, ok := addressKey(m); ok {
		rows[key] = x.Values[payments.FieldAddress]
		on = on && rows[key] != ""
	}
	if m == pay.Zarinpal {
		rows[KeyZPSandbox] = b01(x.Values["sandbox"] == "1")
	}
	rows[keyOn(m)] = b01(on)
	return s.writeOld(ctx, rows)
}

// mirrorCard copies the first enabled card into the old rows. Without one the
// old card method is off and has no number.
func (s *Service) mirrorCard(ctx context.Context) error {
	x, found, err := s.method(ctx, pay.Card)
	if err != nil || !found {
		return err
	}
	cards, err := s.eng.Cards(ctx)
	if err != nil {
		return err
	}
	rows := map[string]string{KeyCardNumber: "", KeyCardHolder: "", keyOn(pay.Card): b01(false)}
	if first := firstEnabled(cards); first != nil {
		rows = map[string]string{KeyCardNumber: first.Number, KeyCardHolder: first.Holder, keyOn(pay.Card): b01(x.Enabled)}
	}
	return s.writeOld(ctx, rows)
}

// mirrorGateways rewrites the rows of the gateways that are on in the engine.
// One that is off there is left alone: its row may hold a wish made in chat for
// a key that is not there yet.
func (s *Service) mirrorGateways(ctx context.Context) error {
	for _, m := range pay.Offered {
		if !m.Gateway() {
			continue
		}
		x, found, err := s.method(ctx, m)
		if err != nil {
			return err
		}
		if found && x.Enabled {
			if err := s.mirrorMethod(ctx, m); err != nil {
				return err
			}
		}
	}
	return nil
}

// SwitchesChanged is told that a feature switch was turned.
func (s *Service) SwitchesChanged(ctx context.Context) {
	if s.eng == nil {
		return
	}
	if err := s.mirrorGateways(ctx); err != nil {
		s.c.Log.Error("mirror the online gateways", "err", err)
	}
}

func firstEnabled(cards []payments.Card) *payments.Card {
	if i := slices.IndexFunc(cards, func(c payments.Card) bool { return c.Enabled }); i >= 0 {
		return &cards[i]
	}
	return nil
}
