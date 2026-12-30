package web

import (
	"context"
	"encoding/base64"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/uploader/internal/store"
)

// storeWithGuardians adds an in-memory guardian table to the shared fake.
type storeWithGuardians struct {
	*fakeStore
	rows map[string]store.GuardianLink
	keys map[string][]byte
}

func (s *storeWithGuardians) PutGuardian(_ context.Context, in store.GuardianPut) (store.GuardianLink, error) {
	l, ok := s.rows[in.Username]
	if !ok {
		l = store.GuardianLink{Username: in.Username, Mode: "both", CheckLocks: true, ConnectedAt: time.Unix(1, 0)}
	}
	l.KeyID, l.Target = uint16(in.KeyID), in.Target
	if in.Mode != nil {
		l.Mode = *in.Mode
	}
	if in.CheckLocks != nil {
		l.CheckLocks = *in.CheckLocks
	}
	s.rows[in.Username], s.keys[in.Username] = l, in.Key
	return l, nil
}
func (s *storeWithGuardians) PatchGuardian(_ context.Context, u string, m *string, c *bool) (store.GuardianLink, error) {
	l, ok := s.rows[u]
	if !ok {
		return store.GuardianLink{}, store.ErrNotFound
	}
	if m != nil {
		l.Mode = *m
	}
	if c != nil {
		l.CheckLocks = *c
	}
	s.rows[u] = l
	return l, nil
}
func (s *storeWithGuardians) DeleteGuardian(_ context.Context, u string) error {
	if _, ok := s.rows[u]; !ok {
		return store.ErrNotFound
	}
	delete(s.rows, u)
	return nil
}
func (s *storeWithGuardians) Guardians(context.Context) ([]store.GuardianLink, error) {
	var out []store.GuardianLink
	for _, l := range s.rows {
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Username < out[j].Username })
	return out, nil
}

func guardianHarness(t *testing.T) (*harness, *storeWithGuardians) {
	t.Helper()
	h := newHarness(t)
	sg := &storeWithGuardians{fakeStore: h.st, rows: map[string]store.GuardianLink{}, keys: map[string][]byte{}}
	h2, err := New(Options{Store: sg, Sponsor: h.sp, Key: h.h.key, Instance: instance, Now: h.h.now, BotUsername: "@MyUploaderBot"})
	if err != nil {
		t.Fatal(err)
	}
	h.h = h2
	return h, sg
}

func b64key(fill byte) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat(string([]byte{fill}), 32)))
}

type gdConn struct {
	GuardianUsername string `json:"guardian_username"`
	KeyID            int    `json:"key_id"`
	Mode             string `json:"mode"`
	CheckLocks       bool   `json:"check_locks"`
	TargetUsername   string `json:"target_username"`
}

type gdList struct {
	Connections []gdConn `json:"connections"`
	BotUsername string   `json:"bot_username"`
}

func TestGuardianRoutesExistOnlyWithAGuardianStore(t *testing.T) {
	h := newHarness(t)
	expect(t, h.do(100, "GET", "/api/guardian", nil, nil), http.StatusNotFound)
}

func TestPairingAGuardianStoresItAndNeverReturnsTheKey(t *testing.T) {
	h, sg := guardianHarness(t)
	var put map[string]any
	w := h.do(100, "PUT", "/api/guardian", map[string]any{"guardian_username": "@MyGuardBot", "key_id": 7, "key": b64key(0xAB)}, &put)
	expect(t, w, http.StatusOK)
	if len(put) != 2 || put["guardian_username"] != "myguardbot" || put["key_id"] != float64(7) {
		t.Fatalf("PUT reply %v", put)
	}
	if got := sg.keys["myguardbot"]; len(got) != 32 || got[0] != 0xAB {
		t.Fatalf("stored key % x", got)
	}
	if sg.rows["myguardbot"].Target != "myuploaderbot" {
		t.Fatalf("the pairing must remember this bot's @username: %+v", sg.rows["myguardbot"])
	}

	var list gdList
	w = h.do(100, "GET", "/api/guardian", nil, &list)
	expect(t, w, http.StatusOK)
	if len(list.Connections) != 1 || list.Connections[0].Mode != "both" || !list.Connections[0].CheckLocks || list.BotUsername != "myuploaderbot" {
		t.Fatalf("%+v", list)
	}
	if strings.Contains(w.Body.String(), b64key(0xAB)) || strings.Contains(strings.ToLower(w.Body.String()), `"key"`) {
		t.Fatalf("the key must never come back: %s", w.Body.String())
	}
}

func TestRePairingIsIdempotentAndKeepsTheSettings(t *testing.T) {
	h, _ := guardianHarness(t)
	expect(t, h.do(100, "PUT", "/api/guardian", map[string]any{"guardian_username": "myguardbot", "key_id": 1, "key": b64key(1), "mode": "guardian_only", "check_locks": false}, nil), http.StatusOK)
	expect(t, h.do(100, "PUT", "/api/guardian", map[string]any{"guardian_username": "myguardbot", "key_id": 2, "key": b64key(2) + "="}, nil), http.StatusOK) // padded is fine
	var list gdList
	h.do(100, "GET", "/api/guardian", nil, &list)
	c := list.Connections[0]
	if len(list.Connections) != 1 || c.KeyID != 2 || c.Mode != "guardian_only" || c.CheckLocks {
		t.Fatalf("a re-PUT without mode/check_locks must leave them alone: %+v", list)
	}
}

