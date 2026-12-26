# R-003b 最终实施任务卡：用户显式“加入收藏”最小闭环（v0.3 二轮整改·待最终复审·未授权实现）

- **状态**：**v0.3 待最终复审；未授权实现、未授权执行迁移 `002`、未授权合并实现 PR**（Miro 19:54 Approved with Changes；Miro 21:29 Changes Requested 的 5 项已在 v0.2 关闭；Miro 21:46《PR #21 v0.2 正式复审》Changes Requested 的 P1/P2/P2 三个收口点已在 v0.3 关闭；实现与迁移须另行明确授权）
- **版本**：v0.3（2026-12-26）——关闭 21:46 三点（§5.2 COMMIT 未知结果严格判定合同、§5.1 `collection_items.release_id/kind` 不可变边界、新增 §5.6 `new_pending` 事务顺序）；**SQL 无变化**（沿用 v0.2 最小 Diff，未执行）；新增 T-C31，扩展 T-C27/T-C28；v0.2 的 5 项整改与 D1–D5 保持不变。
- **日期**：2026-12-26
- **前置/依据**：`docs/PRODUCT.md`（2026-12-26 R-01/R-02 基线增补，§7.1 收藏入库合同）；`docs/ARCHITECTURE.md`（§2 边界、§3 技术债）；Miro 19:25 / 19:30 / 19:39 / 19:54；R-003a（PR #9 已合并，零写入）与 proposal/v1 兼容必须保持
- **技术债前置**：TD-1（展示/Shell 迁出 Core）+ TD-3（自动依赖边界检查）已由 PR #16 合入（merge `db171e6`，最终 head `dd7ed01`）并标记 Done，前置已满足；R-003b 实现编码仍需另行授权

## 0. v0.5/基线对齐

- **目标**：在私人收藏账本中实现**用户显式**“加入收藏”最小闭环：人工核阅候选/新建 pending Release → 显式加入收藏（physical 或 digital）→ 批准绑定 `request_hash` → 单事务幂等写入 `collection_items` + 必要目录实体 + append-only 审计 + 幂等行。
- **用户可见演示**：`plan ... --collect physical|digital` 输出“将写入收藏账本”摘要；`apply --plan` dry-run 不写；`apply --approve --confirm-hash <hash>` 后账本出现 1 条 `CollectionItem`（关联 Release）与 1 条审计；同一提案重放返回同一 ID；有意加第二份须重新 plan（`--another-copy`）并再次批准。
- **是否改变基线规则**：已按 Owner/Copilot 19:25–19:54 决定的 R-01/R-02 规则实现；不新增未批准规则，不自动升级版次，不做文件复制/标签写入。

## 1. 范围与明确不做（已批准，Miro 19:54）

**做（首版）**
1. 从**已扫描专辑提案**发起（`plan --dir`）；无文件/纯元数据认领暂缓（模型不阻断未来：`CollectionItem` 仅要求 `release_id NOT NULL`，不要求文件存在）。
2. 复用现有 `collection_items`（不改现有表/列）；必要时创建 Artist / Release / Release_Artists；写 `collection_claim_decisions` append-only 审计；写 `idempotency_keys`。
3. 新建本地 Release 一律 `pending_confirmation`（title/year 来自本地标签，`year_precision='unknown'`，`label/catalog_number/barcode/country/format` 留空；绝不经事务内自动合并到同名既有 Release/既有 pending Release）。
4. `--collect` 下允许显式 `--choose-release` 选择既有 `pending_confirmation` 候选作为“待确认版次”关联（`existing_pending`，**绝不自动升级 confirmed**）；无 `--collect` 仍拒绝 pending 候选（R-003a 行为不变）。
5. 允许显式 `--new-release` 新建 pending Release（即使存在候选；摘要展示与已有候选的区别/风险及被忽略候选）。
6. 年份不一致：必须额外显式 `--confirm-year-mismatch` 且提供 `--mismatch-reason <非空文本>`；摘要/审计记录理由；缺一即拒绝（不允许默认覆盖）。
7. `collection_items.acquisition_channel` / `acquired_on` / `notes` 首版可选参数（`--acquisition-channel`、`--acquired-on`、`--notes`），不填可为 NULL，不阻塞入库。
8. 发行版本数可包含已关联 pending Release，但统计必须单列“待确认版次”，不得展示为已确认版次数量（见 PRODUCT §3.2）。
9. 单事务幂等写入；`RunIdempotent`；失败零写入；未知提交结果不自动重试；批准绑定 `request_hash`；旧 proposal/v1 提案保持原 R-003a 零写入验证与兼容。

**不做**
- 不建 DigitalCopy / FileSet / StorageLocation / File / 备份校验表；不做文件复制/移动/标签修改；不改 `go.mod`/不加第三方依赖。
- 不实现正式版次确认（`pending_confirmation → confirmed` 独立动作不在本卡）。
- 不做无文件手工认领/GUI/外部网络查询。
- 不修改既有表结构或 001_initial.sql；迁移只新增 002 审计表（待审 SQL 见下）。
- 不执行任何迁移，直到独立复审 + Owner 明确授权（当前 SQL 只在 `docs/design/proposed-sql/`）。

## 2. CLI 交互（最小可用；不使用用户手工计算序号）

### 2.1 命令模板

```text
# 1) 首次加入收藏（实体 CD）
musiclib plan --dir <专辑目录> --db <目录库> --collect physical \
  [--choose-release <候选ID> | --new-release] [--out <提案.json>]

# 2) 首次加入收藏（独立购买数字版）
musiclib plan --dir <专辑目录> --db <目录库> --collect digital \
  [--choose-release <候选ID> | --new-release] [--out <提案.json>]

# 3) 明确再次加入一份独立收藏（已有同 Release+kind 收藏时）
musiclib plan --dir <专辑目录> --db <目录库> --collect physical --another-copy \
  [--choose-release <候选ID> | --new-release] [--out <新提案.json>]

# 4) 年份不一致候选：必须显式确认理由
musiclib plan --dir <专辑目录> --db <目录库> --collect physical \
  --choose-release <候选ID> --confirm-year-mismatch --mismatch-reason "<理由>" \
  [--out <提案.json>]

# 5) 可选字段
musiclib plan ... --collect digital --acquisition-channel bandcamp \
  --acquired-on 2026-12-20 --notes "Bandcamp FLAC"

# 6) 审批/写入（含 claim 的 proposal/v2）
musiclib apply --plan <提案.json>                                  # dry-run：显示将写入，不写
musiclib apply --plan <提案.json> --approve --confirm-hash <hash>  # 写账本（需已授权）
musiclib apply --plan <提案.json> --reject | --cancel              # 零写入
```

