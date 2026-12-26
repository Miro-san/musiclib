# 架构边界（Core vs 外挂、Core 防肿）& R-01 收藏口径 & R-02 版本身份边界｜合并设计讨论稿

- **状态**：**讨论稿 v0.2（未批准）**——只做设计提案，**不是产品规则**；待 Owner 与 Copilot 讨论后由 Owner 拍板
- **日期**：2026-12-26
- **作者**：Leader（Hermes）
- **范围**：合并三类问题供一次讨论——①架构边界：R-01/R-02 属核心还是外挂、Core 会不会太肿；②未决风险 R-01（收藏口径）；③未决风险 R-02（版本身份边界）及 R-003b 前置决策。**不改** `docs/PRODUCT.md`、**不改** `docs/ARCHITECTURE.md`、**不改** `docs/design/REAL-LOOP-DECISIONS.md` 风险登记、不写代码/DDL/迁移、不启动 R-003b/R-004/R-005/DEV-006
- **依据**：`docs/PRODUCT.md` v0.5 §1.1、§1.2、§3.1–3.2、§5、§6.1–6.2、§7；`docs/ARCHITECTURE.md`；`001_initial.sql` 当前 schema；R-001/R-002/R-003a 已合并实现与限制；当前 `main` 代码规模；Miro 15:14 / 15:50 / 16:27 邮件
- **一句话结论**：
  - **架构**：R-01/R-02 是**核心领域规则**（账本语义），不是外挂；外挂只做无状态工具与候选/证据来源。当前 core 并不肿（非测试 1,641 行、无 storage/adapters 依赖），但 `summary.go`/`ShellQuote` 这类展示代码不应再往 core 加；建议模块化单体 + 四层职责 + 三条防肿规则，R-003b 前先定边界，代码整理另开小卡。
  - **R-01**：阶段采用“**归档流程不自动创建收藏件**”；独立取得的数字收藏必须人工显式认领后才建 `collection_items(kind=digital)`；实体抓轨只作为实体件的衍生文件组；目标模型采用双轨显式关联（Slice 3）。
  - **R-02**：**本地证据匹配只产生候选与人工选择入口**；版次关联/新建必须经人工批准并写入追加式审计；本地新建 Release 一律 `pending_confirmation`；选择候选 ≠ 确认压片版次。

---

## 1. 现状事实（设计边界）

### 1.1 PRODUCT v0.5 已有规则（不得改写）

- `Release`：某一具体发行版本（版本、厂牌、目录号、年代、地区等线索）；版次不明可暂存待确认；**不允许因为标题相同就合并**（§3.1）。
- `CollectionItem`：一次拥有/取得的收藏实例；实体同版买两张是两件；**实体唱片抓成 FLAC 不会自动产生另一件独立取得的数字收藏**（§3.1）。
- `File`：实际数字文件；可属于实体生成的衍生副本，也可关联独立取得的数字收藏；**文件数量不等于唱片数量**（§3.1）。
- 统计口径（§3.2）：实体件数 = `kind=physical` 的收藏件数；发行版本数 = 已关联收藏的不同 `Release` 内部 ID 数；数字收藏数 = 独立获取的数字收藏实例/版本（排除实体抓轨重复计数）；文件数 = 音频用途 `File` 数；待归档数单列。**数字收藏去重关键与状态粒度由 DEV-003 进一步冻结**（§3.2 末）。
- 匹配（§6.2）：关系等级 `same_release`/`same_recording`/`same_work`/`related_artist`/`no_match`/`unknown`；保留来源/比对字段/冲突原因；`unknown` 合法；**不能仅凭同艺人+同标题或相似封面自动断定同一发行/压制版本**；有疑义保留独立记录并人工确认。
- 归档合同（§7）：Plan/Approve/Stage/Verify/Commit/Audit；人工批准绑定不可变 `plan_hash`；外部改动/校验失败/冲突时禁止静默覆盖或自动推测下一步。
- 原则与架构（§1.1 / §1.2 / `ARCHITECTURE.md`）：Core 自研并自己维护收藏事实、实体身份、个人词典、匹配裁决、分类与操作状态；外部 API/开源工具只能通过 Adapter 提供候选或技术能力，不能成为收藏账本的事实来源；Go 模块化单体、SQLite 唯一账本、不采用微服务。

