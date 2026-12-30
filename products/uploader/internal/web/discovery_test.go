package web

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/mrjvadi/products/uploader/internal/bulk"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// storeWithD adds the lane's store methods, in memory, to the shared fake.
type storeWithD struct {
	*fakeStore
	codes, deliveries int
	audited           []string
	reports           map[int64]store.Report
}

func (s *storeWithD) SettingsByKeys(_ context.Context, keys []string) (map[string]string, error) {
	out := map[string]string{}
	for _, k := range keys {
		if v := s.settings[k]; v != "" {
			out[k] = v
		}
	}
	return out, nil
}
func (s *storeWithD) SetSettings(_ context.Context, kv map[string]string) error {
	for k, v := range kv {
		s.settings[k] = v
	}
	return nil
}
func (s *storeWithD) DeleteSettings(_ context.Context, keys []string) error {
	for _, k := range keys {
		delete(s.settings, k)
	}
	return nil
}
func (s *storeWithD) CountCodes(context.Context) (int, error)        { return s.codes, nil }
func (s *storeWithD) CountedDeliveries(context.Context) (int, error) { return s.deliveries, nil }
func (s *storeWithD) RunBulk(_ context.Context, actor int64, a bulk.Action, _ int, typed string) (int, error) {
	n := s.codes
	if a == bulk.ResetDownload {
		n = s.deliveries
	}
	if !bulk.Confirmed(a, n, typed) {
		return 0, store.ErrNotConfirmed
	}
	s.audited = append(s.audited, string(a))
	return n, nil
}
func (s *storeWithD) ResetUserDownloads(context.Context, int64, int64, string) (int, error) {
	return 1, nil
}
func (s *storeWithD) UserDeliveries(context.Context, int64, int) ([]store.UserDelivery, error) {
	return []store.UserDelivery{{Slug: "abc", Title: "First", Counted: 1, Total: 2}}, nil
}
func (s *storeWithD) AuditLog(context.Context, int, int64) ([]store.Audit, error) {
	return []store.Audit{{ID: 1, Actor: 100, Action: "bulk.protect"}}, nil
}
func (s *storeWithD) Reports(context.Context, bool, int) ([]store.Report, error) {
	var out []store.Report
	for _, r := range s.reports {
		out = append(out, r)
	}
	return out, nil
}
func (s *storeWithD) Report(_ context.Context, id int64) (store.Report, error) {
	return s.reports[id], nil
}
func (s *storeWithD) HandleReport(_ context.Context, id, _ int64, _ string) (store.Report, error) {
	r, ok := s.reports[id]
	if !ok {
		return store.Report{}, store.ErrNotFound
	}
	if r.Action != "" {
		return store.Report{}, store.ErrAlreadyHandled
	}
	r.Action = store.ReportDismiss
	s.reports[id] = r
	return r, nil
}

func dHarness(t *testing.T) (*harness, *storeWithD) {
	t.Helper()
	h := newHarness(t)
	sd := &storeWithD{fakeStore: h.st, codes: 12, deliveries: 7, reports: map[int64]store.Report{1: {ID: 1, CodeSlug: "abc", Reporter: 9}}}
	h2, err := New(Options{Store: sd, Sponsor: h.sp, Key: h.h.key, Instance: instance, Now: h.h.now, Messenger: h.tg})
	if err != nil {
		t.Fatal(err)
	}
	h.h = h2
	return h, sd
}

func TestMenuRoutesExistOnlyWithTheStore(t *testing.T) {
	expect(t, newHarness(t).do(100, "GET", "/api/menu", nil, nil), http.StatusNotFound)
}

