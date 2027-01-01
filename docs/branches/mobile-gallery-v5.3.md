# B3 分支设计：Mobile Gallery V5.3（双馆移动端唯一权威基线）

> **状态**：设计与交互规范已冻结于 **V5.3.4（2027-01-01）**，进入实仓后端契约补齐与 `web/src/mobile/` 组件化落地阶段。
> **交互原型对照**：本地沙盒 `../UI DEMO/musiclib-mobile-v4.0-demo.html`（只读视觉与交互定稿参考，不直接拷贝进生产仓）。
> **关联文档**：[CORE.md](../CORE.md)（K1–K9）、[ROADMAP.md](../ROADMAP.md)（§1.1 跨模块 Milestone 对齐）、[gallery.md](./gallery.md)（Schema v8 与展厅 API）、[intake.md](./intake.md)（实体入库契约）、[pc-gallery-v4.0.md](./pc-gallery-v4.0.md)（PC 端基线，彼此隔离、互不阻塞）。

## 1. 架构隔离与实仓落地位置

- **前端独立模块**：在 `web/src/mobile/` 下按 React 18 + TypeScript + Vite 组件化新建，挂在独立路由 `/m/*`（保留 `/pc/*` 零改动，验收通过后再替换旧 `/pop` 入口）。
- **四层前端架构（面向 1,000–3,000 张唱片）**：
  1. **馆藏数据层（API Client & Normalizer）**：对接真实 `/api/v1/*`，实体按 `work_id` / `artist_id` / `release_id` 归一化，禁止把原始接口数组直接透传进渲染层。
  2. **查询与索引层**：搜索直接走后端 FTS5 `GET /api/v1/search`（150–250ms 防抖 + 分组截断），流行馆年代/分页按需走查询参数。
  3. **窗口化渲染层**：沉浸式单卡舞台只挂载 `current - 1 / current / current + 1` 三张窗口节点；艺人/年代/近期网格采用按需/虚拟渲染与 `loading="lazy"` 封面懒加载；离开视图及时释放非活跃节点。
  4. **统一导航与交互层（`NavigationController`）**：单一 `navStack` 同步 `history.pushState/popstate`（单调 `navId` + `Pop-to-Existing` 防环去重），统一管理各视图滚动位置与真机手势（`touch-action`、`pointercancel` 清理、边缘右滑返回仲裁）。

## 2. 双馆信息架构与 9 个核心视图（V5.3.4 冻结）

1. **双馆大堂（Lobby）**：首屏紧凑布局（390×844 无空洞、不被底栏半截）；提供「流行馆」「古典馆」双馆入口、今日精选/最近入藏摘要与全局搜索唤起。
2. **流行馆（Pop Gallery，4 Tab）**：
   - **专辑（沉浸舞台）**：3 张窗口化渲染、正反面翻转看曲目与版本、每张专辑独立日/夜色板（绝不污染大堂 `todayIdx`）。
   - **艺人**：按需渲染卡片网格 + 中性色板（`POP_NEUTRAL_PALETTE`），支持殿堂徽章与愿望单。
   - **年代**：`1950s–2020s` 分组，顶部年代胶囊通过 `IntersectionObserver` 与列表滚动双向同步（点击带 450ms 滚动锁）。
   - **近期**：按年份/入藏时间分组展开。
3. **古典馆（Classical Hall，3 Tab）**：
   - **作品（默认首屏）**：覆盖全部有效古典作品（含仅 1 个录音的作品），按体裁/年代浏览，卡片支持全幅左右滑页（`touch-action: pan-x pan-y`）。
   - **作曲家**：按乐派（巴洛克/古典/浪漫/现代等）与生卒年排序。
   - **演奏家**：按指挥/独奏/乐团聚合，展示录音数、作品数与**按 `release_id` 去重后的唱片/合集盒数**。
4. **5 个详情层（统一底部浮动 Dock）**：
   - 专辑详情、艺人详情、古典作品详情（主标题 + 原文 `original_title` 副标题 + 版本切换 + B2 四态数字资产诚实展示）、作曲家详情、演奏家详情。
   - **导航宪法**：5 个详情层全部使用统一底部浮动 Dock（`‹` 返回 / `⌂` 回根 / 上下文跳转链接），**禁止出现任何左上角孤立返回按钮**。
5. **覆盖层（Raycast Smoked Floating Glass）**：
   - 全局上滑搜索面板（中英文 + 拉丁变音符折叠 + 导演/目录号 `Op.`/`BWV`/`K.`/`KV.` 检索，每组默认上限 5 条 + 查看更多）。
   - 馆内快速导航面板（命中结果上限 12 条 + 截断提示）。
   - 底部 Sheet 下拉关闭具备明确手势仲裁，防止与内部滚动冲突。

## 3. 后端 API 契约（全部向后兼容 PC 端）

### 3.1 直接复用的现役接口（零改动）
- 流行馆：`GET /api/v1/pop/today`、`GET /api/v1/pop/artists`、`GET /api/v1/pop/artists/{id}`、`GET /api/v1/pop/lyrics` + 4 个 `--gallery-state` 写接口（`POST /pop/views`、`PUT/DELETE /pop/wishlist`、`POST /pop/celebrations`）。
- 古典馆：`GET /api/v1/classical/composers`、`GET /api/v1/classical/composers/{id}/works`、`GET /api/v1/classical/works/{work_id}`。
- 媒体与统计：`GET /api/v1/meta`、`GET /api/v1/stats`、`GET /api/v1/gallery/covers/{id}`、`GET /api/v1/gallery/artists/{id}/hero`。
- 实体入库（`--enable-intake`）：`POST /api/v1/intake/preview`、`POST /api/v1/intake/commit`、`GET /api/v1/intake/search`。

