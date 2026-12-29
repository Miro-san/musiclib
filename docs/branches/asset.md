# 分支 B2：数字资产与备份状态

> 追踪每件收藏对应的数字拷贝、文件集、存储位置、来源与校验历史，严格按 R-01 推导“已抓轨 / 已归档 / 已备份 / 未验证 / 可播放”。
> 遵守 [CORE.md](../CORE.md) §5 分支契约：全部表带 `asset_` 前缀；绝不修改内核表，内核表绝不引用分支表；绝不自行创建 `CollectionItem`（严守 K1/K2）。

## 1. 目标

把“我拥有哪些发行物”（内核）与“它的数字文件在哪、来自哪里、有几份、是否校验过”（B2）解耦，使：

- 未扫描/未登记文件显示为 `not_recorded`（未登记文件），**绝不**误报为“未抓轨”；
- 仅有 1 份主库 FLAC 显示为 `single_copy_only`（仅单份拷贝），**绝不**误报为“已备份”；
- 每份数字拷贝都要有已验证的主文件集，以及位于另一逻辑位置、**且非同一物理别名**、覆盖该主文件集所有相对路径、大小和 SHA-256 的已验证备份。所有参与的非暂存文件集都通过验证后，整件藏品才显示 `verified_backed_up`。
- **物理别名拦截**：登记与校验阶段采集 `physical_identity`（`real_path`、`dev_id`、`dir_ino`、各文件 `dev:ino`）。`asset backup-register` 与状态推导会拒绝同一逻辑位置、同一真实路径、符号链接目录别名、同一目录 inode 及硬链接副本。
- **诚实分层输出**：`asset status` 分开报告 `consistency_verified`（文件一致性）、`storage_independence`（`unknown` / `same_physical_alias` / `same_filesystem_device` / `distinct_device_unconfirmed`）与 `last_verified_at`（取参与验证的文件集中最早时间，避免新校验掩盖陈旧备份）。即使设备号不同，NAS 双共享名仍可能共享同一存储池，独立性最终需人工确认。

## 2. 分支表（迁移 `004_asset_tables.sql`，schema v4）

| 表名 | 职责 | 约束说明 |
| --- | --- | --- |
| `asset_storage_locations` | 逻辑存储位置（`primary_library` / `backup` / `inbox` / `portable` / `other`） | `root_id` 唯一 |
| `asset_digital_copies` | 一次数字来源拷贝（`cd_rip` / `vinyl_rip` / `digital_purchase` / `tidy_archive` / `legacy_import` / `other`） | `collection_item_id REFERENCES collection_items(id) ON DELETE RESTRICT` |
| `asset_file_sets` | 某个数字拷贝在某一存储位置下的一份目录副本（`primary` / `backup` / `staging` / `other`） | `(storage_location_id, rel_dir)` 唯一；记录 `verify_status`、`physical_identity` |
| `asset_files` | 文件级元数据与哈希（`sha256`、`pcm_sha256`、`streaminfo_md5`、碟/轨号、曲名） | N:1 单一归属（已于 [DECISIONS.md](../DECISIONS.md) #22 确认） |
| `asset_verify_logs` | 追加式校验记录 | `BEFORE UPDATE` / `BEFORE DELETE` 触发器强制只追加 |

## 3. 调用的内核接口

- 仅通过 `internal/app/LedgerService` 读取 `CollectionItem` 与 `Release`（`ListItems`、`GetRelease`）；
- `asset_digital_copies` 关联前在事务内校验 `collection_items` 存在且未撤销（`active`）；
- 绝不向 `collection_items` / `releases` / `artists` 写入任何记录。

## 4. 代码位置

- `internal/branches/asset/`：纯领域模型、校验规则与 R-01 状态推导（无 storage / SQL 依赖）。
- `internal/storage/migrations/004_asset_tables.sql` & `internal/storage/asset.go`：分支表迁移与幂等读写。
- `internal/app/asset_service.go` & `internal/app/cli_asset.go`：应用服务与 CLI。

## 5. CLI 用法

```bash
musiclib asset location add --db <db> --root-id <id> --name <名称> [--kind primary_library|backup|inbox|portable|other] [--json]
musiclib asset location list --db <db> [--json]
musiclib asset register --db <db> --item <item_id> --root-id <root_id> --dir <物理目录> --rel-dir <逻辑目录> [--provenance tidy_archive] [--manifest <tidy-manifest.json>] [--json]
musiclib asset backup-register --db <db> --copy <digital_copy_id> --root-id <backup_root_id> --dir <备份物理目录> --rel-dir <逻辑目录> [--json]
musiclib asset verify --db <db> --file-set <id> --root-dir <存储根物理路径> [--decode] [--json]
musiclib asset status --db <db> [--item <id>] [--only-unbacked] [--json]
```

## 6. 验收标准

- `TestMigration004UpgradeFromV3WithBackup`：v3 账本带备份升级至 v4，触发器阻止改删 `asset_verify_logs`，FK 保护被引用的 `collection_items`。
- `TestDeriveItemStatusR01`：覆盖未登记、单份拷贝、同位置重复拷贝、双位置待验证、双位置已验证、校验失败六种口径。
- `TestAssetLifecycleEndToEnd` & `TestTidyEndToEndFLACAndMP4AndResumeAndB2Backup`：全链路贯通且不破坏 K2 计数。
