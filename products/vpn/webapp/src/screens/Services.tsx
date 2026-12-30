import { Plus, Server } from 'lucide-react'
import { useResource } from '@kit/miniapp/resource'
import { useRouter } from '@kit/miniapp/router'
import { Button, Message } from '@kit/miniapp/ui'
import { Loaded, Title } from '../components/Page'
import { ServiceRow } from '../components/ServiceCard'
import { useApp } from '../context'
import { useT } from '../i18n'

export function Services() {
  const { api } = useApp()
  const { t } = useT()
  const { push, tab } = useRouter()
  const res = useResource(api.services, [])
  return (
    <>
      <Title>{t('services.title')}</Title>
      <Loaded res={res} skeleton={[72, 72, 72]}>
        {({ services }) =>
          services.length === 0 ? (
            <Message icon={Server} title={t('services.none')}>
              <p>{t('services.none_text')}</p>
              <Button icon={Plus} onClick={() => tab('buy')}>{t('home.buy')}</Button>
            </Message>
          ) : (
            <div className="m-card m-list">
              {services.map((s) => <ServiceRow key={s.id} service={s} onClick={() => push('service', { id: String(s.id) })} />)}
            </div>
          )
        }
      </Loaded>
    </>
  )
}
