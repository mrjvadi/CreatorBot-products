package bot

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// The broadcast screens (spec S19 to S22): the hub, writing the message, the
// preview with its options, the live status, and the list of earlier ones. The
// engine (broadcast.go, broadcast_kinds.go) is unchanged; this is its face.
//
//	bc:h                       the hub
//	bc:new                     ask for the message (the next message you send)
//	bc:code                    ask for a code to send
//	bc:list / bc:st:<id>       earlier broadcasts / one of them
//	bc:pin|fw:<id>             toggle pin / copy-or-forward on the preview
//	bc:ad:<id>  bc:as:<id>:<m> auto-delete picker / choose minutes
//	bc:btn:<id> bc:bx:<id>     link button prompt / remove it
//	bc:go|no|stop|del|dely|back:<id>   the older controls, unchanged

type bcDraftStore interface {
	bcCmdStore
	UpdateBroadcastDraft(ctx context.Context, id int64, o store.BroadcastOptions) (store.Broadcast, error)
}

var (
	inBcCode = RegisterInput("bc_code", InputSpec{Perm: admin.Broadcast,
		Prompt: func(map[string]string) ui.Screen {
			return ui.PromptIcon("📦", "ارسال فایل‌های یک کد", "نامِ کد را بنویسید؛ فایل‌هایش برای همه فرستاده می‌شود.", "summer-pack", ui.InputCancel)
		},
		Handle: bcCodeInput})
	inBcButton = RegisterInput("bc_button", InputSpec{Perm: admin.Broadcast,
		Prompt: func(d map[string]string) ui.Screen {
			s := ui.PromptIcon("🔘", "دکمهٔ لینک", "عنوان و لینک را با | از هم جدا کنید.", "کانال ما|https://t.me/mychannel", ui.InputCancel)
			if d["has"] == "1" { // an existing button can be taken off
				s.Rows = append([][]ui.Btn{{ui.Cb("🗑 برداشتن دکمه", ui.D("bc", "bx", d["id"]))}}, s.Rows...)
			}
			return s
		},
		Handle: bcButtonInput})
	inBcDelay = RegisterInput("bc_delay", InputSpec{Perm: admin.Broadcast,
		Prompt: func(map[string]string) ui.Screen {
			return ui.PromptIcon("⏱", "حذف خودکار", "بعد از چند دقیقه از چتِ کاربر پاک شود؟ (1 تا 2,880)", "30", ui.InputCancel)
		},
		Handle: bcDelayInput})
)

func bcID(id int64) string { return strconv.FormatInt(id, 10) }

// ── the hub (S19) ──────────────────────────────────────────────────────────

func (b *Bot) bcHub(ctx context.Context) ui.Screen {
	users := 0
	if st, err := b.store.UserStats(ctx); err == nil {
		users = st.Reachable
	}
	p := ui.NewPage("📣", "پیام همگانی").Blank().
		Text("برای همهٔ " + ui.Int(int64(users)) + " کاربر. اول پیش‌نمایش می‌بینید، بعد ارسال می‌شود.")
	if bs, ok := storeAs[bcCmdStore](b); ok {
		if list, err := bs.Broadcasts(ctx, 1); err == nil && len(list) > 0 && !list[0].Draft() {
			l := list[0]
			p.Text("آخرین ارسال: " + ui.Relative(l.CreatedAt, b.now()) + " · " + ui.Int(int64(l.Sent)) + " رسید، " + ui.Int(int64(l.Failed)) + " ناموفق")
		}
	}
	var s ui.Screen
	s.Text = p.String()
	s.Add(ui.Cb("✍️ پیام جدید", "bc:new").Styled(ui.StylePrimary))
	s.Add(ui.Cb("📦 ارسال فایل‌های یک کد", "bc:code"), ui.Cb("🕘 ارسال‌های قبلی", "bc:list"))
	s.Add(ui.Nav("")...)
	return s
}

