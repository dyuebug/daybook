# 第七阶段 · 文档链接与知识关联

[知识库开发入口](../knowledge.md) · [数据库迁移](../../backend/internal/storage/migrations/007_knowledge_links.sql) · [引用解析](../../backend/internal/knowledge/link_parse.go) · [查询及推荐](../../backend/internal/knowledge/links.go) · [导出](../../backend/internal/knowledge/link_export.go) · [文档补全](../../frontend/pages/knowledge/links-picker.js)

## 创建与查阅

在 Markdown 编辑器中输入 `[[` 启动全文档标题选择器。可用中文或英文中的部分字符按原顺序匹配，如输入「安配」查找「安装配置」。列表同时展示知识库、目录路径和编辑时间。用上下键和 Enter 选取，或在触摸屏点选。相同标题的结果各自保留独立 ID。未找到时可在当前目录新建文档。选章节或输入别名后插入稳定引用。

| Markdown | 行为 |
| --- | --- |
| `[[安装配置]]` | 首次解析时查找全库唯一可见的同名文档 |
| `[[安装配置\|查看指南]]` | 使用自定义显示名称 |
| `[[安装配置#准备工作]]` | 打开目标并尝试定位到章节 |
| `[[id:文档ID#准备工作\|查看指南]]` | 明确绑定文档 ID，章节和显示文字可省略 |

表格内竖线为 Markdown 表格分隔符，普通正文示例见下方。请使用工具栏的复制链接功能获取真实 ID。

```text
[[安装配置|查看指南]]
[[安装配置#准备工作|准备]]
```

阅读区底部的「知识关联」展示当前引用、反向引用、失效项及相关文档。重复引用按目标汇总，点行号摘要可查看对应位置。预览显示目标文档开头和所在路径。目标标题或位置有变动时刷新关联可获取最新信息。标题重命名或跨库移动不会改动已有显示别名。章节按标题文字匹配，章节改名后可能只能打开文档。

## 绑定与数据安全

- [迁移 007](../../backend/internal/storage/migrations/007_knowledge_links.sql) 建立 `kb_document_links`、`kb_link_aliases` 和 `kb_link_pending`。每处引用按来源文档及 UTF-8 字节位置唯一，保存目标 ID、原文、别名、章节、行号、上下文和本轮关系创建时间。目标 ID 建有反向索引，允许缺失以显示失效链接。
- Go 使用 `github.com/yuin/goldmark v1.7.13` 解析 Markdown 文本范围。围栏和缩进代码块、行内代码、转义的起始括号、普通 Markdown 链接及图片中的示例均不登记。前端继续用原有 Markdown 渲染与安全过滤流程。复杂 Markdown 扩展语法在两个解析器中可能有差异，建议在普通正文使用内部引用。
- 人工输入的标题以「来源文档 ID、原始标题」保存首次绑定。目标改名后再编辑来源文档、暂时移除引用再恢复历史，仍可复用原目标。首次找不到或有重名时保留未绑定状态，避免以后静默指向新出现的同名文档。请用补全重新选取明确目标。含特殊分隔符的标题也建议使用补全。复制粘贴到其他文档时应优先用稳定 ID 格式。
- 正文与关系在相同事务中写入，失败一起回滚。保存、恢复或回填均不把标题语法替换写入原文。首次升级和保留触发器的批量导入将相关文档标为待同步，后端启动时调用 `InitializeLinks` 回填。运行期间若绕过业务 API 直接写 SQL，需要在停止导入后重启服务完成处理。
- 关联查询依据当前节点及知识库可见性。删除目标后只显示来源已有的引用信息和失效原因，隐藏目标正文及路径；恢复后按 ID 自动可用。删除来源后反向引用不再展示。循环引用只按单层查询，不沿链路递归。

## HTTP 接口

以下均使用已有 `/api/knowledge/` 前缀、`X-Daybook: 1` 和当前配对认证。缺失或已隐藏的文档查询返回 404。

| 方法与路径 | 返回 |
| --- | --- |
| `GET links/search?q=安配&offset=0` | `{items,more,engine:"title"}`。最多 20 项，包含 id、bookId、book、path、title、updatedAt。精确和连续命中优先，再按修改时间倒序及 ID 排序。q 最多 200 字符，offset 为非负整数。 |
| `GET links?id=文档ID` | `{sourceRevision,outgoing,incoming,related}`。前两组按出现位置各返回一条。含 id、bookId、book、title、path、summary、line、raw、label、section、context、broken、reason。前端按 ID 汇总次数。 |
| `GET documents/export?id=文档ID` | 单篇 ZIP。根文件 document.md 与源文档附件，引用改为可读相对路径。关联文件需另行提供。 |
| `GET documents/export?id=文档ID&linked=1` | 显式包含直接引用的可见文档及其附件。根文件 document.md，目标文件名为清理后的标题加 ID 摘要，重名可区分。 |

相关文档无需 AI。共同标签加 4 分，共同引用同一可见目标加 3 分，互相引用每个方向各加 2 分，同目录及标题关键词各加 1 分。中文关键词取连续两字，其他标题取单词，最多 12 个特征。排除自身、已删除项、无权访问项和零分项，最多展示 6 篇，并返回推荐原因。同分优先最近编辑。

## 导出范围与已知限制

默认单篇导出不会自动携带其他文档正文。选择「导出含引用的 ZIP」前应确认可以分享直接引用的全部文档与附件。只打包一层，回链可定位到根文件，重复附件只打包一次，失效链接转为纯文字。二级及更深引用保留相对路径但对应文件不保证在 ZIP 内。章节片段采用小写、空格转连字符的规则，第三方阅读器的标题锚点算法可能不同。

跨库或整库迁移请选择[第八阶段导出](export.md)，将希望互相跳转的文档一起打包。[导入](import.md)按目标重新映射 ID。[知识库逻辑恢复](backup-restore.md)保留备份中的文档 ID、标题绑定及链接关系，并在临时库核对正文和关联。

关联导出上限为 512 个直接目标。压缩前 Markdown 总量上限为 64 MiB，超出返回 413。附件按原文件流式写入，沿用第五阶段的路径校验和摘要核对。导出不会修改数据库中的正文或 revision。

## 验收

```powershell
go test ./backend/internal/knowledge -run '^Test(Link|ImageTransfer)' -count=1 -timeout 30s -v
go vet ./backend/internal/knowledge
```

2026-12-26 已在隔离 SQLite 库通过 [链接专项](../../backend/internal/knowledge/link_test.go) 和 [ZIP 及 HTTP 测试](../../backend/internal/knowledge/link_export_test.go)，包括同名及模糊分页、跨库移动、重命名、删除及恢复、历史恢复、循环回链、共同引用、标签推荐、旧数据回填、代码及转义排除、模拟关系写入失败回滚、直接引用导出及附件去重。

手动验收可创建 A、B 两篇文档，A 向 B 的不同章节各引用一次，B 回链 A。核对次数、路径和上下文。再另建同名 B，确认补全能区分，手输首次遇到重名时不会自动选中。对原 B 依次改名、移动、删除、恢复，刷新 A 核对状态。导出普通 ZIP 和含引用 ZIP，对比文件范围。Android 真机输入法、触摸与外部 Markdown 阅读器需另行实测。
