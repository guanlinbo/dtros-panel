import assert from 'node:assert/strict'
import test from 'node:test'
import { units, dayInZone, shiftDay, rangeOK, uuidOK, separated, masked, query } from './tools.ts'

test('财务金额按十进制字符串校验，不经过浮点数', () => {
  const d = new FormData()
  d.set('amount', '0922337203685477580')
  assert.equal(units(d, 'amount'), '922337203685477580')
  d.set('amount', '9223372036854775807')
  assert.equal(units(d, 'amount'), '9223372036854775807')
  for (const v of ['9223372036854775808', '0', '-2', '1.5', '1e3', '']) {
    d.set('amount', v)
    assert.throws(() => units(d, 'amount', true), RangeError)
  }
})
test('报表跨时区及含首尾日的日期边界', () => {
  const t = new Date('2024-03-01T00:00:00Z')
  assert.equal(dayInZone('America/Los_Angeles', t), '2024-02-29')
  assert.equal(dayInZone('Asia/Shanghai', t), '2024-03-01')
  assert.equal(shiftDay('2024-03-01', -1), '2024-02-29')
  assert.ok(rangeOK('2024-01-01', '2024-12-31'))
  assert.ok(!rangeOK('2024-01-01', '2025-01-01'))
  assert.ok(!rangeOK('2024-01-02', '2024-01-01'))
})
test('分页、标识和敏感文本', () => {
  assert.equal(
    query('/admin/users?status=active', { cursor: 'one+two', extra: '' }),
    '/admin/users?status=active&cursor=one%2Btwo',
  )
  assert.ok(uuidOK('11111111-1111-1111-1111-111111111111'))
  assert.ok(!uuidOK('foo?id=1'))
  assert.deepEqual(separated('one， two, two\nthree'), ['one', 'two', 'three'])
  assert.equal(masked('demo@example.test'), 'd•••@example.test')
})
