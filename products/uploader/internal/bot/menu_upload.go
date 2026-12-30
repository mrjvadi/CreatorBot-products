package bot

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// S12 receiving the files, S13 the result, and the offer for a file an admin
// sends out of the blue. Spec 3.4 and owner decisions 6:
//
//   - «➕ آپلود جدید» waits for files; the code (a draft with a random name and
//     the prefix) is made with the FIRST file, not before.
//   - one message shows the running count and is re-sent after each file so
//     its «✅ پایان» button is always the last thing in the chat; the members
//     of one album edit it instead of piling up.
//   - «↩️ لغو» after files asks, and then deletes the draft.
//   - «✅ پایان» (or /done) shows the link with a copy button.
//
// The conversation is the existing pendingAttach (so /attach and the panel's
// "send me the files" bridge are the same thing) with a little data: mode
// "new" (a draft that cancel may delete) or empty (files for a code that
// already existed), menu (the message showing the buttons), grp and gn (the
// album being counted).
//
//	n:go   n:no[:<id>]   n:noy:<id>   n:back:<id>   n:end:<id>
//	n:from:<oid>  n:pick:<oid>  n:pk:<page>  n:to:<id>        (the offer)

func init() {
	RegisterCallback("n:", Callback{Perm: admin.ManageCodes, Run: nCallback})
	RegisterMessageHook(MessageHook{Name: "n.offer", Order: 70, Run: offerHook})

	RegisterShortcut("newcode", Shortcut{Perm: admin.ManageCodes, Open: func(ctx context.Context, b *Bot, c CmdContext) ui.Screen {
		b.beginNewUpload(ctx, c.User, 0)
		return uploadPromptScreen("آپلود جدید", nil)
	}})
	RegisterShortcut("done", Shortcut{Perm: admin.ManageCodes, Open: func(ctx context.Context, b *Bot, c CmdContext) ui.Screen {
		return b.doneShortcut(ctx, c.User)
	}})
}

const (
	upModeKey  = "mode" // "new" for a draft
	upMenuKey  = "menu"
	upGroupKey = "grp"
	upCountKey = "gn"
)

// ── screens ────────────────────────────────────────────────────────────────

// uploadPromptScreen is S12 before the first file. c is the code the files go
// to when it already exists.
func uploadPromptScreen(title string, c *code.Code) ui.Screen {
	p := ui.NewPage("➕", title).Blank()
	cancel := "n:no"
	if c != nil {
		p.Field("کد", ui.Code(string(c.Slug)))
		cancel = ui.D("n", "no", string(c.ID))
	}
	p.Text("فایل‌ها را بفرستید؛ عکس، ویدیو، سند، صدا یا آلبوم.")
	p.Text("لینک (مثلاً لینک خصوصی یوتیوب) را هم می‌توانید بفرستید.")
	p.Text("هر تعداد که بخواهید؛ در آخر «پایان» را بزنید.")
	return p.Screen([]ui.Btn{ui.Cb(ui.TextCancel, cancel)})
}

// uploadingScreen is S12 after a file: how many arrived and the two buttons.
func uploadingScreen(c code.Code, total int, last string, isNew bool) ui.Screen {
	id := string(c.ID)
	title := "افزودن فایل"
	if isNew {
		title = "آپلود جدید"
	}
	p := ui.NewPage("➕", title).Blank()
	if !isNew {
		p.Field("کد", ui.Code(string(c.Slug)))
	}
	line := "✅ " + countFa(total, "فایل") + " دریافت شد"
	if !isNew {
		line = "✅ " + countFa(total, "فایل") + " در کد است"
	}
	if last != "" {
		line += " (آخرین: " + last + ")"
	}
	p.Text(line + ".")
	p.Text("باز هم بفرستید، یا «پایان» را بزنید.")
	s := p.Screen()
	s.Add(ui.Success("✅ پایان", ui.D("n", "end", id)))
	s.Add(ui.Cb(ui.TextCancel, ui.D("n", "no", id)))
	return s
}

