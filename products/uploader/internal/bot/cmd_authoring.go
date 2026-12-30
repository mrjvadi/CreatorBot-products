package bot

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Code authoring (Lane A): the bot side of everything the panel's code editor
// can do, so neither surface can do something the other cannot.
//
//	/newcode [<code> <title>]   no code given: a random one (with the prefix)
//	/title <code> <title>
//	/caption <code> <n> [text]  empty text clears
//	/rm <code> <n>
//	/move <code> <from> <to>
//	/rename <code> <new code>
//	/link <code>
//	/codes [text] [page]
//	/sendme <code>              the code as the admin would see it, no gates
//	/codestats <code>
//	/prefix [text|off]
//
// Positions are numbered from 1 for people and from 0 in the database.

// SettingCodePrefix is the settings key of the prefix put on random slugs.
const SettingCodePrefix = "code_prefix"

// The store capabilities the authoring commands use. The wired *store.Store
// has them all; a fake without them makes the command say it is unavailable.
type itemEditor interface {
	AddItem(ctx context.Context, id code.ID, it code.Item) (int, error)
	RemoveItem(ctx context.Context, id code.ID, position int) error
	MoveItem(ctx context.Context, id code.ID, from, to int) error
	SetItemCaption(ctx context.Context, id code.ID, position int, caption string) error
}

type codeRenamer interface {
	RenameCode(ctx context.Context, id code.ID, to code.Slug) error
}

type slugMaker interface {
	NextFreeSlug(ctx context.Context, prefix string) (code.Slug, error)
}

type codePager interface {
	CodesPage(ctx context.Context, query, after string, limit int) (store.CodesPageResult, error)
}

type codeNumbers interface {
	DeliveriesForCode(ctx context.Context, id code.ID, days int) (store.CodeDeliveries, error)
}

const msgAuthoringUnavailable = "این امکان الان در دسترس نیست."

func init() {
	RegisterCommand("title", Command{Perm: admin.ManageCodes, Run: cmdTitle})
	RegisterCommand("caption", Command{Perm: admin.ManageCodes, Run: cmdCaption})
	RegisterCommand("rm", Command{Perm: admin.ManageCodes, Run: cmdRemoveItem})
	RegisterCommand("move", Command{Perm: admin.ManageCodes, Run: cmdMoveItem})
	RegisterCommand("rename", Command{Perm: admin.ManageCodes, Run: cmdRename})
	RegisterCommand("link", Command{Perm: admin.ManageCodes, Run: cmdLink})
	RegisterCommand("codes", Command{Perm: admin.ManageCodes, Run: cmdCodes})
	RegisterCommand("sendme", Command{Perm: admin.ManageCodes, Run: cmdSendMe})
	RegisterCommand("codestats", Command{Perm: admin.ViewStats, Run: cmdCodeStats})
	RegisterCommand("prefix", Command{Perm: admin.ManageCodes, Run: cmdPrefix})
}

// DeepLink is the t.me link that opens the bot with the code filled in; ""
// when the bot's username is not known.
func DeepLink(username string, slug code.Slug) string {
	username = strings.TrimPrefix(username, "@")
	if username == "" {
		return ""
	}
	return "https://t.me/" + username + "?start=" + string(slug)
}

func (b *Bot) deepLink(slug code.Slug) string { return DeepLink(b.username, slug) }

// ── /newcode ───────────────────────────────────────────────────────────────

// newCode is /newcode. With no code given it picks a random free one.
//
//	/newcode                  random code, titled with itself
//	/newcode - <title>        random code with a title
//	/newcode <code>           that code, titled with itself
//	/newcode <code> <title>   as before
func (b *Bot) newCode(ctx context.Context, user int64, args []string) string {
	var (
		slug   code.Slug
		title  string
		random bool
	)
	switch {
	case len(args) == 0 || args[0] == "-":
		random = true
		title = strings.Join(args[min(1, len(args)):], " ")
	default:
		s, err := code.ParseNewSlug(args[0])
		if errors.Is(err, code.ErrReservedSlug) {
			return msgReservedCode
		}
		if err != nil {
			return msgBadCode
		}
		slug, title = s, strings.Join(args[1:], " ")
	}

	var c code.Code
	for try := 0; ; try++ {
		if random {
			maker, ok := storeAs[slugMaker](b)
			if !ok {
				return "برای ساخت خودکار کد، خودتان یک کد بدهید: /newcode «کد» «عنوان»"
			}
			prefix, _ := b.store.Setting(ctx, SettingCodePrefix)
			s, err := maker.NextFreeSlug(ctx, prefix)
			if err != nil {
				b.log.Error("next free slug", "err", err)
				return msgTryLater
			}
			slug = s
		}
		t := strings.TrimSpace(title)
		if t == "" {
			t = string(slug)
		}
		var err error
		c, err = code.New(randomCodeID(), slug, t, user, b.now())
		if err != nil {
			return err.Error()
		}
		c = b.applyNewCodeDefaults(ctx, c) // the instance's default forward lock / auto-delete
		err = b.store.SaveCode(ctx, c)
		if err == nil {
			break
		}
		if random && errors.Is(err, store.ErrConflict) && try < 3 {
			continue // someone took that slug between the check and the save
		}
		if errors.Is(err, store.ErrConflict) {
			return "این کد قبلاً وجود دارد."
		}
		b.log.Error("save code", "slug", slug, "err", err)
		return msgTryLater
	}
	b.startAddFiles(ctx, user, user, 0, c, "آپلود جدید")
	return ""
}

