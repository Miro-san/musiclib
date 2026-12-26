# MusicLib 架构文档

本文件记录**已批准架构、当前实现边界与架构技术债**；未批准的设计候选不在此冻结。

- 更新：2026-12-26（Owner/Copilot 批准并纳入 Miro 19:39 / 19:54 意见：职责边界、技术债偿还计划；v0.5 基线的 R-01/R-02 增补见 `docs/PRODUCT.md`；同日 TD-1/TD-3 经 PR #16 合入（merge `db171e6`）标记 Done）；2026-12-27（按 Miro 00:58 架构裁决纳入 v0.5 增补 A–E：唯一写库者 Ledger Engine、核心硬/边缘可换、写入分级与 Core 职责、UI/API 与前端边界，见 §1.1、§2.1–§2.4、§5）

## 1. 已批准架构（DEV-000 / DEV-001 / DEV-002 及后续实施）

- 底层 Core 使用 Go 自研。采用 Go **模块化单体**；不采用微服务，不引入通用插件框架。
- 数据库使用 SQLite，作为唯一权威收藏账本；迁移为 `internal/storage/migrations/NNN_*.sql` **forward-only**（按序应用、事务提交、SHA-256 checksum 校验、变更前备份；无自动 DOWN migration；异常/未知提交结果按 storage 语义 fail closed）。
- Core 独立于 AI、音乐播放器和外部 API；外部能力通过 Adapter 接入，只提供候选/证据/技术能力，不能成为收藏事实来源。
- 原始音乐文件绝不修改或删除；归档、转码、标签编辑仅作用于经审批生成的副本。
- 开发环境为 macOS 上的 Linux ARM64 虚拟机；部署目标 Linux NAS，兼容 linux/amd64 与 linux/arm64。
- 使用 Git 管理代码、小任务迭代；构建显式使用 `CGO_ENABLED=0`（纯 Go、可交叉编译）；默认只用 Go 标准库，新增第三方依赖需提案批准。

### 1.1 当前目录与分层

```
cmd/musiclib/        程序入口：参数解析与调用
internal/app/        CLI 工作流/编排、展示摘要与 Shell 引用、审批与结果反馈
internal/core/       领域模型与纯业务规则（自研；无 IO/DB/外部依赖）
internal/storage/    SQLite 持久化、事务、幂等（RunIdempotent）、备份、迁移、只读投影
internal/adapters/   ffprobe 只读探测、localfs 只读扫描/哈希/归档目标复核；httpapi 本机 HTTP 适配器（Gallery 只读 API + 静态托管）；未来外部源适配器
web/                 Gallery 前端（最小 React + TypeScript + Vite；Node 仅构建期，dist/ 由 Go 同源托管）
docs/                产品基线、架构、设计、任务卡与报告
```

依赖方向：`cmd/musiclib` → `internal/app` → `internal/core` + `internal/storage` 接口/实现 + `internal/adapters`；`cmd/musiclib` → `internal/adapters/httpapi` → `internal/app` + 窄接口；`internal/storage` 与 `internal/adapters` 不得反向污染 `core`。`internal/core` 禁止 import `internal/storage`、`internal/adapters`、`database/sql`、`net`/`net/http`、`os`、`os/exec` 等（由 `internal/architecture/architecture_test.go` 自动检查，TD-3：`filepath.WalkDir` **递归遍历 `internal/core` 及所有子包**，跳过 `_test.go`；遍历/读取/解析错误与空目录 fail-closed；违规信息给出具体仓库相对文件路径）。

## 2. “识别 → 人工确认 → 加入收藏账本”的职责边界（已批准）

