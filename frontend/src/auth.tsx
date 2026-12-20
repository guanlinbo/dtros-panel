import { useEffect, useRef, useState, type FormEvent } from 'react'
import {
  ArrowRight,
  CheckCircle2,
  KeyRound,
  Moon,
  Sun,
  ShieldCheck,
  Mail,
  Eye,
  EyeOff,
} from 'lucide-react'
import type {
  PublicKeyCredentialCreationOptionsJSON,
  PublicKeyCredentialRequestOptionsJSON,
} from '@simplewebauthn/browser'
import {
  api,
  accept,
  go,
  useUI,
  useData,
  type SiteInfo,
  type Tokens,
  type Locale,
  ApiError,
} from './core'
import { safeNext } from './format'

const post = { method: 'POST' }
export const sessionHeaders = (remember: boolean) => ({
  'X-DTROS-Session': remember ? 'remember' : 'session',
})
export function Appearance() {
  const { locale, setLocale, theme, toggleTheme, t } = useUI()
  return (
    <div className="actions prefs">
      <select
        aria-label={t('语言', 'Language')}
        value={locale}
        onChange={(e) => setLocale(e.target.value as Locale)}
      >
        <option value="zh-CN">简体中文</option>
        <option value="zh-TW">繁體中文</option>
        <option value="en">English</option>
      </select>
      <button
        type="button"
        aria-label={t('切换主题', 'Toggle theme')}
        onClick={toggleTheme}
        className="icon-button"
      >
        {theme === 'light' ? <Moon /> : <Sun />}
      </button>
    </div>
  )
}
export function Password({ name = 'password', fresh = false }: { name?: string; fresh?: boolean }) {
  const { t } = useUI()
  const [visible, set] = useState(false)
  return (
    <label>
      {fresh ? t('新密码', 'New password') : t('密码', 'Password')}
      <div className="secret-field">
        <input
          name={name}
          type={visible ? 'text' : 'password'}
          required
          minLength={fresh ? 12 : 1}
          maxLength={256}
          autoComplete={fresh ? 'new-password' : 'current-password'}
          placeholder={
            fresh ? t('至少 12 个字符', 'At least 12 characters') : t('输入密码', 'Enter password')
          }
        />
        <button
          type="button"
          onClick={() => set(!visible)}
          aria-label={t('切换密码可见性', 'Toggle password visibility')}
        >
          {visible ? <EyeOff /> : <Eye />}
        </button>
      </div>
    </label>
  )
}
export function OTP({ required = false }: { required?: boolean }) {
  const { t } = useUI()
  return (
    <label>
      {t('动态码或恢复码', 'Authenticator or recovery code')}
      {!required && t('（已开启时填写）', ' (if enabled)')}
      <input
        name="otp"
        autoComplete="one-time-code"
        maxLength={22}
        pattern="([0-9]{6}|[A-Za-z0-9_\-]{22})"
        required={required}
      />
    </label>
  )
}
export function Code({ purpose }: { purpose: 'register' | 'reset' | 'change' }) {
  const { t, toast } = useUI()
  const [count, set] = useState(0)
  const [err, fail] = useState('')
  useEffect(() => {
    if (count > 0) {
      const h = setTimeout(() => set(count - 1), 1000)
      return () => clearTimeout(h)
    }
  }, [count])
  return (
    <label>
      {t('邮箱验证码', 'Email code')}
      <div className="code-field">
        <input
          name="code"
          placeholder={t('8 位数字', '8 digits')}
          required
          inputMode="numeric"
          pattern="[0-9]{8}"
          maxLength={8}
          autoComplete="one-time-code"
        />
        <button
          type="button"
          disabled={count > 0}
          onClick={async (e) => {
            const address = e.currentTarget.form?.elements.namedItem('email') as HTMLInputElement
            if (!address.reportValidity()) return
            set(60)
            fail('')
            try {
              await api(purpose === 'change' ? '/user/email/code' : '/auth/code', {
                body: { email: address.value, ...(purpose === 'change' ? {} : { purpose }) },
              })
              toast(t('请检查收件箱和垃圾邮件', 'Check your inbox or spam folder'))
            } catch (e) {
              fail((e as Error).message)
              if (!(e instanceof ApiError && e.status === 429)) set(0)
            }
          }}
        >
          {count ? count + 's' : t('发送验证码', 'Send code')}
        </button>
      </div>
      {err && <small role="alert">{err}</small>}
    </label>
  )
}
export async function google(bind: boolean, next = '/app', remember = false) {
  const info = await api<{ challenge: string; url: string }>(
    (bind ? '/user' : '/auth') + '/google/begin',
    post,
  )
  const dest = new URL(info.url)
  if (dest.protocol !== 'https:' || dest.hostname !== 'accounts.google.com')
    throw Error('Invalid Google endpoint')
  sessionStorage.setItem('oauth', JSON.stringify({ challenge: info.challenge, bind, next, remember }))
  location.assign(dest)
}
export async function passkey(
  bind: boolean,
  proof: { otp: string; password?: string },
  remember = false,
) {
  const lib = await import('@simplewebauthn/browser')
  const root = bind ? '/user/passkey' : '/auth/passkey'
  type Begin<T> = { challenge: string; options: { publicKey: T } }
  if (bind) {
    const r = await api<Begin<PublicKeyCredentialCreationOptionsJSON>>(root + '/begin', post)
    const credential = await lib.startRegistration({ optionsJSON: r.options.publicKey })
    await api(root + '/finish', { body: { ...proof, challenge: r.challenge, credential } })
    return
  }
  const r = await api<Begin<PublicKeyCredentialRequestOptionsJSON>>(root + '/begin', post)
  const credential = await lib.startAuthentication({ optionsJSON: r.options.publicKey })
  const token = await api<Tokens>(root + '/finish', {
    body: { otp: proof.otp, device: 'Web', challenge: r.challenge, credential },
    headers: sessionHeaders(remember),
  })
  accept('user', token, remember)
}
export function formData(form: HTMLFormElement) {
  return Object.fromEntries(Array.from(new FormData(form), ([key, v]) => [key, String(v)])) as Record<
    string,
    string
  >
}
export default function Auth({ path }: { path: string }) {
  const { t, toast } = useUI()
  const admin = path === '/admin/login',
    register = path === '/register',
    reset = path === '/reset' || path === '/forgot',
    waiting = path === '/pending',
    callback = path === '/auth/google/callback'
  const [params] = useState(() => new URLSearchParams(location.search))
  const [oauth] = useState(() =>
    callback
      ? (JSON.parse(sessionStorage.getItem('oauth') || 'null') as null | {
          challenge: string
          remember: boolean
          next: string
          bind: boolean
        })
      : null,
  )
  useEffect(() => {
    if (callback) history.replaceState(null, '', path)
  }, [callback, path])
  const next = safeNext(params.get('next'), admin)
  const info = useData<SiteInfo>('/site')
  const login = !register && !reset && !waiting && !callback
  const [remember, setRemember] = useState(false)
  const form = useRef<HTMLFormElement>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const [factor, showFactor] = useState(admin || callback)
  const title = admin
    ? t('管理员登录', 'Administrator sign in')
    : register
      ? t('创建账户', 'Create an account')
      : reset
        ? t('重置密码', 'Reset password')
        : waiting
          ? t('注册等待审核', 'Awaiting review')
          : callback
            ? t('确认 Google 身份', 'Confirm Google identity')
            : t('欢迎回来', 'Welcome back')
  const run = async (fn: () => Promise<void>) => {
    if (busy) return
    setBusy(true)
    setErr('')
    try {
      await fn()
    } catch (e) {
      if (e instanceof ApiError && e.status === 401 && !admin && login) {
        showFactor(true)
        setErr(
          t(
            '请检查密码和账号状态，已开启两步验证时请填写动态码或恢复码。',
            'Check your password and account status. Enter a two-step or recovery code if enabled.',
          ),
        )
      } else
        setErr(
          e instanceof DOMException
            ? t('验证未完成，请重试', 'Verification cancelled. Please retry.')
            : (e as Error).message,
        )
    } finally {
      setBusy(false)
    }
  }
  function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const f = formData(e.currentTarget)
    void run(async () => {
      if (callback) {
        if (!oauth || !params.get('code') || !params.get('state'))
          throw Error(t('回调已失效，请重新登录', 'Restart sign-in'))
        sessionStorage.removeItem('oauth')
        const result = await api<Tokens>((oauth.bind ? '/user' : '/auth') + '/google/finish', {
          headers: sessionHeaders(oauth.remember),
          body: {
            challenge: oauth.challenge,
            state: params.get('state'),
            code: params.get('code'),
            otp: f.otp || '',
            ...(oauth.bind ? { password: f.password } : { device: 'Web' }),
          },
        })
        if (!oauth.bind) accept('user', result, oauth.remember)
        go(oauth.bind ? '/app/settings' : safeNext(oauth.next), true)
        return
      }
      if (reset || register) {
        if (
          f.password !== f.confirm ||
          Array.from(f.password).length < 12 ||
          new TextEncoder().encode(f.password).length > 256
        )
          throw Error(
            t(
              '请确认两次密码相同，长度至少 12 个字符且不超过 256 字节',
              'Use matching passwords, at least 12 characters and at most 256 bytes.',
            ),
          )
        const status = await api<string>(register ? '/auth/register' : '/auth/reset', {
          body: {
            email: f.email,
            password: f.password,
            code: f.code,
            ...(register ? { invite: f.invite.trim() } : {}),
          },
        })
        if (status === 'pending') go('/pending')
        else {
          toast(t('操作成功，请登录', 'Success. Sign in to continue.'))
          go('/login?next=' + encodeURIComponent(next))
        }
        return
      }
      const token = await api<Tokens>(admin ? '/admin/auth/login' : '/auth/login', {
        headers: sessionHeaders(remember),
        body: { email: f.email, password: f.password, otp: f.otp || '', device: 'Web' },
      })
      accept(admin ? 'admin' : 'user', token, remember)
      go(next, true)
    })
  }
  return (
    <div className="auth-layout">
      <header>
        <a href="/" className="brand">
          <img src="/mark.svg" alt="" />
          {info.data?.name || 'DTROS'}
        </a>
        <Appearance />
      </header>
      <main className="auth-main">
        <section className="auth-art">
          <div className="orbit">
            <ShieldCheck size={68} />
          </div>
          <h2>
            {admin
              ? t('独立的管理工作区', 'Dedicated admin workspace')
              : t('随时掌握你的连接', 'Stay in control of your connections')}
          </h2>
          <p>
            {admin
              ? t('管理路由、订阅和团队权限。', 'Manage routing, subscriptions and permissions.')
              : t(
                  '一个账户，管理你的订阅、设备和账单。',
                  'Your subscriptions, devices and billing in one place.',
                )}
          </p>
        </section>
        <form ref={form} className="stack auth-form" onSubmit={submit}>
          <div>
            <h1>{title}</h1>
            <p className="muted">
              {admin
                ? t('使用管理员凭证与动态码', 'Use administrator credentials and a one-time code')
                : register
                  ? t('请使用可接收验证码的邮箱', 'Use an email that can receive verification codes')
                  : waiting
                    ? t('审核通过后即可登录', 'You can sign in once approved.')
                    : reset
                      ? t('使用邮箱验证码设置新密码', 'Set a new password with an email code')
                      : callback
                        ? t('请继续验证身份', 'Complete identity verification')
                        : t('登录你的用户中心', 'Sign in to your workspace')}
            </p>
          </div>
          {!waiting && (
            <>
              {!callback && (
                <label>
                  {t('邮箱', 'Email')}
                  <input
                    type="email"
                    autoComplete="username"
                    name="email"
                    required
                    maxLength={254}
                    placeholder="name@example.com"
                  />
                </label>
              )}
              {(reset || register) && <Code purpose={register ? 'register' : 'reset'} />}
              {(!callback || oauth?.bind) && <Password fresh={reset || register} />}
              {(register || reset) && (
                <label>
                  {t('确认密码', 'Confirm password')}
                  <input name="confirm" type="password" autoComplete="new-password" required />
                </label>
              )}
              {register && (
                <>
                  <label>
                    {t('邀请码', 'Invitation code')}
                    <input name="invite" maxLength={128} defaultValue={params.get('invite') || ''} />
                  </label>
                  <label className="check">
                    <input required type="checkbox" />
                    {t('我同意', 'I agree to')}{' '}
                    <a href="/terms" target="_blank">
                      {t('服务条款', 'Terms')}
                    </a>{' '}
                    ·{' '}
                    <a href="/privacy" target="_blank">
                      {t('隐私政策', 'Privacy')}
                    </a>
                  </label>
                </>
              )}
              {factor && <OTP required={admin} />}
              {login && (
                <div className="row spread">
                  <label className="check">
                    <input
                      type="checkbox"
                      checked={remember}
                      onChange={(e) => setRemember(e.target.checked)}
                    />
                    {t('记住登录', 'Remember me')}
                  </label>
                  {!admin && <a href="/forgot">{t('忘记密码？', 'Forgot password?')}</a>}
                </div>
              )}
              {err && (
                <div role="alert" className="error">
                  {err}
                </div>
              )}
              <button disabled={busy} className="primary">
                {busy
                  ? '…'
                  : register
                    ? t('注册', 'Register')
                    : reset
                      ? t('重置密码', 'Reset password')
                      : callback
                        ? t('继续', 'Continue')
                        : t('登录', 'Sign in')}
                <ArrowRight />
              </button>
              {login && !admin && (
                <>
                  <button type="button" className="ghost" onClick={() => showFactor(!factor)}>
                    <KeyRound />
                    {t('两步验证或恢复码', 'Two-step verification or recovery code')}
                  </button>
                  <div className="grid two">
                    <button
                      type="button"
                      disabled={busy || !window.PublicKeyCredential}
                      onClick={() =>
                        run(async () => {
                          await passkey(
                            false,
                            { otp: String(new FormData(form.current!).get('otp') || '') },
                            remember,
                          )
                          go(next, true)
                        })
                      }
                    >
                      <ShieldCheck />
                      Passkey
                    </button>
                    <button
                      type="button"
                      disabled={busy || !info.data?.google_enabled}
                      onClick={() => run(() => google(false, next, remember))}
                    >
                      Google {!info.data?.google_enabled && t('未配置', 'unavailable')}
                    </button>
                  </div>
                  <a href={'/register?next=' + encodeURIComponent(next)}>
                    <Mail />
                    {t('使用邮箱注册', 'Register by email')}
                  </a>
                </>
              )}
            </>
          )}
          {waiting && <CheckCircle2 />}
          {!login && <a href="/login">{t('返回登录', 'Back to sign in')}</a>}
        </form>
      </main>
    </div>
  )
}
