package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

var testSecret = []byte("test-secret-test-secret-test-secret-0123456789")
var testSnapKey = []byte("0123456789abcdef0123456789abcdef")

type fixture struct {
	svc   *Service
	pub   *MockPublisher
	up    *MockUpgrader
	now   time.Time
	token string
}

const (
	instA   = InstanceID("instance-a")
	instB   = InstanceID("instance-b")
	ownerA  = int64(1001)
	ownerB  = int64(1002)
	sender1 = int64(777001)
	sender2 = int64(777002)
)

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{pub: &MockPublisher{}, up: &MockUpgrader{},
		now: time.Date(2026, 12, 30, 12, 34, 0, 0, time.UTC)}
	svc, err := New(Config{
		Store: NewMemoryStore(), Publisher: f.pub, Upgrader: f.up,
		Secret: testSecret, SnapshotKey: testSnapKey,
		Now: func() time.Time { return f.now },
	})
	if err != nil {
		t.Fatal(err)
	}
	f.svc = svc
	if _, err := svc.Configure(instA, ownerA, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Configure(instB, ownerB, nil); err != nil {
		t.Fatal(err)
	}
	tok, _, err := svc.RotateLink(instA, ownerA, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.token = tok
	return f
}

func (f *fixture) tokenB(t *testing.T) string {
	t.Helper()
	tok, _, err := f.svc.RotateLink(instB, ownerB, 0)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestSubmitReplyRoundTrip(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	res, err := f.svc.Submit(ctx, instA, f.token, sender1, "سلام، سؤال دارم", "fa")
	if err != nil {
		t.Fatal(err)
	}
	if res.Delivery.ToChatID != ownerA || res.Code == "" {
		t.Fatalf("bad delivery %+v", res.Delivery)
	}
	if res.AdsLine == "" {
		t.Fatal("free plan must carry ads line on receipt")
	}
	d, err := f.svc.Reply(ctx, instA, ownerA, res.Code, "بفرما، در خدمتم")
	if err != nil {
		t.Fatal(err)
	}
	if d.ToChatID != sender1 {
		t.Fatalf("reply addressed to %d", d.ToChatID)
	}
	// Sender continues the same thread.
	res2, err := f.svc.Continue(ctx, instA, res.Code, sender1, "ممنون، همین بود")
	if err != nil {
		t.Fatal(err)
	}
	if res2.Code != res.Code {
		t.Fatal("continue must stay in thread")
	}
	// Events carry no text and no identity.
	for _, e := range f.pub.Events {
		raw, _ := json.Marshal(e)
		if strings.Contains(string(raw), "777001") || strings.Contains(string(raw), "سؤال") {
			t.Fatalf("event leaks: %s", raw)
		}
	}
}

// Identity must not leak to the owner through any view, listing, stats,
// report or block surface.
func TestNoIdentityLeak(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	res, err := f.svc.Submit(ctx, instA, f.token, sender1, "پیام آزمایشی", "fa")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Report(ctx, instA, RoleOwner, ownerA, res.Code, ReportSpam); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.BlockSender(ctx, instA, ownerA, res.Code, true); err != nil {
		t.Fatal(err)
	}
	views, _, _ := f.svc.ListForOwner(instA, ownerA, 0, 8)
	blocks, _ := f.svc.ListBlocks(instA, ownerA)
	reports, _ := f.svc.ListReports(instA, ownerA)
	stats, _ := f.svc.Stats(instA, ownerA)
	for name, v := range map[string]any{
		"views": views, "blocks": blocks, "reports": reports, "stats": stats,
		"delivery-code": res.Code,
	} {
		raw, _ := json.Marshal(v)
		if strings.Contains(string(raw), fmt.Sprint(sender1)) ||
			strings.Contains(string(raw), f.svc.senderHash(instA, sender1)) {
			t.Fatalf("%s leaks sender identity: %s", name, raw)
		}
	}
	// Hour-rounded times only.
	if views[0].CreatedHour.Minute() != 0 || views[0].LastHour.Minute() != 0 {
		t.Fatalf("times not hour-rounded: %+v", views[0])
	}
	// Snapshot contains roles+texts, never ids.
	snap, err := f.svc.ReportSnapshot(instA, ownerA, reports[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(snap)
	if strings.Contains(string(raw), fmt.Sprint(sender1)) {
		t.Fatalf("snapshot leaks identity: %s", raw)
	}
}

// Two instances are fully isolated: codes, links, blocks, quotas, callbacks.
func TestInstanceIsolation(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	tokB := f.tokenB(t)

	resA, err := f.svc.Submit(ctx, instA, f.token, sender1, "پیام برای الف", "fa")
	if err != nil {
		t.Fatal(err)
	}
	// A's link token does not open B, and vice versa.
	if _, err := f.svc.Submit(ctx, instB, f.token, sender1, "x", "fa"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("cross-instance token accepted: %v", err)
	}
	// B's owner cannot reply to, list, block or report A's thread.
	if _, err := f.svc.Reply(ctx, instB, ownerB, resA.Code, "جواب"); err == nil {
		t.Fatal("cross-instance reply allowed")
	}
	if _, err := f.svc.Reply(ctx, instA, ownerB, resA.Code, "جواب"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("wrong owner reply: %v", err)
	}
	viewsB, totalB, _ := f.svc.ListForOwner(instB, ownerB, 0, 8)
	if totalB != 0 || len(viewsB) != 0 {
		t.Fatal("B sees A's threads")
	}
	if err := f.svc.BlockSender(ctx, instB, ownerB, resA.Code, true); err == nil {
		t.Fatal("cross-instance block allowed")
	}
	// Blocking the sender in A does not block them in B.
	if err := f.svc.BlockSender(ctx, instA, ownerA, resA.Code, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Submit(ctx, instB, tokB, sender1, "پیام برای ب", "fa"); err != nil {
		t.Fatalf("block leaked across instances: %v", err)
	}
	// Same person, unrelated hashes per instance.
	if f.svc.senderHash(instA, sender1) == f.svc.senderHash(instB, sender1) {
		t.Fatal("sender hash joinable across instances")
	}
	// Callback minted for A is invalid in B.
	data := f.svc.SignCallback(instA, ActionReply, resA.Code)
	if _, _, err := f.svc.VerifyCallback(instB, data); !errors.Is(err, ErrBadCallback) {
		t.Fatalf("cross-instance callback accepted: %v", err)
	}
}

func TestForgedCallbackRejected(t *testing.T) {
	f := newFixture(t)
	good := f.svc.SignCallback(instA, ActionBlockConfirm, "ABC123")
	if _, _, err := f.svc.VerifyCallback(instA, good); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		"ai1.blockc.ABC123.forgedsig",
		"ai1.blockc.ABC124." + strings.Split(good, ".")[3], // code swapped
		"ai1.reply.ABC123." + strings.Split(good, ".")[3],  // action swapped
		"", "garbage", "ai1.blockc", good + "x",
	} {
		if _, _, err := f.svc.VerifyCallback(instA, bad); !errors.Is(err, ErrBadCallback) {
			t.Fatalf("forged callback %q accepted", bad)
		}
	}
	// Callback data carries no identity.
	if strings.Contains(good, fmt.Sprint(sender1)) {
		t.Fatal("callback leaks identity")
	}
}

func TestBlockIsSilentAndConfirmRequired(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	res, _ := f.svc.Submit(ctx, instA, f.token, sender1, "پیام اول", "fa")
	if err := f.svc.BlockSender(ctx, instA, ownerA, res.Code, false); !errors.Is(err, ErrConfirmRequired) {
		t.Fatalf("block without confirm: %v", err)
	}
	if err := f.svc.BlockSender(ctx, instA, ownerA, res.Code, true); err != nil {
		t.Fatal(err)
	}
	// Blocked sender sees exactly the neutral error, same as a bad link.
	_, errBlocked := f.svc.Submit(ctx, instA, f.token, sender1, "پیام دوم", "fa")
	_, errBadLink := f.svc.Submit(ctx, instA, "no-such-token", sender2, "پیام", "fa")
	if !errors.Is(errBlocked, ErrUnavailable) || errBlocked.Error() != errBadLink.Error() {
		t.Fatalf("block not silent: %v vs %v", errBlocked, errBadLink)
	}
	// Another sender is unaffected.
	if _, err := f.svc.Submit(ctx, instA, f.token, sender2, "پیام سالم", "fa"); err != nil {
		t.Fatal(err)
	}
	// Unblock restores access.
	if err := f.svc.Unblock(instA, ownerA, res.Code); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Submit(ctx, instA, f.token, sender1, "دوباره سلام", "fa"); err != nil {
		t.Fatal(err)
	}
}

func TestSenderBlocksOwner(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	res, _ := f.svc.Submit(ctx, instA, f.token, sender1, "پیام", "fa")
	if err := f.svc.BlockOwner(ctx, instA, sender1, res.Code, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Reply(ctx, instA, ownerA, res.Code, "جواب"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("reply after sender block: %v", err)
	}
}

func TestFilterRejectsIdentityLeaks(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	cases := map[string]string{
		"link":     "بیا اینجا https://example.com/x",
		"tme":      "کانالم t.me/mychannel",
		"username": "آیدیم @some_user_name است",
		"phone":    "زنگ بزن 09123456789",
		"email":    "ایمیلم a.b@example.com",
	}
	for name, text := range cases {
		if _, err := f.svc.Submit(ctx, instA, f.token, sender1, text, "fa"); !errors.Is(err, ErrFiltered) {
			t.Fatalf("%s not filtered: %v", name, err)
		}
	}
	// Owner's own blocked word.
	if _, err := f.svc.Configure(instA, ownerA, func(s *Settings) {
		s.BlockedWords = []string{"تبلیغات"}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Submit(ctx, instA, f.token, sender1, "این تبلیغات است", "fa"); !errors.Is(err, ErrFiltered) {
		t.Fatalf("owner word not filtered: %v", err)
	}
	if _, err := f.svc.Submit(ctx, instA, f.token, sender1, strings.Repeat("ا", MaxMessageRunes+1), "fa"); !errors.Is(err, ErrTooLong) {
		t.Fatalf("too long accepted: %v", err)
	}
}

func TestRateLimitAndDuplicate(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.svc.Submit(ctx, instA, f.token, sender1, "پیام تکراری", "fa"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Submit(ctx, instA, f.token, sender1, "پیام تکراری", "fa"); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate accepted: %v", err)
	}
	// Burst is 5; the 6th distinct message inside the window is limited.
	var lastErr error
	for i := 0; i < 6; i++ {
		_, lastErr = f.svc.Submit(ctx, instA, f.token, sender2, fmt.Sprintf("پیام شماره %d", i), "fa")
	}
	if !errors.Is(lastErr, ErrRateLimited) {
		t.Fatalf("rate limit not hit: %v", lastErr)
	}
	// After time passes, sending works again.
	f.now = f.now.Add(2 * time.Minute)
	if _, err := f.svc.Submit(ctx, instA, f.token, sender2, "پیام بعد از مکث", "fa"); err != nil {
		t.Fatal(err)
	}
}

func TestQuotaFailClosedAndUpgradeDelegates(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.svc.Configure(instA, ownerA, func(s *Settings) { s.MonthlyQuota = 2 }); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		f.now = f.now.Add(time.Minute)
		if _, err := f.svc.Submit(ctx, instA, f.token, sender1, fmt.Sprintf("پیام %d", i), "fa"); err != nil {
			t.Fatal(err)
		}
	}
	f.now = f.now.Add(time.Minute)
	if _, err := f.svc.Submit(ctx, instA, f.token, sender1, "پیام سوم", "fa"); !errors.Is(err, ErrQuota) {
		t.Fatalf("quota not enforced: %v", err)
	}
	// Upgrade goes through the host interface only, with idempotency key.
	ref, err := f.svc.RequestUpgrade(ctx, instA, ownerA, 3)
	if err != nil || ref == "" || len(f.up.Requests) != 1 || f.up.Requests[0].IdempotencyKey == "" {
		t.Fatalf("upgrade delegation broken: %q %v %+v", ref, err, f.up.Requests)
	}
	// Paid plan: no ads, unlimited when quota=0.
	if _, err := f.svc.Configure(instA, ownerA, func(s *Settings) {
		s.Plan = PlanPaid
		s.MonthlyQuota = 0
	}); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(time.Minute)
	res, err := f.svc.Submit(ctx, instA, f.token, sender1, "پیام پولی", "fa")
	if err != nil {
		t.Fatal(err)
	}
	if res.AdsLine != "" {
		t.Fatal("paid plan must not show ads")
	}
}

func TestLinkExpiryAndRotation(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	short, _, err := f.svc.RotateLink(instA, ownerA, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	// Old token is dead after rotation.
	if _, err := f.svc.OpenInbox(instA, f.token, sender1, "fa"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("old token still works: %v", err)
	}
	f.now = f.now.Add(2 * time.Hour)
	if _, err := f.svc.Submit(ctx, instA, short, sender1, "دیر شد", "fa"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expired token accepted: %v", err)
	}
}

func TestReportSnapshotExpiryAndPurge(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	res, _ := f.svc.Submit(ctx, instA, f.token, sender1, "متن گزارش‌شونده", "fa")
	rep, err := f.svc.Report(ctx, instA, RoleOwner, ownerA, res.Code, ReportAbuse)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Severe {
		t.Fatal("abuse must be severe")
	}
	// Severe report escalates immediately.
	found := false
	for _, s := range f.pub.Subjects() {
		if s == SubjectAbuseThreshold {
			found = true
		}
	}
	if !found {
		t.Fatal("severe report did not escalate")
	}
	// Stored snapshot is encrypted, not plaintext.
	stored, _ := f.svc.store.GetReport(instA, rep.ID)
	if strings.Contains(string(stored.snapshotEnc), "گزارش‌شونده") {
		t.Fatal("snapshot stored in plaintext")
	}
	// After TTL + purge, snapshot is gone.
	f.now = f.now.Add(31 * 24 * time.Hour)
	if err := f.svc.PurgeExpired(instA); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ReportSnapshot(instA, ownerA, rep.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("snapshot survived purge: %v", err)
	}
}

func TestDecideReportBanBlocks(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	res, _ := f.svc.Submit(ctx, instA, f.token, sender1, "اسپم اسپم", "fa")
	rep, _ := f.svc.Report(ctx, instA, RoleOwner, ownerA, res.Code, ReportSpam)
	if err := f.svc.DecideReport(ctx, instA, ownerA, rep.ID, "ban"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Submit(ctx, instA, f.token, sender1, "باز هم", "fa"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("banned sender can still send: %v", err)
	}
}

func TestFailClosedConfig(t *testing.T) {
	if _, err := New(Config{Store: NewMemoryStore(), Secret: []byte("short")}); err == nil {
		t.Fatal("short secret accepted")
	}
	if _, err := New(Config{Secret: testSecret}); err == nil {
		t.Fatal("missing store accepted")
	}
}

func TestCatalogueCompleteFaEn(t *testing.T) {
	fa, en := CatalogueKeys("fa"), CatalogueKeys("en")
	if len(fa) != len(en) {
		t.Fatalf("catalogue size mismatch fa=%d en=%d", len(fa), len(en))
	}
	for _, k := range fa {
		if T("en", k) == k || T("fa", k) == k {
			t.Fatalf("missing translation for %s", k)
		}
	}
}

func TestDisabledInboxUnavailable(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.Configure(instA, ownerA, func(s *Settings) { s.Enabled = false }); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.OpenInbox(instA, f.token, sender1, "en"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("disabled inbox open: %v", err)
	}
}

func TestWrongSenderCannotContinueOrReport(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	res, _ := f.svc.Submit(ctx, instA, f.token, sender1, "پیام من", "fa")
	// Knowing the code is not enough.
	if _, err := f.svc.Continue(ctx, instA, res.Code, sender2, "من او نیستم"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("impostor continue: %v", err)
	}
	if _, err := f.svc.Report(ctx, instA, RoleSender, sender2, res.Code, ReportOther); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("impostor report: %v", err)
	}
}
