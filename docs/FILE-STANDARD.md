# MusicLib 文件与整理标准（FILE-STANDARD）

> 状态：**已采纳**（2026-12-27，`tidy` 设计定稿；决定记录见 [DECISIONS.md](DECISIONS.md) #18、#19）。  
> 适用范围：`musiclib doctor`（只读体检）与后续 `musiclib tidy`（暂存清洗、验真与原子落位）。原始音乐文件永远只读（K9）。

## 1. 目录结构与命名模板（profile）

模板按 `profile` 分流；**v1 仅实现 `pop` profile**，预留 `classical` profile 扩展口（解决古典作曲家 / 指挥 / 乐团 / 录音年与再版年冲突，v1 不实现）。

### 1.1 `pop` profile（默认）

| 场景 | 相对路径模板（相对于逻辑存储根） |
| --- | --- |
| 常规单碟 | `{album_artist}/{year} - {album}/{track:02} - {title}.{ext}` |
| 多碟（`disctotal > 1` 或 `disc >= 2`） | `{album_artist}/{year} - {album}/Disc {disc:02}/{track:02} - {title}.{ext}` |
| 合辑（`Various Artists`） | `Various Artists/{year} - {album}/{track:02} - {artist} - {title}.{ext}` |
| 缺年份且用户选择留空 | `{album_artist}/{album}/{track:02} - {title}.{ext}`（不生成 `Unknown - 专辑名`，manifest 记 `year_unknown: true`） |

缺 `album_artist` 时的回退顺序：
1. 全曲 `artist` 一致且非合辑 → 自动采用该 `artist`；
2. 存在多位不同 `artist`（含个人专辑合作曲目）或 `compilation=1` → 保持 `H-103` 待拍板状态，不自动静默归入 `Various Artists`，须通过 `--album-artist`（例如个人艺人名或 `Various Artists`）或 `--accept-lookup` 显式确认；
3. 全空 → 保持 `H-103` 待拍板状态（预览路径占位 `Unknown Artist`）。

已确认具体非 `Various Artists` 专辑艺人时（来自源标签、`--album-artist` 或 `--accept-lookup`），即使包含合唱曲目，曲目文件名仍按常规个人专辑模板 `{track:02} - {title}.{ext}` 命名（不视为合辑）。

## 2. 中文文件名与路径安全规范

- **单一净化实现**：统一复用 `internal/branches/archive.SanitizeSegment` 与 `archive.SanitizeFileName`，禁止在 `internal/hygiene` 或 `internal/app` 重复实现。
- **Unicode 规范化**：写入阶段统一将目标路径段转为 **NFC**（使用已批准的纯 Go 包 `golang.org/x/text/unicode/norm`，零 CGo；避免 macOS APFS NFD 与 Linux/NAS NFC 不一致导致撞名）。
- **非法字符与边界清理**：
  - 控制字符（`<0x20`、`0x7f`）及 `/\:*?"<>|` 替换为 `_`；
  - 清理文件名与目录名**末尾的点 `.` 与空格**；
  - 拒绝 `.` 与 `..`；
  - Windows 保留设备名（`CON`、`PRN`、`AUX`、`NUL`、`COM1`–`COM9`、`LPT1`–`LPT9`，大小写不敏感）追加 `_`。
- **单段 255 字节硬上限与截断规则**：
  - 每个路径段独立按 **UTF-8 字节数**校验，必须 `<= 255`；
  - 超长时在合法 UTF-8 rune 边界截断，并附加 `~{sha256(full_name)[:6]}`（7 字节）防撞名；
  - 曲目文件名保留序号前缀与扩展名，只截断基名部分；同目录 `.lrc` 复用对应音频截断后的最终基名；
  - 截断后再次清理末尾点与空格。

## 3. 伴随文件规则

| 文件类型 | 归位规则 | 规则编号 |
| --- | --- | --- |
| 系统垃圾（`.DS_Store`、`Thumbs.db`、`desktop.ini`、`._*`、`@eaDir/`、`__MACOSX`） | 静默忽略，仅在技术层记录 | `H-001` |
| 同步歌词 `.lrc` | **必须与对应音频曲目同目录、同基名**（含净化/截断后基名），供 Navidrome / Roon / 数播自动加载；**绝不放进 `Booklet/`** | `H-008` |
| 收藏附件（`.pdf`、扫描图、`.log`、非整轨独立 `.cue`、歌词 `.zip`） | 归拢到专辑目录下的 `Booklet/` | `H-009` |
| 无法匹配曲目的孤立 `.lrc` 或未知杂项文件 | 标为需人工决策（归入 `Booklet/` 或跳过） | `H-106` |

