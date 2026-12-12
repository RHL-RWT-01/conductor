import { NextRequest, NextResponse } from "next/server";
import {
  constantTimeEqual,
  createSessionToken,
  isPasswordAuthEnabled,
  SESSION_COOKIE_NAME,
} from "@/lib/auth";

export const dynamic = "force-dynamic";

export async function POST(req: NextRequest) {
  if (!isPasswordAuthEnabled()) {
    return NextResponse.json({ error: "password authentication is not enabled" }, { status: 400 });
  }

  let body: { password?: string; username?: string } = {};
  try {
    body = (await req.json()) as { password?: string; username?: string };
  } catch {
    return NextResponse.json({ error: "invalid JSON body" }, { status: 400 });
  }

  const expected = process.env.DASHBOARD_PASSWORD?.trim() || "";
  const provided = (body.password || "").trim();
  if (!provided || !constantTimeEqual(provided, expected)) {
    return NextResponse.json({ error: "invalid password" }, { status: 401 });
  }

  const login = (body.username || "operator").trim() || "operator";
  const token = await createSessionToken({
    login,
    name: login,
    provider: "password",
  });

  const secure = req.nextUrl.protocol === "https:" || req.headers.get("x-forwarded-proto") === "https";
  const res = NextResponse.json({ ok: true, user: { login, name: login, provider: "password" } });
  res.cookies.set(SESSION_COOKIE_NAME, token, {
    httpOnly: true,
    sameSite: "lax",
    secure,
    path: "/",
    maxAge: 60 * 60 * 24 * 7,
  });
  return res;
}
