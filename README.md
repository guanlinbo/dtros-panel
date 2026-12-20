# DTROS Panel

Go 模块化单体后端与独立 React 工作区。已实现 Phase 0–10 的本地开发基线，包含 API、独立 River Worker、Goose 迁移器、62 张业务表、复式账本、路由判定内核和本地容器编排。已开放用户认证、设备、管理员权限、套餐目录、试用、订阅管理、钱包、余额与 Mock 渠道支付、退款到钱包、对账、节点管理、访问路由发布与回执、节点心跳、流量结算、优惠券、邀请返佣、可开关的佣金提现、工单与附件、公告、站内信和邮件通知、统计报表与 CSV 导出 API，以及业务指标、告警规则和链路追踪。真实收款渠道和节点程序尚未实现，出口拦截未经实测。

[身份与权限接入](docs/identity.md) · [套餐与订阅](docs/subscriptions.md) · [钱包与支付](docs/billing.md) · [节点与路由](docs/nodes.md) · [优惠券与推广](docs/promotion.md) · [工单、公告与通知](docs/support.md) · [报表与监控](docs/reports.md) · [本地开发收件箱](http://127.0.0.1:8025) · [OpenAPI](api/openapi.yaml)

## 网页入口

启动后打开[官网](http://localhost:8080/)、[用户中心](http://localhost:8080/app)、[管理端](http://localhost:8080/admin/login)或[访问策略](http://localhost:8080/admin/routing)。管理员通过 CLI 初始化，步骤见[身份文档](docs/identity.md)。[导入订阅](http://localhost:8080/app/import)和订阅详情提供 Clash Verge Rev、sing-box 与 Surge 的导入地址，要求管理员明确注册兼容端点，详见[客户端说明](docs/subscriptions.md)。

[官网预览](docs/preview/home.png) · [手机预览](docs/preview/home-mobile.png) · [导入订阅](docs/preview/import-mobile.png) · [消息中心](docs/preview/inbox-mobile.png) · [页面清单](docs/frontend-pages.md) · [架构与开发](docs/frontend-architecture.md) · [API 映射](docs/frontend-api-mapping.md) · [联调进度](docs/frontend-progress.md) · [待办](docs/frontend-todo.md)

## 路由管理网页

[打开离线演示](web/index.html) · [桌面预览](docs/preview/routing.png) · [手机预览](docs/preview/mobile.png) · [界面说明](web/README.md)

直接在浏览器中打开 web/index.html 可试算域名、子域、IP、网段与国家规则。启动开发环境后进入 [管理网页](http://127.0.0.1:8080/panel/)，点击「登录管理端」切换到真实 API。演示数据只保存在当前页面。发布策略需要 routing.manage 权限与动态码。

## 服务器预览

适用于全新、独立的 Linux 预览环境。服务器需有此私有仓库的只读权限、Git、Docker Compose v2、Make 和 OpenSSL。已有 dtros-panel 服务或数据库卷时，请先按[部署指南](docs/deployment.md)备份并确认配置，避免沿用错误的数据库密钥。

在服务器执行以下命令。示例使用已授权的 GitHub SSH 密钥，可选用只读部署密钥。

```sh
git clone git@github.com:guanlinbo/dtros-panel.git
cd dtros-panel
sh scripts/preview.sh
```

在自己的电脑上新开终端，替换 SSH 用户名和服务器地址后执行，访问期间保持连接。

```sh
ssh -N -L 127.0.0.1:8080:127.0.0.1:8080 -L 127.0.0.1:8025:127.0.0.1:8025 user@server
```

打开[首页](http://localhost:8080/)或[注册页](http://localhost:8080/register)，在[测试收件箱](http://localhost:8025/)查看验证码。首位管理员按[管理员初始化](docs/identity.md#管理员初始化)创建，注册的普通用户没有后台权限。默认配置仅用于预览，勿将面板和收件箱端口公开到互联网。

## 快速启动

安装 Docker Engine 与 Compose，进入仓库根目录。在 Linux 或 WSL 中首次执行以下命令，已有 .env 时保留原密码，升级旧环境需额外设置 DTROS_AUTH_KEYS。

```sh
test -f .env || (umask 077 && printf 'POSTGRES_PASSWORD=%s\nDTROS_AUTH_KEYS=%s\nPANEL_PORT=8080\n' "$(openssl rand -hex 24)" "$(openssl rand -hex 32)" > .env)
make up
curl --fail http://127.0.0.1:8080/health/ready
```

Windows 也可将 .env.example 复制为 .env，填入独立的随机数据库密码和 64 位十六进制身份密钥，再执行 [部署指南](docs/deployment.md) 中的 Compose 命令。正常时迁移器退出码为 0，其他六个服务继续运行。停止使用 `docker compose down`，保留数据库卷。

## 阅读与验证

- [当前进度与真实验收结果](docs/progress.md) · [下一步](docs/TODO.md) · [路线图](ROADMAP.md) · [变更](CHANGELOG.md)
- [技术调研](docs/decisions/0001-stack.md) · [架构](docs/architecture.md) · [数据库设计](docs/database.md) · [ER 图](docs/er.md) · [数据字典](docs/dictionary.md)
- [路由策略](docs/routing.md) · [API](docs/api.md) · [安全边界](docs/security.md)
- [开发测试](docs/development.md) · [部署、备份和恢复](docs/deployment.md) · [协作规则](AGENTS.md)

本地验证入口为 `make check race integration lint vuln`，告警规则用 `make alerts`。集成测试默认需要 Docker，测试数据库由测试程序单独创建。

[安全复核、覆盖率与基准记录](docs/phase10.md) · 新增检查入口为 make coverage、make load、make bench 和 node --test web/tests/*.test.js。
