# internal/core

MusicLib 的核心领域层：自研 Go，只包含纯领域模型与业务规则。

- 边界：禁止 IO、数据库、网络、外部进程与展示文案；禁止 import `internal/storage`、`internal/adapters`、`internal/branches`、`internal/app`（由 `internal/architecture` 测试强制）。
- 非测试文件（**含注释**）零中文/CJK 汉字及中文/全角标点（`unicode.Han`、`U+3000..U+303F`、`U+FF00..U+FFEF`，由 `TestCoreNoChineseText` 强制）；归档提案逻辑已于 T1 迁至 `internal/branches/archive`。
- 内核契约见 [docs/CORE.md](../../docs/CORE.md)；分层与门禁见 [docs/ARCHITECTURE.md](../../docs/ARCHITECTURE.md)。

## 当前文件

- `scan.go`：只读扫描的领域类型与规范化规则（`AlbumCandidate`、`TrackCandidate`、`Tags`、`TagProber` 接口、`NormalizeTags`、`MissingFirstBatch`、`IsFirstBatchTagAlias`）。
- `match.go`：纯身份匹配规则与只读目录接口（`CatalogReader`、`ArtistMatch`、`ReleaseMatch`、`ResolveArtist`、`ResolveRelease`、`ExtractYear`、`WorstIdentityStatus`）。
- `id.go`：随机 UUID v4 生成与校验（`crypto/rand`，零第三方依赖）。
- `ledger.go`：内核 v1 领域实体与 K1–K8 不变量纯校验规则（`Artist`、`Release`、`CollectionItem`、`LedgerDecision`、`CollectionStats`、`Validate*`、`ComputeCollectionStats`、`CanonicalRequestHash`）。
