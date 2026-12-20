import { test } from 'node:test'
import assert from 'node:assert/strict'
import { allowance, csvValue, dayInZone, minor, nextReset, totals } from './logic.ts'

test('金额按币种最小单位转换，禁止不精确或无效输入', () => {
  assert.equal(minor('15', 'JPY'), '15')
  assert.equal(minor('0.01', 'USD'), '1')
  assert.equal(minor('0.099', 'KWD'), '99')
  assert.equal(minor('900719925474099.35', 'EUR'), '90071992547409935')
  assert.equal(minor('1.1', 'JPY'), null)
  assert.equal(minor('1', '...'), null)
  for (const v of ['0', '-3', '.1', 'NaN', '3e4', ' 10.5', '1.000', '0.00'])
    assert.equal(minor(v, 'USD'), null)
})
test('UTC 月末起订重置、到期边界和暂停不顺延', () => {
  const sub = {
    state: 'active' as const,
    starts_at: '2024-01-31T22:17:04Z',
    observed_at: '2024-02-09T09:12:09Z',
    expires_at: null,
    reset_rule: 'anniversary',
  }
  assert.equal(nextReset(sub), '2024-02-29T22:17:04.000Z')
  assert.equal(
    nextReset({ ...sub, state: 'paused', observed_at: '2024-02-29T22:17:04Z' }),
    '2024-03-31T22:17:04.000Z',
  )
  assert.equal(nextReset({ ...sub, expires_at: '2024-02-29T22:17:04Z' }), null)
  assert.equal(nextReset({ ...sub, reset_rule: 'calendar_month' }), '2024-03-01T00:00:00.000Z')
  assert.equal(nextReset({ ...sub, state: 'revoked' }), null)
  assert.equal(nextReset({ ...sub, reset_rule: 'none' }), null)
})
test('跨时区日期和多节点小时用量汇总不丢失 BIGINT 精度', () => {
  const row = {
    bucket: '2026-01-01T01:00:00Z',
    node_id: 'abc',
    upload_bytes: '9007199254740993',
    download_bytes: '2',
    charged_bytes: '12',
  }
  const values = [row, { ...row, node_id: 'other', upload_bytes: '2' }]
  assert.deepEqual(
    totals(values, (x) => dayInZone(x.bucket, 'America/New_York')),
    [{ key: '2025-12-31', up: 9007199254740995n, down: 4n, charged: 24n }],
  )
  assert.equal(dayInZone(row.bucket, 'Asia/Shanghai'), '2026-01-01')
  assert.equal(totals(values, (x) => x.node_id).length, 2)
})
test('叠加额度和超额进度上限', () => {
  assert.deepEqual(allowance({ used_bytes: '15', quota_bytes: '10', bonus_bytes: '10' }), {
    total: '20',
    fraction: 75,
  })
  assert.equal(allowance({ used_bytes: '15', quota_bytes: '10', bonus_bytes: '0' }).fraction, 100)
})
test('CSV 正确处理公式前缀和引号', () => {
  assert.equal(csvValue('=SUM("A")'), '"\'=SUM(""A"")"')
  assert.equal(csvValue('-10'), '"-10"')
  assert.equal(csvValue(' @name'), '"\' @name"')
})
