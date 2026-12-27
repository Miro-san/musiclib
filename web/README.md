# MusicLib Gallery Web（只读前端）

最小 React + TypeScript + Vite 单页应用：移动优先的收藏墙（分页“加载更多”，首屏 20 件）、详情页、实体/数字筛选、pending 徽标、占位封面、空/加载/错误状态。

- **只读**：没有写库、改标签、删除或审批入口；只调用 Go API 的 `GET /api/v1/*`。
- **不复制业务规则**：计数、状态、校验全部由 Go 返回；前端只展示、只做交互。
- **Node 只在构建期使用**：生产由 Go 同源托管 `dist/`（`musiclib serve --web-dir web/dist`），无 Node 运行时、无 BFF、无外部资源请求。

## 命令

```sh
cd web
npm ci            # 按 package-lock.json 安装
npm run dev       # 本地开发（127.0.0.1:5173，/api 代理到 127.0.0.1:8787）
npm run typecheck # tsc --noEmit
npm test          # vitest run（组件/交互/API 客户端/封面确定性）
npm run build     # 类型检查 + vite build → dist/
```

本地联调（两个终端）：

```sh
# 1) Go 只读 API（合成库或真实库只读打开；不会写入）
go run ./cmd/musiclib serve --db /path/to/catalog.db --web-dir web/dist
# 2) 浏览器打开 http://127.0.0.1:8787
```

## 路由

- `/` → 收藏墙（`GET /api/v1/collection?page=<n>&page_size=20[&kind=physical|digital]`；首屏加载第 1 页，按钮“加载更多”按页追加，切换筛选重置到第 1 页）
- `/items/{collection_item_id}` → 详情（`GET /api/v1/collection/{id}`）
- 其余路径由 Go 静态托管回退 `index.html`；API 路径不会回退

## 依赖与许可证（直接依赖，精确版本已锁定于 package-lock.json）

| 包 | 版本 | 许可证 | 用途 |
| --- | --- | --- | --- |
| react | 19.3.1 | MIT | 视图 |
| react-dom | 19.3.1 | MIT | DOM 渲染 |
| vite | 8.4.6 | MIT | 构建（仅构建期） |
| @vitejs/plugin-react | 6.4.0 | MIT | Vite React 插件（仅构建期） |
| typescript | 7.1.2 | Apache-2.0 | 类型检查（仅构建期） |
| @types/react | 19.3.4 | MIT | 类型（仅构建期） |
| @types/react-dom | 19.3.0 | MIT | 类型（仅构建期） |
| vitest | 5.1.2 | MIT | 测试（仅构建期） |
| jsdom | 31.3.0 | MIT | 测试 DOM 环境（仅构建期） |
| @testing-library/react | 16.3.3 | MIT | 组件测试（仅构建期） |

- 锁文件共 135 个包：MIT 90、Apache-2.0 26、MPL-2.0 12、BSD-3-Clause 2、BSD-2-Clause 2、ISC 2、BlueOak-1.0.0 1（`node scripts/licenses.mjs` 可复算，完整清单见 `THIRD_PARTY_NOTICES.md`）。
- **安全维护责任**：依赖变更必须经 PR 审查并同步更新 `package-lock.json`、`THIRD_PARTY_NOTICES.md`；升级前运行 `npm audit` 并记录结果；不引入运行时后端依赖、不预装 Box/Tag/扫码等未来功能的库。
- 运行时依赖仅 `react` + `react-dom`（MIT），其余均为构建/测试期依赖，不进入生产 `dist/`。

## 已知限制

- 分页为按钮式“加载更多”（每次追加一页 20 件，非无限滚动）；已加载项跨页去重，下一页失败时保留已显示卡片并可重试。
- 封面是确定性渐变占位图（无图片文件/无网络请求）；真实封面在后续切片设计前不实现。
- 暂无 PWA、离线、播放器、写操作（编辑/标签/箱子/扫码均未授权）。
- 移动端尚未在真机/局域网验证（局域网与手机访问仍未授权，仅本机回环）。
