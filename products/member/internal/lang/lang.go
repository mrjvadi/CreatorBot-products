// Package lang is the member bot's words: one catalogue per language
// (fa.json, en.json), laid over the kit's. Adding a language is adding a file.
package lang

import (
	"embed"
	"log/slog"

	kitlang "github.com/mrjvadi/products/kit/lang"
)

//go:embed *.json
var files embed.FS

// Exceptions are the copy rules that do not fit a message, each with its reason.
//
//go:embed copy-exceptions.txt
var Exceptions string

// New is the bundle of the kit's messages and the member bot's.
func New(log *slog.Logger) (*kitlang.Bundle, error) { return kitlang.New(log, files) }
