package bot

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/bulk"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/upload"
)

// Package A: the settings hub (S22b) and every screen under it. Spec:
// docs/bot-ux-spec.md 3.8. The texts and the user menu (S23) belong to package
// C; their buttons here only link to "tx:".
//
//	se:h                      the hub
//	se:dl                     delivery defaults (S26); se:t:<pr|rl|wn|wk> flips one;
//	                          se:p:ad picks the default auto-delete; se:s:ad:<seconds>s sets it;
//	                          se:i:<ad|wt> typed inputs; se:wr resets the warning text
//	se:sg                     signature; se:sg:t flips it; se:sg:c clears it; se:i:sg types it
//	se:st                     storage channel; se:st:sy syncs; se:st:off asks, se:st:offy does it; se:i:st types it
//	se:up                     uploads from users + the code prefix; se:up:t flips; se:i:<cap|mb|px>
//	se:sp                     the platform's membership button (slots for sale); se:so:<n>; se:i:of
//	se:bk                     bulk tools; se:b:<pr|ad|rd|da> choose; se:bg:<act>:<arg> asks for the phrase
//	se:ps / se:psy / se:pr    pause the bot (asks), pause it, resume it
//	se:pv                     preview channels; se:pvr:<chat> asks, se:pvy:<chat> removes; se:i:pva adds

func init() {
	RegisterCallback("se:", Callback{Run: seCallback})
	for _, n := range []string{"offer", "slots"} {
		RegisterShortcut(n, Shortcut{Perm: admin.ManageSettings, Open: func(ctx context.Context, b *Bot, c CmdContext) ui.Screen { return b.slotsScreen(ctx) }})
	}
	RegisterShortcut("signature", Shortcut{Perm: admin.ManageSettings, Open: func(ctx context.Context, b *Bot, c CmdContext) ui.Screen { return b.signatureScreen(ctx, "") }})
	for _, n := range []string{"removelinks", "defaults", "warn"} {
		RegisterShortcut(n, Shortcut{Perm: admin.ManageSettings, Open: func(ctx context.Context, b *Bot, c CmdContext) ui.Screen { return b.deliveryScreen(ctx, "") }})
	}
	RegisterShortcut("preview", Shortcut{Perm: admin.ManageSettings, Open: func(ctx context.Context, b *Bot, c CmdContext) ui.Screen { return b.previewScreen(ctx, "") }})
	RegisterShortcut("prefix", Shortcut{Perm: admin.ManageSettings, Open: func(ctx context.Context, b *Bot, c CmdContext) ui.Screen { return b.uploadsScreen(ctx, c.Admin, "") }})
	RegisterShortcut("bulk", Shortcut{Perm: admin.ManageCodes, Open: func(ctx context.Context, b *Bot, c CmdContext) ui.Screen { return b.bulkScreen(c.Admin) }})
	RegisterShortcut("storage", Shortcut{Perm: admin.ManageSettings, Open: func(ctx context.Context, b *Bot, c CmdContext) ui.Screen { return b.storageScreen(ctx, "") }})
}

// actorCtx marks ctx so the store's audit trail names the admin and the
// button or input that changed something.
func actorCtx(ctx context.Context, user int64, what string) context.Context {
	return store.WithActor(ctx, user, what)
}

// adminLatinDigits turns Persian and Arabic digits into ASCII, so an admin may type
// either.
func adminLatinDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '۰' && r <= '۹':
			b.WriteRune('0' + (r - '۰'))
		case r >= '٠' && r <= '٩':
			b.WriteRune('0' + (r - '٠'))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ── typed inputs ───────────────────────────────────────────────────────────

// numInput registers a typed input that reads one whole number in [min, max].
// save returns an HTML refusal, or "" when it stored the value; done builds
// the screen to show afterwards.
type numInput struct {
	name, icon, title, line, example string
	min, max                         int
	perm                             admin.Permission
	save                             func(ctx context.Context, b *Bot, user int64, n int) string
	done                             func(ctx context.Context, b *Bot, a admin.Admin, okLine string) ui.Screen
	tooBig                           string // the message when n > max (E04 for auto-delete)
}

func registerNumInput(n numInput) Input {
	return RegisterInput(n.name, InputSpec{
		Perm: n.perm,
		Prompt: func(map[string]string) ui.Screen {
			return ui.PromptIcon(n.icon, n.title, n.line, n.example, ui.InputCancel)
		},
		Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
			v, err := strconv.Atoi(adminLatinDigits(in.Text))
			if err != nil {
				return InputResult{Err: "مقدار را با عدد بنویسید؛ مثلاً " + n.example + "."}
			}
			if v > n.max && n.tooBig != "" {
				return InputResult{Err: n.tooBig}
			}
			if v < n.min || v > n.max {
				return InputResult{Err: "عددی بین " + strconv.Itoa(n.min) + " و " + strconv.Itoa(n.max) + " بنویسید."}
			}
			if msg := n.save(actorCtx(ctx, in.User, "input "+n.name), b, in.User, v); msg != "" {
				return InputResult{Err: msg}
			}
			s := n.done(ctx, b, in.Admin, "ذخیره شد.")
			return InputResult{Done: &s}
		},
	})
}