### 1.2 当前 schema 与已实现行为

- `collection_items`：`id, release_id NOT NULL, kind IN ('physical','digital'), acquisition_channel, acquired_on, price_cents, currency, condition, shelf_location, notes, version, created_at, updated_at`；注释明确“抓轨不产生本表行（服务层保证）；kind 创建后不可变”。
- `releases`：已有 `title, label, catalog_number, barcode, release_year, year_precision IN ('exact','circa','decade','unknown'), release_date_text, country, format, status IN ('confirmed','pending_confirmation'), notes, version` 等字段；无 UNIQUE(title/artist/barcode)。
- `identity_decisions` 仅用于 `external_identities`（provider+external_id 的 link/supersede/conflict_resolve，追加式），**没有适用本地版次裁决的结构**。
- 当前没有 `File`/文件组/实体衍生关系表；没有版次裁决审计表。
- R-002/R-003a 只读匹配：`Catalog.LookupRelease` 仅取 `id,title,release_year,status`（由 album 标题 + 唯一匹配 artist 关联）；**未读取 schema 已有的 label/catalog_number/barcode/country/format/year_precision**；无 MusicBrainz/外部证据。
- R-002/R-003a 版次规则：唯一候选且本地年份==`release_year`(>0) 且 `status != pending_confirmation` → 提案中显示 confirmed；否则 `needs_review` 留候选；`--choose-release <id>` 仅接受候选内 ID、拒绝 `pending_confirmation`，记录 `ReleaseSelection{mode:manual, release_id, candidate_count, basis}` 并改变 `request_hash`；年份不一致允许人工选择并在依据中标注“人工覆盖”；**选择不等于确认压片版次细节**；R-003a 不写库、apply 不复查目录库。

### 1.3 当前代码分层与体量事实（main `fed2994` 核对）

- `internal/core` 非测试代码约 **1,641 行**：`proposal.go` 1,045、`summary.go` 332、`scan.go` 225、`target.go` 39；**不 import 任何 `internal/storage` 或 `internal/adapters` 包**，仅 Go 标准库。
- `internal/app` 非测试代码约 **618 行**（`plan.go` 349、`apply.go` 247、`common.go` 22），负责 CLI 流程与安全检查；`internal/storage`、`internal/adapters` 各自独立，依赖方向目前干净。
- 体量判断：**现在不肿**。需要提前防的趋势：①`summary.go`（`RenderPlanSummary`/`CleanText`）与 `ShellQuote` 是展示/CLI 文本逻辑，却放在 core；②`proposal.go` 已超 1,000 行，若继续把文件、计数、版次审计都塞进同一包，会变成“工具箱”。

### 1.4 不可越过的红线（Miro 16:27 等）

- R-003b 真正写库前**必须在写入事务内重新复核目录库**；R-003a 的批准不得外推到任何写入阶段。
- R-003b/R-004/R-005/DEV-006 仍未授权；R-01/R-02 在 Owner 拍板前保持原状；本地证据匹配不得自动认领具体版次。
- 不自动创建/覆盖/修改原始文件；数字/实体计数不得虚增；幂等与审计必须可验证。

---

## 2. 架构边界问题：Core 领域核心 vs 外挂组件，及 Core 防肿

### 2.1 R-01/R-02 是核心还是外挂？

**判断：R-01/R-02 的规则属于核心领域（必须自己维护），不是外挂。**

- 它们决定“什么是收藏件、什么算数字收藏、怎么计数、什么算同一版次、谁能确认版次”——这些都是**账本事实与人工裁决**。PRODUCT §1.1 明确要求 Core 自己维护这些；外部工具/AI 只能提供候选与证据。把 R-01/R-02 放到外挂程序，会让多个工具各自决定计数/身份，直接破坏“SQLite 唯一权威账本”和“证据不等于事实”。
- **适合外挂（Adapter/plugin 式可替换组件）**：
  - 技术工具：`ffprobe`/`ffmpeg`、本地文件系统访问、条码/OCR/音频指纹/播放器（Navidrome/Roon）集成；
  - 候选与证据来源：MusicBrainz、Discogs、将来的 AI 识别/淘碟建议。
  - 共同合同：**只读/只返回候选、证据或文件能力；不改账本、不决定计数、不做版次确认/审批**；离线或缺席时核心流程仍可运行（`unknown`/无候选合法）。
