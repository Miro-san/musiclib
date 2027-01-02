# MusicLib 日常使用与审片手册（User Guide）

这份手册写给日常使用 MusicLib 的你：不用读代码，照着抄就能把新收到的电子档安全体检、清洗归档、登记进账本，并让手机和电脑直接看上双馆唱片墙。

> **核心铁律**：收件箱 `inbox/` 里的原始音乐文件**永远只读，绝不会被修改、移动、重命名或删除**。所有清洗、封面瘦身和标签修复都只发生在独立的暂存区副本上，通过校验后才一次性落位到正式曲库。

> 底层工程规则与哈希校验契约见 [FILE-STANDARD.md](FILE-STANDARD.md)；运维与日志规范见 [branches/ops-diagnostics.md](branches/ops-diagnostics.md)。

---

## 1. 四个目录怎么分工（一眼看懂）

建议在 macOS 上固定使用下面四个彼此独立的目录（绝不放进 Git 仓库）：

| 目录（示例路径） | 里面放什么 | 能不能放一起 |
| --- | --- | --- |
| `~/Music/MusicLibTest/inbox/` | 刚下载或抓轨的原始专辑文件夹（只读源头） | 独立 |
| `~/Music/MusicLibTest/library/` | 整理验真后的正式曲库（给 Roon / Navidrome / 数播读） | 独立 |
| `~/Music/MusicLibTest/staging/` | 整理时的临时工作台（**必须与 `library/` 在同一块磁盘上**） | 不能在 `library/` 里面 |
| `~/MusicLibData/` | 运行数据（账本 `ledger.db`、封面缓存 `covers/`、日志 `logs/`、报告 `reports/`、进度与 WAL `state/`、备份 `backups/`） | 与代码仓完全隔离 |

先编译可执行文件和前端静态页（如果你已经编译过，可跳过这一步）：

```zsh
make build
npm --prefix web run build
```

为了下面所有命令都简短好抄，可以在当前终端窗口先设置几个变量（关掉窗口失效，不影响系统设置）：

```zsh
export ML_BIN="$TMPDIR/musiclib-build/musiclib"
export ML_DATA="$HOME/MusicLibData"
export ML_INBOX="$HOME/Music/MusicLibTest/inbox"
export ML_LIB="$HOME/Music/MusicLibTest/library"
export ML_STAGE="$HOME/Music/MusicLibTest/staging"
mkdir -p "$ML_LIB" "$ML_STAGE"
```

---

## 2. 新专辑从收到上墙：8 步标准流程

### 第 1 步：初始化数据目录（只需第一次跑）

这条命令会自动建好 `$ML_DATA` 和它的 6 个子目录（`covers/`、`cache/`、`backups/`、`logs/`、`reports/`、`state/`），并顺带留一份空库初始备份。

```zsh
"$ML_BIN" init --data-dir "$ML_DATA" --with-backup
```

### 第 2 步：只读体检（`doctor`）

先扫一遍 `inbox/` 看有哪些专辑可以直接放行、哪些需要你拍板。加上 `--skip-decode --skip-quality` 可以几秒内先看元数据；正式收货前去掉这两个参数跑全量解码与音质检测。

```zsh
"$ML_BIN" doctor --data-dir "$ML_DATA" --dir "$ML_INBOX"
```

想让它顺便查一下 Apple Music / MusicBrainz 的年份和专辑艺人建议，可以加 `--lookup`（只读查询，断网会直接停下不会乱填）。

### 第 3 步：生成整理提案（`tidy plan`）

每次先对**单张专辑**生成提案 JSON（把下面路径里的专辑名换成你的实际文件夹名）。`--claim --kind digital` 表示你确认把这张数字无损正式记入收藏账本；提案默认写进 `/tmp/ml-plan.json`，同时自动在 `$ML_DATA/reports/` 生成诊断报告。

