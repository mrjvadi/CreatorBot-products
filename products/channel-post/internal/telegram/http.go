package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/mrjvadi/products/channel-post/internal/domain"
)

// HTTPClient talks to the Bot API (or the platform Local Bot API).
// The token comes from the instance environment and is never logged.
type HTTPClient struct {
	BaseURL string // e.g. https://api.telegram.org or local Bot API root
	Token   string
	HTTP    *http.Client
}

// NewHTTPClient builds a client with sane timeouts (resource caps).
func NewHTTPClient(baseURL, token string) *HTTPClient {
	if baseURL == "" {
		baseURL = "https://api.telegram.org"
	}
	return &HTTPClient{BaseURL: strings.TrimRight(baseURL, "/"), Token: token,
		HTTP: &http.Client{Timeout: 30 * time.Second}}
}

type apiResponse struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	Description string          `json:"description"`
	ErrorCode   int             `json:"error_code"`
	Parameters  struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

func (c *HTTPClient) call(ctx context.Context, method string, payload any) (json.RawMessage, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	url := c.BaseURL + "/bot" + c.Token + "/" + method
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		// Network failure mid-send: Telegram may have accepted it.
		return nil, fmt.Errorf("%w: %v", ErrUnknown, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnknown, err)
	}
	var ar apiResponse
	if err := json.Unmarshal(body, &ar); err != nil {
		return nil, fmt.Errorf("%w: undecodable response", ErrUnknown)
	}
	if ar.OK {
		return ar.Result, nil
	}
	return nil, classify(ar)
}

func classify(ar apiResponse) error {
	desc := strings.ToLower(ar.Description)
	switch {
	case ar.ErrorCode == 429:
		return &RateLimitError{RetryAfter: time.Duration(ar.Parameters.RetryAfter) * time.Second}
	case strings.Contains(desc, "message is not modified"):
		return ErrNotModified
	case strings.Contains(desc, "not enough rights"), strings.Contains(desc, "chat_admin_required"),
		strings.Contains(desc, "bot was kicked"), strings.Contains(desc, "bot is not a member"),
		strings.Contains(desc, "need administrator"):
		return fmt.Errorf("%w: %s", ErrNotAdmin, ar.Description)
	case ar.ErrorCode >= 500:
		return fmt.Errorf("%w: %s", ErrUnknown, ar.Description)
	default:
		return fmt.Errorf("%w: %s", ErrPermanent, ar.Description)
	}
}

// keyboard renders inline buttons. Callback data is short ids only
// ("clk:<delivery>:<key>"), well under Telegram's 64-byte cap; the server
// re-derives everything else. Custom emoji on buttons is sent only in
// premium mode; arbitrary button colours are NOT in the Bot API and are
// never faked (UX standard §10).
func keyboard(rows [][]domain.Button, premium bool, deliveryID string) map[string]any {
	if len(rows) == 0 {
		return nil
	}
	out := make([][]map[string]any, 0, len(rows))
	for _, row := range rows {
		r := make([]map[string]any, 0, len(row))
		for _, b := range row {
			btn := map[string]any{"text": b.Text}
			switch b.Kind {
			case domain.ButtonURL, domain.ButtonAd:
				btn["url"] = b.URL
			case domain.ButtonShare:
				btn["switch_inline_query"] = b.URL
			case domain.ButtonCopy:
				btn["copy_text"] = map[string]any{"text": b.URL}
			default: // callback: post counter buttons carry the delivery id;
				// bot-menu buttons carry their raw (server-validated) action.
				if deliveryID != "" {
					btn["callback_data"] = "clk:" + deliveryID + ":" + b.Key
				} else {
					btn["callback_data"] = b.Key
				}
			}
			if premium && b.CustomEmojiID != "" {
				btn["icon_custom_emoji_id"] = b.CustomEmojiID
			}
			r = append(r, btn)
		}
		out = append(out, r)
	}
	return map[string]any{"inline_keyboard": out}
}

// Send posts a message (or media/album) and returns the message ids.
// A premium-field rejection retries once without premium fields so the
// user never sees an error for a cosmetic feature.
func (c *HTTPClient) Send(ctx context.Context, msg Outgoing) ([]int64, error) {
	ids, err := c.send(ctx, msg, "")
	if err != nil && msg.PremiumEmoji {
		msg.PremiumEmoji = false
		return c.send(ctx, msg, "")
	}
	return ids, err
}

// SendForDelivery is Send with the delivery id baked into callback data.
func (c *HTTPClient) SendForDelivery(ctx context.Context, msg Outgoing, deliveryID string) ([]int64, error) {
	ids, err := c.send(ctx, msg, deliveryID)
	if err != nil && msg.PremiumEmoji {
		msg.PremiumEmoji = false
		return c.send(ctx, msg, deliveryID)
	}
	return ids, err
}

