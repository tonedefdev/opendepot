import { forwardSchematicRequest } from "../proxy";

export async function GET() {
  return forwardSchematicRequest(null, "/permissions", "GET");
}
