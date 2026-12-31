package daftar

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func openTmp(t *testing.T) (*Registry, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "daftar", "registry.log")
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r, path
}

// Records go in one after another, in order, chained.
func TestAppendSequentialChain(t *testing.T) {
	r, _ := openTmp(t)
	var prev string
	for i := 1; i <= 5; i++ {
		e, err := r.Append("creator", "plan.change", fmt.Sprintf("instance-%d", i), "cpu 2 -> 4")
		if err != nil {
			t.Fatal(err)
		}
		if e.Seq != uint64(i) {
			t.Fatalf("seq = %d, want %d", e.Seq, i)
		}
		if i > 1 && e.PrevHash != prev {
			t.Fatalf("seq %d prev_hash not chained", i)
		}
		prev = e.Hash
	}
	n, head, err := r.Verify()
	if err != nil || n != 5 || head != prev {
		t.Fatalf("Verify = %d %s %v", n, head, err)
	}
	if got := r.Query(Filter{Action: "plan.change", Text: "instance-3"}); len(got) != 1 || got[0].Seq != 3 {
		t.Fatalf("Query = %+v", got)
	}
	if got := r.Query(Filter{Limit: 2}); len(got) != 2 || got[0].Seq != 4 {
		t.Fatalf("Query limit = %+v", got)
	}
}

// Editing a previous record is detected, and the file refuses to open.
func TestTamperedPreviousRecordDetected(t *testing.T) {
	r, path := openTmp(t)
	for i := 0; i < 3; i++ {
		if _, err := r.Append("wallet", "debit", "user-1", "amount 10 TON"); err != nil {
			t.Fatal(err)
		}
	}
	r.Close()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Attacker quietly changes the amount in the first record.
	forged := strings.Replace(string(raw), "amount 10 TON", "amount 99 TON", 1)
	if forged == string(raw) {
		t.Fatal("test setup: nothing replaced")
	}
	if err := os.WriteFile(path, []byte(forged), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = Open(path)
	var te *TamperError
	if !errors.As(err, &te) || te.Seq != 1 {
		t.Fatalf("Open on tampered file = %v, want TamperError at seq 1", err)
	}
}

// Deleting a previous record breaks the chain and is detected.
func TestDeletedPreviousRecordDetected(t *testing.T) {
	r, path := openTmp(t)
	for i := 0; i < 3; i++ {
		if _, err := r.Append("ads", "settle", "campaign-1", "ok"); err != nil {
			t.Fatal(err)
		}
	}
	r.Close()
	raw, _ := os.ReadFile(path)
	lines := strings.SplitAfter(string(raw), "\n")
	kept := lines[0] + lines[2] // middle record removed
	if err := os.WriteFile(path, []byte(kept), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("Open accepted a file with a deleted record")
	}
}

// Data survives a restart: close, reopen, everything is still there
// and the chain continues from the same head.
func TestRestartKeepsData(t *testing.T) {
	r, path := openTmp(t)
	e1, _ := r.Append("panel", "admin.add", "user-7", "role operator")
	r.Close()

	r2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Close()
	if got := r2.Query(Filter{}); len(got) != 1 || got[0].Hash != e1.Hash {
		t.Fatalf("after restart = %+v", got)
	}
	e2, err := r2.Append("panel", "admin.remove", "user-7", "role operator")
	if err != nil {
		t.Fatal(err)
	}
	if e2.Seq != 2 || e2.PrevHash != e1.Hash {
		t.Fatalf("chain did not continue: %+v", e2)
	}
	if n, _, err := r2.Verify(); err != nil || n != 2 {
		t.Fatalf("Verify = %d %v", n, err)
	}
}

// Delete and edit are refused by the API itself.
func TestDeleteAndUpdateRefused(t *testing.T) {
	r, _ := openTmp(t)
	if _, err := r.Append("nil", "note", "owner", "hello"); err != nil {
		t.Fatal(err)
	}
	if err := r.Delete(1); !errors.Is(err, ErrImmutable) {
		t.Fatalf("Delete = %v", err)
	}
	if err := r.Update(1, "changed"); !errors.Is(err, ErrImmutable) {
		t.Fatalf("Update = %v", err)
	}
	if n, _, err := r.Verify(); err != nil || n != 1 {
		t.Fatalf("Verify = %d %v", n, err)
	}
}

// Secrets never enter the registry; empty actor/action refused.
func TestSecretAndInvalidRefused(t *testing.T) {
	r, _ := openTmp(t)
	for _, d := range []string{
		"token=abc123", "password: hunter2", "api_key = xyz",
		"bot " + "123456789" + ":" + "FAKEFAKEFAKEFAKEFAKEFAKEFAKEFAKE" + "",
	} {
		if _, err := r.Append("creator", "x", "y", d); !errors.Is(err, ErrSecret) {
			t.Fatalf("detail %q: err = %v, want ErrSecret", d, err)
		}
	}
	if _, err := r.Append("", "x", "y", "z"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty actor: %v", err)
	}
	if n, _, _ := r.Verify(); n != 0 {
		t.Fatalf("refused records were stored: %d", n)
	}
}

// Many reporters at once: every record lands exactly once, in order.
func TestConcurrentAppend(t *testing.T) {
	r, _ := openTmp(t)
	const workers, each = 10, 20
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < each; i++ {
				if _, err := r.Append(fmt.Sprintf("svc-%d", w), "tick", "s", "ok"); err != nil {
					t.Error(err)
				}
			}
		}(w)
	}
	wg.Wait()
	n, _, err := r.Verify()
	if err != nil || n != workers*each {
		t.Fatalf("Verify = %d %v, want %d", n, err, workers*each)
	}
	seen := map[uint64]bool{}
	for _, e := range r.Query(Filter{}) {
		if seen[e.Seq] {
			t.Fatalf("duplicate seq %d", e.Seq)
		}
		seen[e.Seq] = true
	}
}

// A second process/writer is refused while the registry is open.
func TestSecondWriterRefused(t *testing.T) {
	_, path := openTmp(t)
	if _, err := Open(path); !errors.Is(err, ErrLocked) {
		t.Fatalf("second Open = %v, want ErrLocked", err)
	}
}

// A crash-torn tail (never acknowledged) is dropped on open; every
// complete record before it survives and the chain continues.
func TestTornTailRecovered(t *testing.T) {
	r, path := openTmp(t)
	if _, err := r.Append("edge", "node.add", "edge-1", "ok"); err != nil {
		t.Fatal(err)
	}
	r.Close()
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(`{"seq":2,"actor":"edge","act`) // torn mid-write, no newline
	f.Close()

	r2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Close()
	if r2.Recovered() == 0 {
		t.Fatal("torn tail not reported")
	}
	e, err := r2.Append("edge", "node.add", "edge-2", "ok")
	if err != nil || e.Seq != 2 {
		t.Fatalf("append after recovery = %+v %v", e, err)
	}
	if n, _, err := r2.Verify(); err != nil || n != 2 {
		t.Fatalf("Verify = %d %v", n, err)
	}
}
