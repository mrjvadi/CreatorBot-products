package ledger

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mrjvadi/products/ai-credit/internal/model"
)

func TestPersistentLedgerSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.json")
	l := New(nil)
	l.Grant("inst-a", 7, model.TierChatLight, 3, model.SourceMonthlyPool, "g1", time.Time{})
	if _, err := l.Reserve(ReserveRequest{InstanceID: "inst-a", Key: "k1", UserID: 7, Tier: model.TierChatLight}); err != nil {
		t.Fatal(err)
	}
	if err := l.Save(path); err != nil {
		t.Fatal(err)
	}
	l2, err := Load(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if bal := l2.Balance("inst-a", 7, model.TierChatLight); bal != 2 {
		t.Fatalf("balance after restart = %d, want 2", bal)
	}
	// Refund after restart restores the exact lot.
	if err := l2.Refund("inst-a", "k1"); err != nil {
		t.Fatal(err)
	}
	if bal := l2.Balance("inst-a", 7, model.TierChatLight); bal != 3 {
		t.Fatalf("balance after refund = %d, want 3", bal)
	}
	// Grant idempotency survives restart.
	if l2.Grant("inst-a", 7, model.TierChatLight, 3, model.SourceMonthlyPool, "g1", time.Time{}) {
		t.Fatal("duplicate grant after restart minted credit")
	}
	// Corrupt snapshot fails closed.
	_ = os.WriteFile(path, []byte("{bad"), 0o600)
	if _, err := Load(path, nil); err == nil {
		t.Fatal("corrupt snapshot accepted")
	}
}
