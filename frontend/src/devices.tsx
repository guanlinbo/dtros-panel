import { useEffect, useId, useRef, useState } from 'react'
import { Laptop, LogOut, Pencil, ShieldCheck, ShieldOff, Unlink } from 'lucide-react'
import { api, date, logout, session, useUI } from './core'
import type { Data, Device } from './member/logic'
import './devices.css'

export type LoginDevice = Data<'DevicesResult'>[number]
type Entry = LoginDevice | Device

function isSession(row: Entry): row is LoginDevice {
  return 'expires_at' in row
}

function isCurrent(row: Entry) {
  return isSession(row) && row.id === session('user')?.session_id
}

function name(row: Entry) {
  return row.device_label?.trim() || '…' + row.id.slice(-8)
}

function RenameDialog({
  row,
  endpoint,
  close,
  saved,
}: {
  row: Entry
  endpoint: string
  close: () => void
  saved: () => void
}) {
  const { t, toast } = useUI()
  const title = useId()
  const hint = useId()
  const dialog = useRef<HTMLDialogElement>(null)
  const lock = useRef(false)
  const [busy, setBusy] = useState(false)
  const [error, fail] = useState('')
  const [value, change] = useState(row.device_label || '')
  const label = value.trim()
  const bytes = new TextEncoder().encode(label).length
  const invalid = !bytes || bytes > 100 || /\p{Cc}/u.test(label)
  useEffect(() => {
    const el = dialog.current!
    el.showModal()
    el.querySelector('input')?.select()
    return () => el.close()
  }, [])
  return (
    <dialog
      className="device-dialog"
      ref={dialog}
      aria-labelledby={title}
      onCancel={(e) => {
        e.preventDefault()
        if (!lock.current) close()
      }}
    >
      <form
        className="stack"
        onSubmit={async (e) => {
          e.preventDefault()
          if (lock.current || invalid || label === row.device_label) return
          lock.current = true
          setBusy(true)
          fail('')
          try {
            await api(endpoint + '/' + row.id, { method: 'PATCH', body: { device_label: label } })
            toast(t('设备名称已更新', 'Device renamed'))
            close()
            saved()
          } catch (e) {
            fail((e as Error).message)
          } finally {
            lock.current = false
            setBusy(false)
          }
        }}
      >
        <h2 id={title}>{t('重命名设备', 'Rename device')}</h2>
        <label>
          {t('设备名称', 'Device name')}
          <input
            name="device_label"
            value={value}
            required
            autoComplete="off"
            disabled={busy}
            placeholder={t('例如，家里的电脑', 'e.g. Home laptop')}
            aria-invalid={invalid}
            aria-describedby={hint}
            onChange={(e) => {
              change(e.currentTarget.value)
              fail('')
            }}
          />
        </label>
        <small id={hint} className={invalid ? 'device-invalid' : 'muted'}>
          {invalid
            ? t(
                '请输入 1 至 100 字节的名称，请勿包含控制字符。',
                'Use 1 to 100 bytes without control characters.',
              )
            : t('名称仅用于识别设备。', 'This label helps you identify the device.')}{' '}
          {bytes} / 100 {t('字节', 'bytes')}
        </small>
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
        <div className="actions">
          <button type="button" disabled={busy} onClick={close}>
            {t('取消', 'Cancel')}
          </button>
          <button
            className="primary"
            type="submit"
            disabled={busy || invalid || label === row.device_label}
          >
            {busy ? t('保存中…', 'Saving…') : t('保存名称', 'Save name')}
          </button>
        </div>
      </form>
    </dialog>
  )
}

type Props = { reload: () => void; loading: boolean } & (
  { rows: LoginDevice[]; subscription?: never } | { rows: Device[]; subscription: string }
)

