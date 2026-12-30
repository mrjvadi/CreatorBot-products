package bot

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// The texts editor (spec S23): «✏️ متن‌ها» lists the messages the bot says, one
// opens with the renter's wording next to the default, and a typed answer
// replaces it. «🔘 منوی کاربر» and «⚙️ ویژگی‌ها» switch the menu buttons and the
// small features. Everything goes through texts.Validate, the same check the
// web panel uses, so the two cannot drift. A stored override is only ever
// written by this editor or the panel; nothing here rewrites one.
//
//	tx:l:<page>   the messages        tx:o:<key>   one message
//	tx:i:<key>    type a new value    tx:rs:<key>  back to the default
//	tx:menu       user menu           tx:ft        features
//	tx:mt:<id>    toggle a menu button (id "menu" is the whole keyboard)
//	tx:ts:<key>   toggle a feature

const txPerPage = 8

var inTxt = RegisterInput("tx_text", InputSpec{Perm: admin.ManageSettings,
	Prompt: txPrompt,
	Handle: txInput})

func init() {
	RegisterCallback("tx:", Callback{Perm: admin.ManageSettings, Run: txCallback})
}

// openTexts is /text with no arguments.
func (b *Bot) openTexts(ctx context.Context, chat int64) { b.routeShortcut(ctx, chat, "tx:l:0") }

// txMessages are the items of the list: every message, welcome first.
func txMessages() []texts.Item {
	var out []texts.Item
	for _, it := range texts.All() {
		if it.Group == texts.GroupMessages {
			out = append(out, it)
		}
	}
	return out
}

var placeholderShow = regexp.MustCompile(`\{[a-z_]+\}`)

// txShow is a text for display: escaped, with each {word} in <code>.
func txShow(s string) string {
	if r := []rune(s); len(r) > 280 {
		s = string(r[:280]) + "…"
	}
	return placeholderShow.ReplaceAllStringFunc(ui.Esc(s), func(m string) string { return "<code>" + m + "</code>" })
}

func txBackFor(it texts.Item) string {
	switch it.Group {
	case texts.GroupMenu:
		return "tx:menu"
	case texts.GroupFeatures, texts.GroupStart:
		return "tx:ft"
	}
	return ui.D("tx", "o", it.Key)
}

func txCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	p, ok := ui.Parse("tx:" + c.Arg)
	if !ok {
		return CallbackAnswer{}
	}
	ds, ok := b.disc()
	if !ok {
		return CallbackAnswer{}
	}
	show := func(s ui.Screen) { b.Render(ctx, c.Chat, c.MessageID, s) }
	switch p.Verb {
	case "l":
		show(b.txList(ctx, atoi(p.Arg(0))))
	case "o":
		it, ok := texts.Lookup(p.Arg(0))
		if !ok || it.Group != texts.GroupMessages {
			show(b.txList(ctx, 0))
			return CallbackAnswer{}
		}
		show(b.txItem(ctx, it))
	case "i":
		it, ok := texts.Lookup(p.Arg(0))
		if !ok {
			return CallbackAnswer{}
		}
		b.AskInput(ctx, inTxt, c.Chat, c.User, c.MessageID, txBackFor(it), map[string]string{"key": it.Key})
	case "rs":
		it, ok := texts.Lookup(p.Arg(0))
		if !ok {
			return CallbackAnswer{}
		}
		if err := ds.DeleteSettings(ctx, []string{it.Key}); err != nil {
			return CallbackAnswer{Text: "الان نشد. کمی بعد دوباره امتحان کنید.", Alert: true}
		}
		b.words.Forget()
		show(b.txItem(ctx, it))
		return CallbackAnswer{Text: "به پیش‌فرض برگشت."}
	case "menu":
		show(b.txMenu(ctx))
	case "ft":
		show(b.txFeatures(ctx))
	case "mt":
		key := texts.KeyMenuOn
		if p.Arg(0) != "menu" {
			key = texts.OnKey(p.Arg(0))
		}
		if _, ok := texts.Lookup(key); !ok {
			return CallbackAnswer{}
		}
		return b.txToggle(ctx, c, ds, key, b.txMenu)
	case "ts":
		if it, ok := texts.Lookup(p.Arg(0)); !ok || it.Kind != texts.KindToggle || it.Group != texts.GroupFeatures {
			return CallbackAnswer{}
		}
		return b.txToggle(ctx, c, ds, p.Arg(0), b.txFeatures)
	}
	return CallbackAnswer{}
}

