import { useEffect, useState } from 'react'
import { Activity, ArrowUpRight, RefreshCw, Server } from 'lucide-react'
import { date, useUI } from '../core'
import { Page } from './common'

type Health = 'loading' | 'up' | 'down' | 'unknown'
async function check(path: string, signal: AbortSignal): Promise<Health> {
  try {
    const response = await fetch(path, {
      signal,
      cache: 'no-store',
      credentials: 'omit',
      redirect: 'error',
    })
    const body: unknown = await response.json()
    if (!body || typeof body !== 'object' || !('code' in body)) return 'unknown'
    if (response.ok && body.code === 'ok') return 'up'
    if (response.status === 503 && body.code === 'unavailable') return 'down'
    return 'unknown'
  } catch {
    return 'unknown'
  }
}
function useHealth(full: boolean) {
  const [health, setHealth] = useState<{ live: Health; ready: Health; checked?: string }>({
    live: 'loading',
    ready: 'loading',
  })
  const [nonce, setNonce] = useState(0)
  const refresh = () => {
    setHealth({ live: 'loading', ready: 'loading' })
    setNonce((n) => n + 1)
  }
  useEffect(() => {
    const controller = new AbortController()
    const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(7000)])
    void Promise.all([
      check('/health/ready', signal),
      full ? check('/health/live', signal) : Promise.resolve<Health>('unknown'),
    ]).then(([ready, live]) => {
      if (!controller.signal.aborted) setHealth({ live, ready, checked: new Date().toISOString() })
    })
    return () => controller.abort()
  }, [nonce, full])
  return { ...health, refresh }
}

function Dot({ state }: { state: Health }) {
  return <span aria-hidden="true" className={'st-dot st-dot-' + state} />
}

export function StatusLink() {
  const { ready } = useHealth(false)
  const { t } = useUI()
  return (
    <a className="st-live" href="/status">
      <Dot state={ready} />
      {ready === 'up'
        ? t('订阅平台运行正常', 'Subscription platform ready', '訂閱平台運作正常')
        : ready === 'down'
          ? t('平台暂不可用', 'Platform unavailable', '平台暫時無法使用')
          : t('查看服务状态', 'Service status', '查看服務狀態')}
      <ArrowUpRight size={15} />
    </a>
  )
}

export function Status() {
  const { t } = useUI()
  const { live, ready, checked, refresh } = useHealth(true)
  const labels = {
    loading: t('检测中', 'Checking', '檢查中'),
    up: t('正常', 'Operational', '正常'),
    down: t('不可用', 'Unavailable', '無法使用'),
    unknown: t('无法确认', 'Unknown', '無法確認'),
  }
  return (
    <Page
      title={t('服务状态', 'Service status', '服務狀態')}
      detail={t(
        '以下结果来自本次平台健康检查，实际节点连通性请在客户端中检测。',
        'These checks cover the panel. Use your client to test individual node connectivity.',
        '以下結果來自本次平台健康檢查，實際節點連線狀態請在用戶端檢查。',
      )}
    >
      <div className="st-stack">
        <div className="st-tools">
          <span>
            {checked ? t('检测时间', 'Checked', '檢查時間') + ' · ' + date(checked) : labels.loading}
          </span>
          <button className="st-btn st-secondary" type="button" disabled={!checked} onClick={refresh}>
            <RefreshCw size={16} />
            {t('重新检测', 'Check again', '重新檢查')}
          </button>
        </div>
        <div className="st-list" aria-live="polite">
          {[
            { name: t('API 服务', 'API service', 'API 服務'), icon: Activity, state: live },
            {
              name: t('数据库与服务就绪检查', 'Database and service readiness', '資料庫與服務就緒檢查'),
              icon: Server,
              state: ready,
            },
          ].map(({ name, icon: Icon, state }) => (
            <div className="st-row" key={name}>
              <Icon size={22} />
              <strong>{name}</strong>
              <span className="st-flag">
                <Dot state={state} />
                {labels[state]}
              </span>
            </div>
          ))}
        </div>
        <a href="/announcements" className="st-link">
          {t('查看最新公告', 'Read the latest updates', '查看最新公告')}
          <ArrowUpRight size={16} />
        </a>
      </div>
    </Page>
  )
}
