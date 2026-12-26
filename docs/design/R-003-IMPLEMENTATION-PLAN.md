# R-003 实施方案：`plan` 人类可读审阅 + `apply --approve` 人工批准与幂等落库

- **状态**：**R-003a 已批准实施（Miro 15:14）· 实现完成待复审**；R-003b（业务库写入）**未授权**；方案 §5–§6 的写入部分仍待 Owner 批复（只读 plan/审批验证按 Miro 15:14 实施，零写入）
- **日期**：2026-12-26
- **任务卡**：`docs/tasks/R-003-APPROVE-IDEMPOTENT.md`
- **前置**：R-001（扫描）已合并 `27862ae`；R-002（提案）已合并 `d0ebbbd`；DEV-005 `RunIdempotent` 已合并（`internal/storage/idempotency.go`）
- **边界**：R-003 只做 CLI `plan` 摘要 + `apply --approve` 的**账本写入**（artists/releases 等，见 §6 待确认）；**不做**文件复制（R-004）与标签写入（R-005）；不联网、不改源文件、不改 DDL、不新增依赖

## 1. 目标与用户流程（v0.5 私人唱片馆基线）

用户可亲手走通的最小一段：

1. `musiclib plan --dir <专辑目录> --archive-root <归档根> --out proposal.json`
   - 调用 R-001 扫描/哈希 + R-002 只读提案（只读，不写库/不复制）
   - **stdout 输出中文人类可读审阅摘要**（§2），同时把机器可读提案写入 `--out`（含 `request_hash`/`proposal_id`）
2. 用户阅读摘要后决定：
   - `musiclib apply --plan proposal.json --db <catalog.db>`（不带 `--approve`）→ **dry-run**：再打印将写入的账本变更与将执行的前置检查结果，零写入
   - `musiclib apply --plan proposal.json --db <catalog.db> --approve` → 全部校验通过后，单事务幂等写入已批准账本行；失败/冲突/篡改 → 零写入
   - `musiclib apply --plan proposal.json --reject` → 明确拒绝，零写入（退出码 0 或 10 说明拒绝，见 §3）

## 2. `plan` 人类可读摘要（必须包含，顺序稳定）

```
MusicLib 提案 prp_xxxxxxxx  (状态: 可批准 | 需人工确认)
专辑: 再想想   歌手: 宋冬野   发行年: 2026   日期: 2026-06-29
来源目录: <album dir>    归档根目录: <archive root>（已存在/不存在）
身份:
  歌手: 宋冬野 → [已有 artist-id]（标签匹配）
  发行物: 再想想 → [待新建候选]（缺少版本证据/无同名记录/同名多条：列出候选 ID+年份）
汇总: 源文件 12（音频 11 / 封面 1）  待新建歌手 0  待新建发行物 1  冲突 0  待确认问题 0
将写入标签（仅归档副本，保留其他 N 个标签）:
  01. 雨 (Intro).m4a → 宋冬野/2026 - 再想想/01 - 雨 (Intro).m4a
      Title: 雨 (Intro)   Artist: 宋冬野   Album: 再想想   Track: 1/11   Date: 2026-06-29
      （无变化/保留 ISRC、PERFORMER、… 共 18 项）
  02. ...
冲突: （无 / 逐条列出 文件→目标路径→原因）
待确认问题: （逐条编号 + 下一步建议，如“缺 Album 标签：请补充标签后重新 plan”）
跳过文件: 再想想 歌词文件.zip（not an audio or cover file；歌词处理待 D10 决策）
下一步: 确认无误后运行: musiclib apply --plan proposal.json --approve
```

- 所有排序与提案 JSON 一致（确定性）；`needs_review` 时状态明确标红字样“需人工确认”，并拒绝 `apply --approve`（除非问题为零）
- 发行版次证据必须展示（Miro 14:40 §3）：候选 ID/年份/basis 原文提示“本地证据匹配≠用户已确认版次”

## 3. 命令与退出码（草案）

| 命令 | 行为 |
| --- | --- |
| `musiclib plan --dir <dir> [--archive-root <dir>] [--out <new proposal.json>] [--template <tmpl>] [--choose-release <id>] [--json]` | 只读扫描+提案；打印摘要；`--out` 仅写新文件（不覆盖已有/不写源专辑目录/不指向目录库）；写 JSON；`--json` stdout 纯 JSON |
| `musiclib apply --plan <proposal.json> [--db <path>]` | 默认 dry-run：显示将写入行数/实体清单与前检查结果，零写入 |
| `musiclib apply --plan <proposal.json> --approve` | 全部校验通过后在单事务幂等写入；失败零写入 |
| `musiclib apply --plan <proposal.json> --reject` | 明确拒绝：打印“未写入任何内容”，退出码 0 |

退出码（R-003a 已实现）：`0` 成功/已生成提案（`needs_review` 也生成并打印，但明确提示不可 apply）/dry-run/拒绝/取消；`2` 用法/参数错误；`3` 不可应用的 apply 或需重新确认（needs_review/冲突/待确认/空提案；缺 `--confirm-hash` 或不匹配）；`4` 完整性/执行前校验失败（提案哈希/未知字段/源已变/目标冲突/路径越界/归档根不存在）；`5` 运行时/IO 错误。R-003b 写入实现时沿用同一退出码语义。

