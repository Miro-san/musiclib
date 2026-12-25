# MusicLib 架构文档

本文件区分**已批准架构**与**待 DEV-003 决定**的内容。未批准的内容不会在本文中被冻结。

## 1. 已批准架构（DEV-000 / DEV-001 / DEV-002）

- 底层 Core 使用 Go 自研。
- 数据库使用 SQLite，作为未来唯一收藏账本。
- Core 独立于 AI、音乐播放器和外部 API；外部能力通过 Adapter 接入。
- 外部能力优先复用成熟开源项目，但隔离在 Adapter 层。
- 开发环境为 macOS 上的 Linux ARM64 虚拟机（Ubuntu 26.04.1 LTS，OrbStack）；未来迁移至 Linux NAS，兼容 linux/amd64 与 linux/arm64。
- 原始音乐文件绝不修改或删除。
- 使用 Git 管理代码；使用小任务迭代开发；不采用微服务架构。
- 构建显式使用 `CGO_ENABLED=0`（纯 Go，静态、可交叉编译）。
- 默认只使用 Go 标准库；新增第三方依赖需提案批准。

### 代码分层（当前骨架）

```
cmd/musiclib/        程序入口，仅负责参数解析与调用
internal/core/       领域模型与业务规则（自研）——不依赖 adapters、不直连 SQLite 驱动
internal/storage/    SQLite 持久化实现（唯一收藏账本）
internal/adapters/   文件系统/播放器/AI/外部 API 等隔离层
```

依赖方向：`cmd/musiclib` → `internal/core`；`storage` 与 `adapters` 通过接口接入，不反向污染 `core`。

## 2. 尚待 DEV-003 决定（暂不冻结）

- 收藏领域的实体模型：Work / Recording / Release 等实体的字段与相互关系。
- 实体标识策略（本地 ID、外部标识如 MusicBrainz ID 的映射）。
- 去重与合并规则、同一条目多方数据的优先级。
- SQLite 驱动选型（优先评估纯 Go 方案，如 modernc.org/sqlite，需批准后引入）。
- 数据库 schema、迁移机制与版本管理。
- 文件扫描、标签读取与文件重命名策略（原始文件不可变前提下的组织方式）。
- 备份与恢复方案的实现细节。
- 搜索、排序与查询接口。
- 同步/并发与 WAL 等 SQLite 配置约束（尤其涉及 NAS 网络存储时的数据库放置位置）。

以上项目必须由提案发起并经批准，才能写入代码或冻结到文档。
