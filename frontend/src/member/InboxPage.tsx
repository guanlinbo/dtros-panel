import { useEffect, useRef, useState } from 'react'
import {
  CheckCheck,
  ChevronLeft,
  ChevronRight,
  Inbox,
  Mail,
  MailOpen,
  Megaphone,
  Pin,
  RefreshCw,
  Search,
  X,
} from 'lucide-react'
import { api, date, useData, useUI } from '../core'
import type { Data } from './logic'
import { Header, State, useAction } from './shared'
import { eventTitle, filterInbox, type Entry, type ReadState } from './inbox'
import './inbox.css'

function Reader({ item, close, reload }: { item: Entry; close: () => void; reload: () => void }) {
  const { t, toast } = useUI()
  const task = useAction()
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const el = ref.current!
    el.showModal()
    return () => el.close()
  }, [])
  const message = 'event' in item
  const category = message ? eventTitle(t, item.event) : t('系统公告', 'Announcements')
  const time = message ? item.created_at : item.published_at
  return (
    <dialog
      className="inbox-reader"
      ref={ref}
      aria-labelledby="inbox-reader-title"
      onCancel={(e) => {
        e.preventDefault()
        if (!task.busy) close()
      }}
    >
      <div className="m-between">
        <div className="m-line">
          <span className="badge success">{category}</span>
          <small className="muted">{date(time)}</small>
        </div>
        <button
          type="button"
          className="icon-button"
          disabled={task.busy}
          onClick={close}
          aria-label={t('关闭', 'Close')}
        >
          <X />
        </button>
      </div>
      <h2 id="inbox-reader-title">{item.title || category}</h2>
      <div className="inbox-copy">{item.body || t('暂无正文', 'No message content available')}</div>
      {message && item.read_at && (
        <small className="muted">
          {t('已读', 'Read')} · {date(item.read_at)}
        </small>
      )}
      {!message && item.expires_at && (
        <small className="muted">
          {t('有效至', 'Valid until')} {date(item.expires_at)}
        </small>
      )}
      {task.alert}
      <div className="actions">
        {!message ? (
          <a className="btn" href={'/announcements/' + item.id}>
            {t('在官网查看', 'View on website')}
          </a>
        ) : (
          item.event === 'ticket.replied' && (
            <a className="btn" href="/app/tickets">
              {t('前往工单中心', 'Open support tickets')}
            </a>
          )
        )}
        {message && !item.read_at && (
          <button
            type="button"
            className="primary"
            disabled={task.busy}
            onClick={() =>
              void task.run(async () => {
                await api('/notifications/' + item.id + '/read', { method: 'POST' })
                reload()
                close()
                toast(t('已标为已读', 'Marked as read'))
              })
            }
          >
            <MailOpen />
            {t('标为已读', 'Mark read')}
          </button>
        )}
      </div>
    </dialog>
  )
}

