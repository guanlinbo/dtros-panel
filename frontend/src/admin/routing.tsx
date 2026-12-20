import { useState, useEffect } from 'react'
import { Plus, ShieldCheck, RefreshCw } from 'lucide-react'
import { api, date, useData, useUI } from '../core'
import { Field, Head, ID, Load, Modal, Table, usePage } from './kit'
import { type Result, value, uuid } from './tools'
import '../../../web/rules.js'

type Policy = Result<'PoliciesResult'>[number]
type Version = Result<'RoutingVersionsResult'>[number]
type Rule = Version['rules'][number]
type Draft = Pick<Version, 'default_action' | 'rules'>
declare global {
  var DTROSRules: {
    regions: string[]
    canonical: (kind: string, input: string) => string
    probe: (
      draft: Draft,
      domain: string,
      ip: string,
      country: string,
    ) => {
      action: string
      hits: Rule[]
      unknown?: boolean
    }
  }
}
const base = '/admin/routing'
const policies = base + '/policies'
const rules = globalThis.DTROSRules
function Region({ initial = '', optional = false }) {
  const { locale, t } = useUI()
  const names = new Intl.DisplayNames([locale], { type: 'region' })
  return (
    <label className="field">
      {t('国家或地区', 'Country or region')}
      <select name="region" defaultValue={initial} required={!optional}>
        <option value="">{optional ? t('未知', 'Unknown') : t('请选择', 'Select')}</option>
        {rules.regions.map((x) => (
          <option key={x} value={x}>
            {x} · {names.of(x)}
          </option>
        ))}
      </select>
    </label>
  )
}

export function Routing() {
  const { t } = useUI()
  const list = usePage<Policy>(policies, (p) => p.id)
  const [selected, select] = useState<Policy>()
  const [creating, create] = useState(false)
  const [scope, change] = useState('global')
  const scopes = {
    global: t('全局', 'Global'),
    group: t('节点组', 'Node group'),
    node: t('节点', 'Node'),
    plan: t('套餐版本', 'Plan version'),
    subscription: t('订阅', 'Subscription'),
  }
  if (selected)
    return (
      <Editor
        policy={selected}
        back={() => {
          select(undefined)
          list.reload()
        }}
      />
    )
  return (
    <>
      <Head title={t('路由管理', 'Access rules')}>
        <button
          className="primary"
          onClick={() => {
            change('global')
            create(true)
          }}
        >
          <Plus size={16} />
          {t('新建策略', 'Create policy')}
        </button>
      </Head>
      <section className="card stack">
        <h2>{t('访问策略', 'Access policies')}</h2>
        <span className="muted">
          {t(
            '按域名、子域名、IP 网段和国家或地区控制访问。先保存版本，再发布并核对节点回执。',
            'Control access by domain, suffix, IP range or region. Save a version, publish and check node receipts.',
          )}
        </span>
        <Load res={list}>
          {(rows) => (
            <Table
              rows={rows}
              keyOf={(x) => x.id}
              search={(x) => x.name + ' ' + scopes[x.scope]}
              columns={[
                [t('名称', 'Name'), (x) => <strong>{x.name}</strong>, (x) => x.name],
                [t('范围', 'Scope'), (x) => scopes[x.scope]],
                [
                  t('目标', 'Target'),
                  (x) => <ID id={x.group_id ?? x.node_id ?? x.version_id ?? x.subscription_id} />,
                ],
                [t('已发布', 'Published'), (x) => (x.active_revision ? 'v' + x.active_revision : '—')],
                [t('创建时间', 'Created'), (x) => date(x.created_at), (x) => x.created_at],
                [
                  t('操作', 'Action'),
                  (x) => <button onClick={() => select(x)}>{t('管理规则', 'Manage rules')}</button>,
                ],
              ]}
            />
          )}
        </Load>
        {list.nav}
      </section>
      {creating && (
        <Modal
          title={t('新建策略', 'Create policy')}
          close={() => create(false)}
          submit={async (f) => {
            const name = value(f, 'name')
            if (!name || new TextEncoder().encode(name).length > 80)
              throw Error(t('名称须为 1 至 80 字节', 'Enter 1–80 bytes for the name'))
            await api(policies, {
              body: {
                name,
                scope,
                target_id: scope === 'global' ? undefined : value(f, 'target_id'),
                otp: value(f, 'otp'),
              },
            })
            list.reset()
          }}
        >
          <Field name="name" label={t('策略名称', 'Policy name')} maxLength={80} />
          <label className="field">
            {t('作用范围', 'Scope')}
            <select value={scope} onChange={(e) => change(e.target.value)}>
              {Object.entries(scopes).map(([key, name]) => (
                <option key={key} value={key}>
                  {name}
                </option>
              ))}
            </select>
          </label>
          {scope !== 'global' && (
            <Field
              name="target_id"
              label={t('目标 ID', 'Target ID')}
              pattern={uuid}
              placeholder="UUID"
            />
          )}
        </Modal>
      )}
    </>
  )
}

