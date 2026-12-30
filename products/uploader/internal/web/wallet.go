package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// The wallet (account balance) in the panel. Every action is also visible in
// the bot («حساب من»); the panel adds what only an admin does.
//
//	GET  /api/users/{id}/wallet?before=&limit=   balances and ledger (users)
//	POST /api/users/{id}/wallet/adjust           {currency, amount, note}: raise or lower by hand (users)
//	GET  /api/settings/wallet                    top-up switch, limits and quick amounts (settings)
//	PUT  /api/settings/wallet                    (settings)
//	POST /api/payments/{id}/refund-wallet        refund a paid payment into the buyer's wallet (users)
//
// Amounts travel as decimal strings in the currency's major unit (the same as
// plans); the ledger is append-only, so an adjustment is a new row with the
// admin's id and a required note, and is also in the audit log.

type walletWebStore interface {
	WalletBalances(ctx context.Context, user int64) (map[pay.Currency]int64, error)
	WalletLedger(ctx context.Context, user int64, c pay.Currency, before int64, limit int) ([]store.LedgerRow, error)
	AdjustWallet(ctx context.Context, user int64, c pay.Currency, delta, by int64, note string) (int64, int64, error)
}

func init() { registrars = append(registrars, registerWallet) }

type balanceView struct {
	Currency string `json:"currency"`
	Amount   string `json:"amount"`
}

type ledgerView struct {
	ID           int64     `json:"id"`
	Currency     string    `json:"currency"`
	Delta        string    `json:"delta"` // signed, major unit
	BalanceAfter string    `json:"balance_after"`
	Reason       string    `json:"reason"`
	PaymentID    int64     `json:"payment_id,omitempty"`
	Ref          string    `json:"ref,omitempty"`
	Actor        int64     `json:"actor,omitempty"`
	Note         string    `json:"note,omitempty"`
	At           time.Time `json:"at"`
}

type walletView struct {
	Balances []balanceView `json:"balances"`
	Ledger   []ledgerView  `json:"ledger"`
	// Next is the cursor for older rows; 0 on the last page.
	Next int64 `json:"next"`
}

// signed is a signed amount in the major unit: "-1.5".
func signed(minor int64, c pay.Currency) string {
	if minor < 0 {
		return "-" + pay.FormatPrice(-minor, c)
	}
	return pay.FormatPrice(minor, c)
}

type limitsView struct {
	Min     string   `json:"min"`
	Max     string   `json:"max"`
	Presets []string `json:"presets"`
}

type walletSettingsView struct {
	TopupOn bool                  `json:"topup_on"`
	Limits  map[string]limitsView `json:"limits"`
}

func viewWalletSettings(w payment.WalletSettings) walletSettingsView {
	out := walletSettingsView{TopupOn: w.TopupOn, Limits: map[string]limitsView{}}
	for c, l := range w.Limits {
		v := limitsView{Min: pay.FormatPrice(l.Min, c), Max: pay.FormatPrice(l.Max, c), Presets: []string{}}
		for _, p := range l.Presets {
			v.Presets = append(v.Presets, pay.FormatPrice(p, c))
		}
		out.Limits[string(c)] = v
	}
	return out
}

