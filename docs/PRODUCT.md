# MusicLib v0.5 — 私人唱片馆产品与 Go Core 开发基线

> **文档状态：** v0.5 设计基线的 Markdown 工作版；不是已实现功能说明。  
> **原始基线：** `MusicLib_v0.5_开发基线.docx`（2026-12-26）  
> **建议仓库位置：** `docs/PRODUCT.md`  
> **本次整理：** 按原 Word 第 1–12 章的产品规则重组，修复代码块与表格，并依据 DEV-000～DEV-002 的用户执行报告更新工程状态；不擅自冻结 DEV-003 待定的详细数据模型。

## 0. 一句话定位

MusicLib 是一个**以个人收藏账本为中心的私人唱片馆**：把实体唱片、独立取得的数字版本、个人命名规则、归档关系和聆听档案连接起来。AI、第三方音乐数据库和识别工具提供候选、证据及提案；**收藏者拥有最终裁决权**。

目标是自用，而非商业化平台。最先要做成的体验是：**扫码 / 输入条码 → 选择候选发行版本 → 人工确认 → 认领一件收藏 → 贴标签 / 入箱 → 唱片墙更新**。

## 1. 原则与不做事项

### 1.1 不可妥协的原则

1. **Core 自研。** MusicLib 自己维护收藏事实、实体身份、个人权威词典、匹配裁决、分类与操作状态。外部 API / 开源工具只能通过 Adapter 提供候选或技术能力，不能成为收藏账本的事实来源。
2. **Go + SQLite。** 采用 Go 模块化单体；SQLite 是唯一权威收藏账本。CLI、将来的本地 HTTP API / PWA、Agent 接口复用同一业务服务，不各写一套判断逻辑。
3. **原件不变。** 原始音频及其附件默认只读；归档、转码和标签编辑仅作用于经审批生成的副本。任何真实写入必须可验证、可审计、可恢复，并且不越过人工审批。
4. **证据不等于事实。** 外部元数据及 AI 结果必须附来源；无法确认同一发行、录音或作品时，合法结果是 `unknown`，不能强行合并。
5. **个人偏好与来源事实分离。** 可以按个人喜好显示“陶喆”，同时保留发行物中的 `David Tao` 等原始署名和外部标识。
6. **可迁移。** 开发环境是 macOS 宿主机上的 Linux ARM64 VM，部署目标是 Linux AMD64/ARM64 NAS；业务数据、绝对路径、软件配置与音乐文件分离。

### 1.2 明确不做

首阶段不做多租户、账户系统、微服务、Redis/Kubernetes、插件市场、重写播放器、整箱 AI 识别，也不为尚未验证的功放/播放器链路提供完成承诺。不要因为技术可做，就把它变成 P0 的前置条件。

## 2. 核心体验与分期

| 阶段 | 范围 | 验收方向 |
| --- | --- | --- |
| **P0 / Slice 1** | 最小 Go Core：Artist、Release、CollectionItem；新增、查询、修改显示偏好；离线持久化 | 重启后仍能正确读取；基础查询和幂等语义可测试 |
| **P1 / Slice 2** | 手机 PWA、扫码、版本确认、唱片墙、箱子/标签 | 用测试数据连续登记 20 张唱片；收藏件数统计正确 |
| **P1 / Slice 3** | 实体与数字文件关联、来源、正本与副本、数字统计口径 | 不把实体抓轨重复计为新收藏件 |
| **P2 / Slice 4** | 安全归档：提案、审批、Stage / Verify / Commit、审计、恢复 | 在测试文件上通过冲突、中断与恢复演练 |
| **P2 / Slice 5** | 旧数字曲库：APE+CUE、音频校验、标签修正、补正清单 | 原始文件保持不变；处理结果可核验 |
| **P3 / Slice 6–7** | AI 淘碟：条码/目录号 → 单张图片 → 整箱识别 | 能解释候选与收藏关系，保留不确定性 |
| **后续** | Navidrome / Roon 适配、播放与功放链路 | 以真实设备运行结果为准 |

产品愿景保留收藏墙、档案卡片、实体位置、来源故事、个人词典、数字归档、查重补正与淘碟辅助，但不能提前声明这些功能已实现。

## 3. 收藏身份、实例与计数

### 3.1 基本语义

- `Release`：某一具体发行版本（版本、厂牌、目录号、年代、地区等线索）。版次不明时可以暂存待确认，不允许因为标题相同就合并。
- `CollectionItem`：**一次拥有/取得的收藏实例**；实体同版买两张是两件，实体唱片抓成 FLAC 不会自动产生另一件独立取得的数字收藏。
- `File`：实际数字文件。音频文件可属于从实体生成的衍生副本，也可关联独立取得的数字收藏；**文件数量不等于唱片数量**。
- `Artist`、`Work`、`Recording`、`Release` 等音乐身份与拥有实例不同。作品/录音/发行物的关系、曲目层级及关联基数**留给 DEV-003 正式设计**。
- `Box` 与 `Tag` 代表可重叠的私人分类；`shelf_location` 是实际物理位置，不能把“放在哪个箱子里”与“属于哪个主题箱”混为一谈。

