package bot_test

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui/uitest"
	"github.com/mrjvadi/products/uploader/internal/grouping"
)

func groupingSetup(t *testing.T) *intakeRig {
	t.Helper()
	r := intakeSetup(t)
	if err := r.st.SetSetting(context.Background(), grouping.SettingOn, "1"); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *intakeRig) send(from, msg int64, album, fileName string) {
	r.bot.Handle(context.Background(), tg.Update{Message: &tg.Message{
		MessageID: msg, MediaGroupID: album, From: &tg.User{ID: from}, Chat: tg.Chat{ID: from, Type: "private"},
		Document: &tg.FileRef{FileID: "F" + strconv.FormatInt(msg, 10), FileUniqueID: "u" + strconv.FormatInt(msg, 10), FileName: fileName},
	}})
}

// proposal closes the window and returns the message and the batch's id.
func (r *intakeRig) proposal(t *testing.T) (sent, string) {
	t.Helper()
	r.wait(11 * time.Second)
	r.tick()
	m := r.tg.last()
	if m.kb == nil {
		t.Fatalf("no proposal: %q", m.text)
	}
	data := m.kb.InlineKeyboard[0][0].CallbackData
	return m, data[strings.LastIndex(data, ":")+1:]
}

func (r *intakeRig) choose(owner int64, choice, batch string) {
	if choice == string(grouping.AsProposed) {
		choice = "prop"
	}
	r.press(owner, "ig:"+choice+":"+batch)
	r.tick()
}

func theEpisodes(r *intakeRig) {
	r.send(owner, 1, "", "Dark.S01E01.1080p.mkv")
	r.send(owner, 2, "", "Dark.S01E01.480p.mkv")
	r.send(owner, 3, "", "Dark.S01E02.720p.mkv")
}

func TestGroupingIsOffUntilSwitchedOn(t *testing.T) {
	r := intakeSetup(t)
	r.send(owner, 1, "", "a.mkv")
	if !strings.Contains(r.tg.last().text, "فایل دریافت شد") {
		t.Fatalf("the offer of 0.2.0: %q", r.tg.last().text)
	}
	r.wait(time.Minute)
	before := len(r.tg.out)
	r.tick()
	if len(r.tg.out) != before {
		t.Fatal("something was proposed")
	}
}

func TestFilesThatArriveTogetherGetOneMessageAfterTheWindow(t *testing.T) {
	r := groupingSetup(t)
	r.send(owner, 1, "", "Dark.S01E01.1080p.mkv")
	r.wait(8 * time.Second)
	r.tick()
	r.send(owner, 2, "", "Dark.S01E01.480p.mkv") // the window counts from the last file
	r.wait(8 * time.Second)
	r.tick()
	if len(r.tg.out) != 0 {
		t.Fatalf("answered during the window: %q", r.tg.last().text)
	}
	r.wait(3 * time.Second)
	r.tick()
	r.tick()
	if len(r.tg.out) != 1 || !strings.Contains(r.tg.last().text, "2 فایل دریافت شد") || !strings.Contains(r.tg.last().text, "کیفیت 480، 1080") {
		t.Fatalf("%d messages: %q", len(r.tg.out), r.tg.last().text)
	}
	if len(r.codes(t)) != 0 {
		t.Fatal("a code was made without a tap")
	}
}

func TestEachChoiceMakesWhatItSays(t *testing.T) {
	for choice, want := range map[string][]string{
		"proposed": {"F2+F1", "F3"},
		"one":      {"F1+F2+F3"},
		"each":     {"F1", "F2", "F3"},
		"no":       nil,
	} {
		t.Run(choice, func(t *testing.T) {
			r := groupingSetup(t)
			theEpisodes(r)
			m, batch := r.proposal(t)
			for _, p := range uitest.CheckScreen(m.text, m.kb, uitest.Opts{NavExempt: true, AllowLatin: []string{"dark"}}) {
				t.Errorf("screen: %s", p)
			}
			r.choose(owner, choice, batch)
			r.choose(owner, choice, batch) // a second tap changes nothing
			r.restart(t)
			r.tick()
			if got := sorted(r.codes(t)); !slices.Equal(got, want) {
				t.Fatalf("codes: %v, want %v", got, want)
			}
		})
	}
}

