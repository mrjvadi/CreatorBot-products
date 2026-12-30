package bot

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/codelink"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// linkVerb is one callback that names one link.
type linkVerb struct {
	b      *Bot
	ls     linkAdminStore
	c      CallbackCtx
	code   code.Code
	link   codelink.Link
	codeID string // as it came in the callback
	linkID string
	value  string
}

func (v linkVerb) show(ctx context.Context, s ui.Screen) {
	v.b.Render(ctx, v.c.Chat, v.c.MessageID, s)
}

func (v linkVerb) patch(ctx context.Context, p store.LinkPatch) CallbackAnswer {
	return v.b.patchLinkAndShow(ctx, v.ls, v.c, v.code, v.link.ID, p)
}

var linkVerbs = map[string]func(context.Context, linkVerb) CallbackAnswer{
	"o": openLinkVerb, "t": toggleLinkVerb, "e": expiryVerb, "c": limitVerb,
	"k": typeLimitVerb, "d": askDeleteLinkVerb, "y": deleteLinkVerb,
}

// oneLinkMenu handles the verbs that name one link.
func (b *Bot) oneLinkMenu(ctx context.Context, ls linkAdminStore, c CallbackCtx, cd code.Code, parts []string) CallbackAnswer {
	run := linkVerbs[parts[0]]
	if run == nil || len(parts) < 3 {
		return CallbackAnswer{}
	}
	lid, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		return CallbackAnswer{}
	}
	l, err := ls.Link(ctx, lid)
	if err != nil || l.CodeID != cd.ID {
		b.Render(ctx, c.Chat, c.MessageID, b.linkListScreen(ctx, ls, cd))
		return CallbackAnswer{Text: msgLinkGone, Alert: true}
	}
	v := linkVerb{b: b, ls: ls, c: c, code: cd, link: l, codeID: parts[1], linkID: parts[2]}
	if len(parts) > 3 {
		v.value = parts[3]
	}
	return run(ctx, v)
}

func openLinkVerb(ctx context.Context, v linkVerb) CallbackAnswer {
	v.show(ctx, v.b.linkScreen(ctx, v.ls, v.code, v.link))
	return CallbackAnswer{}
}

func toggleLinkVerb(ctx context.Context, v linkVerb) CallbackAnswer {
	on := !v.link.Active
	return v.patch(ctx, store.LinkPatch{Active: &on})
}

func expiryVerb(ctx context.Context, v linkVerb) CallbackAnswer {
	if v.value == "" {
		v.show(ctx, linkPicker(v.code.ID, v.link, "e", "انقضای لینک", v.b.expiryChips(v.code.ID, v.link)))
		return CallbackAnswer{}
	}
	days, ok := parseCount(v.value)
	if !ok {
		return CallbackAnswer{}
	}
	var at time.Time // zero takes the expiry away
	if days > 0 {
		at = v.b.now().AddDate(0, 0, days)
	}
	return v.patch(ctx, store.LinkPatch{ExpiresAt: &at})
}

func limitVerb(ctx context.Context, v linkVerb) CallbackAnswer {
	if v.value == "" {
		v.show(ctx, linkPicker(v.code.ID, v.link, "c", "سقف نفرات", limitChips(v.code.ID, v.link)))
		return CallbackAnswer{}
	}
	n, ok := parseCount(v.value)
	if !ok {
		return CallbackAnswer{}
	}
	return v.patch(ctx, store.LinkPatch{MaxPeople: &n})
}

func typeLimitVerb(ctx context.Context, v linkVerb) CallbackAnswer {
	v.b.AskInput(ctx, inLinkLimit, v.c.Chat, v.c.User, v.c.MessageID, ui.D("ln", "o", v.codeID, v.linkID),
		map[string]string{"code": v.codeID, "link": v.linkID})
	return CallbackAnswer{}
}

func askDeleteLinkVerb(ctx context.Context, v linkVerb) CallbackAnswer {
	s := ui.NewPage("🗑", "حذف لینک").Blank().FieldText("لینک", v.link.Name).
		Text("آمار این لینک هم پاک می‌شود و نشانیِ آن دیگر کار نمی‌کند.").Screen()
	s.Add(ui.Danger("بله، حذف شود", ui.D("ln", "y", v.codeID, v.linkID)))
	s.Add(ui.Nav(ui.D("ln", "o", v.codeID, v.linkID))...)
	v.show(ctx, s)
	return CallbackAnswer{}
}

func deleteLinkVerb(ctx context.Context, v linkVerb) CallbackAnswer {
	if err := v.ls.DeleteLink(ctx, v.code.ID, v.link.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		v.b.log.Warn("delete link", "err", err)
		return CallbackAnswer{Text: plainText(msgTryLater), Alert: true}
	}
	v.show(ctx, v.b.linkListScreen(ctx, v.ls, v.code))
	return CallbackAnswer{Text: "🗑 لینک حذف شد"}
}

func (b *Bot) patchLinkAndShow(ctx context.Context, ls linkAdminStore, c CallbackCtx, cd code.Code, lid int64, p store.LinkPatch) CallbackAnswer {
	out, err := ls.PatchLink(ctx, cd.ID, lid, p)
	if err != nil {
		b.log.Warn("change link", "err", err)
		return CallbackAnswer{Text: plainText(msgTryLater), Alert: true}
	}
	b.Render(ctx, c.Chat, c.MessageID, b.linkScreen(ctx, ls, cd, out))
	return CallbackAnswer{Text: "✅ ذخیره شد"}
}