var (
	inDefaultAutodel = registerNumInput(numInput{
		name: "def_autodel", icon: "⏱", title: "حذف خودکار", perm: admin.ManageSettings,
		line: "بعد از چند ثانیه فایل‌های کدهای تازه از چتِ کاربر پاک شوند؟ صفر یعنی خاموش.", example: "30", min: 0, max: code.MaxAutoDeleteSeconds,
		tooBig: "حداکثر 48 ساعت (172,800 ثانیه). عددِ کوچک‌تری بنویسید.",
		save: func(ctx context.Context, b *Bot, _ int64, n int) string {
			return b.editDelivery(ctx, func(s *code.DeliverySettings) { s.DefaultAutoDeleteSeconds = n })
		},
		done: func(ctx context.Context, b *Bot, _ admin.Admin, ok string) ui.Screen {
			return b.deliveryScreen(ctx, ok)
		},
	})
	inUploadCap = registerNumInput(numInput{
		name: "up_cap", icon: "🔢", title: "سقف روزانه", perm: admin.ManageSettings,
		line: "هر کاربر در روز چند فایل می‌تواند بفرستد؟", example: "5", min: upload.MinDailyCap, max: upload.MaxDailyCap,
		save: func(ctx context.Context, b *Bot, user int64, n int) string {
			return b.editUploads(ctx, user, func(s *upload.Settings) { s.DailyCap = n })
		},
		done: func(ctx context.Context, b *Bot, a admin.Admin, ok string) ui.Screen {
			return b.uploadsScreen(ctx, a, ok)
		},
	})
	inUploadMB = registerNumInput(numInput{
		name: "up_mb", icon: "📦", title: "حداکثر حجم", perm: admin.ManageSettings,
		line: "فایل هر کاربر تا چند مگابایت پذیرفته شود؟", example: "50", min: upload.MinMaxMB, max: upload.MaxMaxMB,
		save: func(ctx context.Context, b *Bot, user int64, n int) string {
			return b.editUploads(ctx, user, func(s *upload.Settings) { s.MaxMB = n })
		},
		done: func(ctx context.Context, b *Bot, a admin.Admin, ok string) ui.Screen {
			return b.uploadsScreen(ctx, a, ok)
		},
	})
	inOffered = registerNumInput(numInput{
		name: "offered", icon: "🧩", title: "جایگاه برای فروش", perm: admin.ManageSettings,
		line: "چند جایگاهِ عضویت را برای فروش بگذارم؟ صفر یعنی هیچ.", example: "2", min: 0, max: 10,
		save: func(ctx context.Context, b *Bot, _ int64, n int) string { return b.setOffered(ctx, n) },
		done: func(ctx context.Context, b *Bot, _ admin.Admin, ok string) ui.Screen { return b.slotsScreen(ctx) },
	})

	inWarnText = RegisterInput("warn_text", InputSpec{
		Perm: admin.ManageSettings,
		Prompt: func(map[string]string) ui.Screen {
			p := ui.NewPage("✏️", "متن هشدار حذف").Blank().
				Text("متنی را بنویسید که پیش از پاک‌شدنِ فایل‌ها برای کاربر می‌رود. می‌توانید " + "از این جاگذاری‌ها استفاده کنید:").
				Line(ui.Code("{time}") + " " + ui.Code("{sec}") + " " + ui.Code("{min}")).
				Line("مثال: " + ui.Code("این فایل‌ها تا {time} دیگر پاک می‌شوند."))
			return p.Screen([]ui.Btn{ui.Cb(ui.TextCancel, ui.InputCancel)})
		},
		Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
			if in.Text == "" {
				return InputResult{Err: "متن نمی‌تواند خالی باشد. برای برگشت به متن پیش‌فرض از دکمهٔ «متن پیش‌فرض» استفاده کنید."}
			}
			if msg := b.editDelivery(actorCtx(ctx, in.User, "input warn_text"), func(s *code.DeliverySettings) { s.WarnText = in.Text }); msg != "" {
				return InputResult{Err: msg}
			}
			s := b.deliveryScreen(ctx, "متن هشدار ذخیره شد.")
			return InputResult{Done: &s}
		},
	})
	inSignature = RegisterInput("signature", InputSpec{
		Perm: admin.ManageSettings,
		Prompt: func(map[string]string) ui.Screen {
			p := ui.NewPage("✍️", "متن امضا").Blank().
				Text("متنی را بنویسید که به انتهای کپشنِ هر ارسال اضافه شود. جاگذاری‌ها:").
				Line(ui.Code("{code}") + " " + ui.Code("{count}") + " " + ui.Code("{downloads}"))
			return p.Screen([]ui.Btn{ui.Cb(ui.TextCancel, ui.InputCancel)})
		},
		Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
			if in.Text == "" {
				return InputResult{Err: "متن نمی‌تواند خالی باشد. برای برداشتن امضا از دکمهٔ «پاک کردن امضا» استفاده کنید."}
			}
			if msg := b.editDelivery(actorCtx(ctx, in.User, "input signature"), func(s *code.DeliverySettings) { s.Signature, s.SignatureOn = in.Text, true }); msg != "" {
				return InputResult{Err: msg}
			}
			s := b.signatureScreen(ctx, "امضا ذخیره و روشن شد.")
			return InputResult{Done: &s}
		},
	})
	inPrefix = RegisterInput("prefix", InputSpec{
		Perm: admin.ManageCodes,
		Prompt: func(map[string]string) ui.Screen {
			return ui.Prompt("پیشوند کدها", "پیشوندِ کدهای تصادفی را بنویسید؛ تا 20 نویسه از حرف کوچک انگلیسی، عدد، - و _. برای برداشتن، «خاموش» را بنویسید.", "ux_", ui.InputCancel)
		},
		Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
			want := strings.ToLower(in.Text)
			if want == "off" || want == "خاموش" || want == "-" {
				want = ""
			}
			if err := ValidatePrefix(want); err != nil {
				return InputResult{Err: html.EscapeString(strings.TrimSuffix(err.Error(), "."))}
			}
			if err := b.store.SetSetting(actorCtx(ctx, in.User, "input prefix"), SettingCodePrefix, want); err != nil {
				return InputResult{Err: "کاری انجام نشد. کمی بعد دوباره امتحان کنید."}
			}
			s := b.uploadsScreen(ctx, in.Admin, "ذخیره شد.")
			return InputResult{Done: &s}
		},
	})
	inStorage = RegisterInput("storage", InputSpec{
		Perm: admin.ManageSettings,
		Prompt: func(map[string]string) ui.Screen {
			p := ui.NewPage("🗄", "تنظیم کانال ذخیره").Blank().
				Text("یک پست از کانال را به اینجا فوروارد کنید، یا نام کاربریِ کانال را بنویسید.").
				Line("مثال: " + ui.Code("@mychannel")).
				Text("ربات باید در آن کانال ادمین باشد و اجازهٔ ارسال پیام داشته باشد.")
			return p.Screen([]ui.Btn{ui.Cb(ui.TextCancel, ui.InputCancel)})
		},
		Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
			ss, ok := storeAs[storageStore](b)
			if !ok {
				return InputResult{Err: "کانال ذخیره در این ربات فعال نیست."}
			}
			chat, found := b.chatFrom(ctx, in.Msg, in.Text)
			if !found {
				return InputResult{Err: "کانال را پیدا نکردم. ربات باید در آن ادمین باشد."}
			}
			title, refusal := b.enableStorage(actorCtx(ctx, in.User, "input storage"), ss, chat)
			if refusal != "" {
				return InputResult{Err: refusal}
			}
			s := b.storageScreen(ctx, "کانال ذخیره فعال شد: "+html.EscapeString(title))
			return InputResult{Done: &s}
		},
	})
	inPreviewAdd = RegisterInput("preview_add", InputSpec{
		Perm: admin.ManageSettings,
		Prompt: func(map[string]string) ui.Screen {
			p := ui.NewPage("👁", "افزودن کانال پیش‌نمایش").Blank().
				Text("یک پست از کانال را فوروارد کنید، یا نام کاربریِ کانال را بنویسید.").
				Line("مثال: " + ui.Code("@mychannel")).
				Text("ربات باید در آن کانال ادمین باشد.")
			return p.Screen([]ui.Btn{ui.Cb(ui.TextCancel, ui.InputCancel)})
		},
		Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
			ps, ok := storeAs[previewStore](b)
			if !ok {
				return InputResult{Err: "پیش‌نمایش در این ربات فعال نیست."}
			}
			chat, found := b.chatFrom(ctx, in.Msg, in.Text)
			if !found {
				return InputResult{Err: "کانال را پیدا نکردم. ربات باید در آن ادمین باشد."}
			}
			title := ""
			if in.Msg != nil && in.Msg.ForwardFromChat != nil {
				title = in.Msg.ForwardFromChat.Title
			} else if lk, ok := b.chatLooker(); ok {
				if ch, err := lk.GetChat(ctx, strconv.FormatInt(chat, 10)); err == nil {
					title = ch.Title
				}
			}
			if err := ps.AddPreviewChat(actorCtx(ctx, in.User, "input preview_add"), chat, title); err != nil {
				return InputResult{Err: "افزودن نشد. شاید به سقف تعداد رسیده‌اید."}
			}
			s := b.previewScreen(ctx, "کانال پیش‌نمایش اضافه شد.")
			return InputResult{Done: &s}
		},
	})
	inBulkLegacy = RegisterInput("bulk_phrase", bulkInputSpec())
	inBulk       = RegisterInput("bulk_phrase_seconds", bulkInputSpec())
)

