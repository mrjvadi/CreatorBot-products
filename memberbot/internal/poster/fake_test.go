package poster

import (
	"context"
	"crypto/ed25519"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"
	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/pgstore/testdb"

	"github.com/mrjvadi/memberbot/internal/store"
	"github.com/mrjvadi/memberbot/migrations"
)

// Ids above 32 bits, as real Telegram ids are.
const (
	ownerA   = int64(5_000_000_001)
	ownerB   = int64(5_000_000_002)
	channelA = int64(-1001_000_000_001)
	groupA   = int64(-1001_000_000_002)
)

// fakeTG is one helper bot's Telegram. It drops custom emoji the way the real
// one does: silently, in the message it returns.
type fakeTG struct {
	mu        sync.Mutex
	self      int64
	chats     map[int64]string                  // id -> type
	members   map[int64]map[int64]tg.ChatMember // chat -> user
	dropText  map[string]bool                   // by chat type
	dropIcon  map[string]bool
	sent      []sentMsg
	deleted   []int64
	pinned    []int64
	nextID    int64
	failSend  error
	uploads   int
	fileSends int
}

type sentMsg struct {
	chat int64
	text string
	opts tg.SendOpts
}

func (f *fakeTG) kind(chat int64) string {
	if chat > 0 {
		return "private"
	}
	return f.chats[chat]
}

func (f *fakeTG) GetChat(_ context.Context, ref string) (tg.Chat, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, _ := strconv.ParseInt(ref, 10, 64)
	t, ok := f.chats[id]
	if !ok {
		return tg.Chat{}, &tg.APIError{Code: 400, Description: "Bad Request: chat not found"}
	}
	return tg.Chat{ID: id, Type: t, Title: "chat"}, nil
}

func (f *fakeTG) GetChatMember(_ context.Context, chat, user int64) (tg.ChatMember, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if m, ok := f.members[chat][user]; ok {
		return m, nil
	}
	return tg.ChatMember{Status: "left"}, nil
}

func (f *fakeTG) post(chat int64, text string, o tg.SendOpts) (tg.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failSend != nil {
		return tg.Message{}, f.failSend
	}
	f.nextID++
	f.sent = append(f.sent, sentMsg{chat, text, o})
	m := tg.Message{MessageID: f.nextID, Chat: tg.Chat{ID: chat, Type: f.kind(chat)}}
	for _, e := range o.CaptionEntities {
		if e.Type != posterv1.CustomEmojiType || !f.dropText[f.kind(chat)] {
			m.Entities = append(m.Entities, e)
		}
	}
	if kb := o.ReplyMarkup; kb != nil {
		out := &tg.InlineKeyboardMarkup{}
		for _, row := range kb.InlineKeyboard {
			line := append([]tg.InlineKeyboardButton(nil), row...)
			if f.dropIcon[f.kind(chat)] {
				for i := range line {
					line[i].IconCustomEmojiID = ""
				}
			}
			out.InlineKeyboard = append(out.InlineKeyboard, line)
		}
		m.ReplyMarkup = out
	}
	return m, nil
}

func (f *fakeTG) SendMessageOpts(_ context.Context, chat int64, text string, o tg.SendOpts) (tg.Message, error) {
	return f.post(chat, text, o)
}

func (f *fakeTG) SendFileOpts(_ context.Context, chat int64, _, _, caption string, o tg.SendOpts) (tg.Message, error) {
	m, err := f.post(chat, caption, o)
	f.mu.Lock()
	f.fileSends++
	f.mu.Unlock()
	return m, err
}

func (f *fakeTG) SendUpload(_ context.Context, chat int64, u tg.Upload) (tg.Message, error) {
	if _, err := io.ReadAll(u.Content); err != nil {
		return tg.Message{}, err
	}
	m, err := f.post(chat, u.Caption, u.Opts)
	m.Photo = []tg.FileRef{{FileID: "file-of-this-bot"}}
	f.mu.Lock()
	f.uploads++
	f.mu.Unlock()
	return m, err
}

func (f *fakeTG) EditMessageOpts(context.Context, int64, int64, string, tg.SendOpts) error {
	return nil
}
func (f *fakeTG) EditCaptionOpts(context.Context, int64, int64, string, tg.SendOpts) error {
	return nil
}

