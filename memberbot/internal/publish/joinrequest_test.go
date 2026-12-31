package publish

import (
	"context"
	"errors"
	"testing"
	"time"

	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"
)

var joinNow = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

// systemLink is the link the system created for campaign 7; advertiserLink
// is the advertiser's own, matched by URL. Both create join requests.
func joinRequest(link *tg.ChatInviteLink, user int64) tg.ChatJoinRequest {
	return tg.ChatJoinRequest{
		Chat: tg.Chat{ID: -100, Type: "channel"}, From: tg.User{ID: user},
		UserChatID: user, Date: joinNow.Add(-time.Minute).Unix(), InviteLink: link,
	}
}

func systemLink() *tg.ChatInviteLink {
	return &tg.ChatInviteLink{InviteLink: "https://t.me/+sys", Name: memberv1.SharedLinkName(7),
		Creator: tg.User{ID: 1}, CreatesJoinRequest: true}
}

func advertiserLink() *tg.ChatInviteLink {
	return &tg.ChatInviteLink{InviteLink: "https://t.me/+adv", Name: "welcome",
		Creator: tg.User{ID: 99}, CreatesJoinRequest: true}
}

func joinAgent(decide Decider) (*Agent, *fakeTG) {
	f := &fakeTG{}
	a := New(Options{ID: "1", TG: f, Decide: decide, Now: func() time.Time { return joinNow }})
	return a, f
}

func TestBothSharedLinkKindsApproveOnlyOnAdsDecision(t *testing.T) {
	for name, link := range map[string]*tg.ChatInviteLink{"system": systemLink(), "advertiser": advertiserLink()} {
		t.Run(name, func(t *testing.T) {
			var got memberv1.JoinDecideRequest
			a, f := joinAgent(func(_ context.Context, req memberv1.JoinDecideRequest) (memberv1.JoinDecision, error) {
				got = req
				return memberv1.JoinDecision{Action: memberv1.JoinApprove, CampaignID: 7, AttributionID: "a1"}, nil
			})
			a.OnChatJoinRequest(joinRequest(link, 42))
			if len(f.approved) != 1 || f.approved[0] != 42 || len(f.declined) != 0 {
				t.Fatalf("approved %v declined %v", f.approved, f.declined)
			}
			if got.LinkURL != link.InviteLink || got.LinkName != link.Name || got.ChatID != -100 || got.UserID != 42 {
				t.Fatalf("decide request %+v", got)
			}
		})
	}
}

func TestDeclineIsExecutedAndPendingIsLeftAlone(t *testing.T) {
	a, f := joinAgent(func(_ context.Context, req memberv1.JoinDecideRequest) (memberv1.JoinDecision, error) {
		if req.UserID == 42 { // already counted for this campaign, chat and user
			return memberv1.JoinDecision{Action: memberv1.JoinDecline, CampaignID: 7, Reason: "already_counted"}, nil
		}
		// A click by another user in another bot attributes nobody here.
		return memberv1.JoinDecision{Action: memberv1.JoinPending, Reason: "intent_user_mismatch"}, nil
	})
	a.OnChatJoinRequest(joinRequest(systemLink(), 42))
	a.OnChatJoinRequest(joinRequest(systemLink(), 43))
	if len(f.declined) != 1 || f.declined[0] != 42 || len(f.approved) != 0 {
		t.Fatalf("approved %v declined %v: pending must stay untouched", f.approved, f.declined)
	}
}

func TestAForgedOrMalformedRequestIsNeverDecidedOrApproved(t *testing.T) {
	cases := map[string]func(r *tg.ChatJoinRequest){
		"no link":          func(r *tg.ChatJoinRequest) { r.InviteLink = nil },
		"plain link":       func(r *tg.ChatJoinRequest) { r.InviteLink.CreatesJoinRequest = false },
		"primary link":     func(r *tg.ChatJoinRequest) { r.InviteLink.IsPrimary = true },
		"expiring link":    func(r *tg.ChatJoinRequest) { r.InviteLink.ExpireDate = joinNow.Unix() + 3600 },
		"limited link":     func(r *tg.ChatJoinRequest) { r.InviteLink.MemberLimit = 10 },
		"foreign url":      func(r *tg.ChatJoinRequest) { r.InviteLink.InviteLink = "https://example.com/+x" },
		"bot asking":       func(r *tg.ChatJoinRequest) { r.From.IsBot = true },
		"no user":          func(r *tg.ChatJoinRequest) { r.From.ID = 0 },
		"future dated":     func(r *tg.ChatJoinRequest) { r.Date = joinNow.Add(time.Hour).Unix() },
		"duplicate member": func(r *tg.ChatJoinRequest) {}, // replayed below
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			decides := 0
			a, f := joinAgent(func(context.Context, memberv1.JoinDecideRequest) (memberv1.JoinDecision, error) {
				decides++
				return memberv1.JoinDecision{Action: memberv1.JoinApprove, CampaignID: 7, AttributionID: "a1"}, nil
			})
			r := joinRequest(systemLink(), 42)
			mutate(&r)
			a.OnChatJoinRequest(r)
			if name == "duplicate member" {
				a.OnChatJoinRequest(r) // the same request again: never twice
				if decides != 1 || len(f.approved) != 1 {
					t.Fatalf("decides %d approved %v: a duplicate must not re-approve", decides, f.approved)
				}
				return
			}
			if decides != 0 || len(f.approved) != 0 || len(f.declined) != 0 {
				t.Fatalf("decides %d approved %v declined %v", decides, f.approved, f.declined)
			}
		})
	}
}

func TestNoDeciderFailureOrInvalidDecisionLeavesPending(t *testing.T) {
	a, f := joinAgent(nil)
	a.OnChatJoinRequest(joinRequest(systemLink(), 42))

	a, f = joinAgent(func(context.Context, memberv1.JoinDecideRequest) (memberv1.JoinDecision, error) {
		return memberv1.JoinDecision{}, errors.New("ads unreachable")
	})
	a.OnChatJoinRequest(joinRequest(systemLink(), 42))

	// An approve without the attribution it consumed is not acted on.
	a, f = joinAgent(func(context.Context, memberv1.JoinDecideRequest) (memberv1.JoinDecision, error) {
		return memberv1.JoinDecision{Action: memberv1.JoinApprove, CampaignID: 7}, nil
	})
	a.OnChatJoinRequest(joinRequest(advertiserLink(), 42))
	if len(f.approved) != 0 || len(f.declined) != 0 {
		t.Fatalf("approved %v declined %v: all must stay pending", f.approved, f.declined)
	}
}

// If Telegram refuses the approve, the same update redelivered retries it:
// the decision replays from ads and the person is let in, once.
func TestAFailedApproveIsRetriedOnRedelivery(t *testing.T) {
	decides := 0
	a, f := joinAgent(func(context.Context, memberv1.JoinDecideRequest) (memberv1.JoinDecision, error) {
		decides++
		return memberv1.JoinDecision{Action: memberv1.JoinApprove, CampaignID: 7, AttributionID: "a1"}, nil
	})
	f.approveErr = errors.New("bot is not an admin")
	r := joinRequest(systemLink(), 42)
	a.OnChatJoinRequest(r)
	if len(f.approved) != 0 {
		t.Fatalf("approved %v despite the failure", f.approved)
	}
	f.approveErr = nil
	a.OnChatJoinRequest(r)
	a.OnChatJoinRequest(r) // after success, a replay never approves twice
	if decides != 2 || len(f.approved) != 1 {
		t.Fatalf("decides %d approved %v", decides, f.approved)
	}
}
