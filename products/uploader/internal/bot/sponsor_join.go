package bot

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"strings"

	sponsorv1 "github.com/mrjvadi/platform-contracts/sponsor/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/texts"
)

// The shared campaign link (LAW-ADS-LINK-01): the slot button is a callback,
// not the URL. The explicit click records a JoinIntent for this user, this
// campaign and this chat; only after that publish succeeds is the one shared
// join-request link shown. Showing the slot creates no intent, and a click
// that could not be recorded shows no link — the user would otherwise land
// in a join request nobody may approve or pay for.

const sponsorJoinPrefix = "sj:"

// sponsorJoinData is the callback of a shared-link slot button.
func sponsorJoinData(campaign, chat int64) string {
	return sponsorJoinPrefix + strconv.FormatInt(campaign, 10) + ":" + strconv.FormatInt(chat, 10)
}

// pressSponsorJoin handles that callback. The slot must still be the signed
// one for this chat and campaign: a forged or stale button (another
// campaign, a slot that is gone, a legacy per-instance link) records nothing.
func (b *Bot) pressSponsorJoin(ctx context.Context, q *tg.CallbackQuery) {
	rest := strings.TrimPrefix(q.Data, sponsorJoinPrefix)
	campaignText, chatText, found := strings.Cut(rest, ":")
	campaign, err1 := strconv.ParseInt(campaignText, 10, 64)
	chat, err2 := strconv.ParseInt(chatText, 10, 64)
	slot, ok := b.sponsored.Lookup(chat)
	if !found || err1 != nil || err2 != nil || !ok || !slot.SharedLink || slot.CampaignID != campaign {
		b.answerStale(ctx, q)
		return
	}
	if b.report == nil || b.inst == "" {
		_ = b.tg.AnswerCallbackQuery(ctx, q.ID, b.label(ctx, texts.KeyUnavailable), true)
		return
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		_ = b.tg.AnswerCallbackQuery(ctx, q.ID, b.label(ctx, texts.KeyUnavailable), true)
		return
	}
	intent := sponsorv1.JoinIntent{
		Instance: b.inst, CampaignID: campaign, ChatID: chat,
		UserID: q.From.ID, Nonce: hex.EncodeToString(raw[:]), ClickedAt: b.now().UTC(),
	}
	if err := intent.Validate(); err != nil {
		b.log.Warn("join intent refused", "chat", chat, "err", err)
		_ = b.tg.AnswerCallbackQuery(ctx, q.ID, b.label(ctx, texts.KeyUnavailable), true)
		return
	}
	if err := b.report.Publish(ctx, sponsorv1.SubjJoinIntent, intent); err != nil {
		b.log.Warn("join intent not recorded", "chat", chat, "err", err)
		_ = b.tg.AnswerCallbackQuery(ctx, q.ID, b.label(ctx, texts.KeyUnavailable), true)
		return
	}
	_ = b.tg.AnswerCallbackQuery(ctx, q.ID, "", false)
	kb := &tg.InlineKeyboardMarkup{InlineKeyboard: [][]tg.InlineKeyboardButton{
		{{Text: slot.Title, URL: slot.JoinURL}},
	}}
	b.sayKey(ctx, q.Message.Chat.ID, 0, texts.KeyNotMember, kb)
}
