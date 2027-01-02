# MusicLib 路线图

> 路线：**先把内核做成可用的收藏账本，再让分支一个个长出来。**（Owner 2026-12-27 确认）
> 内核定义见 [CORE.md](CORE.md)；已做决定见 [DECISIONS.md](DECISIONS.md)；本文件同时作为**带存档功能的活文档**，每次重要里程碑合入或方向调整时先同步本节再开工。

## 0. 当前进度与红线（2027-01-02 · `main` `a930c13` · Schema v9）

> 现阶段策略：**Mac 本地优先 + Mobile `/m` 优先**（PC 馆 `/pc` 与 NAS 部署短期延后）。

### ✅ 已彻底跑通的功能

- **内核账本（K-1～K-6，Schema v1–v3）**：Go 模块化单体 + 纯 Go SQLite（`modernc.org/sqlite`，`CGO_ENABLED=0`），`init` / `artist` / `release` / `collection`（含软撤销 `revoke` 自动重建 FTS5、`pending-rip` 待抓轨查询）/ `stats` / `backup` / `restore` / `export-catalog`（`catalog_snapshot/v1` 脱敏快照）全链路完备，K1–K8 不变量、`ledger_decisions` 追加式审计与 `idempotency_keys` 幂等重放全部生效。
- **B1 数字归档整理 + B5 拆轨首期**：只读 `doctor` + `internal/hygiene` 规则 + `rawmeta` 容器解析 + Apple → MusicBrainz 降级查库；`tidy <plan|apply|resume>` 写入闭环已落地多图无损定点替换、`--embed-cover` 裸轨默认嵌图（过 `before.Verify` 音频流零损门禁）、`H-010` FLAC 流式清洗、`--repertoire classical`、`--split-cue`（FLAC/WAV+CUE 样本级无损拆轨）、递归 `Booklet/` 扫描、专辑标题规格后缀清洗、NFC 指纹规范化、`resume` 保留 `ArchiveRootDir` 以及 `tidy plan` 实体待抓轨只读提示。
- **B2 数字资产与备份状态**：`asset_*` 5 表（Schema v4）、R-01 状态推导、`musiclib asset <location|register|backup-register|verify|status>` 与列表态 SQL 批量聚合下推均已跑通。
- **B4 只读外部候选源**：MusicBrainz 实体图谱（含 503 指数退避）与 Discogs 版次/证据（含 `MasterID`）已合入只读适配层与本地缓存。
- **B3 展厅底座、全库 FTS5 搜索与实体受控入库**：`gallery_*`（Schema v5–v9，含隔离译文表、古典作品/演绎/版本扩展、FTS5 `trigram` + 1–2 字中文 `LIKE` 兜底 + 拉丁变音符折叠、`009_gallery_artist_discography.sql`）；`musiclib gallery <cover-register|cover-calibrate|lyrics-import|enrich|enrich-batch|sync|status|search-reindex>`（LRCLIB 脏数据校验 + 可选 `--translate-lang` 译文通道）；`musiclib classical seed --apply --confirm-reclassify` 单事务重构迁移；实体入库 `--enable-intake` + `/api/v1/intake/{preview,commit,search,pull-preview,pull-commit}` + `musiclib intake <import|pull>` + `--cors-origin` 精确白名单 + `preview` 幂等重放识别。
- **Track 1（M2.5 后端自动化 · 已合入 `main` `4037535`，Schema v9）**：① 实体入库后异步 `PostIntakeWorker` 自动补全曲目/Credits/全集目录；② 修复 `StudioComplete` 在 `1/1` 等未同步全集总张数或仍有缺盘时的误报；③ 接线 B4 `GetArtistStudioDiscography` 缓存艺人录音室全集并在 `/api/v1/pop/artists` 透出 `studio_total_source` 与 `missing_studio_albums`；④ 古典馆新增 `GET /api/v1/classical/uncatalogued` 并在 `GET /api/v1/classical/composers` 透出 `uncatalogued_releases` 待编目古典唱片只读兜底列表。
- **Track 3（Mobile `/m` V5.4 · 已合入 `main` `357c1d9`）**：流行艺人详情页重设计（肖像 Hero + 无头图模糊封套降级、收集进度微圆环、2 行简介折叠、「最新入藏」焦点卡、2 列馆藏图墙、可折叠未收录录音室专辑 + BottomSheet 手动补充与只读写保护）、4 项色彩修复（Go `ExtractDominantRGB` 极小点缀色保护 + 前端 HSL 黄绿压制、`+24°` 邻近色相、WCAG AA 对比度）、4 项动效修复（画家算法去闪屏、切馆保活、详情/抽屉/Toast 进退场、临界阻尼）、古典待编目区块与流行馆「待抓轨」筛选；已通过真机布局验收。
- **Track 2（CrateScout → MusicLib 云端待入库队列 · 已合入本地 `main`）**：CrateScout 端（`d97a9e3`）落地 EdgeOne Blob 强一致待入库队列（单条一文件 `queue/pending/<hash>.json`，复用 `SCOUT_ACCESS_TOKEN`）及 `/api/v1/intake-queue/{push,pending,ack}` + 门店单张核对入队 & 存量入库篮一键推送；MusicLib 端（`ddef784`）落地纯 Go 标准库 `internal/adapters/intakequeue`、`musiclib intake pull [--apply]` CLI、`serve` `pull-preview`/`pull-commit` 与 Mobile `/m` 右下角云端同步图标及「云端同步」首 Tab，详见 [branches/intake.md](branches/intake.md)。
- **Post-Intake Hook-2 与大舞台封面校准（已合入本地 `main` `1601b92`）**：实体入库封面来自 Discogs、非 1:1 或分辨率 `< 600px` 时异步调用 `AppleClient.LookupAlbum`（含多区 storefront 兜底）拉取 `1200×1200bb` 高清正方封面并重算主色，配套 `musiclib gallery cover-calibrate` CLI；Mobile `/m` 大舞台封面改 `object-fit: contain` 防裁切并与下方文字区共用同一居中宽度约束。
- **Ops 隔离、诊断与工程门禁**：`--data-dir` / `MUSICLIB_DATA_DIR` 统一隔离布局、`logs/server.log` 轮转日志、`reports/` `diagnostic_report/v1`、前端全局/分区 `ErrorBoundary`、`internal/architecture` 五组架构边界测试与 `make check` / `make build-linux` CI 全部就绪。

