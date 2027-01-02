# MusicLib 内核宪章（CORE）

> 状态：**已采纳**（Owner 2026-12-27 确认"内核 → 分支"路线）。本文是内核的唯一契约；改动本文 = 改动内核，必须在 [DECISIONS.md](DECISIONS.md) 记录。
> 标注说明：**【现状】** 已在代码中存在；**【目标】** 内核 v1 要实现；**【待决】** 尚未决定。

## 1. 内核是什么

内核只回答三个问题：

1. **我拥有什么？**（收藏件 `CollectionItem`）
2. **它是哪个发行版本？**（`Release` 及其确认状态）
3. **谁、凭什么这样认定？**（人工裁决与证据的追加式记录）

除此之外的一切——扫描文件、命名归档、写标签、扫码、外部数据库、AI、唱片墙、播放——都是**分支**。

设计目标：**极小、稳定、可长期不改**。新功能默认做成分支；只有当某条规则必须被所有分支共同遵守时，才考虑进内核。

## 2. 内核实体

| 实体 | 职责 | 表（`001_initial.sql`） |
| --- | --- | --- |
| `Artist` | 稳定的音乐人身份；别名；个人显示偏好 | `artists`、`artist_aliases`、`display_preferences`、`display_preference_history` |
| `Release` | 某一具体发行版本；状态 `confirmed` / `pending_confirmation` | `releases`、`release_artists` |
| `CollectionItem` | 一次独立拥有/取得的实例；`kind = physical / digital`；引用一个 `Release` | `collection_items` |
| 证据与外部映射 | 来源原文（追加式）、外部 ID 映射；**是挂载点，不是事实** | `source_metadata`、`external_identities` |
| 裁决记录 | 追加式人工裁决审计 | `identity_decisions`（外部身份）；`ledger_decisions`（收藏入库/版次确认，迁移 `002`）【现状】 |
| 幂等 | 写请求去重与重放 | `idempotency_keys` |

**不在内核里**（由分支负责，可引用内核表）：`File`、`Digital Copy`、`File Set`、`Storage Location`、`Provenance`、`Box` / `Tag`、`Work` / `Recording` / `Track`、归档提案与操作日志。
（`shelf_location` 作为收藏件的普通属性留在 `collection_items`。）

## 3. 内核不变量

以下规则任何分支、任何界面都不能绕过。每条都必须在 `internal/core` 有规则函数与测试【目标】。

| # | 不变量 |
| --- | --- |
| K1 | **收藏事实只由人工显式创建。** 扫描、识别、归档、复制、备份、抓轨、外部候选、AI 结果都不能创建 `CollectionItem`。CLI 调用 `collection add` 本身即收藏者显式人工动作（`--reason` 默认 `"cli: owner explicit add"`，仅作补充说明；`release confirm` 仍须显式填写 `--reason` 与 `--evidence`）。 |
| K2 | **计数口径（R-01）。** 同版实体买两张 = 2 件；实体抓轨不新增收藏；另购数字版 = 新增 1 件 `kind=digital`；复制、多存储位置、备份不新增收藏。`kind` 创建后不可变。 |
| K3 | **版次身份分层（R-02）。** 本地证据匹配（仅候选）≠ 人工选择候选 ≠ 人工确认版次。新建 Release 无强证据时一律 `pending_confirmation`；pending 不会自动升级；确认版次必须带证据/理由并留审计。 |
| K4 | **收藏与版次确认解耦。** 可以先登记"我拥有它"，关联 pending Release，之后再补证据确认版次。 |
| K5 | **证据 ≠ 事实。** 外部 ID 不是主键；无法确认时 `unknown` 是合法结果；不因同名/同条码自动合并。 |
| K6 | **偏好与来源分离。** 个人显示名不覆盖发行物原始署名（`credited_name`）与来源证据。 |
| K7 | **审计不可删改。** 证据、偏好历史、裁决记录追加式；被引用的收藏件/Release/Artist 不可物理删除。 |
| K8 | **写入原子且幂等。** 一次内核写命令 = 一个事务（业务行 + 审计行 + 幂等行）；同一请求重放返回原结果；未知提交结果不自动重试。有意再加一份同版收藏必须是新的人工请求。 |
| K9 | **原始文件只读。** 内核从不触碰音乐文件；文件相关写入只发生在分支，且只作用于经审批的副本。 |

## 4. 内核接口（v1）【现状】

内核对外只暴露命令与查询。CLI、未来的 HTTP API / PWA、各分支都调用同一套接口，不各写一套判断。

**命令（写）**——全部支持幂等键（CLI 省略 `--idempotency-key` 时自动生成并视为新请求；核心账本与实体入库 HTTP API 写接口**必须**要求客户端显式提供幂等键，以保证重放语义）；关键状态变更（收藏认领 `claim_collection`、版次确认 `confirm_release`、收藏撤销 `revoke_collection`、已确认版次修订 `amend_confirmed_release`）写入追加式 `ledger_decisions` 审计表：

