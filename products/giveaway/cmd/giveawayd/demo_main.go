//go:build demo

// giveawayd نقطه ورود محصول قرعه‌کشی است.
//
// حالت محلی (پیش‌فرض): داده حافظه‌ای، تلگرام و NATS و پرداخت mock، یک instance
// نمونه و پنل روی :8080 — برای اجرا و تست بدون هیچ کلید واقعی:
//
//	go run ./cmd/giveawayd
//	curl -H 'Authorization: Bearer <token-from-log>' 127.0.0.1:8080/api/dashboard
//
// در استقرار پلتفرم، همین سیم‌کشی با آداپتورهای واقعی جایگزین می‌شود:
// store روی Postgres+RLS، Bus روی natsx، Membership روی kit/membership،
// Payments روی kit/payments، Telegram روی platform-sdk-go/tg و Seal روی
// kit/secretbox. هیچ secretی در کد یا لاگ نیست؛ از محیط خوانده می‌شود.
package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/mrjvadi/products/giveaway/internal/bot"
	"github.com/mrjvadi/products/giveaway/internal/domain"
	"github.com/mrjvadi/products/giveaway/internal/panel"
	"github.com/mrjvadi/products/giveaway/internal/service"
	"github.com/mrjvadi/products/giveaway/internal/store"
	"github.com/mrjvadi/products/giveaway/internal/testfake"
	"github.com/mrjvadi/products/platformwiring"
)

// sealLocal رمزکردن seed با AES-GCM و کلید محیطی است؛ در استقرار kit/secretbox.
func sealLocal() (func([]byte) ([]byte, error), func([]byte) ([]byte, error)) {
	rawKey := os.Getenv("GIVEAWAY_SEAL_KEY")
	if rawKey == "" {
		rawKey = string(randomSecret()) // demo build only, per-run key
	}
	key := sha256.Sum256([]byte(rawKey))
	block, _ := aes.NewCipher(key[:])
	gcm, _ := cipher.NewGCM(block)
	seal := func(plain []byte) ([]byte, error) {
		nonce := make([]byte, gcm.NonceSize())
		if _, err := rand.Read(nonce); err != nil {
			return nil, err
		}
		return gcm.Seal(nonce, nonce, plain, nil), nil
	}
	unseal := func(sealed []byte) ([]byte, error) {
		nonce, ct := sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():]
		return gcm.Open(nil, nonce, ct, nil)
	}
	return seal, unseal
}

// guardStartup is fail-closed: demo must be explicit, otherwise every
// secret must be present and long enough. No demo token in production.
func guardStartup() (demo bool, err error) {
	if os.Getenv("GIVEAWAY_DEMO") == "1" {
		return true, nil
	}
	for _, k := range []string{"GIVEAWAY_SEAL_KEY", "GIVEAWAY_CALLBACK_SECRET", "GIVEAWAY_WEBHOOK_SECRET", "GIVEAWAY_PANEL_TOKEN"} {
		if len(os.Getenv(k)) < 16 {
			return false, &startupError{k}
		}
	}
	return false, nil
}

type startupError struct{ key string }

func (e *startupError) Error() string {
	return "giveawayd: refusing to start, set GIVEAWAY_DEMO=1 for local demo or provide " + e.key + " (>=16 chars)"
}

