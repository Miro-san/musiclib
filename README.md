# MusicLib

个人音乐收藏软件：**一个极小、稳定的收藏账本内核，外面长出各种分支功能**。

- 内核：Go 自研（`CGO_ENABLED=0`），SQLite 是唯一收藏账本，只管“我拥有什么、是哪个版本、谁凭什么认定”。
- 分支：归档整理、数字资产与备份核验、双馆展厅、全库 FTS5 检索、实体入库、只读外部数据源、快照导出……都通过内核接口接入。
- 原始音乐文件只读，绝不修改或删除；部署目标 Linux NAS（amd64 / arm64），日常开发与本地试用支持 macOS。

想直接开始整理专辑并让手机和电脑看上唱片墙？先看 **[日常使用与审片手册（docs/USER-GUIDE.md）](docs/USER-GUIDE.md)**。

## 现在能做什么

| 能力 | 状态 |
| --- | --- |
| 内核账本（建库、音乐人/版次管理、认领/修改/撤销/检索、版次确认、统计、备份恢复） | ✅ `init` / `artist` / `release` / `collection` / `stats` / `backup` / `restore`（Schema v8；K-1～K-6 + 撤销过滤与恢复校验） |
| 归档整理与只读体检（B1） | ✅ `doctor`（`H-001`～`H-011` / `H-101`～`H-109`，Apple → MusicBrainz 只读降级查库）、`tidy <plan\|apply\|resume>`（暂存清洗、多图主图替换、FLAC 无损尾标清理、`--strip-privacy`、伴随文件审批哈希、五道校验、WAL 恢复、`register_only` 补登记） |
| 数字资产与备份状态（B2） | ✅ `asset <location\|register\|backup-register\|verify\|status>`（`asset_*` 5 表，逐份拷贝核验、拒绝同目录/软硬链接别名、一致性/独立性/验证时间分离） |
| 双馆展厅、全库 FTS5 检索与缩略图（B3） | ✅ `musiclib serve`（默认只读、`--gallery-state` 读写双池隔离、HTTP 503 `DATABASE_BUSY`）、`GET /api/v1/search`（SQLite FTS5 `trigram` + 变音符折叠 + `K./KV.` 等价）、`?w=300\|600` 纯 Go 内存 LRU 缩略图、PC 端 V4.x `/pc`、移动端 **V5.3.2 双馆 `/m`**、古典馆 Stage 5、`musiclib gallery <cover-register\|lyrics-import\|enrich\|enrich-batch\|sync\|status\|search-reindex>`（含非中文歌词隔离译文表） |
| 实体唱片受控入库（Intake 分支） | ✅ `--enable-intake` 独立开关、`POST /api/v1/intake/preview` & `/commit`、`GET /api/v1/intake/search`、`musiclib intake import`，契约对齐 `intake_item/v1` |
| 外部候选源（B4，只读） | ✅ MusicBrainz 实体图谱与 Discogs 版次/证据（含限流、503 退避与本地缓存），严守零写入边界 |
| 只读收藏快照导出（`catalog_snapshot/v1`） | ✅ `musiclib export-catalog`（K2 计数口径、静止库只读、排他原子发布与隐私脱敏） |
| 运维、数据隔离与诊断 | ✅ `--data-dir` / `MUSICLIB_DATA_DIR` 独立数据目录、`logs/server.log` 轮转结构化日志、`reports/*.json` 诊断报告（`diagnostic_report/v1`）、缩略图取消隔离、前端全局/分区 `ErrorBoundary` |
| 后续演进 | ⏳ 古典专辑自动化入馆（当前需 `classical seed`）、Linux NAS 批量实测、M3 CrateScout 联调（见 [docs/ROADMAP.md](docs/ROADMAP.md)） |

## 快速开始（macOS）

安装依赖并下载 Go 模块：

```zsh
brew install go ffmpeg
go mod download
```

跑全量检查与构建（Go 产物位于临时目录，前端构建产物位于 `web/dist`）：

```zsh
make check
make build
make build-linux
npm --prefix web ci
npm --prefix web test
npm --prefix web run build
```

使用独立数据目录初始化并启动本地双馆服务（日常使用流程、归档目录说明与审片速查见 [docs/USER-GUIDE.md](docs/USER-GUIDE.md)）：

```zsh
mkdir -p "$HOME/MusicLibData"
"$TMPDIR/musiclib-build/musiclib" init --data-dir "$HOME/MusicLibData" --with-backup
"$TMPDIR/musiclib-build/musiclib" serve --data-dir "$HOME/MusicLibData" --addr 127.0.0.1:8080 --static-dir web/dist --gallery-state --enable-intake
```

启动后浏览器打开：

- 移动馆（手机体验）：`http://127.0.0.1:8080/m`
- PC 唱片馆（桌面体验）：`http://127.0.0.1:8080/pc`

更多开发细节见 [docs/DEV-MACOS.md](docs/DEV-MACOS.md)。

## 文档

| 文档 | 内容 |
| --- | --- |
| **[docs/USER-GUIDE.md](docs/USER-GUIDE.md)** | **日常使用与审片手册（从收到上墙 8 步流程、目录树、警告速查表）** |
| [AGENTS.md](AGENTS.md) | 开发规则（人和 AI 都要遵守） |
| [docs/ROADMAP.md](docs/ROADMAP.md) | 路线：清理 → 内核 v1 → 分支；当前状态 |
| [docs/CORE.md](docs/CORE.md) | 内核宪章：实体、不变量、接口、分支契约 |
| [docs/PRODUCT.md](docs/PRODUCT.md) | 产品目标与业务规则（计数口径、版次身份、安全写入） |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | 目录分层、依赖门禁、迁移、技术债 |
| [docs/DECISIONS.md](docs/DECISIONS.md) | 已做决定与待决问题 |
| [docs/FILE-STANDARD.md](docs/FILE-STANDARD.md) | 文件命名、体检规则（`H-xxx`）、审批哈希校验与中断恢复契约 |
| [docs/branches/archive.md](docs/branches/archive.md) | 分支 B1：数字归档整理 |
| [docs/branches/asset.md](docs/branches/asset.md) | 分支 B2：数字资产与备份状态 |
| [docs/branches/gallery.md](docs/branches/gallery.md) | 分支 B3：展厅与唱片墙（`gallery_*` 表、`serve` API、`gallery` CLI） |
| [docs/branches/mobile-gallery-v5.3.md](docs/branches/mobile-gallery-v5.3.md) | 分支 B3：移动端 V5.3.2 双馆设计与交互基线 |
| [docs/branches/pc-gallery-v4.0.md](docs/branches/pc-gallery-v4.0.md) | 分支 B3：PC 端 V4.x 唱片墙设计基线 |
| [docs/branches/intake.md](docs/branches/intake.md) | 实体唱片受控入库分支（`intake_item/v1`） |
| [docs/branches/b4-external-sources.md](docs/branches/b4-external-sources.md) | 分支 B4：只读外部候选源（MusicBrainz / Discogs） |
| [docs/branches/ops-diagnostics.md](docs/branches/ops-diagnostics.md) | 运维、独立数据目录、轮转日志、诊断报告与 `ErrorBoundary` |
| [docs/catalog-snapshot-v1.md](docs/catalog-snapshot-v1.md) | 只读收藏快照导出格式 `catalog_snapshot/v1` |
| [docs/DEV-MACOS.md](docs/DEV-MACOS.md) | macOS 开发环境 |

## 模块路径

`github.com/Miro-san/musiclib`

## 许可证

本项目采用 [MIT License](LICENSE)。