### 3.2 统计口径

| 指标 | 规则 |
| --- | --- |
| 实体件数 | `kind = physical` 的 `CollectionItem` 数；两件相同实体分别计数 |
| 发行版本数 | 已关联收藏的不同 `Release` 内部 ID 的数量 |
| 数字收藏数 | 独立获取的数字收藏实例/版本；排除实体抓轨造成的重复计数 |
| 文件数 | `File` 中标识为音频用途的条目数；不得直接等同专辑数 |
| 待归档数 | 符合 `pending` 状态的收藏实例或归档任务数；与文件数分开 |

实现时必须为每个统计口径给出测试数据、预期值和边界案例。数字收藏的去重关键与状态粒度由 DEV-003 进一步冻结。

## 4. 分层架构与技术边界

```text
PWA / 唱片墙 / 扫码 / CLI / 将来的 Agent 或 MCP
                  │
       接口层（CLI --json / 本地 HTTP API）
                  │
       Go Application Services（统一业务入口）
                  │
MusicLib Core（Catalog / Collection / Authority /
Matching / Classification / Operations）
          │                    │
    Repository 接口       Adapter 接口
          │                    │
   SQLite + Migrations   MusicBrainz / Discogs /
                        ZXing / FFmpeg / Mutagen /
                        Chromaprint / Navidrome / AI
```

- 依赖方向：Core 依赖抽象，不依赖第三方服务或某一种 UI；SQLite、外部服务、文件处理实现是边界外组件。
- 外部服务能够描述“它可能是什么”，MusicLib 决定“它在我的收藏中意味着什么”。
- SQLite 驱动优先**评估** Pure Go 方案（如 `modernc.org/sqlite`），但没有通过兼容性/故障测试前不能标记为已批准选型；构建显式 `CGO_ENABLED=0`。
- 文件操作尽量复用成熟工具，Core 自己负责提案、批准、结果校验和审计，不重新实现 FFmpeg 等底层能力。

## 5. 最小领域模型及 DEV-003 待定边界

| 概念 | v0.5 的业务责任 | 实施阶段 |
| --- | --- | --- |
| `Artist` | 稳定音乐人身份、别名、外部 ID、个人显示偏好 | P0 |
| `Release` | 某一发行版及可追溯发行线索 | P0 |
| `CollectionItem` | 一次独立拥有/取得的实例，引用发行版 | P0 |
| `Work` / `Recording` | 作品与录音身份，兼顾古典、翻唱、再版等关系 | 先设计/预留，后逐步实现 |
| `File` | 文件定位、哈希、用途、来源、校验状态 | Slice 3 |
| `SourceMetadata` | 原始条目、来源、抓取时间、证据，防止静默覆盖 | 按设计分期引入 |
| `DisplayPreference` | 个人名称和显示规则、变更历史 | P0 先支持艺人显示名 |
| `Box` / `Tag` / `ItemTag` | 多箱多标签的私人分类 | Slice 2 |
| `Proposal` / `OperationLog` | 不可变计划、审批、执行与恢复记录 | Slice 4 |

原 Word 给出了方向性关系 `Work ⇄ Recording ⇄ Release → CollectionItem → File`，**这不是可直接照抄的关系数据库 ERD**。音乐发行中的多曲目、多录音、多艺人、多实体、抓轨来源与跨实例文件引用必须在 DEV-003 讨论，再确定 `Track`、关联表和基数。

原 Word 还给出供讨论的最小 schema 草案：`artists`、`artist_aliases`、`releases`、`collection_items`、`idempotency_keys`。**该草案是候选，不是批准后的最终迁移脚本**；详细字段、唯一约束、外键和迁移顺序将在 DEV-003 评审。

## 6. 个人权威词典与匹配

### 6.1 三种信息严格分离

- `Identity`：MusicLib 内部稳定身份（例如同一位音乐人）。
- `SourceMetadata`：唱片、封套、MusicBrainz、Discogs 等原始记录与来源证据；可并存和追踪，不被个人偏好抹去。
- `DisplayPreference`：用户最终希望怎样显示、检索、命名副本。个人裁决需要留历史。

示例：“陶喆”和 `David Tao` 可以关联到同一个 `Artist`，但发行物署名继续保留；外部标识只是映射，不是内部主键。

### 6.2 匹配结果必须可解释

