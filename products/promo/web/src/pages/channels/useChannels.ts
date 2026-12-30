import { bannerApi, type Chat, type ChatTag } from '../../bannerApi'
import { useLoad, type Loaded } from '@kit/lib'

/** The channels and their tag tree, loaded together; `put` swaps in the chat the server sent back. */
export function useChannels(): { data: Loaded<{ chats: Chat[]; tags: ChatTag[] }>; reload: () => void; put: (c: Chat) => void } {
  const [data, reload, set] = useLoad(async () => {
    const [chats, tags] = await Promise.all([bannerApi.chats(), bannerApi.chatTags()])
    return { chats, tags }
  }, [])
  const put = (c: Chat) => {
    if (data.state === 'ok') set({ ...data.data, chats: data.data.chats.map((x) => (x.chat_id === c.chat_id ? c : x)) })
  }
  return { data, reload, put }
}
