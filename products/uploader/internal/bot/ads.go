package bot

import (
	"context"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/membership"
	"github.com/mrjvadi/products/kit/promoplan"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/gate"
	"github.com/mrjvadi/products/uploader/internal/switches"
)

// Ad buttons of the paired promo bot. They come after the platform's slots and
// the renter's own locks. A mandatory ad whose chat is known is required like a
// lock (an answer nobody can give is the honest «later», never a pass); an
// optional one, and one with no chat behind it, is only shown. Ads are
// decoration: any failure here means fewer buttons, never a blocked file.

const adsProvider = "ads"

func init() {
	RegisterEvidenceProvider(EvidenceProvider{Name: adsProvider, Order: 30, Run: adsEvidence})
}

// activeAds is the ads on now, within the owner's cap.
func (b *Bot) activeAds(ctx context.Context) []linkv1.PlanButton {
	if b.ads == nil || !b.switchedOn(ctx, switches.PromoAds) {
		return nil
	}
	raw, _ := b.store.Setting(ctx, promoplan.SettingMax) // unreadable: the default cap
	return b.ads.Active(ctx, b.now(), promoplan.ClampMax(raw))
}

// adsEvidence asks about the chats of the ads and appends them to the gate's
// evidence: mandatory ones as required, optional ones as offered.
func adsEvidence(ctx context.Context, b *Bot, _ code.Code, user int64, ev *gate.Evidence) (unverifiable bool) {
	var required, optional []int64
	for _, a := range b.activeAds(ctx) {
		if a.ChatID == 0 {
			continue
		}
		if _, checked := ev.Member[a.ChatID]; !checked {
			res := b.members.Check(ctx, a.ChatID, user)
			switch {
			case res.Verdict == membership.Unknown:
				unverifiable = unverifiable || a.Mandatory
			default:
				ev.Member[a.ChatID] = res.Verdict == membership.In
			}
		}
		if a.Mandatory {
			required = append(required, a.ChatID)
		} else {
			optional = append(optional, a.ChatID)
		}
	}
	ev.Sponsored = append(append([]int64(nil), ev.Sponsored...), required...)
	ev.Optional = append(ev.Optional, optional...)
	return unverifiable
}

// adByChat is the active ads that have a chat, by that chat.
func (b *Bot) adByChat(ctx context.Context) map[int64]linkv1.PlanButton {
	out := map[int64]linkv1.PlanButton{}
	for _, a := range b.activeAds(ctx) {
		if a.ChatID != 0 {
			out[a.ChatID] = a
		}
	}
	return out
}

// adButton is the ad as a button: the URL exactly as given (it carries the
// attribution), the style the ad asked for.
func adButton(a linkv1.PlanButton) tg.InlineKeyboardButton {
	title := a.Title
	if title == "" {
		title = msgOptionalDefault
	}
	return tg.InlineKeyboardButton{Text: title, URL: a.URL, Style: a.Style}
}

// adRows is the ads to show besides the required ones: plain links, and the
// optional chats in optional (the ones the user is not in). A guardian ticket
// that skips the bot's own locks skips the ads too.
func (b *Bot) adRows(ctx context.Context, user int64, slug code.Slug, optional []int64) [][]tg.InlineKeyboardButton {
	if g, ok := b.grantFor(ctx, user, slug); ok && g == grantSkip {
		return nil
	}
	want := map[int64]bool{}
	for _, c := range optional {
		want[c] = true
	}
	var rows [][]tg.InlineKeyboardButton
	for _, a := range b.activeAds(ctx) {
		shown := a.ChatID == 0 || (!a.Mandatory && want[a.ChatID])
		if shown && a.URL != "" {
			rows = append(rows, []tg.InlineKeyboardButton{adButton(a)})
		}
	}
	return rows
}

// adsGateEverything reports whether a mandatory ad with a chat is on, i.e.
// every code is behind a membership gate.
func (b *Bot) adsGateEverything(ctx context.Context) bool {
	for _, a := range b.activeAds(ctx) {
		if a.Mandatory && a.ChatID != 0 {
			return true
		}
	}
	return false
}
