# DEV-005｜SQLite 备份恢复与故障注入（存储安全验证）

- **任务编号**：DEV-005
- **负责 Profile**：worker（DeepSeek V4.1 Flash）
- **状态**：**Done**（2026-12-26 PR #1 已合并，merge commit `ecbcfc6f00e6e23bf04a5bde2ba623d5e78429e0`；记录见文末）
- **依据**：Miro Yang 邮件 2026-12-26 10:52《MusicLib DEV-005｜SQLite 备份恢复与故障注入任务指令》。
- **前置**：DEV-004 已 Done（实现 commit 7a4744a，Leader 评审 fb5c2f6）。
- **设计基线**：DEV-003-SQLITE §2/§4.3–4.7（已批准）；DEV-004 报告。冲突时停止报告，不得自行改设计。
- **完成后状态**：Awaiting Owner/Copilot Review（不是 Done）；停止，等待 Owner 触发外部评审，**不得自动进入 DEV-006**。

## 目标与范围

在现有 storage 最小切片上实现**可验证的备份、受控恢复与故障注入保障**。全部测试用合成 fixture＋`t.TempDir()`。

**不在范围**：重做已批准 DDL；业务服务（ArtistService 等）；CLI/API/adapters 改动；真实音乐文件与真实收藏库；备份保留/自动清理策略的实现（见 Owner 门槛）；原地覆盖恢复（见 Owner 门槛）。

## T1–T5 对应关系（邮件要求：以已批准文档为准）

已批准 T1–T5 定义在 SQLITE §4.7（幂等故障注入）。邮件五场景映射如下，报告须含此表：

| 邮件场景 | 对应已批准定义 | 本卡测试 |
| --- | --- | --- |
| 事务中断 | T1 提交前崩溃、T2 业务约束失败回滚 | T1/T2（存储层幂等事务） |
| 重复执行 | T3 并发同键同摘要、T4 同键不同摘要、T5 跨重启重放 | T3/T4/T5 |
| 迁移 SQL 失败 | §2/§4.3 迁移失败回滚（DEV-004 已测基础回滚） | B2：有备份交互的迁移失败 |
| 备份失败 | 邮件新增（§4.5 迁移前快照的 fail-closed 要求） | B1 |
| 恢复校验失败 | 邮件新增（§4.4 恢复必须演练验证） | B3 |

B1–B3 为本卡新增场景编号，避免与已批准 T1–T5 混淆。

## A 部分：立即执行（不依赖未批准决策）

### A1. 一致性备份机制（§4.4）

- `Backup` 用 `VACUUM INTO`（在线一致性快照，WAL 安全）；**禁止**直接复制使用中的 .db 文件冒充快照。
- 目标路径由调用方显式传入；目标已存在 → 明确报错，**绝不覆盖**。
- 提供命名工具函数，满足 §4.4"含 schema_version 与时间戳"（如 `musiclib-v1-20261226T105200Z.db`）；目录策略不在本卡冻结（Owner 门槛 D1）。
- 备份后立即验证：可打开、`PRAGMA integrity_check=ok`、schema 与源库一致、各表行数/内容与源库一致；返回元数据（路径、schema_version、文件 SHA-256、大小）。验证失败 → 报错，不得宣称备份成功。

### A2. 迁移前安全快照，fail-closed（§4.5）

- 提供显式备份路径的迁移入口（如 `MigrateWithBackup(ctx, db, fsys, backupPath)`）：
  - 有待应用迁移 → 先备份并验证 → 成功后才执行迁移；
  - **备份失败 → 不得执行任何迁移**，库保持原状，错误清晰；
  - 迁移失败 → 原库保持迁移前状态（DEV-004 回滚语义），备份文件完好；
  - 无待应用迁移 → no-op，不产生新备份（幂等）。
- 默认目录的自动快照接线待 D1 批准后另卡/补充，不在本卡硬编码任何默认路径。

### A3. 受控恢复＋验证（§4.4；邮件第 2/5 条）

- 恢复 = 从一致性备份文件恢复到**新路径**（VACUUM INTO 产物是独立一致库，可文件复制）＋全面验证：
  - 可打开；`integrity_check=ok`；
  - 版本兼容：备份 schema_version 在应用支持区间内（过新/过旧明确报错）；
  - schema 一致（表/索引/触发器定义）；数据一致（逐表行数＋内容比对，不只比行数）。
