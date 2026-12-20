import { useState } from 'react'
import {
  ArrowUpRight,
  BookOpen,
  ChevronRight,
  Download,
  Import as ImportIcon,
  Mail,
  MessagesSquare,
  Pin,
  Radio,
} from 'lucide-react'
import { date, useData, useUI } from '../core'
import type { components } from '../schema'
import {
  absoluteURL,
  Back,
  Notice,
  Page,
  Pages,
  Pending,
  SearchField,
  type Article,
  type RequestState,
  type SiteContent,
} from './common'

type SiteProps = { site: RequestState<SiteContent> }

function Detail({
  back,
  label,
  title,
  body,
  meta,
}: {
  back: string
  label: string
  title?: string
  body?: string
  meta?: string
}) {
  const { t } = useUI()
  return (
    <article className="st-inner st-reading">
      <Back href={back}>{label}</Back>
      {!title ? (
        <Notice>
          {t(
            '未找到该内容，可能已下架。',
            'This content is no longer available.',
            '找不到這項內容，可能已下架。',
          )}
        </Notice>
      ) : (
        <>
          <h1>{title}</h1>
          {meta && <p className="st-muted">{meta}</p>}
          <div className="st-copy">{body}</div>
        </>
      )}
    </article>
  )
}

export function Updates({ id }: { id?: string }) {
  const { t } = useUI()
  const request = useData<components['schemas']['AnnouncementsResult']['data']>('/announcements')
  const [query, setQuery] = useState(''),
    [page, setPage] = useState(0)
  const [sort, setSort] = useState('default')
  const title = t('公告中心', 'Announcements', '公告中心')
  const rows = request.data
  if (!rows || request.error)
    return (
      <Page title={title}>
        <Pending {...request} />
      </Page>
    )
  if (id) {
    const item = rows.find((r) => r.id === id)
    return (
      <Detail
        title={item?.title}
        body={item?.body}
        meta={date(item?.published_at)}
        back="/announcements"
        label={title}
      />
    )
  }
  const shown = rows.filter((r) =>
    (r.title + ' ' + r.body).toLowerCase().includes(query.toLowerCase().trim()),
  )
  if (sort !== 'default')
    shown.sort(
      (a, b) => (a.published_at ?? '').localeCompare(b.published_at ?? '') * (sort === 'new' ? -1 : 1),
    )
  const current = Math.min(page, Math.max(0, Math.ceil(shown.length / 8) - 1))
  return (
    <Page title={title}>
      <div className="st-stack">
        <div className="st-tools">
          <SearchField
            value={query}
            set={(s) => {
              setQuery(s)
              setPage(0)
            }}
            placeholder={t('搜索公告', 'Search announcements', '搜尋公告')}
          />
          <select
            value={sort}
            aria-label={t('排序', 'Sort', '排序')}
            onChange={(e) => {
              setSort(e.target.value)
              setPage(0)
            }}
          >
            <option value="default">{t('置顶优先', 'Pinned first', '置頂優先')}</option>
            <option value="new">{t('最新发布', 'Latest first', '最新發布')}</option>
            <option value="old">{t('最早发布', 'Oldest first', '最早發布')}</option>
          </select>
        </div>
        {!rows.length ? (
          <Notice>{t('暂无公告', 'No announcements yet.', '暫無公告')}</Notice>
        ) : !shown.length ? (
          <Notice />
        ) : (
          <div className="st-list">
            {shown.slice(current * 8, current * 8 + 8).map((item) => (
              <a key={item.id} href={'/announcements/' + item.id} className="st-row">
                {item.pinned ? (
                  <Pin size={19} aria-label={t('置顶', 'Pinned', '置頂')} />
                ) : (
                  <Radio size={19} />
                )}
                <div>
                  <strong>{item.title}</strong>
                  <p>{date(item.published_at)}</p>
                </div>
                <ChevronRight size={18} />
              </a>
            ))}
          </div>
        )}
        <Pages count={Math.ceil(shown.length / 8)} current={current} update={setPage} />
      </div>
    </Page>
  )
}

