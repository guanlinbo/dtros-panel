import { useState } from 'react'
import { api, useUI, useData, money, date, bytes } from '../core'
import { value, numberValue, units, uuid, saveAs, type Result } from './tools'
import { Field, Table, ID, Load, Modal, usePage } from './kit'
import { redeemCSV, gib } from './redeem'

type Batch = Result<'RedeemBatchesResult'>[number]
type Generated = Result<'RedeemGeneratedResult'>
type Code = Result<'RedeemCodesResult'>[number]

// 营销区的兑换码管理：批量生成（明文只显示一次并可导出 CSV）、批次列表、码使用情况与整批停用。
export function RedeemCodes() {
  const { t } = useUI()
  const batches = usePage<Batch>('/admin/redeem-batches', (r) => r.id)
  const [mode, open] = useState<'' | 'add'>('')
  const [made, show] = useState<{ batch: Batch; codes: string[] }>()
  const [stop, disable] = useState<Batch>()
  const [view, inspect] = useState<Batch>()
  const worth = (r: Pick<Batch, 'kind' | 'amount' | 'currency'>) =>
    r.kind === 'balance'
      ? money(r.amount, r.currency ?? '')
      : r.kind === 'days'
        ? t(r.amount + ' 天', r.amount + ' days')
        : bytes(r.amount)
  const kinds: Record<string, string> = {
    balance: t('余额', 'Balance'),
    days: t('订阅时长', 'Subscription days'),
    traffic: t('叠加流量', 'Extra traffic'),
  }
  return (
    <section className="card stack">
      <div className="adm-tools">
        <h2>{t('兑换码', 'Redeem codes')}</h2>
        <button className="primary" onClick={() => open('add')}>
          {t('批量生成', 'Generate batch')}
        </button>
      </div>
      <Load res={batches}>
        {(rows) => (
          <Table
            rows={rows}
            keyOf={(r) => r.id}
            search={(r) => r.name + ' ' + r.id}
            columns={[
              [t('名称', 'Name'), (r) => r.name, (r) => r.name],
              [t('类型', 'Type'), (r) => kinds[r.kind] ?? r.kind],
              [t('面值', 'Value'), (r) => worth(r)],
              [
                t('已兑换 / 总次数', 'Redeemed / capacity'),
                (r) => r.redeemed + ' / ' + r.count * r.max_uses,
              ],
              [t('有效期至', 'Ends'), (r) => date(r.ends_at), (r) => r.ends_at],
              [
                t('操作', 'Action'),
                (r) => (
                  <>
                    <button onClick={() => inspect(r)}>{t('使用情况', 'Usage')}</button>{' '}
                    {r.disabled_at ? (
                      t('已停用', 'Disabled')
                    ) : (
                      <button onClick={() => disable(r)}>{t('停用', 'Disable')}</button>
                    )}
                  </>
                ),
              ],
            ]}
          />
        )}
      </Load>
      {batches.nav}
      {mode === 'add' && (
        <Generate
          close={() => open('')}
          done={(batch, codes) => {
            batches.reset()
            show({ batch, codes })
          }}
        />
      )}
      {made && (
        <Modal title={t('兑换码已生成', 'Codes generated')} close={() => show(undefined)} otp={false}>
          <p className="error">
            {t(
              '兑换码明文只显示这一次，关闭后无法再次查看。请立即导出并妥善保存。',
              'Plaintext codes are shown only once. Export and store them now.',
            )}
          </p>
          <button
            type="button"
            className="primary"
            onClick={() =>
              saveAs(
                new Blob(
                  [redeemCSV({ ...made.batch, currency: made.batch.currency ?? '' }, made.codes)],
                  {
                    type: 'text/csv;charset=utf-8',
                  },
                ),
                'redeem-' + made.batch.id + '.csv',
              )
            }
          >
            {t('导出 CSV', 'Export CSV')}
          </button>
          <textarea readOnly rows={Math.min(12, made.codes.length)} value={made.codes.join('\n')} />
        </Modal>
      )}
      {view && <Usage batch={view} close={() => inspect(undefined)} />}
      {stop && (
        <Modal
          title={t('停用兑换码批次', 'Disable code batch')}
          close={() => disable(undefined)}
          danger
          submit={async (f) => {
            await api('/admin/redeem-batches/' + stop.id + '/disable', {
              body: { otp: value(f, 'otp') },
            })
            batches.reload()
          }}
        >
          <b>{stop.name}</b>
          <p>{t('已兑换的权益不会回收。', 'Benefits already redeemed are kept.')}</p>
        </Modal>
      )}
    </section>
  )
}

