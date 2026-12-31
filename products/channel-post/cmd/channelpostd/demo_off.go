//go:build !demo

package main

import (
	"context"
	"fmt"

	"github.com/mrjvadi/products/channel-post/internal/app"
)

// demoAdapters refuses in the production build: fake Telegram, static
// plan and mock bus exist only behind the demo build tag.
func demoAdapters() (adapters, error) {
	return adapters{}, fmt.Errorf("DEMO=1 refused in production build; rebuild with -tags demo for the local fake-data demo (fail-closed)")
}

func seedDemo(context.Context, *app.Service, string, int64) {}
