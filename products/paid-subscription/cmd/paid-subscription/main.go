//go:build !demo

// Command paid-subscription refuses to start in the production build: real
// platform adapters are not wired yet and Sellable=false until the
// bot's P0s close. The fake-data demo exists only behind the demo
// build tag plus its explicit demo env/flag, on loopback, with
// per-run random secrets: go run -tags demo ./cmd/paid-subscription
package main

import "log"

func main() {
	log.Fatal("paid-subscription: production adapters not wired and sale is closed (Sellable=false); refusing to start (fail-closed)")
}
