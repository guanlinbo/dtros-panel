import { DeviceRows } from '../devices'
import { useState } from 'react'
import { Activity, ArrowRight, CalendarDays, Smartphone } from 'lucide-react'
import { ImportLink, useSubscriptionImport } from './ImportPanel'
import { api, useData, useUI, bytes, rate, date } from '../core'
import { Renew } from './commerce'
import { ResetTraffic } from './Redeem'
import { Badge, Header, label, Quota, State, Table, useAction, usePages, useSubs } from './shared'
import { dayInZone, totals, type Data, type Device, type Schema, type Sub, type Usage } from './logic'

type History = Data<'SubscriptionHistoryResult'>[number]
type Renewal = Data<'SubscriptionRenewalResult'>

// LastRenewal 显示最近一次自动续费尝试；没有记录或加载失败时不显示。
function LastRenewal({ id }: { id: string }) {
  const { t } = useUI()
  const q = useData<Renewal>('/subscriptions/' + id + '/renewal')
  const last = q.data?.last
  if (!last) return null
  const outcome = {
    renewed: t('已从余额续费', 'Renewed from balance', '已從餘額續費'),
    insufficient: t('余额不足，未扣款', 'Balance too low, not charged', '餘額不足，未扣款'),
    unavailable: t('当前套餐不支持续费', 'This plan cannot be renewed', '目前方案不支援續費'),
    failed: t('处理失败，稍后重试', 'Failed, will retry', '處理失敗，稍後重試'),
  }[last.outcome]
  return (
    <small className={last.outcome === 'renewed' ? 'muted' : 'error'} role="status">
      {t('最近一次自动续费：', 'Last auto-renewal: ', '最近一次自動續費：')}
      {date(last.created_at)} · {outcome}
    </small>
  )
}
type RouteNode = {
  id: string
  name: string
  status: string
  region: string
  group_ids: string[]
  multiplier_bps: number
  last_seen_at: string | null
}
export function SubCards({ s }: { s: Sub }) {
  const { t } = useUI()
  return (
    <section className="card m-stack">
      <div className="m-between">
        <h2>{s.name}</h2>
        <Badge state={s.state} />
      </div>
      <span className="m-line muted">
        <CalendarDays size={16} />
        {s.expires_at ? date(s.expires_at) : t('不限时', 'No expiry')}
      </span>
      <Quota sub={s} />
      <div className="m-between">
        <span className="m-line muted">
          <Smartphone size={16} />
          {s.device_limit} · {rate(s.rate_bps)}
        </span>
        <div className="actions">
          {s.state === 'active' && <ImportLink id={s.id} />}
          <a className="btn" href={'/app/subscriptions/' + s.id}>
            {t('管理', 'Manage')}
            <ArrowRight size={14} />
          </a>
        </div>
      </div>
    </section>
  )
}

export function Subs({ id }: { id?: string }) {
  const { t } = useUI()
  const q = useSubs(!id)
  const [value, setValue] = useState('')
  const [state, setState] = useState('')
  const list = q.rows.filter(
    (s) => (!state || s.state === state) && s.name.toLowerCase().includes(value.toLowerCase()),
  )
  const detail = useData<Sub>(id ? '/subscriptions/' + id : null)
  const sub = detail.data
  return (
    <>
      <Header title={id ? t('订阅详情', 'Subscription details') : t('我的订阅', 'Subscriptions')}>
        {id && (
          <a href="/app/subscriptions" className="btn">
            {t('所有订阅', 'All subscriptions')}
          </a>
        )}
        <a href="/app/shop" className="btn primary">
          {t('购买套餐', 'Buy plan')}
        </a>
      </Header>
      {id ? (
        <State q={detail}>{sub && <Detail key={id} sub={sub} refresh={detail.reload} />}</State>
      ) : (
        <State q={q}>
          <div className="actions">
            <input
              type="search"
              placeholder={t('搜索订阅', 'Search subscriptions')}
              aria-label={t('搜索', 'Search')}
              value={value}
              onChange={(e) => setValue(e.target.value)}
            />
            <select
              value={state}
              aria-label={t('状态', 'Status')}
              onChange={(e) => setState(e.target.value)}
            >
              <option value="">{t('全部状态', 'All states')}</option>
              {[...new Set(q.rows.map((s) => s.state))].map((s) => (
                <option value={s} key={s}>
                  {label(t, s)}
                </option>
              ))}
            </select>
          </div>
          <div className="m-cards">
            {list.map((s) => (
              <SubCards key={s.id} s={s} />
            ))}
          </div>
          {!list.length && (
            <div className="card empty">{t('暂无匹配的订阅', 'No matching subscriptions')}</div>
          )}
          {q.pager}
        </State>
      )}
    </>
  )
}

