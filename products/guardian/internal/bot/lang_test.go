package bot_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/guardian/internal/bot"
	"github.com/mrjvadi/products/guardian/internal/botcopy"
	"github.com/mrjvadi/products/guardian/internal/texts"
	"github.com/mrjvadi/products/kit/bottext"
	kitlang "github.com/mrjvadi/products/kit/lang"
)

// menus is a fakeTG that also takes command menus and descriptions.
type menus struct {
	*fakeTG
	commands map[string][]string // "chat:language" -> names
	about    map[string]string
}

func (m *menus) SetMyCommandsLang(_ context.Context, s tg.BotCommandScope, code string, cmds []tg.BotCommand) error {
	var names []string
	for _, c := range cmds {
		names = append(names, c.Command+" "+c.Description)
	}
	m.commands[itoa(s.ChatID)+":"+code] = names
	return nil
}

func (m *menus) DeleteMyCommandsLang(_ context.Context, s tg.BotCommandScope, code string) error {
	delete(m.commands, itoa(s.ChatID)+":"+code)
	return nil
}
func (m *menus) GetMyDescription(_ context.Context, c string) (string, error) { return m.about[c], nil }
func (m *menus) SetMyDescription(_ context.Context, c, t string) error        { m.about[c] = t; return nil }
func (m *menus) GetMyShortDescription(_ context.Context, c string) (string, error) {
	return m.about["short:"+c], nil
}

func (m *menus) SetMyShortDescription(_ context.Context, c, t string) error {
	m.about["short:"+c] = t
	return nil
}

