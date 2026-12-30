import { ArrowRight, ChevronLeft } from 'lucide-react'
import { useMe } from '../../App'
import { LangSwitch, useT } from '@kit/i18n'
import { Link } from '@kit/lib'
import { NAV_GROUPS, allowed, navRoutes } from '../../routes'
import { PageHead, ThemeToggle } from '@kit/ui'

const TONES = ['', 'violet', 'teal', 'warn'] as const

// The /more route: a directory of every page, by group. Labels and hints are
// dictionary keys; they go through t() where rendered.
export function MorePage() {
  const { t } = useT()
  const me = useMe()
  const items = navRoutes.filter((r) => allowed(r, me.perms))
  return (
    <div className="page-stack">
      <PageHead
        title={t('More')}
        sub={
          <>
            <code className="ltr">{me.instance}</code> · <code className="ltr">{me.telegram_id}</code> {me.owner && <span className="pill violet">{t('Owner')}</span>}
          </>
        }
      />
      {NAV_GROUPS.map((g, gi) => {
        const list = items.filter((i) => i.nav.group === g.id)
        if (list.length === 0) return null
        const tone = TONES[gi % TONES.length]
        return (
          <section key={g.id} className="more-group" aria-labelledby={'more-' + g.id}>
            <h2 id={'more-' + g.id} className="more-title">
              {t(g.label)}
            </h2>
            <div className="mr-grid">
              {list.map((i) => (
                <Link key={i.path} to={i.path} className="card mr-card">
                  <span className={'row-ico ' + tone} aria-hidden>
                    <i.nav.icon />
                  </span>
                  <div className="grow">
                    <div className="title">{t(i.nav.label)}</div>
                    {i.nav.hint && <div className="meta">{t(i.nav.hint)}</div>}
                  </div>
                  <ChevronLeft className="chev flip-ltr" size={18} aria-hidden />
                </Link>
              ))}
            </div>
          </section>
        )
      })}
      <section className="card">
        <div className="rows">
          <a href="/#/bots" className="row-item mr-plain">
            <div className="text">
              <div>{t('All bots')}</div>
              <div className="muted small">{t('Back to the main panel')}</div>
            </div>
            <ArrowRight className="flip-ltr muted" size={18} aria-hidden />
          </a>
          <div className="row-item">
            <div className="text">{t('Language')}</div>
            <LangSwitch />
          </div>
          <div className="row-item">
            <div className="text">
              <div>{t('Appearance')}</div>
              <div className="muted small">{t('Light or dark')}</div>
            </div>
            <ThemeToggle />
          </div>
        </div>
      </section>
    </div>
  )
}
