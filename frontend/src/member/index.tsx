import { useState } from 'react'
import {
  ArrowRight,
  CalendarDays,
  CircleHelp,
  Headphones,
  ShoppingBag,
  WalletCards,
  Network as Globe,
  MonitorSmartphone,
  CreditCard,
} from 'lucide-react'
import { useData, useUI, date, money } from '../core'
import { Cashier, Wallet, Orders, Shop } from './commerce'
import { Network, Subs, Chart } from './network'
import { Affiliate, Messages, Tickets } from './community'
import { Header, Quota, Badge, State, useSubs } from './shared'
import { dayInZone, totals, type Data, type Device, type Sub } from './logic'
import './member.css'
import { ImportCenter, StartHere } from './ImportCenter'
import { ImportLink } from './ImportPanel'

function Snapshot({ sub }: { sub: Sub }) {
  const { t, timezone } = useUI()
  const path = '/subscriptions/' + sub.id
  const usage = useData<Data<'UsageResult'>>(path + '/usage')
  const devices = useData<Device[]>(path + '/history?kind=devices')
  const days = sub.expires_at
    ? Math.max(0, Math.ceil((Date.parse(sub.expires_at) - Date.parse(sub.observed_at)) / 86400000))
    : null
  return (
    <>
      <section className="card m-hero m-stack">
        <div className="m-between">
          <h2>{sub.name}</h2>
          <Badge state={sub.state} />
        </div>
        <strong className="m-amount">
          {sub.state === 'revoked'
            ? t('订阅已撤销', 'Subscription revoked')
            : sub.state === 'expired'
              ? t('订阅已到期', 'Subscription expired')
              : sub.state === 'pending'
                ? t('等待生效', 'Awaiting activation')
                : days === null
                  ? t('不限时', 'No expiry')
                  : days + t(' 天剩余', ' days left')}
        </strong>
        {sub.expires_at && (
          <span className="m-line">
            <CalendarDays size={16} />
            {date(sub.expires_at)}
          </span>
        )}
        <Quota sub={sub} />
        <div className="actions">
          {sub.state === 'active' && sub.remaining_bytes !== '0' && <ImportLink hero id={sub.id} />}
          {sub.remaining_bytes === '0' && sub.state === 'active' && (
            <a className="btn" href={'/app/shop?pack=1&sub=' + sub.id}>
              {t('流量已耗尽，购买流量包', 'Out of data · Add more')}
            </a>
          )}
          <a
            className={sub.state === 'active' ? 'btn m-hero-secondary' : 'btn'}
            href={'/app/subscriptions/' + sub.id}
          >
            {sub.state === 'expired' && sub.renewable
              ? t('前往续费', 'Renew')
              : sub.state === 'paused'
                ? t('前往恢复', 'Resume subscription')
                : t('管理订阅', 'Manage subscription')}
            <ArrowRight size={15} />
          </a>
        </div>
      </section>
      <section className="card m-stack">
        <div className="m-between">
          <h2>{t('近期计费流量', 'Recent data usage')}</h2>
          <a href={'/app/traffic?sub=' + sub.id}>{t('全部明细', 'Details')} →</a>
        </div>
        <State q={usage}>
          <Chart rows={totals(usage.data ?? [], (x) => dayInZone(x.bucket, timezone)).slice(-14)} />
        </State>
        <div className="m-between">
          <State q={devices}>
            <a className="m-line" href={'/app/devices?sub=' + sub.id}>
              <MonitorSmartphone size={16} />
              {t('已授权设备', 'Authorized devices')} {devices.data?.filter((d) => !d.revoked_at).length}
              {devices.data?.length === 50 ? '+' : ''} / {sub.device_limit}
            </a>
          </State>
          <a className="m-line" href={'/app/nodes?sub=' + sub.id}>
            <Globe size={16} />
            {t('节点状态', 'Nodes')}
          </a>
        </div>
      </section>
    </>
  )
}

