# 架构边界（Core vs 外挂、Core 防肿）& R-01 收藏口径/数字副本模型 & R-02 版本身份边界｜合并设计讨论稿

> **v0.4 状态说明**：R-01/R-02 设计已获 Owner/Copilot 批准并写入 `docs/PRODUCT.md` 与 `docs/ARCHITECTURE.md` 基线（Miro 19:25/19:30/19:39/19:54）。本文件保留作设计历史与讨论记录；与基线冲突处以 `PRODUCT.md`/`ARCHITECTURE.md` 及最终任务卡 `docs/tasks/R-003b-ADD-TO-COLLECTION.md` 为准。修订要点：① 不再使用 `--copy-index`，改为 `--another-copy` + 系统生成 `claim_id`；② TD-2 取消 2,000 行强制阈值（Slice 3 前评估，有实际问题再小范围重构）；③ 年份不一致必须显式确认并记录理由；④ 发行版本数可含 pending Release 但单列待确认版次；⑤ 允许 `--collect` 显式关联既有 pending 候选，不升级；⑥ 无文件纯元数据认领暂缓。
>
> 原始状态（历史）：**讨论稿 v0.3（未批准）**
- **日期**：2026-12-26
- **作者**：Leader（Hermes）
- **范围**：①架构边界（R-01/R-02 核心 vs 外挂、Core 防肿）；②R-01 收藏口径与数字副本模型（已确认原则、最小关系示意、典型场景、状态推导、对 R-003b 影响）；③R-02 版本身份边界（本地证据匹配 vs 人工选择 vs 正式确认版次、审计）；④R-003b 最小范围对比评估（仅写目录 vs 增加用户显式“加入收藏”闭环）与后续影响
- **依据**：`docs/PRODUCT.md` v0.5 §1.1、§1.2、§3.1–3.2、§5、§6.1–6.2、§7；`docs/ARCHITECTURE.md`；`001_initial.sql`；当前 `main` 代码规模；Miro 15:14 / 15:50 / 16:27 / 16:31 / 19:25 / 19:30 邮件
- **一句话结论**：
  - **架构**：R-01/R-02 是**核心领域规则**，不是外挂；外挂只做无状态工具与候选/证据来源。当前 core 不肿（非测试约 1,641 行、无 storage/adapters 依赖），但 `summary.go`/`ShellQuote` 属展示代码不应再往 core 加；建议模块化单体 + 四层职责 + 防肿硬规则，R-003b 前先定边界，代码整理另开小卡。
  - **R-01（已确认原则）**：收藏按独立取得/拥有的资产计数；CD + 其抓轨 = 1 份收藏，另购数字版 = 新增独立收藏，复制文件/备份不增加收藏；区分 Collection Item / Digital Copy / Provenance / File Set / Storage Location；数字化与备份状态尽量由记录推导，未扫描不能断言未抓轨、仅有 FLAC ≠ 已备份；数字化/备份状态与版次确认解耦；首阶段实际管理本地 + NAS，预留多位置。
  - **R-02**：本地证据匹配只产生候选；人工选择候选 ≠ 正式确认具体版次；版次确认需带证据/理由的人工动作并留 append-only 审计；本地新建 Release 默认 `pending_confirmation`；可先建立 CollectionItem 并关联 pending Release，后续用条码/目录号补证据。
  - **R-003b 推荐**：采用**“目录实体 + 用户显式‘加入收藏’最小闭环”**（新建/关联 Artist/Release + 人工确认后创建 `collection_items`（physical/digital）+ 1 张 append-only 审计表 + 幂等事务），**不纳入** DigitalCopy/FileSet/StorageLocation 全套表、不做文件复制/标签/架构重构；所有写入仍需单独 R-003b 授权。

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

## 3. R-01 收藏口径与数字副本模型（纳入 Miro 19:25 / 19:30 已确认原则）

### 3.1 已确认原则（Owner/Copilot 讨论确认；待 Owner 批准后同步产品基线，本稿不改 PRODUCT.md）

