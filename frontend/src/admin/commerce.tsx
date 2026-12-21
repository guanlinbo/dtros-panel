import { useState } from 'react'
import { api, useData, useUI, money, date } from '../core'
import { label, value, numberValue, units, uuid, query, type Result, type Order } from './tools'
import {
  Head,
  Field,
  Toggle,
  Filter,
  Table,
  State,
  ID,
  Load,
  Modal,
  usePage,
  useAccess,
  Secret,
} from './kit'
import { CompleteOrder, completable } from './AdminTools'
import { RedeemCodes } from './RedeemCodes'

type Channel = Result<'ChannelsResult'>[number]
type Reconcile = Result<'ReconciliationsResult'>[number]
type Coupon = Result<'CouponsResult'>[number]
type Withdrawal = Result<'WithdrawalResult'>

export function Finance() {
  const { t } = useUI()
  const [state, set] = useState(''),
    [open, filter] = useState(true)
  const orders = usePage<Order>(query('/admin/orders', { state }), (r) => r.id)
  const channels = useData<Channel[]>('/admin/payment-channels')
  const records = usePage<Reconcile>(
    query('/admin/reconciliations', { status: open ? 'open' : '' }),
    (r) => r.id,
  )
  const [detail, show] = useState<Order>()
  const [manual, complete] = useState<Order>()
  const finance = useAccess('finance.adjust')
  const [channel, edit] = useState<Channel | 'new'>()
  const [resolution, resolve] = useState<Reconcile>()
  const reports = useAccess('reports.read')
  const accounts = useAccess('users.read')
  return (
    <>
      <Head title={t('财务管理', 'Finance')}>
        {reports && <a href="/admin/reports">{t('报表与导出', 'Reports and exports')}</a>}
      </Head>
      <section className="card stack">
        <div className="adm-tools">
          <h2>{t('订单', 'Orders')}</h2>
          <Filter
            choices={[
              'pending',
              'paying',
              'paid',
              'fulfilling',
              'completed',
              'cancelled',
              'expired',
              'refunding',
              'refunded',
              'failed',
            ]}
            state={state}
            set={set}
          />
        </div>
        <Load res={orders}>
          {(rows) => (
            <Table
              rows={rows}
              keyOf={(r) => r.id}
              search={(r) => [r.id, r.user_id, r.number, r.currency, r.kind].join(' ')}
              columns={[
                [
                  t('订单编号', 'Order number'),
                  (r) => <button onClick={() => show(r)}>{r.number}</button>,
                  (r) => r.number,
                ],
                [
                  t('用户', 'User'),
                  (r) =>
                    accounts ? (
                      <a href={'/admin/users/' + r.user_id}>{r.user_id.slice(0, 8)}</a>
                    ) : (
                      <ID id={r.user_id} />
                    ),
                ],
                [t('类型', 'Type'), (r) => label(t, r.kind)],
                [t('状态', 'State'), (r) => <State value={r.state} />],
                [t('金额', 'Total'), (r) => money(r.amount, r.currency), (r) => BigInt(r.amount)],
                [t('创建', 'Created'), (r) => date(r.created_at), (r) => r.created_at],
              ]}
            />
          )}
        </Load>
        {orders.nav}
      </section>
      <section className="card stack">
        <div className="adm-tools">
          <h2>{t('支付渠道', 'Payment channels')}</h2>
          <button onClick={() => edit('new')}>{t('添加测试渠道', 'Add test channel')}</button>
        </div>
        <Load res={channels}>
          {(rows) => (
            <Table
              keyOf={(r) => r.id}
              rows={rows}
              search={(r) => r.name}
              columns={[
                [t('名称', 'Name'), (r) => r.name, (r) => r.name],
                [
                  t('服务商', 'Provider'),
                  (r) => (r.provider === 'balance' ? t('账户余额', 'Balance') : 'Mock'),
                ],
                [t('费率', 'Fee'), (r) => r.fee_bps / 100 + '%'],
                [
                  t('状态', 'State'),
                  (r) => (r.enabled ? t('已启用', 'Enabled') : t('已停用', 'Disabled')),
                ],
                [
                  t('操作', 'Actions'),
                  (r) =>
                    r.provider === 'mock' ? (
                      <button onClick={() => edit(r)}>
                        {r.enabled ? t('停用', 'Disable') : t('启用', 'Enable')}
                      </button>
                    ) : (
                      t('内置', 'Built-in')
                    ),
                ],
              ]}
            />
          )}
        </Load>
      </section>
      <section className="card stack">
        <div className="adm-tools">
          <h2>{t('对账差异', 'Reconciliations')}</h2>
          <label className="adm-check">
            <input type="checkbox" checked={open} onChange={(e) => filter(e.target.checked)} />
            {t('仅待处理', 'Unresolved only')}
          </label>
        </div>
        <Load res={records}>
          {(rows) => (
            <Table
              rows={rows}
              keyOf={(r) => r.id}
              search={(r) => r.order_id + ' ' + r.payment_id}
              columns={[
                [t('订单 ID', 'Order ID'), (r) => <ID id={r.order_id} />],
                [t('支付 ID', 'Payment ID'), (r) => <ID id={r.payment_id} />],
                [t('预期', 'Expected'), (r) => money(r.amount, r.currency) + ' · ' + r.payment_state],
                [
                  t('实际', 'Observed'),
                  (r) => money(r.observed_amount, r.currency) + ' · ' + r.observed_state,
                ],
                [t('记录时间', 'Recorded'), (r) => date(r.created_at), (r) => r.created_at],
                [
                  t('处理', 'Resolution'),
                  (r) =>
                    r.resolved_at ? (
                      date(r.resolved_at)
                    ) : (
                      <button onClick={() => resolve(r)}>{t('标记已处理', 'Resolve')}</button>
                    ),
                ],
              ]}
            />
          )}
        </Load>
        {records.nav}
      </section>
      {detail && (
        <Modal
          title={t('订单详情', 'Order details')}
          close={() => show(undefined)}
          danger
          action={t('全额退至钱包', 'Refund to wallet')}
          submit={
            detail.state === 'completed' && detail.kind !== 'deposit'
              ? async (f) => {
                  await api('/admin/orders/' + detail.id + '/refund', {
                    body: { revoke: f.has('revoke'), otp: value(f, 'otp') },
                  })
                  orders.reload()
                }
              : undefined
          }
        >
          <b>{detail.number}</b>
          <ID id={detail.id} />
          <span>
            {money(detail.amount, detail.currency)} · {label(t, detail.kind)} · {label(t, detail.state)}
          </span>
          <span>
            {t('创建', 'Created')} · {date(detail.created_at)}
          </span>
          <span>
            {t('支付截止', 'Payment deadline')} · {date(detail.expires_at)}
          </span>
          {finance && completable(detail) && (
            <button
              type="button"
              onClick={() => {
                complete(detail)
                show(undefined)
              }}
            >
              {t('人工补单', 'Record offline payment')}
            </button>
          )}
          {detail.state === 'completed' && detail.kind !== 'deposit' && (
            <>
              <p>
                {t(
                  '仅支持全额退回账户钱包，不会原路退还。',
                  'This full refund goes to the account wallet only.',
                )}
              </p>
              <Toggle name="revoke">
                {t('同时撤销关联订阅', 'Also revoke the linked subscription')}
              </Toggle>
            </>
          )}
        </Modal>
      )}
      {manual && (
        <CompleteOrder order={manual} close={() => complete(undefined)} reload={orders.reload} />
      )}
      {channel && (
        <Modal
          close={() => edit(undefined)}
          title={
            channel === 'new'
              ? t('新增 Mock 渠道', 'New Mock channel')
              : channel.enabled
                ? t('停用渠道', 'Disable channel')
                : t('启用渠道', 'Enable channel')
          }
          danger={channel !== 'new'}
          submit={async (f) => {
            const otp = value(f, 'otp')
            if (channel === 'new')
              await api('/admin/payment-channels', {
                body: {
                  name: value(f, 'name'),
                  fee_bps: numberValue(f, 'bps'),
                  secret_ref: value(f, 'ref'),
                  otp,
                },
              })
            else
              await api('/admin/payment-channels/' + channel.id, {
                method: 'PATCH',
                body: { enabled: !channel.enabled, otp },
              })
            channels.reload()
          }}
        >
          <p>
            {t(
              '仅限开发测试。请使用已配置的密钥引用名，不要输入密钥。',
              'For development only. Enter a configured alias, never a secret.',
            )}
          </p>
          {channel === 'new' ? (
            <>
              <Field label={t('渠道名称', 'Name')} name="name" maxLength={64} />
              <Field label={t('密钥引用名', 'Secret alias')} name="ref" pattern="[a-z0-9_\-]{1,64}" />
              <Field
                name="bps"
                label={t('费率（基点）', 'Fee in basis points')}
                type="number"
                defaultValue={0}
                min={0}
                max={10000}
              />
            </>
          ) : (
            <strong>{channel.name}</strong>
          )}
        </Modal>
      )}
      {resolution && (
        <Modal
          close={() => resolve(undefined)}
          title={t('标记已处理', 'Mark resolved')}
          danger
          submit={async (f) => {
            await api('/admin/reconciliations/' + resolution.id + '/resolve', {
              body: { otp: value(f, 'otp') },
            })
            records.reload()
          }}
        >
          <p>
            {t(
              '确认此差异已人工核对。此操作不会修改账本。',
              'Confirm this item has been investigated. This does not adjust the ledger.',
            )}
          </p>
          <ID id={resolution.id} />
        </Modal>
      )}
    </>
  )
}

