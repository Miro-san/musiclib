# MusicLib 路线图

> 路线：**先把内核做成可用的收藏账本，再让分支一个个长出来。**（Owner 2026-12-27 确认）
> 内核定义见 [CORE.md](CORE.md)；已做决定见 [DECISIONS.md](DECISIONS.md)。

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

## 1. 当前状态（2027-01-02，基线 `main` `3c3f802`）

| 能力 | 状态 |
| --- | --- |
| SQLite 账本 schema（v8：含 `007_classical_gallery.sql` + `008_gallery_search_fts.sql`）、迁移、备份/恢复、幂等事务 | ✅ K-1～K-6 + `004_asset_tables.sql` + `005_gallery_tables.sql`（3 层 `Work → Recording → Release` 双轨表）+ `006_gallery_lyric_translations.sql`（非中文歌词隔离译文表）+ `007_classical_gallery.sql`（古典馆作品/演绎/版本扩展）+ `008_gallery_search_fts.sql`（`edition_note` / `review_badges_json` 与 FTS5 `trigram` 搜索索引） |
| **内核 v1（K-1～K-6）：登记、查询、修改、撤销、版次确认、统计收藏** | ✅ 已实现（含 `#33` #30 版次/目录号冲突保守匹配与 `--choose-reason` 强约束） |
| 只读体检与查库：`doctor` + `internal/hygiene`（`H-001`～`H-011`、`H-101`～`H-109`）+ `rawmeta` + `ffmpeg` + Apple → MusicBrainz 降级只读 `lookup` | ✅ 已实现（含三级垃圾标签分类、MP4 隐私原子告警、FLAC 前置 ID3v2 / 64 KiB 尾部扫描、外置封面与伴随文件 SHA-256 采样） |
| **B1 数字归档整理**：`tidy <plan\|apply\|resume>` 写入闭环 + `#38` 多图无损改写、`--repertoire classical`、`--embed-cover` 裸轨自动嵌图与 H-010 流式清洗 | ✅ 已合入 `main`（`3c3f802`）：支持 FLAC / ID3v2.3&2.4 / MP4 主图定点替换、外置 `cover.jpg` 自动规范化嵌入裸轨（默认开启，`before.Verify` 音频流零损校验）、`--repertoire classical` 防误入流行馆；Mac 本地 10 专辑真实 E2E 已验收（9/10 入库归档，1 张整轨 CUE 安全留待 B5） |
| **B2 数字资产与备份状态**：`asset_*` 5 表、R-01 状态推导、`asset <location\|register\|backup-register\|verify\|status>` | ✅ 已完成并合入 `#40` 列表态 SQL 批量聚合下推（不再全量加载 `asset_files` 路径与哈希） |
| **B3 Mobile Pop Gallery V3.0 与 `musiclib serve` API** | ✅ 已合入 `#40`：默认只读 + `--gallery-state` 读写双池隔离、HTTP 503 `DATABASE_BUSY` 映射、首屏 O(1) 批量查询、歌词与译文只读接口 |
| **B4 外部候选源（只读）** | ✅ 已合入 `#37` + `#39`：MusicBrainz 实体图谱与 Discogs 版次/证据（含 `MasterID`、限流、503 退避与离线缓存），严守零写入边界 |
| **B3 展厅离线入库与在线批量补全 CLI** | ✅ 已合入 `main`：`musiclib gallery <cover-register\|lyrics-import\|enrich\|enrich-batch\|status\|sync>`（离线封面/主色、`ffprobe` 曲目与合辑艺人透传、双路歌词 + LRCLIB 脏数据校验、非中文隔离译文），严守零内核写入 |
| **实体唱片受控入库（Intake 分支）** | ✅ 后端与 CLI 已合入 `main`（详见 [branches/intake.md](branches/intake.md)）：`--enable-intake` 独立开关、`POST /api/v1/intake/preview` & `/commit`、`GET /api/v1/intake/search`、`musiclib intake import`，契约对齐 CrateScout `intake_item/v1` |
| **只读收藏快照导出（`catalog_snapshot/v1`）** | ✅ 已合入 `#39`：`musiclib export-catalog`（K2 计数口径、`ImmutableSnapshot` 静止库只读、排他原子发布与隐私脱敏），供外部只读消费方（CrateScout）接入 |
| **全库统一 FTS5 检索（`/api/v1/search`）** | ✅ 已合入 `main`（Schema v8）：SQLite FTS5 `trigram` + 1–2 字中文 `LIKE` 降级，返回 `works/albums/people/catalogs` 四分组与 `K./KV.` 等价展开 |
| 架构门禁与 CI：core / branches / adapters / hygiene / 零中文五组防线 + `.github/workflows/ci.yml` | ✅ `internal/architecture`、`make check`、5 包 `-race`（`tagger`/`rawmeta`/`tidy`/`storage`/`app`）、`make build-linux`（amd64/arm64，`CGO_ENABLED=0`）与 `web` CI 均已就绪 |
| **Ops 运维、数据隔离与诊断（`--data-dir` / `logs/` / `reports/` / `ErrorBoundary`）** | ✅ 已合入 `main`（`ba41f3a`，规范见 [branches/ops-diagnostics.md](branches/ops-diagnostics.md)） |
| **B3 PC Gallery V4.0（Stage 4）与 V4.1 详情覆层** | ⏸️ 主体已合入 `main`（设计文档见 [branches/pc-gallery-v4.0.md](branches/pc-gallery-v4.0.md)）；当前明确**移动端优先**，PC 暂缓联调直至 `/m` 完整跑通 |
| **Classical Hall（Stage 5）与真实迁移闭环** | ✅ 已合入 `main`（`e645628` + `3c3f802`）：`classical seed --apply --confirm-reclassify` 单事务清理旧流行链、`ListPopArtists` 隔离纯古典作曲家、详情透出 `bio_short` / 继承封面 / 发行完整曲目表；真实卡拉扬贝五+肖十已迁入古典馆验收 |
| **B3 Mobile Gallery V5.3.2（双馆移动端重构与动效抛光）** | ✅ 已合入 `main`（`9dc7125` → `4d24b6c` → `e645628` → `3c3f802`，规范见 [branches/mobile-gallery-v5.3.md](branches/mobile-gallery-v5.3.md)）：1:1 视觉与物理动效、A/B 双缓冲丝绸光效交叉淡化（含 CSV `dominant_rgb` 修复）、冷启动随机首屏 + 回馆静默定位、高亮 Tab 平滑回顶、搜索角色中文化、全表单无障碍与 [USER-GUIDE.md](USER-GUIDE.md) |

