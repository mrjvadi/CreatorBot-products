// Package tg is mediaarchive's way to act through a tgagent account: a typed
// wrapper over the call subject, and the one place that decides whether a
// failed write may still have happened.
package tg

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/nats-io/nats.go"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	tgagentv1 "github.com/mrjvadi/platform-contracts/tgagent/v1"
)

// Tool error codes (tgagent's toolerr) plus two this package adds for failures
// of the transport itself.
const (
	CodeFloodWait     = "flood_wait"
	CodePolicyRefused = "policy_refused"
	CodeTimeout       = "timeout"
	CodeTelegram      = "telegram_error"
	CodeNotFound      = "not_found"
	// CodeNotReached — the request never left: nobody serves the subject.
	CodeNotReached = "not_reached"
	// CodeUnavailable — the transport failed; the call may have been served.
	CodeUnavailable = "unavailable"
)

// Error is a failed tool call.
type Error struct {
	Code       string
	Message    string
	RetryAfter time.Duration
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// MaybeExecuted says whether a write that failed this way may still have
// happened. Telegram rejecting the request, a policy refusal or a flood wait
// mean it did not; a timeout or a broken transport mean nobody knows, and a
// write must then never be repeated.
func (e *Error) MaybeExecuted() bool {
	switch e.Code {
	case CodeTimeout, CodeUnavailable, tgagentv1.ReasonTelegramUnreachable, "internal", "":
		return true
	}
	return false
}

// IsFlood reports a flood wait and how long to wait.
func IsFlood(err error) (time.Duration, bool) {
	var e *Error
	if errors.As(err, &e) && e.Code == CodeFloodWait {
		return e.RetryAfter, true
	}
	return 0, false
}

// IsProtected reports that Telegram refused to forward because the source
// forbids it. It is never worked around.
func IsProtected(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == CodeTelegram && strings.Contains(strings.ToUpper(e.Message), "FORWARDS_RESTRICTED")
}

// MaybeExecuted reports whether err is a failure after which a write may have
// happened. A nil or foreign error is treated as "may have", the safe side.
func MaybeExecuted(err error) bool {
	var e *Error
	if errors.As(err, &e) {
		return e.MaybeExecuted()
	}
	return true
}

// classify turns what natsx returns into an *Error.
func classify(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, nats.ErrNoResponders) {
		return &Error{Code: CodeNotReached, Message: "tgagent is not serving the call subject"}
	}
	e := &Error{Code: errorsv1.Reason(err), Message: "request failed"}
	var ee *errorsv1.Error
	if errors.As(err, &ee) {
		e.Message = ee.Message
		if n, perr := strconv.Atoi(ee.Details[tgagentv1.DetailRetryAfter]); perr == nil {
			e.RetryAfter = time.Duration(n) * time.Second
		}
	}
	if e.Code != "" {
		return e
	}
	switch errorsv1.CodeOf(err) {
	case errorsv1.CodeDeadlineExceeded:
		e.Code = CodeTimeout
	case errorsv1.CodeUnavailable:
		e.Code = CodeUnavailable
	default:
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			e.Code = CodeTimeout
		} else {
			e.Code = "internal"
		}
	}
	return e
}
