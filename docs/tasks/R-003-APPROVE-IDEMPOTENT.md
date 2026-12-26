# R-003 任务卡：人工批准流程（R-003a 已批准·只读）与业务写入（R-003b 未授权）

- **状态**：
  - **R-003a（只读 Plan 与审批体验）**：**Done** — PR #9 已合并（2026-12-26，Miro 16:27《批准合并 R-003a（保留已知限制）》Approved with Known Limitations；merge commit `6130eb4a95501e0558cebce5af140ed5f4a2e00c`，head `22b5484f55282f244c13cf47b5fa004613887984`；报告 `docs/reports/R-003a.md`）
  - **R-003b（业务数据库写入）**：**未授权**（数据模型及收藏关系须另行提案审批；本次 R-003a 批准不外推到任何写入阶段）
- **日期**：2026-12-26
- **所属**：真实音乐闭环 S5 人工批准（R-003a：审批流程与验证，零写入）
- **前置**：R-001（已合并 `27862ae`）、R-002（已合并 `d0ebbbd`）；DEV-005 `RunIdempotent`（供 R-003b 使用）
- **设计依据**：Q-F（CLI `plan` + `apply --approve`；默认 dry-run；apply 绑定提案版本/摘要；未批准不写库/复制/改标签）；Miro 14:40 / 14:33 / 15:14 / 15:50 / 16:13 / 16:27 邮件

## 0. v0.5 对齐

- **v0.5 目标**：P2 / Slice 4「安全归档」的人工审阅/批准/审计阶段；保持私人收藏账本定位（不是单纯文件整理工具）。
- **用户可完成的操作/演示**：`musiclib plan` 输出中文可读审阅摘要 + JSON；人工核阅后 `apply --approve --confirm-hash <hash>` 批准（R-003a 仅验证）、`--reject` 拒绝、`--cancel` 取消、默认 dry-run；可 `--choose-release <候选ID>` 人工选择发行版本。
- **是否改变产品规则**：否（实现既有"人工裁决权/写库需审批"规则；不新增规则）。

## 0.1 R-003a 已批准范围（Miro 15:14；本轮实施，零写入）

1. `musiclib plan`：输出结构化 JSON（`--out` / `--json`）与**中文人类可读摘要**：识别依据、候选发行版本、源→目标路径、拟变更标签（原值→拟写值）、冲突及待确认事项、汇总计数。
2. **审批交互安全验证**：默认 dry-run；支持明确批准 `--approve`、拒绝 `--reject`、取消 `--cancel`；审批与提案摘要/哈希（`--confirm-hash`）、源文件 SHA-256 绑定；提案变化后必须重新确认。
3. **允许用户在提案中明确选择发行版本**（`--choose-release <候选ID>`）：选择及依据写入提案并在审批摘要可见；**不得要求用户修改原始音频标签**解决歧义。
4. **本阶段不执行任何业务数据库写入、文件复制、标签修改**；拒绝、取消或验证失败**零写入**；批准也仅输出验证结果（零写入）。
5. 首版 CLI 参数配置；`plan` 有 pending 仍返回 0；不可用/未批准/需重新确认的 apply 返回 **3**；退出码一致并有测试。
6. 执行前强制复核：提案完整性（重算 `request_hash`/`proposal_id`）、批准状态（显式 `--approve` + `status=ready_for_approval` 且无冲突/待确认/needs_review）、**实际文件系统**冲突（归档根预先存在、目标按规范化/大小写不敏感不存在）、源文件 SHA-256 未变。

## 0.2 R-003b（业务数据库写入）——未授权，另行提案

- 首版写入范围、collection_items 口径、批准记录持久化、幂等写入（`RunIdempotent` scope/key/hash）、失败零写入/未知结果不重试等见 `docs/design/R-003-IMPLEMENTATION-PLAN.md` §5–§6 与 `docs/design/R-01-R-02-DESIGN-PROPOSAL.md` v0.3 §5；**在 Owner 批准前不实现**。
- **待 Owner/Copilot 复核（2026-12-26 Miro 19:25/19:30/19:39）**：R-003b 范围选项 1（仅写 Artist/Release 目录）vs 选项 2（推荐：目录 + 用户显式“加入收藏”最小闭环：人工确认后创建 `collection_items` physical/digital + 1 张 append-only 审计表 + 幂等事务；不建 DigitalCopy/FileSet/StorageLocation 表、不复制/不改标签）；详细方案草案见 `docs/design/R-003b-IMPLEMENTATION-PLAN.md`，产品/架构拟更新与**技术债 TD-1–TD-4 偿还计划**见 `docs/design/ARCHITECTURE-PRODUCT-UPDATE-PROPOSAL.md`；尚未批准，任务卡与实现均不因讨论稿变更授权状态。
- 不得提前用 Artist/Release 写入方案固化不完整的收藏关系。

## 0.3 产品风险登记（未解决；Miro 15:14 要求正式记录）

> 以下两项与 `docs/PRODUCT.md` v0.5 基线相关，**尚未获得 Owner 最终业务决定；不是已解决事项**，Agent 不得自行裁决或通过实现固化。

1. **收藏口径（未决）**：数字文件、实体唱片抓轨与实体收藏件如何关联，以及何时创建/计入 `collection_items`，仍无 Owner 最终决定。
   - 与 v0.5 关系：`docs/PRODUCT.md` §1.1 原则 / §3.1–3.2 基本语义与统计口径（抓轨不产生 `collection_items` 行；实体与数字关系待定）。
   - 当前限制：R-003a 完全不写数据库；R-003b 不得在口径未决前写入 Artist/Release 或 `collection_items`。
   - 需 Owner 批准：数字归档是否/何时创建 digital collection item；抓轨与实体件关联模型；计数口径。
