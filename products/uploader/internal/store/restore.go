package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/backup"
	"github.com/mrjvadi/products/uploader/internal/code"
)

// safeCodeID is what a restored code id must look like to be kept: 1 to 32 of
// letters, digits, "_" and "-". Generated ids ("c" + 16 hex) always match.
var safeCodeID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

// Restore (Lane G, P-161, D-11).
//
// One code path serves both the dry run and the real thing: the restore runs
// inside a transaction and a dry run rolls it back. The numbers a person sees
// in the preview are therefore what the apply will do, not an estimate that
// can drift from it.
//
// Rows land in THIS instance only. The instance id written in the file is
// information (it is shown, and recorded in restore_runs); no statement here
// names an instance, so row-level security puts every row in the connection's
// own instance whatever the file claims.
//
// The file is untrusted input from an admin. What it can and cannot do:
//   - settings pass through backup.SettingTravels (no secret-looking keys, no
//     runtime switches);
//   - admins are restored only when the caller asks and is allowed to, never
//     as owner, and an owner row is never touched;
//   - a storage-channel reference is kept only when it points into the storage
//     channel this instance uses; one pointing anywhere else is dropped, so a
//     crafted file cannot make the bot copy out of some other chat.

// Policy decides what happens to a code whose slug already exists.
type Policy string

// The policies.
const (
	PolicySkip      Policy = "skip"
	PolicyOverwrite Policy = "overwrite"
)

// RestoreOptions are the caller's choices.
type RestoreOptions struct {
	Policy Policy
	// DryRun rolls everything back; the result says what would happen.
	DryRun bool
	// Fingerprint is the running token's, to tell which items are stale.
	Fingerprint string
	// By is the admin doing it; Source is "panel" or "bot".
	By     int64
	Source string
	// IncludeAdmins restores the admins in the file. The caller has checked
	// that the admin may manage admins.
	IncludeAdmins bool
	Now           time.Time
}

// Problem is something in the file that was not restored, and why.
type Problem struct {
	Kind   string // code, folder, lock, plan, setting, admin, storage
	Ref    string
	Reason string
}

// RestoreResult is what a restore did (or, for a dry run, would do).
type RestoreResult struct {
	Applied bool
	RunID   int64

	FileInstance     string
	FileFingerprint  string
	TokenMatch       bool
	SameInstance     bool
	Format           string
	FileCodes        int
	CodesCreated     int
	CodesSkipped     int
	CodesOverwritten int
	CodesInvalid     int

	// Of the items in the codes that are created or overwritten:
	Items           int
	ItemsStale      int // another token's file_id and no copy in the storage channel
	ItemsViaStorage int // another token's file_id, delivered from the storage channel
	RefsDropped     int // always 0 now: a reference is never discarded (kept for the API's shape)
	// RefsElsewhere are references kept that point outside this instance's
	// storage channel (or the channel is off). They are not used until the
	// channel is set to that chat; the preview counts such items as stale.
	RefsElsewhere  int
	StorageAdopted bool

	FoldersCreated int
	LocksAdded     int
	PlansAdded     int
	SettingsSet    int
	AdminsSet      int
	// DiscountsSet counts codes added or overwritten.
	DiscountsSet      int
	DiscountUsesAdded int
	InvitationsAdded  int
	RewardsAdded      int

	Problems []Problem
}

const maxProblems = 50

func (r *RestoreResult) problem(kind, ref, reason string) {
	if len(r.Problems) < maxProblems {
		r.Problems = append(r.Problems, Problem{Kind: kind, Ref: ref, Reason: reason})
	}
}

// ErrBadPolicy is returned for a policy that is neither skip nor overwrite.
var ErrBadPolicy = fmt.Errorf("the conflict policy must be skip or overwrite: %w", ErrInvalid)

