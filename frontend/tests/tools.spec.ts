import { createHmac, randomBytes } from 'node:crypto'
import { readFile } from 'node:fs/promises'
import { test, expect, type Page } from '@playwright/test'

import { register, local } from './account'
// 兑换码、调账、代建用户与人工补单的浏览器验收（决策 0016、0017）。
// 只在隔离环境运行：需要一次性测试管理员的邮箱、密码与 TOTP 密钥，测试会写账本和审计。
test.use({ trace: 'off', video: 'off', screenshot: 'off' })

function totp(secret: string, step: number) {
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'
  let bits = ''
  for (const c of secret.replace(/=+$/, '')) bits += alphabet.indexOf(c).toString(2).padStart(5, '0')
  const key = Buffer.from(bits.match(/.{8}/g)!.map((b) => parseInt(b, 2)))
  const msg = Buffer.alloc(8)
  msg.writeBigUInt64BE(BigInt(step))
  const d = createHmac('sha1', key).update(msg).digest()
  const o = d[d.length - 1] & 15
  return String((d.readUInt32BE(o) & 0x7fffffff) % 1000000).padStart(6, '0')
}

// 同一时间步的动态码不可重用，每次管理操作等到新的时间步；首次也等待，避免与上一次运行或建号用的码同步。
let lastStep = Math.floor(Date.now() / 30000)
async function otp(secret: string) {
  while (Math.floor(Date.now() / 30000) <= lastStep) await new Promise((r) => setTimeout(r, 1000))
  lastStep = Math.floor(Date.now() / 30000)
  return totp(secret, lastStep)
}

const localTime = (ms: number) => {
  const d = new Date(ms - new Date().getTimezoneOffset() * 60000)
  return d.toISOString().slice(0, 16)
}

async function submitModal(page: Page, secret: string) {
  const dialog = page.locator('dialog[open]')
  const title = await dialog.getAttribute('aria-label')
  await dialog.locator('[name=otp]').fill(await otp(secret))
  await dialog.locator('button[type=submit]').click()
  await expect(page.locator(`dialog[open][aria-label="${title}"]`)).toHaveCount(0)
}

