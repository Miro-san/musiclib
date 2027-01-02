# 分支 B3：展厅与唱片墙（Gallery）

> 基于三层模型（`Work → Recording → Release`）提供流行/古典双馆展厅、只读 HTTP API、全库 FTS5 检索、PC V4.x 与 Mobile V5.3 前端基线、封面/歌词离线与在线同步及可选轻量展厅状态写入。
> 遵守 [CORE.md](../CORE.md) §5 分支契约：全部自有表带 `gallery_` 前缀；绝不修改内核表，内核表绝不引用分支表；绝不自行创建或修改 `CollectionItem`（严守 K1/K2/K9）。
> 前端权威设计基线见 [pc-gallery-v4.0.md](./pc-gallery-v4.0.md) 与 [mobile-gallery-v5.3.md](./mobile-gallery-v5.3.md)；实体入库见 [intake.md](./intake.md)。

## 1. 目标

- **双馆三层展陈与版本聚合**：把具体发行版本（`Release`）按需要聚合到作品（`Work`）与录音（`Recording`），支持流行与古典两种阅读方式；未建立 `gallery_*` 关联时仍可诚实降级展示内核记录。
- **严守撤销与计数边界**：默认列表、统计、详情、搜索与展厅接口均严格过滤已撤销藏品（`status = 'revoked'`），绝不把已撤销件混入在藏墙面（Issue `#27` 门禁）；不伪造未证实的档案、歌词或可播状态。
- **默认严格只读 + 写池隔离**：`musiclib serve` 默认只打开只读连接池；仅当显式传入 `--gallery-state` 时启用独立单连接写池写 4 类轻量展厅状态（遇锁返回 HTTP 503 `DATABASE_BUSY`），内核账本表始终保持只读。
- **离线优先的资料同步与全库检索**：`musiclib gallery sync` / `enrich-batch` 以只读方式同步封面、主色、`ffprobe` 曲目表与双路歌词/译文；`gallery_search_fts`（Schema v8）支撑跨双馆统一检索。
- **古典馆入库与重归类边界**：`tidy plan --repertoire classical`（须同时配合 `--claim` 或 `--attach-item`）在落账后自动写入 `gallery_release_profiles.repertoire = 'classical'`，使后续 `gallery sync --link-works` 标记 `skipped_classical`、不再创建流行 `album` 作品；`musiclib classical seed --apply` 默认拒绝把既有 `pop` 发行静默改类，仅当显式传入 `--confirm-reclassify` 时才在单事务内切换为 `classical`、解绑并清理旧的孤儿流行 `album` 链（保留已有封面、曲目表、歌词、收藏项与 B2 数字资产关联）并原子重建 FTS5。`ListPopArtists` 仅纳入流行艺人（隔离纯古典作曲家 `gallery_artist_profiles`）。

## 2. 分支表（迁移 `005`–`009`，schema v9）

| 表名 / 迁移 | 职责 | 边界类别 |
| --- | --- | --- |
| `005_gallery_tables.sql`（9 张核心表） | `gallery_works`、`gallery_recordings`、`gallery_release_contents`、`gallery_artist_profiles`、`gallery_activity`、`gallery_wishlist`、`gallery_release_profiles`、`gallery_covers`、`gallery_track_lyrics` | 目录与用户态仅 UPSERT；缓存与非 `manual` 歌词可重建 |
| `006_gallery_lyric_translations.sql` | `gallery_track_lyric_translations`（非中文歌词隔离译文与 `source_hash` 过期检测） | 可重建译文缓存 |
| `007_classical_gallery.sql` | 古典馆列扩展（`era`/`birth_year`/`death_year`、`original_title`/`nickname`/`composition_year_text`、`personal_note`/`recording_date_text`、`is_box_set`/`disc_count`） | 目录与用户态 |
| `008_gallery_search_fts.sql` | `edition_note`/`review_badges_json` 与 `gallery_search_fts`（FTS5 `trigram` 虚拟表） | 可重建全文检索索引 |
| `009_gallery_artist_discography.sql` | `gallery_artist_profiles` 增量列（`studio_total_source`、`musicbrainz_artist_id`、`studio_discography_json`、`discography_synced_at`），区分人工/自动总张数来源并缓存录音室全集 | 目录与可重建外部缓存（既有 v8 库经 `musiclib init --with-backup` 前向升级） |