function AddCoupon({ close, reload }: { close: () => void; reload: () => void }) {
  const { t } = useUI()
  const [kind, set] = useState('fixed')
  return (
    <Modal
      title={t('新建优惠券', 'Create coupon')}
      close={close}
      submit={async (f) => {
        const start = new Date(value(f, 'starts')),
          end = new Date(value(f, 'ends')),
          amount = units(f, 'amount', true)
        if (!(start < end)) throw Error(t('截止时间必须晚于开始时间', 'End must follow start'))
        if (kind === 'percent' && BigInt(amount) > 10000n)
          throw Error(t('折扣不能超过 10000 基点', 'Discount cannot exceed 10000 basis points'))
        const plan = value(f, 'plan'),
          user = value(f, 'user')
        await api('/admin/coupons', {
          body: {
            code: value(f, 'code').toUpperCase(),
            kind,
            value: amount,
            currency: value(f, 'currency').toUpperCase(),
            minimum: units(f, 'minimum'),
            plan_id: plan || undefined,
            user_id: user || undefined,
            new_only: f.has('new_only'),
            total_limit: value(f, 'total') ? numberValue(f, 'total') : null,
            user_limit: numberValue(f, 'limit'),
            starts_at: start.toISOString(),
            ends_at: end.toISOString(),
            otp: value(f, 'otp'),
          },
        })
        reload()
      }}
    >
      <div className="grid two">
        <Field
          label={t('券码（4–32 位）', 'Code · 4–32 characters')}
          name="code"
          pattern="[a-zA-Z0-9_\-]{4,32}"
        />
        <Field label={t('币种', 'Currency')} name="currency" defaultValue="USD" pattern="[A-Za-z]{3}" />
        <label>
          {t('类型', 'Type')}
          <select value={kind} onChange={(e) => set(e.target.value)}>
            <option value="fixed">{t('固定减免', 'Fixed amount')}</option>
            <option value="percent">{t('比例减免', 'Percentage')}</option>
          </select>
        </label>
        <Field
          label={
            kind === 'fixed'
              ? t('金额（最小单位）', 'Amount in minor units')
              : t('减免基点（100 = 1%）', 'Discount bps · 100 = 1%')
          }
          name="amount"
          pattern="[0-9]{1,19}"
          inputMode="numeric"
        />
        <Field
          name="minimum"
          label={t('最低消费（最小单位）', 'Minimum in minor units')}
          defaultValue="0"
          inputMode="numeric"
          pattern="[0-9]{1,19}"
        />
        <Field
          name="limit"
          label={t('每人限额', 'Uses per user')}
          type="number"
          defaultValue="1"
          min={1}
        />
        <Field
          name="total"
          label={t('总次数（可选）', 'Total limit · optional')}
          type="number"
          min={1}
          required={false}
        />
        <Toggle name="new_only">{t('限新用户', 'New users only')}</Toggle>
        <Field
          name="plan"
          label={t('限定套餐 ID（可选）', 'Plan ID · optional')}
          required={false}
          pattern={uuid}
        />
        <Field
          name="user"
          label={t('限定用户 ID（可选）', 'User ID · optional')}
          required={false}
          pattern={uuid}
        />
        <Field
          name="starts"
          type="datetime-local"
          label={t('开始（设备时间）', 'Starts · device time')}
        />
        <Field name="ends" type="datetime-local" label={t('截止（设备时间）', 'Ends · device time')} />
      </div>
    </Modal>
  )
}

