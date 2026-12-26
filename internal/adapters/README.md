# internal/adapters

MusicLib 的外部能力隔离层：文件系统、音乐播放器、AI、外部 API 等接入都放在这里。

- Core 不直接依赖本层实现，通过接口（由 Core 或应用层定义）调用。
- 对真实音乐文件只读，绝不修改、移动或删除原始文件。
- 当前代码：`localfs/`（R-001 单目录只读扫描，不递归、不跟随符号链接；R-002 只读 SHA-256 哈希 `HashFile`/`HashAlbumFiles`）、`ffprobe/`（R-001 只读标签探测；仅读不改，**不是**写标签工具；二进制可用 `$MUSICLIB_FFPROBE` 指定；R-003a `ListArchiveEntries`/`CheckArchiveTargets` 只读检查实际归档目录（解析符号链接归档根、逐级大小写不敏感比对、任意前缀为文件/符号链接即冲突、拒绝 `..`/绝对路径；不创建/不覆盖）。
