import { useContext, useState } from 'react'
import {
  Users,
  Globe2,
  Activity,
  PackageOpen,
  Download,
  RefreshCw,
  ArrowUpRight,
  TriangleAlert,
} from 'lucide-react'
import { api, useUI, useData, bytes, money, date } from '../core'
import { dayInZone, shiftDay, rangeOK, query, saveAs, label, type Result } from './tools'
import { Head, Load, Table, Field, State, ID, Empty, Me, useAccess } from './kit'
import './overview.css'

type Overview = Result<'OverviewResult'>
type Finance = Result<'FinanceResult'>
type ActivityRows = Result<'ActivityResult'>
type Metric = Exclude<keyof ActivityRows[number], 'day'> | 'gross'

function Trend({ rows, finance }: { rows: ActivityRows; finance?: Finance }) {
  const { t, timezone } = useUI()
  const [metric, select] = useState<Metric>('new_users')
  const [picked, set] = useState('')
  const [cursor, move] = useState<number>()
  const currency =
    finance?.totals.find((r) => r.currency === picked)?.currency ?? finance?.totals[0]?.currency
  const kind = metric === 'gross' && !currency ? 'new_users' : metric
  const gross = new Map(
    finance?.days.filter((r) => r.currency === currency).map((r) => [r.day, r.gross]),
  )
  const values = rows.map((r) => BigInt(kind === 'gross' ? (gross.get(r.day) ?? '0') : r[kind]))
  const peak = values.reduce((a, b) => (a > b ? a : b), 0n)
  const total = values.reduce((a, b) => a + b, 0n)
  const fmt = (v: bigint) =>
    kind === 'gross' && currency
      ? money(String(v), currency)
      : kind === 'charged_bytes'
        ? bytes(String(v))
        : String(v)
  const metrics: Record<Metric, string> = {
    new_users: t('新增用户', 'New users'),
    paid_orders: t('付费订单', 'Paid orders'),
    charged_bytes: t('计费流量', 'Billed traffic'),
    trials: t('试用领取', 'Trial claims'),
    tickets: t('新增工单', 'New tickets'),
    gross: t('收入', 'Gross revenue'),
  }
  const last = rows.length - 1
  const index = Math.min(cursor ?? last, last)
  return (
    <section className="card stack ov-trend">
      <div className="adm-tools">
        <h2>{t('运营趋势', 'Trends', '營運趨勢')}</h2>
        <div className="actions">
          <select
            aria-label={t('指标', 'Metric')}
            value={kind}
            onChange={(e) => select(e.target.value as Metric)}
          >
            {Object.entries(metrics).map(([key, title]) =>
              key === 'gross' && !currency ? null : (
                <option key={key} value={key}>
                  {title}
                </option>
              ),
            )}
          </select>
          {kind === 'gross' && currency && (
            <select
              aria-label={t('币种', 'Currency', '幣別')}
              value={currency}
              onChange={(e) => set(e.target.value)}
            >
              {finance?.totals.map((r) => (
                <option key={r.currency}>{r.currency}</option>
              ))}
            </select>
          )}
        </div>
      </div>
      {rows.length ? (
        <>
          <dl className="ov-values">
            <div>
              <dt>{t('区间合计', 'Period total')}</dt>
              <dd>{fmt(total)}</dd>
            </div>
            <div>
              <dt>{t('单日峰值', 'Daily peak')}</dt>
              <dd>{fmt(peak)}</dd>
            </div>
            <div>
              <dt>{rows[index].day}</dt>
              <dd>{fmt(values[index])}</dd>
            </div>
          </dl>
          <div className="ov-plot">
            <svg viewBox={'0 0 ' + rows.length + ' 100'} preserveAspectRatio="none" aria-hidden="true">
              {values.map((value, i) => {
                // 先用整数计算高度占比，避免大额账本和流量值丢失精度。
                const height = peak ? Number((value * 10000n) / peak) / 100 : 0
                return (
                  <rect
                    key={rows[i].day}
                    x={i + 0.14}
                    y={100 - height}
                    width={0.72}
                    height={height}
                    opacity={i === index ? 1 : 0.52}
                  />
                )
              })}
            </svg>
            <i aria-hidden="true" style={{ left: ((index + 0.5) / rows.length) * 100 + '%' }} />
            {peak === 0n && <span>{t('所选时段内此项均为 0', 'All days in this range are zero')}</span>}
            {last > 0 && (
              <input
                type="range"
                aria-label={metrics[kind] + ' · ' + t('查看每日数据', 'Inspect day')}
                aria-valuetext={rows[index].day + ' · ' + fmt(values[index])}
                min={0}
                max={last}
                value={index}
                onChange={(e) => move(e.target.valueAsNumber)}
                onPointerMove={(e) => {
                  if (e.pointerType !== 'mouse' || e.buttons) return
                  const box = e.currentTarget.getBoundingClientRect()
                  move(
                    Math.max(
                      0,
                      Math.min(last, Math.floor(((e.clientX - box.left) / box.width) * rows.length)),
                    ),
                  )
                }}
              />
            )}
          </div>
          <div className="adm-tools muted ov-axis">
            <span>{rows[0].day}</span>
            <span>{timezone}</span>
            {last > 0 && <span>{rows[last].day}</span>}
          </div>
          <dl className="ov-values ov-today">
            <div>
              <dt>{t('今日付费订单', 'Paid today')}</dt>
              <dd>{rows[last].paid_orders}</dd>
            </div>
            <div>
              <dt>{t('今日计费流量', 'Traffic today')}</dt>
              <dd>{bytes(rows[last].charged_bytes)}</dd>
            </div>
            <div>
              <dt>{t('今日试用', 'Trials today')}</dt>
              <dd>{rows[last].trials}</dd>
            </div>
            <div>
              <dt>{t('今日新工单', 'Tickets today')}</dt>
              <dd>{rows[last].tickets}</dd>
            </div>
          </dl>
        </>
      ) : (
        <Empty />
      )}
    </section>
  )
}

