package store

// Display lines of a sub: text the customer's app shows in its list, with no
// config behind it.

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/vpn/internal/hostline"
)

// MaxInfoLines bounds the display lines of one sub.
const MaxInfoLines = 10

// InfoLine is one display line of a sub.
type InfoLine struct {
	Text    string `json:"text"`
	Enabled bool   `json:"enabled"`
}

// PlacedInfo is a display line of a resolved sub: it comes after the first
// After panel lines.
type PlacedInfo struct {
	After int
	Text  string
}

// SubInfoError says which line of a sub (from 1) has a text that cannot be
// used. Variable names the server variable in it, when that is why.
type SubInfoError struct {
	Line     int
	Variable string
}

func (e SubInfoError) Error() string {
	return fmt.Sprintf("line %d: the text cannot be used", e.Line)
}

// Unwrap makes it an ErrInvalid.
func (e SubInfoError) Unwrap() error { return ErrInvalid }

// ErrSubInfoMany: more display lines than a sub takes.
var ErrSubInfoMany = fmt.Errorf("%w: too many display lines", ErrInvalid)

// CheckInfo validates the text of a display line.
func CheckInfo(text string, at int) error {
	n := utf8.RuneCountInString(strings.TrimSpace(text))
	if n < 1 || n > 128 || strings.ContainsFunc(text, unicode.IsControl) {
		return SubInfoError{Line: at + 1}
	}
	if v, found := hostline.ServerVariable(text); found {
		return SubInfoError{Line: at + 1, Variable: v}
	}
	return nil
}

func insertInfo(ctx context.Context, tx pgx.Tx, sub int64, sort int, l InfoLine) error {
	_, err := tx.Exec(ctx, `insert into sub_info_lines (sub_id, sort, text, enabled) values ($1, $2, $3, $4)`,
		sub, sort, strings.TrimSpace(l.Text), l.Enabled)
	return err
}
