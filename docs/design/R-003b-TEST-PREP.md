# R-003b 独立测试准备：T-C01–T-C31 覆盖矩阵与 001→002 合成库演练方案（v0.2 整改对齐 · v0.2.1 编号同步 · v0.3 任务卡同步）

- **文档性质**：**测试设计/覆盖矩阵/演练方法（test-design only）**；不包含任何测试代码实现、不实现 `--collect` 业务代码、不把 002 放入 `internal/storage/migrations/`、不在任何真实数据库执行迁移。v0.2 仅对齐 ML-A 整改合同（5 项 + D1–D5），仍不写任何 Go 代码/测试代码。v0.2.1（Leader 编号同步）：把 ML-A-R1 修订版任务卡 §7.1 新增的 T-C27–T-C30 映射到本文件既有 T-CX-19/T-CX-20/T-CX-21/T-CX-22/T-CX-23/T-CX-27/T-CX-24/T-CX-25（见 §2.0），并修正 3 处遗留“待 Owner 决定”措辞与 002 `evidence_json` CHECK 精确文本；仍 docs-only。v0.3（Leader 同步任务卡 v0.3，commit `3ece18e`，已随 PR #21 合并入 `main` `577995a`）：把新增 T-C31 映射到新增 **T-CX-28**，把 T-C27 不可变边界并入 **T-CX-20**（并注 T-CX-19）、把 T-C28 严格 fail-closed 判定并入 **T-CX-21**（并注 T-CX-09/T-C16），并更新版本、覆盖计数、基线与授权口径；仍 docs-only，不写 Go 代码/测试代码。
- **版本 / 修订说明**：**v0.3（2026-12-26，对齐已合并的任务卡 v0.3：T-C31↔T-CX-28、T-C27 不可变边界↔T-CX-19/20、T-C28 严格判定↔T-CX-21；更新基线/授权/计数；test-design only）**；v0.2.1（2026-12-26，同步任务卡 v0.2 的 T-C27–T-C30 编号映射）→ commit `d7ab52f`；v0.2（2026-12-26，对齐 Miro 21:29 ML-A 整改合同）→ commit `568bc78`；v0.1（2026-12-26，commit `5da9cf3`）为初版 T-C01–T-C26 矩阵与 T-CX-01～T-CX-18。
- **日期**：2026-12-26
- **基线**：`main` = `577995addfdb2a4a1a8d53a4d7157733bbc5112a`（PR #19 merge `e2d13f5` + PR #21 merge `577995a`；写本 v0.3 时）；模块 `example.com/musiclib`（Go 1.27.5）；`main` 合并后实测 `go test ./... -count=1` 7 个包全绿（未改任何代码/测试）；002 拟议 SQL 已随 PR #21 合并入 `docs/design/proposed-sql/002_collection_claim_decisions.sql`（静态设计基线，v0.2 最小 Diff：`evidence_json` CHECK + 一致性触发器），`main` 的 `internal/storage/migrations/` 仍只有 `001_initial.sql`。
- **依据**：`docs/tasks/R-003b-ADD-TO-COLLECTION.md`（§7 测试矩阵、§2–§6、§8–§9）、`docs/design/proposed-sql/002_collection_claim_decisions.sql`、`docs/PRODUCT.md` §3.2/§7.1、`docs/design/R-003b-IMPLEMENTATION-PLAN.md`、`AGENTS.md`；以及 Miro 2026-12-26 21:29《ML-A/B/C 复审结论与 R-003b 最后整改项》（Changes Requested）、整改卡 ML-A-R（含已定决策 D1–D5）。
- **授权状态**：**Miro 21:55 已批准 D4**——允许按 PR #21 v0.3 任务卡实施 core/storage/app/CLI、proposal/v2、收藏事务/审计/幂等恢复及对应自动化测试；允许将已批准 002 SQL 纳入**实现分支** `internal/storage/migrations/`，并**仅在 `t.TempDir()` 等隔离合成/测试库**上演练迁移、备份、恢复与故障注入。**仍未授权**：真实目录库迁移或恢复/替换、真实音乐文件修改/复制/标签写入、实现 PR 自动合并、R-004/R-005/DEV-006、003 补偿迁移。本文仍为 test-design only；矩阵行内 “BLOCKED” 标注是 v0.2 冻结时的基线状态，D4 授权后在独立实现 PR 中落地，不再等待设计讨论。

### 修订记录 v0.3（对齐任务卡 v0.3，Miro 21:46 P1/P2/P2 → 21:55 批准）

| 收口点（任务卡 v0.3） | 权威合同要点 | 本文件落点 |
| --- | --- | --- |
| T-C31 `new_pending` 事务顺序与回滚（§5.6） | plan 固定 `existing_count_at_plan=0`、`intent=initial`、`claim_ordinal=1`（`--new-release` 与 `--another-copy` 组合 → exit 2）；同一写事务顺序：校验 → 目录重读（不合并/不改既有）→ 建 Artist（按需）→ pending Release（`status='pending_confirmation'`、`year_precision='unknown'`、label/catalog_number/barcode/country/format=NULL）→ `release_artists` → **确认新 Release 同类计数 == 0 == `existing_count_at_plan`** → 插 item → 回读校验 → 插 audit → idem → COMMIT；任一步失败整事务回滚，无 Artist/Release/`release_artists`/item/audit/idem 半条；重放/跨重启不新建第二个 Release/Artist | **§2.0** 映射 + 新增 **T-CX-28**（并见 T-CX-15/T-CX-20） |
| T-C27 不可变边界（§5.1 追加） | 首版合同：`collection_items.id`/`release_id`/`kind`/`created_at` 创建后**不可变**；R-003b 及首版存储层对 `collection_items` 只 `INSERT` 不 `UPDATE`（无更新 release_id/kind 路径）；测试断言既有 item 行字段（含 release_id/kind/updated_at）不变 + 代码审计无 `UPDATE collection_items`；未来变更须另设历史审计一致性维护机制；本轮不加 DDL 触发器 | **§2.0** 映射 + **T-CX-20** 增补 ⑤⑥（并见 T-CX-19 说明） |
| T-C28 COMMIT 未知结果严格判定（§5.2 重写） | COMMIT 报错立即销毁连接（不回池、不复用、不采信可疑连接上的 ROLLBACK）；复核仅用**新连接只读 SELECT**（5s `context.WithoutCancel`）；**任何**复核查询错误/超时/`SQLITE_BUSY`/连接失败 → `ErrIdempotencyOutcomeUnknown`（不得凭未查到判未提交）；仅全部查询成功且**完整目标态**（幂等行同 `request_hash` + item 的 release_id/kind 一致 + 恰 1 行 audit 一致）→ 成功返回；仅全部查询成功且**完整前态**（无幂等行/无 audit/无计划 item/`new_pending` 无新建目录行）→ 包装 commit error（可重试）；8 类矛盾状态 → unknown 不修复；同 `claim_id`+`request_hash` 重试与跨重启一致；CLI exit 5、不自动重试、不换 `claim_id` | **§2.0** 映射 + **T-CX-21** 扩充判定矩阵（并见 T-CX-09/T-C16） |

### 修订记录 v0.2（对齐 5 项整改合同）

| 整改项 | 权威合同要点（v0.2 写入） | 落点 |
| --- | --- | --- |
| [1] 审计一致性 | 同事务先插 `collection_items` 再插 `collection_claim_decisions`（同一 `release_id`/`claim_kind`/item id 变量）；存储层插审计前回读 `SELECT release_id, kind FROM collection_items WHERE id=?` 必须与 claim 一致，否则错误并回滚零写入；002 新增 `trg_collection_claim_decisions_item_consistency`（BEFORE INSERT，WHEN NOT EXISTS → RAISE(ABORT)）；不修改 001/既有表；触发器总数 16→**19**（原 16 + 2 append-only + 1 一致性）、索引 **14**、表 **13** | §0、F4、T-C15 注、T-C23、T-CX-07、**T-CX-19**、**T-CX-20**、§4.1、§4.2 C/E、§5.1–5.2 |
| [2] 未知提交结果（拟议） | 新增 `storage.ErrIdempotencyOutcomeUnknown`（main 目前不存在）；`RunIdempotent` COMMIT 失败按 `migrate.go resolveCommitOutcome` 语义：销毁连接（不复用可疑连接）→ 受限 ctx（5s、`context.WithoutCancel`）在池上新连接重读幂等键与业务行 →（i）目标态一致=成功（ii）前态一致=包装 commit error 的明确失败（iii）不可判定/矛盾=`ErrIdempotencyOutcomeUnknown`；CLI exit 5 + 固定文案，不自动重试、不生成新 `claim_id`；未导出 `idempotencyCommitHook` seam（测试串行）；三类故障注入 + 关闭重开跨重启 | §0、F4、**T-C16**、**T-CX-09**、**T-CX-21**、§4.2 D |
| [3] `evidence_json`（evidence/v1） | 最小必填顶层键 10 项、4 路径层级映射、storage 结构体校验先行（拒缺键/未知键/非法枚举/超长）+ SQL `CHECK (json_valid(evidence_json) AND json_type(evidence_json)='object')` 兜底、路径脱敏（禁绝对路径/home/完整专辑路径/归档根；只存 `album_basename` 与 `file_name`，不含 `/` 或 `..`） | §0、T-C01/T-C18/T-C20 注、**T-CX-04**、**T-CX-22**、**T-CX-23**、§5.1–5.2 |
| [4] 收藏与归档解耦 | `plan --collect` 可省略 `--archive-root`（省略不计算归档预览/冲突；提供则按 `ListArchiveEntries` 预览；缺失根警告不创建、不影响 plan 成功）；`apply(claim)` 始终校验源 SHA-256 + 提案完整性/状态/确认哈希 + `ValidateRelativeTarget`，仅当 `archive_root` 非空时检查归档根存在/可读与目标冲突（缺失/冲突→exit 4 沿用文案）；空则跳过并摘要明示固定文案；R-003a v1 路径不变（仍要求 `archive_root` 非空，空→4；输出/退出码/黄金哈希逐字节回归） | §0、T-C01/T-C22/T-C24 注、**T-CX-08**、**T-CX-24**、**T-CX-25** |
| [5] 退出码与时间 | 年份不一致：缺 `--confirm-year-mismatch`、缺/空白 `--mismatch-reason`、或 `--mismatch-reason` 未与 `--confirm-year-mismatch` 同用 → plan exit 2（零写入、不落 `--out`）；apply 阶段哈希/目录状态/年份证据与快照冲突或覆盖标记与证据不一致 → exit 4 零写入；`decided_by` 首版固定字面量 `"owner-cli"`（不记 OS 用户）；`decided_at`/`created_at` = UTC RFC3339（秒精度） | §0、**T-C21**、**T-CX-01**、**T-CX-04**、**T-CX-26**、**T-CX-27** |
| [6] 计数与决策 | T-C 26/26 保持；T-CX 18→**27**（新增 T-CX-19～T-CX-27 共 9 项）；D1–D5 与 003 记录入 §6.4；§6.3 原 8 项逐项标注「已定/仍待定」 | §0、§2、§6.3、§6.4、§6.5 |

---

## 0. 结论摘要

| 项目 | 结论 |
| --- | --- |
| T-C01–T-C31 覆盖 | **31/31**：T-C01–T-C26 在 §1 逐号列出（26/26 保持原编号与要点）；任务卡 v0.2 §7.1 的 T-C27–T-C30 与 v0.3 新增 T-C31 均在 §2.0 给出与本文件 T-CX 用例的逐条映射（断言一一对应，不重复造行）：T-C27↔T-CX-19/20（含不可变边界）、T-C28↔T-CX-21（严格判定矩阵）、T-C29↔T-CX-22/23/27、T-C30↔T-CX-24/25、T-C31↔T-CX-28 |
| 任务卡之外建议补充用例 | **28 项**（T-CX-01～T-CX-28，见 §2；v0.1 为 18 项，v0.2 新增 T-CX-19～T-CX-27，v0.3 新增 T-CX-28 对应 T-C31）。任务卡 v0.2/v0.3 的 T-C27–T-C31 与 T-CX 映射见 **§2.0**（T-C27↔T-CX-19/20、T-C28↔T-CX-21、T-C29↔T-CX-22/23/27、T-C30↔T-CX-24/25、T-C31↔T-CX-28） |
| 当前代码与测试的真实缺口（v0.2 对齐合同） | ① `plan`/`apply` 无 `--collect`/`--another-copy`/`--new-release`/`--confirm-year-mismatch`/`--mismatch-reason`/可选字段参数（`internal/app/plan.go:49-77`、`internal/app/apply.go:26-57`）；② 无 `collection_claim` 提案字段、`proposal/v2`、v2 哈希分支（`internal/core/proposal.go:19,749-778` 仅 v1）；③ 无 `collection_claim_decisions` 表/仓储/审计写入，002 仅存在于 `docs/design/proposed-sql/`，且 `main` 现稿只有 2 个 append-only 触发器，**缺**一致性触发器 `trg_collection_claim_decisions_item_consistency` 与 `evidence_json` 的 `json_valid/json_type` CHECK（合同 [1]/[3] 的最小 SQL Diff 已经 PR #21 合并入 `main`（merge `577995a`），`main` 上 002 仍只在 `docs/design/proposed-sql/`，尚未进入 `internal/storage/migrations/`）；④ **`ErrIdempotencyOutcomeUnknown` 在 `main` 不存在**（全局仅 `ErrMigrationOutcomeUnknown`，`internal/storage/migrate.go:40`），`RunIdempotent` 对 COMMIT 错误只做回滚+包装返回（`internal/storage/idempotency.go:118-124,166-168`），无"结果未知"复核/连接销毁/跨重启语义（合同 [2] 为拟议）；⑤ `RunIdempotent` 无 commit/rollback 故障注入 hook（仅迁移有 `migrationCommitHook`/`migrationRollbackHook`，`internal/storage/migrate.go:259-262`；拟增 `idempotencyCommitHook`）；⑥ `apply.go:192-214` 对空 `archive_root` 直接 exit 4，未实现 claim 解耦（合同 [4]）；⑦ 年份不一致的退出码（2/4 分类）与 `decided_by`/UTC RFC3339 时间未在实现/测试中冻结（合同 [5]）。 |
| 加入 002 后既有测试的必改基线 | 现有测试大量硬编码 v1 基线：`expectedTables` 12 表（`internal/storage/helpers_test.go:31-45`）、触发器 16/索引 12（`internal/storage/migrate_test.go:30-37`）、`BackupInfo.SchemaVersion==1`（`internal/storage/backup_restore_test.go:173`）、`Restore(..., SchemaVersionRange{Min:1,Max:1})`（同文件 :699,:751,:769,:813,:849,:881,:1053,:1074）、`musiclib-v1-` 备份名（`internal/storage/open_backup_test.go:98`；`internal/storage/backup_restore_test.go:132`）、`schema_migrations` 行数 1 多处。**002 落地后目标基线为：表 13、索引 14（原 12 + 002 的 2）、触发器 19（原 16 + 2 append-only + 1 一致性）；实现 PR 必须同步适配（见 T-CX-07），否则既有测试会大面积失败**。 |
| 真实专辑 / ffprobe 需求 | 核心 26 项**均不要求** `MUSICLIB_TEST_ALBUM`；全部可用合成专辑目录 + `stubProber`/`fakeProber` 完成。真实专辑 env-gated 用例只需保留/扩展为"真实标签下的 claim 烟雾测试"（T-C01/T-C20/T-C21 可选附加层），默认 `go test` 必须不依赖 ffprobe。 |
| 已定决策 D1–D5 | D1 参数命名按现任务卡保留；D2 幂等键 `claim_id`、`scope="r003b.claim"`、`proposal_id` 保留 UNIQUE；D3 002 SQL 待本次审计一致性与 `evidence_json` 合同关闭后最终确认；D4 未授权、实现与迁移待最终复审后决定；D5 首版 digital claim 仅登记独立拥有事实 ≠ 数字副本/备份、新建 pending 不自动去重合并且摘要须提示可能同名待确认记录。详见 §6.4。 |
| 合同计数（v0.3） | 002 落地后：表 **13**、索引 **14**（原 12 + 002 的 2）、触发器 **19**（原 16 + 2 append-only + 1 一致性）；T-CX 总数 **28**（新增 T-CX-19～T-CX-28）；T-C **31/31**（T-C01–T-C26 原表 + T-C27–T-C31 映射到 T-CX，见 §2.0）。 |
| Owner 待决/阻塞（v0.3） | **已解阻塞**：Miro 21:55 批准 D4（R-003b 实现 + 002 入实现分支 `migrations/` + 仅合成/测试库演练）；D3 002 SQL 静态设计认可（PR #21 已合并 `577995a`，设计基线 v0.2 最小 Diff，v0.3 无变化）。**仍未授权**：真实目录库迁移/恢复/替换、真实音乐文件改动、实现 PR 自动合并、R-004/R-005/DEV-006、003 补偿迁移（仅未来单独审批选项，不承诺无损撤销）。 |

---

## 1. T-C01–T-C26 覆盖矩阵（26/26）

### 1.0 记号与公共 fixture 设计

**当前状态统一说明**：所有用例当前状态为 `BLOCKED（R-003b 未授权，等待 Owner 批准实现与 002 DDL）`；"可复用"列给出 `main` 上可直接借用的测试写法（授权后落地测试时引用）。

**Fixture / 测试替身代号**（授权后应抽为 `_test.go` 内共享 helper，不导出生产 API）：

| 代号 | 含义 | 拟用实现（基于现有模式） |
| --- | --- | --- |
| **F1 合成专辑目录** | 临时目录含 `01.m4a`/`02.m4a`/`cover.jpg`（内容任意、只读哈希） | 复用 `internal/app/app_test.go:560-569 syntheticAlbumDir` + `stubProber`（`app_test.go:21-35`）与 `withStubProber`（`:553-558`）；或 `internal/adapters/localfs/scan_test.go:16-31 fakeProber` |
| **F2 合成目录库（v1 基座）** | `t.TempDir()/catalog.db`，`storage.Open` 迁移后 seed artist/release（含 `status='confirmed'` 与 `pending_confirmation` 两种）、release_artists，可选预置同 release+kind 的 `collection_items` k 件 | 复用 `app_test.go:571-594 seedCatalog` / `:447-469 seedTwoVersionCatalog`，扩展为 `seedClaimCatalog(t, opts)`（支持 pending、预置 item、年份差异、多候选、artist 缺失等） |
| **F3 合成 001/002 库** | 仅 001 迁移的合成库；或 001→002 后的合成库（002 仅来自内存 `fstest.MapFS` 或授权后的 embedded 文件；含一致性触发器 `trg_collection_claim_decisions_item_consistency` 与 `evidence_json` 的 `json_valid/json_type` CHECK） | 复用 `internal/storage/migrate_backup_test.go:30-40 fixtureMigrationsWith002`、`:44-52 openV1FixtureWithData`、`helpers_test.go:48-69 openFixtureDB/openRawFixtureDB`；详见 §5 |
| **F4 故障注入替身** | 在事务内指定位置失败的 `DBTX` 包装（按 SQL 关键字或第 N 次 Exec 失败）；或（仅 storage 包内）测试专用 hook 变量 | 首选 `DBTX` 包装（`internal/storage/idempotency.go:22-26` 已把事务抽象为 `DBTX`，claim 写函数接受 `DBTX` 即可在包内单测包装）；COMMIT 故障注入：仿 `migrate.go:259-262 migrationCommitHook` 的未导出包级 `idempotencyCommitHook`（生产 `nil`、测试串行、不 `t.Parallel`、`t.Cleanup` 复位；见 T-CX-21）。**注意 `ErrIdempotencyOutcomeUnknown` 及 `idempotencyCommitHook` 在 `main` 目前不存在（拟议，属实现授权范围）。** |
| **F5 崩溃辅助子进程** | `exec.Command(os.Args[0], "-test.run=^TestClaimCrashHelperProcess$")`，环境变量传入 db 路径/提案/崩溃阶段，用 `os.Exit(42)` 在业务 INSERT 后、COMMIT 前退出 | 复用 `internal/storage/idempotency_test.go:39-170 TestT1CrashBeforeCommit/TestT1CrashHelperProcess`（DEV-005 T1 模式） |
| **F6 全表行快照** | 打开库读取 `sqlite_master` 表清单 → 每表 `SELECT COUNT(*)` 与排序后的全行内容哈希；并记录 `PRAGMA integrity_check`、`PRAGMA foreign_key_check` | 新增 helper（约 80 行），复用 `app_test.go:90-114 snapshotDir` 思路 + `storage/helpers_test.go:107-126 tableNames` |
| **F7 真实专辑 env** | `MUSICLIB_TEST_ALBUM`（隔离只读测试专辑：11 曲、`01. 雨 (Intro).m4a`、`cover.jpg`、歌词 zip） | **本矩阵默认不需要**；仅可选烟雾层使用 `app_test.go:370-381 requireRealFixture`、`internal/adapters/localfs/scan_integration_test.go:22-138`、`ffprobe/probe_test.go:68-92`；未设 env 必须 `t.Skip` |
| **F8 ffprobe 替身** | 默认测试完全不启动真实 ffprobe：`stubProber`/`fakeProber`；确需验证适配器错误再用伪脚本 | `ffprobe/probe_test.go:95-102 writeFakeProbe`（写可执行 `/bin/sh` 脚本）；`app.plan` 通过 `internal/app/plan.go:21 var newProber` 注入 |

