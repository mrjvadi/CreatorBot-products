package pipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf16"

	"github.com/mrjvadi/mediaarchive/internal/parse"
	"github.com/mrjvadi/mediaarchive/internal/store"
	"github.com/mrjvadi/mediaarchive/internal/tg"
)

var (
	// reBotLink matches t.me/<bot>?start=<x>. Telegram bot usernames end in
	// "bot".
	reBotLink = regexp.MustCompile(`(?i)(?:https?://)?t\.me/([A-Za-z0-9_]{3,}bot)\?start=([A-Za-z0-9_\-]{1,64})`)
	// reInvite matches private invite links, which must never be stored.
	reInvite = regexp.MustCompile(`(?i)(?:https?://)?t\.me/(?:\+|joinchat/)[A-Za-z0-9_\-]+`)
)

// Redact removes private invite links from text that is about to be stored.
func Redact(s string) string { return reInvite.ReplaceAllString(s, "[invite]") }

// maxLinks bounds how many bot links of one post are followed: as many as a
// post may have files, so a whole post is taken in one pass.
const maxLinks = 80

// candidate is a place a post may link to a bot from.
type candidate struct {
	url  string
	link parse.PostLink
}

// candidates lists every url of a post in the order the post gives them: the
// links tgagent reports (text links and plain urls), urls found in the text
// itself (an older tgagent reports no links) and url buttons.
func candidates(m tg.Message) []candidate {
	var out []candidate
	for _, l := range m.Links {
		out = append(out, candidate{l.URL, parse.PostLink{Text: l.Text, Offset: l.Offset}})
	}
	for _, loc := range reBotLink.FindAllStringIndex(m.Text, -1) {
		off := len(utf16.Encode([]rune(m.Text[:loc[0]])))
		out = append(out, candidate{m.Text[loc[0]:loc[1]], parse.PostLink{Text: m.Text[loc[0]:loc[1]], Offset: off}})
	}
	for _, b := range m.Buttons() {
		out = append(out, candidate{b.URL, parse.PostLink{Text: b.Text, Offset: -1}})
	}
	return out
}

// BotLinks finds the bot deep links of a post, each once, in the order the post
// gives them, with what the post says about each: its episode, season, title
// and whether it is the subtitled or the dubbed version.
func BotLinks(m tg.Message) []store.BotLink {
	head := parse.ReadHeader(m.Text)
	var out []store.BotLink
	seen := map[[2]string]bool{}
	for _, c := range candidates(m) {
		g := reBotLink.FindStringSubmatch(c.url)
		if g == nil || len(out) == maxLinks || seen[[2]string{g[1], g[2]}] {
			continue
		}
		seen[[2]string{g[1], g[2]}] = true
		out = append(out, store.BotLink{Bot: g[1], Start: g[2], Meta: head.ForLink(m.Text, c.link)})
	}
	return out
}

// Fingerprint identifies a file: Telegram's own media id when tgagent gave
// one, else (an older tgagent) the same name, size and type.
func Fingerprint(m *tg.Media) string {
	if m == nil {
		return ""
	}
	if m.ID != "" {
		return "m:" + m.ID
	}
	if m.Size == 0 {
		return ""
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%s", strings.ToLower(m.Filename), m.Size, m.Mime)))
	return hex.EncodeToString(sum[:16])
}

// FileOf describes the file a message carries.
func FileOf(chat string, m tg.Message) *store.PostFile {
	if !m.IsFile() {
		return nil
	}
	return &store.PostFile{Chat: chat, MsgID: int64(m.ID), Name: m.Media.Filename, Mime: m.Media.Mime,
		Size: m.Media.Size, Fingerprint: Fingerprint(m.Media), Caption: Redact(m.Text),
		NoForwards: m.NoForwards, GroupID: m.GroupedID}
}

// Classify decides what a source post is: a file, a bot link, or nothing to
// archive (with the reason).
func Classify(handle string, m tg.Message) store.Post {
	p := store.Post{ID: int64(m.ID), Text: Redact(m.Text), State: store.StateQueued}
	switch {
	case m.Service != "":
		p.State, p.Step, p.Reason = store.StateSkipped, "classify", ReasonServiceMessage
	case m.IsFile():
		p.Step, p.File = "metadata", FileOf(handle, m)
	default:
		if links := BotLinks(m); len(links) > 0 {
			p.Step, p.Links = "fetch.start", links
			break
		}
		p.State, p.Step, p.Reason = store.StateSkipped, "classify", ReasonNoFile
	}
	return p
}