1. **收藏按独立取得/拥有的资产计数**：实体 CD + 其抓轨 = 1 份收藏；另行购买同专辑的数字版本 = 新增一份独立收藏；复制文件或备份不增加收藏数量。
2. **五个概念严格区分**：`Collection Item`（独立拥有/取得的资产）、`Digital Copy`（数字文件的一套来源）、`Provenance`（`cd_rip` / `digital_purchase` 等来源）、`File Set`（一套逻辑文件）、`Storage Location`（文件存放位置）。概念边界明确，但不要求现在立即建立同名数据库表。
3. **关联关系**：允许一份实体收藏关联抓轨数字副本，也允许独立购买的数字收藏关联其文件；同一套文件可有多个存储位置（本地、NAS、其他设备、云端预留）；首阶段实际管理范围为本地与 NAS。数字化与备份状态尽量从记录推导，避免重复手填状态。
4. **状态不等同**：明确区分“已抓轨 / 已购买数字版 / 未发现数字副本”与“已备份 / 未验证备份”。未扫描到文件不能断言“未抓轨”；仅有 FLAC 文件不等于有备份；备份完整性以独立副本及校验结果为依据。
5. **允许人工登记未扫描文件**：可手工登记暂未扫描/未导入的数字副本，但必须标记为“未验证”，不能显示为已校验或已备份。
6. **收藏事实与版次确认解耦**：允许先确认“我拥有这张 CD”并建立收藏记录，具体 Release 版次保持 `pending_confirmation`，后续用条码、唱片编号等证据补齐；候选匹配、用户选择 Release、正式版次确认是不同层次。

### 3.2 核心不变量（v0.3 修订版）

1. `CollectionItem` 只由**人工显式“加入收藏/认领”动作**创建：`physical` = 一件实体；`digital` = 一次独立数字购买/取得；**扫描、文件出现、归档、复制、备份永不自动创建收藏件**。
2. 实体抓轨 = 给该 physical CollectionItem 关联 `DigitalCopy(provenance=cd_rip)`；**不新建 CollectionItem、不计入数字收藏数**；抓轨产生文件 ≠ 已备份。
3. 独立购买数字版 = 新建 digital CollectionItem，并可关联 `DigitalCopy(provenance=digital_purchase)`；与同 Release 的 physical 是两份独立资产（各自计数，Release 去重为 1）。
4. 同一 File Set 复制到另一硬盘/NAS = 增加 `StorageLocation`，**不新增 CollectionItem、不新增 Digital Copy/数字版本**。
5. 不作无证据推断：无 Digital Copy 记录 → 显示“未发现数字副本（未登记/未扫描）”，不写“从未抓轨”；已手工登记但无文件/校验 → “已登记，未验证/未扫描”。
6. 计数口径：实体件 = `physical` CollectionItem 数；数字收藏 = `digital` CollectionItem 数；发行版本数 = 已关联 CollectionItem 的不同 Release ID 数（是否含 pending Release 待拍板）；文件数 = 账本登记的音频用途 File 数；数字化/备份/待归档状态单列、不混入收藏计数。

### 3.3 最小概念关系示意（非最终 ERD，不建表）

```
Artist ──< Release (status: confirmed | pending_confirmation)
                  │
                  │ release_id (NOT NULL)
                  ▼
        CollectionItem (kind: physical | digital)
            │ 1:n                              │ 1:n
            ▼                                  ▼
  DigitalCopy(provenance=cd_rip)   DigitalCopy(provenance=digital_purchase)
            └──────────────┬──────────────────┘
                           ▼ 1:n（最小可为 1；允许同一 Digital Copy 多格式/重建 File Set）
                      FileSet（一套逻辑文件；可暂缺 = 尚未扫描/未登记）
                           │ 1:n
                           ▼
                  StorageLocation（本地 / NAS / 其他设备 / 云端预留；含校验记录）
```

