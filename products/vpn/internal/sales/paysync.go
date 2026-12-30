package sales

import (
	"context"
	"errors"
	"strconv"

	"github.com/mrjvadi/products/kit/payments"
)

// syncMethods brings the engine's methods in line with the settings the bot's
// screens (and a previous version, after a rollback) write. It runs at start
// and before a payment is opened; it changes nothing when they agree.
func (s *Sales) syncMethods(ctx context.Context) error {
	cfg, err := s.settings(ctx)
	if err != nil {
		return err
	}
	// paying from the balance was always on; the others as the settings say
	if err := s.eng.Adopt(ctx, []payments.Adopted{{Kind: payments.KindWallet, Enabled: true}}); err != nil {
		return err
	}
	if err := s.eng.SetSingleCard(ctx, cfg.CardNumber, cfg.CardHolder); err != nil {
		return err
	}
	return s.syncStars(ctx, cfg.StarsRate)
}

func (s *Sales) syncStars(ctx context.Context, rate int64) error {
	m, err := s.eng.Method(ctx, payments.KindStars)
	values := map[string]string{payments.FieldRate: strconv.FormatInt(rate, 10)}
	switch {
	case errors.Is(err, payments.ErrNotFound):
		if rate <= 0 {
			return nil
		}
		return s.eng.Adopt(ctx, []payments.Adopted{{Kind: payments.KindStars, Enabled: true, Values: values}})
	case err != nil:
		return err
	}
	if m.Enabled == (rate > 0) && (rate <= 0 || m.Values[payments.FieldRate] == values[payments.FieldRate]) {
		return nil
	}
	if rate <= 0 {
		values = map[string]string{}
	}
	_, err = s.eng.SaveMethod(ctx, payments.MethodInput{Kind: payments.KindStars, Label: m.Label, Enabled: rate > 0, Min: m.Min,
		Max: m.Max, Note: m.Note, MinAccountDays: m.MinAccountDays, AutoApproveMinutes: m.AutoApproveMinutes,
		Values: values, Version: m.Version})
	if errors.Is(err, payments.ErrState) {
		return nil // another request saved it just now
	}
	return err
}
