# 分支 B1：数字归档整理

> 把一个音乐文件夹整理成"已登记、已归档、标签规范"的副本。原始文件永远只读。
> 遵守 [CORE.md](../CORE.md) §5 分支契约：本分支只产出提案、副本与证据；收藏事实通过内核 `AddItem` 由人工批准产生。

## 1. 流程

| 步骤 | 内容 | 状态 |
| --- | --- | --- |
| S1 扫描 | 单目录只读扫描（不递归、不跟随符号链接）、ffprobe 读标签、逐文件 SHA-256 | ✅ 已实现（原 R-001） |
| S2 识别 | 仅用本地标签（不用文件夹名）匹配内核中的 Artist / Release，产出候选与依据 | ✅ 已实现（原 R-002） |
| S3 提案 | 确定性 JSON 提案 `proposal/v1`：目标路径、拟写标签、冲突、待确认、跳过文件；`request_hash` 绑定全部审阅内容 | ✅ 已实现（原 R-002） |
| S4 审阅与批准 | 中文摘要、`--choose-release` 人工选版、`apply` dry-run / `--approve --confirm-hash` / `--reject` / `--cancel`；复核源文件哈希与目标冲突 | ✅ 已实现，零写入（原 R-003a） |
| S5 登记收藏 | 批准后调用内核 `AddItem`（及必要的 `CreateArtist` / `CreateRelease`）；唯一精确同名音乐人自动复用 | ✅ 已由 `tidy apply --claim` / `--attach-item` 实现并合入 `main`（`#34` / `#35`） |
| S6 安全复制 | 同卷暂存区清洗 + 五道 Verify 硬门槛 + 整张专辑 `renameat2`/`renamex_np` 原子不覆盖落位 + 双阶段 WAL 崩溃恢复 | ✅ 已由 `tidy` 实现并合入 `main`（`#34` / `#35` / `#38`） |
| S7 副本写标签 | 只写暂存副本、白名单字段、`metaflac` / `AtomicParsley` / 纯 Go ID3v2 保留非白名单标签与自定义原子、回读零丢失校验 | ✅ 已由 `internal/adapters/tagger` + `tidy` 实现并合入 `main`（`#34` / `#35` / `#38`） |
| B5 整轨无损分轨 | `--split-cue`（默认关闭，保留 `H-105` 安全拦截）；纯 Go 解析 CUE（UTF-8/BOM/UTF-16/CP1252）+ `ffmpeg` 整数采样切为独立 `.flac` + Track 1 前导间隙并入 + 拼接原始 PCM SHA-256 逐字节对齐校验 + `scans/` 递归归入 `Booklet/` + `CleanAlbumTitleSpecSuffix` | ✅ 本分支实现（`feat/b5-cue-split-and-album-title-clean`） |

> 分工说明：旧 `musiclib plan` / `musiclib apply` 保持只读兼容性不变；面向 [FILE-STANDARD.md](../FILE-STANDARD.md) 的完整体检与写入闭环由 `musiclib doctor` 与 `musiclib tidy <plan|apply|resume>` 承接。

## 2. 用法（当前）

旧版只读提案与审批预览：

```zsh
musiclib plan --dir <专辑目录> [--db <目录库>] [--archive-root <归档根>] [--template <模板>] [--choose-release <候选ID>] [--out <提案.json>] [--json]
musiclib apply --plan <提案.json>
musiclib apply --plan <提案.json> --approve --confirm-hash <hash>
musiclib apply --plan <提案.json> --reject | --cancel
```

整轨镜像无损分轨（B5，`--split-cue` 默认关闭；加 `--orphan-policy booklet` 一并安全归档 `scans/` 等非软链普通子目录文件）：

```zsh
musiclib tidy plan --data-dir <数据目录> --dir <整轨专辑目录> --archive-root <归档根> --staging-root <暂存根> --split-cue --orphan-policy booklet --claim --kind digital --out <提案.json>
```

待抓轨实体盘只读提示：当 `tidy plan` 未传 `--claim` 且未传 `--attach-item`，且通过 `--db` 或 `--data-dir` 可只读打开本地账本（`OpenQueryOnly`）时，会按 NFC 规范化并忽略大小写与首尾空白的「主艺人名 + 专辑名」比对 `pending-rip` 实体清单。每张专辑命中 1 至 3 条时在摘要中输出非阻断建议（提示使用 `--attach-item <item_id>` 重新生成提案）；该提示不影响 `plan.Status`、不改变写入意图、不参与 `request_hash` 计算，账本不存在或不可用时静默跳过。