- 术语：CollectionItem = 拥有的资产；DigitalCopy = 数字来源副本（每条属于一个 CollectionItem；来源 cd_rip / digital_purchase，未来可扩展）；FileSet = 一套逻辑文件（曲目/封面/清单）；StorageLocation = 某 FileSet 的实际存放位置（含校验状态/验证时间/独立性）。
- 预期约束（未来 DDL 提案，非本轮）：`DigitalCopy(provenance=cd_rip)` 所属 CollectionItem 必须 `kind=physical`；`digital_purchase` 必须 `kind=digital`；FileSet 必须属于某个 DigitalCopy；StorageLocation 必须属于 FileSet。
- **R-003b 阶段不建立** DigitalCopy / FileSet / StorageLocation 表；它们留到 Slice 3 设计与迁移（additive）。

### 3.4 典型场景（Miro 19:25 要求）

| 场景 | CollectionItem | DigitalCopy / Provenance | FileSet / StorageLocation | 推导展示（收藏计数；数字化；备份） |
| --- | --- | --- | --- | --- |
| CD 未抓轨 | 1 physical | 无 | 无 | 收藏=1；数字化=“未发现数字副本（未登记/未扫描）”（**不能断言从未抓轨**）；备份=未验证 |
| CD 已抓轨，仅本地一份 | 1 physical | 1 个 `cd_rip` | 1 FileSet；1 个本地位置 | 收藏=1（数字 0）；数字化=已抓轨（有文件+校验）；备份=未验证（**FLAC 存在≠已备份**） |
| CD 已抓轨 + 本地与 NAS 各一份，NAS 校验通过 | 1 physical | 1 个 `cd_rip` | 同一 FileSet；2 个独立位置；NAS 有校验记录 | 收藏=1；数字化=已抓轨；备份=已备份（独立副本+校验通过） |
| CD + 另行购买数字版 | 1 physical + 1 digital | 1 `cd_rip` + 1 `digital_purchase` | 两个 FileSet，可各自多位置 | 收藏=2（实体 1/数字 1）；Release 去重 1；数字化=已抓轨；数字版=已购买 |
| 已购买数字版，文件未扫描/未导入 | 1 digital | 手工登记 1 个 `digital_purchase`（未验证） | 无 / 占位未验证 | 收藏=1（数字 1）；数字化=已购买；备份=未验证；无文件数 |
| 手工登记暂未扫描的数字副本 | physical 或 digital | 已登记但无文件/校验（标记未验证） | 无 FileSet | 显示“已登记，未验证/未扫描”；不计文件数；扫描校验后再升级 |
| 同一套文件复制到另一硬盘（未校验） | 不变 | 不变 | 增加 StorageLocation，无校验结果 | 备份仍“未验证”（不因多一份就显示已备份） |

### 3.5 状态推导规则（建议，避免用户重复手填）

- **数字化状态（按 CollectionItem 推导）**：
  - `physical` 且无任何 DigitalCopy → “未发现数字副本（未登记/未扫描）”；
  - 有 `cd_rip` DigitalCopy 但无文件/无校验 → “已登记抓轨副本，未验证/未扫描”；
  - 有 `cd_rip` DigitalCopy 且至少一个 FileSet 的校验通过 → “已抓轨（已校验）”；
  - `digital` 且无 DigitalCopy/文件 → “已购买数字版，未发现/未扫描文件”；
  - 有 `digital_purchase` DigitalCopy 且有校验通过文件 → “已购买数字版，已发现文件”。
- **备份状态（按 FileSet/DigitalCopy 推导）**：
  - 无 FileSet 或未登记 → “未验证备份”；
  - 仅 1 个 StorageLocation → “仅单份文件，未验证备份”；
  - ≥2 个独立 StorageLocation 但无校验结果 → “存在多份位置，未验证备份”；
  - ≥2 个独立 StorageLocation 且至少一个独立位置有校验通过记录 → “已备份（已校验）”。
  - “独立位置”指不同卷/设备/存储根（同目录硬链接/复制不算独立，后续在存储位置模型定义）；仅有 FLAC 文件不算已备份；“未扫描到”不等于“从未抓轨”。
