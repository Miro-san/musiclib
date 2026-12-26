# DEV-003 领域模型设计稿

> **状态：设计已批准（Q1/Q3/Q6，Owner Miro Yang 邮件 2026-12-26 03:12）／未实现、未测试** — 本文件为设计参考；其余待决项（Q2/Q4/Q5/Q7）仍待 Owner 批准。
> 本文件不包含任何已实现功能；所有表、关系、规则均为设计约定，未实现、未测试。
> 依据：`docs/PRODUCT.md`（v0.5 Markdown 基线，commit `94cd865`）、`docs/ARCHITECTURE.md`、`AGENTS.md`、DEV-003 任务书。
> 配套文件：`DEV-003-SQLITE.md`（DDL/迁移/驱动）、`DEV-003-API.md`（服务合同）、`DEV-003-REVIEW.md`（不变量追溯/场景矩阵/待批准问题）。
> **DEV-003R 修订**：已按 Copilot 评审意见修订五项设计风险（R1–R5），详见 `DEV-003R-CHANGELOG.md`；Q1/Q3/Q6 已获 Owner 批准（Miro Yang 邮件 2026-12-26 03:12），实现与测试未完成。

## 1. 设计目标与边界

为自研 Go Core 提交可评审、可实现、可迁移的领域模型。P0 范围严格对齐产品基线 Slice 1：**Artist、Release、CollectionItem + 艺人显示偏好 + 离线持久化**。Work / Recording / Track / File / Box / Tag / Proposal / OperationLog 在本稿中**完成关系设计但不在 P0 建表**（除证据与幂等支撑表，见 ADR-002）。

红线（来自任务书 §1，逐条对应设计）：

| 红线 | 设计对应 |
| --- | --- |
| Core 自研，SQLite 唯一事实来源 | 所有领域表在 MusicLib 库内；外部数据只进 `source_metadata` / `external_identities`，不直接成为领域行 |
| 外部 ID 不作主键 | 所有 PK 为内部 UUID（ADR-001）；外部 ID 仅存映射表 |
| Work ≠ Recording ≠ Release ≠ 拥有实例 ≠ File | 五类实体分离建表/设计，关系基数见 §3 |
| 不丢失未知 | `releases.status='pending_confirmation'`、`release_tracks.recording_id` 可空、匹配等级含 `unknown` |
| 不覆盖原件 | P0 无任何文件写入 API；File 设计仅定位/哈希/校验，归档走未来 Plan→Approve→Stage→Verify→Commit→Audit |
| 不偷偷增加范围 | 本卡只产出 Markdown；不建 DB、不加依赖、不写 Go 业务代码 |
| 平台中立 | File 用 `storage_root`（逻辑根标识）+ `relative_path`；无任何绝对路径硬编码 |

## 2. 内部身份策略（ADR-001）

**推荐：UUID v4，TEXT 存储（36 字符小写带连字符），Go 应用层用 `crypto/rand` 生成。**

- 仅标准库即可实现，符合"默认零第三方依赖"约束。
- 个人收藏规模（数千至数万行）下 TEXT 主键的索引开销可忽略。
- 身份不可变：merge/split 不修改既有行的 `id`，只改映射与审计（§6）。
- SQLite 层：`id TEXT PRIMARY KEY`（默认 rowid 表 + 唯一索引）；关联表可用复合 PK。ID 生成在 Go 侧，迁移脚本不涉及 ID 生成逻辑。
- 备选：ULID（26 字符、时间有序，利于按创建顺序扫描；需自写 ~60 行标准库实现或引依赖）；INTEGER 自增（最省空间，但跨库合并/导出时易冲突，且泄露规模）。取舍详见 REVIEW Q2。
- 时间信息不依赖 ID：一律用显式 `created_at`（UTC ISO-8601 TEXT）。

## 3. 实体、关系与基数

### 3.1 P0 实体

