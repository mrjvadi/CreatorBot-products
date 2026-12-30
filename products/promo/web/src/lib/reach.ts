// Which channels a campaign reaches, worked out the way the server does it
// (internal/banner/target.go): a lost channel never; a named channel whatever
// its size; a channel under a chosen tag (or a sub-tag) only with enough members. Pure.
import type { Chat, ChatTag } from '../bannerApi'
import { withDescendants } from './tagTree'

export type Targets = { tags: number[]; chats: number[]; minMembers: number }

export function reachedChats(chats: Chat[], tags: ChatTag[], t: Targets): Chat[] {
  const under = new Set<number>()
  for (const id of t.tags) for (const x of withDescendants(tags, id)) under.add(x)
  return chats.filter((c) => c.ok && (t.chats.includes(c.chat_id) || (c.tags.some((id) => under.has(id)) && c.member_count >= t.minMembers)))
}