## 2.1 HTTP 只读与增量契约（Schema v9 / V5.3）

- **流行馆**：`GET /api/v1/pop/albums`（支持可选 `?view=summary&decade=&sort=&limit=&offset=`，无参数保持全量兼容 PC）、`GET /api/v1/pop/albums/{id}`、`GET /api/v1/pop/today`、`GET /api/v1/pop/artists`、`GET /api/v1/pop/artists/{id}`（含只读 `missing_studio_albums` 数组，按首版年份升序并剔除已收与想收清单）、`GET /api/v1/pop/lyrics`（含 `translations`）。
  - **`StudioComplete` 口径**：当 `studio_total_override` 未设定（为空或 `<= 0`）且该艺人录音室想收清单与未收录音室作品均为空时，`studio_total: 0`、`studio_complete: false`（杜绝刚收 1 张盘误报 `1/1 全集已齐`）；未设 override 但想收清单非空或存在未收录音室作品时，`studio_total = studio_known + wishlist_count`、`studio_complete: false`；仅当 `studio_total_override > 0`（人工设定或 MusicBrainz 录音室全集缓存回写）时按 `studio_owned >= studio_total` 判定。
- **古典馆**：`GET /api/v1/classical/composers`（含只读 `uncatalogued_releases` 待编目列表）、`GET /api/v1/classical/composers/{id}/works`、`GET /api/v1/classical/works`（全量有效作品列表）、`GET /api/v1/classical/works/{work_id}`、`GET /api/v1/classical/performers`（含按 `release_id` 去重盒数）、`GET /api/v1/classical/performers/{key}`、`GET /api/v1/classical/uncatalogued`（查询 `repertoire = 'classical'` 且尚无 `gallery_release_contents` 关联的在藏发行，按入库时间倒序）、`GET /api/v1/classical/search-index`。
- **统一搜索**：`GET /api/v1/search?q=&limit=`（FTS5 `trigram` + 1–2 字 `LIKE` 降级 + `K./KV.` 等价 + 拉丁变音符折叠；索引同步纳入已补全的曲目标题与 Credits 到 `extra_text`）。
- **封面与艺人头图缩略图**：`GET /api/v1/gallery/covers/{id}` 与 `GET /api/v1/gallery/artists/{id}/hero` 支持可选 `?w=300` / `?w=600`：
  - 固定白名单（仅接受 `300`、`600`），非法或越界值返回 `400 INVALID_INPUT`；无 `?w=` 参数时字节流与响应头 100% 保持原样。
  - 纯 Go 标准库区域平均降采样（`CGO_ENABLED=0`，零新增依赖），原图宽度 `<= w` 时不放大直接回源；含透明通道 PNG 保留 PNG 输出，其余统一编码为 Baseline JPEG `q=85`（不白底合成）。
  - 严守默认只读边界：使用有界 32 MiB 内存 LRU 缓存（含并发限流与同 key in-flight 去重），绝不向 `--cover-dir` 或磁盘写入缩略图文件。
- **轻量写接口（`--gallery-state`）**：`POST /api/v1/pop/views`、`PUT/DELETE /api/v1/pop/wishlist`、`POST /api/v1/pop/celebrations`。

## 3. 调用的内核接口与跨分支依赖

- **内核读接口**：仅通过 `internal/app/LedgerService` 读取内核（`LoadActiveCollectionBatch`、`ListItems`、`GetItem`、`Stats`、`FindReleaseCandidates`、`GetArtist`、`SchemaVersion`），绝不直接写内核表。
- **跨分支只读依赖（B2 `asset_*`）**：
  - 通过 `AssetService` 诚实透传数字化、备份验证、一致性与独立性状态；
  - `storage.GalleryStore.LoadGallerySyncSnapshot` 在 `gallery sync` 中只读联查 `asset_digital_copies`、`asset_file_sets` 与 `asset_storage_locations`，定位已登记主目录以读取封面/曲目/歌词。

## 4. 代码位置

