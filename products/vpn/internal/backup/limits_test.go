package backup_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/backup"
	"github.com/mrjvadi/products/vpn/internal/store"
)

type blocking struct{ started, free chan struct{} }

func (b blocking) SendBackup(context.Context, int64, string, []byte, string) error {
	close(b.started)
	<-b.free
	return nil
}

func TestOnlyOneBackupExistsAtATime(t *testing.T) {
	ctx := context.Background()
	st, _ := setup(t)
	now := time.Now()
	if err := st.SetBackupConfig(ctx, 6, passphrase); err != nil {
		t.Fatal(err)
	}
	b := blocking{make(chan struct{}), make(chan struct{})}
	s := service(st, &outbox{}, &now)
	s.Sender = b
	done := make(chan struct{})
	go func() { s.SendDue(ctx); close(done) }()
	<-b.started
	if _, _, err := s.Make(ctx); !errors.Is(err, backup.ErrBusy) || !backup.Running() {
		t.Fatal(err)
	}
	close(b.free)
	<-done
	if _, _, err := s.Make(ctx); err != nil {
		t.Fatal(err)
	}
}

// A claim that is never finished is what a killed process leaves behind.
func TestAnAttemptThatDiedIsCountedBackedOffAndFinallyStopped(t *testing.T) {
	ctx := context.Background()
	st, _ := setup(t)
	now := time.Now()
	if err := st.SetBackupConfig(ctx, 6, passphrase); err != nil {
		t.Fatal(err)
	}
	claim := func(after time.Duration) bool {
		now = now.Add(after)
		ok, err := st.ClaimBackup(ctx, now, 15*time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !claim(0) || claim(16*time.Minute) || !claim(45*time.Minute) {
		t.Fatal("after one death: an hour")
	}
	if claim(23*time.Hour) || !claim(2*time.Hour) {
		t.Fatal("after two: a day")
	}
	if claim(30 * 24 * time.Hour) {
		t.Fatal("still trying after three")
	}
	c, err := st.BackupConfig(ctx)
	if err != nil || c.Unfinished != store.MaxUnfinished {
		t.Fatal(c, err)
	}
	if err := st.SetBackupConfig(ctx, 6, ""); err != nil {
		t.Fatal(err)
	}
	if !claim(16 * time.Minute) {
		t.Fatal("saving the settings did not allow it again")
	}
	if err := st.FinishBackup(ctx, now, ""); err != nil {
		t.Fatal(err)
	}
	if c, _ := st.BackupConfig(ctx); c.Unfinished != 0 || c.LastSentAt == nil {
		t.Fatalf("%+v", c)
	}
}
