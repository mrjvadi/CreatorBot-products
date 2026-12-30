package web

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Code authoring over HTTP (Lane A). Everything here has a bot command that
// does the same (cmd_authoring.go in the bot), so the panel can never offer
// something the bot cannot do:
//
//	POST   /api/codes                              create (random slug if none)
//	GET    /api/codes?q=&after=&limit=             server-side search, keyset paging
//	POST   /api/codes/{slug}/items/attach-request  "send the files to the bot now"
//	DELETE /api/codes/{slug}/items/attach-request  stop waiting
//	GET    /api/codes/{slug}/attach-status         waiting? how many files so far
//	POST   /api/codes/{slug}/items/link            add a link item (https URL + button)
//	PUT    /api/codes/{slug}/items/order           reorder
//	PUT    /api/codes/{slug}/items/{pos}           edit the caption
//	DELETE /api/codes/{slug}/items/{pos}           remove a file
//	PUT    /api/codes/{slug}/slug                  rename the code
//	POST   /api/codes/{slug}/send-me               the code, sent to the admin
//	GET    /api/codes/{slug}/stats                 per-code numbers
//	GET|PUT /api/settings/code-prefix              prefix of random slugs
//
// Every route that changes anything needs manage_codes, the stats need
// view_stats; anything else is 403, and a code that is not this instance's is
// 404 like everywhere else.

// codePager is the store's paged list.
type codePager interface {
	CodesPage(ctx context.Context, query, after string, limit int) (store.CodesPageResult, error)
}

// codeItemStore is the single-item editing the store provides.
type codeItemStore interface {
	RemoveItem(ctx context.Context, id code.ID, position int) error
	ReorderItems(ctx context.Context, id code.ID, order []int) error
	SetItemCaption(ctx context.Context, id code.ID, position int, caption string) error
}

// itemAdder appends an item (a link) to a code.
type itemAdder interface {
	AddItem(ctx context.Context, id code.ID, it code.Item) (int, error)
}

type codeRenamer interface {
	RenameCode(ctx context.Context, id code.ID, to code.Slug) error
}

type slugStore interface {
	NextFreeSlug(ctx context.Context, prefix string) (code.Slug, error)
}

type codeNumbersStore interface {
	DeliveriesForCode(ctx context.Context, id code.ID, days int) (store.CodeDeliveries, error)
}

// attachBridge is how the panel puts an admin into the bot's attach state.
// The host wires bot.AttachBridge in Options.Ext["attach"].
type attachBridge interface {
	Request(ctx context.Context, user int64, id code.ID, slug code.Slug) error
	Waiting(ctx context.Context, user int64, slug code.Slug) (bool, error)
	Cancel(ctx context.Context, user int64) error
}

// ExtAttach is the Options.Ext key of the attach bridge.
const ExtAttach = "attach"

// settingCodePrefix is the same key the bot's /prefix writes.
const settingCodePrefix = "code_prefix"

func init() { registrars = append(registrars, registerCodesEdit) }

func registerCodesEdit(h *Handler, mux *http.ServeMux) {
	mux.HandleFunc("POST /api/codes", h.createCode)
	mux.HandleFunc("GET /api/settings/code-prefix", h.getCodePrefix)
	mux.HandleFunc("PUT /api/settings/code-prefix", h.putCodePrefix)
	mux.HandleFunc("POST /api/codes/{slug}/items/attach-request", h.attachRequest)
	mux.HandleFunc("DELETE /api/codes/{slug}/items/attach-request", h.attachCancel)
	mux.HandleFunc("GET /api/codes/{slug}/attach-status", h.attachStatus)
	mux.HandleFunc("POST /api/codes/{slug}/items/link", h.addLinkItem)
	mux.HandleFunc("PUT /api/codes/{slug}/items/order", h.reorderItems)
	mux.HandleFunc("PUT /api/codes/{slug}/items/{pos}", h.captionItem)
	mux.HandleFunc("DELETE /api/codes/{slug}/items/{pos}", h.removeItem)
	mux.HandleFunc("PUT /api/codes/{slug}/slug", h.renameCode)
	mux.HandleFunc("POST /api/codes/{slug}/send-me", h.sendMe)
	mux.HandleFunc("GET /api/codes/{slug}/stats", h.codeStats)
}

// ── list ───────────────────────────────────────────────────────────────────

type codePageView struct {
	Items []codeView `json:"items"`
	// Next is the cursor for the next page; "" on the last.
	Next  string `json:"next"`
	Total int    `json:"total"`
}

