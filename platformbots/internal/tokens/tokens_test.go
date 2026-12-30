package tokens_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	pbotv1 "github.com/mrjvadi/platform-contracts/pbot/v1"

	"github.com/mrjvadi/platformbots/internal/tokens"
)

func TestANewTokenOfTheSameBotIsSavedAtOnceAndNeverShown(t *testing.T) {
	r := setup(t)
	r.runs("wallet", walletID, "wallet_bot")
	if err := r.save("wallet", tok(walletID, "two"), ""); err != nil {
		t.Fatal(err)
	}
	if got := r.handedOut("wallet"); got != tok(walletID, "two") {
		t.Fatalf("handed out %q", got)
	}
	v := r.view("wallet")
	if !v.Saved || v.Username != "wallet_bot" || v.SavedBy != admin || v.SavedAt == nil || !v.Previous.Env || !v.Previous.SameBot {
		t.Fatalf("view %+v", v)
	}
	page, _ := json.Marshal(v)
	if strings.Contains(string(page), "two") {
		t.Fatalf("the page holds a token: %s", page)
	}
	if other := r.handedOut("creator"); other != "" {
		t.Fatal("another bot got it")
	}
}

func TestAnotherBotNeedsItsUsernameTyped(t *testing.T) {
	r := setup(t)
	r.runs("wallet", walletID, "wallet_bot")
	token := tok(newWalletID, "new")
	preview, err := r.s.Check(context.Background(), "wallet", token)
	if err != nil || preview.SameBot || preview.Username != "fresh_bot" {
		t.Fatalf("%+v %v", preview, err)
	}
	for _, typed := range []string{"", "wallet_bot", "ok"} {
		if err := r.save("wallet", token, typed); !errors.Is(err, tokens.ErrConfirm) {
			t.Fatalf("confirm %q: %v", typed, err)
		}
	}
	if r.handedOut("wallet") != "" {
		t.Fatal("saved without confirmation")
	}
	if err := r.save("wallet", token, "@Fresh_Bot"); err != nil {
		t.Fatal(err)
	}
}

func TestATokenThatCannotBeUsedIsRefused(t *testing.T) {
	r := setup(t)
	r.runs("creator", creatorID, "creator_bot")
	r.tg.webhook[newWalletID] = "https://elsewhere.example"
	cases := map[string]struct {
		token string
		want  error
	}{
		"not a token":            {"hello", tokens.ErrBadToken},
		"telegram refuses":       {tok(walletID, "revoked"), tokens.ErrRejected},
		"a webhook is set":       {tok(newWalletID, "new"), tokens.ErrWebhook},
		"the member pool's":      {tok(poolID, "p"), tokens.ErrInPool},
		"another platform bot's": {tok(creatorID, "c"), tokens.ErrPlatformBot},
	}
	for name, c := range cases {
		if err := r.save("wallet", c.token, "ok"); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	r.poolDown = true
	if err := r.save("wallet", tok(walletID, "one"), "wallet_bot"); !errors.Is(err, tokens.ErrPoolDown) {
		t.Errorf("pool down: %v", err)
	}
	r.poolDown, r.tg.down = false, true
	if err := r.save("wallet", tok(walletID, "one"), "wallet_bot"); !errors.Is(err, tokens.ErrTelegram) {
		t.Errorf("telegram down: %v", err)
	}
	if r.view("wallet").Saved {
		t.Error("something was saved")
	}
}

func TestTheSameTokenTwiceAndOneBotForTwo(t *testing.T) {
	r := setup(t)
	if err := r.save("wallet", tok(walletID, "one"), "wallet_bot"); err != nil {
		t.Fatal(err)
	}
	if err := r.save("wallet", tok(walletID, "one"), ""); !errors.Is(err, tokens.ErrCurrent) {
		t.Fatalf("again: %v", err)
	}
	// Nothing runs: only the saved rows say the bot is taken.
	if err := r.save("ads", tok(walletID, "two"), "wallet_bot"); !errors.Is(err, tokens.ErrPlatformBot) {
		t.Fatalf("for ads: %v", err)
	}
}

func TestTwoOperatorsAtOnceOnlyOneWins(t *testing.T) {
	r := setup(t)
	for round, bots := range [][2]string{{"wallet", "wallet"}, {"creator", "ads"}} {
		token := []string{tok(walletID, "one"), tok(newWalletID, "new")}[round]
		name := []string{"wallet_bot", "fresh_bot"}[round]
		revisions := [2]int64{r.view(bots[0]).Revision, r.view(bots[1]).Revision}
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i := range errs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs[i] = r.s.Save(context.Background(), []int64{admin, other}[i], bots[i], token, name, revisions[i])
			}()
		}
		wg.Wait()
		if (errs[0] == nil) == (errs[1] == nil) {
			t.Fatalf("%v: %v and %v", bots, errs[0], errs[1])
		}
		for _, err := range errs {
			if err != nil && !errors.Is(err, tokens.ErrChanged) && !errors.Is(err, tokens.ErrPlatformBot) && !errors.Is(err, tokens.ErrCurrent) {
				t.Fatalf("%v: %v", bots, err)
			}
		}
	}
}

