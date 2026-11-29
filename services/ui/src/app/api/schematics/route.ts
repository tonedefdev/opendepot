import { type NextRequest } from "next/server";
import { forwardSchematicRequest } from "./proxy";

export async function GET(request: NextRequest) {
  return forwardSchematicRequest(request, "", "GET");
}
