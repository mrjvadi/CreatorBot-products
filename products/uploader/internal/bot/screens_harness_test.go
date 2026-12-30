package bot_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/bot/ui/uitest"
)

// The shared screen harness of the UX redesign (docs/bot-ux-spec.md section 8,
// tests 1 to 4). Each work package registers its flows from its own _test.go:
//
//	func init() {
//		RegisterFlow(Flow{Section: "B کدها", Name: "صفحهٔ کد", Run: func(t *testing.T, h *Harness) {
//			h.Say(owner, "/info abc")
//			h.Press(owner, "c:o:"+id)
//		}})
//	}
//
// A flow drives the bot through its real Handle with the fake Telegram on the
// real store, exactly like the other tests here. The harness then, for every
// message the flow made: validates the HTML (TestEveryScreenIsValidTelegramHTML),
// checks the guide's shape rules (TestScreensFollowTheGuideShape), and writes
// docs/bot-screens.md (TestWriteScreensDoc). TestInventoryCoversEveryCommandAndCallback
// guards that nothing the spec's inventory lists disappears.

// Flow is one scripted walk through some screens.
type Flow struct {
	Section string // groups flows in docs/bot-screens.md ("A ...", "B ...", "kit")
	Name    string
	// Opts relaxes the shape rules for this flow (the home, a progress screen).
	Opts uitest.Opts
	Run  func(t *testing.T, h *Harness)
}

var flowRegistry []Flow

// RegisterFlow adds a flow. Call it from init() of a _test.go file.
func RegisterFlow(f Flow) {
	if f.Section == "" || f.Name == "" || f.Run == nil {
		panic("RegisterFlow: a flow needs a Section, a Name and a Run")
	}
	for _, o := range flowRegistry {
		if o.Section == f.Section && o.Name == f.Name {
			panic(fmt.Sprintf("RegisterFlow: %s / %s is registered twice", f.Section, f.Name))
		}
	}
	flowRegistry = append(flowRegistry, f)
}

// Harness is the rig plus what the screen checks need.
type Harness struct {
	*rig
	ctx context.Context
}

func newHarness(t *testing.T) *Harness {
	return &Harness{rig: setup(t), ctx: context.Background()}
}

// Say sends a text message from a user; Press presses an inline button.
func (h *Harness) Say(from int64, text string)   { h.rig.say(from, text) }
func (h *Harness) Press(from int64, data string) { h.rig.press(from, data) }

// Render shows a kit screen to the owner as a new message, as a result would.
func (h *Harness) Render(s ui.Screen) int64 { return h.bot.Render(h.ctx, owner, 0, s) }

// Shots are the messages the bot sent (and edits it made) so far, in order.
func (h *Harness) Shots() []uitest.Shot {
	h.tg.mu.Lock()
	defer h.tg.mu.Unlock()
	var out []uitest.Shot
	for _, s := range h.tg.out {
		if s.file != "" {
			continue
		}
		sh := uitest.Shot{Chat: s.chat, Text: s.text, KB: s.kb}
		if rest, ok := strings.CutPrefix(s.text, "[edit] "); ok {
			sh.Edit, sh.Text = true, rest
		}
		out = append(out, sh)
	}
	return out
}

// runFlows runs every flow in its own subtest on a fresh rig and hands the
// shots to check.
func runFlows(t *testing.T, check func(t *testing.T, f Flow, shots []uitest.Shot)) {
	t.Helper()
	if len(flowRegistry) == 0 {
		t.Skip("no flows registered")
	}
	for _, f := range flowRegistry {
		t.Run(f.Section+"/"+f.Name, func(t *testing.T) {
			h := newHarness(t)
			f.Run(t, h)
			check(t, f, h.Shots())
		})
	}
}

func TestEveryScreenIsValidTelegramHTML(t *testing.T) {
	runFlows(t, func(t *testing.T, f Flow, shots []uitest.Shot) {
		for i, s := range shots {
			if m := uitest.ValidateHTML(s.Text); m != "" {
				t.Errorf("message %d: invalid HTML (%s) in %q", i+1, m, s.Text)
			}
		}
	})
}

