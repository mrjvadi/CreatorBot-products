package store

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/mediaarchive/internal/parse"
)

// Item states and steps. The state strings are the archive contract's.
const (
	StateQueued    = "queued"
	StateFetching  = "fetching"
	StateReview    = "review"
	StateReady     = "ready"
	StatePublished = "published"
	StateSkipped   = "skipped"
	StateProtected = "protected"
	StateDuplicate = "duplicate"
	StateFailed    = "failed"
	StateUncertain = "uncertain"
	StateRejected  = "rejected"
)

// Item is one file on its way to the catalog.
type Item struct {
	ID, SourceID, PostID int64
	Part                 int
	State, Step, Reason  string
	Attempts, Confidence int
	Kind, Title, Quality string
	Year, Season         int
	Episode              int
	PostText             string
	FileName, FileMime   string
	FileSize             int64
	Fingerprint          string
	NoForwards           bool
	AlbumIDs             []int64
	FileChat             string
	FileMsgID            int64
	Bot, BotStart        string
	FlowStartID          int64
	FlowAfterID          int64
	FlowGateID           int64
	FlowJoined           int
	FlowRounds           int
	FlowUntil            *time.Time
	Transcript           string
	FlightStep           string
	NextAt               time.Time
	// GroupKey is the title group; CrawlClicked and CrawlPages are the bot
	// buttons already pressed and pages opened by the flow this item leads.
	GroupKey     string
	CrawlClicked []string
	CrawlPages   int
	// Variant is sub, dub or empty; Hint is what the post said about the link
	// this item came from.
	Variant string
	Hint    parse.LinkMeta
}

// PartsPerLink is how many part numbers one bot link of a post owns: link i
// uses i*PartsPerLink up to the next link's first part.
const PartsPerLink = 100

const itemCols = `id, source_id, post_id, part, state, step, reason, attempts, confidence, kind, title, year, season,
	episode, quality, post_text, file_name, file_mime, file_size, fingerprint, file_chat, file_msg_id, bot, bot_start,
	flow_start_id, flow_after_id, flow_gate_id, flow_joined, flow_rounds, flow_until, transcript, flight_step, next_at, no_forwards, album_ids,
	group_key, crawl_clicked, crawl_pages, variant, hint`

func scanItem(r pgx.Row) (Item, error) {
	var x Item
	err := r.Scan(&x.ID, &x.SourceID, &x.PostID, &x.Part, &x.State, &x.Step, &x.Reason, &x.Attempts, &x.Confidence,
		&x.Kind, &x.Title, &x.Year, &x.Season, &x.Episode, &x.Quality, &x.PostText, &x.FileName, &x.FileMime,
		&x.FileSize, &x.Fingerprint, &x.FileChat, &x.FileMsgID, &x.Bot, &x.BotStart, &x.FlowStartID, &x.FlowAfterID, &x.FlowGateID,
		&x.FlowJoined, &x.FlowRounds, &x.FlowUntil, &x.Transcript, &x.FlightStep, &x.NextAt, &x.NoForwards, &x.AlbumIDs,
		&x.GroupKey, &x.CrawlClicked, &x.CrawlPages, &x.Variant, &x.Hint)
	return x, err
}

// Item reads one.
func (s *Store) Item(ctx context.Context, id int64) (Item, error) {
	x, err := scanItem(s.pool.QueryRow(ctx, `select `+itemCols+` from items where id = $1`, id))
	return x, wrap("item", err)
}

// NextItem is the next item of a source that is due: not finished, not
// parked for a person, and past its backoff. Newest posts first. A file ready
// to publish waits while another file of its post is still being gathered or
// read, so the whole post is forwarded together.
func (s *Store) NextItem(ctx context.Context, sourceID int64, now time.Time) (Item, error) {
	x, err := scanItem(s.pool.QueryRow(ctx, `select `+itemCols+` from items i
		where source_id = $1 and state in ('queued', 'fetching', 'ready') and next_at <= $2
		and not (state = 'ready' and exists (select 1 from items g where g.source_id = i.source_id
			and g.post_id = i.post_id and g.id <> i.id and g.state in ('queued', 'fetching')))
		order by post_id desc, part limit 1`, sourceID, now))
	return x, wrap("next item", err)
}

