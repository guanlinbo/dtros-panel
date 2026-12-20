import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { fixedMoney, scaled, type Locale } from './format'
export type { Locale }
export type Role = 'user' | 'admin'
export type Tokens = { access_token: string; expires_at: number; session_id: string }
export type SiteInfo = {
  name: string
  description: string
  contact: string
  terms: string
  privacy: string
  refund: string
  articles: { id: string; title: string; category: string; body: string }[]
  downloads: { name: string; platform: string; url: string; version: string }[]
  google_enabled: boolean
  revision: number
}
export type Me = { id: string; email: string; permissions: string[] }
let current: Locale = (['zh-CN', 'zh-TW', 'en'] as string[]).includes(
  localStorage.getItem('locale') || '',
)
  ? (localStorage.getItem('locale') as Locale)
  : 'zh-CN'
let zone = localStorage.getItem('tz') || Intl.DateTimeFormat().resolvedOptions().timeZone
try {
  new Intl.DateTimeFormat('en', { timeZone: zone })
} catch {
  zone = 'UTC'
}
let traditional = (s: string) => s
function tr(cn: string, en: string, tw?: string) {
  return current === 'en' ? en : current === 'zh-TW' ? tw || traditional(cn) : cn
}
export const money = (value: number | string, currency: string) => fixedMoney(value, currency, current)
export const bytes = (value: number | string) =>
  scaled(value, 1024, ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB', 'EiB'], current)
export const rate = (value: number | string) =>
  String(value) === '0'
    ? tr('不限速', 'Unlimited')
    : scaled(value, 1000, ['bps', 'Kbps', 'Mbps', 'Gbps', 'Tbps'], current)
export function date(value?: string | null) {
  if (!value || !Number.isFinite(Date.parse(value))) return '—'
  return new Intl.DateTimeFormat(current, {
    timeZone: zone,
    dateStyle: 'medium',
    timeStyle: 'short',
  }).format(new Date(value))
}
export function go(path: string, replace = false) {
  const url = new URL(path, location.href)
  if (url.origin !== location.origin) throw Error('Invalid navigation')
  if (url.pathname.startsWith('/panel/')) {
    location.assign(url)
    return
  }
  if (replace) history.replaceState(null, '', url)
  else history.pushState(null, '', url)
  window.dispatchEvent(new PopStateEvent('popstate'))
  window.scrollTo(0, 0)
}

type UI = {
  t: typeof tr
  locale: Locale
  setLocale: (v: Locale) => void
  timezone: string
  setTimezone: (v: string) => void
  theme: 'dark' | 'light'
  toggleTheme: () => void
  toast: (s: string) => void
}
const Context = createContext<UI | null>(null)
export function useUI() {
  const ui = useContext(Context)
  if (!ui) throw Error('Missing UI provider')
  return ui
}
export function Provider({ children }: { children: ReactNode }) {
  const [theme, setTheme] = useState<'light' | 'dark'>(() =>
    localStorage.getItem('theme') === 'dark' ||
    (!localStorage.getItem('theme') && matchMedia('(prefers-color-scheme: dark)').matches)
      ? 'dark'
      : 'light',
  )
  const [locale, setLanguage] = useState(current)
  const [timezone, setZone] = useState(zone)
  const [notice, setNotice] = useState('')
  const [ready, setReady] = useState(false)
  const timer = useRef(0)
  useEffect(() => {
    document.documentElement.dataset.theme = theme
    document.documentElement.lang = locale
    if (locale === 'zh-TW' && !ready)
      void import('opencc-js/cn2t').then(({ Converter }) => {
        traditional = Converter({ from: 'cn', to: 'tw' })
        setReady(true)
      })
  }, [theme, locale, ready])
  const toast = useCallback((s: string) => {
    setNotice(s)
    clearTimeout(timer.current)
    timer.current = window.setTimeout(() => setNotice(''), 4000)
  }, [])
  const ui = useMemo<UI>(
    () => ({
      theme,
      timezone,
      locale,
      t: (...a) => tr(...a),
      toast,
      setTimezone: (v) => {
        zone = v
        localStorage.setItem('tz', v)
        setZone(v)
      },
      setLocale: (v) => {
        current = v
        localStorage.setItem('locale', v)
        setLanguage(v)
      },
      toggleTheme: () => {
        const n = theme === 'dark' ? 'light' : 'dark'
        localStorage.setItem('theme', n)
        setTheme(n)
      },
    }),
    [locale, ready, theme, timezone, toast],
  )
  return (
    <Context.Provider value={ui}>
      {children}
      {notice && (
        <div className="global-toast" role="status">
          {notice}
        </div>
      )}
    </Context.Provider>
  )
}

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    public requestID = '',
  ) {
    const messages: Record<number, string> = {
      0: tr('连接失败，请检查网络并重试', 'Network unavailable. Please retry.'),
      400: tr('请检查输入内容', 'Check your input.'),
      401: tr('凭证无效、已使用或已过期', 'Credentials invalid, expired or already used.'),
      403: tr('没有操作权限', 'Permission denied.'),
      404: tr('未找到该记录', 'Record not found.'),
      409: tr('操作冲突，请刷新后核对', 'Conflict. Refresh and review before retrying.'),
      413: tr('提交内容过大', 'Payload too large.'),
      415: tr('文件类型不受支持', 'Unsupported file type.'),
      429: tr('请求过于频繁，请稍后再试', 'Too many requests. Retry later.'),
      503: tr('服务暂不可用或未配置', 'Service unavailable or not configured.'),
    }
    super(messages[status] || tr('服务异常，请稍后核对结果', 'Server error. Check the result later.'))
  }
}
type Options = {
  method?: string
  body?: unknown
  headers?: Record<string, string>
  signal?: AbortSignal
  blob?: boolean
  public?: boolean
  onHeaders?: (h: Headers) => void
}
const sessions: Partial<Record<Role, Tokens>> = {}
const refreshing: Partial<Record<Role, Promise<Tokens>>> = {}
const marker = (role: Role) => 'dtros-' + role
export function session(role: Role) {
  return sessions[role]
}
export function remembered(role: Role) {
  return !!(localStorage.getItem(marker(role)) || sessionStorage.getItem(marker(role)))
}
function mode(role: Role) {
  return localStorage.getItem(marker(role)) ? 'remember' : 'session'
}
export function clearSession(role: Role) {
  delete sessions[role]
  sessionStorage.removeItem(marker(role))
  localStorage.removeItem(marker(role))
  window.dispatchEvent(new Event('session'))
}
export function accept(role: Role, data: Tokens, remember = false) {
  sessions[role] = data
  sessionStorage.removeItem(marker(role))
  localStorage.removeItem(marker(role))
  ;(remember ? localStorage : sessionStorage).setItem(marker(role), '1')
  window.dispatchEvent(new Event('session'))
}
async function raw<T>(path: string, o: Options, token?: string): Promise<T> {
  const headers = new Headers(o.headers)
  if (token) headers.set('Authorization', 'Bearer ' + token)
  let body: BodyInit | undefined
  if (o.body instanceof Blob || o.body instanceof FormData) body = o.body
  else if (o.body !== undefined) {
    body = JSON.stringify(o.body)
    headers.set('Content-Type', 'application/json')
  }
  const timeout = AbortSignal.timeout(30000)
  const signal = o.signal ? AbortSignal.any([o.signal, timeout]) : timeout
  let res: Response
  try {
    res = await fetch((path.startsWith('/health/') ? '' : '/api/v1') + path, {
      method: o.method ?? (body === undefined ? 'GET' : 'POST'),
      headers,
      body,
      credentials: 'same-origin',
      redirect: 'error',
      cache: 'no-store',
      signal,
    })
  } catch (e) {
    if (o.signal?.aborted) throw e
    throw new ApiError(0, 'network')
  }
  o.onHeaders?.(res.headers)
  if (o.blob && res.ok) return (await res.blob()) as T
  const json = await res.json().catch(() => null)
  if (!res.ok || !json || json.code !== 'ok')
    throw new ApiError(res.status, json?.code ?? 'invalid_response', json?.request_id)
  return json.data as T
}
export async function restore(role: Role) {
  if (sessions[role] && sessions[role].expires_at * 1000 > Date.now() + 20000) return sessions[role]
  if (!remembered(role)) throw new ApiError(401, 'expired')
  const next = async () => {
    try {
      const data = await raw<Tokens>((role === 'admin' ? '/admin' : '') + '/auth/refresh', {
        body: {},
        headers: { 'X-DTROS-Session': mode(role) },
      })
      sessions[role] = data
      return data
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) clearSession(role)
      throw e
    }
  }
  return (refreshing[role] ??= (
    navigator.locks ? navigator.locks.request(marker(role), next) : next()
  ).finally(() => {
    delete refreshing[role]
  }))
}
export async function api<T>(path: string, o: Options = {}): Promise<T> {
  if (!path.startsWith('/') || path.startsWith('//')) throw Error('Invalid API path')
  const open =
    o.public ||
    /^\/(?:admin\/)?auth\/(?!logout)/.test(path) ||
    /^\/(plans|site|announcements|health)(?:[/?]|$)/.test(path)
  const role = path.startsWith('/admin/') ? 'admin' : 'user'
  if (open) return raw<T>(path, o)
  const token = await restore(role)
  try {
    return await raw<T>(path, o, token.access_token)
  } catch (e) {
    // 动态码错误也会返回 401，不能自动重放写操作。
    if (
      e instanceof ApiError &&
      e.status === 401 &&
      o.body === undefined &&
      (!o.method || o.method === 'GET')
    ) {
      if (sessions[role] === token) delete sessions[role]
      const fresh = await restore(role)
      return raw<T>(path, o, fresh.access_token)
    }
    throw e
  }
}
export async function logout(role: Role) {
  try {
    await api((role === 'admin' ? '/admin' : '') + '/auth/logout', {
      method: 'POST',
      headers: { 'X-DTROS-Session': mode(role) },
    })
  } finally {
    clearSession(role)
    go(role === 'admin' ? '/admin/login' : '/login', true)
  }
}
export function useData<T>(path: string | null) {
  const [revision, change] = useState(0)
  const reload = useCallback(() => change((n) => n + 1), [])
  const [result, set] = useState<{ path: string; data?: T; error?: Error; loading: boolean }>({
    path: '',
    loading: false,
  })
  useEffect(() => {
    if (!path) return
    const ctl = new AbortController()
    set((prev) =>
      prev.path === path ? { path, data: prev.data, loading: true } : { path, loading: true },
    )
    void api<T>(path, { signal: ctl.signal })
      .then((data) => {
        if (!ctl.signal.aborted) set({ path, data, loading: false })
      })
      .catch((error) => {
        if (!ctl.signal.aborted) set({ path, error, loading: false })
      })
    return () => ctl.abort()
  }, [path, revision])
  return {
    data: result.path === path ? result.data : undefined,
    loading: !!path && (result.path !== path || result.loading),
    error: result.path === path ? (result.error ?? null) : null,
    reload,
  }
}