#### Artist（音乐人身份）
- 责任：稳定音乐人身份；别名；个人显示偏好；可在发行署名中承担多种角色。
- 关键字段：`canonical_name`（初始工作名，非唯一）、`disambiguation`（同名区分说明）、`notes`、`version`（乐观锁）。
- **不设 `UNIQUE(canonical_name)`**：同名不同人合法存在，身份区分靠外部 ID 映射 + 人工确认。
- 关系：
  - Artist 1:N `artist_aliases`（别名；`kind` 区分 alternate/transliteration/source_credit/personal/misspelling；同一 alias 可属于不同 Artist）。
  - Artist N:M Release，经 `release_artists`（署名关联，含 `role`、`position`、`credited_name` 原文署名）。
  - Artist 1:N `display_preferences`（多态引用，见 ADR-003）；P0 仅 `field='display_name'`。
- 删除行为：Artist 被 `release_artists` 引用时 `ON DELETE RESTRICT`（账本保护）；被证据/映射/偏好引用时由删除保护触发器拒绝（R1/R3）。别名随 Artist CASCADE；偏好与历史不可物理删除（R1）。

#### Release（具体发行版本）
- 责任：某一具体发行版及可追溯发行线索（厂牌、目录号、条码、年代、地区、载体）。
- 关键字段：`title`、`label?`、`catalog_number?`、`barcode?`、`release_year?` + `year_precision`（exact/circa/decade/unknown）、`release_date_text?`（印刷原文，如 `℗1997`、`1997-07`，不强行解析）、`country?`、`format?`、`status`（confirmed / pending_confirmation）、`version`。
- **缺失厂牌/编号**：全部可空；`status='pending_confirmation'` 支持版次不明暂存。
- **同名不同压制**：`title`、`barcode`、`catalog_number` 均只建普通索引，**无任何 UNIQUE(title, artist) 之类强制合并约束**。
- 关系：
  - Release 1:N `release_artists`（CASCADE）。
  - Release 1:N `collection_items`（RESTRICT：有收藏实例的发行版不可删）。
  - Release 1:N `release_tracks`（未来，CASCADE）。
- 年代不确定：`release_year` 可空 + `year_precision='unknown'`；只有年份证据时 `year_precision='exact'` 仅表示"年份确定"，月日不伪造。

#### CollectionItem（一次拥有/取得的收藏实例）
- 责任：一件实体或一次**独立取得**的数字收藏；来源/价格/位置/品相等属于实例而非发行版。
- 关键字段：`release_id`（NOT NULL, RESTRICT）、`kind`（CHECK: physical/digital）、`acquisition_channel?`、`acquired_on?`（用户陈述日期，可空）、`price_cents?` + `currency?`、`condition?`、`shelf_location?`（物理位置，独立于未来 Box/Tag）、`notes`、`version`。
- **计数不变量的结构保证**：
  - 实体同版买两张 = 两行 `kind='physical'`，`release_id` 相同 → 实体件数 2、发行版本数 1。
  - 实体抓轨 **不产生 CollectionItem 行**：抓轨文件在未来 `files` 表中以 `role='rip'` 挂到原实体实例（File 设计见 §3.2）。服务层 `AcquireCollectionItem` 不提供任何"抓轨生成收藏"入口。
  - 独立数字购买 = 一行 `kind='digital'`，即使音乐内容与某实体相同也不合并。
- 关系：Release 1:N CollectionItem；CollectionItem 1:N File（未来，RESTRICT）。

#### 支撑表（P0 建表，ADR-002）
- `artist_aliases`：别名与来源署名。
- `display_preferences` + `display_preference_history`：个人裁决当前值 + 追加式历史。
- `external_identities`：namespaced 外部 ID 映射（§5）。
- `source_metadata`：不可变来源证据快照（§5）。
- `identity_decisions`：人工身份裁决追加式审计（R5，§5.3）。
- `idempotency_keys`：写操作幂等（§7，仅 completed）。
- `schema_migrations`：迁移版本。

### 3.2 扩展实体（本稿完成设计，P0 不建表）

#### Work（作品）
- 责任：一首作品/作品单元（词曲意义上的"歌"），与具体演绎无关。
- 关系：Work ↔ Recording 为 **N:M**（经 `recording_works`，R4，不冻结 1:N）；Work 可自引用 `parent_work_id?`（组曲/乐章层级，**P0 不建，未来按需**；是否引入层级见 REVIEW Q3）。
- 古典/翻唱/再版：翻唱 = 同 Work 不同 Recording；再版 = 同 Recording 不同 Release。

