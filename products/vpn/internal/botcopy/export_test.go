package botcopy

import "github.com/mrjvadi/products/kit/bottext"

// Overlay is the store a Copy reads through, for the tests of what carries over.
func Overlay(src Source) bottext.Store { return newStore(src) }