func (b *Bot) txToggle(ctx context.Context, c CallbackCtx, ds discStore, key string, redraw func(context.Context) ui.Screen) CallbackAnswer {
	v := "1"
	if b.flag(ctx, key) {
		v = "0"
	}
	if err := ds.SetSettings(ctx, map[string]string{key: v}); err != nil {
		return CallbackAnswer{Text: "الان نشد. کمی بعد دوباره امتحان کنید.", Alert: true}
	}
	b.words.Forget()
	b.Render(ctx, c.Chat, c.MessageID, redraw(ctx))
	if v == "1" {
		return CallbackAnswer{Text: "روشن شد."}
	}
	return CallbackAnswer{Text: "خاموش شد."}
}

// txList is S23: the messages, eight to a page, ✎ on the ones the renter wrote.
func (b *Bot) txList(ctx context.Context, page int) ui.Screen {
	items := txMessages()
	total := ui.Pages(len(items), txPerPage)
	page = ui.Clamp(page, total)
	chunk := items[page*txPerPage : min((page+1)*txPerPage, len(items))]
	keys := make([]string, len(items))
	for i, it := range items {
		keys[i] = it.Key
	}
	cur := b.settingsMap(ctx, keys)
	p := ui.NewPage("✏️", "متن‌ها").Text(ui.PageOf(page, total)).Blank()
	for i, it := range chunk {
		mark, note := "·", ""
		if strings.TrimSpace(cur[it.Key]) != "" || b.panelOwned(ctx, it.Key) {
			mark, note = "✎", " (ویرایش‌شده)"
		}
		p.Line(strconv.Itoa(i+1) + ". " + mark + " " + ui.Esc(it.FaLabel) + note)
	}
	p.Hint("✎ یعنی متن را خودتان نوشته‌اید.")
	var s ui.Screen
	s.Text = p.String()
	s.AddRows(ui.NumberChips(len(chunk), func(i int) string { return ui.D("tx", "o", chunk[i].Key) })...)
	s.Add(ui.Pager(page, total, "tx:l:")...)
	s.Add(ui.Cb("🔘 منوی کاربر", "tx:menu"), ui.Cb("⚙️ ویژگی‌ها", "tx:ft"))
	s.Add(ui.Nav("se:h")...)
	return s
}

func txPageOf(key string) int {
	for i, it := range txMessages() {
		if it.Key == key {
			return i / txPerPage
		}
	}
	return 0
}

