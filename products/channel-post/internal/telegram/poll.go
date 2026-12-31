package telegram

import (
	"context"
	"encoding/json"

	"github.com/mrjvadi/products/channel-post/internal/domain"
)

// RawUpdate mirrors the Bot API update JSON this product consumes.
type RawUpdate struct {
	UpdateID int64 `json:"update_id"`
	Message  *struct {
		MessageID int64  `json:"message_id"`
		Text      string `json:"text"`
		Caption   string `json:"caption"`
		Chat      struct {
			ID int64 `json:"id"`
		} `json:"chat"`
		From struct {
			ID int64 `json:"id"`
		} `json:"from"`
		Photo []struct {
			FileID string `json:"file_id"`
		} `json:"photo"`
		Video *struct {
			FileID string `json:"file_id"`
		} `json:"video"`
		Document *struct {
			FileID string `json:"file_id"`
		} `json:"document"`
	} `json:"message"`
	CallbackQuery *struct {
		ID   string `json:"id"`
		Data string `json:"data"`
		From struct {
			ID int64 `json:"id"`
		} `json:"from"`
		Message *struct {
			MessageID int64 `json:"message_id"`
			Chat      struct {
				ID int64 `json:"id"`
			} `json:"chat"`
		} `json:"message"`
	} `json:"callback_query"`
	MyChatMember *struct {
		Chat struct {
			ID       int64  `json:"id"`
			Title    string `json:"title"`
			Username string `json:"username"`
			Type     string `json:"type"`
		} `json:"chat"`
		From struct {
			ID int64 `json:"id"`
		} `json:"from"`
		NewChatMember struct {
			Status    string `json:"status"`
			CanPost   bool   `json:"can_post_messages"`
			CanDelete bool   `json:"can_delete_messages"`
			CanEdit   bool   `json:"can_edit_messages"`
		} `json:"new_chat_member"`
	} `json:"my_chat_member"`
}

// Media extracts media items from a raw message.
func (u RawUpdate) Media() []domain.MediaItem {
	if u.Message == nil {
		return nil
	}
	var out []domain.MediaItem
	if n := len(u.Message.Photo); n > 0 {
		out = append(out, domain.MediaItem{Kind: "photo", FileID: u.Message.Photo[n-1].FileID})
	}
	if u.Message.Video != nil {
		out = append(out, domain.MediaItem{Kind: "video", FileID: u.Message.Video.FileID})
	}
	if u.Message.Document != nil {
		out = append(out, domain.MediaItem{Kind: "document", FileID: u.Message.Document.FileID})
	}
	return out
}

// GetUpdates long-polls the Bot API. Offset handling/dedupe is the
// caller's job (the bot layer also dedupes update_id).
func (c *HTTPClient) GetUpdates(ctx context.Context, offset int64) ([]RawUpdate, error) {
	raw, err := c.call(ctx, "getUpdates", map[string]any{
		"offset": offset, "timeout": 25,
		"allowed_updates": []string{"message", "callback_query", "my_chat_member"}})
	if err != nil {
		return nil, err
	}
	var out []RawUpdate
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}
