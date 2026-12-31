// Package bot is the Telegram conversation layer, built to the platform
// UX standard: navigation/pagination/back edit the same message; the
// payment receipt + personal join link are a NEW message that stays in
// history; every callback is answered immediately, signed, rate-limited
// and ownership-checked; sensitive actions confirm first; premium
// styling falls back to plain on rejection.
package bot

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/products/paid-subscription/internal/domain"
	"github.com/mrjvadi/products/paid-subscription/internal/i18n"
	"github.com/mrjvadi/products/paid-subscription/internal/ports"
	"github.com/mrjvadi/products/paid-subscription/internal/ratelimit"
	"github.com/mrjvadi/products/paid-subscription/internal/service"
	"github.com/mrjvadi/products/paid-subscription/internal/store"
)

const PageSize = 8

type Bot struct {
	Svc        *service.Service
	Store      store.Store
	TG         ports.Telegram
	InstanceID string
	Secret     []byte // per-instance callback signing key (env, never logged)
	Premium    bool   // detected premium status; styling only, never meaning
	Limit      *ratelimit.Limiter
	AdButton   *ports.Button // platform ad for the free tier (nil on paid)
}

// Callback is a parsed, verified button press.
type Callback struct {
	Action string
	Arg    string
}

// Sign builds callback_data: ps:<action>:<arg>:<sig>. The signature binds
// instance+user+action+arg, so a forged or cross-instance callback fails.
func (b *Bot) Sign(userID int64, action, arg string) string {
	mac := hmac.New(sha256.New, b.Secret)
	fmt.Fprintf(mac, "%s|%d|%s|%s", b.InstanceID, userID, action, arg)
	return "ps:" + action + ":" + arg + ":" + hex.EncodeToString(mac.Sum(nil))[:16]
}

func (b *Bot) Verify(userID int64, data string) (Callback, bool) {
	parts := strings.Split(data, ":")
	if len(parts) != 4 || parts[0] != "ps" {
		return Callback{}, false
	}
	want := b.Sign(userID, parts[1], parts[2])
	if !hmac.Equal([]byte(want), []byte(data)) {
		return Callback{}, false
	}
	return Callback{Action: parts[1], Arg: parts[2]}, true
}

func (b *Bot) btn(userID int64, text, action, arg string, primary bool) ports.Button {
	btn := ports.Button{Text: text, CallbackData: b.Sign(userID, action, arg)}
	if b.Premium && primary {
		btn.Style = "primary" // dropped automatically if Telegram rejects it
	}
	return btn
}

func (b *Bot) nav(userID int64, l i18n.Lang, backAction, backArg string) []ports.Button {
	row := []ports.Button{}
	if backAction != "" {
		row = append(row, b.btn(userID, i18n.T(l, "back"), backAction, backArg, false))
	}
	row = append(row, b.btn(userID, i18n.T(l, "home"), "home", "", false))
	return row
}

// send delivers, retrying plain if premium styling is rejected.
func (b *Bot) send(ctx context.Context, m ports.Message) (int64, error) {
	id, err := b.TG.Send(ctx, m)
	if errors.Is(err, ports.ErrPremiumUnsupported) {
		return b.TG.Send(ctx, stripPremium(m))
	}
	return id, err
}

func (b *Bot) edit(ctx context.Context, msgID int64, m ports.Message) error {
	err := b.TG.Edit(ctx, msgID, m)
	if errors.Is(err, ports.ErrPremiumUnsupported) {
		return b.TG.Edit(ctx, msgID, stripPremium(m))
	}
	return err
}

func stripPremium(m ports.Message) ports.Message {
	out := m
	out.Buttons = make([][]ports.Button, len(m.Buttons))
	for i, row := range m.Buttons {
		out.Buttons[i] = make([]ports.Button, len(row))
		for j, btn := range row {
			btn.Style, btn.CustomEmojiID = "", ""
			out.Buttons[i][j] = btn
		}
	}
	return out
}

// --- screens (all edits except receipt) -----------------------------------

