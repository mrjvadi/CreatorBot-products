package tg

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	tgagentv1 "github.com/mrjvadi/platform-contracts/tgagent/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
)

// Caller runs one tgagent tool and returns its result object. It is the seam
// the tests replace.
type Caller interface {
	Call(ctx context.Context, account, tool string, args any) (json.RawMessage, error)
}

// callTimeout bounds one call; the daemon's own budget is shorter.
const callTimeout = 25 * time.Second

// NATSCaller calls tgagent over NATS with this service's caller identity.
type NATSCaller struct {
	Conn   *natsx.Conn
	Caller tgagentv1.Caller
}

// Call implements Caller.
func (n NATSCaller) Call(ctx context.Context, account, tool string, args any) (json.RawMessage, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, fmt.Errorf("tg: encode %s args: %w", tool, err)
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	rep, err := natsx.Request[tgagentv1.CallRequest, tgagentv1.CallReply](ctx, n.Conn, tgagentv1.SubjCall,
		tgagentv1.CallRequest{Caller: n.Caller, Account: account, Tool: tool, Args: raw})
	if err != nil {
		return nil, classify(err)
	}
	return rep.Result, nil
}
