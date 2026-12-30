package premium_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/promo/internal/premium"
)

var now = time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

// fakeBot is a Bot API for one channel: keepsEmoji is whether Telegram keeps a
// custom emoji entity of a message this bot sends.
type fakeBot struct {
	keepsEmoji bool
	sendErr    error
	deleteErr  error
	sent       []tg.SendOpts
	deleted    []int64
}

func (f *fakeBot) SendMessageOpts(_ context.Context, _ int64, text string, o tg.SendOpts) (tg.Message, error) {
	if f.sendErr != nil {
		return tg.Message{}, f.sendErr
	}
	f.sent = append(f.sent, o)
	m := tg.Message{MessageID: 77, Text: text}
	for _, e := range o.CaptionEntities {
		if f.keepsEmoji {
			m.Entities = append(m.Entities, e)
		}
	}
	return m, nil
}

func (f *fakeBot) DeleteMessage(_ context.Context, _, id int64) error {
	f.deleted = append(f.deleted, id)
	return f.deleteErr
}

type fakeStore struct {
	servable bool
	saved    []bool
	chat     int64
}

func (s *fakeStore) CanServe(context.Context, int64) (bool, error) { return s.servable, nil }
func (s *fakeStore) SavePremium(_ context.Context, capable bool, chat int64, _ time.Time) error {
	s.saved, s.chat = append(s.saved, capable), chat
	return nil
}

func run(bot *fakeBot, st *fakeStore) (premium.Result, error) {
	return premium.New(bot, st, func() time.Time { return now }, nil).Check(context.Background(), -100)
}

func TestABotThatKeepsTheCustomEmojiIsCapableAndTheTestMessageIsDeleted(t *testing.T) {
	bot, st := &fakeBot{keepsEmoji: true}, &fakeStore{servable: true}
	res, err := run(bot, st)
	if err != nil || !res.Capable || res.Left || !res.CheckedAt.Equal(now) {
		t.Fatalf("%+v %v", res, err)
	}
	if len(bot.sent) != 1 || bot.sent[0].CaptionEntities[0].Type != "custom_emoji" || bot.sent[0].CaptionEntities[0].CustomEmojiID == "" {
		t.Fatal("the test message carries exactly one custom emoji entity:", bot.sent)
	}
	if len(bot.deleted) != 1 || bot.deleted[0] != 77 {
		t.Fatal("the test message must not stay in the channel:", bot.deleted)
	}
	if len(st.saved) != 1 || !st.saved[0] || st.chat != -100 {
		t.Fatal("the verdict is stored with the channel it was tested in:", st)
	}
}

func TestABotWhoseEntityWasStrippedIsNotCapableAndTheMessageIsStillDeleted(t *testing.T) {
	bot, st := &fakeBot{keepsEmoji: false}, &fakeStore{servable: true}
	res, err := run(bot, st)
	if err != nil || res.Capable {
		t.Fatalf("%+v %v", res, err)
	}
	if len(bot.deleted) != 1 || len(st.saved) != 1 || st.saved[0] {
		t.Fatal("deleted and stored as not capable:", bot.deleted, st.saved)
	}
}

func TestAChannelTheBotCannotPostInIsRefusedBeforeAnythingIsSent(t *testing.T) {
	bot, st := &fakeBot{}, &fakeStore{servable: false}
	if _, err := run(bot, st); !errors.Is(err, premium.ErrChannel) {
		t.Fatal(err)
	}
	if len(bot.sent) != 0 || len(st.saved) != 0 {
		t.Fatal("nothing sent, nothing stored")
	}
}

func TestAFailedPostSaysNothingAboutPremiumAndStoresNothing(t *testing.T) {
	bot, st := &fakeBot{sendErr: errors.New("boom")}, &fakeStore{servable: true}
	if _, err := run(bot, st); err == nil {
		t.Fatal("the failure must reach the admin")
	}
	if len(st.saved) != 0 || len(bot.deleted) != 0 {
		t.Fatal("a failed test proves nothing:", st.saved)
	}
}

func TestATestMessageThatCannotBeDeletedIsReportedButTheVerdictStands(t *testing.T) {
	bot, st := &fakeBot{keepsEmoji: true, deleteErr: errors.New("nope")}, &fakeStore{servable: true}
	res, err := run(bot, st)
	if err != nil || !res.Capable || !res.Left || len(st.saved) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
}
