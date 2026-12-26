# DEV-005a 任务卡草案：默认 `backups/` 目录与迁移前自动快照接线

- **状态**：**Done**（2026-12-26 Miro 13:32 批准 Q1–Q4 并授权实施；PR #3 合并，merge commit `4a5d475e71b9e527484596b6bf5fcc05132fb66d`；复审结论与安全边界答复见 `docs/reports/DEV-005a.md` §8）
- **日期**：2026-12-26
- **来源**：Owner 批准记录 D1（`c96f5ef`：DB 同级 `backups/` 子目录）+ Miro 13:03 邮件《复审结论、合并建议及后续任务安排》
- **前置**：DEV-005 已合并（PR #1，merge commit `ecbcfc6f00e6e23bf04a5bde2ba623d5e78429e0`）
- **定位**：小范围接线任务，**不是**通用备份平台

## 0. v0.5 对齐

- **v0.5 目标**：`docs/PRODUCT.md` → **P2 / Slice 4「安全归档」**（提案、审批、Stage/Verify/Commit、审计、恢复）的存储底座；落实已批准的 D1 默认 `backups/` 自动快照接线。
- **用户可完成的操作/演示**：运维预先创建 `<db目录>/backups/`，应用调用 `OpenWithBackup(ctx, dbPath)`；首次建库或升级迁移前自动生成已验证快照（`musiclib-v<迁移前版本>-<UTC>.db`），迁移后可用 `Restore` 恢复到新路径校验；无待迁移时不产生备份。
- **是否改变产品规则**：否。不改变数据模型/产品流程/AGENTS 红线；仅落实已批准 D1 接线；硬链接部署前提与符号链接边界记录在 DEV-005a 报告 §8。

## 1. 目标（只做这些）

把 DEV-005 已有的 `Backup` / `MigrateWithBackup` 接到默认目录，使正常打开数据库迁移时自动产生验证过的迁移前快照：

1. **默认备份位置**：`<db 所在目录>/backups/`；文件名 `BackupFileName(迁移前 schema_version, now)`（`musiclib-v<N>-<UTC>YmdTHMSZ.db`）。
2. **接线**：提供统一入口（建议新增 `OpenWithBackup(ctx, dbPath)` 或等价小函数；`Open` 行为是否改变见 Q2），有待迁移时先 `Backup` 到默认目录并验证通过，再 `applyPending`。
3. **目录策略**：`backups/` 不存在时——**Leader 建议：fail-closed 报错，不自动创建**（与 DEV-005 `Backup` 不自动建目录一致，由运维/调用方显式创建）；见 Q1。
4. **同秒命名冲突**：`BackupFileName` 为秒级时间戳，同秒重复会 `ErrBackupTargetExists`；接线层需处理（等待/重试到下一秒，或允许的确定性后缀方案见 Q3），且不覆盖已有备份。
5. **失败门禁**：备份失败（目录缺失、目标已存在、验证失败、清理失败 `CleanupError`）→ 不执行任何迁移，保持 DEV-005 的 fail-closed 语义。
6. **可恢复性**：文档 + 测试证明自动生成的快照可被 `Restore` 恢复到新路径并全量校验（不实现原地覆盖，D3 不变）。
7. **最小验收测试**：
   - 有 pending 时自动在 `backups/` 生成快照，命名含版本+UTC 时间戳，内容为迁移前 vN 快照；
   - 无 pending 时不生成任何备份（no-op）；
   - `backups/` 缺失/不可写/目标已存在/清理失败 → 不迁移，错误明确；
   - 同秒冲突行为符合 Q3 决定，不覆盖既有备份；
   - 自动快照可独立 `Restore` 并逐表校验；
   - 不修改 `001_initial.sql`，不新增第三方依赖，不触碰原始音乐文件；
   - 测试库全部 `t.TempDir()`。

## 2. 明确不做（非目标）

- 备份保留/清理/轮转/自动删除（D2：全部保留，不自动删除）。
- sidecar/清单文件（D4 未批准）。
- 原地覆盖恢复（D3 逐次 Owner 批准）。
- 定时/后台快照、跨设备同步、UI/CLI 备份管理界面。
- 修改 `Restore`、`RunIdempotent`、`applyPending` 的既有语义。

## 3. 待确认（先由 Owner/Copilot 决定，再开工）

> **2026-12-26 Miro 13:32 邮件已正式批准（按 Leader 建议）**：
> - **Q1**：`backups/` 不存在 → 拒绝并明确报错，不自动创建（fail-closed）；使用说明写明部署前需预先创建该目录。
> - **Q2**：采用显式入口 `OpenWithBackup`，保留现有 `Open` 语义；迁移前自动快照必须验证成功，失败不得迁移。
> - **Q3**：同秒文件名冲突时等待下一秒重新生成名称，不覆盖既有备份；尊重 context 取消并设有限等待/重试边界。
> - **Q4**：本轮不新增 CLI 恢复命令，以 `Restore` 测试与操作文档验证可恢复性。

