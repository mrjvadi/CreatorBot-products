// Package texts is the whitelist of settings a renter may edit to change what
// their bot says: every user-facing message, the menu buttons' labels and
// switches, the buttons under the welcome, and a few feature switches.
//
// It is pure (no Telegram, no database; UP-07). The bot reads the values, the
// panel and the /text command write them, and both go through Validate, so the
// two surfaces cannot drift. A key that is not in All() cannot be written by
// anyone: the settings table is shared with internals (lock titles, the pause
// flag, the offered slots) that must never be reachable from a text form.
//
// Delivery texts (the auto-delete warning and the signature) belong to the
// delivery settings and are deliberately not here.
package texts

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Kind decides how a value is validated and edited.
type Kind string

// The kinds.
const (
	KindText   Kind = "text"   // a message; plain text, shown as typed
	KindLabel  Kind = "label"  // a button label: one short line
	KindToggle Kind = "toggle" // "1" or "0"
	KindNumber Kind = "number" // a whole number, 0..Max
	KindLines  Kind = "lines"  // "label|https://link" per line
)

// Groups, in the order the panel shows them.
const (
	GroupMessages = "messages"
	GroupMenu     = "menu"
	GroupStart    = "start"
	GroupFeatures = "features"
)

// Item is one editable setting.
type Item struct {
	Key   string
	Group string
	// Sub is the menu button a label or switch belongs to ("" otherwise).
	Sub   string
	Label string // English; the panel translates it
	// FaLabel is the Persian name the bot's own text editor shows (spec S23);
	// the English Label stays for the panel.
	FaLabel string
	Hint    string
	Kind    Kind
	Default string
	// Max is the longest value in characters (text, label, lines) or the
	// largest number (number).
	Max int
	// Direct marks a text the bot reads itself instead of through the generic
	// reply override (the welcome text, which may carry Telegram HTML).
	Direct bool
}

// Setting keys.
const (
	KeyWelcome      = "welcome"
	KeyHelp         = "text.help"
	KeySupport      = "text.support"
	KeyNotFound     = "text.not_found"
	KeyBadCode      = "text.bad_code"
	KeyNotMember    = "text.not_member"
	KeyPassword     = "text.password"
	KeyLimit        = "text.limit"
	KeyExpired      = "text.expired"
	KeyEntitlement  = "text.entitlement"
	KeyUnavailable  = "text.unavailable"
	KeyTryLater     = "text.try_later"
	KeyCannotVerify = "text.cannot_verify"
	KeyBanned       = "text.banned"
	KeyPaused       = "text.paused"
	KeyThrottled    = "text.throttled"
	KeyUnderFile    = "text.under_file"
	KeyMenuPrompt   = "text.menu"
	KeySearchPrompt = "text.search_prompt"
	KeySearchEmpty  = "text.search_empty"
	KeyListEmpty    = "text.list_empty"

	// UX redesign (2026-11-08): the delivery texts that used to be fixed in
	// the code. {time} is a wait like «10 دقیقه».
	KeyWrongPassword = "text.wrong_password"
	KeyLocked        = "text.locked"
	KeySendFailed    = "text.send_failed"
	KeyCapReached    = "text.cap_reached"

	// Lane H: user uploads. {name} words in a default are replaced when sent.
	KeyUploadPrompt    = "text.upload_prompt"
	KeyUploadReceived  = "text.upload_received"
	KeyUploadDuplicate = "text.upload_duplicate"
	KeyUploadBanned    = "text.upload_banned"
	KeyUploadKind      = "text.upload_kind"
	KeyUploadTooBig    = "text.upload_too_big"
	KeyUploadNoSize    = "text.upload_no_size"
	KeyUploadQuota     = "text.upload_quota"
	KeyUploadFull      = "text.upload_full"
	KeyUploadJoin      = "text.upload_join"
	KeyUploadApproved  = "text.upload_approved"
	KeyUploadRejected  = "text.upload_rejected"

	KeyMenuOn       = "menu.on"
	KeyStartButtons = "start.buttons"

	KeyInlineOn  = "inline.on"
	KeyLike      = "buttons.like"
	KeyReport    = "buttons.report"
	KeyResend    = "buttons.resend"
	KeyShowCount = "buttons.count"
	KeySpamDelay = "spam.delay_s"
)

