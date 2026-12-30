package bot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/backup"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/storagesync"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/tgfiles"
)

// Lane G's admin commands. The panel's Backup page does the same through the
// same store methods.
//
//	/storage                 the storage channel and how many files it holds
//	/storage <chat>          use that channel (the bot must be an admin who can post)
//	/storage sync            copy files uploaded before it was on
//	/storage off             stop using it
//	/backup                  the backup file, as a document
//	/restore [admins]        send a backup file to restore it (preview first)

// DocIO sends and receives documents. The host's Telegram value implements it
// (tgfiles.Client); a bot without it answers "unavailable".
type DocIO interface {
	SendDocument(ctx context.Context, chat int64, name string, data []byte, caption string) (tg.Message, error)
	Download(ctx context.Context, fileID string, max int64) ([]byte, error)
}

// RightsChecker asks whether the bot is an admin that can post in a chat.
type RightsChecker interface {
	BotRights(ctx context.Context, chat int64) (tgfiles.Rights, error)
}

// backupStore is what backup and restore need of the store.
//
// The writer is io.Writer, the named type the store actually declares. An
// inline `interface{ Write([]byte) (int, error) }` with the same method set
// is NOT the same type to Go, so *store.Store silently failed to satisfy this
// interface and storeAs returned false for every real bot: /backup and
// /restore answered "unavailable" always. Nothing could notice at build time,
// which is what the assertion below is for.
type backupStore interface {
	WriteBackup(ctx context.Context, w io.Writer, m store.BackupMeta) (store.BackupStats, error)
	Restore(ctx context.Context, d *backup.Doc, o store.RestoreOptions) (store.RestoreResult, error)
}

// The real store must satisfy the lane's interface, or the commands vanish at
// run time with no error anywhere. Checked at build time, not in a test.
var _ backupStore = (*store.Store)(nil)

const (
	msgStorageUsage = "<b>کانال ذخیره</b>\n/storage — وضعیت\n/storage &lt;شناسه کانال&gt; — فعال‌سازی\n/storage sync — کپی فایل‌های قبلی\n/storage off — خاموش\n/storage forget — فراموش‌کردن نسخه‌هایی که ربات نتوانست بخواند"
	msgNoFiles      = "ارسال و دریافت فایل در این ربات فعال نیست."
	maxRestoreBytes = 20 << 20 // the most a bot may download from Telegram
)

var (
	pendingRestoreWait    = RegisterPending("restore_wait", restoreWaitHandler)
	pendingRestoreConfirm = RegisterPending("restore_confirm", func(ctx context.Context, b *Bot, m *tg.Message, st pendingState) bool {
		b.reply(ctx, m.Chat.ID, 0, "با دکمه‌های پیام پیش‌نمایش تأیید یا لغو کنید (یا /cancel).", nil)
		return true
	})
)

func init() {
	RegisterCommand("storage", Command{Perm: admin.ManageSettings, Run: cmdStorage})
	RegisterCommand("backup", Command{Perm: admin.ManageSettings, Run: cmdBackup})
	RegisterCommand("restore", Command{Perm: admin.ManageSettings, Run: cmdRestore})
	RegisterCallback("rst:", Callback{Perm: admin.ManageSettings, Run: restoreCallback})
}

func (b *Bot) docIO() (DocIO, bool)                 { c, ok := b.tg.(DocIO); return c, ok }
func (b *Bot) rightsChecker() (RightsChecker, bool) { c, ok := b.tg.(RightsChecker); return c, ok }

// ── /storage ───────────────────────────────────────────────────────────────

