import { useRef, useState, type ReactNode } from 'react'
import { ArrowDownToLine, Clipboard, RefreshCw, Search } from 'lucide-react'
import { api, ApiError, useData, useUI, bytes, date } from '../core'
import { csvValue, allowance, nextReset, type Translate, type Sub } from './logic'

export function label(t: Translate, code: string) {
  const dict: Record<string, [string, string, string]> = {
    sold_out: ['已售罄', 'Sold out', '已售罄'],
    active: ['使用中', 'Active', '使用中'],
    paused: ['已暂停', 'Paused', '已暫停'],
    expired: ['已过期', 'Expired', '已過期'],
    revoked: ['已撤销', 'Revoked', '已撤銷'],
    pending: ['待处理', 'Pending', '待處理'],
    paying: ['等待支付', 'Awaiting payment', '等待付款'],
    paid: ['已付款', 'Paid', '已付款'],
    fulfilling: ['开通中', 'Activating', '開通中'],
    completed: ['已完成', 'Completed', '已完成'],
    failed: ['失败', 'Failed', '失敗'],
    cancelled: ['已取消', 'Cancelled', '已取消'],
    refunding: ['退款中', 'Refunding', '退款中'],
    refunded: ['已退款', 'Refunded', '已退款'],
    purchase: ['购买', 'Purchase', '購買'],
    deposit: ['充值', 'Top up', '儲值'],
    upgrade: ['升级', 'Upgrade', '升級'],
    downgrade: ['降级', 'Downgrade', '降級'],
    pack: ['流量包', 'Data pack', '流量包'],
    renew: ['续费', 'Renew', '續費'],
    reset: ['重置', 'Reset', '重置'],
    trial: ['试用', 'Trial', '試用'],
    approved: ['已批准', 'Approved', '已批准'],
    rejected: ['已拒绝', 'Rejected', '已拒絕'],
    settled: ['已结算', 'Settled', '已結算'],
    frozen: ['冻结中', 'Frozen', '凍結中'],
    reversed: ['已冲正', 'Reversed', '已沖正'],
    open: ['待客服回复', 'Awaiting staff', '待客服回覆'],
    closed: ['已关闭', 'Closed', '已關閉'],
    waiting: ['待用户回复', 'Awaiting you', '待使用者回覆'],
    low: ['低', 'Low', '低'],
    normal: ['普通', 'Normal', '普通'],
    high: ['高', 'High', '高'],
    online: ['在线', 'Online', '在線'],
    offline: ['离线', 'Offline', '離線'],
    maintenance: ['维护中', 'Maintenance', '維護中'],
    pause: ['暂停', 'Pause', '暫停'],
    resume: ['恢复', 'Resume', '恢復'],
    auto_on: ['开启自动续费', 'Enable auto-renew', '啟用自動續費'],
    auto_off: ['关闭自动续费', 'Disable auto-renew', '關閉自動續費'],
    revoke: ['撤销订阅', 'Revoke subscription', '撤銷訂閱'],
    deadline: ['到期', 'Expiry', '到期'],
    key_revoked: ['撤销密钥', 'Key revoked', '撤銷金鑰'],
    key_rotated: ['更换密钥', 'Key rotated', '更換金鑰'],
    device_revoked: ['移除设备', 'Device removed', '移除裝置'],
  }
  return dict[code] ? t(...dict[code]) : code
}
export function Badge({ state }: { state: string }) {
  const { t } = useUI()
  return (
    <span
      className={
        'badge ' +
        (['active', 'online', 'completed', 'paid', 'settled', 'approved'].includes(state)
          ? 'success'
          : ['expired', 'failed', 'revoked', 'offline', 'rejected'].includes(state)
            ? 'm-bad'
            : 'warn')
      }
    >
      {label(t, state)}
    </span>
  )
}
export function Header({
  title,
  children,
  caption,
}: {
  title: string
  children?: ReactNode
  caption?: ReactNode
}) {
  return (
    <header className="page-head">
      <div>
        <h1>{title}</h1>
        {caption && <p className="muted">{caption}</p>}
      </div>
      <div className="actions">{children}</div>
    </header>
  )
}