func bulkInputSpec() InputSpec {
	return InputSpec{
		Perm: admin.ManageCodes,
		Prompt: func(d map[string]string) ui.Screen {
			a := bulk.Action(d["act"])
			p := ui.NewPage("🧰", "تأیید ابزار انبوه").Blank().
				Text("این کار روی " + d["n"] + " مورد اعمال می‌شود: " + bulkWhat(a, d["arg"])).
				Text("برای تأیید، دقیقاً این عبارت را بفرستید:").
				Line(ui.Code(d["phrase"]))
			return p.Screen([]ui.Btn{ui.Cb(ui.TextCancel, ui.InputCancel)})
		},
		Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
			a := bulk.Action(in.Data["act"])
			arg, _ := strconv.Atoi(in.Data["arg"])
			if a == bulk.AutoDelete {
				var valid bool
				arg, valid = autoDeleteCallbackSeconds(in.Data["arg"])
				if !valid {
					return InputResult{Err: msgNotANumber}
				}
			}
			if a == bulk.ResetDownload && !in.Admin.Can(admin.ManageUsers) {
				return InputResult{Err: "شما این بخش را ندارید."}
			}
			ds, ok := b.disc()
			if !ok {
				return InputResult{Err: "کاری انجام نشد. کمی بعد دوباره امتحان کنید."}
			}
			n, err := ds.RunBulk(actorCtx(ctx, in.User, "bulk confirm"), in.User, a, arg, in.Text)
			if errors.Is(err, store.ErrNotConfirmed) {
				// A typo must not lose the question: stay on the prompt.
				return InputResult{Err: "عبارت درست نبود. چیزی انجام نشد؛ دوباره امتحان کنید."}
			}
			if err != nil {
				b.log.Warn("bulk", "action", a, "err", err)
				return InputResult{Err: "کاری انجام نشد. کمی بعد دوباره امتحان کنید."}
			}
			s := ui.NewPage("✅", "انجام شد").Blank().Text(strconv.Itoa(n) + " مورد تغییر کرد.").Screen(ui.Nav("se:bk"))
			return InputResult{Done: &s}
		},
	}
}

// chatFrom is the chat an admin meant: a post forwarded from it, a number, or
// an @username the bot can look up.
func (b *Bot) chatFrom(ctx context.Context, m *tg.Message, text string) (int64, bool) {
	if m != nil && m.ForwardFromChat != nil && m.ForwardFromChat.ID != 0 {
		return m.ForwardFromChat.ID, true
	}
	if id, err := strconv.ParseInt(adminLatinDigits(text), 10, 64); err == nil && id != 0 {
		return id, true
	}
	if lk, ok := b.chatLooker(); ok && strings.HasPrefix(text, "@") {
		if ch, err := lk.GetChat(ctx, text); err == nil && ch.ID != 0 {
			return ch.ID, true
		}
	}
	return 0, false
}

// ── callbacks ──────────────────────────────────────────────────────────────

func seCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	if !c.IsAdmin {
		return CallbackAnswer{}
	}
	p := strings.Split(c.Arg, ":")
	need := admin.ManageSettings
	if p[0] == "bk" || p[0] == "b" || p[0] == "bg" {
		need = admin.ManageCodes
	}
	if !c.Admin.Can(need) {
		return CallbackAnswer{}
	}
	show := func(s ui.Screen) { b.Render(ctx, c.Chat, c.MessageID, s) }
	arg := func(i int) string {
		if i < len(p) {
			return p[i]
		}
		return ""
	}
	ask := func(in Input, back string, data map[string]string) {
		b.AskInput(ctx, in, c.Chat, c.User, c.MessageID, back, data)
	}
	switch p[0] {
	case "h":
		show(b.settingsHub(ctx, c.Admin))
	case "dl":
		show(b.deliveryScreen(ctx, ""))
	case "t":
		return b.toggleDelivery(ctx, c, arg(1))
	case "p":
		if arg(1) == "ad" {
			show(b.autodelPicker(ctx))
		}
	case "s":
		if arg(1) == "ad" {
			n, ok := autoDeleteCallbackSeconds(arg(2))
			if !ok {
				return CallbackAnswer{}
			}
			if msg := b.editDelivery(ctx, func(s *code.DeliverySettings) { s.DefaultAutoDeleteSeconds = n }); msg != "" {
				return CallbackAnswer{Text: plainText(msg), Alert: true}
			}
			show(b.deliveryScreen(ctx, ""))
			return CallbackAnswer{Text: "✅ ذخیره شد."}
		}
	case "wr":
		if msg := b.editDelivery(ctx, func(s *code.DeliverySettings) { s.WarnText = "" }); msg != "" {
			return CallbackAnswer{Text: plainText(msg), Alert: true}
		}
		show(b.deliveryScreen(ctx, ""))
		return CallbackAnswer{Text: "✅ متن پیش‌فرض برگشت."}
	case "i":
		switch arg(1) {
		case "ad":
			ask(inDefaultAutodel, "se:dl", nil)
		case "wt":
			ask(inWarnText, "se:dl", nil)
		case "sg":
			ask(inSignature, "se:sg", nil)
		case "st":
			ask(inStorage, "se:st", nil)
		case "cap":
			ask(inUploadCap, "se:up", nil)
		case "mb":
			ask(inUploadMB, "se:up", nil)
		case "px":
			ask(inPrefix, "se:up", nil)
		case "of":
			ask(inOffered, "se:sp", nil)
		case "pva":
			ask(inPreviewAdd, "se:pv", nil)
		}
	case "sg":
		return b.signatureAction(ctx, c, arg(1))
	case "st":
		return b.storageAction(ctx, c, arg(1))
	case "up":
		if arg(1) == "t" {
			if msg := b.editUploads(ctx, c.User, func(s *upload.Settings) { s.On = !s.On }); msg != "" {
				return CallbackAnswer{Text: plainText(msg), Alert: true}
			}
			show(b.uploadsScreen(ctx, c.Admin, ""))
			return CallbackAnswer{Text: "✅ ذخیره شد."}
		}
		show(b.uploadsScreen(ctx, c.Admin, ""))
	case "sp":
		show(b.slotsScreen(ctx))
	case "so":
		n, err := strconv.Atoi(arg(1))
		if err != nil {
			return CallbackAnswer{}
		}
		if msg := b.setOffered(ctx, n); msg != "" {
			return CallbackAnswer{Text: plainText(msg), Alert: true}
		}
		show(b.slotsScreen(ctx))
		return CallbackAnswer{Text: "✅ ذخیره شد."}
	case "bk":
		show(b.bulkScreen(c.Admin))
	case "b":
		return b.bulkChoose(ctx, c, arg(1))
	case "bg":
		return b.bulkAsk(ctx, c, arg(1), arg(2))
	case "ps":
		show(ui.ConfirmDanger("⏸", "خاموش‌کردن ربات",
			"کاربران پیام «ربات موقتاً خاموش است» می‌گیرند؛ ادمین‌ها کار می‌کنند.",
			"هر وقت خواستید دوباره روشنش کنید.", "⏸ بله، خاموش شود", "se:psy", "se:h"))
	case "psy", "pr":
		v := "1"
		if p[0] == "pr" {
			v = "0"
		}
		if err := b.store.SetSetting(ctx, SettingPaused, v); err != nil {
			return CallbackAnswer{Text: "کاری انجام نشد. کمی بعد دوباره امتحان کنید.", Alert: true}
		}
		show(b.settingsHub(ctx, c.Admin))
		if v == "1" {
			return CallbackAnswer{Text: "⏸ ربات برای کاربران خاموش شد."}
		}
		return CallbackAnswer{Text: "▶️ ربات روشن شد."}
	case "pv":
		show(b.previewScreen(ctx, ""))
	case "pvr":
		if id, err := strconv.ParseInt(arg(1), 10, 64); err == nil {
			show(ui.ConfirmDanger("🗑", "حذف کانال پیش‌نمایش", "کانال "+ui.Code(arg(1))+" از فهرست پیش‌نمایش برداشته می‌شود.",
				"خودِ کانال چیزی از دست نمی‌دهد.", "🗑 بله، حذف شود", ui.D("se", "pvy", strconv.FormatInt(id, 10)), "se:pv"))
		}
	case "pvy":
		ps, ok := storeAs[previewStore](b)
		id, err := strconv.ParseInt(arg(1), 10, 64)
		if !ok || err != nil {
			return CallbackAnswer{}
		}
		if err := ps.RemovePreviewChat(ctx, id); err != nil && !errors.Is(err, store.ErrNotFound) {
			return CallbackAnswer{Text: "کاری انجام نشد. کمی بعد دوباره امتحان کنید.", Alert: true}
		}
		show(b.previewScreen(ctx, ""))
		return CallbackAnswer{Text: "🗑 حذف شد."}
	}
	return CallbackAnswer{}
}

// ── S22b hub ───────────────────────────────────────────────────────────────

func (b *Bot) isPaused(ctx context.Context) bool {
	v, _ := b.store.Setting(ctx, SettingPaused)
	return v == "1"
}