- 状态优先由关联记录计算；不把“已备份=是/否”做成孤立布尔字段让用户重复维护；允许人工修正来源/位置，但保留最近校验结果与时间。

### 3.6 对 R-003b 范围的影响（摘要；完整对比见 §5）

- 归档/扫描流程仍然**永不自动建收藏件**；但按 Miro 19:30 要求，需评估把**用户显式“加入收藏”最小闭环**纳入 R-003b：用户确认“我拥有这张 CD / 我购买了这个数字版”后，在账本创建 `CollectionItem` 并关联已选择或新建（pending）的 Release，而不是仅写 Artist/Release 目录数据。详见 §5 对比与推荐。
- DigitalCopy / FileSet / StorageLocation 全套表**不进入** R-003b；R-003b 只保留概念与推导规则，不为它们建表或触发架构重构。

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
   - **与 R-01 已确认原则的衔接（Miro 19:30）**：收藏事实与版次确认解耦——允许先把“我拥有的这张 CD / 已购买数字版”建立为 `CollectionItem` 并关联 pending_confirmation Release（若 Owner 批准 R-003b 选项 2），后续用条码/目录号等证据补齐版次；不得把标题/年份匹配直接当成具体版次的人工确认。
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

## 5. R-003b 最小范围评估：仅写 Artist/Release vs 增加用户显式“加入收藏”闭环

> 当前 R-003b **未授权、未编码、未迁移**。以下仅比较两种范围供 Owner/Copilot 选择；Miro 19:30 要求评估最小“加入收藏”闭环是否进入 R-003b。

### 5.1 方案对比

| 维度 | **选项 1：仅写目录实体（Artist / Release / Release_Artists）** | **选项 2（推荐）：目录实体 + 用户显式“加入收藏”最小闭环** |
| --- | --- | --- |
| 用户价值 | 只能把识别/新建的 Artist、Release 落账本；用户无法确认“我拥有这张 CD / 已购买数字版”；收藏账本仍为空 | 用户确认收藏事实后真正建立 `CollectionItem`（physical/digital）并关联 Release，账本开始承载收藏事实，符合“私人收藏账本”核心定位 |
| 可演示旅程（《再想想》） | plan→选择 r2→approve 只新增 Release 目录行；收藏数为 0，用户会问“我的收藏在哪” | plan→确认“我将加入一张实体 CD”→选择 r2（或新建 pending Release）→approve→账本出现 1 条 physical CollectionItem；收藏数=1；后续 Slice 3 再补数字化/备份状态 |
| 数据模型 / 迁移 | 写 `artists`、`releases`、`release_artists`，复用现有 `001` 表；可选 1 张审计表；无 CollectionItem 写入 | 写上述目录表 + 现有 `collection_items`（**不改现有列**）；**新增 1 张 append-only 审计表**（`claim_decisions`/暂名 `collection_claim_decisions`，记录人工加入收藏/版次选择/依据/提案哈希/操作者/时间）+ `idempotency_keys`；**不建** DigitalCopy/FileSet/StorageLocation 表 |
| 事务/幂等 | 单一 `RunIdempotent` 事务 | 同一事务内：重查目录库复核候选/Release 状态与冲突 → 按需新建/确认 Artist、Release、Release_Artists → 创建 CollectionItem（kind=physical/digital，关联 release_id）→ 插入审计行 → 插入幂等行；全有或全无；未知提交结果不自动重试（沿用 DEV-005 语义） |
| 成本/风险 | 成本最低；但下一期还要再做 CollectionItem 闭环与 CLI/摘要/审批；R-02 版次选择也无落账本载体；用户误以为已入库风险高 | 成本中等（多 1 张审计表迁移 + CollectionItem 写入 + 摘要/选择 kind/重复确认 UX + 测试）；风险：选错 kind、重复点击重复建件（幂等键防重试；同版多实体件合法，多 digital 件需二次确认）、pending Release 关联需清晰标识；不触文件/标签，无文件风险 |
| 迁移路径 | 后续再新增“加入收藏”需要新提案/改 CLI/迁移 | 后续 Slice 3 只需 additive 新增 DigitalCopy/FileSet/StorageLocation/File 表并关联既有 CollectionItem，无需重做 R-003b 数据；R-004/R-005 也不被 DigitalCopy 表阻塞 |
| 依赖 Owner 决策 | R-01/R-02 仅少量被依赖；但用户旅程断裂 | R-01（收藏计数、同 Release 多 digital 件、pending Release 是否计数）、R-02（selection≠确认版次、pending Release 可被 CollectionItem 引用、审计表 DDL）、R-003b 授权与迁移批准 |
| 推荐 | 仅当 Owner 希望把 R-003b 压缩成“纯目录写入”时 | ✅ **推荐**：最小但闭环，仍全人工确认、零文件操作、零架构重构 |

