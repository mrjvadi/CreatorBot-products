package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/store/storetest"
)

// seedWalletSeries adds what the account, series and link-item screens show: a
// series of six episodes in two seasons (two episodes are links), buyers of the
// whole series and of single episodes, a user with a wallet and a ledger, and a
// top-up waiting in the payments queue.
func seedWalletSeries(ctx context.Context, st *store.Store, exec func(string, ...any) error, owner int64, fp string, log *slog.Logger) error {
	show, err := st.CreateFolder(ctx, "سریال شبکهٔ خانگی", "")
	if err != nil {
		return err
	}
	var seasons []store.FolderRow
	for _, t := range []string{"فصل 1", "فصل 2"} {
		f, err := st.CreateFolder(ctx, t, show.ID)
		if err != nil {
			return err
		}
		seasons = append(seasons, f)
	}
	var episodes []code.ID
	for i := 0; i < 6; i++ {
		id := code.ID(fmt.Sprintf("c_ser_%02d", i))
		c, err := code.New(id, code.Slug(fmt.Sprintf("shab-%d-%d", i/3+1, i%3+1)), fmt.Sprintf("قسمت %d فصل %d", i%3+1, i/3+1), owner, ago(time.Duration(30-i)*24*time.Hour))
		if err != nil {
			return err
		}
		c.Folder = seasons[i/3].ID
		c.Items = []code.Item{{Position: 0, Kind: code.KindVideo, FileID: fmt.Sprintf("BAACAgQ-ser-%d", i), FileUniqueID: fmt.Sprintf("userq%d", i), TokenFingerprint: fp, Caption: "فایل ویدیو"}}
		if i%3 == 0 {
			link, err := code.NewLinkItem(fmt.Sprintf("https://youtu.be/dQw4w9WgXc%d", i), "", "نسخهٔ آنلاین (لینک خصوصی)")
			if err != nil {
				return err
			}
			link.Position = 1
			c.Items = append(c.Items, link)
		}
		if err := st.SaveCode(ctx, c); err != nil {
			return fmt.Errorf("episode %d: %w", i, err)
		}
		episodes = append(episodes, id)
	}
	v, err := st.CreateSeries(ctx, store.Series{FolderID: show.ID, Title: "سریال شبکهٔ خانگی", Description: "ماجرای یک خانوادهٔ بزرگ در سه فصل؛ قسمت‌های تازه هر هفته اضافه می‌شود.",
		Currency: pay.IRT, PriceSeries: 600000, PriceEpisode: 120000, Visible: true})
	if err != nil {
		return err
	}
	if err := st.SetSeriesCover(ctx, v.ID, code.Cover{FileID: "COVER-DEMO", FileUniqueID: "cover-demo", TokenFingerprint: fp}); err != nil {
		return err
	}
	// a second, free series so the list has two cards
	free, err := st.CreateFolder(ctx, "آموزش مقدماتی", "")
	if err != nil {
		return err
	}
	if _, err := st.CreateSeries(ctx, store.Series{FolderID: free.ID, Title: "آموزش مقدماتی", Currency: pay.IRT, Visible: false}); err != nil {
		return err
	}

	now := time.Now()
	const user = int64(100033)
	adjust := func(u int64, n int64, note string) error {
		_, _, err := st.AdjustWallet(ctx, u, pay.IRT, n, owner, note)
		return err
	}
	// a top-up by card, confirmed; a gift; two purchases from the balance
	p, err := storetest.CreateSubjectPayment(ctx, st, user, pay.Subject{Kind: pay.KindTopup, Title: "شارژ حساب", Currency: pay.IRT, Amount: 500000}, pay.Card, "")
	if err != nil {
		return err
	}
	if _, _, err := storetest.ConfirmPayment(ctx, st, p.ID, owner, "ref-9001", now); err != nil {
		return err
	}
	if err := adjust(user, 100000, "هدیهٔ ثبت‌نام"); err != nil {
		return err
	}
	if _, err := st.PayWithWallet(ctx, store.WalletPurchase{User: user, Kind: pay.KindEpisode, SeriesID: v.ID, CodeID: string(episodes[0])}, now); err != nil {
		return err
	}
	if _, err := st.PayWithWallet(ctx, store.WalletPurchase{User: user, Kind: pay.KindEpisode, SeriesID: v.ID, CodeID: string(episodes[1])}, now); err != nil {
		return err
	}
	if err := adjust(user, -20000, "اصلاح شارژ اشتباهی"); err != nil {
		return err
	}
	// buyers of the whole series
	for _, u := range []int64{100034, 100035} {
		if err := adjust(u, 600000, "اعتبار آزمایشی"); err != nil {
			return err
		}
		if _, err := st.PayWithWallet(ctx, store.WalletPurchase{User: u, Kind: pay.KindSeries, SeriesID: v.ID}, now); err != nil {
			return err
		}
	}
	// the payments queue: a top-up waiting for its receipt, a series payment confirmed by card
	tp, err := storetest.CreateSubjectPayment(ctx, st, 100036, pay.Subject{Kind: pay.KindTopup, Title: "شارژ حساب", Currency: pay.IRT, Amount: 200000}, pay.Card, "")
	if err != nil {
		return err
	}
	if _, err := storetest.SubmitReceipt(ctx, st, tp.ID, 100036, demoReceiptID, "demo-unique-topup", "photo"); err != nil {
		return err
	}
	if err := exec(`update payments set created_at=$2 where id=$1`, tp.ID, now.Add(-40*time.Minute)); err != nil {
		return err
	}
	sp, err := storetest.CreateSubjectPayment(ctx, st, 100037, pay.Subject{Kind: pay.KindSeries, SeriesID: v.ID, Title: v.Title, Currency: pay.IRT, Amount: 600000}, pay.Card, "")
	if err != nil {
		return err
	}
	if _, _, err := storetest.ConfirmPayment(ctx, st, sp.ID, owner, "ref-9002", now); err != nil {
		return err
	}
	log.Info("seeded wallet and series", "series", v.ID)
	return nil
}
