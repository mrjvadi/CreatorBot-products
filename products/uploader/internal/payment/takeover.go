package payment

import (
	"context"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/uploader/internal/pay"
)

// onlineSwitch is the settings row of the online gateways' feature switch.
const onlineSwitch = "feature." + payments.FeatureOnline

const importBatch = 200

// TakeOver moves what an earlier version kept (card, addresses, merchant keys,
// which methods are on, payment history) into the engine. It runs at every
// start: a method that exists is left alone, so what the owner changed since is
// never overwritten; what an older version changed or was paid after a rollback
// is taken up again. Of the old data only the mirrored rows are rewritten.
func (s *Service) TakeOver(ctx context.Context) error {
	if s.eng == nil {
		return nil
	}
	list, gatewayOn, err := s.earlierMethods(ctx)
	if err != nil {
		return err
	}
	if err := s.eng.Adopt(ctx, list); err != nil {
		return err
	}
	if gatewayOn {
		if err := s.switchOnlineOnce(ctx); err != nil {
			return err
		}
	}
	if err := s.syncOldRows(ctx); err != nil {
		return err
	}
	after, left := int64(0), 0
	for {
		batch, err := s.es.LegacyPayments(ctx, after, importBatch)
		if err != nil || len(batch) == 0 {
			if left > 0 {
				s.c.Log.Warn("earlier payments not taken over", "count", left)
			}
			return err
		}
		skipped, err := s.eng.Import(ctx, batch)
		if err != nil {
			return err
		}
		left += skipped
		after = batch[len(batch)-1].Payment.ID
	}
}

// syncOldRows takes back what an earlier version changed, then copies where
// the engine sends money to the places it reads.
func (s *Service) syncOldRows(ctx context.Context) error {
	if err := s.takeBack(ctx); err != nil {
		return err
	}
	cards, err := s.eng.Cards(ctx)
	if err != nil {
		return err
	}
	if len(cards) > 0 { // a number that was never taken over is not blanked
		if err := s.mirrorCard(ctx); err != nil {
			return err
		}
	}
	if err := s.mirrorPayees(ctx); err != nil {
		return err
	}
	return s.mirrorGateways(ctx)
}

// oldSettings reads the old settings rows, keeping the first error.
type oldSettings struct {
	read func(key string) (string, error)
	err  error
}

func (o *oldSettings) get(key string) string {
	v, err := o.read(key)
	if err != nil && o.err == nil {
		o.err = err
	}
	return v
}

// earlierMethods reads the old settings rows; gatewayOn is whether a gateway
// was switched on.
func (s *Service) earlierMethods(ctx context.Context) (list []payments.Adopted, gatewayOn bool, err error) {
	old := &oldSettings{read: func(k string) (string, error) { return s.c.Store.Setting(ctx, k) }}
	keys, err := s.es.GatewaySecretsSet(ctx)
	if err != nil {
		return nil, false, err
	}
	// the wallet had no method of its own: paying from the balance was on
	list = []payments.Adopted{{Kind: payments.KindWallet, Enabled: true}}
	for _, m := range pay.Offered {
		a, known, err := s.earlierMethod(ctx, m, old, keys)
		if err != nil {
			return nil, false, err
		}
		if known {
			list = append(list, a)
			gatewayOn = gatewayOn || m.Gateway() && a.Enabled
		}
	}
	return list, gatewayOn, old.err
}

// earlierMethod is one method as the old rows had it; known is false when
// there is nothing to take over.
func (s *Service) earlierMethod(ctx context.Context, m pay.Method, old *oldSettings, keys map[string]bool) (payments.Adopted, bool, error) {
	on := old.get(keyOn(m))
	a := payments.Adopted{Kind: string(m), Enabled: on == "1", Values: map[string]string{}}
	known := on != ""
	switch m {
	case pay.Card:
		if n := old.get(KeyCardNumber); n != "" {
			known, a.KeepOddCards = true, true
			a.Cards = []payments.CardInput{{Number: n, Holder: old.get(KeyCardHolder), Enabled: true}}
		}
	case pay.TONWal:
		a.Values[payments.FieldAddress] = old.get(KeyTONAddr)
		known = known || a.Values[payments.FieldAddress] != ""
	case pay.TRONWal:
		a.Values[payments.FieldAddress] = old.get(KeyTRONAddr)
		known = known || a.Values[payments.FieldAddress] != ""
	case pay.Zarinpal, pay.Zibal:
		if m == pay.Zarinpal && old.get(KeyZPSandbox) == "1" {
			a.Values["sandbox"] = "1"
		}
		if !keys[string(m)] {
			break
		}
		if !s.c.Box.Available() {
			return a, false, nil // taken over when the host has its key again
		}
		v, err := s.es.GatewaySecret(ctx, s.c.Box, string(m))
		if err != nil {
			s.c.Log.Warn("a merchant key cannot be read and was not taken over", "method", m)
			return a, false, nil
		}
		known, a.Secrets = true, map[string]string{keyField[m]: v}
	}
	return a, known, nil
}
