package bot

import (
	"context"
	"strconv"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
)

// The typed-input step (spec section 4): the admin presses ✏️, the SAME menu
// message becomes a prompt (title, one sentence, an example, «↩️ لغو»), the
// next message is consumed, and the originating screen is edited again with
// the new value. It is a thin layer on the existing pending registry
// (RegisterPending): an input is a registered pending kind named "in.<name>".
//
//	var inTitle = RegisterInput("code_title", InputSpec{
//		Perm:   admin.ManageCodes,
//		Prompt: func(d map[string]string) ui.Screen {
//			return ui.Prompt("عنوان", "عنوانِ کد را بنویسید.", "بستهٔ تابستان", ui.InputCancel)
//		},
//		Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
//			if in.Text == "" {
//				return InputResult{Err: "عنوان نمی‌تواند خالی باشد."}
//			}
//			... save ...
//			s := codePage(...)           // the screen it came from, with the new value
//			return InputResult{Done: &s}
//		},
//	})
//
//	// in the button's callback:
//	b.AskInput(ctx, inTitle, c.Chat, c.User, c.MessageID, "c:o:"+id, map[string]string{"id": id})

// InputCtx is what a Handle gets.
type InputCtx struct {
	Msg     *tg.Message
	Chat    int64
	User    int64
	Text    string            // m.Text trimmed; empty for a photo, a file...
	Data    map[string]string // what AskInput was given
	MenuMsg int64             // the message that shows the prompt
	Admin   admin.Admin       // zero unless the user is an admin
}

// InputResult says what to do after Handle.
type InputResult struct {
	// Err, when set, keeps waiting: the prompt is shown again with this
	// «⚠️ …» line (HTML) under its title. The prompt text is not repeated in a
	// new message.
	Err string
	// Done is the screen to show over the prompt (normally the screen the
	// input came from, with the new value). The pending input is cleared.
	Done *ui.Screen
	// Handled means Handle took over (a wizard asked the next step with
	// AskInput, or replied itself): nothing is cleared or rendered.
	Handled bool
	// Show is Done for a screen in the owner's words: it is called to draw over
	// the prompt.
	Show func(ctx context.Context, b *Bot, chat, menuMsg int64)
	// KeepReply leaves the user's answer in the chat. By default it is deleted
	// when the input succeeds (private chat), which also removes a typed
	// secret.
	KeepReply bool
}

// InputSpec describes one typed input.
type InputSpec struct {
	// Perm is re-checked when the answer arrives; an admin who lost it in the
	// meantime is ignored and the input dropped. Empty means no check.
	Perm admin.Permission
	// Prompt builds the ask screen from the data given to AskInput.
	Prompt func(data map[string]string) ui.Screen
	// Show replaces Prompt for an input whose words are the owner's: it sends
	// the ask (or edits editMsg into it) with note under it and returns the
	// message that shows it.
	Show func(ctx context.Context, b *Bot, chat, editMsg int64, data map[string]string, note string) int64
	// Handle receives the answer.
	Handle func(ctx context.Context, b *Bot, in InputCtx) InputResult
}

// Input is a registered input; pass it to AskInput.
type Input struct{ kind pendingKind }

var inputSpecs = map[pendingKind]InputSpec{}

// Reserved keys in the pending data.
const (
	inMenuKey = "_menu"
	inBackKey = "_back"
)

// RegisterInput reserves a typed input. name is stable across builds (it is
// stored in Redis as "in.<name>"). Call it at package init, like
// RegisterPending (which it uses); a duplicate or incomplete spec panics.
func RegisterInput(name string, spec InputSpec) Input {
	if name == "" || (spec.Prompt == nil && spec.Show == nil) || spec.Handle == nil {
		panic("bot: an input needs a name, a Prompt and a Handle")
	}
	var k pendingKind
	k = RegisterPending("in."+name, func(ctx context.Context, b *Bot, m *tg.Message, st pendingState) bool {
		return b.handleInput(ctx, m, st, inputSpecs[k])
	})
	inputSpecs[k] = spec
	return Input{kind: k}
}