func (c *HTTPClient) send(ctx context.Context, msg Outgoing, deliveryID string) ([]int64, error) {
	kb := keyboard(msg.Buttons, msg.PremiumEmoji, deliveryID)
	if len(msg.Media) == 0 {
		payload := map[string]any{"chat_id": msg.ChatID, "text": msg.Text,
			"disable_notification": msg.Silent, "protect_content": msg.ProtectContent}
		if kb != nil {
			payload["reply_markup"] = kb
		}
		raw, err := c.call(ctx, "sendMessage", payload)
		if err != nil {
			return nil, err
		}
		var m struct {
			MessageID int64 `json:"message_id"`
		}
		_ = json.Unmarshal(raw, &m)
		return []int64{m.MessageID}, nil
	}
	if len(msg.Media) == 1 {
		kind := msg.Media[0].Kind
		method := map[string]string{"photo": "sendPhoto", "video": "sendVideo",
			"document": "sendDocument", "animation": "sendAnimation"}[kind]
		if method == "" {
			method, kind = "sendDocument", "document"
		}
		payload := map[string]any{"chat_id": msg.ChatID, kind: msg.Media[0].FileID,
			"caption": msg.Text, "disable_notification": msg.Silent, "protect_content": msg.ProtectContent}
		if kb != nil {
			payload["reply_markup"] = kb
		}
		raw, err := c.call(ctx, method, payload)
		if err != nil {
			return nil, err
		}
		var m struct {
			MessageID int64 `json:"message_id"`
		}
		_ = json.Unmarshal(raw, &m)
		return []int64{m.MessageID}, nil
	}
	// Album: buttons cannot attach to a media group in the Bot API, so the
	// album goes first and buttons ride a following message when present.
	media := make([]map[string]any, len(msg.Media))
	for i, it := range msg.Media {
		media[i] = map[string]any{"type": it.Kind, "media": it.FileID}
		if i == 0 && msg.Text != "" {
			media[i]["caption"] = msg.Text
		}
	}
	raw, err := c.call(ctx, "sendMediaGroup", map[string]any{
		"chat_id": msg.ChatID, "media": media,
		"disable_notification": msg.Silent, "protect_content": msg.ProtectContent})
	if err != nil {
		return nil, err
	}
	var msgs []struct {
		MessageID int64 `json:"message_id"`
	}
	_ = json.Unmarshal(raw, &msgs)
	ids := make([]int64, len(msgs))
	for i, m := range msgs {
		ids[i] = m.MessageID
	}
	if kb != nil {
		raw, err := c.call(ctx, "sendMessage", map[string]any{
			"chat_id": msg.ChatID, "text": "⬇️", "reply_markup": kb,
			"disable_notification": true})
		if err == nil {
			var m struct {
				MessageID int64 `json:"message_id"`
			}
			_ = json.Unmarshal(raw, &m)
			ids = append(ids, m.MessageID)
		}
	}
	return ids, nil
}

// Edit edits the bot's own message in place (navigation, wizard steps).
func (c *HTTPClient) Edit(ctx context.Context, chatID, messageID int64, msg Outgoing) error {
	payload := map[string]any{"chat_id": chatID, "message_id": messageID, "text": msg.Text}
	if kb := keyboard(msg.Buttons, msg.PremiumEmoji, ""); kb != nil {
		payload["reply_markup"] = kb
	}
	_, err := c.call(ctx, "editMessageText", payload)
	if err != nil && msg.PremiumEmoji {
		msg.PremiumEmoji = false
		return c.Edit(ctx, chatID, messageID, msg)
	}
	return err
}

// Delete removes a message (auto-delete, sensitive user messages).
func (c *HTTPClient) Delete(ctx context.Context, chatID, messageID int64) error {
	_, err := c.call(ctx, "deleteMessage", map[string]any{"chat_id": chatID, "message_id": messageID})
	return err
}

// AnswerCallback stops the button spinner immediately.
func (c *HTTPClient) AnswerCallback(ctx context.Context, callbackID, text string) error {
	_, err := c.call(ctx, "answerCallbackQuery", map[string]any{
		"callback_query_id": callbackID, "text": text})
	return err
}

// ChatMemberCount returns the member count or an error when unknown.
func (c *HTTPClient) ChatMemberCount(ctx context.Context, chatID int64) (int, error) {
	raw, err := c.call(ctx, "getChatMemberCount", map[string]any{"chat_id": chatID})
	if err != nil {
		return 0, err
	}
	var n int
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, err
	}
	return n, nil
}
