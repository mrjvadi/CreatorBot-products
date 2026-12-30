// Command paneldev serves the uploader's web panel against a real Postgres
// store with fake Telegram, for screenshot review. Development only: it signs
// its own identity header, so it must never run anywhere but a developer's
// machine, bound to loopback.
//
//	PANELDEV_DSN=postgres://upl_dev_shots_app:app@127.0.0.1:55440/upl_dev_shots go run ./cmd/paneldev -seed
package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"sync/atomic"
	"time"

	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/botcopy"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/sponsor"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/tgfiles"
	"github.com/mrjvadi/products/uploader/internal/web"
)

// publicURL stands in for the bot's public address; nothing calls it.
const publicURL = "https://bot.example.test"

// demoToken only feeds the fingerprint; it is not a real bot token.
const demoToken = "paneldev:demo-token"

// nextFakeMessageID numbers the messages the fake Telegram "sends".
var nextFakeMessageID atomic.Int64

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	seedFlag := flag.Bool("seed", false, "reset this instance's data and write demo data, then serve")
	seedOnly := flag.Bool("seed-only", false, "seed and exit")
	flag.Parse()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(log, *seedFlag || *seedOnly, *seedOnly); err != nil {
		log.Error("paneldev", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger, doSeed, exitAfterSeed bool) error {
	dsn := os.Getenv("PANELDEV_DSN")
	if dsn == "" {
		return fmt.Errorf("PANELDEV_DSN is required")
	}
	inst := env("PANELDEV_INSTANCE", "inst_dev")
	user, err := strconv.ParseInt(env("PANELDEV_USER", "1"), 10, 64)
	if err != nil {
		return fmt.Errorf("PANELDEV_USER: %w", err)
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn, inst)
	if err != nil {
		return err
	}
	defer st.Close()
	fp := code.Fingerprint(demoToken)
	if doSeed {
		if err := seed(ctx, dsn, inst, st, user, fp, log); err != nil {
			return fmt.Errorf("seed: %w", err)
		}
		if exitAfterSeed {
			return nil
		}
	} else if err := st.EnsureOwner(ctx, user); err != nil {
		return err
	}

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	box, err := secretbox.New("00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	if err != nil {
		return err
	}
	payments := payment.New(payment.Config{Store: st, Box: box, Notifier: fakeNotifier{log: log}, BotUser: "demo_uploader_bot", PublicURL: publicURL, Log: log})
	if doSeed {
		on := map[pay.Method]bool{pay.Card: true, pay.TONWal: true}
		card, holder, ton := "6037991234567893", "علی رضایی", "UQDemoTonAddress0000000000000000000000000000000"
		if err := payments.SaveSettings(ctx, payment.SettingsPatch{CardNumber: &card, CardHolder: &holder, TONAddress: &ton, On: on}); err != nil {
			return fmt.Errorf("payment settings: %w", err)
		}
	}
	// what the bot does at start: earlier settings and history reach the engine
	if err := payments.TakeOver(ctx); err != nil {
		return fmt.Errorf("take over payments: %w", err)
	}
	emojis, err := demoEmoji(ctx, st, doSeed)
	if err != nil {
		return err
	}
	words, err := botcopy.New(st, botcopy.Options{Log: log, BotName: "Demo",
		Emoji: func(context.Context) bool { return emojis != nil }})
	if err != nil {
		return err
	}
	h, err := web.New(web.Options{
		Emoji: emojis, Texts: words,
		Store: st, Sponsor: fakeSponsor{}, Key: pub, Instance: inst, TokenFingerprint: fp,
		BotUsername: "demo_uploader_bot", Messenger: fakeTG{log: log}, Now: time.Now, Log: log,
		Ext: map[string]any{web.ExtAttach: bot.NewAttachBridge(bot.NewMemoryState(time.Now)), web.ExtPayments: payments, web.ExtPublicURL: publicURL, web.ExtSeriesCover: web.SeriesCoverRequester(func(context.Context, int64, int64) error { return nil }), web.ExtReceipts: web.ReceiptSource(fakeReceipts{}),
			// Lane G: without a rights checker the panel can only ever show
			// "this host cannot check the bot's rights", so the harness plays
			// one. Chat -1 is refused, to shoot the refusal state too.
			web.ExtBotRights: fakeRights{log: log}},
		Deps: []web.Dependency{{Name: "postgres", Check: st.Ping}},
	})
	if err != nil {
		return err
	}
	// The wrapper plays the hub: a fresh signed identity on every request.
	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		now := time.Now()
		tok, err := panelv1.Sign(priv, panelv1.Identity{Instance: inst, TelegramID: user, IssuedAt: now, ExpiresAt: now.Add(panelv1.TokenTTL)})
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		r.Header.Set(panelv1.HeaderIdentity, tok)
		h.ServeHTTP(w, r)
	})
	addr := "127.0.0.1:" + env("PANELDEV_PORT", "58190")
	log.Info("paneldev serving", "url", "http://"+addr+"/", "instance", inst, "user", user, "fingerprint", fp)
	srv := &http.Server{Addr: addr, Handler: wrapped, ReadHeaderTimeout: 5 * time.Second}
	return srv.ListenAndServe()
}

