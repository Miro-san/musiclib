# MusicLib 功能状态与真实专辑端到端体验检查清单

- 基准：`main` = `50c3961`（2026-12-26，PR #18 合并后）；本文只盘点当前真实代码、测试、CLI 与文档，**不新增设计承诺、不改 `docs/PRODUCT.md` 基线规则**。
- 状态口径：
  - **已实现且可实际使用**：CLI 可走通（用户能直接执行并看到结果）。
  - **已实现但仅内部/仅测试**：代码与测试存在，但用户在 CLI 上没有入口。
  - **仅设计/草案**：未实现、未授权；文档存在不等于已实现。
  - **未开始（授权暂缓）**：无代码、无实现授权，或仅有路线图。
- 一句话结论：当前用户流程止于「**只读扫描 → 提案 → 中文审阅/人工选版 → `apply` 审批验证/拒绝/取消**」，全程业务零写入；**尚不能写入收藏账本，也无归档复制、标签写入、播放、用户可见的备份校验**。

## 1. 功能状态分类与证据

### 1.1 已实现且可实际使用（CLI 可走通）

| 能力 | 当前状态 | 证据（代码 / 测试 / CLI / 文档） |
| --- | --- | --- |
| CLI 入口 `version` / `--version` / `-h` | 可运行；`plan`、`apply` 已接入；未知命令/参数退 2 | `cmd/musiclib/main.go`、`internal/app/common.go`；`TestRunVersion`、`TestRunUnknownArg`；`go run ./cmd/musiclib version` 输出 `MusicLib dev ...` |
| R-001 只读扫描 + ffprobe 标签探测 + 文件 SHA-256 | `plan` 扫描单个目录（不递归、跳过符号链接、歌词 zip 进 Skipped）；逐文件流式 SHA-256；真实专辑 11 首 m4a + `cover.jpg` | `internal/adapters/localfs/scan.go`、`hash.go`、`internal/adapters/ffprobe/probe.go`、`internal/core/scan.go`；`TestScanAlbumSynthetic`、`TestScanRealAlbumFixture`、`TestHashFileMatchesSHA256AndIsReadOnly`、`TestProbeRealAlbumFirstTrack`；本次实测 `plan` 退 0 |
| R-002 身份识别 + 只读目录查询 + 确定性提案 | 仅用本地标签（不凭文件夹名）匹配 Artist/Release；`--db` 只读查询已有目录库；`request_hash` 绑定全部审阅字段；输出模板、标签白名单预览、冲突、待确认、跳过文件 | `internal/core/proposal.go`、`internal/storage/catalog_read.go`、`readonly.go`、`internal/app/plan.go`；`TestBuildProposalNewCandidatesDeterministic`、`TestBuildProposalReleaseVersionEvidenceRequired`、`TestCatalogLookupArtistMatchesCanonicalAliasAndDisplayPreference`、`TestProposalFromRealAlbumFixture`；`docs/reports/R-002.md` |
| R-003a 中文审阅摘要 + 人工选版 + `apply` 审批验证（零写入） | `plan` 输出中文摘要/`--json`/`--out`；`--choose-release <候选ID>` 无需改音频标签；`apply` 默认 dry-run，`--approve --confirm-hash` 仅验证，`--reject`/`--cancel` 零写入；退出码 0/2/3/4/5 | `internal/app/summary.go`、`plan.go`、`apply.go`、`internal/core/target.go`；`TestApplyDryRunApproveRejectCancelFlow`、`TestPlanChooseReleaseAndApproveWithStubProber`、`TestApplyTamperedProposalRejectedZeroWrites`、`TestPlanOutSymlinkAndSpecialPathProtection`、`TestShellQuoteRoundTripThroughPosixShell`；`docs/reports/R-003a.md` §2–§4；本次实测各状态码一致（见 §3.2） |

### 1.2 已实现但仅内部/仅测试（用户不能直接使用）