### 1.1 跨模块 Milestone 对齐总表（2027-01-02 更新）

> 现阶段遵循 **Mac 本地优先 + Mobile `/m` 优先**：PC 馆（`/pc`）暂未就绪，所有联调与实机验收聚焦 `/m`，NAS 部署短期延后，CrateScout 保持封箱只读直至 M3 联调。

| Milestone | MusicLib 后端 | Mobile V5.3.2（`web/src/mobile/`） | PC V4.x（`web/src/components/pc/`） | CrateScout（独立伴侣仓） |
| --- | --- | --- | --- | --- |
| **M1：Mobile V5.3 实仓闭环** | ✅ 已完成（`3e83684`）：补齐 4 项纯增量只读契约：`classical/works`、`classical/performers`、FTS5 拉丁变音符折叠、`pop/albums` 可选分页/摘要与单张详情 | ✅ 已完成（`3e83684`）：独立 `/m` 模块（双馆大堂 + 流行 4 Tab + 古典 4 Tab + 5 详情层统一底栏 + FTS5 上滑搜索 + 窗口化渲染 + `/api/v1/intake/*` 入库入口） | 零改动（后端完全向后兼容） | **保持封箱只读**（commit `e9e807b`），已支持读 `catalog_snapshot/v1` 与导出 `intake_item/v1` NDJSON |
| **M2：Mobile 双馆实库闭环与体验抛光（当前）** | ✅ 已合入 `ba41f3a` / `4d24b6c` / `e645628` / `3c3f802`：Ops 数据隔离与诊断、`tidy --repertoire classical`、`classical seed --confirm-reclassify`、`tidy --embed-cover` 默认开启、古典详情 DTO 补全；本分支补齐实体待抓轨闭环：`musiclib collection pending-rip`、`tidy plan` 只读待抓轨提示、`serve --cors-origin` 白名单（默认关闭）与 `preview` 幂等重放识别 | ✅ 已完成 Mac 本地 10 专辑 E2E + iPhone 真机联调：V5.3.2 视觉动效 1:1、真实主色双缓冲丝绸光效、随机首屏 + 静默回馆、古典 8 轨详情与搜索中文化；本分支补齐实体待抓轨状态区分与 `.ndjson` 文件直选 + 先预览导入 | ⏸️ 暂缓联调（待 `/m` 完整收口后再推进） | 保持只读，验证实库快照导出 |
| **M3：CrateScout 解封联调** | 复用现有 `--enable-intake` 与默认关闭的 `--cors-origin <origins>` 精确白名单（严禁 `*`，仅限 `/api/v1/intake/*`） | 详情/底栏「CrateScout」外链直达或同域跳转 | 按需展示入库来源证据 | 解封增加「AI 识碟 → 一键推送到局域网 MusicLib `/api/v1/intake/preview`」闭环 |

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
| **B1 数字归档整理** | ✅ 已选 `#34` 为唯一写入主线，合入 `#33` 修复、评审补丁与 `#32` 独有能力（MusicBrainz 降级、`H-011` 垃圾标签清理、`H-109` `--strip-privacy` 隐私原子清理、FLAC 前置 ID3v2 / 64 KiB 尾部扫描）。详见 [branches/archive.md](branches/archive.md) 与 [FILE-STANDARD.md](FILE-STANDARD.md) | R-001～R-006、Slice 4 |
| **B2 数字资产与备份状态** | ✅ `asset_*` 5 表（schema v4，含 `physical_identity`）、逐份数字拷贝备份核验、同目录/符号链接/硬链接拒绝、一致性/独立性/验证时间分离输出、单件 SQL 下推查询及 `musiclib asset` CLI 已实现并验证。详见 [branches/asset.md](branches/asset.md) | Slice 3 |
| **B3 录入与唱片墙** | 🚧 Mobile Pop Gallery V3.0（`#40`）、`musiclib gallery` 离线同步 CLI（`#41`）、B1 实测修复（`#43`）、`gallery enrich-batch` 在线批量补全 / Schema v6 隔离译文表（`#44`）、PC Gallery V4.0 Stage 4（`#45`–`#53` + V4.1 详情覆层）及 Classical Hall Stage 5 PR-B1 / PR-F1（`2c6774b`、`3c44c2d`）均已合入 `main`；实体入库与后端收口分支待合并 | Slice 2 |
| **B4 外部候选源** | ✅ 只读 MusicBrainz 图谱与 Discogs 版次/证据（含 `MasterID`）已合入 `main`（`#37`、`#39`），只提供候选与证据，不自动写内核 | Slice 6 前置 |
| **B5 旧数字曲库** | APE+CUE、音频校验、标签修正、补正清单 | Slice 5 |
| **B6 AI 淘碟** | 条码/目录号 → 单张图片 → 整箱识别 | Slice 6–7 |
| **B7 播放器适配** | Navidrome / Roon、功放链路 | 后续 |
| **后续愿望：唱片故事与跨版本对读** | 类 Roon 唱片故事体验（例如古尔德 1955 vs 1981 哥德堡变奏曲对照）：基于 B4 MusicBrainz `Work`/`Recording` + Wikipedia 公开事实 + 按需 AI 导赏与本地独立分支缓存，严守事实档案与 AI 导赏 / 个人手记隔离（不写入内核事实表） | Owner 新愿望（待排期） |

