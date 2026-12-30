// Package lang is the VPN bot's words: one catalogue per language (fa.json,
// en.json) laid over the kit's. Adding a language is adding a file.
package lang

import (
	"context"
	"embed"
	"strings"
	"sync"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/kit/payments/gateway/drivers"
)

//go:embed *.json
var files embed.FS

// Own is the kit's messages and these.
var Own = kitlang.Embedded(files) //nolint:gochecknoglobals // the embedded files never change

// Pay is the payment engine's own catalogue (kit/payments and its providers).
var Pay = sync.OnceValue(func() *kitlang.Bundle { //nolint:gochecknoglobals // the embedded files never change
	b, err := kitlang.New(nil, payments.Locales(), drivers.Locales())
	if err != nil {
		panic(err) // the embedded files are wrong: every test of the package fails
	}
	return b
})

// Printer writes the language of ctx (kit/lang.With); Persian when it says none.
func Printer(ctx context.Context) kitlang.Printer {
	code, ok := kitlang.From(ctx)
	if !ok {
		code = kitlang.Default
	}
	return Own.Bundle().Printer(code)
}

// T is the message of key in the language of ctx with its {values} filled; a
// declaration takes the unfilled words from Own.FA.
func T(ctx context.Context, key string, values ...kitlang.V) string {
	return Printer(ctx).T(key, values...)
}

const mark = "\x01m:"

// M is a message named now and written later (Say), for words that are chosen
// before the reader's language is at hand: the panel's refusals and labels.
func M(key string) string { return mark + key }

// Say writes s in the language code when M made it; any other string is left
// as it is.
func Say(code, s string) string {
	if key, ok := strings.CutPrefix(s, mark); ok {
		return Own.Bundle().Printer(code).T(key)
	}
	return s
}

// Speaking is ctx in the language code.
func Speaking(ctx context.Context, code string) context.Context { return kitlang.With(ctx, code) }
