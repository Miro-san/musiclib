# 运维、数据隔离与诊断（Ops, Data Isolation & Diagnostics）

> 状态：**已实现（路线 B，分支 `feat/m2-ops-data-isolation-diagnostics`，待合并；决策见 [DECISIONS.md](../DECISIONS.md) #35）**。
> 边界：零新增第三方依赖（`go.mod` / `web/package.json` 零增量，`CGO_ENABLED=0`）、零改动 `internal/core` 与 SQLite schema，未配置 `--data-dir` / `MUSICLIB_DATA_DIR` 时所有已有 CLI 与 API 100% 向后兼容。

## 1. 统一独立数据目录（`--data-dir` / `MUSICLIB_DATA_DIR`）

固定目录约定：

```text
<data-dir>/
├── ledger.db                          # SQLite 收藏账本
├── covers/                            # 封面与艺人主图缓存
├── cache/                             # B4 外部只读查库缓存
├── backups/                           # 账本一致性备份
├── logs/
│   └── server.log                     # serve 轮转结构化日志（JSON Lines）
├── reports/                           # 批量入库与清洗诊断报告（diagnostic_report/v1）
└── state/
    ├── processed-fingerprints.jsonl   # tidy 已处理指纹索引
    └── tidy-wal-<short>.jsonl         # tidy apply 默认两阶段 WAL
```

> 归档曲库 `library/` 与暂存目录 `staging/` 保持独立参数，不强绑在 `<data-dir>` 内。

### 参数与环境变量优先级

- 通用路径：显式命令行参数（`--db` / `--cover-dir` / `--cache-dir` / `--processed-index` / `--wal` / `--log-file`）> `--data-dir`（支持前置全局 `musiclib --data-dir <dir> <cmd>` 与子命令内 `--data-dir <dir>` 双写法）> `MUSICLIB_DATA_DIR` 环境变量。
- 外部查库缓存路径：`--cache-dir` / `--lookup-cache-dir` > `--data-dir`（`<data-dir>/cache`）> `MUSICLIB_LOOKUP_CACHE_DIR` > `MUSICLIB_DATA_DIR`（`<data-dir>/cache`）> 系统默认 `os.UserCacheDir()`。

### 子命令覆盖与边界

- `init`：传 `--data-dir`（或设 `MUSICLIB_DATA_DIR`）时自动创建 `<data-dir>` 与 `covers/`、`cache/`、`backups/`、`logs/`、`reports/`、`state/` 6 个子目录（可直接配合 `--with-backup`）；未配置 `data-dir` 时严格保持原 fail-closed 行为（要求父目录与 `backups/` 预先存在）。
- `backup` / `restore`：`backup` 配置 `data-dir` 且省略 `--out` 时默认写入 `<data-dir>/backups/`（目录缺失仍 fail-closed，遵守 DECISIONS #3）；`restore` 省略 `--out` 时默认 `<data-dir>/ledger.db`（底层硬链发布严禁覆盖已有文件）。
- `serve`：默认账本、曲库、封面仍严格只读；隐式推导的 `<data-dir>/covers/` 若不存在不阻断启动（显式 `--cover-dir` 不存在仍报错退出）；`logs/server.log` 在只读模式下允许写入。
- `tidy plan` / `apply` / `resume`：配置 `data-dir` 时默认使用 `<data-dir>/state/processed-fingerprints.jsonl`；`tidy apply` 省略 `--wal` 时默认落盘 `<data-dir>/state/tidy-wal-<short>.jsonl`（未配 `data-dir` 保持原位），失败早退时错误输出携带解析后的 WAL 路径便于 `tidy resume --wal` 续跑。
- `export-catalog`：仅解析 `--db`，`--out` 默认仍输出 stdout，绝不因 `MUSICLIB_DATA_DIR` 劫持输出。
- 旧版 `plan` / `apply`：保持原语义，不受 `MUSICLIB_DATA_DIR` 隐式影响。
- 全覆盖入口：`init`、`serve`、`doctor`、`tidy`、`gallery`、`intake`、`backup`、`restore`、`export-catalog`、`stats`、`artist`、`release`、`collection`、`asset`、`classical`。

## 2. 后端结构化轮转错误日志（`logs/server.log`）

