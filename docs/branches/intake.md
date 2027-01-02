# Intake 分支（实体唱片入库）

面向实体唱片（CD / 黑胶 / SACD / 磁带等）的受控写入分支，字段契约直接对齐 CrateScout `ndjson.ts`（`intake_item/v1`），并在提交后自动完成展厅联动，使新入库唱片即时在 Mobile / PC 展厅可见。

## 边界与不变量

- **复用 Gallery Schema v9（零 Core 变更）**：复用 `001`–`003` Core 表与 `005`–`009` Gallery 分支表，不修改内核表或内核包；实体入库提交成功后自动刷新 `008` 的 FTS5 全库搜索索引，并投递异步 Post-Intake Enrichment Hook。
- **纯分支逻辑**：`internal/branches/intake` 只含纯规则，不 import `database/sql`、`internal/storage`、`internal/app`、`net/http` 或 `os`。
- **Core 写入唯一入口**：所有账本写入严格经由 `LedgerService`（`CreateArtist`、`CreateRelease`、`ConfirmRelease`、`AddItem`、`RecordEvidence`、`LinkExternalIdentity`）。
- **展厅联动尽最大努力**：`gallery_*` 绑定、封面缓存与可选 B4 `enrich` 失败仅写入 `warnings`，不阻断或回滚已提交的 Core 事实。
- **Post-Intake 异步补全 Hook（不阻塞响应）**：`POST /api/v1/intake/commit`（非重放的新提交）与 `musiclib intake import --apply` 落账后投递进程内有界、按 `release_id` 去重的后台 worker 队列（`serve` 模式共享唯一 `MaxOpenConns(1)` 写池并随 server context 优雅退出；CLI `--apply` 退出前 drain 完成）：
  1. 复用 B4 补全该 release 的曲目表、时长与 Credits（优先级：Discogs ID → MBID → 保守自动匹配，绝不自动写入 Core `external_identities`）；
  2. 对流行艺人触发 B4 `GetArtistStudioDiscography` 全集目录发现与缓存（7 天内已同步则跳过；仅在 `studio_total_override` 为空或来源为 `musicbrainz` 时回写总张数，绝不覆盖人工或既有未知来源的显式设定值）；
  3. 仅当发生数据变更时重建 FTS5 搜索索引（含新补全曲目标题与 Credits）；
  4. `--offline` 或外网失败时静默降级并记录结构化 JSONL 日志（`logs/server.log`），绝不影响已落账事实。
- **读写开关解耦**：`musiclib serve --gallery-state` 仍保持 Core 账本只读；实体入库接口由独立的 `--enable-intake` 控制（默认关闭，关闭时全部 `/api/v1/intake/*` 返回 HTTP `403 FORBIDDEN`）。

## 输入契约：`intake_item/v1`

支持单条 JSON 对象、JSON 数组、`{"items":[...]}` 信封与 NDJSON：

- **发行身份与来源**：`artist`（必填）、`title`（必填）、`release_year`、`label`、`catalog_no`、`barcode`、`country`、`format`、`release_type`（`studio`/`live`/`compilation`/`ep`/`single`/`soundtrack`）、`is_classical`、`discogs_release_id`、`discogs_master_id`、`mbid`、`raw_evidence_provider` + `raw_evidence_json`（支持字符串或内联 JSON 对象）。
- **个人收藏属性**（全部可选，写 `collection_items`）：`acquired_on`、`acquisition_channel`、`price_cents`、`currency`、`condition`、`shelf_location`、`notes`。
- **封面候选**：`itunes_artwork_url`、`discogs_cover_url`、`cover_data_base64`（支持 `data:image/...;base64,` 前缀或裸 base64）。
- **冲突决策与幂等**：`idempotency_key`（`Commit` 必填）、`resolution`（`link_same_work` | `attach_existing_release` | `add_copy` | `new_work`）、`target_release_id`、`target_work_id`、`enrich`（bool）。

> `discogs_master_id` 仅写入审计 `evidence_json`，不会作为 `external_identities(provider='discogs')` 挂载，避免与 `discogs_release_id` 语义冲突。

## 预检与数字版对接规则

1. **版次确认状态（K3）**：无外部 ID（如 `Lamp - 恋人へ` 纯手工最小入库）以 `pending_confirmation` 创建；含 `discogs_release_id` 或 `mbid` 时，先经 `CreateRelease` 创建再经 `ConfirmRelease`（附带外部 ID 证据）晋升为 `confirmed`。
2. **音乐人匹配（K5）**：仅精确命中唯一 `Artist` 时 `reuse_exact`，否则 `create_new`（绝不自动合并同名不同人）。
3. **重复版次（`duplicate_edition`）**：命中同 `discogs_release_id`、`mbid` 或归一化 `barcode` 时阻断（`needs_decision`），仅在显式传 `resolution=add_copy` 后放行；当目标发行仅有数字版（0 份在库实体）时自动避免触发 `ErrNoExistingCopyForAdditional`。
4. **同作品对接（`existing_work_match`）**：库里已有同艺人同专辑（如已有数字版）时默认推荐 `link_same_work`（新建独立实体 `Release` + `CollectionItem(kind='physical')` 并挂入同一 `gallery_works`，同时补挂未关联的同作品数字版），也支持 `attach_existing_release` 或 `new_work`。
5. **幂等重放**：`Commit` 在预检阻断前先核验衍生幂等键 `intake:<key>:item` 与 `intake_request_hash`，相同请求重放返回 `replayed: true` 且零重复写入；同键不同内容返回 `IDEMPOTENCY_CONFLICT`。

