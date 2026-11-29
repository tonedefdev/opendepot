import { type NextRequest } from "next/server";
import { forwardSchematicRequest } from "../../proxy";

type Params = { params: Promise<{ namespace: string; name: string }> };

function schematicPath({ namespace, name }: { namespace: string; name: string }): string {
  return `/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`;
}

export async function GET(_request: NextRequest, { params }: Params) {
  return forwardSchematicRequest(null, schematicPath(await params), "GET");
}

export async function PUT(request: NextRequest, { params }: Params) {
  return forwardSchematicRequest(request, schematicPath(await params), "PUT");
}

export async function DELETE(_request: NextRequest, { params }: Params) {
  return forwardSchematicRequest(null, schematicPath(await params), "DELETE");
}
