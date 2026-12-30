package bot

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/mrjvadi/platform-sdk-go/botkit"

	"github.com/mrjvadi/products/promo/internal/ads"
)

// draftTTL is how long an unfinished wizard is kept; every tap renews it.
const draftTTL = 30 * time.Minute

// wizardFlow names the wizard's state in the botkit state store.
const wizardFlow = "promo.wizard"

// Wizard steps.
type step int

const (
	stepChannel step = iota + 1
	stepMode
	stepWhere
	stepTags
	stepWhen
	stepConfirm
)

// draft is one admin's unfinished ad.
type draft struct {
	step      step
	chatID    int64
	title     string
	url       string
	mandatory bool
	target    ads.TargetKind
	tags      []int32
	tagNames  []string
	when      string
	// linkNote: «required» was asked for a typed link, which stays optional.
	linkNote bool
}

// draftWire is how a draft sits in the store.
type draftWire struct {
	Step      step           `json:"step"`
	ChatID    int64          `json:"chat_id,omitempty"`
	Title     string         `json:"title,omitempty"`
	URL       string         `json:"url,omitempty"`
	Mandatory bool           `json:"mandatory,omitempty"`
	Target    ads.TargetKind `json:"target,omitempty"`
	Tags      []int32        `json:"tags,omitempty"`
	TagNames  []string       `json:"tag_names,omitempty"`
	When      string         `json:"when,omitempty"`
	LinkNote  bool           `json:"link_note,omitempty"`
}

// MarshalJSON implements json.Marshaler.
func (d draft) MarshalJSON() ([]byte, error) {
	return json.Marshal(draftWire{d.step, d.chatID, d.title, d.url, d.mandatory, d.target, d.tags, d.tagNames, d.when, d.linkNote})
}

// UnmarshalJSON implements json.Unmarshaler.
func (d *draft) UnmarshalJSON(b []byte) error {
	var w draftWire
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	*d = draft{w.Step, w.ChatID, w.Title, w.URL, w.Mandatory, w.Target, w.Tags, w.TagNames, w.When, w.LinkNote}
	return nil
}

// drafts keeps the wizards in the instance's key-value store (Redis), so a
// restart does not cost an admin their half-made ad; nothing reaches the
// database before the last confirmation. The mutex makes an update atomic
// within this process, which is the only one that serves an instance. A store
// that fails reads as "no draft": the admin is told to start over, and the
// failure is logged.
type drafts struct {
	mu     sync.Mutex
	states *botkit.States
	log    *slog.Logger
}

func newDrafts(store botkit.Store, log *slog.Logger) *drafts {
	return &drafts{states: botkit.NewStates(store, "promo", draftTTL), log: log}
}

// start begins a fresh wizard for user.
func (d *drafts) start(ctx context.Context, user int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.put(ctx, user, draft{step: stepChannel})
}

// get returns user's draft, false when there is none or it expired.
func (d *drafts) get(ctx context.Context, user int64) (draft, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.read(ctx, user)
}

// update changes user's draft and renews its time; the zero draft when there
// is none.
func (d *drafts) update(ctx context.Context, user int64, f func(*draft)) draft {
	d.mu.Lock()
	defer d.mu.Unlock()
	x, ok := d.read(ctx, user)
	if !ok {
		return draft{}
	}
	f(&x)
	d.put(ctx, user, x)
	return x
}

func (d *drafts) drop(ctx context.Context, user int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.states.Clear(ctx, user); err != nil {
		d.log.Warn("clearing a wizard draft", "err", err)
	}
}

func (d *drafts) read(ctx context.Context, user int64) (draft, bool) {
	flow, err := d.states.Get(ctx, user)
	if err != nil {
		if !errors.Is(err, botkit.ErrExpired) {
			d.log.Warn("reading a wizard draft", "err", err)
		}
		return draft{}, false
	}
	var x draft
	if flow.Name != wizardFlow || flow.Decode(&x) != nil {
		return draft{}, false
	}
	return x, true
}

func (d *drafts) put(ctx context.Context, user int64, x draft) {
	if err := d.states.Set(ctx, user, wizardFlow, x); err != nil {
		d.log.Warn("saving a wizard draft", "err", err)
	}
}
