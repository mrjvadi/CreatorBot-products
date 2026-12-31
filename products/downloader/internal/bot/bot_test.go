package bot

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/products/downloader/internal/ads"
	"github.com/mrjvadi/products/downloader/internal/bus"
	"github.com/mrjvadi/products/downloader/internal/cache"
	"github.com/mrjvadi/products/downloader/internal/domain"
	"github.com/mrjvadi/products/downloader/internal/payments"
	"github.com/mrjvadi/products/downloader/internal/queue"
	"github.com/mrjvadi/products/downloader/internal/quota"
	"github.com/mrjvadi/products/downloader/internal/resolver"
	"github.com/mrjvadi/products/downloader/internal/service"
	"github.com/mrjvadi/products/downloader/internal/store"
)

// fakeSender records every Bot API call in order.
type fakeSender struct {
	mu      sync.Mutex
	events  []string
	answers []string
	sent    []Message
	edited  []Message
	files   []FileDelivery
	seq     int64
}

func (f *fakeSender) Send(chatID int64, m Message) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
	f.events = append(f.events, "send")
	f.sent = append(f.sent, m)
	return f.seq, nil
}
func (f *fakeSender) Edit(chatID, msgID int64, m Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, "edit")
	f.edited = append(f.edited, m)
	return nil
}
func (f *fakeSender) AnswerCallback(id, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, "answer")
	f.answers = append(f.answers, text)
	return nil
}
func (f *fakeSender) SendFile(chatID int64, d FileDelivery) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, "file")
	f.files = append(f.files, d)
	return "file-1", nil
}
func (f *fakeSender) snapshot() ([]string, []Message, []Message, []FileDelivery) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.events...), append([]Message{}, f.sent...),
		append([]Message{}, f.edited...), append([]FileDelivery{}, f.files...)
}

// lastButtons returns buttons of the most recent send/edit.
func (f *fakeSender) lastButtons() [][]Button {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.edited) > 0 && (len(f.sent) == 0 || f.events[len(f.events)-1] == "edit") {
		return f.edited[len(f.edited)-1].Buttons
	}
	return f.sent[len(f.sent)-1].Buttons
}

func findData(rows [][]Button, actionPart string) string {
	for _, row := range rows {
		for _, b := range row {
			if strings.Contains(b.Data, "."+actionPart) {
				return b.Data
			}
		}
	}
	return ""
}

func newBot(t *testing.T) (*Bot, *fakeSender, *service.Service) {
	t.Helper()
	sh := service.NewShared(store.New(), quota.New(),
		queue.New(queue.Config{Workers: 2, Capacity: 50, Retries: 1}),
		cache.NewMediaCache(time.Hour, 100), cache.NewFileIDCache(),
		resolver.NewMock(), &bus.Mock{})
	t.Cleanup(sh.Queue.Close)
	svc := service.New("inst-a", domain.PlanFree, sh,
		payments.NewFake(map[int64]int64{1: 5000}), &ads.Mock{Allowed: true})
	fs := &fakeSender{}
	return &Bot{Svc: svc, Sender: fs}, fs, svc
}

func TestNavigationEditsAndAnswersFirst(t *testing.T) {
	b, fs, _ := newBot(t)
	ctx := context.Background()
	b.HandleMessage(ctx, 1, 1, "/start", "fa")
	quotaData := findData(fs.lastButtons(), "quota")
	if quotaData == "" {
		t.Fatal("no quota button on home")
	}
	before, _, _, _ := fs.snapshot()
	b.HandleCallback(ctx, "cb1", 1, 1, 1, quotaData)
	events, sent, edited, _ := fs.snapshot()
	newEvents := events[len(before):]
	if len(newEvents) < 2 || newEvents[0] != "answer" || newEvents[1] != "edit" {
		t.Fatalf("callback must answer first then edit, got %v", newEvents)
	}
	if len(sent) != 1 {
		t.Fatalf("navigation sent a new message: %d sends", len(sent))
	}
	if len(edited) != 1 || !strings.Contains(edited[0].Text, "سهمیه") {
		t.Fatalf("quota page not edited in: %+v", edited)
	}
}

func TestForgedAndStaleCallbackRejected(t *testing.T) {
	b, fs, svc := newBot(t)
	ctx := context.Background()
	b.HandleMessage(ctx, 1, 1, "/start", "en")
	// Forged nonce trying to pay.
	b.HandleCallback(ctx, "cbX", 1, 1, 1, "dl1.deadbeef.pay.pro.12.attempt")
	if svc.Shared.Store.TierOf("inst-a", 1) != domain.TierFree {
		t.Fatal("forged callback granted subscription")
	}
	// Garbage data.
	b.HandleCallback(ctx, "cbY", 1, 1, 1, "garbage")
	// Stale menu: open quota (rotates nonce), then tap old home button.
	plansData := findData(fs.lastButtons(), "plans")
	quotaData := findData(fs.lastButtons(), "quota")
	b.HandleCallback(ctx, "cb1", 1, 1, 1, quotaData)
	_, _, editedBefore, _ := fs.snapshot()
	b.HandleCallback(ctx, "cb2", 1, 1, 1, plansData) // stale now
	_, _, editedAfter, _ := fs.snapshot()
	if len(editedAfter) != len(editedBefore) {
		t.Fatal("stale callback performed an action")
	}
	// Another user's tap with user 1's nonce is also rejected.
	b.HandleMessage(ctx, 1, 1, "/start", "en")
	d := findData(fs.lastButtons(), "quota")
	b.HandleCallback(ctx, "cb3", 2, 2, 1, d)
	_, _, edited2, _ := fs.snapshot()
	if len(edited2) != len(editedAfter) {
		t.Fatal("cross-user callback performed an action")
	}
}

