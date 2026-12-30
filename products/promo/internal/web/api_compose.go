package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/store"
)

// Making a banner's content in the panel. The bot sends it to the admin who is
// writing it, and that private message is the banner's source, so the banner
// engine copies it exactly as it copies one the admin sent the bot.

// Composer sends the preview and reads its file back; *tg.Client implements it.
type Composer interface {
	SendMessageOpts(ctx context.Context, chat int64, text string, o tg.SendOpts) (tg.Message, error)
	SendUpload(ctx context.Context, chat int64, u tg.Upload) (tg.Message, error)
	CopyMessage(ctx context.Context, chat, from, message int64, o tg.CopyOpts) (tg.MessageID, error)
	DownloadFile(ctx context.Context, fileID string, max int64) ([]byte, error)
}

// maxCompose is the largest request: the file and the banner beside it.
const maxCompose = posterv1.MaxMediaSize + 128<<10

// composeInput is the "banner" part of the multipart request; the file, if
// any, is the "file" part.
type composeInput struct {
	Name     string            `json:"name"`
	Text     string            `json:"text"`
	Entities []banner.Entity   `json:"entities"`
	Buttons  [][]banner.Button `json:"buttons"`
	Premium  bool              `json:"premium"`
	// Kind is the file's: photo, video, animation or document.
	Kind string `json:"kind"`
	// Version and KeepFile are only read when an existing banner's content is
	// replaced; KeepFile leaves the file it has.
	Version  int64 `json:"version"`
	KeepFile bool  `json:"keep_file"`
}

type composed struct {
	in      composeInput
	content banner.Content
	message int64
}

func (h *Handler) composeRoutes(m *http.ServeMux) {
	m.HandleFunc("POST /api/banners/compose", h.composeBanner)
	m.HandleFunc("PUT /api/banners/{id}/content", h.composeContent)
	m.HandleFunc("GET /api/banners/{id}/file", h.bannerFile)
}

func (h *Handler) composeBanner(w http.ResponseWriter, r *http.Request) {
	c, ok := h.compose(w, r, nil)
	if !ok {
		return
	}
	spec := banner.Spec{Name: c.in.Name, Buttons: c.in.Buttons, Premium: c.in.Premium, Content: c.content, StayFullCycle: true}
	b, err := h.Store.CreateBanner(r.Context(), adminOf(r).TelegramID, c.message, spec, adminOf(r).TelegramID)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusCreated, map[string]any{"banner": viewBanner(b)})
}

func (h *Handler) composeContent(w http.ResponseWriter, r *http.Request) {
	id, ok := adID(w, r)
	if !ok || !h.require(w, r, admin.Banners) {
		return
	}
	cur, err := h.Store.Banner(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	// The replies are messages of the chat the banner came from: content sent
	// to somebody else's chat would leave them behind.
	if len(cur.Replies) > 0 && cur.Source != adminOf(r).TelegramID {
		panelapi.Fail(w, http.StatusConflict, "replies_elsewhere")
		return
	}
	c, ok := h.compose(w, r, &cur)
	if !ok {
		return
	}
	spec := banner.Spec{Name: c.in.Name, Buttons: panelapi.List(c.in.Buttons), Content: c.content}
	b, err := h.Store.SetBannerContent(r.Context(), id, c.in.Version, adminOf(r).TelegramID, c.message, spec)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"banner": viewBanner(b)})
}

func invalidField(w http.ResponseWriter, field string) {
	panelapi.Reply(w, http.StatusBadRequest, map[string]string{"error": "invalid", "field": field})
}

// compose reads the request, checks it and sends the preview. cur is the
// banner whose content is replaced, nil for a new one. When ok is false it has
// already answered.
func (h *Handler) compose(w http.ResponseWriter, r *http.Request, cur *store.Banner) (composed, bool) {
	var none composed
	if !h.require(w, r, admin.Banners) {
		return none, false
	}
	if h.Composer == nil {
		panelapi.Fail(w, http.StatusNotImplemented, "unavailable")
		return none, false
	}
	in, file, ok := readCompose(w, r)
	if !ok {
		return none, false
	}
	kept, ok := keptMedia(in, file, cur)
	if !ok {
		invalidField(w, "file")
		return none, false
	}
	if kept != nil {
		in.Kind = kept.Kind
	}
	hasMedia := file != nil || kept != nil
	if field := checkCompose(in, hasMedia); field != "" {
		invalidField(w, field)
		return none, false
	}
	content := banner.Content{Text: in.Text, Entities: in.Entities, Caption: hasMedia && in.Text != "", Media: kept}
	var message int64
	var err error
	if kept != nil {
		message, err = h.recopy(r.Context(), adminOf(r).TelegramID, *cur, in)
	} else {
		var m tg.Message
		m, err = h.preview(r.Context(), adminOf(r).TelegramID, in, file)
		message = m.MessageID
		if file != nil {
			content.Media = &banner.Media{Kind: in.Kind, FileID: fileIDOf(m)}
		}
	}
	if err != nil {
		h.Log.Info("sending a banner preview", "err", err)
		panelapi.Fail(w, http.StatusBadGateway, "preview_failed")
		return none, false
	}
	return composed{in: in, content: content, message: message}, true
}

