package store_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/upload"
)

// Lane H, on a real Postgres as the app role, with two instances where
// isolation is the point.

func resetUploads(t *testing.T) {
	t.Helper()
	_, owner := dsns(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for _, inst := range []string{"inst_A", "inst_B"} {
		if _, err := conn.Exec(ctx, `select set_config('uploader.instance', $1, false)`, inst); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(ctx, `delete from upload_requests; delete from upload_quota; delete from upload_bans`); err != nil {
			t.Fatalf("reset uploads %s: %v", inst, err)
		}
	}
}

func upStore(t *testing.T, inst string) *store.Store {
	t.Helper()
	s := open(t, inst)
	resetUploads(t)
	return s
}

func submit(user int64, file string) store.UploadSubmit {
	return store.UploadSubmit{
		TelegramID: user, Name: "Ali", Username: "ali", Kind: code.KindDocument,
		FileID: "FID-" + file, FileUniqueID: "UNI-" + file, Fingerprint: fp, Size: 2048,
		Caption: "A good file\nsecond line", Entities: []code.Entity{{Type: "bold", Offset: 0, Length: 6}},
		DailyCap: 5, Now: at,
	}
}

func approveOpts(by int64) upload.ApproveOptions {
	return upload.ApproveOptions{By: by, Fingerprint: fp, Now: at}
}

func TestUploadsAreOffByDefaultAndSettingsRoundTrip(t *testing.T) {
	s := upStore(t, "inst_A")
	ctx := context.Background()
	got, err := s.UploadSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.On || got.DailyCap != 5 || got.MaxMB != 50 {
		t.Fatalf("a fresh instance must have uploads off, 5 a day, 50 MB: %+v", got)
	}
	if err := s.SaveUploadSettings(ctx, upload.Settings{On: true, DailyCap: 3, MaxMB: 10}, 1001); err != nil {
		t.Fatal(err)
	}
	got, _ = s.UploadSettings(ctx)
	if !got.On || got.DailyCap != 3 || got.MaxMB != 10 {
		t.Fatalf("%+v", got)
	}
	for _, bad := range []upload.Settings{{DailyCap: 0, MaxMB: 10}, {DailyCap: 101, MaxMB: 10}, {DailyCap: 5, MaxMB: 0}, {DailyCap: 5, MaxMB: 2001}} {
		if err := s.SaveUploadSettings(ctx, bad, 1001); !errors.Is(err, store.ErrInvalid) {
			t.Fatalf("%+v accepted: %v", bad, err)
		}
	}
	if got, _ := s.UploadSettings(ctx); got.DailyCap != 3 {
		t.Fatal("a refused save changed something")
	}
	// Another instance still has the defaults.
	b := openSecond(t, "inst_B")
	if g, _ := b.UploadSettings(ctx); g.On {
		t.Fatal("instance B inherited A's switch")
	}
}

func TestTheDailyQuotaIsAtomicUnderConcurrency(t *testing.T) {
	s := upStore(t, "inst_A")
	ctx := context.Background()
	const workers, cap = 24, 3
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, quota := 0, 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			in := submit(7, fmt.Sprint(i))
			in.DailyCap = cap
			_, err := s.SubmitUpload(ctx, in)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, upload.ErrQuota):
				quota++
			default:
				t.Errorf("worker %d: %v", i, err)
			}
		}(i)
	}
	wg.Wait()
	if ok != cap || quota != workers-cap {
		t.Fatalf("%d passed and %d refused with a cap of %d", ok, quota, cap)
	}
	if n, _ := s.PendingUploads(ctx); n != cap {
		t.Fatalf("%d waiting, want %d: a refused upload left a row", n, cap)
	}
	// The cap is per UTC day, from the injected clock.
	in := submit(7, "tomorrow")
	in.DailyCap, in.Now = cap, at.Add(24*time.Hour)
	if _, err := s.SubmitUpload(ctx, in); err != nil {
		t.Fatalf("the next day: %v", err)
	}
	// And per person.
	if _, err := s.SubmitUpload(ctx, func() store.UploadSubmit { x := submit(8, "other"); x.DailyCap = cap; return x }()); err != nil {
		t.Fatalf("another person: %v", err)
	}
}