func TestDownloadDeliversFileAsNewMessage(t *testing.T) {
	b, fs, _ := newBot(t)
	ctx := context.Background()
	b.HandleMessage(ctx, 1, 1, "https://www.instagram.com/reel/AAAAA11111/", "fa")
	b.WaitIdle()
	events, _, edited, files := fs.snapshot()
	if len(files) != 1 {
		t.Fatalf("files=%d events=%v", len(files), events)
	}
	if !strings.Contains(files[0].Caption, "@demo.owner") ||
		!strings.Contains(files[0].Caption, "instagram.com/reel/AAAAA11111") {
		t.Fatalf("caption missing source: %q", files[0].Caption)
	}
	// Processing message neutralised by edit; report button under file.
	if len(edited) == 0 || !strings.Contains(edited[len(edited)-1].Text, "آماده") {
		t.Fatalf("processing message not finalised: %+v", edited)
	}
	if findData(files[0].Buttons, "report") == "" {
		t.Fatal("no report button under delivered file")
	}
	// Report tap records a takedown.
	b.HandleCallback(ctx, "cbR", 1, 1, 9, findData(files[0].Buttons, "report"))
	if len(b.Svc.Shared.Store.Takedowns("inst-a")) != 1 {
		t.Fatal("report did not create takedown")
	}
}

func TestBuyFlowReceiptIsNewMessage(t *testing.T) {
	b, fs, svc := newBot(t)
	ctx := context.Background()
	b.HandleMessage(ctx, 1, 1, "/start", "en")
	tap := func(part string) {
		d := findData(fs.lastButtons(), part)
		if d == "" {
			t.Fatalf("button %q not found", part)
		}
		b.HandleCallback(ctx, "cb", 1, 1, 1, d)
	}
	tap("plans")
	tap("buy.pro")
	tap("confirm.pro.1")
	_, sentBefore, _, _ := fs.snapshot()
	tap("pay")
	_, sentAfter, _, _ := fs.snapshot()
	if svc.Shared.Store.TierOf("inst-a", 1) != domain.TierPro {
		t.Fatal("pro not granted after payment")
	}
	if len(sentAfter) != len(sentBefore)+1 {
		t.Fatal("receipt was not a new message")
	}
	if !strings.Contains(sentAfter[len(sentAfter)-1].Text, "rcpt-") {
		t.Fatalf("receipt missing id: %q", sentAfter[len(sentAfter)-1].Text)
	}
}

func TestPremiumFallback(t *testing.T) {
	b, fs, _ := newBot(t)
	ctx := context.Background()
	// Non-premium: no style, no custom emoji, same meaning.
	b.HandleMessage(ctx, 1, 1, "/start", "en")
	_, sent, _, _ := fs.snapshot()
	if sent[0].CustomEmojiID != "" {
		t.Fatal("custom emoji without premium")
	}
	for _, row := range sent[0].Buttons {
		for _, btn := range row {
			if btn.Style != "" {
				t.Fatal("button style without premium/API support")
			}
		}
	}
	// Premium + API support: style + custom emoji appear.
	b.Premium, b.SupportsButtonStyle, b.PremiumEmojiID = true, true, "emoji-1"
	b.HandleMessage(ctx, 1, 1, "/start", "en")
	_, sent, _, _ = fs.snapshot()
	last := sent[len(sent)-1]
	if last.CustomEmojiID != "emoji-1" || last.Buttons[0][0].Style == "" {
		t.Fatal("premium appearance not applied when supported")
	}
}

func TestBadLinkAndHistoryPagination(t *testing.T) {
	b, fs, _ := newBot(t)
	ctx := context.Background()
	b.HandleMessage(ctx, 1, 1, "https://example.com/reel/AAAAA11111/", "en")
	_, sent, _, _ := fs.snapshot()
	if !strings.Contains(sent[len(sent)-1].Text, "not an Instagram link") {
		t.Fatalf("bad link message: %q", sent[len(sent)-1].Text)
	}
	// Empty history page edits with guidance, no dead end.
	b.HandleMessage(ctx, 1, 1, "/start", "en")
	d := findData(fs.lastButtons(), "history")
	b.HandleCallback(ctx, "cb", 1, 1, 1, d)
	_, _, edited, _ := fs.snapshot()
	if !strings.Contains(edited[len(edited)-1].Text, "No downloads yet") {
		t.Fatalf("empty history: %q", edited[len(edited)-1].Text)
	}
}
