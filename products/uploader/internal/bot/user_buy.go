package bot

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/kit/discount"

	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// The buying flow for everything that is not a plain plan pick: a series, one
// episode, a wallet top-up, and paying a plan from the balance. One callback
// family:
//
//	by:<what>             the options: balance button, the payment methods
//	by:<what>|w           pay from the wallet
//	by:<what>|m:<method>  open a payment with that method
//
// <what> is a token: p:<plan>  s:<series>  e:<series>:<code id>  t:<CUR>:<minor>
// Callback data stays within Telegram's 64 bytes (a code id is 17 characters).

func init() { RegisterCallback("by:", Callback{Run: buyCallback}) }

// buyTarget is what a token names.
type buyTarget struct {
	kind   pay.Kind
	plan   int64
	series int64
	code   string
	cur    pay.Currency
	amount int64
	quote  discount.Quote // the applied discount code; zero when none
}

// data is the callback data of a buying step, keeping the applied code.
func (t buyTarget) data(act string) string {
	d := "by:" + t.token()
	if act != "" {
		d += "|" + act
	}
	if t.quote.ID != 0 {
		d += "|d"
	}
	return d
}

func (t buyTarget) token() string {
	switch t.kind {
	case pay.KindPlan:
		return "p:" + strconv.FormatInt(t.plan, 10)
	case pay.KindSeries:
		return "s:" + strconv.FormatInt(t.series, 10)
	case pay.KindEpisode:
		return "e:" + strconv.FormatInt(t.series, 10) + ":" + t.code
	}
	return "t:" + string(t.cur) + ":" + strconv.FormatInt(t.amount, 10)
}

func parseBuyToken(s string) (buyTarget, bool) {
	f := strings.Split(s, ":")
	num := func(i int) (int64, bool) {
		if i >= len(f) {
			return 0, false
		}
		n, err := strconv.ParseInt(f[i], 10, 64)
		return n, err == nil && n > 0
	}
	switch f[0] {
	case "p":
		if n, ok := num(1); ok && len(f) == 2 {
			return buyTarget{kind: pay.KindPlan, plan: n}, true
		}
	case "s":
		if n, ok := num(1); ok && len(f) == 2 {
			return buyTarget{kind: pay.KindSeries, series: n}, true
		}
	case "e":
		if n, ok := num(1); ok && len(f) == 3 && f[2] != "" {
			return buyTarget{kind: pay.KindEpisode, series: n, code: f[2]}, true
		}
	case "t":
		if a, ok := num(2); ok && len(f) == 3 && pay.Currency(f[1]).Valid() {
			return buyTarget{kind: pay.KindTopup, cur: pay.Currency(f[1]), amount: a}, true
		}
	}
	return buyTarget{}, false
}

// back is the screen «بازگشت» returns to.
func (t buyTarget) back() string {
	switch t.kind {
	case pay.KindSeries, pay.KindEpisode:
		return "sr:o:" + strconv.FormatInt(t.series, 10)
	case pay.KindTopup:
		return "wl:c:" + string(t.cur)
	}
	return "pay:l"
}

// subject is what the target costs now.
func (b *Bot) buySubject(ctx context.Context, svc *payment.Service, t buyTarget) (pay.Subject, error) {
	switch t.kind {
	case pay.KindPlan:
		ps, ok := b.pays()
		if !ok {
			return pay.Subject{}, payment.ErrNotFound
		}
		p, err := ps.Plan(ctx, t.plan)
		if err != nil {
			return pay.Subject{}, err
		}
		if !p.Active {
			return pay.Subject{}, errors.New("this plan is not on sale")
		}
		return pay.PlanSubject(p), nil
	case pay.KindTopup:
		return pay.Subject{Kind: pay.KindTopup, Title: payment.TopupTitle(), Currency: t.cur, Amount: t.amount}, nil
	}
	return svc.SeriesSubject(ctx, t.series, t.code)
}

// cutDiscount splits the «|d» mark of an applied code off a buying step.
func cutDiscount(act string) (string, bool) {
	if act == "d" {
		return "", true
	}
	return strings.CutSuffix(act, "|d")
}

func buyCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	svc := paySvc()
	if svc == nil {
		return b.toast(ctx, "toast.no_payments")
	}
	tok, act, _ := strings.Cut(c.Arg, "|")
	act, discounted := cutDiscount(act)
	t, ok := parseBuyToken(tok)
	if !ok {
		return CallbackAnswer{}
	}
	subj, err := b.buySubject(ctx, svc, t)
	if err != nil {
		return b.toast(ctx, "toast.item_gone")
	}
	if discounted && t.kind != pay.KindTopup {
		if t.quote, err = svc.AppliedCode(ctx, c.User, t.token(), subj); err != nil {
			t.quote = discount.Quote{}
			b.showBuyOptions(ctx, svc, c.Chat, c.MessageID, c.User, t, subj, "", nil)
			return b.refused(ctx, err)
		}
	}
	switch {
	case act == "k" && t.kind != pay.KindTopup:
		data := map[string]string{"tok": t.token(), "slug": b.pendingSlug(ctx, c.User)}
		b.AskInput(ctx, inDiscountCode, c.Chat, c.User, c.MessageID, "by:"+t.token(), data)
	case act == "":
		b.showBuyOptions(ctx, svc, c.Chat, c.MessageID, c.User, t, subj, "", nil)
	case act == "w":
		return b.buyFromWallet(ctx, svc, c, t, subj)
	case strings.HasPrefix(act, "m:"):
		return b.buyWithMethod(ctx, svc, c, t, subj, pay.Method(strings.TrimPrefix(act, "m:")))
	}
	return CallbackAnswer{}
}

// showBuyOptions asks how to pay: from the balance when it covers the price,
// and every payment method for the full price. problem is HTML shown above the
// hint; first, when set, is a button row above the rest.
func (b *Bot) showBuyOptions(ctx context.Context, svc *payment.Service, chat, edit, user int64, t buyTarget, subj pay.Subject, problem string, first []ui.Btn) int64 {
	var s ui.Screen
	if len(first) > 0 {
		s.Add(first...)
	}
	var lines []string
	line := func(key string, vals bottext.Values) { lines = append(lines, b.words.HTML(ctx, chat, key, vals)) }
	switch t.kind {
	case pay.KindSeries:
		line("wallet.includes_series", nil)
	case pay.KindEpisode:
		line("wallet.includes_episode", nil)
	}
	price := subj.Amount
	if t.quote.ID != 0 {
		subj.Amount = t.quote.Pay
		line("wallet.discounted", bottext.Values{"price": payment.Money(price, subj.Currency), "code": t.quote.Code,
			"discount": payment.Money(t.quote.Off, subj.Currency)})
	}
	free := t.quote.ID != 0 && t.quote.Pay == 0
	switch {
	case free:
		s.Add(ui.Success(b.label(ctx, "btn.free"), t.data("w")))
	case t.kind != pay.KindTopup:
		bal, _ := b.walletBalance(ctx, user, subj.Currency)
		if bal > 0 || bal >= subj.Amount {
			line("wallet.balance_line", bottext.Values{"balance": payment.Money(bal, subj.Currency)})
		}
		switch {
		case bal >= subj.Amount:
			s.Add(ui.Success(b.label(ctx, "btn.from_balance"), t.data("w")))
		case bal > 0 && problem == "":
			line("wallet.short", bottext.Values{"amount": payment.Money(subj.Amount-bal, subj.Currency)})
		}
	}
	if problem != "" {
		lines = append(lines, problem)
	}
	var chips []ui.Btn
	if !free {
		ms, _ := svc.MethodsFor(ctx, subj.Currency)
		for _, m := range ms {
			chips = append(chips, ui.Cb(faMethod(m), t.data("m:"+string(m))))
		}
		if len(chips) == 0 {
			line("wallet.no_method", nil)
		} else {
			line("wallet.pick_method", nil)
		}
	}
	s.AddRows(ui.ChipRows(2, chips...)...)
	if t.kind != pay.KindTopup && t.quote.ID == 0 {
		if btn, ok := b.codeButton(ctx, svc, t.token()); ok {
			s.Add(btn)
		}
	}
	s.Add(b.backRow(ctx, t.back())...)
	vals := bottext.Values{"item": subj.Title, "amount": payment.Money(subj.Amount, subj.Currency)}
	return b.say(ctx, chat, edit, "wallet.buy", vals, s.Markup(), strings.Join(lines, "\n"))
}

func (b *Bot) walletBalance(ctx context.Context, user int64, cur pay.Currency) (int64, error) {
	ws, ok := storeAs[walletStore](b)
	if !ok {
		return 0, nil
	}
	return ws.WalletBalance(ctx, user, cur)
}

type walletStore interface {
	WalletBalance(ctx context.Context, user int64, c pay.Currency) (int64, error)
	WalletBalances(ctx context.Context, user int64) (map[pay.Currency]int64, error)
	WalletLedger(ctx context.Context, user int64, c pay.Currency, before int64, limit int) ([]store.LedgerRow, error)
}

// pendingSlug is the code the user was trying to open when the paywall stopped
// them (set by the paywalls), so a payment can hand it over afterwards.
func (b *Bot) pendingSlug(ctx context.Context, user int64) string {
	if st, ok := b.pendingFor(ctx, user); ok && st.kind == pendingPaywall {
		return string(st.slug)
	}
	return ""
}

