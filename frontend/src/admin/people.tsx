import { useState } from 'react'
import { api, useData, useUI, money, date } from '../core'
import { label, query, value, uuid, type Result, type Sub } from './tools'
import { State, Head, ID, Secret, Modal, Load, Table, Filter, useAccess, usePage, Field } from './kit'
import { SubscriptionDetail, SubscriptionLink } from './SubscriptionDetail'
import { AdjustBalance, CreateUser, EditUser } from './AdminTools'

type Person = Result<'UsersResult'>[number]
const transitions: Record<string, string> = { pending: 'approve', active: 'ban', banned: 'unban' }
export function People() {
  const { t } = useUI()
  const [status, setStatus] = useState(''),
    [selected, select] = useState<string[]>([]),
    [confirm, set] = useState<Person[]>([]),
    [creating, create] = useState(false)
  const canManage = useAccess('users.manage')
  const res = usePage<Person>(query('/admin/users', { status }), (r) => r.id)
  const checked = res.data?.filter((r) => selected.includes(r.id)) ?? []
  const chosen = checked[0]?.status
  return (
    <>
      <Head title={t('用户管理', 'Users', '用戶管理')}>
        <Filter
          choices={['pending', 'active', 'banned', 'closed']}
          state={status}
          set={(s) => {
            setStatus(s)
            select([])
          }}
        />
        {canManage && chosen && (
          <button className="primary" onClick={() => set(checked)}>
            {label(t, transitions[chosen])} · {checked.length}
          </button>
        )}
        {canManage && (
          <button onClick={() => create(true)}>{t('新建用户', 'New account', '新建用戶')}</button>
        )}
      </Head>
      <section className="card">
        <Load res={res}>
          {(rows) => (
            <Table
              rows={rows}
              search={(r) => r.email + ' ' + r.id}
              keyOf={(r) => r.id}
              columns={[
                [
                  t('账户', 'Account', '帳戶'),
                  (r) => (
                    <div className="actions">
                      {canManage && transitions[r.status] && (
                        <input
                          aria-label={t('选择账户', 'Select account', '選擇帳戶') + ' ' + r.id}
                          disabled={!!chosen && r.status !== chosen}
                          checked={selected.includes(r.id)}
                          type="checkbox"
                          onChange={(e) =>
                            select(
                              e.target.checked
                                ? [...selected, r.id]
                                : selected.filter((id) => id !== r.id),
                            )
                          }
                        />
                      )}
                      <Secret value={r.email} />
                    </div>
                  ),
                  (r) => r.email,
                ],
                ['ID', (r) => <ID id={r.id} />],
                [t('状态', 'Status', '狀態'), (r) => <State value={r.status} />],
                [t('注册时间', 'Joined', '註冊時間'), (r) => date(r.created_at), (r) => r.created_at],
                [
                  t('操作', 'Actions', '操作'),
                  (r) => (
                    <div className="actions">
                      <a href={'/admin/users/' + r.id}>{t('详情', 'Details', '詳情')}</a>
                      {canManage && transitions[r.status] && (
                        <button onClick={() => set([r])}>{label(t, transitions[r.status])}</button>
                      )}
                    </div>
                  ),
                ],
              ]}
            />
          )}
        </Load>
        {res.nav}
      </section>
      {creating && <CreateUser close={() => create(false)} reload={res.reload} />}
      {confirm.length > 0 && (
        <Modal
          title={label(t, transitions[confirm[0].status]) + ' · ' + confirm.length}
          close={() => set([])}
          danger
          submit={async (f) => {
            await api('/admin/users/status', {
              body: {
                ids: confirm.map((r) => r.id),
                action: transitions[confirm[0].status],
                otp: value(f, 'otp'),
              },
            })
            select([])
            res.reload()
          }}
        >
          {confirm.map((r) => (
            <div key={r.id}>
              <Secret value={r.email} /> <ID id={r.id} />
            </div>
          ))}
        </Modal>
      )}
    </>
  )
}
export function PersonDetail({ id }: { id: string }) {
  const { t } = useUI()
  const res = useData<Result<'AdminUserResult'>>('/admin/users/' + id)
  const [selected, select] = useState<Result<'AdminUserResult'>['subscriptions'][number]>()
  const [tool, open] = useState<'edit' | 'balance'>()
  const canManage = useAccess('users.manage'),
    canAdjust = useAccess('finance.adjust')
  return (
    <>
      <Head title={t('用户详情', 'Account details', '用戶詳情')}>
        <a href="/admin/users">{t('返回用户管理', 'Back to users', '返回用戶管理')}</a>
        {canManage && res.data?.profile.status !== 'closed' && (
          <button type="button" onClick={() => open('edit')}>
            {t('编辑资料', 'Edit profile', '編輯資料')}
          </button>
        )}
        {canAdjust && (
          <button type="button" onClick={() => open('balance')}>
            {t('调整余额', 'Adjust balance', '調整餘額')}
          </button>
        )}
        <button type="button" disabled={res.loading} onClick={res.reload}>
          {t('刷新', 'Refresh', '重新整理')}
        </button>
      </Head>
      <Load res={res}>
        {({ profile: p, subscriptions, balances, orders, open_tickets }) => (
          <>
            {tool === 'edit' && <EditUser user={p} close={() => open(undefined)} reload={res.reload} />}
            {tool === 'balance' && (
              <AdjustBalance
                user={p}
                currencies={[...new Set(balances.map((b) => b.currency))]}
                close={() => open(undefined)}
                reload={res.reload}
              />
            )}
            <section className="card stack">
              <div className="adm-tools">
                <h2>{p.display_name || t('未设置昵称', 'No display name', '未設定暱稱')}</h2>
                <State value={p.status} />
              </div>
              <div className="actions">
                <ID id={p.id} />
                <Secret value={p.email} />
              </div>
              <span>
                {t('注册', 'Registered', '註冊')} · {date(p.created_at)}　
                {t('已验证', 'Verified', '已驗證')} · {date(p.verified_at)}　
                {t('未关闭工单', 'Open tickets', '未關閉工單')} · {open_tickets}
              </span>
            </section>
            <section className="card">
              <Table
                rows={balances}
                keyOf={(r) => r.currency + r.kind}
                caption={t('账户余额', 'Balances', '帳戶餘額')}
                columns={[
                  [t('科目', 'Account', '科目'), (r) => label(t, r.kind)],
                  [t('余额', 'Balance', '餘額'), (r) => money(r.balance, r.currency)],
                ]}
              />
            </section>
            <section className="card">
              <Table
                rows={subscriptions}
                keyOf={(r) => r.id}
                caption={t(
                  '最近订阅 · 最多 50 条',
                  'Recent subscriptions · up to 50',
                  '最近訂閱 · 最多 50 筆',
                )}
                columns={[
                  ['ID', (r) => <ID id={r.id} />],
                  [
                    t('套餐', 'Plan', '方案'),
                    (r) => <SubscriptionLink entry={r} open={() => select(r)} />,
                    (r) => r.name,
                  ],
                  [t('状态', 'Status', '狀態'), (r) => <State value={r.state} />],
                  [
                    t('到期', 'Expires', '到期'),
                    (r) => (r.expires_at ? date(r.expires_at) : label(t, 'unlimited')),
                    (r) => r.expires_at ?? '',
                  ],
                ]}
              />
            </section>
            {selected && (
              <SubscriptionDetail entry={selected} owner={p} close={() => select(undefined)} />
            )}
            <section className="card">
              <Table
                rows={orders}
                keyOf={(r) => r.id}
                caption={t('最近订单 · 最多 20 条', 'Recent orders · up to 20', '最近訂單 · 最多 20 筆')}
                columns={[
                  [t('编号', 'Number', '編號'), (r) => r.number],
                  [t('类型', 'Type', '類型'), (r) => label(t, r.kind)],
                  [t('状态', 'Status', '狀態'), (r) => <State value={r.state} />],
                  [t('金额', 'Amount', '金額'), (r) => money(r.amount, r.currency)],
                  [t('创建', 'Created', '建立'), (r) => date(r.created_at), (r) => r.created_at],
                ]}
              />
            </section>
          </>
        )}
      </Load>
    </>
  )
}
export function Subscriptions() {
  const { t } = useUI()
  const [state, set] = useState('')
  const [selected, select] = useState<Sub>()
  const list = usePage<Sub>(query('/admin/subscriptions', { state }), (r) => r.id)
  return (
    <>
      <Head title={t('订阅管理', 'Subscriptions', '訂閱管理')}>
        <Filter
          state={state}
          set={set}
          choices={['pending', 'active', 'paused', 'expired', 'revoked']}
        />
        <button type="button" disabled={list.loading} onClick={list.reload}>
          {t('刷新', 'Refresh', '重新整理')}
        </button>
      </Head>
      <section className="card">
        <Load res={list}>
          {(rows) => (
            <Table
              keyOf={(r) => r.id}
              rows={rows}
              search={(r) => [r.id, r.name, r.user_id, r.version_id].join(' ')}
              columns={[
                ['ID', (r) => <ID id={r.id} />],
                [
                  t('套餐', 'Plan', '方案'),
                  (r) => <SubscriptionLink entry={r} open={() => select(r)} />,
                  (r) => r.name,
                ],
                [
                  t('用户', 'User', '用戶'),
                  (r) => <a href={'/admin/users/' + r.user_id}>{r.user_id.slice(0, 8)}</a>,
                ],
                [t('状态', 'State', '狀態'), (r) => <State value={r.state} />],
                [t('开始', 'Starts', '開始'), (r) => date(r.starts_at), (r) => r.starts_at],
                [
                  t('到期', 'Expires', '到期'),
                  (r) => (r.expires_at ? date(r.expires_at) : label(t, 'unlimited')),
                  (r) => r.expires_at ?? '',
                ],
                [
                  t('自动续费偏好', 'Auto-renew preference', '自動續費偏好'),
                  (r) => (r.auto_renew ? t('开', 'On', '開') : t('关', 'Off', '關')),
                ],
              ]}
            />
          )}
        </Load>
        {list.nav}
      </section>
      {selected && <SubscriptionDetail entry={selected} close={() => select(undefined)} />}
    </>
  )
}

