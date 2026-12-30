package bot

import (
	"context"
	"errors"
	"strconv"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/lockverify"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// The «a join request is enough» switch of one lock (S18).

const (
	msgRequestNote     = "تلگرام رد کردن یا پس‌گرفتنِ درخواست را به ربات خبر نمی‌دهد؛ چنین کسی همچنان رد می‌شود."
	msgRequestPublic   = "این کانال نام کاربری عمومی دارد و هرکس مستقیم عضو می‌شود؛ درخواست عضویت فقط برای کانال و گروه خصوصی است."
	msgRequestNotAdmin = "خودِ این ربات باید در آن کانال ادمین باشد؛ تلگرام درخواست‌ها را فقط به ادمین می‌فرستد."
	msgRequestNoInvite = "ربات ادمین است ولی دسترسی «افزودن عضو» ندارد. آن را روشن کنید و دوباره امتحان کنید."
	msgRequestTryLater = "تلگرام جواب نداد. کمی بعد دوباره امتحان کنید."
	msgRequestNotOnBot = "این ربات نمی‌تواند لینک درخواست بسازد."
	msgRequestOnToast  = "👥 از حالا درخواست عضویت کافی است"
	msgRequestOffToast = "👥 درخواست عضویت دیگر کافی نیست"
)

// glRequestSwitch is the lock screen's part about join requests.
func (b *Bot) glRequestSwitch(ctx context.Context, p *ui.Page, l forcejoin.Lock) ui.Btn {
	btn := ui.Toggle("👥", "درخواست کافی است", l.JoinRequest, ui.D("gl", "jr", strconv.FormatInt(l.ID, 10)))
	if !l.JoinRequest {
		return btn
	}
	if rs, ok := b.requests(); ok {
		if n, err := rs.JoinRequestCounts(ctx, []int64{l.ChatID}); err == nil {
			p.Line("درخواست‌ها: " + ui.Int(int64(n[l.ChatID])))
		}
	}
	p.Blank().Line(ui.Warn(msgRequestNote))
	return btn
}

// glToggleRequest switches it, refusing the switch-on with the reason.
func (b *Bot) glToggleRequest(ctx context.Context, ls lockStore, c CallbackCtx, l forcejoin.Lock) CallbackAnswer {
	if l.Kind != forcejoin.KindChat {
		return CallbackAnswer{}
	}
	on := !l.JoinRequest
	patch := store.LockPatch{JoinRequest: &on}
	if on {
		url, why := b.requestLink(ctx, l.ChatID)
		if why != "" {
			return CallbackAnswer{Text: why, Alert: true}
		}
		patch.RequestURL = &url
	}
	out, err := ls.PatchLock(ctx, l.ID, patch)
	if err != nil {
		return CallbackAnswer{Text: plainText(b.glStoreError(err)), Alert: true}
	}
	b.Render(ctx, c.Chat, c.MessageID, b.glLockScreen(ctx, ls, out))
	if on {
		return CallbackAnswer{Text: msgRequestOnToast}
	}
	return CallbackAnswer{Text: msgRequestOffToast}
}

// requestLink makes the link, or says in Persian why it cannot be made.
func (b *Bot) requestLink(ctx context.Context, chat int64) (url, why string) {
	api, ok := b.tg.(lockverify.API)
	if !ok {
		return "", msgRequestNotOnBot
	}
	url, err := lockverify.RequestLink(ctx, api, chat)
	switch {
	case err == nil:
		return url, ""
	case errors.Is(err, lockverify.ErrPublicChat):
		return "", msgRequestPublic
	case errors.Is(err, lockverify.ErrBotNotAdmin):
		return "", msgRequestNotAdmin
	case errors.Is(err, lockverify.ErrNoInviteRight):
		return "", msgRequestNoInvite
	}
	b.log.Warn("make request link", "chat", chat, "err", err)
	return "", msgRequestTryLater
}
