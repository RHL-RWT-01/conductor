import { NextRequest, NextResponse } from "next/server";
import {
  constantTimeEqual,
  createSessionToken,
  isGitHubOAuthEnabled,
  isGitHubUserAllowed,
  OAUTH_STATE_COOKIE_NAME,
  SESSION_COOKIE_NAME,
} from "@/lib/auth";

export const dynamic = "force-dynamic";

export async function GET(req: NextRequest) {
  if (!isGitHubOAuthEnabled()) {
    return NextResponse.redirect(new URL("/login?error=github_not_configured", req.url));
  }

  const code = req.nextUrl.searchParams.get("code") || "";
  const state = req.nextUrl.searchParams.get("state") || "";
  const storedState = req.cookies.get(OAUTH_STATE_COOKIE_NAME)?.value || "";

  if (!code || !state || !storedState || !constantTimeEqual(state, storedState)) {
    return NextResponse.redirect(new URL("/login?error=invalid_oauth_state", req.url));
  }

  const tokenResp = await fetch("https://github.com/login/oauth/access_token", {
    method: "POST",
    headers: {
      Accept: "application/json",
      "Content-Type": "application/json",
    },
    body: JSON.stringify({
      client_id: process.env.GITHUB_OAUTH_CLIENT_ID!.trim(),
      client_secret: process.env.GITHUB_OAUTH_CLIENT_SECRET!.trim(),
      code,
    }),
  });
  const tokenData = (await tokenResp.json()) as { access_token?: string };
  if (!tokenData.access_token) {
    return NextResponse.redirect(new URL("/login?error=token_exchange_failed", req.url));
  }

  const userResp = await fetch("https://api.github.com/user", {
    headers: {
      Authorization: `Bearer ${tokenData.access_token}`,
      Accept: "application/vnd.github+json",
      "User-Agent": "conductor-dashboard",
    },
  });
  if (!userResp.ok) {
    return NextResponse.redirect(new URL("/login?error=github_user_failed", req.url));
  }

  const ghUser = (await userResp.json()) as {
    login?: string;
    name?: string;
    avatar_url?: string;
  };
  if (!ghUser.login || !isGitHubUserAllowed(ghUser.login)) {
    return NextResponse.redirect(new URL("/login?error=user_not_allowed", req.url));
  }

  const sessionToken = await createSessionToken({
    login: ghUser.login,
    name: ghUser.name || ghUser.login,
    avatar_url: ghUser.avatar_url,
    provider: "github",
  });

  const proto = req.headers.get("x-forwarded-proto") || req.nextUrl.protocol.replace(":", "");
  const res = NextResponse.redirect(new URL("/", req.url));
  res.cookies.set(SESSION_COOKIE_NAME, sessionToken, {
    httpOnly: true,
    sameSite: "lax",
    secure: proto === "https",
    path: "/",
    maxAge: 60 * 60 * 24 * 7,
  });
  res.cookies.set(OAUTH_STATE_COOKIE_NAME, "", { maxAge: 0, path: "/" });
  return res;
}
