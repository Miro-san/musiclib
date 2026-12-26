# R-002 任务卡（草案）：身份识别与提案生成（只读，不写库）

- **状态**：**Done**（PR #6 已合并，merge commit `d0ebbbd10d20259ad3eeb95d3e46ea0f31bee88e`；报告见 `docs/reports/R-002.md`）
- **日期**：2026-12-26
- **所属**：真实音乐闭环 S2 身份识别 + S3 个人规则 + S4 生成提案
- **前置**：R-001；Q-E（第一阶段不联网 MusicBrainz，只用本地标签）

## 0. v0.5 对齐

- **v0.5 目标**：P2 / Slice 4「安全归档」的提案阶段（对应 Slice 3 实体–数字文件关联）；落实 Q-A–Q-G 基线与"收藏者裁决权"原则。
- **用户可完成的操作/演示**：运行扫描+提案后看到每首"文件→去向、为什么这样识别、哪些字段会变、哪里需要确认"的 proposal JSON；不写库。
- **是否改变产品规则**：否（识别不确定一律 `needs_review`，不新增/改写产品规则；D1–D12 待确认前不冻结）。

## 1. 目标

1. 输入 R-001 的 `AlbumCandidate`，按本地标签规范化生成 artist / release / tracks 候选身份；
2. 与 DB 中已有实体比对（只读查询）：命中已有 → 引用已有 ID；未命中 → 生成"待新建候选"，**不自动确认**；
3. 读取已批准的 `display_preferences` / `identity_decisions`（只读）应用个人规则（显示名/合并选择等）；
4. 输出单一 JSON 提案（`Proposal`）：包含
   - 提案版本/唯一 ID/幂等 key/`request_hash`
   - 源文件清单（路径、大小、SHA-256）
   - 每首曲目的识别依据（来自哪些标签字段、匹配到哪个已有实体/候选）
   - 置信与待确认状态（`confirmed` / `needs_review` / `new_candidate`），不确定一律 `needs_review`，不自动猜测
   - 目标归档路径（按 Q-B 默认模板草案，配置化，非法字符处理、缺失字段占位，重名冲突标出）
   - 拟写标签清单（Q-C 白名单：Title/Artist/Album/Track/Date，保留原始其他标签）
   - 冲突清单与待确认问题
5. 生成提案时绝不写 SQLite、不复制文件、不改标签。

## 2. 明确不做

不写库、不复制、不写标签、不联网、不下载封面、不做合并/拆分（Q2/Q4/Q5/Q7 未决）、不按未批准规则自动确认身份。

## 3. 验收标准

1. 对样本夹具生成合法 JSON 提案：11 首曲目都有识别依据与状态字段；album=再想想 / artist=宋冬野（中文、多语言字符正确编码）。
2. 同一输入重复运行生成相同 `request_hash` 与相同提案内容（确定性排序）。
3. 人为构造缺 album/artist/缺曲目号的候选 → 进入 `needs_review` 且提案给出可读原因，不进入目标名冲突的静默覆盖。
4. 目标路径冲突（模拟同名已存在）→ 列入冲突/待确认清单，不自动改名/覆盖。
5. 现有测试不变绿：本卡只新增 core + 提案测试；不触碰 storage DDL、不改既有语义。
6. 提案不包含任何写操作（测试断言 DB 无变化、源哈希不变）。

## 4. 易用性验收（Miro 13:30）

- 提案输出必须能回答：哪些文件会去哪、为什么这样识别、哪些字段会变化、哪里需要用户确认；
- 问题条目要给出下一步（例如"缺 album 标签：请补充标签或改名后重新 plan"）。

## 实施记录（Worker + Leader，2026-12-26）