| 能力 | 当前状态 | 证据（代码 / 测试 / 合入 / 文档） |
| --- | --- | --- |
| DEV-004 SQLite 最小切片：`Open`/`Migrate`/迁移 001 | `Open` 建库并设置 WAL/FK/busy_timeout 等 PRAGMA；`Migrate` 用 embed.FS、checksum 校验、单事务整批原子、forward-only；`001_initial.sql` 含 **12 表 / 12 索引 / 16 触发器**；**CLI 没有建库/迁移命令** | `internal/storage/db.go`、`migrate.go`、`migrations/001_initial.sql`；`TestMigrationLifecycle`、`TestConnectionPragmas`、`TestCheckConstraints`、`TestB4MultiMigrationBatchAtomic`、`TestMigrationCommitFailureOutcome`；`docs/reports/DEV-004.md` |
| DEV-005 备份/恢复/迁移前备份/幂等事务 | `Backup`（`VACUUM INTO` → 只读全量验证 → `os.Link` 原子发布，不覆盖）；`Restore`（仅新路径 + 全面验证）；`MigrateWithBackup`（备份失败不迁移）；`RunIdempotent`（重放/CONFLICT/同事务）；**无 CLI 入口** | `internal/storage/backup.go`、`restore.go`、`migrate_backup.go`、`idempotency.go`；`TestBackupCreatesVerifiedSnapshot`、`TestRestoreVerifiedCopy`、`TestB1BackupFailureBlocksMigration`、`TestT1CrashBeforeCommit`、`TestT3ConcurrentSameKeySameHash`、`TestT5CrossRestartReplay`；`docs/reports/DEV-005.md`；**已合入**：PR #1，merge `ecbcfc6` |
| DEV-005a 默认 `backups/` 目录接线 | `OpenWithBackup`：有 pending 迁移时先在 `<db目录>/backups/` 生成并验证快照再迁移；目录不存在 fail-closed（不自动创建）；同秒命名冲突重试最多 3 次；`Open` 语义不变；**无 CLI 入口** | `internal/storage/open_backup.go`；11 个 `TestOpenWithBackup*`（如 `TestOpenWithBackupFreshDatabaseBacksUpVersion0ThenMigrates`、`TestOpenWithBackupMissingBackupDirFailsClosed`、`TestOpenWithBackupSameSecondCollisionRetriesNextSecond`）；`docs/reports/DEV-005a.md`；**已合入**：PR #3，merge `4a5d475`，实现 `a80e879` |
| TD-1 / TD-3 架构技术债 | 展示/Shell 从 `internal/core` 迁至 `internal/app`（输出字节不变）；新增递归 Core import 门禁 + fail-closed 自测；无用户功能变化 | `internal/app/summary.go`、`shellquote_test.go`、`internal/architecture/architecture_test.go`；`TestCoreImportBoundaries`、`TestScanCoreImportsFailClosed`；`docs/reports/TD-1-TD-3.md`；**已合入**：PR #16，merge `db171e6` |
| storage 级备份验证 | `Backup`/`Restore` 内部校验 integrity、schema 版本/定义、逐表行数+内容摘要；不提供用户可见校验报告/状态 | `internal/storage/backup.go`（`verifyBackupAgainstSource`、`checkIntegrity`）、`restore.go`（`verifyRestoredCopy`）；`TestRestoreFailsOnCorruptedBackup`、`TestDatabaseStateComparisonDetectsContentAndSchemaMismatch`；`docs/reports/DEV-005.md` §3.1/§3.3 |

### 1.3 仅设计/草案（未实现、未授权）

