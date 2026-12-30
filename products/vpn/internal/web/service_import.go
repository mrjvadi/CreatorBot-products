package web

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// maxImportBytes bounds an import file; maxImportRows the accounts in it.
const (
	maxImportBytes = 512 << 10
	maxImportRows  = store.MaxBulk
)

// The reasons a row of an import is refused or what it will do.
const (
	rowCreate        = "create"            // the account is made on the panel
	rowAdopt         = "adopt"             // the account already exists on the panel and is taken over
	rowBadUsername   = "bad_username"      // not 3-32 of a-z 0-9 _
	rowBadUser       = "bad_user"          // telegram_id is not a positive number
	rowBadPanel      = "bad_panel"         // no such panel, or a manual one
	rowBadVolume     = "bad_volume"        // not a number between 0 and 100000
	rowBadDate       = "bad_date"          // not YYYY-MM-DD or RFC 3339
	rowBadNote       = "bad_note"          // longer than 500 characters
	rowDuplicate     = "duplicate_in_file" // the same account twice in the file
	rowManaged       = "already_managed"   // the bot already has a service for it
	rowPanelDown     = "panel_unavailable" // the panel did not answer
	rowApplyRejected = "rejected"          // the panel refused it at apply time
)

// importRow is one account of the file and, after checking, what will happen.
type importRow struct {
	Line      int        `json:"line"`
	Username  string     `json:"username"`
	UserID    int64      `json:"telegram_id"`
	PanelID   int        `json:"panel_id"`
	VolumeGB  float64    `json:"volume_gb"`
	ExpiresAt *time.Time `json:"expires_at"`
	Note      string     `json:"note"`
	Action    string     `json:"action"` // create, adopt, or the reason it is refused
	OK        bool       `json:"ok"`
	Applied   bool       `json:"applied,omitempty"`
}

// importColumns are the headers a CSV may use; username, telegram_id and
// panel_id are required.
func importColumns() []string {
	return []string{"username", "telegram_id", "panel_id", "volume_gb", "expires_at", "note"}
}

var errBadFile = errors.New("bad import file")

// parseImport reads the file into raw rows. Anything wrong with the file as a
// whole (unreadable, no header, a missing column, too many rows) is an error
// and nothing is previewed or applied.
func parseImport(format, text string) ([]map[string]string, error) {
	var rows []map[string]string
	var err error
	switch format {
	case "csv":
		rows, err = parseCSV(text)
	case "json":
		rows, err = parseJSON(text)
	default:
		err = fmt.Errorf("%w: format must be csv or json", errBadFile)
	}
	if err == nil && len(rows) > maxImportRows {
		err = fmt.Errorf("%w: more than %d accounts", errBadFile, maxImportRows)
	}
	return rows, err
}

func parseCSV(text string) ([]map[string]string, error) {
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(text, "\ufeff")))
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	recs, err := r.ReadAll()
	if err != nil || len(recs) < 2 {
		return nil, fmt.Errorf("%w: unreadable csv or no rows", errBadFile)
	}
	head := make([]string, len(recs[0]))
	for i, h := range recs[0] {
		head[i] = strings.ToLower(strings.TrimSpace(h))
	}
	for _, need := range importColumns()[:3] {
		if !hasWord(head, need) {
			return nil, fmt.Errorf("%w: column %s is missing", errBadFile, need)
		}
	}
	rows := make([]map[string]string, 0, len(recs)-1)
	for _, rec := range recs[1:] {
		m := map[string]string{}
		for i, c := range rec {
			if i < len(head) {
				m[head[i]] = strings.TrimSpace(c)
			}
		}
		rows = append(rows, m)
	}
	return rows, nil
}

func parseJSON(text string) ([]map[string]string, error) {
	var items []map[string]any
	if err := json.Unmarshal([]byte(text), &items); err != nil || len(items) == 0 {
		return nil, fmt.Errorf("%w: json must be a non-empty list of objects", errBadFile)
	}
	rows := make([]map[string]string, 0, len(items))
	for _, it := range items {
		m := map[string]string{}
		for k, v := range it {
			switch x := v.(type) {
			case string:
				m[strings.ToLower(k)] = strings.TrimSpace(x)
			case float64:
				m[strings.ToLower(k)] = strconv.FormatFloat(x, 'f', -1, 64)
			case nil:
			default:
				return nil, fmt.Errorf("%w: field %s must be text or a number", errBadFile, k)
			}
		}
		rows = append(rows, m)
	}
	return rows, nil
}

