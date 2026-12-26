# PRODUCT.md / ARCHITECTURE.md 拟更新内容（含架构技术债偿还计划）

- **状态**：**拟更新讨论稿 v0.1（未应用）**——以下为建议新增/修改的条款文本，供 Owner / Copilot 复核；**未修改** `docs/PRODUCT.md`、`docs/ARCHITECTURE.md` 原文件（原文件保持 v0.5 基线）
- **日期**：2026-12-26
- **依据**：Miro 19:25 / 19:30 / 19:39 邮件；`docs/design/R-01-R-02-DESIGN-PROPOSAL.md` v0.3；`docs/design/R-003b-IMPLEMENTATION-PLAN.md`；当前 `main`（`41efa1f`）代码事实
- **批准方式**：需 Owner 明确批准后，才把对应段落写回 `PRODUCT.md` / `ARCHITECTURE.md` 并提交基线更新 PR

---

## Part A｜`docs/PRODUCT.md` 拟更新内容（条款文本，未应用）

### A1 §1.1 不可妥协的原则（拟新增一条）

> **收藏事实必须由人工显式建立。** 扫描、识别、归档、复制、备份或外部候选都不能自动创建 `CollectionItem`；收藏事实只由收藏者显式“加入收藏/认领”动作产生，并与审批绑定。

### A2 §3.1 基本语义（拟补充）

- `CollectionItem`：一次独立拥有/取得的资产；实体同版买两张是两件；**实体唱片抓成 FLAC 不产生另一件独立数字收藏**；另行购买同专辑数字版本 = 新增一份独立 `CollectionItem`；复制文件/备份到另一位置**不新增** `CollectionItem` 或数字版本。
- **数字副本相关概念（与 CollectionItem 区分）**：
  - `Digital Copy`：数字文件的一套来源（属于某个 `CollectionItem`，如实体 CD 的抓轨副本或独立购买数字版的来源）；
  - `Provenance`：数字副本来源类型，至少区分 `cd_rip` 与 `digital_purchase`（未来可扩展其他）；
  - `File Set`：一套逻辑数字文件（曲目、封面、清单等；可为尚未扫描/未登记）；
  - `Storage Location`：某 `File Set` 的存放位置（本地、NAS 等；首阶段实际管理本地与 NAS，模型预留其他设备/云端）；同一套文件可有多个存储位置，多个位置不增加收藏数量。
- 数字化状态（是否已抓轨/是否已购买数字版/未发现数字副本）与备份状态（已备份/未验证备份）应从关联记录推导，避免用户重复维护；**未扫描到文件不能断言“从未抓轨”；仅有 FLAC 文件不等于已备份；备份完整性以独立副本及校验结果为准**。
- 允许手工登记暂未扫描/未导入的数字副本，但必须标记为“未验证”。
- 收藏事实与具体 Release 版次确认解耦：可先确认“拥有这张 CD”并建立收藏记录，具体版次保持 `pending_confirmation`，后续用条码、目录号等证据补齐。

### A3 §3.2 统计口径（拟修订/补充）

| 指标 | 规则（拟修订） |
| --- | --- |
| 实体件数 | `kind = physical` 的 `CollectionItem` 数；两件相同实体分别计数 |
| 数字收藏数 | `kind = digital` 的 `CollectionItem` 数；每份独立购买/取得各计 1；CD 抓轨、复制文件、备份不增加 |
| 发行版本数 | 已关联收藏（任一 kind 的 `CollectionItem.release_id`）的不同 `Release` 内部 ID 数；未认领归档不计；**是否含 `pending_confirmation` Release 待 Owner 定（建议含并单列“待确认版次”）** |
| 文件数 | 账本登记的音频用途 `File` 数；不等于专辑/收藏数 |
| 数字化/备份状态 | 单列展示（由 Digital Copy/File Set/Storage Location 及校验记录推导），不计入收藏件数 |
| 待归档数 | 单列为归档任务/未完成文件组状态，不与文件数/收藏件混算 |

### A4 §5 最小领域模型（拟补充）

- 在表格补充：`DigitalCopy`、`Provenance`、`FileSet`、`StorageLocation`（Slice 3 设计/实现，不要求当前立即建表）；`CollectionItem` 可关联 `pending_confirmation` 的 Release（先记录拥有事实，版次后补）。
- 新增“收藏入库裁决审计”：人工“加入收藏/版次选择/新建 pending Release”的决策以 append-only 审计记录保存，与业务行同事务提交（不复用仅面向外部身份的 `identity_decisions`）。

### A5 §6.2 匹配结果必须可解释（拟补充）

- 区分三个层次：**本地证据匹配（候选）** ≠ **人工选择候选** ≠ **人工确认具体发行版次**；`--choose-release`/选择候选只表示人工选择，不等于确认压片、地区、介质等版次细节；正式版次确认需带证据/理由的人工动作并留审计。
- 本地新建 Release 在无更强版次证据时一律 `pending_confirmation`（title/year 来自本地标签，year_precision 默认 `unknown`，label/catalogue/barcode/country/format 留空）；不得自动升级为 confirmed。
- 年份不一致或选择 `pending_confirmation` 候选需要额外显式确认并记录理由；`unknown`/`no_match` 仍是合法结果。

