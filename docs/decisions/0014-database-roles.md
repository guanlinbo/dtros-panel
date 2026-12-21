# 0014 数据库角色拆分

此前开发 Compose 的迁移器、API 与 Worker 都以集群引导超级用户 dtros 连接。任何进程被攻破都能改表结构、禁用只追加流水的触发器、TRUNCATE 或读写迁移记录。

## 决定

- 角色与授权写在 [database/roles.sql](../../database/roles.sql)，由超级用户执行，可重复运行。它不是 Goose 迁移：角色是集群级对象，迁移只描述库内结构。
  - dtros_owner（NOLOGIN）拥有 public 模式及其中全部表、序列、函数与类型。
  - dtros_migrate（LOGIN）是 dtros_owner 成员，登录即 SET ROLE 为属主（ALTER ROLE … SET role），Goose 与 River 迁移新建的对象因此直接归属主。
  - dtros_app（NOLOGIN）是运行权限组：全部表的 SELECT/INSERT/UPDATE/DELETE、序列 USAGE/SELECT/UPDATE、函数 EXECUTE。属主今后新建的对象经 ALTER DEFAULT PRIVILEGES 自动授予。
  - dtros_api、dtros_worker（LOGIN）各自加入 dtros_app，权限相同。分开登录是为了单独轮换口令、限制连接数与审计；需要更细分时再拆权限组。
  - 所有角色 NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS。
- 库与模式：REVOKE ALL ON DATABASE … FROM PUBLIC 后只给三个登录角色 CONNECT（因此无人可建临时表）；public 模式归属主，PUBLIC 无 CREATE；函数默认不对 PUBLIC 开放 EXECUTE。
- 运行角色不是对象属主，因此不能 ALTER/DROP、禁用触发器或 TRUNCATE；SET session_replication_role 需要超级用户，也无法绕过触发器。只追加流水仍由触发器拦截。
- 分区预建 ensure_traffic_partitions 保持 SECURITY DEFINER，属主是 dtros_owner，Worker 经它建分区，新分区归属主并按默认权限授予运行角色。
- goose_db_version 对运行角色只读。该表在首次迁移时才出现，所以部署顺序为“角色脚本 → 迁移 → 再执行角色脚本”。开发 Compose 用 roles 与 grants 两个一次性服务实现，API 与 Worker 依赖 grants 完成。
- 已有部署（对象归旧超级用户）执行脚本时，脚本把 public 中非扩展对象的属主逐个改为 dtros_owner（改表属主连带其索引与所属序列）。不用 REASSIGN OWNED：引导超级用户拥有系统对象，无法整体转移。
- 口令不进入脚本与版本库。scripts/db-roles.sh 从环境变量经 psql \getenv 读入（不出现在命令行参数），设置前关闭本会话语句日志，避免 ALTER ROLE … PASSWORD 写入服务器日志；口令至少 16 位。
- 恢复演练使用 pg_restore --no-owner --no-acl，再执行角色脚本重建属主与授权，目标集群没有 dtros_* 角色时也能恢复。

## 后果

- 开发 .env 新增 DTROS_DB_MIGRATE_PASSWORD、DTROS_DB_API_PASSWORD、DTROS_DB_WORKER_PASSWORD，未设置时 Compose 拒绝启动。超级用户口令只供 roles 服务、备份与恢复使用。
- 集成测试的业务夹具以 dtros_migrate 迁移、以 dtros_api 运行 API 与 Worker，任何需要额外权限的业务路径都会在测试中失败。使用外部 DTROS_TEST_DATABASE_URL 时不创建集群级角色，退回超级用户连接。
- 未覆盖：生产数据库的网络隔离、TLS 连接（sslmode）、连接数上限（ALTER ROLE … CONNECTION LIMIT）、口令轮换流程与审计日志采集。
