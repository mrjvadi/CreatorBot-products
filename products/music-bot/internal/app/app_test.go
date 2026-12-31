package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/music-bot/internal/archive"
	"github.com/mrjvadi/products/music-bot/internal/bot"
	"github.com/mrjvadi/products/music-bot/internal/domain"
	"github.com/mrjvadi/products/music-bot/internal/service"
	"github.com/mrjvadi/products/music-bot/internal/store"
	"github.com/mrjvadi/products/music-bot/internal/voice"
	"github.com/mrjvadi/products/music-bot/internal/web"
)

func setup() (*service.Service, *store.Store) {
	st := store.New()
	svc := &service.Service{
		Central: archive.NewMock(archive.SeedFake()),
		Store:   st,
		Plans: service.MockPlans{
			"a": domain.PlanPro,
			"b": domain.PlanFree,
		},
		Voice: service.VoiceDeps{
			Transcriber: voice.MockTranscriber{Text: "باران بهاری", Lang: "fa"},
			Recognizer:  voice.DisabledRecognizer{},
		},
	}
	return svc, st
}

func TestSearchCentralAndPrivateWithLabelAndPriority(t *testing.T) {
	svc, _ := setup()
	priv, err := svc.AddPrivate("a", domain.Track{Title: "باران بهاری", Artist: "خواننده نمونه"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Search("a", "باران", 10)
	if err != nil || len(res) == 0 {
		t.Fatalf("search: %v %v", res, err)
	}
	// duplicate collapses to the private copy, first
	if res[0].ID != priv.ID || res[0].Source != domain.SourcePrivate {
		t.Fatalf("private priority failed: %+v", res[0])
	}
	// other instance sees only central
	resB, _ := svc.Search("b", "باران", 10)
	for _, tr := range resB {
		if tr.Source == domain.SourcePrivate {
			t.Fatalf("private leaked to other instance: %+v", tr)
		}
	}
}

func TestPrivateIsolationOnDeliver(t *testing.T) {
	svc, _ := setup()
	priv, _ := svc.AddPrivate("a", domain.Track{Title: "خاص من", Artist: "من"})
	if _, err := svc.Deliver("b", 1, priv.ID, 0); err != domain.ErrNotFound {
		t.Fatalf("cross-instance deliver should fail, got %v", err)
	}
	if _, err := svc.Deliver("a", 1, priv.ID, 0); err != nil {
		t.Fatalf("own deliver: %v", err)
	}
}

func TestLyricsSearchAndNormalization(t *testing.T) {
	svc, _ := setup()
	res, _ := svc.Search("a", "می‌بارد بر دل", 10) // lyric fragment
	if len(res) == 0 || res[0].ID != "c1" {
		t.Fatalf("lyrics search: %+v", res)
	}
	res, _ = svc.Search("a", "spring rain falling", 10)
	if len(res) == 0 || res[0].ID != "c2" {
		t.Fatalf("en lyrics search: %+v", res)
	}
}

func TestQuotaAndFailClosedAndQualityCap(t *testing.T) {
	svc, _ := setup()
	if _, err := svc.Search("unknown", "x", 1); err != domain.ErrPlanUnknown {
		t.Fatalf("fail-closed plan: %v", err)
	}
	d, err := svc.Deliver("b", 1, "c1", domain.Quality320) // free plan
	if err != nil {
		t.Fatal(err)
	}
	if d.Quality != domain.Quality128 || !d.ShowAds {
		t.Fatalf("free plan cap/ads: %+v", d)
	}
	// exhaust free delivery quota
	svc.Plans.(service.MockPlans)["b"] = domain.Plan{Name: "free", SearchPerDay: 10, DeliverPerDay: 2, MaxQuality: domain.Quality128, MandatoryAds: true}
	if _, err := svc.Deliver("b", 1, "c2", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Deliver("b", 1, "c3", 0); err != domain.ErrQuotaExceeded {
		t.Fatalf("quota: %v", err)
	}
}

func TestFileIDCachePerInstance(t *testing.T) {
	svc, _ := setup()
	d1, _ := svc.Deliver("a", 1, "c1", 0)
	if !d1.NeedsUpload {
		t.Fatal("first delivery should need upload")
	}
	svc.ConfirmUpload("a", "c1", d1.Quality, "file-123")
	d2, _ := svc.Deliver("a", 1, "c1", 0)
	if d2.NeedsUpload || d2.FileID != "file-123" {
		t.Fatalf("cache: %+v", d2)
	}
	d3, _ := svc.Deliver("b", 1, "c1", 0)
	if !d3.NeedsUpload {
		t.Fatal("file_id must not be shared across bots")
	}
}

func TestPrivateCapAllPlans(t *testing.T) {
	svc, _ := setup()
	svc.Plans.(service.MockPlans)["b"] = domain.Plan{Name: "free", PrivateTrackCap: 1, SearchPerDay: 10, DeliverPerDay: 10, MaxQuality: domain.Quality128}
	if _, err := svc.AddPrivate("b", domain.Track{Title: "یک", Artist: "الف"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddPrivate("b", domain.Track{Title: "دو", Artist: "ب"}); err != domain.ErrPrivateCapFull {
		t.Fatalf("cap: %v", err)
	}
}

func TestVoiceSpokenAndRecognizerOff(t *testing.T) {
	svc, _ := setup()
	vr, err := svc.SearchBySpokenVoice("a", voice.Clip{DurationSec: 5})
	if err != nil || vr.Heard != "باران بهاری" || len(vr.Results) == 0 {
		t.Fatalf("spoken voice: %+v %v", vr, err)
	}
	if _, err := svc.SearchByAudio("a", voice.Clip{DurationSec: 5}); err != voice.ErrRecognizerOff {
		t.Fatalf("recognizer off: %v", err)
	}
	// wiring works when a recognizer is connected
	svc.Voice.Recognizer = voice.MockRecognizer{Matches: []voice.Match{{Title: "Midnight City", Artist: "Demo Band", Confidence: 0.9}}}
	vr, err = svc.SearchByAudio("a", voice.Clip{DurationSec: 8})
	if err != nil || len(vr.Results) == 0 || vr.Results[0].ID != "c4" {
		t.Fatalf("audio recognition wiring: %+v %v", vr, err)
	}
	if _, err := svc.SearchBySpokenVoice("a", voice.Clip{DurationSec: 99}); err != voice.ErrTooLong {
		t.Fatalf("too long: %v", err)
	}
}

func TestPlaylistsFollowsSimilarAlbum(t *testing.T) {
	svc, st := setup()
	p := st.CreatePlaylist("a", 7, "شبانه")
	if !st.AddToPlaylist("a", 7, p.ID, "c1") || len(st.Playlists("a", 7)[0].Tracks) != 1 {
		t.Fatal("playlist")
	}
	if len(st.Playlists("b", 7)) != 0 {
		t.Fatal("playlist leaked")
	}
	if !st.ToggleFollow("a", 7, "خواننده نمونه") || len(st.Follows("a", 7)) != 1 {
		t.Fatal("follow")
	}
	if sim := svc.Similar("a", "c1", 5); len(sim) == 0 {
		t.Fatal("similar empty")
	}
	if alb := svc.AlbumTracks("a", "آلبوم اول"); len(alb) != 1 {
		t.Fatalf("album: %+v", alb)
	}
}

func TestBotUXEditVsNew(t *testing.T) {
	svc, _ := setup()
	b := &bot.Bot{Svc: svc, Instance: "a", Lang: "fa"}
	if act := b.SearchResults("باران", 0); act.Kind != bot.EditMessage {
		t.Fatalf("results must edit: %v", act.Kind)
	}
	if act := b.Deliver(1, "c1"); act.Kind != bot.NewMessage {
		t.Fatalf("delivery must be new message: %v", act.Kind)
	}
	if act := b.SearchResults("ناموجودxyz", 0); act.Kind != bot.EditMessage {
		t.Fatal("not-found must edit")
	}
}

func TestPanelPages(t *testing.T) {
	svc, st := setup()
	_, _ = svc.Search("a", "باران", 5)
	_, _ = svc.Search("a", "آهنگ ناموجود", 5)
	panel := &web.Panel{Svc: svc, Store: st, Instance: "a", Plan: domain.PlanPro, Token: "test-token", CSRF: "test-csrf"}
	h := panel.Handler()
	for _, path := range []string{"/", "/private", "/insights", "/settings", "/plan", "/?lang=en", "/api/stats"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer test-token")
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s -> %d", path, rec.Code)
		}
	}
	// add private via panel form
	form := strings.NewReader("csrf=test-csrf&title=تست&artist=خواننده")
	req := httptest.NewRequest(http.MethodPost, "/private/add", form)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer test-token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || len(st.PrivateTracks("a")) != 1 {
		t.Fatalf("panel add: %d", rec.Code)
	}
	// insights shows missed query
	rec = httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/insights", nil)
	req2.Header.Set("Authorization", "Bearer test-token")
	h.ServeHTTP(rec, req2)
	if !strings.Contains(rec.Body.String(), "آهنگ ناموجود") {
		t.Fatal("missed query not in insights")
	}
}

func TestPanelAuthFailClosed(t *testing.T) {
	svc, st := setup()
	panel := &web.Panel{Svc: svc, Store: st, Instance: "a", Plan: domain.PlanPro, Token: "test-token", CSRF: "test-csrf", TokenExpiry: time.Now().Add(-time.Hour)}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer test-token")
	panel.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expired token: %d want 401", rec.Code)
	}
	panel.TokenExpiry = time.Now().Add(time.Hour)
	rec = httptest.NewRecorder()
	panel.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token: %d want 401", rec.Code)
	}
	// POST without CSRF is refused even with a valid token.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/private/add", strings.NewReader("title=x&artist=y"))
	req.Header.Set("Authorization", "Bearer test-token")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	panel.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("no csrf: %d want 403", rec.Code)
	}
}

func TestCentralProvenanceGate(t *testing.T) {
	central := archive.NewMock(nil)
	central.IngestCentral(domain.Track{ID: "x1", Title: "بدون مجوز", Artist: "نامشخص", Qualities: []domain.Quality{domain.Quality128}})
	if len(central.Search("بدون", 10)) != 0 {
		t.Fatal("pending central track published without provenance")
	}
	if central.Approve("x1", domain.Provenance{Source: "s"}) {
		t.Fatal("incomplete provenance approved")
	}
	if !central.Approve("x1", domain.Provenance{Source: "licensed-source", License: "license-1", ReviewedBy: "reviewer-1"}) {
		t.Fatal("complete provenance should approve")
	}
	if len(central.Search("بدون", 10)) != 1 {
		t.Fatal("approved track not searchable")
	}
	central.Withdraw("x1")
	if len(central.Search("بدون", 10)) != 0 {
		t.Fatal("withdrawn track still searchable")
	}
}

func TestDeliverQualityEmptyAndAbovePlan(t *testing.T) {
	svc, _ := setup()
	priv, _ := svc.AddPrivate("b", domain.Track{Title: "فقط بالا", Artist: "الف", Qualities: []domain.Quality{domain.Quality320}})
	if _, err := svc.Deliver("b", 1, priv.ID, 0); err != domain.ErrNoQuality {
		t.Fatalf("above-plan quality err=%v want ErrNoQuality", err)
	}
	// Empty qualities are defaulted by AddPrivate; central empty must not panic.
	central := archive.NewMock([]domain.Track{{ID: "e1", Title: "خالی", Artist: "الف", Status: domain.StatusApproved,
		Provenance: domain.Provenance{Source: "sample", License: "sample", ReviewedBy: "sample", SampleOnly: true}}})
	svc.Central = central
	if _, err := svc.Deliver("a", 1, "e1", 0); err != domain.ErrNoQuality {
		t.Fatalf("empty quality err=%v want ErrNoQuality", err)
	}
}

func TestCentralSTTFailClosed(t *testing.T) {
	stt := voice.CentralSTT{Connected: false}
	if _, _, err := stt.Transcribe(voice.Clip{DurationSec: 5}); err != voice.ErrSTTNotConnected {
		t.Fatalf("stt err=%v want not connected", err)
	}
}
