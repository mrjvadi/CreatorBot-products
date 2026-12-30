package bot_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"io"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/uploader/internal/bot"
)

// ── the lock library, through the bot ──────────────────────────────────────

const botID = int64(9000)

// lockTG adds what the library needs of Telegram to the shared fake: getChat
// by @username/id and the bot's own identity. The bot's standing in a chat is
// members[chat][botID], like anyone's.
type lockTG struct {
	*fakeTG
	chats map[string]tg.Chat
}

func (f *lockTG) GetChat(_ context.Context, ref string) (tg.Chat, error) {
	if c, ok := f.chats[ref]; ok {
		return c, nil
	}
	return tg.Chat{}, &tg.APIError{Code: 400, Description: "Bad Request: chat not found"}
}
func (f *lockTG) GetMe(context.Context) (tg.User, error) { return tg.User{ID: botID, IsBot: true}, nil }

// setupLocks is setup() with a Telegram that can resolve chats, and with the
// lock tables emptied before and after. It runs on the real clock: a cap
// counts joins since the lock was added, by the database's clock.
func setupLocks(t *testing.T) (*rig, *lockTG) {
	t.Helper()
	r := setup(t)
	clear := func() {
		conn, err := pgx.Connect(context.Background(), os.Getenv("UPLOADER_TEST_OWNER_DSN"))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close(context.Background())
		if _, err := conn.Exec(context.Background(), `select set_config('uploader.instance', 'inst_bot', false)`); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(context.Background(), `delete from instance_locks; delete from lock_notifications; delete from memberships`); err != nil {
			t.Fatal(err)
		}
	}
	clear()
	t.Cleanup(clear)

	lt := &lockTG{fakeTG: r.tg, chats: map[string]tg.Chat{
		"@mychannel": {ID: -100, Type: "channel", Title: "My Channel", Username: "mychannel"},
		"-200":       {ID: -200, Type: "supergroup", Title: "My Group", Username: "mygroup"},
		"@notadmin":  {ID: -300, Type: "channel", Title: "Not Mine", Username: "notadmin"},
		"@somebody":  {ID: 5, Type: "private"},
	}}
	r.tg.members[-100] = map[int64]string{botID: "administrator"}
	r.tg.members[-200] = map[int64]string{botID: "administrator"}
	r.tg.members[-300] = map[int64]string{botID: "member"}
	b, err := bot.New(lt, r.st, r.sp, r.mem, bot.Config{BotID: botID, TokenFingerprint: fp, Reporter: r.reports, Instance: "inst_bot"},
		time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	return r, lt
}

func (r *rig) chatMember(chat tg.Chat, who int64, old, now string) {
	r.bot.Handle(context.Background(), tg.Update{ChatMember: &tg.ChatMemberUpdated{
		Chat: chat, From: tg.User{ID: who},
		OldChatMember: tg.ChatMember{Status: old, User: tg.User{ID: who}},
		NewChatMember: tg.ChatMember{Status: now, User: tg.User{ID: who}},
	}})
}

func (r *rig) forward(from int64, chat tg.Chat) {
	r.bot.Handle(context.Background(), tg.Update{Message: &tg.Message{
		MessageID: 1, From: &tg.User{ID: from}, Chat: tg.Chat{ID: from, Type: "private"},
		ForwardFromChat: &chat, Caption: "post",
	}})
}

func (r *rig) allText() string {
	r.tg.mu.Lock()
	defer r.tg.mu.Unlock()
	var sb strings.Builder
	for _, s := range r.tg.out {
		sb.WriteString(s.text + "\n")
	}
	return sb.String()
}

func (r *rig) sentTo(chat int64) []sent {
	r.tg.mu.Lock()
	defer r.tg.mu.Unlock()
	var out []sent
	for _, s := range r.tg.out {
		if s.chat == chat && s.file == "" {
			out = append(out, s)
		}
	}
	return out
}

func TestAnInstanceWideMandatoryLockGatesACodeThatHasNoLockOfItsOwn(t *testing.T) {
	r, _ := setupLocks(t)
	r.build(t, "abc")
	r.say(owner, "/gl add @mychannel")
	if !strings.Contains(r.tg.last().text, "ذخیره شد") {
		t.Fatalf("add: %q", r.tg.last().text)
	}
	r.tg.reset()

	r.say(user, "abc")
	last := r.tg.last()
	if len(r.tg.files()) != 0 || last.kb == nil {
		t.Fatalf("a mandatory library lock must hold the user back: %+v", last)
	}
	if btn := last.kb.InlineKeyboard[0][0]; btn.URL != "https://t.me/mychannel" || btn.Text != "My Channel" {
		t.Fatalf("join button %+v", btn)
	}

	r.tg.members[-100][user] = "member"
	r.tg.reset()
	r.press(user, "check:abc")
	if len(r.tg.files()) != 1 {
		t.Fatalf("after joining: %v", r.tg.files())
	}
	// The check was remembered, so the panel's numbers are real.
	st, _ := r.st.LockStatsFor(context.Background(), []int64{-100})
	if st[-100].Joined != 1 || st[-100].Inside != 1 {
		t.Fatalf("stats %+v", st[-100])
	}
}

func TestAnOptionalLockIsShownButNeverBlocks(t *testing.T) {
	r, _ := setupLocks(t)
	r.build(t, "abc")
	r.say(owner, "/autodel abc 0")
	r.say(owner, "/gl add @mychannel optional")
	r.say(owner, "/gl link https://example.com/site Our site")
	r.tg.reset()

	r.say(user, "abc")
	if len(r.tg.files()) != 1 {
		t.Fatalf("an optional lock must not block: %v", r.tg.files())
	}
	offer := r.sentTo(user)
	if len(offer) == 0 || offer[len(offer)-1].kb == nil {
		t.Fatalf("the optional buttons are offered after the file: %+v", offer)
	}
	var urls []string
	for _, row := range offer[len(offer)-1].kb.InlineKeyboard {
		urls = append(urls, row[0].URL)
	}
	if strings.Join(urls, ",") != "https://t.me/mychannel,https://example.com/site" {
		t.Fatalf("offered %v", urls)
	}

	// Once they are in the optional chat it is not offered again.
	r.tg.members[-100][user] = "member"
	r.tg.reset()
	r.say(user, "abc")
	offer = r.sentTo(user)
	if len(offer) != 1 || len(offer[0].kb.InlineKeyboard) != 1 || offer[0].kb.InlineKeyboard[0][0].URL != "https://example.com/site" {
		t.Fatalf("only the link remains: %+v", offer)
	}
}

func TestOptionalButtonsRideAlongWithAMandatoryRefusalAboveTheCheckButton(t *testing.T) {
	r, _ := setupLocks(t)
	r.build(t, "abc")
	r.say(owner, "/gl add -200") // mandatory group
	r.say(owner, "/gl add @mychannel optional")
	r.tg.reset()

	r.say(user, "abc")
	last := r.tg.last()
	if len(r.tg.files()) != 0 || last.kb == nil || len(last.kb.InlineKeyboard) != 2 || len(last.kb.InlineKeyboard[0]) != 2 {
		t.Fatalf("expected mandatory and optional side by side, then the check button: %+v", last.kb)
	}
	if last.kb.InlineKeyboard[0][0].URL != "https://t.me/mygroup" || last.kb.InlineKeyboard[0][1].URL != "https://t.me/mychannel" ||
		last.kb.InlineKeyboard[1][0].CallbackData != "check:abc" {
		t.Fatalf("order: %+v", last.kb.InlineKeyboard)
	}
	// Joining only the mandatory one is enough.
	r.tg.members[-200][user] = "member"
	r.tg.reset()
	r.press(user, "check:abc")
	if len(r.tg.files()) != 1 {
		t.Fatalf("delivered %v", r.tg.files())
	}
}

func TestAddingALockAcceptsAUsernameAForwardedPostAndRefusesWhereTheBotIsNotAdmin(t *testing.T) {
	r, _ := setupLocks(t)
	ctx := context.Background()

	r.say(owner, "/gl add @notadmin")
	if !strings.Contains(r.tg.last().text, "ادمین") {
		t.Fatalf("not admin: %q", r.tg.last().text)
	}
	r.say(owner, "/gl add @somebody")
	if !strings.Contains(r.tg.last().text, "کانال یا گروه نیست") {
		t.Fatalf("private: %q", r.tg.last().text)
	}
	r.say(owner, "/gl add @nosuchchannelxx")
	if !strings.Contains(r.tg.last().text, "پیدا نشد") {
		t.Fatalf("missing: %q", r.tg.last().text)
	}
	r.say(owner, "/gl add notvalid")
	if !strings.Contains(r.tg.last().text, "@username") {
		t.Fatalf("bad ref: %q", r.tg.last().text)
	}
	if lib, _ := r.st.LockLibrary(ctx); len(lib) != 0 {
		t.Fatalf("a refused add saved %d locks", len(lib))
	}

	// A forwarded post: /gl add, then forward.
	r.say(owner, "/gl add")
	r.forward(owner, tg.Chat{ID: -300, Type: "channel", Title: "Not Mine"}) // not admin there
	if lib, _ := r.st.LockLibrary(ctx); len(lib) != 0 {
		t.Fatal("a forward from a chat the bot does not administer was saved")
	}
	r.say(owner, "/gl add")
	r.forward(owner, tg.Chat{ID: -100, Type: "channel", Title: "My Channel"})
	lib, _ := r.st.LockLibrary(ctx)
	if len(lib) != 1 || lib[0].ChatID != -100 || lib[0].Mode != forcejoin.Mandatory {
		t.Fatalf("after the forward: %+v", lib)
	}
	// Then a username in the same conversation form.
	r.say(owner, "/gl add")
	r.say(owner, "@mychannel") // again: updates, does not duplicate
	if lib, _ := r.st.LockLibrary(ctx); len(lib) != 1 {
		t.Fatalf("a duplicate add made %d locks", len(lib))
	}
}

func TestOnlyAnAdminWithSettingsRightsSeesTheLockCommand(t *testing.T) {
	r, _ := setupLocks(t)
	r.say(user, "/gl ls")
	if !strings.Contains(r.tg.last().text, "نامعتبر") && !strings.Contains(r.tg.last().text, "نامشخص") && !strings.Contains(r.tg.last().text, "unknown") {
		// whatever the unknown-command text is, it must be the same as for a made-up command
		r.say(user, "/nosuchcommand")
		want := r.tg.last().text
		r.say(user, "/gl ls")
		if r.tg.last().text != want {
			t.Fatalf("a stranger must see /gl as an unknown command: %q vs %q", r.tg.last().text, want)
		}
	}
	// A callback from a stranger does nothing.
	r.say(owner, "/gl add @mychannel")
	r.press(user, "gl:y1")
	if lib, _ := r.st.LockLibrary(context.Background()); len(lib) != 1 {
		t.Fatal("a stranger deleted a lock")
	}
}

func TestChangingModeCapAndSwitchAndRemovingAskFirst(t *testing.T) {
	r, _ := setupLocks(t)
	ctx := context.Background()
	r.say(owner, "/gl add @mychannel")
	lib, _ := r.st.LockLibrary(ctx)
	id := lib[0].ID
	idS := func(cmd string) string { return strings.ReplaceAll(cmd, "ID", strconv.FormatInt(id, 10)) }

	r.say(owner, idS("/gl mode ID optional"))
	r.say(owner, idS("/gl cap ID 50"))
	r.say(owner, idS("/gl title ID Hello"))
	got, _ := r.st.Lock(ctx, id)
	if got.Mode != forcejoin.Optional || got.MemberCap != 50 || got.Title != "Hello" {
		t.Fatalf("%+v", got)
	}
	r.say(owner, idS("/gl off ID"))
	if got, _ = r.st.Lock(ctx, id); got.Active {
		t.Fatal("off")
	}
	r.say(owner, idS("/gl on ID"))
	r.say(owner, idS("/gl cap ID off"))
	if got, _ = r.st.Lock(ctx, id); !got.Active || got.MemberCap != 0 {
		t.Fatalf("%+v", got)
	}
	r.say(owner, idS("/gl url ID javascript:alert(1)"))
	if got, _ = r.st.Lock(ctx, id); got.URL != "https://t.me/mychannel" {
		t.Fatalf("an unsafe link was stored: %+v", got)
	}

	r.tg.reset()
	r.say(owner, idS("/gl rm ID"))
	last := r.tg.last()
	if last.kb == nil || len(last.kb.InlineKeyboard[0]) != 2 {
		t.Fatalf("removing must ask first: %+v", last)
	}
	if _, err := r.st.Lock(ctx, id); err != nil {
		t.Fatal("deleted before the answer")
	}
	r.press(owner, last.kb.InlineKeyboard[0][1].CallbackData) // انصراف
	if _, err := r.st.Lock(ctx, id); err != nil {
		t.Fatal("cancel deleted it")
	}
	r.press(owner, last.kb.InlineKeyboard[0][0].CallbackData)
	if _, err := r.st.Lock(ctx, id); err == nil {
		t.Fatal("confirm did not delete")
	}
}

func TestTheMemberCapSwitchesTheLockOffAndTellsTheRenterOnce(t *testing.T) {
	r, _ := setupLocks(t)
	ctx := context.Background()
	r.build(t, "abc")
	r.say(owner, "/gl add @mychannel cap=2")
	r.tg.reset()
	ch := tg.Chat{ID: -100, Type: "channel", Title: "My Channel"}

	r.chatMember(ch, 61, "left", "member")
	lib, _ := r.st.LockLibrary(ctx)
	if !lib[0].Active {
		t.Fatal("one of two")
	}
	r.chatMember(ch, 62, "left", "member")
	lib, _ = r.st.LockLibrary(ctx)
	if lib[0].Active || lib[0].OffReason != forcejoin.OffCap {
		t.Fatalf("two of two should switch it off: %+v", lib[0])
	}
	// A third join, and a redeem, change nothing and tell nobody again.
	r.chatMember(ch, 63, "left", "member")
	r.say(user, "abc")
	if len(r.tg.files()) != 1 {
		t.Fatal("a capped (off) lock no longer blocks")
	}
	n := 0
	for _, s := range r.sentTo(owner) {
		if strings.Contains(s.text, "سقف") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the renter was told %d times, want once\n%s", n, r.allText())
	}
}

func TestALeaveNoticeGoesOncePerPersonAndCanBeSwitchedOff(t *testing.T) {
	r, _ := setupLocks(t)
	r.build(t, "abc")
	r.say(owner, "/gl add @mychannel")
	r.say(user, "hello") // the user has used the bot
	ch := tg.Chat{ID: -100, Type: "channel", Title: "My Channel"}
	r.tg.reset()

	r.chatMember(ch, user, "member", "left")
	got := r.sentTo(user)
	if len(got) != 1 || !strings.Contains(got[0].text, "My Channel") || got[0].kb == nil || got[0].kb.InlineKeyboard[0][0].URL != "https://t.me/mychannel" {
		t.Fatalf("leave notice: %+v", got)
	}
	// A duplicate update, and a leave by a stranger who never used the bot.
	r.chatMember(ch, user, "member", "left")
	r.chatMember(ch, 777, "member", "left")
	if len(r.sentTo(user)) != 1 || len(r.sentTo(777)) != 0 {
		t.Fatal("a leave notice must be sent once, and only to someone the bot knows")
	}
	// After coming back, leaving again is told again.
	r.chatMember(ch, user, "left", "member")
	r.chatMember(ch, user, "member", "left")
	if len(r.sentTo(user)) != 2 {
		t.Fatalf("rejoin then leave: %d notices", len(r.sentTo(user)))
	}
	// Off.
	r.say(owner, "/gl notice off")
	r.chatMember(ch, user, "left", "member")
	r.chatMember(ch, user, "member", "left")
	if len(r.sentTo(user)) != 2 {
		t.Fatal("notice was sent while switched off")
	}
	// Rights changes and chats that are not locks are ignored.
	r.chatMember(ch, user, "member", "administrator")
	r.chatMember(tg.Chat{ID: -999, Type: "channel"}, user, "member", "left")
	if len(r.sentTo(user)) != 2 {
		t.Fatal("ignored updates produced notices")
	}
}

func TestChatMemberUpdatesAreRequestedOnlyBecauseTheHandlerIsRegistered(t *testing.T) {
	got := strings.Join(bot.AllowedUpdates(), ",")
	if !strings.Contains(got, "chat_member") || !strings.Contains(got, "my_chat_member") {
		t.Fatalf("allowed_updates = %s", got)
	}
}

func TestLosingAdminRightsInALockChatWarnsTheRenter(t *testing.T) {
	r, _ := setupLocks(t)
	r.say(owner, "/gl add @mychannel")
	r.tg.reset()
	r.bot.Handle(context.Background(), tg.Update{MyChatMember: &tg.ChatMemberUpdated{
		Chat:          tg.Chat{ID: -100, Type: "channel", Title: "My Channel"},
		OldChatMember: tg.ChatMember{Status: "administrator"}, NewChatMember: tg.ChatMember{Status: "member"},
	}})
	if got := r.sentTo(owner); len(got) != 1 || !strings.Contains(got[0].text, "ادمین") {
		t.Fatalf("%+v", got)
	}
}

func TestListShowsUsageAndCapProgress(t *testing.T) {
	r, _ := setupLocks(t)
	r.build(t, "abc")
	r.say(owner, "/gl add @mychannel cap=10")
	r.say(owner, "/lock abc -100")
	r.chatMember(tg.Chat{ID: -100, Type: "channel"}, 71, "left", "member")
	r.tg.reset()
	r.say(owner, "/gl ls") // the list screen: progress against the cap
	txt := r.tg.last().text
	if !strings.Contains(txt, "1 از 10 عضو") {
		t.Fatalf("%s", txt)
	}
	l, _ := r.st.LockLibrary(context.Background())
	r.press(owner, fmt.Sprintf("gl:o:%d", l[0].ID)) // one lock: how many codes use it
	if txt := r.tg.last().text; !strings.Contains(txt, "کدهای دارای این قفل: 1") {
		t.Fatalf("%s", txt)
	}
}

func TestInlineSearchListsNothingWhileAMandatoryLibraryLockGatesEveryCode(t *testing.T) {
	r, lt := setupLocks(t)
	r.build(t, "abc")
	inline := &inlineTG{lockTG: lt}
	b, err := bot.New(inline, r.st, r.sp, r.mem, bot.Config{BotID: botSelf, TokenFingerprint: fp, Instance: "inst_bot"}, time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ask := func() {
		b.Handle(context.Background(), tg.Update{InlineQuery: &tg.InlineQuery{ID: "q", From: tg.User{ID: user}, Query: "abc"}})
	}
	ask()
	if inline.results != 1 {
		t.Fatalf("an ungated code is searchable: %d", inline.results)
	}
	r.say(owner, "/gl add @mychannel optional")
	ask()
	if inline.results != 1 {
		t.Fatalf("an optional lock gates nothing: %d", inline.results)
	}
	lib, _ := r.st.LockLibrary(context.Background())
	r.say(owner, "/gl mode "+strconv.FormatInt(lib[0].ID, 10)+" mandatory")
	ask()
	if inline.results != 0 {
		t.Fatalf("a mandatory library lock gates every code, so nothing is listed: %d", inline.results)
	}
}

type inlineTG struct {
	*lockTG
	results int
}

func (f *inlineTG) AnswerInlineQuery(_ context.Context, _ string, r []tg.InlineResult) error {
	f.results = len(r)
	return nil
}
