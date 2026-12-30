package payment

import (
	"context"
	"strconv"
	"strings"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/uploader/internal/lang"
	"github.com/mrjvadi/products/uploader/internal/pay"
)

// Settings reads the payment settings as the chat screens show them.
func (s *Service) Settings(ctx context.Context) (Settings, error) {
	st := Settings{On: map[pay.Method]bool{}}
	get := func(k string) string {
		v, err := s.c.Store.Setting(ctx, k)
		if err != nil {
			s.c.Log.Warn("read payment setting", "key", k, "err", err)
		}
		return v
	}
	st.FreeQuota, _ = strconv.Atoi(get(KeyFreeQuota))
	if s.eng == nil {
		return st, nil
	}
	methods, err := s.eng.Methods(ctx)
	if err != nil {
		return st, err
	}
	have := map[pay.Method]bool{}
	for _, m := range methods {
		k := pay.Method(m.Kind)
		have[k], st.On[k] = true, m.Enabled
		switch k {
		case pay.TONWal:
			st.TONAddress = m.Values[payments.FieldAddress]
		case pay.TRONWal:
			st.TRONAddress = m.Values[payments.FieldAddress]
		case pay.Zarinpal:
			st.ZarinpalSandbox = m.Values["sandbox"] == "1" || m.Values["sandbox"] == "true"
		}
		// switched on in chat before it was configured
		if !m.Enabled && get(keyOn(k)) == "1" && !s.configured(ctx, m) {
			st.On[k] = true
		}
	}
	for _, k := range pay.Offered {
		if !have[k] {
			st.On[k] = get(keyOn(k)) == "1"
		}
	}
	cards, err := s.eng.Cards(ctx)
	if err != nil {
		return st, err
	}
	for _, c := range cards {
		if c.Enabled {
			st.CardNumber, st.CardHolder = c.Number, c.Holder
			break
		}
	}
	return st, nil
}

// configured reports whether a method has what it needs, switched on or not.
func (s *Service) configured(ctx context.Context, m payments.Method) bool {
	_, reason, err := s.eng.Ready(ctx, m)
	if err != nil {
		s.c.Log.Warn("method readiness", "kind", m.Kind, "err", err)
		return false
	}
	return reason == "" || reason == payments.ReasonOff
}

// SetSecret stores a gateway merchant key (write-only). Refused without the
// host's encryption key.
func (s *Service) SetSecret(ctx context.Context, m pay.Method, value string) error {
	field, ok := keyField[m]
	if !ok || s.es == nil {
		return invalid("only zarinpal and zibal have a merchant key")
	}
	value = strings.TrimSpace(value)
	if strings.ContainsAny(value, " \n\r\t\"'<>") {
		return invalid("the merchant key must not contain spaces or quotes")
	}
	if err := s.es.PutGatewaySecret(ctx, s.c.Box, string(m), value); err != nil {
		return err
	}
	wish, err := s.c.Store.Setting(ctx, keyOn(m))
	if err != nil {
		return err
	}
	if err := s.editMethod(ctx, m, func(in *payments.MethodInput) {
		in.Values[field] = value
		in.Enabled = in.Enabled || wish == "1"
	}); err != nil {
		return err
	}
	return s.mirrorSecret(ctx, m, false)
}

// ClearSecret removes a stored merchant key; the gateway goes off with it.
func (s *Service) ClearSecret(ctx context.Context, m pay.Method) error {
	field, ok := keyField[m]
	if !ok || s.es == nil {
		return invalid("only zarinpal and zibal have a merchant key")
	}
	if err := s.es.DeleteGatewaySecret(ctx, string(m)); err != nil {
		return err
	}
	if _, found, err := s.method(ctx, m); err != nil || !found {
		return err
	}
	if err := s.editMethod(ctx, m, func(in *payments.MethodInput) {
		in.Clear, in.Enabled = []string{field}, false
	}); err != nil {
		return err
	}
	return s.mirrorSecret(ctx, m, true)
}

// KeyAvailable reports whether the host has an encryption key (the panel
// disables the secret fields and says why when not).
func (s *Service) KeyAvailable() bool { return s.c.Box.Available() }

// Ready says, per method, whether it is switched on AND configured.
func (s *Service) Ready(ctx context.Context) (on, ready map[pay.Method]bool, err error) {
	st, err := s.Settings(ctx)
	if err != nil {
		return nil, nil, err
	}
	ready = map[pay.Method]bool{}
	if s.eng == nil {
		return st.On, ready, nil
	}
	methods, err := s.eng.Methods(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, m := range methods {
		ready[pay.Method(m.Kind)] = s.configured(ctx, m) && (m.Kind != payments.KindStars || s.c.Stars != nil)
	}
	return st.On, ready, nil
}

// MethodsFor lists the methods a user may pick to pay in a currency: on,
// configured and in the owner's order. The wallet is offered apart.
func (s *Service) MethodsFor(ctx context.Context, c pay.Currency) ([]pay.Method, error) {
	if s.eng == nil {
		return nil, nil
	}
	methods, err := s.eng.Methods(ctx)
	if err != nil {
		return nil, err
	}
	var out []pay.Method
	for _, m := range methods {
		ok, _, err := s.eng.Ready(ctx, m)
		if err != nil {
			return nil, err
		}
		if ok && m.Kind != payments.KindWallet && s.takes(m, c) {
			out = append(out, pay.Method(m.Kind))
		}
	}
	return out, nil
}

// takes reports whether a method can pay a price in c.
func (s *Service) takes(m payments.Method, c pay.Currency) bool {
	crypto := c == pay.TON || c == pay.TRON
	switch m.Kind {
	case payments.KindCard:
		return !crypto && c != pay.XTR
	case payments.KindTON:
		return c == pay.TON
	case payments.KindTRON:
		return c == pay.TRON
	case payments.KindStars:
		return s.c.Stars != nil && (c == pay.XTR || !crypto && m.Values[payments.FieldRate] != "" && m.Values[payments.FieldRate] != "0")
	}
	return c == pay.IRT
}

// Methods lists the methods a user may pick for a plan.
func (s *Service) Methods(ctx context.Context, p pay.Plan) ([]pay.Method, error) {
	return s.MethodsFor(ctx, p.Currency)
}

// WalletOn reports whether the owner lets people pay from their balance.
func (s *Service) WalletOn(ctx context.Context) bool {
	if s.eng == nil {
		return true
	}
	m, found, err := s.method(ctx, pay.Wallet)
	if err != nil {
		s.c.Log.Warn("read the wallet method", "err", err)
		return false
	}
	return !found || m.Enabled
}

// MethodName is what people see a method called: the owner's label, the
// built-in name or the gateway's.
func (s *Service) MethodName(m pay.Method) string {
	if s.eng != nil {
		if x, err := s.eng.Method(context.Background(), string(m)); err == nil && x.Label != "" {
			return x.Label
		}
	}
	if name := m.Fa(); name != string(m) {
		return name
	}
	return lang.Pay().Printer(kitlang.Default).T("pay." + string(m) + ".label")
}

// SecretsSet reports which gateways have a key stored, never the key.
func (s *Service) SecretsSet(ctx context.Context) (map[string]bool, error) {
	if s.es == nil {
		return map[string]bool{}, nil
	}
	return s.es.GatewaySecretsSet(ctx)
}