func (b *Bot) Home(ctx context.Context, userID int64, l i18n.Lang, msgID int64) error {
	inst, _ := b.Store.Instance(b.InstanceID)
	text := i18n.T(l, "home_title") + "\n\n" + i18n.T(l, "home_body")
	rows := [][]ports.Button{
		{b.btn(userID, i18n.T(l, "plans"), "plans", "0", true)},
		{b.btn(userID, i18n.T(l, "my_sub"), "mysub", "", false),
			b.btn(userID, i18n.T(l, "help"), "help", "", false)},
	}
	if userID == inst.OwnerID {
		rows = append(rows, []ports.Button{b.btn(userID, i18n.T(l, "settings"), "settings", "", false)})
	}
	if inst.Tier == domain.TierFree && b.AdButton != nil {
		rows = append(rows, []ports.Button{*b.AdButton}) // free tier: mandatory platform ad
	}
	m := ports.Message{ChatID: userID, Text: text, Buttons: rows}
	if msgID == 0 {
		_, err := b.send(ctx, m)
		return err
	}
	return b.edit(ctx, msgID, m)
}

func (b *Bot) Plans(ctx context.Context, userID int64, l i18n.Lang, msgID int64, page int) error {
	plans := []domain.Plan{}
	for _, p := range b.Store.Plans(b.InstanceID, "") {
		if p.Active {
			plans = append(plans, p)
		}
	}
	sort.Slice(plans, func(i, j int) bool {
		if plans[i].Sort != plans[j].Sort {
			return plans[i].Sort < plans[j].Sort
		}
		return plans[i].ID < plans[j].ID
	})
	pages := (len(plans) + PageSize - 1) / PageSize
	if pages == 0 {
		pages = 1
	}
	if page < 0 {
		page = 0
	}
	if page >= pages {
		page = pages - 1
	}
	start := page * PageSize
	end := start + PageSize
	if end > len(plans) {
		end = len(plans)
	}
	if len(plans) == 0 {
		return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: i18n.T(l, "plans_empty"),
			Buttons: [][]ports.Button{
				{b.btn(userID, i18n.T(l, "my_sub"), "mysub", "", false)},
				b.nav(userID, l, "", ""),
			}})
	}
	rows := [][]ports.Button{}
	for _, p := range plans[start:end] {
		label := i18n.T(l, "plan_line", p.Name, p.Days, i18n.Money(l, p.PriceMinor, p.Currency))
		rows = append(rows, []ports.Button{b.btn(userID, label, "plan", p.ID, false)})
	}
	if pages > 1 {
		row := []ports.Button{}
		if page > 0 {
			row = append(row, b.btn(userID, i18n.T(l, "prev"), "plans", strconv.Itoa(page-1), false))
		}
		if page < pages-1 {
			row = append(row, b.btn(userID, i18n.T(l, "next"), "plans", strconv.Itoa(page+1), false))
		}
		rows = append(rows, row)
	}
	rows = append(rows, b.nav(userID, l, "", ""))
	text := i18n.T(l, "plans")
	if pages > 1 {
		text += "\n" + i18n.T(l, "page", page+1, pages)
	}
	return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: text, Buttons: rows})
}

// PlanConfirm: confirmation before the sensitive (payment) step, same message.
func (b *Bot) PlanConfirm(ctx context.Context, userID int64, l i18n.Lang, msgID int64, planID string) error {
	return b.planConfirm(ctx, userID, l, msgID, planID, "")
}

func (b *Bot) planConfirm(ctx context.Context, userID int64, l i18n.Lang, msgID int64, planID, notice string) error {
	plan, err := b.Store.Plan(b.InstanceID, planID)
	if err != nil || !plan.Active {
		return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: i18n.T(l, "err_stale"),
			Buttons: [][]ports.Button{b.nav(userID, l, "", "")}})
	}
	inst, _ := b.Store.Instance(b.InstanceID)
	// Buy arg locks the confirmed price: a price change after this screen
	// forces a fresh confirmation instead of silently charging the new one.
	buyArg := fmt.Sprintf("%s~%d", plan.ID, plan.PriceMinor)
	rows := [][]ports.Button{{b.btn(userID, i18n.T(l, "confirm_pay_amt", i18n.Money(l, plan.PriceMinor, plan.Currency)), "buy", buyArg, true)}}
	if inst.TrialDays > 0 && !b.Store.TrialClaimed(b.InstanceID, userID, plan.ChannelID) {
		rows = append(rows, []ports.Button{b.btn(userID, i18n.T(l, "trial_start_days", inst.TrialDays), "trial", plan.ChannelID, false)})
	}
	rows = append(rows, b.nav(userID, l, "plans", "0"))
	text := i18n.T(l, "confirm_body", plan.Name, plan.Days, i18n.Money(l, plan.PriceMinor, plan.Currency))
	if notice != "" {
		text = notice + "\n\n" + text
	}
	return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: text, Buttons: rows})
}

