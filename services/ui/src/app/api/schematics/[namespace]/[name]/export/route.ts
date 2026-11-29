import { forwardSchematicRequest } from "../../../proxy";

export async function GET(
  _request: Request,
  { params }: { params: Promise<{ namespace: string; name: string }> },
) {
  const { namespace, name } = await params;
  return forwardSchematicRequest(
    null,
    `/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}/export`,
    "GET",
  );
}
