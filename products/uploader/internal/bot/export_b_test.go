package bot

import "github.com/mrjvadi/products/uploader/internal/code"

// SetTypedDeleteOver changes the delivery count above which deleting a code
// needs its name typed; the returned function puts the old value back.
func SetTypedDeleteOver(n int) func() {
	old := typedDeleteOver
	typedDeleteOver = n
	return func() { typedDeleteOver = old }
}

// ItemToken exposes the fingerprint the file delete button carries.
func ItemToken(it code.Item) string { return itemToken(it) }

// InputByName finds a registered typed input by the name it was registered under.
func InputByName(name string) (Input, bool) {
	k, ok := pendingKindByName("in." + name)
	if !ok {
		return Input{}, false
	}
	return Input{kind: k}, true
}
