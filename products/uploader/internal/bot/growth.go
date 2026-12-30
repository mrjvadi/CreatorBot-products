package bot

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/kit/discount"
	"github.com/mrjvadi/products/kit/referral"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// The bot's side of discount codes and invitations (kit/discount,
// kit/referral). Both are off until the owner switches them on.
//
//	rf:h            my invitation link and what it earned
//	/invite         the same
//	by:<what>|k     type a discount code for what is being bought
//	by:<what>…|d    the same buying step, with the applied code

func init() {
	RegisterCallback("rf:", Callback{Run: func(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
		b.showReferral(ctx, c.Chat, c.MessageID, c.User)
		return CallbackAnswer{}
	}})
	RegisterCommand("invite", Command{Public: true, Run: func(ctx context.Context, b *Bot, c CmdContext) string {
		b.showReferral(ctx, c.Chat, 0, c.User)
		return ""
	}})
}

type referralStore interface {
	SettingsByKeys(ctx context.Context, keys []string) (map[string]string, error)
	TouchInvitedUser(ctx context.Context, telegramID, inviter int64) error
	SlugTaken(ctx context.Context, slug string) (bool, error)
	ReferralCount(ctx context.Context, inviter int64) (int, error)
	ReferralEarned(ctx context.Context, inviter int64) (map[string]int64, error)
}

// referralSettings is the program as the owner set it; off when unreadable.
func (b *Bot) referralSettings(ctx context.Context) (referralStore, referral.Settings) {
	st, ok := storeAs[referralStore](b)
	if !ok {
		return nil, referral.Settings{}
	}
	rows, err := st.SettingsByKeys(ctx, []string{referral.KeyOn, referral.KeyPercent})
	if err != nil {
		b.log.Warn("referral settings", "err", err)
	}
	return st, referral.Parse(rows)
}

// invitationOf is the inviter a «/start ref_<id>» names, when it is an
// invitation and not a file link that happens to look like one.
func (b *Bot) invitationOf(ctx context.Context, payload string) (int64, bool) {
	id, ok := referral.ParsePayload(payload)
	st, has := storeAs[referralStore](b)
	if !ok || !has {
		return 0, false
	}
	taken, err := st.SlugTaken(ctx, payload)
	if err != nil {
		b.log.Warn("invitation", "err", err)
	}
	return id, err == nil && !taken
}

// recordInvitation stores the inviter of a user seen for the first time.
func (b *Bot) recordInvitation(ctx context.Context, user int64, text string) {
	f := strings.Fields(text)
	if referral.InviterOf(text) == 0 || len(f) != 2 {
		return
	}
	inviter, ok := b.invitationOf(ctx, f[1])
	st, set := b.referralSettings(ctx)
	if !ok || !set.Active() {
		return
	}
	if err := st.TouchInvitedUser(ctx, user, inviter); err != nil {
		b.log.Warn("invitation not recorded", "user", user, "err", err)
	}
}

func (b *Bot) showReferral(ctx context.Context, chat, edit, user int64) {
	back := rowsKB(b.userHomeRow(ctx))
	st, set := b.referralSettings(ctx)
	if !set.Active() {
		b.say(ctx, chat, edit, "referral.off", nil, back, "")
		return
	}
	invited, err := st.ReferralCount(ctx, user)
	if err != nil {
		b.log.Warn("referral", "err", err)
		b.sayKey(ctx, chat, edit, texts.KeyTryLater, nil)
		return
	}
	earned, err := st.ReferralEarned(ctx, user)
	if err != nil {
		b.log.Warn("referral", "err", err)
		b.sayKey(ctx, chat, edit, texts.KeyTryLater, nil)
		return
	}
	var tail []string
	for _, c := range slices.Sorted(maps.Keys(earned)) {
		tail = append(tail, b.words.HTML(ctx, chat, "referral.earned", bottext.Values{"amount": payment.Money(earned[c], pay.Currency(c))}))
	}
	vals := bottext.Values{"percent": strconv.Itoa(set.Percent) + "%",
		"link": referral.Link(b.username, user), "invited": strconv.Itoa(invited)}
	b.say(ctx, chat, edit, "referral.card", vals, back, strings.Join(tail, "\n"))
}