// ── attaching ──────────────────────────────────────────────────────────────

// addAttached stores one file an admin sent while attaching and answers with
// the running count (menu_upload.go). It adds the single item under the code's
// row lock when the store can, so a file arriving while the panel reorders the
// same code is neither lost nor undone.
func (b *Bot) addAttached(ctx context.Context, chatID, user int64, st pendingState, c code.Code, item code.Item, m *tg.Message) {
	total, gone, msg := b.appendItem(ctx, c, item)
	switch {
	case gone:
		b.clearPending(ctx, user)
		b.reply(ctx, chatID, 0, msgNoSuchCode, nil)
		return
	case msg != "":
		b.reply(ctx, chatID, 0, msg, nil)
		return
	}
	b.uploadProgress(ctx, chatID, user, st, c, total, item.Kind, m)
}

// ── small helpers ──────────────────────────────────────────────────────────

// position reads a 1-based position the user typed, as a 0-based one.
func position(s string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 1 {
		return 0, false
	}
	return n - 1, true
}

// cutWord splits off the first whitespace-separated word.
func cutWord(s string) (word, rest string) {
	s = strings.TrimSpace(s)
	i := strings.IndexAny(s, " \t\r\n")
	if i < 0 {
		return s, ""
	}
	return s[:i], strings.TrimSpace(s[i:])
}

func (b *Bot) editor() (itemEditor, bool) { return storeAs[itemEditor](b) }

// editFailed words the store's refusals for a person.
func (b *Bot) editFailed(err error, what string) string {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return "چنین فایلی در این کد نیست."
	case errors.Is(err, store.ErrInvalid):
		return invalidInFa(err)
	}
	b.log.Error(what, "err", err)
	return msgTryLater
}

var (
	posRangeRE = regexp.MustCompile(`positions must be between 1 and (\d+)`)
	capLongRE  = regexp.MustCompile(`at most (\d+) characters`)
)

// invalidInFa words a store ErrInvalid for the admin. The store's messages are
// English and for logs; an admin must never be shown one raw.
func invalidInFa(err error) string {
	msg := err.Error()
	if m := posRangeRE.FindStringSubmatch(msg); m != nil {
		return "شماره باید بین 1 و " + m[1] + " باشد."
	}
	if m := capLongRE.FindStringSubmatch(msg); m != nil {
		return "کپشن حداکثر " + m[1] + " نویسه می‌تواند باشد."
	}
	if strings.Contains(msg, "not a permutation") || strings.Contains(msg, "new order lists") {
		return "ترتیب جدید با فایل‌های این کد نمی‌خواند."
	}
	return "ورودی معتبر نیست."
}

// ── commands ───────────────────────────────────────────────────────────────

func cmdTitle(ctx context.Context, b *Bot, cc CmdContext) string {
	if len(cc.Args) < 2 {
		return "استفاده: /title «کد» «عنوان جدید»"
	}
	c, msg := b.loadCode(ctx, cc.Args[0])
	if msg != "" {
		return msg
	}
	_, title := cutWord(cc.Rest)
	title = strings.TrimSpace(title)
	if n := len([]rune(title)); n == 0 || n > 200 {
		return "عنوان باید بین 1 تا 200 نویسه باشد."
	}
	c.Title = title
	return b.saveShow(ctx, c, "عنوان ذخیره شد.")
}

