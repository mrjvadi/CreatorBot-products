package publish

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	publisherv1 "github.com/mrjvadi/platform-contracts/publisher/v1"
	sponsorv1 "github.com/mrjvadi/platform-contracts/sponsor/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"
)

const (
	maxCaption = 1024
	maxText    = 4096
	// DefaultButton labels the one URL button when the request names none.
	DefaultButton = "عضویت"
	cbPrefix      = "pa:"
)

func fail(code errorsv1.Code, msg string) error { return errorsv1.New(code, msg) }

func entitiesOf(in []sponsorv1.MessageEntity) []tg.MessageEntity {
	out := make([]tg.MessageEntity, len(in))
	for i, e := range in {
		out[i] = tg.MessageEntity{Type: e.Type, Offset: e.Offset, Length: e.Length, URL: e.URL}
	}
	return out
}

// body is the text shown: the ad's text, or its title when there is no text.
// Entities are offsets into Text, so they are used only with it.
func body(title, text string) (string, bool) {
	if strings.TrimSpace(text) != "" {
		return text, true
	}
	return title, false
}

// Post puts the ad into the channel. The same key answers with the message
// already posted: a retry never doubles an ad.
func (a *Agent) Post(ctx context.Context, req publisherv1.PostRequest) (publisherv1.PostReply, error) {
	if err := req.Validate(); err != nil {
		return publisherv1.PostReply{}, fail(errorsv1.CodeInvalidArgument, err.Error())
	}
	a.postMu.Lock()
	defer a.postMu.Unlock()

	a.mu.Lock()
	rec, dup := a.posts[req.Key]
	ch, known := a.channels[req.ChatID]
	a.mu.Unlock()
	if dup {
		a.postDone(ctx, rec, false, "")
		return publisherv1.PostReply{MessageID: rec.MessageID}, nil
	}
	if !known || !ch.CanPost {
		return publisherv1.PostReply{}, fail(errorsv1.CodeFailedPrecondition, "the bot cannot post in that channel")
	}
	text, withEntities := body(req.Title, req.Text)
	limit := maxText
	if req.PhotoURL != "" {
		limit = maxCaption
	}
	if utf8.RuneCountInString(text) > limit {
		return publisherv1.PostReply{}, fail(errorsv1.CodeInvalidArgument, "the ad text is too long")
	}
	label := req.ButtonText
	if strings.TrimSpace(label) == "" {
		label = DefaultButton
	}
	opts := tg.SendOpts{ReplyMarkup: &tg.InlineKeyboardMarkup{InlineKeyboard: [][]tg.InlineKeyboardButton{{{Text: label, URL: req.Link}}}}}
	if withEntities && len(req.Entities) > 0 {
		opts.CaptionEntities = entitiesOf(req.Entities)
	}
	var msg tg.Message
	err := a.call(ctx, func(c context.Context) (e error) {
		if req.PhotoURL != "" {
			msg, e = a.tg.SendFileOpts(c, req.ChatID, "photo", req.PhotoURL, text, opts)
		} else {
			msg, e = a.tg.SendMessageOpts(c, req.ChatID, text, opts)
		}
		return e
	})
	if err != nil {
		a.log.Warn("post failed", "bot", a.id, "chat", req.ChatID, "campaign", req.Campaign, "err", err)
		return publisherv1.PostReply{}, mapTG(err)
	}
	rec = postRec{Campaign: req.Campaign, ChatID: req.ChatID, MessageID: int(msg.MessageID), At: a.now().UTC()}
	a.mu.Lock()
	a.posts[req.Key] = rec
	a.mark()
	a.mu.Unlock()
	a.postDone(ctx, rec, false, "")
	return publisherv1.PostReply{MessageID: rec.MessageID}, nil
}

func (a *Agent) postDone(ctx context.Context, r postRec, removed bool, reason string) {
	a.emit(ctx, publisherv1.SubjPostDone, publisherv1.PostDone{
		BotKind: publisherv1.BotMember, Bot: a.id, Campaign: r.Campaign, ChatID: r.ChatID,
		MessageID: r.MessageID, Removed: removed, Reason: reason, At: a.now().UTC(),
	})
}

// Unpost deletes a posted ad. A message that is already gone counts as removed.
func (a *Agent) Unpost(ctx context.Context, req publisherv1.UnpostRequest) (publisherv1.UnpostReply, error) {
	if err := req.Validate(); err != nil {
		return publisherv1.UnpostReply{}, fail(errorsv1.CodeInvalidArgument, err.Error())
	}
	err := a.call(ctx, func(c context.Context) error { return a.tg.DeleteMessage(c, req.ChatID, int64(req.MessageID)) })
	var api *tg.APIError
	if err != nil && !(errors.As(err, &api) && api.Code == 400 && strings.Contains(strings.ToLower(api.Description), "message to delete not found")) {
		a.log.Warn("unpost failed", "bot", a.id, "chat", req.ChatID, "err", err)
		return publisherv1.UnpostReply{}, mapTG(err)
	}
	a.mu.Lock()
	for k, p := range a.posts {
		if p.ChatID == req.ChatID && p.MessageID == req.MessageID {
			delete(a.posts, k)
			a.mark()
		}
	}
	a.mu.Unlock()
	a.postDone(ctx, postRec{Campaign: req.Campaign, ChatID: req.ChatID, MessageID: req.MessageID}, true, req.Reason)
	return publisherv1.UnpostReply{Removed: true}, nil
}

