package publish

import (
	"strconv"
	"time"

	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
)

// linkRec is a link already made, kept so a repeated request (a lost answer,
// a retry) gets the same link instead of a second one: Telegram has no way to
// ask for a link by its name.
type linkRec struct {
	URL     string    `json:"url"`
	Expires time.Time `json:"expires,omitempty"`
}

// linkKey is one request's identity. The expiry is part of it: a later post
// under the same name wants a link of its own.
func linkKey(req memberv1.LinkCreateRequest) string {
	exp := int64(0)
	if !req.ExpiresAt.IsZero() {
		exp = req.ExpiresAt.Unix()
	}
	join := "0"
	if req.CreatesJoinRequest {
		join = "1" // a plain link must never answer a join-request ask, or the reverse
	}
	return strconv.FormatInt(req.ChatID, 10) + "|" + req.Name + "|" + strconv.FormatInt(exp, 10) + "|" + join
}

func (a *Agent) linkMade(key string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	rec, ok := a.links[key]
	if !ok || (!rec.Expires.IsZero() && !a.now().Before(rec.Expires)) {
		return "", false
	}
	return rec.URL, true
}

// keepLink records a link and writes the state out at once: the window in
// which a restart would make a second link is the one write.
func (a *Agent) keepLink(key, url string, expires time.Time) {
	a.mu.Lock()
	a.links[key] = linkRec{URL: url, Expires: expires}
	a.mark()
	a.mu.Unlock()
	a.save()
}

func (a *Agent) forgetLink(url string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, rec := range a.links {
		if rec.URL == url {
			delete(a.links, k)
			a.mark()
		}
	}
}

func (a *Agent) pruneLinksLocked(now time.Time) {
	for k, rec := range a.links {
		if !rec.Expires.IsZero() && now.After(rec.Expires) {
			delete(a.links, k)
			a.mark()
		}
	}
}
