package bot

import "context"

// ArchiveEnabled exposes the one answer every archive path asks.
func (b *Bot) ArchiveEnabled(ctx context.Context) bool { return b.sharedArchiveEnabled(ctx) }