func cmdStorage(ctx context.Context, b *Bot, c CmdContext) string {
	ss, ok := storeAs[storageStore](b)
	if !ok {
		return msgTryLater
	}
	if len(c.Args) == 0 {
		return b.storageStatus(ctx, ss)
	}
	switch strings.ToLower(c.Args[0]) {
	case "forget":
		n, err := ss.ForgetMissingCopies(ctx)
		if err != nil {
			b.log.Error("storage forget", "err", err)
			return msgTryLater
		}
		return fmt.Sprintf("%d ارجاعِ نسخهٔ ذخیرهٔ ناخوانا فراموش شد.", n)
	case "off":
		if err := ss.SetStorageChat(ctx, 0); err != nil {
			b.log.Error("storage off", "err", err)
			return msgTryLater
		}
		return "کانال ذخیره خاموش شد. فایل‌های جدید دیگر کپی نمی‌شوند؛ ارجاع‌های قبلی حذف نمی‌شوند اما تا فعال‌سازی دوباره استفاده نمی‌شوند." + b.copiesNote(ctx, ss, 0)
	case "sync":
		return b.storageSync(ctx, ss)
	}
	chat, err := strconv.ParseInt(c.Args[0], 10, 64)
	if err != nil || chat == 0 {
		if lk, can := b.chatLooker(); can && strings.HasPrefix(c.Args[0], "@") {
			ch, lerr := lk.GetChat(ctx, c.Args[0])
			if lerr != nil {
				return "این کانال را پیدا نکردم. ربات باید در آن ادمین باشد."
			}
			chat = ch.ID
		} else {
			return msgStorageUsage
		}
	}
	title, refusal := b.enableStorage(ctx, ss, chat)
	if refusal != "" {
		return refusal
	}
	return fmt.Sprintf("کانال ذخیره فعال شد: <b>%s</b>\nفایل‌هایی که از حالا آپلود می‌کنید در آن کپی می‌شوند. برای فایل‌های قبلی: /storage sync", html.EscapeString(title)) + b.copiesNote(ctx, ss, chat)
}

// enableStorage checks that the bot is an admin that can post in chat and then
// switches the storage channel on. It returns the channel's title, or the
// refusal to show (HTML) when it could not. Shared by /storage and the
// settings screen, so the two can never disagree about the check.
func (b *Bot) enableStorage(ctx context.Context, ss storageStore, chat int64) (title, refusal string) {
	rc, can := b.rightsChecker()
	if !can {
		return "", msgNoFiles // fail closed: never switch it on without checking
	}
	r, err := rc.BotRights(ctx, chat)
	if err != nil {
		b.log.Warn("storage rights", "err", err)
		return "", msgTryLater
	}
	if !r.OK() {
		return "", storageRefusal(r.Reason)
	}
	if err := ss.SetStorageChat(ctx, chat); err != nil {
		b.log.Error("storage set", "err", err)
		return "", msgTryLater
	}
	return r.Title, ""
}

func storageRefusal(reason string) string {
	switch reason {
	case tgfiles.ReasonNotFound:
		return "ربات این چت را نمی‌بیند. ربات را به کانال اضافه و ادمین کنید و دوباره امتحان کنید."
	case tgfiles.ReasonPrivate:
		return "کانال ذخیره باید یک کانال یا گروه باشد، نه چت خصوصی."
	case tgfiles.ReasonCannotPost:
		return "ربات ادمین است اما اجازهٔ ارسال پیام ندارد. در تنظیمات ادمین‌های کانال «ارسال پیام» را برایش روشن کنید."
	}
	return "ربات در این چت ادمین نیست. آن را ادمین کنید (با اجازهٔ ارسال پیام) و دوباره امتحان کنید."
}

func (b *Bot) storageStatus(ctx context.Context, ss storageStore) string {
	chat, err := ss.StorageChat(ctx)
	if err != nil {
		return msgTryLater
	}
	if chat == 0 {
		return "کانال ذخیره خاموش است.\nبا آن، هر فایل در یک کانال خصوصی شما هم کپی می‌شود و حتی با عوض‌شدن توکن ربات یا بازیابی پشتیبان روی ربات دیگر، قابل ارسال می‌ماند.\n\n" + msgStorageUsage
	}
	st, err := ss.StorageStats(ctx, b.fingerprint, chat)
	if err != nil {
		return msgTryLater
	}
	out := fmt.Sprintf("کانال ذخیره: <code>%d</code>\nفایل‌ها: %d\nدارای نسخهٔ ذخیره: %d\nبدون نسخهٔ ذخیره: %d", chat, st.Items, st.WithCopy, st.WithoutCopy)
	if st.ForeignWithoutCopy > 0 {
		out += fmt.Sprintf("\n\n⚠️ %d فایل از توکن دیگری هستند و نسخهٔ ذخیره ندارند؛ قابل ارسال نیستند و باید دوباره آپلود شوند.", st.ForeignWithoutCopy)
	}
	if st.OtherChat > 0 {
		out += fmt.Sprintf("\n⚠️ %d فایل نسخه‌شان در کانال دیگری است و از آن ارسال نمی‌شود.", st.OtherChat)
	}
	if st.MissingCopy > 0 {
		out += fmt.Sprintf("\n⚠️ برای %d فایل، ربات نسخهٔ ذخیره را نتوانست بخواند (مثلاً هنوز ادمین کانال نیست). ارجاع‌ها حذف نشده‌اند؛ با /storage forget می‌توانید فراموششان کنید.", st.MissingCopy)
	}
	return out
}