func TestMenuShowsDefaultsAndRejectsWordsAndUnknownKeys(t *testing.T) {
	h, sd := dHarness(t)
	var v textsView
	expect(t, h.do(100, "GET", "/api/menu", nil, &v), http.StatusOK)
	for _, it := range v.Items {
		if _, words := texts.BotKey(it.Key); words {
			t.Fatalf("%s belongs to the texts page", it.Key)
		}
	}
	// A key outside the page is refused, and nothing in the batch is saved.
	for _, other := range []string{"bot.paused", "text.help", "menu.help.label"} {
		w := h.do(100, "PUT", "/api/menu", map[string]any{"values": map[string]string{texts.KeySpamDelay: "5", other: "x"}}, nil)
		expect(t, w, http.StatusBadRequest)
		if sd.settings[texts.KeySpamDelay] != "" || sd.settings[other] != "" {
			t.Fatalf("partial write: %v", sd.settings)
		}
	}
	expect(t, h.do(100, "PUT", "/api/menu", map[string]any{"values": map[string]string{texts.KeySpamDelay: "5"}}, &v), http.StatusOK)
	if sd.settings[texts.KeySpamDelay] != "5" {
		t.Fatal("not saved")
	}
	expect(t, h.do(100, "PUT", "/api/menu", map[string]any{"values": map[string]string{texts.KeySpamDelay: "99999"}}, nil), http.StatusUnprocessableEntity)
	expect(t, h.do(100, "DELETE", "/api/menu/"+texts.KeySpamDelay, nil, nil), http.StatusOK)
	if sd.settings[texts.KeySpamDelay] != "" {
		t.Fatal("reset did not remove the override")
	}
	expect(t, h.do(100, "DELETE", "/api/menu/lock.-100", nil, nil), http.StatusNotFound)
	// Codes admins without settings cannot touch the menu or the texts.
	expect(t, h.do(200, "GET", "/api/menu", nil, nil), http.StatusForbidden)
	expect(t, h.do(200, "GET", "/api/texts", nil, nil), http.StatusForbidden)
	expect(t, h.do(100, "GET", "/api/texts", nil, nil), http.StatusOK)
}

func TestBulkToolsNeedThePermissionAndTheTypedPhrase(t *testing.T) {
	h, sd := dHarness(t)
	var tv toolsView
	expect(t, h.do(100, "GET", "/api/tools", nil, &tv), http.StatusOK)
	if tv.Phrases["delete_all"] != "DELETE 12" || tv.Phrases["reset_downloads"] != "RESET 7" {
		t.Fatalf("%+v", tv.Phrases)
	}
	expect(t, h.do(100, "POST", "/api/tools/delete-all", map[string]string{"confirm": "DELETE 11"}, nil), http.StatusUnprocessableEntity)
	expect(t, h.do(100, "POST", "/api/tools/delete-all", map[string]string{"confirm": ""}, nil), http.StatusUnprocessableEntity)
	if len(sd.audited) != 0 {
		t.Fatal("a wrong phrase ran")
	}
	expect(t, h.do(100, "POST", "/api/tools/delete-all", map[string]string{"confirm": "delete 12"}, nil), http.StatusOK)
	// 200 holds manage_codes but not manage_users: it may not reset downloads.
	expect(t, h.do(200, "POST", "/api/tools/reset-downloads", map[string]string{"confirm": "RESET 7"}, nil), http.StatusForbidden)
	expect(t, h.do(200, "GET", "/api/audit", nil, nil), http.StatusForbidden)
	expect(t, h.do(100, "GET", "/api/audit", nil, nil), http.StatusOK)
}

func TestReportsAreHandledOnce(t *testing.T) {
	h, _ := dHarness(t)
	expect(t, h.do(200, "POST", "/api/reports/1/handle", map[string]string{"action": "ban_reporter"}, nil), http.StatusForbidden)
	expect(t, h.do(200, "POST", "/api/reports/1/handle", map[string]string{"action": "nuke"}, nil), http.StatusBadRequest)
	expect(t, h.do(200, "POST", "/api/reports/1/handle", map[string]string{"action": "dismiss"}, nil), http.StatusOK)
	w := h.do(200, "POST", "/api/reports/1/handle", map[string]string{"action": "dismiss"}, nil)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "already") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	expect(t, h.do(200, "POST", "/api/reports/99/handle", map[string]string{"action": "dismiss"}, nil), http.StatusNotFound)
}
