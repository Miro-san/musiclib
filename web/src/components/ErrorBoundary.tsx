import { Component, type ErrorInfo, type ReactNode } from "react";
import {
  buildDiagnosticPayload,
  copyDiagnosticText,
  createErrorDiagnosticCardElement,
  formatDiagnosticText,
  shouldAutoResetBoundary,
  type DiagnosticPayload,
  type ErrorBoundaryScope,
} from "./errorBoundaryCore.ts";

export type ErrorBoundaryProps = {
  scope?: ErrorBoundaryScope;
  scopeLabel?: string;
  route?: string;
  appVersion?: string;
  resetKey?: string | number | null;
  homeHref?: string;
  homeLabel?: string;
  onReset?: () => void;
  children: ReactNode;
};

type ErrorBoundaryState = {
  hasError: boolean;
  payload: DiagnosticPayload | null;
  copied: boolean;
  copyFailed: boolean;
};

export class ErrorBoundary extends Component<
  ErrorBoundaryProps,
  ErrorBoundaryState
> {
  private copyTimer: number | null = null;

  constructor(props: ErrorBoundaryProps) {
    super(props);
    this.state = {
      hasError: false,
      payload: null,
      copied: false,
      copyFailed: false,
    };
  }

  static getDerivedStateFromError(error: unknown): Partial<ErrorBoundaryState> {
    return {
      hasError: true,
      payload: buildDiagnosticPayload({ error }),
      copied: false,
      copyFailed: false,
    };
  }

  override componentDidCatch(error: unknown, info: ErrorInfo) {
    const payload = buildDiagnosticPayload({
      error,
      componentStack: info.componentStack,
      scope: this.props.scope,
      scopeLabel: this.props.scopeLabel,
      route: this.props.route,
      appVersion: this.props.appVersion,
    });
    this.setState({ hasError: true, payload });
  }

  override componentDidUpdate(prevProps: ErrorBoundaryProps) {
    if (
      this.state.hasError &&
      shouldAutoResetBoundary(prevProps.resetKey, this.props.resetKey)
    ) {
      this.clearErrorState();
    }
  }

  override componentWillUnmount() {
    if (this.copyTimer !== null && typeof window !== "undefined") {
      window.clearTimeout(this.copyTimer);
      this.copyTimer = null;
    }
  }

  private clearErrorState = () => {
    if (this.copyTimer !== null && typeof window !== "undefined") {
      window.clearTimeout(this.copyTimer);
      this.copyTimer = null;
    }
    this.setState({
      hasError: false,
      payload: null,
      copied: false,
      copyFailed: false,
    });
  };

  private handleCopy = async () => {
    if (!this.state.payload) return;
    const text = formatDiagnosticText(this.state.payload);
    const ok = await copyDiagnosticText(text);
    this.setState({ copied: ok, copyFailed: !ok });
    if (this.copyTimer !== null && typeof window !== "undefined") {
      window.clearTimeout(this.copyTimer);
    }
    if (typeof window !== "undefined") {
      this.copyTimer = window.setTimeout(() => {
        this.setState({ copied: false, copyFailed: false });
      }, 2400);
    }
  };

  private handleRetry = () => {
    this.clearErrorState();
    this.props.onReset?.();
  };

  private handleGoHome = () => {
    if (typeof window !== "undefined") {
      window.location.assign(this.props.homeHref ?? "/");
    }
  };

  private handleReload = () => {
    if (typeof window !== "undefined") {
      window.location.reload();
    }
  };

  override render() {
    if (!this.state.hasError || !this.state.payload) {
      return this.props.children;
    }
    return createErrorDiagnosticCardElement({
      payload: this.state.payload,
      copied: this.state.copied,
      copyFailed: this.state.copyFailed,
      homeLabel: this.props.homeLabel,
      onCopy: this.handleCopy,
      onRetry: this.handleRetry,
      onGoHome: this.handleGoHome,
      onReload: this.handleReload,
    });
  }
}
