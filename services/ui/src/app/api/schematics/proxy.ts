import { type NextRequest, NextResponse } from "next/server";
import { getServerSessionToken } from "@/lib/session";
import { UPSTREAM_SCHEMATICS_BASE } from "@/lib/schematicsApi";

/**
 * Forwards a browser request to the upstream Schematic endpoints. The session token is attached
 * server-side so it never reaches browser JavaScript. Upstream status codes and bodies pass through.
 */
export async function forwardSchematicRequest(
  request: NextRequest | null,
  upstreamPath: string,
  method: "GET" | "POST" | "PUT" | "DELETE",
): Promise<NextResponse> {
  const token = await getServerSessionToken();
  const headers: Record<string, string> = { Accept: "application/json" };
  if (token) {
    headers["Authorization"] = `Bearer ${token}`;
  }

  let body: string | undefined;
  if (method === "POST" || method === "PUT") {
    headers["Content-Type"] = "application/json";
    body = request ? await request.text() : undefined;
  }

  const search = request?.nextUrl.search ?? "";
  let upstream: Response;
  try {
    upstream = await fetch(`${UPSTREAM_SCHEMATICS_BASE}${upstreamPath}${search}`, {
      method,
      headers,
      body,
      cache: "no-store",
    });
  } catch {
    return NextResponse.json(
      { code: "upstream_unavailable", message: "Schematic server is unavailable" },
      { status: 502 },
    );
  }

  if (upstream.status === 204) {
    return new NextResponse(null, { status: 204 });
  }

  const passthrough: Record<string, string> = {
    "Content-Type": upstream.headers.get("Content-Type") ?? "application/json",
  };
  const disposition = upstream.headers.get("Content-Disposition");
  if (disposition) {
    passthrough["Content-Disposition"] = disposition;
  }
  return new NextResponse(await upstream.text(), { status: upstream.status, headers: passthrough });
}
