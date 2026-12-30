package bot

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// The buying flow, for any user.
//
//	/plans                      what is for sale, and what I hold
//	pay:p:<plan>                a plan was picked: show the methods
//	pay:m:<plan>:<method>       a method was picked: open the payment
//	pay:v:<payment>             "I paid": verify with the gateway, server-side
//	pay:g:<slug>                "get the file" after a confirmed payment
//	pa:c:<payment> / pa:r:...   an admin confirms / rejects (manage_users)

var pendingPayRef = RegisterPending("pay_ref", payRefPending)

func init() {
	RegisterCommand("plans", Command{Public: true, Run: cmdPlans})
	RegisterCallback("pay:", Callback{Run: payCallback})
	RegisterCallback("pa:", Callback{Perm: admin.ManageUsers, Run: payAdminCallback})
}

const msgNoPayments = "فروش اشتراک فعال نیست."

// userHomeRow is the way back on a user's screen: the reply keyboard is their
// menu, so «منوی اصلی» sends the welcome again.
func (b *Bot) userHomeRow(ctx context.Context) []ui.Btn {
	return []ui.Btn{ui.Cb(b.label(ctx, "btn.home"), "u:m")}
}

func (b *Bot) backRow(ctx context.Context, data string) []ui.Btn {
	return []ui.Btn{ui.Cb(b.label(ctx, "btn.back"), data)}
}

// cmdPlans is /plans (S38): what is for sale and what I hold.
func cmdPlans(ctx context.Context, b *Bot, c CmdContext) string {
	b.showPlans(ctx, c.Chat, 0, c.User)
	return ""
}

func (b *Bot) showPlans(ctx context.Context, chat, edit, user int64) {
	svc, ps := paySvc(), payStore(nil)
	if p, ok := b.pays(); ok {
		ps = p
	}
	if svc == nil || ps == nil {
		b.say(ctx, chat, edit, "pay.none", nil, rowsKB(b.userHomeRow(ctx)), "")
		return
	}
	plans, err := b.sellablePlans(ctx, svc, ps, pay.Entitlement{Any: true})
	if err != nil {
		b.log.Warn("plans", "err", err)
		b.sayKey(ctx, chat, edit, texts.KeyTryLater, nil)
		return
	}
	tail := b.subscriptionLines(ctx, ps, chat, user)
	if len(plans) == 0 {
		b.say(ctx, chat, edit, "pay.none", nil, rowsKB(b.userHomeRow(ctx)), tail)
		return
	}
	b.setPending(ctx, user, pendingState{kind: pendingPaywall})
	b.say(ctx, chat, edit, "pay.plans", nil, b.planKeyboard(ctx, plans, "u:m"), tail)
}

// subscriptionLines is what the person holds now, "" when nothing.
func (b *Bot) subscriptionLines(ctx context.Context, ps payStore, chat, user int64) string {
	subs, err := ps.UserSubscriptions(ctx, user, b.now())
	if err != nil || len(subs) == 0 {
		return ""
	}
	out := b.words.HTML(ctx, chat, "pay.subs", nil)
	for _, s := range subs {
		out += "\n• " + ui.Esc(s.PlanTitle) + " — " + faUntilPhrase(s.ExpiresAt)
	}
	return out
}

func payCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	svc := paySvc()
	if svc == nil {
		return b.toast(ctx, "toast.no_payments")
	}
	kind, rest, _ := strings.Cut(c.Arg, ":")
	switch kind {
	case "l":
		b.showPlans(ctx, c.Chat, c.MessageID, c.User)
	case "p":
		return b.payPickPlan(ctx, svc, c, rest)
	case "m":
		return b.payPickMethod(ctx, svc, c, rest)
	case "v":
		return b.payVerify(ctx, svc, c, rest)
	case "ly", "ln", "lr":
		return b.lateProofAnswer(ctx, svc, c, kind, rest)
	case "g":
		b.redeem(ctx, c.Chat, c.User, rest, 0)
	}
	return CallbackAnswer{}
}

