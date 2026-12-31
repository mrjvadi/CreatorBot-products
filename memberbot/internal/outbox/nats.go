package outbox

import (
	"context"
	"encoding/json"
	"fmt"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
)

// Request sends events as signed NATS requests and verifies the signed
// confirmation (LAW-SECCLOSE-01/02). An unsigned "null" no longer counts as
// taken: only a verified reply confirms delivery.
func Request(conn *natsx.Conn) Send {
	return func(ctx context.Context, subject string, data []byte) error {
		signed, err := conn.SignDelivery(subject, data)
		if err != nil {
			return fmt.Errorf("outbox: sign %s: %w", subject, err)
		}
		msg, err := conn.Raw().RequestWithContext(ctx, subject, signed)
		if err != nil {
			return fmt.Errorf("outbox: %s: %w", subject, err)
		}
		_, body, err := conn.VerifyDelivery(ctx, subject+"#reply", msg.Data)
		if err != nil {
			return ErrLater
		}
		if string(body) == "null" {
			return nil
		}
		var reply errorsv1.Reply[struct{}]
		if err := json.Unmarshal(body, &reply); err != nil || reply.Error != nil {
			return ErrLater
		}
		return nil
	}
}