### 5.2 选项 2 的最小范围与交互草案（非实现）

- **人工显式动作**：不清扫/不归档自动建件；由用户在提案中显式选择“加入收藏”（kind=physical 或 digital）并核阅摘要；R-003a 的 `plan`/`apply` 零写入行为保持不变，不把现有提案悄悄变成写入。
  - 交互草案（名称待 R-003b 方案定）：扩展 `plan` 增加显式 `--collect physical|digital`（或新增 `claim` 子命令读取提案后重新生成带 claim 的提案）；`collection_claim` 段进入提案 JSON 与 `request_hash`，任何变化必须重新确认。
  - 摘要新增独立段落：“将写入账本：新建 CollectionItem(kind=…，关联 Release …，版次状态 pending/已选证据…) + 审批/裁决审计行；不改源文件、不复制文件、不写标签”；dry-run/approve 输出明确区分“仅验证（R-003a）”与“本次将写入账本（R-003b）”。
- **写入行（最小）**：`collection_items`（现有列：kind、release_id、可选 acquisition_channel/acquired_on/notes；**不新增列**）、必要时的 `artists`/`releases`/`release_artists`、新增 append-only `collection_claim_decisions` 审计行、`idempotency_keys` 行。
- **暂不需要**：DigitalCopy、FileSet、StorageLocation、File、标签、复制计划、备份校验表；不修改 `001_initial.sql` 既有表/约束；新审计表以新的 additive 迁移（如 `002_...sql`）引入，须先获 Owner 批准 DDL。
- **事务/失败语义**：`RunIdempotent` 单事务；事务内**重新读取目录库**复核（候选存在、Release 状态/字段未被改、无冲突；Miro 16:27 要求）；失败/校验不符/回滚 → 零写入；未知提交结果 → 不自动重试，报告可诊断错误，以相同 scope/key/request_hash 重试返回既有结果；重复批准不重复建件（同 key+hash Replayed）。
- **版次联动**：已选候选须为提案证据展示与人工确认的结果；本地新建 Release 一律 `pending_confirmation`；CollectionItem 可引用 `pending_confirmation` Release（先记录拥有事实，版次后补）——此点需 Owner 确认（R-02-Q7/R-01-Q3）；正式“确认版次/升级 confirmed”不在 R-003b 首版自动发生。
- **计数**：实体 CD + 加入收藏 → physical+1；另购数字版 → digital+1；仅抓轨/复制/备份不新增 CollectionItem；pending Release 是否计入发行版本数待拍板（建议单列待确认版次）。
- **审计**：每次成功写入的 claim 决策与 CollectionItem、幂等行同事务写入；append-only（禁止 UPDATE/DELETE 触发器）；失败不留审计半条；不复用仅面向 external_identities 的 `identity_decisions`。

### 5.3 风险与建议验收标准（选项 2）