## 4. 封面与无损音频默认规则

- **无损格式不互转**：FLAC 保持 FLAC，ALAC 保持 ALAC，不重编码音频流。
- **禁止 `ffmpeg -c copy` 改音频标签**：2026-12-27 `/tmp` 副本实测证明 `ffmpeg -c copy` 会丢失 M4A 的 9～13 项标签（`isrc`、`releasetime`、`sort_*`、`upc` 等）。写入阶段 FLAC 用 `metaflac`、M4A/ALAC 用 `AtomicParsley` 或经审批的 MP4 标签库原地改副本。
- **外置封面去重（`H-004`）**：多张外置封面只保留最高清一张为 `cover.jpg`（分辨率 → 字节数 → 字典序）；舍弃清单写入日志与 manifest。
- **缺失外置封面提取（`H-005`）**：若无外置封面但音频含内嵌封面，自动提取为 `cover.jpg`。
- **内嵌封面规格（`H-006`）**：默认上限 `800px`、Baseline JPEG；`200 KB` 上限与 `yuvj420p` 强制转换待数播实测后决定。
- **裸轨自动嵌入外置封面（`--embed-cover`，默认开启）**：当目录存在外置封面（`copy_best`）且音轨（FLAC / MP4(ALAC/AAC) / MP3）本身**不含**内嵌封面时，`tidy` 默认将规范化后的 Baseline JPEG（`≤ 800px`）自动嵌入暂存副本，并可显式传 `--embed-cover=false` 关闭；原音轨已有内嵌封面时绝不覆盖（仅按 `H-006` 缩图）；每次嵌入必经 `before.Verify` 与压缩音频字节级哈希零损校验。
- **整轨镜像无损分轨（`--split-cue`，B5，默认关闭）**：未传 `--split-cue` 时保持原有 `H-105` 安全拦截；显式传入 `--split-cue` 时在暂存区按 EAC/XLD 标准将整轨 FLAC/APE/WAV + `.cue` 无损切分为独立 `.flac`（Track 1 保留前导间隙，从采样 `0` 切到第 2 轨 `INDEX 01`），强制执行总采样数零误差 + 拼接原始 PCM SHA-256 与源整轨 100% 逐字节对齐校验 + `flac -t`；原 `.cue`/`.log` 收入 `Booklet/`，`inbox/` 始终只读。
- **伴随子目录归档（`--orphan-policy booklet`）**：显式传入 `--orphan-policy booklet` 时，非符号链接普通子目录（如 `scans/*.jpg`）的常规文件递归安全归入 `Booklet/<子目录>/` 并纳入审批 SHA-256 与 manifest 绑定（遇到任何符号链接或越界路径直接 `H-107` 阻断）；未传或 `skip` 时维持原行为。
- **专辑名规格尾巴清洗（`CleanAlbumTitleSpecSuffix`）**：未显式传 `--album` 时，仅剥离尾部**全部 token 均为明确音频规格词**的括号（如 `(24/48)`、`(24_48)`、`(24-96)`、`[24bit-96kHz]`、`[FLAC]`、`[ALAC]`、`[WAV]`、`[Hi-Res]`、`[DSD64]`、`[MQA]`）；严格保护 `(Deluxe)`、`(Remastered)`、`(Reimagined)`、`(Live)`、`(Acoustic)`、`(Bonus Track Version)`、`(20th Anniversary)`、`- Single`、年份括号与 `(GZS-1133, 24k DCC Gold Disc)` 等版次标识；显式 `--album` 始终优先。
- **`yuvj444p` 提示（`H-007`）**：仅输出 `info` 提示，不标红、不阻断。
- **按容器区分总数标签**：FLAC 用 `TRACKNUMBER`/`TRACKTOTAL`、`DISCNUMBER`/`DISCTOTAL`；M4A 用 `trkn`/`disk` 整数对；MP3 ID3v2.4 用 `TRCK`/`TPOS` `N/Total`。

## 5. `tidy` / `doctor` 体检规则编号（`H-xxx`）

