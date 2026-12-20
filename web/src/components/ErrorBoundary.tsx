import React from "react";
import { AlertTriangle, RotateCcw } from "lucide-react";

interface ErrorBoundaryProps {
  children: React.ReactNode;
  resetKey?: string;
  title?: string;
}

interface ErrorBoundaryState {
  error: Error | null;
}

/** Catches rendering exceptions inside isolated UI regions so crashes stay recoverable. */
export class ErrorBoundary extends React.Component<ErrorBoundaryProps, ErrorBoundaryState> {
  state: ErrorBoundaryState = { error: null };

  static getDerivedStateFromError(error: Error): ErrorBoundaryState {
    return { error };
  }

  componentDidUpdate(prevProps: ErrorBoundaryProps): void {
    if (this.state.error && prevProps.resetKey !== this.props.resetKey) {
      this.setState({ error: null });
    }
  }

  private handleReset = (): void => {
    this.setState({ error: null });
  };

  render(): React.ReactNode {
    const { error } = this.state;
    if (!error) {
      return this.props.children;
    }

    return (
      <div className="flex-1 overflow-y-auto p-4 sm:p-6">
        <div className="mx-auto max-w-xl wm-gov-card p-4 space-y-3 border border-[var(--status-fail-border)] bg-[var(--status-fail-bg)]">
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2 min-w-0">
              <AlertTriangle className="w-4 h-4 text-[var(--status-fail-fg)] shrink-0" />
              <span className="text-[13px] font-semibold text-[var(--fg-strong)] truncate">
                {this.props.title || "View render error"}
              </span>
            </div>
            <button
              type="button"
              onClick={this.handleReset}
              className="inline-flex items-center gap-1.5 px-2.5 min-h-[30px] rounded-md border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[11.5px] font-medium text-[var(--fg-primary)] hover:bg-[var(--bg-surface-hover)] cursor-pointer shrink-0"
            >
              <RotateCcw className="w-3 h-3" />
              Retry
            </button>
          </div>
          <pre className="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-inset)] p-2.5 text-[11.5px] font-mono text-[var(--status-fail-fg)] whitespace-pre-wrap break-words">
            {error.message || "Unexpected rendering error"}
          </pre>
        </div>
      </div>
    );
  }
}
