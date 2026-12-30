package main

import (
	"context"
	"log/slog"
	"time"

	productv1 "github.com/mrjvadi/platform-contracts/product/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/archive"
	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// ownerNotice sends the sync's one-line notices to the owner as the bot.
type ownerNotice struct {
	c     *tg.Client
	owner int64
}

func (o ownerNotice) Notify(ctx context.Context, text string) error {
	_, err := o.c.SendMessage(ctx, o.owner, text, nil)
	return err
}

// newArchiveSync wires the shared-archive catalog sync: signed catalog over
// NATS, folders and codes in the store, one notice per batch to the owner.
func newArchiveSync(a bot.SharedArchive, st *store.Store, conn *natsx.Conn, client *tg.Client, botID int64, inst productv1.Instance, log *slog.Logger) *archive.Syncer {
	return archive.New(archive.Config{
		Source:   archive.NATSSource{Conn: conn, Key: inst.PlatformKey, Instance: inst.InstanceID, Now: time.Now},
		Store:    st,
		Notifier: ownerNotice{c: client, owner: a.Owner},
		Group:    a.Group, Owner: a.Owner,
		Defaults: st.ApplyNewCodeDefaults,
		InGroup: func(ctx context.Context) (bool, error) {
			m, err := client.GetChatMember(ctx, a.Group, botID)
			if err != nil {
				return false, err
			}
			return archive.MemberOf(m), nil
		},
		Log: log,
	})
}
