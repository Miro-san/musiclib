# DEV-003 评审稿：不变量追溯 / 场景矩阵 / 备选与待批准问题

> **状态：设计已批准（Q1/Q3/Q6，Owner Miro Yang 邮件 2026-12-26 03:12）／未实现、未测试** — 本文档为评审与设计参考；其余待决项（Q2/Q4/Q5/Q7）仍待 Owner 批准。
> **本卡未实现任何业务代码、未加依赖、未建/改真实数据库、未访问真实曲库、未推送远程、未分派 DEV-004。**
> 配套：`DEV-003-DOMAIN.md`、`DEV-003-SQLITE.md`、`DEV-003-API.md`。
> **DEV-003R 修订**：已按 Copilot 评审修订 R1–R5（审计不可删/幂等简化/多态触发器/Work-Recording N:M/API 消歧），详见 `DEV-003R-CHANGELOG.md`；Q1/Q3/Q6 已获 Owner 批准（Miro Yang 邮件 2026-12-26 03:12），实现与测试未完成。

## 1. 基线核实记录（只读，实际执行）

| 项 | 实际值 | 与 DEV-002 报告对比 |
| --- | --- | --- |
| Git branch | `main` | 一致 |
| HEAD（设计前） | `94cd865b11425fb0508204f1b9d37797b169c4b5` | **差异**：DEV-002 报告称 `ecdd19bd4d113209cbc98b6c48fdf4c11d4d3c36`；实际多出一个 commit `94cd865`（导入 v0.5 产品基线 `docs/PRODUCT.md`）。属合法增量，**未重置/覆盖**。 |
| working tree（设计前） | clean | 一致 |
| module path | `example.com/musiclib`（占位） | 一致 |
| Go 版本 | `go1.27.5 linux/arm64` | 一致 |
| `docs/PRODUCT.md` | v0.5 Markdown 基线，17627 字节，与随附 `MusicLib_v0.5_PRODUCT.md` `cmp` 逐字节一致 | 已导入（commit `94cd865`） |
| `docs/design/`（设计前） | 不存在 | 无覆盖风险 |
| 文档行数 | PRODUCT 223 / ARCHITECTURE 40 / AGENTS 41 | — |

**产品基线读取确认**：已完整读取 `docs/PRODUCT.md`（v0.5），无 blocker；Word 原基线需 SharePoint 登录未逐条读取，若与 Markdown 版冲突由 Owner 裁决（本稿未发现实质冲突）。

## 2. Core 不变量追溯（产品 → 设计）

| # | 产品不变量（PRODUCT 出处） | 设计对应 | 文件/节 |
| --- | --- | --- | --- |
| I1 | 实体与抓轨不重复计数（§3.1/3.2） | CollectionItem 仅"独立取得"建行的；抓轨文件 `role='rip'` 挂原实体 Item，不新建 digital 行；服务层无"抓轨生成收藏"入口 | DOMAIN §3.1；SQLITE §3.2/3.3；API §3.1 |
| I2 | 外部 ID 不是主键（§1.1/§6） | 所有 PK=内部 UUID；外部 ID 仅 `external_identities` 映射 | DOMAIN ADR-001/§5.2；SQLITE §3 |
| I3 | 原件只读（§1.1/§7） | P0 无文件写 API；File 仅定位/哈希/校验；未来写入走 Plan→Approve→Stage→Verify→Commit→Audit | DOMAIN §1/§3.2；API §3 预留 |
| I4 | 用户偏好与来源事实分离（§1.1/§6.1） | `display_preferences`(+history) 与 `source_metadata`(追加式) 分表；`credited_name`/`source_credit` 别名永不被偏好覆盖；偏好/历史/证据不可物理删（R1） | DOMAIN §5.1；SQLITE §3/§4.8/§4.10 |
| I5 | 未知是合法匹配结果（§1.1/§6） | 匹配等级含 `unknown`；`FindCandidateReleases`/`ResolveExternalIdentity` 证据不足返回 unknown+needs_human，`ok:true` 非错误；`releases.status='pending_confirmation'`、`release_tracks.recording_id` 可空 | DOMAIN §5.3；API §2.4/§4.5 |
| I6 | 所有生产性变更须审批（§1.1/§7） | P0 仅收藏账本 CRUD（用户主动操作）；身份关联裁决落追加式 identity_decisions（R5）；文件/归档变更属 Slice 4 Proposal/OperationLog 状态机，P0 不实现 | DOMAIN §3.2/§5.3；API §3 预留 |
| I7 | Work≠Recording≠Release≠实例≠File（§3.1） | 五类实体分离；Release 1:N Item 1:N File；Track 属 Release；无强制链式一对一 | DOMAIN §3/§3.4 |
| I8 | 不静默合并候选（§1.1/§6） | 无 UNIQUE(title,artist)；置信度仅证据提示；merge/split 只改映射+审计，不删证据 | DOMAIN §5.3/§5.4；SQLITE §3 |
| I9 | 平台中立 / CGO_ENABLED=0（§1.1/§4） | File 用 storage_root+relative_path；驱动评估优先纯 Go；DB 落 NAS 本地盘 | DOMAIN §1；SQLITE §1/§5 |
| I10 | Box/Tag 与 shelf_location 分离（§3.1） | shelf_location 内联 Item；Box/Tag 未来 N:M 预留 | DOMAIN §3.2 |