type Load = { error: Error | null; loading: boolean; data: unknown; reload: () => void }
export function State({ q, empty, children }: { q: Load; empty?: boolean; children?: ReactNode }) {
  const { t } = useUI()
  if (q.error instanceof ApiError && q.error.status === 401)
    return (
      <div role="alert" className="error">
        {t('登录已过期', 'Session expired')}{' '}
        <a href={'/login?next=' + encodeURIComponent(location.pathname + location.search)}>
          {t('重新登录', 'Sign in')}
        </a>
      </div>
    )
  if (q.error instanceof ApiError && [403, 404].includes(q.error.status))
    return (
      <div role="alert" className="error">
        {q.error.status} · {q.error.message} <a href="/app">{t('返回账户概览', 'Go to overview')}</a>
      </div>
    )
  if (q.error)
    return (
      <div className="error m-between" role="alert">
        {q.error.message}
        <button onClick={q.reload}>
          <RefreshCw size={14} />
          {t('重试', 'Retry', '重試')}
        </button>
      </div>
    )
  if (q.loading && q.data === undefined)
    return (
      <div className="m-skeleton" role="status">
        {t('加载中…', 'Loading…', '載入中…')}
      </div>
    )
  if (empty) return <p className="empty">{t('暂无记录', 'No records', '暫無資料')}</p>
  return children
}

// 提交期间同步加锁，网络中断后的同一请求重用幂等键。请求数据只留在组件内存。
export function useAction() {
  const { toast, t } = useUI()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const lock = useRef(false)
  const last = useRef({ args: '', key: '' })
  async function run(fn: () => Promise<void>, prompt?: string) {
    if (lock.current || (prompt && !window.confirm(prompt))) return
    lock.current = true
    setBusy(true)
    setError('')
    try {
      await fn()
    } catch (e) {
      const msg = e instanceof Error ? e.message : t('操作失败', 'Action failed', '操作失敗')
      setError(msg)
      toast(msg)
    } finally {
      lock.current = false
      setBusy(false)
    }
  }
  async function send<T>(path: string, body: unknown) {
    const args = JSON.stringify([path, body])
    if (last.current.args !== args) last.current = { args, key: crypto.randomUUID() }
    const result = await api<T>(path, { body, headers: { 'Idempotency-Key': last.current.key } })
    last.current = { args: '', key: '' }
    return result
  }
  return {
    run,
    busy,
    send,
    alert: error ? (
      <p className="error" role="alert">
        {error}
      </p>
    ) : null,
  }
}

export function Copy({ value, title }: { value: string; title?: string }) {
  const { t, toast } = useUI()
  return (
    <button
      type="button"
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(value)
          toast(t('已复制', 'Copied', '已複製'))
        } catch {
          toast(t('请允许剪贴板访问', 'Allow clipboard access', '請允許剪貼簿存取'))
        }
      }}
    >
      <Clipboard size={15} />
      {title || t('复制', 'Copy', '複製')}
    </button>
  )
}

export function usePages<T>(
  path: string | null,
  key: (item: T) => string,
  limit = 50,
  cursorName = 'cursor',
) {
  const q = useData<T[]>(path)
  const [extra, setExtra] = useState<{ path: string; first: T[]; rows: T[]; end: boolean } | null>(null)
  const task = useAction()
  const data = q.data ?? []
  const valid = extra?.path === path && extra?.first === data
  const rows = valid ? [...data, ...extra.rows] : data
  const hasMore = valid ? !extra.end : data.length === limit
  const { t } = useUI()
  function more() {
    if (!path || !hasMore || !rows.length) return
    void task.run(async () => {
      const url =
        path +
        (path.includes('?') ? '&' : '?') +
        cursorName +
        '=' +
        encodeURIComponent(key(rows[rows.length - 1]))
      const chunk = await api<T[]>(url)
      setExtra({
        path,
        first: data,
        rows: [...(valid ? extra.rows : []), ...chunk],
        end: chunk.length < limit,
      })
    })
  }
  return {
    ...q,
    rows,
    hasMore,
    pager: (
      <>
        {hasMore && (
          <button disabled={task.busy} onClick={more}>
            {t('加载更多', 'Load more', '載入更多')}
          </button>
        )}
        {task.alert}
      </>
    ),
  }
}
export function useSubs(enabled = true) {
  return usePages<Sub>(enabled ? '/subscriptions' : null, (x) => x.id)
}