// pendingOrder returns the user's still-payable order, if any, so a
// payment abandoned mid-way can be resumed from Home / My subscription.
func (b *Bot) pendingOrder(userID int64) (domain.Order, bool) {
	var found domain.Order
	ok := false
	for _, o := range b.Store.Orders(b.InstanceID) {
		if o.BuyerID == userID && o.Status == domain.OrderPending && time.Now().Before(o.ExpiresAt) {
			found, ok = o, true
		}
	}
	return found, ok
}

func (b *Bot) MySub(ctx context.Context, userID int64, l i18n.Lang, msgID int64) error {
	var mine *domain.Subscription
	for _, s := range b.Store.Subs(b.InstanceID) {
		if s.UserID == userID && s.Status != domain.SubRemoved {
			cp := s
			mine = &cp
		}
	}
	if mine == nil {
		rows := [][]ports.Button{}
		if o, ok := b.pendingOrder(userID); ok {
			rows = append(rows, []ports.Button{b.btn(userID,
				i18n.T(l, "pay_resume", i18n.Money(l, o.AmountMinor, o.Currency)), "payresume", o.ID, true)})
		}
		rows = append(rows,
			[]ports.Button{b.btn(userID, i18n.T(l, "plans"), "plans", "0", true)},
			b.nav(userID, l, "", ""))
		return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: i18n.T(l, "no_sub"), Buttons: rows})
	}
	rows := [][]ports.Button{}
	if o, ok := b.pendingOrder(userID); ok {
		rows = append(rows, []ports.Button{b.btn(userID,
			i18n.T(l, "pay_resume", i18n.Money(l, o.AmountMinor, o.Currency)), "payresume", o.ID, true)})
	}
	rows = append(rows, []ports.Button{b.btn(userID, i18n.T(l, "renew"), "plans", "0", true)})
	if mine.AccessOK(time.Now()) && !mine.Joined {
		rows = append(rows, []ports.Button{b.btn(userID, i18n.T(l, "new_link"), "link", mine.ID, false)})
	}
	rows = append(rows, b.nav(userID, l, "", ""))
	channelName := ""
	if ch, err := b.Store.Channel(b.InstanceID, mine.ChannelID); err == nil {
		channelName = ch.Title
	}
	status := i18n.T(l, "status_"+string(mine.Status))
	text := i18n.T(l, "my_sub") + "\n\n" + i18n.T(l, "my_sub_body2", channelName, status, mine.ExpiresAt.Format("2006-01-02"))
	return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: text, Buttons: rows})
}

// Help answers pre-purchase questions in-chat (no dead end before buying):
// what happens after payment, who receives the money, link safety, renewal.
func (b *Bot) Help(ctx context.Context, userID int64, l i18n.Lang, msgID int64) error {
	rows := [][]ports.Button{
		{b.btn(userID, i18n.T(l, "plans"), "plans", "0", true)},
		b.nav(userID, l, "", ""),
	}
	return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: i18n.T(l, "help_body"), Buttons: rows})
}