func TestPairingRefusesBadInput(t *testing.T) {
	h, _ := guardianHarness(t)
	for name, body := range map[string]map[string]any{
		"no name":      {"key_id": 1, "key": b64key(1)},
		"bad name":     {"guardian_username": "a b", "key_id": 1, "key": b64key(1)},
		"short name":   {"guardian_username": "bot", "key_id": 1, "key": b64key(1)},
		"no key id":    {"guardian_username": "myguardbot", "key": b64key(1)},
		"id too big":   {"guardian_username": "myguardbot", "key_id": 65536, "key": b64key(1)},
		"negative id":  {"guardian_username": "myguardbot", "key_id": -1, "key": b64key(1)},
		"short key":    {"guardian_username": "myguardbot", "key_id": 1, "key": base64.RawURLEncoding.EncodeToString([]byte("short"))},
		"not base64":   {"guardian_username": "myguardbot", "key_id": 1, "key": "!!!"},
		"std base64":   {"guardian_username": "myguardbot", "key_id": 1, "key": strings.Repeat("+", 43)},
		"bad mode":     {"guardian_username": "myguardbot", "key_id": 1, "key": b64key(1), "mode": "strict"},
		"nothing":      {"guardian_username": "myguardbot"},
		"unknown prop": {"guardian_username": "myguardbot", "key_id": 1, "key": b64key(1), "extra": 1},
	} {
		w := h.do(100, "PUT", "/api/guardian", body, nil)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d: %s", name, w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), b64key(1)) {
			t.Errorf("%s: the key was echoed", name)
		}
	}
	var list gdList
	h.do(100, "GET", "/api/guardian", nil, &list)
	if len(list.Connections) != 0 {
		t.Fatalf("a refused pairing must store nothing: %+v", list)
	}
}

func TestChangingModeAndLockCheckAndDisconnecting(t *testing.T) {
	h, _ := guardianHarness(t)
	expect(t, h.do(100, "PUT", "/api/guardian", map[string]any{"guardian_username": "myguardbot", "key_id": 1, "key": b64key(1)}, nil), http.StatusOK)

	var c gdConn
	expect(t, h.do(100, "PATCH", "/api/guardian/myguardbot", map[string]any{"mode": "guardian_only", "check_locks": false}, &c), http.StatusOK)
	if c.Mode != "guardian_only" || c.CheckLocks {
		t.Fatalf("%+v", c)
	}
	// PUT without a key is the same change.
	expect(t, h.do(100, "PUT", "/api/guardian", map[string]any{"guardian_username": "myguardbot", "check_locks": true}, &c), http.StatusOK)
	if c.Mode != "guardian_only" || !c.CheckLocks {
		t.Fatalf("%+v", c)
	}
	expect(t, h.do(100, "PATCH", "/api/guardian/myguardbot", map[string]any{}, nil), http.StatusBadRequest)
	expect(t, h.do(100, "PATCH", "/api/guardian/myguardbot", map[string]any{"mode": "x"}, nil), http.StatusBadRequest)
	expect(t, h.do(100, "PATCH", "/api/guardian/nobodybot", map[string]any{"mode": "both"}, nil), http.StatusNotFound)
	expect(t, h.do(100, "PUT", "/api/guardian", map[string]any{"guardian_username": "nobodybot", "mode": "both"}, nil), http.StatusNotFound)

	expect(t, h.do(100, "DELETE", "/api/guardian/myguardbot", nil, nil), http.StatusNoContent)
	expect(t, h.do(100, "DELETE", "/api/guardian/myguardbot", nil, nil), http.StatusNotFound)
	expect(t, h.do(100, "DELETE", "/api/guardian/a%20b", nil, nil), http.StatusBadRequest)
}

func TestGuardianPermissions(t *testing.T) {
	h, _ := guardianHarness(t)
	// 200 holds codes and stats, not settings: may look, not change.
	expect(t, h.do(200, "GET", "/api/guardian", nil, nil), http.StatusOK)
	expect(t, h.do(200, "PUT", "/api/guardian", map[string]any{"guardian_username": "myguardbot", "key_id": 1, "key": b64key(1)}, nil), http.StatusForbidden)
	expect(t, h.do(200, "PATCH", "/api/guardian/myguardbot", map[string]any{"mode": "both"}, nil), http.StatusForbidden)
	expect(t, h.do(200, "DELETE", "/api/guardian/myguardbot", nil, nil), http.StatusForbidden)
	expect(t, h.do(0, "GET", "/api/guardian", nil, nil), http.StatusForbidden)
}