| 能力 | 当前状态 | 证据（文档 / 代码核实） |
| --- | --- | --- |
| **R-003b 收藏入库**（`collection_items` 写入） | **未实现、未授权**；任务卡为最终待复核稿；CLI `--collect`/`--another-copy`/`--new-release`、`proposal/v2`、`collection_claim` 均仅停留在文档；迁移 002 未放入 migrations、未执行 | `docs/tasks/R-003b-ADD-TO-COLLECTION.md`；`docs/design/R-003b-IMPLEMENTATION-PLAN.md`；`docs/design/proposed-sql/002_collection_claim_decisions.sql`；`docs/PRODUCT.md` §7.1；`docs/ARCHITECTURE.md` §4/§5；`grep --include="*.go"` 检索 `--collect`/`collection_claim`/`proposal/v2` 为 0 命中；`internal/storage/migrations/` 只有 `001_initial.sql` |
| R-004 归档复制（不覆盖/校验/可重试） | 草案·未启动·未授权；`apply` 不复制任何文件；`localfs/archive.go` 只做只读列目录与冲突检查 | `docs/tasks/R-004-SAFE-COPY-ARCHIVE.md`；`docs/design/REAL-LOOP-SLICE.md` S6；`internal/adapters/localfs/archive.go` |
| R-005 标签写入（仅归档副本） | 草案·未启动·未授权；ffprobe 仅只读；无任何写标签实现/依赖；提案中的 `TagWrites` 只是预览 | `docs/tasks/R-005-TAG-WRITE-COPY.md`；`docs/design/REAL-LOOP-SLICE.md` S7；`internal/adapters/ffprobe/probe.go`（只读）；`internal/core/proposal.go`（`TagWrites` 仅拟写值） |
| R-006 易用性复核 | 草案·未启动；依赖 R-001–R-005 完成，需确认后才执行；报告 `docs/reports/REAL-LOOP-E2E.md` 尚不存在 | `docs/tasks/R-006-E2E-USABILITY-REVIEW.md` |
| Slice 3 数字副本 / 文件集 / 存储位置 / File / Provenance | 仅设计：概念与计数规则已入基线，详细 DDL、状态推导与实现未开始；`001_initial.sql` 无这些表 | `docs/PRODUCT.md` §3.1/§3.2/§5；`docs/ARCHITECTURE.md` §5；`docs/design/R-01-R-02-DESIGN-PROPOSAL.md` v0.3 §3/§5；`internal/storage/migrations/001_initial.sql` |
| 用户可见的「数字化 / 备份校验状态」 | 仅规则与概念（已备份/未验证备份、未扫描≠未抓轨、仅有 FLAC≠已备份）；校验记录表、状态推导、展示均未实现 | `docs/PRODUCT.md` §3.1/§3.2；`docs/ARCHITECTURE.md` §5；无对应代码/表/CLI |
| 完整 `Work` / `Recording` / `Track` 领域模型 | DEV-003 设计中 Q1/Q3/Q6 已批准落地为 001 的 P0 表集；其余 Q2/Q4/Q5/Q7 待决；无 works/recordings/tracks 表与服务实现 | `docs/design/DEV-003-DOMAIN.md`、`DEV-003-SQLITE.md`、`DEV-003-REVIEW.md`；`docs/reports/DEV-003R2.md`；`internal/storage/migrations/001_initial.sql` |
| 外部识别源（MusicBrainz / Discogs / AI） | 未实现；第一阶段不联网（Q-E）；仅存在只读 `CatalogReader` 接口与本地 `ffprobe`/`localfs` 适配器 | `docs/design/REAL-LOOP-SLICE.md` Q-E；`internal/adapters/`（仅 `ffprobe`、`localfs`）；`docs/ARCHITECTURE.md` §5 |

### 1.4 未开始（授权暂缓）

| 能力 | 当前状态 | 证据 |
| --- | --- | --- |
| DEV-006 | **暂缓 / 未启动 / 未授权**；仓库内无 DEV-006 任务卡或范围定义，仅在多处文档标注“未授权/暂不启动” | `README.md` 第 5、63 行；`docs/reports/R-003a.md` §7；`docs/reports/DEV-005.md` §15；`docs/tasks/` 无 DEV-006 卡 |
| 播放与播放器适配（Navidrome / Roon / 功放链路） | 未开始；无代码、无任务卡；PRODUCT 列为后续，不提供完成承诺 | `docs/PRODUCT.md` §1.2/§2；`internal/adapters/README.md` |
| PWA / 扫码 / 唱片墙 / 箱与标签（Slice 2）、旧数字曲库 APE+CUE（Slice 5）、AI 淘碟（Slice 6–7） | 未开始，仅在产品路线图分期中 | `docs/PRODUCT.md` §2、§10 |

### 1.5 合入与代码核实（非凭 README 措辞）

