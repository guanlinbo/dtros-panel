import { test } from 'node:test'
import assert from 'node:assert/strict'
import { filterInbox, eventTitle, type Message, type Notice, type ReadState } from './inbox.ts'

const t = (cn: string) => cn
const at = '2026-12-20T10:00:00Z'
const reply: Message = {
  id: 'a',
  event: 'ticket.replied',
  created_at: at,
  title: '',
  body: '已回复您的问题',
  read_at: null,
}
const other: Message = {
  ...reply,
  id: 'b',
  event: 'order.created',
  title: '新订单',
  body: 'Invoice １２３',
  read_at: at,
}
const base = { state: 'all' as ReadState, event: '', search: '', pinned: false }

test('按实际事件、已读状态和标题正文交叉筛选并保留原顺序', () => {
  const rows = [reply, other]
  assert.deepEqual(filterInbox(rows, base, t), rows)
  assert.deepEqual(filterInbox(rows, { ...base, state: 'unread', search: '客服回复' }, t), [reply])
  assert.deepEqual(
    filterInbox(rows, { ...base, state: 'read', search: ' INVOICE 123 ', event: other.event }, t),
    [other],
  )
  assert.deepEqual(filterInbox(rows, { ...base, search: '订单', event: reply.event }, t), [])
  assert.deepEqual(filterInbox(rows, { ...base, state: 'read', event: reply.event }, t), [])
  assert.equal(eventTitle(t, other.event), other.event)
  assert.equal(reply.read_at, null)
})

test('公告单独按置顶和关键词筛选，已读过滤不影响公告', () => {
  const row: Notice = {
    id: 'a',
    title: '维护通知',
    body: '',
    published_at: at,
    expires_at: null,
    pinned: false,
  }
  const pinned = { ...row, id: 'b', pinned: true }
  assert.deepEqual(
    filterInbox([row, pinned], { ...base, search: '维护', state: 'unread', pinned: true }, t),
    [pinned],
  )
  assert.deepEqual(filterInbox([row, pinned], { ...base, search: '无匹配' }, t), [])
})
