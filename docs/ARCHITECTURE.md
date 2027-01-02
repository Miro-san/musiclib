# MusicLib 架构

> 当前代码结构、分层规则与技术债。内核契约见 [CORE.md](CORE.md)；路线见 [ROADMAP.md](ROADMAP.md)。

## 1. 总体

- Go 模块化单体，SQLite 唯一账本，`CGO_ENABLED=0`，部署 Linux NAS（amd64 / arm64）。
- 不做微服务、不做运行时插件框架；分支是同一模块中编译期接入的 Go 包。
- 默认只用标准库；第三方依赖需批准（当前已批准：`modernc.org/sqlite`、`golang.org/x/sys` 直接依赖、`golang.org/x/text` 用于 NFC/NFD 规范化与搜索变音符折叠、`gopkg.in/yaml.v3` 仅用于古典馆本地种子 YAML 导入，全部纯 Go 零 CGo）。

```mermaid
flowchart TD
  CLI["cmd/musiclib<br/>参数解析"] --> APP["internal/app<br/>内核应用服务 + doctor + CLI 展示"]
  CLI --> BR["internal/branches/*<br/>分支（目标）"]
  BR --> APP
  APP --> HYG["internal/hygiene<br/>体检/清洗规则（纯）"]
  APP --> CORE["internal/core<br/>内核规则（纯）"]
  HYG --> CORE
  BR --> CORE
  APP --> ST["internal/storage<br/>SQLite 账本"]
  BR --> AD["internal/adapters<br/>localfs / ffprobe / rawmeta / ffmpeg"]
  APP --> AD
```

## 2. 目录与职责

| 目录 | 负责 | 禁止 |
| --- | --- | --- |
| `cmd/musiclib` | 程序入口、子命令分发 | 业务逻辑 |
| `internal/core` | 内核领域类型与不变量规则（纯函数） | 任何 IO / DB / 网络 / 外部进程；展示文案；import storage / adapters / branches / app / hygiene |
| `internal/hygiene` | `tidy` / `doctor` 体检规则（`H-xxx`）、`doctor/v1` 报告模型、`album_fingerprint`（纯函数） | 任何 IO / DB / 网络 / 外部进程；import storage / app / branches / adapters / `os` / `os/exec` / `io/fs` / `io/ioutil` / `syscall` / `net` / `net/http` / `database/sql` / SQLite |
| `internal/storage` | SQLite：迁移、事务、幂等 `RunIdempotent`、备份/恢复、只读查询、结构约束（FK / CHECK / 追加式触发器） | 自行裁决业务规则（业务语义必须在 core 有规则与测试） |
| `internal/app` | 内核应用服务（组合 core 规则 + storage）；`doctor` 只读体检编排；HTTP API（`serve`，默认只读 + 可选 `--gallery-state` 读写双池隔离）；CLI 展示、Shell 引用、退出码映射 | 直接写 SQL；直接调 ffprobe / ffmpeg |
| `internal/branches/<name>` | 分支的编排与规则；分支自有表的模型/规则/规划（已建 `archive`、`asset`、`gallery`、`tidy`）；允许调用 `internal/core`、`internal/hygiene` 与 `internal/adapters`（例如 `archive`/`tidy` 复用 `localfs.CanonicalTargetPath` / `NormalizeNFC`） | 直接写内核表或 import `internal/storage` / `database/sql` / `modernc.org/sqlite` |
| `internal/adapters` | 外部能力：`localfs`（只读扫描、哈希、归档目标复核、NFC、排他复制、同卷校验、原子不覆盖落位）、`ffprobe`（只读探测）、`rawmeta`（纯 Go 只读 MP4/FLAC/MP3 容器解析与封面提取）、`ffmpeg`（只读解码验错、PCM 哈希、Preflight、`flac -t`、音质检测）、`tagger`（暂存副本白名单写标签与封面瘦身：`metaflac` / `AtomicParsley` / 纯 Go ID3v2，严禁 `ffmpeg -c copy`）、`lookup`（Apple iTunes / MusicBrainz / Discogs 只读查库、LRCLIB 歌词查询、按需封面下载与可选 OpenAI 兼容歌词翻译、内置限速、独立本地文件缓存，绝不写 SQLite）、`intakequeue`（云端待入库队列只读拉取与 ack HTTP 客户端，仅 Go 标准库 `net/http`，15s 超时、15 MiB 响应上限、默认强制 HTTPS） | 写账本；修改原始文件；做收藏/版次裁决；import `internal/branches` / `internal/storage` / `internal/app` / `internal/hygiene` / SQL 包 |
| `web/` | B3 前端（React + TypeScript + Vite）；构建产物经 Go `embed`（`-tags embedweb`）打入单个二进制，NAS 端不依赖 Node.js | 绕过 HTTP API 直连 SQLite |
| `internal/architecture` | 依赖门禁与纯度测试 | — |

