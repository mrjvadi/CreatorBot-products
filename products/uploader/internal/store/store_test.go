package store_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/gate"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// These run against a real Postgres, as the APP role, because the thing under
// test is what a non-owner connection can and cannot see. A fake would pass
// every isolation test and prove nothing.
//
// Two variables:
//
//	UPLOADER_TEST_DSN        the app role   — what the bot connects as
//	UPLOADER_TEST_OWNER_DSN  the owner role — only for resetting between tests
//
// The split is the point: the owner can truncate, the app cannot even see rows
// it did not write. If the tests could reset through the app role, the app role
// would have to be able to do things a bot must never be able to do.
func dsns(t *testing.T) (app, owner string) {
	t.Helper()
	app, owner = os.Getenv("UPLOADER_TEST_DSN"), os.Getenv("UPLOADER_TEST_OWNER_DSN")
	if app == "" || owner == "" {
		t.Skip("UPLOADER_TEST_DSN and UPLOADER_TEST_OWNER_DSN are not both set")
	}
	return app, owner
}

func reset(t *testing.T, ownerDSN string) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, ownerDSN)
	if err != nil {
		t.Fatalf("owner connect: %v", err)
	}
	defer conn.Close(ctx)
	// The owner is bound by RLS too (FORCE), so it must identify itself to
	// delete anything. It identifies as each instance the tests use.
	for _, inst := range []string{"inst_A", "inst_B"} {
		if _, err := conn.Exec(ctx, `select set_config('uploader.instance', $1, false)`, inst); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(ctx, `delete from instance_locks; delete from lock_join_requests; delete from discount_uses; delete from discount_selections; delete from discount_codes; delete from code_tries; delete from referral_rewards; delete from series_entitlements; delete from wallet_ledger; delete from wallet_balances; delete from payments where series_id is not null; delete from series; delete from codes; delete from folders; delete from admins; delete from settings; delete from users; delete from broadcasts; delete from memberships; delete from bot_texts; delete from bot_text_history; delete from bot_text_failures; delete from bot_text_state`); err != nil {
			t.Fatalf("reset %s: %v", inst, err)
		}
	}
}

func open(t *testing.T, instance string) *store.Store {
	t.Helper()
	app, owner := dsns(t)
	reset(t, owner)
	s, err := store.Open(context.Background(), app, instance)
	if err != nil {
		t.Fatalf("open %s: %v", instance, err)
	}
	t.Cleanup(s.Close)
	return s
}

// openSecond opens another instance without resetting.
func openSecond(t *testing.T, instance string) *store.Store {
	t.Helper()
	app, _ := dsns(t)
	s, err := store.Open(context.Background(), app, instance)
	if err != nil {
		t.Fatalf("open %s: %v", instance, err)
	}
	t.Cleanup(s.Close)
	return s
}

var at = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

const fp = "0123456789abcdef"

func newCode(t *testing.T, id, slug, title string) code.Code {
	t.Helper()
	c, err := code.New(code.ID(id), code.Slug(slug), title, 1001, at)
	if err != nil {
		t.Fatal(err)
	}
	c, err = c.WithItem(code.Item{
		Kind: code.KindDocument, FileID: "BQAC" + id, FileUniqueID: "AgAD" + id, TokenFingerprint: fp,
	}, at)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// ── isolation ──────────────────────────────────────────────────────────────

func TestOneInstanceCannotSeeAnothersRowsByAnyPath(t *testing.T) {
	// The test the plan called the most important one. Two instances, two
	// sets of data, and every read path this package has.
	a := open(t, "inst_A")
	b := openSecond(t, "inst_B")
	ctx := context.Background()

	if err := a.SaveCode(ctx, newCode(t, "cA", "alpha", "A's file")); err != nil {
		t.Fatal(err)
	}
	if err := a.EnsureOwner(ctx, 1001); err != nil {
		t.Fatal(err)
	}
	if err := a.SetSetting(ctx, "welcome", "hello from A"); err != nil {
		t.Fatal(err)
	}

	// By slug.
	if _, err := b.CodeBySlug(ctx, "alpha"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B found A's code by slug: %v", err)
	}
	// By id.
	if _, err := b.Code(ctx, "cA"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B found A's code by id: %v", err)
	}
	// By search.
	if got, _ := b.Search(ctx, "file", 10); len(got) != 0 {
		t.Fatalf("B's search returned A's code: %+v", got)
	}
	// Admins.
	if _, err := b.Admin(ctx, 1001); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B sees A's owner: %v", err)
	}
	// Settings.
	if v, _ := b.Setting(ctx, "welcome"); v != "" {
		t.Fatalf("B read A's setting: %q", v)
	}
	// Deliveries and lockouts: counted per instance too.
	if n, _ := b.Deliveries(ctx, "cA", 5); n != 0 {
		t.Fatalf("B counted A's deliveries: %d", n)
	}

	// And B cannot delete or alter it.
	if err := b.DeleteCode(ctx, "cA"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B deleted A's code: %v", err)
	}
	if _, err := a.Code(ctx, "cA"); err != nil {
		t.Fatalf("A's code should be untouched: %v", err)
	}

	// B can use the same slug: it is a different instance's namespace.
	if err := b.SaveCode(ctx, newCode(t, "cB", "alpha", "B's file")); err != nil {
		t.Fatalf("the slug is per instance: %v", err)
	}
	got, err := a.CodeBySlug(ctx, "alpha")
	if err != nil || got.Title != "A's file" {
		t.Fatalf("A's alpha changed: %+v %v", got, err)
	}
}

