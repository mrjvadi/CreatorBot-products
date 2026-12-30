package archive

import (
	"context"
	"strconv"

	"github.com/mrjvadi/platform-sdk-go/tg"
)

// Status is what the panel's shared-archive card shows.
type Status struct {
	// LastSync is an RFC 3339 time, empty before the first good run.
	LastSync string `json:"last_sync"`
	// Items counts the files added by the sync so far.
	Items int `json:"items"`
	// Error is the last run's failure in plain words, empty when it went well.
	Error string `json:"error"`
	// InGroup says whether the bot is a member of the archive group; nil when
	// Telegram could not be asked. Without membership nothing can be copied.
	InGroup *bool `json:"in_group"`
}

// Status reads the sync state and asks Telegram whether the bot is in the group.
func (s *Syncer) Status(ctx context.Context) Status {
	st := Status{LastSync: s.read(ctx, SettingLast), Error: s.read(ctx, SettingError)}
	st.Items, _ = strconv.Atoi(s.read(ctx, SettingItems))
	if s.cfg.InGroup != nil {
		if in, err := s.cfg.InGroup(ctx); err == nil {
			st.InGroup = &in
		} else {
			s.cfg.Log.Warn("shared archive: group membership check", "err", err)
		}
	}
	return st
}

// MemberOf reports whether a chat member entry means "inside the chat".
func MemberOf(m tg.ChatMember) bool {
	switch m.Status {
	case "creator", "administrator", "member":
		return true
	case "restricted":
		return m.IsMember != nil && *m.IsMember
	}
	return false
}
