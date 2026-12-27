# MusicLib v0.5 — 私人唱片馆产品与 Go Core 开发基线

> **文档状态：** v0.5 设计基线的 Markdown 工作版；不是已实现功能说明。2026-12-26 已按 Owner/Copilot 批准的 R-01/R-02 决定完成基线增补（见 §3、§5、§6.2、§7、§12）；2026-12-27 已按架构裁决（Miro 00:58）完成 v0.5 增补 A–E（唯一写库者、核心硬/边缘可换、写入分级、UI/API 边界；见 §1.1、§4、§7.2、§8.2、§12），未裁决/未设计项保持标注。
> **原始基线：** `MusicLib_v0.5_开发基线.docx`（2026-12-26）
> **建议仓库位置：** `docs/PRODUCT.md`
> **本次整理：** 按原 Word 第 1–12 章的产品规则重组，修复代码块与表格，并依据 DEV-000～DEV-002 的用户执行报告更新工程状态；2026-12-26 纳入已批准的 R-01 收藏口径/数字副本模型、R-02 版本身份边界与收藏入库合同（Miro 19:25 / 19:30 / 19:39 / 19:54）；2026-12-27 纳入 v0.5 增补 A–E（原位更新 + 变更记录）；不擅自冻结尚未实现的详细数据模型。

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
7. **收藏事实由人工显式建立。** 扫描、识别、归档、复制、备份、外部候选和 AI 结果都不能自动创建 `CollectionItem`；收藏事实只由收藏者显式“加入收藏/认领”动作产生，并与不可变提案摘要的人工批准绑定。
8. **业务事实只有一份，界面与来源可替换。** 收藏事实、版次结论、计数口径与裁决规则只在 Go Core/账本引擎中维护，对外只通过版本化 API 与任务型命令暴露；界面技术栈、入口与外部来源适配器可替换，但不得复制、下放或绕过账本规则（核心硬、边缘可换；详见 §4 与 `docs/ARCHITECTURE.md` §2）。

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
- `CollectionItem`：**一次拥有/取得的收藏实例**；实体同版买两张是两件，实体唱片抓成 FLAC 不会自动产生另一件独立取得的数字收藏。另行购买同专辑数字版本 = 新增一份独立 `CollectionItem`（`kind=digital`）；复制文件、复制到另一存储位置或备份都**不新增** `CollectionItem` 或数字版本。`CollectionItem` 只由人工显式“加入收藏/认领”动作创建。
- `File`：实际数字文件。音频文件可属于从实体生成的衍生副本，也可关联独立取得的数字收藏；**文件数量不等于唱片数量**。文件数量单独统计，不作为实体/数字收藏或发行版本计数依据。
- **数字副本与存储概念（与 `CollectionItem` 区分）**：
  - `Digital Copy`：数字文件的一套来源（属于某个 `CollectionItem`，如实体 CD 的抓轨副本或独立购买数字版的来源）；
  - `Provenance`：数字副本来源类型，至少区分 `cd_rip` 与 `digital_purchase`（未来可扩展其他）；
  - `File Set`：一套逻辑数字文件（曲目、封面、清单等；可为尚未扫描/未登记）；
  - `Storage Location`：某 `File Set` 的存放位置（本地、NAS 等；首阶段实际管理本地与 NAS，模型预留其他设备/云端）；同一套文件可有多个存储位置，多个位置不增加收藏数量。
  - 数字化状态（已抓轨 / 已购买数字版 / 未发现数字副本）与备份状态（已备份 / 未验证备份）应从关联记录推导，避免用户重复手填；**未扫描到文件不能断言“从未抓轨”；仅有 FLAC 文件不等于已备份；备份完整性以独立副本及校验结果为准**。允许手工登记暂未扫描/未导入的数字副本，但必须标记为“未验证”。
  - 收藏事实与具体 Release 版次确认解耦：可先确认“我拥有这张 CD / 已购买该数字版”并建立收藏记录，具体版次保持 `pending_confirmation`，后续用条码、目录号等证据补齐。
- `Artist`、`Work`、`Recording`、`Release` 等音乐身份与拥有实例不同。作品/录音/发行物的关系、曲目层级及关联基数**留给 DEV-003 正式设计**。
- `Box` 与 `Tag` 代表可重叠的私人分类；`shelf_location` 是实际物理位置，不能把“放在哪个箱子里”与“属于哪个主题箱”混为一谈。

### 3.2 统计口径

