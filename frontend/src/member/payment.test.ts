import { test } from 'node:test'
import assert from 'node:assert/strict'
import { nextCheck, refundStatus, timeRemaining, serverOffset } from './payment.ts'

const now = Date.parse('2026-01-01T00:00:00Z')
const pending = { state: 'pending', kind: 'purchase', expires_at: '2026-01-01T00:00:05Z' } as const
const closed = { id: 'ticket', state: 'closed', created_at: '2026-01-01T00:00:00Z' }
const open = { ...closed, id: 'latest', state: 'waiting' }

test('工单关闭不能确认退款，只有真实订单状态决定结果', () => {
  const o = { ...pending, state: 'completed' } as const
  assert.equal(refundStatus(o, []), 'eligible')
  assert.equal(refundStatus(o, [closed]), 'closed')
  assert.equal(refundStatus(o, [closed, open]), 'review')
  assert.equal(refundStatus({ ...o, state: 'refunded' }, [open]), 'refunded')
  assert.equal(refundStatus({ ...o, state: 'refunding' }, [closed]), 'refunding')
  assert.equal(refundStatus({ ...o, kind: 'deposit' }, []), 'none')
  assert.equal(refundStatus(pending, [open]), 'none')
})
test('倒计时遵循服务器时钟，到期只停止付款并继续向服务端确认', () => {
  const skew = serverOffset(new Date(now).toUTCString(), now + 60000)
  assert.equal(skew, -60000)
  assert.equal(serverOffset(null, now), 0)
  assert.equal(timeRemaining(pending.expires_at, now + 60000 + skew), 5)
  assert.equal(timeRemaining(pending.expires_at, now + 4999), 1)
  assert.equal(timeRemaining(pending.expires_at, now + 5000), 0)
  assert.equal(timeRemaining('invalid', now), 0)
  assert.equal(nextCheck(pending, [], now), 5200)
  assert.equal(nextCheck(pending, [], now + 5000), 10000)
  assert.equal(nextCheck({ ...pending, state: 'paying' }, [], now - 50000), 10000)
})
test('只轮询待付款、履约和退款流程，终态停止', () => {
  for (const state of ['failed', 'cancelled', 'expired', 'refunded', 'completed'] as const)
    assert.equal(nextCheck({ ...pending, state }, [closed], now), null)
  for (const state of ['paid', 'fulfilling', 'refunding'] as const)
    assert.equal(nextCheck({ ...pending, state }, [], now), 10000)
  assert.equal(nextCheck({ ...pending, state: 'completed' }, [open], now), 30000)
})