func (b *Bot) payPickPlan(ctx context.Context, svc *payment.Service, c CallbackCtx, arg string) CallbackAnswer {
	id, err := strconv.ParseInt(arg, 10, 64)
	ps, ok := b.pays()
	if err != nil || !ok {
		return CallbackAnswer{}
	}
	plan, err := ps.Plan(ctx, id)
	if err != nil || !plan.Active {
		return b.toast(ctx, "toast.plan_gone")
	}
	ms, err := svc.Methods(ctx, plan)
	if err != nil || len(ms) == 0 {
		return b.toast(ctx, "toast.no_method")
	}
	var chips []ui.Btn
	for _, m := range ms {
		chips = append(chips, ui.Cb(faMethod(m), fmt.Sprintf("pay:m:%d:%s", plan.ID, m)))
	}
	s := ui.Screen{}
	if bal, _ := b.walletBalance(ctx, c.User, plan.Currency); bal >= plan.PriceMinor {
		// The balance covers it: that is the first button, ahead of the methods.
		label := b.label(ctx, "btn.from_balance") + " (" + payment.Money(bal, plan.Currency) + ")"
		s.Add(ui.Success(label, "by:"+buyTarget{kind: pay.KindPlan, plan: plan.ID}.token()+"|w"))
	}
	s.AddRows(ui.ChipRows(2, chips...)...)
	if btn, ok := b.codeButton(ctx, svc, buyTarget{kind: pay.KindPlan, plan: plan.ID}.token()); ok {
		s.Add(btn)
	}
	s.Add(b.backRow(ctx, "pay:l")...)
	vals := bottext.Values{"plan": plan.Title, "amount": payment.Money(plan.PriceMinor, plan.Currency), "days": faDays(plan.DurationDays)}
	b.say(ctx, c.Chat, c.MessageID, "pay.plan", vals, s.Markup(), "")
	return CallbackAnswer{}
}

func (b *Bot) payPickMethod(ctx context.Context, svc *payment.Service, c CallbackCtx, arg string) CallbackAnswer {
	ids, ms, _ := strings.Cut(arg, ":")
	planID, err := strconv.ParseInt(ids, 10, 64)
	m := pay.Method(ms)
	if err != nil || m == "" {
		return CallbackAnswer{}
	}
	slug := ""
	if st, ok := b.pendingFor(ctx, c.User); ok && st.kind == pendingPaywall {
		slug = string(st.slug)
	}
	begun, err := svc.Begin(ctx, c.User, planID, m, slug)
	if err != nil {
		if errors.Is(err, pay.ErrInvalid) {
			return b.toast(ctx, "toast.method_off")
		}
		b.log.Warn("begin payment", "method", m, "err", err)
		return b.toast(ctx, "toast.begin_failed")
	}
	b.renderBegun(ctx, c, begun, m, fmt.Sprintf("pay:p:%d", planID))
	return CallbackAnswer{}
}

// renderBegun shows what the payer does next for a payment that was just
// opened: the Stars invoice note, the gateway link, or the manual instructions
// (which wait for a receipt photo or a hash). back is where «بازگشت» goes.
func (b *Bot) renderBegun(ctx context.Context, c CallbackCtx, begun payment.Begun, m pay.Method, back string) {
	p := begun.Payment
	amount := payment.Money(p.AmountMinor, p.Currency)
	switch {
	case begun.InvoiceSent:
		b.say(ctx, c.Chat, c.MessageID, "pay.invoice", nil, rowsKB(b.backRow(ctx, back)), "")
	case begun.PayURL != "":
		kb := rowsKB(
			[]ui.Btn{ui.Link(b.label(ctx, "btn.gateway"), begun.PayURL).Styled(ui.StylePrimary)},
			[]ui.Btn{ui.Cb(b.label(ctx, "btn.paid"), fmt.Sprintf("pay:v:%d", p.ID))},
			b.backRow(ctx, back),
		)
		b.say(ctx, c.Chat, c.MessageID, "pay.gateway", bottext.Values{"amount": amount}, kb, "")
	default:
		data := map[string]string{"pay": strconv.FormatInt(p.ID, 10), "m": string(m), "amt": amount,
			"card": begun.Card, "holder": begun.Holder, "ton": begun.Address, "tron": begun.Address, "comment": begun.Comment}
		b.AskInput(ctx, inPayRef, c.Chat, c.User, c.MessageID, back, data)
	}
}

func (b *Bot) payVerify(ctx context.Context, svc *payment.Service, c CallbackCtx, arg string) CallbackAnswer {
	id, err := strconv.ParseInt(arg, 10, 64)
	if err != nil {
		return CallbackAnswer{}
	}
	out, err := svc.Verify(ctx, id, c.User)
	if err != nil {
		if errors.Is(err, payment.ErrNotFound) {
			return CallbackAnswer{}
		}
		return b.toast(ctx, "toast.verify_failed")
	}
	if out.Paid {
		// The service already sent the confirmation (with the file button) when
		// this call is the one that confirmed it; a repeat press answers here.
		if !out.Changed {
			b.say(ctx, c.Chat, c.MessageID, "pay.verified", nil, b.paidKeyboard(ctx, out.Payment.ForCode), "")
		}
		return CallbackAnswer{}
	}
	return CallbackAnswer{Text: out.Message, Alert: true}
}

