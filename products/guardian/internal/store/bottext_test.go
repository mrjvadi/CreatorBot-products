package store_test

import (
	"testing"

	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/guardian/internal/testdb"
)

func TestTheTextTablesMatchTheKit(t *testing.T) {
	bottext.AssertSchema(t, open(t, testdb.New(t), "inst_A").Pool())
}