// copiesNote says what a change of the storage channel did to the copies that
// already exist: none is deleted, but those in another chat are not used.
func (b *Bot) copiesNote(ctx context.Context, ss storageStore, chat int64) string {
	st, err := ss.StorageStats(ctx, b.fingerprint, chat)
	if err != nil || st.OtherChat == 0 {
		return ""
	}
	return fmt.Sprintf("\n\nℹ️ %d فایل نسخهٔ ذخیره‌شان در کانال دیگری است. حذف نشده‌اند، اما تا زمانی که کانال ذخیره دوباره همان کانال شود از آن‌ها استفاده نمی‌شود.", st.OtherChat)
}

func (b *Bot) storageSync(ctx context.Context, ss storageStore) string {
	chat, err := ss.StorageChat(ctx)
	if err != nil || chat == 0 {
		return "اول کانال ذخیره را فعال کنید: /storage &lt;شناسه کانال&gt;"
	}
	snd, ok := b.optSender()
	if !ok {
		return msgNoFiles
	}
	res, err := storagesync.Run(ctx, ss, snd, chat, b.fingerprint, 50*time.Millisecond)
	if err != nil {
		b.log.Warn("storage sync", "err", err)
		return msgTryLater
	}
	out := fmt.Sprintf("کپی شد: %d", res.Copied)
	if res.Failed > 0 {
		out += fmt.Sprintf("\nناموفق: %d", res.Failed)
	}
	if res.RetryAt > 0 {
		out += fmt.Sprintf("\nتلگرام درخواست‌ها را محدود کرد؛ %d ثانیهٔ دیگر دوباره بزنید.", int(res.RetryAt.Seconds()))
	} else if res.Remaining {
		out += "\nفایل‌های بیشتری مانده؛ دوباره /storage sync بزنید."
	} else if res.Copied == 0 && res.Failed == 0 {
		out = "همهٔ فایل‌ها نسخهٔ ذخیره دارند."
	}
	return out
}

// ── /backup ────────────────────────────────────────────────────────────────

func cmdBackup(ctx context.Context, b *Bot, c CmdContext) string {
	return b.sendBackup(ctx, c.Chat, c.User)
}

// sendBackup builds the backup and sends it as a document to chat. It returns
// the text to show when it could not, "" when the document went out.
func (b *Bot) sendBackup(ctx context.Context, chat, user int64) string {
	bs, ok := storeAs[backupStore](b)
	io, can := b.docIO()
	if !ok || !can {
		return msgNoFiles
	}
	var buf bytes.Buffer
	st, err := bs.WriteBackup(ctx, &buf, store.BackupMeta{Instance: b.inst, Fingerprint: b.fingerprint, Now: b.now(), By: user, Source: "bot"})
	if err != nil {
		b.log.Error("backup", "err", err)
		return "ساخت پشتیبان ناموفق بود."
	}
	if buf.Len() > maxRestoreBytes {
		return fmt.Sprintf("پشتیبان %d مگابایت شد و بیشتر از سقف ارسال تلگرام است؛ آن را از پنل وب بگیرید.", buf.Len()>>20)
	}
	name := "uploader-" + b.now().UTC().Format("20060102-1504") + ".json"
	caption := fmt.Sprintf("پشتیبان: %d کد، %d فایل. بدون کلید و رمزِ درگاه.", st.Codes, st.Items)
	if _, err := io.SendDocument(ctx, chat, name, buf.Bytes(), caption); err != nil {
		b.log.Error("send backup", "err", err)
		return "ارسال فایل پشتیبان ناموفق بود."
	}
	return ""
}

