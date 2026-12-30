import { useEffect, useState } from 'react'
import { api, type Panel, type StockResult } from '../../api'
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { Field, Notice } from '@kit/ui'
import { useSubmit } from '../../components/bits'
import { Modal } from '../../components/Modal'

/** Manual stock: ready configs pasted one per line; each is sold once. */
export function StockForm({ panel, onClose, onSaved }: { panel: Panel | null; onClose: () => void; onSaved: (p: Panel) => void }) {
  const { t } = useT()
  const [text, setText] = useState('')
  const f = useSubmit()
  const [res, setRes] = useState<StockResult | null>(null)
  useEffect(() => {
    if (panel) { setText(''); f.clear(); setRes(null) }
  }, [panel])

  async function submit() {
    if (!panel) return
    await f.run(async () => {
      const r = await api.importStock(panel.id, text)
      setRes(r)
      setText('')
      onSaved({ ...panel, stock: r.stock })
    })
  }
  const lines = text.split('\n').filter((l) => l.trim()).length
  return (
    <Modal open={panel !== null} title={t('Paste configs into {name}', { name: panel?.name ?? '' })} submitLabel={t('Add to stock')} busy={f.busy} disabled={lines === 0} onSubmit={submit} onClose={onClose}>
      <Field label={t('Configs, one per line')} hint={t('{n} lines. A line already in stock is skipped.', { n: n(lines) })}>
        <textarea className="ltr" rows={7} value={text} onChange={(e) => setText(e.target.value)} placeholder="vless://…" />
      </Field>
      {panel?.stock && <p className="muted small">{t('In stock now: {free} free, {held} sold.', { free: n(panel.stock.free), held: n(panel.stock.held) })}</p>}
      {res && <Notice kind="ok">{t('Added {a}, skipped {d} duplicates and {s} unreadable lines.', { a: n(res.added), d: n(res.duplicates), s: n(res.skipped) })}</Notice>}
      {f.error && <Notice kind="error">{t(f.error)}</Notice>}
    </Modal>
  )
}