| 指标 | 规则 |
| --- | --- |
| 实体件数 | `kind = physical` 的 `CollectionItem` 数；两件相同实体分别计数 |
| 发行版本数 | 已关联收藏的不同 `Release` 内部 ID 的数量；**可包含已关联的 `pending_confirmation` Release，但必须单列“待确认版次”，不得展示为已确认版次数量** |
| 数字收藏数 | `kind = digital` 的 `CollectionItem` 数；每份独立购买/取得各计 1；排除实体抓轨、复制文件或备份造成的重复计数 |
| 文件数 | `File` 中标识为音频用途的条目数；不得直接等同专辑数/收藏数 |
| 待确认版次数 | 与已关联收藏相关、`status = pending_confirmation` 的不同 `Release` 数（单列，不并入已确认版次） |
| 数字化 / 备份状态 | 单列展示，由 Digital Copy / File Set / Storage Location 及校验记录推导；不计入收藏件数 |
| 待归档数 | 符合 `pending` 状态的收藏实例或归档任务数；与文件数分开 |

实现时必须为每个统计口径给出测试数据、预期值和边界案例。数字副本/文件集/存储位置的具体表结构与粒度按 Slice 3 设计分期确定，不在未审批前固化。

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

### 4.1 边界增补（2026-12-27 v0.5 增补 A–E，已按裁决接受）

| 分类 | 内容 |
| --- | --- |
| **不可换（账本规则）** | 收藏事实、版次结论、计数口径、批准确认与审计、原始文件只读、迁移/备份纪律 |
| **可换（边缘实现）** | UI 技术栈（SSR / SPA / PWA）、HTTP 外壳、外部来源适配器（仅候选/证据）、命名模板与配置、导入整理流程 |

- **唯一写库者（Ledger Engine，增补 E）**：只有 `internal/storage` 持有可写 SQLite 句柄、事务边界、幂等与审计落库；它只接受任务型领域命令，不暴露通用 SQL；Core / App / Adapters / HTTP 层一律不得 import `database/sql`，只能通过只读接口或账本引擎命令访问数据。写句柄不得越过 Storage 边界（由架构负向测试检查 import、调用路径与函数签名）。
- **UI 与 API（增补 D）**：HTTP API 按用户任务建模而不是暴露数据库 CRUD；前端（含将来的 TS SPA/PWA）只展示、交互、调用同源 API，不复制身份/计数/审批规则；前端技术选择是可逆决定，API 契约才是长期承诺。当前 Gallery = Go 只读 API + 最小 React/TypeScript/Vite（Node 仅构建期，生产由 Go 同源托管静态产物，无 Node BFF、无第二数据库）。
- **写入分级（增补 C）**：见 §7.2；Core 不变量 ≠ 审批流程。

## 5. 最小领域模型及 DEV-003 待定边界

| 概念 | v0.5 的业务责任 | 实施阶段 |
| --- | --- | --- |
| `Artist` | 稳定音乐人身份、别名、外部 ID、个人显示偏好 | P0 |
| `Release` | 某一发行版及可追溯发行线索 | P0 |
| `CollectionItem` | 一次独立拥有/取得的实例，引用发行版 | P0 |
| `Work` / `Recording` | 作品与录音身份，兼顾古典、翻唱、再版等关系 | 先设计/预留，后逐步实现 |
| `File` | 文件定位、哈希、用途、来源、校验状态 | Slice 3 |
| `Digital Copy` / `Provenance` | 数字文件来源副本（`cd_rip` / `digital_purchase` 等），属于某 `CollectionItem`；不增加收藏件数 | Slice 3 设计/实现 |
| `File Set` / `Storage Location` | 一套逻辑数字文件及其存放位置（本地/NAS 优先，预留其他）；同一 File Set 可多位置，多位置不增加收藏 | Slice 3 设计/实现 |
| `SourceMetadata` | 原始条目、来源、抓取时间、证据，防止静默覆盖 | 按设计分期引入 |
| `DisplayPreference` | 个人名称和显示规则、变更历史 | P0 先支持艺人显示名 |
| `Box` / `Tag` / `ItemTag` | 多箱多标签的私人分类 | Slice 2 |
| `Proposal` / `OperationLog` | 不可变计划、审批、执行与恢复记录 | Slice 4 |
| `CollectionClaimDecision`（收藏入库/版次裁决审计） | append-only 记录人工加入收藏、版次选择/待确认关联、证据与批准摘要；与业务行同事务；不复用仅面向外部身份的 `identity_decisions` | R-003b 方案（待单独授权） |

- `CollectionItem` 可关联 `pending_confirmation` 的 `Release`（先登记拥有事实、版次后补），不自动把 pending 升级为 confirmed。
- `Digital Copy`、`File Set`、`Storage Location` 为 Slice 3 设计/实现概念；R-003b 首版不建这些表、不做文件复制/标签写入。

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

