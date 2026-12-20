import { useState, useContext, useRef } from 'react'
import { Download, Paperclip } from 'lucide-react'
import { useUI, useData, api, date, bytes } from '../core'
import { type Result, value, query, uuid, saveAs, label } from './tools'
import { Head, Modal, Toggle, Field, ID, Table, Me, usePage, Load, Filter, State } from './kit'
import { TicketQueue, TicketCategory } from './TicketStats'

type Ticket = Result<'TicketsResult'>[number]
type Notice = Result<'AdminAnnouncementsResult'>[number]
type Template = Result<'TemplatesResult'>[number]
type Delivery = Result<'DeliveriesResult'>[number]

export function Tickets({ id }: { id: string }) {
  return id ? <Thread id={id} /> : <TicketList />
}
function TicketList() {
  const { t } = useUI()
  const me = useContext(Me)
  const [state, set] = useState(''),
    [mine, pick] = useState(false)
  const list = usePage<Ticket>(
    query('/admin/tickets', { state, assignee: mine ? me.id : '' }),
    (r) => r.id,
  )
  return (
    <>
      <Head title={t('工单中心', 'Support')}>
        <label className="adm-check">
          <input type="checkbox" checked={mine} onChange={(e) => pick(e.target.checked)} />
          {t('仅分配给我', 'Assigned to me')}
        </label>
        <Filter choices={['open', 'waiting', 'closed']} state={state} set={set} />
        <button disabled={list.loading} onClick={list.reload}>
          {t('刷新', 'Refresh')}
        </button>
      </Head>
      <section className="card">
        <Load res={list}>{(rows) => <TicketQueue rows={rows} me={me.id} />}</Load>
        {list.nav}
      </section>
    </>
  )
}
function ReplyDraft() {
  const { t, toast } = useUI()
  const input = useRef<HTMLTextAreaElement>(null)
  const snippets = [
    [
      t('连接问题', 'Connection'),
      t(
        '请告诉我们设备系统、客户端名称和版本，以及问题出现的时间和时区。请勿提供订阅地址、二维码或密钥。',
        'Please share your operating system, client name and version, and the time and time zone of the issue. Keep subscription URLs, QR codes and keys private.',
      ),
    ],
    [
      t('订单核对', 'Order details'),
      t(
        '请提供订单号、付款时间和币种，方便我们核对。请勿发送银行卡号、密码或验证码。',
        'Please share the order number, payment time and currency so we can check the order. Never send card numbers, passwords or verification codes.',
      ),
    ],
    [
      t('补充截图', 'Screenshot'),
      t(
        '请附上错误提示的截图。发送前请遮挡邮箱、支付信息、订阅地址和二维码。',
        'Please attach a screenshot of the error. Hide your email, payment details, subscription URL and QR codes before sending it.',
      ),
    ],
  ]
  function insert(text: string) {
    const el = input.current
    if (!el) return
    const at = el.selectionEnd
    const block =
      (at && el.value[at - 1] !== '\n' ? '\n' : '') +
      text +
      (at < el.value.length && el.value[at] !== '\n' ? '\n' : '')
    if (block.length + el.value.length > el.maxLength) {
      toast(t('插入后将超出字数限制，请先精简内容。', 'Shorten the draft before inserting this reply.'))
      return
    }
    el.setRangeText(block, at, at, 'end')
    el.focus()
  }
  return (
    <>
      <div className="adm-quick-replies" role="group" aria-label={t('快捷回复', 'Quick replies')}>
        <small className="muted">{t('插入快捷回复', 'Insert a quick reply')}</small>
        {snippets.map(([name, text]) => (
          <button key={name} type="button" title={text} onClick={() => insert(text)}>
            {name}
          </button>
        ))}
      </div>
      <label>
        {t(
          '用户可见，发送后 30 分钟内可追加附件',
          'Visible to the user. Attach files within 30 minutes of posting.',
        )}
        <textarea ref={input} required maxLength={10000} name="body" rows={7} />
      </label>
    </>
  )
}

