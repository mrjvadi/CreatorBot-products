package botcopy

import (
	"testing"

	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/guardian/internal/lang"
)

// The copy check of rules/22-bot-ux.md §11.9 and completeness, every language.
func TestTheCataloguesPass(t *testing.T) {
	bundle, err := lang.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := bundle.Check(); err != nil {
		t.Fatal(err)
	}
	if err := bottext.CheckLanguages(Registry(), bundle); err != nil {
		t.Fatal(err)
	}
	for _, f := range bottext.Review(Registry(), bundle, lang.Exceptions) {
		t.Error(f)
	}
}
