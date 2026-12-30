package gate

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/argon2"

	"github.com/mrjvadi/products/uploader/internal/code"
)

var now = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

const fp = "0123456789abcdef"

func deliverable(t *testing.T) code.Code {
	t.Helper()
	c, err := code.New("c1", "abc", "Alpha", 1001, now)
	if err != nil {
		t.Fatal(err)
	}
	c, err = c.WithItem(code.Item{
		Kind: code.KindDocument, FileID: "f", FileUniqueID: "u", TokenFingerprint: fp,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func base() Evidence { return Evidence{Now: now, TokenFingerprint: fp, Member: map[int64]bool{}} }

func TestAFreeCodeWithNoGatesIsDelivered(t *testing.T) {
	v := Decide(deliverable(t), base())
	if !v.Allowed || v.Reason != ReasonOK {
		t.Fatalf("got %+v", v)
	}
}

func TestEveryGateRefusesForItsOwnReason(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*code.Code, *Evidence)
		want   Reason
	}{
		{"disabled", func(c *code.Code, _ *Evidence) { c.Enabled = false }, ReasonDisabled},
		{"expired", func(c *code.Code, e *Evidence) { c.Gates.ExpiresAt = now.Add(-time.Second) }, ReasonExpired},
		{"empty", func(c *code.Code, _ *Evidence) { c.Items = nil }, ReasonEmpty},
		{"wrong token", func(_ *code.Code, e *Evidence) { e.TokenFingerprint = "fedcba9876543210" }, ReasonWrongToken},
		{"not a member", func(c *code.Code, _ *Evidence) { c.Gates.RequireMembership = []int64{-100} }, ReasonJoinRequired},
		{"no entitlement", func(c *code.Code, _ *Evidence) { c.Gates.Entitlement = "premium" }, ReasonEntitlementRequired},
		{"password not given", func(c *code.Code, _ *Evidence) { c.Gates.PasswordHash = make([]byte, 64) }, ReasonPasswordRequired},
		{"password locked", func(c *code.Code, e *Evidence) {
			c.Gates.PasswordHash = make([]byte, 64)
			e.PasswordLockedUntil = now.Add(time.Minute)
		}, ReasonPasswordLocked},
		{"limit reached", func(c *code.Code, e *Evidence) {
			c.Gates.MaxDownloadsPerUser = 2
			e.Deliveries = 2
		}, ReasonLimitReached},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, e := deliverable(t), base()
			tc.mutate(&c, &e)
			v := Decide(c, e)
			if v.Allowed {
				t.Fatalf("must be refused")
			}
			if v.Reason != tc.want {
				t.Fatalf("reason = %q, want %q", v.Reason, tc.want)
			}
		})
	}
}

func TestAllMissingChatsAreListedNotJustTheFirst(t *testing.T) {
	// One list, not three rounds of "join this one too".
	c, e := deliverable(t), base()
	c.Gates.RequireMembership = []int64{-1, -2, -3}
	e.Member[-2] = true
	v := Decide(c, e)
	if v.Reason != ReasonJoinRequired {
		t.Fatalf("got %q", v.Reason)
	}
	if len(v.JoinChats) != 2 || v.JoinChats[0] != -1 || v.JoinChats[1] != -3 {
		t.Fatalf("missing chats = %v", v.JoinChats)
	}
}

func TestMembershipIsCheckedBeforeThePassword(t *testing.T) {
	// Someone outside the channel never gets to attempt a password at all.
	// Every gate before the password gate shrinks the set of people who can
	// brute-force it.
	c, e := deliverable(t), base()
	c.Gates.RequireMembership = []int64{-1}
	c.Gates.PasswordHash = make([]byte, 64)
	if v := Decide(c, e); v.Reason != ReasonJoinRequired {
		t.Fatalf("a non-member was asked for a password: %q", v.Reason)
	}
	e.Member[-1] = true
	if v := Decide(c, e); v.Reason != ReasonPasswordRequired {
		t.Fatalf("once a member, the password is asked: %q", v.Reason)
	}
}

