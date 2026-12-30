package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/backup"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/tgfiles"
)

// Lane G's panel routes (backup.go), against the same fakeStore web_test.go
// uses: these methods are what make it also a backupStore. Stats and
// unarchived items are computed from f.codes, the same source of truth the
// rest of the fake uses — only the channel setting and the two history lists
// needed a field of their own.

func (f *fakeStore) StorageChat(context.Context) (int64, error) { return f.storageChat, nil }

func (f *fakeStore) SetStorageChat(_ context.Context, chat int64) error {
	f.storageChat = chat
	return nil
}

func (f *fakeStore) ForgetMissingCopies(context.Context) (int, error) {
	n := f.missingCopies
	f.missingCopies = 0
	return n, nil
}

func (f *fakeStore) StorageStats(_ context.Context, fingerprint string, chat int64) (store.StorageStats, error) {
	var st store.StorageStats
	for _, c := range f.codes {
		for _, it := range c.Items {
			st.Items++
			foreign := it.TokenFingerprint != fingerprint
			switch {
			case it.Storage.IsSet():
				st.WithCopy++
				if foreign {
					st.ForeignWithCopy++
				}
				if it.Storage.ChatID != chat {
					st.OtherChat++
				}
			default:
				st.WithoutCopy++
				if foreign {
					st.ForeignWithoutCopy++
				}
			}
		}
	}
	return st, nil
}

func (f *fakeStore) UnarchivedItems(_ context.Context, fingerprint string, limit int) ([]store.UnarchivedItem, error) {
	var out []store.UnarchivedItem
	for _, c := range f.codes {
		for _, it := range c.Items {
			if it.Storage.IsSet() || it.TokenFingerprint != fingerprint {
				continue
			}
			out = append(out, store.UnarchivedItem{
				CodeID: string(c.ID), Slug: string(c.Slug), Position: it.Position, Kind: string(it.Kind),
				FileID: it.FileID, Caption: it.Caption,
			})
			if len(out) >= limit {
				return out, nil
			}
		}
	}
	return out, nil
}

func (f *fakeStore) SetItemStorage(_ context.Context, codeID string, position int, chat, message int64) error {
	for slug, c := range f.codes {
		if string(c.ID) != codeID {
			continue
		}
		for i := range c.Items {
			if c.Items[i].Position == position {
				c.Items[i].Storage = code.StorageRef{ChatID: chat, MessageID: message}
			}
		}
		f.codes[slug] = c
		return nil
	}
	return store.ErrNotFound
}

// WriteBackup is a small stand-in for store.WriteBackup: same encoder, same
// format, no paging (the fake never holds enough codes to need it).
func (f *fakeStore) WriteBackup(_ context.Context, w io.Writer, m store.BackupMeta) (store.BackupStats, error) {
	admins := make([]backup.Admin, 0, len(f.admins))
	for _, a := range f.admins {
		admins = append(admins, backup.Admin{
			TelegramID: a.TelegramID, Owner: a.IsOwner, ManageCodes: a.Perms.ManageCodes, ManageSettings: a.Perms.ManageSettings,
			ManageAdmins: a.Perms.ManageAdmins, ManageUsers: a.Perms.ManageUsers, Broadcast: a.Perms.Broadcast, ViewStats: a.Perms.ViewStats,
		})
	}
	enc := backup.NewEncoder(w)
	err := enc.Begin(backup.Header{
		Instance: m.Instance, TakenAt: m.Now, TokenFingerprint: m.Fingerprint, StorageChat: f.storageChat,
		Note: "Codes, items, folders, locks, plans, settings and admins. A Telegram file_id only works with the bot token it was uploaded through.",
	}, backup.FilterSettings(f.settings), admins, nil, nil, nil)
	if err != nil {
		return store.BackupStats{}, err
	}
	for _, c := range f.codes {
		bc := backup.Code{
			ID: string(c.ID), Slug: string(c.Slug), Title: c.Title, Enabled: c.Enabled, Locks: c.Gates.RequireMembership,
			PasswordHash: c.Gates.PasswordHash, Limit: c.Gates.MaxDownloadsPerUser, CreatedAt: c.CreatedAt,
		}
		for _, it := range c.Items {
			bi := backup.Item{Position: it.Position, Kind: string(it.Kind), FileID: it.FileID, FileUniqueID: it.FileUniqueID,
				TokenFingerprint: it.TokenFingerprint, Caption: it.Caption}
			if it.Storage.IsSet() {
				bi.StorageChatID, bi.StorageMessageID = it.Storage.ChatID, it.Storage.MessageID
			}
			bc.Items = append(bc.Items, bi)
		}
		if err := enc.Code(bc); err != nil {
			return store.BackupStats{}, err
		}
	}
	if err := enc.End(); err != nil {
		return store.BackupStats{}, err
	}
	codes, items := enc.Counts()
	st := store.BackupStats{Codes: codes, Items: items}
	if m.By != 0 {
		src := m.Source
		if src != "bot" {
			src = "panel"
		}
		f.backupRuns = append(f.backupRuns, store.BackupRun{
			ID: int64(len(f.backupRuns) + 1), Source: src, Codes: st.Codes, Items: st.Items, CreatedBy: m.By, CreatedAt: m.Now,
		})
	}
	return st, nil
}

