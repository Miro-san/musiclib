# R-003b 详细实施方案（草案 v0.2，仅方案·未授权实现）

> **v0.2 修订（按 Miro 19:54 Approved with Changes；最终以 `docs/tasks/R-003b-ADD-TO-COLLECTION.md` 与 `docs/design/proposed-sql/002_collection_claim_decisions.sql` 为准）**
> 1. **取消 `--copy-index N`**：用户不再手工计算序号；改为显式“再加入一份收藏”意图 `--another-copy`，系统内部生成独立 `claim_id`/幂等标识（每份新意图新 `claim_id`/新 `request_hash`）；同一批准请求重放返回原 CollectionItem ID 不新增；有意第二份须重新 plan（`--another-copy`）+ 展示已有数量与本次新增含义 + 再次人工批准；事务内仍复核当前计数==`existing_count_at_plan`（并发/过期冲突退出 4 零写入）。下文涉及 `--copy-index`/`copy_index` 的旧描述作废，统一按任务卡 §2–§4 的 `claim_id`/`claim_intent`/`existing_count_at_plan`/`claim_ordinal` 实现。
> 2. 年份不一致必须额外显式 `--confirm-year-mismatch` 且提供 `--mismatch-reason`（记录理由）；`acquisition_channel`/`acquired_on`/`notes` 首版可选参数；发行版本数可含已关联 pending Release 但必须单列“待确认版次”。
> 3. TD-2 取消 2,000 行强制阈值（行数仅提醒；Slice 3 前评估，有实际问题再小范围重构）；TD-1/TD-3 为 R-003b 编码前置（PR #16 开放待独立复审）。
> 4. 无文件纯元数据认领暂缓（模型不阻断未来）；允许 `--collect` 显式关联既有 pending_confirmation Release（不升级 confirmed）；允许 `--new-release` 并展示与已有候选的区别和风险。

- **状态**：**方案草案 v0.2（未授权实现）**；详细实施任务卡、CLI 示例、测试矩阵与待审 SQL 见 `docs/tasks/R-003b-ADD-TO-COLLECTION.md`、`docs/design/proposed-sql/002_collection_claim_decisions.sql`；R-003b/R-004/R-005/DEV-006 仍未授权
- **范围**：按 v0.3 选项 2——复用现有 `collection_items`，实现“目录实体 + 用户显式‘加入收藏’最小闭环”；**不建** DigitalCopy/FileSet/StorageLocation/File 表；不做文件复制/标签修改/架构重构
- **依据**：`docs/design/R-01-R-02-DESIGN-PROPOSAL.md` v0.3 §5；`docs/design/ARCHITECTURE-PRODUCT-UPDATE-PROPOSAL.md`；`001_initial.sql`；`internal/storage/migrate.go`（forward-only 迁移）；DEV-005 `RunIdempotent`；Miro 19:39 邮件

---

## 1. 目标与明确不做

### 1.1 目标（首版）

1. 用户在人工审阅候选/新建 pending Release 后，显式选择“加入收藏”（physical 或 digital），经 `--approve --confirm-hash` 批准后，**在账本创建 1 条 `collection_items`** 并关联已存在或新建的 Release。
2. 同事务幂等写入：目录复核、必要 Artist/Release/Release_Artists 写入、CollectionItem、append-only 审计行、idempotency 行；失败零写入；未知结果不自动重试。
3. 区分**重复请求重放**与**用户有意取得第二份独立收藏**；有重复收藏确认机制。
4. 新增 append-only 审计表（迁移 `002`，additive；需 Owner 批准后实施）。
5. 现有 R-003a 的 `plan`/`apply` 零写入行为与旧提案验证保持兼容。

### 1.2 明确不做

- 不创建/修改 DigitalCopy、FileSet、StorageLocation、File、备份校验表；不做文件复制/移动/标签写入；不访问真实音乐目录/原始文件写入。
- 不实现“确认版次 / 升级 pending_confirmation”独立动作（R-02 的正式确认留后续 P1/扫码或另行提案；R-003b 只登记拥有事实及版次证据层级）。
- 不实现无文件/纯元数据“手工加入收藏”入口（见 §11 Open Q-1；首版从已扫描专辑提案发起）。
- 不引入第三方依赖、不改 `go.mod`、不改任何现有表结构/列（只新增迁移 002 新表）。
- 不进行 TD-1/TD-3 以外的 TD-2 大规模拆分（TD-1/TD-3 是 R-003b 编码前置小重构，见 §10）。

---

