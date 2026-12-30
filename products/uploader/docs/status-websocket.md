# Uploader status stream

The uploader panel opens a same-origin WebSocket at
`/bots/<instance>/api/status/ws` (`wss:` on HTTPS). The panel hub checks
the session, bot access, and exact browser Origin before forwarding the
upgrade. It strips the bot prefix, replaces client-supplied identity headers
with the signed instance identity, and keeps the session cookie at the hub.
The uploader validates the signature, instance, expiry, and local admin
record. The socket expires with the signed identity (normally 60 seconds),
so the next connection checks access again. The uploader also checks local
admin access before each snapshot.

Each text frame is one full snapshot in the existing `GET /api/status` JSON
shape. The stream sends one snapshot immediately and samples every five
seconds while connected. This preserves the Redis heartbeat and 30-second
no-signal behavior across bot and panel replicas. The server bounds snapshot
reads and socket writes. The browser reconnects with a delay of one to thirty
seconds and marks previously received data as disconnected until a new
snapshot arrives. The status page makes no recurring HTTP requests for
snapshots. The HTTP snapshot is still available to API clients, and pausing
or resuming still uses the settings-protected HTTP endpoint.

The panel hub uses Go's WebSocket-aware reverse proxy. Any intermediary in
front of the hub must support WebSocket upgrades for the prefixed path. The
local Vite proxy supports upgrades for `/api/status/ws` and uses the same
backend target as the other uploader APIs. Run the suites from their
respective repositories using `go test ./internal/web -run TestStatus` and
`go test ./internal/hub -run TestStatusWebSocketProxy`.

References

- [Go reverse proxy upgrade handling](https://go.dev/src/net/http/httputil/reverseproxy.go)
- [WebSocket origin checks and read loop](https://pkg.go.dev/github.com/coder/websocket#Accept)
- [Vite server proxy options](https://vite.dev/config/server-options#server-proxy)