**身份结论分层（已批准）**：
1. **本地证据匹配（仅候选）**：本地标签（Album/Artist/Year 或 Date 解析年；不使用文件夹名）与目录库匹配只产生候选，并保留来源/字段/差异，不代表具体版次已确认。
2. **人工选择候选**：`--choose-release` 等显式选择只表示人工选择了候选；`pending_confirmation` 候选仅在显式“加入收藏”场景下可作为“待确认版次”关联，绝不自动升级状态；人工选择不等于确认压片、地区、介质、再版等具体版次细节。
3. **人工确认具体版次**：需要带证据/理由的显式人工动作并写入 append-only 审计；本地证据不足时不得自动确认。本地新建 Release 无更强证据时一律 `pending_confirmation`（title/year 来自本地标签，`year_precision` 默认 `unknown`，label/catalogue/barcode/country/format 留空）。
4. 年份不一致需额外显式确认并记录理由；`unknown` / `no_match` 仍是合法结果。

## 7. 归档与安全操作合同

**原则：可验证、可审计、可恢复；仅在具备安全前提时才允许 Undo。** SQLite 事务不能横跨 NAS 文件操作形成全局原子事务；不要承诺“所有动作都能无条件撤销”。

1. **Plan（默认 dry-run）**：列明来源、目标、预期哈希、冲突、证据、操作类型、置信度，形成不可变 `plan_hash`。
2. **Approve**：人工批准与 `plan_hash` 绑定。计划发生变化必须重新审批。
3. **Stage**：在隔离暂存区复制或转换，不修改原件；分配批次和幂等键。
4. **Verify**：校验文件字节 / 哈希、格式、音轨数或时长；冲突或不匹配即停止。
5. **Commit**：同一文件系统内可使用原子重命名；跨设备/跨卷必须用可恢复状态机协调 SQLite 与文件落盘，不假设一次事务覆盖二者。
6. **Audit / Recover**：记录步骤、输入输出、操作者、时间、错误和恢复状态；中断后只安全重试或转人工修复；Undo 之前复核目标未被外部更改。

外部改动、校验失败、目标冲突、权限不足时禁止静默覆盖、盲目删除或自动推测下一步。AI 只能读取和提案，未经用户授权不可提交生产性写入。

### 7.1 收藏入库合同（已批准）

1. 仅当收藏者显式“加入收藏”且批准与不可变提案摘要（`request_hash`）绑定后，才可写入 `CollectionItem`；扫描、识别、归档、复制、备份、抓轨永不自动创建 `CollectionItem`、数字副本或收藏关系。
2. 单事务写入：事务内重新复核目录库与已有收藏数量/状态；同一事务完成必要 Artist/Release/Release_Artists、`CollectionItem`、append-only 审计记录与幂等记录；任一失败零写入。
3. 幂等与重放：同一批准请求重放返回原 `CollectionItem` ID、不新增记录；有意再次取得一份独立收藏必须重新生成提案、展示已有数量与本次新增含义、再次人工批准，系统内部生成独立 claim/幂等标识（不让用户手工计算序号）。
4. 未知提交结果不自动重试，返回可诊断错误；以相同幂等键/摘要重试安全；禁止更换键重试以防重复。
5. R-003a 仅审批验证、零写入；R-003b 收藏入库写入必须在文案与结果上与 R-003a 明确区分；原始文件只读，收藏入库首版不复制文件、不改标签。

### 7.2 写入分级（2026-12-27 v0.5 增补 C，已定方向；实现按后续任务卡单独授权）

**原则：Core 不变量 ≠ 审批流程。** 所有写入都走 App → 账本引擎（Storage），Core 做对应的不变量校验；只有改变「收藏身份 / 计数 / 版次结论」的操作才需要提案 + 显式确认。不得把 R-003b 的提案哈希/确认哈希泛化为每次字段编辑的前置仪式。

| 级别 | 范围 | 门禁与审计 |
| --- | --- | --- |
| **类 0（最重）** | 改 `kind`、换 `release_id`、合并/拆分 Release、删除/移除收藏件 | 改变账本含义：提案级预览 + 显式确认 + append-only 审计；**收藏移除原则设计为退役/保留历史，不做物理删除**（本轮不实现） |
| **类 1（个人偏好）** | `notes` / `shelf_location` / `condition` / `price`、显示名、未来的 Tag / Box、封面选择 | 编辑→保存：字段校验 + append-only 变更历史；不重新识别 Release、不覆盖来源元数据；既有范式 `display_preferences` + `display_preference_history`（Tag/Box 表属 Slice 2 设计） |
| **类 2（事实修正）** | (a) 本地 `pending_confirmation` Release 的字段纠正：轻确认 + 记录 reason + 保留旧值；**不得借改字段把 `pending_confirmation` 升级为 `confirmed`**（版次确认仍是 §6.2 的独立显式动作）<br>(b) 已确认 Release 的年份/厂牌/目录号/外部身份修正，或换 `release_id`：提案级——预览影响范围 + 确认 + append-only 审计；`SourceMetadata` 永不覆盖（§1.1.5） |
| **类 3（文件操作）** | 音频标签写入、批量重命名、移动、覆盖、删除 | 维持 §7 / R-004 / R-005 门禁：预览 Diff → 明确批准 → 受控执行 → 验证/审计/恢复；原始文件默认只读 |

