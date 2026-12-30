package banner

import "slices"

// TagNode is one tag of the tree of channel tags.
type TagNode struct {
	ID     int32
	Parent int32 // 0: a root
}

// Descendants is roots and every tag below them. A cycle in the data (which
// the database refuses) cannot loop it.
func Descendants(tags []TagNode, roots []int32) map[int32]bool {
	out := map[int32]bool{}
	for _, r := range roots {
		out[r] = true
	}
	for grew := true; grew; {
		grew = false
		for _, t := range tags {
			if !out[t.ID] && out[t.Parent] {
				out[t.ID], grew = true, true
			}
		}
	}
	return out
}

// ChannelInfo is what targeting needs to know about a channel.
type ChannelInfo struct {
	ChatID  int64
	OK      bool // the bot still holds every right it needs there
	Members int  // 0: not counted yet
	Tags    []int32
}

// Targets are where a campaign goes: channels under these tags (and their
// sub-tags) and these channels by id.
type Targets struct {
	Tags  []int32
	Chats []int64
}

// Eligible lists the chats a campaign reaches, in the order of chs. A lost
// channel is never eligible. The minimum member count applies to channels
// reached by a tag; a channel the admin named is wanted whatever its size.
func Eligible(chs []ChannelInfo, tags []TagNode, t Targets, minMembers int) []int64 {
	under := Descendants(tags, t.Tags)
	var out []int64
	for _, ch := range chs {
		if !ch.OK {
			continue
		}
		named := slices.Contains(t.Chats, ch.ChatID)
		byTag := slices.ContainsFunc(ch.Tags, func(id int32) bool { return under[id] }) && ch.Members >= minMembers
		if named || byTag {
			out = append(out, ch.ChatID)
		}
	}
	return out
}
