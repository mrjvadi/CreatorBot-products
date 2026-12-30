package bot

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/gate"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/texts"
	"github.com/mrjvadi/products/uploader/internal/upload"
)

// Lane H: user uploads with an admin approval queue (docs/lane-h.md). The bot
// side is a message hook for non-admins and one callback route for the admins'
// buttons; the decisions are upload.Service's, shared with the panel.
//
// Off by default. While it is off the hook does nothing at all, so a user's
// media behaves exactly as before. An admin's media never reaches it: that goes
// through /attach.

// uploadStore is the lane's side of the store. *store.Store implements it; a
// fake store without it simply has no uploads (the hook does nothing).
type uploadStore interface {
	upload.Store
	UploadSettings(ctx context.Context) (upload.Settings, error)
	SubmitUpload(ctx context.Context, in store.UploadSubmit) (store.UploadSubmitted, error)
	UploaderBanned(ctx context.Context, telegramID int64) (bool, error)
	UploadRequests(ctx context.Context, status upload.Status, before int64, limit int) ([]upload.Request, int64, error)
}

var _ uploadStore = (*store.Store)(nil)

func init() {
	// Order 60: after the user menu (50), whose text buttons are never media.
	RegisterMessageHook(MessageHook{Name: "uploads", Order: 60, Run: uploadHook})
	RegisterCallback("uq:", Callback{Perm: admin.ManageCodes, Run: uploadCallback})
}

// uploadService builds the shared decision service over this bot's Telegram.
func (b *Bot) uploadService() (*upload.Service, bool) {
	st, ok := storeAs[upload.Store](b)
	if !ok {
		return nil, false
	}
	return upload.New(upload.Config{
		Store: st, Messenger: b.tg, Texts: b.words, Fingerprint: b.fingerprint, Link: b.deepLink, Now: b.now, Log: b.log,
		Prefix: func(ctx context.Context) string { p, _ := b.store.Setting(ctx, SettingCodePrefix); return p },
	}), true
}

// uploadsOn is whether the lane is switched on. A store that cannot say counts
// as off.
func (b *Bot) uploadsOn(ctx context.Context) bool {
	us, ok := storeAs[uploadStore](b)
	if !ok {
		return false
	}
	s, err := us.UploadSettings(ctx)
	return err == nil && s.On
}

// sayUploadPrompt is what the menu's upload button answers with.
func (b *Bot) sayUploadPrompt(ctx context.Context, chat int64) {
	us, ok := storeAs[uploadStore](b)
	if !ok {
		b.sayKey(ctx, chat, 0, texts.KeyTryLater, nil)
		return
	}
	set, err := us.UploadSettings(ctx)
	if err != nil || !set.On {
		b.sayKey(ctx, chat, 0, texts.KeyTryLater, nil)
		return
	}
	b.say(ctx, chat, 0, texts.KeyUploadPrompt, bottext.Values{"cap": strconv.Itoa(set.DailyCap), "mb": strconv.Itoa(set.MaxMB)}, nil, "")
}

// ── the hook ───────────────────────────────────────────────────────────────