function Thread({ id }: { id: string }) {
  const { t, toast } = useUI()
  const me = useContext(Me)
  const path = '/admin/tickets/' + id
  const thread = useData<Result<'ThreadResult'>>(path)
  const [mode, open] = useState(''),
    [message, pick] = useState('')
  const close = () => open('')
  const title: Record<string, string> = {
    assign: t('分派工单', 'Assign'),
    close: t('关闭工单', 'Close ticket'),
    reply: t('公开回复', 'Reply to user'),
    note: t('内部备注', 'Internal note'),
    upload: t('追加附件', 'Attach file'),
  }
  async function download(file: { id: string; filename: string }) {
    try {
      saveAs(await api<Blob>(path + '/attachments/' + file.id, { blob: true }), file.filename)
    } catch (e) {
      if (e instanceof Error) toast(e.message)
    }
  }
  async function submit(f: FormData) {
    if (mode === 'upload') {
      const file = f.get('attachment')
      if (!(file instanceof File) || !file.size || file.size > 5242880)
        throw Error(t('文件不能为空，最大 5 MiB', 'Select a non-empty file up to 5 MiB'))
      await api(query(path + '/messages/' + message + '/attachments', { filename: file.name }), {
        body: file,
      })
    } else if (mode === 'assign')
      await api(path + '/assign', { body: { assignee_id: value(f, 'assignee') || null } })
    else if (mode === 'close') await api(path + '/close', { method: 'POST' })
    else {
      const body = value(f, 'body')
      if (!body) throw Error(t('请填写内容', 'Enter a message'))
      await api(path + '/messages', { body: { body, internal: mode === 'note' } })
    }
    thread.reload()
  }
  return (
    <>
      <Head title={t('工单详情', 'Conversation')}>
        <a href="/admin/tickets">{t('返回工单', 'All tickets')}</a>
      </Head>
      <Load res={thread}>
        {({ ticket: r, messages }) => (
          <>
            <section className="card stack">
              <div className="adm-tools">
                <h2>{r.subject}</h2>
                <State value={r.state} />
              </div>
              <div className="actions">
                <TicketCategory value={r.category} />
                <State value={r.priority} />
                {t('用户', 'User')}
                <ID id={r.user_id} />
                {t('处理人', 'Assignee')}
                <ID id={r.assignee_id} />
                {r.refund_order_id && (
                  <>
                    {t('关联退款订单', 'Refund order')} <ID id={r.refund_order_id} />
                  </>
                )}
              </div>
              {r.state !== 'closed' && (
                <div className="actions">
                  {['assign', 'close'].map((k) => (
                    <button key={k} onClick={() => open(k)}>
                      {title[k]}
                    </button>
                  ))}
                </div>
              )}
            </section>
            <section className="card stack">
              {messages.map((m) => (
                <div
                  className={
                    'adm-thread ' + (m.from_staff ? 'staff ' : '') + (m.internal ? 'internal' : '')
                  }
                  key={m.id}
                >
                  <div className="adm-tools">
                    <b>
                      {m.internal
                        ? title.note
                        : m.from_staff
                          ? t('客服', 'Staff')
                          : t('用户', 'Customer')}
                    </b>
                    <small>{date(m.created_at)}</small>
                  </div>
                  <p>{m.body}</p>
                  <div className="actions">
                    {m.attachments.map((file) => (
                      <button key={file.id} onClick={() => download(file)}>
                        <Download size={14} />
                        {file.filename} · {bytes(file.size_bytes)}
                      </button>
                    ))}
                    {r.state !== 'closed' &&
                      m.admin_id === me.id &&
                      m.attachments.length < 3 &&
                      Date.now() - Date.parse(m.created_at) < 1800000 && (
                        <button
                          onClick={() => {
                            pick(m.id)
                            open('upload')
                          }}
                        >
                          <Paperclip size={15} />
                          {title.upload}
                        </button>
                      )}
                  </div>
                </div>
              ))}
              {r.state !== 'closed' && (
                <div className="actions">
                  <button className="primary" onClick={() => open('reply')}>
                    {title.reply}
                  </button>
                  <button onClick={() => open('note')}>{title.note}</button>
                </div>
              )}
            </section>
            {mode && (
              <Modal
                title={title[mode]}
                danger={['close', 'assign'].includes(mode)}
                close={close}
                submit={submit}
                otp={false}
                action={
                  mode === 'reply'
                    ? t('发送回复', 'Send reply')
                    : mode === 'note'
                      ? t('保存备注', 'Save note')
                      : undefined
                }
              >
                {mode === 'close' && <strong>{r.subject}</strong>}
                {mode === 'assign' && (
                  <Field
                    name="assignee"
                    label={t('管理员 ID（留空取消分派）', 'Staff ID · blank unassigns')}
                    required={false}
                    pattern={uuid}
                    defaultValue={me.id}
                  />
                )}
                {mode === 'reply' && <ReplyDraft />}
                {mode === 'note' && (
                  <label>
                    {t('仅客服可见', 'Visible only to staff')}
                    <textarea required maxLength={10000} name="body" rows={6} />
                  </label>
                )}
                {mode === 'upload' && (
                  <Field
                    name="attachment"
                    label={t(
                      '图片、PDF 或纯文本，最大 5 MiB',
                      'Images, PDF or plain text · 5 MiB limit',
                    )}
                    type="file"
                    accept="image/jpeg,image/png,image/webp,image/gif,text/plain,application/pdf"
                  />
                )}
              </Modal>
            )}
          </>
        )}
      </Load>
    </>
  )
}