func TestTwoUploadsAtCapMinusOneNeverBothPass(t *testing.T) {
	s := upStore(t, "inst_A")
	ctx := context.Background()
	in := submit(7, "first")
	in.DailyCap = 2
	for round := 0; round < 5; round++ { // repeat: a race shows up sometimes, not always
		resetUploads(t)
		if _, err := s.SubmitUpload(ctx, in); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		results := make([]error, 2)
		for i := range results {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				x := submit(7, fmt.Sprint("r", round, i))
				x.DailyCap = 2
				_, results[i] = s.SubmitUpload(ctx, x)
			}(i)
		}
		wg.Wait()
		passed := 0
		for _, err := range results {
			if err == nil {
				passed++
			}
		}
		if passed != 1 {
			t.Fatalf("round %d: %d of 2 concurrent uploads passed at cap-1: %v", round, passed, results)
		}
	}
}

func TestTheSameFileWhileItWaitsConsumesNoQuota(t *testing.T) {
	s := upStore(t, "inst_A")
	ctx := context.Background()
	in := submit(7, "x")
	in.DailyCap = 2
	first, err := s.SubmitUpload(ctx, in)
	if err != nil || first.Duplicate || first.Used != 1 {
		t.Fatalf("%+v %v", first, err)
	}
	again, err := s.SubmitUpload(ctx, in)
	if err != nil || !again.Duplicate || again.Request.ID != first.Request.ID {
		t.Fatalf("the repeat must point at the waiting request: %+v %v", again, err)
	}
	if n, _ := s.PendingUploads(ctx); n != 1 {
		t.Fatalf("%d waiting", n)
	}
	// Quota is untouched: a second distinct file passes, a third does not.
	if r, err := s.SubmitUpload(ctx, withFile(in, "y")); err != nil || r.Used != 2 {
		t.Fatalf("the duplicate consumed quota: used=%d err=%v", r.Used, err)
	}
	if _, err := s.SubmitUpload(ctx, withFile(in, "z")); !errors.Is(err, upload.ErrQuota) {
		t.Fatalf("third distinct file: %v", err)
	}
	// Another person sending the same file is a separate request.
	other := in
	other.TelegramID = 8
	if r, err := s.SubmitUpload(ctx, other); err != nil || r.Duplicate {
		t.Fatalf("another person's copy: %+v %v", r, err)
	}
}

func withFile(in store.UploadSubmit, f string) store.UploadSubmit {
	in.FileID, in.FileUniqueID = "FID-"+f, "UNI-"+f
	return in
}

func TestTheQueueIsBoundedAndARefusedUploadTakesNoQuota(t *testing.T) {
	s := upStore(t, "inst_A")
	ctx := context.Background()
	for i := 0; i < upload.QueueMax; i++ {
		if _, err := s.SubmitUpload(ctx, submit(int64(1000+i), "q")); err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
	}
	late := submit(7, "late")
	late.DailyCap = 1
	if _, err := s.SubmitUpload(ctx, late); !errors.Is(err, upload.ErrQueueFull) {
		t.Fatalf("the %dth request: %v", upload.QueueMax+1, err)
	}
	// Room appears when one is decided, and the person's single unit of quota
	// was not spent on the refusal.
	list, _, _ := s.UploadRequests(ctx, upload.Pending, 0, 1)
	if _, err := s.RejectUpload(ctx, list[0].ID, 1001, "", at); err != nil {
		t.Fatal(err)
	}
	if r, err := s.SubmitUpload(ctx, late); err != nil || r.Used != 1 {
		t.Fatalf("after room appeared: %+v %v", r, err)
	}
}

