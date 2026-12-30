package web

import (
	"net/http"

	"github.com/mrjvadi/products/kit/emojilib"
	"github.com/mrjvadi/products/promo/internal/admin"
)

// emojiRoutes serves the emoji picker to whoever writes texts or banners.
func (h *Handler) emojiRoutes(m *http.ServeMux) error {
	return h.Emoji.Routes(m, emojilib.Access{
		Can: func(r *http.Request) bool {
			a := adminOf(r)
			return a.Can(admin.Settings) || a.Can(admin.Banners) || a.Can(admin.Ads)
		},
		Actor:  func(r *http.Request) int64 { return adminOf(r).TelegramID },
		Places: h.emojiPlaces,
	})
}

// emojiPlaces is what the premium test found out: it is made in a channel.
func (h *Handler) emojiPlaces(r *http.Request) emojilib.Places {
	out := emojilib.Places{Groups: emojilib.Unknown, Channels: emojilib.Unknown}
	p, err := h.Store.PremiumState(r.Context())
	switch {
	case err != nil:
		h.Log.Warn("reading the premium test", "err", err)
	case p.Checked && p.Capable:
		out.Channels = emojilib.Yes
	case p.Checked:
		out.Channels = emojilib.No
	}
	return out
}
