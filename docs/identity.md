# 账户与权限接入

所有路径以 /api/v1 为前缀。接口字段、是否要求 Bearer 和返回类型以 [OpenAPI](../api/openapi.yaml) 为准。示例使用本地 Caddy 默认端口，开发收件箱只在本机开放。

## 浏览器与设备

浏览器登录、刷新和退出可传 X-DTROS-Session，取值 session 或 remember。此时刷新令牌写入限定刷新路径的 HttpOnly、SameSite=Strict Cookie，按用户与管理员分开。HTTPS 站点必须将 DTROS_ORIGIN 设为实际 HTTPS 来源以启用 Secure。刷新请求发空 JSON 对象。访问令牌只放内存，remember 仅延长 Cookie 保存期，仍受服务端会话到期时间约束。其他客户端继续使用原 JSON 模式。

PATCH /devices/{session} 修改本人的有效登录设备名，PATCH /subscriptions/{subscription}/devices/{device} 修改所属订阅下的有效设备名。请求体为 device_label，去掉首尾空格后限 1 至 100 UTF-8 字节，不得包含控制字符。名称不参与授权。

## 注册和登录

```sh
curl -i http://127.0.0.1:8080/api/v1/auth/code \
  -H 'Content-Type: application/json' \
  --data '{"email":"tester@example.test","purpose":"register"}'
```

在 [Mailpit](http://127.0.0.1:8025) 打开对应邮件。以 POST 发送 JSON 至 /auth/register，提供 email、password、code，按需传 invite。密码至少 12 字符，最多 256 UTF-8 字节。验证码保留前导零，10 分钟有效，最多尝试 5 次，同地址同用途只接受最新一条。注册返回 active 或 pending，待审核账户无法登录。

POST /auth/login 提交 email、password、可选 device 和 otp。启用双因素后 otp 传当前动态码或一次性恢复码。登录返回 access_token、refresh_token、session_id 和 expires_at（访问令牌过期 Unix 秒）。所有受保护调用使用 Authorization Bearer 请求头。每个客户端同一时刻只能有一次刷新，禁止并发刷新或重试已使用的刷新凭证。

|操作|请求|
|---|---|
|轮换令牌|POST /auth/refresh，refresh_token 换新令牌对。检测重用注销整个设备会话|
|退出|POST /auth/logout、/auth/logout-all，均无正文|
|登录设备|GET /devices，POST /devices/revoke 提交 session_id。这里管理登录会话，订阅设备另行实现|
|资料与历史|GET /user/profile、PATCH /user/profile 提交 display_name、GET /user/login-history|
|找回密码|POST /auth/code 指定 reset，再 POST /auth/reset 提交 email、code、password。保留已绑定的 MFA。邮箱尚未验证的账户（管理员代建或被管理员改邮箱）在此同时完成验证|
|更改邮箱|先 POST /user/email/code 提交新 email，再 POST /user/email 提交新 email、code 及当前凭证|
|更改密码或注销|POST /user/password 传 new_password，POST /user/close 执行软注销。两者都要求当前凭证。保留历史账户 ID 和邮箱唯一约束|

当前凭证指 password 和已启用时的 otp。更改密码、邮箱、注销、启停双因素、解绑外部身份均撤销全部会话。列表按 UUID 降序，下一页传上一页末条 ID 为 cursor，每页最多 50 条，角色和绑定列表不分页。

## 双因素及恢复

POST /user/totp/begin 获取一次性 challenge 与 otpauth URI。在验证器中录入后，POST /user/totp/enable 提交 challenge、当前 password 和 otp。成功返回 10 个只展示一次的恢复码，请离线保管。每个动态码时间步只接受一次，允许前后各 30 秒的时钟偏差。启用后重新登录应等待下一时间步。POST /user/totp/disable 传当前凭证，可使用未消费恢复码。

## Google 和 Passkey

账户必须先通过本地注册。已登录用户使用 /user/google 或 /user/passkey 绑定，后续使用 /auth/google 或 /auth/passkey 登录。每种流程均为 POST /begin（无正文）再 POST /finish。一次性 challenge 保存 5 分钟，失败后从头发起。绑定时 finish 另传当前凭证，登录时仍需满足用户的 MFA 设置。GET /user/identities 只返回 ID 和提供方。POST /user/identities/unlink 提交 identity_id 和当前凭证。

- Google 配置 DTROS_GOOGLE_CLIENT_ID、DTROS_GOOGLE_SECRET 和 DTROS_GOOGLE_REDIRECT。回调地址为前端接收授权码的已登记地址。客户端仅在本地保存 challenge，打开返回的 url，在回调时将 code、state 和本地 challenge 传回 finish。服务端按 subject 查找已绑定身份，不以邮箱推断所有权。未配置时返回 503。禁止记录授权回调查询串。
- Passkey 默认 RP 为 localhost。浏览器需使用 http://localhost:8080 或显式配置 HTTPS Origin。客户端解析 options.publicKey 为 WebAuthn 创建或请求参数，执行 navigator.credentials.create 或 get。将标准 JSON 凭证作为 credential，连同 challenge 提交。注册要求可发现凭证，登录要求用户验证。

## 管理员初始化

1. 首次启动后，在受信环境生成独立的随机 TOTP 密钥（至少 20 字节，Base32 无填充后至少 32 字符），录入验证器，使用 30 秒、6 位、SHA-1。登录密码须单独生成。密钥不得提交版本库。
2. 在仓库之外准备权限受限的 JSON 文件，字段为 email、password、totp_secret、otp，全部为字符串。otp 填入当前动态码。使用 `docker compose exec -T api /app/admin < "$ADMIN_INPUT"`，ADMIN_INPUT 指向该文件。也可从秘密管理器直接管道输入。不要在命令行参数或终端历史中填写密钥。
3. 首次省略 role_id 会原子创建 owner 并授予全部现有管理权限，成功输出管理员 UUID。后续管理员必须显式附上已有 role_id，重复创建 owner 会回滚。初始化完成后移除临时输入并妥善保管恢复材料。
4. 等待新的动态码，POST /admin/auth/login 提交 email、password、otp。使用 /admin/auth/refresh 和 /admin/auth/logout。管理员令牌与用户令牌不可混用。管理员没有绕过 MFA 的密码登录或邮箱找回入口。

|权限|管理操作|
|---|---|
|users.read|GET /admin/users，可按 status 和 cursor 筛选|
|users.manage|POST /admin/users/status，传 ids 数组、action 及新 otp。approve 只允许 pending 到 active，ban 只允许 active 到 banned，unban 只允许 banned 到 active。每次最多 100 项。任一失败全部回滚|
|roles.manage|GET /admin/roles 列出角色及权限，POST 同路径创建角色，传 name、permissions、otp。POST /admin/roles/assign 传 admin_id、role_id、action（grant 或 revoke）、otp。禁止对本人操作|
|audit.read|GET /admin/audit 返回审计，支持 cursor|

角色管理者可向其他管理员授予高权限，仅应分配给受信人员。权限每次查询数据库。管理员写操作要求新的动态码，成功与审计同事务提交。