## 2. CLI 交互设计（拟）

### 2.1 命令入口

复用现有命令，不新增独立子命令（降低命令面复杂度）：

- **计划（不写账本）**：
  `musiclib plan --dir <album> --db <catalog.db> [--archive-root <dir>] --template <tpl> --collect physical|digital [--choose-release <id> | --new-release] [--copy-index <N>] [--out <file>] [--json]`
  - `--collect` 缺省：保持 R-003a 原行为（纯归档提案、零写入验证、无 CollectionItem 写入）；所有旧命令与提案兼容。
  - `--collect physical|digital`：在本提案中增加“加入收藏”段；摘要新增独立区块并明确标注“**批准后将写入收藏账本（非零写入）**；仍不复制文件、不改标签”。
  - `--choose-release <id>`：选择既有候选（规则见 §4）。
  - `--new-release`：显式新建本地 pending Release（不可与 `--choose-release` 同时使用）；即使存在候选，也可由人工显式选择新建（摘要显示被忽略的候选与理由）；无候选时默认 `--new-release`。
  - `--copy-index <N>`：有意添加第 N 份同 Release+kind 收藏（见 §5）；省略时默认 1，但目录已有同 Release+kind 的收藏件时必须显式指定 `N = 现有数量 + 1`。
  - `--collect` 时可不再要求归档根（`--archive-root` 可省略；若提供仍按原规则校验）；归档复制行为仍不发生。
  - 首版 `collection_items.acquisition_channel/acquired_on/notes` 暂留 NULL（最小范围；如要命令行可选参数，见 Open Q-5）。
- **应用（dry-run / 审批 / 写入）**：
  `musiclib apply --plan <file>` → 若提案无 `collection_claim`：R-003a 原行为（仅验证、零写入）；
  若提案含 `collection_claim`：dry-run 显示将写入的账本行与校验结果，**不写**；`--approve --confirm-hash <hash>` 才执行 R-003b 幂等事务写入；`--reject`/`--cancel` 零写入。
- **退出码**（沿用）：0 OK；2 用法；3 需人工重新确认（缺 `--confirm-hash`、needs_review 未解决）；4 校验/冲突失败（提案被改、哈希不符、copy-index 过期、目录库状态已变，均零写入）；5 运行时/未知结果（含 `ErrIdempotencyOutcomeUnknown`，不自动重试）。

### 2.2 摘要/输出文案要求

- R-003a 提案（无 claim）继续输出“审批验证通过（R-003a）…不执行数据库写入、文件复制或标签修改（零写入）”。
- R-003b claim 提案摘要必须包含：
  - `将加入收藏：kind=physical|digital；Release=…（来源：existing_confirmed / existing_pending / new_pending）；版次状态（pending_confirmation 时显著标注“版次待确认，仅登记拥有事实，不视为已确认版次”）；`
  - `该 Release 现有同类收藏 k 件；本提案为第 N 件（N=1 时显示“首件”；N>1 显示“有意再次取得，需批准本新提案”）`；
  - `将写入：collection_items 1 行；审计行 1 行；artists/releases/release_artists（若需要）；idempotency 1 行；不改写源文件/不复制文件/不写标签`；
  - Shell 引用使用 `core.ShellQuote`（注意 TD-1 迁移后归属 app，输出保持兼容）。
- `--approve` 成功输出：`审批通过（R-003b）：已写入 CollectionItem <id>（kind=…，Release <id>，状态…）；审计记录 <id>；未复制文件/未改标签`；重放返回 `Replayed：已返回既有结果（CollectionItem <id>）`，不新增行。

---

## 3. 提案结构、哈希与兼容

### 3.1 提案新增字段（可选，仅 `--collect` 时存在）

拟在 `Proposal` 末尾追加以保持旧字段顺序（`omitempty`）：

```json
"collection_claim": {
  "kind": "physical",
  "copy_index": 1,
  "existing_count_at_plan": 0,
  "release_resolution": "existing_confirmed",   // existing_confirmed | existing_pending | new_pending
  "duplicate_confirmation": false,              // copy_index > 1 时 true（摘要明示有意再次取得）
  "source_files_required": true                 // 本提案由已扫描专辑产生；首版 claim 不使用文件复制
}
```

