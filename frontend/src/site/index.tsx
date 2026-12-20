import { useEffect, useState } from 'react'
import {
  ArrowRight,
  ArrowUpRight,
  ChartNoAxesCombined,
  ChevronRight,
  Download,
  Globe2,
  Languages,
  Layers3,
  Laptop,
  Menu,
  Moon,
  Sun,
  X,
} from 'lucide-react'
import { useData, useUI } from '../core'
import Globe from './globe'
import { Notice, Page, type SiteContent } from './common'
import { Articles, Contact, Downloads, Policy, Updates } from './reading'
import Pricing from './pricing'
import { Status, StatusLink } from './status'
import './site.css'

function useLabels() {
  const { t } = useUI()
  return {
    '/': t('首页', 'Home', '首頁'),
    '/pricing': t('套餐价格', 'Pricing', '方案價格'),
    '/downloads': t('客户端下载', 'Downloads', '用戶端下載'),
    '/help': t('帮助中心', 'Help', '說明中心'),
    '/announcements': t('公告', 'Updates', '公告'),
    '/status': t('服务状态', 'Status', '服務狀態'),
    '/contact': t('联系我们', 'Contact', '聯絡我們'),
    '/terms': t('服务条款', 'Terms of service', '服務條款'),
    '/privacy': t('隐私政策', 'Privacy policy', '隱私權政策'),
    '/refund': t('退款政策', 'Refund policy', '退款政策'),
  }
}

type Labels = ReturnType<typeof useLabels>
const topLinks = ['/', '/pricing', '/downloads', '/help', '/announcements', '/status'] as const

function Brand({ name }: { name: string }) {
  return (
    <a href="/" className="st-brand">
      <img src="/mark.svg" width={36} height={36} alt="" />
      <span>{name}</span>
    </a>
  )
}

function Header({ name, path }: { name: string; path: string }) {
  const { t, locale, setLocale, theme, toggleTheme } = useUI()
  const nav = useLabels()
  const [open, setOpen] = useState(false)
  const mode =
    theme === 'dark'
      ? t('切换到浅色', 'Light mode', '切換至淺色')
      : t('切换到深色', 'Dark mode', '切換至深色')
  useEffect(() => {
    if (!open) return
    const esc = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpen(false)
    }
    window.addEventListener('keydown', esc)
    return () => window.removeEventListener('keydown', esc)
  }, [open])
  return (
    <header className="st-header">
      <div className="st-inner st-bar">
        <Brand name={name} />
        <nav
          id="st-nav"
          className={open ? 'st-nav is-open' : 'st-nav'}
          aria-label={t('主导航', 'Main navigation', '主導覽')}
        >
          {topLinks.map((url) => (
            <a
              key={url}
              href={url}
              aria-current={
                url === path || (url !== '/' && path.startsWith(url + '/')) ? 'page' : undefined
              }
              onClick={() => setOpen(false)}
            >
              {nav[url]}
            </a>
          ))}
          <a className="st-mobile-link" href="/contact">
            {nav['/contact']}
          </a>
          <a className="st-mobile-link" href="/register">
            {t('注册', 'Sign up', '註冊')}
          </a>
        </nav>
        <div className="st-controls">
          <label className="st-icon">
            <Languages size={19} />
            <select
              aria-label={t('选择语言', 'Select language', '選擇語言')}
              value={locale}
              onChange={(e) => setLocale(e.target.value as typeof locale)}
            >
              <option value="zh-CN">简体中文</option>
              <option value="zh-TW">繁體中文</option>
              <option value="en">English</option>
            </select>
          </label>
          <button type="button" className="st-icon" aria-label={mode} title={mode} onClick={toggleTheme}>
            {theme === 'dark' ? <Sun size={19} /> : <Moon size={18} />}
          </button>
          <span className="st-divider" />
          <a href="/login" className="st-signin">
            {t('登录', 'Log in', '登入')}
          </a>
          <a href="/register" className="st-btn st-primary st-register">
            {t('立即注册', 'Sign up', '立即註冊')}
            <ArrowUpRight size={16} />
          </a>
          <button
            type="button"
            className="st-icon st-menu"
            aria-expanded={open}
            aria-controls="st-nav"
            aria-label={t('菜单', 'Menu', '選單')}
            onClick={() => setOpen(!open)}
          >
            {open ? <X /> : <Menu />}
          </button>
        </div>
      </div>
    </header>
  )
}

function Footer({ name }: { name: string }) {
  const { t } = useUI()
  const nav = useLabels()
  const groups: [string, (keyof Labels)[]][] = [
    [t('产品', 'Product', '產品'), ['/pricing', '/downloads', '/status']],
    [t('支持', 'Support', '支援'), ['/help', '/announcements', '/contact']],
    [t('政策', 'Policies', '政策'), ['/terms', '/privacy', '/refund']],
  ]
  return (
    <footer className="st-footer">
      <div className="st-inner">
        <div className="st-footer-links">
          <div>
            <Brand name={name} />
            <p>
              © {new Date().getFullYear()} {name}
            </p>
          </div>
          {groups.map(([label, links]) => (
            <div key={label}>
              <strong>{label}</strong>
              {links.map((url) => (
                <a key={url} href={url}>
                  {nav[url]}
                </a>
              ))}
            </div>
          ))}
        </div>
      </div>
    </footer>
  )
}

