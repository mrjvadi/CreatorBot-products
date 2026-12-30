package main

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/upload"
)

// seedUploads writes what Lane H's page shows: uploads switched on, a queue of
// pending requests (one from another bot token, one with no name, one with a
// very long caption, and enough of them for a second page), a few approved and
// rejected ones, and two upload bans.
//
// Requests are inserted with SQL: the store's own SubmitUpload stamps now()
// and enforces the daily quota, and a request that is already decided (with
// its date, its code and its reason) is exactly what the API will not produce.
func seedUploads(ctx context.Context, st *store.Store, exec func(string, ...any) error, owner int64, ids []code.ID, log *slog.Logger) error {
	for _, t := range []string{"upload_requests", "upload_quota", "upload_bans"} {
		if err := exec("delete from " + t); err != nil {
			return fmt.Errorf("reset %s: %w", t, err)
		}
	}
	if err := st.SaveUploadSettings(ctx, upload.Settings{On: true, DailyCap: 5, MaxMB: 50}, owner); err != nil {
		return fmt.Errorf("upload settings: %w", err)
	}

	fp := code.Fingerprint(demoToken)
	const foreign = "otherbottoken123"
	n := 0
	insert := func(tg int64, name, user, kind string, size int64, caption, status, reason, slug string, token string, age time.Duration) error {
		n++
		fid, uid := "", fmt.Sprintf("uniq%04d", n)
		if status != "rejected" {
			fid = fmt.Sprintf("BQACAgIAAxkBAAI%04d", n)
		}
		var codeID, codeSlug string
		var decBy any
		var decAt any
		if status != "pending" {
			decBy, decAt = owner, time.Now().Add(-age/2)
		}
		if status == "approved" {
			codeID, codeSlug = slug, slug
		}
		return exec(`insert into upload_requests (telegram_id, uploader_name, uploader_username, kind, file_id, file_unique_id,
			token_fingerprint, file_size, caption, status, reject_reason, code_id, code_slug, decided_by, decided_at, created_at)
			values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
			tg, name, user, kind, fid, uid, token, size, caption, status, reason, codeID, codeSlug, decBy, decAt, time.Now().Add(-age))
	}

	// Slugs of real codes, so the "view code" links of approved rows resolve.
	var slugs []string
	for _, id := range ids[:3] {
		c, err := st.Code(ctx, id)
		if err != nil {
			return err
		}
		slugs = append(slugs, string(c.Slug))
	}

	long := strings.Repeat("این یک توضیح خیلی طولانی برای آزمایش است و باید در چند خط بریده شود، با لینک https://example.com/a/very/long/path/that/never/ends/and/must/wrap و یک کلمهٔ بی‌فاصلهٔ طولانی: "+strings.Repeat("الف", 60)+" ", 3)
	// Enough more for a second page (50 per page).
	for i := 0; i < 48; i++ {
		kind := kinds[i%len(kinds)]
		if err := insert(int64(5560000+i), fmt.Sprintf("کاربر %d", i+1), fmt.Sprintf("user_%d", i+1), string(kind),
			int64(100+i*37)*1024, fmt.Sprintf("فایل شمارهٔ %d", i+1), "pending", "", "", fp, 8*24*time.Hour+time.Duration(i)*time.Hour); err != nil {
			return fmt.Errorf("pending more: %w", err)
		}
	}

	pending := []struct {
		tg                int64
		name, user, kind  string
		size              int64
		caption, tokenFor string
		age               time.Duration
	}{
		{5550001, "مریم احمدی", "maryam_a", "photo", 482 * 1024, "عکس از سفر شمال", fp, 12 * time.Minute},
		{5550002, "", "", "video", 38 * 1024 * 1024, "", fp, 55 * time.Minute},
		{5550003, "Reza Karimi", "reza_k", "document", 4*1024*1024 + 300*1024, "جزوهٔ درس شبکه — فصل سوم", fp, 3 * time.Hour},
		{5550004, "کاربر با نام بسیار بلند که باید در عرض کم بشکند و سرریز نکند", "very_long_username_for_overflow_test", "audio", 9 * 1024 * 1024, long, fp, 7 * time.Hour},
		{5550005, "نگین", "", "voice", 120 * 1024, "پیام صوتی", foreign, 26 * time.Hour},
		{5550006, "سامان", "saman77", "animation", 2 * 1024 * 1024, "گیف خنده‌دار", fp, 2 * 24 * time.Hour},
		{5550007, "الهام", "elham", "video_note", 3 * 1024 * 1024, "", fp, 3 * 24 * time.Hour},
	}
	for _, p := range pending {
		if err := insert(p.tg, p.name, p.user, p.kind, p.size, p.caption, "pending", "", "", p.tokenFor, p.age); err != nil {
			return fmt.Errorf("pending: %w", err)
		}
	}
	approved := []struct {
		tg                int64
		name, user, title string
		size              int64
		age               time.Duration
	}{
		{5570001, "حسین", "hosein_p", "جزوهٔ ریاضی", 6 * 1024 * 1024, 5 * time.Hour},
		{5570002, "", "", "", 700 * 1024, 30 * time.Hour},
		{5570003, "سارا", "sara_m", "موسیقی آرام", 11 * 1024 * 1024, 5 * 24 * time.Hour},
	}
	for i, a := range approved {
		kind := []string{"document", "photo", "audio"}[i]
		if err := insert(a.tg, a.name, a.user, kind, a.size, a.title, "approved", "", slugs[i], fp, a.age); err != nil {
			return fmt.Errorf("approved: %w", err)
		}
	}
	for i, r := range []struct{ reason string }{{"spam"}, {"inappropriate"}, {"duplicate"}, {"other"}, {""}} {
		if err := insert(int64(5580000+i), fmt.Sprintf("فرستندهٔ %d", i+1), "", "photo", 300*1024, "", "rejected", r.reason, "", fp, time.Duration(i+1)*20*time.Hour); err != nil {
			return fmt.Errorf("rejected: %w", err)
		}
	}

	if err := st.BanUploader(ctx, 5559999, owner, "ارسال مکرر هرزنامه"); err != nil {
		return fmt.Errorf("ban: %w", err)
	}
	if err := st.BanUploader(ctx, 5558888, owner, ""); err != nil {
		return fmt.Errorf("ban: %w", err)
	}
	log.Info("seeded uploads", "pending", len(pending)+48)
	return nil
}