```zsh
"$ML_BIN" tidy plan --data-dir "$ML_DATA" --dir "$ML_INBOX/Hybrid Theory" --archive-root "$ML_LIB" --staging-root "$ML_STAGE" --claim --kind digital --out /tmp/ml-plan.json
```

### 第 4 步：审提案并记住确认哈希

仔细看终端打印的 `tidy plan` 输出：

- 检查**目标路径**是不是你想要的样子（例如 `Linkin Park/2000 - Hybrid Theory/01 - Papercut.flac`）；
- 检查有没有**未决黄灯**（`H-103` / `H-105` / `H-106` / `H-108` 等，处理方式见第 4 节速查表）；
- 复制输出里的 `request_hash`（一串 64 位字符），或者直接用下面的命令自动读出你刚刚审过的那份提案哈希。

### 第 5 步：正式执行清洗与原子落位（`tidy apply`）

只有传入 `--approve --confirm-hash` 才会真正复制、清洗、跑五道硬校验并落位进 `$ML_LIB`。把下面 `<REQUEST_HASH>` 替换成第 4 步看到的 `request_hash`：

```zsh
"$ML_BIN" tidy apply --data-dir "$ML_DATA" --plan /tmp/ml-plan.json --approve --confirm-hash <REQUEST_HASH>
```

如果不满意这份提案，改用 `--reject` 或 `--cancel` 取消（零写入）。

如果执行中途断电或中断，看错误提示里的 WAL 文件路径，用 `resume` 接着完成：

```zsh
"$ML_BIN" tidy resume --data-dir "$ML_DATA" --wal "$ML_DATA/state/tidy-wal-xxxx.jsonl"
```

### 第 6 步：同步展厅元数据、封面、曲目与歌词（`gallery sync`）

这一步只读扫描正式曲库 `$ML_LIB`，提取外置/内嵌高清封面与主色、用 `ffprobe` 写入曲目表、按 `人工手写 > 同目录 .lrc > 内嵌歌词` 优先级同步歌词，并把未关联的流行专辑自动挂上 `gallery_works`。

```zsh
"$ML_BIN" gallery sync --data-dir "$ML_DATA" --root "library=$ML_LIB" --link-works
```

### 第 7 步：重建全库搜索索引（`search-reindex`）

每次批量入库后跑一次，确保手机搜索胶囊和桌面端 `⌘K` 能搜到所有中文、英文、无重音拼写和目录编号。

```zsh
"$ML_BIN" gallery search-reindex --data-dir "$ML_DATA"
```

### 第 8 步：启动展厅服务，手机和电脑一起看

只在当前这台 Mac 本机看：

```zsh
"$ML_BIN" serve --data-dir "$ML_DATA" --addr 127.0.0.1:8080 --static-dir web/dist --gallery-state --enable-intake
```

想用同一 Wi-Fi 下的 iPhone 打开体验，把监听地址改成 `0.0.0.0:8080`，然后用 Mac 的局域网 IP 访问（例如 `http://192.168.1.20:8080/m`）：

```zsh
"$ML_BIN" serve --data-dir "$ML_DATA" --addr 0.0.0.0:8080 --static-dir web/dist --gallery-state --enable-intake
```

常用页面入口：

- 移动馆（手机竖屏、3D 翻面、底部液态玻璃 Dock）：`/m`
- PC 唱片馆（桌面宽屏、唱片墙、`⌘K` 全库检索）：`/pc`

平时只是想只读看馆藏、不想误改任何东西，去掉 `--gallery-state` 和 `--enable-intake` 启动即可。

---

### 实体唱片先登记、后抓轨挂接闭环

如果先收到实体 CD / 黑胶，可以用 CrateScout 导出的 `intake_item/v1` `.ndjson` 先登记进账本，等后续用 XLD 等工具抓轨完成后，再把无损文件挂接到同一条收藏记录（不重复新增收藏数量，严守 K2）：

