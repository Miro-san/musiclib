# DEV-003 Core / Application Service API Contract 设计稿

> **状态：设计已批准（Q1/Q3/Q6，Owner Miro Yang 邮件 2026-12-26 03:12）／未实现、未测试** — 全部为签名草案 / 伪代码 / 示例，**无任何生产实现**；API 合同仍为设计参考，服务实现属后续卡。其余待决项（Q2/Q4/Q5/Q7）仍待 Owner 批准。
> 本卡未修改 `cmd/`、`internal/` 任何 Go 文件。
> 配套：`DEV-003-DOMAIN.md`、`DEV-003-SQLITE.md`、`DEV-003-REVIEW.md`。
> **DEV-003R 修订**：R2 幂等简化、R5 版本字段/分页边界/偏好版本/身份裁决审计；详见 `DEV-003R-CHANGELOG.md`；Q1/Q3/Q6 已获 Owner 批准（2026-12-26 03:12），实现与测试未完成。

## 1. 分层与共享原则

```text
CLI (--json)  /  未来本地 HTTP API  /  未来 Agent 接口
        └────────────┬────────────┘
        Application Services（本文件定义的合同，唯一业务入口）
                     │
        Core 领域逻辑 + Repository 接口 + Adapter 接口
                     │
        SQLite（storage 实现） / 外部服务（adapters 实现）
```

- CLI 与未来 HTTP **共用同一 application service 与校验逻辑**，不各写一套判断。
- 外部提供方术语（MusicBrainz/Discogs 字段名等）在 Adapter 层转成内部 DTO，**不污染领域层**。
- P0 只实现 §3 中标注 P0 的方法；其余为预留边界（签名给出，不实现）。

## 2. 通用合同

### 2.1 响应包络（CLI `--json` 与未来 HTTP 一致）

```json
{ "ok": true,  "data": { }, "meta": { "schema_version": 1, "contract_version": "1.0.0", "request_id": "…" } }
{ "ok": false, "error": { "code": "STABLE_CODE", "message": "人类可读", "hint": "下一步建议" } }
```

- CLI `--json`：**stdout 只输出 JSON**；诊断日志一律 stderr。
- 退出码（稳定、经测试）：`0` 成功；`2` 用法/参数错误（INVALID_ARGUMENT）；`3` NOT_FOUND；`4` 冲突类（CONFLICT / IDEMPOTENCY_* / CONSTRAINT_VIOLATION）；`5` INTERNAL。
- `meta.schema_version`（int）= 当前 DB 迁移版本；`meta.contract_version`（semver string，如 "1.0.0"）= API 合同版本。**两者独立演进**（R5）：DB 迁移不一定改合同；合同破坏性变更（DTO/字段/语义）才升 contract_version 主版本。服务信息接口另给 `capabilities`。

### 2.2 服务信息

```go
type ServiceInfo struct {
    AppVersion      string   // 如 "dev"
    SchemaVersion   int      // DB 迁移版本，如 1
    ContractVersion string   // API 合同 semver，如 "1.0.0"（R5）
    Capabilities    []string // 见下
    IdempotencyScopes []string
}
// P0 capabilities:
// "artist.create","artist.get","artist.display_preference",
// "release.create","release.get","release.search","release.find_candidates",
// "collection.acquire","collection.get","collection.list","collection.stats",
// "identity.resolve","identity.link"
```

### 2.3 稳定 ID / 分页 / 排序

- 所有对象用内部 UUID（DOMAIN ADR-001）；外部 ID 只出现在 `external_identities` 相关 DTO。
- 列表：cursor 分页。`cursor` = base64(JSON{排序键值, last_id})，不透明；`limit` 1..200，默认 50。
- 稳定排序：collection_items 默认 `(created_at, id)`；releases 搜索默认 `(title, id)`；同值用 id 决胜 → 翻页不重不漏。
- 响应：`{ items: [...], next_cursor: string|null, total_estimate?: int }`（total 可选，避免大表 COUNT 负担；P0 规模小可给精确 total）。
- **并发插入/删除下的边界（R5）**：keyset cursor 保证稳定排序 + 同一行 id 在一次遍历中至多出现一次（不重），但**不提供跨页快照隔离**——翻页期间新插入且排序键落在 cursor 之前的行可能被漏掉，已删除行使后续页变短，新插入且键在 cursor 之后的行会出现在后续页（membership 可变）。需要完全一致快照时只在单个只读事务内读取（如 GetCollectionStats）；跨请求分页不承诺冻结快照。未来如需严格快照可引入 snapshot token / 持有读事务（非 P0）。

