package bot

import (
	"context"
	"strings"

	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/kit/referral"

	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// «حساب من»: the user's balance, its last rows, and the top-up flow.
//
//	wl:h            my account
//	wl:t            charge it (asks the currency when there is more than one)
//	wl:c:<CUR>      the amounts of a currency
//	wl:o:<CUR>      type another amount
//
// Paying the top-up is the shared buying flow (user_buy.go, token t:<CUR>:<n>),
// so a card-to-card top-up takes a receipt photo exactly like a plan does and
// its messages are edited when it is decided.

func init() {
	RegisterCallback("wl:", Callback{Run: walletCallback})
	RegisterCommand("wallet", Command{Public: true, Run: func(ctx context.Context, b *Bot, c CmdContext) string {
		b.showWallet(ctx, c.Chat, 0, c.User)
		return ""
	}})
}

var inTopupAmount = RegisterInput("wallet_topup", InputSpec{
	Show: showTopupAsk,
	Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
		svc := paySvc()
		c := pay.Currency(in.Data["cur"])
		if svc == nil || !c.Valid() {
			return InputResult{Err: b.words.HTML(ctx, in.Chat, texts.KeyTryLater, nil)}
		}
		n, err := pay.ParsePrice(enDigits(in.Text), c)
		if err != nil || n <= 0 {
			return InputResult{Err: b.words.HTML(ctx, in.Chat, "wallet.not_number", nil)}
		}
		ws, _ := svc.WalletSettings(ctx)
		if lim := ws.Limit(c); n < lim.Min || n > lim.Max {
			vals := bottext.Values{"min": payment.Money(lim.Min, c), "max": payment.Money(lim.Max, c)}
			return InputResult{Err: b.words.HTML(ctx, in.Chat, "wallet.out_of_range", vals)}
		}
		t := buyTarget{kind: pay.KindTopup, cur: c, amount: n}
		subj, _ := b.buySubject(ctx, svc, t)
		return InputResult{Show: func(ctx context.Context, b *Bot, chat, menu int64) {
			b.showBuyOptions(ctx, svc, chat, menu, in.User, t, subj, "", nil)
		}}
	}})

// showTopupAsk asks for another amount; note is the problem with the last one.
func showTopupAsk(ctx context.Context, b *Bot, chat, edit int64, d map[string]string, note string) int64 {
	cancel := []ui.Btn{ui.Cb(b.label(ctx, "btn.cancel"), ui.InputCancel)}
	vals := bottext.Values{"unit": unitFa(pay.Currency(d["cur"]))}
	return b.say(ctx, chat, edit, "wallet.ask_amount", vals, rowsKB(cancel), note)
}

// unitFa is what an amount of the currency is counted in.
func unitFa(c pay.Currency) string {
	return map[pay.Currency]string{pay.IRT: "تومان", pay.TON: "تون", pay.TRON: "ترون", pay.XTR: "ستاره"}[c]
}

func walletCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	svc := paySvc()
	if svc == nil {
		return b.toast(ctx, "toast.no_payments")
	}
	verb, rest, _ := strings.Cut(c.Arg, ":")
	switch verb {
	case "h":
		b.showWallet(ctx, c.Chat, c.MessageID, c.User)
	case "t":
		cs, err := svc.TopupCurrencies(ctx)
		switch {
		case err != nil:
			return b.toast(ctx, "toast.try_later")
		case len(cs) == 0:
			return b.toast(ctx, "toast.topup_off")
		case len(cs) == 1:
			b.showTopupAmounts(ctx, svc, c, cs[0], "wl:h")
		default:
			var chips []ui.Btn
			for _, cur := range cs {
				chips = append(chips, ui.Cb(unitFa(cur), "wl:c:"+string(cur)))
			}
			var s ui.Screen
			s.AddRows(ui.ChipRows(2, chips...)...)
			s.Add(b.backRow(ctx, "wl:h")...)
			b.say(ctx, c.Chat, c.MessageID, "wallet.currency", nil, s.Markup(), "")
		}
	case "c":
		if cur := pay.Currency(rest); cur.Valid() {
			b.showTopupAmounts(ctx, svc, c, cur, "wl:t")
		}
	case "o":
		if cur := pay.Currency(rest); cur.Valid() {
			b.AskInput(ctx, inTopupAmount, c.Chat, c.User, c.MessageID, "wl:c:"+string(cur), map[string]string{"cur": string(cur)})
		}
	}
	return CallbackAnswer{}
}

