package banner

import linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

// Template is what a banner template keeps: everything but the content.
type Template struct {
	KeepAsLast     bool       `json:"keep_as_last"`
	Pin            bool       `json:"pin"`
	DeletePrevious bool       `json:"delete_previous"`
	Buttons        [][]Button `json:"buttons"`
	ReplyMinutes   []int      `json:"reply_minutes"`
}

// CampaignTemplate is what a campaign template keeps: the timing, not the
// banners or the targets.
type CampaignTemplate struct {
	Windows         []linkv1.Window `json:"windows"`
	IntervalMinutes int             `json:"interval_minutes"`
	Order           Order           `json:"order"`
	RotationMinutes int             `json:"rotation_minutes"`
	DeleteAfterMins int             `json:"delete_after_minutes"`
	MinMembers      int             `json:"min_member_count"`
}

// NonNil makes the lists empty rather than absent, so a saved template always
// reads back as lists.
func (t *Template) NonNil() {
	if t.Buttons == nil {
		t.Buttons = [][]Button{}
	}
	if t.ReplyMinutes == nil {
		t.ReplyMinutes = []int{}
	}
}

// NonNil makes the windows an empty list rather than absent.
func (t *CampaignTemplate) NonNil() {
	if t.Windows == nil {
		t.Windows = []linkv1.Window{}
	}
}

// Validate checks a banner template as a banner spec would be checked.
func (t Template) Validate() error {
	_, err := Spec{Name: "x", Buttons: t.Buttons, Replies: t.replies()}.Normalize()
	return err
}

func (t Template) replies() []ReplySpec {
	out := make([]ReplySpec, len(t.ReplyMinutes))
	for i, m := range t.ReplyMinutes {
		out[i] = ReplySpec{Message: 1, Minutes: m}
	}
	return out
}

// Validate checks a campaign template as a campaign spec would be checked.
func (t CampaignTemplate) Validate() error {
	_, err := CampaignSpec{Name: "x", Windows: t.Windows, IntervalMinutes: t.IntervalMinutes, Order: t.Order,
		RotationMinutes: t.RotationMinutes, DeleteAfterMins: t.DeleteAfterMins, MinMembers: t.MinMembers}.Normalize()
	return err
}

// Apply fills a campaign spec with the template's timing.
func (t CampaignTemplate) Apply(s CampaignSpec) CampaignSpec {
	s.Windows, s.IntervalMinutes, s.Order = t.Windows, t.IntervalMinutes, t.Order
	s.RotationMinutes, s.DeleteAfterMins, s.MinMembers = t.RotationMinutes, t.DeleteAfterMins, t.MinMembers
	return s
}

// Apply fills a banner spec with the template's flags and buttons. The
// reply messages themselves belong to the banner, not the template.
func (t Template) Apply(s Spec) Spec {
	s.KeepAsLast, s.Pin, s.DeletePrevious, s.Buttons = t.KeepAsLast, t.Pin, t.DeletePrevious, t.Buttons
	return s
}