function Detail({ sub: s, refresh }: { sub: Sub; refresh: () => void }) {
  const { t, toast } = useUI(),
    task = useAction()
  const path = '/subscriptions/' + s.id
  const [kind, setKind] = useState('events')
  const q = usePages<History>(path + '/history?kind=' + kind, (x) => x.id)
  const credentials = useSubscriptionImport(s, task, () => {
    refresh()
    q.reload()
  })
  const change = (action: Schema['SubscriptionStateRequest']['action']) =>
    void task.run(
      async () => {
        await api(path + '/state', { body: { action } })
        if (action === 'revoke' || action === 'pause') credentials.clear(action === 'revoke')
        refresh()
        q.reload()
        toast(t('状态已更新', 'Updated'))
      },
      label(t, action) +
        '? ' +
        (action === 'revoke'
          ? t('撤销不可恢复，密钥将失效。', 'Permanent revocation invalidates your key.')
          : action === 'pause'
            ? t('暂停不延长有效期。', 'Pausing does not extend validity.')
            : ''),
    )
  const active = s.state === 'active'
  return (
    <>
      <section className="card m-stack">
        <div className="m-between">
          <h2>
            {s.name} <small>v{s.revision}</small>
          </h2>
          <Badge state={s.state} />
        </div>
        <div className="grid two">
          <Quota sub={s} />
          <dl className="m-list">
            <dt>{t('生效时间', 'Started')}</dt>
            <dd>{date(s.starts_at)}</dd>
            <dt>{t('到期', 'Expires')}</dt>
            <dd>{s.expires_at ? date(s.expires_at) : t('不限时', 'No expiry')}</dd>
            <dt>{t('设备上限', 'Device limit')}</dt>
            <dd>{s.device_limit}</dd>
            <dt>{t('速率', 'Speed')}</dt>
            <dd>{rate(s.rate_bps)}</dd>
          </dl>
        </div>
        <div className="actions">
          {(['traffic', 'devices', 'nodes'] as const).map((k, i) => (
            <a className="btn" key={k} href={'/app/' + k + '?sub=' + s.id}>
              {[t('使用记录', 'Usage'), t('设备', 'Devices'), t('节点', 'Nodes')][i]}
            </a>
          ))}
          {active && (
            <a className="btn" href={'/app/shop?sub=' + s.id}>
              {t('升级或降级', 'Change plan')}
            </a>
          )}
          {active && (
            <a className="btn" href={'/app/shop?pack=1&sub=' + s.id}>
              {t('叠加流量', 'Add data')}
            </a>
          )}
          {active && (
            <button disabled={task.busy} onClick={() => change('pause')}>
              {t('暂停', 'Pause')}
            </button>
          )}
          {s.state === 'paused' && (
            <button disabled={task.busy} onClick={() => change('resume')}>
              {t('恢复', 'Resume')}
            </button>
          )}
          {s.state !== 'revoked' && (
            <button className="danger" disabled={task.busy} onClick={() => change('revoke')}>
              {label(t, 'revoke')}
            </button>
          )}
        </div>
        {task.alert}
      </section>
      <ResetTraffic
        s={s}
        done={() => {
          refresh()
          q.reload()
        }}
      />
      {credentials.panel}
      {s.renewable && (active || s.state === 'expired') && (
        <section className="card m-stack">
          <h2>{t('按原版本续费', 'Renew existing plan')}</h2>
          <Renew s={s} />
          {active && (
            <>
              <small className="muted">
                {t(
                  '开启后，到期前 24 小时内按当前套餐价格从钱包余额自动续费，最多尝试 3 次。余额不足时会发站内信提醒，请及时充值或手动续费。',
                  'When enabled, the subscription renews from your wallet balance at the current plan price within 24 hours before expiry, with up to 3 attempts. You will get a message if the balance is too low.',
                  '開啟後，到期前 24 小時內按目前方案價格從錢包餘額自動續費，最多嘗試 3 次。餘額不足時會發送站內信提醒，請及時儲值或手動續費。',
                )}
              </small>
              {s.auto_renew && <LastRenewal id={s.id} />}
              <button disabled={task.busy} onClick={() => change(s.auto_renew ? 'auto_off' : 'auto_on')}>
                {label(t, s.auto_renew ? 'auto_off' : 'auto_on')}
              </button>
            </>
          )}
        </section>
      )}
      <section className="card m-stack">
        <div className="actions">
          {['events', 'access'].map((k, i) => (
            <button key={k} className={kind === k ? 'primary' : ''} onClick={() => setKind(k)}>
              {i ? t('访问记录', 'Access log') : t('变更历史', 'Change log')}
            </button>
          ))}
        </div>
        <State q={q}>
          <Table
            key={kind}
            head={[
              t('时间', 'Time'),
              kind === 'events' ? t('变更', 'Event') : t('设备', 'Device'),
              t('结果', 'Result'),
            ]}
            rows={q.rows.map((r) => {
              const subject =
                'reason' in r
                  ? label(t, r.reason)
                  : 'device_id' in r
                    ? (r.device_id?.slice(-8) ?? '—') + ' · ' + r.format
                    : '—'
              const status =
                'state' in r
                  ? label(t, r.state)
                  : 'success' in r && r.success
                    ? t('成功', 'Success')
                    : t('拒绝', 'Denied')
              return {
                id: r.id,
                text: [r.created_at, subject, status],
                cells: [date(r.created_at), subject, status],
              }
            })}
          />
          {q.pager}
        </State>
      </section>
    </>
  )
}

