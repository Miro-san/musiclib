# internal/core

MusicLib 的核心领域层：自研 Go，只包含领域模型与业务规则。

- 不 import `internal/adapters`，不调用外部服务、AI 或播放器。
- 不直接依赖 SQLite 驱动；持久化细节留在 `internal/storage`。
- 当前已有：`scan.go`（R-001 只读扫描的领域类型：`AlbumCandidate`、`TrackCandidate`、`Tags`、`TagProber` 接口、`NormalizeTags`、`MissingFirstBatch`）；`proposal.go`（R-002 只读提案：`Proposal`、`ProposalInput`、`CatalogReader` 接口、`BuildProposal`、Q-B 模板渲染与净化、确定性 `request_hash`、人工选择发行版本 `ChooseReleaseID`/`ReleaseSelection`、`VerifyProposalHash`）。`summary.go`：`RenderPlanSummary`/`RenderPlanSummaryFor`（R-003a 中文审阅摘要、`CleanText` 控制字符净化）。`target.go`：`ValidateRelativeTarget`（目标路径必须相对、无 `..`、无盘符/反斜杠）。
