# DTROS Panel 协作约定

新会话先读本文件、[进度](docs/progress.md)、[待办](docs/TODO.md)，对照 ROADMAP.md 继续最近未完成的验收项。Go 后端与 frontend/ 独立构建，web/ 保留独立路由管理页。前端任务先查 docs/frontend-progress.md 和 docs/frontend-todo.md，按 docs/frontend-pages.md 验收。前端只使用同源 API，演示模式不得写入真实环境。以中文写文档与复杂业务注释，英文标识符。参考同类产品的行为，独立实现。

- 身份功能变更先读 docs/identity.md 与 docs/security.md，保留用户和管理员的令牌隔离，测试凭证重用和并发。
- 新依赖先核对官方稳定版、Go 版本和许可证。保持显式注入，业务服务不依赖 HTTP。按领域添加有实现的目录。不得使用全局可变业务状态。
- 设计先行。数据库变更先更新 ER、数据字典与决策，再添加可逆 Goose 迁移。已交付迁移只追加。用 sqlc 生成 pgx v5 查询，生成物入库，不手改。
- 金额为最小单位整数，比例用基点，流量用 Byte。流水只追加。核心写入、幂等键和入队共用数据库事务。密钥、凭证、原始回调和个人信息不得进入日志或版本库。
- 路由策略须有目标类型、作用范围、版本及节点回执。没有节点实测之前不得宣称已拦截。
- 按阶段独立验证。运行 make check、make integration、make race、make lint、make vuln，记录命令、环境、实际结果与未运行原因。涉及容器时检查 Compose。禁止虚构覆盖率、性能或外部集成。
- 每阶段同步 README、ROADMAP、CHANGELOG、docs/progress.md、docs/TODO.md、相关设计和 docs/decisions/。遇到缺失工具时优先使用隔离环境，禁止对已有业务库运行破坏性测试。

- 验证阶段补跑 make coverage、make load 和 node --test web/tests/*.test.js。变更路由判定时运行 make bench，核对界面试算与 Go 侧匹配逻辑。新迁移同步更新 scripts/verify-restore.sh 的目标版本。