| 规则编号 | 级别 | `auto_fix` | 说明 |
| --- | --- | :---: | --- |
| `H-001` | `info` | 是 | 系统垃圾忽略 |
| `H-002` | `warn` | 是 | 文件名非法字符 / 末尾点空格 / 保留名 / 超 255 字节净化 |
| `H-003` | `warn` | 是 | 曲目连续无歧义时缺失 `tracktotal` 或 `disctotal`（依赖 `rawmeta` 精确读取容器原子） |
| `H-004` | `warn` | 是 | 多张外置封面去重为最高清 `cover.jpg` |
| `H-005` | `warn` | 是 | 缺外置封面但音频有内嵌封面，提取为 `cover.jpg` |
| `H-006` | `warn` | 是 | 内嵌封面超过配置像素上限（默认 `800px`）或为渐进式 JPEG |
| `H-007` | `info` | 否 | 内嵌封面像素格式为 `yuvj444p`（仅提示，不标红） |
| `H-008` | `info` | 是 | `.lrc` 同步歌词与对应音频同目录同基名归位 |
| `H-009` | `info` | 是 | `.pdf`、扫描图、`.log`、非整轨 `.cue`、歌词 `.zip` 归拢至 `Booklet/` |
| `H-010` | `warn` | 是 | FLAC 存在前置 `ID3v2` 或尾部非标准附加数据/水印（如 `QMCI`/`APETAGEX`/`LYRICS3`，扫描尾部 64 KiB），仅在解码原始 PCM MD5 与非零 `STREAMINFO` MD5 **100% 逐字节一致**时判定为可自动清理黄灯；否则一律红灯 `H-101` |
| `H-011` | `warn` | 是 | 三级元数据垃圾分类命中的第 2 级已知垃圾标签（平台 DRM 水印、抓取编号、引流广告、抓轨署名、空值/NUL 占位），保护第 1 级核心/版权/回放增益标签及第 3 级未知自定义标签 |
| `H-101` | `error` | 否 | 音频损坏 / 解码失败 / 假扩展名 / 容器异常 / `flac -t` 失败 |
| `H-102` | `warn` | 否 | 疑似缺轨 / 曲目跳号 / 重复曲目号 / 与外部官方曲目数不符 |
| `H-103` | `warn` | 否 | 缺失关键元数据（年份、专辑艺人、歌手、专辑名、曲名、曲目号） |
| `H-104` | `warn` | 否 | 多版次候选冲突 / 曲目间专辑级标签不一致 |
| `H-105` | `warn` | 否 | 整轨镜像（`APE+CUE` / `FLAC+CUE` / `WAV+CUE`），提示留待 B5 拆轨 |
| `H-106` | `warn` | 否 | 未知杂项文件 / 孤立 `.lrc` / 未预期嵌套子目录 |
| `H-107` | `error` | 否 | 符号链接 / 越界路径 / 净化截断后文件名冲突 |
| `H-108` | `warn` | 否 | 无损音质疑似异常：假无损频谱一刀切（`spectral_cutoff`）、22 kHz 以上无有效高频（可能是升频或原始录音高频有限，`upsampled_hires`）、或伪 24-bit（原始声道低 8 位全 0，`zero_padded_24bit`）；仅作黄灯提醒，不阻断 |
| `H-109` | `warn` | 否 | MP4/M4A 含购买账号隐私原子（`apID`、`ownr`、`purd`、`xid `；**仅报告原子名，绝不读取或输出内容**）；`tidy plan` 可显式加 `--strip-privacy` 从暂存副本清理 |

## 6. `doctor/v1` 报告格式与退出码

- `musiclib doctor --json` 在 stdout 只输出 JSON，`schema_version` 固定为 `"doctor/v1"`，含 `generated_at`、`config_hash`、`tool_versions`、`root_ref`（`{root_id, rel_path}`）、`summary` 与 `albums[].findings[]`。
- 稳定退出码（与 `internal/app/common.go` 对齐）：
  - `0` (`ExitOK`)：完成且零红灯（默认允许 `info`/`warn`）
  - `2` (`ExitUsage`)：参数/模板/配置错误
  - `3` (`ExitNeedsReview`)：`doctor --strict` 下存在 `needs_decision` 或 `warn`；`tidy` 存在未决阻断项
  - `4` (`ExitValidation`)：发现红灯（`H-101`/`H-107`）、越界路径、Verify 失败、目标已存在或不支持原子不覆盖落位
  - `5` (`ExitRuntime`)：运行时 IO、外部工具崩溃、SQLite 错误或启用查库时离线/超时不可用（`LOOKUP_OFFLINE`，直接拦住不降级）

### 6.1 外部查库与离线策略

- 只读外部查库位于 `internal/adapters/lookup`（主力 Apple Music / iTunes Search & Lookup，**仅在 `not_found` 时降级查询 MusicBrainz**），受 `TestAdapterImportBoundaries` 约束；只输出建议值与证据摘要，绝不自动改文件、确认版次或入库（K1/K3/K5）。
- 内置限速（Apple 默认间隔 4 s，MusicBrainz ≥ 1.1 s）与 `429`/`5xx` 退避重试；缓存为独立本地 JSON 文件目录（默认系统缓存目录 `musiclib/lookup/`，TTL 7 天），**绝不写入 SQLite 账本**。
- **离线直接拦住（[DECISIONS.md](DECISIONS.md) #20）**：启用 `--lookup` 时，若缓存未命中且任一查库源网络离线、超时或不可用，直接 fail-closed 报错拦住（错误码 `LOOKUP_OFFLINE`，退出码 `5`），不做离线手填静默降级；纯本地文件体检请使用不带 `--lookup` 的 `doctor`。

