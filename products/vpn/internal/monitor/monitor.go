// Package monitor is the live status of the panels. The answer is cached for a
// short time and refreshed by one caller at a time, so any number of open
// pages ask each panel no more often than that.
package monitor

import (
	"context"
	"sync"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

const (
	// TTL is how long an answer is reused.
	TTL = 20 * time.Second
	// timeout bounds the questions to one panel.
	timeout = 10 * time.Second
	// onlineWithin: an account the panel saw this lately counts as online.
	onlineWithin = 3 * time.Minute
	parallel     = 4
)

// Row is one panel now. Accounts, Online and UsedBytes are known only when the
// panel answered; Online is nil when the software does not report it.
type Row struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Enabled   bool   `json:"enabled"`
	Up        bool   `json:"up"`
	Error     string `json:"error"` // a failure class, never the panel's words
	Millis    int64  `json:"millis"`
	Accounts  int    `json:"accounts"`
	Online    *int   `json:"online"`
	UsedBytes int64  `json:"used_bytes"`
}

// Snapshot is all panels at one moment.
type Snapshot struct {
	At     time.Time `json:"at"`
	Panels []Row     `json:"panels"`
}

// Options is what a Monitor needs.
type Options struct {
	Panels func(ctx context.Context) ([]store.Panel, error)
	Open   func(ctx context.Context, p store.Panel) (panel.Panel, error)
	Class  func(error) string
	Now    func() time.Time
}

// Monitor keeps the last snapshot.
type Monitor struct {
	o    Options
	mu   sync.Mutex
	last Snapshot
}

// New builds a monitor.
func New(o Options) *Monitor { return &Monitor{o: o} }

// Snapshot returns the cached answer, asking the panels only when it is older
// than TTL. Readers that arrive during a refresh wait for it.
func (m *Monitor) Snapshot(ctx context.Context) (Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.last.At.IsZero() && m.o.Now().Sub(m.last.At) < TTL {
		return m.last, nil
	}
	// A reader who gives up must not spoil the answer the others are waiting for.
	ctx = context.WithoutCancel(ctx)
	list, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	panels, err := m.o.Panels(list)
	if err != nil {
		return Snapshot{}, err
	}
	rows := make([]Row, len(panels))
	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for i, p := range panels {
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			rows[i] = m.ask(ctx, p)
		}()
	}
	wg.Wait()
	m.last = Snapshot{At: m.o.Now(), Panels: rows}
	return m.last, nil
}

func (m *Monitor) ask(ctx context.Context, p store.Panel) Row {
	row := Row{ID: p.ID, Name: p.Name, Kind: p.Kind, Enabled: p.Enabled}
	if !p.Enabled {
		return row
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	drv, err := m.o.Open(ctx, p)
	if err != nil {
		row.Error = "config"
		return row
	}
	start := m.o.Now()
	users, err := drv.ListUsers(ctx)
	row.Millis = m.o.Now().Sub(start).Milliseconds()
	if err != nil {
		row.Error = m.o.Class(err)
		return row
	}
	row.Up, row.Accounts = true, len(users)
	var online int
	for _, u := range users {
		row.UsedBytes += u.UsedData
		if !u.OnlineAt.IsZero() && m.o.Now().Sub(u.OnlineAt) <= onlineWithin {
			online++
		}
	}
	if panel.CapsOf(drv).Online {
		row.Online = &online
	}
	return row
}
