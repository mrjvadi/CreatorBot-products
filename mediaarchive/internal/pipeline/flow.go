package pipeline

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/mrjvadi/mediaarchive/internal/parse"
	"github.com/mrjvadi/mediaarchive/internal/store"
	"github.com/mrjvadi/mediaarchive/internal/tg"
)

// maxGates bounds how many "join first" rounds a bot may put us through.
const maxGates = 3

// maxFiles bounds how many files one bot link may yield, and botRead how many
// of the bot's messages one look at the conversation reads.
const (
	maxFiles = 80
	botRead  = 100
)

// note appends a line to the item's short transcript. Lines never carry a
// link or message text.
func note(it *store.Item, line string) {
	if it.Transcript != "" {
		it.Transcript += "; "
	}
	it.Transcript += line
}

// fetch runs one step of the bot flow: start, wait, join, click, collect.
func (w *Worker) fetch(ctx context.Context, src store.Source, tgx Telegram, it store.Item) {
	if it.FlowUntil == nil {
		u := w.now().Add(w.cfg.FlowTimeout)
		it.FlowUntil = &u
	}
	if w.now().After(*it.FlowUntil) {
		note(&it, "timeout")
		if it.FileMsgID != 0 {
			w.endCrawl(ctx, it) // the file in hand is good; what was not reached is not taken
			return
		}
		w.park(ctx, it, store.StateFailed, ReasonFlowTimeout)
		return
	}
	it.State = store.StateFetching
	switch it.Step {
	case "fetch.start":
		w.flowStart(ctx, src, tgx, it)
	case "fetch.wait":
		w.flowWait(ctx, src, tgx, it)
	case "fetch.join":
		w.flowJoin(ctx, src, tgx, it)
	case "fetch.click":
		w.flowClick(ctx, src, tgx, it)
	case "fetch.collect":
		w.flowCollect(ctx, src, tgx, it)
	case "fetch.nav":
		w.flowNav(ctx, src, tgx, it)
	case "fetch.navwait":
		w.await(ctx, src, tgx, it, true)
	default:
		w.park(ctx, it, store.StateFailed, "unknown_step")
	}
}

func botPeer(it store.Item) string { return "@" + it.Bot }

func (w *Worker) flowStart(ctx context.Context, src store.Source, tgx Telegram, it store.Item) {
	if !w.begin(ctx, src, it, "send_start") {
		return
	}
	id, err := tgx.Send(ctx, botPeer(it), "/start "+it.BotStart)
	if err != nil {
		w.writeFail(ctx, src, it, "send_start", err, "")
		return
	}
	it.FlowStartID, it.FlowAfterID, it.Step = int64(id), int64(id), "fetch.wait"
	note(&it, "start sent")
	w.save(ctx, it)
}

// flowWait waits for the bot's next message: a file, or a gate that asks us
// to join first.
func (w *Worker) flowWait(ctx context.Context, src store.Source, tgx Telegram, it store.Item) {
	w.await(ctx, src, tgx, it, false)
}

// await waits for the bot's next message and decides where the flow goes. While
// walking the bot's buttons (nav) a bot that does not answer, or errs, only
// ends the walk: the files already taken stand.
func (w *Worker) await(ctx context.Context, src store.Source, tgx Telegram, it store.Item, nav bool) {
	m, err := tgx.WaitFor(ctx, botPeer(it), int(it.FlowAfterID), w.cfg.WaitSeconds)
	switch {
	case err != nil && nav:
		w.navFail(ctx, src, it, err)
		return
	case err != nil:
		w.itemFail(ctx, src, it, err, "")
		return
	case m == nil && nav:
		it.Step = "fetch.nav"
		w.save(ctx, it)
		return
	case m == nil:
		w.save(ctx, it)
		return
	}
	switch classifyReply(*m, w.cfg.MaxJoins) {
	case replyFile:
		it.Step, it.NextAt = "fetch.collect", w.now().Add(w.cfg.Settle)
	case replyMenu:
		it.FlowAfterID, it.Step = int64(m.ID), "fetch.nav"
	case replyGate:
		it.FlowAfterID = int64(m.ID)
		if it.FlowRounds++; it.FlowRounds > maxGates {
			w.gateLimit(ctx, it)
			return
		}
		it.FlowGateID, it.FlowJoined, it.Step = int64(m.ID), 0, "fetch.join"
		note(&it, "gate")
	default:
		it.FlowAfterID = int64(m.ID) // a plain message ("please wait"): keep waiting after it
	}
	w.save(ctx, it)
}

// gateLimit ends a flow that was sent through too many join walls: with a file
// in hand that is the end of the walk, without one it is a failure.
func (w *Worker) gateLimit(ctx context.Context, it store.Item) {
	if it.FileMsgID != 0 {
		note(&it, "too many gates")
		w.endCrawl(ctx, it)
		return
	}
	w.park(ctx, it, store.StateFailed, ReasonTooManyGates)
}