## 3. 场景测试矩阵（合成数据；≥10，含反例/边界）

> 列：输入证据 → 预期候选关系/结果 → 是否自动确认 → 收藏计数影响 → 是否需人工裁决。
> 标注 **[P0]** = P0 可测；**[预留]** = 关系已设计、表/服务在后续 Slice，P0 仅验证不破坏边界。

| # | 场景 | 输入证据 | 预期结果 | 自动确认 | 计数影响 | 人工 |
| --- | --- | --- | --- | --- | --- | --- |
| S1 [P0] | 同发行版买两张实体 CD | 同 release_id，两次 Acquire(kind=physical)，不同幂等键 | 2 个 CollectionItem，1 个 Release | 否（用户主动） | physical=2, distinct_releases=1 | 否 |
| S2 [P0/预留] | 实体 CD 抓轨 FLAC+CUE+封面 | 给 S1 的 Item 增加 files(role=rip/cue/artwork) | 新 File 行挂原实体 Item；**不新建 digital Item** | 否 | physical/digital/distinct 不变；audio_files 增加 | 否 |
| S3 [P0] | 在线商店独立购买数字版 | Acquire(kind=digital, release=R2) | 独立 digital Item，即使与实体内容部分相同也不合并 | 否 | digital=1 | 否 |
| S4 [预留] | 同录音出现在初版/再版/精选 | 同 recording_id 关联多个 release_tracks | Recording 相同，Release 不合并 | **否** | distinct_releases 按 Release 计 | 是（确认同录音） |
| S5 [预留] | 同作品不同演奏/录音 | 同 work_id，不同 recording_id | same_work ≠ same_recording | 否 | 不影响收藏计数 | 是 |
| S6 [P0] | 条码重复/目录号相似/国家年份冲突 | FindCandidates(barcode) 命中多压制 | relation=unknown 或多候选，保留线索，needs_human | **否** | 不变 | 是 |
| S7 [P0] | 外部记录修订/废止/一对多冲突 | LinkExternalIdentity 同 (provider,type,ext_id) 已 active | 内部 ID 不变；旧映射 superseded/conflict 保留 + provenance | 否 | 不变 | 是 |
| S8 [P0] | 陶喆 vs David Tao 别名 | SetArtistDisplayPreference(value=陶喆) | display_name=陶喆；credited_name/source_credit/source_metadata 原文不变；history 追加 | 否（用户偏好） | 不变 | 否 |
| S9 [P0] | 同幂等键重试 / 同键改请求 | Acquire 同键同摘要 → 重放；同键不同摘要 → 冲突 | 重放不新建第二件；改请求返回 IDEMPOTENCY_CONFLICT | — | 重试不增；冲突不增 | 否 |
| S10 [预留] | 误合并身份拆分/重关联 | 已 merge 的两 Artist 需 split | P0 不实现 merge/split API；人工流程：Owner 批准→后续卡实现工具；原始证据快照永不删，映射 superseded 可逆，收藏引用逐条复核重挂 | 否 | 复核后恢复 | **是** |
| S11 [P0] | FK 约束反例 | 删除被 release_artists 引用的 Artist / 被 Item 引用的 Release | ON DELETE RESTRICT 拒绝，返回 CONFLICT | — | 不变 | 否 |
| S12 [P0] | 迁移失败回滚 | 001 迁移中注入失败 SQL | 整事务 ROLLBACK，DB 保持迁移前；schema_migrations 无残留 | — | 不变 | 否 |
| S13 [P0] | 跨重启持久化 | 写入后关闭进程重开 | 数据/统计/幂等缓存一致可读 | — | 不变 | 否 |
| S14 [P0] | 乐观锁并发冲突 | 两请求同 ExpectedVersion 更新同一 Artist | 第二个 UPDATE 影响 0 行 → CONFLICT | — | 不变 | 否 |
| S15 [P0] | 追加式证据/审计防篡改 | UPDATE/DELETE source_metadata / preference_history / identity_decisions | 触发器 RAISE(ABORT) 拒绝 | — | 不变 | 否 |
| S16 [P0] | cursor 分页稳定性 | 同排序键多行翻页 | (sort_key,id) 决胜，不重不漏 | — | 不变 | 否 |
| S17 [P0] | 删除偏好/历史被拒（R1） | DELETE display_preferences 或 history | 触发器/RESTRICT 拒绝（CONFLICT）；历史独立保留 | — | 不变 | 否 |
| S18 [P0] | 删除证据/映射被拒（R1） | DELETE source_metadata / external_identities | 触发器拒绝；映射仅软删（status），来源链不断 | — | 不变 | 否 |
| S19 [P0] | 多态孤儿写入被拒（R3） | INSERT 证据/映射/偏好指向不存在 entity_id；或 entity_type=recording(P0) | 触发器 RAISE(ABORT)；审计查询 0 行 | — | 不变 | 否 |
| S20 [P0] | schema_version 与 contract_version 独立（R5） | info / 任意响应 meta | 同时含 schema_version(int) 与 contract_version(semver)；DB 迁移不自动改合同 | — | 不变 | 否 |
| S21 [P0] | 分页并发边界（R5） | 翻页期间插入/删除行 | keyset 不重；membership 可变（非快照隔离）；统计用单只读事务一致 | — | 不变 | 否 |
| S22 [P0] | 偏好递增 Artist.version（R5） | SetArtistDisplayPreference | 同事务 Artist.version+1；ExpectedVersion 不匹配→CONFLICT | — | 不变 | 否 |
| S23 [P0] | 身份链接落审计（R5） | LinkExternalIdentity(reason,decided_by) | 映射+identity_decisions 同事务；审计追加式禁改删 | — | 不变 | 是 |
| S24 [预留] | 一录音多作品/乐章（R4） | recording_works 多 work_id（medley/组曲） | N:M 关联；work_id 为 NULL 的行＝占位槽（该 position 确有作品但尚未识别），无行＝暂无作品链接信息（unknown）；不冻结 1:N | 否 | 不影响收藏计数 | 是 |

