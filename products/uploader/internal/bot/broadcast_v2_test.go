package bot_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Lane E: broadcast kinds. The bot is driven with a fake Telegram that can
// copy, forward, pin and send with options, and whose answers a test can
// script per method ("copy", "forward", "text", "file", "pin", "delete").

type scripted struct {
	mu      sync.Mutex
	errs    map[string][]error
	calls   map[string]int
	copies  []copyCall
	fwds    []copyCall
	pins    []int64
	plain   []string // text sent through SendMessageOpts (no escaping applied)
	parse   []string
	deleted [][2]int64
	// hook, if set, runs before the scripted errors and may fail the call.
	hook func(method string, n int) error
}

type copyCall struct{ to, from, msg int64 }

// tgE is fakeTG plus the extension interfaces Lane E uses.
type tgE struct {
	*fakeTG
	s *scripted
}

func (f *tgE) next(method string) error {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()
	f.s.calls[method]++
	if f.s.hook != nil {
		if err := f.s.hook(method, f.s.calls[method]); err != nil {
			return err
		}
	}
	if q := f.s.errs[method]; len(q) > 0 {
		f.s.errs[method] = q[1:]
		return q[0]
	}
	return nil
}

func (f *tgE) SendMessage(ctx context.Context, chat int64, text string, kb *tg.InlineKeyboardMarkup) (tg.Message, error) {
	if chat != owner {
		if err := f.next("text"); err != nil {
			return tg.Message{}, err
		}
	}
	return f.fakeTG.SendMessage(ctx, chat, text, kb)
}

func (f *tgE) SendFile(ctx context.Context, chat int64, kind, id, cap string) (tg.Message, error) {
	if err := f.next("file"); err != nil {
		return tg.Message{}, err
	}
	return f.fakeTG.SendFile(ctx, chat, kind, id, cap)
}

func (f *tgE) DeleteMessage(ctx context.Context, chat, id int64) error {
	if err := f.next("delete"); err != nil {
		return err
	}
	f.s.mu.Lock()
	f.s.deleted = append(f.s.deleted, [2]int64{chat, id})
	f.s.mu.Unlock()
	return f.fakeTG.DeleteMessage(ctx, chat, id)
}

func (f *tgE) SendMessageOpts(ctx context.Context, chat int64, text string, o tg.SendOpts) (tg.Message, error) {
	if err := f.next("text"); err != nil {
		return tg.Message{}, err
	}
	if f.fakeTG.blocked[chat] {
		return tg.Message{}, &tg.APIError{Code: 403, Description: "Forbidden: bot was blocked by the user"}
	}
	f.s.mu.Lock()
	f.s.plain = append(f.s.plain, text)
	f.s.parse = append(f.s.parse, o.ParseMode)
	f.s.mu.Unlock()
	return f.fakeTG.SendMessage(ctx, chat, text, o.ReplyMarkup)
}
func (f *tgE) SendFileOpts(ctx context.Context, chat int64, kind, id, cap string, _ tg.SendOpts) (tg.Message, error) {
	return f.SendFile(ctx, chat, kind, id, cap)
}
func (f *tgE) SendMediaGroupExt(context.Context, int64, []tg.InputMediaExt, bool) ([]tg.Message, error) {
	return nil, nil
}

