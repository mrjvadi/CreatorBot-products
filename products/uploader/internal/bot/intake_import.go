package bot

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/postimport"
	"github.com/mrjvadi/products/uploader/internal/postlink"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// The conversation that starts an import: the first post, the last post, how
// to make the codes. Posts are named by forwarding them or by their links.
//
//	im:new  im:no  im:one  im:each  im:x:<job>

const (
	impRef   = "ref"
	impFirst = "first"
	impLast  = "last"
	impAlbum = "grp"
)

var (
	pendingImpFirst = RegisterPending("imp_first", impFirstHandler)
	pendingImpLast  pendingKind
	pendingImpMode  pendingKind
)

func init() {
	pendingImpLast = RegisterPending("imp_last", impLastHandler)
	pendingImpMode = RegisterPending("imp_mode", impModeHandler)
	RegisterCallback("im:", Callback{Perm: admin.ManageCodes, Run: imCallback})
	RegisterCommand("import", Command{Perm: admin.ManageCodes, Run: cmdImport})
}

func cancelImportRow() []ui.Btn { return []ui.Btn{ui.Cb(ui.TextCancel, "im:no")} }

func firstPostScreen() ui.Screen {
	p := ui.NewPage("📥", "وارد کردن از کانال").Blank().
		Text("اولین پستِ بازه را از کانال به اینجا فوروارد کنید، یا لینک آن را بفرستید.").
		Line("مثال: " + ui.Code("https://t.me/mychannel/12")).
		Blank().Text("من و خودِ شما باید ادمینِ آن کانال باشیم. حداکثر " + ui.Int(postimport.MaxPosts) + " پیام در هر بار.").
		Text("می‌توانید هر دو لینک را در یک پیام بفرستید.")
	return p.Screen(cancelImportRow())
}

func lastPostScreen() ui.Screen {
	p := ui.NewPage("📥", "وارد کردن از کانال").Blank().
		Text("✅ پست اول گرفته شد. حالا آخرین پستِ بازه را فوروارد کنید یا لینک آن را بفرستید.")
	return p.Screen(cancelImportRow())
}

func modeScreen(title string, total int) ui.Screen {
	p := ui.NewPage("📥", "وارد کردن از کانال").Blank().
		FieldText("کانال", title).
		Field("تعداد پیام", ui.Int(int64(total))).
		Blank().Text("فایل‌ها چطور ذخیره شوند؟ (هر آلبوم یک پست است.)")
	s := p.Screen()
	s.Add(ui.Primary("📦 همه در یک کد", "im:one"))
	s.Add(ui.Cb("🔢 هر پست یک کد", "im:each"))
	s.Add(cancelImportRow()...)
	return s
}

func refusalText(r postimport.Reason) string {
	switch r {
	case postimport.ReasonNotAChannel:
		return "این چت کانال نیست؛ فقط از کانال می‌شود وارد کرد."
	case postimport.ReasonBotNotAdmin:
		return "ربات ادمینِ این کانال نیست. ربات را ادمین کنید و دوباره امتحان کنید."
	case postimport.ReasonUserNotAdmin:
		return "شما ادمینِ این کانال نیستید؛ فقط ادمینِ خودِ کانال می‌تواند فایل‌هایش را وارد کند."
	case postimport.ReasonProtected:
		return "محتوای این کانال محافظت‌شده است و قابل فوروارد نیست. «محدودیتِ ذخیرهٔ محتوا» را در تنظیمات کانال خاموش کنید."
	case postimport.ReasonLostAccess:
		return "وسط کار دسترسی ربات قطع شد. ادمین بودنِ ربات در کانال و کانال ذخیره را بررسی کنید."
	case postimport.ReasonNoPermission:
		return "دسترسی شما برای مدیریت کدها برداشته شده است."
	}
	return "تلگرام جواب نداد. کمی بعد دوباره امتحان کنید."
}

func cmdImport(ctx context.Context, b *Bot, c CmdContext) string {
	if _, ok := b.importTG(); !ok {
		return "وارد کردن از کانال در این ربات فعال نیست."
	}
	b.startImport(ctx, c.Chat, c.User, 0)
	if links := postlink.Find(c.Rest); len(links) > 0 {
		b.takePosts(ctx, c.Msg, pendingState{kind: pendingImpFirst}, links)
	}
	return ""
}

func (b *Bot) startImport(ctx context.Context, chat, user, editMsg int64) {
	b.setPending(ctx, user, pendingState{kind: pendingImpFirst})
	b.Render(ctx, chat, editMsg, firstPostScreen())
}

