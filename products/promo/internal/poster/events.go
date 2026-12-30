package poster

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/promo/internal/jobs"
)

// OnChannelPost reacts to a post someone else made in a channel the bot
// serves: banners that stay last repost under it, and the channel's buttons
// go under it when it has none. Anything the bot made itself is ignored.
func (p *Poster) OnChannelPost(ctx context.Context, m tg.Message) {
	chat := m.Chat.ID
	if ok, err := p.st.CanServe(ctx, chat); err != nil || !ok {
		return
	}
	if p.helperMade(chat, m.MessageID) {
		return
	}
	if own, err := p.st.OwnsPost(ctx, chat, m.MessageID); err != nil || own {
		return
	}
	p.afterPost(ctx, &post{id: m.MessageID, chat: chat})
	if m.ReplyMarkup != nil && len(m.ReplyMarkup.InlineKeyboard) > 0 {
		return // the author put buttons there; they stay
	}
	b, err := p.st.PostButtons(ctx, chat)
	if err != nil || !b.Enabled || len(b.Rows) == 0 {
		return
	}
	err = p.st.Enqueue(ctx, jobs.NewJob{Kind: jobs.Buttons, Chat: chat, Arg: m.MessageID, RunAt: p.now(),
		Key: fmt.Sprintf("b%d:%d", chat, m.MessageID)})
	if err != nil {
		p.log.Warn("queueing buttons for a post", "chat", chat, "err", err)
	}
}

// buttons adds the channel's buttons under post j.Arg.
func (p *Poster) buttons(ctx context.Context, j jobs.Job) jobs.Outcome {
	b, err := p.st.PostButtons(ctx, j.Chat)
	if err != nil {
		return jobs.Outcome{Action: jobs.Transient, Err: err}
	}
	if !b.Enabled || len(b.Rows) == 0 {
		return jobs.Outcome{}
	}
	if err := p.tg.EditMessageReplyMarkup(ctx, j.Chat, j.Arg, keyboard(b.Rows)); err != nil && !gone(err) && !notModified(err) {
		return classify(err)
	}
	return jobs.Outcome{}
}

func notModified(err error) bool {
	var api *tg.APIError
	return errors.As(err, &api) && api.Code == 400 && strings.Contains(strings.ToLower(api.Description), "message is not modified")
}
