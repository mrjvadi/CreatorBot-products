package main

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// seedStorage writes what Lane G's page shows: the storage channel switched
// on, items in each of the states its counts distinguish, and one backup and
// one restore in the history.
//
// The interesting states cannot all be made through the store's own API — an
// item belonging to ANOTHER bot token is exactly what no running bot can
// create — so those rows are written with SQL, the same way the other seeds
// reach past the API when they need a shape the API will not produce.
func seedStorage(ctx context.Context, st *store.Store, exec func(string, ...any) error, owner int64, ids []code.ID, log *slog.Logger) error {
	const chat = -1001234567890
	if err := st.SetStorageChat(ctx, chat); err != nil {
		return fmt.Errorf("storage chat: %w", err)
	}

	// A copy in the channel, for the first two codes' items.
	msg := int64(5000)
	for _, id := range ids[:2] {
		c, err := st.Code(ctx, id)
		if err != nil {
			return err
		}
		for _, it := range c.Items {
			msg++
			if err := st.SetItemStorage(ctx, string(id), it.Position, chat, msg); err != nil {
				return fmt.Errorf("item storage: %w", err)
			}
		}
	}

	// One item from another token WITH a copy (delivered by copyMessage), one
	// WITHOUT (undeliverable: the page must say so), and one whose copy sits
	// in a different chat (never copied from).
	if err := exec(`update code_items set token_fingerprint = 'otherbottoken123' where code_id = $1 and position = 0`, string(ids[2])); err != nil {
		return fmt.Errorf("foreign item: %w", err)
	}
	if err := exec(`update code_items set token_fingerprint = 'otherbottoken123', storage_chat_id = $2, storage_message_id = 6001
	                 where code_id = $1 and position = 0`, string(ids[3]), chat); err != nil {
		return fmt.Errorf("foreign copied item: %w", err)
	}
	if err := exec(`update code_items set storage_chat_id = -1009999999999, storage_message_id = 7001
	                 where code_id = $1 and position = 0`, string(ids[4])); err != nil {
		return fmt.Errorf("other-chat item: %w", err)
	}

	// History: one backup taken from the panel, one restore applied from the
	// bot with a file from another token (so the page shows both sources and
	// the "another token" case).
	if err := exec(`insert into backup_runs (source, codes, items, bytes, created_by, created_at)
	                 values ('panel', 16, 24, 48213, $1, now() - interval '2 days')`, owner); err != nil {
		return fmt.Errorf("backup run: %w", err)
	}
	if err := exec(`insert into restore_runs (taken_from_instance, token_match, policy, source, codes_created,
	                 codes_skipped, codes_overwritten, items_stale, items_via_storage, created_by, created_at)
	                 values ('inst_old', false, 'skip', 'bot', 3, 1, 0, 2, 4, $1, now() - interval '1 day')`, owner); err != nil {
		return fmt.Errorf("restore run: %w", err)
	}

	log.Info("seeded storage", "chat", chat)
	return nil
}