func TestApproveMakesTheCodeAndIsIdempotentUnderConcurrentAdmins(t *testing.T) {
	s := upStore(t, "inst_A")
	ctx := context.Background()
	res, err := s.SubmitUpload(ctx, submit(7, "doc"))
	if err != nil {
		t.Fatal(err)
	}
	id := res.Request.ID

	const admins = 8
	var wg sync.WaitGroup
	errs := make([]error, admins)
	codes := make([]code.Code, admins)
	for i := 0; i < admins; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, codes[i], errs[i] = s.ApproveUpload(ctx, id, approveOpts(int64(1001+i)))
		}(i)
	}
	wg.Wait()
	winners := 0
	var winner code.Code
	for i, err := range errs {
		var de *upload.DecidedError
		switch {
		case err == nil:
			winners++
			winner = codes[i]
		case errors.As(err, &de):
			if de.Request.Status != upload.Approved || de.Request.DecidedBy == 0 || de.Request.CodeSlug == "" {
				t.Fatalf("the loser is not told who decided: %+v", de.Request)
			}
		default:
			t.Fatalf("admin %d: %v", i, err)
		}
	}
	if winners != 1 {
		t.Fatalf("%d admins won", winners)
	}
	all, _ := s.Codes(ctx, 50)
	if len(all) != 1 {
		t.Fatalf("%d codes were made", len(all))
	}
	got, err := s.CodeBySlug(ctx, winner.Slug)
	if err != nil || len(got.Items) != 1 {
		t.Fatalf("%v %+v", err, got)
	}
	it := got.Items[0]
	if it.FileID != "FID-doc" || it.Kind != code.KindDocument || it.TokenFingerprint != fp || it.Caption != "A good file\nsecond line" ||
		len(it.CaptionEntities) != 1 || got.Title != "A good file" || !got.Enabled {
		t.Fatalf("the code does not carry the upload: %+v", got)
	}
	req, _ := s.UploadRequest(ctx, id)
	if req.Status != upload.Approved || req.CodeSlug != winner.Slug || string(req.CodeID) != string(winner.ID) || req.FileID == "" {
		t.Fatalf("%+v", req)
	}

	// Replaying, later, is a no-op: no second code.
	if _, _, err := s.ApproveUpload(ctx, id, approveOpts(1001)); !errors.Is(err, upload.ErrAlreadyDecided) {
		t.Fatalf("replay: %v", err)
	}
	if all, _ := s.Codes(ctx, 50); len(all) != 1 {
		t.Fatalf("a replay made a code: %d", len(all))
	}
	audit, _ := s.AuditLog(ctx, 50, 0)
	n := 0
	for _, a := range audit {
		if a.Action == "upload.approve" && a.Target == string(winner.Slug) {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d audit rows for the approval", n)
	}
}

func TestApprovalOfAFileFromAnotherTokenIsRefusedAndNothingIsCreated(t *testing.T) {
	s := upStore(t, "inst_A")
	ctx := context.Background()
	in := submit(7, "old")
	in.Fingerprint = otherFP
	res, err := s.SubmitUpload(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ApproveUpload(ctx, res.Request.ID, approveOpts(1001)); !errors.Is(err, upload.ErrWrongToken) {
		t.Fatalf("%v", err)
	}
	if all, _ := s.Codes(ctx, 50); len(all) != 0 {
		t.Fatal("a dead code was created")
	}
	if r, _ := s.UploadRequest(ctx, res.Request.ID); r.Status != upload.Pending {
		t.Fatalf("the refused approval decided it: %s", r.Status)
	}
	// It can still be rejected.
	if _, err := s.RejectUpload(ctx, res.Request.ID, 1001, upload.ReasonOther, at); err != nil {
		t.Fatal(err)
	}
}

func TestRejectClearsTheFileAndIsFinal(t *testing.T) {
	s := upStore(t, "inst_A")
	ctx := context.Background()
	res, _ := s.SubmitUpload(ctx, submit(7, "bad"))
	id := res.Request.ID

	if _, err := s.RejectUpload(ctx, id, 1001, "bogus", at); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("an invented reason: %v", err)
	}
	rej, err := s.RejectUpload(ctx, id, 1001, upload.ReasonSpam, at)
	if err != nil {
		t.Fatal(err)
	}
	if rej.FileID != "" || rej.Status != upload.Rejected || rej.RejectReason != "spam" || rej.DecidedBy != 1001 {
		t.Fatalf("%+v", rej)
	}
	row, err := s.UploadRequest(ctx, id)
	if err != nil || row.FileID != "" || row.FileUniqueID == "" {
		t.Fatalf("the row must stay, without its file_id: %+v %v", row, err)
	}
	// Final: it cannot be approved, nor rejected again, and no code appears.
	if _, _, err := s.ApproveUpload(ctx, id, approveOpts(1001)); !errors.Is(err, upload.ErrAlreadyDecided) {
		t.Fatalf("approve after reject: %v", err)
	}
	if _, err := s.RejectUpload(ctx, id, 1002, "", at); !errors.Is(err, upload.ErrAlreadyDecided) {
		t.Fatalf("second reject: %v", err)
	}
	if all, _ := s.Codes(ctx, 50); len(all) != 0 {
		t.Fatal("a rejected file produced a code")
	}
	if r, _ := s.UploadRequest(ctx, id); r.DecidedBy != 1001 {
		t.Fatalf("the second admin overwrote the decision: %+v", r)
	}
	// The same file may be sent again later: the rejected row no longer blocks it.
	if r, err := s.SubmitUpload(ctx, submit(7, "bad")); err != nil || r.Duplicate {
		t.Fatalf("resending after a rejection: %+v %v", r, err)
	}
	rows, _, _ := s.UploadRequests(ctx, upload.Rejected, 0, 10)
	if len(rows) != 1 || rows[0].ID != id {
		t.Fatalf("history: %+v", rows)
	}
}

