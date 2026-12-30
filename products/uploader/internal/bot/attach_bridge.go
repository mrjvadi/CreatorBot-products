package bot

import (
	"context"

	"github.com/mrjvadi/products/uploader/internal/code"
)

// AttachBridge lets the web panel put an admin into the bot's "send me the
// files" state, and read whether they are still in it.
//
// The panel cannot receive Telegram messages, so adding files to a code from
// the panel works like this: the panel asks the bridge to mark the admin as
// "attaching to code X" in the same conversation state the /attach command
// uses; the admin sends the files to the bot as always; the bot's attach path
// stores them. The panel polls the code (its file count) to show them arriving.
// Because it is the very same state, the two surfaces cannot disagree about
// who is attaching where.
type AttachBridge struct{ state State }

// NewAttachBridge wraps the state store the bot runs on. It must be the same
// store (the same Redis) the Bot was given.
func NewAttachBridge(s State) *AttachBridge { return &AttachBridge{state: s} }

// Request starts attaching for user to a code. It replaces whatever the user
// was in the middle of, as /attach does.
func (a *AttachBridge) Request(ctx context.Context, user int64, id code.ID, slug code.Slug) error {
	return a.state.Set(ctx, user, pendingState{kind: pendingAttach, codeID: id, slug: slug}, pendingTTL)
}

// Waiting reports whether user is attaching files to the code with this slug.
func (a *AttachBridge) Waiting(ctx context.Context, user int64, slug code.Slug) (bool, error) {
	st, ok, err := a.state.Get(ctx, user)
	if err != nil || !ok {
		return false, err
	}
	return st.kind == pendingAttach && st.slug == slug, nil
}

// Cancel stops attaching for user, but only if that is what they are doing:
// it does not discard some other conversation (a password they are typing).
func (a *AttachBridge) Cancel(ctx context.Context, user int64) error {
	st, ok, err := a.state.Get(ctx, user)
	if err != nil || !ok || st.kind != pendingAttach {
		return err
	}
	return a.state.Del(ctx, user)
}