function Editor({ policy, back }: { policy: Policy; back: () => void }) {
  const { t, locale } = useUI()
  const path = policies + '/' + policy.id + '/versions'
  const versions = usePage<Version>(path, (x) => x.id)
  const [active, setActive] = useState(policy.active_revision ?? 0)
  const [id, pick] = useState('')
  const version =
    versions.data?.find((v) => v.id === id) ??
    versions.data?.find((v) => v.revision === active) ??
    versions.data?.[0]
  const receipts = useData<Result<'ReceiptsResult'>>(
    version?.published_at ? base + '/versions/' + version.id + '/receipts' : null,
  )
  const [work, edit] = useState<Draft>()
  const draft: Draft = work ?? version ?? { rules: [], default_action: 'allow' }
  const [modal, open] = useState<'rule' | 'save' | 'publish' | 'probe'>()
  const [prior, setPrior] = useState<Rule>()
  const [kind, setKind] = useState<Rule['kind']>('domain')
  const [result, show] = useState('')
  const close = () => open(undefined)
  const types = {
    domain: t('精确域名', 'Exact domain'),
    suffix: t('域名及子域名', 'Domain and subdomains'),
    network: t('IP 或网段', 'IP or CIDR'),
    country: t('国家或地区', 'Country or region'),
  }
  const act = (v: string) => (v === 'deny' ? t('拒绝', 'Deny') : t('允许', 'Allow'))
  const begin = (r?: Rule) => {
    setPrior(r)
    setKind(r?.kind ?? 'domain')
    open('rule')
  }
  const discard = () => !work || confirm(t('放弃未保存的修改？', 'Discard unsaved changes?'))
  useEffect(() => {
    if (!work) return
    const warn = (e: BeforeUnloadEvent) => {
      e.preventDefault()
      e.returnValue = true
    }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [work])
  return (
    <>
      <Head title={policy.name}>
        <button
          onClick={() => {
            if (discard()) back()
          }}
        >
          {t('返回策略列表', 'All policies')}
        </button>
      </Head>
      <Load res={versions}>
        {(rows) => (
          <>
            <div className="card stack">
              <div className="adm-tools">
                <h2>
                  <ShieldCheck size={17} />{' '}
                  {active
                    ? 'v' + active + ' · ' + t('已发布', 'Published')
                    : t('尚未发布', 'Unpublished')}
                </h2>
                <div className="actions">
                  <button
                    onClick={() => {
                      show('')
                      open('probe')
                    }}
                  >
                    {t('规则试算', 'Test match')}
                  </button>
                  {work && (
                    <button
                      onClick={() => {
                        if (discard()) edit(undefined)
                      }}
                    >
                      {t('放弃修改', 'Discard')}
                    </button>
                  )}
                  {(work || !version) && (
                    <button className="primary" onClick={() => open('save')}>
                      {t('保存草稿', 'Save draft')}
                    </button>
                  )}
                  {!work && version && !version.published_at && version.revision > active && (
                    <button className="primary" onClick={() => open('publish')}>
                      {t('发布版本', 'Publish')}
                    </button>
                  )}
                </div>
              </div>
              <div className="grid two">
                <label className="field">
                  {t('查看版本', 'Version')}
                  <select
                    value={version?.id ?? ''}
                    disabled={!rows.length || !!work}
                    onChange={(e) => pick(e.target.value)}
                  >
                    {!rows.length && <option value="">{t('新草稿', 'New draft')}</option>}
                    {rows.map((v) => (
                      <option value={v.id} key={v.id}>
                        v{v.revision} · {v.published_at ? t('已发布', 'Published') : t('草稿', 'Draft')}{' '}
                        · {date(v.created_at)}
                      </option>
                    ))}
                  </select>
                </label>
                <label className="field">
                  {t('未命中时', 'Default action')}
                  <select
                    value={draft.default_action}
                    onChange={(e) =>
                      edit({
                        rules: draft.rules,
                        default_action: e.target.value === 'deny' ? 'deny' : 'allow',
                      })
                    }
                  >
                    <option value="allow">{act('allow')}</option>
                    <option value="deny">{act('deny')}</option>
                  </select>
                </label>
              </div>
              {!work && versions.nav}
              <span className="muted">
                {t(
                  '优先级数字越小越先匹配。更改会保存为新版本，发布后节点才能拉取。',
                  'Lower priorities match first. Changes create a new version. Nodes can fetch it after publication.',
                )}
              </span>
            </div>
            <div className="card stack">
              <div className="adm-tools">
                <h2>
                  {t('规则', 'Rules')} · {draft.rules.length} {work && t('（未保存）', '(unsaved)')}
                </h2>
                <button disabled={draft.rules.length >= 1000} onClick={() => begin()}>
                  <Plus size={16} />
                  {t('添加规则', 'Add rule')}
                </button>
              </div>
              <Table
                rows={draft.rules}
                keyOf={(x) => String(x.priority)}
                search={(x) => x.target + ' ' + types[x.kind]}
                columns={[
                  [t('优先级', 'Priority'), (x) => x.priority, (x) => x.priority],
                  [t('目标类型', 'Type'), (x) => types[x.kind]],
                  [t('目标', 'Target'), (x) => <b>{x.target}</b>, (x) => x.target],
                  [
                    t('动作', 'Action'),
                    (x) => (
                      <span className={'badge ' + (x.action === 'deny' ? 'warn' : 'success')}>
                        {act(x.action)}
                      </span>
                    ),
                  ],
                  [
                    t('操作', 'Actions'),
                    (x) => (
                      <div className="actions">
                        <button onClick={() => begin(x)}>{t('编辑', 'Edit')}</button>
                        <button
                          onClick={() => {
                            if (confirm(t('移除规则', 'Remove rule') + ' · ' + x.target + '?'))
                              edit({ ...draft, rules: draft.rules.filter((r) => r !== x) })
                          }}
                        >
                          {t('移除', 'Remove')}
                        </button>
                      </div>
                    ),
                  ],
                ]}
              />
            </div>
            {version?.published_at && !work && (
              <div className="card stack">
                <div className="adm-tools">
                  <h2>
                    {t('节点回执', 'Node receipts')} · v{version.revision}
                  </h2>
                  <button onClick={receipts.reload}>
                    <RefreshCw size={14} />
                    {t('刷新', 'Refresh')}
                  </button>
                </div>
                <Load res={receipts}>
                  {(data) => (
                    <Table
                      rows={data}
                      keyOf={(r) => r.node_id}
                      columns={[
                        [t('节点', 'Node'), (x) => <ID id={x.node_id} />],
                        [
                          t('回执状态', 'State'),
                          (x) =>
                            x.state === 'applied'
                              ? t('已应用', 'Applied')
                              : x.state === 'removed'
                                ? t('已移除', 'Removed')
                                : t('失败', 'Failed'),
                        ],
                        [t('错误码', 'Error code'), (x) => x.error_code || '—'],
                        [t('时间', 'Time'), (x) => date(x.created_at)],
                      ]}
                    />
                  )}
                </Load>
              </div>
            )}
          </>
        )}
      </Load>
      {modal === 'rule' && (
        <Modal
          title={prior ? t('编辑规则', 'Edit rule') : t('添加规则', 'Add rule')}
          otp={false}
          close={close}
          action={t('应用修改', 'Apply changes')}
          submit={async (f) => {
            const priority = Number(value(f, 'priority'))
            if (draft.rules.some((r) => r !== prior && r.priority === priority))
              throw Error(t('优先级已被使用', 'Priority already in use'))
            let target: string
            try {
              target = rules.canonical(kind, value(f, kind === 'country' ? 'region' : 'target'))
            } catch (e) {
              throw locale === 'en' ? Error('Invalid target for this rule type') : e
            }
            const next: Rule = {
              target,
              priority,
              kind,
              action: value(f, 'action') === 'allow' ? 'allow' : 'deny',
            }
            edit({
              ...draft,
              rules: [...draft.rules.filter((x) => x !== prior), next].sort(
                (a, b) => a.priority - b.priority,
              ),
            })
          }}
        >
          <label className="field">
            {t('目标类型', 'Type')}
            <select name="kind" value={kind} onChange={(e) => setKind(e.target.value as Rule['kind'])}>
              {Object.entries(types).map(([k, v]) => (
                <option key={k} value={k}>
                  {v}
                </option>
              ))}
            </select>
          </label>
          {kind === 'country' ? (
            <Region initial={prior?.kind === kind ? prior.target : ''} />
          ) : (
            <Field
              key={kind}
              name="target"
              label={types[kind]}
              placeholder={kind === 'network' ? '192.0.2.0/24' : 'example.org'}
              defaultValue={prior?.kind === kind ? prior.target : ''}
            />
          )}
          <label className="field">
            {t('动作', 'Action')}
            <select name="action" defaultValue={prior?.action ?? 'deny'}>
              <option value="deny">{act('deny')}</option>
              <option value="allow">{act('allow')}</option>
            </select>
          </label>
          <Field
            name="priority"
            type="number"
            min={0}
            max={Number.MAX_SAFE_INTEGER}
            defaultValue={prior?.priority ?? (draft.rules.at(-1)?.priority ?? 0) + 10}
            label={t('优先级', 'Priority')}
          />
        </Modal>
      )}
      {modal === 'save' && (
        <Modal
          title={t('保存草稿', 'Save draft')}
          close={close}
          submit={async (f) => {
            const data = await api<Result<'DraftResult'>>(path, {
              body: {
                otp: value(f, 'otp'),
                default_action: draft.default_action,
                rules: draft.rules.map(({ target, ...r }) => ({ ...r, value: target })),
              },
            })
            edit(undefined)
            pick(data.version_id)
            versions.reset()
          }}
        >
          {policy.name} · {draft.rules.length} {t('条规则', 'rules')} · {t('默认', 'Default')}{' '}
          {act(draft.default_action)}
        </Modal>
      )}
      {modal === 'publish' && version && (
        <Modal
          title={t('发布版本', 'Publish version')}
          danger
          close={close}
          submit={async (f) => {
            const data = await api<Result<'PublishedRoutingResult'>>(
              base + '/versions/' + version.id + '/publish',
              { body: { otp: value(f, 'otp') } },
            )
            setActive(data.revision)
            versions.reload()
          }}
        >
          <strong>
            {policy.name} · v{version.revision} · {t('默认', 'Default')} {act(version.default_action)}
          </strong>
          {t(
            '发布会切换生效版本，请核对节点回执和实际出口。',
            'Publication changes the active version. Check node receipts and actual traffic.',
          )}
        </Modal>
      )}
      {modal === 'probe' && (
        <Modal title={t('规则试算', 'Test match')} close={close}>
          <p>
            {t(
              '仅匹配本页规则。请自行填写解析结果和地区，不发起网络请求。',
              'Only this policy is tested. Enter the resolved address and region manually. No network request is made.',
            )}
          </p>
          <Field label={t('域名', 'Domain')} name="host" required={false} />
          <Field label="IP" name="ip" placeholder="192.0.2.1" />
          <Region optional />
          <button
            type="button"
            onClick={(e) => {
              const form = e.currentTarget.form!
              if (!form.reportValidity()) return
              const f = new FormData(form)
              try {
                const r = rules.probe(draft, value(f, 'host'), value(f, 'ip'), value(f, 'region'))
                show(
                  act(r.action) +
                    ' · ' +
                    (r.unknown
                      ? t('地区未知', 'Unknown region')
                      : r.hits.length
                        ? t('命中优先级 ', 'Priorities ') + r.hits.map((x) => x.priority).join(', ')
                        : t('默认动作', 'Default action')),
                )
              } catch {
                show(t('请检查域名与 IP', 'Check the domain and IP address'))
              }
            }}
          >
            {t('开始试算', 'Evaluate')}
          </button>
          <output>{result}</output>
        </Modal>
      )}
    </>
  )
}
