import { NextRequest, NextResponse } from "next/server";

export const dynamic = "force-dynamic";

function resolveUpstreamUrl(pathSegments: string[], search: string): string {
  const base = (process.env.FACTORY_API_INTERNAL_URL || "http://localhost:8080").replace(/\/+$/, "");
  const safePath = pathSegments
    .filter((seg) => seg !== "" && seg !== "." && seg !== "..")
    .map((seg) => encodeURIComponent(seg))
    .join("/");
  return `${base}/${safePath}${search}`;
}

async function proxyRequest(
  req: NextRequest,
  context: { params: Promise<{ path: string[] }> },
): Promise<NextResponse> {
  const { path } = await context.params;
  const targetUrl = resolveUpstreamUrl(path || [], req.nextUrl.search);

  const headers = new Headers();
  const contentType = req.headers.get("content-type");
  if (contentType) {
    headers.set("content-type", contentType);
  }
  const accept = req.headers.get("accept");
  if (accept) {
    headers.set("accept", accept);
  }

  // Inject Bearer token server-side so credentials never reach browser JS.
  const authToken = process.env.FACTORY_API_AUTH_TOKEN?.trim();
  if (authToken) {
    headers.set("authorization", `Bearer ${authToken}`);
  } else {
    const incomingAuth = req.headers.get("authorization");
    if (incomingAuth) {
      headers.set("authorization", incomingAuth);
    }
  }

  const init: RequestInit = {
    method: req.method,
    headers,
    cache: "no-store",
  };

  if (req.method !== "GET" && req.method !== "HEAD") {
    const body = await req.arrayBuffer();
    if (body.byteLength > 0) {
      init.body = body;
    }
  }

  try {
    const upstream = await fetch(targetUrl, init);
    const respHeaders = new Headers();
    const upstreamContentType = upstream.headers.get("content-type");
    if (upstreamContentType) {
      respHeaders.set("content-type", upstreamContentType);
    }
    respHeaders.set("cache-control", "no-store");

    const respBody = await upstream.arrayBuffer();
    return new NextResponse(respBody, {
      status: upstream.status,
      headers: respHeaders,
    });
  } catch (err) {
    const message = err instanceof Error ? err.message : "Upstream Conductor API unreachable";
    return NextResponse.json(
      { error: `Conductor API proxy error: ${message}` },
      { status: 502 },
    );
  }
}

export const GET = proxyRequest;
export const POST = proxyRequest;
export const PATCH = proxyRequest;
export const PUT = proxyRequest;
export const DELETE = proxyRequest;
