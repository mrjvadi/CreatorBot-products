package web_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/admin"
)

func infoItem(text string) map[string]any {
	return map[string]any{"config_id": 0, "inbound": "", "host_id": nil, "info": map[string]any{"text": text, "enabled": true}}
}

func TestAPreviewShowsWhatTheAppWill(t *testing.T) {
	r := setup(t)
	texts := []string{"👤 {USERNAME}", "{DATA_USAGE}/{DATA_LIMIT} {DAYS_LEFT}", "{SERVER_IP}", " "}
	out := r.ok(owner, "POST", "/api/subs/info", map[string]any{"texts": texts})["lines"].([]any)
	line := func(i int) map[string]any { return out[i].(map[string]any) }
	if line(0)["name"] != "👤 ali_1234" || line(1)["name"] != "3.2 GB/10 GB 12" {
		t.Fatalf("names: %v", out)
	}
	if !strings.Contains(line(2)["error"].(string), "{SERVER_IP}") || line(2)["name"] != "" || line(3)["error"] == "" {
		t.Fatalf("refusals: %v", out)
	}
}

func TestDisplayLinesAreSavedInOrderAndChecked(t *testing.T) {
	r := setup(t)
	panelLine := r.oneLine()
	body := map[string]any{"name": "a", "enabled": true, "product_ids": []int{},
		"items": []any{infoItem("one"), panelLine, infoItem("two")}}
	sub := r.ok(owner, "POST", "/api/subs", body)["subs"].([]any)[0].(map[string]any)
	items := sub["items"].([]any)
	text := func(i int) any {
		l, ok := items[i].(map[string]any)["info"].(map[string]any)
		if !ok {
			return nil
		}
		return l["text"]
	}
	if len(items) != 3 || text(0) != "one" || text(1) != nil || text(2) != "two" {
		t.Fatalf("order: %v", items)
	}
	many := func(n int) []any {
		out := []any{panelLine}
		for range n {
			out = append(out, infoItem("x"))
		}
		return out
	}
	path := fmt.Sprintf("/api/subs/%v", sub["id"])
	body["items"] = many(10)
	r.ok(owner, "PUT", path, body)
	for what, bad := range map[string][]any{
		"eleven":            many(11),
		"a server variable": {panelLine, infoItem("x {PROTOCOL}")},
		"empty":             {panelLine, infoItem("  ")},
		"two lines":         {panelLine, infoItem("a\nb")},
		"too long":          {panelLine, infoItem(strings.Repeat("a", 129))},
	} {
		body["items"] = bad
		if out := r.refused(owner, "PUT", path, body, 400, ""); out["field"] != "items" {
			t.Errorf("%s: %v", what, out)
		}
	}
}

func TestPreviewingNeedsThePanelsPermission(t *testing.T) {
	r := setup(t)
	r.addAdmin(2, admin.Perms{})
	r.refused(2, "POST", "/api/subs/info", map[string]any{"texts": []string{"x"}}, 403, "forbidden")
}