func TestAnUnidentifiedStoreRefusesToStart(t *testing.T) {
	// An unidentified connection would see no rows — the right behaviour for
	// the database and the wrong behaviour for a bot that thinks it is running.
	app, _ := dsns(t)
	if _, err := store.Open(context.Background(), app, ""); err == nil {
		t.Fatal("a store with no instance must not open")
	}
}

func TestTheIdentityIsVerifiedAgainstTheDatabase(t *testing.T) {
	// A misconfigured role or a dropped AfterConnect must fail at startup,
	// loudly, rather than as a bot that silently has no codes.
	s := open(t, "inst_A")
	if err := s.Ping(context.Background()); err != nil {
		t.Fatalf("ping: %v", err)
	}
	if s.Instance() != "inst_A" {
		t.Fatalf("instance = %q", s.Instance())
	}
}

// ── codes ──────────────────────────────────────────────────────────────────

func TestACodeRoundTripsWithItsItemsAndGates(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()

	hash, _ := gate.HashPassword("1234")
	c := newCode(t, "c1", "abc", "Album")
	c, _ = c.WithItem(code.Item{Kind: code.KindPhoto, FileID: "p", FileUniqueID: "pu", TokenFingerprint: fp, Caption: "two"}, at)
	c.Gates = code.Gates{
		RequireMembership:   []int64{-100, -200},
		PasswordHash:        hash,
		MaxDownloadsPerUser: 3,
		ExpiresAt:           at.Add(48 * time.Hour),
		AutoDeleteAfter:     10 * time.Minute,
		Entitlement:         "premium",
	}
	if err := s.SaveCode(ctx, c); err != nil {
		t.Fatal(err)
	}

	got, err := s.CodeBySlug(ctx, "abc")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 2 || got.Items[1].Caption != "two" || got.Items[1].Kind != code.KindPhoto {
		t.Errorf("items came back as %+v", got.Items)
	}
	if len(got.Gates.RequireMembership) != 2 || got.Gates.MaxDownloadsPerUser != 3 ||
		got.Gates.AutoDeleteAfter != 10*time.Minute || got.Gates.Entitlement != "premium" ||
		!got.Gates.ExpiresAt.Equal(at.Add(48*time.Hour)) {
		t.Errorf("gates came back as %+v", got.Gates)
	}
	if !gate.CheckPassword(got.Gates.PasswordHash, "1234") {
		t.Error("the password hash did not survive")
	}
}

func TestReplacingItemsLeavesNoneOfTheOldOnes(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	c := newCode(t, "c1", "abc", "x")
	c, _ = c.WithItem(code.Item{Kind: code.KindPhoto, FileID: "p", FileUniqueID: "pu", TokenFingerprint: fp}, at)
	if err := s.SaveCode(ctx, c); err != nil {
		t.Fatal(err)
	}
	c.Items = c.Items[:1]
	if err := s.SaveCode(ctx, c); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Code(ctx, "c1")
	if len(got.Items) != 1 {
		t.Fatalf("%d items remain", len(got.Items))
	}
}

