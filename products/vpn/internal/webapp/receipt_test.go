package webapp_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"net/http"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"
)

func pngFile(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	must(t, png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))))
	return b.Bytes()
}

// claimed is a PNG header that says it is w by h.
func claimed(w, h uint32) []byte {
	ihdr := binary.BigEndian.AppendUint32([]byte("IHDR"), w)
	ihdr = binary.BigEndian.AppendUint32(ihdr, h)
	ihdr = append(ihdr, 8, 0, 0, 0, 0)
	out := binary.BigEndian.AppendUint32([]byte("\x89PNG\r\n\x1a\n"), 13)
	out = append(out, ihdr...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(ihdr))
}

// cardPaymentOf opens a card payment and returns where its receipt goes.
func (r *rig) cardPaymentOf(user int64, key string) string {
	r.t.Helper()
	o := r.order(user, key)
	got := r.as(user, "POST", fmt.Sprintf("orders/%d/pay", o), map[string]string{"method_id": "card"})
	r.expect(got, 200, "")
	card := got.body["card"].(map[string]any)
	return fmt.Sprintf("payments/%d/receipt", int64(card["payment_id"].(float64)))
}

func TestReceiptRefusesWhatIsNoPicture(t *testing.T) {
	r := newRig(t)
	r.set("card_number", "6037990000000000")
	path := r.cardPaymentOf(alice, "card-key-01")
	for name, c := range map[string]struct {
		data   []byte
		status int
		code   string
	}{
		"empty":      {[]byte{}, 415, "bad_file"},
		"text":       {[]byte("<svg onload=alert(1)>"), 415, "bad_file"},
		"only magic": {[]byte("\xff\xd8\xff garbage"), 415, "bad_file"},
		"bomb":       {claimed(100000, 100000), 415, "bad_file"},
		"gif":        {[]byte("GIF89a\x01\x00\x01\x00"), 415, "bad_file"},
		"oversized":  {append(pngFile(t, 10, 10), make([]byte, 5<<20)...), 413, "too_large"},
	} {
		r.tick(time.Minute) // the upload limit
		got := r.as(alice, "POST", path, c.data)
		if got.status != c.status || got.code() != c.code {
			t.Errorf("%s: %d %s", name, got.status, got.raw)
		}
	}
	if len(r.tg.photos)+len(r.tg.docs) != 0 {
		t.Fatal("a refused file reached Telegram")
	}
}

func TestReceiptGoesToTheCustomersOwnChatOnce(t *testing.T) {
	r := newRig(t)
	r.set("card_number", "6037990000000000")
	path := r.cardPaymentOf(alice, "card-key-02")
	file := pngFile(t, 300, 400)

	r.tg.fail = &tg.APIError{Code: http.StatusForbidden, Description: "bot was blocked by the user"}
	r.expect(r.as(alice, "POST", path, file), 409, "start_bot")
	r.tg.fail = nil

	got := r.as(alice, "POST", path, file)
	r.expect(got, 200, "")
	if len(r.tg.photos) != 1 || r.tg.photos[0] != alice || len(r.chat.receipts) != 1 {
		t.Fatalf("photos %v, told %d", r.tg.photos, len(r.chat.receipts))
	}
	r.expect(r.as(alice, "POST", path, file), 409, "closed")

	second := r.cardPaymentOf(eve, "card-key-03")
	r.expect(r.as(eve, "POST", second, file), 409, "duplicate_receipt")
}

func TestUploadsAreLimited(t *testing.T) {
	r := newRig(t)
	r.set("card_number", "6037990000000000")
	path := r.cardPaymentOf(alice, "card-key-04")
	r.tick(time.Hour)
	delete(r.tokens, alice)
	r.login(alice)
	last := 0
	for range 8 {
		last = r.as(alice, "POST", path, []byte("nonsense")).status
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("never limited: %d", last)
	}
}
