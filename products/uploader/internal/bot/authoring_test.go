package bot_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/code"
)

// ── helpers ────────────────────────────────────────────────────────────────

// withState rebuilds the rig's bot with a shared conversation state and a
// username, the way main wires the panel's bridge.
func (r *rig) withState(t *testing.T, username string) bot.State {
	t.Helper()
	state := bot.NewMemoryState(func() time.Time { return *r.nowRef })
	b, err := bot.New(r.tg, r.st, r.sp, r.mem, bot.Config{BotID: botSelf, TokenFingerprint: fp, Reporter: r.reports, Instance: "inst_bot", State: state, BotUsername: username},
		func() time.Time { return *r.nowRef }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	return state
}

func (r *rig) sendAlbumDoc(from int64, fileID, group string) {
	r.bot.Handle(context.Background(), tg.Update{Message: &tg.Message{
		MessageID: 1, From: &tg.User{ID: from}, Chat: tg.Chat{ID: from, Type: "private"},
		Document: &tg.FileRef{FileID: fileID, FileUniqueID: "u-" + fileID}, MediaGroupID: group,
	}})
}

func (r *rig) texts() []string {
	r.tg.mu.Lock()
	defer r.tg.mu.Unlock()
	var out []string
	for _, s := range r.tg.out {
		out = append(out, s.text)
	}
	return out
}

func (r *rig) code(t *testing.T, slug string) code.Code {
	t.Helper()
	c, err := r.st.CodeBySlug(context.Background(), code.Slug(slug))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func fileOrder(c code.Code) string {
	var ids []string
	for _, it := range c.Items {
		ids = append(ids, it.FileID)
	}
	return strings.Join(ids, ",")
}

// three makes a code "abc" with files A, B, C.
func (r *rig) three(t *testing.T) {
	t.Helper()
	r.say(owner, "/newcode abc Three files")
	for _, f := range []string{"A", "B", "C"} {
		r.sendDoc(owner, f)
	}
	r.say(owner, "/done")
	r.tg.reset()
}

// ── /newcode ───────────────────────────────────────────────────────────────

func TestNewCodeWithoutASlugMakesARandomOneAndShowsTheLink(t *testing.T) {
	r := setup(t)
	r.withState(t, "@mybot")
	r.say(owner, "/prefix ux_")
	r.tg.reset()

	r.say(owner, "/newcode - My title")
	reply := r.tg.last().text
	i := strings.Index(reply, "<code>ux_")
	if i < 0 {
		t.Fatalf("no prefixed random code in %q", reply)
	}
	slug := reply[i+len("<code>") : i+len("<code>")+len("ux_")+8]
	c := r.code(t, slug)
	if c.Title != "My title" {
		t.Fatalf("title %q", c.Title)
	}
	// «پایان» shows the deep link with a copy button.
	r.sendDoc(owner, "F0")
	r.say(owner, "/done")
	if res := r.tg.last(); !strings.Contains(res.text, "https://t.me/mybot?start="+slug) || res.kb == nil || res.kb.InlineKeyboard[0][0].CopyText == nil {
		t.Fatalf("no deep link and copy button for %s in %+v", slug, res)
	}

	// Bare /newcode opens the upload screen; the code is made with the first file.
	before, _ := r.st.Codes(context.Background(), 50)
	r.say(owner, "/newcode")
	if !strings.Contains(r.tg.last().text, "آپلود جدید") {
		t.Fatalf("bare /newcode: %q", r.tg.last().text)
	}
	if now, _ := r.st.Codes(context.Background(), 50); len(now) != len(before) {
		t.Fatal("a code was made before the first file")
	}
	r.sendDoc(owner, "F")
	if !strings.Contains(r.tg.last().text, "1 فایل دریافت شد") {
		t.Fatalf("not waiting for files: %q", r.tg.last().text)
	}
	if now, _ := r.st.Codes(context.Background(), 50); len(now) != len(before)+1 {
		t.Fatalf("the first file should make the draft: %d -> %d", len(before), len(now))
	}
}

func TestNewCodeWithASlugStillWorksAndRefusesADuplicate(t *testing.T) {
	r := setup(t)
	r.say(owner, "/newcode mine Hello world")
	if c := r.code(t, "mine"); c.Title != "Hello world" {
		t.Fatalf("title %q", c.Title)
	}
	r.say(owner, "/newcode mine Other")
	if !strings.Contains(r.tg.last().text, "قبلاً") {
		t.Fatalf("duplicate: %q", r.tg.last().text)
	}
	r.say(owner, "/newcode solo")
	if c := r.code(t, "solo"); c.Title != "solo" {
		t.Fatalf("a lone slug titles itself, got %q", c.Title)
	}
	r.say(owner, "/newcode bad!slug title")
	if got := r.tg.last().text; !strings.Contains(got, "کد") || !strings.Contains(got, "حرف") { // the wording is the texts package's (package C)
		t.Fatalf("got %q", r.tg.last().text)
	}
}

// ── editing ────────────────────────────────────────────────────────────────

func TestTitleCaptionRemoveMove(t *testing.T) {
	r := setup(t)
	r.three(t)

	r.say(owner, "/title abc A better   title")
	if c := r.code(t, "abc"); c.Title != "A better   title" {
		t.Fatalf("title %q", c.Title)
	}

	r.say(owner, "/caption abc 2 Hello there\nsecond line")
	c := r.code(t, "abc")
	if c.Items[1].Caption != "Hello there\nsecond line" || c.Items[0].Caption != "" {
		t.Fatalf("captions %q / %q", c.Items[0].Caption, c.Items[1].Caption)
	}
	r.say(owner, "/caption abc 2")
	if c := r.code(t, "abc"); c.Items[1].Caption != "" {
		t.Fatal("caption not cleared")
	}
	r.say(owner, "/caption abc 9 x")
	if !strings.Contains(r.tg.last().text, "نیست") {
		t.Fatalf("missing file: %q", r.tg.last().text)
	}
	r.say(owner, "/caption abc zero x")
	if !strings.HasPrefix(r.tg.last().text, "استفاده") {
		t.Fatalf("bad number: %q", r.tg.last().text)
	}

	r.say(owner, "/rename abc xyz")
	if got := fileOrder(r.code(t, "xyz")); got != "A,B,C" {
		t.Fatalf("after rename: %s", got)
	}
	r.say(owner, "/rename xyz abc")
	r.say(owner, "/rename abc abc")
	if !strings.Contains(r.tg.last().text, "چیزی تغییر نکرد") {
		t.Fatalf("rename onto itself: %q", r.tg.last().text)
	}

	r.say(owner, "/move abc 1 3") // A to the end
	if got := fileOrder(r.code(t, "abc")); got != "B,C,A" {
		t.Fatalf("after move: %s", got)
	}
	r.say(owner, "/rm abc 2") // C
	if got := fileOrder(r.code(t, "abc")); got != "B,A" {
		t.Fatalf("after rm: %s", got)
	}
	r.say(owner, "/move abc 1 5")
	if got := fileOrder(r.code(t, "abc")); got != "B,A" {
		t.Fatalf("a refused move changed the code: %s", got)
	}
	r.say(owner, "/rm abc 5")
	if !strings.Contains(r.tg.last().text, "نیست") {
		t.Fatalf("rm missing: %q", r.tg.last().text)
	}
}

func TestLinkNeedsABotName(t *testing.T) {
	r := setup(t)
	r.three(t)
	r.say(owner, "/link abc")
	if strings.Contains(r.tg.last().text, "https://") {
		t.Fatalf("a link without a username: %q", r.tg.last().text)
	}
	r.withState(t, "mybot")
	r.say(owner, "/link ABC")
	if r.tg.last().text != "https://t.me/mybot?start=abc" {
		t.Fatalf("got %q", r.tg.last().text)
	}
}

func TestCodesListsPagesAndSearches(t *testing.T) {
	r := setup(t)
	for i := 0; i < 12; i++ {
		*r.nowRef = r.now.Add(time.Minute)
		r.say(owner, "/newcode c"+string(rune('a'+i))+" Title <b>"+string(rune('a'+i)))
	}
	r.tg.reset()
	r.say(owner, "/codes")
	p1 := r.tg.last().text
	if strings.Count(p1, "<code>c") != 8 || !strings.Contains(p1, "صفحهٔ 1 از 2") || !strings.Contains(p1, "12 کد") {
		t.Fatalf("page 1: %q", p1)
	}
	if strings.Contains(p1, "Title <b>") {
		t.Fatalf("titles must be escaped: %q", p1)
	}
	if last := r.tg.last(); last.kb == nil || button(last, "c:l:all:1") == "" {
		t.Fatalf("no next button: %+v", last.kb)
	}
	r.say(owner, "/codes 2")
	p2 := r.tg.last().text
	if strings.Count(p2, "<code>c") != 4 || !strings.Contains(p2, "صفحهٔ 2 از 2") {
		t.Fatalf("page 2: %q", p2)
	}
	r.say(owner, "/codes ca")
	if s := r.tg.last().text; strings.Count(s, ". <code>c") != 1 || !strings.Contains(s, ". <code>ca</code>") {
		t.Fatalf("search: %q", s)
	}
	r.say(owner, "/codes nothing-like-this")
	if !strings.Contains(r.tg.last().text, "پیدا نشد") {
		t.Fatalf("empty search: %q", r.tg.last().text)
	}
}

func TestSendMeShowsTheCodeWithoutCountingADelivery(t *testing.T) {
	r := setup(t)
	r.three(t)
	r.say(owner, "/password abc secret")
	r.say(owner, "/limit abc 1")
	r.tg.reset()

	r.say(owner, "/sendme abc") // the gates do not apply to the admin
	if got := r.tg.files(); len(got) != 3 || got[0] != "document:A" {
		t.Fatalf("sent %v", got)
	}
	r.say(owner, "/sendme abc")
	if len(r.tg.files()) != 6 {
		t.Fatal("the cap of 1 must not apply to a preview")
	}
	c := r.code(t, "abc")
	if n, _ := r.st.Deliveries(context.Background(), c.ID, owner); n != 0 {
		t.Fatalf("a preview was counted as %d deliveries", n)
	}

	r.say(owner, "/newcode empty")
	r.say(owner, "/done")
	r.say(owner, "/sendme empty")
	if !strings.Contains(r.tg.last().text, "فایلی ندارد") {
		t.Fatalf("empty: %q", r.tg.last().text)
	}
}

func TestCodeStatsAreRealCounts(t *testing.T) {
	r := setup(t)
	r.three(t)
	r.say(user, "abc")
	r.say(user, "abc")
	r.tg.reset()
	r.say(owner, "/codestats abc")
	out := r.tg.last().text
	if !strings.Contains(out, "کل دریافت‌ها: 2") || !strings.Contains(out, "کاربر یکتا: 1") {
		t.Fatalf("got %q", out)
	}
}

func TestPrefixIsValidated(t *testing.T) {
	r := setup(t)
	r.say(owner, "/prefix")
	if !strings.Contains(r.tg.last().text, "پیشوند کدهای تصادفی: ندارد") {
		t.Fatalf("got %q", r.tg.last().text)
	}
	r.say(owner, "/prefix Bad Prefix")
	r.say(owner, "/prefix ab!")
	if v, _ := r.st.Setting(context.Background(), bot.SettingCodePrefix); v != "" {
		t.Fatalf("a bad prefix was stored: %q", v)
	}
	r.say(owner, "/prefix UX_")
	if v, _ := r.st.Setting(context.Background(), bot.SettingCodePrefix); v != "ux_" {
		t.Fatalf("stored %q", v)
	}
	r.say(owner, "/prefix off")
	if v, _ := r.st.Setting(context.Background(), bot.SettingCodePrefix); v != "" {
		t.Fatalf("not cleared: %q", v)
	}
}

// ── permissions ────────────────────────────────────────────────────────────

func TestAuthoringCommandsLookUnknownToEveryoneWithoutPermission(t *testing.T) {
	r := setup(t)
	r.three(t)
	// An admin who can only view stats, and a stranger.
	r.say(owner, "/admin add 77 stats")
	const unknown = "این دستور را نمی‌شناسم."
	for _, who := range []int64{user, 77} {
		for _, cmd := range []string{"/title abc x", "/rename abc zzz", "/caption abc 1 x", "/rm abc 1", "/move abc 1 2", "/link abc", "/codes", "/sendme abc", "/prefix zz"} {
			r.tg.reset()
			r.say(who, cmd)
			if got := r.tg.last().text; got != unknown {
				t.Fatalf("%d %s: got %q", who, cmd, got)
			}
		}
	}
	if got := fileOrder(r.code(t, "abc")); got != "A,B,C" {
		t.Fatalf("a refused command changed the code: %s", got)
	}
	// view_stats alone may read the numbers; a stranger may not.
	r.tg.reset()
	r.say(user, "/codestats abc")
	if r.tg.last().text != unknown {
		t.Fatalf("stranger: %q", r.tg.last().text)
	}
	r.say(77, "/codestats abc")
	if r.tg.last().text == unknown {
		t.Fatal("view_stats should read /codestats")
	}
}

// ── albums and the panel bridge ────────────────────────────────────────────

func TestAnAlbumGetsOneReplyThatCounts(t *testing.T) {
	r := setup(t)
	r.say(owner, "/newcode alb Album")
	r.tg.reset()

	for _, f := range []string{"P1", "P2", "P3", "P4"} {
		r.sendAlbumDoc(owner, f, "grp-1")
	}
	texts := r.texts()
	if len(texts) != 4 {
		t.Fatalf("expected 1 message + 3 edits, got %q", texts)
	}
	if strings.HasPrefix(texts[0], "[edit]") || !strings.HasPrefix(texts[1], "[edit]") {
		t.Fatalf("shape %q", texts)
	}
	if !strings.Contains(texts[3], "آلبوم، 4 فایل") || !strings.Contains(texts[3], "4 فایل در کد است") {
		t.Fatalf("last edit %q", texts[3])
	}
	if got := fileOrder(r.code(t, "alb")); got != "P1,P2,P3,P4" {
		t.Fatalf("stored %s", got)
	}

	// A second album, and a lone file, each start a fresh message (and the
	// old one is deleted, so the «✅ پایان» button is always the last thing).
	r.tg.reset()
	r.tg.deleted = nil
	r.sendAlbumDoc(owner, "Q1", "grp-2")
	r.sendDoc(owner, "S")
	texts = r.texts()
	if len(texts) != 2 || strings.HasPrefix(texts[0], "[edit]") || strings.HasPrefix(texts[1], "[edit]") {
		t.Fatalf("got %q", texts)
	}
	if len(r.tg.deleted) != 2 {
		t.Fatalf("each fresh message should delete the one before it: %v", r.tg.deleted)
	}
}

func TestAFileSentAfterThePanelAsksIsAttachedToThatCode(t *testing.T) {
	// The pending-state race: the request is written by the web side (the
	// bridge) and the file is handled by the bot, sharing only the state.
	r := setup(t)
	state := r.withState(t, "mybot")
	bridge := bot.NewAttachBridge(state)
	ctx := context.Background()

	r.say(owner, "/newcode panel Made in panel")
	r.say(owner, "/done")
	c := r.code(t, "panel")

	if w, _ := bridge.Waiting(ctx, owner, "panel"); w {
		t.Fatal("waiting before any request")
	}
	if err := bridge.Request(ctx, owner, c.ID, c.Slug); err != nil {
		t.Fatal(err)
	}
	if w, _ := bridge.Waiting(ctx, owner, "panel"); !w {
		t.Fatal("not waiting after the request")
	}
	if w, _ := bridge.Waiting(ctx, owner, "other"); w {
		t.Fatal("waiting for another code")
	}

	r.sendDoc(owner, "FROM-PANEL-1")
	r.sendDoc(owner, "FROM-PANEL-2")
	if got := fileOrder(r.code(t, "panel")); got != "FROM-PANEL-1,FROM-PANEL-2" {
		t.Fatalf("stored %q", got)
	}
	// Still waiting after files (the TTL is refreshed), until /done.
	if w, _ := bridge.Waiting(ctx, owner, "panel"); !w {
		t.Fatal("stopped waiting after a file")
	}
	r.say(owner, "/done")
	if w, _ := bridge.Waiting(ctx, owner, "panel"); w {
		t.Fatal("still waiting after /done")
	}

	// Cancel from the panel stops it, but never discards another conversation.
	_ = bridge.Request(ctx, owner, c.ID, c.Slug)
	if err := bridge.Cancel(ctx, owner); err != nil {
		t.Fatal(err)
	}
	r.sendDoc(owner, "LATE") // now just a message: not attached
	if got := fileOrder(r.code(t, "panel")); got != "FROM-PANEL-1,FROM-PANEL-2" {
		t.Fatalf("a file after cancel was attached: %q", got)
	}
}