- 唯一可作为“外挂”的边界是**无状态能力**；凡涉及“记住并裁决收藏事实”的，必须在 Core 账本内。

### 2.2 建议的职责矩阵（模块化单体，不拆微服务）

| 层 | 负责 | 不负责 / 禁止 |
| --- | --- | --- |
| `internal/core`（纯领域规则） | R-01 计数不变量与纯函数（如从状态计算统计、文件组/收藏件归属校验）；R-02 本地证据/状态边界判定（候选、选择、确认、待确认规则）；领域类型与稳定的关系等级 | SQLite/迁移/事务、文件 IO/网络、ffprobe/ffmpeg、外部 API、中文摘要/Shell 引用/CLI 参数解析 |
| `internal/app`（应用服务/编排） | `plan`/`apply` 流程编排；审批摘要与错误提示文案、Shell 引用；未来的“认领数字收藏 / 确认版次”工作流；把领域规则与 storage 接口组合起来 | 直接写 SQL、直接调 ffprobe、在展示层重新定义业务规则 |
| `internal/storage`（账本） | `001_initial.sql` 及未来 `file_sets`/`files`/`release_identity_decisions` 等 DDL/迁移；事务、幂等（`RunIdempotent`）、只读查询/投影；持久化约束（外键/CHECK/追加式触发器） | 把“算不算收藏/是否版次确认”偷偷写进 SQL 而不在 core 有对应规则；依赖 app/core 的反向调用 |
| `internal/adapters`（外挂） | `ffprobe` 只读探测、`localfs` 只读扫描/哈希/归档目标复核；未来 MusicBrainz/Discogs/扫码/OCR/AI/Navidrome/Roon 适配器；只返回候选、证据、文件/工具结果 | 修改账本或原始文件；自动确认版次；决定收藏计数；成为唯一事实来源 |

**R-01/R-02 具体落位（未来实施时）**：
- 规则与判定：`internal/core`（小体量纯函数/状态校验，不把 SQL 或外部调用带进来）
- 新表/迁移/查询/审计：`internal/storage`（`file_sets`、`files`、`release_identity_decisions`；当前只提案，不建）
- 选择候选/确认版次/认领数字收藏/提示摘要：`internal/app`（审批摘要继续绑定 `request_hash`）
- 外部元数据/匹配建议：`internal/adapters`（只给候选与证据；不改变核心规则）

### 2.3 防肿的三条硬规则（建议经 Owner 批准后补进 `docs/ARCHITECTURE.md`）

1. **依赖与 IO 红线**：`internal/core` 禁止 import `internal/storage`/`internal/adapters`；禁止文件/网络/数据库 IO；仅标准库纯计算。可用 `go list` 依赖检查测试作为门禁（当前已满足）。
2. **体量阈值与子域拆分**：core 单包超过约 2,000–3,000 行（非测试）就按子域拆成子包（如 `core/catalog`、`core/identity`、`core/collection`、`core/archive`），仍在同一 Go 模块与同一 SQLite 账本内，**不拆微服务**。
3. **展示归 app**：中文摘要、Shell 命令提示、错误文案、CLI 参数/退出码映射属于 app/展示层，不再往 core 加；`summary.go`/`ShellQuote` 可作为后续独立小重构迁移到 `internal/app`（需单独任务卡，不在本轮擅改已合并代码）。

补充建议（第 4 条，可一并写进架构文档）：**Adapter 合同 = 只读候选/证据**；新增外部源只加 Adapter 与审批 UX，不改变 R-01 计数和 R-02 身份规则；外部候选永远不能自动升级为 confirmed 或自动创建收藏件。

### 2.4 架构方案选项

| 方案 | 内容 | 优点 | 代价 | 建议 |
| --- | --- | --- | --- | --- |
| **架构-1（推荐）** | 先把边界规则与本稿一起定下来（不改基线文档，待 Owner 批准后再补 ARCHITECTURE）；R-003b 前不搬代码；之后另开小卡把 `summary.go`/`ShellQuote` 迁到 app，再按阈值拆 core 子包 | 改动小、不阻塞讨论；边界先清晰，后续 R-01/R-02 实现按职责落位 | 短期 core 仍有展示代码；靠约定与评审守边界 | ✅ |
| 架构-2（提前拆） | R-003b 开始前就完成 core 子包拆分 + 展示代码迁移到 app | 结构最干净 | 改动已合并代码、需独立任务卡/回归门禁，讨论前成本偏高 | 可延后作为单独任务 |
| 架构-3（不推荐） | 把 R-01 文件/归档关联做成外挂程序或插件，只把结果同步回账本 | 表面上 core 更小 | 绕过唯一账本/审批/审计/幂等；两个事实来源；违背 PRODUCT §1.1 | ❌ |

