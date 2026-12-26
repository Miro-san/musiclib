# MusicLib

个人音乐收藏管理系统。底层 Core 用 Go 自研，SQLite 作为唯一收藏账本，原始音乐文件只读、绝不修改或删除；目标是部署到 Linux NAS（linux/arm64 与 linux/amd64）。

当前状态（2026-12-26）：**R-003a 已合并**（只读 `plan` + `apply` 审批验证，**零写入**）。已完成 DEV-003/004/005/005a、R-001（只读扫描与 SHA-256）、R-002（身份识别与提案）、R-003a（CLI 中文审阅摘要、人工选择发行版本、审批校验）。**R-003b（业务数据库写入）、R-004（复制）、R-005（标签写入）、DEV-006 未授权，暂缓**。产品基线见 `docs/PRODUCT.md`（v0.5，未改动）；未决产品风险 R-01（收藏口径）与 R-02（版本身份边界）见 `docs/design/REAL-LOOP-DECISIONS.md`，**尚未解决**。

## 模块路径说明

当前 `go.mod` 使用占位模块路径 `example.com/musiclib`。正式远程仓库地址确定后，需要：

1. 修改 `go.mod` 中的 `module` 行；
2. 更新仓库内所有 import 路径；
3. 更新本 README 的说明。

## 目录结构

```
cmd/musiclib/        可执行程序入口（version / plan / apply）
internal/app/        CLI 工作流（plan 审阅、apply 审批验证；R-003a 零写入）
internal/core/       领域模型与业务规则（自研 Go）
internal/storage/    SQLite 持久化（唯一收藏账本；含只读打开 OpenReadOnly）
internal/adapters/   ffprobe 只读探测、localfs 只读扫描/哈希/归档目标复核
docs/                产品基线、架构、设计、任务卡与验收报告
```

## 常用命令

```bash
gofmt -l .
go vet ./...
go test ./... -count=1 -v
MUSICLIB_TEST_ALBUM=/home/superbrick/music-samples/songdongye-zaixiangxiang \
  go test ./... -count=1 -v     # 含真实测试专辑集成用例（未设置时仅真实夹具用例 SKIP）
CGO_ENABLED=1 go test ./... -count=1 -race

# 跨平台纯 Go 构建（产物写到临时目录）
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /tmp/musiclib-amd64 ./cmd/musiclib
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o /tmp/musiclib-arm64 ./cmd/musiclib

# 运行
go run ./cmd/musiclib version
go run ./cmd/musiclib plan --dir <专辑目录> [--db <目录库>] [--archive-root <归档根>] [--out <新提案.json>]
go run ./cmd/musiclib apply --plan <提案.json>                                          # 默认 dry-run
go run ./cmd/musiclib apply --plan <提案.json> --approve --confirm-hash <request_hash> # 仅验证审批（零写入）
go run ./cmd/musiclib apply --plan <提案.json> --reject | --cancel
```

退出码：`0` 成功/生成提案（含 needs_review）/dry-run/拒绝/取消；`2` 用法或参数错误；`3` 不可应用或需重新确认；`4` 完整性、源文件或实际文件系统校验失败；`5` 运行时/IO 错误。

## 文档

### 给外部审阅者 / 其他 AI 的入口

本仓库为**公开仓库**（无需登录即可读取），文档与代码均在 GitHub `main` 上。推荐阅读顺序：

1. [docs/PRODUCT.md](docs/PRODUCT.md)：产品目标与不可妥协原则（v0.5 基线）
2. [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)：架构与分层边界
3. [docs/design/REAL-LOOP-SLICE.md](docs/design/REAL-LOOP-SLICE.md)：真实闭环最小切片（S1–S7）与设计基线
4. [docs/design/REAL-LOOP-DECISIONS.md](docs/design/REAL-LOOP-DECISIONS.md)：决策清单 D1–D12 与**未决产品风险 R-01/R-02**
5. 最新任务与验收：[docs/tasks/R-003-APPROVE-IDEMPOTENT.md](docs/tasks/R-003-APPROVE-IDEMPOTENT.md)、[docs/reports/R-003a.md](docs/reports/R-003a.md)
6. [AGENTS.md](AGENTS.md)：开发规则、安全边界与交付要求

审阅时请注意边界：R-003a 仅审批验证、**零业务写入**；R-003b 及后续写入阶段未授权；原始音乐文件只读；v0.5 基线、R-01/R-02 风险记录不得擅自改写或视为已解决。

### 全部文档索引

- [AGENTS.md](AGENTS.md)：开发规则与交付要求
- [docs/PRODUCT.md](docs/PRODUCT.md)：产品目标与规则（v0.5 基线）
- [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)：已批准架构与待决定事项
- 真实闭环：
  - [docs/design/REAL-LOOP-SLICE.md](docs/design/REAL-LOOP-SLICE.md)
  - [docs/design/REAL-LOOP-DECISIONS.md](docs/design/REAL-LOOP-DECISIONS.md)
  - [docs/design/R-003-IMPLEMENTATION-PLAN.md](docs/design/R-003-IMPLEMENTATION-PLAN.md)
  - [docs/design/R-01-R-02-DESIGN-PROPOSAL.md](docs/design/R-01-R-02-DESIGN-PROPOSAL.md)（设计讨论稿 v0.3：架构边界 Core vs 外挂/防肿 + R-01 收藏口径/数字副本模型 + R-02 版本身份边界；**未批准**，待 Owner 拍板）
  - [docs/design/ARCHITECTURE-PRODUCT-UPDATE-PROPOSAL.md](docs/design/ARCHITECTURE-PRODUCT-UPDATE-PROPOSAL.md)（PRODUCT/ARCHITECTURE 拟更新条款，含**架构技术债 TD-1–TD-4 偿还计划**；**未应用**，待 Owner 批准）
  - [docs/design/R-003b-IMPLEMENTATION-PLAN.md](docs/design/R-003b-IMPLEMENTATION-PLAN.md)（R-003b 详细方案草案：CLI、pending Release、重复收藏确认/重放、事务幂等、审计表/迁移 002、测试门禁；**未授权实现**）
- 任务卡（`docs/tasks/`）：R-001 扫描、R-002 提案、R-003 审批（R-003a Done / R-003b 未授权）、R-004 归档复制（未授权）、R-005 标签写入（未授权）、R-006 易用性复核（草案）；以及历史 DEV-003R2/DEV-004/DEV-005/DEV-005a
- 验收报告（`docs/reports/`）：R-001、R-002、R-003a（最新）、DEV-005a 等
- 历史架构设计（`docs/design/DEV-003-*.md`）
