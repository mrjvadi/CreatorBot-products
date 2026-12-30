// Package lang is the uploader's message files. Only the texts added since the
// kit/lang layout are here; the older ones are still in Go.
package lang

import (
	"embed"
	"sync"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/kit/payments/gateway/drivers"
)

//go:embed *.json
var files embed.FS

// Own is the kit's messages and these.
var Own = kitlang.Embedded(files) //nolint:gochecknoglobals // the embedded files never change

// Pay are the shared payment engine's texts: its own and its gateways'.
var Pay = sync.OnceValue(func() *kitlang.Bundle { //nolint:gochecknoglobals // the embedded files never change
	b, err := kitlang.New(nil, payments.Locales(), drivers.Locales())
	if err != nil {
		panic(err) // the embedded files are wrong: every test of the package fails
	}
	return b
})
