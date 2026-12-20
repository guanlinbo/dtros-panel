import type { Data, Translate } from './logic'

export type Message = Data<'InboxResult'>['messages'][number]
export type Notice = Data<'AnnouncementsResult'>[number]
export type Entry = Message | Notice
export type ReadState = 'all' | 'unread' | 'read'

// 后端可新增事件，保留原始 event，避免把不同事件合并成同一类。
export function eventTitle(t: Translate, event: string) {
  return event === 'ticket.replied' ? t('客服回复', 'Support reply', '客服回覆') : event
}

function normalize(value: string) {
  return value.normalize('NFKC').trim().toLowerCase()
}

export function filterInbox(
  items: Entry[],
  filters: { search: string; state: ReadState; event: string; pinned: boolean },
  t: Translate,
) {
  const term = normalize(filters.search)
  return items.filter((row) => {
    const message = 'event' in row
    if (message) {
      if (filters.event && row.event !== filters.event) return false
      if (filters.state === 'read' && !row.read_at) return false
      if (filters.state === 'unread' && row.read_at) return false
    } else if (filters.pinned && !row.pinned) return false
    if (!term) return true
    const fields = [row.title, row.body]
    if (message) fields.push(row.event, eventTitle(t, row.event))
    return fields.some((field) => normalize(field).includes(term))
  })
}