export function OperationsList({ data }: { data: Overview }) {
  const { t } = useUI()
  const { permissions } = useContext(Me)
  const o = data.operations
  const items: [string, string, string, number][] = [
    ['tickets', 'support.manage', t('待回复工单', 'Open tickets', '待回覆工單'), o.open_tickets],
    ['tickets', 'support.manage', t('等待用户回复', 'Awaiting customer'), o.waiting_tickets],
    ['finance', 'billing.manage', t('对账差异', 'Reconciliations', '對帳差異'), o.open_reconciliations],
    ['finance', 'billing.manage', t('超时订单', 'Overdue orders', '逾時訂單'), o.orders_overdue],
    ['marketing', 'affiliate.manage', t('提现申请', 'Withdrawals', '提現申請'), o.withdrawals_open],
    ['content', 'content.manage', t('待投递通知', 'Pending notifications'), o.notifications_pending],
    [
      'content',
      'content.manage',
      t('投递失败 · 24 小时', 'Failed deliveries · 24h'),
      o.notifications_failed,
    ],
    ['nodes', 'nodes.manage', t('流量滞留', 'Stalled traffic', '流量滯留'), o.traffic_stalled],
    [
      'operations',
      'reports.read',
      t('任务丢弃 · 24 小时', 'Discarded jobs · 24h'),
      data.queue.discarded ?? 0,
    ],
  ]
  return (
    <section className="card stack ov-tasks">
      <h2>{t('待处理事项', 'Needs attention', '待處理事項')}</h2>
      {items.map(([path, permission, name, count]) => {
        const canOpen = permissions.includes(permission)
        const content = (
          <>
            {name}
            <b>
              <span className={count ? 'badge warn' : 'muted'}>{count}</span>
              {canOpen && <ArrowUpRight size={14} />}
            </b>
          </>
        )
        return canOpen ? (
          <a key={name} className="adm-line" href={'/admin/' + path}>
            {content}
          </a>
        ) : (
          <div key={name} className="adm-line">
            {content}
          </div>
        )
      })}
    </section>
  )
}

