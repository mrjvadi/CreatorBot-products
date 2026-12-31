// Package bot models Telegram flows per the platform UX standard:
// navigation/pagination/back edit the same message; the delivered
// track is a new durable message; errors edit with a retry button.
// Transport (Bot API) is wired at deployment; here actions are values
// so flows are testable without Telegram.
//
// Callback safety: callback data is only "m1.<one-time token>". The
// action, track id, search query, artist name and page all live
// server-side in the token entry, bound to the user the button was
// rendered for. Raw user text and raw track ids never travel in
// callback data, so a forged, guessed or stale callback matches
// nothing and delivers/charges nothing. Delivery tokens are
// one-time: a double tap cannot charge delivery quota twice.
package bot

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"

	"github.com/mrjvadi/products/music-bot/internal/domain"
	"github.com/mrjvadi/products/music-bot/internal/i18n"
	"github.com/mrjvadi/products/music-bot/internal/service"
)

type ActionKind string

const (
	EditMessage ActionKind = "edit" // navigation, results, errors
	NewMessage  ActionKind = "new"  // delivered track (durable)
	Toast       ActionKind = "toast"
)

type Button struct {
	Text string
	Data string
}

type Action struct {
	Kind    ActionKind
	Text    string
	Buttons [][]Button
	TrackID string // for NewMessage delivery
}

// cbEntry is the server-side meaning of one button.
type cbEntry struct {
	userID   int64 // 0 = rendered without a user context (legacy callers)
	action   string
	trackID  string
	searchID string
	artist   string
	query    string // retry_search only; never leaves the server
	page     int
	once     bool // delivery: consume before acting
}

type Bot struct {
	Svc      *service.Service
	Instance string
	Lang     string
	PageSize int

	mu       sync.Mutex
	tokens   map[string]*cbEntry
	searches map[string][]string // searchID -> result track ids
	queries  map[string]string   // searchID -> query (display only)
}

func (b *Bot) t(key string, args ...any) string { return i18n.T(b.Lang, key, args...) }

func newToken() string {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "" // fail closed: button never validates
	}
	return hex.EncodeToString(raw[:])
}

// cb mints a button whose callback data is only an opaque token.
func (b *Bot) cb(userID int64, label string, e cbEntry) Button {
	e.userID = userID
	token := newToken()
	b.mu.Lock()
	if b.tokens == nil {
		b.tokens = map[string]*cbEntry{}
	}
	if len(b.tokens) > 20000 {
		b.tokens = map[string]*cbEntry{} // old buttons go stale, never forgeable
	}
	entry := e
	b.tokens[token] = &entry
	b.mu.Unlock()
	return Button{Text: label, Data: "m1." + token}
}

func (b *Bot) homeBtn(userID int64) Button {
	return b.cb(userID, b.t("home"), cbEntry{action: "home"})
}

func (b *Bot) Home() Action { return b.HomeFor(0) }

func (b *Bot) HomeFor(userID int64) Action {
	return Action{
		Kind: EditMessage,
		Text: b.t("welcome") + "\n" + b.t("voice_hint"),
		Buttons: [][]Button{
			{b.cb(userID, b.t("search"), cbEntry{action: "search"})},
			{b.cb(userID, b.t("chart"), cbEntry{action: "chart"}),
				b.cb(userID, b.t("new"), cbEntry{action: "new"})},
			{b.cb(userID, b.t("favorites"), cbEntry{action: "favlist"}),
				b.cb(userID, b.t("playlists"), cbEntry{action: "playlists"})},
			{b.cb(userID, b.t("history"), cbEntry{action: "history"})},
		},
	}
}

func trackLabel(lang string, t domain.Track) string {
	// No internal archive label: a beginner only needs title + artist.
	_ = lang
	return fmt.Sprintf("🎵 %s — %s", t.Title, t.Artist)
}

// SearchResults edits the same message; pagination edits too. The
// query and result ids stay server-side; page buttons carry only a
// token, so a long Persian query with ":" cannot break or leak
// through callback data, and paging never re-charges search quota.
func (b *Bot) SearchResults(query string, page int) Action {
	return b.SearchResultsFor(0, query, page)
}