- `git merge-base --is-ancestor` 核实均已在当前 `HEAD` 历史内：DEV-004 `7a4744a`；DEV-005 merge `ecbcfc6`（PR #1）；DEV-005a merge `4a5d475`（PR #3，实现 `a80e879`）；R-001 merge `27862ae`（PR #5）；R-002 merge `d0ebbbd`（PR #6）；R-003a merge `6130eb4`（PR #9）；TD-1/TD-3 merge `db171e6`（PR #16）。
- 代码存在：`internal/storage/open_backup.go`、`backup.go`、`restore.go`、`migrate_backup.go`、`idempotency.go`、`internal/architecture/architecture_test.go` 均在当前树中；`internal/storage/migrations/` 仅 `001_initial.sql`。
- `go test ./... -count=1` 本次在 main 基线上重跑：7 个包全部 `ok`（不带 `MUSICLIB_TEST_ALBUM` 时 5 个真实夹具用例按设计 SKIP）。真实夹具测试需设置 `MUSICLIB_TEST_ALBUM=/home/superbrick/music-samples/songdongye-zaixiangxiang`。
- 无 `--collect`/`collection_claim`/`proposal/v2` 代码；`migrations/` 无 002；`docs/design/proposed-sql/002_collection_claim_decisions.sql` 仅为待审文本。**R-003b 不是“即将自动写入”：实现与迁移 002 均未授权。**
- 范围澄清：**扫描 SHA-256** 属于 R-001/R-002（`internal/adapters/localfs/hash.go` 的 `HashFile`/`HashAlbumFiles`，由 CLI `plan` 触发），不是 DEV-005 的备份 SHA-256；**DEV-003** 是设计文档（部分 Q 仍待决），其 P0 DDL 经批准后由 **DEV-004** 落地为 `001_initial.sql`；**DEV-004/005/005a** 均为 storage 库能力，目前没有 CLI 入口（见 §1.2）。

## 2. 用户可用完整闭环（当前止于审批验证，业务零写入）

```text
musiclib plan --dir <专辑目录> [--db <干净目录库>] [--archive-root <归档根>] \
              [--template <模板>] [--choose-release <候选ID>] [--out <新提案.json>] [--json]
musiclib apply --plan <提案.json>                                  # 默认 dry-run
musiclib apply --plan <提案.json> --approve --confirm-hash <hash>  # 仅审批验证（R-003a）
musiclib apply --plan <提案.json> --reject | --cancel              # 拒绝 / 取消（零写入）
```

1. **扫描**：只读读取专辑目录，`ffprobe` 读标签，逐文件计算 SHA-256；不递归子目录、不跟随符号链接。
2. **提案**：本地标签匹配身份/候选（或省略 `--db` 用空目录库，全部为 `new_candidate`）；生成确定性 `proposal/v1`、`request_hash`、目标路径、拟写标签预览、冲突/待确认/跳过清单。
3. **中文审阅 / 人工选版**：摘要列出身份依据、候选（ID/标题/年份/状态）、逐文件 `源 → 目标`、标签原值 → 拟写值、保留标签、冲突、待确认、跳过文件与下一步命令；`--choose-release <候选ID>` 可将歧义选定为某候选（写入选择依据并改变 hash，不需改音频标签）。
4. **审批验证 / 拒绝 / 取消**：`apply` 重算 hash、校验 `status=ready_for_approval`、复核源文件 SHA-256 与实际归档目标无冲突；`--approve` 必须带 `--confirm-hash`；通过后只输出“审批验证通过（R-003a）……零写入”。
5. **唯一落盘**：用户显式 `--out` 新建的提案 JSON（拒绝覆盖已有文件、拒绝写入源专辑目录或目录库/WAL 路径）；**收藏账本、归档目录、源文件、标签均无写入**。

**当前仍没有的能力**：写入 `collection_items`（登记拥有）；归档复制/移动/改名；标签写入；播放；用户可执行的备份/恢复/备份校验；CLI 建库/迁移目录库；按版次确认（pending → confirmed）；数字化/备份状态统计。
**「登记拥有」≠「已抓轨 / 已备份」**：按已批准基线（`docs/PRODUCT.md` §3.1/§3.2），`CollectionItem` 只表示一次独立拥有/取得的事实；未扫描到文件不能断言“从未抓轨”；仅有音频/FLAC 文件不等于已备份；备份完整性以独立副本及校验结果为准；手工登记未扫描数字副本必须标记“未验证”。当前 R-003a 连“登记拥有”动作都尚未实现，`ready_for_approval`/“审批验证通过”**不代表已加入收藏**。

## 3. 真实专辑端到端用户体验检查清单

