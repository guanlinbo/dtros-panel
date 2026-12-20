import { randomBytes } from 'node:crypto'
import { expect, type APIRequestContext, type Page } from '@playwright/test'
export function local(address: string) {
  const u = new URL(address)
  return u.protocol === 'http:' && ['localhost', '127.0.0.1', '[::1]'].includes(u.hostname)
}

export async function register(page: Page, request: APIRequestContext, mailpit: string) {
  const email = 'member-' + randomBytes(8).toString('hex') + '@example.test'
  const password = randomBytes(20).toString('base64url')
  await page.goto('/register')
  await page.locator('[name=email]').fill(email)
  const sent = page.waitForResponse((r) => r.url().endsWith('/api/v1/auth/code'))
  await page.getByRole('button', { name: '发送验证码' }).click()
  expect((await sent).status()).toBe(200)
  let code = ''
  await expect
    .poll(
      async () => {
        const data = (await (await request.get(mailpit + '/api/v1/messages')).json()) as {
          messages: { ID: string; To: { Address: string }[] }[]
        }
        const msg = data.messages.find((x) => x.To.some((t) => t.Address === email))
        if (!msg) return false
        const detail = (await (await request.get(mailpit + '/api/v1/message/' + msg.ID)).json()) as {
          Text: string
        }
        code = detail.Text.match(/\b\d{8}\b/)?.[0] ?? ''
        return code.length === 8
      },
      { timeout: 20000 },
    )
    .toBe(true)
  await page.locator('[name=code]').fill(code)
  await page.locator('[name=password]').fill(password)
  await page.locator('[name=confirm]').fill(password)
  await page.locator('form input[type=checkbox]').check()
  await page.locator('form button.primary').click()
  await expect(page).toHaveURL(/\/login/)
  return { email, password }
}