// uploadResultScreen is S13.
func (b *Bot) uploadResultScreen(c code.Code, heading string) ui.Screen {
	id := string(c.ID)
	p := ui.NewPage("✅", heading).Blank().Field("کد", ui.Code(string(c.Slug)))
	title := "بدون عنوان"
	if !isUntitled(c) {
		title = c.Title
	}
	p.Line(countFa(len(c.Items), "فایل") + " · " + ui.Esc(shorten(title, 40)))
	link := b.deepLink(c.Slug)
	if link != "" {
		p.Blank().Line("لینک:").Line(ui.Code(link))
	} else {
		p.Blank().Text("کاربر باید کد را برای ربات بفرستد.")
	}
	if c.IsEmpty() {
		p.Blank().Line(ui.Warn("این کد هنوز فایل ندارد."))
	}
	s := p.Screen()
	switch {
	case link != "":
		s.Add(ui.CopyBtn("📋 کپی لینک", link).Styled(ui.StylePrimary), ui.Link("📤 اشتراک‌گذاری", shareURL(link)))
	default:
		s.Add(ui.CopyBtn("📋 کپی کد", string(c.Slug)).Styled(ui.StylePrimary))
	}
	s.Add(ui.Cb("✏️ عنوان و نام کد", ui.D("c", "i", id, "ti")), ui.Cb("⚙️ تنظیمات این کد", ui.D("c", "o", id)))
	s.Add(ui.Cb("➕ آپلود دیگر", "n:go"), ui.Cb(ui.TextHome, ui.HomeData))
	return s
}

// ── starting ───────────────────────────────────────────────────────────────

// beginNewUpload makes the admin ready to send files for a new code.
func (b *Bot) beginNewUpload(ctx context.Context, user, menu int64) {
	st := pendingState{kind: pendingAttach}.With(upModeKey, "new")
	if menu != 0 {
		st = st.With(upMenuKey, strconv.FormatInt(menu, 10))
	}
	b.setPending(ctx, user, st)
}

// cmenuAddFiles is «➕ افزودن فایل» of a code: the same waiting state for a
// code that exists.
func (b *Bot) cmenuAddFiles(ctx context.Context, c CallbackCtx, id string) CallbackAnswer {
	cd, ok := b.loadCodeByID(ctx, id)
	if !ok {
		b.Render(ctx, c.Chat, c.MessageID, codeGone())
		return CallbackAnswer{}
	}
	b.startAddFiles(ctx, c.Chat, c.User, c.MessageID, cd, "افزودن فایل")
	return CallbackAnswer{}
}

func (b *Bot) startAddFiles(ctx context.Context, chat, user, editMsg int64, cd code.Code, title string) {
	id := b.Render(ctx, chat, editMsg, uploadPromptScreen(title, &cd))
	st := pendingState{kind: pendingAttach, codeID: cd.ID, slug: cd.Slug}
	if id != 0 {
		st = st.With(upMenuKey, strconv.FormatInt(id, 10))
	}
	b.setPending(ctx, user, st)
}

// newDraft makes the code a new upload goes into: a random free name with the
// instance's prefix, titled with itself, with the instance's defaults.
func (b *Bot) newDraft(ctx context.Context, user int64) (code.Code, string) {
	return b.saveNewCode(ctx, user, randomCodeID(), nil)
}

// saveNewCode is newDraft for a caller that already has the files: the code
// and its items are written together.
func (b *Bot) saveNewCode(ctx context.Context, user int64, id code.ID, items []code.Item) (code.Code, string) {
	maker, ok := storeAs[slugMaker](b)
	if !ok {
		return code.Code{}, msgTryLater
	}
	prefix, _ := b.store.Setting(ctx, SettingCodePrefix)
	for try := 0; try < 4; try++ {
		slug, err := maker.NextFreeSlug(ctx, prefix)
		if err != nil {
			b.log.Error("next free slug", "err", err)
			return code.Code{}, msgTryLater
		}
		c, err := code.New(id, slug, string(slug), user, b.now())
		if err != nil {
			return code.Code{}, err.Error()
		}
		c = b.applyNewCodeDefaults(ctx, c)
		for _, it := range items {
			if c, err = c.WithItem(it, b.now()); err != nil {
				return code.Code{}, err.Error()
			}
		}
		err = b.store.SaveCode(ctx, c)
		if err == nil {
			return c, ""
		}
		if !errors.Is(err, store.ErrConflict) {
			b.log.Error("save draft", "slug", slug, "err", err)
			return code.Code{}, msgTryLater
		}
	}
	return code.Code{}, msgTryLater
}

// ── a file arrives ─────────────────────────────────────────────────────────

