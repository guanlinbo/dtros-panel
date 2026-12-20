import type { ReactNode } from 'react'
import { AlertCircle, ArrowLeft, Inbox, RefreshCw, Search } from 'lucide-react'
import { useUI, type SiteInfo } from '../core'

export type Article = SiteInfo['articles'][number]
export type SiteContent = SiteInfo
export type RequestState<T> = {
  data: T | undefined
  loading: boolean
  error: Error | null
  reload: () => void
}

export function Page({
  title,
  detail,
  children,
}: {
  title: string
  detail?: string
  children: ReactNode
}) {
  return (
    <section className="st-page st-inner">
      <header className="st-heading">
        <h1>{title}</h1>
        {detail && <p>{detail}</p>}
      </header>
      {children}
    </section>
  )
}

export function Back({ href, children }: { href: string; children: ReactNode }) {
  return (
    <a href={href} className="st-link st-back">
      <ArrowLeft size={16} />
      {children}
    </a>
  )
}

export function Notice({ children, reload }: { children?: ReactNode; reload?: () => void }) {
  const { t } = useUI()
  return (
    <div className="st-notice" role={reload ? 'alert' : 'status'}>
      {reload ? <AlertCircle size={28} /> : <Inbox size={28} />}
      <p>
        {children ??
          t(
            '没有匹配的结果，请调整筛选条件。',
            'No matches. Try a different filter.',
            '沒有符合的結果，請調整篩選條件。',
          )}
      </p>
      {reload && (
        <button type="button" className="st-btn st-secondary" onClick={reload}>
          <RefreshCw size={16} />
          {t('重新加载', 'Try again', '重新載入')}
        </button>
      )}
    </div>
  )
}

export function Pending({ error, reload }: Pick<RequestState<unknown>, 'error' | 'reload'>) {
  const { t } = useUI()
  if (error)
    return (
      <Notice reload={reload}>
        {t(
          '内容暂时无法加载，请稍后重试。',
          'This content is unavailable. Please try again.',
          '內容暫時無法載入，請稍後再試。',
        )}
      </Notice>
    )
  return (
    <div
      className="st-loading"
      role="status"
      aria-busy="true"
      aria-label={t('加载中', 'Loading', '載入中')}
    >
      <i />
      <i />
      <i />
    </div>
  )
}
export function SearchField({
  value,
  set,
  placeholder,
}: {
  value: string
  set: (text: string) => void
  placeholder: string
}) {
  return (
    <label className="st-search">
      <Search size={18} />
      <input
        type="search"
        value={value}
        onChange={(e) => set(e.target.value)}
        aria-label={placeholder}
        placeholder={placeholder}
      />
    </label>
  )
}
export function Pages({
  count,
  current,
  update,
}: {
  count: number
  current: number
  update: (n: number) => void
}) {
  const { t } = useUI()
  if (count <= 1) return null
  return (
    <nav aria-label={t('分页', 'Pagination', '分頁')} className="st-pagination">
      <button
        type="button"
        className="st-btn st-secondary"
        disabled={current === 0}
        onClick={() => update(current - 1)}
      >
        {t('上一页', 'Previous', '上一頁')}
      </button>
      <span aria-live="polite">
        {current + 1} / {count}
      </span>
      <button
        type="button"
        className="st-btn st-secondary"
        disabled={current >= count - 1}
        onClick={() => update(current + 1)}
      >
        {t('下一页', 'Next', '下一頁')}
      </button>
    </nav>
  )
}

export function absoluteURL(input: string) {
  try {
    const url = new URL(input)
    return url.protocol === 'https:' && !url.username && !url.password ? url.href : undefined
  } catch {
    return undefined
  }
}
