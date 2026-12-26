# Gallery MVP 薄切片方案：只读收藏画廊（设计提案，未开工）

- 状态：**提案 / 待 Owner 确认**（Miro 2026-12-26 23:10 要求：先提交薄切片方案，不直接开工）；**docs-only，无 Go 代码改动**。
- 基线：`main` = `a58b62108a056489806e79483bddfc17354b22b7`（PR #19/#20/#21 合并；PR #22 R-003b 实现 OPEN 未合并，本提案不依赖其合并即可实施只读查询）。
- 目标：用**最小、可验收、可扩展**的切片让用户第一次在浏览器看到自己的收藏馆（列表 + 详情 + 占位封面 + 收藏计数），同时不破坏“模块化单体 + 单一收藏事实来源”的长期架构。

## 0. 四张清单（Miro 23:10 要求）

### 0.1 已实现且有证据（main 基线 + PR #22 交付，均可复核）
- 收藏事实底座：`001_initial.sql`（artists / releases / release_artists / collection_items / external_identities 等）+ 既有 R-001/R-002/R-003a 扫描/身份/提案（v1，零写入）与测试；main `a58b621` 上 `go test ./... -count=1` 7 包全绿。
- R-003b 收藏写入引擎（PR #22 OPEN，head 见交付邮件）：proposal/v2、002 迁移（表 13/索引 14/触发器 19）、`collection_items` 只 INSERT 不可变、`collection_claim_decisions` 审计 + evidence/v1 脱敏 + 一致性触发器、严格 COMMIT 未知合同、`new_pending` 同事务顺序、CLI 退出码；184 PASS/0 FAIL（5 env-gated SKIP）、race、`-count=100`、amd64/arm64 build。
- 设计/测试基线：任务卡 v0.3、002 最小 Diff（proposed-sql）、`docs/design/R-003b-TEST-PREP.md`（T-C 31/31、T-CX 28 覆盖设计）、`docs/FEATURE-STATUS.md`（功能状态与真实专辑体验检查清单）。
- 只读安全原语：`storage.OpenReadOnly`（`mode=ro&immutable=1`，拒绝 -wal/-shm、不创建/不迁移、symlink 解析 fail-closed）+ `storage.NewCatalog` 读查询；R-003a 已有零写入/字节不变测试范式。

### 0.2 仍需补齐（按依赖顺序）
1. PR #22 独立复审收口（本邮件附件：merge-base diff、db_path 绑定矩阵、无音频认领边界）→ Owner 合并后 R-003b 才进 main。
2. Gallery 只读查询服务 + 本地 HTTP API + 列表/详情/占位封面/计数 + 测试（**本提案** = 下一个 PR）。
3. 真实库副本端到端验收（需 Owner 单独授权；非本切片）。
4. 无音频认领入口（见 `docs/design/R-003B-FUTURE-NO-AUDIO-CLAIM.md`；未来切片，不在本 PR）。
5. CLI 建库/迁移/备份入口（backlog `ML-BL2`）与旧文档清理（`ML-BL1`）；可在 Gallery 前后并行，不夹带进本切片。

### 0.3 建议下一个 PR（Gallery MVP 薄切片，1 个 PR，独立可演示）
- 范围：只读查询服务 + 本地 HTTP API + 服务端渲染列表页/详情页 + 占位封面 + 收藏计数 + 测试；**零写入**。
- 不做：写入/认领/编辑 UI、上传/封面提取、登录/多用户、手机扫码、箱子/标签、任何 AI 升级 pending、真实库迁移。
- 预估改动面：`internal/storage/readmodel.go`（只读 SQL）、`internal/app/gallery*.go`（用例/DTO/分页）、`internal/adapters/httpapi/`（本机 HTTP + 模板/静态资源）、`cmd/musiclib/main.go`（`serve` 子命令接线）、对应 `_test.go`；docs 更新极小。