// Default texts. The bot's own constants (internal/bot) carry the same
// strings; a test in that package fails if the two drift.
const (
	DefaultWelcome      = "👋 سلام! کدِ فایل را بفرستید تا همین‌جا بگیرید."
	DefaultHelp         = "1. کدی را که گرفته‌اید همین‌جا بفرستید.\n2. اگر اول باید عضو کانالی شوید، دکمهٔ عضویت و بعد «عضو شدم» را بزنید.\n3. اگر فایل رمز دارد، رمز را بفرستید."
	DefaultSupport      = "💬 برای پشتیبانی با ادمین در تماس باشید."
	DefaultNotFound     = "⚠️ کدی با این نام پیدا نشد. کد را دوباره بررسی کنید."
	DefaultBadCode      = "⚠️ کد درست نیست. فقط حرف انگلیسی، عدد، - و _ بنویسید."
	DefaultNotMember    = "🔒 اول عضو شوید. بعد از عضویت، «عضو شدم» را بزنید."
	DefaultPassword     = "🔑 این فایل رمز دارد. رمز را همین‌جا بفرستید."
	DefaultLimit        = "این فایل را قبلاً به اندازهٔ مجاز گرفته‌اید."
	DefaultExpired      = "⌛ مهلتِ این کد تمام شده. از ادمین لینکِ تازه بخواهید."
	DefaultEntitlement  = "💳 این فایل نیاز به پلن دارد. یکی از پلن‌ها را بخرید."
	DefaultUnavailable  = "این فایل در حال حاضر در دسترس نیست."
	DefaultTryLater     = "⚠️ الان نتوانستم بررسی کنم. چند لحظه دیگر دوباره امتحان کنید."
	DefaultCannotVerify = "⚠️ الان نمی‌توانم عضویتتان را بررسی کنم. چند لحظه دیگر دوباره امتحان کنید."
	DefaultBanned       = "دسترسی شما به این ربات مسدود شده است."
	DefaultPaused       = "ربات موقتاً خاموش است. کمی بعد دوباره امتحان کنید."
	DefaultThrottled    = "⏳ کمی صبر کنید و دوباره تلاش کنید."
	DefaultUnderFile    = "گزینه‌های این فایل:"
	DefaultMenuPrompt   = "یکی از گزینه‌ها را انتخاب کنید:"
	DefaultSearchPrompt = "🔍 نام یا بخشی از عنوان را بنویسید."
	DefaultSearchEmpty  = "نتیجه‌ای پیدا نشد. کوتاه‌تر بنویسید."
	DefaultListEmpty    = "📭 موردی برای نمایش نیست."

	DefaultWrongPassword = "⚠️ رمز درست نیست. دوباره بفرستید."
	DefaultLocked        = "تلاش‌های زیادی شد. {time} دیگر دوباره امتحان کنید."
	DefaultSendFailed    = "فایل ارسال نشد. چند لحظه بعد دوباره امتحان کنید."
	DefaultCapReached    = "🔢 ظرفیتِ این کد پر شده. بیش از حدِ مجاز دریافت شده است."

	// Lane H. {cap}, {mb}, {code}, {link} and {reason} are filled in when the
	// text is sent (internal/upload.Render); an override may use them too.
	DefaultUploadPrompt    = "📤 فایلتان را بفرستید. بعد از تأیید ادمین، کد برایتان فرستاده می‌شود. امروز تا {cap} فایل می‌توانید بفرستید؛ هر فایل تا {mb} مگابایت."
	DefaultUploadReceived  = "✅ فایلتان رسید. تأیید که شد همین‌جا خبر می‌گیرید."
	DefaultUploadDuplicate = "این فایل را قبلاً فرستاده‌اید و در انتظار تأیید است."
	DefaultUploadBanned    = "ارسال فایل برای شما مسدود شده است."
	DefaultUploadKind      = "⚠️ این نوع فایل پذیرفته نمی‌شود. فایل، عکس، ویدیو یا صدا بفرستید."
	DefaultUploadTooBig    = "⚠️ حجمِ فایل از {mb} مگابایت بیشتر است. فایلِ کوچک‌تر بفرستید."
	DefaultUploadNoSize    = "حجم این فایل مشخص نیست و نمی‌توانم بپذیرمش. آن را به‌صورت فایل (document) بفرستید."
	DefaultUploadQuota     = "سقف ارسال امروز شما ({cap} فایل) پر شده است. فردا دوباره امتحان کنید."
	DefaultUploadFull      = "صف تأیید الان پر است. کمی بعد دوباره امتحان کنید."
	DefaultUploadJoin      = "برای ارسال فایل، اول عضو کانال‌های زیر شوید و بعد دوباره فایل را بفرستید:"
	DefaultUploadApproved  = "✅ فایلتان تأیید شد.\nکد: <code>{code}</code>{link}"
	DefaultUploadRejected  = "⚠️ فایلتان رد شد.{reason}"
)

