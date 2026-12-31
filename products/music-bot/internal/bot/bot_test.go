package bot_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mrjvadi/products/music-bot/internal/archive"
	"github.com/mrjvadi/products/music-bot/internal/bot"
	"github.com/mrjvadi/products/music-bot/internal/domain"
	"github.com/mrjvadi/products/music-bot/internal/service"
	"github.com/mrjvadi/products/music-bot/internal/store"
)

// Court group B: every button must dispatch, delivery callbacks must
// not be forgeable, and raw user text must never enter callback data.

func setup() (*bot.Bot, *service.Service, *store.Store) {
	st := store.New()
	svc := &service.Service{
		Central: archive.NewMock(archive.SeedFake()),
		Store:   st,
		Plans:   service.MockPlans{"a": domain.PlanPro},
	}
	return &bot.Bot{Svc: svc, Instance: "a", Lang: "fa", PageSize: 2}, svc, st
}

func button(act bot.Action, labelPart string) (bot.Button, bool) {
	for _, row := range act.Buttons {
		for _, btn := range row {
			if strings.Contains(btn.Text, labelPart) {
				return btn, true
			}
		}
	}
	return bot.Button{}, false
}

func mustButton(t *testing.T, act bot.Action, labelPart string) bot.Button {
	t.Helper()
	btn, ok := button(act, labelPart)
	if !ok {
		t.Fatalf("button %q not found in %+v", labelPart, act.Buttons)
	}
	if len(btn.Data) > 64 || !strings.HasPrefix(btn.Data, "m1.") {
		t.Fatalf("callback data must be a short opaque token, got %q", btn.Data)
	}
	return btn
}

func TestEveryHomeButtonDispatches(t *testing.T) {
	b, _, _ := setup()
	home := b.HomeFor(7)
	for _, label := range []string{"جست‌وجو", "پرتکرارها", "تازه‌ها",
		"علاقه‌مندی‌ها", "پلی‌لیست‌ها", "تاریخچه"} {
		btn := mustButton(t, home, label)
		act := b.HandleCallback(7, btn.Data)
		if act.Kind == bot.Toast && strings.Contains(act.Text, "قدیمی") {
			t.Fatalf("home button %q is dead (stale)", label)
		}
		if act.Text == "" {
			t.Fatalf("home button %q returned empty action", label)
		}
		// Every rendered follow-up button is tokenised too.
		for _, row := range act.Buttons {
			for _, next := range row {
				if !strings.HasPrefix(next.Data, "m1.") {
					t.Fatalf("raw callback data leaked: %q", next.Data)
				}
			}
		}
	}
}

func TestBeginnerPathHomeToTrackAndFavorite(t *testing.T) {
	b, _, st := setup()
	chart := b.HandleCallback(7, mustButton(t, b.HomeFor(7), "پرتکرارها").Data)
	trackBtn := mustButton(t, chart, "🎵")
	delivered := b.HandleCallback(7, trackBtn.Data)
	if delivered.Kind != bot.NewMessage || delivered.TrackID == "" {
		t.Fatalf("delivery must be a new message with a track, got %+v", delivered)
	}
	fav := mustButton(t, delivered, "علاقه‌مندی")
	toast := b.HandleCallback(7, fav.Data)
	if toast.Kind != bot.Toast || !strings.Contains(toast.Text, "اضافه شد") {
		t.Fatalf("favorite toast expected, got %+v", toast)
	}
	if len(st.Favorites("a", 7)) != 1 {
		t.Fatal("favorite not stored")
	}
	// Lyrics / similar / follow under the delivered track all work.
	lyrics := b.HandleCallback(7, mustButton(t, delivered, "متن آهنگ").Data)
	if lyrics.Kind != bot.NewMessage || lyrics.Text == "" {
		t.Fatalf("lyrics action broken: %+v", lyrics)
	}
	similar := b.HandleCallback(7, mustButton(t, delivered, "مشابه‌ها").Data)
	if similar.Kind != bot.EditMessage {
		t.Fatalf("similar must edit, got %+v", similar)
	}
	follow := b.HandleCallback(7, mustButton(t, delivered, "دنبال‌کردن").Data)
	if follow.Kind != bot.Toast || len(st.Follows("a", 7)) != 1 {
		t.Fatalf("follow broken: %+v follows=%v", follow, st.Follows("a", 7))
	}
}

func TestForgedAndStaleCallbacksDeliverNothing(t *testing.T) {
	b, _, st := setup()
	for _, data := range []string{
		"deliver:c1", "fav:c1", "lyrics:c1", "chart", "home", "retry",
		"page:باران:1", "follow:خواننده نمونه", "m1.0123456789abcdef",
		"m1.", "", "deliver:", "page:q:-1",
	} {
		act := b.HandleCallback(7, data)
		if act.Kind != bot.Toast || !strings.Contains(act.Text, "قدیمی") {
			t.Fatalf("forged callback %q must be stale toast, got %+v", data, act)
		}
	}
	if _, deliveries := st.Usage("a"); deliveries != 0 {
		t.Fatalf("forged callbacks charged %d deliveries", deliveries)
	}
}

func TestDeliveryTokenOneTimeAndUserBound(t *testing.T) {
	b, _, st := setup()
	results := b.SearchResultsFor(7, "باران", 0)
	trackBtn := mustButton(t, results, "🎵")
	if strings.Contains(trackBtn.Data, "c1") {
		t.Fatal("track id must not travel in callback data")
	}
	// Another user tapping this button: stale, no delivery.
	if act := b.HandleCallback(8, trackBtn.Data); act.Kind != bot.Toast {
		t.Fatalf("other user's tap must be stale, got %+v", act)
	}
	first := b.HandleCallback(7, trackBtn.Data)
	if first.Kind != bot.NewMessage {
		t.Fatalf("first tap must deliver, got %+v", first)
	}
	// Double tap of the same button: no second delivery/charge.
	second := b.HandleCallback(7, trackBtn.Data)
	if second.Kind != bot.Toast {
		t.Fatalf("double tap must be stale, got %+v", second)
	}
	if _, deliveries := st.Usage("a"); deliveries != 1 {
		t.Fatalf("deliveries charged = %d, want exactly 1", deliveries)
	}
}

func TestPaginationLongPersianQueryWithColon(t *testing.T) {
	b, svc, st := setup()
	for i := 0; i < 5; i++ {
		if _, err := svc.AddPrivate("a", domain.Track{
			Title:  fmt.Sprintf("ترانه ویژه شماره %d", i),
			Artist: "خواننده نمونه",
		}); err != nil {
			t.Fatal(err)
		}
	}
	query := "ترانه: ویژه: " + strings.Repeat("ترانه ویژه ", 10)
	results := b.SearchResultsFor(7, query, 0)
	for _, row := range results.Buttons {
		for _, btn := range row {
			if len(btn.Data) > 64 {
				t.Fatalf("callback over 64 bytes: %q", btn.Data)
			}
			if strings.Contains(btn.Data, "ترانه") || strings.Contains(btn.Data, ":") {
				t.Fatalf("raw query leaked into callback: %q", btn.Data)
			}
		}
	}
	next := mustButton(t, results, "بعدی")
	page2 := b.HandleCallback(7, next.Data)
	if page2.Kind != bot.EditMessage || len(page2.Buttons) == 0 {
		t.Fatalf("page 2 broken: %+v", page2)
	}
	if searches, _ := st.Usage("a"); searches != 1 {
		t.Fatalf("paging must not re-charge search quota, searches=%d", searches)
	}
	// Negative page never panics.
	_ = b.SearchResultsFor(7, "ترانه", -3)
}