1. 在 `/m` 移动馆右下角点击入库按钮，切到「JSON / NDJSON 导入」Tab，点击「选择 .ndjson / .json 文件」读取本地文件（若 iPhone Safari 灰显 `.ndjson`，点下方「iPhone 如灰显文件，点此选任意文件」兜底），先点「先预览」确认 `将新增 / 重复重放 / 阻断` 摘要，再点「提交导入账本」。
2. 若需让局域网内的 CrateScout 网页端直接向 `musiclib serve` 推送入库预检或提交，启动时按需加上 `--cors-origin` 精确白名单（默认关闭，严禁使用 `*` 通配符，仅对 `/api/v1/intake/*` 生效）：

```zsh
"$ML_BIN" serve --data-dir "$ML_DATA" --addr 0.0.0.0:8080 --static-dir web/dist --gallery-state --enable-intake --cors-origin https://cratescout.example.com
```

3. 查看所有「已登记实体但尚未挂接可播数字文件」的待抓轨唱片，直接复制输出的挂接命令模板：

```zsh
"$ML_BIN" collection pending-rip --data-dir "$ML_DATA"
"$ML_BIN" collection pending-rip --data-dir "$ML_DATA" --query "Lamp" --json
```

4. 抓轨后运行 `tidy plan`：若未传 `--claim` 与 `--attach-item` 且本地账本可读，工具会做一次纯只读比对并在对应专辑下提示待抓轨实体盘的 `item_id`；确认就是该盘时加上 `--attach-item <item_id>` 重新生成提案并按常规 `tidy apply` 执行挂接：

```zsh
"$ML_BIN" tidy plan --data-dir "$ML_DATA" --dir "$ML_INBOX/XLD输出目录" --archive-root "$ML_LIB" --staging-root "$ML_STAGE" --attach-item <ITEM_ID> --out /tmp/ml-attach-plan.json
```

## 3. 整理后的目录长什么样

整理完成后，`$ML_LIB` 里会呈现出干净、统一的层级：

```text
library/
  宋冬野/
    2026 - 再想想/
      01 - 雨 (Intro).m4a
      01 - 雨 (Intro).lrc
      02 - 與我交談.m4a
      ...
      cover.jpg
      tidy-manifest.json
      Booklet/
        再想想 歌词文件.zip
        booklet.pdf
        rip.log
  Linkin Park/
    2000 - Hybrid Theory/
      01 - Papercut.flac
      ...
      cover.jpg
      tidy-manifest.json
      Booklet/
        0-Liner NotesHD093624949107.pdf
```

多碟专辑会按 `Disc 01/`、`Disc 02/` 分层；合辑（确认专辑艺人为 `Various Artists`）会在曲名前带单曲艺人名 `{track:02} - {artist} - {title}.{ext}`；确实缺年份且你显式传入 `--year-unknown` 时，目录名只写 `{album_artist}/{album}`，绝不会造假 `Unknown - 专辑名`。

### 伴随文件归位规则

- **哪些文件留在曲目同级**：只有**能匹配对应音频的同步歌词 `.lrc`** 会跟歌曲放在同一层，并统一改成与清洗/截断后音频完全一致的文件名基名。这样 Roon / Navidrome / 便携数播才能自动配对滚动歌词。
- **哪些文件收进 `Booklet/`**：`.pdf` 电子内页、扫描图、抓轨 `.log`、非整轨独立 `.cue`、动态范围报告（如 `foo_dr.txt`）以及歌词 `.zip` 压缩包，全部归拢到专辑下的 `Booklet/` 子目录，保持曲目层清爽。
- **为什么歌词 `.zip` 不自动解压**：压缩包可能含重复版本、非对应语言的歌词、子目录结构或非法文件名，甚至存在压缩炸弹或覆写风险；所以 `tidy` 会安全地原样放进 `Booklet/`，等你确认需要哪份 `.lrc` 时再人工挑选放回曲目同级（然后重跑 `gallery sync`）。
- **封面策略（外置高清 + 内嵌瘦身 + 裸轨自动嵌图）**：
  - **外置 `cover.jpg`**：保留最高清的一张原图（多张去重按分辨率 → 字节数 → 名字）；如果缺外置封面，会自动从音频内嵌封面提取一张高清 `cover.jpg`。
  - **内嵌封面**：只瘦身超过 `800px` 或渐进式的 JPEG 主图，保护数播与车机兼容性，同时不碰其余副图块和压缩音频流。
  - **裸轨自动嵌图（默认开启）**：如果目录里有外置封面（`cover.jpg`），但某些音轨（FLAC / M4A / ALAC / MP3）本身没有任何内嵌封面，`tidy` 默认会把一份规范化后的 Baseline JPEG（`≤ 800px`）自动嵌进这些裸轨，方便数播、车机和播放器直接显示封面；已有内嵌封面的音轨绝不会被覆盖。不想自动嵌图时，在 `tidy plan` 显式加 `--embed-cover=false`。