### 0.4 需 Owner 决策的问题
1. **监听边界**：MVP 默认仅 `127.0.0.1`（拒绝 `0.0.0.0`/局域网绑定，仅显式 `--listen 127.0.0.1:<port>`，端口默认 0 或 8787？）——建议只回环 + 默认 8787；不做登录（单机单用户）。是否同意？
2. **封面策略**：MVP 只做**确定性占位封面**（无封面文件、无 ffprobe/图片解码、无网络请求）——是否同意？未来读取本地 cover 文件（只读）另开切片。
3. **详情页范围**：MVP 显示 CollectionItem 字段 + Release/Artist 元数据 + 最新审计摘要（`release_resolution`、`decided_at`、`edition_evidence_level`，只读、不展示原始 evidence_json 全文）——是否接受？还是详情页只显示拥有事实元数据？
4. **与 PR #22 并行度**：建议 Gallery 在 PR #22 合并后从新 main 起分支（单一事实来源稳定、002 表已存在）；若希望并行，可在 PR #22 未合并前基于 `a58b621` 开发只读 001 表（但 002 审计摘要需等合并）。选哪种？
5. **中文界面**：MVP 仅简体中文界面与文案（无 i18n 框架）——是否同意？
6. **手机扫码后续**：本轮不设计；下一阶段方案再决定本机 HTTPS/局域网访问模型（当前先锁回环）。是否认可延后？

## 1. 目标与非目标

**目标（MVP 必达）**
- 在浏览器（本机）查看收藏：收藏列表（分页）、单件收藏详情、占位封面、收藏总数与 physical/digital 分类计数。
- 全程**只读**：不创建/修改/迁移数据库，不触碰真实音乐文件；`pending_confirmation` Release 只展示“待确认”徽标，界面/API 无任何升级/写入能力。
- 复用现有 Core/Storage 语义与数据模型；**UI 不直接读写数据库**，只调用应用服务/HTTP API。
- 为后续扫码/版次确认/认领/Gallery +1 闭环预留清晰扩展点，不提前实现。

**非目标（本切片明确不做）**
- 任何写入（收藏认领、编辑、删除、标签、文件复制）。
- 封面图片读取/生成、播放、搜索（可后加）、排序自定义、导出。
- 登录/账号/多用户/远程访问/TLS。
- 手机扫码、箱子/货架、标签系统、AI/pending 升级。
- 微服务、SPA 框架、前端构建链、通用插件框架（遵守模块化单体）。

## 2. 最小架构（模块化单体，依赖方向严格）

```
cmd/musiclib (serve 子命令：解析 flag、组装依赖、启动 HTTP)
   └─ internal/adapters/httpapi      // 本机 HTTP 适配器：路由/处理器/模板/安全头/监听校验
         └─ interface GalleryService // 定义在 app（或 httpapi 消费的窄接口）
              └─ internal/app       // GalleryService 用例：列表/详情/计数 DTO 与分页、错误映射
                   ├─ internal/storage/readmodel // 只读 SQL 查询（OpenReadOnly；不写、不迁移）
                   └─ internal/core    // 复用既有领域类型/不变式（不新增写规则；core 不 import net/http/storage）
```

