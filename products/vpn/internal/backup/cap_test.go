package backup

import (
	"errors"
	"testing"
)

func TestTheFileCannotGrowPastItsLimit(t *testing.T) {
	l := &limited{max: 4}
	if _, err := l.Write([]byte("abcd")); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Write([]byte("e")); !errors.Is(err, ErrTooBig) || l.buf.Len() != 4 {
		t.Fatal(err)
	}
}