func (h *Handler) listCodesPaged(w http.ResponseWriter, r *http.Request, pager codePager) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	res, err := pager.CodesPage(r.Context(), r.URL.Query().Get("q"), r.URL.Query().Get("after"), limit)
	if err != nil {
		if errors.Is(err, store.ErrInvalid) {
			fail(w, http.StatusBadRequest, "bad page cursor")
			return
		}
		h.log.Error("list codes", "err", err)
		fail(w, http.StatusInternalServerError, "could not load codes")
		return
	}
	out := codePageView{Items: make([]codeView, 0, len(res.Codes)), Next: res.Next, Total: res.Total}
	for _, c := range res.Codes {
		out.Items = append(out.Items, viewCode(c))
	}
	reply(w, http.StatusOK, out)
}

// ── create ─────────────────────────────────────────────────────────────────

type createCodeBody struct {
	// Slug is the code; empty asks for a random free one.
	Slug     string `json:"slug"`
	Title    string `json:"title"`
	FolderID string `json:"folder_id"`
	// Attach also starts "send the files to the bot" for the admin.
	Attach bool `json:"attach"`
}

type createdCode struct {
	codeView
	Attach *attachResult `json:"attach,omitempty"`
}

// maxTitle bounds a title; the bot's /title uses the same.
const maxTitle = 200

func newCodeID() (code.ID, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return code.ID("c" + hex.EncodeToString(b[:])), nil
}

func (h *Handler) createCode(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageCodes) {
		return
	}
	var body createCodeBody
	if !decode(w, r, &body) {
		return
	}
	title := strings.TrimSpace(body.Title)
	if len([]rune(title)) > maxTitle {
		fail(w, http.StatusBadRequest, "the title is too long")
		return
	}
	random := strings.TrimSpace(body.Slug) == ""
	var slug code.Slug
	if !random {
		s, err := code.ParseNewSlug(body.Slug)
		if errors.Is(err, code.ErrReservedSlug) {
			fail(w, http.StatusBadRequest, "codes starting with gt1 and codes like ref_123 are reserved for start links")
			return
		}
		if err != nil {
			fail(w, http.StatusBadRequest, "a code has letters, digits, - and _ only, up to 64")
			return
		}
		slug = s
	}

	ctx := r.Context()
	if body.FolderID != "" {
		folders, ok := storeAs[interface {
			Folder(context.Context, string) (store.FolderRow, error)
		}](h)
		if !ok {
			fail(w, http.StatusBadRequest, "could not open folder")
			return
		}
		if _, err := folders.Folder(ctx, body.FolderID); err != nil {
			fail(w, http.StatusBadRequest, "could not open folder")
			return
		}
	}
	var c code.Code
	for try := 0; ; try++ {
		if random {
			maker, ok := storeAs[slugStore](h)
			if !ok {
				fail(w, http.StatusBadRequest, "type a code; automatic codes are not available")
				return
			}
			prefix, _ := h.store.Setting(ctx, settingCodePrefix)
			s, err := maker.NextFreeSlug(ctx, prefix)
			if err != nil {
				h.log.Error("next free slug", "err", err)
				fail(w, http.StatusInternalServerError, "could not pick a code")
				return
			}
			slug = s
		}
		t := title
		if t == "" {
			t = string(slug)
		}
		id, err := newCodeID()
		if err != nil {
			fail(w, http.StatusInternalServerError, "could not create")
			return
		}
		c, err = code.New(id, slug, t, adminOf(r).TelegramID, h.now())
		if err != nil {
			fail(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "code: "))
			return
		}
		if d, ok := storeAs[newCodeDefaulter](h); ok {
			c = d.ApplyNewCodeDefaults(ctx, c) // the instance's default forward lock / auto-delete
		}
		c.Folder = body.FolderID
		err = h.store.SaveCode(ctx, c)
		if err == nil {
			break
		}
		if errors.Is(err, store.ErrConflict) {
			if random && try < 3 {
				continue // taken between the check and the save
			}
			fail(w, http.StatusConflict, "this code already exists")
			return
		}
		h.log.Error("create code", "slug", slug, "err", err)
		fail(w, http.StatusInternalServerError, "could not create")
		return
	}

	out := createdCode{codeView: h.detail(ctx, c)}
	if body.Attach {
		res := h.startAttach(r, c)
		out.Attach = &res
	}
	reply(w, http.StatusCreated, out)
}

// ── prefix ─────────────────────────────────────────────────────────────────

type prefixBody struct {
	Prefix string `json:"prefix"`
}

func (h *Handler) getCodePrefix(w http.ResponseWriter, r *http.Request) {
	p, _ := h.store.Setting(r.Context(), settingCodePrefix)
	reply(w, http.StatusOK, prefixBody{Prefix: p})
}