允许的关系等级：`same_release`、`same_recording`、`same_work`、`related_artist`、`no_match`、`unknown`。返回候选时保留来源、用于比对的字段和冲突原因；`unknown` 不是错误，是合法且重要的结果。

不能仅凭“同艺人 + 同标题”“同作品”“相似封面”自动断定同一发行/压制版本；有疑义时保留独立记录并人工确认。

## 7. 归档与安全操作合同

**原则：可验证、可审计、可恢复；仅在具备安全前提时才允许 Undo。** SQLite 事务不能横跨 NAS 文件操作形成全局原子事务；不要承诺“所有动作都能无条件撤销”。

1. **Plan（默认 dry-run）**：列明来源、目标、预期哈希、冲突、证据、操作类型、置信度，形成不可变 `plan_hash`。
2. **Approve**：人工批准与 `plan_hash` 绑定。计划发生变化必须重新审批。
3. **Stage**：在隔离暂存区复制或转换，不修改原件；分配批次和幂等键。
4. **Verify**：校验文件字节 / 哈希、格式、音轨数或时长；冲突或不匹配即停止。
5. **Commit**：同一文件系统内可使用原子重命名；跨设备/跨卷必须用可恢复状态机协调 SQLite 与文件落盘，不假设一次事务覆盖二者。
6. **Audit / Recover**：记录步骤、输入输出、操作者、时间、错误和恢复状态；中断后只安全重试或转人工修复；Undo 之前复核目标未被外部更改。

外部改动、校验失败、目标冲突、权限不足时禁止静默覆盖、盲目删除或自动推测下一步。AI 只能读取和提案，未经用户授权不可提交生产性写入。

备份必须包含 SQLite 一致性快照（SQLite Backup API 或等效一致性方式）及文件副本，恢复必须用**合成测试数据**演练。“数据损坏为零”是目标，不是当前实测结论。

## 8. 可迁移部署与接口合同

### 8.1 路径与部署

开发环境：macOS 主机上的 Linux ARM64 VM。运行目标：Linux ARM64/AMD64 NAS；macOS 编译兼容及 Windows 移植属于后续验证目标。**交叉编译成功不代表目标 NAS 已运行通过。**

示例配置（只说明可配置的根目录；不是必须使用的实际路径）：

```yaml
storage:
  database_path: /data/musiclib/data/musiclib.db
  library_root: /data/musiclib/library
  inbox_root: /data/musiclib/inbox
  staging_root: /data/musiclib/staging
  backups_root: /data/musiclib/backups
```

- 代码、SQLite、音频源、暂存、配置、备份分开。数据库建议落在 NAS 本地文件系统，**不把 SQLite WAL 数据库直接放在未经验证的 SMB/NFS 共享目录**。
- 数据库内使用逻辑存储根标识 + 相对路径，实际目录由配置或环境变量映射，迁移时避免数据库批量改绝对路径。
- 涉及本地 HTTP API 时默认仅局域网/本机可达；需有适当鉴权，绝不可直接公网暴露数据库、音乐目录或管理端点。

### 8.2 CLI / API 的共同要求

- CLI 的 `--json` 模式只向 stdout 输出机器可解析的 JSON，诊断日志进入 stderr。
- 统一错误包含稳定 `code`、`message`、`hint`；CLI 退出码应稳定并经测试。
- 对象用稳定内部 ID，列表支持稳定排序及 cursor；写请求定义 `idempotency_key` 的作用域和冲突语义。
- 提供版本、`schema_version`、`capabilities` 信息；CLI 与未来 HTTP API 共享 application service 和校验逻辑。
- 具体接口命名、JSON Schema、状态码及兼容策略留给 DEV-003 确认。

## 9. Hermes 多模型协作规范

Hermes 的 Kanban 任务按独立 profile / agent 协作，不应假设单次模型调用可以自动切分 Leader/Worker。配置参数以实际安装版本与帮助文档为准。

| 角色 | 工作 | 裁决边界 |
| --- | --- | --- |
| Owner（用户） | 优先级、产品体验、数据及文件写入批准、最终验收 | 高风险业务决定必须本人明确批准 |
| Qwen4-Max Leader | 复杂架构、schema / contract 设计、关键审查、疑难诊断 | 不因成本高就每卡全量重审；设计不等于实施批准 |
| DeepSeek V4.1 Flash Worker | 实现小切片、编写测试、修复、提交执行报告 | 严格遵循已批准文档与卡片边界 |
| Gate | `gofmt`、`go vet`、`go test`、构建、人工审批记录 | 任一门槛失败退回 |

建议流程：`Backlog → Specify → Ready → Implement & Test → Review → Done / Changes Requested`。卡片包含允许文件、禁止事项、测试与输出、成本/重试限制。并行修改使用不同 Git 分支或 worktree；不得两个 Worker 同时改同一工作树。不得未经授权推送远程仓库。