对象：`/home/superbrick/music-samples/songdongye-zaixiangxiang`（只读夹具：11 首 `.m4a` + `cover.jpg` + `再想想 歌词文件.zip`）。标注三选一：**当前可验证 / 待 R-003b 实现后验证 / 当前不可用**。

| # | 检查项 | 标注 | 检查要点 / 现状与证据 |
| --- | --- | --- | --- |
| 1 | 中文提示是否清楚：摘要各区块 | **当前可验证** | 实测摘要含：提案 ID/状态、`request_hash`、专辑/歌手/年/日期、来源目录、归档根、命名模板、身份识别（依据/候选/人工选择）、汇总计数、逐文件审阅（状态/SHA-256/识别依据/拟写标签/保留标签）、冲突、待确认事项、跳过文件、下一步。代码：`internal/app/summary.go`；`TestRenderPlanSummarySectionsAndDeterminism`。**不足**：部分错误/警告仍为英文（缺归档根 apply 报错、缺 `--db`、flag 解析）；`plan` 在非 `--json` 下对缺失归档根的警告在 stdout 与 stderr 各打一次。 |
| 2 | 中文提示是否清楚：下一步命令与退出码 0/2/3/4/5 | **当前可验证** | 退出码定义见 `internal/app/common.go`：`0` 成功/生成提案（含 needs_review）/dry-run/拒绝/取消/`-h`；`2` 用法或参数错误；`3` 不可应用或需重新确认（缺/错 `--confirm-hash`、needs_review/冲突/空提案）；`4` 提案完整性/源文件/归档根/目标冲突；`5` 运行时/IO（缺 ffprobe、目录库缺失/含 WAL 伴随、扫描失败）。本次用构建的二进制实测 0/2/3/4/5（见 §3.2）；`go run` 会把非零退出码显示为 1 并打印 `exit status N`，验证退出码须用 `go build` 产物。 |
| 3 | 待确认版次（`pending_confirmation`）标注是否显著、不误读为已确认版次 | **当前可验证**（新建/关联待确认版次待 R-003b） | 候选行显示 `状态=待确认（pending_confirmation）`（`releaseStatusCN`），候选标题写明“本地证据不等于已确认版次”；`--choose-release` 选择 pending 候选会被拒退 2，错误含 `pending_confirmation（待确认记录不可被人工选为已确认版次）`；唯一候选为 pending 时保持 `needs_review`、不自动确认（`TestBuildProposalReleaseVersionEvidenceRequired`、`TestBuildProposalChooseReleaseErrors`）。**限制**：无顶部独立“待确认版次”警示块，也无“新建/关联 pending Release”路径（均属 R-003b）；当前真实专辑空目录库下全部为“待新建候选（不自动确认）”，并非 pending 版次。注意 `PRODUCT.md` §3.2 要求“待确认版次”单列、不得计入已确认版次数。 |
| 4 | 重复收藏 / `--another-copy` 的预期提示 | **待 R-003b 实现后验证** | 当前不可用：`plan --collect`/`--another-copy` 均未实现，CLI 传 `--collect` 实测退 2 并报 `flag provided but not defined: -collect`。拟议行为见 `docs/tasks/R-003b-ADD-TO-COLLECTION.md` §2–§4：已有同类收藏且未加 `--another-copy` 退 2；无同类却加 `--another-copy` 退 2；重放同提案返回原 `CollectionItem` ID；过期计数冲突退 4 零写入。**均为任务卡草案，未实现、未授权。** |
| 5 | 实体收藏 vs 数字收藏区别 | **待 R-003b 实现后验证** | 当前不可用：`proposal/v1` 无 `kind` 字段；`--collect physical|digital` 未实现。已批准规则见 `docs/PRODUCT.md` §3.1/§3.2：实体同版两张算两件；实体抓轨不新增独立数字收藏；另购数字版新增 `kind=digital`；复制/备份不增加收藏；`--another-copy` 拟按同 Release+kind 计数（任务卡 §2.1/§7 T-C26）。 |
| 6 | 「登记拥有」≠「已抓轨 / 已备份」的措辞检查 | **当前可验证**（R-003b 文案待 R-003b 后验证） | 当前 R-003a 输出明确“未写入任何内容（数据库/文件/标签均未改动）”“不写数据库、不复制文件、不修改标签”，不出现“已加入收藏/已抓轨/已备份”字样（实测摘要与 `apply` 输出；`apply.go:217,244-245`）。尚无“登记拥有”功能；R-003b 输出文案须按任务卡 §2.2 与 `PRODUCT.md` §3.1 检查（仅登记拥有事实、未复制/未改标签、pending 不称已确认版次、备份状态需独立副本与校验）。 |
| 7 | 零写入真值：`plan`/dry-run/`approve` 后目录库与归档目录不变 | **当前可验证** | 实测（§3.2）：真实专辑空目录库 `plan`（`--out` 到临时目录）→ dry-run → `--approve --confirm-hash` 通过后，归档目录条目始终为 0，仓库无 `.db/.wal/.shm`；`apply` 不 import/不打开目录库（`internal/app/apply.go` 仅依赖 localfs/core）；`plan --db` 用 `OpenReadOnly`（`mode=ro&immutable=1`，拒绝有 `-wal`/`-shm` 的库、缺失不创建）；测试 `TestOpenReadOnlyLeavesDirectoryUntouchedAndWorksInReadOnlyDir`、`TestApplyDryRunApproveRejectCancelFlow`、`TestApplySourceChangedRejectedZeroWrites`、`TestPlanOutSymlinkAndSpecialPathProtection` 断言字节/清单不变。 |
| 8 | 错误路径提示与可复制命令（特殊字符路径 Shell 引用） | **当前可验证** | 缺 `--confirm-hash` → 退 3 并打印带完整 hash 的可复制命令；hash 不符 → 退 3 列出提供值/提案值；提案被改 → 退 4 `request_hash mismatch ... proposal was modified`；缺提案文件 → 退 4；`--out` 已存在 → 退 2 “输出文件已存在（拒绝覆盖）”；缺失归档根 → `plan` 退 0 警告且不创建、`apply` 退 4；缺 `--db`/缺 ffprobe/缺目录 → 退 5 并含提示；特殊字符路径实测输出 POSIX 单引号（`'/.../提案 '\''a b'\'' $c & d/proposal.json'`），`TestShellQuoteRoundTripThroughPosixShell` 逐字节校验；`TestPlanOutSymlinkAndSpecialPathProtection` 覆盖符号链接/特殊路径。 |
| 9 | 首次使用前置：ffprobe 与目录库可用性 | **当前可验证** | `plan` 需要 `ffprobe`（省略/找不到退 5，提示安装或设 `MUSICLIB_FFPROBE`）；`--db` 可省略（空目录库，全部 `new_candidate`）；提供时必须指向**已存在、干净关闭**的目录库（缺失退 5 且不自动创建；存在 `-wal`/`-shm` 拒绝）。**缺口**：CLI 没有建库/迁移命令，普通用户无法仅靠 CLI 从零得到 `catalog.db`；`backups/` 需手工预建。 |
| 10 | 批准后的结果预期（不把 R-003a 当收藏入库） | **当前可验证** | `plan` 摘要下一步写明“本阶段 apply 仅做审批与验证，不写数据库、不复制文件、不修改标签”；`apply --approve` 成功输出“审批验证通过（R-003a）……零写入”。当前不产生收藏件、不生成归档副本、不改标签；用户不应把 `ready_for_approval` 或批准成功理解为“已加入收藏”。 |