## 封面优先级与安全抓取

按画质优先顺序逐级回退，任一候选失败仅记录 `warnings`：

1. `itunes_artwork_url`：先将尺寸后缀升级为 `1200x1200bb.jpg`（`.png` 保持 `.png`，不降级已 ≥1200 的图片），失败再试原 URL；
2. Cover Art Archive：`https://coverartarchive.org/release/<mbid>/front-1200`；
3. `discogs_cover_url`；
4. `cover_data_base64`（本地实拍兜底）；
5. 均不可用则留空（前端走占位图）。

网络抓取适配器 `internal/adapters/lookup/cover_fetch.go` 严格执行 SSRF 护栏：仅 `https://`（默认/443 端口）、白名单域名（`*.mzstatic.com`、`coverartarchive.org`、`archive.org`、`*.archive.org`、`i.discogs.com`）、逐跳校验重定向域名、拦截私有/回环/链路本地/CGNAT IP、单次 15s 超时与 20 MiB 硬上限；`--offline` 时跳过外网直接回退 `cover_data_base64`。字节解码、JPEG/PNG 校验与主色提取在应用层复用 `gallery.AnalyzeCoverImage`。

## HTTP API 与极薄 CLI

- **HTTP**（`musiclib serve --enable-intake`，可选 `--discogs-token`、`--cache-dir`、`--offline`、`--cors-origin <origins>`、`--queue-url <url>`、`--queue-token <tok>`；队列参数也回退读 `MUSICLIB_INTAKE_QUEUE_URL` / `MUSICLIB_INTAKE_QUEUE_TOKEN`）：
  - `GET /api/v1/meta` 透出只读布尔字段 `intake_queue_configured`
  - `POST /api/v1/intake/preview`：只读预检（请求体上限 15 MiB；当条目携带已提交过的 `idempotency_key` 且载荷一致时返回 `replayed: true`，同键不同载荷返回 `IDEMPOTENCY_CONFLICT`）
  - `POST /api/v1/intake/commit`：提交入库（单条阻断返回 `409`，批量返回逐项状态）
  - `GET /api/v1/intake/search`：手工兜底搜索（`barcode` | `catno`+`label` | `artist`+`title`）
  - `POST /api/v1/intake/pull-preview`：拉取云端待入库队列并运行批量只读预检（零 DB 写入、零云端 `ack`；关闭 `--enable-intake` 返回 `403 FORBIDDEN`，未配置队列返回 `400 QUEUE_NOT_CONFIGURED`）
  - `POST /api/v1/intake/pull-commit`：拉取云端待入库队列并幂等提交，仅对 `committed` / `replayed` 条目调用云端 `ack`，阻断项不出队；`ack` 失败时返回 `ack_warning` 且不回滚已提交账本
  - `--cors-origin <origins>`：默认关闭（空）；接受逗号分隔的精确 `http://` 或 `https://` Origin 白名单（无路径、无查询参数、严禁 `*` 通配符，非法值直接返回退出码 `2`）。仅对 `/api/v1/intake/*` 生效：命中白名单的响应附加 `Access-Control-Allow-Origin`、`Vary: Origin`、`Access-Control-Allow-Methods: GET, POST, OPTIONS`、`Access-Control-Allow-Headers: Content-Type`；`--enable-intake` 开启时对命中白名单的 `OPTIONS` 预检返回 `204 No Content`，关闭时仍返回 `403`；未命中白名单的跨源请求与非 intake 路由依旧严格拒绝。
- **移动馆 `/m` 入库体验**：右下角非导航态入口图标改为「云端同步 / 收碟入库」，入库弹窗提供「云端同步」「条码检索」「JSON 导入」三 Tab（`intake_queue_configured` 为真时默认进入「云端同步」）；「JSON 导入」保留本地 `.ndjson` / `.json` 文件直选填充（含 iOS Safari 无 `accept` 限制兜底按钮）与先预览后提交。
- **CLI**（默认只读预检，加 `--apply` 才落库）：

```bash
musiclib intake import --db <db> --file <items.json> [--cover-dir <dir>] [--apply] [--enrich] [--offline] [--discogs-token <tok>] [--cache-dir <dir>] [--json]
musiclib intake pull [--data-dir <dir>] [--db <db>] [--cover-dir <dir>] [--queue-url <url>] [--queue-token <tok>] [--apply] [--enrich] [--offline] [--discogs-token <tok>] [--cache-dir <dir>] [--json]
```

> 云端队列客户端适配器位于 `internal/adapters/intakequeue`（仅使用 Go 标准库 `net/http`，15s 超时、15 MiB 响应上限、默认强制 HTTPS 并拒绝跨域名重定向与 HTTPS→HTTP 降级）。`--apply` 时退出前 drain `PostIntakeWorker`，仅对 `committed`/`replayed` 条目调用 `ack`。
