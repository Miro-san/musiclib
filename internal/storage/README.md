# internal/storage

MusicLib 的持久化层：SQLite 作为未来唯一收藏账本。

- 只通过这里读写收藏状态，外部系统不持有"真相"。
- 驱动：`modernc.org/sqlite` v1.64.0（纯 Go，无 CGo；Owner 已批准）。
- 当前提供 DEV-004 最小切片：`Open`（建库/连接 PRAGMA）、`Migrate`
  （embed.FS 前向迁移、SHA-256 校验、单事务回滚、版本兼容检查）与
  `migrations/001_initial.sql`（DEV-003 §3 已批准 P0 DDL）。
- 业务服务、CLI、adapters 不在本层当前实现范围内。
