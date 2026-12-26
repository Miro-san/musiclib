# R-003b 最终实施任务卡：用户显式“加入收藏”最小闭环（待复核·未授权实现）

- **状态**：**最终任务卡待复核；未授权实现、未授权执行迁移 `002`、未授权合并实现 PR**（Miro 19:54《R-003b 方案复审意见与下一步执行指令》Approved with Changes；实现与迁移须另行明确授权）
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
- `--another-copy`：用户唯一需要表达的“我再买/再取得了一份”（不输入 N，不计算序号）；系统内部生成新 `claim_id`、记录 `existing_count_at_plan` 并在审计写下内部 `claim_ordinal = existing_count_at_plan + 1`。
  - 目录库已有同 Release+kind 的 `CollectionItem`（k>0）而**未加** `--another-copy`：`plan` 退出 2 并提示“该 Release 已有 k 件 kind 收藏；如确为再次取得一份独立收藏，请加 --another-copy 重新生成提案；否则请取消”；不生成可批准提案。
  - 当前无同类收藏（k=0）而加了 `--another-copy`：`plan` 退出 2 提示“尚无同类收藏，不需要 --another-copy”。
  - 加 `--another-copy` 且 k>0：生成**新提案**（新 `claim_id`、新 `request_hash`、`claim_intent=additional`、`existing_count_at_plan=k`）；摘要明确“该 Release 已有 k 件同类收藏；本次为有意再次取得，将新增第 k+1 件，需要重新人工批准”。
- `--choose-release`：仍需在候选列表内；`--collect` 时允许选择 `pending_confirmation` 候选（待确认版次，不升级状态）；无 `--collect` 时保持拒绝 pending。
- `--new-release`：不可与 `--choose-release` 同用；摘要显示全部候选及“将新建 pending_confirmation Release，不合并到既有候选”的风险说明。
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
- `proposal_id` 沿用现有由 `request_hash` 派生（`prp_...`）；R-003b 幂等键使用 `claim_id`（与 `proposal_id` 一一对应）或统一用 `proposal_id`；实现前最终二选一并在测试固定（推荐 `key = claim_id`，scope=`r003b.claim`，request_hash=提案哈希）。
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
  5. 插入 `collection_claim_decisions` 1 行（证据 JSON、claim 信息、年份覆盖理由、提案/批准摘要）；
  6. `RunIdempotent` 同事务写 idempotency 结果行并提交。
- 任何步骤失败 → 全部 rollback，零写入（无 item/audit/目录半条/idempotency）；校验失败 4（或 3）；缺 `--confirm-hash` 3；`--reject`/`--cancel` 不开启写事务。
- `ErrIdempotencyOutcomeUnknown`：退出 5，报告“提交结果未知，请勿更换提案重试；可用同一提案重试或核对备份”；不自动重试；同一提案重试安全且最终仅 1 条记录。
- `--approve` 必须同时满足：显式 flag、`--confirm-hash` 严格等于重算 `request_hash`、`status=ready_for_approval`、无冲突/待确认；否则零写入。

## 6. 迁移 002：拟议 SQL 与验证/恢复方案

### 6.1 待审 SQL（未执行、未放入 migrations）

完整拟议 SQL 见：`docs/design/proposed-sql/002_collection_claim_decisions.sql`（仅新增 `collection_claim_decisions` 表、2 个索引、2 个 append-only 触发器；字段含 `claim_id`、`proposal_id`、`request_hash`、`claim_kind`、`claim_intent`、`existing_count`、`claim_ordinal`、`release_resolution`、`edition_evidence_level`、`year_mismatch_overridden`、`mismatch_reason`、`decided_by`、`decided_at`、`evidence_json`、`notes`、`created_at`；CHECK 约束含 `claim_ordinal = existing_count + 1`、initial/additional 与计数一致、年份覆盖与理由一致性；`UNIQUE(collection_item_id/claim_id/proposal_id)`；FK RESTRICT）。表名/字段/约束以该 SQL 文本供独立复审；**不得在数据库执行，也不得复制进 `internal/storage/migrations/` 直至获授权**。

### 6.2 验证计划（授权后实施）

1. 迁移前：确认 `schema_migrations` 处于 001 状态且 checksum 一致；确认无未处理 `-wal`/`-shm`；用现有备份机制对测试/合成库做迁移前一致性备份并验证可恢复（不用真实库）。
2. 迁移应用：使用既有 forward-only 迁移运行器在合成测试库从 001→002；确认版本/checksum 记录正确；重复运行不重复应用。
3. 结构断言：表/索引/触发器存在；FK（插入不存在 collection_item/release 失败）；CHECK（claim_ordinal 不匹配、initial 非 0、additional 0、年份覆盖无理由等失败）；UNIQUE（重复 item/claim/proposal ID 失败）；append-only（UPDATE/DELETE 触发器拒绝）。
4. 失败注入：模拟迁移事务中途错误/DDL 失败 → 事务回滚，数据库保持 001 状态可重新迁移；模拟 COMMIT 结果未知（沿用 storage `ErrMigrationOutcomeUnknown` 测试模式）→ 按 fail-closed 停止，人工核对/恢复备份。
5. 端到端存储测试：在 002 库上跑 R-003b 事务/幂等/重放/并发/过期冲突/未知结果用例；确认审计与 item 同事务、失败零残留。

