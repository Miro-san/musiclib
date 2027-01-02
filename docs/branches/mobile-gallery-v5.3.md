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

## 2. 双馆信息架构与 9 个核心视图（V5.3.2 视觉复刻冻结）

### 2.1 视觉与物理动效基线
- **四层色彩与双缓冲交叉淡化 Silk 画布**：全模块严格作用域限定于 `.ml-mobile-root`（绝不污染 PC `/pc/*`）。背景采用 A/B 双层缓冲（`.ml-ambient-layer`），每层包含 `--shell-bg` 渐变基底与两层椭圆径向渐变 `.ml-silk-1` / `.ml-silk-2`（`blur(42px)`）；划动唱片、切换年代或切馆时通过 `opacity`（`0.65s var(--ease-out)`）在双缓冲间交叉淡化，根治 CSS 渐变无法 transition 造成的色跳。同时增强克制的丝绸呼吸/漂移幅度（`14s`/`18s`），并完整尊重 `prefers-reduced-motion`。古典馆恒定冷杉浅雾 / 翡翠黑曜石色板；流行馆「艺人 / 近期」采用中性雾底，「年代」随当前滚动分组切换 `1950s–2020s` 专属年代色板。
- **切馆转场与 CSS `linear()` 物理弹簧**：大堂 / 流行馆 / 古典馆切换时通过 `.ml-view-stage` 播放柔和淡入微缩转场（`280ms var(--ease-out)`，`opacity + translateY + scale`）；移植 `--spring-sheet` / `--spring-flip` / `--spring-tap`（不支持浏览器自动降级为 `cubic-bezier`）、封面 `--accent-glow` 染色投影、底部 Dock `12% --accent` 玻璃描边染色、金色全集 `goldBreathe` 4s 呼吸及 `prefers-reduced-motion` 全量退化。
- **冷启动随机首屏与回馆静默定位**：每次会话首次进入流行馆（Pane 0 `专辑`）或古典馆（Pane 0 `作品`）时，仅冷启动随机抽取一张馆藏作为初始落点（纯函数 `pickInitialStageIndex` 支持单测注入种子）；从馆内返回大堂再进同一馆时，通过 `useLayoutEffect` 同步直达上次停住的那一张（零 `behavior: "smooth"` 飞屏动画）；仅在快速导览跳转或点击当前已高亮的顶部 `专辑` / `作品` Tab 时，才平滑滚向目标 / 回到第 1 项。
- **无框编辑感与稀疏数据优雅降级**：主内容区摒弃圆角大卡片套壳，以大面积留白 + `1px` 细分割线（`--hairline`）分区；封面缺失时流行馆使用极简排版占位、古典馆使用同心沟纹 `.ml-vinyl-empty`；零作品空馆在 Silk 底布上居中显示无框衬线空态说明；缺省厂牌/简介/入藏日期时动态省略对应行与分割线，绝不显示 `— · —` 或大玻璃空框。
- **缩略图分级与大库性能**：主舞台大封面与详情冻结头统一使用 `?w=600`，网格/列表/搜索/导览/最近入藏统一使用 `?w=300`；Pane 0 竖向吸附画廊保持 3 槽窗口化渲染（`getWindowedIndices`）+ `loading="lazy"` + 3D 背面按需挂载，避免大库时同时解码过多高清封面。

### 2.2 9 个核心视图
1. **双馆大堂（Lobby）**：顶栏左上留白、右上仅保留透明 44pt 日/夜图标切换（无品牌大标题栏）；首屏 `.ml-home-first-fold` 聚焦无框今日策展横滑主舞台（居中 `min(100%, 326px)` 封面 + 自然排版）与 `1px` 细线双馆入口门；「最近入藏」压在首屏折叠线以下，上滑才露出无框 `118×118` 横滚轨。
2. **流行馆（Pop Gallery，4 Tab · 水平滑屏分页）**：
   - 顶栏左对齐纯文字 Tab：`专辑 / 艺人 / 年代 / 近期`（激活态 `2px` `--accent` 下划线）。
   - **专辑（沉浸竖滑舞台）**：全屏 `scroll-snap-type: y mandatory` 无框单卡，3 槽窗口化渲染 + 点击封面 3D 翻转（按需挂载背面曲目与「查看完整档案」入口）+ 镜面高光扫过；随翻页同步更新 Silk 色板。
   - **艺人**：无框双列图墙（`POP_NEUTRAL_PALETTE`），全集已齐显示金色 `◎ 全集` 呼吸标。
   - **年代**：`1950s–2020s` 多行折行锚点胶囊（避免与 4-Tab 横滑冲突）+ 时代判词框 + 无框双列图墙，通过 `IntersectionObserver`（450ms 滚动锁）同步当前年代胶囊与背景色板。
   - **近期**：按年份分组的无框双列图墙，展示入藏/翻阅时间与极简数字音源状态点。
