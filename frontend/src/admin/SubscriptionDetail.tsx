import { Boxes, CalendarDays, ChevronRight, UserRound } from 'lucide-react'
import { date, useData, useUI } from '../core'
import { ID, Modal, Secret, State } from './kit'
import { label, type Result, type Sub } from './tools'
import './subscription-detail.css'

type Account = Result<'AdminUserResult'>
type AccountSub = Account['subscriptions'][number]
type Entry = AccountSub | Sub

export function SubscriptionLink({ entry, open }: { entry: Entry; open: () => void }) {
  const { t } = useUI()
  const name = entry.name + ('revision' in entry ? ' · v' + entry.revision : '')
  return (
    <button
      className="adm-sub-link"
      type="button"
      aria-haspopup="dialog"
      aria-label={
        name + ' · ' + t('订阅详情', 'Subscription details', '訂閱詳情') + ' · ' + entry.id.slice(0, 8)
      }
      onClick={open}
    >
      {name}
      <ChevronRight aria-hidden="true" />
    </button>
  )
}

type Props = { close: () => void } & (
  { entry: AccountSub; owner: Account['profile'] } | { entry: Sub; owner?: never }
)

export function SubscriptionDetail({ entry, owner, close }: Props) {
  const { t, timezone } = useUI()
  const listed = 'user_id' in entry ? entry : undefined
  const user = useData<Account>(listed ? '/admin/users/' + listed.user_id : null)
  // 用户接口只返回最近 50 条订阅。按持有人和订阅 ID 同时匹配，避免混用不同版本的快照。
  const account = user.data && user.data.profile.id === listed?.user_id ? user.data : undefined
  const profile = owner ?? account?.profile
  const recent = account?.subscriptions.find((s) => s.id === entry.id)
  const sub = recent ?? entry
  const changed =
    recent &&
    (recent.name !== entry.name ||
      recent.state !== entry.state ||
      recent.starts_at !== entry.starts_at ||
      recent.expires_at !== entry.expires_at ||
      recent.auto_renew !== entry.auto_renew)
  return (
    <Modal title={t('订阅详情', 'Subscription details', '訂閱詳情')} close={close}>
      <section className="adm-sub-summary">
        <div className="adm-tools">
          <h3>
            <Boxes aria-hidden="true" /> {sub.name}
          </h3>
          <State value={sub.state} />
        </div>
        <dl className="adm-sub-facts">
          <dt>{t('订阅 ID', 'Subscription ID', '訂閱 ID')}</dt>
          <dd>
            <ID id={sub.id} />
          </dd>
          {'revision' in sub ? (
            <>
              <dt>{t('套餐 ID', 'Plan ID', '方案 ID')}</dt>
              <dd>
                <ID id={sub.plan_id} />
              </dd>
              <dt>{t('套餐版本', 'Plan revision', '方案版本')}</dt>
              <dd>v{sub.revision}</dd>
            </>
          ) : (
            <>
              <dt>{t('版本 ID', 'Version ID', '版本 ID')}</dt>
              <dd>
                <ID id={sub.version_id} />
              </dd>
            </>
          )}
          <dt>{t('自动续费偏好', 'Auto-renew preference', '自動續費偏好')}</dt>
          <dd>{sub.auto_renew ? t('开', 'On', '開') : t('关', 'Off', '關')}</dd>
        </dl>
        {sub.auto_renew && (
          <small className="muted">
            {t(
              '仅记录续费偏好，不会自动扣款。',
              'This preference does not trigger automatic charges.',
              '僅記錄續費偏好，不會自動扣款。',
            )}
          </small>
        )}
      </section>
      {changed && (
        <p role="status" className="muted">
          {t(
            '订阅信息已变更。这里显示用户详情中的最新记录，关闭后可刷新列表。',
            'Subscription updated. This view uses the newer account record. Refresh the list after closing.',
            '訂閱資訊已變更。此處顯示用戶詳情中的最新紀錄，關閉後可重新整理清單。',
          )}
        </p>
      )}
      {account && !recent && (
        <p role="status" className="muted">
          {t(
            '用户最近 50 条订阅中没有此记录，当前显示列表数据。',
            'This subscription is outside the account’s 50 recent records. Showing list data.',
            '用戶最近 50 筆訂閱中沒有此紀錄，目前顯示清單資料。',
          )}
        </p>
      )}
      <section className="adm-sub-part">
        <div className="adm-tools">
          <h3>
            <CalendarDays aria-hidden="true" /> {t('有效期', 'Validity', '有效期')}
          </h3>
          <small className="muted">{timezone}</small>
        </div>
        <dl className="adm-sub-facts">
          {'created_at' in sub && (
            <>
              <dt>{t('创建时间', 'Created', '建立時間')}</dt>
              <dd>{date(sub.created_at)}</dd>
            </>
          )}
          <dt>{t('生效时间', 'Starts', '生效時間')}</dt>
          <dd>{date(sub.starts_at)}</dd>
          <dt>{t('到期时间', 'Expires', '到期時間')}</dt>
          <dd>{sub.expires_at ? date(sub.expires_at) : label(t, 'unlimited')}</dd>
        </dl>
      </section>
      <section className="adm-sub-part">
        <div className="adm-tools">
          <h3>
            <UserRound aria-hidden="true" /> {t('持有人', 'Account holder', '持有人')}
          </h3>
          {listed && (
            <a href={'/admin/users/' + listed.user_id}>{t('用户详情', 'View account', '用戶詳情')} →</a>
          )}
        </div>
        <dl className="adm-sub-facts">
          <dt>{t('用户 ID', 'User ID', '用戶 ID')}</dt>
          <dd>
            <ID id={profile?.id ?? listed?.user_id} />
          </dd>
          {profile && (
            <>
              <dt>{t('邮箱', 'Email', '電子郵件')}</dt>
              <dd>
                <Secret value={profile.email} />
              </dd>
              <dt>{t('账户状态', 'Account status', '帳戶狀態')}</dt>
              <dd>
                <State value={profile.status} />
              </dd>
            </>
          )}
        </dl>
        {user.loading && (
          <small role="status" className="muted">
            {t('正在获取用户资料…', 'Loading account…', '正在取得用戶資料…')}
          </small>
        )}
        {listed && !user.loading && !account && (
          <div className="adm-tools" role="alert">
            <small>
              {t(
                '无法核对用户资料，当前显示列表数据。',
                'Could not verify the account. Showing list data.',
                '無法核對用戶資料，目前顯示清單資料。',
              )}{' '}
              {user.error?.message}
            </small>
            <button type="button" onClick={user.reload}>
              {t('重试', 'Retry', '重試')}
            </button>
          </div>
        )}
      </section>
    </Modal>
  )
}