export function Network({ mode }: { mode: string }) {
  const { t } = useUI()
  const subs = useSubs()
  const [chosen, set] = useState(new URLSearchParams(location.search).get('sub') ?? '')
  const known = subs.rows.find((x) => x.id === chosen)
  const fallback = useData<Sub>(
    chosen && !known && /^[a-f0-9-]{36}$/i.test(chosen) && !subs.loading
      ? '/subscriptions/' + chosen
      : null,
  )
  const selected = known ?? fallback.data ?? subs.rows.find((s) => s.state === 'active') ?? subs.rows[0]
  return (
    <>
      <Header
        title={
          mode === 'nodes'
            ? t('节点状态', 'Nodes')
            : mode === 'traffic'
              ? t('流量统计', 'Traffic')
              : t('授权设备', 'Authorized devices')
        }
      >
        {selected && (
          <select
            value={selected.id}
            onChange={(e) => set(e.target.value)}
            aria-label={t('切换订阅', 'Choose subscription')}
          >
            {[...subs.rows, ...(fallback.data ? [fallback.data] : [])].map((s) => (
              <option key={s.id} value={s.id}>
                {s.name} · {s.id.slice(-6)}
              </option>
            ))}
          </select>
        )}
        {subs.pager}
      </Header>
      <State q={subs}>
        {selected ? (
          <div className="m-stack" key={selected.id}>
            {mode === 'traffic' ? (
              <Traffic sub={selected} />
            ) : mode === 'nodes' ? (
              <Nodes id={selected.id} />
            ) : (
              <Devices sub={selected} />
            )}
          </div>
        ) : (
          <div className="empty card">
            <a href="/app/shop">{t('选择套餐后查看', 'Select a plan to begin')}</a>
          </div>
        )}
      </State>
    </>
  )
}
function Devices({ sub }: { sub: Sub }) {
  const { t } = useUI()
  const q = usePages<Device>('/subscriptions/' + sub.id + '/history?kind=devices', (d) => d.id)
  return (
    <section className="card m-stack device-authorizations">
      <div className="m-between">
        <h2>
          {t('设备授权', 'Device access')}
          {q.data && (
            <>
              {' '}
              · {q.rows.filter((x) => !x.revoked_at).length}
              {q.hasMore ? '+' : ''} / {sub.device_limit}
            </>
          )}
        </h2>
        <div className="actions">
          <a href="/app/settings">{t('登录设备', 'Sign-in devices')} →</a>
          <button disabled={q.loading} onClick={q.reload}>
            {t('刷新', 'Refresh')}
          </button>
        </div>
      </div>
      <p className="muted">
        {t(
          '设备首次拉取订阅后自动授权。最近访问时间仅表示上次拉取时间。',
          'Devices are authorized on their first subscription download. Last access shows the most recent download.',
        )}
      </p>
      <State q={q}>
        {!q.rows.length ? (
          <div className="empty">
            <p>{t('暂无设备授权记录', 'No device authorizations yet')}</p>
            {sub.state === 'active' ? (
              <ImportLink id={sub.id} />
            ) : (
              <a href={'/app/subscriptions/' + sub.id}>{t('查看订阅', 'View subscription')} →</a>
            )}
          </div>
        ) : (
          <DeviceRows rows={q.rows} subscription={sub.id} reload={q.reload} loading={q.loading} />
        )}
        {q.pager}
      </State>
    </section>
  )
}

