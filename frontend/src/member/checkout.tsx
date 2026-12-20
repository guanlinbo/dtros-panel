import { useEffect, useState } from 'react'
import {
  CheckCircle2,
  Clock3,
  RefreshCw,
  ShieldCheck,
  WalletCards,
  ReceiptText,
  AlertCircle,
  ArrowRight,
  ArrowLeftRight,
  LifeBuoy,
} from 'lucide-react'
import { api, ApiError, date, money, useData, useUI } from '../core'
import { Badge, Copy, Header, label, State, useAction } from './shared'
import { period, type Data, type Order, type Translate } from './logic'
import {
  nextCheck,
  refundStatus,
  timeRemaining,
  serverOffset,
  type Summary,
  type RefundTicket,
} from './payment'
import { ImportLink } from './ImportPanel'
import './checkout.css'

type Snapshot = { order: Order; summary: Summary; offset: number; checked: number }

// 每轮等待两次读取完成再排下一轮。付款、取消后仅回读服务器状态，不自动重放写请求。
function useCheckout(id: string) {
  const [value, set] = useState<Snapshot>()
  const [error, fail] = useState<Error | null>(null)
  const [loading, busy] = useState(true)
  const [revision, refresh] = useState(0)
  const reload = () => {
    busy(true)
    refresh((n) => n + 1)
  }
  useEffect(() => {
    const controller = new AbortController()
    const { signal } = controller
    let timer: number | undefined
    let running = false
    let retry = 0
    const path = '/orders/' + id
    async function read() {
      if (signal.aborted || running || document.hidden) return
      running = true
      clearTimeout(timer)
      busy(true)
      let delay: number | null = null
      try {
        let offset = 0
        const order = await api<Order>(path, {
          signal,
          onHeaders: (h) => {
            offset = serverOffset(h.get('Date'), Date.now())
          },
        })
        const summary = await api<Summary>(path + '/summary', { signal })
        if (signal.aborted) return
        const checked = Date.now() + offset
        set({ order, summary, offset, checked })
        fail(null)
        retry = 0
        delay = nextCheck(order, summary.refund_tickets ?? [], checked)
      } catch (e) {
        if (signal.aborted) return
        const err = e instanceof Error ? e : new Error(String(e))
        fail(err)
        if (
          err instanceof ApiError &&
          (err.status === 0 || err.status >= 500 || err.status === 429) &&
          retry++ < 3
        )
          delay = err.status === 429 ? 60000 : 15000
      } finally {
        running = false
        if (!signal.aborted) {
          busy(false)
          if (delay !== null) timer = window.setTimeout(read, delay)
        }
      }
    }
    const resume = () => {
      if (!document.hidden) void read()
    }
    document.addEventListener('visibilitychange', resume)
    void read()
    return () => {
      controller.abort()
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', resume)
    }
  }, [id, revision])
  return { data: value, loading, error, reload, revision }
}

export function Cashier({ id }: { id: string }) {
  const { t } = useUI()
  const q = useCheckout(id)
  return (
    <>
      <Header title={t('订单详情', 'Order details', '訂單詳情')}>
        <a className="btn" href="/app/orders">
          {t('全部订单', 'All orders', '全部訂單')}
        </a>
        <button onClick={q.reload} disabled={q.loading}>
          <RefreshCw />
          {t('刷新', 'Refresh', '重新整理')}
        </button>
      </Header>
      <State q={q}>
        {q.data && (
          <Payment value={q.data} reload={q.reload} loading={q.loading} revision={q.revision} />
        )}
      </State>
    </>
  )
}

