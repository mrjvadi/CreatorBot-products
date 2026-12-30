package main

import (
	"context"
	"os"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/forcejoin"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/run"
	"github.com/mrjvadi/products/vpn/internal/bot"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/legs"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// talk is what startBot hands the admin API.
type talk struct {
	chat     *bot.Bot
	sell     *sales.Sales
	voice    *bot.Notifier
	client   telegram
	me       tg.User
	words    *botcopy.Copy
	switches *features.Service
	locks    *forcejoin.Store
	speech   *kitlang.Bot
	keeper   *legs.Keeper
}

// speak is the bot's languages and its wording. BOT_LANG is the first language
// only; a language changed from the panel calls refresh.
func speak(p *run.Process, st *store.Store, sw *features.Service, me tg.User, refresh func()) (*kitlang.Bot, *botcopy.Copy, error) {
	speech, err := botcopy.NewLang(p.Ctx, st, kitlang.BotOptions{Log: p.Log, Env: os.Getenv("BOT_LANG"),
		Changed: func(context.Context) { go refresh() }})
	if err != nil {
		return nil, nil, err
	}
	words, err := botcopy.New(st, botcopy.Options{Log: p.Log, BotName: me.FirstName, Lang: speech,
		LangOf: speech.LangOf(kitlang.PGUsers{Pool: st.Pool()}, sw.On)})
	return speech, words, err
}
