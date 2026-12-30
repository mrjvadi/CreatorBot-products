// The link with its QR, the apps that can import it, and the configs.

import { useState } from 'react'
import { ChevronDown, ExternalLink, PlugZap, QrCode } from 'lucide-react'
import { useResource } from '@kit/miniapp/resource'
import { openLink } from '@kit/miniapp/telegram'
import { Alert, Button, Card, CopyButton, Message } from '@kit/miniapp/ui'
import type { Connect, ConnectApp } from '../api'
import { Loaded, Title } from '../components/Page'
import { QR } from '../components/QR'
import { useApp } from '../context'
import { useT } from '../i18n'
import { openPage } from '../lib/apps'

export function ConnectScreen({ id }: { id: string }) {
  const { api } = useApp()
  const { t } = useT()
  const res = useResource(() => api.connect(id), [id])
  return (
    <>
      <Title>{t('connect.title')}</Title>
      <Loaded res={res} skeleton={[320, 120, 160]}>{(c) => <Content c={c} />}</Loaded>
    </>
  )
}

function Content({ c }: { c: Connect }) {
  const { t } = useT()
  const link = c.kind === 'page' || c.kind === 'subscription' ? (c.link ?? '') : ''
  if (c.kind === 'none' || (!link && c.configs.length === 0)) {
    return <Message icon={PlugZap} title={t('connect.none')}><p>{t('connect.none_text')}</p></Message>
  }
  return (
    <div className="m-stack">
      {c.last_resort && <Alert tone="warn">{t('connect.last_resort')}</Alert>}
      {link && <Link link={link} />}
      {link && c.apps.length > 0 && <Apps apps={c.apps.filter((a) => a.link)} />}
      {c.configs.length > 0 && <Configs configs={c.configs} main={!link} />}
    </div>
  )
}

function Link({ link }: { link: string }) {
  const { t } = useT()
  return (
    <Card title={t('connect.link')} className="link-card">
      <QR text={link} label={t('connect.qr_label')} tooLong={t('connect.qr_long')} />
      <p className="m-hint center">{t('connect.scan')}</p>
      <code className="link" dir="ltr">{link}</code>
      <CopyButton variant="primary" text={link} label={t('connect.copy_link')} done={t('copied')} />
    </Card>
  )
}

function Apps({ apps }: { apps: ConnectApp[] }) {
  const { t, lang } = useT()
  const [open, setOpen] = useState('')
  return (
    <Card title={t('connect.apps')} className="m-list">
      {apps.map((a) => {
        const url = openPage(window.location.origin, a.link, a.name, lang)
        const expanded = open === a.id
        return (
          <div key={a.id} className="app">
            <div className="m-row">
              <button type="button" className="app-name" aria-expanded={expanded} onClick={() => setOpen(expanded ? '' : a.id)}>
                <span className="m-row-main"><strong>{a.name}</strong><span className="m-hint">{a.platform}</span></span>
                <ChevronDown className={`m-chevron flip${expanded ? ' up' : ''}`} aria-hidden />
              </button>
              {url && <Button variant="secondary" icon={ExternalLink} onClick={() => openLink(url)}>{t('connect.add')}</Button>}
            </div>
            {expanded && <ol className="steps">{a.steps.map((s) => <li key={s}>{s}</li>)}</ol>}
          </div>
        )
      })}
    </Card>
  )
}

function Configs({ configs, main }: { configs: Connect['configs']; main: boolean }) {
  const { t } = useT()
  const [shown, setShown] = useState<number | null>(null)
  return (
    <Card title={t('connect.configs')} className="m-list">
      {configs.map((c, i) => (
        <div key={c.link}>
          <div className="m-row">
            <span className="m-row-main"><strong className="m-ltr">{c.name}</strong><span className="m-hint ellipsis" dir="ltr">{c.link}</span></span>
            <button type="button" className="m-icon-btn" aria-pressed={shown === i} aria-label={t('connect.show_qr', { name: c.name })} onClick={() => setShown(shown === i ? null : i)}><QrCode aria-hidden /></button>
            <CopyButton compact text={c.link} label={t('connect.copy_config', { name: c.name })} done={t('copied')} />
          </div>
          {shown === i && <div className="config-qr"><QR text={c.link} label={t('connect.qr_label')} tooLong={t('connect.qr_long')} /></div>}
        </div>
      ))}
      {configs.length > 1 && (
        <div className="copy-all">
          <CopyButton variant={main ? 'primary' : 'secondary'} text={configs.map((c) => c.link).join('\n')} label={t('connect.copy_all')} done={t('copied')} />
        </div>
      )}
    </Card>
  )
}
