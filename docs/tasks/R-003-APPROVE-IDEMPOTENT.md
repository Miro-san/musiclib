# R-003 任务卡（草案）：人工批准与幂等落库（首个写入型小卡）

- **状态**：**方案草案·待批准（未授权实现）**（Miro 14:40 要求准备 R-003 实施方案与任务卡，明确不授权启动任何实际写入功能；方案见 `docs/design/R-003-IMPLEMENTATION-PLAN.md`）
- **日期**：2026-12-26
- **所属**：真实音乐闭环 S5 人工批准（写库）
- **前置**：R-001、R-002；DEV-005 `RunIdempotent`（已合并，含 T1–T5 测试）
- **设计依据**：Q-F（CLI `plan` + `apply --approve`；默认 dry-run；apply 绑定提案版本/摘要；未批准不写库/复制/改标签）

## 0. v0.5 对齐

- **v0.5 目标**：P2 / Slice 4「安全归档」的人工批准/审计阶段（Stage/Verify/Commit 中的审批与幂等落库）。
- **用户可完成的操作/演示**：`musiclib plan` 查看人类可读提案与摘要 → `musiclib apply --plan ... --approve` 批准后落库；无 `--approve` 仅 dry-run；重复批准不重复写入。
- **是否改变产品规则**：否（实现既有"人工裁决权/写库需审批"规则；不新增规则）。

## 0.1 实施方案（Miro 14:40 要求准备，未授权实现）

详见 `docs/design/R-003-IMPLEMENTATION-PLAN.md`，要点：
- `plan`：调用 R-001/R-002 只读链路，stdout 输出**中文人类可读审阅摘要**（专辑/身份/汇总计数/每文件 源→目标/标签原值→拟写值/保留标签/冲突/待确认/跳过/下一步），并写提案 JSON；排序确定；`needs_review` 明确提示不可 apply
- `apply`：默认 dry-run；`--approve` 才写入；`--reject` 零写入；执行前强制复核 ①提案完整性（重算 request_hash 与 proposal_id）②批准状态（显式 `--approve` 且 `status=ready_for_approval`，无冲突/待确认/needs_review）③**实际文件系统**目标冲突（归档根存在且预先创建、目标按规范化/大小写不敏感不存在）④源文件 SHA-256 未变 ⑤身份证据展示、不自动认领版次；任一失败 → **零写入**、退出码 4
- 写入：单一 `storage.RunIdempotent` 事务；`scope=r003.apply`、`key=proposal_id`、`request_hash=RequestHash`；重复/重放返回既有结果，同 key 不同 hash 冲突；失败/未知结果不自动重试
- 首版写入候选范围与 collection_items 口径、退出码、配置入口等 5 个待确认问题见方案 §6，需 Miro/Owner 批复后开工
- **本邮件不授权实现**：本轮仅提交方案与任务卡；R-004/R-005 与 DEV-006 继续暂缓

## 1. 目标

1. `musiclib plan --dir <album>`：调用 R-001/R-002 生成并打印提案（默认 dry-run，不写任何东西）；写入/显示提案摘要（canonical JSON 的 SHA-256）与提案文件路径（如 `--out <file>`）。
2. `musiclib apply --plan <proposal.json> --approve`：
   - 校验提案文件完整性（摘要与内嵌 digest 一致；提案后未被篡改）；
   - 展示将写入的库实体/关系/复制计划/标签变更（dry-run 摘要）；
   - 批准是唯一写库入口：在单个 `RunIdempotent` 事务中写入已批准业务行（artist/release/collection_item/identity_decisions/external_identities/source_metadata 等，仅已批准范围），幂等 key/哈希来自提案；
   - 重复批准、崩溃重放不产生重复数据（复用 T1–T5 思路）；
   - 拒绝/取消（无 `--approve` 或 `--reject`）：不写库、不复制、不写标签，退出码明确。
3. 未批准前（包含 plan 阶段）不得写任何文件到归档目录。

## 2. 明确不做

- 本卡不做复制（R-004）与标签写入（R-005）；不做完整 GUI/设置界面；不自动确认身份（`needs_review` 的提案不可 apply，或要求显式逐项批准——按提案中待确认项决定，见设计）。

## 3. 验收标准

1. `plan` 输出**人类可读的变更摘要**（Miro 14:33 门禁）：按文件列出 源→目标路径、将写入/更新的标签字段（原值→新值）、冲突、待确认项与汇总计数（多少文件将复制/跳过/待确认），而非只有 JSON；中文可读。
2. `apply --approve` 执行前必须对**实际文件系统**复核冲突（不只看提案快照）：目标路径按规范化（Clean/大小写不敏感）检查是否已存在、归档根目录是否存在可写；发现冲突立即中止且**零写入**，报错含冲突路径与下一步。
3. 无反显式 `--approve` → 退出码非 0 或明确拒绝提示，库/归档/源零写入。
4. `--approve` 后同一提案重复执行 2 次：只有 1 次业务写入，第二次返回相同结果/`Replayed`；失败回滚不留半条记录。
5. 篡改提案 JSON（任一字段变化）→ 摘要不匹配，拒绝执行，零写入。
6. 提案内 `needs_review`/冲突未解决 → 拒绝自动应用，提示需要如何处理。
7. `go test ./... -count=1 -v`、`-race`、gofmt/vet/双架构 build 通过；新增测试使用 `t.TempDir()` 与样本夹具只读副本。
8. 输出说明每个操作前后状态（dry-run vs 实际写入），便于非开发用户核对。

## 4. 易用性验收（Miro 13:30）

- 批准提示明确（显示摘要、列出将写入/将复制清单），不易误操作；
- 拒绝/取消后输出明确"未写入任何内容"；错误给出原因与下一步。
