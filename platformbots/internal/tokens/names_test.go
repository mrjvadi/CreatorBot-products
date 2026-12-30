package tokens_test

import (
	"context"
	"errors"
	"testing"

	pbotv1 "github.com/mrjvadi/platform-contracts/pbot/v1"

	"github.com/mrjvadi/platformbots/internal/tokens"
)

func TestNamesAreTheLiveBotsAndCarryNothingElse(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	names := func() map[string]string {
		t.Helper()
		reply, err := r.s.Names(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return reply.Names
	}
	if len(names()) != 0 {
		t.Fatal(names())
	}
	r.runs("wallet", walletID, "wallet_bot")
	r.runs("creator", creatorID, "creator_bot")
	if err := r.save("wallet", tok(newWalletID, "new"), "fresh_bot"); err != nil {
		t.Fatal(err)
	}
	got := names()
	if len(got) != 2 || got["wallet"] != "fresh_bot" || got["creator"] != "creator_bot" {
		t.Fatal(got)
	}
}

func TestGoingBackToAnEmptyEnvironmentIsRefused(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	report := func(saved bool, revision int64) {
		t.Helper()
		_, err := r.s.Ask(ctx, "monitor", pbotv1.TokenRequest{Service: "monitor", NoEnv: true, Saved: saved, Revision: revision})
		if err != nil {
			t.Fatal(err)
		}
	}
	report(false, 0)
	if err := r.save("monitor", tok(walletID, "one"), "wallet_bot"); err != nil {
		t.Fatal(err)
	}
	report(true, 1)
	if err := r.s.Back(ctx, admin, "monitor", "ok", r.view("monitor").Revision); !errors.Is(err, tokens.ErrNoEnv) {
		t.Fatal(err)
	}
	if !r.view("monitor").Saved {
		t.Fatal("the saved token is gone")
	}
}
