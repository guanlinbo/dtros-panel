import { useState } from 'react'
import { ArrowRight, WalletCards, RefreshCw } from 'lucide-react'
import { useUI, useData, api, go, date, money, bytes, rate } from '../core'
import { Badge, Header, label, State, Table, useAction, usePages, useSubs } from './shared'
import { RedeemForm } from './Redeem'
import { minor, period, type Data, type Order, type Plan, type Schema, type Sub } from './logic'

function PlanFacts({ p }: { p: Plan }) {
  const { t } = useUI()
  return (
    <dl className="m-list">
      <dt>{t('流量额度', 'Data', '流量額度')}</dt>
      <dd>{bytes(p.quota_bytes)}</dd>
      {p.period !== 'pack' && (
        <>
          <dt>{t('设备上限', 'Device limit', '裝置上限')}</dt>
          <dd>{p.device_limit}</dd>
          <dt>{t('速率', 'Speed')}</dt>
          <dd>{p.rate_bps === '0' ? t('不限', 'Unlimited') : rate(p.rate_bps)}</dd>
          <dt>{t('流量重置', 'Reset')}</dt>
          <dd>
            {p.reset_rule === 'none'
              ? t('不重置', 'Never')
              : p.reset_rule === 'anniversary'
                ? t('每月起订日', 'Monthly anniversary', '每月起訂日')
                : t('每月 1 日', 'First of month')}
          </dd>
          <dt>{t('续费', 'Renewal', '續費')}</dt>
          <dd>{p.renewable ? t('支持', 'Available') : t('不支持', 'Unavailable')}</dd>
        </>
      )}
      {p.stock !== null && (
        <>
          <dt>{t('剩余库存', 'Stock', '剩餘庫存')}</dt>
          <dd>{p.stock}</dd>
        </>
      )}
    </dl>
  )
}

export function Shop({ id }: { id?: string }) {
  const { t } = useUI()
  const plans = usePages<Plan>('/plans', (x) => x.plan_id)
  const params = new URLSearchParams(location.search)
  const selected = id || params.get('plan')
  const target = plans.rows.find((x) => x.version_id === selected)
  const [filter, setFilter] = useState(params.get('pack') ? 'pack' : '')
  const [search, setSearch] = useState('')
  const [compare, setCompare] = useState<string[]>([])
  const [only, setOnly] = useState(false)
  const source = /^[a-f0-9-]{36}$/i.test(params.get('sub') ?? '') ? params.get('sub') : null
  const items = plans.rows.filter((x) =>
    only
      ? compare.includes(x.version_id)
      : (!filter || filter === x.period_count + x.period || filter === x.period) &&
        x.name.toLowerCase().includes(search.trim().toLowerCase()),
  )
  const options = new Map(
    plans.rows.map((x) => [x.period === 'pack' ? 'pack' : x.period_count + x.period, period(t, x)]),
  )
  return (
    <>
      <Header
        title={
          selected
            ? t('确认购买', 'Review purchase', '確認購買')
            : t('套餐商店', 'Plan store', '方案商店')
        }
        caption={
          source
            ? t(
                '正在为已有订阅选择变更或流量包',
                'Select a change or pack for your subscription',
                '正在為現有訂閱選擇變更或流量包',
              )
            : undefined
        }
      >
        {selected ? (
          <a className="btn" href={'/app/shop' + (source ? '?sub=' + source : '')}>
            {t('返回套餐', 'All plans', '返回方案')}
          </a>
        ) : (
          <a className="btn" href="/app/subscriptions">
            {t('我的订阅', 'Subscriptions', '我的訂閱')}
          </a>
        )}
      </Header>
      <State q={plans}>
        {selected ? (
          target ? (
            <Buy key={target.version_id} plan={target} source={source} />
          ) : (
            <section className="card">
              <p>
                {t(
                  '当前列表未找到该套餐。可继续加载或返回选择在售版本。',
                  'Plan not in the loaded list. Load more or select a listed version.',
                  '目前清單未找到方案，可繼續載入或返回選擇在售版本。',
                )}
              </p>
            </section>
          )
        ) : (
          <>
            <section className="m-between">
              <div className="actions">
                <input
                  type="search"
                  aria-label={t('套餐搜索', 'Plan search', '方案搜尋')}
                  placeholder={t('搜索套餐', 'Search plans', '搜尋方案')}
                  value={search}
                  disabled={only}
                  onChange={(e) => setSearch(e.target.value)}
                />
                <select
                  aria-label={t('购买周期', 'Term', '購買週期')}
                  value={filter}
                  disabled={only}
                  onChange={(e) => setFilter(e.target.value)}
                >
                  <option value="">{t('全部周期', 'All terms', '全部週期')}</option>
                  {[...options].map(([v, text]) => (
                    <option value={v} key={v}>
                      {text}
                    </option>
                  ))}
                </select>
              </div>
              <button disabled={compare.length < 2 && !only} onClick={() => setOnly(!only)}>
                {only ? t('显示全部', 'Show all', '顯示全部') : t('对比所选', 'Compare', '比較所選')} (
                {compare.length})
              </button>
            </section>
            <div className="m-cards">
              {items.map((p) => (
                <section className="card m-plan" key={p.version_id}>
                  <div className="m-between">
                    <h2>{p.name}</h2>
                    <span className="badge">{period(t, p)}</span>
                  </div>
                  <b className="m-amount">{money(p.price, p.currency)}</b>
                  {p.description && <p className="muted">{p.description}</p>}
                  <PlanFacts p={p} />
                  <div className="m-between">
                    <label className="m-check">
                      <input
                        type="checkbox"
                        checked={compare.includes(p.version_id)}
                        onChange={(e) => {
                          const a = e.target.checked
                            ? [...compare, p.version_id]
                            : compare.filter((x) => x !== p.version_id)
                          setCompare(a)
                          if (a.length < 2) setOnly(false)
                        }}
                      />
                      {t('对比', 'Compare', '比較')}
                    </label>
                    {p.stock === 0 ? (
                      <Badge state="sold_out" />
                    ) : (
                      <a
                        className="btn primary"
                        href={'/app/shop/' + p.version_id + (source ? '?sub=' + source : '')}
                      >
                        {t('选择', 'Select', '選擇')} <ArrowRight size={15} />
                      </a>
                    )}
                  </div>
                </section>
              ))}
            </div>
            {!items.length && (
              <p className="empty">
                {t('暂无符合条件的套餐', 'No matching plans', '暫無符合條件的方案')}
              </p>
            )}
          </>
        )}
        {!target && plans.pager}
      </State>
    </>
  )
}

