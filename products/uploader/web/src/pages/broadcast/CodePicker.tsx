import { useEffect, useState } from 'react'
import { CheckCircle2, Lock, Package } from 'lucide-react'
import { broadcasts, type CodeOption } from '../../api/broadcast'
import { useT } from '@kit/i18n'
import { describe, n } from '@kit/lib'
import { Notice, Skeleton } from '@kit/ui'

const blockerLabel: Record<string, string> = {
  disabled: 'disabled',
  expired: 'expired',
  empty: 'has no files',
  password: 'has a password',
  locks: 'has join locks',
  entitlement: 'needs a subscription',
  stale: 'uploaded under another bot token',
}

// CodePicker lists the codes that can be broadcast and says, for each one that
// cannot, why. Searching is by name or title; a code older than the newest
// 200 is found by typing its exact name.
export function CodePicker({ value, onPick }: { value: string; onPick: (slug: string) => void }) {
  const { t } = useT()
  const [q, setQ] = useState('')
  const [list, setList] = useState<CodeOption[] | null>(null)
  const [err, setErr] = useState('')

  useEffect(() => {
    let live = true
    const id = window.setTimeout(() => {
      broadcasts.codes(q.trim()).then(
        (l) => {
          if (!live) return
          setList(l)
          setErr('')
        },
        (e) => live && setErr(describe(e)),
      )
    }, 250)
    return () => {
      live = false
      window.clearTimeout(id)
    }
  }, [q])

  return (
    <div>
      <label className="field">
        <span className="field-label">{t('Search a code by name or title')}</span>
        <input className="ltr" value={q} onChange={(e) => setQ(e.target.value)} />
      </label>
      {err && <Notice kind="error">{t(err)}</Notice>}
      {!err && list === null && <Skeleton rows={3} />}
      {list !== null && list.length === 0 && <p className="muted small">{t('No code matches')}</p>}
      {list !== null && list.length > 0 && (
        <div className="bc-codes" role="radiogroup" aria-label={t('Pick a code')}>
          {list.map((c) => (
            <button
              type="button"
              key={c.slug}
              role="radio"
              aria-checked={value === c.slug}
              className="bc-code"
              disabled={c.blocker !== ''}
              onClick={() => onPick(c.slug)}
            >
              {c.blocker ? <Lock aria-hidden /> : value === c.slug ? <CheckCircle2 aria-hidden /> : <Package aria-hidden />}
              <span className="grow">
                <span className="t">{c.title}</span>
                <span className="m">
                  <span className="mono">{c.slug}</span>
                  <span>{t('{n} files', { n: n(c.items) })}</span>
                  {c.blocker && <span>{t(blockerLabel[c.blocker] ?? c.blocker)}</span>}
                </span>
              </span>
            </button>
          ))}
        </div>
      )}
      <p className="hint muted small" style={{ marginTop: 8 }}>
        {t('Codes with a password, join lock or subscription cannot be broadcast: that would hand their files to people who did not pass the gate.')}
      </p>
    </div>
  )
}