// Save writes back everything the pipeline changes on an item and clears its
// flight mark: the outcome of the write it was set for is in this very row.
func (s *Store) Save(ctx context.Context, x Item) error {
	x.Transcript = Cap(x.Transcript, 1500)
	_, err := s.pool.Exec(ctx, `update items set state = $2, step = $3, reason = $4, attempts = $5, confidence = $6,
		kind = $7, title = $8, year = $9, season = $10, episode = $11, quality = $12,
		file_name = $13, file_mime = $14, file_size = $15, fingerprint = $16, file_chat = $17, file_msg_id = $18,
		flow_after_id = $19, flow_gate_id = $20, flow_joined = $21, flow_rounds = $22, flow_until = $23,
		transcript = $24, next_at = $25, flow_start_id = $26, post_text = $27, no_forwards = $28, album_ids = $29,
		group_key = $30, crawl_clicked = $31, crawl_pages = $32, variant = $33, flight_step = '', flight_at = null, updated_at = now() where id = $1`,
		x.ID, x.State, x.Step, x.Reason, x.Attempts, x.Confidence, x.Kind, x.Title, x.Year, x.Season, x.Episode, x.Quality,
		x.FileName, x.FileMime, x.FileSize, x.Fingerprint, x.FileChat, x.FileMsgID,
		x.FlowAfterID, x.FlowGateID, x.FlowJoined, x.FlowRounds, x.FlowUntil, x.Transcript, x.NextAt, x.FlowStartID, Cap(x.PostText, 4000), x.NoForwards, albumIDs(x.AlbumIDs),
		x.GroupKey, strs(x.CrawlClicked), x.CrawlPages, x.Variant)
	return wrap("save item", err)
}

// strs is never nil: the column is not null.
func strs(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// albumIDs is never nil: the column is not null.
func albumIDs(ids []int64) []int64 {
	if ids == nil {
		return []int64{}
	}
	return ids
}

// Cap shortens s to at most n bytes without cutting a rune.
func Cap(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}

// Part is a further file of a post, with what is already known about it.
type Part struct {
	PostFile
	Kind, Title, Quality string
	Year, Season         int
	Episode, Confidence  int
	GroupKey             string
}

// AddParts stores further files of a post's bot link as parts of that link,
// numbered after the ones it has. A file already stored (same message) is
// left alone, so reading the bot's chat twice adds nothing.
func (s *Store) AddParts(ctx context.Context, base Item, link int, files []Part) error {
	return s.inTx(ctx, "add parts", func(tx pgx.Tx) error {
		lo := link * PartsPerLink
		var next int
		if err := tx.QueryRow(ctx, `select coalesce(max(part), $3) + 1 from items
			where source_id = $1 and post_id = $2 and part >= $3 and part < $3 + $4`,
			base.SourceID, base.PostID, lo, PartsPerLink).Scan(&next); err != nil {
			return err
		}
		for _, f := range files {
			tag, err := tx.Exec(ctx, `insert into items (source_id, post_id, part, state, step, post_text, file_chat, file_msg_id,
				file_name, file_mime, file_size, fingerprint, bot, bot_start, transcript, no_forwards, album_ids,
				kind, title, year, season, episode, quality, confidence, group_key)
				select $1, $2, $3, 'queued', 'metadata', $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23
				where not exists (select 1 from items where source_id = $1 and post_id = $2 and file_chat = $5 and file_msg_id = $6)
				on conflict (source_id, post_id, part) do nothing`,
				base.SourceID, base.PostID, next, firstNonEmpty(f.Caption, base.PostText), f.Chat, f.MsgID, f.Name, f.Mime, f.Size,
				f.Fingerprint, base.Bot, base.BotStart, base.Transcript, f.NoForwards, albumIDs(f.AlbumIDs),
				f.Kind, f.Title, f.Year, f.Season, f.Episode, f.Quality, f.Confidence, f.GroupKey)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 1 {
				next++
			}
		}
		return nil
	})
}

// LinkFiles says what a bot link of a post already holds: how many files, and
// which source messages they are.
func (s *Store) LinkFiles(ctx context.Context, sourceID, postID int64, link int) (count int, msgs map[int64]bool, err error) {
	rows, err := s.pool.Query(ctx, `select file_msg_id from items where source_id = $1 and post_id = $2
		and part >= $3 and part < $3 + $4 and file_msg_id <> 0`, sourceID, postID, link*PartsPerLink, PartsPerLink)
	if err != nil {
		return 0, nil, wrap("link files", err)
	}
	defer rows.Close()
	msgs = map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return 0, nil, wrap("link files", err)
		}
		msgs[id] = true
	}
	return len(msgs), msgs, wrap("link files", rows.Err())
}

