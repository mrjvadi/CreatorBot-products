package poster

import (
	"context"
	"sort"
	"time"

	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"

	"github.com/mrjvadi/memberbot/internal/store"
)

// ChatWeight is how many posts per hour one chat counts for in a bot's load.
const ChatWeight = 10

// maxChats bounds how many chats one listing checks.
const maxChats = 50

type ranked struct {
	Bot
	caps  map[string]store.Cap
	posts int
	load  int
}

// ranked are the posters, the least loaded first. A store that cannot say
// leaves load and capability unknown rather than failing the request.
func (s *Service) ranked(ctx context.Context) []ranked {
	caps, err := s.Store.Caps(ctx)
	if err != nil {
		s.Log.Warn("reading capabilities", "err", err)
	}
	posts, err := s.Store.PostsSince(ctx, s.Now().Add(-time.Hour))
	if err != nil {
		s.Log.Warn("reading loads", "err", err)
	}
	var out []ranked
	for _, b := range s.Fleet.Posters() {
		chats, err := s.Store.BotChats(ctx, b.ID)
		if err != nil {
			s.Log.Warn("reading chats", "err", err)
		}
		out = append(out, ranked{Bot: b, caps: caps[b.ID], posts: posts[b.ID], load: posts[b.ID] + len(chats)*ChatWeight})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].load != out[j].load {
			return out[i].load < out[j].load
		}
		return out[i].Username < out[j].Username
	})
	return out
}

// addURL opens Telegram's add dialog asking only for posting, editing and
// deleting. A group needs no posting right; pinning is asked for banners.
func addURL(username string, t posterv1.Target) string {
	if t == posterv1.Channel {
		return "https://t.me/" + username + "?startchannel&admin=post_messages+edit_messages+delete_messages"
	}
	return "https://t.me/" + username + "?startgroup=true&admin=delete_messages+pin_messages"
}

// Suggest answers which helper to add. When custom emoji are wanted, a bot
// probed unable is left out and one probed able comes first.
func (s *Service) Suggest(ctx context.Context, r posterv1.SuggestRequest) (posterv1.SuggestReply, error) {
	out := posterv1.SuggestReply{Helpers: []posterv1.Helper{}}
	if err := r.Validate(); err != nil {
		return out, invalid(err)
	}
	if err := s.authenticate(ctx, r.Auth); err != nil {
		return out, err
	}
	for _, b := range s.ranked(ctx) {
		c := capOf(b.caps, r.Target, false)
		if r.CustomEmoji && c == posterv1.No {
			continue
		}
		out.Helpers = append(out.Helpers, posterv1.Helper{Username: b.Username, Capability: c, Icon: capOf(b.caps, r.Target, true),
			PostsPerHour: b.posts, AddURL: addURL(b.Username, r.Target)})
	}
	if r.CustomEmoji {
		sort.SliceStable(out.Helpers, func(i, j int) bool {
			return out.Helpers[i].Capability == posterv1.Yes && out.Helpers[j].Capability != posterv1.Yes
		})
	}
	return out, nil
}

// Standing says which helpers are in one chat and whether the owner may post.
func (s *Service) Standing(ctx context.Context, r posterv1.StandingRequest) (posterv1.StandingReply, error) {
	out := posterv1.StandingReply{Helpers: []posterv1.Present{}}
	if err := r.Validate(); err != nil {
		return out, invalid(err)
	}
	owner, err := s.asOwner(ctx, r.Auth)
	if err != nil {
		return out, err
	}
	for _, b := range s.ranked(ctx) {
		st, err := look(ctx, b.Bot, r.ChatID, owner)
		if err != nil || st.chatType == "" || !st.botCanPost {
			continue
		}
		t := scope(st.chatType)
		out.Type = st.chatType
		out.OwnerAdmin = out.OwnerAdmin || st.ownerAdmin
		out.Helpers = append(out.Helpers, posterv1.Present{Username: b.Username, CanPost: true,
			Capability: capOf(b.caps, t, false), Icon: capOf(b.caps, t, true)})
	}
	return out, nil
}

// Chats are the chats the owner added a helper to and still administers.
func (s *Service) Chats(ctx context.Context, r posterv1.ChatsRequest) (posterv1.ChatsReply, error) {
	out := posterv1.ChatsReply{Chats: []posterv1.Chat{}}
	owner, err := s.asOwner(ctx, r.Auth)
	if err != nil {
		return out, err
	}
	rows, err := s.Store.ChatsAddedBy(ctx, owner)
	if err != nil {
		return out, err
	}
	bots := map[int64]Bot{}
	for _, b := range s.Fleet.Posters() {
		bots[b.ID] = b
	}
	at := map[int64]int{}
	for _, c := range rows {
		b, ok := bots[c.Bot]
		if !ok || !c.CanPost {
			continue
		}
		if i, seen := at[c.ID]; seen {
			out.Chats[i].Helpers = append(out.Chats[i].Helpers, b.Username)
			continue
		}
		if len(at) >= maxChats {
			break
		}
		st, err := look(ctx, b, c.ID, owner)
		if err != nil || !st.ownerAdmin || !st.botCanPost {
			continue
		}
		at[c.ID] = len(out.Chats)
		out.Chats = append(out.Chats, posterv1.Chat{ID: c.ID, Type: st.chatType, Title: st.title, Username: st.username,
			Helpers: []string{b.Username}})
	}
	return out, nil
}
