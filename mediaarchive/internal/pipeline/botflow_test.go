package pipeline_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/mediaarchive/internal/fakeagent"
	"github.com/mrjvadi/mediaarchive/internal/store"
	"github.com/mrjvadi/mediaarchive/internal/tg"
)

const inviteHash = "AbCdEfSecret123"

// gate is a bot's "join first" message: one public channel, one private
// invite, a link button and a check button.
func gate() map[string]any {
	return map[string]any{"id": 101,
		"text": "برای دریافت فایل عضو شوید:\nhttps://t.me/+" + inviteHash + "\nhttps://t.me/PublicChan",
		"reply_markup": map[string]any{"kind": "inline", "rows": []any{
			[]any{map[string]any{"row": 0, "col": 0, "text": "کانال", "kind": "url", "url": "https://t.me/PublicChan"}},
			[]any{map[string]any{"row": 1, "col": 0, "text": "✅ عضو شدم", "kind": "callback"}},
		}}}
}

// botScript scripts a whole bot flow: source history with one deep-link post,
// the bot's gate, then the files it delivers after the check button.
func botScript(e *env, files ...map[string]any) {
	hist := []map[string]any{textMsg(20, "فیلم جدید 🎬 https://t.me/MovieBot?start=abc123")}
	waits := 0
	e.ag.On("read_messages", func(a fakeagent.Args) (any, error) {
		if a.Str("peer") == "@MovieBot" {
			return messages(files...), nil
		}
		return readsFrom("@src", hist)(a)
	}).On("send_message", func(fakeagent.Args) (any, error) {
		return map[string]any{"ok": true, "message_id": 100}, nil
	}).On("wait_for_message", func(fakeagent.Args) (any, error) {
		waits++
		if waits == 1 {
			return map[string]any{"event": "new", "message": gate()}, nil
		}
		return map[string]any{"event": "new", "message": files[0]}, nil
	}).On("get_message", func(fakeagent.Args) (any, error) {
		return map[string]any{"message": gate()}, nil
	}).On("join", func(fakeagent.Args) (any, error) {
		return map[string]any{"ok": true}, nil
	}).On("click_button", func(fakeagent.Args) (any, error) {
		return map[string]any{"ok": true, "kind": "callback", "answered": true}, nil
	}).On("forward_messages", forwards())
}

func callsOf(e *env, tool string) []fakeagent.Call {
	var out []fakeagent.Call
	for _, c := range e.ag.Calls() {
		if c.Tool == tool {
			out = append(out, c)
		}
	}
	return out
}

func TestABotLinkIsFollowedThroughJoinAndCheckToTheFile(t *testing.T) {
	e := newEnv(t)
	botScript(e, fileMsg(103, "Parasite.2019.1080p.mkv", 5000, "Parasite 2019 1080p"))
	e.steps(20)

	sends := callsOf(e, "send_message")
	if len(sends) != 1 || sends[0].Args.Str("peer") != "@MovieBot" || sends[0].Args.Str("text") != "/start abc123" {
		t.Fatalf("start: %+v", sends)
	}
	joins := callsOf(e, "join")
	if len(joins) != 2 || joins[0].Args.Str("target") != "https://t.me/+"+inviteHash || joins[1].Args.Str("target") != "@PublicChan" {
		t.Fatalf("joins: %+v", joins)
	}
	clicks := callsOf(e, "click_button")
	if len(clicks) != 1 || clicks[0].Args.Str("text") != "✅ عضو شدم" || clicks[0].Args.Int("message_id") != 101 {
		t.Fatalf("clicks: %+v", clicks)
	}
	fw := callsOf(e, "forward_messages")
	if len(fw) != 1 || fw[0].Args.Str("from_peer") != "@MovieBot" {
		t.Fatalf("forward: %+v", fw)
	}
	if it := e.item(20, 0); it.State != store.StatePublished || it.Title != "Parasite" {
		t.Fatalf("%+v", it)
	}
}

func TestThePrivateInviteLinkIsNeverStoredOrLogged(t *testing.T) {
	e := newEnv(t)
	botScript(e, fileMsg(103, "Parasite.2019.1080p.mkv", 5000, "Parasite 2019 1080p https://t.me/+"+inviteHash))
	e.steps(20)
	if strings.Contains(e.dump(), inviteHash) {
		t.Fatal("the invite link is in the database")
	}
	if strings.Contains(e.logs.String(), inviteHash) {
		t.Fatal("the invite link is in the log")
	}
	it := e.item(20, 0)
	if !strings.Contains(it.Transcript, "join 1 invite") || !strings.Contains(it.Transcript, "click") {
		t.Fatalf("transcript %q", it.Transcript)
	}
}

func TestABotThatSendsAnAlbumYieldsOneAssetPerFile(t *testing.T) {
	e := newEnv(t)
	botScript(e,
		fileMsg(103, "Dark.S01E01.720p.mkv", 100, "Dark S01E01"),
		fileMsg(104, "Dark.S01E02.720p.mkv", 101, "Dark S01E02"),
		fileMsg(105, "Dark.S01E03.720p.mkv", 102, "Dark S01E03"))
	e.steps(40)
	as, _, err := e.st.Catalog(context.Background(), 0, 10)
	if err != nil || len(as) != 3 {
		t.Fatalf("%v %v", as, err)
	}
	seen := map[int]bool{}
	for _, a := range as {
		if a.Title != "Dark" || a.Season != 1 {
			t.Fatalf("%+v", a)
		}
		seen[a.Episode] = true
	}
	if !seen[1] || !seen[2] || !seen[3] || e.ag.Count("forward_messages") != 1 || e.ag.Count("send_message") != 1 {
		t.Fatalf("episodes %v forwards %d starts %d", seen, e.ag.Count("forward_messages"), e.ag.Count("send_message"))
	}
}

func TestAJoinTheAccountPolicyRefusesFailsTheItemWithAReason(t *testing.T) {
	e := newEnv(t)
	botScript(e, fileMsg(103, "x.mkv", 1, "x"))
	e.ag.On("join", func(fakeagent.Args) (any, error) {
		return nil, &tg.Error{Code: tg.CodePolicyRefused, Message: "not allowed"}
	})
	e.steps(12)
	it := e.item(20, 0)
	if it.State != store.StateFailed || it.Reason != "join_refused_by_policy" {
		t.Fatalf("%+v", it)
	}
	if e.ag.Count("join") != 1 {
		t.Fatalf("joined %d times", e.ag.Count("join"))
	}
}

func TestABotThatSendsNoFileTimesOutWithoutSendingTheStartTwice(t *testing.T) {
	e := newEnv(t)
	botScript(e, fileMsg(103, "x.mkv", 1, "x"))
	e.ag.On("wait_for_message", func(fakeagent.Args) (any, error) { return map[string]any{"timed_out": true}, nil })
	e.steps(8)
	e.clk.Advance(5 * 60 * 1e9)
	e.steps(3)
	it := e.item(20, 0)
	if it.State != store.StateFailed || it.Reason != "flow_timeout" || e.ag.Count("send_message") != 1 {
		t.Fatalf("%+v starts=%d", it, e.ag.Count("send_message"))
	}
}
