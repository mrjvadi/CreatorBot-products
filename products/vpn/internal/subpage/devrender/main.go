// Command devrender draws the subscription page from a JSON request on stdin
// and writes the HTML to stdout. It exists for the panel's screenshot
// harness (web/dev), so the fixtures show the real renderer, not a copy.
package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"time"

	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/subpage"
)

type request struct {
	Style   subpage.Style `json:"style"`
	Lang    string        `json:"lang"`
	Status  string        `json:"status"`
	Preview bool          `json:"preview"`
	Logo    string        `json:"logo"` // a data: URI, or ""
	Used    int64         `json:"used"`
	Volume  int64         `json:"volume"`
	Days    int           `json:"days"`
}

func main() {
	var q request
	if err := json.NewDecoder(os.Stdin).Decode(&q); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	exp := now.Add(time.Duration(q.Days)*24*time.Hour + time.Hour)
	v := subpage.View{Style: q.Style, Lang: q.Lang, Title: lang.Own.FA("web.subpage.sample_plan"), Status: q.Status, Used: q.Used, Volume: q.Volume,
		ExpiresAt: &exp, Now: now, Link: "https://vpn.example.com/s/Qm3xV9tK2pLr8WaYh5NcD7sEfJb4TzUg", Preview: q.Preview,
		ShowConfigs: true, Configs: subpage.SampleConfigs(),
		LogoSrc: template.URL(q.Logo)} //nolint:gosec // the screenshot harness supplies it
	if !q.Preview {
		v.LangSwitch = "?lang=en"
	}
	out, err := subpage.Render(v)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	_, _ = os.Stdout.Write(out)
}