function Home({ content }: { content?: SiteContent }) {
  const { t } = useUI()
  const features = [
    {
      icon: Layers3,
      title: t('多份订阅，独立管理', 'Separate subscriptions', '多份訂閱，獨立管理'),
      body: t(
        '为不同用途选择套餐，单独管理每份订阅的凭证、流量和有效期。',
        'Choose plans for different needs. Each subscription has its own credentials, quota and expiry date.',
        '為不同用途選擇方案，單獨管理每份訂閱的憑證、流量和有效期限。',
      ),
      href: '/pricing',
    },
    {
      icon: Laptop,
      title: t('跨设备使用', 'Manage your devices', '跨裝置使用'),
      body: t(
        '查看已绑定的设备和最近使用时间，随时撤销不再需要的授权。',
        'See linked devices and their last activity. Revoke access when a device is no longer in use.',
        '查看已綁定的裝置與最近使用時間，隨時撤銷不再需要的授權。',
      ),
      href: '/app/devices',
    },
    {
      icon: ChartNoAxesCombined,
      title: t('流量一目了然', 'Track data usage', '流量一目瞭然'),
      body: t(
        '按订阅查看用量趋势和剩余额度，了解流量都用在了哪里。',
        'Review usage trends and remaining data for each subscription.',
        '按訂閱查看用量趨勢與剩餘額度，了解流量都用在了哪裡。',
      ),
      href: '/app/traffic',
    },
  ]
  return (
    <>
      <div className="st-horizon">
        <section className="st-inner st-hero">
          <div className="st-intro">
            <StatusLink />
            <h1>
              {t('你的网络，', 'Your network,', '你的網路，')}
              <br />
              <em>{t('尽在掌握。', 'your control.', '盡在掌握。')}</em>
            </h1>
            <p>
              {content?.description?.trim() ||
                t(
                  '用一个账户管理多份网络订阅。\n随时查看剩余流量，掌握设备授权情况。',
                  'Manage your network subscriptions, devices and data usage in one place, at work or on the go.',
                  '用一個帳戶管理多份網路訂閱。\n隨時查看剩餘流量，掌握裝置授權狀況。',
                )}
            </p>
            <div className="st-actions">
              <a className="st-btn st-primary" href="/pricing">
                {t('查看套餐', 'Explore plans', '查看方案')}
                <ArrowRight size={19} />
              </a>
              <a className="st-btn st-secondary" href="/downloads">
                <Download size={18} />
                {t('下载客户端', 'Downloads', '下載用戶端')}
              </a>
            </div>
          </div>
          <Globe />
        </section>
      </div>
      <div className="st-inner">
        <section className="st-features" aria-label={t('产品功能', 'Product features', '產品功能')}>
          {features.map(({ icon: Icon, title, body, href }) => (
            <a key={href} className="st-feature" href={href}>
              <span className="st-iconbox">
                <Icon size={25} />
              </span>
              <h2>
                {title} <ChevronRight size={18} />
              </h2>
              <p>{body}</p>
            </a>
          ))}
        </section>
        <section className="st-guide">
          <Globe2 size={42} />
          <div>
            <h2>{t('第一次使用？', 'New here?', '第一次使用嗎？')}</h2>
            <p>
              {t(
                '从选择套餐到管理设备，查看分步指南。',
                'Find step-by-step help, from choosing a plan to managing devices.',
                '從選擇方案到管理裝置，查看逐步指南。',
              )}
            </p>
          </div>
          <a className="st-btn st-secondary" href="/help">
            {t('前往帮助中心', 'Visit help center', '前往說明中心')}
            <ArrowRight size={17} />
          </a>
        </section>
      </div>
    </>
  )
}

export default function Site({ path }: { path: string }) {
  const { t } = useUI()
  const site = useData<SiteContent>('/site')
  const name = site.data?.name?.trim() || 'DTROS'
  const labels = useLabels()
  const base = ('/' + path.split('/')[1]) as keyof Labels
  const title = labels[base] || '404'
  useEffect(() => {
    document.title =
      path === '/'
        ? name + ' · ' + t('网络订阅服务', 'Network subscriptions', '網路訂閱服務')
        : title + ' · ' + name
  }, [path, title, name, t])
  const children = () => {
    switch (path) {
      case '/':
        return <Home content={site.data} />
      case '/pricing':
        return <Pricing />
      case '/status':
        return <Status />
      case '/downloads':
        return <Downloads site={site} />
      case '/contact':
        return <Contact site={site} />
      case '/terms':
      case '/privacy':
      case '/refund':
        return (
          <Policy title={title} kind={path.slice(1) as 'terms' | 'privacy' | 'refund'} site={site} />
        )
      default:
        if (/^\/help(?:\/[^/]+)?$/.test(path)) return <Articles site={site} id={path.split('/')[2]} />
        if (/^\/announcements(?:\/[^/]+)?$/.test(path)) return <Updates id={path.split('/')[2]} />
        return (
          <Page title="404">
            <Notice>
              <a href="/" className="st-link">
                {t('返回首页', 'Back home', '返回首頁')}
              </a>
            </Notice>
          </Page>
        )
    }
  }
  return (
    <div className="st-site">
      <a className="st-skip" href="#st-main">
        {t('跳到正文', 'Skip to content', '跳至主要內容')}
      </a>
      <Header key={'header' + path} name={name} path={path} />
      <main id="st-main" key={path}>
        {children()}
      </main>
      <Footer name={name} />
    </div>
  )
}
