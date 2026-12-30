package bot

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/grouping"
)

// The grouping switch and its window.
//
//	igs:h  igs:t  igs:w:<seconds>  igs:i

var inGroupWindow Input

func init() {
	inGroupWindow = registerNumInput(numInput{
		name: "group_window", icon: "⏱", title: "زمان انتظار", perm: admin.ManageSettings,
		line: "بعد از آخرین فایل چند ثانیه صبر کنم؟", example: "15", min: grouping.MinWindow, max: grouping.MaxWindow,
		save: func(ctx context.Context, b *Bot, _ int64, n int) string { return b.saveGroupWindow(ctx, n) },
		done: func(ctx context.Context, b *Bot, _ admin.Admin, ok string) ui.Screen {
			return b.groupSettingsScreen(ctx, ok)
		},
	})
	RegisterCallback("igs:", Callback{Perm: admin.ManageSettings, Run: igsCallback})
}

func (b *Bot) saveGroupWindow(ctx context.Context, n int) string {
	if err := b.store.SetSetting(ctx, grouping.SettingWindow, strconv.Itoa(n)); err != nil {
		b.log.Error("save group window", "err", err)
		return "کاری انجام نشد. کمی بعد دوباره امتحان کنید."
	}
	return ""
}

func (b *Bot) groupSettingsScreen(ctx context.Context, okLine string) ui.Screen {
	on, window := b.groupingOn(ctx), int(b.groupWindow(ctx)/time.Second)
	p := ui.NewPage("🗂", "گروه‌بندی خودکار").Blank()
	if okLine != "" {
		p.Text("✅ " + okLine).Blank()
	}
	p.Text("وقتی روشن است، فایل‌هایی که پشت‌سرهم می‌فرستید جمع می‌شوند و یک پیام پیشنهاد می‌دهد کدام‌ها در یک کد باشند؛ مثلاً کیفیت‌های مختلفِ یک قسمت.").
		Blank().Line("وضعیت: " + adminOnOff(on)).
		Text("انتظار بعد از آخرین فایل: " + ui.Seconds(window))
	s := ui.Screen{Text: p.String()}
	s.Add(ui.Toggle("🗂", "گروه‌بندی خودکار", on, "igs:t"))
	var chips []ui.Btn
	for _, n := range []int{5, 10, 20, 30, 60} {
		chips = append(chips, ui.Chip(strconv.Itoa(n), n == window, ui.D("igs", "w", strconv.Itoa(n))))
	}
	s.Add(chips[:3]...)
	s.Add(chips[3:]...)
	s.Add(ui.Cb("✏️ عدد دیگر", "igs:i"))
	s.Add(ui.Nav("se:h")...)
	return s
}

func igsCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	verb, arg, _ := strings.Cut(c.Arg, ":")
	show := func() { b.Render(ctx, c.Chat, c.MessageID, b.groupSettingsScreen(ctx, "")) }
	switch verb {
	case "h":
		show()
	case "t":
		v := "1"
		if b.groupingOn(ctx) {
			v = "0"
		}
		if err := b.store.SetSetting(ctx, grouping.SettingOn, v); err != nil {
			b.log.Error("save grouping", "err", err)
			return CallbackAnswer{Text: "کاری انجام نشد. کمی بعد دوباره امتحان کنید.", Alert: true}
		}
		show()
		return CallbackAnswer{Text: "✅ ذخیره شد."}
	case "w":
		n, err := strconv.Atoi(arg)
		if err != nil || n < grouping.MinWindow || n > grouping.MaxWindow {
			return CallbackAnswer{}
		}
		if msg := b.saveGroupWindow(ctx, n); msg != "" {
			return CallbackAnswer{Text: msg, Alert: true}
		}
		show()
		return CallbackAnswer{Text: "✅ ذخیره شد."}
	case "i":
		b.AskInput(ctx, inGroupWindow, c.Chat, c.User, c.MessageID, "igs:h", nil)
	}
	return CallbackAnswer{}
}
