package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/mrjvadi/products/kit/secretbox"
)

// The renter's gateway credentials (0013). Encryption and decryption happen
// HERE and nowhere else, with the host's key (secretbox). Without a key a
// write is refused; there is no plaintext fallback. Nothing in this file
// returns a secret to any caller except GatewaySecret, whose only user is the
// gateway client that needs it, and no error or log line carries a value.

// ErrNoKey is returned when a secret is written (or read) on a host that has
// no UPLOADER_ENCRYPTION_KEY.
var ErrNoKey = fmt.Errorf("the host has no encryption key configured: %w", secretbox.ErrNoKey)

func (s *Store) secretAAD(method string) string { return s.instance + "|" + method }

// PutGatewaySecret encrypts and stores a merchant id/key for a gateway.
func (s *Store) PutGatewaySecret(ctx context.Context, box *secretbox.Box, method, value string) (rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "payments.gateway_key", method, "")
		}
	}()
	if method != "zarinpal" && method != "zibal" {
		return fmt.Errorf("unknown gateway: %w", ErrInvalid)
	}
	if value == "" || len(value) > 200 {
		return fmt.Errorf("the merchant key must be 1-200 characters: %w", ErrInvalid)
	}
	if !box.Available() {
		return ErrNoKey
	}
	ct, err := box.Seal(value, s.secretAAD(method))
	if err != nil {
		return ErrNoKey
	}
	_, err = s.pool.Exec(ctx, `
		insert into gateway_secrets (method, ciphertext) values ($1, $2)
		on conflict (instance_id, method) do update set ciphertext = excluded.ciphertext, updated_at = now()`, method, ct)
	return wrap("store gateway secret", err)
}

// GatewaySecret decrypts a stored merchant key; ErrNotFound when none is set.
func (s *Store) GatewaySecret(ctx context.Context, box *secretbox.Box, method string) (string, error) {
	var ct []byte
	if err := s.pool.QueryRow(ctx, `select ciphertext from gateway_secrets where method = $1`, method).Scan(&ct); err != nil {
		return "", wrap("read gateway secret", err)
	}
	v, err := box.Open(ct, s.secretAAD(method))
	if err != nil {
		if errors.Is(err, secretbox.ErrNoKey) {
			return "", ErrNoKey
		}
		return "", fmt.Errorf("store: gateway secret cannot be opened: %w", ErrInvalid)
	}
	return v, nil
}

// GatewaySecretsSet reports which gateways have a secret stored, never the
// value: what the panel shows as "set / not set".
func (s *Store) GatewaySecretsSet(ctx context.Context) (map[string]bool, error) {
	rows, err := s.pool.Query(ctx, `select method from gateway_secrets`)
	if err != nil {
		return nil, wrap("list gateway secrets", err)
	}
	defer rows.Close()
	out := map[string]bool{"zarinpal": false, "zibal": false}
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			return nil, wrap("list gateway secrets", err)
		}
		out[m] = true
	}
	return out, wrap("list gateway secrets", rows.Err())
}

// DeleteGatewaySecret removes a stored secret.
func (s *Store) DeleteGatewaySecret(ctx context.Context, method string) (rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "payments.gateway_key_remove", method, "")
		}
	}()
	_, err := s.pool.Exec(ctx, `delete from gateway_secrets where method = $1`, method)
	return wrap("delete gateway secret", err)
}
