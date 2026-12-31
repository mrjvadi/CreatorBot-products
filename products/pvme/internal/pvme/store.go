// Package pvme is the local first version of the PVME two-way private
// relay bot (LAW-BOT-PVME-01..08). Fake data only; no real token.
package pvme

import (
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrBanned    = errors.New("banned")
	ErrMuted     = errors.New("muted")
	ErrFlood     = errors.New("flood limit")
	ErrNotFound  = errors.New("not found")
	ErrForbidden = errors.New("forbidden")
	ErrEmpty     = errors.New("empty message")
	ErrNotMember = errors.New("forced membership required")
	ErrClosed    = errors.New("relay closed")
)

type User struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Username  string `json:"username"`
	Lang      string `json:"lang"`
	FirstSeen int64  `json:"first_seen"`
	LastSeen  int64  `json:"last_seen"`
	Context   string `json:"context"` // where they came from, e.g. channel ad
}

type Message struct {
	ID          int64    `json:"id"`
	ChatID      int64    `json:"chat_id"` // customer telegram id
	FromOwner   bool     `json:"from_owner"`
	Text        string   `json:"text"`
	MediaKind   string   `json:"media_kind,omitempty"` // photo|video|voice|document|sticker
	MediaID     string   `json:"media_id,omitempty"`
	ReplyTo     int64    `json:"reply_to,omitempty"`
	Edited      bool     `json:"edited,omitempty"`
	Deleted     bool     `json:"deleted,omitempty"`
	Reaction    string   `json:"reaction,omitempty"`
	At          int64    `json:"at"`
	RelayCopyID int64    `json:"relay_copy_id,omitempty"` // id of the copy on the other side
	Buttons     []Button `json:"buttons,omitempty"`
	BroadcastID int64    `json:"broadcast_id,omitempty"`
}

type Chat struct {
	CustomerID int64    `json:"customer_id"`
	User       User     `json:"user"`
	Labels     []string `json:"labels"`
	Note       string   `json:"note"`
	Pinned     bool     `json:"pinned"`
	Banned     bool     `json:"banned"`
	MutedUntil int64    `json:"muted_until"`
	Unread     int      `json:"unread"`
	LastAt     int64    `json:"last_at"`
	LastText   string   `json:"last_text"`
	MsgCount   int      `json:"msg_count"`
	Warns      int      `json:"warns"`
}

// Sender is the Telegram side. Local version uses a recording fake.
type Sender interface {
	SendToOwner(chatID, msgID int64, text, mediaKind, mediaID string) (copyID int64, err error)
	SendToCustomer(customerID, msgID int64, text, mediaKind, mediaID string) (copyID int64, err error)
	EditCopy(chatID, copyID int64, text string) error
	DeleteCopy(chatID, copyID int64) error
	ReactCopy(chatID, copyID int64, reaction string) error
	PinCopy(chatID, copyID int64) error
	UnpinCopy(chatID int64) error
}

type FakeSender struct {
	mu   sync.Mutex
	next int64
	Sent []string
}

func (f *FakeSender) alloc(kind string, to, msgID int64, text string) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	f.Sent = append(f.Sent, kind)
	return 100000 + f.next
}
func (f *FakeSender) SendToOwner(chatID, msgID int64, text, mk, mid string) (int64, error) {
	return f.alloc("owner", chatID, msgID, text), nil
}
func (f *FakeSender) SendToCustomer(customerID, msgID int64, text, mk, mid string) (int64, error) {
	return f.alloc("customer", customerID, msgID, text), nil
}
func (f *FakeSender) EditCopy(chatID, copyID int64, text string) error      { return nil }
func (f *FakeSender) DeleteCopy(chatID, copyID int64) error                 { return nil }
func (f *FakeSender) ReactCopy(chatID, copyID int64, reaction string) error { return nil }
func (f *FakeSender) PinCopy(chatID, copyID int64) error                    { return nil }
func (f *FakeSender) UnpinCopy(chatID int64) error                          { return nil }

type copyKey struct{ chat, copy int64 }

type Store struct {
	mu        sync.Mutex
	OwnerID   int64
	users     map[int64]*User
	chats     map[int64]*Chat
	msgs      map[int64][]*Message
	byID      map[int64]*Message
	byCopy    map[copyKey]*Message // (chat,copy) -> original; Telegram ids are per-chat
	nextID    int64
	flood     map[int64][]int64
	FloodMax  int // messages per FloodWindowSec
	FloodWin  int64
	Sender    Sender
	Now       func() time.Time
	settings  Settings
	members   map[int64]bool
	requests  int
	lastErr   string
	lastErrAt int64
	lastErrN  int
	pinnedMsg map[int64]int64 // customer -> pinned message id
	audit     []AuditEntry
	scheduled []Scheduled
	admins    map[int64]bool
}