3. **古典馆（Classical Hall，4 Tab 同构 · 水平滑屏分页）**：
   - 顶栏左对齐衬线文字 Tab：`作品 / 作曲家 / 演绎者 / 近期`。
   - **作品（沉浸竖滑舞台）**：与流行馆同构的 `scroll-snap-type: y mandatory` 无框单卡，覆盖全部有效古典作品（含仅 1 个录音的作品）；3 槽窗口化 + 点击封面 3D 翻转查看代表录音/展开入口。
   - **作曲家**：克制折行时期筛选 + 无框双列图墙（无图回落 `.ml-vinyl-empty` 同心沟纹）。
   - **演绎者**：折行角色筛选胶囊（隐藏 0 条角色）+ `1px` 细线分隔列表，展示圆形衬线头像、角色标签、录音数、**按 `release_id` 去重后的发行版数**与盒装套数。
   - **近期**：细线分隔的精选/多版本作品列表，直达作品详情。
4. **5 个详情层（统一底部居中单手胶囊，零顶部返回按钮）**：
   - 流行专辑详情、流行艺人详情、古典作品详情（主标题 + 昵称 `nickname` + 原文 `original_title` 副标题 + 手风琴录音 + 双录音矩阵「听音指引」+ 版本详情 Sheet（含继承封面、`edition_note` 与完整曲目表及当前录音区间高亮）+ B2 数字资产状态点）、古典作曲家详情（含 `bio_short` 与作品继承封面）、古典演绎者详情。
   - **视觉分层与导航宪法**：全部采用「顶部雾底冻结头 + Calm Neutral 正文阅读区」结构，**零左上角返回按钮**，统一底部居中单手悬浮胶囊（`40×40` `‹` 返回 / `40×40` `⌂` 一键回顶层 / `1px` 分隔 / 上下文跳转链接），并支持 48px 左边缘跟手右滑返回（含 `pointercancel` 取消保护）。
5. **覆盖层（Raycast Smoked Floating Glass · 四周 14px 留白悬浮玻璃）**：
   - 底部 52px 3 件套液态玻璃 Dock（`12% --accent` 描边 + 左球短按回大堂/长按弹分馆菜单 + 中搜索胶囊 + 右球在舞台态为快速导览/其余态为实体入库）。
   - 全局上滑搜索面板（180ms 防抖、中英文 + 拉丁变音符折叠 + 目录号 `Op.`/`BWV`/`K.`/`KV.`，4 分组默认上限 5 条 + 展开；混合含流行/古典的专辑分组标题统一为「专辑 / 发行」）。
   - 馆内快速导览面板（关键词/`#编号` 直达、时间轴速滑预览、年代/时代芯片、A–Z/作曲家跳转、命中上限 12 条 + 截断提示、随机抽选）。
   - 底部 `BottomSheet` 通过原生 `addEventListener("touchmove", ..., { passive: false })` 确保 iOS Safari 下拉关闭时 `preventDefault()` 生效不穿透底层滚动。

## 3. 后端 API 契约（全部向后兼容 PC 端）

### 3.1 直接复用的现役接口（零改动）
- 流行馆：`GET /api/v1/pop/today`、`GET /api/v1/pop/artists`、`GET /api/v1/pop/artists/{id}`、`GET /api/v1/pop/lyrics` + 3 个 `--gallery-state` 写接口（`POST /pop/views`、`PUT/DELETE /pop/wishlist`；后端亦保留 `POST /pop/celebrations` 供旧版使用，Mobile V5.3 不使用庆祝动画）。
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

## 7. Mobile V5.4 演进记录（流行艺人页重设计、色彩与动效修复、待编目与待抓轨）

> **状态**：在分支 `feat/mobile-artist-redesign-and-polish`（基于 `main` `4037535` Schema v9）中落地。
> **视觉参考**：`../UI DEMO/musiclib-mobile-artist-v5.4-demo.html`（严禁保留任何 AI 味/解释性引导文案，严禁堆砌药丸式筛选条）。