- `--collect` 缺省：R-003a 原行为（纯归档提案、零写入验证、`proposal/v1`）；旧提案/旧命令不受影响。
- **收藏与归档解耦（v0.2，§5.5）**：`plan --collect` 可省略 `--archive-root`（省略时不计算归档预览/冲突；提供时按现有 `ListArchiveEntries` 预览，缺失仅警告不创建，不影响收藏 plan 成功）；claim `apply` 始终校验源文件 SHA-256、提案完整性/状态/确认哈希与目标路径合法性，但**仅当 `archive_root` 非空时**检查归档根存在/可读与目标冲突；`archive_root` 为空时跳过并在摘要明示“未提供归档根：跳过归档目标冲突检查（仅登记收藏账本，不复制文件）”。R-003a 无 `--collect` 的 v1 路径完全不变（仍要求 `archive_root` 非空）。
- **年份不一致退出码（v0.2）**：`plan --choose-release` 选中与本地年不一致候选，但缺 `--confirm-year-mismatch`、或 `--mismatch-reason` 缺失/仅空白、或 `--mismatch-reason` 未与 `--confirm-year-mismatch` 同用 → **退出 2**（用法错误，零写入、不落 `--out`）；`apply` 阶段提案哈希不符、目录状态或年份证据与提案快照冲突、覆盖标记与证据不一致（如 `year_mismatch_overridden=false` 却带 `mismatch_reason`，或所选 Release 年份/状态与 plan 时快照不一致）→ **退出 4**，零写入。
- `--another-copy`：用户唯一需要表达的“我再买/再取得了一份”（不输入 N，不计算序号）；系统内部生成新 `claim_id`、记录 `existing_count_at_plan` 并在审计写下内部 `claim_ordinal = existing_count_at_plan + 1`。
  - 目录库已有同 Release+kind 的 `CollectionItem`（k>0）而**未加** `--another-copy`：`plan` 退出 2 并提示“该 Release 已有 k 件 kind 收藏；如确为再次取得一份独立收藏，请加 --another-copy 重新生成提案；否则请取消”；不生成可批准提案。
  - 当前无同类收藏（k=0）而加了 `--another-copy`：`plan` 退出 2 提示“尚无同类收藏，不需要 --another-copy”。
  - 加 `--another-copy` 且 k>0：生成**新提案**（新 `claim_id`、新 `request_hash`、`claim_intent=additional`、`existing_count_at_plan=k`）；摘要明确“该 Release 已有 k 件同类收藏；本次为有意再次取得，将新增第 k+1 件，需要重新人工批准”。
- `--choose-release`：仍需在候选列表内；`--collect` 时允许选择 `pending_confirmation` 候选（待确认版次，不升级状态）；无 `--collect` 时保持拒绝 pending。
- `--new-release`：不可与 `--choose-release` 同用；摘要显示全部候选及“将新建 pending_confirmation Release，不合并到既有候选”的风险说明，并提示“可能存在同名待确认记录（不自动去重）”（D5）。
- `--collect digital`（D5）：摘要明确“仅登记独立拥有事实（kind=digital），不等于数字副本或备份；不复制文件、不建 DigitalCopy/FileSet”。
- 可选收藏字段为空时写 NULL；`--acquired-on` 若提供需为合法 `YYYY-MM-DD`（否则退出 2）。
- 退出码沿用：0 成功；2 用法错误；3 缺 `--confirm-hash`/needs_review 等需重新确认；4 提案被改/哈希不符/目录状态或已有数量冲突/年份未确认；5 运行时/IO/未知提交结果（不自动重试）。

### 2.2 摘要与结果文案（必须区分 R-003a 与 R-003b）

- 无 claim 提案（v1）：继续“审批验证通过（R-003a）…不执行数据库写入、文件复制或标签修改（零写入）”。
- 含 claim 提案摘要新增区块：
  - “将写入收藏账本（R-003b，非零写入）：CollectionItem kind=physical|digital；Release=…（来源：existing_confirmed / existing_pending / new_pending）；版次状态=pending_confirmation 时显著标注‘待确认版次，仅登记拥有事实，不视为已确认版次’；”
  - “该 Release 现有同类收藏 k 件；本次为首次 / 有意再次取得（将新增第 k+1 件）”；“本次提案 claim_id=<clm_…>（系统生成，独立幂等标识）”；
  - “将写入：collection_items 1 行；collection_claim_decisions 1 行；必要 artists/releases/release_artists；idempotency_keys 1 行；不复制文件、不改标签、不改源文件”；年份不一致显示差异与理由；
  - 可选收藏字段值（或“未填写”）。
- `apply` dry-run：仅校验并显示上述写入清单/冲突，不写任何表。
- `apply --approve --confirm-hash` 成功：“审批通过（R-003b）：已写入 CollectionItem <id>（kind=…，Release <id>，状态…）；审计记录 <id>；未复制文件、未改标签”。
- 重放同一提案：`Replayed：已返回既有结果（CollectionItem <id>…），未新增记录`，ID 与首次相同。

## 3. 提案结构、hash 与 claim 标识

- 含 `--collect` 的提案为 `schema_version = "proposal/v2"`，在 `Proposal` 末尾新增可选 `collection_claim`（`omitempty`）；不含 claim 仍为 `proposal/v1`，`VerifyProposalHash` 兼容 v1（旧提案仅零写入验证）与 v2。
- `collection_claim` 拟字段：
```json
{
  "claim_id": "clm_<crypto-random-16-hex>",
  "kind": "physical",
  "intent": "initial",              // initial | additional
  "existing_count_at_plan": 0,
  "claim_ordinal": 1,               // 内部派生 = existing_count_at_plan + 1（仅展示/审计，不由用户输入）
  "release_resolution": "existing_confirmed", // existing_confirmed | existing_pending | new_pending
  "duplicate_confirmation": false,  // --another-copy 时为 true
  "year_mismatch_overridden": false,
  "mismatch_reason": "",
  "acquisition_channel": "",
  "acquired_on": "",
  "notes": ""
}
```
- 全部 `collection_claim` 字段参与 `request_hash` 计算（含随机 `claim_id`）：每次新 `plan --collect` 都生成新的 `claim_id` → 新 `request_hash` → 新提案；同一提案文件重复 `apply` 复用 `claim_id`/hash，命中幂等重放。
- 摘要与 JSON 显示 `claim_id`（短形式可选）供核对；审批绑定包含它；修改/伪造 claim_id 导致哈希不符退出 4。
- `proposal_id` 沿用现有由 `request_hash` 派生（`prp_...`）。**已定（D2，2026-12-26）**：R-003b 幂等键使用 `claim_id`，`scope="r003b.claim"`，`request_hash`=提案哈希；`proposal_id` 保留 UNIQUE 约束但不作为幂等 key；测试固定并回归（T-CX-03）。
- R-003a 旧 v1 提案哈希计算不因新增可选字段改变（追加字段在末尾 + `omitempty`，测试固定）。

## 4. 重放 vs 有意第二份：并发/过期提案处理（按 Miro 19:54）