// Button is one entry of the user menu.
type Button struct {
	ID           string
	DefaultLabel string
	DefaultOn    bool
	// List is true for the three browse lists, which are off until the renter
	// turns them on (D-09, UP-04).
	List bool
}

// Buttons are the menu buttons, in the order the keyboard lists them.
var Buttons = []Button{
	{ID: "newest", DefaultLabel: "🆕 جدیدترین‌ها", List: true},
	{ID: "popular", DefaultLabel: "🔥 پربازدیدها", List: true},
	{ID: "top", DefaultLabel: "⭐️ محبوب‌ترین‌ها", List: true},
	{ID: "search", DefaultLabel: "🔍 جستجو", DefaultOn: true},
	{ID: "help", DefaultLabel: "❓ راهنما", DefaultOn: true},
	{ID: "support", DefaultLabel: "💬 پشتیبانی", DefaultOn: true},
	// Shown only where there is something behind them: a payment service for
	// the wallet, a series for the list (see internal/bot loadMenu).
	{ID: "wallet", DefaultLabel: "💰 حساب من", DefaultOn: true},
	{ID: "series", DefaultLabel: "🎬 مجموعه‌ها", DefaultOn: true},
	// Lane H: shown only while uploads are switched on (internal/bot).
	{ID: "upload", DefaultLabel: "📤 ارسال فایل", DefaultOn: true},
}

// LabelKey is the setting that holds a button's label.
func LabelKey(id string) string { return "menu." + id + ".label" }

// OnKey is the setting that shows or hides a button.
func OnKey(id string) string { return "menu." + id + ".on" }

func flag(on bool) string {
	if on {
		return "1"
	}
	return "0"
}

var items = buildItems()

