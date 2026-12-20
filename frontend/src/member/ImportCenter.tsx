import {
  ArrowRight,
  BookOpen,
  Download,
  Headphones,
  MonitorSmartphone,
  Network,
  ShoppingBag,
  Import as ImportIcon,
} from 'lucide-react'
import { bytes, date, go, useData, useUI } from '../core'
import { useSubscriptionImport } from './ImportPanel'
import { Badge, Header, label, State, useAction, useSubs } from './shared'
import type { Sub } from './logic'
import './setup.css'

export function StartHere() {
  const { t } = useUI()
  const steps = [
    {
      icon: ShoppingBag,
      title: t('选择套餐', 'Choose a plan'),
      text: t('对比流量、周期和设备数量。', 'Compare data, duration and device limits.'),
      url: '/app/shop',
    },
    {
      icon: Download,
      title: t('安装客户端', 'Get a client'),
      text: t('按设备系统选择合适的版本。', 'Find a version for your device.'),
      url: '/downloads',
    },
    {
      icon: ImportIcon,
      title: t('导入订阅', 'Import subscription', '匯入訂閱'),
      text: t('查看指南，开通后即可导入。', 'Read the guide and import once active.'),
      url: '/help',
    },
  ]
  return (
    <section className="card m-hero m-start">
      <h2>{t('开始使用', 'Get started')}</h2>
      <ol>
        {steps.map(({ icon: Icon, title, text, url }, i) => (
          <li key={url}>
            <a href={url}>
              <span className="m-between">
                <Icon size={22} />
                <span aria-hidden="true">0{i + 1}</span>
              </span>
              <strong>
                {title} <ArrowRight size={15} />
              </strong>
              <small>{text}</small>
            </a>
          </li>
        ))}
      </ol>
    </section>
  )
}

function ActiveImport({ sub, reload }: { sub: Sub; reload: () => void }) {
  const { t } = useUI()
  const task = useAction()
  const { panel } = useSubscriptionImport(sub, task, reload, true)
  return (
    <>
      {sub.remaining_bytes === '0' && (
        <div className="card m-between">
          <span>
            {t(
              '本期流量已用完，请查看流量包或套餐重置规则。',
              'No data left this period. Wait for a reset if available, or add data.',
            )}
          </span>
          <a className="btn" href={'/app/shop?pack=1&sub=' + sub.id}>
            {t('购买流量包', 'Add data')}
          </a>
        </div>
      )}
      {task.alert}
      {panel}
      <section className="card m-stack m-setup-help">
        <h2>{t('导入帮助', 'Import help')}</h2>
        <details>
          <summary>{t('点击后客户端没有打开怎么办？', 'What if the app does not open?')}</summary>
          <p>
            {t(
              '先安装客户端，允许浏览器打开应用。仍无响应时，选择匹配的订阅格式，复制地址并在客户端中添加远程订阅。',
              'Install the client and allow your browser to open it. If nothing happens, select the matching format, copy the URL and add it as a remote subscription in the client.',
            )}
          </p>
          <a className="m-line" href="/downloads">
            <Download size={16} />
            {t('客户端下载', 'Client downloads')}
          </a>
        </details>
        <details>
          <summary>{t('如何在另一台设备上使用？', 'How do I set up another device?')}</summary>
          <p>
            {t(
              '请在新设备上登录面板并打开导入页，生成该设备自己的地址。首次拉取订阅后会占用一个设备名额。',
              'Sign in on the other device and open this page for its own URL. The first download uses a device slot.',
            )}
          </p>
          <a className="m-line" href={'/app/devices?sub=' + sub.id}>
            <MonitorSmartphone size={16} />
            {t('查看授权设备', 'View authorized devices')}
          </a>
        </details>
        <details>
          <summary>{t('为什么没有可用节点？', 'Why are no nodes available?')}</summary>
          <p>
            {t(
              '检查套餐内的节点是否在线。当前导入仅支持已明确配置为 Trojan TLS 的节点。重置凭证后请在客户端重新导入。',
              'Check whether nodes in your plan are online. Import currently supports only explicitly configured Trojan TLS nodes. After rotating your key, import the new URL again.',
            )}
          </p>
          <a className="m-line" href={'/app/nodes?sub=' + sub.id}>
            <Network size={16} />
            {t('查看节点状态', 'Check node status')}
          </a>
        </details>
      </section>
    </>
  )
}