func TestAnApprovalAndARejectionRaceToOneOutcome(t *testing.T) {
	s := upStore(t, "inst_A")
	ctx := context.Background()
	for round := 0; round < 6; round++ {
		res, err := s.SubmitUpload(ctx, submit(int64(50+round), "race"))
		if err != nil {
			t.Fatal(err)
		}
		id := res.Request.ID
		var wg sync.WaitGroup
		var aerr, rerr error
		wg.Add(2)
		go func() { defer wg.Done(); _, _, aerr = s.ApproveUpload(ctx, id, approveOpts(1001)) }()
		go func() { defer wg.Done(); _, rerr = s.RejectUpload(ctx, id, 1002, "", at) }()
		wg.Wait()
		if (aerr == nil) == (rerr == nil) {
			t.Fatalf("round %d: approve=%v reject=%v: exactly one must win", round, aerr, rerr)
		}
		row, _ := s.UploadRequest(ctx, id)
		switch row.Status {
		case upload.Approved:
			if row.CodeSlug == "" || row.FileID == "" {
				t.Fatalf("approved without a code: %+v", row)
			}
		case upload.Rejected:
			if row.FileID != "" || row.CodeSlug != "" {
				t.Fatalf("rejected but kept something: %+v", row)
			}
		default:
			t.Fatalf("still %s", row.Status)
		}
	}
	// Exactly the approvals made codes.
	rows, _, _ := s.UploadRequests(ctx, upload.Approved, 0, 100)
	all, _ := s.Codes(ctx, 100)
	if len(all) != len(rows) {
		t.Fatalf("%d approved requests but %d codes", len(rows), len(all))
	}
}

func TestTheQueueListsNewestFirstAndPages(t *testing.T) {
	s := upStore(t, "inst_A")
	ctx := context.Background()
	var ids []int64
	for i := 0; i < 5; i++ {
		r, err := s.SubmitUpload(ctx, submit(int64(10+i), "p"))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, r.Request.ID)
	}
	page, next, err := s.UploadRequests(ctx, upload.Pending, 0, 2)
	if err != nil || len(page) != 2 || page[0].ID != ids[4] || page[1].ID != ids[3] || next != ids[3] {
		t.Fatalf("%+v next=%d %v", page, next, err)
	}
	if page[0].Name != "Ali" || page[0].Username != "ali" {
		t.Fatalf("the uploader's name is not kept: %+v", page[0])
	}
	page, next, _ = s.UploadRequests(ctx, upload.Pending, next, 2)
	if len(page) != 2 || page[0].ID != ids[2] || next != ids[1] {
		t.Fatalf("%+v next=%d", page, next)
	}
	page, next, _ = s.UploadRequests(ctx, upload.Pending, next, 2)
	if len(page) != 1 || page[0].ID != ids[0] || next != 0 {
		t.Fatalf("last page: %+v next=%d", page, next)
	}
	if _, _, err := s.UploadRequests(ctx, "bogus", 0, 2); !errors.Is(err, store.ErrInvalid) {
		t.Fatal(err)
	}
	if n, _ := s.PendingUploads(ctx); n != 5 {
		t.Fatalf("%d", n)
	}
}

