package bot_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/uploader/internal/bot"
)

// Lane B through the bot: a Telegram that takes send options, the real store.

type optSend struct {
	chat    int64
	kind    string
	fileID  string
	caption string
	opts    tg.SendOpts
}

type optText struct {
	chat int64
	text string
	opts tg.SendOpts
}

type optGroup struct {
	chat    int64
	media   []tg.InputMediaExt
	protect bool
}

// optTG adds the OptSender methods to the existing fake.
type optTG struct {
	*fakeTG
	omu    sync.Mutex
	sends  []optSend
	texts  []optText
	groups []optGroup
	// blockedChats answer 403 to file sends.
	blockedChats map[int64]bool
}

func (o *optTG) id() int64 {
	o.fakeTG.mu.Lock()
	defer o.fakeTG.mu.Unlock()
	o.fakeTG.nextID++
	return o.fakeTG.nextID
}

func (o *optTG) SendFileOpts(_ context.Context, chat int64, kind, fileID, caption string, op tg.SendOpts) (tg.Message, error) {
	o.omu.Lock()
	defer o.omu.Unlock()
	if o.blockedChats[chat] {
		return tg.Message{}, &tg.APIError{Code: 403, Description: "Forbidden: bot was blocked by the user"}
	}
	o.sends = append(o.sends, optSend{chat, kind, fileID, caption, op})
	return tg.Message{MessageID: o.id()}, nil
}

func (o *optTG) SendMessageOpts(_ context.Context, chat int64, text string, op tg.SendOpts) (tg.Message, error) {
	o.omu.Lock()
	defer o.omu.Unlock()
	o.texts = append(o.texts, optText{chat, text, op})
	return tg.Message{MessageID: o.id()}, nil
}

func (o *optTG) SendMediaGroupExt(_ context.Context, chat int64, media []tg.InputMediaExt, protect bool) ([]tg.Message, error) {
	o.omu.Lock()
	defer o.omu.Unlock()
	if o.blockedChats[chat] {
		return nil, &tg.APIError{Code: 403, Description: "Forbidden: bot was blocked by the user"}
	}
	o.groups = append(o.groups, optGroup{chat, media, protect})
	out := make([]tg.Message, len(media))
	for i := range out {
		out[i] = tg.Message{MessageID: o.id()}
	}
	return out, nil
}

func (o *optTG) GetChat(_ context.Context, ref string) (tg.Chat, error) {
	return tg.Chat{Title: "Title of " + ref}, nil
}

func (o *optTG) clear() {
	o.omu.Lock()
	defer o.omu.Unlock()
	o.sends, o.texts, o.groups = nil, nil, nil
	o.fakeTG.reset()
}

func (o *optTG) textsTo(chat int64) []string {
	o.omu.Lock()
	defer o.omu.Unlock()
	var out []string
	for _, t := range o.texts {
		if t.chat == chat {
			out = append(out, t.text)
		}
	}
	return out
}

