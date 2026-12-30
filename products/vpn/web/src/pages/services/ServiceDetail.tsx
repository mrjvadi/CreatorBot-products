import { useState } from 'react'
import { CalendarPlus, History, Link2, Minus, MessageSquare, Plus, Power, PowerOff, RefreshCw, RotateCcw, Smartphone, Trash2, WifiOff } from 'lucide-react'
import { api, type Action, type ActionType, type AuditEntry } from '../../api'
import { useT } from '@kit/i18n'
import { n, useLoad, when } from '@kit/lib'
import { Progress } from '@kit/chart'
import { Confirm, CopyButton, Empty, Field, Notice, PageHead, Skeleton, useToast } from '@kit/ui'
import { StatusPill, useAction } from '../../components/bits'
import { daysLeft, gb, handle } from '../../lib/fmt'
import { ActionDialog } from './ActionDialog'
import { ServiceSubCard } from './ServiceSub'
import { Dot } from './parts'

const ACTIVITY: Record<string, string> = {
  'service.enable': 'Switched on', 'service.disable': 'Switched off', 'service.add_gb': 'Volume added', 'service.reduce_gb': 'Volume reduced',
  'service.add_days': 'Days added', 'service.reset_usage': 'Usage reset', 'service.revoke_sub': 'New link made', 'service.clear_ips': 'Addresses cleared',
  'service.device_limit': 'Device limit set', 'service.note': 'Note changed', 'service.delete': 'Deleted', 'service.message': 'Message sent',
  'service.renew': 'Renewed with a plan', 'service.page_token': 'New page link made', 'service.grant': 'Given by an admin', 'service.import_row': 'Imported',
}