func (f *tgE) CopyMessage(_ context.Context, to, from, msg int64, _ tg.CopyOpts) (tg.MessageID, error) {
	if err := f.next("copy"); err != nil {
		return tg.MessageID{}, err
	}
	if f.fakeTG.blocked[to] {
		return tg.MessageID{}, &tg.APIError{Code: 403, Description: "Forbidden: bot was blocked by the user"}
	}
	f.fakeTG.mu.Lock()
	f.fakeTG.nextID++
	id := f.fakeTG.nextID
	f.fakeTG.mu.Unlock()
	f.s.mu.Lock()
	f.s.copies = append(f.s.copies, copyCall{to, from, msg})
	f.s.mu.Unlock()
	return tg.MessageID{MessageID: id}, nil
}
func (f *tgE) CopyMessages(context.Context, int64, int64, []int64, bool) ([]tg.MessageID, error) {
	return nil, nil
}
func (f *tgE) ForwardMessage(_ context.Context, to, from, msg int64, _ bool) (tg.Message, error) {
	if err := f.next("forward"); err != nil {
		return tg.Message{}, err
	}
	f.fakeTG.mu.Lock()
	f.fakeTG.nextID++
	id := f.fakeTG.nextID
	f.fakeTG.mu.Unlock()
	f.s.mu.Lock()
	f.s.fwds = append(f.s.fwds, copyCall{to, from, msg})
	f.s.mu.Unlock()
	return tg.Message{MessageID: id}, nil
}
func (f *tgE) ForwardMessages(context.Context, int64, int64, []int64, bool) ([]tg.MessageID, error) {
	return nil, nil
}
func (f *tgE) PinChatMessage(_ context.Context, chat, msg int64, _ bool) error {
	if err := f.next("pin"); err != nil {
		return err
	}
	f.s.mu.Lock()
	f.s.pins = append(f.s.pins, chat)
	f.s.mu.Unlock()
	return nil
}

// setupE is setup() with the richer fake.
func setupE(t *testing.T) (*rig, *scripted) {
	t.Helper()
	app, ownerDSN := os.Getenv("UPLOADER_TEST_DSN"), os.Getenv("UPLOADER_TEST_OWNER_DSN")
	if app == "" || ownerDSN == "" {
		t.Skip("UPLOADER_TEST_DSN and UPLOADER_TEST_OWNER_DSN are not both set")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, ownerDSN)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `select set_config('uploader.instance', 'inst_bot', false)`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `delete from pay_deposits; delete from pay_events; delete from pay_details; delete from pay_access; delete from pay_cards; delete from pay_methods; delete from series_entitlements; delete from wallet_ledger; delete from wallet_balances; delete from payments where series_id is not null; delete from series; delete from broadcasts; delete from codes; delete from folders; delete from admins; delete from settings; delete from users`); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close(ctx)
	st, err := store.Open(ctx, app, "inst_bot")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	if err := st.EnsureOwner(ctx, owner); err != nil {
		t.Fatal(err)
	}
	restore := bot.NoRetrySlack()
	t.Cleanup(restore)

	s := &scripted{errs: map[string][]error{}, calls: map[string]int{}}
	base := newTG()
	e := &tgE{fakeTG: base, s: s}
	r := &rig{tg: base, sp: &fakeSponsor{}, mem: &fakeMember{in: map[int64]map[int64]bool{}}, st: st,
		now: time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC), reports: &fakeReporter{}}
	r.nowRef = &r.now
	b, err := bot.New(e, st, r.sp, r.mem, bot.Config{BotID: botSelf, TokenFingerprint: fp, Reporter: r.reports, Instance: "inst_bot"},
		func() time.Time { return *r.nowRef }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	return r, s
}

func (r *rig) users(ids ...int64) {
	for _, u := range ids {
		r.say(u, "hello")
	}
	r.tg.reset()
}

// quiet takes the owner out of the audience: they talk to the bot to run the
// test, so they are a user too, and counting them would only add noise.
func (r *rig) quiet() {
	_ = r.st.MarkBlocked(context.Background(), owner)
}

func rl429() error {
	return &tg.APIError{Code: 429, Description: "Too Many Requests", RetryAfter: time.Millisecond}
}

// firstBroadcast reads the newest broadcast.
func firstBroadcast(t *testing.T, r *rig) store.Broadcast {
	t.Helper()
	list, err := r.st.Broadcasts(context.Background(), 5)
	if err != nil || len(list) == 0 {
		t.Fatalf("broadcasts: %v %v", list, err)
	}
	return list[0]
}

func sentTo(r *rig, pred func(sent) bool) []int64 {
	var out []int64
	r.tg.mu.Lock()
	defer r.tg.mu.Unlock()
	for _, s := range r.tg.out {
		if pred(s) {
			out = append(out, s.chat)
		}
	}
	return out
}

// ── text ────────────────────────────────────────────────────────────────────

