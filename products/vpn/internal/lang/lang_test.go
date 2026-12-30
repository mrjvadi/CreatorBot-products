package lang_test

import (
	"testing"

	"github.com/mrjvadi/products/vpn/internal/lang"
)

func TestTheFilesAgree(t *testing.T) {
	if err := lang.Own.Bundle().Check(); err != nil {
		t.Fatal(err)
	}
}
