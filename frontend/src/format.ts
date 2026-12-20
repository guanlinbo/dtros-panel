export type Locale = 'zh-CN' | 'zh-TW' | 'en'
export function fixedMoney(raw: string | number, currency: string, locale: Locale) {
  if (!/^-?\d+$/.test(String(raw)) || !/^\w{3}$/.test(currency)) return '—'
  try {
    const n = BigInt(raw),
      fmt = new Intl.NumberFormat(locale, { style: 'currency', currency })
    const places = fmt.resolvedOptions().maximumFractionDigits ?? 2
    const scale = 10n ** BigInt(places)
    const abs = n < 0n ? -n : n
    return (
      (n < 0n ? '−' : '') +
      fmt
        .formatToParts(abs / scale)
        .map((p) => (p.type === 'fraction' ? String(abs % scale).padStart(places, '0') : p.value))
        .join('')
    )
  } catch {
    return '—'
  }
}
export function scaled(value: string | number, base: number, units: string[], locale: Locale) {
  let n = Number(value)
  if (!Number.isFinite(n)) return '—'
  let i = 0
  while (Math.abs(n) >= base && i < units.length - 1) {
    n /= base
    i++
  }
  return new Intl.NumberFormat(locale, { maximumFractionDigits: 2 }).format(n) + ' ' + units[i]
}
export function safeNext(path: string | null, admin = false) {
  const fallback = admin ? '/admin' : '/app'
  if (!path || !path.startsWith('/') || path.startsWith('//') || path.includes('\\')) return fallback
  try {
    const url = new URL(path, 'https://dtros.invalid')
    if (
      url.origin !== 'https://dtros.invalid' ||
      !(admin ? /^\/admin(?:\/|$)/ : /^\/(app|pay)(?:\/|$)/).test(url.pathname)
    )
      return fallback
    return url.pathname + url.search
  } catch {
    return fallback
  }
}