const permissions = [
  'users.read',
  'users.manage',
  'roles.manage',
  'audit.read',
  'plans.manage',
  'billing.manage',
  'nodes.manage',
  'routing.manage',
  'affiliate.manage',
  'support.manage',
  'content.manage',
  'reports.read',
]
export function Roles() {
  const { t } = useUI()
  const roles = useData<Result<'RolesResult'>>('/admin/roles')
  const admins = usePage<{ id: string; email: string; created_at: string }>('/admin/admins', (r) => r.id)
  const [modal, open] = useState(''),
    [role, set] = useState('')
  return (
    <>
      <Head title={t('权限管理', 'Access control', '權限管理')}>
        <button className="primary" onClick={() => open('create')}>
          {t('新增角色', 'Create role', '新增角色')}
        </button>
      </Head>
      <section className="card">
        <Load res={roles}>
          {(rows) => (
            <Table
              rows={rows}
              keyOf={(r) => r.id}
              search={(r) => r.name + ' ' + r.permissions.join(' ')}
              caption={t('角色', 'Roles', '角色')}
              columns={[
                [t('名称', 'Name', '名稱'), (r) => <b>{r.name}</b>, (r) => r.name],
                ['ID', (r) => <ID id={r.id} />],
                [
                  t('权限', 'Permissions', '權限'),
                  (r) => (
                    <div className="actions">
                      {r.permissions.map((p) => (
                        <span key={p} className="badge">
                          {p}
                        </span>
                      ))}
                    </div>
                  ),
                ],
                [
                  t('操作', 'Actions', '操作'),
                  (r) => (
                    <button
                      onClick={() => {
                        set(r.id)
                        open('assign')
                      }}
                    >
                      {t('授权与撤销', 'Assign or revoke', '授權與撤銷')}
                    </button>
                  ),
                ],
              ]}
            />
          )}
        </Load>
      </section>
      <section className="card">
        <Load res={admins}>
          {(rows) => (
            <Table
              caption={t('管理员', 'Administrators', '管理員')}
              keyOf={(r) => r.id}
              rows={rows}
              search={(r) => r.email + ' ' + r.id}
              columns={[
                ['ID', (r) => <ID id={r.id} />],
                [t('邮箱', 'Email', '信箱'), (r) => <Secret value={r.email} />, (r) => r.email],
                [t('创建', 'Created', '建立'), (r) => date(r.created_at), (r) => r.created_at],
              ]}
            />
          )}
        </Load>
        {admins.nav}
      </section>
      {modal === 'create' && (
        <Modal
          title={t('新增角色', 'Create role', '新增角色')}
          close={() => open('')}
          submit={async (f) => {
            if (!f.has('permissions'))
              throw Error(t('至少选择一项权限', 'Select permissions', '至少選擇一項權限'))
            await api('/admin/roles', {
              body: {
                name: value(f, 'name'),
                permissions: f.getAll('permissions'),
                otp: value(f, 'otp'),
              },
            })
            roles.reload()
          }}
        >
          <Field name="name" maxLength={80} label={t('角色名称', 'Role name', '角色名稱')} />
          <div className="grid two">
            {permissions.map((k) => (
              <label className="adm-check" key={k}>
                <input type="checkbox" value={k} name="permissions" />
                {k}
              </label>
            ))}
          </div>
        </Modal>
      )}
      {modal === 'assign' && (
        <Modal
          title={roles.data?.find((r) => r.id === role)?.name ?? role}
          close={() => open('')}
          danger
          submit={async (f) => {
            await api('/admin/roles/assign', {
              body: {
                admin_id: value(f, 'admin_id'),
                role_id: role,
                action: value(f, 'action'),
                otp: value(f, 'otp'),
              },
            })
            admins.reload()
          }}
        >
          <Field
            label={t('管理员 ID', 'Administrator ID', '管理員 ID')}
            name="admin_id"
            pattern={uuid}
            list="adm-ids"
          />
          <datalist id="adm-ids">
            {admins.data?.map((a) => (
              <option key={a.id} value={a.id} />
            ))}
          </datalist>
          <label>
            {t('操作', 'Action', '操作')}
            <select name="action">
              <option value="grant">{label(t, 'grant')}</option>
              <option value="revoke">{label(t, 'revoke')}</option>
            </select>
          </label>
        </Modal>
      )}
    </>
  )
}
export function Audit() {
  const { t } = useUI()
  const events = usePage<Result<'EventsResult'>[number]>('/admin/audit', (r) => r.id)
  return (
    <section className="card">
      <Load res={events}>
        {(rows) => (
          <Table
            rows={rows}
            keyOf={(r) => r.id}
            search={(r) => [r.action, r.admin_id, r.target, r.request_id].join(' ')}
            caption={t('审计日志', 'Audit log', '稽核紀錄')}
            columns={[
              [t('时间', 'Time', '時間'), (r) => date(r.created_at), (r) => r.created_at],
              [t('管理员', 'Administrator', '管理員'), (r) => <ID id={r.admin_id} />],
              [t('操作', 'Action', '操作'), (r) => r.action, (r) => r.action],
              [t('目标', 'Target', '目標'), (r) => <ID id={r.target} />],
              [t('请求', 'Request', '請求'), (r) => <ID id={r.request_id} />],
            ]}
          />
        )}
      </Load>
      {events.nav}
    </section>
  )
}
export function Queue() {
  const { t } = useUI()
  const res = useData<Result<'OverviewResult'>>('/admin/reports/overview')
  return (
    <Load res={res}>
      {(d) => (
        <div className="card">
          <h2>{t('后台队列', 'Worker queue', '背景佇列')}</h2>
          {Object.keys(d.queue).length ? (
            Object.entries(d.queue).map(([k, v]) => (
              <div className="adm-line" key={k}>
                {label(t, k)}
                <b>{v}</b>
              </div>
            ))
          ) : (
            <div className="empty">{t('暂无任务', 'No jobs', '暫無任務')}</div>
          )}
        </div>
      )}
    </Load>
  )
}