#### Recording（一次具体录音/演绎）
- 责任：一次录音事件的身份；`title`、`duration_ms?`、`recording_year?` + 精度、`isrc?`（非唯一索引，ISRC 可复用/错配，只作证据）。
- 关系：Recording ↔ Work **N:M**（经 `recording_works`，`work_id` 可空 = 占位槽：该 position 确有作品但尚未识别；无 `recording_works` 行才是暂无作品链接信息（默认 unknown），详见 SQLITE §6；R4）；Recording N:M Artist（未来 `recording_artists`，role=performer/conductor/ensemble…）；Recording N:M Release（经 `release_tracks`）。

#### Track / ReleaseTrack（发行版上的曲目位置）
- 责任：某 Release 上第几碟第几首；`disc_number`（默认 1）、`position`、`title?`（该发行上的曲目题名，可不同于 Recording 名）、`recording_id?`（**可空 = 录音映射待确认**）、`duration_ms?`。
- 唯一性：`UNIQUE(release_id, disc_number, position)`（位置唯一，不约束内容）。
- 多碟：disc_number 表达；单曲/EP：就是 track 数少的 Release，不需要特殊类型。
- **禁止把 `Release → CollectionItem → File` 写成强制链式一对一**：Release 1:N Item，Item 1:N File，Track 属于 Release 而非 Item；同一 Release 的两件实体共享同一套 Track 定义。

#### File（数字文件）
- 责任：文件定位、哈希、用途、来源、完整性状态。**文件数 ≠ 唱片数**。
- 关键字段：`collection_item_id`（NOT NULL, RESTRICT）、`storage_root`（逻辑根标识，如 `library`/`inbox`，实际路径由配置映射）、`relative_path`、`sha256?`、`bytes?`、`role`（rip/download/artwork/cue/log/other）、`is_audio`（0/1）、`verification_status`（unverified/verified/mismatch）。
- 归属规则（ADR-005）：
  - 实体抓轨 + CUE + 封面 → 多行 File，全部挂**原实体 CollectionItem**，`role='rip'/'cue'/'artwork'`；不新建数字收藏。
  - 独立数字购买 → 挂 `kind='digital'` 的 CollectionItem，`role='download'`。
  - P0 设计为 **File N:1 Item（单一归属）**；"跨实例文件引用"（同一文件同时服务两件收藏）若未来确有需要，引入 `file_item_links` M:N 并迁移（备选见 REVIEW Q4）。当前产品场景（抓轨归属原实体、数字归属数字实例）单归属已足够，且计数语义最简单。
- 唯一性：`UNIQUE(collection_item_id, storage_root, relative_path)`；`sha256` 普通索引（同内容多文件合法）。
- 原件只读：File 表只记录事实，不提供改写原文件的 API；一切未来写入走 operations 状态机。

#### Acquisition / Derivation（候选概念的处理）
- 不单独建 `Acquisition` 表：取得事实内联在 CollectionItem（channel/date/price/currency）。
- 不单独建 `Derivation` 表：派生关系由 `files.role='rip'` + 归属的实体 Item 表达；若未来需要"抓轨批次/源盘证据"，再引入 `rip_sessions` 扩展表（预留，不在本稿冻结）。

#### Box / Tag / ItemTag / ItemBox（Slice 2 预留）
- Box：主题箱（可重叠归类）；Tag：多标签；Item 与两者均 N:M。
- `shelf_location`（物理位置）与 Box（主题归类）**严格分离**，已在 CollectionItem 内联物理位置。

#### Proposal / OperationLog（Slice 4 预留）
- Proposal：不可变计划（`plan_hash` UNIQUE、payload、status 状态机 draft→approved→staged→verified→committed/aborted/failed、审批人与时间）。
- OperationLog：追加式步骤审计（proposal_id、step、输入输出摘要、actor、时间、错误、恢复状态）。
- P0 不实现归档状态机；本稿仅确认领域边界：**DB 事务不横跨文件操作**，跨设备落盘用可恢复状态机协调（产品 §7）。

#### match_decisions / identity_merges（人工裁决审计，预留）
- 人工确认匹配、merge/split 的裁决记录表；P0 不建，但 §6 的规则自 P0 起即约束服务层行为。
- **例外（R5）**：P0 身份关联（LinkExternalIdentity）的人工裁决已落追加式 `identity_decisions`（§5.3），不待 match_decisions。

