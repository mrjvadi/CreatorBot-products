package paneltest

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"sync"
)

// Recorder remembers the requests that change something, as "METHOD path body".
type Recorder struct {
	Inner http.Handler

	mu   sync.Mutex
	sent []string
}

func (r *Recorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet && !strings.HasSuffix(req.URL.Path, "/token") && !strings.HasSuffix(req.URL.Path, "/login") {
		body, _ := io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewReader(body))
		r.mu.Lock()
		r.sent = append(r.sent, req.Method+" "+req.URL.Path+" "+strings.TrimSpace(string(body)))
		r.mu.Unlock()
	}
	r.Inner.ServeHTTP(w, req)
}

// Take returns what was sent since the last call.
func (r *Recorder) Take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.sent
	r.sent = nil
	return out
}
