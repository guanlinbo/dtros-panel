import {
  useState,
  useRef,
  useEffect,
  createContext,
  useContext,
  type ReactNode,
  type InputHTMLAttributes,
} from 'react'
import {
  ChevronLeft,
  ChevronRight,
  Copy,
  Eye,
  EyeOff,
  Search,
  X,
  ArrowUpDown,
  RefreshCw,
} from 'lucide-react'
import { useData, useUI } from '../core'
import { label, masked, query, type User } from './tools'
export const Me = createContext<User>({ id: '', email: '', permissions: [] })
export function useAccess(permission: string) {
  return useContext(Me).permissions.includes(permission)
}
export function Head({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="page-head">
      <h1>{title}</h1>
      {children && <div className="actions">{children}</div>}
    </div>
  )
}
export function State({ value }: { value: string }) {
  const { t } = useUI()
  return (
    <span
      className={
        'badge ' +
        (['active', 'online', 'sent', 'settled', 'approved', 'paid', 'completed'].includes(value)
          ? 'success'
          : ['pending', 'open', 'waiting', 'maintenance', 'paying', 'unresolved'].includes(value)
            ? 'warn'
            : '')
      }
    >
      {label(t, value)}
    </span>
  )
}
export function ID({ id }: { id?: string | null }) {
  const { t, toast } = useUI()
  if (!id) return <>—</>
  return (
    <button
      className="adm-id"
      type="button"
      title={id}
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(id)
          toast(t('已复制', 'Copied', '已複製'))
        } catch {
          window.prompt(t('复制', 'Copy', '複製'), id)
        }
      }}
    >
      {id.slice(0, 8)}
      <Copy size={13} />
    </button>
  )
}
export function Secret({ value }: { value: string }) {
  const [show, toggle] = useState(false)
  const { t } = useUI()
  return (
    <button
      className="adm-id"
      type="button"
      aria-label={show ? t('隐藏', 'Hide', '隱藏') : t('显示', 'Reveal', '顯示')}
      onClick={() => toggle(!show)}
    >
      {show ? value : masked(value)}
      {show ? <EyeOff size={14} /> : <Eye size={14} />}
    </button>
  )
}
type Response<T> = ReturnType<typeof useData<T>>
export function Load<T>({ res, children }: { res: Response<T>; children: (data: T) => ReactNode }) {
  const { t } = useUI()
  if (res.error)
    return (
      <div className="card error" role="alert">
        {res.error.message}{' '}
        <button type="button" onClick={res.reload}>
          <RefreshCw size={14} />
          {t('重试', 'Retry', '重試')}
        </button>
      </div>
    )
  if (res.data === undefined || res.loading)
    return (
      <div className="adm-pulse card" role="status">
        {t('正在加载…', 'Loading…', '正在載入…')}
      </div>
    )
  return children(res.data)
}
export function Empty() {
  const { t } = useUI()
  return <div className="empty">{t('暂无匹配记录', 'No matching records', '暫無符合記錄')}</div>
}
export function usePage<T>(path: string | null, id: (item: T) => string) {
  const [page, set] = useState<{ base: string | null; stack: string[] }>({ base: path, stack: [] })
  const stack = page.base === path ? page.stack : []
  const res = useData<T[]>(path ? query(path, { cursor: stack.at(-1) ?? '' }) : null)
  const last = res.data?.at(-1)
  const { t } = useUI()
  const nav =
    stack.length || res.data?.length === 50 ? (
      <div className="adm-pages">
        <button
          disabled={!stack.length || res.loading}
          type="button"
          onClick={() => set({ base: path, stack: stack.slice(0, -1) })}
        >
          <ChevronLeft size={15} />
          {t('上一页', 'Previous', '上一頁')}
        </button>
        {stack.length + 1}
        <button
          disabled={!last || res.data?.length !== 50 || res.loading}
          type="button"
          onClick={() => last && set({ base: path, stack: [...stack, id(last)] })}
        >
          {t('下一页', 'Next', '下一頁')}
          <ChevronRight size={15} />
        </button>
      </div>
    ) : null
  return {
    ...res,
    nav,
    reset: () => {
      set({ base: path, stack: [] })
      if (stack.length === 0) res.reload()
    },
  }
}
type Sort = string | number | bigint
type TableProps<T> = {
  rows: T[]
  columns: [string, (row: T) => ReactNode, ((row: T) => Sort)?][]
  keyOf: (r: T) => string
  search?: (r: T) => string
  caption?: string
}
export function Table<T>({ rows, columns, keyOf, search, caption }: TableProps<T>) {
  const { t, locale } = useUI()
  const [filter, setFilter] = useState(''),
    [sort, setSort] = useState({ at: -1, dir: 1 })
  const sorted = rows.filter(
    (r) => !search || search(r).toLowerCase().includes(filter.trim().toLowerCase()),
  )
  const by = columns[sort.at]?.[2]
  if (by)
    sorted.sort((a, b) => {
      const x = by(a),
        y = by(b)
      return (
        sort.dir *
        (typeof x === 'string' && typeof y === 'string'
          ? x.localeCompare(y, locale, { numeric: true })
          : x < y
            ? -1
            : x > y
              ? 1
              : 0)
      )
    })
  const hint = t('搜索本页', 'Search this page', '搜尋本頁')
  return (
    <>
      {(search || caption) && (
        <div className="adm-tools">
          {caption && <h2>{caption}</h2>}
          {search && (
            <label>
              <Search size={16} />
              <input
                type="search"
                aria-label={hint}
                placeholder={hint}
                value={filter}
                onChange={(e) => setFilter(e.target.value)}
              />
            </label>
          )}
        </div>
      )}
      {sorted.length ? (
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                {columns.map(([name, , fn], i) => (
                  <th
                    key={i}
                    aria-sort={
                      by && i === sort.at ? (sort.dir > 0 ? 'ascending' : 'descending') : undefined
                    }
                  >
                    {fn ? (
                      <button
                        className="adm-sort"
                        onClick={() => setSort({ at: i, dir: sort.at === i ? -sort.dir : 1 })}
                      >
                        {name}
                        <ArrowUpDown size={13} />
                      </button>
                    ) : (
                      name
                    )}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {sorted.map((r) => (
                <tr key={keyOf(r)}>
                  {columns.map(([, render], i) => (
                    <td key={i}>{render(r)}</td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <Empty />
      )}
    </>
  )
}

export function Filter({
  choices,
  state,
  set,
  title,
}: {
  choices: string[]
  state: string
  set: (s: string) => void
  title?: string
}) {
  const { t } = useUI()
  return (
    <select
      aria-label={title ?? t('按状态', 'Status', '按狀態')}
      value={state}
      onChange={(e) => set(e.target.value)}
    >
      <option value="">{title ?? t('全部状态', 'All statuses', '所有狀態')}</option>
      {choices.map((c) => (
        <option key={c} value={c}>
          {label(t, c)}
        </option>
      ))}
    </select>
  )
}
export function Field({
  label,
  required = true,
  ...props
}: InputHTMLAttributes<HTMLInputElement> & { label: string }) {
  return (
    <label className="field">
      {label}
      <input autoComplete="off" required={required} {...props} />
    </label>
  )
}
export function Toggle({
  name,
  children,
  checked = false,
}: {
  name: string
  children: ReactNode
  checked?: boolean
}) {
  return (
    <label className="adm-check">
      <input name={name} type="checkbox" defaultChecked={checked} />
      {children}
    </label>
  )
}
type ModalProps = {
  title: string
  close: () => void
  children: ReactNode
  submit?: (f: FormData) => Promise<void>
  danger?: boolean
  otp?: boolean
  action?: string
}
export function Modal({
  title,
  close,
  children,
  submit,
  danger = false,
  otp = true,
  action,
}: ModalProps) {
  const ref = useRef<HTMLDialogElement>(null)
  const { t, toast } = useUI()
  const [busy, setBusy] = useState(false),
    [err, error] = useState('')
  useEffect(() => {
    const el = ref.current!
    el.showModal()
    return () => el.close()
  }, [])
  return (
    <dialog
      ref={ref}
      className="adm-modal"
      aria-label={title}
      onCancel={(e) => {
        e.preventDefault()
        if (!busy) close()
      }}
    >
      <form
        className="stack"
        onSubmit={async (e) => {
          e.preventDefault()
          if (!submit || busy) return
          if (
            danger &&
            !window.confirm(t('请再次确认操作', 'Confirm action', '請再次確認操作') + ' · ' + title)
          )
            return
          const form = new FormData(e.currentTarget)
          error('')
          setBusy(true)
          try {
            await submit(form)
            toast(t('操作成功', 'Saved', '操作成功'))
            close()
          } catch (e) {
            error(
              e instanceof RangeError
                ? t('请核对数字范围', 'Check numeric limits', '請核對數字範圍') + ' · ' + e.message
                : e instanceof Error
                  ? e.message
                  : t('操作失败', 'Failed', '操作失敗'),
            )
          } finally {
            setBusy(false)
          }
        }}
      >
        <div className="adm-tools">
          <h2>{title}</h2>
          <button
            className="ghost"
            type="button"
            disabled={busy}
            onClick={close}
            aria-label={t('关闭', 'Close', '關閉')}
          >
            <X size={19} />
          </button>
        </div>
        {children}
        {submit && otp && (
          <Field
            name="otp"
            inputMode="numeric"
            maxLength={6}
            pattern="[0-9]{6}"
            autoComplete="one-time-code"
            label={t(
              '管理员动态码（每次操作使用新码）',
              'New administrator code for this action',
              '管理員動態碼（每次操作使用新碼）',
            )}
          />
        )}
        {err && (
          <div className="error" role="alert">
            {err}
          </div>
        )}
        <div className="actions">
          <button type="button" disabled={busy} onClick={close}>
            {t('关闭', 'Close', '關閉')}
          </button>
          {submit && (
            <button type="submit" disabled={busy} className={danger ? 'danger' : 'primary'}>
              {busy ? '…' : (action ?? t('确认提交', 'Confirm', '確認提交'))}
            </button>
          )}
        </div>
      </form>
    </dialog>
  )
}