### 3.3 ERD（P0 实线 = 真实 FK；虚线语义 = 多态应用层约束）

```mermaid
erDiagram
    artists ||--o{ artist_aliases : "1:N CASCADE"
    artists ||--o{ release_artists : "N:M via credit (RESTRICT)"
    releases ||--o{ release_artists : "1:N CASCADE"
    releases ||--o{ collection_items : "1:N RESTRICT"
    artists ||..o{ display_preferences : "polymorphic (app-enforced)"
    artists ||..o{ display_preference_history : "via preference"
    releases ||..o{ external_identities : "polymorphic (app-enforced)"
    artists ||..o{ external_identities : "polymorphic (app-enforced)"
    releases ||..o{ source_metadata : "polymorphic append-only"
    artists ||..o{ source_metadata : "polymorphic append-only"
    collection_items ||..o{ idempotency_keys : "scope=AcquireCollectionItem"
```

未来扩展图谱（设计预留，P0 不建）：

```mermaid
erDiagram
    works }o--o{ recordings : "recording_works N:M (work_id NULL = placeholder slot)"
    works ||--o{ works : "parent_work_id (optional hierarchy)"
    recordings ||--o{ release_tracks : "1:N (recording_id nullable)"
    releases ||--o{ release_tracks : "1:N CASCADE"
    recordings }o--o{ artists : "recording_artists"
    collection_items ||--o{ files : "1:N RESTRICT (single owner)"
    collection_items }o--o{ tags : "item_tags"
    collection_items }o--o{ boxes : "item_boxes"
    proposals ||--o{ operation_logs : "1:N append-only"
```

### 3.4 关系速查表（方向 / 基数 / 可空 / 删除 / 阶段）

| 关系 | 方向与基数 | 可空性 | ON DELETE | 阶段 |
| --- | --- | --- | --- | --- |
| Artist→Alias | 1:N | alias 必填 | CASCADE | P0 |
| Release↔Artist（release_artists） | N:M | credited_name 必填 | release CASCADE / artist RESTRICT | P0 |
| Release→CollectionItem | 1:N | release_id 必填 | RESTRICT | P0 |
| Artist→DisplayPreference | 1:N（多态，触发器校验） | value 必填 | 偏好/历史禁物理删（R1） | P0 |
| 任意实体→ExternalIdentity | 1:N（多态） | external_id 必填 | 映射 superseded，不物理删 | P0 |
| 任意实体→SourceMetadata | 1:N（多态） | payload 必填 | 禁止删除（触发器） | P0 |
| Work↔Recording（recording_works） | N:M | work_id 可空（NULL = 占位槽：作品未识别；无行 = 暂无链接信息） | recording CASCADE / work RESTRICT | 设计预留（R4） |
| Recording↔Release（release_tracks） | N:M | recording_id 可空（unknown） | release CASCADE / recording RESTRICT | 设计预留 |
| Work→Work（层级） | 自引用 1:N | parent 可空 | SET NULL | 待 Owner 决定 |
| CollectionItem→File | 1:N | item 必填 | RESTRICT | Slice 3 |
| Item↔Tag / Item↔Box | N:M | — | CASCADE（关联行） | Slice 2 |
| Proposal→OperationLog | 1:N | — | RESTRICT（审计不可删） | Slice 4 |

## 4. 生命周期与状态

- **Release**：`pending_confirmation`（版次/线索不全，可暂存）→ `confirmed`（人工确认线索充分）。状态迁移必须人工触发并留痕；不允许服务自动把 pending 改 confirmed。
- **CollectionItem**：P0 无复杂状态；`kind` 创建后不可变（实体抓轨不改变 kind，也不生成新 item）。未来归档状态属于 Proposal/Operation，不在 Item 上叠加。
- **ExternalIdentity**：`active` → `superseded`（外部修订/废止，保留旧行 + `superseded_by`）或 `conflict`（一对多冲突，待人工）。内部实体 id 永不因外部变化而改变。
- **DisplayPreference**：当前值可更新（乐观锁），每次变更追加 history；来源署名（`credited_name`、`source_credit` 别名、source_metadata）永不被偏好覆盖。
- **File（未来）**：`unverified` → `verified` / `mismatch`；校验失败即停止，不静默覆盖。
- **Artist / Release / CollectionItem（R1/R3）**：被署名/收藏引用 RESTRICT；被证据/映射/偏好引用时删除保护触发器拒绝。P0 无物理删除入口。
- **DisplayPreference（R1/R5）**：当前值可更新（乐观锁），设置偏好同步递增所属 Artist.version（同事务）；偏好与历史均不可物理删除，未来停用走软标记。

