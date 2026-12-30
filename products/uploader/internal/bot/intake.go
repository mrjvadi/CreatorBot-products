package bot

import (
	"context"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/grouping"
	"github.com/mrjvadi/products/uploader/internal/postimport"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Bringing files in: a range of channel posts (intake_import*.go) and files
// that arrive together (intake_group.go). Both keep their work in the
// database and are advanced by RunIntake, so a restart continues them.

type intakeStore interface {
	postimport.Store
	CreateImport(ctx context.Context, j postimport.Job) (postimport.Job, error)
	Import(ctx context.Context, id int64) (postimport.Job, error)
	PendingImport(ctx context.Context) (postimport.Job, bool, error)
	CancelImport(ctx context.Context, id int64) error
	SetImportProgress(ctx context.Context, id, msg int64) error
	MarkImportReported(ctx context.Context, id int64) error

	CollectFile(ctx context.Context, user int64, m tg.Message, due time.Time) error
	HoldBatches(ctx context.Context, due time.Time) error
	Batch(ctx context.Context, id int64) (grouping.Batch, error)
	DueBatch(ctx context.Context, now time.Time) (grouping.Batch, bool, error)
	CloseBatch(ctx context.Context, id int64) error
	ShowBatch(ctx context.Context, id, msg int64) error
	DelayBatch(ctx context.Context, id int64, due time.Time) error
	ChooseBatch(ctx context.Context, id, user int64, c grouping.Choice, now time.Time) error
	DropBatch(ctx context.Context, id, user int64) error
	FinishBatch(ctx context.Context, id int64) error
}

var _ intakeStore = (*store.Store)(nil)

// intakeEvery is how often waiting work is looked at. The pace of an import is
// set per job, not by this.
const intakeEvery = 500 * time.Millisecond

// RunIntake advances imports and grouping until ctx ends.
func (b *Bot) RunIntake(ctx context.Context) {
	b.holdBatches(ctx)
	t := time.NewTicker(intakeEvery)
	defer t.Stop()
	for {
		b.stepIntake(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (b *Bot) holdBatches(ctx context.Context) {
	s, ok := storeAs[intakeStore](b)
	if !ok {
		return
	}
	if err := s.HoldBatches(ctx, b.now().Add(b.groupWindow(ctx))); err != nil {
		b.log.Warn("hold batches", "err", err)
	}
}

func (b *Bot) stepIntake(ctx context.Context) {
	s, ok := storeAs[intakeStore](b)
	if !ok {
		return
	}
	b.stepImport(ctx, s)
	b.stepBatch(ctx, s)
}