| 层 | 负责 | 禁止 |
| --- | --- | --- |
| **Adapter**（`internal/adapters/`） | 扫码、图像识别、音频标签读取（ffprobe）、文件系统访问、MusicBrainz/Discogs/AI 等；只提供原始信息、候选与证据 | 决定收藏事实、写账本、修改原始文件、自动确认版次或创建收藏件 |
| **Core**（`internal/core/`） | 专辑/Release 身份匹配规则、个人权威词典规则、版次确认状态规则、CollectionItem 归属与计数、重复收藏判断、业务不变量（纯规则，无 IO/DB） | SQLite/迁移/事务、文件/网络/ffprobe 调用、展示文案/Shell 引用/CLI 参数解析 |
| **App**（`internal/app/`） | 编排扫描、候选展示、人工选择、加入收藏提案、批准与结果反馈；展示格式/Shell 引用/退出码映射；不自行复制 Core 判断规则 | 直接写 SQL、直接调用 ffprobe |
| **Storage**（`internal/storage/`） | SQLite 读写、事务、幂等（`RunIdempotent`）、审计持久化、迁移与结构约束（FK/CHECK/append-only 触发器） | 自行裁决业务身份/计数规则（业务语义必须在 Core 有规则与测试） |

- 个人权威词典（别名/显示偏好）的**规则/校验**在 Core，其**数据与 SQL**在 Storage。
- **Adapter 只读合同**：只返回候选、证据或工具结果；不写账本、不自动确认版次/建收藏件；无外部源时核心流程仍可运行（`unknown`/无候选合法）。新增外部源只加 Adapter 与审批 UX，不改变 Core 计数/身份规则；Adapter 为编译期 Go 实现 + 配置选择，无需通用插件框架。
- **UI/播放器/外部识别可替换**；账本事实与人工裁决规则统一。
- 展示/Shell 位置（TD-1 已完成）：`RenderPlanSummary*`、`CleanText`、`ShellQuote` 与相关测试已从 `internal/core` 迁至 `internal/app`；Core 不再含展示/CLI 文案。

### 2.1 唯一写库者（Ledger Engine，2026-12-27 增补 E）

- **只有 `internal/storage` 可以 import `database/sql`、打开可写 SQLite 句柄、持有事务边界、幂等与审计落库。** Core / App / Adapters / HTTP 层 / cmd 一律不得直接 import `database/sql` 或取得可写句柄。
- **写入口是任务型领域命令**（如 `storage.ApplyCollectionClaim(ctx, dbPath, req)`：App 只递「已审批的任务命令 + 库定位」，由 Storage 内部打开/关闭写连接并处理事务）；引擎只暴露任务型命令，不提供通用 `Exec(sql)`。
- **读入口只给只读接口**：非 Storage 层经 `storage.OpenReadOnly` / `storage.OpenReadModel` / `storage.NewCatalog` 访问（`mode=ro&immutable=1`，拒绝 -wal/-shm，不创建/不迁移）。
- **自动门禁**：`internal/architecture` 的 `TestNoWritableHandleOutsideStorage` 检查（a）`database/sql` import 仅允许出现在 `internal/storage`；（b）从 storage 导出函数签名自动推导「触及 `*sql.DB`/`*sql.Tx` 的可写函数集」，减去已复核只读白名单（`OpenReadOnly`、`NewCatalog`）后，禁止任何外部包引用其调用路径；（c）禁止 dot-import 与签名暴露句柄；解析错误/缺目录 fail-closed 并有自测。该门禁随 PR #22 修复交付（待复审/合并）。
- 读模型（`storage.ReadModel`）的 immutable/WAL 拒绝是当前只读契约的实现，**不固化为永久业务合同**；未来并发读写的读取策略另行设计。

### 2.2 核心硬、边缘可换（增补 A/B）

| 类别 | 范围 |
| --- | --- |
| **不可换** | 收藏事实、版次结论、计数口径、批准确认与审计、原始文件只读、迁移/备份纪律 |
| **可换** | UI 技术栈（SSR / SPA / PWA）、HTTP 外壳、外部来源适配器（只提供候选/证据）、命名模板与配置、导入整理流程 |

借鉴 foobar2000/beets「核心小、外围可扩展」的形状，但不采用其「插件可直接读写库」的模型：MusicLib 的扩展是编译期 Adapter + 配置选择（PRODUCT §1.2 不做插件市场），不得下放账本规则。

### 2.3 写入分级与 Core 职责（增补 C）