// setupOpt is setup with a Telegram that takes send options.
func setupOpt(t *testing.T) (*rig, *optTG) {
	t.Helper()
	r := setup(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("UPLOADER_TEST_OWNER_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = conn.Exec(ctx, `select set_config('uploader.instance', 'inst_bot', false)`)
	if _, err := conn.Exec(ctx, `delete from preview_chats`); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close(ctx)

	o := &optTG{fakeTG: r.tg, blockedChats: map[int64]bool{}}
	b, err := bot.New(o, r.st, r.sp, r.mem, bot.Config{BotID: botSelf, TokenFingerprint: fp, Reporter: r.reports, Instance: "inst_bot"},
		func() time.Time { return *r.nowRef }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	return r, o
}

func (r *rig) sendMedia(from int64, kind, fileID, caption string, ents []tg.MessageEntity) {
	m := &tg.Message{MessageID: 1, From: &tg.User{ID: from}, Chat: tg.Chat{ID: from, Type: "private"},
		Caption: caption, CaptionEntities: ents}
	ref := &tg.FileRef{FileID: fileID, FileUniqueID: "u-" + fileID}
	switch kind {
	case "photo":
		m.Photo = []tg.FileRef{*ref}
	case "video":
		m.Video = ref
	case "document":
		m.Document = ref
	case "audio":
		m.Audio = ref
	case "sticker":
		m.Sticker = ref
	case "voice":
		m.Voice = ref
	}
	r.bot.Handle(context.Background(), tg.Update{Message: m})
}

func (r *rig) sendPhotoAsCover(from int64, fileID string) {
	r.sendMedia(from, "photo", fileID, "", nil)
}

// buildKinds makes a code from the given kinds, as the owner would.
func (r *rig) buildKinds(t *testing.T, slug string, kinds ...string) {
	t.Helper()
	r.now = r.now.Add(time.Second) // code ids are minted from the clock; keep them distinct
	r.say(owner, "/newcode "+slug+" Title")
	for i, k := range kinds {
		r.sendMedia(owner, k, fmt.Sprintf("%s-%d", slug, i), "", nil)
	}
	r.say(owner, "/done")
}

// messageIDs reads a delivery row's recorded ids with the owner connection.
func deliveryRows(t *testing.T, slug string) [][]int64 {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("UPLOADER_TEST_OWNER_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	_, _ = conn.Exec(ctx, `select set_config('uploader.instance', 'inst_bot', false)`)
	rows, err := conn.Query(ctx, `select d.message_ids from deliveries d join codes c on c.id = d.code_id where c.slug = $1 order by d.id`, slug)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out [][]int64
	for rows.Next() {
		var ids []int64
		if err := rows.Scan(&ids); err != nil {
			t.Fatal(err)
		}
		out = append(out, ids)
	}
	return out
}

// ── entities ───────────────────────────────────────────────────────────────

func TestCaptionFormattingSurvivesFromUploadToDelivery(t *testing.T) {
	r, o := setupOpt(t)
	r.say(owner, "/newcode fmt Formatted")
	r.sendMedia(owner, "document", "D1", "bold link", []tg.MessageEntity{
		{Type: "bold", Offset: 0, Length: 4},
		{Type: "text_link", Offset: 5, Length: 4, URL: "https://t.me/x"},
	})
	r.say(owner, "/done")

	got := r.code(t, "fmt").Items[0]
	if got.Caption != "bold link" || len(got.CaptionEntities) != 2 || got.CaptionEntities[1].URL != "https://t.me/x" {
		t.Fatalf("stored: %+v", got)
	}
	o.clear()
	r.say(user, "fmt")
	if len(o.sends) != 1 || len(o.sends[0].opts.CaptionEntities) != 2 || o.sends[0].opts.CaptionEntities[0].Type != "bold" {
		t.Fatalf("sent: %+v", o.sends)
	}
}

func TestRemoveLinksStripsAtUploadAndRealignsEntities(t *testing.T) {
	r, _ := setupOpt(t)
	r.say(owner, "/removelinks on")
	r.say(owner, "/newcode rl Links")
	r.sendMedia(owner, "document", "D1", "see https://x.io bold", []tg.MessageEntity{
		{Type: "url", Offset: 4, Length: 12},
		{Type: "bold", Offset: 17, Length: 4},
	})
	got := r.code(t, "rl").Items[0]
	if got.Caption != "see  bold" || len(got.CaptionEntities) != 1 || got.CaptionEntities[0].Offset != 5 {
		t.Fatalf("stripped: %+v", got)
	}
	// Off: nothing is touched.
	r.say(owner, "/removelinks off")
	r.now = r.now.Add(time.Second)
	r.say(owner, "/newcode rl2 Links")
	r.sendMedia(owner, "document", "D2", "see https://x.io", nil)
	if c := r.code(t, "rl2").Items[0].Caption; c != "see https://x.io" {
		t.Fatalf("stripped while off: %q", c)
	}
}

// ── albums ─────────────────────────────────────────────────────────────────

func TestAMultiFileCodeIsDeliveredAsOneAlbum(t *testing.T) {
	r, o := setupOpt(t)
	r.buildKinds(t, "alb", "photo", "photo", "video")
	o.clear()
	r.say(user, "alb")
	if len(o.groups) != 1 || len(o.groups[0].media) != 3 || len(o.sends) != 0 {
		t.Fatalf("groups=%d sends=%d", len(o.groups), len(o.sends))
	}
	// All three message ids are recorded as the delivery.
	if rows := deliveryRows(t, "alb"); len(rows) != 1 {
		t.Fatalf("deliveries: %v", rows)
	}
}

func TestAlbumSplitFollowsTelegramsRules(t *testing.T) {
	r, o := setupOpt(t)
	kinds := []string{}
	for i := 0; i < 11; i++ {
		kinds = append(kinds, "photo")
	}
	r.buildKinds(t, "eleven", kinds...)
	r.buildKinds(t, "mixed", "document", "document", "photo", "voice", "sticker")
	o.clear()

	r.say(user, "eleven")
	if len(o.groups) != 1 || len(o.groups[0].media) != 10 || len(o.sends) != 1 {
		t.Fatalf("11 items: groups=%d sends=%d", len(o.groups), len(o.sends))
	}
	o.clear()
	r.say(user, "mixed")
	if len(o.groups) != 1 || len(o.groups[0].media) != 2 || o.groups[0].media[0].Type != "document" {
		t.Fatalf("documents album: %+v", o.groups)
	}
	var kinds2 []string
	for _, s := range o.sends {
		kinds2 = append(kinds2, s.kind)
	}
	if strings.Join(kinds2, ",") != "photo,voice,sticker" {
		t.Fatalf("singles: %v", kinds2)
	}
}

// ── protect, cover, caption above ──────────────────────────────────────────

func TestProtectFlagReachesTheOutgoingRequest(t *testing.T) {
	r, o := setupOpt(t)
	r.buildKinds(t, "pr", "document")
	r.buildKinds(t, "prg", "photo", "photo")
	r.say(owner, "/protect pr on")
	r.say(owner, "/protect prg on")
	if !r.code(t, "pr").ProtectContent {
		t.Fatal("command did not set it")
	}
	o.clear()
	r.say(user, "pr")
	r.say(user, "prg")
	if !o.sends[0].opts.ProtectContent || !o.groups[0].protect {
		t.Fatalf("protect missing: send=%+v group=%+v", o.sends[0].opts, o.groups[0])
	}
	r.say(owner, "/protect pr off")
	o.clear()
	r.say(user, "pr")
	if o.sends[0].opts.ProtectContent {
		t.Fatal("protect still on")
	}
}

func TestCoverFlowAndFingerprint(t *testing.T) {
	r, o := setupOpt(t)
	r.buildKinds(t, "cv", "video", "document")
	r.say(owner, "/cover cv 2") // item 2 is a document
	if c := r.code(t, "cv"); c.Items[0].Cover.IsSet() {
		t.Fatal("cover set on the wrong item")
	}
	r.say(owner, "/cover cv 1")
	r.sendPhotoAsCover(owner, "COVER-PHOTO")
	c := r.code(t, "cv")
	if !c.Items[0].Cover.IsSet() || c.Items[0].Cover.FileID != "COVER-PHOTO" || c.Items[0].Cover.TokenFingerprint != fp {
		t.Fatalf("cover: %+v", c.Items[0].Cover)
	}
	// A photo after the conversation is not a cover.
	r.sendPhotoAsCover(owner, "OTHER")
	if r.code(t, "cv").Items[0].Cover.FileID != "COVER-PHOTO" {
		t.Fatal("the pending state outlived the conversation")
	}

	o.clear()
	r.say(user, "cv")
	var vid *optSend
	for i := range o.sends {
		if o.sends[i].kind == "video" {
			vid = &o.sends[i]
		}
	}
	if vid == nil || vid.opts.Cover != "COVER-PHOTO" {
		t.Fatalf("cover not sent: %+v", o.sends)
	}
	for _, s := range o.sends {
		if s.kind != "video" && s.opts.Cover != "" {
			t.Fatalf("cover on a %s", s.kind)
		}
	}

	r.say(owner, "/cover cv 1 off")
	if r.code(t, "cv").Items[0].Cover.IsSet() {
		t.Fatal("cover not removed")
	}
}

func TestCoverNeedsAVideo(t *testing.T) {
	r, _ := setupOpt(t)
	r.buildKinds(t, "nov", "document")
	r.say(owner, "/cover nov")
	if !strings.Contains(r.tg.last().text, "ویدیو") {
		t.Fatalf("got %q", r.tg.last().text)
	}
}

func TestCaptionAboveOnlyForTheKindsThatTakeIt(t *testing.T) {
	r, o := setupOpt(t)
	r.buildKinds(t, "ca", "photo", "document")
	r.say(owner, "/capabove ca all on")
	c := r.code(t, "ca")
	if !c.Items[0].CaptionAbove || c.Items[1].CaptionAbove {
		t.Fatalf("flags: %+v %+v", c.Items[0], c.Items[1])
	}
	o.clear()
	r.say(user, "ca")
	for _, s := range o.sends {
		if s.kind == "document" && s.opts.ShowCaptionAbove {
			t.Fatal("caption above on a document")
		}
		if s.kind == "photo" && !s.opts.ShowCaptionAbove {
			t.Fatal("caption above lost on a photo")
		}
	}
	r.buildKinds(t, "ca2", "document")
	r.say(owner, "/capabove ca2 1 on")
	if r.code(t, "ca2").Items[0].CaptionAbove {
		t.Fatal("set on a document")
	}
}

// ── signature ──────────────────────────────────────────────────────────────

func TestSignatureWithPlaceholders(t *testing.T) {
	r, o := setupOpt(t)
	r.buildKinds(t, "sg", "document", "document")
	r.say(owner, "/signature via {code}: {count} files, {downloads} taken")
	o.clear()
	r.say(user, "sg")
	if len(o.groups) != 1 {
		t.Fatalf("groups = %d", len(o.groups))
	}
	m := o.groups[0].media
	if m[0].Caption != "" || m[1].Caption != "via sg: 2 files, 1 taken" {
		t.Fatalf("captions: %q / %q", m[0].Caption, m[1].Caption)
	}
	o.clear()
	r.say(user+1, "sg")
	if got := o.groups[0].media[1].Caption; got != "via sg: 2 files, 2 taken" {
		t.Fatalf("second delivery: %q", got)
	}
	r.say(owner, "/signature off")
	o.clear()
	r.say(user, "sg")
	if o.groups[0].media[1].Caption != "" {
		t.Fatal("signature while off")
	}
}

func TestSignatureNeverLostOnAStickerEnd(t *testing.T) {
	r, o := setupOpt(t)
	r.buildKinds(t, "sgs", "photo", "sticker")
	r.say(owner, "/autodel sgs 0")
	r.say(owner, "/signature credit")
	o.clear()
	r.say(user, "sgs")
	if got := o.textsTo(user); len(got) != 1 || got[0] != "credit" {
		t.Fatalf("trailer: %v", got)
	}
}

// ── defaults ───────────────────────────────────────────────────────────────

func TestDefaultsApplyToNewCodesOnly(t *testing.T) {
	r, _ := setupOpt(t)
	r.buildKinds(t, "old", "document")
	r.say(owner, "/defaults protect on")
	r.say(owner, "/defaults autodel 5")
	r.buildKinds(t, "fresh", "document")
	f, o := r.code(t, "fresh"), r.code(t, "old")
	if !f.ProtectContent || f.Gates.AutoDeleteAfter != 5*time.Second {
		t.Fatalf("new code: %+v", f)
	}
	if o.ProtectContent || o.Gates.AutoDeleteAfter != 30*time.Second {
		t.Fatalf("old code changed: %+v", o)
	}
	r.say(owner, "/defaults autodel 172801")
	if !strings.Contains(r.tg.last().text, "48") {
		t.Fatalf("over-limit default accepted: %q", r.tg.last().text)
	}
}

// ── the auto-delete notice ─────────────────────────────────────────────────

func TestWarnNoticeCustomOffAndKeep(t *testing.T) {
	r, o := setupOpt(t)
	r.buildKinds(t, "wn", "document")
	r.say(owner, "/autodel wn 2")

	// Custom text with placeholders.
	r.say(owner, "/warn text gone in {sec}s <b>")
	o.clear()
	r.say(user, "wn")
	if got := r.tg.last().text; got != "gone in 2s &lt;b&gt;" { // the renter's text stays text, not markup
		t.Fatalf("custom: %q", got)
	}
	rows := deliveryRows(t, "wn")
	if len(rows) != 1 || len(rows[0]) != 2 {
		t.Fatalf("file and notice should both be deleted later: %v", rows)
	}

	// Keep: the notice stays when the files go.
	r.say(owner, "/warn keep on")
	o.clear()
	r.say(user+1, "wn")
	rows = deliveryRows(t, "wn")
	if len(rows) != 2 || len(rows[1]) != 1 {
		t.Fatalf("the kept notice must not be in the delete list: %v", rows)
	}

	// Off: no notice at all.
	r.say(owner, "/warn off")
	o.clear()
	before := len(r.tg.out)
	r.say(user+2, "wn")
	if got := r.tg.out[before:]; len(got) != 0 {
		t.Fatalf("notice sent while off: %v", got)
	}
	if rows = deliveryRows(t, "wn"); len(rows[2]) != 1 {
		t.Fatalf("rows: %v", rows)
	}

	// Reset brings the default text back.
	r.say(owner, "/warn on")
	r.say(owner, "/warn text reset")
	o.clear()
	r.say(user+3, "wn")
	if got := r.tg.last(); got.chat != user+3 || !strings.Contains(got.text, "2 ثانیه") {
		t.Fatalf("default: %+v", got)
	}
}

// ── the cap ────────────────────────────────────────────────────────────────

func TestTotalCapStopsTheCodeAndTellsTheUser(t *testing.T) {
	r, o := setupOpt(t)
	r.buildKinds(t, "cp", "document")
	r.say(owner, "/cap cp 2")
	for u := int64(0); u < 2; u++ {
		o.clear()
		r.say(user+u, "cp")
		if len(o.sends) != 1 {
			t.Fatalf("user %d not served", u)
		}
	}
	o.clear()
	r.say(user+2, "cp")
	if len(o.sends) != 0 || !strings.Contains(r.tg.last().text, "ظرفیت") {
		t.Fatalf("third user: sends=%d last=%q", len(o.sends), r.tg.last().text)
	}
	if rows := deliveryRows(t, "cp"); len(rows) != 2 {
		t.Fatalf("deliveries = %d", len(rows))
	}
	r.say(owner, "/cap cp 0")
	o.clear()
	r.say(user+2, "cp")
	if len(o.sends) != 1 {
		t.Fatal("cap not lifted")
	}
}

func TestAFailedSendGivesTheCapPlaceBack(t *testing.T) {
	r, o := setupOpt(t)
	r.buildKinds(t, "cpf", "document")
	r.say(owner, "/cap cpf 1")
	o.blockedChats[user] = true // the first user has blocked the bot
	r.say(user, "cpf")
	o.blockedChats[user] = false
	o.clear()
	r.say(user+1, "cpf")
	if len(o.sends) != 1 {
		t.Fatal("the place taken by a failed send was not released")
	}
	if rows := deliveryRows(t, "cpf"); len(rows) != 1 {
		t.Fatalf("deliveries = %v", rows)
	}
}

func TestCapHoldsWhenManyUsersRedeemAtOnce(t *testing.T) {
	r, o := setupOpt(t)
	r.buildKinds(t, "race", "document")
	r.say(owner, "/cap race 3")
	o.clear()
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := int64(0); i < 12; i++ {
		wg.Add(1)
		go func(u int64) {
			defer wg.Done()
			<-start
			r.say(5000+u, "race")
		}(i)
	}
	close(start)
	wg.Wait()
	if rows := deliveryRows(t, "race"); len(rows) != 3 {
		t.Fatalf("%d deliveries recorded, want exactly 3", len(rows))
	}
	o.omu.Lock()
	n := len(o.sends)
	o.omu.Unlock()
	if n != 3 {
		t.Fatalf("%d files sent, want exactly 3", n)
	}
}

// ── previews ───────────────────────────────────────────────────────────────

func TestPreviewChatsAndSend(t *testing.T) {
	r, o := setupOpt(t)
	r.buildKinds(t, "pv", "photo", "photo")
	r.say(owner, "/signature should-not-appear")
	r.say(owner, "/preview add -1001")
	if !strings.Contains(r.tg.last().text, "اضافه شد") {
		t.Fatalf("add: %q", r.tg.last().text)
	}
	r.say(owner, "/preview add -1002 Second")
	r.say(owner, "/preview ls")
	ls := r.tg.last().text
	if !strings.Contains(ls, "-1001 — Title of -1001") || !strings.Contains(ls, "-1002 — Second") {
		t.Fatalf("ls = %q", ls)
	}
	o.clear()
	r.say(owner, "/preview send pv")
	if len(o.groups) != 2 || o.groups[0].media[1].Caption != "" {
		t.Fatalf("groups=%d (one album per chat, no signature)", len(o.groups))
	}
	if !strings.Contains(r.tg.last().text, "2 از 2") {
		t.Fatalf("report = %q", r.tg.last().text)
	}
	r.say(owner, "/preview rm -1001")
	r.say(owner, "/preview rm -1001")
	if !strings.Contains(r.tg.last().text, "نبود") {
		t.Fatalf("second rm: %q", r.tg.last().text)
	}
}

func TestPreviewRespectsPermissions(t *testing.T) {
	r, _ := setupOpt(t)
	r.say(owner, "/admin add 555 codes")
	r.say(555, "/preview add -1001")
	if r.tg.last().text != "این دستور را نمی‌شناسم." {
		t.Fatalf("a codes-only admin could add a preview chat: %q", r.tg.last().text)
	}
	r.say(555, "/preview ls") // viewing is allowed
	if strings.Contains(r.tg.last().text, "نمی‌شناسم") {
		t.Fatal("ls refused for manage_codes")
	}
}

func TestDeliveryCommandsLookUnknownWithoutThePermission(t *testing.T) {
	r, _ := setupOpt(t)
	r.buildKinds(t, "pm", "document")
	r.say(owner, "/admin add 556 stats")
	for _, c := range []string{"/protect pm on", "/cap pm 3", "/signature x", "/defaults protect on", "/warn off", "/removelinks on", "/cover pm", "/capabove pm all on", "/delivery pm", "/preview ls"} {
		r.say(556, c)
		if r.tg.last().text != "این دستور را نمی‌شناسم." {
			t.Fatalf("%s answered %q to an admin without the permission", c, r.tg.last().text)
		}
		r.say(user, c)
		if r.tg.last().text != "این دستور را نمی‌شناسم." {
			t.Fatalf("%s answered %q to a stranger", c, r.tg.last().text)
		}
	}
	if r.code(t, "pm").ProtectContent {
		t.Fatal("a refused command changed the code")
	}
}

func TestDeliveryInfo(t *testing.T) {
	r, _ := setupOpt(t)
	r.buildKinds(t, "inf", "video")
	r.say(owner, "/protect inf on")
	r.say(owner, "/cap inf 10")
	r.say(owner, "/delivery inf")
	got := r.tg.last().text
	if !strings.Contains(got, "روشن") || !strings.Contains(got, "از 10") {
		t.Fatalf("info = %q", got)
	}
}

// A Telegram without send options (the existing fake) still delivers: the
// core step takes over and nothing breaks.
func TestWithoutSendOptionsTheCoreStepStillDelivers(t *testing.T) {
	r := setup(t)
	r.build(t, "plain")
	r.say(user, "plain")
	if len(r.tg.files()) != 1 {
		t.Fatalf("delivered %v", r.tg.files())
	}
}
