package pvme

import (
	"encoding/json"
	"strings"
)

// Researched admin-panel patterns (telegram_bot_admin_panel skill):
// audit log, warn, segment broadcast, scheduled broadcast, backup/restore,
// role-scoped admins.

type AuditEntry struct {
	At     int64  `json:"at"`
	Actor  int64  `json:"actor"`
	Action string `json:"action"`
	Target int64  `json:"target,omitempty"`
	Detail string `json:"detail,omitempty"`
}

type Scheduled struct {
	ID   int64  `json:"id"`
	At   int64  `json:"at"`
	Text string `json:"text"`
	Done bool   `json:"done"`
}

func (s *Store) Audit(actor int64, action string, target int64, detail string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.audit = append(s.audit, AuditEntry{At: s.now(), Actor: actor, Action: action, Target: target, Detail: detail})
}

func (s *Store) AuditLog() []AuditEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]AuditEntry{}, s.audit...)
	return out
}

// Warn increments warn count; 3 warns auto-mute 1 hour (admin can unmute).
func (s *Store) Warn(customerID int64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.knownLocked(customerID) {
		return 0
	}
	c := s.chatLocked(customerID)
	c.Warns++
	if c.Warns >= 3 {
		c.MutedUntil = s.now() + 3600
	}
	return c.Warns
}

// BroadcastSegment sends only to customers carrying the label.
func (s *Store) BroadcastSegment(label, text string) (int, error) {
	if strings.TrimSpace(text) == "" {
		return 0, ErrEmpty
	}
	s.mu.Lock()
	ids := []int64{}
	for id, c := range s.chats {
		if c.Banned {
			continue
		}
		for _, l := range c.Labels {
			if l == label {
				ids = append(ids, id)
			}
		}
	}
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

func (s *Store) ScheduleBroadcast(at int64, text string) Scheduled {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	sc := Scheduled{ID: s.nextID, At: at, Text: text}
	s.scheduled = append(s.scheduled, sc)
	return sc
}

// RunDueBroadcasts delivers due scheduled broadcasts; returns delivered total.
func (s *Store) RunDueBroadcasts() int {
	s.mu.Lock()
	due := []Scheduled{}
	for i := range s.scheduled {
		if !s.scheduled[i].Done && s.scheduled[i].At <= s.now() {
			s.scheduled[i].Done = true
			due = append(due, s.scheduled[i])
		}
	}
	s.mu.Unlock()
	total := 0
	for _, sc := range due {
		n, _ := s.Broadcast(sc.Text)
		total += n
	}
	return total
}

func (s *Store) ScheduledList() []Scheduled {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Scheduled{}, s.scheduled...)
}

// Backup exports chats/settings/messages as JSON (no secrets exist locally).
func (s *Store) Backup() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return json.Marshal(map[string]any{
		"settings": s.settings, "chats": s.chats, "messages": s.msgs, "users": s.users,
	})
}

// Restore replaces state from Backup JSON; corrupt/duplicate/nil data
// fails closed and stale admin/membership/pin state is cleared.
func (s *Store) Restore(data []byte) error {
	var v struct {
		Settings Settings             `json:"settings"`
		Chats    map[int64]*Chat      `json:"chats"`
		Messages map[int64][]*Message `json:"messages"`
		Users    map[int64]*User      `json:"users"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	if v.Chats == nil {
		v.Chats = map[int64]*Chat{}
	}
	if v.Messages == nil {
		v.Messages = map[int64][]*Message{}
	}
	if v.Users == nil {
		v.Users = map[int64]*User{}
	}
	seenID, seenCopy := map[int64]bool{}, map[copyKey]bool{}
	for cid, c := range v.Chats {
		if c == nil || cid <= 0 || c.CustomerID != cid {
			return ErrForbidden
		}
	}
	for uid, u := range v.Users {
		if u == nil || uid <= 0 || u.ID != uid {
			return ErrForbidden
		}
	}
	for cid, list := range v.Messages {
		for _, m := range list {
			if m == nil || m.ChatID != cid || m.ID <= 0 || seenID[m.ID] {
				return ErrForbidden
			}
			seenID[m.ID] = true
			if m.RelayCopyID != 0 {
				chat := cid
				if !m.FromOwner {
					chat = s.OwnerID
				}
				k := copyKey{chat, m.RelayCopyID}
				if seenCopy[k] {
					return ErrForbidden
				}
				seenCopy[k] = true
			}
		}
	}
	s.mu.Lock()
	s.chats, s.msgs, s.users = v.Chats, v.Messages, v.Users
	s.admins, s.members, s.pinnedMsg = map[int64]bool{}, map[int64]bool{}, map[int64]int64{}
	s.audit, s.scheduled = nil, nil
	s.byID, s.byCopy = map[int64]*Message{}, map[copyKey]*Message{}
	for _, list := range s.msgs {
		for _, m := range list {
			s.byID[m.ID] = m
			if m.RelayCopyID != 0 {
				chat := m.ChatID
				if !m.FromOwner {
					chat = s.OwnerID
				}
				s.byCopy[copyKey{chat, m.RelayCopyID}] = m
			}
			if m.ID > s.nextID {
				s.nextID = m.ID
			}
		}
	}
	s.mu.Unlock()
	s.SetSettings(v.Settings) // forces PriceSet/Sellable false + validation
	return nil
}

// Admin roles: owner is super admin; scoped admins may relay but not
// change settings/broadcast-delete (checked at API layer via IsAdmin).
func (s *Store) SetAdmin(userID int64, admin bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if admin {
		s.admins[userID] = true
	} else {
		delete(s.admins, userID)
	}
}
func (s *Store) IsAdmin(userID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return userID == s.OwnerID || s.admins[userID]
}
