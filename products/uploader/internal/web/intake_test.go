package web

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/mrjvadi/products/uploader/internal/postimport"
	"github.com/mrjvadi/products/uploader/internal/store"
)

type intakeFake struct {
	*fakeStore
	jobs []postimport.Job
}

func (f *intakeFake) CreateImport(_ context.Context, j postimport.Job) (postimport.Job, error) {
	for _, o := range f.jobs {
		if o.State == postimport.Running {
			return postimport.Job{}, store.ErrConflict
		}
	}
	j.ID, j.State, j.Next = int64(len(f.jobs)+1), postimport.Running, j.First
	f.jobs = append(f.jobs, j)
	return j, nil
}

func (f *intakeFake) LatestImport(context.Context) (postimport.Job, error) {
	if len(f.jobs) == 0 {
		return postimport.Job{}, store.ErrNotFound
	}
	return f.jobs[len(f.jobs)-1], nil
}

func (f *intakeFake) CancelImport(_ context.Context, id int64) error {
	for i := range f.jobs {
		if f.jobs[i].ID == id && f.jobs[i].State == postimport.Running {
			f.jobs[i].State = postimport.Cancelled
			return nil
		}
	}
	return store.ErrNotFound
}

func intakeHarness(t *testing.T) (*harness, *intakeFake) {
	t.Helper()
	hs := newHarness(t)
	f := &intakeFake{fakeStore: hs.st}
	h, err := New(Options{Store: f, Sponsor: hs.sp, Key: hs.h.key, Instance: instance, TokenFingerprint: "fp-current-token", Now: hs.h.now})
	if err != nil {
		t.Fatal(err)
	}
	hs.h = h
	return hs, f
}

func TestTheGroupingSettingIsOffByDefaultAndNeedsTheSettingsPermission(t *testing.T) {
	hs, _ := intakeHarness(t)
	var got struct {
		Grouping groupingView `json:"grouping"`
		Job      *importView  `json:"job"`
	}
	if w := hs.do(100, "GET", "/api/intake", nil, &got); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	if got.Grouping != (groupingView{On: false, Window: 10, Min: 5, Max: 60}) || got.Job != nil {
		t.Fatalf("%+v", got)
	}
	body := map[string]any{"on": true, "window": 25}
	if w := hs.do(200, "PUT", "/api/intake/grouping", body, nil); w.Code != http.StatusForbidden {
		t.Fatal("manage codes is not manage settings", w.Code)
	}
	for _, window := range []int{4, 61} {
		if w := hs.do(100, "PUT", "/api/intake/grouping", map[string]any{"on": true, "window": window}, nil); w.Code != http.StatusBadRequest {
			t.Fatal(window, w.Code)
		}
	}
	if w := hs.do(100, "PUT", "/api/intake/grouping", body, nil); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	hs.do(100, "GET", "/api/intake", nil, &got)
	if !got.Grouping.On || got.Grouping.Window != 25 {
		t.Fatalf("%+v", got.Grouping)
	}
}

func TestThePanelStartsOneImportFromTwoLinksAndCancelsIt(t *testing.T) {
	hs, f := intakeHarness(t)
	start := func(first, last, mode string) (int, string) {
		w := hs.do(200, "POST", "/api/intake/import", map[string]any{"first": first, "last": last, "mode": mode}, nil)
		return w.Code, w.Body.String()
	}
	for _, bad := range [][4]string{
		{"nonsense", "https://t.me/ch_one/2", "each", "bad_link"},
		{"https://t.me/ch_one/1", "https://t.me/ch_two/2", "each", "other_channel"},
		{"https://t.me/ch_one/9", "https://t.me/ch_one/2", "each", "bad_range"},
		{"https://t.me/ch_one/1", "https://t.me/ch_one/201", "each", "bad_range"},
		{"https://t.me/ch_one/1", "https://t.me/ch_one/2", "all", "bad_mode"},
	} {
		code, body := start(bad[0], bad[1], bad[2])
		if code != http.StatusBadRequest || !strings.Contains(body, bad[3]) {
			t.Errorf("%v: %d %s", bad, code, body)
		}
	}
	if code, body := start("https://t.me/ch_one/1", "https://t.me/CH_one/200", "one"); code != http.StatusOK {
		t.Fatal(code, body)
	}
	if j := f.jobs[0]; j.UserID != 200 || j.Source != "@ch_one" || j.First != 1 || j.Last != 200 {
		t.Fatalf("%+v", j)
	}
	if code, body := start("https://t.me/ch_one/1", "https://t.me/ch_one/2", "one"); code != http.StatusConflict || !strings.Contains(body, "running") {
		t.Fatal(code, body)
	}
	if w := hs.do(200, "POST", "/api/intake/import/1/cancel", nil, nil); w.Code != http.StatusNoContent {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := hs.do(200, "POST", "/api/intake/import/1/cancel", nil, nil); w.Code != http.StatusNotFound {
		t.Fatal(w.Code)
	}
}
