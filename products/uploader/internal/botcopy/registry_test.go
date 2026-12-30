package botcopy

import (
	"context"
	"testing"
)

func TestTheDeclarationIsCorrect(t *testing.T) {
	if err := Registry().Check(); err != nil {
		t.Fatal(err)
	}
}

type settings map[string]string

func (s settings) Setting(_ context.Context, k string) (string, error) { return s[k], nil }

func (s settings) SetSettings(_ context.Context, kv map[string]string) error {
	for k, v := range kv {
		s[k] = v
	}
	return nil
}
