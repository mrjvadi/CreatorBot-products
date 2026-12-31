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

	sponsorv1 "github.com/mrjvadi/platform-contracts/sponsor/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/uploader/internal/bot"

	"github.com/mrjvadi/products/uploader/internal/sponsor"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// The bot is driven through its Handle method with a fake Telegram, a fake
// member-bot and a fake sponsor client, against the REAL store on Postgres —
// because the flows under test (password lockout, download limits, isolation)
// are the store's guarantees, and a fake store would have to reimplement them
// to make the tests pass.

// ── fakes ──────────────────────────────────────────────────────────────────

type sent struct {
	chat int64
	text string
	kb   *tg.InlineKeyboardMarkup
	file string // kind:file_id, for SendFile
	// media is kind:file_id of a payment notice sent as a photo/document with a
	// caption (text holds the caption). Kept apart from file so tests that count
	// delivered files do not count an admin's notice.
	media string
	id    int64 // the message id the fake handed out
}

// edited is one edit of an earlier message made through the payment Messenger.
type edited struct {
	chat, msg int64
	text      string
	caption   bool // editMessageCaption (a media message)
	kb        *tg.InlineKeyboardMarkup
}

type fakeTG struct {
	mu          sync.Mutex
	out         []sent
	members     map[int64]map[int64]string // chat -> user -> status
	blind       map[int64]bool             // chats getChatMember fails on
	demoted     map[int64]bool             // chats where the bot itself is no administrator
	nextID      int64
	deleted     []int64
	deleteErr   map[int64]error // message id -> what DeleteMessage returns for it
	deleteTries []int64
	blocked     map[int64]bool
	answers     []answered // AnswerCallbackQuery calls, for the kit tests
	edits       []edited
	fileErr     error // what SendFile returns
	editErr     error // what the payment Messenger's edits return, to test a message too old to edit
}

func newTG() *fakeTG {
	return &fakeTG{members: map[int64]map[int64]string{}, blind: map[int64]bool{}, demoted: map[int64]bool{}, blocked: map[int64]bool{}}
}

func (f *fakeTG) GetUpdates(context.Context, int64, time.Duration) ([]tg.Update, error) {
	return nil, nil
}

func (f *fakeTG) SendMessage(_ context.Context, chat int64, text string, kb *tg.InlineKeyboardMarkup) (tg.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.blocked[chat] {
		return tg.Message{}, &tg.APIError{Code: 403, Description: "Forbidden: bot was blocked by the user"}
	}
	f.nextID++
	f.out = append(f.out, sent{chat: chat, text: text, kb: kb, id: f.nextID})
	return tg.Message{MessageID: f.nextID, Chat: tg.Chat{ID: chat}}, nil
}

func (f *fakeTG) EditMessageText(_ context.Context, chat, _ int64, text string, kb *tg.InlineKeyboardMarkup) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.out = append(f.out, sent{chat: chat, text: "[edit] " + text, kb: kb})
	return nil
}

func (f *fakeTG) DeleteMessage(_ context.Context, _, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleteTries = append(f.deleteTries, id)
	if err := f.deleteErr[id]; err != nil {
		return err
	}
	f.deleted = append(f.deleted, id)
	return nil
}

func (f *fakeTG) SendFile(_ context.Context, chat int64, kind, fileID, _ string) (tg.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fileErr != nil {
		return tg.Message{}, f.fileErr
	}
	f.nextID++
	f.out = append(f.out, sent{chat: chat, file: kind + ":" + fileID})
	return tg.Message{MessageID: f.nextID}, nil
}

// botSelf is the fake bot's own Telegram id: an administrator of every chat
// that is not blind, so locks can be saved on any chat a test names.
const botSelf = int64(777)

