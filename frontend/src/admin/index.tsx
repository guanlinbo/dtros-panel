import { useState, useEffect } from 'react'
import { useUI } from '../core'
import { Me, Head } from './kit'
import { Audit, Queue, People, PersonDetail, Roles, Subscriptions } from './people'
import { Dashboard, Reports } from './reports'
import { Plans, Nodes } from './products'
import { Finance, Marketing } from './commerce'
import { Tickets, Content } from './support'
import { uuidOK, type User } from './tools'
import { Routing } from './routing'
import './admin.css'

function Operations({ me }: { me: User }) {
  const { t } = useUI()
  const [nonce, set] = useState(0)
  const [status, update] = useState<boolean[]>([])
  useEffect(() => {
    const ctl = new AbortController()
    const signal = AbortSignal.any([ctl.signal, AbortSignal.timeout(5000)])
    void Promise.all(
      ['live', 'ready'].map(async (kind) => {
        try {
          const res = await fetch('/health/' + kind, { cache: 'no-store', signal })
          return res.ok && (await res.json()).code === 'ok'
        } catch {
          return false
        }
      }),
    ).then((data) => {
      if (!ctl.signal.aborted) update(data)
    })
    return () => ctl.abort()
  }, [nonce])
  return (
    <>
      <Head title={t('系统运维', 'Operations')}>
        <button
          onClick={() => {
            update([])
            set((n) => n + 1)
          }}
        >
          {t('重新检测', 'Check again')}
        </button>
      </Head>
      <div className="grid two">
        {[t('API 服务', 'API service'), t('数据库就绪', 'Database readiness')].map((title, i) => (
          <div className="card adm-tools" key={title}>
            <h2>{title}</h2>
            <span className={'badge ' + (status[i] ? 'success' : 'warn')}>
              {status[i] === undefined
                ? '…'
                : status[i]
                  ? t('正常', 'Healthy')
                  : t('检查失败', 'Failed')}
            </span>
          </div>
        ))}
      </div>
      {me.permissions.includes('reports.read') && <Queue />}
      {me.permissions.includes('audit.read') && <Audit />}
    </>
  )
}

export default function Admin({ path, me }: { path: string; me: User }) {
  const { t } = useUI()
  const [, base, tab = '', id = '', ...rest] = path.replace(/\/$/, '').split('/')
  const entries: Record<string, [string, React.ReactNode]> = {
    '': ['reports.read', <Dashboard />],
    users: ['users.read', id ? <PersonDetail id={id} /> : <People />],
    subscriptions: ['users.read', <Subscriptions />],
    plans: ['plans.manage', <Plans />],
    nodes: ['nodes.manage', <Nodes />],
    routing: ['routing.manage', <Routing />],
    finance: ['billing.manage', <Finance />],
    marketing: ['affiliate.manage', <Marketing />],
    tickets: ['support.manage', <Tickets id={id} />],
    content: ['content.manage', <Content />],
    roles: ['roles.manage', <Roles />],
    operations: ['', <Operations me={me} />],
    reports: ['reports.read', <Reports />],
  }
  const valid =
    base === 'admin' &&
    !rest.length &&
    (!id || (['users', 'tickets'].includes(tab) && uuidOK(id))) &&
    Object.hasOwn(entries, tab)
  const [permission, page] = valid ? entries[tab] : ['', null]
  const allowed = !permission || me.permissions.includes(permission)
  return (
    <Me.Provider value={me}>
      <div className="page stack adm" key={path}>
        {!valid ? (
          <Head title={t('404 · 页面不存在', '404 · Page not found')} />
        ) : allowed ? (
          page
        ) : (
          <section className="card stack">
            <Head title={t('403 · 权限不足', '403 · Not authorized')} />
            <span>
              {t('此页面需要权限', 'Permission required')} · {permission}
            </span>
            <a href="/admin/operations">{t('查看系统状态', 'View system status')}</a>
          </section>
        )}
      </div>
    </Me.Provider>
  )
}
