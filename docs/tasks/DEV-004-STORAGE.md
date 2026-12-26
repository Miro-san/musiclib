# DEV-004｜SQLite 最小切片：初始化、迁移、基础表与约束测试

- **任务编号**：DEV-004
- **负责 Profile**：worker（DeepSeek V4.1 Flash）
- **状态**：Done（Leader 关键评审通过 2026-12-26；实现 commit 7a4744a，报告 commit 743387d）
- **依据**：Miro Yang 邮件 2026-12-26 03:12 §六；Owner 2026-12-26 Telegram 批准驱动选型 modernc.org/sqlite。
- **设计基线**：`docs/design/DEV-003-SQLITE.md`（Q1/Q3/Q6 已批准）；冲突时停止并报告，不得自行改设计。

## 目标与范围

在 `internal/storage` 落地 P0 存储层最小切片：**建库/连接 PRAGMA、embed 迁移、001_initial.sql（12 表+索引+触发器）、schema_migrations 版本与校验、约束正反例测试**。

**不在本卡范围**：业务服务（core 用例）、CLI 改动、HTTP API、adapters、幂等服务逻辑（T1–T5 故障注入属后续卡）、乐观锁服务逻辑、备份管线、UI/扫描/外部 API。不访问真实音乐文件。

## 已批准依赖

- `modernc.org/sqlite`（纯 Go，无 CGo）——Owner 已批准引入，是本任务唯一新增直接依赖。
- 实现与测试通过后 pin 具体版本（go.mod 精确版本），报告中记录版本与全部传递依赖（`go list -m all`）。
- 禁止引入其他直接依赖；禁止 CGo（构建必须 `CGO_ENABLED=0`）。

## 实现要求

### A. 建库与连接（对应设计 §1、§4.1、§4.2）

- 打开/创建数据库文件；`journal_mode=WAL`、`synchronous=NORMAL`、`temp_store=MEMORY` 建库时设置。
- **每个池化连接**必须 `PRAGMA foreign_keys=ON`、`busy_timeout=5000`（DSN `_pragma` 参数或 connector 钩子均可，以测试验证为准）。
- 数据库路径由调用方传入；本卡不硬编码任何真实 NAS 路径。

### B. 迁移（对应设计 §2、§4.3、§4.5）

- `internal/storage/migrations/001_initial.sql`：用 `embed.FS` 嵌入；内容 = 设计 §3 已批准 DDL **逐字落地**（12 表、全部索引与触发器）。
- `schema_migrations(version, name, checksum, applied_at)`；checksum = 迁移文件 SHA-256。
- 每个迁移单事务执行（DDL + schema_migrations 行同事务）；失败整体 ROLLBACK。
- 前向-only，无 down 迁移。
- 启动时：校验已应用迁移 checksum（被篡改 → 拒绝启动）；DB 版本高于应用支持 → 拒绝启动并提示；低于 → 按序补齐。
- 迁移文件名/版本解析规则自定，但须确定性排序并有测试。

### C. 测试（全部用合成 fixture，`t.TempDir()`，禁止真实曲库）

必测清单（每条都要有真实断言，正反例成对）：

1. **迁移生命周期**：新库迁移成功 → 12 张表齐全；重开库幂等不重复应用；checksum 篡改 → 拒绝；注入失败迁移（测试专用 fixture）→ 整体回滚、库保持迁移前状态、无 schema_migrations 残留行；DB 版本过新 → 拒绝启动。
2. **连接 PRAGMA**：多个池化连接上 `foreign_keys` 均为 ON（用 FK 反例实际验证，不只查 PRAGMA 返回值）；WAL 模式生效且重开保持。
3. **FK 行为**：release_artists→artists RESTRICT、→releases CASCADE；collection_items→releases RESTRICT；artist_aliases→artists CASCADE、→source_metadata RESTRICT；display_preference_history→display_preferences RESTRICT。
4. **CHECK**：kind、price_cents>=0、release_year 1000..2100、year_precision、status、role、position>=1、provider<>'barcode'、version>=1 各至少一反例。
5. **追加式触发器**：source_metadata / display_preference_history / identity_decisions 的 UPDATE 与 DELETE 均 ABORT。
6. **禁物理删**：external_identities、display_preferences DELETE → ABORT。
7. **多态引用触发器（Q6 核心，正反例）**：
   - INSERT 证据/映射/偏好指向不存在 entity_id → ABORT（三张表各测）；
   - entity_type='recording'/'work'（P0 未建表）→ ABORT；
   - UPDATE external_identities.entity_id 指向不存在 → ABORT；
   - DELETE 被证据/映射/偏好引用的 artist/release/collection_item → ABORT（三类父实体×三类引用至少各一）；
   - 合法插入/更新/删除放行；
   - 合法操作后 §4.9 审计查询恒 0 行。
8. **唯一约束**：ux_extid_active 部分唯一（同 provider+type+ext_id 两 active → 冲突；superseded 与 active 共存 → 放行）；aliases(artist_id,alias,kind)、preferences(entity_type,entity_id,field)、source_metadata(entity_type,entity_id,provider,content_hash) 唯一各一反例；同名 artist 合法共存（正例）。
9. **统计口径 fixture（设计 §3.3）**：physical=2、distinct_releases=2、digital=1。
10. **驱动能力冒烟**：`VACUUM INTO` 生成一致性快照，重开快照库行数一致（§4.4 推荐路径验证）。

