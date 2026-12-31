package store

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// LAW-BOT-VPN-08: this bot's identity is its own instance credential from
// the host environment. No shared platform secret may enter its code path
// under any name, and the bus is reached only through kit/plantype with a
// per-instance NKey; the scan is self-testing so it cannot silently rot.
var forbiddenIdentity = []*regexp.Regexp{
	regexp.MustCompile(`SERVICE_HMAC_SECRET`),
	regexp.MustCompile(`SHARED_SECRET|MASTER_SECRET|PLATFORM_SECRET|PLATFORM_HMAC|HMAC_SECRET|SHARED_HMAC`),
	regexp.MustCompile(`nats-io/nats\.go`),
	regexp.MustCompile(`(?i)(secret|password|token)\s*:=?\s*"[A-Za-z0-9+/=_-]{24,}"`),
}

func scanIdentity(src string) bool {
	for _, re := range forbiddenIdentity {
		if re.MatchString(src) {
			return true
		}
	}
	return false
}

func TestNoSharedSecretInVPNCodePath(t *testing.T) {
	// Self-test: a planted violation is caught.
	for _, planted := range []string{
		`const x = "SERVICE_HMAC_SECRET"`,
		`os.Getenv("PLATFORM_HMAC")`,
		`import "github.com/nats-io/nats.go"`,
		`token := "abcdefghijklmnopqrstuvwxyz0123456789"`,
	} {
		if !scanIdentity(planted) {
			t.Fatalf("scan does not catch planted %q", planted)
		}
	}
	roots := []string{filepath.Join("..", ".."), filepath.Join("..", "..", "..", "kit", "outgoing")}
	seen := 0
	for _, root := range roots {
		err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				if info != nil && info.IsDir() && (info.Name() == "web" || info.Name() == "webapp" || info.Name() == "node_modules") {
					return filepath.SkipDir
				}
				return err
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			seen++
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if scanIdentity(string(b)) {
				t.Errorf("%s carries a shared secret or bus client", path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if seen == 0 {
		t.Fatal("scan saw no files")
	}
}