func (b *Bot) settingsHub(ctx context.Context, a admin.Admin) ui.Screen {
	paused := b.isPaused(ctx)
	botState := ui.Status(ui.DotActive, "روشن")
	if paused {
		botState = ui.Status(ui.DotStopped, "خاموش (فقط ادمین‌ها)")
	}
	storageState := ui.Status(ui.DotStopped, "خاموش")
	if b.storageChat(ctx) != 0 {
		storageState = ui.Status(ui.DotActive, "روشن")
	}
	p := ui.NewPage("⚙️", "تنظیمات").Blank().
		Line("وضعیت ربات: " + botState).
		Line("کانال ذخیره: " + storageState).
		Hint("هر مورد را باز کنید.")
	s := ui.Screen{Text: p.String()}
	s.Add(ui.Cb("✏️ متن‌ها", "tx:l:0"), ui.Cb("🔘 منوی کاربر", "tx:menu"))
	s.Add(ui.Cb("📦 ارسال و پیش‌فرض‌ها", "se:dl"), ui.Cb("✍️ امضا", "se:sg"))
	s.Add(ui.Cb("🗄 کانال ذخیره", "se:st"), ui.Cb("📤 آپلودِ کاربران", "se:up"))
	s.Add(ui.Cb("🗂 گروه‌بندی خودکار", "igs:h"))
	row := []ui.Btn{ui.Cb("🧩 دکمهٔ عضویتِ پلتفرم", "se:sp")}
	if a.Can(admin.ManageCodes) {
		row = append(row, ui.Cb("🧰 ابزارهای انبوه", "se:bk"))
	}
	s.Add(row...)
	pause := ui.Cb("⏸ خاموش‌کردن ربات", "se:ps")
	if paused {
		pause = ui.Cb("▶️ روشن‌کردن ربات", "se:pr")
	}
	s.Add(pause, ui.Cb("🔄 تازه‌سازی", "se:h"))
	s.Add(ui.Nav("a:h")...)
	return s
}

// ── S26 delivery defaults ──────────────────────────────────────────────────

// editDelivery reads the delivery settings, applies f and saves them. It
// returns an HTML refusal, or "" when it saved.
func (b *Bot) editDelivery(ctx context.Context, f func(*code.DeliverySettings)) string {
	ss, ok := storeAs[deliverySettingsStore](b)
	if !ok {
		return "این بخش در این ربات فعال نیست."
	}
	s, err := ss.DeliverySettings(ctx)
	if err != nil {
		return "کاری انجام نشد. کمی بعد دوباره امتحان کنید."
	}
	f(&s)
	if err := ss.SaveDeliverySettings(ctx, s); err != nil {
		if errors.Is(err, store.ErrInvalid) {
			return html.EscapeString(strings.TrimSuffix(err.Error(), ": "+store.ErrInvalid.Error()))
		}
		b.log.Error("save delivery settings", "err", err)
		return "کاری انجام نشد. کمی بعد دوباره امتحان کنید."
	}
	b.words.Forget()
	return ""
}

func (b *Bot) deliveryScreen(ctx context.Context, okLine string) ui.Screen {
	d, ok := b.deliverySettings(ctx)
	if !ok {
		return failScreen("se:h")
	}
	p := ui.NewPage("📦", "ارسال و پیش‌فرض‌ها").Blank()
	if okLine != "" {
		p.Text("✅ " + okLine).Blank()
	}
	p.Text("برای کدهای تازه (روی کدهای موجود اثری ندارد):").
		Text("قفل فوروارد: " + adminOnOff(d.DefaultProtect) + " · حذف خودکار: " + ui.Seconds(d.DefaultAutoDeleteSeconds)).
		Text("حذف لینک و @ از کپشن: " + adminOnOff(d.RemoveLinks)).
		Text("هشدار پیش از حذف: " + adminOnOff(!d.WarnOff))
	s := ui.Screen{Text: p.String()}
	s.Add(ui.Toggle("🛡", "قفل فوروارد", d.DefaultProtect, "se:t:pr"), ui.Value("⏱", "حذف خودکار", ui.Seconds(d.DefaultAutoDeleteSeconds), "se:p:ad"))
	s.Add(ui.Toggle("🔗", "حذف لینک از کپشن", d.RemoveLinks, "se:t:rl"), ui.Toggle("⚠️", "هشدار حذف", !d.WarnOff, "se:t:wn"))
	s.Add(ui.Toggle("📌", "نگه‌داشتن هشدار", d.WarnKeep, "se:t:wk"), ui.Cb("✏️ متن هشدار", "se:i:wt"))
	row := []ui.Btn{}
	if d.WarnText != "" {
		row = append(row, ui.Cb("↩️ متن پیش‌فرض هشدار", "se:wr"))
	}
	row = append(row, ui.Cb("👁 کانال‌های پیش‌نمایش", "se:pv"))
	s.Add(row...)
	s.Add(ui.Nav("se:h")...)
	return s
}

func adminOnOff(v bool) string {
	if v {
		return ui.TextOn
	}
	return ui.TextOff
}

func (b *Bot) toggleDelivery(ctx context.Context, c CallbackCtx, which string) CallbackAnswer {
	var f func(*code.DeliverySettings)
	switch which {
	case "pr":
		f = func(s *code.DeliverySettings) { s.DefaultProtect = !s.DefaultProtect }
	case "rl":
		f = func(s *code.DeliverySettings) { s.RemoveLinks = !s.RemoveLinks }
	case "wn":
		f = func(s *code.DeliverySettings) { s.WarnOff = !s.WarnOff }
	case "wk":
		f = func(s *code.DeliverySettings) { s.WarnKeep = !s.WarnKeep }
	default:
		return CallbackAnswer{}
	}
	if msg := b.editDelivery(ctx, f); msg != "" {
		return CallbackAnswer{Text: plainText(msg), Alert: true}
	}
	b.Render(ctx, c.Chat, c.MessageID, b.deliveryScreen(ctx, ""))
	return CallbackAnswer{Text: "✅ ذخیره شد."}
}