- `collection_claim` 必须参与 `request_hash` 计算；任何 kind/copy_index/release 解析变化都会改变 hash，必须重新批准。
- **Schema 版本**：含 `collection_claim` 的提案写 `schema_version = "proposal/v2"`；不含 claim 的提案保持 `proposal/v1`。`VerifyProposalHash` 接受 v1（R-003a，仅零写入验证）与 v2（R-003b claim）；v2 校验必须覆盖 claim 字段。
- **向后兼容**：追加字段放在结构体末尾 + `omitempty`，并用测试固定 R-003a 现有提案的 hash 计算不因新增字段改变（同一 JSON 重算 hash 一致）；旧 v1 提案在 `apply` 下仍只做 R-003a 验证、零写入。
- 提案继续绑定源文件 SHA-256（R-003a 已有）；claim 仍校验源文件未变更（若未来无文件 claim，另立 schema，不在本版）。

### 3.2 状态判定

- `plan --collect` 时：
  - 无候选或 `--new-release` → 允许形成 ready_for_approval 的 claim 提案（new_pending）；摘要显著标注 pending。
  - 有唯一/已人工选择候选且与本地证据一致 → ready_for_approval（existing_confirmed 或 pending association 视选择）。
  - 多候选未选择、标签缺失/探测失败等 → `needs_review`（exit 3 语义），不能批准 claim；先重新 plan 选择或 `--new-release`。
- `--choose-release` 规则在 `--collect` 下扩展（见 §4），无 `--collect` 时维持 R-003a 原规则。

---

## 4. Pending Release 关联与版次规则

1. **解析优先级**：
   - 有 `--choose-release <id>`：必须是当前候选列表内 ID（现有规则）；若候选 `status='pending_confirmation'`：
     - **无 `--collect`**：保持 R-003a 拒绝；
     - **有 `--collect`**：允许显式选择，`release_resolution='existing_pending'`；Release 保持 `pending_confirmation` 不升级；摘要明确“版次待确认（人工选择的 pending 候选，仅登记拥有事实）”；审计记录 `edition_evidence_level='human_selected_pending'`。
   - `--new-release` 或（无候选且无选择）：在写事务内新建 Artist（若本地 artist 未匹配既有）与 Release：
     - `releases.status='pending_confirmation'`、`title=Album 标签`、`release_year=本地 Date 可解析年否则 0/NULL 按 schema`、`year_precision='unknown'`、`label/catalog_number/barcode/country/format=NULL`、`notes` 标记本地新建来源；`release_artists.credited_name=本地 Artist 标签`；`release_resolution='new_pending'`；
     - 不按标题/年份自动合并到任何既有 Release（包括既有 pending Release）。
   - 候选唯一且本地年份==release_year 且 confirmed → `existing_confirmed`（沿用 R-002/R-003a 规则）；仍须人工批准。
2. **版本不一致**：本地年份与候选年份不一致时，R-002 当前允许人工选择并标注“人工覆盖”；R-003b claim 延续，但摘要明确显示年份差异与覆盖理由字段（若采用额外 `--confirm-year-mismatch` 需 Owner 定，见 Open Q-4）；不静默。
3. **写事务内复核（Miro 16:27/19:39 要求）**：在事务内重新读取目录库：
   - `existing_confirmed`/`existing_pending`：复核 Release ID 仍存在，`status` 与提案 snapshot 一致（若被他人改为不同状态则 fail closed 冲突 → 退出 4、零写入、提示重新 plan）；release 标题/year 与提案快照一致；artist/release_artists 关系未冲突；
   - `new_pending`：按提案内容新建（不复用同名既有 pending Release）；不在事务内做“自动找候选合并”；
   - 复核 copy-index（见 §5）与 kind 合法。
4. 正式版次确认（pending → confirmed）**不在 R-003b 执行**；CollectionItem 可引用 pending_confirmation Release 是模型允许（`release_id NOT NULL` 仅要求引用存在 Release）；是否计入发行版本数属 R-01 计数待拍板项，不阻塞写入。

---

## 5. 重复收藏确认、重放与有意第二份（关键）

