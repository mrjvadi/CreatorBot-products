package bot

import (
	"context"
	"fmt"
	"github.com/mrjvadi/products/kit/plantype"
	"html"
	"strconv"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/gate"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/switches"
)

// Lane C: the lock library in the bot. Instance-wide locks are merged into the
// gate as evidence (below); the commands are in cmd_locks.go and the
// chat_member handling in chat_member.go.

// lockStore is the library's side of the store. *store.Store implements it; a
// fake store without it simply has no library (the provider does nothing).
type lockStore interface {
	LockLibrary(ctx context.Context) ([]forcejoin.Lock, error)
	ActiveLocks(ctx context.Context) ([]forcejoin.Lock, error)
	Lock(ctx context.Context, id int64) (forcejoin.Lock, error)
	LockForChat(ctx context.Context, chat int64) (forcejoin.Lock, error)
	UpsertLock(ctx context.Context, l forcejoin.Lock) (forcejoin.Lock, error)
	PatchLock(ctx context.Context, id int64, p store.LockPatch) (forcejoin.Lock, error)
	DeleteLock(ctx context.Context, id int64) error
	EnforceCap(ctx context.Context, id int64) (bool, error)
	LockJoins(ctx context.Context) (map[int64]int, error)
	UsageCounts(ctx context.Context, chats []int64) (map[int64]int, error)
	LockChat(ctx context.Context, chat int64) (store.ChatLockInfo, error)
	ClaimLeaveNotice(ctx context.Context, chat, telegramID int64, cooldown time.Duration) (bool, error)
	ClearLeaveNotice(ctx context.Context, chat, telegramID int64) error
}

func (b *Bot) locks() (lockStore, bool) { return storeAs[lockStore](b) }

func init() {
	RegisterEvidenceProvider(EvidenceProvider{Name: "locks", Order: 10, Run: locksEvidence})
	RegisterDeliveryStep(DeliveryStep{Name: "locks.optional", Stage: StageAfter, Order: 150, Run: stepOptionalLocks})
}

// failClosedChat is a chat id no one is ever a member of. When the library
// cannot be read, the provider requires it, so the gate refuses and the user
// is told to try again, instead of the renter's locks being skipped.
const failClosedChat int64 = 0

// locksEvidence merges the library into the evidence:
//
//   - a mandatory chat lock is appended to Sponsored (the gate checks those
//     exactly like the renter's own chats) and the user's membership is asked
//     of the renter's paired ممبر or, failing that, of Telegram with the
//     bot's token, like a code's own lock;
//   - an optional chat lock goes to Optional, shown and never blocking;
//   - a lock with a member cap is checked for its cap, and a lock whose cap
//     has been reached is left out (EnforceCap switched it off, once).
//
// Link locks cannot be checked and are not evidence; they are drawn as buttons
// (optionalRows).
func locksEvidence(ctx context.Context, b *Bot, c code.Code, user int64, ev *gate.Evidence) (unverifiable bool) {
	ls, ok := b.locks()
	if !ok || !b.switchedOn(ctx, switches.Lock) {
		return false
	}
	locks, err := ls.ActiveLocks(ctx)
	if err != nil {
		b.log.Error("read locks", "err", err)
		b.noteError(err)
		if !plantype.Gate(plantype.Shared().Plan()) {
			return false // paid: mandatory join not used, even on read error
		}
		ev.Sponsored = append(append([]int64(nil), ev.Sponsored...), failClosedChat)
		return true
	}
	waiting := b.waitingLocks(ctx)
	var required, optional []int64
	for _, l := range locks {
		if waiting[forcejoin.Subject(l.ID)] {
			continue // its run has not started yet
		}
		if l.Kind != forcejoin.KindChat {
			b.observeLock(ctx, user, l.ID, false) // a link button is only shown
			continue
		}
		if l.MemberCap > 0 && b.capReached(ctx, ls, l) {
			continue // switched off now (or by someone a moment ago)
		}
		if _, checked := ev.Member[l.ChatID]; !checked {
			in, known := b.isMember(ctx, l.ChatID, user)
			switch {
			case !known:
				if l.Mode == forcejoin.Mandatory && plantype.Gate(plantype.Shared().Plan()) {
					unverifiable = true
				}
			default:
				ev.Member[l.ChatID] = in
				if l.MemberCap > 0 && in && b.capReached(ctx, ls, l) {
					continue // this very join filled the cap
				}
			}
		}
		if in, known := ev.Member[l.ChatID]; known {
			b.observeLock(ctx, user, l.ID, in)
		}
		if l.Mode == forcejoin.Mandatory && plantype.Gate(plantype.Shared().Plan()) {
			required = append(required, l.ChatID)
		} else {
			optional = append(optional, l.ChatID)
		}
	}
	if len(required) > 0 {
		ev.Sponsored = append(append([]int64(nil), ev.Sponsored...), required...)
	}
	ev.Optional = append(ev.Optional, optional...)
	return unverifiable
}

// libraryGatesEverything reports whether a mandatory library lock is on, i.e.
// every code is behind a membership gate. Inline search lists only codes with
// no gate of their own (UP-04); with such a lock none qualifies. When the
// library cannot be read it answers true: no list is the safe answer. A
// mandatory ad with a chat gates every code the same way.
func (b *Bot) libraryGatesEverything(ctx context.Context) bool {
	if !plantype.Gate(plantype.Shared().Plan()) {
		return b.adsGateEverything(ctx) // paid: mandatory join not used
	}
	ls, ok := b.locks()
	if !ok || !b.switchedOn(ctx, switches.Lock) {
		return b.adsGateEverything(ctx)
	}
	locks, err := ls.ActiveLocks(ctx)
	if err != nil {
		return true
	}
	for _, l := range locks {
		if l.Blocks() {
			return true
		}
	}
	return b.adsGateEverything(ctx)
}

