package bot

import (
	"context"
	"log/slog"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/viewad"
)

// viewSendTimeout bounds the ad's send: a banner is never worth making the
// user wait for their files.
const viewSendTimeout = 4 * time.Second

// ViewSource is where the bot learns which banners it may show right now.
type ViewSource interface {
	Views() []viewad.Ad
}

// viewShower shows at most one banner to a user, and remembers it did.
type viewShower struct {
	tg       OptSender
	memory   Replay
	now      func() time.Time
	log      *slog.Logger
	cooldown func(ctx context.Context) time.Duration
	report   func(ctx context.Context, ad viewad.Ad, user, messageID int64, at time.Time)
}

// show sends the first banner this user has not seen, unless they were shown
// one within the cooldown. It reports whether a banner went out. Every failure
// is a skip: the memory is released so the user can still get this banner
// later, and the caller carries on with the files.
func (s *viewShower) show(ctx context.Context, ads []viewad.Ad, chat, user int64) bool {
	ad, ok := s.pick(ctx, ads, user)
	if !ok {
		return false
	}
	cd := s.cooldown(ctx)
	if cd > 0 {
		if first, err := s.memory.Claim(ctx, viewad.CooldownKey(user), cd); err != nil || !first {
			return false
		}
	}
	seen := viewad.SeenKey(ad.CampaignID, user)
	if first, err := s.memory.Claim(ctx, seen, viewad.SeenTTL); err != nil || !first {
		s.release(ctx, cd, user, "")
		return false
	}
	sctx, cancel := context.WithTimeout(ctx, viewSendTimeout)
	defer cancel()
	m, err := s.send(sctx, ad, chat)
	if err != nil {
		s.log.Info("view ad not sent", "campaign", ad.CampaignID, "err", err)
		s.release(ctx, cd, user, seen)
		return false
	}
	s.report(ctx, ad, user, m.MessageID, s.now())
	return true
}

// pick is the first showable banner the user has not seen.
func (s *viewShower) pick(ctx context.Context, ads []viewad.Ad, user int64) (viewad.Ad, bool) {
	for _, ad := range ads {
		if !ad.Showable() {
			continue
		}
		if _, seen, err := s.memory.Get(ctx, viewad.SeenKey(ad.CampaignID, user)); err != nil || seen {
			continue
		}
		return ad, true
	}
	return viewad.Ad{}, false
}

// release gives back what a failed attempt took.
func (s *viewShower) release(ctx context.Context, cd time.Duration, user int64, seen string) {
	if cd > 0 {
		_ = s.memory.Del(ctx, viewad.CooldownKey(user))
	}
	if seen != "" {
		_ = s.memory.Del(ctx, seen)
	}
}

func (s *viewShower) send(ctx context.Context, ad viewad.Ad, chat int64) (tg.Message, error) {
	opts := tg.SendOpts{ReplyMarkup: viewKeyboard(ad), CaptionEntities: viewEntities(ad)}
	if ad.PhotoURL != "" {
		return s.tg.SendFileOpts(ctx, chat, "photo", ad.PhotoURL, ad.Text, opts)
	}
	return s.tg.SendMessageOpts(ctx, chat, ad.Text, opts)
}

func viewKeyboard(ad viewad.Ad) *tg.InlineKeyboardMarkup {
	var rows [][]tg.InlineKeyboardButton
	for _, row := range ad.Buttons {
		var out []tg.InlineKeyboardButton
		for _, b := range row {
			out = append(out, tg.InlineKeyboardButton{Text: b.Text, URL: b.URL})
		}
		if len(out) > 0 {
			rows = append(rows, out)
		}
	}
	if len(rows) == 0 {
		return nil
	}
	return &tg.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func viewEntities(ad viewad.Ad) []tg.MessageEntity {
	var out []tg.MessageEntity
	for _, e := range ad.Entities {
		out = append(out, tg.MessageEntity{Type: e.Type, Offset: e.Offset, Length: e.Length, URL: e.URL})
	}
	return out
}