- **不得以文件存在代替恢复成功**；验证任一步失败 → 明确失败报告，目标不得被宣称为可用。
- 目标路径已存在 → 报错，绝不覆盖。**原地覆盖原库的恢复不在本卡实现**（Owner 门槛 D3，邮件要求逐次 Owner 批准）。
- 损坏备份（字节截断/篡改）→ 恢复验证必须失败（B3 反例）。

### A4. 存储层幂等事务助手（§4.7 伪代码落地，ADR-010）

- 通用助手（scope/key/request_hash＋调用方写入回调），实现：初查→重放/CONFLICT；`BEGIN IMMEDIATE`；锁内复查；业务行＋幂等行同事务；失败整体 ROLLBACK。
- 哨兵错误：`ErrIdempotencyConflict`；重放返回缓存 response_json＋replayed 标记。
- **边界**：这是持久层机制，不是业务服务——请求校验/响应构造留给调用方（测试用合成回调）；不建 ArtistService 等，不改 cmd/core/adapters。

### A5. 故障注入测试（真实正反例断言）

- **T1** 提交前崩溃：业务 INSERT 后、COMMIT 前注入 ROLLBACK＋连接关闭（或子进程退出），重开库验证业务行与幂等行皆无 → 重试恰好 1 件。
- **T2** 约束失败：注入 FK/CHECK 失败 → ROLLBACK → 无幂等行 → 修正后重试成功。
- **T3** 并发同键同摘要：两 goroutine → 恰好 1 件，响应一致（其一 replayed）。
- **T4** 同键不同摘要：第二次 → CONFLICT，不新建。
- **T5** 跨重启重放：写入→关键重开→同键同摘要 → 缓存响应，不新建。
- **B1** 备份失败（如目标路径已存在/不可写）→ 迁移未执行、库原状、错误明确；正例：备份成功→迁移执行。
- **B2** 迁移 SQL 失败（注入坏迁移 fixture）→ 原库保持迁移前状态、备份完好且可独立打开验证。
- **B3** 恢复校验失败（损坏/版本不符备份）→ 明确失败、不宣称成功；正例：完好备份恢复到新路径后 schema/data 全一致。
- 每项正例＋反例成对；失败后都要验证库/文件实际状态，不只断言 error 非 nil。

### A6. 幂等与错误报告

- 重复运行：同库多次 Open/MigrateWithBackup 行为稳定（无待迁移→no-op）；备份目标冲突→稳定明确错误；恢复验证可重复执行结论一致。

## B 部分：Owner 审批门槛（列出方案，不得自行冻结）

> **Owner 批准记录（2026-12-26，Telegram，Miro）**：D1 = DB 同级 `backups/` 子目录；D2 = 全部保留、不自动删除。D3 维持邮件要求（原地覆盖恢复逐次 Owner 批准，本卡不实现）。D4 = 暂不落盘 sidecar，校验值在返回元数据/报告中标明（Leader 低风险决定）。默认目录自动快照接线在 A 部分评审通过后以小型补充任务落地（DEV-005a），避免与当前 Worker 改同一批文件。

- **D1 备份目录与命名细节**：✅ 已批准——DB 同级 `backups/` 子目录；命名含 schema_version＋时间戳（§4.4 已批准要素）。
- **D2 保留与清理策略**：✅ 已批准——全部保留、不自动删除；任何未来清理策略须另经 Owner 批准。本卡不实现任何自动删除。
- **D3 原地覆盖恢复**：邮件要求逐次 Owner 批准；本卡只做恢复到新路径。
- **D4 校验元数据落盘形式**：暂不做 sidecar 文件；SHA-256 在 Backup 返回元数据与报告中标明。
- Q2/Q4/Q5/Q7 仍未决：本卡 A 部分不依赖其任何具体选择（DDL 已按 UUID TEXT 落地、files 表未建、驱动已按 Owner 指示 pin、无 merge/split）。若实现中发现必须触碰，停止并报告。

## 验收标准（Leader 评审口径）

