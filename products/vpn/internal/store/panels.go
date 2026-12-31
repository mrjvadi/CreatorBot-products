package store

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/vpn/internal/linkaddr"
	"github.com/mrjvadi/products/vpn/internal/panel"
)

// Health states of a panel. Only Healthy is sold from (V1).
const (
	HealthUnknown   = "unknown"
	HealthHealthy   = "healthy"
	HealthUnhealthy = "unhealthy"
)

// Panel is what the API and the bot may know about a panel. It has no secret
// field at all: addresses with credentials live sealed and are opened only by
// PanelConfig.
type Panel struct {
	ID              int
	Name, Kind      string
	Host            string
	Inbounds        []string
	SubBaseURL      string
	InsecureTLS     bool
	CertPin         string // pinned self-signed leaf fingerprint, "" until first use
	PlainHTTP       bool   // panel address is http: permanent insecure badge
	Enabled         bool
	Health          string
	HealthError     string
	HealthCheckedAt *time.Time
	FailStreak      int
	NextCheckAt     *time.Time
	CreatedAt       time.Time
	// NoLinks: the last health check found no address to make subscription
	// links from, so a sale from this panel may carry none.
	NoLinks bool
	// LinkHost replaces LinkFrom (empty: the panel's own host) in the links
	// shown to customers; empty LinkHost leaves links alone.
	LinkHost, LinkFrom string
	// MultiInbound: one account can join several of the panel's configs.
	MultiInbound    bool
	ConfigsSyncedAt *time.Time
}

// LinkRules is how this panel's links are shown to customers.
func (p Panel) LinkRules() linkaddr.Rules {
	return linkaddr.New(p.LinkHost, p.LinkFrom, p.Host, p.SubBaseURL)
}

// Secrets is the sealed part of a panel's configuration.
type Secrets struct {
	BaseURL  string `json:"base_url"`
	Username string `json:"username"`
	Password string `json:"password"`
	Token    string `json:"token"`
	// WebBasePath is the panel's secret web path, apart from the host (3x-ui).
	WebBasePath string `json:"web_base_path,omitempty"`
}

// PanelInput creates a panel. Manual panels have no Secrets.
type PanelInput struct {
	Name, Kind string
	Secrets    Secrets
	// Inbounds, when given, become enabled configs at once (an import); a
	// panel added without them is read from the panel and starts switched off.
	Inbounds    []string
	SubBaseURL  string
	InsecureTLS bool
	Enabled     bool
	// LinkHost and LinkFrom: see Panel.
	LinkHost, LinkFrom string
}

// PanelPatch replaces the editable fields; a nil secret pointer keeps what is
// stored, a non-nil one replaces just that value.
type PanelPatch struct {
	Name                               string
	SubBaseURL                         string
	InsecureTLS                        bool
	Enabled                            bool
	BaseURL, Username, Password, Token *string
	WebBasePath                        *string
	// nil keeps what is stored.
	LinkHost, LinkFrom *string
}

// HasSecrets reports whether the patch changes any secret.
func (p PanelPatch) HasSecrets() bool {
	return p.BaseURL != nil || p.Username != nil || p.Password != nil || p.Token != nil || p.WebBasePath != nil
}

const panelCols = `id, name, kind, host, inbounds, sub_base_url, insecure_tls, cert_pin, enabled, health, health_error,
	health_checked_at, fail_streak, next_check_at, created_at, link_host, link_from, no_links, multi_inbound, configs_synced_at, plain_http`

func scanPanel(r pgx.Row) (Panel, error) {
	var p Panel
	err := r.Scan(&p.ID, &p.Name, &p.Kind, &p.Host, &p.Inbounds, &p.SubBaseURL, &p.InsecureTLS, &p.CertPin, &p.Enabled,
		&p.Health, &p.HealthError, &p.HealthCheckedAt, &p.FailStreak, &p.NextCheckAt, &p.CreatedAt, &p.LinkHost, &p.LinkFrom, &p.NoLinks, &p.MultiInbound, &p.ConfigsSyncedAt, &p.PlainHTTP)
	if p.Inbounds == nil {
		p.Inbounds = []string{}
	}
	return p, err
}

func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		return u.Host
	}
	return ""
}

func (s *Store) sealSecrets(sec Secrets) ([]byte, error) {
	raw, err := json.Marshal(sec)
	if err != nil {
		return nil, err
	}
	return s.box.Seal(string(raw), s.aad("panel"))
}

// aad binds a sealed value to this instance and its purpose, so a row copied
// to another instance or column does not open.
func (s *Store) aad(purpose string) string { return "vpn:" + s.instance + ":" + purpose }