func (h *Handler) putCodePrefix(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageCodes) {
		return
	}
	var b prefixBody
	if !decode(w, r, &b) {
		return
	}
	p := strings.ToLower(strings.TrimSpace(b.Prefix))
	if len(p) > 20 {
		fail(w, http.StatusBadRequest, "the prefix is at most 20 characters")
		return
	}
	for _, c := range p {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			fail(w, http.StatusBadRequest, "the prefix has lowercase letters, digits, - and _ only")
			return
		}
	}
	if err := h.store.SetSetting(r.Context(), settingCodePrefix, p); err != nil {
		h.log.Error("save prefix", "err", err)
		fail(w, http.StatusInternalServerError, "could not save")
		return
	}
	reply(w, http.StatusOK, prefixBody{Prefix: p})
}

// ── attach ─────────────────────────────────────────────────────────────────

type attachResult struct {
	Waiting bool `json:"waiting"`
	// Notified is false when the bot could not message the admin (they never
	// started it, or blocked it): the panel then tells them to open the bot.
	Notified bool `json:"notified"`
	// Available is false when this deployment cannot take files from the panel.
	Available bool `json:"available"`
}

// startAttach puts the admin into the bot's attach state for c and tells them
// in the chat. Failures are reported in the result, not raised: creating a code
// has succeeded either way.
func (h *Handler) startAttach(r *http.Request, c code.Code) attachResult {
	br, ok := ext[attachBridge](h, ExtAttach)
	if !ok {
		return attachResult{}
	}
	res := attachResult{Available: true}
	user := adminOf(r).TelegramID
	if err := br.Request(r.Context(), user, c.ID, c.Slug); err != nil {
		h.log.Error("attach request", "slug", c.Slug, "err", err)
		return res
	}
	res.Waiting = true
	if h.msg != nil {
		text := fmt.Sprintf("فایل‌های کد <b>%s</b> را همین‌جا بفرستید؛ وقتی تمام شد /done بزنید.", c.Slug)
		if _, err := h.msg.SendMessage(r.Context(), user, text, nil); err == nil {
			res.Notified = true
		} else {
			h.log.Info("attach notice not delivered", "user", user, "err", err)
		}
	}
	return res
}

func (h *Handler) attachRequest(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageCodes) {
		return
	}
	c, ok := h.loadCode(w, r)
	if !ok {
		return
	}
	res := h.startAttach(r, c)
	if !res.Available {
		fail(w, http.StatusServiceUnavailable, "adding files from the panel is not available")
		return
	}
	reply(w, http.StatusOK, res)
}

func (h *Handler) attachCancel(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageCodes) {
		return
	}
	if _, ok := h.loadCode(w, r); !ok {
		return
	}
	br, ok := ext[attachBridge](h, ExtAttach)
	if !ok {
		fail(w, http.StatusServiceUnavailable, "adding files from the panel is not available")
		return
	}
	if err := br.Cancel(r.Context(), adminOf(r).TelegramID); err != nil {
		h.log.Error("attach cancel", "err", err)
		fail(w, http.StatusInternalServerError, "could not stop")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type attachStatusView struct {
	Waiting   bool      `json:"waiting"`
	Available bool      `json:"available"`
	Items     int       `json:"items"`
	UpdatedAt time.Time `json:"updated_at"`
}

// attachStatus is what the panel polls while the admin sends files: whether
// the bot is still waiting for them and how many the code has now. It needs
// manage_codes because it reveals the admin's own conversation state.
func (h *Handler) attachStatus(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageCodes) {
		return
	}
	c, ok := h.loadCode(w, r)
	if !ok {
		return
	}
	out := attachStatusView{Items: len(c.Items), UpdatedAt: c.UpdatedAt}
	if br, ok := ext[attachBridge](h, ExtAttach); ok {
		out.Available = true
		waiting, err := br.Waiting(r.Context(), adminOf(r).TelegramID, c.Slug)
		if err != nil {
			h.log.Warn("attach status", "err", err)
		}
		out.Waiting = waiting
	}
	reply(w, http.StatusOK, out)
}

// ── items ──────────────────────────────────────────────────────────────────

func (h *Handler) itemStore(w http.ResponseWriter) (codeItemStore, bool) {
	is, ok := storeAs[codeItemStore](h)
	if !ok {
		fail(w, http.StatusNotImplemented, "editing files is not available")
	}
	return is, ok
}