function Warnings({ data }: { data: Overview }) {
  const { t } = useUI()
  const o = data.operations
  const unbalanced = data.currencies.filter((r) => !r.balanced).map((r) => r.currency)
  const issues = [
    unbalanced.length ? t('账本不平衡', 'Unbalanced ledger') + ' · ' + unbalanced.join(', ') : '',
    o.open_reconciliations
      ? t('对账差异', 'Unresolved discrepancies') + ' · ' + o.open_reconciliations
      : '',
    o.orders_overdue
      ? t('支付中订单过期超过 5 分钟', 'Paying orders overdue by over 5 min') + ' · ' + o.orders_overdue
      : '',
    o.traffic_stalled
      ? t('流量上报超过 10 分钟未结算', 'Traffic unsettled for over 10 min') + ' · ' + o.traffic_stalled
      : '',
    o.notifications_failed
      ? t('近 24 小时通知失败', 'Failed notifications in 24h') + ' · ' + o.notifications_failed
      : '',
    data.queue.discarded
      ? t('近 24 小时任务丢弃', 'Discarded jobs in 24h') + ' · ' + data.queue.discarded
      : '',
  ].filter(Boolean)
  return issues.length ? (
    <aside className="ov-warnings">
      <strong>
        <TriangleAlert size={17} />
        {t('异常提醒', 'Warnings')}
      </strong>
      {issues.map((item) => (
        <span key={item}>{item}</span>
      ))}
    </aside>
  ) : null
}

function Revenue({ finance, from, now }: { finance: Finance; from: string; now: string }) {
  const { t } = useUI()
  const yesterday = shiftDay(now, -1)
  return (
    <section className="card stack ov-income">
      <div className="adm-tools">
        <h2>{t('收入概览', 'Revenue')}</h2>
        <small className="muted">
          {from} – {now}
        </small>
      </div>
      {!finance.totals.length && <Empty />}
      {finance.totals.map(({ currency }) => {
        const days = finance.days.filter((r) => r.currency === currency)
        const period = days.filter((r) => r.day >= from)
        const sum = (rows: Finance['days'], key: 'gross' | 'refunds' | 'net' = 'gross') =>
          money(String(rows.reduce((n, r) => n + BigInt(r[key]), 0n)), currency)
        return (
          <div className="ov-currency" key={currency}>
            <b>{currency}</b>
            <dl className="ov-values">
              <div>
                <dt>{t('今日收入', 'Today')}</dt>
                <dd>{sum(days.filter((r) => r.day === now))}</dd>
              </div>
              <div>
                <dt>{t('昨日收入', 'Yesterday')}</dt>
                <dd>{sum(days.filter((r) => r.day === yesterday))}</dd>
              </div>
              <div>
                <dt>{t('本月收入', 'Month to date')}</dt>
                <dd>{sum(days.filter((r) => r.day.startsWith(now.slice(0, 7))))}</dd>
              </div>
              <div>
                <dt>{t('本年收入', 'Year to date')}</dt>
                <dd>{sum(days.filter((r) => r.day.startsWith(now.slice(0, 4))))}</dd>
              </div>
              <div>
                <dt>{t('区间收入', 'Period gross')}</dt>
                <dd>{sum(period)}</dd>
              </div>
              <div>
                <dt>{t('区间退款', 'Period refunds')}</dt>
                <dd>{sum(period, 'refunds')}</dd>
              </div>
              <div>
                <dt>{t('区间净额', 'Period net')}</dt>
                <dd>{sum(period, 'net')}</dd>
              </div>
              <div>
                <dt>{t('付费订单', 'Paid orders')}</dt>
                <dd>{period.reduce((n, r) => n + r.paid_orders, 0)}</dd>
              </div>
            </dl>
          </div>
        )
      })}
    </section>
  )
}

