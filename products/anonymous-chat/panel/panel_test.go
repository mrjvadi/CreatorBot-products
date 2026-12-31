package panel

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mrjvadi/products/anonymous-chat/inbox"
)

const (
	instA  = inbox.InstanceID("panel-a")
	instB  = inbox.InstanceID("panel-b")
	ownerA = int64(1001)
	ownerB = int64(1002)
	sender = int64(999001)
)

func setup(t *testing.T) (*inbox.Service, string) {
	t.Helper()
	svc, err := inbox.New(inbox.Config{
		Store:       inbox.NewMemoryStore(),
		Secret:      []byte("test-secret-test-secret-test-secret-0123456789"),
		SnapshotKey: []byte("0123456789abcdef0123456789abcdef"),
		Upgrader:    &inbox.MockUpgrader{},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = svc.Configure(instA, ownerA, nil)
	_, _ = svc.Configure(instB, ownerB, nil)
	token, _, err := svc.RotateLink(instA, ownerA, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Submit(context.Background(), instA, token, sender, "پیام محرمانه تست", "fa"); err != nil {
		t.Fatal(err)
	}
	return svc, token
}

func muxFor(h *Handler) *http.ServeMux {
	mux := http.NewServeMux()
	h.Routes(mux, "/inbox")
	return mux
}

func get(t *testing.T, mux *http.ServeMux, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	return rec.Code, rec.Body.String()
}

func TestPanelFailClosedWithoutAuth(t *testing.T) {
	svc, _ := setup(t)
	mux := muxFor(&Handler{Service: svc}) // Auth nil
	for _, path := range []string{"/inbox", "/inbox/api/stats", "/inbox/api/reports", "/inbox/api/blocks"} {
		if code, _ := get(t, mux, path); code != http.StatusForbidden {
			t.Fatalf("%s without auth = %d, want 403", path, code)
		}
	}
}

func TestPanelNoIdentityOrText(t *testing.T) {
	svc, _ := setup(t)
	mux := muxFor(&Handler{Service: svc, Auth: func(r *http.Request) (Session, bool) {
		return Session{InstanceID: instA, OwnerID: ownerA, Lang: "fa"}, true
	}})
	for _, path := range []string{"/inbox", "/inbox/api/stats", "/inbox/api/threads",
		"/inbox/api/reports", "/inbox/api/blocks", "/inbox/api/settings"} {
		code, body := get(t, mux, path)
		if code != http.StatusOK {
			t.Fatalf("%s = %d: %s", path, code, body)
		}
		if strings.Contains(body, "999001") || strings.Contains(body, "محرمانه") {
			t.Fatalf("%s leaks identity/text: %s", path, body)
		}
	}
	// Dashboard is RTL Persian by default, LTR English on request.
	_, body := get(t, mux, "/inbox")
	if !strings.Contains(body, `dir="rtl"`) {
		t.Fatal("fa page must be rtl")
	}
	_, body = get(t, mux, "/inbox?lang=en")
	if !strings.Contains(body, `dir="ltr"`) {
		t.Fatal("en page must be ltr")
	}
}

// Instance comes from the session only: B's session cannot see A's data,
// and query parameters cannot redirect it.
func TestPanelInstanceIsolation(t *testing.T) {
	svc, _ := setup(t)
	mux := muxFor(&Handler{Service: svc, Auth: func(r *http.Request) (Session, bool) {
		return Session{InstanceID: instB, OwnerID: ownerB, Lang: "en"}, true
	}})
	code, body := get(t, mux, "/inbox/api/threads?instance=panel-a")
	if code != http.StatusOK || !strings.Contains(body, `"total":0`) {
		t.Fatalf("B sees A data: %d %s", code, body)
	}
	code, body = get(t, mux, "/inbox/api/stats")
	if code != http.StatusOK || !strings.Contains(body, `"received_period":0`) {
		t.Fatalf("B stats polluted: %d %s", code, body)
	}
}

func TestPanelSnapshotNeedsAudit(t *testing.T) {
	svc, _ := setup(t)
	ctx := context.Background()
	views, _, _ := svc.ListForOwner(instA, ownerA, 0, 8)
	rep, err := svc.Report(ctx, instA, inbox.RoleOwner, ownerA, views[0].Code, inbox.ReportSpam)
	if err != nil {
		t.Fatal(err)
	}
	auth := func(r *http.Request) (Session, bool) {
		return Session{InstanceID: instA, OwnerID: ownerA, Lang: "fa"}, true
	}
	// Without Audit: forbidden even for the owner.
	mux := muxFor(&Handler{Service: svc, Auth: auth})
	if code, _ := get(t, mux, "/inbox/api/reports/"+rep.ID+"/snapshot"); code != http.StatusForbidden {
		t.Fatalf("snapshot without audit = %d", code)
	}
	// With Audit: revealed, audited, and still identity-free.
	audited := ""
	mux = muxFor(&Handler{Service: svc, Auth: auth, Audit: func(s Session, action, target string) {
		audited = action + ":" + target
	}})
	code, body := get(t, mux, "/inbox/api/reports/"+rep.ID+"/snapshot")
	if code != http.StatusOK {
		t.Fatalf("snapshot = %d: %s", code, body)
	}
	if audited == "" {
		t.Fatal("snapshot view was not audited")
	}
	if strings.Contains(body, "999001") {
		t.Fatalf("snapshot leaks identity: %s", body)
	}
}

func TestPanelSettingsGroupedAndPlanNotEditable(t *testing.T) {
	svc, _ := setup(t)
	mux := muxFor(&Handler{Service: svc, Auth: func(r *http.Request) (Session, bool) {
		return Session{InstanceID: instA, OwnerID: ownerA, Lang: "fa"}, true
	}})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/inbox/api/settings",
		strings.NewReader(`{"enabled":true,"allow_follow_up":false,"blocked_words":["x"],"plan":"paid","monthly_quota":99999}`))
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("settings post = %d: %s", rec.Code, rec.Body.String())
	}
	st, _ := svc.OwnerSettings(instA, ownerA)
	if st.Plan == inbox.PlanPaid || st.MonthlyQuota == 99999 {
		t.Fatal("plan/quota must not be editable via settings")
	}
	if st.AllowFollowUp {
		t.Fatal("allow_follow_up not applied")
	}
}
