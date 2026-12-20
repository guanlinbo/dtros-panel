import { useRef, useState } from 'react'
import { ArrowRight, Check, Columns3, Gauge, HardDrive, RefreshCcw, Smartphone, X } from 'lucide-react'
import type { components } from '../schema'
import { bytes, money, rate, useData, useUI } from '../core'
import { Notice, Page, Pending, SearchField } from './common'
import './pricing.css'

type Catalog = components['schemas']['CatalogResult']['data']
type Plan = Catalog[number]

const periodKey = (p: Plan) => p.period + '-' + p.period_count
const normalize = (value: string) => value.normalize('NFKC').toLowerCase().replace(/\s+/g, '')

export default function Pricing() {
  const { t } = useUI()
  const dialog = useRef<HTMLDialogElement>(null)
  const catalog = useRef<HTMLDivElement>(null)
  const [cursors, setCursors] = useState<string[]>([])
  const list = useData<Catalog>(
    cursors.length ? '/plans?cursor=' + encodeURIComponent(cursors.at(-1)!) : '/plans',
  )
  const [query, setQuery] = useState('')
  const [period, setPeriod] = useState('')
  const [sort, setSort] = useState('')
  const [available, setAvailable] = useState(false)
  const [differences, setDifferences] = useState(false)
  const [selected, setSelected] = useState<Plan[]>([])
  const periods: Record<Plan['period'], string> = {
    month: t('按月', 'Monthly', '按月'),
    day: t('按天', 'Daily', '按天'),
    trial: t('免费试用', 'Free trial', '免費試用'),
    unlimited: t('不限时', 'No expiry', '不限時'),
    pack: t('流量包', 'Data pack', '流量包'),
  }
  const resets: Record<Plan['reset_rule'], string> = {
    none: t('不重置', 'No reset', '不重設'),
    calendar_month: t('每月初', 'Start of month', '每月初'),
    anniversary: t('每月开通日', 'Monthly anniversary', '每月開通日'),
  }
  function duration(p: Plan) {
    const n = p.period_count
    const days = n + t(' 天', n === 1 ? ' day' : ' days', ' 天')
    if (p.period === 'trial') return periods.trial + ' · ' + days
    if (p.period === 'day') return days
    if (p.period === 'month') return n + t(' 个月', n === 1 ? ' month' : ' months', ' 個月')
    return periods[p.period]
  }
  const quota = (p: Plan) => bytes(p.quota_bytes)
  const devices = (p: Plan) =>
    p.period === 'pack'
      ? '—'
      : p.device_limit + t(' 台设备', p.device_limit === 1 ? ' device' : ' devices', ' 台裝置')
  const speed = (p: Plan) =>
    p.period === 'pack'
      ? '—'
      : p.rate_bps === '0'
        ? t('不限速', 'No speed cap', '不限速')
        : rate(p.rate_bps)
  const reset = (p: Plan) =>
    p.period === 'pack' ? t('仅限当期', 'Current period only', '僅限當期') : resets[p.reset_rule]
  const price = (p: Plan) => money(p.price, p.currency)
  const bool = (v: boolean) => (v ? t('支持', 'Yes', '支援') : t('不支持', 'No', '不支援'))
  const sold = t('已售罄', 'Sold out', '已售完')
  const rows: [string, (p: Plan) => string][] = [
    [t('价格', 'Price', '價格'), price],
    [t('有效期', 'Duration', '有效期'), duration],
    [t('流量', 'Data', '流量'), quota],
    [t('设备', 'Devices', '裝置'), devices],
    [t('速率', 'Speed', '速率'), speed],
    [t('重置规则', 'Reset', '重設規則'), reset],
    [t('续费', 'Renew', '續費'), (p) => bool(p.renewable)],
    [t('升级', 'Upgrade', '升級'), (p) => bool(p.upgradable)],
    [t('库存', 'Availability', '庫存'), (p) => (p.stock === 0 ? sold : t('可选', 'Available', '可選'))],
  ]
  const page = list.data ?? []
  const compared = selected.map((plan) => page.find((p) => p.version_id === plan.version_id) ?? plan)
  const compareRows = rows.filter(
    ([, format]) => !differences || compared.length < 2 || new Set(compared.map(format)).size > 1,
  )
  const durations = new Map(page.map((p) => [periodKey(p), duration(p)]))
  const search = normalize(query)
  const plans = page.filter(
    (p) =>
      (!period || periodKey(p) === period) &&
      (!available || p.stock !== 0) &&
      (!search ||
        [p.name, p.description, duration(p), quota(p), p.currency].some((value) =>
          normalize(value).includes(search),
        )),
  )
  if (sort === 'price')
    plans.sort(
      (a, b) => a.currency.localeCompare(b.currency) || Number(BigInt(a.price) - BigInt(b.price)),
    )
  if (sort === 'quota') plans.sort((a, b) => Number(BigInt(b.quota_bytes) - BigInt(a.quota_bytes)))
  if (sort === 'devices') {
    const limit = (p: Plan) => (p.period === 'pack' ? -1 : p.device_limit)
    plans.sort((a, b) => limit(b) - limit(a))
  }
  function paginate(next: string[]) {
    setSelected(compared)
    setCursors(next)
    setPeriod('')
    catalog.current?.focus({ preventScroll: true })
    catalog.current?.scrollIntoView({ block: 'start' })
  }
  function resetFilters() {
    setQuery('')
    setPeriod('')
    setAvailable(false)
    setSort('')
  }
  function remove(id: string) {
    if (selected.length === 1) dialog.current?.close()
    if (selected.length <= 2) setDifferences(false)
    setSelected((prev) => prev.filter((p) => p.version_id !== id))
  }
  const periodLabel = t('周期', 'Period', '週期')
  const allPeriods = t('全部周期', 'All periods', '全部週期')
  const select = (p: Plan) =>
    p.stock === 0 ? (
      <span className="st-muted">{sold}</span>
    ) : (
      <a href={'/app/shop?plan=' + encodeURIComponent(p.version_id)} className="st-btn st-primary">
        {p.period === 'trial'
          ? t('查看试用', 'View trial', '查看試用')
          : t('选择套餐', 'Choose plan', '選擇方案')}
        <ArrowRight size={16} />
      </a>
    )
  return (
    <Page
      title={t('套餐价格', 'Plans and pricing', '方案價格')}
      detail={t(
        '按流量、速率和设备数选择套餐，最多可同时对比三款。',
        'Compare up to three plans by data, speed and number of devices.',
        '依流量、速率與裝置數選擇方案，最多可同時比較三款。',
      )}
    >
      <div className="st-pricing" ref={catalog} tabIndex={-1}>
        {list.error || !list.data ? (
          <Pending {...list} />
        ) : (
          <>
            {list.data.length === 0 ? (
              <Notice>
                {t('本页暂时没有可选套餐。', 'No plans on this page yet.', '本頁暫時沒有可選方案。')}
              </Notice>
            ) : (
              <>
                <div className="st-tools">
                  <SearchField
                    value={query}
                    set={setQuery}
                    placeholder={t('搜索本页套餐', 'Search plans on this page', '搜尋本頁方案')}
                  />
                  {durations.size > 6 && (
                    <select
                      value={period}
                      onChange={(e) => setPeriod(e.target.value)}
                      aria-label={periodLabel}
                    >
                      <option value="">{allPeriods}</option>
                      {Array.from(durations).map(([k, v]) => (
                        <option key={k} value={k}>
                          {v}
                        </option>
                      ))}
                    </select>
                  )}
                  <select
                    value={sort}
                    onChange={(e) => setSort(e.target.value)}
                    aria-label={t('本页排序', 'Sort this page', '本頁排序')}
                  >
                    <option value="">{t('默认排序', 'Default order', '預設排序')}</option>
                    <option value="price">
                      {t('同币种价格升序', 'Lowest price per currency', '同幣別價格升序')}
                    </option>
                    <option value="quota">{t('流量从高到低', 'Most data first', '流量由高至低')}</option>
                    <option value="devices">
                      {t('设备数从多到少', 'Most devices first', '裝置數由多至少')}
                    </option>
                  </select>
                </div>
                <div className="st-pricing-filters">
                  {durations.size <= 6 && (
                    <div role="group" aria-label={periodLabel} className="st-periods">
                      {[['', allPeriods], ...durations].map(([id, name]) => (
                        <button
                          type="button"
                          key={id}
                          aria-pressed={period === id}
                          onClick={() => setPeriod(id)}
                        >
                          {name}
                        </button>
                      ))}
                    </div>
                  )}
                  <label>
                    <input
                      type="checkbox"
                      checked={available}
                      onChange={(e) => setAvailable(e.target.checked)}
                    />
                    {t('隐藏已售罄', 'Hide sold out', '隱藏已售完')}
                  </label>
                  <span className="st-muted" role="status">
                    {t('本页', 'This page', '本頁')} {plans.length} / {page.length}
                  </span>
                  {(query || period || available || sort) && (
                    <button className="st-link" onClick={resetFilters}>
                      {t('重置筛选', 'Reset filters', '重設篩選')}
                    </button>
                  )}
                </div>
                {!plans.length && <Notice />}
                <div className="st-grid">
                  {plans.map((p) => {
                    const chosen = selected.some((x) => x.version_id === p.version_id)
                    return (
                      <article className={'st-plan' + (chosen ? ' is-chosen' : '')} key={p.version_id}>
                        <div className="st-row">
                          <h2>{p.name}</h2>
                          <label>
                            <input
                              type="checkbox"
                              aria-label={t('对比', 'Compare', '比較') + ' ' + p.name}
                              checked={chosen}
                              disabled={!chosen && selected.length === 3}
                              onChange={() =>
                                chosen ? remove(p.version_id) : setSelected([...selected, p])
                              }
                            />
                            {chosen ? t('已选', 'Selected', '已選') : t('对比', 'Compare', '比較')}
                          </label>
                        </div>
                        <div className="st-pricing-total">
                          <strong className="st-price">{price(p)}</strong>
                          <span>{duration(p)}</span>
                        </div>
                        {p.description && <p>{p.description}</p>}
                        <ul>
                          <li>
                            <HardDrive />
                            {t('流量', 'Data', '流量')}
                            <strong>{quota(p)}</strong>
                          </li>
                          {p.period !== 'pack' && (
                            <>
                              <li>
                                <Smartphone />
                                {t('设备', 'Devices', '裝置')}
                                <strong>{devices(p)}</strong>
                              </li>
                              <li>
                                <Gauge />
                                {t('速率', 'Speed', '速率')}
                                <strong>{speed(p)}</strong>
                              </li>
                            </>
                          )}
                          <li>
                            <RefreshCcw />
                            {t('流量重置', 'Data reset', '流量重設')}
                            <strong>{reset(p)}</strong>
                          </li>
                        </ul>
                        {(p.renewable || p.upgradable) && (
                          <div className="st-pricing-options">
                            {p.renewable && (
                              <span>
                                <Check size={15} />
                                {t('可续费', 'Renewable', '可續費')}
                              </span>
                            )}
                            {p.upgradable && (
                              <span>
                                <Check size={15} />
                                {t('可升级', 'Upgradable', '可升級')}
                              </span>
                            )}
                          </div>
                        )}
                        {select(p)}
                      </article>
                    )
                  })}
                </div>
              </>
            )}
          </>
        )}
        {(cursors.length > 0 || page.length === 50) && (
          <nav className="st-pagination" aria-label={t('套餐分页', 'Plan pages', '方案分頁')}>
            <button
              className="st-btn st-secondary"
              disabled={!cursors.length || list.loading}
              onClick={() => paginate(cursors.slice(0, -1))}
            >
              {t('上一页', 'Previous', '上一頁')}
            </button>
            <span>{cursors.length + 1}</span>
            <button
              className="st-btn st-secondary"
              disabled={page.length !== 50 || list.loading}
              onClick={() => {
                const last = list.data?.at(-1)
                if (last) paginate([...cursors, last.plan_id])
              }}
            >
              {t('下一页', 'Next', '下一頁')}
            </button>
          </nav>
        )}
        {selected.length > 0 && (
          <section className="st-compare">
            <strong aria-live="polite">
              {t('已选', 'Selected', '已選')} {selected.length}/3
            </strong>
            <div className="st-pricing-chips">
              {compared.map((p) => (
                <button
                  key={p.version_id}
                  aria-label={t('移除', 'Remove', '移除') + ' ' + p.name}
                  onClick={() => remove(p.version_id)}
                >
                  <span>{p.name}</span>
                  <X size={14} />
                </button>
              ))}
            </div>
            <button
              className="st-link"
              onClick={() => {
                setSelected([])
                setDifferences(false)
              }}
            >
              {t('清空', 'Clear all', '清除全部')}
            </button>
            <button
              className="st-btn st-primary"
              onClick={() => dialog.current?.showModal()}
              aria-haspopup="dialog"
            >
              <Columns3 size={17} />
              {t('查看对比', 'Compare', '查看比較')}
            </button>
            <dialog className="st-pricing-dialog" ref={dialog} aria-labelledby="st-pricing-title">
              <div className="st-pricing-dialog-head">
                <h2 id="st-pricing-title">{t('套餐对比', 'Compare plans', '方案比較')}</h2>
                {selected.length > 1 && (
                  <label>
                    <input
                      type="checkbox"
                      checked={differences}
                      onChange={(e) => setDifferences(e.target.checked)}
                    />
                    {t('只看差异', 'Differences only', '只看差異')}
                  </label>
                )}
                <button
                  className="st-icon"
                  aria-label={t('关闭', 'Close', '關閉')}
                  onClick={() => dialog.current?.close()}
                >
                  <X size={20} />
                </button>
              </div>
              <div
                tabIndex={0}
                className="st-scroll"
                role="region"
                aria-label={t('套餐对比表', 'Comparison table', '方案比較表')}
              >
                <table>
                  <thead>
                    <tr>
                      <th>{t('套餐', 'Plan', '方案')}</th>
                      {compared.map((p) => (
                        <th key={p.version_id}>
                          {p.name}
                          <button
                            type="button"
                            className="st-icon"
                            aria-label={t('移除', 'Remove', '移除') + ' ' + p.name}
                            onClick={() => remove(p.version_id)}
                          >
                            <X size={16} />
                          </button>
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {!compareRows.length && (
                      <tr>
                        <td colSpan={selected.length + 1}>
                          {t(
                            '所选套餐的对比项均相同。',
                            'All compared features are identical.',
                            '所選方案的比較項目均相同。',
                          )}
                        </td>
                      </tr>
                    )}
                    {compareRows.map(([label, format]) => (
                      <tr key={label}>
                        <th scope="row">{label}</th>
                        {compared.map((p) => (
                          <td key={p.version_id}>{format(p)}</td>
                        ))}
                      </tr>
                    ))}
                    <tr>
                      <th scope="row">{t('购买', 'Purchase', '購買')}</th>
                      {compared.map((p) => (
                        <td key={p.version_id}>{select(p)}</td>
                      ))}
                    </tr>
                  </tbody>
                </table>
              </div>
            </dialog>
          </section>
        )}
      </div>
    </Page>
  )
}
