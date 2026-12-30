package store

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/vpn/internal/panel"
)

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// SyncConfigs records what a panel lists now. A new one arrives switched off;
// one that vanished is marked, not deleted.
func (s *Store) SyncConfigs(ctx context.Context, panelID int, inv panel.Inventory, now time.Time) error {
	return s.inTx(ctx, "sync configs", func(tx pgx.Tx) error {
		var kind string
		if err := tx.QueryRow(ctx, `select kind from panels where id = $1 for update`, panelID).Scan(&kind); err != nil {
			return err
		}
		if kind == panel.KindMarzban {
			if err := expandProtocols(ctx, tx, panelID, inv.Configs); err != nil {
				return err
			}
		}
		refs := []string{}
		for _, c := range inv.Configs {
			if c.Ref == "" || len(c.Ref) > 256 {
				continue
			}
			refs = append(refs, c.Ref)
			if err := upsertConfig(ctx, tx, panelID, c, now); err != nil {
				return err
			}
		}
		// An empty list is more likely a bad answer than a panel with nothing:
		// it must not switch the whole shop off.
		if _, err := tx.Exec(ctx, `update configs set missing_since = coalesce(missing_since, $3)
			where panel_id = $1 and not (remote_ref = any($2)) and cardinality($2::text[]) > 0`, panelID, refs, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update panels set multi_inbound = $2, configs_synced_at = $3 where id = $1`, panelID, inv.Multi, now); err != nil {
			return err
		}
		return mirrorPanel(ctx, tx, panelID)
	})
}

func upsertConfig(ctx context.Context, tx pgx.Tx, panelID int, c panel.ConfigInfo, now time.Time) error {
	port := c.Port
	if port < 0 || port > 65535 {
		port = 0
	}
	inbounds := c.Inbounds
	if inbounds == nil || len(inbounds) > 100 {
		inbounds = []panel.Inbound{}
	}
	_, err := tx.Exec(ctx, `insert into configs (panel_id, remote_ref, title, detail, protocol, network, security, port, seen_at, inbounds)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) on conflict (instance_id, panel_id, remote_ref) do update
		set title = $3, detail = $4, protocol = $5, network = $6, security = $7, port = $8, seen_at = $9, missing_since = null,
		inbounds = $10`,
		panelID, c.Ref, cut(c.Title, 128), cut(c.Detail, 512), cut(c.Protocol, 32), cut(c.Network, 32), cut(c.Security, 32), port, now, inbounds)
	return err
}

// expandProtocols turns a Marzban "every inbound of a protocol" config into one
// per inbound, each with the same switch, locations, categories and services.
func expandProtocols(ctx context.Context, tx pgx.Tx, panelID int, listed []panel.ConfigInfo) error {
	bare, err := queryConfigs(ctx, tx, `where c.panel_id = $1 and position('/' in c.remote_ref) = 0`, panelID)
	if err != nil {
		return err
	}
	for _, old := range bare {
		var tags []string
		for _, c := range listed {
			if strings.HasPrefix(c.Ref, old.Ref+"/") && len(c.Ref) <= 256 {
				tags = append(tags, c.Ref)
			}
		}
		if len(tags) == 0 {
			continue
		}
		if err := splitConfig(ctx, tx, old, tags); err != nil {
			return err
		}
	}
	return nil
}

func splitConfig(ctx context.Context, tx pgx.Tx, old Config, refs []string) error {
	for _, ref := range refs {
		var id int
		err := tx.QueryRow(ctx, `insert into configs (panel_id, remote_ref, enabled) values ($1,$2,$3)
			on conflict (instance_id, panel_id, remote_ref) do update set enabled = $3 returning id`, old.PanelID, ref, old.Enabled).Scan(&id)
		if err != nil {
			return err
		}
		for _, q := range []string{
			`insert into config_locations (config_id, location_id) select $2, location_id from config_locations where config_id = $1 on conflict do nothing`,
			`insert into config_categories (config_id, category_id) select $2, category_id from config_categories where config_id = $1 on conflict do nothing`,
			`insert into service_configs (service_id, config_id) select service_id, $2 from service_configs where config_id = $1 on conflict do nothing`,
		} {
			if _, err := tx.Exec(ctx, q, old.ID, id); err != nil {
				return err
			}
		}
	}
	_, err := tx.Exec(ctx, `delete from configs where id = $1`, old.ID)
	return err
}
