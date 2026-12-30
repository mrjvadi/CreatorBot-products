package jobs

import (
	"fmt"
	"slices"
	"sync"

	"github.com/mrjvadi/products/promo/internal/banner"
)

// Refusals remembers which running campaigns the planner turned away because
// their repeats would take more of Telegram's rate than the bot may spend, and
// says why in words the panel shows. Safe for concurrent use.
type Refusals struct {
	mu  sync.Mutex
	why map[int32]string
}

// Why is the reason a campaign is refused, "" when it is not.
func (r *Refusals) Why(campaign int32) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.why[campaign]
}

func (r *Refusals) set(m map[int32]string) {
	r.mu.Lock()
	r.why = m
	r.mu.Unlock()
}

// admit decides which of the running campaigns may plan sends: loads are
// added in campaign order, so the older campaign keeps its place and the one
// that does not fit is refused, with the numbers in its reason.
func admit(plans []Plan) (ok []Plan, why map[int32]string) {
	order := slices.Clone(plans)
	slices.SortFunc(order, func(a, b Plan) int { return int(a.Campaign.ID) - int(b.Campaign.ID) })
	loads := make([]float64, len(order))
	for i, p := range order {
		loads[i] = banner.CampaignLoad(p.Campaign, p.Banners, len(p.Chats))
	}
	refused, total := banner.FitBudget(loads)
	why = map[int32]string{}
	for i, p := range order {
		if !refused[i] {
			ok = append(ok, p)
			continue
		}
		why[p.Campaign.ID] = fmt.Sprintf("repeats in %d channels need %.0f calls a minute; %.0f of %d are already taken",
			len(p.Chats), loads[i], total, banner.RepeatCallsGlobalMinute)
	}
	return ok, why
}