### 🚧 做到一半或已知 Bug 的地方

- **Track 2 & Hook-2 端到端实机验收（待 push 后联调）**：两仓代码已合入本地 `main`，待 `git push` 触发 EdgeOne 部署后，配置 `MUSICLIB_INTAKE_QUEUE_URL`/`TOKEN` 做一次从 CrateScout 推送到 Mac `musiclib` 拉取 + Hook-2 封面校准的真实链路验证。
- **PC 馆（`/pc`）与旧 `/pop` 入口（⏸️ 暂缓）**：PC Gallery V4.0/V4.1 主体已在 `main`，但当前严格优先打透 `/m`，PC 实库联调、旧 `/pop` 下线及 `PopLyricSheet` 增强型逐字 LRC（`<mm:ss.xxx>`）标签剥离均暂缓。
- **B5 旧数字曲库长尾**：FLAC/WAV + CUE 无损拆轨已落地，但 **APE + CUE** 拆轨、旧曲库批量校验/补正清单与古典乐目录模板（`classical` profile）尚未实现。
- **B6 / B7 与 NAS 部署（暂缓/未开工）**：NAS 实机部署（含同存储池双共享名物理独立性人工确认）、B6 整箱识碟自动化、B7 播放器适配（Navidrome/Roon）均延后。

### ❌ 核心架构铁律 & 明确否决过的设计（防失忆红线）

**核心架构铁律（代码门禁与宪章强制，不可突破）**：
- **内核 → 分支单向边界**：`internal/core` 严禁 IO / DB / 网络 / 展示文案 / 中文（`internal/architecture` 五组测试强制）；分支禁止直接 `INSERT/UPDATE` 内核表或 import `storage`/SQLite，必须经 `internal/app` 内核服务读写；内核表永远不引用分支表；外部能力（FS / `ffmpeg` / `ffprobe` / 网络 API）统一走 `internal/adapters`。
- **SQLite 唯一权威账本 + K1–K9**：扫描、识别、归档、抓轨、备份、外部源与 AI 结果**绝不自动创建 `CollectionItem`**（K1）；同版实体+抓轨=1、另购数字=+1、备份不加数（K2）；新建 Release 默认 `pending_confirmation` 不自动升级（K3）；审计与证据只追加不物理删除（K7）；原始音乐文件永远只读，只对审批后的副本写入并过 `before.Verify` 音频流零损校验（K9）。
- **纯 Go 单体 & 依赖受控**：构建固定 `CGO_ENABLED=0`，标准库优先，新增第三方依赖须先提案批准并记入 `DECISIONS.md`（当前 Go 直接依赖仅 `modernc.org/sqlite`、`golang.org/x/sys`、`golang.org/x/text`、`gopkg.in/yaml.v3`）；前端静态产物经 Go `embed` 打入单二进制，部署端零 Node.js 依赖。
- **文档先行 & 元数据规范**：改代码或边界前先同步 `docs/`；展示与存储的中文元数据优先简体中文以防简繁分裂；未经 Owner 明确要求不执行 `git push`。

