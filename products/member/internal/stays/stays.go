// Package stays keeps who came in through each named link and when they left,
// for the bot that asked for the link. The records are kit/runreport's: one run
// per link, with its outages, never deleted.
package stays

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/kit/pgstore"
	"github.com/mrjvadi/products/kit/runreport"
)

// Stays is safe for concurrent use.
type Stays struct {
	pool *pgxpool.Pool
	runs *runreport.Store
	log  *slog.Logger
	// On reports whether new stays are recorded; nil: always. A leave is
	// recorded either way, so nobody stays «inside» for ever.
	On func(ctx context.Context) bool
}

// New builds Stays over the tenant's pool; now and log may be nil.
func New(pool *pgxpool.Pool, now func() time.Time, log *slog.Logger) *Stays {
	if log == nil {
		log = slog.Default()
	}
	runs := runreport.NewStore(pool, now)
	runs.Enforce = func(context.Context) bool { return false } // a link has no limits
	return &Stays{pool: pool, runs: runs, log: log}
}

// chatPrefix starts the subjects of one chat's links.
func chatPrefix(chat int64) string { return "link:" + strconv.FormatInt(chat, 10) + ":" }

// Joined records that user came into chat through the link named name. A join
// without a named link is not a stay of anybody's.
func (s *Stays) Joined(ctx context.Context, chat, user int64, name string, at time.Time) {
	if name == "" || s.On != nil && !s.On(ctx) || !s.asked(ctx, chat, name) {
		return
	}
	subject := chatPrefix(chat) + name
	_, err := s.runs.Ensure(ctx, subject, name, "", time.Time{})
	if err == nil {
		err = s.runs.Arrive(ctx, subject, user, runreport.SourceLink, at)
	}
	if err != nil {
		s.log.Warn("recording a join", "chat", chat, "err", err)
		s.missed(ctx, subject)
	}
}

// asked reports whether the link was made for another bot: the bot's own links
// are nobody's report.
func (s *Stays) asked(ctx context.Context, chat int64, name string) bool {
	var found bool
	err := s.pool.QueryRow(ctx, "select exists(select 1 from invite_links where chat_id = $1 and name = $2)", chat, name).Scan(&found)
	if err != nil {
		s.log.Warn("reading a link", "chat", chat, "err", err)
	}
	return found
}

// Left closes the stays of user in chat.
func (s *Stays) Left(ctx context.Context, chat, user int64, at time.Time) {
	if err := s.runs.LeaveAll(ctx, chatPrefix(chat), user, false, at); err != nil {
		s.log.Warn("recording a leave", "chat", chat, "err", err)
	}
}

func (s *Stays) missed(ctx context.Context, subject string) {
	if err := s.runs.Lost(ctx, subject, 1); err != nil {
		s.log.Warn("noting a lost record", "err", err)
	}
}

// each runs f on the live link runs of chat.
func (s *Stays) each(ctx context.Context, chat int64, f func(subject string) error) {
	runs, err := s.runs.LiveRuns(ctx)
	if err != nil {
		s.log.Warn("reading link records", "chat", chat, "err", err)
		return
	}
	for _, r := range runs {
		if strings.HasPrefix(r.Subject, chatPrefix(chat)) {
			if err := f(r.Subject); err != nil {
				s.log.Warn("link records", "chat", chat, "err", err)
			}
		}
	}
}

// Lost notes that the bot no longer sees chat: its stays are good only up to
// the last time it was seen there.
func (s *Stays) Lost(ctx context.Context, chat int64) {
	s.each(ctx, chat, func(subject string) error {
		_, _, err := s.runs.Lose(ctx, subject, time.Time{}, 0)
		return err
	})
}

// Healthy notes that the bot sees chat now, and starts the re-check after an
// outage.
func (s *Stays) Healthy(ctx context.Context, chat int64) {
	s.each(ctx, chat, func(subject string) error {
		if err := s.runs.Return(ctx, subject); err != nil {
			return err
		}
		return s.runs.Alive(ctx, subject)
	})
}

// Asker answers whether user is in chat now; known is false when it cannot say.
type Asker func(ctx context.Context, chat, user int64) (in, known bool)

// recheckBatch bounds the questions of one pass.
const recheckBatch = 20

// Recheck asks about the people recorded inside when the bot lost a chat it is
// back in.
func (s *Stays) Recheck(ctx context.Context, ask Asker) error {
	return s.runs.Recheck(ctx, func(ctx context.Context, subject string, user int64) (bool, bool) {
		parts := strings.SplitN(subject, ":", 3)
		if len(parts) != 3 {
			return false, false
		}
		chat, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			return false, false
		}
		return ask(ctx, chat, user)
	}, recheckBatch)
}

// Claim says peer asked for the link (chat, name). The first asker of a link
// keeps it; what was recorded on it before is then put in its feed again.
func (s *Stays) Claim(ctx context.Context, peer string, chat int64, name string) error {
	tag, err := s.pool.Exec(ctx, "update invite_links set peer = $1 where chat_id = $2 and name = $3 and peer = ''", peer, chat, name)
	if err != nil || tag.RowsAffected() == 0 {
		return pgstore.Wrap("claim link", err)
	}
	// Any update renumbers a row (0005), so the peer's cursor reads it.
	_, err = s.pool.Exec(ctx, `update report_members m set source = m.source from report_runs r
		where r.id = m.run_id and r.subject = $1`, chatPrefix(chat)+name)
	return pgstore.Wrap("claim link", err)
}

// feedOverlap is read again each time: two writers can commit out of the order
// of their numbers, and a row read twice changes nothing.
const feedOverlap = 100

// Feed is the stays of peer's links that changed after the cursor.
func (s *Stays) Feed(ctx context.Context, peer string, after int64) (memberlink.StaysResult, error) {
	out := memberlink.StaysResult{Rows: []memberlink.Stay{}, Next: after}
	if peer == "" {
		return out, errors.New("stays: no peer")
	}
	rows, err := s.pool.Query(ctx, `select m.rev, l.name, m.user_id, m.joined_at, m.left_at, m.left_approx, m.left_in_gap, m.source
		from report_members m
		join report_runs r on r.id = m.run_id
		join invite_links l on r.subject = 'link:' || l.chat_id || ':' || l.name
		where l.peer = $1 and m.rev > $2 order by m.rev limit $3`, peer, max(after-feedOverlap, 0), memberlink.MaxStays)
	if err != nil {
		return out, pgstore.Wrap("stays feed", err)
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (memberlink.Stay, error) {
		var (
			x      memberlink.Stay
			rev    int64
			joined time.Time
			left   *time.Time
		)
		err := r.Scan(&rev, &x.Name, &x.User, &joined, &left, &x.Approx, &x.InGap, &x.Source)
		x.Joined = joined.UnixMilli()
		if left != nil {
			x.Left = left.UnixMilli()
		}
		out.Next = max(out.Next, rev)
		return x, err
	})
	if err != nil {
		return out, fmt.Errorf("stays: reading the feed: %w", err)
	}
	out.Rows = append(out.Rows, list...)
	out.More = len(list) == memberlink.MaxStays && out.Next > after
	return out, nil
}
