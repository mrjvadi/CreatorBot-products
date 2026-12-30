package pipeline_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/mrjvadi/mediaarchive/internal/pipeline"
	"github.com/mrjvadi/mediaarchive/internal/store"
	"github.com/mrjvadi/mediaarchive/internal/tg"
)

// epLabel is how this test bot labels the button of one episode in one quality.
func epLabel(ep int, q string) string { return "E" + pad(ep) + " " + q + "p" }

// darkBot answers /start with the file of episode 10 and a button for every
// episode 1..9 in two qualities; pressing one gives that file.
func darkBot() *fakeBot {
	b := newFakeBot("@DarkBot")
	var labels []string
	for ep := 1; ep <= 9; ep++ {
		for _, q := range []string{"720", "1080"} {
			labels = append(labels, epLabel(ep, q))
		}
	}
	b.onStart = func(b *fakeBot) {
		m := episodeFile(2, 10, "720")
		m["reply_markup"] = buttons(labels...)
		b.add(m)
	}
	b.anyPress = func(b *fakeBot, _ int, label string) {
		ep, _ := strconv.Atoi(label[1:3])
		b.add(episodeFile(2, ep, strings.TrimSuffix(label[4:], "p")))
	}
	return b
}

// archiveWithTwoOldEpisodes publishes episodes 1 and 2 (720p) of Dark from
// direct posts, then lets the post for episode 10 arrive.
func archiveWithTwoOldEpisodes(e *env, bot *fakeBot) {
	hist := &history{}
	hist.add(fileMsg(10, "Dark.S02E01.720p.mkv", 5001, "Dark S02E01"))
	hist.add(fileMsg(11, "Dark.S02E02.720p.mkv", 5002, "Dark S02E02"))
	e.ag.On("read_messages", hist.reads("@src")).On("forward_messages", forwards())
	e.until(40, func() bool { return e.published() == 2 })
	bot.install(e.ag)
	hist.add(textMsg(20, "سریال Dark فصل 2 قسمت 10 https://t.me/DarkBot?start=ep10"))
}

func assertNoRepeats(t *testing.T, e *env, bot *fakeBot) {
	t.Helper()
	if r := repeated(bot.pressed()); r != "" {
		t.Fatalf("the button %q was pressed twice", r)
	}
	assertForwardedOnce(t, e)
}

// assertForwardedOnce checks no message was forwarded twice and no forward
// carried more than an album.
func assertForwardedOnce(t *testing.T, e *env) {
	t.Helper()
	var all []string
	for _, call := range forwardedIDs(e) {
		for _, id := range call {
			all = append(all, strconv.Itoa(id))
		}
	}
	if r := repeated(all); r != "" {
		t.Fatalf("message %s was forwarded twice", r)
	}
	for _, call := range forwardedIDs(e) {
		if len(call) > 10 {
			t.Fatalf("a forward carried %d messages", len(call))
		}
	}
}

func TestAPostForEpisodeTenTakesWhatItsBotOffersInOnePassAndSkipsWhatIsHeld(t *testing.T) {
	e := newEnv(t)
	bot := darkBot()
	archiveWithTwoOldEpisodes(e, bot)
	if !e.until(400, func() bool { return e.published() == 19 }) {
		t.Fatalf("published %d presses %v", e.published(), bot.pressed())
	}
	if len(bot.pressed()) != 16 {
		t.Fatalf("pressed %d buttons: %v", len(bot.pressed()), bot.pressed())
	}
	for _, p := range bot.pressed() {
		if strings.HasSuffix(p, epLabel(1, "720")) || strings.HasSuffix(p, epLabel(2, "720")) {
			t.Fatalf("a held episode was fetched again: %s", p)
		}
	}
	assertNoRepeats(t, e, bot)
	if e.ag.Count("send_message") != 1 {
		t.Fatalf("the bot was started %d times", e.ag.Count("send_message"))
	}
	for _, c := range e.ag.Calls() {
		if c.Tool == "read_messages" && c.Args.Str("peer") != "@src" && c.Args.Str("peer") != "@DarkBot" {
			t.Fatalf("it looked somewhere else: %v", c.Args)
		}
	}
	if ps := e.item(20, 0); ps.State != store.StatePublished || ps.GroupKey != "s|dark" {
		t.Fatalf("%+v", ps)
	}
}

func TestACrashInTheMiddleOfABatchResumesWithoutRepeatingAnything(t *testing.T) {
	e := newEnv(t)
	bot := darkBot()
	archiveWithTwoOldEpisodes(e, bot)
	for i := 0; i < 60 && e.published() < 19; i++ {
		e.steps(7)
		e.build() // a restart: nothing in memory survives
	}
	if e.published() != 19 {
		t.Fatalf("published %d", e.published())
	}
	assertNoRepeats(t, e, bot)
	if e.ag.Count("send_message") != 1 || len(bot.pressed()) != 16 {
		t.Fatalf("starts %d presses %d", e.ag.Count("send_message"), len(bot.pressed()))
	}
}