function Buy({ plan: p, source }: { plan: Plan; source: string | null }) {
  const { t } = useUI(),
    task = useAction(),
    subs = useSubs()
  const [kind, setKind] = useState<Schema['OrderRequest']['kind']>(
    p.period === 'pack' ? 'pack' : source && p.period !== 'trial' ? 'upgrade' : 'purchase',
  )
  const [id, setId] = useState(source || '')
  const [coupon, setCoupon] = useState('')
  const trial = p.period === 'trial'
  const applicable = subs.rows.filter(
    (s) => s.state === 'active' && (kind !== 'upgrade' || s.upgradable),
  )
  const selected = applicable.find((x) => x.id === id)
  const disabled = p.stock === 0 || task.busy || (kind !== 'purchase' && !selected)
  return (
    <div className="grid two">
      <section className="card m-stack">
        <div className="m-between">
          <h2>{p.name}</h2>
          <span className="badge">{period(t, p)}</span>
        </div>
        <p>{p.description}</p>
        <PlanFacts p={p} />
      </section>
      <form
        className="card m-stack"
        onSubmit={(e) => {
          e.preventDefault()
          if (disabled) return
          void task.run(
            async () => {
              if (trial) {
                const result = await api<Data<'CreatedResult'>>('/subscriptions/trial', {
                  body: { version_id: p.version_id },
                })
                go('/app/subscriptions/' + result.id)
                return
              }
              const body: Schema['OrderRequest'] = {
                kind,
                version_id: p.version_id,
                ...(kind === 'purchase' ? {} : { subscription_id: id }),
                ...(coupon.trim() ? { coupon: coupon.trim() } : {}),
              }
              const result = await task.send<Data<'IntentResult'>>('/orders', body)
              go('/pay/' + result.id)
            },
            trial
              ? t(
                  '确认领取试用？同一套餐仅限一次。',
                  'Claim this one-time trial?',
                  '確認領取一次性試用？',
                )
              : t(
                  '确认提交订单？付款前可核对折扣。',
                  'Create order? Check the discount before payment.',
                  '確認送出訂單？付款前可核對折扣。',
                ),
          )
        }}
      >
        <h2>{t('订单信息', 'Order details', '訂單資訊')}</h2>
        {!trial && p.period !== 'pack' && (
          <label>
            {t('购买类型', 'Order type', '購買類型')}
            <select value={kind} onChange={(e) => setKind(e.target.value as typeof kind)}>
              {['purchase', 'upgrade', 'downgrade'].map((k) => (
                <option key={k} value={k}>
                  {label(t, k)}
                </option>
              ))}
            </select>
          </label>
        )}
        {kind !== 'purchase' && (
          <>
            <State q={subs}>
              <label>
                {t('选择订阅', 'Subscription', '選擇訂閱')}
                <select value={selected?.id ?? ''} required onChange={(e) => setId(e.target.value)}>
                  <option value="">{t('请选择', 'Choose', '請選擇')}</option>
                  {applicable.map((s) => (
                    <option key={s.id} value={s.id}>
                      {s.name} · {s.id.slice(-6)}
                    </option>
                  ))}
                </select>
              </label>
              {!applicable.length && (
                <p>
                  {t(
                    '需要符合条件的有效订阅。',
                    'An eligible active subscription is required.',
                    '需要符合條件的有效訂閱。',
                  )}
                </p>
              )}
              {subs.pager}
            </State>
            <p className="muted">
              {kind === 'pack'
                ? t(
                    '仅增加本周期流量，下期不结转。',
                    'Extra data expires at reset.',
                    '僅增加本期流量，下期不結轉。',
                  )
                : t(
                    '换档按新套餐全价重新起算，不抵扣剩余时间。服务端校验等级及设备上限。',
                    'Full new term price. No unused-time credit. The server checks tier and devices.',
                    '換檔按新方案全價重新起算，不抵扣剩餘時間。伺服器校驗等級及裝置上限。',
                  )}
            </p>
          </>
        )}
        {!trial && <Coupon value={coupon} set={setCoupon} />}
        <div className="m-between">
          <span>{t('原价', 'List price', '原價')}</span>
          <b className="m-amount">{money(p.price, p.currency)}</b>
        </div>
        {task.alert}
        <button className="primary" disabled={disabled}>
          {trial ? t('领取试用', 'Claim trial', '領取試用') : t('确认下单', 'Create order', '確認下單')}
        </button>
      </form>
    </div>
  )
}

