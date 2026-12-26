# R-003 任务卡：人工批准流程（R-003a 已批准·只读）与业务写入（R-003b 未授权）

- **状态**：
  - **R-003a（只读 Plan 与审批体验）**：**Done** — PR #9 已合并（2026-12-26，Miro 16:27《批准合并 R-003a（保留已知限制）》Approved with Known Limitations；merge commit `6130eb4a95501e0558cebce5af140ed5f4a2e00c`，head `22b5484f55282f244c13cf47b5fa004613887984`；报告 `docs/reports/R-003a.md`）
  - **R-003b（业务数据库写入）**：**方案已获 Approved with Changes；仍未授权实现/迁移执行**（Miro 19:54 要求提交最终任务卡、CLI 示例、测试矩阵与拟议 SQL 供审查；实现与迁移 002 执行须另行明确授权）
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

## 0.2 R-003b（业务数据库写入）——方案已获批（Approved with Changes），实现/迁移执行未授权

- **方案依据**：Miro 19:54《R-003b 方案复审意见与下一步执行指令》（Approved with Changes）；最终实施任务卡见 `docs/tasks/R-003b-ADD-TO-COLLECTION.md`，拟议 SQL 见 `docs/design/proposed-sql/002_collection_claim_decisions.sql`（**仅待审文本，未放入 migrations、未执行**）。
- **范围**：选项 2——目录实体 + 用户显式“加入收藏”最小闭环（复用现有 `collection_items`，必要时写 artists/releases/release_artists；新增 1 张 append-only 审计表 `collection_claim_decisions`；单事务幂等；不建 DigitalCopy/FileSet/StorageLocation/File 表；不复制文件、不改标签、不做架构重构）。
- **关键交互（按 Miro 19:54 修订）**：不使用用户手工计算的 `--copy-index N`；用显式“再加入一份收藏”意图 `--another-copy`，系统内部生成独立 `claim_id`/幂等标识；同提案重放返回原 CollectionItem ID 不新增；有意第二份须重新生成提案并再次人工批准。
- **待复核/批准**：最终任务卡、CLI 示例、claim 幂等/第二份收藏测试矩阵、迁移 002 完整拟议 SQL 与验证/恢复方案；**R-003b 实际实现、迁移 002 执行及 R-004/R-005/DEV-006 均须另行明确授权**；既有 R-003a 零写入行为与 proposal/v1 兼容性必须保持。
- 不得提前用 Artist/Release 写入方案固化不完整的收藏关系。

## 0.3 产品风险登记（2026-12-26 已解决并纳入基线）

> R-01 收藏口径与 R-02 版本身份边界已由 Owner/Copilot 确认（Miro 19:25 / 19:30 / 19:39 / 19:54），并写入 `docs/PRODUCT.md` 与 `docs/ARCHITECTURE.md`；原“未解决”登记保留历史记录于 `docs/design/REAL-LOOP-DECISIONS.md`。R-003b 实现、迁移 002 执行及后续写入阶段仍需单独授权。

1. **收藏口径（已解决）**：见 `docs/PRODUCT.md` §1.1、§3.1、§3.2、§5、§7.1——收藏按独立取得/拥有的资产计数；CD+抓轨=1 收藏、另购数字=+1、复制/备份不增加；CollectionItem 仅由人工显式加入收藏创建；区分 Digital Copy / Provenance / File Set / Storage Location；数字化/备份状态由记录推导；允许人工登记未验证数字副本；收藏事实与版次确认解耦。
2. **版本身份边界（已解决）**：见 `docs/PRODUCT.md` §6.2、§7.1——本地证据匹配（候选）≠人工选择候选≠人工确认版次；本地新建 Release 默认 `pending_confirmation`；年份不一致需显式确认并记录理由；pending 候选仅可显式作为待确认版次关联，不自动升级。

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