// itemFor builds the item a message becomes and runs the attach steps on it
// (caption formatting, the storage channel copy).
func (b *Bot) itemFor(ctx context.Context, m *tg.Message, kind string, ref tg.FileRef, caption string) code.Item {
	item := code.Item{
		Kind: code.Kind(kind), FileID: ref.FileID, FileUniqueID: ref.FileUniqueID,
		TokenFingerprint: b.fingerprint, Caption: caption,
	}
	for _, step := range attachSteps {
		if err := step.Run(ctx, b, m, &item); err != nil {
			// A step is an extra (entities, a storage copy); the upload itself
			// still succeeds.
			b.log.Warn("attach step", "step", step.Name, "err", err)
		}
	}
	return item
}

// appendItem stores one more item. total is the code's file count after it;
// gone says the code no longer exists; msg is a reply for any other failure.
func (b *Bot) appendItem(ctx context.Context, c code.Code, item code.Item) (total int, gone bool, msg string) {
	next, err := c.WithItem(item, b.now())
	if err != nil {
		return 0, false, "این نوع فایل پشتیبانی نمی‌شود."
	}
	total = len(next.Items)
	if ed, ok := storeAs[itemEditor](b); ok {
		pos, err := ed.AddItem(ctx, c.ID, item)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return 0, true, ""
			}
			b.log.Error("add item", "slug", c.Slug, "err", err)
			return 0, false, msgTryLater
		}
		return pos + 1, false, ""
	}
	if out := b.save(ctx, next, ""); out != "" {
		return 0, false, out
	}
	return total, false, ""
}

// uploadProgress answers one stored file with the running count (S12). The
// members of one album edit the message; any other file deletes the old one
// and sends a fresh one, so «✅ پایان» stays under the files.
func (b *Bot) uploadProgress(ctx context.Context, chat, user int64, st pendingState, c code.Code, total int, kind code.Kind, m *tg.Message) {
	data := st.Map()
	menu, _ := strconv.ParseInt(data[upMenuKey], 10, 64)
	group := m.MediaGroupID
	gn, _ := strconv.Atoi(data[upCountKey])
	sameAlbum := group != "" && group == data[upGroupKey] && menu != 0
	last := kindName(kind)
	switch {
	case sameAlbum:
		gn++
	case group != "":
		gn = 1
	default:
		gn = 0
	}
	if group != "" {
		last = "آلبوم، " + countFa(gn, "فایل")
	}
	s := uploadingScreen(c, total, last, data[upModeKey] == "new")
	var id int64
	if sameAlbum {
		id = b.Render(ctx, chat, menu, s)
	} else {
		if menu != 0 {
			_ = b.tg.DeleteMessage(ctx, chat, menu)
		}
		id = b.Render(ctx, chat, 0, s)
	}
	st = st.With(upMenuKey, strconv.FormatInt(id, 10)).With(upGroupKey, group).With(upCountKey, strconv.Itoa(gn))
	b.setPending(ctx, user, st)
}

// ── the buttons ────────────────────────────────────────────────────────────

func nCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	parts := strings.Split(c.Arg, ":")
	verb, arg := parts[0], ""
	if len(parts) > 1 {
		arg = parts[1]
	}
	show := func(s ui.Screen) { b.Render(ctx, c.Chat, c.MessageID, s) }
	switch verb {
	case "go":
		b.beginNewUpload(ctx, c.User, c.MessageID)
		show(uploadPromptScreen("آپلود جدید", nil))
	case "no":
		return b.uploadCancel(ctx, c, arg)
	case "noy":
		return b.uploadDiscard(ctx, c, arg)
	case "back":
		st, ok := b.pendingFor(ctx, c.User)
		cd, found := b.loadCodeByID(ctx, arg)
		if !ok || st.kind != pendingAttach || string(st.codeID) != arg || !found {
			show(expiredScreen())
			return CallbackAnswer{}
		}
		st = st.With(upMenuKey, strconv.FormatInt(c.MessageID, 10))
		b.setPending(ctx, c.User, st)
		show(uploadingScreen(cd, len(cd.Items), "", st.Map()[upModeKey] == "new"))
	case "end":
		cd, found := b.loadCodeByID(ctx, arg)
		if !found {
			show(expiredScreen())
			return CallbackAnswer{}
		}
		heading := "کد آماده است"
		if st, ok := b.pendingFor(ctx, c.User); ok && st.kind == pendingAttach && string(st.codeID) == arg {
			if st.Map()[upModeKey] == "new" {
				heading = "کد ساخته شد"
			} else {
				heading = "فایل‌ها ذخیره شد"
			}
			b.clearPending(ctx, c.User)
		}
		show(b.uploadResultScreen(cd, heading))
	case "from", "pick", "pk", "to", "off", "none":
		return b.offerRoute(ctx, c, verb, arg)
	}
	return CallbackAnswer{}
}

