# 第八阶段 · Markdown 导出与迁移包

[知识库首页](../knowledge.md) · [导出实现](../../backend/internal/knowledge/portable.go) · [路径与清单](../../backend/internal/knowledge/portable_manifest.go) · [选择页面](../../frontend/pages/knowledge/portable.js)

## 选择导出方式

- 在阅读页面点「复制源码」，取得当前编辑器的 Markdown 正文，包含尚未保存的输入。浏览器不允许写剪贴板时可在提示框手动复制。正文里的内部 ID、附件路径保持原样。
- 点「Markdown」打开导出页，已预选当前文档，可取消标签与时间。下载单个 UTF-8 文件时，图片和文件保留相对路径。需要原附件时请选择 ZIP。
- 点「导出 ZIP」直接下载当前文档、关联原始附件和迁移清单。单篇 ZIP 保留所属库名，省略库说明和父目录。快速下载默认省略标签、时间、收藏和置顶。包含这些信息时请从「Markdown」进入并选择「单篇 Markdown 与附件 ZIP」。
- 文档底部的「导出含引用的 ZIP」沿用[第七阶段直接引用导出](links.md#导出范围与已知限制)，只扩展一层。此旧格式不附带迁移清单。需要保留目录、排序、标签和链接关系时请使用第八阶段多篇或整库迁移包。

导出只读取服务端已保存内容。发生保存冲突、有未完成上传或尚未保存的编辑时，请先解决这些问题。历史版本、已删除内容、快速笔记、浏览器草稿和实例配置都不在 Markdown 导出范围。需要将知识库完整还原到某个时间点时，请选择「备份与恢复」，并单独处理客户端草稿。

## 从知识库首页导出

1. 进入「导出 Markdown」，选择整个知识库、指定目录、选择多篇文档、单篇 Markdown、单篇含附件 ZIP 或全部知识库。
2. 目录导出包含该目录、下级节点和必要的父目录。多篇导出可按标题或目录筛选，切换知识库仍保留已选文档，点「清空所选」全部取消。
3. 默认勾选「包含标签和创建、修改时间」。ZIP 可另选「包含收藏和置顶顺序」。发送文件前请核对导出范围、原始附件、库信息和这些个人标记，ZIP 本身不加密。
4. 点「开始导出」，等待浏览器下载完成。离线阅读请完整解压，从各库的 README.md 进入。原文已有的外部链接和图片仍由外部阅读器决定是否联网，导出服务不主动获取网络资源。
5. 向另一实例迁移时，选择原始 ZIP 进入 Markdown 导入预览，核对范围和冲突策略再确认。导入后抽查标题、顺序、图片、附件和跨文档跳转。若要手工编辑导出内容，请保留原包，另取普通 Markdown 文件导入。修改文件会导致清单摘要校验失败。

## 迁移包结构

```text
manifest.json
学习手册/
  README.md
  编程/
    资料.md
    资料-2.md
    空目录/
工作记录/
  README.md
  项目总结.md
assets/
  <附件ID>.png
  <附件ID>.txt
```

每个库有独立目录和文档索引。单篇 ZIP 将 Markdown 直接放在根目录。附件按稳定 ID 命名，多个文档或多个库共用一个文件时只保存一份。正文与索引使用 ZIP 内相对路径，能跨库跳转。文档和目录名称保留中文，清理特殊字符，处理 Windows 设备名、大小写冲突、README.md 保留名和同名项。过长路径会折回库根，清单保留原始父节点和完整名称。范围外的可见引用保留可读链接，目标文件需要另行提供。需要离线跳转时应同时导出目标。失效链接用文本标记。章节使用小写和连字符，阅读器锚点算法可能有差异。

清单对象使用 `format=daybook-knowledge` 和 `version=1`。正文前加一级标题，选中元数据时再加标签、UTC 时间。导入器校验后剥离这部分，避免重复写入正文。

| 字段 | 记录 |
| --- | --- |
| books | 库 ID、名称、说明、图标、颜色、排序、路径及所选时间或收藏状态 |
| nodes | 节点 ID、库及父节点 ID、类型、原始标题、排序、相对路径、可选标签和个人标记。文档还包括 prefix 和完整 Markdown 文件的 SHA-256 |
| attachments | 附件 ID、原始名称、路径、字节数和 SHA-256 |
| links | 来源及目标 ID、显示文本、章节和来源文档到目标的相对路径 |

## 接口与限制

使用现有 `/api/knowledge/` 前缀和应用认证。所有 ID 由已加载的库和节点数据取得。新接口只读，沿用当前用户的访问范围。

| GET 相对路径 | 参数与结果 |
| --- | --- |
| `portable/tree?bookId=…` | 可见节点元数据数组，不返回正文 |
| `portable?scope=markdown&id=…` | UTF-8 Markdown 单文件 |
| `portable?scope=single&id=…` | 单篇迁移 ZIP |
| `portable?scope=folder&id=…` | 指定目录 ZIP |
| `portable?scope=selected&ids=…` | 以英文逗号分隔文档 ID，支持跨库 ZIP |
| `portable?scope=book&bookId=…` | 整库 ZIP |
| `portable?scope=all` | 全部可见知识库 ZIP |

可追加 `meta=1` 带标签和时间，`personal=1` 在 ZIP 记录收藏和置顶。旧 `documents/export` 接口保持兼容。迁移包限制为 5,000 项（含目录、文档、库索引、附件和清单），正文合计 64 MiB，转换后的单篇正文 2 MiB，带标题和元数据最多 2.25 MiB，清单最多 32 MiB，链接最多 100,000 处，解压总量 512 MiB，ZIP 最多 256 MiB。批量选择经 GET 传递 ID，反向代理可能另有限制。超限请按库或目录分批导出。

缺失附件记录返回 409，超限返回 413。服务端先生成临时包并逐个验证原始附件的字节数及摘要。磁盘文件缺失、损坏、权限不足或写入失败返回错误，浏览器不会收到残缺 ZIP。检查磁盘空间、附件管理及原备份后再重试。普通 Markdown 单文件不包含实际附件，无法据此验证磁盘上的原文件。

## 验证

```powershell
go test ./backend/internal/knowledge -count=1 -timeout 60s -run 'Test(Portable|Import|LinkedZIP)' -v
go vet ./backend/internal/knowledge
node tools/knowledge-smoke.cjs
```

[导出测试](../../backend/internal/knowledge/portable_test.go)和[导入测试](../../backend/internal/knowledge/import_test.go)使用临时库与临时附件目录。覆盖整库导入回读、多库、单篇、重名、中文路径、Windows 保留名、超长路径、空目录、代码和表格、跨库链接、图片字节、重复引用、缺失和损坏附件。浏览器流程见[六种导出模式](../../tools/knowledge-portable-smoke.cjs)。真实 Android 系统下载、第三方阅读器和跨文件系统解压仍需单独验证。

2026-12-26 在 Windows 的 Edge 1440×900 桌面与 360×740 触摸模拟中完成六种范围的下载验证。另用独立浏览器流程检查深色主题下的跨库多选，以及编辑器内的复制源码和单篇导出入口。