func (w *Worker) flowJoin(ctx context.Context, src store.Source, tgx Telegram, it store.Item) {
	gate, err := tgx.GetMessage(ctx, botPeer(it), int(it.FlowGateID))
	if err != nil {
		w.itemFail(ctx, src, it, err, "")
		return
	}
	targets := GateTargets(gate, w.cfg.MaxJoins)
	if it.FlowJoined >= len(targets) {
		it.Step = "fetch.click"
		w.save(ctx, it)
		return
	}
	t := targets[it.FlowJoined]
	step := "join:" + itoa(it.FlowJoined)
	if !w.begin(ctx, src, it, step) {
		return
	}
	if err := tgx.Join(ctx, t.Join); err != nil {
		if it.FileMsgID != 0 && !tg.MaybeExecuted(err) {
			w.clearFlight(ctx, it)
			note(&it, "join refused")
			w.endCrawl(ctx, it) // a wall in the middle of the walk ends the walk, not the file
			return
		}
		w.writeFail(ctx, src, it, step, err, ReasonJoinRefused)
		return
	}
	note(&it, t.describe(it.FlowJoined))
	it.FlowJoined++
	w.save(ctx, it)
}

func (w *Worker) flowClick(ctx context.Context, src store.Source, tgx Telegram, it store.Item) {
	gate, err := tgx.GetMessage(ctx, botPeer(it), int(it.FlowGateID))
	if err != nil {
		w.itemFail(ctx, src, it, err, "")
		return
	}
	btn, ok := CheckButton(gate)
	if !ok {
		// Nothing to press: the bot may continue on its own.
		it.Step, it.FlowAfterID = "fetch.wait", it.FlowGateID
		w.save(ctx, it)
		return
	}
	if !w.begin(ctx, src, it, "click") {
		return
	}
	if err := tgx.Click(ctx, botPeer(it), int(it.FlowGateID), btn.Text); err != nil {
		w.writeFail(ctx, src, it, "click", err, "")
		return
	}
	note(&it, "click")
	it.Step, it.FlowAfterID = "fetch.wait", it.FlowGateID
	w.save(ctx, it)
}

// flowCollect reads everything the bot sent since the start message: the
// first file becomes this item, the others parts of the same bot link. It runs
// again after every press that brought files, and only adds what is new.
func (w *Worker) flowCollect(ctx context.Context, src store.Source, tgx Telegram, it store.Item) {
	msgs, err := tgx.ReadMessages(ctx, botPeer(it), botRead, 0, int(it.FlowStartID))
	if err != nil {
		w.itemFail(ctx, src, it, err, "")
		return
	}
	files := botFiles(botPeer(it), msgs)
	if it.FileMsgID == 0 {
		if len(files) == 0 {
			note(&it, "no file")
			w.park(ctx, it, store.StateFailed, ReasonNoFileFromBot)
			return
		}
		leadWith(&it, files[0])
		files = files[1:]
	}
	if err := w.addParts(ctx, it, files); err != nil {
		w.log.Error("add parts", "item", it.ID, "err", err)
		return
	}
	note(&it, "files "+itoa(len(files)))
	it.State, it.Step, it.NextAt = store.StateFetching, "fetch.nav", time.Time{}
	w.save(ctx, it)
}

// leadWith makes a file the one this item stands for.
func leadWith(it *store.Item, f store.PostFile) {
	it.FileChat, it.FileMsgID, it.FileName, it.FileMime, it.FileSize, it.Fingerprint =
		f.Chat, f.MsgID, f.Name, f.Mime, f.Size, f.Fingerprint
	it.NoForwards, it.AlbumIDs = f.NoForwards, f.AlbumIDs
	if f.Caption != "" {
		it.PostText = f.Caption
	}
	applyMeta(it, parse.Best(it.FileName, it.PostText))
	applyHint(it)
}

// botFiles lists the files the bot sent, albums folded, oldest first.
func botFiles(chat string, msgs []tg.Message) []store.PostFile {
	sort.Slice(msgs, func(i, j int) bool { return msgs[i].ID < msgs[j].ID })
	var files []store.PostFile
	for _, m := range msgs {
		if f := FileOf(chat, m); f != nil && !m.Out {
			files = append(files, *f)
		}
	}
	return MergeAlbums(files)
}

// addParts stores the files of the bot link that are not stored yet, up to the
// bound on a link's files. Each is parsed now, so the title it belongs to is
// known before any later press asks whether an episode is already held.
func (w *Worker) addParts(ctx context.Context, lead store.Item, files []store.PostFile) error {
	link := lead.Part / store.PartsPerLink
	count, known, err := w.st.LinkFiles(ctx, lead.SourceID, lead.PostID, link)
	if err != nil {
		return err
	}
	var parts []store.Part
	for _, f := range files {
		if known[f.MsgID] || count+len(parts) >= maxFiles {
			continue
		}
		it := store.Item{SourceID: lead.SourceID, PostID: lead.PostID, PostText: firstText(f.Caption, lead.PostText)}
		applyMeta(&it, parse.Best(f.Name, it.PostText))
		parts = append(parts, store.Part{PostFile: f, Kind: it.Kind, Title: it.Title, Quality: it.Quality, Year: it.Year,
			Season: it.Season, Episode: it.Episode, Confidence: it.Confidence, GroupKey: it.GroupKey})
	}
	if len(parts) == 0 {
		return nil
	}
	return w.st.AddParts(ctx, lead, link, parts)
}

func firstText(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
