package code

import (
	"crypto/sha256"
	"fmt"
	"strings"
)

// SharedArchiveSetting is the owner's switch for the shared archive.
const SharedArchiveSetting = "archive.shared.enabled"

// ArchiveSlugPrefix starts the id and slug of every code that came from the
// shared archive, whichever path imported it.
const ArchiveSlugPrefix = "archive_"

// FromSharedArchive reports whether the code belongs to the shared archive.
func (c Code) FromSharedArchive() bool {
	return strings.HasPrefix(string(c.ID), ArchiveSlugPrefix)
}

// ArchiveSlug is the stable slug of one catalog asset in one archive group, so
// a re-sync updates the same code instead of adding another.
func ArchiveSlug(group int64, asset string) Slug {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", group, asset)))
	return Slug(fmt.Sprintf("%s%x", ArchiveSlugPrefix, sum[:12]))
}