// ── fakes ──────────────────────────────────────────────────────────────────

type fakeTG struct{ log *slog.Logger }

func (f fakeTG) SendMessage(_ context.Context, chatID int64, text string, _ *tg.InlineKeyboardMarkup) (tg.Message, error) {
	f.log.Info("fake telegram: message", "chat", chatID, "text", text)
	return tg.Message{}, nil
}

func (f fakeTG) SendFile(_ context.Context, chatID int64, kind, fileID, caption string) (tg.Message, error) {
	f.log.Info("fake telegram: file", "chat", chatID, "kind", kind, "file", fileID, "caption", caption)
	return tg.Message{}, nil
}

// SendFileOpts makes fakeTG a storagesync.Sender, which is what the panel's
// "copy the older files into the channel" button needs (Lane G). Each call
// gets its own message id, so the items end up with distinct references.
func (f fakeTG) SendFileOpts(_ context.Context, chatID int64, kind, fileID, caption string, _ tg.SendOpts) (tg.Message, error) {
	f.log.Info("fake telegram: file into the storage channel", "chat", chatID, "kind", kind, "file", fileID)
	return tg.Message{MessageID: nextFakeMessageID.Add(1)}, nil
}

// fakeRights plays a bot that is a proper admin of every channel but one, so
// both the accepted and the refused path can be seen in the panel.
type fakeRights struct{ log *slog.Logger }

func (f fakeRights) BotRights(_ context.Context, chat int64) (tgfiles.Rights, error) {
	f.log.Info("fake telegram: bot rights", "chat", chat)
	if chat == -1 {
		return tgfiles.Rights{Reason: tgfiles.ReasonCannotPost}, nil
	}
	return tgfiles.Rights{Reason: tgfiles.ReasonOK, Title: "Demo storage channel"}, nil
}

type fakeNotifier struct{ log *slog.Logger }

func (f fakeNotifier) Notify(_ context.Context, chat int64, text string, _ *tg.InlineKeyboardMarkup) error {
	f.log.Info("fake telegram: notify", "chat", chat, "text", text)
	return nil
}

type fakeSponsor struct{}

func (fakeSponsor) Offered() int         { return 1 }
func (fakeSponsor) SetOffered(int) error { return nil }
func (fakeSponsor) Free() bool           { return true }
func (fakeSponsor) Sold() []sponsor.Slot {
	return []sponsor.Slot{{ChatID: -1002000000001, Title: "کانال حامی نمونه", JoinURL: "https://t.me/+demo", Sold: true}}
}
func (fakeSponsor) Platform() []sponsor.PlatformSlot {
	return []sponsor.PlatformSlot{{Slot: sponsor.Slot{ChatID: -1002000000002, Title: "کانال پلتفرم", JoinURL: "https://t.me/+plat"}, Main: true, Reserved: true}}
}

// demoReceiptID is the file_id the seeded receipt payment carries.
const demoReceiptID = "DEMO-RECEIPT"

// fakeReceipts serves one generated bank-receipt-looking PNG for the demo id.
type fakeReceipts struct{}

func (fakeReceipts) Download(_ context.Context, id string, _ int64) ([]byte, error) {
	if id != demoReceiptID {
		return nil, fmt.Errorf("no such file")
	}
	img := image.NewRGBA(image.Rect(0, 0, 360, 480))
	for y := 0; y < 480; y++ {
		for x := 0; x < 360; x++ {
			img.Set(x, y, color.RGBA{246, 247, 250, 255})
		}
	}
	for y := 0; y < 80; y++ { // header band
		for x := 0; x < 360; x++ {
			img.Set(x, y, color.RGBA{31, 122, 90, 255})
		}
	}
	for row := 0; row < 7; row++ { // text-like lines
		for y := 120 + row*48; y < 132+row*48; y++ {
			for x := 32; x < 328-(row%3)*70; x++ {
				img.Set(x, y, color.RGBA{190, 196, 206, 255})
			}
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
