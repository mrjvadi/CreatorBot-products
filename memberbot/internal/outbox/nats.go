package outbox

import (
	"context"
	"encoding/json"
	"fmt"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	"github.com/nats-io/nats.go"
)

// Request sends events as NATS requests. An ads that predates confirmations
// answers a request with "null": that counts as taken, which is what a publish
// to it was.
func Request(nc *nats.Conn) Send {
	return func(ctx context.Context, subject string, data []byte) error {
		msg, err := nc.RequestWithContext(ctx, subject, data)
		if err != nil {
			return fmt.Errorf("outbox: %s: %w", subject, err)
		}
		if string(msg.Data) == "null" {
			return nil
		}
		var reply errorsv1.Reply[struct{}]
		if err := json.Unmarshal(msg.Data, &reply); err != nil || reply.Error != nil {
			return ErrLater
		}
		return nil
	}
}
