package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"
)

// MenuSender sends a message with a reply keyboard (the user menu). The SDK's
// SendMessage only takes an inline keyboard, so this lane carries a small
// sender of its own; it should move into platform-sdk-go/tg (see docs/lane-d.md).
type MenuSender interface {
	// SendMenu sends text with a persistent keyboard of rows of labels.
	SendMenu(ctx context.Context, chatID int64, text string, rows [][]string) (tg.Message, error)
}

func (b *Bot) menuSender() (MenuSender, bool) { c, ok := b.tg.(MenuSender); return c, ok }

// WithMenu wraps the real client so it can also send reply keyboards. Every
// method of the client stays reachable (and every extension interface the bot
// asserts still holds). base is the Bot API base ("" = api.telegram.org).
func WithMenu(c *tg.Client, token, base string) Telegram {
	if base == "" {
		base = "https://api.telegram.org"
	}
	return &menuClient{Client: c, token: token, base: strings.TrimRight(base, "/"), http: &http.Client{Timeout: 40 * time.Second}}
}

type menuClient struct {
	*tg.Client
	token string
	base  string
	http  *http.Client
}

func (m *menuClient) SendMenu(ctx context.Context, chatID int64, text string, rows [][]string) (tg.Message, error) {
	kb := make([][]map[string]string, len(rows))
	for i, r := range rows {
		for _, l := range r {
			kb[i] = append(kb[i], map[string]string{"text": l})
		}
	}
	body, err := json.Marshal(map[string]any{
		"chat_id": chatID, "text": text, "parse_mode": "HTML",
		"reply_markup": map[string]any{"keyboard": kb, "resize_keyboard": true, "is_persistent": true},
	})
	if err != nil {
		return tg.Message{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.base+"/bot"+m.token+"/sendMessage", bytes.NewReader(body))
	if err != nil {
		return tg.Message{}, errors.New("tg: sendMessage: build request")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := m.http.Do(req)
	if err != nil {
		// err.Error() holds the URL and so the token; keep only the class.
		return tg.Message{}, fmt.Errorf("tg: sendMessage: %w", tg.ErrNetwork)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var r struct {
		OK          bool       `json:"ok"`
		Result      tg.Message `json:"result"`
		ErrorCode   int        `json:"error_code"`
		Description string     `json:"description"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return tg.Message{}, fmt.Errorf("tg: sendMessage: response is not JSON (HTTP %d)", resp.StatusCode)
	}
	if !r.OK {
		return tg.Message{}, &tg.APIError{Method: "sendMessage", Code: r.ErrorCode, Description: r.Description}
	}
	return r.Result, nil
}
