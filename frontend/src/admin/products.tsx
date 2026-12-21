import { useState } from 'react'
import { useUI, api, money, bytes, rate } from '../core'
import { usePage, useAccess, Field, Toggle, Table, Load, Modal, ID, Secret, Head } from './kit'
import { type Result, units, numberValue, value, label, separated, uuidOK } from './tools'
import { NodeTable } from './NodeDetail'
type Plan = Result<'CatalogResult'>[number]
type Version = Result<'VersionsResult'>[number]
type Node = Result<'AdminNodesResult'>[number]
type Group = Result<'GroupsResult'>[number]

function PlanEditor({
  item,
  copy,
  close,
  reload,
}: {
  item?: Plan
  copy: boolean
  close: () => void
  reload: () => void
}) {
  const { t } = useUI()
  const [period, choose] = useState<string>(item?.period ?? 'month')
  const trial = period === 'trial',
    noTime = ['unlimited', 'pack'].includes(period)
  const groups = usePage<Group>(period === 'pack' ? null : '/admin/node-groups', (r) => r.id)
  const [ids, setIDs] = useState((item?.group_ids ?? []).join(','))
  const chosen = separated(ids)
  const submit = async (f: FormData) => {
    const body = {
      ...(item && !copy ? { plan_id: item.plan_id, expected_revision: item.revision } : {}),
      name: value(f, 'name'),
      description: value(f, 'description'),
      period,
      period_count: noTime ? 0 : numberValue(f, 'period_count'),
      price: trial ? '0' : units(f, 'price', true),
      currency: value(f, 'currency').toUpperCase(),
      quota_bytes: units(f, 'quota_bytes', true),
      device_limit: numberValue(f, 'device_limit'),
      rate_bps: units(f, 'rate_bps'),
      tier: numberValue(f, 'tier'),
      renewable: f.has('renewable'),
      upgradable: f.has('upgradable'),
      reset_rule: noTime ? 'none' : value(f, 'reset_rule'),
      // 留空表示不允许用户手动重置当期流量；0 为免费。
      reset_price: noTime || !value(f, 'reset_price') ? undefined : units(f, 'reset_price'),
      group_ids: period === 'pack' ? [] : chosen,
      otp: value(f, 'otp'),
    }
    if (body.group_ids.length > 500 || !body.group_ids.every(uuidOK))
      throw Error(t('最多 500 个有效节点组 ID', 'Enter up to 500 valid group IDs'))
    if (
      !body.name ||
      new TextEncoder().encode(body.name).length > 160 ||
      new TextEncoder().encode(body.description).length > 4096
    )
      throw Error(
        t('名称最长 160 字节，描述最长 4096 字节', 'Name up to 160 bytes, description up to 4096 bytes'),
      )
    await api('/admin/plans', { body })
    reload()
  }
  return (
    <Modal
      close={close}
      danger={!!item && !copy}
      title={item && !copy ? t('发布套餐新版本', 'Publish new version') : t('新增套餐', 'Create plan')}
      submit={submit}
    >
      <p className="muted">
        {item && !copy
          ? t(
              '发布后新订单采用此版本，历史订阅保持原权益。',
              'New orders use this version. Existing subscriptions retain prior terms.',
            )
          : t(
              '新套餐默认不上架。发布后请设置库存和销售状态。',
              'New plans are private until listed. Configure stock after publishing.',
            )}
      </p>
      <Field name="name" label={t('名称', 'Name')} maxLength={160} defaultValue={item?.name} />
      <label>
        {t('描述', 'Description')}
        <textarea name="description" maxLength={4096} defaultValue={item?.description} />
      </label>
      <div className="grid two">
        <label>
          {t('周期单位', 'Period')}
          <select value={period} onChange={(e) => choose(e.target.value)}>
            {['month', 'day', 'trial', 'unlimited', 'pack'].map((v) => (
              <option key={v} value={v}>
                {label(t, v)}
              </option>
            ))}
          </select>
        </label>
        {!noTime && (
          <Field
            name="period_count"
            type="number"
            min={1}
            max={period === 'month' ? 120 : 3650}
            label={trial ? t('试用天数', 'Trial days') : t('周期数量', 'Periods')}
            defaultValue={item?.period_count || 1}
          />
        )}
        {!trial && (
          <Field
            name="price"
            inputMode="numeric"
            pattern="[0-9]{1,19}"
            label={t('售价（最小单位）', 'Price in minor units')}
            defaultValue={item?.price}
          />
        )}
        <Field
          name="currency"
          pattern="[A-Za-z]{3}"
          maxLength={3}
          label={t('币种', 'Currency')}
          defaultValue={item?.currency ?? 'USD'}
        />
        <Field
          name="quota_bytes"
          inputMode="numeric"
          pattern="[0-9]{1,19}"
          label={t('流量额度（字节）', 'Quota in bytes')}
          defaultValue={item?.quota_bytes}
        />
        <Field
          name="rate_bps"
          inputMode="numeric"
          pattern="[0-9]{1,19}"
          label={t('速率 bps（0 不限）', 'Rate bps · 0 unlimited')}
          defaultValue={item?.rate_bps ?? '0'}
        />
        <Field
          name="device_limit"
          type="number"
          min="1"
          max="2147483647"
          label={t('设备上限', 'Device limit')}
          defaultValue={item?.device_limit ?? 1}
        />
        <Field
          name="tier"
          type="number"
          min="0"
          max="2147483647"
          label={t('套餐等级', 'Tier')}
          defaultValue={item?.tier ?? 0}
        />
        {!noTime && (
          <label>
            {t('流量重置', 'Traffic reset')}
            <select name="reset_rule" defaultValue={item?.reset_rule}>
              <option value="none">{t('不重置', 'None')}</option>
              <option value="calendar_month">{t('每月 1 日', 'Calendar month')}</option>
              <option value="anniversary">{t('每月开通日', 'Monthly anniversary')}</option>
            </select>
          </label>
        )}
        {!noTime && (
          <Field
            name="reset_price"
            required={false}
            inputMode="numeric"
            pattern="[0-9]{1,19}"
            label={t(
              '用户手动重置价格（最小单位，留空不允许）',
              'Manual reset price · minor units, blank disables',
            )}
            defaultValue={item?.reset_price ?? ''}
          />
        )}
      </div>
      <div className="row">
        {!trial && !noTime && (
          <Toggle name="renewable" checked={item?.renewable}>
            {t('允许续费', 'Renewable')}
          </Toggle>
        )}
        {period !== 'pack' && (
          <Toggle name="upgradable" checked={item?.upgradable}>
            {t('允许升级', 'Upgradable')}
          </Toggle>
        )}
      </div>
      {period !== 'pack' && (
        <>
          <label>
            {t('节点组 ID（逗号分隔）', 'Node group IDs · comma separated')}
            <textarea value={ids} onChange={(e) => setIDs(e.target.value)} />
          </label>
          {groups.data && (
            <div className="actions">
              {groups.data.map((r) => (
                <label key={r.id} className="adm-check">
                  <input
                    type="checkbox"
                    checked={chosen.includes(r.id)}
                    onChange={(e) =>
                      setIDs(
                        (e.target.checked ? [...chosen, r.id] : chosen.filter((x) => x !== r.id)).join(
                          ',',
                        ),
                      )
                    }
                  />
                  {r.name}
                </label>
              ))}
            </div>
          )}
          {groups.nav}
        </>
      )}
    </Modal>
  )
}

