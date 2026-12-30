package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"

	"github.com/mrjvadi/products/kit/emojilib"
	"github.com/mrjvadi/products/kit/emojilib/emojitest"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// demoEmoji is the library of the harness when PANELDEV_EMOJI names a folder of
// .webm and .webp pictures: it keeps them all and, after a seed, puts some into
// captions, the upload queue and a broadcast.
func demoEmoji(ctx context.Context, st *store.Store, seeded bool) (*emojilib.Library, error) {
	dir := os.Getenv("PANELDEV_EMOJI")
	if dir == "" {
		return nil, nil
	}
	lib, err := emojilib.New(emojilib.Options{Store: emojilib.PGStore{Pool: st.Pool()}, Telegram: emojitest.Pictures{Dir: dir}})
	if err != nil || !seeded {
		return lib, err
	}
	for n := 1; n <= 42; n++ {
		if err := lib.Keep(ctx, 1, strconv.Itoa(n)); err != nil {
			return nil, fmt.Errorf("emoji %d: %w", n, err)
		}
	}
	return lib, seedEmojiTexts(ctx, st)
}

// captioned is a caption with the emoji of ids around its words.
func captioned(before, after string, first, last int) (string, []byte, error) {
	text, ents := emojilib.Compose([]emojilib.Piece{
		{Text: "🔥", ID: strconv.Itoa(first)}, {Text: " " + before + "\n" + after + " "}, {Text: "✅", ID: strconv.Itoa(last)}})
	kept := make([]code.Entity, len(ents))
	for i, e := range ents {
		kept[i] = code.Entity{Type: e.Type, Offset: e.Offset, Length: e.Length, CustomEmojiID: e.CustomEmojiID}
	}
	raw, err := json.Marshal(kept)
	return text, raw, err
}

func seedEmojiTexts(ctx context.Context, st *store.Store) error {
	for _, s := range []struct {
		query         string
		before, after string
		first, last   int
	}{
		{`update code_items set caption = $1, caption_entities = $2 where code_id = 'c_dev_24' and position = 0`,
			"قسمت اول دورهٔ فتوشاپ منتشر شد", "فایل تمرین داخل همین پیام است", 1, 10},
		{`update code_items set caption = $1, caption_entities = $2 where code_id = 'c_dev_24' and position = 2`,
			"هدیهٔ همراه دوره", "فقط تا آخر هفته", 4, 14},
		{`update upload_requests set caption = $1, caption_entities = $2 where telegram_id = 5550001`,
			"عکس‌های سفر شمال", "جنگل و دریا در یک روز", 5, 9},
		{`update upload_requests set caption = $1, caption_entities = $2 where telegram_id = 5550003`,
			"جزوهٔ درس شبکه، فصل سوم", "با حل تمرین‌ها", 23, 10},
	} {
		text, ents, err := captioned(s.before, s.after, s.first, s.last)
		if err != nil {
			return err
		}
		if _, err := st.Pool().Exec(ctx, s.query, text, ents); err != nil {
			return fmt.Errorf("emoji captions: %w", err)
		}
	}
	html := `<tg-emoji emoji-id="1">📣</tg-emoji> <b>تخفیف آخر هفته</b>` + "\n" +
		`همهٔ دوره‌ها ۳۰٪ ارزان‌تر <tg-emoji emoji-id="15">🎁</tg-emoji>`
	_, err := st.CreateBroadcast(ctx, store.Broadcast{Kind: "text", Text: html, ParseHTML: true, CreatedBy: 1})
	return err
}