### 3.2 本次实测命令与结果（零写入/错误路径）

以下均在临时目录执行，真实专辑只读；使用构建的二进制以看到真实退出码：

```bash
BIN=<临时目录>/musiclib; WORK=<临时目录>/work; CATALOG=<已有干净目录库>
# 没有目录库时：省略下面 --db "$CATALOG" 以及两处 sha256sum/diff 目录库比较
CGO_ENABLED=0 go build -o "$BIN" ./cmd/musiclib
mkdir -p "$WORK/archive-out"
sha256sum "$CATALOG" > "$WORK/db.before"
find "$WORK/archive-out" -mindepth 1 | sort > "$WORK/archive.before"

"$BIN" plan --dir /home/superbrick/music-samples/songdongye-zaixiangxiang \
  --db "$CATALOG" --archive-root "$WORK/archive-out" --out "$WORK/proposal.json"; echo "plan=$?"
"$BIN" apply --plan "$WORK/proposal.json"; echo "dry-run=$?"
HASH=<从 plan 摘要或 proposal.json 复制的 request_hash>
"$BIN" apply --plan "$WORK/proposal.json" --approve --confirm-hash "$HASH"; echo "approve=$?"

sha256sum "$CATALOG" | diff - "$WORK/db.before"                 # 无输出 = 目录库字节未变
find "$WORK/archive-out" -mindepth 1 | sort | diff - "$WORK/archive.before"  # 无输出 = 归档目录未变
```

