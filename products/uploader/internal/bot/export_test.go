package bot

import (
	"context"
	"sort"

	"github.com/mrjvadi/platform-sdk-go/tg"
)

// RunOneBroadcast exposes one pass of the broadcast loop to tests.
func (b *Bot) RunOneBroadcast(ctx context.Context) { b.runOneBroadcast(ctx) }

// RunOneAutoDelete exposes one pass of the auto-delete loop to tests.
func (b *Bot) RunOneAutoDelete(ctx context.Context) {
	b.sweepDeletes(ctx)
	b.sweepBroadcastDeletes(ctx)
}

// RunOneIntake exposes one pass of the intake loop to tests; HoldBatches is
// what the loop does once when the bot starts.
func (b *Bot) RunOneIntake(ctx context.Context) { b.stepIntake(ctx) }
func (b *Bot) HoldBatches(ctx context.Context)  { b.holdBatches(ctx) }

// ── helpers for the registry tests ─────────────────────────────────────────

var testPending = map[string]pendingKind{}

// RegisterPendingForTest registers a pending kind whose handler sees the
// state's data map.
func RegisterPendingForTest(name string, h func(ctx context.Context, b *Bot, m *tg.Message, data map[string]string) bool) {
	testPending[name] = RegisterPending(name, func(ctx context.Context, b *Bot, m *tg.Message, st pendingState) bool {
		return h(ctx, b, m, st.Map())
	})
}

// SetPendingByName puts a user into a registered pending kind.
func (b *Bot) SetPendingByName(ctx context.Context, user int64, name string, data map[string]string) {
	st := pendingState{kind: testPending[name]}
	for k, v := range data {
		st = st.With(k, v)
	}
	b.setPending(ctx, user, st)
}

// AllowedUpdates exposes the update kinds the bot polls for.
func AllowedUpdates() []string { return allowedUpdates() }

// RegisteredPendingNames exposes the pending registry.
func RegisteredPendingNames() []string { return registeredPendingNames() }

// CommandNames lists every command the bot answers: the registered table and
// the core switch in handleCommand.
func CommandNames() []string {
	seen := map[string]bool{}
	for n := range commandTable {
		seen[n] = true
	}
	for _, n := range []string{"start", "help", "cancel", "newcode", "attach", "done", "lock", "unlock", "setlock",
		"password", "limit", "expire", "autodel", "enable", "disable", "delete", "info", "welcome", "offer", "slots",
		"admin", "admins", "panel", "broadcast", "stats", "ban", "unban", "msg", "pause", "resume"} {
		seen[n] = true
	}
	out := make([]string, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// ReplyForTest sends text through the bot's reply path, as a command would.
func (b *Bot) ReplyForTest(ctx context.Context, chat int64, text string, kb *tg.InlineKeyboardMarkup) {
	b.reply(ctx, chat, 0, text, kb)
}

// CallbackPrefixes lists every callback prefix the bot routes: the registered
// table plus the core's "check:".
func CallbackPrefixes() []string {
	out := []string{"check:", sponsorJoinPrefix}
	for p := range callbackRoutes {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// AnswerStale exposes the stale-button answer (spec S03).
func (b *Bot) AnswerStale(ctx context.Context, q *tg.CallbackQuery) { b.answerStale(ctx, q) }

// SetStaleHomeForTest sets the admin home used by the stale answer; the
// returned function puts the previous one back.
func SetStaleHomeForTest(h StaleHome) func() {
	old := staleHome
	staleHome = h
	return func() { staleHome = old }
}

// HasPending reports whether the user is waiting on any conversation.
func (b *Bot) HasPending(ctx context.Context, user int64) bool {
	_, ok := b.pendingFor(ctx, user)
	return ok
}

// SettingsForTest reads several settings the way the bot does.
func (b *Bot) SettingsForTest(ctx context.Context, keys []string) map[string]string {
	return b.settingsMap(ctx, keys)
}

// RunOneSeriesSweep runs one full pass of the series loop: look for new
// episodes, then send the queued notices.
func (b *Bot) RunOneSeriesSweep(ctx context.Context) {
	b.seriesTick = 0
	b.sweepSeries(ctx)
}

// ForgetTexts drops the cached bot texts, for a test that writes a setting
// behind the bot's back.
func (b *Bot) ForgetTexts() { b.words.Forget() }
