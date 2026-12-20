import type { components } from '../schema'
export type Schema = components['schemas']
export type Result<K extends keyof Schema> = Schema[K] extends { data: infer T } ? T : never
export type User = { id: string; email: string; permissions: string[] }
export type Order = {
  id: string
  number: string
  user_id: string
  state: string
  kind: string
  amount: string
  currency: string
  created_at: string
  expires_at: string
}
export type Sub = {
  id: string
  user_id: string
  version_id: string
  name: string
  state: string
  starts_at: string
  expires_at: string | null
  auto_renew: boolean
}
export type T = (cn: string, en: string, tw?: string) => string
export const uuid = '[a-fA-F0-9]{8}(-[a-fA-F0-9]{4}){3}-[a-fA-F0-9]{12}'
export const uuidOK = (v: string) => new RegExp('^' + uuid + '$').test(v)
export function query(path: string, values: Record<string, string>) {
  const q = new URLSearchParams()
  for (const [key, value] of Object.entries(values)) if (value) q.set(key, value)
  return path + (q.size ? (path.includes('?') ? '&' : '?') + q.toString() : '')
}
export function dayInZone(timezone: string, now = new Date()) {
  const fmt = new Intl.DateTimeFormat('en-CA', {
    timeZone: timezone,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  })
  const parts = Object.fromEntries(fmt.formatToParts(now).map((p) => [p.type, p.value]))
  return [parts.year, parts.month, parts.day].join('-')
}
export const shiftDay = (day: string, offset: number) =>
  new Date(Date.parse(day + 'T00:00:00Z') + offset * 86400000).toISOString().slice(0, 10)
export function rangeOK(from: string, to: string) {
  const diff = Date.parse(to) - Date.parse(from)
  return diff >= 0 && diff <= 365 * 86400000
}
export const value = (data: FormData, key: string) => String(data.get(key) ?? '').trim()
export function numberValue(data: FormData, key: string) {
  const n = Number(value(data, key))
  if (!Number.isSafeInteger(n)) throw new RangeError(key)
  return n
}
export function units(data: FormData, key: string, positive = false) {
  const v = value(data, key)
  if (!/^[0-9]{1,19}$/.test(v) || BigInt(v) > 9223372036854775807n || (positive && BigInt(v) === 0n))
    throw new RangeError(key)
  return BigInt(v).toString()
}
export function separated(v: string) {
  return [
    ...new Set(
      v
        .split(/[,，\n]+/)
        .map((e) => e.trim())
        .filter(Boolean),
    ),
  ]
}
export function saveAs(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  window.setTimeout(() => URL.revokeObjectURL(url), 30000)
}
export function masked(v: string) {
  const [name, domain] = v.split('@')
  return domain ? name.slice(0, 1) + '•••@' + domain : v.slice(0, 3) + '•••' + v.slice(-3)
}
const words: Record<string, [string, string, string]> = {
  active: ['有效', 'Active', '有效'],
  pending: ['待处理', 'Pending', '待處理'],
  closed: ['已关闭', 'Closed', '已關閉'],
  banned: ['已封禁', 'Banned', '已封禁'],
  open: ['待回复', 'Open', '待回覆'],
  waiting: ['待用户回复', 'Waiting', '待用戶回覆'],
  paused: ['已暂停', 'Paused', '已暫停'],
  expired: ['已过期', 'Expired', '已過期'],
  revoked: ['已撤销', 'Revoked', '已撤銷'],
  paid: ['已付款', 'Paid', '已付款'],
  approved: ['已批准', 'Approved', '已批准'],
  rejected: ['已拒绝', 'Rejected', '已拒絕'],
  completed: ['已完成', 'Completed', '已完成'],
  cancelled: ['已取消', 'Cancelled', '已取消'],
  paying: ['支付中', 'Paying', '支付中'],
  refunded: ['已退款', 'Refunded', '已退款'],
  refunding: ['退款中', 'Refunding', '退款中'],
  fulfilling: ['履约中', 'Fulfilling', '履約中'],
  failed: ['失败', 'Failed', '失敗'],
  sent: ['已发送', 'Sent', '已發送'],
  online: ['在线', 'Online', '在線'],
  offline: ['离线', 'Offline', '離線'],
  maintenance: ['维护中', 'Maintenance', '維護中'],
  low: ['低', 'Low', '低'],
  normal: ['正常', 'Normal', '正常'],
  high: ['高', 'High', '高'],
  available: ['可用', 'Available', '可用'],
  frozen: ['冻结', 'Frozen', '凍結'],
  commission: ['佣金', 'Commission', '佣金'],
  settled: ['已结算', 'Settled', '已結算'],
  reversed: ['已冲正', 'Reversed', '已沖正'],
  purchase: ['购买', 'Purchase', '購買'],
  renew: ['续费', 'Renewal', '續費'],
  upgrade: ['升级', 'Upgrade', '升級'],
  downgrade: ['降级', 'Downgrade', '降級'],
  deposit: ['充值', 'Deposit', '儲值'],
  pack: ['流量包', 'Data pack', '流量包'],
  month: ['月', 'Months', '月'],
  day: ['天', 'Days', '天'],
  trial: ['试用', 'Trial', '試用'],
  unlimited: ['不限时', 'No expiry', '不限時'],
  grant: ['授权', 'Grant', '授權'],
  revoke: ['撤销', 'Revoke', '撤銷'],
  ban: ['封禁', 'Ban', '封禁'],
  unban: ['解封', 'Unban', '解封'],
  approve: ['批准', 'Approve', '批准'],
  reject: ['拒绝', 'Reject', '拒絕'],
  pay: ['确认已打款', 'Record payout', '確認已打款'],
  inbox: ['站内信', 'Inbox', '站內信'],
  email: ['邮件', 'Email', '郵件'],
  resolved: ['已处理', 'Resolved', '已處理'],
  unresolved: ['待处理', 'Unresolved', '待處理'],
  running: ['运行中', 'Running', '執行中'],
  scheduled: ['已计划', 'Scheduled', '已排程'],
  retryable: ['待重试', 'Retry', '待重試'],
  discarded: ['已丢弃', 'Discarded', '已捨棄'],
}
export const label = (t: T, v: string) => (words[v] ? t(...words[v]) : v)