**建议新增测试文件命名**（授权后，均为新增，不改现有测试语义）：
- `internal/core/claim_test.go`（纯规则：kind/intent/ordinal/年份/证据层级/claim_id 格式/`proposal/v2` 哈希与 v1 兼容）
- `internal/storage/claim_test.go`（事务写入、幂等、计数复核、审计、并发、故障注入）
- `internal/storage/migrate_002_test.go`（002 结构/约束/备份恢复/失败注入/恢复演练）
- `internal/app/claim_test.go`（CLI：`plan --collect`、`apply` claim 分支、摘要/退出码/零写入/并发端到端）
- 共享 helper 优先放各包既有 `helpers_test.go`/`app_test.go` 旁的新 `claim_helpers_test.go`，避免与 ML-A/ML-B 文件冲突。

### 1.1 分组 A：首写与重放（T-C01–T-C05）

| 编号与场景摘要（任务卡 §7 原文要点） | 当前状态 / 可复用现有模式 | 计划新增测试名 | 所需 fixture / 测试替身 | 断言要点 |
| --- | --- | --- | --- | --- |
| **T-C01** 首次 physical claim（k=0，选 confirmed 候选）→ approve：新建 1 `collection_item(physical)`+1 audit+1 idempotency；必要目录写入（若不存在的 artist/release 按规则）；文件/归档目录零变化；摘要/输出标注 R-003b 写入 | **BLOCKED**（无 `--collect`、无 claim 写入）。可复用：`app_test.go:383 TestPlanAndApplyRealAlbumCLIFlow`（CLI 全流程/摘要断言）、`:598 TestPlanSuccessAndOutSafetyWithStubProber`（零 DB 字节变化）、`apply.go:121-247`（exit/校验骨架）、`storage/idempotency_test.go:174 TestT2ConstraintFailureRollsBack`（同事务写入模式） | `TestClaimFirstPhysicalExistingConfirmedWritesOneItemAuditIdempotency` | F1+F2（k=0、confirmed 候选）+F6；不需要真实专辑/ffprobe（可选 F7 烟雾） | `plan --collect physical --choose-release <confirmed>` → exit 0，提案 `schema_version="proposal/v2"`、`collection_claim.kind=physical`、`intent=initial`、`existing_count_at_plan=0`、`claim_ordinal=1`、`release_resolution="existing_confirmed"`、`claim_id` 匹配 `^clm_[0-9a-f]{16}$`；`plan` 后 DB 字节/行与演出目录零变化；`apply --approve --confirm-hash` exit 0；行断言：`collection_items` delta=1（kind physical, release_id 原候选, version=1, price_cents/currency/condition/shelf_location 为 NULL）、`collection_claim_decisions` delta=1、`idempotency_keys` delta=1（scope/key/hash 固定）、`artists`/`releases`/`release_artists` delta=0（已存在则不改字段/状态，尤其 release.status 保持 confirmed）；输出含"审批通过（R-003b）"、"CollectionItem"、"审计记录"、"未复制文件、未改标签"；归档根目录树快照不变（`archive_root` 为空时跳过归档根/目标冲突检查并在摘要明示固定文案「未提供归档根：跳过归档目标冲突检查（仅登记收藏账本，不复制文件）」，合同 [4]；见 T-CX-25）；`PRAGMA integrity_check=ok`、`foreign_key_check` 空；**v0.2 注记**：`plan --collect` 可省略 `--archive-root`（合同 [4]）；审计 `evidence_json` 符合 evidence/v1（合同 [3]） |
| **T-C02** 首次 digital claim：1 `collection_item(digital)`；与同 Release physical 并存时计数数字 1/实体 1/Release 去重 1；无文件表写入 | **BLOCKED**。可复用：`storage/schema_test.go:779 TestCollectionStatsFixture`（physical/digital/去重 Release 计数 SQL 断言）、`app_test.go:571 seedCatalog` | `TestClaimFirstDigitalCoexistsWithPhysical` | F1+F2（同 Release 先有 1 physical，再 digital k=0）+F6；不需要真实专辑 | 先批准 physical（k=0），再 `plan --collect digital`（digital 侧 k=0，无需 `--another-copy`）并批准；断言 digital item delta=1、physical 仍 1、`COUNT(DISTINCT release_id)=1`；`release_id` 相同且 release 行不变；无 `digital_copies`/`file_sets`/`storage_locations`/`files` 等表（按 001 实际表清单断言 `tableNames` 仍为 12+1=13，无新增业务表）；digital 提案 `existing_count_at_plan=0`、`intent=initial`；输出标注 R-003b 写入与 kind=digital；**v0.2 注记（D5）**：首版 digital claim 只登记独立拥有事实 ≠ 数字副本/备份（无文件/副本表行）；新建 pending Release 不自动去重合并，摘要须提示可能同名待确认记录 |
| **T-C03** 同一提案重复 apply（批准后）：返回原 CollectionItem ID、Replayed，不新增 item/audit/idempotency 行 | **BLOCKED**。可复用：`idempotency_test.go:463 TestT5CrossRestartReplay`（重放响应/回调不执行）、`:92-136`（重放不新增行）、`app/apply.go:216-220` dry-run 输出模式（供 Replayed 文案对比） | `TestClaimReplaySameProposalReturnsOriginalIDsNoNewRows` | F1+F2+F6；不需要真实专辑 | 首次 approve exit 0 记录 item/audit/idem id；再次执行完全相同命令 exit 0，输出含"Replayed"、CollectionItem 原 id、原 audit id；行断言：`collection_items`/`collection_claim_decisions`/`idempotency_keys` 计数与首次后完全一致，审计行内容/`decided_at`/`created_at` 不变；即使当前同 release+kind 计数已为 1 仍重放成功（幂等优先，见任务卡 §4.2）；DB 文件不新增 sidecar 残留（写完后正常关闭无 `-wal/-shm`） |
| **T-C04** 同 claim 键但 `request_hash` 不同（篡改/别提案）：幂等冲突失败、零写入 | **BLOCKED**。可复用：`idempotency_test.go:358 TestT4SameKeyDifferentHashConflict`（`ErrIdempotencyConflict`、零新增）、`storage/idempotency.go:77-90,126-135`（先查/锁内复查）、`app/apply.go:164-167`（哈希不符 exit 4） | `TestClaimIdempotencyConflictSameKeyDifferentHashZeroWrites` | F1+F2+F6；不需要真实专辑 | storage 层：同 `scope="r003b.claim"`、同 key（**D2 已定：`claim_id`**；`proposal_id` 保留 UNIQUE 非幂等键）提交不同 `request_hash` → 返回 `errors.Is(err, storage.ErrIdempotencyConflict)`，零新增；CLI 层：先成功批准提案 A，再构造同 `claim_id` 但内容不同（并重算合法 hash 或保持原 hash）的提案 B，尝试 apply → 非 0（按约定 4 或 5）、stderr 提示冲突、零写入（F6 全表快照不变），不得复用 A 的 item；注意若 B 自身 hash 不自洽，应在校验阶段即 exit 4 零写入（与 T-C06 区分：本用例覆盖"哈希自洽但幂等键相同、hash 不同"） |
| **T-C05** `--reject` / `--cancel` / dry-run：零写入（无任何表变化） | **BLOCKED**（claim 提案分支不存在）。可复用：`app_test.go:142 TestApplyDryRunApproveRejectCancelFlow`、`:887 TestApplyUnknownFieldTrailingAndRejectSemantics`（reject/cancel 对篡改提案也零写入）、`apply.go:152-162,216-220` | `TestClaimRejectCancelDryRunZeroWrites` | F1+F2（含 claim 提案文件）+F6；不需要真实专辑 | 对有效 claim 提案依次执行：`apply --plan`（dry-run）、`--reject`、`--cancel`、`--approve`（缺 `--confirm-hash` → exit 3）；四种均 exit 0/3 且**不开启写事务**：F6 全表快照（含 `schema_migrations`/`artists`/`releases`/`collection_items`/`collection_claim_decisions`/`idempotency_keys`）逐表一致；DB 字节与目录清单不变；dry-run 输出含将写入清单（1 item/1 audit/必要时目录行/idempotency）但含"未写入任何内容"；reject/cancel 输出零写入文案；残留无 `-wal/-shm` |

### 1.2 分组 B：完整性、过期与“再次一份”计划规则（T-C06–T-C11）

| 编号与场景摘要 | 当前状态 / 可复用现有模式 | 计划新增测试名 | 所需 fixture / 测试替身 | 断言要点 |
| --- | --- | --- | --- | --- |
| **T-C06** 提案被篡改（claim 字段/`claim_id`/哈希不符）：退出 4、零写入 | **BLOCKED**（v2 claim 参与哈希未实现）。可复用：`core/proposal_test.go:932-957 TestVerifyProposalHashDetectsTampering`（字段篡改/ID 篡改/schema 版本）、`app_test.go:199 TestApplyTamperedProposalRejectedZeroWrites`、`apply.go:138-150`（未知字段/尾随 JSON 严格解码） | `TestClaimTamperedProposalClaimFieldsExit4ZeroWrites` | F1+F2（生成合法 v2 提案）+F6；不需要真实专辑 | 对 v2 提案分别篡改：`claim_id`、`kind`、`intent`、`existing_count_at_plan`、`claim_ordinal`、`release_resolution`、`duplicate_confirmation`、`year_mismatch_overridden`、`mismatch_reason`、`acquisition_channel`、`acquired_on`、`notes`、`request_hash`、`proposal_id`、顶层任意字段——**每项**不改嵌入 hash 时 `VerifyProposalHash` 必报 `request_hash mismatch`/`proposal_id mismatch`；CLI exit 4、stderr 含"完整性校验失败"/"未写入任何内容"；F6 不变；另测未知字段（如 `collection_claim.sneaky`）与尾随 JSON 被严格解码拒绝（exit 4 零写入） |
| **T-C07** plan 后、apply 前同 Release+kind 计数变化（0→1）但提案为 initial：事务内计数复核失败、退出 4、零写入；提示重新 plan | **BLOCKED**（无 claim 事务与计数复核）。可复用：`idempotency_test.go:174 TestT2ConstraintFailureRollsBack`（失败全回滚）、`app_test.go:222 TestApplySourceChangedRejectedZeroWrites`（plan 后状态变化即拒） | `TestClaimStaleInitialCountApplyExit4ZeroWrites` | F1+F2+F6；不需要真实专辑 | 生成 initial 提案（`existing_count_at_plan=0`）后，直接向库插入同 release+kind 的 1 条 item（模拟他人/另一提案成功）；再 `apply --approve --confirm-hash` → exit 4、stderr 含"目录状态已变化/请重新 plan"（含 `--another-copy` 提示）；F6 断言**零写入**：`collection_items` 仍 1、`collection_claim_decisions` 仍 0、`idempotency_keys` 仍 0（失败不得留幂等行）；audit 0 行 |
| **T-C08** k=1 时 `--another-copy` 生成新提案并批准：新 `claim_id`/新 hash；事务校验当前计数=1 后新增第 2 件；审计 `intent=additional,existing_count=1,claim_ordinal=2` | **BLOCKED**（无 `--another-copy` 参数与计数逻辑）。可复用：`app/plan.go:49-77`（flag 解析样式）、`core/proposal.go:749-778`（hash/ID 派生）、`idempotency_test.go`（幂等键新 key 语义） | `TestClaimAnotherCopySecondItemAuditOrdinal2` | F1+F2（预置同 release+kind k=1，或先走 T-C01 后继续）+F6；不需要真实专辑 | `plan --collect physical --another-copy` → exit 0；新提案 `claim_id !=` 首次 `claim_id`、`request_hash !=` 首次、`intent=additional`、`duplicate_confirmation=true`、`existing_count_at_plan=1`、`claim_ordinal=2`；摘要含"已有 1 件同类收藏/有意再次取得/将新增第 2 件/需要重新人工批准"；未加 `--another-copy` 重放同一批准提案仍仅重放不新增；批准新提案（须重新 `--approve --confirm-hash`）→ exit 0；`collection_items` delta=+1（第 2 条独立 id）；审计行 `claim_intent='additional'`、`existing_count=1`、`claim_ordinal=2`、`duplicate_confirmation` 对应字段与 `collection_item_id` 指向新 item；`idempotency_keys` 新 key 行 +1 |
| **T-C09** k>0 但未加 `--another-copy` 执行 plan：退出 2，提示已有 k 件并说明加 `--another-copy`；不产生可批准提案 | **BLOCKED**。可复用：`app_test.go:339 TestPlanUsageAndNoSideEffectsOnMissingRoot`（plan 用法错误/不落文件）、`plan.go:242-252`（exit 2 骨架） | `TestClaimPlanExistingCountWithoutAnotherCopyExit2` | F1+F2（预置 k=1、k=2 两种）；不需要真实专辑 | 不带 `--another-copy` 执行 `plan --collect physical` → exit 2；stderr 含现有数量 k、`--another-copy` 指引、可取消提示；**不生成提案文件**（`--out` 路径不存在）、不写 DB（F6 不变）、不改源目录；k=2 时同样退出 2 且消息含 2；`--collect digital` 在 physical k>0 但 digital k=0 时应正常成功（与 T-C26 呼应，避免跨 kind 误拦） |
| **T-C10** k=0 时加 `--another-copy`：退出 2，提示无需再次取得标记 | **BLOCKED**。可复用：同上（`plan.go:242-252`、`app_test.go:339`）；`app_test.go:775-778`（plan 用法错误断言样式） | `TestClaimPlanAnotherCopyWhenCountZeroExit2` | F1+F2（k=0）；不需要真实专辑 | `plan --collect physical --another-copy`（k=0）→ exit 2；stderr 含"尚无同类收藏/不需要 --another-copy"；不生成可批准提案文件（`--out` 不落地）、F6 不变；与 T-C09 对称 |
| **T-C11** 第二份提案过期：plan 时 k=1；apply 前另一份已成功使当前 k=2：事务内 `current_count(2) != existing_count_at_plan(1)`，退出 4 零写入 | **BLOCKED**。可复用：`idempotency_test.go:174 TestT2ConstraintFailureRollsBack`（事务内失败全回滚）、`idempotency.go:146-164`（回调失败不写 idempotency） | `TestClaimStaleSecondCopyApplyExit4ZeroWrites` | F1+F2（k=1 基座）+F6；不需要真实专辑 | 以 k=1 生成第二份提案 P2（`existing_count_at_plan=1`）；再生成/批准另一条同样基于 k=1 的提案 P2b 并成功（当前 k=2）；再 apply P2 → exit 4、提示重新 plan；F6：`collection_items` 仍 2（不含 P2）、P2 对应无审计行、`idempotency_keys` **无 P2 的键行**（P2b 的键行保留 1 行）；无半条目录写入 |

### 1.3 分组 C：并发与多份序列（T-C12–T-C14）

| 编号与场景摘要 | 当前状态 / 可复用现有模式 | 计划新增测试名 | 所需 fixture / 测试替身 | 断言要点 |
| --- | --- | --- | --- | --- |
| **T-C12** 同一提案并发/重复 apply（含 `-race`、`-count=100`）：仅 1 item/1 audit/1 idempotency；其余重放同一 ID；无部分写入 | **BLOCKED**。可复用：`idempotency_test.go:300-354 TestT3ConcurrentSameKeySameHash`（goroutine+barrier、回调延迟 120ms 扩窗、`calls==1`、恰好一个非重放）、`idempotency.go:66-174`（BEGIN IMMEDIATE + 锁内复查）、`app_test.go:128-140 runApply`（CLI 调用封装） | `TestClaimConcurrentSameProposalSingleWriteAndReplay`（含 `-race`；`-count=100` 子集用短版本） | F1+F2+F6；并发 N=2/8 goroutine barrier；可在 storage 层直接并发调 claim 事务函数，另加 app 层 4 并发 `runApply`（均写同一临时 DB）；不需要真实专辑 | 所有 goroutine 均返回成功（无 SQLITE_BUSY 泄漏）；恰好 1 个 `Replayed=false`、其余 `Replayed=true`；所有响应/结果返回**同一** CollectionItem ID、release ID、audit ID；`collection_items`=1、`collection_claim_decisions`=1、`idempotency_keys`=1；`integrity_check=ok`、`foreign_key_check` 空；CLI 层并发同样断言表计数与输出中 Replayed 标记；`-race` 下无数据竞争；`-count=100` 必须 100 次全部通过（每次使用独立 `t.TempDir()`） |
| **T-C13** 两个不同提案（不同 `claim_id`）同时基于 k=0 竞争：写事务串行化：至多一个成功（1 item）；另一个计数复核失败退出 4 零写入；不出现 2 件未确认收藏 | **BLOCKED**。可复用：`idempotency_test.go:358-462 TestT4SameKeyDifferentHashConflict`（竞争/冲突断言结构）、`migrate_test.go:241-278 TestMigrateConcurrentAppliesOnce`（并发 start barrier 模式）、`idempotency.go:98`（`BEGIN IMMEDIATE` 串行化） | `TestClaimConcurrentDistinctProposalsSameReleaseAtMostOneWins` | F1+F2+F6；两 proposal 文件各自 `claim_id`/`request_hash` 不同，均 `existing_count_at_plan=0`；N=2 与 N=4 提案一起竞争；不需要真实专辑 | 等待全部完成后：成功数**恰好 1**（`collection_items`=1、`collection_claim_decisions`=1、`idempotency_keys`=1 且只属于胜者）；其余返回计数过期错误（映射 CLI exit 4；storage 层 `ErrClaimCountStale` 等明确错误，零写入）；失败提案的幂等 key 行不存在（因为业务失败回滚）；无 2 件未确认收藏；`integrity_check=ok`；重复 `-race`/`-count=100` 稳定（100 次中每次仍恰好 1 成功） |
| **T-C14** 第三份：k=2 时再次 `--another-copy` 新 plan：新 `claim_id`/新 hash/新批准；新增第 3 件，审计 ordinal=3；与第二份提案互不冲突 | **BLOCKED**。可复用：同 T-C08 模式（flag/摘要/审计断言）+ `idempotency.go` 新 key 语义 | `TestClaimThirdCopyPlanApplyOrdinal3Independent` | F1+F2（预置 k=2 或串行完成 T-C01+T-C08 后）+F6；不需要真实专辑 | `plan --collect physical --another-copy`（k=2）→ exit 0；新 `claim_id` 与前两份均不同、新 hash、`intent=additional`、`existing_count_at_plan=2`、`claim_ordinal=3`；摘要含"已有 2 件/将新增第 3 件"；批准后新增第 3 条 item；审计三行分别 ordinal 1/2/3 且 `claim_ordinal=existing_count+1`、`collection_item_id` 两两不同、`claim_id`/`proposal_id` 唯一；对第二份提案的已用键再次重放仍返回第 2 件（不串到第 3 件）；三份 item 各自 `release_id` 相同但物理行独立 |

### 1.4 分组 D：失败注入与未知提交结果（T-C15–T-C16）

| 编号与场景摘要 | 当前状态 / 可复用现有模式 | 计划新增测试名 | 所需 fixture / 测试替身 | 断言要点 |
| --- | --- | --- | --- | --- |
| **T-C15** 事务中途注入失败（item 后、audit 前/审计后、idempotency 前）：全部 rollback：0 item、0 audit、0 idempotency、目录无半条 | **BLOCKED**（claim 写事务不存在）。可复用：`idempotency_test.go:174-296 TestT2ConstraintFailureRollsBack`（FK/CHECK 失败全回滚+幂等无行）、`idempotency.go:146-149`（回调 err → rollback 包装）、`idempotency_test.go:39-73 TestT1CrashBeforeCommit`（崩溃后 0 行） | `TestClaimFaultInjectionRollsBackAllPositions`（子测试按 4 个注入点） | F1+F2+F6+F4（`DBTX` 包装按 SQL 匹配 `collection_claim_decisions` / 第 N 次 Exec 失败；或崩溃子进程 F5） | 子测试：① item 插入后失败；② audit 插入前失败；③ audit 插入后失败；④ idempotency 键插入前失败（含回调成功但键插入被注入失败）。每项断言：返回错误且 `errors.Is` 对应注入错误；F6：`collection_items`=0、`collection_claim_decisions`=0、`idempotency_keys`=0、**新建的 `artists`/`releases`/`release_artists` 也=0**（无目录半条）、既有 001 数据不变；`integrity_check=ok`；`foreign_key_check` 空；随后清故障、同提案重试可从 0 正常完成一次（1/1/1）；**v0.2 注记（合同 [1]）**：写事务先插 `collection_items` 再插 `collection_claim_decisions`（同一 `release_id`/`claim_kind`/item id 变量）；插审计前回读 `SELECT release_id, kind FROM collection_items WHERE id=?` 不一致即错误并整事务回滚（item/audit/idem/新建目录行皆无）；应用层错配注入见 T-CX-20 |
| **T-C16** 未知提交结果（`ErrIdempotencyOutcomeUnknown`）：退出 5、不自动重试；同提案重试安全，最终仅 1 条 item；不重复审计 | **BLOCKED / 拟议**：**`ErrIdempotencyOutcomeUnknown` 在 `main` 不存在**（仅 `ErrMigrationOutcomeUnknown`，`migrate.go:40`）；`RunIdempotent` 无 COMMIT 结果复核/连接销毁语义（`idempotency.go:118-124,166-168` 直接回滚+包装）；`idempotencyCommitHook` 未实现（v0.2 合同 [2] 拟议）。可复用设计：`migrate.go:420-437 resolveCommitOutcome`（COMMIT 失败→`inTx=false`→尽力 ROLLBACK（不信任）→`discardConn(conn)`→`context.WithTimeout(context.WithoutCancel(ctx), 5s)` 在池上新连接重读→目标态/前态/未知三分）；测试模式：`migrate_test.go:343-467 TestMigrationCommitFailureOutcome`、`idempotency_test.go:39-170`（崩溃后重试恰好 1 条） | storage 层：`TestClaimIdempotencyCommitFailureOutcome`（子测试对应三类故障，见 T-CX-21）；app 层：`TestClaimOutcomeUnknownExit5NoAutoRetryRetrySafe` | F1+F2+F6+F4（`idempotencyCommitHook`，未导出、测试串行不并行）；CLI 层用测试 hook 驱动；不需要真实专辑 | **合同 [2] 断言**：① **落盘成功**：COMMIT 返回错误但实际已提交 → 销毁连接 → 受限 ctx 在池上新连接重读：`idempotency_keys` 该 `(scope,key)` 行存在且 `request_hash` 相同 + 业务行（item/audit）存在 → 判定提交成功，返回存储结果（不重复执行回调）；② **未落盘**：无 key 行 + item 数未变 → 返回包装 commit error 的明确失败（未提交，可重试），DB 0/0/0；③ **不可判定/矛盾**（重读失败，或观察到既非目标态也非前态，如仅有 key 行无业务行、key 存在但 hash 不同）→ `errors.Is(err, storage.ErrIdempotencyOutcomeUnknown)`；**不复用可疑连接**（验证查询在池上新连接执行）；重读 ctx 为 `context.WithTimeout(context.WithoutCancel(ctx), 5s)`（调用方 ctx 已取消仍可复核）。CLI：exit **5**，stderr 固定「提交结果未知，请勿更换提案重试；可用同一提案重试或核对备份」；**不自动重试、不生成新 `claim_id`**（进程只尝试一次写入；不自动换键/新建提案）；同提案同 hash 重试：已提交→`Replayed=true` 返回原 item ID；未提交→正常写一次；**关闭重开 DB 跨重启重试**后最终恒 1 item/1 audit/1 idem，不重复审计 |