export function Quota({ sub }: { sub: Sub }) {
  const { t } = useUI()
  const { total, fraction } = allowance(sub)
  const next = nextReset(sub)
  return (
    <div className="m-stack">
      <div className="m-between">
        <span>
          {t('已使用', 'Used', '已使用')} {bytes(sub.used_bytes)} / {bytes(total)}
        </span>
        <b>{fraction}%</b>
      </div>
      <progress
        className="m-meter"
        max="100"
        value={fraction}
        aria-label={t('流量使用率', 'Data usage', '流量使用率')}
      />
      <div className="m-between">
        <span>
          {t('剩余', 'Remaining', '剩餘')} <b>{bytes(sub.remaining_bytes)}</b>
        </span>
        {next && (
          <small>
            {t('下次重置', 'Resets')} {date(next)}
          </small>
        )}
      </div>
    </div>
  )
}
export function download(blob: Blob, name: string) {
  const a = document.createElement('a')
  a.download = name
  a.href = URL.createObjectURL(blob)
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 30000)
}
export function Table({
  head,
  rows,
  exportName,
}: {
  head: string[]
  rows: { id: string; cells: ReactNode[]; text: string[] }[]
  exportName?: string
}) {
  const { t } = useUI()
  const [search, setSearch] = useState('')
  const [sort, setSort] = useState({ col: -1, dir: 1 })
  if (!rows.length) return <p className="empty">{t('暂无记录', 'No records', '暫無資料')}</p>
  const filtered = rows.filter((row) =>
    row.text.join(' ').toLowerCase().includes(search.trim().toLowerCase()),
  )
  if (sort.col >= 0)
    filtered.sort((a, b) => {
      const x = a.text[sort.col] ?? '',
        y = b.text[sort.col] ?? ''
      if (/^-?\d+$/.test(x) && /^-?\d+$/.test(y)) return sort.dir * Number(BigInt(x) - BigInt(y))
      return sort.dir * x.localeCompare(y, undefined, { numeric: true })
    })
  return (
    <div className="m-stack">
      <div className="m-between">
        <label className="m-find">
          <Search size={16} />
          <input
            type="search"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder={t('搜索已加载记录', 'Search loaded rows', '搜尋已載入記錄')}
            aria-label={t('搜索', 'Search', '搜尋')}
          />
        </label>
        {exportName && (
          <button
            onClick={() => {
              const csv = [head, ...filtered.map((r) => r.text)]
                .map((r) => r.map(csvValue).join(','))
                .join('\r\n')
              download(
                new Blob(['\ufeff', csv], { type: 'text/csv;charset=utf-8' }),
                exportName + '.csv',
              )
            }}
          >
            <ArrowDownToLine size={16} /> CSV
          </button>
        )}
      </div>
      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              {head.map((h, i) => (
                <th
                  key={i}
                  aria-sort={sort.col === i ? (sort.dir === 1 ? 'ascending' : 'descending') : 'none'}
                >
                  {h ? (
                    <button
                      className="m-th"
                      onClick={() => setSort({ col: i, dir: sort.col === i ? -sort.dir : 1 })}
                    >
                      {h} {sort.col === i ? (sort.dir === 1 ? '↑' : '↓') : '↕'}
                    </button>
                  ) : null}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {filtered.map((row) => (
              <tr key={row.id}>
                {row.cells.map((c, i) => (
                  <td key={i}>{c}</td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {!filtered.length && <p className="empty">{t('无匹配结果', 'No matches', '無匹配結果')}</p>}
    </div>
  )
}
