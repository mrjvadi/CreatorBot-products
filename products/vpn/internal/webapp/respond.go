package webapp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/products/vpn/internal/bot"
	"github.com/mrjvadi/products/vpn/internal/lang"
)

const (
	// maxBody bounds every JSON body.
	maxBody = 64 << 10
	// readWait bounds what a read asks of the database and the panels, paidWait
	// what a payment may take once it started.
	readWait = 30 * time.Second
	paidWait = 90 * time.Second
)

// call is one request with whose it is and the language to answer in.
type call struct {
	ctx  context.Context
	w    http.ResponseWriter
	r    *http.Request
	user int64
}

func (a *app) anonymous(w http.ResponseWriter, r *http.Request) *call {
	return &call{ctx: lang.Speaking(r.Context(), a.Language(r.Context())), w: w, r: r}
}

// botWords are the refusals the chat already words, which the owner may have
// edited; the rest are under "app.error.<code>".
var botWords = map[string]string{ //nolint:gochecknoglobals // a fixed table
	"join": "join.wall", "not_found": "error.gone", "closed": "pay.closed", "duplicate_receipt": "receipt.duplicate",
	"not_sold": "service.not_sold", "no_stock": "buy.unavailable", "service_ended": "service.ended",
	"card_off": "pay.card_off", "stars_off": "pay.stars_off", "invoice_failed": "pay.invoice_failed",
	"gateway_down": "pay.gateway_down", "bad_hash": "pay.hash_bad", "hash_used": "pay.hash_used",
	"code_invalid": "code.invalid", "code_used_up": "code.used_up", "code_per_user": "code.per_user",
	"code_min_order": "code.min_order", "code_not_here": "code.not_here", "code_too_many": "code.too_many",
	"trial_off": "trial.off", "trial_used": "trial.used", "trial_failed": "trial.failed",
}

func (a *app) message(ctx context.Context, code string) string {
	if key, ok := botWords[code]; ok {
		if s := a.Words.Words(ctx, key, nil); s != "" {
			return s
		}
		return lang.T(ctx, "app.error.server")
	}
	if code == "server_error" {
		return lang.T(ctx, "app.error.server")
	}
	return lang.T(ctx, "app.error."+code)
}

type failure struct {
	Error    string     `json:"error"`
	Message  string     `json:"message"`
	Channels []joinView `json:"channels,omitempty"`
}

type joinView struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

func (a *app) fail(c *call, status int, code string) {
	a.write(c, status, failure{Error: code, Message: a.message(c.ctx, code)})
}

func (a *app) joinFirst(c *call, channels []bot.Join) {
	out := []joinView{}
	for _, j := range channels {
		out = append(out, joinView{Title: j.Title, URL: j.URL})
	}
	a.write(c, http.StatusForbidden, struct {
		Error    string     `json:"error"`
		Message  string     `json:"message"`
		Channels []joinView `json:"channels"`
	}{"join", a.message(c.ctx, "join"), out})
}

// refuse words the guard's refusals.
func (a *app) refuse(w http.ResponseWriter, r *http.Request, status int, code string) {
	a.fail(a.anonymous(w, r), status, code)
}

// broken is a fault of ours: logged, and said without its words.
func (a *app) broken(c *call, what string, err error) {
	a.Log.Error("web app request failed", "what", what, "user", c.user, "err", err)
	a.fail(c, http.StatusInternalServerError, "server_error")
}

func (a *app) write(c *call, status int, v any) {
	h := c.w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	c.w.WriteHeader(status)
	if err := json.NewEncoder(c.w).Encode(v); err != nil {
		a.Log.Debug("web app answer not written", "err", err)
	}
}

func (a *app) ok(c *call, v any) { a.write(c, http.StatusOK, v) }

// body reads one JSON object into v; false: it was refused.
func (a *app) body(c *call, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(c.w, c.r.Body, maxBody))
	d.DisallowUnknownFields()
	err := d.Decode(v)
	if err == nil && d.Decode(&struct{}{}) == io.EOF {
		return true
	}
	if err != nil && strings.Contains(err.Error(), "request body too large") {
		a.fail(c, http.StatusRequestEntityTooLarge, "too_large")
		return false
	}
	a.fail(c, http.StatusBadRequest, "bad_request")
	return false
}

// id is the {id} of the path; false: it was refused as unknown.
func (a *app) id(c *call) (int64, bool) {
	n, err := strconv.ParseInt(c.r.PathValue("id"), 10, 64)
	if err != nil || n <= 0 {
		a.fail(c, http.StatusNotFound, "not_found")
		return 0, false
	}
	return n, true
}

func before(c *call) int64 {
	n, _ := strconv.ParseInt(c.r.URL.Query().Get("before"), 10, 64)
	return max(n, 0)
}

func cut(pattern string) (method, path string) {
	method, path, _ = strings.Cut(pattern, " ")
	return method, path
}

// unlocked applies the forced join of an action; false: the wall was answered.
func (a *app) unlocked(c *call, purchase bool) bool {
	channels, locked, err := a.Bot.Locked(c.ctx, c.user, purchase)
	switch {
	case err != nil:
		a.broken(c, "forced join", err)
		return false
	case locked:
		a.joinFirst(c, channels)
		return false
	}
	return true
}