### 2.5 架构待讨论问题（Arch-Q）

- **Arch-Q1（归属）**：是否同意 R-01/R-02 属核心领域规则（core 规则 + app 编排 + storage 账本/DDL + adapters 外挂），不把 R-01 归档/文件关联做成外挂插件？
- **Arch-Q2（防肿规则）**：是否同意三条硬规则——core 禁 storage/adapters 与 IO 依赖（门禁测试）；core 单包 2,000–3,000 行阈值按子域拆包（不微服务）；摘要/Shell/CLI 文案归 app？是否同意补进 `docs/ARCHITECTURE.md`（需 Owner 批准改基线文档）？
- **Arch-Q3（时机）**：选架构-1（先定边界、展示代码迁移/拆包另开小卡）还是架构-2（R-003b 前先拆）？
- **Arch-Q4（外挂合同）**：是否确认未来外部源/AI/扫码/播放器适配器统一只读合同——只返回候选/证据/工具结果，不写账本、不自动确认版次/建收藏件？
- **Arch-Q5（范围）**：`summary.go`/`ShellQuote` 迁到 app 是否作为后续独立小卡（本轮只记录建议、不改已合并 R-003a 代码）？

---

## 3. R-01 收藏口径设计（数字文件 / 实体抓轨 / 实体收藏件）

### 3.1 核心不变量（建议先确立，再谈表结构）

1. **收藏件（CollectionItem）只由“一次独立拥有/取得”产生**：实体购买/获赠一件 = 一条 physical；独立购买/取得数字版 = 一条 digital（须人工显式认领）；**文件出现、复制、归档、备份都不会自动产生收藏件**。
2. **实体抓轨/扫描是实体件的衍生资产**：不创建 digital 收藏件，不计入数字收藏数；文件组必须可追溯到具体实体收藏件（或先标为“未认领归档”）。
3. **文件 ≠ 唱片**：文件单独计数（音频用途 File 数），不作为任何收藏计数的依据；封面/歌词/其他附件单列。
4. **未认领的本地归档不计入收藏**：可以归档、校验、后续认领，但在认领前 `physical_count/digital_count/release_count` 都不增加。
5. **同一 Release 可同时有实体件与独立数字件**：各自计数；`release_count` 按不同 Release 去重后只算 1。

### 3.2 方案选项

| 方面 | **方案 A：双轨显式关联**（实体件 ↔ 衍生文件组；数字件 ↔ 独立数字文件组） | **方案 B：归档不建收藏件（阶段最保守）** | **方案 C：归档即建 digital 收藏件** |
| --- | --- | --- | --- |
| 实体抓轨 | 衍生文件组 `origin=physical_derivative` 关联具体 physical CollectionItem；不建新件 | 同 A 的关系模型后续再做；当前归档只标 `unclaimed`，不建件 | 不建件或需额外 derivative 种类（需改 schema/语义） |
| 独立数字取得 | 人工显式“认领数字收藏” → 建 digital CollectionItem + 独立数字文件组 | 先只做未认领归档；认领入口后续提供（需要时再建 digital 件） | 归档即自动建 digital 件（**违反“独立取得”与人工裁决原则**） |
| 重复下载/备份/多副本 | 归属同一 digital 件或同一文件组，不加件；文件可多副本 | 不加件 | 可能按每次归档重复建件，计数失真 |
| 归档与收藏耦合 | 归档动作**不**自动建件，但可携带 `collection_item_id`（人工选的实体件/已认领数字件） | 归档与收藏完全解耦；认领是独立动作 | 强耦合、自动认领 |
| 风险 | 需在 Slice 3 加文件组/关联表；认领 UI/交互需设计 | 独立数字购买者暂时无法计入数字收藏（可后补） | 直接违反 §3.1/§3.2，不建议 |
| 适合阶段 | Slice 3 正式模型 | **当前 R-003b/R-004 可先落地的最小口径** | 不采用 |

