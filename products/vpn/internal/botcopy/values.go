package botcopy

import (
	"context"
	"time"

	"github.com/mrjvadi/products/kit/bottext"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/texts"
)

// ServiceValues are what a text may say about one service at now, written in
// the language of ctx: the reader's.
func ServiceValues(ctx context.Context, s store.Service, now time.Time) bottext.Values {
	loc := s.LocationLabel
	if loc == "" {
		loc = "—"
	}
	days := ""
	if s.ExpiresAt != nil && s.ExpiresAt.After(now) {
		days = texts.Days(ctx, int(s.ExpiresAt.Sub(now).Hours()/24))
	}
	return bottext.Values{
		"service":   s.ProductTitle,
		"status":    texts.StatusLabel(ctx, s.Status, s.ExpiresAt, now),
		"location":  loc,
		"usage":     texts.Usage(ctx, s.UsedBytes, s.VolumeBytes),
		"volume":    texts.Volume(ctx, s.VolumeBytes),
		"days_left": texts.DaysLeft(ctx, s.ExpiresAt, now),
		"days":      days,
		"account":   s.Username,
	}
}

// Percent is a share as a customer reads it.
func Percent(ctx context.Context, n int64) string {
	return lang.T(ctx, "value.percent", kitlang.V{"n": lang.Printer(ctx).Int(n)})
}