// ask shows the prompt, with note as the problem with the last answer.
func (s InputSpec) ask(ctx context.Context, b *Bot, chat, editMsg int64, data map[string]string, note string) int64 {
	if s.Show != nil {
		return s.Show(ctx, b, chat, editMsg, data, note)
	}
	scr := s.Prompt(data)
	if note != "" {
		scr = scr.WithNote(note)
	}
	return b.Render(ctx, chat, editMsg, scr)
}

// AskInput turns the message editMsg (0: a new message) into the input's
// prompt and waits for the user's next message. back is the callback data of
// the screen to return to when the user presses «↩️ لغو» (usually the data
// that opened this screen); "" returns home. data is passed to Prompt and
// Handle; keys starting with "_" are reserved.
func (b *Bot) AskInput(ctx context.Context, in Input, chat, user, editMsg int64, back string, data map[string]string) {
	spec, ok := inputSpecs[in.kind]
	if !ok {
		return
	}
	st := pendingState{kind: in.kind}
	for k, v := range data {
		if !strings.HasPrefix(k, "_") {
			st = st.With(k, v)
		}
	}
	id := spec.ask(ctx, b, chat, editMsg, st.Map(), "")
	st = st.With(inMenuKey, strconv.FormatInt(id, 10)).With(inBackKey, back)
	b.setPending(ctx, user, st)
}

func (b *Bot) handleInput(ctx context.Context, m *tg.Message, st pendingState, spec InputSpec) bool {
	data := st.Map()
	menu, _ := strconv.ParseInt(data[inMenuKey], 10, 64)
	user, chat := m.From.ID, m.Chat.ID
	in := InputCtx{Msg: m, Chat: chat, User: user, Text: strings.TrimSpace(m.Text), MenuMsg: menu}
	if a, err := b.store.Admin(ctx, user); err == nil {
		in.Admin = a
	}
	if spec.Perm != "" && !in.Admin.Can(spec.Perm) {
		b.clearPending(ctx, user)
		return false // not for this user any more: let the message take its normal course
	}
	pub := map[string]string{}
	for k, v := range data {
		if !strings.HasPrefix(k, "_") {
			pub[k] = v
		}
	}
	in.Data = pub
	res := spec.Handle(ctx, b, in)
	switch {
	case res.Handled:
	case res.Err != "":
		if id := spec.ask(ctx, b, chat, menu, pub, res.Err); id != 0 && id != menu {
			b.setPending(ctx, user, st.With(inMenuKey, strconv.FormatInt(id, 10)))
		}
	default:
		b.clearPending(ctx, user)
		if !res.KeepReply {
			_ = b.tg.DeleteMessage(ctx, chat, m.MessageID)
		}
		if res.Done != nil {
			b.Render(ctx, chat, menu, *res.Done)
		}
		if res.Show != nil {
			res.Show(ctx, b, chat, menu)
		}
	}
	return true
}

func init() {
	RegisterCallback("in:", Callback{Run: inputCancelCallback})
}

// inputCancelCallback is «↩️ لغو» on a typed input: drop the pending input and
// go back to the screen it came from (by replaying that screen's callback
// data), or to a «cancelled» note with the home button.
func inputCancelCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	st, ok := b.pendingFor(ctx, c.User)
	b.clearPending(ctx, c.User)
	back := ""
	if ok {
		back, _ = st.Get(inBackKey)
	}
	if back != "" && back != c.Query.Data && !strings.HasPrefix(back, "in:") {
		q := *c.Query
		q.Data = back
		if b.routeCallback(ctx, &q) {
			return CallbackAnswer{}
		}
	}
	s := ui.Screen{Text: ui.CancelledText}
	s.Add(ui.Nav("")...)
	b.Render(ctx, c.Chat, c.MessageID, s)
	return CallbackAnswer{}
}
