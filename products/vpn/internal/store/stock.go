package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/manual"
)

// MaxStockImport bounds one paste; MaxConfigLen bounds one config.
const (
	MaxStockImport = 500
	MaxConfigLen   = 8192
)

// StockCounts is what a manual panel holds.
type StockCounts struct{ Free, Held, Retired int }

// ImportResult says what a paste did.
type ImportResult struct{ Added, Duplicates, Skipped int }

func configHash(config string) string {
	sum := sha256.Sum256([]byte(config))
	return hex.EncodeToString(sum[:])
}

// ImportStock adds ready configs to a manual panel's stock. Blank lines and
// configs already in the stock (held, free or retired) are skipped, so pasting
// the same list twice never sells one config twice.
func (s *Store) ImportStock(ctx context.Context, panelID int, configs []string) (ImportResult, error) {
	var res ImportResult
	if len(configs) > MaxStockImport {
		return res, fmt.Errorf("%w: more than %d configs at once", ErrInvalid, MaxStockImport)
	}
	err := s.inTx(ctx, "import stock", func(tx pgx.Tx) error {
		var kind string
		if err := tx.QueryRow(ctx, `select kind from panels where id = $1`, panelID).Scan(&kind); err != nil {
			return err
		}
		if kind != panel.KindManual {
			return fmt.Errorf("%w: only a manual panel has stock", ErrInvalid)
		}
		for _, raw := range configs {
			cfg := strings.TrimSpace(raw)
			if cfg == "" {
				res.Skipped++
				continue
			}
			if len(cfg) > MaxConfigLen {
				return fmt.Errorf("%w: a config is longer than %d bytes", ErrInvalid, MaxConfigLen)
			}
			sealed, err := s.box.Seal(cfg, s.aad("stock"))
			if err != nil {
				return fmt.Errorf("store: seal stock config: %w", err)
			}
			tag, err := tx.Exec(ctx, `insert into stock_items (panel_id, config_sealed, config_hash) values ($1,$2,$3)
				on conflict (instance_id, panel_id, config_hash) do nothing`, panelID, sealed, configHash(cfg))
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				res.Duplicates++
			} else {
				res.Added++
			}
		}
		return nil
	})
	return res, err
}

// StockCounts counts a panel's stock.
func (s *Store) StockCounts(ctx context.Context, panelID int) (StockCounts, error) {
	var c StockCounts
	err := s.pool.QueryRow(ctx, `select
		count(*) filter (where holder_username is null and retired_at is null),
		count(*) filter (where holder_username is not null and retired_at is null),
		count(*) filter (where retired_at is not null)
		from stock_items where panel_id = $1`, panelID).Scan(&c.Free, &c.Held, &c.Retired)
	return c, wrap("stock counts", err)
}

// Stock is a manual panel's stock on Postgres: it implements manual.Stock.
func (s *Store) Stock(panelID int) *PanelStock { return &PanelStock{s: s, panel: panelID} }

// PanelStock is one manual panel's stock.
type PanelStock struct {
	s     *Store
	panel int
}

var _ manual.Stock = (*PanelStock)(nil)

// Claim gives username one free config. SELECT … FOR UPDATE SKIP LOCKED means
// two concurrent buyers never wait for or receive the same row; a config is
// sold once (V2/V8 stock side).
func (k *PanelStock) Claim(ctx context.Context, username string) (string, error) {
	var config string
	err := k.s.inTx(ctx, "claim stock", func(tx pgx.Tx) error {
		var id int64
		var sealed []byte
		err := tx.QueryRow(ctx, `select id, config_sealed from stock_items
			where panel_id = $1 and holder_username is null and retired_at is null
			order by id for update skip locked limit 1`, k.panel).Scan(&id, &sealed)
		if errors.Is(err, pgx.ErrNoRows) {
			return panel.ErrOutOfStock
		}
		if err != nil {
			return err
		}
		if config, err = k.s.box.Open(sealed, k.s.aad("stock")); err != nil {
			return fmt.Errorf("store: open stock config: %w", err)
		}
		_, err = tx.Exec(ctx, `update stock_items set holder_username = $2, claimed_at = now() where id = $1`, id, username)
		return err
	})
	if errors.Is(err, ErrConflict) { // stock_one_holder: this username already holds one
		return "", fmt.Errorf("claim stock for %s: %w", username, panel.ErrExists)
	}
	return config, err
}

// Holding returns the config username holds, or panel.ErrNotFound.
func (k *PanelStock) Holding(ctx context.Context, username string) (string, error) {
	var sealed []byte
	err := k.s.pool.QueryRow(ctx, `select config_sealed from stock_items
		where panel_id = $1 and holder_username = $2 and retired_at is null`, k.panel, username).Scan(&sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", panel.ErrNotFound
	}
	if err != nil {
		return "", wrap("stock holding", err)
	}
	return k.open(sealed)
}

func (k *PanelStock) open(sealed []byte) (string, error) {
	config, err := k.s.box.Open(sealed, k.s.aad("stock"))
	if err != nil {
		return "", fmt.Errorf("store: open stock config: %w", err)
	}
	return config, nil
}

// Release retires username's config: it is never handed out again.
func (k *PanelStock) Release(ctx context.Context, username string) error {
	tag, err := k.s.pool.Exec(ctx, `update stock_items set retired_at = now()
		where panel_id = $1 and holder_username = $2 and retired_at is null`, k.panel, username)
	if err != nil {
		return wrap("release stock", err)
	}
	if tag.RowsAffected() == 0 {
		return panel.ErrNotFound
	}
	return nil
}

// Free counts the configs nobody holds.
func (k *PanelStock) Free(ctx context.Context) (int, error) {
	c, err := k.s.StockCounts(ctx, k.panel)
	return c.Free, err
}

// Held counts the configs somebody holds.
func (k *PanelStock) Held(ctx context.Context) (int, error) {
	c, err := k.s.StockCounts(ctx, k.panel)
	return c.Held, err
}

// List returns every held config with its holder.
func (k *PanelStock) List(ctx context.Context) ([]manual.Held, error) {
	rows, err := k.s.pool.Query(ctx, `select holder_username, config_sealed from stock_items
		where panel_id = $1 and holder_username is not null and retired_at is null order by holder_username`, k.panel)
	if err != nil {
		return nil, wrap("stock list", err)
	}
	defer rows.Close()
	out := []manual.Held{}
	for rows.Next() {
		var h manual.Held
		var sealed []byte
		if err := rows.Scan(&h.Username, &sealed); err != nil {
			return nil, wrap("stock list", err)
		}
		if h.Config, err = k.open(sealed); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, wrap("stock list", rows.Err())
}