func TestTextBroadcastIsPlainUnlessHTMLAskedFor(t *testing.T) {
	r, s := setupE(t)
	ctx := context.Background()
	r.users(801, 802)
	r.say(owner, "/bc text pin <b>5 & 6</b>")
	if got := r.tg.last().text; !strings.Contains(got, "آماده") {
		t.Fatalf("confirm prompt: %q", got)
	}
	bc := firstBroadcast(t, r)
	if bc.Kind != store.KindText || bc.Status != store.BroadcastReady || !bc.Pin || bc.ParseHTML || bc.Text != "<b>5 & 6</b>" {
		t.Fatalf("draft: %+v", bc)
	}
	r.press(owner, fmt.Sprintf("bc:go:%d", bc.ID))
	r.quiet()
	r.bot.RunOneBroadcast(ctx)

	if len(s.plain) != 2 || s.plain[0] != "<b>5 & 6</b>" || s.parse[0] != "" {
		t.Fatalf("text must arrive as typed, no parse mode: %q %q", s.plain, s.parse)
	}
	if len(s.pins) != 2 {
		t.Fatalf("pinned in %v", s.pins)
	}
	got, _ := r.st.Broadcast(ctx, bc.ID)
	if got.Status != store.BroadcastDone || got.Sent != 2 || got.Messages != 2 {
		t.Fatalf("after run: %+v", got)
	}

	// With html, the parse mode goes along.
	r.say(owner, "/bc text html <b>bold</b>")
	bc = firstBroadcast(t, r)
	r.press(owner, fmt.Sprintf("bc:go:%d", bc.ID))
	s.plain, s.parse = nil, nil
	r.quiet()
	r.bot.RunOneBroadcast(ctx)
	if len(s.parse) != 2 || s.parse[0] != "HTML" {
		t.Fatalf("html parse mode: %q", s.parse)
	}
}

// ── copy ────────────────────────────────────────────────────────────────────

func TestCopyBroadcastFlowEndToEnd(t *testing.T) {
	r, s := setupE(t)
	ctx := context.Background()
	r.users(811, 812, 813)
	r.tg.blocked[813] = true

	// A stranger gets nothing from /bc.
	r.say(811, "/bc copy")
	if got := r.tg.last().text; !strings.Contains(got, "نمی‌شناسم") {
		t.Fatalf("stranger: %q", got)
	}

	r.say(owner, "/bc copy pin del=30")
	bc := firstBroadcast(t, r)
	if bc.Kind != store.KindCopy || bc.Status != store.BroadcastAwaiting || !bc.Pin || bc.AutoDeleteAfter != 30*time.Minute {
		t.Fatalf("draft: %+v", bc)
	}
	// The next message the admin sends is the content.
	r.bot.Handle(ctx, tg.Update{Message: &tg.Message{MessageID: 55, From: &tg.User{ID: owner}, Chat: tg.Chat{ID: owner, Type: "private"},
		Document: &tg.FileRef{FileID: "p", FileUniqueID: "up"}, Caption: "new year offer"}})
	bc = firstBroadcast(t, r)
	if bc.Status != store.BroadcastReady || bc.SrcChatID != owner || bc.SrcMessageID != 55 || bc.Text != "new year offer" {
		t.Fatalf("ready: %+v", bc)
	}
	if got := r.tg.last().text; !strings.Contains(got, "new year offer") || r.tg.last().kb == nil {
		t.Fatalf("confirm prompt: %+v", r.tg.last())
	}
	// Nothing is sent before the admin says so.
	r.bot.RunOneBroadcast(ctx)
	if len(s.copies) != 0 {
		t.Fatal("sent before confirmation")
	}
	r.press(owner, fmt.Sprintf("bc:go:%d", bc.ID))
	r.tg.reset()
	r.quiet()
	r.bot.RunOneBroadcast(ctx)

	if len(s.copies) != 2 {
		t.Fatalf("copies: %+v", s.copies)
	}
	for _, c := range s.copies {
		if c.from != owner || c.msg != 55 {
			t.Fatalf("copy source: %+v", c)
		}
	}
	got, _ := r.st.Broadcast(ctx, bc.ID)
	if got.Status != store.BroadcastDone || got.Sent != 2 || got.Blocked != 1 || got.Messages != 2 || len(s.pins) != 2 {
		t.Fatalf("after run: %+v pins=%v", got, s.pins)
	}
	// The live status message in the admin's chat was edited.
	var edits int
	for _, o := range r.tg.out {
		if strings.HasPrefix(o.text, "[edit]") && strings.Contains(o.text, "تمام شد") {
			edits++
		}
	}
	if edits == 0 {
		t.Fatalf("no final status edit: %+v", r.tg.out)
	}

	// Delete now: stops nothing (done), marks every message due, the sweep deletes.
	n, err := r.st.RequestBroadcastDelete(ctx, bc.ID)
	if err != nil || n != 2 {
		t.Fatalf("request delete: %d %v", n, err)
	}
	r.bot.SweepBroadcastDeletes(ctx)
	got, _ = r.st.Broadcast(ctx, bc.ID)
	if len(s.deleted) != 2 || got.Deleted != 2 || got.DeleteRequestedAt.IsZero() {
		t.Fatalf("delete-now: deleted=%v row=%+v", s.deleted, got)
	}
	r.bot.SweepBroadcastDeletes(ctx)
	if len(s.deleted) != 2 {
		t.Fatalf("deleted twice: %v", s.deleted)
	}
}