## 5. 身份、来源与匹配规则

### 5.1 三种信息严格分离（产品 §6.1）

| 层 | 存储 | 可变性 |
| --- | --- | --- |
| Identity | `artists`/`releases`/… 的内部 UUID 行 | 身份不可变；merge/split 走审计 |
| SourceMetadata | `source_metadata` 追加式快照（provider、payload_json 原文、content_hash、fetched_at） | **只增不改不删**（DB 触发器强制） |
| DisplayPreference | `display_preferences` + history | 用户可改，留裁决历史；偏好与历史不可物理删（R1） |

示例："陶喆"是 Artist 的 display_name 偏好；发行署名 `David Tao` 保留在 `release_artists.credited_name` 与 `artist_aliases(kind='source_credit')`；MusicBrainz ID 只是 `external_identities` 映射，不是主键。

### 5.2 外部 ID 映射（ADR-004 / ADR-007）

- `external_identities(provider, entity_type, external_id)` 仅对 **status='active'** 建部分唯一索引：同一外部 ID 同一时刻只能主动映射到一个内部实体。
- 历史行（superseded/conflict）保留，带 `first_seen_at`、`last_verified_at`、`superseded_by`、证据引用 → 外部修订/废止/一对多冲突都有变更轨迹（场景 7）。
- **条码不是稳定外部身份**：`provider='barcode'` 被 CHECK 禁止进入映射表。条码存 `releases.barcode`（非唯一索引）+ source_metadata 证据；同条码多压制 → 多候选 → `unknown`/人工（场景 6）。Discogs release id、MBID 等稳定 provider ID 才进映射表。
- 多态引用（entity_type + entity_id）无法用单一 FK 表达 → **SQLite 触发器写入时校验**（插入/更新校验 entity 存在、父实体删除校验无引用，R3 方案 B）+ 审计查询兜底（SQLITE §4.9），ADR-003 记录取舍。

### 5.3 匹配等级与裁决

候选关系等级（与产品一致）：`same_release`、`same_recording`、`same_work`、`related_artist`、`no_match`、`unknown`。

- 返回候选必须带：来源 provider、用于比对的字段、证据快照引用、冲突原因。
- **置信度只是证据提示，不是自动事实裁决**；任何等级都不自动确认。
- 禁止仅凭"同艺人+同标题""同作品""相似封面"断定同一发行/压制。
- `unknown` 是合法结果：证据不足时保留独立记录 + `needs_human=true`，不强行合并、不伪造成功。
- 人工确认写入 `match_decisions`（预留表）；P0 的 `LinkExternalIdentity` 即最小人工确认入口，必须带理由并留审计。**P0 裁决落追加式 `identity_decisions`（R5）**：字段 external_identity_id、action(link/supersede/conflict_resolve)、provider、entity_type、external_id、internal_id、reason(必填)、decided_by、decided_at、证据引用；与映射变更同事务，禁改删。

### 5.4 merge / split（P0 不实现，原则先行）

- **merge**：不删除被并实体行；将其 external_identities 置 superseded 并指向幸存实体， aliases/证据保留，写 identity_merges 审计（谁、何时、依据哪些证据、plan_hash）。
- **split**：逆操作同样只改映射与审计，原始证据快照永不删除；被误并期间产生的收藏引用需人工逐条复核后重挂。
- P0 服务层不提供 merge/split API；若发生误合并，按 REVIEW Q7 的人工流程处理（Owner 批准后由后续卡实现工具）。P0 身份关联裁决已落 identity_decisions（R5）。

## 6. 幂等与并发（ADR-009 / ADR-010）

