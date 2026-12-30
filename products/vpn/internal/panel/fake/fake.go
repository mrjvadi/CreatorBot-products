// Package fake is a panel in memory for the tests of everything that sells
// through panel.Panel (purchase, renewal, refund, jobs). It can be told to
// fail, and it counts what was asked of it.
package fake

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
)

// Panel implements panel.Panel.
type Panel struct {
	mu    sync.Mutex
	users map[string]*panel.User
	err   error // returned by every call while set
	calls map[string]int
	now   func() time.Time
	caps  panel.Caps
	ips   map[string][]string
	revs  map[string]int
	// joined are the configs each account is in.
	joined map[string][]string
	// NoSub makes new accounts come without a subscription link.
	NoSub bool
	// SubBase replaces the start of new subscription links; Links are given
	// to every new account.
	SubBase string
	Links   []string
}

var _ panel.Panel = (*Panel)(nil)

// New returns an empty, healthy panel. now decides expiry; nil = time.Now.
func New(now func() time.Time) *Panel {
	if now == nil {
		now = time.Now
	}
	return &Panel{users: map[string]*panel.User{}, calls: map[string]int{}, now: now,
		caps: panel.Caps{Online: true, LastSeen: true, ConnectedIPs: true, ClearIPs: true, DeviceLimit: true, OnHold: true, RevokeSub: true},
		ips:  map[string][]string{}, revs: map[string]int{}, joined: map[string][]string{}}
}

// Fail makes every call return err (use a panel.Err… class); nil heals it.
func (p *Panel) Fail(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.err = err
}

// Calls says how many times a method ran ("CreateUser", "Health", …).
func (p *Panel) Calls(method string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls[method]
}

// Users returns a copy of the accounts held.
func (p *Panel) Users() map[string]panel.User {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make(map[string]panel.User, len(p.users))
	for k, u := range p.users {
		out[k] = *u
	}
	return out
}

// Use adds the account's traffic, as a customer using the VPN would.
func (p *Panel) Use(username string, bytes int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if u, ok := p.users[username]; ok {
		u.UsedData += bytes
	}
}

// enter records the call and returns the injected failure, with the lock held
// when it returns nil.
func (p *Panel) enter(method string) error {
	p.mu.Lock()
	p.calls[method]++
	if p.err != nil {
		err := p.err
		p.mu.Unlock()
		return fmt.Errorf("fake %s: %w", method, err)
	}
	return nil
}

// Kind implements panel.Panel.
func (p *Panel) Kind() string { return "fake" }

// Health implements panel.Panel.
func (p *Panel) Health(context.Context) error {
	if err := p.enter("Health"); err != nil {
		return err
	}
	p.mu.Unlock()
	return nil
}

// CreateUser implements panel.Panel.
func (p *Panel) CreateUser(_ context.Context, req panel.CreateRequest) (*panel.User, error) {
	if err := p.enter("CreateUser"); err != nil {
		return nil, err
	}
	defer p.mu.Unlock()
	if err := panel.CheckUsername(req.Username); err != nil {
		return nil, err
	}
	if _, ok := p.users[req.Username]; ok {
		return nil, fmt.Errorf("fake create %s: %w", req.Username, panel.ErrExists)
	}
	u := &panel.User{Username: req.Username, Status: panel.StatusActive, DataLimit: req.DataLimit,
		ExpiresAt: req.ExpiresAt, SubURL: "https://fake.example/sub/" + req.Username, Links: p.Links}
	if p.SubBase != "" {
		u.SubURL = p.SubBase + req.Username
	}
	if req.OnHoldDays > 0 {
		if !p.caps.OnHold {
			return nil, fmt.Errorf("fake create %s: %w", req.Username, panel.ErrUnsupported)
		}
		u.Status, u.ExpiresAt = panel.StatusOnHold, time.Time{}
	}
	if p.NoSub {
		u.SubURL = ""
	}
	p.users[req.Username] = u
	p.joined[req.Username] = req.Inbounds
	return p.view(u), nil
}

// view is the account as a caller sees it: status follows the clock and usage.
func (p *Panel) view(u *panel.User) *panel.User {
	c := *u
	switch {
	case u.Status == panel.StatusDisabled, u.Status == panel.StatusOnHold:
	case !u.ExpiresAt.IsZero() && !p.now().Before(u.ExpiresAt):
		c.Status = panel.StatusExpired
	case u.DataLimit > 0 && u.UsedData >= u.DataLimit:
		c.Status = panel.StatusLimited
	}
	return &c
}

func (p *Panel) with(method, username string, f func(*panel.User)) (*panel.User, error) {
	if err := p.enter(method); err != nil {
		return nil, err
	}
	defer p.mu.Unlock()
	u, ok := p.users[username]
	if !ok {
		return nil, fmt.Errorf("fake %s %s: %w", method, username, panel.ErrNotFound)
	}
	if f != nil {
		f(u)
	}
	return p.view(u), nil
}