func TestAnUncollectedAnswerIsNotAFavourableOne(t *testing.T) {
	// The gate never assumes in the user's favour.
	c := deliverable(t)
	c.Gates.RequireMembership = []int64{-1}
	c.Gates.Entitlement = "premium"
	c.Gates.PasswordHash = make([]byte, 64)
	v := Decide(c, Evidence{Now: now, TokenFingerprint: fp}) // nothing collected
	if v.Allowed {
		t.Fatal("no evidence must mean no delivery")
	}
}

func TestTheLimitCountsPriorDeliveries(t *testing.T) {
	c, e := deliverable(t), base()
	c.Gates.MaxDownloadsPerUser = 3
	e.Deliveries = 2
	if v := Decide(c, e); !v.Allowed {
		t.Fatalf("two of three used; the third is allowed: %q", v.Reason)
	}
	e.Deliveries = 3
	if v := Decide(c, e); v.Reason != ReasonLimitReached {
		t.Fatalf("three of three used: %q", v.Reason)
	}
	c.Gates.MaxDownloadsPerUser = 0
	e.Deliveries = 1000
	if v := Decide(c, e); !v.Allowed {
		t.Fatal("zero means unlimited")
	}
}

func TestTheVerdictCarriesTheAutoDeletePromise(t *testing.T) {
	c, e := deliverable(t), base()
	c.Gates.AutoDeleteAfter = 10 * time.Minute
	if v := Decide(c, e); v.AutoDeleteAfter != 10*time.Minute {
		t.Fatalf("auto-delete = %v", v.AutoDeleteAfter)
	}
}

// ── lockout ────────────────────────────────────────────────────────────────

func TestLockoutDoublesAndCaps(t *testing.T) {
	if Lockout(0) != 0 || Lockout(FreeAttempts) != 0 {
		t.Fatal("the free attempts are free")
	}
	want := time.Minute
	for f := FreeAttempts + 1; f < FreeAttempts+8; f++ {
		if got := Lockout(f); got != want {
			t.Fatalf("Lockout(%d) = %v, want %v", f, got, want)
		}
		want *= 2
	}
	if Lockout(100) != MaxLockout {
		t.Fatalf("Lockout(100) = %v, want the cap", Lockout(100))
	}
}

func TestAPinCannotBeGuessedOnlineInAnAfternoon(t *testing.T) {
	// Ten thousand four-digit PINs. Sum the wait an attacker would face to
	// try them all through the bot, with the lockout growing as it does.
	var total time.Duration
	for f := 1; f <= 10_000; f++ {
		total += Lockout(f)
	}
	if total < 365*24*time.Hour {
		t.Fatalf("all four-digit PINs can be tried in %v; that is not a lockout", total)
	}
}

// ── hashing ────────────────────────────────────────────────────────────────

func TestAPasswordRoundTrips(t *testing.T) {
	h, err := HashPassword("1234")
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPassword(h, "1234") {
		t.Fatal("the right password must verify")
	}
	if CheckPassword(h, "1235") || CheckPassword(h, "") || CheckPassword(h, "1234 ") {
		t.Fatal("a wrong password must not verify")
	}
}

func TestTheHashIsNotThePassword(t *testing.T) {
	h, _ := HashPassword("correct horse")
	if len(h) < 32 {
		t.Fatalf("hash is %d bytes", len(h))
	}
	if string(h) == "correct horse" || contains(string(h), "horse") {
		t.Fatal("the hash contains the password")
	}
	h2, _ := HashPassword("correct horse")
	if string(h) == string(h2) {
		t.Fatal("two hashes of one password must differ (salt)")
	}
}

func TestACorruptHashVerifiesNothingAndSaysNothing(t *testing.T) {
	// At the boundary, "the stored hash is corrupt" and "wrong password" must
	// look the same, or the difference tells a user which codes have real
	// passwords.
	for _, bad := range [][]byte{nil, []byte(""), []byte("$argon2id$garbage"), []byte("$bcrypt$x$y$z$w")} {
		if CheckPassword(bad, "anything") {
			t.Fatalf("hash %q verified", bad)
		}
	}
}