1. `gofmt -l .` 空；`go vet ./...` 过；`go test ./... -count=1` 全过；T1–T5＋B1–B3 逐条有真实正反例。
2. `CGO_ENABLED=0` linux/amd64 与 arm64 `go build ./...` 成功；产物临时目录不入库。
3. 无新增依赖（go.mod 直接依赖不变）；无 CGo；DDL 零改动（001_initial.sql 不得修改）。
4. cmd/、internal/core/、internal/adapters/ 零改动；仓库无 .db/.wal/.shm；测试库全在 t.TempDir()。
5. 备份/恢复无任何覆盖已存在文件的路径；无自动删除文件的代码。
6. 报告 `docs/reports/DEV-005.md`：修改文件、备份/恢复机制说明、T1–T5 映射表与逐条测试证据、B1–B3 证据、失败场景清单、构建结果、风险、**待批准决策 D1–D4 方案与影响**、本地 commit hash。
7. 完成后本卡状态改 **Awaiting Owner/Copilot Review**，填执行记录；停止，不进入 DEV-006。

## 门禁（全否才可交付）

不访问真实曲库/真实音乐文件 / 不用真实收藏库测试 / 不推送远程 / 不自动合并 / 不引入 CGo 或未批准依赖 / 不改 Core 业务规则与 DDL / 不启动 UI、扫描、外部 API、业务服务 / 不实现自动清理删除 / 不原地覆盖恢复。

## 执行记录（Worker 填写）

- commit hash：`925c2f3adc60e6a949769b340df832767bffb230`（实现：`feat(storage): backup/restore, fail-closed migration backup, idempotent tx (DEV-005 A1-A6)`）；报告与任务卡随单独 docs commit 提交
- 测试命令与结果：`gofmt -l .` 无输出；`go vet ./...` 通过；`go test ./... -count=1` 全过（`cmd/musiclib`、`internal/storage` 1.660s）；`go test ./internal/storage -count=1 -v` 全 PASS；`CGO_ENABLED=0 GOOS=linux GOARCH=amd64/arm64 go build ./...` 均成功（产物在临时/缓存目录，未入库）；仓库无 `.db/.db-wal/.db-shm/.wal/.shm`；`001_initial.sql`、`go.mod/go.sum`、`cmd/`、`internal/core/`、`internal/adapters/` 零改动
- T1–T5 / B1–B3 逐条结果：
  - T1 提交前崩溃 PASS（子进程退出码 42；重开后业务行/幂等行皆 0；重试恰好 1 件，重放不重复）
  - T2 约束失败 PASS（FK 与 CHECK 失败均整体回滚、无幂等行；修正请求后重试成功）
  - T3 并发同键同摘要 PASS（两 goroutine；恰好 1 件、响应一致、恰好 1 次 replayed、回调 1 次）
  - T4 同键不同摘要 PASS（顺序 CONFLICT 不新建；并发不同摘要 1 成功+1 CONFLICT）
  - T5 跨重启重放 PASS（关闭重开两次均返回缓存响应/entity_id，不新建，回调 0 次）
  - B1 备份失败 fail-closed PASS（目标已存在/目录缺失均不执行迁移、库原状；正例已验证备份后迁移执行）
  - B2 迁移 SQL 失败 PASS（原库保持 v1 原状、无残留；备份完好可独立打开/恢复；重跑不覆盖备份）
  - B3 恢复校验失败 PASS（截断/篡改/版本过新 999/版本过旧 1 均明确失败且零结果、目标不可用；正例完好备份恢复新路径 schema/data 全一致）
- 风险与待决事项：D1/D2/D4 已按任务卡记录批准但本卡不实现 B 部分落地（默认 `backups/` 自动快照接线留待 DEV-005a）；D3 原地覆盖恢复仍逐次 Owner 批准、未实现；无 sidecar 时无法检测“语义仍合法”的外部篡改（D4 已知限制）；失败产物按门禁不自动删除需人工处置；并发写者下备份验证可能 fail-closed 报错；未在真实 NAS/SMB/NFS 实测；Q2/Q4/Q5/Q7 未决且本卡未触碰；详见 `docs/reports/DEV-005.md`

## Leader 关键评审记录（2026-12-26）

