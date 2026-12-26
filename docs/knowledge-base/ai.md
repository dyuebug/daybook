# 知识库 AI 模型设置与调用

## 开始使用

在运行日序服务的电脑打开 **知识库 → AI 设置**（`#knowledge/ai`）。入口仅对本机开放。配对端即使持有有效配对码也无法读取、修改或调用模型。

1. 选择「添加模型」，填写服务名称、类型、API Base URL 和模型名称。也可以选择「复制助手配置」。复制操作只读助手已保存的服务，后续的修改、密钥轮换与启停分别管理。
2. OpenAI 兼容服务填写包括版本前缀的基础地址，例如 `https://example.invalid/v1`，后端追加 `/chat/completions`。Ollama 可填 `http://127.0.0.1:11434`，后端追加 `/api/chat`。需自行提供可用服务，日序不会下载或启动模型。
3. 保存后首个模型成为默认模型，AI 仍关闭。点击「启用」，确认模型和目标地址，再点「测试连接」。测试固定只发一条用户消息 `OK`，最多申请 8 个输出 Token，附带模型参数和已配置的认证信息。启用、保存、刷新页面均不会调用模型。
4. 测试使用当前配置的流模式，页面在结束时一次显示纯文本结果和可用的用量信息。可以取消测试或离开页面。取消会停止本地读取并取消上游 HTTP 请求，已发送的数据无法撤回，上游可能仍会计费。
5. 可切换默认模型，或编辑、删除单条配置。删除默认配置会关闭 AI，剩余第一项成为待启用的默认模型。关闭知识库 AI 不会关闭独立的日序助手。

## 数据边界

- 只允许 HTTPS 或本机回环 HTTP。地址不得包含用户信息、查询参数或片段，不跟随重定向。服务名称、地址和模型名会展示，切勿写入密钥。
- 回环地址表示直接连接本机服务，本机服务仍可能转发数据。模型名称含 `cloud`（忽略大小写）也按远程处理。测试远程服务每次都要先确认发送范围。自建调用端也须在用户确认本次输入及目标后才传 `confirmRemote`。
- 浏览器把新密钥提交给日序后端，不直接访问模型。配置响应仅含 `apiKeySet`。同地址同协议下留空保留，勾选清除后移除。更换地址或协议须显式清除或重新输入。复制旧助手配置时只复制 OpenAI 兼容服务的密钥。修改助手自身的地址或协议也不会沿用旧密钥。
- 复用 SQLite 的 `prefs`，键为 `knowledge.ai.v1`，不需要迁移。沿用 `credentials`，Windows 使用当前账户的 DPAPI。**非 Windows 构建的配置为明文 JSON**，应限制数据目录访问并启用磁盘加密。Markdown 导出和知识库逻辑备份均不包含该配置。整项目数据库快照包含凭据，须按敏感数据保管。
- 接口只使用调用者显式传入的文本，不读取文档、笔记、聊天记录或附件，不保存提示词和输出，不记录上游错误正文。禁止将返回文本直接作为 HTML 执行。此阶段没有文档辅助、知识问答或向量检索。

## HTTP 接口

以下路径相对于 `/api/knowledge/ai/`，使用项目同源请求及 `X-Daybook: 1`，POST 使用 JSON。读取后按原样带回 `X-KB-Instance` 响应头，尤其是在线恢复过的实例。每次写设置和调用均使用最新的配置 `revision`，与文档版本相互独立。

| 方法及路径 | 输入 | 成功响应 |
| --- | --- | --- |
| GET `settings` | 无 | `enabled`、`revision`、`defaultId`、`models` 和可复制的 `assistant` 或 null |
| POST `settings` | `revision` 和下表动作 | 写入后完整脱敏设置 |
| POST `test` | `revision`，可选 `id` 和 `confirmRemote` | JSON 文本和可选用量 |
| POST `generate` | 同测试，另需 `prompt`，可选布尔值 `stream` 覆盖本次流模式 | 普通 JSON 或 SSE |

| action | 其他输入及效果 |
| --- | --- |
| `save` | `model` 为完整配置，新增省略 ID，修改指定原 ID，密钥规则见上 |
| `import` | 复制助手已保存的服务到独立的新配置 |
| `enable` | `enabled` 为布尔值，至少有一个模型才可启用 |
| `default` / `delete` | 指定配置 `id` |

