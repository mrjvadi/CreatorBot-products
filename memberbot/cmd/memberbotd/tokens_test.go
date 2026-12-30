package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestTokensComeFromTheListAndTheFileWithoutRepeats(t *testing.T) {
	file := filepath.Join(t.TempDir(), "tokens")
	if err := os.WriteFile(file, []byte("3:c\n4:d,\n 1:a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := loadTokens(" 1:a, 2:b ,,", file)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"1:a", "2:b", "3:c", "4:d"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestAMissingTokensFileIsRefusedWithoutQuotingAnyToken(t *testing.T) {
	_, err := loadTokens("1:secret", filepath.Join(t.TempDir(), "nope"))
	if err == nil || !strings.Contains(err.Error(), "MEMBERBOT_TOKENS_FILE") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("err = %v", err)
	}
}

func TestTheOldBotTokenIsAPoolOfOneAndThePoolWinsWhenSet(t *testing.T) {
	if got := (config{BotToken: "9:z"}).poolTokens(); !reflect.DeepEqual(got, []string{"9:z"}) {
		t.Fatalf("fallback: %v", got)
	}
	if got := (config{BotToken: "9:z", Tokens: []string{"1:a"}}).poolTokens(); !reflect.DeepEqual(got, []string{"1:a"}) {
		t.Fatalf("pool: %v", got)
	}
	if got := (config{}).poolTokens(); got != nil {
		t.Fatalf("none: %v", got)
	}
}