- **单一收藏事实来源**：Gallery 不建第二份数据/缓存数据库、不复制业务规则；查询直接读 SQLite（只读连接）。计数、分页、排序全部用 SQL 做；DTO 仅做展示层整形。
- **依赖方向**：`cmd → adapters/httpapi → app → storage（只读）/core`。`internal/core` 不得 import `net/http`/`os`/`database/sql`/`storage`（沿用现有架构门禁）；`httpapi` 只依赖 `app` 的窄接口，不直接持有 `*sql.DB`。`app` 的 Gallery 服务只调用 `storage` 只读查询 API，不调用 `Open`/`Migrate`/写事务函数。
- **复用 Storage 只读原语**：数据库用 `storage.OpenReadOnly` 打开（`mode=ro&immutable=1`，拒绝存在 -wal/-shm 的库并按失败关闭给出可操作错误；不创建文件、不迁移、不 checkpoint）。启动时校验：库存在且可读、schema 版本符合预期（只读 `schema_migrations`；缺 002 时 001 数据仍可展示但“审计摘要”字段降级隐藏，不自动迁移）。**宁可拒绝启动提示先迁移，也绝不隐式迁移**（默认要求当前 schema；仅当 Owner 同意才允许 001-only 降级模式——建议默认拒绝，见决策 4 备注）。
- **服务端渲染优先**：MVP 不引 SPA/前端构建链。`httpapi` 用 `html/template` + `go:embed` 渲染列表页/详情页（同一 `app` DTO），同时提供 `/api/v1/...` JSON 给未来 PWA/手机端复用。UI 页面不内嵌 SQL，不直连 DB。
- **占位封面**：不读磁盘图片；由服务端从 `release_id`/标题生成稳定的 CSS 渐变/首字母块（同 id 同封面），零外部请求（CSP `default-src 'self'`；无 CDN/字体外链）。
- **新增/改动文件（预估）**：`internal/storage/readmodel.go` + `readmodel_test.go`；`internal/app/gallery.go`（DTO/服务/分页/错误）+ `gallery_test.go`；`internal/adapters/httpapi/{server.go,handlers.go,templates/*.html,static/*.css,security.go}` + `server_test.go`；`cmd/musiclib/main.go` 增加 `serve` 分发（usage 行更新）；`internal/architecture` 如有新边界规则补测试。**无迁移、无新依赖**（仅 Go 标准库 + 现有 SQLite 驱动）。

## 3. 接口合同（v1，只读）

统一：`Content-Type: application/json; charset=utf-8`；错误体 `{"error":{"code":"...","message":"..."}}`；只允许 `GET`/`HEAD`（其余 405 + `Allow`）；金额/时间按既有 DB 原值（UTC RFC3339 字符串）输出；ID 原样输出（稳定内部 ID，不暴露自增/内部路径）。

- `GET /api/v1/health`
  → `200 {"status":"ok","schema_version":2,"read_only":true}`
- `GET /api/v1/collection?kind=physical|digital&page=1&page_size=20`
  - 参数：`kind` 可省略=全部；非法 kind → 400 `INVALID_ARGUMENT`；`page>=1`；`page_size` 默认 20，范围 1..100，越界 → 400。
  - → `200`:
    ```json
    {
      "items": [
        {
          "collection_item_id": "ci_...",
          "kind": "physical",
          "release": {
            "id": "r_...",
            "title": "再想想",
            "release_year": 2020,
            "year_precision": "exact",
            "status": "confirmed",
            "artist_credited_names": ["宋冬野"]
          },
          "acquisition_channel": null,
          "acquired_on": null,
          "created_at": "2026-12-26T12:00:00Z",
          "cover": {"placeholder": true}
        }
      ],
      "page": {"number": 1, "size": 20, "total_items": 1, "total_pages": 1},
      "counts": {"physical": 1, "digital": 0, "total": 1}
    }
    ```
    排序：`created_at DESC, id DESC`（稳定确定性）；列表项不含 `notes`/`shelf_location` 等敏感/长文本（详情页再给）。
- `GET /api/v1/collection/{collection_item_id}`
  - 找不到 → 404 `NOT_FOUND`；id 非法（含 `/`、超长、非允许字符）→ 400/404（按路径安全规则，统一 400 `INVALID_ARGUMENT` 或 404，不泄露存在性）。
  - → `200`:
    ```json
    {
      "collection_item_id": "ci_...",
      "kind": "physical",
      "acquisition_channel": null, "acquired_on": null,
      "price_cents": null, "currency": null, "condition": null,
      "shelf_location": null, "notes": null,
      "created_at": "...", "updated_at": "...",
      "release": {
        "id": "r_...", "title": "再想想", "release_year": 2020,
        "year_precision": "exact", "status": "confirmed",
        "label": null, "catalog_number": null, "barcode": null,
        "country": null, "format": null,
        "artist_credited_names": ["宋冬野"]
      },
      "release_counts": {"physical": 1, "digital": 0},
      "audit_summary": {
        "release_resolution": "existing_confirmed",
        "edition_evidence_level": "local_evidence_consistent",
        "decided_at": "2026-12-26T12:00:00Z",
        "year_mismatch_overridden": false
      },
      "cover": {"placeholder": true}
    }
    ```
    `audit_summary` 仅取最新一条 `collection_claim_decisions` 的**摘要字段**（不含 evidence_json 全文/路径；若 002 表不存在则省略该键并保持 200——或按决策 4 默认拒绝 001-only 启动）。
