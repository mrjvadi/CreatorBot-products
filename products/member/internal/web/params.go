package web

import (
	"net/http"
	"strconv"
)

// intParam reads a positive integer query value, def when absent or invalid,
// and never more than max.
func intParam(r *http.Request, name string, def, maxV int64) int64 {
	n, err := strconv.ParseInt(r.URL.Query().Get(name), 10, 64)
	if err != nil || n <= 0 {
		return def
	}
	return min(n, maxV)
}

// parseChat reads a chat id, which is negative.
func parseChat(s string) (int64, bool) {
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && n < 0
}
