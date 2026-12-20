import { lazy, Suspense, useState, useEffect, useRef, type ReactNode, Component } from 'react'
import { createRoot } from 'react-dom/client'
import {
  LayoutGrid,
  Import as ImportIcon,
  ShoppingBag,
  ScrollText,
  Wallet,
  ChartNoAxesCombined,
  MonitorSmartphone,
  Users,
  Network,
  LifeBuoy,
  Mail,
  Settings,
  Search,
  Menu,
  X,
  LogOut,
  ChevronRight,
  Boxes,
  Tags,
  Radio,
  ShieldCheck,
  Route,
  Activity,
  MessagesSquare,
  FileText,
  PanelTop,
  Gift,
  Bell,
  Globe,
  type LucideIcon,
} from 'lucide-react'
import {
  Provider,
  useUI,
  go,
  logout,
  restore,
  session,
  remembered,
  useData,
  ApiError,
  type Role,
  type Me,
  type SiteInfo,
} from './core'
import Auth, { Appearance } from './auth'
import './ui.css'
const Admin = lazy(() => import('./admin'))
const Member = lazy(() => import('./member'))
const Site = lazy(() => import('./site'))
const SettingsPage = lazy(() => import('./settings'))
const Publisher = lazy(() => import('./publisher'))
type Item = [string, string, string, LucideIcon, string?]
const adminNav: Item[] = [
  ['/admin', '数据概览', 'Overview', LayoutGrid, 'reports.read'],
  ['/admin/users', '用户管理', 'Users', Users, 'users.read'],
  ['/admin/subscriptions', '订阅管理', 'Subscriptions', Boxes, 'users.read'],
  ['/admin/plans', '套餐管理', 'Plans', Tags, 'plans.manage'],
  ['/admin/nodes', '节点管理', 'Nodes', Radio, 'nodes.manage'],
  ['/admin/routing', '路由管理', 'Access rules', Route, 'routing.manage'],
  ['/admin/finance', '财务管理', 'Finance', Wallet, 'billing.manage'],
  ['/admin/reports', '数据报表', 'Reports', ChartNoAxesCombined, 'reports.read'],
  ['/admin/marketing', '营销推广', 'Marketing', Gift, 'affiliate.manage'],
  ['/admin/tickets', '客服工单', 'Support', MessagesSquare, 'support.manage'],
  ['/admin/content', '公告与通知', 'Notifications', Bell, 'content.manage'],
  ['/admin/site', '网站内容', 'Site editor', PanelTop, 'content.manage'],
  ['/admin/roles', '角色与权限', 'Permissions', ShieldCheck, 'roles.manage'],
  ['/admin/operations', '系统运维', 'Operations', Activity],
]
const userNav: Item[] = [
  ['/app', '概览', 'Overview', LayoutGrid],
  ['/app/subscriptions', '我的订阅', 'Subscriptions', Boxes],
  ['/app/import', '导入订阅', 'Import subscription', ImportIcon],
  ['/app/shop', '套餐商店', 'Shop', ShoppingBag],
  ['/app/traffic', '流量统计', 'Traffic', ChartNoAxesCombined],
  ['/app/nodes', '节点状态', 'Nodes', Network],
  ['/app/devices', '设备管理', 'Devices', MonitorSmartphone],
  ['/app/orders', '我的订单', 'Orders', ScrollText],
  ['/app/wallet', '我的钱包', 'Wallet', Wallet],
  ['/app/affiliate', '邀请推广', 'Referrals', Gift],
  ['/app/tickets', '工单中心', 'Support', LifeBuoy],
  ['/app/messages', '消息中心', 'Messages', Mail],
  ['/app/settings', '个人设置', 'Settings', Settings],
]
function Loading() {
  const { t } = useUI()
  return (
    <div className="loading" role="status">
      <i />
      {t('加载中…', 'Loading…')}
    </div>
  )
}
function Problem({ error, retry }: { error: Error; retry: () => void }) {
  const { t } = useUI()
  return (
    <div className="empty" role="alert">
      <h1>
        {error instanceof ApiError
          ? error.status || t('连接失败', 'Offline')
          : t('发生错误', 'Something went wrong')}
      </h1>
      <p>
        {error instanceof ApiError
          ? error.message
          : t('请检查网络连接或稍后重试', 'Check the connection and retry.')}
      </p>
      <div className="actions">
        <button onClick={retry}>{t('重新加载', 'Retry')}</button>
        <a href="/">{t('返回首页', 'Home')}</a>
      </div>
    </div>
  )
}
class Boundary extends Component<{ children: ReactNode }, { error: Error | null }> {
  state: { error: Error | null } = { error: null }
  static getDerivedStateFromError(error: Error) {
    return { error }
  }
  render() {
    return this.state.error ? (
      <Problem error={this.state.error} retry={() => location.reload()} />
    ) : (
      this.props.children
    )
  }
}
function Workspace({ path, role }: { path: string; role: Role }) {
  const { t, toast } = useUI()
  const admin = role === 'admin'
  const [drawer, open] = useState(false)
  const ref = useRef<HTMLDialogElement>(null)
  const [q, query] = useState('')
  const site = useData<SiteInfo>('/site')
  const me = useData<Me>(admin ? '/admin/me' : null)
  const nav = (admin ? adminNav : userNav).filter((i) => !i[4] || me.data?.permissions.includes(i[4]))
  const title = nav.find(([route], i) => path === route || (i > 0 && path.startsWith(route + '/')))
  useEffect(() => {
    document.title =
      (title ? t(title[1], title[2]) : t('收银台', 'Checkout')) + ' · ' + (site.data?.name || 'DTROS')
  }, [site.data, title, t])
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') open(false)
      if ((e.ctrlKey || e.metaKey) && e.key === 'k') {
        e.preventDefault()
        ref.current?.showModal()
      }
    }
    window.addEventListener('keydown', key)
    return () => window.removeEventListener('keydown', key)
  }, [])
  useEffect(() => {
    if (admin && me.data && path === '/admin' && !me.data.permissions.includes('reports.read'))
      go(nav[0][0], true)
  }, [me.data, path, admin])
  if (me.error) return <Problem error={me.error} retry={me.reload} />
  if (admin && !me.data) return <Loading />
  const link = ([url, cn, en, Icon]: Item) => (
    <a
      key={url}
      href={url}
      aria-current={title?.[0] === url ? 'page' : undefined}
      onClick={() => {
        open(false)
        ref.current?.close()
      }}
    >
      <Icon />
      {t(cn, en)}
    </a>
  )
  const found = nav
    .concat([
      ['/help', '帮助中心', 'Help', FileText],
      ['/', '官网首页', 'Home', Globe],
    ])
    .filter((i) => i.slice(0, 3).join(' ').toLowerCase().includes(q.trim().toLowerCase()))
  const workspace = admin ? t('管理后台', 'Administration') : t('用户中心', 'Workspace')
  return (
    <div className={'workspace ' + (admin ? 'staff ' : '') + (drawer ? 'open' : '')}>
      <a className="skip" href="#main">
        {t('跳到主要内容', 'Skip to main content')}
      </a>
      {drawer && (
        <button
          className="w-mask"
          aria-label={t('关闭菜单', 'Close menu')}
          onClick={() => open(false)}
        />
      )}
      <aside className="w-side">
        <a className="brand" href="/">
          <img alt="" src="/mark.svg" />
          {site.data?.name || 'DTROS'}
        </a>
        <div className="w-caption">{workspace}</div>
        <nav>{nav.map(link)}</nav>
        <div className="w-bottom">
          <a href={admin ? '/' : '/help'}>
            <Globe />
            {admin ? t('返回官网', 'Home') : t('帮助中心', 'Help')}
          </a>
          <button
            onClick={() => {
              if (confirm(t('退出当前会话？', 'Sign out?')))
                void logout(role).catch(() =>
                  toast(
                    t(
                      '已退出本机，无法确认服务端撤销',
                      'Signed out locally. Revocation could not be confirmed.',
                    ),
                  ),
                )
            }}
          >
            <LogOut />
            {t('退出登录', 'Sign out')}
          </button>
        </div>
      </aside>
      <div className="w-body">
        <header className="w-top">
          <button
            className="icon-button nav-toggle"
            onClick={() => open(true)}
            aria-label={t('展开菜单', 'Menu')}
          >
            <Menu />
          </button>
          <span className="breadcrumb">
            {workspace}
            <ChevronRight />
            <strong>{title ? t(title[1], title[2]) : t('收银台', 'Checkout')}</strong>
          </span>
          <button
            className="icon-button search-open"
            onClick={() => ref.current?.showModal()}
            aria-label={t('搜索页面', 'Search pages')}
          >
            <Search />
            <kbd>⌘ K</kbd>
          </button>
          <Appearance />
          <a className="avatar" aria-label={workspace} href={admin ? '/admin' : '/app/settings'}>
            {admin ? <ShieldCheck /> : <Users />}
          </a>
        </header>
        <main key={path + location.search} id="main" className="workspace-main">
          <Suspense fallback={<Loading />}>
            {path === '/app/settings' ? (
              <SettingsPage />
            ) : path === '/admin/site' ? (
              me.data?.permissions.includes('content.manage') ? (
                <Publisher />
              ) : (
                <Problem error={new ApiError(403, 'forbidden')} retry={me.reload} />
              )
            ) : admin ? (
              <Admin path={path} me={me.data!} />
            ) : (
              <Member path={path} />
            )}
          </Suspense>
        </main>
      </div>
      <dialog ref={ref} aria-label={t('搜索', 'Search')} className="search-dialog">
        <div className="row">
          <Search />
          <input
            aria-label={t('搜索页面', 'Search pages')}
            autoFocus
            type="search"
            placeholder={t('搜索页面…', 'Search pages…')}
            value={q}
            onChange={(e) => query(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && found.length) {
                ref.current?.close()
                go(found[0][0])
              }
            }}
          />
          <button
            className="icon-button"
            aria-label={t('关闭', 'Close')}
            onClick={() => ref.current?.close()}
          >
            <X />
          </button>
        </div>
        <nav>
          {found.map(link)}
          {!found.length && <p className="muted">{t('没有匹配页面', 'No matching pages')}</p>}
        </nav>
      </dialog>
    </div>
  )
}