## 7. 暂存、落位、Verify 与已处理指纹（写入阶段契约）

- **暂存隔离**：暂存根必须位于曲库根目录之外且与归档根位于**同一卷**（校验设备号一致且互不为子树），避免 Navidrome 等播放器扫描半成品。
- **逻辑路径**：manifest、JSONL、`doctor/v1` 与已处理清单统一记录 `{root_id, rel_path}`。
- **整张专辑一次性原子落位**：整包组装并通过校验后，Linux 用 `renameat2(RENAME_NOREPLACE)`、macOS 用 `renamex_np(RENAME_EXCL)`；不支持的平台或跨卷直接 fail-closed，严禁逐文件 `os.Link + os.Remove` 或可覆盖的 `os.Rename`。
- **Verify 五道硬门槛**：
  1. 解码后 PCM 哈希 100% 一致；
  2. FLAC `STREAMINFO` MD5 逐字节不变（有 `flac` 时必跑 `flac -t`）；
  3. 标签回读零丢失（白名单生效、自定义 atom 完整保留）；
  4. 清洗后副本复跑 `doctor`：零红灯，仅允许已批准豁免的黄灯与 `info`；
  5. 全部产物 SHA-256 写入 `tidy-manifest.json`。
- **双阶段 WAL JSONL 崩溃恢复**：每步先写 `phase: "intent"` + `fsync`，完成后写 `phase: "done"`/`"failed"` + `fsync`；文件已落位但账本未写入时凭固定幂等键 `tidy:{request_hash}:{album_idx}:...` 补写账本。
- **`request_hash` 绑定**：必须纳入 `config_hash` 与全部 `tool_versions`。
- **收件箱已处理判断（`album_fingerprint`）**：v1 删除 `--move-processed`（严守 K9）。仅在专辑 `COMPLETED` 后对所有音频文件按 NFC 相对路径升序对 `[{rel_path, size_bytes, sha256}]` 做 canonical JSON 再取 SHA-256；任一文件增删改名或字节变化即重新处理。

### 归档前检查与中断恢复

- 一个 `--attach-item` 仅适用于单张专辑。批内多个版次计算出同一目标时，整批在写入前停止。
- `H-005` 提取与 `H-006` 缩图使用相同主图。FLAC / ID3v2.3、v2.4 多图须有唯一 type 3，普通非分片 MP4 取唯一 `covr` 中首个 `data`。其余图片再大也不缩。保留目标用途与描述，回读比对其余完整图片块、顺序与压缩音频。歧义、损坏、不支持的标志、超过 64 MiB 的受检元数据或无法安全调整的媒体偏移均停止改写。
- `H-010` 暂存只复制原生 FLAC 字节。尾标记仅作线索，按总采样数、最后一帧子帧边界及 CRC 核验实际终点，最多剔除 64 KiB 尾部。总样本数未知、校验失败或边界不唯一时拒绝清洗，清洗后再次核验非零 STREAMINFO MD5。
- 写入关键日志失败时停止后续操作。目录移动后若缺失完成记录，`tidy resume` 会将日志中的请求、专辑、目标与清单相互核对，并重读文件大小及 SHA-256。新日志还会校验清单自身的摘要。涉及入账请传入原账本的 `--db`。
- 日志损坏、目标不符或暂存目录状态不明时保留现场并提示复核。处理索引写入中断时，恢复命令需要指定同一 `--processed-index`。
- **伴随文件审批哈希绑定**：外置封面（`cover.jpg` 等）、同步歌词 `.lrc`、附件（`.pdf` / `.log` / `.cue` / `.zip` 等）的大小与 SHA-256 纳入 `tidy_plan/v1` 及 `request_hash`；`apply` 预检与暂存拷贝期间均复核哈希，防止审批后被替换。
- **已处理索引区分归档根与入账意图**：`ProcessedRecord` 同时记录 `archive_root_id`、`archive_root_dir`、`ledger_completed` 与 `collection_intent`。更换归档根或目标目录已缺失时会重新执行完整整理；同归档根且目标已存在但尚未完成入账时，增加 `--claim` / `--attach-item` 会生成 `register_only` 提案，核验已归档目录与清单后**仅补登记账本与 B2 资产**，不重复复制文件、也不重复创建藏品。
