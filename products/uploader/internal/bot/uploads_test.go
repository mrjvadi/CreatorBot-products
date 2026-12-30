package bot_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/sponsor"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/upload"
)

// Lane H on the real store: the message hook, the admins' buttons, the pings.

const (
	mb       = int64(1 << 20)
	reviewer = int64(2001) // an admin who may manage codes
	plain    = int64(2002) // an admin who may not
)

// upRig is the bot rig with the lane's tables emptied and two extra admins.
func upRig(t *testing.T) *rig {
	t.Helper()
	r := setup(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("UPLOADER_TEST_OWNER_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = conn.Exec(ctx, `select set_config('uploader.instance','inst_bot',false)`)
	if _, err := conn.Exec(ctx, `delete from upload_requests; delete from upload_quota; delete from upload_bans`); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close(ctx)
	if err := r.st.SaveAdmin(ctx, admin.Admin{TelegramID: reviewer, Perms: admin.Perms{ManageCodes: true}}, owner); err != nil {
		t.Fatal(err)
	}
	if err := r.st.SaveAdmin(ctx, admin.Admin{TelegramID: plain, Perms: admin.Perms{ViewStats: true}}, owner); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) uploadsOn(t *testing.T, cap, maxMB int) {
	t.Helper()
	if err := r.st.SaveUploadSettings(context.Background(), upload.Settings{On: true, DailyCap: cap, MaxMB: maxMB}, owner); err != nil {
		t.Fatal(err)
	}
}

// upMedia sends one media message of the given kind and size.
func (r *rig) upMedia(from int64, kind, file string, size int64, caption, group string) {
	m := &tg.Message{MessageID: 1, From: &tg.User{ID: from, FirstName: "Reza", Username: "reza"}, Chat: tg.Chat{ID: from, Type: "private"},
		Caption: caption, MediaGroupID: group}
	ref := tg.FileRef{FileID: file, FileUniqueID: "u-" + file, FileSize: size}
	switch kind {
	case "photo":
		m.Photo = []tg.FileRef{ref}
	case "video":
		m.Video = &ref
	case "document":
		m.Document = &ref
	case "sticker":
		m.Sticker = &ref
	case "voice":
		m.Voice = &ref
	}
	r.bot.Handle(context.Background(), tg.Update{Message: m})
}

func (r *rig) pending(t *testing.T) int {
	t.Helper()
	n, err := r.st.PendingUploads(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func (r *rig) firstPending(t *testing.T) upload.Request {
	t.Helper()
	rows, _, err := r.st.UploadRequests(context.Background(), upload.Pending, 0, 1)
	if err != nil || len(rows) != 1 {
		t.Fatalf("pending: %v %v", rows, err)
	}
	return rows[0]
}

func (r *rig) said(chat int64) string {
	var sb strings.Builder
	for _, s := range r.sentTo(chat) {
		sb.WriteString(s.text + "\n")
	}
	return sb.String()
}

func TestWithUploadsOffAUsersMediaDoesNothing(t *testing.T) {
	r := upRig(t)
	r.upMedia(user, "document", "f1", mb, "hello", "")
	if r.pending(t) != 0 || len(r.tg.out) != 0 {
		t.Fatalf("uploads are off by default, yet: pending=%d out=%+v", r.pending(t), r.tg.out)
	}
	// Switched on and then off again: the same.
	r.uploadsOn(t, 5, 50)
	if err := r.st.SaveUploadSettings(context.Background(), upload.Settings{On: false, DailyCap: 5, MaxMB: 50}, owner); err != nil {
		t.Fatal(err)
	}
	r.upMedia(user, "document", "f2", mb, "", "")
	if r.pending(t) != 0 || len(r.tg.out) != 0 {
		t.Fatal("off again must be silent")
	}
}

func TestAUserUploadWaitsForAnAdminAndTheUploaderIsTold(t *testing.T) {
	r := upRig(t)
	r.uploadsOn(t, 5, 50)
	r.upMedia(user, "document", "f1", 3*mb, "My file", "")

	if got := r.said(user); !strings.Contains(got, "فایلتان رسید") {
		t.Fatalf("the uploader was not told it was received: %q", got)
	}
	req := r.firstPending(t)
	if req.TelegramID != user || req.Name != "Reza" || req.Username != "reza" || req.FileSize != 3*mb || req.Kind != code.KindDocument {
		t.Fatalf("%+v", req)
	}
	// The owner and the code manager are pinged with the three buttons; the
	// admin without manage_codes is not.
	for _, a := range []int64{owner, reviewer} {
		msgs := r.sentTo(a)
		if len(msgs) != 1 {
			t.Fatalf("admin %d got %d pings", a, len(msgs))
		}
		for _, p := range []string{"uq:a:", "uq:r:", "uq:p:"} {
			if button(msgs[0], p) == "" {
				t.Fatalf("admin %d: no %s button in %+v", a, p, msgs[0].kb)
			}
		}
	}
	if len(r.sentTo(plain)) != 0 {
		t.Fatal("an admin without manage_codes was pinged")
	}
	if all, _ := r.st.Codes(context.Background(), 10); len(all) != 0 {
		t.Fatal("a code exists before approval")
	}
}

func TestAnAdminsMediaDoesNotReachTheHook(t *testing.T) {
	r := upRig(t)
	r.uploadsOn(t, 5, 50)
	// Attaching: the file goes into the code, as always.
	r.say(owner, "/newcode adm Admin file")
	r.upMedia(owner, "document", "adm-file", mb, "", "")
	r.say(owner, "/done")
	if r.pending(t) != 0 {
		t.Fatal("an admin's attach became an upload request")
	}
	if c := r.code(t, "adm"); len(c.Items) != 1 || c.Items[0].FileID != "adm-file" {
		t.Fatalf("%+v", c.Items)
	}
	// Media from an admin who is not attaching: the hook leaves it alone too.
	r.tg.reset()
	r.upMedia(reviewer, "document", "stray", mb, "", "")
	if r.pending(t) != 0 {
		t.Fatalf("admin media became an upload request: pending=%d", r.pending(t))
	}
	// What the admin does get is the offer to make a code of it.
	if len(r.tg.out) != 1 || r.tg.out[0].chat != reviewer || button(r.tg.out[0], "n:from:") == "" {
		t.Fatalf("admin media: %+v", r.tg.out)
	}
}

func TestBannedAndUploadBannedUsersAreRefused(t *testing.T) {
	r := upRig(t)
	ctx := context.Background()
	r.uploadsOn(t, 5, 50)

	if err := r.st.BanUser(ctx, user, owner, "abuse"); err != nil {
		t.Fatal(err)
	}
	r.upMedia(user, "document", "f1", mb, "", "")
	if r.pending(t) != 0 || !strings.Contains(r.said(user), "مسدود") {
		t.Fatalf("a banned user: pending=%d said=%q", r.pending(t), r.said(user))
	}
	if err := r.st.UnbanUser(ctx, user); err != nil {
		t.Fatal(err)
	}

	r.tg.reset()
	if err := r.st.BanUploader(ctx, user, owner, "spam"); err != nil {
		t.Fatal(err)
	}
	r.upMedia(user, "document", "f2", mb, "", "")
	if r.pending(t) != 0 || !strings.Contains(r.said(user), "ارسال فایل برای شما مسدود") {
		t.Fatalf("an upload-banned user: pending=%d said=%q", r.pending(t), r.said(user))
	}
	// They are still served as a user: the bot answers their messages.
	r.tg.reset()
	r.say(user, "nothing-here")
	if !strings.Contains(r.said(user), "پیدا نشد") {
		t.Fatalf("an upload ban must not silence the bot: %q", r.said(user))
	}
	// Lifting it lets them upload.
	if err := r.st.UnbanUploader(ctx, user, owner); err != nil {
		t.Fatal(err)
	}
	r.upMedia(user, "document", "f3", mb, "", "")
	if r.pending(t) != 1 {
		t.Fatal("not accepted after the ban was lifted")
	}
}

func TestKindAndSizeAreEnforcedAndAnUnknownSizeFailsClosed(t *testing.T) {
	r := upRig(t)
	r.uploadsOn(t, 5, 10)

	r.upMedia(user, "sticker", "s", mb, "", "")
	if r.pending(t) != 0 || !strings.Contains(r.said(user), "نوع فایل") {
		t.Fatalf("sticker: %q", r.said(user))
	}
	r.tg.reset()
	r.upMedia(user, "document", "big", 10*mb+1, "", "")
	if r.pending(t) != 0 || !strings.Contains(r.said(user), "10 مگابایت") {
		t.Fatalf("over the cap: %q", r.said(user))
	}
	// Every kind whose size Telegram may leave out is refused without it.
	for _, kind := range []string{"document", "photo", "video", "voice"} {
		r.tg.reset()
		r.upMedia(user, kind, "nosize-"+kind, 0, "", "")
		if r.pending(t) != 0 || !strings.Contains(r.said(user), "مشخص نیست") {
			t.Fatalf("%s of unknown size: pending=%d said=%q", kind, r.pending(t), r.said(user))
		}
	}
	// Exactly the cap is fine, for each kind.
	for _, kind := range []string{"document", "photo", "video", "voice"} {
		r.upMedia(user, kind, "ok-"+kind, 10*mb, "", "")
	}
	if r.pending(t) != 4 {
		t.Fatalf("%d accepted at exactly the cap", r.pending(t))
	}
}

func TestTheInstanceWideLocksApplyToUploads(t *testing.T) {
	r := upRig(t)
	r.uploadsOn(t, 5, 50)
	r.sp.slots = []sponsor.Slot{{ChatID: -777, Title: "Sponsor", JoinURL: "https://t.me/sponsor"}}

	r.upMedia(user, "document", "f1", mb, "", "")
	last := r.tg.last()
	if r.pending(t) != 0 || last.kb == nil || last.kb.InlineKeyboard[0][0].URL != "https://t.me/sponsor" {
		t.Fatalf("a mandatory chat must be joined first: pending=%d %+v", r.pending(t), last)
	}
	for _, row := range last.kb.InlineKeyboard {
		for _, b := range row {
			if strings.HasPrefix(b.CallbackData, "check:") {
				t.Fatal("the join prompt must not carry a button that redeems a code")
			}
		}
	}
	r.mem.in = map[int64]map[int64]bool{-777: {user: true}}
	r.upMedia(user, "document", "f1", mb, "", "")
	if r.pending(t) != 1 {
		t.Fatal("not accepted after joining")
	}
}

func TestTheDailyLimitAndTheDuplicateMessage(t *testing.T) {
	r := upRig(t)
	r.uploadsOn(t, 2, 50)

	r.upMedia(user, "document", "a", mb, "", "")
	r.tg.reset()
	r.upMedia(user, "document", "a", mb, "", "")
	if !strings.Contains(r.said(user), "قبلاً فرستاده") || r.pending(t) != 1 || len(r.sentTo(owner)) != 0 {
		t.Fatalf("duplicate: said=%q pending=%d", r.said(user), r.pending(t))
	}
	r.upMedia(user, "document", "b", mb, "", "") // second unit: the duplicate cost nothing
	r.tg.reset()
	r.upMedia(user, "document", "c", mb, "", "")
	if r.pending(t) != 2 || !strings.Contains(r.said(user), "2 فایل") {
		t.Fatalf("limit: pending=%d said=%q", r.pending(t), r.said(user))
	}
	*r.nowRef = r.nowRef.Add(24 * time.Hour) // the injected clock decides the day
	r.tg.reset()
	r.upMedia(user, "document", "c", mb, "", "")
	if r.pending(t) != 3 {
		t.Fatalf("the next day: pending=%d said=%q", r.pending(t), r.said(user))
	}
}

func TestAnAlbumIsOneRequestPerFileButOneReply(t *testing.T) {
	r := upRig(t)
	r.uploadsOn(t, 5, 50)
	for i := 0; i < 4; i++ {
		r.upMedia(user, "photo", fmt.Sprint("p", i), mb, "", "grp-1")
	}
	if r.pending(t) != 4 {
		t.Fatalf("%d requests for a four-photo album", r.pending(t))
	}
	if n := len(r.sentTo(user)); n != 1 {
		t.Fatalf("the uploader got %d replies for one album", n)
	}
}

func TestTheQueueLimitRefusesWithAMessage(t *testing.T) {
	r := upRig(t)
	r.uploadsOn(t, 5, 50)
	ctx := context.Background()
	for i := 0; i < upload.QueueMax; i++ {
		_, err := r.st.SubmitUpload(ctx, store.UploadSubmit{TelegramID: int64(5000 + i), Kind: code.KindDocument, FileID: "f", FileUniqueID: "u",
			Fingerprint: fp, Size: 10, DailyCap: 5, Now: *r.nowRef})
		if err != nil {
			t.Fatal(err)
		}
	}
	r.upMedia(user, "document", "late", mb, "", "")
	if !strings.Contains(r.said(user), "صف تأیید") || r.pending(t) != upload.QueueMax {
		t.Fatalf("pending=%d said=%q", r.pending(t), r.said(user))
	}
}

func TestPingsStopAboveTwentyAndOneFailedSendDoesNotStopTheRest(t *testing.T) {
	r := upRig(t)
	r.uploadsOn(t, 50, 50)
	ctx := context.Background()
	// One reviewer cannot be messaged (blocked the bot); the others still are.
	r.tg.blocked[reviewer] = true
	for i := 0; i < upload.PingBelow-1; i++ { // 19 already waiting
		_, err := r.st.SubmitUpload(ctx, store.UploadSubmit{TelegramID: int64(5000 + i), Kind: code.KindDocument, FileID: "f", FileUniqueID: "u",
			Fingerprint: fp, Size: 10, DailyCap: 5, Now: *r.nowRef})
		if err != nil {
			t.Fatal(err)
		}
	}
	r.upMedia(user, "document", "n20", mb, "", "") // the 20th: still pinged
	if r.pending(t) != 20 {
		t.Fatalf("pending %d", r.pending(t))
	}
	if len(r.sentTo(owner)) != 1 {
		t.Fatalf("the owner was not pinged although one admin's send failed: %+v", r.sentTo(owner))
	}
	if !strings.Contains(r.said(user), "فایلتان رسید") {
		t.Fatalf("a failed ping failed the upload: %q", r.said(user))
	}
	r.tg.reset()
	r.upMedia(user, "document", "n21", mb, "", "") // the 21st: the panel holds the queue
	if r.pending(t) != 21 {
		t.Fatalf("pending %d", r.pending(t))
	}
	if len(r.sentTo(owner)) != 0 || len(r.sentTo(reviewer)) != 0 {
		t.Fatal("pinged although more than 20 are waiting")
	}
	if !strings.Contains(r.said(user), "فایلتان رسید") {
		t.Fatal("the uploader must still be told")
	}
}

func TestOnlyAnAdminWithManageCodesCanPressTheButtons(t *testing.T) {
	r := upRig(t)
	r.uploadsOn(t, 5, 50)
	r.upMedia(user, "document", "f1", mb, "Nice", "")
	req := r.firstPending(t)
	data := fmt.Sprintf("uq:a:%d", req.ID)

	for _, who := range []int64{user, plain} {
		r.press(who, data)
		if r.pending(t) != 1 {
			t.Fatalf("%d approved a request without permission", who)
		}
	}
	if all, _ := r.st.Codes(context.Background(), 10); len(all) != 0 {
		t.Fatal("a code was made without permission")
	}
	r.tg.reset()
	r.press(reviewer, data)
	if r.pending(t) != 0 {
		t.Fatal("the reviewer's approval did not land")
	}
	all, _ := r.st.Codes(context.Background(), 10)
	if len(all) != 1 {
		t.Fatalf("%d codes", len(all))
	}
	slug := string(all[0].Slug)
	if !strings.Contains(r.said(user), slug) || !strings.Contains(r.said(user), "تأیید شد") {
		t.Fatalf("the uploader was not given the code: %q", r.said(user))
	}
	// The file is deliverable as an ordinary code.
	r.tg.reset()
	r.say(user, slug)
	if files := r.tg.files(); len(files) != 1 || files[0] != "document:f1" {
		t.Fatalf("delivered %v", files)
	}
	// A second press is a no-op that says who decided.
	r.press(owner, data)
	if all, _ := r.st.Codes(context.Background(), 10); len(all) != 1 {
		t.Fatalf("a replay made a code: %d", len(all))
	}
	if !strings.Contains(r.tg.last().text, "قبلاً تصمیم") || !strings.Contains(r.tg.last().text, fmt.Sprint(reviewer)) {
		t.Fatalf("the second admin must see who decided: %q", r.tg.last().text)
	}
	// The decision is in the audit log.
	audit, _ := r.st.AuditLog(context.Background(), 20, 0)
	found := false
	for _, a := range audit {
		found = found || (a.Action == "upload.approve" && a.Actor == reviewer && a.Target == slug)
	}
	if !found {
		t.Fatalf("no audit row: %+v", audit)
	}
}

func TestRejectingWithAReasonRemovesTheFileAndTellsTheUploader(t *testing.T) {
	r := upRig(t)
	r.uploadsOn(t, 5, 50)
	r.upMedia(user, "document", "f1", mb, "", "")
	req := r.firstPending(t)

	// A user cannot even see the reason picker.
	r.press(user, fmt.Sprintf("uq:r:%d", req.ID))
	r.press(user, fmt.Sprintf("uq:x:s:%d", req.ID))
	if r.pending(t) != 1 {
		t.Fatal("a user rejected a request")
	}
	r.tg.reset()
	r.press(reviewer, fmt.Sprintf("uq:r:%d", req.ID))
	if m := r.tg.last(); button(m, "uq:x:s:") == "" || button(m, "uq:x:i:") == "" || button(m, "uq:x:d:") == "" || button(m, "uq:x:o:") == "" || button(m, "uq:x:n:") == "" {
		t.Fatalf("the picker must offer the fixed set: %+v", m.kb)
	}
	r.press(reviewer, fmt.Sprintf("uq:x:s:%d", req.ID))
	got, err := r.st.UploadRequest(context.Background(), req.ID)
	if err != nil || got.Status != upload.Rejected || got.RejectReason != "spam" || got.FileID != "" {
		t.Fatalf("%+v %v", got, err)
	}
	if !strings.Contains(r.said(user), "رد شد") || !strings.Contains(r.said(user), "هرزنامه") {
		t.Fatalf("the uploader: %q", r.said(user))
	}
	// Final: approving afterwards changes nothing.
	r.press(owner, fmt.Sprintf("uq:a:%d", req.ID))
	if all, _ := r.st.Codes(context.Background(), 10); len(all) != 0 {
		t.Fatal("a rejected upload was approved")
	}
}

func TestApprovingAFileFromAnotherTokenIsRefusedClearly(t *testing.T) {
	r := upRig(t)
	r.uploadsOn(t, 5, 50)
	res, err := r.st.SubmitUpload(context.Background(), store.UploadSubmit{TelegramID: user, Kind: code.KindDocument, FileID: "old", FileUniqueID: "u-old",
		Fingerprint: "fedcba9876543210", Size: 10, DailyCap: 5, Now: *r.nowRef})
	if err != nil {
		t.Fatal(err)
	}
	r.tg.reset()
	r.press(owner, fmt.Sprintf("uq:a:%d", res.Request.ID))
	if r.pending(t) != 1 {
		t.Fatal("approved a file this token cannot send")
	}
	if all, _ := r.st.Codes(context.Background(), 10); len(all) != 0 {
		t.Fatal("a dead code was made")
	}
}

func TestThePreviewSendsTheFileToTheAskingAdmin(t *testing.T) {
	r := upRig(t)
	r.uploadsOn(t, 5, 50)
	r.upMedia(user, "document", "f1", mb, "", "")
	req := r.firstPending(t)
	r.tg.reset()
	r.press(reviewer, fmt.Sprintf("uq:p:%d", req.ID))
	if files := r.tg.files(); len(files) != 1 || files[0] != "document:f1" || r.tg.out[0].chat != reviewer {
		t.Fatalf("%+v", r.tg.out)
	}
	if r.pending(t) != 1 {
		t.Fatal("a preview decided something")
	}
	// A user cannot ask for one.
	r.tg.reset()
	r.press(user, fmt.Sprintf("uq:p:%d", req.ID))
	if len(r.tg.files()) != 0 {
		t.Fatal("a user previewed a pending file")
	}
}

func TestTheMenuShowsTheUploadButtonOnlyWhileUploadsAreOn(t *testing.T) {
	r := upRig(t)
	r.set(t, map[string]string{"menu.on": "1"})
	r.say(user, "📤 ارسال فایل") // off: just text, taken as a code
	if strings.Contains(r.said(user), "حداکثر") {
		t.Fatal("the upload button answered while uploads are off")
	}
	r.uploadsOn(t, 4, 25)
	r.tg.reset()
	r.say(user, "📤 ارسال فایل")
	if got := r.said(user); !strings.Contains(got, "4 فایل") || !strings.Contains(got, "25 مگابایت") {
		t.Fatalf("the prompt: %q", got)
	}
}

func TestTheRentersOwnWordingReplacesADefaultAndPlaceholdersFill(t *testing.T) {
	r := upRig(t)
	r.uploadsOn(t, 1, 50)
	r.set(t, map[string]string{"text.upload_received": "got it", "text.upload_quota": "no more than {cap} today"})
	r.upMedia(user, "document", "a", mb, "", "")
	if !strings.Contains(r.said(user), "got it") {
		t.Fatalf("%q", r.said(user))
	}
	r.tg.reset()
	r.upMedia(user, "document", "b", mb, "", "")
	if !strings.Contains(r.said(user), "no more than 1 today") {
		t.Fatalf("%q", r.said(user))
	}
}

// ── archiving into the storage channel ─────────────────────────────────────

// storeTG adds SendFileOpts (the storage copy) to the fake Telegram.
type storeTG struct {
	*fakeTG
	mu    sync.Mutex
	opts  []string
	fail  bool
	msgID int64
}

func (o *storeTG) SendFileOpts(_ context.Context, chat int64, kind, fileID, _ string, _ tg.SendOpts) (tg.Message, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.fail {
		return tg.Message{}, errors.New("channel gone")
	}
	o.msgID++
	o.opts = append(o.opts, fmt.Sprintf("%d:%s:%s", chat, kind, fileID))
	return tg.Message{MessageID: 900 + o.msgID}, nil
}

func (r *rig) withStoreTG(t *testing.T) *storeTG {
	t.Helper()
	o := &storeTG{fakeTG: r.tg}
	b, err := bot.New(o, r.st, r.sp, r.mem, bot.Config{BotID: botSelf, TokenFingerprint: fp, Reporter: r.reports, Instance: "inst_bot"},
		func() time.Time { return *r.nowRef }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	return o
}

func TestApprovalCopiesTheFileIntoTheStorageChannelBestEffort(t *testing.T) {
	r := upRig(t)
	o := r.withStoreTG(t)
	r.uploadsOn(t, 5, 50)
	if err := r.st.SetStorageChat(context.Background(), -100500); err != nil {
		t.Fatal(err)
	}
	r.upMedia(user, "document", "f1", mb, "", "")
	r.upMedia(user, "document", "f2", mb, "", "")
	rows, _, _ := r.st.UploadRequests(context.Background(), upload.Pending, 0, 10)

	r.press(owner, fmt.Sprintf("uq:a:%d", rows[1].ID)) // the older one, f1
	if len(o.opts) != 1 || o.opts[0] != "-100500:document:f1" {
		t.Fatalf("storage copies: %v", o.opts)
	}
	c, err := r.st.CodeBySlug(context.Background(), code.Slug(r.firstApproved(t).CodeSlug))
	if err != nil || c.Items[0].Storage.ChatID != -100500 || c.Items[0].Storage.MessageID != 901 {
		t.Fatalf("the copy was not kept on the item: %+v %v", c.Items, err)
	}

	// A failing channel is logged and does not undo the approval.
	o.fail = true
	r.tg.reset()
	r.press(owner, fmt.Sprintf("uq:a:%d", rows[0].ID))
	if r.pending(t) != 0 {
		t.Fatal("a failed copy undid the approval")
	}
	if !strings.Contains(r.said(user), "تأیید شد") {
		t.Fatalf("the uploader was not told: %q", r.said(user))
	}
}

func (r *rig) firstApproved(t *testing.T) upload.Request {
	t.Helper()
	rows, _, err := r.st.UploadRequests(context.Background(), upload.Approved, 0, 1)
	if err != nil || len(rows) != 1 {
		t.Fatalf("approved: %v %v", rows, err)
	}
	return rows[0]
}

func TestAFailedNotifyOfTheUploaderNeverRollsBackTheDecision(t *testing.T) {
	r := upRig(t)
	r.uploadsOn(t, 5, 50)
	r.upMedia(user, "document", "f1", mb, "", "")
	req := r.firstPending(t)
	r.tg.blocked[user] = true // the uploader blocked the bot meanwhile
	r.press(owner, fmt.Sprintf("uq:a:%d", req.ID))
	got, _ := r.st.UploadRequest(context.Background(), req.ID)
	if got.Status != upload.Approved || got.CodeSlug == "" {
		t.Fatalf("%+v", got)
	}
}
