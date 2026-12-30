package pool

import (
	"context"
	"testing"

	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"
)

func admin() tg.ChatMember { return tg.ChatMember{Status: "administrator", CanInviteUsers: true} }

func TestABotAddedWhileRunningAnswersAndOneRemovedAnnouncesWhatItLeft(t *testing.T) {
	a, _ := newBot("a_bot", 1)
	p, ev := newPool(a)
	p.Sink(a).OnMyChatMember(rights(-100, "administrator", true))
	p.Sink(a).OnMyChatMember(rights(-200, "administrator", true))

	b, fb := newBot("b_bot", 2)
	fb.own = admin()
	p.Add(b)
	p.Sink(b).OnMyChatMember(rights(-200, "administrator", true))
	if res, err := p.Check(context.Background(), req(-200, 7)); err != nil || res.Reply.Unverifiable {
		t.Fatalf("res=%+v err=%v", res.Reply, err)
	}

	p.Remove(context.Background(), a, []int64{-100, -200})
	got := ev.list()
	last := got[len(got)-1]
	if last.ChatID != -100 || last.Covered {
		t.Fatalf("events=%+v: only -100 lost its cover", got)
	}
	for _, e := range got {
		if e.ChatID == -200 && !e.Covered {
			t.Fatal("-200 is still covered by b")
		}
	}
	if len(p.Bots()) != 1 || p.Bots()[0] != b {
		t.Fatalf("bots=%v", p.Bots())
	}
}

func TestOnlyCoveredByNamesWhatTheBotAloneHolds(t *testing.T) {
	a, fa := newBot("a_bot", 1)
	b, fb := newBot("b_bot", 2)
	fa.own, fb.own = tg.ChatMember{Status: "left"}, tg.ChatMember{Status: "left"}
	p, _ := newPool(a, b)
	p.Sink(a).OnMyChatMember(rights(-1, "administrator", true)) // a alone
	p.Sink(a).OnMyChatMember(rights(-2, "administrator", true)) // both
	p.Sink(b).OnMyChatMember(rights(-2, "administrator", true)) // both
	p.Sink(b).OnMyChatMember(rights(-3, "administrator", true)) // b alone

	only, unchecked := p.OnlyCoveredBy(context.Background(), a, []int64{-1, -2, -3, -1})
	if len(only) != 1 || only[0] != -1 || unchecked != 0 {
		t.Fatalf("only=%v unchecked=%d", only, unchecked)
	}
}

func TestOnlyCoveredByCountsChatsTelegramWouldNotAnswerAbout(t *testing.T) {
	a, _ := newBot("a_bot", 1)
	a.tg = failing{}
	p, _ := newPool(a)
	only, unchecked := p.OnlyCoveredBy(context.Background(), a, []int64{-9})
	if len(only) != 0 || unchecked != 1 {
		t.Fatalf("only=%v unchecked=%d", only, unchecked)
	}
}

func TestABotNotOfferedKeepsWorkingButIsNotSuggested(t *testing.T) {
	a, _ := newBot("a_bot", 1)
	b, _ := newBot("b_bot", 2)
	p, _ := newPool(a, b)
	a.SetSource(memberv1.SourcePanel)
	a.SetSuggest(false)

	got, err := p.Suggest(memberv1.SuggestRequest{Caller: "ads"})
	if err != nil || len(got.Bots) != 1 || got.Bots[0].Username != "b_bot" {
		t.Fatalf("suggest=%+v err=%v", got, err)
	}
	view, err := p.View(memberv1.PoolRequest{Caller: "panel"})
	if err != nil || len(view.Bots) != 2 {
		t.Fatal(view, err)
	}
	if v := view.Bots[0]; v.ID != 1 || v.Source != memberv1.SourcePanel || v.Suggest {
		t.Fatalf("row=%+v", v)
	}
	if v := view.Bots[1]; v.Source != memberv1.SourceEnv || !v.Suggest {
		t.Fatalf("row=%+v", v)
	}
}

func TestAVerifiedCheckIsRecordedAsDemandAndAnUnverifiableOneIsNot(t *testing.T) {
	a, _ := newBot("a_bot", 1)
	p, _ := newPool(a)
	var got []string
	p.OnDemand = func(_ int64, caller string) { got = append(got, caller) }
	p.Sink(a).OnMyChatMember(rights(-100, "administrator", true))
	p.Sink(a).OnMyChatMember(rights(-200, "left", false))
	_, _ = p.Check(context.Background(), req(-100, 7))
	_, _ = p.Check(context.Background(), req(-200, 7))
	if len(got) != 1 || got[0] != "ads" {
		t.Fatalf("demand=%v", got)
	}
}

// failing is a Telegram that answers nothing.
type failing struct{}

func (failing) GetChatMember(context.Context, int64, int64) (tg.ChatMember, error) {
	return tg.ChatMember{}, context.DeadlineExceeded
}
