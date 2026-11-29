import { type NextRequest } from "next/server";
import { forwardSchematicRequest } from "../../../proxy";

export async function POST(
  request: NextRequest,
  { params }: { params: Promise<{ namespace: string; name: string }> },
) {
  const { namespace, name } = await params;
  return forwardSchematicRequest(
    request,
    `/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}/duplicate`,
    "POST",
  );
}