func itemFailure(h *Handler, w http.ResponseWriter, what string, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, "no such file in this code")
	case errors.Is(err, store.ErrInvalid):
		// The store's sentence is already written for a person.
		msg := strings.TrimSuffix(err.Error(), ": "+store.ErrInvalid.Error())
		if i := strings.Index(msg, ": "); i >= 0 {
			msg = msg[i+2:]
		}
		fail(w, http.StatusBadRequest, msg)
	default:
		h.log.Error(what, "err", err)
		fail(w, http.StatusInternalServerError, "could not save")
	}
}

// reloaded answers with the code's fresh detail.
func (h *Handler) reloaded(w http.ResponseWriter, r *http.Request, c code.Code) {
	fresh, err := h.store.CodeBySlug(r.Context(), c.Slug)
	if err != nil {
		h.log.Error("reload code", "slug", c.Slug, "err", err)
		fail(w, http.StatusInternalServerError, "could not load")
		return
	}
	reply(w, http.StatusOK, h.detail(r.Context(), fresh))
}

func (h *Handler) reorderItems(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageCodes) {
		return
	}
	c, ok := h.loadCode(w, r)
	if !ok {
		return
	}
	is, ok := h.itemStore(w)
	if !ok {
		return
	}
	var body struct {
		// Order lists the current positions in the order they should have.
		Order []int `json:"order"`
	}
	if !decode(w, r, &body) {
		return
	}
	if err := is.ReorderItems(r.Context(), c.ID, body.Order); err != nil {
		itemFailure(h, w, "reorder items", err)
		return
	}
	h.reloaded(w, r, c)
}

func itemPos(w http.ResponseWriter, r *http.Request) (int, bool) {
	p, err := strconv.Atoi(r.PathValue("pos"))
	if err != nil || p < 0 {
		fail(w, http.StatusNotFound, "no such file in this code")
		return 0, false
	}
	return p, true
}

func (h *Handler) captionItem(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageCodes) {
		return
	}
	c, ok := h.loadCode(w, r)
	if !ok {
		return
	}
	pos, ok := itemPos(w, r)
	if !ok {
		return
	}
	is, ok := h.itemStore(w)
	if !ok {
		return
	}
	var body struct {
		Caption string `json:"caption"`
	}
	if !decode(w, r, &body) {
		return
	}
	if err := is.SetItemCaption(r.Context(), c.ID, pos, body.Caption); err != nil {
		itemFailure(h, w, "set caption", err)
		return
	}
	h.reloaded(w, r, c)
}

// addLinkItem appends a link item: an https address delivered with a URL
// button. The same validation as the bot's (code.ParseLink).
func (h *Handler) addLinkItem(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageCodes) {
		return
	}
	c, ok := h.loadCode(w, r)
	if !ok {
		return
	}
	is, ok := storeAs[itemAdder](h)
	if !ok {
		fail(w, http.StatusNotImplemented, "editing files is not available")
		return
	}
	var body struct {
		URL     string `json:"url"`
		Text    string `json:"text"`
		Caption string `json:"caption"`
	}
	if !decode(w, r, &body) {
		return
	}
	it, err := code.NewLinkItem(body.URL, body.Text, body.Caption)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := is.AddItem(r.Context(), c.ID, it); err != nil {
		itemFailure(h, w, "add link", err)
		return
	}
	h.reloaded(w, r, c)
}

func (h *Handler) removeItem(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageCodes) {
		return
	}
	c, ok := h.loadCode(w, r)
	if !ok {
		return
	}
	pos, ok := itemPos(w, r)
	if !ok {
		return
	}
	is, ok := h.itemStore(w)
	if !ok {
		return
	}
	if err := is.RemoveItem(r.Context(), c.ID, pos); err != nil {
		itemFailure(h, w, "remove item", err)
		return
	}
	h.reloaded(w, r, c)
}

// ── rename ─────────────────────────────────────────────────────────────────

func (h *Handler) renameCode(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageCodes) {
		return
	}
	c, ok := h.loadCode(w, r)
	if !ok {
		return
	}
	var body struct {
		Slug string `json:"slug"`
	}
	if !decode(w, r, &body) {
		return
	}
	to, err := code.ParseNewSlug(body.Slug)
	if errors.Is(err, code.ErrReservedSlug) {
		fail(w, http.StatusBadRequest, "codes starting with gt1 and codes like ref_123 are reserved for start links")
		return
	}
	if err != nil {
		fail(w, http.StatusBadRequest, "a code has letters, digits, - and _ only, up to 64")
		return
	}
	rn, ok := storeAs[codeRenamer](h)
	if !ok {
		fail(w, http.StatusNotImplemented, "renaming is not available")
		return
	}
	if to == c.Slug {
		reply(w, http.StatusOK, h.detail(r.Context(), c))
		return
	}
	if err := rn.RenameCode(r.Context(), c.ID, to); err != nil {
		if errors.Is(err, store.ErrConflict) {
			fail(w, http.StatusConflict, "this code already exists")
			return
		}
		h.log.Error("rename code", "slug", c.Slug, "err", err)
		fail(w, http.StatusInternalServerError, "could not rename")
		return
	}
	fresh, err := h.store.CodeBySlug(r.Context(), to)
	if err != nil {
		h.log.Error("reload renamed code", "slug", to, "err", err)
		fail(w, http.StatusInternalServerError, "could not load")
		return
	}
	reply(w, http.StatusOK, h.detail(r.Context(), fresh))
}

