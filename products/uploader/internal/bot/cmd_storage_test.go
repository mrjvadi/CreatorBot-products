package bot_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/backup"
	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/tgfiles"
)

// Lane G's admin commands: /storage, /backup, /restore. storageTG adds the
// three Bot API calls these need (tgfiles.DocIO, RightsChecker, and
// OptSender for /storage sync) to the existing fake; it reuses optSend from
// broadcast_v2_test.go instead of declaring its own send record.

type sentDoc struct {
	chat    int64
	name    string
	data    []byte
	caption string
}

type storageTG struct {
	*fakeTG
	mu          sync.Mutex
	rights      map[int64]tgfiles.Rights
	rightsErr   map[int64]error
	files       map[string][]byte // fileID -> content, for Download
	downloadErr map[string]error
	docs        []sentDoc
	sends       []optSend
	nextID      int64
}

func newStorageTG(base *fakeTG) *storageTG {
	return &storageTG{
		fakeTG: base, rights: map[int64]tgfiles.Rights{}, rightsErr: map[int64]error{},
		files: map[string][]byte{}, downloadErr: map[string]error{},
	}
}

func (s *storageTG) BotRights(_ context.Context, chat int64) (tgfiles.Rights, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err, ok := s.rightsErr[chat]; ok {
		return tgfiles.Rights{}, err
	}
	if r, ok := s.rights[chat]; ok {
		return r, nil
	}
	return tgfiles.Rights{Reason: tgfiles.ReasonNotFound}, nil
}

func (s *storageTG) SendDocument(_ context.Context, chat int64, name string, data []byte, caption string) (tg.Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.docs = append(s.docs, sentDoc{chat, name, data, caption})
	s.nextID++
	return tg.Message{MessageID: s.nextID}, nil
}

func (s *storageTG) Download(_ context.Context, fileID string, max int64) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err, ok := s.downloadErr[fileID]; ok {
		return nil, err
	}
	data, ok := s.files[fileID]
	if !ok {
		return nil, errors.New("no such file")
	}
	if int64(len(data)) > max {
		return nil, tgfiles.ErrTooLarge
	}
	return data, nil
}

func (s *storageTG) SendFileOpts(_ context.Context, chat int64, kind, fileID, caption string, o tg.SendOpts) (tg.Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sends = append(s.sends, optSend{chat, kind, fileID, caption, o})
	s.nextID++
	return tg.Message{MessageID: s.nextID}, nil
}

// SendMessageOpts and SendMediaGroupExt are unused by these tests but are
// part of the OptSender bundle (internal/bot/telegram.go): b.optSender()
// asserts the whole interface at once, so /storage sync (which only needs
// SendFileOpts) would still see "not available" without these stubs too.
func (s *storageTG) SendMessageOpts(_ context.Context, _ int64, _ string, _ tg.SendOpts) (tg.Message, error) {
	return tg.Message{}, nil
}

func (s *storageTG) SendMediaGroupExt(_ context.Context, _ int64, _ []tg.InputMediaExt, _ bool) ([]tg.Message, error) {
	return nil, nil
}

