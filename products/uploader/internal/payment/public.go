package payment

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"time"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/payments/payhttp"
	"github.com/mrjvadi/products/uploader/internal/lang"
)

// PublicHandler serves the gateway's return URL on the instance's PUBLIC
// listener (PRODUCT_PUBLIC_ADDR). It is deliberately tiny and trusts nothing
// in the request: the query string a browser carries (Authority, Status,
// trackId, success...) is never read. The path names a payment; the payment's
// STORED authority and amount are verified server-to-server with the renter's
// gateway, and only then is access granted. A forged or repeated call can at
// worst trigger one more (idempotent) verification, which is throttled.
//
//	GET /pay/cb/{id}
//
// Pages the engine opens return to /pay/r/{token}; /pay/h and /pay/deposit take
// the gateways' webhooks and the bank's SMS (kit/payments/payhttp).
func (s *Service) PublicHandler() http.Handler {
	mux := http.NewServeMux()
	if s.eng != nil {
		public := &payhttp.Public{Engine: s.eng, BotUser: s.c.BotUser, Log: s.c.Log, Text: engineText}
		public.Register(mux)
	}
	mux.HandleFunc("GET /pay/cb/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			page(w, http.StatusNotFound, "پیدا نشد", "این لینک معتبر نیست.", "")
			return
		}
		if s.Throttle(id) {
			page(w, http.StatusTooManyRequests, "کمی صبر کنید", "چند ثانیه بعد دوباره امتحان کنید.", s.botLink())
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		out, err := s.Verify(ctx, id, 0)
		switch {
		case errors.Is(err, ErrNotFound):
			page(w, http.StatusNotFound, "پیدا نشد", "این پرداخت پیدا نشد.", "")
		case err != nil:
			s.c.Log.Warn("public callback", "payment", id, "err", err)
			page(w, http.StatusBadGateway, "خطا", "الان نتوانستیم پرداخت را بررسی کنیم. به ربات برگردید و «پرداخت کردم» را بزنید.", s.botLink())
		case out.Paid:
			page(w, http.StatusOK, "پرداخت موفق", "پرداخت شما تأیید شد. به ربات برگردید.", s.botLink())
		default:
			page(w, http.StatusOK, "پرداخت تأیید نشد", out.Message, s.botLink())
		}
	})
	return mux
}

func (s *Service) botLink() string {
	if s.c.BotUser == "" {
		return ""
	}
	return "https://t.me/" + s.c.BotUser
}

func page(w http.ResponseWriter, status int, title, msg, link string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.WriteHeader(status)
	a := ""
	if link != "" {
		a = fmt.Sprintf(`<p><a href="%s">بازگشت به ربات</a></p>`, html.EscapeString(link))
	}
	fmt.Fprintf(w, `<!doctype html><html lang="fa" dir="rtl"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title>
<style>body{font-family:system-ui,sans-serif;max-width:28rem;margin:4rem auto;padding:0 1rem;text-align:center;line-height:1.8}a{display:inline-block;padding:.7rem 1.2rem;border-radius:.5rem;background:#2563eb;color:#fff;text-decoration:none}</style></head>
<body><h1>%s</h1><p>%s</p>%s</body></html>`, html.EscapeString(title), html.EscapeString(title), html.EscapeString(msg), a)
}

// engineText is one of the engine's public page texts.
func engineText(_ context.Context, key string) string {
	return lang.Pay().Printer(kitlang.Default).T(key)
}
