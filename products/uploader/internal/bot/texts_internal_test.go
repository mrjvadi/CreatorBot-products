package bot

import (
	"testing"

	"github.com/mrjvadi/products/uploader/internal/texts"
)

// The panel shows each default next to the override; the bot sends the
// constant. If the two ever differ, the panel would lie about what users see.
func TestTheTextsPackageDefaultsAreTheStringsTheBotSends(t *testing.T) {
	pairs := map[string]string{
		texts.KeyHelp: msgHelp, texts.KeyNotFound: msgNoSuchCode, texts.KeyBadCode: msgBadCode,
		texts.KeyNotMember: msgJoinFirst, texts.KeyPassword: msgPasswordPrompt, texts.KeyLimit: msgLimit,
		texts.KeyExpired: msgExpired, texts.KeyEntitlement: msgEntitlement, texts.KeyUnavailable: msgUnavailable,
		texts.KeyTryLater: msgTryLater, texts.KeyCannotVerify: msgCannotVerify, texts.KeyBanned: msgBanned,
		texts.KeyPaused: msgPaused, texts.KeyWelcome: msgWelcome,
	}
	for key, want := range pairs {
		if got := texts.Default(key); got != want {
			t.Errorf("%s: texts default %q, bot sends %q", key, got, want)
		}
	}
}