func buildItems() []Item {
	text := func(key, label, def string) Item {
		return Item{Key: key, Group: GroupMessages, Label: label, Kind: KindText, Default: def, Max: 1000}
	}
	upText := func(key, label, def, hint string) Item {
		return Item{Key: key, Group: GroupMessages, Label: label, Hint: hint, Kind: KindText, Default: def, Max: 1000}
	}
	out := []Item{
		{Key: KeyWelcome, Group: GroupMessages, Label: "Welcome message", Hint: "Sent on /start. Telegram HTML is allowed here.",
			Kind: KindText, Default: DefaultWelcome, Max: 1000, Direct: true},
		text(KeyHelp, "Help", DefaultHelp),
		text(KeySupport, "Support", DefaultSupport),
		text(KeyNotFound, "Code not found", DefaultNotFound),
		text(KeyBadCode, "Not a valid code", DefaultBadCode),
		text(KeyNotMember, "Join the channels first", DefaultNotMember),
		text(KeyPassword, "Ask for the password", DefaultPassword),
		text(KeyLimit, "Download limit reached", DefaultLimit),
		text(KeyExpired, "Code expired", DefaultExpired),
		text(KeyEntitlement, "Subscription required", DefaultEntitlement),
		text(KeyUnavailable, "File unavailable", DefaultUnavailable),
		text(KeyTryLater, "Try again later", DefaultTryLater),
		text(KeyCannotVerify, "Cannot check membership now", DefaultCannotVerify),
		text(KeyBanned, "User is banned", DefaultBanned),
		text(KeyPaused, "Bot is paused", DefaultPaused),
		text(KeyThrottled, "Too many requests", DefaultThrottled),
		text(KeyUnderFile, "Line above the buttons under a file", DefaultUnderFile),
		text(KeyMenuPrompt, "Line shown with the menu", DefaultMenuPrompt),
		text(KeySearchPrompt, "Ask for a search phrase", DefaultSearchPrompt),
		text(KeySearchEmpty, "Search found nothing", DefaultSearchEmpty),
		text(KeyListEmpty, "List is empty", DefaultListEmpty),
		upText(KeyWrongPassword, "Wrong password", DefaultWrongPassword, ""),
		upText(KeyLocked, "Too many wrong passwords", DefaultLocked, "{time} is the wait, like 10 minutes."),
		upText(KeySendFailed, "Sending the files failed", DefaultSendFailed, ""),
		upText(KeyCapReached, "Total download cap reached", DefaultCapReached, ""),
		upText(KeyUploadPrompt, "Upload: how to send a file", DefaultUploadPrompt, "{cap} is the daily limit and {mb} the size limit."),
		upText(KeyUploadReceived, "Upload: file received", DefaultUploadReceived, ""),
		upText(KeyUploadDuplicate, "Upload: same file already waiting", DefaultUploadDuplicate, ""),
		upText(KeyUploadBanned, "Upload: person barred from uploading", DefaultUploadBanned, ""),
		upText(KeyUploadKind, "Upload: kind of file not accepted", DefaultUploadKind, ""),
		upText(KeyUploadTooBig, "Upload: file too big", DefaultUploadTooBig, "{mb} is the size limit."),
		upText(KeyUploadNoSize, "Upload: size unknown", DefaultUploadNoSize, ""),
		upText(KeyUploadQuota, "Upload: daily limit reached", DefaultUploadQuota, "{cap} is the daily limit."),
		upText(KeyUploadFull, "Upload: approval queue full", DefaultUploadFull, ""),
		upText(KeyUploadJoin, "Upload: join the channels first", DefaultUploadJoin, ""),
		upText(KeyUploadApproved, "Upload: approved, here is the code", DefaultUploadApproved, "{code} is the code and {link} its link (may be empty)."),
		upText(KeyUploadRejected, "Upload: rejected", DefaultUploadRejected, "{reason} is the reason line, empty when none was chosen."),
		{Key: KeyMenuOn, Group: GroupMenu, Label: "Show the menu keyboard", Hint: "A keyboard of buttons under the chat box. Off by default.", Kind: KindToggle, Default: "0"},
	}
	for _, b := range Buttons {
		out = append(out,
			Item{Key: LabelKey(b.ID), Group: GroupMenu, Sub: b.ID, Label: "Button label", Kind: KindLabel, Default: b.DefaultLabel, Max: 32},
			Item{Key: OnKey(b.ID), Group: GroupMenu, Sub: b.ID, Label: "Show the button", Kind: KindToggle, Default: flag(b.DefaultOn)},
		)
	}
	out = append(out,
		Item{Key: KeyStartButtons, Group: GroupStart, Label: "Buttons under the welcome",
			Hint: "One per line: label|https://link", Kind: KindLines, Max: 800},
		Item{Key: KeyInlineOn, Group: GroupFeatures, Label: "Inline search", Hint: "Typing @bot in any chat searches your free codes.", Kind: KindToggle, Default: "1"},
		Item{Key: KeyLike, Group: GroupFeatures, Label: "Like and dislike buttons under files", Hint: "Real votes from real downloaders, one per person.", Kind: KindToggle, Default: "0"},
		Item{Key: KeyReport, Group: GroupFeatures, Label: "Report button under files", Hint: "Sends the report to your admins.", Kind: KindToggle, Default: "0"},
		Item{Key: KeyResend, Group: GroupFeatures, Label: "Send again button under files", Hint: "Runs the same checks and limits again.", Kind: KindToggle, Default: "0"},
		Item{Key: KeyShowCount, Group: GroupFeatures, Label: "Show how many times a file was downloaded", Hint: "The real number from your delivery log.", Kind: KindToggle, Default: "0"},
		Item{Key: KeySpamDelay, Group: GroupFeatures, Label: "Seconds between requests from one person", Hint: "0 means no limit. Admins are never limited.", Kind: KindNumber, Default: "0", Max: 3600},
	)
	return out
}

