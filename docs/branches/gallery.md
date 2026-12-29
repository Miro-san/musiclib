# 分支 B3：展厅与唱片墙（Gallery）

> 基于三层模型（`Work → Recording → Release`）提供流行/古典展厅、只读 HTTP API、移动端 Pop Gallery V3.0、封面/歌词离线缓存及可选的轻量展厅状态写入。
> 遵守 [CORE.md](../CORE.md) §5 分支契约：全部自有表带 `gallery_` 前缀；绝不修改内核表，内核表绝不引用分支表；绝不自行创建或修改 `CollectionItem`（严守 K1/K2/K9）。

## 1. 目标

- **三层展陈与版本聚合**：把具体发行版本（`Release`）按需要聚合到作品（`Work`）与录音（`Recording`），支持流行与古典两种阅读方式；未建立 `gallery_*` 关联时仍可诚实降级展示内核记录。
- **严守撤销与计数边界**：默认列表、统计、详情与展厅接口均严格过滤已撤销藏品（`status = 'revoked'`），绝不把已撤销件混入在藏墙面（Issue `#27` 门禁）；不伪造未证实的档案、歌词或可播状态。
- **默认严格只读 + 写池隔离**：`musiclib serve` 默认只打开只读连接池；仅当显式传入 `--gallery-state` 时启用独立单连接写池写 4 类轻量展厅状态（遇锁返回 HTTP 503 `DATABASE_BUSY`），内核账本表始终保持只读。
- **离线优先的资料同步**：`musiclib gallery sync` 以只读方式扫描已登记的主文件集提取封面、主色、`ffprobe` 曲目表与双路歌词（`manual > local_file > embedded_tag > lrclib`），严禁写入内核表或原始音频文件。

## 2. 分支表（迁移 `005_gallery_tables.sql`，schema v5）

| 表名 | 职责 | 边界类别 |
| --- | --- | --- |
| `gallery_works` | 作品/专辑抽象（`kind = album \| composition`、首发年/日、类型、黑胶可用性、古典目录号） | 目录与用户态（仅 UPSERT，备份保留，禁止清空） |
| `gallery_recordings` | 具体录音（演职 JSON、录音起止年、场所、声道、现场/节选标记） | 目录与用户态（仅 UPSERT，备份保留） |
| `gallery_release_contents` | 内核 `releases` 与 `gallery_recordings` 的顺序映射（含碟/轨起止范围） | 目录与用户态（仅 UPSERT，备份保留） |
| `gallery_artist_profiles` | 艺人展厅资料（录音室总数覆写、头图相对路径、简介、殿堂庆祝时间戳） | 目录与用户态（仅 UPSERT，备份保留） |
| `gallery_activity` | 展厅浏览活动（最近浏览时间、浏览次数） | 目录与用户态（仅 UPSERT，备份保留） |
| `gallery_wishlist` | 展厅心愿单（独立于内核收藏，绝不计入拥有数量） | 目录与用户态（仅 UPSERT，备份保留） |
| `gallery_release_profiles` | 版本展陈档案（`repertoire`、曲目表 JSON、演职 JSON、导赏、来源） | 外部编辑/演职缓存字段可重建 |
| `gallery_covers` | 封面缓存登记（关联 `work_id` 或 `release_id`、相对路径、MIME、尺寸、`dominant_rgb`、`sha256`） | 可清理/可重建缓存 |
| `gallery_track_lyrics` | 单曲歌词缓存（`local_file` / `embedded_tag` / `lrclib` / `manual`） | 仅 `source <> 'manual'` 可重建；`manual` 人工歌词必须保留 |

## 3. 调用的内核接口与跨分支依赖

- **内核读接口**：仅通过 `internal/app/LedgerService` 读取内核（`LoadActiveCollectionBatch`、`ListItems`、`GetItem`、`Stats`、`FindReleaseCandidates`、`GetArtist`、`SchemaVersion`），绝不直接写内核表。
- **跨分支只读依赖（B2 `asset_*`）**：
  - 通过 `AssetService` 诚实透传数字化、备份验证、一致性与独立性状态；
  - `storage.GalleryStore.LoadGallerySyncSnapshot` 在 `gallery sync` 中只读联查 `asset_digital_copies`、`asset_file_sets` 与 `asset_storage_locations`，定位已登记主目录以读取封面/曲目/歌词。

## 4. 代码位置

- `internal/branches/gallery/`：展厅纯规则与模型（无 storage / SQL 依赖）。
- `internal/storage/migrations/005_gallery_tables.sql`、`internal/storage/gallery.go`、`internal/storage/gallery_batch.go`：分支表迁移、批量查询与读写存储。
- `internal/app/gallery_service.go`：展厅读模型与轻量写服务（读写双池隔离）。
- `internal/app/cli_gallery.go`、`internal/app/cli_gallery_sync.go`：`musiclib gallery` 子命令。
- `internal/app/serve.go`：HTTP API 服务（含静态资源 / Go `embed` 托管与封面路由）。
- `web/`：React + TypeScript + Vite 前端（Mobile Pop Gallery V3.0 及既有 B3 视图）。

## 5. CLI 与服务用法

```bash
# HTTP API 与前端托管（默认严格只读；加 --gallery-state 开启轻量展厅状态写入）
musiclib serve --db <ledger.db> [--addr 127.0.0.1:8080] [--static-dir <dir>] [--cover-dir <dir>] [--gallery-state]

# 展厅离线入库与批量同步（不写内核表）
musiclib gallery cover-register --db <db> --cover-dir <dir> (--release <id> | --work <id>) --file <path> [--json]
musiclib gallery lyrics-import --db <db> --release <id> (--dir <album-dir> | --file <path> --disc <n> --track <n>) [--json]
musiclib gallery enrich --db <db> --release <id> [--mbid <release-mbid>] [--discogs-id <id>] [--discogs-token <tok>] [--repertoire pop|classical|other] [--link-work] [--cache-dir <dir>] [--offline] [--dry-run] [--json]
musiclib gallery sync --db <db> --cover-dir <dir> --root <root_id=abs_path> [--root <root_id2=abs_path2>...] [--release <id>] [--link-works] [--dry-run] [--json]
musiclib gallery status --db <db> [--json]
```

## 6. 验收标准

- **Issue `#27` 撤销过滤与归零回归**：`internal/app/serve_test.go`（含 `TestServeMetaAndStatsAndIssue27RevocationGate`、`TestServeIssue27RevokeLastActiveItemZerosCountsAndPreservesCatalog`）。
- **展厅 API、读写隔离与性能**：`internal/app/serve_gallery_test.go`、`internal/app/serve_gallery_perf_test.go`。
- **CLI 与存储**：`internal/app/cli_gallery_test.go`、`internal/app/cli_gallery_sync_test.go`、`internal/storage/gallery_test.go`。
- **前端测试与构建**：`npm --prefix web test`（28 项测试，含 `collection.test.mjs` 与 `popGalleryAdapter.test.mjs`）及 `npm --prefix web run build`。