- `GET /api/v1/stats`
  → `200 {"items":{"physical":1,"digital":0,"total":1},"releases":{"total":2,"pending_confirmation":1},"artists":{"total":1}}`
- 页面路由（HTML，服务端渲染，复用同一 app 服务）：
  - `GET /` → 收藏列表（卡片网格、占位封面、kind 徽标、`pending_confirmation` 显示“待确认”徽标、顶部总数与分类计数、分页链接）。
  - `GET /items/{id}` → 收藏详情（元数据、release 信息、审计摘要、返回列表链接）。
  - 静态资源仅 `GET /static/app.css`（内嵌）；无 JS 必需（可选极小内联脚本也不得访问非本机资源；MVP 建议零 JS）。

## 4. 查询模型（只读 SQL，零写入）

- 连接：`storage.OpenReadOnly(ctx, dbPath)`（只读+immutable；存在 -wal/-shm 时按失败关闭拒绝并提示“先正常关闭写入者”；不创建文件、不迁移、不修改字节）。HTTP 服务**只**持有一个只读连接池；任何代码路径无可写 handle。
- 查询（示例语义，落地时用预处理语句/参数绑定；禁止字符串拼接用户输入）：
  - 列表：`SELECT ci.id, ci.kind, ci.acquisition_channel, ci.acquired_on, ci.created_at, r.id, r.title, r.release_year, r.year_precision, r.status FROM collection_items ci JOIN releases r ON r.id = ci.release_id [WHERE ci.kind = ?] ORDER BY ci.created_at DESC, ci.id DESC LIMIT ? OFFSET ?`
  - 计数：`SELECT kind, COUNT(*) FROM collection_items GROUP BY kind`（一次查询得到 physical/digital/total）；总页数由 total/ page_size 计算。
  - 列表 artist 名称：按当页 release_id 集合批量查询 `release_artists JOIN artists ORDER BY position, artist_id`（避免 N+1；每页至多 2 条 SQL）。
  - 详情：item + release 单行查询；release 计数 `GROUP BY kind`；最新 audit 摘要 `SELECT release_resolution, edition_evidence_level, decided_at, year_mismatch_overridden FROM collection_claim_decisions WHERE collection_item_id = ? ORDER BY created_at DESC, id DESC LIMIT 1`。
  - 统计：`COUNT(*)` 各表（或 `GROUP BY status`）。
- 约束：所有查询走只读 handle；`PRAGMA query_only=1` 可在每个只读连接加固（由 `OpenReadOnly` 侧统一加或 readmodel 显式校验）；设置 `busy_timeout`（已有 DSN）；请求 context 超时（如 5s）；不缓存跨请求的可变状态（无内存写缓存；分页/排序确定性）。
- 性能目标（合成 fixture 验收，不作硬性 SLA）：10,000 items/500 releases 下列表/详情单请求 < 150ms（本机）；避免全表扫描大字段（列表不取 `notes`/`evidence_json`）。

## 5. 权限 / 本机访问边界

