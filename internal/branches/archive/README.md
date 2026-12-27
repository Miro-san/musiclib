# internal/branches/archive

分支 **B1（数字归档整理）** 的提案、命名模板、标签写入预览与摘要哈希规则。

- 分支契约见 [docs/CORE.md](../../docs/CORE.md) §5；分支说明见 [docs/branches/archive.md](../../docs/branches/archive.md)。
- 本包依赖 `internal/core`（纯身份匹配规则与扫描领域类型）和 `internal/adapters/localfs`（目标路径规范化）；不直接写内核表、不修改原始文件。