### A6 §7 归档合同（拟新增"收藏入库合同"小节）

> **收藏入库合同**：① 仅人工显式“加入收藏”且批准与不可变提案摘要（`request_hash`）绑定后才可写入 `CollectionItem`；② 在单一 SQLite 事务内完成目录复核、必要实体写入、`CollectionItem`、append-only 审计与幂等记录，任一失败零写入；③ 未知提交结果不自动重试，报可诊断错误，以相同幂等键/摘要重试安全；④ 归档/扫描/复制/标签阶段不得自动创建 `CollectionItem`、数字副本或收藏关系；⑤ 原始文件只读、零文件复制/零标签写入的 R-003a 审批验证与 R-003b 账本写入在文案与结果上明确区分。

### A7 §12 风险表（拟备注）

- 在 R-01 收藏口径、R-02 版本身份边界未获 Owner 最终确认并写回本文档前，仍标记为待确认；本拟更新不构成已批准规则。

---

## Part B｜`docs/ARCHITECTURE.md` 拟更新内容（含架构技术债偿还计划）

### B1 §2 "待 DEV-003 决定"（拟替换为"当前已实施架构"）

> 当前（R-003a 已合并）已实施：Go 模块化单体（`cmd/musiclib` → `internal/app` → `internal/core`，`internal/storage` 提供 SQLite 持久化/迁移/幂等/备份，`internal/adapters` 提供只读 ffprobe/localfs）。迁移为 `internal/storage/migrations/NNN_*.sql` **forward-only**（事务内应用、校验 checksum、变更前备份）；异常/未知提交结果按既有 storage 语义 fail closed。后续 DigitalCopy/FileSet/StorageLocation 与收藏入库写入按 Owner 批准的设计分期实施。

### B2 新增章节："识别 → 人工确认 → 加入收藏账本" 的架构边界（拟写入）

| 层 | 职责 | 禁止 |
| --- | --- | --- |
| **Adapter**（`internal/adapters/`） | 扫码、图像识别、音频标签读取（ffprobe）、文件系统、MusicBrainz/AI 等，只提供原始信息、候选与证据 | 决定收藏事实、写账本、修改原始文件、自动确认版次/建收藏件 |
| **Core**（`internal/core/`） | 专辑/Release 身份匹配规则、个人权威词典规则、版本确认状态规则、Collection Item 归属与计数、重复收藏判断、业务不变量（纯规则，无 IO/DB） | SQLite/迁移/事务、文件/网络/ffprobe 调用、展示文案/Shell 引用/CLI 参数解析 |
| **App**（`internal/app/`） | 编排扫描、候选展示、人工选择、加入收藏提案、批准与结果反馈；展示格式/Shell 引用/退出码映射；不自行复制 Core 判断规则 | 直接写 SQL、直接调用 ffprobe |
| **Storage**（`internal/storage/`） | SQLite 读写、事务、幂等（`RunIdempotent`）、审计持久化、迁移与结构约束（FK/CHECK/append-only 触发器） | 自行裁决业务身份/计数规则（业务语义必须在 Core 有对应规则与测试） |

- **架构形态**：继续 Go 模块化单体；**不引入微服务、不引入通用插件框架**；UI/播放器/外部识别/外部元数据源可替换（编译期 Adapter 实现 + 配置选择即可）；账本事实与裁决规则保持统一。
- **依赖方向**：`internal/core` 不 import `internal/storage`/`internal/adapters`，禁止文件/网络/数据库 IO（仅纯计算；Go 标准库纯路径处理可用）。`internal/app` 组合 core + storage 接口 + adapters；adapters 只读/返回证据。
- **当前实现对照**：R-003a 的 `plan`/`apply` 属 App 编排，`proposal`/`scan`/`target` 规则在 Core，SQLite/只读打开/幂等在 Storage，ffprobe/localfs 在 Adapters。已知偏差：`internal/core/summary.go`（`RenderPlanSummary`/`CleanText`/`ShellQuote` 等展示/CLI 文本，约 332 行）目前仍在 Core，列入下方技术债。

### B3 架构技术债登记与偿还计划（拟写入；用户要求强调：迟早要还、何时还）

> 技术债不是永久豁免；以下每项都有明确触发条件、偿还内容与验收标准，未按期偿还则停止在相关区域继续堆功能。