function Coupon({ value, set }: { value: string; set: (v: string) => void }) {
  const { t } = useUI()
  return (
    <label>
      {t('优惠券（可选）', 'Coupon (optional)', '優惠券（可選）')}
      <input
        value={value}
        maxLength={32}
        pattern="[a-zA-Z0-9_\-]{4,32}"
        onChange={(e) => set(e.target.value)}
        placeholder={t('提交订单后核对优惠', 'Verify discount after ordering', '送出訂單後核對優惠')}
      />
    </label>
  )
}
export function Renew({ s }: { s: Sub }) {
  const { t } = useUI(),
    task = useAction()
  const [coupon, setCoupon] = useState('')
  return (
    <form
      className="m-stack"
      onSubmit={(e) => {
        e.preventDefault()
        void task.run(
          async () => {
            const result = await task.send<Data<'IntentResult'>>('/orders', {
              kind: 'renew',
              subscription_id: s.id,
              version_id: s.version_id,
              ...(coupon ? { coupon } : {}),
            })
            go('/pay/' + result.id)
          },
          t(
            '按原版本创建续费订单？付款前请核对金额。',
            'Create a renewal order at the original terms? Verify price before payment.',
            '按原版本建立續費訂單？付款前請核對金額。',
          ),
        )
      }}
    >
      <Coupon value={coupon} set={setCoupon} />
      <button disabled={task.busy} className="primary">
        {t('创建续费订单', 'Create renewal order', '建立續費訂單')}
      </button>
      {task.alert}
    </form>
  )
}