**明确否决过的设计（❌ 禁止重犯）**：
- ❌ **微服务 / 运行时插件框架**：明确否决，坚持单仓 Go 模块化单体 + 编译期分支接入（DECISIONS #1、#10）。
- ❌ **旧 R-003b（`plan --collect` 把收藏认领绑死在归档提案）与顶层 `plan`/`apply`**：已废弃，统一走 `tidy <plan|apply|resume>` 与内核 `AddItem`（DECISIONS #12）。
- ❌ **`#32` 写入引擎、`tidy` 自动建藏品与 `--move-processed`**：停用 `#32` 写入主线；`tidy` 默认只整理文件，仅显式 `--claim`/`--attach-item` 才入账；v1 移除 `--move-processed` 严守 K9（DECISIONS #18、#21、#24）。
- ❌ **外部查库离线静默降级手填**：`--lookup` 缓存未命中且离线/失败时直接 fail-closed 报错（退出码 `5` / `LOOKUP_OFFLINE`），绝不静默降级（DECISIONS #20）。
- ❌ **`serve` 默认可写、直写内核表或 CORS `*`**：`musiclib serve` 默认严格只读，写操作须显式开关（`--gallery-state` / `--enable-intake`）；CORS 仅支持 `--cors-origin` 精确白名单且仅限 `/api/v1/intake/*`（DECISIONS #31）。
- ❌ **独立搜索引擎 / 重编码 FLAC / 覆盖已有内嵌封面**：全库搜索坚持 SQLite FTS5 `trigram`（DECISIONS #34）；`H-010` 清洗严禁重编码（DECISIONS #28）；`--embed-cover` 仅补裸轨，绝不覆盖已有内嵌封面（DECISIONS #38）。
- ❌ **AI 导赏/手记污染内核事实表 & 每次入库重写艺人简介**：事实档案与 AI 导赏/个人手记必须物理隔离；艺人简介为艺人级稳定档案，不随新专辑入库反复覆盖。
- ❌ **前端反模式**：禁止胶囊/药丸式筛选控件（pill filters）、卡片链接式首页、常驻手填输入噪音与 AI 味引导文案；严禁合成样本提示泄漏到真实账本模式（R8 防线）。
- ❌ **旧流程与职责越界**：废除原 Linux VM 流程、Hermes 多模型分工及逐任务建验收报告文件（DECISIONS #13、#14）；唱片店扫码对照已剥离至独立伴侣仓 `CrateScout`，不塞回 MusicLib 内核（DECISIONS #32）。

```mermaid
flowchart LR
  T["T 清理<br/>归档逻辑迁出 core"] --> K["K 内核 v1<br/>能登记、查询、统计收藏"]
  K --> B1["B1 数字归档整理"]
  K --> B2["B2 数字资产与备份状态"]
  K --> B3["B3 录入与唱片墙"]
  K --> B4["B4 外部候选源"]
  B1 --> B5["B5 旧数字曲库"]
  B4 --> B6["B6 AI 淘碟"]
  K --> B7["B7 播放器适配"]
```

## 1. 当前状态（2027-01-02，基线 `main` `4037535`）