function Announcements() {
  const { t } = useUI()
  const [mode, open] = useState(''),
    [item, select] = useState<Notice>()
  const list = usePage<Notice>('/admin/announcements', (r) => r.id)
  const title: Record<string, string> = {
    publish: t('发布公告', 'Publish'),
    withdraw: t('撤回公告', 'Withdraw'),
    add: t('新建公告', 'New announcement'),
    detail: t('公告详情', 'Announcement'),
  }
  const submit = async (f: FormData) => {
    const otp = value(f, 'otp')
    if (mode === 'add')
      await api('/admin/announcements', {
        body: { title: value(f, 'title'), body: value(f, 'body'), pinned: f.has('pinned'), otp },
      })
    else {
      const end = value(f, 'end')
      if (end && Date.parse(end) <= Date.now())
        throw Error(t('到期时间应在未来', 'Expiry must be in the future'))
      await api('/admin/announcements/' + item?.id + '/' + mode, {
        body: { otp, expires_at: end ? new Date(end).toISOString() : undefined },
      })
    }
    list.reset()
  }
  return (
    <section className="card stack">
      <div className="adm-tools">
        <h2>{t('公告管理', 'Announcements')}</h2>
        <button
          className="primary"
          onClick={() => {
            select(undefined)
            open('add')
          }}
        >
          {title.add}
        </button>
      </div>
      <Load res={list}>
        {(rows) => (
          <Table
            rows={rows}
            keyOf={(r) => r.id}
            search={(r) => r.title + ' ' + r.body}
            columns={[
              [
                t('标题', 'Title'),
                (r) => (
                  <button
                    onClick={() => {
                      select(r)
                      open('detail')
                    }}
                  >
                    {r.pinned ? '↑ ' : ''}
                    {r.title}
                  </button>
                ),
                (r) => r.title,
              ],
              [t('创建', 'Created'), (r) => date(r.created_at), (r) => r.created_at],
              [
                t('发布', 'Published'),
                (r) => (r.published_at ? date(r.published_at) : t('草稿', 'Draft')),
              ],
              [t('到期', 'Expires'), (r) => date(r.expires_at)],
              [
                t('操作', 'Actions'),
                (r) =>
                  r.expires_at && Date.parse(r.expires_at) <= Date.now() ? (
                    t('已结束', 'Ended')
                  ) : (
                    <button
                      onClick={() => {
                        select(r)
                        open(r.published_at ? 'withdraw' : 'publish')
                      }}
                    >
                      {r.published_at ? title.withdraw : title.publish}
                    </button>
                  ),
              ],
            ]}
          />
        )}
      </Load>
      {list.nav}
      {mode && (
        <Modal
          title={title[mode]}
          danger={mode !== 'add'}
          close={() => open('')}
          submit={mode === 'detail' ? undefined : submit}
        >
          {mode === 'add' ? (
            <>
              <Field name="title" label={t('标题', 'Title')} maxLength={120} />
              <label>
                {t('正文', 'Body')}
                <textarea rows={8} name="body" required maxLength={20000} />
              </label>
              <Toggle name="pinned">{t('置顶', 'Pin')}</Toggle>
            </>
          ) : (
            <>
              <b>{item?.title}</b>
              <p style={{ whiteSpace: 'pre-wrap' }}>{item?.body}</p>
            </>
          )}
          {mode === 'publish' && (
            <Field
              name="end"
              label={t('到期时间（设备时间，可空）', 'Expiration · device time, optional')}
              type="datetime-local"
              required={false}
            />
          )}
        </Modal>
      )}
    </section>
  )
}