- 风险：①用户误把 R-003a 当已入库 → 文案/输出明确区分“仅验证/零写入”与“将写入账本”；②选错 kind 或重复建收藏件 → 摘要明确 kind/Release/重复提示；同版多 physical 合法，多 digital 需额外显式确认；幂等键防重试重复；③pending Release 被当 confirmed → 始终显示 pending_confirmation 与证据，不自动升级；④审计表 DDL 未批 → 不进入实现；⑤事务外目录库变化 → 事务内重查复核。
- 建议验收标准（未来 R-003b 实现时）：仅显式“加入收藏”且 `--approve --confirm-hash` 才写；拒绝/取消/校验失败/事务失败零写入；重复批准/重放同提案只写一次（Replayed 同 ID）；事务内目录库重查能拦截候选被删/改状态；新建本地 Release 为 pending_confirmation；审计行 append-only 且与业务行同事务；源文件、目录库、归档根快照前后一致（除预期 DB 行）；计数符合 R-01 公式并有合成数据测试；易用性走查用《再想想》副本演示且明确区分 R-003a 零写入与 R-003b 写入。

### 5.4 对现有 PR、任务依赖与后续实施顺序的影响

- **现有 PR**：PR #9（R-003a 实现）、#10（R-003a closeout）、#11（README）、#12/#13（设计稿）均已合并，不受影响、无需重开；R-003a CLI 零写入行为不变。
- **任务/文档**：`docs/tasks/R-003-APPROVE-IDEMPOTENT.md` 的 R-003b 仍为未授权；本稿 v0.3 作为其前置设计讨论材料。获批后需另行补 R-003b 实施细则/任务卡（写入集合、迁移 `002`、CLI 草案、测试）。
- **顺序建议**：Owner/Copilot 对 ①R-01 收藏口径（含同 Release 多 digital 件、pending Release 计数、数字化/备份推导规则）②R-02 版次确认与审计表 ③R-003b 是否选选项 2 及迁移批准 ④架构边界规则 → 逐项拍板 → 如需更新 `PRODUCT.md`/`ARCHITECTURE.md` 基线后再实施 → R-003b（目录 + 显式加入收藏 + 审计 + 幂等） → R-004 复制归档（仍按已批准提案，不自动建 CollectionItem/DigitalCopy） → Slice 3 DigitalCopy/FileSet/StorageLocation/File/备份校验设计 → R-005 标签写副本 → DEV-006。
- **需要 Owner 再批准**：R-01 已确认原则是否写入 `PRODUCT.md`（基线变更）；R-02 审计表 DDL 与 pending/confirmed 升级规则；R-003b 范围与实现授权；新增迁移 `002`；架构防肿规则是否写入 `ARCHITECTURE.md`；CLI 新增“加入收藏”交互（改变 R-003a 仅零写入的既有命令面）。

### 5.5 易用性验收：真实专辑《再想想》用户旅程（区分 R-003a 与未来 R-003b）

1. **现在（R-003a，已合并，零写入）**：`plan --dir <再想想副本> --db catalog.db --archive-root archive-out --out proposal.json` → 摘要列出候选 r1/r2 → `--choose-release r2` 重新 plan 显示“人工选择 release_id=r2”与证据 → `apply --plan proposal.json` 默认 dry-run → `apply --approve --confirm-hash <hash>` 输出“审批验证通过（R-003a）… 不执行数据库写入、文件复制或标签修改（零写入）”。**此时账本没有任何 CollectionItem，用户看到的是“仅验证”**；界面/邮件需保持明确“未写入收藏”。
2. **未来 R-003b（若批准选项 2）**：用户在提案中显式选择“加入收藏：实体 CD（physical）”→ 摘要明确“将写入账本：新建 CollectionItem(kind=physical) → Release r2（人工选择；压片版次未确认）”→ `--approve --confirm-hash` 后单事务写入并输出新 CollectionItem ID 与 Release r2；若候选都不对则摘要显示“将新建 Release(pending_confirmation)（title/year 来自本地标签，year_precision=unknown）并让 CollectionItem 关联它”；重复执行返回 Replayed 相同 ID。
3. **未做/仍只展示**：R-003b 首版不建 DigitalCopy/FileSet/StorageLocation；收藏详情页显示“数字化：未发现数字副本（未登记/未扫描）；备份：未验证备份”（不把“未扫描”说成“未抓轨”，不把“有抓取文件”说成“已备份”）；后续 Slice 3 补数字化/备份推导。
4. **必须避免误导**：R-003a 输出必须明确“零写入、未加入收藏”；R-003b 输出必须明确“已写入账本（仅账本行，未复制文件/未改标签）”，两步用词与退出结果可区分。

