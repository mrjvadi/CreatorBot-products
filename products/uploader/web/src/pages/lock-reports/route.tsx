import { BarChart3 } from 'lucide-react'
import { ReportPage, ReportsPage } from '@kit/report'
import { call } from '../../api'
import type { PageRoute } from '../../routes'
import { REPORTS_PATH } from './path'

const routes: PageRoute[] = [
  { path: '/lock-reports', perm: 'settings', nav: { label: 'Lock reports', icon: BarChart3, order: 51, group: 'growth', phone: false, hint: 'Who saw a lock, joined and left' }, element: () => <ReportsPage call={call} base={REPORTS_PATH} /> },
  { match: /^\/lock-reports\/([^/]+)$/, perm: 'settings', element: ([id]) => <ReportPage call={call} id={id ?? ''} base={REPORTS_PATH} /> },
]
export default routes