function Review({ id, close, reload }: { id: string; close: () => void; reload: () => void }) {
  const { t } = useUI()
  const res = useData<Withdrawal>('/admin/withdrawals/' + id)
  const r = res.data
  const [action, set] = useState('')
  const valid =
    r?.state === 'pending' ? ['approve', 'reject'] : r?.state === 'approved' ? ['pay', 'reject'] : []
  return (
    <Modal
      title={t('提现详情', 'Withdrawal details')}
      close={close}
      danger
      submit={
        valid.length
          ? async (f) => {
              if (!valid.includes(action)) throw Error(t('请选择操作', 'Choose an action'))
              await api('/admin/withdrawals/' + id + '/review', {
                body: { action, note: value(f, 'note'), otp: value(f, 'otp') },
              })
              reload()
            }
          : undefined
      }
    >
      <Load res={res}>
        {(w) => (
          <>
            <b>
              {money(w.amount, w.currency)} · {label(t, w.state)}
            </b>
            <span>{t('收款信息', 'Destination')}</span>
            {w.destination && <Secret value={w.destination} />}
            <span>{w.note}</span>
          </>
        )}
      </Load>
      {valid.length > 0 && (
        <>
          <label>
            {t('审核操作', 'Review action')}
            <select required value={action} onChange={(e) => set(e.target.value)}>
              <option value="">{t('请选择', 'Choose')}</option>
              {valid.map((v) => (
                <option key={v} value={v}>
                  {label(t, v)}
                </option>
              ))}
            </select>
          </label>
          {action === 'pay' && (
            <p className="error">
              {t(
                '仅在外部打款已经成功后确认。此操作只记账。',
                'Confirm only after an external payout succeeds. This records it in the ledger.',
              )}
            </p>
          )}
          <Field name="note" required={false} label={t('备注', 'Note')} maxLength={200} />
        </>
      )}
    </Modal>
  )
}

