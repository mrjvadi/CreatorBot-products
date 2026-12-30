// Package reports keeps the report with an ID of every join button and banner:
// per ad and per (ad, bot), per campaign, per banner and per (banner,
// channel). Nothing is counted here a second time: join counts are the
// ممبر's in ad_daily_joins, sends are banner_posts, which the database writes.
// A run (kit/runreport) holds the ID, the label, the state and the outages.
package reports

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/pgstore"
	"github.com/mrjvadi/products/kit/runreport"
)

// The kinds of subject.
const (
	kindAd       = "ad"    // ad:<ad>
	kindAdBot    = "adbot" // adbot:<ad>:<bot number>
	kindCampaign = "campaign"
	kindBanner   = "banner" // banner:<banner>
	kindPost     = "post"   // post:<banner>:<chat>
)

func subject(kind string, ids ...int64) string {
	for _, id := range ids {
		kind += ":" + strconv.FormatInt(id, 10)
	}
	return kind
}

func parse(s string) (kind string, ids []int64) {
	parts := strings.Split(s, ":")
	for _, p := range parts[1:] {
		n, err := strconv.ParseInt(p, 10, 64)
		if err != nil {
			return "", nil
		}
		ids = append(ids, n)
	}
	return parts[0], ids
}

// id is the i-th number of a subject, 0 when it has none.
func id(ids []int64, i int) int64 {
	if i < len(ids) {
		return ids[i]
	}
	return 0
}

// BotNames says what each connected bot is called, by link address.
type BotNames func(ctx context.Context) (map[string]string, error)

// Reports keeps the runs current and answers what they hold.
type Reports struct {
	Runs *runreport.Store
	pool *pgxpool.Pool
	bots BotNames
	// Targets is the bots an ad is shown in, by address; nil: not known.
	Targets func(ctx context.Context, ad int64) ([]string, error)
	now     func() time.Time
	log     *slog.Logger
	// On reports whether recording is switched on; nil: always. While off no
	// report is started or updated; the records they are made of stay.
	On func(ctx context.Context) bool
}

// New builds Reports over the tenant's pool; now and log may be nil.
func New(pool *pgxpool.Pool, bots BotNames, now func() time.Time, log *slog.Logger) *Reports {
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.Default()
	}
	x := &Reports{Runs: runreport.NewStore(pool, now), pool: pool, bots: bots, now: now, log: log}
	// Promo applies its own limits (ads, campaigns); a run only shows them.
	x.Runs.Enforce = func(context.Context) bool { return false }
	x.Runs.Facts = x.facts
	return x
}

// Sync starts, updates and ends the runs. Running it twice changes nothing.
func (x *Reports) Sync(ctx context.Context) error {
	if x.On != nil && !x.On(ctx) {
		return nil
	}
	return errors.Join(x.syncAds(ctx), x.syncBanners(ctx))
}

// run is what a run should look like now.
type run struct {
	subject, label, detail string
	since                  time.Time
	limits                 runreport.Limits
	members                int
	end                    string // why it is over; "": it is not
}

// put makes the run of w, one per subject for ever: a run once ended is not
// started again.
func (x *Reports) put(ctx context.Context, w run) error {
	r, err := x.Runs.Latest(ctx, w.subject)
	if errors.Is(err, pgstore.ErrNotFound) {
		r, err = x.Runs.Ensure(ctx, w.subject, w.label, w.detail, w.since)
	}
	if err != nil {
		return err
	}
	if r.EndedAt == nil {
		if r.Label != w.label || r.Detail != w.detail {
			if err := x.Runs.Describe(ctx, w.subject, w.label, w.detail); err != nil {
				return err
			}
		}
		if _, err := x.Runs.SetLimits(ctx, w.subject, w.limits); err != nil && !errors.Is(err, pgstore.ErrInvalid) {
			return err
		}
	}
	if err := x.Runs.Tally(ctx, w.subject, w.members); err != nil {
		return err
	}
	if w.end != "" {
		return x.Runs.End(ctx, w.subject, w.end)
	}
	return nil
}

func (x *Reports) putAll(ctx context.Context, runs []run) error {
	for _, w := range runs {
		if err := x.put(ctx, w); err != nil {
			return fmt.Errorf("reports: %s: %w", w.subject, err)
		}
	}
	return nil
}

// Settings is the product's settings table: what a report shows.
type Settings interface {
	Settings(ctx context.Context) (map[string]string, error)
	SetSetting(ctx context.Context, key, value string) error
}

// Reader is the reports as a bot and a panel read them.
type Reader struct {
	*Reports
	Settings Settings
	Zone     *time.Location
	// Lang is the bot's catalogues, to write a report in the reader's
	// language; nil: Persian.
	Lang *kitlang.Bot
}

// Read is the report named by code as a message, if this person may read it.
func (r Reader) Read(ctx context.Context, code string, isAdmin, sharingOn bool) (string, bool, error) {
	who := runreport.Reading{Admin: isAdmin, SharingOn: sharingOn, Settings: r.Settings, Metrics: r.Metrics}
	if r.Lang != nil {
		who.Words = r.Lang.Printer(ctx)
	}
	return r.Runs.ReadText(ctx, code, who)
}

// Recent is the newest reports.
func (r Reader) Recent(ctx context.Context, limit int) ([]runreport.Run, error) {
	runs, _, err := r.Runs.List(ctx, "", limit, 0)
	return runs, err
}

// IDOf is the report id of an archived ad, campaign or banner, "" when it has
// none (it never ran).
func (x *Reports) IDOf(ctx context.Context, kind string, of int32) string {
	r, err := x.Runs.Latest(ctx, subject(kind, int64(of)))
	if err != nil {
		return ""
	}
	return r.ID
}