- **Core 是纯规则（无 IO），永远在但应当便宜；重的是 App/Storage 的提案-哈希-确认流程。** 准确表述：所有写入都走 App → 账本引擎（Storage），Core 做对应的不变量校验；只有改变收藏身份 / 计数 / 版次结论的操作才需要提案 + 显式确认。
- 分级（类 0 身份/删除、类 1 个人偏好、类 2 事实修正、类 3 文件操作）与边界见 `docs/PRODUCT.md` §7.2；审计与撤销按类各自处理，不做万能审批引擎或万能变更表。

### 2.4 UI / API 与前端边界（增补 D）

- 对外以版本化 HTTP JSON API（当前 `/api/v1`）与任务型命令暴露能力；API 按用户任务建模而非表级 CRUD；DTO 与表结构解耦，计数口径由 Go 统一。
- 前端（当前 `web/` = 最小 React + TypeScript + Vite）只负责展示、交互与同源 API 调用；**不直连 SQLite、不复制身份/计数/重复收藏/审批规则**。前端技术选择是可逆决定，API 契约才是长期承诺。
- 生产由 Go 同源托管静态构建产物（`musiclib serve --web-dir web/dist`）；Node 仅用于构建；不引入 Node BFF、微服务、第二数据库、完整 shadcn/TanStack 套餐。CSP `connect-src 'self'`、`script-src 'self'`（无内联脚本）、无外部资源。
- 本机 HTTP 边界：仅回环监听（默认 `127.0.0.1:8787`）、同源、`Host`/`Origin` 校验、无 CORS/登录、5s 请求超时、路径安全的静态回退；局域网/手机访问与真实库写入需另行授权。

## 3. 架构技术债登记与偿还计划（必须偿还，明确时点）

> 技术债不是永久豁免；按下列时点偿还，不为行数指标拆分，也不在未记录豁免的情况下继续堆积。

| 编号 | 技术债（事实） | 不还的后果 | **何时还（触发/时点）** | 偿还内容/完成标准 | 状态 |
| --- | --- | --- | --- | --- | --- |
| **TD-1** | `internal/core/summary.go` 含展示/CLI 文本与 Shell 引用（`RenderPlanSummary`、`CleanText`、`ShellQuote` 等，332 行），与“展示归 App”冲突 | R-003b 新增“加入收藏”摘要/审批提示/命令若继续写在 Core，会让展示与业务规则继续纠缠、Core 更难测 | **R-003b 任何业务实现代码开始之前**（本次先于 R-003b 编码完成）；不要求大规模重构，仅一笔独立小重构 PR | 展示/Shell 函数与相关测试迁到 `internal/app`（如 `summary.go`/`summary_test.go`/`shellquote_test.go`）；输出字节与 CLI 行为不变；Core 不再含展示/CLI 文案 | **Done**：PR #16 已合入（merge `db171e6`，最终 head `dd7ed01`；验收记录见 `docs/reports/TD-1-TD-3.md`） |
| **TD-2** | `internal/core/proposal.go` 1,045 行、Core 非测试约 1,641 行（单包） | 职责混杂/重复规则/不合理依赖会降低可维护性；但**行数仅是提醒，不是拆分指标** | **Slice 3（DigitalCopy/FileSet/StorageLocation）实现前做一次评估**；只有出现职责混杂、重复规则、不合理依赖或测试维护成本过高等实际问题时，才提出小范围重构并单独立项；**不以超过 2,000 行为强制拆包条件** | 若评估认为需要：在同一 Go 模块与同一 SQLite 账本内按子域做小范围拆分（不拆微服务），行为不变、门禁通过、import 方向检查通过；若无需拆分则记录评估结论并保持现状 | **待 Slice 3 前评估** |
| **TD-3** | 缺自动化架构依赖门禁（此前仅靠约定） | 可能为方便让 core 直接 import storage/adapters 或 `os/exec`，静默破坏边界 | **与 TD-1 同批完成**（先于 R-003b 编码） | 新增 `internal/architecture/architecture_test.go`：用 `filepath.WalkDir` **递归**解析 `internal/core` 及所有子包的非测试 `.go` 文件（跳过 `_test.go`），禁止 import storage/adapters、`database/sql`、`net`/`net/http`、`os`、`os/exec`、`io/ioutil`、`syscall`；遍历/读取/解析错误与空目录 fail-closed，违规输出具体仓库相对文件路径；含 `TestScanCoreImportsFailClosed`（子包注入、别名 import、解析错误、缺目录/空目录自测）；纳入 `go test ./...` | **Done**：PR #16 已合入（merge `db171e6`，最终 head `dd7ed01`；验收记录见 `docs/reports/TD-1-TD-3.md`） |
| **TD-4** | `ARCHITECTURE.md`/`PRODUCT.md` 曾停留在早期骨架描述 | 审阅者/其他 AI 被过期文档误导 | **本次更新即写回基线**；此后任何边界/目录/迁移变更在任务卡 Definition of Done 中要求同步更新 | 基线文档反映实际分层、边界与技术债；后续 PR 检查文档同步 | **本次完成**（随基线更新 PR 合入） |

