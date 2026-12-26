# DEV-005a 任务卡草案：默认 `backups/` 目录与迁移前自动快照接线

- **状态**：**草案 / 待 Owner+Copilot 确认**（确认前不派 Worker、不实现）
- **日期**：2026-12-26
- **来源**：Owner 批准记录 D1（`c96f5ef`：DB 同级 `backups/` 子目录）+ Miro 13:03 邮件《复审结论、合并建议及后续任务安排》
- **前置**：DEV-005 已合并（PR #1，merge commit `ecbcfc6f00e6e23bf04a5bde2ba623d5e78429e0`）
- **定位**：小范围接线任务，**不是**通用备份平台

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