// bcAskMessage is S20: the next message the admin sends is the broadcast.
func (b *Bot) bcAskMessage(ctx context.Context, c CallbackCtx, bs bcDraftStore) {
	draft, err := b.store.CreateBroadcast(ctx, store.Broadcast{Kind: store.KindCopy, Status: store.BroadcastAwaiting, CreatedBy: c.User})
	if err != nil {
		b.Render(ctx, c.Chat, c.MessageID, ui.Screen{Text: ui.Warn("الان نشد. کمی بعد دوباره امتحان کنید.")})
		return
	}
	p := ui.NewPage("✍️", "پیام همگانی").Blank().
		Text("پیامتان را همین‌جا بفرستید: متن، عکس، ویدیو یا هر پیامی.").
		Text("همان‌طور که هست برای کاربران کپی می‌شود.")
	s := p.Screen([]ui.Btn{ui.Cb(ui.TextCancel, ui.D("bc", "no", bcID(draft.ID)))})
	if id := b.Render(ctx, c.Chat, c.MessageID, s); id != 0 {
		_ = bs.SetBroadcastNotify(ctx, draft.ID, c.Chat, id) // the preview takes this message's place
	}
}

// ── the preview (S21) ──────────────────────────────────────────────────────

func (b *Bot) bcPreviewScreen(ctx context.Context, bc store.Broadcast) ui.Screen {
	users := 0
	if st, err := b.store.UserStats(ctx); err == nil {
		users = st.Reachable
	}
	pin, del := "خاموش", "ندارد"
	if bc.Pin {
		pin = "روشن"
	}
	if bc.AutoDeleteAfter > 0 {
		del = ui.Minutes(int(bc.AutoDeleteAfter / time.Minute))
	}
	p := ui.NewPage("📣", "آمادهٔ ارسال").Blank().
		Text("برای " + ui.Int(int64(users)) + " کاربر · نوع: " + bcKindName(bc.Kind) + " پیام")
	if bc.Kind == store.KindCode && bc.CodeSlug != "" {
		p.Field("کد", ui.Code(bc.CodeSlug))
	} else if s := bcShort(bc); s != "" {
		p.Field("پیام", "«"+ui.Esc(s)+"»")
	}
	p.Text("سنجاق در چت کاربر: " + pin).Text("حذف خودکار: " + del)
	if bc.ButtonURL != "" {
		p.FieldText("دکمه", bc.ButtonTitle)
	}
	p.Hint("این کار برگشت‌پذیر نیست؛ می‌توانید ارسال را متوقف کنید ولی پیام‌های رفته می‌مانند.")
	id := bcID(bc.ID)
	var s ui.Screen
	s.Text = p.String()
	s.Add(ui.Toggle("📌", "سنجاق", bc.Pin, ui.D("bc", "pin", id)), ui.Value("⏱", "حذف خودکار", del, ui.D("bc", "ad", id)))
	switch bc.Kind {
	case store.KindCopy:
		btn := ui.Cb("🔘 افزودن دکمه", ui.D("bc", "btn", id))
		if bc.ButtonURL != "" {
			btn = ui.Cb("🔘 دکمه: "+bc.ButtonTitle, ui.D("bc", "btn", id))
		}
		s.Add(btn, ui.Cb("🔁 فوروارد به‌جای کپی", ui.D("bc", "fw", id)))
	case store.KindForward:
		s.Add(ui.Cb("🔁 کپی به‌جای فوروارد", ui.D("bc", "fw", id)))
	}
	s.Add(ui.Success("✅ ارسال برای همه", ui.D("bc", "go", id)), ui.Cb(ui.TextNo, ui.D("bc", "no", id)))
	return s
}

// askBroadcastConfirm shows the preview of a ready draft as a new message; that
// message becomes the broadcast's live status. A prompt the draft was asked
// from is removed.
func (b *Bot) askBroadcastConfirm(ctx context.Context, chat int64, bc store.Broadcast) {
	if bc.NotifyChat == chat && bc.NotifyMessage != 0 {
		_ = b.tg.DeleteMessage(ctx, chat, bc.NotifyMessage)
	}
	id := b.Render(ctx, chat, 0, b.bcPreviewScreen(ctx, bc))
	if id == 0 {
		return
	}
	if rs, ok := b.bcRun(); ok {
		_ = rs.SetBroadcastNotify(ctx, bc.ID, chat, id)
	}
}

func (b *Bot) bcUpdate(ctx context.Context, c CallbackCtx, bs bcDraftStore, id int64, o store.BroadcastOptions) (store.Broadcast, bool) {
	bc, err := bs.UpdateBroadcastDraft(ctx, id, o)
	if err != nil {
		return store.Broadcast{}, false
	}
	return bc, true
}

// ── the live status (S22) ──────────────────────────────────────────────────