func hasWord(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func parseDate(s string) (*time.Time, bool) {
	if s == "" {
		return nil, true
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return &t, true
		}
	}
	return nil, false
}

// checkRow fills a row from its raw fields; Action is the refusal reason when
// the fields are wrong. It does not talk to a panel.
func checkRow(line int, m map[string]string) importRow {
	row := importRow{Line: line, Username: strings.ToLower(m["username"]), Note: m["note"]}
	if panel.CheckUsername(row.Username) != nil {
		row.Action = rowBadUsername
		return row
	}
	id, err := strconv.ParseInt(m["telegram_id"], 10, 64)
	if err != nil || id <= 0 {
		row.Action = rowBadUser
		return row
	}
	row.UserID = id
	pid, err := strconv.Atoi(m["panel_id"])
	if err != nil || pid <= 0 {
		row.Action = rowBadPanel
		return row
	}
	row.PanelID = pid
	if v := m["volume_gb"]; v != "" {
		gb, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(gb) || gb < 0 || gb > 100000 {
			row.Action = rowBadVolume
			return row
		}
		row.VolumeGB = gb
	}
	exp, ok := parseDate(m["expires_at"])
	if !ok {
		row.Action = rowBadDate
		return row
	}
	row.ExpiresAt = exp
	if utf8.RuneCountInString(row.Note) > 500 {
		row.Action = rowBadNote
	}
	return row
}

// planImport checks every row against the store and the panels (each panel's
// account list is read once) and says what apply would do.
func (s *session) planImport(raw []map[string]string) []importRow {
	rows := make([]importRow, 0, len(raw))
	seen := map[string]bool{}
	byPanel := map[int]map[string]panel.User{}
	down := map[int]bool{}
	for i, m := range raw {
		row := checkRow(i+2, m)
		if row.Action == "" {
			key := strconv.Itoa(row.PanelID) + "/" + row.Username
			if seen[key] {
				row.Action = rowDuplicate
			}
			seen[key] = true
		}
		if row.Action == "" {
			row.Action = s.classifyRow(row, byPanel, down)
		}
		row.OK = row.Action == rowCreate || row.Action == rowAdopt
		rows = append(rows, row)
	}
	return rows
}

func (s *session) classifyRow(row importRow, byPanel map[int]map[string]panel.User, down map[int]bool) string {
	pn, err := s.h.Store.Panel(s.ctx, row.PanelID)
	if err != nil || pn.Kind == panel.KindManual {
		return rowBadPanel
	}
	if _, err := s.h.Store.ServiceByRemote(s.ctx, row.PanelID, row.Username); err == nil {
		return rowManaged
	}
	if down[row.PanelID] {
		return rowPanelDown
	}
	accounts, ok := byPanel[row.PanelID]
	if !ok {
		drv, err := s.driver(row.PanelID)
		var users []panel.User
		if err == nil {
			users, err = drv.ListUsers(s.ctx)
		}
		if err != nil {
			down[row.PanelID] = true
			return rowPanelDown
		}
		accounts = make(map[string]panel.User, len(users))
		for _, u := range users {
			accounts[u.Username] = u
		}
		byPanel[row.PanelID] = accounts
	}
	if _, found := accounts[row.Username]; found {
		return rowAdopt
	}
	return rowCreate
}

// importBody is the file and whether to apply it.
type importBody struct {
	Format string `json:"format"`
	Text   string `json:"text"`
	Apply  bool   `json:"apply"`
}

func summarize(rows []importRow) map[string]int {
	c := map[string]int{"create": 0, "adopt": 0, "refused": 0}
	for _, r := range rows {
		switch r.Action {
		case rowCreate:
			c["create"]++
		case rowAdopt:
			c["adopt"]++
		default:
			c["refused"]++
		}
	}
	return c
}