function useGuides(): Article[] {
  const { t } = useUI()
  const getting = t('新手入门', 'Getting started', '新手入門')
  const subscription = t('订阅管理', 'Subscriptions', '訂閱管理')
  const support = t('订单与支持', 'Orders and support', '訂單與支援')
  return [
    {
      id: 'choose',
      category: getting,
      title: t('如何选择合适的套餐？', 'Which plan should I choose?', '如何選擇適合的方案？'),
      body: t(
        '先确认要连接几台设备，再比较流量额度、限速和有效期。在套餐价格页勾选「对比」，最多可以同时查看三款套餐。\n\n流量包需要添加到已有的有效订阅，仅在当前周期生效。初次购买时，请先选择独立套餐。',
        'Count the devices you need, then compare data, speed limits and duration. On the pricing page, use Compare to see up to three plans side by side.\n\nData packs require an active subscription and apply only to the current period. Choose a standalone plan for your first purchase.',
        '先確認要連接幾台裝置，再比較流量額度、限速和有效期。前往方案價格頁勾選「比較」，最多可以同時查看三款方案。\n\n流量包需要加入已有的有效訂閱，僅於當期生效。初次購買時，請先選擇獨立方案。',
      ),
    },
    {
      id: 'start',
      category: getting,
      title: t('如何在新设备上使用订阅？', 'How do I set up a new device?', '如何在新裝置上使用訂閱？'),
      body: t(
        '登录用户中心，打开我的订阅，确认订阅已生效并有剩余流量。在凭证管理中生成订阅密钥，并立即妥善保存。\n\n仅在兼容的客户端中配置密钥。每台设备需要独立且稳定的设备标识。不要把密钥发给他人或放进工单截图。',
        'Sign in, open Subscriptions and verify that your plan is active with data remaining. Generate a subscription key and save it securely when it is displayed.\n\nUse only a compatible client. Each device needs its own stable identifier. Never share a key or include it in support screenshots.',
        '登入會員中心，開啟我的訂閱，確認訂閱已生效且仍有剩餘流量。請在憑證管理中產生訂閱金鑰並立即妥善保存。\n\n僅在相容的用戶端中設定金鑰。每台裝置需要獨立且穩定的裝置識別碼。不要將金鑰分享給他人或放入客服截圖。',
      ),
    },
    {
      id: 'devices',
      category: subscription,
      title: t(
        '设备数量达到上限怎么办？',
        'What if I reach the device limit?',
        '裝置數量達到上限怎麼辦？',
      ),
      body: t(
        '打开设备管理，切换到对应订阅。检查设备最近的使用时间，确认不再使用后再撤销授权。\n\n已撤销的设备标识无法再次绑定到这份订阅。如不能确定要移除哪台设备，请先提交工单。',
        'Open Devices and choose the right subscription. Check each device’s last activity before revoking access.\n\nA revoked device ID cannot be linked to that subscription again. Contact support if you are unsure which device to remove.',
        '開啟裝置管理，切換至對應訂閱。檢查裝置最近使用時間，確認不再使用後才撤銷授權。\n\n已撤銷的裝置識別碼無法再次綁定至本訂閱。如無法確認要移除哪台裝置，請先提交工單。',
      ),
    },
    {
      id: 'usage',
      category: subscription,
      title: t('怎样了解流量使用情况？', 'Where can I find my usage?', '如何查看流量用量？'),
      body: t(
        '在用户中心打开流量统计，选中需要查看的订阅。订阅详情显示当期已用量与剩余额度。\n\n重置规则由购买时的套餐版本决定。暂停订阅不会延长有效期。',
        'In your account, open Usage and select a subscription. Subscription details show usage and remaining data for the current period.\n\nThe plan version at purchase determines the reset schedule. Pausing a subscription does not extend its expiry date.',
        '在會員中心開啟流量統計，選取需要查看的訂閱。訂閱詳情顯示當期用量與剩餘額度。\n\n重設規則由購買時的方案版本決定。暫停訂閱不會延長有效期限。',
      ),
    },
    {
      id: 'payment',
      category: support,
      title: t(
        '支付后订单未更新怎么办？',
        'What if an order is pending after payment?',
        '付款後訂單沒有更新怎麼辦？',
      ),
      body: t(
        '先在我的订单中刷新订单状态，并核对钱包流水。支付结果以平台确认的记录为准。\n\n请勿重复支付。如状态仍未更新，请在工单中提供订单号、支付时间及币种。无需提供银行卡号、登录密码或动态验证码。',
        'Refresh the order and check your wallet entries. The platform confirms the final payment status.\n\nDo not pay twice. If the status is unchanged, open a ticket with the order number, payment time and currency. Do not include card details, passwords or verification codes.',
        '請先在我的訂單中重新整理訂單狀態，並核對錢包明細。付款結果以平台確認的紀錄為準。\n\n請勿重複付款。若狀態仍未更新，請在工單中提供訂單編號、付款時間與幣別。無須提供銀行卡號、登入密碼或動態驗證碼。',
      ),
    },
  ]
}
export function Articles({ site, id }: SiteProps & { id?: string }) {
  const { t } = useUI()
  const [category, setCategory] = useState(''),
    [query, setQuery] = useState(''),
    [page, setPage] = useState(0)
  const [sorted, setSorted] = useState(false)
  const guides = useGuides()
  const articles = site.data?.articles?.length ? site.data.articles : guides
  const title = t('帮助中心', 'Help center', '說明中心')
  if (site.loading)
    return (
      <Page title={title}>
        <Pending {...site} />
      </Page>
    )
  if (id) {
    const item = articles.find((r) => encodeURIComponent(r.id) === id || r.id === id)
    if (site.error && !item)
      return (
        <Page title={title}>
          <Pending {...site} />
        </Page>
      )
    return (
      <Detail title={item?.title} body={item?.body} meta={item?.category} back="/help" label={title} />
    )
  }
  const shown = articles.filter(
    (a) =>
      (!category || a.category === category) &&
      (a.title + ' ' + a.body).toLowerCase().includes(query.trim().toLowerCase()),
  )
  if (sorted) shown.sort((a, b) => a.title.localeCompare(b.title))
  const current = Math.min(page, Math.max(0, Math.ceil(shown.length / 8) - 1))
  return (
    <Page title={title}>
      <div className="st-stack">
        {site.error && (
          <Notice reload={site.reload}>
            {t(
              '暂时无法加载站点文章，以下为内置指南。',
              'Showing built-in guides while site articles are unavailable.',
              '暫時無法載入網站文章，以下為內建指南。',
            )}
          </Notice>
        )}
        <div className="st-tools">
          <SearchField
            placeholder={t('搜索问题与关键词', 'Search guides', '搜尋問題與關鍵字')}
            value={query}
            set={(s) => {
              setQuery(s)
              setPage(0)
            }}
          />
          <select
            value={category}
            aria-label={t('分类', 'Category', '分類')}
            onChange={(e) => {
              setCategory(e.target.value)
              setPage(0)
            }}
          >
            <option value="">{t('全部分类', 'All categories', '全部分類')}</option>
            {Array.from(new Set(articles.map((a) => a.category)))
              .filter(Boolean)
              .map((c) => (
                <option key={c}>{c}</option>
              ))}
          </select>
          <select
            value={sorted ? 'title' : 'default'}
            aria-label={t('排序', 'Sort', '排序')}
            onChange={(e) => {
              setSorted(e.target.value === 'title')
              setPage(0)
            }}
          >
            <option value="default">{t('默认排序', 'Default order', '預設排序')}</option>
            <option value="title">{t('按标题', 'By title', '依標題')}</option>
          </select>
        </div>
        {!shown.length ? (
          <Notice />
        ) : (
          <div className="st-list">
            {shown.slice(current * 8, current * 8 + 8).map((a) => (
              <a className="st-row" href={'/help/' + encodeURIComponent(a.id)} key={a.id}>
                <BookOpen size={21} />
                <div>
                  <strong>{a.title}</strong>
                  <p>{a.category}</p>
                </div>
                <ChevronRight size={18} />
              </a>
            ))}
          </div>
        )}
        <Pages count={Math.ceil(shown.length / 8)} current={current} update={setPage} />
        <a className="st-link" href="/contact">
          {t('还有问题？联系我们', 'Still need help? Contact us', '還有問題嗎？聯絡我們')}
          <ArrowUpRight size={16} />
        </a>
      </div>
    </Page>
  )
}
export function Downloads({ site }: SiteProps) {
  const { t } = useUI()
  const [platform, setPlatform] = useState('')
  const [query, setQuery] = useState('')
  const [page, setPage] = useState(0)
  const [sorted, setSorted] = useState(false)
  const rows = site.data?.downloads ?? []
  const shown = rows.filter(
    (r) =>
      (!platform || platform === r.platform) &&
      (r.name + ' ' + r.version).toLowerCase().includes(query.trim().toLowerCase()),
  )
  if (sorted) shown.sort((a, b) => a.name.localeCompare(b.name))
  const current = Math.min(page, Math.max(0, Math.ceil(shown.length / 8) - 1))
  return (
    <Page
      title={t('客户端下载', 'Client downloads', '用戶端下載')}
      detail={t(
        '选择设备平台，前往发布方页面或直接下载安装包。',
        'Select your platform to visit the publisher or download a package.',
        '選擇裝置平台，前往發布頁面或直接下載安裝檔。',
      )}
    >
      <div className="st-stack">
        {site.error || site.loading ? (
          <Pending {...site} />
        ) : !rows.length ? (
          <Notice>
            {t(
              '暂未发布客户端下载链接。',
              'No client downloads have been published yet.',
              '尚未發布用戶端下載連結。',
            )}
          </Notice>
        ) : (
          <>
            <div className="st-tools">
              <SearchField
                value={query}
                set={(s) => {
                  setQuery(s)
                  setPage(0)
                }}
                placeholder={t('搜索名称或版本', 'Name or version', '搜尋名稱或版本')}
              />
              <select
                value={platform}
                aria-label={t('平台', 'Platform', '平台')}
                onChange={(e) => {
                  setPage(0)
                  setPlatform(e.target.value)
                }}
              >
                <option value="">{t('全部平台', 'All platforms', '全部平台')}</option>
                {Array.from(new Set(rows.map((a) => a.platform))).map((p) => (
                  <option key={p}>{p}</option>
                ))}
              </select>
              <select
                value={sorted ? 'name' : 'default'}
                aria-label={t('排序', 'Sort', '排序')}
                onChange={(e) => {
                  setSorted(e.target.value === 'name')
                  setPage(0)
                }}
              >
                <option value="default">{t('默认排序', 'Default order', '預設排序')}</option>
                <option value="name">{t('按名称', 'By name', '依名稱')}</option>
              </select>
            </div>
            {!shown.length ? (
              <Notice />
            ) : (
              <div className="st-list">
                {shown.slice(current * 8, current * 8 + 8).map((d, i) => {
                  const url = absoluteURL(d.url)
                  return (
                    <div className="st-row" key={i}>
                      <Download size={22} />
                      <div>
                        <strong>{d.name}</strong>
                        <p>
                          {d.platform} · {d.version}
                          {url && ' · ' + new URL(url).hostname}
                        </p>
                      </div>
                      {url ? (
                        <a
                          className="st-btn st-secondary"
                          href={url}
                          target="_blank"
                          rel="noopener noreferrer"
                        >
                          {t('下载', 'Download', '下載')}
                          <ArrowUpRight size={16} />
                        </a>
                      ) : (
                        <span>{t('链接不可用', 'Unavailable', '連結無法使用')}</span>
                      )}
                    </div>
                  )
                })}
              </div>
            )}
            <Pages count={Math.ceil(shown.length / 8)} current={current} update={setPage} />
          </>
        )}
        <a href="/app/import" className="st-row st-list">
          <ImportIcon size={23} />
          <div>
            <strong>
              {t(
                '已安装客户端？导入订阅',
                'Already installed? Import your subscription',
                '已安裝用戶端？匯入訂閱',
              )}
            </strong>
            <p>
              {t(
                '登录后选择订阅，一键打开客户端或复制订阅地址。',
                'Sign in and choose a subscription to launch the client or copy its URL.',
              )}
            </p>
          </div>
          <ChevronRight size={18} />
        </a>
        <a className="st-link" href="/help">
          {t('查看使用指南', 'Browse setup guides', '查看使用指南')}
          <ArrowUpRight size={16} />
        </a>
      </div>
    </Page>
  )
}
export function Contact({ site }: SiteProps) {
  const { t } = useUI()
  const contact = site.data?.contact?.trim() ?? ''
  const href = /^[^\s@/?#]+@[^\s@/?#]+\.[^\s@/?#]+$/.test(contact)
    ? 'mailto:' + encodeURIComponent(contact).replace('%40', '@')
    : absoluteURL(contact)
  return (
    <Page title={t('联系我们', 'Contact us', '聯絡我們')}>
      <div className="st-stack">
        <a href="/app/tickets" className="st-row st-list">
          <MessagesSquare size={23} />
          <div>
            <strong>{t('在线工单', 'Support tickets', '線上工單')}</strong>
            <p>
              {t(
                '登录后提交问题，查看回复和处理进度。',
                'Sign in to send a request and track replies.',
                '登入後提交問題，查看回覆與處理進度。',
              )}
            </p>
          </div>
          <ChevronRight size={18} />
        </a>
        {site.loading || site.error ? (
          <Pending {...site} />
        ) : (
          contact && (
            <div className="st-row st-list">
              <Mail size={22} />
              <div>
                {href ? (
                  <a className="st-link" href={href} target="_blank" rel="noopener noreferrer">
                    {contact}
                    <ArrowUpRight size={16} />
                  </a>
                ) : (
                  <p>{contact}</p>
                )}
              </div>
            </div>
          )
        )}
        <a className="st-link" href="/help">
          {t('浏览常见问题', 'Browse common questions', '瀏覽常見問題')}
          <ArrowUpRight size={16} />
        </a>
      </div>
    </Page>
  )
}
export function Policy({
  title,
  kind,
  site,
}: SiteProps & { title: string; kind: 'terms' | 'privacy' | 'refund' }) {
  const { t } = useUI()
  const body = site.data?.[kind]?.trim()
  return (
    <article className="st-inner st-reading">
      <Back href="/">{t('返回首页', 'Home', '返回首頁')}</Back>
      <h1>{title}</h1>
      {site.loading || site.error ? (
        <Pending {...site} />
      ) : body ? (
        <div className="st-copy">{body}</div>
      ) : (
        <Notice>
          {t(
            '运营方暂未发布此政策。',
            'The operator has not published this policy yet.',
            '營運方尚未發布此政策。',
          )}{' '}
          <a className="st-link" href="/contact">
            {t('联系运营方', 'Contact the operator', '聯絡營運方')}
          </a>
        </Notice>
      )}
    </article>
  )
}
