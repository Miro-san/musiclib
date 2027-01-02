# 决策记录

> 只记录**已做出的决定**与**明确待决的问题**。决定的完整讨论过程在 Git 历史中（清理前的完整文档见提交 `a58b621`）。
> 新决定追加到表尾，编号不复用；推翻旧决定时新增一条并标注"取代 #N"。

## 已决定

| # | 日期 | 决定 |
| --- | --- | --- |
| 1 | 2026-12-26 | Go **模块化单体** + SQLite **唯一权威账本**；不做微服务、不做运行时插件框架；构建显式 `CGO_ENABLED=0`；部署目标 Linux NAS（amd64 / arm64）。 |
| 2 | 2026-12-26 | 默认只用 Go 标准库；新增第三方依赖需提案批准。已批准：`modernc.org/sqlite` v1.64.0（纯 Go）。 |
| 3 | 2026-12-26 | 迁移 forward-only：`internal/storage/migrations/NNN_*.sql` 按序、单事务、SHA-256 checksum、迁移前备份；未知提交结果 fail-closed。默认备份目录 `<db目录>/backups/` 不自动创建。 |
| 4 | 2026-12-26 | 初始 schema 12 表（原 DEV-003 Q1）；证据/偏好/外部映射用多态引用 + SQLite 触发器写入时校验（Q6）；`Work` / `Recording` / `Track` 不在初始 schema，未来 Recording↔Work 采用 N:M（Q3）。 |
| 5 | 2026-12-26 | **R-01 收藏口径**：按独立取得的资产计数；CD + 抓轨 = 1；另购数字版 +1；复制/备份/多位置不增加；区分 CollectionItem / Digital Copy / Provenance / File Set / Storage Location；数字化与备份状态由记录推导；未扫描 ≠ 未抓轨，仅有 FLAC ≠ 已备份。 |
| 6 | 2026-12-26 | **R-02 版次身份分层**：本地证据匹配（候选）≠ 人工选择候选 ≠ 人工确认版次；本地新建 Release 默认 `pending_confirmation`；年份不一致需显式确认并记录理由；pending 不自动升级。 |
| 7 | 2026-12-26 | **收藏入库合同**：仅人工显式"加入收藏"才写 `CollectionItem`；单事务写业务行 + 审计 + 幂等；重放返回原结果；有意再加一份需新请求；未知提交结果不自动重试。 |
| 8 | 2026-12-26 | 归档分支首版基线 Q-A～Q-G（归档根可配置、默认命名模板、标签白名单 5 项、ffprobe 只读、第一阶段不联网、`plan` + `apply --approve`、只做一张样本专辑）。详见 [branches/archive.md](branches/archive.md)。 |
| 9 | 2026-12-26 | 代码行数不是拆包指标；只在出现职责混杂、重复规则、依赖不当时做小范围重构。 |
| 10 | 2026-12-27 | **采纳"内核 → 分支"路线**：内核只管收藏账本（[CORE.md](CORE.md)），其余功能做成分支；先完成内核 v1 再扩展分支（[ROADMAP.md](ROADMAP.md)）。 |
| 11 | 2026-12-27 | `File` / `Digital Copy` / `File Set` / `Storage Location` / `Provenance`、`Box` / `Tag`、`Work` / `Recording` / `Track` 归分支，不进内核表；内核只保证 K2 计数口径不被它们破坏。 |
| 12 | 2026-12-27 | 旧 R-003b 方案（`plan --collect` + `collection_claim_decisions` 绑定归档提案）作废；收藏入库改为内核命令 `AddItem`，归档分支调用它。 |
| 13 | 2026-12-27 | 开发环境改为 macOS（Apple Silicon）直接开发；原 Linux VM 流程与 Hermes 多模型分工不再作为项目规范。 |
| 14 | 2026-12-27 | 文档精简：删除历史任务卡、验收报告、过时设计稿；以后任务说明写在 PR 里，`docs/` 只保留当前有效的产品、内核、架构、路线、决策与分支文档。 |
| 15 | 2026-12-27 | 内部主键方案定为随机 **UUID v4 `TEXT`**（Go 标准库 `crypto/rand`，零新依赖，多设备同步不撞号）。 |
| 16 | 2026-12-27 | 新增与分支无关的追加式裁决审计表 `ledger_decisions`（迁移 `002_ledger_decisions.sql`），记录 `claim_collection` 与 `confirm_release`，不耦合任何分支提案字段。 |
| 17 | 2026-12-27 | 正式前端（B3 Web / PWA）采用 **React + TypeScript + Vite**（配合 Tailwind CSS v4 与纯 TypeScript 封面环境取色，未引入 `@material/material-color-utilities`）；前端构建的静态产物通过 Go `embed` 打入单个二进制部署至 Linux NAS，NAS 端不依赖 Node.js。设计基线见 [branches/design.md](branches/design.md) 与 [branches/gallery.md](branches/gallery.md)。 |
| 18 | 2026-12-27 | 采纳 `tidy` 体检/清洗引擎与文件标准（[FILE-STANDARD.md](FILE-STANDARD.md)）：`internal/hygiene` 纯规则包（第 5 组架构门禁禁止 IO/DB/网络/外部进程/`adapters`）、只读 `doctor` 编排在 `internal/app`、纯 Go `internal/adapters/rawmeta` 只读容器解析、`.lrc` 与对应曲目同目录同基名、`Booklet/` 仅收纳附件、v1 移除 `--move-processed`（严守 K9）。 |
| 19 | 2026-12-27 | 批准两项纯 Go 零 CGo 依赖供 `tidy` 写入阶段使用：`golang.org/x/text`（仅用于 `unicode/norm` NFC 规范化）及将已有间接依赖 `golang.org/x/sys` 升为直接依赖（用于 Linux `renameat2` / macOS `renamex_np` 整张专辑原子不覆盖落位）。 |
| 20 | 2026-12-28 | 取消 `tidy` / `doctor --lookup` 的离线手填降级模式：启用外部查库时，如缓存未命中且网络离线、超时或查库服务不可用，直接 fail-closed 拦住报错（退出码 `5`，错误码 `LOOKUP_OFFLINE`），不静默降级；纯本地文件体检使用不带 `--lookup` 的 `doctor`。 |
| 21 | 2026-12-28 | **分支整合路线（Owner 批准）**：`#33` 优先合入；选 `#34` 为唯一写入主线；停用 `#32` 写入引擎，仅移植其独有能力（Apple → MusicBrainz 降级、`H-011` 三级垃圾标签清理、`H-109` 隐私原子处理、FLAC 前置 ID3v2 / 64 KiB 尾部扫描）；B3 仅摘取前端提交 `527569c` + 评审补丁；旧 PR `#22`～`#26`、`#32` 关闭归档。 |
| 22 | 2026-12-28 | `File` 与 `FileSet` 基数（原 Q4）定为 **N:1 单一归属**（文件记录属于具体位置的文件集；未来按内容去重时再独立建模）。 |
| 23 | 2026-12-28 | 保留一层 `Disc NN` 多碟目录与 `Booklet/` 附件目录；附件建立清单并记录大小与 SHA-256，不解析 PDF 正文。 |
| 24 | 2026-12-28 | `tidy` 默认只整理文件、不自动建藏品；仅显式 `--claim` 或单专辑 `--attach-item` 才入账，有入账意图时 `apply` 和 `resume` 都必须传 `--db`。 |
| 25 | 2026-12-28 | 同名艺人仅在唯一命中时自动建议复用，同名候选不自动取第一条；`Various Artists` 作为受控合辑实体。 |
| 26 | 2026-12-28 | `H-010` FLAC 前置/尾部非标准数据清洗仅作用于暂存副本，校验解码 PCM、`STREAMINFO` MD5、图片与特殊元数据块。 |
| 27 | 2026-12-28 | 封面策略：原图（含 PNG）作为档案保留，JPEG 95 作为展示或设备兼容副本；已有 JPEG 保持原始字节。 |
| 28 | 2026-12-29 | 多图仅替换选定主图。FLAC / APIC 采用唯一 type 3，MP4 采用唯一 `covr` 的首个 `data`，单图沿用原选择。其余图片连同块头逐字节核验。结构异常、角色歧义或验证失败即停止。H-010 只复制已确认边界的原生 FLAC 区间，禁止重新编码。 |
| 29 | 2026-12-29 | B4 外部候选源（MusicBrainz 实体图谱与 Discogs 实体版次/证据）严格限定在 `internal/adapters/lookup` 只读适配层与独立文件缓存，绝不自动写入账本或自动合并同条码版次（PR `#37` / `#39`）。 |
| 30 | 2026-12-29 | 新增只读收藏快照导出 `musiclib export-catalog`（`catalog_snapshot/v1`），严格遵循 K2 口径、静止库只读、排他原子发布与隐私脱敏，供外部伴随工具只读消费（PR `#39`）。 |
| 31 | 2026-12-29 | B3 展厅采用 schema v5 `gallery_*` 9 表（`005_gallery_tables.sql`，3 层 `Work → Recording → Release` 模型）；`musiclib serve` 默认严格只读，仅在显式 `--gallery-state` 时启用独立单连接写池写轻量展厅状态（遇锁返回 HTTP 503 `DATABASE_BUSY`），严禁写入内核表；离线同步 `musiclib gallery sync` 仅只读消费 B2 `asset_*` 与本地文件（PR `#40` / `#41`）。 |
| 32 | 2026-12-29 | 仓库采用 MIT 开源许可证（根目录 `LICENSE`）；唱片店扫码对照「手里这版与家里那版」（原 Issue `#29`）交由外部伴随仓库实现，不纳入当前 MusicLib 内核/B3 排期。 |
| 33 | 2026-12-31 | 古典馆后端 PR-B1（契约 `MusicLib_Classical_Hall_Contract_V3.2.md`）：新增分支迁移 `007_classical_gallery.sql`（schema **v7**：28 表 / 34 显式索引 / 25 触发器，仅扩展 `gallery_*` 表，零改动内核表与 Pop 行为）；批准引入纯 Go 零 CGo 依赖 `gopkg.in/yaml.v3` 仅用于 `musiclib classical seed` 本地 YAML 预演/幂等导入（默认 dry-run，`--apply` 写库，严禁自动新建 Core `artists`/`releases`/`collection_items`）；新增 4 个只读 HTTP 接口（`/api/v1/classical/composers`、`/api/v1/classical/composers/{artist_id}/works`、`/api/v1/classical/works/{work_id}`、`/api/v1/classical/search-index`）。 |
| 34 | 2027-01-01 | 全库搜索底座与古典版本扩展（`feat/classical-search-fts5`）：复用 schema v7 已有古典字段，迁移 `008_gallery_search_fts.sql`（schema **v8**：28 业务表 + 6 FTS5 表 = 34 表，34 显式索引 / 25 触发器）仅在 `gallery_release_profiles` 新增 `edition_note` / `review_badges_json` 并建立 SQLite FTS5 `trigram` 虚拟表 `gallery_search_fts`（零新增第三方依赖、零独立搜索引擎、零改动内核表与 `web/`）；新增只读 `GET /api/v1/search?q=&limit=`（1–2 字中文短词自动走 `LIKE` 兜底）及 `musiclib gallery search-reindex` 命令；`ApplyClassicalSeed` 同事务原子重建索引，`intake` 入库后尽力刷新索引。 |
| 35 | 2027-01-02 | M2 路线 B（ROADMAP §5 运维、数据隔离与诊断）：零新增第三方依赖、零改动 `internal/core` 与 SQLite schema，新增统一独立数据目录 `--data-dir` / `MUSICLIB_DATA_DIR`（`init --data-dir` 自动建 6 个约定子目录，未传保持原 fail-closed；`serve` 只读模式允许写 `logs/server.log` 且不可写时启动 fail-fast，支持 `--log-file off`；`tidy apply` 在配置 `data-dir` 且未传 `--wal` 时默认落 `<data-dir>/state/tidy-wal-<short>.jsonl`；`gallery sync --dry-run` 与 `gallery enrich-batch --dry-run` 严格零落盘除非显式传 `--report-out`；`export-catalog` 与旧 `plan`/`apply` 保持原默认语义）。详见 [branches/ops-diagnostics.md](branches/ops-diagnostics.md)。 |
| 36 | 2027-01-02 | **Mac 本地优先 & Mobile `/m` 优先**：短期以本机 macOS 自用为主（NAS 延后）；PC 馆（`/pc`）暂未就绪，后续联调与实机验收聚焦 Mobile `/m` 直至双馆完全跑通。 |
| 37 | 2027-01-02 | **Mobile V5.3.2 视觉与交互基线**：双缓冲 A/B 丝绸光效交叉淡化（兼容 CSV `R,G,B`、`#RRGGBB`、`rgb(...)`）、切馆淡入转场；各馆冷启动随机抽取一张馆藏作为首屏，同会话回大堂再进馆通过 `useLayoutEffect` 静默恢复原位（零飞屏），点击当前已高亮的顶部「专辑」/「作品」Tab 平滑滚回第 1 项。 |
| 38 | 2027-01-02 | **古典归类与 `tidy` 裸轨自动嵌图**：`tidy plan --repertoire classical` 必须配 `--claim` 或 `--attach-item`（否则 `USAGE_ERROR`）；`classical seed --apply --confirm-reclassify` 单事务清理旧流行链并重建 FTS5，`ListPopArtists` 隔离纯古典作曲家；`tidy --embed-cover` 默认开启（支持 `--embed-cover=false`），仅对有外置 `cover.jpg` 且音轨零内嵌封面的裸轨写入规范化 Baseline JPEG（≤800px）并强制经过 `before.Verify` 音频流零损校验，绝不覆盖已有内嵌封面。 |
| 39 | 2027-01-02 | **文档与代码基线对齐（取代 #17 中未引入 MCU 的旧表述）**：① 正式追认前端现有依赖 `@material/material-color-utilities`、`lucide-react` 与 `react-router-dom`；② 明确单人本机 / 家庭内网定位：`serve` 免账号鉴权（写接口配同源校验），强制 `idempotency_key` 限定于核心账本与实体入库写接口，追加式审计覆盖核心状态流转（`claim`/`confirm`/`revoke`/`amend`）；③ 确认保留 `internal/adapters/lookup/translate.go` 可选 OpenAI 兼容歌词批量翻译通道（仅显式 `gallery enrich-batch --translate-lang` 触发，本地缓存且绝不覆写人工译文）；④ `collection revoke` 后自动刷新 FTS5 搜索索引。 |

## 待决

| 问题 | 当前倾向 | 何时决定 |
| --- | --- | --- |
| 误合并身份的处理时机（原 Q7） | merge/split 只改映射 + 审计，不删证据 | 首次需要 merge 时 |
| NAS 存储池物理独立性确认交互 | 当前已拒绝同路径、软链别名、硬链接，并区分 `same_filesystem_device` / `distinct_device_unconfirmed` / `unknown`；NAS 同存储池双共享名需人工确认并记录依据 | NAS 实机验收时 |
| B3 视觉与信息架构演进 | Mobile V5.3.2 双馆、`gallery enrich-batch` 与 FTS5 搜索均已合入 `main`；PC 馆（`/pc`）联调与旧 `/pop` 入口下线待 `/m` 完整收口后推进 | `/m` 收口后 |
| 归档分支细节 D1～D12（配置文件、模板语法、多碟、写标签实现、歌词等） | 见 [branches/archive.md](branches/archive.md) | 对应功能开工前 |