### 1.5 分组 E：目录状态、pending/new 与年份（T-C17–T-C21）

| 编号与场景摘要 | 当前状态 / 可复用现有模式 | 计划新增测试名 | 所需 fixture / 测试替身 | 断言要点 |
| --- | --- | --- | --- | --- |
| **T-C17** 事务内目录状态变化：所选 Release 被删/状态或标题/年份快照不符：退出 4、零写入、提示重新 plan | **BLOCKED**。可复用：`app_test.go:222-239 TestApplySourceChangedRejectedZeroWrites`（变更后拒绝模式）、`storage/catalog_read_test.go:116 TestCatalogLookupsAreReadOnly`（只读查找）、`idempotency_test.go:174`（事务回滚） | `TestClaimCatalogStateChangedBetweenPlanAndApplyExit4ZeroWrites` | F1+F2+F6；子测试：①release 标题被改；②release_year 被改；③release.status 从 pending_confirmation 被改为 confirmed（或反之）；④候选 release 被删（需先删 release_artists；若已有 item 则 FK 拒删，用尚未有 item 的新候选）；⑤artist/release_artists 关系变更/冲突；不需要真实专辑 | 每个子测试先生成合法提案，随后仅在库内改动目录状态，再 apply → exit 4、stderr 提示重新 plan；F6 零写入（无 item/audit/idempotency/目录行变化）；注意与 T-C03 区分：**重放**已有成功键时优先返回既有结果（不重新做目录复核）；本用例是**新请求**（无幂等命中）必须在事务内复核失败 |
| **T-C18** `--collect --choose-release <pending>`：允许：item 关联该 pending Release，Release 状态仍 `pending_confirmation`（不升级）；审计 evidence 标注 `human_selected_pending` | **BLOCKED**（无 `--collect` 扩展、无审计表）。可复用：`app_test.go:471-551 TestPlanChooseReleaseThenApproveRealAlbum`、`:701-779 TestPlanChooseReleaseAndApproveWithStubProber`（人工选择候选/摘要/DB 只读断言） | `TestClaimChooseExistingPendingKeepsPendingAuditEvidence` | F1+F2（seed `releases.status='pending_confirmation'` 候选）+F6；不需要真实专辑 | `plan --collect physical --choose-release <pending-id>` → exit 0（非 needs_review）；提案 `release_resolution="existing_pending"`、`release_id=pending-id`；摘要显著标注"待确认版次/仅登记拥有事实/不视为已确认版次"；apply → exit 0；`collection_items` 1 行关联该 pending id；`releases.status` 仍 `'pending_confirmation'`（`year_precision`/其他字段不变）；审计 `release_resolution='existing_pending'`、`edition_evidence_level='human_selected_pending'`、`selection_mode='human_selected_pending'`（合同 [3] 已定映射）、`evidence_json` 为 evidence/v1 且含人工选择 pending 证据（见 T-CX-22）；不修改 release_artists；输出标注状态 pending |
| **T-C19** 无 `--collect --choose-release <pending>`（R-003a 行为）：保持原拒绝（退出 2），R-003a 行为不变 | **BLOCKED**（claim 选择逻辑未实现；R-003a 拒绝 pending 的现有实现见 `core/proposal.go:422-423`「候选 … 状态为 pending_confirmation（待确认记录不可被人工选为已确认版次）」及 `core/proposal_test.go:887-900`，R-003b 必须保持该路径仅 `--collect` 时放行）。可复用：`core/proposal_test.go:887-900`、`app_test.go:471-551`（`--choose-release` 非法/needs_review 断言）、`:775-778`（无效 choose → exit 2）；`core/proposal_test.go:821-930 TestBuildProposalChooseReleaseResolvesAmbiguity/Errors` | `TestClaimWithoutCollectExistingPendingStillRejected` | F1+F2（含 pending 候选）；不需要真实专辑 | `plan --dir ... --db ... --choose-release <pending-id>`（**无** `--collect`）→ 保持 R-003a 拒绝：`core.BuildProposal` 返回 `ErrInvalidChooseRelease`，`plan.go:309-312` 映射为 `ExitUsage` = **exit 2**；不生成可批准提案/`--out` 不落地；DB 字节与行不变、源目录不变；提案若来自旧命令无 `collection_claim` 且 `schema_version="proposal/v1"`；stderr 含"pending_confirmation"拒绝说明 |
| **T-C20** `--new-release`（存在候选时仍强制新建）：事务内新建 `pending_confirmation` Release（字段按 §1.3），不合并既有候选/既有 pending；item 关联新 Release；摘要保留被忽略候选 | **BLOCKED**（无 `--new-release`）。可复用：`app_test.go:598-696 TestPlanSuccessAndOutSafeWithStubProber`（新建候选摘要/流程）、`seedTwoVersionCatalog`（多候选）、`storage/schema_test.go`（release 字段约束） | `TestClaimNewReleaseCreatesPendingNeverMergesAndShowsIgnoredCandidates` | F1+F2（预置同名候选，含一个 confirmed 与一个 pending）+F6；子测试：无候选默认新建、存在候选加 `--new-release`；不需要真实专辑 | `plan --collect physical --new-release` → exit 0；摘要列出全部候选并明确"将新建 pending_confirmation Release，不合并到既有候选"及被忽略候选 ID；提案 `release_resolution="new_pending"`、`new_release` 快照（title/album tag/year 来源）；apply 事务内新建 Release：`status='pending_confirmation'`、`title=本地 Album 标签`、`release_year` 本地可解析年或 NULL/0（按 schema 约定，测试固定）、`year_precision='unknown'`、`label/catalog_number/barcode/country/format` 全 NULL、`notes` 标记本地新建来源；新建 Artist（若本地 artist 未匹配既有）不误用同名已有 Artist 以外的合并规则；`release_artists.credited_name=本地 Artist 标签`；既有候选 release 行数/字段不变（未合并、未改 status）；`collection_items` 1 行指向**新** Release ID（!=既有候选 ID）；审计 `release_resolution='new_pending'`、`edition_evidence_level='new_local_pending'`、`selection_mode='new_local'`（合同 [3] 已定映射）且 `evidence_json` 含被忽略候选（无候选为 `[]` 非 null）；D5：摘要提示可能存在同名待确认记录；重复 apply 重放不新增第二个新 Release |
| **T-C21** 年份不一致候选：缺 `--confirm-year-mismatch` 或缺/空白理由或 `--mismatch-reason` 未同用：plan 退出 2 零写入；补全后允许，审计记录 `year_mismatch_overridden=1` 与 `mismatch_reason` | **BLOCKED**（无参数/审计字段；退出码规则 v0.2 已定，见合同 [5]）。可复用：`app_test.go:701-779`（候选选择+批准流程）、`plan.go:309-319`（exit 2 用法分类）、`core/proposal_test.go:821-930`（choose-release 校验） | `TestClaimYearMismatchRequiresFlagAndReasonThenAuditsOverride`、`TestClaimYearMismatchExitCodeMatrixAndApplyEvidenceConflict`（T-CX-26） | F1+F2（候选 release_year=2020，专辑标签 date 解析 2026）+F6；不需要真实专辑 | **合同 [5] 断言**：plan 阶段 **exit 2**（零写入、不落 `--out`、不写 DB）：① 年份不一致但缺 `--confirm-year-mismatch`；② 带 `--confirm-year-mismatch` 但缺 `--mismatch-reason` 或仅空白（`""`/纯空白）；③ `--mismatch-reason` 未与 `--confirm-year-mismatch` 同用（单独给 reason 或年份一致时给 reason 均属用法错误 exit 2）。提供两者（非空理由文本）→ `plan --collect` 成功、摘要显示年份差异与理由、提案 `year_mismatch_overridden=true`、`mismatch_reason=<原文>`；apply → exit 0；审计 `year_mismatch_overridden=1`、`mismatch_reason` 非空原文、`evidence_json.year_mismatch{overridden,local_year,release_year,reason}` 与列一致；apply 阶段哈希/目录状态/年份证据与快照冲突或覆盖标记与证据不一致 → **exit 4 零写入**（见 T-CX-26）；`decided_by="owner-cli"`、`decided_at`/`created_at` UTC RFC3339 秒精度（见 T-CX-27） |

### 1.6 分组 F：兼容、迁移、副作用、可选字段与计数（T-C22–T-C26）

| 编号与场景摘要 | 当前状态 / 可复用现有模式 | 计划新增测试名 | 所需 fixture / 测试替身 | 断言要点 |
| --- | --- | --- | --- | --- |
| **T-C22** 旧 proposal/v1 提案（无 claim）验证与 apply：hash 校验通过/不通过行为同 R-003a；apply 始终零写入（不进入 claim 分支） | **BLOCKED**（需要实现 v2 后回归 v1；当前 v1 行为本身已实现，可直接复用为基线）。可复用：`core/proposal_test.go:932-957`、`app_test.go:142-198 TestApplyDryRunApproveRejectCancelFlow`、`:199-221`、`:383-445 TestPlanAndApplyRealAlbumCLIFlow`（v1 摘要"审批验证通过（R-003a）…零写入"）、`:538-544`（DB 字节不变） | `TestClaimV1ProposalCompatibilityAndZeroWriteRegression` | F1（默认无 `--collect` 生成 v1 提案）+F2（目录库存在但零写入）；不需要真实专辑/ffprobe（可选 F7 原真实流程保留） | 无 `--collect` 的 plan → `schema_version="proposal/v1"`、JSON **不含** `collection_claim` 键（`omitempty`）；`CollectionClaim` 追加不影响既有字段顺序/哈希；同一 v1 提案在实现前后 `request_hash`/`proposal_id` 金值不变（建议固定一份黄金 JSON fixture 做哈希回归，见 T-CX-02）；v1 apply dry-run/approve 输出仍为 R-003a 文案（"审批验证通过（R-003a）"、不含 R-003b 写入清单）；v1 apply 始终零写入（F6 不变、DB 字节不变、无 item/audit/idempotency）；篡改 v1 → exit 4 零写入；旧 `plan`/`apply` 退出码不变（`app/common.go:9-15`）；**v0.2 注记（合同 [4]）**：无 `--collect` 的 v1 路径不变——仍要求 `archive_root` 非空（空→exit 4），输出/退出码/黄金哈希逐字节回归（见 T-CX-25）；v1 提案不含 `collection_claim`，不写审计/evidence |
| **T-C23** 迁移 002 结构与约束（见任务卡 §6.2）：001→002 成功、checksum 记录、重复迁移不重复；FK/CHECK/UNIQUE/append-only 触发器全生效；失败注入回滚/恢复演练通过 | **BLOCKED**（002 未入 `internal/storage/migrations/`，未授权）。可复用：`migrate_test.go:19-240 TestMigrationLifecycle`（版本/checksum/表/触发器/索引计数/重复不重复/篡改 checksum）、`:241-278 TestMigrateConcurrentAppliesOnce`、`:343-467 TestMigrationCommitFailureOutcome`、`migrate_backup_test.go:30-77 fixtureMigrationsWith002/openV1FixtureWithData/assertV1DataUnchanged`、`:81-527 TestB1/B2/B4/MigrateWithBackup*`、`open_backup_test.go`、`backup_restore_test.go:156 TestBackupCreatesVerifiedSnapshot`、`:682 TestRestoreVerifiedCopy`、`:978 TestA6RepeatedOperationsStable`、`schema_test.go:36 TestFKBehavior`、`:196 TestCheckConstraints`、`:332 TestAppendOnlyTriggers`、`:682 TestUniqueConstraints` | `TestMigration002ApplyFrom001AndChecksum`、`TestMigration002SchemaConstraints`（含 FK/CHECK/UNIQUE/append-only 子测试）、`TestMigration002BackupRestoreAndFaultInjection`、`TestMigration002CommitOutcomeUnknownFailClosed` | F3（`fstest.MapFS` 001+002 内存 fixture 或授权后 embedded 002；`t.TempDir()` 合成库；**禁止真实库**）；不需要真实专辑/ffprobe；故障注入用 `migrationCommitHook`/`migrationRollbackHook`（`migrate.go:259-262`，不并行） | 详见 §5：`schema_migrations` 新增 (2, `collection_claim_decisions`, sha256(002 文件), applied_at RFC3339)；重复 `Migrate`/重开不再应用（行数仍 2、applied_at 不变）；表 13、索引 14（含 `ix_collection_claim_decisions_release`/`ix_collection_claim_decisions_decided`）、触发器 19（含 `trg_collection_claim_decisions_no_update`/`_no_delete` 与一致性触发器 `trg_collection_claim_decisions_item_consistency`）；FK RESTRICT、全部 CHECK/UNIQUE、append-only UPDATE/DELETE abort 全通过、一致性触发器直插错配全部 ABORT（T-CX-19）、`evidence_json` 的 `json_valid/json_type='object'` CHECK 生效（T-CX-22）；既有 001 表结构与数据不变；失败注入回滚保持 001；`ErrMigrationOutcomeUnknown` fail-closed；备份+恢复+重跑演练通过（§5） |
| **T-C24** 源文件/归档目录副作用断言：原始文件 SHA-256 不变、归档根无新增/移动、目录库仅预期新增行（item/audit/idempotency/必要目录行） | **BLOCKED**（claim 写入路径未实现）。可复用：`app_test.go:90-126 snapshotDir/equalSnapshots`（目录树含内容哈希）、`:422-432`（approve 后归档根不变）、`:753-773`（DB 字节不变+目录清单无 WAL 残留）、`localfs/scan_integration_test.go:39-56`（文件哈希+mtime 快照）、`:153+ TestScanAlbumReadOnlyLeavesSourceUntouched` | `TestClaimSourceAndArchiveZeroSideEffectsAndExactDBRowDelta` | F1+F2+F6；可选 F7 真实专辑（同一用例在设 env 时再跑一次，验证原始专辑文件 SHA-256 与 mtime 不变）；不需要真实 ffprobe | 批准前后：源专辑目录全文件 SHA-256 快照一致、文件清单/相对路径一致（无新增/删除/重命名/移动）、mtime 可选断言不变；归档根目录树快照不变（claim 不复制不建目录）；DB 逐表 delta **严格等于**：`collection_items` +1、`collection_claim_decisions` +1、`idempotency_keys` +1、必要时 `artists`/`releases`/`release_artists` 按规则新增；其余表（`artist_aliases`/`source_metadata`/`display_preferences`/`display_preference_history`/`external_identities`/`identity_decisions`/`schema_migrations`）delta=0；无临时文件/`-wal`/`-shm` 残留；`integrity_check=ok`；**v0.2 注记（合同 [4]）**：claim 不复制文件；`archive_root` 为空时跳过归档根/目标冲突检查（不要求归档根存在、不创建），摘要明示「未提供归档根：跳过归档目标冲突检查（仅登记收藏账本，不复制文件）」；提供 `archive_root` 时按 T-CX-25 检查；源文件 SHA-256 始终校验 |
| **T-C25** 可选 acquisition 字段：提供时写入对应列；未提供时 NULL；`--acquired-on` 非法格式退出 2、零写入 | **BLOCKED**（无三个可选参数与列写入实际行为；schema 列已存在于 001 `collection_items`）。可复用：`internal/storage/migrations/001_initial.sql:92-106`（列定义仅 `acquisition_channel/acquired_on/notes`，无 CHECK 日期约束）、`app_test.go:887-940`（flag 用法错误 exit 2）、`plan.go:49-77`（flag 定义） | `TestClaimOptionalAcquisitionFieldsAndInvalidAcquiredOn` | F1+F2+F6；不需要真实专辑 | 未提供三参数 → `plan` 摘要显示"未填写"，批准后三列均 `IS NULL`（不是空串）；提供 `--acquisition-channel bandcamp --acquired-on 2026-12-20 --notes "Bandcamp FLAC"` → 列值逐字相等、`version=1`、其他可选列仍 NULL（`price_cents`/`currency`/`condition`/`shelf_location`）；`--acquired-on` 非法：`2026-2-3`、`2026-13-01`、`2026-02-30`、`2026-12-20T00:00:00Z`、` 2026-12-20`、空串、含全角数字 → `plan` exit 2、stderr 明确合法格式 `YYYY-MM-DD`、F6 零写入、`--out` 不落地；边界合法日期 `2024-02-29` 接受；`--acquired-on` 缺 `--collect`（R-003a）应 exit 2（用法错）且零写入；参数只影响 claim 提案，不改 001 schema |
| **T-C26** 同 Release physical 与 digital 计数独立：physical k 与 digital k 分别计数；`--another-copy` 只针对同 kind；不同 kind 不误触发/不误判相同 | **BLOCKED**。可复用：`schema_test.go:779 TestCollectionStatsFixture`（按 kind 计数）、`app_test.go:142-198`（多轮 approve/零写入断言模式）、T-C02/T-C08 组合 | `TestClaimPhysicalDigitalCountersIndependentAndAnotherCopyScopeKind` | F1+F2+F6；不需要真实专辑 | 同一 Release：先 physical k=0 批准（physical=1, digital=0）；再 `plan --collect digital`（未加 `--another-copy`）→ 成功（不因 physical=1 触发 exit 2），`existing_count_at_plan=0`、`intent=initial`；再 digital 加 `--another-copy`（digital k=1）→ 成功生成第 2 份 digital 提案（`existing_count_at_plan=1`/ordinal=2），批准后 digital=2、physical 仍 1；再 physical k=1 不加 `--another-copy` → exit 2（提示 physical 已有 1 件，与 digital 无关）；每 kind 的 `--another-copy` 仅比较同 `release_id+kind`；`COUNT(DISTINCT release_id)=1`；两 kind 的 `idempotency_keys` 键互不冲突；审计 `claim_kind` 与 `claim_ordinal` 按 kind 独立（physical ordinal 序列 1..，digital 1..） |

**覆盖核对**：T-C01、T-C02、T-C03、T-C04、T-C05、T-C06、T-C07、T-C08、T-C09、T-C10、T-C11、T-C12、T-C13、T-C14、T-C15、T-C16、T-C17、T-C18、T-C19、T-C20、T-C21、T-C22、T-C23、T-C24、T-C25、T-C26 —— **26/26 全部覆盖，编号与顺序保持任务卡 §7 原样**。

---

## 2. 缺失用例与补齐建议（任务卡 v0.2/v0.3 新增 T-C27–T-C31 + 28 项 T-CX）

### 2.0 任务卡 §7.1 T-C27–T-C31 ↔ 本文件 T-CX 编号映射（v0.3 Leader 同步）

任务卡 v0.2/v0.3（PR #21，已合并入 `main` `577995a`）§7.1 共 T-C27–T-C31；本文件不重复造行：T-C27–T-C30 由既有 T-CX 承载，仅 T-C31 新增 T-CX-28；评审与实现时按此对照引用：

| 任务卡编号 | 合同要点 | 本文件承载用例 | 备注 |
| --- | --- | --- | --- |
| T-C27 | 审计一致性（§5.1）+ **不可变边界**：存储层同事务回读校验 + 002 一致性触发器 + `collection_items.release_id/kind` 创建后不可变 | **T-CX-19**（SQL 直插负向/触发器/不可变断言）+ **T-CX-20**（应用层注入错配整事务回滚 + 不可变边界 ⑤⑥） | v0.3：R-003b 无 `UPDATE collection_items`、既有 item 字段不变、不加 DDL 触发器 |
| T-C28 | 未知提交结果**严格判定**（§5.2，拟议）：连接销毁 + 新连接只读复核 + fail-closed 三分 + 8 类矛盾 + 重试/跨重启 | **T-CX-21**（扩充判定矩阵；另见 T-C16 / T-CX-09） | v0.3：任何查询错误/超时/BUSY/连接失败→unknown；仅完整目标态=成功、仅完整前态=未提交；矛盾不修复 |
| T-C29 | `evidence_json` evidence/v1 合同与路径脱敏（§5.3） | **T-CX-22**（最小键/层级/合法 JSON/负向）+ **T-CX-23**（路径脱敏负向矩阵）+ **T-CX-27**（`decided_by`/UTC RFC3339） | 与 T-CX-04 断言互为正反 |
| T-C30 | 收藏与归档解耦 + R-003a v1 兼容（§5.5） | **T-CX-24**（plan 侧可选 `--archive-root`）+ **T-CX-25**（apply 侧条件校验 + v1 逐字节回归；T-CX-08 为规则总述） | `archive_root` 空时固定摘要文案见 T-CX-25 |
| T-C31 | `new_pending` 事务顺序与回滚（§5.6，v0.3 新增） | **T-CX-28**（新增；另见 T-CX-15/T-CX-20） | 同一写事务建 Artist→pending Release→`release_artists`→计数==0→item→回读→audit→idem；失败零半条；重放/跨重启不重复建 |