// txItem is S23a: the current wording beside the default.
func (b *Bot) txItem(ctx context.Context, it texts.Item) ui.Screen {
	set := b.settingsMap(ctx, []string{it.Key})[it.Key]
	panel := b.panelOwned(ctx, it.Key)
	custom := panel || strings.TrimSpace(set) != ""
	p := ui.NewPage("✏️", it.FaLabel).Blank()
	if panel {
		p.Line("فعلی: از صفحهٔ «متن‌ها»ی پنل وب تنظیم شده است؛ همان‌جا دیده می‌شود. نوشتن متن تازه در اینجا جای آن را می‌گیرد.")
	} else if custom {
		p.Line("فعلی: ویرایش‌شده").Line("«" + txShow(set) + "»").Blank().Line("پیش‌فرض: «" + txShow(it.Default) + "»")
	} else {
		p.Line("فعلی: پیش‌فرض").Line("«" + txShow(it.Default) + "»")
	}
	note := ui.Italic("متن ساده است.")
	if it.Direct {
		note = ui.Italic("برای خوش‌آمد، قالب‌بندیِ تلگرام مجاز است؛ مثلاً ") + ui.Code("<b>پررنگ</b>")
	}
	p.Blank().Line(note)
	if ph := texts.Placeholders(it.Key); len(ph) > 0 {
		var codes []string
		for _, x := range ph {
			codes = append(codes, ui.Code(x))
		}
		p.Line(ui.Italic("می‌توانید بنویسید: ") + strings.Join(codes, "، "))
	}
	var s ui.Screen
	s.Text = p.String()
	row := []ui.Btn{ui.Cb("✏️ نوشتن متن جدید", ui.D("tx", "i", it.Key)).Styled(ui.StylePrimary)}
	if custom {
		row = append(row, ui.Cb("↩️ پیش‌فرض", ui.D("tx", "rs", it.Key)))
	}
	s.Add(row...)
	s.Add(ui.Nav(ui.D("tx", "l", strconv.Itoa(txPageOf(it.Key))))...)
	return s
}

// txMenu is the user menu: the keyboard switch and one toggle plus a name per button.
func (b *Bot) txMenu(ctx context.Context) ui.Screen {
	mv := b.loadMenu(ctx)
	p := ui.NewPage("🔘", "منوی کاربر").Blank().
		Text("دکمه‌هایی که زیر جعبهٔ پیامِ کاربر می‌آید. فهرست‌ها تا وقتی روشن نکنید نمی‌آیند.")
	var s ui.Screen
	s.Text = p.String()
	s.Add(ui.Toggle("🔘", "منو", mv.on, "tx:mt:menu"))
	for _, bt := range texts.Buttons {
		on := b.flag(ctx, texts.OnKey(bt.ID))
		name := b.label(ctx, texts.LabelKey(bt.ID))
		s.Add(ui.Toggle("🔘", faMenuName(bt.ID), on, ui.D("tx", "mt", bt.ID)), ui.Cb("✏️ نام: "+name, ui.D("tx", "i", texts.LabelKey(bt.ID))))
	}
	s.Add(ui.Nav("tx:l:0")...)
	return s
}

func faMenuName(id string) string {
	return map[string]string{"newest": "جدیدترین‌ها", "popular": "پربازدیدها", "top": "محبوب‌ترین‌ها", "search": "جستجو",
		"help": "راهنما", "support": "پشتیبانی", "upload": "ارسال فایل", "wallet": "حساب من", "series": "مجموعه‌ها"}[id]
}

// txFeatures are the small switches: inline search, the buttons under files,
// the request gap and the buttons under the welcome.
func (b *Bot) txFeatures(ctx context.Context) ui.Screen {
	p := ui.NewPage("⚙️", "ویژگی‌ها").Blank().Text("چیزهایی که کاربر کنار فایل می‌بیند.")
	var s ui.Screen
	s.Text = p.String()
	var toggles []ui.Btn
	for _, k := range []string{texts.KeyInlineOn, texts.KeyLike, texts.KeyReport, texts.KeyResend, texts.KeyShowCount} {
		it, _ := texts.Lookup(k)
		toggles = append(toggles, ui.Toggle("⚙️", it.FaLabel, b.flag(ctx, k), ui.D("tx", "ts", k)))
	}
	s.AddRows(ui.ChipRows(1, toggles...)...)
	gap := b.value(ctx, texts.KeySpamDelay)
	s.Add(ui.Value("⏱", "فاصلهٔ درخواست‌ها (ثانیه)", gap, ui.D("tx", "i", texts.KeySpamDelay)))
	s.Add(ui.Cb("🔗 دکمه‌های زیر خوش‌آمد", ui.D("tx", "i", texts.KeyStartButtons)))
	s.Add(ui.Nav("tx:l:0")...)
	return s
}

// ── T09: typing a value ────────────────────────────────────────────────────

