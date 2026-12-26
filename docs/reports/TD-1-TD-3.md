# TD-1 / TD-3 验收记录（架构技术债：展示迁出 Core + Core 依赖门禁）

- **状态**：**Done**（已合并；R-003b 编码前置已完成）
- **日期**：2026-12-26
- **PR**：https://github.com/Miro-san/musiclib/pull/16 （分支 `refactor/TD-1-TD-3-summary-boundary`）
- **最终 head**：`dd7ed011b56533131c398ddc4ee800719b37de21`
- **合并 commit（= 合并时 main HEAD）**：`db171e6d1cf1a77ba9f09482a19ee85eacceb88d`（2026-12-26 20:36 +0800，merge method: merge）
- **授权与复核**：Miro 20:13 要求独立复核材料；20:24 Changes Requested（仅 TD-3 子包缺口）；`dd7ed01` 整改后 20:35 `Approved for Merge`（按 head `dd7ed01` 合并），同日批准技术债与文档收口。
- **依据**：`docs/PRODUCT.md`（v0.5 基线）、`docs/ARCHITECTURE.md` §1.1/§2/§3（TD-1/TD-3 条目与偿还计划）。

## 交付内容（两个 commit，8 个文件，+442 / −102）

1. **TD-1 展示/Shell 迁出 Core**（`9a29f93`）
   - `internal/core/summary.go`（332 行）→ `internal/app/summary.go`（349 行，R090）；`internal/core/shellquote_test.go` → `internal/app/shellquote_test.go`（R098，仅包名）。
   - 调用点更新：`internal/app/plan.go:340`、`internal/app/apply.go:156/169/187/218/225`、`internal/app/app_test.go:976`。
   - 摘要测试从 `internal/core/proposal_test.go` 迁至 `internal/app/summary_test.go`（本包 `summaryFakeCatalog` 适配）；候选/人工选择摘要断言仍由 `internal/app/app_test.go:487-504`、`:720-734` 覆盖。
   - 行为不变证据：`CGO_ENABLED=0 go build -trimpath -buildvcs=false` 下 base 与 head 二进制 sha256 完全一致；同输入 31 场景 CLI 对照（文本/JSON、plan、dry-run/approve/reject/cancel、needs_review、篡改/过期、中文与特殊字符 Shell 引用、错误路径）stdout/stderr/退出码/提案 JSON/沙箱文件快照逐字节一致（仅命令记录中的二进制路径名不同）；proposal/v1 提案字节与 `request_hash` 不变。
2. **TD-3 Core 依赖边界门禁**（`9a29f93` 初版 + `dd7ed01` 整改）
   - 新增 `internal/architecture/architecture_test.go`：`filepath.WalkDir` **递归**遍历 `internal/core` 及所有子包的非测试 `.go` 文件（跳过 `_test.go`），禁止 import `internal/storage`、`internal/adapters`、`database/sql`、`net`、`net/http`、`os`、`os/exec`、`io/ioutil`、`syscall`；别名 import 按 import 路径字符串识别；前缀按 `== prefix || HasPrefix(prefix+"/")` 匹配（`internal/storagex` 不误报）。
   - Fail-closed：遍历/读取/解析错误、目录缺失、空目录（无非测试 `.go`）均使测试失败；违规与错误信息给出仓库相对文件路径（如 `internal/core/sub/zz_neg.go`）。
   - 自测 `TestScanCoreImportsFailClosed`：子包 storage/别名 adapters/嵌套子包 `os/exec`、顶层 `database/sql`/别名、`_test.go` 排除、近似前缀不误报、子包解析错误、缺目录、空目录。
   - 整改前后注入对照（独立副本，未改 PR worktree）：修改前子包注入 storage/adapters/os/exec 与子包解析错误均 **PASS（漏检）**；修改后同注入 **FAIL** 并指出文件路径，撤销后 **PASS**；顶层注入前后均 **FAIL**。

## 门禁（`dd7ed01`，Leader 本机 go1.27.5 linux/arm64）

- `gofmt -l .` 空；`go vet ./...` 通过；`CGO_ENABLED=0 GOOS=linux GOARCH=amd64|arm64 go build ./...` 通过。
- `MUSICLIB_TEST_ALBUM=<真实专辑> go test ./... -count=1 -v`：**247 PASS / 0 FAIL / 0 SKIP**（7 包全部 ok；含新增 1 个测试 + 9 个子用例）。
- 不设 `MUSICLIB_TEST_ALBUM`：242 PASS / 5 SKIP（5 个 env-gated 真实专辑用例）。
- `CGO_ENABLED=1 go test ./... -count=1 -race`：7 包 ok，无 data race。
- 无 `.db`/`.db-wal`/`.db-shm` 残留；未改 `go.mod`/`go.sum`、`cmd/`、`internal/storage`、`internal/core` 业务代码（`core` 仅删除已迁出的展示测试）、迁移文件。

## 检验来源与保留说明

- 上列运行证据由 Leader 本机执行；Copilot 未独立复跑（其结论基于 Diff 与上述证据）。
- 保留边界：`filepath.WalkDir` 不跟随符号链接目录（仓库 `internal/core` 源码树内无此情况）；`parser.ImportsOnly` 只解析 import 声明区，import 块之外的语法错误由 `go build ./...`/`go test ./...` 编译阶段发现。
- 未夹带 R-003b 业务代码、未执行迁移 002（`internal/storage/migrations/` 仍只有 `001_initial.sql`）；R-003b 任务卡与拟议 SQL 保持待复核、未授权。