// Settings: owner-only, grouped, current values shown (UX standard §11).
func (b *Bot) Settings(ctx context.Context, userID int64, l i18n.Lang, msgID int64) error {
	inst, _ := b.Store.Instance(b.InstanceID)
	if userID != inst.OwnerID {
		return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: i18n.T(l, "err_stale"),
			Buttons: [][]ports.Button{b.nav(userID, l, "", "")}})
	}
	onOff := func(v bool) string {
		if v {
			return i18n.T(l, "on")
		}
		return i18n.T(l, "off")
	}
	text := strings.Join([]string{
		i18n.T(l, "settings_title"), "",
		i18n.T(l, "set_grace", inst.GraceDays),
		i18n.T(l, "set_trial", inst.TrialDays),
		i18n.T(l, "set_showcount", onOff(inst.ShowCount)),
	}, "\n")
	rows := [][]ports.Button{
		{b.btn(userID, i18n.T(l, "grace_minus"), "grace", "-1", false), b.btn(userID, i18n.T(l, "grace_plus"), "grace", "+1", false)},
		b.nav(userID, l, "", ""),
	}
	return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: text, Buttons: rows})
}

// Receipt is a NEW message (durable result): payment confirmation + the
// personal join link. The menu message is neutralised by the caller.
func (b *Bot) Receipt(ctx context.Context, userID int64, l i18n.Lang, sub domain.Subscription, grant domain.InviteGrant, trial bool) error {
	key := "receipt"
	if trial {
		key = "trial_ok"
	}
	text := i18n.T(l, key, sub.ExpiresAt.Format("2006-01-02"))
	rows := [][]ports.Button{}
	if grant.Link != "" {
		rows = append(rows, []ports.Button{{Text: i18n.T(l, "join_channel"), URL: grant.Link}})
	}
	_, err := b.send(ctx, ports.Message{ChatID: userID, Text: text, Buttons: rows})
	return err
}

// HandleCallback answers immediately, verifies signature + rate limit,
// then routes. Forged/stale callbacks get a calm stale-menu edit, never
// an action.
func (b *Bot) HandleCallback(ctx context.Context, callbackID string, userID, msgID int64, l i18n.Lang, data string) error {
	_ = b.TG.AnswerCallback(ctx, callbackID, "") // immediate, before any work
	cb, ok := b.Verify(userID, data)
	if !ok {
		return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: i18n.T(l, "err_stale"),
			Buttons: [][]ports.Button{b.nav(userID, l, "", "")}})
	}
	if b.Limit != nil && !b.Limit.Allow(fmt.Sprintf("%s|%d|%s", b.InstanceID, userID, cb.Action)) {
		return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: i18n.T(l, "err_rate"),
			Buttons: [][]ports.Button{b.nav(userID, l, "", "")}})
	}
	switch cb.Action {
	case "home":
		return b.Home(ctx, userID, l, msgID)
	case "plans":
		page, _ := strconv.Atoi(cb.Arg)
		return b.Plans(ctx, userID, l, msgID, page)
	case "plan":
		return b.PlanConfirm(ctx, userID, l, msgID, cb.Arg)
	case "mysub":
		return b.MySub(ctx, userID, l, msgID)
	case "help":
		return b.Help(ctx, userID, l, msgID)
	case "settings":
		return b.Settings(ctx, userID, l, msgID)
	case "grace":
		inst, _ := b.Store.Instance(b.InstanceID)
		if userID != inst.OwnerID {
			return b.Settings(ctx, userID, l, msgID)
		}
		delta, _ := strconv.Atoi(cb.Arg)
		g := inst.GraceDays + delta
		if g < 0 {
			g = 0
		}
		if g > 7 {
			g = 7
		}
		_, _ = b.Svc.UpdateSettings(b.InstanceID, g, inst.TrialDays, inst.ShowCount)
		return b.Settings(ctx, userID, l, msgID)
	case "buy":
		return b.buy(ctx, userID, l, msgID, cb.Arg)
	case "paycheck":
		return b.payCheck(ctx, userID, l, msgID, cb.Arg)
	case "payresume":
		order, err := b.Store.Order(b.InstanceID, cb.Arg)
		if err != nil || order.BuyerID != userID || order.Status != domain.OrderPending || time.Now().After(order.ExpiresAt) {
			return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: i18n.T(l, "err_stale"),
				Buttons: [][]ports.Button{b.nav(userID, l, "", "")}})
		}
		return b.payPage(ctx, userID, l, msgID, order)
	case "trial":
		return b.trial(ctx, userID, l, msgID, cb.Arg)
	case "link":
		return b.newLink(ctx, userID, l, msgID, cb.Arg)
	}
	return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: i18n.T(l, "err_stale"),
		Buttons: [][]ports.Button{b.nav(userID, l, "", "")}})
}

