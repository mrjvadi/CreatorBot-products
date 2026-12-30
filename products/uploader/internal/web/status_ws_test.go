package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"
)

func TestStatusWebSocket(t *testing.T) {
	h := newHarness(t)
	server := httptest.NewServer(h.h)
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	endpoint := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/status/ws"

	for _, tc := range []struct {
		name, token, origin string
	}{
		{"unsigned", "", server.URL},
		{"invalid signature", "invalid", server.URL},
		{"non-admin", h.token(300), server.URL},
		{"foreign origin", h.token(200), "https://foreign.example"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			headers := http.Header{"Origin": {tc.origin}}
			headers.Set(panelv1.HeaderIdentity, tc.token)
			conn, resp, err := websocket.Dial(ctx, endpoint, &websocket.DialOptions{HTTPHeader: headers})
			if conn != nil {
				conn.CloseNow()
			}
			if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
				t.Fatalf("handshake response = %v, error = %v", resp, err)
			}
		})
	}

	headers := http.Header{"Origin": {server.URL}}
	headers.Set(panelv1.HeaderIdentity, h.token(200))
	conn, _, err := websocket.Dial(ctx, endpoint, &websocket.DialOptions{HTTPHeader: headers})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()

	var first, second statusPage
	if err := wsjson.Read(ctx, conn, &first); err != nil {
		t.Fatal(err)
	}
	if !first.Bot.Signal || first.Bot.Version != "test" || len(first.Deps) != 2 || first.Queues.AutoDeletes != 2 {
		t.Fatalf("initial status: %+v", first)
	}
	endUpdate := h.h.status.Begin(ctx)
	defer endUpdate()
	if err := wsjson.Read(ctx, conn, &second); err != nil {
		t.Fatal(err)
	}
	if second.Bot.InFlight != first.Bot.InFlight+1 || second.Bot.Handled != first.Bot.Handled+1 {
		t.Fatalf("updated status: %+v", second.Bot)
	}
}