var (
	byKey     = map[string]Item{}
	byDefault = map[string]string{}
)

func init() {
	for i := range items {
		if fa, ok := faLabels[items[i].Key]; ok {
			items[i].FaLabel = fa
		}
	}
	fillMenuFa()
	for _, it := range items {
		if _, dup := byKey[it.Key]; dup {
			panic("texts: duplicate key " + it.Key)
		}
		byKey[it.Key] = it
		if it.Kind == KindText && !it.Direct {
			if other, dup := byDefault[it.Default]; dup {
				panic(fmt.Sprintf("texts: %s and %s share a default text", other, it.Key))
			}
			byDefault[it.Default] = it.Key
		}
	}
}

// faLabels are the Persian names of the settings, for the bot's own text editor
// (docs/bot-ux-spec.md S23). Every key in All() has one (a test checks it).
var faLabels = map[string]string{
	KeyWelcome: "خوش‌آمد", KeyHelp: "راهنما", KeySupport: "پشتیبانی", KeyNotFound: "کد پیدا نشد",
	KeyBadCode: "کد نامعتبر", KeyNotMember: "عضویت اجباری", KeyPassword: "پیام رمز", KeyLimit: "سقف دریافت کاربر",
	KeyExpired: "کد منقضی", KeyEntitlement: "نیاز به پلن", KeyUnavailable: "فایل در دسترس نیست",
	KeyTryLater: "بعداً امتحان کنید", KeyCannotVerify: "بررسی عضویت ممکن نیست", KeyBanned: "کاربر مسدود",
	KeyPaused: "ربات خاموش", KeyThrottled: "درخواست زیاد", KeyUnderFile: "خط بالای دکمه‌های زیر فایل",
	KeyMenuPrompt: "خط کنار منو", KeySearchPrompt: "درخواست عبارت جستجو", KeySearchEmpty: "جستجو بی‌نتیجه",
	KeyListEmpty: "فهرست خالی", KeyWrongPassword: "رمز غلط", KeyLocked: "تلاش زیاد برای رمز",
	KeySendFailed: "ارسال ناموفق", KeyCapReached: "ظرفیت کد پر شد",
	KeyUploadPrompt: "آپلود: راهنمای ارسال", KeyUploadReceived: "آپلود: فایل رسید",
	KeyUploadDuplicate: "آپلود: فایل تکراری", KeyUploadBanned: "آپلود: کاربر مسدود",
	KeyUploadKind: "آپلود: نوع نامجاز", KeyUploadTooBig: "آپلود: حجم زیاد", KeyUploadNoSize: "آپلود: حجم نامشخص",
	KeyUploadQuota: "آپلود: سقف امروز", KeyUploadFull: "آپلود: صف پر", KeyUploadJoin: "آپلود: عضویت اول",
	KeyUploadApproved: "آپلود: تأیید شد", KeyUploadRejected: "آپلود: رد شد",
	KeyMenuOn: "نمایش منوی کاربر", KeyStartButtons: "دکمه‌های زیر خوش‌آمد", KeyInlineOn: "جستجوی درون‌خطی",
	KeyLike: "لایک و دیسلایک زیر فایل", KeyReport: "دکمهٔ گزارش زیر فایل", KeyResend: "دکمهٔ دریافت دوباره",
	KeyShowCount: "نمایش تعداد دریافت", KeySpamDelay: "فاصلهٔ درخواست‌ها (ثانیه)",
}

var menuFaNames = map[string]string{
	"newest": "جدیدترین‌ها", "popular": "پربازدیدها", "top": "محبوب‌ترین‌ها", "search": "جستجو",
	"help": "راهنما", "support": "پشتیبانی", "upload": "ارسال فایل",
}

