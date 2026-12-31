package pvme

import (
	"regexp"
	"sort"
	"strings"
)

// Admin controls (owner addition 2026-12-31): block, reports, forward
// anything, edit texts, buttons, forced membership, admin settings.

type Button struct {
	Text string `json:"text"`
	URL  string `json:"url,omitempty"`
	Data string `json:"data,omitempty"` // callback data, max 64 bytes
}

type Settings struct {
	WelcomeFA      string   `json:"welcome_fa"`
	WelcomeEN      string   `json:"welcome_en"`
	ClosedFA       string   `json:"closed_fa"`
	AutoReplyFA    string   `json:"auto_reply_fa"`
	Buttons        []Button `json:"buttons"`         // buttons under welcome / owner messages
	ForcedChannels []string `json:"forced_channels"` // @channel usernames, membership required
	RelayOpen      bool     `json:"relay_open"`
	PriceSet       bool     `json:"price_set"` // always false until owner price
	Sellable       bool     `json:"sellable"`
}

type Report struct {
	Chats        int            `json:"chats"`
	Messages     int            `json:"messages"`
	FromCust     int            `json:"from_customers"`
	FromOwner    int            `json:"from_owner"`
	Unread       int            `json:"unread"`
	Banned       int            `json:"banned"`
	Muted        int            `json:"muted"`
	Pinned       int            `json:"pinned"`
	Labels       map[string]int `json:"labels"`
	Media        map[string]int `json:"media"`
	TopChats     []Chat         `json:"top_chats"`
	PriceSet     bool           `json:"price_set"`
	Users        int            `json:"users"`
	Requests     int            `json:"requests"`
	LastError    string         `json:"last_error"`
	LastErrorAt  int64          `json:"last_error_at"`
	LastErrorN   int            `json:"last_error_count"`
	WeekNewUsers int            `json:"week_new_users"`
	WeekMessages int            `json:"week_messages"`
	WeekReceived int            `json:"week_received"`
	WeekSent     int            `json:"week_sent"`
}

func (s *Store) Settings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.settings
	st.Buttons = append([]Button{}, st.Buttons...)
	st.ForcedChannels = append([]string{}, st.ForcedChannels...)
	return st
}

var channelRe = regexp.MustCompile(`^@[A-Za-z0-9_]{5,32}$`)

func (s *Store) SetSettings(st Settings) Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	st.PriceSet, st.Sellable = false, false // owner price decision only
	// validate buttons: callback data 1-64 bytes, text required
	btns := []Button{}
	for _, b := range st.Buttons {
		if strings.TrimSpace(b.Text) == "" || len([]rune(b.Text)) > 64 || len(b.Data) > 64 {
			continue
		}
		if b.URL != "" && !strings.HasPrefix(b.URL, "https://") {
			continue
		}
		if (b.URL == "") == (b.Data == "") {
			continue // exactly one of url/callback
		}
		btns = append(btns, b)
	}
	st.Buttons = btns
	ch := []string{}
	seen := map[string]bool{}
	for _, c := range st.ForcedChannels {
		c = "@" + strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(c), "@"))
		if channelRe.MatchString(c) && !seen[c] {
			seen[c] = true
			ch = append(ch, c)
		}
	}
	st.ForcedChannels = ch
	if strings.Join(ch, ",") != strings.Join(s.settings.ForcedChannels, ",") {
		s.members = map[int64]bool{} // channel change resets membership proof
	}
	s.settings = st
	out := st
	out.Buttons = append([]Button{}, st.Buttons...)
	out.ForcedChannels = append([]string{}, st.ForcedChannels...)
	return out
}

// SetMembership records forced-membership check result (fake locally;
// live: getChatMember per channel). Gate is fail-closed.
func (s *Store) SetMembership(customerID int64, joined bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.members[customerID] = joined
}

func (s *Store) membershipOKLocked(customerID int64) bool {
	if len(s.settings.ForcedChannels) == 0 {
		return true
	}
	return s.members[customerID]
}

func (s *Store) Report() Report {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := Report{Labels: map[string]int{}, Media: map[string]int{}, PriceSet: false}
	for _, c := range s.chats {
		r.Chats++
		r.Unread += c.Unread
		if c.Banned {
			r.Banned++
		}
		if c.MutedUntil > s.now() {
			r.Muted++
		}
		if c.Pinned {
			r.Pinned++
		}
		for _, l := range c.Labels {
			r.Labels[l]++
		}
	}
	for _, list := range s.msgs {
		for _, m := range list {
			if m.Deleted {
				continue
			}
			r.Messages++
			if m.FromOwner {
				r.FromOwner++
			} else {
				r.FromCust++
			}
			if m.MediaKind != "" {
				r.Media[m.MediaKind]++
			}
		}
	}
	r.TopChats = s.chatsLockedSorted(5)
	r.Users, r.Requests = len(s.users), s.requests
	r.LastError, r.LastErrorAt, r.LastErrorN = s.lastErr, s.lastErrAt, s.lastErrN
	weekAgo := s.now() - 7*24*3600
	for _, u := range s.users {
		if u.FirstSeen >= weekAgo {
			r.WeekNewUsers++
		}
	}
	for _, list := range s.msgs {
		for _, m := range list {
			if m.At >= weekAgo && !m.Deleted {
				r.WeekMessages++
				if m.FromOwner {
					r.WeekSent++
				} else {
					r.WeekReceived++
				}
			}
		}
	}
	return r
}