| 能力 | 状态 |
| --- | --- |
| SQLite 账本 schema（v9：含 `007_classical_gallery.sql` + `008_gallery_search_fts.sql` + `009_gallery_artist_discography.sql`）、迁移、备份/恢复、幂等事务 | ✅ K-1～K-6 + `004_asset_tables.sql` + `005_gallery_tables.sql`（3 层 `Work → Recording → Release` 双轨表）+ `006_gallery_lyric_translations.sql`（非中文歌词隔离译文表）+ `007_classical_gallery.sql`（古典馆作品/演绎/版本扩展）+ `008_gallery_search_fts.sql`（`edition_note` / `review_badges_json` 与 FTS5 `trigram` 搜索索引）+ `009_gallery_artist_discography.sql`（艺人录音室全集目录缓存与来源字段） |
| **内核 v1（K-1～K-6）：登记、查询、修改、撤销、版次确认、统计收藏** | ✅ 已实现（含 `#33` #30 版次/目录号冲突保守匹配、`--choose-reason` 强约束、`collection revoke` 自动重建 FTS5 与 `collection pending-rip` 实体待抓轨查询） |
| 只读体检与查库：`doctor` + `internal/hygiene`（`H-001`～`H-011`、`H-101`～`H-109`）+ `rawmeta` + `ffmpeg` + Apple → MusicBrainz 降级只读 `lookup` | ✅ 已实现（含三级垃圾标签分类、MP4 隐私原子告警、FLAC 前置 ID3v2 / 64 KiB 尾部扫描、外置封面与伴随文件 SHA-256 采样） |
| **B1 数字归档整理 + B5 拆轨首期**：`tidy <plan\|apply\|resume>` 写入闭环 + `#38` 多图无损改写、`--repertoire classical`、`--embed-cover`、`--split-cue` 与 H-010 流式清洗 | ✅ 已合入 `main`（`3c3f802` → `2b1dc45` → `0bc6c18` → `712c1e1`）：支持 FLAC / ID3v2.3&2.4 / MP4 主图定点替换、裸轨自动规范化嵌图（默认开启，`before.Verify` 音频流零损校验）、`--repertoire classical`、FLAC/WAV+CUE 样本级无损拆轨（`--split-cue`）、递归 `Booklet/` 扫描、专辑标题规格后缀清洗、NFC 指纹规范化、`resume` 保留 `ArchiveRootDir` 与 `tidy plan` 实体待抓轨只读提示 |
| **B2 数字资产与备份状态**：`asset_*` 5 表、R-01 状态推导、`asset <location\|register\|backup-register\|verify\|status>` | ✅ 已完成并合入 `#40` 列表态 SQL 批量聚合下推（不再全量加载 `asset_files` 路径与哈希） |
| **B3 Mobile Pop Gallery V3.0 与 `musiclib serve` API** | ✅ 已合入 `#40`：默认只读 + `--gallery-state` 读写双池隔离、HTTP 503 `DATABASE_BUSY` 映射、首屏 O(1) 批量查询、歌词与译文只读接口 |
| **B4 外部候选源（只读）** | ✅ 已合入 `#37` + `#39`：MusicBrainz 实体图谱与 Discogs 版次/证据（含 `MasterID`、限流、503 退避与离线缓存），严守零写入边界 |
| **B3 展厅离线入库与在线批量补全 CLI** | ✅ 已合入 `main`：`musiclib gallery <cover-register\|lyrics-import\|enrich\|enrich-batch\|status\|sync\|search-reindex>`（离线封面/主色、`ffprobe` 曲目与合辑艺人透传、双路歌词 + LRCLIB 脏数据校验、非中文隔离译文），严守零内核写入 |
| **实体唱片受控入库（Intake 分支）与 Post-Intake 自动补全** | ✅ 已合入 `main`（`9e04b56` + `712c1e1` + `4037535`，详见 [branches/intake.md](branches/intake.md)）：`--enable-intake` 独立开关、`--cors-origin` 白名单、`POST /api/v1/intake/preview`（含幂等重放识别）& `/commit`、`GET /api/v1/intake/search`、`musiclib intake import`、异步 `PostIntakeWorker`、全集目录缓存 `missing_studio_albums` 与古典待编目接口 |
| **只读收藏快照导出（`catalog_snapshot/v1`）** | ✅ 已合入 `#39`：`musiclib export-catalog`（K2 计数口径、`ImmutableSnapshot` 静止库只读、排他原子发布与隐私脱敏），供外部只读消费方（CrateScout）接入 |
| **全库统一 FTS5 检索（`/api/v1/search`）** | ✅ 已合入 `main`（Schema v8）：SQLite FTS5 `trigram` + 1–2 字中文 `LIKE` 降级，返回 `works/albums/people/catalogs` 四分组与 `K./KV.` 等价展开 |
| 架构门禁与 CI：core / branches / adapters / hygiene / 零中文五组防线 + `.github/workflows/ci.yml` | ✅ `internal/architecture`、`make check`、5 包 `-race`（`tagger`/`rawmeta`/`tidy`/`storage`/`app`）、`make build-linux`（amd64/arm64，`CGO_ENABLED=0`）与 `web` CI 均已就绪 |
| **Ops 运维、数据隔离与诊断（`--data-dir` / `logs/` / `reports/` / `ErrorBoundary`）** | ✅ 已合入 `main`（`ba41f3a`，规范见 [branches/ops-diagnostics.md](branches/ops-diagnostics.md)） |
| **B3 PC Gallery V4.0（Stage 4）与 V4.1 详情覆层** | ⏸️ 主体已合入 `main`（设计文档见 [branches/pc-gallery-v4.0.md](branches/pc-gallery-v4.0.md)）；当前明确**移动端优先**，PC 暂缓联调直至 `/m` 完整跑通 |
| **Classical Hall（Stage 5）与真实迁移闭环** | ✅ 已合入 `main`（`e645628` + `3c3f802` + `4037535`）：`classical seed --apply --confirm-reclassify` 单事务清理旧流行链、`ListPopArtists` 隔离纯古典作曲家、详情透出 `bio_short` / 继承封面 / 发行完整曲目表、`uncatalogued_releases` 待编目只读接口 |
| **B3 Mobile Gallery V5.3.2 → V5.4（双馆移动端重构、艺人页重设计与色彩动效修复）** | 🚧 V5.3.2 已合入 `main`（`3c3f802` + `712c1e1`）；V5.4（`feat/mobile-artist-redesign-and-polish`，规范见 [branches/mobile-gallery-v5.3.md](branches/mobile-gallery-v5.3.md) §7）开发中：流行艺人页重设计、4 项色彩修复、4 项动效修复、古典待编目区块与流行馆待抓轨筛选 |