// Restore is a small stand-in for store.Restore: enough of the real rules
// (dry run changes nothing, skip vs. overwrite, admins only when asked) for
// the panel routes to be tested honestly.
func (f *fakeStore) Restore(_ context.Context, d *backup.Doc, o store.RestoreOptions) (store.RestoreResult, error) {
	res := store.RestoreResult{
		FileInstance: d.Instance, FileFingerprint: d.TokenFingerprint, Format: d.Format, FileCodes: len(d.Codes),
		TokenMatch: d.TokenFingerprint != "" && d.TokenFingerprint == o.Fingerprint, SameInstance: d.Instance == instance,
	}
	for _, bc := range d.Codes {
		slug := code.Slug(bc.Slug)
		existing, ok := f.codes[slug]
		switch {
		case ok && o.Policy != store.PolicyOverwrite:
			res.CodesSkipped++
			continue
		case ok:
			res.CodesOverwritten++
		default:
			res.CodesCreated++
		}
		res.Items += len(bc.Items)
		if o.DryRun {
			continue // the whole point of a dry run: count it, do not write it
		}
		id := existing.ID
		if id == "" {
			id = code.ID(bc.ID)
			if id == "" {
				id = code.ID("c-" + bc.Slug)
			}
		}
		c, err := code.New(id, slug, bc.Title, o.By, o.Now)
		if err != nil {
			res.CodesInvalid++
			continue
		}
		for _, bi := range bc.Items {
			c.Items = append(c.Items, code.Item{Position: bi.Position, Kind: code.Kind(bi.Kind), FileID: bi.FileID,
				FileUniqueID: bi.FileUniqueID, TokenFingerprint: bi.TokenFingerprint, Caption: bi.Caption})
		}
		f.codes[slug] = c
	}
	if o.IncludeAdmins {
		for _, a := range d.AdminList() {
			if a.Owner {
				continue
			}
			f.admins[a.TelegramID] = admin.Admin{TelegramID: a.TelegramID, Perms: admin.Perms{
				ManageCodes: a.ManageCodes, ManageSettings: a.ManageSettings, ManageAdmins: a.ManageAdmins,
				ManageUsers: a.ManageUsers, Broadcast: a.Broadcast, ViewStats: a.ViewStats,
			}}
			res.AdminsSet++
		}
	}
	if o.DryRun {
		return res, nil
	}
	res.Applied = true
	f.restoreRuns = append(f.restoreRuns, store.RestoreRun{
		ID: int64(len(f.restoreRuns) + 1), TakenFrom: d.Instance, TokenMatch: res.TokenMatch, Policy: string(o.Policy),
		Source: o.Source, CodesCreated: res.CodesCreated, CodesSkipped: res.CodesSkipped, CodesOverwritten: res.CodesOverwritten,
		CreatedBy: o.By, CreatedAt: o.Now,
	})
	return res, nil
}

func (f *fakeStore) BackupRuns(_ context.Context, limit int) ([]store.BackupRun, error) {
	return lastN(f.backupRuns, limit), nil
}

func (f *fakeStore) RestoreRuns(_ context.Context, limit int) ([]store.RestoreRun, error) {
	return lastN(f.restoreRuns, limit), nil
}

func lastN[T any](all []T, limit int) []T {
	if limit <= 0 || limit > len(all) {
		limit = len(all)
	}
	out := make([]T, limit)
	for i := 0; i < limit; i++ {
		out[i] = all[len(all)-1-i] // newest first
	}
	return out
}

// stubRights is a RightsChecker a test wires through Options.Ext to stand in
// for tgfiles.Client.
type stubRights struct {
	rights map[int64]tgfiles.Rights
	err    error
}

func (s stubRights) BotRights(_ context.Context, chat int64) (tgfiles.Rights, error) {
	if s.err != nil {
		return tgfiles.Rights{}, s.err
	}
	if r, ok := s.rights[chat]; ok {
		return r, nil
	}
	return tgfiles.Rights{ChatID: chat, Reason: tgfiles.ReasonNotFound}, nil
}

