"use client";

import React from "react";
import { AlertTriangle, RotateCcw } from "lucide-react";

interface State {
  hasError: boolean;
  message: string;
}

export class ErrorBoundary extends React.Component<
  { children: React.ReactNode },
  State
> {
  constructor(props: { children: React.ReactNode }) {
    super(props);
    this.state = { hasError: false, message: "" };
  }

  static getDerivedStateFromError(error: Error): State {
    return {
      hasError: true,
      message: error?.message || "Unexpected rendering error",
    };
  }

  render() {
    if (!this.state.hasError) {
      return this.props.children;
    }

    return (
      <div className="flex min-h-screen items-center justify-center bg-[var(--color-background)] p-6">
        <div className="arch-panel arch-crosshair max-w-md p-8">
          <div className="flex items-center gap-2 font-mono text-[10px] font-medium uppercase tracking-[0.14em] text-[var(--color-danger-text)]">
            <AlertTriangle aria-hidden={true} className="h-3.5 w-3.5" />
            FAULT // RENDER BOUNDARY
          </div>
          <h1 className="mt-3 text-lg font-semibold tracking-[-0.02em] text-[var(--color-foreground)]">
            Control Plane Interrupted
          </h1>
          <p className="mt-2 border-l-2 border-[var(--color-danger)] pl-3 font-mono text-xs text-[var(--color-muted-foreground)]">
            {this.state.message}
          </p>
          <button
            type="button"
            onClick={() => this.setState({ hasError: false, message: "" })}
            className="mt-6 inline-flex cursor-pointer items-center gap-2 rounded-[2px] bg-[var(--color-ink)] px-4 py-2 font-mono text-xs font-medium uppercase tracking-[0.06em] text-[var(--color-on-ink)] transition-colors hover:bg-[var(--color-ink-hover)]"
          >
            <RotateCcw aria-hidden={true} className="h-3.5 w-3.5" />
            Recover View
          </button>
        </div>
      </div>
    );
  }
}
