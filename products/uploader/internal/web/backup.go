package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/backup"
	"github.com/mrjvadi/products/uploader/internal/storagesync"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/tgfiles"
)

// Lane G: the storage channel, backup and restore (P-159..P-162, G-10, D-11;
// docs/lane-g.md, section "Panel API"). This replaces the old, bot-and-panel-
// disagreeing export in backup.go (G-10: that one silently stopped at 500
// codes) with the same file the bot's /backup and /restore use, so a file
// taken from one side reads back correctly on the other.
//
//	GET  /api/settings/storage         manage_settings
//	PUT  /api/settings/storage         manage_settings  {chat}        -> {chat, title}
//	POST /api/settings/storage/sync    manage_settings
//	POST /api/settings/storage/forget-missing  manage_settings  (owner's explicit "forget unreadable copies")
//	GET  /api/backup                   manage_settings  (streamed)
//	POST /api/restore/preview          manage_settings  multipart file
//	POST /api/restore                  manage_settings  multipart file, policy, admins
//	GET  /api/backup/history           manage_settings
//
// Nothing here decides what a backup contains or how a restore applies it —
// that is internal/backup (the file format) and internal/store (the
// transactional work). This file only carries bytes between an HTTP request
// and those APIs, the same way the bot's cmd_storage.go does for Telegram.

// backupStore is what these routes need beyond the central Store. It is also
// exactly the storagesync.Store shape (UnarchivedItems, SetItemStorage), so a
// value of this type can be passed straight into storagesync.Run.
type backupStore interface {
	StorageChat(ctx context.Context) (int64, error)
	SetStorageChat(ctx context.Context, chat int64) error
	StorageStats(ctx context.Context, fingerprint string, chat int64) (store.StorageStats, error)
	UnarchivedItems(ctx context.Context, fingerprint string, limit int) ([]store.UnarchivedItem, error)
	SetItemStorage(ctx context.Context, codeID string, position int, chat, message int64) error
	ForgetMissingCopies(ctx context.Context) (int, error)

	WriteBackup(ctx context.Context, w io.Writer, m store.BackupMeta) (store.BackupStats, error)
	Restore(ctx context.Context, d *backup.Doc, o store.RestoreOptions) (store.RestoreResult, error)
	BackupRuns(ctx context.Context, limit int) ([]store.BackupRun, error)
	RestoreRuns(ctx context.Context, limit int) ([]store.RestoreRun, error)
}

// RightsChecker asks whether the bot is an admin that may post in a chat.
// Mirrors bot.RightsChecker so the host can wire the same tgfiles.Client to
// both the bot and the panel.
type RightsChecker interface {
	BotRights(ctx context.Context, chat int64) (tgfiles.Rights, error)
}

// ExtBotRights is the Options.Ext key of the rights checker. Without it the
// panel never switches the storage channel on — a host that gave the panel no
// way to check the bot's standing in a chat must not let it guess (fail
// closed, same rule as the bot's /storage).
const ExtBotRights = "storage.bot_rights"

// maxRestoreUpload bounds the whole multipart request, not just the file
// part: a little slack over backup.MaxFileBytes for the boundary and field
// overhead, so a file right at the cap is not refused for the wrapping around
// it.
const maxRestoreUpload = backup.MaxFileBytes + 64<<10

func init() { registrars = append(registrars, registerBackup) }

func registerBackup(h *Handler, mux *http.ServeMux) {
	bs, ok := storeAs[backupStore](h)
	if !ok {
		return
	}
	mux.HandleFunc("GET /api/settings/storage", func(w http.ResponseWriter, r *http.Request) { h.getStorageSettings(w, r, bs) })
	mux.HandleFunc("PUT /api/settings/storage", func(w http.ResponseWriter, r *http.Request) { h.putStorageSettings(w, r, bs) })
	mux.HandleFunc("POST /api/settings/storage/forget-missing", func(w http.ResponseWriter, r *http.Request) { h.forgetMissing(w, r, bs) })
	mux.HandleFunc("POST /api/settings/storage/sync", func(w http.ResponseWriter, r *http.Request) { h.syncStorage(w, r, bs) })
	mux.HandleFunc("GET /api/backup", func(w http.ResponseWriter, r *http.Request) { h.downloadBackup(w, r, bs) })
	mux.HandleFunc("POST /api/restore/preview", func(w http.ResponseWriter, r *http.Request) { h.restore(w, r, bs, true) })
	mux.HandleFunc("POST /api/restore", func(w http.ResponseWriter, r *http.Request) { h.restore(w, r, bs, false) })
	mux.HandleFunc("GET /api/backup/history", func(w http.ResponseWriter, r *http.Request) { h.backupHistory(w, r, bs) })
}

