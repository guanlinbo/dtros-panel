import { useState } from 'react'
import { ChartBar, ChevronDown, Search, X } from 'lucide-react'
import { date, useUI } from '../core'
import { ID, State, Table } from './kit'
import { label, type Result, type T } from './tools'
import './ticket-stats.css'

type Ticket = Result<'TicketsResult'>[number]
type Group = 'state' | 'category' | 'priority' | 'assignment'

function category(t: T, value: string) {
  const names: Record<string, string> = {
    technical: t('技术支持', 'Technical'),
    billing: t('支付', 'Billing'),
    subscription: t('订阅', 'Subscription'),
    refund: t('退款', 'Refund'),
    other: t('其他', 'Other'),
  }
  return Object.hasOwn(names, value) ? names[value] : value
}

export function TicketCategory({ value }: { value: string }) {
  const { t } = useUI()
  return <span>{category(t, value)}</span>
}

export function TicketQueue({ rows, me }: { rows: Ticket[]; me: string }) {
  const { t, locale } = useUI()
  const [show, expand] = useState(false)
  const [search, change] = useState('')
  const [group, choose] = useState<Group>('state')
  const [selected, filter] = useState<string | null>(null)
  const groups: [Group, string][] = [
    ['state', t('状态', 'Status')],
    ['category', t('分类', 'Category')],
    ['priority', t('优先级', 'Priority')],
    ['assignment', t('分派情况', 'Assignment')],
  ]
  function field(r: Ticket) {
    if (group !== 'assignment') return r[group]
    if (!r.assignee_id) return 'unassigned'
    return r.assignee_id === me ? 'mine' : 'others'
  }
  function name(key: string) {
    if (group === 'category') return category(t, key)
    if (group !== 'assignment') return label(t, key)
    if (key === 'mine') return t('分配给我', 'Assigned to me')
    if (key === 'others') return t('其他客服', 'Other agents')
    return t('未分派', 'Unassigned')
  }
  const needle = search.trim().toLowerCase()
  const matches = rows.filter((r) =>
    [r.id, r.subject, r.user_id, r.category, category(t, r.category), r.assignee_id, r.refund_order_id]
      .join(' ')
      .toLowerCase()
      .includes(needle),
  )
  const counts = new Map<string, number>()
  for (const row of matches) {
    const key = field(row)
    counts.set(key, (counts.get(key) ?? 0) + 1)
  }
  const bars = [...counts].sort((a, b) => b[1] - a[1])
  const visible = selected === null ? matches : matches.filter((r) => field(r) === selected)
  const percent = new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 1 })
  const hint = t('搜索本页', 'Search this page')
  return (
    <div className="stack adm-ticket-queue">
      <div className="adm-tools">
        <div className="actions">
          <button
            type="button"
            aria-expanded={show}
            aria-controls="ticket-stats"
            onClick={() => expand(!show)}
          >
            <ChartBar />
            {t('工单统计', 'Ticket breakdown')}
            <ChevronDown aria-hidden="true" />
          </button>
          <small className="muted" role="status">
            {t('本页显示', 'Showing on this page')} {visible.length} / {rows.length}
          </small>
          {selected !== null && (
            <button type="button" className="adm-ticket-chip" onClick={() => filter(null)}>
              {name(selected)} · {t('清除', 'Clear')} <X />
            </button>
          )}
        </div>
        <label>
          <Search />
          <input
            type="search"
            aria-label={hint}
            placeholder={hint}
            value={search}
            onChange={(event) => {
              change(event.target.value)
              filter(null)
            }}
          />
        </label>
      </div>
      <section id="ticket-stats" hidden={!show}>
        <div className="actions" role="group" aria-label={t('统计维度', 'Group by')}>
          {groups.map(([key, title]) => (
            <button
              key={key}
              type="button"
              aria-pressed={group === key}
              onClick={() => {
                choose(key)
                filter(null)
              }}
            >
              {title}
            </button>
          ))}
        </div>
        <p className="muted">
          {t(
            '仅统计当前页符合搜索条件的工单，共 ',
            'Only matching tickets on this page are counted. Total ',
          )}
          <b>{matches.length}</b>
          {t(' 件。点击分组筛选下方列表。', '. Select a group to filter the list below.')}
        </p>
        <div className="adm-ticket-bars">
          {bars.map(([key, count]) => (
            <button
              type="button"
              key={key}
              aria-pressed={selected === key}
              onClick={() => filter(selected === key ? null : key)}
            >
              <span>{name(key)}</span>
              <span className="adm-ticket-track" aria-hidden="true">
                <i style={{ width: (count / matches.length) * 100 + '%' }} />
              </span>
              <b>{count}</b>
              <small>{percent.format(count / matches.length)}</small>
            </button>
          ))}
        </div>
      </section>
      <Table
        rows={visible}
        keyOf={(r) => r.id}
        columns={[
          [
            t('工单', 'Ticket'),
            (r) => <a href={'/admin/tickets/' + r.id}>{r.subject}</a>,
            (r) => r.subject,
          ],
          [t('分类', 'Category'), (r) => category(t, r.category), (r) => category(t, r.category)],
          [
            t('优先级', 'Priority'),
            (r) => <State value={r.priority} />,
            (r) => ['low', 'normal', 'high'].indexOf(r.priority),
          ],
          [t('状态', 'Status'), (r) => <State value={r.state} />, (r) => r.state],
          [
            t('处理人', 'Assignee'),
            (r) =>
              r.assignee_id ? (
                <ID id={r.assignee_id} />
              ) : (
                <span className="muted">{t('未分派', 'Unassigned')}</span>
              ),
          ],
          [t('更新', 'Updated'), (r) => date(r.updated_at), (r) => r.updated_at],
        ]}
      />
    </div>
  )
}
