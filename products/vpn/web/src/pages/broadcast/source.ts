import type { Draft, Post, Source } from '@kit/broadcast'
import type { Audience, Broadcast, sales } from '../../salesApi'

const AUDIENCES: Audience[] = ['all', 'active', 'expired', 'never']
const AUDIENCE_LABEL: Record<Audience, string> = { all: 'Everyone', active: 'With an active service', expired: 'Service ended', never: 'Never bought' }

const post = (b: Broadcast): Post => ({
  ...b,
  done: b.total - b.left,
  audience: b.audience,
  limited_until: b.wait_until,
  last_error: b.reason,
})

const message = (d: Draft) => ({ text: d.text, button_title: d.buttonTitle, button_url: d.buttonURL })
const options = (d: Draft) => ({ ...message(d), pin: d.pin, parse_html: d.parseHTML, auto_delete_minutes: d.autoDelete, audience: d.audience as Audience })

let made: Source | undefined

/** The shop's broadcasts as the shared page reads them; built once, so the page does not reread on every render. */
export function source(api: typeof sales): Source {
  made ??= {
    list: async () => {
      const r = await api.broadcasts()
      return { posts: r.items.map(post), audiences: AUDIENCES.map((key) => ({ key, label: AUDIENCE_LABEL[key], count: r.audiences[key] ?? 0 })) }
    },
    preview: (d) => api.preview(message(d)),
    send: (d) =>
      d.kind === 'copy' || d.kind === 'forward'
        ? api.draftBroadcast({ ...options(d), kind: d.kind })
        : api.startBroadcast({ ...options(d), key: d.key }),
    confirm: (id) => api.moveBroadcast(id, 'confirm'),
    deleteMessages: (id) => api.moveBroadcast(id, 'delete-messages'),
    cancel: (id) => api.moveBroadcast(id, 'cancel'),
    pause: (id) => api.moveBroadcast(id, 'pause'),
    resume: (id) => api.moveBroadcast(id, 'resume'),
  }
  return made
}