func (b *Bot) bcStatusScreen(bc store.Broadcast) ui.Screen {
	title := map[string]string{
		store.BroadcastQueued: "در صف ارسال", store.BroadcastRunning: "در حال ارسال", store.BroadcastDone: "ارسال تمام شد",
		store.BroadcastFailed: "ارسال ناموفق", store.BroadcastCancelled: "ارسال متوقف شد",
		store.BroadcastReady: "آمادهٔ ارسال", store.BroadcastAwaiting: "منتظر پیام شما", store.BroadcastPaused: "ارسال متوقف موقت",
	}[bc.Status]
	if title == "" {
		title = "پیام همگانی"
	}
	p := ui.NewPage("📣", title).Blank()
	if bc.Total > 0 || bc.Sent > 0 {
		line := ui.Int(int64(bc.Sent)) + " از " + ui.Int(int64(bc.Total))
		if bc.Failed > 0 {
			line += " · " + ui.Int(int64(bc.Failed)) + " ناموفق"
		}
		if bc.Blocked > 0 {
			line += " · " + ui.Int(int64(bc.Blocked)) + " مسدودکننده"
		}
		p.Text(line)
	}
	if !bc.StartedAt.IsZero() {
		p.Text("شروع: " + ui.Relative(bc.StartedAt, b.now()))
	}
	if bc.Status == store.BroadcastRunning && !bc.LimitedUntil.IsZero() && bc.LimitedUntil.After(time.Now()) {
		p.Text("تلگرام فشار را محدود کرده؛ ارسال کمی صبر می‌کند.")
	}
	if bc.LastError != "" && bc.Status == store.BroadcastFailed {
		p.Line(ui.Warn(ui.Esc(bcErrorFa(bc.LastError)) + "."))
	}
	if bc.LastError != "" && bc.Status == store.BroadcastPaused {
		p.Line(ui.Warn(ui.Esc(bcErrorFa(bc.LastError)) + "."))
	}
	if !bc.DeleteRequestedAt.IsZero() || bc.Deleted > 0 {
		p.Text("حذف از چت کاربران: " + ui.Int(int64(bc.Deleted)) + " از " + ui.Int(int64(bc.Messages)))
	}
	id := bcID(bc.ID)
	var s ui.Screen
	s.Text = p.String()
	switch {
	case bc.Open():
		s.Add(ui.Cb("مکث موقت", ui.D("bc", "hold", id)))
		s.Add(ui.Danger("⏸ توقف ارسال", ui.D("bc", "stop", id)))
		return s // a progress screen: its own action is the last row
	case bc.Status == store.BroadcastPaused:
		s.Add(ui.Cb("▶️ ادامهٔ ارسال", ui.D("bc", "cont", id)).Styled(ui.StylePrimary), ui.Danger("⏸ توقف ارسال", ui.D("bc", "stop", id)))
	case !bc.Draft() && bc.Messages > bc.Deleted:
		s.Add(ui.Cb("🗑 حذف پیام‌ها از چتِ کاربران", ui.D("bc", "del", id)))
	}
	s.Add(ui.Nav("bc:h")...)
	return s
}

// notifyBroadcast edits the broadcast's status message in Telegram, if it has
// one. Best effort: a failed edit (unchanged text, deleted chat) costs nothing.
func (b *Bot) notifyBroadcast(ctx context.Context, bc store.Broadcast) {
	if bc.NotifyChat == 0 || bc.NotifyMessage == 0 || ctx.Err() != nil {
		return
	}
	s := b.bcStatusScreen(bc)
	if err := b.tg.EditMessageText(ctx, bc.NotifyChat, bc.NotifyMessage, s.Text, s.Markup()); err != nil {
		var apiErr *tg.APIError
		if errors.As(err, &apiErr) && apiErr.IsTooManyRequests() {
			b.limited(ctx, apiErr.RetryAfter)
		}
	}
}

// ── earlier broadcasts ─────────────────────────────────────────────────────