// uploadHook takes a user's media. The order of refusals is part of the
// contract: off (silent), banned from the bot, barred from uploading, a kind we
// do not take, a size over the cap or unknown, the instance's locks, and only
// then the queue and the daily limit.
func uploadHook(ctx context.Context, b *Bot, m *tg.Message) bool {
	kind, ref, has := tg.Extract(m)
	if !has {
		return false
	}
	us, ok := storeAs[uploadStore](b)
	if !ok {
		return false
	}
	set, err := us.UploadSettings(ctx)
	if err != nil {
		b.log.Warn("upload settings", "err", err)
		return false
	}
	if !set.On {
		return false // off: the message goes on exactly as it did before this lane
	}
	chat, user := m.Chat.ID, m.From.ID
	if _, err := b.store.Admin(ctx, user); err == nil {
		return false // an admin's media is for /attach
	}
	say := func(key string, vals bottext.Values) { b.uploadSay(ctx, m, key, vals) }

	if u, err := b.store.User(ctx, user); err == nil && u.Banned() {
		b.sayKey(ctx, chat, 0, "text.banned", nil)
		return true
	}
	barred, err := us.UploaderBanned(ctx, user)
	if err != nil {
		b.log.Error("upload ban check", "err", err)
		b.sayKey(ctx, chat, 0, texts.KeyTryLater, nil)
		return true
	}
	if barred {
		say(texts.KeyUploadBanned, nil)
		return true
	}
	if !upload.SupportedKind(code.Kind(kind)) {
		say(texts.KeyUploadKind, nil)
		return true
	}
	// Telegram's file_size is optional on every kind, so an absent one is not
	// "small": it is refused, like a size over the cap.
	switch {
	case ref.FileSize <= 0:
		say(texts.KeyUploadNoSize, nil)
		return true
	case ref.FileSize > set.MaxBytes():
		say(texts.KeyUploadTooBig, bottext.Values{"mb": strconv.Itoa(set.MaxMB)})
		return true
	}
	if !b.uploadLocksPassed(ctx, chat, user) {
		return true
	}

	name := strings.TrimSpace(m.From.FirstName)
	res, err := us.SubmitUpload(ctx, store.UploadSubmit{
		TelegramID: user, Name: name, Username: m.From.Username,
		Kind: code.Kind(kind), FileID: ref.FileID, FileUniqueID: ref.FileUniqueID, Fingerprint: b.fingerprint,
		Size: ref.FileSize, Caption: m.Caption, Entities: captionEntities(m),
		DailyCap: set.DailyCap, Now: b.now(),
	})
	switch {
	case errors.Is(err, upload.ErrQueueFull):
		say(texts.KeyUploadFull, nil)
		return true
	case errors.Is(err, upload.ErrQuota):
		say(texts.KeyUploadQuota, bottext.Values{"cap": strconv.Itoa(set.DailyCap)})
		return true
	case err != nil:
		b.log.Error("submit upload", "user", user, "err", err)
		b.noteError(err)
		b.sayKey(ctx, chat, 0, texts.KeyTryLater, nil)
		return true
	case res.Duplicate:
		say(texts.KeyUploadDuplicate, nil)
		return true
	}
	say(texts.KeyUploadReceived, nil)
	b.notifyUploadAdmins(ctx, res.Request, res.Pending)
	return true
}

// captionEntities is the caption's formatting, kept as an admin's attach keeps
// it so an approved upload is delivered with the words the user wrote.
func captionEntities(m *tg.Message) []code.Entity {
	var out []code.Entity
	for _, e := range m.CaptionEntities {
		if e.Type == "" || e.Offset < 0 || e.Length <= 0 || len(out) == 100 {
			continue
		}
		out = append(out, code.Entity{Type: e.Type, Offset: e.Offset, Length: e.Length, URL: e.URL, Language: e.Language, CustomEmojiID: e.CustomEmojiID})
	}
	return out
}

// uploadLocksPassed applies the instance-wide locks (the library's mandatory
// chats and the platform's sponsored ones) to a person about to upload, with
// the same evidence and the same gate as redeeming a code: a stand-in code with
// one file and no gates of its own is put through collect and gate.Decide. It
// answers the person itself when they must still join something.
func (b *Bot) uploadLocksPassed(ctx context.Context, chat, user int64) bool {
	probe := code.Code{
		ID: "upload", Slug: "upload", Title: "upload", Enabled: true,
		Items: []code.Item{{Kind: code.KindDocument, FileID: "upload", FileUniqueID: "upload", TokenFingerprint: b.fingerprint}},
	}
	ev, unverifiable := b.collect(ctx, probe, user)
	v := gate.Decide(probe, ev)
	switch v.Reason {
	case gate.ReasonOK:
		return true
	case gate.ReasonJoinRequired:
		if unverifiable && len(v.JoinChats) == len(unverifiableChats(v.JoinChats, ev)) {
			b.sayKey(ctx, chat, 0, texts.KeyCannotVerify, nil)
			return false
		}
		// The join buttons, without the "I joined" row: that one redeems a
		// code, and there is none. They send the file again instead.
		kb := b.joinKeyboard(ctx, v.JoinChats, "upload")
		kb.InlineKeyboard = kb.InlineKeyboard[:len(kb.InlineKeyboard)-1]
		if len(kb.InlineKeyboard) == 0 {
			kb = nil
		}
		b.sayKey(ctx, chat, 0, texts.KeyUploadJoin, kb)
	default:
		b.sayKey(ctx, chat, 0, texts.KeyTryLater, nil)
	}
	return false
}

