import { useRef } from 'react'
import { api, useUI, money } from '../core'
import { value, type Order } from './tools'
import { Field, ID, Modal, Secret } from './kit'

// 管理端用户与资金工具（决策 0016）。资金操作的幂等键在弹窗内保持不变：
// 网络中断后重试同一内容复用同一键，服务端只记账一次；改动内容后换新键。
function useIdempotency() {
  const last = useRef({ args: '', key: '' })
  return (args: unknown) => {
    const s = JSON.stringify(args)
    if (last.current.args !== s) last.current = { args: s, key: crypto.randomUUID() }
    return last.current.key
  }
}

export function signedUnits(v: string) {
  const s = v.trim()
  if (!/^-?[1-9][0-9]{0,18}$/.test(s)) throw new RangeError('amount')
  const n = BigInt(s)
  if (n > 9223372036854775807n || n < -9223372036854775807n) throw new RangeError('amount')
  return n.toString()
}

export function CreateUser({ close, reload }: { close: () => void; reload: () => void }) {
  const { t } = useUI()
  return (
    <Modal
      title={t('新建用户', 'New account', '新建用戶')}
      close={close}
      submit={async (f) => {
        await api('/admin/users', {
          body: {
            email: value(f, 'email'),
            status: value(f, 'status'),
            display_name: value(f, 'display_name'),
            otp: value(f, 'otp'),
          },
        })
        reload()
      }}
    >
      <Field label={t('邮箱', 'Email', '郵箱')} name="email" type="email" maxLength={254} />
      <Field
        label={t('显示名（可选）', 'Display name (optional)', '顯示名稱（可選）')}
        name="display_name"
        maxLength={120}
        required={false}
      />
      <label className="field">
        {t('初始状态', 'Initial status', '初始狀態')}
        <select name="status" defaultValue="active">
          <option value="active">{t('正常', 'Active', '正常')}</option>
          <option value="pending">{t('待审核', 'Pending review', '待審核')}</option>
        </select>
      </label>
      <p>
        {t(
          '不设初始密码。请让用户在登录页使用“找回密码”，通过邮箱验证码自行设置。',
          'No initial password is set. Ask the user to choose one with “Forgot password” on the sign-in page.',
          '不設初始密碼。請讓用戶在登入頁使用「找回密碼」，以郵箱驗證碼自行設定。',
        )}
      </p>
    </Modal>
  )
}

type Profile = { id: string; email: string; display_name?: string | null }

export function EditUser({
  user,
  close,
  reload,
}: {
  user: Profile
  close: () => void
  reload: () => void
}) {
  const { t } = useUI()
  return (
    <Modal
      title={t('编辑资料', 'Edit profile', '編輯資料')}
      close={close}
      submit={async (f) => {
        await api('/admin/users/' + user.id, {
          method: 'PATCH',
          body: {
            email: value(f, 'email'),
            display_name: value(f, 'display_name'),
            otp: value(f, 'otp'),
          },
        })
        reload()
      }}
    >
      <ID id={user.id} />
      <Field
        label={t('邮箱', 'Email', '郵箱')}
        name="email"
        type="email"
        maxLength={254}
        defaultValue={user.email}
      />
      <Field
        label={t('显示名（留空清除）', 'Display name (blank clears it)', '顯示名稱（留空清除）')}
        name="display_name"
        maxLength={120}
        required={false}
        defaultValue={user.display_name ?? ''}
      />
      <p>
        {t(
          '修改邮箱会撤销该用户全部登录会话，并需要重新验证邮箱。',
          'Changing the email signs the user out everywhere and clears email verification.',
          '修改郵箱會撤銷該用戶全部登入會話，並需要重新驗證郵箱。',
        )}
      </p>
    </Modal>
  )
}

export function AdjustBalance({
  user,
  currencies,
  close,
  reload,
}: {
  user: Profile
  currencies: string[]
  close: () => void
  reload: () => void
}) {
  const { t } = useUI()
  const key = useIdempotency()
  const options = currencies.length ? currencies : ['USD']
  return (
    <Modal
      title={t('调整余额', 'Adjust balance', '調整餘額')}
      close={close}
      danger
      submit={async (f) => {
        const body = {
          amount: signedUnits(value(f, 'amount')),
          currency: value(f, 'currency'),
          reason: value(f, 'reason'),
        }
        await api('/admin/users/' + user.id + '/balance', {
          body: { ...body, otp: value(f, 'otp') },
          headers: { 'Idempotency-Key': key([user.id, body]) },
        })
        reload()
      }}
    >
      <div className="actions">
        <ID id={user.id} />
        <Secret value={user.email} />
      </div>
      <Field
        label={t(
          '金额（最小货币单位，正数补发、负数扣回）',
          'Amount in minor units (positive credits, negative debits)',
          '金額（最小貨幣單位，正數補發、負數扣回）',
        )}
        name="amount"
        inputMode="numeric"
        pattern="-?[1-9][0-9]{0,18}"
      />
      <label className="field">
        {t('币种', 'Currency', '幣種')}
        <select name="currency" defaultValue={options[0]}>
          {options.map((c) => (
            <option key={c}>{c}</option>
          ))}
        </select>
      </label>
      <Field
        label={t('原因（写入审计）', 'Reason (audited)', '原因（寫入審計）')}
        name="reason"
        maxLength={200}
      />
      <p>
        {t(
          '调整写入不可变账本，扣回后余额不能为负；需撤销时请再做一笔反向调整。',
          'Adjustments are posted to the immutable ledger and cannot overdraw the wallet. Post an opposite adjustment to undo one.',
          '調整寫入不可變帳本，扣回後餘額不能為負；需撤銷時請再做一筆反向調整。',
        )}
      </p>
    </Modal>
  )
}

export const completable = (o: Order) => o.state === 'pending' || o.state === 'expired'

export function CompleteOrder({
  order,
  close,
  reload,
}: {
  order: Order
  close: () => void
  reload: () => void
}) {
  const { t } = useUI()
  const key = useIdempotency()
  return (
    <Modal
      title={t('人工补单', 'Record offline payment', '人工補單')}
      close={close}
      danger
      action={t('确认已收款并履约', 'Mark paid and fulfil', '確認已收款並履約')}
      submit={async (f) => {
        const reason = value(f, 'reason')
        await api('/admin/orders/' + order.id + '/complete', {
          body: { reason, otp: value(f, 'otp') },
          headers: { 'Idempotency-Key': key([order.id, reason]) },
        })
        reload()
      }}
    >
      <b>{order.number}</b>
      <ID id={order.id} />
      <span>{money(order.amount, order.currency)}</span>
      <Field
        label={t(
          '收款凭据或原因（写入审计）',
          'Payment reference or reason (audited)',
          '收款憑據或原因（寫入審計）',
        )}
        name="reason"
        maxLength={200}
      />
      <p>
        {t(
          '仅在确认线下已足额收款后使用。系统按支付成功路径入账并开通，库存不足或用户不可用时整单拒绝。',
          'Use only after the full amount was received offline. The order is booked and fulfilled like a successful payment, and is rejected as a whole if stock or the account is unavailable.',
          '僅在確認線下已足額收款後使用。系統按支付成功路徑入帳並開通，庫存不足或用戶不可用時整單拒絕。',
        )}
      </p>
    </Modal>
  )
}
