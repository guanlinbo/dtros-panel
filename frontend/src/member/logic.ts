import type { components } from '../schema'

export type Schema = components['schemas']
export type Data<K extends keyof Schema> = Schema[K] extends { data: infer V } ? V : never
export type Plan = Data<'CatalogResult'>[number]
export type Sub = Data<'SubscriptionResult'>
export type Order = Data<'OrderResult'>
export type Usage = Data<'UsageResult'>[number]
export type Device = Extract<Data<'SubscriptionHistoryResult'>[number], { revoked_at: unknown }>
export type Translate = (cn: string, en: string, tw?: string) => string

export function period(t: Translate, p: { period: string; period_count: number }) {
  const n = p.period_count
  if (p.period === 'month') return n + t(' 个月', ' mo', ' 個月')
  if (p.period === 'trial') return n + t(' 天试用', ' day trial', ' 天試用')
  if (p.period === 'day') return n + t(' 天', ' days', ' 天')
  if (p.period === 'pack') return t('流量包', 'Data pack')
  return t('不限时', 'No expiry', '不限時')
}

export function minor(raw: string, currency: string): string | null {
  if (!/^[A-Z]{3}$/.test(currency) || !/^\d{1,15}(\.\d{1,6})?$/.test(raw)) return null
  const decimals =
    new Intl.NumberFormat('en', { style: 'currency', currency }).resolvedOptions()
      .maximumFractionDigits ?? 2
  const [whole, part = ''] = raw.split('.')
  if (part.length > decimals) return null
  const amount = BigInt(whole + part.padEnd(decimals, '0'))
  return amount <= 0n ? null : String(amount)
}

export function allowance(s: Pick<Sub, 'used_bytes' | 'quota_bytes' | 'bonus_bytes'>) {
  const total = BigInt(s.quota_bytes) + BigInt(s.bonus_bytes)
  const fraction = total ? Math.min(100, Number((1000n * BigInt(s.used_bytes)) / total) / 10) : 0
  return { total: String(total), fraction }
}

// 按 UTC 起始日计算，月末截断不改变后续月份锚点。到期日不显示为下一次重置。
export function nextReset(
  s: Pick<Sub, 'reset_rule' | 'state' | 'starts_at' | 'expires_at' | 'observed_at'>,
) {
  if (s.reset_rule === 'none' || !['active', 'paused'].includes(s.state)) return null
  const start = new Date(s.starts_at),
    now = new Date(s.observed_at)
  function anchor(offset: number) {
    const y = now.getUTCFullYear(),
      m = now.getUTCMonth() + offset
    if (s.reset_rule === 'calendar_month') return Date.UTC(y, m, 1)
    const last = new Date(Date.UTC(y, m + 1, 0)).getUTCDate()
    return Date.UTC(
      y,
      m,
      Math.min(start.getUTCDate(), last),
      start.getUTCHours(),
      start.getUTCMinutes(),
      start.getUTCSeconds(),
      start.getUTCMilliseconds(),
    )
  }
  const next = anchor(0) > now.getTime() ? anchor(0) : anchor(1)
  return s.expires_at && Date.parse(s.expires_at) <= next ? null : new Date(next).toISOString()
}

export function totals(rows: Usage[], axis: (r: Usage) => string) {
  const m = new Map<string, { key: string; up: bigint; down: bigint; charged: bigint }>()
  for (const r of rows) {
    const key = axis(r),
      v = m.get(key) ?? { key, up: 0n, down: 0n, charged: 0n }
    v.up += BigInt(r.upload_bytes)
    v.down += BigInt(r.download_bytes)
    v.charged += BigInt(r.charged_bytes)
    m.set(key, v)
  }
  return [...m.values()].sort((a, b) => a.key.localeCompare(b.key))
}

export function dayInZone(iso: string, timeZone: string) {
  const parts = new Intl.DateTimeFormat('en-CA', {
    timeZone,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  }).formatToParts(new Date(iso))
  return ['year', 'month', 'day'].map((key) => parts.find((p) => p.type === key)?.value).join('-')
}

export function csvValue(s: string) {
  const safe = /^[\s]*[=+@-]/.test(s) && !/^-?\d+$/.test(s) ? "'" + s : s
  return '"' + safe.replaceAll('"', '""') + '"'
}