- 参数：`musiclib serve` 新增 `--log-file <path|off>`；配置 `data-dir` 时默认 `<data-dir>/logs/server.log`；未配 `data-dir` 且未传 `--log-file` 时不落盘；传 `--log-file off` 显式关闭文件日志。
- Fail-fast：启动阶段即验证日志目录/文件可写；若不可写直接报错退出（提示可使用 `--log-file off` 显式关闭）。
- 轮转策略：纯 Go 标准库实现按体积轮转，单文件上限 `10 MiB`，最多保留最近 `5` 份历史文件（`server.log.1` ～ `server.log.5`）。
- 记录内容（JSON Lines）：
  - `4xx` / `5xx` 响应（`event: "http_error"`）
  - 慢请求（默认 `> 300ms`，`event: "slow_request"`）
  - 全局 `recover()` 捕获的 panic 与堆栈（`event: "panic"`，`error_code: "PANIC"`；`http.ErrAbortHandler` 原样透传）
  - 字段：`time`、`level`、`event`、`method`、`path`、`status`、`duration_ms`、`error_code`（可选）、`panic` / `stack`（仅 panic）。
- 取消语义：客户端主动断连（`context.Canceled`）不写 500 响应，也不记为 500 错误日志（`context.DeadlineExceeded` 仍正常报错与记录）。

## 3. 缩略图 singleflight 取消隔离修复

- `internal/app/thumb_cache.go`：将实际缩放计算解耦到独立 goroutine（不绑定首个请求 `r.Context()`），并加 `recover()` 防止异常导致同 key 等待者死锁；各并发调用方各自监听自己的 `ctx.Done()`，首个请求取消不再连带取消同 key 其他等待者。
- `internal/app/serve.go`：缩略图路由与通用错误出口（`writeReadError`、`writeGalleryWriteResult`、`writeIntakeResult`）统一识别 `errors.Is(err, context.Canceled)`，不误写 `500 INTERNAL_ERROR`。

## 4. 前端全局与分区 `ErrorBoundary`

- 共享核心：`web/src/components/errorBoundaryCore.ts`（纯 TS，可由 Node 原生 strip-types 测试）与 `web/src/components/ErrorBoundary.tsx`（PC & Mobile 共用）。
- 覆盖层级：
  - 全局：`main.tsx` + `App.tsx`（兜底顶层与懒加载路由崩溃）
  - PC 馆：唱片馆主舞台、古典馆舞台、`RecordDetailOverlay`、`PcCmdkPalette`
  - 移动馆：主视口（Lobby / Pop / Classical）、`BottomOverlays`、`DetailLayer`
- 诊断卡片：简洁中文界面展示错误范围、路由、错误信息、组件堆栈摘要、版本与时间，并提供「一键复制错误详情」（Clipboard API + textarea 降级）、「重试当前区域」（分区/覆层）、「返回首页」与「刷新页面」。

## 5. 批量入库与清洗诊断报告（`reports/`）

- 格式：`diagnostic_report/v1` JSON，原子写且拒绝覆盖已有文件或指向数据库/WAL 伴随文件。
- 涉及命令（均新增 `--report-out <path>`）：
  - `tidy plan`：配置 `data-dir` 时默认落盘 `<data-dir>/reports/tidy-plan-<UTC>.json`
  - `tidy apply`：仅 `--approve` 时默认落盘（含中途失败早退）；dry-run / `--reject` / `--cancel` 仅显式传 `--report-out` 时写
  - `gallery sync`：非 `--dry-run` 时默认落盘；`--dry-run` 严格零落盘，仅显式传 `--report-out` 时写
  - `gallery enrich-batch`：非 `--dry-run` 时默认落盘；`--dry-run` 严格零落盘，仅显式传 `--report-out` 时写
  - `intake import`：配置 `data-dir` 时默认落盘（含预览与 `--apply`）
- 异常分类：`missing_cover`、`no_tracks`、`unmatched_identifier`、`duplicate_conflict`、`low_confidence_metadata`、`processing_failure`。每条异常保留 `release_id` / `source_path` / 识别字段与定向重跑提示；汇总层输出 `retry_release_ids` 与 `retry_source_paths`。
- `--json` 模式下 stdout 仍仅输出单个合法 JSON，不混入报告路径提示文字。
