package payment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/uploader/internal/pay"
)

// Besides the card, an earlier version reads two more places to decide where
// money goes: the wallet addresses and the merchant keys. Both are copied both
// ways, so that after a rollback nobody pays to what the owner replaced.

// secretPrefix marks, in the memory only, a fingerprint of the merchant key
// last written or read; the key itself is never kept there.
const secretPrefix = "secret."

func secretMark(m pay.Method) string { return secretPrefix + string(m) }

func fingerprint(v string) string {
	if v == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(v))
	return hex.EncodeToString(sum[:])
}

// addressKey is the old row holding a wallet method's address.
func addressKey(m pay.Method) (string, bool) {
	switch m {
	case pay.TONWal:
		return KeyTONAddr, true
	case pay.TRONWal:
		return KeyTRONAddr, true
	}
	return "", false
}

// mirrorPayees copies the engine's addresses and merchant keys at start. What
// the engine does not have is left as it is: it was never taken over.
func (s *Service) mirrorPayees(ctx context.Context) error {
	for _, m := range pay.Offered {
		if _, wallet := addressKey(m); wallet {
			x, found, err := s.method(ctx, m)
			if err != nil {
				return err
			}
			if found && x.Values[payments.FieldAddress] != "" {
				if err := s.mirrorMethod(ctx, m); err != nil {
					return err
				}
			}
		}
		if err := s.mirrorSecret(ctx, m, false); err != nil {
			return err
		}
	}
	return nil
}

// mirrorSecret copies a gateway's merchant key to the earlier store. removed
// says the engine's key may just have been removed: only then is a copy the
// earlier version and the engine agreed on deleted.
func (s *Service) mirrorSecret(ctx context.Context, m pay.Method, removed bool) error {
	field, ok := keyField[m]
	if !ok || s.es == nil || !s.c.Box.Available() {
		return nil
	}
	v, err := s.eng.Secret(ctx, string(m), field)
	if err != nil {
		return errOf(err)
	}
	if v == "" {
		was, err := s.remembered(ctx)
		if err != nil || !removed || was[secretMark(m)] == "" {
			return err
		}
		if err := s.es.DeleteGatewaySecret(ctx, string(m)); err != nil {
			return err
		}
	} else if err := s.copyKey(ctx, m, v); err != nil {
		return err
	}
	return s.remember(ctx, map[string]string{secretMark(m): fingerprint(v)})
}

// copyKey writes the key unless the earlier store holds it already.
func (s *Service) copyKey(ctx context.Context, m pay.Method, v string) error {
	set, err := s.es.GatewaySecretsSet(ctx)
	if err != nil {
		return err
	}
	if set[string(m)] {
		if old, err := s.es.GatewaySecret(ctx, s.c.Box, string(m)); err == nil && old == v {
			return nil
		}
	}
	return s.es.PutGatewaySecret(ctx, s.c.Box, string(m), v)
}