function Nodes({ id }: { id: string }) {
  const { t, locale } = useUI()
  const q = useData<RouteNode[]>('/subscriptions/' + id + '/nodes')
  const [region, set] = useState(''),
    [group, pick] = useState('')
  const regionName = (code: string) =>
    new Intl.DisplayNames([locale], { type: 'region' }).of(code) ?? code
  const rows = (q.data ?? []).filter(
    (x) => (!region || x.region === region) && (!group || x.group_ids.includes(group)),
  )
  return (
    <section className="card m-stack">
      <div className="actions">
        <select aria-label={t('地区', 'Region')} value={region} onChange={(e) => set(e.target.value)}>
          <option value="">{t('全部地区', 'All regions')}</option>
          {[...new Set(q.data?.map((n) => n.region))].map((code) => (
            <option key={code} value={code}>
              {regionName(code)}
            </option>
          ))}
        </select>
        <select aria-label={t('节点组', 'Group')} value={group} onChange={(e) => pick(e.target.value)}>
          <option value="">{t('全部节点组', 'All groups')}</option>
          {[...new Set(q.data?.flatMap((n) => n.group_ids))].map((g) => (
            <option key={g} value={g}>
              {g.slice(-8)}
            </option>
          ))}
        </select>
        <button onClick={q.reload}>{t('刷新', 'Refresh')}</button>
      </div>
      <State q={q}>
        <Table
          head={[
            t('节点', 'Node'),
            t('地区', 'Region'),
            t('状态', 'Status'),
            t('流量倍率', 'Multiplier'),
            t('最近心跳', 'Last heartbeat'),
          ]}
          rows={rows.map((n) => ({
            id: n.id,
            cells: [
              n.name,
              regionName(n.region),
              <Badge state={n.status} />,
              n.multiplier_bps / 10000 + '×',
              date(n.last_seen_at),
            ],
            text: [
              n.name,
              regionName(n.region),
              label(t, n.status),
              String(n.multiplier_bps),
              n.last_seen_at ?? '',
            ],
          }))}
        />
      </State>
    </section>
  )
}

export function Chart({ rows }: { rows: ReturnType<typeof totals> }) {
  const { t } = useUI()
  if (!rows.length) return <p className="empty">{t('暂无用量', 'No usage yet')}</p>
  const visible = rows.slice(-36)
  const max = Math.max(...visible.map((r) => Number(r.charged)), 1)
  return (
    <div className="m-stack">
      <div className="m-bars" aria-label={t('计费流量趋势', 'Charged traffic')}>
        {visible.map((r) => (
          <div
            tabIndex={0}
            key={r.key}
            aria-label={r.key + ' · ' + bytes(String(r.charged))}
            title={r.key + ' · ' + bytes(String(r.charged))}
            style={{ height: Math.max(1, (Number(r.charged) * 100) / max) + '%' }}
          />
        ))}
      </div>
      <div className="m-between muted">
        <small>{visible[0].key}</small>
        <small>{visible.at(-1)?.key}</small>
      </div>
    </div>
  )
}

