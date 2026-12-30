package main

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/gate"
	"github.com/mrjvadi/products/uploader/internal/store"
)

var titles = []string{
	"جزوه ریاضی عمومی", "فیلم آموزش پایتون", "بسته عکس‌های طبیعت", "پادکست هفتگی فناوری", "کتاب صوتی صد سال تنهایی",
	"نمونه سوالات کنکور", "آهنگ‌های جدید", "اسلاید ارائه فروش", "راهنمای نصب برنامه", "مستند تاریخ ایران",
	"قالب‌های پاورپوینت", "پکیج فونت فارسی", "ویدیو معرفی محصول", "آلبوم خانوادگی", "گزارش مالی فصل سوم",
	"آموزش طراحی لوگو", "مجموعه کلیپ‌های کوتاه", "فایل‌های پروژه نهایی", "خلاصه کتاب روانشناسی", "ریمیکس شب یلدا",
	"دوره مقدماتی انگلیسی", "تصاویر تبلیغاتی", "نقشه‌های مهندسی", "صدای ضبط‌شده جلسه", "بسته استیکر",
}

var folderTitles = []string{"آموزشی", "رسانه", "دوره‌ها", "جزوه‌ها", "ترم اول"}

var kinds = []code.Kind{code.KindDocument, code.KindPhoto, code.KindVideo, code.KindAudio, code.KindVoice, code.KindAnimation}

func ago(d time.Duration) time.Time { return time.Now().Add(-d) }