func txPrompt(d map[string]string) ui.Screen {
	it, ok := texts.Lookup(d["key"])
	if !ok {
		return ui.Prompt("متن", "متنِ تازه را بنویسید.", "", ui.InputCancel)
	}
	switch it.Kind {
	case texts.KindLabel:
		return ui.Prompt("نام دکمه", "نامِ تازه را در یک خط بنویسید (تا 32 نویسه).", "", ui.InputCancel)
	case texts.KindNumber:
		return ui.Prompt(it.FaLabel, "عددِ تازه را بنویسید؛ 0 یعنی بدون محدودیت.", "5", ui.InputCancel)
	case texts.KindLines:
		return ui.Prompt(it.FaLabel, "هر خط یک دکمه: عنوان|لینک (تا 8 خط).", "کانال ما|https://t.me/mychannel", ui.InputCancel)
	}
	s := ui.Prompt(it.FaLabel, "متنِ تازه را بنویسید.", "", ui.InputCancel)
	if ph := texts.Placeholders(it.Key); len(ph) > 0 {
		var codes []string
		for _, x := range ph {
			codes = append(codes, ui.Code(x))
		}
		s.Text += "\n" + "می‌توانید بنویسید: " + strings.Join(codes, "، ")
	}
	return s
}

// txErrorFa is the reason a value was refused, as HTML (it may carry <code>).
func txErrorFa(err error) string {
	switch {
	case errors.Is(err, texts.ErrEmpty):
		return "متن خالی است. برای برگشت به پیش‌فرض، دکمهٔ «پیش‌فرض» را بزنید."
	case errors.Is(err, texts.ErrTooLong):
		return "متن بلند است؛ کوتاه‌ترش کنید."
	case errors.Is(err, texts.ErrLabel):
		return "نام دکمه یک خط 1 تا 32 نویسه است و با / شروع نمی‌شود."
	case errors.Is(err, texts.ErrNumber):
		return "یک عدد صحیح در بازهٔ مجاز بنویسید."
	case errors.Is(err, texts.ErrLines):
		return "هر خط باید «عنوان|لینک» باشد و لینک با " + ui.Code("https://") + " یا " + ui.Code("tg://") + " شروع شود (تا 8 خط)."
	case errors.Is(err, texts.ErrDuplicate):
		return "دو دکمه نمی‌توانند نام یکسان داشته باشند."
	case errors.Is(err, texts.ErrPlaceholder):
		return "از جاگذاری‌ای استفاده کرده‌اید که این پیام ندارد."
	}
	return "این مقدار پذیرفته نمی‌شود."
}

func txInput(ctx context.Context, b *Bot, in InputCtx) InputResult {
	it, ok := texts.Lookup(in.Data["key"])
	ds, haveDS := b.disc()
	if !ok || !haveDS {
		return InputResult{Err: "الان نشد."}
	}
	if utf8.RuneCountInString(in.Text) == 0 {
		return InputResult{Err: txErrorFa(texts.ErrEmpty)}
	}
	text := in.Text
	if it.Kind == texts.KindNumber {
		text = enDigits(text) // «5» is a number too
	}
	out, err := texts.ValidateChange(map[string]string{it.Key: text}, func(k string) string { return b.settingsMap(ctx, []string{k})[k] })
	if err != nil {
		return InputResult{Err: txErrorFa(err)}
	}
	ctx = store.WithActor(ctx, in.User, "input tx_text")
	if err := ds.SetSettings(ctx, out); err != nil {
		return InputResult{Err: "الان نشد. کمی بعد دوباره امتحان کنید."}
	}
	b.words.Forget()
	var s ui.Screen
	switch it.Group {
	case texts.GroupMenu:
		s = b.txMenu(ctx)
	case texts.GroupFeatures, texts.GroupStart:
		s = b.txFeatures(ctx)
	default:
		s = b.txItem(ctx, it)
	}
	return InputResult{Done: &s}
}
