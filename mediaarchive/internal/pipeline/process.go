package pipeline

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/mediaarchive/internal/parse"
	"github.com/mrjvadi/mediaarchive/internal/store"
	"github.com/mrjvadi/mediaarchive/internal/tg"
)

// process advances one item by one step.
func (w *Worker) process(ctx context.Context, src store.Source, tgx Telegram, it store.Item) {
	if strings.HasPrefix(it.FlightStep, "nav:") {
		// A button press never reported back. It is counted as made.
		w.recoverPress(ctx, it)
		return
	}
	if it.FlightStep != "" {
		// A write of this item never reported back: it may have happened.
		w.uncertain(ctx, src, it, it.FlightStep)
		return
	}
	if it.NoForwards && (it.Step == "metadata" || it.Step == "publish") {
		// Telegram says the content is protected: never try to forward it.
		w.park(ctx, it, store.StateProtected, ReasonProtected)
		return
	}
	switch {
	case it.Step == store.StepReclassify:
		w.reclassify(ctx, src, tgx, it)
	case it.Step == "metadata":
		w.metadata(ctx, it)
	case it.Step == "publish":
		w.publish(ctx, src, tgx, it)
	case strings.HasPrefix(it.Step, "fetch."):
		w.fetch(ctx, src, tgx, it)
	default:
		w.log.Error("item at an unknown step", "item", it.ID, "step", it.Step)
		w.park(ctx, it, store.StateFailed, "unknown_step")
	}
}

// metadata parses title, kind and numbers; a result the parser is unsure of
// waits for a person.
func (w *Worker) metadata(ctx context.Context, it store.Item) {
	applyMeta(&it, parse.Best(it.FileName, it.PostText))
	applyHint(&it)
	if it.Confidence < parse.MinConfidence {
		it.State, it.Step, it.Reason = store.StateReview, "metadata", ReasonLowConfidence
	} else {
		it.State, it.Step, it.Reason = store.StateReady, "publish", ""
	}
	w.save(ctx, it)
}

// applyMeta copies what the parser found into the item and files it under its
// title group. A title the parser is unsure of (or that names nothing) groups
// with the files of its own post, so a person names that post once; the title
// they give then moves the group to its real one.
func applyMeta(it *store.Item, m parse.Meta) {
	it.Kind, it.Title, it.Year, it.Season, it.Episode, it.Quality = m.Kind, m.Title, m.Year, m.Season, m.Episode, m.Quality
	it.Confidence = m.Confidence
	it.GroupKey = parse.GroupKey(m.Kind, m.Title, m.Year)
	if it.GroupKey == "" || m.Confidence < parse.MinConfidence {
		it.GroupKey = store.UntitledKey(it.SourceID, it.PostID)
	}
}

// park ends automatic work on an item with a state and reason.
func (w *Worker) park(ctx context.Context, it store.Item, state, reason string) {
	it.State, it.Reason = state, reason
	w.save(ctx, it)
}

func (w *Worker) save(ctx context.Context, it store.Item) {
	if err := w.st.Save(ctx, it); err != nil {
		w.log.Error("save item", "item", it.ID, "err", err)
	}
}

// clearFlight drops an item's in-flight mark after a write that certainly did
// not happen.
func (w *Worker) clearFlight(ctx context.Context, it store.Item) {
	if err := w.st.ClearFlight(ctx, it.ID); err != nil {
		w.log.Error("clear flight", "item", it.ID, "err", err)
	}
}

// uncertain parks an item whose write may have happened and tells the
// operator once per source.
func (w *Worker) uncertain(ctx context.Context, src store.Source, it store.Item, step string) {
	if err := w.st.MarkUncertain(ctx, it.ID, ReasonUncertainPrefix+step); err != nil {
		w.log.Error("mark uncertain", "item", it.ID, "err", err)
	}
	msg := "an item's " + step + " may or may not have happened; it is not repeated: check it in the panel"
	if first, err := w.st.NoteOnce(ctx, src.ID, msg); err == nil && first {
		w.log.Error("operator action needed", "source", src.ID, "item", it.ID, "step", step)
	}
}

// itemSpecific says a failure is about this one item, not about the source or
// the account, so it does not count against the source.
func itemSpecific(code string) bool {
	switch code {
	case tg.CodeNotFound, "invalid_input", "unsupported", tg.CodeTelegram, tg.CodePolicyRefused:
		return true
	}
	return false
}

// itemFail handles a failure that certainly changed nothing: wait out a flood,
// give up on an item-specific failure, otherwise retry with backoff.
func (w *Worker) itemFail(ctx context.Context, src store.Source, it store.Item, err error, onPolicy string) {
	if d, ok := tg.IsFlood(err); ok {
		w.floodPause(ctx, src.ID, d)
		return
	}
	code := errText(err)
	var te *tg.Error
	errors.As(err, &te)
	if te != nil && itemSpecific(te.Code) {
		reason := "error:" + code
		if te.Code == tg.CodePolicyRefused && onPolicy != "" {
			reason = onPolicy
		}
		w.park(ctx, it, store.StateFailed, reason)
		return
	}
	w.sourceError(ctx, src, "item step "+it.Step, err)
	it.Attempts++
	if it.Attempts >= w.cfg.MaxAttempts {
		w.park(ctx, it, store.StateFailed, "error:"+code)
		return
	}
	it.NextAt = w.now().Add(w.cfg.Backoff * time.Duration(it.Attempts))
	w.save(ctx, it)
}

// writeFail handles a failed Telegram write, the one place that decides
// whether it may have happened.
func (w *Worker) writeFail(ctx context.Context, src store.Source, it store.Item, step string, err error, onPolicy string) {
	if tg.MaybeExecuted(err) {
		w.uncertain(ctx, src, it, step)
		return
	}
	w.clearFlight(ctx, it)
	w.itemFail(ctx, src, it, err, onPolicy)
}

// begin sets the in-flight mark. It returns false when the write must not be
// made (a mark was already there: the earlier call's fate is unknown).
func (w *Worker) begin(ctx context.Context, src store.Source, it store.Item, step string) bool {
	f, err := w.st.BeginFlight(ctx, it.ID, step, w.now())
	switch {
	case err != nil:
		w.log.Error("begin flight", "item", it.ID, "err", err)
		return false
	case f == store.FlightUncertain:
		w.uncertain(ctx, src, it, step)
		return false
	}
	return true
}

func itoa(n int) string { return strconv.Itoa(n) }
