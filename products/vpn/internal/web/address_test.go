package web_test

import (
	"fmt"
	"testing"
)

// The rig's public address is https://shop.example.com.
func TestTheBotsOwnAddressIsRefusedAsAServerAddress(t *testing.T) {
	r := setup(t)
	for field, v := range map[string]string{"link_host": "shop.example.com", "sub_base_url": "https://Shop.example.com/sub"} {
		body := marzban("de-" + field)
		body[field] = v
		out := r.refused(owner, "POST", "/api/panels", body, 400, "invalid")
		if out["field"] != field {
			t.Fatal(field, out)
		}
	}
	p := r.ok(owner, "POST", "/api/panels", marzban("de-1"))["panel"].(map[string]any)
	id := int(p["id"].(float64))
	body := marzban("de-1")
	delete(body, "kind")
	body["link_host"] = "shop.example.com"
	r.refused(owner, "PUT", fmt.Sprintf("/api/panels/%d", id), body, 400, "invalid")

	// The same goes for the address of a host of an inbound.
	out := r.refused(owner, "POST", "/api/configs/1/hosts", host(map[string]any{"address": []string{"SHOP.example.com"}}), 400, "invalid")
	if out["field"] != "address" {
		t.Fatal(out)
	}

	list := r.ok(owner, "GET", "/api/panels", nil)
	if list["public_url"] != "https://shop.example.com" || list["page_on"] != false {
		t.Fatal(list)
	}
}
