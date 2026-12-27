# Gallery MVP 薄切片方案：只读收藏画廊（v0.2，已按 00:58 裁决同步）

- 状态：**路线已裁决，实现交付待复审**（Miro 2026-12-27 00:58《架构裁决与 Gallery 开工指令》）；本文件为设计同步（docs-only）。
- 基线：`main` = `a58b621`；PR #22（R-003b 写入引擎，OPEN，新 head `cd83be4`）、PR #24（Gallery API，OPEN，`d1f5528`）、PR #25（Gallery Web，OPEN，`4374a32`）。
- 相对 v0.1 的变更：放弃一次性 Go `html/template` SSR；改为 **Go 只读 API + 最小 React/TypeScript/Vite（`web/`）+ Go 同源托管静态构建产物**；API 与 Web 拆成两个独立 OPEN PR；PR #22 保持 OPEN 并追加「唯一写库者」最小修复；v0.5 架构增补 A–E 已接受（另行 docs-only PR）。

## 0. 四张清单

### 0.1 已实现且有证据（main 基线 + 已提交 PR 分支）

- 收藏事实底座：`001_initial.sql` + R-001/R-002/R-003a 只读扫描/身份/提案；main `go test ./... -count=1` 全绿。
- R-003b 收藏写入引擎（PR #22，head `cd83be4`）：proposal/v2、002 迁移（append-only 审计表 + 一致性触发器）、幂等事务、严格 COMMIT 未知合同、canonical `db_path` 绑定；**本轮追加**：`storage.ApplyCollectionClaim(ctx, dbPath, req)` 单写命令（storage 内部开/关可写连接与事务，可写 `*sql.DB` 不出 storage）、`ErrEngineOpen` 保持原 CLI 输出/退出码/哈希/事务语义、`internal/architecture` 新增可写句柄负向门禁（imports + 调用路径 + 函数签名 + 只读白名单）。
- 只读安全原语：`storage.OpenReadOnly`（`mode=ro&immutable=1`、拒绝 -wal/-shm、不创建/不迁移、symlink fail-closed）。
- Gallery API（PR #24，head `d1f5528`）：`storage.OpenReadModel/ReadModel`、`app.GalleryService` DTO、`internal/adapters/httpapi`（`GET/HEAD /api/v1/*`、回环监听、Host/Origin 校验、CSP、安全头、静态 SPA 托管 + 路径安全）、`musiclib serve` 子命令；零写入；无新 Go 依赖。
- Gallery Web（PR #25，head `4374a32`）：`web/` 最小 React 19 + TS + Vite；收藏墙/详情/实体-数字筛选/pending 徽标/占位封面/空-加载-错误状态；客户端 History 路由；同源 `/api/v1`；13 项 vitest、typecheck、build 通过；锁文件与许可证清单已提交。

### 0.2 仍需补齐（按依赖顺序）

1. PR #22 独立复审（新 head `cd83be4` 的增量 Diff 与证据）→ Owner 合并；PR #24/#25 复审 → 合并（顺序不限；API 与 Web 均基于 main `a58b621`，Web 运行时需 API 分支已合并或本地集成验证）。
2. 真实库副本端到端验收（需 Owner 单独授权；不在本轮）。
3. 无音频认领入口（`docs/design/R-003B-FUTURE-NO-AUDIO-CLAIM.md`）。
4. 列表分页控件、真实封面、PWA/手机访问/并发读写读取策略等后续切片（另行设计）。
5. CLI 建库/迁移/备份入口（`ML-BL2`）与旧文档清理（`ML-BL1`）。

### 0.3 交付拆分（按 00:58 裁决：分别交付并保持 OPEN，不自动合并）

- **PR #22（更新 head）**：唯一写库者最小修复 + 架构负向测试；不合并。
- **PR #24 Gallery API**：`internal/storage/readmodel.go`、`internal/app/gallery.go`、`internal/adapters/httpapi/{server.go,serve.go}`、`cmd/musiclib/main.go`、对应测试；基于 main 的 001 仅只读（`audit_summary` 在 002 表存在时自动出现，缺失时省略）。
- **PR #25 Gallery Web**：`web/` 工程（源码/测试/配置/锁文件/README/THIRD_PARTY_NOTICES.md）。
- **docs**：本文件同步（PR #23 分支）；v0.5 架构增补 A–E（独立 docs-only PR）。

## 1. 目标与非目标