> 编号格式 `T-CX-nn`，均为建议新增（不替代/不改动 T-C 原编号）；"现状缺口"说明为何任务卡未覆盖或覆盖不足。落地时优先放入 `internal/storage/claim_test.go` / `internal/app/claim_test.go` / `internal/core/claim_test.go`，迁移类放 `internal/storage/migrate_002_test.go`。**v0.2**：新增 T-CX-19～T-CX-27 共 9 项对齐 5 项整改合同（[1] 审计一致性、[2] 未知提交结果、[3] evidence_json、[4] 收藏与归档解耦、[5] 退出码与时间）；总计 27 项。

| 新编号 | 用例名称（建议测试名） | 理由 / 现状缺口 | 断言要点与 fixture |
| --- | --- | --- | --- |
| **T-CX-01** | CLI 用法/`--help`/参数互斥矩阵 `TestClaimCLIUsageAndHelpMatrix` | 任务卡只列业务路径，未冻结 help/非法值/互斥组合；R-003a 已有 `-h` exit 0、`--confirm-hash` 单独 exit 2 的行为（`app_test.go:927-939`），新参数必须同样严格；v0.2 合同 [4]/[5] 已定部分语义 | `plan -h`/`apply -h` exit 0；`--collect` 非 `physical\|digital`（空/`vinyl`/大写）exit 2 零写入；`--new-release` + `--choose-release` 互斥 exit 2；`--another-copy` 与 k=0 组合 exit 2（T-C10）；**合同 [5] 已定**：`--mismatch-reason` 未与 `--confirm-year-mismatch` 同用（单独给 reason、或年份一致时给 reason）、`--confirm-year-mismatch` 无 `--choose-release`（或年份一致）→ 均 exit 2 零写入（见 T-CX-26）；**合同 [4] 已定**：`--collect` 可省略 `--archive-root`（合法）；未知 flag/多余位置参数 exit 2；`--json` + `--collect` 输出可解析 JSON 且含 claim 字段；不落地 `--out`、不写 DB（F6 不变）；不需真实专辑/ffprobe |
| **T-CX-02** | `proposal/v2` 结构与 v1 黄金哈希回归 `TestClaimProposalV2ShapeAndV1GoldenHash` | T-C22 只要求 v1 行为不变，但缺少"v1 哈希金值"固定：追加 `collection_claim` 字段/改结构体顺序/改变 `omitempty` 极易破坏旧提案哈希兼容（任务卡 §3 最后一条明确要求测试固定） | 固定一份 v1 提案 JSON（含 golden `request_hash`/`proposal_id`）→ 重算必须完全一致；v1 JSON 序列化不含 `collection_claim`；v2 仅含全部 `collection_claim` 字段、`schema_version="proposal/v2"`；claim 内字段任意改动均改变 hash；`VerifyProposalHash` 接受 v1/v2、拒绝其他 schema；空 claim 对象/`null` 的拒绝或规范化规则固定；F1 仿真，不需真实专辑 |
| **T-CX-03** | `claim_id` 格式/唯一性与幂等键方案锁定 `TestClaimClaimIDFormatUniquenessAndKeyScheme` | v0.1 时任务卡 §3 留二选一（`claim_id` 推荐 vs `proposal_id`）；**v0.2 D2 已定 `claim_id`**，测试需把该选择钉死；§2.1 只规定短形式展示，未测随机格式/重复 plan 唯一性 | `claim_id` 匹配 `^clm_[0-9a-f]{16}$`；连续 N（如 20）次 `plan --collect` 生成两两不同 `claim_id`/`request_hash`/`proposal_id`；**D2 已定**：`idempotency_keys.scope=='r003b.claim'` 且 `key==claim_id`；`proposal_id` 保留 UNIQUE（审计表行级唯一约束仍强制）；同 `claim_id` 不同 `scope` 不冲突（storage 层验证隔离）；不同 Release/kind 键不串；不需真实专辑 |
| **T-CX-04** | 审计 `evidence_json`（evidence/v1）最小必填键/层级映射/合法 JSON/时间 `TestClaimAuditEvidenceJSONSchemaAndTimestamps` | 任务卡只要求"证据 JSON、claim 信息、年份覆盖理由、提案/批准摘要"（§5 步骤 5），未定义可断言的最小键集/编码；v0.2 合同 [3] 已定 evidence/v1 最小必填顶层键、层级映射、storage 校验 + SQL CHECK 兜底、路径脱敏；合同 [5] 已定 `decided_by`/UTC RFC3339 | **合同 [3] 断言**：每行 `collection_claim_decisions` 必填列非空；`evidence_json` 为合法 UTF-8 JSON 对象，`schema=="evidence/v1"`；最小必填顶层键恰好 10 个（缺键/未知键拒绝）：`schema`、`claim{claim_id,kind,intent,existing_count,claim_ordinal,release_resolution}`、`proposal{proposal_id,request_hash}`、`selection_mode ∈ {auto_matched,human_selected_confirmed,human_selected_pending,new_local}`、`edition_evidence_level`、`local_tags{title,artist,album,date,track}`、`release_snapshot{id,title,release_year,status,label,catalog_number,barcode,country,format,credited_names}`（可空目录字段以 JSON null 保留键）、`ignored_candidates`（无则 `[]` 非 null）、`year_mismatch{overridden,local_year,release_year,reason}`、`source{album_basename,files:[{file_name,sha256}]}`；**层级映射**：existing_confirmed 自动本地证据匹配→`local_evidence_consistent`（selection_mode=`auto_matched`）；`--choose-release` 选 confirmed→`human_selected_candidate`（`human_selected_confirmed`）；existing_pending→`human_selected_pending`；new_pending→`new_local_pending`（`new_local`）；storage 结构体校验先行（拒绝缺键/未知键/非法枚举/超长、零写入）；SQL CHECK `(json_valid(evidence_json) AND json_type(evidence_json)='object')` 兜底（直连 SQL 插非法 JSON/非对象 → CHECK 失败）；路径脱敏：禁止绝对路径/`/home` 目录/完整专辑路径/归档根，只存 `album_basename` 与 `file_name`（不含 `/` 或 `..`）；**合同 [5]**：`decided_by=="owner-cli"` 固定字面量（不记 OS 用户）、`decided_at`/`created_at` = UTC RFC3339 秒精度（`2006-01-02T15:04:05Z`）；审计内容在 `--json`/摘要中可核对；负向矩阵详见 **T-CX-22**、**T-CX-23**、**T-CX-27**；F1+F2+F6 |
| **T-CX-05** | 迁移 002 checksum 不匹配 / 名称不符 / schema 过新 `TestMigration002ChecksumMismatchAndSchemaTooNew` | T-C23 提到"checksum 记录、重复迁移不重复"但未明确篡改/升级失败路径；任务卡要求基于真实 checksum 校验 | 复用 `migrate_test.go:101-180`：001→002 后篡改 `schema_migrations` 002 的 checksum（或 name）→ `Open`/`Migrate` 返回 `ErrMigrationChecksumMismatch`，库/DDL 不变；DB 版本 3 而 embedded 最大 2 → `ErrSchemaTooNew` 且不执行任何 DDL；篡改后 `OpenWithBackup`/`MigrateWithBackup` 在创建备份前就失败（复用 `migrate_backup_test.go:498-527` 语义）；F3 |
| **T-CX-06** | `OpenWithBackup` 在 001→002 下的默认备份目录行为 `TestOpenWithBackupPending002BacksUpV1` | T-C23 用显式 `backupPath` 演练，未覆盖生产入口 `OpenWithBackup`（默认 `<db dir>/backups`）在 002 上的 fail-closed 与命名/重试 | 复用 `open_backup_test.go`：001 合成库 + 002 pending + `backups/` 存在 → 生成 `musiclib-v1-<UTC>.db` 验证备份后应用 002，迁移后 `schema_migrations`=2；`backups/` 缺失/非目录 → fail closed 不迁移且库保持 001；同秒重名重试下一 UTC 秒、最多 3 次；备份清理残留 fail closed；无 pending 时 no-op 不创建备份；`t.TempDir()` 合成库 |
| **T-CX-07** | 002 落地后既有测试基线适配清单校验 `TestMigration002ExistingTestBaseline`（作为实现 PR 的检查项，不新增生产行为） | **高风险遗漏**：002 加入 embedded migrations 后，现有断言 v1 的测试会失败（12 表/16 触发器/12 索引、`SchemaVersion==1`、`SchemaVersionRange{1,1}`、`musiclib-v1-` 名、`schema_migrations` 行数 1）。任务卡未列出这些必改点 | 逐项核验并在实现 PR 中同步：`helpers_test.go:31-45` `expectedTables`（+`collection_claim_decisions`=13）；`migrate_test.go:30-37` 触发器 16→19（+2 append-only +1 一致性）、索引 12→14；`migrate_test.go:22,62-64,73-98,266-270,335` 版本/行数（003? 注意 002 使全新库 v2）；`backup_restore_test.go:132,173,699,706,721,751,769,813,849,881,1053,1074`；`open_backup_test.go:98,115,119`；`migrate_backup_test.go:130-173,259-263,366-370`（这些用 001-only `fstest.MapFS` 的可保留 v1，用 embedded `Open` 的需改 v2）；`schema_test.go` 相关 fixture；`TestMigrationLifecycle` 子测试标题/断言；建议把"v1-only 迁移 fixture"与"嵌入式全量迁移"测试彻底分开，避免混淆 |
| **T-CX-08** | claim 提案与 `--archive-root`/源文件校验的关系【**已定规则 + 测试**】 `TestClaimArchiveRootAndSourceVerificationPolicy` | 任务卡 §2.1 写 `plan --collect` 可省略 `--archive-root`，但现有 `apply.go:192-214` 对空 `archive_root` 或归档目标冲突直接 exit 4；v0.1 为"待 Owner 决议"，**v0.2 合同 [4] 已定规则**（不再待决） | **已定规则（合同 [4]）**：① `plan --collect` 可省略 `--archive-root`（省略不计算归档预览/冲突；提供则按现有 `ListArchiveEntries` 预览；缺失根警告不创建、不影响 plan 成功）；② `apply(claim)` 始终校验源 SHA-256 + 提案完整性/状态/确认哈希 + `ValidateRelativeTarget`；仅当 `archive_root` 非空时检查归档根存在/可读与目标冲突（缺失/冲突→exit 4 沿用现有文案）；`archive_root` 为空则跳过并在摘要明示固定文案「未提供归档根：跳过归档目标冲突检查（仅登记收藏账本，不复制文件）」；③ R-003a v1 兼容：无 `--collect` 的 v1 路径不变（仍要求 `archive_root` 非空，空→4；输出/退出码/黄金哈希逐字节回归）；细化用例见 **T-CX-24**（plan 侧）与 **T-CX-25**（apply 侧 + v1 回归）；F1+F2+F6 |
| **T-CX-09** | CLI 层未知提交结果退出码/文案与"不自动重试" `TestClaimCLIOutcomeUnknownExit5` | T-C16 覆盖 storage/事务语义；合同 [2]（拟议，main 未实现）要求 CLI exit 5 + 固定文案、不自动重试、同提案重试安全；v0.2 补充分类/跨重启/不自动重试断言 | 注入不可判定提交结果（storage 测试 hook，公开行为不变）→ app 返回 exit 5；stderr 含「提交结果未知，请勿更换提案重试；可用同一提案重试或核对备份」；**不自动重试、不生成新 `claim_id`**（断言只发起一次写入尝试、不内部重试、不自动新建提案）；**三类故障分类**分别断言 CLI 行为：落盘成功→exit 0（视为成功，不重复写）、确认未提交→明确失败错误（可重试，非 exit 5）、不可判定→exit 5；**跨重启**：关闭 DB 重开后同提案同 hash 重试：已提交→exit 0 输出 Replayed 原 ID；未提交→exit 0 首次写入；最终恒 1 item/1 audit/1 idem；F1+F2+F4；详见 T-CX-21 |
| **T-CX-10** | 跨重启重放与"重放优先于目录复核" `TestClaimReplayAfterRestartAndCatalogDrift` | T-C03 可只在同进程重放；T-C17 要求新请求目录变化拒绝。两者边界（已成功提案在目录漂移/重启后重放仍成功、不重复复核失败）未单列；幂等键落盘后跨进程需验证 | 首次批准后关闭 DB 并重新 `storage.Open`；修改目录库中 Release 标题/状态（模拟漂移）或再插入同 kind item；再次 apply 原提案 → exit 0、输出 Replayed、返回**原** ID，表计数不变、审计不新增；对比新提案（新 claim_id）在同样漂移下 exit 4 零写入；F1+F2+F6 |
| **T-CX-11** | 不同 Release / 不同 kind 并发批准互不阻塞 `TestClaimConcurrentDifferentReleasesBothSucceed` | T-C13 只覆盖同 Release k=0 竞争；SQLite 写事务串行化下还需保证无关提案不会误报冲突/死锁，且并发写各自幂等键唯一 | 两个不同 Release（或同 Release physical + digital 不同 kind）各生成 claim 提案，goroutine barrier 同时 apply；两者均 exit 0/成功；各自 item=1、audit=1、idem=1；无 `SQLITE_BUSY` 泄漏/无一方被误判过期；`-race`、`-count=100`；F1+F2+F6 |
| **T-CX-12** | 可选字段边界与文本清洗 `TestClaimOptionalFieldBoundariesAndSanitization` | T-C25 只覆盖基础合法/非法；`notes`/`acquisition_channel` 可能含换行/控制字符/引号/超长，影响单行摘要（`CleanText`）与审计原值；`--acquired-on` 边界（闰年、空白、全角）未细测 | 空串与仅空白 → NULL（不写 `''`）；`acquisition_channel` 前后空白处理规则固定；`notes` 含 `\n`/`\t`/ESC/`'`/`$()`：摘要经 `CleanText`（`app/summary.go:11-23`）变单行、下一命令/引用用 `ShellQuote`（`app/summary.go:29-46`）；**审计 `notes` 与证据中的原文保持原值**（或按批准脱敏规则，测试固定）；`--acquired-on` 闰年 `2024-02-29` 接受、`2023-02-29` 拒绝、空白/时间后缀/全角数字拒绝 exit 2；不改 DB/源目录；F1+F2+F6 |
| **T-CX-13** | 特殊字符路径在 claim 流程的 Shell 引用与 `--out` 安全 `TestClaimSpecialPathShellQuoteAndOutSafety` | 任务卡 §2.2 要求摘要/下一命令 Shell 引用安全；T-C25 未覆盖；R-003a 已有特殊字符路径测试（`app_test.go:942-1063`、`shellquote_test.go:9-45`），R-003b 新文案/新参数必须继承 | claim 提案路径/专辑目录含空格、中文、单引号、`$`、`()`、`&`、换行时：plan 输出的下一命令（含 `--confirm-hash`）整体可被 `/bin/sh -c` 正确回放；dry-run/缺 hash 提示同样引用；`--out` 不得指向 DB/`-wal`/`-shm`/源专辑目录（symlink 解析后），不得覆盖已有文件；特殊路径下 plan/apply exit 0/3 与零写入断言同 R-003a；F1+F2 |
| **T-CX-14** | pending Release 统计"单列待确认版次" `TestClaimPendingReleaseStatsSeparated` | 任务卡 §1.8 与 PRODUCT §3.2 要求发行版本数可含 pending 但必须单列"待确认版次"，不得计入已确认；T-C18 只查关联/状态，未覆盖统计口径输出/查询 | 构造：2 confirmed releases + 1 pending release 被 claim 关联；断言存储查询结果：已确认版次数=2、待确认版次数=1、发行版本总数=3（或产品最终口径）；若 CLI/摘要展示统计，断言文案明确区分"待确认版次"且不把 pending 计入已确认；`COUNT(DISTINCT release_id)` 包含 pending；不同 kind 同 release 去重仍 1；`schema_test.go:779` 可扩展 fixture；F2 |
| **T-CX-15** | `plan --collect` 只读目录库零副作用 `TestClaimPlanCollectCatalogReadOnly` | T-C24 覆盖 approve 后副作用；任务卡 §2.2/§5 要求 plan/dry-run 零写入，现有 R-003a 已有 DB 字节/目录清单断言（`app_test.go:538-544,764-773`、`readonly_test.go`），claim plan 需沿用并覆盖 `--db` 边界 | `plan --collect` 前后 DB 文件字节完全一致、目录无新增 `-wal/-shm`；缺失 `--db` 路径不创建（exit 5，沿用 `app_test.go:360-367`）；DB 带 `-wal`/`-shm` 伴生文件时 `OpenReadOnly` 拒绝（exit 5）且不改文件；`--db` 为 symlink 时按真实路径检查伴生文件；F1+F2 |
| **T-CX-16** | 003 前向补偿迁移演练边界 `TestMigration003CompensatingDropDrill` | 任务卡 §6.3 允许 Owner 批准后追加 003 删除新表/触发器作为撤销路径；T-C23 只覆盖 002；需提前设计演练边界且**不得现在编写/放入 migrations** | 仅当 Owner 批准 DDL 后：用 `fstest.MapFS` 合成 002+003（或 embedded 003）演练：002 库上有 claim 数据 → 迁移前备份 v2 → 应用 003（DROP 触发器/索引/表，按安全顺序）→ `schema_migrations` 版本 3、新表/索引/触发器消失、001 表与数据完整、`integrity_check=ok`；003 失败注入回滚保持 002；恢复路径对比（恢复 v1 备份会丢失 002 后写入——文档化）；003 合成 SQL 不属于本任务，禁止落盘到 `internal/storage/migrations/`；F3；**v0.2 决策记录**：003 前向补偿迁移仅为未来需单独审批的选项，不承诺无损撤销（恢复 v1 备份会丢失 002 之后写入；003 需独立 DDL 提案 + 复审 + 演练） |
| **T-CX-17** | 审计/业务行 FK RESTRICT 与删除保护端到端 `TestClaimAuditAndItemDeleteProtection` | T-C23 结构测试可覆盖单表约束，但 claim 端到端写入后"删 item/release/audit"的保护、`foreign_key_check` 在真实写入路径后仍干净需单列 | 成功 claim 后：`DELETE FROM collection_claim_decisions`/`UPDATE ...` 被触发器 abort（消息含 `collection_claim_decisions is append-only`）；删除被审计引用的 `collection_items` 行被 FK RESTRICT 拒绝；删除被引用 `releases` 行被 `collection_items`/审计 FK RESTRICT 拒绝；删除 `artists`/`release_artists` 行为按 001 RESTRICT/CASCADE 规则且不破坏审计；`PRAGMA foreign_key_check` 空、`integrity_check=ok`；F1+F2+F6 |
| **T-CX-18** | 事务外快速失败与运行环境错误路径 `TestClaimApplyFailurePathsZeroWrite` | 任务卡列出退出码但未单列环境/IO/旧库缺表等失败路径：在仅 001 库上对 claim 提案 apply（未迁移 002）应 fail closed 而非写半条；只读 DB/锁 busy、提案文件不存在/损坏/权限错误也需明确退出码零写入 | 仅 001 库（无 `collection_claim_decisions`）apply claim 提案 → exit 5（或约定 4/5，测试冻结）stderr 含数据库需迁移/环境错误，F6 零写入；DB 文件只读/目录不可写 → exit 5 零写入；提案文件缺失/JSON 损坏/权限拒绝 → exit 4（沿用 `apply.go:133-150`）；`--db` 缺失/WAL 伴生 → exit 5 零写入；错误输出不得误报成功/不得留 `-wal/-shm` 残余（异常关闭后由测试清理）；F1+F2+F6 |
| **T-CX-19** | 审计一致性 DB 兜底触发器与 SQL 直插负向 `TestMigration002ClaimDecisionItemConsistencyTrigger` | 合同 [1]：002 新增 1 个 BEFORE INSERT 触发器 `trg_collection_claim_decisions_item_consistency`（WHEN NOT EXISTS (SELECT 1 FROM collection_items ci WHERE ci.id=NEW.collection_item_id AND ci.release_id=NEW.release_id AND ci.kind=NEW.claim_kind) → RAISE(ABORT)）；001 不改；触发器总数 16→19、索引 14、表 13；需验证纯 SQL 写入路径也受兜底 | F3（002 合成库）+ F6；用 `openFixtureDB`/`openRawFixtureDB`（`helpers_test.go:48-69`）；SQL 直插四情形：① `release_id` 不匹配（item 归 R1，audit 写 R2）→ ABORT、0 行；② `kind` 不匹配（item `physical`，audit `digital`）→ ABORT、0 行；③ `collection_item_id` 不存在 → ABORT（或 FK 拒绝；断言插入失败且 0 行，并用 `sqlite_master.sql`/合法行证明触发器存在与定义）；④ 匹配（item 与 audit 的 `release_id`/`kind` 一致）→ 插入成功 1 行；触发器计数 = **19** 且名称存在；001 原 16 触发器/12 索引/12 表与 checksum 不变；**v0.3 不可变边界（T-C27）**：`collection_items.id`/`release_id`/`kind`/`created_at` 创建后不可变——claim 写入前后既有 item 行字段逐列不变（含 `release_id`/`kind`/`updated_at`）；实现代码审计/grep 确认写入路径无 `UPDATE collection_items`；未来如需改 release_id/kind 须另设历史审计一致性维护机制（不直接 UPDATE，本轮不加 DDL 触发器）；不需要真实专辑 |
| **T-CX-20** | 应用层审计错配注入整事务回滚零写入 `TestClaimAuditConsistencyMismatchRollsBackWholeTransaction` | 合同 [1]：仅 DB 触发器不够，存储层必须同事务校验——先插 `collection_items`，再插 `collection_claim_decisions`，使用同一 `release_id`/`claim_kind`/item id 变量；插审计前回读 `SELECT release_id, kind FROM collection_items WHERE id=?` 必须与 claim 一致，否则错误并回滚（零写入） | F1+F2+F6+F4（`DBTX` 包装 / 测试 hook 注入错配）；断言：① SQL 语句顺序为先 item 后 audit，且两处绑定的 `release_id`/`claim_kind`/item id 变量一致（`DBTX` 包装记录）；② 注入错配（写入 audit 的 `release_id` 或 `claim_kind` 与 item 不一致，或回读值与 claim 不一致）→ 返回错误并整事务回滚：`collection_items`=0、`collection_claim_decisions`=0、`idempotency_keys`=0、新建目录行（`artists`/`releases`/`release_artists`）皆=0、既有数据不变；`integrity_check=ok`、`foreign_key_check` 空；③ 若绕过回读，DB 触发器仍 ABORT、零写入；④ 清注入后同提案重试成功 1 item/1 audit/1 idem；**v0.3 不可变边界（T-C27）**：⑤ 整条 claim 写入路径（含重放场景）对 `collection_items` 只执行 INSERT、无 `UPDATE collection_items` 语句（`DBTX` 记录 SQL 断言）；既有 item 行的 id/release_id/kind/created_at/updated_at 与写入前快照逐字段相等；⑥ 未来变更边界仅文档化（本轮不写 DDL）；不需真实专辑 |
| **T-CX-21** | 未知提交结果 storage 三类故障注入 + 跨重启重试 `TestClaimIdempotencyCommitFailureAndCrossRestartRetry` | 合同 [2]（拟议，main 无 `ErrIdempotencyOutcomeUnknown`、无 `idempotencyCommitHook`）：`RunIdempotent` COMMIT 失败需按 `migrate.go resolveCommitOutcome` 语义复核——销毁连接（不复用可疑连接）→ 受限 ctx（5s、`context.WithoutCancel`）在池上新连接重读幂等键与业务行 → 三分 | F1+F2+F6+F4（未导出包级 `idempotencyCommitHook`，仿 `migrationCommitHook`/`migrationRollbackHook`；生产 nil、测试串行、不 `t.Parallel`、`t.Cleanup` 复位）；三类故障注入：**a 落盘成功**（hook 内先真 COMMIT 再返回错误）→ 目标态一致（key 行存在且 hash 相同 + 业务行 item/audit 存在）→ 返回存储成功结果、回调仅执行 1 次；**b 未落盘**（hook 仅返回错误）→ 前态一致（无 key、item 数未变）→ 返回包装 commit error 的明确失败（未提交，可重试），DB 0/0/0；**c 不可判定/矛盾**（复核查询失败，或仅有 key 无业务行、key 存在但 hash 不同）→ `errors.Is(err, storage.ErrIdempotencyOutcomeUnknown)`，不自动重试；断言旧连接被丢弃（复核走池上新连接）；**跨重启**：`db.Close()` 后重新 `storage.Open`，同提案同 hash 重试：已提交→`Replayed=true` 原 ID；未提交→正常写一次；最终恒 1 item/1 audit/1 idem；`integrity_check=ok`、无 `-wal/-shm` 残留；**v0.3 严格判定矩阵（T-C28）**：COMMIT 报错立即销毁可疑连接（不回池/不复用）；**不**采信可疑连接上 ROLLBACK 结果作为状态证据；复核仅走新连接**只读 SELECT**（5s `context.WithoutCancel`）；① **任何**复核查询错误/超时/`SQLITE_BUSY`/`SQLITE_LOCKED`/连接失败/扫描或 JSON 解析错误 → 一律 `ErrIdempotencyOutcomeUnknown`（不得判未提交或已提交）；② **完整目标态**（仅当全部查询成功且全部满足）：幂等行存在且 `request_hash` 同提案、`response_json`/`entity_id` 可解析出 item id、`collection_items` 该 item 存在且 `release_id`/`kind` 与 claim 一致、`collection_claim_decisions` 恰 1 行且 `collection_item_id`/`claim_id`/`proposal_id`/`request_hash`/`release_id`/`claim_kind` 一致 → 成功返回（不再次写、回调仅 1 次）；③ **完整前态**（仅当全部查询成功且全部满足）：无 `(scope,key)` 幂等行、无匹配 `claim_id`/`proposal_id` 的 audit 行、无计划 item 行、`new_pending` 无本次新建 Artist/pending Release/`release_artists` 行、无矛盾 → 包装 commit error（明确未提交，可重试）；④ **矛盾矩阵（任一项成立 → unknown，不修复不删行）**：幂等行存在但 `request_hash` 不同；幂等行缺 item 或缺 audit；有 audit 无 item；有 item 无 audit；多于 1 个相关幂等行/审计行；item 的 release_id/kind 与 claim 或 audit 不一致；`new_pending` 半套目录行；行内容与提案快照不符；复核查询错误/超时/BUSY/连接失败；⑤ 每类后同提案同 hash 重试 + 关闭重开 DB 跨重启重试：已提交→`Replayed=true` 原 ID 不新增；未提交→正常写一次；unknown 经核对未提交后重试→1/1/1；最终恒 1 item/1 audit/1 idem、无重复审计 |
| **T-CX-22** | `evidence_json`（evidence/v1）最小必填键/层级映射/合法 JSON 校验 `TestClaimAuditEvidenceV1ShapeAndValidation` | 合同 [3]：v0.1 只零散检查 evidence 标注，未冻结可断言最小键集/枚举/合法 JSON 兜底；现 002 仅 `length(trim(evidence_json))>0`，缺 `json_valid`/`json_type='object'` CHECK | F1+F2+F6；断言：① 顶层最小必填键 10 个齐全且无未知键：`schema`（`"evidence/v1"`）、`claim{claim_id,kind,intent,existing_count,claim_ordinal,release_resolution}`、`proposal{proposal_id,request_hash}`、`selection_mode`（`auto_matched\|human_selected_confirmed\|human_selected_pending\|new_local`）、`edition_evidence_level`、`local_tags{title,artist,album,date,track}`、`release_snapshot{id,title,release_year,status,label,catalog_number,barcode,country,format,credited_names}`（可空字段以 JSON null 保留键；`credited_names` 数组，无则 `[]`）、`ignored_candidates`（无则 `[]` 非 null）、`year_mismatch{overridden,local_year,release_year,reason}`、`source{album_basename,files:[{file_name,sha256}]}`；② 层级映射四路径：existing_confirmed 自动本地证据匹配→`local_evidence_consistent`+`auto_matched`；`--choose-release` 选 confirmed→`human_selected_candidate`+`human_selected_confirmed`；existing_pending→`human_selected_pending`；new_pending→`new_local_pending`+`new_local`；③ storage 结构体校验先行：缺键/未知键/非法枚举/超长 → 拒绝、零写入；④ SQL 兜底 `CHECK (json_valid(evidence_json) AND json_type(evidence_json)='object')`：直连 SQL 插非法 JSON（如 `{bad`）或非对象（数组/字符串/数字/null）→ CHECK 失败、零行；⑤ `year_mismatch.overridden` 与审计列 `year_mismatch_overridden` 一致；`files[].sha256` 为 64 位小写 hex 且与源文件实测一致 |
| **T-CX-23** | `evidence_json` 路径脱敏与负向矩阵 `TestClaimAuditEvidencePathRedactionAndNegativeMatrix` | 合同 [3]：证据不得泄露绝对路径/`/home` 目录/完整专辑路径/归档根；只存 `album_basename` 与 `file_name`（不含 `/` 或 `..`）；需负向用例证明 storage 校验先拒、SQL CHECK 兜底 | F1+F2+F6；正向：用真实临时路径（含 `/home`/tmp、嵌套目录、特殊字符）跑 claim 后，整段 `evidence_json` 字符串不含绝对路径、`/home` 前缀、完整专辑目录路径、归档根、OS 用户名；`source.album_basename` 为单段名（无 `/`、非 `.`/`..`）；`files[].file_name` 为相对专辑目录文件名（无 `/`、无 `..`、非绝对路径）；负向（storage 校验拒绝、零写入）：`album_basename` 含 `/home/...`；`album_basename` 含 `../`；`file_name` 含 `/` 或 `..`；非法 JSON（`{bad`）；缺键（逐键删除 10 个顶层键各一次）；未知键（顶层加 `extra`、`claim` 内加未知键）；非对象（JSON 数组/字符串/数字/null）；非法枚举（`selection_mode`/`edition_evidence_level`/`claim.kind` 非法值）；超长（超上限字符串，含超长 `mismatch_reason`/`notes`）；SQL 直插上述非法 JSON/非对象 → CHECK 失败、零行 |
| **T-CX-24** | `plan --collect` 可选 `--archive-root` 行为 `TestClaimPlanCollectOptionalArchiveRoot` | 合同 [4]：`plan --collect` 可省略 `--archive-root`（v0.1 未定义省略/缺失根时行为）；需验证省略不算归档预览/冲突、提供则按 `ListArchiveEntries`、缺失根警告不创建且不影响 plan 成功 | F1+F2+F6；断言：① 省略 `--archive-root`：`plan --collect` exit 0；摘要不计算归档预览/冲突（或明确标注省略）；不检查/不创建任何归档根目录；不写 DB（F6 不变）、不落无关文件；② 提供存在的 `--archive-root`：按现有 `ListArchiveEntries`（`internal/adapters/localfs/archive.go:63`）计算归档预览/目标冲突提示，语义同 R-003a；plan 仍零写入；③ 提供缺失/不可读的 `--archive-root`：警告、不创建目录、不影响 plan 成功（exit 0，提案可生成）；④ R-003a v1 不变：无 `--collect` + 缺失 root 仍按现有行为拒绝（`app_test.go:339 TestPlanUsageAndNoSideEffectsOnMissingRoot`，exit 2 零副作用）；不需真实专辑 |
| **T-CX-25** | `apply(claim)` 归档根条件校验与 R-003a v1 逐字节回归 `TestClaimApplyArchiveRootConditionalCheckAndV1Regression` | 合同 [4]：`apply(claim)` 始终校验源 SHA-256 + 提案完整性/状态/确认哈希 + `ValidateRelativeTarget`；仅 `archive_root` 非空时检查归档根存在/可读与目标冲突（缺失/冲突→exit 4 沿用文案）；空则跳过并摘要明示固定文案；v1 路径不变（仍要求 `archive_root` 非空，空→4；输出/退出码/黄金哈希逐字节回归） | F1+F2+F6；断言：① `archive_root` 为空（claim 提案）：跳过归档根存在/冲突检查，apply exit 0 写 1 item/1 audit/1 idem；摘要逐字含「未提供归档根：跳过归档目标冲突检查（仅登记收藏账本，不复制文件）」；归档根不存在/不可读不阻碍；② `archive_root` 空但源文件 SHA-256 被改 → 仍 exit 4 零写入（沿用源文件变化文案）；③ `archive_root` 非空且目录缺失/不可读 → exit 4 零写入（沿用现有文案、不自动创建）；④ `archive_root` 非空且目标冲突（已存在文件/目录、symlink 逃逸）→ exit 4 零写入（复用 `app_test.go:240 TestApplyFilesystemTargetConflictRejectedZeroWrites`、`:850 TestApplySymlinkArchiveRootConflictDetected`）；⑤ `ValidateRelativeTarget` 拒绝 `..`/绝对路径 → exit 4 零写入（`app_test.go:817`）；⑥ 提案被篡改/确认哈希不符 → exit 4 零写入；⑦ **R-003a v1 兼容**：同一 v1 提案 fixture 的 stdout/stderr/exit code/黄金哈希与 v1 基线逐字节一致；v1 无 `archive_root` → 仍 exit 4（复用 `app_test.go:262 TestApplyMissingArchiveRootRejectedNotCreated`）；v1 正常流程仍零写入（`app_test.go:142`/`:383`） |
| **T-CX-26** | 年份不一致退出码矩阵（plan exit 2 / apply exit 4）`TestClaimYearMismatchExitCodeMatrixAndApplyEvidenceConflict` | 合同 [5]：v0.1 T-C21 写"退出 2/4"未唯一；现定 plan 参数缺失/空白/未同用 = exit 2（零写入、不落 `--out`），apply 阶段状态/证据冲突 = exit 4 零写入 | F1+F2+F6；断言：**plan exit 2**（零写入、`--out` 不落地、DB 零变化）三情形：① 年份不一致但缺 `--confirm-year-mismatch`；② 带 `--confirm-year-mismatch` 但缺 `--mismatch-reason` 或仅空白（`""`/纯空白/制表符）；③ `--mismatch-reason` 未与 `--confirm-year-mismatch` 同用（单独给 reason、或年份一致时给两者之一）；**apply exit 4 零写入**：① 提案哈希不符/被篡改（源文件或提案内容）；② 目录状态冲突（release 状态/标题/年份与提案快照不一致，复用 `app_test.go:222`）；③ 年份证据与快照冲突（`local_tags.date` 解析年与 `release_snapshot.release_year` 及 `year_mismatch` 记录不一致）；④ 覆盖标记与证据不一致（审计/提案 `year_mismatch_overridden=1` 但 `evidence_json.year_mismatch.overridden=false` 或缺非空 `reason`；或 override=0 但证据声称覆盖）；⑤ 各失败后 F6 全表快照不变、`integrity_check=ok`；⑥ 提供合法两者参数后全流程成功并审计覆盖与理由（T-C21） |
| **T-CX-27** | `decided_by` 字面量与 UTC RFC3339 秒精度时间 `TestClaimAuditDecidedByAndTimestampsUTC` | 合同 [5]：`decided_by` 首版固定字面量 `"owner-cli"`（不记 OS 用户）；`decided_at`/`created_at` = UTC RFC3339（秒精度）；需防实现回退到 OS 用户名或本地时区/纳秒 | F1+F2+F6；断言：① 在环境变量 `USER`/`LOGNAME`/`HOSTNAME` 改为非默认值下运行，审计行 `decided_by=="owner-cli"`（逐字相等，不含 OS 用户名）；② `decided_at`/`created_at` 匹配 `^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$`（UTC，秒精度，无小数秒、无 `+08:00` 偏移），`time.Parse(time.RFC3339, v)` 成功且 `t.UTC()==t`；③ `idempotency_keys.created_at` 同格式；④ 两列值在测试执行时间窗内（UTC 前后 ±60s）；⑤ 摘要/`--json` 显示时间与 DB 列逐字一致；⑥ 重放不改变既有行时间（T-C03 互补）；不需真实专辑 |
| **T-CX-28** | `new_pending` 同一写事务顺序、计数检查、故障回滚与重放/跨重启不重复建 `TestClaimNewPendingSingleTransactionOrderingRollbackAndReplay` | 任务卡 v0.3 §5.6（T-C31）：`--new-release` 在写入前无 Release ID，plan 固定 `existing_count_at_plan=0`、`intent=initial`、`claim_ordinal=1`；但 v0.2 矩阵未把“建目录实体→确认计数→插 item/audit/idem”的**同事务顺序**与失败零半条落成显式用例（T-C20 只到通用口径、T-C15 只到失败注入位置） | F1+F2+F6+F4（`DBTX` 包装按 SQL 关键字/第 N 次 Exec 失败，或未导出测试 hook；不需要真实专辑）；**成功路径**：`plan --collect physical --new-release`（无 `--another-copy`）→ 提案 `release_resolution="new_pending"`、`existing_count_at_plan=0`、`intent=initial`、`claim_ordinal=1`、`claim.kind=physical`、`evidence_json` 含 `selection_mode="new_local"`/`edition_evidence_level="new_local_pending"`、`release_snapshot` 为新 Release 快照、`ignored_candidates` 含候选或 `[]`；摘要提示“将新建 pending_confirmation Release，不合并到既有候选”与“可能存在同名待确认记录”（D5）；apply `--approve --confirm-hash` exit 0 → 同一写事务按序执行（`DBTX` 记录 SQL 顺序）：① 校验 → ② 目录重读（既有候选/既有 Release/Artist 行字段与状态不变，不合并）→ ③ 建 Artist（无匹配时按 R-002）→ 建 `releases`（`status='pending_confirmation'`、`year_precision='unknown'`、`label/catalog_number/barcode/country/format` 为 NULL、notes 标本地新建）→ `release_artists` → ④ 查询新 Release 同类计数 `==0 == existing_count_at_plan` → ⑤ 插 `collection_items`（新 release_id、kind physical、version=1）→ ⑥ 回读校验 item 的 release_id/kind 与 claim 一致 → ⑦ 插 `collection_claim_decisions`（new_pending / new_local_pending / new_local）→ ⑧ 插 idempotency 行并 COMMIT（按 T-CX-21 处理 COMMIT 错误）；行断言：新增 Agent?（否）`artists` +1(按需)、`releases` +1、`release_artists` +1、`collection_items` +1、`collection_claim_decisions` +1、`idempotency_keys` +1（1/1/1），其余表 delta=0；`--new-release` + `--another-copy` 组合 → plan exit 2 零写入；**失败回滚矩阵**（注入点）：a 建 Release 后、插 item 前失败；b 插 item 后、插 audit 前失败；c 插 audit 后、插 idem 前失败；d 计数检查后人为使计数 ≠ 0（并发替身/竞争插入）→ 错误回滚（fail closed）；每项断言：0 新 Release、0 新 `release_artists`、0 新 item、0 audit、0 idem、新建 Artist 亦回滚为 0（若该 Artist 为本次新建）、既有数据不变、无孤儿 pending Release 半条；`integrity_check=ok`、`foreign_key_check` 空；**重放/跨重启**：同提案同 hash 重放（含关闭重开 DB）→ exit 0、`Replayed=true` 原 ID，不再建第二个 Release/Artist，`artists`/`releases`/`release_artists`/`collection_items`/`collection_claim_decisions`/`idempotency_keys` 各不多于 1 套增量；`--new-release` 路径审计 evidence `year_mismatch.overridden` 与列一致 |

