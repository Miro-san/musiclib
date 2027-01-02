import { createElement, type ReactElement } from "react";

export type ErrorBoundaryScope = "global" | "route" | "section" | "overlay";

export type DiagnosticPayload = {
  scope: ErrorBoundaryScope;
  scopeLabel: string;
  route: string;
  errorName: string;
  errorMessage: string;
  componentStackSummary: string[];
  appVersion: string;
  occurredAt: string;
};

export type BuildDiagnosticInput = {
  error: unknown;
  componentStack?: string | null;
  scope?: ErrorBoundaryScope;
  scopeLabel?: string;
  route?: string;
  appVersion?: string;
  now?: Date;
};

export function normalizeError(error: unknown): {
  name: string;
  message: string;
} {
  if (error instanceof Error) {
    return {
      name: error.name || "Error",
      message: error.message || "发生未知渲染错误",
    };
  }
  if (typeof error === "string" && error.trim() !== "") {
    return { name: "Error", message: error.trim() };
  }
  return { name: "Error", message: "发生未知渲染错误" };
}

export function summarizeComponentStack(
  stack?: string | null,
  maxFrames = 6
): string[] {
  if (!stack || typeof stack !== "string") return [];
  const limit = maxFrames > 0 ? maxFrames : 6;
  const lines = stack
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter((line) => line.length > 0);
  const picked = lines.slice(0, limit);
  if (lines.length > limit) {
    picked.push(`… 其余 ${lines.length - limit} 层已省略`);
  }
  return picked;
}

export function getDefaultScopeLabel(scope: ErrorBoundaryScope): string {
  switch (scope) {
    case "global":
      return "应用全局";
    case "route":
      return "当前页面";
    case "overlay":
      return "弹层 / 覆层";
    case "section":
    default:
      return "页面区域";
  }
}

export function buildDiagnosticPayload(
  input: BuildDiagnosticInput
): DiagnosticPayload {
  const scope = input.scope ?? "section";
  const norm = normalizeError(input.error);
  const occurredAt = (input.now ?? new Date()).toISOString();
  const route =
    (input.route && input.route.trim()) ||
    (typeof window !== "undefined"
      ? `${window.location.pathname}${window.location.search}`
      : "/");
  return {
    scope,
    scopeLabel: (input.scopeLabel && input.scopeLabel.trim()) || getDefaultScopeLabel(scope),
    route,
    errorName: norm.name,
    errorMessage: norm.message,
    componentStackSummary: summarizeComponentStack(input.componentStack, 6),
    appVersion: (input.appVersion && input.appVersion.trim()) || "dev",
    occurredAt,
  };
}

export function formatDiagnosticText(payload: DiagnosticPayload): string {
  const lines = [
    "MusicLib 前端错误诊断",
    `范围: ${payload.scopeLabel} (${payload.scope})`,
    `路由: ${payload.route}`,
    `错误: ${payload.errorName}: ${payload.errorMessage}`,
    `版本: ${payload.appVersion}`,
    `时间: ${payload.occurredAt}`,
  ];
  if (payload.componentStackSummary.length > 0) {
    lines.push("组件堆栈摘要:");
    for (const frame of payload.componentStackSummary) {
      lines.push(`  ${frame}`);
    }
  }
  return lines.join("\n");
}

export function shouldAutoResetBoundary(
  prevKey?: string | number | null,
  nextKey?: string | number | null
): boolean {
  if (prevKey === undefined || nextKey === undefined) return false;
  return prevKey !== nextKey;
}

export type CopyDeps = {
  clipboard?: { writeText: (text: string) => Promise<void> } | null;
  document?: {
    createElement: (tag: string) => {
      value: string;
      style: Record<string, string>;
      setAttribute: (k: string, v: string) => void;
      focus: () => void;
      select: () => void;
    };
    body: {
      appendChild: (el: unknown) => void;
      removeChild: (el: unknown) => void;
    };
    execCommand?: (cmd: string) => boolean;
  } | null;
};

export async function copyDiagnosticText(
  text: string,
  deps?: CopyDeps
): Promise<boolean> {
  const clipboard =
    deps && "clipboard" in deps
      ? deps.clipboard
      : typeof navigator !== "undefined"
        ? navigator.clipboard
        : null;
  if (clipboard && typeof clipboard.writeText === "function") {
    try {
      await clipboard.writeText(text);
      return true;
    } catch {
      // fall through to textarea fallback
    }
  }

  const doc =
    deps && "document" in deps
      ? deps.document
      : typeof document !== "undefined"
        ? (document as unknown as NonNullable<CopyDeps["document"]>)
        : null;
  if (doc && doc.body && typeof doc.execCommand === "function") {
    try {
      const textarea = doc.createElement("textarea");
      textarea.value = text;
      textarea.setAttribute("readonly", "true");
      textarea.style.position = "fixed";
      textarea.style.left = "-9999px";
      textarea.style.top = "0";
      doc.body.appendChild(textarea);
      try {
        textarea.focus();
        textarea.select();
        return Boolean(doc.execCommand("copy"));
      } finally {
        doc.body.removeChild(textarea);
      }
    } catch {
      return false;
    }
  }
  return false;
}

export type DiagnosticCardProps = {
  payload: DiagnosticPayload;
  copied?: boolean;
  copyFailed?: boolean;
  onCopy?: () => void;
  onRetry?: () => void;
  onGoHome?: () => void;
  onReload?: () => void;
  homeLabel?: string;
};

/**
 * Pure React.createElement builder so the diagnostic card can be rendered and
 * verified under Node's native strip-types test runner with zero extra deps.
 */
