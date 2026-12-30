package bot

import (
	"testing"

	"github.com/mrjvadi/products/vpn/internal/botcopy"
)

// A screen the panel offers to an own button must be one the bot can open.
func TestEveryTargetOpens(t *testing.T) {
	for _, s := range botcopy.Registry().Screens {
		if s.Target != "" && screenData(s.ID) == "" {
			t.Errorf("screen %q is offered but has no way in", s.ID)
		}
	}
}