func TestGoingBackToThePreviousToken(t *testing.T) {
	r := setup(t)
	r.runs("wallet", walletID, "wallet_bot")
	ctx := context.Background()
	if err := r.s.Back(ctx, admin, "wallet", "", 0); !errors.Is(err, tokens.ErrNoPrevious) {
		t.Fatalf("with none: %v", err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(r.save("wallet", tok(walletID, "two"), ""))
	must(r.s.Back(ctx, admin, "wallet", "", r.view("wallet").Revision)) // to the environment's
	if r.handedOut("wallet") != "" {
		t.Fatal("the environment's token was not restored")
	}
	must(r.s.Back(ctx, admin, "wallet", "", r.view("wallet").Revision)) // and forth again
	if r.handedOut("wallet") != tok(walletID, "two") {
		t.Fatal("not back on the saved one")
	}
	must(r.save("wallet", tok(newWalletID, "new"), "fresh_bot"))
	if err := r.s.Back(ctx, admin, "wallet", "", r.view("wallet").Revision); !errors.Is(err, tokens.ErrConfirm) {
		t.Fatalf("another bot without its name: %v", err)
	}
	delete(r.tg.bots, tok(walletID, "two"))
	if err := r.s.Back(ctx, admin, "wallet", "wallet_bot", r.view("wallet").Revision); !errors.Is(err, tokens.ErrRejected) {
		t.Fatalf("to a revoked token: %v", err)
	}
	r.tg.bots[tok(walletID, "two")] = tokens.Who{ID: walletID, Username: "wallet_bot"}
	must(r.s.Back(ctx, admin, "wallet", "wallet_bot", r.view("wallet").Revision))
	if r.handedOut("wallet") != tok(walletID, "two") {
		t.Fatal("not the previous token")
	}
}

func TestAChangeIsAuditedWithoutTheToken(t *testing.T) {
	r := setup(t)
	if err := r.save("wallet", tok(walletID, "one"), "wallet_bot"); err != nil {
		t.Fatal(err)
	}
	c, err := pgx.Connect(context.Background(), r.db.AppDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(context.Background())
	var line string
	if err := c.QueryRow(context.Background(), `select row_to_json(e)::text from bot_token_events e`).Scan(&line); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(line, `"action":"save"`) || !strings.Contains(line, itoa(admin)) || strings.Contains(line, "onexxx") {
		t.Fatalf("audit %s", line)
	}
	if _, err := c.Exec(context.Background(), `delete from bot_token_events`); err == nil {
		t.Fatal("the app role can erase the audit")
	}
}

func TestOnlyTheServicesOfABotAreAnsweredAndTheirStateShows(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	if _, err := r.s.Ask(ctx, "monitor", pbotv1.TokenRequest{Service: "walletbot"}); err == nil {
		t.Fatal("answered a service of another bot")
	}
	view := r.view("wallet")
	if view.Services[0].SeenAt != nil || view.Services[0].Applied {
		t.Fatalf("down at start: %+v", view.Services[0])
	}
	if err := r.save("wallet", tok(walletID, "one"), "wallet_bot"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Ask(ctx, "wallet", pbotv1.TokenRequest{Service: "walletbot", BotID: walletID, Saved: true, Revision: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Ask(ctx, "wallet", pbotv1.TokenRequest{Service: "creator", Problem: pbotv1.TokenCannotOpen}); err != nil {
		t.Fatal(err)
	}
	view = r.view("wallet")
	if !view.Services[0].Applied || view.Services[1].Applied || view.Services[1].Problem != pbotv1.TokenCannotOpen {
		t.Fatalf("%+v", view.Services)
	}
}

func TestWithoutAKeyNothingIsSaved(t *testing.T) {
	r := setup(t)
	s := tokens.New(tokens.Config{Store: r.store, Now: time.Now})
	if err := s.Save(context.Background(), admin, "wallet", tok(walletID, "one"), "ok", 0); !errors.Is(err, tokens.ErrNoKey) {
		t.Fatal(err)
	}
}