func fillMenuFa() {
	for i := range items {
		it := &items[i]
		if it.Sub == "" || it.FaLabel != "" {
			continue
		}
		name := menuFaNames[it.Sub]
		switch it.Kind {
		case KindLabel:
			it.FaLabel = "نام دکمهٔ " + name
		case KindToggle:
			it.FaLabel = "نمایش دکمهٔ " + name
		}
	}
}

// Placeholders are the {words} a text may carry: the ones its default has. A
// text without any (most of them) accepts none.
func Placeholders(key string) []string {
	var out []string
	for _, m := range placeholderRE.FindAllString(byKey[key].Default, -1) {
		dup := false
		for _, o := range out {
			dup = dup || o == m
		}
		if !dup {
			out = append(out, m)
		}
	}
	return out
}

var placeholderRE = regexp.MustCompile(`\{[a-z_]+\}`)

// serviceKeyRE is the grammar of a service key (platform-sdk-go/textkeys).
var serviceKeyRE = regexp.MustCompile(`\{\{[a-z0-9_-]{1,32}(?:\.[a-z0-9_-]{1,32}){0,2}\}\}`)

// All lists every editable setting, in display order.
func All() []Item { return append([]Item(nil), items...) }

// Lookup finds a setting by key.
func Lookup(key string) (Item, bool) { it, ok := byKey[key]; return it, ok }

// Default is a key's default value ("" for an unknown key).
func Default(key string) string { return byKey[key].Default }

// KeyForDefault maps a built-in message back to its setting. The bot sends
// its messages as the default text; the reply path swaps in the renter's
// override when this finds a key.
func KeyForDefault(text string) (string, bool) { k, ok := byDefault[text]; return k, ok }

// Keys of every setting in All().
func Keys() []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Key
	}
	return out
}

// ── validation ─────────────────────────────────────────────────────────────

// The errors are fixed English sentences, which the panel translates.
var (
	ErrUnknownKey = errors.New("unknown setting")
	ErrEmpty      = errors.New("the text cannot be empty; use reset to go back to the default")
	ErrTooLong    = errors.New("the text is too long")
	ErrLabel      = errors.New("a button label is one line, 1 to 32 characters, and does not start with /")
	ErrToggle     = errors.New("choose on or off")
	ErrNumber     = errors.New("enter a whole number in the allowed range")
	ErrLines      = errors.New("each line must be label|https://link (at most 8 lines)")
	ErrDuplicate  = errors.New("two menu buttons cannot have the same label")
	// ErrPlaceholder: the text names a {word} this message does not fill in.
	ErrPlaceholder = errors.New("the text uses a {word} this message does not support")
)

// Validate checks one value for a key and returns it normalised.
func Validate(key, value string) (string, error) {
	it, ok := byKey[key]
	if !ok {
		return "", ErrUnknownKey
	}
	v := strings.TrimSpace(value)
	if strings.ContainsRune(v, 0) {
		return "", ErrLabel
	}
	switch it.Kind {
	case KindText:
		if v == "" {
			return "", ErrEmpty
		}
		if utf8.RuneCountInString(v) > it.Max {
			return "", ErrTooLong
		}
		if !it.Direct && !placeholdersAllowed(key, v) {
			return "", ErrPlaceholder
		}
		return v, nil
	case KindLabel:
		if n := utf8.RuneCountInString(v); n < 1 || n > it.Max || strings.ContainsAny(v, "\r\n") || strings.HasPrefix(v, "/") {
			return "", ErrLabel
		}
		return v, nil
	case KindToggle:
		switch strings.ToLower(v) {
		case "1", "on", "true", "yes", "روشن", "بله":
			return "1", nil
		case "0", "off", "false", "no", "خاموش", "خیر":
			return "0", nil
		}
		return "", ErrToggle
	case KindNumber:
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > it.Max {
			return "", ErrNumber
		}
		return strconv.Itoa(n), nil
	case KindLines:
		if v == "" {
			return "", ErrEmpty
		}
		if utf8.RuneCountInString(v) > it.Max {
			return "", ErrTooLong
		}
		bs, err := ParseStartButtons(v, true)
		if err != nil {
			return "", err
		}
		lines := make([]string, len(bs))
		for i, b := range bs {
			lines[i] = b.Label + "|" + b.URL
		}
		return strings.Join(lines, "\n"), nil
	}
	return "", ErrUnknownKey
}

