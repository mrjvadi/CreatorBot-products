package paneltest

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
)

const gib = int64(1) << 30

// Fixture is one driver wired to an imitation server.
type Fixture struct {
	Panel panel.Panel
	// BadAuth is the same server with wrong credentials (nil: no login exists).
	BadAuth panel.Panel
	// Gate is in front of the server (nil: only Lifecycle runs).
	Gate *Gate
	// Secrets must appear in no error and no log line.
	Secrets []string
	Logs    *SyncBuffer
	// ExpiryTolerance is how far a returned expiry may differ from the one asked
	// (Hiddify counts whole days). Default 2s.
	ExpiryTolerance time.Duration
	// NoEnforce: the panel cannot disable an account (manual stock).
	NoEnforce bool
	// Use makes the imitation report bytes of used traffic for an account (nil:
	// the reset is only checked for errors, e.g. manual stock keeps no usage).
	Use func(username string, bytes int64)
	// ReloginOn401: a 401 must trigger exactly one new login.
	ReloginOn401 bool
}

func (f Fixture) tolerance() time.Duration {
	if f.ExpiryTolerance > 0 {
		return f.ExpiryTolerance
	}
	return 2 * time.Second
}

// Contract runs the whole contract against a driver.
func Contract(t *testing.T, f Fixture) {
	t.Helper()
	t.Run("lifecycle", func(t *testing.T) { Lifecycle(t, f) })
	if f.Gate != nil {
		t.Run("resilience", func(t *testing.T) { Resilience(t, f) })
		t.Run("secrets stay secret", func(t *testing.T) { NoLeaks(t, f) })
	}
}

func near(a, b time.Time, tol time.Duration) bool {
	if a.IsZero() || b.IsZero() {
		return a.IsZero() == b.IsZero()
	}
	d := a.Sub(b)
	return d >= -tol && d <= tol
}

// ok fails the test on an error: ok[T](t)(call()).
func ok[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return v
	}
}

// Lifecycle: create, read, change limits, disable, enable, delete.
func Lifecycle(t *testing.T, f Fixture) {
	ctx := context.Background()
	p := f.Panel
	if err := p.Health(ctx); err != nil {
		t.Fatalf("health: %v", err)
	}
	exp := time.Now().Add(30 * 24 * time.Hour)
	created := ok[*panel.User](t)(mustCreate(ctx, p, "alice_01", 5*gib, exp))
	if created.Username != "alice_01" || created.Status != panel.StatusActive {
		t.Fatalf("created = %+v", created)
	}
	if created.DataLimit != 5*gib || !near(created.ExpiresAt, exp, f.tolerance()) {
		t.Fatalf("limits not kept: %+v want %d until %v", created, 5*gib, exp)
	}
	if created.SubURL == "" && len(created.Links) == 0 {
		t.Fatalf("no way to connect returned: %+v", created)
	}
	if _, err := p.CreateUser(ctx, panel.CreateRequest{Username: "alice_01"}); !errors.Is(err, panel.ErrExists) {
		t.Fatalf("second create = %v, want ErrExists", err)
	}
	if _, err := p.CreateUser(ctx, panel.CreateRequest{Username: "Bad Name!"}); !errors.Is(err, panel.ErrRejected) {
		t.Fatalf("unsafe username = %v, want ErrRejected", err)
	}
	if _, err := p.GetUser(ctx, "nobody_here"); !errors.Is(err, panel.ErrNotFound) {
		t.Fatalf("get unknown = %v, want ErrNotFound", err)
	}
	listing(t, f, created)
	resetUsage(t, f)
	lifecycleChange(t, f)
}

// listing: ListUsers returns the account just created, with its limits.
func listing(t *testing.T, f Fixture, created *panel.User) {
	t.Helper()
	all := ok[[]panel.User](t)(f.Panel.ListUsers(context.Background()))
	for _, u := range all {
		if u.Username == created.Username {
			if (u.DataLimit != created.DataLimit && !f.NoEnforce) || u.Status != panel.StatusActive {
				t.Fatalf("listed %+v differs from created %+v", u, created)
			}
			return
		}
	}
	t.Fatalf("ListUsers = %d accounts, alice_01 is missing", len(all))
}

// resetUsage: ResetUsage zeroes the used traffic and keeps the limits.
func resetUsage(t *testing.T, f Fixture) {
	t.Helper()
	ctx := context.Background()
	if err := f.Panel.ResetUsage(ctx, "nobody_here"); !errors.Is(err, panel.ErrNotFound) {
		t.Fatalf("reset unknown = %v, want ErrNotFound", err)
	}
	if f.Use != nil {
		f.Use("alice_01", 3*gib)
		if got := ok[*panel.User](t)(f.Panel.GetUser(ctx, "alice_01")); got.UsedData < 3*gib-1024 {
			t.Fatalf("imitation did not record usage: %+v", got)
		}
	}
	if err := f.Panel.ResetUsage(ctx, "alice_01"); err != nil {
		t.Fatalf("reset usage: %v", err)
	}
	got := ok[*panel.User](t)(f.Panel.GetUser(ctx, "alice_01"))
	if got.UsedData != 0 || (got.DataLimit != 5*gib && !f.NoEnforce) {
		t.Fatalf("after reset = %+v, want 0 used and the 5 GiB limit kept", got)
	}
}