func cmdCaption(ctx context.Context, b *Bot, cc CmdContext) string {
	const usage = "استفاده: /caption «کد» «شمارهٔ فایل» [متن]  (بدون متن، کپشن پاک می‌شود)"
	if len(cc.Args) < 2 {
		return usage
	}
	c, msg := b.loadCode(ctx, cc.Args[0])
	if msg != "" {
		return msg
	}
	pos, ok := position(cc.Args[1])
	if !ok {
		return usage
	}
	ed, ok := b.editor()
	if !ok {
		return msgAuthoringUnavailable
	}
	_, rest := cutWord(cc.Rest)
	_, text := cutWord(rest)
	if err := ed.SetItemCaption(ctx, c.ID, pos, text); err != nil {
		return b.editFailed(err, "set caption")
	}
	if strings.TrimSpace(text) == "" {
		return b.withPageButton(ctx, c, "کپشن پاک شد.")
	}
	return b.withPageButton(ctx, c, "کپشن ذخیره شد. (قالب‌بندی قبلیِ کپشن حذف می‌شود.)")
}

func cmdRemoveItem(ctx context.Context, b *Bot, cc CmdContext) string {
	const usage = "استفاده: /rm «کد» «شمارهٔ فایل»"
	if len(cc.Args) != 2 {
		return usage
	}
	c, msg := b.loadCode(ctx, cc.Args[0])
	if msg != "" {
		return msg
	}
	pos, ok := position(cc.Args[1])
	if !ok {
		return usage
	}
	ed, ok := b.editor()
	if !ok {
		return msgAuthoringUnavailable
	}
	if err := ed.RemoveItem(ctx, c.ID, pos); err != nil {
		return b.editFailed(err, "remove item")
	}
	return b.withPageButton(ctx, c, fmt.Sprintf("فایل %d حذف شد؛ %d فایل مانده.", pos+1, len(c.Items)-1))
}

func cmdMoveItem(ctx context.Context, b *Bot, cc CmdContext) string {
	const usage = "استفاده: /move «کد» «از شماره» «به شماره»"
	if len(cc.Args) != 3 {
		return usage
	}
	c, msg := b.loadCode(ctx, cc.Args[0])
	if msg != "" {
		return msg
	}
	from, ok1 := position(cc.Args[1])
	to, ok2 := position(cc.Args[2])
	if !ok1 || !ok2 {
		return usage
	}
	ed, ok := b.editor()
	if !ok {
		return msgAuthoringUnavailable
	}
	if err := ed.MoveItem(ctx, c.ID, from, to); err != nil {
		return b.editFailed(err, "move item")
	}
	return b.withPageButton(ctx, c, fmt.Sprintf("فایل %d به جای %d رفت.", from+1, to+1))
}

func cmdLink(ctx context.Context, b *Bot, cc CmdContext) string {
	if len(cc.Args) != 1 {
		return "استفاده: /link «کد»"
	}
	c, msg := b.loadCode(ctx, cc.Args[0])
	if msg != "" {
		return msg
	}
	l := b.deepLink(c.Slug)
	if l == "" {
		return fmt.Sprintf("نام کاربری ربات مشخص نیست. کاربر باید کد <b>%s</b> را برای ربات بفرستد.", c.Slug)
	}
	return b.withPageButton(ctx, c, l)
}

const codesPerPage = 10

func cmdCodes(ctx context.Context, b *Bot, cc CmdContext) string {
	args := cc.Args
	page := 1
	if n := len(args); n > 0 {
		if p, err := strconv.Atoi(args[n-1]); err == nil && p >= 1 {
			page, args = p, args[:n-1]
		}
	}
	filter := "all"
	if query := strings.Join(args, " "); query != "" {
		b.rememberText("q", cc.User, query)
		filter = "s"
	}
	b.Render(ctx, cc.Chat, 0, b.codeListScreen(ctx, cc.User, filter, page-1))
	return ""
}

// cmdSendMe sends the code to the admin as the delivery would, with no gate:
// it is how an admin checks what they built. It runs only the send stage of
// the pipeline, so nothing is recorded as a delivery and the code's counts and
// limits are untouched.
func cmdSendMe(ctx context.Context, b *Bot, cc CmdContext) string {
	if len(cc.Args) != 1 {
		return "استفاده: /sendme «کد»"
	}
	c, msg := b.loadCode(ctx, cc.Args[0])
	if msg != "" {
		return msg
	}
	if c.IsEmpty() {
		return "این کد هنوز فایلی ندارد."
	}
	if err := c.DeliverableWith(b.fingerprint); err != nil {
		return "بعضی فایل‌های این کد با توکن دیگری آپلود شده‌اند و قابل ارسال نیستند؛ دوباره آپلودشان کنید."
	}
	d := &Delivery{Chat: cc.Chat, User: cc.User, Code: c}
	b.runStage(ctx, d, StageSend)
	if d.Failed || d.Aborted {
		return ""
	}
	return "همین است که کاربر می‌گیرد. (این ارسال در آمار نمی‌آید.)"
}