### 3.3 推荐：阶段用 B（不自动建件），目标模型采用 A 的双轨关系

**R-01 推荐决策（供 Owner 选择/修订）**
- **现在（R-003b/R-004/R-005 阶段）采用 B + A 的语义预留**：
  - `apply --approve` / 归档流程**永不创建 `collection_items`**（无论 physical 还是 digital）。
  - R-003b 的最小写入集合仅限“人工批准后写入目录实体”：`artists` / `releases` / `release_artists`（具体是否写、写哪些仍待 R-003b 单独授权）。
  - 归档生成的文件集只记录为“未认领本地归档”（`origin=unclaimed`，不绑定收藏件）；文件记录可以随 R-004 设计引入，但不得触发任何收藏计数。
  - “认领数字收藏/绑定实体收藏件”作为后续显式动作（Slice 3 或 P1 扫码/认领流程），一次认领才建一条 `collection_items`。
- **目标模型（Slice 3 设计草案，现在不做 DDL）**：
  - `collection_items` 表结构不变（`kind` physical/digital 创建后不可变）。
  - 新增 `file_sets`（文件组）：`id, origin IN ('independent_digital','physical_derivative','unclaimed'), collection_item_id NULL, derived_from_item_id NULL, release_id NULL, archive_root, created_at, ...`；约束：`physical_derivative` 必须有 `derived_from_item_id` 且指向 `kind=physical`；`independent_digital` 必须有 `collection_item_id` 且指向 `kind=digital`；`unclaimed` 两者皆 NULL。
  - 新增 `files`/`file_assets`：`id, file_set_id, storage_root, relative_path, sha256, size_bytes, media_kind IN ('audio','cover','other'), ...`；文件数只计 `media_kind='audio'`（备份副本/排除文件另标，不混入）。
  - 认领不自动发生：独立数字取得必须由人工通过显式动作完成（并记录幂等键、来源/渠道可选填 `acquisition_channel`/`acquired_on`）；系统只提供候选与警告（同一 Release 已有 digital 件时提示，不自动禁止，二次确认可建多件）。

### 3.4 计数规则（建议写清，供测试数据验收）

| 指标 | 规则（基于 B + A 预留） |
| --- | --- |
| 实体件数 | `COUNT(collection_items WHERE kind='physical')`；同版两张各算 1 |
| 数字收藏数 | `COUNT(collection_items WHERE kind='digital')`；只有显式认领才产生；实体抓轨、备份、重复下载不增加 |
| 发行版本数 | 已关联收藏（任一 kind 的 `collection_items.release_id`）的不同 Release ID 数；**未认领归档不计**；是否把关联到 `pending_confirmation` Release 的收藏件计入，待 Owner 定（见 R-01-Q3） |
| 文件数 | 已登记 `files` 中 `media_kind='audio'` 的条目数；不等于专辑数/收藏数 |
| 待归档数 | 单列为归档任务/未完成文件组状态，不与文件数/收藏件混算 |

### 3.5 边界案例（每个都应成为未来测试数据）

| 场景 | 实体件 | 数字收藏件 | 文件组 | 计数变化 |
| --- | --- | --- | --- | --- |
| 只有一张实体碟 + 抓轨归档 | +1 physical | 0 | 1 个 physical_derivative（关联该实体件）或 unclaimed | 实体+1；数字+0；文件数按音频文件数；发行版本数 1 |
| 实体碟 + 独立购买 Bandcamp FLAC（人工认领） | +1 physical | +1 digital | physical_derivative + independent_digital 两组 | 实体 1、数字 1、Release 去重 1 |
| 同一实体版买两张 | +2 physical | 0 | 可分别衍生或共享 | 实体 2；Release 去重 1 |
| 同一数字专辑重复下载/多备份 | +1 digital（一次认领） | （不分次） | 同一独立文件组或多副本文件 | 数字仍 1；文件数按音频文件条数（备份可按策略不计/另标） |
| 未认领本地归档（只有文件） | 0 | 0 | unclaimed | 全部收藏计数 0；文件数计入档案文件（如启用文件计数） |
| 仅购买数字版未归档 | +1 digital（认领后） | — | 可有 0 个文件组 | 数字 1、Release 1、文件 0 |
| 同一 Release 的 physical rip 又出现独立数字线索 | 不自动加数字 | 需人工显式认领才 +1 digital | — | 未认领前数字不变 |