func (b *Bot) autodelPicker(ctx context.Context) ui.Screen {
	d, _ := b.deliverySettings(ctx)
	cur := d.DefaultAutoDeleteSeconds
	p := ui.NewPage("⏱", "حذف خودکارِ کدهای تازه").Blank().
		Text("بعد از دریافت، فایل‌ها از چتِ کاربر پاک می‌شوند. الان: " + ui.Seconds(cur) + ".").
		Hint("روی کدهای موجود اثری ندارد.")
	s := ui.Screen{Text: p.String()}
	var chips []ui.Btn
	for _, m := range autoDeletePresets {
		chips = append(chips, ui.Chip(ui.Seconds(m), cur == m, ui.D("se", "s", "ad", strconv.Itoa(m)+"s")))
	}
	s.AddRows(ui.ChipRows(3, chips...)...)
	s.Add(ui.Cb("✏️ مقدار دلخواه", "se:i:ad"))
	s.Add(ui.Nav("se:dl")...)
	return s
}

// ── signature ──────────────────────────────────────────────────────────────

func (b *Bot) signatureScreen(ctx context.Context, okLine string) ui.Screen {
	d, ok := b.deliverySettings(ctx)
	if !ok {
		return failScreen("se:h")
	}
	p := ui.NewPage("✍️", "امضا").Blank()
	if okLine != "" {
		p.Text("✅ " + okLine).Blank()
	}
	p.Text("امضا به انتهای کپشنِ هر ارسال اضافه می‌شود.").Text("وضعیت: " + adminOnOff(d.SignatureOn))
	if d.Signature != "" {
		p.Line("متن: " + ui.Code(d.Signature))
	} else {
		p.Text("متن: ندارد")
	}
	s := ui.Screen{Text: p.String()}
	s.Add(ui.Toggle("✍️", "امضا", d.SignatureOn, "se:sg:t"), ui.Cb("✏️ متن امضا", "se:i:sg"))
	if d.Signature != "" {
		s.Add(ui.Cb("🗑 پاک کردن امضا", "se:sg:c"))
	}
	s.Add(ui.Nav("se:h")...)
	return s
}

func (b *Bot) signatureAction(ctx context.Context, c CallbackCtx, what string) CallbackAnswer {
	var f func(*code.DeliverySettings)
	switch what {
	case "":
		b.Render(ctx, c.Chat, c.MessageID, b.signatureScreen(ctx, ""))
		return CallbackAnswer{}
	case "t":
		f = func(s *code.DeliverySettings) { s.SignatureOn = !s.SignatureOn }
	case "c":
		f = func(s *code.DeliverySettings) { s.Signature, s.SignatureOn = "", false }
	default:
		return CallbackAnswer{}
	}
	if msg := b.editDelivery(ctx, f); msg != "" {
		return CallbackAnswer{Text: plainText(msg), Alert: true}
	}
	b.Render(ctx, c.Chat, c.MessageID, b.signatureScreen(ctx, ""))
	return CallbackAnswer{Text: "✅ ذخیره شد."}
}

// ── S25 storage channel ────────────────────────────────────────────────────

func (b *Bot) storageScreen(ctx context.Context, okLine string) ui.Screen {
	ss, ok := storeAs[storageStore](b)
	if !ok {
		return failScreen("se:h")
	}
	chat, err := ss.StorageChat(ctx)
	if err != nil {
		return failScreen("se:h")
	}
	p := ui.NewPage("🗄", "کانال ذخیره").Blank()
	if okLine != "" {
		p.Line("✅ " + okLine).Blank()
	}
	s := ui.Screen{}
	if chat == 0 {
		p.Line("وضعیت: " + ui.Status(ui.DotStopped, "خاموش")).
			Text("فایل‌ها یک نسخهٔ پشتیبان در کانالِ خصوصیِ شما هم می‌گیرند؛ با عوض‌شدنِ توکن یا بازیابی، دسترسی از دست نمی‌رود.")
		s.Text = p.String()
		s.Add(ui.Primary("🔗 تنظیم کانال", "se:i:st"))
	} else {
		p.Line("وضعیت: "+ui.Status(ui.DotActive, "روشن")).Field("کانال", ui.Code(strconv.FormatInt(chat, 10)))
		if st, err := ss.StorageStats(ctx, b.fingerprint, chat); err == nil {
			p.Text(fmt.Sprintf("فایل‌ها: %s · دارای نسخهٔ ذخیره: %s · بدون نسخه: %s", ui.Int(int64(st.Items)), ui.Int(int64(st.WithCopy)), ui.Int(int64(st.WithoutCopy))))
			if st.ForeignWithoutCopy > 0 {
				p.Line(ui.Warn(ui.Int(int64(st.ForeignWithoutCopy)) + " فایل از توکن دیگری هستند و باید دوباره آپلود شوند."))
			}
			if st.OtherChat > 0 {
				p.Line(ui.Warn(ui.Int(int64(st.OtherChat)) + " فایل نسخه‌شان در کانال دیگری است."))
			}
		}
		s.Text = p.String()
		s.Add(ui.Primary("🔗 تغییر کانال", "se:i:st"), ui.Cb("🔄 همگام‌سازی قبلی‌ها", "se:st:sy"))
		s.Add(ui.Cb("⏸ خاموش‌کردن", "se:st:off"))
	}
	s.Add(ui.Nav("se:h")...)
	return s
}

func (b *Bot) storageAction(ctx context.Context, c CallbackCtx, what string) CallbackAnswer {
	ss, ok := storeAs[storageStore](b)
	if !ok {
		return CallbackAnswer{}
	}
	show := func(s ui.Screen) { b.Render(ctx, c.Chat, c.MessageID, s) }
	switch what {
	case "":
		show(b.storageScreen(ctx, ""))
	case "sy":
		_ = b.tg.AnswerCallbackQuery(ctx, c.Query.ID, "در حال همگام‌سازی…", false)
		out := b.storageSync(ctx, ss)
		show(b.storageScreen(ctx, ""))
		b.reply(ctx, c.Chat, 0, out, nil)
	case "off":
		show(ui.ConfirmDanger("🗄", "خاموش‌کردن کانال ذخیره",
			"فایل‌های جدید دیگر کپی نمی‌شوند. ارجاع‌های قبلی حذف نمی‌شوند اما تا روشن‌شدن دوباره استفاده نمی‌شوند.",
			"هر وقت خواستید دوباره روشنش کنید.", "⏸ بله، خاموش شود", "se:st:offy", "se:st"))
	case "offy":
		if err := ss.SetStorageChat(ctx, 0); err != nil {
			b.log.Error("storage off", "err", err)
			return CallbackAnswer{Text: "کاری انجام نشد. کمی بعد دوباره امتحان کنید.", Alert: true}
		}
		show(b.storageScreen(ctx, ""))
		return CallbackAnswer{Text: "⏸ کانال ذخیره خاموش شد."}
	}
	return CallbackAnswer{}
}

