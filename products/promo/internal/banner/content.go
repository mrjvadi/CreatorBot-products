package banner

// CustomEmoji is the entity type of a premium emoji.
const CustomEmoji = "custom_emoji"

// Entity is one formatted span of a post, as Telegram sends it (offsets in
// UTF-16 units).
type Entity struct {
	Type          string `json:"type"`
	Offset        int    `json:"offset"`
	Length        int    `json:"length"`
	URL           string `json:"url,omitempty"`
	Language      string `json:"language,omitempty"`
	CustomEmojiID string `json:"custom_emoji_id,omitempty"`
}

// Content is the text of a post the admin sent: the message text or, for
// media, its caption.
type Content struct {
	Text     string   `json:"text,omitempty"`
	Entities []Entity `json:"entities,omitempty"`
	// Caption says Text is the caption of a media post, not a text message.
	Caption bool `json:"caption,omitempty"`
	// Media is the file of a media post, by this bot's own file id; a helper
	// bot downloads it from there to send the same post.
	Media *Media `json:"media,omitempty"`
}

// Media is a file of a post.
type Media struct {
	// Kind is photo, video, animation or document.
	Kind   string `json:"kind"`
	FileID string `json:"file_id"`
}

// HasCustomEmoji reports whether the post uses premium emoji.
func (c Content) HasCustomEmoji() bool {
	for _, e := range c.Entities {
		if e.Type == CustomEmoji {
			return true
		}
	}
	return false
}

// WithoutCustomEmoji is the post with its premium emoji entities left out: the
// emoji character stays in the text, so it shows as a normal emoji.
func (c Content) WithoutCustomEmoji() Content {
	out := Content{Text: c.Text, Caption: c.Caption, Media: c.Media}
	for _, e := range c.Entities {
		if e.Type != CustomEmoji {
			out.Entities = append(out.Entities, e)
		}
	}
	return out
}

// KeepsPremium says whether a post goes out with its premium emoji: the banner
// asked for it, the bot can post them, and the post has some. Otherwise a post
// that has them goes out rebuilt without.
func KeepsPremium(wanted, capable bool) bool { return wanted && capable }

// NeedsRebuild reports whether a post must be sent from its text instead of
// copied: it has premium emoji that must not go out.
func NeedsRebuild(c Content, wanted, capable bool) bool {
	return c.HasCustomEmoji() && !KeepsPremium(wanted, capable)
}