**计数**：**28 项**（T-CX-01～T-CX-28；v0.1 为 18 项，v0.2 新增 T-CX-19～T-CX-27 共 9 项，v0.3 新增 T-CX-28 对齐任务卡 T-C31）。优先级建议：T-CX-19/T-CX-20（审计一致性 DB 兜底+应用层回滚+不可变边界）、T-CX-21（未知提交结果严格判定矩阵+跨重启）、T-CX-22/T-CX-23（evidence/v1 与路径脱敏）、T-CX-24/T-CX-25（收藏与归档解耦+v1 逐字节回归）、T-CX-26/T-CX-27（年份退出码矩阵+时间/decided_by）、T-CX-28（new_pending 同事务顺序+回滚+重放）、T-CX-07（基线适配至 13/14/19）、T-CX-02（v1 哈希金值）、T-CX-03（幂等键 D2 定案）为高优先；其余中优先；T-CX-16 待 003 DDL 单独审批后才落地。

---

## 3. 现有可复用资产清单（基于 `main` = `50c3961` 真实代码；v0.3 注：PR #19/#21 已合并至 `main` `577995a`，只新增/修改 docs，以下代码行号引用仍有效）

> 以下行号均对应 `main` 当前文件；授权后实现若改动行号，按测试名检索最稳（Go 测试名唯一）。

### 3.1 Storage：迁移、校验、失败注入与并发

