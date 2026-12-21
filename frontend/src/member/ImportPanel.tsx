import { useEffect, useState, type ReactNode } from 'react'
import {
  ArrowUpRight,
  Box,
  Cat,
  Copy,
  Eye,
  EyeOff,
  Import as ImportIcon,
  KeyRound,
  Link as LinkIcon,
  QrCode,
  RefreshCw,
  ShieldCheck,
  Waves,
} from 'lucide-react'
import { QRCodeSVG } from 'qrcode.react'
import { api, useUI, ApiError } from '../core'
import { clientScheme, clients, deviceID, importAddress, type Format } from './imports'
import { Copy as CopyValue, type useAction } from './shared'
import type { Data, Sub } from './logic'

type Link = Data<'SubscriptionImportResult'>

function ImportPanel({
  sub,
  busy,
  generate,
  children,
  standalone,
}: {
  sub: Sub
  busy: boolean
  generate: () => void
  children: ReactNode
  standalone: boolean
}) {
  const { t } = useUI()
  const active = sub.state === 'active'
  return (
    <section className="card m-stack m-import">
      <div className="m-stack m-import-intro">
        <h2>
          {standalone
            ? t('选择导入方式', 'Choose how to import')
            : t('导入订阅', 'Import subscription', '匯入訂閱')}
        </h2>
        <p className="muted">
          {t(
            '一键导入到常用客户端，或复制订阅地址手动添加。',
            'Open your preferred client or copy the subscription URL to add it manually.',
            '一鍵匯入到常用用戶端，或複製訂閱網址手動新增。',
          )}
        </p>
      </div>
      {!active ? (
        <p className="muted">{t('订阅启用后即可导入。', 'Activate this subscription to import it.')}</p>
      ) : sub.has_key ? (
        <Links sub={sub} busy={busy} />
      ) : (
        <div className="m-import-first m-between">
          <div className="m-stack m-import-intro">
            <strong>{t('首次导入需要订阅凭证', 'Create your subscription key first')}</strong>
            <small className="muted">{clients.map((c) => c.name).join('  /  ')}</small>
          </div>
          <button className="primary" disabled={busy} onClick={generate}>
            <KeyRound />
            {t('生成凭证', 'Generate key')}
          </button>
        </div>
      )}
      {children}
    </section>
  )
}