function snapshotPath(zone: string, from: string, to: string) {
  return { from, to, tz: zone }
}
export function Dashboard() {
  const { t, timezone } = useUI()
  const [period, set] = useState('30')
  const now = dayInZone(timezone)
  const span = snapshotPath(
    timezone,
    period === 'month'
      ? now.slice(0, 8) + '01'
      : period === 'year'
        ? now.slice(0, 4) + '-01-01'
        : shiftDay(now, 1 - Number(period)),
    now,
  )
  const res = useData<Overview>('/admin/reports/overview')
  const activity = useData<ActivityRows>(query('/admin/reports/activity', span))
  // 账本日报同时覆盖本年、昨日和所选区间，跨年时也保留上月的趋势数据。
  const start = [span.from, shiftDay(now, -1), now.slice(0, 4) + '-01-01'].sort()[0]
  const finance = useData<Finance>(query('/admin/reports/finance', { ...span, from: start }))
  const canBill = useAccess('billing.manage')
  const orders = useData<Result<'ListManagedOrdersResult'>>(canBill ? '/admin/orders' : null)
  return (
    <>
      <Head title={t('运营概览', 'Overview', '營運概覽')}>
        <select
          aria-label={t('时间范围', 'Range', '時間範圍')}
          value={period}
          onChange={(e) => set(e.target.value)}
        >
          <option value="7">{t('近 7 天', 'Last 7 days', '近 7 天')}</option>
          <option value="30">{t('近 30 天', 'Last 30 days', '近 30 天')}</option>
          <option value="month">{t('本月', 'This month', '本月')}</option>
          <option value="year">{t('本年', 'This year', '本年')}</option>
        </select>
        <button
          type="button"
          onClick={() => {
            res.reload()
            activity.reload()
            finance.reload()
            if (canBill) orders.reload()
          }}
        >
          <RefreshCw size={16} />
          {t('刷新', 'Refresh', '重新整理')}
        </button>
      </Head>
      <Load res={res}>
        {(d) => (
          <>
            <div className="grid four ov-stats">
              {[
                [
                  Users,
                  t('注册用户', 'Users', '註冊用戶'),
                  Object.values(d.users).reduce((n, v) => n + v, 0),
                  t('正常账户', 'Active accounts', '正常帳戶') + ' ' + (d.users.active ?? 0),
                ],
                [
                  PackageOpen,
                  t('有效订阅', 'Active subscriptions', '有效訂閱'),
                  d.active_subscriptions,
                  t('待审核账户', 'Pending accounts', '待審核帳戶') + ' ' + (d.users.pending ?? 0),
                ],
                [
                  Globe2,
                  t('在线节点', 'Online nodes', '線上節點'),
                  d.operations.nodes_online,
                  t('离线', 'Offline', '離線') +
                    ' ' +
                    d.operations.nodes_offline +
                    ' · ' +
                    t('维护', 'Maintenance', '維護') +
                    ' ' +
                    d.operations.nodes_maintenance,
                ],
                [
                  Activity,
                  t('今日注册', 'New today', '今日註冊'),
                  activity.data?.find((v) => v.day === now)?.new_users ?? '—',
                  timezone,
                ],
              ].map(([Icon, name, value, sub]) => (
                <section className="card adm-stat" key={String(name)}>
                  <div className="adm-tools">
                    <span>{String(name)}</span>
                    {typeof Icon !== 'number' && typeof Icon !== 'string' && <Icon size={20} />}
                  </div>
                  <strong>{String(value)}</strong>
                  <small className="muted">{String(sub)}</small>
                </section>
              ))}
            </div>
            <Warnings data={d} />
            <div className="adm-dashboard">
              <Load res={activity}>{(rows) => <Trend rows={rows} finance={finance.data} />}</Load>
              <OperationsList data={d} />
            </div>
            <Load res={finance}>{(f) => <Revenue finance={f} from={span.from} now={now} />}</Load>
            {canBill && (
              <Load res={orders}>
                {(rows) => (
                  <section className="card stack ov-orders">
                    <div className="adm-tools">
                      <h2>{t('最近订单', 'Recent orders')}</h2>
                      <a href="/admin/finance">
                        {t('全部订单', 'All orders')} <ArrowUpRight size={14} />
                      </a>
                    </div>
                    {!rows.length && <Empty />}
                    {rows.slice(0, 5).map((row) => (
                      <div key={row.id} className="ov-order">
                        <span>
                          {label(t, row.kind)}{' '}
                          <small className="muted">
                            {row.number.length > 4 ? '••••' + row.number.slice(-4) : '••••'}
                          </small>
                        </span>
                        <small className="muted">{date(row.created_at)}</small>
                        <strong>{money(row.amount, row.currency)}</strong>
                        <State value={row.state} />
                      </div>
                    ))}
                  </section>
                )}
              </Load>
            )}
            <section className="card">
              <Table
                rows={d.currencies}
                keyOf={(r) => r.currency}
                caption={t('账本科目', 'Ledger balances', '帳本科目')}
                columns={[
                  [t('币种', 'Currency', '幣別'), (r) => r.currency],
                  [
                    t('累计收入净额', 'Net revenue to date', '累計收入淨額'),
                    (r) => money(r.revenue, r.currency),
                  ],
                  [t('钱包', 'Wallet', '錢包'), (r) => money(r.wallet, r.currency)],
                  [t('冻结', 'Frozen', '凍結'), (r) => money(r.frozen, r.currency)],
                  [t('佣金', 'Commission'), (r) => money(r.commission, r.currency)],
                  [t('清算', 'Clearing'), (r) => money(r.clearing, r.currency)],
                  [t('支出', 'Expense'), (r) => money(r.expense, r.currency)],
                  [
                    t('平衡检查', 'Balanced', '平衡檢查'),
                    (r) => <State value={r.balanced ? 'normal' : 'failed'} />,
                  ],
                ]}
              />
            </section>
            <small className="muted">
              {t('快照时间', 'As of', '快照時間')} {date(d.observed_at)}
            </small>
          </>
        )}
      </Load>
    </>
  )
}
function Export({ span }: { span: Record<string, string> }) {
  const { t, toast } = useUI()
  const [progress, set] = useState(''),
    [cursor, next] = useState<Record<string, string>>({})
  async function run(kind: string) {
    set(kind)
    try {
      let after = ''
      const file = await api<Blob>(
        query('/admin/reports/' + kind + '.csv', { ...span, cursor: cursor[kind] ?? '' }),
        {
          blob: true,
          onHeaders: (h) => {
            after = h.get('X-Next-Cursor') ?? ''
          },
        },
      )
      saveAs(file, kind + '-' + span.from + '-' + span.to + '-' + Date.now() + '.csv')
      next({ ...cursor, [kind]: after })
    } catch (e) {
      if (e instanceof Error) toast(e.message)
    } finally {
      set('')
    }
  }
  return (
    <div className="actions">
      {[
        ['finance', t('财务', 'Finance', '財務')],
        ['orders', t('订单', 'Orders', '訂單')],
        ['commissions', t('佣金', 'Commissions', '佣金')],
      ].map(([v, title]) => (
        <button key={v} type="button" disabled={!!progress} onClick={() => run(v)}>
          <Download size={15} />
          {title} CSV {progress === v ? '…' : cursor[v] ? t('下一页', 'Next', '下一頁') : ''}
        </button>
      ))}
    </div>
  )
}