// buy creates the order through kit/payments and shows the real payment
// page in this same message: a pay button with the amount (URL from the
// kit adapter), plus an "I have paid" check. Never a dead end.
func (b *Bot) buy(ctx context.Context, userID int64, l i18n.Lang, msgID int64, arg string) error {
	planID, lockedPrice := arg, int64(-1)
	if i := strings.LastIndex(arg, "~"); i > 0 {
		planID = arg[:i]
		lockedPrice, _ = strconv.ParseInt(arg[i+1:], 10, 64)
	}
	if plan, err := b.Store.Plan(b.InstanceID, planID); err == nil && lockedPrice >= 0 && plan.PriceMinor != lockedPrice {
		// Price moved since confirmation: show the new amount first,
		// no order is created at the unconfirmed price.
		return b.planConfirm(ctx, userID, l, msgID, planID, i18n.T(l, "price_changed"))
	}
	idem := fmt.Sprintf("buy:%d:%s:%d", userID, planID, msgID)
	order, err := b.Svc.CreateOrder(ctx, b.InstanceID, userID, planID, "", idem)
	if err != nil {
		key := "err_generic"
		if errors.Is(err, service.ErrPlanFull) {
			key = "err_full"
		} else if errors.Is(err, service.ErrUnhealthy) || errors.Is(err, service.ErrNotEntitled) {
			key = "err_unhealthy"
		}
		return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: i18n.T(l, key),
			Buttons: [][]ports.Button{{b.btn(userID, i18n.T(l, "retry"), "plan", planID, false)}, b.nav(userID, l, "plans", "0")}})
	}
	return b.payPage(ctx, userID, l, msgID, order)
}

// payPage renders the payment step for a pending order.
func (b *Bot) payPage(ctx context.Context, userID int64, l i18n.Lang, msgID int64, order domain.Order) error {
	amount := i18n.Money(l, order.AmountMinor, order.Currency)
	rows := [][]ports.Button{}
	text := i18n.T(l, "pay_no_link", amount, order.ID)
	if url := b.Svc.CheckoutURL(ctx, b.InstanceID, order); url != "" {
		text = i18n.T(l, "pay_title", amount, order.ID)
		rows = append(rows, []ports.Button{{Text: i18n.T(l, "pay_now", amount), URL: url}})
	}
	rows = append(rows,
		[]ports.Button{b.btn(userID, i18n.T(l, "paid_check"), "paycheck", order.ID, true)},
		b.nav(userID, l, "plans", "0"))
	return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: text, Buttons: rows})
}

// payCheck is the "I have paid" button: kit verdict, then receipt+link as
// a new durable message; not-yet-paid stays on the payment page.
func (b *Bot) payCheck(ctx context.Context, userID int64, l i18n.Lang, msgID int64, orderID string) error {
	order, paid, err := b.Svc.CheckOrderPaid(ctx, b.InstanceID, userID, orderID)
	if err != nil {
		return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: i18n.T(l, "err_stale"),
			Buttons: [][]ports.Button{b.nav(userID, l, "", "")}})
	}
	if !paid {
		amount := i18n.Money(l, order.AmountMinor, order.Currency)
		rows := [][]ports.Button{}
		if url := b.Svc.CheckoutURL(ctx, b.InstanceID, order); url != "" {
			rows = append(rows, []ports.Button{{Text: i18n.T(l, "pay_now", amount), URL: url}})
		}
		rows = append(rows,
			[]ports.Button{b.btn(userID, i18n.T(l, "paid_check"), "paycheck", order.ID, true)},
			b.nav(userID, l, "plans", "0"))
		return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: i18n.T(l, "pay_waiting"), Buttons: rows})
	}
	sub, err := b.Store.SubByUserChannel(b.InstanceID, userID, order.ChannelID)
	if err != nil {
		return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: i18n.T(l, "err_generic"),
			Buttons: [][]ports.Button{b.nav(userID, l, "", "")}})
	}
	grant, err := b.Svc.IssueInvite(ctx, b.InstanceID, sub.ID)
	if err != nil {
		return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: i18n.T(l, "err_generic"),
			Buttons: [][]ports.Button{{b.btn(userID, i18n.T(l, "my_sub"), "mysub", "", false)}, b.nav(userID, l, "", "")}})
	}
	_ = b.Home(ctx, userID, l, msgID) // neutralise payment menu
	return b.Receipt(ctx, userID, l, sub, grant, false)
}

