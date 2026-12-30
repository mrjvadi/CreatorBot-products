package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrTrialUsed: the customer has had every trial they may have.
var ErrTrialUsed = errors.New("store: no free trial left for this customer")

// TrialClaim is a trial that is being made: the panel account it may have
// created is remembered, so an abandoned one can be cleaned up.
type TrialClaim struct {
	ID       int64
	UserID   int64
	PanelID  int
	Username string
}

// ClaimTrial reserves one of the customer's trials. Concurrent claims of one
// customer queue on their row, so no more than limit are ever held.
func (s *Store) ClaimTrial(ctx context.Context, user int64, limit int) (int64, error) {
	var id int64
	err := s.inTx(ctx, "claim trial", func(tx pgx.Tx) error {
		var found int64
		if err := tx.QueryRow(ctx, `select telegram_id from users where telegram_id = $1 for update`, user).Scan(&found); err != nil {
			return err
		}
		var held int
		if err := tx.QueryRow(ctx, `select count(*) from trial_claims where user_id = $1`, user).Scan(&held); err != nil {
			return err
		}
		if held >= limit {
			return ErrTrialUsed
		}
		return tx.QueryRow(ctx, `insert into trial_claims (user_id) values ($1) returning id`, user).Scan(&id)
	})
	return id, err
}

// TrialsHeld counts the trials the customer has had or is being given.
func (s *Store) TrialsHeld(ctx context.Context, user int64) (int, error) {
	var held int
	err := s.pool.QueryRow(ctx, `select count(*) from trial_claims where user_id = $1`, user).Scan(&held)
	return held, wrap("trials held", err)
}

// NoteTrialAccount records which account the claim is about to create.
func (s *Store) NoteTrialAccount(ctx context.Context, claim int64, panelID int, username string) error {
	tag, err := s.pool.Exec(ctx, `update trial_claims set panel_id = $2, username = $3 where id = $1 and service_id is null`, claim, panelID, username)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return wrap("note trial account", err)
}

// ReleaseTrial gives a claim that made nothing back.
func (s *Store) ReleaseTrial(ctx context.Context, claim int64) error {
	_, err := s.pool.Exec(ctx, `delete from trial_claims where id = $1 and service_id is null`, claim)
	return wrap("release trial", err)
}

// RecordTrialService writes the trial's service and closes its claim in one
// transaction; ErrNotFound means the claim was given back meanwhile and
// nothing was written.
func (s *Store) RecordTrialService(ctx context.Context, claim int64, in NewService) (Service, error) {
	in.Trial = true
	var id int64
	err := s.inTx(ctx, "record trial", func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, insertServiceSQL, in.args()...).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, linkConfigsSQL, id, in.ConfigIDs); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `update trial_claims set service_id = $2 where id = $1 and service_id is null`, claim, id)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return err
	})
	if err != nil {
		return Service{}, err
	}
	return s.Service(ctx, id)
}

// StaleTrialClaims lists claims that have made nothing for at least minAge (by
// the database's clock).
func (s *Store) StaleTrialClaims(ctx context.Context, minAge time.Duration) ([]TrialClaim, error) {
	rows, err := s.pool.Query(ctx, `select id, user_id, coalesce(panel_id, 0), username from trial_claims
		where service_id is null and created_at <= now() - make_interval(secs => $1) order by id limit 100`, minAge.Seconds())
	if err != nil {
		return nil, wrap("stale trials", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[TrialClaim])
	return out, wrap("stale trials", err)
}