1. **首次**：`plan --collect physical`，k=0 → 生成新 `claim_id`、`existing_count_at_plan=0`、`claim_ordinal=1`、`intent=initial`；批准后事务内确认当前计数==0，创建 1 条 item + 审计。
2. **重放**：同一提案再次 `apply`（同 `claim_id`/hash/幂等 scope+key）→ `RunIdempotent` 直接返回既有响应（原 CollectionItem ID、release ID、audit ID），**不新增** item/audit/idempotency；即使当前计数已变为 1，重放仍返回成功既有结果（幂等语义优先，副作用为零）。
3. **有意第二份**：用户再次 `plan --collect physical --another-copy`（k>0 必须；k=0 报错）→ 生成**新** `claim_id`、`existing_count_at_plan=k`、`claim_ordinal=k+1`、`intent=additional` → 新 `request_hash`；必须重新 `--approve --confirm-hash`。批准后事务内确认当前计数==`existing_count_at_plan`（k）；成功则新增第 k+1 件并按 `claim_ordinal` 记录审计。
4. **过期提案**：任何 `apply` 在写事务内重查 `COUNT(*)`（同 release_id+kind）；若 != `existing_count_at_plan` → 退出 4、**零写入**、提示“目录状态已变化，请重新 plan（如需再次取得请加 --another-copy）”。plan 后目录库新增/减少收藏、Release 状态或字段变化同样 fail closed。
5. **并发**：
   - 同一提案并发 apply：SQLite 写事务 + `idempotency_keys` 主键保证一个执行、其余重放同一结果；item/audit 各 1 条。
   - 两个不同提案（不同 `claim_id`，但都基于 k=0 或同一 k）：写事务串行化；事务内计数复核使后提交者不满足 `current_count == existing_count_at_plan` → 退出 4 零写入；不产生未确认的重复收藏。
   - 关键用例 `-race` 与 `-count=100`（幂等/计数/重放）。
6. **防重复事务校验不可省**：重放靠幂等键；有意第二份靠新提案+重新批准；两者之外任何“相同 Release+kind 再插行”都必须被事务内计数复核/`--another-copy` 意图阻断。

## 5. 事务、失败与幂等语义

- `RunIdempotent(ctx, db, scope="r003b.claim", key=<claim_id 或 proposal_id>, requestHash, fn)`；单事务步骤：
  1. 校验 claim 字段与 kind/intent/existing_count 一致性；
  2. **事务内重读目录库**：所选 Release 存在、`status`/标题/年份与提案快照一致，artist/release_artists 无冲突；新建 pending Release 路径不自动合并；复核当前同 release+kind 计数 == `existing_count_at_plan`；
  3. 必要时创建 Artist（本地标签新候选路径，沿用 R-002 规则）；创建 Release（`pending_confirmation`）与 `release_artists`；复用既有 Release 不修改其字段/状态；
  4. 插入 `collection_items` 1 行（`release_id`、`kind`、可选 acquisition 字段或 NULL、`version=1`、时间戳）；
  5. 插入 `collection_claim_decisions` 1 行（按 §5.3 `evidence/v1` 生成与校验 evidence_json；插入前按 §5.1 回读校验 item 的 release_id/kind；释放前由 §5.1 触发器兜底；证据 JSON、claim 信息、年份覆盖理由、提案/批准摘要）；
  6. `RunIdempotent` 同事务写 idempotency 结果行并提交。
- 任何步骤失败 → 全部 rollback，零写入（无 item/audit/目录半条/idempotency）；校验失败 4（或 3）；缺 `--confirm-hash` 3；`--reject`/`--cancel` 不开启写事务。
- `ErrIdempotencyOutcomeUnknown`（**拟议，main 当前不存在**；见 §5.2）：退出 5，报告“提交结果未知，请勿更换提案重试；可用同一提案重试或核对备份”；不自动重试；同一提案重试安全且最终仅 1 条记录。
- `--approve` 必须同时满足：显式 flag、`--confirm-hash` 严格等于重算 `request_hash`、`status=ready_for_approval`、无冲突/待确认；否则零写入。

### 5.1 审计一致性（CollectionItem ↔ 审计行，v0.2）

- **要求**：`collection_claim_decisions.release_id` / `claim_kind` 必须与所关联 `collection_items`（`id = collection_item_id`）行的 `release_id` / `kind` 完全一致；不能只靠调用代码约定。
- **同事务写入**：写事务内先插 `collection_items` 1 行，再用同一组变量（item id、release_id、kind）插 `collection_claim_decisions`；两步同事务，任意失败整体回滚。
- **存储层校验（必须）**：插入审计行前在同一事务内回读 `SELECT release_id, kind FROM collection_items WHERE id = ?`；查无此行或 `release_id`/`kind` 与 claim 不一致 → 返回错误并回滚（零写入：item/audit/idempotency/新建目录行均无残留）。
- **数据库兜底（002 最小 Diff）**：`002_collection_claim_decisions.sql` 末尾追加 1 个 `BEFORE INSERT` 触发器（只动 002 新表；不改 `001_initial.sql`、不改 `collection_items`、不新增复合 FK/索引）：
```sql
-- audit consistency: the referenced collection_items row must carry the same
-- release_id and kind as this audit row (defense in depth; storage also
-- re-reads the item inside the same transaction before inserting).
CREATE TRIGGER trg_collection_claim_decisions_item_consistency
BEFORE INSERT ON collection_claim_decisions
WHEN NOT EXISTS (
    SELECT 1 FROM collection_items ci
    WHERE ci.id = NEW.collection_item_id
      AND ci.release_id = NEW.release_id
      AND ci.kind = NEW.claim_kind
)
BEGIN
    SELECT RAISE(ABORT, 'collection_claim_decisions must match its collection_items row (release_id, claim_kind)');
END;
```
- **为何用触发器而非复合 FK**：SQLite 复合 FK 需先在既有 `collection_items` 上新增 `UNIQUE(id, release_id, kind)` 索引并改表引用，超出“只新增 002 审计表”的最小范围；触发器只挂在 002 新表上，提供同等库级兜底。落库后结构计数：表 13、索引 14、触发器 **19**（原 16 + 002 的 2 个 append-only + 本一致性触发器）。
- **负向测试（授权后实现）**：① SQL 直插 `release_id` 错配 / `claim_kind` 错配（item=physical、审计=digital）/ `collection_item_id` 不存在 → 全部 ABORT，审计 0 行；② 应用层注入错配（测试替身令传入审计的 release_id 或 kind 与 item 不同）→ 返回错误、整事务回滚、0 item/0 audit/0 idem/无新建目录行；③ 正方：匹配时 1/1/1。
- **`collection_items.release_id` / `kind` 不可变（v0.3 存储层合同）**：首版规则——`collection_items.id`、`release_id`、`kind`、`created_at` 在创建后**不可变**；R-003b 及首版存储层对 `collection_items` 只做 `INSERT`，**绝不 `UPDATE`**（无更新 `release_id`/`kind` 的代码路径）；计数、审计一致性与幂等重放均依赖此不变量。测试须断言：claim 写入前后既有 item 行字段（含 `release_id`/`kind`/`updated_at`）不变；实现代码审计确认写入路径无 `UPDATE collection_items`（grep/审查证据 + 行为测试）。**未来边界**：若后续 slice 需要修改 `release_id`/`kind`，必须另行设计“历史审计一致性维护机制”（如 append-only 更正记录/审计重建 + 独立复审），不得直接 UPDATE；本轮不扩大 002 DDL（不加不可变触发器），只写入存储层合同与测试（T-C27）。