- `internal/branches/gallery/`：展厅纯规则与模型（无 storage / SQL 依赖）。
- `internal/storage/migrations/005_gallery_tables.sql` ～ `009_gallery_artist_discography.sql`、`internal/storage/gallery.go`、`internal/storage/gallery_batch.go`、`internal/storage/gallery_search.go`、`internal/storage/classical_batch.go`：分支表迁移、批量查询、FTS5 搜索与读写存储。
- `internal/app/gallery_service.go`、`internal/app/artist_discography.go`、`internal/app/classical_service.go`、`internal/app/search_service.go`：展厅读模型、艺人全集发现与缓存、古典馆、全库搜索与轻量写服务（读写双池隔离）。
- `internal/app/cli_gallery.go`、`internal/app/cli_gallery_sync.go`、`internal/app/cli_gallery_enrich_batch.go`：`musiclib gallery` 子命令（含 `artist-profile` 艺人档案维护与全集同步入口；B4 在 `internal/adapters/lookup` 预留 `ArtistProfileSource` 只读扩展接口，不接不稳定爬虫）。
- `internal/app/serve.go`：HTTP API 服务（含静态资源 / Go `embed` 托管与封面路由）。
- `web/`：React + TypeScript + Vite 前端（Mobile V5.3.2 双馆、PC V4.x 及既有 B3 视图）。

## 5. CLI 与服务用法

HTTP API 与前端托管（默认严格只读；加 `--gallery-state` 开启轻量展厅状态写入）：

```zsh
musiclib serve --db <ledger.db> [--addr 127.0.0.1:8080] [--static-dir <dir>] [--cover-dir <dir>] [--gallery-state]
```

展厅离线入库、在线批量补全、搜索索引与古典种子导入（不写内核表；`classical seed` 默认拒绝隐式改类，仅在显式传 `--confirm-reclassify` 时升级既有 `pop` 发行并清理旧流行 `album` 链）：

```zsh
musiclib gallery cover-register --db <db> --cover-dir <dir> (--release <id> | --work <id>) --file <path> [--json]
musiclib gallery lyrics-import --db <db> --release <id> (--dir <album-dir> | --file <path> --disc <n> --track <n>) [--json]
musiclib gallery enrich --db <db> --release <id> [--mbid <release-mbid>] [--discogs-id <id>] [--discogs-token <tok>] [--repertoire pop|classical|other] [--link-work] [--cache-dir <dir>] [--offline] [--dry-run] [--json]
musiclib gallery enrich-batch [--data-dir <dir>] [--db <db>] [--auto-match] [--with-lyrics] [--translate-lang zh-CN] [--include-classical] [--limit N] [--dry-run] [--json]
musiclib gallery sync --db <db> --cover-dir <dir> --root <root_id=abs_path> [--root <root_id2=abs_path2>...] [--release <id>] [--link-works] [--dry-run] [--json]
musiclib gallery search-reindex [--data-dir <dir>] [--db <db>] [--json]
musiclib gallery artist-profile [--data-dir <dir>] [--db <db>] --artist <id> [--studio-total <n>|--clear-studio-total] [--bio <text>] [--hero-file <path> --cover-dir <dir>] [--mbid <artist-mbid>] [--sync-discography] [--cache-dir <dir>] [--offline] [--json]
musiclib gallery status --db <db> [--json]
musiclib classical seed [--data-dir <dir>] [--db <db>] --file <path> [--apply] [--confirm-reclassify] [--json]
musiclib tidy plan --data-dir <dir> --dir <album-dir> --archive-root <lib> --repertoire classical --claim --kind digital
```

## 6. 验收标准

- **Issue `#27` 撤销过滤与归零回归**：`internal/app/serve_test.go`（含 `TestServeMetaAndStatsAndIssue27RevocationGate`、`TestServeIssue27RevokeLastActiveItemZerosCountsAndPreservesCatalog`）。
- **展厅 API、读写隔离与性能**：`internal/app/serve_gallery_test.go`、`internal/app/serve_gallery_perf_test.go`。
- **CLI 与存储**：`internal/app/cli_gallery_test.go`、`internal/app/cli_gallery_sync_test.go`、`internal/storage/gallery_test.go`。
- **前端测试与构建**：`npm --prefix web test`（16 个测试文件 / 109+ 项测试全绿）及 `npm --prefix web run build`。