- **实现 commit**：`7996a55c301492af7cf8244168af5a61818bf2b9`（分支 `feat/R-002-proposal`；PR #6 base 已调整为 `main`，R-001 合并后合入 main `f112023`，最终 Diff 仅含 R-002 变更）
- **新增**：`internal/core/proposal.go` + `proposal_test.go`；`internal/storage/catalog_read.go` + `catalog_read_test.go`；`internal/adapters/localfs/hash.go` + `hash_test.go`；`scan_integration_test.go` 新增真实专辑端到端提案验收；`internal/core/scan.go` SkippedFile 加 JSON 标签 + `CoverSizes`；`internal/adapters/localfs/scan.go` 记录封面尺寸；报告 `docs/reports/R-002.md`
- **行为**：只读身份识别与提案（不写库/不复制/不改标签/不联网）；`CatalogReader` 仅 SELECT（artists canonical/alias + display_preferences display_name；releases + release_artists）；本地标签众数得专辑身份；0 命中 `new_candidate`、唯一命中 `confirmed`（显示名用于目标路径、标签写入保留原值）、≥2 命中 `needs_review`；缺字段/探测失败/冲突均 `needs_review` + 可读待确认问题；Q-B 默认模板渲染 + 非法字符净化 + 缺失占位（`Unknown`/`00`）+ 路径穿越防护；提案内/已有目标冲突不覆盖；`request_hash` 确定性绑定全部审阅输入，`proposal_id = prp_<hash16>`；歌词文件仍 skipped 不处理（D10-lyrics 待 Copilot 决定）
- **审查与修正（独立子代理，无 Blocker；3 Major + 若干 Minor 已修）**：缺 Artist 标签回填改用本地标签值而非显示名（显示偏好只用于目标路径）；分曲标签与专辑众数不一致时该曲标 `needs_review`；`identity_decisions` 未查询原因写入 `catalog_read.go` 注释与 storage README（P0 仅 external_identities 审计，第一阶段离线无外部身份）；封面 `size_bytes`、空切片 `[]`、重名冲突曲目级问题/依据、模板字面量禁止 `\`/控制字符、目标冲突比对 canonicalTarget、只读断言扩展到 12 表 + 全部 fixture 文件
- **门禁**：`gofmt` 空；`go vet` 过；`MUSICLIB_TEST_ALBUM=... go test ./... -count=1 -v` → **204 PASS / 0 FAIL / 0 SKIP**（R-001 合并后 181 +23）；`-race` 通过；amd64/arm64 build 成功；未改 DDL/go.mod/go.sum/cmd/
- **PR #6 复审整改（Miro 14:33，三项）**：① 提案内目标去重统一用 `canonicalTarget`（大小写不敏感），仅大小写不同的双目标标冲突且不覆盖（新增回归测试）；② 发行版本识别改为保留专辑级候选，仅唯一候选且年份一致（非 pending）才 `confirmed`，缺年份/年份不符/同名多版本一律 `needs_review`（新增 2 测试，未接 MusicBrainz）；③ track/disc 别名定义统一到 `scan.go` 的 `tagFieldAliases`，已消费别名（tracknumber 等）不再出现在 `preserved_tag_keys`（新增 M4A/MP3/FLAC 测试）
- **真实专辑验收**：11 首提案全部 `new_candidate`、`ready_for_approval`、无冲突/问题；目标 `宋冬野/2026 - 再想想/01 - 雨 (Intro).m4a` 等；空目录库 row count 保持 0；两次运行 JSON/hash 一致；fixture 哈希不变
- **状态**：PR #6 已合并（merge commit `d0ebbbd10d20259ad3eeb95d3e46ea0f31bee88e`）；R-002 **Done**；发行版本识别限制见 `docs/reports/R-002.md` §4.1；R-003–R-005 写入型与 DEV-006 未启动

### 发行版本识别限制（Miro 14:40 要求记录）

- 唯一 Artist+Album 候选且年份一致仅代表**本地证据匹配**，不等于用户已确认具体版次；同年不同地区/介质/再版仍可能歧义
- 后续收藏账本关联或写入必须展示候选证据（ID/年份/title/artist/basis）并**经人工批准**，不得自动认领具体版本；`needs_review` 不得写入
