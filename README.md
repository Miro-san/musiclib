# MusicLib

个人音乐收藏软件：**一个极小、稳定的收藏账本内核，外面长出各种分支功能**。

- 内核：Go 自研，SQLite 是唯一收藏账本，只管"我拥有什么、是哪个版本、谁凭什么认定"。
- 分支：归档整理、扫码录入、唱片墙、外部数据源、AI 淘碟、播放器联动……都通过内核接口接入。
- 原始音乐文件只读，绝不修改或删除；部署目标 Linux NAS（amd64 / arm64）。

## 现在能做什么

| 能力 | 状态 |
| --- | --- |
| 内核账本（建库、登记/修改音乐人与发行版本、认领/修改/撤销/检索收藏件、版次确认、统计、备份恢复） | ✅ `init` / `artist` / `release` / `collection` / `stats` / `backup` / `restore`（schema v5；K-1～K-6 已合入，含 `#33` #28/#30/#31 修复、目录号冲突 `--choose-reason` 约束与 stage-then-publish 恢复校验） |
| 归档分支：只读提案 + 体检 + 写入闭环（B1） | ✅ `plan` / `apply`（零写入，含碟号越界拦截）、`doctor`（只读体检 `H-001`～`H-011` / `H-101`～`H-109`，Apple → MusicBrainz 降级查库）、`tidy <plan\|apply\|resume>`（`#34` 唯一写入主线 + `#38` 多图主图定点替换与 `H-010` 流式无损 FLAC 清洗、垃圾标签清理、`--strip-privacy`、严格 WAL 恢复核验、重名与伴随文件哈希拦截、`register_only` 补登记） |
| 数字资产与备份状态（B2） | ✅ `asset <location\|register\|backup-register\|verify\|status>`（`asset_*` 5 表，逐份拷贝核验、拒绝同目录/软硬链接别名、分开显示一致性/独立性/验证时间；`#40` 合入列表态 SQL 批量聚合下推） |
| Mobile Pop Gallery V3.0、`serve` API 与离线入库/同步 CLI（B3） | ✅ 已合入 `#40` + `#41`：`musiclib serve`（默认只读、`#27` 撤销过滤门禁、`--gallery-state` 读写双池隔离、HTTP 503 `DATABASE_BUSY` 映射）、移动端 V3.0 实时联调与歌词浮层、`musiclib gallery <cover-register\|lyrics-import\|enrich\|status\|sync>`（离线封面/主色、`ffprobe` 曲目表、双路歌词优先级、可选 `--link-works`） |
| 外部候选源（B4，只读） | ✅ 已合入 `#37` + `#39`：MusicBrainz 实体图谱与 Discogs 版次/证据（含 `MasterID`、限流与离线缓存），严守零写入边界 |
| 只读收藏快照导出（`catalog_snapshot/v1`） | ✅ 已合入 `#39`：`musiclib export-catalog`（K2 计数口径、静止库只读、排他原子发布与隐私脱敏） |
| 后续优先级：`musiclib gallery enrich-batch`、PC 展厅整合、Linux NAS 与真机实机验收 | ⏳ 见 [docs/ROADMAP.md](docs/ROADMAP.md) |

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
| [docs/branches/gallery.md](docs/branches/gallery.md) | 分支 B3：展厅与唱片墙（`gallery_*` 表、`serve` API、`gallery` CLI） |
| [docs/branches/design.md](docs/branches/design.md) | 分支 B3：前端产品与工程总纲（PC 案头/书脊/展卡参考基线） |
| [docs/branches/b4-external-sources.md](docs/branches/b4-external-sources.md) | 分支 B4：只读外部候选源（MusicBrainz / Discogs） |
| [docs/catalog-snapshot-v1.md](docs/catalog-snapshot-v1.md) | 只读收藏快照导出格式 `catalog_snapshot/v1` |
| [docs/DEV-MACOS.md](docs/DEV-MACOS.md) | macOS 开发环境 |

## 模块路径

`github.com/Miro-san/musiclib`（已于 T3 从占位路径更新）。

## 许可证

本项目采用 [MIT License](LICENSE)。