func (s *Store) chatsLockedSorted(n int) []Chat {
	all := []Chat{}
	for _, c := range s.chats {
		cp := *c
		cp.Labels = append([]string{}, c.Labels...)
		all = append(all, cp)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].MsgCount > all[j].MsgCount })
	if len(all) > n {
		all = all[:n]
	}
	return all
}

// Forward sends a copy of any message to another customer (admin only at
// API layer). Original author identity is not attached.
func (s *Store) Forward(msgID, toCustomerID int64) (*Message, error) {
	s.mu.Lock()
	orig, ok := s.byID[msgID]
	var cp Message
	if ok {
		cp = *orig
	}
	s.mu.Unlock()
	if !ok || cp.Deleted {
		return nil, ErrNotFound
	}
	return s.OwnerMessage(toCustomerID, cp.Text, cp.MediaKind, cp.MediaID, 0)
}

// Broadcast forwards admin text/buttons to all non-banned customers.
// Returns delivered count. Admin only at API layer.
func (s *Store) Broadcast(text string) (int, error) {
	if strings.TrimSpace(text) == "" {
		return 0, ErrEmpty
	}
	s.mu.Lock()
	ids := s.recipientsLocked()
	s.mu.Unlock()
	batch := s.nextBroadcastID()
	n := 0
	for _, id := range ids {
		if _, err := s.ownerMessage(id, text, "", "", 0, batch); err == nil {
			n++
		}
	}
	return n, nil
}

// --- Broadcast tools (telegram_bot_admin_panel skill, owner 2026-12-31) ---
// All mass actions are admin-only at API layer, skip banned, flood-safe
// sequential local sends, and return delivered count for confirmation UI.

func (s *Store) recipientsLocked() []int64 {
	seen := map[int64]bool{}
	ids := []int64{}
	for id := range s.users {
		seen[id] = true
	}
	for id := range s.chats {
		seen[id] = true
	}
	for id := range seen {
		if id <= 0 || id == s.OwnerID {
			continue
		}
		if c := s.chats[id]; c != nil && c.Banned {
			continue
		}
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}
func (s *Store) nextBroadcastID() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	return s.nextID
}

// BroadcastForward forwards any message to all non-banned customers.
func (s *Store) BroadcastForward(msgID int64) (int, error) {
	s.mu.Lock()
	orig, ok := s.byID[msgID]
	var cp Message
	if ok {
		cp = *orig
	}
	ids := s.recipientsLocked()
	s.mu.Unlock()
	if !ok || cp.Deleted {
		return 0, ErrNotFound
	}
	batch := s.nextBroadcastID()
	n := 0
	for _, id := range ids {
		if _, err := s.ownerMessage(id, cp.Text, cp.MediaKind, cp.MediaID, 0, batch); err == nil {
			n++
		}
	}
	return n, nil
}

// BroadcastPin pins a text announcement in every chat (sends + pins), or
// unpins everywhere when text is empty and unpin is true.
func (s *Store) BroadcastPin(text string, unpin bool) (int, error) {
	if unpin {
		s.mu.Lock()
		ids := []int64{}
		for id := range s.pinnedMsg {
			ids = append(ids, id)
		}
		s.pinnedMsg = map[int64]int64{}
		s.mu.Unlock()
		for _, id := range ids {
			_ = s.Sender.UnpinCopy(id)
		}
		return len(ids), nil
	}
	if strings.TrimSpace(text) == "" {
		return 0, ErrEmpty
	}
	s.mu.Lock()
	ids := s.recipientsLocked()
	s.mu.Unlock()
	batch := s.nextBroadcastID()
	n := 0
	for _, id := range ids {
		m, err := s.ownerMessage(id, text, "", "", 0, batch)
		if err == nil {
			_ = s.Sender.PinCopy(id, m.RelayCopyID)
			s.mu.Lock()
			s.pinnedMsg[id] = m.ID
			s.mu.Unlock()
			n++
		}
	}
	return n, nil
}

func (s *Store) PinnedMessage(customerID int64) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pinnedMsg[customerID]
}

// BroadcastDelete deletes every owner message with the given broadcast
// text (or all pinned announcements when text empty) everywhere locally.
func (s *Store) BroadcastDelete(text string) (int, error) {
	s.mu.Lock()
	targets := []int64{}
	for _, list := range s.msgs {
		for _, m := range list {
			if m.FromOwner && !m.Deleted && m.BroadcastID != 0 && (text == "" && s.pinnedMsg[m.ChatID] == m.ID || text != "" && m.Text == text) {
				targets = append(targets, m.ID)
			}
		}
	}
	s.mu.Unlock()
	n := 0
	for _, id := range targets {
		if err := s.Delete(id, s.OwnerID); err == nil {
			n++
		}
	}
	if text == "" {
		s.mu.Lock()
		s.pinnedMsg = map[int64]int64{}
		s.mu.Unlock()
	}
	return n, nil
}
