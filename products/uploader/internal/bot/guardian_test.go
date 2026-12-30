package bot_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	guardv1 "github.com/mrjvadi/platform-contracts/guard/v1"
	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/sponsor"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// The guardian bot: tickets in the start payload (guard/v1).

const (
	upName   = "myuploaderbot"
	gdName   = "myguardbot"
	otherUp  = "someotherbot"
	otherUsr = int64(77)
)

var gkey = func() guardv1.Key {
	var k guardv1.Key
	for i := range k {
		k[i] = byte(i + 1)
	}
	return k
}()

// guardRig is the standard rig, with the bot knowing its own @username and
// the guardian connected (both modes and the lock check settable).
func guardRig(t *testing.T) *rig {
	t.Helper()
	r := setup(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("UPLOADER_TEST_OWNER_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `select set_config('uploader.instance', 'inst_bot', false)`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `delete from guardian_links`); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close(ctx)
	b, err := bot.New(r.tg, r.st, r.sp, r.mem, bot.Config{BotID: botSelf, TokenFingerprint: fp, Reporter: r.reports, Instance: "inst_bot", BotUsername: upName},
		func() time.Time { return *r.nowRef }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	return r
}

func (r *rig) connect(t *testing.T, mode string, checkLocks bool) {
	t.Helper()
	if _, err := r.st.PutGuardian(context.Background(), store.GuardianPut{
		Username: gdName, KeyID: 3, Key: gkey[:], Target: upName, Mode: &mode, CheckLocks: &checkLocks}); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) ticket(t *testing.T, user int64, target, slug string, ttl time.Duration) string {
	t.Helper()
	p, err := guardv1.Sign(gkey, guardv1.Claims{KeyID: 3, Expires: r.now.Add(ttl), UserID: user, Target: target, Slug: slug})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (r *rig) start(from int64, payload string) { r.say(from, "/start "+payload) }

func hasGuardianButton(s sent) bool {
	if s.kb == nil {
		return false
	}
	for _, row := range s.kb.InlineKeyboard {
		for _, b := range row {
			if b.URL == "https://t.me/"+gdName {
				return true
			}
		}
	}
	return false
}

func TestAValidTicketDeliversTheCode(t *testing.T) {
	r := guardRig(t)
	r.build(t, "abc")
	r.connect(t, store.GuardianBoth, true)
	r.start(user, r.ticket(t, user, upName, "abc", 10*time.Minute))
	if files := r.tg.files(); len(files) != 1 || files[0] != "document:FILE-abc" {
		t.Fatalf("delivered %v, last %+v", files, r.tg.last())
	}
}

func TestATicketForAnotherUserIsRefused(t *testing.T) {
	r := guardRig(t)
	r.build(t, "abc")
	r.connect(t, store.GuardianBoth, true)
	r.start(user, r.ticket(t, otherUsr, upName, "abc", 10*time.Minute))
	if len(r.tg.files()) != 0 || !hasGuardianButton(r.tg.last()) {
		t.Fatalf("a ticket made for someone else must not deliver: %+v", r.tg.last())
	}
}

func TestATicketForAnotherUploaderIsRefused(t *testing.T) {
	r := guardRig(t)
	r.build(t, "abc")
	// The key is the same, but the connection was made for another bot name.
	if _, err := r.st.PutGuardian(context.Background(), store.GuardianPut{Username: gdName, KeyID: 3, Key: gkey[:], Target: "elsewherebot"}); err != nil {
		t.Fatal(err)
	}
	r.start(user, r.ticket(t, user, otherUp, "abc", 10*time.Minute))
	if len(r.tg.files()) != 0 {
		t.Fatal("a ticket made for another uploader must not deliver")
	}
}

func TestAnExpiredTicketSaysSoWithAButtonToTheGuardian(t *testing.T) {
	r := guardRig(t)
	r.build(t, "abc")
	r.connect(t, store.GuardianBoth, true)
	tk := r.ticket(t, user, upName, "abc", 10*time.Minute)
	r.now = r.now.Add(11 * time.Minute)
	r.start(user, tk)
	last := r.tg.last()
	if len(r.tg.files()) != 0 || !strings.Contains(last.text, "مهلت") || !hasGuardianButton(last) {
		t.Fatalf("expired ticket: %+v", last)
	}
}

func TestATicketWorksOnce(t *testing.T) {
	r := guardRig(t)
	r.build(t, "abc")
	r.connect(t, store.GuardianBoth, true)
	tk := r.ticket(t, user, upName, "abc", 10*time.Minute)
	r.start(user, tk)
	if len(r.tg.files()) != 1 {
		t.Fatal("first use must deliver")
	}
	r.tg.reset()
	r.start(user, tk) // a Telegram retry or a double tap
	last := r.tg.last()
	if len(r.tg.files()) != 0 || !strings.Contains(last.text, "قبلاً استفاده") || !hasGuardianButton(last) {
		t.Fatalf("second use: %+v", last)
	}
}

func TestAForgedOrUnknownTicketIsNeverACode(t *testing.T) {
	r := guardRig(t)
	r.build(t, "abc")
	r.connect(t, store.GuardianBoth, true)
	good := r.ticket(t, user, upName, "abc", 10*time.Minute)
	forged := good[:len(good)-1] + "x" // another slug, same tag
	for name, p := range map[string]string{
		"forged":    forged,
		"garbage":   "GT1abc",
		"truncated": good[:20],
		"typed":     "GT1" + strings.Repeat("A", 40),
	} {
		r.tg.reset()
		r.start(user, p)
		if len(r.tg.files()) != 0 || r.tg.last().text == "" {
			t.Fatalf("%s: %+v", name, r.tg.last())
		}
	}
	// A key id nobody holds.
	p, _ := guardv1.Sign(gkey, guardv1.Claims{KeyID: 9, Expires: r.now.Add(time.Minute), UserID: user, Target: upName, Slug: "abc"})
	r.tg.reset()
	r.start(user, p)
	if len(r.tg.files()) != 0 || !strings.Contains(r.tg.last().text, "معتبر نیست") {
		t.Fatalf("unknown key id: %+v", r.tg.last())
	}
}

func TestATicketWithoutAnyConnectionIsRefused(t *testing.T) {
	r := guardRig(t)
	r.build(t, "abc")
	r.start(user, r.ticket(t, user, upName, "abc", 10*time.Minute))
	if len(r.tg.files()) != 0 || r.tg.last().text == "" {
		t.Fatalf("%+v", r.tg.last())
	}
}

func TestGuardianOnlySendsADirectStartToTheGuardian(t *testing.T) {
	r := guardRig(t)
	r.build(t, "abc")
	r.connect(t, store.GuardianOnly, true)

	for _, how := range []func(){
		func() { r.start(user, "abc") },
		func() { r.say(user, "abc") },
		func() { r.press(user, "dl:abc") },
	} {
		r.tg.reset()
		how()
		if len(r.tg.files()) != 0 || !hasGuardianButton(r.tg.last()) {
			t.Fatalf("a direct start must go to the guardian: %+v", r.tg.last())
		}
	}
	// The owner (an admin of the bot) is exempt.
	r.tg.reset()
	r.start(owner, "abc")
	if len(r.tg.files()) != 1 {
		t.Fatal("an admin must still get the file directly")
	}
	// A ticket works.
	r.tg.reset()
	r.start(user, r.ticket(t, user, upName, "abc", 10*time.Minute))
	if len(r.tg.files()) != 1 {
		t.Fatalf("a ticket must deliver: %+v", r.tg.last())
	}
	// ... and is spent: the next direct start is sent to the guardian again.
	r.tg.reset()
	r.start(user, "abc")
	if len(r.tg.files()) != 0 {
		t.Fatal("the ticket's pass must be spent by the delivery")
	}
}

func TestGuardianOnlyWithNoConnectionLeftIsOff(t *testing.T) {
	r := guardRig(t)
	r.build(t, "abc")
	r.connect(t, store.GuardianOnly, true)
	if err := r.st.DeleteGuardian(context.Background(), gdName); err != nil {
		t.Fatal(err)
	}
	r.start(user, "abc")
	if len(r.tg.files()) != 1 {
		t.Fatalf("with nobody connected the bot must not lock customers out: %+v", r.tg.last())
	}
}

func TestADirectStartAlwaysMeetsTheUploadersOwnLocks(t *testing.T) {
	r := guardRig(t)
	r.build(t, "abc")
	r.say(owner, "/setlock -100 https://t.me/mychannel My Channel")
	r.say(owner, "/lock abc -100")
	r.connect(t, store.GuardianBoth, false) // the guardian checks for its tickets
	r.tg.reset()
	r.start(user, "abc")
	if len(r.tg.files()) != 0 || r.tg.last().kb == nil {
		t.Fatalf("a direct start must show the uploader's lock: %+v", r.tg.last())
	}
}

func TestCheckLocksFalseSkipsTheUploadersOwnLocksForATicket(t *testing.T) {
	r := guardRig(t)
	r.build(t, "abc")
	r.say(owner, "/setlock -100 https://t.me/mychannel My Channel")
	r.say(owner, "/lock abc -100")
	r.connect(t, store.GuardianBoth, false)
	r.tg.reset()
	r.start(user, r.ticket(t, user, upName, "abc", 10*time.Minute))
	if len(r.tg.files()) != 1 {
		t.Fatalf("the guardian checks membership: no wall here: %+v", r.tg.last())
	}
	for _, s := range r.tg.out {
		if s.kb != nil && len(s.kb.InlineKeyboard) > 0 && strings.Contains(s.text, "عضو") {
			t.Fatalf("no wall must be shown: %+v", s)
		}
	}
}

func TestCheckLocksTrueShowsAndChecksTheLocksAndContinuesAfterJoining(t *testing.T) {
	r := guardRig(t)
	r.build(t, "abc")
	r.say(owner, "/setlock -100 https://t.me/mychannel My Channel")
	r.say(owner, "/lock abc -100")
	r.connect(t, store.GuardianOnly, true) // the strictest mode
	r.tg.reset()
	r.start(user, r.ticket(t, user, upName, "abc", 10*time.Minute))
	if len(r.tg.files()) != 0 || r.tg.last().kb == nil || r.tg.last().kb.InlineKeyboard[0][0].URL != "https://t.me/mychannel" {
		t.Fatalf("the wall must be shown: %+v", r.tg.last())
	}
	// The same ticket pressed again while the wall is up simply shows it again.
	r.start(user, r.ticket(t, user, upName, "abc", 10*time.Minute))
	// They join and press «عضو شدم»: no new ticket is needed.
	r.tg.members[-100] = map[int64]string{user: "member"}
	r.tg.reset()
	r.press(user, "check:abc")
	if len(r.tg.files()) != 1 {
		t.Fatalf("after joining the user must continue without a new ticket: %+v", r.tg.last())
	}
}

func TestAPasswordPromptInTheMiddleOfATicketStartContinues(t *testing.T) {
	r := guardRig(t)
	r.build(t, "abc")
	r.say(owner, "/password abc 1234")
	r.connect(t, store.GuardianOnly, false)
	r.tg.reset()
	r.start(user, r.ticket(t, user, upName, "abc", 10*time.Minute))
	if !strings.Contains(r.tg.last().text, "رمز") {
		t.Fatalf("the password still applies: %+v", r.tg.last())
	}
	r.say(user, "1234")
	if len(r.tg.files()) != 1 {
		t.Fatalf("the right password must deliver: %+v", r.tg.last())
	}
}

func TestThePlatformsSponsoredLockIsNeverSkipped(t *testing.T) {
	r := guardRig(t)
	r.build(t, "abc")
	r.sp.slots = []sponsor.Slot{{ChatID: -9, JoinURL: "https://t.me/+inst", Title: "Sponsor"}}
	r.connect(t, store.GuardianBoth, false)
	r.start(user, r.ticket(t, user, upName, "abc", 10*time.Minute))
	if len(r.tg.files()) != 0 || r.tg.last().kb == nil {
		t.Fatalf("the sponsor's seat must still be enforced: %+v", r.tg.last())
	}
	r.mem.in[-9] = map[int64]bool{user: true}
	r.tg.reset()
	r.press(user, "check:abc")
	if len(r.tg.files()) != 1 {
		t.Fatalf("after joining the sponsor: %+v", r.tg.last())
	}
}

func TestAPasswordAndBansStillApplyToATicket(t *testing.T) {
	r := guardRig(t)
	r.build(t, "abc")
	r.connect(t, store.GuardianBoth, false)
	r.say(owner, "/ban "+strconv.FormatInt(user, 10))
	r.tg.reset()
	r.start(user, r.ticket(t, user, upName, "abc", 10*time.Minute))
	if len(r.tg.files()) != 0 {
		t.Fatal("a banned user gets nothing, ticket or not")
	}
}

func TestACodeCannotStartWithGT1ButOldOnesKeepWorking(t *testing.T) {
	r := guardRig(t)
	r.build(t, "abc")
	r.say(owner, "/newcode GT1new A file")
	if c, err := r.st.CodeBySlug(context.Background(), "gt1new"); err == nil {
		t.Fatalf("created %v", c.Slug)
	}
	r.say(owner, "/rename abc gt1abc")
	if _, err := r.st.CodeBySlug(context.Background(), "gt1abc"); err == nil {
		t.Fatal("renamed to a reserved slug")
	}
	// An existing code that already starts with it still works and can be saved.
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("UPLOADER_TEST_OWNER_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = conn.Exec(ctx, `select set_config('uploader.instance', 'inst_bot', false)`)
	if _, err := conn.Exec(ctx, `update codes set slug = 'gt1old'`); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close(ctx)
	c, err := r.st.CodeBySlug(ctx, "gt1old")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.st.SaveCode(ctx, c); err != nil {
		t.Fatalf("an existing gt1 code must stay editable: %v", err)
	}
	r.say(user, "gt1old") // lower case: a code, not a ticket
	if len(r.tg.files()) != 1 {
		t.Fatalf("an existing gt1 code must still be redeemable: %+v", r.tg.last())
	}
}

func TestATicketSignedForTheOldBotNameStillWorksAfterTheBotIsReplaced(t *testing.T) {
	// The connection remembers the @username it was paired with, so tickets
	// the guardian keeps signing for the old name still verify until it is
	// re-paired from its panel with the new one.
	r := guardRig(t)
	r.build(t, "abc")
	if _, err := r.st.PutGuardian(context.Background(), store.GuardianPut{Username: gdName, KeyID: 3, Key: gkey[:], Target: "oldbotname"}); err != nil {
		t.Fatal(err)
	}
	r.start(user, r.ticket(t, user, "oldbotname", "abc", 10*time.Minute))
	if len(r.tg.files()) != 1 {
		t.Fatalf("old name: %+v", r.tg.last())
	}
	r.tg.reset()
	r.start(user, r.ticket(t, user, upName, "abc", 10*time.Minute)) // and the new one
	if len(r.tg.files()) != 1 {
		t.Fatalf("new name: %+v", r.tg.last())
	}
}
