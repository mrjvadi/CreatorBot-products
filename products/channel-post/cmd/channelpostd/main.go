// channelpostd is one customer instance of the channel-post product.
//
// Configuration comes from the instance environment only (fail-closed:
// missing required values refuse to start rather than run open):
//
//	INSTANCE_ID   platform instance id (required)
//	OWNER_ID      owner's Telegram id (required)
//	BOT_TOKEN     this bot's token (required unless DEMO=1)
//	BOT_NAME      bot username, for the anonymous-inbox link
//	BOT_API_URL   Local Bot API root (default https://api.telegram.org)
//	PANEL_TOKEN   web panel login token (empty = panel disabled)
//	PANEL_ADDR    panel listen address (default :8080)
//	STORE_PATH    JSON snapshot path (default ./channelpost.json)
//	INBOX_SALT    salt for anonymous sender hashing (required)
//	DEMO=1        only in a demo build (-tags demo), loopback panel
//
// Real platform wiring (NATS client, botpay plan lookup, ads-bot) plugs
// into the bus.Bus / pay.Gateway / app.AdsProvider interfaces; see README.
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/mrjvadi/products/channel-post/internal/app"
	"github.com/mrjvadi/products/channel-post/internal/bot"
	"github.com/mrjvadi/products/channel-post/internal/bus"
	"github.com/mrjvadi/products/channel-post/internal/domain"
	"github.com/mrjvadi/products/channel-post/internal/pay"
	"github.com/mrjvadi/products/channel-post/internal/store"
	"github.com/mrjvadi/products/channel-post/internal/telegram"
	"github.com/mrjvadi/products/channel-post/internal/web"
	"github.com/mrjvadi/products/platformwiring"
)

type adapters struct {
	tg      telegram.Client
	gateway pay.Gateway
	ads     app.AdsProvider
	bus     bus.Bus
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	if err := run(); err != nil {
		log.Fatalf("channelpostd: %v", err)
	}
}

func run() error {
	instanceID := os.Getenv("INSTANCE_ID")
	ownerID, _ := strconv.ParseInt(os.Getenv("OWNER_ID"), 10, 64)
	salt := os.Getenv("INBOX_SALT")
	demo := os.Getenv("DEMO") == "1"
	if instanceID == "" || ownerID == 0 || salt == "" {
		return fmt.Errorf("INSTANCE_ID, OWNER_ID and INBOX_SALT are required (fail-closed)")
	}

	st, err := store.NewMemory(env("STORE_PATH", "./channelpost.json"))
	if err != nil {
		return err
	}

	var (
		tg      telegram.Client
		poller  *telegram.HTTPClient
		gateway pay.Gateway
		ads     app.AdsProvider
		b       bus.Bus
	)
	if demo {
		ad, err := demoAdapters()
		if err != nil {
			return err
		}
		tg, gateway, ads, b = ad.tg, ad.gateway, ad.ads, ad.bus
	} else {
		token := os.Getenv("BOT_TOKEN")
		if token == "" {
			return fmt.Errorf("BOT_TOKEN is required (fail-closed)")
		}
		poller = telegram.NewHTTPClient(env("BOT_API_URL", ""), token)
		tg = poller
		// Until the platform NATS client is wired here, plan/ad lookups go
		// through an unconnected mock and therefore fail closed to the
		// free plan / delayed free-tier delivery. See README remaining work.
		mock := bus.NewMock()
		b = mock
		gateway = pay.BusGateway{Bus: mock}
		ads = app.BusAdsProvider{Bus: mock}
	}

	wire, err := platformwiring.StartBot("channel-post", instanceID)
	if err != nil {
		log.Fatalf("platform wiring: %v", err)
	}
	defer wire.Close()
	svc := app.New(st, b, gateway, tg, ads, salt)
	if err := svc.EnsureOwner(instanceID, ownerID); err != nil {
		return err
	}
	bt := bot.New(svc, instanceID, ownerID, env("BOT_NAME", "channelpost_bot"))

	ctx := context.Background()
	// Scheduler + deliverer + auto-delete sweeper in-process.
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			svc.Tick(ctx, instanceID)
		}
	}()

	panel := web.New(svc, instanceID, ownerID, os.Getenv("PANEL_TOKEN"))
	go func() {
		addr := env("PANEL_ADDR", "127.0.0.1:8080")
		log.Printf("panel listening on %s", addr)
		log.Print(http.ListenAndServe(addr, panel.Handler()))
	}()

	if demo {
		seedDemo(ctx, svc, instanceID, ownerID)
		select {} // panel + workers run; Ctrl-C to stop
	}

	// Long-poll Telegram updates.
	var offset int64
	for {
		updates, err := poller.GetUpdates(ctx, offset)
		if err != nil {
			log.Printf("getUpdates: %v", err)
			time.Sleep(5 * time.Second)
			continue
		}
		for _, u := range updates {
			offset = u.UpdateID + 1
			bt.Handle(ctx, toBotUpdate(u))
		}
	}
}

func toBotUpdate(u telegram.RawUpdate) bot.Update {
	out := bot.Update{UpdateID: u.UpdateID}
	if u.Message != nil {
		text := u.Message.Text
		if text == "" {
			text = u.Message.Caption
		}
		out.Message = &bot.Message{MessageID: u.Message.MessageID, ChatID: u.Message.Chat.ID,
			FromID: u.Message.From.ID, Text: text, Media: u.Media()}
	}
	if u.CallbackQuery != nil && u.CallbackQuery.Message != nil {
		out.Callback = &bot.Callback{ID: u.CallbackQuery.ID, FromID: u.CallbackQuery.From.ID,
			ChatID: u.CallbackQuery.Message.Chat.ID, MessageID: u.CallbackQuery.Message.MessageID,
			Data: u.CallbackQuery.Data}
	}
	if u.MyChatMember != nil {
		kind := domain.KindChannel
		if u.MyChatMember.Chat.Type != "channel" {
			kind = domain.KindGroup
		}
		admin := u.MyChatMember.NewChatMember.Status == "administrator" ||
			u.MyChatMember.NewChatMember.Status == "creator"
		out.MyChatMember = &bot.ChatMemberChange{
			ChatID: u.MyChatMember.Chat.ID, Title: u.MyChatMember.Chat.Title,
			Username: u.MyChatMember.Chat.Username, Kind: kind, IsAdmin: admin,
			CanPost:   u.MyChatMember.NewChatMember.CanPost || kind == domain.KindGroup,
			CanDelete: u.MyChatMember.NewChatMember.CanDelete,
			ActorID:   u.MyChatMember.From.ID}
	}
	return out
}
