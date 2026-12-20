# 工单、公告与通知接入

Phase 8 交付工单与附件、公告、通知模板、站内信和邮件投递。设计依据见 [决策 0008](decisions/0008-support.md)。

## 工单

|操作|路径|说明|
|---|---|---|
|新建|POST /tickets|category（≤32 字符）、subject（≤120 字符，单行）、priority（low、normal、high）、body（≤10000 字符）。返回工单 ID 和首条消息 ID。每人最多 10 个未关闭工单|
|列表|GET /tickets|本人工单，cursor 分页|
|详情|GET /tickets/{ticket}|工单与公开消息，客服消息只标记 from_staff，不暴露客服账号|
|追问|POST /tickets/{ticket}/messages|body。工单回到 open，关闭后返回 409|
|关闭|POST /tickets/{ticket}/close|已关闭返回 409|
|客服队列|GET /admin/tickets?state=&assignee=|需要 support.manage|
|客服详情|GET /admin/tickets/{ticket}|含内部备注和客服 ID|
|客服回复|POST /admin/tickets/{ticket}/messages|body、internal。公开回复把工单置为 waiting 并触发 ticket.replied 通知，内部备注不改变状态、不通知|
|分派|POST /admin/tickets/{ticket}/assign|assignee_id 须持有 support.manage，为空表示取消|
|客服关闭|POST /admin/tickets/{ticket}/close||

客服的回复、分派和关闭不需要动态码，但每次都会核对会话与权限并写审计。

## 附件

上传：POST /tickets/{ticket}/messages/{message}/attachments?filename=名称，客服使用 /admin/tickets/... 前缀。请求体为文件原始字节，Content-Type 不参与判断。规则：

- 只能给自己发出、30 分钟内的消息追加，每条最多 3 个，工单关闭后不能上传。
- 最大 5 MiB，超出返回 413。按内容识别 PNG、JPEG、GIF、WebP、PDF 和 UTF-8 纯文本，以 < 开头的标记文本和其他类型返回 400。
- 文件名只保留字母、数字、点、连字符和下划线，其他字符替换为下划线。

下载：GET /tickets/{ticket}/attachments/{attachment}。响应为附件下载，带 X-Content-Type-Options: nosniff 和沙箱 CSP。用户不能读取内部备注的附件，他人工单返回 404。服务端未配置 DTROS_ATTACHMENT_DIR 时上传与下载返回 503。

## 公告

管理端需要 content.manage 和动态码。POST /admin/announcements 新建草稿（title、body、pinned），POST /admin/announcements/{announcement}/publish 发布，可带 expires_at（须晚于当前时间），POST .../withdraw 撤回。公开接口 GET /announcements 无需登录，只返回发布中且未到期的公告，置顶优先，最多 50 条。

## 通知

模板：PUT /admin/notification-templates 提交 event、locale、channel、subject、body、otp，按 (event, locale, channel) 覆盖。channel 目前只接受 inbox 与 email，email 必须有主题。模板使用 Go text/template 语法，引用载荷字段如 `{{.subject}}`，缺少字段时渲染失败。当前只使用 zh-CN 模板。

已接入事件：

|事件|触发|载荷|
|---|---|---|
|ticket.replied|客服公开回复|ticket_id、subject|

没有对应模板的事件不产生通知。站内信 GET /notifications 返回未读数与最近 50 条，POST /notifications/{notification}/read 标记已读。邮件由 Worker 每 10 秒投递，失败按 1、2、4、8 分钟退避，第 5 次失败后标记 failed，账户非 active 时直接失败。管理端 GET /admin/notifications?state=failed 查看投递记录和最后的错误码。投递为至少一次：邮件已发出但记录提交失败时会重发。

## 尚未完成

- 用户语言偏好、更多业务事件、Telegram 与 Webhook 渠道。
- 孤立附件清理、对象存储实现、附件病毒扫描。
- 工单满意度、模板化快捷回复、按分派人的 SLA 统计。
