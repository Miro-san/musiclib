# DEV-003R 修订变更日志（Core 设计稿）

> **状态：设计已批准（Q1/Q3/Q6，Owner Miro Yang 邮件 2026-12-26 03:12）／未实现、未测试** — 本文件记录按 Copilot 评审意见（Miro Yang 转达，邮件 2026-12-26 02:51「DEV-003R｜Qwen4-Max Core 设计修订指令」）所做修订；批准 ≠ 已实现或数据库约束已测试通过，其余待决项（Q2/Q4/Q5/Q7）仍待 Owner 批准。
> 本卡只改设计 Markdown，**不写业务代码、不建/改 DB、不加依赖、不访问真实曲库、不推送远程、不分派 DEV-004**。
> 基线：修订前 HEAD `16d9ce9e4357f904205d4965050c3b4921726196`（DEV-003 四稿）。历史修订记录保留；Q1/Q3/Q6 后经 Owner 于 2026-12-26 03:12 邮件批准（设计已批准，未实现、未测试）；勘误见文末。

## 修订范围

仅修改 `docs/design/DEV-003-{DOMAIN,SQLITE,API,REVIEW}.md`，新增本文件。未触碰任何 `.go`/`go.mod`/`go.sum`。

---

## R1 — 审计/证据/偏好不可删除

**原问题**：`display_preference_history.preference_id` 用 `ON DELETE CASCADE`，与"追加式审计禁删"触发器冲突——删除偏好会触发级联删历史，又被历史禁删触发器 ABORT，语义自相矛盾；且 `source_metadata_id`/`superseded_by` 用 `ON DELETE SET NULL` 会在证据/映射被删时静默断开来源链。

**修订决定**：
- 偏好历史 FK 改 `ON DELETE RESTRICT`；偏好与历史均**不可物理删除**（新增 `trg_pref_no_delete`），未来停用走软标记。
- 证据引用 FK（`artist_aliases.source_metadata_id`、`external_identities.source_metadata_id`、`superseded_by`）一律 `SET NULL → RESTRICT`。
- 映射 `external_identities` 禁物理删（`trg_extid_no_delete`），仅 status 软删除（superseded/conflict）。
- 新增 ADR-011。

**备选**：保留 CASCADE + 删除前手动归档历史（复杂、易漏）；或允许删偏好但历史独立无 FK（失去引用完整性）。均不如 RESTRICT + 禁删简洁可靠。

**风险**：被证据/偏好引用的实体事实上不可删（个人收藏场景可接受；身份变更走 merge/split 软流程，不删证据）。

**测试**：S15（审计禁改删）、S17（删偏好/历史被拒）、S18（删证据/映射被拒）。

**影响章节**：SQLITE §1/§3 DDL/§3.1/§4.8；DOMAIN §3.1/§4/§5.1/ADR-008/011；REVIEW I4/S15/S17/S18。

---

## R2 — 幂等状态机简化

**原问题**：原设计持久化 `in_progress`/`failed` 状态并含"崩溃后接管 in_progress"恢复分支。但幂等行与业务行同事务原子提交，崩溃/回滚后两者皆不存在——`in_progress`/`failed` 是**不可达的持久状态**，恢复分支永不触发，徒增复杂度与测试负担。

**修订决定**：
- `idempotency_keys` 只存 completed 结果：`(scope, key, request_hash, response_json NOT NULL, entity_id, created_at)`，删除 `status`/`completed_at`。
- 行为表：键不存在→同事务写业务+幂等行；同键同摘要→重放；同键不同摘要→IDEMPOTENCY_CONFLICT；并发同键→`BEGIN IMMEDIATE` 串行化 + 锁内复查；回滚/崩溃→两者皆无，重试恰好一次。
- 给出事务伪代码 + 故障注入测试 T1–T5。
- 移除错误码 `IDEMPOTENCY_IN_PROGRESS`。

**备选**：保留两阶段（先写 in_progress 再写业务）——会留悬挂态，需额外恢复逻辑，违背原子性初衷。

**风险**：并发同键依赖 SQLite 单写者 + BEGIN IMMEDIATE；锁内复查必须覆盖"初查与 BEGIN 之间他人已提交"的竞态（伪代码已含）。

**测试**：S9 + T1（提交前崩溃）/T2（约束失败回滚）/T3（并发同键同摘要）/T4（同键不同摘要）/T5（跨重启重放）。

**影响章节**：SQLITE §3 DDL/§3.1/§4.7/§4.11；DOMAIN §6/ADR-010；API §2.4/§2.5；REVIEW S9/备选取舍。