export function Orders() {
  const { t } = useUI()
  const q = usePages<Order>('/orders', (x) => x.id)
  const [state, setState] = useState('')
  const rows = q.rows.filter((o) => !state || state === o.state)
  return (
    <>
      <Header title={t('我的订单', 'Orders', '我的訂單')}>
        <button onClick={q.reload} disabled={q.loading}>
          <RefreshCw />
          {t('刷新', 'Refresh', '重新整理')}
        </button>
        <a href="/app/shop" className="btn primary">
          {t('购买套餐', 'Buy a plan', '購買方案')}
        </a>
      </Header>
      <section className="card m-stack">
        <div className="m-between">
          <h2>{t('订单记录', 'Order history', '訂單紀錄')}</h2>
          <select
            value={state}
            aria-label={t('状态', 'Status', '狀態')}
            onChange={(e) => setState(e.target.value)}
          >
            <option value="">{t('全部状态', 'All states', '所有狀態')}</option>
            {[...new Set(q.rows.map((o) => o.state))].map((s) => (
              <option value={s} key={s}>
                {label(t, s)}
              </option>
            ))}
          </select>
        </div>
        <State q={q}>
          <Table
            exportName="orders"
            head={[
              t('订单号', 'Order', '訂單號'),
              t('类型', 'Type', '類型'),
              t('金额', 'Amount', '金額'),
              t('状态', 'Status', '狀態'),
              t('创建时间', 'Created', '建立時間'),
            ]}
            rows={rows.map((o) => ({
              id: o.id,
              cells: [
                <div className="m-order-link">
                  <a href={'/app/orders/' + o.id}>{o.number}</a>
                  {o.state === 'pending' && Date.parse(o.expires_at) > Date.now() && (
                    <a href={'/pay/' + o.id}>
                      <small>{t('继续支付', 'Continue to payment')} →</small>
                    </a>
                  )}
                </div>,
                label(t, o.kind),
                money(o.amount, o.currency),
                <Badge state={o.state} />,
                date(o.created_at),
              ],
              text: [
                o.number,
                label(t, o.kind),
                o.currency + ' ' + o.amount,
                label(t, o.state),
                o.created_at,
              ],
            }))}
          />
          {q.pager}
        </State>
      </section>
    </>
  )
}

export { Cashier } from './checkout'