### 2.4 错误码表

| code | 含义 | CLI 退出码 | 未来 HTTP |
| --- | --- | --- | --- |
| INVALID_ARGUMENT | 字段校验失败（含 message 指明字段） | 2 | 400 |
| NOT_FOUND | 内部 ID 不存在 | 3 | 404 |
| CONFLICT | 乐观锁 version 不匹配 / RESTRICT 删除被拒 | 4 | 409 |
| CONSTRAINT_VIOLATION | UNIQUE/CHECK/FK 违反（message 指明约束） | 4 | 409 |
| IDEMPOTENCY_CONFLICT | 同键不同请求摘要 | 4 | 409 |
| INTERNAL | 未分类内部错误（不泄露路径/密钥） | 5 | 500 |

**匹配证据不足不是错误**：`FindCandidateReleases` / `ResolveExternalIdentity` 返回 `relation:"unknown"` + `needs_human:true`，`ok:true`，HTTP 200。禁止伪造成功。

### 2.5 幂等语义（ADR-010）

- 创建类请求可带 `idempotency_key`（string，1..128 字符）；作用域 = 操作名。
- **只持久化 completed 结果（R2）**：同键同摘要 → 重放缓存响应（`meta.replayed=true`）；同键不同摘要 → IDEMPOTENCY_CONFLICT。并发同键由 `BEGIN IMMEDIATE` 串行化 + 锁内复查处理（重放或 CONFLICT），**不再返回 IDEMPOTENCY_IN_PROGRESS**（该错误码已移除：原子提交下不存在持久 in_progress）。
- 摘要 = 规范化请求 JSON（键排序、不含 idempotency_key）SHA-256。
- 幂等行与业务行同事务（SQLITE §4.7 伪代码 + 故障注入测试 T1–T5）。

### 2.6 事务范围

- 每个写命令 = 单个 SQLite 事务（含幂等行）。
- `GetCollectionStats` 用只读事务取一致快照。
- **事务内不做文件 I/O、不调外部 API**；外部候选获取（未来 Adapter）在事务外完成，结果作为证据传入。
- 未来 operations 状态机跨事务，用 OperationLog 恢复（DOMAIN §3.2）。

## 3. Application Service 签名草案（伪代码）

```go
package app // 未来实现卡落地；本卡仅合同

type ArtistService interface {
    CreateArtist(ctx context.Context, req CreateArtistRequest) (ArtistDTO, error)                          // P0
    GetArtist(ctx context.Context, id string) (ArtistDTO, error)                                           // P0
    SetArtistDisplayPreference(ctx context.Context, req SetDisplayPreferenceRequest) (DisplayPreferenceDTO, error) // P0
}

type ReleaseService interface {
    CreateRelease(ctx context.Context, req CreateReleaseRequest) (ReleaseDTO, error)                       // P0
    GetRelease(ctx context.Context, id string) (ReleaseDTO, error)                                         // P0
    SearchReleases(ctx context.Context, req SearchReleasesRequest) (ReleasePage, error)                    // P0（本地字段检索）
    FindCandidateReleases(ctx context.Context, req FindCandidatesRequest) (CandidateResultDTO, error)      // P0（仅本地证据；外部 Adapter 后续卡）
}

type CollectionService interface {
    AcquireCollectionItem(ctx context.Context, req AcquireItemRequest) (CollectionItemDTO, error)          // P0，幂等
    GetCollectionItem(ctx context.Context, id string) (CollectionItemDTO, error)                           // P0
    ListCollectionItems(ctx context.Context, req ListItemsRequest) (ItemPage, error)                       // P0
    GetCollectionStats(ctx context.Context) (CollectionStatsDTO, error)                                    // P0
}

type IdentityService interface {
    ResolveExternalIdentity(ctx context.Context, req ResolveExternalRequest) (ResolveResultDTO, error)     // P0（本地映射查询）
    LinkExternalIdentity(ctx context.Context, req LinkExternalRequest) (ExternalIdentityDTO, error)        // P0，人工确认入口，留审计
}

// ---- 预留边界（签名草案，P0 不实现）----
type FileService interface {
    LinkFileToCollectionItem(ctx context.Context, req LinkFileRequest) (FileDTO, error)                    // Slice 3
}
type MatchService interface {
    ProposeMatch(ctx context.Context, req ProposeMatchRequest) (MatchProposalDTO, error)                   // Slice 3+
    ConfirmMatch(ctx context.Context, req ConfirmMatchRequest) (MatchDecisionDTO, error)                   // 人工裁决
}
type OperationsService interface {
    ProposePlan(ctx context.Context, req PlanRequest) (ProposalDTO, error)                                 // Slice 4
    ApprovePlan(ctx context.Context, planHash string, approval Approval) error                             // Slice 4
    // Stage / Verify / Commit / Recover …
}
```