// ── /restore ───────────────────────────────────────────────────────────────

func cmdRestore(ctx context.Context, b *Bot, c CmdContext) string {
	admins := len(c.Args) > 0 && strings.EqualFold(c.Args[0], "admins")
	if admins && !c.Admin.Can(admin.ManageAdmins) {
		return msgUnknownCommand
	}
	s, ok := b.startRestore(ctx, c.User, admins, "")
	if !ok {
		return msgNoFiles
	}
	b.Render(ctx, c.Chat, 0, s)
	return ""
}

// restorePrompt is T14: ask for the backup file.
func restorePrompt() ui.Screen {
	return ui.PromptIcon("📥", "بازیابی از فایل",
		"فایل json پشتیبان را بفرستید؛ همان فایلی که از «💾 گرفتن پشتیبان» گرفتید. تا تأیید شما چیزی تغییر نمی‌کند.", "", ui.InputCancel)
}

// startRestore puts the admin into "waiting for the backup file" and returns
// the prompt. back is the callback data «↩️ لغو» returns to ("" = a note).
// ok is false when this bot cannot restore at all.
func (b *Bot) startRestore(ctx context.Context, user int64, admins bool, back string) (ui.Screen, bool) {
	if _, ok := storeAs[backupStore](b); !ok {
		return ui.Screen{}, false
	}
	if _, can := b.docIO(); !can {
		return ui.Screen{}, false
	}
	st := pendingState{kind: pendingRestoreWait}
	if admins {
		st = st.With("admins", "1")
	}
	if back != "" {
		st = st.With(inBackKey, back)
	}
	b.setPending(ctx, user, st)
	return restorePrompt(), true
}

func restoreWaitHandler(ctx context.Context, b *Bot, m *tg.Message, st pendingState) bool {
	user := m.From.ID
	// A conversation outlives the check that started it.
	a, err := b.store.Admin(ctx, user)
	if err != nil || !a.Can(admin.ManageSettings) {
		b.clearPending(ctx, user)
		b.reply(ctx, m.Chat.ID, 0, msgUnknownCommand, nil)
		return true
	}
	if m.Document == nil {
		b.Render(ctx, m.Chat.ID, 0, restorePrompt().WithNote("فایل json پشتیبان را بفرستید."))
		return true
	}
	doc, note := b.fetchBackup(ctx, m.Document.FileID)
	if note != "" {
		b.Render(ctx, m.Chat.ID, 0, restorePrompt().WithNote(note))
		return true
	}
	// Two dry runs, one per button. A restore's item counts cover only the
	// codes it creates or overwrites, so a preview under `skip` is silent
	// about the files of a code that already exists — exactly what the
	// "replace" button is about to touch. Showing one run's numbers for both
	// choices would understate the replacing one (D-11).
	res, err := b.runRestore(ctx, doc, store.PolicySkip, true, user, st, a)
	if err != nil {
		b.log.Error("restore preview", "err", err)
		b.Render(ctx, m.Chat.ID, 0, restorePrompt().WithNote("بررسی فایل ناموفق بود. دوباره بفرستید."))
		return true
	}
	over, overErr := b.runRestore(ctx, doc, store.PolicyOverwrite, true, user, st, a)
	if overErr != nil {
		b.log.Error("restore preview (overwrite)", "err", overErr)
	}
	b.setPending(ctx, user, pendingState{kind: pendingRestoreConfirm}.With("file", m.Document.FileID).With("admins", mapVal(st, "admins")))
	body := restoreSummary(res, false)
	if overErr == nil {
		body += overwriteNote(res, over)
	}
	p := ui.NewPage("📥", "پیش‌نمایش بازیابی")
	s := ui.Screen{Text: p.String() + restoreBody(body) + "\n\n<i>هنوز چیزی تغییر نکرده.</i>"}
	s.Add(ui.Cb("بازیابی؛ کدهای موجود بمانند", "rst:skip"))
	s.Add(ui.Danger("بازیابی؛ کدهای موجود جایگزین شوند", "rst:over"))
	s.Add(ui.Cb(ui.TextNo, "rst:no"))
	b.Render(ctx, m.Chat.ID, 0, s)
	return true
}

