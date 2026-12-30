package main

import "testing"

func TestAppBaseNeedsAPublicHTTPSDomain(t *testing.T) {
	for _, c := range []struct{ addr, url, want string }{
		{":8082", "https://shop.example.com/", "https://shop.example.com/app/"},
		{"", "https://shop.example.com", ""},
		{":8082", "", ""},
		{":8082", "http://shop.example.com", ""},
		{":8082", "https://10.0.0.1", ""},
	} {
		if got := appBase(c.addr, c.url); got != c.want {
			t.Errorf("appBase(%q, %q) = %q, want %q", c.addr, c.url, got, c.want)
		}
	}
}