### 7.1 流行艺人详情页重设计
- **API DTO 对齐（Track 1 `4037535`）**：补齐 `ApiPopArtist` 的 `hero_image_url`、`bio_short`、`studio_total_source`（`"manual" | "musicbrainz" | ""`）、`badges` 与 `missing_studio_albums`（`Array<{ title, first_release_year, mbid }>`）。
- **愿望单写入协议对齐**：后端 `PUT /api/v1/pop/wishlist`（`UpsertWishlistRequest` 仅接受 `PUT`，不接受 `POST`），前端一键 `+ 想收` 透传 `external_mbid: album.mbid` 与 `release_type: "studio"`，取消时调 `DELETE /api/v1/pop/wishlist/{id}`；当 `mode !== "live"` 或 `backendMeta?.gallery_writable !== true` 时隐藏写按钮防止触发 403/503。
- **肖像 Hero 与吸顶紧凑栏**：顶部 ~318px 肖像 Hero（无 `hero_image_url` 或加载失败时降级为「封面模糊底 + 居中 124×124 实体封套」）；滚过 Hero 淡入半透明毛玻璃吸顶栏。
- **右上角微圆环进度徽标**：取消正文进度条卡片，按 `badges.studio_total` 与 `studio_complete` 呈现金色 `◎ 全集 X/X`、微圆环 `馆藏 X/Y` 或 `馆藏 X 张`；仅当存在未收录/待补齐区时点击展开并平滑滚动。
- **内容层级**：有 `bio_short` 才占位的 2 行折叠简介 → 单行轻量状态微标 → 「最新入藏」焦点卡（关联 `popAlbums` 补全入藏时间/介质/待抓轨状态） → 2 列无框「馆藏唱片」图墙（支持年份/入藏排序与按需「待抓轨」切换） → 可折叠「未收录的录音室专辑」（合并 `missing_studio_albums` 与 studio 类 `wishlist`，避免标记想收后条目消失） → `+ 手动补充` 收入 `BottomSheet`。

### 7.2 四项色彩匹配修复
1. **暗黑/高饱和极小点缀色防发绿/脏黄**：Go `internal/branches/gallery/cover.go`（`ExtractDominantRGB`）对高饱和像素占比 `< 4%` 且暗黑/灰度/纯白占比 `>= 85%` 的封面回退至中性均值；前端 `web/src/mobile/palettes.ts`（`buildAdaptivePalette`）在 HSL 空间对黄/黄绿区（`42°–150°`）做色度压制与明度约束，保持干净中性纸底。
2. **HSL 邻近色相丝绸光晕**：将 `silk2` 的机械 RGB 偏移替换为 HSL `hue + 24°` 邻近色相并降饱和度；同时在日间/夜间模式下校验并调整 `accent` 与底色的对比度 `>= 4.5:1`。
3. **详情层透明复用底层丝绸画布**：`.ml-detail-overlay` 移除不透明底色，打开详情层时下层 `.ml-shell` 淡出隐藏（`.is-behind-detail`），杜绝透字并保留丝绸连续流动。
4. **专辑详情冻结头半透明毛玻璃**：`.ml-detail-frozen-head` 改为 `color-mix(in srgb, var(--bg-base) 58%, transparent)` + `backdrop-filter: blur(28px) saturate(1.5)`，与底层丝绸交叉淡化同步。

### 7.3 四项动效修复
1. **A/B 双缓冲丝绸去闪屏**：画家算法分层——旧层保持 `opacity: 1; z-index: 1` 垫底，新层在 `z-index: 2` 从 `opacity: 0 → 1` 覆写淡入，结束后静默交换层角色。
2. **详情层 / BottomSheet / Toast 进退场过渡**：补齐 `opacity + translateY` 入场及退场完成再卸载机制（左边缘右滑返回跳过纵向退场延迟）。
3. **底部弹层弹簧去过冲**：`--spring-sheet` 统一采用临界阻尼 `cubic-bezier(0.32, 0.72, 0, 1)`，移除 `@supports` 中的过冲 `linear()` 定义。
4. **切馆保活防闪图**：`Lobby / Pop / Classical` 按需首次挂载后保活（`visibility` / `opacity` 切换），通过 `isActive` 守卫滚动处理器与 `PopHallScreen` 年代 `IntersectionObserver`。

### 7.4 古典待编目兜底区与流行馆待抓轨筛选
- **古典馆**：消费 `GET /api/v1/classical/composers` 返回的 `uncatalogued_releases`（并封装 `GET /api/v1/classical/uncatalogued`），仅在非空时于「近期」顶部（以及「作品/作曲家」空态下）展示「待编目古典唱片」与 `!has_digital` 待抓轨标记。
- **流行馆**：顶栏右侧提供轻量文字切换「待抓轨」（复用 `copyStatus.ts` `isAlbumPendingRip`），仅在存在待抓轨藏品或用户显式开启时展示，并与舞台/丝绸色板/导航器联动。