func TestUploadBansAreSeparateFromBotBans(t *testing.T) {
	s := upStore(t, "inst_A")
	ctx := context.Background()
	if barred, _ := s.UploaderBanned(ctx, 7); barred {
		t.Fatal("barred by default")
	}
	if err := s.BanUploader(ctx, 7, 1001, "spam"); err != nil {
		t.Fatal(err)
	}
	if err := s.BanUploader(ctx, 7, 1002, "again"); err != nil { // a second ban updates, not fails
		t.Fatal(err)
	}
	if barred, _ := s.UploaderBanned(ctx, 7); !barred {
		t.Fatal("not barred")
	}
	if u, err := s.TouchUser(ctx, 7); err != nil || u.Banned() {
		t.Fatalf("an upload ban must not be a bot ban: %+v %v", u, err)
	}
	bans, _ := s.UploadBans(ctx)
	if len(bans) != 1 || bans[0].BannedBy != 1002 || bans[0].Reason != "again" {
		t.Fatalf("%+v", bans)
	}
	if err := s.UnbanUploader(ctx, 7, 1001); err != nil {
		t.Fatal(err)
	}
	if err := s.UnbanUploader(ctx, 7, 1001); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unbanning twice: %v", err)
	}
	// A full bot ban is a different thing again, and not touched here.
	if err := s.BanUploader(ctx, 0, 1001, ""); !errors.Is(err, store.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestUploadsAreIsolatedBetweenInstances(t *testing.T) {
	a := upStore(t, "inst_A")
	b := openSecond(t, "inst_B")
	ctx := context.Background()
	res, err := a.SubmitUpload(ctx, submit(7, "a-only"))
	if err != nil {
		t.Fatal(err)
	}
	_ = a.BanUploader(ctx, 7, 1001, "")
	_ = a.SaveUploadSettings(ctx, upload.Settings{On: true, DailyCap: 1, MaxMB: 1}, 1001)

	if _, err := b.UploadRequest(ctx, res.Request.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B read A's request: %v", err)
	}
	if rows, _, _ := b.UploadRequests(ctx, upload.Pending, 0, 10); len(rows) != 0 {
		t.Fatalf("B listed %d of A's requests", len(rows))
	}
	if n, _ := b.PendingUploads(ctx); n != 0 {
		t.Fatalf("B counted %d", n)
	}
	if barred, _ := b.UploaderBanned(ctx, 7); barred {
		t.Fatal("B saw A's ban")
	}
	if bans, _ := b.UploadBans(ctx); len(bans) != 0 {
		t.Fatal("B listed A's bans")
	}
	if g, _ := b.UploadSettings(ctx); g.On {
		t.Fatal("B saw A's switch")
	}
	// B cannot decide A's request, and A's request stays pending.
	if _, _, err := b.ApproveUpload(ctx, res.Request.ID, approveOpts(1001)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B approved A's request: %v", err)
	}
	if _, err := b.RejectUpload(ctx, res.Request.ID, 1001, "", at); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B rejected A's request: %v", err)
	}
	if r, _ := a.UploadRequest(ctx, res.Request.ID); r.Status != upload.Pending || r.FileID == "" {
		t.Fatalf("%+v", r)
	}
	// Quota is per instance too: the same person, same day, full cap in B.
	in := submit(7, "b1")
	in.DailyCap = 1
	if _, err := b.SubmitUpload(ctx, in); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SubmitUpload(ctx, withFile(in, "b2")); !errors.Is(err, upload.ErrQuota) {
		t.Fatal(err)
	}
	if _, err := a.SubmitUpload(ctx, withFile(in, "a2")); !errors.Is(err, upload.ErrQuota) {
		t.Fatalf("A's own quota (1 used already): %v", err)
	}
}