func TestOnlyTheAdminWithADraftHasTheirMessageTaken(t *testing.T) {
	r, s := setupE(t)
	ctx := context.Background()
	r.build(t, "abc")
	r.users(821)

	// No draft: an admin typing a code gets the code, nothing is captured.
	r.say(owner, "abc")
	if files := r.tg.files(); len(files) != 1 {
		t.Fatalf("admin redeem: %v", files)
	}
	// A stranger cannot hand a message to the owner's draft.
	r.say(owner, "/bc forward")
	r.say(821, "please forward this")
	if bc := firstBroadcast(t, r); bc.Status != store.BroadcastAwaiting {
		t.Fatalf("a stranger completed the draft: %+v", bc)
	}
	// The owner can; /bc cancel drops a draft.
	r.say(owner, "/bc cancel")
	if bc := firstBroadcast(t, r); bc.Status != store.BroadcastCancelled {
		t.Fatalf("cancel: %+v", bc)
	}
	r.tg.reset()
	r.say(owner, "abc")
	if files := r.tg.files(); len(files) != 1 {
		t.Fatalf("after cancel the next message is an ordinary one: %v", files)
	}
	// Forward kind.
	r.say(owner, "/bc forward")
	r.say(owner, "this one")
	bc := firstBroadcast(t, r)
	r.press(owner, fmt.Sprintf("bc:go:%d", bc.ID))
	r.quiet()
	r.bot.RunOneBroadcast(ctx)
	if len(s.fwds) == 0 || s.fwds[0].msg != 1 || s.fwds[0].from != owner {
		t.Fatalf("forwards: %+v", s.fwds)
	}
}

// ── code ────────────────────────────────────────────────────────────────────

func TestCodeBroadcastDeliversItemsAndRefusesGatedCodes(t *testing.T) {
	r, s := setupE(t)
	ctx := context.Background()
	r.build(t, "abc")
	r.sendDocTo(t, "abc", "SECOND")
	r.users(831, 832)

	r.say(owner, "/bc code abc")
	bc := firstBroadcast(t, r)
	if bc.Kind != store.KindCode || bc.Status != store.BroadcastReady || bc.CodeSlug != "abc" {
		t.Fatalf("draft: %+v", bc)
	}
	r.press(owner, fmt.Sprintf("bc:go:%d", bc.ID))
	r.tg.reset()
	r.quiet()
	r.bot.RunOneBroadcast(ctx)
	files := sentTo(r, func(x sent) bool { return x.file != "" })
	if len(files) != 4 { // two items to two users
		t.Fatalf("delivered %v", r.tg.files())
	}
	got, _ := r.st.Broadcast(ctx, bc.ID)
	if got.Sent != 2 || got.Messages != 4 {
		t.Fatalf("row: %+v", got)
	}
	_ = s

	// A code with a password, a lock or a subscription would leak: refused.
	r.say(owner, "/password abc secret")
	r.say(owner, "/bc code abc")
	if got := r.tg.last().text; !strings.Contains(got, "رمز") {
		t.Fatalf("password code: %q", got)
	}
	r.say(owner, "/bc code nope")
	if got := r.tg.last().text; !strings.Contains(got, "پیدا نشد") {
		t.Fatalf("missing code: %q", got)
	}
}