export function ServiceDetailPage({ id }: { id: number }) {
  const { t } = useT()
  const toast = useToast()
  const [d, reload] = useLoad(() => api.service(id), [id])
  const [dialog, setDialog] = useState<ActionType | null>(null)
  const [run, busy, error] = useAction()
  const [note, setNote] = useState<string | null>(null)
  const [newPage, setNewPage] = useState(false)
  if (d.state === 'loading') return <Skeleton rows={6} />
  if (d.state === 'error') return <Notice kind="error" retry={reload}>{t(d.error)}</Notice>
  const { service: s, panel, live, sub_url: link, configs, activity } = d.data
  const caps = panel.caps
  const left = daysLeft(s.expires_at)
  const removed = s.status === 'removed'
  const on = s.status !== 'disabled'
  const toggle = (type: 'enable' | 'disable') => run(async () => {
    const a: Action = { type }
    const { result } = await api.serviceAction(id, a)
    toast(result.ok ? 'ok' : 'error', result.message || t('Done'))
    reload()
  })
  const ips = live?.ips ?? []
  return (
    <div className="page-stack">
      <PageHead title={s.username} sub={`${s.product_title} · ${s.location}`} back={{ to: '/services', label: t('Services') }}>
        {!removed && (on
          ? <button type="button" className="secondary" disabled={busy} onClick={() => void toggle('disable')}><PowerOff /> {t('Disable')}</button>
          : <button type="button" disabled={busy} onClick={() => void toggle('enable')}><Power /> {t('Enable')}</button>)}
        {!removed && <button type="button" className="danger outline" onClick={() => setDialog('delete')}><Trash2 /> {t('Delete')}</button>}
      </PageHead>
      {error && <Notice kind="error">{t(error)}</Notice>}
      {removed && <Notice kind="warn">{t('This service was deleted.')}</Notice>}
      {live && !live.ok && <Notice kind="warn">{t('The panel did not answer; the numbers are the last saved ones.')}</Notice>}

      <div className="cols">
        <section className="card">
          <div className="card-head">
            <h2>{t('Usage')}</h2>
            <span className="row-actions"><StatusPill status={s.status} />{s.trial && <span className="pill violet">{t('Trial')}</span>}{(live?.online ?? s.online) && <Dot on label={t('Online now')} />}</span>
          </div>
          <Progress value={live?.ok ? live.used_bytes : s.used_bytes} max={s.volume_bytes || s.used_bytes || 1} auto={s.volume_bytes > 0} ariaLabel={t('Used volume')} size="md" />
          <p className="usage-line num">{gb(live?.ok ? live.used_bytes : s.used_bytes, t)} / {gb(s.volume_bytes, t, true)}</p>
          <dl className="facts">
            <div><dt>{t('Days left')}</dt><dd>{left === null ? t('No expiry') : left < 0 ? t('Ended {n} days ago', { n: n(-left) }) : t('{n} days left', { n: n(left) })}</dd></div>
            <div><dt>{t('Ends')}</dt><dd>{s.expires_at ? when(s.expires_at) : s.status === 'on_hold' ? t('Starts at the first connection') : '—'}</dd></div>
            <div><dt>{t('Created')}</dt><dd>{when(s.created_at)}</dd></div>
            <div><dt>{t('Last seen')}</dt><dd>{(live?.online_at ?? s.online_at) ? when((live?.online_at ?? s.online_at)!) : t('Never connected')}</dd></div>
            <div><dt>{t('Customer')}</dt><dd><a href={'#/users/' + s.user_id}>{handle(s.user_name || s.user_id)}</a></dd></div>
            <div><dt>{t('Panel')}</dt><dd>{panel.name}</dd></div>
            {caps.device_limit && <div><dt>{t('Device limit')}</dt><dd>{(live?.ok ? live.device_limit : s.device_limit ?? 0) || t('No limit')}</dd></div>}
          </dl>
        </section>

        <section className="card">
          <div className="card-head"><h2>{t(configs.length ? 'Configs' : 'Subscription link')}</h2></div>
          {configs.length ? <ConfigList id={id} configs={configs} qr={d.data.has_qr && !removed} /> : link ? (
            <div className="link-box">
              {d.data.has_qr && !removed && <img className="qr" src={api.qrUrl(id)} alt={t('QR code of the subscription link')} width={132} height={132} />}
              <div className="link-side">
                <bdi dir="ltr" className="link-text">{link}</bdi>
                <div className="row-actions"><CopyButton text={link} label={t('Copy link')} /></div>
                {d.data.revoked_at && <p className="muted small">{t('The previous link was revoked {when}.', { when: when(d.data.revoked_at) })}</p>}
              </div>
            </div>
          ) : <p className="muted">{t('This service has no link.')}</p>}
        </section>
      </div>

      {d.data.sub && <ServiceSubCard id={id} sub={d.data.sub} removed={removed} onChanged={reload} />}

      {!removed && d.data.page_url && (
        <section className="card">
          <div className="card-head"><div><h2>{t('Subscription page')}</h2><p className="lead">{t('Customers open this link in a browser; apps get the subscription from the same link.')}</p></div></div>
          <div className="link-box">
            <img className="qr" src={api.pageQrUrl(id)} alt={t('QR code of the page link')} width={132} height={132} />
            <div className="link-side">
              <bdi dir="ltr" className="link-text">{d.data.page_url}</bdi>
              <div className="row-actions">
                <CopyButton text={d.data.page_url} label={t('Copy link')} />
                <a className="btn secondary" href={d.data.page_url} target="_blank" rel="noopener noreferrer">{t('Open page')}</a>
                <button type="button" className="secondary" disabled={busy} onClick={() => setNewPage(true)}><Link2 /> {t('New page link')}</button>
              </div>
            </div>
          </div>
        </section>
      )}
      <Confirm open={newPage} title={t('Make a new page link?')} body={t('The old page link stops working at once. Send the new one to the customer.')} confirmLabel={t('New page link')}
        onClose={() => setNewPage(false)} onConfirm={() => { setNewPage(false); void run(async () => { await api.rotatePageToken(id); toast('ok', t('Done')); reload() }) }} />

      {!removed && (
        <section className="card">
          <div className="card-head"><h2>{t('Actions')}</h2></div>
          <div className="action-grid">
            <button type="button" className="secondary" onClick={() => setDialog('renew')}><RefreshCw /> {t('Renew with a plan')}</button>
            <button type="button" className="secondary" onClick={() => setDialog('add_gb')}><Plus /> {t('Add GB')}</button>
            <button type="button" className="secondary" onClick={() => setDialog('reduce_gb')}><Minus /> {t('Reduce GB')}</button>
            <button type="button" className="secondary" onClick={() => setDialog('add_days')}><CalendarPlus /> {t('Add days')}</button>
            <button type="button" className="secondary" onClick={() => setDialog('reset_usage')}><RotateCcw /> {t('Reset usage')}</button>
            {caps.revoke_sub && <button type="button" className="secondary" onClick={() => setDialog('revoke_sub')}><Link2 /> {t('New link')}</button>}
            {caps.clear_ips && <button type="button" className="secondary" onClick={() => setDialog('clear_ips')}><WifiOff /> {t('Clear addresses')}</button>}
            {caps.device_limit && <button type="button" className="secondary" onClick={() => setDialog('device_limit')}><Smartphone /> {t('Device limit')}</button>}
            <button type="button" className="secondary" onClick={() => setDialog('message')}><MessageSquare /> {t('Message')}</button>
          </div>
        </section>
      )}

      <div className="cols">
        {caps.connected_ips && (
          <section className="card">
            <div className="card-head"><h2>{t('Connected addresses')}</h2><span className="badge">{n(ips.length)}</span></div>
            {ips.length === 0 ? <p className="muted">{t('No address is connected now.')}</p> : <ul className="ip-list">{ips.map((ip) => <li key={ip}><bdi dir="ltr">{ip}</bdi></li>)}</ul>}
          </section>
        )}
        <section className="card">
          <div className="card-head"><h2>{t('Note')}</h2></div>
          <Field label={t('Only admins see this')}>
            <textarea rows={3} maxLength={500} value={note ?? s.note} onChange={(e) => setNote(e.target.value)} disabled={removed} />
          </Field>
          <div className="actions">
            <button type="button" disabled={busy || removed || note === null || note === s.note}
              onClick={() => void run(async () => { await api.serviceAction(id, { type: 'note', note: note ?? '' }); setNote(null); reload() })}>{t('Save')}</button>
          </div>
        </section>
      </div>

      <section className="card pad-0">
        <div className="card-head pad"><h2><History aria-hidden /> {t('Activity')}</h2></div>
        {activity.length === 0 ? <Empty title={t('No admin action yet')} /> : <div className="list">{activity.map((a) => <ActivityRow key={a.id} a={a} />)}</div>}
      </section>

      <ActionDialog type={dialog} service={s} limit={live?.ok ? live.device_limit : s.device_limit ?? 0} onClose={() => setDialog(null)} onDone={() => { const gone = dialog === 'delete'; setDialog(null); if (gone) location.hash = '#/services'; else reload() }} />
    </div>
  )
}