### 5.2 未知提交结果合同（`ErrIdempotencyOutcomeUnknown`，v0.3 严格判定，拟议）

> **如实声明**：`main` 当前**不存在** `ErrIdempotencyOutcomeUnknown`（只有 `ErrMigrationOutcomeUnknown`）；现有 `RunIdempotent` 对 COMMIT 错误只做回滚+包装（见 `internal/storage/idempotency.go`）。以下为 R-003b **拟议实现合同（未实现）**，不得描述为已有能力。

- **新增哨兵**：`storage.ErrIdempotencyOutcomeUnknown`（`errors.Is` 可匹配；错误包住 commit 错误与复核错误）。
- **COMMIT 报错后的连接/事务隔离（必须）**：
  1. COMMIT 返回错误时该连接对应事务结果未知：**立即销毁该连接**（关闭且不回池、不再复用；沿用 `discardConn` 模式）；不对可疑连接上的 `ROLLBACK` 结果作任何判定依据（它只在 COMMIT 未生效时成功，不能证明状态）；销毁前不得归还连接池。
  2. 结果复核只能使用**新连接**（连接池新取）上的**只读**查询（`SELECT`）；复核不得开启写事务、不得写入/修正任何行。
  3. 复核使用脱离调用方取消/超时的受限 context：`context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)`（与 `migrate.go postCommitVerifyTimeout` 同语义）。
- **判定规则（严格 fail-closed）**：
  1. **任何**复核查询返回错误——包括超时/`context.DeadlineExceeded`、`SQLITE_BUSY`/`SQLITE_LOCKED`、驱动/连接错误、扫描或 JSON 解析错误——**一律返回 `ErrIdempotencyOutcomeUnknown`**。**绝不允许**仅因“未查到行”或“查询失败/超时”就判为未提交或已提交。
  2. **完整提交（仅当全部满足，且复核查询全部成功）**：① `idempotency_keys` 中 `(scope="r003b.claim", key=claim_id)` 行存在且 `request_hash` == 提案 hash，`response_json` 可解析出 item id / audit id（或 `entity_id` 即 item id）；② `collection_items` 存在该 item id，且其 `release_id`、`kind` 与 claim 一致；③ `collection_claim_decisions` 恰有 1 行 `collection_item_id` = 该 item id，且 `claim_id`/`proposal_id`/`request_hash`/`release_id`/`claim_kind` 与提案/claim 一致；④ 不存在矛盾迹象（见第 4 项）。→ 判定**完整提交**，返回存储结果，不再次写入。
  3. **明确未提交（仅当全部满足，且复核查询全部成功、无错误/超时/BUSY）**：① 无 `(scope,key)` 幂等行；② 无 `collection_claim_decisions` 行匹配 `claim_id` 或 `proposal_id`；③ 无 `collection_items` 行对应本次计划 item（按计划 item id 或提案/证据中的预期标识）；④ `new_pending` 路径无本次新建的 Artist / pending Release / `release_artists` 行（按写入前记录的前态快照/预期 ID/唯一标记核对）；⑤ 无任何矛盾迹象。→ 判定**明确未提交**，返回包装原 commit error 的错误（可重试）。
  4. **矛盾状态（任一项成立即 `ErrIdempotencyOutcomeUnknown`，不修复、不删行）**：幂等行存在但 `request_hash` 不同；幂等行存在但缺 item 或缺 audit；有 audit 行无 item 行；有 item 行无 audit 行；存在多于 1 个相关幂等行/审计行；item 的 `release_id`/`kind` 与 claim 或 audit 不一致；`new_pending` 仅存在半套目录行（如只有 Release 无 item/audit）；行内容与提案快照不符；复核查询返回错误/超时/BUSY/连接失败。
- **CLI**：`ErrIdempotencyOutcomeUnknown` → **退出 5**；stderr「提交结果未知，请勿更换提案重试；可用同一提案重试或核对备份」；**不自动重试**、**不自动生成新 `claim_id`/新提案**。
- **同提案重试与跨重启**：用**同一提案文件 + 同一 `--confirm-hash`**（`claim_id`、`request_hash` 不变）重跑 `apply --approve`；行为不依赖进程内存：已提交 → 命中幂等键返回 `Replayed` 原 CollectionItem/audit ID、不新增行；未提交 → 正常执行一次；**关闭并重开 DB（跨重启）后重试与进程内一致**；最终恒 1 item / 1 audit / 1 idempotency。更换提案（新 `claim_id`）属新请求，不是系统自动行为，也不是“修复”手段。
- **测试 seam 与矩阵（授权后）**：storage 增加未导出 hook（仿 `migrationCommitHook`/`migrationRollbackHook`，仅测试用、串行不并行），如 `idempotencyCommitHook` / 复核失败注入；三类故障注入 + 矛盾状态必须全部列入测试（T-C28）：① COMMIT 报错但已提交（完整目标态 → 成功返回）；② COMMIT 报错、复核成功且完整前态（→ 包装 commit error，可重试）；③ COMMIT 报错且复核查询超时/错误/`SQLITE_BUSY`（→ unknown，不得判未提交）；④ 幂等行存在但缺 item（→ unknown）；⑤ 幂等行存在但 `request_hash` 不同（→ unknown）；⑥ 幂等行缺失但存在 audit 行（→ unknown）；⑦ `new_pending` 半套目录行（→ unknown）；⑧ item 的 `release_id`/`kind` 与 audit 不一致（→ unknown）。每类后：同提案同 hash 重试 + 关闭重开 DB 跨重启重试；断言成功类恰 1 item/1 audit/1 idem、已提交重试为 Replayed 原 ID 不新增、unknown 经核对未提交后重试→1/1/1、无重复审计。

### 5.3 `evidence_json` 审计证据合同（`evidence/v1`，v0.2）

- **最小必填键**（顶层全部必填；缺键/未知顶层键/非法枚举 → 写入前拒绝）：
```json
{
  "schema": "evidence/v1",
  "claim": {
    "claim_id": "clm_<16hex>", "kind": "physical", "intent": "initial",
    "existing_count": 0, "claim_ordinal": 1, "release_resolution": "existing_confirmed"
  },
  "proposal": { "proposal_id": "prp_...", "request_hash": "<64 hex>" },
  "selection_mode": "auto_matched",
  "edition_evidence_level": "local_evidence_consistent",
  "local_tags": { "title": "...", "artist": "...", "album": "...", "date": "...", "track": "..." },
  "release_snapshot": {
    "id": "r1", "title": "再想想", "release_year": 2020, "status": "confirmed",
    "label": null, "catalog_number": null, "barcode": null, "country": null, "format": null,
    "credited_names": ["宋冬野"]
  },
  "ignored_candidates": [],
  "year_mismatch": { "overridden": false, "local_year": 2026, "release_year": 2026, "reason": null },
  "source": { "album_basename": "<专辑目录 basename>", "files": [ { "file_name": "01.m4a", "sha256": "<64 hex>" } ] }
}
```
- **取值规则**：`local_tags` 仅 5 个白名单位（缺失 `null`，不写空串）；`ignored_candidates` 无候选取 `[]`（不得 `null`）；`release_snapshot` 缺失字段用 `null`；`year_mismatch.reason` 未覆盖时 `null`；`source.files` 覆盖提案 `sources[]` 全部源文件（确定性顺序，仅文件名 + sha256）。
- **证据层级映射（固定）**：

