package bot

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/codelink"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// The named links of a code, for admins.
//
//	ln:l:<code>            the list          ln:a:<code>       add (typed name)
//	ln:o:<code>:<id>       one link          ln:t:<code>:<id>  on/off
//	ln:e:<code>:<id>[:<d>] expiry in days    ln:c:<code>:<id>[:<n>] limit of people
//	ln:d:<code>:<id>       delete question   ln:y:<code>:<id>  delete
//	ln:n:<code>[:y]        only through named links

type linkAdminStore interface {
	CodeLinks(ctx context.Context, id code.ID) ([]codelink.Link, error)
	Link(ctx context.Context, id int64) (codelink.Link, error)
	LinkStats(ctx context.Context, id code.ID) (map[int64]codelink.Stats, error)
	CreateLink(ctx context.Context, l codelink.Link) (codelink.Link, error)
	PatchLink(ctx context.Context, codeID code.ID, id int64, p store.LinkPatch) (codelink.Link, error)
	DeleteLink(ctx context.Context, codeID code.ID, id int64) error
	NamedLinksOnly(ctx context.Context, id code.ID) (bool, error)
	SetNamedLinksOnly(ctx context.Context, id code.ID, only bool) error
}

const (
	msgLinksNoStore   = "لینک‌های نام‌دار الان در دسترس نیست."
	msgLinkGone       = "این لینک دیگر نیست؛ شاید حذف شده."
	msgLinkNameBad    = "نام لینک 1 تا 64 نویسه است."
	msgOwnLinkStays   = "لینک خودِ کد همچنان کار می‌کند؛ خاموش‌کردنِ لینکِ نام‌دار، کسی را که لینک اصلی را دارد متوقف نمی‌کند."
	msgOwnLinkClosed  = "لینک خودِ کد بسته است؛ فقط لینک‌های نام‌دار فایل را می‌دهند."
	msgCloseOwnAsk    = "لینک‌هایی که قبلاً با نامِ خودِ کد به اشتراک گذاشته‌اید دیگر کار نمی‌کنند. کد در جستجو و فهرست‌ها هم دیده نمی‌شود."
	msgLinkAddedToast = "🔗 لینک ساخته شد"
)

func init() {
	RegisterCallback("ln:", Callback{Perm: admin.ManageCodes, Run: linkMenu})
}

func (b *Bot) linkAdmin() (linkAdminStore, bool) { return storeAs[linkAdminStore](b) }

// codeLinkButton is the code page's way into the links.
func codeLinkButton(id code.ID) ui.Btn {
	return ui.Cb("🔗 لینک‌های نام‌دار", ui.D("ln", "l", string(id)))
}

// linkMenu is the whole of ln:.
func linkMenu(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	parts := strings.Split(c.Arg, ":")
	if len(parts) < 2 {
		return CallbackAnswer{}
	}
	ls, ok := b.linkAdmin()
	if !ok {
		return CallbackAnswer{Text: msgLinksNoStore, Alert: true}
	}
	cd, found := b.loadCodeByID(ctx, parts[1])
	if !found {
		b.Render(ctx, c.Chat, c.MessageID, codeGone())
		return CallbackAnswer{}
	}
	show := func(s ui.Screen) { b.Render(ctx, c.Chat, c.MessageID, s) }
	switch parts[0] {
	case "l":
		show(b.linkListScreen(ctx, ls, cd))
	case "a":
		b.AskInput(ctx, inLinkName, c.Chat, c.User, c.MessageID, ui.D("ln", "l", parts[1]), map[string]string{"code": parts[1]})
	case "n":
		return b.linkNamedOnly(ctx, ls, c, cd, len(parts) > 2)
	default:
		return b.oneLinkMenu(ctx, ls, c, cd, parts)
	}
	return CallbackAnswer{}
}

func (b *Bot) linkNamedOnly(ctx context.Context, ls linkAdminStore, c CallbackCtx, cd code.Code, confirmed bool) CallbackAnswer {
	id := string(cd.ID)
	only, err := ls.NamedLinksOnly(ctx, cd.ID)
	if err != nil {
		return CallbackAnswer{Text: plainText(msgTryLater), Alert: true}
	}
	if !only && !confirmed {
		s := ui.NewPage("🔒", "فقط با لینک نام‌دار").Blank().Line(ui.Warn(msgCloseOwnAsk)).Screen()
		s.Add(ui.Danger("بله، لینک خودِ کد بسته شود", ui.D("ln", "n", id, "y")))
		s.Add(ui.Nav(ui.D("ln", "l", id))...)
		b.Render(ctx, c.Chat, c.MessageID, s)
		return CallbackAnswer{}
	}
	if err := ls.SetNamedLinksOnly(ctx, cd.ID, !only); err != nil {
		b.log.Warn("set named links only", "err", err)
		return CallbackAnswer{Text: plainText(msgTryLater), Alert: true}
	}
	b.Render(ctx, c.Chat, c.MessageID, b.linkListScreen(ctx, ls, cd))
	return CallbackAnswer{Text: "🔒 " + onOffFa(!only)}
}

var inLinkName = RegisterInput("link_name", InputSpec{
	Perm: admin.ManageCodes,
	Prompt: func(map[string]string) ui.Screen {
		return ui.PromptIcon("➕", "لینک تازه", "نام لینک را بنویسید؛ فقط خودتان می‌بینید.", "کانال اول", ui.InputCancel)
	},
	Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
		ctx = store.WithActor(ctx, in.User, "typed input")
		ls, ok := b.linkAdmin()
		cd, found := b.loadCodeByID(ctx, in.Data["code"])
		if !ok || !found {
			s := codeGone()
			return InputResult{Done: &s}
		}
		l, err := ls.CreateLink(ctx, codelink.Link{CodeID: cd.ID, Name: in.Text, CreatedBy: in.User})
		if errors.Is(err, store.ErrInvalid) {
			return InputResult{Err: msgLinkNameBad}
		}
		if err != nil {
			b.log.Error("create link", "err", err)
			return InputResult{Err: msgTryLater}
		}
		s := b.linkScreen(ctx, ls, cd, l)
		return InputResult{Done: &s}
	},
})

var inLinkLimit = RegisterInput("link_limit", InputSpec{
	Perm: admin.ManageCodes,
	Prompt: func(map[string]string) ui.Screen {
		return ui.PromptIcon("👥", "سقف نفرات", "حداکثر چند نفر از این لینک فایل بگیرند؟ 0 یعنی بدون سقف.", "50", ui.InputCancel)
	},
	Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
		ctx = store.WithActor(ctx, in.User, "typed input")
		n, ok := parseCount(in.Text)
		if !ok {
			return InputResult{Err: msgNotANumber}
		}
		ls, have := b.linkAdmin()
		cd, found := b.loadCodeByID(ctx, in.Data["code"])
		lid, err := strconv.ParseInt(in.Data["link"], 10, 64)
		if !have || !found || err != nil {
			s := codeGone()
			return InputResult{Done: &s}
		}
		l, err := ls.PatchLink(ctx, cd.ID, lid, store.LinkPatch{MaxPeople: &n})
		if err != nil {
			b.log.Warn("change link", "err", err)
			return InputResult{Err: msgTryLater}
		}
		s := b.linkScreen(ctx, ls, cd, l)
		return InputResult{Done: &s}
	},
})

// ownLinkIsClosed is what the code page says about its own link.
func (b *Bot) ownLinkIsClosed(ctx context.Context, id code.ID) bool {
	ls, ok := b.linkAdmin()
	if !ok {
		return false
	}
	only, err := ls.NamedLinksOnly(ctx, id)
	return err == nil && only
}