// seed resets this instance's data and writes demo data through the store,
// using a second app-role pool only to backdate timestamps the store stamps
// with now().
func seed(ctx context.Context, dsn, inst string, st *store.Store, owner int64, fp string, log *slog.Logger) error {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return err
	}
	cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		_, err := c.Exec(ctx, `select set_config('uploader.instance', $1, false)`, inst)
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	exec := func(q string, a ...any) error { _, err := pool.Exec(ctx, q, a...); return err }

	// The wallet ledger is append-only for the app role, so a re-seed clears it
	// as the database owner (PANELDEV_OWNER_DSN); on a fresh database there is
	// nothing to clear.
	if owner := os.Getenv("PANELDEV_OWNER_DSN"); owner != "" {
		conn, err := pgx.Connect(ctx, owner)
		if err != nil {
			return fmt.Errorf("owner connect: %w", err)
		}
		defer conn.Close(ctx)
		if _, err := conn.Exec(ctx, `select set_config('uploader.instance', $1, false)`, inst); err != nil {
			return err
		}
		if _, err := conn.Exec(ctx, `delete from series_entitlements; delete from wallet_ledger; delete from wallet_balances; delete from pay_deposits; delete from pay_events; delete from pay_details; delete from pay_access; delete from pay_cards; delete from pay_methods`); err != nil {
			return fmt.Errorf("reset wallet: %w", err)
		}
	}

	// Reset (RLS limits every delete to this instance).
	for _, t := range []string{"reports", "series_entitlements", "payments", "series", "subscriptions", "sub_plans", "broadcasts", "codes", "users", "memberships", "instance_locks", "lock_notifications", "folders", "admins", "preview_chats", "backup_runs", "restore_runs"} {
		if err := exec("delete from " + t); err != nil {
			return fmt.Errorf("reset %s: %w", t, err)
		}
	}
	if err := st.EnsureOwner(ctx, owner); err != nil {
		return err
	}
	_ = st.SaveAdmin(ctx, admin.Admin{TelegramID: 7001, Perms: admin.Perms{ManageCodes: true, ViewStats: true}}, owner)
	_ = st.SaveAdmin(ctx, admin.Admin{TelegramID: 7002, Perms: admin.Perms{Broadcast: true, ManageUsers: true, ViewStats: true}}, owner)

	rng := rand.New(rand.NewSource(42))
	hash, err := gate.HashPassword("demo1234")
	if err != nil {
		return err
	}

	// Nested folders; codes are spread over them below (index % 5).
	var folderIDs []string
	for _, f := range []struct{ title, parent int }{{0, -1}, {1, -1}, {2, 0}, {3, 0}, {4, 2}} {
		parent := ""
		if f.parent >= 0 {
			parent = folderIDs[f.parent]
		}
		row, err := st.CreateFolder(ctx, folderTitles[f.title], parent)
		if err != nil {
			return fmt.Errorf("folder: %w", err)
		}
		folderIDs = append(folderIDs, row.ID)
	}

	// Codes: 25, mixed gates, 1-6 items; two with an old-token fingerprint.
	staleCodes := map[int]bool{3: true, 11: true}
	var ids []code.ID
	for i := 0; i < 25; i++ {
		id := code.ID(fmt.Sprintf("c_dev_%02d", i))
		c, err := code.New(id, code.Slug(fmt.Sprintf("demo-%02d", i+1)), titles[i], owner, ago(time.Duration(25-i)*18*time.Hour))
		if err != nil {
			return err
		}
		n := 1 + rng.Intn(6)
		for p := 0; p < n; p++ {
			fprint := fp
			if staleCodes[i] && p < 2 {
				fprint = "0ldf1ngerpr1nt00"
			}
			cap := ""
			if p%2 == 0 {
				cap = fmt.Sprintf("بخش %d از %s", p+1, titles[i])
			}
			c.Items = append(c.Items, code.Item{Position: p, Kind: kinds[(i+p)%len(kinds)], FileID: fmt.Sprintf("BQACAgQ-demo-%02d-%d", i, p),
				FileUniqueID: fmt.Sprintf("uniq%02d%d", i, p), TokenFingerprint: fprint, Caption: cap})
		}
		if i%5 != 0 || i == 0 {
			c.Folder = folderIDs[i%5]
		}
		switch i % 6 {
		case 1:
			c.Gates.PasswordHash = hash
		case 2:
			c.Gates.MaxDownloadsPerUser = 3
		case 3:
			c.Gates.ExpiresAt = time.Now().Add(72 * time.Hour)
		case 4:
			c.Gates.AutoDeleteAfter = 30 * time.Second
		case 5:
			c.ProtectContent = true
		}
		if i == 8 {
			c.Gates.MaxTotalDeliveries = 40
		}
		if i == 9 {
			c.Gates.ExpiresAt = ago(48 * time.Hour) // already expired
		}
		if i == 12 {
			c.Enabled = false
		}
		if err := st.SaveCode(ctx, c); err != nil {
			return fmt.Errorf("save code %d: %w", i, err)
		}
		ids = append(ids, id)
	}

	// Users, backdated over 14 days; a few blocked or banned.
	const nUsers = 80
	for u := 0; u < nUsers; u++ {
		tid := int64(100000 + u)
		if _, err := st.TouchUser(ctx, tid); err != nil {
			return err
		}
		first := ago(time.Duration(rng.Intn(14*24)) * time.Hour)
		last := ago(time.Duration(rng.Intn(int(time.Since(first).Hours())+1)) * time.Hour)
		if err := exec(`update users set first_seen_at=$2, last_seen_at=$3 where telegram_id=$1`, tid, first, last); err != nil {
			return err
		}
	}
	for u := 0; u < 6; u++ {
		_ = st.MarkBlocked(ctx, int64(100000+u))
	}
	_ = st.BanUser(ctx, 100010, owner, "هرزنامه")
	_ = st.BanUser(ctx, 100011, owner, "")

	// Deliveries, weighted to the first codes and to recent days.
	for d := 0; d < 400; d++ {
		cid := ids[int(float64(len(ids))*rng.Float64()*rng.Float64())]
		day := time.Duration(rng.Intn(14*24)) * time.Hour
		did, err := st.RecordDelivery(ctx, cid, int64(100000+rng.Intn(nUsers)), nil)
		if err != nil {
			return err
		}
		if err := exec(`update deliveries set delivered_at=$2 where id=$1`, did, ago(day)); err != nil {
			return err
		}
	}

	// Library locks and memberships.
	type lk struct {
		l      forcejoin.Lock
		joined int
	}
	locks := []lk{
		{forcejoin.Lock{Kind: forcejoin.KindChat, Mode: forcejoin.Mandatory, ChatID: -1001000000001, Title: "کانال اصلی ما", MemberCap: 100, Active: true}, 96},
		{forcejoin.Lock{Kind: forcejoin.KindChat, Mode: forcejoin.Mandatory, ChatID: -1001000000002, Title: "گروه گفتگو", MemberCap: 50, Active: true}, 50},
		{forcejoin.Lock{Kind: forcejoin.KindChat, Mode: forcejoin.Optional, ChatID: -1001000000003, Title: "کانال اخبار", Active: true}, 30},
		{forcejoin.Lock{Kind: forcejoin.KindChat, Mode: forcejoin.Mandatory, ChatID: -1001000000004, Title: "کانال همکار", Active: false}, 12},
		{forcejoin.Lock{Kind: forcejoin.KindLink, Mode: forcejoin.Optional, Title: "صفحه اینستاگرام", URL: "https://instagram.com/demo", Active: true}, 0},
	}
	for _, x := range locks {
		x.l.CreatedBy = owner
		saved, err := st.UpsertLock(ctx, x.l)
		if err != nil {
			return fmt.Errorf("lock %q: %w", x.l.Title, err)
		}
		// Joins are counted from cap_from, so move it back before recording.
		if err := exec(`update instance_locks set cap_from=$2 where id=$1`, saved.ID, ago(20*24*time.Hour)); err != nil {
			return err
		}
		for j := 0; j < x.joined; j++ {
			tid := int64(100000+j%nUsers) + int64(j/nUsers)*1000
			at := ago(time.Duration(rng.Intn(10*24))*time.Hour + time.Minute)
			if err := st.RecordMembership(ctx, x.l.ChatID, tid, true, at); err != nil {
				return err
			}
			if j%9 == 0 { // about one in nine has left again
				if err := st.RecordMembership(ctx, x.l.ChatID, tid, false, at.Add(time.Hour)); err != nil {
					return err
				}
			}
		}
		if saved.MemberCap > 0 {
			if _, err := st.EnforceCap(ctx, saved.ID); err != nil {
				return err
			}
		}
	}

	// Broadcasts: every kind and several statuses.
	mk := func(b store.Broadcast) (store.Broadcast, error) {
		b.CreatedBy = owner
		return st.CreateBroadcast(ctx, b)
	}
	setState := func(id int64, status string, total, sent, failed, blocked int, age time.Duration) error {
		return exec(`update broadcasts set status=$2,total=$3,sent=$4,failed=$5,blocked=$6,created_at=$7,
			started_at=$7, finished_at = case when $2 in ('done','cancelled','failed') then $7 + interval '4 minutes' end where id=$1`,
			id, status, total, sent, failed, blocked, ago(age))
	}
	b1, err := mk(store.Broadcast{Kind: store.KindText, Text: "سلام! کدهای جدید این هفته اضافه شد. از ربات دیدن کنید.", ButtonTitle: "باز کردن ربات", ButtonURL: "https://t.me/demo_uploader_bot"})
	if err != nil {
		return err
	}
	_ = setState(b1.ID, "done", 74, 66, 2, 6, 3*24*time.Hour)
	b2, err := mk(store.Broadcast{Kind: store.KindText, Text: "اطلاعیه: ربات امشب برای نگهداری چند دقیقه در دسترس نیست.", AutoDeleteAfter: time.Hour})
	if err != nil {
		return err
	}
	_ = setState(b2.ID, "running", 74, 31, 1, 0, 10*time.Minute)
	b3, err := mk(store.Broadcast{Kind: store.KindCode, CodeID: string(ids[0])})
	if err != nil {
		return err
	}
	_ = setState(b3.ID, "done", 70, 69, 0, 1, 6*24*time.Hour)
	b4, err := mk(store.Broadcast{Kind: store.KindText, Text: "پیام آزمایشی که لغو شد."})
	if err != nil {
		return err
	}
	_ = st.CancelBroadcast(ctx, b4.ID)
	b5, err := mk(store.Broadcast{Kind: store.KindText, Text: "ارسال ناموفق به دلیل محدودیت تلگرام."})
	if err != nil {
		return err
	}
	_ = st.FailBroadcast(ctx, b5.ID, "too many requests")
	if _, err := mk(store.Broadcast{Kind: store.KindCopy, Status: store.BroadcastAwaiting}); err != nil {
		return err
	}
	if _, err := mk(store.Broadcast{Kind: store.KindText, Text: "پیام صف‌شده برای ارسال بعدی."}); err != nil {
		return err
	}

	// Delivery settings and preview chats.
	if err := st.SaveDeliverySettings(ctx, code.DeliverySettings{
		Signature: "دریافت از {code} - تعداد دریافت: {downloads}", SignatureOn: true, RemoveLinks: true,
		DefaultProtect: true, DefaultAutoDeleteSeconds: 300, WarnText: "این فایل‌ها تا {time} دیگر حذف می‌شوند؛ ذخیره کنید.", WarnKeep: true,
	}); err != nil {
		return fmt.Errorf("delivery settings: %w", err)
	}
	if err := st.AddPreviewChat(ctx, -1003000000001, "کانال پیش‌نمایش"); err != nil {
		return err
	}
	if err := st.AddPreviewChat(ctx, 7001, "ادمین آزمایشی"); err != nil {
		return err
	}

	if err := seedExtras(ctx, st, exec, owner, fp, ids, log); err != nil {
		return fmt.Errorf("extras: %w", err)
	}
	if err := seedStorage(ctx, st, exec, owner, ids, log); err != nil {
		return fmt.Errorf("storage: %w", err)
	}

	if err := seedUploads(ctx, st, exec, owner, ids, log); err != nil {
		return fmt.Errorf("uploads: %w", err)
	}

	log.Info("seeded", "codes", len(ids), "users", nUsers, "locks", len(locks), "instance", inst)
	return nil
}
