package store

// The sealed credentials of a panel: merged on a change and opened only for a
// driver.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
)

// mergeSecrets overlays the patch's secrets on the stored ones and reseals.
func (s *Store) mergeSecrets(sealed []byte, in PanelPatch) ([]byte, string, error) {
	cur, err := s.openSecrets(sealed)
	if err != nil {
		return nil, "", err
	}
	for dst, src := range map[*string]*string{&cur.BaseURL: in.BaseURL, &cur.Username: in.Username, &cur.Password: in.Password, &cur.Token: in.Token, &cur.WebBasePath: in.WebBasePath} {
		if src != nil {
			*dst = *src
		}
	}
	out, err := s.sealSecrets(cur)
	return out, hostOf(cur.BaseURL), err
}

func (s *Store) openSecrets(sealed []byte) (Secrets, error) {
	var sec Secrets
	plain, err := s.box.Open(sealed, s.aad("panel"))
	if err != nil {
		return sec, fmt.Errorf("store: open panel secrets: %w", err)
	}
	if err := json.Unmarshal([]byte(plain), &sec); err != nil {
		return sec, fmt.Errorf("store: panel secrets are unreadable: %w", err)
	}
	return sec, nil
}

// PanelConfig opens the sealed credentials into a driver Config. It is the
// only way secrets leave the database; the result must never be logged or sent.
func (s *Store) PanelConfig(ctx context.Context, id int) (panel.Config, error) {
	var p Panel
	var sealed []byte
	err := s.pool.QueryRow(ctx, `select kind, inbounds, sub_base_url, insecure_tls, cert_pin, config_sealed from panels where id = $1`, id).
		Scan(&p.Kind, &p.Inbounds, &p.SubBaseURL, &p.InsecureTLS, &p.CertPin, &sealed)
	if err != nil {
		return panel.Config{}, wrap("panel config", err)
	}
	cfg := panel.Config{Kind: p.Kind, Inbounds: p.Inbounds, SubBaseURL: p.SubBaseURL, InsecureTLS: p.InsecureTLS, CertPin: p.CertPin}
	// Trust on first use: the first self-signed certificate the owner opted
	// into is pinned; every later connection must present the same leaf.
	cfg.OnCertPin = func(fp string) error {
		pinCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return s.SetPanelCertPin(pinCtx, id, fp)
	}
	if sealed == nil {
		return cfg, nil
	}
	sec, err := s.openSecrets(sealed)
	if err != nil {
		return panel.Config{}, err
	}
	cfg.BaseURL, cfg.Username, cfg.Password, cfg.Token = sec.BaseURL, sec.Username, sec.Password, sec.Token
	cfg.WebBasePath = sec.WebBasePath
	return cfg, nil
}

// SetPanelCertPin records the first-use fingerprint; an existing pin is
// never overwritten here (re-acceptance goes through an address change or
// the owner toggling the panel, which clears it).
func (s *Store) SetPanelCertPin(ctx context.Context, id int, fingerprint string) error {
	tag, err := s.pool.Exec(ctx, `update panels set cert_pin = $2 where id = $1 and cert_pin = ''`, id, fingerprint)
	if err != nil {
		return wrap("set panel cert pin", err)
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	// Already pinned (a first-use race) or the panel is gone: only the same
	// fingerprint may pass, anything else refuses the connection.
	var existing string
	if err := s.pool.QueryRow(ctx, `select cert_pin from panels where id = $1`, id).Scan(&existing); err != nil {
		return wrap("set panel cert pin", err)
	}
	if existing != fingerprint {
		return panel.ErrCertPin
	}
	return nil
}

// BackfillPlainHTTP sets the plain_http badge flag for panels stored before
// the flag existed: the scheme lives in the sealed config, so only the
// application can backfill it. Idempotent.
func (s *Store) BackfillPlainHTTP(ctx context.Context) (int, error) {
	rows, err := s.pool.Query(ctx, `select id, config_sealed from panels where not plain_http and config_sealed is not null`)
	if err != nil {
		return 0, wrap("backfill plain http", err)
	}
	defer rows.Close()
	type row struct {
		id     int
		sealed []byte
	}
	var all []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.sealed); err != nil {
			return 0, wrap("backfill plain http", err)
		}
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		return 0, wrap("backfill plain http", err)
	}
	n := 0
	for _, r := range all {
		sec, err := s.openSecrets(r.sealed)
		if err != nil {
			return n, err
		}
		if strings.HasPrefix(strings.ToLower(sec.BaseURL), "http://") {
			if _, err := s.pool.Exec(ctx, `update panels set plain_http = true where id = $1`, r.id); err != nil {
				return n, wrap("backfill plain http", err)
			}
			n++
		}
	}
	return n, nil
}