function Traffic({ sub }: { sub: Sub }) {
  const { t, timezone } = useUI()
  const q = usePages<Usage>('/subscriptions/' + sub.id + '/usage', (x) => x.bucket, 200, 'before')
  const groups = useData<RouteNode[]>('/subscriptions/' + sub.id + '/nodes')
  const [by, setBy] = useState('day'),
    [from, setFrom] = useState(''),
    [to, setTo] = useState('')
  const rows = q.rows.filter((x) => {
    const d = dayInZone(x.bucket, timezone)
    return (!from || d >= from) && (!to || d <= to)
  })
  const series = totals(rows, (x) =>
    by === 'node'
      ? x.node_id
      : by === 'hour'
        ? x.bucket
        : dayInZone(x.bucket, timezone).slice(0, by === 'month' ? 7 : 10),
  )
  const display = (k: string) =>
    by === 'node'
      ? (groups.data?.find((g) => g.id === k)?.name ?? k.slice(-8))
      : by === 'hour'
        ? date(k)
        : k
  const sum = totals(rows, () => 'all')[0]
  return (
    <>
      <div className="card m-stack">
        <Quota sub={sub} />
        <div className="actions">
          <label>
            {t('起始日期', 'From')}
            <input type="date" max={to} value={from} onChange={(e) => setFrom(e.target.value)} />
          </label>
          <label>
            {t('结束日期', 'To')}
            <input type="date" min={from} value={to} onChange={(e) => setTo(e.target.value)} />
          </label>
          <label>
            {t('统计维度', 'Group by')}
            <select value={by} onChange={(e) => setBy(e.target.value)}>
              {['hour', 'day', 'month', 'node'].map((k, i) => (
                <option key={k} value={k}>
                  {[t('小时', 'Hour'), t('天', 'Day'), t('月', 'Month'), t('节点', 'Node')][i]}
                </option>
              ))}
            </select>
          </label>
          <button
            onClick={() => {
              setFrom('')
              setTo('')
            }}
          >
            {t('清除日期', 'Clear dates')}
          </button>
        </div>
        {from && to && from > to && (
          <p role="alert">{t('结束日期不能早于起始日期', 'End date cannot precede start date')}</p>
        )}
        <small className="muted">
          {t('仅按已加载的小时记录汇总', 'Totals include loaded hourly records only')} · {timezone}
        </small>
        {sum && (
          <div className="grid three">
            {[sum.up, sum.down, sum.charged].map((value, i) => (
              <div className="m-metric" key={i}>
                <span>{[t('上传', 'Upload'), t('下载', 'Download'), t('计费流量', 'Charged')][i]}</span>
                <b>{bytes(String(value))}</b>
              </div>
            ))}
          </div>
        )}
        <State q={q}>
          <h2 className="m-line">
            <Activity size={18} />
            {t('计费流量', 'Charged data')}
          </h2>
          <Chart rows={series.map((x) => ({ ...x, key: display(x.key) }))} />
        </State>
      </div>
      <section className="card m-stack">
        <Table
          key={by}
          head={[
            by === 'node' ? t('节点', 'Node') : t('时间', 'Date'),
            t('上传', 'Upload'),
            t('下载', 'Download'),
            t('计费', 'Charged'),
          ]}
          rows={[...series].reverse().map((x) => ({
            id: x.key,
            text: [x.key, String(x.up), String(x.down), String(x.charged)],
            cells: [
              display(x.key),
              bytes(String(x.up)),
              bytes(String(x.down)),
              bytes(String(x.charged)),
            ],
          }))}
          exportName="traffic"
        />
        {q.pager}
      </section>
    </>
  )
}
