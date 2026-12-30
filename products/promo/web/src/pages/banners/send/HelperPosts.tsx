import { useState } from 'react'
import { Trash2 } from 'lucide-react'
import { useT } from '@kit/i18n'
import { Confirm, Notice } from '@kit/ui'
import { when } from '@kit/lib'
import { ApiError } from '../../../api'
import { helperApi, type HelperChat, type HelperPost } from '../../../helperApi'

/** What helpers posted of this banner, each deletable. */
export function HelperPosts({ posts, chats, onDeleted }: { posts: HelperPost[]; chats: HelperChat[]; onDeleted: () => void }) {
  const { t } = useT()
  const [asking, setAsking] = useState<HelperPost>()
  const [error, setError] = useState('')
  if (posts.length === 0) return null
  const title = (p: HelperPost) => chats.find((c) => c.chat_id === p.chat_id)?.title ?? String(p.chat_id)
  async function remove(p: HelperPost) {
    setError('')
    try {
      await helperApi.remove(p.chat_id, p.message_id)
      onDeleted()
    } catch (e) {
      setError(e instanceof ApiError ? e.message : 'Something went wrong')
    }
  }
  return (
    <section className="card">
      <h2 className="snd-h">{t('Posted by helpers')}</h2>
      {error && <Notice kind="error">{t(error)}</Notice>}
      <ul className="snd-posts">
        {posts.map((p) => (
          <li key={`${p.chat_id}.${p.message_id}`}>
            <span>
              <strong dir="auto">{title(p)}</strong>
              <span className="hint">
                <bdi dir="ltr">@{p.helper}</bdi> · {when(new Date(p.posted_at).toISOString())}
              </span>
            </span>
            <button type="button" className="danger icon" aria-label={t('Delete the post in {name}', { name: title(p) })} onClick={() => setAsking(p)}>
              <Trash2 />
            </button>
          </li>
        ))}
      </ul>
      <Confirm
        open={!!asking}
        title={t('Delete this post?')}
        body={t('It is removed from the chat.')}
        confirmLabel={t('Delete')}
        onClose={() => setAsking(undefined)}
        onConfirm={() => {
          const p = asking!
          setAsking(undefined)
          void remove(p)
        }}
      />
    </section>
  )
}
