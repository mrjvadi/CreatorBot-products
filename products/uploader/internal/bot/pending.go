package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/code"
)

// pendingKind is what the bot is waiting for from a user.
type pendingKind int

const (
	pendingNone pendingKind = iota
	pendingPassword
	pendingAttach

	// pendingFirstRegistered is where kinds handed out by RegisterPending
	// start; below it are the core kinds above.
	pendingFirstRegistered pendingKind = 100
)

// pendingState is one user's conversation state: the kind, the code it is
// about, and a small string map for whatever else a lane needs.
//
// data is the map encoded as canonical JSON (sorted keys) in a string, so a
// pendingState stays comparable with == (state_test relies on that) and a
// lane never needs to touch the Redis wire format. Use Get, With and Map.
type pendingState struct {
	kind   pendingKind
	codeID code.ID
	slug   code.Slug
	data   string
}

// Get reads a data value; ok is false when absent.
func (st pendingState) Get(key string) (string, bool) {
	v, ok := st.Map()[key]
	return v, ok
}

// With returns a copy with key set.
func (st pendingState) With(key, value string) pendingState {
	m := st.Map()
	if m == nil {
		m = map[string]string{}
	}
	m[key] = value
	raw, _ := json.Marshal(m) // map keys are sorted by encoding/json
	st.data = string(raw)
	return st
}

// Map returns the data as a new map (nil when there is none).
func (st pendingState) Map() map[string]string {
	if st.data == "" {
		return nil
	}
	var m map[string]string
	_ = json.Unmarshal([]byte(st.data), &m)
	return m
}

// PendingHandler handles the next message of a user whose pending kind is its
// own. Returning true means the message was consumed. The handler decides
// whether to keep waiting (b.setPending again) or finish (b.clearPending).
type PendingHandler func(ctx context.Context, b *Bot, m *tg.Message, st pendingState) bool

var (
	pendingNames    = map[pendingKind]string{}
	pendingByName   = map[string]pendingKind{}
	pendingHandlers = map[pendingKind]PendingHandler{}
)

// RegisterPending reserves a pending kind for a lane. name is stable across
// builds (it is what Redis stores); the returned kind is for b.setPending.
func RegisterPending(name string, h PendingHandler) pendingKind {
	if name == "" || h == nil {
		panic("bot: a pending kind needs a name and a handler")
	}
	if _, dup := pendingByName[name]; dup {
		panic(fmt.Sprintf("bot: pending kind %q is registered twice", name))
	}
	k := pendingFirstRegistered + pendingKind(len(pendingByName))
	pendingNames[k], pendingByName[name], pendingHandlers[k] = name, k, h
	return k
}

func pendingKindName(k pendingKind) string           { return pendingNames[k] }
func pendingKindByName(n string) (pendingKind, bool) { k, ok := pendingByName[n]; return k, ok }

// registeredPendingNames lists the names, for tests.
func registeredPendingNames() []string {
	out := make([]string, 0, len(pendingByName))
	for n := range pendingByName {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