// observeLock records that user was in a lock's chat, or was shown the lock.
func (b *Bot) observeLock(ctx context.Context, user, id int64, in bool) {
	if x := b.reports; x != nil {
		x.Observe(ctx, user, forcejoin.Item{LockID: id}, in)
	}
}

// waitingLocks is the runs that have a start time still ahead. When it cannot
// be read nothing waits: a failure never drops a lock.
func (b *Bot) waitingLocks(ctx context.Context) map[string]bool {
	if b.reports == nil {
		return nil
	}
	w, err := b.reports.Runs.Waiting(ctx)
	if err != nil {
		b.log.Warn("read start times", "err", err)
	}
	return w
}

// capReached asks the store to switch the lock off if its cap is met, and
// reports whether the lock is off. Only the call that actually switched it off
// tells the renter.
func (b *Bot) capReached(ctx context.Context, ls lockStore, l forcejoin.Lock) bool {
	won, err := ls.EnforceCap(ctx, l.ID)
	if err != nil {
		b.log.Warn("enforce cap", "lock", l.ID, "err", err)
		return false
	}
	if won {
		b.notifyAdmins(ctx, fmt.Sprintf(msgLockCapReached, html.EscapeString(lockName(l)), l.MemberCap), admin.ManageSettings)
		return true
	}
	cur, err := ls.Lock(ctx, l.ID)
	return err == nil && !cur.Active
}

// memberIn is whether a getChatMember answer means "in the chat". A restricted
// user may be restricted and gone (is_member false).
func memberIn(m tg.ChatMember) bool {
	switch m.Status {
	case "creator", "administrator", "member":
		return true
	case "restricted":
		return m.IsMember == nil || *m.IsMember
	}
	return false
}

// notifyAdmins tells every admin holding perm (the owner always does).
func (b *Bot) notifyAdmins(ctx context.Context, text string, perm admin.Permission) {
	admins, err := b.store.Admins(ctx)
	if err != nil {
		b.log.Warn("list admins", "err", err)
		return
	}
	for _, a := range admins {
		if a.Can(perm) {
			b.reply(ctx, a.TelegramID, 0, text, nil)
		}
	}
}

func lockName(l forcejoin.Lock) string {
	switch {
	case l.Title != "":
		return l.Title
	case l.Kind == forcejoin.KindChat:
		return strconv.FormatInt(l.ChatID, 10)
	}
	return l.URL
}

// ── showing optional locks ─────────────────────────────────────────────────

// addOptionalLocks inserts the extra buttons (optional chats the user is not
// in, and every link lock) above the last row of kb, which is the "I joined"
// button. It never changes what is required.
func (b *Bot) addOptionalLocks(ctx context.Context, kb *tg.InlineKeyboardMarkup, optional []int64) {
	insertAboveLast(kb, b.optionalRows(ctx, optional))
}

// insertAboveLast puts rows above the last row of kb (the "I joined" button).
func insertAboveLast(kb *tg.InlineKeyboardMarkup, rows [][]tg.InlineKeyboardButton) {
	if kb == nil || len(rows) == 0 {
		return
	}
	last := len(kb.InlineKeyboard) - 1
	if last < 0 {
		kb.InlineKeyboard = rows
		return
	}
	kb.InlineKeyboard = append(append(append([][]tg.InlineKeyboardButton(nil), kb.InlineKeyboard[:last]...), rows...), kb.InlineKeyboard[last])
}

// optionalRows is one URL button per optional chat in optional (from the
// verdict) and per active link lock.
func (b *Bot) optionalRows(ctx context.Context, optional []int64) [][]tg.InlineKeyboardButton {
	ls, ok := b.locks()
	if !ok || !b.switchedOn(ctx, switches.Lock) {
		return nil
	}
	locks, err := ls.ActiveLocks(ctx)
	if err != nil {
		return nil
	}
	want := map[int64]bool{}
	for _, c := range optional {
		want[c] = true
	}
	waiting := b.waitingLocks(ctx)
	var rows [][]tg.InlineKeyboardButton
	for _, l := range locks {
		if l.Mode != forcejoin.Optional || (l.Kind == forcejoin.KindChat && !want[l.ChatID]) || waiting[forcejoin.Subject(l.ID)] {
			continue
		}
		title, url := l.Title, l.JoinURL()
		if l.Kind == forcejoin.KindChat {
			if t, u := b.lockDisplay(ctx, l.ChatID); u != "" {
				if title == "" {
					title = t
				}
				if url == "" {
					url = u
				}
			}
		}
		if url == "" {
			continue // a button that opens nothing
		}
		if title == "" {
			title = msgOptionalDefault
		}
		rows = append(rows, []tg.InlineKeyboardButton{{Text: title, URL: url}})
	}
	return rows
}

// stepOptionalLocks follows a delivery with the optional buttons, when there
// are any the user has not taken. It is a courtesy after the file, never a
// gate: the file is already sent.
func stepOptionalLocks(ctx context.Context, b *Bot, d *Delivery) {
	rows := append(b.optionalRows(ctx, d.Verdict.Optional), b.adRows(ctx, d.User, d.Code.Slug, d.Verdict.Optional)...)
	if len(rows) == 0 {
		return
	}
	kb := &tg.InlineKeyboardMarkup{InlineKeyboard: rows}
	if id := b.sayKey(ctx, d.Chat, 0, "lock.optional", kb); id != 0 {
		b.saw(ctx, d.User, id, kb)
		d.Sent = append(d.Sent, id)
	}
}

const (
	msgOptionalDefault = "دنبال کردن"
	msgLockCapReached  = "قفل «%s» به سقف %d عضو رسید و خودکار غیرفعال شد."
)
