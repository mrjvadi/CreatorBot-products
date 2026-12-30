package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/kit/tgfiles"
	"github.com/mrjvadi/products/kit/wallet"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// Sales is the part of the sales flows an admin's decision needs.
type Sales interface {
	Approve(ctx context.Context, paymentID, by int64) (store.Payment, bool, error)
	Reject(ctx context.Context, paymentID, by int64) (store.Payment, bool, error)
}

// ReceiptSource downloads a file the bot can see (kit/tgfiles.Client implements it).
// The bot token never leaves the server: the panel asks this route, which
// fetches and streams the picture.
type ReceiptSource interface {
	Download(ctx context.Context, fileID string, max int64) ([]byte, error)
}

// maxReceiptBytes caps what the receipt route fetches and relays.
const maxReceiptBytes = 5 << 20

//nolint:gochecknoglobals // words read from the embedded files
var (
	msgInsufficient = lang.M("web.money.too_little")
	msgNotDecidable = lang.M("web.money.decided")
	msgNoSales      = lang.M("web.money.unavailable")
)

type userView struct {
	TelegramID   int64     `json:"telegram_id"`
	Username     string    `json:"username"`
	JoinedAt     time.Time `json:"joined_at"`
	Blocked      bool      `json:"blocked"`
	ServiceCount int       `json:"service_count"`

	LastSeen    *time.Time `json:"last_seen_at"`
	BotBlocked  bool       `json:"bot_blocked"`
	InvitedBy   int64      `json:"invited_by"`
	InviterName string     `json:"inviter_name"`
}

func viewUser(u store.User) userView {
	return userView{u.TelegramID, u.Username, u.JoinedAt, u.Blocked, u.ServiceCount,
		u.LastSeen, u.BotBlocked, u.InvitedBy, u.InviterName}
}

// serviceView has no subscription link: the link is a key to the account.
// Only the detail answer carries it (serviceDetail), for the admins who may
// manage services.
type serviceView struct {
	ID            int64      `json:"id"`
	UserID        int64      `json:"user_id"`
	UserName      string     `json:"user_name"`
	ProductTitle  string     `json:"product_title"`
	PriceMinor    int64      `json:"price_minor"`
	Currency      string     `json:"currency"`
	PanelID       int        `json:"panel_id"`
	LocationLabel string     `json:"location"`
	Username      string     `json:"username"`
	Status        string     `json:"status"`
	VolumeBytes   int64      `json:"volume_bytes"`
	UsedBytes     int64      `json:"used_bytes"`
	ExpiresAt     *time.Time `json:"expires_at"`
	SyncedAt      *time.Time `json:"synced_at"`
	CreatedAt     time.Time  `json:"created_at"`
	Note          string     `json:"note"`
	OnlineAt      *time.Time `json:"online_at"`
	Online        bool       `json:"online"` // the stored last activity is fresh (store.OnlineWindow)
	DeviceLimit   *int       `json:"device_limit"`
	Trial         bool       `json:"trial"`
}

func viewService(s store.Service, now time.Time) serviceView {
	online := s.OnlineAt != nil && s.Status != store.SvcRemoved && !s.OnlineAt.Before(now.Add(-store.OnlineWindow))
	return serviceView{ID: s.ID, UserID: s.UserID, UserName: s.UserName, ProductTitle: s.ProductTitle, PriceMinor: s.PriceMinor,
		Currency: s.Currency, PanelID: s.PanelID, LocationLabel: s.LocationLabel, Username: s.Username, Status: s.Status,
		VolumeBytes: s.VolumeBytes, UsedBytes: s.UsedBytes, ExpiresAt: s.ExpiresAt, SyncedAt: s.SyncedAt, CreatedAt: s.CreatedAt,
		Note: s.Note, OnlineAt: s.OnlineAt, Online: online, DeviceLimit: s.DeviceLimit, Trial: s.Trial}
}

