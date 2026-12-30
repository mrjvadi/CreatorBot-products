package bot_test

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/bot"
)

// Lane G's delivery-side fallback (deliver_storage.go). storageDeliverTG lets
// a test script a SendFile failure per file_id and a CopyMessage failure per
// source message id, which is all the storage-channel fallback needs to be
// driven end to end through Bot.Handle. It reuses copyCall from
// broadcast_v2_test.go instead of declaring its own record type.

type storageDeliverTG struct {
	*fakeTG
	mu      sync.Mutex
	fileErr map[string]error
	copyErr map[int64]error
	copies  []copyCall
	nextID  int64

	// attempts counts SendFile calls (a switched bot must not even try a
	// file_id that belongs to the old bot); protects records the flag of every
	// copy.
	attempts int
	protects []bool
}

func (s *storageDeliverTG) SendFile(ctx context.Context, chat int64, kind, fileID, caption string) (tg.Message, error) {
	s.mu.Lock()
	s.attempts++
	err, bad := s.fileErr[fileID]
	s.mu.Unlock()
	if bad {
		return tg.Message{}, err
	}
	return s.fakeTG.SendFile(ctx, chat, kind, fileID, caption)
}

func (s *storageDeliverTG) CopyMessage(_ context.Context, to, from, msg int64, _ tg.CopyOpts) (tg.MessageID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err, bad := s.copyErr[msg]; bad {
		return tg.MessageID{}, err
	}
	s.nextID++
	s.copies = append(s.copies, copyCall{to, from, msg})
	return tg.MessageID{MessageID: s.nextID}, nil
}

func (s *storageDeliverTG) CopyMessages(_ context.Context, to, from int64, ids []int64, protect bool) ([]tg.MessageID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.protects = append(s.protects, protect)
	out := make([]tg.MessageID, len(ids))
	for i, id := range ids {
		s.nextID++
		out[i] = tg.MessageID{MessageID: s.nextID}
		s.copies = append(s.copies, copyCall{to, from, id})
	}
	return out, nil
}

// ForwardMessage and ForwardMessages are unused by these tests but are part
// of the Copier bundle (internal/bot/telegram.go): b.copier() asserts the
// whole interface, so a fake missing either of these would silently never
// be recognised as a Copier at all.
func (s *storageDeliverTG) ForwardMessage(_ context.Context, _, _, _ int64, _ bool) (tg.Message, error) {
	return tg.Message{}, nil
}

func (s *storageDeliverTG) ForwardMessages(_ context.Context, _, _ int64, _ []int64, _ bool) ([]tg.MessageID, error) {
	return nil, nil
}

