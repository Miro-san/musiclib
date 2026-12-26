# DEV-003R2｜设计文档修正（Owner 批准落地）

- **任务编号**：DEV-003R2
- **负责 Profile**：worker（DeepSeek V4.1 Flash）
- **状态**：Done（Leader 评审通过 2026-12-26）
- **依据**：Miro Yang 邮件 2026-12-26 03:12《MusicLib｜今日进展总结与明日 DEV-004 决策》§四；Owner 于 2026-12-26 在 Telegram 批准 Q1/Q3/Q6，并选定 NULL work_id 修正方案 A。
- **前置**：DEV-003R 已提交（4f44de4）。

## 目标与范围

只改 `docs/design/*.md` 五份设计文档，落实 Owner 指出的两处文档问题并同步批准状态。**不写任何 Go 代码、不改 go.mod/go.sum、不建数据库、不加依赖。**

## 变更清单

### 1. P0 表数统计修正（11 → 12）

计数口径（全库统一）：按物理 `CREATE TABLE` 计数，含 `schema_migrations`；`display_preference_history` 是独立表，不与 `display_preferences` 合并计数。P0 = **12 张表**。

需修正的位置（已定位，行号供参考，以实际内容为准）：
- `DEV-003-REVIEW.md` L85：`| P0 表集 | 11 表（…）` → 12 表。
- `DEV-003-DOMAIN.md` L231 ADR-002：`（11 表）` → `（12 表）`，并把列表中 `display_preferences(+history)` 展开为两张表分别列出。
- `DEV-003R-CHANGELOG.md` L103 R5：`P0 表数 10→11` → 按物理表口径修正为 `11→12`（R5 前 11 张，新增 identity_decisions 后 12 张）。
- `DEV-003R-CHANGELOG.md` L119：`Q1（11 表）` → `Q1（12 表）`。
- 全库搜索其余 `11 表 / 11 张 / 10→11` 残留，一并修正。
- 在 CHANGELOG 末尾追加**勘误条目**：说明旧统计把 preferences(+history) 合并计为一张导致少数一张，依 Owner 2026-12-26 邮件修正为 12；历史记录保留原文引用时须标注为勘误前口径。

### 2. NULL work_id 语义精确化（方案 A：只改措辞，不改 DDL 形状）

在以下三处统一表述（`DEV-003-SQLITE.md` §6 recording_works 注释、`DEV-003R-CHANGELOG.md` R4、`DEV-003-REVIEW.md` Q3 与 S24）：

- **无 recording_works 行** ＝ 该录音暂无作品链接信息（默认状态，unknown）。
- **work_id 为 NULL 的行** ＝ 占位槽：该 position 确有作品但尚未识别。
- **"作品归属 unknown" 的查询口径** ＝ 无行，或全部行的 work_id 均为 NULL。
- NULL 行不参与部分唯一索引 `ux_recording_works_active`；允许同一录音多个占位行，position 必须不同（由 `UNIQUE(recording_id, position)` 保证）。
- 匹配/统计逻辑不得把 NULL 占位当作"确认无作品"。

**红线**：`recording_works` 的 DDL 草案形状（列、可空性、索引、CHECK）一律不动；本项只修文字语义。P0 仍不建此表。

### 3. 批准状态同步（五份文档）

- `DEV-003-SQLITE.md` 头部与 `001_initial.sql` 代码块首行注释：`DRAFT / NOT APPROVED` → **设计已批准（Q1/Q3/Q6，Owner Miro Yang 邮件 2026-12-26 03:12）／未实现、未测试**；DDL 由 DEV-004 落地。
- `DEV-003-DOMAIN.md`、`DEV-003-API.md`、`DEV-003-REVIEW.md` 头部"仍 PROPOSED，未经 Owner 批准"行 → Q1/Q3/Q6 已获 Owner 批准（同上出处）；实现与测试未完成。
- `DEV-003R-CHANGELOG.md` 头部与 L119 状态行同步；历史修订记录保留，勘误见第 1 项。
- **措辞红线**：不得写"已实现 / 已测试通过 / 全部细节已冻结"。批准 ≠ 代码或数据库约束已测试通过（Owner 邮件原话）。API 合同仍为设计参考，服务实现属后续卡。

## 验收标准

1. 全库无"11 表"口径残留（勘误条目中明确标注的历史引用除外）。
2. 三处 work_id 语义表述一致；`git diff` 中无任何 SQL 结构改动。
3. 状态行正确区分"设计已批准"与"未实现/未测试"。
4. `gofmt -l .` 无输出、`go vet ./...` 通过、`go test ./...` 通过（确认未触碰代码）。
5. `git diff` 仅涉及 `docs/design/*.md`、本卡执行记录与报告文件。
6. 本地 commit（不 push）。

## 门禁（全否才可交付）

不改 Go 代码 / 不改 go.mod、go.sum / 不建改 DB / 不加依赖 / 不访问真实曲库 / 不启动服务 / 不推送远程 / 不执行 DEV-004。

## 交付

- 报告写入 `docs/reports/DEV-003R2.md`（按 AGENTS.md §4：文件清单、命令与输出摘要、commit hash、门禁声明、未决事项）。
- 完成后把本卡"状态"改为 Review，并在下方填写执行记录。

## 执行记录（Worker 填写）

- commit hash：`33b57d09e887a94b0a0fbe2951f7840291f1d5b8`（Leader 评审时补记）。
- 测试命令与结果：`gofmt -l .` 无输出（exit 0）；`go vet ./...` 无输出（exit 0）；`go test ./...` → `ok example.com/musiclib/cmd/musiclib (cached)`（exit 0）；`CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./...` 与 `GOARCH=arm64` 均成功（产物输出到临时目录，未入库）。
- 风险与待决事项：Q1/Q3/Q6 仅为设计已批准（Owner Miro Yang 邮件 2026-12-26 03:12），未实现、未测试；DDL 由 DEV-004 落地，API 服务实现属后续卡。Q2/Q4/Q5/Q7 仍待 Owner 批准。`recording_works` DDL 形状未改，仅注释/措辞精确化（方案 A）。本卡变更清单中的 `11 表 / 10→11` 字样为勘误前指令原文引用，保留作任务依据；设计文档中旧口径已修正并在 `DEV-003R-CHANGELOG.md` 文末勘误中标注。

## Leader 评审记录（2026-12-26）

- 逐段审阅 `33b57d0` 全部 diff：表数 12 口径三处修正＋勘误条目合格；方案 A 五点语义在 SQLITE §6 / CHANGELOG R4 / REVIEW Q3+S24 / DOMAIN 一致；DDL 结构零改动（仅注释）；状态行正确区分"设计已批准／未实现未测试"，Q2/Q4/Q5/Q7 保留未决。
- Leader 亲自复跑门禁：`gofmt -l .` 空、`go vet ./...` 通过、`go test ./...` ok；提交仅 7 个 md 文件，无 Go/go.mod/go.sum/.db 改动。
- 结论：**通过，标记 Done**。DEV-004 前置满足，准予派发。
