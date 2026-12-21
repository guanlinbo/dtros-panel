# 数据库设计

本版 69 张逻辑业务表，Goose 版本 22。[全量 ER 图](er.md) · [字段、类型、索引及约束](dictionary.md) · [路由](routing.md)。数据库使用 UTF-8、UTC。业务 ID 用 PostgreSQL 19 uuidv7()，ID 可排序但不作授权凭证。Goose 版本表和 River 内部表由各自库定义，River 的迁移入口纳入 Goose 第 1 版及会话锁，内部由 River 分步管理事务。中断后重试 up 会读取已应用版本。迁移只在专用空库或已确认版本的库执行。

## 权益与时间

套餐目录可修改销售状态和库存。按 (plan_id, revision) 插入新版本，月数用 1、3、6、12、24、36，自定义天数和试用独立。已有订阅只读指定版本，节点组映射随版本追加，数据库禁止向已提交版本追加。续费和换档锁订阅并追加历史。时间采用左闭右开区间，now 等于截止值立即失效，不能等待 Worker。pending 可进入 active 或 revoked，active 可暂停、到期或撤销，paused 可恢复、到期或撤销，expired 重新开通需已结算订单，revoked 为终态。禁止绕过服务层写状态。

## 交易

在同一事务按固定顺序锁用户、支付、订单、套餐、被扣减的用户科目（按 ID 排序）和订阅，系统科目不加锁。账本按币种分离，正负分录对应转入转出。凭证和分录必须同事务插入。第 9 版在分录插入后也延迟检查平衡，防止事务中途提前校验后再次追加不平分录。凭证创建时强制记录当前事务号，提交时检查至少两条、和为零，禁止追加到已提交凭证、删除、修改或清空。余额按科目 SUM(amount) 聚合，消费前持有科目行锁后再查余额。金额加总用 NUMERIC 中间量，写回前检查 BIGINT 溢出。退款用新凭证。应用角色不得持有 DDL、TRUNCATE 或禁用触发器权限。Down 是开发空库操作，财务表非空时拒绝回退。

订单从 pending 到 paying、paid、fulfilling、completed，未完成支付可取消或过期，完成后可经 refunding 到 refunded。失败转 failed 后核对外部状态，补单需二次验证、权限及审计。数据库约束负责状态集合、唯一成功支付和履约。金额匹配、状态边和余额校验由 Phase 5 服务实现，见 [决策 0005](decisions/0005-billing.md)：余额支付由 pending 直达 paid、completed；外部支付经 paying，到账后先入钱包再在保存点内履约，失败转 failed 且资金留在钱包；退款由 completed 直接到 refunded。

## 流量和历史

traffic_reports 独立于时间分区保证全局去重。节点重启换 epoch，每世代从零起报，按序号连续处理，乱序先暂存，缺口补报，累计值回退且未换世代报异常。节点须在周期边界采样，缺失边界样本时挂起核对，不能凭到达时间拆账。锁订阅与周期再提交增量，周期禁止交叠由服务串行校验。按区间累计倍率分子再取整，避免反复小包舍入。按订阅、节点和 UTC 桶汇总，用户通过订阅汇聚。周期重置开新行，保留旧账。

node_endpoints（019）保存节点自报的对外协议端点，每节点每协议一行，只含客户端所需公开参数；节点每次上报在一个事务内整体替换本节点的行。证书由公共 CA 签发，不存指纹，私钥不入库。

traffic_usage 按 measured_at 范围分区，初始建立当月、下月及兜底区。提前建区，若兜底区已有目标月份数据，需在维护事务锁父表、迁出对应范围后再挂载。归档先校验对象存储副本和汇总，再分离旧区。去重记录保留期必须覆盖可重放窗口。报表收入按结算时间、币种和退款分列，CSV 使用相同过滤器与游标。

## 版本演进

先扩字段和索引，滚动切换读写，再回填、检查和收紧约束。大表并发索引需单独非事务迁移。上线前备份与演练恢复。跨版本优先回滚应用，禁止在业务库为撤销发布执行整库 down。活动路由版本由 (id, active_revision) 复合引用 routing_versions(policy_id, revision)，已发布快照冻结。

Phase 10 无数据库变更。版本 16 的恢复演练使用 [只读检查](../scripts/verify-restore.sh)，目标版本随新迁移更新。参见 [部署与恢复指南](deployment.md)。

版本 17 为 devices 增加非空 device_label。默认空串兼容已有行，长度最多 100 字节。会话名称沿用 sessions.device_label。回滚删除订阅设备别名，保留原有设备指纹与撤销记录。

版本 18 允许退款工单附带订单引用。对未关闭记录建立部分唯一索引，冲突由业务接口返回 409。旧应用插入不带关联的工单仍然有效。Down 仅用于开发演练，删除工单与订单之间的关联。

版本 20 新增 renewal_attempts，记录余额自动续费的每次尝试，部分唯一索引保证每个到期周期至多续费一次，并预置两个站内信模板（[决策 0015](decisions/0015-auto-renew.md)）。版本 21 新增 balance_adjustments、manual_payments 与停用的 manual 收款渠道，调账和人工补单都经不可变账本入账（[决策 0016](decisions/0016-admin-tools.md)）。版本 22 新增 redeem_batches、redeem_codes、不可变的 redemptions，以及 plan_versions.reset_price（[决策 0017](decisions/0017-redeem-codes.md)）。三者都是只增表或可空列，旧应用可继续运行。021 的 Down 在已有人工收款记录时会被外键阻止，只适用于开发空库。

角色与授权见 [database/roles.sql](../database/roles.sql) 与[决策 0014](decisions/0014-database-roles.md)：对象归 dtros_owner，迁移以 dtros_migrate 登录后切换为属主，API 与 Worker 以 dtros_api、dtros_worker 登录，只有表的增删改查、序列与函数执行权限。连接一律 TLS 1.3 并以 verify-full 校验，各角色有连接上限，见[决策 0018](decisions/0018-database-isolation.md)。