### 3.6 R-01 待 Owner/Copilot 拍板问题

- **R-01-Q1（模型选择）**：是否同意“归档流程不自动创建任何 `collection_items`”（方案 B），并采用双轨显式认领作为 Slice 3 目标模型（方案 A）？还是希望 R-003b/R-004 阶段就能显式认领数字收藏（会明显扩大范围）？
- **R-01-Q2（同一 Release 多个 digital 件）**：同一 Release 允许多个 digital CollectionItem 吗？（建议：允许，但必须人工二次确认；系统永不自动建件；幂等键防重试重复）
- **R-01-Q3（计数是否含待确认 Release）**：`发行版本数`/`数字收藏数` 是否包含关联到 `pending_confirmation` Release 的收藏件？建议：发行版本数按全部已关联（含待确认）并在 UI/统计另列“待确认版次”；或仅计 confirmed。需拍板。
- **R-01-Q4（实体抓轨关联时机）**：归档时是否必须（或允许稍后）指定关联的实体收藏件？建议：认领/归档时可选关联，未指定则 `unclaimed`；关联必须人工显式选择，不按标签自动猜。
- **R-01-Q5（文件计数范围）**：备份副本、专辑目录外文件、封面/歌词是否计入“文件数”？建议：仅音频用途且被账本登记的文件；备份/其他附件另计或不计。

---

## 4. R-02 版本身份边界设计（本地证据匹配 ≠ 具体版次）

### 4.1 问题复述与现状限制

- 当前 R-002/R-003a 已明确：标题+Artist+年份一致仅代表本地证据匹配；唯一候选+年份一致可显示 confirmed，但**不等于确认具体压片/地区/介质/再版**；同名不同版本一律 needs_review；`--choose-release` 记录人工选择但**不自动确认版次细节**；不凭文件夹名认版。
- 现状缺口：①候选证据字段不足（只看标题/年份/状态，schema 已有 label/catalog/barcode/country/format 未读）；②无“人工确认版次/新建本地 Release”的持久审计；`identity_decisions` 不可复用；③`pending_confirmation` 候选不可选但也没有“如何正式确认”的入口；④R-003b 若写库，需要明确“选中候选/新建 Release”在事务内如何复核与记录；⑤无外部源（MusicBrainz 等）预留证据记录方式。

### 4.2 身份结论分层（建议用户可见语言）

1. **本地证据匹配（仅候选）**：`候选列表`，每条带证据字段与差异；本地证据 = 本地标签（Album/Artist/Year 或 Date 解析年；**不使用文件夹名**）；不对外宣称“确认版次”。
2. **人工选择候选（Edition selected by human, evidence shown）**：用户在候选中显式选择一条（`--choose-release <id>` 或未来认领界面）；记录选择依据（候选 ID、标题、年份、状态、本地年份差异等）；**仍不声称已核实全部版次细节**，除非同时提供强证据（条码/目录号等）。
3. **人工确认版次（Edition confirmed by human with evidence）**：人工明确声明“这批文件/这件收藏属于该 Release”，可附理由/条码/目录号等；仅此状态可在账本中视为该具体版次；发生争议保留独立记录（PRODUCT §6.2）。
4. **新建本地 Release（pending_confirmation）**：无候选或用户判定现有候选都不匹配时，经人工批准可新建 Release；**本地标签不足以确认版次 → 创建为 `pending_confirmation`**（title=Album；release_year=本地年若可解析；year_precision 建议 `unknown`；label/catalog/barcode/country/format 留空）；后续有更强证据再人工确认/补充，升级需审计，不覆盖历史。
5. **未知/无匹配**：`unknown`/`no_match` 合法；保留独立记录；不因同名自动合并。

### 4.3 证据字段与展示（建议）

- 候选卡片/摘要/JSON 应展示（只读当前库已有值，不猜测）：
  - 候选：`release.id、title、release_year（+year_precision）、status、label、catalog_number、barcode、country、format、credited artists（release_artists.credited_name）、notes 摘要`；缺字段显示“未记录”。
  - 本地证据：Album 标签、Artist 标签、本地年份/日期原文、是否为大小写精确匹配；明确写“本地标签证据，不代表压片版次已确认”。
  - 差异/风险提示：本地年份与候选年份不一致、候选 `pending_confirmation`、同名多个候选、同候选有多个 artist 署名等。
