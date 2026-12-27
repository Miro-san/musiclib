# internal/adapters

MusicLib 的外部能力隔离层：文件系统、音视频探测、播放器、AI、外部 API 等均通过本层接入。

- 合同：只提供候选、证据或技术能力；不写收藏账本、不做收藏/版次裁决。
- 对真实音乐文件只读，绝不修改、移动、重命名或删除原始文件。
- `internal/core` 不得 import 本层。

## 当前子包

- `localfs/`：单目录只读扫描（不递归、不跟随符号链接）、流式 SHA-256 哈希（`HashFile` / `HashAlbumFiles`）、目标路径安全校验与规范化（`ValidateRelativeTarget` / `CanonicalTargetPath`）、归档目录只读冲突检查（`ListArchiveEntries` / `CheckArchiveTargets`，解析符号链接归档根、逐级大小写不敏感比对、拒绝 `..`/绝对路径，不创建/不覆盖）。
- `ffprobe/`：只读标签探测（非写工具；二进制可用 `$MUSICLIB_FFPROBE` 指定）。
