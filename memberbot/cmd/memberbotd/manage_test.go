package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
	"github.com/mrjvadi/products/kit/pgstore/testdb"
	"github.com/mrjvadi/products/kit/secretbox"

	"github.com/mrjvadi/memberbot/migrations"
)

// addable has the shape of a real token and is the one the fake Bot API knows.
const addable = "1:AAH-panel-added-token-000000000"

func managedConfig(t *testing.T, url, base string) config {
	t.Helper()
	db := testdb.New(t, testdb.Spec{Product: "memberbot", EnvOwner: "MEMBERBOT_TEST_OWNER_DSN", AppRole: "memberbot_app",
		FS: migrations.FS, ProbeTable: "pool_bots"})
	box, err := secretbox.New(strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	cfg := natsConfig(url, base)
	cfg.BotToken, cfg.DatabaseURL, cfg.Box = "", db.AppDSN, box
	return cfg
}

func call[Req, Res any](t *testing.T, conn *natsx.Conn, subject string, req Req) (Res, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return natsx.Request[Req, Res](ctx, conn, subject, req)
}

// noToken fails when a reply carries any part of the token's secret.
func noToken(t *testing.T, v any) {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil || strings.Contains(string(raw), "panel-added") {
		t.Fatalf("a reply carries the token: %s %v", raw, err)
	}
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("never: " + what)
		}
	}
}

func TestABotAddedFromThePanelWorksSurvivesARestartAndIsRemovedOnlyWhenConfirmed(t *testing.T) {
	url := broker(t)
	api := newBotAPI(t)
	api.token, api.pendingFirst = addable, adminUpdate
	cfg := managedConfig(t, url, api.srv.URL)
	_, stop := start(t, cfg)
	conn := dialAs(t, url, "panel")

	view := func() memberv1.PoolReply {
		return query[memberv1.PoolRequest, memberv1.PoolReply](t, conn, memberv1.SubjAdminPool, memberv1.PoolRequest{Caller: "panel"})
	}
	if v := view(); !v.Manageable || len(v.Bots) != 0 {
		t.Fatalf("view=%+v", v)
	}
	add := memberv1.PoolAddRequest{Caller: "panel", Actor: 5, Token: addable}
	added, err := call[memberv1.PoolAddRequest, memberv1.PoolActionReply](t, conn, memberv1.SubjAdminPoolAdd, add)
	if err != nil || added.Bot.ID != 1 || added.Bot.Username != "b" || added.Bot.Source != memberv1.SourcePanel || !added.Bot.Suggest {
		t.Fatalf("added=%+v err=%v", added, err)
	}
	noToken(t, added)
	noToken(t, view())
	if _, err := call[memberv1.PoolAddRequest, memberv1.PoolActionReply](t, conn, memberv1.SubjAdminPoolAdd, add); errorsv1.CodeOf(err) != errorsv1.CodeAlreadyExists {
		t.Fatalf("second add: %v", err)
	}
	until(t, "the added bot polls and covers its chat", func() bool { v := view(); return len(v.Bots) == 1 && v.Bots[0].Chats == 1 })
	if r, err := ask(conn, "inst:x", -1007, 41); err != nil || !r.Member {
		t.Fatalf("check=%+v err=%v", r, err)
	}

	one := memberv1.PoolBotRequest{Caller: "panel", Actor: 5, BotID: 1}
	if _, err := call[memberv1.PoolBotRequest, memberv1.PoolActionReply](t, conn, memberv1.SubjAdminPoolTest, one); err != nil {
		t.Fatal(err)
	}
	off, err := call[memberv1.PoolSuggestRequest, memberv1.PoolActionReply](t, conn, memberv1.SubjAdminPoolSuggest,
		memberv1.PoolSuggestRequest{Caller: "panel", Actor: 5, BotID: 1})
	if err != nil || off.Bot.Suggest {
		t.Fatalf("off=%+v err=%v", off, err)
	}

	// After a restart the bot is back, with its switch.
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	api.again()
	start(t, cfg)
	until(t, "the added bot is back", func() bool {
		v := view()
		return len(v.Bots) == 1 && v.Bots[0].Healthy && !v.Bots[0].Suggest && v.Bots[0].Chats == 1
	})

	remove := memberv1.PoolRemoveRequest{Caller: "panel", Actor: 6, BotID: 1, CampaignChats: []int64{-1007}}
	risk, err := call[memberv1.PoolRemoveRequest, memberv1.PoolPreviewReply](t, conn, memberv1.SubjAdminPoolPreview, remove)
	if err != nil || risk.Risk.Chats != 1 || len(risk.Risk.CampaignChats) != 1 {
		t.Fatalf("risk=%+v err=%v", risk, err)
	}
	noToken(t, risk)
	if _, err := call[memberv1.PoolRemoveRequest, memberv1.PoolActionReply](t, conn, memberv1.SubjAdminPoolRemove, remove); errorsv1.Reason(err) != memberv1.ReasonCoversChats {
		t.Fatalf("unconfirmed removal: %v", err)
	}
	remove.Confirm = true
	gone, err := call[memberv1.PoolRemoveRequest, memberv1.PoolActionReply](t, conn, memberv1.SubjAdminPoolRemove, remove)
	if err != nil {
		t.Fatal(err)
	}
	noToken(t, gone)
	if v := view(); len(v.Bots) != 0 {
		t.Fatalf("view=%+v", v)
	}
	if r, err := ask(conn, "inst:x", -1007, 43); err != nil || !r.Unverifiable {
		t.Fatalf("after removal: %+v %v", r, err)
	}
}

func TestARefusedTokenIsNotStored(t *testing.T) {
	url := broker(t)
	api := newBotAPI(t)
	api.token, api.badToken = addable, true
	start(t, managedConfig(t, url, api.srv.URL))
	conn := dialAs(t, url, "panel")
	_, err := call[memberv1.PoolAddRequest, memberv1.PoolActionReply](t, conn, memberv1.SubjAdminPoolAdd,
		memberv1.PoolAddRequest{Caller: "panel", Actor: 5, Token: addable})
	if errorsv1.Reason(err) != memberv1.ReasonTokenRejected {
		t.Fatalf("err=%v", err)
	}
	v := query[memberv1.PoolRequest, memberv1.PoolReply](t, conn, memberv1.SubjAdminPool, memberv1.PoolRequest{Caller: "panel"})
	if len(v.Bots) != 0 {
		t.Fatalf("view=%+v", v)
	}
}

func TestWithoutADatabaseThePoolCannotBeChanged(t *testing.T) {
	url := broker(t)
	api := newBotAPI(t)
	start(t, natsConfig(url, api.srv.URL))
	conn := dialAs(t, url, "panel")
	v := query[memberv1.PoolRequest, memberv1.PoolReply](t, conn, memberv1.SubjAdminPool, memberv1.PoolRequest{Caller: "panel"})
	if v.Manageable {
		t.Fatal("manageable without a database")
	}
	_, err := call[memberv1.PoolAddRequest, memberv1.PoolActionReply](t, conn, memberv1.SubjAdminPoolAdd,
		memberv1.PoolAddRequest{Caller: "panel", Actor: 5, Token: addable})
	if errorsv1.Reason(err) != memberv1.ReasonPoolStoreOff {
		t.Fatalf("err=%v", err)
	}
}
