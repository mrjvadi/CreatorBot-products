import { useEffect, useState } from 'react'
import { Loader2, PlugZap } from 'lucide-react'
import { api, type ConnectResult, type Panel, type PanelBody, type PanelKind } from '../../api'
import { useT } from '@kit/i18n'
import { n } from '@kit/lib'
import { Field, Notice, Switch } from '@kit/ui'
import { useSubmit } from '../../components/bits'
import { HelpTip } from '../../components/HelpTip'
import { Modal } from '../../components/Modal'
import { KIND, KINDS, SPEC } from '../../lib/kinds'
import { OwnDomain } from './OwnDomain'
import { SubFound } from './SubFound'

const SUB_HINT: Partial<Record<PanelKind, string>> = {
  xui: 'Empty = read from the panel. With a domain customers get a subscription link, without one the configs.',
  hiddify: 'With a domain customers get a subscription link, with an IP address the configs. Empty = nothing.',
}

type Draft = { name: string; kind: PanelKind; base_url: string; username: string; password: string; token: string; web_path: string; sub: string; insecure: boolean; enabled: boolean; link_host: string; link_from: string }
const blank: Draft = { name: '', kind: 'marzban', base_url: '', username: '', password: '', token: '', web_path: '', sub: '', insecure: false, enabled: true, link_host: '', link_from: '' }

/**
 * Add or edit a panel. Secrets are write-only: an edit starts with empty
 * credential fields, and a field left empty keeps what is stored.
 */