function Guard({ path, role }: { path: string; role: Role }) {
  const [ready, setReady] = useState(!!session(role))
  const [err, error] = useState<Error | null>(null)
  const [attempt, retry] = useState(0)
  useEffect(() => {
    let live = true
    const expired = () => {
      if (!remembered(role) && live)
        go(
          (role === 'admin' ? '/admin/login' : '/login') +
            '?next=' +
            encodeURIComponent(path + location.search),
          true,
        )
    }
    if (!remembered(role)) {
      expired()
      return
    }
    const storage = (e: StorageEvent) => {
      if (e.key === 'dtros-' + role && !e.newValue) expired()
    }
    window.addEventListener('session', expired)
    window.addEventListener('storage', storage)
    restore(role)
      .then(() => {
        if (live) setReady(true)
      })
      .catch((e) => {
        if (live) error(e)
      })
    return () => {
      live = false
      window.removeEventListener('session', expired)
      window.removeEventListener('storage', storage)
    }
  }, [role, path, attempt])
  if (err)
    return (
      <Problem
        error={err}
        retry={() => {
          error(null)
          retry(attempt + 1)
        }}
      />
    )
  return ready ? <Workspace path={path} role={role} /> : <Loading />
}
function App() {
  const [loc, set] = useState(location.pathname + location.search)
  useEffect(() => {
    const pop = () => set(location.pathname + location.search)
    const click = (e: MouseEvent) => {
      if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey)
        return
      const a = (e.target as Element)?.closest('a')
      if (
        !a ||
        a.target ||
        a.hasAttribute('download') ||
        a.origin !== location.origin ||
        a.hash ||
        /^\/(api|panel)\//.test(a.pathname)
      )
        return
      e.preventDefault()
      go(a.pathname + a.search)
    }
    window.addEventListener('popstate', pop)
    pop()
    document.addEventListener('click', click)
    return () => {
      window.removeEventListener('popstate', pop)
      document.removeEventListener('click', click)
    }
  }, [])
  const path = loc.split('?')[0].replace(/\/+$/, '') || '/'
  const auth = [
    '/login',
    '/admin/login',
    '/register',
    '/forgot',
    '/reset',
    '/pending',
    '/auth/google/callback',
  ].includes(path)
  return (
    <Boundary
      key={
        auth
          ? loc
          : /^\/(app|pay)(\/|$)/.test(path)
            ? 'member'
            : path.startsWith('/admin')
              ? 'administrator'
              : loc
      }
    >
      <Suspense fallback={<Loading />}>
        {auth ? (
          <Auth path={path} />
        ) : /^\/(app|pay|admin)(\/|$)/.test(path) ? (
          <Guard path={path} role={path.startsWith('/admin') ? 'admin' : 'user'} />
        ) : (
          <Site path={path} />
        )}
      </Suspense>
    </Boundary>
  )
}
createRoot(document.getElementById('root')!).render(
  <Provider>
    <App />
  </Provider>,
)