- **监听**：`serve --db <catalog.db> --listen 127.0.0.1:8787`；默认只允许回环地址（`127.0.0.1`/`::1`/`localhost`）。解析 `--listen` 后**拒绝非回环 IP**（`0.0.0.0`、`::`、局域网地址）并以非零退出；不提供“开放局域网”开关（后续手机阶段另行设计）。
- **HTTP 方法**：仅 `GET`/`HEAD`；其他 405 + `Allow: GET, HEAD`；请求体忽略/限制（无写路由）。
- **Host/Origin 防 DNS 重绑定**：校验 `Host` 头为 `127.0.0.1:<port>` / `localhost:<port>` / `[::1]:<port>`；缺失/不匹配 → 400（不返回内容）。拒绝带 `Origin` 的跨站请求（或要求同源）；不发送 `Access-Control-Allow-*`（无 CORS）。
- **安全头**：`Content-Security-Policy: default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'none'; frame-ancestors 'none'; base-uri 'none'`；`X-Content-Type-Options: nosniff`；`Referrer-Policy: no-referrer`；`Cache-Control: no-store`（本地数据）；无第三方资源/字体/CDN/遥测。
- **认证**：MVP 单机单用户，无登录、无 cookie、无写操作；靠回环绑定 + Host 校验 + 只读 DB 作为安全边界。**风险声明**：同一 OS 用户的其他本机进程可访问回环端口（单用户模型接受；文档明确不得在不可信多用户主机或端口转发场景暴露）。
- **错误与日志**：不向浏览器泄露绝对路径/home/堆栈；日志只打方法/路径/状态/耗时（可选启动日志打印实际监听地址与 DB 路径需脱敏？本机终端可显示路径，但 HTTP 响应绝不显示）；panic recover → 500 最小 JSON/页面。
- **路径/输入安全**：路径参数白名单校验（ID 仅允许既有 ID 字符集，长度上限）；模板自动转义；无文件下载/文件读取路由（占位封面为 CSS，不读磁盘）；不暴露 DB 文件本身。
- **启动前校验**：DB 必须存在且可读、无 -wal/-shm、schema 版本符合当前预期（当前 embedded=2）；缺失 → fail-closed 非零退出并提示（不创建、不迁移）。如果 Owner 希望 001-only 也能看，则作为显式 `--allow-older-schema`（默认关，隐藏审计摘要）；**建议 MVP 不开放该开关**。

## 6. 测试与验收

**测试（Go 标准库 + httptest，使用 t.TempDir() 合成库，绝不用真实收藏库）**
- `storage/readmodel_test.go`：空库/1 条/physical+digital 混合/分页边界/排序稳定/不存在的 id/同 release 多 items/artist 多条批量查询/计数正确；只读 opened handle 上任何写尝试失败（或代码无写路径）；读取前后 DB 文件字节不变（零写入断言）；存在 -wal 时 OpenReadOnly 拒绝。
- `app/gallery_test.go`：DTO 映射、分页参数校验、错误映射（400/404）、`pending_confirmation` 只读展示不改变状态、audit_summary 取最新一条且不包含 evidence_json 全文字段。
- `adapters/httpapi/server_test.go`（httptest）：接口合同快照（字段/类型/Content-Type）；405/400/404；Host 校验（错误 Host → 400）；非回环 listen 拒绝；安全头存在；CSP 无外链；HTML 列表页/详情页包含占位封面、计数、待确认徽标；XSS 转义（标题含 `<script>` 原样转义）；超大/畸形 id；请求超时。**零写入**：启动服务+遍历所有路由后 DB 字节与目录清单不变。
- `cmd/musiclib`：`serve -h`/usage/非法参数退出码；启动失败（无 DB、-wal 存在、坏 schema）非零退出且不创建文件。
- 门禁：gofmt 空、`go vet ./...`、`CGO_ENABLED=0 go test ./... -count=1`、`CGO_ENABLED=1 go test -race ./...`、关键 HTTP/查询测试 `-count=100`、amd64/arm64 build；无 `.db/-wal/-shm` 入库；`internal/architecture` 边界测试仍绿（core 不增 import）。