func TestAnEmptyPasswordCannotBeSet(t *testing.T) {
	if _, err := HashPassword("   "); err == nil {
		t.Fatal("an empty password is no gate at all")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestAHashMadeWithOtherParametersStillVerifies(t *testing.T) {
	// The parameters live in the hash, so raising the constants later must not
	// invalidate what is stored. Build a hash by hand with parameters that are
	// not the current ones and check it verifies through the normal path.
	salt := []byte("saltsaltsaltsalt")
	key := argon2.IDKey([]byte("1234"), salt, 1, 8*1024, 1, 32)
	enc := base64.RawStdEncoding
	old := []byte("$argon2id$v=19$m=8192,t=1,p=1$" + enc.EncodeToString(salt) + "$" + enc.EncodeToString(key))

	if !CheckPassword(old, "1234") {
		t.Fatal("a hash made with older parameters must still verify")
	}
	if CheckPassword(old, "1235") {
		t.Fatal("and a wrong password must still not")
	}
	// It is genuinely a different shape from what HashPassword makes today.
	fresh, _ := HashPassword("1234")
	if strings.Contains(string(fresh), "m=8192") {
		t.Fatal("premise wrong: the current parameters are what this test pretends are old")
	}
}

func TestConcurrentHashesAreBoundedNotRefused(t *testing.T) {
	// A burst of guesses beyond the semaphore queues; none fails.
	h, _ := HashPassword("1234")
	done := make(chan bool, 16)
	for range 16 {
		go func() { done <- CheckPassword(h, "1234") }()
	}
	for range 16 {
		if !<-done {
			t.Fatal("a queued verification must still verify")
		}
	}
}

func TestSponsoredChatsAreRequiredLikeTheRentersOwn(t *testing.T) {
	// The platform's chat is one more join, checked the same way. A user who
	// joined the renter's channel but not the sponsor's is still outside.
	c, e := deliverable(t), base()
	c.Gates.RequireMembership = []int64{-1}
	e.Sponsored = []int64{-9}
	e.Member[-1] = true

	v := Decide(c, e)
	if v.Reason != ReasonJoinRequired || len(v.JoinChats) != 1 || v.JoinChats[0] != -9 {
		t.Fatalf("got %+v", v)
	}
	e.Member[-9] = true
	if v := Decide(c, e); !v.Allowed {
		t.Fatalf("both joined: %q", v.Reason)
	}
}

func TestASponsoredChatAppliesEvenToACodeWithNoGates(t *testing.T) {
	// That is the point: the free plan's slot is instance-wide.
	c, e := deliverable(t), base()
	e.Sponsored = []int64{-9}
	if v := Decide(c, e); v.Reason != ReasonJoinRequired {
		t.Fatalf("got %q", v.Reason)
	}
}

func TestTheRentersChatsComeFirstAndNothingIsListedTwice(t *testing.T) {
	c, e := deliverable(t), base()
	c.Gates.RequireMembership = []int64{-1, -2}
	e.Sponsored = []int64{-2, -9} // -2 is both the renter's and sponsored
	v := Decide(c, e)
	want := []int64{-1, -2, -9}
	if len(v.JoinChats) != len(want) {
		t.Fatalf("join chats = %v", v.JoinChats)
	}
	for i := range want {
		if v.JoinChats[i] != want[i] {
			t.Fatalf("join chats = %v, want %v", v.JoinChats, want)
		}
	}
}

func TestAnEpisodeOfAPaidSeriesNeedsTheSeriesOrTheEpisode(t *testing.T) {
	ev := base()
	ev.SeriesLocked = true
	if v := Decide(deliverable(t), ev); v.Allowed || v.Reason != ReasonSeriesRequired {
		t.Fatalf("locked: %+v", v)
	}
	// Membership comes first: the user is asked to join before they are asked to pay.
	c := deliverable(t)
	c.Gates.RequireMembership = []int64{-100}
	if v := Decide(c, ev); v.Reason != ReasonJoinRequired {
		t.Fatalf("join first: %+v", v)
	}
	ev.SeriesLocked = false
	if v := Decide(deliverable(t), ev); !v.Allowed {
		t.Fatalf("held: %+v", v)
	}
}
