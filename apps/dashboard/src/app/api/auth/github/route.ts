import { NextRequest, NextResponse } from "next/server";
import { isGitHubOAuthEnabled, OAUTH_STATE_COOKIE_NAME } from "@/lib/auth";

export const dynamic = "force-dynamic";

export async function GET(req: NextRequest) {
  if (!isGitHubOAuthEnabled()) {
    return NextResponse.redirect(new URL("/login?error=github_not_configured", req.url));
  }

  const stateBytes = new Uint8Array(16);
  crypto.getRandomValues(stateBytes);
  const state = Array.from(stateBytes, (b) => b.toString(16).padStart(2, "0")).join("");

  const proto = req.headers.get("x-forwarded-proto") || req.nextUrl.protocol.replace(":", "");
  const host = req.headers.get("x-forwarded-host") || req.headers.get("host") || req.nextUrl.host;
  const redirectUri = `${proto}://${host}/api/auth/github/callback`;

  const authURL = new URL("https://github.com/login/oauth/authorize");
  authURL.searchParams.set("client_id", process.env.GITHUB_OAUTH_CLIENT_ID!.trim());
  authURL.searchParams.set("redirect_uri", redirectUri);
  authURL.searchParams.set("scope", "read:user");
  authURL.searchParams.set("state", state);

  const res = NextResponse.redirect(authURL);
  res.cookies.set(OAUTH_STATE_COOKIE_NAME, state, {
    httpOnly: true,
    sameSite: "lax",
    secure: proto === "https",
    path: "/",
    maxAge: 600,
  });
  return res;
}
