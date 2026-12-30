// Package testdb gives the promo bot's tests a fresh database migrated with
// its real files, and a login in the app role, like production.
package testdb

import (
	"testing"

	"github.com/mrjvadi/products/kit/pgstore/testdb"
	"github.com/mrjvadi/products/promo/migrations"
)

// EnvOwner is a superuser DSN of the test server, e.g.
// postgres://test:test@127.0.0.1:55440/postgres?sslmode=disable
const EnvOwner = "PROMO_TEST_OWNER_DSN"

// DB is one fresh database.
type DB = testdb.DB

// New migrates a fresh database and drops it at cleanup.
func New(t testing.TB) DB {
	t.Helper()
	return testdb.New(t, testdb.Spec{Product: "promo", EnvOwner: EnvOwner, AppRole: "promo_app", FS: migrations.FS})
}
