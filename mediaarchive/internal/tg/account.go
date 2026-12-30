package tg

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
)

// Media is the summary tgagent gives of a message's media. ID is Telegram's
// document or photo id (the same file keeps it across chats and forwards);
// it is empty only for an older tgagent.
type Media struct {
	Type     string  `json:"type"`
	ID       string  `json:"id,omitempty"`
	Filename string  `json:"filename,omitempty"`
	Mime     string  `json:"mime,omitempty"`
	Size     int64   `json:"size,omitempty"`
	Duration float64 `json:"duration,omitempty"`
	Width    int     `json:"width,omitempty"`
	Height   int     `json:"height,omitempty"`
}

// Button is one keyboard button.
type Button struct {
	Row  int    `json:"row"`
	Col  int    `json:"col"`
	Text string `json:"text"`
	Kind string `json:"kind"`
	URL  string `json:"url,omitempty"`
}

// Markup is a message's reply markup.
type Markup struct {
	Kind string     `json:"kind"`
	Rows [][]Button `json:"rows,omitempty"`
}

// Link is a text link or a plain url of a message body. Offset and Length are
// UTF-16 code units, as Telegram counts them; Text is the linked words.
type Link struct {
	Text   string `json:"text"`
	URL    string `json:"url"`
	Offset int    `json:"offset"`
	Length int    `json:"length"`
}

// Message is one message. Everything in it came from other people.
type Message struct {
	ID     int     `json:"id"`
	Out    bool    `json:"out"`
	Text   string  `json:"text,omitempty"`
	Media  *Media  `json:"media,omitempty"`
	Markup *Markup `json:"reply_markup,omitempty"`
	// Links are the links of the text; an older tgagent sends none.
	Links   []Link `json:"links,omitempty"`
	Service string `json:"service,omitempty"`
	// GroupedID is the album id shared by the messages of one album.
	GroupedID string `json:"grouped_id,omitempty"`
	// NoForwards is Telegram's protected-content flag (message or chat).
	NoForwards bool `json:"noforwards,omitempty"`
}

// IsFile reports whether the message carries a video or a document, the only
// things the archive keeps.
func (m Message) IsFile() bool {
	return m.Media != nil && (m.Media.Type == "video" || m.Media.Type == "document")
}

// Buttons lists the inline buttons in reading order.
func (m Message) Buttons() []Button {
	if m.Markup == nil || m.Markup.Kind != "inline" {
		return nil
	}
	var out []Button
	for _, row := range m.Markup.Rows {
		out = append(out, row...)
	}
	return out
}

// Account is one tgagent account used for one kind of work.
type Account struct {
	C    Caller
	Name string
}

func (a Account) do(ctx context.Context, tool string, args, out any) error {
	raw, err := a.C.Call(ctx, a.Name, tool, args)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("tg: %s: unreadable result: %w", tool, err)
	}
	return nil
}

// ReadMessages reads a page, newest first: messages newer than minID, or
// older than offsetID, whichever is set.
func (a Account) ReadMessages(ctx context.Context, peer string, limit, offsetID, minID int) ([]Message, error) {
	var out struct {
		Messages []Message `json:"messages"`
	}
	err := a.do(ctx, "read_messages", map[string]any{"peer": peer, "limit": limit, "offset_id": offsetID, "min_id": minID}, &out)
	return out.Messages, err
}

// GetMessage reads one message.
func (a Account) GetMessage(ctx context.Context, peer string, id int) (Message, error) {
	var out struct {
		Message Message `json:"message"`
	}
	err := a.do(ctx, "get_message", map[string]any{"peer": peer, "id": id}, &out)
	return out.Message, err
}

// WaitFor waits up to seconds for a new or edited incoming message after
// afterID. It returns nil when nothing came.
func (a Account) WaitFor(ctx context.Context, peer string, afterID, seconds int) (*Message, error) {
	var out struct {
		TimedOut bool     `json:"timed_out"`
		Message  *Message `json:"message"`
	}
	err := a.do(ctx, "wait_for_message", map[string]any{"peer": peer, "after_id": afterID, "timeout_seconds": seconds}, &out)
	if err != nil || out.TimedOut {
		return nil, err
	}
	return out.Message, nil
}

// Send sends a text to one peer and returns the new message id. Not idempotent.
func (a Account) Send(ctx context.Context, peer, text string) (int, error) {
	var out struct {
		MessageID int `json:"message_id"`
	}
	err := a.do(ctx, "send_message", map[string]any{"peer": peer, "text": text}, &out)
	return out.MessageID, err
}

// Join joins a public channel or a private invite. Not idempotent.
func (a Account) Join(ctx context.Context, target string) error {
	return a.do(ctx, "join", map[string]any{"target": target}, nil)
}

// Click presses an inline button by its exact text. Not idempotent.
func (a Account) Click(ctx context.Context, peer string, msgID int, text string) error {
	return a.do(ctx, "click_button", map[string]any{"peer": peer, "message_id": msgID, "text": text}, nil)
}

// Forward forwards messages to one destination and returns their new ids.
// Not idempotent: a repeat posts the files twice.
func (a Account) Forward(ctx context.Context, from, to string, ids []int) ([]int, error) {
	var out struct {
		New []int `json:"new_message_ids"`
	}
	err := a.do(ctx, "forward_messages", map[string]any{"from_peer": from, "to_peer": to, "message_ids": ids}, &out)
	return out.New, err
}

// ChatPeer is the peer string for a numeric chat id.
func ChatPeer(id int64) string { return strconv.FormatInt(id, 10) }
