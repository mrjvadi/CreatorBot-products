package store_test

import (
	"context"
	"testing"

	"github.com/mrjvadi/products/guardian/internal/store"
	"github.com/mrjvadi/products/guardian/internal/testdb"
)

// Telegram ids do not fit 32 bits; the id filters must take them.
func TestListFiltersTakeIDsBeyond32Bits(t *testing.T) {
	const user = int64(7_000_000_001)
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	if _, err := s.TouchUser(ctx, user); err != nil {
		t.Fatal(err)
	}
	us, total, err := s.ListUsers(ctx, store.UserFilter{ID: user})
	if err != nil || total != 1 || len(us) != 1 {
		t.Errorf("users: %d of %d, err %v", len(us), total, err)
	}
	if _, _, err := s.ListCodes(ctx, store.CodeFilter{TargetID: 1 << 40}); err != nil {
		t.Errorf("codes: %v", err)
	}
}
