package webapp

import (
	"context"
	"net/http"
	"time"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/miniapp"
	"github.com/mrjvadi/products/vpn/internal/switches"
	"github.com/mrjvadi/products/vpn/internal/texts"
)

// signedIn runs h for a customer who is known (made as /start does, when new)
// and not blocked, in their language.
func (a *app) signedIn(h func(*call)) func(http.ResponseWriter, *http.Request, int64) {
	return func(w http.ResponseWriter, r *http.Request, user int64) {
		ctx, cancel := context.WithTimeout(r.Context(), readWait)
		defer cancel()
		c := &call{ctx: ctx, w: w, r: r, user: user}
		u, _, err := a.Store.EnsureUser(ctx, user, "")
		if err != nil {
			a.broken(c, "customer", err)
			return
		}
		c.ctx = a.Bot.About(ctx, user)
		if u.Blocked {
			a.fail(c, http.StatusForbidden, "blocked")
			return
		}
		h(c)
	}
}

type me struct {
	ID        int64  `json:"id"`
	FirstName string `json:"first_name"`
	Username  string `json:"username"`
}

type sessionView struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	Me        me        `json:"me"`
	Bot       struct {
		Username string `json:"username"`
		Title    string `json:"title"`
	} `json:"bot"`
	Lang     string `json:"lang"`
	Features struct {
		Discounts bool `json:"discounts"`
	} `json:"features"`
	Currency string            `json:"currency"`
	Label    string            `json:"currency_label"`
	Labels   map[string]string `json:"currency_labels"`
}

// session exchanges Telegram's launch data for a token.
func (a *app) session(w http.ResponseWriter, r *http.Request) {
	c := a.anonymous(w, r)
	var in struct {
		InitData string `json:"init_data"`
	}
	if !a.body(c, &in) {
		return
	}
	u, err := miniapp.Verify(in.InitData, a.BotToken, a.Now())
	if err != nil {
		a.fail(c, http.StatusUnauthorized, "bad_init_data")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), readWait)
	defer cancel()
	c.ctx, c.user = ctx, u.ID
	rec, err := a.arrive(ctx, u)
	if err != nil {
		a.broken(c, "customer", err)
		return
	}
	spoken := a.Bot.About(ctx, u.ID)
	c.ctx = spoken
	if rec {
		a.fail(c, http.StatusForbidden, "blocked")
		return
	}
	out, err := a.describe(spoken, u)
	if err != nil {
		a.broken(c, "session", err)
		return
	}
	a.ok(c, out)
}

// arrive records the customer as /start does and says whether they are blocked.
func (a *app) arrive(ctx context.Context, u miniapp.User) (blocked bool, err error) {
	rec, _, err := a.Store.EnsureUser(ctx, u.ID, u.Username)
	if err != nil {
		return false, err
	}
	if serr := a.Store.Seen(ctx, u.ID); serr != nil {
		a.Log.Warn("visit not recorded", "user", u.ID, "err", serr)
	}
	if serr := a.Store.SetFirstName(ctx, u.ID, u.FirstName); serr != nil {
		a.Log.Warn("name not recorded", "user", u.ID, "err", serr)
	}
	return rec.Blocked, nil
}

func (a *app) describe(ctx context.Context, u miniapp.User) (sessionView, error) {
	cur, err := a.Sales.PrimaryCurrency(ctx)
	if err != nil {
		return sessionView{}, err
	}
	out := sessionView{Me: me{ID: u.ID, FirstName: u.FirstName, Username: u.Username}, Currency: cur,
		Label: texts.Unit(ctx, cur), Labels: map[string]string{}}
	out.Token, out.ExpiresAt = a.sessions.Issue(u.ID)
	out.Bot.Username, out.Bot.Title = a.Username, a.Title
	out.Lang = a.spoken(ctx)
	out.Features.Discounts = a.On(ctx, switches.Discounts().Key)
	for _, c := range []string{cur, "IRT", "IRR", "USD", "USDT", "XTR"} {
		out.Labels[c] = texts.Unit(ctx, c)
	}
	return out, nil
}

// spoken is the language of ctx: the customer's once they are known.
func (a *app) spoken(ctx context.Context) string {
	if code, ok := kitlang.From(ctx); ok {
		return code
	}
	return a.Language(ctx)
}
