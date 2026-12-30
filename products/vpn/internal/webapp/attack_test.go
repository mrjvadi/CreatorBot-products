package webapp_test

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/switches"
)

func TestLaunchData(t *testing.T) {
	r := newRig(t)
	now := r.clock()
	good := launch(botToken, alice, now)
	for name, data := range map[string]string{
		"other bot":    launch("999:other", alice, now),
		"changed user": strings.Replace(good, "7000000007", "7000000666", 1),
		"old":          launch(botToken, alice, now.Add(-2*time.Hour)),
		"future":       launch(botToken, alice, now.Add(time.Hour)),
		"duplicated":   good + "&user=%7B%22id%22%3A1%7D",
		"no hash":      "auth_date=1&user=%7B%22id%22%3A1%7D",
		"empty":        "",
	} {
		got := r.send("POST", "session", "", map[string]string{"init_data": data})
		if got.status != http.StatusUnauthorized || got.code() != "bad_init_data" || got.body["token"] != nil {
			t.Errorf("%s: %d %s", name, got.status, got.raw)
		}
	}
	r.expect(r.send("POST", "session", "", `{"init_data":"x","user_id":1}`), 400, "bad_request")
	r.expect(r.send("POST", "session", "", strings.Repeat("a", 70<<10)), 400, "bad_request")
}

func TestForgedTokens(t *testing.T) {
	r := newRig(t)
	token := r.login(alice)
	payload, sig, _ := strings.Cut(token, ".")
	forged := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%d.%d", eve, r.clock().Add(time.Hour).Unix()))) + "." + sig
	for name, bad := range map[string]string{"none": "", "junk": "junk", "no signature": payload + ".", "other user": forged} {
		if got := r.send("GET", "home", bad, nil); got.status != http.StatusUnauthorized {
			t.Errorf("%s: %d %s", name, got.status, got.raw)
		}
	}
	r.tick(3 * time.Hour)
	r.expect(r.send("GET", "home", token, nil), 401, "unauthorized")
}

// Every route with an id answers somebody else's as unknown, and changes nothing.
func TestSomebodyElsesThings(t *testing.T) {
	r := newRig(t)
	r.set("card_number", "6037990000000000")
	r.set("extra_gb_price", "100")
	r.fund(alice, 5000)
	r.fund(eve, 5000)
	paid := r.order(alice, "alice-paid-1")
	r.expect(r.as(alice, "POST", fmt.Sprintf("orders/%d/pay", paid), map[string]string{"method_id": "wallet"}), 200, "")
	services := r.as(alice, "GET", "services", nil).body["services"].([]any)
	svc := id(t, services[0])
	open := r.order(alice, "alice-open-1")
	card := r.as(alice, "POST", fmt.Sprintf("orders/%d/pay", open), map[string]string{"method_id": "card"})
	r.expect(card, 200, "")
	payment := int64(card.body["card"].(map[string]any)["payment_id"].(float64))
	before := r.balance(eve)

	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"GET", fmt.Sprintf("services/%d", svc), nil},
		{"GET", fmt.Sprintf("services/%d/connect", svc), nil},
		{"GET", fmt.Sprintf("orders/%d", open), nil},
		{"POST", fmt.Sprintf("orders/%d/code", open), map[string]string{"code": "ABC"}},
		{"POST", fmt.Sprintf("orders/%d/pay", open), map[string]string{"method_id": "wallet"}},
		{"POST", fmt.Sprintf("orders/%d/pay", paid), map[string]string{"method_id": "wallet"}},
		{"POST", fmt.Sprintf("orders/%d/cancel", open), nil},
		{"POST", fmt.Sprintf("payments/%d/receipt", payment), pngFile(t, 100, 100)},
		{"POST", "orders", map[string]any{"key": "eve-renew-01", "kind": "renew", "service_id": svc}},
		{"POST", "orders", map[string]any{"key": "eve-volume-1", "kind": "volume", "service_id": svc, "gb": 5}},
		{"POST", "orders", map[string]any{"key": "eve-days-001", "kind": "days", "service_id": svc, "days": 5}},
		{"POST", "orders", map[string]any{"key": "eve-move-001", "kind": "move", "service_id": svc, "location_id": r.loc.ID}},
	} {
		got := r.as(eve, c.method, c.path, c.body)
		if got.status != http.StatusNotFound || got.code() != "not_found" {
			t.Errorf("%s %s: %d %s", c.method, c.path, got.status, got.raw)
		}
	}
	for _, path := range []string{"services", "orders", "home", "wallet"} {
		got := r.as(eve, "GET", path, nil)
		if strings.Contains(got.raw, "Monthly") || got.status != 200 {
			t.Errorf("%s shows another's things: %s", path, got.raw)
		}
	}
	if r.balance(eve) != before || len(r.tg.photos) != 0 || r.accounts() != 1 {
		t.Fatalf("something changed: balance %d, uploads %d, accounts %d", r.balance(eve), len(r.tg.photos), r.accounts())
	}
}

