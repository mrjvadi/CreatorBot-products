package store

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
	"strconv"
	"time"

	"github.com/mrjvadi/products/uploader/internal/code"
)

// Delivery settings (Lane B): how files are rendered when delivered. They are
// plain rows of the settings table, but read and written as one validated
// unit so the bot's commands and the panel's page cannot drift apart.

// Setting keys. The names are the contract with PARITY.md section 4.1.
const (
	SettingSignature             = "signature"
	SettingSignatureOn           = "signature_on"
	SettingRemoveLinks           = "remove_links"
	SettingDefaultProtect        = "defaults.protect"
	SettingDefaultAutoDel        = "defaults.autodel_min"
	SettingDefaultAutoDelSeconds = "defaults.autodel_sec"
	SettingWarnText              = "warn.text"
	SettingWarnOff               = "warn.off"
	SettingWarnKeep              = "warn.keep"
)

var deliveryKeys = []string{
	SettingSignature, SettingSignatureOn, SettingRemoveLinks, SettingDefaultProtect,
	SettingDefaultAutoDel, SettingDefaultAutoDelSeconds, SettingWarnText, SettingWarnOff, SettingWarnKeep,
}

func flag(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

func isOn(v string) bool { return v == "1" || v == "true" }

// DeliverySettings reads the instance's delivery settings in one query. An unset delay defaults to 30 seconds.
func (s *Store) DeliverySettings(ctx context.Context) (code.DeliverySettings, error) {
	rows, err := s.pool.Query(ctx, `select key, value, updated_at from settings where key = any($1)`, deliveryKeys)
	if err != nil {
		return code.DeliverySettings{}, wrap("read delivery settings", err)
	}
	defer rows.Close()
	var out code.DeliverySettings
	legacy, seconds := -1, -1
	var legacyUpdated, secondsUpdated time.Time
	for rows.Next() {
		var k, v string
		var updated time.Time
		if err := rows.Scan(&k, &v, &updated); err != nil {
			return code.DeliverySettings{}, wrap("read delivery settings", err)
		}
		switch k {
		case SettingSignature:
			out.Signature = v
		case SettingSignatureOn:
			out.SignatureOn = isOn(v)
		case SettingRemoveLinks:
			out.RemoveLinks = isOn(v)
		case SettingDefaultProtect:
			out.DefaultProtect = isOn(v)
		case SettingDefaultAutoDel:
			legacyUpdated = updated
			legacy = parseStoredDelay(v, code.MaxAutoDeleteSeconds/60)
		case SettingDefaultAutoDelSeconds:
			secondsUpdated = updated
			seconds = parseStoredDelay(v, code.MaxAutoDeleteSeconds)
		case SettingWarnText:
			out.WarnText = v
		case SettingWarnOff:
			out.WarnOff = isOn(v)
		case SettingWarnKeep:
			out.WarnKeep = isOn(v)
		}
	}
	out.DefaultAutoDeleteSeconds = code.DefaultAutoDeleteSeconds
	if legacy >= 0 {
		out.DefaultAutoDeleteSeconds = legacy * 60
	}
	if seconds >= 0 && (legacy < 0 || (legacy == (seconds+59)/60 && !legacyUpdated.After(secondsUpdated))) {
		out.DefaultAutoDeleteSeconds = seconds
	}
	return out, wrap("read delivery settings", rows.Err())
}

func parseStoredDelay(value string, max int) int {
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 || n > max {
		return -1
	}
	return n
}

// SaveDeliverySettings writes both units atomically. The minute value rounds
// up so a rollback keeps positive delays enabled.
func (s *Store) SaveDeliverySettings(ctx context.Context, v code.DeliverySettings) (rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "delivery.settings", "", "")
		}
	}()
	if err := v.Validate(); err != nil {
		return fmt.Errorf("%s: %w", err, ErrInvalid)
	}
	vals := map[string]string{
		SettingSignature:             v.Signature,
		SettingSignatureOn:           flag(v.SignatureOn),
		SettingRemoveLinks:           flag(v.RemoveLinks),
		SettingDefaultProtect:        flag(v.DefaultProtect),
		SettingDefaultAutoDel:        strconv.Itoa((v.DefaultAutoDeleteSeconds + 59) / 60),
		SettingDefaultAutoDelSeconds: strconv.Itoa(v.DefaultAutoDeleteSeconds),
		SettingWarnText:              v.WarnText,
		SettingWarnOff:               flag(v.WarnOff),
		SettingWarnKeep:              flag(v.WarnKeep),
	}
	return s.inTx(ctx, "save delivery settings", func(tx pgx.Tx) error {
		for _, k := range deliveryKeys {
			if err := writeSetting(ctx, tx, k, vals[k]); err != nil {
				return err
			}
		}
		return nil
	})
}

// ApplyNewCodeDefaults gives a code that is about to be created the instance's
// defaults (forward lock, auto-delete). Every path that creates a code calls
// it once, before SaveCode: the /newcode command and the panel's create route.
// A settings read that fails leaves the code as given; defaults are a
// convenience, and a failed one must not stop an admin creating a code.
func (s *Store) ApplyNewCodeDefaults(ctx context.Context, c code.Code) code.Code {
	set, err := s.DeliverySettings(ctx)
	if err != nil {
		return c
	}
	return set.ApplyDefaults(c)
}
