# internal/storage

MusicLib 的持久化层：SQLite 作为未来唯一收藏账本。

- 只通过这里读写收藏状态，外部系统不持有"真相"。
- SQLite 驱动选型（优先纯 Go、坚持 CGO_ENABLED=0）需另行提案批准。
- 当前无代码，待后续任务实现。
