# 0003 身份与会话

用户和管理员分开登录，以不同 JWT audience 和数据库主体列隔离。访问令牌 10 分钟，每次授权检查数据库会话和账户状态。刷新凭证为 32 随机字节，库内仅留 SHA-256。会话绝对有效期 30 天，管理员 8 小时。轮换事务锁住会话，发现已消费凭证须提交撤销，再向外返回失败。[RFC 9700](https://www.rfc-editor.org/rfc/rfc9700.html) 描述了轮换及重用风险。

密码采用 [Argon2id](https://pkg.go.dev/golang.org/x/crypto/argon2)，内存 64 MiB、3 轮、单线程，并发最多两次。签名和加密按用途派生独立密钥。TOTP 密钥和待发送邮件用随机 nonce 的 AES-GCM 封装。刷新令牌、恢复码及验证码不进日志。邮箱验证码由 River 同事务排队。用 PostgreSQL 原子计数器执行 IP 和目标双限流，缓存故障不改变放行条件。

注册可要求邀请码或人工审核。密码找回不解除二次验证。绑定新认证方式需要已登录和密码复核。Google 采用[授权码流程](https://developers.google.com/identity/openid-connect/openid-connect)、PKCE 和 nonce，按外部 subject 登录，禁止仅凭同邮箱自动合并。Passkey 校验 RP、Origin 和用户验证。所有登录方式复用本地账户锁与状态检查。管理员强制 TOTP，敏感操作复核新时间步并在同一事务写审计。

依赖核对基于官方发布和 Go 模块标签。Go 1.27.5 满足 [jwt v5.4.0](https://github.com/golang-jwt/jwt/releases/tag/v5.4.0)、[otp v1.5.0](https://github.com/pquerna/otp/releases/tag/v1.5.0)、[webauthn v0.18.2](https://github.com/go-webauthn/webauthn/releases/tag/v0.18.2)、[oidc v3.22.0](https://github.com/coreos/go-oidc/releases/tag/v3.22.0)、oauth2 v0.38.0、[go-mail v0.8.2](https://github.com/wneessen/go-mail/releases/tag/v0.8.2) 的工具链要求。