| 资产 | 位置（文件:行号） | 可复用点 / 对 R-003b 的用途 |
| --- | --- | --- |
| 迁移运行器 API | `internal/storage/migrate.go:210` `Migrate`；`:313` `applyPending`；`:131` `planMigrations`；`:58` `EmbeddedMigrations` | 001→002 合成库演练入口；forward-only、单事务、`BEGIN IMMEDIATE` 锁内重读；002 结构/checksum 断言基础 |
| 迁移错误与 seam | `migrate.go:22-41`（`ErrSchemaTooNew`、`ErrMigrationChecksumMismatch`、`ErrInvalidMigration`、`ErrMigrationOutcomeUnknown`）；`:259-262` `migrationCommitHook`/`migrationRollbackHook`；`:264-269` `discardConn`；`:411-412` `postCommitVerifyTimeout`；`:420-437` `resolveCommitOutcome` | T-C23/T-CX-05 的 checksum 篡改、COMMIT 结果未知 fail-closed、回滚连接丢弃；测试必须串行（不 `t.Parallel`） |
| 迁移生命周期测试 | `internal/storage/migrate_test.go:19` `TestMigrationLifecycle`（001 12 表/16 触发器/12 索引、checksum、重开不重复、篡改 checksum 拒绝）；`:241` `TestMigrateConcurrentAppliesOnce`；`:285` `TestMigrationRollbackFailureDiscardsConnection`；`:343` `TestMigrationCommitFailureOutcome`（4 子测试含 `ErrMigrationOutcomeUnknown`）；`:469` `TestListMigrationsDeterministicOrder` | 逐条镜像为 `TestMigration002*`；并发 barrier/坏 fixture 写法可直接复制 |
| 迁移前备份运行器 | `internal/storage/migrate_backup.go:36` `MigrateWithBackup`；测试 `migrate_backup_test.go:81` `TestB1BackupFailureBlocksMigration`、`:208` `TestB2MigrationFailureAfterBackup`、`:318` `TestB4MultiMigrationBatchAtomic`、`:451` `TestMigrateWithBackupCleanupFailureBlocksMigration`、`:498` `TestMigrateWithBackupValidationBeforeMigration` | 备份失败/清理残留阻断迁移、002 失败回滚保持 001、002+003 批量原子、迁移前先校 checksum/版本 |
| 001/002 内存 fixture 与 v1 基座 | `migrate_backup_test.go:16-28` `goodMigration002`/`badMigration002`；`:30-40` `fixtureMigrationsWith002`；`:44-52` `openV1FixtureWithData`；`:54-77` `assertV1DataUnchanged`；`:301-318` `fixtureMigrationsWith002And003` | **002 演练直接照此**：`fstest.MapFS` 保持 `migrations/` 不被触碰（未授权期）或测试合成 003；v1 数据不变的逐项断言 |
| 打开即备份 | `internal/storage/open_backup.go:59` `OpenWithBackup`；`:32` `DefaultBackupDir`；测试 `open_backup_test.go:25,65,124,153,181,198,256,300,336,372,408`（含 v0/v1 备份、缺目录 fail-closed、同秒冲突重试、多步 pending、清理残留） | T-CX-06：授权后验证默认备份目录在 001→002 的完整行为 |
| 迁移/版本检查实现 | `helpers_test.go:48-69` `openFixtureDB`/`openRawFixtureDB`；`:71-126` `mustExec`/`mustFailExec`/`queryInt`/`queryString`/`tableNames`；`:129-180` `insertArtist`/`insertRelease`/`insertCollectionItem`/`insertSourceMetadata`/`insertExternalIdentity`/`insertDisplayPreference`；`:31-45` `expectedTables` | 合成 001/002 库与 seed 数据；表清单/约束断言；T-CX-07 中 `expectedTables` 必改点 |

### 3.2 Storage：备份、恢复、一致性校验

| 资产 | 位置 | 可复用点 |
| --- | --- | --- |
| 备份 API | `internal/storage/backup.go:117` `Backup`；`:59` `BackupFileName`；`BackupInfo` `:37-52` | 迁移前备份、SHA-256/大小/SchemaVersion 断言、拒绝覆盖已有目标 |
| 恢复 API | `internal/storage/restore.go:60` `Restore`；`SchemaVersionRange` `:29-33`；`ErrRestoreVerificationFailed` 等 `:14-25` | 只恢复到新路径、byte 复制、重开校验 integrity/schema/数据全等；恢复 001 备份后再迁移 002 的演练 |
| 备份/恢复测试 | `internal/storage/backup_restore_test.go:156` `TestBackupCreatesVerifiedSnapshot`；`:206` `TestBackupRefusesExistingTarget`；`:320` `TestBackupConcurrentSameTarget`；`:389`/`:446`/`:584` 失败清理；`:682` `TestRestoreVerifiedCopy`；`:736` `TestRestoreRefusesExistingTarget`；`:794` `TestRestoreFailsOnCorruptedBackup`；`:863` `TestRestoreRejectsIncompatibleSchemaVersion`；`:927` `TestDatabaseStateComparisonDetectsContentAndSchemaMismatch`；`:978` `TestA6RepeatedOperationsStable` | 备份/恢复/幂等/损坏检测/版本范围不兼容的完整模式；T-C23 与 §5 演练直接引用 |
| 只读目录库 | `internal/storage/readonly.go:52` `OpenReadOnly`；测试 `readonly_test.go:32,51,85,111,197`（缺失不创建、WAL 伴生拒绝、空格/Unicode、symlink 解析） | T-CX-15：claim plan 对目录库零副作用与边界 |

### 3.3 Storage：幂等事务与崩溃注入

| 资产 | 位置 | 可复用点 |
| --- | --- | --- |
| 幂等实现 | `internal/storage/idempotency.go:66` `RunIdempotent`；`:22-26` `DBTX`；`:32-50` `IdempotencyRequest/Result/IdempotentWriteFunc`；`:17` `ErrIdempotencyConflict` | T-C03/T-C04/T-C12/T-C13/T-C15 的事务与幂等语义基底；**无** `ErrIdempotencyOutcomeUnknown`（v0.2 合同 [2] 拟议；T-C16/T-CX-21 缺口）；拟增未导出包级 `idempotencyCommitHook`（测试串行，见 T-CX-21） |
| 幂等测试 | `internal/storage/idempotency_test.go:17` `insertArtistCallback`（可加延迟）；`:39-170` `TestT1CrashBeforeCommit`+`TestT1CrashHelperProcess`（子进程 `os.Exit(42)`、环境变量开关模式、崩溃后 0 行+重试 1 条）；`:174` `TestT2ConstraintFailureRollsBack`；`:300` `TestT3ConcurrentSameKeySameHash`；`:358` `TestT4SameKeyDifferentHashConflict`；`:463` `TestT5CrossRestartReplay`；`:529` `TestIdempotencyValidationAndErrorReporting` | T-C12/T-C13/T-C15/T-C16 的直接模板；F4/F5 来源 |

### 3.4 Storage：schema 约束与审计 append-only

| 资产 | 位置 | 可复用点 |
| --- | --- | --- |
| schema 检查测试 | `internal/storage/schema_test.go:36` `TestFKBehavior`（RESTRICT/CASCADE 子测试）；`:196` `TestCheckConstraints`；`:332` `TestAppendOnlyTriggers`（`UPDATE`/`DELETE` abort + 行/值不变）；`:389` `TestNoPhysicalDelete`；`:424` `TestPolymorphicReferenceTriggers`；`:682` `TestUniqueConstraints`；`:779` `TestCollectionStatsFixture`（physical/digital/去重 Release 计数） | T-C23 结构/约束测试与 T-C02/T-C26 统计断言的现成写法；002 的 `collection_claim_decisions` 全部 CHECK/UNIQUE/FK/触发器测试照此逐条覆盖 |
| 001 schema 事实 | `internal/storage/migrations/001_initial.sql`：`releases` `:56-78`（`status`/`year_precision` CHECK，故意无 title UNIQUE）；`release_artists` `:80-90`；`collection_items` `:92-109`（`acquisition_channel`/`acquired_on`/`notes`/`version`/时间戳；`kind` CHECK；无日期格式 CHECK）；`idempotency_keys` `:166-176`（`PRIMARY KEY(scope,key)`） | 断言新建 pending Release 字段、可选列 NULL/写入、计数语义的 schema 依据；002 不得改这些表/列 |

### 3.5 App：CLI 测试样式与 helper

| 资产 | 位置 | 可复用点 |
| --- | --- | --- |
| 入口与退出码 | `cmd/musiclib/main.go:27-65` `runWithIO`/`run`；`cmd/musiclib/main_test.go:9` `TestRunVersion`、`:25` `TestRunUnknownArg`；`internal/app/common.go:9-15` 退出码常量（0/2/3/4/5） | 新增 `--collect` 相关 flag 解析错误码/help 的测试挂载点（T-CX-01） |
| plan CLI | `internal/app/plan.go:21` `var newProber`（测试注入点）；`:40` `emptyCatalog`；`:49-77` `parsePlanFlags`；`:242-349` `RunPlan`（退出码、只读 `storage.OpenReadOnly`、`--out` 原子写、`--json`） | T-C01/T-C09/T-C10/T-C20/T-CX-15 的 CLI 流程与 flag 扩展点 |
| apply CLI | `internal/app/apply.go:26-57` `parseApplyFlags`；`:59-86` `verifySources`；`:88-115` `applicationBlockers`；`:121-247` `RunApply`（严格解码 `:138-150`、reject/cancel 零写 `:152-162`、hash 校验 `:164-167`、源文件/归档校验 `:181-214`、dry-run `:216-220`） | T-C03/T-C05/T-C06/T-C07/T-C17/T-C22/T-CX-08/T-CX-18 骨架；claim 分支应插入哈希校验之后、检查 draft 位置 |
| 合成专辑与 prober 替身 | `internal/app/app_test.go:21-35` `stubProber`；`:44-75` `buildProposalEnv`；`:77-88` `writeProposal`；`:90-126` `snapshotDir`/`equalSnapshots`；`:128-140` `runApply`/`runPlan`；`:553-558` `withStubProber`；`:560-569` `syntheticAlbumDir`；`:781-815` `dirListingOf`/`sortStrings`/`equalStringSlices` | F1/F6 与 CLI 断言基础；所有 claim CLI 测试可零外部依赖运行 |
| 目录库 seed | `internal/app/app_test.go:447-469` `seedTwoVersionCatalog`（同专辑 2 版本、真实 fixture 用）；`:571-594` `seedCatalog`（任意年份多版本、stub 用、含 release_artists） | F2 扩展为 `seedClaimCatalog`（加 pending/预置 collection_items/年份差异） |
| CLI 既有用例（可复用断言风格） | `app_test.go:142` `TestApplyDryRunApproveRejectCancelFlow`；`:199` `TestApplyTamperedProposalRejectedZeroWrites`；`:222` `TestApplySourceChangedRejectedZeroWrites`；`:240` `TestApplyFilesystemTargetConflictRejectedZeroWrites`；`:262` `TestApplyMissingArchiveRootRejectedNotCreated`；`:279` `TestApplyNeedsReviewRefusedExit3`；`:317` `TestApplyUsageAndBadProposal`；`:339` `TestPlanUsageAndNoSideEffectsOnMissingRoot`；`:383` `TestPlanAndApplyRealAlbumCLIFlow`；`:471` `TestPlanChooseReleaseThenApproveRealAlbum`；`:598` `TestPlanSuccessAndOutSafetyWithStubProber`；`:701` `TestPlanChooseReleaseAndApproveWithStubProber`；`:817` `TestApplyRejectsTraversalTargetEvenWithValidHash`；`:850` `TestApplySymlinkArchiveRootConflictDetected`；`:887` `TestApplyUnknownFieldTrailingAndRejectSemantics`；`:942` `TestPlanOutSymlinkAndSpecialPathProtection`；`:1065` `TestApplyEmptyProposalRefusedExit3` | T-C05/T-C06/T-C22/T-CX-01/T-CX-13 的直接对照；特别复用 `:538-544`/`:764-773` 的 DB 字节与目录清单不变断言、`:976-995` 的 ShellQuote 下一命令断言 |
| 摘要与 Shell 引用 | `internal/app/summary.go:11-23` `CleanText`；`:29-46` `ShellQuote`；`:133+` `RenderPlanSummaryFor`；测试 `internal/app/summary_test.go:87` `TestRenderPlanSummarySectionsAndDeterminism`（确定性+分区文本）、`internal/app/shellquote_test.go:9` `TestShellQuoteRoundTripThroughPosixShell`（空格/单引号/`$()`/反引号/换行/空串/Leading dash） | T-C01/T-C08/T-C18/T-C20/T-C21 摘要文案与 T-CX-12/T-CX-13 引用/清洗断言；claim 摘要新区块必须保持确定性（同一提案两次渲染相同） |
| 真实专辑 env-gated 入口 | `app_test.go:370-381` `requireRealFixture`（未设 `MUSICLIB_TEST_ALBUM` → `t.Skip`）；`:383` `TestPlanAndApplyRealAlbumCLIFlow`；`:471` `TestPlanChooseReleaseThenApproveRealAlbum` | 可选 F7 烟雾层：若增加 claim 真实专辑测试，必须同样 env-gated + 只读断言（文件 SHA-256/mtime 不变）且不设为默认门禁必需 |

### 3.6 Core：提案哈希、确定性、纯规则与边界

| 资产 | 位置 | 可复用点 |
| --- | --- | --- |
| 提案结构与哈希 | `internal/core/proposal.go:19` `ProposalSchemaVersion="proposal/v1"`；`:257-259` `Proposal` 首字段；`:737-743` 派生 `RequestHash`/`ProposalID`；`:749-754` `ComputeRequestHash`（清空派生字段后 canonical SHA-256）；`:764-778` `VerifyProposalHash`（schema/hash/id 检查） | T-C06/T-C22/T-CX-02：v2 扩展需在末尾追加 `CollectionClaim`（`omitempty`）并在 `VerifyProposalHash` 增加 v2 分支；v1 金值回归固定 |
| 哈希/篡改测试 | `internal/core/proposal_test.go:932-957` `TestVerifyProposalHashDetectsTampering`（改 targetPath / proposalID / schema_version）；`:98` `TestBuildProposalNewCandidatesDeterministic`；`:185` `TestBuildProposalExistingMatchAndDisplayPreference`；`:821-930` `TestBuildProposalChooseReleaseResolvesAmbiguity`/`Errors`；`:65-96` `baseAlbum`/`baseInput`；`:807-820` `twoVersionCatalog` | T-C06 篡改矩阵、T-C19/T-C21 候选选择规则、T-CX-02 金值测试的 helper 基座 |
| 标签规范化/确定性 | `internal/core/scan_test.go:8,29,40,68,79`（`NormalizeTags` 大小写/别名/数字拆分/确定性、`MissingFirstBatch`）；`internal/core/target_test.go:5` `TestValidateRelativeTarget` | claim 提案仍基于同一规范化标签；`--mismatch-reason`/年份解析复用同一 `Date` 规范化逻辑（T-C21） |
| 架构边界门禁 | `internal/architecture/architecture_test.go:100` `TestCoreImportBoundaries`（core 及其子包禁止 import `internal/storage`/`internal/adapters` 及 `database/sql`/`os`/`os/exec`/`net` 等）；`:117` `TestScanCoreImportsFailClosed` | T-C06/T-C22 claim 规则必须留在 `internal/core` 纯逻辑，事务/SQL 留在 `storage`，CLI/摘要/退出码在 `app`；实现后此门禁自动校验 |

### 3.7 真实专辑 env-gated 测试与 ffprobe 替身

| 资产 | 位置 | 可复用点 |
| --- | --- | --- |
| 真实专辑验收（扫描/提案） | `internal/adapters/localfs/scan_integration_test.go:22` `TestScanRealAlbumFixture`（11 曲、`01. 雨 (Intro).m4a`、`cover.jpg`、歌词 zip 进 Skipped、前后 SHA-256/mtime 快照）；`:140` `TestProposalFromRealAlbumFixture`（真实标签建提案+文件只读校验） | 真实专辑只作为可选烟雾层；默认测试不得依赖；未设 env/无 ffprobe 均 `t.Skip` |
| ffprobe 真实探测 | `internal/adapters/ffprobe/probe_test.go:68` `TestProbeRealAlbumFirstTrack`（env-gated，缺失 env/二进制 skip） | 仅验证真实适配器；R-003b claim 测试不需要 |
| ffprobe 解析/错误/安全 | `ffprobe/probe_test.go:14` `TestParseProbeOutput`；`:33` 空/坏输出；`:53` 二进制缺失提示；`:104` stderr 有界 UTF-8；`:132` context 取消；`:167` 拒绝 `-` 开头路径；`:95-102` `writeFakeProbe` 伪脚本写法 | 若需验证"提案构建前探测失败/路径安全"用伪脚本或 stub；正常 claim CLI 用 `app` 的 `stubProber` 即可 |
| localfs 扫描替身 | `internal/adapters/localfs/scan_test.go:16-31` `fakeProber`（按路径返回标签/错误、记录调用顺序）；`:40` `TestScanAlbumSynthetic`；`:113` probe 失败不致命；`:153` `TestScanAlbumReadOnlyLeavesSourceUntouched`；`:189` 拒 symlink root；`:202`/`:227` context 取消 | F1 的另一种注入方式；claim 的源目录只读断言可复用 `:153` 模式 |
| 归档/哈希只读原语 | `internal/adapters/localfs/hash_test.go:13` `TestHashFileMatchesSHA256AndIsReadOnly`；`:48` `TestHashAlbumFilesCoversTracksAndErrors`；`archive_test.go:11` 目录枚举排序；`:39`/`:90`/`:155` 归档目标冲突/符号链接/不安全路径 | T-C24 源文件哈希/归档根快照；apply 归档校验（若 claim 仍校验）用现有 `CheckArchiveTargets` 语义 |

### 3.8 测试基线事实（准备时实测）

- `go test ./... -count=1`：`cmd/musiclib`、`internal/adapters/ffprobe`、`internal/adapters/localfs`、`internal/app`、`internal/architecture`、`internal/core`、`internal/storage` 全部 `ok`。
- 既有测试对 v1 的硬编码即 T-CX-07 所列；实现 002 时若只改 `migrations/` 不改这些断言，预计大面积失败，需在实现 PR 中显式处理。

---

## 4. 并发 / 重放 / 故障注入方法

### 4.1 分层与原则

1. **幂等与并发语义集中在 `internal/storage`**：`RunIdempotent(ctx, db, req, write)` 负责"初始查键 → `BEGIN IMMEDIATE` → 锁内复查 → 执行回调 → 同事务写 `idempotency_keys` → COMMIT"（`idempotency.go:66-174`）。R-003b 的 claim 写必须以 `scope="r003b.claim"`、`key=claim_id`（**D2 已定**）、`proposal_id` 保留 UNIQUE、`request_hash=提案 RequestHash` 调用它。
2. **事务内业务复核不可省**：计数复核（`SELECT COUNT(*) FROM collection_items WHERE release_id=? AND kind=?` == `existing_count_at_plan`）、Release 存在/状态/标题/年份快照复核、artist/release_artists 冲突检查都在 `write` 回调内同一事务执行；任何失败返回 error，`RunIdempotent` 回滚（`idempotency.go:146-149`）。**审计一致性（合同 [1]）**：同事务先插 `collection_items`，再插 `collection_claim_decisions`，使用同一 `release_id`/`claim_kind`/item id 变量；插审计前回读 `SELECT release_id, kind FROM collection_items WHERE id=?` 必须与 claim 一致，否则错误并回滚（零写入）；DB 由 `trg_collection_claim_decisions_item_consistency` 兜底（§4.2 E）。
3. **并发正确性依赖 SQLite 写事务串行化**：所有写事务 `BEGIN IMMEDIATE`（`idempotency.go:98`），后到者等待；锁内再次查幂等键（`:128-144`）与业务计数复核。因此测试目标是证明：同提案并发 → 一写多读重放；不同提案同计数 → 至多一成功。
4. **测试不得用 `t.Parallel()` 与全局 hook 混用**：迁移 hooks（`migrationCommitHook`/`migrationRollbackHook`）与拟增的 `idempotencyCommitHook` 是包级变量，必须串行并在 `t.Cleanup` 复位（沿用 `migrate_test.go:300-303` 写法）。
5. **稳定性**：并发测试统一 `context.WithTimeout(..., 15-30s)`；回调内人为 `time.Sleep(100-200ms)`（复用 `insertArtistCallback` 的 `delay` 参数，`idempotency_test.go:17-34`）扩大竞争窗口；每次子测试/`-count` 迭代使用独立 `t.TempDir()` 数据库，避免跨迭代状态污染。

### 4.2 场景与具体方法

#### A. 同一提案并发 / 重复 apply（T-C12）

- **storage 层**：生成/加载一个 claim 提案的 `IdempotencyRequest`；`N=2` 与 `N=8` 个 goroutine 用 `start := make(chan struct{})` 同时起跑（模板 `idempotency_test.go:300-354`）；每个调用同 `RunIdempotent`（或用 claim 事务入口封装）。断言：
  - 全部无错误（重放方返回成功而非 busy 错误）；
  - 回调实际执行次数 == 1（用 `atomic.Int32`）；
  - 恰好 1 个结果 `Replayed=false`，其余 `Replayed=true`；
  - 所有结果 `ResponseJSON`/`EntityID` 相同（同一 CollectionItem ID；响应 JSON 建议包含 `collection_item_id`/`release_id`/`audit_id`）；
  - 表计数：`collection_items`=1、`collection_claim_decisions`=1、`idempotency_keys`=1；`PRAGMA integrity_check`=ok、`foreign_key_check` 空。
- **app/CLI 层**：`runApply` 是纯函数调用（`:128-133`），可 `N=4` goroutine 并发调用同一提案同 `--approve --confirm-hash`（各自独立 stdout/stderr buffer 与各自 `*sql.DB` 连接池指向同一临时库文件）；断言至少一个 exit 0、其余 exit 0 且输出"Replayed"、表计数仍 1/1/1；不得出现半写/部分行。
- **重放串行补充**：同一提案顺序 apply 3 次（同进程）+ 关闭重开后再 apply（模板 `idempotency_test.go:463-527`），均返回同一 ID 且不新增。
- **`-race` 与 `-count=100`**：
  - `CGO_ENABLED=1 go test ./internal/storage -run 'TestClaimConcurrent|TestClaimReplay' -count=1 -race`
  - `CGO_ENABLED=1 go test ./internal/app -run 'TestClaimConcurrentSameProposal' -count=100`（`-count=100` 与 `-race` 分开跑；如时间允许 `-race -count=100` 亦可，但门禁按任务卡 §8：race 全量一次 + 关键并发/幂等 `-count=100`）。

#### B. 两个不同提案竞争（T-C13）