- **无损音频绝不重编码**：FLAC 永远保持 FLAC，ALAC 永远保持 ALAC，落位前必须通过解码 PCM 哈希 100% 一致校验（FLAC 额外校验 `STREAMINFO` MD5 与 `flac -t`）。
- **清单与审计**：每张整理完的专辑里会附一份 `tidy-manifest.json`，记录全部产物文件的 SHA-256、标签改动与豁免项，作为后续核验与中断恢复依据。

---

## 4. 审片速查表（遇到警告怎么办）

在跑 `doctor` 或 `tidy plan` 时，看到这些编号不用慌，按下面对照拍板就行：

| 规则编号 | 大白话含义 | 该怎么判断 / 怎么传参 |
| --- | --- | --- |
| `H-001` | 系统垃圾（`.DS_Store`、`._*`、`Thumbs.db`） | 自动忽略，不用管 |
| `H-003` | 缺曲目总数或碟数标签（如只有 `1` 没有 `1/12`） | 自动补齐 |
| `H-004` / `H-005` / `H-006` | 多张外置封面去重 / 缺外置封面自动提取 / 内嵌封面大于 800px 瘦身 | 自动处理（外置仍保留高清） |
| `H-008` / `H-009` | `.lrc` 同级归位 / `.pdf` `.log` `.zip` 等进 `Booklet/` | 自动处理 |
| `H-010` | FLAC 前置 ID3v2 或尾部平台水印（解码 PCM MD5 完全一致才黄灯） | 暂存副本自动无损清除；若变红灯 `H-101` 说明文件疑似损坏，不要强行入库 |
| `H-011` | 已知垃圾标签（如平台下载声明、广告引流、空值占位） | 暂存副本自动清理并写入 manifest，核心版权标签与自定义标签受保护 |
| `H-101` / `H-107` | **红灯**：音频损坏、假扩展名、解码失败、越界软链或重名冲突 | **必须停下排查源文件**，不能豁免 |
| `H-102` | 曲目缺失或曲号跳号（例如缺少第 3 轨，或曲号不连续） | 先核对是否漏下文件；确认原版如此（如隐藏轨/部分收录）可在 `tidy plan` 加 `--allow-warn H-102` 放行 |
| `H-103` | 缺关键元数据（专辑艺人、年份、曲名或曲目号） | 人工确认后传 `--album-artist "艺人名"`、`--year 2004`（实在查不到年份传 `--year-unknown`）、`--album "专辑名"` |
| `H-104` | 同目录内曲目的专辑级标签互相冲突（如部分轨年份或专辑名不一致） | 人工确认正确值后用 `--album-artist` / `--album` / `--year` 统一覆写，或确认属合理差异后加 `--allow-warn H-104` |
| `H-105` | 整轨镜像（`APE/FLAC/WAV + CUE` 单一大文件） | 默认预期拦截；需要无损分轨入库时显式传 `--split-cue`（在暂存区按 EAC/XLD 标准切为独立 `.flac`，第 1 轨保留前导间隙，强制执行总采样零误差与拼接 PCM 逐字节对齐校验） |
| `H-106` | 未知杂项文件（如 `foo_dr.txt`、`info.txt`）、孤立 `.lrc` 或嵌套子目录（如 `scans/`） | 想保留就加 `--orphan-policy booklet`（同步递归归入 `Booklet/scans/...` 并核验 SHA-256，遇到软链直接阻断）；不需要就加 `--orphan-policy skip` |
| `H-108` | 无损音质疑似异常（频谱一刀切、22kHz 以上无高频、伪 24-bit） | 仅提醒不阻断。模拟老录音重制（例如 1960 年代古典交响乐 24/96）高频自然偏少是正常的，确认可接受后在 `tidy plan` 加 `--allow-warn H-108`；若是明确 MP3 转假无损则建议重新找源 |
| `H-109` | M4A/ALAC 里带 Apple 购买账号隐私原子（`apID` / `ownr` / `purd` / `xid `） | 不影响播放；如需从暂存副本去掉隐私原子，加 `--strip-privacy`（只报告原子名，绝不读取或打印你的账号内容） |