---

## 6. 建议的讨论问题总表（架构 + R-01 + R-02 + R-003b 范围，可直接发 Copilot）

**已确认（Miro 19:25/19:30，待 Owner 正式写入基线）**：收藏按独立取得资产计数；CD+抓轨=1 收藏、另购数字=+1、复制/备份不增加；区分 Collection Item / Digital Copy / Provenance / File Set / Storage Location；状态由记录推导，未扫描≠未抓轨、FLAC≠已备份；允许手工登记未验证副本；收藏事实与版次确认解耦（先建 CollectionItem，版次可 pending）；首阶段本地+NAS、预留多位置。

**仍待 Owner/Copilot 决定**
1. R-01-Q1：同一 Release 是否允许多个 digital CollectionItem（建议允许但需人工二次确认，幂等防重试重复）？
2. R-01-Q2：`发行版本数`/`数字收藏数` 是否包含关联到 `pending_confirmation` Release 的收藏件，还是单列待确认版次？建议：发行版本数=全部已关联并单列待确认；数字收藏数按 digital 件计（含 pending 并标注）。
3. R-01-Q3：文件数范围（仅账本登记的音频文件；备份副本/封面/歌词另计或不计）？备份“独立位置”的判定（不同卷/设备/存储根；校验记录字段与有效期）？
4. R-01-Q4：手工登记未扫描数字副本的最小字段（文件名/来源/预计位置/未验证标记）与后续扫描升级规则（暂不需要建表，仅确认语义）？
5. R-02-Q1：人工“确认版次”动作是否进入 R-003b，还是留到 P1 扫码/认领界面？确认需要哪些证据字段（理由/条码/目录号/地区/介质等）并如何审计？
6. R-02-Q2：本地年份 ≠ 候选年份时是否要求额外显式覆盖参数（如 `--confirm-year-mismatch`，推荐）？`pending_confirmation` 候选是否保持不可选直到带证据确认？
7. R-02-Q3：是否同意新增 append-only 审计表（`collection_claim_decisions` 或 `release_identity_decisions`，名称/字段可合并为一张 claim 决策表），不复用 `identity_decisions`？DDL 迁移待 Owner 批准。
8. R-003b 范围：选**选项 1（仅写 Artist/Release）**还是**选项 2（推荐：目录 + 用户显式“加入收藏”最小闭环 + 审计 + 幂等，不建 DigitalCopy/FileSet/StorageLocation）**？R-003b 是否批准新增 1 张审计表迁移？
9. 架构 Arch-Q1–Q4：R-01/R-02 属核心领域规则非外挂；防肿硬规则（core 禁 storage/adapters/IO 门禁、单包 2,000–3,000 行拆子包、摘要/Shell 归 app）；架构-1（先定边界、展示代码迁移另开小卡）vs 架构-2（R-003b 前先拆）；外部适配器统一只读候选/证据合同？
10. 哪些需要 Owner 亲自拍板/更新 `PRODUCT.md`/`ARCHITECTURE.md` 基线后再实施（本稿不改任何基线文档，不标记任何未决方案为已批准）？

---

## 7. 明确未做

- 未写业务代码、未新增/修改 DDL 或迁移、未实现 R-003b/R-004/R-005/DEV-006；未启动任何数据库写入功能
- 未修改 `docs/PRODUCT.md`、`docs/ARCHITECTURE.md`、`docs/design/REAL-LOOP-DECISIONS.md` 或 R-01/R-02 风险登记（两风险仍为**未解决**；已确认原则待 Owner 正式确认后同步基线）
- 未迁移 `summary.go`/`ShellQuote`、未拆分 `internal/core` 子包
- 未联网查询外部源（MusicBrainz/Discogs 等）
- 本稿所有“建议/推荐”均为讨论默认值，最终以 Owner 决定为准
