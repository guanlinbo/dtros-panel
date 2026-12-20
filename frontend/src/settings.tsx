import { useRef, useState, type ReactNode, type FormEvent } from 'react'
import { QRCodeSVG } from 'qrcode.react'
import { api, clearSession, date, go, useData, useUI, type SiteInfo } from './core'
import { Code, OTP, Password, formData, google, passkey } from './auth'
import { DeviceRows, type LoginDevice } from './devices'
type Profile = { display_name: string; email: string; status: string; totp: boolean; created_at: string }
type Log = { id: string; source: string; success: boolean; created_at: string }
type Factor = { uri: string; challenge: string }
function Activity({ history = false }: { history?: boolean }) {
  const { t } = useUI()
  const [cursor, set] = useState<string[]>([])
  const suffix = cursor.length ? '?cursor=' + cursor.at(-1) : ''
  const devices = useData<LoginDevice[]>(history ? null : '/devices' + suffix)
  const events = useData<Log[]>(history ? '/user/login-history' + suffix : null)
  const q = history ? events : devices
  return (
    <section className={history ? 'card stack' : 'card stack device-sessions'}>
      <div className="row spread">
        <h2>{history ? t('登录历史', 'Sign-in history') : t('登录设备', 'Sign-in sessions')}</h2>
        <button disabled={q.loading} onClick={q.reload}>
          {t('刷新', 'Refresh')}
        </button>
      </div>
      {!history && (
        <p className="muted">
          {t(
            '这里管理面板登录会话。退出设备不会取消订阅授权。',
            'Manage your panel sessions here. Signing out leaves subscription access unchanged.',
          )}{' '}
          <a href="/app/devices">{t('查看订阅设备', 'Subscription devices')} →</a>
        </p>
      )}
      {q.error ? (
        <button onClick={q.reload}>
          {q.error.message} · {t('重试', 'Retry')}
        </button>
      ) : q.loading && !q.data ? (
        <div role="status">{t('加载中…', 'Loading…')}</div>
      ) : !q.data?.length ? (
        <p className="muted">{t('暂无记录', 'No records')}</p>
      ) : history ? (
        events.data?.map((item) => (
          <div className="row spread" key={item.id}>
            <span>
              {item.source} · {date(item.created_at)}
            </span>
            <span className={'badge ' + (item.success ? 'success' : 'warn')}>
              {item.success ? t('成功', 'Success') : t('失败', 'Failed')}
            </span>
          </div>
        ))
      ) : (
        <DeviceRows rows={devices.data ?? []} reload={devices.reload} loading={devices.loading} />
      )}
      <div className="actions">
        {cursor.length > 0 && (
          <button onClick={() => set(cursor.slice(0, -1))}>{t('上一页', 'Previous')}</button>
        )}
        {q.data?.length === 50 && (
          <button onClick={() => set([...cursor, q.data!.at(-1)!.id])}>{t('下一页', 'Next')}</button>
        )}
      </div>
    </section>
  )
}
export default function Settings() {
  const { t, toast, timezone, setTimezone } = useUI()
  const profile = useData<Profile>('/user/profile')
  const site = useData<SiteInfo>('/site')
  const identities = useData<{ id: string; provider: string }[]>('/user/identities')
  const [enroll, setEnroll] = useState<Factor>()
  const [recovery, backup] = useState<string[]>([])
  const [busy, setBusy] = useState(false)
  const [error, fail] = useState('')
  const [reveal, show] = useState(false)
  const alert = useRef<HTMLDivElement>(null)
  const p = profile.data
  if (profile.error)
    return (
      <button onClick={profile.reload}>
        {profile.error.message} · {t('重试', 'Retry')}
      </button>
    )
  if (!p) return <div className="loading">…</div>
  if (recovery.length)
    return (
      <section className="card stack">
        <h2>{t('请保存一次性恢复码', 'Save your recovery codes')}</h2>
        <p>
          {t(
            '仅显示一次。请离线保存，关闭后需要重新登录。',
            'Shown once. Store offline. Sign in again after closing.',
          )}
        </p>
        <div className="grid two">
          {recovery.map((code) => (
            <code key={code}>{code}</code>
          ))}
        </div>
        <button
          onClick={() => {
            clearSession('user')
            go('/login', true)
          }}
        >
          {t('已保存，重新登录', 'Saved. Sign in again')}
        </button>
      </section>
    )
  async function run(fn: () => Promise<void>) {
    if (busy) return
    setBusy(true)
    fail('')
    try {
      await fn()
    } catch (e) {
      fail((e as Error).message)
      requestAnimationFrame(() => alert.current?.scrollIntoView({ block: 'center' }))
    } finally {
      setBusy(false)
    }
  }
  const end = () => {
    toast(t('安全设置已更新，请重新登录', 'Security updated. Please sign in again.'))
    clearSession('user')
    go('/login', true)
  }
  const action = (title: string, path: string, fields?: ReactNode, other?: Record<string, string>) => (
    <details className="card" key={path + other?.identity_id}>
      <summary>{title}</summary>
      <form
        className="stack"
        onSubmit={(e: FormEvent<HTMLFormElement>) => {
          e.preventDefault()
          const f = formData(e.currentTarget)
          if (!confirm(title + '？')) return
          void run(async () => {
            if (path === 'passkey') {
              await passkey(true, { password: f.password, otp: f.otp || '' })
              identities.reload()
              toast(t('绑定成功', 'Linked'))
              return
            }
            if (path === '/user/totp/enable') {
              const codes = await api<string[]>(path, { body: { ...f, challenge: enroll?.challenge } })
              setEnroll(undefined)
              backup(codes)
              return
            }
            await api(path, {
              method: 'POST',
              body: path === '/auth/logout-all' ? undefined : { ...f, ...other },
            })
            end()
          })
        }}
      >
        {fields}
        {path !== '/auth/logout-all' && (
          <>
            <Password />
            <OTP required={path.includes('totp') || p?.totp} />
          </>
        )}
        <button className={path === '/user/close' ? 'danger' : 'primary'} disabled={busy}>
          {title}
        </button>
      </form>
    </details>
  )
  return (
    <div className="page">
      <h1>{t('个人设置', 'Settings')}</h1>
      {error && (
        <div className="error" ref={alert} role="alert">
          {error}
        </div>
      )}
      <section className="card stack">
        <div className="row spread">
          <h2>{t('个人资料', 'Profile')}</h2>
          <span className="badge success">{p.status}</span>
        </div>
        <div className="row">
          {reveal ? p.email : p.email.replace(/^(.).*@/, '$1***@')}
          <button onClick={() => show(!reveal)}>{reveal ? t('隐藏', 'Hide') : t('显示', 'Show')}</button>
        </div>
        <form
          className="grid two"
          onSubmit={(e) => {
            e.preventDefault()
            const body = formData(e.currentTarget)
            void run(async () => {
              await api('/user/profile', { method: 'PATCH', body })
              toast(t('已更新', 'Updated'))
              profile.reload()
            })
          }}
        >
          <label>
            {t('昵称', 'Display name')}
            <input name="display_name" defaultValue={p.display_name} required maxLength={120} />
          </label>
          <button className="primary" style={{ alignSelf: 'end' }} disabled={busy}>
            {t('保存资料', 'Save profile')}
          </button>
        </form>
        <label>
          {t('显示时区', 'Display timezone')}
          <select value={timezone} onChange={(e) => setTimezone(e.target.value)}>
            {Array.from(new Set([timezone, 'UTC', ...Intl.supportedValuesOf('timeZone')])).map((z) => (
              <option key={z}>{z}</option>
            ))}
          </select>
        </label>
      </section>
      <div className="grid two">
        <div className="stack">
          <h2>{t('登录与安全', 'Sign-in and security')}</h2>
          {action(
            t('修改密码', 'Change password'),
            '/user/password',
            <Password name="new_password" fresh />,
          )}
          {action(
            t('更换邮箱', 'Change email'),
            '/user/email',
            <>
              <label>
                {t('新邮箱', 'New email')}
                <input required name="email" type="email" maxLength={254} />
              </label>
              <Code purpose="change" />
            </>,
          )}
          {p.totp ? (
            action(t('关闭两步验证', 'Disable two-step verification'), '/user/totp/disable')
          ) : enroll ? (
            <section className="card stack">
              <QRCodeSVG value={enroll.uri} marginSize={4} />
              <p>
                {t(
                  '使用验证器扫描后，展开下方表单确认。',
                  'Scan with your authenticator, then confirm below.',
                )}
              </p>
              {action(t('验证动态码', 'Verify code'), '/user/totp/enable')}
              <button onClick={() => setEnroll(undefined)}>{t('取消', 'Cancel')}</button>
            </section>
          ) : (
            <button
              disabled={busy}
              onClick={() =>
                run(async () => setEnroll(await api<Factor>('/user/totp/begin', { method: 'POST' })))
              }
            >
              {t('开启两步验证', 'Enable two-step verification')}
            </button>
          )}
          {action(t('退出所有设备', 'Sign out everywhere'), '/auth/logout-all')}
        </div>
        <div className="stack">
          <h2>{t('第三方账号', 'Linked identities')}</h2>
          {identities.error && <button onClick={identities.reload}>{identities.error.message}</button>}
          {identities.data?.map((i) =>
            action(
              t('解除绑定 ', 'Unlink ') + i.provider,
              '/user/identities/unlink',
              <code>…{i.id.slice(-8)}</code>,
              { identity_id: i.id },
            ),
          )}
          {!identities.data?.some((i) => i.provider === 'google') && (
            <button
              disabled={busy || !site.data?.google_enabled}
              onClick={() => run(() => google(true))}
            >
              Google ·{' '}
              {site.data?.google_enabled ? t('绑定账号', 'Link account') : t('未配置', 'Unavailable')}
            </button>
          )}
          {window.PublicKeyCredential ? (
            action(t('添加 Passkey', 'Add passkey'), 'passkey')
          ) : (
            <p>Passkey · {t('当前环境不可用', 'Unavailable')}</p>
          )}
        </div>
      </div>
      <Activity />
      <Activity history />
      {action(
        t('注销账户', 'Close account'),
        '/user/close',
        <p>
          {t(
            '此操作不可撤消，将关闭账号并结束全部会话。',
            'This permanently closes the account and revokes all sessions.',
          )}
        </p>,
      )}
    </div>
  )
}
