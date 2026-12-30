package banner

import "slices"

// Live is a banner on display in a channel, as far as the keep-last rule cares.
type Live struct {
	LiveIDs []int64 // messages visible now
	Posted  []int64 // every message this send ever made
	Banner  Banner
}

// Top is the newest message of the banner on display, 0 when none.
func (l Live) Top() int64 {
	var top int64
	for _, id := range l.LiveIDs {
		top = max(top, id)
	}
	return top
}

// NeedsRepost reports whether a new post in the channel pushed this banner
// off the bottom and the banner asked to stay last. A post the banner itself
// made does not count, and neither does one older than what it shows.
func (l Live) NeedsRepost(post int64) bool {
	return l.Banner.KeepAsLast && len(l.LiveIDs) > 0 && post > l.Top() && !slices.Contains(l.Posted, post)
}

// TriggersKeepLast reports whether a post made by the bot for banner b may
// make other keep-last banners repost. Another keep-last banner's post never
// does, or two of them would repost each other forever.
func TriggersKeepLast(b Banner) bool { return !b.KeepAsLast }