| release_resolution | 触发路径 | selection_mode | edition_evidence_level |
| --- | --- | --- | --- |
| existing_confirmed | 自动本地证据匹配（唯一 confirmed 候选、无人工选择） | auto_matched | local_evidence_consistent |
| existing_confirmed | `--choose-release` 人工选定 confirmed 候选 | human_selected_confirmed | human_selected_candidate |
| existing_pending | `--collect --choose-release` 人工选定 pending 候选（不升级） | human_selected_pending | human_selected_pending |
| new_pending | `--new-release`（含存在候选时的显式新建） | new_local | new_local_pending |

- **合法 JSON 双重校验**：① 写入前 storage 层以结构体生成并校验（缺必填键、未知键、非法枚举、类型不符、空必填字符串 → 错误，零写入）；② SQL 侧 `evidence_json TEXT NOT NULL CHECK (json_valid(evidence_json) AND json_type(evidence_json) = 'object')`（替换 v0.1 仅 `trim>0` 的 CHECK；最小 SQL Diff，未执行）。
- **路径脱敏（硬规则）**：`evidence_json` 不得含绝对路径、home 目录、原始专辑完整路径或归档根；只允许 `source.album_basename` 与 `source.files[].file_name`（不含 `/`、不含 `..`）；`request_hash`/`proposal_id` 可存。长度上限：`notes`/`mismatch_reason` ≤ 2000 字符（超出在 plan/写入前拒绝）。
- **负向测试（授权后实现）**：非法 JSON（`{not json`）、非对象（数组/字符串）、缺任一必填键（含 `"{}"`）、未知顶层键、非法枚举、`ignored_candidates:null`、`file_name` 含 `/` 或 `..`、含 `/home/...` 或完整专辑路径 → 写入前校验拒绝；直连 SQL 插非法 JSON/非对象 → CHECK 失败；正向断言序列化后无绝对路径/home 子串。

### 5.4 `decided_by` 与时间（v0.2）

- `decided_by` 首版固定字面量 `"owner-cli"`（不记录 OS 用户名、主机名）。
- `decided_at` 与 `created_at` 使用 **UTC RFC3339**（秒精度，与既有 `idempotency_keys.created_at` 一致）；`decided_at` 为审批写入时刻。

### 5.5 收藏与归档解耦及 R-003a 兼容（v0.2）

- **原则**：R-003b 只登记拥有事实，不复制/移动/改名文件、不改标签（R-004/R-005 仍未授权）。
- **plan --collect**：`--archive-root` 可省略；省略时不计算归档预览/冲突；提供时按现有 `ListArchiveEntries` 预览，归档根缺失/非目录仅警告（不创建），不阻止收藏 plan 成功。
- **apply（claim，proposal/v2）校验顺序**：① 提案解析/哈希/状态/确认哈希同现有；② **始终校验源文件 SHA-256**（每个 `sources[].sha256` 一致，任何变化 → 退出 4 零写入）；③ `core.ValidateRelativeTarget` 纯校验；④ **仅当 `archive_root` 非空时**检查归档根存在/可读与目标冲突（缺失/非目录/冲突 → 退出 4 零写入，沿用现有文案与分类）；⑤ `archive_root` 为空：跳过 ④，摘要/输出明示“未提供归档根：跳过归档目标冲突检查（仅登记收藏账本，不复制文件）”，继续收藏登记。
- **R-003a 兼容（无 `--collect`，proposal/v1）**：行为、摘要、输出、退出码逐字节不变；仍要求 `archive_root` 非空（为空 → 退出 4，同现有 `internal/app/apply.go`）；目标冲突/缺失归档根 → 4；v1 哈希金值回归（T-CX-02/T-C22）不得因 v2 字段追加改变。
- **退出码小结**：用法/参数（年份确认 flag 缺失/空白/自相矛盾等）→ 2；完整性/源文件/归档冲突/目录状态或证据冲突 → 4；未知提交结果/IO/环境 → 5；缺/错 `--confirm-hash` → 3（既有规则不变）。

### 5.6 `new_pending` 路径事务顺序与回滚（v0.3，按 Miro 21:46 P2）

- **前提**：`--new-release` 的 `release_resolution="new_pending"`；新建 Release 在写入前**没有 ID**，因此在 plan 阶段固定 `existing_count_at_plan=0`、`intent=initial`、`claim_ordinal=1`（plan 语义：新建 Release 后其同类收藏计数必为 0；`--new-release` 不得与 `--another-copy` 组合，若组合 → plan 退出 2）。
- **同一写事务内的执行顺序（必须）**：
  1. 校验：提案完整性/状态/确认哈希；claim 字段一致性（`release_resolution=new_pending`、`existing_count_at_plan=0`、`intent=initial`、`claim_ordinal=1`）；`--new-release` 语义。
  2. 目录重读：确认不合并/不引用任何既有候选或既有 pending Release（既有 Release/Artist 行字段与状态不变）。
  3. 创建必要目录实体：Artist（本地标签无匹配时，按 R-002 规则）→ 新建 `releases`（`status='pending_confirmation'`、`year_precision='unknown'`、`label/catalog_number/barcode/country/format` 为 NULL、`notes` 标明本地新建来源）→ `release_artists`（`credited_name` 为本地 Artist 标签）；取得新 `release_id`。
  4. **确认新 Release 的同类收藏计数 == 0**：`SELECT COUNT(*) FROM collection_items WHERE release_id=? AND kind=?` 必须为 0，且 == `existing_count_at_plan`；否则错误回滚。
  5. 插入 `collection_items`（新 `release_id`、kind、可选 acquisition 字段或 NULL、`version=1`）。
  6. 按 §5.1 回读校验 item 的 `release_id`/`kind` 与 claim 一致。
  7. 插入 `collection_claim_decisions`（`release_resolution='new_pending'`、`edition_evidence_level='new_local_pending'`、`evidence_json` 按 §5.3：`selection_mode="new_local"`、`release_snapshot` 为新 Release 快照、`ignored_candidates` 含被忽略候选或 `[]`）。
  8. 写 `idempotency_keys` 行并 COMMIT（按 §5.2 处理 COMMIT 错误/未知结果）。
- **失败回滚（硬要求）**：任一步失败 → 整个事务 rollback，**不留下**新建 Artist、pending Release、`release_artists`、item、audit、idempotency 任何半条（含仅创建了 Release 但未插入 item 的情况）；不存在“先建 pending Release 再失败留下孤儿”的路径；同一提案重放不新建第二个 Release；**跨重启未知结果重试同样按 §5.2 判定，禁止重复创建 Release/Artist**。
- **测试**：新增 T-C31（见 §7.1）——成功路径断言各方计数与关联；在“创建 Release 后、插 item 前”“插 item 后、插 audit 前”等注入失败 → 0 Artist(若新建)/0 新 Release/0 release_artists/0 item/0 audit/0 idem；重放不新增第二个 Release。

