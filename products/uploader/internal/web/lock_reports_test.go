package web

import (
	"context"
	"net/http"
	"testing"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/kit/runreport"
)

type storeWithReportSettings struct {
	*fakeStore
	values map[string]string
}

func (s *storeWithReportSettings) Settings(context.Context) (map[string]string, error) {
	return s.values, nil
}

func (s *storeWithReportSettings) SettingsByKeys(context.Context, []string) (map[string]string, error) {
	return s.values, nil
}

func TestOnlyASettingsAdminReachesTheLockReports(t *testing.T) {
	h := newHarness(t)
	st := &storeWithReportSettings{fakeStore: h.st, values: map[string]string{}}
	// No database: a refused request and the section list never read a run.
	reports := &forcejoin.Reports{Runs: runreport.NewStore(nil, nil)}
	h2, err := New(Options{Store: st, Sponsor: h.sp, Key: h.h.key, Instance: instance, Now: h.h.now, Messenger: h.tg,
		Ext: map[string]any{ExtLockReports: reports}})
	if err != nil {
		t.Fatal(err)
	}
	h.h = h2
	for _, path := range []string{"/api/runs", "/api/runs/R-X", "/api/limits?subject=lock:1", "/api/report-settings"} {
		expect(t, h.do(200, "GET", path, nil, nil), http.StatusForbidden)
	}
	expect(t, h.do(100, "GET", "/api/report-settings", nil, nil), http.StatusOK)
	st.values["feature.report_view"] = "0"
	expect(t, h.do(100, "GET", "/api/report-settings", nil, nil), http.StatusForbidden)
}