function Inactive({ sub }: { sub: Sub }) {
  const { t } = useUI()
  const renew = sub.state === 'expired' && sub.renewable
  const paused = sub.state === 'paused'
  const pending = sub.state === 'pending'
  const href = paused || renew ? '/app/subscriptions/' + sub.id : pending ? '/app/orders' : '/app/shop'
  return (
    <section className="card m-between">
      <p>
        {paused
          ? t('订阅已暂停，恢复后可继续导入。', 'Resume this subscription before importing.')
          : renew
            ? t('订阅已过期，续费后可重新导入。', 'Renew this expired subscription before importing.')
            : pending
              ? t(
                  '正在等待订阅生效，请查看订单进度。',
                  'Waiting for activation. Check your order for updates.',
                )
              : t(
                  '此订阅已失效。请选择其他有效订阅或购买新套餐。',
                  'This subscription is no longer valid. Choose an active subscription or a new plan.',
                )}
      </p>
      <a href={href} className="btn primary">
        {paused
          ? t('前往恢复', 'Manage subscription')
          : renew
            ? t('前往续费', 'Renew')
            : pending
              ? t('我的订单', 'My orders')
              : t('选购套餐', 'Browse plans')}
        <ArrowRight size={15} />
      </a>
    </section>
  )
}

export function ImportCenter() {
  const { t } = useUI()
  const subscriptions = useSubs()
  const requested = new URLSearchParams(location.search).get('sub')?.toLowerCase()
  const valid = requested && /^[\da-f]{8}-(?:[\da-f]{4}-){3}[\da-f]{12}$/i.test(requested)
  const selected = requested
    ? valid
      ? requested
      : undefined
    : (subscriptions.rows.find((s) => s.state === 'active') ?? subscriptions.rows[0])?.id
  const detail = useData<Sub>(selected ? '/subscriptions/' + selected : null)
  const sub = detail.data
  const choices =
    sub && !subscriptions.rows.some((s) => s.id === sub.id)
      ? [sub, ...subscriptions.rows]
      : subscriptions.rows
  return (
    <>
      <Header
        title={t('导入订阅', 'Import subscription', '匯入訂閱')}
        caption={t(
          '每台设备请单独导入，订阅地址仅供本人使用。',
          'Import separately on each device. Keep your URL private.',
        )}
      >
        <a href="/downloads" className="btn">
          <Download size={16} />
          {t('客户端下载', 'Downloads')}
        </a>
        <a href="/app/tickets/new" className="btn">
          <Headphones size={16} />
          {t('联系客服', 'Get support')}
        </a>
      </Header>
      <State q={subscriptions}>
        {requested && !valid ? (
          <div role="alert" className="card">
            {t('订阅编号无效。', 'Invalid subscription ID.')}{' '}
            <a href="/app/import">{t('重新选择', 'Choose again')}</a>
          </div>
        ) : !selected ? (
          <StartHere />
        ) : (
          <>
            <section className="card m-setup-sub">
              <div className="actions">
                <select
                  value={selected}
                  aria-label={t('切换订阅', 'Choose a subscription')}
                  onChange={(e) => go('/app/import?sub=' + encodeURIComponent(e.target.value))}
                >
                  {!choices.some((s) => s.id === selected) && (
                    <option disabled value={selected}>
                      {t('指定订阅', 'Selected subscription')}
                    </option>
                  )}
                  {choices.map((s) => (
                    <option key={s.id} value={s.id}>
                      {s.name} · {s.id.slice(-6)} ·{' '}
                      {label(t, sub && s.id === sub.id ? sub.state : s.state)}
                    </option>
                  ))}
                </select>
                {subscriptions.pager}
              </div>
              {sub && (
                <div className="m-between">
                  <div className="m-line">
                    <Badge state={sub.state} />
                    <span>
                      {t('剩余', 'Remaining')} <b>{bytes(sub.remaining_bytes)}</b>
                    </span>
                    <span>
                      {sub.expires_at
                        ? t('到期 ', 'Expires ') + date(sub.expires_at)
                        : t('不限时', 'No expiry')}
                    </span>
                  </div>
                  <a className="m-line" href={'/app/subscriptions/' + sub.id}>
                    {t('管理订阅', 'Manage subscription')} <ArrowRight size={15} />
                  </a>
                </div>
              )}
            </section>
            <State q={detail}>
              {sub &&
                (sub.state === 'active' ? (
                  <ActiveImport key={sub.id} sub={sub} reload={detail.reload} />
                ) : (
                  <Inactive sub={sub} />
                ))}
            </State>
            {detail.error && (
              <a href="/app/subscriptions">{t('从我的订阅重新选择', 'Choose from my subscriptions')}</a>
            )}
          </>
        )}
      </State>
      <a className="m-line" href="/help">
        <BookOpen size={17} />
        {t('查看帮助中心', 'Visit the help center')}
      </a>
    </>
  )
}