**统计口径可区分性验证**（SQLITE §3.3 fixture）：S1+S3 后 `physical=2, distinct_releases=2, digital=1`；S2 后 `audio_files=12` 而前三者不变 → 四个口径互不混淆，满足验收"能算出不同结果"。

## 4. P0 MVP 最小纵切（供后续 Worker 卡拆分）

1. **迁移/Repository**：`001_initial.sql`（SQLITE §3）+ schema_migrations + 连接 PRAGMA + 迁移事务/回滚测试。
2. **最小应用服务**：ArtistService / ReleaseService / CollectionService / IdentityService（API §3 P0 方法）+ 幂等 + 乐观锁。
3. **CLI**：`info / artist create|get|display-name / release create|get|search|find-candidates / collection acquire|get|list|stats / identity resolve|link`，`--json` stdout-only、稳定退出码。
4. **测试**：S1/S3/S6/S7/S8/S9/S11/S12/S13/S14/S15/S16/S17/S18/S19/S20/S21/S22/S23 用合成 fixture（含 R1–R5 反例与幂等故障注入 T1–T5）；S2/S4/S5/S10/S24 验证"不破坏边界"（P0 无对应表/服务时确认计数与映射不受影响）。
5. **不做**：PWA、文件扫描、播放器、AI、归档状态机、外部 Adapter 联网（FindCandidates P0 仅本地证据）。

## 5. 主要备选与取舍汇总

