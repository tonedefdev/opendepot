import { type NextRequest, NextResponse } from "next/server";
import { getServerSessionToken } from "@/lib/session";

const serverHost = process.env.OPENDEPOT_SERVER_HOST ?? "localhost:80";
const BASE_URL = (process.env.OPENDEPOT_SERVER_URL ?? `http://${serverHost}`).replace(/\/$/, "");

export async function POST(request: NextRequest) {
  const token = await getServerSessionToken();
  const headers: Record<string, string> = {
    Accept: "application/json",
    "Content-Type": "application/json",
  };
  if (token) {
    headers.Authorization = `Bearer ${token}`;
  }

  const response = await fetch(`${BASE_URL}/opendepot/ui/v1/assembly/agent/advise`, {
    method: "POST",
    headers,
    body: await request.text(),
    cache: "no-store",
  });

  const body = await response.text();
  const responseHeaders = new Headers({ "Cache-Control": "no-store" });
  if (!response.ok) {
    let data: unknown;
    try {
      data = JSON.parse(body);
    } catch {
      data = {
        error: "upstream_error",
        message: body.trim() || `Agent advise failed with status ${response.status}.`,
      };
    }
    return NextResponse.json(data, { status: response.status, headers: responseHeaders });
  }

  responseHeaders.set("Content-Type", "application/json");
  return new Response(body, { status: response.status, headers: responseHeaders });
}