// ── uploads from users + the code prefix ───────────────────────────────────

type uploadSettingsStore interface {
	UploadSettings(ctx context.Context) (upload.Settings, error)
	SaveUploadSettings(ctx context.Context, v upload.Settings, by int64) error
}

func (b *Bot) editUploads(ctx context.Context, by int64, f func(*upload.Settings)) string {
	us, ok := storeAs[uploadSettingsStore](b)
	if !ok {
		return "آپلود کاربران در این ربات فعال نیست."
	}
	s, err := us.UploadSettings(ctx)
	if err != nil {
		return "کاری انجام نشد. کمی بعد دوباره امتحان کنید."
	}
	f(&s)
	if err := s.Validate(); err != nil {
		return "مقدار خارج از بازهٔ مجاز است."
	}
	if err := us.SaveUploadSettings(ctx, s, by); err != nil {
		b.log.Warn("save upload settings", "err", err)
		return "کاری انجام نشد. کمی بعد دوباره امتحان کنید."
	}
	return ""
}

func (b *Bot) uploadsScreen(ctx context.Context, a admin.Admin, okLine string) ui.Screen {
	prefix, _ := b.store.Setting(ctx, SettingCodePrefix)
	back := "se:h"
	if !a.Can(admin.ManageSettings) {
		back = "a:h"
	}
	p := ui.NewPage("📤", "آپلودِ کاربران").Blank()
	if okLine != "" {
		p.Text("✅ " + okLine).Blank()
	}
	us, have := storeAs[uploadSettingsStore](b)
	s := ui.Screen{}
	var rows [][]ui.Btn
	if have && a.Can(admin.ManageSettings) {
		cur, err := us.UploadSettings(ctx)
		if err != nil {
			return failScreen(back)
		}
		p.Text("وضعیت: " + adminOnOff(cur.On)).
			Text(fmt.Sprintf("روزانه: %s فایل · حجم: %s مگابایت", ui.Int(int64(cur.DailyCap)), ui.Int(int64(cur.MaxMB))))
		rows = append(rows,
			[]ui.Btn{ui.Toggle("📤", "آپلود کاربران", cur.On, "se:up:t")},
			[]ui.Btn{ui.Value("🔢", "سقف روزانه", strconv.Itoa(cur.DailyCap), "se:i:cap"), ui.Value("📦", "حجم", strconv.Itoa(cur.MaxMB), "se:i:mb")})
	}
	if prefix == "" {
		p.Text("پیشوند کدهای تصادفی: ندارد")
	} else {
		p.Line("پیشوند کدهای تصادفی: " + ui.Code(prefix))
	}
	label := "ندارد"
	if prefix != "" {
		label = "تنظیم‌شده"
	}
	rows = append(rows, []ui.Btn{ui.Value("✏️", "پیشوند کدها", label, "se:i:px")})
	s.Text = p.String()
	s.AddRows(rows...)
	s.Add(ui.Nav(back)...)
	return s
}

// ── platform slots ─────────────────────────────────────────────────────────

// setOffered is /offer n: the number goes to the ads service and is kept in
// settings. It returns an HTML refusal, or "".
func (b *Bot) setOffered(ctx context.Context, n int) string {
	if err := b.sponsored.SetOffered(n); err != nil {
		return "عددی بین 0 و 10 بنویسید."
	}
	if err := b.store.SetSetting(ctx, "ads.offered_slots", strconv.Itoa(n)); err != nil {
		return "کاری انجام نشد. کمی بعد دوباره امتحان کنید."
	}
	return ""
}

func (b *Bot) slotsScreen(ctx context.Context) ui.Screen {
	offered := b.sponsored.Offered()
	p := ui.NewPage("🧩", "دکمهٔ عضویتِ پلتفرم").Blank().
		Text("پلتفرم می‌تواند در ربات شما دکمهٔ عضویتِ کانالِ دیگری را نشان دهد و بابتش به شما پول بدهد.").
		Text("جایگاه‌های پیشنهادی برای فروش: " + ui.Int(int64(offered)))
	sold := b.sponsored.Sold()
	if len(sold) == 0 {
		p.Text("در حال حاضر هیچ جایگاهی فروخته نشده.")
	} else {
		p.Text("در حال درآمدزایی:")
		for i, sl := range sold {
			if i == 4 {
				break
			}
			p.Line("• " + ui.Esc(sl.Title))
		}
	}
	s := ui.Screen{Text: p.String()}
	var chips []ui.Btn
	for _, n := range []int{0, 1, 2, 3} {
		chips = append(chips, ui.Chip(strconv.Itoa(n), offered == n, ui.D("se", "so", strconv.Itoa(n))))
	}
	s.AddRows(ui.ChipRows(3, chips...)...)
	s.Add(ui.Cb("✏️ عدد دلخواه", "se:i:of"))
	s.Add(ui.Nav("se:h")...)
	return s
}

// ── bulk tools ─────────────────────────────────────────────────────────────