### 1.1 跨模块 Milestone 对齐总表（2027-01-02 更新）

> 现阶段遵循 **Mac 本地优先 + Mobile `/m` 优先**：PC 馆（`/pc`）暂未就绪，所有联调与实机验收聚焦 `/m`，NAS 部署短期延后；CrateScout 已上线 EdgeOne Makers（`c14e859`），下一棒按已拍板的方案 B 推进云端待入库队列。

| Milestone | MusicLib 后端 | Mobile `/m`（`web/src/mobile/`） | PC V4.x（`web/src/components/pc/`） | CrateScout（独立伴侣仓） |
| --- | --- | --- | --- | --- |
| **M1：Mobile V5.3 实仓闭环** | ✅ 已完成（`3e83684`）：补齐 4 项纯增量只读契约：`classical/works`、`classical/performers`、FTS5 拉丁变音符折叠、`pop/albums` 可选分页/摘要与单张详情 | ✅ 已完成（`3e83684`）：独立 `/m` 模块（双馆大堂 + 流行 4 Tab + 古典 4 Tab + 5 详情层统一底栏 + FTS5 上滑搜索 + 窗口化渲染 + `/api/v1/intake/*` 入库入口） | 零改动（后端完全向后兼容） | **保持封箱只读**（commit `e9e807b`），已支持读 `catalog_snapshot/v1` 与导出 `intake_item/v1` NDJSON |
| **M2：Mobile 双馆实库闭环与体验抛光** | ✅ 已合入 `ba41f3a` / `4d24b6c` / `e645628` / `3c3f802` / `712c1e1`：Ops 数据隔离与诊断、`tidy --repertoire classical`、`classical seed --confirm-reclassify`、`tidy --embed-cover` 默认开启、古典详情 DTO 补全、实体待抓轨闭环 | ✅ 已完成 Mac 本地 10 专辑 E2E + iPhone 真机联调：V5.3.2 视觉动效 1:1、真实主色双缓冲丝绸光效、随机首屏 + 静默回馆、古典 8 轨详情与搜索中文化、实体待抓轨状态区分与 `.ndjson` 文件直选 + 先预览导入 | ⏸️ 暂缓联调（待 `/m` 完整收口后再推进） | ✅ 已上线 EdgeOne Makers（`c14e859`），支持本地待入库篮子与 `intake_item/v1` NDJSON 导出，完成端到端实测 |
| **M2.5：入库后自动补全与艺人馆升级（当前）** | ✅ **Track 1（已合入 `main` `4037535`）**：迁移 `009_gallery_artist_discography.sql`、入库后异步 Hook 自动补曲目/Credits、接线 B4 `GetArtistStudioDiscography` 缓存艺人录音室全集与 `missing_studio_albums`、修复 `StudioComplete` 误报、古典馆补 `uncatalogued_releases` 待编目只读接口 | 🚧 **Track 3（`feat/mobile-artist-redesign-and-polish`，Mobile V5.4）**：流行艺人页重设计、4 项色彩修复（含 Go 主色暗黑极小点缀保护）、4 项动效修复、古典待编目兜底区、流行馆「待抓轨」筛选 | ⏸️ 暂缓 | ⏳ **Track 2（已拍板方案 B）**：EdgeOne 轻量待入库队列（Blob + 个人同步密钥），门店确认已购并核对版次后推队列，家里 Mac 拉取自动落账 |
| **M3：云端中转与只读展示（远期）** | 定时/Webhook 拉取云端待入库队列自动落账 + 触发 Post-Intake Hook；按需导出静态只读展厅快照 | 可选云端只读预览 | 按需展示入库来源证据 | EdgeOne KV/Blob 待入库中转队列（店里扫完即推，回家自动入库） |

### 1.2 实测沉淀与串行推进队列（2027-01-02）

1. ✅ **Track 1（已合入 `main` `4037535`）**：Post-Intake 自动补全 Hook + 接线 B4 `GetArtistStudioDiscography` 缓存录音室全集与缺盘清单 + 修复 `StudioComplete` 误报 + 古典待编目实体列表。
2. ✅ **Track 2（CrateScout → MusicLib 云端待入库队列 · 已合入本地 `main`）**：CrateScout `d97a9e3`（EdgeOne Blob 强一致队列 + 双场景推送）+ MusicLib `ddef784`（`intake pull` CLI + `pull-preview`/`pull-commit` + `/m` 云端同步 Tab）。
3. ✅ **Track 3（Mobile V5.4 · 已合入 `main` `357c1d9`）**：重设计 `/m` 流行艺人页，修复 4 项色彩与 4 项动效问题，消费古典待编目接口并补流行馆「待抓轨」筛选。
4. ✅ **Hook-2 与大舞台封面补丁（已合入本地 `main` `1601b92`）**：iTunes `1200×1200bb` 封面自动校准（含 `gallery cover-calibrate` CLI）+ 大舞台 `.ml-cover-front img` 改 `object-fit: contain` 且与 `.ml-slide-info-frameless` 同宽居中对齐。
5. ⏳ **下一专项（文字提取与内容标准 + Hook-3）**：专门定一版艺人简介、唱片故事与古典听音定位的文字提取/生成标准（艺人简介为艺人级稳定档案，不随每次入库新专辑重写；事实来源与导赏隔离、字数与语气规范），并推进 Hook-3 古典自动编目。

