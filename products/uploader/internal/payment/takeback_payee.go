package payment

import (
	"context"
	"strings"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/uploader/internal/pay"
)

// secretMarks adds to now the fingerprints of the keys the earlier store holds;
// without the host's key there are none. An unreadable key has no mark.
func (s *Service) secretMarks(ctx context.Context, now map[string]string) error {
	if !s.c.Box.Available() {
		return nil
	}
	set, err := s.es.GatewaySecretsSet(ctx)
	if err != nil {
		return err
	}
	for m := range keyField {
		if !set[string(m)] {
			now[secretMark(m)] = ""
			continue
		}
		v, err := s.es.GatewaySecret(ctx, s.c.Box, string(m))
		if err != nil {
			s.c.Log.Warn("a merchant key cannot be read", "method", m)
			continue
		}
		now[secretMark(m)] = fingerprint(v)
	}
	return nil
}

// takeBackPayees applies the addresses, the sandbox flag and the merchant keys
// an earlier version changed.
func (s *Service) takeBackPayees(ctx context.Context, was, now map[string]string) error {
	changed := func(k string) bool {
		old, known := was[k]
		v, read := now[k]
		return known && (read || !strings.HasPrefix(k, secretPrefix)) && old != v
	}
	for _, m := range pay.Offered {
		if key, ok := addressKey(m); ok && changed(key) {
			if err := s.takeBackAddress(ctx, m, strings.TrimSpace(now[key]), now); err != nil {
				return err
			}
		}
		if _, ok := keyField[m]; ok && changed(secretMark(m)) {
			if err := s.takeBackKey(ctx, m, now[secretMark(m)] != ""); err != nil {
				return err
			}
		}
	}
	if !changed(KeyZPSandbox) {
		return nil
	}
	return s.editMethod(ctx, pay.Zarinpal, func(in *payments.MethodInput) {
		in.Values["sandbox"] = b01(now[KeyZPSandbox] == "1")
	})
}

// takeBackAddress moves a wallet to the new address. An address that was
// removed or cannot be one switches the method off on both sides: money must
// not go on to the replaced one.
func (s *Service) takeBackAddress(ctx context.Context, m pay.Method, address string, now map[string]string) error {
	if addrRe.MatchString(address) {
		return s.editMethod(ctx, m, func(in *payments.MethodInput) { in.Values[payments.FieldAddress] = address })
	}
	if address != "" {
		s.c.Log.Error("the address saved by an earlier version is not usable: the method is switched off", "method", m)
	}
	if err := s.editMethod(ctx, m, func(in *payments.MethodInput) {
		in.Values[payments.FieldAddress], in.Enabled = "", false
	}); err != nil {
		return err
	}
	key, _ := addressKey(m)
	now[key], now[keyOn(m)] = "", b01(false)
	return s.writeOld(ctx, map[string]string{key: "", keyOn(m): b01(false)})
}

func (s *Service) takeBackKey(ctx context.Context, m pay.Method, set bool) error {
	field := keyField[m]
	if !set {
		return s.editMethod(ctx, m, func(in *payments.MethodInput) { in.Clear, in.Enabled = []string{field}, false })
	}
	v, err := s.es.GatewaySecret(ctx, s.c.Box, string(m))
	if err != nil {
		return err
	}
	return s.editMethod(ctx, m, func(in *payments.MethodInput) { in.Values[field] = v })
}