// importServices previews a file, or applies it. Apply checks everything
// again: it never trusts what a preview said.
func (h *Handler) importServices(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Users) {
		return
	}
	var b importBody
	dec := json.NewDecoder(io.LimitReader(r.Body, maxImportBytes+1024))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&b); err != nil || len(b.Text) > maxImportBytes {
		fail(w, http.StatusBadRequest, "bad_body", msgBadBody)
		return
	}
	if h.Open == nil {
		fail(w, http.StatusServiceUnavailable, "unavailable", msgNoOpen)
		return
	}
	raw, err := parseImport(b.Format, b.Text)
	if err != nil {
		fail(w, http.StatusBadRequest, "bad_file", lang.M("web.import.unreadable"))
		return
	}
	sess := h.newSession(w, r)
	rows := sess.planImport(raw)
	if !b.Apply {
		panelapi.Reply(w, http.StatusOK, map[string]any{"rows": rows, "summary": summarize(rows)})
		return
	}
	applied, failed := 0, 0
	for i := range rows {
		if !rows[i].OK {
			continue
		}
		if err := sess.applyRow(rows[i]); err != nil {
			rows[i].OK, rows[i].Action = false, rowApplyRejected
			failed++
			h.Log.Info("import row failed", "line", rows[i].Line, "err", err)
			continue
		}
		rows[i].Applied = true
		applied++
	}
	h.audit(r, "service.import", "import", map[string]any{"rows": len(rows), "applied": applied, "failed": failed})
	panelapi.Reply(w, http.StatusOK, map[string]any{"rows": rows, "summary": summarize(rows), "applied": applied, "failed": failed})
}

// applyRow makes one row real: the account is made on the panel (or read
// from it) and recorded as a service of the customer.
func (s *session) applyRow(row importRow) error {
	drv, err := s.driver(row.PanelID)
	if err != nil {
		return err
	}
	var acct *panel.User
	if row.Action == rowAdopt {
		acct, err = drv.GetUser(s.ctx, row.Username)
	} else {
		req := panel.CreateRequest{Username: row.Username, DataLimit: limitBytes(row.VolumeGB)}
		if row.ExpiresAt != nil {
			req.ExpiresAt = *row.ExpiresAt
		}
		acct, err = drv.CreateUser(s.ctx, req)
	}
	if err != nil {
		return err
	}
	if _, _, err := s.h.Store.EnsureUser(s.ctx, row.UserID, ""); err != nil {
		return err
	}
	in := store.NewService{UserID: row.UserID, ProductTitle: lang.Say(s.lang, importedTitle), Currency: "IRT", PanelID: row.PanelID,
		Username: row.Username, Status: serviceStatus(acct.Status), VolumeBytes: acct.DataLimit, SubURL: acct.SubURL, Note: row.Note}
	if !acct.ExpiresAt.IsZero() {
		t := acct.ExpiresAt
		in.ExpiresAt = &t
	}
	if !acct.OnlineAt.IsZero() {
		t := acct.OnlineAt
		in.OnlineAt = &t
	}
	svc, _, err := s.h.Store.CreateService(s.ctx, in)
	if err != nil {
		return err
	}
	s.h.audit2(s.ctx, s.actor, "service.import_row", fmt.Sprintf("service:%d", svc.ID),
		map[string]any{"user": row.UserID, "account": row.Username, "mode": row.Action})
	return nil
}

// importedTitle is the product name of a service that was not sold by the bot.
var importedTitle = lang.M("web.import.title") //nolint:gochecknoglobals // words read from the embedded files

// exportServices streams the list (the filter of the query string, up to
// store.MaxBulk rows) as a CSV the import accepts. Cells that a spreadsheet
// would run as a formula are made harmless. It carries no subscription link.
func (h *Handler) exportServices(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Users) {
		return
	}
	sq, ok := h.queryOf(r)
	if !ok {
		badField(w, "state", msgInvalid)
		return
	}
	list, _, err := h.Store.ServicesMatching(r.Context(), sq)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="services.csv"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte("\ufeff"))
	cw := csv.NewWriter(w)
	_ = cw.Write(append(importColumns(), "status", "used_gb", "product", "location", "created_at", "online_at", "service_id"))
	for _, v := range list {
		exp, seen := "", ""
		if v.ExpiresAt != nil {
			exp = v.ExpiresAt.UTC().Format(time.RFC3339)
		}
		if v.OnlineAt != nil {
			seen = v.OnlineAt.UTC().Format(time.RFC3339)
		}
		_ = cw.Write([]string{safeCell(v.Username), strconv.FormatInt(v.UserID, 10), strconv.Itoa(v.PanelID), gbText(v.VolumeBytes), exp,
			safeCell(v.Note), v.Status, gbText(v.UsedBytes), safeCell(v.ProductTitle), safeCell(v.LocationLabel),
			v.CreatedAt.UTC().Format(time.RFC3339), seen, strconv.FormatInt(v.ID, 10)})
	}
	cw.Flush()
	h.audit(r, "service.export", "export", map[string]any{"rows": len(list), "state": sq.State})
}

func gbText(bytes int64) string {
	return strconv.FormatFloat(float64(bytes)/float64(gib), 'f', -1, 64)
}

// safeCell stops a spreadsheet from running a cell as a formula.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