例如，同时补专辑艺人、年份：

```zsh
"$ML_BIN" tidy plan --data-dir "$ML_DATA" --dir "$ML_INBOX/她说 概念自选集" --archive-root "$ML_LIB" --staging-root "$ML_STAGE" --album-artist "林俊杰" --year 2010 --claim --kind digital --out /tmp/ml-plan.json
```

整轨镜像（如 `FLAC/APE/WAV + CUE`）无损分轨并一并归档 `info.txt` 与 `scans/` 扫图（`tidy` 默认自动剥离 `(24/48)`、`[FLAC]`、`[Hi-Res]` 等纯规格尾巴，严格保留 `(Remastered)`、`(GZS-1133, 24k DCC Gold Disc)` 等版次标识；想覆盖专辑名请显式传 `--album`）：

```zsh
"$ML_BIN" tidy plan --data-dir "$ML_DATA" --dir "$ML_INBOX/1986 Metallica - Master Of Puppets (1999, DCC Compact Classics, GZS-1133, USA)" --archive-root "$ML_LIB" --staging-root "$ML_STAGE" --split-cue --orphan-policy booklet --claim --kind digital --out /tmp/ml-metallica-plan.json
```

如果 `inbox/` 里某张专辑已经成功 `COMPLETED` 入库，以后再扫它时会自动通过 `album_fingerprint`（音频文件相对路径、大小和 SHA-256 指纹）识别跳过，不会重复复制；如果文件夹里增删改了任意音频字节，指纹变化后才会重新提示处理。

---

## 5. 古典专辑说明与日常排障

### 古典专辑怎么进古典馆？

像「一张碟装了两部交响曲（贝多芬第五 + 肖斯塔科维奇第十）」这种古典唱片，涉及**作曲家 → 作品 → 录音 → 载体版本**四层结构，建议按下面两种场景走正式命令：

1. **新收到的古典专辑**（从一开始就不进流行馆）：在 `tidy plan` 时加上 `--repertoire classical`（必须同时搭配 `--claim` 或 `--attach-item`）。`tidy apply` 落账后会自动把这张发行标成 `classical`，后续 `gallery sync --link-works` 会自动跳过流行建档，不会误进流行馆：

```zsh
"$ML_BIN" tidy plan --data-dir "$ML_DATA" --dir "$ML_INBOX/我的古典专辑" --archive-root "$ML_LIB" --staging-root "$ML_STAGE" --repertoire classical --claim --kind digital --out /tmp/ml-plan.json
```

完成 `tidy apply` 和 `gallery sync --link-works` 后，如账本里还没有对应作曲家，先用官方命令补齐作曲家与中文显示名：