### D. 设计偏差处理（红线）

- 已批准 DDL 原则上逐字落地。若执行失败或行为与设计意图不符：**优先停止并标记 Blocked**，在报告中给出精确失败语句与现象，交 Leader 裁决。
- 仅允许修正不改变语义的明显 SQL 语法错误，且每处偏差必须在报告"设计偏差"节逐条列出（原文/改后/理由），供 Leader 评审。
- 不得借本卡新增/删除表、列、索引、触发器语义。

## 验收标准（Leader 评审口径）

1. `gofmt -l .` 无输出；`go vet ./...` 通过；`go test ./...` 全部通过（含上述必测清单，测试可逐条对应）。
2. `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./...` 与 `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./...` 均成功；产物在临时目录，不入库。
3. `go list -m all`：直接依赖仅新增 modernc.org/sqlite；无 CGo。
4. 仓库内无 .db/.wal/.shm 文件提交；测试数据库全部在 t.TempDir()。
5. `cmd/` 行为不变（现有测试仍过）；`internal/core`、`internal/adapters` 不新增业务逻辑。
6. 本地 commit（不 push）；报告 `docs/reports/DEV-004.md` 按 AGENTS.md §4，含驱动版本、必测清单逐条结果、设计偏差节、门禁声明。
7. 完成后本卡状态改 Review，填写执行记录。

## 门禁（全否才可交付）

不写业务服务 / 不改 CLI / 不访问真实曲库与真实音乐文件 / 不启动常驻服务 / 不推送远程 / 不建远程仓库 / 不装系统软件 / 不改 Hermes 配置。

## 执行记录（Worker 填写）

- commit hash：`7a4744a8487735867380d3110fe9667fe97f833e`（实现、测试、go.mod/go.sum；报告与任务卡另附 docs commit）
- 驱动版本：`modernc.org/sqlite v1.64.0`（纯 Go，无 CGo；直接依赖已 pin；全部传递依赖见 `docs/reports/DEV-004.md` §2）
- 测试命令与结果：
  - `gofmt -l .` → 无输出
  - `go vet ./...` → 通过
  - `go test ./... -count=1` → 全部通过（cmd/musiclib、internal/storage；必测清单 1–10 全部 PASS，详见报告 §4）
  - `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /tmp/musiclib-build-amd64/ ./...` → 成功
  - `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o /tmp/musiclib-build-arm64/ ./...` → 成功
  - 仓库 `.db`/`.wal`/`.shm` 检查 → 无
- 设计偏差：无。`001_initial.sql` 为设计 §3 逐字落地（diff 无差异）；实现细节说明见报告 §6。
- 风险与待决事项：待 Leader 评审；迁移文件名解析/`name` 取值与 `synchronous`/`temp_store` 通过 DSN 每连接设置请评审确认；真实 NAS 文件系统 WAL 行为未实测；§4.5 迁移前自动快照、T1–T5 故障注入属后续卡。

## Leader 关键评审记录（2026-12-26）

独立复核（不依赖 Worker 自述）：

1. **DDL 逐字一致性**：程序化提取设计 §3 SQL 块与 `internal/storage/migrations/001_initial.sql` 做 unified diff → **0 行差异**；对象计数 12 表 / 12 索引 / 16 触发器，与批准设计一致。
2. **门禁复跑**：`gofmt -l .` 空；`go vet ./...` 通过；`go test ./... -count=1 -v` → **81 个测试/子测试全 PASS、0 FAIL**，10 组必测清单逐组有对应测试；`CGO_ENABLED=0` linux/amd64 与 arm64 `go build ./...` 均成功。
3. **测试质量抽查**（逐行阅读）：Q6 多态触发器测试为真实断言——9 例不存在 entity INSERT、recording/work 反例、UPDATE 反例＋合法重关联正例、3×3 父实体 DELETE 保护（失败后行数验证）、§4.9 审计查询恒 0 行；迁移测试覆盖 checksum 篡改拒绝、首个/后续迁移失败整体回滚无残留、版本过新拒绝；PRAGMA 测试同时持有 4 个池化连接逐个验证＋实际 FK 违例断言，WAL 用裸连接重开证明持久化；FK 测试中"事务内临时 DROP 触发器观察底层 RESTRICT 后回滚恢复"手法正确且验证了触发器恢复。
4. **范围与依赖**：diff 仅 internal/storage＋go.mod/go.sum＋docs；cmd/core/adapters 零改动；直接依赖仅新增 modernc.org/sqlite v1.64.0（已 pin）；无 CGo；仓库无 .db/.wal/.shm；工作区干净。

对 Worker 提请评审事项的裁决：

- 迁移文件名规则（≥3 位数字版本＋小写名称后缀，`001_initial.sql`→version=1/name=initial）：**接受**，确定性排序有测试。
- `synchronous`/`temp_store` 经 DSN `_pragma` 每连接设置：**接受**。SQLite 中二者本就是连接级设置，此实现忠实于设计意图且比"仅建库时设置一次"更正确；WAL 为库级持久设置，打开时设置并校验。建议后续在 DESIGN §4.1 补一句措辞澄清（非阻塞，随下一张设计修订卡处理）。

结论：**通过，标记 Done**。遗留（非阻塞，后续卡）：§4.5 迁移前自动快照、T1–T5 故障注入、业务服务/CLI/API、真实 NAS 上 WAL 行为验证。Q2/Q4/Q5/Q7 仍待 Owner 批准。