// keptMedia is the file the banner has, when the edit keeps it; ok is false
// when there is none to keep.
func keptMedia(in composeInput, file []byte, cur *store.Banner) (kept *banner.Media, ok bool) {
	if !in.KeepFile || file != nil {
		return nil, true
	}
	if cur == nil || cur.Content.Media == nil {
		return nil, false
	}
	return cur.Content.Media, true
}

func readCompose(w http.ResponseWriter, r *http.Request) (composeInput, []byte, bool) {
	var in composeInput
	r.Body = http.MaxBytesReader(w, r.Body, maxCompose)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		invalidField(w, "file")
		return in, nil, false
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	dec := json.NewDecoder(strings.NewReader(r.FormValue("banner")))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		invalidField(w, "banner")
		return in, nil, false
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		return in, nil, true // no file
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, posterv1.MaxMediaSize+1))
	if err != nil || len(data) == 0 || len(data) > posterv1.MaxMediaSize {
		invalidField(w, "file")
		return in, nil, false
	}
	return in, data, true
}

// checkCompose names the field that is wrong, "" when all are right.
func checkCompose(in composeInput, hasMedia bool) string {
	c := posterv1.Content{Text: in.Text}
	for _, e := range in.Entities {
		c.Entities = append(c.Entities, posterv1.Entity{Type: e.Type, Offset: e.Offset, Length: e.Length, URL: e.URL,
			Language: e.Language, CustomEmojiID: e.CustomEmojiID})
	}
	if hasMedia {
		if !posterv1.ValidKind(in.Kind) {
			return "kind"
		}
		c.Media = &posterv1.Media{Kind: in.Kind, ID: strings.Repeat("0", 64)}
	}
	if c.Validate() != nil {
		return "text"
	}
	if banner.ValidateButtons(in.Buttons) != nil {
		return "buttons"
	}
	if n := utf8.RuneCountInString(in.Name); strings.TrimSpace(in.Name) != in.Name || n < 1 || n > banner.MaxName {
		return "name"
	}
	return ""
}

func (h *Handler) preview(ctx context.Context, to int64, in composeInput, file []byte) (tg.Message, error) {
	// For a text message the client sends CaptionEntities as entities.
	o := tg.SendOpts{ReplyMarkup: markup(in.Buttons), CaptionEntities: messageEntities(in.Entities)}
	if file == nil {
		return h.Composer.SendMessageOpts(ctx, to, in.Text, o)
	}
	return h.Composer.SendUpload(ctx, to, tg.Upload{Kind: in.Kind, Name: uploadName(in.Kind), Caption: in.Text,
		Content: bytes.NewReader(file), Opts: o})
}

// recopy sends the banner's post again with the new caption and buttons; its
// file stays where Telegram has it.
func (h *Handler) recopy(ctx context.Context, to int64, cur store.Banner, in composeInput) (int64, error) {
	id, err := h.Composer.CopyMessage(ctx, to, cur.Source, cur.Main, tg.CopyOpts{Caption: in.Text, CaptionSet: true,
		CaptionEntities: messageEntities(in.Entities), ReplyMarkup: markup(in.Buttons)})
	return id.MessageID, err
}

func messageEntities(list []banner.Entity) []tg.MessageEntity {
	var out []tg.MessageEntity
	for _, e := range list {
		out = append(out, tg.MessageEntity{Type: e.Type, Offset: e.Offset, Length: e.Length,
			URL: e.URL, Language: e.Language, CustomEmojiID: e.CustomEmojiID})
	}
	return out
}

// uploadName is the file name Telegram is told; it decides how a file is shown.
func uploadName(kind string) string {
	switch kind {
	case "photo":
		return "banner.jpg"
	case "video", "animation":
		return "banner.mp4"
	}
	return "banner.bin"
}

func markup(rows [][]banner.Button) *tg.InlineKeyboardMarkup {
	if len(rows) == 0 {
		return nil
	}
	kb := &tg.InlineKeyboardMarkup{}
	for _, row := range rows {
		var line []tg.InlineKeyboardButton
		for _, b := range row {
			line = append(line, tg.InlineKeyboardButton{Text: b.Text, URL: b.URL, Style: b.Style, IconCustomEmojiID: b.Icon})
		}
		kb.InlineKeyboard = append(kb.InlineKeyboard, line)
	}
	return kb
}

func fileIDOf(m tg.Message) string {
	switch {
	case m.Animation != nil:
		return m.Animation.FileID
	case len(m.Photo) > 0:
		return m.Photo[len(m.Photo)-1].FileID
	case m.Video != nil:
		return m.Video.FileID
	case m.Document != nil:
		return m.Document.FileID
	}
	return ""
}