function Dashboard() {
  const { t } = useUI()
  const profile = useData<Data<'ProfileResult'>>('/user/profile')
  const subs = useSubs()
  const wallet = useData<Data<'WalletResult'>>('/wallet')
  const orders = useData<Data<'OrdersResult'>>('/orders')
  const tickets = useData<Data<'TicketsResult'>>('/tickets')
  const news = useData<Data<'AnnouncementsResult'>>('/announcements')
  const [id, setID] = useState('')
  const current =
    subs.rows.find((s) => s.id === id) ?? subs.rows.find((s) => s.state === 'active') ?? subs.rows[0]
  const pending = orders.data?.filter((x) => ['pending', 'paying'].includes(x.state)) ?? []
  const opened = tickets.data?.filter((x) => x.state !== 'closed') ?? []
  const short = profile.data?.display_name || profile.data?.email.slice(0, 1) + '•••'
  return (
    <>
      <Header
        title={profile.data ? t('你好，', 'Welcome, ') + short : t('账户概览', 'Overview')}
        caption={profile.data ? t('注册于 ', 'Joined ') + date(profile.data.created_at) : undefined}
      >
        <a className="btn" href="/app/tickets/new">
          <Headphones size={16} />
          {t('联系客服', 'Get support')}
        </a>
        <a className="btn primary" href="/app/shop">
          <ShoppingBag size={16} />
          {t('选购套餐', 'Browse plans')}
        </a>
      </Header>
      {profile.error && <State q={profile} />}
      <State q={subs}>
        {subs.rows.length > 1 && (
          <div className="actions">
            <select
              aria-label={t('当前订阅', 'Current subscription')}
              value={current?.id}
              onChange={(e) => setID(e.target.value)}
            >
              {subs.rows.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name} · {s.id.slice(-6)}
                </option>
              ))}
            </select>
            {subs.pager}
          </div>
        )}
        {current ? (
          <div className="grid two">
            <Snapshot key={current.id} sub={current} />
          </div>
        ) : (
          <StartHere />
        )}
      </State>
      <div className="grid three">
        <section className="card m-stack">
          <a className="m-between" href="/app/wallet">
            <span className="m-line">
              <WalletCards size={17} />
              {t('钱包余额', 'Wallet')}
            </span>
            <ArrowRight size={15} />
          </a>
          <State q={wallet} empty={wallet.data?.length === 0}>
            {wallet.data?.map((b) => (
              <b className="m-amount" key={b.currency}>
                {money(b.available, b.currency)}
              </b>
            ))}
          </State>
        </section>
        <section className="card m-stack">
          <a className="m-between" href="/app/orders">
            <span className="m-line">
              <CreditCard size={17} />
              {t('待支付订单', 'Awaiting payment')}
            </span>
            <ArrowRight size={15} />
          </a>
          <State q={orders}>
            <b className="m-amount">
              {pending.length}
              {orders.data?.length === 50 ? '*' : ''}
            </b>
            {pending.slice(0, 2).map((o) => (
              <a className="m-between" key={o.id} href={'/pay/' + o.id}>
                <small>{o.number.slice(-8)}</small>
                {money(o.amount, o.currency)}
              </a>
            ))}
            {orders.data?.length === 50 && (
              <small>* {t('仅统计最近 50 笔', 'Latest 50 orders only')}</small>
            )}
          </State>
        </section>
        <section className="card m-stack">
          <a className="m-between" href="/app/tickets">
            <span className="m-line">
              <CircleHelp size={17} />
              {t('未关闭工单', 'Open tickets')}
            </span>
            <ArrowRight size={15} />
          </a>
          <State q={tickets}>
            <b className="m-amount">
              {opened.length}
              {tickets.data?.length === 50 ? '*' : ''}
            </b>
            {opened.slice(0, 2).map((x) => (
              <a key={x.id} href={'/app/tickets/' + x.id}>
                {x.subject}
              </a>
            ))}
            {tickets.data?.length === 50 && (
              <small>* {t('仅统计最近 50 笔', 'Latest 50 tickets only')}</small>
            )}
          </State>
        </section>
      </div>
      <section className="card m-stack">
        <div className="m-between">
          <h2>{t('最新公告', 'Latest news')}</h2>
          <a href="/app/messages">{t('消息中心', 'Inbox')} →</a>
        </div>
        <State q={news} empty={news.data?.length === 0}>
          {news.data?.slice(0, 4).map((x) => (
            <details key={x.id}>
              <summary>
                {x.title} <small className="muted">{date(x.published_at)}</small>
              </summary>
              <p className="m-pre">{x.body}</p>
            </details>
          ))}
        </State>
      </section>
    </>
  )
}

function Page({ path }: { path: string }) {
  const { t } = useUI()
  const [, base, kind, id, extra] = path.replace(/\/$/, '').split('/')
  if (!extra) {
    const valid = (v?: string) => v && /^[\da-f]{8}-(?:[\da-f]{4}-){3}[\da-f]{12}$/i.test(v)
    if (base === 'pay' && !id && valid(kind)) return <Cashier id={kind} />
    if (base === 'app' && (!id || valid(id) || (kind === 'tickets' && id === 'new'))) {
      if (kind === 'subscriptions') return <Subs id={id} />
      if (kind === 'shop') return <Shop id={id} />
      if (kind === 'tickets') return <Tickets id={id} />
      if (kind === 'orders' && id) return <Cashier id={id} />
      if (!id) {
        if (!kind) return <Dashboard />
        if (kind === 'import') return <ImportCenter />
        if (['traffic', 'nodes', 'devices'].includes(kind)) return <Network mode={kind} />
        if (kind === 'orders') return <Orders />
        if (kind === 'wallet') return <Wallet />
        if (kind === 'messages') return <Messages />
        if (kind === 'affiliate') return <Affiliate />
      }
    }
  }
  return (
    <section className="card empty">
      404 · <a href="/app">{t('返回概览', 'Back to overview')}</a>
    </section>
  )
}

export default function Member({ path }: { path: string }) {
  return (
    <div className="page m-page" key={path + location.search}>
      <Page path={path} />
    </div>
  )
}
