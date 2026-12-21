import { useState } from 'react'
import { ArrowUpRight, Radio, Tags, Wrench } from 'lucide-react'
import { date, useUI } from '../core'
import { ID, Modal, Secret, State, Table } from './kit'
import { label, type Result } from './tools'
import './node-detail.css'

type Node = Result<'AdminNodesResult'>[number]
type Action = 'mode' | 'member' | 'rotate'
type Props = {
  rows: Node[]
  groups: Result<'GroupsResult'>
  labels: Record<Action, string>
  open: (kind: Action, node: Node) => void
}

function Membership({ node, names }: { node: Node; names: Map<string, string> }) {
  const { t } = useUI()
  return (
    <div className="adm-node-groups">
      {!node.group_ids.length && <span className="muted">{t('未分组', 'Ungrouped')}</span>}
      {node.group_ids.map((id) => (
        <span key={id}>
          {names.get(id)} <ID id={id} />
        </span>
      ))}
    </div>
  )
}

const protocolNames: Record<string, string> = {
  vless_reality: 'VLESS+REALITY',
  hysteria2: 'Hysteria2',
  anytls: 'AnyTLS',
  trojan: 'Trojan',
}

// Protocols 显示节点自报的协议端点。Hysteria2 为 UDP，其余为 TCP。
function Protocols({ node }: { node: Node }) {
  const { t } = useUI()
  const list = node.protocols ?? []
  if (!list.length)
    return (
      <span className="muted">
        {t(
          '节点尚未上报，订阅只能使用登记的 Trojan 地址',
          'Not reported yet; subscriptions use the registered Trojan address',
        )}
      </span>
    )
  return (
    <ul className="adm-node-protocols">
      {list.map((p) => (
        <li key={p.protocol}>
          <strong>{protocolNames[p.protocol] ?? p.protocol}</strong>{' '}
          <code>
            {p.host}:{p.port}/{p.protocol === 'hysteria2' ? 'udp' : 'tcp'}
          </code>{' '}
          <span className="muted">
            SNI {p.server_name} · {date(p.reported_at)}
          </span>
        </li>
      ))}
    </ul>
  )
}

