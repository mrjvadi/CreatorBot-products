package member_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os/exec"
	"testing"
	"time"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"

	"github.com/mrjvadi/products/uploader/internal/member"
)

// Against a real nats-server and a stub member-bot that answers in the
// contract's shapes — the other end of the wire, not a mock of the client.
func broker(t *testing.T) string {
	t.Helper()
	bin, err := exec.LookPath("nats-server")
	if err != nil {
		t.Skip("nats-server is not on PATH")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	cmd := exec.Command(bin, "-a", "127.0.0.1", "-p", fmt.Sprint(port))
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	url := fmt.Sprintf("nats://127.0.0.1:%d", port)
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		if c, err := natsx.Connect(url, "probe", quiet()); err == nil {
			c.Close()
			return url
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("nats-server did not come up")
	return ""
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func dial(t *testing.T, url string) *natsx.Conn {
	t.Helper()
	c, err := natsx.Connect(url, "test", quiet(), natsx.WithTimeout(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

// stubMemberBot knows who is in which chat, and which chats it cannot see.
type stubMemberBot struct {
	in      map[int64]map[int64]memberv1.Status // chat -> user -> status
	blind   map[int64]bool
	lastReq memberv1.CheckRequest
}

func (b *stubMemberBot) serve(t *testing.T, conn *natsx.Conn) {
	t.Helper()
	err := conn.QueueRespond(memberv1.SubjCheck, memberv1.SubjQueue,
		func(_ context.Context, body []byte) (any, error) {
			req, err := natsx.Decode[memberv1.CheckRequest](body)
			if err != nil || req.Validate() != nil {
				return errorsv1.Fail[memberv1.CheckReply](errorsv1.New(errorsv1.CodeInvalidArgument, "bad")), nil
			}
			b.lastReq = req
			if b.blind[req.ChatID] {
				return errorsv1.Ok(memberv1.CheckReply{Unverifiable: true, Status: memberv1.StatusUnknown}), nil
			}
			st, ok := b.in[req.ChatID][req.TelegramID]
			if !ok {
				st = memberv1.StatusLeft
			}
			return errorsv1.Ok(memberv1.CheckReply{Member: st.InChat(), Status: st, CheckedAt: time.Now()}), nil
		})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAMembershipAnswerComesBackAsAVerdict(t *testing.T) {
	url := broker(t)
	bot := &stubMemberBot{in: map[int64]map[int64]memberv1.Status{
		-9: {42: memberv1.StatusMember, 43: memberv1.StatusRestricted, 44: memberv1.StatusKicked},
	}}
	bot.serve(t, dial(t, url))
	c, err := member.New(dial(t, url), "inst_1")
	if err != nil {
		t.Fatal(err)
	}

	for user, want := range map[int64]bool{42: true, 43: true, 44: false, 45: false} {
		got, err := c.IsMember(context.Background(), -9, user)
		if err != nil {
			t.Fatalf("user %d: %v", user, err)
		}
		if got != want {
			t.Errorf("user %d: member = %v, want %v", user, got, want)
		}
	}
	if bot.lastReq.Caller != "inst_1" {
		t.Errorf("the request must say who asked: %+v", bot.lastReq)
	}
}

func TestAChatTheMemberBotCannotSeeIsAnErrorNotANo(t *testing.T) {
	// The gate would read a bare false as "not joined" and tell the user to
	// join a chat they may already be in.
	url := broker(t)
	bot := &stubMemberBot{blind: map[int64]bool{-9: true}}
	bot.serve(t, dial(t, url))
	c, _ := member.New(dial(t, url), "inst_1")

	got, err := c.IsMember(context.Background(), -9, 42)
	if err == nil {
		t.Fatal("unverifiable must be an error")
	}
	if got {
		t.Fatal("and never a yes")
	}
}

func TestNobodyServingIsAnError(t *testing.T) {
	url := broker(t)
	c, _ := member.New(dial(t, url), "inst_1")
	if _, err := c.IsMember(context.Background(), -9, 42); err == nil {
		t.Fatal("no member-bot must be an error, not a verdict")
	}
}

func TestAClientNeedsToKnowWhoItIs(t *testing.T) {
	if _, err := member.New(nil, "x"); err == nil {
		t.Error("no connection")
	}
	url := broker(t)
	if _, err := member.New(dial(t, url), ""); err == nil {
		t.Error("no caller")
	}
}