// placeholdersAllowed is true when every {word} in v is one the message fills.
func placeholdersAllowed(key, v string) bool {
	allowed := map[string]bool{}
	for _, p := range Placeholders(key) {
		allowed[p] = true
	}
	// {{service.key}} is a service key the bot fills in at send time, not a
	// {word} of this message: it never counts against the allowed list.
	v = serviceKeyRE.ReplaceAllString(v, "")
	for _, m := range placeholderRE.FindAllString(v, -1) {
		if !allowed[m] {
			return false
		}
	}
	return true
}

// CheckLabels refuses a menu in which two buttons share a label, because the
// bot finds the pressed button by its label. labels maps button id to the
// label in force.
func CheckLabels(labels map[string]string) error {
	seen := map[string]bool{}
	for _, b := range Buttons {
		l := strings.TrimSpace(labels[b.ID])
		if l == "" {
			continue
		}
		if seen[l] {
			return ErrDuplicate
		}
		seen[l] = true
	}
	return nil
}

// StartButton is one URL button under the welcome.
type StartButton struct{ Label, URL string }

// MaxStartButtons bounds the buttons under the welcome.
const MaxStartButtons = 8

// ParseStartButtons reads "label|https://link" lines. strict returns an error
// for the first bad line (saving); otherwise bad lines are skipped (showing),
// so a stored value that somehow went bad cannot stop /start.
func ParseStartButtons(raw string, strict bool) ([]StartButton, error) {
	var out []StartButton
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		label, url, ok := strings.Cut(line, "|")
		label, url = strings.TrimSpace(label), strings.TrimSpace(url)
		good := ok && label != "" && utf8.RuneCountInString(label) <= 64 &&
			(strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "tg://")) && !strings.ContainsAny(url, " \t")
		if !good {
			if strict {
				return nil, ErrLines
			}
			continue
		}
		if len(out) == MaxStartButtons {
			if strict {
				return nil, ErrLines
			}
			break
		}
		out = append(out, StartButton{Label: label, URL: url})
	}
	return out, nil
}

// ValidateChange validates a set of changes together. current returns the
// stored override for a key ("" when none); the labels in force after the
// change must still be distinct. It returns the normalised values.
func ValidateChange(changes map[string]string, current func(key string) string) (map[string]string, error) {
	out := make(map[string]string, len(changes))
	for k, v := range changes {
		n, err := Validate(k, v)
		if err != nil {
			return nil, err
		}
		out[k] = n
	}
	labels := map[string]string{}
	for _, b := range Buttons {
		k := LabelKey(b.ID)
		if v, ok := out[k]; ok {
			labels[b.ID] = v
		} else if v := current(k); v != "" {
			labels[b.ID] = v
		} else {
			labels[b.ID] = b.DefaultLabel
		}
	}
	if err := CheckLabels(labels); err != nil {
		return nil, err
	}
	return out, nil
}

// ── the bot's text editor in the panel (kit/bottext) ───────────────────────

// SettingWarnText is the delivery settings' auto-delete notice, which the
// panel's texts page now edits.
const SettingWarnText = "warn.text"

// OwnPrefix marks a key the owner has saved (or reset) on the texts page, so
// the older setting of the same text no longer counts.
const OwnPrefix = "bottext.own."

// BotKey is the key under which a setting's words appear on the texts page:
// every message and menu label, and the auto-delete notice.
func BotKey(setting string) (string, bool) {
	if setting == SettingWarnText {
		return "delivery.warn", true
	}
	it, ok := byKey[setting]
	if !ok || (it.Kind != KindLabel && (it.Kind != KindText || it.Group != GroupMessages)) {
		return "", false
	}
	return setting, true
}
