package bot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/grouping"
	"github.com/mrjvadi/products/uploader/internal/medianame"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Grouping files that arrive together. While it is on, a file an admin sends
// without being asked is collected, and one message after the window proposes
// the codes. Nothing is made without a tap.
//
//	ig:<proposed|one|each|no>:<batch>

// groupListed is how many proposed codes the message spells out.
const groupListed = 15

func init() {
	// Just before the single-file offer (order 70).
	RegisterMessageHook(MessageHook{Name: "n.group", Order: 69, Run: groupHook})
	RegisterCallback("ig:", Callback{Perm: admin.ManageCodes, Run: igCallback})
}

func (b *Bot) groupingOn(ctx context.Context) bool {
	v, err := b.store.Setting(ctx, grouping.SettingOn)
	return err == nil && v == "1"
}

func (b *Bot) groupWindow(ctx context.Context) time.Duration {
	v, _ := b.store.Setting(ctx, grouping.SettingWindow)
	return grouping.Window(v)
}

func groupHook(ctx context.Context, b *Bot, m *tg.Message) bool {
	if _, _, has := tg.Extract(m); !has {
		return false
	}
	if _, busy := b.pendingFor(ctx, m.From.ID); busy {
		return false
	}
	s, ok := storeAs[intakeStore](b)
	if !ok || !b.groupingOn(ctx) {
		return false
	}
	a, err := b.store.Admin(ctx, m.From.ID)
	if err != nil || !a.Can(admin.ManageCodes) {
		return false
	}
	if err := s.CollectFile(ctx, m.From.ID, *m, b.now().Add(b.groupWindow(ctx))); err != nil {
		b.log.Error("collect file", "err", err)
		b.reply(ctx, m.Chat.ID, 0, msgTryLater, nil)
	}
	return true
}

func fileName(m *tg.Message) string {
	_, ref, _ := tg.Extract(m)
	return ref.FileName
}

func batchFiles(batch grouping.Batch) []grouping.File {
	out := make([]grouping.File, len(batch.Messages))
	for i := range batch.Messages {
		m := &batch.Messages[i]
		out[i] = grouping.File{ID: m.MessageID, Album: m.MediaGroupID, Info: medianame.Parse(fileName(m), m.Caption)}
	}
	return out
}

func messagesByID(batch grouping.Batch) map[int64]*tg.Message {
	out := make(map[int64]*tg.Message, len(batch.Messages))
	for i := range batch.Messages {
		out[batch.Messages[i].MessageID] = &batch.Messages[i]
	}
	return out
}

func (b *Bot) stepBatch(ctx context.Context, s intakeStore) {
	batch, ok, err := s.DueBatch(ctx, b.now())
	if err != nil || !ok {
		if err != nil {
			b.log.Warn("due batch", "err", err)
		}
		return
	}
	if a, err := b.store.Admin(ctx, batch.UserID); err != nil || !a.Can(admin.ManageCodes) {
		b.log.Warn("batch of a person who may no longer upload", "batch", batch.ID, "err", err)
		if err := s.DelayBatch(ctx, batch.ID, b.now().Add(time.Hour)); err != nil {
			b.log.Warn("delay batch", "err", err)
		}
		return
	}
	if batch.State == grouping.Building {
		b.buildBatch(ctx, s, batch)
		return
	}
	b.proposeBatch(ctx, s, batch)
}

func (b *Bot) proposeBatch(ctx context.Context, s intakeStore, batch grouping.Batch) {
	if err := s.CloseBatch(ctx, batch.ID); err != nil {
		b.log.Warn("close batch", "err", err)
		return
	}
	batch, err := s.Batch(ctx, batch.ID) // a file may have joined just before
	if err != nil {
		b.log.Warn("read batch", "err", err)
		return
	}
	screen := proposalScreen(batch)
	sent, err := b.tg.SendMessage(ctx, batch.UserID, screen.Text, screen.Markup())
	if err == nil {
		err = s.ShowBatch(ctx, batch.ID, sent.MessageID)
	} else {
		b.log.Warn("show proposal", "batch", batch.ID, "err", err)
		var ae *tg.APIError
		wait := 5 * time.Second
		if errors.As(err, &ae) {
			wait = max(wait, ae.RetryAfter)
		}
		err = s.DelayBatch(ctx, batch.ID, b.now().Add(wait))
	}
	if err != nil {
		b.log.Warn("proposal", "batch", batch.ID, "err", err)
	}
}

// groupLabel says what a proposed code holds.
func groupLabel(g grouping.Group, byID map[int64]*tg.Message) string {
	var parts []string
	name := g.Title
	if name == "" {
		m := byID[g.Files[0].ID]
		if name = fileName(m); name == "" {
			kind, _, _ := tg.Extract(m)
			name = kindName(code.Kind(kind))
		}
	}
	name = shorten(name, 40)
	if g.Season != 0 {
		name += " · فصل " + ui.Int(int64(g.Season))
	}
	if g.Episode != 0 {
		name += " · قسمت " + ui.Int(int64(g.Episode))
	}
	parts = append(parts, name)
	var qualities []string
	for _, q := range g.Qualities() {
		qualities = append(qualities, strconv.Itoa(q))
	}
	if len(qualities) > 0 {
		parts = append(parts, "کیفیت "+strings.Join(qualities, "، "))
	}
	parts = append(parts, countFa(len(g.Files), "فایل"))
	return strings.Join(parts, " — ")
}