// uploadCancel is «↩️ لغو». With no file yet it just stops; with files in a new
// upload it asks first; for an existing code the files already sent stay.
func (b *Bot) uploadCancel(ctx context.Context, c CallbackCtx, id string) CallbackAnswer {
	show := func(s ui.Screen) { b.Render(ctx, c.Chat, c.MessageID, s) }
	st, ok := b.pendingFor(ctx, c.User)
	mine := ok && st.kind == pendingAttach && (id == "" || string(st.codeID) == id)
	if !mine {
		show(cancelledScreen())
		return CallbackAnswer{}
	}
	isNew := st.Map()[upModeKey] == "new"
	if id == "" && st.codeID != "" { // an old prompt's button, after files were sent
		id = string(st.codeID)
	}
	if id == "" || st.codeID == "" {
		b.clearPending(ctx, c.User)
		show(cancelledScreen())
		return CallbackAnswer{}
	}
	cd, found := b.loadCodeByID(ctx, id)
	if !found {
		b.clearPending(ctx, c.User)
		show(codeGone())
		return CallbackAnswer{}
	}
	if isNew && len(cd.Items) > 0 {
		show(ui.ConfirmDanger("↩️", "لغو آپلود",
			countFa(len(cd.Items), "فایل")+" که فرستادید پاک می‌شوند و کدی ساخته نمی‌شود.", "",
			"🗑 بله، پاک شود", ui.D("n", "noy", id), ui.D("n", "back", id)))
		return CallbackAnswer{}
	}
	b.clearPending(ctx, c.User)
	if isNew { // a draft with nothing in it
		_ = b.store.DeleteCode(ctx, cd.ID)
		show(cancelledScreen())
		return CallbackAnswer{}
	}
	if len(cd.Items) == 0 {
		show(b.codePageScreen(ctx, cd, c.Admin))
		return CallbackAnswer{}
	}
	show(b.filesScreen(cd, 0))
	return CallbackAnswer{Text: "فایل‌هایی که فرستادید در کد ماندند."}
}

// uploadDiscard is «🗑 بله، پاک شود»: the draft goes. Only a draft of the
// upload in progress can be deleted this way, never another code.
func (b *Bot) uploadDiscard(ctx context.Context, c CallbackCtx, id string) CallbackAnswer {
	st, ok := b.pendingFor(ctx, c.User)
	if !ok || st.kind != pendingAttach || string(st.codeID) != id || st.Map()[upModeKey] != "new" {
		b.Render(ctx, c.Chat, c.MessageID, expiredScreen())
		return CallbackAnswer{}
	}
	b.clearPending(ctx, c.User)
	if err := b.store.DeleteCode(ctx, code.ID(id)); err != nil && !errors.Is(err, store.ErrNotFound) {
		b.log.Error("delete draft", "err", err)
		b.Render(ctx, c.Chat, c.MessageID, internalErr(ui.D("n", "noy", id)))
		return CallbackAnswer{}
	}
	b.Render(ctx, c.Chat, c.MessageID, cancelledScreen())
	return CallbackAnswer{Text: "🗑 آپلود لغو شد"}
}

// doneShortcut is /done: the same as «✅ پایان».
func (b *Bot) doneShortcut(ctx context.Context, user int64) ui.Screen {
	st, ok := b.pendingFor(ctx, user)
	if !ok || st.kind != pendingAttach {
		return ui.Screen{Text: "کاری برای پایان‌دادن در جریان نیست."}
	}
	data := st.Map()
	if menu, _ := strconv.ParseInt(data[upMenuKey], 10, 64); menu != 0 {
		_ = b.tg.DeleteMessage(ctx, user, menu) // its buttons would be dead
	}
	b.clearPending(ctx, user)
	if st.codeID == "" {
		return ui.Screen{Text: "فایلی نفرستاده بودید؛ کدی ساخته نشد."}
	}
	cd, found := b.loadCodeByID(ctx, string(st.codeID))
	if !found {
		return codeGone()
	}
	heading := "فایل‌ها ذخیره شد"
	if data[upModeKey] == "new" {
		heading = "کد ساخته شد"
	}
	return b.uploadResultScreen(cd, heading)
}

// ── a file from an admin who is not uploading ──────────────────────────────