func setupDeliverStorage(t *testing.T) (*rig, *storageDeliverTG) {
	t.Helper()
	r := setup(t)
	d := &storageDeliverTG{fakeTG: r.tg, fileErr: map[string]error{}, copyErr: map[int64]error{}}
	b, err := bot.New(d, r.st, r.sp, r.mem, bot.Config{BotID: botSelf, TokenFingerprint: fp, Reporter: r.reports, Instance: "inst_bot"},
		func() time.Time { return *r.nowRef }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	return r, d
}

var errBadFileID = &tg.APIError{Code: 400, Description: "Bad Request: wrong file identifier/HTTP URL specified"}

func TestStorageFallbackOnADeadFileID(t *testing.T) {
	r, d := setupDeliverStorage(t)
	ctx := context.Background()
	r.build(t, "dead1")
	if err := r.st.SetStorageChat(ctx, -900); err != nil {
		t.Fatal(err)
	}
	c, _ := r.st.CodeBySlug(ctx, "dead1")
	if err := r.st.SetItemStorage(ctx, string(c.ID), 0, -900, 55); err != nil {
		t.Fatal(err)
	}
	d.fileErr["FILE-dead1"] = errBadFileID

	r.say(user, "dead1")
	if len(d.copies) != 1 || d.copies[0].from != -900 || d.copies[0].msg != 55 {
		t.Fatalf("a dead file_id must fall back to the storage copy: %+v", d.copies)
	}
}

// buildMixedForStorage makes a two-item code where position 0 can be made
// another token's with a storage copy, and position 1 stays the running
// token's with no copy at all.
//
// This matters because of stepStorageAll (deliver_storage.go, order -150,
// before the per-item fallback): when EVERY item of a code is foreign and has
// a copy, it copies the whole code unconditionally, before any SendFile is
// even attempted — bypassing the per-item fallback's own 403/429/bad-file-id
// reasoning entirely. A single-item all-foreign code would exercise that step
// instead of the per-item fallback (storageFallback/copyable) these tests are
// about, so a second, ordinary item keeps the code "mixed" and makes
// stepStorageAll back off (deliver_storage.go:112-114).
func buildMixedForStorage(t *testing.T, r *rig, slug string) {
	t.Helper()
	r.build(t, slug)
	r.sendDocTo(t, slug, "FILE-"+slug+"-b")
}

func TestStorageFallbackOnAnotherTokensItemRegardlessOfTheErrorText(t *testing.T) {
	// A fingerprint mismatch alone is enough: the fallback must not require
	// Telegram's error to say "wrong file identifier" specifically.
	r, d := setupDeliverStorage(t)
	ctx := context.Background()
	buildMixedForStorage(t, r, "foreign1")
	if err := r.st.SetStorageChat(ctx, -900); err != nil {
		t.Fatal(err)
	}
	c := r.code(t, "foreign1")
	if err := r.st.SetItemStorage(ctx, string(c.ID), 0, -900, 56); err != nil {
		t.Fatal(err)
	}
	backdate(t, "update code_items set token_fingerprint = 'fedcba9876543210' where position = 0")
	d.fileErr["FILE-foreign1"] = &tg.APIError{Code: 400, Description: "Bad Request: something unrelated"}

	r.say(user, "foreign1")
	if len(d.copies) != 1 || d.copies[0].msg != 56 {
		t.Fatalf("a foreign token's item must fall back on any send error: %+v", d.copies)
	}
}

func TestStorageFallbackNeverOnBlockedOr429(t *testing.T) {
	cases := []struct {
		name string
		err  *tg.APIError
	}{
		{"blocked", &tg.APIError{Code: 403, Description: "Forbidden: bot was blocked by the user"}},
		{"rate_limited", &tg.APIError{Code: 429, Description: "Too Many Requests", RetryAfter: time.Millisecond}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, d := setupDeliverStorage(t)
			ctx := context.Background()
			slug := "neverfb_" + c.name
			buildMixedForStorage(t, r, slug)
			if err := r.st.SetStorageChat(ctx, -900); err != nil {
				t.Fatal(err)
			}
			cc := r.code(t, slug)
			if err := r.st.SetItemStorage(ctx, string(cc.ID), 0, -900, 57); err != nil {
				t.Fatal(err)
			}
			// Also another token's, so only the 403/429 guard is left to explain a refusal.
			backdate(t, "update code_items set token_fingerprint = 'fedcba9876543210' where position = 0")
			d.fileErr["FILE-"+slug] = c.err

			r.say(user, slug)
			if len(d.copies) != 0 {
				t.Fatalf("%s must never be covered by a copy from storage: %+v", c.name, d.copies)
			}
		})
	}
}

