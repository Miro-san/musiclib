# internal/core

MusicLib 的核心领域层：自研 Go，只包含纯领域模型与业务规则。

- 边界：禁止 IO、数据库、网络、外部进程与展示文案；禁止 import `internal/storage`、`internal/adapters`、`internal/branches`（由 `internal/architecture` 测试强制）。
- 内核契约见 [docs/CORE.md](../../docs/CORE.md)；分层与门禁见 [docs/ARCHITECTURE.md](../../docs/ARCHITECTURE.md)。

## 当前文件

- `scan.go`：只读扫描的领域类型与规范化规则（`AlbumCandidate`、`TrackCandidate`、`Tags`、`TagProber` 接口、`NormalizeTags`、`MissingFirstBatch`）。
- `proposal.go`：身份匹配、提案构建、`request_hash` 校验与人工选版（`Proposal`、`ProposalInput`、`CatalogReader` 接口、`BuildProposal`、`VerifyProposalHash`、`ComputeRequestHash`）。**当前含归档分支逻辑与中文展示文案，计划按 [docs/ROADMAP.md](../../docs/ROADMAP.md) T1 迁出至 `internal/branches/archive`。**
- `target.go`：`ValidateRelativeTarget`（目标路径必须相对、无 `..`、无盘符/反斜杠）。

（原 `summary.go` 已迁至 `internal/app`。）
