package main

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/mrjvadi/products/kit/payments/payhttp"
	"github.com/mrjvadi/products/vpn/internal/lang"
)

// servePayments mounts /pay/: where a payer's browser comes back to, and where
// a provider and the owner's bank app call. Nothing there is taken on the
// caller's word; a bot with no provider switched on answers «not found».
func servePayments(m *http.ServeMux, live talk, log *slog.Logger) {
	(&payhttp.Public{Engine: live.sell.Engine(), BotUser: live.me.Username, Log: log,
		Text: func(ctx context.Context, key string) string {
			return lang.Pay().Printer(live.speech.Code(ctx)).T(key)
		}}).Register(m)
}