// namedPosts reads which posts a message names: a forwarded channel post, or
// links in its text.
func namedPosts(m *tg.Message) []postlink.Post {
	if o := m.ForwardOrigin; o != nil {
		if o.Type != "channel" || o.Chat == nil {
			return nil
		}
		return []postlink.Post{{Chat: strconv.FormatInt(o.Chat.ID, 10), ID: o.MessageID}}
	}
	return postlink.Find(m.Text)
}

// stillMayImport re-reads the permission: a conversation outlives the check
// that started it.
func (b *Bot) stillMayImport(ctx context.Context, m *tg.Message) bool {
	a, err := b.store.Admin(ctx, m.From.ID)
	if err == nil && a.Can(admin.ManageCodes) {
		return true
	}
	b.clearPending(ctx, m.From.ID)
	return false
}

func impFirstHandler(ctx context.Context, b *Bot, m *tg.Message, st pendingState) bool {
	if !b.stillMayImport(ctx, m) {
		return false
	}
	posts := namedPosts(m)
	if len(posts) == 0 {
		b.Render(ctx, m.Chat.ID, 0, firstPostScreen().WithNote("این پیام پستِ کانال نیست؛ پست را فوروارد کنید یا لینکش را بفرستید."))
		return true
	}
	b.takePosts(ctx, m, st, posts)
	return true
}

// takePosts takes the first post, or both ends of the range.
func (b *Bot) takePosts(ctx context.Context, m *tg.Message, _ pendingState, posts []postlink.Post) {
	st := pendingState{kind: pendingImpLast}.
		With(impRef, posts[0].Chat).With(impFirst, strconv.FormatInt(posts[0].ID, 10)).With(impAlbum, m.MediaGroupID)
	if len(posts) > 1 {
		b.takeLast(ctx, m, st, posts[1])
		return
	}
	b.setPending(ctx, m.From.ID, st)
	b.Render(ctx, m.Chat.ID, 0, lastPostScreen())
}

func impLastHandler(ctx context.Context, b *Bot, m *tg.Message, st pendingState) bool {
	if !b.stillMayImport(ctx, m) {
		return false
	}
	// The other files of an album forwarded as the first post.
	if m.MediaGroupID != "" && m.MediaGroupID == mapVal(st, impAlbum) {
		b.lowerFirst(ctx, m, st)
		return true
	}
	posts := namedPosts(m)
	if len(posts) == 0 {
		b.Render(ctx, m.Chat.ID, 0, lastPostScreen().WithNote("این پیام پستِ کانال نیست؛ پست را فوروارد کنید یا لینکش را بفرستید."))
		return true
	}
	b.takeLast(ctx, m, st, posts[0])
	return true
}

func (b *Bot) lowerFirst(ctx context.Context, m *tg.Message, st pendingState) {
	first, _ := strconv.ParseInt(mapVal(st, impFirst), 10, 64)
	if p := namedPosts(m); len(p) > 0 && p[0].ID < first {
		b.setPending(ctx, m.From.ID, st.With(impFirst, strconv.FormatInt(p[0].ID, 10)))
	}
}

// takeLast checks the range and the rights, then asks how to make the codes.
func (b *Bot) takeLast(ctx context.Context, m *tg.Message, st pendingState, last postlink.Post) {
	user, chat := m.From.ID, m.Chat.ID
	refuse := func(note string) {
		b.setPending(ctx, user, st)
		b.Render(ctx, chat, 0, lastPostScreen().WithNote(note))
	}
	api, ok := b.importTG()
	if !ok {
		refuse("وارد کردن از کانال در این ربات فعال نیست.")
		return
	}
	ref := mapVal(st, impRef)
	first, _ := strconv.ParseInt(mapVal(st, impFirst), 10, 64)
	source, reason, err := postimport.Check(ctx, api, b.botID, user, ref)
	switch {
	case err != nil:
		b.log.Warn("import check", "err", err)
		refuse(refusalText(postimport.ReasonUnreachable))
		return
	case reason != postimport.ReasonNone:
		b.clearPending(ctx, user)
		b.Render(ctx, chat, 0, ui.NewPage("⚠️", "وارد نشد").Blank().Text(refusalText(reason)).
			Screen([]ui.Btn{ui.Cb("🔄 دوباره", "im:new"), ui.Cb(ui.TextHome, ui.HomeData)}))
		return
	case !b.sameChannel(ctx, api, source, last.Chat):
		refuse("پست آخر از کانال دیگری است. هر دو پست باید از یک کانال باشند.")
		return
	case last.ID < first:
		refuse("پست آخر نمی‌تواند پیش از پست اول باشد.")
		return
	case postimport.CheckRange(first, last.ID) != nil:
		refuse("این بازه " + ui.Int(last.ID-first+1) + " پیام است؛ حداکثر " + ui.Int(postimport.MaxPosts) + " پیام در هر بار.")
		return
	}
	next := st.With(impLast, strconv.FormatInt(last.ID, 10))
	next.kind = pendingImpMode
	b.setPending(ctx, user, next)
	b.Render(ctx, chat, 0, modeScreen(source.Title, int(last.ID-first+1)))
}

