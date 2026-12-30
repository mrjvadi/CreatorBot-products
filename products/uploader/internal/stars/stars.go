// Package stars is a thin alias of products/kit/stars, where the code moved
// so the VPN bot can share it. The uploader keeps importing this path until
// its call sites are switched (a mechanical follow-up).
package stars

import "github.com/mrjvadi/products/kit/stars"

type (
	PreCheckout = stars.PreCheckout
	Paid        = stars.Paid
	Sink        = stars.Sink
	Sniffer     = stars.Sniffer
	API         = stars.API
	Telegram    = stars.Telegram
)

// NewAPI builds a client; see kit/stars.
var NewAPI = stars.NewAPI