func (b *Bot) bcList(ctx context.Context, bs bcCmdStore) ui.Screen {
	list, err := bs.Broadcasts(ctx, 8)
	var sent []store.Broadcast
	for _, x := range list {
		if !x.Draft() {
			sent = append(sent, x)
		}
	}
	if err != nil || len(sent) == 0 {
		return ui.NewPage("🕘", "ارسال‌های قبلی").Blank().Text("هنوز پیام همگانی‌ای نفرستاده‌اید.").
			Screen([]ui.Btn{ui.Cb("✍️ پیام جدید", "bc:new").Styled(ui.StylePrimary)}, ui.Nav("bc:h"))
	}
	p := ui.NewPage("🕘", "ارسال‌های قبلی").Blank()
	for i, x := range sent {
		p.Line(strconv.Itoa(i+1) + ". " + ui.Esc(bcKindName(x.Kind)) + " · " + ui.Esc(bcStatusName(x.Status)) + " · " + ui.Int(int64(x.Sent)) + " از " + ui.Int(int64(x.Total)))
	}
	var s ui.Screen
	s.Text = p.String()
	s.AddRows(ui.NumberChips(len(sent), func(i int) string { return ui.D("bc", "st", bcID(sent[i].ID)) })...)
	s.Add(ui.Nav("bc:h")...)
	return s
}

// ── typed inputs ───────────────────────────────────────────────────────────

func bcCodeInput(ctx context.Context, b *Bot, in InputCtx) InputResult {
	slug, err := code.ParseSlug(in.Text)
	if err != nil {
		return InputResult{Err: "نامِ کد فقط حرف انگلیسی، عدد، - و _ دارد."}
	}
	cd, err := b.store.CodeBySlug(ctx, slug)
	if err != nil {
		return InputResult{Err: "کدی با این نام پیدا نشد."}
	}
	if why := cd.BroadcastBlocker(b.fingerprint, b.now(), b.sharedArchiveEnabled(ctx)); why != "" {
		return InputResult{Err: ui.Esc(bcBlockedText(why))}
	}
	bc, err := b.store.CreateBroadcast(ctx, store.Broadcast{Kind: store.KindCode, Status: store.BroadcastReady, Text: cd.Title,
		CodeID: string(cd.ID), CreatedBy: in.User})
	if err != nil {
		return InputResult{Err: ui.Esc(bcInvalid(err))}
	}
	s := b.bcPreviewScreen(ctx, bc)
	return InputResult{Done: &s}
}

func bcButtonInput(ctx context.Context, b *Bot, in InputCtx) InputResult {
	title, url, ok := strings.Cut(in.Text, "|")
	title, url = strings.TrimSpace(title), strings.TrimSpace(url)
	if !ok || title == "" || len([]rune(title)) > 64 {
		return InputResult{Err: "عنوان و لینک را با | از هم جدا کنید؛ مثلاً کانال ما|https://t.me/mychannel."}
	}
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "tg://") {
		return InputResult{Err: "لینک باید با https:// یا tg:// شروع شود."}
	}
	bs, ok := storeAs[bcDraftStore](b)
	id := atoi64(in.Data["id"])
	if !ok {
		return InputResult{Err: "الان نشد."}
	}
	bc, err := bs.UpdateBroadcastDraft(ctx, id, store.BroadcastOptions{ButtonTitle: &title, ButtonURL: &url})
	if err != nil {
		s := bcGone()
		return InputResult{Done: &s}
	}
	s := b.bcPreviewScreen(ctx, bc)
	return InputResult{Done: &s}
}

func bcDelayInput(ctx context.Context, b *Bot, in InputCtx) InputResult {
	n, err := strconv.Atoi(enDigits(in.Text))
	if err != nil || n < 1 || n > 2880 {
		return InputResult{Err: "یک عدد بین 1 تا 2,880 بنویسید؛ مثلاً 30."}
	}
	bs, ok := storeAs[bcDraftStore](b)
	if !ok {
		return InputResult{Err: "الان نشد."}
	}
	d := time.Duration(n) * time.Minute
	bc, err := bs.UpdateBroadcastDraft(ctx, atoi64(in.Data["id"]), store.BroadcastOptions{AutoDeleteAfter: &d})
	if err != nil {
		s := bcGone()
		return InputResult{Done: &s}
	}
	s := b.bcPreviewScreen(ctx, bc)
	return InputResult{Done: &s}
}

func bcGone() ui.Screen {
	return ui.NewPage("📣", "پیام همگانی").Blank().Line(ui.Warn("این پیش‌نویس دیگر باز نیست. از اول شروع کنید.")).Screen([]ui.Btn{ui.Cb("✍️ پیام جدید", "bc:new")}, ui.Nav(""))
}

// ── the callbacks ──────────────────────────────────────────────────────────

func bcCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	bs, ok := storeAs[bcDraftStore](b)
	if !ok {
		return CallbackAnswer{}
	}
	p, ok := ui.Parse("bc:" + c.Arg)
	if !ok {
		return CallbackAnswer{}
	}
	show := func(s ui.Screen) { b.Render(ctx, c.Chat, c.MessageID, s) }
	id := atoi64(p.Arg(0))
	if bcStarts(p.Verb) && !b.broadcastOn(ctx) {
		return CallbackAnswer{Text: msgBroadcastOff, Alert: true}
	}
	switch p.Verb {
	case "h":
		_, _ = bs.CancelDrafts(ctx, c.User) // an unsent draft does not wait for the next message
		show(b.bcHub(ctx))
	case "new":
		b.bcAskMessage(ctx, c, bs)
	case "code":
		_, _ = bs.CancelDrafts(ctx, c.User)
		b.AskInput(ctx, inBcCode, c.Chat, c.User, c.MessageID, "bc:h", nil)
	case "list":
		show(b.bcList(ctx, bs))
	case "st":
		bc, err := bs.Broadcast(ctx, id)
		if err != nil || bc.Draft() {
			show(bcGone())
			return CallbackAnswer{}
		}
		show(b.bcStatusScreen(bc))
	case "pin", "fw", "as", "bx":
		return b.bcOption(ctx, c, bs, p)
	case "ad":
		bc, err := bs.Broadcast(ctx, id)
		if err != nil || !bc.Draft() {
			show(bcGone())
			return CallbackAnswer{}
		}
		show(bcDelayPicker(bc))
	case "ai":
		b.AskInput(ctx, inBcDelay, c.Chat, c.User, c.MessageID, ui.D("bc", "ad", bcID(id)), map[string]string{"id": bcID(id)})
	case "btn":
		bc, err := bs.Broadcast(ctx, id)
		if err != nil || !bc.Draft() {
			show(bcGone())
			return CallbackAnswer{}
		}
		has := "0"
		if bc.ButtonURL != "" {
			has = "1"
		}
		b.AskInput(ctx, inBcButton, c.Chat, c.User, c.MessageID, ui.D("bc", "back", bcID(id)), map[string]string{"id": bcID(id), "has": has})
	case "go":
		bc, err := bs.ConfirmBroadcast(ctx, id)
		if err != nil {
			return CallbackAnswer{Text: "این پیام دیگر آماده نیست.", Alert: true}
		}
		_ = bs.SetBroadcastNotify(ctx, id, c.Chat, c.MessageID)
		bc.NotifyChat, bc.NotifyMessage = c.Chat, c.MessageID
		show(b.bcStatusScreen(bc))
		return CallbackAnswer{Text: "در حال شروع…"}
	case "no":
		if err := bs.CancelBroadcast(ctx, id); err != nil {
			return CallbackAnswer{Text: "این پیام همگانی دیگر در جریان نیست.", Alert: true}
		}
		s := ui.NewPage("✅", "انصراف داده شد").Blank().Text("چیزی تغییر نکرد.").Screen([]ui.Btn{ui.Cb("📣 پیام همگانی", "bc:h")})
		s.Add(ui.Nav("")...)
		show(s)
		return CallbackAnswer{Text: "لغو شد."}
	case "stop":
		if err := bs.CancelBroadcast(ctx, id); err != nil {
			return CallbackAnswer{Text: "این پیام همگانی در جریان نیست.", Alert: true}
		}
		return CallbackAnswer{Text: "متوقف شد."}
	case "hold", "cont":
		return b.bcPauseResume(ctx, c, bs, id, p.Verb == "hold")
	case "del":
		bc, err := bs.Broadcast(ctx, id)
		if err != nil {
			return CallbackAnswer{Text: "این پیام همگانی دیگر وجود ندارد."}
		}
		show(ui.ConfirmDanger("🗑", "حذف پیام‌ها",
			"همهٔ پیام‌های ارسال‌شدهٔ این پیام همگانی از چت کاربران حذف شود؟ تلگرام فقط پیام‌های کمتر از 48 ساعت را اجازهٔ حذف می‌دهد. اگر هنوز در حال ارسال است متوقف می‌شود.",
			"", "🗑 بله، حذف شود", ui.D("bc", "dely", bcID(bc.ID)), ui.D("bc", "back", bcID(bc.ID))))
	case "dely":
		n, err := bs.RequestBroadcastDelete(ctx, id)
		if err != nil {
			return CallbackAnswer{Text: "پیدا نشد.", Alert: true}
		}
		if bc, err := bs.Broadcast(ctx, id); err == nil {
			show(b.bcStatusScreen(bc))
		}
		return CallbackAnswer{Text: fmt.Sprintf("حذف %s پیام شروع شد.", ui.Int(int64(n)))}
	case "back":
		bc, err := bs.Broadcast(ctx, id)
		if err != nil {
			return CallbackAnswer{}
		}
		if bc.Draft() {
			show(b.bcPreviewScreen(ctx, bc))
		} else {
			show(b.bcStatusScreen(bc))
		}
	}
	return CallbackAnswer{}
}

