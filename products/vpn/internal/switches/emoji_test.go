package switches_test

import (
	"context"
	"testing"

	"github.com/mrjvadi/products/kit/features/emojitest"
	"github.com/mrjvadi/products/vpn/internal/switches"
)

type settings map[string]string

func (s settings) Settings(context.Context) (map[string]string, error) { return s, nil }

func (s settings) SetSetting(_ context.Context, k, v string) error { s[k] = v; return nil }

func TestSwitchingCustomEmojiOffStopsTheRewriting(t *testing.T) {
	sw, err := switches.New(settings{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	emojitest.Switched(t, sw)
}
