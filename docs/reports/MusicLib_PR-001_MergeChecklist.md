# MusicLib PR #1（DEV-005）合并检查清单

- **日期**：2026-12-26
- **PR**：#1 — https://github.com/Miro-san/musiclib/pull/1 （**MERGED**）
- **合并方式**：merge commit（`gh pr merge 1 --merge`，Owner 指示"直接合并，有问题可回退"）
- **merge commit**：`ecbcfc6f00e6e23bf04a5bde2ba623d5e78429e0`（2026-12-26T05:19:17Z）
- **base / main（合并前）**：`c96f5ef19d48e541372f518322eae6b109df12d8`（评审基线；远端 main 一致）
- **合并前 dev/DEV-005 头**：`d363450e87885309dfd901fdfdd55f3d399a85dd`（PR head；与本地/远端一致）
- **复审结论**：Approved with Conditions（Miro 13:03 邮件；P1-1、P1-2、P2-1…P2-3 可关闭；P2-4 附限制接受，无阻塞项）

## 1. 完整 SHA 与评审范围

| 项 | 完整 SHA |
| --- | --- |
| 评审基线（合并前 main） | `c96f5ef19d48e541372f518322eae6b109df12d8` |
| 第一轮修复前头 | `03e078a628018b377af5fc390ca30c29e6d5cc3a` |
| 第一轮修复 commit（P1-1/P1-2） | `6286a3d72c609efa3c479d35acb938d07e5a65e6` |
| 第一轮文档 commit | `d7b25a6f3c0604729024e0bdd20759b057f045fc` |
| 第二轮修复 commit（P2-1…P2-4，**代码复审对象**） | `f08a1238f6c711b10a91aefbe4267692755a9ad3` |
| 第二轮文档 commit / 合并前 PR 头 | `d363450e87885309dfd901fdfdd55f3d399a85dd` |
| **merge commit（现 main）** | `ecbcfc6f00e6e23bf04a5bde2ba623d5e78429e0` |

- 代码评审范围：`03e078a..6286a3d`（第一轮 6 files +662/−73）与 `d7b25a6..f08a123`（第二轮 7 files +722/−81）。
- 自 `f08a123` 到合并头 `d363450`：`git diff f08a123..d363450 -- '*.go' '*.sql' 'go.mod' 'go.sum'` = **0 行**（仅文档），即**无未审代码**。
- 完整 PR 范围（`c96f5ef..d363450`）：14 files，+3855/−63（含第一轮代码、两轮测试与文档）。

## 2. 合并前核对结果（Leader，2026-12-26）

- PR 状态：`OPEN`、`mergeable: MERGEABLE`、`mergeStateStatus: CLEAN`；base `main = c96f5ef`（远端一致），head `dev/DEV-005 = d363450`（本地/远端一致）；无冲突。
- CI：仓库无 `.github` 工作流（无 CI 配置）；本地门禁代替（见 §3）。
- 敏感文件/凭据扫描：`git grep` 凭据模式在 HEAD 0 命中（唯一命中是历史文档中描述"已扫描"的句子）；无 `.db/.wal/.shm`、无真实音乐文件入库。
- 工作区：干净；本地分支已整理为 `dev/DEV-005 = d363450`、`main = c96f5ef(c96f5ef→合并后 ecbcfc6)`，与远端一致。
- 未改动红线文件：`001_initial.sql`、`go.mod`、`go.sum`、`cmd/`、`internal/core/`、`internal/adapters/` 相对 `c96f5ef` 为 0 行。

## 3. 测试与构建（Leader 本机复跑）

```
gofmt -l .                                 → 无输出
go vet ./...                               → 通过
go test ./... -count=1 -v                  → 150 PASS / 0 FAIL
CGO_ENABLED=1 go test ./... -count=1 -race → 通过（cmd 1.0s / internal/storage 9.3s）
CGO_ENABLED=1 go test ./internal/storage -count=3 -race -run 'TestBackup|TestMigrate|TestMigration' → 通过
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./... → 成功
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./... → 成功
```

> 注：以上为 Leader 复跑证据；Copilot 复审为静态审查，未独立复跑。

## 4. 已接受的剩余限制（Miro 13:03 记录）

1. COMMIT 异常核实：`preApplied` 在读写锁前读取，极端并发下可能把有效状态保守归为 `ErrMigrationOutcomeUnknown`（非阻塞改进；未知结果必须人工核实，不自动重试迁移）。
2. 备份已验证但临时目录清理失败时，`MigrateWithBackup` fail-closed（保留有效备份、报告 `CleanupError`、不迁移）——已批准。
3. `os.Link` 要求目标文件系统支持硬链接；NAS/SMB/NFS 部署前必须实测，不允许静默降级为覆盖写入。
4. `kill -9` 可能遗留私有临时目录；不保证断电持久性；不宣称 D4 防篡改已解决。
5. 锁外备份可能不是另一并发迁移者执行前的严格快照（按已披露的合同边界接受）。

## 5. 回退办法（如有问题）

- **首选：revert merge commit 的新 PR**
  `git revert -m 1 ecbcfc6f00e6e23bf04a5bde2ba623d5e78429e0` → 新建 `revert/dev-005` 分支 → 开 PR 合并。
- **数据安全性**：`c96f5ef..d363450` 未修改 `001_initial.sql`（无 DDL 变更），DEV-005 只新增存储层函数/测试/文档；回退代码不需要迁移/恢复数据库。
- 若已产生备份文件（`backups/` 或调用方路径）：回退后文件留在磁盘，不自动删除（D2）。
- 直接 `git reset` + force push main 属例外手段，需 Owner 明确批准；正常走 revert PR。
- PR 与分支保留：`dev/DEV-005` 分支未删除，便于追溯；`gh pr view 1` 可回滚引用。

## 6. 结论

**合并就绪条件全部满足，已按 Owner 指示合并**（`ecbcfc6`）。后续 DEV-005 标 Done，记录本 merge commit 与基线；DEV-005a 见 `docs/tasks/DEV-005a-BACKUP-WIRING.md`（草案，待 Miro 确认）；真实闭环见 `docs/design/REAL-LOOP-SLICE.md`（草案，待 Owner 决策）。