// rightsChecker returns the host's rights checker, when it wired one.
func (h *Handler) rightsChecker() (RightsChecker, bool) {
	rc, ok := ext[RightsChecker](h, ExtBotRights)
	return rc, ok
}

// syncSender returns the Messenger as a storagesync.Sender, when it is one
// (follows the fileSender() pattern in registry.go).
func (h *Handler) syncSender() (storagesync.Sender, bool) {
	s, ok := h.msg.(storagesync.Sender)
	return s, ok
}

// ── wire shapes ────────────────────────────────────────────────────────────

type storageStatsView struct {
	Items              int `json:"items"`
	WithCopy           int `json:"with_copy"`
	WithoutCopy        int `json:"without_copy"`
	ForeignWithoutCopy int `json:"foreign_without_copy"`
	ForeignWithCopy    int `json:"foreign_with_copy"`
	OtherChat          int `json:"other_chat"`
	// MissingCopy are references a delivery could not read last time; they
	// are kept, and the owner may forget them (POST .../forget-missing).
	MissingCopy int `json:"missing_copy"`
}

type storageSettingsView struct {
	Chat           int64            `json:"chat"`
	Stats          storageStatsView `json:"stats"`
	CanCheckRights bool             `json:"can_check_rights"`
	CanSync        bool             `json:"can_sync"`
}

type storagePutView struct {
	Chat  int64  `json:"chat"`
	Title string `json:"title,omitempty"`
	// Copies is how many files have a storage reference; CopiesUnused how many
	// of them point at a chat other than the new one (kept, but not used until
	// the channel is switched back). The page states both after a change.
	Copies       int `json:"copies"`
	CopiesUnused int `json:"copies_unused"`
}

// storageErrorView is the 400 shape for a refused switch-on: Reason is one of
// tgfiles' Reason* constants, or "unavailable" when there is no checker at
// all, so the page can show the same wording the bot does.
type storageErrorView struct {
	Error  string `json:"error"`
	Reason string `json:"reason"`
}

type storageSyncView struct {
	Copied            int  `json:"copied"`
	Failed            int  `json:"failed"`
	Remaining         bool `json:"remaining"`
	RetryAfterSeconds int  `json:"retry_after_seconds"`
}

type restoreProblemView struct {
	Kind   string `json:"kind"`
	Ref    string `json:"ref"`
	Reason string `json:"reason"`
}

// restoreView is store.RestoreResult in the panel's wire shape: what a
// restore did (Applied true) or would do (Applied false), stated the same way
// for a preview and a confirmed restore so the UI is one component for both.
type restoreView struct {
	Applied          bool                 `json:"applied"`
	RunID            int64                `json:"run_id,omitempty"`
	FileInstance     string               `json:"file_instance"`
	FileFingerprint  string               `json:"file_fingerprint"`
	TokenMatch       bool                 `json:"token_match"`
	SameInstance     bool                 `json:"same_instance"`
	Format           string               `json:"format"`
	FileCodes        int                  `json:"file_codes"`
	CodesCreated     int                  `json:"codes_created"`
	CodesSkipped     int                  `json:"codes_skipped"`
	CodesOverwritten int                  `json:"codes_overwritten"`
	CodesInvalid     int                  `json:"codes_invalid"`
	Items            int                  `json:"items"`
	ItemsStale       int                  `json:"items_stale"`
	ItemsViaStorage  int                  `json:"items_via_storage"`
	RefsDropped      int                  `json:"refs_dropped"`
	StorageAdopted   bool                 `json:"storage_adopted"`
	FoldersCreated   int                  `json:"folders_created"`
	LocksAdded       int                  `json:"locks_added"`
	PlansAdded       int                  `json:"plans_added"`
	SettingsSet      int                  `json:"settings_set"`
	AdminsSet        int                  `json:"admins_set"`
	DiscountsSet     int                  `json:"discounts_set"`
	DiscountUses     int                  `json:"discount_uses_added"`
	Invitations      int                  `json:"invitations_added"`
	Rewards          int                  `json:"referral_rewards_added"`
	Problems         []restoreProblemView `json:"problems"`
}