// bcStarts is the verbs that write or send something new; with the switch off
// they are refused, while stopping and deleting always work.
func bcStarts(verb string) bool {
	return verb == "new" || verb == "code" || verb == "go" || verb == "cont"
}

func (b *Bot) bcPauseResume(ctx context.Context, c CallbackCtx, bs bcDraftStore, id int64, pause bool) CallbackAnswer {
	change, done := bs.ResumeBroadcast, "ادامه می‌دهد."
	if pause {
		change, done = bs.PauseBroadcast, "مکث شد."
	}
	if err := change(ctx, id); err != nil {
		return CallbackAnswer{Text: "وضعیت این پیام عوض شده است.", Alert: true}
	}
	if bc, err := bs.Broadcast(ctx, id); err == nil {
		b.Render(ctx, c.Chat, c.MessageID, b.bcStatusScreen(bc))
	}
	return CallbackAnswer{Text: done}
}

func bcDelayPicker(bc store.Broadcast) ui.Screen {
	id := bcID(bc.ID)
	cur := int(bc.AutoDeleteAfter / time.Minute)
	p := ui.NewPage("⏱", "حذف خودکار").Blank().
		Text("پیام بعد از این مدت از چتِ کاربران پاک می‌شود. الان: " + ui.Minutes(cur) + ".")
	var s ui.Screen
	s.Text = p.String()
	var chips []ui.Btn
	for _, m := range []int{0, 60, 360, 1440, 2880} {
		chips = append(chips, ui.Chip(ui.Minutes(m), cur == m, ui.D("bc", "as", id, strconv.Itoa(m))))
	}
	s.AddRows(ui.ChipRows(3, chips...)...)
	s.Add(ui.Cb("✏️ مقدار دلخواه", ui.D("bc", "ai", id)))
	s.Add(ui.Nav(ui.D("bc", "back", id))...)
	return s
}

// bcOption applies a toggle or a choice to a draft and redraws the preview.
func (b *Bot) bcOption(ctx context.Context, c CallbackCtx, bs bcDraftStore, p ui.Parsed) CallbackAnswer {
	id := atoi64(p.Arg(0))
	cur, err := bs.Broadcast(ctx, id)
	if err != nil || !cur.Draft() {
		b.Render(ctx, c.Chat, c.MessageID, bcGone())
		return CallbackAnswer{}
	}
	var o store.BroadcastOptions
	toast := ""
	switch p.Verb {
	case "pin":
		v := !cur.Pin
		o.Pin = &v
		toast = map[bool]string{true: "سنجاق روشن شد.", false: "سنجاق خاموش شد."}[v]
	case "fw":
		kind := store.KindForward
		if cur.Kind == store.KindForward {
			kind = store.KindCopy
		}
		o.Kind = &kind
		if kind == store.KindForward && cur.ButtonURL != "" {
			empty := ""
			o.ButtonTitle, o.ButtonURL = &empty, &empty // a forward cannot carry a button
		}
		toast = map[string]string{store.KindForward: "با فوروارد ارسال می‌شود.", store.KindCopy: "با کپی ارسال می‌شود."}[kind]
	case "as":
		d := time.Duration(atoi(p.Arg(1))) * time.Minute
		o.AutoDeleteAfter = &d
	case "bx":
		empty := ""
		o.ButtonTitle, o.ButtonURL = &empty, &empty
	}
	bc, ok := b.bcUpdate(ctx, c, bs, id, o)
	if !ok {
		return CallbackAnswer{Text: "الان نشد. دوباره امتحان کنید.", Alert: true}
	}
	b.Render(ctx, c.Chat, c.MessageID, b.bcPreviewScreen(ctx, bc))
	return CallbackAnswer{Text: toast}
}