- **前提**：同一 Release+kind、同一 `existing_count_at_plan=0`（或都基于 k=1），但 `claim_id` 不同 → `request_hash` 不同 → 幂等键不同。
- **方法**：`N=2`（再扩展 `N=4`）个 claim 提案各自独立执行 `apply --approve --confirm-hash` 并发；用 barrier 同时起跑；可让每个事务在回调内 sleep 50-100ms 拉长持锁窗口。
- **预期**：SQLite 串行化写事务；首个提交成功（exit 0，item/audit/idem 各 1）；后续者进入锁内计数复核发现 `current_count(1) != existing_count_at_plan(0)` → 返回业务错误（CLI exit 4、stderr 提示重新 plan/`--another-copy`），`RunIdempotent` 回滚其幂等行。
- **断言**：成功数 == 1；失败数 == N-1 且错误为计数陈旧（非 SQLITE_BUSY）；`collection_items`=1、`collection_claim_decisions`=1、`idempotency_keys`=1（只属胜者；失败提案无键行）；无 2 条未确认收藏；`integrity_check=ok`、`foreign_key_check` 空；重复 `-race`/`-count=100` 100/100 稳定。
- **变体（T-CX-11）**：不同 Release 或不同 kind 的两个新 claim 并发应都成功（写事务串行但计数互不影响）。

#### C. 故障注入位置与断言（T-C15）

目标：验证 `RunIdempotent` 的"回调内任一步失败 → 整事务回滚，0 残留"，覆盖任务卡要求的四个位置：

| 注入位置 | 方法（任选其一或组合） | 断言（全部同时成立） |
| --- | --- | --- |
| ① `collection_items` 插入后（audit 前） | `DBTX` 包装：Exec 含 `INSERT INTO collection_claim_decisions` 时返回注入错误；或回调内第 N 个语句后返回 error | 返回错误；`collection_items`=0、`collection_claim_decisions`=0、`idempotency_keys`=0；新建目录行（若 new_pending 路径先建 artist/release/release_artists）=0；既有数据不变；`integrity_check`=ok、`foreign_key_check` 空；清故障后同提案重试成功且最终 1/1/1 |
| ② `collection_claim_decisions` 插入前 | 同上，匹配 audit 的 `INSERT` 之前失败（即 item 插入成功后立刻返回） | 同上（特别断言 item 回滚） |
| ③ `collection_claim_decisions` 插入后（idempotency 写前） | `DBTX` 包装在 audit INSERT Exec 成功后、回调返回前注入 error；或包装 `idempotency_keys` INSERT 之前失败 | 同上（断言 audit 行回滚 + idempotency 无行） |
| ④ `idempotency_keys` 写入前（回调返回成功、键插入被注入失败） | 若 claim 测试直接走 `RunIdempotent`，用 `DBTX` 包装拦截 `INSERT INTO idempotency_keys` 返回错误；或通过 storage 内部 seam 注入 | 返回错误；业务行（item/audit/目录）全部回滚=0；`idempotency_keys`=0；无半条；重试成功 1/1/1 |
| ⑤ COMMIT 前崩溃（子进程，DEV-005 T1 模式） | `exec.Command(os.Args[0], "-test.run=^TestClaimCrashHelperProcess$")` + env（如 `MUSICLIB_CLAIM_CRASH_HELPER=1`、`MUSICLIB_CLAIM_CRASH_DB=<path>`、`MUSICLIB_CLAIM_CRASH_STAGE=after_item\|after_audit`；helper 在回调内写行后 `os.Exit(42)`，不 commit/rollback/Close）；父进程断言 `exec.ExitError` 退出码 42 | 重新 `storage.Open` 后所有业务行=0、audit=0、idempotency=0（回滚由 SQLite 连接关闭完成）；随后同提案正常 apply 成功一次（1 item/1 audit/1 idem，`Replayed=false`）；再次 apply 重放（`Replayed=true`）；模板直接复制 `idempotency_test.go:39-170` |
| ⑥ 审计一致性错配（合同 [1]，见 T-CX-20） | 存储层注入：让事务内写入的 audit `release_id` 或 `claim_kind` 与 item 不一致（测试 hook / `DBTX` 包装改参数，或绕过回读校验后由 DB 触发器拒绝） | 存储层回读校验失败并返回错误 → 整事务回滚：`collection_items`=0、`collection_claim_decisions`=0、`idempotency_keys`=0、新建目录行（`artists`/`releases`/`release_artists`）=0；既有数据不变、`integrity_check=ok`、`foreign_key_check` 空；若回读被绕过，DB 触发器仍 ABORT、零写入；清注入后同提案重试 1/1/1 |

**补充断言**：每个注入子测试都做 F6 全表快照对比（基线 vs 失败后）；失败后 `PRAGMA integrity_check` 必须 `ok`（`queryString(t, db, "PRAGMA integrity_check") == "ok"`，参见 `migrate_test.go:275-277`）；不得因回滚产生孤儿 `artists`/`releases`/`release_artists`。

#### D. `ErrIdempotencyOutcomeUnknown` 与 COMMIT 结果复核（T-C16 / T-CX-09 / T-CX-21）

> **状态（v0.2 合同 [2]，拟议、未实现）**：`main` 无 `ErrIdempotencyOutcomeUnknown`（全局仅 `ErrMigrationOutcomeUnknown`，`migrate.go:40`），`RunIdempotent` 的 `commit()` 失败只调用回滚并包装错误（`idempotency.go:118-124,166-168`），不区分"提交其实成功""确认未提交""无法判定"。以下为实现合同，测试设计按此冻结；实现授权后按 T-CX-21 落地。

1. **语义（按 `migrate.go:420-437 resolveCommitOutcome` 同模式）**：
   - **新增 `storage.ErrIdempotencyOutcomeUnknown`**；
   - `RunIdempotent` 中 `COMMIT` 返回错误 → `inTx=false`；先尽力 `ROLLBACK`（仅在 SQLite 仍持有事务时有效，**不信任其成功作为结论**）；`discardConn(conn)` 销毁可疑连接（不复用、不还给池；`migrate.go:264-269`）；
   - 在**脱离调用方取消的受限 context**（`context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)`；`migrate.go:411-412 postCommitVerifyTimeout`）在**池上新连接**重读 `idempotency_keys`（该 `(scope,key)` 行是否存在及 `request_hash`）与业务行（`collection_items` 对应 item、`collection_claim_decisions` 对应 audit；及 item 计数基准）：
     - **（i）目标态一致**：key 行存在且 `request_hash` 相同 **且** 业务行存在 → 视为提交成功，返回存储结果（不重复执行回调；`Replayed` 由调用层按存储结果定义）；
     - **（ii）前态一致**：无 key 行、业务 item 数未变（且无该提案 audit 行）→ 返回包装 commit error 的明确失败（未提交，可重试）；DB 保持 0 写入；
     - **（iii）不可判定/矛盾**：重读失败（查询错误/超时/库不可用），或观察到既非目标态也非前态（如仅有 key 行无业务行、key 存在但 hash 不同、有 audit 行无 item）→ 返回 `fmt.Errorf("%w: ...", ErrIdempotencyOutcomeUnknown, ...)`。
2. **测试 seam**：包级未导出 `idempotencyCommitHook func(conn *sql.Conn) error`（仿 `migrationCommitHook`/`migrationRollbackHook`，`migrate.go:259-262`；生产 `nil`；测试**串行、不 `t.Parallel`**、`t.Cleanup` 复位）。三类故障注入：
   - a) **落盘成功**：hook 内先对 conn 真 `COMMIT` 再返回错误 → 期望 `RunIdempotent` 经复核判定目标态一致并返回成功（无错误、回调只执行 1 次、无重复行）；
   - b) **未落盘**：hook 直接返回错误（不 COMMIT）→ 期望复核判定前态一致，返回包装 commit error 的失败（`!errors.Is(err, ErrIdempotencyOutcomeUnknown)`、`!errors.Is(err, ErrIdempotencyConflict)`），库中 0 item/0 audit/0 idem；清 hook 后同提案重试正常写一次；
   - c) **不可判定/矛盾**：hook 返回错误且让复核不可用（如关闭 db / 只注入"已提交 key 但业务行缺失"的矛盾状态）→ 期望 `errors.Is(err, ErrIdempotencyOutcomeUnknown)`，不自动重试。
   - **跨重启**：故障发生并返回后 `db.Close()` → 重新 `storage.Open` → 同提案同 hash 重试：已提交分支 → `Replayed=true` 原 ID；未提交分支 → 首次写入成功；最终恒 1 item/1 audit/1 idem、审计不重复、`integrity_check=ok`、无 `-wal/-shm` 残留。
3. **CLI 行为（T-CX-09）**：app 将 `ErrIdempotencyOutcomeUnknown` 映射为 `ExitRuntime = 5`（`common.go:9-15`）；stderr 固定文案：「提交结果未知，请勿更换提案重试；可用同一提案重试或核对备份」；**不自动重试、不生成新 `claim_id`**（断言进程只执行一次写入尝试；不自动换键/不自动新建提案）；同提案同 hash 重试：已提交 → `Replayed` 原 ID；未提交 → 正常写一次；最终恒 1 item/1 audit/1 idem。
4. **禁止**：换 `claim_id`/新提案重试（重复收藏风险）；测试断言没有自动换键/自动新建提案路径。

#### E. 审计一致性测试方法（T-CX-19 / T-CX-20）

1. **同事务顺序（存储层）**：claim 写回调内先 `INSERT INTO collection_items`，再 `INSERT INTO collection_claim_decisions`，两处使用**同一 `release_id`、`claim_kind`、item id 变量**；测试用 `DBTX` 包装记录 SQL 顺序与绑定参数，断言 item 先于 audit 且三者一致。
2. **存储层回读校验**：插审计前执行 `SELECT release_id, kind FROM collection_items WHERE id=?`（与插入用同一 item id）；回读必须与 claim 的 `release_id`/`kind` 一致，否则返回错误 → `RunIdempotent` 回滚整事务（零写入）。注入方式：测试专用 hook/`DBTX` 包装使 claim 侧期望值与写入值错配（或让写入的 audit 值错配），断言 item/audit/idempotency/新建目录行（artists/releases/release_artists）皆无、既有数据不变。
3. **DB 兜底触发器**：002 新增 `BEFORE INSERT ON collection_claim_decisions` 的 `trg_collection_claim_decisions_item_consistency`：`WHEN NOT EXISTS (SELECT 1 FROM collection_items ci WHERE ci.id = NEW.collection_item_id AND ci.release_id = NEW.release_id AND ci.kind = NEW.claim_kind)` → `SELECT RAISE(ABORT, ...)`；触发器总数 16→**19**（原 16 + 2 append-only + 1 一致性）。SQL 直插负向：
   - `release_id` 不匹配 → ABORT；
   - `kind` 不匹配（item physical，audit digital）→ ABORT；
   - `collection_item_id` 不存在 → ABORT（或 FK 拒绝；断言插入失败零行并用合法行/`sqlite_master.sql` 确认触发器定义）；
   - 匹配（item 与 audit 的 `release_id`/`kind` 一致）→ 插入成功 1 行。
4. **不改 001/既有表**：001 表结构/数据/原 16 触发器/12 索引不变；一致性触发器只存在于 002；回滚后 `PRAGMA integrity_check=ok`、`foreign_key_check` 空。

---

## 5. 001→002 合成库迁移演练方案（不执行真实库）

> **红线**：本节仅为方案。**在 Owner 批准 002 DDL 与实现授权前**：不把 002 复制进 `internal/storage/migrations/`、不写测试代码、不在任何真实/生产/个人库执行迁移、不在仓库内生成 `.db/.wal/.shm`。授权前若需预演，只能用 `t.TempDir()` 内合成库 + 内存 `fstest.MapFS` fixture（复用 `migrate_backup_test.go:30-40` 模式，SQL 文本只读参考 `docs/design/proposed-sql/002_collection_claim_decisions.sql`）。

### 5.1 演练对象与前提

- **目标迁移**：`docs/design/proposed-sql/002_collection_claim_decisions.sql`（拟名 `internal/storage/migrations/002_collection_claim_decisions.sql`）：
  - 1 张新表 `collection_claim_decisions`（19 列：`id`、`collection_item_id`、`release_id`、`claim_id`、`proposal_id`、`request_hash`、`claim_kind`、`claim_intent`、`existing_count`、`claim_ordinal`、`release_resolution`、`edition_evidence_level`、`year_mismatch_overridden`、`mismatch_reason`、`decided_by`、`decided_at`、`evidence_json`、`notes`、`created_at`；以批准后的 SQL 文件为准）；
  - 2 个索引：`ix_collection_claim_decisions_release(release_id)`、`ix_collection_claim_decisions_decided(decided_at)`；
  - `evidence_json` 列 CHECK 变更（合同 [3]，D3 待最终确认；ML-A-R1/PR #21 最小 SQL Diff 的精确文本）：整条替换为 `evidence_json TEXT NOT NULL CHECK (json_valid(evidence_json) AND json_type(evidence_json) = 'object')`（`json_valid('')` 为 0，空串同样被拒绝，无需再保留 `length(trim(...))>0`）；直连 SQL 插非法 JSON/非对象/空串 → CHECK 失败；
  - 3 个触发器：2 个 append-only `trg_collection_claim_decisions_no_update`、`trg_collection_claim_decisions_no_delete`（`RAISE(ABORT,'collection_claim_decisions is append-only')`）+ 1 个一致性触发器 `trg_collection_claim_decisions_item_consistency`（`BEFORE INSERT ON collection_claim_decisions`，`WHEN NOT EXISTS (SELECT 1 FROM collection_items ci WHERE ci.id = NEW.collection_item_id AND ci.release_id = NEW.release_id AND ci.kind = NEW.claim_kind)` → `SELECT RAISE(ABORT, ...)`）；
  - 不改任何 001 表/列/数据；无 DOWN（forward-only）。
  - 002 落地后目标计数（合同 [1]）：表 **13**、索引 **14**（原 12 + 002 的 2）、触发器 **19**（原 16 + 2 append-only + 1 一致性）。
- **迁移运行器**：现有 `storage.Migrate`（`migrate.go:210`）/`MigrateWithBackup`（`migrate_backup.go:36`）/`OpenWithBackup`（`open_backup.go:59`）；文件名必须匹配 `NNN_name.sql`（`migrate.go:46`）→ 版本 2、name `collection_claim_decisions`、checksum = 文件字节 SHA-256（小写 hex）。
- **合成库位置**：`t.TempDir()` 下（如 `<tmp>/catalog.db`、`<tmp>/backups/`、`<tmp>/restore/`）；不得指向仓库或任何真实音乐/收藏库路径；不依赖 `MUSICLIB_TEST_ALBUM`（迁移测试不需要真实专辑；env-gated 只读测试与迁移完全解耦）。

### 5.2 演练步骤（授权后写成 `internal/storage/migrate_002_test.go`）

#### Step 0：构造 001 合成库与基线快照

1. 用 `openRawFixtureDB(t)`（`helpers_test.go:60-69`）得到空库路径；以仅含 001 的 `fstest.MapFS` 调 `Migrate`（或 `openV1FixtureWithData` 的 `openFixtureDB` 模式，但注意授权后 `Open` 会应用 embedded 002，因此**001-only 库必须显式用 001-only fsys 迁移**，不能依赖 `Open`）。
2. seed 确定性 v1 数据（`insertArtist`/`insertRelease`/`insertCollectionItem`/`insertSourceMetadata`，`helpers_test.go:129-180`）：建议 2 artists、2 releases（含一个 `pending_confirmation`）、2 release_artists、1-2 collection_items、1 source_metadata；后续用于 FK/结构保真断言。
3. 基线断言：
   - `schema_migrations`：恰好 1 行，(version=1, name=`initial`, checksum=`sha256(001_initial.sql)` 小写 hex, applied_at RFC3339 非空)；
   - `tableNames` == `expectedTables`（12 表）；触发器数 16；非 `sqlite_%` 索引数 12（数值即 `migrate_test.go:25-37` 基线）；
   - `PRAGMA integrity_check == "ok"`、`PRAGMA foreign_key_check` 无行；
   - F6 全表快照保存为 `v1Baseline`；可选先 `Backup` 生成对照。

#### Step 1：迁移前备份 + 校验（含恢复预演）

1. 备份路径：`backupPath := filepath.Join(t.TempDir(), "backups", "musiclib-v1-<UTC>.db")`（目录先创建；`DefaultBackupDir(dbPath)` 规则 `open_backup.go:32`）。
2. `Backup(ctx, db, backupPath)`（`backup.go:117`）→ 断言 `BackupInfo`：`Path==backupPath`、`SchemaVersion==1`、`SHA256==实际文件 sha256`、`SizeBytes==实际大小>0`、`CleanupError==nil`；无 `backupPath+"-wal"/"-shm"` 残留；备份文件可读且 `PRAGMA integrity_check == ok`；源库未被修改（备份后 F6 仍等于 `v1Baseline`）。
3. 恢复预演：`Restore(ctx, backupPath, restorePath, SchemaVersionRange{Min:1, Max:2})`（`restore.go:60`）→ 断言 `RestoreInfo.SchemaVersion==1`、`SHA256`/`SizeBytes` 与备份一致；打开 restored 库校验 `PRAGMA integrity_check == ok`、表/索引/触发器定义与 schema 版本一致、逐表行与 `v1Baseline` 相同（复用 `backup_restore_test.go:190/927` 的比较思路）；恢复目标已存在时 `Restore` 拒绝（`ErrRestoreTargetExists`）。
4. 失败前置（可选子测试）：备份目标已存在/备份目录缺失 → `MigrateWithBackup` 报错且 `no migrations were applied`、库仍 001（复用 `migrate_backup_test.go:81-128` 模式）。

#### Step 2：应用 001→002 与重复不重复应用

1. 调用 `MigrateWithBackup(ctx, db, fsys001002, backupPath)`（或先 `Backup` 后 `Migrate(ctx, db, fsys001002)`，推荐前者 fail-closed 一体化）。`fsys001002`：授权后为 `EmbeddedMigrations()`；未授权预演为 `fstest.MapFS{"001_initial.sql":…, "002_collection_claim_decisions.sql":…}`（保持 `internal/storage/migrations/` 不变）。
2. 断言迁移成功：
   - `schema_migrations` 行数=2；第 2 行 `version=2`、`name=="collection_claim_decisions"`、`checksum==sha256(002 字节)` 小写 hex、`applied_at` 非空 RFC3339；第 1 行内容与 `v1Baseline` 完全一致；
   - 原 v1 数据逐表/逐行与 `v1Baseline` 相同（002 纯新增表，不得动旧表）；
   - `PRAGMA integrity_check == "ok"`、`PRAGMA foreign_key_check` 无行。
3. **重复运行不重复应用**：
   - 再次 `Migrate(ctx, db, fsys001002)` → 返回 nil（no-op）；`schema_migrations` 仍 2 行、002 的 `applied_at` 不变；
   - 关闭后重新 `Open`（授权后 embedded 002 存在）→ 不重复应用、表/索引/触发器数量不变；
   - `MigrateWithBackup` 在无 pending 时 no-op、**不创建新备份**（`migrate_backup.go:15-16,41-43` 语义）；
   - `OpenWithBackup` 无 pending 时 no-op、不检查备份目录（`open_backup_test.go:124-151`）。
4. 备选入口 `OpenWithBackup`（T-CX-06）：001 合成库 + `backups/` 存在 → 生成 `musiclib-v1-<UTC>.db` 并迁移到 v2；`backups/` 缺失/非目录 → fail closed、库保持 001。

#### Step 3：结构断言（表 / 索引 / 触发器 / FK / CHECK / UNIQUE / append-only）

建议拆为 `TestMigration002SchemaConstraints` 子测试；基础连接用 002 合成库（`openFixtureDB` 在授权后即为 v2，或显式跑完 Step 2）。所有断言基于真实 `sqlite_master`/`PRAGMA`/行为 INSERT 验证，不只打字面 SQL：