func TestOnlyTheSenderDecidesAboutTheirFiles(t *testing.T) {
	r := groupingSetup(t)
	if err := r.st.SaveAdmin(context.Background(), admin.Admin{TelegramID: 55, Perms: admin.Perms{ManageCodes: true}}, owner); err != nil {
		t.Fatal(err)
	}
	theEpisodes(r)
	_, batch := r.proposal(t)
	r.choose(55, "one", batch)
	r.choose(user, "one", batch)
	if len(r.codes(t)) != 0 {
		t.Fatalf("someone else built the codes: %v", r.codes(t))
	}
}

func TestSomeoneWhoMayNotUploadIsNotCollected(t *testing.T) {
	r := groupingSetup(t)
	if err := r.st.SaveAdmin(context.Background(), admin.Admin{TelegramID: 55, Perms: admin.Perms{ViewStats: true}}, owner); err != nil {
		t.Fatal(err)
	}
	r.send(55, 1, "", "a.mkv")
	r.send(user, 2, "", "b.mkv")
	r.wait(time.Minute)
	r.tick()
	if strings.Contains(r.tg.fakeTG.joined(), "دریافت شد") {
		t.Fatalf("collected: %s", r.tg.fakeTG.joined())
	}
}

func TestARestartDuringTheWindowLosesNothingAndSplitsNothing(t *testing.T) {
	r := groupingSetup(t)
	r.send(owner, 1, "album", "one.pdf")
	r.wait(time.Minute) // the bot is down past the window
	r.restart(t)
	r.bot.HoldBatches(context.Background())
	r.tick()
	r.send(owner, 2, "album", "two.pdf") // still queued at Telegram when it came up
	r.send(owner, 2, "album", "two.pdf") // delivered twice
	m, batch := r.proposal(t)
	if len(r.tg.out) != 1 || !strings.Contains(m.text, "2 فایل دریافت شد") {
		t.Fatalf("%d messages: %q", len(r.tg.out), m.text)
	}
	r.choose(owner, "each", batch)
	if got := r.codes(t); !slices.Equal(got, []string{"F1+F2"}) {
		t.Fatalf("an album is one post: %v", got)
	}
}

func TestTheExplicitUploadIsUnchangedWhileGroupingIsOn(t *testing.T) {
	r := groupingSetup(t)
	r.say(owner, "/newcode mine Title")
	r.send(owner, 1, "", "a.mkv")
	r.send(owner, 2, "", "b.mkv")
	r.say(owner, "/done")
	r.wait(time.Minute)
	r.tick()
	if got := r.codes(t); !slices.Equal(got, []string{"F1+F2"}) || strings.Contains(r.tg.fakeTG.joined(), "پیشنهاد من") {
		t.Fatalf("%v", got)
	}
}

func TestTheOwnerSetsGroupingInTheBot(t *testing.T) {
	r := intakeSetup(t)
	ctx := context.Background()
	r.press(owner, "igs:t")
	r.press(owner, "igs:w:30")
	on, _ := r.st.Setting(ctx, grouping.SettingOn)
	window, _ := r.st.Setting(ctx, grouping.SettingWindow)
	if on != "1" || window != "30" {
		t.Fatalf("on=%q window=%q", on, window)
	}
	r.press(owner, "igs:w:3")
	r.press(user, "igs:t")
	on, _ = r.st.Setting(ctx, grouping.SettingOn)
	window, _ = r.st.Setting(ctx, grouping.SettingWindow)
	if on != "1" || window != "30" {
		t.Fatalf("on=%q window=%q", on, window)
	}
	last := r.tg.last()
	for _, p := range uitest.CheckScreen(strings.TrimPrefix(last.text, "[edit] "), last.kb, uitest.Opts{}) {
		t.Errorf("screen: %s", p)
	}
}