export function PanelForm({ open, panel, exitOn, onClose, onSaved }: { open: boolean; exitOn: boolean; panel: Panel | null; onClose: () => void; onSaved: (p: Panel) => void }) {
  const { t } = useT()
  const [d, setD] = useState<Draft>(blank)
  const f = useSubmit()
  const [probe, setProbe] = useState<ConnectResult | null>(null)
  const [testing, setTesting] = useState(false)
  useEffect(() => {
    if (!open) return
    f.clear()
    setProbe(null)
    setD(panel ? { ...blank, name: panel.name, kind: panel.kind, sub: panel.sub_base_url, insecure: panel.insecure_tls, enabled: panel.enabled, link_host: panel.link_host ?? '', link_from: panel.link_from ?? '' } : blank)
  }, [open, panel])

  const spec = SPEC[d.kind]
  const manual = d.kind === 'manual'
  const set = <K extends keyof Draft>(k: K, v: Draft[K]) => setD((x) => ({ ...x, [k]: v }))
  const editing = panel !== null

  /** The form as typed. A write-only field is sent only when typed; empty keeps the stored value. */
  function secrets(body: PanelBody) {
    if (manual) return
    if (d.base_url.trim()) body.base_url = d.base_url.trim()
    if (d.username.trim()) body.username = d.username.trim()
    if (d.password) body.password = d.password
    if (d.token.trim()) body.token = d.token.trim()
    if (d.kind === 'xui' && d.web_path.trim()) body.web_base_path = d.web_path.trim()
  }

  async function submit() {
    const body: PanelBody = {
      name: d.name.trim(), sub_base_url: d.sub.trim(), insecure_tls: d.insecure, enabled: d.enabled,
      link_host: d.link_host.trim(), link_from: d.link_from.trim(),
    }
    if (!editing) body.kind = d.kind
    secrets(body)
    await f.run(async () => onSaved(editing ? await api.updatePanel(panel.id, body) : await api.createPanel(body)))
  }

  /** «تست اتصال»: login + list inbounds with what is typed (and the stored secrets for what is not). */
  async function test() {
    const body: PanelBody & { panel_id?: number } = { name: d.name.trim(), sub_base_url: d.sub.trim(), insecure_tls: d.insecure, enabled: d.enabled }
    if (editing) body.panel_id = panel.id
    else body.kind = d.kind
    secrets(body)
    setTesting(true)
    setProbe(null)
    await f.run(async () => setProbe(await api.testPanel(body)))
    setTesting(false)
  }

  const isXui = d.kind === 'xui'
  const found = probe?.inbounds?.length ?? 0

  const bad = f.bad
  return (
    <Modal open={open} title={editing ? t('Edit panel') : t('Add panel')} submitLabel={editing ? t('Save') : t('Add')} busy={f.busy} onSubmit={submit} onClose={onClose}>
      <Field label={t('Name')}>
        <input value={d.name} onChange={(e) => set('name', e.target.value)} maxLength={64} required {...bad('name')} />
      </Field>
      {!editing && (
        <Field label={t('Panel software')}>
          <select value={d.kind} onChange={(e) => set('kind', e.target.value as PanelKind)}>
            {KINDS.map((k) => <option key={k} value={k}>{t(KIND[k] ?? k)}</option>)}
          </select>
        </Field>
      )}
      {!manual && (
        <>
          <Field label={t('Panel address')} hint={editing ? t('Stored and hidden. Leave empty to keep it.') : t('With http:// or https:// and the secret path if the panel has one.')}>
            <input className="ltr" inputMode="url" autoComplete="off" value={d.base_url} onChange={(e) => set('base_url', e.target.value)} placeholder={editing ? '••••••••' : 'https://panel.example.com'} required={!editing} {...bad('base_url')} />
          </Field>
          {exitOn && d.base_url.trim().toLowerCase().startsWith('http://') && (
            <Notice kind="error">{t('This address is not encrypted: requests from the outgoing server to the panel can be read on the way. Use https:// if the panel has it.')}</Notice>
          )}
          <HelpTip id="panelAddress" />
          {isXui && (
            <Field label={t('Web base path')} hint={t('The secret path after the address, e.g. /FhW9zNA1/. Not part of the address above.')}>
              <input className="ltr" autoComplete="off" value={d.web_path} onChange={(e) => set('web_path', e.target.value)} placeholder={editing ? '••••••••' : '/FhW9zNA1/'} {...bad('web_base_path')} />
            </Field>
          )}
          {spec.needsToken || isXui ? (
            <Field label={isXui ? t('API token') : t('API key')} hint={isXui ? t('From the panel: Settings → Security → API Token. Used first; the username and password below are the fallback.') : editing ? t('Stored and hidden. Leave empty to keep it.') : undefined}>
              <input className="ltr" autoComplete="off" value={d.token} onChange={(e) => set('token', e.target.value)} placeholder={editing ? '••••••••' : ''} required={!editing && !isXui} {...bad('token')} />
            </Field>
          ) : null}
          {!spec.needsToken && (
            <div className="two-fields">
              <Field label={isXui ? t('Username (fallback)') : t('Username')}>
                <input className="ltr" autoComplete="off" value={d.username} onChange={(e) => set('username', e.target.value)} placeholder={editing ? '••••••' : ''} required={!editing && !isXui} {...bad('username')} />
              </Field>
              <Field label={isXui ? t('Password (fallback)') : t('Password')}>
                <input className="ltr" type="password" autoComplete="new-password" value={d.password} onChange={(e) => set('password', e.target.value)} placeholder={editing ? '••••••' : ''} required={!editing && !isXui} {...bad('password')} />
              </Field>
            </div>
          )}
          <div className="probe">
            <button type="button" className="secondary" disabled={testing || !(d.base_url.trim() || editing)} onClick={test}>
              {testing ? <Loader2 className="spin" /> : <PlugZap />} {testing ? t('Testing…') : t('Test connection')}
            </button>
            {probe && <Notice kind={probe.code === 'ok' ? 'ok' : 'error'}>{probe.message}{probe.code === 'ok' && found > 0 ? ' ' + t('{n} inbounds found; choose where to sell them on the Configs page.', { n: n(found) }) : ''}</Notice>}
            {probe && <SubFound probe={probe} typed={d.sub.trim()} onUse={(v) => set('sub', v)} />}
          </div>
          <OwnDomain />
          <Field label={t('Subscription address')} hint={t(SUB_HINT[d.kind] ?? 'Only when links must use another domain than the panel.')}>
            <input className="ltr" inputMode="url" value={d.sub} onChange={(e) => set('sub', e.target.value)} {...bad('sub_base_url')} />
          </Field>
          <div className="two-fields">
            <Field label={t('Replacement address')} hint={t('Shown to customers instead of the panel. Empty = off.')}>
              <input className="ltr" autoComplete="off" value={d.link_host} onChange={(e) => set('link_host', e.target.value)} placeholder="cdn.example.com" {...bad('link_host')} />
            </Field>
            <Field label={t('Address it replaces')} hint={t('Empty = the panel’s own address.')}>
              <input className="ltr" autoComplete="off" value={d.link_from} onChange={(e) => set('link_from', e.target.value)} {...bad('link_from')} />
            </Field>
          </div>
          <HelpTip id="linkHost" />
          <Switch label={t('Do not check the TLS certificate')} hint={t('Only for a panel with a self-made certificate. The first certificate seen is pinned and a changed one is refused, but the first connection can still be intercepted, so a valid certificate is the right fix.')} checked={d.insecure} onChange={(v) => set('insecure', v)} />
        </>
      )}
      {!manual && !editing && <p className="muted small">{t('After adding, its inbounds appear on the Configs page: choose their locations there.')}</p>}
      <Switch label={t('Sell from this panel')} checked={d.enabled} onChange={(v) => set('enabled', v)} />
      {f.error && <Notice kind="error">{t(f.error)}</Notice>}
    </Modal>
  )
}