func viewRestore(r store.RestoreResult) restoreView {
	v := restoreView{
		Applied: r.Applied, RunID: r.RunID, FileInstance: r.FileInstance, FileFingerprint: r.FileFingerprint,
		TokenMatch: r.TokenMatch, SameInstance: r.SameInstance, Format: r.Format, FileCodes: r.FileCodes,
		CodesCreated: r.CodesCreated, CodesSkipped: r.CodesSkipped, CodesOverwritten: r.CodesOverwritten, CodesInvalid: r.CodesInvalid,
		Items: r.Items, ItemsStale: r.ItemsStale, ItemsViaStorage: r.ItemsViaStorage, RefsDropped: r.RefsDropped,
		StorageAdopted: r.StorageAdopted, FoldersCreated: r.FoldersCreated, LocksAdded: r.LocksAdded, PlansAdded: r.PlansAdded,
		SettingsSet: r.SettingsSet, AdminsSet: r.AdminsSet, DiscountsSet: r.DiscountsSet,
		DiscountUses: r.DiscountUsesAdded, Invitations: r.InvitationsAdded, Rewards: r.RewardsAdded, Problems: make([]restoreProblemView, len(r.Problems)),
	}
	for i, p := range r.Problems {
		v.Problems[i] = restoreProblemView{Kind: p.Kind, Ref: p.Ref, Reason: p.Reason}
	}
	return v
}

type backupRunView struct {
	ID        int64     `json:"id"`
	Source    string    `json:"source"`
	Codes     int       `json:"codes"`
	Items     int       `json:"items"`
	Bytes     int64     `json:"bytes"`
	CreatedBy int64     `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

type restoreRunView struct {
	ID               int64     `json:"id"`
	TakenFrom        string    `json:"taken_from"`
	TokenMatch       bool      `json:"token_match"`
	Policy           string    `json:"policy"`
	Source           string    `json:"source"`
	CodesCreated     int       `json:"codes_created"`
	CodesSkipped     int       `json:"codes_skipped"`
	CodesOverwritten int       `json:"codes_overwritten"`
	ItemsStale       int       `json:"items_stale"`
	ItemsViaStorage  int       `json:"items_via_storage"`
	CreatedBy        int64     `json:"created_by"`
	CreatedAt        time.Time `json:"created_at"`
}

// ── handlers ───────────────────────────────────────────────────────────────

func (h *Handler) getStorageSettings(w http.ResponseWriter, r *http.Request, bs backupStore) {
	if !h.require(w, r, admin.ManageSettings) {
		return
	}
	chat, err := bs.StorageChat(r.Context())
	if err != nil {
		h.log.Error("storage chat", "err", err)
		fail(w, http.StatusInternalServerError, "could not read")
		return
	}
	st, err := bs.StorageStats(r.Context(), h.fp, chat)
	if err != nil {
		h.log.Error("storage stats", "err", err)
		fail(w, http.StatusInternalServerError, "could not read")
		return
	}
	_, canCheck := h.rightsChecker()
	_, canSync := h.syncSender()
	reply(w, http.StatusOK, storageSettingsView{
		Chat: chat,
		Stats: storageStatsView{
			Items: st.Items, WithCopy: st.WithCopy, WithoutCopy: st.WithoutCopy,
			ForeignWithoutCopy: st.ForeignWithoutCopy, ForeignWithCopy: st.ForeignWithCopy, OtherChat: st.OtherChat,
			MissingCopy: st.MissingCopy,
		},
		CanCheckRights: canCheck, CanSync: canSync,
	})
}

// putStorageSettings turns the channel on or off. Off never needs a rights
// check (the bot's /storage off does not ask either); on does, and refuses
// rather than guessing when the host gave no way to ask (fail closed, D-11).
func (h *Handler) putStorageSettings(w http.ResponseWriter, r *http.Request, bs backupStore) {
	if !h.require(w, r, admin.ManageSettings) {
		return
	}
	var in struct {
		Chat int64 `json:"chat"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Chat == 0 {
		if err := bs.SetStorageChat(r.Context(), 0); err != nil {
			h.log.Error("storage off", "err", err)
			fail(w, http.StatusInternalServerError, "could not save")
			return
		}
		reply(w, http.StatusOK, h.putView(r.Context(), bs, 0, ""))
		return
	}
	rc, can := h.rightsChecker()
	if !can {
		refuseStorage(w, "unavailable")
		return
	}
	rights, err := rc.BotRights(r.Context(), in.Chat)
	if err != nil {
		h.log.Warn("storage rights", "err", err)
		fail(w, http.StatusInternalServerError, "could not check the bot's rights")
		return
	}
	if !rights.OK() {
		refuseStorage(w, rights.Reason)
		return
	}
	if err := bs.SetStorageChat(r.Context(), in.Chat); err != nil {
		h.log.Error("storage set", "err", err)
		fail(w, http.StatusInternalServerError, "could not save")
		return
	}
	reply(w, http.StatusOK, h.putView(r.Context(), bs, in.Chat, rights.Title))
}

