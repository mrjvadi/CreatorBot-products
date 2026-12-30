package bot

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/gate"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// The seams. Every parity lane (PARITY.md section 4) adds behaviour by
// registering into one of the tables below from its own file, in an init():
//
//	func init() { RegisterCommand("title", Command{Perm: admin.ManageCodes, Run: cmdTitle}) }
//
// so no two lanes edit the same file. Registration is init-time only: a
// duplicate or malformed registration panics at start-up (and in `go test`),
// never silently shadows an earlier one. The tables are read-only after init,
// so they need no lock.

// ── commands ───────────────────────────────────────────────────────────────

// CmdContext is what a table command is given.
type CmdContext struct {
	Msg     *tg.Message
	Chat    int64
	User    int64
	Admin   admin.Admin // zero unless IsAdmin
	IsAdmin bool
	Args    []string // the words after the command
	Rest    string   // the text after the command word, untrimmed words kept
}

// Command is one entry of the command table.
type Command struct {
	// Perm is the permission an admin needs. Ignored when Public.
	Perm admin.Permission
	// Public commands run for anyone (like /start). Everything else answers a
	// non-admin, or an admin without Perm, with "unknown command" so the
	// existence of a command is not revealed to a stranger.
	Public bool
	// Run returns the reply text (HTML). An empty string means "I replied
	// myself" and nothing more is sent.
	Run func(ctx context.Context, b *Bot, c CmdContext) string
}

var commandTable = map[string]Command{}

// legacyCommand reports whether the built-in switch in handleCommand owns name.
func legacyCommand(name string) bool {
	switch name {
	case "start", "help", "cancel":
		return true
	}
	return permissionFor(name) != ""
}

// RegisterCommand adds /name. name is lowercase letters, digits and _, without
// the slash.
func RegisterCommand(name string, c Command) {
	if name == "" || name != strings.ToLower(name) || strings.ContainsAny(name, " /@") {
		panic(fmt.Sprintf("bot: bad command name %q", name))
	}
	if c.Run == nil {
		panic(fmt.Sprintf("bot: command %q has no Run", name))
	}
	if !c.Public && c.Perm == "" {
		panic(fmt.Sprintf("bot: command %q needs a permission or Public", name))
	}
	if _, dup := commandTable[name]; dup || legacyCommand(name) {
		panic(fmt.Sprintf("bot: command %q is registered twice", name))
	}
	commandTable[name] = c
}

// runTableCommand runs a registered command. It reports false when name is not
// in the table.
func (b *Bot) runTableCommand(ctx context.Context, m *tg.Message, name string, args []string, text string) bool {
	c, ok := commandTable[name]
	if !ok {
		return false
	}
	cc := CmdContext{Msg: m, Chat: m.Chat.ID, User: m.From.ID, Args: args}
	if i := strings.IndexAny(text, " \t\n"); i >= 0 {
		cc.Rest = strings.TrimSpace(text[i:])
	}
	if a, err := b.store.Admin(ctx, cc.User); err == nil {
		cc.Admin, cc.IsAdmin = a, true
		ctx = store.WithActor(ctx, cc.User, "/"+name)
	}
	if !c.Public && (!cc.IsAdmin || !cc.Admin.Can(c.Perm)) {
		b.sayKey(ctx, cc.Chat, 0, "text.unknown_command", nil)
		return true
	}
	if out := c.Run(ctx, b, cc); out != "" {
		b.reply(ctx, cc.Chat, 0, out, nil)
	}
	return true
}

// ── callbacks ──────────────────────────────────────────────────────────────

// CallbackCtx is what a callback route is given.
type CallbackCtx struct {
	Query     *tg.CallbackQuery
	Chat      int64
	MessageID int64
	User      int64
	Admin     admin.Admin
	IsAdmin   bool
	Arg       string // callback data after the prefix
}