func (f *fakeTG) DeleteMessage(_ context.Context, _, msg int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, msg)
	return nil
}

func (f *fakeTG) PinChatMessage(_ context.Context, _, msg int64, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pinned = append(f.pinned, msg)
	return nil
}

func (f *fakeTG) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sent)
}

func (f *fakeTG) last() sentMsg {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sent[len(f.sent)-1]
}

type fleet struct{ bots []Bot }

func (f *fleet) Posters() []Bot { return f.bots }

type creator struct {
	owners  map[string]int64
	stopped map[string]bool
}

func (c creator) Owner(_ context.Context, instance string) (int64, bool, error) {
	return c.owners[instance], !c.stopped[instance], nil
}

type world struct {
	t       *testing.T
	s       *Service
	db      *store.Store
	fleet   *fleet
	bots    []*fakeTG
	creator creator
	priv    ed25519.PrivateKey
	now     time.Time
}

// newWorld has n helpers, each an administrator of channelA and groupA, and
// two instances of two owners.
func newWorld(t *testing.T, n int) *world {
	t.Helper()
	d := testdb.New(t, testdb.Spec{Product: "memberbot", EnvOwner: "MEMBERBOT_TEST_OWNER_DSN", AppRole: "memberbot_app",
		FS: migrations.FS, ProbeTable: "pool_bots"})
	db, err := store.Open(context.Background(), d.AppDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, db: db, fleet: &fleet{}, priv: priv, now: time.Now(),
		creator: creator{owners: map[string]int64{"inst_a": ownerA, "inst_b": ownerB}, stopped: map[string]bool{}}}
	for i := range n {
		id := int64(7_000_000_001 + i)
		admin := tg.ChatMember{Status: "administrator", CanPostMessages: true}
		f := &fakeTG{self: id, chats: map[int64]string{channelA: "channel", groupA: "supergroup"}, dropText: map[string]bool{},
			dropIcon: map[string]bool{}, members: map[int64]map[int64]tg.ChatMember{}}
		for _, chat := range []int64{channelA, groupA} {
			f.members[chat] = map[int64]tg.ChatMember{id: admin, ownerA: admin}
		}
		w.bots = append(w.bots, f)
		w.fleet.bots = append(w.fleet.bots, Bot{ID: id, Username: "helper" + strconv.Itoa(i+1), TG: f})
	}
	w.s = New(Service{Store: db, Fleet: w.fleet, Creator: w.creator, Key: pub,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return w.now }})
	return w
}

func (w *world) identity(instance string, person int64) string {
	w.t.Helper()
	token, err := panelv1.Sign(w.priv, panelv1.Identity{Instance: instance, TelegramID: person, IssuedAt: w.now,
		ExpiresAt: w.now.Add(time.Minute)})
	if err != nil {
		w.t.Fatal(err)
	}
	return token
}

func (w *world) enroll(instance string) posterv1.Auth {
	w.t.Helper()
	r, err := w.s.Enroll(context.Background(), posterv1.EnrollRequest{Instance: instance, Identity: w.identity(instance, 1)})
	if err != nil {
		w.t.Fatal(err)
	}
	return posterv1.Auth{Instance: instance, Key: r.Key}
}

func emojiContent() posterv1.Content {
	return posterv1.Content{Text: "x hello", Entities: []posterv1.Entity{{Type: posterv1.CustomEmojiType, Offset: 0, Length: 1, CustomEmojiID: "9"}},
		Buttons: [][]posterv1.Button{{{Text: "Open", URL: "https://example.org", Style: "primary", IconEmojiID: "9"}}}}
}

func reason(err error) string { return errorsv1.Reason(err) }

func update(chat int64, kind, status string, from int64) tg.ChatMemberUpdated {
	return tg.ChatMemberUpdated{Chat: tg.Chat{ID: chat, Type: kind, Title: "c"}, From: tg.User{ID: from},
		NewChatMember: tg.ChatMember{Status: status, CanPostMessages: true}}
}

func startMsg(user int64, text string) tg.Message {
	return tg.Message{From: &tg.User{ID: user}, Chat: tg.Chat{ID: user, Type: "private"}, Text: text}
}

func codeOf(url string) string { _, c, _ := strings.Cut(url, "?start="); return c }
