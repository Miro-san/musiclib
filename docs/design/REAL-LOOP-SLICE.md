# 真实音乐整理闭环：最小纵向切片设计草案（待 Owner/Copilot 确认）

- **状态**：**草案 / 待 Owner 决定与 Miro 确认**（不派 Worker、不开始实现）
- **日期**：2026-12-26
- **依据**：Miro 13:03 邮件"真实业务闭环：扫描一张真实专辑 → 识别身份 → 应用个人规则 → 生成提案 → 人工批准 → 安全复制归档与标签写入"；现有代码仅 `internal/storage` + `cmd/musiclib`（`internal/core`、`internal/adapters` 目前只有 README，需要新建）。
- **目标**：以最小切片尽快跑通真实整理流程，保持 AGENTS.md 红线（原始文件只读、未批准不访问真实曲库目录、未批准不引入第三方依赖、不自动覆盖/删除）。

## 0. 测试样本（已就绪）

- 来源：OpenList（`openlist:/baidu-netdisk/Music/宋冬野 - 再想想 (2026-06-29)ALAC 16bit 44khz) AM JP 内嵌歌词`），通过 rclone WebDAV copy 下载，**源端未修改**。
- 本地：`/home/superbrick/music-samples/songdongye-zaixiangxiang/`（13 files，350.6 MiB）：11 首 `.m4a`（01–11）+ `cover.jpg` + `再想想 歌词文件.zip`。
- 用途：真实专辑目录作为只读输入夹具；所有实验写入独立输出目录，**不触碰** `/home/superbrick/music`（root 所有）或其他真实曲库。

## 1. 最小纵向流程（本次切片必须端到端打通的 7 步）

| 步骤 | 输入 → 输出 | 说明（最小实现） |
| --- | --- | --- |
| S1 扫描 | 专辑目录 → 候选曲目清单（路径、格式、时长、内嵌标签原始值） | 只读；只扫描显式传入的一个目录（不递归大片库）；不依赖外部 API |
| S2 身份识别 | 候选 → 规范化 artist / release / tracks + 身份决策候选 | 先用内嵌标签建立候选；与库中现有记录比对；未命中产出"新建候选"而非自动写库；Provider 先仅 `local_tags`（MusicBrainz 联网见 Q-D） |
| S3 个人规则 | 读取已批准 `display_preferences` / `identity_decisions` → 修正显示名/命名/合并选择 | 只读已批准规则，不新增规则类型、不自动冻结未批准规则（Q2/Q4/Q5/Q7 仍未决） |
| S4 生成提案 | 上述结果 → 单一 JSON 提案（含将写入的实体/关系/命名/复制计划/标签修改清单 + 幂等 key + request_hash） | **不写 SQLite、不复制、不写标签**；提案可读、可拒绝 |
| S5 人工批准 | 提案 → 批准记录（CLI 或批准文件） | 批准是唯一写库入口；用 `RunIdempotent` 幂等落库（同一提案重复批准结果一致） |
| S6 安全复制归档 | 批准后的复制计划 → 新路径副本 + 校验记录 | 源只读；目标必须不存在（`O_CREATE|O_EXCL` / 不覆盖）；逐文件 SHA-256 校验；来源/时间/哈希记录在库或清单；失败不删除源 |
| S7 标签写入（副本） | 副本文件 → 按提案写入规范化标签 | **只写归档副本，原始文件永不修改**；写入前后可校验；首批字段见 Q-C；本步可开关（先 dry-run 展示） |

## 2. 建议的最小技术边界