2. **版本身份（未决边界）**：艺术家、专辑及年份匹配**仅代表本地证据匹配**，不等于用户已确认具体发行版次；即使只有一个候选，也必须保留证据、置信边界与人工裁决入口。
   - 与 v0.5 关系：`docs/PRODUCT.md` §6.1–6.2（信息分离、匹配可解释）、§7 归档与安全操作合同（人工审批）。
   - 当前限制：参见 `docs/reports/R-002.md` §4.1 与 `docs/design/REAL-LOOP-DECISIONS.md` 风险登记。
   - 需 Owner 批准：版次确认的统一交互与证据字段（R-003b/R-004 之前不得自动认领版次）。

## 1. R-003a 验收标准（已实现，见报告）

1. `plan` 输出中文人类可读摘要（识别依据/候选版本/源→目标/标签原值→拟写值/冲突/待确认/汇总计数/下一步）+ 结构化 JSON；`--json` 输出可解析 JSON；排序确定。
2. `apply` 默认 dry-run；`--reject` / `--cancel` 输出"未写入任何内容"并零写入；无 `--approve` 或 confirm-hash 缺失/不符 → 退出码 3；`needs_review`/冲突/待确认/`needs_review` 曲目 → 退出码 3 并列出原因。
3. 提案被篡改（任意字段/ID/摘要）→ 退出码 4；源文件 SHA-256 变化 → 4；归档根缺失（不自动创建）→ 4；实际目标已存在（规范化/大小写不敏感）→ 4；以上均零写入。
4. `--choose-release`：只能选候选 ID（否则退出 2 并说明）；选择写入 `ReleaseSelection`（mode/release_id/candidate_count/basis）并改变 `request_hash`；摘要与审批输出可见选择及依据；无需改音频标签。
5. R-003a 全程不写业务 DB、不复制文件、不改标签：测试断言归档根、源目录、目录数据库字节/行数均未变化。
6. 门禁：`gofmt -l .` 空；`go vet ./...` 过；`go test ./... -count=1 -v` 全过（含真实专辑 CLI 集成测试，`MUSICLIB_TEST_ALBUM` 设置时）；`-race` 过；amd64/arm64 `go build ./...` 成功；无新依赖、无 DDL 改动。

## 2. 易用性验收（v0.5 私人唱片馆基线）

- 非开发用户能读懂摘要：文件去哪、为什么这样识别、标签会改什么（原值→拟写值）、哪需确认、下一步命令；
- 失败提示给原因与下一步（例如"缺少 --confirm-hash，请核对摘要后运行 …"、"提案已被修改，请重新 plan 并重新确认"、"归档目标已存在 …（不会覆盖）"）；
- 发行版本候选以 ID/标题/年份/状态列出，人工选择在摘要与审批结果中均可见；不要求改动原始音频文件。

## 3. 明确不做（本轮）

- 不做业务 DB 写入（R-003b 未授权）、文件复制（R-004）、标签写入（R-005）、DEV-006；不做 GUI；不联网；不自动认领具体版次；不改源文件/不覆盖目标。

## 实施记录（Worker + Leader，2026-12-26）

- 详见 `docs/reports/R-003a.md`（含真实专辑 CLI 演示、测试命令与结果、审查修正、限制）

## 验收记录（Done，2026-12-26）

- **合并授权**：Miro 16:27《MusicLib PR #9｜批准合并 R-003a（保留已知限制）》— Approved with Known Limitations，同意合并；本次判断基于对两份整改增量 Diff 的独立静态审查及 Leader 提供的 head 测试/零写入证据（**Miro 方未独立复跑 Go 测试；236 PASS、Race、双架构构建与零写入快照为 Leader 执行证据**）
- **合并前核对**：PR #9 OPEN、head 严格等于 `22b5484f55282f244c13cf47b5fa004613887984`、base `9e186e52bb595b7f7e0a6ef46d78bd3d473ec7ca`、MERGEABLE/CLEAN、工作区干净、`22b5484..HEAD` 无差异；复跑门禁 `gofmt` 0 行、`vet` 通过、`MUSICLIB_TEST_ALBUM=… go test ./... -count=1 -v` **236 PASS / 0 FAIL / 0 SKIP**、`-race` 通过
- **合并结果**：PR #9 合并，merge commit `6130eb4a95501e0558cebce5af140ed5f4a2e00c`；本地 main ff 同步
- **复审整改闭环**：Miro 15:50 提出的 2 Major + 1 Minor（`--out` 符号链接绕过、SQLite WAL/SHM 符号链接漏检、CLI 命令 Shell 转义）已在 `22b5484` 修复并附回归测试；Miro 16:27 认可三项修复及证据
- **保留的已知限制（合并后继续有效）**：
  1. `--out` 校验与落位之间存在本机受信任单用户 Linux 环境下的父目录 TOCTOU 残余（已按解析后的真实目录落位，但未做目录 fd/openat 级隔离；不宣称完全消除）
  2. Shell 引用仅 POSIX（项目当前仅 Linux）
  3. `OpenReadOnly` 要求目录库干净关闭（存在 `-wal`/`-shm` 伴随文件时 fail closed 拒绝并提示）
  4. plan 为目录快照：plan 后新增/变化的专辑文件不会被重扫；apply 不复查目录库
  5. **R-003b 真正写库前必须在写入事务内重新复核目录库**；本次 R-003a 批准不得外推到 R-003b/R-004/R-005 等任何写入阶段
  6. 摘要偏长未加 `--brief`（非阻塞，后续可选）
- **边界保持**：R-003b、R-004、R-005、DEV-006 仍未授权；v0.5 基线、R-01 收藏口径与 R-02 版本身份边界保持原状（见 §0.2/§0.3，未改写、未视为解决）
