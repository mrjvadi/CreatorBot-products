package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/upload"
)

// Lane H: user uploads with an admin approval queue. The bot's buttons call the
// same upload.Service, so a decision means the same thing from either surface.
//
//	GET    /api/uploads?status=&cursor=     the queue, newest first           (manage codes)
//	POST   /api/uploads/{id}/approve        makes the code                    (manage codes)
//	POST   /api/uploads/{id}/reject         {reason}                          (manage codes)
//	POST   /api/uploads/{id}/send-me        the file, in the admin's own chat (manage codes)
//	GET    /api/uploads/settings                                              (manage settings)
//	PUT    /api/uploads/settings            {on, daily_cap, max_mb}           (manage settings)
//	GET    /api/uploads/bans                                                  (manage users)
//	POST   /api/uploads/bans                {telegram_id, reason}             (manage users)
//	DELETE /api/uploads/bans/{telegram_id}                                    (manage users)
//
// There is no bulk approve: this feature carries the risk of illegal content,
// so each file is looked at. Errors are {error} as everywhere, with a stable
// "reason" where the panel must tell cases apart (not_found, already_decided,
// wrong_token, gone, bad_reason, bad_status, not_available).

type uploadWebStore interface {
	upload.Store
	UploadRequests(ctx context.Context, status upload.Status, before int64, limit int) ([]upload.Request, int64, error)
	PendingUploads(ctx context.Context) (int, error)
	UploadSettings(ctx context.Context) (upload.Settings, error)
	SaveUploadSettings(ctx context.Context, v upload.Settings, by int64) error
	UploadBans(ctx context.Context) ([]upload.Ban, error)
	BanUploader(ctx context.Context, telegramID, by int64, reason string) error
	UnbanUploader(ctx context.Context, telegramID, by int64) error
}

// The real store must satisfy the lane's interface, or the routes vanish at run
// time with no error anywhere. Checked at build time.
var _ uploadWebStore = (*store.Store)(nil)

func init() { registrars = append(registrars, registerUploads) }