## 4. 执行前必须复核（任一项失败 → 零写入、退出 4，错误含路径/原因/下一步）

1. **提案完整性**：`schema_version` 受支持；从提案 JSON 重算 canonical `request_hash`（排除 `proposal_id`/`request_hash` 后 SHA-256）必须等于内嵌值；`proposal_id == "prp_"+hash[:16]`；任何字段被改动即拒绝
2. **批准状态**：必须显式 `--approve`；提案 `status` 必须为 `ready_for_approval`；存在任何 `conflicts` 或 `pending_questions` 或曲目 `needs_review` → 拒绝并列出待确认项（人工先解决再重新 plan）
3. **实际文件系统冲突复核**（Miro 14:33/14:40）：归档根目录必须预先存在（不自动创建，D2）；对每首将复制文件的目标路径按 `canonicalTarget`（Clean + 大小写不敏感）检查实际不存在；冲突 → 中止
4. **源文件未变**：重新计算每首 + 封面的 SHA-256 与 `sources[].sha256` 比对；变化/缺失 → 中止
5. **身份不自动认领版本**：`confirmed` 也必须展示证据（候选 ID/年份/basis）；`needs_review` 不可 apply；不根据文件夹名认定版次
6. 只读检查不通过前不得开启写事务

## 5. 写入范围与幂等（草案）

- **写入入口唯一**：`apply --approve` 用单个 `storage.RunIdempotent`（DEV-005 既有 API）事务完成全部行写入 + 幂等响应
- **幂等键**：`scope = "r003.apply"`，`key = proposal_id`，`request_hash = proposal RequestHash`；重复执行同提案 → 返回既有结果（`Replayed`），无重复行；同 key 不同 hash → 冲突错误零写入
- **首版写入候选**（待 Miro/Owner 确认，见 §6）：
  - 若提案为 `new_candidate` 且用户批准：新建 `artists` 行（canonical_name=本地标签 Artist；id 由应用生成 UUIDv4，写入幂等响应以便审计）与/或 `releases` 行 + `release_artists` 行（title=Album，release_year=年份若可解析， credited_name=Artist）
  - 若 `confirmed`：仅记录引用关系/不重复建实体（首版可只读引用，不写）
  - **不写** `collection_items`（v0.5 口径：抓轨不产生本表行；数字归档是否另建 digital 收藏件属产品计数规则，未确认前不做）、`source_metadata`/`external_identities`/`identity_decisions`（无外部源/无外部身份）
  - 是否写 `display_preferences`：否（无可改显示名）
- **失败语义**：校验失败/约束错误/事务回滚 → 零写入；`RunIdempotent` 保证幂等行与业务行同事务；未知提交结果（DEV-005 的 `ErrIdempotencyOutcomeUnknown`）不自动重试，报可诊断错误
- **不写文件/标签**：`apply` 不复制、不写标签、不改源文件；文件动作在 R-004/R-005

## 6. 待确认问题（请 Miro / Owner 批复后开工）

1. R-003 首版写哪些账本行：只建 `artists`/`releases`/`release_artists`？是否要为数字归档创建一个 `collection_items(kind=digital)`（涉及 v0.5 计数口径）？
2. `apply` 是否需要额外的“批准记录”持久化（如 proposal JSON 中写 approved_at/hash 或新建表）？本方案默认只靠 `--approve` + 重算哈希 + 幂等响应记录，不新增 DDL
3. `plan` 默认退出码：`needs_review` 时 plan 返回 0（仅打印提示）还是 3？本方案建议 plan 0、apply 3
4. 配置入口：`--archive-root/--template` 走 CLI 参数，还是先启用 `~/.config/musiclib/config.json`（D1 仍待定）？建议首版仅 CLI 参数 + 内置默认
5. 发行版次人工确认交互：首版是否允许用户对 `needs_review` 候选在命令行显式选择并记录（例如 `--choose-release <id>`），还是必须回标签/目录修正后重新 plan？本方案建议后者（最小、不过早引入裁决交互）

## 7. 测试与验收门禁（实现时）

- `plan` 摘要：对真实测试专辑生成完整中文摘要（含每个文件源→目标、标签单项、冲突/待确认、汇总计数）；无写入（DB 行数/fixture hash 前后一致）
- `apply`：无 `--approve` 零写入；`--approve` 后重复执行 2 次仅 1 次写入且第二次返回相同结果；篡改提案任意字段 → 摘要不符拒绝零写入；`needs_review` → 拒绝并列出问题；执行前目标路径已存在（大小写/规范化）→ 拒绝零写入；源文件变化 → 拒绝零写入；归档根不存在 → 拒绝且不创建
- 事务失败注入 → 回滚零写入；并发/重放参考 DEV-005 T1–T5；`gofmt`/`go vet`/全量测试/`-race`/amd64+arm64 build；样本 / 临时库，仅测试夹具可写
- 易用性走查（v0.5 基线）：非开发用户能看懂摘要并判断“文件去哪、改什么、哪里要确认”；错误提示给下一步；无需 GUI

## 8. 不做（本轮方案外）

R-004 复制归档 / R-005 标签写入 / DEV-006 / 设置界面 / MusicBrainz / 自动认领版次 / collection 计数口径改动