// inviteButton is the way to the invitation screen, when the program runs.
func (b *Bot) inviteButton(ctx context.Context) (ui.Btn, bool) {
	if _, set := b.referralSettings(ctx); !set.Active() {
		return ui.Btn{}, false
	}
	return ui.Cb(b.label(ctx, "btn.referral"), "rf:h"), true
}

// ── discount codes ─────────────────────────────────────────────────────────

// codeButton is «I have a discount code» for what token names, when codes are
// sold.
func (b *Bot) codeButton(ctx context.Context, svc *payment.Service, token string) (ui.Btn, bool) {
	if !svc.DiscountOffered(ctx) {
		return ui.Btn{}, false
	}
	return ui.Cb(b.label(ctx, "btn.code"), "by:"+token+"|k"), true
}

// refusalKey is the text that says why a discount code was not taken.
func refusalKey(err error) string {
	switch {
	case errors.Is(err, discount.ErrTooMany):
		return "code.too_many"
	case errors.Is(err, discount.ErrUsedUp):
		return "code.used_up"
	case errors.Is(err, discount.ErrPerUser):
		return "code.per_user"
	case errors.Is(err, discount.ErrMinOrder):
		return "code.min_order"
	case errors.Is(err, discount.ErrNotHere):
		return "code.not_here"
	}
	return "code.invalid"
}

// refused answers a buying press whose code no longer holds.
func (b *Bot) refused(ctx context.Context, err error) CallbackAnswer {
	return CallbackAnswer{Text: b.words.Words(ctx, refusalKey(err), nil), Alert: true}
}

var inDiscountCode = RegisterInput("discount_code", InputSpec{Show: showCodeAsk, Handle: applyTypedCode})

func showCodeAsk(ctx context.Context, b *Bot, chat, edit int64, _ map[string]string, note string) int64 {
	cancel := []ui.Btn{ui.Cb(b.label(ctx, "btn.cancel"), ui.InputCancel)}
	return b.say(ctx, chat, edit, "code.ask", nil, rowsKB(cancel), note)
}

// applyTypedCode tries the code; a refused one leaves the question open.
func applyTypedCode(ctx context.Context, b *Bot, in InputCtx) InputResult {
	svc := paySvc()
	t, ok := parseBuyToken(in.Data["tok"])
	if svc == nil || !ok || t.kind == pay.KindTopup {
		return InputResult{Err: b.words.HTML(ctx, in.Chat, texts.KeyTryLater, nil)}
	}
	subj, err := b.buySubject(ctx, svc, t)
	if err != nil {
		return InputResult{Err: b.words.HTML(ctx, in.Chat, texts.KeyTryLater, nil)}
	}
	err = svc.ApplyCode(ctx, in.User, t.token(), subj, in.Text)
	if err == nil {
		t.quote, err = svc.AppliedCode(ctx, in.User, t.token(), subj)
	}
	switch {
	case discount.IsRefusal(err) || errors.Is(err, discount.ErrTooMany):
		return InputResult{Err: b.words.HTML(ctx, in.Chat, refusalKey(err), nil)}
	case err != nil:
		b.log.Warn("discount code", "err", err)
		return InputResult{Err: b.words.HTML(ctx, in.Chat, texts.KeyTryLater, nil)}
	}
	return InputResult{Show: func(ctx context.Context, b *Bot, chat, menu int64) {
		// the question replaced the pending paywall: the file they wanted stays theirs
		if slug := in.Data["slug"]; slug != "" {
			b.setPending(ctx, in.User, paywallState(slug))
		}
		b.showBuyOptions(ctx, svc, chat, menu, in.User, t, subj, "", nil)
	}}
}