func cmdCodeStats(ctx context.Context, b *Bot, cc CmdContext) string {
	if len(cc.Args) != 1 {
		return "استفاده: /codestats «کد»"
	}
	nums, ok := storeAs[codeNumbers](b)
	if !ok {
		return msgAuthoringUnavailable
	}
	c, msg := b.loadCode(ctx, cc.Args[0])
	if msg != "" {
		return msg
	}
	d, err := nums.DeliveriesForCode(ctx, c.ID, 7)
	if err != nil {
		b.log.Error("code deliveries", "err", err)
		return msgTryLater
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "<b>%s</b> — %s\n", c.Slug, html.EscapeString(c.Title))
	fmt.Fprintf(&sb, "کل دریافت‌ها: %d · کاربر یکتا: %d\n", d.Total, d.UniqueUsers)
	fmt.Fprintf(&sb, "24 ساعت: %d · 7 روز: %d · 30 روز: %d\n", d.Last24h, d.Last7d, d.Last30d)
	if !d.LastAt.IsZero() {
		fmt.Fprintf(&sb, "آخرین دریافت: %s\n", d.LastAt.Format("2006-01-02 15:04"))
	}
	sb.WriteString("روزهای اخیر:")
	for _, day := range d.Daily {
		fmt.Fprintf(&sb, " %d", day.Count)
	}
	return sb.String()
}

func cmdPrefix(ctx context.Context, b *Bot, cc CmdContext) string {
	cur, _ := b.store.Setting(ctx, SettingCodePrefix)
	if len(cc.Args) == 0 {
		if cur == "" {
			return "پیشوند کدهای خودکار تنظیم نشده. استفاده: /prefix «متن»  یا  /prefix off"
		}
		return fmt.Sprintf("پیشوند کدهای خودکار: <b>%s</b>", cur)
	}
	if len(cc.Args) != 1 {
		return "استفاده: /prefix «متن»  یا  /prefix off"
	}
	want := strings.ToLower(cc.Args[0])
	if want == "off" {
		want = ""
	}
	if err := ValidatePrefix(want); err != nil {
		return err.Error()
	}
	if err := b.store.SetSetting(ctx, SettingCodePrefix, want); err != nil {
		return msgTryLater
	}
	if want == "" {
		return "پیشوند برداشته شد."
	}
	return fmt.Sprintf("پیشوند کدهای خودکار: <b>%s</b>", want)
}

// ValidatePrefix checks a slug prefix: at most 20 of a-z, 0-9, - and _.
// Empty is valid (no prefix).
func ValidatePrefix(p string) error {
	if len(p) > 20 {
		return errors.New("پیشوند حداکثر 20 نویسه است.")
	}
	for _, r := range p {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return errors.New("پیشوند فقط حروف انگلیسی کوچک، عدد، - و _ دارد.")
		}
	}
	return nil
}

// randomCodeID mints a code id. Random rather than time-based: two codes
// created in the same millisecond must not share an id, because SaveCode
// upserts on the id and the second would silently overwrite the first.
func randomCodeID() code.ID {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return code.ID("c" + hex.EncodeToString(b[:]))
}

func cmdRename(ctx context.Context, b *Bot, cc CmdContext) string {
	if len(cc.Args) != 2 {
		return "استفاده: /rename «کد فعلی» «کد جدید»"
	}
	c, msg := b.loadCode(ctx, cc.Args[0])
	if msg != "" {
		return msg
	}
	to, err := code.ParseNewSlug(cc.Args[1])
	if errors.Is(err, code.ErrReservedSlug) {
		return msgReservedCode
	}
	if err != nil {
		return msgBadCode
	}
	if to == c.Slug {
		return "کد همین است؛ چیزی تغییر نکرد."
	}
	rn, ok := storeAs[codeRenamer](b)
	if !ok {
		return msgAuthoringUnavailable
	}
	if err := rn.RenameCode(ctx, c.ID, to); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return "این کد قبلاً وجود دارد."
		}
		b.log.Error("rename code", "err", err)
		return msgTryLater
	}
	out := fmt.Sprintf("کد <b>%s</b> به <b>%s</b> تغییر کرد. لینک‌ها و کدهای قدیمی دیگر کار نمی‌کنند.", c.Slug, to)
	if l := b.deepLink(to); l != "" {
		out += "\nلینک جدید: " + l
	}
	c.Slug = to
	return b.withPageButton(ctx, c, out)
}