export function DeviceRows({ rows, subscription, reload, loading }: Props) {
  const { t, toast } = useUI()
  const endpoint = subscription ? '/subscriptions/' + subscription + '/devices' : '/devices'
  const [editing, edit] = useState<Entry>()
  const [working, work] = useState('')
  const [error, fail] = useState('')
  const [search, find] = useState('')
  const [order, sort] = useState('recent')
  const lock = useRef(false)
  const busy = loading || !!working
  const recency = (r: Entry) =>
    Date.parse(isSession(r) ? r.created_at : (r.last_seen_at ?? r.created_at))
  const shown = rows
    .filter((r) => (name(r) + ' ' + r.id.slice(-8)).toLowerCase().includes(search.toLowerCase().trim()))
    .sort(
      (a, b) =>
        Number(isCurrent(b)) - Number(isCurrent(a)) ||
        (order === 'name' ? name(a).localeCompare(name(b)) : recency(b) - recency(a)),
    )
  async function revoke(row: Entry) {
    if (lock.current || busy) return
    const prompt = isSession(row)
      ? isCurrent(row)
        ? t('要退出当前设备吗？退出后需要重新登录。', 'Sign out here? You will need to sign in again.')
        : t('要结束这个设备的登录会话吗？', 'End this sign-in session?')
      : t(
          '解绑后此设备标识将永久失效，使用同一标识的订阅地址也会失效。确定解绑吗？',
          'This permanently revokes the device ID and links using it. Revoke access?',
        )
    if (!confirm(prompt + '\n' + name(row))) return
    lock.current = true
    work(row.id)
    fail('')
    const current = isCurrent(row)
    try {
      if (current) {
        await logout('user')
        return
      }
      await api(endpoint + '/revoke', {
        body: isSession(row) ? { session_id: row.id } : { device_id: row.id },
      })
      toast(
        isSession(row) ? t('登录会话已结束', 'Session ended') : t('设备已解绑', 'Device access revoked'),
      )
      reload()
    } catch (e) {
      if (current)
        toast(
          t(
            '已退出本机，无法确认服务端撤销',
            'Signed out locally. Session revocation could not be confirmed.',
          ),
        )
      else fail((e as Error).message)
    } finally {
      lock.current = false
      work('')
    }
  }
  return (
    <>
      {(rows.length > 1 || search) && (
        <div className="device-filters">
          <input
            type="search"
            aria-label={t('搜索已加载的设备', 'Search loaded devices')}
            placeholder={t('设备名称或编号后八位', 'Device name or last 8 ID characters')}
            value={search}
            onChange={(e) => find(e.currentTarget.value)}
          />
          <select
            aria-label={t('排序', 'Sort by')}
            value={order}
            onChange={(e) => sort(e.currentTarget.value)}
          >
            <option value="recent">
              {subscription ? t('最近访问', 'Last access') : t('最近登录', 'Last login')}
            </option>
            <option value="name">{t('设备名称', 'Device name')}</option>
          </select>
        </div>
      )}
      {!shown.length && (
        <p role="status" className="muted">
          {t('没有匹配的设备', 'No matching devices')}
        </p>
      )}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      <div className="device-list" aria-busy={busy}>
        {shown.map((row) => {
          const login = isSession(row)
          const current = isCurrent(row)
          const revoked = !login && row.revoked_at
          const Symbol = login ? Laptop : revoked ? ShieldOff : ShieldCheck
          return (
            <article
              key={row.id}
              className="device-entry"
              data-current={current}
              data-revoked={!!revoked}
            >
              <div className="device-title">
                <span className="device-symbol">
                  <Symbol aria-hidden="true" />
                </span>
                <div>
                  <strong className="device-name">
                    <bdi>{name(row)}</bdi>
                  </strong>
                  {row.device_label && <small className="muted"> …{row.id.slice(-8)}</small>}
                </div>
                {current && <span className="badge success">{t('当前设备', 'Current device')}</span>}
                {!login && (
                  <span className={revoked ? 'badge' : 'badge success'}>
                    {revoked ? t('已撤销', 'Revoked') : t('已授权', 'Authorized')}
                  </span>
                )}
              </div>
              <dl>
                <div>
                  <dt>{login ? t('登录时间', 'Signed in') : t('首次绑定', 'First authorized')}</dt>
                  <dd>{date(row.created_at)}</dd>
                </div>
                <div>
                  <dt>{login ? t('会话到期', 'Session expires') : t('最近访问', 'Last access')}</dt>
                  <dd>{date(login ? row.expires_at : row.last_seen_at)}</dd>
                </div>
                {revoked && (
                  <div>
                    <dt>{t('撤销时间', 'Revoked')}</dt>
                    <dd>{date(revoked)}</dd>
                  </div>
                )}
              </dl>
              {!revoked && (
                <div className="actions">
                  <button
                    disabled={busy}
                    onClick={() => {
                      fail('')
                      edit(row)
                    }}
                  >
                    <Pencil />
                    {t('重命名', 'Rename')}
                  </button>
                  <button className="device-remove" disabled={busy} onClick={() => void revoke(row)}>
                    {login ? <LogOut /> : <Unlink />}
                    {working === row.id
                      ? t('处理中…', 'Working…')
                      : login
                        ? t('退出', 'Sign out')
                        : t('解绑', 'Revoke')}
                  </button>
                </div>
              )}
            </article>
          )
        })}
      </div>
      {editing && (
        <RenameDialog row={editing} endpoint={endpoint} close={() => edit(undefined)} saved={reload} />
      )}
    </>
  )
}