- **Q1（目录不存在时）**：`backups/` 不存在 → **拒绝并报错（Leader 建议；Owner 已口头同意）**，还是自动创建（仅一次，0700）？请 Copilot 确认。
- **Q2（接线点）**：让现有 `Open` 默认走"自动备份 + 迁移"（会改变所有调用方行为、包括测试 `openFixtureDB` 需要适配），还是新增显式入口 `OpenWithBackup` 并在 `cmd/` 使用？Leader 建议后者（最小影响、行为显式）。
- **Q3（同秒冲突）**：冲突时 (a) 循环等待至下一秒（最多 2s），或 (b) 允许固定后缀 `-2`/`-3`（超出已批准命名格式）？Leader 建议 (a)，不改名格式。
- **Q4（CLI 范围）**：本轮是否只在 `cmd/musiclib` 提供数据库打开入口（不新增恢复命令）？Leader 建议不新增 CLI 子命令，恢复仅做测试与文档。

## 4. 验收标准（Leader 评审口径）

1. `gofmt -l .` 空；`go vet ./...` 过；`go test ./... -count=1 -v` 全过；`CGO_ENABLED=1 go test ./... -race` 通过。
2. `CGO_ENABLED=0` linux/amd64、arm64 `go build ./...` 成功；无新增依赖、无 CGo；`001_initial.sql` 0 行改动。
3. 覆盖 §1.7 全部最小验收测试并有真实正反例；无覆盖已有备份路径；无自动删除既有备份。
4. 不改 `internal/core/`、`internal/adapters/`（本节若需触碰先停并报告）；仓库无 `.db/.wal/.shm`；测试库在 `t.TempDir()`。
5. 报告说明默认目录路径、命名、冲突策略、失败语义、恢复演练、剩余风险；记录 commit、测试输出、Leader 复核结论。

## 5. 门禁

不访问真实曲库/真实音乐文件 / 不推送 main（走分支+PR） / 不自动合并 / 不引入 CGo 或未批准依赖 / 不改 DDL / 不实现自动清理 / 不实现原地覆盖恢复 / 不扩大为通用备份平台。

## 实施记录（Worker，2026-12-26）

- **实现 commit**：`a80e879c4dce24133424697b9476c7bf61234409`（`feat(storage): DEV-005a OpenWithBackup default backups/ wiring, fail-closed dir check, same-second retry`）
- **文件**：新增 `internal/storage/open_backup.go`（`DefaultBackupDir`、`OpenWithBackup`、内部 `openWithBackupFS`、测试缝 `defaultBackupNow`）与 `internal/storage/open_backup_test.go`（11 个测试）；文档另提交（`docs/reports/DEV-005a.md`、`internal/storage/README.md`、本卡）。
- **行为**：无 pending → no-op（不检查/创建 backups/）；有 pending → `backups/` 必须已存在且为目录（缺失/非目录 fail-closed，不自动创建）；备份名 `BackupFileName(迁移前版本, now)`；复用 `MigrateWithBackup`（私有临时目录→验证→link 原子发布→整批迁移；备份/验证/清理失败均不迁移）；同秒冲突等下一秒重试（最多 3 次、尊重 ctx 取消、失败包装 `ErrBackupTargetExists`）；不覆盖既有备份；不新增 CLI 恢复命令。
- **门禁复跑**：`gofmt -l .` 空；`go vet ./...` 过；`go test ./... -count=1 -v` → **161 PASS / 0 FAIL**（DEV-005 合并后 150，新增 11）；`TestOpenWithBackup*` 11 PASS；稳定性 `-count=100` 通过；`CGO_ENABLED=1 go test ./... -count=1 -race` 通过；amd64/arm64 `CGO_ENABLED=0 go build ./...` 成功；无 `.db/.wal/.shm`；`001_initial.sql`、`go.mod/go.sum`、`cmd/`、`internal/core/`、`internal/adapters/` 零改动。
- **独立审查与自审**（无 Blocker）：修复取消用例 flake（远未来冻结时钟+严格耗时断言，`-count=100` 过）；硬编码日期改明显过去时间；补多步 pending、非冲突失败不重试、CleanupError fail-closed 测试；`preVersion` 每轮重读；`DefaultBackupDirName` 未导出化。
- **PR / 状态**：独立 PR #3（分支 `feat/DEV-005a-backup-wiring`）保持 **OPEN 未合并**，待 Miro 复审；DEV-006 未启动。