func TestAPressWhoseOutcomeWasNeverStoredIsCountedAsMadeAndNotRepeated(t *testing.T) {
	e := newEnv(t)
	bot := darkBot()
	archiveWithTwoOldEpisodes(e, bot)
	e.until(60, func() bool { return len(bot.pressed()) >= 1 })
	lead := e.item(20, 0)
	// The press of E05 720p was made, the worker died before saving it.
	key := pipeline.ClickKey(findMsgWith(t, bot, epLabel(5, "720")), pipeline.NavButton{Button: buttonOf(epLabel(5, "720"))})
	if f, err := e.st.BeginFlight(context.Background(), lead.ID, "nav:"+key, e.clk.Now()); err != nil || f != store.FlightGo {
		t.Fatalf("%v %v", f, err)
	}
	e.build()
	e.until(500, func() bool { return e.published() >= 18 })
	for _, p := range bot.pressed() {
		if strings.HasSuffix(p, epLabel(5, "720")) {
			t.Fatalf("the press that may have been made was made again: %v", bot.pressed())
		}
	}
	if it := e.item(20, 0); it.State == store.StateUncertain {
		t.Fatalf("a recovered press parked the item: %+v", it)
	}
}

// findMsgWith is the bot's message that carries a button with this label.
func findMsgWith(t *testing.T, b *fakeBot, label string) tg.Message {
	t.Helper()
	for id := range b.msgs {
		m := b.message(id)
		for _, btn := range m.Buttons() {
			if btn.Text == label {
				return m
			}
		}
	}
	t.Fatalf("no message has a button %q", label)
	return tg.Message{}
}

func buttonOf(label string) tg.Button { return tg.Button{Text: label, Kind: "callback"} }

// postFor puts one bot-link post in a source that has nothing else.
func postFor(e *env, bot *fakeBot, text string) {
	hist := &history{}
	hist.add(textMsg(20, text))
	e.ag.On("read_messages", hist.reads("@src")).On("forward_messages", forwards())
	bot.install(e.ag)
}

func count(xs []string, pred func(string) bool) int {
	n := 0
	for _, x := range xs {
		if pred(x) {
			n++
		}
	}
	return n
}

func TestAListThatNeverEndsIsFollowedForTenPagesAndNoFurther(t *testing.T) {
	e := newEnv(t)
	bot := newFakeBot("@PagerBot")
	page := 0
	var menu int
	show := func(b *fakeBot) {
		b.edit(menu, buttons(
			"قسمت "+strconv.Itoa(90-2*page), "قسمت "+strconv.Itoa(89-2*page), "بعدی ▶"))
	}
	bot.onStart = func(b *fakeBot) {
		b.add(episodeFile(2, 10, "720"))
		menu = b.add(map[string]any{"text": "قسمت‌ها"})
		show(b)
	}
	bot.onPress["بعدی ▶"] = func(b *fakeBot, _ int) { page++; show(b) }
	bot.anyPress = func(b *fakeBot, _ int, label string) {
		ep, _ := strconv.Atoi(strings.TrimPrefix(label, "قسمت "))
		b.add(episodeFile(2, ep, "720"))
	}
	postFor(e, bot, "سریال Dark فصل 2 قسمت 10 https://t.me/PagerBot?start=p")
	if !e.until(800, func() bool { return e.published() >= 23 }) {
		t.Fatalf("published %d, presses %d", e.published(), len(bot.pressed()))
	}
	e.steps(20)
	pages := count(bot.pressed(), func(p string) bool { return strings.HasSuffix(p, "بعدی ▶") })
	if pages != 10 || e.published() != 23 {
		t.Fatalf("pages %d published %d", pages, e.published())
	}
	assertForwardedOnce(t, e) // «next» sits on the same message on every page
}

func TestAPostIsNeverTakenBeyondEightyFiles(t *testing.T) {
	e := newEnv(t)
	bot := newFakeBot("@BigBot")
	var labels []string
	for ep := 1; ep <= 100; ep++ {
		labels = append(labels, "قسمت "+strconv.Itoa(ep))
	}
	bot.onStart = func(b *fakeBot) {
		for i := 0; i < 100; i += 25 {
			m := episodeFile(1, 101+i/25, "720")
			m["reply_markup"] = buttons(labels[i : i+25]...)
			b.add(m)
		}
	}
	bot.anyPress = func(b *fakeBot, _ int, label string) {
		ep, _ := strconv.Atoi(strings.TrimPrefix(label, "قسمت "))
		b.add(episodeFile(1, ep, "720"))
	}
	postFor(e, bot, "سریال Dark فصل 1 https://t.me/BigBot?start=all")
	e.until(3000, func() bool { return e.published() >= 80 })
	e.steps(40)
	items, _, err := e.st.Items(context.Background(), store.ItemFilter{SourceID: e.src.ID, Limit: 200})
	if err != nil || len(items) != 80 || e.published() != 80 {
		t.Fatalf("items %d published %d err %v", len(items), e.published(), err)
	}
	assertNoRepeats(t, e, bot)
}

