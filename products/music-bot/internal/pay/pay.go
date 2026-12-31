// Package pay is intentionally empty of implementation: payments go
// only through the shared kit/payments module and money/balances are
// controlled by botpay (whole system on TON; an Iranian customer
// pays card-to-card inside botpay to buy TON). This bot only reads
// its plan/subscription state. No per-bot payment code, ever.
package pay