- **核心区分**：重复请求重放（同提案重复 apply）≠ 用户有意取得第二份独立收藏（新提案）。
- **规则**：
  1. `plan --collect` 读取目录库统计：已解析 Release 下 `kind` 对应的现有 `collection_items` 数量 `k`（新建 pending release 时 k=0）。
  2. 若 `k == 0`：`--copy-index` 可省略（默认 1）；显式给 1 也允许；>1 报错。
  3. 若 `k > 0`：**必须显式 `--copy-index k+1`**；省略或给其他数字 → plan 退出 2/4（建议 2 用法错误，消息提示“该 Release 已有 k 件 kind 收藏；如确为再次独立取得，请加 --copy-index k+1 重新 plan”）。
  4. `--copy-index k+1` 使提案 `copy_index`/`duplicate_confirmation=true` 变化 → 新 `request_hash` → 新提案、新幂等键；必须重新 `--approve --confirm-hash`。摘要显示“第 N 件（已有 N−1 件），有意再次取得”。
  5. `apply` 在**同一写事务内**重查现有数量（`SELECT COUNT(*)` 按 release_id+kind）必须满足 `current_count == copy_index - 1`；否则冲突退出 4、零写入（需重新 plan）。这防止两人并发或目录库变化导致误建。
  6. 对 physical 与 digital 统一适用（digital 再次取得同样必须新提案+显式 copy-index；physical 同版多件合法但同样显式确认）。
  7. 同一提案重放（网络/重复命令）：`RunIdempotent` 以 `scope='r003b.claim'`、`key=proposal_id`、`request_hash` 命中既有幂等行 → 返回既有结果（`Replayed`），**不新增 CollectionItem/审计**；若同 key 但 request_hash 不同 → 既有幂等冲突错误（fail closed）。
  8. 并发：SQLite 写事务串行化；相同提案并发 → 一个执行、另一个重放同结果；两个都声称 `copy_index=N` 的不同提案 → 后提交者事务内 count 检查失败（4、零写入）；测试覆盖（含 `-race`、重复跑）。

---

## 6. 事务、提交与失败语义

- 使用现有 `storage.RunIdempotent(ctx, db, scope, key, requestHash, fn)`（DEV-005 语义）：
  - `scope="r003b.claim"`；`key=proposal.ProposalID`（每个独立意图的提案唯一；copy-index 变化产生新 proposal_id）；`request_hash=proposal.RequestHash`。
- `fn(tx)` 单事务内顺序（任一失败 → rollback，零写入）：
  1. 复核提案 claim 字段、kind、copy_index、release_resolution；
  2. 目录库复核（§4.3）与现有数量复核（§5.5）；
  3. 必要时创建 Artist（若 new 且 artist 未匹配；沿用 R-002 候选规则）/ Release（pending_confirmation）/ Release_Artists；
  4. 插入 `collection_items` 1 行（`id=uuid`，`release_id`，`kind`，可选字段留 NULL，`version=1`，时间戳）；不修改既有 collection_items 行；
  5. 插入 `collection_claim_decisions` 审计 1 行（§7）；append-only 触发器保护；
  6. 由 `RunIdempotent` 同事务写入 `idempotency_keys` 结果（含 collection_item_id、release_id、audit_id、copy_index、created ids）；提交。
- 失败语义：
  - 校验失败/审批不符/哈希不符/冲突：退出 4（或 3），**零写入**（事务外校验或事务 rollback）。
  - `ErrIdempotencyOutcomeUnknown`（COMMIT 结果未知）：不自动重试，退出 5 并输出可诊断信息；操作者以**同一提案、同 key/hash**重试是安全的（若已提交则返回既有结果；未提交则执行）；禁止更换 key 重试以防重复收藏。
  - `--reject`/`--cancel` 永不开启写入事务。
- 不直接写 SQL 于 app：事务与仓储函数在 `internal/storage`，claim 纯规则（选择/计数/copy-index 校验/证据层级）在 `internal/core`，流程/摘要/退出码在 `internal/app`。

---

## 7. 新增 append-only 审计表与迁移 002

### 7.1 表名与字段（拟）

表名：`collection_claim_decisions`（单张表同时承载 R-003b 收藏入库决策；未来 R-02 版次确认可扩展新表/新迁移，不复用 `identity_decisions`）。迁移文件：`internal/storage/migrations/002_collection_claim_decisions.sql`。

```sql
CREATE TABLE collection_claim_decisions (
  id                    TEXT PRIMARY KEY,
  collection_item_id    TEXT NOT NULL UNIQUE REFERENCES collection_items(id) ON DELETE RESTRICT,
  release_id            TEXT NOT NULL REFERENCES releases(id) ON DELETE RESTRICT,
  proposal_id           TEXT NOT NULL UNIQUE,
  request_hash          TEXT NOT NULL,
  claim_kind            TEXT NOT NULL CHECK (claim_kind IN ('physical','digital')),
  copy_index            INTEGER NOT NULL CHECK (copy_index >= 1),
  existing_count        INTEGER NOT NULL CHECK (existing_count >= 0),
  release_resolution    TEXT NOT NULL CHECK (release_resolution IN ('existing_confirmed','existing_pending','new_pending')),
  edition_evidence_level TEXT NOT NULL CHECK (edition_evidence_level IN (
                          'local_evidence_consistent','human_selected_candidate',
                          'human_selected_pending','new_local_pending')),
  decided_by            TEXT NOT NULL,
  decided_at            TEXT NOT NULL,
  evidence_json         TEXT NOT NULL,
  notes                 TEXT,
  created_at            TEXT NOT NULL
);
CREATE INDEX ix_collection_claim_decisions_release ON collection_claim_decisions(release_id);
CREATE INDEX ix_collection_claim_decisions_decided ON collection_claim_decisions(decided_at);
-- append-only: triggers raise abort on UPDATE/DELETE
```