- 需要扩展 `Catalog.LookupRelease` SELECT 读取 schema 已有字段（只读；不改表）；外部源字段（`source_metadata`/`external_identities`）留到联网阶段再接入，不改为自动认领。

### 4.4 交互与审计方案（供 Copilot 讨论）

**方案 1（推荐，保守且可审计）**：
- 保留 `--choose-release <id>` 作为“人工选择已有候选”的唯一入口，但收紧：
  - 仅接受当前候选列表内 ID；`pending_confirmation` 候选**不可选**（除非先通过单独的“确认/升级版次”动作，且该动作需强证据字段，留待 P1 扫码/认领或后续显式命令；本阶段不做自动升级）。
  - 本地年份与候选年份不一致时，要求额外显式标记（如 `--confirm-year-mismatch`，或 CLI 交互确认并写明理由），不能只靠默认提示；选择结果与理由进入提案与 `request_hash`。
- 新建本地 Release：在提案中展示“将新建 Release（标题/年份/状态=pending_confirmation/字段来源）”；**必须经 R-003b `apply --approve` 人工批准**才创建；不自动创建。
- 写入门禁：任何 Release 关联/新建只在 R-003b 写入事务内进行；**事务内重新读取目录库复核**候选仍存在、状态未变、无冲突（Miro 16:27 要求），再写入业务行 + 追加式审计。
- 新增追加式审计表（R-003b 前置 DDL 提案，**现在不建**）：`release_identity_decisions`（暂名）
  `id, decision IN ('select_existing','create_pending','confirm_edition','reject_candidate'), release_id NULL, candidate_ids_json, local_evidence_json, catalog_evidence_json, proposal_id, request_hash, reason, decided_by, decided_at`
  - 约束：append-only（禁止 UPDATE/DELETE 触发器）；不替代 `identity_decisions`（后者只服务外部身份链接）；成功决策与业务写入/幂等行同一事务提交；失败/回滚不留审计半条。
- 未来外部源接入：证据 JSON 可引用 `source_metadata`/`external_identities`，不自动把外部候选升级为 confirmed。

**方案 2（更严）**：只允许关联“证据完全一致”的候选（年份一致且 confirmed），否则只能新建 pending Release 或保持 unknown；人工选择也不允许覆盖年份差异。优点：最不可能误认；缺点：同专辑不同年份线索/数字重发等场景无法推进，易用性差。
**方案 3（更松，不推荐）**：选择候选即默认确认版次并允许 pending/year mismatch 无条件；违反 PRODUCT §6.2 与 Miro 14:40 限制。

### 4.5 R-02 待 Owner/Copilot 拍板问题

- **R-02-Q1（人工选择/确认的界限）**：是否接受“`--choose-release` 只表示人工选择候选，不等于确认压片版次；真正的版次确认需要带证据/理由的人工动作并在账本留审计”？确认动作首版放哪里（R-003b CLI 显式参数？还是暂不做，等 P1 扫码/认领界面）？
- **R-02-Q2（年份不一致覆盖）**：本地年份 ≠ 候选 release_year 时是否要求额外显式 `--confirm-year-mismatch`（推荐），还是保留当前“提示+记录人工覆盖”即可？
- **R-02-Q3（pending_confirmation）**：既有 `pending_confirmation` 候选是否保持不可选（推荐），并另设“确认/补证据”动作？是否允许 R-003b 中人工把 pending 升级为 confirmed（需理由+审计，不能静默）？
- **R-02-Q4（本地新建 Release 默认状态）**：本地标签新建的 Release 是否一律 `pending_confirmation`（推荐，title/year 来自本地、year_precision 建议 unknown），并等人工提供更强证据再升级？还是允许人工批准时直接 confirmed（需明确证据字段）？
- **R-02-Q5（审计表）**：是否同意 R-003b 前新增 append-only `release_identity_decisions` 表（名称/字段可在 R-003b 方案细化）？不允许复用 `identity_decisions` 处理本地裁决。
- **R-02-Q6（发行版本数口径）**：同 R-01-Q3——是否把关联到 pending_confirmation Release 的收藏计入发行版本数，还是单列“待确认版次”？

