# 前端架构

2026-12-20。前端与 Go 分开构建，同源部署。官网位于 /，用户工作区 /app，收银台 /pay，管理端 /admin，独立路由管理器 /panel/。深链接由 Caddy 回退到前端入口，/api/、/health/、/metrics 与调试路径不参与回退。Vite 开发代理透传 API。

- 通过 npm registry 的 latest、peerDependencies、engines、license 核对，Node 24.24.0 与 pnpm 11.25.0 复用现有环境。[Vite](https://vite.dev/guide/) 8.4.4 与 React 插件 6.3.1， [React](https://react.dev/versions) 和 React DOM 19.3.1。ESLint 10.17.0、typescript-eslint 8.76.0 的 peer 范围要求 TypeScript 低于 6.1，选 6.0.3。Prettier 3.10.3、Playwright 1.66.1。依赖版本以 frontend/pnpm-lock.yaml 为准。
- Vite 静态产物不需要线上 Node 服务。TypeScript strict，页面按工作区动态加载，使用现有 OpenAPI 生成类型。Lucide、qrcode.react、SimpleWebAuthn Browser 和 OpenCC 分别用于图标、本地二维码、Passkey 与繁体转换。使用独立样式变量、React 状态与原生浏览器导航。无需在 Go 内嵌资源。
- 登录可选请求头 X-DTROS-Session，值为 session 或 remember。仅该模式使用 HttpOnly、SameSite=Strict 的分角色刷新 Cookie，浏览器访问令牌保留内存。刷新请求显式使用相同自定义头，并用浏览器锁串行化。其他 API 客户端继续使用原 JSON 令牌。管理端权限由 /admin/me 获取，服务端在每次操作再次检查。Google 回调只在会话中保留临时挑战。
- 站点配置复用 settings 的独立键 site.public，乐观版本检查、content.manage、二次验证和审计。只存可公开的信息，文章和政策按纯文本渲染，下载链接只接受 HTTPS。第三方密钥由部署环境注入。
- 缺少外部能力时明确提示。未配置渠道不会构造成功付款。订阅凭证不放查询字符串，节点回执不代表真实拦截。

## 本地开发

先按 [部署指南](deployment.md) 启动 Go API、Worker 和依赖。切换到 frontend 目录，用 Node 24、pnpm 11.25.0 安装并开发。

```sh
pnpm install --frozen-lockfile --ignore-scripts
pnpm dev
pnpm lint
pnpm exec prettier --check src tests vite.config.ts playwright.config.ts
pnpm test
pnpm build
```

Vite 默认转发到 http://127.0.0.1:8080。其他端口可设 DTROS_PROXY。Compose 工作区使用 Dockerfile.frontend 直接从源码构建，不依赖开发服务器。Caddy 只为 SPA 页面回退 index.html，哈希资源长期缓存，缺失资源与不存在的 API 保持 404。反向代理须禁止缓存或记录带凭据的导入路径。Google 回调地址为 /auth/google/callback，生产凭据只在服务端配置。

## 结构

- src/core.tsx 管理同源请求、自动刷新、错误、语言、主题和时区。src/main.tsx 负责工作区、路由守卫和可见菜单。用户和管理员切换会重建会话边界。公开站点、支付、用户和后台业务分目录组织，内层按页面重置状态。
- src/auth.tsx、settings.tsx 与 devices.tsx 分别处理登录、用户设置与设备授权。登录会话和订阅设备是不同资源。src/member/ImportCenter.tsx 根据订阅 ID 读取详情，与订阅管理页复用 ImportPanel.tsx 的凭证和链接处理。地址和凭证仅留在内存，浏览器保存每份订阅对应的设备标识。src/member/checkout.tsx 从服务端同步订单和退款工单，页面隐藏时暂停自动查询。
- src/admin 中视图复用列表、权限与确认弹窗。/admin/routing 和 /panel/ 共用 web/rules.js 做本地规范化和试算。site 和 publisher 共享公开内容契约。OpenAPI 更新后先在根目录运行 make sdk，提交生成的 api/sdk/schema.d.ts。
- 新增依赖由 pnpm-lock.yaml 和 Docker 构建固定。接口、错误码与鉴权见 [API 文档](api.md)，SQL 和迁移按仓库 Go 协作约定管理。

## 浏览器联调

运行 pnpm exec playwright install chromium，Windows 默认用已安装的 Chrome。DTROS_WEB_URL 指向本机页面入口，默认 5177。每组单独运行，避免共享来源在一分钟内触发限流。测试只在临时数据库与本地收件箱执行。

|文件|前置条件|
|---|---|
|tests/site.spec.ts|公开站点 API 可用，测试价格对比需至少一个公开套餐|
|tests/member.spec.ts|DTROS_MAILPIT 为本机 Mailpit 地址，注册无需审核或强制邀请，已配置可领取的试用套餐及可购付费套餐。测试会建立临时账号、工单、订阅和订单|
|tests/admin.spec.ts|DTROS_E2E_ADMIN_EMAIL、DTROS_E2E_ADMIN_PASSWORD、DTROS_E2E_ADMIN_OTP，为当前隔离环境的一次性管理员登录信息|
|tests/tools.spec.ts|DTROS_MAILPIT 以及 DTROS_E2E_ADMIN_EMAIL、DTROS_E2E_ADMIN_PASSWORD、DTROS_E2E_ADMIN_TOTP（Base32 密钥，测试按时间步自行计算动态码，每步只用一次，约 3 分钟）。管理员需 redeem.manage、users.manage、finance.adjust。测试生成兑换码、调账、补单并代建用户，只能用于隔离环境|
|tests/inbox.spec.ts|临时管理员、Mailpit、DTROS_E2E_TEMPLATE_OTP 作为第二个有效动态码。缺少 ticket.replied 站内信模板时会创建模板，使用临时工单触发两次回复|

例如在 frontend 运行 `DTROS_WEB_URL=http://127.0.0.1:8080 pnpm exec playwright test site.spec.ts`。其他测试按需提供环境变量。不要提交任何登录凭据、二维码或可用订阅地址。测试默认关闭引入敏感数据的跟踪和录像。
