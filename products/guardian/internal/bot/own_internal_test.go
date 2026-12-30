package bot

import (
	"testing"

	"github.com/mrjvadi/products/guardian/internal/botcopy"
)

// A screen the panel offers to an own button must be one the bot can open.
func TestEveryTargetOpens(t *testing.T) {
	targets := 0
	for _, s := range botcopy.Registry().Screens {
		if s.Target == "" {
			continue
		}
		targets++
		if screenCommand(s.ID) == "" {
			t.Errorf("screen %q is offered but has no way in", s.ID)
		}
	}
	if targets == 0 {
		t.Error("no targets")
	}
}
