package store

// The sealed credentials of a panel: merged on a change and opened only for a
// driver.

import (
	"context"
	"encoding/json"
	"fmt"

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
	err := s.pool.QueryRow(ctx, `select kind, inbounds, sub_base_url, insecure_tls, config_sealed from panels where id = $1`, id).
		Scan(&p.Kind, &p.Inbounds, &p.SubBaseURL, &p.InsecureTLS, &sealed)
	if err != nil {
		return panel.Config{}, wrap("panel config", err)
	}
	cfg := panel.Config{Kind: p.Kind, Inbounds: p.Inbounds, SubBaseURL: p.SubBaseURL, InsecureTLS: p.InsecureTLS}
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