func NewStore(ownerID int64, sender Sender) *Store {
	if sender == nil {
		sender = &FakeSender{}
	}
	return &Store{OwnerID: ownerID, users: map[int64]*User{}, chats: map[int64]*Chat{},
		msgs: map[int64][]*Message{}, byID: map[int64]*Message{}, byCopy: map[copyKey]*Message{},
		flood: map[int64][]int64{}, FloodMax: 20, FloodWin: 60, Sender: sender, Now: time.Now,
		members: map[int64]bool{}, pinnedMsg: map[int64]int64{}, admins: map[int64]bool{},
		settings: Settings{RelayOpen: true, Buttons: []Button{}, ForcedChannels: []string{},
			WelcomeFA: "👋 سلام! پیام‌تان را همین‌جا بفرستید؛ مستقیم به صاحب ربات می‌رسد و پاسخ را همین‌جا می‌گیرید.",
			WelcomeEN: "👋 Hi! Send your message here; it goes directly to the owner and the reply comes back here.",
			ClosedFA:  "فعلا پاسخ‌گویی بسته است.", AutoReplyFA: "پیامت رسید."}}
}

func (s *Store) now() int64 { return s.Now().Unix() }

func (s *Store) UpsertUser(u User) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.users[u.ID]; ok {
		old.Name, old.Username, old.Lang, old.LastSeen = u.Name, u.Username, u.Lang, s.now()
		if u.Context != "" {
			old.Context = u.Context
		}
		return
	}
	u.FirstSeen, u.LastSeen = s.now(), s.now()
	cp := u
	s.users[u.ID] = &cp
}

func (s *Store) chatLocked(customerID int64) *Chat {
	c, ok := s.chats[customerID]
	if !ok {
		c = &Chat{CustomerID: customerID, Labels: []string{}}
		s.chats[customerID] = c
	}
	if u, ok := s.users[customerID]; ok {
		c.User = *u
	}
	return c
}

func (s *Store) floodLocked(customerID int64) error {
	now := s.now()
	keep := s.flood[customerID][:0]
	for _, t := range s.flood[customerID] {
		if now-t < s.FloodWin {
			keep = append(keep, t)
		}
	}
	if len(keep) >= s.FloodMax {
		s.flood[customerID] = keep
		return ErrFlood
	}
	s.flood[customerID] = append(keep, now)
	return nil
}

// CustomerMessage relays a customer message to the owner (PVME-01/05/06).
func (s *Store) RecordRequest() { s.mu.Lock(); s.requests++; s.mu.Unlock() }
func (s *Store) RecordError(err error) {
	if err == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastErr == err.Error() {
		s.lastErrN++
	} else {
		s.lastErr, s.lastErrN = err.Error(), 1
	}
	s.lastErrAt = s.now()
}
func (s *Store) CustomerMessage(customerID int64, text, mediaKind, mediaID string, replyTo int64) (*Message, error) {
	if customerID <= 0 || customerID == s.OwnerID {
		return nil, ErrForbidden
	}
	if err := validateTextMedia(text, mediaKind); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.chatLocked(customerID)
	if c.Banned {
		return nil, ErrBanned
	}
	if !s.settings.RelayOpen {
		return nil, ErrClosed
	}
	if !s.membershipOKLocked(customerID) {
		return nil, ErrNotMember
	}
	if c.MutedUntil > s.now() {
		return nil, ErrMuted
	}
	if err := s.floodLocked(customerID); err != nil {
		return nil, err
	}
	s.nextID++
	m := &Message{ID: s.nextID, ChatID: customerID, Text: text, MediaKind: mediaKind,
		MediaID: mediaID, ReplyTo: replyTo, At: s.now()}
	copyID, err := s.Sender.SendToOwner(customerID, m.ID, text, mediaKind, mediaID)
	if err != nil {
		return nil, err
	}
	m.RelayCopyID = copyID
	s.byCopy[copyKey{s.OwnerID, copyID}] = m
	s.byID[m.ID] = m
	s.msgs[customerID] = append(s.msgs[customerID], m)
	c.Unread++
	c.LastAt, c.LastText, c.MsgCount = m.At, preview(text, mediaKind), len(s.msgs[customerID])
	cp := *m
	return &cp, nil
}

