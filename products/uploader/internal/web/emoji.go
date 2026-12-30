package web

import (
	"net/http"

	"github.com/mrjvadi/products/kit/emojilib"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
)

func init() { registrars = append(registrars, registerEmoji) }

// registerEmoji serves the emoji picker and the pictures of the emoji a panel
// shows to whoever writes or reads the bot's messages. A panel without a
// library keeps none.
func registerEmoji(h *Handler, mux *http.ServeMux) {
	err := h.emoji.Routes(mux, emojilib.Access{
		Can: func(r *http.Request) bool {
			a := adminOf(r)
			return a.Can(admin.ManageSettings) || a.Can(admin.ManageCodes) || a.Can(admin.Broadcast)
		},
		Actor: func(r *http.Request) int64 { return adminOf(r).TelegramID },
	})
	if err != nil {
		h.log.Error("emoji library", "err", err)
	}
}

// emojiSpan is one custom emoji inside a caption; Offset and Length count
// UTF-16 units, as Telegram and the panel do.
type emojiSpan struct {
	Offset int    `json:"offset"`
	Length int    `json:"length"`
	ID     string `json:"id"`
}

// captionEmoji is what the panel needs to draw the custom emoji of a caption.
func captionEmoji(entities []code.Entity) []emojiSpan {
	var out []emojiSpan
	for _, e := range entities {
		if e.Type == "custom_emoji" && e.CustomEmojiID != "" {
			out = append(out, emojiSpan{Offset: e.Offset, Length: e.Length, ID: e.CustomEmojiID})
		}
	}
	return out
}
