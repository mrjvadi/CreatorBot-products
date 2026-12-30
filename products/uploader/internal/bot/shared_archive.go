package bot

import (
	"context"

	"github.com/mrjvadi/products/uploader/internal/code"
)

// SharedArchive is the host's configuration of the platform archive: the group
// whose messages are copied, and the owner who is told about new files.
type SharedArchive struct {
	Group int64
	Owner int64
}

// Configured reports whether the host gave this bot an archive group.
func (a SharedArchive) Configured() bool {
	return a.Group < 0 && a.Owner > 0
}

// sharedArchiveEnabled is true only while the host configured the archive and
// the owner switched it on. Every path that hands an archive code to a user
// asks this, so switching it off closes them all.
func (b *Bot) sharedArchiveEnabled(ctx context.Context) bool {
	if !b.archive.Configured() {
		return false
	}
	value, err := b.store.Setting(ctx, code.SharedArchiveSetting)
	return err == nil && value == "1"
}