function Payment({
  value,
  reload,
  loading,
  revision,
}: {
  value: Snapshot
  reload: () => void
  loading: boolean
  revision: number
}) {
  const { t } = useUI()
  const task = useAction()
  const { order: o, summary, offset, checked } = value
  const path = '/orders/' + o.id
  const [submittedSnapshot, mark] = useState<Snapshot>()
  const submitted = submittedSnapshot === value
  const [now, setNow] = useState(() => Date.now())
  const pending = o.state === 'pending' || o.state === 'paying'
  const seconds = timeRemaining(o.expires_at, now + offset)
  const payable = o.state === 'pending' && seconds > 0 && !submitted
  const disabled = loading || task.busy || submitted
  const due = money(o.amount, o.currency)
  const tickets = summary.refund_tickets ?? []
  const refund = refundStatus(o, tickets)
  useEffect(() => {
    if (!pending) return
    const timer = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(timer)
  }, [pending])

  function write(method: string) {
    const cancel = method === 'cancel'
    if (
      disabled ||
      !pending ||
      (!cancel && (!payable || !timeRemaining(o.expires_at, Date.now() + offset)))
    )
      return
    void task.run(
      async () => {
        try {
          if (cancel) await api(path + '/cancel', { method: 'POST' })
          else if (method === 'balance') await api(path + '/pay-balance', { method: 'POST' })
          else await api(path + '/payments', { body: { channel_id: method } })
          mark(value)
        } finally {
          reload()
        }
      },
      cancel
        ? t(
            '确认取消订单？迟到的款项将退入钱包。',
            'Cancel this order? Late payments go to the wallet.',
            '確認取消訂單？遲到的款項將退入錢包。',
          )
        : t('确认支付 ', 'Confirm payment of ', '確認付款 ') + due + '?',
    )
  }
  return (
    <>
      <div className="grid two m-checkout">
        <section className="card m-stack">
          <div className="m-between">
            <h2 className="m-line">
              <ReceiptText />
              {summary.name || label(t, o.kind)}
            </h2>
            <Badge state={o.state} />
          </div>
          <div className="m-between m-order-id">
            <code>{o.number}</code>
            <Copy value={o.number} />
          </div>
          <dl className="m-list">
            <dt>{t('订单类型', 'Order type')}</dt>
            <dd>{label(t, o.kind)}</dd>
            {summary.period && (
              <>
                <dt>{t('周期', 'Term', '週期')}</dt>
                <dd>{period(t, summary)}</dd>
              </>
            )}
            <dt>{t('创建时间', 'Created')}</dt>
            <dd>{date(o.created_at)}</dd>
            {pending && (
              <>
                <dt>{t('付款截止', 'Deadline')}</dt>
                <dd>{date(o.expires_at)}</dd>
              </>
            )}
            {o.kind !== 'deposit' && (
              <>
                <dt>{t('原价', 'List price', '原價')}</dt>
                <dd>{money(summary.subtotal, o.currency)}</dd>
                <dt>{t('优惠', 'Discount', '優惠')}</dt>
                <dd>
                  {summary.discount !== '0' ? '− ' : ''}
                  {money(summary.discount, o.currency)}
                </dd>
              </>
            )}
            {o.state !== 'pending' && (
              <>
                <dt>{t('渠道手续费', 'Channel fee', '渠道手續費')}</dt>
                <dd>{money(summary.fee, o.currency)}</dd>
              </>
            )}
          </dl>
          <div className="m-between m-order-due">
            <b>{t('订单金额', 'Order amount', '訂單金額')}</b>
            <strong className="m-amount">{due}</strong>
          </div>
          {pending && (
            <p className="m-line m-countdown">
              <Clock3 />
              {seconds
                ? t('剩余支付时间 ', 'Time left ', '剩餘付款時間 ') +
                  Math.floor(seconds / 60) +
                  ':' +
                  String(seconds % 60).padStart(2, '0')
                : t(
                    '支付窗口已结束，等待服务端确认。',
                    'Payment window elapsed. Awaiting server confirmation.',
                    '付款時間已過，等待伺服器確認。',
                  )}
            </p>
          )}
        </section>
        <section className="card m-stack">
          {payable ? (
            <Methods key={revision} order={o} write={write} disabled={disabled} />
          ) : (
            <Result order={o} summary={summary} submitted={submitted} />
          )}
          {pending && (
            <>
              <button className="danger" disabled={disabled} onClick={() => write('cancel')}>
                {t('取消订单', 'Cancel order', '取消訂單')}
              </button>
              {task.alert}
            </>
          )}
          <small className="muted m-last-check">
            {t('最近核对', 'Last checked')} · {date(new Date(checked).toISOString())}
          </small>
        </section>
      </div>
      {refund !== 'none' && <Refund order={o} tickets={tickets} />}
    </>
  )
}