### 3.2 本轮新增的 4 项纯增量后端契约（M1 优先落地）

1. **P0-1：`GET /api/v1/classical/works`**（古典馆首屏「作品」直出）
   - 可选查询参数：`?era=<baroque|classical|...>&form=<string>&composer_id=<id>&limit=<n>&offset=<n>`。
   - 返回全部有效古典作品（不限于录音数 ≥ 2），每条含 `work_id`、`composer_artist_id`、`composer_display_name`、`title`、`original_title`、`nickname`、`catalogue_system`、`catalogue_number`、`work_form`、`key_signature`、`composition_year_text`、`era`、`recording_count`、`has_live`、`has_excerpt_only`、`cover_url`（作品封面或首个有效发行封面兜底）、`representative_recording`（代表录音摘要：年代/主演奏家/厂牌）以及分页 `total`。
2. **P0-2：`GET /api/v1/classical/performers` 与 `GET /api/v1/classical/performers/{key}`**（古典馆「演奏家」页与详情）
   - `key` 规则：已绑定 Core 艺人用 `artist_id`，未绑定演奏家用规范化稳定 key（`name:<urlencoded-lower>`），列表 DTO 直接下发 `performer_key` 供前端原样回传。
   - 列表返回每位的 `performer_key`、`artist_id`、`name`、`roles`、`recording_count`、`work_count`、**`release_count`（按 `release_id` 严格去重，合集多作品不重复计数）**、`box_set_count`（去重后的合集盒数）、`hero_image_url`。
   - 详情返回该演奏家的完整档案及按作品/录音分组的参演录音列表（含 `work_id`、`work_title`、`composer_display_name`、`catalogue_system`/`catalogue_number`、`recording_year_start`、`recording_venue`、`is_live`、关联发行版列表与 `cover_url`）。
3. **P1-1：统一搜索拉丁变音符折叠（`GET /api/v1/search`）**
   - 在 `internal/branches/gallery/search.go` 与 `internal/storage/gallery_search.go` 增加 Unicode NFD 变音符剥离（如 `Dvořák` → `dvorak`、`Bartók` → `bartok`、`Saint-Saëns` → `saintsaens`），同时保留原字符索引，零 Schema 变更。
4. **P1-2：`GET /api/v1/pop/albums` 可选分页/摘要 + `GET /api/v1/pop/albums/{id}`**（千张级扩展，100% 向后兼容 PC）
   - **无参数调用 `GET /api/v1/pop/albums` 行为完全不变**（保证 PC 端零破坏）。
   - 新增可选参数：`?view=summary`（省略 `tracks`、`credits`、`liner_notes` 减轻列表载荷）、`?decade=1970s`、`?sort=year|recent|title`、`?limit=<n>&offset=<n>`（响应保留 `albums` 与 `total`，不破坏字段结构）。
   - 新增 `GET /api/v1/pop/albums/{id}` 返回单张专辑完整详情（含完整 `tracks`/`credits`/`liner_notes`）。

## 4. 入库与 CrateScout 的 Milestone 边界（防预期错位）

- **M1（本轮 Mobile V5.3）**：
  - 底部/详情里的「入库 / 补齐」直接对接已就绪的 `/api/v1/intake/search` + `/preview` + `/commit`（条码/目录号/艺人标题搜索入库 + 导入 CrateScout 导出的 `intake_item/v1` NDJSON）；当服务端未开启 `--enable-intake`（`meta.intake_enabled === false`）时明确提示只读模式，绝不静默假成功。
  - 「CrateScout」入口在 M1 明确标注为独立伴侣工具外链/占位说明，**不触碰封箱的 `CrateScout` 仓库**。
- **M3（CrateScout 解封联调）**：再在 CrateScout 侧打通「店内 AI 拍照识别 → 推送至局域网 MusicLib `/api/v1/intake/preview`」。

## 5. 永久墓碑清单（严禁在 `web/src/mobile/` 中复活）

- 擦灰交互 / 漂浮微尘粒子（`PopDustVeil` / `dustCleared`）
- 陀螺仪玻璃高光（`DeviceOrientationEvent`）
- 按一天时段全局染偏专辑/古典色板
- Arc 扇形菜单、文本型验证徽章
- 详情层左上角孤立返回按钮
- 从流行馆修改大堂 `todayIdx`
- 任何未接入真实后端却伪装“已入库”的假 Toast 流程

## 6. 验收标准

- 后端：`make check`（`gofmt` / `go vet` / `go test ./...`）全绿；覆盖 `classical/works`、`classical/performers`（含合集去重计数）、搜索变音符折叠、`pop/albums` 摘要/分页与无参数向后兼容回归测试。
- 前端：`npm --prefix web test` 与 `npm --prefix web run build` 全绿；PC `/pc/*` 零回归；1,000 张合成数据下冷启动、滑动、搜索、历史栈返回位置恢复均无卡顿与错位。
