package publish

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

type snapshot struct {
	Channels map[int64]Channel           `json:"channels"`
	Posts    map[string]postRec          `json:"posts"`
	Asks     map[int]*askRec             `json:"asks"`
	AskSeq   int                         `json:"ask_seq"`
	Attr     map[int64]map[int64]attrRec `json:"attr"`
	Links    map[string]linkRec          `json:"links,omitempty"`
}

// load reads the snapshot; a missing or broken file starts empty and is logged.
func (a *Agent) load() {
	if a.path == "" {
		return
	}
	raw, err := os.ReadFile(a.path)
	if err != nil {
		if !os.IsNotExist(err) {
			a.log.Warn("publisher state unreadable, starting empty", "err", err)
		}
		return
	}
	var s snapshot
	if err := json.Unmarshal(raw, &s); err != nil {
		a.log.Warn("publisher state corrupt, starting empty", "err", err)
		return
	}
	if s.Channels != nil {
		a.channels = s.Channels
	}
	if s.Posts != nil {
		a.posts = s.Posts
	}
	if s.Asks != nil {
		a.asks = s.Asks
	}
	if s.Attr != nil {
		a.attr = s.Attr
	}
	if s.Links != nil {
		a.links = s.Links
	}
	a.askSeq = s.AskSeq
}

// save writes the snapshot when something changed. Atomic: write aside, rename.
func (a *Agent) save() {
	if a.path == "" {
		return
	}
	a.mu.Lock()
	if !a.dirty {
		a.mu.Unlock()
		return
	}
	raw, err := json.Marshal(snapshot{Channels: a.channels, Posts: a.posts, Asks: a.asks, AskSeq: a.askSeq, Attr: a.attr, Links: a.links})
	a.dirty = false
	a.mu.Unlock()
	if err == nil {
		if err = os.MkdirAll(filepath.Dir(a.path), 0o700); err == nil {
			tmp := a.path + ".tmp"
			if err = os.WriteFile(tmp, raw, 0o600); err == nil {
				err = os.Rename(tmp, a.path)
			}
		}
	}
	if err != nil {
		a.log.Error("saving publisher state failed", "err", err)
		a.mu.Lock()
		a.dirty = true
		a.mu.Unlock()
	}
}

// pruneLocked drops what no longer matters. Callers hold a.mu.
func (a *Agent) pruneLocked(now time.Time) {
	a.pruneLinksLocked(now)
	for k, p := range a.posts {
		if now.Sub(p.At) > postKeep {
			delete(a.posts, k)
			a.mark()
		}
	}
	total := 0
	for chat, users := range a.attr {
		for u, r := range users {
			if now.Sub(r.At) > AttrTTL {
				delete(users, u)
				a.mark()
			}
		}
		if len(users) == 0 {
			delete(a.attr, chat)
		}
		total += len(users)
	}
	if total > attrCap {
		a.log.Warn("attribution store over its cap: dropping the oldest week", "entries", total)
		for chat, users := range a.attr {
			for u, r := range users {
				if now.Sub(r.At) > 7*24*time.Hour {
					delete(users, u)
				}
			}
			if len(users) == 0 {
				delete(a.attr, chat)
			}
		}
		a.mark()
	}
}
