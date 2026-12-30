package bot

import (
	"context"
	"strconv"
	"time"

	guardv1 "github.com/mrjvadi/platform-contracts/guard/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/switches"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// The guardian bot («ربات محافظ», platform-contracts guard/v1).
//
// A user opens t.me/<this bot>?start=GT1… with a ticket the guardian signed
// for THEM and for THIS bot. The ticket is tested on the raw payload, before
// any slug lower-casing; a payload that starts with GT1 and does not verify
// is an error and never a code.
//
// A valid ticket becomes a short-lived "grant" for (user, code). The grant is
// what carries the user through the rest of the normal path: a join wall or a
// password prompt in the middle of the flow, the «عضو شدم» press, the retry
// button. It is spent by the first delivery that reaches the user.
//
// The grant does two things the normal path would not do:
//
//   - it lets a "guardian_only" instance deliver (without it a normal user
//     is sent to the guardian);
//   - when the connection says check_locks=false (the guardian checks
//     membership), this bot's OWN forced-join locks are neither shown nor
//     checked for that delivery: the code's required chats, the library locks
//     and the optional ones. The platform's sponsored chats are never
//     skipped, and neither are the password, entitlement, limits and bans.
//
// A user who starts the bot directly always meets this bot's own locks.

const (
	// ticketKeep is how long a used nonce is remembered past the ticket's own
	// expiry (clock skew).
	ticketKeep = time.Minute

	grantSkip = "skip" // grant value: this bot's own locks are not checked
	grantKeep = "keep" // grant value: they are
)

func grantKey(user int64, slug code.Slug) string {
	return "gg:" + strconv.FormatInt(user, 10) + ":" + string(slug)
}

type guardianKeys interface {
	GuardianKeys(ctx context.Context) ([]store.GuardianKey, error)
}

// usableGuardians reads the connections whose key can be used. A store
// without the table, or a read error, means none: never a lock-out.
func (b *Bot) usableGuardians(ctx context.Context) []store.GuardianKey {
	gs, ok := storeAs[guardianKeys](b)
	if !ok {
		return nil
	}
	all, err := gs.GuardianKeys(ctx)
	if err != nil {
		b.log.Warn("read guardian connections", "err", err)
		return nil
	}
	out := all[:0:0]
	for _, k := range all {
		if k.Usable {
			out = append(out, k)
		} else {
			b.log.Warn("a guardian key cannot be opened (host encryption key changed?)", "guardian", k.Username)
		}
	}
	return out
}

func guardianLink(name string) *tg.InlineKeyboardMarkup {
	if name == "" {
		return nil
	}
	return rowsKB([]ui.Btn{ui.Link("🛡 رفتن به ربات محافظ", "https://t.me/"+name)})
}

const (
	msgReservedCode = "کدی که با gt1 شروع شود یا شبیه ref_123 باشد برای لینک‌های ورود رزرو است. کد دیگری بنویسید."
)

// guardianOnlyTarget returns the guardian to send a plain start to, or "" when
// every delivery may go ahead: no connection in guardian_only mode that can
// verify tickets (a connection that cannot is treated as off, never a lock-out).
func (b *Bot) guardianOnlyTarget(ctx context.Context) string {
	for _, k := range b.usableGuardians(ctx) {
		if k.Mode == store.GuardianOnly {
			return k.Username
		}
	}
	return ""
}

// grantFor returns the grant a ticket left for (user, slug).
func (b *Bot) grantFor(ctx context.Context, user int64, slug code.Slug) (string, bool) {
	v, ok, err := b.replay.Get(ctx, grantKey(user, slug))
	if err != nil {
		b.log.Warn("read ticket grant", "err", err)
		return "", false
	}
	return v, ok
}

func (b *Bot) spendGrant(ctx context.Context, user int64, slug code.Slug) {
	if err := b.replay.Del(ctx, grantKey(user, slug)); err != nil {
		b.log.Warn("spend ticket grant", "err", err)
	}
}

// guardianGate is called by redeem for every start that is not a ticket. It
// reports true when the user was sent to the guardian instead.
func (b *Bot) guardianGate(ctx context.Context, chat, edit, user int64, slug code.Slug) bool {
	target := b.guardianOnlyTarget(ctx)
	if target == "" || !b.switchedOn(ctx, switches.Guardian) {
		return false
	}
	if _, ok := b.grantFor(ctx, user, slug); ok {
		return false
	}
	if _, err := b.store.Admin(ctx, user); err == nil {
		return false // the bot's own admins are exempt
	}
	b.ack(ctx, "")
	b.sayKey(ctx, chat, edit, "guardian.only", guardianLink(target))
	return true
}

// redeemTicket handles a start payload that begins with GT1.
func (b *Bot) redeemTicket(ctx context.Context, chat, user int64, payload string, edit int64) {
	if !b.switchedOn(ctx, switches.Guardian) {
		b.sayKey(ctx, chat, edit, "text.unavailable", nil)
		return
	}
	conns := b.usableGuardians(ctx)
	fallback := "" // the guardian to point at when the ticket cannot be used
	if len(conns) > 0 {
		fallback = conns[0].Username
	}
	say := func(key, guardian string) {
		if guardian == "" {
			guardian = fallback
		}
		b.sayKey(ctx, chat, edit, key, guardianLink(guardian))
	}

	hd, err := guardv1.Parse(payload)
	if err != nil {
		say("guardian.bad", "")
		return
	}
	var cands []store.GuardianKey
	for _, k := range conns {
		if k.KeyID == hd.KeyID {
			cands = append(cands, k)
		}
	}
	if len(cands) == 0 {
		say("guardian.bad", "")
		return
	}
	var (
		claims  guardv1.Claims
		matched store.GuardianKey
		found   bool
		expired bool
		now     = b.now()
	)
	for _, k := range cands {
		keys := func(id uint16) (guardv1.Key, bool) { return guardv1.Key(k.Key), id == k.KeyID }
		// Tickets are signed for this bot's @username; the one the key arrived
		// with stays accepted after the bot is replaced.
		for _, target := range uniqueNonEmpty(b.username, k.Target) {
			c, err := guardv1.Verify(payload, keys, now, user, target)
			switch err {
			case nil:
				claims, matched, found = c, k, true
			case guardv1.ErrExpired:
				expired = true
			}
			if found {
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		if expired {
			say("guardian.expired", cands[0].Username)
		} else {
			say("guardian.bad", cands[0].Username)
		}
		return
	}

	slug := code.Slug(claims.Slug)
	ttl := claims.Expires.Sub(now) + ticketKeep
	first, err := b.replay.Claim(ctx, "gn:"+claims.Nonce, ttl)
	if err != nil {
		b.log.Error("claim ticket", "err", err)
		b.sayKey(ctx, chat, edit, texts.KeyTryLater, nil)
		return
	}
	if !first {
		// A second press of the same button (a Telegram retry, a double tap).
		// While the first one is still waiting at a join wall or a password
		// prompt it simply continues; once it has delivered, say so.
		if _, ok := b.grantFor(ctx, user, slug); !ok {
			say("guardian.used", matched.Username)
			return
		}
	} else {
		mark := grantKeep
		if !matched.CheckLocks {
			mark = grantSkip
		}
		if err := b.replay.Put(ctx, grantKey(user, slug), mark, pendingTTL); err != nil {
			b.log.Error("store ticket grant", "err", err)
			b.sayKey(ctx, chat, edit, texts.KeyTryLater, nil)
			return
		}
	}
	b.redeem(ctx, chat, user, string(slug), edit)
}

func uniqueNonEmpty(ss ...string) []string {
	var out []string
	for _, s := range ss {
		if s == "" {
			continue
		}
		dup := false
		for _, o := range out {
			dup = dup || o == s
		}
		if !dup {
			out = append(out, s)
		}
	}
	return out
}