// ── replies, one per album ─────────────────────────────────────────────────

// An album arrives as one message per file (each is its own request, which the
// docs state). Answering each would send a user ten identical lines, so a reply
// is skipped when the same album already got the same answer a moment ago.
var uploadReplies = struct {
	sync.Mutex
	m map[int64]uploadReply
}{m: map[int64]uploadReply{}}

type uploadReply struct {
	group, key string
	at         time.Time
}

const uploadReplyWindow = time.Minute

func (b *Bot) uploadSay(ctx context.Context, m *tg.Message, key string, vals bottext.Values) {
	if g := m.MediaGroupID; g != "" {
		now := b.now()
		uploadReplies.Lock()
		last, seen := uploadReplies.m[m.From.ID]
		repeat := seen && last.group == g && last.key == key && now.Sub(last.at) < uploadReplyWindow
		if !repeat {
			uploadReplies.m[m.From.ID] = uploadReply{group: g, key: key, at: now}
			if len(uploadReplies.m) > 1000 {
				for u, r := range uploadReplies.m {
					if now.Sub(r.at) > uploadReplyWindow {
						delete(uploadReplies.m, u)
					}
				}
			}
		}
		uploadReplies.Unlock()
		if repeat {
			return
		}
	}
	b.say(ctx, m.Chat.ID, 0, key, vals, nil, "")
}

// ── telling the admins ─────────────────────────────────────────────────────

const (
	msgUploadWasDecided  = "قبلاً تصمیم‌گیری شده: %s، توسط %s"
	msgUploadWrongToken  = "این فایل با توکن دیگری دریافت شده و قابل ارسال نیست؛ تأییدش کد بی‌فایدی می‌سازد."
	msgUploadGone        = "این فایل دیگر وجود ندارد."
	msgUploadNoSuchReq   = "این درخواست پیدا نشد."
	msgUploadStatusOK    = "تأیید شد"
	msgUploadStatusRej   = "رد شد"
	msgUploadSentPreview = "پیش‌نمایش فرستاده شد."
	msgUploadNoReason    = "بدون دلیل"
)

var uploadReasonLabels = map[string]string{
	upload.ReasonSpam: "هرزنامه", upload.ReasonInappropriate: "نامناسب", upload.ReasonDuplicate: "تکراری", upload.ReasonOther: "سایر",
}

// uploadReasonCodes keep the callback data short (64 bytes) and fixed.
var uploadReasonCodes = map[string]string{
	"s": upload.ReasonSpam, "i": upload.ReasonInappropriate, "d": upload.ReasonDuplicate, "o": upload.ReasonOther, "n": "",
}

// sizeFa is a file size in Persian words: «3.5 مگابایت».
func sizeFa(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f", float64(n)/(1<<20)) + " مگابایت"
	case n >= 1<<10:
		return fmt.Sprintf("%.0f", float64(n)/(1<<10)) + " کیلوبایت"
	}
	return ui.Int(n) + " بایت"
}

// uploadWho names the sender: their name, @username, and the numeric id in a
// code span (copyable).
func uploadWho(r upload.Request) string {
	who := html.EscapeString(strings.TrimSpace(r.Name))
	if r.Username != "" {
		who += " @" + html.EscapeString(r.Username)
	}
	return strings.TrimSpace(who + " " + ui.Code(strconv.FormatInt(r.TelegramID, 10)))
}

