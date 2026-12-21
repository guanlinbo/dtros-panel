import { useState } from 'react'
import { Gift } from 'lucide-react'
import { ApiError, useUI, money, bytes } from '../core'
import { useAction, useSubs } from './shared'
import { type Data, type Sub, type Translate } from './logic'

type Result = Data<'RedeemResult'>
type Reset = Data<'ResetTrafficResult'>

// 兑换失败时服务端以具体错误码说明原因，这里换成用户能理解的话。
function refusal(t: Translate, e: unknown) {
  if (!(e instanceof ApiError)) return e
  const reasons: Record<string, string> = {
    code_expired: t('兑换码不在有效期内', 'This code is not valid at this time', '兌換碼不在有效期內'),
    code_exhausted: t('兑换码已被用完', 'This code has been fully used', '兌換碼已被用完'),
    code_already_redeemed: t(
      '你已兑换过这个码',
      'You have already redeemed this code',
      '你已兌換過這個碼',
    ),
    code_disabled: t('兑换码已停用', 'This code has been disabled', '兌換碼已停用'),
    subscription_ineligible: t(
      '所选订阅不适用：需为有效、有到期时间的订阅，且符合兑换码限定的套餐',
      'The selected subscription is not eligible: it must be active, have an expiry date and match the plan of the code',
      '所選訂閱不適用：需為有效、有到期時間的訂閱，且符合兌換碼限定的方案',
    ),
    not_found: t('兑换码无效', 'Invalid code', '兌換碼無效'),
    invalid_request: t(
      '请核对兑换码；时长和流量类兑换码需要选择订阅',
      'Check the code. Day and traffic codes need a subscription.',
      '請核對兌換碼；時長和流量類兌換碼需要選擇訂閱',
    ),
  }
  return reasons[e.code] ? Error(reasons[e.code]) : e
}

/** 兑换码输入。时长与流量类兑换码作用于用户选择的本人有效订阅。 */
export function RedeemForm({ done }: { done: () => void }) {
  const { t, toast } = useUI(),
    task = useAction()
  const subs = useSubs().rows
  const [code, setCode] = useState(''),
    [sub, setSub] = useState('')
  const active = subs.filter((s) => s.state === 'active')
  return (
    <form
      className="card m-stack"
      onSubmit={(e) => {
        e.preventDefault()
        void task.run(async () => {
          let r: Result
          try {
            r = await task.send<Result>('/redeem', {
              code: code.trim(),
              ...(sub ? { subscription_id: sub } : {}),
            })
          } catch (err) {
            throw refusal(t, err)
          }
          setCode('')
          setSub('')
          done()
          toast(
            t('兑换成功：', 'Redeemed: ', '兌換成功：') +
              (r.kind === 'balance'
                ? money(r.amount, r.currency ?? '')
                : r.kind === 'days'
                  ? t(r.amount + ' 天', r.amount + ' days', r.amount + ' 天')
                  : bytes(r.amount)),
          )
        })
      }}
    >
      <h2>
        <Gift /> {t('兑换码', 'Redeem a code', '兌換碼')}
      </h2>
      <label>
        {t('兑换码', 'Code', '兌換碼')}
        <input
          value={code}
          required
          maxLength={64}
          autoComplete="off"
          spellCheck={false}
          placeholder="XXXXX-XXXXX-XXXXX-XXXXX"
          onChange={(e) => setCode(e.target.value)}
        />
      </label>
      <label>
        {t(
          '作用于订阅（时长或流量类必选）',
          'Apply to subscription · required for days or traffic',
          '作用於訂閱（時長或流量類必選）',
        )}
        <select value={sub} onChange={(e) => setSub(e.target.value)}>
          <option value="">{t('不选择（余额类）', 'None · balance codes', '不選擇（餘額類）')}</option>
          {active.map((s) => (
            <option key={s.id} value={s.id}>
              {s.name} · {s.id.slice(0, 8)}
            </option>
          ))}
        </select>
      </label>
      <button className="primary" disabled={task.busy || !code.trim()}>
        {t('兑换', 'Redeem', '兌換')}
      </button>
      {task.alert}
    </form>
  )
}

/** 手动重置当期流量。套餐未开放（reset_price 为空）时不显示。 */
export function ResetTraffic({ s, done }: { s: Sub; done: () => void }) {
  const { t, toast } = useUI(),
    task = useAction()
  const price = s.reset_price
  if (price === null || price === undefined || s.state !== 'active') return null
  const cost = price > 0 ? money(price, s.currency) : t('免费', 'free', '免費')
  return (
    <section className="card m-stack">
      <h2>{t('重置当期流量', 'Reset current traffic', '重置當期流量')}</h2>
      <p className="muted">
        {t(
          '立即结束当前流量周期并开始新周期，已用流量清零，未用完的叠加流量保留，周期结束时间不变。费用从钱包余额扣除：',
          'Ends the current traffic period now and starts a new one with usage cleared. Unused add-on traffic is kept and the period end stays the same. Charged from your wallet: ',
          '立即結束目前流量週期並開始新週期，已用流量清零，未用完的疊加流量保留，週期結束時間不變。費用從錢包餘額扣除：',
        )}
        <b>{cost}</b>
      </p>
      <button
        disabled={task.busy || Number(s.used_bytes) === 0}
        onClick={() =>
          void task.run(
            async () => {
              let r: Reset
              try {
                r = await task.send<Reset>('/subscriptions/' + s.id + '/reset', {})
              } catch (e) {
                if (e instanceof ApiError && e.status === 409)
                  throw Error(
                    t(
                      '无法重置：当期尚未使用流量、订阅不可用或钱包余额不足',
                      'Cannot reset: no traffic used yet, subscription unavailable or insufficient balance',
                      '無法重置：當期尚未使用流量、訂閱不可用或錢包餘額不足',
                    ),
                  )
                throw e
              }
              done()
              toast(
                t('已重置流量', 'Traffic reset', '已重置流量') +
                  (r.charged !== '0' ? ' · ' + money(r.charged, r.currency) : ''),
              )
            },
            t(
              '确认重置当期流量？将扣除 ',
              'Reset current traffic? Cost: ',
              '確認重置當期流量？將扣除 ',
            ) + cost,
          )
        }
      >
        {t('重置流量', 'Reset traffic', '重置流量')}
      </button>
      {task.alert}
    </section>
  )
}