**验收标准（Acceptance）**
1. 在合成 2 条收藏（1 physical confirmed + 1 digital pending_confirmation）的目录库上：`musiclib serve --db <tmp> --listen 127.0.0.1:<port>` 启动成功；浏览器打开 `http://127.0.0.1:<port>/` 显示 2 张卡片、总数 2、physical 1/digital 1、待确认徽标仅出现在 pending 项、占位封面稳定且无外部请求。
2. 点开详情显示 item/release/artist/计数/审计摘要；`pending_confirmation` 无升级按钮/接口。
3. `GET /api/v1/collection` 等 JSON 合同与 §3 一致（字段/状态码/错误体）；非法参数 400；不存在 id 404；POST/PUT/DELETE 405。
4. 服务全程零写入：启动+浏览+所有 API 调用前后数据库字节与目录清单完全一致；不存在隐式迁移（001-only 库被拒绝并提示）。
5. 非回环 `--listen 0.0.0.0:8787` 被拒绝；错误 Host 400；CSP/安全头齐备；无外部网络依赖。
6. 全部门禁通过并保留原始日志；无新依赖（`go.mod` 不变，除无变化外）；docs 最小更新（本提案/README 可选）。
7. 不触碰真实收藏库/真实音乐文件；不写任何数据。

## 7. 扩展点（为后续留口，不提前做）

- **扫码/版次确认/认领**：未来入口（手机/PWA/CLI）复用同一 `app` + `core` + `storage` 收藏写入路径；Gallery 仅通过只读查询反映结果。pending 永不自动升级（界面/AI 都不行）。
- **Gallery +1 闭环**：扫码/手动添加 → 候选 Release（含 pending）→ 人工确认（`--choose-release`/`--approve --confirm-hash` 同语义）→ R-003b 事务写库 → 只读 Gallery 刷新。每个阶段独立授权；不把扫码逻辑塞进 Gallery 服务。
- **箱子/货架/标签**：后续通过 `collection_items` 既有可选列（shelf_location 等）或新增只读视图/扩展字段演进（版本化迁移 + 备份），Gallery 只读模型可平滑加字段/筛选；API 版本 `/api/v1` 内向后兼容地加字段。
- **封面**：未来可选只读本地封面文件或缓存（需新增权限/路径安全设计），MVP 占位封面先占位布局与缓存键。
- **PWA/手机端**：直接复用 `/api/v1` + 未来只读图片端点；本机访问边界（回环/后续局域网+TLS）另行设计。
- **无音频实体认领**：见 `docs/design/R-003B-FUTURE-NO-AUDIO-CLAIM.md`（evidence/v2 + 新入口，不改 `collection_items`/002 表）。

## 8. 风险与权衡

- **数据展示 vs 写入耦合**：只读视图不触碰写逻辑，避免 UI 绕过审批/审计/幂等；未来写操作必须走 app/storage 既有门禁（confirm-hash、事务）。
- **只读连接遇到 WAL**：`OpenReadOnly` 拒绝有 -wal/-shm 的库（fail-closed，提示正常关闭写入者）；Gallery 不自行 checkpoint/修复。单用户本地常态无伴生文件；若未来并发写+读需要，另行设计只读快照/备份读取策略（不在 MVP）。
- **schema 版本**：MVP 只读当前 schema（embedded 2）；不隐式迁移。若 PR #22 未合并前先行开发，只读模型可基于 001 表（审计摘要列为可选），但建议合并后起分支减少分支漂移。
- **性能/分页**：offset 分页在 10k 级足够；数据量更大时未来换 keyset 分页（接口兼容地加 cursor，不移除 offset）。
- **安全**：本机回环 + Host 校验 + 无写路由 + CSP；无认证的单用户边界已在文档明示；不引入第三方静态资源/遥测。

## 9. 待 Owner 确认（汇总 §0.4）

- Q1 监听：仅回环，默认端口 8787（或 0/自定义）？是否同意无登录单用户？
- Q2 占位封面：仅确定性 CSS 占位，不读图片文件？
- Q3 详情页：含最小审计摘要（不含 evidence 全文）？
- Q4 分支时机：PR #22 合并后起 Gallery 分支（建议），还是并行？
- Q5 界面语言：MVP 仅简体中文？
- Q6 手机扫码阶段延后展开（当前锁回环）？
