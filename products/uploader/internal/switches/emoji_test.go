package switches_test

import (
	"context"
	"testing"

	"github.com/mrjvadi/products/kit/features/emojitest"
	"github.com/mrjvadi/products/uploader/internal/switches"
)

type settings map[string]string

func (s settings) SettingsByKeys(_ context.Context, keys []string) (map[string]string, error) {
	out := map[string]string{}
	for _, k := range keys {
		if v, ok := s[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

func (s settings) SetSetting(_ context.Context, k, v string) error { s[k] = v; return nil }

func TestSwitchingCustomEmojiOffStopsTheRewriting(t *testing.T) {
	sw, err := switches.New(settings{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	emojitest.Switched(t, sw)
}