export function NodeTable({ rows, groups, labels, open }: Props) {
  const { t, timezone } = useUI()
  const [status, setStatus] = useState('')
  const [region, setRegion] = useState('')
  const [node, show] = useState<Node>()
  const names = new Map(groups.map((group) => [group.id, group.name]))
  const regions = [...new Set(rows.map((row) => row.region))].sort()
  const regional = rows.filter((row) => !region || row.region === region)
  const filtered = regional.filter((row) => !status || row.status === status)
  const detail = t('节点详情', 'Node details', '節點詳情')
  const heartbeat = t('最近心跳', 'Last heartbeat')
  const seen = (row: Node) =>
    row.last_seen_at ? date(row.last_seen_at) : t('暂无心跳', 'No heartbeat yet')
  function edit(kind: Action, current: Node) {
    show(undefined)
    open(kind, current)
  }

  return (
    <>
      <div className="adm-node-filters">
        <div role="group" aria-label={t('按节点状态筛选本页', 'Filter this page by node status')}>
          {['', 'online', 'offline', 'maintenance'].map((value) => (
            <button
              key={value}
              type="button"
              aria-pressed={status === value}
              onClick={() => setStatus(value)}
            >
              {value ? label(t, value) : t('本页全部', 'All on page')}
              <b>{value ? regional.filter((row) => row.status === value).length : regional.length}</b>
            </button>
          ))}
        </div>
        <select
          aria-label={t('筛选本页地区', 'Filter regions on this page')}
          value={region}
          onChange={(e) => setRegion(e.target.value)}
        >
          <option value="">{t('全部地区', 'All regions')}</option>
          {regions.map((code) => (
            <option key={code}>{code}</option>
          ))}
        </select>
      </div>
      <Table
        rows={filtered}
        keyOf={(row) => row.id}
        search={(row) =>
          [
            row.id,
            row.name,
            row.region,
            row.endpoint,
            row.status,
            ...(row.protocols ?? []).map((p) => protocolNames[p.protocol] ?? p.protocol),
            ...row.tags,
            ...row.group_ids,
            ...row.group_ids.map((id) => names.get(id)),
          ].join(' ')
        }
        columns={[
          [
            t('节点', 'Node'),
            (row) => (
              <div className="adm-node-title">
                <button type="button" aria-label={detail + ' · ' + row.name} onClick={() => show(row)}>
                  {row.name} <ArrowUpRight size={15} aria-hidden="true" />
                </button>
                <span>
                  {row.region} · <ID id={row.id} />
                </span>
                <Secret value={row.endpoint} />
              </div>
            ),
            (row) => row.name,
          ],
          [
            t('分组与标签', 'Groups & tags'),
            (row) => (
              <>
                <Membership node={row} names={names} />
                <small className="muted">{row.tags.join(' · ')}</small>
              </>
            ),
          ],
          [t('状态', 'Status'), (row) => <State value={row.status} />, (row) => row.status],
          [t('倍率', 'Rate'), (row) => row.multiplier_bps / 10000 + '×', (row) => row.multiplier_bps],
          [heartbeat, seen, (row) => row.last_seen_at ?? ''],
          [
            t('操作', 'Actions'),
            (row) => (
              <div className="adm-node-buttons">
                <button type="button" onClick={() => show(row)}>
                  {t('详情', 'Details')}
                </button>
                {(['mode', 'member', 'rotate'] as const).map((kind) => (
                  <button key={kind} type="button" onClick={() => edit(kind, row)}>
                    {labels[kind]}
                  </button>
                ))}
              </div>
            ),
          ],
        ]}
      />
      {node && (
        <Modal title={detail} close={() => show(undefined)}>
          <div className="adm-node-summary">
            <Radio size={24} aria-hidden="true" />
            <div>
              <strong>{node.name}</strong>
              <span>
                {node.region} · <ID id={node.id} />
              </span>
            </div>
            <State value={node.status} />
          </div>
          <dl className="adm-node-data">
            <div>
              <dt>{heartbeat}</dt>
              <dd>{seen(node)}</dd>
            </div>
            <div>
              <dt>{t('创建时间', 'Created')}</dt>
              <dd>{date(node.created_at)}</dd>
            </div>
            <div>
              <dt>{t('显示时区', 'Time zone')}</dt>
              <dd>{timezone}</dd>
            </div>
            <div>
              <dt>{t('计费倍率', 'Billing multiplier')}</dt>
              <dd>{node.multiplier_bps / 10000}×</dd>
            </div>
            <div>
              <dt>{t('连接地址', 'Endpoint')}</dt>
              <dd>
                <Secret value={node.endpoint} />
              </dd>
            </div>
            <div>
              <dt>{t('协议端点', 'Protocols')}</dt>
              <dd>
                <Protocols node={node} />
              </dd>
            </div>
            <div>
              <dt>{t('节点分组', 'Node groups')}</dt>
              <dd>
                <Membership node={node} names={names} />
              </dd>
            </div>
            <div>
              <dt>{t('标签', 'Tags')}</dt>
              <dd>
                {node.tags.length
                  ? node.tags.map((tag, index) => (
                      <span key={index} className="badge">
                        {tag}
                      </span>
                    ))
                  : '—'}
              </dd>
            </div>
          </dl>
          <div className="adm-node-buttons">
            <button type="button" onClick={() => edit('mode', node)}>
              <Wrench size={16} />
              {labels.mode}
            </button>
            <button type="button" onClick={() => edit('member', node)}>
              <Tags size={16} />
              {labels.member}
            </button>
          </div>
        </Modal>
      )}
    </>
  )
}