// uploadRequestScreen is what an admin sees for one request. decided, when
// set, is the closing line and the decision buttons are gone.
func uploadRequestScreen(r upload.Request, now time.Time, decided string) ui.Screen {
	p := ui.NewPage("📥", "فایل در انتظار تأیید").Blank()
	p.Line("فرستنده: " + uploadWho(r))
	p.Text("نوع: " + kindName(r.Kind) + " · " + sizeFa(r.FileSize))
	if t := strings.TrimSpace(r.Caption); t != "" {
		p.Line("کپشن: «" + html.EscapeString(shorten(t, 200)) + "»")
	}
	p.Text("شمارهٔ درخواست: " + ui.Int(r.ID) + " · " + ui.Relative(r.CreatedAt, now))
	n := strconv.FormatInt(r.ID, 10)
	if decided != "" {
		p.Blank().Line(decided)
		s := p.Screen()
		if r.Status == upload.Approved && r.CodeID != "" {
			s.Add(ui.Cb("🗂 صفحهٔ کد", ui.D("c", "o", string(r.CodeID))))
		}
		s.Add(ui.Cb("📥 درخواست‌های آپلود", "uq:l"))
		return s
	}
	s := p.Screen()
	s.Add(ui.Success("✅ تأیید", "uq:a:"+n), ui.Cb("🗑 رد", "uq:r:"+n))
	s.Add(ui.Cb("👁 پیش‌نمایش", "uq:p:"+n), ui.Cb("📥 درخواست‌های آپلود", "uq:l"))
	return s
}

// notifyUploadAdmins pings the owner and every admin who may manage codes about
// a new request. With more than upload.PingBelow requests waiting it sends
// nothing: the panel holds the queue, and a flood of pings would also run into
// Telegram's roughly 30 messages a second. One failed send does not stop the
// others, a 429 stops the round, and no more than upload.PingMax are told.
func (b *Bot) notifyUploadAdmins(ctx context.Context, r upload.Request, pending int) {
	if pending > upload.PingBelow {
		return
	}
	admins, err := b.store.Admins(ctx)
	if err != nil {
		b.log.Warn("upload ping: list admins", "err", err)
		return
	}
	scr := uploadRequestScreen(r, b.now(), "")
	text, kb := scr.Text, scr.Markup()
	sent := 0
	for _, a := range admins {
		if !a.Can(admin.ManageCodes) {
			continue
		}
		if sent == upload.PingMax {
			break
		}
		sent++
		if _, err := b.tg.SendMessage(ctx, a.TelegramID, text, kb); err != nil {
			var apiErr *tg.APIError
			if errors.As(err, &apiErr) && apiErr.IsTooManyRequests() {
				b.limited(ctx, apiErr.RetryAfter)
				return
			}
			b.log.Info("upload ping", "admin", a.TelegramID, "err", err)
		}
	}
}

// ── the admins' buttons ────────────────────────────────────────────────────