type uploadView struct {
	ID         int64  `json:"id"`
	TelegramID int64  `json:"telegram_id"`
	Name       string `json:"name"`
	Username   string `json:"username"`
	Kind       string `json:"kind"`
	Size       int64  `json:"size"`
	Caption    string `json:"caption"`
	// Emoji are the custom emoji inside Caption.
	Emoji  []emojiSpan `json:"emoji,omitempty"`
	Status string      `json:"status"`
	// Reason is the rejection reason: spam, inappropriate, duplicate, other, or "".
	Reason    string     `json:"reason"`
	CodeSlug  string     `json:"code_slug,omitempty"`
	DecidedBy int64      `json:"decided_by,omitempty"`
	DecidedAt *time.Time `json:"decided_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	// CanPreview: the file is still there (not rejected).
	CanPreview bool `json:"can_preview"`
	// ForeignToken: received under another bot token; it cannot be sent, so
	// approving it is refused (reason wrong_token).
	ForeignToken bool `json:"foreign_token"`
}

func (h *Handler) viewUpload(r upload.Request) uploadView {
	v := uploadView{ID: r.ID, TelegramID: r.TelegramID, Name: r.Name, Username: r.Username, Kind: string(r.Kind), Size: r.FileSize,
		Caption: r.Caption, Emoji: captionEmoji(r.CaptionEntities), Status: string(r.Status), Reason: r.RejectReason, CodeSlug: string(r.CodeSlug), DecidedBy: r.DecidedBy,
		CreatedAt: r.CreatedAt, CanPreview: r.FileID != "", ForeignToken: r.TokenFingerprint != h.fp}
	if !r.DecidedAt.IsZero() {
		t := r.DecidedAt
		v.DecidedAt = &t
	}
	return v
}

type uploadSettingsView struct {
	On       bool `json:"on"`
	DailyCap int  `json:"daily_cap"`
	MaxMB    int  `json:"max_mb"`
	// The bounds and the fixed queue size, so the page validates before sending.
	MinDailyCap int `json:"min_daily_cap"`
	MaxDailyCap int `json:"max_daily_cap"`
	MinMaxMB    int `json:"min_max_mb"`
	MaxMaxMB    int `json:"max_max_mb"`
	QueueMax    int `json:"queue_max"`
}

func viewUploadSettings(s upload.Settings) uploadSettingsView {
	return uploadSettingsView{On: s.On, DailyCap: s.DailyCap, MaxMB: s.MaxMB,
		MinDailyCap: upload.MinDailyCap, MaxDailyCap: upload.MaxDailyCap, MinMaxMB: upload.MinMaxMB, MaxMaxMB: upload.MaxMaxMB, QueueMax: upload.QueueMax}
}

type uploadBanView struct {
	TelegramID int64     `json:"telegram_id"`
	BannedBy   int64     `json:"banned_by"`
	Reason     string    `json:"reason"`
	CreatedAt  time.Time `json:"created_at"`
}

// failReason is fail with a stable machine-readable reason next to the sentence.
func failReason(w http.ResponseWriter, status int, msg, reason string) {
	reply(w, status, map[string]string{"error": msg, "reason": reason})
}

func registerUploads(h *Handler, mux *http.ServeMux) {
	us, ok := storeAs[uploadWebStore](h)
	if !ok {
		return
	}
	svc := upload.New(upload.Config{
		Texts: h.texts,
		Store: us, Messenger: h.msg, Fingerprint: h.fp, Now: h.now, Log: h.log,
		Prefix: func(ctx context.Context) string { p, _ := h.store.Setting(ctx, settingCodePrefix); return p },
		Link: func(slug code.Slug) string {
			if h.username == "" {
				return ""
			}
			return "https://t.me/" + h.username + "?start=" + string(slug)
		},
	})

	reqID := func(w http.ResponseWriter, r *http.Request) (int64, bool) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			failReason(w, http.StatusBadRequest, "a request id is a number", "bad_id")
			return 0, false
		}
		return id, true
	}
	// decisionFailed answers a decision that did not happen. It reports whether
	// it wrote an answer.
	decisionFailed := func(w http.ResponseWriter, out upload.Outcome, err error) {
		var de *upload.DecidedError
		switch {
		case errors.As(err, &de):
			reply(w, http.StatusConflict, map[string]any{
				"error": "this request was already decided", "reason": "already_decided",
				"request": h.viewUpload(de.Request),
			})
		case errors.Is(err, upload.ErrWrongToken):
			failReason(w, http.StatusConflict, "this file was received under another bot token and cannot be sent", "wrong_token")
		case errors.Is(err, store.ErrNotFound):
			failReason(w, http.StatusNotFound, "no such request", "not_found")
		case errors.Is(err, store.ErrInvalid):
			failReason(w, http.StatusBadRequest, strings.TrimSuffix(err.Error(), ": "+store.ErrInvalid.Error()), "bad_reason")
		default:
			h.log.Error("upload decision", "err", err)
			fail(w, http.StatusInternalServerError, "could not save")
		}
	}

	mux.HandleFunc("GET /api/uploads", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageCodes) {
			return
		}
		q := r.URL.Query()
		status := upload.Status(q.Get("status"))
		if status == "" {
			status = upload.Pending
		}
		if !status.Valid() {
			failReason(w, http.StatusBadRequest, "status must be pending, approved or rejected", "bad_status")
			return
		}
		var before int64
		if c := q.Get("cursor"); c != "" {
			n, err := strconv.ParseInt(c, 10, 64)
			if err != nil || n < 0 {
				failReason(w, http.StatusBadRequest, "bad page cursor", "bad_cursor")
				return
			}
			before = n
		}
		list, next, err := us.UploadRequests(r.Context(), status, before, 50)
		if err != nil {
			h.log.Error("list uploads", "err", err)
			fail(w, http.StatusInternalServerError, "could not load")
			return
		}
		pending, err := us.PendingUploads(r.Context())
		if err != nil {
			h.log.Error("count uploads", "err", err)
			fail(w, http.StatusInternalServerError, "could not load")
			return
		}
		set, _ := us.UploadSettings(r.Context())
		out := struct {
			Enabled      bool         `json:"enabled"`
			Status       string       `json:"status"`
			PendingTotal int          `json:"pending_total"`
			Items        []uploadView `json:"items"`
			Next         string       `json:"next"`
		}{Enabled: set.On, Status: string(status), PendingTotal: pending, Items: make([]uploadView, 0, len(list))}
		for _, x := range list {
			out.Items = append(out.Items, h.viewUpload(x))
		}
		if next > 0 {
			out.Next = strconv.FormatInt(next, 10)
		}
		reply(w, http.StatusOK, out)
	})

	mux.HandleFunc("POST /api/uploads/{id}/approve", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageCodes) {
			return
		}
		id, ok := reqID(w, r)
		if !ok {
			return
		}
		out, err := svc.Approve(r.Context(), id, adminOf(r).TelegramID)
		if err != nil {
			decisionFailed(w, out, err)
			return
		}
		reply(w, http.StatusOK, map[string]any{
			"request": h.viewUpload(out.Request), "code": map[string]string{"id": string(out.Code.ID), "slug": string(out.Code.Slug)},
			"archived": out.Archived, "archive": string(out.Archive), "notified": out.Notified,
		})
	})

	mux.HandleFunc("POST /api/uploads/{id}/reject", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageCodes) {
			return
		}
		id, ok := reqID(w, r)
		if !ok {
			return
		}
		var in struct {
			Reason string `json:"reason"`
		}
		if r.ContentLength != 0 && !decode(w, r, &in) { // no body at all means no reason
			return
		}
		if !upload.ValidReason(in.Reason) {
			failReason(w, http.StatusBadRequest, "the reason is one of spam, inappropriate, duplicate, other", "bad_reason")
			return
		}
		out, err := svc.Reject(r.Context(), id, adminOf(r).TelegramID, in.Reason)
		if err != nil {
			decisionFailed(w, out, err)
			return
		}
		reply(w, http.StatusOK, map[string]any{"request": h.viewUpload(out.Request), "notified": out.Notified})
	})

	mux.HandleFunc("POST /api/uploads/{id}/send-me", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageCodes) {
			return
		}
		id, ok := reqID(w, r)
		if !ok {
			return
		}
		err := svc.Preview(r.Context(), id, adminOf(r).TelegramID)
		switch {
		case err == nil:
			reply(w, http.StatusOK, map[string]bool{"sent": true})
		case errors.Is(err, store.ErrNotFound):
			failReason(w, http.StatusNotFound, "no such request", "not_found")
		case errors.Is(err, upload.ErrGone):
			failReason(w, http.StatusConflict, "this file was removed when the request was rejected", "gone")
		case errors.Is(err, upload.ErrWrongToken):
			failReason(w, http.StatusConflict, "this file was received under another bot token and cannot be sent", "wrong_token")
		case blocked(err):
			failReason(w, http.StatusConflict, "open the bot in Telegram and press Start first; it cannot message you yet", "blocked")
		case errors.Is(err, upload.ErrUnavailable):
			failReason(w, http.StatusNotImplemented, "sending files is not available", "not_available")
		default:
			h.log.Info("upload send-me", "request", id, "err", err)
			failReason(w, http.StatusBadGateway, "could not send", "send_failed")
		}
	})

	mux.HandleFunc("GET /api/uploads/settings", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageSettings) {
			return
		}
		s, err := us.UploadSettings(r.Context())
		if err != nil {
			h.log.Error("upload settings", "err", err)
			fail(w, http.StatusInternalServerError, "could not load")
			return
		}
		reply(w, http.StatusOK, viewUploadSettings(s))
	})

	mux.HandleFunc("PUT /api/uploads/settings", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageSettings) {
			return
		}
		// A field left out keeps its current value.
		var in struct {
			On       *bool `json:"on"`
			DailyCap *int  `json:"daily_cap"`
			MaxMB    *int  `json:"max_mb"`
		}
		if !decode(w, r, &in) {
			return
		}
		cur, err := us.UploadSettings(r.Context())
		if err != nil {
			h.log.Error("upload settings", "err", err)
			fail(w, http.StatusInternalServerError, "could not load")
			return
		}
		if in.On != nil {
			cur.On = *in.On
		}
		if in.DailyCap != nil {
			cur.DailyCap = *in.DailyCap
		}
		if in.MaxMB != nil {
			cur.MaxMB = *in.MaxMB
		}
		if err := cur.Validate(); err != nil {
			failReason(w, http.StatusBadRequest, err.Error(), "bad_settings")
			return
		}
		if err := us.SaveUploadSettings(r.Context(), cur, adminOf(r).TelegramID); err != nil {
			h.log.Error("save upload settings", "err", err)
			fail(w, http.StatusInternalServerError, "could not save")
			return
		}
		reply(w, http.StatusOK, viewUploadSettings(cur))
	})

	mux.HandleFunc("GET /api/uploads/bans", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageUsers) {
			return
		}
		list, err := us.UploadBans(r.Context())
		if err != nil {
			h.log.Error("upload bans", "err", err)
			fail(w, http.StatusInternalServerError, "could not load")
			return
		}
		out := make([]uploadBanView, len(list))
		for i, b := range list {
			out[i] = uploadBanView{TelegramID: b.TelegramID, BannedBy: b.BannedBy, Reason: b.Reason, CreatedAt: b.CreatedAt}
		}
		reply(w, http.StatusOK, map[string]any{"bans": out})
	})

	mux.HandleFunc("POST /api/uploads/bans", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageUsers) {
			return
		}
		var in struct {
			TelegramID int64  `json:"telegram_id"`
			Reason     string `json:"reason"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.TelegramID <= 0 {
			failReason(w, http.StatusBadRequest, "telegram id must be a number", "bad_id")
			return
		}
		if len([]rune(in.Reason)) > 200 {
			failReason(w, http.StatusBadRequest, "the reason is at most 200 characters", "bad_reason")
			return
		}
		by := adminOf(r).TelegramID
		if err := us.BanUploader(r.Context(), in.TelegramID, by, in.Reason); err != nil {
			h.log.Error("ban uploader", "err", err)
			fail(w, http.StatusInternalServerError, "could not save")
			return
		}
		reply(w, http.StatusCreated, uploadBanView{TelegramID: in.TelegramID, BannedBy: by, Reason: strings.TrimSpace(in.Reason), CreatedAt: h.now()})
	})

	mux.HandleFunc("DELETE /api/uploads/bans/{telegram_id}", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageUsers) {
			return
		}
		id, err := strconv.ParseInt(r.PathValue("telegram_id"), 10, 64)
		if err != nil || id <= 0 {
			failReason(w, http.StatusBadRequest, "telegram id must be a number", "bad_id")
			return
		}
		switch err := us.UnbanUploader(r.Context(), id, adminOf(r).TelegramID); {
		case err == nil:
			w.WriteHeader(http.StatusNoContent)
		case errors.Is(err, store.ErrNotFound):
			failReason(w, http.StatusNotFound, "this person is not barred from uploading", "not_found")
		default:
			h.log.Error("unban uploader", "err", err)
			fail(w, http.StatusInternalServerError, "could not save")
		}
	})
}