### 1.3 外部数据源单源单责分工与入库后补全清单（2027-01-02）

为避免多源混用导致封面裁切或字段冲突，全系统统一遵守**单源单责**边界：

| 数据源 | 唯一主责领域 | 兜底/备注 |
| --- | --- | --- |
| **Apple / iTunes** | **高清 1:1 封面主源**（`1200×1200bb`）、流行元数据、30 秒试听 | 封面首选；跨区 storefront 兜底（如 `US → DE/JP/GB`）覆盖非美区发行 |
| **MusicBrainz + CAA** | **艺人完整录音室专辑目录**、古典 `Work/Recording` 关系、MBID | CAA 封面作第 2 顺位兜底 |
| **Discogs** | **实体唱片版本库**（条码、版次、厂牌/目录号、二手市价） | 实拍/带盒扫图比例不一，封面仅作无数字版时的最后兜底 |
| **LRCLIB** | 同步 / 纯文本歌词 | 独立歌词通道，不碰封面与目录 |

**入库后自动补全清单（Post-Intake Hook 演进项）**：
- ✅ **Hook-1（已合入 `main` `4037535`）**：自动补全曲目表、制作人员（Credits）与艺人录音室全集目录/缺盘清单。
- ✅ **Hook-2（已合入本地 `main` `1601b92`）**：入库落盘封面来自 Discogs、非 1:1 正方形或分辨率 `< 600px` 时，异步调 MusicLib 现成 `AppleClient.LookupAlbum`（含多区 storefront 兜底）拉取 `1200×1200bb` 标准正方封面自动校准并重算主色，配套 `musiclib gallery cover-calibrate` 手动重校与恢复实体原图。
- ⏳ **Hook-3（古典自动编目与唱片故事）**：扫码/入库阶段识别古典流派并触发 MusicBrainz `GetReleaseGraph` 自动拆作品，唱片故事/听音定位按「文字提取与内容标准」异步落入隔离分支表。

开发环境：macOS（Apple Silicon）直接开发，见 [DEV-MACOS.md](DEV-MACOS.md)。

## 2. T — 清理（内核 v1 之前，小步完成）

| # | 内容 | 完成标准 |
| --- | --- | --- |
| T1 | 把 `internal/core/proposal.go` 中的归档逻辑（命名模板、路径净化、拟写标签、提案组装）与中文文案迁到 `internal/branches/archive`；core 只保留纯身份匹配规则 | ✅ 已合入（`1fcb580`） |
| T2 | 架构门禁扩展：core 禁止 import `internal/branches`/`internal/app` 与中文文案；branches 禁止直接 import `storage`/SQLite；adapters 禁止反向 import `branches`/`storage`/`app`/SQLite；并清理 T1 审查 P3-1～P3-5 | ✅ 已合入（`e961ce9`） |
| T3 | Go module path 从 `example.com/musiclib` 改为 `github.com/Miro-san/musiclib`（同时处理 T2 审查 P3-6～P3-10） | ✅ 已合入（`6d55434`） |

## 3. K — 内核 v1：能用的收藏账本

| # | 内容 | 状态 |
| --- | --- | --- |
| K-1 | `internal/core` 内核领域类型、UUID v4 与不变量规则 K1–K8（纯函数 + 测试） | ✅ 已完成（`0bdf43c`） |
| K-2 | 收藏入库/版次确认审计表（迁移 `002_ledger_decisions.sql`，与分支无关） | ✅ 已完成（`679ab6d`） |
| K-3 | 内核写命令（`internal/app/ledger_service.go` + `internal/storage/ledger.go`） | ✅ 已完成（`496ec1c`） |
| K-4 | CLI：`init`、`artist`、`release`、`collection`、`stats`、`version --json` | ✅ 已完成（`6deafec`） |
| K-5 | CLI：`backup` / `restore` + 20 条记录端到端验收测试 | ✅ 已完成（`3a87d0a`） |
| K-6 | 内核维护与检索增强（B3 / 唱片墙开工前完成）：修改 Release 元数据、修改音乐人规范名、撤销/移除收藏件（追加式审计，不物理删除）、按音乐人或标题检索收藏件、以及 P3-20（`backup` 支持备份旧版本账本） | ✅ 已完成（已合入 `main` `41de8ff`；`#33` 在此基础上修补 #28/#30/#31） |

