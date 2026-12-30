package sales_test

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/hostline"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/subpage"
)

const shownText = "shown {STATUS_EMOJI} {DAYS_LEFT}d {DATA_LEFT}"

func shown(text string) store.SubItem {
	return store.SubItem{Info: &store.InfoLine{Text: text, Enabled: true}}
}

// outputs is everything the customer of a service can read, by where.
func (r *subRig) outputs(id int64) map[string]string {
	r.t.Helper()
	ctx := context.Background()
	v := r.service(id)
	p, err := r.st.Panel(ctx, v.PanelID)
	if err != nil {
		r.t.Fatal(err)
	}
	token, err := r.st.SubToken(ctx, id)
	if err != nil {
		r.t.Fatal(err)
	}
	h, err := subpage.New(subpage.Options{Store: r.st, BaseURL: "https://shop.example.com", Now: r.clock,
		Configs: r.d.Configs, Sub: r.d.SubFeed, ShowConfigs: func(context.Context) bool { return true }})
	if err != nil {
		r.t.Fatal(err)
	}
	_, feed := get(h, "/s/"+token+"/feed") // base64, decoded by get
	_, raw := get(h, "/s/"+token+"?feed=1")
	_, clash := get(h, "/s/"+token+"?format=clash")
	_, page := get(h, "/s/"+token)
	noDomain := *r.d
	noDomain.PageOn = false
	chat := noDomain.For(ctx, v, p, nil) // the bot's messages and the Mini App
	return map[string]string{"feed": feed, "base64": raw, "clash": clash, "page": page, "chat": strings.Join(chat.Configs, "\n")}
}

// shownTo checks who is told what: the app's body carries the display lines,
// the page and the messages never do.
func (r *subRig) shownTo(id int64, want bool, when string) {
	r.t.Helper()
	for where, body := range r.outputs(id) {
		expect := want && where != "page" && where != "chat"
		if got := strings.Contains(body, "127.0.0.1"); got != expect {
			r.t.Errorf("%s, %s: display lines present = %v\n%s", when, where, got, body[:min(len(body), 400)])
		}
	}
}

// names are the names an app lists for the feed of a service.
func (r *subRig) names(id int64) []string {
	r.t.Helper()
	lines, _ := r.d.SubFeed(context.Background(), r.service(id))
	var out []string
	for _, l := range lines {
		u, err := url.Parse(l)
		if err != nil {
			r.t.Fatal(err)
		}
		name := u.Fragment
		if !hostline.IsInfo(l) {
			name = u.Hostname()
		}
		out = append(out, name)
	}
	return out
}

func TestDisplayLinesStandInTheirPlaceAndFollowTheAccount(t *testing.T) {
	r := newSubRig(t, 2)
	r.sub(0, []int{r.prod.ID}, shown("{USERNAME}"), r.line(0), shown(shownText), r.line(1), shown("end"))
	v := r.sold("a")
	r.sync()
	want := []string{v.Username, "p0.example.com", "shown ✅ 29d 10 GB", "p1.example.com", "end"}
	if got := r.names(v.ID); !slices.Equal(got, want) {
		t.Fatalf("names %q, want %q", got, want)
	}
	if r.accounts() != 2 {
		t.Fatalf("%d accounts", r.accounts())
	}
	r.shownTo(v.ID, true, "active")
	// the values are those of the moment of the fetch
	r.use(0, 4)
	r.sync()
	r.now = r.now.Add(48 * time.Hour)
	if got := r.names(v.ID)[2]; got != "shown ✅ 27d 6 GB" {
		t.Fatalf("later: %q", got)
	}
	body := r.outputs(v.ID)["clash"]
	_, auto, found := strings.Cut(body, `"Auto"`+"\n")
	if !found {
		t.Fatalf("no automatic group:\n%s", body)
	}
	if strings.Contains(auto, "shown") || strings.Contains(auto, `"end"`) {
		t.Fatalf("a display line can be picked by itself:\n%s", auto)
	}
}