- `evidence_json`（快照）：本地标签（Album/Artist/Date 原文）、候选快照（id/title/year/status/label/catalog_number/barcode/country/format/credited names，缺为 null）、选择方式（自动匹配一致/人工选择候选/人工选择 pending/新建 pending）、年份差异与理由等。
- `decided_by`：V1 无登录认证，固定记录 `"owner-cli"`（本机操作者；文档明确不是安全身份，不得被解读为多用户授权）；`decided_at`/`created_at` 为 UTC RFC3339。
- 现有表/列零改动：`collection_items` 继续用既有列；`releases/artists/release_artists/idempotency_keys` 不改结构；不建 DigitalCopy/FileSet/StorageLocation。
- 迁移 002 必须先获 **Owner 批准 DDL** 才创建；批准前不写该文件。

### 7.2 迁移回滚/备份（按项目实际语义）

- 本仓库迁移为 **forward-only**（`internal/storage/migrate.go`：按序应用、checksum 校验、事务内提交、无 DOWN migration）。
- **失败回滚**：迁移在事务中执行，失败/中断按现有机制回滚到迁移前；未知 COMMIT 结果 `ErrMigrationOutcomeUnknown` 按既有 fail-closed 流程处理（需检查/恢复备份）。
- **已成功应用后的撤销**：不能假设自动 DOWN；方案为：① 使用迁移前可信备份恢复（`OpenWithBackup`/DEV-005a 备份链；恢复需人工批准并确认会丢失迁移后写入）；或 ② 仅在 Owner 批准下追加一份前向补偿迁移（如 `003_drop_collection_claim_decisions.sql`，同样 forward-only、需备份/测试），**不提供自动 DOWN**。
- 因 002 纯新增表（无既有表修改/数据回填），迁移风险范围有限；仍需：合成/测试库上演练 001→002、迁移失败注入回滚、备份恢复演练；生产/真实目录不试用。

---

## 8. Catalog 只读证据扩展（R-02 前置）

- 扩展 `internal/storage/catalog_read.go` 的 `LookupRelease` 读取 schema 已有字段：`label, catalog_number, barcode, country, format, year_precision`，以及 `release_artists` 的 `credited_name`（按 release 关联）；保持只读、不改 DDL。
- 提案/摘要/证据 JSON 展示上述字段；缺失显示“未记录”；明确“本地标签匹配仅候选/人工选择，不代表已确认压片版次”。R-003b 只读使用，不写这些字段（新建 pending Release 按 §4 规则留空）。

---

## 9. 测试计划与门禁（拟）

1. **core 单测**（纯逻辑，无 IO）：claim 规则（kind、copy_index 期望/错误、release_resolution 状态合法性、证据层级、needs_review 禁止批准）；proposal hash v1 兼容 + v2 claim 绑定；重放 vs 新提案边界判定函数。
2. **storage 测试**：迁移 001→002 成功/checksum；表约束（FK RESTRICT、CHECK、UNIQUE）；append-only 触发器拒绝 UPDATE/DELETE；迁移失败注入回滚/备份恢复演练（测试库）；`RunIdempotent` scope/key/hash 重放、同 key 不同 hash 冲突、未知结果不自动重试（沿用现有注入测试模式）；事务内 count 复核。
3. **app CLI 测试**（合成 prober/复制样本；不碰真实音乐库）：`plan --collect physical|digital` 零 DB 写入 + 摘要断言（写入警告、pending 标记、重复确认提示、Shell 引用）；`--copy-index k+1` 交互与错误；`--new-release` 与候选并存；`--choose-release` pending 仅在 `--collect` 下允许；旧 v1 提案行为不变；`apply` dry-run 零写入；approve 写入确切行集合（collection_items 1 行 + audit 1 行 + 必要目录行 + idempotency；无其他变化）；reject/cancel 零写入；重放不新增行且返回同 ID；篡改提案/源文件变更/目录状态变化/并发 copy-index 冲突 → 零写入；事务注入失败 → 零写入。
4. **并发/竞态**：`CGO_ENABLED=1 go test ./... -count=1 -race`；对幂等/重放/并发计数用例 `-count=100`；`GOOS=linux GOARCH=amd64/arm64` 构建。
5. **安全/副作用断言**：原始文件哈希不变、归档目录无新文件/移动、DB 除预期表行外快照一致（可用测试内表计数与文件哈希清单）；无外部网络调用；无第三方依赖。
6. **门禁命令**（与现状一致）：`gofmt -l .`、`go vet ./...`、`go test ./... -count=1 -v`（带/不带 `MUSICLIB_TEST_ALBUM`）、race、交叉构建；实现时全量测试数预计从 236 增加。
7. **易用性验收**：按 v0.3 §5.5 的《再想想》副本旅程演示 R-003a 零写入 vs R-003b 写入（真实 CLI 输出、可复制命令、审批 hash 绑定）；不真实改原始文件。

