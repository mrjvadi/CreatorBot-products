package main

import (
	"fmt"
	"os"
	"strings"
)

// loadTokens reads the pool's tokens from MEMBERBOT_TOKENS (a comma list) and
// MEMBERBOT_TOKENS_FILE (comma or one per line, the way a secret is mounted).
// Both may be set; repeats are dropped. An unreadable file is an error that
// names the variable, never a token.
func loadTokens(list, file string) ([]string, error) {
	tokens := splitTokens(list)
	if f := strings.TrimSpace(file); f != "" {
		raw, err := os.ReadFile(f)
		if err != nil {
			return nil, fmt.Errorf("config: MEMBERBOT_TOKENS_FILE cannot be read: %w", err)
		}
		tokens = append(tokens, splitTokens(string(raw))...)
	}
	return dedupe(tokens), nil
}

func splitTokens(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' || r == ' ' || r == '\t' })
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range in {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// poolTokens are the tokens memberbotd runs: the pool's, or, when none is set,
// the old single BOT_TOKEN. Empty means no token at all.
func (c config) poolTokens() []string {
	if len(c.Tokens) > 0 {
		return c.Tokens
	}
	if c.BotToken != "" {
		return []string{c.BotToken}
	}
	return nil
}
