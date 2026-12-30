import { useState } from 'react'
import { linksApi, type CodeLinks, type LinkInput } from '../../api/links'
import { useT } from '@kit/i18n'
import { describe, useLoad } from '@kit/lib'
import { useToast } from '@kit/ui'

// Loading and every write of a code's named links. A write reloads the list
// from the server, so the numbers and states shown are always its own.
export function useCodeLinks(slug: string) {
  const { t } = useT()
  const toast = useToast()
  const [data, reload, setData] = useLoad<CodeLinks>(() => linksApi.list(slug), [slug])
  const [busy, setBusy] = useState(false)

  async function write(action: () => Promise<unknown>, done: string): Promise<boolean> {
    setBusy(true)
    try {
      await action()
      setData(await linksApi.list(slug))
      toast('ok', t(done))
      return true
    } catch (e) {
      toast('error', t(describe(e)))
      return false
    } finally {
      setBusy(false)
    }
  }

  return {
    data,
    reload,
    busy,
    create: (name: string) => write(() => linksApi.create(slug, { name }), 'Named link added'),
    patch: (id: number, l: LinkInput) => write(() => linksApi.patch(slug, id, l), 'Saved'),
    remove: (id: number) => write(() => linksApi.remove(slug, id), 'Deleted'),
    setNamedOnly: (on: boolean) => write(() => linksApi.setNamedOnly(slug, on), 'Saved'),
  }
}
