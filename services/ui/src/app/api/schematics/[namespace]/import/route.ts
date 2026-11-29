import { type NextRequest } from "next/server";
import { forwardSchematicRequest } from "../../proxy";

export async function POST(
  request: NextRequest,
  { params }: { params: Promise<{ namespace: string }> },
) {
  const { namespace } = await params;
  return forwardSchematicRequest(request, `/${encodeURIComponent(namespace)}/import`, "POST");
}
