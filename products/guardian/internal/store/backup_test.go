package store_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The guardian has no export of its own: its data, the report tables included,
// is kept by the platform's backup, which dumps the whole database. This fails
// if the database leaves the list or the dump starts choosing tables.
func TestThePlatformBackupDumpsTheWholeDatabase(t *testing.T) {
	// backup.sh lives in the platform (CreatorBot) repo, not this one; point
	// PLATFORM_BACKUP_SH at it to run this check. Without it there is nothing
	// here to verify, so skip loudly instead of failing on a missing sibling.
	path := os.Getenv("PLATFORM_BACKUP_SH")
	if path == "" {
		path = "../../../../devstack/deploy-prod/backup.sh"
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("platform backup script not available (%s): set PLATFORM_BACKUP_SH", path)
	}
	list := regexp.MustCompile(`(?m)^DBS="([^"]*)"`).FindStringSubmatch(string(raw))
	if list == nil || !strings.Contains(" "+list[1]+" ", " guardian ") {
		t.Fatal("the guardian database is not backed up", list)
	}
	dump := regexp.MustCompile(`(?m)^.* pg_dump -U .*$`).FindString(string(raw))
	if dump == "" || regexp.MustCompile(`\s(-t|-T|-n|-N|-a|-s|--(exclude|table|data-only|schema))`).MatchString(dump) {
		t.Fatal("the dump must take the whole database:", dump)
	}
}