| 断言类别 | 具体内容 |
| --- | --- |
| **表** | `tableNames` == `expectedTables` + `collection_claim_decisions`（13 表）；`PRAGMA table_info(collection_claim_decisions)` 核对列名/类型/NOT NULL/PK/default（如 `year_mismatch_overridden DEFAULT 0`）；旧 12 表定义与 Step 0 完全一致（可用 `sqlite_master.sql` 逐表比对或 `PRAGMA table_info` 快照） |
| **索引** | 非 `sqlite_%` 索引数 = 14（原 12 + 2）；`sqlite_master` 存在 `ix_collection_claim_decisions_release`（列 `release_id`）与 `ix_collection_claim_decisions_decided`（列 `decided_at`）；UNIQUE 自动索引对应 `collection_item_id`、`claim_id`、`proposal_id` |
| **触发器** | 触发器总数 = **19**（原 16 + 2 append-only + 1 一致性）；名称 `trg_collection_claim_decisions_no_update`、`trg_collection_claim_decisions_no_delete`、`trg_collection_claim_decisions_item_consistency` 存在（后者 `BEFORE INSERT ON collection_claim_decisions`，`WHEN NOT EXISTS (SELECT 1 FROM collection_items ci WHERE ci.id = NEW.collection_item_id AND ci.release_id = NEW.release_id AND ci.kind = NEW.claim_kind)` → `RAISE(ABORT)`）；行为测试：先插入合法审计行 → `UPDATE ... SET notes='x'` 必须失败并含 `collection_claim_decisions is append-only`；`DELETE` 同样失败；行数与字段值不变（模板 `schema_test.go:332-388`）；一致性触发器：SQL 直插 `release_id` 不匹配 / `kind` 不匹配（item physical，audit digital）/ item 不存在 → 全部 ABORT 零行；匹配成功 1 行（T-CX-19）；001 原 16 触发器不受影响 |
| **FK** | `PRAGMA foreign_key_list(collection_claim_decisions)` 核对：`collection_item_id → collection_items(id) ON DELETE RESTRICT`、`release_id → releases(id) ON DELETE RESTRICT`；行为：插入不存在 `collection_item_id` 或不存在 `release_id` 必须失败（`FOREIGN KEY constraint failed`）；删除被审计引用的 item/release 必须失败（RESTRICT）；`PRAGMA foreign_key_check` 空 |
| **CHECK** | 逐项行为插入（合法基线行 + 单字段破坏）：`request_hash` 长度≠64；`claim_kind` 非 physical/digital；`claim_intent` 非 initial/additional；`existing_count < 0`；`claim_ordinal < 1`；`claim_ordinal != existing_count + 1`（如 existing=0,ordinal=2）；`claim_intent='initial' AND existing_count>0`；`claim_intent='additional' AND existing_count=0`；`release_resolution` 非法值；`edition_evidence_level` 非法值；`year_mismatch_overridden=1` 且 `mismatch_reason` 为 NULL / 空串 / 仅空白；`year_mismatch_overridden=0` 且 `mismatch_reason` 非 NULL；`year_mismatch_overridden` 非 0/1；`trim(decided_by)==''`；`trim(decided_at)==''`；`trim(evidence_json)==''`；`trim(created_at)==''`——全部 `CHECK constraint failed`（其中 `evidence_json` 另含合同 [3] 兜底：非法 JSON 如 `{bad`、非对象 JSON（数组/字符串/数字/null）→ `json_valid(evidence_json)` / `json_type(evidence_json)='object'` CHECK 失败）；合法组合（initial/0/1；additional/1/2；additional/2/3；override=1+非空理由；override=0+NULL 理由）插入成功 |
| **UNIQUE** | 重复 `collection_item_id` 失败（`UNIQUE constraint failed`）；重复 `claim_id` 失败；重复 `proposal_id` 失败；合法：不同 item/claim/proposal 多行共存、同 release_id 多行共存（一条 Release 多件收藏/多 kind 合法）、`collection_item_id` 唯一但 `release_id` 非唯一 |
| **append-only 与旧数据** | 同触发器行为测试 + 对既有 `source_metadata`/`identity_decisions` 的旧 append-only 行为无回归（原 16 触发器仍在）；Step 2 后旧表数据无变化 |

#### Step 4：失败注入回滚（保持 001）

1. **DDL/语句中途失败**：构造 `bad002` fixture（例如先 `CREATE TABLE collection_claim_decisions (...)` 成功，再 `CREATE INDEX ... 引用不存在列` 或 `INSERT INTO missing_table` 失败——模板 `migrate_backup_test.go:24-28 badMigration002`），用 `MigrateWithBackup` 应用于 001 合成库 → 断言：
   - 返回错误，含 `migration failed after verified backup`/`apply migration 2` 上下文；
   - 库**保持 001**：`schema_migrations` 1 行（version=1）、`tableNames` 仍 12 表、无 `collection_claim_decisions`、触发器 16/索引 12、旧数据与 `v1Baseline` 逐行一致；`integrity_check=ok`；
   - 迁移前备份存在且可 `Restore` 回 v1（验证后可用）；库连接池仍可用，随后用正确 002 重试成功。
2. **列约束/建表失败**：如 `bad002` 在 `CREATE TABLE` 缺必填 CHECK/约束导致后续 DML 失败同样回滚（以上任一）。
3. **ROLLBACK 失败**：复用 `migrationRollbackHook` 注入（`migrate_test.go:285-338`）→ 连接被丢弃、错误含 `connection discarded`，SQLite 连接关闭时回滚，表仍无 002；同 pool 修正后可迁移。
4. **COMMIT 结果未知（fail-closed）**：用 `migrationCommitHook`（`migrate.go:259-262`，测试串行）在 002 批次上注入：
   - a) 提交错误且验证为**前态**（hook 返回错误，未真 COMMIT）：`Migrate` 返回包装 commit 错误、错误文案含 `verified database remains at its pre-migration state`；库 001；清除 hook 后重试成功；`assertV1DataUnchanged` 等价断言；
   - b) 提交错误但实际已落盘（hook 内真 COMMIT 再返回错误）：`Migrate` 重新读取验证目标态并返回 nil；`schema_migrations` 2 行，不重复应用；
   - c) 提交错误且无法验证（hook 内关闭 db 或破坏校验查询）：返回 `errors.Is(err, ErrMigrationOutcomeUnknown)`，文案含 `reopen the database and verify its schema version or restore the pre-migration backup`；**fail-closed：不自动重试**；演练处置流程（文档化/测试断言检查步骤）：重新打开集群/库检查 `schema_migrations` 版本：v2 且 `integrity_check=ok` → 可继续；v1 → 重试迁移或恢复备份；两者皆非/无法打开 → 不继续写业务，改用迁移前可信备份 `Restore` 到新路径并验证（需 Owner/人工批准；`Restore` 只写新路径、不覆盖原库；由人工确认后替换）。
   - 模板：`migrate_test.go:343-467` 的四个子测试。

#### Step 5：恢复 / 补偿迁移（003）演练边界

- **恢复演练（已含于 Step 1/Step 4）**：迁移失败/未知后，以迁移前备份 `Restore(ctx, backupPath, newPath, SchemaVersionRange{Min:1, Max:2})` 恢复为新文件并验证完整性/版本 v1/数据与 `v1Baseline` 一致；恢复后再次用正确 002 迁移可到 v2 且数据完整（`schema_migrations` 2 行）。生产路径中"替换现库"属 Owner 人工操作，不写自动逻辑；本演练只在 `t.TempDir()`。
- **迁移后撤销两条批准路径**（任务卡 §6.3）：
  1. 恢复迁移前备份：会丢失 002 之后的业务写入（测试中可明确断言：在 002 库写入 claim 后再 Restore v1 备份 → 新恢复库无 claim 行、无 `collection_claim_decisions` 表；用于文档化代价，非自动行为）；
  2. 追加前向补偿迁移 `003_...sql`（如删除新表/索引/触发器）：**仅在 Owner 批准 DDL 与实现后**才编写与演练；forward-only、同样先备份、独立复审。演练设计（T-CX-16）：`fstest.MapFS` 合成 002+003 → 备份 v2 → 应用 003 → 断言 `schema_migrations` 3 行、`collection_claim_decisions` 表/索引/触发器全部消失（注意表删除会自动删除其索引/触发器，若 003 显式 DROP 需按安全顺序且幂等/存在性处理，具体 DDL 待批准）、001 表/数据/原有 16 触发器/12 索引完整、`integrity_check=ok`；003 失败注入回滚保持 002。**当前不编写任何 003 文件，不放入 `migrations/`。** 另（v0.2 决策记录）：003 前向补偿迁移仅为**未来需单独审批的选项**，**不承诺无损撤销**（恢复 v1 备份会丢失 002 之后写入）。
- **边界**：本轮不提供自动 DOWN、不提供自动替换库、不对真实库执行任何恢复。

### 5.3 演练命令草案（仅草案；当前无可运行测试，不执行写库）

> 说明：以下命令在**实现授权后**、测试文件落地后执行；所有库路径由 `t.TempDir()` 在测试内创建；**禁止**把 `--db` 指向真实音乐/收藏库；不要为迁移演练设置 `MUSICLIB_TEST_ALBUM`（迁移测试不依赖真实专辑）。

```bash
# 0) 基线门禁（当前 main 已验证可过）
go test ./... -count=1

# 1) 只跑 001→002 合成库迁移结构/约束/备份恢复/失败注入演练
CGO_ENABLED=1 go test ./internal/storage -run 'TestMigration002' -count=1 -v

# 2) 竞态下跑迁移并发/提交未知/幂等并发用例（按需缩小 -run）
CGO_ENABLED=1 go test ./internal/storage -run 'TestMigration002|TestMigrateConcurrent' -count=1 -race

# 3) R-003b claim storage 事务/幂等/并发/故障注入
CGO_ENABLED=1 go test ./internal/storage -run 'TestClaim' -count=1 -v

# 4) claim CLI 端到端（合成专辑/目录库，不需要 ffprobe/MUSICLIB_TEST_ALBUM）
CGO_ENABLED=1 go test ./internal/app -run 'TestClaim' -count=1 -v

# 5) 关键并发/幂等/重放 100 次
CGO_ENABLED=1 go test ./internal/storage -run 'TestClaimConcurrent|TestClaimReplay|TestClaimAnotherCopy' -count=100
CGO_ENABLED=1 go test ./internal/app -run 'TestClaimConcurrentSameProposal' -count=100

# 6) 全量门禁（按任务卡 §8）
gofmt -l .
go vet ./...
go test ./... -count=1 -v
CGO_ENABLED=1 go test ./... -count=1 -race
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./...
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./...
```

- 临时测试库路径统一 `<t.TempDir()>/catalog.db`（测试进程退出自动清理；测试内 assert 仓库工作区无 `.db/.wal/.shm` 生成，提交前 `git status --short` 必须干净）。
- 若需要人工检查合成库产物（不推荐、不得落仓库）：只在系统临时目录/scratch 外置路径执行并事后删除；本方案默认全部由 `go test` 的 `t.TempDir()` 管理。
- 授权前：上述命令中 `TestMigration002*`/`TestClaim*` 尚不存在，**不得为了"先跑通"而创建 002 迁移文件、`--collect` 分支或测试代码**；任何这类动作都越过停止边界（§6）。

---

## 6. 停止边界、BLOCKED 标记与需 Owner 决定事项

### 6.1 硬停止边界（本任务未做，授权前也不得做）

- 不实现 `--collect` / `--another-copy` / `--new-release` / `--confirm-year-mismatch` / `--mismatch-reason` / 可选收藏字段的 CLI 或业务逻辑（`internal/app`、`internal/core`、`internal/storage` 均不改）。
- 不把 `docs/design/proposed-sql/002_collection_claim_decisions.sql` 复制/放入 `internal/storage/migrations/`，不新增 003 文件，不修改 001。
- 不在任何真实数据库/真实音乐目录/真实收藏库执行查询写入或迁移；不在仓库内产生 `.db/.wal/.shm`。
- 本任务（v0.2）**只修改 `docs/design/R-003b-TEST-PREP.md` 一个文件**；不改其他文件/代码/测试/配置；不执行迁移、不生成 `.db/.wal/.shm`；不 push、不开 PR、不合并、不发邮件。
- 授权后实施测试时也必须遵守：测试只用 `t.TempDir()` 合成库与合成专辑/替身，默认 `go test` 不依赖 `MUSICLIB_TEST_ALBUM`/真实 ffprobe，不访问真实音乐目录（真实专辑 env-gated 仅可选只读烟雾，未设 env 即 skip）。

### 6.2 矩阵"当前状态"中的 BLOCKED 与前提

- T-C01–T-C31（T-C01–T-C26 原表 + T-C27–T-C31 经 §2.0 映射到 T-CX-19～T-CX-28）**在 main 基线尚未实现（v0.2 冻结时标注 BLOCKED）；Miro 21:55 已批准 D4（R-003b 实现 + 仅合成/测试库演练），由独立实现 PR 落地**：
  - 缺少实现前置：无 `--collect` 等参数与 claim 规划/摘要；无 `collection_claim`/`proposal/v2` 哈希；无 `collection_claim_decisions` 表与仓储/审计写入；无 claim 事务与计数复核；**无 `ErrIdempotencyOutcomeUnknown` 及 `RunIdempotent` commit 结果复核**（`main` 仅 `ErrMigrationOutcomeUnknown`，合同 [2] 为拟议）；无 `idempotencyCommitHook` seam；`main` 无审计一致性触发器/存储层回读校验（合同 [1]；ML-A-R1/PR #21 已拟议最小 SQL Diff，未合并）；`evidence_json` 无 `json_valid/json_type` CHECK 与结构体校验（合同 [3]；PR #21 已拟议 CHECK）；`archive_root` 未解耦（合同 [4]）；年份退出码 2/4 与 `decided_by`/UTC RFC3339 未冻结（合同 [5]）。
- 其中 T-C23 的"结构/约束 SQL 文本"已存在于待审 `docs/design/proposed-sql/002_collection_claim_decisions.sql`，但仍不得放入 `migrations/` 或执行；其测试代码同样属"实现授权后"。
- 现有 R-003a 行为（v1 提案/零写入）在 `main` 已实现且基线测试全绿；T-C22 的"保护性回归"部分可在实现 v2 后直接验证，不构成当前阻塞。

### 6.3 需 Owner 决定 / 可能阻塞测试定稿的事项

| # | 事项 | 影响用例 | 状态（v0.2）与结论（已定 / 仍待定） |
| --- | --- | --- | --- |
| 1 | 幂等键选 `claim_id` 还是 `proposal_id`；`scope` 是否固定 `r003b.claim` | T-C03/T-C04/T-C12/T-CX-03 | **已定（D2）**：`key=claim_id`、`scope="r003b.claim"`、`request_hash=提案哈希`；`proposal_id` 保留 UNIQUE；参数命名按 D1 保留；测试固定（T-CX-03） |
| 2 | `plan --collect` 可省略 `--archive-root` 时 `apply` 是否仍做归档根/目标冲突/源文件校验 | T-C01/T-C24/T-CX-08/T-CX-24/T-CX-25 | **已定（合同 [4]）**：`plan --collect` 可省略 `--archive-root`（省略不计算归档预览/冲突；提供则按 `ListArchiveEntries` 预览；缺失根警告不创建、不影响 plan 成功）；`apply(claim)` 始终校验源 SHA-256 + 提案完整性/状态/确认哈希 + `ValidateRelativeTarget`，仅 `archive_root` 非空时检查归档根存在/可读与目标冲突（缺失/冲突→exit 4 沿用文案）；空则跳过并摘要明示「未提供归档根：跳过归档目标冲突检查（仅登记收藏账本，不复制文件）」；R-003a v1 路径不变（仍要求 `archive_root` 非空，空→4） |
| 3 | 年份不一致缺 `--confirm-year-mismatch`/`--mismatch-reason` 的退出码 | T-C21/T-CX-01/T-CX-26 | **已定（合同 [5]）**：缺 `--confirm-year-mismatch`、缺/空白 `--mismatch-reason`、或 `--mismatch-reason` 未与 `--confirm-year-mismatch` 同用 → plan exit 2（零写入、不落 `--out`）；apply 阶段哈希/目录状态/年份证据与快照冲突或覆盖标记与证据不一致 → exit 4 零写入 |
| 4 | `edition_evidence_level` 与路径映射 | T-C01/T-C18/T-C20/T-C21/T-CX-04/T-CX-22 | **已定（合同 [3]）**：`existing_confirmed` 自动本地证据匹配→`local_evidence_consistent`（`selection_mode=auto_matched`）；`--choose-release` 选 confirmed→`human_selected_candidate`（`human_selected_confirmed`）；`existing_pending`→`human_selected_pending`；`new_pending`→`new_local_pending`（`new_local`） |
| 5 | `evidence_json` 最小键集/路径脱敏/合法 JSON 校验 | T-CX-04/T-CX-22/T-CX-23 | **已定（合同 [3]）**：evidence/v1 最小必填顶层键 10 个（§2 T-CX-04 列出）；storage 结构体校验先行（拒绝缺键/未知键/非法枚举/超长）+ SQL `CHECK (json_valid(evidence_json) AND json_type(evidence_json)='object')` 兜底；路径脱敏（禁绝对路径/`/home` 目录/完整专辑路径/归档根；只存 `album_basename` 与 `file_name`，不含 `/` 或 `..`） |
| 6 | `decided_by` 固定 `"owner-cli"` 与 UTC RFC3339 时间 | T-CX-04/T-CX-27 | **已定（合同 [5]）**：`decided_by` 首版固定字面量 `"owner-cli"`（不记 OS 用户）；`decided_at`/`created_at` = UTC RFC3339（秒精度） |
| 7 | 003 补偿迁移是否作为正式撤销路径，以及其 DDL/顺序 | T-C23/T-CX-16 | **仍待定（不承诺）**：003 仅为未来需单独审批的恢复选项，**不承诺无损撤销**（恢复 v1 备份会丢失 002 后写入）；如需 003，须独立 DDL 提案 + 独立复审 + 演练；当前不编写、不放入 `migrations/` |
| 8 | 002 DDL 最终文本与 R-003b 实现授权 | 所有用例 | **仍待定**：D3 002 SQL 待本次审计一致性与 `evidence_json` 合同关闭后最终确认（最小 SQL Diff 已由 ML-A-R1 在 PR #21 拟议：+`trg_collection_claim_decisions_item_consistency`、`evidence_json` CHECK 改为 `json_valid AND json_type='object'`；落地后表 13/索引 14/触发器 19）；D4 R-003b 实现与迁移 002 仍未授权，ML-D 保持 blocked，真实目录库迁移另行批准；授权后按 §1–§5 落测试 |

### 6.4 已定决策记录（D1–D5 与 003；Miro 2026-12-26 21:29 ML-A 整改卡）

| 编号 | 已定决策 | 对测试准备的约束 |
| --- | --- | --- |
| D1 | 参数命名按现任务卡保留（`--collect`/`--another-copy`/`--new-release`/`--confirm-year-mismatch`/`--mismatch-reason`/`--choose-release`/`--acquisition-channel`/`--acquired-on`/`--notes` 等） | T-CX-01/T-CX-13/T-C25 参数名与互斥矩阵以此为准，不新增/不改名 |
| D2 | 幂等键 `claim_id`、`scope="r003b.claim"`；`proposal_id` 保留 UNIQUE | T-C03/T-C04/T-C12/T-CX-03 固定断言（`idempotency_keys(scope,key)` 主键；审计 `proposal_id` 列 UNIQUE） |
| D3 | 002 SQL 待审计一致性与 `evidence_json` 合同关闭后最终确认（本次整改给出最小 SQL Diff：新增 1 个一致性触发器 + `evidence_json` 的 `json_valid`/`json_type='object'` CHECK；不改 001/既有表） | T-C23/T-CX-05/T-CX-06/T-CX-07/T-CX-19/T-CX-22 结构断言按 表 13 / 索引 14 / 触发器 19 编写，最终以批准文本为准 |
| D4 | R-003b 编码与迁移 002 仍未授权；ML-D 保持 blocked；真实目录库迁移另行批准；实现与迁移待最终复审后决定 | 全部 T-C/T-CX 仍 BLOCKED；本文件不改代码/测试/迁移，不把 002 放入 `migrations/` |
| D5 | 首版 digital claim 只登记独立拥有事实 ≠ 数字副本/备份；新建 pending Release 不自动去重合并且摘要必须提示可能同名待确认记录 | T-C02/T-C20/T-CX-22 断言与摘要文案；不因 digital claim 创建任何文件/副本/备份表行 |
| 003 | 003 前向补偿迁移仅为未来需单独审批的恢复选项，不承诺无损撤销 | T-CX-16 保持「待 003 DDL 单独批准后才落地」；当前不编写 003 文件 |

### 6.5 覆盖与交付核对

- **T-C01–T-C31**：T-C01–T-C26 原表 **26/26 保持**（§1 逐号列出，无漏号/改号）；T-C27–T-C31 按 §2.0 映射到 T-CX-19/T-CX-20、T-CX-21、T-CX-22/T-CX-23/T-CX-27、T-CX-24/T-CX-25、T-CX-28（任务卡 v0.2/v0.3 §7.1 逐项有落点）。
- **缺失用例**：§2 共 **28 项**（T-CX-01～T-CX-28；v0.2 新增 T-CX-19～T-CX-27 共 9 项，v0.3 新增 T-CX-28 对应 T-C31）。
- **5 项整改合同落点核对**：[1] 审计一致性 → T-CX-19/T-CX-20 + T-C23 + §4.2 E + §5；[2] 未知提交结果（拟议）→ T-C16/T-CX-09/T-CX-21 + §4.2 D；[3] evidence_json → T-CX-04/T-CX-22/T-CX-23 + T-C23；[4] 收藏与归档解耦 → T-CX-08/T-CX-24/T-CX-25 + T-C01/T-C22/T-C24；[5] 退出码与时间 → T-C21/T-CX-01/T-CX-26/T-CX-27；[6] 计数与决策 → §0、§6.3、§6.4。
- **关键 fixture/替身需求**：F1 合成专辑目录 + `stubProber`/`fakeProber`；F2 合成目录库 helper（`seedClaimCatalog`，支持 confirmed/pending/预置 k/年份差异）；F3 合成 001/002 库（`fstest.MapFS` 或授权后 embedded 002）+ 全表快照/FK/CHECK 断言；F4 `DBTX` 失败包装 + 拟增未导出 `idempotencyCommitHook`（测试串行、不并行）；F5 子进程崩溃 helper（DEV-005 T1 模式）；F6 全表行/文件树快照；F7 真实专辑 `MUSICLIB_TEST_ALBUM` 仅可选不默认；F8 `writeFakeProbe` 仅在适配器层错误测试使用。核心 26 项**均不要求**真实专辑/真实 ffprobe。
- **当前无法执行任何 T-C 新测试的原因**：全部需先有 R-003b 实现与 002 迁移入 `migrations/`（授权范围）；本文件仅测试准备设计，未新增任何测试文件/迁移/数据库文件。
- **仍待 Owner 决定（v0.2.1 结论后）**：D3 002 DDL 最终文本（一致性触发器 + `evidence_json` CHECK；ML-A-R1/PR #21 已给出最小 Diff）；D4 R-003b 实现与迁移 002 授权（未授权）；003 是否作为未来恢复选项（仅为未来单独审批选项，不承诺无损撤销）。T-C27–T-C30 编号映射已在 §2.0 完成。