func registerWallet(h *Handler, mux *http.ServeMux) {
	ws, ok := storeAs[walletWebStore](h)
	if !ok {
		return
	}
	svc, ok := ext[*payment.Service](h, ExtPayments)
	if !ok {
		return
	}
	mux.HandleFunc("GET /api/users/{id}/wallet", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageUsers) {
			return
		}
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
		const page = 20
		rows, err := ws.WalletLedger(r.Context(), id, "", before, page+1)
		if err != nil {
			h.payError(w, "wallet ledger", err)
			return
		}
		bals, err := ws.WalletBalances(r.Context(), id)
		if err != nil {
			h.payError(w, "wallet balances", err)
			return
		}
		out := walletView{Balances: []balanceView{}, Ledger: []ledgerView{}}
		for _, c := range []pay.Currency{pay.IRT, pay.TON, pay.TRON, pay.XTR} {
			if n, has := bals[c]; has {
				out.Balances = append(out.Balances, balanceView{Currency: string(c), Amount: pay.FormatPrice(n, c)})
			}
		}
		if len(rows) > page {
			rows = rows[:page]
			out.Next = rows[len(rows)-1].ID
		}
		for _, x := range rows {
			out.Ledger = append(out.Ledger, ledgerView{ID: x.ID, Currency: string(x.Currency), Delta: signed(x.Delta, x.Currency),
				BalanceAfter: pay.FormatPrice(x.BalanceAfter, x.Currency), Reason: x.Reason, PaymentID: x.PaymentID, Ref: x.Ref,
				Actor: x.Actor, Note: x.Note, At: x.At})
		}
		reply(w, http.StatusOK, out)
	})

	mux.HandleFunc("POST /api/users/{id}/wallet/adjust", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageUsers) {
			return
		}
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		var in struct {
			Currency string `json:"currency"`
			Amount   string `json:"amount"` // signed decimal: "50000" or "-20000"
			Note     string `json:"note"`
		}
		if !decode(w, r, &in) {
			return
		}
		c := pay.Currency(in.Currency)
		amount := strings.TrimSpace(in.Amount)
		neg := strings.HasPrefix(amount, "-")
		minor, err := pay.ParsePrice(strings.TrimPrefix(strings.TrimPrefix(amount, "-"), "+"), c)
		if err != nil || minor <= 0 {
			fail(w, http.StatusBadRequest, "Check the values: the amount is not a number")
			return
		}
		if neg {
			minor = -minor
		}
		_, after, err := ws.AdjustWallet(r.Context(), id, c, minor, adminOf(r).TelegramID, in.Note)
		switch {
		case errors.Is(err, store.ErrInsufficientFunds):
			fail(w, http.StatusConflict, "The balance is lower than the amount to remove")
			return
		case err != nil:
			h.payError(w, "adjust wallet", err)
			return
		}
		reply(w, http.StatusOK, balanceView{Currency: string(c), Amount: pay.FormatPrice(after, c)})
	})

	mux.HandleFunc("GET /api/settings/wallet", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageSettings) {
			return
		}
		v, err := svc.WalletSettings(r.Context())
		if err != nil {
			h.payError(w, "read wallet settings", err)
			return
		}
		reply(w, http.StatusOK, viewWalletSettings(v))
	})
	mux.HandleFunc("PUT /api/settings/wallet", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageSettings) {
			return
		}
		var in struct {
			TopupOn *bool                 `json:"topup_on"`
			Limits  map[string]limitsView `json:"limits"`
		}
		if !decode(w, r, &in) {
			return
		}
		patch := payment.WalletPatch{TopupOn: in.TopupOn}
		if len(in.Limits) > 0 {
			patch.Limits = map[pay.Currency]payment.TopupLimits{}
		}
		for cur, l := range in.Limits {
			c := pay.Currency(cur)
			min, err1 := pay.ParsePrice(l.Min, c)
			max, err2 := pay.ParsePrice(l.Max, c)
			if err1 != nil || err2 != nil {
				fail(w, http.StatusBadRequest, "Check the values: an amount is not a number")
				return
			}
			tl := payment.TopupLimits{Min: min, Max: max}
			for _, p := range l.Presets {
				n, err := pay.ParsePrice(p, c)
				if err != nil {
					fail(w, http.StatusBadRequest, "Check the values: an amount is not a number")
					return
				}
				tl.Presets = append(tl.Presets, n)
			}
			patch.Limits[c] = tl
		}
		if err := svc.SaveWalletSettings(r.Context(), patch); err != nil {
			h.payError(w, "save wallet settings", err)
			return
		}
		v, err := svc.WalletSettings(r.Context())
		if err != nil {
			h.payError(w, "read wallet settings", err)
			return
		}
		reply(w, http.StatusOK, viewWalletSettings(v))
	})

	mux.HandleFunc("POST /api/payments/{id}/refund-wallet", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageUsers) {
			return
		}
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		p, changed, err := svc.RefundToWallet(r.Context(), id, adminOf(r).TelegramID)
		if err != nil {
			h.payError(w, "refund to wallet", err)
			return
		}
		reply(w, http.StatusOK, map[string]any{"payment": viewPayment(p), "changed": changed})
	})
}