```zsh
"$ML_BIN" artist add --data-dir "$ML_DATA" --name "Ludwig van Beethoven" --json
"$ML_BIN" artist display-name --data-dir "$ML_DATA" --artist <COMPOSER_ID> --value "贝多芬" --reason "简体中文展示名"
```

再写一份古典种子 YAML（放在仓库外，最小示例见下方），先不加 `--apply` 预览，确认无误后正式写入并重建搜索索引：

```yaml
schema_version: 1
composers:
  - artist_id: "<COMPOSER_ID>"
    era: "classical"
    birth_year: 1770
    death_year: 1827
    bio_short: "德国作曲家，古典主义向浪漫主义过渡的核心人物。"
works:
  - id: "w-beethoven-sym5"
    composer_artist_id: "<COMPOSER_ID>"
    title: "C小调第五交响曲"
    original_title: "Symphony No. 5 in C minor"
    nickname: "命运"
    catalogue_system: "Op."
    catalogue_number: "67"
    work_form: "symphony"
    key_signature: "C minor"
    composition_year_text: "1804-1808"
recordings:
  - id: "rec-beethoven-sym5-karajan-1961"
    work_id: "w-beethoven-sym5"
    performers:
      - role: "conductor"
        name: "Herbert von Karajan"
      - role: "orchestra"
        name: "Berliner Philharmoniker"
    recording_year_start: 1961
    audio_channel: "stereo"
    is_live: false
release_profiles:
  - release_id: "<RELEASE_ID>"
    repertoire: "classical"
    disc_count: 1
    edition_note: "24-bit/96kHz Remaster"
release_contents:
  - id: "rc-beethoven-sym5-slot1"
    release_id: "<RELEASE_ID>"
    recording_id: "rec-beethoven-sym5-karajan-1961"
    position: 1
    disc_start: 1
    track_start: 1
    disc_end: 1
    track_end: 4
```

```zsh
"$ML_BIN" classical seed --data-dir "$ML_DATA" --file /tmp/my-classical.yaml
"$ML_BIN" classical seed --data-dir "$ML_DATA" --file /tmp/my-classical.yaml --apply
"$ML_BIN" gallery search-reindex --data-dir "$ML_DATA"
```

2. **历史已经误进流行馆的古典专辑**：默认情况下，`classical seed --apply` 会安全拦下任何已标记为 `pop` 的发行，防止手滑改类。确认无误后显式加上 `--confirm-reclassify`，它会在同一个数据库事务内把发行切到 `classical`、解除并清理旧的流行 `album` 挂接（避免双馆同时出现同一张碟），同时完好保留已有封面、曲目表、歌词、收藏记录和 B2 数字文件关联：

```zsh
"$ML_BIN" classical seed --data-dir "$ML_DATA" --file /tmp/my-classical.yaml --apply --confirm-reclassify
"$ML_BIN" gallery search-reindex --data-dir "$ML_DATA"
```

### 遇到问题去哪里看？

- **服务端运行日志**：`$ML_DATA/logs/server.log`（JSON Lines 格式，自动按 `10 MiB × 5` 份轮转，只记录 4xx/5xx、超过 300ms 的慢请求和异常堆栈）。
- **批量入库与清洗诊断报告**：`$ML_DATA/reports/`（每次 `tidy plan`、正式 `tidy apply`、`gallery sync`、`gallery enrich-batch`、`intake import` 自动生成的 `diagnostic_report/v1` JSON，里面直接列出缺封面、无曲目、处理失败项和建议重跑的 ID / 路径）。
- **看当前账本和展厅覆盖率**：

```zsh
"$ML_BIN" stats --data-dir "$ML_DATA"
"$ML_BIN" gallery status --db "$ML_DATA/ledger.db"
"$ML_BIN" asset status --db "$ML_DATA/ledger.db"
```

- **给账本做一份随时可还原的备份**（默认写进 `$ML_DATA/backups/`）：

```zsh
"$ML_BIN" backup --data-dir "$ML_DATA"
```