func (f *fakeTG) GetChatMember(_ context.Context, chat, user int64) (tg.ChatMember, error) {
	if f.blind[chat] {
		return tg.ChatMember{}, &tg.APIError{Code: 400, Description: "Bad Request: chat not found"}
	}
	if user == botSelf {
		if f.demoted[chat] {
			return tg.ChatMember{Status: "member"}, nil
		}
		return tg.ChatMember{Status: "administrator"}, nil
	}
	st := f.members[chat][user]
	if st == "" {
		st = "left"
	}
	return tg.ChatMember{Status: st}, nil
}

type answered struct {
	text  string
	alert bool
}

func (f *fakeTG) AnswerCallbackQuery(_ context.Context, _ string, text string, alert bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers = append(f.answers, answered{text, alert})
	return nil
}
func (f *fakeTG) AnswerInlineQuery(context.Context, string, []tg.InlineResult) error {
	return nil
}

func (f *fakeTG) last() sent {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.out) == 0 {
		return sent{}
	}
	return f.out[len(f.out)-1]
}

func (f *fakeTG) files() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, s := range f.out {
		if s.file != "" {
			out = append(out, s.file)
		}
	}
	return out
}

func (f *fakeTG) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.out = nil
}

type fakeSponsor struct {
	slots   []sponsor.Slot
	offered int
}

func (s *fakeSponsor) ChatIDs() []int64 {
	var out []int64
	for _, sl := range s.slots {
		out = append(out, sl.ChatID)
	}
	return out
}
func (s *fakeSponsor) Lookup(id int64) (sponsor.Slot, bool) {
	for _, sl := range s.slots {
		if sl.ChatID == id {
			return sl, true
		}
	}
	return sponsor.Slot{}, false
}
func (s *fakeSponsor) Sold() []sponsor.Slot { return nil }
func (s *fakeSponsor) Offered() int         { return s.offered }
func (s *fakeSponsor) SetOffered(n int) error {
	s.offered = n
	return nil
}

type fakeMember struct {
	in  map[int64]map[int64]bool
	err error
}

func (m *fakeMember) IsMember(_ context.Context, chat, user int64) (bool, error) {
	if m.err != nil {
		return false, m.err
	}
	return m.in[chat][user], nil
}

// ── rig ────────────────────────────────────────────────────────────────────

const (
	owner = int64(1001)
	user  = int64(42)
	fp    = "0123456789abcdef"
)

type rig struct {
	bot     *bot.Bot
	tg      *fakeTG
	sp      *fakeSponsor
	mem     *fakeMember
	st      *store.Store
	now     time.Time
	nowRef  *time.Time
	reports *fakeReporter
}

func setup(t *testing.T) *rig {
	t.Helper()
	app, ownerDSN := os.Getenv("UPLOADER_TEST_DSN"), os.Getenv("UPLOADER_TEST_OWNER_DSN")
	if app == "" || ownerDSN == "" {
		t.Skip("UPLOADER_TEST_DSN and UPLOADER_TEST_OWNER_DSN are not both set")
	}
	ctx := context.Background()

	// Reset as the owner, identified as this instance.
	conn, err := pgx.Connect(ctx, ownerDSN)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `select set_config('uploader.instance', 'inst_bot', false)`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `delete from pay_deposits; delete from pay_events; delete from pay_details; delete from pay_access; delete from pay_cards; delete from pay_methods; delete from series_entitlements; delete from wallet_ledger; delete from wallet_balances; delete from payments where series_id is not null; delete from series; delete from codes; delete from folders; delete from admins; delete from settings; delete from users; delete from broadcasts; delete from bot_texts; delete from bot_text_history; delete from bot_text_failures; delete from bot_text_state`); err != nil {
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

	r := &rig{tg: newTG(), sp: &fakeSponsor{}, mem: &fakeMember{in: map[int64]map[int64]bool{}}, st: st,
		now: time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC), reports: &fakeReporter{}}
	r.nowRef = &r.now
	b, err := bot.New(r.tg, st, r.sp, r.mem, bot.Config{BotID: botSelf, TokenFingerprint: fp, Reporter: r.reports, Instance: "inst_bot"},
		func() time.Time { return *r.nowRef }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	return r
}

