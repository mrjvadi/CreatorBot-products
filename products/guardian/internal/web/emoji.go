package web

import (
	"net/http"

	"github.com/mrjvadi/products/kit/emojilib"

	"github.com/mrjvadi/products/guardian/internal/admin"
)

// emojiRoutes serves the emoji picker to whoever writes the bot's texts.
func (h *Handler) emojiRoutes(m *http.ServeMux) error {
	return h.Emoji.Routes(m, emojilib.Access{
		Can:   func(r *http.Request) bool { return adminOf(r).Can(admin.ManageTexts) },
		Actor: func(r *http.Request) int64 { return adminOf(r).TelegramID },
	})
}
