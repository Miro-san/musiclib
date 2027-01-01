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

## 1. 当前状态（2026-12-31，基线 `main` `3c44c2d`）

| 能力 | 状态 |
| --- | --- |
| SQLite 账本 schema（v8：含 `007_classical_gallery.sql` + `008_gallery_search_fts.sql`）、迁移、备份/恢复、幂等事务 | ✅ K-1～K-6 + `004_asset_tables.sql` + `005_gallery_tables.sql`（3 层 `Work → Recording → Release` 双轨表）+ `006_gallery_lyric_translations.sql`（非中文歌词隔离译文表）+ `007_classical_gallery.sql`（古典馆作品/演绎/版本扩展）+ `008_gallery_search_fts.sql`（`edition_note` / `review_badges_json` 与 FTS5 `trigram` 搜索索引） |
| **内核 v1（K-1～K-6）：登记、查询、修改、撤销、版次确认、统计收藏** | ✅ 已实现（含 `#33` #30 版次/目录号冲突保守匹配与 `--choose-reason` 强约束） |
| 只读体检与查库：`doctor` + `internal/hygiene`（`H-001`～`H-011`、`H-101`～`H-109`）+ `rawmeta` + `ffmpeg` + Apple → MusicBrainz 降级只读 `lookup` | ✅ 已实现（含三级垃圾标签分类、MP4 隐私原子告警、FLAC 前置 ID3v2 / 64 KiB 尾部扫描、外置封面与伴随文件 SHA-256 采样） |
| **B1 数字归档整理**：`tidy <plan\|apply\|resume>` 写入闭环 + `#38` 多图无损改写与 H-010 流式清洗 | ✅ 已实现 FLAC / ID3v2.3&2.4 / MP4 主图定点替换、完整块回读、RFC 9639 边界验证与零重编码流式暂存（30 MB 合成样本与 `-race` CI 全绿）；真实 NAS 批量验收待执行 |
| **B2 数字资产与备份状态**：`asset_*` 5 表、R-01 状态推导、`asset <location\|register\|backup-register\|verify\|status>` | ✅ 已完成并合入 `#40` 列表态 SQL 批量聚合下推（不再全量加载 `asset_files` 路径与哈希） |
| **B3 Mobile Pop Gallery V3.0 与 `musiclib serve` API** | ✅ 已合入 `#40`：默认只读 + `--gallery-state` 读写双池隔离、HTTP 503 `DATABASE_BUSY` 映射、首屏 O(1) 批量查询、移动端 V3.0 全套实时联调与 `PopLyricSheet` 歌词浮层 |
| **B4 外部候选源（只读）** | ✅ 已合入 `#37` + `#39`：MusicBrainz 实体图谱与 Discogs 版次/证据（含 `MasterID`、限流与离线缓存），严守零写入边界 |
| **B3 展厅离线入库与在线批量补全 CLI** | ✅ 已实现 `musiclib gallery <cover-register\|lyrics-import\|enrich\|enrich-batch\|status\|sync>`（离线批量封面/主色缓存、`large_cover > folder` 优先级、`ffprobe` 含 `stream_tags` 曲目表、双路歌词优先级 `manual > local_file > embedded_tag > lrclib`、可选 `--auto-match` 保守匹配、LRCLIB 补歌词、非中文歌词 OpenAI-compatible 隔离译文），严守零内核写入 |
| **只读收藏快照导出（`catalog_snapshot/v1`）** | ✅ 已合入 `#39`：`musiclib export-catalog`（K2 计数口径、`ImmutableSnapshot` 静止库只读、排他原子发布与隐私脱敏），供外部只读消费方（如 CrateScout）接入 |
| 架构门禁与 CI：core / branches / adapters / hygiene / 零中文五组防线 + `.github/workflows/ci.yml` | ✅ `internal/architecture`、`make check`、关键三包 `-race`、`make build-linux`（amd64/arm64，`CGO_ENABLED=0`）与 `web` CI 均已就绪 |
| **B3 PC Gallery V4.0（Stage 4）与 V4.1 详情覆层** | ✅ 已收官合入 `main`（设计文档见 [branches/pc-gallery-v4.0.md](branches/pc-gallery-v4.0.md)）：完成 PR 4.1–4.5、外部审计修复 `#45`–`#53`、3 项 P1/P2 浏览器复测修复及 V4.1 详情覆层/双击/A-Z 艺人选择器/完整专辑档案 |
| **Classical Hall（Stage 5）PR-B1 & PR-F1** | ✅ 已合入 `main`（`2c6774b`、`3c44c2d`）：迁移 `007_classical_gallery.sql`、4 个古典只读端点（`composers` / `works` / `work detail` / `search-index`）、YAML seed CLI 与古典前端首版（含 `⌘K` 古典区块） |
| 待合并本地分支 | ⏳ `feat/physical-intake-backend`（`9e04b56`：实体唱片入库分支）与 `feat/gallery-backend-polish`（`9664c14`：歌词译文只读 API、MusicBrainz 503 退避、合辑单曲艺人透传、LRCLIB 脏数据校验）待合并 |
| 后续优先级：全库 FTS5 检索底座与古典馆扩展 → iPhone 真机与 NAS 实机验收 | ⏳ 待推进 |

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

## 5. 工作方式

- 一个任务一个 Git 分支 / PR，小步提交；不 `git push`，除非 Owner 要求。
- 每次改动：`make check`（gofmt / vet / test），涉及构建的跑 `make build-linux`。
- 任务说明写在 PR 描述里；只有改变规则或边界时才更新 `docs/`（并记入 [DECISIONS.md](DECISIONS.md)）。不再为每个任务单独保存任务卡和验收报告文件。
