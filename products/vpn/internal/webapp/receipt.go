package webapp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	_ "image/jpeg" // decoders of the pictures a receipt may be
	_ "image/png"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"
	_ "golang.org/x/image/webp"

	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
)

const (
	maxReceipt = 5 << 20
	// uploadWait is how long a slow connection gets to send a receipt.
	uploadWait = 2 * time.Minute
	// the largest picture believed, and what Telegram takes as a photo
	maxSide, maxPixels   = 20000, 50_000_000
	photoSides, photoAsk = 10000, 20
)

type picture struct {
	format        string
	width, height int
}

// sniff reads what the bytes are by their content: jpeg, png or webp whose
// header decodes to a believable size.
func sniff(data []byte) (picture, bool) {
	want := ""
	switch {
	case bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}):
		want = "jpeg"
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		want = "png"
	case len(data) > 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		want = "webp"
	default:
		return picture{}, false
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || format != want || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxSide || cfg.Height > maxSide ||
		cfg.Width*cfg.Height > maxPixels {
		return picture{}, false
	}
	return picture{format, cfg.Width, cfg.Height}, true
}

// openPayment is the {id} card payment of the caller still waiting for its
// receipt; false: it was answered.
func (a *app) openPayment(c *call) (store.Payment, bool) {
	id, ok := a.id(c)
	if !ok {
		return store.Payment{}, false
	}
	p, err := a.Store.Payment(c.ctx, id)
	switch {
	case errors.Is(err, store.ErrNotFound), err == nil && p.UserID != c.user:
		a.fail(c, http.StatusNotFound, "not_found")
		return p, false
	case err != nil:
		a.broken(c, "payment", err)
		return p, false
	case p.Method != store.MethodCard || p.Status != store.PayPending || p.ReceiptFile != "":
		a.fail(c, http.StatusConflict, "closed")
		return p, false
	}
	return p, true
}

func (a *app) receipt(c *call) {
	p, ok := a.openPayment(c)
	if !ok {
		return
	}
	if !a.uploads.Allow(userKey(c.user)) {
		a.fail(c, http.StatusTooManyRequests, "rate_limited")
		return
	}
	select {
	case a.reading <- struct{}{}:
		defer func() { <-a.reading }()
	default:
		a.fail(c, http.StatusTooManyRequests, "rate_limited")
		return
	}
	data, pic, ok := a.upload(c)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.ctx), paidWait)
	defer cancel()
	c.ctx = ctx
	a.submit(c, p, data, pic)
}

// upload reads the picture; false: it was refused.
func (a *app) upload(c *call) ([]byte, picture, bool) {
	// The server's own read limit is too short for a slow line. A writer that
	// cannot move it (a test's) keeps the one it has.
	_ = http.NewResponseController(c.w).SetReadDeadline(time.Now().Add(uploadWait))
	data, err := io.ReadAll(http.MaxBytesReader(c.w, c.r.Body, maxReceipt))
	var over *http.MaxBytesError
	switch {
	case errors.As(err, &over):
		a.fail(c, http.StatusRequestEntityTooLarge, "too_large")
		return nil, picture{}, false
	case err != nil:
		a.fail(c, http.StatusBadRequest, "bad_request")
		return nil, picture{}, false
	}
	pic, ok := sniff(data)
	if !ok {
		a.fail(c, http.StatusUnsupportedMediaType, "bad_file")
	}
	return data, pic, ok
}

// submit puts the picture in the customer's own chat, which gives it a file id,
// and submits that as the bot does with a photo sent to it.
func (a *app) submit(c *call, p store.Payment, data []byte, pic picture) {
	fileID, kind, err := a.post(c.ctx, c.user, data, pic)
	switch {
	case cannotWrite(err):
		a.fail(c, http.StatusConflict, "start_bot")
		return
	case err != nil:
		a.broken(c, "receipt upload", err)
		return
	}
	// Telegram gives every upload a new id, so the same picture is known by its
	// own digest.
	sum := sha256.Sum256(data)
	got, err := a.Sales.SubmitReceipt(c.ctx, p.ID, c.user, fileID, "sha256-"+hex.EncodeToString(sum[:]), kind)
	switch {
	case errors.Is(err, sales.ErrDuplicate):
		a.fail(c, http.StatusConflict, "duplicate_receipt")
		return
	case errors.Is(err, sales.ErrNotYours):
		a.fail(c, http.StatusConflict, "closed")
		return
	case err != nil:
		a.broken(c, "receipt", err)
		return
	}
	a.Bot.ReceiptReceived(c.ctx, c.user, got)
	o, err := a.Store.Order(c.ctx, got.OrderID)
	if err != nil {
		a.broken(c, "order", err)
		return
	}
	a.answerOrder(c, o)
}

// post sends the picture as a photo when Telegram takes it as one, else as a
// file, and returns its file id.
func (a *app) post(ctx context.Context, chat int64, data []byte, pic picture) (fileID, kind string, err error) {
	name := "receipt." + strings.Replace(pic.format, "jpeg", "jpg", 1)
	wide := pic.width > photoAsk*pic.height || pic.height > photoAsk*pic.width
	if pic.format != "webp" && !wide && pic.width+pic.height <= photoSides {
		m, err := a.Files.SendPhoto(ctx, chat, name, data, "", nil)
		var api *tg.APIError
		switch {
		case err == nil && len(m.Photo) > 0:
			return m.Photo[len(m.Photo)-1].FileID, "photo", nil
		case cannotWrite(err):
			return "", "", err
		case err != nil && (!errors.As(err, &api) || api.Code != http.StatusBadRequest):
			return "", "", err
		}
	}
	m, err := a.Files.SendDocument(ctx, chat, name, data, "")
	if err != nil {
		return "", "", err
	}
	if m.Document == nil {
		return "", "", errors.New("webapp: telegram returned no file")
	}
	return m.Document.FileID, "document", nil
}

// cannotWrite: the customer never started the bot, or blocked it.
func cannotWrite(err error) bool {
	var api *tg.APIError
	return errors.As(err, &api) && (api.Code == http.StatusForbidden ||
		strings.Contains(strings.ToLower(api.Description), "chat not found"))
}

func userKey(user int64) string { return strconv.FormatInt(user, 10) }
