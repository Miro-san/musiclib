# MusicLib

个人音乐收藏软件：**一个极小、稳定的收藏账本内核，外面长出各种分支功能**。

- 内核：Go 自研，SQLite 是唯一收藏账本，只管"我拥有什么、是哪个版本、谁凭什么认定"。
- 分支：归档整理、扫码录入、唱片墙、外部数据源、AI 淘碟、播放器联动……都通过内核接口接入。
- 原始音乐文件只读，绝不修改或删除；部署目标 Linux NAS（amd64 / arm64）。

## 现在能做什么

| 能力 | 状态 |
| --- | --- |
| 内核账本（建库、登记/修改音乐人与发行版本、认领/修改/撤销/检索收藏件、版次确认、统计、备份恢复） | ✅ `init` / `artist` / `release` / `collection` / `stats` / `backup` / `restore`（K-1～K-6 已合入，含 `#33` #28/#30/#31 修复与目录号冲突 `--choose-reason` 约束） |
| 归档分支：只读提案 + 体检 + 写入闭环 | ✅ `plan` / `apply`（零写入，含碟号越界拦截）、`doctor`（只读体检 `H-001`～`H-011` / `H-101`～`H-109`，Apple → MusicBrainz 降级查库）、`tidy <plan\|apply\|resume>`（`#34` 唯一写入主线，含垃圾标签清理、`--strip-privacy`、严格 WAL 恢复核验、多图保护、重名与伴随文件哈希拦截、`register_only` 补登记） |
| 数字资产与备份状态（B2） | ✅ `asset <location\|register\|backup-register\|verify\|status>`（schema v4，逐份拷贝核验、拒绝同目录/软硬链接别名、分开显示一致性/独立性/验证时间） |
| 唱片墙前端原型（B3，`web/`） | 🚧 React + TypeScript + Vite P0 原型已单独摘取并通过构建与数据测试，待在 Gemini App 完成下一轮设计审定后接入只读 API |
| 后续：B3 只读 HTTP API（#27 门禁）、多图无损改写与 NAS 实机验收 | ⏳ 见 [docs/ROADMAP.md](docs/ROADMAP.md) |

详见 [docs/ROADMAP.md](docs/ROADMAP.md)。

## 快速开始（macOS）

```bash
brew install go ffmpeg
go mod download
make check          # gofmt + vet + test
make build          # 本机二进制 -> $TMPDIR/musiclib-build/musiclib
make build-linux    # NAS 交叉编译（CGO_ENABLED=0）
make sample         # 生成合成测试专辑
```

完整说明见 [docs/DEV-MACOS.md](docs/DEV-MACOS.md)。

## 文档

| 文档 | 内容 |
| --- | --- |
| [AGENTS.md](AGENTS.md) | 开发规则（人和 AI 都要遵守） |
| [docs/ROADMAP.md](docs/ROADMAP.md) | 路线：清理 → 内核 v1 → 分支；当前状态 |
| [docs/CORE.md](docs/CORE.md) | 内核宪章：实体、不变量、接口、分支契约 |
| [docs/PRODUCT.md](docs/PRODUCT.md) | 产品目标与业务规则（计数口径、版次身份、安全写入） |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | 目录分层、依赖门禁、迁移、技术债 |
| [docs/DECISIONS.md](docs/DECISIONS.md) | 已做决定与待决问题 |
| [docs/FILE-STANDARD.md](docs/FILE-STANDARD.md) | 文件命名、体检规则（`H-xxx`）、审批哈希校验与中断恢复契约 |
| [docs/branches/archive.md](docs/branches/archive.md) | 分支 B1：数字归档整理 |
| [docs/branches/asset.md](docs/branches/asset.md) | 分支 B2：数字资产与备份状态 |
| [docs/branches/design.md](docs/branches/design.md) | 分支 B3：前端产品与工程总纲（含 Gemini App 下一轮设计审问清单） |
| [docs/DEV-MACOS.md](docs/DEV-MACOS.md) | macOS 开发环境 |

## 模块路径

`github.com/Miro-san/musiclib`（已于 T3 从占位路径更新）。
