import { NextRequest, NextResponse } from "next/server";
import {
  isAuthEnabled,
  isGitHubOAuthEnabled,
  isPasswordAuthEnabled,
  SESSION_COOKIE_NAME,
  verifySessionToken,
} from "@/lib/auth";

export const dynamic = "force-dynamic";

export async function GET(req: NextRequest) {
  const user = await verifySessionToken(req.cookies.get(SESSION_COOKIE_NAME)?.value);
  return NextResponse.json({
    auth_enabled: isAuthEnabled(),
    github_enabled: isGitHubOAuthEnabled(),
    password_enabled: isPasswordAuthEnabled(),
    user,
  });
}
