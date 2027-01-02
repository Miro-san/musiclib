// Node 22.6+   node --experimental-strip-types --test test/errorBoundary.test.mjs
import assert from "node:assert/strict";
import test from "node:test";
import { renderToStaticMarkup } from "react-dom/server";
import {
  buildDiagnosticPayload,
  copyDiagnosticText,
  createErrorDiagnosticCardElement,
  formatDiagnosticText,
  normalizeError,
  shouldAutoResetBoundary,
  summarizeComponentStack,
} from "../src/components/errorBoundaryCore.ts";

test("normalizeError handles Error instances, strings, and unknown values", () => {
  assert.deepEqual(normalizeError(new TypeError("boom")), {
    name: "TypeError",
    message: "boom",
  });
  assert.deepEqual(normalizeError("plain failure"), {
    name: "Error",
    message: "plain failure",
  });
  assert.deepEqual(normalizeError(null), {
    name: "Error",
    message: "发生未知渲染错误",
  });
});

test("summarizeComponentStack trims blanks and truncates beyond limit", () => {
  const raw = `
    at AlbumCard (AlbumCard.tsx:12:5)
    at RecordWallView (RecordWallView.tsx:44:7)

    at PcGalleryApp (PcGalleryApp.tsx:1100:9)
    at ErrorBoundary (ErrorBoundary.tsx:50:5)
    at App (App.tsx:120:7)
    at Router (Router.tsx:10:3)
    at StrictMode
  `;
  const frames = summarizeComponentStack(raw, 4);
  assert.equal(frames.length, 5);
  assert.equal(frames[0], "at AlbumCard (AlbumCard.tsx:12:5)");
  assert.equal(frames[4], "… 其余 3 层已省略");
  assert.deepEqual(summarizeComponentStack("", 4), []);
});

test("buildDiagnosticPayload and formatDiagnosticText include required Chinese diagnostics", () => {
  const payload = buildDiagnosticPayload({
    error: new RangeError("bad index"),
    componentStack: "\n  at DetailLayer (DetailLayer.tsx:88:3)\n  at MobileGalleryApp\n",
    scope: "overlay",
    scopeLabel: "移动馆详情层",
    route: "/m?tab=pop",
    appVersion: "dev-test",
    now: new Date("2027-01-02T07:00:00.000Z"),
  });
  assert.equal(payload.scope, "overlay");
  assert.equal(payload.scopeLabel, "移动馆详情层");
  assert.equal(payload.route, "/m?tab=pop");
  assert.equal(payload.appVersion, "dev-test");
  assert.equal(payload.occurredAt, "2027-01-02T07:00:00.000Z");

  const text = formatDiagnosticText(payload);
  assert.match(text, /MusicLib 前端错误诊断/);
  assert.match(text, /路由: \/m\?tab=pop/);
  assert.match(text, /错误: RangeError: bad index/);
  assert.match(text, /版本: dev-test/);
  assert.match(text, /时间: 2027-01-02T07:00:00.000Z/);
  assert.match(text, /at DetailLayer/);
});

test("shouldAutoResetBoundary reacts only when defined resetKey changes", () => {
  assert.equal(shouldAutoResetBoundary(undefined, "/pc"), false);
  assert.equal(shouldAutoResetBoundary("/pc", undefined), false);
  assert.equal(shouldAutoResetBoundary("/pc", "/pc"), false);
  assert.equal(shouldAutoResetBoundary("/pc", "/m"), true);
  assert.equal(shouldAutoResetBoundary("pop", "classical"), true);
});

test("copyDiagnosticText prefers Clipboard API and falls back to execCommand", async () => {
  let written = "";
  const okClipboard = await copyDiagnosticText("diag-1", {
    clipboard: {
      async writeText(text) {
        written = text;
      },
    },
    document: null,
  });
  assert.equal(okClipboard, true);
  assert.equal(written, "diag-1");

  let removed = false;
  let appended = false;
  const okFallback = await copyDiagnosticText("diag-2", {
    clipboard: {
      async writeText() {
        throw new Error("denied");
      },
    },
    document: {
      createElement() {
        return {
          value: "",
          style: {},
          setAttribute() {},
          focus() {},
          select() {},
        };
      },
      body: {
        appendChild() {
          appended = true;
        },
        removeChild() {
          removed = true;
        },
      },
      execCommand(cmd) {
        return cmd === "copy";
      },
    },
  });
  assert.equal(okFallback, true);
  assert.equal(appended, true);
  assert.equal(removed, true);

  const failed = await copyDiagnosticText("diag-3", {
    clipboard: null,
    document: null,
  });
  assert.equal(failed, false);
});

test("createErrorDiagnosticCardElement renders concise Chinese diagnostic card and actions", () => {
  const payload = buildDiagnosticPayload({
    error: new Error("explode"),
    componentStack: "at PopHallScreen\nat MobileGalleryApp",
    scope: "section",
    scopeLabel: "唱片馆主舞台",
    route: "/pc",
    appVersion: "v0.9",
    now: new Date("2027-01-02T07:05:00.000Z"),
  });
  const html = renderToStaticMarkup(
    createErrorDiagnosticCardElement({
      payload,
      copied: false,
      homeLabel: "返回首页",
      onRetry: () => {},
    })
  );
  assert.match(html, /role="alert"/);
  assert.match(html, /唱片馆主舞台/);
  assert.match(html, /Error: explode/);
  assert.match(html, /\/pc/);
  assert.match(html, /v0\.9/);
  assert.match(html, /2027-01-02T07:05:00\.000Z/);
  assert.match(html, /at PopHallScreen/);
  assert.match(html, /一键复制错误详情/);
  assert.match(html, /重试当前区域/);
  assert.match(html, /返回首页/);
  assert.match(html, /刷新页面/);

  const copiedHtml = renderToStaticMarkup(
    createErrorDiagnosticCardElement({
      payload: { ...payload, scope: "global", scopeLabel: "应用全局" },
      copied: true,
    })
  );
  assert.match(copiedHtml, /已复制错误详情/);
  assert.doesNotMatch(copiedHtml, /重试当前区域/);
});