func TestTheSameKeyIsOneOrder(t *testing.T) {
	r := newRig(t)
	r.fund(alice, 5000)
	r.fund(eve, 5000)
	one := r.order(alice, "same-key-1")
	if again := r.order(alice, "same-key-1"); again != one {
		t.Fatalf("two orders: %d and %d", one, again)
	}
	if other := r.order(eve, "same-key-1"); other == one {
		t.Fatal("another user's key opened alice's order")
	}
	pay := map[string]string{"method_id": "wallet"}
	path := fmt.Sprintf("orders/%d/pay", one)
	r.expect(r.as(alice, "POST", path, pay), 200, "")
	again := r.as(alice, "POST", path, pay)
	r.expect(again, 200, "")
	if again.body["result"] != "already" || r.balance(alice) != 4000 || r.accounts() != 1 {
		t.Fatalf("paid twice: %s, balance %d", again.raw, r.balance(alice))
	}
	r.expect(r.as(alice, "POST", fmt.Sprintf("orders/%d/cancel", one), nil), 409, "closed")
}

// The page never says a price, and an unknown field is refused.
func TestThePageSetsNoPrice(t *testing.T) {
	r := newRig(t)
	for _, body := range []string{
		`{"key":"cheap-key-1","kind":"buy","product_id":1,"location_id":1,"amount_minor":1}`,
		`{"key":"cheap-key-1","kind":"buy","product_id":1,"location_id":1,"price":1}`,
		`{"key":"short","kind":"buy"}`,
		`{"key":"cheap-key-1","kind":"gift"}`,
		`{"key":"cheap-key-1","kind":"buy"} {"x":1}`,
	} {
		if got := r.as(alice, "POST", "orders", body); got.status != http.StatusBadRequest {
			t.Errorf("%s: %d %s", body, got.status, got.raw)
		}
	}
	got := r.as(alice, "POST", "orders", `{"key":"cheap-key-2","kind":"buy","product_id":1,"location_id":1,"amount":1}`)
	r.expect(got, 200, "")
	if got.body["order"].(map[string]any)["amount"] != float64(1000) {
		t.Fatalf("price taken from the page: %s", got.raw)
	}
	poor := id(t, got.body["order"])
	r.expect(r.as(alice, "POST", fmt.Sprintf("orders/%d/pay", poor), map[string]string{"method_id": "wallet"}), 422, "insufficient")
	r.expect(r.as(alice, "POST", fmt.Sprintf("orders/%d/pay", poor), map[string]string{"method_id": "card"}), 422, "method_off")
}

func TestBlockedCustomer(t *testing.T) {
	r := newRig(t)
	token := r.login(alice)
	must(t, r.st.SetBlocked(t.Context(), alice, true))
	for _, path := range []string{"home", "services", "catalog", "orders", "wallet"} {
		r.expect(r.send("GET", path, token, nil), 403, "blocked")
	}
	r.expect(r.send("POST", "trial", token, nil), 403, "blocked")
	r.expect(r.send("POST", "session", "", map[string]string{"init_data": launch(botToken, alice, r.clock())}), 403, "blocked")
}

func TestForcedJoin(t *testing.T) {
	r := newRig(t)
	r.fund(alice, 5000)
	open := r.order(alice, "before-wall-1")
	r.chat.level = "buying"
	r.expect(r.as(alice, "GET", "catalog", nil), 403, "join")
	r.expect(r.as(alice, "POST", "trial", nil), 403, "join")
	r.expect(r.as(alice, "POST", "orders", map[string]any{"key": "after-wall-1", "kind": "buy", "product_id": r.prod.ID,
		"location_id": r.loc.ID}), 403, "join")
	r.expect(r.as(alice, "GET", "services", nil), 200, "")
	r.expect(r.as(alice, "GET", "home", nil), 200, "")
	r.chat.level = "all"
	r.expect(r.as(alice, "GET", "home", nil), 403, "join")
	// what is theirs already stays reachable, as in the chat
	r.expect(r.as(alice, "GET", fmt.Sprintf("orders/%d", open), nil), 200, "")
}

func TestSwitchOffMidSession(t *testing.T) {
	r := newRig(t)
	token := r.login(alice)
	r.off[switches.WebApp] = true
	for _, c := range [][2]string{{"GET", "home"}, {"POST", "orders"}, {"GET", "wallet"}, {"POST", "session"}} {
		r.expect(r.send(c[0], c[1], token, nil), 404, "off")
	}
	w := httptest.NewRecorder()
	r.h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/app/", nil))
	if w.Code != 404 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") || strings.Contains(w.Body.String(), "<script") {
		t.Fatalf("switched off page: %d %s", w.Code, w.Body)
	}
}

func TestListsAreNeverNull(t *testing.T) {
	r := newRig(t)
	for _, path := range []string{"home", "services", "catalog", "orders", "wallet"} {
		got := r.as(alice, "GET", path, nil)
		r.expect(got, 200, "")
		for _, field := range []string{"services", "orders", "waiting", "locations", "rows", "balances"} {
			if v, ok := got.body[field]; ok && v == nil {
				t.Errorf("%s: %s is null", path, field)
			}
		}
	}
}