独立复核（不依赖 Worker 自述）：

1. **门禁复跑**：`gofmt -l .` 空；`go vet ./...` 过；`go test ./... -count=1 -v` → **132 个测试/子测试全 PASS、0 FAIL**（较 DEV-004 新增 51 个）；`CGO_ENABLED=0` amd64/arm64 `go build ./...` 均成功。
2. **范围与红线**：diff 仅 internal/storage＋docs；`001_initial.sql`/go.mod/go.sum/cmd/core/adapters **0 行改动**；仓库无 .db/.wal/.shm；生产代码 grep `os.Remove/RemoveAll/os.Rename/Truncate/O_TRUNC` **零命中**（无删除、无覆盖路径）；恢复复制用 `O_CREATE|O_EXCL` 独占创建，竞态安全。
3. **逐行抽查**：backup.go 验证链完整（只读打开→integrity_check→schema 版本→sqlite_master 逐项比对→逐表全行规范化编码排序 SHA-256，不只比行数）；restore.go 版本区间校验＋双侧 integrity＋全量比对，失败产物保留不删；idempotency.go 与 §4.7 伪代码逐条对应（初查→BEGIN IMMEDIATE→锁内复查→同事务写入→失败整体回滚，defer 兜底）；MigrateWithBackup fail-closed 且无待迁移时 no-op。
4. **测试真实性抽查**：T1 为**真实子进程崩溃**（业务 INSERT 后 os.Exit(42)，无 COMMIT/ROLLBACK/Close），重开验证两表皆空＋重试恰好 1 件＋重放零回调；T3 barrier 同时启动＋回调内 120ms 重叠制造真实竞态，断言恰好 1 件/1 次 replayed；B2 验证原库数据不变＋备份独立 integrity/版本/表/数据＋从该备份实际 Restore 成功＋重跑 fail-closed 且备份 SHA 前后一致。报告映射表与任务卡一致。
5. **migrate.go 重构**（planMigrations/applyPending 抽取）：DEV-004 全部既有测试复跑通过，语义未变。

小瑕疵（非阻塞，DEV-005a 顺手修）：backup.go L52 注释仍写"目录策略待 Owner 批准"，实际 D1 已在 c96f5ef 批准。

结论：**Leader 评审通过**。按 Owner 邮件要求，本卡保持 **Awaiting Owner/Copilot Review**，不标 Done、不进入 DEV-006；等待 Owner 触发外部评审。后续小型任务 DEV-005a：D1 已批准的 `backups/` 默认目录自动快照接线（含同秒命名冲突处理）＋上述注释修正。

## 外部评审交接记录（2026-12-26，依据 Owner 11:08 邮件）

- 交接报告：`docs/reports/DEV-005-HANDOFF.md`（commit `a7663c8`）——完整 commit SHA、Diff 位置、门禁与 47 项关键场景测试实际输出、T1–T5/B1–B3 正反例断言要点、待审问题。
- GitHub remote：`origin = https://github.com/Miro-san/musiclib.git`（原无 remote，新增未覆盖）；gh 账号 Miro-san 认证正常，`git ls-remote` exit 0；远程 PRIVATE、空仓库、无分支/保护规则、无冲突。
- 推送前扫描：全部历史 116 个 blob 逐一检查，密钥/token/音乐文件/数据库/二进制 **0 命中**。
- **尚未 push**（按 Owner 指令待明确授权）；后续按开发分支 + PR 交付，main 不直接日常开发，PR 不自动合并。
- DEV-005a 按 Owner 指令暂缓，等 Copilot 外部评审后再派 Worker；不开始 DEV-006；Q2/Q4/Q5/Q7 不自行冻结。
- **交接邮件已发送并验证**：初版误发至自身邮箱（herr_ven@hotmail.de，11:15/11:16 两封）；经 Owner 纠正后于 11:19 **直接 reply Miro 11:08 来信**，已发送邮件回读确认 To: Miro Yang <miro.yang@wppmedia.com>、Re: 原标题、正文 14.16KiB＋dev005-full.diff 附件 128.99KiB。Mail.Send 授权经设备码流程完成。交接完成，停止等待 Miro 触发 Copilot 评审。