**目标（MVP 必达）**

- 本机浏览器查看收藏：收藏墙（卡片、占位封面、计数）、详情、实体/数字筛选、`pending_confirmation` → 「待确认」徽标（仅展示）。
- 全程**只读**：不创建/修改/迁移数据库，不触碰真实音乐文件；API/界面无任何升级/写入能力。
- 单一收藏事实来源：Go Core/App/Storage 负责全部计数、状态与校验；前端不复制规则、不直连 SQLite。
- 为后续扫码/版次确认/认领/Gallery +1 闭环预留清晰扩展点，不提前实现。

**非目标（本切片明确不做）**

- 任何写入（认领、编辑、删除、标签、文件复制）。
- 真实封面读取/生成、播放、搜索、排序自定义、导出。
- 登录/账号/多用户/远程访问/TLS/局域网/手机访问。
- 手机扫码、箱子/标签系统、AI/pending 升级。
- Next.js、Node BFF、微服务、第二数据库、完整 shadcn/TanStack 套餐、通用插件框架。

## 2. 最小架构（模块化单体，依赖方向严格）

```
cmd/musiclib (serve 子命令：解析 flag、组装依赖、启动 HTTP)
   └─ internal/adapters/httpapi      // 本机 HTTP 适配器：路由/安全头/Host 校验/静态托管
         ├─ 窄接口 Gallery           // 仅 Health/ListCollection/GetItem/Stats（由 *app.GalleryService 实现）
         └─ internal/app             // GalleryService：DTO、分页/参数校验、错误映射
              └─ internal/storage/readmodel // ReadModel（OpenReadOnly；SELECT-only）
web/（独立构建产物 dist/）            // React + TS + Vite SPA：仅展示/交互/同源 /api/v1
```

- **依赖方向**：`cmd → adapters/httpapi → app → storage（只读）/core`；`core` 不 import `net/http`/`os`/`database/sql`/`storage`（沿用架构门禁）；`httpapi` 只持窄接口，不持 DB 句柄；`app` 不调用 `Open`/`Migrate`/写事务函数。
- **单一写库者（Ledger Engine）**：只有 `internal/storage` 可 import `database/sql`/持有可写句柄；写入口是任务型命令（如 `storage.ApplyCollectionClaim(ctx, dbPath, req)`），App 只递库定位与已审批命令。`internal/architecture/TestNoWritableHandleOutsideStorage` 自动检查 import、调用路径、函数签名与 dot import（只读白名单：`OpenReadOnly`、`NewCatalog`）。
- **只读打开**：`storage.OpenReadModel` 内部调用 `OpenReadOnly`（`mode=ro&immutable=1`，拒绝 -wal/-shm，不创建/不迁移/不 checkpoint）；启动校验 `schema_version == ExpectedSchemaVersion()`（内嵌迁移最高版本），不匹配 fail-closed 退出 5，**绝不隐式迁移**。
- **两段式交付**：Go API（PR #24）与 Web（PR #25）独立审查；生产由同一 Go 进程 `serve --db <目录库> --web-dir web/dist` 同源托管；Node 仅构建期使用，无 Node 运行时、无 BFF。
- **占位封面**：不读磁盘图片、无网络请求；前端由 `release.id + title` 确定性生成 CSS 渐变 + 首字符（同 id 同封面）。
- **无新 Go 依赖**；`web/` 运行时依赖仅 `react`+`react-dom`，构建/测试依赖精确锁定于 `web/package-lock.json`。

## 3. 接口合同（v1，只读；实施见 PR #24）

统一：JSON `Content-Type: application/json; charset=utf-8`；错误体 `{"error":{"code":"...","message":"..."}}`；仅 `GET`/`HEAD`（其余 405 + `Allow: GET, HEAD`）；ID 原样输出；时间按 DB 原值（UTC RFC3339）。

- `GET /api/v1/health` → `{"status":"ok","schema_version":<n>,"read_only":true}`
- `GET /api/v1/collection?kind=physical|digital&page=1&page_size=20`
  - `kind` 省略=全部，非法 → 400 `INVALID_ARGUMENT`；`page>=1`；`page_size` 默认 20、范围 1..100，越界/非整数 → 400。
  - 200 响应：`items[{collection_item_id,kind,release{id,title,release_year,year_precision,status,artist_credited_names},acquisition_channel,acquired_on,created_at,cover{placeholder:true}}]`、`page{number,size,total_items,total_pages}`、`counts{physical,digital,total}`；排序 `created_at DESC, id DESC`；列表项不含 `notes`/`shelf_location`/`price_cents`/`evidence_json`。