func TestASlugIsUniqueWithinAnInstance(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	if err := s.SaveCode(ctx, newCode(t, "c1", "abc", "one")); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveCode(ctx, newCode(t, "c2", "abc", "two")); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("a second code with the same slug must conflict: %v", err)
	}
}

// ── search ─────────────────────────────────────────────────────────────────

func TestSearchTreatsInputAsTextNotPattern(t *testing.T) {
	// The previous version built a regex from user input, reachable before
	// any gate. There is no regex here to be hostile with, and LIKE's own
	// metacharacters are escaped.
	s := open(t, "inst_A")
	ctx := context.Background()
	if err := s.SaveCode(ctx, newCode(t, "c1", "report-100", "100% report")); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveCode(ctx, newCode(t, "c2", "other", "something else")); err != nil {
		t.Fatal(err)
	}

	// "%" as text matches the one title containing a percent sign, not all.
	got, err := s.Search(ctx, "100%", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "c1" {
		t.Fatalf("%% was treated as a wildcard: %+v", got)
	}
	// An underscore likewise.
	if got, _ := s.Search(ctx, "_", 10); len(got) != 0 {
		t.Fatalf("_ was treated as a wildcard: %+v", got)
	}
	// A hostile regex is just a string nobody's title contains.
	if got, _ := s.Search(ctx, "(a+)+$", 10); len(got) != 0 {
		t.Fatalf("a pattern matched something: %+v", got)
	}
}

func TestSearchDoesNotRevealGatedContent(t *testing.T) {
	// Search is reachable before any gate has been passed. A result that
	// named gated content would tell a non-member what is behind the lock.
	s := open(t, "inst_A")
	ctx := context.Background()

	open := newCode(t, "c1", "open", "Public thing")
	locked := newCode(t, "c2", "locked", "Members-only thing")
	locked.Gates.RequireMembership = []int64{-100}
	pw := newCode(t, "c3", "pw", "Password thing")
	pw.Gates.PasswordHash, _ = gate.HashPassword("x")
	paid := newCode(t, "c4", "paid", "Premium thing")
	paid.Gates.Entitlement = "premium"
	off := newCode(t, "c5", "off", "Disabled thing")
	off.Enabled = false
	for _, c := range []code.Code{open, locked, pw, paid, off} {
		if err := s.SaveCode(ctx, c); err != nil {
			t.Fatal(err)
		}
	}

	got, err := s.Search(ctx, "thing", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "c1" {
		ids := make([]code.ID, 0, len(got))
		for _, c := range got {
			ids = append(ids, c.ID)
		}
		t.Fatalf("search revealed gated content: %v", ids)
	}
}

// ── passwords ──────────────────────────────────────────────────────────────

func withPassword(t *testing.T, s *store.Store, pw string) code.Code {
	t.Helper()
	c := newCode(t, "c1", "abc", "Locked")
	c.Gates.PasswordHash, _ = gate.HashPassword(pw)
	if err := s.SaveCode(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestTheRightPasswordVerifiesAndResetsTheCount(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	withPassword(t, s, "1234")

	for range 2 {
		if out, _ := s.VerifyPassword(ctx, "c1", 7, "wrong", at); out.Verified {
			t.Fatal("wrong must not verify")
		}
	}
	out, err := s.VerifyPassword(ctx, "c1", 7, "1234", at)
	if err != nil || !out.Verified {
		t.Fatalf("right password: %+v %v", out, err)
	}
	// The failures before it are forgiven.
	out, _ = s.VerifyPassword(ctx, "c1", 7, "wrong", at)
	if out.Failures != 1 {
		t.Fatalf("after a success the count should restart: %d", out.Failures)
	}
}

func TestFailuresLockTheUserOutAndTheLockoutIsHonoured(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	withPassword(t, s, "1234")

	var out store.PasswordOutcome
	for i := 1; i <= gate.FreeAttempts+1; i++ {
		out, _ = s.VerifyPassword(ctx, "c1", 7, "wrong", at)
	}
	if out.LockedUntil.IsZero() {
		t.Fatalf("after %d failures the user must be locked", gate.FreeAttempts+1)
	}
	if !out.LockedUntil.Equal(at.Add(time.Minute)) {
		t.Errorf("first lockout is one minute, got until %v", out.LockedUntil)
	}

	// While locked, even the right password is refused — and not checked.
	out, _ = s.VerifyPassword(ctx, "c1", 7, "1234", at.Add(30*time.Second))
	if out.Verified {
		t.Fatal("a locked-out user must not get in with the right password")
	}
	// The gate's own read agrees.
	until, _ := s.LockedUntil(ctx, "c1", 7)
	if until.IsZero() {
		t.Fatal("LockedUntil must report the lockout")
	}
	// Once it passes, the right password works.
	out, _ = s.VerifyPassword(ctx, "c1", 7, "1234", at.Add(2*time.Minute))
	if !out.Verified {
		t.Fatal("after the lockout the right password must verify")
	}
}

func TestLockoutIsPerUserNotPerCode(t *testing.T) {
	// One attacker locking a code for everyone would be a denial of service
	// on the renter's own customers.
	s := open(t, "inst_A")
	ctx := context.Background()
	withPassword(t, s, "1234")
	for range gate.FreeAttempts + 1 {
		s.VerifyPassword(ctx, "c1", 7, "wrong", at)
	}
	out, _ := s.VerifyPassword(ctx, "c1", 8, "1234", at)
	if !out.Verified {
		t.Fatal("another user is not locked by the first user's failures")
	}
}

func TestConcurrentGuessesEachCountOnce(t *testing.T) {
	// Read-compare-write would let ten simultaneous guesses each see a
	// counter of zero. The row lock serialises them, so the tenth sees nine.
	s := open(t, "inst_A")
	ctx := context.Background()
	withPassword(t, s, "1234")

	// Exactly the free attempts, at once. If they serialise, all of them
	// count and the very next guess locks the user out. If they raced, most
	// would see a count of zero and the user would have free tries left.
	const n = gate.FreeAttempts
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = s.VerifyPassword(ctx, "c1", 7, "wrong", at)
		}()
	}
	wg.Wait()

	out, _ := s.VerifyPassword(ctx, "c1", 7, "wrong", at)
	if out.Failures != n+1 {
		t.Fatalf("%d concurrent guesses were counted as %d", n, out.Failures-1)
	}
	if out.LockedUntil.IsZero() {
		t.Fatal("the guess after the free attempts must lock; the concurrent ones were lost")
	}
}

func TestAMissingCodeLooksLikeAWrongPassword(t *testing.T) {
	// Otherwise the answer tells a caller which codes are real.
	s := open(t, "inst_A")
	ctx := context.Background()
	out, err := s.VerifyPassword(ctx, "does-not-exist", 7, "1234", at)
	if err != nil {
		t.Fatalf("a missing code must not be an error: %v", err)
	}
	if out.Verified {
		t.Fatal("nothing verifies against a code that does not exist")
	}
}

// ── deliveries ─────────────────────────────────────────────────────────────

func TestDeliveriesAreCountedAndPendingDeletesFound(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	c := newCode(t, "c1", "abc", "x")
	c.Gates.AutoDeleteAfter = time.Second
	if err := s.SaveCode(ctx, c); err != nil {
		t.Fatal(err)
	}

	if _, err := s.RecordDelivery(ctx, "c1", 7, []int64{100, 101}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordDelivery(ctx, "c1", 7, []int64{102}); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.Deliveries(ctx, "c1", 7); n != 2 {
		t.Fatalf("counted %d", n)
	}
	if n, _ := s.Deliveries(ctx, "c1", 8); n != 0 {
		t.Fatalf("another user counted %d", n)
	}

	time.Sleep(1100 * time.Millisecond)
	pending, err := s.PendingDelete(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 2 {
		t.Fatalf("%d deliveries pending delete", len(pending))
	}
	if err := s.MarkDeleted(ctx, pending[0].DeliveryID); err != nil {
		t.Fatal(err)
	}
	pending, _ = s.PendingDelete(ctx, 10)
	if len(pending) != 1 {
		t.Fatalf("a deleted delivery came back: %d pending", len(pending))
	}
	// Still counts toward the limit.
	if n, _ := s.Deliveries(ctx, "c1", 7); n != 2 {
		t.Fatalf("deleting the messages must not forget the delivery: %d", n)
	}
}

// ── admins ─────────────────────────────────────────────────────────────────

func TestTheOwnerIsSetOnceAndCannotBeRemoved(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()

	if err := s.EnsureOwner(ctx, 1001); err != nil {
		t.Fatal(err)
	}
	if err := s.EnsureOwner(ctx, 1001); err != nil {
		t.Fatalf("ensuring twice is fine: %v", err)
	}
	// Someone else cannot become owner by asking.
	if err := s.EnsureOwner(ctx, 2002); err != nil {
		t.Fatalf("must not error, must do nothing: %v", err)
	}
	if _, err := s.Admin(ctx, 2002); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("2002 became something")
	}
	owner, err := s.Admin(ctx, 1001)
	if err != nil || !owner.IsOwner || !owner.Can(admin.ManageAdmins) {
		t.Fatalf("owner = %+v %v", owner, err)
	}
	if err := s.RemoveAdmin(ctx, 1001); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("the owner must not be removable")
	}
	if err := s.SaveAdmin(ctx, admin.Admin{TelegramID: 1001, Perms: admin.Perms{}}, 1001); err != nil {
		t.Fatal(err)
	}
	owner, _ = s.Admin(ctx, 1001)
	if !owner.IsOwner {
		t.Fatal("SaveAdmin must not demote the owner")
	}
}

func TestAnAdminHoldsOnlyWhatWasSaved(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	if err := s.EnsureOwner(ctx, 1001); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveAdmin(ctx, admin.Admin{TelegramID: 2002, Perms: admin.Perms{ManageCodes: true}}, 1001); err != nil {
		t.Fatal(err)
	}
	a, err := s.Admin(ctx, 2002)
	if err != nil {
		t.Fatal(err)
	}
	if !a.Can(admin.ManageCodes) || a.Can(admin.Broadcast) || a.IsOwner {
		t.Fatalf("admin = %+v", a)
	}
	all, _ := s.Admins(ctx)
	if len(all) != 2 || !all[0].IsOwner {
		t.Fatalf("admins = %+v", all)
	}
	if err := s.RemoveAdmin(ctx, 2002); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Admin(ctx, 2002); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("still an admin after removal")
	}
}

func TestOldFailuresAreForgiven(t *testing.T) {
	// Someone who forgot a password a month ago and tries once today must not
	// be locked out on that first guess as if it were their fifth.
	s := open(t, "inst_A")
	ctx := context.Background()
	withPassword(t, s, "1234")

	for range gate.FreeAttempts + 2 {
		s.VerifyPassword(ctx, "c1", 7, "wrong", at)
	}
	monthLater := at.Add(30 * 24 * time.Hour)
	out, _ := s.VerifyPassword(ctx, "c1", 7, "wrong", monthLater)
	if out.Failures != 1 {
		t.Fatalf("a month later the count should restart at 1, got %d", out.Failures)
	}
	if !out.LockedUntil.IsZero() {
		t.Fatal("one fresh failure must not lock")
	}
}

func TestADatabaseFailureIsNotReportedAsAWrongPassword(t *testing.T) {
	// Saying "wrong password" through an outage would have a user retyping a
	// correct password and getting locked out for it.
	s := open(t, "inst_A")
	withPassword(t, s, "1234")
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // every query now fails

	_, err := s.VerifyPassword(ctx, "c1", 7, "1234", at)
	if err == nil {
		t.Fatal("a failed database call must be an error, not a verdict")
	}
}

func TestAMissingFolderIsNamedNotMumbled(t *testing.T) {
	s := open(t, "inst_A")
	c := newCode(t, "c1", "abc", "x")
	c.Folder = "no-such-folder"
	err := s.SaveCode(context.Background(), c)
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a reference to a folder that does not exist here should be ErrNotFound: %v", err)
	}
}

func TestADeliveryWithNothingToDeleteStillCounts(t *testing.T) {
	// A code with no auto-delete records nil message ids. That delivery must
	// still count toward the limit; the previous version refused the row.
	s := open(t, "inst_A")
	ctx := context.Background()
	if err := s.SaveCode(ctx, newCode(t, "c1", "abc", "x")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordDelivery(ctx, "c1", 7, nil); err != nil {
		t.Fatalf("a delivery with no messages to delete must be recorded: %v", err)
	}
	if n, _ := s.Deliveries(ctx, "c1", 7); n != 1 {
		t.Fatalf("counted %d", n)
	}
}

func TestASettingKeyMayCarryANegativeChatID(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	if err := s.SetSetting(ctx, "lock.-1001234", "Title\nhttps://t.me/x"); err != nil {
		t.Fatalf("a channel id is negative and must be a legal key: %v", err)
	}
}