成本原则是优先用 DeepSeek 做常规代码与测试，仅用 Qwen 做设计/高风险审查；原 Word 的“80–90%”只是尝试策略，不是已经证实的费用收益。

## 10. 路线图与门禁

| 步骤 | 交付 | 通过条件 |
| --- | --- | --- |
| DEV-000 环境盘点 | Linux / Go / Git / Hermes 检查报告 | 已按用户报告完成，未独立重验 |
| DEV-001 工具链 | Go 安装与 ARM64/AMD64 构建验证 | 已按用户报告完成，Go 1.27.5、显式 `CGO_ENABLED=0` |
| DEV-002 仓库初始化 | Go skeleton、`AGENTS.md`、`docs`、本地 Git commit | 已按用户报告完成，尚未独立审仓库 |
| **DEV-003 Core 设计** | 领域 ERD、SQLite schema、外部 ID 映射、去重/确认规则、Core API 合同 | **仅设计；Qwen4-Max 提交，Copilot 评审、Owner 批准后再实现** |
| DEV-004 及后续 | 经批准的首个 Core 小切片、持久化和测试 | 以 DEV-003 审定结果拆卡，不抢跑 |
| 后续 PWA / 文件安全 | 扫码认领/唱片墙、操作状态机和备份演练 | 使用测试数据与真实门禁验证 |

DEV-002 用户报告中的本地仓库：`/home/superbrick/musiclib`；module 暂用 `example.com/musiclib`，分支 `main`；本地 commit `ecdd19bd4d113209cbc98b6c48fdf4c11d4d3c36`。根据报告 `go test ./...`、`go vet ./...`、Linux ARM64/AMD64 构建均通过，无第三方依赖、无 CGo。**这些是执行报告，不代表本 Markdown 编写方访问或重验了该仓库。**

## 11. 仓库文档职责

- `docs/PRODUCT.md`：本文件，产品目标、口径、流程、阶段验收；在产品规则变化时同步更新。
- `docs/ARCHITECTURE.md`：已批准的架构与未批准候选区分清楚。DEV-003 的详细设计先另存候选文档，不在批准前宣称冻结。
- `AGENTS.md`：Core / 文件红线、人工审批、允许修改范围、任务报告和测试约束。不要因为本文件内容类似而无审查覆盖原有规则。

建议所有代理遵守：不改/移/删原始音乐和附件；不允许 AI 擅自修改个人词典与真实账本；仅用合成 fixture；每卡记录 changed files、commands/tests、实际结果、未解决问题与 commit（如有）；禁止泄漏密钥与敏感来源。

## 12. 风险、待确认与来源

| 项目 | 当前结论 |
| --- | --- |
| `Work` / `Recording` / `Release` / `Track` / `CollectionItem` / `File` 关系 | 需 DEV-003 建模和审定；不能直接按方向性箭头建表 |
| 内部 ID、别名、外部 ID 映射及 merge / split | 需 DEV-003 定义唯一性、证据和审计语义 |
| SQLite 驱动与 schema | Pure Go 是偏好；驱动未选定、迁移方案未批准 |
| 未来 NAS 型号、权限和文件系统 | 未实机验证；构建验证不能替代部署验证 |
| 音乐收藏规模、介质比例、功放型号 | 未确认；不将其变成前期实现依赖 |
| 外部 AI / 第三方服务的隐私 | 用户应能决定上传哪些图像/路径/来源，并支持必要脱敏 |
| 远程仓库及 Go module path | 未确定；不得编造 GitHub 地址；未来变更需更新 imports |

### 版本关系与依据

本版保留 v0.4.1 的私人唱片馆、个人权威、实体/数字统一账本、补正清单、可追溯归档、AI 淘碟与播放愿景；澄清身份层级、计数、原件安全、跨平台部署和 Hermes 的模型分工。

- 原始产品设计基线：`MusicLib_v0.5_开发基线.docx`，2026-12-26（本 Markdown 的一手产品来源）。
- 工程进度：用户提供的 DEV-000、DEV-001、DEV-002 Hermes 执行报告；项目仓库代码尚未独立检查。
- Hermes 使用参考：[Kanban](https://hermes-agent.nousresearch.com/docs/user-guide/features/kanban)、[Profiles](https://hermes-agent.nousresearch.com/docs/user-guide/profiles)、[Models](https://hermes-agent.nousresearch.com/docs/user-guide/configuring-models)。

**变更管理：** 如果 Markdown 与原 Word 的产品原则出现实质冲突，应先记录差异并由 Owner 决定；不要自动把技术提案提升为已批准产品规则。