function Versions({ plan, close }: { plan: Plan; close: () => void }) {
  const { t } = useUI()
  const versions = usePage<Version>('/admin/plans/' + plan.plan_id + '/versions', (r) => r.version_id)
  return (
    <Modal title={t('版本历史', 'Version history')} close={close}>
      <Load res={versions}>
        {(rows) =>
          rows.map((r) => (
            <section className="card stack" key={r.version_id}>
              <h2>
                {r.name} · v{r.revision}
              </h2>
              <ID id={r.version_id} />
              <span>
                {money(r.price, r.currency)} · {bytes(r.quota_bytes)} · {rate(r.rate_bps)} ·{' '}
                {r.device_limit} {t('台设备', 'devices')}
              </span>
              <span>{r.description}</span>
              <span>
                {t('节点组', 'Node groups')}{' '}
                {r.group_ids.map((id) => (
                  <ID key={id} id={id} />
                ))}
              </span>
            </section>
          ))
        }
      </Load>
      {versions.nav}
    </Modal>
  )
}
function Groups({ res }: { res: ReturnType<typeof usePage<Group>> }) {
  const { t } = useUI()
  const [open, set] = useState(false)
  return (
    <section className="card stack">
      <div className="adm-tools">
        <h2>{t('节点分组', 'Node groups')}</h2>
        <button onClick={() => set(true)}>{t('创建分组', 'Create group')}</button>
      </div>
      <Load res={res}>
        {(rows) => (
          <Table
            rows={rows}
            keyOf={(r) => r.id}
            search={(r) => r.name + ' ' + r.id}
            columns={[
              [t('名称', 'Name'), (r) => r.name, (r) => r.name],
              ['ID', (r) => <ID id={r.id} />],
            ]}
          />
        )}
      </Load>
      {res.nav}
      {open && (
        <Modal
          close={() => set(false)}
          title={t('创建节点分组', 'Create node group')}
          submit={async (f) => {
            await api('/admin/node-groups', { body: { name: value(f, 'name'), otp: value(f, 'otp') } })
            res.reset()
          }}
        >
          <Field label={t('名称', 'Name')} name="name" maxLength={160} />
        </Modal>
      )}
    </section>
  )
}