// OwnerReplyByCopy routes an owner reply made by replying to the relayed
// copy in Telegram. Forged/unknown copy ids never route (PVME-02).
func (s *Store) OwnerReplyByCopy(copyID int64, text, mediaKind, mediaID string) (*Message, error) {
	s.mu.Lock()
	orig, ok := s.byCopy[copyKey{s.OwnerID, copyID}]
	s.mu.Unlock()
	if !ok {
		return nil, ErrNotFound
	}
	return s.OwnerMessage(orig.ChatID, text, mediaKind, mediaID, orig.ID)
}

// OwnerMessage sends from Mini App or bot command to one customer only.
func (s *Store) OwnerMessage(customerID int64, text, mediaKind, mediaID string, replyTo int64) (*Message, error) {
	return s.ownerMessage(customerID, text, mediaKind, mediaID, replyTo, 0)
}
func (s *Store) ownerMessage(customerID int64, text, mediaKind, mediaID string, replyTo, broadcastID int64) (*Message, error) {
	if err := validateTextMedia(text, mediaKind); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if customerID <= 0 || customerID == s.OwnerID {
		return nil, ErrForbidden
	}
	if _, known := s.users[customerID]; !known {
		if _, hasChat := s.chats[customerID]; !hasChat {
			return nil, ErrNotFound // no phantom recipients
		}
	}
	c := s.chatLocked(customerID)
	if c.Banned {
		return nil, ErrBanned
	}
	s.nextID++
	m := &Message{ID: s.nextID, ChatID: customerID, FromOwner: true, Text: text, Buttons: append([]Button{}, s.settings.Buttons...), BroadcastID: broadcastID,
		MediaKind: mediaKind, MediaID: mediaID, ReplyTo: replyTo, At: s.now()}
	copyID, err := s.Sender.SendToCustomer(customerID, m.ID, text, mediaKind, mediaID)
	if err != nil {
		return nil, err
	}
	m.RelayCopyID = copyID
	s.byCopy[copyKey{customerID, copyID}] = m
	s.byID[m.ID] = m
	s.msgs[customerID] = append(s.msgs[customerID], m)
	c.LastAt, c.LastText, c.MsgCount = m.At, preview(text, mediaKind), len(s.msgs[customerID])
	cp := *m
	return &cp, nil
}

func validateTextMedia(text, mediaKind string) error {
	if strings.TrimSpace(text) == "" && mediaKind == "" {
		return ErrEmpty
	}
	if len([]rune(text)) > 4096 {
		return ErrEmpty
	}
	switch mediaKind {
	case "", "photo", "video", "voice", "document", "sticker", "audio", "animation":
		return nil
	}
	return ErrForbidden
}

func preview(text, mediaKind string) string {
	if text != "" {
		return text
	}
	return "[" + mediaKind + "]"
}