export function Wallet() {
  const { t } = useUI(),
    task = useAction()
  const wallet = useData<Data<'WalletResult'>>('/wallet')
  const q = usePages<Data<'WalletEntriesResult'>[number]>('/wallet/entries', (x) => x.id)
  const channels = useData<Data<'OpenChannelsResult'>>('/payment-channels')
  const [currency, setCurrency] = useState('USD'),
    [amount, setAmount] = useState(''),
    [kind, setKind] = useState('')
  const value = minor(amount, currency)
  const reasons: Record<string, string> = {
    payment: t('渠道入账', 'Payment received'),
    order: t('消费', 'Order charge'),
    refund: t('退款', 'Refund'),
    transfer: t('佣金转入', 'Commission transfer'),
    redeem: t('兑换码', 'Redeem code'),
    traffic_reset: t('重置流量', 'Traffic reset'),
  }
  function describe(reason: string) {
    const [name, detail] = reason.split(':')
    return name === 'order' && detail
      ? reasons.order + ' · ' + label(t, detail)
      : (reasons[name] ?? reason)
  }
  return (
    <>
      <Header title={t('我的钱包', 'Wallet', '我的錢包')}>
        <button
          onClick={() => {
            wallet.reload()
            q.reload()
            channels.reload()
          }}
          disabled={q.loading || wallet.loading || channels.loading}
        >
          <RefreshCw />
          {t('刷新', 'Refresh', '重新整理')}
        </button>
      </Header>
      <div className="grid two">
        <section className="card m-hero m-stack">
          <WalletCards />
          <h2>{t('可用余额', 'Available balance', '可用餘額')}</h2>
          <State q={wallet} empty={wallet.data?.length === 0}>
            {wallet.data?.map((b) => (
              <div key={b.currency} className="m-between">
                <span>{b.currency}</span>
                <b className="m-amount">{money(b.available, b.currency)}</b>
              </div>
            ))}
          </State>
          <a href="/app/affiliate">
            {t('查看可用与冻结佣金', 'Available and frozen commissions', '查看可用與凍結佣金')} →
          </a>
        </section>
        <RedeemForm
          done={() => {
            wallet.reload()
            q.reload()
          }}
        />
        <form
          className="card m-stack"
          onSubmit={(e) => {
            e.preventDefault()
            if (!value || BigInt(value) > 1000000000n || !channels.data?.length) return
            void task.run(
              async () => {
                const r = await task.send<Data<'IntentResult'>>('/wallet/deposits', {
                  currency,
                  amount: value,
                })
                go('/pay/' + r.id)
              },
              t('确认创建充值订单 ', 'Create a top-up order for ', '確認建立儲值訂單 ') +
                money(value, currency) +
                '?',
            )
          }}
        >
          <h2>{t('余额充值', 'Top up', '餘額儲值')}</h2>
          <State q={channels}>
            {channels.data?.length ? (
              <>
                <div className="grid two">
                  <label>
                    {t('币种', 'Currency', '幣別')}
                    <input
                      pattern="[A-Z]{3}"
                      required
                      maxLength={3}
                      value={currency}
                      onChange={(e) => setCurrency(e.target.value.toUpperCase())}
                    />
                  </label>
                  <label>
                    {t('金额', 'Amount', '金額')}
                    <input
                      value={amount}
                      required
                      inputMode="decimal"
                      maxLength={22}
                      onChange={(e) => setAmount(e.target.value)}
                    />
                  </label>
                </div>
                {amount && (!value || BigInt(value) > 1000000000n) && (
                  <p className="error" role="alert">
                    {!/^[A-Z]{3}$/.test(currency)
                      ? t('请输入三位字母币种代码。', 'Enter a three-letter currency code.')
                      : !value
                        ? t(
                            '请输入正数，注意币种支持的小数位数。',
                            'Enter a positive amount with the correct currency precision.',
                          )
                        : t('单笔充值上限为 ', 'Maximum top-up per order is ') +
                          money('1000000000', currency)}
                  </p>
                )}
                <p className="muted">
                  {t(
                    '仅提供开发测试渠道，不会真实收款。',
                    'Test channels only. No real charges.',
                    '僅提供開發測試渠道，不會真實收款。',
                  )}
                </p>
                <button
                  className="primary"
                  disabled={!value || BigInt(value) > 1000000000n || task.busy}
                >
                  {t('创建充值订单', 'Create deposit', '建立儲值訂單')}
                </button>
                {task.alert}
              </>
            ) : (
              <p>
                {t(
                  '未启用外部支付渠道，充值暂不可用。',
                  'Top-ups require an enabled payment channel.',
                  '未啟用外部付款渠道，暫時無法儲值。',
                )}
              </p>
            )}
          </State>
        </form>
      </div>
      <section className="card m-stack">
        <div className="m-between">
          <h2>{t('资金流水', 'Wallet history', '資金流水')}</h2>
          <select
            value={kind}
            aria-label={t('筛选', 'Filter', '篩選')}
            onChange={(e) => setKind(e.target.value)}
          >
            <option value="">{t('全部', 'All')}</option>
            {Object.keys(reasons).map((k) => (
              <option key={k} value={k}>
                {reasons[k]}
              </option>
            ))}
          </select>
        </div>
        <State q={q}>
          <Table
            exportName="wallet"
            head={[
              t('时间', 'Date', '時間'),
              t('原因', 'Reason'),
              t('变动金额', 'Amount', '變動金額'),
              t('订单', 'Order', '訂單'),
            ]}
            rows={q.rows
              .filter((r) => !kind || r.reason.startsWith(kind))
              .map((r) => ({
                id: r.id,
                cells: [
                  date(r.created_at),
                  describe(r.reason),
                  <strong className={BigInt(r.amount) > 0n ? 'm-wallet-in' : ''}>
                    {BigInt(r.amount) > 0n ? '+ ' : ''}
                    {money(r.amount, r.currency)}
                  </strong>,
                  r.order_id ? <a href={'/app/orders/' + r.order_id}>{r.order_id.slice(-8)}</a> : '—',
                ],
                text: [r.created_at, describe(r.reason), r.currency + ' ' + r.amount, r.order_id ?? ''],
              }))}
          />
          {q.pager}
        </State>
      </section>
    </>
  )
}