// fakeReporter records what the bot tells the platform.
type fakeReporter struct {
	mu      sync.Mutex
	events  []sponsorv1.MembershipEvent
	intents []sponsorv1.JoinIntent
}

func (f *fakeReporter) Publish(_ context.Context, subject string, payload any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if e, ok := payload.(sponsorv1.MembershipEvent); ok && subject == sponsorv1.SubjMembership {
		f.events = append(f.events, e)
	}
	if e, ok := payload.(sponsorv1.JoinIntent); ok && subject == sponsorv1.SubjJoinIntent {
		f.intents = append(f.intents, e)
	}
	return nil
}

func (r *rig) say(from int64, text string) {
	r.bot.Handle(context.Background(), tg.Update{Message: &tg.Message{
		MessageID: 1, From: &tg.User{ID: from}, Chat: tg.Chat{ID: from, Type: "private"}, Text: text,
	}})
}

// sendPhoto sends a photo message: two sizes, the larger one last, as Telegram does.
func (r *rig) sendPhoto(from int64, fileID, unique string) {
	r.bot.Handle(context.Background(), tg.Update{Message: &tg.Message{
		MessageID: 1, From: &tg.User{ID: from}, Chat: tg.Chat{ID: from, Type: "private"},
		Photo: []tg.FileRef{{FileID: fileID + "-s", FileUniqueID: unique + "-s", FileSize: 10}, {FileID: fileID, FileUniqueID: unique, FileSize: 100}},
	}})
}

func (r *rig) sendDoc(from int64, fileID string) {
	r.bot.Handle(context.Background(), tg.Update{Message: &tg.Message{
		MessageID: 1, From: &tg.User{ID: from}, Chat: tg.Chat{ID: from, Type: "private"},
		Document: &tg.FileRef{FileID: fileID, FileUniqueID: "u-" + fileID},
	}})
}

func (r *rig) press(from int64, data string) { r.pressOn(from, 7, data) }

// pressOn presses a button of the message with the given id.
func (r *rig) pressOn(from, msg int64, data string) {
	r.bot.Handle(context.Background(), tg.Update{CallbackQuery: &tg.CallbackQuery{
		ID: "cb", From: tg.User{ID: from}, Data: data,
		Message: &tg.Message{MessageID: msg, Chat: tg.Chat{ID: from, Type: "private"}},
	}})
}

// build makes a code with one file, as the owner would.
func (r *rig) build(t *testing.T, slug string) {
	t.Helper()
	r.say(owner, "/newcode "+slug+" A file")
	r.sendDoc(owner, "FILE-"+slug)
	r.say(owner, "/done")
	r.tg.reset()
	r.tg.mu.Lock()
	r.tg.deleted = nil // the upload screen replaces its own messages; that is not what the tests ask about
	r.tg.mu.Unlock()
}

// ── flows ──────────────────────────────────────────────────────────────────

func TestAFreeCodeIsDeliveredOnRequest(t *testing.T) {
	r := setup(t)
	r.build(t, "abc")

	r.say(user, "ABC") // case does not matter
	if files := r.tg.files(); len(files) != 1 || files[0] != "document:FILE-abc" {
		t.Fatalf("delivered %v", files)
	}
}

func TestAnUnknownCodeIsRefusedPlainly(t *testing.T) {
	r := setup(t)
	r.say(user, "nothing-here")
	if r.tg.last().text == "" || len(r.tg.files()) != 0 {
		t.Fatalf("got %+v", r.tg.last())
	}
}

func TestARentersLockShowsAJoinButtonWithTheirLink(t *testing.T) {
	r := setup(t)
	r.build(t, "abc")
	r.say(owner, "/setlock -100 https://t.me/mychannel My Channel")
	r.say(owner, "/lock abc -100")
	r.tg.reset()

	r.say(user, "abc")
	last := r.tg.last()
	if last.kb == nil || len(last.kb.InlineKeyboard) != 2 {
		t.Fatalf("expected a join button and a check button, got %+v", last)
	}
	if btn := last.kb.InlineKeyboard[0][0]; btn.URL != "https://t.me/mychannel" || btn.Text != "My Channel" {
		t.Fatalf("join button = %+v", btn)
	}
	if len(r.tg.files()) != 0 {
		t.Fatal("nothing delivered before joining")
	}

	// They join and press the button.
	r.tg.members[-100] = map[int64]string{user: "member"}
	r.tg.reset()
	r.press(user, "check:abc")
	if files := r.tg.files(); len(files) != 1 {
		t.Fatalf("after joining, delivered %v", files)
	}
}