### 3.1 请求 / DTO 字段与校验

```go
type CreateArtistRequest struct {
    CanonicalName  string  // 必填，1..512，trim 后非空
    Disambiguation *string // 可选
    Aliases        []AliasInput // 可选；kind 枚举校验
    IdempotencyKey *string
}
type ArtistDTO struct {
    ID, CanonicalName string
    Disambiguation, Notes *string
    Aliases []AliasDTO
    DisplayName string   // 生效显示名 = preference ?? canonical_name
    ExternalIDs []ExternalIdentityDTO // active 映射
    Version int
    CreatedAt, UpdatedAt string
}

type SetDisplayPreferenceRequest struct {
    ArtistID string // 必填，必须存在
    Field    string // P0 仅 "display_name"
    Value    string // 必填非空
    Reason   *string
    ExpectedVersion *int // 可选乐观锁（对 artist 聚合）
}
// 规则：写 display_preferences + 追加 history；绝不改 credited_name / source_credit 别名 / source_metadata。
// R5：同一事务内同步递增所属 Artist.version（使缓存 ArtistDTO 失效）。ExpectedVersion 若提供，
//     必须等于当前 Artist.version，否则 CONFLICT；偏好+history+artist version 三者一个事务。

type CreateReleaseRequest struct {
    Title          string  // 必填
    ArtistCredits  []CreditInput // 必填 ≥1；{artist_id, position, role, credited_name}
    Label, CatalogNumber, Barcode *string
    ReleaseYear    *int    // 1000..2100
    YearPrecision  string  // exact/circa/decade/unknown，默认 unknown
    ReleaseDateText, Country, Format, Notes *string
    Status         string  // confirmed / pending_confirmation，默认 confirmed
    IdempotencyKey *string
}
// 校验：artist_id 必须存在；position ≥1 且同 release 内 (artist,position) 不重复；
// 不做任何"同标题同艺人即合并"检查（DOMAIN 红线）。

type AcquireItemRequest struct {
    ReleaseID          string  // 必填，必须存在
    Kind               string  // physical / digital，必填；创建后不可变
    AcquisitionChannel *string
    AcquiredOn         *string // ISO date，可空
    PriceCents         *int    // ≥0
    Currency           *string // ISO 4217
    Condition, ShelfLocation, Notes *string
    IdempotencyKey     *string // 强烈建议携带
}
// 规则：kind='digital' 仅用于独立取得的数字收藏；服务层不存在"抓轨生成收藏"路径。

type CollectionStatsDTO struct {
    PhysicalItems    int `json:"physical_items"`
    DistinctReleases int `json:"distinct_releases"`
    DigitalItems     int `json:"digital_items"`
    AudioFiles       int `json:"audio_files"`      // P0 恒 0（files 表未建）
    PendingArchive   int `json:"pending_archive"`  // P0 恒 0（operations 未建）
    SchemaVersion    int `json:"schema_version"`
}

type FindCandidatesRequest struct {
    Barcode, CatalogNumber, Title, ArtistName *string // 至少一项
    Limit int // 默认 10
}
type CandidateResultDTO struct {
    Relation   string // same_release/same_recording/same_work/related_artist/no_match/unknown
    Candidates []ReleaseCandidateDTO // 含证据字段、来源、冲突原因
    NeedsHuman bool
    Evidence   []EvidenceRefDTO // source_metadata 引用
    Confidence *float64 // 仅证据提示，绝不自动确认（DOMAIN §5.3）
}

type ResolveExternalRequest struct {
    Provider, EntityType, ExternalID string
}
type ResolveResultDTO struct {
    Relation string // "resolved" / "conflict" / "unknown"
    InternalID *string
    Conflicts []ExternalIdentityDTO // conflict 时列出多映射
    NeedsHuman bool
}
type LinkExternalRequest struct {
    Provider, EntityType, ExternalID, InternalID string
    Reason string // 必填：人工裁决理由
    DecidedBy string // 必填：裁决者标识（如 "owner"/"cli"），落 identity_decisions（R5）
    EvidenceSourceMetadataID *string
}
// 规则：active 部分唯一冲突 → 不静默覆盖，返回 CONFLICT 或置 conflict 待人工；
//  superseded 旧映射保留并指向新映射（DOMAIN §5.2）。
// R5：同事务追加 identity_decisions（action=link/supersede/conflict_resolve、provider、entity_type、
//     external_id、internal_id、reason、decided_by、decided_at、证据引用），追加式禁改删。
```