// CallbackAnswer is the toast shown on the button press; the zero value is a
// silent acknowledgement.
type CallbackAnswer struct {
	Text  string
	Alert bool
}

// Callback is one route, keyed by a prefix such as "fo:".
type Callback struct {
	// Perm, when set, restricts the route to admins holding it; anyone else
	// gets a silent acknowledgement.
	Perm admin.Permission
	Run  func(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer
}

var callbackRoutes = map[string]Callback{}

// RegisterCallback adds a route. prefix is letters/digits/_ followed by ":",
// e.g. "fo:". "check:" belongs to the core. Telegram caps callback data at 64
// bytes, so prefix plus argument must fit.
func RegisterCallback(prefix string, cb Callback) {
	i := strings.IndexByte(prefix, ':')
	if i <= 0 || i != len(prefix)-1 {
		panic(fmt.Sprintf("bot: callback prefix %q must be word characters then one ':'", prefix))
	}
	if cb.Run == nil {
		panic(fmt.Sprintf("bot: callback %q has no Run", prefix))
	}
	if _, dup := callbackRoutes[prefix]; dup || prefix == "check:" {
		panic(fmt.Sprintf("bot: callback prefix %q is registered twice", prefix))
	}
	callbackRoutes[prefix] = cb
}

// routeCallback runs the registered route for data, if any.
func (b *Bot) routeCallback(ctx context.Context, q *tg.CallbackQuery) bool {
	i := strings.IndexByte(q.Data, ':')
	if i <= 0 {
		return false
	}
	cb, ok := callbackRoutes[q.Data[:i+1]]
	if !ok {
		return false
	}
	cc := CallbackCtx{Query: q, Chat: q.Message.Chat.ID, MessageID: q.Message.MessageID, User: q.From.ID, Arg: q.Data[i+1:]}
	if a, err := b.store.Admin(ctx, cc.User); err == nil {
		cc.Admin, cc.IsAdmin = a, true
		ctx = store.WithActor(ctx, cc.User, "button "+q.Data[:i+1])
	}
	if cb.Perm != "" && (!cc.IsAdmin || !cc.Admin.Can(cb.Perm)) {
		_ = b.tg.AnswerCallbackQuery(ctx, q.ID, "", false)
		return true
	}
	ans := cb.Run(ctx, b, cc)
	_ = b.tg.AnswerCallbackQuery(ctx, q.ID, ans.Text, ans.Alert)
	return true
}

// ── message hooks ──────────────────────────────────────────────────────────

// MessageHook looks at a private message that no command and no pending
// conversation claimed. Returning true means it was handled and the message
// goes no further (in particular, it is not redeemed as a code).
type MessageHook struct {
	Name  string
	Order int // lower runs first; ties by Name
	Run   func(ctx context.Context, b *Bot, m *tg.Message) bool
}

var messageHooks []MessageHook

// RegisterMessageHook adds a hook.
func RegisterMessageHook(h MessageHook) {
	if h.Name == "" || h.Run == nil {
		panic("bot: a message hook needs a name and a Run")
	}
	for _, o := range messageHooks {
		if o.Name == h.Name {
			panic(fmt.Sprintf("bot: message hook %q is registered twice", h.Name))
		}
	}
	messageHooks = append(messageHooks, h)
	sort.SliceStable(messageHooks, func(i, j int) bool {
		if messageHooks[i].Order != messageHooks[j].Order {
			return messageHooks[i].Order < messageHooks[j].Order
		}
		return messageHooks[i].Name < messageHooks[j].Name
	})
}

func (b *Bot) runMessageHooks(ctx context.Context, m *tg.Message) bool {
	for _, h := range messageHooks {
		if h.Run(ctx, b, m) {
			return true
		}
	}
	return false
}

// ── attach steps ───────────────────────────────────────────────────────────

// AttachStep adjusts an item while an admin is attaching a file, before it is
// saved: capture the caption's entities (Lane B), copy to the storage channel
// (Lane G). An error is logged and the upload still succeeds.
type AttachStep struct {
	Name  string
	Order int
	Run   func(ctx context.Context, b *Bot, m *tg.Message, it *code.Item) error
}

var attachSteps []AttachStep

// RegisterAttachStep adds a step. Lane G's runs after Lane B's (higher Order).
func RegisterAttachStep(s AttachStep) {
	if s.Name == "" || s.Run == nil {
		panic("bot: an attach step needs a name and a Run")
	}
	for _, o := range attachSteps {
		if o.Name == s.Name {
			panic(fmt.Sprintf("bot: attach step %q is registered twice", s.Name))
		}
	}
	attachSteps = append(attachSteps, s)
	sort.SliceStable(attachSteps, func(i, j int) bool {
		if attachSteps[i].Order != attachSteps[j].Order {
			return attachSteps[i].Order < attachSteps[j].Order
		}
		return attachSteps[i].Name < attachSteps[j].Name
	})
}

// ── evidence providers ─────────────────────────────────────────────────────

// EvidenceProvider adds to the evidence collected for the gate: instance-wide
// locks (Lane C), entitlement from the bot's own subscription tables (Lane P).
// It returns true when it could not check something it needed to.
type EvidenceProvider struct {
	Name  string
	Order int
	Run   func(ctx context.Context, b *Bot, c code.Code, user int64, ev *gate.Evidence) (unverifiable bool)
}

var evidenceProviders []EvidenceProvider

// RegisterEvidenceProvider adds a provider. They run after the built-in
// collection, in Order.
func RegisterEvidenceProvider(p EvidenceProvider) {
	if p.Name == "" || p.Run == nil {
		panic("bot: an evidence provider needs a name and a Run")
	}
	for _, o := range evidenceProviders {
		if o.Name == p.Name {
			panic(fmt.Sprintf("bot: evidence provider %q is registered twice", p.Name))
		}
	}
	evidenceProviders = append(evidenceProviders, p)
	sort.SliceStable(evidenceProviders, func(i, j int) bool {
		if evidenceProviders[i].Order != evidenceProviders[j].Order {
			return evidenceProviders[i].Order < evidenceProviders[j].Order
		}
		return evidenceProviders[i].Name < evidenceProviders[j].Name
	})
}

// ── other update kinds ─────────────────────────────────────────────────────

// UpdateHandler handles updates that are not a message, callback or inline
// query. Registering one is also what puts its kinds into getUpdates'
// allowed_updates: a kind is requested only when something handles it
// (BOTAPI_FACTS.md: chat_member and message_reaction arrive only if named,
// and only where the bot is an admin).
type UpdateHandler struct {
	Name    string
	Allowed []string // update kinds to request, e.g. tg.UpdateChatMember
	Run     func(ctx context.Context, b *Bot, u tg.Update) bool
}

var updateHandlers []UpdateHandler

// RegisterUpdateHandler adds a handler.
func RegisterUpdateHandler(h UpdateHandler) {
	if h.Name == "" || h.Run == nil || len(h.Allowed) == 0 {
		panic("bot: an update handler needs a name, update kinds and a Run")
	}
	for _, o := range updateHandlers {
		if o.Name == h.Name {
			panic(fmt.Sprintf("bot: update handler %q is registered twice", h.Name))
		}
	}
	updateHandlers = append(updateHandlers, h)
}

// allowedUpdates is the default kinds plus those some handler asked for.
func allowedUpdates() []string {
	out := append([]string(nil), tg.DefaultUpdates...)
	seen := map[string]bool{}
	for _, k := range out {
		seen[k] = true
	}
	for _, h := range updateHandlers {
		for _, k := range h.Allowed {
			if !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	return out
}

func (b *Bot) runUpdateHandlers(ctx context.Context, u tg.Update) {
	for _, h := range updateHandlers {
		if h.Run(ctx, b, u) {
			return
		}
	}
}
