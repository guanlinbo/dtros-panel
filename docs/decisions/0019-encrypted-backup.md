# 0019 加密备份与附件联合恢复

状态：已采纳

## 背景

scripts/backup.sh 只导出数据库，生成明文自定义格式文件，附件卷不在其中，加密与异地保存交给运营者手工处理。备份含邮箱、登录历史、提现收款密文、账本与工单附件，明文备份一旦外泄，或被复制到异地存储，损失与数据库本身外泄相同。此前的恢复演练也只核对数据库，没有确认附件文件与 attachments 记录对得上。

## 决定

### 加密格式与密钥

- 使用 [age](https://age-encryption.org) 格式，依赖 filippo.io/age v1.4.0（BSD-3-Clause，要求 Go 1.25 及以上，本仓库 Go 1.27.5）。不自行设计加密格式，异地可用官方 age CLI 解密（已用 v1.4.0 实测）。
- 只接受后量子混合接收者（age1pq1…，ML-KEM-768 + X25519）：备份长期保存，需要防范“先截获、后解密”。传统 X25519 接收者（age1…）一律拒绝。
- 公私钥分离：服务器只保存公钥（DTROS_BACKUP_RECIPIENTS，可列多个，空格或逗号分隔，例如运营者与离线托管各一把），私钥由运营者离线保存，不放在服务器或 .env 中。服务器被攻破时，已有的备份仍无法解密。
- 新命令 `cmd/seal`（逻辑在 `internal/platform/seal`）在面板镜像内提供 keygen、recipient、encrypt、decrypt。keygen 只把私钥写到标准输出，公钥写在注释行；encrypt 的接收者从 -r 或 DTROS_BACKUP_RECIPIENTS 读取。

### 备份（scripts/backup-encrypted.sh 输出目录）

- 每次备份在输出目录下新建 `YYYYMMDDTHHMMSSZ` 子目录，内容为：
  - `db.dump.age`：pg_dump 自定义格式；
  - `attachments.tar.age`：附件目录的 tar；
  - `manifest`：生成时间、迁移版本、两个密文文件的大小与 SHA-256。不含任何业务数据。
- 明文不落盘：pg_dump 与 api 容器内的 tar 经管道交给一次性容器中的 seal（`--network none`、只读根文件系统、去掉全部能力、以调用者 UID 运行），由它写出密文。脚本使用 bash 的 pipefail，管道中任一步失败即整体失败。
- 先导出数据库，再打包附件。附件只在数据库事务失败时删除，不会删除已提交记录引用的文件，因此附件包总是覆盖导出数据库中引用的全部文件，可能多出孤立文件，但不会缺少。
- 先写入 `.partial-*` 临时目录，全部成功后再改名；失败时删除临时目录。成功后按 DTROS_BACKUP_KEEP（默认 14）删除最旧的备份目录，只删除名称符合时间戳格式的子目录。
- 异地复制不内置：备份目录内全是密文，由运营者用 rsync、rclone 或对象存储工具同步，定时任务示例见部署文档。

### 恢复（scripts/restore-encrypted.sh 备份目录 新库名 私钥文件）

- 先按 manifest 核对两个密文文件的 SHA-256，不一致即停止。age 本身带认证，截断或篡改也会解密失败。
- 数据库：建新库，把解密流直接交给 pg_restore（--no-owner --no-acl --single-transaction），再执行 roles.sql。私钥文件以只读方式挂进一次性容器，不进入命令行参数与环境变量。
- 附件：解压到新卷 `<项目>_attachments_<新库名>`（卷已存在则拒绝），目录属主与权限与镜像一致（65532，0700）。
- 联合核对：恢复库的每条 attachments 记录都必须在新卷中有同名文件且大小等于 size_bytes。缺失或大小不符时脚本失败，孤立文件只计数。随后运行 verify-restore.sh。
- 切换到恢复数据仍是人工步骤，不由脚本完成。

## 后果

- 镜像新增 /app/seal，go.mod 新增 filippo.io/age v1.4.0 与 filippo.io/hpke v0.4.0，均为 BSD-3-Clause。age 声明的其他依赖（edwards25519、nistec）不在本仓库的构建图中，未下载；golang.org/x/crypto 沿用现有 v0.62.0。
- 私钥丢失则全部加密备份不可恢复，部署文档要求至少两份离线副本，并定期做恢复演练。
- 旧的 scripts/backup.sh 保留，用于开发与已有流程，产生明文文件，仅限本机临时使用。
- 未覆盖：备份前的 WAL 归档与时间点恢复、增量备份、自动上传、备份成功与否的监控告警、密钥轮换后对旧备份的重新加密。