func (b *Bot) bulkScreen(a admin.Admin) ui.Screen {
	back := "se:h"
	if !a.Can(admin.ManageSettings) {
		back = "a:h"
	}
	p := ui.NewPage("🧰", "ابزارهای انبوه").Blank().
		Text("کاری را یک‌باره روی همهٔ کدها انجام می‌دهد.").
		Hint("هر کدام عبارتِ تأیید می‌خواهد.")
	s := ui.Screen{Text: p.String()}
	s.Add(ui.Cb("🛡 محافظتِ همهٔ کدها", "se:b:pr"), ui.Cb("⏱ حذف خودکارِ همه", "se:b:ad"))
	row := []ui.Btn{}
	if a.Can(admin.ManageUsers) {
		row = append(row, ui.Cb("🔄 صفرکردنِ دریافتِ همه", "se:b:rd"))
	}
	row = append(row, ui.Danger("🗑 حذفِ همهٔ کدها", "se:b:da"))
	s.Add(row...)
	s.Add(ui.Nav(back)...)
	return s
}

func bulkWhat(a bulk.Action, arg string) string {
	switch a {
	case bulk.Protect:
		if arg == "1" {
			return "قفل فوروارد روشن"
		}
		return "قفل فوروارد خاموش"
	case bulk.AutoDelete:
		n, _ := autoDeleteCallbackSeconds(arg)
		if n == 0 {
			return "حذف خودکار خاموش"
		}
		return "حذف خودکار بعد از " + ui.Seconds(n)
	case bulk.DeleteAll:
		return "حذف همهٔ کدها برای همیشه"
	case bulk.ResetDownload:
		return "دریافت‌های همهٔ کاربران صفر شود"
	}
	return ""
}

// bulkChoose shows the choice a tool needs (on or off, how long) or goes
// straight to the phrase for the tools that need none.
func (b *Bot) bulkChoose(ctx context.Context, c CallbackCtx, which string) CallbackAnswer {
	show := func(s ui.Screen) { b.Render(ctx, c.Chat, c.MessageID, s) }
	switch which {
	case "pr":
		p := ui.NewPage("🛡", "محافظتِ همهٔ کدها").Blank().Text("قفل فوروارد و ذخیره روی همهٔ کدهای موجود:")
		s := ui.Screen{Text: p.String()}
		s.Add(ui.Cb("روشن شود", ui.D("se", "bg", "pr", "1")), ui.Cb("خاموش شود", ui.D("se", "bg", "pr", "0")))
		s.Add(ui.Nav("se:bk")...)
		show(s)
	case "ad":
		p := ui.NewPage("⏱", "حذف خودکارِ همه").Blank().Text("فایل‌های همهٔ کدهای موجود بعد از دریافت پاک شوند:")
		s := ui.Screen{Text: p.String()}
		var chips []ui.Btn
		for _, m := range autoDeletePresets {
			chips = append(chips, ui.Chip(ui.Seconds(m), false, ui.D("se", "bg", "ad", strconv.Itoa(m)+"s")))
		}
		s.AddRows(ui.ChipRows(3, chips...)...)
		s.Add(ui.Nav("se:bk")...)
		show(s)
	case "rd":
		if !c.Admin.Can(admin.ManageUsers) {
			return CallbackAnswer{}
		}
		return b.bulkAsk(ctx, c, "rd", "0")
	case "da":
		return b.bulkAsk(ctx, c, "da", "0")
	}
	return CallbackAnswer{}
}

// bulkAsk turns a choice into the phrase prompt: the prompt shows how many rows
// it will touch and the exact words to type.
func (b *Bot) bulkAsk(ctx context.Context, c CallbackCtx, which, arg string) CallbackAnswer {
	act := map[string]bulk.Action{"pr": bulk.Protect, "ad": bulk.AutoDelete, "da": bulk.DeleteAll, "rd": bulk.ResetDownload}[which]
	if act == "" {
		return CallbackAnswer{}
	}
	if act == bulk.ResetDownload && !c.Admin.Can(admin.ManageUsers) {
		return CallbackAnswer{}
	}
	if act == bulk.AutoDelete {
		seconds, ok := autoDeleteCallbackSeconds(arg)
		if !ok {
			return CallbackAnswer{}
		}
		arg = strconv.Itoa(seconds) + "s"
	}
	ds, ok := b.disc()
	if !ok {
		return CallbackAnswer{}
	}
	n, err := b.bulkCount(ctx, ds, act)
	if err != nil {
		return CallbackAnswer{Text: "کاری انجام نشد. کمی بعد دوباره امتحان کنید.", Alert: true}
	}
	if n == 0 {
		return CallbackAnswer{Text: "چیزی برای تغییر نیست.", Alert: true}
	}
	b.AskInput(ctx, inBulk, c.Chat, c.User, c.MessageID, "se:bk", map[string]string{
		"act": string(act), "arg": arg, "n": strconv.Itoa(n), "phrase": bulk.Phrase(act, n),
	})
	return CallbackAnswer{}
}

// ── preview channels ───────────────────────────────────────────────────────

func (b *Bot) previewScreen(ctx context.Context, okLine string) ui.Screen {
	ps, ok := storeAs[previewStore](b)
	if !ok {
		return failScreen("se:dl")
	}
	chats, err := ps.PreviewChats(ctx)
	if err != nil {
		return failScreen("se:dl")
	}
	p := ui.NewPage("👁", "کانال‌های پیش‌نمایش").Blank()
	if okLine != "" {
		p.Text("✅ " + okLine).Blank()
	}
	if len(chats) == 0 {
		p.Text("کانالی ثبت نشده. پیش‌نمایشِ هر کد را می‌توانید در این کانال‌ها ببینید.")
	} else {
		for i, ch := range chats {
			title := ch.Title
			if title == "" {
				title = "بدون نام"
			}
			p.Line(fmt.Sprintf("%s. %s · %s", strconv.Itoa(i+1), ui.Esc(title), ui.Code(strconv.FormatInt(ch.ChatID, 10))))
		}
		p.Hint("برای حذف، شمارهٔ کانال را بزنید.")
	}
	s := ui.Screen{Text: p.String()}
	s.Add(ui.Primary("➕ افزودن کانال", "se:i:pva"))
	s.AddRows(ui.NumberChips(len(chats), func(i int) string { return ui.D("se", "pvr", strconv.FormatInt(chats[i].ChatID, 10)) })...)
	s.Add(ui.Nav("se:dl")...)
	return s
}