### 6.3 恢复/回滚方案

- 本仓库迁移 **forward-only**（`internal/storage/migrate.go`），无 DOWN migration。
- 迁移失败（未提交或事务回滚）：库保持迁移前状态；按既有机制重试或恢复迁移前备份。
- 迁移后需撤销：仅两条批准路径——① 恢复迁移前可信备份（需 Owner 人工批准；会丢失迁移后写入；恢复后用备份验证/一致性检查）；② Owner 批准追加前向补偿迁移（如 `003_...sql` 删除新表/触发器；同样 forward-only，须备份、演练与独立复审）；**不提供自动回滚**。因 002 纯新增表，风险范围有限，但恢复演练必须在合成数据完成并记录结果。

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
| T-C16 | 未知提交结果（`ErrIdempotencyOutcomeUnknown`） | 退出 5、不自动重试；同提案重试安全，最终仅 1 条 item；不重复审计 |
| T-C17 | 事务内目录状态变化：所选 Release 被删/状态或标题/年份快照不符 | 退出 4、零写入、提示重新 plan |
| T-C18 | `--collect --choose-release <pending>` | 允许：item 关联该 pending Release，Release 状态仍 `pending_confirmation`（不升级）；审计 evidence 标注 human_selected_pending |
| T-C19 | 无 `--collect --choose-release <pending>`（R-003a 行为） | 保持原拒绝（退出 2），R-003a 行为不变 |
| T-C20 | `--new-release`（存在候选时仍强制新建） | 事务内新建 pending_confirmation Release（字段按 §1.3），不合并既有候选/既有 pending；item 关联新 Release；摘要保留被忽略候选 |
| T-C21 | 年份不一致候选：缺 `--confirm-year-mismatch` 或缺理由 | 退出 2/4 拒绝，零写入；补全后允许，审计记录 `year_mismatch_overridden=1` 与 `mismatch_reason` |
| T-C22 | 旧 proposal/v1 提案（无 claim）验证与 apply | hash 校验通过/不通过行为同 R-003a；apply 始终零写入（不进入 claim 分支） |
| T-C23 | 迁移 002 结构与约束（见 §6.2） | 001→002 成功、checksum 记录、重复迁移不重复；FK/CHECK/UNIQUE/append-only 触发器全生效；失败注入回滚/恢复演练通过 |
| T-C24 | 源文件/归档目录副作用断言 | 原始文件 SHA-256 不变、归档根无新增/移动、目录库仅预期新增行（item/audit/idempotency/必要目录行） |
| T-C25 | 可选 acquisition 字段 | 提供时写入对应列；未提供时 NULL；`--acquired-on` 非法格式退出 2、零写入 |
| T-C26 | 同 Release physical 与 digital 计数独立 | physical k 与 digital k 分别计数；`--another-copy` 只针对同 kind；不同 kind 不误触发/不误判相同 |

## 8. 验收标准与门禁

- 仅显式 `--collect` + `--approve --confirm-hash` 才写账本；其余（plan/dry-run/reject/cancel/校验失败/冲突/事务失败）零写入；事务内目录/计数复核不可绕过。
- 重放返回原 CollectionItem ID；有意第二份必须新提案（`--another-copy`）+ 新 `claim_id`/hash + 再次人工批准；不出现未确认重复。
- 新本地 Release 一律 pending_confirmation；不自动升级 confirmed；pending 关联需显式选择；年份不一致需显式确认+理由并记录。
- 审计仅 append-only（触发器拒绝 UPDATE/DELETE），与业务行同事务；不复用 `identity_decisions`；失败无半条。
- 源文件/归档目录零副作用；R-003a 行为/文案/退出码与 proposal/v1 兼容性测试全过。
- 门禁：`gofmt -l .` 空、`go vet ./...`、`go test ./... -count=1 -v`（带/不带 `MUSICLIB_TEST_ALBUM`）、`CGO_ENABLED=1 go test ./... -count=1 -race`、关键并发/幂等用例 `-count=100`、`CGO_ENABLED=0 GOOS=linux GOARCH=amd64/arm64 go build ./...` 全过；无新依赖、无既有表 DDL 改动。
- 实现前：TD-1 + TD-3 已独立复审并合入（PR #16，merge `db171e6`）；R-003b 实现 PR 保持 OPEN 待独立复审，不自动合并。

## 9. 实施依赖、顺序与需 Owner 批准

- 顺序：本任务卡 + 拟议 SQL 提交复核 → Owner 批准任务卡/迁移 002 DDL/R-003b 实现授权 → 实现 PR（迁移 002 + core/storage/app + 测试；不执行真实库迁移，只测试库验证）→ 独立复审 → 合并（Owner 明确授权）→ 后续 R-004/R-005/DEV-006 各自另行授权。
- 本卡交付的拟议 SQL 仅为审查文本，**未放入 migrations、未执行**；当前 R-003b/R-004/R-005/DEV-006 仍未授权。
- 待确认（如有阻塞集中列出）：① `--another-copy` 与 `--confirm-year-mismatch`/`--mismatch-reason`、可选字段参数的命名是否认可；② 幂等 key 用 `claim_id`（推荐）还是 `proposal_id`；③ 审计表字段/SQL 是否需调整；④ 实现授权与迁移批准。
