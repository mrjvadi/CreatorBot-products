// Package fakeagent is a scripted tgagent for tests: it implements tg.Caller,
// answers each tool with a handler the test registers, and records every
// call, so a test can assert that a write was made once or never.
package fakeagent

import (
	"context"
	"encoding/json"
	"sync"
)

// Args is a call's arguments as a generic map.
type Args map[string]any

// Int reads a number argument.
func (a Args) Int(k string) int {
	f, _ := a[k].(float64)
	return int(f)
}

// Str reads a string argument.
func (a Args) Str(k string) string {
	s, _ := a[k].(string)
	return s
}

// Handler answers one call: a result object, or an error (use *tg.Error).
type Handler func(Args) (any, error)

// Call is one recorded call.
type Call struct {
	Account string
	Tool    string
	Args    Args
}

// Fake is the scripted agent.
type Fake struct {
	mu       sync.Mutex
	handlers map[string]Handler
	calls    []Call
}

// New returns an agent that answers nothing yet: an unscripted tool fails the
// test loudly through a nil result error.
func New() *Fake { return &Fake{handlers: map[string]Handler{}} }

// On scripts a tool.
func (f *Fake) On(tool string, h Handler) *Fake {
	f.mu.Lock()
	f.handlers[tool] = h
	f.mu.Unlock()
	return f
}

// Handler is what a tool is scripted with now (nil when nothing is), so a test
// can add a handler that answers one peer and passes the rest on.
func (f *Fake) Handler(tool string) Handler {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.handlers[tool]
}

// Call implements tg.Caller.
func (f *Fake) Call(_ context.Context, account, tool string, args any) (json.RawMessage, error) {
	raw, _ := json.Marshal(args)
	var a Args
	_ = json.Unmarshal(raw, &a)
	f.mu.Lock()
	f.calls = append(f.calls, Call{Account: account, Tool: tool, Args: a})
	h := f.handlers[tool]
	f.mu.Unlock()
	if h == nil {
		return nil, &unscripted{tool}
	}
	res, err := h(a)
	if err != nil {
		return nil, err
	}
	return json.Marshal(res)
}

// Count is how many times a tool was called.
func (f *Fake) Count(tool string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c.Tool == tool {
			n++
		}
	}
	return n
}

// Calls returns a copy of every call in order.
func (f *Fake) Calls() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Call(nil), f.calls...)
}

type unscripted struct{ tool string }

func (u *unscripted) Error() string { return "fakeagent: tool " + u.tool + " is not scripted" }