func (b *Bot) buyWithMethod(ctx context.Context, svc *payment.Service, c CallbackCtx, t buyTarget, subj pay.Subject, m pay.Method) CallbackAnswer {
	if m == "" {
		return CallbackAnswer{}
	}
	slug := b.pendingSlug(ctx, c.User)
	var (
		begun payment.Begun
		err   error
	)
	switch {
	case t.quote.ID != 0:
		subj.DiscountID = t.quote.ID
		begun, err = svc.BeginSubject(ctx, c.User, subj, m, slug)
	case t.kind == pay.KindPlan:
		begun, err = svc.Begin(ctx, c.User, t.plan, m, slug)
	case t.kind == pay.KindTopup:
		begun, err = svc.BeginTopup(ctx, c.User, t.cur, t.amount, m)
	case t.kind == pay.KindSeries:
		begun, err = svc.BeginSeries(ctx, c.User, t.series, "", m, slug)
	default:
		begun, err = svc.BeginSeries(ctx, c.User, t.series, t.code, m, slug)
	}
	if discount.IsRefusal(err) {
		return b.refused(ctx, err)
	}
	if err != nil {
		if errors.Is(err, pay.ErrInvalid) {
			return b.toast(ctx, "toast.method_off")
		}
		b.log.Warn("begin payment", "kind", t.kind, "method", m, "err", err)
		return b.toast(ctx, "toast.begin_failed")
	}
	b.renderBegun(ctx, c, begun, m, t.data(""))
	return CallbackAnswer{}
}

// buyFromWallet pays from the balance. A short balance leaves the options on
// screen with how much is missing: the other methods are for the full price
// (there are no split payments).
func (b *Bot) buyFromWallet(ctx context.Context, svc *payment.Service, c CallbackCtx, t buyTarget, subj pay.Subject) CallbackAnswer {
	if t.kind == pay.KindTopup {
		return CallbackAnswer{}
	}
	w := store.WalletPurchase{User: c.User, Kind: t.kind, PlanID: t.plan, SeriesID: t.series, CodeID: t.code, DiscountID: t.quote.ID}
	rc, err := svc.PayFromWallet(ctx, w)
	var short *payment.ErrInsufficientFunds
	switch {
	case discount.IsRefusal(err):
		return b.refused(ctx, err)
	case errors.As(err, &short):
		problem := b.words.HTML(ctx, c.Chat, "wallet.short", bottext.Values{"amount": payment.Money(short.Short, short.Currency)})
		b.showBuyOptions(ctx, svc, c.Chat, c.MessageID, c.User, t, subj, problem, nil)
		return CallbackAnswer{}
	case errors.Is(err, store.ErrConflict):
		return b.toast(ctx, "toast.already_owned")
	case errors.Is(err, pay.ErrInvalid):
		return b.toast(ctx, "toast.item_gone")
	case err != nil:
		b.log.Warn("pay from wallet", "kind", t.kind, "err", err)
		return b.toast(ctx, "toast.try_later")
	}
	var s ui.Screen
	if slug := b.boughtSlug(ctx, c.User, t); slug != "" {
		s.Add(ui.Cb(b.label(ctx, "btn.get_file"), "pay:g:"+slug).Styled(ui.StylePrimary))
	}
	if t.kind == pay.KindSeries || t.kind == pay.KindEpisode {
		s.Add(ui.Cb(b.label(ctx, "btn.series_page"), "sr:o:"+strconv.FormatInt(t.series, 10)))
	}
	s.Add(b.userHomeRow(ctx)...)
	vals := bottext.Values{"item": subj.Title, "amount": payment.Money(rc.Amount, rc.Currency), "balance": payment.Money(rc.Balance, rc.Currency)}
	b.say(ctx, c.Chat, c.MessageID, "wallet.bought", vals, s.Markup(), "")
	return CallbackAnswer{Text: b.word(ctx, "toast.bought")}
}

// boughtSlug is the code to hand over after a purchase: the episode that was
// bought, else the code the user was trying to open.
func (b *Bot) boughtSlug(ctx context.Context, user int64, t buyTarget) string {
	if t.kind == pay.KindEpisode {
		if c, err := b.store.Code(ctx, code.ID(t.code)); err == nil && len("pay:g:")+len(c.Slug) <= 64 {
			if s := b.pendingSlug(ctx, user); b.isLinkTo(ctx, s, c.ID) {
				return s
			}
			return string(c.Slug)
		}
	}
	if s := b.pendingSlug(ctx, user); s != "" && len("pay:g:")+len(s) <= 64 {
		return s
	}
	return ""
}