- `GET /api/v1/collection/{collection_item_id}`
  - id 非法（空、含 `/`、非 `[A-Za-z0-9][A-Za-z0-9_-]{0,63}`）→ 400 `INVALID_ARGUMENT`；不存在 → 404 `NOT_FOUND`；多余路径段 → 404 `NOT_FOUND`。
  - 200：item 全字段（`price_cents/currency/condition/shelf_location/notes/created_at/updated_at`）+ `release{…,label,catalog_number,barcode,country,format,artist_credited_names}` + `release_counts{physical,digital}` + `audit_summary`（最新一条摘要：`release_resolution/edition_evidence_level/decided_at/year_mismatch_overridden`，**不含 evidence_json**；`collection_claim_decisions` 表不存在时省略该键并保持 200）+ `cover{placeholder:true}`。
- `GET /api/v1/stats` → `{"items":{"physical":…,"digital":…,"total":…},"releases":{"total":…,"pending_confirmation":…},"artists":{"total":…}}`
- 其他 `/api/*` → 404 `NOT_FOUND`；非 API 路径：`--web-dir` 存在时静态文件 + `index.html` SPA 回退（缺扩展名的未知路径回退，缺失资源 404），未设置时 `/` 返回提示文本、其余 404。
- 前端路由：`/` 收藏墙，`/items/{id}` 详情。

## 4. 查询模型（只读 SQL，零写入）

- 连接：`OpenReadOnly`（immutable=1；存在 -wal/-shm 时拒绝并提示先正常关闭写入者）；HTTP 服务只持只读 handle；所有查询参数绑定，禁止拼接用户输入。
- 列表：`collection_items JOIN releases` + `WHERE kind=?`（可选）+ `ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`；总数 `COUNT(*)`；当页 release 艺术家批量查询（避免 N+1）；无跨请求可变缓存。
- 详情：item+release 单行；`release_counts` GROUP BY kind；最新 audit 摘要（若表存在）；`stats` 聚合计数。
- 请求 context 超时 5s；`ReadModel` 的 immutable/WAL 拒绝属性是**当前只读契约的实现**，不固化为永久业务合同——未来并发读写另设计（见 §8）。

## 5. 权限 / 本机访问边界（实现见 PR #24）

- **监听**：默认 `127.0.0.1:8787`；仅回环（`127.0.0.1`/`::1`/`localhost`），非回环 `--listen` 退出 2；无“开放局域网”开关。
- **HTTP 方法**：仅 `GET`/`HEAD`；其余 405 + `Allow: GET, HEAD`；无写路由、无 CORS。
- **Host/Origin**：`Host` 必须为回环主机字面量 + 精确端口，否则 400 `INVALID_HOST`；跨站 `Origin` → 400 `INVALID_ORIGIN`（仅接受同源 `http://<Host>`，因为模块脚本以 CORS 模式加载会携带同源 Origin；不发送任何 CORS 头）。
- **安全头**：`Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'`（SPA 需同源 `connect-src 'self'`；`index.html` 无内联脚本；无第三方资源/字体/CDN/遥测）；`nosniff`、`no-referrer`、`no-store`、`X-Frame-Options: DENY`。
- **认证**：单机单用户无登录；风险声明不变（同机同用户进程可访问回环端口；不得在不可信多用户主机/端口转发场景暴露）。
- **错误与日志**：HTTP 错误体不泄露路径/堆栈；日志只打方法/路径/状态/耗时；panic recover → 500 最小 JSON；启动终端日志可显示监听地址与 DB 路径。
- **静态路径安全**：`path.Clean` + 目录前缀校验，`..`/编码穿越不泄漏 webDir 外文件；仅常规文件。
- **启动校验**：DB 存在可读、无 -wal/-shm、schema 版本 == 期望；否则非零退出且不创建/不迁移。

## 6. 测试与验收

**已执行（合成库 `t.TempDir()`，绝不用真实库）**