export function Plans() {
  const { t } = useUI()
  const res = usePage<Plan>('/admin/plans', (r) => r.plan_id)
  const groups = usePage<Group>('/admin/node-groups', (r) => r.id)
  const [modal, show] = useState<{
    kind: 'create' | 'copy' | 'edit' | 'sale' | 'versions'
    item?: Plan
  }>()
  const close = () => show(undefined)
  const item = modal?.item
  return (
    <>
      <Head title={t('套餐管理', 'Plans')}>
        <button className="primary" onClick={() => show({ kind: 'create' })}>
          {t('新增套餐', 'New plan')}
        </button>
      </Head>
      <section className="card">
        <Load res={res}>
          {(rows) => (
            <Table
              rows={rows}
              keyOf={(r) => r.plan_id}
              search={(r) => r.name + ' ' + r.plan_id + ' ' + r.currency}
              columns={[
                [
                  t('套餐', 'Plan'),
                  (r) => (
                    <div>
                      <b>{r.name}</b> · v{r.revision}
                      <br />
                      <ID id={r.plan_id} />
                    </div>
                  ),
                  (r) => r.name,
                ],
                [
                  t('价格', 'Price'),
                  (r) => (
                    <>
                      {money(r.price, r.currency)}
                      <br />
                      {r.period_count || ''} {label(t, r.period)}
                    </>
                  ),
                  (r) => BigInt(r.price),
                ],
                [
                  t('额度与限速', 'Quota & speed'),
                  (r) => (
                    <>
                      {bytes(r.quota_bytes)}
                      <br />
                      {rate(r.rate_bps)}
                    </>
                  ),
                  (r) => BigInt(r.quota_bytes),
                ],
                [
                  t('上架与库存', 'Availability'),
                  (r) => (
                    <>
                      {r.public ? t('已上架', 'Listed') : t('已下架', 'Private')} · {r.stock ?? '∞'}
                    </>
                  ),
                ],
                [t('权重', 'Weight'), (r) => r.sort_weight, (r) => r.sort_weight],
                [
                  t('操作', 'Actions'),
                  (r) => (
                    <div className="actions">
                      <button onClick={() => show({ kind: 'edit', item: r })}>
                        {t('编辑', 'Edit')}
                      </button>
                      <button onClick={() => show({ kind: 'copy', item: r })}>
                        {t('复制', 'Clone')}
                      </button>
                      <button onClick={() => show({ kind: 'sale', item: r })}>
                        {t('销售设置', 'Listing')}
                      </button>
                      <button onClick={() => show({ kind: 'versions', item: r })}>
                        {t('版本', 'History')}
                      </button>
                    </div>
                  ),
                ],
              ]}
            />
          )}
        </Load>
        {res.nav}
      </section>
      <Groups res={groups} />
      {modal && ['edit', 'create', 'copy'].includes(modal.kind) && (
        <PlanEditor close={close} copy={modal.kind === 'copy'} item={item} reload={res.reset} />
      )}
      {item && modal?.kind === 'versions' && <Versions plan={item} close={close} />}
      {item && modal?.kind === 'sale' && (
        <Modal
          danger
          title={item.name + ' · ' + t('销售设置', 'Listing')}
          close={close}
          submit={async (f) => {
            await api('/admin/plans/' + item.plan_id, {
              method: 'PATCH',
              body: {
                public: f.has('public'),
                sort_weight: numberValue(f, 'weight'),
                stock: value(f, 'stock') ? numberValue(f, 'stock') : null,
                otp: value(f, 'otp'),
              },
            })
            res.reset()
          }}
        >
          <Toggle name="public" checked={item.public}>
            {t('公开销售', 'Public listing')}
          </Toggle>
          <Field
            label={t('库存（留空不限）', 'Stock · blank for unlimited')}
            type="number"
            name="stock"
            min={0}
            max={2147483647}
            required={false}
            defaultValue={item.stock ?? ''}
          />
          <Field
            label={t('排序权重', 'Weight')}
            type="number"
            min={-2147483648}
            max={2147483647}
            name="weight"
            defaultValue={item.sort_weight}
          />
        </Modal>
      )}
    </>
  )
}