// putView answers a change of the storage channel and says what happened to
// the existing copies: none is deleted; those in another chat are unused until
// the channel is switched back.
func (h *Handler) putView(ctx context.Context, bs backupStore, chat int64, title string) storagePutView {
	v := storagePutView{Chat: chat, Title: title}
	if st, err := bs.StorageStats(ctx, h.fp, chat); err == nil {
		v.Copies, v.CopiesUnused = st.WithCopy, st.OtherChat
	}
	return v
}

// forgetMissing deletes, on the owner's explicit request, the references that
// a delivery marked as unreadable. Nothing else is touched.
func (h *Handler) forgetMissing(w http.ResponseWriter, r *http.Request, bs backupStore) {
	if !h.require(w, r, admin.ManageSettings) {
		return
	}
	n, err := bs.ForgetMissingCopies(r.Context())
	if err != nil {
		h.log.Error("forget missing copies", "err", err)
		fail(w, http.StatusInternalServerError, "could not save")
		return
	}
	reply(w, http.StatusOK, struct {
		Forgotten int `json:"forgotten"`
	}{n})
}

// refuseStorage answers a switch-on that was not allowed, with the same
// reasons tgfiles.BotRights gives the bot.
func refuseStorage(w http.ResponseWriter, reason string) {
	var msg string
	switch reason {
	case tgfiles.ReasonNotFound:
		msg = "the bot cannot see that chat; add it there and make it an admin first"
	case tgfiles.ReasonPrivate:
		msg = "the storage channel must be a channel or group, not a private chat"
	case tgfiles.ReasonCannotPost:
		msg = "the bot is an admin there but does not have the right to post messages"
	case "unavailable":
		msg = "checking the bot's rights is not available on this host"
	default:
		msg = "the bot is not an admin of that chat"
	}
	reply(w, http.StatusBadRequest, storageErrorView{Error: msg, Reason: reason})
}

func (h *Handler) syncStorage(w http.ResponseWriter, r *http.Request, bs backupStore) {
	if !h.require(w, r, admin.ManageSettings) {
		return
	}
	chat, err := bs.StorageChat(r.Context())
	if err != nil {
		h.log.Error("storage chat", "err", err)
		fail(w, http.StatusInternalServerError, "could not read")
		return
	}
	if chat == 0 {
		fail(w, http.StatusBadRequest, "the storage channel is off")
		return
	}
	snd, can := h.syncSender()
	if !can {
		fail(w, http.StatusBadRequest, "sync is not available on this host")
		return
	}
	res, err := storagesync.Run(r.Context(), bs, snd, chat, h.fp, 50*time.Millisecond)
	if err != nil {
		h.log.Error("storage sync", "err", err)
		fail(w, http.StatusInternalServerError, "could not sync")
		return
	}
	reply(w, http.StatusOK, storageSyncView{
		Copied: res.Copied, Failed: res.Failed, Remaining: res.Remaining, RetryAfterSeconds: int(res.RetryAt.Seconds()),
	})
}

// downloadBackup streams the same file the bot's /backup produces, with no
// code cap (G-10). Once the first byte has reached the client there is no
// header left to change on failure, so a stream that breaks midway is simply
// left unterminated — invalid JSON that can never pass for a complete backup.
func (h *Handler) downloadBackup(w http.ResponseWriter, r *http.Request, bs backupStore) {
	if !h.require(w, r, admin.ManageSettings) {
		return
	}
	now := h.now().UTC()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", `attachment; filename="uploader-`+h.instance+`-`+now.Format("20060102-1504")+`.json"`)
	// The byte count has to be ours: WriteBackup reports zero bytes on every
	// error path, however far it had got, so its stats cannot tell us whether
	// the client has already seen part of the file.
	cw := &sentWriter{w: w}
	_, err := bs.WriteBackup(r.Context(), cw, store.BackupMeta{
		Instance: h.instance, Fingerprint: h.fp, Now: now, By: adminOf(r).TelegramID, Source: "panel",
	})
	if err != nil {
		h.log.Error("backup", "err", err)
		if cw.n == 0 {
			// Nothing reached the client yet: an honest JSON error, not a
			// 200 with half a file.
			fail(w, http.StatusInternalServerError, "could not build the backup")
		}
		// Bytes are already out there and the status line is spent. The
		// stream is left unterminated: invalid JSON, which can never pass for
		// a complete backup, and the error is in the log.
		return
	}
}

// sentWriter counts what actually reached the client.
type sentWriter struct {
	w io.Writer
	n int64
}

