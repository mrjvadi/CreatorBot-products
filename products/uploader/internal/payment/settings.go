package payment

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/mrjvadi/products/uploader/internal/pay"
)

// The payment methods live in the engine. These are the uploader's earlier
// settings calls (the bot's own admin screens use them) as a view over it; each
// change is also written to the old rows, so an older version of the bot, after
// a rollback, still sees what was set in chat.

// Setting keys (plain: card number and addresses are public payee details).
const (
	KeyCardNumber = "pay.card_number"
	KeyCardHolder = "pay.card_holder"
	KeyTONAddr    = "pay.ton_address"
	KeyTRONAddr   = "pay.tron_address"
	KeyFreeQuota  = "pay.free_quota"
	KeyZPSandbox  = "pay.zarinpal_sandbox"
)

func keyOn(m pay.Method) string { return "pay.on." + string(m) }

// Settings is the payment configuration without secrets.
type Settings struct {
	CardNumber, CardHolder, TONAddress, TRONAddress string
	On                                              map[pay.Method]bool
	FreeQuota                                       int
	ZarinpalSandbox                                 bool
}

type setting struct{ k, v string }

// SettingsPatch changes some settings; nil fields stay. Secrets are not here.
type SettingsPatch struct {
	CardNumber, CardHolder, TONAddress, TRONAddress *string
	On                                              map[pay.Method]bool
	FreeQuota                                       *int
	ZarinpalSandbox                                 *bool
}

var (
	cardRe = regexp.MustCompile(`^[0-9][0-9 -]{10,28}[0-9]$`)
	addrRe = regexp.MustCompile(`^[A-Za-z0-9_-]{20,100}$`)
)

// settingRows validates a patch and says which settings rows it writes.
func settingRows(p SettingsPatch) ([]setting, error) {
	w, err := payeeRows(p)
	if err != nil {
		return nil, err
	}
	if p.FreeQuota != nil {
		if *p.FreeQuota < 0 || *p.FreeQuota > 100000 {
			return nil, invalid("free quota must be 0-100000")
		}
		w = append(w, setting{KeyFreeQuota, strconv.Itoa(*p.FreeQuota)})
	}
	if p.ZarinpalSandbox != nil {
		w = append(w, setting{KeyZPSandbox, b01(*p.ZarinpalSandbox)})
	}
	for m, on := range p.On {
		if !m.Valid() {
			return nil, invalid("unknown method")
		}
		w = append(w, setting{keyOn(m), b01(on)})
	}
	return w, nil
}

// payeeRows are the card and the wallet addresses money is sent to.
func payeeRows(p SettingsPatch) ([]setting, error) {
	var w []setting
	for _, f := range []struct {
		v     *string
		k     string
		check func(string) bool
		wrong string
	}{
		{p.CardNumber, KeyCardNumber, cardRe.MatchString, "card number must be digits (12-30 characters)"},
		{p.CardHolder, KeyCardHolder, holderOK, "card holder name is too long"},
		{p.TONAddress, KeyTONAddr, addrRe.MatchString, "wallet address looks wrong"},
		{p.TRONAddress, KeyTRONAddr, addrRe.MatchString, "wallet address looks wrong"},
	} {
		if f.v == nil {
			continue
		}
		v := strings.TrimSpace(*f.v)
		if v != "" && !f.check(v) {
			return nil, invalid("%s", f.wrong)
		}
		w = append(w, setting{f.k, v})
	}
	return w, nil
}

func holderOK(v string) bool { return len([]rune(v)) <= 60 && !strings.ContainsAny(v, "\n\r<>") }

func b01(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// SaveSettings validates and stores a patch.
func (s *Service) SaveSettings(ctx context.Context, p SettingsPatch) error {
	rows, err := settingRows(p)
	if err != nil {
		return err
	}
	if err := s.applyMethods(ctx, p); err != nil {
		return err
	}
	written := map[string]string{}
	for _, x := range rows {
		written[x.k] = x.v
	}
	if err := s.writeOld(ctx, written); err != nil {
		return err
	}
	return s.mirrorSaved(ctx, p)
}

// mirrorSaved brings the rows just typed in chat back in line with what the
// engine does with them.
func (s *Service) mirrorSaved(ctx context.Context, p SettingsPatch) error {
	if s.eng == nil {
		return nil
	}
	if _, chosen := p.On[pay.Card]; chosen || p.CardNumber != nil || p.CardHolder != nil {
		cards, err := s.eng.Cards(ctx)
		if err != nil {
			return err
		}
		// with no card at all, "on" stays as a wish for the number to come
		if len(cards) > 0 || p.CardNumber != nil {
			if err := s.mirrorCard(ctx); err != nil {
				return err
			}
		}
	}
	for m := range patchValues(p) {
		if _, ok := addressKey(m); ok {
			if err := s.mirrorMethod(ctx, m); err != nil {
				return err
			}
		}
	}
	return s.mirrorGateways(ctx)
}
