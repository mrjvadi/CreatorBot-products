// Package pricing is the price of a composed plan. Pure: amounts are integer
// minor units and nothing goes below zero. Discounts are kit/discount.
package pricing

// Custom is the price of a plan the customer composes: volume and time, each
// at its own price per unit.
func Custom(gb, days int, perGB, perDay int64) int64 {
	return int64(max(gb, 0))*max(perGB, 0) + int64(max(days, 0))*max(perDay, 0)
}