func TestASponsoredChatIsRequiredAndCheckedThroughTheMemberBot(t *testing.T) {
	// The platform's chat: the bot's own token cannot see into it, so the
	// member-bot is asked. The button carries the per-instance link exactly
	// as given.
	r := setup(t)
	r.build(t, "abc")
	r.sp.slots = []sponsor.Slot{{ChatID: -9, JoinURL: "https://t.me/+inst-specific", Title: "Sponsor"}}

	r.say(user, "abc")
	last := r.tg.last()
	if last.kb == nil || last.kb.InlineKeyboard[0][0].URL != "https://t.me/+inst-specific" {
		t.Fatalf("the sponsored button must carry the given link: %+v", last.kb)
	}
	if len(r.tg.files()) != 0 {
		t.Fatal("nothing delivered before joining the sponsor")
	}

	r.mem.in[-9] = map[int64]bool{user: true}
	r.tg.reset()
	r.say(user, "abc")
	if len(r.tg.files()) != 1 {
		t.Fatal("once the member-bot says joined, deliver")
	}
	// Both checks were reported to the platform, named after this bot:
	// first "not in", then "in". That is what the renter is paid on.
	ev := r.reports.events
	if len(ev) != 2 || ev[0].Instance != "inst_bot" || ev[0].ChatID != -9 || ev[0].UserID != user || ev[0].Member || !ev[1].Member {
		t.Fatalf("reported events: %+v", ev)
	}
}

func TestAChatThatCannotBeCheckedSaysSoInsteadOfDemandingAJoin(t *testing.T) {
	// Telling the user to join a chat they may already be in is wrong;
	// telling them to try again is honest.
	r := setup(t)
	r.build(t, "abc")
	r.say(owner, "/lock abc -100")
	r.tg.blind[-100] = true
	r.tg.reset()

	r.say(user, "abc")
	last := r.tg.last()
	if last.kb != nil || !strings.Contains(last.text, "دوباره") {
		t.Fatalf("expected a try-again message, got %+v", last)
	}
}

func flaggedSlot() sponsor.Slot {
	return sponsor.Slot{ChatID: -9, JoinURL: "https://t.me/+inst-specific", Title: "Sponsor", PassIfUnverifiable: true}
}

func TestAPassIfUnverifiableSponsorLetsTheUserThroughAndPaysNothing(t *testing.T) {
	r := setup(t)
	r.build(t, "abc")
	r.sp.slots = []sponsor.Slot{flaggedSlot()}
	r.mem.err = fmt.Errorf("member service down")

	r.say(user, "abc")
	if len(r.tg.files()) != 1 {
		t.Fatal("an unverifiable platform lock must not stall the bot")
	}
	if len(r.reports.events) != 0 {
		t.Fatalf("nothing may be reported as a join for a guess: %+v", r.reports.events)
	}
}

func TestAPassIfUnverifiableSponsorStillWorksNormallyForAMember(t *testing.T) {
	r := setup(t)
	r.build(t, "abc")
	r.sp.slots = []sponsor.Slot{flaggedSlot()}
	r.mem.in[-9] = map[int64]bool{user: true}

	r.say(user, "abc")
	if len(r.tg.files()) != 1 {
		t.Fatal("a member is delivered to")
	}
	ev := r.reports.events
	if len(ev) != 1 || !ev[0].Member || ev[0].ChatID != -9 {
		t.Fatalf("a verified join is reported as before: %+v", ev)
	}
}