// restoreBody turns the summary's plain lines (already HTML-safe: they carry
// only numbers and fixed words) into the page body.
func restoreBody(summary string) string { return "\n\n" + strings.TrimRight(summary, "\n") }

func mapVal(st pendingState, k string) string { v, _ := st.Get(k); return v }

// fetchBackup downloads and parses the backup file. note is the refusal to
// show (plain words) when it could not.
func (b *Bot) fetchBackup(ctx context.Context, fileID string) (doc *backup.Doc, note string) {
	dio, can := b.docIO()
	if !can {
		return nil, msgNoFiles
	}
	raw, err := dio.Download(ctx, fileID, maxRestoreBytes)
	if err != nil {
		if errors.Is(err, tgfiles.ErrTooLarge) {
			return nil, "فایل بزرگ‌تر از 20 مگابایت است و ربات نمی‌تواند آن را بگیرد؛ از پنل وب بازیابی کنید."
		}
		b.log.Warn("download backup", "err", err)
		return nil, "دریافت فایل ناموفق بود؛ دوباره بفرستید."
	}
	doc, err = backup.ParseBytes(raw)
	if err != nil {
		return nil, "این فایل پشتیبانِ این ربات نیست. فایل json که از «💾 گرفتن پشتیبان» گرفتید را بفرستید."
	}
	return doc, ""
}

func (b *Bot) runRestore(ctx context.Context, doc *backup.Doc, pol store.Policy, dry bool, user int64, st pendingState, a admin.Admin) (store.RestoreResult, error) {
	bs, ok := storeAs[backupStore](b)
	if !ok {
		return store.RestoreResult{}, errors.New("restore is not available")
	}
	return bs.Restore(ctx, doc, store.RestoreOptions{
		Policy: pol, DryRun: dry, Fingerprint: b.fingerprint, By: user, Source: "bot", Now: b.now(),
		IncludeAdmins: mapVal(st, "admins") == "1" && a.Can(admin.ManageAdmins),
	})
}

func restoreCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	st, ok := b.pendingFor(ctx, c.User)
	if !ok || st.kind != pendingRestoreConfirm {
		return CallbackAnswer{Text: plainText(ui.ExpiredText), Alert: true}
	}
	b.clearPending(ctx, c.User)
	var pol store.Policy
	switch c.Arg {
	case "skip":
		pol = store.PolicySkip
	case "over":
		pol = store.PolicyOverwrite
	default:
		b.Render(ctx, c.Chat, c.MessageID, ui.Screen{Text: ui.CancelledText, Rows: [][]ui.Btn{ui.Nav("bk:h")}})
		return CallbackAnswer{}
	}
	fail := func(note string) CallbackAnswer {
		b.Render(ctx, c.Chat, c.MessageID, ui.NewPage("⚠️", "بازیابی انجام نشد").Blank().Text(note).Screen(ui.Nav("bk:h")))
		return CallbackAnswer{}
	}
	doc, note := b.fetchBackup(ctx, mapVal(st, "file"))
	if note != "" {
		return fail(note)
	}
	res, err := b.runRestore(ctx, doc, pol, false, c.User, st, c.Admin)
	if err != nil {
		b.log.Error("restore", "err", err)
		return fail("بازیابی ناموفق بود و چیزی تغییر نکرد.")
	}
	p := ui.NewPage("✅", "بازیابی انجام شد")
	b.Render(ctx, c.Chat, c.MessageID, ui.Screen{
		Text: p.String() + restoreBody(restoreSummary(res, true)),
		Rows: [][]ui.Btn{ui.Nav("bk:h")},
	})
	return CallbackAnswer{}
}