func mustCreate(ctx context.Context, p panel.Panel, name string, limit int64, exp time.Time) (*panel.User, error) {
	return p.CreateUser(ctx, panel.CreateRequest{Username: name, DataLimit: limit, ExpiresAt: exp})
}

func lifecycleChange(t *testing.T, f Fixture) {
	ctx := context.Background()
	p := f.Panel
	limit, exp := 9*gib, time.Now().Add(60*24*time.Hour)
	u := ok[*panel.User](t)(mustUpdate(ctx, p, "alice_01", &limit, &exp))
	if u.DataLimit != limit || !near(u.ExpiresAt, exp, f.tolerance()) {
		t.Fatalf("update not applied: %+v", u)
	}
	if n := ok[int](t)(p.ActiveCount(ctx)); n != 1 {
		t.Fatalf("active = %d, want 1", n)
	}
	if !f.NoEnforce {
		if err := p.DisableUser(ctx, "alice_01"); err != nil {
			t.Fatalf("disable: %v", err)
		}
		if got := ok[*panel.User](t)(p.GetUser(ctx, "alice_01")); got.Status != panel.StatusDisabled {
			t.Fatalf("status after disable = %q", got.Status)
		}
		if err := p.EnableUser(ctx, "alice_01"); err != nil {
			t.Fatalf("enable: %v", err)
		}
		if got := ok[*panel.User](t)(p.GetUser(ctx, "alice_01")); got.Status != panel.StatusActive {
			t.Fatalf("status after enable = %q", got.Status)
		}
	}
	if err := p.DeleteUser(ctx, "alice_01"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := p.GetUser(ctx, "alice_01"); !errors.Is(err, panel.ErrNotFound) {
		t.Fatalf("get after delete = %v, want ErrNotFound", err)
	}
	if err := p.DeleteUser(ctx, "alice_01"); !errors.Is(err, panel.ErrNotFound) {
		t.Fatalf("second delete = %v, want ErrNotFound", err)
	}
}

func mustUpdate(ctx context.Context, p panel.Panel, name string, limit *int64, exp *time.Time) (*panel.User, error) {
	return p.UpdateUser(ctx, name, panel.UpdateRequest{DataLimit: limit, ExpiresAt: exp})
}

// Resilience: a stale credential is renewed once, a failing panel is
// ErrUnavailable, wrong credentials are ErrAuth.
func Resilience(t *testing.T, f Fixture) {
	ctx := context.Background()
	if f.ReloginOn401 {
		before := f.Gate.Logins()
		f.Gate.FailNext(401)
		if err := f.Panel.Health(ctx); err != nil {
			t.Fatalf("health after a stale credential: %v", err)
		}
		if got := f.Gate.Logins() - before; got != 1 {
			t.Fatalf("logins after one 401 = %d, want 1", got)
		}
	}
	for _, status := range []int{500, 502, 503} {
		f.Gate.FailAll(status)
		for name, err := range map[string]error{
			"Health":  f.Panel.Health(ctx),
			"Get":     second(f.Panel.GetUser(ctx, "someone")),
			"Create":  second(mustCreate(ctx, f.Panel, "carol_03", 0, time.Time{})),
			"Disable": f.Panel.DisableUser(ctx, "someone"),
			"Reset":   f.Panel.ResetUsage(ctx, "someone"),
		} {
			if !errors.Is(err, panel.ErrUnavailable) {
				t.Errorf("%s with HTTP %d = %v, want ErrUnavailable", name, status, err)
			}
		}
	}
	f.Gate.FailAll(0)
	if err := f.Panel.Health(ctx); err != nil {
		t.Fatalf("panel did not recover: %v", err)
	}
	if f.BadAuth != nil {
		if err := f.BadAuth.Health(ctx); !errors.Is(err, panel.ErrAuth) {
			t.Fatalf("wrong credentials = %v, want ErrAuth", err)
		}
	}
}

func second[T any](_ T, err error) error { return err }

// NoLeaks: no error string and no log line holds a secret, whatever happens.
func NoLeaks(t *testing.T, f Fixture) {
	ctx := context.Background()
	var errs []error
	collect := func(p panel.Panel) {
		errs = append(errs, p.Health(ctx), second(p.GetUser(ctx, "ghost_user")), p.DeleteUser(ctx, "ghost_user"),
			second(mustCreate(ctx, p, "alice_01", 0, time.Time{})), second(mustCreate(ctx, p, "alice_01", 0, time.Time{})))
	}
	collect(f.Panel)
	if f.BadAuth != nil {
		collect(f.BadAuth)
	}
	f.Gate.FailAll(503)
	collect(f.Panel)
	f.Gate.FailAll(0)
	for _, err := range errs {
		if err == nil {
			continue
		}
		for _, s := range f.Secrets {
			if strings.Contains(err.Error(), s) {
				t.Errorf("error leaks a secret: %v", err)
			}
		}
	}
	if f.Logs == nil || f.Logs.String() == "" {
		t.Fatal("no log lines were captured: the leak check proved nothing")
	}
	for _, s := range f.Secrets {
		if strings.Contains(f.Logs.String(), s) {
			t.Errorf("log leaks a secret (%d bytes of log)", len(f.Logs.String()))
		}
	}
}