## PR #1 复审修复记录（2026-12-26，依据 Miro 11:43 / 12:02 邮件）

- **外部评审结论**：Changes Requested，两项 P1（P1-1 备份目标覆盖竞态；P1-2 多阶段迁移 002 成功/003 失败停在 v2）。随后 Miro 12:02 邮件批准修复方案：P1-1「先验证临时备份文件，再通过 os.Link 原子发布」；P1-2「批准方案 A：整批迁移同一事务，任一步失败整体回滚」。
- **实施角色**：Worker（DeepSeek V4.1 Flash）实施；Leader 独立复核（并另有独立只读审查，无 Blocker）。
- **修复 commit**：`6286a3d72c609efa3c479d35acb938d07e5a65e6`（`fix(storage): atomic backup publish via temp+verify+link; batch-atomic migrations (DEV-005 PR #1 P1-1/P1-2)`）
- **变更文件**：`internal/storage/backup.go`、`migrate.go`、`migrate_backup.go`、`backup_restore_test.go`、`migrate_test.go`、`migrate_backup_test.go`；文档另提交（`docs/reports/DEV-005.md` §13、`docs/reports/MusicLib_PR-001_Review.md`、`internal/storage/README.md`、本任务卡）。
- **P1-1 实现**：`VACUUM INTO` 写同目录随机临时路径（先确认不存在）→ 只读全量验证 → `os.Link` 原子发布（EEXIST → `ErrBackupTargetExists`）→ 删除临时名；验证/发布/链接失败统一清理临时文件与 `-journal/-wal/-shm`；Lstat 预检降级为快速失败。
- **P1-2 实现**：`applyPending(ctx, db, fsys)` 先只读判断 no-op，有待迁移则专用 conn `BEGIN IMMEDIATE`、锁内重读已应用版本、整批 SQL 与 `schema_migrations` 行单事务提交，失败整体 ROLLBACK；`Migrate` 与 `MigrateWithBackup` 共用。
- **测试证据**：新增/修改 8 个测试/子测试（`TestBackupConcurrentSameTarget`、`TestBackupPublishFailureCleansUp`、`TestBackupVerificationFailureCleansUp`、`TestBackupRefusesExistingTarget`（扩展）、`TestB4MultiMigrationBatchAtomic`×2、`TestMigrationLifecycle` 整批回滚×2、`TestMigrateConcurrentAppliesOnce`，实际计数见报告 §13.3：140 PASS / 0 FAIL）。
- **门禁复跑**：`gofmt -l .` 无输出；`go vet ./...` 通过；`go test ./... -count=1 -v` → 140 PASS / 0 FAIL；并发测试 `-count=5`/`-count=10` 通过；amd64/arm64 `CGO_ENABLED=0 go build ./...` 成功；无 `.db/.wal/.shm`；`001_initial.sql`、`go.mod/go.sum`、`cmd/`、`internal/core/`、`internal/adapters/` 零改动。限制：本机无 C 编译器，`-race` 不可用。
- **门禁例外说明**：原"不实现自动删除文件的代码"与 D2 表述经 Owner/Copilot 批准的 P1-1 修订：唯一删除行为是清理 `Backup` 本次创建的临时快照及伴随文件，不删除已发布备份、恢复产物或调用方已有文件；D2 保留策略不变。
- **状态**：PR #1 保持 OPEN 未合并；DEV-005 保持 Awaiting Owner/Copilot Review；DEV-005a / DEV-006 未启动；等待 Miro 复审后决定是否合并与继续。

## PR #1 第二轮整改记录（P2-1…P2-4，2026-12-26，依据 Miro 12:32 邮件《独立复审结论与合并前整改要求》）

