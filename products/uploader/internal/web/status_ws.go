package web

import (
	"context"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"
)

const statusPushInterval = 5 * time.Second

func (h *Handler) streamStatus(w http.ResponseWriter, r *http.Request) {
	identity, err := panelv1.Verify(h.key, r.Header.Get(panelv1.HeaderIdentity), h.instance, h.now())
	if err != nil {
		fail(w, http.StatusForbidden, "forbidden")
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()

	// Hijacked connections have their own lifetime. Require a fresh hub
	// authorization on reconnect, including after logout or access changes.
	lifetime, cancel := context.WithTimeout(context.Background(), identity.ExpiresAt.Sub(h.now()))
	defer cancel()
	ctx := conn.CloseRead(lifetime)
	ticker := time.NewTicker(statusPushInterval)
	defer ticker.Stop()

	for ctx.Err() == nil {
		readCtx, cancelRead := context.WithTimeout(ctx, 15*time.Second)
		_, err := h.store.Admin(readCtx, identity.TelegramID)
		if err != nil {
			cancelRead()
			return
		}
		snapshot := h.statusSnapshot(readCtx)
		cancelRead()

		writeCtx, cancelWrite := context.WithTimeout(ctx, 3*time.Second)
		err = wsjson.Write(writeCtx, conn, snapshot)
		cancelWrite()
		if err != nil {
			return
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
