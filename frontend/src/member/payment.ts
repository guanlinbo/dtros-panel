import type { Data, Order } from './logic'

// 每个退款工单都由后端校验订单归属。禁止按标题、时间或金额猜测关联。
export type Summary = Data<'OrderSummaryResult'>
export type RefundTicket = Summary['refund_tickets'][number]

export function refundStatus(order: Pick<Order, 'kind' | 'state'>, tickets: RefundTicket[]) {
  if (order.kind === 'deposit') return 'none'
  if (order.state === 'refunded' || order.state === 'refunding') return order.state
  if (order.state !== 'completed') return 'none'
  if (tickets.some((x) => x.state !== 'closed')) return 'review'
  return tickets.length ? 'closed' : 'eligible'
}

export function timeRemaining(expires: string, now: number) {
  const deadline = Date.parse(expires)
  if (!Number.isFinite(deadline)) return 0
  return Math.max(0, Math.ceil((deadline - now) / 1000))
}

export function nextCheck(
  o: Pick<Order, 'kind' | 'state' | 'expires_at'>,
  tickets: RefundTicket[],
  now: number,
) {
  if (o.state === 'pending' || o.state === 'paying') {
    const ms = Date.parse(o.expires_at) - now
    return ms > 0 ? Math.min(10000, Math.ceil(ms) + 200) : 10000
  }
  if (['paid', 'fulfilling', 'refunding'].includes(o.state)) return 10000
  return refundStatus(o, tickets) === 'review' ? 30000 : null
}

export function serverOffset(header: string | null, now: number) {
  const value = Date.parse(header ?? '')
  return Number.isFinite(value) ? value - now : 0
}