---

## R3 — 多态引用完整性（推荐方案 B：触发器）

**原问题**：原 ADR-003 用"多态 + 应用层强制 + 事后审计查询"（方案 C）。孤儿只能在事后审计发现，无法在写入时阻止；并发删除或应用 bug 可产生孤儿证据/映射/偏好。

**方案对比**：
- **A 每实体专表**（artist_source_metadata / release_… / item_… ×3）：DB 级 FK 最强，写入/删除均自动约束；代价表数×3、每新增实体类型需迁移、跨实体证据需 UNION。
- **B 多态 + SQLite 触发器**（推荐）：INSERT/UPDATE 校验 entity 存在（不存在 RAISE ABORT）；父实体 DELETE 校验无引用（有引用 RAISE ABORT）。写入时即阻止孤儿，单表集合不爆炸；代价触发器维护 + 少量写开销，新增 entity_type 需扩展分支。
- **C 多态 + 应用层 + 事后审计**（原方案）：最省 schema，但无法在写入时阻止孤儿，仅事后发现。

**修订决定**：采用 **B**。新增触发器：
- `trg_source_metadata_ref_ins`、`trg_extid_ref_ins/upd`、`trg_pref_ref_ins/upd`（写入校验；P0 拒绝 entity_type=recording/work，对应表未建）。
- `trg_artists_del_protect`、`trg_releases_del_protect`、`trg_items_del_protect`（父实体删除保护）。
- §4.9 审计查询降为兜底自检（应恒 0 行）。

**风险**：触发器分支需反例测试全覆盖；未来新增 entity_type 必须同步加触发器分支（已在 Q6 风险注明）。

**测试**：S19（孤儿写入被拒、recording/work P0 被拒、审计 0 行）。

**影响章节**：SQLITE §1/§3 DDL/§3.1/§4.9；DOMAIN §5.2/ADR-003；REVIEW Q6/备选/S19。

---

## R4 — Work/Recording 不冻结 1:N

**原问题**：原设计 `recordings.work_id` 单 FK 把 Work↔Recording 冻结为 1:N。一条录音可能涉及多个作品/乐章（组曲、medley），同作品可被多次录音；1:N 无法表达且未来重构成本高。

**修订决定**：未来用 N:M 关联表 `recording_works(recording_id, work_id 可空, position, role)`（DDL 形状不变，仅精确措辞，Owner 2026-12-26 方案 A）：
- **无 recording_works 行** ＝ 该录音暂无作品链接信息（默认状态，unknown）；一条录音可 0..N 个作品链接。
- **work_id 为 NULL 的行** ＝ 占位槽：该 position 确有作品但尚未识别。
- **"作品归属 unknown" 的查询口径** ＝ 无行，或全部行的 work_id 均为 NULL。
- `role` ∈ primary/movement_of/medley_part/arrangement_of/other；组曲层级仍由 `works.parent_work_id` 表达，乐章录音可链接乐章作品 + 可选父组曲。
- `UNIQUE(recording_id, position)` 保证同一录音多个占位行 position 必须不同；NULL 行不参与部分唯一索引 `ux_recording_works_active`（`(recording_id, work_id) WHERE work_id NOT NULL`）。
- 匹配/统计逻辑不得把 NULL 占位当作"确认无作品"。
- **P0 仍不建这些表**（仅设计预留）。

**备选**：保留 1:N + 未来迁移到 N:M（需数据迁移、风险高）；或 P0 即建（超范围）。

**风险**：N:M 查询/计数稍复杂；但 P0 不建表，无即时成本，扩展点已留。

**测试**：S24（设计级，一录音多作品/乐章；P0 验证不破坏边界）。

**影响章节**：SQLITE §6 未来 DDL；DOMAIN §3.2/§3.3 ERD/§3.4/ADR-006；REVIEW Q3/S24。

---

## R5 — API 合同消歧

**原问题**：(a) `schema_version` 同时被当作 DB 版本与 API 版本，语义混淆；(b) cursor 分页未说明并发插入/删除下的保证边界；(c) `SetArtistDisplayPreference` 是否递增 `Artist.version`、`ExpectedVersion` 如何校验未明确；(d) `LinkExternalIdentity` 人工确认审计的存储位置与字段未落地（原 match_decisions 为预留表，P0 无审计落点）。

