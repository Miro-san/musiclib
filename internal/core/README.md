# internal/core

MusicLib 的核心领域层：自研 Go，只包含领域模型与业务规则。

- 不 import `internal/adapters`，不调用外部服务、AI 或播放器。
- 不直接依赖 SQLite 驱动；持久化细节留在 `internal/storage`。
- 当前无业务代码，数据模型待 DEV-003 决定。