func (b *Bot) trial(ctx context.Context, userID int64, l i18n.Lang, msgID int64, channelID string) error {
	sub, err := b.Svc.StartTrial(ctx, b.InstanceID, userID, channelID)
	if err != nil {
		key := "err_generic"
		if errors.Is(err, service.ErrTrialUsed) {
			key = "err_trial_used"
		} else if errors.Is(err, service.ErrUnhealthy) {
			key = "err_unhealthy"
		}
		return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: i18n.T(l, key),
			Buttons: [][]ports.Button{b.nav(userID, l, "plans", "0")}})
	}
	grant, err := b.Svc.IssueInvite(ctx, b.InstanceID, sub.ID)
	if err != nil {
		return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: i18n.T(l, "err_generic"),
			Buttons: [][]ports.Button{{b.btn(userID, i18n.T(l, "my_sub"), "mysub", "", false)}, b.nav(userID, l, "", "")}})
	}
	_ = b.Home(ctx, userID, l, msgID)                  // neutralise menu (edit)
	return b.Receipt(ctx, userID, l, sub, grant, true) // durable result (new)
}

func (b *Bot) newLink(ctx context.Context, userID int64, l i18n.Lang, msgID int64, subID string) error {
	sub, err := b.Store.Sub(b.InstanceID, subID)
	if err != nil || sub.UserID != userID {
		return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: i18n.T(l, "err_stale"),
			Buttons: [][]ports.Button{b.nav(userID, l, "", "")}})
	}
	grant, err := b.Svc.IssueInvite(ctx, b.InstanceID, subID)
	if err != nil {
		return b.edit(ctx, msgID, ports.Message{ChatID: userID, Text: i18n.T(l, "err_generic"),
			Buttons: [][]ports.Button{b.nav(userID, l, "", "")}})
	}
	rows := [][]ports.Button{}
	if grant.Link != "" {
		rows = append(rows, []ports.Button{{Text: i18n.T(l, "join_channel"), URL: grant.Link}})
	}
	_, err = b.send(ctx, ports.Message{ChatID: userID, Text: i18n.T(l, "link_ok"), Buttons: rows})
	return err
}

// OnKitPaid is called when kit/payments reports a settled payment: activate
// (idempotent in service), issue the personal link, send receipt as a new
// message.
func (b *Bot) OnKitPaid(ctx context.Context, orderID, paymentRef string, l i18n.Lang) error {
	order, err := b.Store.Order(b.InstanceID, orderID)
	if err != nil {
		return err
	}
	sub, err := b.Svc.ConfirmKitPaid(ctx, b.InstanceID, orderID, paymentRef)
	if err != nil {
		return err
	}
	grant, err := b.Svc.IssueInvite(ctx, b.InstanceID, sub.ID)
	if err != nil {
		return err
	}
	return b.Receipt(ctx, order.BuyerID, l, sub, grant, false)
}

// SendReminder delivers a due reminder as a new message with a renew button.
func (b *Bot) SendReminder(ctx context.Context, r domain.Reminder, l i18n.Lang) error {
	key := map[string]string{"3d": "remind_3d", "1d": "remind_1d", "grace": "remind_grace"}[r.Kind]
	if key == "" {
		key = "remind_1d"
	}
	_, err := b.send(ctx, ports.Message{ChatID: r.UserID, Text: i18n.T(l, key),
		Buttons: [][]ports.Button{{b.btn(r.UserID, i18n.T(l, "renew"), "plans", "0", true)}}})
	return err
}