// Edit/Delete/React sync through the mapping (PVME-06). Only the author side
// may edit/delete its own message.
func (s *Store) actorOK(m *Message, actorID int64) bool {
	if m.FromOwner {
		return actorID == s.OwnerID || s.admins[actorID]
	}
	return actorID == m.ChatID
}
func (s *Store) recomputePreviewLocked(customerID int64) {
	c := s.chats[customerID]
	if c == nil {
		return
	}
	c.LastText, c.MsgCount = "", 0
	for _, m := range s.msgs[customerID] {
		if !m.Deleted {
			c.LastText, c.LastAt = preview(m.Text, m.MediaKind), m.At
			c.MsgCount++
		}
	}
}
func (s *Store) Edit(msgID, actorID int64, text string) error {
	if strings.TrimSpace(text) == "" || len([]rune(text)) > 4096 {
		return ErrEmpty
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.byID[msgID]
	if !ok || m.Deleted {
		return ErrNotFound
	}
	if !s.actorOK(m, actorID) {
		return ErrForbidden
	}
	m.Text, m.Edited = text, true
	s.recomputePreviewLocked(m.ChatID)
	chat := m.ChatID
	if !m.FromOwner {
		chat = s.OwnerID
	}
	return s.Sender.EditCopy(chat, m.RelayCopyID, text)
}
func (s *Store) Delete(msgID, actorID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.byID[msgID]
	if !ok {
		return ErrNotFound
	}
	if !s.actorOK(m, actorID) {
		return ErrForbidden
	}
	m.Deleted, m.Text, m.MediaID, m.Buttons = true, "", "", nil
	s.recomputePreviewLocked(m.ChatID)
	chat := m.ChatID
	if !m.FromOwner {
		chat = s.OwnerID
	}
	return s.Sender.DeleteCopy(chat, m.RelayCopyID)
}
func (s *Store) React(msgID, actorID int64, reaction string) error {
	if len([]rune(reaction)) > 8 {
		return ErrForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.byID[msgID]
	if !ok || m.Deleted {
		return ErrNotFound
	}
	if actorID != s.OwnerID && !s.admins[actorID] && actorID != m.ChatID {
		return ErrForbidden
	}
	m.Reaction = reaction
	chat := m.ChatID
	if !m.FromOwner {
		chat = s.OwnerID
	}
	return s.Sender.ReactCopy(chat, m.RelayCopyID, reaction)
}

// Owner console queries (PVME-03/04).
func (s *Store) Chats(filter, query string) []Chat {
	s.mu.Lock()
	defer s.mu.Unlock()
	q := strings.ToLower(strings.TrimSpace(query))
	out := []Chat{}
	for _, c := range s.chats {
		switch filter {
		case "unread":
			if c.Unread == 0 {
				continue
			}
		case "pinned":
			if !c.Pinned {
				continue
			}
		case "banned":
			if !c.Banned {
				continue
			}
		}
		if q != "" && !s.matchLocked(c, q) {
			continue
		}
		cp := *c
		cp.Labels = append([]string{}, c.Labels...)
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Pinned != out[j].Pinned {
			return out[i].Pinned
		}
		return out[i].LastAt > out[j].LastAt
	})
	return out
}

func (s *Store) matchLocked(c *Chat, q string) bool {
	if strings.Contains(strings.ToLower(c.User.Name+" "+c.User.Username+" "+c.Note+" "+
		strings.Join(c.Labels, " ")), q) {
		return true
	}
	for _, m := range s.msgs[c.CustomerID] {
		if !m.Deleted && strings.Contains(strings.ToLower(m.Text), q) {
			return true
		}
	}
	return false
}

// Thread returns history; a customer may read only own thread (PVME-01).
func (s *Store) Thread(requesterID, customerID int64) ([]Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if requesterID != s.OwnerID && !s.admins[requesterID] && requesterID != customerID {
		return nil, ErrForbidden
	}
	out := []Message{}
	for _, m := range s.msgs[customerID] {
		cp := *m
		cp.Buttons = append([]Button{}, m.Buttons...)
		if requesterID != s.OwnerID && !s.admins[requesterID] {
			cp.RelayCopyID = 0
			if cp.Deleted {
				continue
			}
		}
		out = append(out, cp)
	}
	if requesterID == s.OwnerID {
		if c := s.chats[customerID]; c != nil {
			c.Unread = 0
		}
	}
	return out, nil
}

func (s *Store) knownLocked(customerID int64) bool {
	_, u := s.users[customerID]
	_, c := s.chats[customerID]
	return customerID > 0 && customerID != s.OwnerID && (u || c)
}
func (s *Store) SetBan(customerID int64, banned bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.knownLocked(customerID) {
		s.chatLocked(customerID).Banned = banned
	}
}
func (s *Store) SetMute(customerID, until int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.knownLocked(customerID) {
		s.chatLocked(customerID).MutedUntil = until
	}
}
func (s *Store) SetPin(customerID int64, pinned bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.knownLocked(customerID) {
		s.chatLocked(customerID).Pinned = pinned
	}
}
func (s *Store) SetNote(customerID int64, note string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.knownLocked(customerID) {
		s.chatLocked(customerID).Note = note
	}
}
func (s *Store) AddLabel(customerID int64, label string) {
	label = strings.TrimSpace(label)
	if label == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.knownLocked(customerID) {
		return
	}
	c := s.chatLocked(customerID)
	for _, l := range c.Labels {
		if l == label {
			return
		}
	}
	c.Labels = append(c.Labels, label)
}
func (s *Store) RemoveLabel(customerID int64, label string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.knownLocked(customerID) {
		return
	}
	c := s.chatLocked(customerID)
	out := c.Labels[:0]
	for _, l := range c.Labels {
		if l != label {
			out = append(out, l)
		}
	}
	c.Labels = out
}