export function Messages() {
  const { t, toast } = useUI()
  const task = useAction()
  const [stack, navigate] = useState<string[]>([])
  const [notice, choose] = useState(false)
  const [search, find] = useState('')
  const [event, setEvent] = useState('')
  const [state, setState] = useState<ReadState>('all')
  const [pinned, pin] = useState(false)
  const [selected, select] = useState<Entry>()
  const cursor = stack.at(-1)
  const inbox = useData<Data<'InboxResult'>>(
    '/notifications' + (cursor ? '?cursor=' + encodeURIComponent(cursor) : ''),
  )
  const notices = useData<Data<'AnnouncementsResult'>>('/announcements')
  const current = notice ? notices : inbox
  const messages = inbox.data?.messages ?? []
  const source = notice ? (notices.data ?? []) : messages
  const entries = filterInbox(source, { search, event, state, pinned }, t)
  const unread = inbox.data?.unread
  const events = [...new Set(messages.map((row) => row.event))]
  const searching = !!search.trim() || (notice ? pinned : state !== 'all' || !!event)
  const busy = task.busy || current.loading
  const types: [ReadState, string][] = [
    ['all', t('全部', 'All')],
    ['unread', t('未读', 'Unread')],
    ['read', t('已读', 'Read')],
  ]
  function clear() {
    find('')
    setEvent('')
    setState('all')
    pin(false)
  }
  function switchSection(next: boolean) {
    if (notice !== next) {
      clear()
      choose(next)
    }
  }
  function refresh() {
    if (!notice && cursor) navigate([])
    else current.reload()
    setEvent('')
  }
  function page(next: string[]) {
    setEvent('')
    navigate(next)
    document.getElementById('inbox-content')?.scrollIntoView({ block: 'start' })
  }
  return (
    <>
      <Header title={t('消息中心', 'Inbox')}>
        <button disabled={busy} onClick={refresh}>
          <RefreshCw />
          {t('刷新', 'Refresh')}
        </button>
        {!notice && (
          <button
            disabled={busy || !unread}
            onClick={() =>
              void task.run(
                async () => {
                  await api('/notifications/read-all', { method: 'POST' })
                  refresh()
                  toast(t('已将所有站内信标为已读', 'All notifications marked read'))
                },
                t('确认将所有页面的站内信标为已读？', 'Mark notifications on every page as read?'),
              )
            }
          >
            <CheckCheck />
            {t('全部已读', 'Mark all read')}
          </button>
        )}
      </Header>
      {!notice && task.alert}
      <section
        className="card m-inbox"
        id="inbox-content"
        aria-label={t('消息和公告', 'Notifications and announcements')}
      >
        <div className="inbox-sections">
          <button
            className="ghost"
            aria-pressed={!notice}
            disabled={task.busy}
            onClick={() => switchSection(false)}
          >
            <Mail />
            {t('站内信', 'Notifications')}
            {!!unread && (
              <span className="badge success" aria-label={t('未读', 'Unread') + ' ' + unread}>
                {unread}
              </span>
            )}
          </button>
          <button
            className="ghost"
            aria-pressed={notice}
            disabled={task.busy}
            onClick={() => switchSection(true)}
          >
            <Megaphone />
            {t('系统公告', 'Announcements')}
          </button>
        </div>
        <div className="inbox-tools">
          {notice ? (
            <button className="inbox-toggle" aria-pressed={pinned} onClick={() => pin(!pinned)}>
              <Pin />
              {t('仅看置顶', 'Pinned only')}
            </button>
          ) : (
            <div className="inbox-toggle" role="group" aria-label={t('阅读状态', 'Read status')}>
              {types.map(([key, label]) => (
                <button key={key} aria-pressed={state === key} onClick={() => setState(key)}>
                  {label}
                </button>
              ))}
            </div>
          )}
          {!notice && (
            <select
              value={event}
              aria-label={t('消息类型', 'Notification type')}
              onChange={(e) => setEvent(e.target.value)}
            >
              <option value="">{t('所有类型', 'All events')}</option>
              {events.map((kind) => (
                <option value={kind} key={kind}>
                  {eventTitle(t, kind)}
                </option>
              ))}
            </select>
          )}
          <div className="inbox-search">
            <Search aria-hidden="true" />
            <input
              type="search"
              placeholder={
                notice
                  ? t('搜索公告', 'Search announcements')
                  : t('搜索本页标题和正文', 'Search this page')
              }
              value={search}
              aria-label={
                notice ? t('搜索公告', 'Search announcements') : t('搜索本页消息', 'Search this page')
              }
              onChange={(e) => find(e.target.value)}
            />
          </div>
        </div>
        <div aria-busy={current.loading}>
          <State q={current}>
            <div className="m-between inbox-count">
              <small role="status">
                {notice ? t('公告', 'Announcements') : t('本页消息', 'On this page')} · {entries.length}
                {searching ? ' / ' + source.length : ''}
              </small>
              {searching && (
                <button type="button" className="ghost" onClick={clear}>
                  {t('清除筛选', 'Clear filters')}
                </button>
              )}
            </div>
            {entries.length ? (
              <ul className="inbox-list">
                {entries.map((entry) => {
                  const message = 'event' in entry
                  const isUnread = message && !entry.read_at
                  const Icon = message ? (isUnread ? Mail : MailOpen) : Megaphone
                  const category = message ? eventTitle(t, entry.event) : t('系统公告', 'Announcements')
                  const time = message ? entry.created_at : entry.published_at
                  return (
                    <li key={entry.id}>
                      <button
                        className="inbox-item"
                        data-unread={isUnread}
                        disabled={busy}
                        aria-haspopup="dialog"
                        onClick={() => select(entry)}
                      >
                        <span className="inbox-icon" aria-hidden="true">
                          <Icon />
                        </span>
                        <span className="inbox-main">
                          <span className="inbox-meta">
                            {isUnread && <span className="badge success">{t('未读', 'Unread')}</span>}
                            {!message && entry.pinned && (
                              <span className="badge success">{t('置顶', 'Pinned')}</span>
                            )}
                            <span>{category}</span>
                            <time dateTime={time ?? undefined}>{date(time)}</time>
                          </span>
                          <strong>{entry.title || category}</strong>
                          {entry.body && <span className="inbox-preview">{entry.body}</span>}
                        </span>
                        <ChevronRight aria-hidden="true" />
                      </button>
                    </li>
                  )
                })}
              </ul>
            ) : (
              <div className="inbox-empty">
                <span className="inbox-icon" aria-hidden="true">
                  {notice ? <Megaphone /> : <Inbox />}
                </span>
                <h2>
                  {searching
                    ? t('没有匹配的记录', 'No matching results')
                    : notice
                      ? t('暂无公告', 'No announcements')
                      : cursor
                        ? t('没有更早的消息', 'No older messages')
                        : t('暂无站内信', 'No notifications yet')}
                </h2>
                {searching && (
                  <p className="muted">
                    {t('试试其他关键词或清除筛选条件。', 'Try another search or clear the filters.')}
                  </p>
                )}
              </div>
            )}
          </State>
        </div>
        {!notice && (cursor || messages.length === 50) && (
          <div className="inbox-pager">
            <button disabled={busy || !cursor} onClick={() => page(stack.slice(0, -1))}>
              <ChevronLeft />
              {t('上一页', 'Previous')}
            </button>
            <span>{stack.length + 1}</span>
            <button
              disabled={busy || messages.length !== 50}
              onClick={() => page([...stack, messages[49].id])}
            >
              {t('下一页', 'Next')}
              <ChevronRight />
            </button>
          </div>
        )}
        {selected && <Reader item={selected} close={() => select(undefined)} reload={inbox.reload} />}
      </section>
    </>
  )
}