| 主题 | 推荐 | 备选 | 取舍理由 |
| --- | --- | --- | --- |
| 内部 ID | UUID v4 TEXT（crypto/rand） | ULID（时间有序）/ INTEGER 自增 | 零依赖、合并安全；个人规模 TEXT 开销可忽略（Q2） |
| P0 表集 | 12 表（按物理 CREATE TABLE 计数，含 schema_migrations 与独立的 display_preference_history；含证据/幂等/身份裁决支撑，R5） | 极简 5 表（推迟证据/裁决表） | 推迟会破坏 I4/I6/I8（Q1） |
| 证据/偏好/映射引用 | 多态 + **SQLite 触发器写入时校验**（R3 方案 B）+ 审计兜底 | A 每实体专表（强 FK）；C 仅应用层+事后审计 | B 在写入时阻止孤儿且不表数×3；C 无法阻止孤儿（Q6） |
| 条码 | 证据（releases.barcode 非唯一） | 当唯一外部身份 | 条码可跨压制复用，当身份会错误合并（ADR-004） |
| File 归属 | N:1 单一归属 | M:N file_item_links | 当前场景单归属足够且计数最简；跨实例共享留待扩展（Q4） |
| Work/Recording/Track | P0 不建表；Recording↔Work 预留 N:M recording_works（R4） | P0 就建 / 冻结 1:N | 超出 Slice 1 且诱使抢跑；冻结 1:N 阻碍组曲/medley（Q3） |
| 外部映射唯一性 | 仅 active 部分唯一，历史保留 | 全量唯一 | 全量唯一无法留外部修订轨迹（ADR-007） |
| 证据/审计可变性 | 追加式 + 触发器禁改删；偏好/映射禁物理删、历史 RESTRICT（R1） | 仅应用约定 / CASCADE 删偏好 | 触发器防未来代码破坏；CASCADE 会连带丢历史（ADR-008/011） |
| 并发 | 聚合根乐观锁 version | 悲观锁/串行化 | 单用户场景悲观锁过度（ADR-009） |
| 幂等 | 与业务同事务，仅持久化 completed（R2） | 两事务 / 持久 in_progress+failed | 原子提交后崩溃即两者皆无，消除不可达恢复分支（ADR-010） |
| SQLite 驱动 | modernc.org/sqlite（测试后 pin） | zombiezen/go-sqlite；排除 CGo 驱动 | CGO_ENABLED=0 红线（Q5） |
| 日志模式 | WAL（本地盘） | rollback journal | 读不阻塞写；NAS 共享上 WAL 不可靠故 DB 落本地盘 |

## 6. Owner 待批准选择题（推荐值 / 影响 / 风险）

> Q1/Q3/Q6 已获 Owner（Miro Yang）邮件 2026-12-26 03:12 批准；批准 ≠ 已实现或数据库约束已测试通过。其余 Q2/Q4/Q5/Q7 仍为未决，需 Owner 明确批准后才可冻结为 Architecture Decision / frozen contract。

**Q1 — P0 表集范围**（已获 Owner 批准，2026-12-26 03:12）
- 推荐：建 12 表（artists, artist_aliases, releases, release_artists, collection_items, display_preferences, display_preference_history, external_identities, source_metadata, identity_decisions[R5], idempotency_keys, schema_migrations）。计数口径：按物理 `CREATE TABLE` 计数，含 `schema_migrations`；`display_preference_history` 为独立表，不与 `display_preferences` 合并计数。
- 备选：极简 5 表，证据/幂等/裁决推迟。
- 影响：推荐方案 P0 即满足"来源事实分离/不静默合并/幂等/身份裁决可审计"。
- 风险：备选会破坏 I4/I6/I8/I9，后续需补迁移。

**Q2 — 内部主键方案**
- 推荐：UUID v4 TEXT，Go crypto/rand。
- 备选：ULID（时间有序，需自实现/依赖）；INTEGER（省空间，合并易冲突）。
- 影响：决定所有 PK 与索引形态。
- 风险：ULID 引依赖或自实现成本；INTEGER 跨库合并冲突。