// sameChannel compares ref with the checked channel; anything unreadable is
// another channel.
func (b *Bot) sameChannel(ctx context.Context, api importAPI, source tg.Chat, ref string) bool {
	if ref == strconv.FormatInt(source.ID, 10) || strings.EqualFold(ref, "@"+source.Username) {
		return true
	}
	other, err := api.GetChat(ctx, ref)
	return err == nil && other.ID == source.ID
}

// impModeHandler swallows the rest of an album forwarded as the last post.
func impModeHandler(_ context.Context, _ *Bot, m *tg.Message, _ pendingState) bool {
	return m.ForwardOrigin != nil
}

func imCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	verb, arg, _ := strings.Cut(c.Arg, ":")
	switch verb {
	case "new":
		if _, ok := b.importTG(); !ok {
			return CallbackAnswer{Text: "وارد کردن از کانال در این ربات فعال نیست.", Alert: true}
		}
		b.startImport(ctx, c.Chat, c.User, c.MessageID)
	case "no":
		if st, ok := b.pendingFor(ctx, c.User); ok && (st.kind == pendingImpFirst || st.kind == pendingImpLast || st.kind == pendingImpMode) {
			b.clearPending(ctx, c.User)
		}
		b.Render(ctx, c.Chat, c.MessageID, cancelledScreen())
	case "one", "each":
		b.createImport(ctx, c, postimport.Mode(verb))
	case "x":
		return b.cancelImport(ctx, arg)
	}
	return CallbackAnswer{}
}

func (b *Bot) createImport(ctx context.Context, c CallbackCtx, mode postimport.Mode) {
	st, ok := b.pendingFor(ctx, c.User)
	s, have := storeAs[intakeStore](b)
	if !ok || !have || st.kind != pendingImpMode {
		b.Render(ctx, c.Chat, c.MessageID, expiredScreen())
		return
	}
	first, _ := strconv.ParseInt(mapVal(st, impFirst), 10, 64)
	last, _ := strconv.ParseInt(mapVal(st, impLast), 10, 64)
	j, err := s.CreateImport(ctx, postimport.Job{UserID: c.User, Source: mapVal(st, impRef), First: first, Last: last, Mode: mode, ProgressMsg: c.MessageID})
	switch {
	case errors.Is(err, store.ErrConflict):
		b.Render(ctx, c.Chat, c.MessageID, ui.NewPage("📥", "یک ورود در حال اجراست").Blank().
			Text("تا تمام شدن یا لغوِ آن، ورود تازه شروع نمی‌شود. بعد دوباره یکی از گزینه‌ها را بزنید.").
			Screen([]ui.Btn{ui.Cb("📦 همه در یک کد", "im:one"), ui.Cb("🔢 هر پست یک کد", "im:each")}, cancelImportRow()))
		return
	case err != nil:
		b.log.Error("create import", "err", err)
		b.Render(ctx, c.Chat, c.MessageID, internalErr(ui.D("im", string(mode))))
		return
	}
	b.clearPending(ctx, c.User)
	b.Render(ctx, c.Chat, c.MessageID, progressScreen(j))
}

func (b *Bot) cancelImport(ctx context.Context, arg string) CallbackAnswer {
	s, ok := storeAs[intakeStore](b)
	id, err := strconv.ParseInt(arg, 10, 64)
	if !ok || err != nil {
		return CallbackAnswer{}
	}
	switch err := s.CancelImport(ctx, id); {
	case errors.Is(err, store.ErrNotFound):
		return CallbackAnswer{Text: "این ورود قبلاً تمام شده است.", Alert: true}
	case err != nil:
		b.log.Error("cancel import", "err", err)
		return CallbackAnswer{Text: "کاری انجام نشد. کمی بعد دوباره امتحان کنید.", Alert: true}
	}
	return CallbackAnswer{Text: "↩️ لغو شد"}
}
