// Package ai is the boundary to the outside AI provider.
//
// Only the interface lives here, plus a deterministic mock. No real
// provider, account or API key is wired in this build: in production
// the platform's central ai-gateway holds the provider keys and bots
// reach it over NATS (subject ai.request), so a leaked customer
// container never exposes a provider account.
package ai

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/mrjvadi/products/ai-credit/internal/model"
)

// Message is one conversation turn.
type Message struct {
	Role string // "user" | "assistant"
	Text string
}

// Request is one provider call, already credit-reserved by the caller.
// Token ceilings come from the tier spec and are hard limits.
type Request struct {
	InstanceID      string
	Tier            model.Tier
	History         []Message
	Prompt          string
	MaxInputTokens  int
	MaxOutputTokens int
}

// Response is the provider answer plus usage metadata for the cost book.
// Prompt/answer text is never written to usage logs.
type Response struct {
	Text               string
	InputTokens        int
	OutputTokens       int
	ActualCostMicroUSD int64
}

var (
	// ErrProvider means the provider failed or timed out: refund.
	ErrProvider = errors.New("ai: provider unavailable")
	// ErrContentBlocked means input or output filtering refused: refund.
	ErrContentBlocked = errors.New("ai: content blocked")
	// ErrTooLong means the prompt exceeds the tier input ceiling.
	ErrTooLong = errors.New("ai: input too long")
)

// Provider is what the service calls after a successful reservation.
// Implementations: Mock (here), NATS gateway client (production).
type Provider interface {
	Complete(ctx context.Context, req Request) (Response, error)
}

// EstimateTokens is a rough, conservative token estimate used only for
// ceiling checks before reserving (provider billing uses real usage).
func EstimateTokens(s string) int {
	n := len([]rune(s))
	return n/3 + 1
}

// TrimHistory cuts conversation history to the tier input ceiling,
// keeping the newest turns. The prompt itself is never trimmed away.
func TrimHistory(history []Message, prompt string, maxInputTokens int) []Message {
	budget := maxInputTokens - EstimateTokens(prompt)
	if budget <= 0 {
		return nil
	}
	var kept []Message
	for i := len(history) - 1; i >= 0; i-- {
		cost := EstimateTokens(history[i].Text)
		if cost > budget {
			break
		}
		budget -= cost
		kept = append([]Message{history[i]}, kept...)
	}
	return kept
}

// blockedPhrases is a tiny local stand-in for the platform content
// filter (provider filter + platform rules in production). The owner
// can only make filtering stricter, never weaker.
var blockedPhrases = []string{"__blocked__"}

// FilterInput refuses clearly disallowed input before any provider call.
func FilterInput(prompt string) error {
	low := strings.ToLower(prompt)
	for _, p := range blockedPhrases {
		if strings.Contains(low, p) {
			return ErrContentBlocked
		}
	}
	return nil
}

// FilterOutput refuses a disallowed answer before it is shown.
func FilterOutput(text string) error {
	low := strings.ToLower(text)
	for _, p := range blockedPhrases {
		if strings.Contains(low, p) {
			return ErrContentBlocked
		}
	}
	return nil
}

// Mock is a deterministic fake provider for tests and demo mode.
// It counts calls so tests can prove fail-closed behaviour
// (no credit => zero provider calls).
type Mock struct {
	Calls      atomic.Int64
	HistoryLen atomic.Int64 // history size of the last request (tests)
	Fail       bool         // simulate provider failure
	Blocked    bool         // simulate output filtering
}

func (m *Mock) Complete(_ context.Context, req Request) (Response, error) {
	m.Calls.Add(1)
	m.HistoryLen.Store(int64(len(req.History)))
	if m.Fail {
		return Response{}, ErrProvider
	}
	if m.Blocked {
		return Response{}, ErrContentBlocked
	}
	in := EstimateTokens(req.Prompt)
	for _, h := range req.History {
		in += EstimateTokens(h.Text)
	}
	var text string
	switch req.Tier {
	case model.TierImage:
		text = fmt.Sprintf("🎨 [mock image] %s", req.Prompt)
	case model.TierChatPro:
		text = fmt.Sprintf("[mock pro] پاسخ نمونه به: %s", req.Prompt)
	default:
		text = fmt.Sprintf("[mock] پاسخ نمونه به: %s", req.Prompt)
	}
	out := EstimateTokens(text)
	// Fake actual cost: well under the worst-case ceiling.
	cost := int64(in+out) * 2
	return Response{Text: text, InputTokens: in, OutputTokens: out, ActualCostMicroUSD: cost}, nil
}