test('兑换码、代建用户、调账与人工补单', async ({ browser, baseURL, request }) => {
  const inbox = process.env.DTROS_MAILPIT
  const {
    DTROS_E2E_ADMIN_EMAIL: email,
    DTROS_E2E_ADMIN_PASSWORD: password,
    DTROS_E2E_ADMIN_TOTP: secret,
  } = process.env
  test.skip(!inbox || !email || !password || !secret, '仅在隔离环境使用一次性测试管理员')
  if (!inbox || !baseURL || !local(inbox) || !local(baseURL))
    throw Error('Local test endpoints required')
  test.setTimeout(600000)
  const problems: string[] = []
  const watch = (p: Page, who: string) => {
    p.setDefaultTimeout(15000)
    p.on('pageerror', (e) => problems.push(who + ' page ' + e.name))
    p.on('console', (m) => {
      if (m.type() === 'error') problems.push(who + ' console ' + m.text().slice(0, 90))
    })
    p.on('dialog', (d) => d.accept())
  }
  const memberPage = await (await browser.newContext({ locale: 'zh-CN' })).newPage()
  const adminContext = await browser.newContext({ locale: 'zh-CN', acceptDownloads: true })
  const admin = await adminContext.newPage()
  watch(memberPage, 'member')
  watch(admin, 'admin')

  // 会员注册，另以 API 登录取 ID 并建一张待付充值单供人工补单。
  const member = await register(memberPage, request, inbox)
  const login = await (await request.post('/api/v1/auth/login', { data: member })).json()
  const auth = { Authorization: 'Bearer ' + login.data.access_token }
  const deposit = (
    await (
      await request.post('/api/v1/wallet/deposits', {
        headers: { ...auth, 'Idempotency-Key': 'e2e-' + randomBytes(8).toString('hex') },
        data: { amount: '700', currency: 'USD' },
      })
    ).json()
  ).data

  await admin.goto('/admin/login')
  await admin.locator('[name=email]').fill(email!)
  await admin.locator('[name=password]').fill(password!)
  await admin.locator('[name=otp]').fill(await otp(secret!))
  await admin.locator('form button.primary').click()
  await expect(admin).toHaveURL(/\/admin(\?.*)?$/)

  await test.step('生成余额兑换码并导出 CSV', async () => {
    await admin.goto('/admin/marketing')
    await admin.getByRole('button', { name: '批量生成' }).click()
    const d = admin.locator('dialog[open]')
    await d.locator('[name=name]').fill('e2e ' + randomBytes(3).toString('hex'))
    await d.locator('select').first().selectOption('balance')
    await d.locator('[name=amount]').fill('1500')
    await d.locator('[name=currency]').fill('USD')
    await d.locator('[name=count]').fill('2')
    await d.locator('[name=starts]').fill(localTime(Date.now() - 120000))
    await d.locator('[name=ends]').fill(localTime(Date.now() + 86400000))
    await submitModal(admin, secret!)
  })
  const shown = admin.locator('dialog[open] textarea')
  await expect(shown).toBeVisible()
  const codes = (await shown.inputValue()).split('\n')
  expect(codes).toHaveLength(2)
  for (const c of codes) expect(c).toMatch(/^[A-Z2-7]{5}(-[A-Z2-7]{5}){3}$/)
  const download = admin.waitForEvent('download')
  await admin.getByRole('button', { name: '导出 CSV' }).click()
  const csv = await readFile(await (await download).path(), 'utf8')
  expect(csv).toContain(codes[0])
  expect(csv).toContain(codes[1])
  await admin.keyboard.press('Escape')

  await test.step('会员在钱包页兑换，重复兑换提示已用完', async () => {
    await memberPage.goto('/app/wallet')
    await expect(memberPage).toHaveURL(/\/login/)
    await memberPage.locator('[name=email]').fill(member.email)
    await memberPage.locator('[name=password]').fill(member.password)
    await memberPage.locator('form button.primary').click()
    await expect(memberPage).toHaveURL(/\/app\/wallet/)
    const form = memberPage.locator('form', {
      has: memberPage.getByPlaceholder('XXXXX-XXXXX-XXXXX-XXXXX'),
    })
    await form.getByPlaceholder('XXXXX-XXXXX-XXXXX-XXXXX').fill(codes[0].toLowerCase())
    await form.getByRole('button', { name: '兑换' }).click()
    await expect(memberPage.getByText(/兑换成功/)).toBeVisible()
    await form.getByPlaceholder('XXXXX-XXXXX-XXXXX-XXXXX').fill(codes[0])
    await form.getByRole('button', { name: '兑换' }).click()
    await expect(form.getByText('兑换码已被用完')).toBeVisible()
  })

  await test.step('用户详情：编辑资料与调整余额', async () => {
    // 资料接口不返回用户 ID，按运营方式在用户列表按邮箱筛选后进入详情。
    await admin.goto('/admin/users')
    await admin.locator('main input[type=search]').fill(member.email)
    await admin.getByRole('link', { name: '详情' }).click()
    await expect(admin.getByRole('heading', { name: '用户详情' })).toBeVisible()
    await admin.getByRole('button', { name: '编辑资料' }).click()
    await admin.locator('dialog[open] [name=display_name]').fill('E2E Member')
    await submitModal(admin, secret!)
    await expect(admin.getByRole('heading', { name: 'E2E Member' })).toBeVisible()
    await admin.getByRole('button', { name: '调整余额' }).click()
    await admin.locator('dialog[open] [name=amount]').fill('500')
    await admin.locator('dialog[open] [name=reason]').fill('e2e goodwill')
    await submitModal(admin, secret!)
  })

  await test.step('财务：人工补单', async () => {
    await admin.goto('/admin/finance')
    await admin.getByRole('button', { name: deposit.number }).click()
    await admin.locator('dialog[open]').getByRole('button', { name: '人工补单' }).click()
    await admin.locator('dialog[open] [name=reason]').fill('e2e bank transfer')
    await submitModal(admin, secret!)
  })

  await test.step('用户管理：代建用户', async () => {
    await admin.goto('/admin/users')
    await admin.getByRole('button', { name: '新建用户' }).click()
    await admin
      .locator('dialog[open] [name=email]')
      .fill('made-' + randomBytes(6).toString('hex') + '@example.test')
    await submitModal(admin, secret!)
  })

  // 1500 兑换 + 500 调账 + 700 补单充值。
  const wallet = (await (await request.get('/api/v1/wallet', { headers: auth })).json()).data
  expect(wallet).toEqual([{ currency: 'USD', available: '2700' }])
  const order = (await (await request.get('/api/v1/orders/' + deposit.id, { headers: auth })).json())
    .data
  expect(order.state).toBe('completed')
  // 重复兑换故意触发的 409 会被浏览器记为资源加载失败，只允许这一条。
  expect(problems).toEqual([
    'member console Failed to load resource: the server responded with a status of 409 (Conflict)',
  ])
})