// speaking rebuilds the rig's bot with a language and users who may choose.
func speaking(t *testing.T) (*rig, *kitlang.Bot, *menus) {
	t.Helper()
	r := setup(t)
	speech, err := botcopy.NewLang(t.Context(), r.st, kitlang.BotOptions{})
	if err != nil {
		t.Fatal(err)
	}
	words, err := botcopy.New(r.st.Pool(), r.st, botcopy.Options{Lang: speech})
	if err != nil {
		t.Fatal(err)
	}
	api := &menus{fakeTG: r.tg, commands: map[string][]string{}, about: map[string]string{}}
	b, err := bot.New(api, r.st, bot.Config{Username: "my_guard_bot", PanelURL: "https://panel.example/go/inst_G", Box: r.box,
		Limiter: &bot.MemoryLimiter{}, Words: words, Lang: speech, Users: kitlang.PGUsers{Pool: r.st.Pool()}},
		func() time.Time { return r.now }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot, r.words = b, words
	return r, speech, api
}

func (r *rig) reword(values map[string]string) {
	r.t.Helper()
	store := bottext.NewPGStore(r.st.Pool())
	now, err := store.Load(context.Background())
	if err != nil {
		r.t.Fatal(err)
	}
	changes := map[string]bottext.Override{}
	for k, v := range values {
		changes[k] = bottext.Override{Value: &v}
	}
	if _, err := store.Save(context.Background(), owner, now.Version, changes); err != nil {
		r.t.Fatal(err)
	}
	r.words.Forget()
}

func TestStillNotJoinedNamesTheChannel(t *testing.T) {
	r, _, _ := speaking(t)
	r.lock(-1001, "Main", "https://t.me/mainchan")
	r.lock(-1002, "News", "https://t.me/newschan")
	r.start(alice, r.code.Code)
	if got := r.tg.last().text; !strings.Contains(got, "اول عضو شوید") {
		t.Fatal(got)
	}
	r.tg.members[[2]int64{-1001, alice}] = "member"
	r.press(alice, "ck:"+r.code.Code)
	s := r.tg.last()
	if !strings.Contains(s.text, "هنوز عضو «News» نشده‌اید.") || strings.Contains(s.text, "Main") {
		t.Fatal(s.text)
	}
	if !slices.Equal(r.tg.toasts, []string{"هنوز عضو «News» نشده‌اید."}) {
		t.Fatal(r.tg.toasts)
	}
}

func TestTheOwnersWordsAreSentByteForByte(t *testing.T) {
	r, speech, _ := speaking(t)
	r.lock(-1001, "Main", "https://t.me/mainchan")
	const join, button = "🔥🔥 <b>عضو شو</b>  دیگه!!\n\n\nكيف 123", "بزن بریم"
	r.reword(map[string]string{texts.KeyJoin: join, texts.KeyBtnJoined: button})
	r.start(alice, r.code.Code)
	s := r.tg.last()
	if s.text != join || s.kb.InlineKeyboard[1][0].Text != button {
		t.Fatalf("%q %+v", s.text, s.kb)
	}
	r.press(alice, "ck:"+r.code.Code) // they reworded only the join message: it stays
	if got := r.tg.last().text; got != join {
		t.Fatalf("%q", got)
	}
	r.reword(map[string]string{texts.KeyJoinMissing: "هنوز {channels} مانده"})
	r.press(alice, "ck:"+r.code.Code)
	if got := r.tg.last().text; got != "هنوز «Main» مانده" {
		t.Fatalf("%q", got)
	}
	// what they wrote is Persian; English keeps its own words
	if err := speech.Set(t.Context(), "en"); err != nil {
		t.Fatal(err)
	}
	r.start(alice, r.code.Code)
	s = r.tg.last()
	if !strings.Contains(s.text, "Join first") || s.kb.InlineKeyboard[1][0].Text != "✅ I’ve joined" {
		t.Fatalf("%q %+v", s.text, s.kb)
	}
}

func TestAUserMayChooseOnlyWhileTheFeatureIsOn(t *testing.T) {
	r, _, _ := speaking(t)
	r.say(alice, "/start")
	if r.tg.last().kb != nil {
		t.Fatal("no language button while users do not choose")
	}
	r.press(alice, "lg:en")
	if got := r.tg.last().text; !strings.Contains(got, "سلام") {
		t.Fatal(got)
	}
	r.setting("feature.user_language", "1")
	r.say(alice, "/start")
	if kb := r.tg.last().kb; kb == nil || kb.InlineKeyboard[0][0].CallbackData != "lg" {
		t.Fatal(kb)
	}
	r.say(alice, "/lang")
	if kb := r.tg.last().kb; kb == nil || len(kb.InlineKeyboard) != 2 || kb.InlineKeyboard[0][0].Text != "✅ فارسی" {
		t.Fatal(kb)
	}
	r.press(alice, "lg:en")
	if got := r.tg.last().text; !strings.Contains(got, "Hi") {
		t.Fatal(got)
	}
	r.say(alice, "/help")
	if got := r.tg.last().text; !strings.Contains(got, "Help") {
		t.Fatal(got)
	}
	r.say(alice+1, "/help")
	if got := r.tg.last().text; !strings.Contains(got, "راهنما") {
		t.Fatal("another user's language changed", got)
	}
	r.setting("feature.user_language", "0")
	r.say(alice, "/help")
	if got := r.tg.last().text; !strings.Contains(got, "راهنما") {
		t.Fatal(got)
	}
}

func TestAChoiceSetsTheChatsMenuAndGoingBackRemovesIt(t *testing.T) {
	r, _, api := speaking(t)
	r.setting("feature.user_language", "1")
	r.press(alice, "lg:en")
	chat := itoa(alice) + ":"
	if got := api.commands[chat]; !slices.Equal(got, []string{"start Start", "help Help", "lang Change language"}) {
		t.Fatal(got)
	}
	delete(api.commands, chat)
	r.say(alice, "/help")
	if _, set := api.commands[chat]; set {
		t.Fatal("a message must not write the menu")
	}
	api.commands[chat] = []string{"old"}
	r.press(alice, "lg:fa")
	if _, set := api.commands[chat]; set {
		t.Fatal(api.commands)
	}
	r.press(owner, "lg:en")
	if got := api.commands[itoa(owner)+":"]; !slices.Contains(got, "panel Admin panel") {
		t.Fatal(got)
	}
}

func TestATextNamesARenamedButton(t *testing.T) {
	r, _, _ := speaking(t)
	r.lock(-1001, "Main", "https://t.me/mainchan")
	r.reword(map[string]string{texts.KeyBtnJoined: "✨ پیوستم"})
	r.start(alice, r.code.Code)
	if got := r.tg.last().text; !strings.Contains(got, "بعد «پیوستم» را بزنید.") {
		t.Fatal(got)
	}
}

func TestMenusAndDescriptionFollowTheLanguage(t *testing.T) {
	r, speech, api := speaking(t)
	r.bot.SyncCommands(t.Context())
	if got := api.commands["0:"]; !slices.Equal(got, []string{"start شروع", "help راهنما"}) {
		t.Fatal(got)
	}
	if !strings.HasPrefix(api.about[""], "لینک") || api.about["en"] != "" {
		t.Fatal(api.about)
	}
	if err := speech.Set(t.Context(), "en"); err != nil {
		t.Fatal(err)
	}
	r.bot.SyncCommands(t.Context())
	want := []string{"start Start", "help Help", "panel Admin panel", "report Lock reports"}
	if got := api.commands[itoa(owner)+":"]; !slices.Equal(got, want) || api.about["short:"] != "Get files from channel links" {
		t.Fatal(got, api.about)
	}
}

func TestTheLockNoticeIsInTheAdminsLanguage(t *testing.T) {
	r, speech, _ := speaking(t)
	if err := speech.Set(t.Context(), "en"); err != nil {
		t.Fatal(err)
	}
	r.lock(-1001, "Main", "https://t.me/mainchan")
	r.tg.failing[-1001] = true
	r.start(alice, r.code.Code)
	found := false
	for _, o := range r.tg.out {
		found = found || o.chat == owner && strings.Contains(o.text, "The lock “Main” is broken")
	}
	if !found {
		t.Fatal(r.tg.out)
	}
}