func (s *sentWriter) Write(p []byte) (int, error) {
	n, err := s.w.Write(p)
	s.n += int64(n)
	return n, err
}

// restore handles both the preview and the applied restore: one path, one
// set of counts, so what the preview promises is exactly what apply does
// (D-11). dryRun picks which.
func (h *Handler) restore(w http.ResponseWriter, r *http.Request, bs backupStore, dryRun bool) {
	if !h.require(w, r, admin.ManageSettings) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRestoreUpload)
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			fail(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("the file is larger than %d MB", backup.MaxFileBytes>>20))
			return
		}
		fail(w, http.StatusBadRequest, "bad upload: "+err.Error())
		return
	}
	defer r.MultipartForm.RemoveAll()

	file, _, err := r.FormFile("file")
	if err != nil {
		fail(w, http.StatusBadRequest, "a backup file is required")
		return
	}
	defer file.Close()
	doc, err := backup.Parse(file) // bounded again, internally, to MaxFileBytes: never truncated, always refused whole
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}

	// A preview must be the preview of the thing the admin is about to press.
	// The counts a restore reports (items, items_stale, items_via_storage)
	// cover the codes it creates or overwrites, so a dry run under `skip`
	// says nothing about the items of a code that already exists — it would
	// understate exactly what "replace the existing codes" is going to do.
	// The policy is therefore part of a preview too, and the page asks for
	// one of each so both of its buttons carry their own true numbers (D-11).
	policy := store.PolicySkip
	includeAdmins := false
	if dryRun {
		if v := r.FormValue("policy"); v != "" {
			switch store.Policy(v) {
			case store.PolicySkip, store.PolicyOverwrite:
				policy = store.Policy(v)
			default:
				fail(w, http.StatusBadRequest, "policy must be skip or overwrite")
				return
			}
		}
	} else {
		switch store.Policy(r.FormValue("policy")) {
		case store.PolicySkip, store.PolicyOverwrite:
			policy = store.Policy(r.FormValue("policy"))
		default:
			fail(w, http.StatusBadRequest, "policy must be skip or overwrite")
			return
		}
		if r.FormValue("admins") == "1" {
			// Mirrors the bot's /restore admins rule exactly (cmd_storage.go):
			// restoring admins needs manage_admins, not just manage_settings.
			if !adminOf(r).Can(admin.ManageAdmins) {
				fail(w, http.StatusForbidden, "restoring admins needs the manage_admins permission")
				return
			}
			includeAdmins = true
		}
	}

	res, err := bs.Restore(r.Context(), doc, store.RestoreOptions{
		Policy: policy, DryRun: dryRun, Fingerprint: h.fp, By: adminOf(r).TelegramID,
		Source: "panel", IncludeAdmins: includeAdmins, Now: h.now(),
	})
	if err != nil {
		h.log.Error("restore", "err", err, "dry_run", dryRun)
		fail(w, http.StatusInternalServerError, "could not restore")
		return
	}
	reply(w, http.StatusOK, viewRestore(res))
}

func (h *Handler) backupHistory(w http.ResponseWriter, r *http.Request, bs backupStore) {
	if !h.require(w, r, admin.ManageSettings) {
		return
	}
	backups, err := bs.BackupRuns(r.Context(), 30)
	if err != nil {
		h.log.Error("backup history", "err", err)
		fail(w, http.StatusInternalServerError, "could not read")
		return
	}
	restores, err := bs.RestoreRuns(r.Context(), 30)
	if err != nil {
		h.log.Error("restore history", "err", err)
		fail(w, http.StatusInternalServerError, "could not read")
		return
	}
	bv := make([]backupRunView, len(backups))
	for i, b := range backups {
		bv[i] = backupRunView{ID: b.ID, Source: b.Source, Codes: b.Codes, Items: b.Items, Bytes: b.Bytes, CreatedBy: b.CreatedBy, CreatedAt: b.CreatedAt}
	}
	rv := make([]restoreRunView, len(restores))
	for i, rr := range restores {
		rv[i] = restoreRunView{
			ID: rr.ID, TakenFrom: rr.TakenFrom, TokenMatch: rr.TokenMatch, Policy: rr.Policy, Source: rr.Source,
			CodesCreated: rr.CodesCreated, CodesSkipped: rr.CodesSkipped, CodesOverwritten: rr.CodesOverwritten,
			ItemsStale: rr.ItemsStale, ItemsViaStorage: rr.ItemsViaStorage, CreatedBy: rr.CreatedBy, CreatedAt: rr.CreatedAt,
		}
	}
	reply(w, http.StatusOK, map[string]any{"backups": bv, "restores": rv})
}