每个分支开工前写一份 `docs/branches/<name>.md`（目标、分支表、调用的内核接口、验收），遵守 [CORE.md](CORE.md) §5 分支契约。

### 4.1 后端暂缓优化清单（2026-12-29 实测沉淀，待批量导入 / 前端联调时按需收口）

> 以下事项均已确认不阻塞当前主线，等展厅前端联调或真实曲库大批量导入后再按实际痛点排期：

- **配合前端联调（后端已完成待合并）**：`feat/gallery-backend-polish` 已在 `serve.go` 暴露 `gallery_track_lyric_translations` 只读译文接口（`?lang=` 与 `translation_stale`）；前端 `PopLyricSheet` 渲染时兼容/剥离增强型逐字 LRC（`<mm:ss.xxx>`）标签（保留数据库原始词级时间轴）。
- **中文简繁与搜索偏好**：展示与入库尽量保留简体中文（已确认 MusicBrainz 覆写简体曲名符合偏好），后续在搜索层考虑繁简归一匹配（不改原始文件）。
- **第二歌词源评估**：保持 LRCLIB 为默认主力；后续若缺口明显，优先加**网易云音乐**作为显式开启的本地个人回退源（补齐华语简体缺口与社区校对 `tlyric` 英中翻译），而非曲库偏小的 AMLL TTML。
- **LRCLIB 脏数据交叉校验**：✅ 已在 `feat/gallery-backend-polish` 实现（纯函数校验 + warnings + `--strict-lrclib` 拦截，绝不覆写 `manual`）。
- **外部 API 稳健性**：✅ 已在 `feat/gallery-backend-polish` 实现（MusicBrainz 默认 503 退避 `2s → 4s → 8s` 与冷却；合辑单曲艺人透传 `ArchiveTrack.Artist`）。
- **Discogs 全面接入**：🚧 `feat/physical-intake-backend` 已接入实体唱片入库与手工兜底搜索（`--enable-intake`）；后续按需补充多源裁决。
- **文件整理长尾**：古典乐目录模板（`classical` profile）与 B5 整轨镜像（`APE/FLAC/WAV + CUE`）无损拆轨。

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