export function Marketing() {
  const { t } = useUI()
  const [state, set] = useState(''),
    [mode, open] = useState('')
  const [item, disable] = useState<Coupon>()
  const [wid, review] = useState('')
  const coupons = usePage<Coupon>('/admin/coupons', (r) => r.id)
  const settings = useData<Result<'AffiliateSettingsResult'>>('/admin/affiliate/settings')
  const history = usePage<Withdrawal>(query('/admin/withdrawals', { state }), (r) => r.id)
  const close = () => open('')
  return (
    <>
      <Head title={t('营销管理', 'Marketing')}>
        <button onClick={() => open('invite')}>{t('调整邀请码佣金', 'Set referral rates')}</button>
        <button className="primary" onClick={() => open('add')}>
          {t('新建优惠券', 'New coupon')}
        </button>
      </Head>
      <section className="card">
        <Load res={coupons}>
          {(rows) => (
            <Table
              caption={t('优惠券', 'Coupons')}
              rows={rows}
              keyOf={(r) => r.id}
              search={(r) => r.code + ' ' + r.id}
              columns={[
                [t('券码', 'Code'), (r) => r.code, (r) => r.code],
                [
                  t('减免', 'Discount'),
                  (r) => (r.kind === 'fixed' ? money(r.value, r.currency) : Number(r.value) / 100 + '%'),
                ],
                [t('消费门槛', 'Minimum'), (r) => money(r.minimum, r.currency)],
                [t('占用 / 总数', 'Taken / limit'), (r) => r.taken + ' / ' + (r.total_limit ?? '∞')],
                [t('截止时间', 'Ends'), (r) => date(r.ends_at), (r) => r.ends_at],
                [
                  t('操作', 'Action'),
                  (r) =>
                    r.disabled_at ? (
                      t('已停用', 'Disabled')
                    ) : (
                      <button onClick={() => disable(r)}>{t('停用', 'Disable')}</button>
                    ),
                ],
              ]}
            />
          )}
        </Load>
        {coupons.nav}
      </section>
      <RedeemCodes />
      <section className="card">
        <Load res={settings}>
          {(s) => (
            <div className="adm-tools">
              <h2>
                {t('提现申请', 'New withdrawals')} ·{' '}
                {s.withdrawal ? t('已启用', 'Enabled') : t('已停用', 'Disabled')}
              </h2>
              <button onClick={() => open('settings')}>
                {s.withdrawal ? t('暂停申请', 'Pause requests') : t('允许申请', 'Enable requests')}
              </button>
            </div>
          )}
        </Load>
      </section>
      <section className="card stack">
        <div className="adm-tools">
          <h2>{t('提现记录', 'Withdrawal history')}</h2>
          <Filter choices={['pending', 'approved', 'rejected', 'paid']} state={state} set={set} />
        </div>
        <Load res={history}>
          {(rows) => (
            <Table
              rows={rows}
              keyOf={(r) => r.id}
              search={(r) => r.id + ' ' + r.user_id}
              columns={[
                ['ID', (r) => <ID id={r.id} />],
                [t('用户', 'User'), (r) => <ID id={r.user_id} />],
                [t('申请时间', 'Requested'), (r) => date(r.created_at), (r) => r.created_at],
                [t('金额', 'Amount'), (r) => money(r.amount, r.currency)],
                [t('状态', 'State'), (r) => <State value={r.state} />],
                [
                  t('操作', 'Actions'),
                  (r) => <button onClick={() => review(r.id)}>{t('查看', 'Review')}</button>,
                ],
              ]}
            />
          )}
        </Load>
        {history.nav}
      </section>
      {wid && <Review id={wid} close={() => review('')} reload={history.reload} />}
      {item && (
        <Modal
          title={t('停用优惠券', 'Disable coupon')}
          close={() => disable(undefined)}
          danger
          submit={async (f) => {
            await api('/admin/coupons/' + item.id + '/disable', { body: { otp: value(f, 'otp') } })
            coupons.reload()
          }}
        >
          <b>{item.code}</b>
        </Modal>
      )}
      {mode === 'add' && <AddCoupon close={close} reload={coupons.reset} />}
      {mode === 'settings' && settings.data && (
        <Modal
          title={t('更改提现设置', 'Change withdrawal settings')}
          danger
          close={close}
          submit={async (f) => {
            await api('/admin/affiliate/settings', {
              method: 'PUT',
              body: { withdrawal: !settings.data?.withdrawal, otp: value(f, 'otp') },
            })
            settings.reload()
          }}
        >
          {settings.data.withdrawal
            ? t('暂停新提现申请', 'Pause new requests')
            : t('允许新提现申请', 'Enable new requests')}
        </Modal>
      )}
      {mode === 'invite' && (
        <Modal
          title={t('设置邀请码佣金', 'Set invite commission')}
          close={close}
          danger
          submit={async (f) => {
            await api('/admin/invites/' + value(f, 'invite'), {
              method: 'PATCH',
              body: {
                first_bps: numberValue(f, 'first'),
                renew_bps: numberValue(f, 'renew'),
                otp: value(f, 'otp'),
              },
            })
          }}
        >
          <Field label={t('邀请码记录 ID', 'Invite ID')} name="invite" pattern={uuid} />
          <Field
            label={t('首单佣金（基点）', 'Initial commission · bps')}
            type="number"
            min="0"
            max="10000"
            name="first"
          />
          <Field
            label={t('续费佣金（基点）', 'Renewal commission · bps')}
            type="number"
            min="0"
            max="10000"
            name="renew"
          />
        </Modal>
      )}
    </>
  )
}