// overwriteNote states what the second button would do differently from the
// first, and only where the two dry runs actually differ: a file with no
// clashing slug does the same thing either way, and a paragraph saying so
// would be noise in front of a decision.
func overwriteNote(skip, over store.RestoreResult) string {
	if over.CodesOverwritten == 0 {
		return ""
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "\n\n<b>اگر «جایگزین شوند» را بزنید</b>\nکد جایگزین می‌شود: %d (به‌جای رد شدن)", over.CodesOverwritten)
	if n := over.Items - skip.Items; n > 0 {
		fmt.Fprintf(&sb, "\nفایل‌های این کدها هم جایگزین می‌شوند: %d", n)
	}
	if n := over.ItemsStale - skip.ItemsStale; n > 0 {
		fmt.Fprintf(&sb, "\n⚠️ از آن‌ها %d فایل قابل ارسال نخواهد بود (شناسهٔ تلگرامشان مال توکن دیگری است و نسخهٔ ذخیره ندارند)؛ همین حالا قابل ارسال‌اند و بعد از جایگزینی نه.", n)
	}
	if n := over.ItemsViaStorage - skip.ItemsViaStorage; n > 0 {
		fmt.Fprintf(&sb, "\n✅ از آن‌ها %d فایل از کانال ذخیره ارسال می‌شود.", n)
	}
	return sb.String()
}

// restoreSummary says, in plain words, what a restore does or did. It is the
// honest statement D-11 asks for: files that cannot be delivered are named
// before anyone confirms.
func restoreSummary(r store.RestoreResult, applied bool) string {
	var sb strings.Builder
	verb := func(done, will string) string {
		if applied {
			return done
		}
		return will
	}
	fmt.Fprintf(&sb, "%s: %d\n%s: %d\n", verb("کد ساخته شد", "کد ساخته می‌شود"), r.CodesCreated, verb("کد رد شد (از قبل بود)", "کد رد می‌شود (از قبل هست)"), r.CodesSkipped)
	if r.CodesOverwritten > 0 {
		fmt.Fprintf(&sb, "%s: %d\n", verb("کد جایگزین شد", "کد جایگزین می‌شود"), r.CodesOverwritten)
	}
	if r.CodesInvalid > 0 {
		fmt.Fprintf(&sb, "نامعتبر (بازیابی نمی‌شود): %d\n", r.CodesInvalid)
	}
	if r.DiscountsSet+r.InvitationsAdded+r.RewardsAdded > 0 {
		fmt.Fprintf(&sb, "کد تخفیف %d، دعوت %d، پاداش دعوت %d\n", r.DiscountsSet, r.InvitationsAdded, r.RewardsAdded)
	}
	if r.FoldersCreated+r.LocksAdded+r.PlansAdded+r.SettingsSet+r.AdminsSet > 0 {
		fmt.Fprintf(&sb, "پوشه %d، قفل %d، پلن %d، تنظیمات %d، ادمین %d\n", r.FoldersCreated, r.LocksAdded, r.PlansAdded, r.SettingsSet, r.AdminsSet)
	}
	if !r.TokenMatch {
		sb.WriteString("\nاین پشتیبان با توکن دیگری گرفته شده است.")
	}
	if r.ItemsViaStorage > 0 {
		fmt.Fprintf(&sb, "\n✅ %d فایل از کانال ذخیره ارسال می‌شود.", r.ItemsViaStorage)
	}
	if r.ItemsStale > 0 {
		fmt.Fprintf(&sb, "\n⚠️ %d فایل قابل ارسال نخواهد بود: شناسهٔ تلگرامشان مال توکن دیگری است و نسخهٔ ذخیره ندارند. باید دوباره آپلود شوند.", r.ItemsStale)
	}
	if r.RefsDropped > 0 {
		fmt.Fprintf(&sb, "\n%d ارجاع به کانالی غیر از کانال ذخیرهٔ شما نادیده گرفته شد.", r.RefsDropped)
	}
	if r.StorageAdopted {
		sb.WriteString("\nکانال ذخیرهٔ فایل پشتیبان فعال شد؛ با /storage بررسی کنید که ربات در آن ادمین است.")
	}
	return sb.String()
}
