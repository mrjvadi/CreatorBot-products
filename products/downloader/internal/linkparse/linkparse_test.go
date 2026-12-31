package linkparse

import "testing"

func TestParseValid(t *testing.T) {
	for raw, code := range map[string]string{
		"https://www.instagram.com/reel/ABC123xyz/?igsh=track": "ABC123xyz",
		"https://instagram.com/p/ABC123xyz/":                   "ABC123xyz",
		"https://www.instagram.com/some.user/reels/ABC123xyz/": "ABC123xyz",
		"https://m.instagram.com/tv/ABC123xyz":                 "ABC123xyz",
	} {
		l, err := Parse(raw)
		if err != nil || l.Shortcode != code {
			t.Fatalf("%s -> %+v, %v", raw, l, err)
		}
		if l.Canonical != "https://www.instagram.com/"+l.Kind+"/"+code+"/" {
			t.Fatalf("canonical not normalised: %s", l.Canonical)
		}
	}
}

func TestExtractFromText(t *testing.T) {
	l, err := Extract("ببین اینو https://www.instagram.com/reel/ABC123xyz/?x=1 خیلی خوبه")
	if err != nil || l.Shortcode != "ABC123xyz" {
		t.Fatalf("%+v %v", l, err)
	}
}

func TestSSRFAndJunkRejected(t *testing.T) {
	bad := []string{
		"http://www.instagram.com/reel/ABC123xyz/",            // not https
		"https://instagram.com.evil.com/reel/ABC123xyz/",      // lookalike host
		"https://evil.com/reel/ABC123xyz/",                    // other host
		"https://127.0.0.1/reel/ABC123xyz/",                   // IP literal
		"https://169.254.169.254/latest/meta-data/",           // metadata SSRF
		"https://user:pass@www.instagram.com/reel/ABC123xyz/", // userinfo
		"https://www.instagram.com:8443/reel/ABC123xyz/",      // odd port
		"https://www.instagram.com/some.user/",                // profile scrape
		"https://www.instagram.com/stories/some.user/123/",    // stories: out of scope
		"https://www.instagram.com/reel/..%2f..%2fetc/",       // traversal junk
		"https://www.instagram.com/reel/ab/",                  // too short
		"javascript:alert(1)",
		"",
	}
	for _, raw := range bad {
		if _, err := Parse(raw); err == nil {
			t.Fatalf("accepted bad link: %q", raw)
		}
	}
}

func TestValidateCDNURL(t *testing.T) {
	if err := ValidateCDNURL("https://cdn.example.invalid/x.mp4"); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		"http://cdn.example.com/x.mp4",
		"https://127.0.0.1/x.mp4",
		"https://10.0.0.5/x.mp4",
		"https://metadata.internal/x",
		"https://localhost/x",
		"https://user@cdn.example.com/x.mp4",
	} {
		if err := ValidateCDNURL(raw); err == nil {
			t.Fatalf("accepted bad cdn url %q", raw)
		}
	}
}