func TestAPassIfUnverifiableSponsorStillRequiresAJoinWhenTheAnswerIsNo(t *testing.T) {
	r := setup(t)
	r.build(t, "abc")
	r.sp.slots = []sponsor.Slot{flaggedSlot()}

	r.say(user, "abc")
	if len(r.tg.files()) != 0 {
		t.Fatal("a definite \"not joined\" still blocks")
	}
	if last := r.tg.last(); last.kb == nil || last.kb.InlineKeyboard[0][0].URL != "https://t.me/+inst-specific" {
		t.Fatalf("the join button must be shown: %+v", last.kb)
	}
}

func TestAnUnflaggedSponsorThatCannotBeCheckedStillSaysTryLater(t *testing.T) {
	r := setup(t)
	r.build(t, "abc")
	r.sp.slots = []sponsor.Slot{{ChatID: -9, JoinURL: "https://t.me/+x", Title: "Sponsor"}}
	r.mem.err = fmt.Errorf("member service down")

	r.say(user, "abc")
	last := r.tg.last()
	if len(r.tg.files()) != 0 || last.kb != nil || !strings.Contains(last.text, "دوباره") {
		t.Fatalf("an unflagged lock stays fail-closed: %+v", last)
	}
}

func TestTheRentersOwnLockStaysClosedEvenBesideAFlaggedSponsor(t *testing.T) {
	r := setup(t)
	r.build(t, "abc")
	r.say(owner, "/lock abc -100")
	r.tg.blind[-100] = true
	r.sp.slots = []sponsor.Slot{flaggedSlot()}
	r.mem.err = fmt.Errorf("member service down")
	r.tg.reset()

	r.say(user, "abc")
	last := r.tg.last()
	if len(r.tg.files()) != 0 || last.kb != nil || !strings.Contains(last.text, "دوباره") {
		t.Fatalf("the renter's own lock must not be waved through: %+v", last)
	}
}

func TestThePasswordFlowLocksOutAGuesser(t *testing.T) {
	r := setup(t)
	r.build(t, "abc")
	r.say(owner, "/password abc 1234")
	r.tg.reset()

	r.say(user, "abc")
	if !strings.Contains(r.tg.last().text, "رمز") {
		t.Fatalf("expected a password prompt, got %q", r.tg.last().text)
	}
	for i := 0; i < 4; i++ {
		r.say(user, "0000")
	}
	if !strings.Contains(r.tg.last().text, "تلاش") {
		t.Fatalf("after four wrong guesses the user must be told they are locked, got %q", r.tg.last().text)
	}
	// Right password while locked: still refused, nothing delivered.
	r.say(user, "abc")
	r.say(user, "1234")
	if len(r.tg.files()) != 0 {
		t.Fatal("a locked user must not get the file with the right password")
	}
	// After the lockout, the right password delivers.
	r.now = r.now.Add(2 * time.Minute)
	r.say(user, "abc")
	r.say(user, "1234")
	if len(r.tg.files()) != 1 {
		t.Fatal("after the lockout the right password must deliver")
	}
}

func TestTheDownloadLimitCountsRealDeliveries(t *testing.T) {
	r := setup(t)
	r.build(t, "abc")
	r.say(owner, "/limit abc 2")
	r.tg.reset()

	r.say(user, "abc")
	r.say(user, "abc")
	r.say(user, "abc")
	if n := len(r.tg.files()); n != 2 {
		t.Fatalf("delivered %d times, limit was 2", n)
	}
	if !strings.Contains(r.tg.last().text, "اندازهٔ مجاز") {
		t.Fatalf("the third try should say the limit is reached: %q", r.tg.last().text)
	}
}