function Generate({ close, done }: { close: () => void; done: (b: Batch, codes: string[]) => void }) {
  const { t } = useUI()
  const [kind, set] = useState<'balance' | 'days' | 'traffic'>('balance')
  return (
    <Modal
      title={t('批量生成兑换码', 'Generate redeem codes')}
      close={close}
      submit={async (f) => {
        const start = new Date(value(f, 'starts')),
          end = new Date(value(f, 'ends'))
        if (!(start < end)) throw Error(t('截止时间必须晚于开始时间', 'End must follow start'))
        let amount: string
        if (kind === 'traffic') {
          amount = gib(value(f, 'amount'))
          if (!amount) throw Error(t('请输入有效的流量', 'Enter a valid traffic amount'))
        } else if (kind === 'days') {
          amount = String(numberValue(f, 'amount'))
        } else amount = units(f, 'amount', true)
        const plan = value(f, 'plan'),
          name = value(f, 'name').trim(),
          currency = kind === 'balance' ? value(f, 'currency').toUpperCase() : undefined
        const r = await api<Generated>('/admin/redeem-batches', {
          body: {
            name,
            kind,
            amount,
            currency,
            plan_id: kind !== 'balance' && plan ? plan : undefined,
            count: numberValue(f, 'count'),
            max_uses: numberValue(f, 'uses'),
            starts_at: start.toISOString(),
            ends_at: end.toISOString(),
            otp: value(f, 'otp'),
          },
        })
        const now = new Date().toISOString()
        done(
          {
            id: r.batch_id,
            created_at: now,
            name,
            kind,
            amount,
            currency: currency ?? null,
            plan_id: plan || null,
            count: r.codes.length,
            max_uses: numberValue(f, 'uses'),
            starts_at: start.toISOString(),
            ends_at: end.toISOString(),
            disabled_at: null,
            redeemed: 0,
          },
          r.codes,
        )
      }}
    >
      <div className="grid two">
        <Field label={t('批次名称', 'Batch name')} name="name" maxLength={80} />
        <label>
          {t('类型', 'Type')}
          <select value={kind} onChange={(e) => set(e.target.value as typeof kind)}>
            <option value="balance">{t('充值余额', 'Wallet balance')}</option>
            <option value="days">{t('赠送订阅时长', 'Subscription days')}</option>
            <option value="traffic">{t('叠加流量', 'Extra traffic')}</option>
          </select>
        </label>
        {kind === 'balance' && (
          <>
            <Field
              label={t('金额（最小单位）', 'Amount in minor units')}
              name="amount"
              pattern="[0-9]{1,19}"
              inputMode="numeric"
            />
            <Field
              label={t('币种', 'Currency')}
              name="currency"
              defaultValue="USD"
              pattern="[A-Za-z]{3}"
            />
          </>
        )}
        {kind === 'days' && (
          <Field
            label={t('天数（1–3650）', 'Days · 1–3650')}
            name="amount"
            type="number"
            min={1}
            max={3650}
          />
        )}
        {kind === 'traffic' && (
          <Field
            label={t('流量（GiB）', 'Traffic · GiB')}
            name="amount"
            inputMode="decimal"
            pattern="[0-9]{1,7}(\.[0-9]{1,3})?"
          />
        )}
        {kind !== 'balance' && (
          <Field
            name="plan"
            label={t('限定套餐 ID（可选）', 'Plan ID · optional')}
            required={false}
            pattern={uuid}
          />
        )}
        <Field
          name="count"
          label={t('生成数量（1–1000）', 'Count · 1–1000')}
          type="number"
          defaultValue="10"
          min={1}
          max={1000}
        />
        <Field
          name="uses"
          label={t('每码可兑换次数', 'Uses per code')}
          type="number"
          defaultValue="1"
          min={1}
          max={100000}
        />
        <Field
          name="starts"
          type="datetime-local"
          label={t('开始（设备时间）', 'Starts · device time')}
        />
        <Field name="ends" type="datetime-local" label={t('截止（设备时间）', 'Ends · device time')} />
      </div>
      <p>
        {kind === 'balance'
          ? t(
              '兑换后计入用户钱包可用余额，记入平台费用。',
              'Credited to the wallet and recorded as a platform expense.',
            )
          : t(
              '用户兑换时选择本人有效订阅，权益作用于该订阅。每个用户对同一个码只能兑换一次。',
              'The user picks one of their active subscriptions. Each user can redeem a code once.',
            )}
      </p>
    </Modal>
  )
}

function Usage({ batch, close }: { batch: Batch; close: () => void }) {
  const { t } = useUI()
  const codes = useData<Code[]>('/admin/redeem-batches/' + batch.id + '/codes')
  return (
    <Modal title={t('兑换码使用情况', 'Code usage') + ' · ' + batch.name} close={close} otp={false}>
      <p>{t('只显示每个码的末 4 位。', 'Only the last 4 characters of each code are shown.')}</p>
      <Load res={codes}>
        {(rows) => (
          <Table
            rows={rows}
            keyOf={(r) => r.id}
            search={(r) => r.hint}
            columns={[
              ['ID', (r) => <ID id={r.id} />],
              [t('末 4 位', 'Ends with'), (r) => '…' + r.hint, (r) => r.hint],
              [
                t('已兑换', 'Uses'),
                (r) => r.uses + ' / ' + batch.max_uses,
                (r) => String(r.uses).padStart(6, '0'),
              ],
            ]}
          />
        )}
      </Load>
    </Modal>
  )
}