function Links({ sub, busy }: { sub: Sub; busy: boolean }) {
  const { t, toast } = useUI()
  const [link, setLink] = useState<Link>()
  const [error, setError] = useState<Error>()
  const [revision, setRevision] = useState(0)
  const [format, select] = useState<Format>('clash')
  const [reveal, show] = useState<'qr' | 'url'>()
  const [attempt, setAttempt] = useState('')
  useEffect(() => {
    const ctrl = new AbortController()
    async function load() {
      try {
        const data = await api<Link>('/subscriptions/' + sub.id + '/imports', {
          headers: { 'X-Device-ID': deviceID(localStorage, sub.id) },
          signal: ctrl.signal,
        })
        if (
          !Number.isSafeInteger(data.available) ||
          data.available < 0 ||
          !data.token ||
          !clients.every((c) => Number.isSafeInteger(data.formats?.[c.format]))
        )
          throw new Error()
        importAddress(location.origin, 'clash', data.token)
        if (!ctrl.signal.aborted) setLink(data)
      } catch (e) {
        if (!ctrl.signal.aborted) setError(e instanceof Error ? e : new Error())
      }
    }
    void load()
    return () => ctrl.abort()
  }, [sub.id, revision])
  useEffect(() => {
    if (!reveal) return
    const hide = () => show(undefined)
    const timeout = window.setTimeout(hide, 60000)
    document.addEventListener('visibilitychange', hide)
    return () => {
      clearTimeout(timeout)
      document.removeEventListener('visibilitychange', hide)
    }
  }, [reveal])
  function refresh() {
    show(undefined)
    setAttempt('')
    setLink(undefined)
    setError(undefined)
    setRevision((n) => n + 1)
  }
  if (error)
    return (
      <div role="alert" className="m-between">
        <p className="error">
          {error instanceof ApiError
            ? error.message
            : t(
                '无法生成订阅地址，请检查浏览器存储权限和安全连接。',
                'Could not get the subscription URL. Check browser storage access and use a secure connection.',
              )}
        </p>
        <button onClick={refresh}>
          <RefreshCw />
          {t('重试', 'Retry')}
        </button>
      </div>
    )
  if (!link)
    return (
      <div role="status" className="m-skeleton">
        {t('正在获取订阅地址…', 'Loading subscription URL…')}
      </div>
    )
  const url = importAddress(location.origin, format, link.token)
  const toggle = (mode: typeof reveal) => show(reveal === mode ? undefined : mode)
  async function copy() {
    try {
      await navigator.clipboard.writeText(url)
      toast(t('订阅地址已复制', 'Subscription URL copied'))
    } catch {
      toast(
        t(
          '剪贴板不可用，点击眼睛图标后可手动复制。',
          'Clipboard unavailable. Reveal the URL to copy it manually.',
        ),
      )
    }
  }
  return (
    <>
      <div className="m-import-clients">
        {clients.map((c) => {
          const Icon = { clash: Cat, 'sing-box': Box, surge: Waves, links: LinkIcon }[c.format]
          // 有节点但该格式无法表达任何协议（例如 Surge 只支持 Trojan），单独说明原因。
          const unsupported = link.available > 0 && link.formats[c.format] === 0
          return (
            <button
              key={c.format}
              type="button"
              disabled={busy || !link.formats[c.format]}
              aria-label={t('一键导入到 ', 'Import into ', '一鍵匯入到 ') + c.name}
              onClick={() => {
                select(c.format)
                show(undefined)
                setAttempt(c.name)
                const address = importAddress(location.origin, c.format, link.token)
                const scheme = clientScheme(c.format, address, sub.name)
                if (!scheme) {
                  setAttempt('')
                  navigator.clipboard
                    .writeText(address)
                    .then(() =>
                      toast(
                        t(
                          '订阅地址已复制，请在客户端中添加订阅。',
                          'Subscription URL copied. Add it as a subscription in the app.',
                        ),
                      ),
                    )
                    .catch(() =>
                      toast(
                        t(
                          '剪贴板不可用，点击眼睛图标后可手动复制。',
                          'Clipboard unavailable. Reveal the URL to copy it manually.',
                        ),
                      ),
                    )
                  return
                }
                try {
                  window.location.assign(scheme)
                } catch {
                  setAttempt('')
                  toast(
                    t(
                      '未能打开客户端，请复制订阅地址手动添加。',
                      'Could not open the app. Copy the URL to add it manually.',
                    ),
                  )
                }
              }}
            >
              <span className={'m-client-icon m-client-' + c.format}>
                <Icon />
              </span>
              <span>
                <strong>{c.name}</strong>
                <small className="muted">
                  {unsupported
                    ? t(
                        '当前节点未开启该客户端支持的协议',
                        'No node offers a protocol this app supports',
                        '目前節點未開啟該用戶端支援的協定',
                      )
                    : c.platform}
                </small>
              </span>
              <ArrowUpRight aria-hidden="true" />
            </button>
          )
        })}
      </div>
      {attempt && (
        <p role="status" className="muted">
          {t('请在 ', 'Check ')}
          {attempt}
          {t(
            ' 中确认导入。未打开客户端时，请先安装或手动添加地址。',
            ' to confirm. If the app did not open, install it or add the URL manually.',
          )}
        </p>
      )}
      {!link.available && (
        <div className="m-between m-import-first">
          <span role="status">
            {t(
              '暂无兼容的在线节点。可先复制地址，待节点上线后更新订阅。',
              'No compatible nodes are online. Copy the URL now and refresh the subscription when nodes are available.',
            )}
          </span>
          <button onClick={refresh} disabled={busy}>
            <RefreshCw />
            {t('重新检测', 'Check again')}
          </button>
        </div>
      )}
      <div className="m-import-manual">
        <select
          disabled={busy}
          aria-label={t('订阅格式', 'Subscription format')}
          value={format}
          onChange={(e) => {
            select(e.currentTarget.value as Format)
            show(undefined)
            setAttempt('')
          }}
        >
          {clients.map((c) => (
            <option
              key={c.format}
              value={c.format}
              disabled={link.available > 0 && link.formats[c.format] === 0}
            >
              {c.format === 'clash' ? 'Clash / Mihomo' : c.name}
            </option>
          ))}
        </select>
        <div className="m-import-url">
          <input
            readOnly
            autoComplete="off"
            aria-label={t('订阅地址', 'Subscription URL')}
            onFocus={(e) => e.currentTarget.select()}
            placeholder={location.host + '/…/' + format + '/••••••••'}
            value={reveal === 'url' ? url : ''}
          />
          <button
            className="icon-button"
            disabled={busy}
            type="button"
            aria-pressed={reveal === 'url'}
            aria-label={
              reveal === 'url'
                ? t('隐藏订阅地址', 'Hide subscription URL')
                : t('显示订阅地址', 'Show subscription URL')
            }
            onClick={() => toggle('url')}
          >
            {reveal === 'url' ? <EyeOff /> : <Eye />}
          </button>
        </div>
        <button className="primary" type="button" disabled={busy} onClick={copy}>
          <Copy />
          {t('复制订阅地址', 'Copy URL')}
        </button>
        <button
          type="button"
          disabled={busy}
          aria-pressed={reveal === 'qr'}
          onClick={() => toggle('qr')}
        >
          <QrCode />
          {reveal === 'qr' ? t('隐藏二维码', 'Hide QR') : t('显示二维码', 'Show QR')}
        </button>
      </div>
      {reveal === 'qr' && (
        <div className="m-qr m-import-qr">
          <QRCodeSVG size={220} value={url} title={t('私密订阅地址', 'Private subscription URL')} />
        </div>
      )}
      <small className="m-import-note muted">
        <ShieldCheck aria-hidden="true" />
        {t(
          '请勿分享地址或二维码。仅导入明确配置为 Trojan TLS 的节点。',
          'Keep the URL and QR code private. Only nodes explicitly configured for Trojan over TLS are supported.',
        )}
      </small>
    </>
  )
}

