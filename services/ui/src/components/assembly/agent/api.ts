import type { AgentAdviseResponse, AgentDocument, AgentExportErrorResponse } from "./types";

export const AGENT_EXPORT_FILENAME = "agent-assembly.zip";

export type AgentAdviseResult = { data: AgentAdviseResponse } | { error: AgentExportErrorResponse };
export type AgentExportResult = { blob: Blob; filename: string } | { error: AgentExportErrorResponse };

const UNAVAILABLE: AgentExportErrorResponse = {
  error: "jev_unavailable",
  message: "Jev is unavailable right now. Choose the mode yourself.",
};

async function readError(response: Response): Promise<AgentExportErrorResponse> {
  const text = await response.text();
  try {
    const parsed = JSON.parse(text) as Partial<AgentExportErrorResponse>;
    return {
      error: typeof parsed.error === "string" ? parsed.error : "upstream_error",
      message: typeof parsed.message === "string" ? parsed.message : `Request failed with status ${response.status}.`,
      diagnostics: Array.isArray(parsed.diagnostics) ? parsed.diagnostics : undefined,
    };
  } catch {
    return {
      error: "upstream_error",
      message: text.trim() || `Request failed with status ${response.status}.`,
    };
  }
}

/** Asks Jev for one advisory per delegates or retry link. Network failures resolve to a `jev_unavailable` error. */
export async function adviseAgentAssembly(doc: AgentDocument): Promise<AgentAdviseResult> {
  let response: Response;
  try {
    response = await fetch("/api/assembly/agent/advise", {
      method: "POST",
      headers: { "Content-Type": "application/json", Accept: "application/json" },
      body: JSON.stringify({ graph: doc }),
    });
  } catch {
    return { error: UNAVAILABLE };
  }

  if (!response.ok) {
    return { error: await readError(response) };
  }
  return { data: (await response.json()) as AgentAdviseResponse };
}

/** Exports the agent graph. A 200 response is returned as a ZIP blob; any other status returns structured diagnostics. */
export async function exportAgentAssembly(doc: AgentDocument): Promise<AgentExportResult> {
  let response: Response;
  try {
    response = await fetch("/api/assembly/agent/export", {
      method: "POST",
      headers: { "Content-Type": "application/json", Accept: "application/zip, application/json" },
      body: JSON.stringify({ graph: doc }),
    });
  } catch {
    return {
      error: { error: "network_error", message: "The export request could not reach the server. Try again." },
    };
  }

  if (!response.ok) {
    return { error: await readError(response) };
  }

  const disposition = response.headers.get("Content-Disposition") ?? "";
  const match = /filename="?([^";]+)"?/.exec(disposition);
  return {
    blob: await response.blob(),
    filename: match?.[1] ?? AGENT_EXPORT_FILENAME,
  };
}