**Q3 — Work/Recording/Track 与作品层级**（已获 Owner 批准，2026-12-26 03:12；NULL work_id 语义按方案 A）
- 推荐：P0 不建表；Recording↔Work 用 **N:M recording_works**（R4，work_id 可空，支持一录音多作品/乐章），不冻结 1:N；`parent_work_id` 层级预留，待古典/组曲需求再启用。
- **work_id 语义（方案 A，仅措辞，不改 DDL 形状）**：
  - **无 `recording_works` 行** ＝ 该录音暂无作品链接信息（默认状态，unknown）；
  - **`work_id` 为 NULL 的行** ＝ 占位槽：该 position 确有作品但尚未识别；
  - **"作品归属 unknown" 的查询口径** ＝ 无行，或全部行的 `work_id` 均为 NULL；
  - NULL 行不参与部分唯一索引 `ux_recording_works_active`；允许同一录音多个占位行，position 必须不同（由 `UNIQUE(recording_id, position)` 保证）；
  - 匹配/统计逻辑不得把 NULL 占位当作"确认无作品"。
- 备选：P0 即建全套音乐身份表 / 冻结 Work 1:N Recording。
- 影响：P0 聚焦收藏账本；Slice 3 再建音乐身份，基数已留扩展。
- 风险：备选超出产品 Slice 1、诱使抢跑；冻结 1:N 会阻碍 medley/组曲；推荐方案 Slice 3 需加迁移（可控）。

**Q4 — File 归属基数**
- 推荐：N:1 单一归属（抓轨归原实体、数字归数字实例）。
- 备选：现在就建 M:N file_item_links。
- 影响：计数与删除语义最简。
- 风险：未来若需"同一文件服务两件收藏"需迁移到 M:N。

**Q5 — SQLite 驱动选型**
- 推荐：modernc.org/sqlite，实现卡先做两架构兼容/故障测试再 pin 版本。
- 备选：zombiezen/go-sqlite；排除 mattn/crawshaw（需 CGo）。
- 影响：CGO_ENABLED=0 交叉编译与备份能力。
- 风险：纯 Go 驱动传递依赖较多、性能需实测；未测试前不得标记已批准。

**Q6 — 证据/偏好/映射的引用方式**（已获 Owner 批准，2026-12-26 03:12）
- 推荐（R3 方案 B）：多态 (entity_type,entity_id) + **SQLite 触发器写入时校验**（插入/更新校验 entity 存在、父实体删除校验无引用）+ 审计查询兜底。
- 备选：A 每实体专表（DB 级 FK 最强，表数×3、迁移频繁）；C 仅应用层+事后审计（无法在写入时阻止孤儿）。
- 影响：B 在写入时即阻止孤儿，单表集合不爆炸；代价是触发器维护与少量写开销。
- 风险：触发器需反例测试覆盖（S19）；新增 entity_type 需同步扩展触发器分支。

**Q7 — 误合并身份的处理时机**
- 推荐：P0 不实现 merge/split 工具；发生误合并走人工流程（Owner 批准→后续卡实现工具），原始证据永不删、映射可逆、收藏引用逐条复核。
- 备选：P0 即实现 merge/split API。
- 影响：P0 范围与审计复杂度。
- 风险：备选扩大 P0；推荐方案误合并时需人工 SQL/后续卡（低概率，个人规模）。

## 7. 验收清单自检（对照任务书 §7）

| 项 | 状态 | 证据/位置 |
| --- | --- | --- |
| 基线读取 | ✓ | §1（实际 commit/分支/工作树/产品版本；差异已标注，未覆盖） |
| 领域关系 + ERD | ✓ | DOMAIN §3/§3.3/§3.4（基数/可空/P0 边界/Mermaid） |
| 内部/外部 ID + merge/split 原则 | ✓ | DOMAIN ADR-001/§5.2/§5.4；SQLITE §3 |
| 统计可区分 | ✓ | SQLITE §3.2/§3.3；本稿 §3 矩阵 |
| 匹配 6 等级 + unknown + 不误合并 | ✓ | DOMAIN §5.3；API §2.4/§4.5 |
| 个人权威分离 + 历史 | ✓ | DOMAIN §5.1；SQLITE §3（触发器） |
| SQLite DDL/迁移/恢复/并发/幂等 | ✓ | SQLITE §2/§3/§4 |
| API Contract + DTO + 错误码 + 分页 + JSON | ✓ | API §2/§3/§4（3 成功 + 2 错误示例，字段一致；含 contract_version/分页边界，R5） |
| 安全：原件零改动 + 审批边界 | ✓ | DOMAIN §1/§3.2；API §3 预留；本稿门禁 |
| 平台：CGO_ENABLED=0 驱动评估 + NAS 风险 | ✓ | SQLITE §1/§5 |
| ≥10 场景含反例/边界 | ✓ | 本稿 §3（S1–S24，含 R1–R5 反例） |
| 交付：4 稿 + 决策点 + 风险 + 命令 + commit | ✓ | 本稿 + §8/§9；commit 见报告 |
| 门禁：无代码/依赖/真实音乐/DB/push/DEV-004 | ✓ | §9 门禁声明 |