func main() {
	demo, err := guardStartup()
	if err != nil {
		log.Fatal(err)
	}
	_ = demo
	wire, err := platformwiring.StartBot("giveaway", "demo")
	if err != nil {
		log.Fatalf("platform wiring: %v", err)
	}
	defer wire.Close()
	st := store.NewMemory()
	seal, unseal := sealLocal()
	svc := service.New(service.Deps{
		Store: st, Bus: &testfake.Bus{}, Membership: testfake.NewMembership(),
		Payments: &testfake.Payments{}, Seal: seal, Unseal: unseal,
	})
	// instance نمونه محلی؛ در استقرار از رویداد config پلتفرم ساخته می‌شود.
	_ = st.PutInstance(&domain.Instance{
		ID: "demo", OwnerID: 1, BotUsername: "DemoGiveawayBot", Plan: domain.PlanPro,
		DefaultLang: "fa", Settings: domain.DefaultSettings(),
	})
	b := &bot.Bot{
		InstanceID: "demo", Svc: svc, Store: st, TG: &testfake.Telegram{},
		Secret: []byte(os.Getenv("GIVEAWAY_CALLBACK_SECRET")),
	}
	panelToken := os.Getenv("GIVEAWAY_PANEL_TOKEN")
	if demo && panelToken == "" {
		panelToken = string(randomSecret())
	}
	p := &panel.Panel{Svc: svc, Store: st, Sessions: map[string]panel.Session{
		panelToken: {InstanceID: "demo", UserID: 1, ExpiresAt: time.Now().Add(24 * time.Hour)},
	}}

	mux := http.NewServeMux()
	mux.Handle("/", p.Handler())
	// وب‌هوک آپدیت تلگرام (قالب Bot API)؛ در استقرار از مسیر edge پلتفرم می‌آید.
	mux.HandleFunc("POST /webhook", func(w http.ResponseWriter, r *http.Request) {
		if !demo {
			want := os.Getenv("GIVEAWAY_WEBHOOK_SECRET")
			if want == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Telegram-Bot-Api-Secret-Token")), []byte(want)) != 1 {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}
		var up struct {
			UpdateID int64 `json:"update_id"`
			Message  *struct {
				Chat struct {
					ID int64 `json:"id"`
				} `json:"chat"`
				From struct {
					ID           int64  `json:"id"`
					FirstName    string `json:"first_name"`
					IsBot        bool   `json:"is_bot"`
					LanguageCode string `json:"language_code"`
				} `json:"from"`
				Text string `json:"text"`
			} `json:"message"`
			CallbackQuery *struct {
				ID   string `json:"id"`
				From struct {
					ID           int64  `json:"id"`
					FirstName    string `json:"first_name"`
					LanguageCode string `json:"language_code"`
				} `json:"from"`
				Message *struct {
					MessageID int64 `json:"message_id"`
					Chat      struct {
						ID int64 `json:"id"`
					} `json:"chat"`
				} `json:"message"`
				Data string `json:"data"`
			} `json:"callback_query"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&up); err != nil {
			http.Error(w, "bad update", http.StatusBadRequest)
			return
		}
		u := bot.Update{UpdateID: up.UpdateID}
		switch {
		case up.Message != nil:
			u.ChatID, u.UserID, u.DisplayName = up.Message.Chat.ID, up.Message.From.ID, up.Message.From.FirstName
			u.IsBot, u.LangCode, u.Text = up.Message.From.IsBot, up.Message.From.LanguageCode, up.Message.Text
		case up.CallbackQuery != nil:
			u.CallbackID, u.CallbackData = up.CallbackQuery.ID, up.CallbackQuery.Data
			u.UserID, u.DisplayName, u.LangCode = up.CallbackQuery.From.ID, up.CallbackQuery.From.FirstName, up.CallbackQuery.From.LanguageCode
			if up.CallbackQuery.Message != nil {
				u.ChatID, u.MessageID = up.CallbackQuery.Message.Chat.ID, up.CallbackQuery.Message.MessageID
			}
		default:
			w.WriteHeader(http.StatusOK)
			return
		}
		if err := b.Handle(r.Context(), u); err != nil {
			log.Printf("handle update: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	})

	// چک‌پوینت‌های ماندگاری، بستن کمپین و انقضای ادعا دوره‌ای اجرا می‌شوند.
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for range t.C {
			svc.Tick(context.Background())
		}
	}()

	addr := os.Getenv("GIVEAWAY_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	log.Printf("giveawayd demo listening on %s panel token=%s", addr, panelToken)
	log.Fatal(http.ListenAndServe(addr, mux))
}

func randomSecret() []byte {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		log.Fatal(err)
	}
	return []byte(hex.EncodeToString(b))
}
