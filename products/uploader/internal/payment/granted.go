package payment

import (
	"context"
	"strconv"

	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
)

func (s *Service) notifyConfirmed(ctx context.Context, p store.Payment) {
	switch p.Kind {
	case pay.KindTopup:
		s.walletCredited(ctx, p)
		return
	case pay.KindSeries, pay.KindEpisode:
		s.seriesGranted(ctx, p)
		return
	}
	until := ""
	if subs, err := s.c.Store.UserSubscriptions(ctx, p.TelegramID, s.c.Now()); err == nil {
		for _, x := range subs {
			if x.PlanID == p.PlanID {
				until = Until(x.ExpiresAt)
			}
		}
	}
	switch until {
	case "":
	case LifetimeText:
		until = "(" + LifetimeText + ")"
	default:
		until = "تا " + until
	}
	var kb *tg.InlineKeyboardMarkup
	if fits(p.ForCode) {
		kb = &tg.InlineKeyboardMarkup{InlineKeyboard: [][]tg.InlineKeyboardButton{s.userButton(ctx, "btn.get_file", "pay:g:"+p.ForCode, "primary")}}
	}
	s.tell(ctx, p.TelegramID, "pay.active", bottext.Values{"plan": p.PlanTitle, "until": until}, kb)
}

// fits reports whether a code fits in a "get the file" button.
func fits(code string) bool { return code != "" && len("pay:g:")+len(code) <= 64 }

// paymentID names a payment to people: its tracking code, never its row.
func (s *Service) paymentID(p store.Payment) bottext.Values {
	return bottext.Values{"id": s.Code(p.ID)}
}

// seriesGranted tells a buyer their series or episode is open, with a button to
// it.
func (s *Service) seriesGranted(ctx context.Context, p store.Payment) {
	rows := [][]tg.InlineKeyboardButton{}
	if fits(p.ForCode) {
		rows = append(rows, s.userButton(ctx, "btn.get_file", "pay:g:"+p.ForCode, "primary"))
	}
	rows = append(rows, s.userButton(ctx, "btn.series_page", "sr:o:"+strconv.FormatInt(p.SeriesID, 10), ""))
	s.tell(ctx, p.TelegramID, "pay.unlocked", bottext.Values{"subject": subjectOf(p)}, &tg.InlineKeyboardMarkup{InlineKeyboard: rows})
}