func TestScreensFollowTheGuideShape(t *testing.T) {
	runFlows(t, func(t *testing.T, f Flow, shots []uitest.Shot) {
		for i, s := range shots {
			if s.KB == nil && !strings.HasPrefix(s.Text, "<b>") {
				continue // a plain result line: only the HTML rule applies (checked above)
			}
			for _, p := range uitest.CheckScreen(s.Text, s.KB, f.Opts) {
				t.Errorf("message %d: %s\n%s\n%s", i+1, p, s.Text, uitest.FormatButtons(s.KB))
			}
		}
	})
}

// TestWriteScreensDoc regenerates docs/bot-screens.md from the flows. The
// file is generated: nobody edits it by hand.
func TestWriteScreensDoc(t *testing.T) {
	if len(flowRegistry) == 0 {
		t.Skip("no flows registered")
	}
	bySection := map[string][]uitest.Section{}
	var names []string
	order := append([]Flow(nil), flowRegistry...)
	sort.SliceStable(order, func(i, j int) bool { return order[i].Section < order[j].Section })
	for _, f := range order {
		h := newHarness(t)
		f.Run(t, h)
		if _, ok := bySection[f.Section]; !ok {
			names = append(names, f.Section)
		}
		bySection[f.Section] = append(bySection[f.Section], uitest.Section{Title: f.Section + " · " + f.Name, Shots: h.Shots()})
	}
	var all []uitest.Section
	for _, n := range names {
		all = append(all, bySection[n]...)
	}
	path := filepath.Join("..", "..", "docs", "bot-screens.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(uitest.RenderDoc(all)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// inventoryTestOnly are callback prefixes registered by tests; inventoryNew are
// the new domains of spec section 6, which the old inventory table cannot list.
var (
	inventoryTestOnly = map[string]bool{"zk:": true, "regdup:": true, "regcb:": true} // registered by tests
	inventoryNew      = map[string]bool{"a:": true, "c:": true, "n:": true, "tx:": true, "se:": true, "st:": true, "pl:": true, "ad:": true, "bk:": true, "u:": true, "in:": true,
		"im:": true, "ig:": true, "igs:": true, // import from a channel, grouping and its setting
		"ln:": true,                           // named links of a code
		"wl:": true, "sr:": true, "by:": true, // wallet, series, the shared buying flow (docs/bot-ux-spec.md section 6)
		"rf:": true} // invitations
)

// TestInventoryCoversEveryCommandAndCallback reads the two tables of
// docs/bot-ux-spec.md section 1 and fails when a listed command or callback
// prefix is no longer reachable, or when the bot answers one the table does
// not list (so the table cannot silently rot).
func TestInventoryCoversEveryCommandAndCallback(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "bot-ux-spec.md"))
	if err != nil {
		t.Fatal(err)
	}
	inv := uitest.ParseInventory(string(raw))
	if len(inv.Commands) < 50 || len(inv.Prefixes) < 10 {
		t.Fatalf("parsed only %d commands and %d prefixes from the spec; did the table format change?", len(inv.Commands), len(inv.Prefixes))
	}
	has := func(list []string) map[string]bool {
		m := map[string]bool{}
		for _, x := range list {
			m[x] = true
		}
		return m
	}
	botCmds, docCmds := has(bot.CommandNames()), has(inv.Commands)
	for _, c := range inv.Commands {
		if !botCmds[c] {
			t.Errorf("/%s is listed in the spec inventory but the bot no longer answers it", c)
		}
	}
	for c := range botCmds {
		if !docCmds[c] && !inventoryUndocumentedCommands[c] && !strings.HasPrefix(c, "regtest_") { // regtest_* is test-only (spec 1.1)
			t.Errorf("/%s is answered by the bot but missing from the spec inventory (add a row to docs/bot-ux-spec.md section 1.1)", c)
		}
	}
	botPre, docPre := has(bot.CallbackPrefixes()), has(inv.Prefixes)
	for _, p := range inv.Prefixes {
		if !botPre[p] {
			t.Errorf("callback %s is listed in the spec inventory but no route handles it", p)
		}
	}
	for p := range botPre {
		if !docPre[p] && !inventoryNew[p] && !inventoryTestOnly[p] {
			t.Errorf("callback %s is routed but missing from the spec inventory", p)
		}
	}
}

var inventoryUndocumentedCommands = map[string]bool{}
