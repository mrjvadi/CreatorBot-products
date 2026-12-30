package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	publisherv1 "github.com/mrjvadi/platform-contracts/publisher/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
)

const channelAdminUpdate = `[{"update_id":1,"my_chat_member":{"chat":{"id":-1007,"type":"channel","title":"C"},"from":{"id":9},"date":1,
	"old_chat_member":{"status":"left","user":{"id":1}},
	"new_chat_member":{"status":"administrator","can_invite_users":true,"can_post_messages":true,"can_delete_messages":true,"user":{"id":1}}}}]`

func TestAChannelAdminIsRegisteredAndThenServedPostsAndLinksOverNATS(t *testing.T) {
	url := broker(t)
	api := newBotAPI(t)
	api.pendingFirst = channelAdminUpdate
	seen := make(chan publisherv1.ChatSeen, 2)
	listener := dial(t, url)
	if _, err := listener.Raw().Subscribe(publisherv1.SubjChatSeen, func(m *nats.Msg) {
		var e publisherv1.ChatSeen
		if json.Unmarshal(m.Data, &e) == nil {
			seen <- e
		}
	}); err != nil {
		t.Fatal(err)
	}
	_ = listener.Raw().Flush()
	start(t, natsConfig(url, api.srv.URL))
	conn := dial(t, url)

	select {
	case e := <-seen:
		if e.ChatID != -1007 || e.AddedBy != 9 || e.Members != 2500 || !e.CanPost || e.Bot != "1" || e.Kind != publisherv1.KindChannel {
			t.Fatalf("chat seen %+v", e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the channel was not registered")
	}

	post := publisherv1.PostRequest{Key: "k", Campaign: 3, ChatID: -1007, Link: "https://t.me/+x", Title: "T", Text: "hi", ExpiresAt: time.Now().Add(time.Hour)}
	rep, err := natsx.Request[publisherv1.PostRequest, publisherv1.PostReply](context.Background(), conn, publisherv1.PostSubject(publisherv1.BotMember, "1"), post)
	if err != nil || rep.MessageID != 77 {
		t.Fatalf("post %+v %v", rep, err)
	}

	link, err := natsx.Request[memberv1.LinkCreateRequest, memberv1.LinkReply](context.Background(), conn, memberv1.SubjLinkCreate,
		memberv1.LinkCreateRequest{Caller: "ads", ChatID: -1007, Name: publisherv1.LinkName(3, -5)})
	if err != nil || link.URL != "https://t.me/+zzz" {
		t.Fatalf("link %+v %v", link, err)
	}
}
