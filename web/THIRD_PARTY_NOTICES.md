# Third-Party Notices — MusicLib Gallery Web

本文件由 `node scripts/licenses.mjs` 生成 / 校验；依赖变更时须同步更新。
完整许可证原文位于各包 `node_modules/<pkg>/LICENSE*`，锁定版本见 `package-lock.json`。

## 直接依赖

| 包 | 版本 | 许可证 | 范围 |
| --- | --- | --- | --- |
| react | 19.3.1 | MIT | 运行时 |
| react-dom | 19.3.1 | MIT | 运行时 |
| @testing-library/react | 16.3.3 | MIT | 构建/测试期 |
| @types/react | 19.3.4 | MIT | 构建/测试期 |
| @types/react-dom | 19.3.0 | MIT | 构建/测试期 |
| @vitejs/plugin-react | 6.4.0 | MIT | 构建/测试期 |
| jsdom | 31.3.0 | MIT | 构建/测试期 |
| typescript | 7.1.2 | Apache-2.0 | 构建/测试期 |
| vite | 8.4.6 | MIT | 构建/测试期 |
| vitest | 5.1.2 | MIT | 构建/测试期 |

运行时依赖只有 `react` 与 `react-dom`（均为 MIT），其余仅用于构建/测试，不进入生产 `dist/`。

## 锁文件汇总（135 个包）

- MIT: 90
- Apache-2.0: 26
- MPL-2.0: 12
- BSD-3-Clause: 2
- BSD-2-Clause: 2
- ISC: 2
- BlueOak-1.0.0: 1

## 安全维护责任

- 依赖变更必须走 PR 审查，并同步更新 `package-lock.json` 与本文件。
- 升级依赖前运行 `npm audit`，记录结果；有高危漏洞须在合并前处理或说明原因。
- 不引入运行时后端依赖（无 Node BFF）、不引入外部 CDN/字体/图片资源、不预装未来功能的完整库。