- **命名与归档布局（草案，Q-B）**：`<archive_root>/<Artist>/<Year> - <Album>/<NN> - <Title>.<ext>`；封面 `cover.jpg` 随目录复制；未知字段用 `Unknown` 占位并在提案标注。
- **数据库**：使用现有 `internal/storage`（SQLite）；不新增表结构（沿用 DEV-003 已批准的 12 表）；提案与批准记录先放内存/JSON 文件，落库只写已批准实体（artist/release/collection_item/identity_decisions/external_identities/source_metadata）。
- **读标签**：不新增第三方依赖优先方案——调用本机已有 `ffprobe`（`~/.hermes/tools/ffmpeg-9.0.1-.../bin/ffprobe`）作为只读探测（Q-E：是否允许运行时依赖外部 `ffprobe`，或改为批准一个 Go 标签库）。
- **输出与工作区**：测试归档根目录建议 `/home/superbrick/music-samples/archive-out/`（与源夹具分离）；数据库位置 `~/.hermes/profiles/leader/cache/scratch/musiclib-e2e/` 或 `~/music-samples/db/`（不提交仓库）。
- **CLI 最小面**：`musiclib` 增加两个动作（草案）：`plan --dir <album>`（输出提案 JSON）与 `apply --plan <json> --approve`（写库 + 复制 + 可选标签写入）。不先做插件系统/配置中心。

## 3. 任务拆分（后续小卡，逐卡交付与复核）

1. **R-001 扫描夹具与只读探测**：新建 `internal/adapters/localfs`（只读列目录＋读标签，经 `ffprobe` 或批准库）＋对样本专辑的测试（11 曲、cover、中文/特殊字符文件名），Core 类型（TrackCandidate/AlbumCandidate）。
2. **R-002 身份识别与提案生成**：Core 匹配规则（标签规范化 → 已有实体比对 → 新建候选），输入样本专辑生成 JSON 提案；不写库；幂等 key/request_hash 规则。
3. **R-003 人工批准 + 幂等落库**：CLI 批准入口 + `RunIdempotent` 写库；重复批准/崩溃重试验证（复用 T1–T5 思路）；拒绝提案不留数据。
4. **R-004 安全复制归档**：新路径非覆盖复制、逐文件 SHA-256 校验、失败清理并保留源、归档清单记录；复制前后不得修改源文件（测试断言源哈希不变）。
5. **R-005 标签写入副本**：对副本写标准标签（先 dry-run 展示差异，再写入），写入后校验源哈希未变；可选字段见 Q-C。
6. **R-006 端到端验收**：在 `music-samples` 副本上跑完 S1–S7，产出运行记录、提案、校验清单与恢复说明；复核后决定是否接近真实曲库（需另批）。

## 4. 需要 Owner 决定（也会写入给 Miro 的汇总）

- **Q-A 归档目标根目录**：建议先用 `/home/superbrick/music-samples/archive-out/`（不碰真实音乐库）；确认可接受。
- **Q-B 命名/目录布局**：是否采用 `<Artist>/<Year> - <Album>/<NN> - <Title>.<ext>`；多碟、合辑、未知年份的占位规则。
- **Q-C 标签写入字段**：首批写入 `title / artist / album / album_artist / track / disc / year`（UTF-8），不写歌词/封面内嵌？是否需要同时保留原标签备份副本？
- **Q-D 外部识别来源**：首批是否仅本地标签＋个人规则（不联网）；MusicBrainz 等外部 API 是否需要且允许联网（需另批 Adapter 范围与速率限制）。
- **Q-E 标签读取实现**：使用本机 `ffprobe`（无新依赖但不保证每台机器都有）还是批准引入一个 Go 标签解析库（需要批准新依赖）；Leader 倾向：适配器封装，首版用 `ffprobe` 并在 README 标注运行前提，后续可替换实现。
- **Q-F 批准交互**：CLI 命令（`plan` + `apply --approve`）还是 JSON 批准文件经命令消费？Leader 倾向前者，便于二次确认与展示差异。
- **Q-G 范围确认**：首批是否只做"扫描 + 提案 + 批准 + 复制归档 + 写副本标签"，不做歌词/封面整理、不去重、不做自动命名历史回滚。

## 5. 验收标准（本次闭环）

1. 样本专辑（只读）→ 提案 JSON 含 11 首曲目、身份候选、命名计划、复制计划、标签差异；源文件哈希不变。
2. 批准后业务行经幂等落库；重复批准/崩溃重放不产生重复数据。
3. 复制归档到新路径，逐文件 SHA-256 校验通过，失败不覆盖不删除源。
4. 副本标签写入成功且源文件未改；可提供"不带标签写入"开关。
5. 全流程在临时/样本目录运行；`go test ./...` 全过（新增测试在 `t.TempDir()` 或样本只读夹具副本上）；无未批准依赖。