**修订决定**：
- **版本分离**：`meta.schema_version`（int，DB 迁移版本）与 `meta.contract_version`（semver string，如 "1.0.0"，API 合同版本）独立演进；`ServiceInfo` 增 `ContractVersion`；所有 JSON 示例 meta 补 `contract_version`。
- **分页边界**：keyset cursor 保证稳定排序 + 同一 id 至多出现一次（不重），但**不提供跨页快照隔离**（membership 可变）；完全一致快照只在单只读事务内（如 GetCollectionStats）。
- **偏好版本**：`SetArtistDisplayPreference` 同事务递增所属 `Artist.version`（使缓存 ArtistDTO 失效）；`ExpectedVersion` 若提供须等于当前 Artist.version，否则 CONFLICT；偏好+history+version 一个事务。
- **身份裁决审计**：新增 P0 追加式表 `identity_decisions`（external_identity_id FK RESTRICT、action、provider、entity_type、external_id、internal_id、reason 必填、decided_by、decided_at、证据引用、created_at），与映射变更同事务，禁改删。`LinkExternalRequest` 增 `DecidedBy` 必填。**P0 表数 11→12**（Q1 更新；R5 前按物理表计 11 张，新增 identity_decisions 后 12 张；计数口径见文末勘误）。

**备选**：审计复用 external_identities 行内字段（无法承载多次裁决历史）；或推迟到 match_decisions（P0 无审计落点，违背 I6）。

**风险**：新增 identity_decisions 使 P0 表集 +1（Q1 已于 2026-12-26 03:12 获 Owner 批准；设计已批准，未实现、未测试）；contract_version 治理需在实施卡冻结升级规则。

**测试**：S20（版本独立）、S21（分页并发边界）、S22（偏好递增 version）、S23（身份链接落审计）。

**影响章节**：API §2.1/§2.2/§2.3/§2.4/§2.5/§3.1/§3.2/§4；SQLITE §3 DDL/§3.1；DOMAIN §3.1/§5.3/ADR-002；REVIEW Q1/I6/S20–S23。

---

## 门禁与状态

- 仅改 4 份设计 Markdown + 新增本文件；无 Go/go.mod/go.sum 改动；未执行 SQL/未建 DB/未加依赖/未访问真实曲库/未启动服务/未推送远程/未分派 DEV-004。
- 只读校验：`gofmt -l .` 空、`go vet ./...` 通过、`go test ./...` 通过（见 REVIEW §8）。
- 状态：**Q1（12 表）/Q3（N:M）/Q6（方案 B）已获 Owner（Miro Yang）邮件 2026-12-26 03:12 批准／未实现、未测试**；批准 ≠ 已实现、已测试通过或全部细节已冻结；DDL 由 DEV-004 落地，实现与测试属后续卡；其余待决项（Q2/Q4/Q5/Q7）仍待 Owner 批准。

---

## 勘误（2026-12-26，依据 Owner 邮件 2026-12-26 03:12）

- **P0 表数统计修正（11 → 12）**：旧统计把 `display_preferences` 与 `display_preference_history` 合并计为一张（写作 `display_preferences(+history)`），导致少数一张。按统一物理 `CREATE TABLE` 计数口径（含 `schema_migrations`；`display_preference_history` 为独立表，不与 `display_preferences` 合并计数），P0 = **12 张表**：artists, artist_aliases, releases, release_artists, collection_items, display_preferences, display_preference_history, external_identities, source_metadata, identity_decisions(R5), idempotency_keys, schema_migrations。
- 本文 R5 的旧文 `P0 表数 10→11` 及 Q1 的旧文 `11 表` 已按上述口径修正为 `11→12` / `12 表`；任何历史记录保留原文引用（如 `10→11`、`11 表`）时，须标注为**勘误前口径**（旧口径把 preferences(+history) 合并计为一张，不代表当前统计）。
- **NULL work_id 语义精确化（方案 A，只改措辞，不改 DDL 形状）**：`recording_works` 的列、可空性、索引、CHECK 均不变；无行 = 该录音暂无作品链接信息（默认状态，unknown）；`work_id` 为 NULL 的行 = 占位槽（该 position 确有作品但尚未识别）；"作品归属 unknown" 查询口径 = 无行，或全部行的 `work_id` 均为 NULL；NULL 行不参与部分唯一索引 `ux_recording_works_active`，允许同一录音多个占位行且 position 必须不同（由 `UNIQUE(recording_id, position)` 保证）；匹配/统计逻辑不得把 NULL 占位当作"确认无作品"。P0 仍不建此表。
- **批准状态**：Q1/Q3/Q6 已获 Owner（Miro Yang）邮件 2026-12-26 03:12 批准；批准仅指设计获批，**不代表已实现、已测试通过或全部细节已冻结**；API 合同仍为设计参考，服务实现属后续卡。