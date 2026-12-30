package panel_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Panel addresses are typed by the bot's owner, and on the restricted network
// only the outgoing server may reach them. So kit/outgoing is the one place a
// transport is made: anything here that dials by itself would go round it.
func TestOnlyTheOutgoingTransportDials(t *testing.T) {
	ownDial := regexp.MustCompile(`http\.Transport\{|net\.Dial|tls\.Dial|http\.DefaultClient|http\.DefaultTransport|http\.(Get|Post|PostForm|Head)\(`)
	client := regexp.MustCompile(`http\.Client\{`)
	// The bot's own client talks to Telegram, which has its own proxy.
	telegram := filepath.Join("cmd", "vpnd", "telegram.go")
	seen := 0
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join("..", "..", dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			text := string(src)
			if found := ownDial.FindString(text); found != "" {
				t.Errorf("%s uses %s: take outgoing.Transport() instead", path, found)
			}
			if client.MatchString(text) && !strings.HasSuffix(path, telegram) {
				seen++
				if !strings.Contains(text, "outgoing.Transport()") {
					t.Errorf("%s makes an HTTP client without outgoing.Transport()", path)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if seen == 0 {
		t.Fatal("no client was found: the check looks in the wrong place")
	}
}
