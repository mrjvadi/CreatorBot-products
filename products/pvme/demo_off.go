//go:build !demo

package main

import (
	"fmt"

	"github.com/mrjvadi/products/pvme/internal/pvme"
)

func checkDemo(string) error {
	return fmt.Errorf("PVME_DEMO=1 refused in production build; rebuild with -tags demo (fail-closed)")
}

func seedDemo(*pvme.Store) {}