**依赖门禁**（`internal/architecture/architecture_test.go`，已实现，全部递归遍历非测试 `.go` 文件且空目录/缺目录/解析错误 fail-closed）：
- `TestCoreImportBoundaries`：`internal/core` 禁止 import `internal/storage`、`internal/adapters`、`internal/branches`、`internal/app`、`internal/hygiene` 以及 `database/sql`（含子包如 `database/sql/driver`）、`net`、`net/http`、`os`、`os/exec`、`io/ioutil`、`syscall`。
- `TestBranchImportBoundaries`：`internal/branches` 禁止 import `internal/app`、`internal/storage`、`database/sql`（含子包）、`modernc.org/sqlite`（确保分支不能绕过应用服务直接读写内核表或反向依赖编排层）；**允许** import `internal/core` 与 `internal/adapters`（如 `branches/archive` → `adapters/localfs.CanonicalTargetPath`）。
- `TestAdapterImportBoundaries`：`internal/adapters` 禁止 import `internal/branches`、`internal/storage`、`internal/app`、`internal/hygiene`、`database/sql`（含子包）、`modernc.org/sqlite`（防止反向依赖）。
- `TestCoreNoChineseText`：`internal/core` 非测试文件（**含代码与注释**）禁止出现中文/CJK 汉字（`unicode.Han`，含扩展 A 区等）及中文/全角标点（`U+3000..U+303F`、`U+FF00..U+FFEF`），确保展示文案留在 `app`/`branches`。
- `TestHygieneImportBoundaries`：`internal/hygiene` 禁止 import `internal/storage`、`internal/app`、`internal/branches`、`internal/adapters`、`database/sql`（含子包）、`modernc.org/sqlite` 以及 `os`（含子包）、`net`（含子包）、`syscall`（含子包）、`io/fs`、`io/ioutil`、`path/filepath`、`"C"`（确保规则包零 IO、零外部进程、零网络、零数据库、零 CGo、零宿主路径依赖）。

## 3. 数据与迁移

- 当前 schema：`internal/storage/migrations/001_initial.sql` + `002_ledger_decisions.sql` + `003_core_k6.sql` + `004_asset_tables.sql` + `005_gallery_tables.sql` + `006_gallery_lyric_translations.sql` + `007_classical_gallery.sql` + `008_gallery_search_fts.sql` + `009_gallery_artist_discography.sql`（**v9**：28 业务表 + 6 FTS5 表（`gallery_search_fts` 及其影子表）、34 显式索引、25 触发器；`gallery_artist_profiles` 新增 `studio_total_source` / `musicbrainz_artist_id` / `studio_discography_json` / `discography_synced_at`，不改动内核表）。
- 迁移 forward-only：按序、单事务、SHA-256 checksum、迁移前备份；无自动 DOWN；未知提交结果 fail-closed。撤销迁移用迁移前备份恢复（需人工批准）或前向补偿迁移。
- 迁移文件命名：内核 `NNN_<描述>.sql`；分支 `NNN_<分支>_<描述>.sql`，分支表名带分支前缀。
- 跨分支只读依赖（现状）：内核表（`001`～`003`）不引用任何分支表，移除 B3 Gallery 不影响内核 / B1 / B2；但 `gallery sync`（`internal/storage/gallery_batch.go`）、古典馆批量查询（`internal/storage/classical_batch.go`）与 `export-catalog`（`internal/storage/catalog.go`）当前对 B2 的 `asset_*` 表存在只读 `JOIN` / `LEFT JOIN`（仅在单独移除 B2 表时需同步调整这三处查询）。
- 只读打开 `OpenReadOnly` 仅接受无 `-wal` / `-shm` 的干净库，不创建、不迁移。

## 4. 技术债

| # | 问题 | 何时还 | 状态 |
| --- | --- | --- | --- |
| TD-1 | 展示/Shell 函数在 core | — | 已还（`RenderPlanSummary`、`ShellQuote` 已迁至 app） |
| TD-1b | core 仍有中文展示文案与中文错误信息（`matchedViaCN`、`releaseStatusCN`、`Err*`） | — | 已还（T1） |
| TD-2 | `internal/core/proposal.go`（约 1,000 行）主要是归档分支逻辑 | — | 已还（T1：迁至 `internal/branches/archive`） |
| TD-3 | 缺自动化依赖门禁 | — | 已还 |
| TD-4 | 业务不变量部分只在 SQL 触发器中，core 无对应规则 | — | 已还（K-1：`internal/core/ledger.go`） |
| TD-5 | module path 仍为占位 `example.com/musiclib` | — | 已还（T3：`github.com/Miro-san/musiclib`） |
| TD-6 | storage 能力（建库、迁移、备份、恢复）无 CLI 入口 | — | 已还（K-4 / K-5：`init` / `backup` / `restore`） |

规则：边界、目录、迁移有变化时，同一 PR 内同步本文与 [DECISIONS.md](DECISIONS.md)。
