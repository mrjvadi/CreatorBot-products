// Package manual is the "panel" that has no panel: the admin pastes ready
// configs and each sale takes one from the stock. Nothing remote exists to
// enforce a limit or switch an account off, so Update, Enable and Disable only
// succeed without effect; the sale record owns limits and dates.
package manual

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
)

// Stock is where the ready configs live (a database table in production).
type Stock interface {
	// Claim gives username one free config, atomically: two callers never get
	// the same config, and a username that already holds one gets ErrExists.
	// An empty stock is panel.ErrOutOfStock.
	Claim(ctx context.Context, username string) (config string, err error)
	// Holding returns the config username holds, or panel.ErrNotFound.
	Holding(ctx context.Context, username string) (config string, err error)
	// Release retires username's config (it is not handed out again).
	Release(ctx context.Context, username string) error
	// List returns every config somebody holds, with its holder.
	List(ctx context.Context) ([]Held, error)
	// Free counts the configs nobody holds.
	Free(ctx context.Context) (int, error)
	// Held counts the configs somebody holds.
	Held(ctx context.Context) (int, error)
}

// Held is one config and the username holding it.
type Held struct {
	Username string
	Config   string
}

// Panel sells from a Stock.
type Panel struct {
	stock Stock
}

var _ panel.Panel = (*Panel)(nil)

// New needs the stock to sell from.
func New(stock Stock) (*Panel, error) {
	if stock == nil {
		return nil, fmt.Errorf("manual: a stock is required: %w", panel.ErrRejected)
	}
	return &Panel{stock: stock}, nil
}

// Kind implements panel.Panel.
func (p *Panel) Kind() string { return panel.KindManual }

// Health implements panel.Panel: a panel with nothing left to sell is down,
// so the bot stops offering it.
func (p *Panel) Health(ctx context.Context) error {
	n, err := p.stock.Free(ctx)
	if err != nil {
		return fmt.Errorf("manual stock: %w: %w", panel.ErrUnavailable, err)
	}
	if n == 0 {
		return fmt.Errorf("manual stock: %w", panel.ErrOutOfStock)
	}
	return nil
}

// CreateUser implements panel.Panel.
func (p *Panel) CreateUser(ctx context.Context, req panel.CreateRequest) (*panel.User, error) {
	if err := panel.CheckUsername(req.Username); err != nil {
		return nil, fmt.Errorf("manual create: %w", err)
	}
	cfg, err := p.stock.Claim(ctx, req.Username)
	if err != nil {
		return nil, fmt.Errorf("manual claim %s: %w", req.Username, err)
	}
	return p.user(req.Username, cfg, req.DataLimit, req.ExpiresAt), nil
}

func (p *Panel) user(name, config string, limit int64, exp time.Time) *panel.User {
	return &panel.User{Username: name, Status: panel.StatusActive, DataLimit: limit, ExpiresAt: exp,
		Links: []string{config}}
}

// GetUser implements panel.Panel.
func (p *Panel) GetUser(ctx context.Context, username string) (*panel.User, error) {
	cfg, err := p.stock.Holding(ctx, username)
	if err != nil {
		return nil, fmt.Errorf("manual get %s: %w", username, err)
	}
	return p.user(username, cfg, 0, time.Time{}), nil
}

// UpdateUser implements panel.Panel: it echoes the new limits, nothing is stored.
func (p *Panel) UpdateUser(ctx context.Context, username string, req panel.UpdateRequest) (*panel.User, error) {
	u, err := p.GetUser(ctx, username)
	if err != nil {
		return nil, err
	}
	if req.DataLimit != nil {
		u.DataLimit = *req.DataLimit
	}
	if req.ExpiresAt != nil {
		u.ExpiresAt = *req.ExpiresAt
	}
	return u, nil
}

// EnableUser implements panel.Panel (no effect, see the package comment).
func (p *Panel) EnableUser(ctx context.Context, username string) error {
	_, err := p.GetUser(ctx, username)
	return err
}

// DisableUser implements panel.Panel (no effect, see the package comment).
func (p *Panel) DisableUser(ctx context.Context, username string) error {
	_, err := p.GetUser(ctx, username)
	return err
}

// DeleteUser implements panel.Panel.
func (p *Panel) DeleteUser(ctx context.Context, username string) error {
	if err := p.stock.Release(ctx, username); err != nil {
		return fmt.Errorf("manual release %s: %w", username, err)
	}
	return nil
}

// ResetUsage implements panel.Panel: stock keeps no usage, so there is nothing
// to reset; an account the stock does not hold is still ErrNotFound.
func (p *Panel) ResetUsage(ctx context.Context, username string) error {
	_, err := p.GetUser(ctx, username)
	return err
}

// ActiveCount implements panel.Panel.
func (p *Panel) ActiveCount(ctx context.Context) (int, error) { return p.stock.Held(ctx) }

// ListUsers implements panel.Panel: the accounts holding a config.
func (p *Panel) ListUsers(ctx context.Context) ([]panel.User, error) {
	held, err := p.stock.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("manual list: %w: %w", panel.ErrUnavailable, err)
	}
	out := make([]panel.User, 0, len(held))
	for _, h := range held {
		out = append(out, *p.user(h.Username, h.Config, 0, time.Time{}))
	}
	return out, nil
}

// Memory is a Stock in memory, for tests and local runs.
type Memory struct {
	mu   sync.Mutex
	free []string
	held map[string]string
}

var _ Stock = (*Memory)(nil)

// NewMemory fills a stock with configs.
func NewMemory(configs ...string) *Memory {
	return &Memory{free: append([]string(nil), configs...), held: map[string]string{}}
}

// Claim implements Stock.
func (m *Memory) Claim(_ context.Context, username string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.held[username]; ok {
		return "", panel.ErrExists
	}
	if len(m.free) == 0 {
		return "", panel.ErrOutOfStock
	}
	cfg := m.free[0]
	m.free = m.free[1:]
	m.held[username] = cfg
	return cfg, nil
}

// Holding implements Stock.
func (m *Memory) Holding(_ context.Context, username string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg, ok := m.held[username]
	if !ok {
		return "", panel.ErrNotFound
	}
	return cfg, nil
}

// Release implements Stock.
func (m *Memory) Release(_ context.Context, username string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.held[username]; !ok {
		return panel.ErrNotFound
	}
	delete(m.held, username)
	return nil
}

// Free implements Stock.
func (m *Memory) Free(context.Context) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.free), nil
}

// Held implements Stock.
func (m *Memory) Held(context.Context) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.held), nil
}

// List implements Stock.
func (m *Memory) List(context.Context) ([]Held, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Held, 0, len(m.held))
	for name, cfg := range m.held {
		out = append(out, Held{Username: name, Config: cfg})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Username < out[j].Username })
	return out, nil
}