func (b *Bot) showTopupAmounts(ctx context.Context, svc *payment.Service, c CallbackCtx, cur pay.Currency, back string) {
	ws, _ := svc.WalletSettings(ctx)
	lim := ws.Limit(cur)
	var s ui.Screen
	var chips []ui.Btn
	for _, n := range lim.Presets {
		chips = append(chips, ui.Cb(payment.Money(n, cur), "by:"+buyTarget{kind: pay.KindTopup, cur: cur, amount: n}.token()))
	}
	s.AddRows(ui.ChipRows(2, chips...)...)
	s.Add(ui.Cb(b.label(ctx, "btn.custom_amount"), "wl:o:"+string(cur)))
	s.Add(b.backRow(ctx, back)...)
	vals := bottext.Values{"min": payment.Money(lim.Min, cur), "max": payment.Money(lim.Max, cur)}
	b.say(ctx, c.Chat, c.MessageID, "wallet.topup", vals, s.Markup(), "")
}

// ledgerReasonFa names why a balance changed (referral.LedgerKind).
func ledgerReasonFa(r string) string {
	return map[string]string{
		referral.LedgerReward: "پاداش دعوت", referral.LedgerReversal: "برگشت پاداش دعوت",
		store.ReasonTopup: "شارژ", store.ReasonPurchase: "خرید", store.ReasonRefund: "بازگشت وجه",
		store.ReasonAdminAdjust: "اصلاح مدیر", store.ReasonReversal: "برگشت شارژ",
	}[r]
}

// walletLine is one ledger row: «+100,000 تومان · شارژ · 1405/09/28».
func walletLine(r store.LedgerRow) string {
	sign := "+"
	amount := r.Delta
	if r.Delta < 0 {
		sign, amount = "−", -r.Delta
	}
	return "• " + sign + ui.Esc(payment.Money(amount, r.Currency)) + " · " + ui.Esc(ledgerReasonFa(referral.LedgerKind(r.Reason, r.Ref))) + " · " + ui.Esc(ui.Jalali(r.At))
}

func (b *Bot) showWallet(ctx context.Context, chat, edit, user int64) {
	svc := paySvc()
	ws, ok := storeAs[walletStore](b)
	if svc == nil || !ok {
		b.say(ctx, chat, edit, "wallet.off", nil, rowsKB(b.userHomeRow(ctx)), "")
		return
	}
	bals, err := ws.WalletBalances(ctx, user)
	if err != nil {
		b.log.Warn("wallet", "err", err)
		b.sayKey(ctx, chat, edit, texts.KeyTryLater, nil)
		return
	}
	var s ui.Screen
	if cs, _ := svc.TopupCurrencies(ctx); len(cs) > 0 {
		s.Add(ui.Success(b.label(ctx, "btn.topup"), "wl:t"))
	}
	if btn, ok := b.inviteButton(ctx); ok {
		s.Add(btn)
	}
	s.Add(b.userHomeRow(ctx)...)
	b.say(ctx, chat, edit, "wallet.home", bottext.Values{"balance": balancesFa(bals)}, s.Markup(), b.walletHistory(ctx, ws, chat, user))
}

// balancesFa is every balance the person has, zero Toman when none.
func balancesFa(bals map[pay.Currency]int64) string {
	var out []string
	for _, cur := range []pay.Currency{pay.IRT, pay.TON, pay.TRON, pay.XTR} {
		if n, has := bals[cur]; has {
			out = append(out, payment.Money(n, cur))
		}
	}
	if len(out) == 0 {
		return payment.Money(0, pay.IRT)
	}
	return strings.Join(out, "، ")
}

// walletHistory is the last changes of the balance, "" when there are none.
func (b *Bot) walletHistory(ctx context.Context, ws walletStore, chat, user int64) string {
	rows, err := ws.WalletLedger(ctx, user, "", 0, 10)
	if err != nil || len(rows) == 0 {
		return ""
	}
	out := b.words.HTML(ctx, chat, "wallet.history", nil)
	for _, r := range rows {
		out += "\n" + walletLine(r)
	}
	return out
}