**验收**：只用 CLI，从空目录建库，手工登记 20 张唱片（含同版两张、实体+另购数字、pending 版次），重启后查询与统计全部正确；统计口径每条有测试数据与预期值。

## 4. B — 分支（内核 v1 完成后按需选择）

| 分支 | 内容 | 来自原规划 |
| --- | --- | --- |
| **B1 数字归档整理** | ✅ 已合入 `main`（`#34` 主线 + `#33` 修复 + `#32` 独有能力 + `3c3f802` `--embed-cover` / `--repertoire classical` + `0bc6c18` NFC 指纹与 `resume` 路径修复）。详见 [branches/archive.md](branches/archive.md) 与 [FILE-STANDARD.md](FILE-STANDARD.md) | R-001～R-006、Slice 4 |
| **B2 数字资产与备份状态** | ✅ `asset_*` 5 表（schema v4，含 `physical_identity`）、逐份数字拷贝备份核验、同目录/符号链接/硬链接拒绝、一致性/独立性/验证时间分离输出、单件 SQL 下推查询及 `musiclib asset` CLI 已实现并验证。详见 [branches/asset.md](branches/asset.md) | Slice 3 |
| **B3 录入与唱片墙** | 🚧 底座、实体入库（`9e04b56`）、后端收口（`9664c14`）、Classical Hall Stage 5、全库 FTS5 搜索（`7e4889c`）、Mobile V5.3.2 双馆及实体待抓轨闭环（`712c1e1`）、Track 1 Post-Intake Hook & 全集目录缓存（`4037535`）均已合入 `main`；当前推进 Track 3（Mobile V5.4 `feat/mobile-artist-redesign-and-polish`），PC 馆（`/pc`）暂缓联调 | Slice 2 |
| **B4 外部候选源** | ✅ 只读 MusicBrainz 图谱与 Discogs 版次/证据（含 `MasterID`）已合入 `main`（`#37`、`#39`），只提供候选与证据，不自动写内核 | Slice 6 前置 |
| **B5 旧数字曲库** | 🚧 FLAC/WAV + CUE 样本级无损拆轨（`tidy --split-cue`）与专辑标题规格后缀清洗已合入 `main`（`2b1dc45`/`1751b33`）；**APE + CUE** 拆轨、旧库批量音质/标签校验与补正清单待后续推进 | Slice 5 |
| **B6 AI 淘碟** | 🚧 条码/封面单张 AI 识碟与本地待入库篮子已由独立伴侣仓 **CrateScout**（`c14e859`）跑通上线；入库去手动化（Track 2）与整箱识别留待后续 | Slice 6–7 |
| **B7 播放器适配** | ⏳ Navidrome / Roon、功放链路（待排期） | 后续 |
| **后续愿望：唱片故事与跨版本对读** | ⏳ 类 Roon 唱片故事体验（例如古尔德 1955 vs 1981 哥德堡变奏曲对照）：基于 B4 MusicBrainz `Work`/`Recording` + Wikipedia 公开事实 + 按需 AI 导赏与本地独立分支缓存，严守事实档案与 AI 导赏 / 个人手记隔离（不写入内核事实表） | Owner 新愿望（待排期） |

每个分支开工前写一份 `docs/branches/<name>.md`（目标、分支表、调用的内核接口、验收），遵守 [CORE.md](CORE.md) §5 分支契约。

### 4.1 后端暂缓优化清单（实测沉淀，按需收口）

> 以下事项均已确认不阻塞当前主线，待批量导入或对应前端收口时按实际痛点排期：

- **配合前端联调（后端已合入 `main`）**：`serve.go` 已暴露 `gallery_track_lyric_translations` 只读译文接口（`9664c14`，支持 `?lang=` 与 `translation_stale`）；待前端 `PopLyricSheet` 渲染时兼容/剥离增强型逐字 LRC（`<mm:ss.xxx>`）标签（保留数据库原始词级时间轴）。
- **中文简繁与搜索偏好**：展示与入库尽量保留简体中文（已确认 MusicBrainz 覆写简体曲名符合偏好），后续在搜索层考虑繁简归一匹配（不改原始文件）。
- **第二歌词源评估**：保持 LRCLIB 为默认主力；后续若缺口明显，优先加**网易云音乐**作为显式开启的本地个人回退源（补齐华语简体缺口与社区校对 `tlyric` 英中翻译），而非曲库偏小的 AMLL TTML。
- **LRCLIB 脏数据交叉校验**：✅ 已合入 `main`（`9664c14`，纯函数校验 + warnings + `--strict-lrclib` 拦截，绝不覆写 `manual`）。
- **外部 API 稳健性**：✅ 已合入 `main`（`9664c14`，MusicBrainz 默认 503 退避 `2s → 4s → 8s` 与冷却；合辑单曲艺人透传 `ArchiveTrack.Artist`）。
- **Discogs 全面接入**：✅ 实体唱片入库与手工兜底搜索已合入 `main`（`9e04b56`，`--enable-intake`）；后续按需补充多源裁决。
- **文件整理长尾**：FLAC/WAV + CUE 样本级无损拆轨已合入 `main`（`2b1dc45`）；剩余长尾为 **APE + CUE** 拆轨与古典乐专用目录模板（`classical` profile）。