type orderView struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	UserName  string    `json:"user_name"`
	Kind      string    `json:"kind"`
	Status    string    `json:"status"`
	Amount    int64     `json:"amount_minor"`
	Currency  string    `json:"currency"`
	Product   string    `json:"product"`
	ServiceID int64     `json:"service_id"`
	FailClass string    `json:"fail_reason"`
	CreatedAt time.Time `json:"created_at"`
	Base      int64     `json:"base_minor"`
	Discount  int64     `json:"discount_minor"`
	Code      string    `json:"discount_code"`
}

func viewOrder(ctx context.Context, o store.Order) orderView {
	product := o.ProductTxt
	if o.Detail.CustomGB > 0 {
		product = sales.CustomTitle(ctx, o.Detail.CustomGB, o.Detail.CustomDays)
	}
	return orderView{o.ID, o.UserID, o.UserName, o.Kind, o.Status, o.Amount, o.Currency, product, o.ServiceID,
		o.Detail.FailReason, o.CreatedAt, o.BaseAmount, o.Discount, o.DiscountCode}
}

type paymentView struct {
	ID         int64      `json:"id"`
	Code       string     `json:"code"`
	OrderID    int64      `json:"order_id"`
	UserID     int64      `json:"user_id"`
	UserName   string     `json:"user_name"`
	OrderKind  string     `json:"order_kind"`
	Method     string     `json:"method"`
	Status     string     `json:"status"`
	Amount     int64      `json:"amount_minor"`
	Currency   string     `json:"currency"`
	Stars      int64      `json:"stars"`
	HasReceipt bool       `json:"has_receipt"`
	DecidedBy  int64      `json:"decided_by"`
	DecidedAt  *time.Time `json:"decided_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

func viewPayment(p store.Payment) paymentView {
	v := paymentView{p.ID, p.Code, p.OrderID, p.UserID, p.UserName, p.OrderKind, p.Method, p.Status, p.Amount, p.Currency, p.Stars,
		p.ReceiptFile != "", p.DecidedBy, nil, p.CreatedAt}
	if !p.DecidedAt.IsZero() {
		v.DecidedAt = &p.DecidedAt
	}
	return v
}

type ledgerView struct {
	ID           int64     `json:"id"`
	Currency     string    `json:"currency"`
	Delta        int64     `json:"delta"`
	BalanceAfter int64     `json:"balance_after"`
	Reason       string    `json:"reason"`
	Actor        int64     `json:"actor"`
	Note         string    `json:"note"`
	At           time.Time `json:"at"`
}

func viewLedger(rows []wallet.Row) []ledgerView {
	out := make([]ledgerView, 0, len(rows))
	for _, x := range rows {
		out = append(out, ledgerView{x.ID, x.Currency, x.Delta, x.BalanceAfter, store.LedgerKind(x.Reason, x.Ref), x.Actor, x.Note, x.At})
	}
	return out
}

// limitParam reads ?limit, default 50, at most 200.
func limitParam(r *http.Request) int {
	n, ok := panelapi.PositiveInt(r.URL.Query().Get("limit"))
	if !ok || n > 200 {
		return 50
	}
	return int(n)
}

func beforeID(r *http.Request) int64 {
	n, _ := panelapi.PositiveInt(r.URL.Query().Get("before"))
	return n
}

// next is the keyset cursor to ask for the following page, or nil on the last.
func next(ids []int64, limit int) *int64 {
	if len(ids) == 0 || len(ids) < limit {
		return nil
	}
	return &ids[len(ids)-1]
}

func (h *Handler) listUsers(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Users) {
		return
	}
	var before time.Time
	if raw := r.URL.Query().Get("before"); raw != "" {
		t, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			badField(w, "before", msgInvalid)
			return
		}
		before = t
	}
	limit := limitParam(r)
	us, err := h.Store.Users(r.Context(), r.URL.Query().Get("q"), before, limit)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	out := make([]userView, 0, len(us))
	var cursor *string
	for _, u := range us {
		out = append(out, viewUser(u))
	}
	if len(us) == limit {
		c := us[len(us)-1].JoinedAt.UTC().Format(time.RFC3339Nano)
		cursor = &c
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": out, "next": cursor})
}

func (h *Handler) getUser(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Users) {
		return
	}
	id, ok := pathID64(w, r)
	if !ok {
		return
	}
	u, err := h.Store.User(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	bals, err := h.Store.WalletBalances(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	rows, err := h.Store.WalletLedger(r.Context(), id, "", 0, 10)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	svcs, err := h.Store.Services(r.Context(), store.ServiceFilter{User: id, Limit: 100})
	if err != nil {
		h.storeErr(w, err)
		return
	}
	sv := make([]serviceView, 0, len(svcs))
	for _, s := range svcs {
		sv = append(sv, viewService(s, h.Now()))
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"user": viewUser(u), "balances": bals, "ledger": viewLedger(rows), "services": sv})
}

func pathID64(w http.ResponseWriter, r *http.Request) (int64, bool) {
	n, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || n <= 0 {
		fail(w, http.StatusBadRequest, "bad_id", lang.M("web.bad_id"))
		return 0, false
	}
	return n, true
}

// adjustWallet is an admin changing a balance by hand: the reason is required
// and the change, its ledger row and its audit line are one transaction (V9).
func (h *Handler) adjustWallet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Currency string `json:"currency"`
		Delta    int64  `json:"delta"`
		Note     string `json:"note"`
	}
	if !h.require(w, r, admin.Payments) || !decode(w, r, &body) {
		return
	}
	id, ok := pathID64(w, r)
	if !ok {
		return
	}
	switch {
	case len(body.Currency) < 3 || len(body.Currency) > 5 || body.Currency != strings.ToUpper(body.Currency):
		badField(w, "currency", lang.M("web.money.bad_currency"))
		return
	case body.Delta == 0:
		badField(w, "delta", lang.M("web.money.zero"))
		return
	case strings.TrimSpace(body.Note) == "":
		badField(w, "note", lang.M("web.money.reason"))
		return
	}
	ledgerID, after, err := h.Store.AdjustWallet(r.Context(), id, body.Currency, body.Delta, adminOf(r).TelegramID, body.Note)
	switch {
	case errors.Is(err, store.ErrInsufficient):
		fail(w, http.StatusConflict, "insufficient", msgInsufficient)
		return
	case err != nil:
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"ledger_id": ledgerID, "balance": after})
}

func (h *Handler) setBlocked(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Blocked bool `json:"blocked"`
	}
	if !h.require(w, r, admin.Users) || !decode(w, r, &body) {
		return
	}
	id, ok := pathID64(w, r)
	if !ok {
		return
	}
	if err := h.Store.SetBlocked(r.Context(), id, body.Blocked); err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "user.block", strconv.FormatInt(id, 10), map[string]any{"blocked": body.Blocked})
	panelapi.Reply(w, http.StatusOK, map[string]any{"blocked": body.Blocked})
}

func (h *Handler) listOrders(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Payments) {
		return
	}
	q := r.URL.Query()
	user, _ := panelapi.PositiveInt(q.Get("user"))
	limit := limitParam(r)
	waiting := q.Get("queue") == "1"
	list, err := h.Store.Orders(r.Context(), store.OrderFilter{Status: q.Get("status"), Kind: q.Get("kind"), User: user, Before: beforeID(r), Limit: limit, Waiting: waiting})
	if err != nil {
		h.storeErr(w, err)
		return
	}
	out, ids := make([]orderView, 0, len(list)), make([]int64, 0, len(list))
	for _, o := range list {
		out, ids = append(out, viewOrder(panelCtx(w, r.Context()), o)), append(ids, o.ID)
	}
	cursor := next(ids, limit)
	if waiting {
		cursor = nil // a short queue, not pages
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": out, "next": cursor})
}

// listPayments is the queue: ?receipt=1&status=pending is what waits for a decision.
func (h *Handler) listPayments(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Payments) {
		return
	}
	q := r.URL.Query()
	user, _ := panelapi.PositiveInt(q.Get("user"))
	limit := limitParam(r)
	list, err := h.Store.Payments(r.Context(), store.PaymentFilter{Status: q.Get("status"), Method: q.Get("method"), User: user,
		Code: strings.TrimSpace(q.Get("code")), OnlyReceipt: q.Get("receipt") == "1", Before: beforeID(r), Limit: limit})
	if err != nil {
		h.storeErr(w, err)
		return
	}
	waiting, err := h.Store.PendingReceipts(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	out, ids := make([]paymentView, 0, len(list)), make([]int64, 0, len(list))
	for _, p := range list {
		out, ids = append(out, viewPayment(p)), append(ids, p.ID)
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": out, "next": next(ids, limit), "waiting": waiting})
}

func (h *Handler) decidePayment(approve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.Payments) {
			return
		}
		id, ok := pathID64(w, r)
		if !ok {
			return
		}
		if h.Sales == nil {
			fail(w, http.StatusServiceUnavailable, "unavailable", msgNoSales)
			return
		}
		decide := h.Sales.Reject
		if approve {
			decide = h.Sales.Approve
		}
		p, changed, err := decide(r.Context(), id, adminOf(r).TelegramID)
		switch {
		case errors.Is(err, store.ErrConflict), errors.Is(err, store.ErrInvalid):
			fail(w, http.StatusConflict, "not_decidable", msgNotDecidable)
		case err != nil:
			h.storeErr(w, err)
		default:
			panelapi.Reply(w, http.StatusOK, map[string]any{"payment": viewPayment(p), "changed": changed})
		}
	}
}

// receipt streams the picture a payer sent. Only an image is shown inline;
// anything else is offered as a download and never rendered.
func (h *Handler) receipt(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Payments) {
		return
	}
	id, ok := pathID64(w, r)
	if !ok {
		return
	}
	p, err := h.Store.Payment(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	if p.ReceiptFile == "" {
		fail(w, http.StatusNotFound, "not_found", msgNotFound)
		return
	}
	if h.Receipts == nil {
		fail(w, http.StatusServiceUnavailable, "unavailable", msgNoSales)
		return
	}
	data, err := h.Receipts.Download(r.Context(), p.ReceiptFile, maxReceiptBytes)
	switch {
	case errors.Is(err, tgfiles.ErrTooLarge):
		fail(w, http.StatusRequestEntityTooLarge, "too_large", lang.M("web.money.receipt_big"))
		return
	case err != nil:
		h.Log.Warn("receipt download failed", "payment", id, "err", err)
		fail(w, http.StatusBadGateway, "telegram", lang.M("web.money.receipt_unreachable"))
		return
	}
	switch ct := http.DetectContentType(data); ct {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		w.Header().Set("Content-Type", ct)
	default:
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="receipt-`+strconv.FormatInt(id, 10)+`"`)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// summary is the numbers of the dashboard.
func (h *Handler) summary(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Stats) {
		return
	}
	svc, err := h.Store.ServiceStats(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	waiting, err := h.Store.PendingReceipts(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	now := h.Now()
	today, week, err := h.sales(r.Context(), now)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	held, err := h.Store.WalletHeld(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"services": svc, "waiting_receipts": waiting,
		"sales_today": today, "sales_7d": week, "wallet_held": held})
}

// tehran is the shop's calendar: «today» starts at local midnight.
func tehran() *time.Location { return time.FixedZone("IRST", 3*3600+1800) }

// sales is what was sold since this local midnight and since seven days ago.
func (h *Handler) sales(ctx context.Context, now time.Time) (today, week map[string]int64, err error) {
	local := now.In(tehran())
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, tehran())
	if today, err = h.Store.SalesSince(ctx, midnight); err != nil {
		return nil, nil, err
	}
	week, err = h.Store.SalesSince(ctx, midnight.AddDate(0, 0, -6))
	return today, week, err
}