---

## 10. 依赖、任务顺序与需 Owner 批准

- **前置小重构（架构技术债，见 ARCHITECTURE 拟更新 TD-1/TD-3）**：在 R-003b **业务编码开始前**，单独 PR 把 `summary.go`/`ShellQuote` 展示代码迁到 `internal/app`，并加 import 边界门禁测试；零行为变化、全门禁通过。不要求现在大重构；TD-2 子包拆分按触发条件（Core > 2,000 行或 Slice 3 前）另开卡。
- **依赖**：Owner/Copilot 复核本方案 + 批准 R-003b 范围、迁移 002 DDL、产品/架构基线更新 → Owner 单独授权实现 → TD-1/TD-3 小 PR → R-003b 实现 PR（迁移 002 + core/storage/app + 测试）→ 复核合并（需 Owner 授权）→ R-004 复制归档 → Slice 3 DigitalCopy/FileSet/StorageLocation 设计 → R-005 标签 → DEV-006。
- **现有 PR**：PR #9–#14 均已合并，无回归；旧 R-003a 行为/提案继续有效。
- **需要 Owner 再批准**：① 本方案选项 2 及最小范围（含首版从已扫描专辑发起、audit 表/迁移 002）；② CLI 交互与 `--copy-index`/`--collect`/`--new-release` 语义；③ 迁移 002 DDL 与 forward-only 回滚/备份策略；④ PRODUCT/ARCHITECTURE 拟更新条款（含技术债偿还时点）；⑤ R-003b 实现授权与合入；⑥ 是否接受 Open Q-1 的无文件入口延后。

---

## 11. 待确认问题（供 Owner/Copilot 复核）

- **Open Q-1（无文件/手工加入收藏）**：首版是否只从已扫描专辑提案发起 claim（推荐，保持范围最小；模型不要求文件，后续 P1 扫码/认领再补无文件入口），还是 R-003b 就支持纯元数据手工“加入收藏”？
- **Open Q-2（pending 候选选择）**：建议 `--collect` 下允许显式 `--choose-release` 选择 `pending_confirmation` 候选作为“待确认版次”关联（不升级）；无 `--collect` 继续拒绝。是否同意？
- **Open Q-3（强制新建）**：是否同意 `--new-release` 允许在存在候选时人工显式新建 pending Release（记录理由/忽略候选）？
- **Open Q-4（年份差异）**：claim 是否要求额外 `--confirm-year-mismatch` 才允许关联年份不一致候选（推荐，防默认覆盖），还是沿用 R-002 提示+记录人工覆盖？
- **Open Q-5（收藏字段）**：首版 CLI 是否需要 `--acquisition-channel`/`--acquired-on`/`--notes` 可选参数，还是先留 NULL？
- **Open Q-6（审计表）**：表名/字段（`collection_claim_decisions`、`decided_by='owner-cli'`、单表覆盖 claim；未来版次确认另立迁移）是否认可？迁移 002 批准与“失败用备份/补偿前向迁移、无自动 DOWN”的说明是否认可？
- **Open Q-7（技术债偿还时点）**：是否同意 TD-1（展示/Shell 迁出 core）+ TD-3（import 门禁）作为 R-003b 编码前的前置小 PR，TD-2 在 Core >2,000 行或 Slice 3 前执行（详见 ARCHITECTURE 拟更新）？

---

*本文件仅为方案草案，未编码、未创建迁移、未改任何现有表或基线文档。*