// CreatePanel stores a panel. A remote kind needs a sealing key; without one
// the write is refused and nothing is stored in clear.
func (s *Store) CreatePanel(ctx context.Context, in PanelInput) (Panel, error) {
	var sealed []byte
	host := ""
	plain := false
	if in.Kind != panel.KindManual {
		plain = strings.HasPrefix(strings.ToLower(in.Secrets.BaseURL), "http://")
		var err error
		if sealed, err = s.sealSecrets(in.Secrets); err != nil {
			return Panel{}, fmt.Errorf("store: seal panel secrets: %w", err)
		}
		host = hostOf(in.Secrets.BaseURL)
	}
	var p Panel
	err := s.inTx(ctx, "create panel", func(tx pgx.Tx) error {
		var err error
		p, err = scanPanel(tx.QueryRow(ctx, `insert into panels (name, kind, host, config_sealed, inbounds, sub_base_url,
			insecure_tls, enabled, link_host, link_from, configs_adopted, plain_http)
			values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,true,$11) returning `+panelCols,
			in.Name, in.Kind, host, sealed, nonNil(in.Inbounds), in.SubBaseURL, in.InsecureTLS, in.Enabled, in.LinkHost, in.LinkFrom, plain))
		if err != nil {
			return err
		}
		return addConfigs(ctx, tx, p.ID, initialRefs(in.Kind, in.Inbounds))
	})
	return p, err
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// Panel returns one panel or ErrNotFound.
func (s *Store) Panel(ctx context.Context, id int) (Panel, error) {
	p, err := scanPanel(s.pool.QueryRow(ctx, `select `+panelCols+` from panels where id = $1`, id))
	return p, wrap("panel", err)
}

// Panels lists them in creation order.
func (s *Store) Panels(ctx context.Context) ([]Panel, error) {
	return s.queryPanels(ctx, "panels", `select `+panelCols+` from panels order by id`)
}

func (s *Store) queryPanels(ctx context.Context, op, q string, args ...any) ([]Panel, error) {
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, wrap(op, err)
	}
	defer rows.Close()
	out := []Panel{}
	for rows.Next() {
		p, err := scanPanel(rows)
		if err != nil {
			return nil, wrap(op, err)
		}
		out = append(out, p)
	}
	return out, wrap(op, rows.Err())
}

// UpdatePanel applies a patch. Changed credentials reset the health to
// unknown: the panel is not sold from until it is checked again with them.
func (s *Store) UpdatePanel(ctx context.Context, id int, in PanelPatch) (Panel, error) {
	var out Panel
	err := s.inTx(ctx, "update panel", func(tx pgx.Tx) error {
		var kind string
		var sealed []byte
		err := tx.QueryRow(ctx, `select kind, config_sealed from panels where id = $1 for update`, id).Scan(&kind, &sealed)
		if err != nil {
			return err
		}
		host := ""
		if in.HasSecrets() {
			if kind == panel.KindManual {
				return fmt.Errorf("%w: a manual panel has no credentials", ErrInvalid)
			}
			if sealed, host, err = s.mergeSecrets(sealed, in); err != nil {
				return err
			}
		}
		out, err = scanPanel(tx.QueryRow(ctx, `update panels set name=$2, sub_base_url=$3, insecure_tls=$4, enabled=$5,
			config_sealed = coalesce($6, config_sealed), host = coalesce(nullif($7, ''), host),
			health = case when $8 then 'unknown' else health end,
			next_check_at = case when $8 then null else next_check_at end,
			configs_synced_at = case when $8 then null else configs_synced_at end, updated_at = now(),
			link_host = coalesce($9, link_host), link_from = coalesce($10, link_from),
			cert_pin = case when $11 or insecure_tls <> $4 then '' else cert_pin end, plain_http = case when $11 then $12 else plain_http end
			where id = $1 returning `+panelCols,
			id, in.Name, in.SubBaseURL, in.InsecureTLS, in.Enabled, nilIfEmpty(sealed), host, in.HasSecrets(),
			in.LinkHost, in.LinkFrom, in.BaseURL != nil, in.BaseURL != nil && strings.HasPrefix(strings.ToLower(*in.BaseURL), "http://")))
		return err
	})
	return out, err
}

func nilIfEmpty(b []byte) []byte {
	if len(b) == 0 {
		return nil
	}
	return b
}

// DeletePanel removes a panel nobody uses; services, stock or a config that is
// in a location make it ErrConflict.
func (s *Store) DeletePanel(ctx context.Context, id int) error {
	return s.inTx(ctx, "delete panel", func(tx pgx.Tx) error {
		var assigned bool
		err := tx.QueryRow(ctx, `select exists (select 1 from configs c join config_locations l
			on l.instance_id = c.instance_id and l.config_id = c.id where c.panel_id = $1)`, id).Scan(&assigned)
		if err != nil {
			return err
		}
		if assigned {
			return fmt.Errorf("%w: its configs are in a location", ErrConflict)
		}
		var inSub bool
		err = tx.QueryRow(ctx, `select exists (select 1 from configs c join sub_items i
			on i.instance_id = c.instance_id and i.config_id = c.id where c.panel_id = $1)`, id).Scan(&inSub)
		if err != nil {
			return err
		}
		if inSub {
			return fmt.Errorf("%w: its configs are in a sub", ErrConflict)
		}
		if _, err := tx.Exec(ctx, `delete from location_panels where panel_id = $1`, id); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `delete from panels where id = $1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return nil
	})
}

// SetNoLinks records whether a panel would sell without subscription links.
func (s *Store) SetNoLinks(ctx context.Context, id int, noLinks bool) error {
	_, err := s.pool.Exec(ctx, `update panels set no_links = $2 where id = $1 and no_links <> $2`, id, noLinks)
	return wrap("set no links", err)
}