### 3.2 每方法要点（验证 / 幂等 / 错误 / 事务）

| 方法 | 验证 | 幂等 | 主要错误 | 事务 |
| --- | --- | --- | --- | --- |
| CreateArtist | name 非空；alias kind 枚举 | 可选 key | INVALID_ARGUMENT / IDEMPOTENCY_* | 单写事务（artist+aliases+幂等行） |
| GetArtist | id 格式 | — | NOT_FOUND | 只读 |
| SetArtistDisplayPreference | artist 存在；field=display_name；value 非空；ExpectedVersion 匹配 | 否（偏好可重复设置，history 留痕） | NOT_FOUND / CONFLICT(version) | 单写事务（preference+history+Artist.version 递增，R5） |
| CreateRelease | credits≥1 且 artist 存在；year 范围；status 枚举 | 可选 key | INVALID_ARGUMENT / NOT_FOUND(artist) / CONSTRAINT_VIOLATION | 单写事务（release+credits+幂等行） |
| GetRelease / SearchReleases | 分页参数范围 | — | INVALID_ARGUMENT | 只读 |
| FindCandidateReleases | 至少一个线索字段 | — | INVALID_ARGUMENT；证据不足→unknown（非错误） | 只读 |
| AcquireCollectionItem | release 存在；kind 枚举；price≥0 | 可选 key（推荐） | NOT_FOUND / IDEMPOTENCY_* / CONSTRAINT_VIOLATION | 单写事务（item+幂等行） |
| GetCollectionItem / ListCollectionItems | cursor/limit | — | INVALID_ARGUMENT / NOT_FOUND | 只读 |
| GetCollectionStats | — | — | INTERNAL | 只读事务（一致快照） |
| ResolveExternalIdentity | provider/entity_type 枚举 | — | unknown/conflict 为正常结果 | 只读 |
| LinkExternalIdentity | reason/decided_by 必填；internal 存在；active 唯一性 | 否（人工操作，审计留痕） | CONFLICT / NOT_FOUND / INVALID_ARGUMENT | 单写事务（映射+identity_decisions，R5） |

## 4. JSON 示例（完整、合法）

### 4.1 创建发行版（P0）

请求 `musiclib release create --json`：

```json
{
  "title": "David Tao",
  "artist_credits": [
    { "artist_id": "11111111-1111-4111-8111-111111111111", "position": 1, "role": "main", "credited_name": "David Tao" }
  ],
  "label": "Shock Records",
  "catalog_number": "SR-1997",
  "barcode": "4710149620972",
  "release_year": 1997,
  "year_precision": "exact",
  "country": "TW",
  "format": "CD",
  "status": "confirmed",
  "idempotency_key": "rel-20261226-0001"
}
```

响应：

```json
{
  "ok": true,
  "data": {
    "id": "44444444-4444-4444-8444-444444444444",
    "title": "David Tao",
    "label": "Shock Records",
    "catalog_number": "SR-1997",
    "barcode": "4710149620972",
    "release_year": 1997,
    "year_precision": "exact",
    "release_date_text": null,
    "country": "TW",
    "format": "CD",
    "status": "confirmed",
    "artist_credits": [
      { "artist_id": "11111111-1111-4111-8111-111111111111", "position": 1, "role": "main", "credited_name": "David Tao" }
    ],
    "version": 1,
    "created_at": "2026-12-26T02:40:00Z",
    "updated_at": "2026-12-26T02:40:00Z"
  },
  "meta": { "schema_version": 1, "contract_version": "1.0.0", "request_id": "req-0001", "replayed": false }
}
```

### 4.2 认领收藏实例（含幂等键；同版第二张 = 新键新实例）

请求 `musiclib collection acquire --json`：

```json
{
  "release_id": "44444444-4444-4444-8444-444444444444",
  "kind": "physical",
  "acquisition_channel": "shop",
  "acquired_on": "2026-12-20",
  "price_cents": 4500,
  "currency": "TWD",
  "condition": "near_mint",
  "shelf_location": "A-03",
  "idempotency_key": "acq-20261226-0001"
}
```

响应：

```json
{
  "ok": true,
  "data": {
    "id": "66666666-6666-4666-8666-666666666666",
    "release_id": "44444444-4444-4444-8444-444444444444",
    "kind": "physical",
    "acquisition_channel": "shop",
    "acquired_on": "2026-12-20",
    "price_cents": 4500,
    "currency": "TWD",
    "condition": "near_mint",
    "shelf_location": "A-03",
    "notes": null,
    "version": 1,
    "created_at": "2026-12-26T02:41:00Z",
    "updated_at": "2026-12-26T02:41:00Z"
  },
  "meta": { "schema_version": 1, "contract_version": "1.0.0", "request_id": "req-0002", "replayed": false }
}
```