// Requeue puts an item back to work after a person looked: failed items retry,
// uncertain ones are released with the person's acknowledgement. The step is
// kept so finished steps are not redone.
func (s *Store) Requeue(ctx context.Context, id int64) (Item, error) {
	x, err := scanItem(s.pool.QueryRow(ctx, `update items set state = case when step in ('read','classify') then 'queued'
		when step like 'fetch.%' then 'fetching' else 'queued' end, reason = '', attempts = 0,
		flight_step = '', flight_at = null, next_at = now(), updated_at = now()
		where id = $1 and state in ('failed', 'uncertain', 'protected', 'skipped') returning `+itemCols, id))
	return x, wrap("requeue", err)
}

// ItemFilter narrows a listing.
type ItemFilter struct {
	SourceID      int64
	State, Reason string
	Limit, Offset int
}

// Items lists pipeline items, newest first, and the total that match.
func (s *Store) Items(ctx context.Context, f ItemFilter) ([]Item, int, error) {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	where := `($1::bigint = 0 or source_id = $1) and ($2 = '' or state = $2) and ($3 = '' or reason = $3)`
	var total int
	if err := s.pool.QueryRow(ctx, `select count(*) from items where `+where, f.SourceID, f.State, f.Reason).Scan(&total); err != nil {
		return nil, 0, wrap("items", err)
	}
	rows, err := s.pool.Query(ctx, `select `+itemCols+` from items where `+where+` order by id desc limit $4 offset $5`,
		f.SourceID, f.State, f.Reason, f.Limit, f.Offset)
	if err != nil {
		return nil, 0, wrap("items", err)
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		x, err := scanItem(rows)
		if err != nil {
			return nil, 0, wrap("items", err)
		}
		out = append(out, x)
	}
	return out, total, wrap("items", rows.Err())
}

// Counts is the number of items per state.
func (s *Store) Counts(ctx context.Context) (map[string]int, error) {
	rows, err := s.pool.Query(ctx, `select state, count(*) from items group by state`)
	if err != nil {
		return nil, wrap("counts", err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, wrap("counts", err)
		}
		out[st] = n
	}
	return out, wrap("counts", rows.Err())
}

// FixMeta replaces the metadata of an item waiting for review. The title may
// move it to another group.
func (s *Store) FixMeta(ctx context.Context, id int64, m Meta) (Item, error) {
	x, err := scanItem(s.pool.QueryRow(ctx, `update items set kind = $2, title = $3, quality = $4, year = $5, season = $6,
		episode = $7, group_key = $8, confidence = 100, updated_at = now() where id = $1 and state = 'review' returning `+itemCols,
		id, m.Kind, m.Title, m.Quality, m.Year, m.Season, m.Episode, m.GroupKey))
	return x, wrap("fix meta", err)
}

// Meta is what an operator sets on one item.
type Meta struct {
	Kind, Title, Quality string
	Year, Season         int
	Episode              int
	GroupKey             string
}

// Decide moves an item out of review: approve makes it ready to publish,
// reject drops it.
func (s *Store) Decide(ctx context.Context, id int64, approve bool) (Item, error) {
	state, step := StateRejected, "review"
	if approve {
		state, step = StateReady, "publish"
	}
	x, err := scanItem(s.pool.QueryRow(ctx, `update items set state = $2, step = $3, reason = '', next_at = now(), updated_at = now()
		where id = $1 and state = 'review' returning `+itemCols, id, state, step))
	return x, wrap("decide", err)
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