| 命令 | 说明 |
| --- | --- |
| `CreateArtist` / `UpdateArtist` / `AddAlias` / `SetDisplayName` | 音乐人身份、规范名修订（不改原文署名 `credited_name`）与个人显示偏好；支持可选 `ExpectedVersion` 乐观锁 |
| `CreateRelease` / `UpdateRelease` | 新建默认 `pending_confirmation`；修订时 `pending` 可直接改错字，`confirmed` 改关键身份字段须填 `reason`/`decided_by` 并追加 `amend_confirmed_release` 审计 |
| `AddItem` | 加入收藏：`release`、`kind`、可选购买信息/位置/备注；返回已有同版 active 数量，"再加一份"需显式意图；CLI 调用本身即显式人工动作（`--reason` 默认 `"cli: owner explicit add"`） |
| `UpdateItem` | 只改非身份字段（位置、品相、备注等）；支持可选 `ExpectedVersion` 乐观锁；已撤销项不可修改 |
| `RevokeItem` | 软撤销收藏件（`status = 'revoked'` + `revoked_at`），绝不物理删除，写 `revoke_collection` 追加式审计；不可反撤销 |
| `ConfirmRelease` | pending → confirmed，必须附证据与理由 |
| `RecordEvidence` / `LinkExternalIdentity` | 挂载来源证据与外部映射（分支提交候选时使用） |

**查询（读）**：`GetItem`、`ListItems`（稳定排序 + cursor，默认仅 `active`，支持 `--query` 跨标题/艺人/别名/显示名/署名检索、`--artist`、`--status`、`--include-revoked`）、`FindArtists`、`FindReleaseCandidates`（返回候选及差异，允许 `unknown`）、`Stats`（按 K2 口径，仅计 `active`，pending 版次单列）。

接口约定沿用 [PRODUCT.md](PRODUCT.md) §6.2：稳定内部 ID、`--json` 只输出 JSON、统一错误 `code/message/hint`、稳定退出码。

## 5. 分支契约

1. **只通过内核接口读写账本。** 分支不得直接 `INSERT/UPDATE` 内核表。
2. **分支可以有自己的表。** 表名带分支前缀（如 `archive_*`、`asset_*`），可外键引用内核表；**内核表永远不引用分支表**。
3. **分支只产出候选、证据、提案、文件副本。** 收藏事实与版次确认只能经人工调用内核命令产生（K1、K3）。
4. **分支可移除。** 删除一个分支的代码与表，不影响内核数据完整性与其他分支。
5. **编译期接入。** 分支是同一 Go 模块里的包（`internal/branches/<name>`），通过配置启用；不做运行时插件框架、不拆微服务。
6. **外部能力走 Adapter。** 分支需要文件系统、ffprobe/ffmpeg、网络 API 时，经 `internal/adapters`。

## 6. 稳定性承诺

- 内核接口与内核表变更必须记录在 [DECISIONS.md](DECISIONS.md)，优先**只增不改**。
- 迁移 forward-only（按序、事务、checksum、迁移前备份）；不做自动 DOWN。
- 内核代码保持纯规则：`internal/core` 禁止 IO / DB / 网络 / 展示文案（`internal/architecture` 测试强制）。

## 7. 现状与差距

| 项 | 状态 |
| --- | --- |
| 内核表 | 【现状】内核表固定在 `001_initial.sql` + `002_ledger_decisions.sql` + `003_core_k6.sql`（13 表 / 18 索引 / 23 触发器，内核 schema 稳定在 v3）；连同分支迁移（`004_asset_tables.sql` ～ `008_gallery_search_fts.sql`）当前全库为 schema v8（28 业务表 + FTS5 虚表 / 34 显式索引 / 25 触发器，内核表零引用分支表） |
| 存储能力 | 【现状】迁移、备份/恢复、幂等事务 `RunIdempotent`、只读目录查询、`LedgerStore` |
| 内核 Go 领域类型与不变量规则（K1–K8） | 【现状】`internal/core/id.go`、`ledger.go`（纯函数规则 + SQLite 触发器共同强制 K1–K8） |
| 内核写命令与 CLI | 【现状】`internal/app/ledger_service.go` 及 `version` / `init` / `artist` / `release` / `collection` / `export-catalog` / `stats` / `backup` / `restore` CLI（K-1～K-6 已全部合入 `main`，含 `#33` 修复与 `#40` 恢复校验加固） |
| `internal/core/proposal.go` | 【现状】已于 T1 迁至 `internal/branches/archive`；`internal/core` 仅留纯扫描（`scan.go`）、匹配（`match.go`）、ID（`id.go`）与账本规则（`ledger.go`） |
| core 中的中文展示文案 | 【现状】已于 T1 移出，`internal/core` 非测试文件零中文/全角标点（由 `TestCoreNoChineseText` 强制） |
| 收藏入库 / 版次确认 / 撤销 / 修订审计表 | 【现状】`002_ledger_decisions.sql` + `003_core_k6.sql`（与分支无关的追加式 `ledger_decisions` 表） |
| 内部 ID 方案 | 【现状】随机 UUID v4 `TEXT`（`crypto/rand`，零新依赖，DECISIONS #15） |