func TestAutoDeleteIsPromisedAndKept(t *testing.T) {
	r := setup(t)
	r.build(t, "abc")
	r.say(owner, "/autodel abc 30")
	r.tg.reset()

	r.say(user, "abc")
	if !strings.Contains(r.tg.last().text, "30 ثانیه") {
		t.Fatalf("the user must be warned the file will be deleted: %q", r.tg.last().text)
	}
	// Nothing to delete yet.
	r.bot.RunAutoDelete(timeoutCtx(50*time.Millisecond), 10*time.Millisecond)
	if len(r.tg.deleted) != 0 {
		t.Fatal("deleted too early")
	}
	// Age the delivery in the database (the deadline is on the DB clock).
	if _, err := r.st.PendingDelete(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	backdate(t, "update deliveries set delivered_at = now() - interval '31 seconds'")
	r.bot.RunAutoDelete(timeoutCtx(50*time.Millisecond), 10*time.Millisecond)
	if len(r.tg.deleted) != 2 { // the file and the warning
		t.Fatalf("deleted %v", r.tg.deleted)
	}
}

func TestANonAdminCannotUseAdminCommands(t *testing.T) {
	// And is told nothing that distinguishes "no such command" from "not
	// allowed": a stranger must not learn which commands exist.
	r := setup(t)
	r.say(user, "/newcode abc Mine")
	notAdmin := r.tg.last().text
	r.say(user, "/frobnicate")
	unknown := r.tg.last().text
	if notAdmin != unknown {
		t.Fatalf("a forbidden command (%q) must look like an unknown one (%q)", notAdmin, unknown)
	}
	if _, err := r.st.CodeBySlug(context.Background(), "abc"); err == nil {
		t.Fatal("the code must not have been created")
	}
}

func TestALimitedAdminCannotGrantMoreThanTheyHold(t *testing.T) {
	r := setup(t)
	r.say(owner, "/admin add 2002 codes admins")
	r.tg.reset()
	r.say(2002, "/admin add 3003 broadcast")
	if !strings.Contains(r.tg.last().text, "نمی‌توانید") {
		t.Fatalf("got %q", r.tg.last().text)
	}
	if _, err := r.st.Admin(context.Background(), 3003); err == nil {
		t.Fatal("3003 must not have been added")
	}
}

func TestOfferIsStoredAndPassedToTheSponsorClient(t *testing.T) {
	r := setup(t)
	r.say(owner, "/offer 3")
	if r.sp.offered != 3 {
		t.Fatalf("sponsor client got %d", r.sp.offered)
	}
	if v, _ := r.st.Setting(context.Background(), "ads.offered_slots"); v != "3" {
		t.Fatalf("setting = %q", v)
	}
}

func TestAFileFromAnotherTokenIsNotSentAndIsLogged(t *testing.T) {
	// The item was uploaded under a different token; the gate refuses before
	// the user is asked to do anything.
	r := setup(t)
	r.build(t, "abc")
	backdate(t, "update code_items set token_fingerprint = 'fedcba9876543210'")
	r.say(user, "abc")
	if len(r.tg.files()) != 0 {
		t.Fatal("a stale file_id must not be sent")
	}
	if !strings.Contains(r.tg.last().text, "دسترس") {
		t.Fatalf("got %q", r.tg.last().text)
	}
	// And the admin is told why in /info.
	r.say(owner, "/info abc")
	if !strings.Contains(r.tg.last().text, "توکن") {
		t.Fatalf("/info should warn about the token: %q", r.tg.last().text)
	}
}

func TestABlockedUserDoesNotProduceRetries(t *testing.T) {
	r := setup(t)
	r.build(t, "abc")
	r.tg.blocked[user] = true
	r.say(user, "nothing") // would reply; user is blocked
	// No panic, no error surfaced, nothing sent.
	if len(r.tg.out) != 0 {
		t.Fatalf("sent to a blocked user: %+v", r.tg.out)
	}
}

// ── helpers ────────────────────────────────────────────────────────────────

func timeoutCtx(d time.Duration) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	go func() { <-ctx.Done(); cancel() }()
	return ctx
}

func backdate(t *testing.T, sql string) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("UPLOADER_TEST_OWNER_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `select set_config('uploader.instance', 'inst_bot', false)`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, sql); err != nil {
		t.Fatal(fmt.Errorf("%s: %w", sql, err))
	}
}