// What a finished service is served is what it was served before; the display
// lines then tell the state.
func TestDisplayLinesOfAFinishedService(t *testing.T) {
	for name, c := range map[string]struct {
		finish func(r *subRig, id int64)
		want   string
	}{
		"past its date, not yet marked": {func(r *subRig, id int64) { r.now = r.service(id).ExpiresAt.Add(time.Minute) }, "shown ⌛ 0d 10 GB"},
		"out of volume, not yet marked": {func(r *subRig, id int64) {
			r.setService(id, "used_bytes", r.service(id).VolumeBytes)
		}, "shown 🪫 29d 0 B"},
		"disabled": {func(r *subRig, id int64) { r.setService(id, "status", store.SvcDisabled) }, "shown ❌ 29d 10 GB"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newSubRig(t, 1)
			r.sub(0, []int{r.prod.ID}, shown(shownText), r.line(0))
			v := r.sold("a")
			r.sync()
			c.finish(r, v.ID)
			if got := r.names(v.ID); !slices.Equal(got, []string{c.want, "p0.example.com"}) {
				t.Fatalf("names %q", got)
			}
		})
	}
	t.Run("on hold or removed: no sub at all", func(t *testing.T) {
		r := newSubRig(t, 1)
		r.sub(0, []int{r.prod.ID}, shown(shownText), r.line(0))
		v := r.sold("a")
		r.sync()
		for _, set := range []string{`status = 'on_hold'`, `status = 'removed', removed_at = now()`} {
			if _, err := r.st.Pool().Exec(context.Background(), `update services set `+set+` where id = $1`, v.ID); err != nil {
				t.Fatal(err)
			}
			lines, _ := r.d.SubFeed(context.Background(), r.service(v.ID))
			if slices.ContainsFunc(lines, hostline.IsInfo) {
				t.Fatalf("%s: %q", set, lines)
			}
		}
	})
}

func (r *subRig) setService(id int64, column string, value any) {
	r.t.Helper()
	if _, err := r.st.Pool().Exec(context.Background(), `update services set `+column+` = $2 where id = $1`, id, value); err != nil {
		r.t.Fatal(err)
	}
}

func TestTheSwitchesOfDisplayLines(t *testing.T) {
	r := newSubRig(t, 1)
	ctx := context.Background()
	id := r.sub(0, []int{r.prod.ID}, r.line(0), shown("x"))
	v := r.sold("a")
	r.sync()
	set := func(key, value string) {
		t.Helper()
		if err := r.st.SetSetting(ctx, key, value); err != nil {
			t.Fatal(err)
		}
	}
	set("feature.subs_info", "0")
	r.shownTo(v.ID, false, "subs_info off")
	if subs, _ := r.st.Subs(ctx); len(subs) != 1 || len(subs[0].Items) != 2 {
		t.Fatalf("deleted: %+v", subs)
	}
	set("feature.subs_info", "1")
	r.shownTo(v.ID, true, "back on")
	set("feature.subs", "0") // the service keeps its accounts and so its sub
	r.shownTo(v.ID, true, "subs off, a service with accounts")
	set("feature.subs", "1")

	off := shown("x")
	off.Info.Enabled = false
	r.sub(id, []int{r.prod.ID}, r.line(0), off)
	r.shownTo(v.ID, false, "the line off")
}

func TestASubOfOnlyDisplayLinesIsAnEmptyOne(t *testing.T) {
	r := newSubRig(t, 2)
	ctx := context.Background()
	r.sub(0, []int{r.prod.ID}, shown("x"))
	v := r.sold("a")
	r.sync()
	lines, _ := r.d.SubFeed(ctx, r.service(v.ID))
	if list, _ := r.st.Accounts(ctx, v.ID); len(list) != 0 || len(lines) != 0 || r.accounts() != 1 {
		t.Fatalf("%d rows, %d accounts, lines %q", len(list), r.accounts(), lines)
	}
}

func TestDisplayLinesNeverStandInForPanelLines(t *testing.T) {
	r := newSubRig(t, 2)
	ctx := context.Background()
	r.sub(0, []int{r.prod.ID}, r.line(1), shown("x"))
	v := r.sold("a")
	r.sync()
	// the panel stops listing its config: the sub has no panel line left
	if _, err := r.st.Pool().Exec(ctx, `update configs set missing_since = now() where panel_id = $1`, r.pids[1]); err != nil {
		t.Fatal(err)
	}
	lines, _ := r.d.SubFeed(ctx, r.service(v.ID))
	r.later()
	if slices.ContainsFunc(lines, hostline.IsInfo) || r.status(1) != panel.StatusActive {
		t.Fatalf("lines %q, account %s", lines, r.status(1))
	}
}
