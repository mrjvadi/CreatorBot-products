package bot

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/downloader/internal/domain"
)

// Court P0: a forged pay callback carrying the current menu nonce must
// not bypass the confirmation screen or charge anything.
func TestCourtForgedPayWithCurrentNonceDoesNotCharge(t *testing.T) {
	b, fs, svc := newBot(t)
	ctx := context.Background()
	b.HandleMessage(ctx, 1, 1, "/start", "fa")
	quota := findData(fs.lastButtons(), "quota") // carries current nonce
	nonce := strings.Split(quota, ".")[1]
	b.HandleCallback(ctx, "cbF", 1, 1, 1, "dl1."+nonce+".pay.pro.12.invented")
	// Legacy forged shape too.
	b.HandleCallback(ctx, "cbF2", 1, 1, 1, "dl1."+nonce+".pay.inventedtoken")
	if svc.Shared.Store.TierOf("inst-a", 1) != domain.TierFree {
		t.Fatal("forged pay granted subscription")
	}
	_, sent, _, _ := fs.snapshot()
	found := false
	for _, m := range sent {
		if strings.Contains(m.Text, "قدیمی") && findData(m.Buttons, "home") != "" {
			found = true
		}
	}
	if !found {
		t.Fatal("forged pay must show stale note with a Home button, not silence")
	}
}

// Court P0: stale menu gets exactly one answer with visible text plus
// a fresh home message.
func TestCourtStaleMenuSingleVisibleAnswer(t *testing.T) {
	b, fs, _ := newBot(t)
	ctx := context.Background()
	b.HandleMessage(ctx, 1, 1, "/start", "fa")
	plans := findData(fs.lastButtons(), "plans")
	quota := findData(fs.lastButtons(), "quota")
	b.HandleCallback(ctx, "cb1", 1, 1, 1, quota) // rotates nonce
	before := len(fs.answers)
	b.HandleCallback(ctx, "cb2", 1, 1, 1, plans) // stale
	if len(fs.answers) != before+1 {
		t.Fatalf("stale tap must be answered exactly once, got %d answers", len(fs.answers)-before)
	}
	if !strings.Contains(fs.answers[len(fs.answers)-1], "قدیمی") {
		t.Fatalf("stale answer text must be visible, got %q", fs.answers[len(fs.answers)-1])
	}
	_, sent, _, _ := fs.snapshot()
	last := sent[len(sent)-1]
	if !strings.Contains(last.Text, "قدیمی") || findData(last.Buttons, "home") == "" {
		t.Fatal("stale tap must send fresh home message")
	}
	// Invalid action is never silent either.
	before = len(fs.answers)
	home := findData(last.Buttons, "home")
	nonce := strings.Split(home, ".")[1]
	b.HandleCallback(ctx, "cb3", 1, 1, 1, "dl1."+nonce+".buy.gold")
	if len(fs.answers) != before+1 || fs.answers[len(fs.answers)-1] == "" {
		t.Fatal("invalid callback must get one visible answer")
	}
}

// Court: wallet top-up path exists from plans and from confirm, and
// the confirm button repeats the amount; pay token works only once.
func TestCourtWalletPathAndOneTimePay(t *testing.T) {
	b, fs, svc := newBot(t)
	ctx := context.Background()
	b.HandleMessage(ctx, 1, 1, "/start", "fa")
	tap := func(part string) string {
		d := findData(fs.lastButtons(), part)
		if d == "" {
			t.Fatalf("button %q not found", part)
		}
		b.HandleCallback(ctx, "cb", 1, 1, 1, d)
		return d
	}
	tap("plans")
	if findData(fs.lastButtons(), "wallet") == "" {
		t.Fatal("plans must offer wallet top-up path")
	}
	tap("wallet")
	_, _, edited, _ := fs.snapshot()
	if !strings.Contains(edited[len(edited)-1].Text, "کیف پول پلتفرم") {
		t.Fatal("wallet page must explain where to top up")
	}
	tap("plans")
	tap("buy.pro")
	tap("confirm.pro.1")
	rows := fs.lastButtons()
	payData := findData(rows, "pay")
	if payData == "" || strings.Contains(payData, "pro") {
		t.Fatalf("pay callback must carry only a token, got %q", payData)
	}
	labelOK := false
	for _, row := range rows {
		for _, btn := range row {
			if btn.Data == payData && strings.Contains(btn.Text, "TON") {
				labelOK = true
			}
		}
	}
	if !labelOK {
		t.Fatal("confirm button must repeat the amount")
	}
	if findData(rows, "wallet") == "" {
		t.Fatal("confirm screen must offer wallet top-up path")
	}
	b.HandleCallback(ctx, "cbP", 1, 1, 1, payData)
	if svc.Shared.Store.TierOf("inst-a", 1) != domain.TierPro {
		t.Fatal("valid pay token must grant pro")
	}
	// Replay of the same pay button: stale, no second charge path.
	b.HandleCallback(ctx, "cbP2", 1, 1, 1, payData)
	if !strings.Contains(fs.answers[len(fs.answers)-1], "قدیمی") {
		t.Fatal("replayed pay must fail as stale")
	}
}