本次在空目录库（省略 `--db`）下的实测摘要：`plan` 退 0；dry-run 退 0；正确 hash 的 `--approve` 退 0；缺 `--confirm-hash` / 错误 hash 退 3；篡改提案退 4；缺提案文件退 4；`--out` 已存在退 2；缺失归档根时 `plan` 退 0 且警告（stdout+stderr 各一次，不创建目录）、`apply` 退 4；缺 `--db`/缺 ffprobe/缺目录退 5；`--json` 的 stdout 为纯 JSON、归档根警告只走 stderr；全过程 `archive-out` 条目数 0；仓库无 `.db/.wal/.shm`。特殊字符路径测试：`--out` 位于 `提案 'a b' $c & d/` 时，摘要下一步命令对 `--plan` 路径做 POSIX 单引号转义，直接复制可执行。

## 4. 当前缺口 Top 列表（按用户价值排序）

1. **收藏账本写入（R-003b，未实现/未授权）**：做完 `plan`/`approve` 后账本仍无任何 `CollectionItem`，无法回答“我拥有哪些唱片”；`--collect`、`--another-copy`、重复收藏提示、实体/数字区别、pending 版次关联、迁移 002 全部未实现。这是“私人收藏账本”定位的核心断点。
2. **目录库初始化/迁移没有 CLI（DEV-004/005/005a 仅内部）**：`plan --db` 要求已有干净目录库，但 CLI 没有 `init`/`migrate` 命令，也没有备份/恢复/`OpenWithBackup` 入口；真实用户无法只靠 CLI 建立或升级 `catalog.db`。
3. **归档复制（R-004，未授权）**：`apply` 不复制文件，归档目录始终为空；“拟写标签”只是文本预览，无法把专辑真正归档到新路径并校验 SHA-256。
4. **标签写入（R-005，未授权）**：不改副本标签；写标签实现方案/依赖（Q-D）亦未批准。
5. **用户级备份/恢复/校验状态**：备份、恢复、迁移前快照仅在 `internal/storage` 与测试可用；无 CLI；无备份校验记录/“已备份/未验证备份”状态推导（Slice 3 未实现）。
6. **正式版次确认（pending → confirmed）**：R-003b 首版也只登记拥有事实；带证据/理由的版次确认与审计动作未设计落地（`PRODUCT.md` §6.2 只规定方向；R-02 正式确认动作不在 R-003b 范围）。
7. **Slice 3 数字副本/文件集/存储位置/文件**：`Digital Copy`、`Provenance`、`File Set`、`Storage Location`、`File` 的 DDL/实现/统计展示未开始；数字化与备份状态无法由记录推导。
8. **播放/PWA/扫码/唱片墙/外部识别源**：无播放器适配、无 PWA/扫码/箱与标签、无 MusicBrainz/Discogs/AI；`Work`/`Recording` 完整模型仍待决；均属路线图后续或未开始。
9. **易用性小缺口**：11 首摘要偏长且无 `--brief`；部分错误/警告为英文；缺失归档根警告在非 `--json` 下重复输出；`go run` 掩盖真实退出码；未知 `--collect` 仅报 Go flag 英文错误；R-006 端到端易用性验收尚未执行。
10. **歌词策略 D10 与配置 D1–D12 多数待定**：当前歌词 zip 进 Skipped（默认 (a)），内嵌歌词原样保留；无配置文件入口（D1 待定），配置仅 CLI 参数。

---

**维护说明**：本文为状态盘点（docs-only），不改变任何产品规则或授权；功能变化（尤其 R-003b/R-004/R-005/迁移 002）须以各自任务卡授权、代码、测试与报告更新本文。
