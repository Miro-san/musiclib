# MusicLib

个人音乐收藏软件：**一个极小、稳定的收藏账本内核，外面长出各种分支功能**。

- 内核：Go 自研，SQLite 是唯一收藏账本，只管"我拥有什么、是哪个版本、谁凭什么认定"。
- 分支：归档整理、扫码录入、唱片墙、外部数据源、AI 淘碟、播放器联动……都通过内核接口接入。
- 原始音乐文件只读，绝不修改或删除；部署目标 Linux NAS（amd64 / arm64）。

## 现在能做什么

| 能力 | 状态 |
| --- | --- |
| 内核账本（建库、登记/修改音乐人与发行版本、认领/修改/撤销/检索收藏件、版次确认、统计、备份恢复） | ✅ `init` / `artist` / `release` / `collection` / `stats` / `backup` / `restore`（K-1～K-5 已合入 `main`；K-6 在 `feat/core-k6`） |
| 归档分支：扫描专辑目录 → 生成提案 → 中文审阅 / 人工选版 → 审批验证（零写入） | ✅ `musiclib plan` / `apply` |
| 分支扩展：归档入库与复制、写标签、数字资产状态、唱片墙 PWA、外部源、播放 | ❌ 待 B 阶段推进 |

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
| [docs/branches/](docs/branches/) | 各分支说明（当前：[archive.md](docs/branches/archive.md) 数字归档整理） |
| [docs/DEV-MACOS.md](docs/DEV-MACOS.md) | macOS 开发环境 |

## 模块路径

`github.com/Miro-san/musiclib`（已于 T3 从占位路径更新）。