// pendingOffer holds the files an admin sent out of the blue until they say
// what to do with them. data: msgs (JSON), menu, grp, oid.
var pendingOffer = RegisterPending("n_offer", func(ctx context.Context, b *Bot, m *tg.Message, st pendingState) bool {
	return b.offerMedia(ctx, m, st, true)
})

// offerKind looks the kind up by name: the handler registered with it calls
// offerMedia, so a direct reference to the variable would be an init cycle.
func offerKind() pendingKind { k, _ := pendingKindByName("n_offer"); return k }

func offerHook(ctx context.Context, b *Bot, m *tg.Message) bool {
	if _, has := b.pendingFor(ctx, m.From.ID); has {
		return false // another conversation owns this message
	}
	return b.offerMedia(ctx, m, pendingState{}, false)
}

func (b *Bot) offerMedia(ctx context.Context, m *tg.Message, st pendingState, existing bool) bool {
	if _, _, has := tg.Extract(m); !has {
		return false
	}
	a, err := b.store.Admin(ctx, m.From.ID)
	if err != nil || !a.Can(admin.ManageCodes) {
		return false
	}
	chat, user := m.Chat.ID, m.From.ID
	var (
		msgs []tg.Message
		menu int64
	)
	data := st.Map()
	if existing {
		_ = json.Unmarshal([]byte(data["msgs"]), &msgs)
		menu, _ = strconv.ParseInt(data[upMenuKey], 10, 64)
	}
	if existing && m.MediaGroupID != "" && m.MediaGroupID == data[upGroupKey] && menu != 0 && len(msgs) < 10 {
		msgs = append(msgs, *m)
	} else {
		if menu != 0 {
			_ = b.tg.DeleteMessage(ctx, chat, menu)
		}
		msgs, menu = []tg.Message{*m}, 0
	}
	oid := strconv.FormatInt(msgs[0].MessageID, 10)
	raw, _ := json.Marshal(msgs)
	id := b.Render(ctx, chat, menu, offerScreen(len(msgs), oid))
	next := pendingState{kind: offerKind()}.With("msgs", string(raw)).With(upMenuKey, strconv.FormatInt(id, 10)).
		With(upGroupKey, m.MediaGroupID).With("oid", oid)
	b.setPending(ctx, user, next)
	return true
}

func offerScreen(n int, oid string) ui.Screen {
	what := "با این فایل"
	if n > 1 {
		what = "با این " + ui.Int(int64(n)) + " فایل"
	}
	p := ui.NewPage("➕", "فایل دریافت شد").Blank().Text("می‌خواهید " + what + " چه کنم؟")
	s := p.Screen()
	s.Add(ui.Primary("➕ ساخت کد جدید", ui.D("n", "from", oid)), ui.Cb("📎 افزودن به کد", ui.D("n", "pick", oid)))
	s.Add(ui.Cb("↩️ هیچ‌کدام", "n:none"))
	return s
}

// offerState reads the pending offer and checks the button belongs to it.
func (b *Bot) offerState(ctx context.Context, user int64, oid string) ([]tg.Message, bool) {
	st, ok := b.pendingFor(ctx, user)
	if !ok || st.kind != offerKind() {
		return nil, false
	}
	data := st.Map()
	if oid != "" && data["oid"] != oid {
		return nil, false
	}
	var msgs []tg.Message
	if err := json.Unmarshal([]byte(data["msgs"]), &msgs); err != nil || len(msgs) == 0 {
		return nil, false
	}
	return msgs, true
}

// addMessages stores the offered files in c, one by one.
func (b *Bot) addMessages(ctx context.Context, c code.Code, msgs []tg.Message) (c2 code.Code, added int, msg string) {
	for i := range msgs {
		m := &msgs[i]
		kind, ref, has := tg.Extract(m)
		if !has {
			continue
		}
		item := b.itemFor(ctx, m, kind, ref, m.Caption)
		total, gone, e := b.appendItem(ctx, c, item)
		if gone {
			return c, added, "کد دیگر وجود ندارد."
		}
		if e != "" {
			return c, added, e
		}
		added++
		item.Position = total - 1
		c.Items = append(c.Items, item)
	}
	return c, added, ""
}

