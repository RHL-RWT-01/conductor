export const SESSION_COOKIE_NAME = "conductor_session";
export const OAUTH_STATE_COOKIE_NAME = "conductor_oauth_state";

export interface SessionUser {
  login: string;
  name: string;
  avatar_url?: string;
  provider: "github" | "password";
  exp: number;
}

export function isGitHubOAuthEnabled(): boolean {
  return Boolean(
    process.env.GITHUB_OAUTH_CLIENT_ID?.trim() &&
      process.env.GITHUB_OAUTH_CLIENT_SECRET?.trim(),
  );
}

export function isPasswordAuthEnabled(): boolean {
  return Boolean(process.env.DASHBOARD_PASSWORD?.trim());
}

export function isAuthEnabled(): boolean {
  return isGitHubOAuthEnabled() || isPasswordAuthEnabled();
}

function getSigningSecret(): string {
  const explicit = process.env.DASHBOARD_SESSION_SECRET?.trim();
  if (explicit) return explicit;
  // Derive deterministic fallback from configured server secret so sessions survive restarts.
  const seed =
    process.env.FACTORY_API_AUTH_TOKEN?.trim() ||
    process.env.GITHUB_OAUTH_CLIENT_SECRET?.trim() ||
    process.env.DASHBOARD_PASSWORD?.trim() ||
    "conductor-dev-session-secret";
  return `conductor-session::${seed}`;
}

function base64UrlEncode(bytes: Uint8Array): string {
  let binary = "";
  for (let i = 0; i < bytes.length; i++) {
    binary += String.fromCharCode(bytes[i]);
  }
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/g, "");
}

function base64UrlDecode(input: string): Uint8Array {
  const padded = input.replace(/-/g, "+").replace(/_/g, "/") + "=".repeat((4 - (input.length % 4)) % 4);
  const binary = atob(padded);
  const out = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) {
    out[i] = binary.charCodeAt(i);
  }
  return out;
}

async function hmacSign(payload: string): Promise<string> {
  const enc = new TextEncoder();
  const key = await crypto.subtle.importKey(
    "raw",
    enc.encode(getSigningSecret()),
    { name: "HMAC", hash: "SHA-256" },
    false,
    ["sign"],
  );
  const sig = await crypto.subtle.sign("HMAC", key, enc.encode(payload));
  return base64UrlEncode(new Uint8Array(sig));
}

export function constantTimeEqual(a: string, b: string): boolean {
  const enc = new TextEncoder();
  const ab = enc.encode(a);
  const bb = enc.encode(b);
  if (ab.length !== bb.length) return false;
  let diff = 0;
  for (let i = 0; i < ab.length; i++) {
    diff |= ab[i] ^ bb[i];
  }
  return diff === 0;
}

export async function createSessionToken(user: Omit<SessionUser, "exp">): Promise<string> {
  const payloadObj: SessionUser = {
    ...user,
    exp: Math.floor(Date.now() / 1000) + 60 * 60 * 24 * 7, // 7 days
  };
  const payloadB64 = base64UrlEncode(new TextEncoder().encode(JSON.stringify(payloadObj)));
  const sig = await hmacSign(payloadB64);
  return `${payloadB64}.${sig}`;
}

export async function verifySessionToken(token?: string | null): Promise<SessionUser | null> {
  if (!token) return null;
  const parts = token.split(".");
  if (parts.length !== 2) return null;
  const [payloadB64, providedSig] = parts;
  const expectedSig = await hmacSign(payloadB64);
  if (!constantTimeEqual(providedSig, expectedSig)) {
    return null;
  }
  try {
    const raw = new TextDecoder().decode(base64UrlDecode(payloadB64));
    const user = JSON.parse(raw) as SessionUser;
    if (!user.login || !user.exp || user.exp < Math.floor(Date.now() / 1000)) {
      return null;
    }
    return user;
  } catch {
    return null;
  }
}

export function isGitHubUserAllowed(login: string): boolean {
  const raw = process.env.GITHUB_ALLOWED_USERS?.trim();
  if (!raw) return true;
  const allowed = raw
    .split(",")
    .map((s) => s.trim().toLowerCase())
    .filter(Boolean);
  if (allowed.length === 0) return true;
  return allowed.includes(login.trim().toLowerCase());
}
