//go:build !demo

// Command ai-credit refuses to start in the production build: real
// platform adapters are not wired yet and Sellable=false until the
// bot's P0s close. The fake-data demo exists only behind the demo
// build tag plus its explicit demo env/flag, on loopback, with
// per-run random secrets: go run -tags demo ./cmd/ai-credit
package main

import "log"

func main() {
	log.Fatal("ai-credit: production adapters not wired and sale is closed (Sellable=false); refusing to start (fail-closed)")
}