function Methods({
  order: o,
  write,
  disabled,
}: {
  order: Order
  write: (method: string) => void
  disabled: boolean
}) {
  const { t } = useUI()
  const wallet = useData<Data<'WalletResult'>>(o.kind !== 'deposit' ? '/wallet' : null)
  const channels = useData<Data<'OpenChannelsResult'>>('/payment-channels')
  const [method, select] = useState('')
  const balance = wallet.data?.find((x) => x.currency === o.currency)?.available ?? '0'
  const canPay = !!wallet.data && BigInt(balance) >= BigInt(o.amount)
  const valid = method === 'balance' ? canPay : channels.data?.some((c) => c.id === method)
  return (
    <>
      <h2>{t('选择支付方式', 'Payment method', '選擇付款方式')}</h2>
      {o.kind !== 'deposit' && (
        <State q={wallet}>
          <label className="m-check m-option">
            <input
              type="radio"
              name="channel"
              checked={method === 'balance'}
              disabled={!canPay || disabled}
              onChange={() => select('balance')}
            />
            <WalletCards />
            {t('账户余额', 'Wallet', '帳戶餘額')} {money(balance, o.currency)}
            {!canPay && <small>{t('余额不足', 'Insufficient funds', '餘額不足')}</small>}
          </label>
        </State>
      )}
      <State q={channels}>
        {channels.data?.map((c) => (
          <label key={c.id} className="m-check m-option">
            <input
              type="radio"
              name="channel"
              disabled={disabled}
              checked={method === c.id}
              onChange={() => select(c.id)}
            />
            {c.name} ·{' '}
            {t('测试渠道，无真实扣款', 'Test channel, no real charge', '測試渠道，無真實扣款')}
          </label>
        ))}
        {!channels.data?.length && (
          <p className="muted">
            {t(
              '当前没有可用的外部支付渠道',
              'No external payment channels available',
              '目前無可用的外部付款渠道',
            )}
          </p>
        )}
      </State>
      <button className="primary" disabled={disabled || !valid} onClick={() => write(method)}>
        <ShieldCheck />
        {t('确认支付 ', 'Pay ', '確認付款 ')}
        {money(o.amount, o.currency)}
      </button>
      {o.kind !== 'deposit' && wallet.data && !canPay && !!channels.data?.length && (
        <a href="/app/wallet">{t('前往钱包充值', 'Top up your wallet')} →</a>
      )}
    </>
  )
}

function resultMessage(t: Translate, o: Order) {
  switch (o.state) {
    case 'paying':
      return t(
        '已提交到测试渠道，等待回调。请勿重复支付。',
        'Awaiting the test callback. Do not pay twice.',
      )
    case 'failed':
      return t(
        '订单处理失败。如果已付款，请先核对钱包流水，再联系支持。',
        'Order failed. If charged, check your wallet history before contacting support.',
      )
    case 'expired':
      return t(
        '付款期限已过。如需购买，请重新下单。',
        'The payment window has closed. Place a new order to continue.',
      )
    case 'cancelled':
      return t(
        '订单已取消。若款项随后到账，将记入钱包。',
        'The order is cancelled. Any late payment will be credited to your wallet.',
      )
    case 'paid':
    case 'fulfilling':
      return t(
        '已收到付款，正在处理订单。请勿重复付款。',
        'Payment received. Your order is being processed. Do not pay again.',
      )
    case 'refunding':
      return t('退款正在处理，可在下方查看进度。', 'Refund processing. See progress below.')
    case 'refunded':
      return t('全额退款已记入账户余额。', 'The full refund has been credited to your wallet.')
    case 'completed':
      return o.kind === 'deposit'
        ? t('充值已记入钱包。', 'Your wallet has been credited.')
        : t('订单已完成，可查看订阅权益。', 'Your order is complete. Review your subscription.')
    default:
      return t('等待服务端确认订单状态。', 'Waiting for order confirmation.')
  }
}

