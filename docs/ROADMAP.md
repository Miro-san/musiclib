# MusicLib 路线图

> 路线：**先把内核做成可用的收藏账本，再让分支一个个长出来。**（Owner 2026-12-27 确认）
> 内核定义见 [CORE.md](CORE.md)；已做决定见 [DECISIONS.md](DECISIONS.md)。

```mermaid
flowchart LR
  T["T 清理<br/>归档逻辑迁出 core"] --> K["K 内核 v1<br/>能登记、查询、统计收藏"]
  K --> B1["B1 数字归档整理"]
  K --> B2["B2 数字资产与备份状态"]
  K --> B3["B3 录入与唱片墙"]
  K --> B4["B4 外部候选源"]
  B1 --> B5["B5 旧数字曲库"]
  B4 --> B6["B6 AI 淘碟"]
  K --> B7["B7 播放器适配"]
```

## 1. 当前状态（2026-12-28）

| 能力 | 状态 |
| --- | --- |
| SQLite 账本 schema（v4：18 表 / 23 显式索引 / 25 触发器）、迁移、备份/恢复、幂等事务 | ✅ K-1～K-6 + B2 迁移 `004_asset_tables.sql`（`LatestSchemaVersion = 4`）已实现，待评审合入 |
| **内核 v1（K-1～K-6）：登记、查询、修改、撤销、版次确认、统计收藏** | ✅ 已实现（含端到端验收测试） |
| 只读体检与查库：`doctor` + `internal/hygiene`（`H-001`～`H-108`）+ `rawmeta` + `ffmpeg` + Apple/iTunes 只读 `lookup` | ✅ 已实现（支持已归档多碟 / `Booklet/` / `tidy-manifest.json` 复检） |
| **B1 数字归档整理**：旧 `plan`/`apply`（只读零写入）+ 新 `tidy <plan\|apply\|resume>` 写入闭环（暂存清洗、五道 Verify 硬门槛、原子不覆盖落位、双阶段 WAL、`album_fingerprint`） | ✅ 已实现（合成 FLAC / ALAC M4A 端到端通过），待评审 |
| **B2 数字资产与备份状态**：`asset_*` 5 表、R-01 状态推导（未扫描 ≠ 未抓轨、单份 FLAC ≠ 已备份）、`asset <location\|register\|backup-register\|verify\|status>` | ✅ 已实现，待评审 |
| 架构门禁：core / branches / adapters / hygiene / 零中文五组防线 | ✅ `internal/architecture` 测试 |
| B3 唱片墙 / Web PWA、B4 Discogs/MusicBrainz、B5 拆轨、B6 AI 淘碟、B7 播放 | ⏳ 待推进（B3 设计稿由 Owner 同步中） |

开发环境：macOS（Apple Silicon）直接开发，见 [DEV-MACOS.md](DEV-MACOS.md)。

## 2. T — 清理（内核 v1 之前，小步完成）

| # | 内容 | 完成标准 |
| --- | --- | --- |
| T1 | 把 `internal/core/proposal.go` 中的归档逻辑（命名模板、路径净化、拟写标签、提案组装）与中文文案迁到 `internal/branches/archive`；core 只保留纯身份匹配规则 | ✅ 已合入（`1fcb580`） |
| T2 | 架构门禁扩展：core 禁止 import `internal/branches`/`internal/app` 与中文文案；branches 禁止直接 import `storage`/SQLite；adapters 禁止反向 import `branches`/`storage`/`app`/SQLite；并清理 T1 审查 P3-1～P3-5 | ✅ 已合入（`e961ce9`） |
| T3 | Go module path 从 `example.com/musiclib` 改为 `github.com/Miro-san/musiclib`（同时处理 T2 审查 P3-6～P3-10） | ✅ 已合入（`6d55434`） |

## 3. K — 内核 v1：能用的收藏账本

| # | 内容 | 状态 |
| --- | --- | --- |
| K-1 | `internal/core` 内核领域类型、UUID v4 与不变量规则 K1–K8（纯函数 + 测试） | ✅ 已完成（`0bdf43c`） |
| K-2 | 收藏入库/版次确认审计表（迁移 `002_ledger_decisions.sql`，与分支无关） | ✅ 已完成（`679ab6d`） |
| K-3 | 内核写命令（`internal/app/ledger_service.go` + `internal/storage/ledger.go`） | ✅ 已完成（`496ec1c`） |
| K-4 | CLI：`init`、`artist`、`release`、`collection`、`stats`、`version --json` | ✅ 已完成（`6deafec`） |
| K-5 | CLI：`backup` / `restore` + 20 条记录端到端验收测试 | ✅ 已完成（`3a87d0a`） |
| K-6 | 内核维护与检索增强（B3 / 唱片墙开工前完成）：修改 Release 元数据、修改音乐人规范名、撤销/移除收藏件（追加式审计，不物理删除）、按音乐人或标题检索收藏件、以及 P3-20（`backup` 支持备份旧版本账本） | ✅ 已完成（分支 `feat/core-k6`，待审计合入） |

**验收**：只用 CLI，从空目录建库，手工登记 20 张唱片（含同版两张、实体+另购数字、pending 版次），重启后查询与统计全部正确；统计口径每条有测试数据与预期值。

## 4. B — 分支（内核 v1 完成后按需选择）

| 分支 | 内容 | 来自原规划 |
| --- | --- | --- |
| **B1 数字归档整理** | ✅ 只读 `plan`/`apply`、`doctor` 体检及 `tidy <plan\|apply\|resume>` 写入闭环（暂存清洗、五道 Verify、原子不覆盖落位、双阶段 WAL、可选 `--claim`/`--attach-item` 入账登记）已实现待评审。详见 [branches/archive.md](branches/archive.md) 与 [FILE-STANDARD.md](FILE-STANDARD.md) | R-001～R-006、Slice 4 |
| **B2 数字资产与备份状态** | ✅ `asset_*` 5 表（schema v4）、R-01 状态推导及 `musiclib asset` CLI 已实现待评审。详见 [branches/asset.md](branches/asset.md) | Slice 3 |
| **B3 录入与唱片墙** | 手机 PWA、扫码/条码录入、唱片墙、箱子与标签 | Slice 2 |
| **B4 外部候选源** | MusicBrainz / Discogs，只提供候选与证据 | Slice 6 前置 |
| **B5 旧数字曲库** | APE+CUE、音频校验、标签修正、补正清单 | Slice 5 |
| **B6 AI 淘碟** | 条码/目录号 → 单张图片 → 整箱识别 | Slice 6–7 |
| **B7 播放器适配** | Navidrome / Roon、功放链路 | 后续 |

每个分支开工前写一份 `docs/branches/<name>.md`（目标、分支表、调用的内核接口、验收），遵守 [CORE.md](CORE.md) §5 分支契约。

## 5. 工作方式

- 一个任务一个 Git 分支 / PR，小步提交；不 `git push`，除非 Owner 要求。
- 每次改动：`make check`（gofmt / vet / test），涉及构建的跑 `make build-linux`。
- 任务说明写在 PR 描述里；只有改变规则或边界时才更新 `docs/`（并记入 [DECISIONS.md](DECISIONS.md)）。不再为每个任务单独保存任务卡和验收报告文件。