首次保存示例，需将模型名换为本机已有模型。

```json
{
  "revision": 0,
  "action": "save",
  "model": {
    "name": "本机模型",
    "provider": "ollama",
    "baseUrl": "http://127.0.0.1:11434",
    "model": "example",
    "maxTokens": 1024,
    "contextLimit": 8192,
    "temperature": 0.7,
    "timeoutSeconds": 90,
    "stream": true
  }
}
```

首次保存成功后，向 `settings` 提交 `{"revision":1,"action":"enable","enabled":true}`。若返回版本 2，本机测试可向 `test` 提交 `{"revision":2}`。调用时省略 ID 会使用默认模型。普通生成请求示例如下。

```json
{"revision":2,"prompt":"用一句话解释缓存","stream":false}
```

普通结果示例为 `{"text":"…","usage":{"promptTokens":8,"completionTokens":12,"totalTokens":20}}`。使用 `stream:true` 时，客户端以 POST 请求读取 SSE，每个事件以空行分隔。用请求上下文或浏览器 AbortController 取消。只有收到 `done` 才能将结果视为完整。

```text
event: delta
data: {"text":"缓存"}

event: done
data: {"usage":null}

```

- 若已发出部分文本再失败，最终事件为 `error`，数据含 `code` 和 `error`，不再发送 `done`。在首段前失败则返回 HTTP 错误及 JSON。不要自动重试可能计费的调用。
- 配置写入在事务内校验版本，冲突返回 409 `AI_SETTINGS_CHANGED`。请刷新并核对目标后再次操作。成功写入会取消本机服务内正在进行的知识库 AI 请求。模型调用期间不持有 SQLite 连接。
- 关闭或缺少远程确认返回 403。参数或上下文错误返回 400。上游认证失败为 502 `MODEL_AUTH`，限流为 429，超时为 504，取消为 499，网络、上游错误和不完整响应一般为 502。客户端主动断开时可能收不到错误响应。

## 参数和兼容性

最多保存 32 个模型。名称 1–60 字符，模型标识遵循助手规则，最多 120 个 ASCII 字符。协议为 `openai` 或 `ollama`。可选 `apiKey` 最长 2048 字节，`clearApiKey:true` 表示清除。输出 1–65536 Token，上下文 64–1048576，Temperature 为 0–2，超时为整个生成请求的 1–300 秒。

输入按 UTF-8 字节数保守估算，加 16 个包装预留和最大输出后不能超过上下文。超限拒绝，不自动截断。此估算不能替代模型分词器。JSON 请求体另受项目 128 KiB 限制，模型响应最多读取 16 MiB，生成文本限 1 MiB。

共享调用入口在 `backend/internal/modelapi/provider.go`，协议实现位于 `openai.go` 和 `ollama.go`。OpenAI 兼容服务需接受 `max_tokens` 和 `temperature`，流式请求还发送 `stream_options.include_usage`，以 `[DONE]` 结束。Ollama 使用 `num_predict` 和 `num_ctx`，逐行读取 JSON 至 `done:true`。部分兼容服务不支持所有参数，可先关闭流式测试。返回长度达到上限或缺失结束标记时请检查模型限制和代理设置。

## 验证与回退

在项目根目录运行，浏览器脚本需现有 Node 环境能解析 Playwright，Windows 使用 Edge。若依赖只在隔离 CI 目录中，请使用该目录的测试环境或为测试子进程指定对应的 node_modules 搜索路径。

```powershell
go test -count=1 -timeout 120s ./...
go test -race -count=1 -timeout 90s ./backend ./backend/internal/modelapi ./backend/internal/assistant
go vet ./...
go build ./...
node tools/knowledge-ai-smoke.cjs
node tools/knowledge-ai-smoke.cjs --split
```

测试使用临时 SQLite 和回环模拟服务。浏览器脚本分别构建单程序及独立前后端，验证模型切换、刷新、密钥脱敏、远程拒绝、取消、纯文本渲染和首段实时送达，截图保存在 `artifacts/knowledge-ai-*`。320px 是桌面 Edge 模拟。真实模型、Android 浏览器和 WebView 真机兼容性未验证。

如需停用，先关闭知识库 AI。如需移除凭据，在设置页逐项清除或删除模型，再按原部署方式切回前后端配套旧版。旧版会忽略新增偏好键，无需手工改库。旧快照和已经复制的助手凭据需分别管理。