## 5. 运维、数据隔离与诊断（Ops, Data Isolation & Diagnostics）

> 规划状态：**✅ 已合入 `main`（`ba41f3a`）**（零新增第三方依赖、零改动 `internal/core` 与数据库 schema；完整契约见 [branches/ops-diagnostics.md](branches/ops-diagnostics.md)）。

1. **统一独立数据目录解析（`--data-dir` / `MUSICLIB_DATA_DIR`）**：
   - 固定约定布局：`<data-dir>/ledger.db`、`covers/`、`cache/`、`backups/`、`logs/`、`reports/`、`state/`（归档曲库 `library/` 与 `staging/` 保持独立参数，不强绑在 `data-dir` 内）。
   - 优先级：显式参数 > `--data-dir`（支持前置全局与子命令内双写法）> `MUSICLIB_DATA_DIR`；lookup 缓存优先级为显式 `--cache-dir`/`--lookup-cache-dir` > `--data-dir` > `MUSICLIB_LOOKUP_CACHE_DIR` > `MUSICLIB_DATA_DIR` > 系统默认缓存目录。
   - 覆盖 `init` / `serve` / `doctor` / `tidy` / `gallery` / `intake` / `backup` / `restore` / `export-catalog` / `stats` / `artist` / `release` / `collection` / `asset` / `classical`；未传 `--data-dir` 且未设环境变量时行为与 `3ffecf0` 完全一致；`export-catalog` 与旧 `plan`/`apply` 保持原默认语义。
   - `init --data-dir <dir>` 自动创建 `<data-dir>` 与 6 个约定子目录；不传 `--data-dir` 严格保持原 fail-closed 行为。
2. **后端结构化轮转错误日志（`logs/server.log`）**：
   - `musiclib serve` 新增 `--log-file <path|off>`（配置 `data-dir` 时默认 `<data-dir>/logs/server.log`，只读模式同样允许写日志，DB/曲库/封面仍保持只读）；纯 Go 标准库按体积轮转（单文件 10 MiB，保留最近 5 份）。
   - 目标日志目录/文件不可写时启动 fail-fast 并提示可使用 `--log-file off` 显式关闭。
   - JSON Lines 记录 4xx/5xx、慢请求（默认 > 300ms）及全局 `recover()` panic 堆栈；客户端 `context.Canceled` 不记为 500。
3. **顺手修复 `thumb_cache.go` singleflight 取消连带**：
   - 计算协程与首个请求 `r.Context()` 解耦，增加 `recover()` 防死锁；缩略图及通用错误出口识别 `context.Canceled` 不误写 `500 INTERNAL_ERROR`。
4. **前端全局 + 分区 `ErrorBoundary`（PC & Mobile 共用）**：
   - 捕获 React 渲染崩溃杜绝白屏，展示中文诊断卡片（路由、错误信息、组件堆栈摘要、版本/时间）与「一键复制错误详情」「返回首页 / 刷新」按钮，零新增依赖并附单测。
5. **批量入库与清洗诊断报告（`reports/`）**：
   - `tidy plan`、`tidy apply`、`gallery sync`、`gallery enrich-batch`、`intake import` 新增 `--report-out <path>`（配置 `data-dir` 时默认自动写入 `<data-dir>/reports/<cmd>-<timestamp>.json`）；`gallery sync --dry-run`、`gallery enrich-batch --dry-run` 与 `tidy apply` dry-run/reject/cancel 严守零落盘，仅显式传 `--report-out` 时才写入。
   - 统一输出 `diagnostic_report/v1` 异常清单（缺封面、无曲目、未匹配条码/目录号、重复冲突、低置信度元数据、处理失败项），保留 `release_id` / 源路径与续跑提示；`tidy apply` 配置 `data-dir` 且省略 `--wal` 时默认落 `<data-dir>/state/tidy-wal-<short>.jsonl`，失败早退时错误输出携带解析后的 WAL 路径。

## 6. 工作方式

- 一个任务一个 Git 分支 / PR，小步提交；不 `git push`，除非 Owner 要求。
- 每次改动：`make check`（gofmt / vet / test），涉及构建的跑 `make build-linux`。
- 任务说明写在 PR 描述里；只有改变规则或边界时才更新 `docs/`（并记入 [DECISIONS.md](DECISIONS.md)）。不再为每个任务单独保存任务卡和验收报告文件。
