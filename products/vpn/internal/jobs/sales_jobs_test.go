package jobs_test

import (
	"context"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

func (r *rig) trial(name string, hours int) store.Service {
	r.t.Helper()
	ctx := context.Background()
	exp := r.now.Add(time.Duration(hours) * time.Hour)
	if _, err := r.drv.CreateUser(ctx, panel.CreateRequest{Username: name, DataLimit: 1 << 30, ExpiresAt: exp}); err != nil {
		r.t.Fatal(err)
	}
	claim, err := r.st.ClaimTrial(ctx, 7, 5)
	if err != nil {
		r.t.Fatal(err)
	}
	v, err := r.st.RecordTrialService(ctx, claim, store.NewService{UserID: 7, ProductTitle: "تست رایگان", Currency: "IRT", PanelID: r.pid,
		Username: name, Status: store.SvcActive, VolumeBytes: 1 << 30, ExpiresAt: &exp})
	if err != nil {
		r.t.Fatal(err)
	}
	return v
}

func TestATrialIsRemovedOneDayAfterItEndsWhateverTheGrace(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if err := r.st.SetSetting(ctx, "grace_days", "30"); err != nil {
		t.Fatal(err)
	}
	trial, paid := r.trial("test_one", 6), r.sell("paid_one", 1, 1)
	r.now = r.now.Add(2 * time.Hour)
	if n := r.j.Remind(ctx); n != 1 { // only the paid one is reminded
		t.Fatal("reminders", n)
	}
	r.now = r.now.AddDate(0, 0, 1) // both over
	r.j.Tick(ctx)
	if got := r.get(trial.ID); got.Status != store.SvcExpired {
		t.Fatal(got.Status)
	}
	r.now = r.now.Add(6 * time.Hour) // one day past the trial's end
	r.j.Tick(ctx)
	if got := r.get(trial.ID); got.Status != store.SvcRemoved {
		t.Fatal("trial not removed", got.Status)
	}
	if got := r.get(paid.ID); got.Status == store.SvcRemoved {
		t.Fatal("the paid service was removed early")
	}
	if _, ok := r.drv.Users()["test_one"]; ok {
		t.Fatal("the account is still on the panel")
	}
}

func TestAnAbandonedTrialClaimIsGivenBackAfterItsAccountIsRemoved(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	claim, err := r.st.ClaimTrial(ctx, 7, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.st.NoteTrialAccount(ctx, claim, r.pid, "test_lost"); err != nil {
		t.Fatal(err)
	}
	_, _ = r.drv.CreateUser(ctx, panel.CreateRequest{Username: "test_lost"})
	if n := r.j.ReleaseStaleTrials(ctx); n != 0 {
		t.Fatal("a fresh claim was taken away", n)
	}
	if _, err := r.st.Pool().Exec(ctx, `update trial_claims set created_at = now() - interval '1 hour'`); err != nil {
		t.Fatal(err)
	}
	r.drv.Fail(panel.ErrUnavailable)
	if n := r.j.ReleaseStaleTrials(ctx); n != 0 {
		t.Fatal("given back while the account may exist", n)
	}
	r.drv.Fail(nil)
	if n := r.j.ReleaseStaleTrials(ctx); n != 1 || len(r.drv.Users()) != 0 {
		t.Fatal(n, r.drv.Users())
	}
	if _, err := r.st.ClaimTrial(ctx, 7, 1); err != nil {
		t.Fatal(err)
	}
}
