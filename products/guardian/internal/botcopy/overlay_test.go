package botcopy

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/guardian/internal/texts"
)

var errDown = errors.New("down")

type readOnlyRows struct{ rows }

func (readOnlyRows) SetSetting(context.Context, string, string) error { return errDown }

// A reset that cannot be marked changes nothing and says so; saving words still
// works, and they stay in force.
func TestASecondWriteThatFailsLosesNothing(t *testing.T) {
	ctx := context.Background()
	old := readOnlyRows{rows{texts.KeyWelcome: "قدیمی"}}
	s := overlay(bottext.NewMemStore(time.Now), old)
	change := func(value *string) (string, error) {
		snap, err := s.Load(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.Save(ctx, 1, snap.Version, map[string]bottext.Override{texts.KeyWelcome: {Value: value}})
		if snap, err2 := s.Load(ctx); err2 != nil {
			t.Fatal(err2)
		} else if v := snap.Overrides[texts.KeyWelcome].Value; v != nil {
			return *v, err
		}
		return "", err
	}
	if got, err := change(nil); !errors.Is(err, errDown) || got != "قدیمی" {
		t.Fatalf("reset: %q %v", got, err)
	}
	mine := "تازه"
	if got, err := change(&mine); err != nil || got != mine {
		t.Fatalf("save: %q %v", got, err)
	}
	if old.rows[texts.KeyWelcome] != "قدیمی" {
		t.Fatal("the old row changed")
	}
}