export function Nodes() {
  const { t } = useUI()
  const res = usePage<Node>('/admin/nodes', (r) => r.id)
  const [target, set] = useState<{ kind: 'rotate' | 'member' | 'mode' | 'new'; node?: Node }>()
  const [token, store] = useState<Result<'NodeCreatedResult'>>()
  const [host, setHost] = useState('')
  const [sni, setSNI] = useState('')
  const domain = /^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$/
  const hostValid = domain.test(host)
  const sniValid = sni === '' || sni === 'auto' || domain.test(sni)
  const command =
    token?.install_command && hostValid && sniValid
      ? `${token.install_command} --host '${host}'` + (sni ? ` --sni '${sni}'` : '')
      : ''
  const plans = useAccess('plans.manage'),
    routing = useAccess('routing.manage')
  const groups = usePage<Group>(plans ? '/admin/node-groups' : null, (r) => r.id)
  const n = target?.node
  const name = {
    rotate: t('轮换凭证', 'Rotate token'),
    member: t('调整分组', 'Group membership'),
    mode: t('维护设置', 'Maintenance'),
    new: t('新增节点', 'New node'),
  }
  async function submit(f: FormData) {
    const otp = value(f, 'otp'),
      path = '/admin/nodes/' + n?.id
    switch (target?.kind) {
      case 'new': {
        const tags = separated(value(f, 'tags'))
        if (tags.length > 20 || tags.some((x) => x.length > 32))
          throw Error(t('最多 20 个标签，每个最长 32 字节', 'Up to 20 tags of 32 bytes each'))
        store(
          await api<Result<'NodeCreatedResult'>>('/admin/nodes', {
            body: {
              name: value(f, 'name'),
              region: value(f, 'region').toUpperCase(),
              endpoint: value(f, 'endpoint'),
              tags,
              multiplier_bps: numberValue(f, 'multiplier_bps'),
              otp,
            },
          }),
        )
        break
      }
      case 'mode':
        await api(path, {
          method: 'PATCH',
          body: {
            maintenance: f.has('maintenance'),
            multiplier_bps: numberValue(f, 'multiplier_bps'),
            otp,
          },
        })
        break
      case 'rotate':
        store(await api<Result<'NodeCreatedResult'>>(path + '/credential', { body: { otp } }))
        break
      case 'member':
        await api('/admin/node-groups/' + value(f, 'group') + '/members', {
          body: { node_id: n?.id, action: value(f, 'action'), otp },
        })
        break
    }
    res.reset()
  }
  return (
    <>
      <Head title={t('节点管理', 'Nodes')}>
        {routing && <a href="/admin/routing">{t('访问路由', 'Access policies')}</a>}
        <button type="button" disabled={res.loading} onClick={res.reload}>
          {t('刷新节点', 'Refresh nodes', '重新整理節點')}
        </button>
        <button className="primary" onClick={() => set({ kind: 'new' })}>
          {name.new}
        </button>
      </Head>
      <section className="card">
        <Load res={res}>
          {(rows) => (
            <NodeTable
              rows={rows}
              groups={groups.data ?? []}
              labels={name}
              open={(kind, node) => set({ kind, node })}
            />
          )}
        </Load>
        {res.nav}
      </section>
      {plans && <Groups res={groups} />}
      {target && (
        <Modal
          title={name[target.kind] + ' · ' + (n?.name ?? '')}
          close={() => set(undefined)}
          danger={!!n}
          submit={submit}
        >
          {target.kind === 'new' && (
            <>
              <Field name="name" label={t('节点名称', 'Node name')} maxLength={64} />
              <Field
                name="region"
                label={t('地区代码', 'Region code')}
                pattern="[A-Za-z]{2}"
                maxLength={2}
                placeholder="JP"
              />
              <Field
                name="endpoint"
                label={t('连接地址', 'Endpoint')}
                maxLength={255}
                placeholder="trojan://host.example:443"
              />
              <Field
                name="tags"
                label={t('标签（逗号分隔）', 'Tags · comma separated')}
                required={false}
              />
            </>
          )}
          {target.kind === 'mode' && (
            <Toggle name="maintenance" checked={n?.status === 'maintenance'}>
              {t('维护模式', 'Maintenance mode')}
            </Toggle>
          )}
          {['new', 'mode'].includes(target.kind) && (
            <Field
              type="number"
              name="multiplier_bps"
              label={t('计费倍率（10000 = 1×）', 'Billing multiplier · 10000 = 1×')}
              min="0"
              max="1000000"
              defaultValue={n?.multiplier_bps ?? 10000}
            />
          )}
          {target.kind === 'rotate' && (
            <p>
              {t(
                '旧凭证立即失效，新凭证只显示一次。',
                'Old tokens are revoked immediately. The new token is shown once.',
              )}
            </p>
          )}
          {target.kind === 'member' && (
            <>
              <Field
                name="group"
                pattern="[0-9A-Fa-f]{8}(-[0-9A-Fa-f]{4}){3}-[0-9A-Fa-f]{12}"
                label={t('节点组 ID', 'Group ID')}
              />
              <label>
                {t('操作', 'Action')}
                <select name="action">
                  <option value="add">{t('加入', 'Add')}</option>
                  <option value="remove">{t('移除', 'Remove')}</option>
                </select>
              </label>
            </>
          )}
        </Modal>
      )}
      {token && (
        <Modal
          title={t('请立即保存节点凭证', 'Save the node credential now')}
          close={() => store(undefined)}
        >
          <ID id={token.id} />
          <Secret value={token.token} />
          {token.install_command && (
            <>
              <p>
                {t(
                  "先把节点域名解析到 VPS 并放行 TCP 80/443 与 UDP 443，再复制命令以 root 执行。安装会自动申请 Let's Encrypt 证书（禁止自签名），默认开启 VLESS+REALITY、Hysteria2 与 AnyTLS，浏览器打开该域名看到正常网站。安装时会换发令牌，命令中的令牌随即失效。",
                  "Point the node domain at the VPS and open TCP 80/443 and UDP 443, then run the command as root. Installing obtains a Let's Encrypt certificate (no self-signed certificates), enables VLESS+REALITY, Hysteria2 and AnyTLS, and serves a normal website on the domain. Installing renews the token, so the one in this command stops working.",
                )}
              </p>
              <Field
                label={t('节点域名', 'Node domain')}
                value={host}
                placeholder="hk1.example.com"
                onChange={(e) => setHost(e.target.value.trim().toLowerCase())}
              />
              <Field
                label={t(
                  'REALITY 伪装站点（选填，留空使用节点自有网站，auto 为自动选择外部网站）',
                  'REALITY camouflage site (optional; empty uses the node’s own website, auto picks an external site)',
                )}
                required={false}
                value={sni}
                placeholder="www.example.com"
                onChange={(e) => setSNI(e.target.value.trim().toLowerCase())}
              />
              {command && <Secret value={command} />}
              <button
                type="button"
                disabled={!command}
                onClick={() =>
                  navigator.clipboard
                    .writeText(command)
                    .catch(() => window.prompt(t('复制', 'Copy'), command))
                }
              >
                {t('复制安装命令', 'Copy install command')}
              </button>
            </>
          )}
          <button
            type="button"
            onClick={() =>
              navigator.clipboard
                .writeText(token.token)
                .then(() => store(undefined))
                .catch(() => window.prompt(t('复制', 'Copy'), token.token))
            }
          >
            {t('复制并关闭', 'Copy and close')}
          </button>
        </Modal>
      )}
    </>
  )
}