## 6. 迁移 002：拟议 SQL 与验证/恢复方案

### 6.1 待审 SQL（未执行、未放入 migrations）

完整拟议 SQL 见：`docs/design/proposed-sql/002_collection_claim_decisions.sql`（新增 `collection_claim_decisions` 表、2 个索引、2 个 append-only 触发器 + v0.2 新增 1 个一致性触发器；字段含 `claim_id`、`proposal_id`、`request_hash`、`claim_kind`、`claim_intent`、`existing_count`、`claim_ordinal`、`release_resolution`、`edition_evidence_level`、`year_mismatch_overridden`、`mismatch_reason`、`decided_by`、`decided_at`、`evidence_json`、`notes`、`created_at`；CHECK 约束含 `claim_ordinal = existing_count + 1`、initial/additional 与计数一致、年份覆盖与理由一致性、`json_valid(evidence_json) AND json_type(evidence_json) = 'object'`；`UNIQUE(collection_item_id/claim_id/proposal_id)`；FK RESTRICT）。表名/字段/约束以该 SQL 文本供独立复审；**不得在数据库执行，也不得复制进 `internal/storage/migrations/` 直至获授权**。

**v0.2 最小 SQL Diff（未执行）**：
- 仅 2 处改动（均在 002 文本内）：（a）`evidence_json` 列 CHECK 由 `length(trim(evidence_json)) > 0` 改为 `json_valid(evidence_json) AND json_type(evidence_json) = 'object'`；（b）文件末尾追加 1 个 `BEFORE INSERT` 触发器 `trg_collection_claim_decisions_item_consistency`（见 §5.1）。
- 不变项：表/字段/其他 CHECK/UNIQUE/FK RESTRICT、2 个索引、2 个 append-only 触发器均不变；**不改 `001_initial.sql`、不改 `collection_items`、不加复合 FK/索引**。
- 落库后结构计数：表 13、索引 14、触发器 **19**（原 16 + 002 的 2 append-only + 1 一致性）；T-C23/T-CX-07 的断言计数同步为 13/14/19。
- **v0.3 说明（Miro 21:46 P1/P2/P2 收口）**：本轮**无 SQL 变化**——沿用上述 v0.2 最小 Diff（`evidence_json` CHECK 改 `json_valid/json_type` + 追加一致性触发器）；不扩大 002 DDL；仍**未执行、未放入 `internal/storage/migrations/`**。

### 6.2 验证计划（授权后实施）

1. 迁移前：确认 `schema_migrations` 处于 001 状态且 checksum 一致；确认无未处理 `-wal`/`-shm`；用现有备份机制对测试/合成库做迁移前一致性备份并验证可恢复（不用真实库）。
2. 迁移应用：使用既有 forward-only 迁移运行器在合成测试库从 001→002；确认版本/checksum 记录正确；重复运行不重复应用。
3. 结构断言：表 13、索引 14、触发器 19（含 `trg_collection_claim_decisions_item_consistency`）存在；FK（插入不存在 collection_item/release 失败）；CHECK（claim_ordinal 不匹配、initial 非 0、additional 0、年份覆盖无理由、evidence_json 非法 JSON/非对象失败）；UNIQUE（重复 item/claim/proposal ID 失败）；append-only（UPDATE/DELETE 触发器拒绝）；一致性触发器（审计行 `release_id`/`claim_kind` 与所引用 `collection_items` 不匹配或 item 不存在 → ABORT）。
4. 失败注入：模拟迁移事务中途错误/DDL 失败 → 事务回滚，数据库保持 001 状态可重新迁移；模拟 COMMIT 结果未知（沿用 storage `ErrMigrationOutcomeUnknown` 测试模式）→ 按 fail-closed 停止，人工核对/恢复备份。
5. 端到端存储测试：在 002 库上跑 R-003b 事务/幂等/重放/并发/过期冲突/未知结果用例；确认审计与 item 同事务、失败零残留。
6. 审计证据合同测试：`evidence_json` 正向最小键集/层级映射/无绝对路径；负向：非法 JSON/非对象、缺键、未知键、非法枚举、`ignored_candidates:null`、`file_name` 含 `/` 或 `..`、含 home 绝对路径（storage 校验拒绝 + 直连 SQL CHECK 拒绝）。
7. 未知提交结果（§5.2）：commit hook 三类注入（落盘/未落盘/不可判定）；关闭重开 DB 跨重启同提案重试，最终 1 item/1 audit/1 idem、无重复审计。

### 6.3 恢复/回滚方案

- 本仓库迁移 **forward-only**（`internal/storage/migrate.go`），无 DOWN migration。
- 迁移失败（未提交或事务回滚）：库保持迁移前状态；按既有机制重试或恢复迁移前备份。
- 迁移后需撤销：仅两条批准路径——① 恢复迁移前可信备份（需 Owner 人工批准；会丢失迁移后写入；恢复后用备份验证/一致性检查）；② Owner 批准追加前向补偿迁移（如 `003_...sql` 删除新表/触发器；同样 forward-only，须备份、演练与独立复审）；**不提供自动回滚**。因 002 纯新增表，风险范围有限，但恢复演练必须在合成数据完成并记录结果。
- **003 的定位（v0.2，按 D 决议）**：003 前向补偿迁移仅作为未来**需单独审批的恢复选项**（另行 DDL 提案 + 独立复审 + 合成库演练），**不预先承诺可无损撤销**；当前不编写、不放入 migrations。

## 7. 测试矩阵（必做；claim 幂等 / 第二份收藏为 Miro 19:54 重点）