function ActivityRow({ a }: { a: AuditEntry }) {
  const { t } = useT()
  const d = a.detail ?? {}
  const bits: string[] = []
  if (typeof d.gb === 'number') bits.push(`${n(d.gb)} ${t('GB')}`)
  if (typeof d.days === 'number') bits.push(t('{n} days', { n: n(d.days) }))
  if (typeof d.limit === 'number') bits.push(t('{n} devices', { n: n(d.limit) }))
  if (d.on_panel === true) bits.push(t('on the panel too'))
  if (typeof d.code === 'string' && d.code) bits.push(t('refused'))
  return (
    <div className="list-item">
      <div className="grow">
        <div className="title">{t(ACTIVITY[a.action] ?? a.action)}{bits.length > 0 && <span className="muted small"> · {bits.join(' · ')}</span>}</div>
        <div className="meta"><span>{when(a.at)}</span><span>{t('By admin {id}', { id: a.actor })}</span></div>
      </div>
    </div>
  )
}

/** Without a domain the customer connects with the configs, so support sees them. */
function ConfigList({ id, configs, qr }: { id: number; configs: string[]; qr: boolean }) {
  const { t } = useT()
  return (
    <>
      <p className="lead">{t('No domain, so the customer receives these configs instead of a subscription link.')}</p>
      <div className="link-box">
        {qr && <img className="qr" src={api.qrUrl(id)} alt={t('QR code of the first config')} width={132} height={132} />}
        <ul className="config-list">
          {configs.map((c) => (
            <li key={c}>
              <bdi dir="ltr" className="link-text">{c}</bdi>
              <CopyButton text={c} label={t('Copy config')} />
            </li>
          ))}
        </ul>
      </div>
    </>
  )
}
