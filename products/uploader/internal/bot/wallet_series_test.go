package bot_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
)

func (r *rig) fund(t *testing.T, who, n int64) {
	t.Helper()
	if _, _, err := r.st.AdjustWallet(context.Background(), who, pay.IRT, n, owner, "test"); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) balance(t *testing.T, who int64) int64 {
	t.Helper()
	n, err := r.st.WalletBalance(context.Background(), who, pay.IRT)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// aShow makes «Show / Season 1» with episodes ep1, ep2 (codes built by the owner)
// and sells it: 200000 for the whole, 50000 per episode.
func aShow(t *testing.T, r *rig) store.Series {
	t.Helper()
	ctx := context.Background()
	r.build(t, "ep1")
	r.build(t, "ep2")
	show, err := r.st.CreateFolder(ctx, "Show", "")
	if err != nil {
		t.Fatal(err)
	}
	season, err := r.st.CreateFolder(ctx, "Season 1", show.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"ep1", "ep2"} {
		c, err := r.st.CodeBySlug(ctx, code.Slug(slug))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.st.MoveCodes(ctx, []code.ID{c.ID}, season.ID); err != nil {
			t.Fatal(err)
		}
	}
	v, err := r.st.CreateSeries(ctx, store.Series{FolderID: show.ID, Title: "Show", Currency: pay.IRT, PriceSeries: 200000, PriceEpisode: 50000, Visible: true})
	if err != nil {
		t.Fatal(err)
	}
	r.tg.reset()
	return v
}

func TestATopupByCardIsEditedLikeAnyOtherPayment(t *testing.T) {
	r := paidRig(t, true)
	r.build(t, "x")
	r.sellMonthly(t)
	r.tg.reset()

	r.say(user, "/wallet")
	if !strings.Contains(r.tg.last().text, "حساب من") || button(r.tg.last(), "wl:t") == "" {
		t.Fatalf("the account screen offers no top-up: %+v", r.tg.last())
	}
	r.press(user, "wl:t")
	amount := button(r.tg.last(), "by:t:IRT:100000")
	if amount == "" {
		t.Fatalf("no 100000 preset: %q / %q", r.tg.last().text, kbText(r.tg.last()))
	}
	r.press(user, amount)
	r.press(user, button(r.tg.last(), "by:t:IRT:100000|m:card"))
	if !strings.Contains(r.tg.last().text, "عکس رسید") {
		t.Fatalf("the instructions must ask for the receipt photo: %q", r.tg.last().text)
	}
	r.sendPhoto(user, "RCPT-T", "uniq-T")
	n := r.adminNotice(t)
	if !strings.Contains(n.text, "شارژ حساب") {
		t.Fatalf("the admin must see what it is for: %q", n.text)
	}
	r.tg.mu.Lock()
	r.tg.edits = nil
	r.tg.mu.Unlock()
	r.pressOn(owner, n.id, button(n, "pa:c:"))

	if got := r.balance(t, user); got != 100000 {
		t.Fatalf("balance = %d, want 100000", got)
	}
	var userEdit, adminEdit *edited
	r.tg.mu.Lock()
	for i := range r.tg.edits {
		switch r.tg.edits[i].chat {
		case user:
			userEdit = &r.tg.edits[i]
		case owner:
			adminEdit = &r.tg.edits[i]
		}
	}
	r.tg.mu.Unlock()
	if userEdit == nil || adminEdit == nil {
		t.Fatalf("both messages of a top-up must be edited: %+v", r.tg.edits)
	}
	if !strings.Contains(userEdit.text, "تأیید شد") || !strings.Contains(userEdit.text, "به حساب شما اضافه شد") {
		t.Fatalf("the payer's message: %q", userEdit.text)
	}
	if !adminEdit.caption || !strings.Contains(adminEdit.text, "توسط") {
		t.Fatalf("the admin notice: %+v", adminEdit)
	}
	// And the account now shows the money and the row.
	r.tg.reset()
	r.say(user, "/wallet")
	if got := r.tg.last().text; !strings.Contains(got, "100,000 تومان") || !strings.Contains(got, "شارژ") {
		t.Fatalf("account: %q", got)
	}
}

func TestAPlanCanBePaidFromTheBalanceAndAShortOneSaysHowMuch(t *testing.T) {
	r := paidRig(t, true)
	r.build(t, "vip")
	r.sellMonthly(t)
	r.say(owner, "/paywall vip any")
	r.fund(t, user, 20000)
	r.tg.reset()

	r.say(user, "vip")
	r.press(user, button(r.tg.last(), "pay:p:"))
	if button(r.tg.last(), "by:p:") != "" {
		t.Fatalf("a balance that does not cover the plan must not offer the wallet button: %q", kbText(r.tg.last()))
	}
	// Pressing it anyway (a stale button) is refused with the missing amount.
	plans, _ := r.st.Plans(context.Background(), true)
	pid := itoa(plans[0].ID)
	r.press(user, "by:p:"+pid+"|w")
	if got := r.tg.last().text; !strings.Contains(got, "30,000 تومان کم دارید") {
		t.Fatalf("the shortfall: %q", got)
	}
	if button(r.tg.last(), "by:p:"+pid+"|m:card") == "" {
		t.Fatal("the other methods must be offered for the full price")
	}
	if got := r.balance(t, user); got != 20000 {
		t.Fatalf("a refused purchase moved the balance to %d", got)
	}

	r.fund(t, user, 30000)
	r.tg.reset()
	r.say(user, "vip")
	r.press(user, button(r.tg.last(), "pay:p:"))
	wallet := button(r.tg.last(), "by:p:")
	if wallet == "" || !strings.HasSuffix(wallet, "|w") {
		t.Fatalf("no wallet button: %q", kbText(r.tg.last()))
	}
	r.press(user, wallet)
	if !strings.Contains(r.tg.last().text, "خرید انجام شد") || r.balance(t, user) != 0 {
		t.Fatalf("%q balance %d", r.tg.last().text, r.balance(t, user))
	}
	if button(r.tg.last(), "pay:g:vip") == "" {
		t.Fatalf("the file button is missing: %q", kbText(r.tg.last()))
	}
	r.tg.reset()
	r.say(user, "vip")
	if len(r.tg.files()) != 1 {
		t.Fatalf("a plan paid from the balance did not open the code: %q", r.tg.last().text)
	}
}

func TestAnEpisodeOfAPaidSeriesIsOfferedAndBoughtFromTheBalance(t *testing.T) {
	r := paidRig(t, true)
	r.sellMonthly(t)
	v := aShow(t, r)
	r.fund(t, user, 250000)

	r.say(user, "ep1")
	if len(r.tg.files()) != 0 {
		t.Fatal("a paid episode was delivered")
	}
	offer := r.tg.last()
	ep, whole := token(button(offer, "by:e:")), token(button(offer, "by:s:"))
	if ep == "" || whole == "" {
		t.Fatalf("the offer must have both prices: %q", kbText(offer))
	}
	r.press(user, ep+"|w")
	if got := r.balance(t, user); got != 200000 {
		t.Fatalf("one episode costs 50000, balance = %d", got)
	}
	r.tg.reset()
	r.say(user, "ep1")
	if len(r.tg.files()) != 1 {
		t.Fatalf("the episode was bought and not delivered: %q", r.tg.last().text)
	}
	r.tg.reset()
	r.say(user, "ep2")
	if len(r.tg.files()) != 0 {
		t.Fatal("buying one episode opened the other")
	}
	// The whole series, then every episode opens and a later one too.
	r.press(user, "by:s:"+itoa(v.ID)+"|w")
	if got := r.balance(t, user); got != 0 {
		t.Fatalf("balance = %d", got)
	}
	r.tg.reset()
	r.say(user, "ep2")
	if len(r.tg.files()) != 1 {
		t.Fatalf("the whole series did not open ep2: %q", r.tg.last().text)
	}
}

func TestTheSeriesPageSplitsWhatIsOwnedFromWhatIsNew(t *testing.T) {
	r := paidRig(t, true)
	r.sellMonthly(t)
	v := aShow(t, r)
	r.fund(t, user, 50000)
	r.press(user, "by:e:"+itoa(v.ID)+":"+codeIDOf(t, r, "ep1")+"|w")
	r.tg.reset()

	r.say(user, "/series")
	r.press(user, button(r.tg.last(), "sr:o:"))
	page := r.tg.last()
	if !strings.Contains(page.text, "Show") || button(page, "sr:s:"+itoa(v.ID)+":n:") == "" || button(page, "sr:s:"+itoa(v.ID)+":o:") == "" {
		t.Fatalf("a series page with an owned and a new section: %q / %q", page.text, kbText(page))
	}
	if !strings.Contains(kbText(page), "جدید (1)") || !strings.Contains(kbText(page), "خریداری‌شده (1)") {
		t.Fatalf("counts: %q", kbText(page))
	}
	r.press(user, button(page, "sr:s:"+itoa(v.ID)+":n:"))
	if !strings.Contains(kbText(r.tg.last()), "🔒") || strings.Contains(kbText(r.tg.last()), "▶️") {
		t.Fatalf("the new section lists the episode that is not owned: %q", kbText(r.tg.last()))
	}
	// Tapping the locked episode offers it for sale; tapping the owned one delivers it.
	r.press(user, button(r.tg.last(), "sr:e:"))
	if button(r.tg.last(), "by:e:") == "" {
		t.Fatalf("the locked episode must offer a purchase: %q", kbText(r.tg.last()))
	}
	r.tg.reset()
	r.press(user, "sr:e:"+itoa(v.ID)+":"+codeIDOf(t, r, "ep1"))
	if len(r.tg.files()) != 1 {
		t.Fatalf("the owned episode was not delivered: %q", r.tg.last().text)
	}
}

func TestWholeSeriesBuyersAreToldOnceAboutANewEpisode(t *testing.T) {
	r := paidRig(t, true)
	r.sellMonthly(t)
	v := aShow(t, r)
	ctx := context.Background()
	r.fund(t, user, 200000)
	r.fund(t, user+1, 50000)
	r.press(user, "by:s:"+itoa(v.ID)+"|w")
	r.press(user+1, "by:e:"+itoa(v.ID)+":"+codeIDOf(t, r, "ep1")+"|w")
	r.tg.reset()

	r.bot.RunOneSeriesSweep(ctx)
	if n := noticesTo(r, user); n != 0 {
		t.Fatalf("nothing is new yet, got %d notices", n)
	}
	// The owner adds a third episode to the season.
	r.build(t, "ep3")
	c, _ := r.st.CodeBySlug(ctx, "ep3")
	season, _ := r.st.Folders(ctx)
	for _, f := range season {
		if f.Title == "Season 1" {
			_, _ = r.st.MoveCodes(ctx, []code.ID{c.ID}, f.ID)
		}
	}
	r.tg.reset()
	for i := 0; i < 3; i++ {
		r.bot.RunOneSeriesSweep(ctx)
	}
	if n := noticesTo(r, user); n != 1 {
		t.Fatalf("the whole-series buyer must be told exactly once, got %d", n)
	}
	if n := noticesTo(r, user+1); n != 0 {
		t.Fatalf("an episode buyer is not told, got %d", n)
	}
	note := lastTo(r, user)
	if !strings.Contains(note.text, "قسمت تازه") || button(note, "sr:e:") == "" {
		t.Fatalf("the notice has no episode button: %+v", note)
	}
	// Pressing it delivers the episode: the series covers it.
	r.tg.reset()
	r.press(user, button(note, "sr:e:"))
	if len(r.tg.files()) != 1 {
		t.Fatalf("the new episode was not delivered to the whole-series buyer: %q", r.tg.last().text)
	}
}

func TestABuyerWhoBlockedTheBotIsSkippedNotRetried(t *testing.T) {
	r := paidRig(t, true)
	r.sellMonthly(t)
	v := aShow(t, r)
	ctx := context.Background()
	r.fund(t, user, 200000)
	r.press(user, "by:s:"+itoa(v.ID)+"|w")
	r.build(t, "ep3")
	c, _ := r.st.CodeBySlug(ctx, "ep3")
	fs, _ := r.st.Folders(ctx)
	for _, f := range fs {
		if f.Title == "Season 1" {
			_, _ = r.st.MoveCodes(ctx, []code.ID{c.ID}, f.ID)
		}
	}
	r.tg.mu.Lock()
	r.tg.blocked[user] = true
	r.tg.mu.Unlock()
	r.bot.RunOneSeriesSweep(ctx)
	r.tg.mu.Lock()
	r.tg.blocked[user] = false
	r.tg.mu.Unlock()
	r.tg.reset()
	r.bot.RunOneSeriesSweep(ctx)
	if n := noticesTo(r, user); n != 0 {
		t.Fatalf("a skipped notice must not be retried, got %d", n)
	}
}

func TestALinkItemIsDeliveredWithItsButton(t *testing.T) {
	r := setup(t)
	r.say(owner, "/newcode vid Course")
	r.say(owner, "https://youtu.be/abc123")
	if !strings.Contains(r.tg.last().text, "لینک") {
		t.Fatalf("the link was not taken as an item: %q", r.tg.last().text)
	}
	r.say(owner, "http://insecure.example/x")
	if !strings.Contains(r.tg.last().text, "https") && !strings.Contains(r.tg.last().text, "معتبر") {
		t.Fatalf("an http link must be refused: %q", r.tg.last().text)
	}
	r.say(owner, "/done")
	r.tg.reset()
	r.say(user, "vid")
	found := false
	r.tg.mu.Lock()
	for _, m := range r.tg.out {
		if m.chat == user && m.kb != nil && len(m.kb.InlineKeyboard) > 0 && m.kb.InlineKeyboard[0][0].URL == "https://youtu.be/abc123" {
			found = m.kb.InlineKeyboard[0][0].Text == code.LinkTextYouTube
		}
	}
	r.tg.mu.Unlock()
	if !found {
		t.Fatalf("the user got no message with the YouTube button: %+v", r.tg.out)
	}
	// The link message is auto-deleted like a file (the instance default is 30 s).
	var linkMsg int64
	r.tg.mu.Lock()
	for _, m := range r.tg.out {
		if m.chat == user && m.kb != nil && len(m.kb.InlineKeyboard) > 0 && m.kb.InlineKeyboard[0][0].URL != "" {
			linkMsg = m.id
		}
	}
	r.tg.mu.Unlock()
	backdate(t, "update deliveries set delivered_at = now() - interval '31 seconds'")
	r.bot.RunOneAutoDelete(context.Background())
	r.tg.mu.Lock()
	gone := slices.Contains(r.tg.deleted, linkMsg)
	r.tg.mu.Unlock()
	if linkMsg == 0 || !gone {
		t.Fatalf("the link message %d was not auto-deleted (deleted %v)", linkMsg, r.tg.deleted)
	}
}

// token is a buy callback without its action: «by:e:1:c0|m:card» -> «by:e:1:c0».
func token(data string) string { return strings.SplitN(data, "|", 2)[0] }

func noticesTo(r *rig, who int64) (n int) {
	r.tg.mu.Lock()
	defer r.tg.mu.Unlock()
	for _, o := range r.tg.out {
		if o.chat == who && strings.Contains(o.text, "قسمت تازه") {
			n++
		}
	}
	return n
}

func lastTo(r *rig, who int64) sent {
	r.tg.mu.Lock()
	defer r.tg.mu.Unlock()
	for i := len(r.tg.out) - 1; i >= 0; i-- {
		if r.tg.out[i].chat == who {
			return r.tg.out[i]
		}
	}
	return sent{}
}

func codeIDOf(t *testing.T, r *rig, slug string) string {
	t.Helper()
	c, err := r.st.CodeBySlug(context.Background(), code.Slug(slug))
	if err != nil {
		t.Fatal(err)
	}
	return string(c.ID)
}
