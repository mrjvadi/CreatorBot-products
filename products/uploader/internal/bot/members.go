package bot

import (
	"context"
	"log/slog"
	"time"

	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/kit/membership"
	"github.com/mrjvadi/products/uploader/internal/lockverify"
)

// Members decides who is in a renter's chat and whether a lock can be put on
// a chat. It asks the renter's paired ممبر bot first and the bot's own
// Telegram view second (kit/membership); *memberlink.Hub implements it.
type Members interface {
	lockverify.Members
	// Check says whether user is in chat; Unknown when nobody can tell.
	Check(ctx context.Context, chat, user int64) membership.Result
}

var _ Members = (*memberlink.Hub)(nil)

// ownMembers is the decision with no ممبر: the bot's own view alone. It is
// what a bot without a bus (and the tests) use.
func ownMembers(t Telegram, botID int64, now func() time.Time, log *slog.Logger) Members {
	return memberlink.New(memberlink.Config{Own: t, SelfID: botID, Now: now, Log: log})
}

// isMember asks Members about one chat. known is false when nobody could
// answer: the caller then treats the user as unverified, never as a member.
// What was found is recorded for the panel's lock statistics; a pending join
// request is not a membership, so it is recorded as "not in".
func (b *Bot) isMember(ctx context.Context, chat, user int64) (in, known bool) {
	res := b.members.Check(ctx, chat, user)
	if res.Verdict == membership.Unknown {
		b.log.Info("membership check failed", "chat", chat)
		return false, false
	}
	in = res.Verdict == membership.In
	b.remember(ctx, chat, user, in && !res.Requested)
	return in, true
}

const (
	msgLockCannotCheck = "این کانال یا گروه را نه ربات ممبر شما می‌بیند و نه این ربات. یکی از آن دو را در همان کانال ادمین کنید و دوباره امتحان کنید."
	msgLockUnavailable = "الان نمی‌توانم بررسی کنم که این کانال قابل بررسی هست یا نه. کمی بعد دوباره امتحان کنید."
)

// lockRefusal is why a lock may not be saved on chat, or "" when someone (the
// paired ممبر, or this bot as an admin there) can check it. A lock nobody can
// check would refuse every user, so it is turned down before it is saved.
func (b *Bot) lockRefusal(ctx context.Context, chat int64) string {
	ok, how := b.members.Verifiable(ctx, chat)
	switch {
	case ok:
		return ""
	case how == "unavailable":
		return msgLockUnavailable
	}
	return msgLockCannotCheck
}