| 编号 | 场景 | 预期结果 |
| --- | --- | --- |
| T-C01 | 首次 physical claim（k=0，选 confirmed 候选）→ approve | 新建 1 collection_item(physical)+1 audit+1 idempotency；必要目录写入（若不存在的 artist/release 按规则）；文件/归档目录零变化；摘要/输出标注 R-003b 写入 |
| T-C02 | 首次 digital claim | 1 collection_item(digital)；与同 Release physical 并存时计数数字 1/实体 1/Release 去重 1；无文件表写入 |
| T-C03 | 同一提案重复 apply（批准后） | 返回原 CollectionItem ID、Replayed，不新增 item/audit/idempotency 行 |
| T-C04 | 同 claim 键但 request_hash 不同（篡改/别提案） | 幂等冲突失败、零写入 |
| T-C05 | `--reject` / `--cancel` / dry-run | 零写入（无任何表变化） |
| T-C06 | 提案被篡改（claim 字段/`claim_id`/哈希不符） | 退出 4、零写入 |
| T-C07 | plan 后、apply 前同 Release+kind 计数变化（0→1）但提案为 initial | 事务内计数复核失败、退出 4、零写入；提示重新 plan |
| T-C08 | k=1 时 `--another-copy` 生成新提案并批准 | 新 `claim_id`/新 hash；事务校验当前计数=1 后新增第 2 件；审计 `intent=additional,existing_count=1,claim_ordinal=2` |
| T-C09 | k>0 但未加 `--another-copy` 执行 plan | 退出 2，提示已有 k 件并说明加 `--another-copy`；不产生可批准提案 |
| T-C10 | k=0 时加 `--another-copy` | 退出 2，提示无需再次取得标记 |
| T-C11 | 第二份提案过期：plan 时 k=1；apply 前另一份已成功使当前 k=2 | 事务内 current_count(2) != existing_count_at_plan(1)，退出 4 零写入 |
| T-C12 | 同一提案并发/重复 apply（含 `-race`、`-count=100`） | 仅 1 item/1 audit/1 idempotency；其余重放同一 ID；无部分写入 |
| T-C13 | 两个不同提案（不同 claim_id）同时基于 k=0 竞争 | 写事务串行化：至多一个成功（1 item）；另一个计数复核失败退出 4 零写入；不出现 2 件未确认收藏 |
| T-C14 | 第三份：k=2 时再次 `--another-copy` 新 plan | 新 claim_id/新 hash/新批准；新增第 3 件，审计 ordinal=3；与第二份提案互不冲突 |
| T-C15 | 事务中途注入失败（item 后、audit 前/审计后、idempotency 前） | 全部 rollback：0 item、0 audit、0 idempotency、目录无半条 |
| T-C16 | 未知提交结果（`ErrIdempotencyOutcomeUnknown`，§5.2 拟议合同；main 当前不存在） | 退出 5、不自动重试、不生成新 claim_id；同提案同 hash 重试安全（已提交→Replayed 原 ID；未提交→写一次），最终仅 1 条 item/1 audit/1 idem、不重复审计；commit hook 三类注入 + 跨重启验证（见 T-C28） |
| T-C17 | 事务内目录状态变化：所选 Release 被删/状态或标题/年份快照不符 | 退出 4、零写入、提示重新 plan |
| T-C18 | `--collect --choose-release <pending>` | 允许：item 关联该 pending Release，Release 状态仍 `pending_confirmation`（不升级）；审计 evidence 标注 human_selected_pending |
| T-C19 | 无 `--collect --choose-release <pending>`（R-003a 行为） | 保持原拒绝（退出 2），R-003a 行为不变 |
| T-C20 | `--new-release`（存在候选时仍强制新建） | 事务内新建 pending_confirmation Release（字段按 §1.3），不合并既有候选/既有 pending；item 关联新 Release；摘要保留被忽略候选 |
| T-C21 | 年份不一致候选：缺 `--confirm-year-mismatch` 或缺理由 | **缺 flag、缺/空白理由、或 `--mismatch-reason` 未与 `--confirm-year-mismatch` 同用 → plan 退出 2**（零写入、不落 `--out`）；**apply 阶段哈希/目录状态/年份证据与快照冲突或覆盖标记与证据不一致 → 退出 4** 零写入；补全后允许，审计记录 `year_mismatch_overridden=1` 与 `mismatch_reason`（decided_by="owner-cli"、UTC RFC3339） |
| T-C22 | 旧 proposal/v1 提案（无 claim）验证与 apply | hash 校验通过/不通过行为同 R-003a；apply 始终零写入（不进入 claim 分支） |
| T-C23 | 迁移 002 结构与约束（见 §6.2） | 001→002 成功、checksum 记录、重复迁移不重复；表 13/索引 14/触发器 19（含一致性触发器）；FK/CHECK（含 `json_valid`/`json_type`）/UNIQUE/append-only/一致性触发器全生效；失败注入回滚/恢复演练通过 |
| T-C24 | 源文件/归档目录副作用断言 | 原始文件 SHA-256 不变、归档根无新增/移动、目录库仅预期新增行（item/audit/idempotency/必要目录行） |
| T-C25 | 可选 acquisition 字段 | 提供时写入对应列；未提供时 NULL；`--acquired-on` 非法格式退出 2、零写入 |
| T-C26 | 同 Release physical 与 digital 计数独立 | physical k 与 digital k 分别计数；`--another-copy` 只针对同 kind；不同 kind 不误触发/不误判相同 |

### 7.1 v0.2 整改增补用例（T-C27–T-C30；不改 T-C01–T-C26 原编号）

| 编号 | 场景 | 预期结果 |
| --- | --- | --- |
| T-C27 | 审计一致性（§5.1）：`collection_claim_decisions.release_id`/`claim_kind` 必须与所引用 `collection_items` 一致，且 `collection_items.release_id/kind` 创建后不可变 | 存储层同事务回读校验失败即回滚零写入（0 item/0 audit/0 idem/无新建目录行）；SQL 直插 `release_id` 错配、`claim_kind` 错配（item=physical、审计=digital）、item 不存在 → 002 一致性触发器 ABORT、审计 0 行；匹配时 1/1/1；**不可变边界**：claim 写入路径对 `collection_items` 只 INSERT 不 UPDATE，既有 item 行字段（含 release_id/kind/updated_at）写入前后不变，代码审计无 `UPDATE collection_items`；未来若需变更 release_id/kind 须另设历史审计一致性维护机制（本轮不加 DDL） |
| T-C28 | 未知提交结果严格判定（§5.2，`ErrIdempotencyOutcomeUnknown`，拟议） | **连接隔离**：COMMIT 报错立即销毁连接、不复用、不采信可疑连接上的 ROLLBACK；复核只用**新连接只读 SELECT**（5s `WithoutCancel`）。**判定（fail-closed）**：任何查询错误/超时/`SQLITE_BUSY`/连接失败 → unknown（不得判未提交）；仅当全部查询成功且**完整目标态**（幂等行同 `request_hash` + item 的 `release_id/kind` 一致 + 恰 1 行 audit 一致）→ 成功返回；仅当全部查询成功且**完整前态**（无幂等行/无 audit/无计划 item/`new_pending` 无新建目录行）→ 包装 commit error（可重试）；**矛盾状态**（幂等行缺 item、hash 不同、有 audit 无 item、有 item 无 audit、多行、item 与 audit 不一致、`new_pending` 半套目录行）→ unknown，不修复不删行。测试：commit hook 三类注入 + 矛盾矩阵 ④–⑧（见 §5.2）；CLI exit 5、不自动重试、不换 `claim_id`；同提案同 hash 重试 + 关闭重开 DB 跨重启一致，最终恒 1 item/1 audit/1 idem、无重复审计 |
| T-C29 | `evidence_json` 合同（§5.3，`evidence/v1`） | 正向：最小必填键齐全、层级映射正确（4 条路径）、`ignored_candidates` 为 `[]`、无绝对路径/home/归档根、`decided_by="owner-cli"`、UTC RFC3339；负向：非法 JSON、非对象、缺键、未知顶层键、非法枚举、`ignored_candidates:null`、`file_name` 含 `/` 或 `..`、含 home 路径 → 写入前校验拒绝或直连 SQL CHECK（`json_valid`/`json_type`）失败 |
| T-C30 | 收藏与归档解耦（§5.5）+ R-003a v1 兼容 | `plan --collect` 省略 `--archive-root` 成功且不计算归档预览；claim `apply` 始终校验源 SHA-256（改源→exit 4 零写入）；`archive_root` 为空跳过归档根/目标冲突检查并摘要明示“未提供归档根：跳过归档目标冲突检查（仅登记收藏账本，不复制文件）”；`archive_root` 非空且缺失/冲突→exit 4；R-003a v1 无 `--collect` 路径行为/摘要/退出码/哈希逐字节不变（空 `archive_root` 仍 exit 4） |
| T-C31 | `new_pending` 路径事务顺序与回滚（§5.6，v0.3） | 成功：同一写事务内按顺序创建必要 Artist→pending Release→`release_artists`→确认新 Release 同类计数==0==`existing_count_at_plan`→插入 item→回读校验→插入 audit→幂等行→提交；既有候选/既有 Release/Artist 字段与状态不变；摘要提示“可能存在同名待确认记录”；失败注入（建 Release 后/插 item 后/插 audit 前等）→ 整事务回滚：0 新 Release、0 `release_artists`、0 item、0 audit、0 idem（新建 Artist 也回滚为 0）；同提案重放/跨重启重试不新建第二个 Release/Artist |