// paidKeyboard offers the file the payment was for, and the way home.
func (b *Bot) paidKeyboard(ctx context.Context, code string) *tg.InlineKeyboardMarkup {
	var rows [][]ui.Btn
	if code != "" && len(code) <= 56 {
		rows = append(rows, []ui.Btn{ui.Cb(b.label(ctx, "btn.get_file"), "pay:g:"+code).Styled(ui.StylePrimary)})
	}
	return rowsKB(append(rows, b.userHomeRow(ctx))...)
}

// payRefPending is the old reference step. A person who was mid-payment when
// the bot was updated is still waiting in it, so it stays registered; it now
// takes a receipt photo for a card payment too.
func payRefPending(ctx context.Context, b *Bot, m *tg.Message, st pendingState) bool {
	text := strings.TrimSpace(m.Text)
	fileID, unique, kind, isReceipt := receiptOf(m)
	if text == "" && !isReceipt {
		return false
	}
	svc := paySvc()
	idStr, _ := st.Get("payment")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if svc == nil || err != nil {
		b.clearPending(ctx, m.From.ID)
		return false
	}
	if isReceipt {
		b.albums.Take(m.From.ID, m.MediaGroupID)
		_, err = svc.SubmitReceipt(ctx, id, m.From.ID, fileID, unique, kind)
	} else {
		_, err = svc.Submit(ctx, id, m.From.ID, text)
	}
	if err == nil || errors.Is(err, payment.ErrNotFound) {
		b.clearPending(ctx, m.From.ID)
		b.payProofDone(ctx, m.Chat.ID, 0, err == nil)
		return true
	}
	b.say(ctx, m.Chat.ID, 0, b.payProofProblem(err), nil, nil, "")
	return true
}

// payAdminCallback is the Confirm / Reject buttons admins get with a new payment.
func payAdminCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	svc := paySvc()
	kind, arg, _ := strings.Cut(c.Arg, ":")
	id, err := strconv.ParseInt(arg, 10, 64)
	if svc == nil || err != nil || (kind != "c" && kind != "r") {
		return CallbackAnswer{}
	}
	var p store.Payment
	var changed bool
	verb := "تأیید شد"
	if kind == "c" {
		p, changed, err = svc.Confirm(ctx, id, c.User)
	} else {
		verb = "رد شد"
		p, changed, err = svc.Reject(ctx, id, c.User)
	}
	switch {
	case errors.Is(err, store.ErrNotPending):
		return CallbackAnswer{Text: "این پرداخت قبلاً به شکل دیگری تعیین تکلیف شده.", Alert: true}
	case errors.Is(err, pay.ErrInvalid):
		return CallbackAnswer{Text: "این پرداخت قابل تأیید دستی نیست.", Alert: true}
	case errors.Is(err, store.ErrConflict):
		return CallbackAnswer{Text: "این مرجع قبلاً برای پرداخت دیگری استفاده شده.", Alert: true}
	case err != nil:
		b.log.Warn("payment decision", "payment", id, "err", err)
		return CallbackAnswer{Text: msgTryLater, Alert: true}
	}
	if !changed {
		return CallbackAnswer{Text: "قبلاً تعیین تکلیف شده بود.", Alert: true}
	}
	if svc.Tracks(ctx, id, c.Chat, c.MessageID) {
		// The service already edited this notice (and the payer's message) to
		// show the result; a text edit here would fail on a photo.
		return CallbackAnswer{Text: verb}
	}
	mark := "✅"
	if kind == "r" {
		mark = "⚠️"
	}
	page := ui.NewPage(mark, "پرداخت "+verb).Blank().Field("شماره", ui.Code(svc.Code(p.ID))).FieldText("پلن", p.PlanTitle)
	s := ui.Screen{Text: page.String()}
	s.Add(ui.Cb("🧾 پرداخت‌ها", "pl:pm:p:0"))
	s.Add(ui.Nav("")...)
	b.Render(ctx, c.Chat, c.MessageID, s)
	return CallbackAnswer{Text: verb}
}