同键重试（请求体不变）→ 相同响应，`meta.replayed=true`，不新建第二件。

### 4.3 查询收藏统计（对应 SQLITE §3.3 fixture）

请求 `musiclib collection stats --json` → 响应：

```json
{
  "ok": true,
  "data": {
    "physical_items": 2,
    "distinct_releases": 2,
    "digital_items": 1,
    "audio_files": 0,
    "pending_archive": 0,
    "schema_version": 1
  },
  "meta": { "schema_version": 1, "contract_version": "1.0.0", "request_id": "req-0003" }
}
```

### 4.4 错误示例一：重复幂等键但请求不一致

同 `idempotency_key="acq-20261226-0001"`，但 `price_cents` 改为 5000：

```json
{
  "ok": false,
  "error": {
    "code": "IDEMPOTENCY_CONFLICT",
    "message": "idempotency key 'acq-20261226-0001' (scope AcquireCollectionItem) was used with a different request payload",
    "hint": "使用新的 idempotency_key 提交新请求，或恢复原始请求体后重试"
  }
}
```

CLI 退出码 4；未来 HTTP 409。

### 4.5 错误示例二（合法 unknown，非错误）：匹配证据不足

请求 `musiclib release find-candidates --json '{"barcode":"4710149620972"}'`，库内该条码对应两个不同压制：

```json
{
  "ok": true,
  "data": {
    "relation": "unknown",
    "candidates": [
      { "release_id": "44444444-4444-4444-8444-444444444444", "title": "David Tao", "catalog_number": "SR-1997", "country": "TW", "matched_fields": ["barcode"], "conflict_reason": "同条码存在另一压制，证据不足以判定同一发行" },
      { "release_id": "99999999-9999-4999-8999-999999999999", "title": "David Tao", "catalog_number": "SR-1997-R", "country": "TW", "matched_fields": ["barcode"], "conflict_reason": "再版目录号不同" }
    ],
    "needs_human": true,
    "evidence": [ { "source_metadata_id": "abcdabcd-1234-4234-8234-abcdefabcdef", "provider": "local_catalog", "fields": ["barcode"] } ],
    "confidence": null
  },
  "meta": { "schema_version": 1, "contract_version": "1.0.0", "request_id": "req-0004" }
}
```

**不伪造成功、不自动合并**；人工确认后经 `LinkExternalIdentity` / 未来 `ConfirmMatch` 留审计。

## 5. CLI 与未来 HTTP 映射

| 操作 | CLI（P0） | 未来 HTTP（仅规划，本卡不实现） |
| --- | --- | --- |
| 服务信息 | `musiclib info --json` | `GET /v1/info` |
| 创建艺人 | `musiclib artist create --json` | `POST /v1/artists` |
| 查询艺人 | `musiclib artist get <id> --json` | `GET /v1/artists/{id}` |
| 设置显示偏好 | `musiclib artist display-name <id> --value 陶喆 --json` | `PATCH /v1/artists/{id}/display-preference` |
| 创建发行版 | `musiclib release create --json` | `POST /v1/releases` |
| 搜索发行版 | `musiclib release search --query … --json` | `GET /v1/releases?q=…&cursor=…` |
| 候选匹配 | `musiclib release find-candidates --json` | `POST /v1/releases/find-candidates` |
| 认领收藏 | `musiclib collection acquire --json` | `POST /v1/collection-items`（`Idempotency-Key` 头） |
| 收藏列表/详情 | `musiclib collection list/get --json` | `GET /v1/collection-items[/{id}]` |
| 收藏统计 | `musiclib collection stats --json` | `GET /v1/collection-stats` |
| 外部身份解析/人工链接 | `musiclib identity resolve/link --json` | `POST /v1/identity/resolve`、`POST /v1/identity/link` |

HTTP 约束（产品 §8.1）：默认仅本机/局域网可达；需鉴权（token 起步）；**绝不公网暴露数据库、音乐目录或管理端点**。具体 JSON Schema、状态码兼容策略在实施卡冻结。

## 6. 门禁声明

- 本文件所有 Go 代码为签名草案/伪代码，未写入任何 `.go` 文件。
- 未改 `go.mod`/`go.sum`，未加依赖，未启动服务，未访问真实曲库/数据库，未推送远程。