func setupStorage(t *testing.T) (*rig, *storageTG) {
	t.Helper()
	r := setup(t)
	s := newStorageTG(r.tg)
	b, err := bot.New(s, r.st, r.sp, r.mem, bot.Config{BotID: botSelf, TokenFingerprint: fp, Reporter: r.reports, Instance: "inst_bot"},
		func() time.Time { return *r.nowRef }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	return r, s
}

// ── /storage ─────────────────────────────────────────────────────────────

func TestStorageStatusWhenOffExplainsWhatItIs(t *testing.T) {
	r, _ := setupStorage(t)
	r.say(owner, "/storage")
	if !strings.Contains(r.tg.last().text, "خاموش") {
		t.Fatalf("got %q", r.tg.last().text)
	}
}

func TestStorageSwitchOnIsRefusedForEveryRightsReason(t *testing.T) {
	cases := []struct {
		reason, want string
	}{
		{tgfiles.ReasonNotFound, "نمی‌بیند"},
		{tgfiles.ReasonPrivate, "کانال یا گروه"},
		{tgfiles.ReasonNotAdmin, "ادمین نیست"},
		{tgfiles.ReasonCannotPost, "اجازهٔ ارسال پیام ندارد"},
	}
	for _, c := range cases {
		t.Run(c.reason, func(t *testing.T) {
			r, s := setupStorage(t)
			s.rights[-500] = tgfiles.Rights{Reason: c.reason}
			r.say(owner, "/storage -500")
			if !strings.Contains(r.tg.last().text, c.want) {
				t.Fatalf("reason %s: got %q, want it to contain %q", c.reason, r.tg.last().text, c.want)
			}
			if chat, _ := r.st.StorageChat(context.Background()); chat != 0 {
				t.Fatalf("reason %s: the channel was switched on anyway (chat=%d)", c.reason, chat)
			}
		})
	}
}

func TestStorageSwitchOnFailsClosedWithoutARightsChecker(t *testing.T) {
	// The plain fake (no BotRights at all) stands in for a host that wired no
	// rights check: the command must refuse rather than switch on blindly.
	r := setup(t)
	r.say(owner, "/storage -500")
	if chat, _ := r.st.StorageChat(context.Background()); chat != 0 {
		t.Fatalf("switched on without any rights check (chat=%d)", chat)
	}
}

func TestStorageSwitchOnSavesTheSetting(t *testing.T) {
	r, s := setupStorage(t)
	s.rights[-700] = tgfiles.Rights{Reason: tgfiles.ReasonOK, Title: "My Channel"}
	r.say(owner, "/storage -700")
	if !strings.Contains(r.tg.last().text, "My Channel") {
		t.Fatalf("got %q", r.tg.last().text)
	}
	chat, err := r.st.StorageChat(context.Background())
	if err != nil || chat != -700 {
		t.Fatalf("chat = %d, err = %v, want -700", chat, err)
	}
}

func TestStorageOffClearsTheSetting(t *testing.T) {
	r, s := setupStorage(t)
	s.rights[-700] = tgfiles.Rights{Reason: tgfiles.ReasonOK, Title: "C"}
	r.say(owner, "/storage -700")
	r.say(owner, "/storage off")
	if chat, _ := r.st.StorageChat(context.Background()); chat != 0 {
		t.Fatalf("chat = %d after /storage off, want 0", chat)
	}
}

func TestStorageSyncReportsTheCopiedCount(t *testing.T) {
	r, s := setupStorage(t)
	r.build(t, "syncme")
	s.rights[-800] = tgfiles.Rights{Reason: tgfiles.ReasonOK, Title: "C"}
	r.say(owner, "/storage -800")
	r.tg.reset()

	r.say(owner, "/storage sync")
	if !strings.Contains(r.tg.last().text, "کپی شد: 1") {
		t.Fatalf("got %q", r.tg.last().text)
	}
	st, err := r.st.StorageStats(context.Background(), fp, -800)
	if err != nil || st.WithCopy != 1 {
		t.Fatalf("stats = %+v, err = %v, want WithCopy=1", st, err)
	}
}

// ── /restore ─────────────────────────────────────────────────────────────

func TestRestorePreviewsAppliesAndCancelsWithoutChangingAnything(t *testing.T) {
	// This is the flow that was dead until 2026-11-03: backupStore declared the
	// writer as an inline `interface{ Write([]byte) (int, error) }`, which is not
	// the same type as the io.Writer *store.Store actually takes, so
	// storeAs[backupStore] was false for every real bot and /backup and /restore
	// answered msgNoFiles unconditionally. cmd_storage.go now asserts
	// `var _ backupStore = (*store.Store)(nil)` at build time; this test is what
	// proves the commands then do the right thing.

	r, s := setupStorage(t)
	ctx := context.Background()
	doc := &backup.Doc{
		Header: backup.Header{Format: backup.Format2, TokenFingerprint: "staletoken123456"},
		Codes: []backup.Code{{
			ID: "rp1", Slug: "rp-one", Title: "RP", Enabled: true,
			Items: []backup.Item{{Position: 0, Kind: "document", FileID: "F1", FileUniqueID: "U1", TokenFingerprint: "staletoken123456"}},
		}},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	s.files["backupfile"] = raw

	r.say(owner, "/restore")
	if !strings.Contains(r.tg.last().text, "پشتیبان را بفرستید") {
		t.Fatalf("no restore prompt: %q", r.tg.last().text)
	}
	r.sendDoc(owner, "backupfile")
	preview := r.tg.last().text
	// D-11: the preview must name the undeliverable items before anyone confirms.
	if !strings.Contains(preview, "قابل ارسال نخواهد بود") {
		t.Fatalf("preview did not name the stale item: %q", preview)
	}
	if _, err := r.st.CodeBySlug(ctx, "rp-one"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("a preview must not create the code")
	}

	// Cancel: nothing changes.
	r.press(owner, "rst:no")
	if !strings.Contains(r.tg.last().text, "چیزی تغییر نکرد") {
		t.Fatalf("cancel: %q", r.tg.last().text)
	}
	if _, err := r.st.CodeBySlug(ctx, "rp-one"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("a cancelled restore created the code")
	}

	// Restore again and actually apply this time.
	r.say(owner, "/restore")
	r.sendDoc(owner, "backupfile")
	r.press(owner, "rst:skip")
	if !strings.Contains(r.tg.last().text, "بازیابی انجام شد") {
		t.Fatalf("apply: %q", r.tg.last().text)
	}
	if _, err := r.st.CodeBySlug(ctx, "rp-one"); err != nil {
		t.Fatalf("the applied restore did not create the code: %v", err)
	}
}

func TestThePreviewSaysWhatReplacingWouldCostBeforeAnyoneConfirms(t *testing.T) {
	// D-11, the case a single dry run cannot show: the file's code already
	// exists here with a deliverable file. Under "keep" nothing happens to it,
	// so a skip-only preview reports no items at all — while pressing
	// "replace" would swap that file for one this token cannot send. The
	// preview must say so before either button is pressed.
	r, s := setupStorage(t)
	r.build(t, "clash") // a code of our own, with a file this token uploaded

	doc := &backup.Doc{
		Header: backup.Header{Format: backup.Format2, TokenFingerprint: "anothertoken1234"},
		Codes: []backup.Code{{
			ID: "cl1", Slug: "clash", Title: "From the file", Enabled: true,
			Items: []backup.Item{{Position: 0, Kind: "document", FileID: "OTHER", FileUniqueID: "U9", TokenFingerprint: "anothertoken1234"}},
		}},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	s.files["clashfile"] = raw

	r.say(owner, "/restore")
	r.sendDoc(owner, "clashfile")
	preview := r.tg.last().text

	if !strings.Contains(preview, "اگر «جایگزین شوند» را بزنید") {
		t.Fatalf("the preview said nothing about replacing: %q", preview)
	}
	if !strings.Contains(preview, "کد جایگزین می‌شود: 1") {
		t.Fatalf("the preview did not count the code it would replace: %q", preview)
	}
	if !strings.Contains(preview, "قابل ارسال نخواهد بود") {
		t.Fatalf("the preview did not warn that the replacing file cannot be delivered: %q", preview)
	}

	// And it was only a preview: the code is untouched either way.
	c, err := r.st.CodeBySlug(context.Background(), "clash")
	if err != nil {
		t.Fatal(err)
	}
	if c.Title == "From the file" || len(c.Items) != 1 || c.Items[0].FileID != "FILE-clash" {
		t.Fatalf("the preview changed the code: %+v", c)
	}
}