**偿还顺序**：① 本次更新基线文档（TD-4，已完成）；② R-003b 编码前：TD-1 + TD-3（**已完成**：PR #16 合入 `db171e6`）；③ R-003b：按 §2 边界实现，不新增展示/IO 边界债；④ Slice 3 前做 TD-2 评估，有实际问题再提出小范围重构；⑤ 持续 TD-4。TD-1/TD-3 已按期在 R-003b 编码前偿还，不存在临时豁免。

## 4. 数据与迁移边界

- 当前 schema 由 `internal/storage/migrations/001_initial.sql` 定义；R-003b 仅拟新增 `002_collection_claim_decisions.sql`（append-only 审计表，additive；待审 SQL 见 `docs/design/proposed-sql/002_collection_claim_decisions.sql`；**未执行、未放入 migrations**，需独立复审与 Owner 批准后才可创建）。
- 现有表/列不变：`collection_items` 继续使用 `kind`/`release_id` 等已有列；不建 DigitalCopy/FileSet/StorageLocation 表（留 Slice 3）。
- Storage 层扩展只读证据读取：`Catalog.LookupRelease` 读取 schema 已有 `label`、`catalog_number`、`barcode`、`country`、`format`、`year_precision` 与 `release_artists.credited_name`（R-02 证据展示；不改表）。
- 迁移回滚/恢复：forward-only（无自动 DOWN）；迁移事务失败回滚到迁移前；未知 COMMIT 结果按 fail-closed 流程查备份；成功后如需撤销，使用迁移前可信备份恢复（需人工批准，会丢失迁移后写入）或 Owner 批准的前向补偿迁移；用合成/测试库演练，不在真实库试跑。

## 5. 尚未批准/后续设计（不冻结）

- `Work`/`Recording`/`Track` 等完整音乐领域模型与关系基数（DEV-003 后续设计）。
- `Digital Copy` / `File Set` / `Storage Location` / `File` 的详细 DDL、备份校验记录与状态推导实现（Slice 3 设计；概念与规则已见 `docs/PRODUCT.md` §3/§5）。
- `Box` / `Tag` 表与多箱多标签设计（Slice 2）；`field_change_log` 等轻量偏好/字段变更日志；类 0 退役/删除实现；类 1/2 编辑入口与任务型 API（均属 PRODUCT §7.2 已定方向下的待设计实施项）。
- Gallery 后续：列表分页控件、真实封面、`audit_summary` 之外的历史摘要、PWA/手机/局域网/TLS、并发读写读取策略（另行设计）。
- 文件复制归档（R-004）、标签写入（R-005）、旧数字曲库（Slice 5）、AI 淘碟（Slice 6–7）、PWA/播放器适配（后续）；均需单独任务卡与授权。
- R-003b 收藏入库写入（含迁移 002 执行）当前**未授权**；仅在 Owner 明确批准任务卡与迁移后才实施。
