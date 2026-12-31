package store

import (
	"strings"
	"testing"
)

func TestExportQueryRefusesAnythingOutsideTheAllowList(t *testing.T) {
	for _, tc := range []struct{ table, cols string }{
		{`services"; drop table services; --`, "id"},
		{"api_tokens", "id"},          // a real table, not allow-listed
		{"services", "id, sub_token"}, // a real table, a column not allow-listed
		{"services", `id" from services; --`},
		{"", "id"},
	} {
		if q, err := exportQuery(tc.table, tc.cols); err == nil {
			t.Errorf("%q/%q: built %q, want refusal", tc.table, tc.cols, q)
		}
	}
	// Every allow-listed table builds, with quoted identifiers, and no
	// subscription token material is ever in the export list.
	for table, cols := range backupTables() {
		q, err := exportQuery(table, cols)
		if err != nil {
			t.Fatalf("%s: %v", table, err)
		}
		if !strings.Contains(q, `"`+table+`"`) {
			t.Errorf("%s: table not quoted in %q", table, q)
		}
		for _, secret := range []string{"sub_token", "cert_pin", "config_sealed"} {
			if strings.Contains(cols, secret) {
				t.Errorf("%s exports %s", table, secret)
			}
		}
	}
}