**诚实说明**：S2/S4/S5/S10 涉及 P0 未建的表/服务，本稿给出的是**设计级预期**与"不破坏边界"的验证方法，非 P0 可执行测试；其余场景 P0 可测。所有 SQL/Go 均为草案，未执行/未实现。

## 8. 实际执行的验证命令与结果

> 以下为只读检查 + 证明仓库未被本卡破坏的构建/测试（不写业务代码、不建 DB）。

```text
$ git -C /home/superbrick/musiclib rev-parse --abbrev-ref HEAD
main
$ git -C /home/superbrick/musiclib rev-parse HEAD        # 设计前
94cd865b11425fb0508204f1b9d37797b169c4b5
$ git -C /home/superbrick/musiclib status --porcelain   # 设计前
（空 = clean）
$ cat go.mod
module example.com/musiclib
go 1.27.5
$ go version
go version go1.27.5 linux/arm64
$ cmp docs/PRODUCT.md <随附 MusicLib_v0.5_PRODUCT.md>
（无输出 = 逐字节一致）
$ ls docs/design   # 设计前
ls: cannot access 'docs/design': No such file or directory
$ gofmt -l .        # 本卡未改 Go，应无输出
（空）
$ go vet ./...
（通过，无输出）
$ go test ./...
ok  	example.com/musiclib/cmd/musiclib	(cached)
```

实际结果：设计前 `git status --porcelain` 为空（clean）；本卡仅新增 `docs/design/` 下 4 份 Markdown（`git status` 显示 `?? docs/design/`）；`gofmt -l .` 无输出、`go vet ./...` 通过、`go test ./...` 通过（cached）；`git status --porcelain | grep -E '\.go$|go\.(mod|sum)$'` 无匹配 → **无 Go/go.mod/go.sum 改动**。

**DEV-003R 修订后复核（真实输出）**：修订前 HEAD `16d9ce9e4357f904205d4965050c3b4921726196`、working tree clean；修订后 `git status --porcelain` = 4 份设计稿 `M` + `?? docs/design/DEV-003R-CHANGELOG.md`；`gofmt -l .` 空、`go vet ./...` 通过、`go test ./...` `ok example.com/musiclib/cmd/musiclib (cached)`；`grep -E '\.go$|go\.(mod|sum)$'` 无匹配 → **仍无 Go 改动**；`cmp docs/PRODUCT.md <随附基线>` 无输出（逐字节一致）。修订后行数：DOMAIN 246 / SQLITE 615 / API 423 / REVIEW 208 / DEV-003R-CHANGELOG 118（合计 1610），全部为设计 Markdown。

## 9. 门禁声明

- 未修改 `cmd/`、`internal/` 任何 Go 源文件；未改 `go.mod`/`go.sum`；未加第三方依赖/CGo/npm。
- 未执行任何 SQL、未创建/修改真实数据库、未运行迁移。
- 未访问真实音乐收藏、未启动服务、未创建/推送远程仓库。
- 未自动分派 DEV-004 / 未让 DeepSeek 开始实现。
- 未擅自重写 `docs/ARCHITECTURE.md` / `docs/PRODUCT.md`（同步建议见 DOMAIN §8，待批准）。
- 本稿设计状态：**Q1/Q3/Q6 已获 Owner 批准（Miro Yang 邮件 2026-12-26 03:12）／未实现、未测试**；"设计已批准" ≠ "已实现 / 已测试通过 / 全部细节已冻结"；其余待决项（Q2/Q4/Q5/Q7）仍待 Owner 批准。

## 10. 给评审的同步建议（不在本卡执行）

- 批准后：将 DOMAIN §3 关系表与 ADR-001/002/004/005 摘要同步进 `docs/ARCHITECTURE.md`，把"待 DEV-003 决定"清单改为"已批准/仍待决"两栏。
- `AGENTS.md` 建议追加三条红线：证据表只增不改不删；外部 ID 不作主键；条码不作唯一身份。
- `docs/PRODUCT.md` 无需改动（未发现与 v0.5 实质冲突）。
