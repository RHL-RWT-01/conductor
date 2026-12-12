"use client";

import { useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import { Github, Lock } from "lucide-react";

interface AuthStatus {
  auth_enabled: boolean;
  github_enabled: boolean;
  password_enabled: boolean;
}

export default function LoginPage() {
  const router = useRouter();
  const [status, setStatus] = useState<AuthStatus | null>(null);
  const [username, setUsername] = useState("operator");
  const [password, setPassword] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const params = new URLSearchParams(window.location.search);
    const errParam = params.get("error");
    if (errParam) {
      setError(`Authentication failed: ${errParam.replaceAll("_", " ")}`);
    }

    fetch("/api/auth/me", { cache: "no-store" })
      .then((r) => r.json())
      .then((d: AuthStatus & { user?: unknown }) => {
        if (!d.auth_enabled || d.user) {
          router.replace("/");
          return;
        }
        setStatus(d);
      })
      .catch(() => {
        setStatus({ auth_enabled: true, github_enabled: false, password_enabled: true });
      });
  }, [router]);

  const handlePasswordSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      const resp = await fetch("/api/auth/login", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ username, password }),
      });
      const data = (await resp.json()) as { error?: string };
      if (!resp.ok) {
        setError(data.error || "Sign in failed");
        return;
      }
      router.replace("/");
    } catch {
      setError("Could not reach authentication server");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="flex min-h-screen items-center justify-center bg-[var(--color-background)] p-6">
      <div className="arch-panel arch-crosshair w-full max-w-md p-8">
        <div className="flex items-center gap-2.5">
          <span
            aria-hidden={true}
            className="grid h-6 w-6 shrink-0 grid-cols-2 gap-[2px] bg-[var(--color-ink)] p-[3px]"
          >
            <span className="bg-[var(--color-on-ink)]" />
            <span className="bg-[var(--color-on-ink)]/30" />
            <span className="bg-[var(--color-on-ink)]/55" />
            <span className="bg-[var(--color-on-ink)]" />
          </span>
          <div>
            <div className="font-sans text-sm font-semibold tracking-[-0.02em] text-[var(--color-foreground)]">
              Conductor
            </div>
            <div className="font-mono text-[9px] uppercase tracking-[0.14em] text-[var(--color-muted-foreground)]">
              AUTONOMOUS CONTROL PLANE
            </div>
          </div>
        </div>

        <h1 className="mt-6 font-sans text-xl font-medium tracking-[-0.03em] text-[var(--color-foreground)]">
          Sign in to continue
        </h1>
        <p className="mt-1 text-xs text-[var(--color-muted-foreground)]">
          Authenticate to inspect workflows, approve implementation plans, and configure autonomous triggers.
        </p>

        {error && (
          <div className="mt-4 border border-[var(--color-border)] border-l-2 border-l-[var(--color-danger)] bg-[var(--color-card-elevated)] px-3 py-2 font-mono text-xs text-[var(--color-danger-text)]">
            {error}
          </div>
        )}

        <div className="mt-6 space-y-4">
          {status?.github_enabled && (
            <a
              href="/api/auth/github"
              className="flex w-full cursor-pointer items-center justify-center gap-2 rounded-[2px] bg-[var(--color-ink)] px-4 py-2.5 font-mono text-xs font-medium uppercase tracking-[0.06em] text-[var(--color-on-ink)] transition-colors hover:bg-[var(--color-ink-hover)]"
            >
              <Github aria-hidden={true} className="h-4 w-4" />
              Continue with GitHub
            </a>
          )}

          {status?.github_enabled && status?.password_enabled && (
            <div className="flex items-center gap-3 font-mono text-[10px] uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]">
              <span className="h-px flex-1 bg-[var(--color-border)]" />
              OR
              <span className="h-px flex-1 bg-[var(--color-border)]" />
            </div>
          )}

          {status?.password_enabled && (
            <form onSubmit={handlePasswordSubmit} className="space-y-3">
              <div>
                <label
                  htmlFor="login-username"
                  className="mb-1 block font-mono text-[10px] font-medium uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]"
                >
                  Operator Name (for Approval Attribution)
                </label>
                <input
                  id="login-username"
                  value={username}
                  onChange={(e) => setUsername(e.target.value)}
                  className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-2 font-mono text-xs text-[var(--color-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
                />
              </div>
              <div>
                <label
                  htmlFor="login-password"
                  className="mb-1 block font-mono text-[10px] font-medium uppercase tracking-[0.1em] text-[var(--color-muted-foreground)]"
                >
                  Control Plane Password
                </label>
                <input
                  id="login-password"
                  type="password"
                  required
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  placeholder="••••••••••••"
                  className="w-full rounded-[2px] border border-[var(--color-border-strong)] bg-[var(--color-card)] px-3 py-2 font-mono text-xs text-[var(--color-foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-ring)]"
                />
              </div>
              <button
                type="submit"
                disabled={submitting}
                className="inline-flex w-full cursor-pointer items-center justify-center gap-2 rounded-[2px] border border-[var(--color-ink)] bg-[var(--color-ink)] px-4 py-2.5 font-mono text-xs font-medium uppercase tracking-[0.06em] text-[var(--color-on-ink)] transition-colors hover:bg-[var(--color-ink-hover)] disabled:opacity-50"
              >
                <Lock aria-hidden={true} className="h-3.5 w-3.5" />
                {submitting ? "Verifying..." : "Sign In"}
              </button>
            </form>
          )}
        </div>
      </div>
    </div>
  );
}
