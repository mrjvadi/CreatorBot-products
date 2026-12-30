package reports

// What the owner's other bots tell about an ad: who was shown its button (the
// bot that shows it), and who came in through its links and left (the ممبر that
// made them). Both may be told again: nothing is counted twice.

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/pgstore"
	"github.com/mrjvadi/products/kit/promoplan"
)

// reportsFor is how long a bot's word that it reports sightings holds.
const reportsFor = 48 * time.Hour

// Sighted notes that bot reports sightings and records who it showed which ad.
// Each person counts once on the ad, and once on the (ad, bot) report.
func (x *Reports) Sighted(ctx context.Context, bot string, items []promoplan.Seen) error {
	if x.On != nil && !x.On(ctx) {
		return nil
	}
	if _, err := x.pool.Exec(ctx, `insert into bot_sightings (bot, seen_at) values ($1,$2)
		on conflict (instance_id, bot) do update set seen_at = excluded.seen_at`, bot, x.now()); err != nil {
		return pgstore.Wrap("sightings", err)
	}
	if len(items) == 0 {
		return nil
	}
	if err := x.ensureAds(ctx, items); err != nil {
		return err
	}
	num, err := x.numOf(ctx, bot)
	if err != nil {
		return err
	}
	for _, s := range items {
		at := time.UnixMilli(s.At)
		if err := x.Runs.Seen(ctx, subject(kindAd, s.Button), s.User, at); err != nil {
			return err
		}
		if num > 0 {
			if err := x.Runs.Seen(ctx, subject(kindAdBot, s.Button, num), s.User, at); err != nil {
				return err
			}
		}
	}
	return nil
}

// ensureAds starts the reports of ads seen before the next regular update.
func (x *Reports) ensureAds(ctx context.Context, items []promoplan.Seen) error {
	asked := map[int64]bool{}
	for _, s := range items {
		if asked[s.Button] {
			continue
		}
		asked[s.Button] = true
		_, err := x.Runs.Latest(ctx, subject(kindAd, s.Button))
		if errors.Is(err, pgstore.ErrNotFound) {
			return x.syncAds(ctx)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// numOf is the number the bot has in report subjects, 0 when it has none yet.
func (x *Reports) numOf(ctx context.Context, bot string) (int64, error) {
	var num int64
	err := x.pool.QueryRow(ctx, "select num from bot_nums where bot = $1", bot).Scan(&num)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return num, pgstore.Wrap("bot number", err)
}
