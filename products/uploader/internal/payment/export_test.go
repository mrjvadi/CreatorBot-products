package payment

import (
	"context"

	"github.com/mrjvadi/products/kit/payments"
)

// Redeliver calls the engine's «it is paid» hook again, as a redelivery does.
func (s *Service) Redeliver(ctx context.Context, p payments.Payment) { orders{s}.Paid(ctx, p) }