func (b *Bot) SearchResultsFor(userID int64, query string, page int) Action {
	results, err := b.Svc.Search(b.Instance, query, 0)
	if err != nil {
		return b.errorAction(userID, err, cbEntry{action: "retry_search", query: query})
	}
	if len(results) == 0 {
		return Action{Kind: EditMessage, Text: b.t("not_found"),
			Buttons: [][]Button{{b.homeBtn(userID)}}}
	}
	ids := make([]string, len(results))
	for i, tr := range results {
		ids[i] = tr.ID
	}
	searchID := newToken()
	b.mu.Lock()
	if b.searches == nil {
		b.searches = map[string][]string{}
		b.queries = map[string]string{}
	}
	if len(b.searches) > 5000 {
		b.searches = map[string][]string{}
		b.queries = map[string]string{}
	}
	b.searches[searchID] = ids
	b.queries[searchID] = query
	b.mu.Unlock()
	return b.renderResults(userID, searchID, page)
}

func (b *Bot) renderResults(userID int64, searchID string, page int) Action {
	b.mu.Lock()
	ids := append([]string{}, b.searches[searchID]...)
	query := b.queries[searchID]
	b.mu.Unlock()
	if len(ids) == 0 {
		return b.staleAction()
	}
	size := b.PageSize
	if size <= 0 {
		size = 5
	}
	if page < 0 {
		page = 0
	}
	start := page * size
	if start >= len(ids) {
		start = 0
		page = 0
	}
	end := start + size
	if end > len(ids) {
		end = len(ids)
	}
	rows := [][]Button{}
	for _, id := range ids[start:end] {
		tr, ok := b.Svc.Track(b.Instance, id)
		if !ok {
			continue
		}
		rows = append(rows, []Button{b.cb(userID, trackLabel(b.Lang, tr),
			cbEntry{action: "deliver", trackID: id, once: true})})
	}
	nav := []Button{}
	if page > 0 {
		nav = append(nav, b.cb(userID, b.t("prev"),
			cbEntry{action: "page", searchID: searchID, page: page - 1}))
	}
	if end < len(ids) {
		nav = append(nav, b.cb(userID, b.t("next"),
			cbEntry{action: "page", searchID: searchID, page: page + 1}))
	}
	nav = append(nav, b.homeBtn(userID))
	rows = append(rows, nav)
	title := b.t("results")
	if query != "" {
		shown := []rune(query)
		if len(shown) > 40 {
			shown = append(shown[:40], '…')
		}
		title = b.t("results_for", string(shown))
	}
	return Action{Kind: EditMessage, Text: title, Buttons: rows}
}

// trackList renders chart/new/favorites/history/similar as one-time
// delivery buttons.
func (b *Bot) trackList(userID int64, title string, tracks []domain.Track) Action {
	if len(tracks) == 0 {
		return Action{Kind: EditMessage, Text: title + "\n" + b.t("empty_list"),
			Buttons: [][]Button{{b.homeBtn(userID)}}}
	}
	rows := [][]Button{}
	for _, tr := range tracks {
		rows = append(rows, []Button{b.cb(userID, trackLabel(b.Lang, tr),
			cbEntry{action: "deliver", trackID: tr.ID, once: true})})
	}
	rows = append(rows, []Button{b.homeBtn(userID)})
	return Action{Kind: EditMessage, Text: title, Buttons: rows}
}

func (b *Bot) tracksByID(ids []string) []domain.Track {
	var out []domain.Track
	for _, id := range ids {
		if tr, ok := b.Svc.Track(b.Instance, id); ok {
			out = append(out, tr)
		}
	}
	return out
}

// Deliver returns the track as a NEW durable message with
// favorite/lyrics/share/similar/follow buttons under it. Every
// button is a server-side token bound to this user; the artist name
// and track id never appear in callback data.
func (b *Bot) Deliver(userID int64, trackID string) Action {
	d, err := b.Svc.Deliver(b.Instance, userID, trackID, 0)
	if err != nil {
		return b.errorAction(userID, err, cbEntry{action: "retry_deliver", trackID: trackID})
	}
	rows := [][]Button{
		{b.cb(userID, b.t("fav_add"), cbEntry{action: "favtoggle", trackID: trackID}),
			b.cb(userID, b.t("share"), cbEntry{action: "share", trackID: trackID})},
		{b.cb(userID, b.t("similar"), cbEntry{action: "similar", trackID: trackID}),
			b.cb(userID, b.t("follow"), cbEntry{action: "follow", artist: d.Track.Artist})},
	}
	if d.Track.Lyrics != "" {
		rows = append(rows, []Button{
			b.cb(userID, b.t("lyrics"), cbEntry{action: "lyrics", trackID: trackID})})
	}
	return Action{Kind: NewMessage, TrackID: trackID,
		Text: trackLabel(b.Lang, d.Track), Buttons: rows}
}

func (b *Bot) errorAction(userID int64, err error, retry cbEntry) Action {
	text := b.t("error")
	if err == domain.ErrQuotaExceeded {
		text = b.t("quota")
	}
	return Action{Kind: EditMessage, Text: text,
		Buttons: [][]Button{
			{b.cb(userID, b.t("retry"), retry), b.homeBtn(userID)},
		}}
}

