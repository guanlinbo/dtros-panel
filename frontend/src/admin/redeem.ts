// 兑换码的纯函数：CSV 导出与金额/流量换算，不访问网络。

/** 单元格加引号并转义；以 = + - @ 开头的值前置单引号，防止表格软件把它当公式执行。 */
function cell(v: string) {
  const safe = /^[=+\-@\t\r]/.test(v) ? "'" + v : v
  return '"' + safe.replace(/"/g, '""') + '"'
}

/** 生成兑换码 CSV。明文只在生成响应里出现一次，因此只能在生成成功后立即导出。 */
export function redeemCSV(
  batch: { id: string; name: string; kind: string; amount: string; currency?: string },
  codes: string[],
) {
  const head = ['batch_id', 'batch_name', 'kind', 'amount', 'currency', 'code']
  const rows = codes.map((c) => [
    batch.id,
    batch.name,
    batch.kind,
    batch.amount,
    batch.currency ?? '',
    c,
  ])
  return '\ufeff' + [head, ...rows].map((r) => r.map(cell).join(',')).join('\r\n') + '\r\n'
}

/** 把 GiB 小数换算成 Byte 整数字符串；不是正数时返回空串。 */
export function gib(v: string) {
  if (!/^\d{1,7}(\.\d{1,3})?$/.test(v.trim())) return ''
  const [i, f = ''] = v.trim().split('.')
  const n = ((BigInt(i) * 1000n + BigInt(f.padEnd(3, '0'))) * 1073741824n) / 1000n
  return n > 0n ? n.toString() : ''
}
