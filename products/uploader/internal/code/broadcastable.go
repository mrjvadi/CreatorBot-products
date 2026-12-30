package code

import "time"

// Why a code cannot be broadcast. A broadcast hands a code's files to
// everybody without asking the gate, so a code that is gated, or cannot be
// delivered at all, is refused up front: broadcasting it would either leak
// gated content (UP-04) or send everyone an error.
const (
	BlockDisabled    = "disabled"
	BlockExpired     = "expired"
	BlockEmpty       = "empty"
	BlockPassword    = "password"
	BlockLocks       = "locks"
	BlockEntitlement = "entitlement"
	BlockStale       = "stale"
	BlockArchive     = "archive" // shared-archive code while the owner has the archive switched off
)

// BroadcastBlocker returns "" when the code may be broadcast, otherwise one of
// the Block* reasons. tokenFingerprint is the running bot's; archiveOpen says
// whether the owner has the shared archive switched on.
func (c Code) BroadcastBlocker(tokenFingerprint string, now time.Time, archiveOpen bool) string {
	switch {
	case c.FromSharedArchive() && !archiveOpen:
		return BlockArchive
	case !c.Enabled:
		return BlockDisabled
	case c.IsExpired(now):
		return BlockExpired
	case c.IsEmpty():
		return BlockEmpty
	case len(c.Gates.PasswordHash) > 0:
		return BlockPassword
	case len(c.Gates.RequireMembership) > 0:
		return BlockLocks
	case c.Gates.Entitlement != "":
		return BlockEntitlement
	case c.DeliverableWith(tokenFingerprint) != nil:
		return BlockStale
	}
	return ""
}
