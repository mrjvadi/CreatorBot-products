package bot

import (
	"context"
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/mrjvadi/products/uploader/internal/texts"
)

// Settings, panel and pause commands, split from admin.go (UX redesign step 0).

// cmdPanel hands out the web panel's link. The link is a jump, not a login:
// the hub asks Telegram who is holding the browser, so a link that leaks
// leaks nothing (a login link issued here would be a takeover, G-31).
func (b *Bot) cmdPanel() string {
	if b.panelURL == "" {
		return msgNoPanel
	}
	return msgPanel + "\n" + html.EscapeString(b.panelURL)
}

// ── settings ───────────────────────────────────────────────────────────────

func (b *Bot) cmdWelcome(ctx context.Context, chat int64, text string) string {
	if text == "" {
		b.routeShortcut(ctx, chat, "tx:o:"+texts.KeyWelcome) // no text: the welcome's page in the texts editor
		return ""
	}
	if err := b.store.SetSetting(ctx, "welcome", text); err != nil {
		return msgTryLater
	}
	b.words.Forget()
	return "متن خوش‌آمد ذخیره شد."
}

// cmdOffer is the renter putting their slots up for sale. The number goes to
// the ads service with every refresh; what they earn is between the ads
// service and their wallet (UP-01).
func (b *Bot) cmdOffer(ctx context.Context, args []string) string {
	if len(args) != 1 {
		return fmt.Sprintf("استفاده: /offer «تعداد»  (الان: %d)", b.sponsored.Offered())
	}
	n, err := strconv.Atoi(args[0])
	if err != nil {
		return "تعداد باید عدد باشد."
	}
	if err := b.sponsored.SetOffered(n); err != nil {
		return err.Error()
	}
	if err := b.store.SetSetting(ctx, "ads.offered_slots", strconv.Itoa(n)); err != nil {
		return msgTryLater
	}
	if n == 0 {
		return "هیچ جایگاهی برای فروش گذاشته نشد."
	}
	return fmt.Sprintf("%d جایگاه برای فروش گذاشته شد. با اولین بروزرسانی اعمال می‌شود.", n)
}

func (b *Bot) cmdSlots() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "جایگاه‌های پیشنهادی برای فروش: %d\n", b.sponsored.Offered())
	sold := b.sponsored.Sold()
	if len(sold) == 0 {
		sb.WriteString("در حال حاضر هیچ جایگاهی فروخته نشده.")
		return sb.String()
	}
	sb.WriteString("در حال درآمدزایی:\n")
	for _, s := range sold {
		fmt.Fprintf(&sb, "• %s\n", s.Title)
	}
	return sb.String()
}

func (b *Bot) cmdPause(ctx context.Context, pause bool) string {
	v := "0"
	if pause {
		v = "1"
	}
	if err := b.store.SetSetting(ctx, SettingPaused, v); err != nil {
		return "انجام نشد."
	}
	if pause {
		return "ربات برای کاربران خاموش شد؛ ادمین‌ها همچنان کار می‌کنند. با /resume روشن می‌شود."
	}
	return "ربات روشن شد."
}
