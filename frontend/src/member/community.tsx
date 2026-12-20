import { useState } from 'react'
import { QRCodeSVG } from 'qrcode.react'
import { FileDown, Paperclip, Plus, Ticket } from 'lucide-react'
import { api, useData, useUI, date, money, bytes, go } from '../core'
import { Header, Table, Copy, State, Badge, useAction, download, usePages, label } from './shared'
import { minor, type Data } from './logic'

export function Affiliate() {
  const { t } = useUI(),
    task = useAction()
  const q = useData<Data<'AffiliateResult'>>('/affiliate')
  const links = useData<Data<'InvitesResult'>>('/invites')
  const history = usePages<Data<'CommissionsResult'>[number]>('/affiliate/commissions', (x) => x.id)
  const withdrawals = usePages<Data<'WithdrawalsResult'>[number]>('/affiliate/withdrawals', (x) => x.id)
  const [show, setShow] = useState('')
  const [amount, setAmount] = useState(''),
    [currency, setCurrency] = useState(''),
    [cash, out] = useState(false),
    [destination, setDestination] = useState('')
  const balances = q.data?.balances ?? [],
    selected = balances.find((x) => x.currency === currency) ?? balances[0]
  const cur = selected?.currency ?? ''
  const value = minor(amount, cur)
  const valid =
    value &&
    BigInt(value) <= BigInt(selected?.commission ?? '0') &&
    BigInt(value) <= 1000000000000n &&
    (!cash ||
      (q.data?.withdrawal && destination.trim() && new TextEncoder().encode(destination).length <= 256))
  return (
    <>
      <Header title={t('邀请推广', 'Referrals')}>
        <button
          className="primary"
          disabled={task.busy || !links.data || links.data.length >= 20}
          onClick={() =>
            void task.run(
              async () => {
                const r = await api<Data<'InviteResult'>>('/invites', { method: 'POST' })
                setShow(r.id)
                links.reload()
              },
              t('生成新的邀请码？最多可创建 20 个。', 'Generate an invitation code? Limit 20.'),
            )
          }
        >
          <Plus size={16} />
          {t('生成邀请码', 'Create code')}
        </button>
      </Header>
      {task.alert}
      <div className="grid two">
        <section className="card m-stack">
          <h2>{t('邀请链接', 'Invitation links')}</h2>
          <State q={links} empty={links.data?.length === 0}>
            <b className="m-amount">
              {links.data?.reduce((a, b) => a + b.referrals, 0)} {t('位受邀用户', 'referrals')}
            </b>
            {links.data?.map((l) => {
              const url = location.origin + '/register?invite=' + encodeURIComponent(l.code)
              return (
                <details
                  key={l.id}
                  open={show === l.id}
                  onToggle={(e) => {
                    if (e.currentTarget.open) setShow(l.id)
                  }}
                >
                  <summary>
                    ••••{l.code.slice(-4)} · {l.referrals} {t('人', 'users')}
                  </summary>
                  <div className="m-stack">
                    <span>
                      {t('首单', 'First order')} {l.first_bps / 100}% · {t('后续订单', 'Subsequent')}{' '}
                      {l.renew_bps / 100}%
                    </span>
                    <div className="m-qr">
                      <QRCodeSVG size={148} value={url} />
                    </div>
                    <div className="actions">
                      <Copy value={url} title={t('复制邀请链接', 'Copy invite URL')} />
                      <Copy value={l.code} title={t('复制邀请码', 'Copy code')} />
                    </div>
                  </div>
                </details>
              )
            })}
          </State>
          <p className="muted">
            {t(
              '按实际支付金额计佣，充值不计入。冻结期满后结算，退款可能导致佣金冲正。',
              'Commissions use actual payments excluding top-ups. They settle after a hold and can reverse on refunds.',
            )}
          </p>
        </section>
        <section className="card m-stack">
          <h2>{t('佣金账户', 'Commissions')}</h2>
          <State q={q} empty={!balances.length}>
            {balances.map((b) => {
              const earned = history.rows
                .filter((r) => r.currency === b.currency && r.state !== 'reversed')
                .reduce((n, x) => n + BigInt(x.amount), 0n)
              return (
                <dl key={b.currency} className="m-list">
                  <dt>{t('可用', 'Available')}</dt>
                  <dd>{money(b.commission, b.currency)}</dd>
                  <dt>{t('冻结', 'Frozen')}</dt>
                  <dd>{money(b.frozen, b.currency)}</dd>
                  {history.data && (
                    <>
                      <dt>
                        {history.hasMore
                          ? t('已加载佣金合计', 'Loaded commissions')
                          : t('累计佣金', 'Total commissions')}
                      </dt>
                      <dd>{money(String(earned), b.currency)}</dd>
                    </>
                  )}
                </dl>
              )
            })}
            {selected && (
              <form
                className="m-stack"
                onSubmit={(e) => {
                  e.preventDefault()
                  if (!valid) return
                  void task.run(
                    async () => {
                      await task.send(cash ? '/affiliate/withdrawals' : '/affiliate/transfers', {
                        amount: value,
                        currency: cur,
                        ...(cash ? { destination } : {}),
                      })
                      setAmount('')
                      setDestination('')
                      q.reload()
                      withdrawals.reload()
                    },
                    money(value!, cur) +
                      ' · ' +
                      (cash
                        ? t('确认申请提现？', 'Request withdrawal?')
                        : t(
                            '转入钱包后不可提现，继续？',
                            'Wallet transfers cannot be withdrawn. Continue?',
                          )),
                  )
                }}
              >
                <label>
                  {t('操作', 'Action')}
                  <select
                    value={cash ? 'withdraw' : 'transfer'}
                    onChange={(e) => {
                      out(e.target.value === 'withdraw')
                      setDestination('')
                    }}
                  >
                    <option value="transfer">{t('转入钱包', 'Transfer to wallet')}</option>
                    {q.data?.withdrawal && <option value="withdraw">{t('申请提现', 'Withdraw')}</option>}
                  </select>
                </label>
                {!q.data?.withdrawal && <small>{t('当前未开放提现', 'Withdrawals unavailable')}</small>}
                <div className="grid two">
                  <label>
                    {t('币种', 'Currency')}
                    <select value={cur} onChange={(e) => setCurrency(e.target.value)}>
                      {balances.map((x) => (
                        <option key={x.currency}>{x.currency}</option>
                      ))}
                    </select>
                  </label>
                  <label>
                    {t('金额', 'Amount')}
                    <input
                      inputMode="decimal"
                      required
                      value={amount}
                      onChange={(e) => setAmount(e.target.value)}
                    />
                  </label>
                </div>
                {cash && (
                  <label>
                    {t('收款信息', 'Payout destination')}
                    <input
                      type="password"
                      autoComplete="off"
                      maxLength={256}
                      required
                      value={destination}
                      onChange={(e) => setDestination(e.target.value)}
                    />
                  </label>
                )}
                <button className="primary" disabled={task.busy || !valid}>
                  {t('确认提交', 'Submit')}
                </button>
              </form>
            )}
          </State>
        </section>
      </div>
      <section className="card m-stack">
        <h2>{t('佣金明细', 'Commission history')}</h2>
        <State q={history}>
          <Table
            exportName="commissions"
            head={[
              t('时间', 'Date'),
              t('金额', 'Amount'),
              t('比例', 'Rate'),
              t('状态', 'Status'),
              t('解冻日', 'Release'),
            ]}
            rows={history.rows.map((r) => ({
              id: r.id,
              text: [
                r.created_at,
                r.currency + ' ' + r.amount,
                String(r.rate_bps),
                r.state,
                r.release_at,
              ],
              cells: [
                date(r.created_at),
                money(r.amount, r.currency),
                r.rate_bps / 100 + '%',
                <Badge state={r.state} />,
                date(r.release_at),
              ],
            }))}
          />
          {history.pager}
        </State>
      </section>
      <section className="card m-stack">
        <h2>{t('提现记录', 'Withdrawals')}</h2>
        <State q={withdrawals}>
          <Table
            head={[t('时间', 'Date'), t('金额', 'Amount'), t('状态', 'Status'), t('备注', 'Note')]}
            rows={withdrawals.rows.map((r) => ({
              id: r.id,
              text: [r.created_at, r.currency + ' ' + r.amount, r.state, r.note],
              cells: [
                date(r.created_at),
                money(r.amount, r.currency),
                <Badge state={r.state} />,
                r.note,
              ],
            }))}
          />
          {withdrawals.pager}
        </State>
      </section>
    </>
  )
}