// sendDocTo adds one more file to a code, as the owner.
func (r *rig) sendDocTo(t *testing.T, slug, fileID string) {
	t.Helper()
	r.say(owner, "/attach "+slug)
	r.sendDoc(owner, fileID)
	r.say(owner, "/done")
	r.tg.reset()
}

func TestCodeDeletedWhileQueuedCancelsTheBroadcast(t *testing.T) {
	r, _ := setupE(t)
	ctx := context.Background()
	r.build(t, "abc")
	r.users(841)
	r.say(owner, "/bc code abc")
	bc := firstBroadcast(t, r)
	r.press(owner, fmt.Sprintf("bc:go:%d", bc.ID))
	r.say(owner, "/delete abc")
	r.press(owner, "dc:y:abc")
	r.tg.reset()
	r.bot.RunOneBroadcast(ctx)
	got, _ := r.st.Broadcast(ctx, bc.ID)
	if got.Status != store.BroadcastCancelled || len(r.tg.files()) != 0 {
		t.Fatalf("after delete: %+v files=%v", got, r.tg.files())
	}
}

// ── resume, 429, source gone, pin ───────────────────────────────────────────

// queue creates a broadcast of the given kind straight in the store.
func queue(t *testing.T, r *rig, kind string) store.Broadcast {
	t.Helper()
	ctx := context.Background()
	b := store.Broadcast{Kind: kind, CreatedBy: owner, Text: "hello all"}
	switch kind {
	case store.KindCopy, store.KindForward:
		b.SrcChatID, b.SrcMessageID = owner, 9
	case store.KindCode:
		c, err := r.st.CodeBySlug(ctx, "abc")
		if err != nil {
			t.Fatal(err)
		}
		b.CodeID = string(c.ID)
	}
	r.quiet()
	bc, err := r.st.CreateBroadcast(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	return bc
}

var allKinds = []string{store.KindText, store.KindCopy, store.KindForward, store.KindCode}

// count is how many users a kind's sends reached, whatever the method.
func reached(r *rig, s *scripted) map[int64]bool {
	out := map[int64]bool{}
	r.tg.mu.Lock()
	for _, o := range r.tg.out {
		if o.chat != owner {
			out[o.chat] = true
		}
	}
	r.tg.mu.Unlock()
	for _, c := range s.copies {
		out[c.to] = true
	}
	for _, c := range s.fwds {
		out[c.to] = true
	}
	return out
}

func TestEveryKindResumesFromTheCursor(t *testing.T) {
	for _, kind := range allKinds {
		t.Run(kind, func(t *testing.T) {
			r, s := setupE(t)
			ctx := context.Background()
			r.build(t, "abc")
			r.users(851, 852, 853)
			bc := queue(t, r, kind)
			// A previous run sent to 851 and 852 and died.
			previousRun(t, r.st, bc.ID, 2)
			r.tg.reset()
			r.bot.RunOneBroadcast(ctx)
			got := reached(r, s)
			if len(got) != 1 || !got[853] {
				t.Fatalf("%s resumed to %v", kind, got)
			}
			row, _ := r.st.Broadcast(ctx, bc.ID)
			if row.Status != store.BroadcastDone || row.Sent != 3 {
				t.Fatalf("%s after resume: %+v", kind, row)
			}
		})
	}
}

func TestCursorMovesAfterEveryUser(t *testing.T) {
	r, s := setupE(t)
	ctx := context.Background()
	r.users(861, 862, 863)
	bc := queue(t, r, store.KindText)
	// The bot is stopped while sending to the third user: the first two are
	// counted and the cursor is at 862, not at 0.
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.calls = map[string]int{}
	s.hook = func(m string, n int) error {
		if m == "text" && n == 3 {
			cancel()
			return context.Canceled
		}
		return nil
	}
	r.bot.RunOneBroadcast(cctx)
	row, _ := r.st.Broadcast(ctx, bc.ID)
	if row.Cursor != 862 || row.Sent != 2 || row.Status != store.BroadcastRunning {
		t.Fatalf("interrupted run: %+v", row)
	}
	// The next run sends only to 863.
	r.tg.reset()
	s.plain = nil
	s.hook = nil
	r.bot.RunOneBroadcast(ctx)
	row, _ = r.st.Broadcast(ctx, bc.ID)
	if len(s.plain) != 1 || row.Sent != 3 || row.Status != store.BroadcastDone {
		t.Fatalf("resumed: plain=%v row=%+v", s.plain, row)
	}
}

func TestEveryKindWaitsOut429AndRetriesTheSameSend(t *testing.T) {
	methodFor := map[string]string{store.KindText: "text", store.KindCopy: "copy", store.KindForward: "forward", store.KindCode: "file"}
	for _, kind := range allKinds {
		t.Run(kind, func(t *testing.T) {
			r, s := setupE(t)
			ctx := context.Background()
			r.build(t, "abc")
			r.users(871, 872)
			bc := queue(t, r, kind)
			// The first request of the run is rate limited, then it works.
			s.errs[methodFor[kind]] = []error{rl429()}
			s.calls = map[string]int{}
			r.bot.RunOneBroadcast(ctx)
			row, _ := r.st.Broadcast(ctx, bc.ID)
			if row.Status != store.BroadcastDone || row.Sent != 2 || row.Failed != 0 {
				t.Fatalf("%s: %+v", kind, row)
			}
			// 2 users + the one retried request.
			if got := s.calls[methodFor[kind]]; got != 3 {
				t.Fatalf("%s: %d requests, want 3 (the 429 is retried, not skipped)", kind, got)
			}
			if got := reached(r, s); !got[871] || !got[872] {
				t.Fatalf("%s reached %v", kind, got)
			}
		})
	}
}

func TestCopyOfADeletedSourceFailsOnceNotOncePerUser(t *testing.T) {
	for _, kind := range []string{store.KindCopy, store.KindForward} {
		t.Run(kind, func(t *testing.T) {
			r, s := setupE(t)
			ctx := context.Background()
			r.users(881, 882, 883)
			bc := queue(t, r, kind)
			m := "copy"
			desc := "Bad Request: message to copy not found"
			if kind == store.KindForward {
				m, desc = "forward", "Bad Request: message to forward not found"
			}
			s.errs[m] = []error{&tg.APIError{Code: 400, Description: desc}}
			r.bot.RunOneBroadcast(ctx)
			row, _ := r.st.Broadcast(ctx, bc.ID)
			if row.Status != store.BroadcastFailed || row.LastError == "" || s.calls[m] != 1 {
				t.Fatalf("%s: row=%+v calls=%d", kind, row, s.calls[m])
			}
			// And it is not picked up again.
			r.bot.RunOneBroadcast(ctx)
			if s.calls[m] != 1 {
				t.Fatal("a failed broadcast was retried")
			}
		})
	}
}

func TestPinFailureIsNotFatal(t *testing.T) {
	r, s := setupE(t)
	ctx := context.Background()
	r.users(891, 892)
	r.quiet()
	bc, err := r.st.CreateBroadcast(ctx, store.Broadcast{Text: "pin me", Pin: true, CreatedBy: owner})
	if err != nil {
		t.Fatal(err)
	}
	s.errs["pin"] = []error{
		&tg.APIError{Code: 400, Description: "Bad Request: not enough rights to pin a message"},
		&tg.APIError{Code: 400, Description: "Bad Request: not enough rights to pin a message"},
	}
	r.bot.RunOneBroadcast(ctx)
	row, _ := r.st.Broadcast(ctx, bc.ID)
	if row.Status != store.BroadcastDone || row.Sent != 2 || row.Failed != 0 {
		t.Fatalf("pin failure counted: %+v", row)
	}
}

func TestDeleteNowStopsARunningBroadcastAndKeepsLateMessages(t *testing.T) {
	r, s := setupE(t)
	ctx := context.Background()
	r.users(901, 902, 903)
	bc := queue(t, r, store.KindText)
	previousRun(t, r.st, bc.ID, 0)
	// One message already out, then the admin presses delete.
	if err := r.st.RecordBroadcastMessage(ctx, bc.ID, 901, 5001, 0); err != nil {
		t.Fatal(err)
	}
	n, err := r.st.RequestBroadcastDelete(ctx, bc.ID)
	if err != nil || n != 1 {
		t.Fatalf("delete request: %d %v", n, err)
	}
	row, _ := r.st.Broadcast(ctx, bc.ID)
	if row.Status != store.BroadcastCancelled {
		t.Fatalf("a deleted broadcast must stop: %+v", row)
	}
	// A message the loop was sending at that moment is recorded as due now.
	if err := r.st.RecordBroadcastMessage(ctx, bc.ID, 902, 5002, 0); err != nil {
		t.Fatal(err)
	}
	r.bot.SweepBroadcastDeletes(ctx)
	if len(s.deleted) != 2 {
		t.Fatalf("deleted %v", s.deleted)
	}
	// 429 on a delete leaves the message unmarked for the next pass.
	if err := r.st.RecordBroadcastMessage(ctx, bc.ID, 903, 5003, 0); err != nil {
		t.Fatal(err)
	}
	s.errs["delete"] = []error{rl429()}
	r.bot.SweepBroadcastDeletes(ctx)
	row, _ = r.st.Broadcast(ctx, bc.ID)
	if row.Deleted != 2 {
		t.Fatalf("a 429 must not mark the message deleted: %+v", row)
	}
	r.bot.SweepBroadcastDeletes(ctx)
	row, _ = r.st.Broadcast(ctx, bc.ID)
	if row.Deleted != 3 {
		t.Fatalf("after the wait: %+v", row)
	}
}

func TestAutoDeleteTimerStillWorksForEveryMessage(t *testing.T) {
	r, s := setupE(t)
	ctx := context.Background()
	r.build(t, "abc")
	s.deleted = nil // the upload screen replaces its own messages; not what this test asks about
	r.users(911)
	r.quiet()
	bc, err := r.st.CreateBroadcast(ctx, store.Broadcast{Kind: store.KindCode, CodeID: func() string {
		c, _ := r.st.CodeBySlug(ctx, "abc")
		return string(c.ID)
	}(), CreatedBy: owner, AutoDeleteAfter: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	r.bot.RunOneBroadcast(ctx)
	r.bot.SweepBroadcastDeletes(ctx)
	if len(s.deleted) != 0 {
		t.Fatalf("deleted before its time: %v", s.deleted)
	}
	row, _ := r.st.Broadcast(ctx, bc.ID)
	if row.Messages != 1 {
		t.Fatalf("recorded: %+v", row)
	}
}

func TestBotCanSetAButtonOnATextBroadcast(t *testing.T) {
	r, _ := setupE(t)
	ctx := context.Background()
	r.users(921)
	r.say(owner, "/bc text btn=Our_site|https://t.me/x hello")
	bc := firstBroadcast(t, r)
	if bc.ButtonTitle != "Our site" || bc.ButtonURL != "https://t.me/x" || bc.Text != "hello" {
		t.Fatalf("button: %+v", bc)
	}
	r.say(owner, "/bc text btn=bad hello")
	if got := r.tg.last().text; !strings.Contains(got, "btn=") {
		t.Fatalf("malformed button: %q", got)
	}
	r.say(owner, "/bc text btn=x|ftp://nope hello")
	if got := r.tg.last().text; !strings.Contains(got, "ثبت نشد") {
		t.Fatalf("a non-https link: %q", got)
	}
	r.say(owner, "/bc forward btn=x|https://t.me/x")
	if got := r.tg.last().text; !strings.Contains(got, "ثبت نشد") {
		t.Fatalf("a forward cannot carry a button: %q", got)
	}
	r.press(owner, fmt.Sprintf("bc:go:%d", bc.ID))
	r.quiet()
	r.tg.reset()
	r.bot.RunOneBroadcast(ctx)
	var kb *tg.InlineKeyboardMarkup
	for _, o := range r.tg.out {
		if o.chat == 921 {
			kb = o.kb
		}
	}
	if kb == nil || kb.InlineKeyboard[0][0].Text != "Our site" {
		t.Fatalf("the button did not go out: %+v", r.tg.out)
	}
}
