package main

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/run"
	"github.com/mrjvadi/products/kit/stars"
	"github.com/mrjvadi/products/kit/tgfiles"
)

// telegram is the Bot API as the bot uses it: the SDK client, plus the
// uploads (the QR image) and the Stars invoice, which the SDK does not have.
type telegram struct {
	*tg.Client
	files *tgfiles.Client
	stars *stars.API
}

// SendBackup uploads the encrypted backup file to the owner's chat.
func (t telegram) SendBackup(ctx context.Context, chat int64, name string, data []byte, caption string) error {
	_, err := t.files.SendDocument(ctx, chat, name, data, caption)
	return err
}

func (t telegram) SendPhoto(ctx context.Context, chat int64, name string, data []byte, caption string, kb *tg.InlineKeyboardMarkup) (tg.Message, error) {
	return t.files.SendPhoto(ctx, chat, name, data, caption, kb)
}

func (t telegram) SendInvoice(ctx context.Context, chat int64, title, description, payload string, amount int64) error {
	return t.stars.SendInvoice(ctx, chat, title, description, payload, amount)
}

// dialTelegram builds the client with the Stars sniffer in its transport (it
// sees the two payment updates the SDK does not decode) and checks the token.
func dialTelegram(ctx context.Context, token string) (telegram, *stars.Sniffer, tg.User, error) {
	base, err := run.ParseAPIBase(os.Getenv(run.EnvTelegramAPIBase))
	if err != nil {
		return telegram{}, nil, tg.User{}, err
	}
	sniffer := &stars.Sniffer{}
	opts := []tg.Option{tg.WithHTTPClient(&http.Client{Timeout: 70 * time.Second, Transport: sniffer})}
	if base != "" {
		opts = append(opts, tg.WithBase(base))
	}
	c, err := tg.New(token, opts...)
	if err != nil {
		return telegram{}, nil, tg.User{}, err
	}
	me, err := run.Handshake(ctx, c)
	if err != nil {
		return telegram{}, nil, tg.User{}, err
	}
	return telegram{Client: c, files: tgfiles.New(token, base, nil), stars: stars.NewAPI(token, base, nil)}, sniffer, me, nil
}
