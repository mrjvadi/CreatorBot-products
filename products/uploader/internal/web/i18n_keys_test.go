package web

import (
	"os/exec"
	"testing"
)

// The panel merges every web/src/i18n/*.ts into one dictionary; a key defined
// twice with different values makes the last merge win silently. The check
// script fails on that (same rule as the platform panel).
func TestI18nNoConflictingKeys(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	cmd := exec.Command(node, "check-i18n.mjs")
	cmd.Dir = "../../web"
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