// uploadCallback handles uq:a:<id> (approve), uq:r:<id> (choose a reason),
// uq:x:<code>:<id> (reject with it), uq:p:<id> (preview) and uq:b:<id> (back).
// The route is registered with Perm manage_codes, which the dispatcher checks
// before this runs; anyone else gets a silent acknowledgement.
func uploadCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	svc, ok := b.uploadService()
	if !ok {
		return CallbackAnswer{Text: msgAuthoringUnavailable, Alert: true}
	}
	parts := strings.Split(c.Arg, ":")
	if parts[0] == "l" { // the queue (S?, from the admin home)
		page := 0
		if len(parts) > 1 {
			page, _ = strconv.Atoi(parts[1])
		}
		b.Render(ctx, c.Chat, c.MessageID, b.uploadQueueScreen(ctx, page))
		return CallbackAnswer{}
	}
	last := parts[len(parts)-1]
	id, err := strconv.ParseInt(last, 10, 64)
	if err != nil || id <= 0 {
		return CallbackAnswer{}
	}
	switch parts[0] {
	case "o":
		r, err := svc.Request(ctx, id)
		if err != nil {
			b.Render(ctx, c.Chat, c.MessageID, noteScreen("⚠️", "درخواست پیدا نشد", msgUploadNoSuchReq, []ui.Btn{ui.Cb("📥 درخواست‌های آپلود", "uq:l")}))
			return CallbackAnswer{}
		}
		b.Render(ctx, c.Chat, c.MessageID, b.uploadDecidedOrOpen(r))
		return CallbackAnswer{}
	case "a":
		out, err := svc.Approve(ctx, id, c.User)
		if err != nil {
			return b.uploadDecisionError(ctx, c, out, err)
		}
		line := ui.Status(ui.DotActive, "تأیید شد") + ". کد: " + ui.Code(string(out.Code.Slug)) + " · توسط " + ui.Code(strconv.FormatInt(c.User, 10))
		b.Render(ctx, c.Chat, c.MessageID, uploadRequestScreen(out.Request, b.now(), line))
		return CallbackAnswer{Text: "✅"}
	case "r":
		b.uploadReasonPicker(ctx, c, id)
		return CallbackAnswer{}
	case "b":
		if r, err := svc.Request(ctx, id); err == nil && r.Status == upload.Pending {
			b.Render(ctx, c.Chat, c.MessageID, uploadRequestScreen(r, b.now(), ""))
			return CallbackAnswer{}
		}
		return CallbackAnswer{Text: "این درخواست دیگر در انتظار نیست."}
	case "x":
		if len(parts) != 3 {
			return CallbackAnswer{}
		}
		reason, known := uploadReasonCodes[parts[1]]
		if !known {
			return CallbackAnswer{}
		}
		out, err := svc.Reject(ctx, id, c.User, reason)
		if err != nil {
			return b.uploadDecisionError(ctx, c, out, err)
		}
		line := ui.Status(ui.DotStopped, "رد شد")
		if l := uploadReasonLabels[reason]; l != "" {
			line += " (" + l + ")"
		}
		line += " · توسط " + ui.Code(strconv.FormatInt(c.User, 10))
		b.Render(ctx, c.Chat, c.MessageID, uploadRequestScreen(out.Request, b.now(), line))
		return CallbackAnswer{Text: "🗑"}
	case "p":
		switch err := svc.Preview(ctx, id, c.Chat); {
		case err == nil:
			return CallbackAnswer{Text: msgUploadSentPreview}
		case errors.Is(err, upload.ErrGone):
			return CallbackAnswer{Text: msgUploadGone, Alert: true}
		case errors.Is(err, upload.ErrWrongToken):
			return CallbackAnswer{Text: msgUploadWrongToken, Alert: true}
		case errors.Is(err, store.ErrNotFound):
			return CallbackAnswer{Text: msgUploadNoSuchReq, Alert: true}
		case errors.Is(err, upload.ErrUnavailable):
			return CallbackAnswer{Text: msgAuthoringUnavailable, Alert: true}
		default:
			b.log.Warn("upload preview", "request", id, "err", err)
			return CallbackAnswer{Text: msgTryLater, Alert: true}
		}
	}
	return CallbackAnswer{}
}

// uploadDecisionError turns a failed decision into the toast and, when somebody
// else decided first, into the message that says who.
func (b *Bot) uploadDecisionError(ctx context.Context, c CallbackCtx, out upload.Outcome, err error) CallbackAnswer {
	switch {
	case errors.Is(err, upload.ErrAlreadyDecided):
		status := msgUploadStatusOK
		if out.Request.Status == upload.Rejected {
			status = msgUploadStatusRej
		}
		line := fmt.Sprintf(msgUploadWasDecided, status, ui.Code(strconv.FormatInt(out.Request.DecidedBy, 10)))
		b.Render(ctx, c.Chat, c.MessageID, uploadRequestScreen(out.Request, b.now(), line))
		return CallbackAnswer{Text: plainText(line), Alert: true}
	case errors.Is(err, upload.ErrWrongToken):
		return CallbackAnswer{Text: msgUploadWrongToken, Alert: true}
	case errors.Is(err, store.ErrNotFound):
		return CallbackAnswer{Text: msgUploadNoSuchReq, Alert: true}
	}
	b.log.Error("upload decision", "err", err)
	b.noteError(err)
	return CallbackAnswer{Text: msgTryLater, Alert: true}
}