| 编号 | 技术债（事实） | 为什么要还 / 不还的后果 | **何时还（触发/时间点）** | 偿还内容与完成标准 |
| --- | --- | --- | --- | --- |
| **TD-1** | `internal/core/summary.go` 含展示/CLI 文本与 Shell 引用（`RenderPlanSummary`、`RenderPlanSummaryFor`、`CleanText`、`ShellQuote` 等，332 行），与"展示归 App"规则冲突 | R-003b 将新增“加入收藏”摘要/审批提示/命令；若继续写在 Core，展示与业务规则继续纠缠，Core 更大更难测 | **R-003b 任何业务实现代码开始之前**（R-003b 方案获批后、编码前）先做一笔独立小重构 PR；不要求现在立刻大规模重构 | 将展示/Shell 引用函数迁到 `internal/app`（或 `internal/app/presentation`）并迁移对应测试；输出字节不变、CLI 行为不变、全量门禁 236+ 测试通过；Core 不再含 CLI/展示文案（仅保留业务规则与纯数据） |
| **TD-2** | `internal/core/proposal.go` 1,045 行；Core 非测试代码 1,641 行，单包继续增长会成"工具箱" | 超过阈值后单包难以审查/并行修改；R-01/R-02/R-003b 新规则若都堆进同一包，职责混乱 | **触发条件任一满足即还**：①非测试 Core > 2,000 行；②开始 Slice 3（DigitalCopy/FileSet/StorageLocation）实现之前；TD-1 迁出后 Core 约 1,300 行，R-003b 新增纯规则预计仍在阈值内 → 预计在 Slice 3 前偿还（若 Core 提前超 2,000 行则提前） | 在同一 Go 模块与同一 SQLite 账本内，按子域拆子包（建议 `core/catalog` 身份/Release、`core/collection` 收藏/计数/claim、`core/archive` 扫描/模板/提案规则）；不拆微服务；拆包 PR 行为不变、测试全绿、import 方向检查通过 |
| **TD-3** | 无自动化架构依赖门禁，仅靠评审约定；core 目前碰巧没 import storage/adapters | 未来有人为了让规则调用方便直接 import storage/adapters 或 `os/exec`，边界会静默破坏 | **与 TD-1 同一批小重构或最迟 R-003b 编码前**（成本很低，不应拖） | 新增架构依赖测试（用 `go list`/import 解析）：禁止 `internal/core` import `internal/storage`、`internal/adapters`、`database/sql`、`net/http`、`os/exec`；纳入 `go test ./...` 门禁 |
| **TD-4** | `docs/ARCHITECTURE.md` 与 `PRODUCT.md` 仍是早期骨架/DEV-003 待定描述，落后于当前实现 | 审阅者/其他 AI 会被过期文档误导；边界无书面基线 | **本次拟更新获 Owner 批准后立即**写回 `ARCHITECTURE.md`/`PRODUCT.md`；之后任何边界/目录/迁移变更，任务卡 Definition of Done 必须要求同步更新 | 基线文档反映实际分层、边界、技术债表；后续 PR 检查是否更新文档 |

**偿还顺序（Leader 建议，供 Owner 批）**：① 现在/批准本拟更新：更新 `ARCHITECTURE.md`/`PRODUCT.md` 基线（TD-4）；② R-003b 编码前：同一小重构 PR 完成 TD-1 + TD-3（零行为变化、全门禁通过）；③ R-003b：新增纯规则放 Core、展示/流程放 App、迁移/审计/幂等放 Storage，不新增边界债；④ Slice 3 前或 Core 超 2,000 行：完成 TD-2 子包拆分；⑤ 持续 TD-4。**如 Owner 决定推迟 TD-1/TD-3**，Leader 建议明确记录为临时豁免与到期点（不得晚于 R-003b 首次实现）；否则新功能会继续往 Core 堆展示代码，债务只会变大。

### B4 相关只读扩展（非架构债，R-02/R-003b 前置）

- `Catalog.LookupRelease` 目前只 SELECT `id,title,release_year,status`；按 R-02 需读取 schema 已有 `label,catalog_number,barcode,country,format,year_precision` 与 `release_artists.credited_name` 用于证据展示（在 Storage 层只读扩展，不改表）。

### B5 外部适配器合同（拟写入）

- Adapter 只读/只返回候选、证据或工具结果；不得写账本或决定收藏事实；无外部源时核心流程可用 `unknown`/无候选/本地规则运行；不引入通用插件框架，新增适配器需遵守只读合同与审批 UX，不改变 Core 计数/身份规则。

---

## Part C｜需要 Owner 批准的事项

1. 是否批准把 Part A 条款写回 `docs/PRODUCT.md`（基线变更：R-01 数字副本模型、计数口径、身份层次、收藏入库合同；含 pending Release 是否计入发行版本数的最终选择）。
2. 是否批准把 Part B 边界与 **技术债登记/偿还计划（TD-1–TD-4，尤其 TD-1+TD-3 在 R-003b 编码前偿还）** 写回 `docs/ARCHITECTURE.md`。
3. 是否批准 R-003b 详细方案（见 `docs/design/R-003b-IMPLEMENTATION-PLAN.md`，含选项 2 最小闭环、迁移 002、审计表）；批准仅代表方案认可，**实施/迁移/合入仍需单独授权**。
4. 如不同意 TD 偿还时点或某条产品规则，请指出；未获批准前原基线文档与代码不改动。
