package uitest

import (
	"regexp"
	"sort"
	"strings"
)

// Inventory is what docs/bot-ux-spec.md section 1 promises the bot still has:
// every command of table 1.1 and every callback prefix of table 1.2.
type Inventory struct {
	Commands []string // lowercase names without the slash, sorted
	Prefixes []string // callback prefixes with the colon ("fd:"), sorted
}

var (
	backtickRE = regexp.MustCompile("`([^`]+)`")
	cmdNameRE  = regexp.MustCompile(`^/([a-z][a-z0-9_]*)`)
	prefixRE   = regexp.MustCompile(`^([a-z]+:)`)
)

// ParseInventory reads the two tables of the spec. Rows whose command ends in
// «*» (the test-only /regtest_*) are skipped.
func ParseInventory(md string) Inventory {
	cmds, prefixes := map[string]bool{}, map[string]bool{}
	section := ""
	for _, line := range strings.Split(md, "\n") {
		switch {
		case strings.HasPrefix(line, "### 1.1"):
			section = "cmd"
			continue
		case strings.HasPrefix(line, "### 1.2"):
			section = "cb"
			continue
		case strings.HasPrefix(line, "### ") || strings.HasPrefix(line, "## "):
			section = ""
			continue
		}
		if section == "" || !strings.HasPrefix(line, "|") {
			continue
		}
		// an escaped pipe (\|) is text inside a cell, not a cell border
		cells := strings.Split(strings.ReplaceAll(line, `\|`, "\x00"), "|")
		if len(cells) < 3 {
			continue
		}
		for _, m := range backtickRE.FindAllStringSubmatch(cells[1], -1) {
			span := strings.TrimSpace(m[1])
			if strings.Contains(span, "*") && section == "cmd" {
				continue
			}
			switch section {
			case "cmd":
				if n := cmdNameRE.FindStringSubmatch(span); n != nil {
					cmds[n[1]] = true
				}
			case "cb":
				if p := prefixRE.FindStringSubmatch(span); p != nil {
					prefixes[p[1]] = true
				}
			}
		}
	}
	return Inventory{Commands: keys(cmds), Prefixes: keys(prefixes)}
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