export function ImportLink({ id, hero = false }: { id: string; hero?: boolean }) {
  const { t } = useUI()
  return (
    <a className={hero ? 'btn' : 'btn primary'} href={'/app/import?sub=' + encodeURIComponent(id)}>
      <ImportIcon size={16} />
      {t('导入订阅', 'Import subscription', '匯入訂閱')}
    </a>
  )
}

// 详情和导入页共享凭证操作。明文仅留在本次组件生命周期内。
export function useSubscriptionImport(
  s: Sub,
  task: ReturnType<typeof useAction>,
  refresh: () => void,
  standalone = false,
) {
  const { t } = useUI()
  const path = '/subscriptions/' + s.id
  const [key, setKey] = useState('')
  const [revision, bump] = useState(0)
  const [keyState, setKeyState] = useState<{ source: Sub; hasKey: boolean }>()
  const hasKey = keyState?.source === s ? keyState.hasKey : s.has_key
  const [visible, show] = useState(false)
  const rotate = (rotate: boolean) =>
    void task.run(
      async () => {
        const r = await api<Data<'SubscriptionKeyResult'>>(path + '/key', { body: { rotate } })
        show(false)
        setKey(r?.key ?? '')
        setKeyState({ source: s, hasKey: rotate })
        bump((v) => v + 1)
        refresh()
      },
      hasKey
        ? t(
            '旧密钥及所有旧订阅地址将立即失效，继续吗？',
            'Invalidate the previous key and all existing subscription URLs?',
          )
        : undefined,
    )
  const active = s.state === 'active'
  const url = location.origin + '/api/v1/subscription/feed?format=json'

  function clear(revoked: boolean) {
    setKey('')
    show(false)
    if (revoked) setKeyState({ source: s, hasKey: false })
  }
  const panel = (
    <ImportPanel
      standalone={standalone}
      key={revision}
      sub={{ ...s, has_key: hasKey }}
      busy={task.busy}
      generate={() => rotate(true)}
    >
      {hasKey && (
        <details
          onToggle={(e) => {
            if (!e.currentTarget.open) show(false)
          }}
        >
          <summary>
            {t('高级设置', 'Advanced settings')} · {t('订阅凭证', 'Subscription key')}
          </summary>
          <div className="m-stack">
            <p className="muted">
              {t('已签发，密钥只在生成时显示。', 'Issued. Keys are only shown once.')}
            </p>
            <div className="actions">
              {active && (
                <button disabled={task.busy} onClick={() => rotate(true)}>
                  {t('重置凭证', 'Rotate key')}
                </button>
              )}
              <button className="danger" disabled={task.busy} onClick={() => rotate(false)}>
                {t('撤销密钥', 'Revoke key')}
              </button>
              <CopyValue value={url} title={t('复制 API 地址', 'Copy API URL')} />
            </div>
            <small className="muted">
              {t(
                '地址本身不含密钥。客户端须另设 X-Subscription-Key 和 16–128 位 X-Device-ID 请求头。',
                'The URL has no secret. Set X-Subscription-Key and a 16–128 character X-Device-ID header.',
              )}
            </small>
            {key && (
              <div className="m-stack">
                <div className="actions">
                  <button onClick={() => show(!visible)}>
                    {visible ? t('隐藏', 'Hide') : t('显示密钥和配置码', 'Show key & QR')}
                  </button>
                  <CopyValue title={t('复制密钥', 'Copy key')} value={key} />
                  <button onClick={() => setKey('')}>{t('清除', 'Clear')}</button>
                </div>
                {visible && (
                  <>
                    <code className="m-pre">{key}</code>
                    <div className="m-qr">
                      <QRCodeSVG
                        size={180}
                        value={JSON.stringify({ url, headers: { 'X-Subscription-Key': key } })}
                      />
                    </div>
                    <small>
                      {t(
                        '私密 JSON 配置，勿转发。设备 ID 由客户端生成。',
                        'Private JSON configuration. Do not share. The client generates a device ID.',
                      )}
                    </small>
                  </>
                )}
              </div>
            )}
          </div>
        </details>
      )}
    </ImportPanel>
  )
  return { clear, panel }
}