- 撤销：类 1 用反向编辑（历史保留）、类 2 用补偿记录、类 3 用副本/备份恢复。
- **不做万能审批引擎或万能变更表**：各类用各自领域的 append-only 表（认领用 `collection_claim_decisions`；偏好/字段编辑的轻量变更日志属待设计项）。
- 前端/API 防复制：HTTP API 按任务建模（如偏好 PATCH、修正先返回影响预览再确认），允许字段与动作由 Go 返回，前端只渲染；服务端是唯一权威。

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
- **API 按用户任务建模**，不暴露表级 CRUD；版本化（当前 Gallery 只读接口族为 `/api/v1`，见 `docs/design/GALLERY-MVP-THIN-SLICE.md`）；本机接口默认仅回环、同源、`Host`/`Origin` 校验、CSP，无 CORS/登录/外部资源；任何真实库写入仍需单独授权。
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
| **R-01 收藏口径（已解决）** | 2026-12-26 Owner/Copilot 确认并纳入 §1.1、§3.1、§3.2、§5、§7.1：收藏按独立取得/拥有的资产计数；CD+抓轨=1 收藏，另购数字=+1，复制/备份不增加；区分 CollectionItem / Digital Copy / Provenance / File Set / Storage Location；数字化与备份状态由记录推导；未扫描≠未抓轨、仅有 FLAC≠已备份；允许人工登记未验证数字副本；收藏事实与版次确认解耦 |
| **R-02 版本身份边界（已解决）** | 2026-12-26 Owner/Copilot 确认并纳入 §6.2、§7.1：本地证据匹配（候选）≠人工选择候选≠人工确认版次；本地新建 Release 默认 `pending_confirmation`；年份不一致需显式确认并记录理由；`pending_confirmation` 候选仅可显式作为待确认版次关联，不自动升级 |
| **v0.5 增补 A–E（已按 2026-12-27 裁决接受）** | A 业务事实只有一份/界面与来源可替换（§1.1.8）；B 核心硬/边缘可换边界表（§4.1）；C 写入分级类 0/1/2/3 与「Core 不变量 ≠ 审批流程」（§7.2）；D UI/API：任务型 API、前端不复制规则、前端可替换/API 契约长期（§4.1、§8.2）；E 唯一写库者 Ledger Engine（§4.1、ARCHITECTURE §2.1）；未设计项已标注 |

**变更记录**：
- 2026-12-26 v0.5 基线增补（Miro 19:25 / 19:30 / 19:39 / 19:54）——纳入 R-01/R-02 已确认规则、数字副本概念与收藏入库合同。
- 2026-12-27 v0.5 基线增补（按 Miro 00:58 架构裁决，原位更新 + 本变更记录）——纳入 A–E：唯一写库者 Ledger Engine、核心硬/边缘可换、写入分级（类 0–3、删除原则为退役/保留历史）、UI/API 与前端边界、Gallery 路线（Go 只读 API + 最小 React/TS/Vite，Node 仅构建期）。**待设计/未实现（不冻结）**：Tag/Box 表（Slice 2）、`field_change_log` 等轻量变更日志、类 0 退役/删除实现、类 1/2 编辑入口与 API、真实封面、分页控件、PWA/手机/局域网、并发读写读取策略。
- 所有实现仍须按阶段单独任务卡审批（R-003b 写入/迁移执行、R-004/R-005/DEV-006、真实库操作与 Gallery 编码按各任务卡裁决；PR 合并需 Owner 明确授权）。

### 版本关系与依据

本版保留 v0.4.1 的私人唱片馆、个人权威、实体/数字统一账本、补正清单、可追溯归档、AI 淘碟与播放愿景；澄清身份层级、计数、原件安全、跨平台部署和 Hermes 的模型分工。

- 原始产品设计基线：`MusicLib_v0.5_开发基线.docx`，2026-12-26（本 Markdown 的一手产品来源）。
- 工程进度：用户提供的 DEV-000、DEV-001、DEV-002 Hermes 执行报告；项目仓库代码尚未独立检查。
- Hermes 使用参考：[Kanban](https://hermes-agent.nousresearch.com/docs/user-guide/features/kanban)、[Profiles](https://hermes-agent.nousresearch.com/docs/user-guide/profiles)、[Models](https://hermes-agent.nousresearch.com/docs/user-guide/configuring-models)。

**变更管理：** 如果 Markdown 与原 Word 的产品原则出现实质冲突，应先记录差异并由 Owner 决定；不要自动把技术提案提升为已批准产品规则。
