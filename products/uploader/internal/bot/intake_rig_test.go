package bot_test

import (
	"context"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

const (
	channel   = int64(-1009000000001)
	storageCh = int64(-1009000000002)
	chanName  = "@filmkhane"
)

// intakeTG is the fake Telegram plus one channel whose posts can be forwarded.
type intakeTG struct {
	*fakeTG
	chat  tg.Chat
	posts map[int64]tg.Message
	// errs are answered once each, in order, when that post is forwarded.
	errs      map[int64][]error
	forwarded []forwardedPost
	msg       int64
}

type forwardedPost struct{ target, source, sent int64 }

func (f *intakeTG) GetChat(_ context.Context, ref string) (tg.Chat, error) {
	if strings.EqualFold(ref, chanName) || ref == strconv.FormatInt(f.chat.ID, 10) {
		return f.chat, nil
	}
	return tg.Chat{}, &tg.APIError{Code: 400, Description: "Bad Request: chat not found"}
}

func (f *intakeTG) ForwardSilently(_ context.Context, to, from, id int64) (tg.Message, error) {
	if q := f.errs[id]; len(q) > 0 {
		f.errs[id] = q[1:]
		return tg.Message{}, q[0]
	}
	m, ok := f.posts[id]
	if !ok || from != f.chat.ID {
		return tg.Message{}, &tg.APIError{Code: 400, Description: "Bad Request: message to forward not found"}
	}
	f.msg++
	f.forwarded = append(f.forwarded, forwardedPost{to, id, 5000 + f.msg})
	m.MessageID, m.Chat = 5000+f.msg, tg.Chat{ID: to}
	date := 1000 + id*10
	if m.Date != 0 {
		date = m.Date
	}
	m.ForwardOrigin = &tg.ForwardOrigin{Type: "channel", Chat: &f.chat, MessageID: id, Date: date}
	return m, nil
}

func doc(id, name string) tg.Message {
	return tg.Message{Document: &tg.FileRef{FileID: id, FileUniqueID: "u-" + id, FileName: name}}
}

// photo is a photo posted at date; posts of one album share it.
func photo(id string, date int64) tg.Message {
	return tg.Message{Date: date, Photo: []tg.FileRef{{FileID: id, FileUniqueID: "u-" + id}}}
}

type intakeRig struct {
	*rig
	tg    *intakeTG
	state bot.State
}

func intakeSetup(t *testing.T) *intakeRig {
	t.Helper()
	r := setup(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, r.ownerDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `select set_config('uploader.instance','inst_bot',false)`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `delete from import_jobs; delete from intake_batches`); err != nil {
		t.Fatal(err)
	}
	it := &intakeRig{rig: r, tg: &intakeTG{fakeTG: r.tg, chat: tg.Chat{ID: channel, Type: "channel", Title: "فیلم‌خانه", Username: "filmkhane"},
		posts: map[int64]tg.Message{}, errs: map[int64][]error{}}}
	r.tg.members[channel] = map[int64]string{owner: "creator"}
	it.state = bot.NewMemoryState(func() time.Time { return *r.nowRef })
	it.restart(t)
	return it
}

// restart is a new process over the same database and conversation state.
func (r *intakeRig) restart(t *testing.T) {
	t.Helper()
	b, err := bot.New(r.tg, r.st, r.sp, r.mem, bot.Config{BotID: botSelf, TokenFingerprint: fp, Instance: "inst_bot", BotUsername: "mybot", State: r.state},
		func() time.Time { return *r.nowRef }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
}

func (r *intakeRig) tick()                { r.bot.RunOneIntake(timeoutCtx(10 * time.Second)) }
func (r *intakeRig) wait(d time.Duration) { *r.nowRef = r.nowRef.Add(d) }

func (r *intakeRig) job(t *testing.T) (state string, found, skipped, failed, codes int, reason string) {
	t.Helper()
	j, err := r.st.LatestImport(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return string(j.State), j.Found, j.Skipped, j.Failed, j.Codes, string(j.Reason)
}

// drive runs the loop until the job has ended and its report is out.
func (r *intakeRig) drive(t *testing.T) {
	t.Helper()
	for range 1000 {
		r.tick()
		r.wait(5 * time.Second)
		if j, err := r.st.LatestImport(context.Background()); err == nil && j.State != "running" && j.Reported {
			return
		}
	}
	t.Fatal("the import never ended")
}

// ask starts an import by two links and picks how to make the codes.
func (r *intakeRig) ask(t *testing.T, first, last int, mode string) {
	t.Helper()
	r.say(owner, "/import https://t.me/filmkhane/"+strconv.Itoa(first)+" https://t.me/filmkhane/"+strconv.Itoa(last))
	r.press(owner, "im:"+mode)
}

// codes lists every code, oldest first, as its file ids.
func (r *intakeRig) codes(t *testing.T) []string {
	t.Helper()
	list, _, err := r.st.CodesList(context.Background(), store.CodeFilter{}, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, row := range list {
		var files []string
		for _, i := range r.code(t, string(row.Slug)).Items {
			files = append(files, i.FileID)
		}
		out = append(out, strings.Join(files, "+"))
	}
	return out
}

func (r *intakeRig) codeWithFile(t *testing.T, fileID string) code.Code {
	t.Helper()
	list, _, err := r.st.CodesList(context.Background(), store.CodeFilter{}, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range list {
		c := r.code(t, string(row.Slug))
		for _, i := range c.Items {
			if i.FileID == fileID {
				return c
			}
		}
	}
	t.Fatalf("no code holds %s", fileID)
	return code.Code{}
}

func itoa64(n int64) string { return strconv.FormatInt(n, 10) }