// uploadReasonPicker swaps a request's buttons for the fixed reasons.
func (b *Bot) uploadReasonPicker(ctx context.Context, c CallbackCtx, id int64) {
	n := strconv.FormatInt(id, 10)
	p := ui.NewPage("🗑", "رد درخواست").Blank().Text("دلیل رد را انتخاب کنید.")
	s := p.Screen()
	var chips []ui.Btn
	for _, cd := range []string{"s", "i", "d", "o"} {
		chips = append(chips, ui.Cb(uploadReasonLabels[uploadReasonCodes[cd]], "uq:x:"+cd+":"+n))
	}
	s.AddRows(ui.ChipRows(2, chips...)...)
	s.Add(ui.Cb(msgUploadNoReason, "uq:x:n:"+n))
	s.Add(ui.Nav("uq:b:" + n)...)
	b.Render(ctx, c.Chat, c.MessageID, s)
}

// uploadDecidedOrOpen shows a request: with its buttons while it waits, with
// who decided and how once it is decided.
func (b *Bot) uploadDecidedOrOpen(r upload.Request) ui.Screen {
	if r.Status == upload.Pending {
		return uploadRequestScreen(r, b.now(), "")
	}
	status, dot := msgUploadStatusOK, ui.DotActive
	if r.Status == upload.Rejected {
		status, dot = msgUploadStatusRej, ui.DotStopped
	}
	return uploadRequestScreen(r, b.now(), ui.Status(dot, status)+" · توسط "+ui.Code(strconv.FormatInt(r.DecidedBy, 10)))
}

const uploadQueuePerPage = 5

// uploadQueueScreen is the list of requests waiting for a decision, five to a
// page; a number opens the request with its buttons.
func (b *Bot) uploadQueueScreen(ctx context.Context, page int) ui.Screen {
	us, ok := storeAs[uploadStore](b)
	if !ok {
		return unavailableScreen()
	}
	reqs, more, err := us.UploadRequests(ctx, upload.Pending, 0, 100)
	if err != nil {
		b.log.Error("list uploads", "err", err)
		return internalErr("uq:l")
	}
	if len(reqs) == 0 {
		return noteScreen("📥", "درخواست‌های آپلود", "درخواستی در انتظار نیست.")
	}
	pages := ui.Pages(len(reqs), uploadQueuePerPage)
	page = ui.Clamp(page, pages)
	from := page * uploadQueuePerPage
	to := min(from+uploadQueuePerPage, len(reqs))
	count := ui.Int(int64(len(reqs)))
	if more != 0 {
		count += " یا بیشتر"
	}
	p := ui.NewPage("📥", "درخواست‌های آپلود").Blank().Text(count + " فایل در انتظار تأیید · " + ui.PageOf(page, pages))
	p.Blank()
	for i := from; i < to; i++ {
		r := reqs[i]
		who := html.EscapeString(shorten(strings.TrimSpace(r.Name), 16))
		if who == "" {
			who = ui.Code(strconv.FormatInt(r.TelegramID, 10))
		}
		p.Line(strconv.Itoa(i-from+1) + ". " + who + " · " + kindName(r.Kind) + " · " + sizeFa(r.FileSize) + " · " + ui.Relative(r.CreatedAt, b.now()))
	}
	p.Hint("شمارهٔ درخواست را بزنید.")
	s := ui.Screen{Text: p.String()}
	s.AddRows(ui.NumberChips(to-from, func(i int) string { return "uq:o:" + strconv.FormatInt(reqs[from+i].ID, 10) })...)
	s.Add(ui.Pager(page, pages, "uq:l:")...)
	s.Add(ui.Nav("a:h")...)
	return s
}