退出码：`0` 成功 / 生成提案 / dry-run / 拒绝 / 取消；`2` 用法或参数错误；`3` 不可应用或需重新确认；`4` 完整性、源文件或文件系统校验失败；`5` 运行时 / IO 错误。

`--db` 必须是已存在、干净关闭（无 `-wal` / `-shm`）的库，以只读方式打开；省略时视为空目录库。

## 3. 已定基线（Q-A～Q-G）

| 项 | 决定 |
| --- | --- |
| Q-A 归档根 | 可配置，不硬编码；不存在时 `plan` 警告、`apply` 拒绝，不自动创建 |
| Q-B 命名 | 默认 `{artist}/{year} - {album}/{track:02} - {title}.{ext}`，可配置模板；非法字符替换；重名不覆盖，进冲突清单 |
| Q-C 标签 | 首批白名单 `Title` / `Artist` / `Album` / `Track` / `Date`；其他标签原样保留；只写副本 |
| Q-D 工具 | ffprobe 只读探测；不把 ffprobe 当写工具；写标签实现单独决定 |
| Q-E 外部识别 | 第一阶段不联网，只用本地标签；不确定身份不自动确认 |
| Q-F 批准 | `plan` + `apply --approve`；默认 dry-run；批准绑定 `request_hash` |
| Q-G 范围 | 先跑通单张样本专辑，不扩成通用媒体管理平台 |

## 4. 待决细节（开工对应步骤前决定）

| # | 问题 | 当前倾向 |
| --- | --- | --- |
| D1 | 配置入口 | `~/.config/musiclib/config.json`（标准库 JSON），CLI 参数覆盖 |
| D5 | 多碟 / 缺曲目号 | 已采纳一层 `Disc NN` 多碟目录规范（见 [FILE-STANDARD.md](../FILE-STANDARD.md) 与 [DECISIONS.md](../DECISIONS.md) #23）；缺曲目号仍需人工复核 |
| D6 | 写标签实现 | **已否决 `ffmpeg -c copy`**（2026-12-27 实测会丢失 M4A 的 `isrc`/`releasetime`/`sort_*`/`upc` 等自定义原子，见 [FILE-STANDARD.md](../FILE-STANDARD.md) §4）；改由 `internal/adapters/tagger` 按容器原地改暂存副本（FLAC 用 `metaflac`，M4A/ALAC 用 `AtomicParsley`，MP3 用纯 Go ID3v2.4）。 |
| D7 | 白名单字段精确格式 | `Track` 保留 `N/Total`；空值不删原值、不造值 |
| D10 | 歌词 | 已在 [FILE-STANDARD.md](../FILE-STANDARD.md) 采纳 `.lrc` 与对应曲目同目录同基名规范（[DECISIONS.md](../DECISIONS.md) #18），并由 `gallery sync` 只读消费；旧 `plan` / `apply` 保持只读兼容不处理歌词 |
| — | 配置变更 | 不得自动重排历史已归档文件 |

## 5. 分支表（规划）

S5 之后本分支需要记录"哪份提案、复制了哪些文件、结果如何"。这些表以 `archive_` 为前缀、可引用内核表，在 S6 开工时设计；不复用内核审计表。

## 6. 代码位置

- `internal/branches/archive/`：提案组装、命名模板、标签写入预览、摘要哈希与中文提示（T1 已从 `internal/core` 迁出）。
- `internal/app/plan.go` / `apply.go` / `summary.go`：CLI 编排与审阅摘要输出。
- `internal/adapters/localfs/`：只读扫描、哈希、目标路径安全校验（`ValidateRelativeTarget` / `CanonicalTargetPath`）与归档目录冲突检查。
- `internal/adapters/ffprobe/`：只读标签探测。
- `internal/core/`：仅提供纯身份匹配规则与扫描领域类型。

## 7. 测试样本

- 合成样本：`make sample` 生成 `~/music-samples/synthetic-album`。
- 真实只读样本（可选）：`MUSICLIB_TEST_ALBUM=$HOME/music-samples/songdongye-zaixiangxiang go test ./...`，未设置时 5 个集成用例自动跳过。见 [DEV-MACOS.md](../DEV-MACOS.md)。