export { Messages } from './InboxPage'

function NewTicket() {
  const { t } = useUI(),
    task = useAction()
  const refund = new URLSearchParams(location.search).get('refund')
  const order = useData<Data<'OrderResult'>>(
    refund && /^[a-f\d-]{36}$/i.test(refund) ? '/orders/' + refund : null,
  )
  const [body, setBody] = useState('')
  const [subject, setSubject] = useState('')
  const title = refund ? t('退款申请 ', 'Refund request ') + (order.data?.number ?? '') : subject.trim()
  return (
    <>
      <Header title={refund ? t('申请人工退款', 'Request refund review') : t('新建工单', 'New ticket')}>
        <a href="/app/tickets">{t('返回工单', 'Back to tickets')}</a>
      </Header>
      <form
        className="card m-stack"
        onSubmit={(e) => {
          e.preventDefault()
          const data = Object.fromEntries(new FormData(e.currentTarget))
          if (!body.trim() || !title || (refund && order.data?.state !== 'completed')) return
          void task.run(
            async () => {
              const r = await api<Data<'OpenedResult'>>('/tickets', {
                body: {
                  refund_order_id: refund || undefined,
                  category: refund ? 'refund' : data.category,
                  subject: title,
                  body: body.trim(),
                  priority: data.priority,
                },
              })
              go('/app/tickets/' + r.id)
            },
            refund ? t('确认提交退款审核工单？', 'Submit a refund review ticket?') : undefined,
          )
        }}
      >
        {refund ? (
          <State q={order}>
            <p>
              {title} · {order.data && money(order.data.amount, order.data.currency)}
            </p>
            <p className="muted">
              {t(
                '提交后由客服审核，可在工单中跟进。最终退款以订单和钱包流水为准。',
                'Follow the review in this ticket. Verify any refund in orders and wallet history.',
              )}
            </p>
          </State>
        ) : (
          <>
            <label>
              {t('主题', 'Subject')}
              <input
                maxLength={120}
                required
                value={subject}
                onChange={(e) => setSubject(e.target.value)}
              />
            </label>
            <label>
              {t('类别', 'Category')}
              <select name="category">
                {['technical', 'subscription', 'billing', 'other'].map((k, i) => (
                  <option key={k} value={k}>
                    {
                      [
                        t('技术支持', 'Technical'),
                        t('订阅', 'Subscription'),
                        t('支付', 'Billing'),
                        t('其他', 'Other'),
                      ][i]
                    }
                  </option>
                ))}
              </select>
            </label>
          </>
        )}
        <label>
          {t('优先级', 'Priority')}
          <select name="priority" defaultValue="normal">
            {['low', 'normal', 'high'].map((s) => (
              <option value={s} key={s}>
                {label(t, s)}
              </option>
            ))}
          </select>
        </label>
        <label>
          {t('详细说明', 'Details')}
          <textarea
            rows={7}
            value={body}
            onChange={(e) => setBody(e.target.value)}
            maxLength={10000}
            required
          />
        </label>
        <small>
          {t(
            '提交后可在消息下添加附件。请勿填写密码、完整卡号或密钥。',
            'Attach files after submitting. Never include passwords, full card numbers or keys.',
          )}
        </small>
        {task.alert}
        <button
          className="primary"
          disabled={
            task.busy ||
            !body.trim() ||
            !title ||
            (!!refund && (order.data?.state !== 'completed' || order.data.kind === 'deposit'))
          }
        >
          {t('提交工单', 'Submit ticket')}
        </button>
      </form>
    </>
  )
}