function Result({
  order: o,
  summary,
  submitted,
}: {
  order: Order
  summary: Summary
  submitted: boolean
}) {
  const { t } = useUI()
  const failed = ['failed', 'expired', 'cancelled'].includes(o.state)
  const done = o.state === 'completed'
  const refund = o.state === 'refunded' || o.state === 'refunding'
  const Icon = done ? CheckCircle2 : failed ? AlertCircle : refund ? ArrowLeftRight : Clock3
  const link =
    o.kind === 'deposit'
      ? '/app/wallet'
      : '/app/subscriptions' + (o.subscription_id ? '/' + o.subscription_id : '')
  return (
    <>
      <div className={'m-result' + (failed ? ' m-result-problem' : '')} role="status">
        <Icon />
        <div>
          <h2>
            {submitted
              ? t('正在核对订单', 'Verifying order')
              : done
                ? t('支付成功', 'Payment confirmed', '付款成功')
                : label(t, o.state)}
          </h2>
          {!submitted && <p>{resultMessage(t, o)}</p>}
        </div>
      </div>
      {!submitted && o.state === 'paying' && summary.external_id && (
        <div className="m-between">
          <code>•••• {summary.external_id.slice(-6)}</code>
          <Copy
            value={summary.external_id}
            title={t('复制测试流水号', 'Copy test reference', '複製測試流水號')}
          />
        </div>
      )}
      {!submitted && !failed && !done && o.state !== 'refunded' && (
        <p className="muted">
          {t('本页每 10 秒自动核对订单状态。', 'This page checks your order every 10 seconds.')}
        </p>
      )}
      {done && (
        <div className="actions">
          {o.kind !== 'deposit' && o.subscription_id && <ImportLink id={o.subscription_id} />}
          <a className={o.kind !== 'deposit' && o.subscription_id ? 'btn' : 'btn primary'} href={link}>
            {o.kind === 'deposit' ? t('查看钱包', 'View wallet') : t('查看订阅', 'View subscription')}
            <ArrowRight />
          </a>
        </div>
      )}
      {(failed || refund) && (
        <a className="btn" href="/app/wallet">
          {t('核对钱包流水', 'Check wallet history', '核對錢包流水')}
        </a>
      )}
      {failed && (
        <div className="actions">
          <a className="btn" href={o.kind === 'deposit' ? '/app/wallet' : '/app/shop'}>
            {o.kind === 'deposit' ? t('重新充值', 'Top up again') : t('返回商店', 'Return to shop')}
          </a>
          <a className="btn" href="/app/tickets/new">
            <LifeBuoy />
            {t('联系支持', 'Contact support')}
          </a>
        </div>
      )}
    </>
  )
}

function Refund({ order: o, tickets }: { order: Order; tickets: RefundTicket[] }) {
  const { t } = useUI()
  const state = refundStatus(o, tickets)
  const text = {
    none: '',
    eligible: t(
      '如需退款，请提交工单并说明原因。审核通过后款项将退回钱包。',
      'To request a refund, submit a ticket with your reason. Approved refunds go to your wallet.',
    ),
    closed: t(
      '关联工单已关闭，订单尚未退款。可查看客服回复了解处理结果。',
      'The linked tickets are closed. No refund is recorded on this order. Review the replies for details.',
    ),
    review: t(
      '退款工单尚未关闭。工单状态仅表示沟通进度，退款结果以订单为准。每 30 秒自动核对。',
      'A refund ticket is open. The order determines whether a refund has been issued. Checking every 30 seconds.',
    ),
    refunding: t(
      '订单正在退款，入账后请核对钱包流水。',
      'Your refund is in progress. Check your wallet after it is credited.',
    ),
    refunded: t('已退回钱包', 'Refunded to wallet') + ' · ' + money(o.amount, o.currency),
  }
  return (
    <section className="card m-stack m-refund">
      <div className="m-between">
        <h2 className="m-line">
          <ArrowLeftRight />
          {t('退款进度', 'Refund status')}
        </h2>
        {(state === 'eligible' || state === 'closed') && (
          <a className="btn" href={'/app/tickets/new?refund=' + o.id}>
            {t('申请人工退款', 'Request refund review', '申請人工退款')}
          </a>
        )}
      </div>
      <p role="status">{text[state]}</p>
      {tickets.map((x) => (
        <a href={'/app/tickets/' + x.id} key={x.id} className="m-between">
          <span className="m-line">
            {t('退款工单', 'Refund ticket')} · {x.id.slice(-8)}
            <small className="muted">{date(x.created_at)}</small>
          </span>
          <span className="m-line">
            {label(t, x.state)}
            <ArrowRight />
          </span>
        </a>
      ))}
    </section>
  )
}
