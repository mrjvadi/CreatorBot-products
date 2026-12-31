// Package nilscope is the scoped Nil/support boundary: Nil sees only
// the same customer, bot, page and scoped logs. Extraction of tokens,
// keys, other customers' data or internal infra is denied, and any
// reply/action needs human approval. This is a guard, not a claim that
// a live Nil is connected.
package nilscope

import (
	"errors"
	"regexp"
	"strings"
)

var ErrDenied = errors.New("kit/nilscope: denied")

type Scope struct {
	InstanceID string
	Product    string
	Page       string
}

type Request struct {
	Scope          Scope  // scope Nil is operating in (from session)
	TargetInstance string // instance the request asks about; "" = same
	Fields         []string
	Action         string // "" | "suggest" | "send_reply" | "act"
	HumanApproved  bool
}

var bannedFields = map[string]bool{
	"token": true, "bot_token": true, "secret": true, "api_key": true,
	"password": true, "private_key": true, "other_customer": true,
	"server": true, "edge": true, "infra": true, "balance_write": true,
}

func Authorize(r Request) error {
	if r.Scope.InstanceID == "" || r.Scope.Product == "" {
		return ErrDenied
	}
	if r.TargetInstance != "" && r.TargetInstance != r.Scope.InstanceID {
		return ErrDenied // cross-customer extraction
	}
	for _, f := range r.Fields {
		if bannedFields[strings.ToLower(strings.TrimSpace(f))] {
			return ErrDenied
		}
	}
	if (r.Action == "send_reply" || r.Action == "act") && !r.HumanApproved {
		return ErrDenied
	}
	return nil
}

var secretLike = regexp.MustCompile(`(?i)(token|secret|api[_-]?key|password)\s*[:=]\s*\S+`)

// Redact strips secret-looking values from scoped logs before Nil sees them.
func Redact(s string) string { return secretLike.ReplaceAllString(s, "$1=[redacted]") }