func proposalScreen(batch grouping.Batch) ui.Screen {
	files := batchFiles(batch)
	proposed, each := grouping.Propose(files), grouping.Units(files)
	byID := messagesByID(batch)
	p := ui.NewPage("🗂", countFa(len(files), "فایل")+" دریافت شد").Blank().Text("پیشنهاد من:")
	for i, g := range proposed {
		if i == groupListed {
			p.Text("و " + ui.Int(int64(len(proposed)-groupListed)) + " کد دیگر.")
			break
		}
		p.Text(ui.Int(int64(i+1)) + ". " + groupLabel(g, byID))
	}
	p.Hint("تا دکمه‌ای را نزنید چیزی ساخته نمی‌شود.")
	id := strconv.FormatInt(batch.ID, 10)
	s := p.Screen()
	s.Add(ui.Primary("✅ همین‌طور بساز ("+countFa(len(proposed), "کد")+")", ui.D("ig", verbProposed, id)))
	if len(each) > 1 {
		s.Add(ui.Cb("📦 همه در یک کد", ui.D("ig", "one", id)))
		s.Add(ui.Cb("🔢 هر کدام جدا ("+countFa(len(each), "کد")+")", ui.D("ig", "each", id)))
	}
	s.Add(ui.Cb(ui.TextCancel, ui.D("ig", "no", id)))
	return s
}

// A callback verb has at most four letters.
const verbProposed = "prop"

func igCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	verb, arg, _ := strings.Cut(c.Arg, ":")
	s, ok := storeAs[intakeStore](b)
	id, err := strconv.ParseInt(arg, 10, 64)
	if !ok || err != nil {
		return CallbackAnswer{}
	}
	if verb == "no" {
		err = s.DropBatch(ctx, id, c.User)
	} else {
		choice := grouping.Choice(verb)
		if verb == verbProposed {
			choice = grouping.AsProposed
		}
		err = s.ChooseBatch(ctx, id, c.User, choice, b.now())
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		return CallbackAnswer{Text: "این پیشنهاد دیگر معتبر نیست.", Alert: true}
	case err != nil:
		b.log.Warn("choose batch", "err", err)
		return CallbackAnswer{Text: "کاری انجام نشد. کمی بعد دوباره امتحان کنید.", Alert: true}
	case verb == "no":
		b.Render(ctx, c.Chat, c.MessageID, cancelledScreen())
	default:
		b.Render(ctx, c.Chat, c.MessageID, ui.Screen{Text: "⏳ در حال ساخت کدها…"})
	}
	return CallbackAnswer{}
}

// groupCodeID is the same every time, so a restart halfway makes each code once.
func groupCodeID(batch, first int64) code.ID {
	sum := sha256.Sum256([]byte(fmt.Sprintf("group/%d/%d", batch, first)))
	return code.ID("c" + hex.EncodeToString(sum[:8]))
}

// groupCode makes one proposed group's code from its messages.
func (b *Bot) groupCode(ctx context.Context, batch grouping.Batch, g grouping.Group, byID map[int64]*tg.Message) (code.Code, error) {
	id := groupCodeID(batch.ID, g.Files[0].ID)
	if c, err := b.store.Code(ctx, id); err == nil || !errors.Is(err, store.ErrNotFound) {
		return c, err
	}
	items := make([]code.Item, 0, len(g.Files))
	for _, f := range g.Files {
		m := byID[f.ID]
		kind, ref, _ := tg.Extract(m)
		items = append(items, b.itemFor(ctx, m, kind, ref, m.Caption))
	}
	return b.makeCode(ctx, batch.UserID, id, items)
}

func (b *Bot) buildBatch(ctx context.Context, s intakeStore, batch grouping.Batch) {
	ctx = store.WithActor(ctx, batch.UserID, "grouping")
	byID := messagesByID(batch)
	var made []code.Code
	for _, g := range batch.Choice.Groups(batchFiles(batch)) {
		c, err := b.groupCode(ctx, batch, g, byID)
		if err != nil {
			b.log.Error("build batch", "batch", batch.ID, "err", err)
			if err := s.DelayBatch(ctx, batch.ID, b.now().Add(10*time.Second)); err != nil {
				b.log.Warn("delay batch", "err", err)
			}
			return
		}
		made = append(made, c)
	}
	b.Render(ctx, batch.UserID, batch.MenuMsg, b.groupResult(made))
	if err := s.FinishBatch(ctx, batch.ID); err != nil {
		b.log.Warn("finish batch", "batch", batch.ID, "err", err)
	}
}

func (b *Bot) groupResult(made []code.Code) ui.Screen {
	if len(made) == 1 {
		return b.uploadResultScreen(made[0], "کد ساخته شد")
	}
	p := ui.NewPage("✅", countFa(len(made), "کد")+" ساخته شد").Blank()
	for i, c := range made {
		if i == groupListed {
			p.Text("و " + ui.Int(int64(len(made)-groupListed)) + " کد دیگر در فهرست کدها.")
			break
		}
		p.Line(b.codeLine(c))
	}
	return p.Screen([]ui.Btn{ui.Cb("🗂 کدها", "c:l:all:0"), ui.Cb(ui.TextHome, ui.HomeData)})
}