---

## 5. 两风险交互与 R-003b 范围建议

- **交互点**：数字认领（R-01）最终也要引用一个 Release；若该 Release 是本地新建 `pending_confirmation`，允许收藏件关联到“待确认版次”属于 PRODUCT“版次不明可暂存待确认”的延伸——**但需要 Owner 明确**是否允许 CollectionItem 引用 pending Release，以及是否计入发行版本数（R-01-Q3 / R-02-Q6）。
- **R-003b 范围建议（仅建议，未授权）**：首版只做“人工批准后写目录实体”（artist/release/release_artists）+ 版次裁决审计（若 Owner 批准新增表/迁移），**不写 `collection_items`、不写文件表、不碰文件复制/标签**；写入前在事务内复核目录库；幂等/回滚用 DEV-005 `RunIdempotent`；本地新建 Release = `pending_confirmation`；人工选择既有 Release 需在摘要展示证据与差异并经 `--approve --confirm-hash`。
- **不改基线**：本稿不修改 `PRODUCT.md` §3/§6 或 `ARCHITECTURE.md`；若 Owner 选择与现行文字冲突的规则（例如允许自动建 digital 件或改变架构边界），需由 Owner 明确变更基线文档，不能由实现代劳。

---

## 6. 建议的讨论问题总表（架构 + R-01 + R-02，可直接发 Copilot）

**架构边界**
1. Arch-Q1：是否同意 R-01/R-02 属核心领域规则（core 规则 + app 编排 + storage 账本/DDL + adapters 外挂），不把 R-01 归档/文件关联做成外挂插件？
2. Arch-Q2：是否同意防肿三条硬规则（core 禁 storage/adapters 与 IO 依赖并设门禁；core 单包 2,000–3,000 行阈值拆子包；摘要/Shell/CLI 文案归 app），以及是否同意经 Owner 批准后补进 `docs/ARCHITECTURE.md`？
3. Arch-Q3：选架构-1（先定边界，展示代码迁移/拆包另开小卡）还是架构-2（R-003b 前先拆）？
4. Arch-Q4：未来外部元数据/AI/扫码/播放器适配器是否统一只读合同——只返回候选/证据/工具结果，不写账本、不自动确认版次/建收藏件？

**R-01 收藏口径**
5. 是否同意“归档/审批流程永不自动创建 `collection_items`；数字收藏只经人工显式认领；实体抓轨作为实体件的衍生文件组不计入数字收藏”（阶段 B → 目标 A）？同一 Release 是否允许多个 digital 件（需二次确认）？
6. 未认领归档、备份副本、封面/歌词是否计入文件数？发行版本数是否把关联 pending_confirmation Release 的收藏计入，还是单列？

**R-02 版本身份边界**
7. 是否接受“选择候选 ≠ 确认版次”；年份不一致是否必须额外显式确认标记？`pending_confirmation` 候选是否保持不可选，直到带证据的人工确认动作？
8. 本地新建 Release 是否一律 `pending_confirmation`（year_precision=unknown，字段只来自本地标签）？是否同意 R-003b 前新增 append-only `release_identity_decisions` 审计表（不复用 `identity_decisions`）？

**范围与决策权**
9. R-003b 首版写入范围是否收敛为“仅经批准写 artists/releases/release_artists + 版次裁决审计；不写 collection_items / 文件表”，且事务内重新复核目录库？
10. 上述各点中哪些必须 Owner 亲自拍板，哪些可在 Copilot 复核后按推荐默认执行？哪些需要先更新 `PRODUCT.md`/`ARCHITECTURE.md` 基线再实施？

---

## 7. 明确未做

- 未写代码、未新增/修改 DDL 或迁移、未实现 R-003b/R-004/R-005/DEV-006
- 未修改 `docs/PRODUCT.md`、`docs/ARCHITECTURE.md`、`docs/design/REAL-LOOP-DECISIONS.md` 或 R-01/R-02 风险登记（两风险仍为**未解决**）
- 未迁移 `summary.go`/`ShellQuote`、未拆分 `internal/core` 子包（仅提出建议，需另开任务卡）
- 未联网查询外部源（MusicBrainz/Discogs 等）
- 本稿所有“建议/推荐”均为讨论默认值，最终以 Owner 决定为准
