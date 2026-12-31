package subpage

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func on(context.Context) bool  { return true }
func off(context.Context) bool { return false }

// The page lists what the feed of the same link gives, each with its name.
func TestThePageListsTheConfigs(t *testing.T) {
	h, _ := rig(t, nil)
	h.ShowConfigs = on
	body := get(h, "/s/"+tokOK, browser).Body.String()
	for _, want := range []string{"vless://u@h.example.com:443?type=ws&amp;security=tls#one", "trojan://p@t.example.com:443#two", ">one<", ">two<", `id="all"`} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	h.ShowConfigs = off
	if body = get(h, "/s/"+tokOK, browser).Body.String(); strings.Contains(body, "vless://") {
		t.Error("switched off, the configs are still on the page")
	}
}

// The panel being down hides the list, says so, and keeps the rest.
func TestThePageOpensWhileThePanelIsDown(t *testing.T) {
	h, _ := rig(t, func(context.Context, string, string, bool, string, func(string) error) ([]byte, error) {
		return nil, errors.New("dial " + panelURL)
	})
	h.ShowConfigs = on
	w := get(h, "/s/"+tokOK, browser)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, `id="lk"`) || !strings.Contains(body, View{Lang: "fa"}.t("configs_down")) {
		t.Errorf("%d: the page must open and say the list is not available", w.Code)
	}
	if strings.Contains(body, "secret-host") {
		t.Error("the panel's address reached the page")
	}
}

func TestConfigLines(t *testing.T) {
	vm := "vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"ps":"آلمان <b>","add":"a.example.com"}`))
	got := ConfigLines([]string{"#profile-web-page-url: https://panel.example", "https://panel.example/x",
		"vless://00000000-0000-4000-8000-000000000007@127.0.0.1:1?encryption=none&security=none&type=tcp#demo", vm,
		"hysteria2://p@h.example.com:443#%D8%AA%D8%B1%DA%A9%DB%8C%D9%87", "vless://u@h.example.com:443"})
	want := [][2]string{{"demo", "VLESS"}, {"آلمان <b>", "VMess"}, {"ترکیه", "Hysteria2"}, {"VLESS 4", "VLESS"}}
	if len(got) != len(want) {
		t.Fatalf("%d lines: %+v", len(got), got)
	}
	if !got[0].Display || got[1].Display {
		t.Fatalf("display mark: %+v", got)
	}
	for i, w := range want {
		if got[i].Name != w[0] || got[i].Protocol != w[1] {
			t.Errorf("line %d = %q %q, want %v", i, got[i].Name, got[i].Protocol, w)
		}
	}
	out, err := Render(View{Lang: "fa", Link: "https://example.com/s/x", ShowConfigs: true, Configs: got})
	if err != nil || strings.Contains(string(out), "<b>") && strings.Contains(string(out), "آلمان <b>") {
		t.Error("a config's name must be escaped", err)
	}
}
