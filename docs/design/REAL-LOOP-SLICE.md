# 真实音乐整理闭环：最小纵向切片设计（Q-A–Q-G 第一版基线，2026-12-26）

- **状态**：设计基线已获 Miro 13:30 批准（Q-A–Q-G 第一版）；**实现未启动**（R-001–R-006 任务卡见 `docs/tasks/`，写入型阶段须另行确认与授权；13:32 明确：涉及命名、标签字段、运行依赖、批准交互的细节整理为一页决策清单，暂不擅自冻结）
- **依据**：Miro 13:30《…Q-A–Q-G 设计批准及下一轮易用性验收》、13:32《批准 DEV-005a 设计决定并启动实施》
- **现有代码**：仅 `internal/storage` + `cmd/musiclib`（`internal/core`、`internal/adapters` 目前只有 README，需要新建）
- **红线**：原始音乐文件始终只读；未批准不访问真实曲库；不自动写库/复制/改标签；不覆盖已存在目标；无未批准第三方依赖；不联网（第一阶段）

## 0. 测试样本（已就绪）

- 源：OpenList `openlist:/baidu-netdisk/Music/宋冬野 - 再想想 (2026-06-29)ALAC 16bit 44khz) AM JP 内嵌歌词`（rclone WebDAV 只读 copy，源端未改）
- 本地：`/home/superbrick/music-samples/songdongye-zaixiangxiang/`（13 files，350.6 MiB：11 首 m4a + cover.jpg + 歌词 zip）；SHA-256 清单 `/home/superbrick/music-samples/songdongye-zaixiangxiang.sha256`
- 测试输出目录（隔离、可配置）：默认 `~/music-samples/archive-out/`；不触碰 `/home/superbrick/music`
- `ffprobe` 实测可读内嵌标签（title/album/artist/track/date）

## 1. 已批准的 Q-A–Q-G 第一版基线（按 Miro 13:30 编号）

| 项 | 决定 |
| --- | --- |
| Q-A 归档根目录 | 测试默认 `~/music-samples/archive-out/`，与源隔离；**路径可配置，不硬编码** |
| Q-B 命名布局 | 默认 `<Artist>/<Year> - <Album>/<NN> - <Title>.<ext>`；**可配置模板**；处理非法字符与缺失字段；**重名不得覆盖**，冲突进提案/待确认 |
| Q-C 标签写入 | 首批仅 `Title`/`Artist`/`Album`/`Track`/`Date` 五项、**可配置白名单**；保留其他原始标签；**只写归档副本，不改源文件** |
| Q-D 工具 | 第一阶段用 `ffprobe` **只读**探测；依赖检查与可理解报错；写标签副本的实现方案须单独说明并测试，**不把 ffprobe 当写工具** |
| Q-E 外部识别 | 第一阶段**不联网 MusicBrainz**，只用本地标签/local_tags；不确定身份不得自动猜测确认 |
| Q-F 人工批准 | CLI `plan` + `apply --approve`；默认 dry-run；plan 展示源文件、识别依据与置信/待确认状态、目标路径、拟写标签、冲突、实际写入清单；未批准不得写库/复制/改标签；**apply 绑定提案版本/摘要** |
| Q-G 范围 | 按 S1–S7 分阶段实施、独立验收；先跑通这一张测试专辑，不扩成通用媒体管理平台 |

**配置原则（Miro 特别强调）**：Q-A/B/C 为第一版默认配置而非永久规则，日后可改；**配置变更不得自动重排历史文件**；首版不做完整设置界面，但必须写清配置入口、默认值、校验规则与变更影响（细则见 `docs/design/REAL-LOOP-DECISIONS.md` 一页决策清单）。

## 2. 最小纵向切片

| 步骤 | 输入 → 输出 | 对应任务卡 |
| --- | --- | --- |
| S1 扫描 | 单目录只读 → TrackCandidate/AlbumCandidate | R-001 |
| S2 身份识别 | 本地标签 → 候选身份与识别依据 | R-002 |
| S3 个人规则 | 读已批准 display_preferences/identity_decisions | R-002 |
| S4 生成提案 | JSON 提案（含幂等 key/request_hash、目标路径、拟写标签、冲突、待确认）不写库 | R-002 |
| S5 人工批准 | `plan` 展示 → `apply --approve` 唯一写库入口（`RunIdempotent`） | R-003（写入型，待授权） |
| S6 安全复制归档 | 新路径 O_EXCL 不覆盖 + SHA-256 校验 + 可重试 | R-004（写入型，待授权） |
| S7 标签写入副本 | 白名单字段、保留其他标签、只写副本 | R-005（写入型，待授权） |
| 验收 | 样本端到端演示 + 技术/易用性分栏材料 | R-006 |

任务卡：`docs/tasks/R-001-SCAN-ADAPTER.md`、`R-002-IDENTITY-PROPOSAL.md`、`R-003-APPROVE-IDEMPOTENT.md`、`R-004-SAFE-COPY-ARCHIVE.md`、`R-005-TAG-WRITE-COPY.md`、`R-006-E2E-USABILITY-REVIEW.md`（均草案；R-003/R-004/R-005 为写入型，须单独批准）。

## 3. 易用性验收（Miro 13:30，下一轮评审必须提供）

交付真实专辑端到端演示材料（命令、关键输出、提案示例），从用户视角检查：

1. 初次使用能否清楚设置路径、模板、标签字段，并得到依赖/目录检查反馈；
2. `plan` 是否易懂：文件会去哪、为何这样识别、哪些字段变化、哪里需确认；
3. 人工批准是否明确不易误操作；拒绝/取消后零写入；
4. 冲突、缺失标签、非法路径、`ffprobe` 缺失、复制/标签失败时提示可理解、有下一步；
5. 能否安全重试并核对副本 SHA-256，源文件前后哈希不变；
6. 默认配置足够简单且保留自定义能力。

**报告方式**：技术正确性（测试/构建/故障注入）与易用性（演示走查）分开报告，问题分阻塞/非阻塞并给建议调整；不做 GUI，先把 CLI `plan`/`apply` 流程做清晰。

## 4. 待确认细节（一页决策清单：`docs/design/REAL-LOOP-DECISIONS.md`）

命名模板语法与缺失字段/非法字符规则、标签白名单精确字段名与写入实现方案、`ffprobe` 依赖声明方式、批准交互细节、首批范围确认等。Owner/Copilot 确认前不冻结、不启动写入型实现。