// GetUser implements panel.Panel.
func (p *Panel) GetUser(_ context.Context, username string) (*panel.User, error) {
	return p.with("GetUser", username, nil)
}

// UpdateUser implements panel.Panel.
func (p *Panel) UpdateUser(_ context.Context, username string, req panel.UpdateRequest) (*panel.User, error) {
	return p.with("UpdateUser", username, func(u *panel.User) {
		if req.DataLimit != nil {
			u.DataLimit = *req.DataLimit
		}
		if req.ExpiresAt != nil {
			u.ExpiresAt = *req.ExpiresAt
		}
	})
}

// EnableUser implements panel.Panel.
func (p *Panel) EnableUser(_ context.Context, username string) error {
	_, err := p.with("EnableUser", username, func(u *panel.User) { u.Status = panel.StatusActive })
	return err
}

// DisableUser implements panel.Panel.
func (p *Panel) DisableUser(_ context.Context, username string) error {
	_, err := p.with("DisableUser", username, func(u *panel.User) { u.Status = panel.StatusDisabled })
	return err
}

// DeleteUser implements panel.Panel.
func (p *Panel) DeleteUser(_ context.Context, username string) error {
	if err := p.enter("DeleteUser"); err != nil {
		return err
	}
	defer p.mu.Unlock()
	if _, ok := p.users[username]; !ok {
		return fmt.Errorf("fake delete %s: %w", username, panel.ErrNotFound)
	}
	delete(p.users, username)
	return nil
}

// ResetUsage implements panel.Panel.
func (p *Panel) ResetUsage(_ context.Context, username string) error {
	_, err := p.with("ResetUsage", username, func(u *panel.User) { u.UsedData = 0 })
	return err
}

// ActiveCount implements panel.Panel.
func (p *Panel) ActiveCount(context.Context) (int, error) {
	if err := p.enter("ActiveCount"); err != nil {
		return 0, err
	}
	defer p.mu.Unlock()
	n := 0
	for _, u := range p.users {
		if u.Status != panel.StatusDisabled {
			n++
		}
	}
	return n, nil
}

// ListUsers implements panel.Panel.
func (p *Panel) ListUsers(context.Context) ([]panel.User, error) {
	if err := p.enter("ListUsers"); err != nil {
		return nil, err
	}
	defer p.mu.Unlock()
	out := make([]panel.User, 0, len(p.users))
	for _, u := range p.users {
		out = append(out, *p.view(u))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Username < out[j].Username })
	return out, nil
}

// SetCaps chooses what the fake reports it can do (default: everything).
func (p *Panel) SetCaps(c panel.Caps) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.caps = c
}

// Caps implements panel.Capable.
func (p *Panel) Caps() panel.Caps {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.caps
}

// Online sets the account's last activity and, when connected, its addresses.
func (p *Panel) Online(username string, at time.Time, ips ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if u, ok := p.users[username]; ok {
		u.OnlineAt = at
		p.ips[username] = ips
	}
}

// ConnectedIPs implements panel.IPLister.
func (p *Panel) ConnectedIPs(_ context.Context, username string) ([]string, error) {
	if err := p.enter("ConnectedIPs"); err != nil {
		return nil, err
	}
	defer p.mu.Unlock()
	if _, ok := p.users[username]; !ok {
		return nil, fmt.Errorf("fake ips %s: %w", username, panel.ErrNotFound)
	}
	return append([]string{}, p.ips[username]...), nil
}

// ClearIPs implements panel.IPClearer.
func (p *Panel) ClearIPs(_ context.Context, username string) error {
	if err := p.enter("ClearIPs"); err != nil {
		return err
	}
	defer p.mu.Unlock()
	if _, ok := p.users[username]; !ok {
		return fmt.Errorf("fake clear ips %s: %w", username, panel.ErrNotFound)
	}
	delete(p.ips, username)
	return nil
}

// SetDeviceLimit implements panel.DeviceLimiter.
func (p *Panel) SetDeviceLimit(_ context.Context, username string, limit int) error {
	_, err := p.with("SetDeviceLimit", username, func(u *panel.User) { u.DeviceLimit = limit })
	return err
}

// RevokeSub implements panel.SubRevoker: the link changes, the old one is gone.
func (p *Panel) RevokeSub(_ context.Context, username string) (*panel.User, error) {
	return p.with("RevokeSub", username, func(u *panel.User) {
		p.revs[username]++
		u.SubURL = fmt.Sprintf("https://fake.example/sub/%s-r%d", username, p.revs[username])
	})
}

// Forget drops the account's subscription link, or gives it links instead, as
// a panel without a subscription address does.
func (p *Panel) Forget(username string, links ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if u, ok := p.users[username]; ok {
		u.SubURL, u.Links = "", links
	}
}