- **复审结论**：Approved with Conditions（核心方案认可，不批准合并），P2-1 临时路径非独占保留；P2-2 发布后清理失败被忽略；P2-3 ROLLBACK 失败连接复用风险；P2-4 COMMIT 错误不得未经核实宣称回滚；另要求 `-race`、硬链接部署前置条件、kill -9/断电如实描述。
- **第二轮修复 commit**：`f08a1238f6c711b10a91aefbe4267692755a9ad3`（`fix(storage): PR #1 round-2 P2-1..P2-4 - private temp dir ownership, CleanupError, connection discard, commit outcome verification`）；第二轮文档 commit 为本记录所在提交（新头）。
- **变更文件**：`backup.go`、`backup_restore_test.go`、`backup_unix_test.go`（新，unix-only）、`migrate.go`、`migrate_backup.go`、`migrate_test.go`、`migrate_backup_test.go`；文档：`docs/reports/DEV-005.md` §14、`docs/reports/MusicLib_PR-001_Review.md` §8、`internal/storage/README.md`、本任务卡。
- **P2-1**：临时快照改为 `os.MkdirTemp(父目录, ".musiclib-backup-*")` 私有 0700 目录（`mkdir` 原子归属），清理仅删该目录内文件 + 删目录；删除随机名 + Lstat 预检方案。测试 `TestBackupPrivateTempDirOwnership`。
- **P2-2**：`BackupInfo.CleanupError` 报告发布后清理失败（返回 nil 错误，备份有效）；失败路径清理错误 Join 进错误；`MigrateWithBackup` 对 CleanupError fail-closed（不迁移、报错、备份保留）。测试 `TestBackupCleanupFailureIsReported`、`TestMigrateWithBackupCleanupFailureBlocksMigration`。
- **非 EEXIST link**：unix 测试 `TestBackupLinkFailureDoesNotPublish`（EACCES 不映射 ErrBackupTargetExists、不产生 dest、恢复后正常）。硬链接支持列为部署前置条件。
- **P2-3**：`discardConn`（conn.Raw → driver.ErrBadConn）丢弃连接，rollback/defer 失败时调用并 Join 错误。测试 `TestMigrationRollbackFailureDiscardsConnection`。
- **P2-4**：新增 `ErrMigrationOutcomeUnknown`；COMMIT 错误后丢弃连接、在 `WithoutCancel`+5s 上下文重读核实（目标→成功；迁移前→错误注明已核实；否则→未知），`commitErr` 以 `%w` 保留。测试 `TestMigrationCommitFailureOutcome` 4 子测试（含 ctx 取消仍核实）。
- **门禁复跑**：`gofmt -l .` 无输出；`go vet ./...` 通过；`go test ./... -count=1 -v` → **150 PASS / 0 FAIL**（第一轮 140，新增 10）；经用户确认安装 gcc 后 `CGO_ENABLED=1 go test ./... -count=1 -race` 通过（另 `-race -count=3` 相关测试通过）；amd64/arm64 `CGO_ENABLED=0 go build ./...` 成功；无 `.db/.wal/.shm`；`001_initial.sql`、`go.mod/go.sum`、`cmd/`、`internal/core/`、`internal/adapters/` 零改动。
- **状态**：PR #1 保持 OPEN 未合并；DEV-005 保持 Awaiting Owner/Copilot Review；DEV-005a / DEV-006 未启动；等待 Miro 复审决定合并与下一阶段。

## 最终结项记录（2026-12-26）

- **复审结论**（Miro 13:03 邮件）：Approved with Conditions；P1-1、P1-2、P2-1…P2-3 关闭；P2-4 附限制接受；5 条剩余限制接受（详见 `docs/reports/DEV-005.md` §15、`docs/reports/MusicLib_PR-001_Review.md` §9）。
- **合并前核对**：`docs/reports/MusicLib_PR-001_MergeChecklist.md`（base `c96f5ef` / head `d363450`、无未审代码、mergeable CLEAN、无 CI、敏感扫描 0、工作区干净；本地分支记账已修正为 `dev/DEV-005 = d363450`、`main = c96f5ef`）。
- **合并**：Owner 指示直接合并（有问题可回退）；PR #1 以 merge commit `ecbcfc6f00e6e23bf04a5bde2ba623d5e78429e0` 合入 main（2026-12-26T05:19:17Z）；`dev/DEV-005` 分支保留；回退办法：`git revert -m 1 ecbcfc6…`。
- **状态**：**Done**；后续 DEV-005a 草案见 `docs/tasks/DEV-005a-BACKUP-WIRING.md`，真实闭环草案见 `docs/design/REAL-LOOP-SLICE.md`（均待确认）；DEV-006 未启动。