export function createErrorDiagnosticCardElement(
  props: DiagnosticCardProps
): ReactElement {
  const { payload, copied, copyFailed, onCopy, onRetry, onGoHome, onReload } =
    props;
  const compact = payload.scope === "section" || payload.scope === "overlay";
  const homeLabel = props.homeLabel ?? "返回首页";

  const copyLabel = copied
    ? "已复制错误详情"
    : copyFailed
      ? "复制失败，请重试"
      : "一键复制错误详情";

  const stackText =
    payload.componentStackSummary.length > 0
      ? payload.componentStackSummary.join("\n")
      : "（无可用组件堆栈）";

  const btnBase: Record<string, string | number> = {
    border: "1px solid var(--hairline-strong, #B9B1A1)",
    background: "transparent",
    color: "inherit",
    borderRadius: 6,
    padding: "6px 12px",
    fontSize: 12,
    lineHeight: 1.4,
    cursor: "pointer",
  };

  const primaryBtn: Record<string, string | number> = {
    ...btnBase,
    background: "var(--ink, #1C1B19)",
    color: "var(--paper, #F5F2EB)",
    border: "1px solid var(--ink, #1C1B19)",
    fontWeight: 500,
  };

  return createElement(
    "div",
    {
      role: "alert",
      "data-testid": "musiclib-error-boundary",
      "data-scope": payload.scope,
      style: {
        boxSizing: "border-box",
        width: "100%",
        minHeight: compact ? undefined : "48vh",
        display: "flex",
        alignItems: "center",
        justifyContent: "center",
        padding: compact ? "16px" : "32px 16px",
        color: "var(--ink, #1C1B19)",
        fontFamily:
          '"IBM Plex Sans", "PingFang SC", "Hiragino Sans GB", sans-serif',
      },
    },
    createElement(
      "div",
      {
        style: {
          width: "100%",
          maxWidth: compact ? 520 : 600,
          borderRadius: 10,
          border: "1px solid var(--hairline-strong, #B9B1A1)",
          background: "var(--surface-raised, #FAF8F3)",
          color: "var(--ink, #1C1B19)",
          padding: compact ? "18px 20px" : "24px 26px",
          boxShadow: "0 8px 28px rgba(0, 0, 0, 0.12)",
        },
      },
      createElement(
        "p",
        {
          style: {
            margin: "0 0 6px",
            fontSize: 11,
            letterSpacing: "0.06em",
            textTransform: "uppercase",
            opacity: 0.68,
            fontFamily:
              '"JetBrains Mono", "SF Mono", ui-monospace, SFMono-Regular, monospace',
          },
        },
        `MusicLib 诊断 · ${payload.scopeLabel}`
      ),
      createElement(
        "h2",
        {
          style: {
            margin: "0 0 8px",
            fontSize: compact ? 16 : 19,
            fontWeight: 600,
            lineHeight: 1.35,
          },
        },
        compact ? "该区域渲染出错，已隔离以免影响其他内容" : "页面遇到意外错误，已停止渲染"
      ),
      createElement(
        "p",
        {
          style: {
            margin: "0 0 12px",
            fontSize: 13,
            lineHeight: 1.55,
            wordBreak: "break-word",
            opacity: 0.88,
          },
        },
        `${payload.errorName}: ${payload.errorMessage}`
      ),
      createElement(
        "dl",
        {
          style: {
            margin: "0 0 12px",
            display: "grid",
            gridTemplateColumns: "56px 1fr",
            rowGap: 4,
            columnGap: 8,
            fontSize: 12,
            opacity: 0.82,
            fontFamily:
              '"JetBrains Mono", "SF Mono", ui-monospace, SFMono-Regular, monospace',
          },
        },
        createElement("dt", { style: { opacity: 0.7 } }, "路由"),
        createElement(
          "dd",
          { style: { margin: 0, wordBreak: "break-all" } },
          payload.route
        ),
        createElement("dt", { style: { opacity: 0.7 } }, "版本"),
        createElement("dd", { style: { margin: 0 } }, payload.appVersion),
        createElement("dt", { style: { opacity: 0.7 } }, "时间"),
        createElement("dd", { style: { margin: 0 } }, payload.occurredAt)
      ),
      createElement(
        "pre",
        {
          style: {
            margin: "0 0 16px",
            padding: "10px 12px",
            borderRadius: 6,
            border: "1px solid var(--hairline, #D8D2C5)",
            background: "var(--surface, #ECE8DF)",
            fontSize: 11,
            lineHeight: 1.5,
            whiteSpace: "pre-wrap",
            wordBreak: "break-word",
            maxHeight: 140,
            overflow: "auto",
            fontFamily:
              '"JetBrains Mono", "SF Mono", ui-monospace, SFMono-Regular, monospace',
          },
        },
        stackText
      ),
      createElement(
        "div",
        {
          style: {
            display: "flex",
            flexWrap: "wrap",
            gap: 8,
          },
        },
        createElement(
          "button",
          {
            type: "button",
            onClick: onCopy,
            style: primaryBtn,
          },
          copyLabel
        ),
        compact && onRetry
          ? createElement(
              "button",
              {
                type: "button",
                onClick: onRetry,
                style: btnBase,
              },
              "重试当前区域"
            )
          : null,
        createElement(
          "button",
          {
            type: "button",
            onClick: onGoHome,
            style: btnBase,
          },
          homeLabel
        ),
        createElement(
          "button",
          {
            type: "button",
            onClick: onReload,
            style: btnBase,
          },
          "刷新页面"
        )
      )
    )
  );
}