func (b *Bot) staleAction() Action {
	return Action{Kind: Toast, Text: b.t("stale")}
}

// HandleText is the message entry point: /start shows home, any
// other text is a search.
func (b *Bot) HandleText(userID int64, text string) Action {
	text = strings.TrimSpace(text)
	if text == "" || strings.HasPrefix(text, "/start") {
		return b.HomeFor(userID)
	}
	return b.SearchResultsFor(userID, text, 0)
}

// HandleCallback is the dispatcher for every button this bot renders.
// Anything that is not a live token minted for this user — forged
// raw data like "deliver:c1", an old button, another user's button,
// a replayed one-time delivery — gets the stale toast and does
// nothing: no delivery, no quota charge.
func (b *Bot) HandleCallback(userID int64, data string) Action {
	token, ok := strings.CutPrefix(data, "m1.")
	if !ok || token == "" || strings.Contains(token, ".") {
		return b.staleAction()
	}
	b.mu.Lock()
	e, found := b.tokens[token]
	valid := found && (e.userID == 0 || e.userID == userID)
	if valid && e.once {
		delete(b.tokens, token) // consume before acting: no double charge
	}
	b.mu.Unlock()
	if !valid {
		// Another user's tap does not burn the owner's one-time token.
		return b.staleAction()
	}

	switch e.action {
	case "home":
		return b.HomeFor(userID)
	case "search":
		return Action{Kind: EditMessage, Text: b.t("search_prompt"),
			Buttons: [][]Button{{b.homeBtn(userID)}}}
	case "chart":
		return b.trackList(userID, b.t("chart_title"), b.Svc.Chart(b.Instance, 10))
	case "new":
		return b.trackList(userID, b.t("new_title"), b.Svc.NewReleases(10))
	case "favlist":
		return b.trackList(userID, b.t("fav_title"),
			b.tracksByID(b.Svc.Store.Favorites(b.Instance, userID)))
	case "history":
		return b.trackList(userID, b.t("hist_title"),
			b.tracksByID(b.Svc.Store.History(b.Instance, userID)))
	case "playlists":
		pls := b.Svc.Store.Playlists(b.Instance, userID)
		if len(pls) == 0 {
			return Action{Kind: EditMessage,
				Text:    b.t("pl_title") + "\n" + b.t("empty_list"),
				Buttons: [][]Button{{b.homeBtn(userID)}}}
		}
		var lines []string
		for _, pl := range pls {
			lines = append(lines, b.t("playlist_line", pl.Name, len(pl.Tracks)))
		}
		return Action{Kind: EditMessage,
			Text:    b.t("pl_title") + "\n" + strings.Join(lines, "\n"),
			Buttons: [][]Button{{b.homeBtn(userID)}}}
	case "page":
		return b.renderResults(userID, e.searchID, e.page)
	case "deliver":
		return b.Deliver(userID, e.trackID)
	case "favtoggle":
		if b.Svc.Store.ToggleFavorite(b.Instance, userID, e.trackID) {
			return Action{Kind: Toast, Text: b.t("added_fav")}
		}
		return Action{Kind: Toast, Text: b.t("removed_fav")}
	case "share":
		link := b.Svc.ShareLink(e.trackID)
		if link == "" {
			return Action{Kind: Toast, Text: b.t("share_unavailable")}
		}
		return Action{Kind: NewMessage, Text: link,
			Buttons: [][]Button{{b.homeBtn(userID)}}}
	case "similar":
		return b.trackList(userID, b.t("similar"),
			b.Svc.Similar(b.Instance, e.trackID, 10))
	case "follow":
		if b.Svc.Store.ToggleFollow(b.Instance, userID, e.artist) {
			return Action{Kind: Toast, Text: b.t("followed", e.artist)}
		}
		return Action{Kind: Toast, Text: b.t("unfollowed", e.artist)}
	case "lyrics":
		tr, ok := b.Svc.Track(b.Instance, e.trackID)
		if !ok || tr.Lyrics == "" {
			return Action{Kind: Toast, Text: b.t("no_lyrics")}
		}
		return Action{Kind: NewMessage,
			Text:    fmt.Sprintf("📝 %s — %s\n\n%s", tr.Title, tr.Artist, tr.Lyrics),
			Buttons: [][]Button{{b.homeBtn(userID)}}}
	case "retry_search":
		return b.SearchResultsFor(userID, e.query, 0)
	case "retry_deliver":
		return b.Deliver(userID, e.trackID)
	}
	return b.staleAction()
}
