package rules_test

import (
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
	"github.com/mrjvadi/platform-sdk-go/membercheck"

	"github.com/mrjvadi/products/member/internal/rules"
)

// M1
func TestAnUnknownAnswerNeverLetsAUserIn(t *testing.T) {
	for _, accepts := range []bool{true, false} {
		for _, req := range []bool{true, false} {
			if st, pass := rules.Decide(membercheck.Unknown, req, accepts); st != linkv1.StateUnknown || pass {
				t.Fatalf("req=%v accepts=%v: %s %v", req, accepts, st, pass)
			}
		}
	}
}

// M1
func TestTheFourAnswersAndWhoPasses(t *testing.T) {
	cases := []struct {
		name    string
		v       membercheck.Verdict
		req, ok bool
		state   linkv1.State
		pass    bool
	}{
		{"member", membercheck.In, false, true, linkv1.StateMember, true},
		{"member even when requests are refused", membercheck.In, false, false, linkv1.StateMember, true},
		{"requested, accepted", membercheck.Out, true, true, linkv1.StateRequested, true},
		{"requested, not accepted", membercheck.Out, true, false, linkv1.StateRequested, false},
		{"absent", membercheck.Out, false, true, linkv1.StateAbsent, false},
	}
	for _, c := range cases {
		st, pass := rules.Decide(c.v, c.req, c.ok)
		if st != c.state || pass != c.pass {
			t.Errorf("%s: %s %v", c.name, st, pass)
		}
	}
}

// M2
func TestARequestIsForgottenWhenTheUserGetsInOrIsKicked(t *testing.T) {
	forget := map[membercheck.Status]bool{
		membercheck.StatusMember: true, membercheck.StatusRestricted: true, membercheck.StatusAdministrator: true,
		membercheck.StatusCreator: true, membercheck.StatusKicked: true, membercheck.StatusLeft: false,
	}
	for s, want := range forget {
		if got := rules.ForgetsRequest(s); got != want {
			t.Errorf("%s: %v", s, got)
		}
	}
	if !rules.ForgetsRequestOnEvent(membercheck.StatusLeft) {
		t.Error("an event that says the user left ends the request")
	}
}

// M2
func TestARequestExpiresAfterThirtyDays(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if rules.RequestExpired(at, at.Add(30*24*time.Hour-time.Second)) {
		t.Fatal("expired early")
	}
	if !rules.RequestExpired(at, at.Add(30*24*time.Hour)) {
		t.Fatal("did not expire")
	}
}

// M8
func TestJoinsAndLeavesAreCountedOnlyWhenStandingCrossesTheDoor(t *testing.T) {
	cases := []struct {
		old, next membercheck.Status
		want      rules.Change
	}{
		{membercheck.StatusLeft, membercheck.StatusMember, rules.Joined},
		{membercheck.StatusKicked, membercheck.StatusMember, rules.Joined},
		{membercheck.StatusMember, membercheck.StatusLeft, rules.Left},
		{membercheck.StatusMember, membercheck.StatusKicked, rules.Left},
		{membercheck.StatusMember, membercheck.StatusAdministrator, rules.NoChange},
		{membercheck.StatusLeft, membercheck.StatusKicked, rules.NoChange},
	}
	for _, c := range cases {
		if got := rules.Classify(c.old, c.next); got != c.want {
			t.Errorf("%s -> %s: %v", c.old, c.next, got)
		}
	}
}

// M4
func TestLosingTheInviteRightLosesTheChannel(t *testing.T) {
	cases := []struct {
		status string
		invite bool
		ok     bool
		reason string
	}{
		{"administrator", true, true, ""},
		{"creator", false, true, ""},
		{"administrator", false, false, rules.ReasonNoInviteRight},
		{"member", false, false, rules.ReasonNotAdmin},
		{"left", false, false, rules.ReasonRemoved},
		{"kicked", false, false, rules.ReasonRemoved},
	}
	for _, c := range cases {
		got := rules.StandingOf(c.status, c.invite)
		if got.OK != c.ok || got.Reason != c.reason {
			t.Errorf("%s/%v: %+v", c.status, c.invite, got)
		}
	}
}