## 8. 验收标准与门禁

- 仅显式 `--collect` + `--approve --confirm-hash` 才写账本；其余（plan/dry-run/reject/cancel/校验失败/冲突/事务失败）零写入；事务内目录/计数复核不可绕过。
- 重放返回原 CollectionItem ID；有意第二份必须新提案（`--another-copy`）+ 新 `claim_id`/hash + 再次人工批准；不出现未确认重复。
- 新本地 Release 一律 pending_confirmation；不自动升级 confirmed；pending 关联需显式选择；年份不一致需显式确认+理由并记录。
- 审计仅 append-only（触发器拒绝 UPDATE/DELETE），与业务行同事务；不复用 `identity_decisions`；失败无半条。
- **审计一致性（v0.2/v0.3，§5.1）**：审计行 `release_id`/`claim_kind` 必须与其 `collection_items` 行一致——同事务回读校验 + 002 一致性触发器兜底；负向测试（SQL 直插错配/不存在 item、应用层注入错配回滚）全过；**`collection_items.release_id`/`kind` 创建后不可变**（R-003b 只 INSERT 不 UPDATE，既有 item 不变；未来变更须另设历史审计一致性维护机制）。
- **未知提交结果（v0.3，§5.2，拟议合同）**：连接隔离（COMMIT 报错即销毁连接、不复用）+ 新连接只读复核（5s `WithoutCancel`）；任何查询错误/超时/BUSY/连接失败 → `ErrIdempotencyOutcomeUnknown`，不得仅凭未查到判未提交；完整目标态→成功、完整前态→包装 commit error、矛盾状态→unknown；CLI exit 5、不自动重试、不换 `claim_id`；三类故障注入 + 矛盾矩阵 + 同提案重试 + 跨重启验证全过（T-C28）。
- **`new_pending` 事务顺序（v0.3，§5.6）**：`existing_count_at_plan=0` 的新建 Release 路径在同一写事务内按“建 Artist→建 pending Release→release_artists→确认新 Release 同类计数==0→item→回读校验→audit→idem→提交”执行；任一步失败整事务回滚，无 Artist/Release/release_artists/item/audit/idem 半条；重放/跨重启不新建第二个 Release（T-C31）。
- **`evidence_json` 合同（v0.2，§5.3）**：`evidence/v1` 最小必填键、层级映射、`json_valid`/`json_type` CHECK、路径脱敏与负向测试全过；`decided_by="owner-cli"`、时间为 UTC RFC3339。
- **收藏与归档解耦（v0.2，§5.5）**：claim apply 始终校验源 SHA-256；仅 `archive_root` 非空时检查归档根/目标冲突；为空不阻止登记并摘要明示；R-003a v1 路径/输出/退出码/哈希不变。
- **年份不一致退出码（v0.2）**：缺/空白/自相矛盾参数 → plan exit 2（零写入不落 `--out`）；apply 阶段状态/证据冲突 → exit 4 零写入。
- 源文件/归档目录零副作用；R-003a 行为/文案/退出码与 proposal/v1 兼容性测试全过。
- 门禁：`gofmt -l .` 空、`go vet ./...`、`go test ./... -count=1 -v`（带/不带 `MUSICLIB_TEST_ALBUM`）、`CGO_ENABLED=1 go test ./... -count=1 -race`、关键并发/幂等用例 `-count=100`、`CGO_ENABLED=0 GOOS=linux GOARCH=amd64/arm64 go build ./...` 全过；无新依赖、无既有表 DDL 改动。
- 实现前：TD-1 + TD-3 已独立复审并合入（PR #16，merge `db171e6`）；R-003b 实现 PR 保持 OPEN 待独立复审，不自动合并。

## 9. 实施依赖、顺序与需 Owner 批准

- 顺序：本任务卡 + 拟议 SQL 提交复核 → Owner 批准任务卡/迁移 002 DDL/R-003b 实现授权 → 实现 PR（迁移 002 + core/storage/app + 测试；不执行真实库迁移，只测试库验证）→ 独立复审 → 合并（Owner 明确授权）→ 后续 R-004/R-005/DEV-006 各自另行授权。
- 本卡交付的拟议 SQL 仅为审查文本，**未放入 migrations、未执行**；当前 R-003b/R-004/R-005/DEV-006 仍未授权。
- **已定决策（D1–D5，Miro 2026-12-26 21:29）**：
  - **D1** 参数命名按现任务卡保留（`--collect physical|digital`、`--choose-release`、`--new-release`、`--another-copy`、`--confirm-year-mismatch`、`--mismatch-reason`、`--acquisition-channel`、`--acquired-on`、`--notes`）。
  - **D2** 幂等键 `claim_id`、`scope="r003b.claim"`、`request_hash`=提案哈希；`proposal_id` 保留 UNIQUE 但不作为幂等 key。
  - **D3** 002 SQL 待本 v0.2 审计一致性（§5.1）与 `evidence_json` 合同（§5.3）关闭后**最终确认**；§6.1 的最小 SQL Diff 供确认，确认前不视为定稿。
  - **D4** R-003b 业务实现与迁移 002 尚未授权；ML-D 继续 blocked；完成 ML-A 修订与最终复审后再决定是否授权实现及仅合成/测试库的迁移演练；真实目录库迁移必须另行批准。
  - **D5** 首版 digital claim 只登记独立拥有事实（≠数字副本/备份）；新建 pending Release 不自动去重合并，但摘要必须提示“可能存在同名待确认记录”。
  - 003 前向补偿迁移仅作为未来需单独审批的恢复选项，不预先承诺可无损撤销。
- **仍待 Owner/Copilot 最终确认**：v0.3 修订（21:46 三点收口：§5.2 严格判定、§5.1 不可变边界、§5.6 `new_pending` 顺序；SQL 无变化，沿用 v0.2 最小 Diff）与 D3 的 002 SQL 最小 Diff；以及 D4 的实现/迁移授权决定。除此之外，参数命名、幂等键、退出码 2/4 划分、evidence 结构、归档根策略、审计一致性/不可变边界、new_pending 顺序均已冻结，不再作为未决项。
