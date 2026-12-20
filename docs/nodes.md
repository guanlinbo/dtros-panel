# 节点、访问路由与流量接入

Phase 6 交付面板侧的节点管理、节点协议、路由发布与流量结算。仓库不含节点程序，以下协议供节点实现对接。设计依据见 [决策 0006](decisions/0006-nodes.md)。

## 管理端

所有写操作需要 nodes.manage 或 routing.manage 权限，请求体带 otp 字段，在同一事务内写审计。owner 角色由迁移 013 授予这两项权限。

|操作|路径|说明|
|---|---|---|
|登记节点|POST /admin/nodes|region 为 ISO 3166-1 alpha-2，multiplier_bps 0 至 1000000。返回节点 ID 与 token，令牌只展示一次|
|节点列表|GET /admin/nodes|含状态、最后心跳、倍率和所属节点组|
|维护与倍率|PATCH /admin/nodes/{node}|maintenance 为真时状态置为 maintenance，解除后回到 offline 等待心跳|
|轮换凭证|POST /admin/nodes/{node}/credential|撤销该节点全部旧令牌|
|节点组成员|POST /admin/node-groups/{group}/members|action 为 add 或 remove，重复加入幂等，移除不存在的成员返回 404|
|路由策略|GET、POST /admin/routing/policies|scope 为 global、group、node、plan、subscription。global 不带 target_id，其余必须带。plan 的目标是套餐版本 ID|
|草稿版本|POST /admin/routing/policies/{policy}/versions|default_action 加规则列表，返回 version_id 与递增 revision|
|版本列表|GET /admin/routing/policies/{policy}/versions|含规范化规则和发布摘要|
|发布|POST /admin/routing/versions/{version}/publish|冻结版本并切换生效修订，返回摘要。已发布或低于当前生效修订的版本返回 409|
|回执|GET /admin/routing/versions/{version}/receipts|每个节点对该版本的最新回执|

规则字段为 priority、action、kind、value。value 规范化规则：

- domain、suffix：可填主机或 URL，只取主机，IDNA 转 ASCII、小写、去尾点。通配符、用户信息、端口和 IP 字面量返回 400。
- network：单地址扩展为 /32 或 /128，网段按掩码规范化，拒绝 IPv4 映射 IPv6 地址和带区域的地址。
- country：只接受 249 个正式分配的 alpha-2 代码，大写。EU、UK、XX 等返回 400。

同一版本内优先级不得重复，任一规则无效时整个草稿拒绝。回滚即用旧规则建新草稿再发布，修订号和摘要都会变化。

## 节点协议

节点请求头为 `Authorization: Node <token>`。用户与管理员令牌在节点接口返回 401，节点令牌也不能访问其他接口。每个节点每分钟 300 次，来源 IP 仍受全局限制。

|操作|路径|说明|
|---|---|---|
|心跳|POST /node/heartbeat|load_bps 0 至 10000，connections 非负。刷新在线状态并写样本。2 分钟无心跳由 Worker 置为 offline|
|用户列表|GET /node/users|当前应放行的订阅：subscription_id、credential、device_limit、rate_bps（字符串）。维护中返回空列表|
|路由快照|GET /node/routing|与本节点相关的生效策略，每条为 payload 字符串与 digest|
|回执|POST /node/routing/receipts|version_id、state、digest、error_code|
|流量|POST /node/traffic|最多 200 条累计计数，逐条返回结果|

用户列表只包含账户正常、订阅 active 且在有效期内、持有有效订阅密钥、当期流量未用尽，并且套餐版本节点组包含本节点的订阅。credential 与订阅拉取 JSON 中的 credential 相同，订阅密钥轮换或撤销后改变。节点应定期全量拉取并替换本地用户表。超额、到期、暂停的订阅在下一次拉取时消失，断连期间节点继续使用旧列表，因此执行延迟取决于拉取周期。

路由快照的 payload 是规范 JSON，字段顺序固定，SHA-256 十六进制等于 digest。节点应先校验摘要，再原子替换本地规则，然后提交回执：

- applied：digest 必须等于发布摘要，否则 409。
- failed：必须带 error_code，最长 64 个可打印字符。
- removed：策略不再适用于本节点时提交。

面板对快照重算摘要，与发布记录不一致时拒绝下发并返回 500。回执只表示节点声明已应用规则。面板无法据此证明出口已拦截，实际拦截须在节点上实测。

流量上报每条包含 subscription_id、epoch、sequence、measured_at、upload_total、download_total，后两者为该世代内累计字节的十进制字符串。节点启动或计数器清零时生成新的 epoch UUID，序号从 0 开始。结果状态：

|状态|含义|
|---|---|
|settled|已结算|
|buffered|前面有缺口，补报后自动结算|
|duplicate|同一序号同一数值的重报|
|anomaly|计数回退，或无法找到所属周期，不计费|
|rejected|reason 为 invalid（字段或时间超出当前前 31 天至后 5 分钟）、not_served（本节点不服务该订阅）、conflict（同序号不同数值）|

增量计入 measured_at 所在的流量周期，计费字节为上下行增量之和乘节点倍率基点后向下取整。用户可用 GET /subscriptions/{subscription}/usage 查看小时汇总。

## 尚未完成

- 没有节点程序，也没有在真实出口验证拦截效果。GeoIP 由节点在本地匹配，面板只校验国家代码，数据源和授权待节点实现时确定。
- 解绑时节点自行检测策略不再下发并提交 removed，面板不主动推送。
- 订阅拉取仍只有 json 和 text 两种格式，客户端专用格式待定。日、月汇总、归档和用量预警未实现。
