package bot

import (
	"context"
	"errors"
	"strconv"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/postimport"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// The bot's side of an import job: the Telegram calls, how items and codes are
// made (the same way an upload makes them), progress and the end report.

// reportLinks is how many links the end report lists.
const reportLinks = 10

type silentForwarder interface {
	ForwardSilently(ctx context.Context, chatID, fromChatID, messageID int64) (tg.Message, error)
}

type importAPI struct {
	Telegram
	ChatLooker
	silentForwarder
}

func (b *Bot) importTG() (importAPI, bool) {
	look, canLook := b.chatLooker()
	fwd, canForward := b.tg.(silentForwarder)
	if !canLook || !canForward || b.botID == 0 {
		return importAPI{}, false // fail closed: rights could not be checked
	}
	return importAPI{Telegram: b.tg, ChatLooker: look, silentForwarder: fwd}, true
}

type importLibrary struct{ b *Bot }

func (l importLibrary) Item(ctx context.Context, m *tg.Message, kind string, ref tg.FileRef) code.Item {
	return l.b.itemFor(ctx, m, kind, ref, m.Caption)
}

func (l importLibrary) StorageChat(ctx context.Context) int64 { return l.b.storageChat(ctx) }

func (l importLibrary) Make(ctx context.Context, user int64, id code.ID, items []code.Item) error {
	_, err := l.b.makeCode(ctx, user, id, items)
	return err
}

// makeCode creates the code id with these files, once.
func (b *Bot) makeCode(ctx context.Context, user int64, id code.ID, items []code.Item) (code.Code, error) {
	c, err := b.store.Code(ctx, id)
	if err == nil || !errors.Is(err, store.ErrNotFound) {
		return c, err
	}
	c, msg := b.saveNewCode(ctx, user, id, items)
	if msg != "" {
		return code.Code{}, errors.New("save the code: " + plainText(msg))
	}
	return c, nil
}

func (b *Bot) stepImport(ctx context.Context, s intakeStore) {
	j, ok, err := s.PendingImport(ctx)
	if err != nil || !ok {
		if err != nil {
			b.log.Warn("pending import", "err", err)
		}
		return
	}
	if j.State != postimport.Running {
		b.reportImport(ctx, s, j)
		return
	}
	api, ok := b.importTG()
	if !ok || !b.mayStillImport(ctx, s, j) {
		return
	}
	if b.importer == nil {
		b.importer = &postimport.Engine{Store: s, TG: api, Lib: importLibrary{b}, BotID: b.botID, Now: b.now, Log: b.log}
	}
	if j.ProgressMsg == 0 { // started from the panel
		b.showProgress(ctx, s, j)
	}
	if err := b.importer.Step(store.WithActor(ctx, j.UserID, "import"), j); err != nil && !errors.Is(err, postimport.ErrStopped) {
		b.log.Warn("import step", "job", j.ID, "err", err)
		return
	}
	now, err := s.Import(ctx, j.ID)
	if err == nil && now.State == postimport.Running && now.Read() != j.Read() && now.Read()%10 == 0 {
		b.showProgress(ctx, s, now)
	}
}

// mayStillImport stops a job whose admin lost the permission to make codes.
func (b *Bot) mayStillImport(ctx context.Context, s intakeStore, j postimport.Job) bool {
	a, err := b.store.Admin(ctx, j.UserID)
	switch {
	case err == nil && a.Can(admin.ManageCodes):
		return true
	case err == nil || errors.Is(err, store.ErrNotFound):
		if err := s.FinishImport(ctx, j.ID, postimport.Failed, postimport.ReasonNoPermission, 0); err != nil {
			b.log.Warn("stop import", "err", err)
		}
	default:
		b.log.Warn("import: read the admin", "err", err)
	}
	return false
}

func progressScreen(j postimport.Job) ui.Screen {
	p := ui.NewPage("📥", "در حال وارد کردن").Blank()
	if j.Title != "" {
		p.FieldText("کانال", j.Title)
	}
	p.Text(ui.Int(int64(j.Read())) + " از " + ui.Int(int64(j.Total())) + " پیام خوانده شد.").
		Text("فایل: " + ui.Int(int64(j.Found)) + " · رد شده: " + ui.Int(int64(j.Skipped)) + " · ناموفق: " + ui.Int(int64(j.Failed))).
		Hint("کدها در پایان ساخته می‌شوند. با لغو، چیزی ساخته نمی‌شود.")
	return p.Screen([]ui.Btn{ui.Danger(ui.TextCancel, ui.D("im", "x", strconv.FormatInt(j.ID, 10)))})
}

func (b *Bot) showProgress(ctx context.Context, s intakeStore, j postimport.Job) {
	id := b.Render(ctx, j.UserID, j.ProgressMsg, progressScreen(j))
	if id != 0 && id != j.ProgressMsg {
		if err := s.SetImportProgress(ctx, j.ID, id); err != nil {
			b.log.Warn("import progress", "err", err)
		}
	}
}

// reportImport sends the end report. It stays owed until Telegram takes it.
func (b *Bot) reportImport(ctx context.Context, s intakeStore, j postimport.Job) {
	screen := b.importReportScreen(ctx, s, j)
	if j.ProgressMsg != 0 {
		_ = b.tg.DeleteMessage(ctx, j.UserID, j.ProgressMsg)
	}
	_, err := b.tg.SendMessage(ctx, j.UserID, screen.Text, screen.Markup())
	var ae *tg.APIError
	if err != nil && !(errors.As(err, &ae) && ae.IsBlocked()) {
		b.log.Warn("import report", "job", j.ID, "err", err)
		return
	}
	if err := s.MarkImportReported(ctx, j.ID); err != nil {
		b.log.Warn("import reported", "err", err)
	}
}

func (b *Bot) importReportScreen(ctx context.Context, s intakeStore, j postimport.Job) ui.Screen {
	icon, title := "✅", "وارد کردن تمام شد"
	switch j.State {
	case postimport.Cancelled:
		icon, title = "↩️", "وارد کردن لغو شد"
	case postimport.Failed:
		icon, title = "⚠️", "وارد کردن انجام نشد"
	}
	p := ui.NewPage(icon, title).Blank()
	if j.Title != "" {
		p.FieldText("کانال", j.Title)
	}
	if j.State == postimport.Failed {
		p.Text(refusalText(j.Reason))
	}
	if j.State != postimport.Done {
		p.Text("چیزی ساخته نشد. " + ui.Int(int64(j.Read())) + " از " + ui.Int(int64(j.Total())) + " پیام خوانده شده بود.")
		return p.Screen([]ui.Btn{ui.Cb("🔄 دوباره", "im:new"), ui.Cb(ui.TextHome, ui.HomeData)})
	}
	p.Text("وارد شد: " + ui.Int(int64(j.Imported())) + " · رد شده: " + ui.Int(int64(j.Skipped)) + " · ناموفق: " + ui.Int(int64(j.Failed))).
		Text("کد ساخته‌شده: " + ui.Int(int64(j.Codes)))
	if j.Codes == 0 {
		p.Blank().Text("در این بازه فایلی پیدا نشد.")
		return p.Screen([]ui.Btn{ui.Cb(ui.TextHome, ui.HomeData)})
	}
	b.listImported(ctx, s, j, p)
	return p.Screen([]ui.Btn{ui.Cb("🗂 کدها", "c:l:all:0"), ui.Cb(ui.TextHome, ui.HomeData)})
}

// listImported writes the links of the first codes a job made.
func (b *Bot) listImported(ctx context.Context, s intakeStore, j postimport.Job, p *ui.Page) {
	posts, err := s.ImportPosts(ctx, j.ID)
	if err != nil {
		b.log.Warn("import report", "err", err)
		return
	}
	var ids []code.ID
	for _, g := range postimport.Albums(posts) {
		ids = append(ids, postimport.CodeID(j, g[0].ID))
	}
	if len(ids) > j.Codes {
		ids = ids[:j.Codes]
	}
	p.Blank()
	for i, id := range ids {
		if i == reportLinks {
			p.Text("و " + ui.Int(int64(len(ids)-reportLinks)) + " کد دیگر در فهرست کدها.")
			break
		}
		if c, ok := b.loadCodeByID(ctx, string(id)); ok {
			p.Line(b.codeLine(c))
		}
	}
}

// codeLine is one code with its link and file count.
func (b *Bot) codeLine(c code.Code) string {
	link := b.deepLink(c.Slug)
	if link == "" {
		link = string(c.Slug)
	}
	return ui.Code(link) + " · " + countFa(len(c.Items), "فایل")
}