- Go：`gofmt -l` 空、`go vet ./...`、`go test ./... -count=1` 全绿（PR #24 新增 httpapi 9 个测试函数/readmodel 5 项/app 5 项，覆盖合同、校验、405、Host/Origin、安全头、静态路径安全、全路由零写入、CLI 错误、schema 不匹配 fail-closed、loopback 集成与优雅关闭）、`-race`、关键测试 `-count=100`、linux amd64/arm64 build；PR #22 追加架构门禁自测（import/别名/调用路径/dot import/签名/解析错误/缺目录）。
- Web：`npm run typecheck`、`npm test`（3 文件 13 项：卡片/计数/pending 徽标/占位封面/筛选查询/空/错误+重试/详情字段与摘要/返回/404/封面确定性/API 客户端）、`npm run build`（dist 产物）、`npm audit --omit=dev` 0 漏洞。
- 零写入：PR #24 测试遍历全部页面/API/写方法后 DB 字节与目录清单不变。

**验收标准（合成库 1 physical confirmed + 1 digital pending）**

1. `musiclib serve --db <tmp> --listen 127.0.0.1:<port> --web-dir web/dist` 启动；浏览器 `/` 显示 2 张卡片、计数 实体1/数字1/共2、仅 pending 项带「待确认」、占位封面稳定且无外部请求。
2. 点开详情显示发行/收藏信息、同一版本计数；`audit_summary` 在 002 存在时显示、缺失时隐藏；无升级按钮/接口。
3. JSON 合同与 §3 一致；非法参数 400、不存在 404、写方法 405、错误 Host/Origin 400、安全头齐备。
4. 启动+浏览+全部 API 调用前后 DB 字节与文件清单不变；001-only 库被拒绝（不发散隐式迁移）。
5. 全部门禁通过、原始日志保留、实际浏览器截图/短录屏、Diff/HEAD/已知限制随交付邮件提供（不把“测试设计覆盖”写成“已执行通过”）。

## 7. 扩展点（为后续留口，不提前做）

- **扫码/版次确认/认领**：复用同一 `app`+`core`+`storage` 写路径；Gallery 只读反映结果；pending 永不自动升级。
- **Gallery +1**：扫码/手动添加 → 候选 → 人工确认（`--approve --confirm-hash` 同语义）→ R-003b 事务 → Gallery 刷新；各阶段独立授权。
- **箱子/标签**：后续版本化迁移 + 只读模型/API 向后兼容加字段；本轮 Schema 无 Tag/Box 表，不夹带。
- **封面/分页/PWA**：真实封面另设计（路径安全/只读图片端点）；分页控件/keyset 分页后续；`/api/v1` 向前兼容演进；手机/局域网/TLS 另行设计。
- **无音频认领**：见 `docs/design/R-003B-FUTURE-NO-AUDIO-CLAIM.md`。

## 8. 风险与权衡

- **数据展示 vs 写入耦合**：只读模型不触碰写逻辑；所有写入仍走 App→Ledger Engine 门禁（确认哈希、事务、审计）。
- **只读连接遇到 WAL**：当前单用户本地常态（正常关闭后无伴生文件）由 `OpenReadOnly` fail-closed；**未来并发读写**需要另设计读取策略（备份/快照/WAL 允许读），`ReadModel` 不将该拒绝策略写死为永久业务合同。
- **schema 版本**：PR #24 基于 main（001）合入前 `audit_summary` 省略；合并 PR #22 后自动恢复，无需改契约。
- **前端技术可替换**：选 React/TS/Vite 是可逆决定；不可逆的是 `/api/v1` 契约与「业务规则不出 Go」。前端不复制核心/重复收藏/审批规则。
- **安全**：回环 + Host/Origin + 只读 + CSP；无认证单用户边界已明示。

## 9. 裁决记录（原 §0.4 六问已由 00:58 裁决关闭）

- Q1 监听：仅回环，默认 8787，无登录单用户 ✓
- Q2 占位封面：确定性 CSS 占位 ✓
- Q3 详情页：含最新审计摘要（无 evidence 全文）；002 不存在时省略 ✓
- Q4 分支时机：API/Web 独立基于 main 开发，不等 PR #22 合并（PR #22 仍 OPEN 待复审）；`audit_summary` 按 002 表存在与否自动降级 ✓
- Q5 界面语言：简体中文 ✓
- Q6 手机扫码：延后，当前锁回环 ✓
- 新增裁决：前端路线 = 最小 React+TS+Vite（放弃 Go SSR）；v0.5 增补 A–E 接受；PR #22 追加「可写句柄不出 Storage」最小修复与架构负向测试；每个交付独立 OPEN、不自动合并 ✓