// A "message to copy not found" can mean the message is really gone, but it
// also means: the bot is not (yet) an admin of the channel, the channel was
// swapped, or Telegram had a hiccup. The reference is the only pointer to the
// customer's file, so delivery must never delete it. It is only marked, and
// the owner may clear it on purpose.
func TestStorageFallbackNeverDeletesAReferenceBecauseOfOneError(t *testing.T) {
	for _, desc := range []string{"Bad Request: message to copy not found", "Bad Request: MESSAGE_ID_INVALID"} {
		r, d := setupDeliverStorage(t)
		ctx := context.Background()
		r.build(t, "gone1")
		if err := r.st.SetStorageChat(ctx, -900); err != nil {
			t.Fatal(err)
		}
		c, _ := r.st.CodeBySlug(ctx, "gone1")
		if err := r.st.SetItemStorage(ctx, string(c.ID), 0, -900, 58); err != nil {
			t.Fatal(err)
		}
		d.fileErr["FILE-gone1"] = errBadFileID
		d.copyErr[58] = &tg.APIError{Code: 400, Description: desc}

		r.say(user, "gone1")
		st, err := r.st.StorageStats(ctx, fp, -900)
		if err != nil {
			t.Fatal(err)
		}
		if st.WithCopy != 1 {
			t.Fatalf("%q: the reference was deleted by a delivery error: %+v", desc, st)
		}
		if st.MissingCopy != 1 {
			t.Fatalf("%q: the failed copy must be recorded for the storage page: %+v", desc, st)
		}
		// The next delivery tries again (the bot may have become an admin).
		delete(d.copyErr, 58)
		r.say(user, "gone1")
		if len(d.copies) != 1 || d.copies[0].msg != 58 {
			t.Fatalf("%q: the reference was not used again once it worked: %+v", desc, d.copies)
		}
		st, _ = r.st.StorageStats(ctx, fp, -900)
		if st.MissingCopy != 0 {
			t.Fatalf("%q: a copy that worked is still marked missing: %+v", desc, st)
		}
	}
}

// The same rule for the path that copies every item at once (a code whose
// files all belong to another bot).
func TestStorageAllNeverDeletesAReferenceBecauseOfOneError(t *testing.T) {
	r, d := setupDeliverStorage(t)
	ctx := context.Background()
	r.build(t, "gone2")
	if err := r.st.SetStorageChat(ctx, -900); err != nil {
		t.Fatal(err)
	}
	c, _ := r.st.CodeBySlug(ctx, "gone2")
	if err := r.st.SetItemStorage(ctx, string(c.ID), 0, -900, 61); err != nil {
		t.Fatal(err)
	}
	backdate(t, "update code_items set token_fingerprint = 'fedcba9876543210'")
	d.copyErr[61] = &tg.APIError{Code: 400, Description: "Bad Request: message to copy not found"}

	r.say(user, "gone2")
	st, _ := r.st.StorageStats(ctx, fp, -900)
	if st.WithCopy != 1 || st.MissingCopy != 1 {
		t.Fatalf("the all-by-copy path must keep and mark the reference: %+v", st)
	}
}

// The whole chain after «تعویض ربات»: the bot now runs under another token, so
// every item carries the OLD token's fingerprint. A code whose files all have a
// copy in the storage channel is delivered entirely by copy, albums together,
// protected content kept, and no file_id of the old bot is even tried.
func TestAfterABotSwitchOldFilesAreServedThroughStorage(t *testing.T) {
	r, d := setupDeliverStorage(t)
	ctx := context.Background()
	r.build(t, "sw1")
	r.sendDocTo(t, "sw1", "FILE-sw1-b")
	if err := r.st.SetStorageChat(ctx, -900); err != nil {
		t.Fatal(err)
	}
	c, _ := r.st.CodeBySlug(ctx, "sw1")
	for i, msg := range []int64{70, 71} { // consecutive: an album stays together
		if err := r.st.SetItemStorage(ctx, string(c.ID), i, -900, msg); err != nil {
			t.Fatal(err)
		}
	}
	backdate(t, "update code_items set token_fingerprint = 'fedcba9876543210'") // the old bot's files
	backdate(t, "update codes set protect_content = true")

	r.say(user, "sw1")
	if len(d.copies) != 2 || d.copies[0].msg != 70 || d.copies[1].msg != 71 || d.copies[0].from != -900 {
		t.Fatalf("the files were not copied from storage: %+v", d.copies)
	}
	if d.attempts != 0 {
		t.Fatalf("%d file_ids of the old bot were tried", d.attempts)
	}
	if len(d.protects) == 0 || !d.protects[0] {
		t.Fatalf("protected content lost its protection: %v", d.protects)
	}
}
