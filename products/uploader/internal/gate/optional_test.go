package gate

import "testing"

func TestAnOptionalLockNeverBlocks(t *testing.T) {
	ev := base()
	ev.Optional = []int64{-500}
	v := Decide(deliverable(t), ev) // not a member of -500
	if !v.Allowed || len(v.Optional) != 1 || v.Optional[0] != -500 {
		t.Fatalf("an optional chat must be offered, not required: %+v", v)
	}
}

func TestAMemberOfAnOptionalChatIsNotOfferedIt(t *testing.T) {
	ev := base()
	ev.Optional = []int64{-500, -600}
	ev.Member[-500] = true
	v := Decide(deliverable(t), ev)
	if !v.Allowed || len(v.Optional) != 1 || v.Optional[0] != -600 {
		t.Fatalf("got %+v", v)
	}
}

func TestOptionalIsShownAlongsideAMandatoryRefusal(t *testing.T) {
	c := deliverable(t)
	c.Gates.RequireMembership = []int64{-100}
	ev := base()
	ev.Optional = []int64{-500}
	v := Decide(c, ev)
	if v.Allowed || v.Reason != ReasonJoinRequired || len(v.JoinChats) != 1 || v.JoinChats[0] != -100 {
		t.Fatalf("the mandatory chat decides: %+v", v)
	}
	if len(v.Optional) != 1 || v.Optional[0] != -500 {
		t.Fatalf("the optional chat is shown: %+v", v)
	}
}

func TestAChatBothOptionalAndRequiredIsRequired(t *testing.T) {
	c := deliverable(t)
	c.Gates.RequireMembership = []int64{-100}
	ev := base()
	ev.Optional = []int64{-100, -100}
	v := Decide(c, ev)
	if v.Allowed || len(v.JoinChats) != 1 || len(v.Optional) != 0 {
		t.Fatalf("got %+v", v)
	}
}

func TestOptionalDoesNotChangeTheOrderOfLaterGates(t *testing.T) {
	c := deliverable(t)
	c.Gates.PasswordHash = make([]byte, 64)
	ev := base()
	ev.Optional = []int64{-500}
	if v := Decide(c, ev); v.Reason != ReasonPasswordRequired {
		t.Fatalf("got %+v", v)
	}
}