// ── multipart helper ───────────────────────────────────────────────────────

// doUpload posts a multipart request (the shape /api/restore and
// /api/restore/preview need) as user, with one file field "file" and any
// other fields given.
func (h *harness) doUpload(user int64, path string, file []byte, fields map[string]string, out any) *httptest.ResponseRecorder {
	h.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			h.t.Fatal(err)
		}
	}
	fw, err := mw.CreateFormFile("file", "backup.json")
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := fw.Write(file); err != nil {
		h.t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		h.t.Fatal(err)
	}
	r := httptest.NewRequest("POST", path, &buf)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	if user != 0 {
		r.Header.Set(panelv1.HeaderIdentity, h.token(user))
	}
	w := httptest.NewRecorder()
	h.h.ServeHTTP(w, r)
	if out != nil && w.Code < 300 && w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			h.t.Fatalf("POST %s: bad json %q: %v", path, w.Body.String(), err)
		}
	}
	return w
}

// aBackup builds a minimal valid uploader-backup/2 file carrying one code.
func aBackup(t *testing.T, fingerprint string, slug string) []byte {
	t.Helper()
	var buf bytes.Buffer
	enc := backup.NewEncoder(&buf)
	if err := enc.Begin(backup.Header{Instance: "another-instance", TakenAt: time.Now(), TokenFingerprint: fingerprint}, nil, nil, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := enc.Code(backup.Code{Slug: slug, Title: "From the file", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := enc.End(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// ── tests ──────────────────────────────────────────────────────────────────

func TestBackupExportIsFormat2(t *testing.T) {
	h := newHarness(t)
	w := h.do(100, "GET", "/api/backup", nil, nil)
	expect(t, w, http.StatusOK)
	doc, err := backup.ParseBytes(w.Body.Bytes())
	if err != nil {
		t.Fatalf("not a parseable backup: %v", err)
	}
	if doc.Format != backup.Format2 {
		t.Fatalf("format = %q, want %q", doc.Format, backup.Format2)
	}
}

func TestRestorePreviewChangesNothing(t *testing.T) {
	h := newHarness(t)
	before := len(h.st.codes)
	file := aBackup(t, "fp-current-token", "brand-new")

	var rv restoreView
	w := h.doUpload(100, "/api/restore/preview", file, nil, &rv)
	expect(t, w, http.StatusOK)
	if rv.Applied {
		t.Fatal("a preview must report applied: false")
	}
	if rv.CodesCreated != 1 {
		t.Fatalf("preview counts: %+v", rv)
	}
	if len(h.st.codes) != before {
		t.Fatalf("preview wrote a code: had %d, now %d", before, len(h.st.codes))
	}
	if _, ok := h.st.codes["brand-new"]; ok {
		t.Fatal("preview must not create the code")
	}
}

func TestRestoreAdminsNeedsManageAdmins(t *testing.T) {
	h := newHarness(t)
	// 250 may manage settings (so it clears h.require) but not admins.
	h.st.admins[250] = admin.Admin{TelegramID: 250, Perms: admin.Perms{ManageSettings: true, ViewStats: true}}
	file := aBackup(t, "fp-current-token", "from-file")

	w := h.doUpload(250, "/api/restore", file, map[string]string{"policy": "skip", "admins": "1"}, nil)
	expect(t, w, http.StatusForbidden)
	if !bytes.Contains(w.Body.Bytes(), []byte("manage_admins")) {
		t.Fatalf("refusal should name manage_admins: %s", w.Body.String())
	}

	// Without admins=1 the same admin may restore normally.
	var rv restoreView
	w = h.doUpload(250, "/api/restore", file, map[string]string{"policy": "skip"}, &rv)
	expect(t, w, http.StatusOK)
	if !rv.Applied || rv.CodesCreated != 1 {
		t.Fatalf("restore: %+v", rv)
	}
}

func TestPutStorageFailsClosedWithoutRightsChecker(t *testing.T) {
	h := newHarness(t)
	// No Options.Ext[ExtBotRights] wired: switching on must refuse, not guess.
	w := h.do(100, "PUT", "/api/settings/storage", map[string]any{"chat": -100}, nil)
	expect(t, w, http.StatusBadRequest)
	errBody := decodeStorageError(t, w)
	if errBody.Reason != "unavailable" {
		t.Fatalf("reason: %+v", errBody)
	}
	if h.st.storageChat != 0 {
		t.Fatal("the channel must not have been switched on")
	}
	// Turning it off never needs a checker.
	expect(t, h.do(100, "PUT", "/api/settings/storage", map[string]any{"chat": 0}, nil), http.StatusOK)
}

func TestRestoreFileTooLarge(t *testing.T) {
	h := newHarness(t)
	big := bytes.Repeat([]byte("x"), backup.MaxFileBytes+256*1024)
	w := h.doUpload(100, "/api/restore/preview", big, nil, nil)
	if w.Code == http.StatusOK {
		t.Fatalf("an oversized file must be refused, got 200: %s", w.Body.String())
	}
}

// ── a bit more of the happy path, since it would otherwise go untested ─────

func TestStorageSettingsAndSwitchOn(t *testing.T) {
	h := newHarness(t)
	rc := stubRights{rights: map[int64]tgfiles.Rights{-100: {ChatID: -100, Title: "My Channel", Reason: tgfiles.ReasonOK}}}
	wired, err := New(Options{
		Store: h.st, Sponsor: h.sp, Key: h.h.key, Instance: instance, TokenFingerprint: "fp-current-token",
		Messenger: h.tg, Now: h.h.now, Ext: map[string]any{ExtBotRights: RightsChecker(rc)},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.h = wired

	var sv storageSettingsView
	expect(t, h.do(100, "GET", "/api/settings/storage", nil, &sv), http.StatusOK)
	if sv.Chat != 0 || !sv.CanCheckRights || sv.CanSync {
		t.Fatalf("settings: %+v", sv)
	}

	// Changing the channel says what happens to the copies that exist: none is
	// deleted, those in another chat are reported as unused.
	h.st.codes["has-copy"] = func() code.Code {
		c := code.Code{ID: "hc1", Slug: "has-copy"}
		c.Items = []code.Item{{Position: 0, Kind: code.KindDocument, FileID: "F", FileUniqueID: "U", TokenFingerprint: "fp-current-token", Storage: code.StorageRef{ChatID: -555, MessageID: 9}}}
		return c
	}()
	var pv storagePutView
	expect(t, h.do(100, "PUT", "/api/settings/storage", map[string]any{"chat": -100}, &pv), http.StatusOK)
	if pv.Copies < 1 || pv.CopiesUnused != pv.Copies {
		t.Fatalf("a change of channel must report the copies left in the old one: %+v", pv)
	}
	if got := h.st.codes["has-copy"].Items[0].Storage; got.ChatID != -555 || got.MessageID != 9 {
		t.Fatalf("changing the channel touched a reference: %+v", got)
	}
	h.st.missingCopies = 3
	var fv struct {
		Forgotten int `json:"forgotten"`
	}
	expect(t, h.do(100, "POST", "/api/settings/storage/forget-missing", nil, &fv), http.StatusOK)
	if fv.Forgotten != 3 {
		t.Fatalf("forget-missing: %+v", fv)
	}
	if pv.Chat != -100 || pv.Title != "My Channel" || h.st.storageChat != -100 {
		t.Fatalf("put: %+v (store chat %d)", pv, h.st.storageChat)
	}

	// A chat the bot cannot post in is refused with the reason, not switched on.
	w := h.do(100, "PUT", "/api/settings/storage", map[string]any{"chat": -200}, nil)
	expect(t, w, http.StatusBadRequest)
	errBody := decodeStorageError(t, w)
	if errBody.Reason != tgfiles.ReasonNotFound || h.st.storageChat != -100 {
		t.Fatalf("refusal: %+v (store chat %d)", errBody, h.st.storageChat)
	}
}

// decodeStorageError reads a storageErrorView from a response regardless of
// status: harness.do only decodes into out on a 2xx, and these are 400s.
func decodeStorageError(t *testing.T, w *httptest.ResponseRecorder) storageErrorView {
	t.Helper()
	var v storageErrorView
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatalf("bad json %q: %v", w.Body.String(), err)
	}
	return v
}

func TestBackupHistory(t *testing.T) {
	h := newHarness(t)
	expect(t, h.do(100, "GET", "/api/backup", nil, nil), http.StatusOK)
	file := aBackup(t, "fp-current-token", "hist-1")
	expect(t, h.doUpload(100, "/api/restore", file, map[string]string{"policy": "skip"}, nil), http.StatusOK)

	var out struct {
		Backups  []backupRunView  `json:"backups"`
		Restores []restoreRunView `json:"restores"`
	}
	expect(t, h.do(100, "GET", "/api/backup/history", nil, &out), http.StatusOK)
	if len(out.Backups) != 1 || out.Backups[0].CreatedBy != 100 {
		t.Fatalf("backups: %+v", out.Backups)
	}
	if len(out.Restores) != 1 || out.Restores[0].CodesCreated != 1 {
		t.Fatalf("restores: %+v", out.Restores)
	}
}
