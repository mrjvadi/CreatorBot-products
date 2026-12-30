package code

import (
	"strings"
	"testing"
	"time"
)

var at = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

func item(fp string) Item {
	return Item{Kind: KindDocument, FileID: "BQAC", FileUniqueID: "AgAD", TokenFingerprint: fp}
}

func TestASlugIsWhatAUserCanActuallyType(t *testing.T) {
	for in, want := range map[string]Slug{
		"ABC":       "abc",
		"  abc-1  ": "abc-1",
		"My_File":   "my_file",
	} {
		got, err := ParseSlug(in)
		if err != nil || got != want {
			t.Errorf("ParseSlug(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "a b", "a/b", "a.b", "😀", strings.Repeat("a", 65)} {
		if _, err := ParseSlug(bad); err == nil {
			t.Errorf("ParseSlug(%q) must be refused", bad)
		}
	}
}

func TestTwoSpellingsOfACodeAreOneCode(t *testing.T) {
	a, _ := ParseSlug("SECRET")
	b, _ := ParseSlug("secret")
	if a != b {
		t.Fatal("\"SECRET\" and \"secret\" being different codes is a support ticket waiting to happen")
	}
}

func TestAFingerprintIdentifiesATokenWithoutKeepingIt(t *testing.T) {
	token := "7654321:AAH-super-secret-token"
	fp := Fingerprint(token)
	if len(fp) != 16 {
		t.Fatalf("fingerprint is %d chars", len(fp))
	}
	if strings.Contains(fp, "secret") || strings.Contains(fp, "7654321") {
		t.Fatal("the fingerprint leaks the token")
	}
	if Fingerprint(token) != fp {
		t.Fatal("a fingerprint must be stable")
	}
	if Fingerprint(token+"x") == fp {
		t.Fatal("two tokens must not share a fingerprint")
	}
}

func TestAFileFromAnotherTokenIsRefusedUpFront(t *testing.T) {
	// A renter who changed their bot token has items whose file_ids belong to
	// a token this bot does not hold. Telegram would fail each one with an
	// error the user cannot act on; this refuses once, naming the items.
	c, err := New("c1", "abc", "Alpha", 1001, at)
	if err != nil {
		t.Fatal(err)
	}
	c, _ = c.WithItem(item(Fingerprint("old-token")), at)
	c, _ = c.WithItem(item(Fingerprint("new-token")), at)

	err = c.DeliverableWith(Fingerprint("new-token"))
	if err == nil {
		t.Fatal("an item from another token must be refused")
	}
	if !strings.Contains(err.Error(), "1 of 2") || !strings.Contains(err.Error(), "[0]") {
		t.Errorf("the refusal should name which items: %v", err)
	}
	if err := c.DeliverableWith(Fingerprint("nope")); err == nil {
		t.Fatal("no item matches; must be refused")
	}
}

func TestAnAutoDeletePromiseTheBotCannotKeepIsRefused(t *testing.T) {
	// Telegram lets a bot delete its own messages for 48 hours.
	g := Gates{AutoDeleteAfter: 49 * time.Hour}
	if err := g.Validate(); err == nil {
		t.Fatal("a delay beyond 48h is a promise the bot cannot keep")
	}
	g.AutoDeleteAfter = 48 * time.Hour
	if err := g.Validate(); err != nil {
		t.Fatalf("48h exactly is fine: %v", err)
	}
}

func TestItemsKeepTheirOrder(t *testing.T) {
	c, _ := New("c1", "abc", "Album", 1001, at)
	fp := Fingerprint("t")
	for range 3 {
		c, _ = c.WithItem(item(fp), at)
	}
	for i, it := range c.Items {
		if it.Position != i {
			t.Fatalf("item %d has position %d", i, it.Position)
		}
	}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestAnEmptyCodeIsStorableButNotDeliverable(t *testing.T) {
	c, err := New("c1", "abc", "Building", 1001, at)
	if err != nil {
		t.Fatalf("an admin builds a code one item at a time; empty must be legal to store: %v", err)
	}
	if !c.IsEmpty() {
		t.Fatal("it is empty")
	}
}

func TestExpiryIsInclusive(t *testing.T) {
	c, _ := New("c1", "abc", "x", 1001, at)
	c.Gates.ExpiresAt = at.Add(time.Hour)
	if c.IsExpired(at.Add(time.Hour - time.Second)) {
		t.Error("a second before expiry is not expired")
	}
	if !c.IsExpired(at.Add(time.Hour)) {
		t.Error("at the expiry instant it is expired")
	}
	c.Gates.ExpiresAt = time.Time{}
	if c.IsExpired(at.Add(1000 * time.Hour)) {
		t.Error("no expiry means never")
	}
}

func TestASlugThatWouldParseButIsNotNormalisedIsRefused(t *testing.T) {
	// ParseSlug trims, so " abc " is accepted by it; but a Code carrying
	// " abc " as its slug is not normalised, and the database would refuse
	// it after Validate had said it was fine.
	for _, bad := range []Slug{" abc ", "ABC", "abc "} {
		c := Code{ID: "c1", Slug: bad, Title: "x", CreatedBy: 1, CreatedAt: at}
		if err := c.Validate(); err == nil {
			t.Errorf("slug %q must not validate", bad)
		}
	}
}

func TestItemExtrasAreValidated(t *testing.T) {
	base := Item{Kind: KindVideo, FileID: "f", FileUniqueID: "u", TokenFingerprint: "0123456789abcdef"}
	if err := base.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := map[string]Item{}
	i := base
	i.CaptionEntities = []Entity{{Type: "bold", Offset: 0, Length: 0}}
	bad["zero-length entity"] = i
	i = base
	i.Cover = Cover{FileID: "c"}
	bad["cover without fingerprint"] = i
	i = base
	i.Cover = Cover{FileUniqueID: "u"}
	bad["cover without file id"] = i
	i = base
	i.Storage = StorageRef{ChatID: -1}
	bad["half storage ref"] = i
	for name, it := range bad {
		if it.Validate() == nil {
			t.Errorf("%s must be refused", name)
		}
	}
	g := Gates{MaxTotalDeliveries: -1}
	if g.Validate() == nil {
		t.Error("a negative total cap must be refused")
	}
}
