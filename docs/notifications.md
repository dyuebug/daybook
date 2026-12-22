# 通知渠道

群聊的所有成员都可能看到通知。为保护隐私，请使用专用群或自己的邮箱，避免在标题中包含药名、体重等敏感信息。Webhook 地址本身包含凭据，不能用于截图、日志或公开示例。

## 发送测试消息

在运行日序的电脑打开「设置 → 通知渠道」，保存配置后点击该渠道旁的「发送测试消息」。每次点击只联系所选渠道，群聊成员能看到消息。测试使用固定文案「日序测试消息」，保留机器人所需的关键词，不包含个人记录。配对设备不能发送测试消息。

- 发送期间锁定当前渠道的操作。单次投递限时 15 秒，超时后请先检查接收端，再决定是否重试。程序不会自动重发测试消息。
- 「已受理」表示机器人平台或邮件服务器已接受请求。请到对应的群聊、私聊或收件箱核对，邮件还可以查看垃圾邮件文件夹。
- 回执和测试时间仅保留在当前页面会话。刷新页面、重新配置或断开连接会清除测试结果。渠道名称下方的「最近提醒」单独反映正式提醒状态，测试不会改变它。

## QQ 机器人

在 [QQ 开放平台](https://q.qq.com/) 创建或选择机器人，确保它能接收群聊或私聊事件、有主动发送权限，且接收方允许主动消息。将机器人加入目标群，或将它添加为好友。当前可配置一个接收目标。群成员能看到绑定码和测试消息，也能看到后续的待办、习惯和倒数日标题。用药只发送时间与类别。

### 用绑定码连接

1. 在电脑端打开「设置 → 通知渠道 → QQ 机器人 → 配置」，填写 AppID 和 AppSecret，选择 QQ 群或 QQ 私聊。不要填写旧版 Bot Token、QQ 密码或 Webhook 地址。
2. 点击「开始绑定」。日序从本机临时连接 [QQ 事件网关](https://bot.q.qq.com/wiki/develop/api-v2/dev-prepare/interface-framework/event-emit.html)，无需另开公网端口或部署接收服务。连接就绪后会显示 8 位绑定码。
3. 在 2 分钟内，群聊请 @机器人 后发送绑定码，私聊直接发送绑定码。保留开头的零，不要加其他文字。只在目标聊天发送，保持绑定窗口打开。
4. 匹配后日序会尝试主动发送一条「日序测试消息」。平台返回消息 ID 后，页面会自动填入 OpenID 并显示「确认收到并保存」。请到目标聊天核对，确认收到后再点击保存。

匹配、停止绑定、关闭窗口或超时都会结束本次连接。日序不保存聊天内容，确认保存前会保留原渠道配置。停止绑定无法撤回已经发出的测试消息。若测试失败，请先检查接收端、主动消息权限和网络。若网关不可用或机器人已经由其他服务接收事件，可手动填写 OpenID。

### 手动填写 OpenID

群聊使用同一机器人收到的 [GROUP_AT_MESSAGE_CREATE 事件](https://bot.q.qq.com/wiki/develop/api-v2/autogen/event/group_at_message_create.html) 中的 `d.group_openid`，私聊使用 [C2C_MESSAGE_CREATE 事件](https://bot.q.qq.com/wiki/develop/api-v2/autogen/event/c2c_message_create.html) 中的 `d.author.user_openid`。请勿填写群号、QQ 号或发送者的群成员标识。手动保存仅检查格式，保存后可在渠道旁发送测试消息。重新配置时需完整填写，断开渠道会删除已保存的 QQ 配置。

程序按[官方鉴权说明](https://bot.q.qq.com/wiki/develop/api-v2/dev-prepare/interface-framework/api-use.html)获取临时令牌，只在内存复用。定时提醒通过[群聊](https://bot.q.qq.com/wiki/develop/api-v2/autogen/api/v2_groups_group_openid_messages.post.html)或[单聊](https://bot.q.qq.com/wiki/develop/api-v2/autogen/api/v2_users_user_openid_messages.post.html)主动发送纯文本。收到消息 ID 才记为发送成功。若状态显示失败，请检查凭据、机器人所属应用、接收关系、权限及[平台频率限制](https://bot.q.qq.com/wiki/develop/api-v2/server-inter/message/overview.html)。

## Webhook 群机器人

从目标群的机器人设置中复制完整的 HTTPS Webhook。下表中的占位符需要替换为平台实际生成的值。若组织不允许创建或使用该类机器人，请先联系管理员确认可用性。

| 渠道 | 地址格式 | 额外配置 |
| --- | --- | --- |
| [企业微信](https://developer.work.weixin.qq.com/document/path/91770) | `https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=KEY` | 地址已带 key |
| [飞书](https://open.feishu.cn/document/client-docs/bot-v3/add-custom-bot) | `https://open.feishu.cn/open-apis/bot/v2/hook/ID` | 如启用签名校验，填写签名密钥 |
| [钉钉](https://open.dingtalk.com/document/dingstart/customize-robot-security-settings) | `https://oapi.dingtalk.com/robot/send?access_token=TOKEN` | 如启用加签，填写完整密钥，保留 SEC 前缀 |

仅支持上述群自定义 Webhook。企业应用机器人、飞书国际版和中转代理地址不在当前适配范围内。钉钉接入以所在组织已有可用的自定义机器人地址为前提。

如平台要求关键词，请填入已配置的关键词，程序会将它放在文本开头。若启用 IP 白名单，请将运行服务机器的公网出口 IP 加到允许列表。签名依赖正确的系统时钟，飞书使用 Unix 秒，钉钉使用 Unix 毫秒。

文本按 UTF-8 编码，超出 2048 字节时保留开头并追加省略号。遇到失败请先核对机器人状态、关键词、签名、出口 IP 和平台频率限制。平台可能在 HTTP 200 响应中返回业务错误，适配器会检查业务状态码。

## 邮箱

填写 SMTP 主机名、端口、用户名、密码或专用授权码，以及一个发件地址和一个收件地址。发件地址需由邮箱服务商授权使用。当前使用 [Go net/smtp](https://pkg.go.dev/net/smtp) 的 AUTH PLAIN 认证，要求服务商允许此方式。只支持 OAuth 的邮箱不适用。

- 465 端口建立连接时直接启用 TLS。
- 587 端口先执行 STARTTLS，再验证身份。服务器拒绝加密或证书无法验证时停止发送。

## 验证范围

单次发送最多 15 秒，调用方可设置更短期限。邮件服务器或机器人接口接受请求后，仍可能受邮件过滤、平台策略或网络延迟影响。请勿将此功能作为唯一的重要提醒手段。

`go test ./...` 使用模拟 HTTP 响应、本地 TLS WebSocket 网关及本地 SMTP 会话，覆盖 QQ 绑定、心跳和断线、测试消息、权限、签名、UTF-8、业务错误、取消和两种邮件 TLS 流程。测试不调用生产接口，也不验证实际账号权限和群聊送达。
