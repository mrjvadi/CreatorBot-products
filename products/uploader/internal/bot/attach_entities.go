package bot

import (
	"context"
	"fmt"
	"strconv"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
)

// Caption formatting and video covers (Lane B).

func init() {
	// Order 10: before Lane G's storage copy (20), which wants the final item.
	RegisterAttachStep(AttachStep{Name: "entities", Order: 10, Run: captureEntities})
}

// captureEntities keeps the caption's formatting from the admin's message
// (bold, links, spoilers, custom emoji), so delivery can send it back as
// caption_entities. Before this the entities were dropped at upload and every
// caption reached users as plain text (P-09). When "remove links" is on the
// links are stripped first and the entities re-aligned (P-41).
func captureEntities(ctx context.Context, b *Bot, m *tg.Message, it *code.Item) error {
	caption := m.Caption
	ents := make([]code.Entity, 0, len(m.CaptionEntities))
	for _, e := range m.CaptionEntities {
		if e.Type == "" || e.Offset < 0 || e.Length <= 0 {
			continue
		}
		ents = append(ents, code.Entity{Type: e.Type, Offset: e.Offset, Length: e.Length, URL: e.URL, Language: e.Language, CustomEmojiID: e.CustomEmojiID})
	}
	if set, ok := b.deliverySettings(ctx); ok && set.RemoveLinks {
		caption, ents = code.StripLinks(caption, ents)
	}
	if len(ents) > 100 {
		ents = ents[:100] // the stored limit; the caption itself is kept whole
	}
	it.Caption = caption
	it.CaptionEntities = ents
	return nil
}

// ── video covers ───────────────────────────────────────────────────────────

// pendingCover waits for the photo that becomes a video's cover. data["pos"]
// is a 1-based item number, or "all" for every video of the code.
var pendingCover = RegisterPending("cover_wait", coverPhoto)

// RequestCover puts an admin into "send me the cover photo" for a code. It is
// how the panel starts the same conversation /cover does: the panel cannot
// upload a file, so it asks the admin to send the photo to the bot.
func RequestCover(ctx context.Context, st State, admin int64, id code.ID, slug code.Slug, pos string) error {
	s := pendingState{kind: pendingCover, codeID: id, slug: slug}.With("pos", pos)
	return st.Set(ctx, admin, s, pendingTTL)
}

func coverPhoto(ctx context.Context, b *Bot, m *tg.Message, st pendingState) bool {
	if len(m.Photo) == 0 {
		b.reply(ctx, m.Chat.ID, 0, "یک عکس بفرستید (یا /cancel).", nil)
		return true
	}
	// A conversation outlives the permission check that started it: an admin
	// demoted meanwhile must not finish it.
	if a, err := b.store.Admin(ctx, m.From.ID); err != nil || !a.Can(admin.ManageCodes) {
		b.clearPending(ctx, m.From.ID)
		b.reply(ctx, m.Chat.ID, 0, msgUnknownCommand, nil)
		return true
	}
	b.clearPending(ctx, m.From.ID)
	c, err := b.store.Code(ctx, st.codeID)
	if err != nil {
		b.reply(ctx, m.Chat.ID, 0, msgNoSuchCode, nil)
		return true
	}
	pos, _ := st.Get("pos")
	ref := m.Photo[len(m.Photo)-1]
	cover := code.Cover{FileID: ref.FileID, FileUniqueID: ref.FileUniqueID, TokenFingerprint: b.fingerprint}
	n := 0
	for i := range c.Items {
		if c.Items[i].Kind != code.KindVideo || !matchesPos(pos, i) {
			continue
		}
		c.Items[i].Cover = cover
		n++
	}
	if n == 0 {
		b.reply(ctx, m.Chat.ID, 0, "فایلِ ویدیویی‌ای که کاور بگیرد پیدا نشد.", nil)
		return true
	}
	b.reply(ctx, m.Chat.ID, 0, b.save(ctx, c, fmt.Sprintf("کاور روی %d ویدیو اعمال شد.", n)), nil)
	return true
}

// matchesPos reports whether item index i (0-based) is selected by pos: "all"
// (or empty) selects every item, otherwise a 1-based number.
func matchesPos(pos string, i int) bool {
	if pos == "" || pos == "all" {
		return true
	}
	n, err := strconv.Atoi(pos)
	return err == nil && n == i+1
}