func TestAJoinWallInTheMiddleOfTheWalkIsPassedAndTheWalkContinues(t *testing.T) {
	e := newEnv(t)
	bot := newFakeBot("@WallBot")
	bot.onStart = func(b *fakeBot) {
		m := episodeFile(2, 10, "720")
		m["reply_markup"] = buttons(epLabel(5, "720"), epLabel(6, "720"))
		b.add(m)
	}
	bot.onPress[epLabel(5, "720")] = func(b *fakeBot, _ int) {
		b.add(map[string]any{"text": "join first: https://t.me/PublicChan", "reply_markup": buttons("✅ عضو شدم")})
	}
	bot.onPress["✅ عضو شدم"] = func(b *fakeBot, _ int) { b.add(episodeFile(2, 5, "720")) }
	bot.onPress[epLabel(6, "720")] = func(b *fakeBot, _ int) { b.add(episodeFile(2, 6, "720")) }
	postFor(e, bot, "Dark S02E10 https://t.me/WallBot?start=w")
	if !e.until(400, func() bool { return e.published() == 3 }) {
		t.Fatalf("published %d presses %v", e.published(), bot.pressed())
	}
	if e.ag.Count("join") != 1 || len(bot.pressed()) != 3 || !strings.HasSuffix(bot.pressed()[1], "✅ عضو شدم") {
		t.Fatalf("joins %d presses %v", e.ag.Count("join"), bot.pressed())
	}
	assertNoRepeats(t, e, bot)
}

func TestEveryBotLinkOfAPostIsFollowedInOrderAsOneBatch(t *testing.T) {
	e := newEnv(t)
	first, second := newFakeBot("@FirstBot"), newFakeBot("@SecondBot")
	first.onStart = func(b *fakeBot) { b.add(episodeFile(1, 1, "720")) }
	second.onStart = func(b *fakeBot) { b.add(episodeFile(1, 2, "720")) }
	hist := &history{}
	hist.add(textMsg(20, "Dark S01\nhttps://t.me/FirstBot?start=a\nhttps://t.me/SecondBot?start=b"))
	e.ag.On("read_messages", hist.reads("@src")).On("forward_messages", forwards())
	first.install(e.ag)
	second.install(e.ag)
	if !e.until(200, func() bool { return e.published() == 2 }) {
		t.Fatalf("published %d", e.published())
	}
	var starts []string
	for _, c := range callsOf(e, "send_message") {
		starts = append(starts, c.Args.Str("peer")+" "+c.Args.Str("text"))
	}
	if strings.Join(starts, ";") != "@FirstBot /start a;@SecondBot /start b" {
		t.Fatalf("starts %v", starts)
	}
	a, b := e.item(20, 0), e.item(20, store.PartsPerLink)
	if a.State != store.StatePublished || b.State != store.StatePublished || a.GroupKey != b.GroupKey || a.PostID != b.PostID {
		t.Fatalf("%+v %+v", a, b)
	}
}

func TestFilesOfOnePostWithoutATitleWaitAsOneGroupAndGoOutTogetherAfterAFix(t *testing.T) {
	e := newEnv(t)
	bot := newFakeBot("@RawBot")
	bot.onStart = func(b *fakeBot) {
		for i := 1; i <= 3; i++ {
			b.add(fileMsg(0, "video_0"+strconv.Itoa(i)+".mp4", int64(900+i), ""))
		}
	}
	postFor(e, bot, "https://t.me/RawBot?start=raw")
	ctx := context.Background()
	e.until(100, func() bool { _, _, n, _ := e.st.ReviewGroups(ctx, 10, 0); return n == 3 })
	gs, total, files, err := e.st.ReviewGroups(ctx, 10, 0)
	if err != nil || total != 1 || files != 3 || len(gs[0].Items) != 3 {
		t.Fatalf("groups %d files %d: %v", total, files, err)
	}
	key, _, err := e.st.FixGroup(ctx, gs[0].Key, store.GroupPatch{Title: "Raw Show", Kind: "series"})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := e.st.DecideGroup(ctx, key, nil, true, true); err != nil || n != 3 {
		t.Fatalf("%d %v", n, err)
	}
	e.until(100, func() bool { return e.published() == 3 })
	if got := forwardedIDs(e); len(got) != 1 || len(got[0]) != 3 {
		items, _, _ := e.st.Items(ctx, store.ItemFilter{SourceID: e.src.ID, Limit: 20})
		for _, it := range items {
			t.Logf("item %d part %d %s %s %s key=%q", it.ID, it.Part, it.State, it.Step, it.Reason, it.GroupKey)
		}
		t.Fatalf("forward calls %v", got)
	}
}