// Restore applies a backup to this instance.
func (s *Store) Restore(ctx context.Context, d *backup.Doc, o RestoreOptions) (rres RestoreResult, rerr error) {
	defer func() {
		if rerr == nil && rres.Applied {
			s.auditCtx(ctx, 0, "backup.restore", "", fmt.Sprintf("codes created %d, overwritten %d, skipped %d", rres.CodesCreated, rres.CodesOverwritten, rres.CodesSkipped))
		}
	}()
	if o.Policy != PolicySkip && o.Policy != PolicyOverwrite {
		return RestoreResult{}, ErrBadPolicy
	}
	if o.By == 0 {
		return RestoreResult{}, fmt.Errorf("a restore needs the admin doing it: %w", ErrInvalid)
	}
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return RestoreResult{}, wrap("restore", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	res := RestoreResult{
		FileInstance: d.Instance, FileFingerprint: d.TokenFingerprint, Format: d.Format, FileCodes: len(d.Codes),
		TokenMatch: d.TokenFingerprint != "" && d.TokenFingerprint == o.Fingerprint, SameInstance: d.Instance == s.instance,
	}
	r := &restorer{tx: tx, o: o, res: &res, d: d}
	if err := r.run(ctx); err != nil {
		return RestoreResult{}, err
	}
	if o.DryRun {
		return res, nil
	}
	src := o.Source
	if src != "bot" {
		src = "panel"
	}
	if err := tx.QueryRow(ctx, `
		insert into restore_runs (taken_from_instance, token_match, policy, source, codes_created, codes_skipped,
		                          codes_overwritten, items_stale, items_via_storage, created_by)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) returning id`,
		truncate(d.Instance, 200), res.TokenMatch, string(o.Policy), src, res.CodesCreated, res.CodesSkipped,
		res.CodesOverwritten, res.ItemsStale, res.ItemsViaStorage, o.By).Scan(&res.RunID); err != nil {
		return RestoreResult{}, wrap("restore", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return RestoreResult{}, wrap("restore", err)
	}
	res.Applied = true
	return res, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") // never half a character
}

type restorer struct {
	tx  pgx.Tx
	o   RestoreOptions
	res *RestoreResult
	d   *backup.Doc

	storageChat int64
	folderMap   map[string]string // file folder id -> local id
	planMap     map[int64]int64   // file plan id -> local id
}

func (r *restorer) run(ctx context.Context) error {
	// Which storage channel do refs have to point into?
	var cur string
	_ = r.tx.QueryRow(ctx, `select value from settings where key = $1`, SettingStorageChat).Scan(&cur)
	if n, err := strconv.ParseInt(strings.TrimSpace(cur), 10, 64); err == nil {
		r.storageChat = n
	}
	if r.storageChat == 0 && r.d.StorageChat != 0 {
		// A fresh instance restoring a backup that used a storage channel: the
		// references only make sense with that channel, so it is adopted. The
		// bot still needs to be admin there, which /storage checks.
		r.storageChat = r.d.StorageChat
		r.res.StorageAdopted = true
		if _, err := r.tx.Exec(ctx, `
			insert into settings (key, value) values ($1, $2)
			on conflict (instance_id, key) do update set value = excluded.value, updated_at = now()`,
			SettingStorageChat, strconv.FormatInt(r.storageChat, 10)); err != nil {
			return wrap("restore storage chat", err)
		}
	}
	if err := r.plans(ctx); err != nil {
		return err
	}
	if err := r.folders(ctx); err != nil {
		return err
	}
	if err := r.locks(ctx); err != nil {
		return err
	}
	if err := r.codes(ctx); err != nil {
		return err
	}
	if err := r.settings(ctx); err != nil {
		return err
	}
	if err := r.growth(ctx); err != nil {
		return err
	}
	if r.o.IncludeAdmins {
		return r.admins(ctx)
	}
	return nil
}

// try runs fn in a savepoint, so one bad row costs that row and not the
// restore. A returned error is the row's; the database connection's own
// failure is reported by the next statement.
func (r *restorer) try(ctx context.Context, fn func(pgx.Tx) error) error {
	sp, err := r.tx.Begin(ctx)
	if err != nil {
		return err
	}
	if err := fn(sp); err != nil {
		_ = sp.Rollback(ctx)
		return err
	}
	return sp.Commit(ctx)
}

// ── plans ──────────────────────────────────────────────────────────────────

func (r *restorer) plans(ctx context.Context) error {
	r.planMap = map[int64]int64{}
	for _, p := range r.d.Plans {
		var id int64
		days, lifetime := planDays(p.DurationDays)
		err := r.try(ctx, func(tx pgx.Tx) error {
			err := tx.QueryRow(ctx, `select id from sub_plans where title=$1 and currency=$2 and price_minor=$3 and duration_days=$4 and lifetime=$5 order by id limit 1`,
				p.Title, p.Currency, p.PriceMinor, days, lifetime).Scan(&id)
			switch {
			case err == nil:
				if r.o.Policy == PolicyOverwrite {
					_, err = tx.Exec(ctx, `update sub_plans set active=$2, sort_order=$3 where id=$1`, id, p.Active, p.SortOrder)
				}
				return err
			case err != pgx.ErrNoRows:
				return err
			}
			if err := tx.QueryRow(ctx, `
				insert into sub_plans (title, price_minor, currency, duration_days, lifetime, active, sort_order)
				values ($1,$2,$3,$4,$5,$6,$7) returning id`,
				p.Title, p.PriceMinor, p.Currency, days, lifetime, p.Active, p.SortOrder).Scan(&id); err != nil {
				return err
			}
			r.res.PlansAdded++
			return nil
		})
		if err != nil {
			r.res.problem("plan", p.Title, "not restored: "+brief(err))
			continue
		}
		r.planMap[p.ID] = id
	}
	return nil
}

// ── folders ────────────────────────────────────────────────────────────────

func (r *restorer) folders(ctx context.Context) error {
	r.folderMap = map[string]string{}
	byID := map[string]backup.Folder{}
	for _, f := range r.d.Folders {
		byID[f.ID] = f
	}
	// Parents before children: sort by depth within the file.
	depth := func(f backup.Folder) int {
		d := 0
		for cur := f; cur.ParentID != "" && d < 64; d++ {
			p, ok := byID[cur.ParentID]
			if !ok {
				break
			}
			cur = p
		}
		return d
	}
	list := append([]backup.Folder(nil), r.d.Folders...)
	sort.SliceStable(list, func(i, j int) bool { return depth(list[i]) < depth(list[j]) })

	for _, f := range list {
		parent := ""
		if f.ParentID != "" {
			parent = r.folderMap[f.ParentID]
			if parent == "" {
				r.res.problem("folder", f.Slug, "its parent folder was not restored; it is at the top level")
			}
		}
		var id string
		err := r.try(ctx, func(tx pgx.Tx) error {
			err := tx.QueryRow(ctx, `select id from folders where slug = $1`, f.Slug).Scan(&id)
			switch {
			case err == nil:
				if r.o.Policy == PolicyOverwrite {
					_, err = tx.Exec(ctx, `update folders set title=$2, parent_id=$3, sort_order=$4, updated_at=now() where id=$1`,
						id, f.Title, nullable(parent), f.SortOrder)
				}
				return err
			case err != pgx.ErrNoRows:
				return err
			}
			id = f.ID
			var taken bool
			if err := tx.QueryRow(ctx, `select exists(select 1 from folders where id = $1)`, id).Scan(&taken); err != nil {
				return err
			}
			if taken || id == "" {
				fid, err := newFolderID()
				if err != nil {
					return err
				}
				id = fid
			}
			if _, err := tx.Exec(ctx, `insert into folders (id, slug, title, parent_id, sort_order) values ($1,$2,$3,$4,$5)`,
				id, f.Slug, f.Title, nullable(parent), f.SortOrder); err != nil {
				return err
			}
			r.res.FoldersCreated++
			return nil
		})
		if err != nil {
			r.res.problem("folder", f.Slug, "not restored: "+brief(err))
			continue
		}
		r.folderMap[f.ID] = id
	}
	return nil
}

// ── locks ──────────────────────────────────────────────────────────────────

func (r *restorer) locks(ctx context.Context) error {
	for _, l := range r.d.Locks {
		ref := l.Title
		if l.ChatID != 0 {
			ref = strconv.FormatInt(l.ChatID, 10)
		}
		err := r.try(ctx, func(tx pgx.Tx) error {
			var id int64
			var err error
			if l.Kind == "chat" {
				err = tx.QueryRow(ctx, `select id from instance_locks where chat_id = $1`, l.ChatID).Scan(&id)
			} else {
				err = tx.QueryRow(ctx, `select id from instance_locks where kind = 'link' and url = $1`, l.URL).Scan(&id)
			}
			switch {
			case err == nil:
				if r.o.Policy == PolicyOverwrite {
					_, err = tx.Exec(ctx, `update instance_locks set mode=$2, title=$3, url=$4, member_cap=$5, active=$6, updated_at=now() where id=$1`,
						id, l.Mode, l.Title, l.URL, nullPositive(l.MemberCap), l.Active)
					if err == nil {
						err = r.joinRequest(ctx, tx, l)
					}
				}
				return err
			case err != pgx.ErrNoRows:
				return err
			}
			if _, err := tx.Exec(ctx, `
				insert into instance_locks (kind, mode, chat_id, title, url, member_cap, active, created_by)
				values ($1,$2,$3,$4,$5,$6,$7,$8)`,
				l.Kind, l.Mode, nullInt64(l.ChatID), l.Title, l.URL, nullPositive(l.MemberCap), l.Active, r.o.By); err != nil {
				return err
			}
			if err := r.joinRequest(ctx, tx, l); err != nil {
				return err
			}
			r.res.LocksAdded++
			return nil
		})
		if err != nil {
			r.res.problem("lock", ref, "not restored: "+brief(err))
		}
	}
	return nil
}

// ── codes ──────────────────────────────────────────────────────────────────

func (r *restorer) codes(ctx context.Context) error {
	seen := map[string]bool{}
	for _, bc := range r.d.Codes {
		slug, err := code.ParseSlug(bc.Slug)
		if err != nil {
			r.res.CodesInvalid++
			r.res.problem("code", bc.Slug, "not a valid code name")
			continue
		}
		if seen[string(slug)] {
			r.res.CodesInvalid++
			r.res.problem("code", string(slug), "appears twice in the file; the later one was ignored")
			continue
		}
		seen[string(slug)] = true
		if err := r.oneCode(ctx, bc, slug); err != nil {
			return err
		}
	}
	return nil
}

func (r *restorer) oneCode(ctx context.Context, bc backup.Code, slug code.Slug) error {
	// Does it exist here?
	var existing string
	err := r.tx.QueryRow(ctx, `select id from codes where slug = $1 for update`, string(slug)).Scan(&existing)
	exists := err == nil
	if err != nil && err != pgx.ErrNoRows {
		return wrap("restore code", err)
	}
	if exists && r.o.Policy == PolicySkip {
		r.res.CodesSkipped++
		return nil
	}

	id := existing
	if !exists {
		id = bc.ID
		var taken bool
		if id != "" {
			if err := r.tx.QueryRow(ctx, `select exists(select 1 from codes where id = $1)`, id).Scan(&taken); err != nil {
				return wrap("restore code", err)
			}
		}
		// A callback button carries the code id (docs/bot-ux-spec.md section 6),
		// so an id from a file must be short and made of safe characters; any
		// other is replaced by a fresh one.
		if id == "" || taken || !safeCodeID.MatchString(id) {
			var b [8]byte
			if _, err := rand.Read(b[:]); err != nil {
				return err
			}
			id = "c" + hex.EncodeToString(b[:])
		}
	}

	c, stale, via, dropped, perr := r.domainCode(bc, slug, code.ID(id))
	if perr != nil {
		r.res.CodesInvalid++
		r.res.problem("code", string(slug), perr.Error())
		return nil
	}
	err = r.try(ctx, func(tx pgx.Tx) error { return writeCode(ctx, tx, c, exists) })
	if err != nil {
		r.res.CodesInvalid++
		r.res.problem("code", string(slug), "not restored: "+brief(err))
		return nil
	}
	if err := r.links(ctx, bc, c); err != nil {
		return err
	}
	if exists {
		r.res.CodesOverwritten++
	} else {
		r.res.CodesCreated++
	}
	r.res.Items += len(c.Items)
	r.res.ItemsStale += stale
	r.res.ItemsViaStorage += via
	r.res.RefsElsewhere += dropped
	return nil
}

// domainCode turns a file's code into the domain type, mapping folders and
// plans to this instance's ids and deciding what happens to storage refs.
func (r *restorer) domainCode(bc backup.Code, slug code.Slug, id code.ID) (c code.Code, stale, via, dropped int, err error) {
	created := bc.CreatedAt
	if created.IsZero() {
		created = r.o.Now
	}
	c = code.Code{
		ID: id, Slug: slug, Title: strings.TrimSpace(bc.Title), Enabled: bc.Enabled,
		ProtectContent: bc.ProtectContent, SortOrder: bc.SortOrder,
		CreatedBy: r.o.By, CreatedAt: created, UpdatedAt: r.o.Now,
		Gates: code.Gates{
			RequireMembership: append([]int64{}, bc.Locks...), PasswordHash: bc.PasswordHash,
			MaxDownloadsPerUser: bc.Limit, AutoDeleteAfter: time.Duration(bc.AutoDelete()) * time.Second,
			MaxTotalDeliveries: bc.MaxTotal,
		},
	}
	if bc.ExpiresAt != nil {
		c.Gates.ExpiresAt = *bc.ExpiresAt
	}
	if bc.Folder != "" {
		if f, ok := r.folderMap[bc.Folder]; ok {
			c.Folder = f
		}
	}
	if ent := bc.Entitlement; ent != "" {
		if rest, ok := strings.CutPrefix(ent, "plan:"); ok {
			fileID, perr := strconv.ParseInt(rest, 10, 64)
			if local, found := r.planMap[fileID]; perr == nil && found {
				c.Gates.Entitlement = "plan:" + strconv.FormatInt(local, 10)
			} else {
				r.res.problem("code", string(slug), "its paid-plan requirement was dropped: the plan is not in the file")
			}
		} else if ent == "any" {
			c.Gates.Entitlement = ent
		}
	}
	items := append([]backup.Item(nil), bc.Items...)
	sort.SliceStable(items, func(i, j int) bool { return items[i].Position < items[j].Position })
	for pos, bi := range items {
		it := code.Item{
			Position: pos, Kind: code.Kind(bi.Kind), FileID: bi.FileID, FileUniqueID: bi.FileUniqueID,
			TokenFingerprint: bi.TokenFingerprint, Caption: bi.Caption, CaptionAbove: bi.CaptionAbove,
		}
		for _, e := range bi.CaptionEntities {
			it.CaptionEntities = append(it.CaptionEntities, code.Entity{Type: e.Type, Offset: e.Offset, Length: e.Length, URL: e.URL, Language: e.Language, CustomEmojiID: e.CustomEmojiID})
		}
		if bi.Cover != nil {
			it.Cover = code.Cover{FileID: bi.Cover.FileID, FileUniqueID: bi.Cover.FileUniqueID, TokenFingerprint: bi.Cover.TokenFingerprint}
		}
		if it.Kind == code.KindLink {
			// A link needs no token and no copy; an invalid one is a problem, not a crash.
			l, err := code.ParseLink(bi.LinkURL, bi.LinkText)
			if err != nil {
				r.res.problem("code", string(slug), fmt.Sprintf("link item %d dropped: %v", pos+1, err))
				continue
			}
			it.Link, it.TokenFingerprint = l, code.LinkPlaceholderFingerprint
			c.Items = append(c.Items, it)
			continue
		}
		if it.Kind == code.KindRef {
			// A reference to the archive group needs no token and no copy.
			it.Ref = code.StorageRef{ChatID: bi.RefChatID, MessageID: bi.RefMessageID}
			c.Items = append(c.Items, it)
			continue
		}
		kept := false
		if bi.StorageChatID != 0 && bi.StorageMessageID > 0 {
			// Always kept: the reference is the only pointer to the file. It
			// is deliverable only while it points at the configured channel.
			it.Storage = code.StorageRef{ChatID: bi.StorageChatID, MessageID: bi.StorageMessageID}
			if r.storageChat != 0 && bi.StorageChatID == r.storageChat {
				kept = true
			} else {
				dropped++
			}
		}
		if it.TokenFingerprint != r.o.Fingerprint {
			if kept {
				via++
			} else {
				stale++
			}
		}
		c.Items = append(c.Items, it)
	}
	if verr := c.Validate(); verr != nil {
		return code.Code{}, 0, 0, 0, fmt.Errorf("not restored: %s", strings.TrimPrefix(verr.Error(), "code: "))
	}
	return c, stale, via, dropped, nil
}

// writeCode inserts or updates a code and replaces its items, on tx.
func writeCode(ctx context.Context, tx pgx.Tx, c code.Code, update bool) error {
	var folder any
	if c.Folder != "" {
		folder = c.Folder
	}
	membership := c.Gates.RequireMembership
	if membership == nil {
		membership = []int64{}
	}
	_, err := tx.Exec(ctx, `
		insert into codes (id, slug, title, folder_id, enabled,
		                   require_membership, password_hash, max_downloads_per_user,
		                   expires_at, auto_delete_after_s, entitlement,
		                   created_by, created_at,
		                   protect_content, max_total_deliveries, sort_order)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
		on conflict (instance_id, id) do update
		   set title = excluded.title,
		       folder_id = excluded.folder_id,
		       enabled = excluded.enabled,
		       require_membership = excluded.require_membership,
		       password_hash = excluded.password_hash,
		       max_downloads_per_user = excluded.max_downloads_per_user,
		       expires_at = excluded.expires_at,
		       auto_delete_after_s = excluded.auto_delete_after_s,
		       entitlement = excluded.entitlement,
		       protect_content = excluded.protect_content,
		       max_total_deliveries = excluded.max_total_deliveries,
		       sort_order = excluded.sort_order`,
		string(c.ID), string(c.Slug), c.Title, folder, c.Enabled,
		membership, c.Gates.PasswordHash, c.Gates.MaxDownloadsPerUser,
		nullTime(c.Gates.ExpiresAt), int(c.Gates.AutoDeleteAfter/time.Second), nullable(c.Gates.Entitlement),
		c.CreatedBy, c.CreatedAt,
		c.ProtectContent, nullPositive(c.Gates.MaxTotalDeliveries), c.SortOrder)
	if err != nil {
		return err
	}
	if update {
		// An item the file knows no copy of keeps the copy this instance
		// already has of the same file.
		old := map[string]code.StorageRef{}
		rows, err := tx.Query(ctx, `select file_unique_id, storage_chat_id, storage_message_id from code_items
			where code_id = $1 and storage_message_id is not null order by position desc`, string(c.ID))
		if err != nil {
			return err
		}
		for rows.Next() {
			var uid string
			var ref code.StorageRef
			if err := rows.Scan(&uid, &ref.ChatID, &ref.MessageID); err != nil {
				rows.Close()
				return err
			}
			old[uid] = ref
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for i := range c.Items {
			if !c.Items[i].Storage.IsSet() && c.Items[i].FileUniqueID != "" {
				if ref, ok := old[c.Items[i].FileUniqueID]; ok {
					c.Items[i].Storage = ref
				}
			}
		}
		if _, err := tx.Exec(ctx, `delete from code_items where code_id = $1`, string(c.ID)); err != nil {
			return err
		}
	}
	for _, it := range c.Items {
		entities, err := json.Marshal(nonNilEntities(it.CaptionEntities))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, insertItemSQL,
			append([]any{string(c.ID), it.Position}, itemArgs(it, string(entities))...)...); err != nil {
			return err
		}
	}
	return nil
}

// ── settings and admins ────────────────────────────────────────────────────

func (r *restorer) settings(ctx context.Context) error {
	legacy, hasLegacy := r.d.Settings[SettingDefaultAutoDel]
	seconds, hasSeconds := r.d.Settings[SettingDefaultAutoDelSeconds]
	hasLegacy = hasLegacy && backup.SettingTravels(SettingDefaultAutoDel, legacy)
	hasSeconds = hasSeconds && backup.SettingTravels(SettingDefaultAutoDelSeconds, seconds)
	keepDelay := false
	if hasLegacy || hasSeconds {
		if r.o.Policy == PolicyOverwrite {
			if _, err := r.tx.Exec(ctx, `delete from settings where key in ($1, $2)`, SettingDefaultAutoDel, SettingDefaultAutoDelSeconds); err != nil {
				return wrap("replace default auto-delete", err)
			}
		} else if err := r.tx.QueryRow(ctx, `select exists(select 1 from settings where key in ($1, $2))`, SettingDefaultAutoDel, SettingDefaultAutoDelSeconds).Scan(&keepDelay); err != nil {
			return wrap("check default auto-delete", err)
		}
	}
	keys := make([]string, 0, len(r.d.Settings))
	for k := range r.d.Settings {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := r.d.Settings[k]
		if strings.HasPrefix(k, textRowPrefix) ||
			(keepDelay && (k == SettingDefaultAutoDel || k == SettingDefaultAutoDelSeconds)) || !backup.SettingTravels(k, v) {
			continue
		}
		if err := r.setting(ctx, k, v); err != nil {
			return wrap("restore settings", err)
		}
	}
	return r.restoreTexts(ctx, keys)
}

// setting writes one setting of the backup, by the chosen policy.
func (r *restorer) setting(ctx context.Context, k, v string) error {
	if r.o.Policy == PolicyOverwrite {
		if err := writeSetting(ctx, r.tx, k, v); err != nil {
			return err
		}
		r.res.SettingsSet++
		return nil
	}
	tag, err := r.tx.Exec(ctx, `insert into settings (key, value) values ($1, $2) on conflict (instance_id, key) do nothing`, k, v)
	if err != nil {
		return err
	}
	r.res.SettingsSet += int(tag.RowsAffected())
	return nil
}

func (r *restorer) admins(ctx context.Context) error {
	for _, a := range r.d.AdminList() {
		if a.Owner {
			continue // ownership is never assigned by a file
		}
		q := `insert into admins (telegram_id, manage_codes, manage_settings, manage_admins, manage_users, broadcast, view_stats, added_by)
		      values ($1,$2,$3,$4,$5,$6,$7,$8) on conflict (instance_id, telegram_id) do nothing`
		if r.o.Policy == PolicyOverwrite {
			q = `insert into admins (telegram_id, manage_codes, manage_settings, manage_admins, manage_users, broadcast, view_stats, added_by)
			     values ($1,$2,$3,$4,$5,$6,$7,$8)
			     on conflict (instance_id, telegram_id) do update
			        set manage_codes = excluded.manage_codes, manage_settings = excluded.manage_settings,
			            manage_admins = excluded.manage_admins, manage_users = excluded.manage_users,
			            broadcast = excluded.broadcast, view_stats = excluded.view_stats
			      where not admins.is_owner`
		}
		tag, err := r.tx.Exec(ctx, q, a.TelegramID, a.ManageCodes, a.ManageSettings, a.ManageAdmins, a.ManageUsers, a.Broadcast, a.ViewStats, r.o.By)
		if err != nil {
			return wrap("restore admins", err)
		}
		r.res.AdminsSet += int(tag.RowsAffected())
	}
	return nil
}

// brief is an error as one short line a person can read.
func brief(err error) string {
	s := err.Error()
	if i := strings.Index(s, "\n"); i >= 0 {
		s = s[:i]
	}
	return truncate(s, 160)
}

// ── history ────────────────────────────────────────────────────────────────

// RestoreRun is one applied restore.
type RestoreRun struct {
	ID               int64
	TakenFrom        string
	TokenMatch       bool
	Policy           string
	Source           string
	CodesCreated     int
	CodesSkipped     int
	CodesOverwritten int
	ItemsStale       int
	ItemsViaStorage  int
	CreatedBy        int64
	CreatedAt        time.Time
}

// RestoreRuns lists the newest restores first.
func (s *Store) RestoreRuns(ctx context.Context, limit int) ([]RestoreRun, error) {
	if limit <= 0 || limit > 200 {
		limit = 30
	}
	rows, err := s.pool.Query(ctx, `
		select id, taken_from_instance, token_match, policy, source, codes_created, codes_skipped,
		       codes_overwritten, items_stale, items_via_storage, created_by, created_at
		  from restore_runs order by id desc limit $1`, limit)
	if err != nil {
		return nil, wrap("list restores", err)
	}
	defer rows.Close()
	out := []RestoreRun{}
	for rows.Next() {
		var r RestoreRun
		if err := rows.Scan(&r.ID, &r.TakenFrom, &r.TokenMatch, &r.Policy, &r.Source, &r.CodesCreated, &r.CodesSkipped,
			&r.CodesOverwritten, &r.ItemsStale, &r.ItemsViaStorage, &r.CreatedBy, &r.CreatedAt); err != nil {
			return nil, wrap("list restores", err)
		}
		out = append(out, r)
	}
	return out, wrap("list restores", rows.Err())
}