function Thread({ id }: { id: string }) {
  const { t } = useUI(),
    task = useAction()
  const path = '/tickets/' + id
  const q = useData<Data<'ThreadResult'>>(path)
  const [reply, setReply] = useState('')
  const ticket = q.data?.ticket
  return (
    <>
      <Header title={ticket?.subject ?? t('工单详情', 'Conversation')}>
        <a href="/app/tickets">{t('全部工单', 'All tickets')}</a>
        <button onClick={q.reload}>{t('刷新', 'Refresh')}</button>
        {ticket && ticket.state !== 'closed' && (
          <button
            className="danger"
            disabled={task.busy}
            onClick={() =>
              void task.run(
                async () => {
                  await api(path + '/close', { method: 'POST' })
                  q.reload()
                },
                t('关闭后不可再回复，确认吗？', 'Close ticket? Replies will be disabled.'),
              )
            }
          >
            {t('关闭工单', 'Close ticket')}
          </button>
        )}
      </Header>
      <State q={q}>
        {ticket && (
          <section className="card m-stack">
            <div className="m-between">
              <span className="m-line">
                <Ticket size={16} />
                {ticket.category} · {label(t, ticket.priority)}
              </span>
              {ticket.refund_order_id && (
                <a className="btn" href={'/app/orders/' + ticket.refund_order_id}>
                  {t('查看订单与退款进度', 'Order and refund status')}
                </a>
              )}
              <Badge state={ticket.state} />
            </div>
            {q.data?.messages.map((m) => (
              <article key={m.id} className={'m-stack m-bubble' + (m.from_staff ? ' staff' : '')}>
                <div className="m-between">
                  <b>{m.from_staff ? t('客服', 'Support') : t('我', 'You')}</b>
                  <small>{date(m.created_at)}</small>
                </div>
                <p className="m-pre">{m.body}</p>
                {m.attachments.map((file) => (
                  <div key={file.id}>
                    <button
                      disabled={task.busy}
                      onClick={() =>
                        void task.run(async () => {
                          const b = await api<Blob>(path + '/attachments/' + file.id, { blob: true })
                          download(b, file.filename)
                        })
                      }
                    >
                      <FileDown size={16} />
                      {file.filename} · {bytes(file.size_bytes)}
                    </button>
                  </div>
                ))}
                {!m.from_staff &&
                  ticket.state !== 'closed' &&
                  m.attachments.length < 3 &&
                  Date.now() - Date.parse(m.created_at) < 1800000 && (
                    <label>
                      <span className="m-line">
                        <Paperclip size={15} />
                        {t('添加附件', 'Attach file')} · ≤ 5 MiB
                      </span>
                      <input
                        disabled={task.busy}
                        type="file"
                        accept="image/png,image/jpeg,image/gif,image/webp,application/pdf,text/plain"
                        onChange={(e) => {
                          const f = e.target.files?.[0]
                          e.target.value = ''
                          if (!f) return
                          void task.run(async () => {
                            if (
                              !f.size ||
                              f.size > 5 * 1024 * 1024 ||
                              ![
                                'image/png',
                                'image/jpeg',
                                'image/gif',
                                'image/webp',
                                'application/pdf',
                                'text/plain',
                              ].includes(f.type)
                            )
                              throw new Error(
                                t('文件类型或大小不符合要求', 'Unsupported file type or size'),
                              )
                            await api(
                              path +
                                '/messages/' +
                                m.id +
                                '/attachments?filename=' +
                                encodeURIComponent(f.name),
                              { body: f },
                            )
                            q.reload()
                          })
                        }}
                      />
                    </label>
                  )}
              </article>
            ))}
            {ticket.state !== 'closed' && (
              <form
                className="m-stack"
                onSubmit={(e) => {
                  e.preventDefault()
                  if (!reply.trim()) return
                  void task.run(async () => {
                    await api(path + '/messages', { body: { body: reply.trim() } })
                    setReply('')
                    q.reload()
                  })
                }}
              >
                <label>
                  {t('回复', 'Reply')}
                  <textarea
                    value={reply}
                    rows={4}
                    onChange={(e) => setReply(e.target.value)}
                    maxLength={10000}
                    required
                  />
                </label>
                <button className="primary" disabled={task.busy || !reply.trim()}>
                  {t('发送回复', 'Send reply')}
                </button>
              </form>
            )}
            {task.alert}
          </section>
        )}
      </State>
    </>
  )
}
export function Tickets({ id }: { id?: string }) {
  const { t } = useUI()
  const q = usePages<Data<'TicketsResult'>[number]>(id ? null : '/tickets', (x) => x.id)
  const [status, set] = useState('')
  if (id === 'new') return <NewTicket />
  if (id) return <Thread id={id} />
  return (
    <>
      <Header title={t('工单中心', 'Help desk')}>
        <a href="/app/tickets/new" className="btn primary">
          <Plus size={15} />
          {t('新建工单', 'New ticket')}
        </a>
      </Header>
      <section className="card m-stack">
        <div className="actions">
          {['', 'open', 'waiting', 'closed'].map((s) => (
            <button key={s} className={s === status ? 'primary' : ''} onClick={() => set(s)}>
              {s ? label(t, s) : t('全部', 'All')}
            </button>
          ))}
        </div>
        <State q={q}>
          <Table
            head={[
              t('主题', 'Subject'),
              t('类别', 'Category'),
              t('优先级', 'Priority'),
              t('状态', 'Status'),
              t('最后更新', 'Updated'),
            ]}
            rows={q.rows
              .filter((x) => !status || status === x.state)
              .map((r) => ({
                id: r.id,
                text: [r.subject, r.category, r.priority, r.state, r.updated_at],
                cells: [
                  <a href={'/app/tickets/' + r.id}>{r.subject}</a>,
                  r.category,
                  label(t, r.priority),
                  <Badge state={r.state} />,
                  date(r.updated_at),
                ],
              }))}
          />
          {q.pager}
        </State>
      </section>
    </>
  )
}