export function Reports() {
  const { t, timezone } = useUI()
  const now = dayInZone(timezone)
  const [range, set] = useState({ from: shiftDay(now, -29), to: now, currency: '' })
  const span = { ...range, tz: timezone }
  const [error, setError] = useState(false)
  const finance = useData<Finance>(query('/admin/reports/finance', span))
  const stats = useData<ActivityRows>(
    query('/admin/reports/activity', snapshotPath(timezone, range.from, range.to)),
  )
  const promo = useData<Result<'PromotionReportResult'>>(
    query('/admin/reports/promotion', snapshotPath(timezone, range.from, range.to)),
  )
  return (
    <>
      <Head title={t('统计报表', 'Reports', '統計報表')} />
      <form
        className="card stack"
        onSubmit={(e) => {
          e.preventDefault()
          const d = new FormData(e.currentTarget)
          const from = String(d.get('from')),
            to = String(d.get('to'))
          setError(!rangeOK(from, to))
          if (rangeOK(from, to)) set({ from, to, currency: String(d.get('currency')).toUpperCase() })
        }}
      >
        <div className="grid three">
          <Field
            type="date"
            name="from"
            defaultValue={range.from}
            label={t('开始日期', 'From', '開始日期')}
          />
          <Field type="date" name="to" defaultValue={range.to} label={t('结束日期', 'To', '結束日期')} />
          <Field
            name="currency"
            label={t('财务币种', 'Financial currency', '財務幣別')}
            required={false}
            pattern="[a-zA-Z]{3}"
            maxLength={3}
            placeholder="USD"
          />
        </div>
        {error && (
          <span className="error">
            {t(
              '请选择最多 366 天的有效区间',
              'Choose a valid range of up to 366 days',
              '請選擇最多 366 天的有效區間',
            )}
          </span>
        )}
        <div className="actions">
          <button className="primary">{t('应用', 'Apply', '套用')}</button>
          <span className="muted">
            {timezone} · {range.from} – {range.to} {range.currency}
          </span>
        </div>
        <Export span={span} key={JSON.stringify(span)} />
      </form>
      <Load res={finance}>
        {(f) => (
          <div className="card">
            <Table
              rows={f.days}
              keyOf={(r) => r.day + r.currency}
              caption={t('财务日报', 'Daily finance', '財務日報')}
              columns={[
                [t('日期', 'Day', '日期'), (r) => r.day, (r) => r.day],
                [t('收入', 'Gross', '收入'), (r) => money(r.gross, r.currency)],
                [t('退款', 'Refunds', '退款'), (r) => money(r.refunds, r.currency)],
                [t('净收入', 'Net', '淨收入'), (r) => money(r.net, r.currency)],
                [t('充值', 'Deposits', '儲值'), (r) => money(r.deposits, r.currency)],
                [t('佣金', 'Commission', '佣金'), (r) => money(r.commission, r.currency)],
                [t('打款', 'Payouts', '打款'), (r) => money(r.payouts, r.currency)],
              ]}
            />
          </div>
        )}
      </Load>
      <Load res={stats}>
        {(rows) => (
          <div className="card">
            <Table
              rows={rows}
              caption={t('运营日报', 'Activity', '營運日報')}
              keyOf={(r) => r.day}
              columns={[
                [t('日期', 'Day', '日期'), (r) => r.day, (r) => r.day],
                [t('注册', 'Signups', '註冊'), (r) => r.new_users, (r) => r.new_users],
                [t('付费订单', 'Paid orders', '付費訂單'), (r) => r.paid_orders, (r) => r.paid_orders],
                [t('试用', 'Trials', '試用'), (r) => r.trials],
                [t('工单', 'Tickets', '工單'), (r) => r.tickets],
                [
                  t('计费流量', 'Traffic', '計費流量'),
                  (r) => bytes(r.charged_bytes),
                  (r) => BigInt(r.charged_bytes),
                ],
              ]}
            />
          </div>
        )}
      </Load>
      <Load res={promo}>
        {(p) => (
          <section className="card stack">
            <h2>
              {t('新增邀请', 'Referrals', '新增邀請')} · {p.referrals}
            </h2>
            <Table
              rows={p.coupons}
              caption={t('优惠券', 'Coupons', '優惠券')}
              keyOf={(r) => r.id}
              columns={[
                [t('券码', 'Code', '券碼'), (r) => r.code],
                [t('使用次数', 'Uses', '使用次數'), (r) => r.used, (r) => r.used],
                [t('折扣总额', 'Discount', '折扣總額'), (r) => money(r.discount, r.currency)],
                [t('标识', 'ID', '識別碼'), (r) => <ID id={r.id} />],
              ]}
            />
            <Table
              rows={p.commissions}
              caption={t('佣金', 'Commissions', '佣金')}
              keyOf={(r) => r.currency + r.state}
              columns={[
                [t('状态', 'State', '狀態'), (r) => <State value={r.state} />],
                [t('笔数', 'Entries', '筆數'), (r) => r.count],
                [t('金额', 'Amount', '金額'), (r) => money(r.amount, r.currency)],
              ]}
            />
          </section>
        )}
      </Load>
    </>
  )
}
