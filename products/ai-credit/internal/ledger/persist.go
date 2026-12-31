package ledger

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// Persistent snapshot for local/sample wiring. Production must use the
// same contract on Postgres with conditional updates; this file store
// proves restart survival locally without faking a real database.
// Write is atomic (temp file + rename) and 0600.

type allocDTO struct {
	LotIndex int `json:"lot_index"`
	Amount   int `json:"amount"`
}
type reservationDTO struct {
	Reservation
	Allocations []allocDTO `json:"allocations"`
}
type snapshot struct {
	Lots         []*Lot           `json:"lots"`
	Reservations []reservationDTO `json:"reservations"`
	Grants       []string         `json:"grants"`
	Usage        []Usage          `json:"usage"`
}

// Save writes the whole ledger snapshot atomically.
func (l *Ledger) Save(path string) error {
	if path == "" {
		return errors.New("ledger: empty snapshot path (fail-closed)")
	}
	l.mu.Lock()
	snap := snapshot{Lots: l.lots, Usage: l.usage}
	for k := range l.grants {
		snap.Grants = append(snap.Grants, k)
	}
	for _, r := range l.reservations {
		d := reservationDTO{Reservation: *r}
		for _, a := range r.allocations {
			d.Allocations = append(d.Allocations, allocDTO{a.lotIndex, a.amount})
		}
		snap.Reservations = append(snap.Reservations, d)
	}
	raw, err := json.Marshal(snap)
	l.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Load restores a ledger from a snapshot. Corrupt/missing file is an
// error (fail-closed), never a silently empty ledger with lost credit.
func Load(path string, now func() time.Time) (*Ledger, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var snap snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, err
	}
	l := New(now)
	l.lots = snap.Lots
	l.usage = snap.Usage
	for _, g := range snap.Grants {
		l.grants[g] = true
	}
	for _, d := range snap.Reservations {
		r := d.Reservation
		for _, a := range d.Allocations {
			if a.LotIndex < 0 || a.LotIndex >= len(l.lots) {
				return nil, errors.New("ledger: snapshot allocation out of range")
			}
			r.allocations = append(r.allocations, allocation{a.LotIndex, a.Amount})
		}
		cp := r
		l.reservations[key2(r.InstanceID, r.Key)] = &cp
	}
	return l, nil
}