- 所有创建类写操作（CreateArtist / CreateRelease / AcquireCollectionItem）接受可选 `idempotency_key`；作用域 = 操作名。
- `idempotency_keys(scope, key)` PK；`request_hash` = 规范化请求 JSON 的 SHA-256（不含 key 本身）。
- **只持久化 completed 结果**（R2）：幂等行与业务行同一 SQLite 事务原子提交，崩溃/回滚后两者皆不存在，故无 in_progress/failed 持久状态，删除不可达的"接管 in_progress"分支。
- 同键同摘要 → 重放缓存响应，不新建行；同键不同摘要 → `IDEMPOTENCY_CONFLICT`；并发同键由 `BEGIN IMMEDIATE` 串行化 + 锁内复查处理（SQLITE §4.7 伪代码与故障注入测试）。
- 乐观锁：可变聚合根（artists/releases/collection_items）带 `version`；`UPDATE … WHERE id=? AND version=?`，影响 0 行 → `CONFLICT`。理由：单用户但 CLI / 未来 HTTP / Agent 可能并发。
- 事务范围：单命令单事务；读统计用只读事务保证一致快照；**事务内不做文件 I/O**。

## 7. ADR 汇总

| ADR | 决定 | 备选与取舍 |
| --- | --- | --- |
| 001 | 内部 PK = UUID v4 TEXT，Go crypto/rand 生成 | ULID（时间有序，需自实现/依赖）；INTEGER（省空间，合并易冲突）→ REVIEW Q2 |
| 002 | P0 建表 = artists, artist_aliases, releases, release_artists, collection_items, display_preferences, display_preference_history, external_identities, source_metadata, identity_decisions(R5), idempotency_keys, schema_migrations（12 表，按物理 CREATE TABLE 计数，含 schema_migrations 与独立的 display_preference_history）；Work/Recording/Track/File/Box/Tag/Proposal 只设计不建 | 更激进最小化（连证据/裁决表也推迟）会破坏"来源事实分离/可审计"不变量 → REVIEW Q1 |
| 003 | 证据/偏好/映射表用多态 (entity_type, entity_id) + **SQLite 触发器写入时校验**（R3 方案 B）+ 审计查询兜底 | A 每实体专表（FK 最强但表数×3）；C 仅应用层+事后审计（无法阻止孤儿）→ REVIEW Q6 |
| 004 | 条码是证据不是身份：存 releases.barcode 非唯一 + source_metadata；禁止进 external_identities | 条码当唯一外部 ID 会错误合并不同压制 |
| 005 | File 单一归属 N:1 Item；跨实例共享留待 file_item_links M:N 扩展 | M:N 现在就建会复杂化计数与删除语义 → REVIEW Q4 |
| 006 | Work/Recording/Track P0 不建表；Recording↔Work 预留 N:M recording_works（R4，不冻结 1:N） | P0 就建会超出产品 Slice 1 且诱使抢跑；冻结错误基数会阻碍组曲/medley → REVIEW Q3 |
| 007 | external_identities 部分唯一索引（仅 active），历史行保留 | 全量唯一会让外部修订无法留痕 |
| 008 | source_metadata / preference_history / identity_decisions / operation_logs 追加式，DB 触发器禁止 UPDATE/DELETE；偏好/映射禁物理删（R1） | 仅靠应用约定容易被未来代码破坏；CASCADE 删偏好会连带丢历史 |
| 009 | 聚合根乐观锁 version 字段 | 悲观锁/串行化在单用户场景过度 |
| 010 | 幂等记录与业务写入同事务，仅持久化 completed（R2） | 两事务/持久 in_progress 会留下不可达恢复分支；原子提交后崩溃即两者皆无 |
| 011 | 审计/证据/偏好/映射不可物理删除；偏好历史 FK RESTRICT（R1） | 个人收藏长期可追溯；删除偏好不得连带丢失历史 |

## 8. 给评审的同步建议（不在本卡执行）

- `docs/ARCHITECTURE.md`：批准后将 §3 关系表、ADR-001/002/004/005 摘要同步进去，并把"待 DEV-003 决定"清单替换为已批准/仍待决两栏。
- `AGENTS.md`：建议追加"证据表只增不改不删""外部 ID 不作主键""条码不作唯一身份"三条红线（待 Owner 批准）。
- `docs/PRODUCT.md`：本稿未发现与 v0.5 基线的实质冲突；无需改动。
