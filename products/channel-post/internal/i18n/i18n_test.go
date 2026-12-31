package i18n_test

import (
	"testing"

	"github.com/mrjvadi/products/channel-post/internal/i18n"
)

// fa and en must have exactly the same keys: neither is a second-class UI.
func TestKeyParity(t *testing.T) {
	fa, en := i18n.Keys(i18n.FA), i18n.Keys(i18n.EN)
	if len(fa) != len(en) {
		t.Fatalf("fa=%d en=%d keys", len(fa), len(en))
	}
	enSet := map[string]bool{}
	for _, k := range en {
		enSet[k] = true
	}
	for _, k := range fa {
		if !enSet[k] {
			t.Fatalf("key %s missing in en", k)
		}
		if i18n.T(i18n.FA, k) == "" || i18n.T(i18n.EN, k) == "" {
			t.Fatalf("key %s empty", k)
		}
	}
}
