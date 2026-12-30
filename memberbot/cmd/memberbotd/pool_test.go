package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
)

const adminUpdate = `[{"update_id":1,"my_chat_member":{"chat":{"id":-1007,"type":"channel"},"from":{"id":9},"date":1,
	"old_chat_member":{"status":"left","user":{"id":1}},"new_chat_member":{"status":"administrator","can_invite_users":true,"user":{"id":1}}}}]`

func query[Req, Res any](t *testing.T, conn *natsx.Conn, subject string, req Req) Res {
	t.Helper()
	res, err := natsx.Request[Req, Res](context.Background(), conn, subject, req)
	if err != nil {
		t.Fatalf("%s: %v", subject, err)
	}
	return res
}

func TestABadTokenInThePoolDoesNotStopTheOthersAndIsReportedUnhealthy(t *testing.T) {
	url := broker(t)
	api := newBotAPI(t)
	api.pendingFirst = adminUpdate
	cfg := natsConfig(url, api.srv.URL)
	cfg.BotToken, cfg.Tokens = "", []string{refusedToken, token}
	start(t, cfg)
	conn := dial(t, url)

	// The good bot answers.
	var view memberv1.PoolReply
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		view = query[memberv1.PoolRequest, memberv1.PoolReply](t, conn, memberv1.SubjAdminPool, memberv1.PoolRequest{Caller: "panel"})
		if len(view.Bots) == 2 && view.Bots[1].Healthy && !view.Bots[0].Healthy {
			break
		}
	}
	if len(view.Bots) != 2 || view.Bots[0].Healthy || !view.Bots[1].Healthy || view.Bots[1].Username != "b" {
		t.Fatalf("pool view %+v", view)
	}
	got, err := ask(conn, "ads", -1001, 11)
	if err != nil || !got.Member {
		t.Fatalf("the good bot must still answer: %+v %v", got, err)
	}

	// Only the healthy bot is suggested, and no token is in any answer.
	sug := query[memberv1.SuggestRequest, memberv1.SuggestReply](t, conn, memberv1.SubjSuggest, memberv1.SuggestRequest{Caller: "ads"})
	if len(sug.Bots) != 1 || sug.Bots[0].Username != "b" || sug.Bots[0].AddURL != memberv1.AddURL("b") {
		t.Fatalf("suggest %+v", sug)
	}
	if strings.Contains(strings.Join([]string{sug.Bots[0].Username, sug.Bots[0].AddURL}, " "), "AAH") {
		t.Fatal("a token reached a reply")
	}
}

func TestBeingMadeAdminCoversTheChatAndTellsAdsAtOnce(t *testing.T) {
	url := broker(t)
	api := newBotAPI(t)
	api.pendingFirst = adminUpdate
	events := make(chan memberv1.StandingChanged, 4)
	listener := dial(t, url)
	if _, err := listener.Raw().Subscribe(memberv1.SubjStandingChanged, func(m *nats.Msg) {
		var ev memberv1.StandingChanged
		if json.Unmarshal(m.Data, &ev) == nil {
			events <- ev
		}
	}); err != nil {
		t.Fatal(err)
	}
	_ = listener.Raw().Flush()
	start(t, natsConfig(url, api.srv.URL))
	conn := dial(t, url)

	select {
	case ev := <-events:
		if ev.ChatID != -1007 || !ev.Covered || ev.Validate() != nil {
			t.Fatalf("event %+v", ev)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no standing event")
	}
	st := query[memberv1.StandingRequest, memberv1.StandingReply](t, conn, memberv1.SubjStanding, memberv1.StandingRequest{Caller: "ads", ChatID: -1007})
	if !st.Covered || len(st.Bots) != 1 || !st.Bots[0].Admin || !st.Bots[0].CanInvite {
		t.Fatalf("standing %+v", st)
	}
	none := query[memberv1.StandingRequest, memberv1.StandingReply](t, conn, memberv1.SubjStanding, memberv1.StandingRequest{Caller: "ads", ChatID: -1009999})
	if none.Covered {
		t.Fatalf("an unseen chat is covered: %+v", none)
	}
}