func (b *Bot) offerRoute(ctx context.Context, c CallbackCtx, verb, arg string) CallbackAnswer {
	show := func(s ui.Screen) { b.Render(ctx, c.Chat, c.MessageID, s) }
	switch verb {
	case "from":
		msgs, ok := b.offerState(ctx, c.User, arg)
		if !ok {
			show(expiredScreen())
			return CallbackAnswer{}
		}
		draft, e := b.newDraft(ctx, c.User)
		if e != "" {
			show(internalErr(ui.D("n", "from", arg)))
			return CallbackAnswer{}
		}
		draft, added, e := b.addMessages(ctx, draft, msgs)
		b.clearPending(ctx, c.User)
		if e != "" && added == 0 {
			_ = b.store.DeleteCode(ctx, draft.ID)
			show(internalErr(ui.D("n", "from", arg)))
			return CallbackAnswer{}
		}
		show(b.uploadResultScreen(draft, "کد ساخته شد"))
	case "none":
		b.clearPending(ctx, c.User)
		if !b.openRoute(ctx, c.Chat, c.User, c.MessageID, ui.HomeData) {
			show(cancelledScreen())
		}
	case "off": // back from the picker to the question
		msgs, ok := b.offerState(ctx, c.User, "")
		if !ok {
			show(expiredScreen())
			return CallbackAnswer{}
		}
		show(offerScreen(len(msgs), strconv.FormatInt(msgs[0].MessageID, 10)))
	case "pick":
		if _, ok := b.offerState(ctx, c.User, arg); !ok {
			show(expiredScreen())
			return CallbackAnswer{}
		}
		show(b.offerPickScreen(ctx, arg, 0))
	case "pk":
		if _, ok := b.offerState(ctx, c.User, ""); !ok {
			show(expiredScreen())
			return CallbackAnswer{}
		}
		page, _ := strconv.Atoi(arg)
		show(b.offerPickScreen(ctx, "", page))
	case "to":
		msgs, ok := b.offerState(ctx, c.User, "")
		if !ok {
			show(expiredScreen())
			return CallbackAnswer{}
		}
		cd, found := b.loadCodeByID(ctx, arg)
		if !found {
			show(codeGone())
			return CallbackAnswer{}
		}
		cd, added, e := b.addMessages(ctx, cd, msgs)
		b.clearPending(ctx, c.User)
		if added == 0 {
			show(internalErr(ui.D("n", "to", arg)))
			return CallbackAnswer{}
		}
		_ = e
		id := string(cd.ID)
		p := ui.NewPage("✅", "فایل اضافه شد").Blank().Field("کد", ui.Code(string(cd.Slug))).
			Text(countFa(added, "فایل") + " اضافه شد؛ جمعاً " + countFa(len(cd.Items), "فایل") + ".")
		s := p.Screen()
		s.Add(ui.Cb("📎 فایل‌ها", ui.D("c", "f", id, "0")), ui.Cb("⚙️ تنظیمات این کد", ui.D("c", "o", id)))
		s.Add(ui.Cb("➕ آپلود دیگر", "n:go"), ui.Cb(ui.TextHome, ui.HomeData))
		show(s)
	}
	return CallbackAnswer{}
}

// offerPickScreen lists recent codes to put the offered files in.
func (b *Bot) offerPickScreen(ctx context.Context, oid string, page int) ui.Screen {
	lister, ok := storeAs[codeLister](b)
	if !ok {
		return unavailableScreen()
	}
	_, total, err := lister.CodesList(ctx, store.CodeFilter{}, 0, 1)
	if err != nil {
		return internalErr(ui.D("n", "pk", strconv.Itoa(page)))
	}
	pages := ui.Pages(total, listPerPage)
	page = ui.Clamp(page, pages)
	rows, _, err := lister.CodesList(ctx, store.CodeFilter{}, page*listPerPage, listPerPage)
	if err != nil {
		return internalErr(ui.D("n", "pk", strconv.Itoa(page)))
	}
	p := ui.NewPage("📎", "افزودن به کد").Blank()
	if total == 0 {
		p.Text("هنوز کدی ندارید. اول یک کد بسازید.")
	} else {
		p.Text(ui.PageOf(page, pages) + " · " + countFa(total, "کد"))
		p.Blank()
	}
	for i, r := range rows {
		p.Line(strconv.Itoa(i+1) + ". " + ui.Code(string(r.Slug)) + " · " + countFa(r.Items, "فایل"))
	}
	if total > 0 {
		p.Hint("فایل‌ها به کدام کد اضافه شوند؟")
	}
	s := ui.Screen{Text: p.String()}
	s.AddRows(ui.NumberChips(len(rows), func(i int) string { return ui.D("n", "to", string(rows[i].ID)) })...)
	s.Add(ui.Pager(page, pages, "n:pk:")...)
	s.Add(ui.Nav("n:off")...)
	return s
}