function Templates() {
  const { t } = useUI()
  const [item, edit] = useState<Template | 'new'>()
  const [channel, choose] = useState('inbox')
  const templates = useData<Template[]>('/admin/notification-templates')
  const base = item === 'new' ? undefined : item
  return (
    <section className="card stack">
      <div className="adm-tools">
        <h2>{t('通知模板', 'Templates')}</h2>
        <button
          onClick={() => {
            choose('inbox')
            edit('new')
          }}
        >
          {t('新增模板', 'New template')}
        </button>
      </div>
      <Load res={templates}>
        {(rows) => (
          <Table
            rows={rows}
            keyOf={(r) => r.id}
            search={(r) => [r.event, r.locale, r.subject].join(' ')}
            columns={[
              [t('事件', 'Event'), (r) => r.event, (r) => r.event],
              [t('渠道', 'Channel'), (r) => label(t, r.channel)],
              [t('语言', 'Language'), (r) => r.locale],
              [t('更新时间', 'Updated'), (r) => date(r.updated_at), (r) => r.updated_at],
              [
                t('操作', 'Actions'),
                (r) => (
                  <button
                    onClick={() => {
                      choose(r.channel)
                      edit(r)
                    }}
                  >
                    {t('编辑', 'Edit')}
                  </button>
                ),
              ],
            ]}
          />
        )}
      </Load>
      {item && (
        <Modal
          title={t('保存通知模板', 'Save template')}
          danger
          close={() => edit(undefined)}
          submit={async (f) => {
            await api('/admin/notification-templates', {
              method: 'PUT',
              body: {
                event: value(f, 'event'),
                channel,
                locale: value(f, 'locale'),
                subject: value(f, 'subject'),
                body: value(f, 'body'),
                otp: value(f, 'otp'),
              },
            })
            templates.reload()
          }}
        >
          <p>
            {t(
              '同事件、渠道、语言的模板将被覆盖。当前投递使用 zh-CN。',
              'An identical event, channel and language will be overwritten. Delivery currently uses zh-CN.',
            )}
          </p>
          <Field
            label={t('事件', 'Event')}
            name="event"
            pattern="[a-z]+(\.[a-z_]+)+"
            placeholder="ticket.reply"
            defaultValue={base?.event}
          />
          <Field
            label={t('语言', 'Language')}
            name="locale"
            pattern="[a-z]{2}(-[A-Z]{2})?"
            defaultValue={base?.locale ?? 'zh-CN'}
          />
          <label>
            {t('渠道', 'Channel')}
            <select value={channel} onChange={(e) => choose(e.target.value)}>
              <option value="inbox">{label(t, 'inbox')}</option>
              <option value="email">{label(t, 'email')}</option>
            </select>
          </label>
          <Field
            label={t('主题', 'Subject')}
            name="subject"
            maxLength={200}
            required={channel === 'email'}
            defaultValue={base?.subject}
          />
          <label>
            {t('正文', 'Body')}
            <textarea required rows={6} maxLength={20000} name="body" defaultValue={base?.body} />
          </label>
        </Modal>
      )}
    </section>
  )
}

export function Content() {
  const { t } = useUI()
  const [state, set] = useState('')
  const list = usePage<Delivery>(query('/admin/notifications', { state }), (r) => r.id)
  return (
    <>
      <Head title={t('内容与消息', 'Content & delivery')}>
        <a href="/admin/site">{t('网站设置', 'Site settings')}</a>
      </Head>
      <Announcements />
      <Templates />
      <section className="card stack">
        <div className="adm-tools">
          <h2>{t('发送记录', 'Delivery history')}</h2>
          <Filter choices={['pending', 'sent', 'failed']} state={state} set={set} />
        </div>
        <Load res={list}>
          {(rows) => (
            <Table
              rows={rows}
              keyOf={(r) => r.id}
              search={(r) => [r.event, r.user_id, r.last_error].join(' ')}
              columns={[
                [t('事件', 'Event'), (r) => r.event, (r) => r.event],
                [t('渠道', 'Channel'), (r) => label(t, r.channel)],
                [t('用户', 'User'), (r) => <ID id={r.user_id} />],
                [t('状态', 'Status'), (r) => <State value={r.state} />],
                [t('尝试', 'Attempts'), (r) => r.attempts],
                [t('错误码', 'Error code'), (r) => r.last_error ?? '—'],
                [t('发送时间', 'Sent'), (r) => date(r.sent_at), (r) => r.sent_at ?? ''],
              ]}
            />
          )}
        </Load>
        {list.nav}
      </section>
    </>
  )
}
