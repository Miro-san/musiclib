# MusicLib 架构

> 当前代码结构、分层规则与技术债。内核契约见 [CORE.md](CORE.md)；路线见 [ROADMAP.md](ROADMAP.md)。

## 1. 总体

- Go 模块化单体，SQLite 唯一账本，`CGO_ENABLED=0`，部署 Linux NAS（amd64 / arm64）。
- 不做微服务、不做运行时插件框架；分支是同一模块中编译期接入的 Go 包。
- 默认只用标准库；第三方依赖需批准（当前仅 `modernc.org/sqlite`）。

```mermaid
flowchart TD
  CLI["cmd/musiclib<br/>参数解析"] --> APP["internal/app<br/>内核应用服务 + CLI 展示"]
  CLI --> BR["internal/branches/*<br/>分支（目标）"]
  BR --> APP
  APP --> CORE["internal/core<br/>内核规则（纯）"]
  BR --> CORE
  APP --> ST["internal/storage<br/>SQLite 账本"]
  BR --> AD["internal/adapters<br/>文件系统 / ffprobe / 外部 API"]
  APP --> AD
```

## 2. 目录与职责

| 目录 | 负责 | 禁止 |
| --- | --- | --- |
| `cmd/musiclib` | 程序入口、子命令分发 | 业务逻辑 |
| `internal/core` | 内核领域类型与不变量规则（纯函数） | 任何 IO / DB / 网络 / 外部进程；展示文案；import storage / adapters / branches |
| `internal/storage` | SQLite：迁移、事务、幂等 `RunIdempotent`、备份/恢复、只读查询、结构约束（FK / CHECK / 追加式触发器） | 自行裁决业务规则（业务语义必须在 core 有规则与测试） |
| `internal/app` | 内核应用服务（组合 core 规则 + storage）；CLI 展示、Shell 引用、退出码映射 | 直接写 SQL；直接调 ffprobe |
| `internal/branches/<name>` | 分支的编排与规则；分支自有表的读写（已建 `internal/branches/archive`） | 直接写内核表（必须调用内核应用服务） |
| `internal/adapters` | 外部能力：`localfs`（只读扫描、哈希、归档目标复核）、`ffprobe`（只读探测）；未来外部数据源 | 写账本；修改原始文件；做收藏/版次裁决 |
| `internal/architecture` | 依赖门禁测试 | — |

**依赖门禁**（`internal/architecture/architecture_test.go`，已实现）：递归检查 `internal/core` 及子包的非测试文件，禁止 import `internal/storage`、`internal/adapters`、`database/sql`、`net`、`net/http`、`os`、`os/exec`、`io/ioutil`、`syscall`；解析失败、空目录 fail-closed。T2 将加入 `internal/branches`。

## 3. 数据与迁移

- 当前 schema：`internal/storage/migrations/001_initial.sql`（12 表、12 索引、16 触发器）。
- 迁移 forward-only：按序、单事务、SHA-256 checksum、迁移前备份；无自动 DOWN；未知提交结果 fail-closed。撤销迁移用迁移前备份恢复（需人工批准）或前向补偿迁移。
- 迁移文件命名：内核 `NNN_<描述>.sql`；分支 `NNN_<分支>_<描述>.sql`，分支表名带分支前缀。
- 只读打开 `OpenReadOnly` 仅接受无 `-wal` / `-shm` 的干净库，不创建、不迁移。

## 4. 技术债

| # | 问题 | 何时还 | 状态 |
| --- | --- | --- | --- |
| TD-1 | 展示/Shell 函数在 core | — | 已还（`RenderPlanSummary`、`ShellQuote` 已迁至 app） |
| TD-1b | core 仍有中文展示文案与中文错误信息（`matchedViaCN`、`releaseStatusCN`、`Err*`） | — | 已还（T1） |
| TD-2 | `internal/core/proposal.go`（约 1,000 行）主要是归档分支逻辑 | — | 已还（T1：迁至 `internal/branches/archive`） |
| TD-3 | 缺自动化依赖门禁 | — | 已还 |
| TD-4 | 业务不变量部分只在 SQL 触发器中，core 无对应规则 | 内核 v1（K-1） | 未还 |
| TD-5 | module path 仍为占位 `example.com/musiclib` | ROADMAP T3 | 未还 |
| TD-6 | storage 能力（建库、迁移、备份、恢复）无 CLI 入口 | 内核 v1（K-4 / K-5） | 未还 |

规则：边界、目录、迁移有变化时，同一 PR 内同步本文与 [DECISIONS.md](DECISIONS.md)。