// ── send me ────────────────────────────────────────────────────────────────

type sendMeView struct {
	Sent    int `json:"sent"`
	Skipped int `json:"skipped"` // files uploaded under an old token
	Failed  int `json:"failed"`
}

// sendMe sends the code's files to the admin who asked, in their own chat with
// the bot, ignoring the code's gates: it is how they check what they built,
// and the only recipient is the admin. It is not a delivery, so it is not
// counted and it ignores the download cap. (It sends each file plainly; the
// bot's /sendme goes through the delivery pipeline's send stage instead.)
func (h *Handler) sendMe(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageCodes) {
		return
	}
	c, ok := h.loadCode(w, r)
	if !ok {
		return
	}
	fs, ok := h.fileSender()
	if !ok {
		fail(w, http.StatusNotImplemented, "sending files is not available")
		return
	}
	if len(c.Items) == 0 {
		fail(w, http.StatusBadRequest, "this code has no files yet")
		return
	}
	to := adminOf(r).TelegramID
	var out sendMeView
	for _, it := range c.Items {
		if it.TokenFingerprint != h.fp {
			out.Skipped++
			continue
		}
		if _, err := fs.SendFile(r.Context(), to, string(it.Kind), it.FileID, it.Caption); err != nil {
			h.log.Info("send-me", "slug", c.Slug, "position", it.Position, "err", err)
			out.Failed++
			if blocked(err) {
				fail(w, http.StatusConflict, "open the bot in Telegram and press Start first; it cannot message you yet")
				return
			}
			continue
		}
		out.Sent++
	}
	reply(w, http.StatusOK, out)
}

// ── stats ──────────────────────────────────────────────────────────────────

type codeNumbersView struct {
	Total       int        `json:"total"`
	UniqueUsers int        `json:"unique_users"`
	Last24h     int        `json:"last_24h"`
	Last7d      int        `json:"last_7d"`
	Last30d     int        `json:"last_30d"`
	FirstAt     *time.Time `json:"first_at"`
	LastAt      *time.Time `json:"last_at"`
	Daily       []dayView  `json:"daily"`
	// Locks are this code's channel locks with how each channel performed
	// across every code that uses it (a membership belongs to the channel,
	// not to one code).
	Locks []lockView `json:"locks"`
}

func (h *Handler) codeStats(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ViewStats) {
		return
	}
	c, ok := h.loadCode(w, r)
	if !ok {
		return
	}
	nums, ok := storeAs[codeNumbersStore](h)
	if !ok {
		fail(w, http.StatusNotImplemented, "per-code numbers are not available")
		return
	}
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	d, err := nums.DeliveriesForCode(r.Context(), c.ID, days)
	if err != nil {
		h.log.Error("code stats", "slug", c.Slug, "err", err)
		fail(w, http.StatusInternalServerError, "could not load stats")
		return
	}
	v := codeNumbersView{Total: d.Total, UniqueUsers: d.UniqueUsers, Last24h: d.Last24h, Last7d: d.Last7d, Last30d: d.Last30d,
		Daily: make([]dayView, 0, len(d.Daily)), Locks: h.detail(r.Context(), c).Locks}
	if !d.FirstAt.IsZero() {
		t := d.FirstAt
		v.FirstAt = &t
	}
	if !d.LastAt.IsZero() {
		t := d.LastAt
		v.LastAt = &t
	}
	for _, day := range d.Daily {
		v.Daily = append(v.Daily, dayView{Day: day.Day.Format("2006-01-02"), Count: day.Count})
	}
	reply(w, http.StatusOK, v)
}

// blocked reports Telegram's "the user blocked the bot / never started it".
func blocked(err error) bool {
	var apiErr *tg.APIError
	return errors.As(err, &apiErr) && apiErr.IsBlocked()
}

// newCodeDefaulter applies the instance's delivery defaults to a new code.
type newCodeDefaulter interface {
	ApplyNewCodeDefaults(ctx context.Context, c code.Code) code.Code
}