// Ask sends the owner a preview in private with «بگذار» / «نه». An owner who
// never pressed /start, or blocked the bot, is answered as such, not as an error.
func (a *Agent) Ask(ctx context.Context, req publisherv1.AskRequest) (publisherv1.AskReply, error) {
	if err := req.Validate(); err != nil {
		return publisherv1.AskReply{}, fail(errorsv1.CodeInvalidArgument, err.Error())
	}
	a.mu.Lock()
	for _, r := range a.asks {
		if r.AskID == req.AskID {
			a.mu.Unlock()
			return publisherv1.AskReply{Delivered: true}, nil // already waiting
		}
	}
	a.askSeq++
	seq := a.askSeq
	a.mu.Unlock()

	text, _ := body(req.Title, req.Text)
	head := "کانال «" + req.ChatTitle + "»: اجازه می‌دهید این تبلیغ در کانالتان گذاشته شود؟\n\n"
	kb := &tg.InlineKeyboardMarkup{InlineKeyboard: [][]tg.InlineKeyboardButton{{
		{Text: "بگذار", CallbackData: cbPrefix + "y:" + strconv.Itoa(seq), Style: "success"},
		{Text: "نه", CallbackData: cbPrefix + "n:" + strconv.Itoa(seq), Style: "danger"},
	}}}
	var msg tg.Message
	err := a.call(ctx, func(c context.Context) (e error) {
		if req.PhotoURL != "" {
			msg, e = a.tg.SendFileOpts(c, req.Owner, "photo", req.PhotoURL, clip(head+text, maxCaption), tg.SendOpts{ReplyMarkup: kb})
			return e
		}
		msg, e = a.tg.SendMessageOpts(c, req.Owner, clip(head+text, maxText), tg.SendOpts{ReplyMarkup: kb})
		return e
	})
	var api *tg.APIError
	switch {
	case errors.As(err, &api) && api.Code == 403 && strings.Contains(strings.ToLower(api.Description), "blocked"):
		return publisherv1.AskReply{Reason: publisherv1.ReasonBlocked}, nil
	case errors.As(err, &api) && (api.Code == 403 || (api.Code == 400 && strings.Contains(strings.ToLower(api.Description), "chat not found"))):
		return publisherv1.AskReply{Reason: publisherv1.ReasonNotStarted}, nil
	case err != nil:
		a.log.Warn("ask failed", "bot", a.id, "owner", req.Owner, "err", err)
		return publisherv1.AskReply{}, mapTG(err)
	}
	deadline := a.now().Add(publisherv1.AskTimeout)
	if !req.ExpiresAt.IsZero() && req.ExpiresAt.Before(deadline) && req.ExpiresAt.After(a.now()) {
		deadline = req.ExpiresAt
	}
	a.mu.Lock()
	a.asks[seq] = &askRec{AskID: req.AskID, Campaign: req.Campaign, ChatID: req.ChatID, Owner: req.Owner,
		Message: msg.MessageID, Deadline: deadline.UTC()}
	a.mark()
	a.mu.Unlock()
	return publisherv1.AskReply{Delivered: true}, nil
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

// OnCallback is the owner pressing «بگذار» or «نه». Only the asked owner counts.
func (a *Agent) OnCallback(q tg.CallbackQuery) {
	rest, ok := strings.CutPrefix(q.Data, cbPrefix)
	if !ok {
		return
	}
	verb, num, _ := strings.Cut(rest, ":")
	seq, err := strconv.Atoi(num)
	ctx, cancel := context.WithTimeout(context.Background(), 3*callTimeout)
	defer cancel()
	toast := func(s string) {
		_ = a.call(ctx, func(c context.Context) error { return a.tg.AnswerCallbackQuery(c, q.ID, s, false) })
	}
	a.mu.Lock()
	rec := a.asks[seq]
	a.mu.Unlock()
	if err != nil || (verb != "y" && verb != "n") || rec == nil {
		toast("این درخواست دیگر معتبر نیست.")
		return
	}
	if q.From.ID != rec.Owner {
		toast("این پیام برای شما نیست.")
		return
	}
	answer, shown := publisherv1.AnswerNo, "ثبت شد: نمی‌گذاریم."
	if verb == "y" {
		answer, shown = publisherv1.AnswerYes, "ثبت شد: تبلیغ گذاشته می‌شود."
	}
	if !a.now().Before(rec.Deadline) {
		answer, shown = publisherv1.AnswerExpired, "مهلت پاسخ تمام شده بود."
	}
	if !a.answered(ctx, seq, rec, answer) {
		toast("خطا؛ دوباره امتحان کنید.")
		return
	}
	toast(shown)
}

// answered publishes the answer and, only if that went out, forgets the ask
// and removes its buttons.
func (a *Agent) answered(ctx context.Context, seq int, rec *askRec, answer string) bool {
	if !a.emit(ctx, publisherv1.SubjAskAnswer, publisherv1.AskAnswer{
		BotKind: publisherv1.BotMember, Bot: a.id, AskID: rec.AskID, Campaign: rec.Campaign,
		ChatID: rec.ChatID, Owner: rec.Owner, Answer: answer, At: a.now().UTC(),
	}) {
		return false
	}
	a.mu.Lock()
	delete(a.asks, seq)
	a.mark()
	a.mu.Unlock()
	_ = a.call(ctx, func(c context.Context) error { return a.tg.EditMessageReplyMarkup(c, rec.Owner, rec.Message, nil) })
	return true
}

// Sweep expires asks nobody answered in time and prunes old keys.
func (a *Agent) Sweep(ctx context.Context) {
	now := a.now()
	type item struct {
		seq int
		rec *askRec
	}
	var due []item
	a.mu.Lock()
	for seq, r := range a.asks {
		if !now.Before(r.Deadline) {
			due = append(due, item{seq, r})
		}
	}
	a.pruneLocked(now)
	a.mu.Unlock()
	for _, it := range due {
		a.answered(ctx, it.seq, it.rec, publisherv1.AnswerExpired)
	}
}
