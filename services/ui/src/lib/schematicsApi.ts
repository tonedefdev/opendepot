/**
 * Typed client for the OpenDepot Schematic endpoints under /opendepot/ui/v1/schematics.
 *
 * Browser components call the same-origin BFF routes (SCHEMATICS_BROWSER_BASE). Server
 * components and Route Handlers pass UPSTREAM_SCHEMATICS_BASE together with the session token.
 */

const serverHost = process.env.OPENDEPOT_SERVER_HOST ?? "localhost:80";
const SERVER_BASE_URL = (
  process.env.OPENDEPOT_SERVER_URL ?? `http://${serverHost}`
).replace(/\/$/, "");

export const SCHEMATICS_BROWSER_BASE = "/api/schematics";
export const UPSTREAM_SCHEMATICS_BASE = `${SERVER_BASE_URL}/opendepot/ui/v1/schematics`;

export const SCHEMATIC_SCHEMA_VERSION = "opendepot.schematic.v1";
export const SCHEMATIC_BUILTIN_LABEL = "opendepot.defdev.io/builtin";

export type SchematicAssemblyKind = "Tofu" | "Agent";
export type SchematicOriginSource = "Builtin" | "Import" | "Duplicate" | "Canvas";
export type SchematicReferenceState =
  | "Available"
  | "Missing"
  | "Yanked"
  | "Blocked"
  | "Hidden"
  | "Placeholder";
export type SchematicWriteDenialReason =
  | "disabled"
  | "anonymous"
  | "binding_readonly"
  | "namespace_not_allowed";

export interface SchematicObjectMeta {
  name: string;
  namespace: string;
  resourceVersion?: string;
  labels?: Record<string, string>;
  creationTimestamp?: string;
}

export interface SchematicOrigin {
  source: SchematicOriginSource;
  sourceNamespace?: string;
  sourceName?: string;
  importedAt?: string;
}

export interface SchematicSpec {
  assemblyKind: SchematicAssemblyKind;
  schemaVersion: typeof SCHEMATIC_SCHEMA_VERSION;
  displayName: string;
  description?: string;
  tags?: string[];
  /** Raw assembly document. Tofu documents use assembly.export.v1; Agent documents use the agent graph shape. */
  document: unknown;
  tutorial?: boolean;
  origin?: SchematicOrigin;
}

export interface SchematicReference {
  kind: string;
  namespace?: string;
  name?: string;
  version?: string;
  state: SchematicReferenceState;
}

export interface SchematicDiagnostic {
  code: string;
  message: string;
  path?: string;
}

export interface SchematicCondition {
  type: string;
  status: "True" | "False" | "Unknown";
  reason?: string;
  message?: string;
  lastTransitionTime?: string;
}

export interface SchematicStatus {
  valid: boolean;
  diagnostics?: SchematicDiagnostic[];
  references?: SchematicReference[];
  conditions?: SchematicCondition[];
}

export interface Schematic {
  apiVersion?: string;
  kind?: string;
  metadata: SchematicObjectMeta;
  spec: SchematicSpec;
  status?: SchematicStatus;
}

export interface SchematicListResponse {
  items: Schematic[];
}

export interface SchematicPermissions {
  canWrite: boolean;
  writableNamespaces: string[];
  reason?: SchematicWriteDenialReason;
}

/** Fail-closed fallback: write actions stay hidden until the server confirms access. */
export const READ_ONLY_PERMISSIONS: SchematicPermissions = {
  canWrite: false,
  writableNamespaces: [],
  reason: "anonymous",
};

export interface SchematicListFilters {
  kind?: SchematicAssemblyKind;
  tag?: string;
  namespace?: string;
}

export interface SchematicBundle {
  apiVersion: string;
  kind: string;
  metadata: {
    name: string;
    displayName: string;
    description?: string;
    tags?: string[];
    exportedAt: string;
    exportedFrom: { host: string; namespace: string; name: string };
  };
  assemblyKind: SchematicAssemblyKind;
  schemaVersion: string;
  tutorial?: boolean;
  document: unknown;
  digest: string;
}

export interface SchematicNamespaceCandidates {
  namespaces: string[];
  references: SchematicReference[];
}

/** Structured error body returned by the server for every failed Schematic request. */
export interface SchematicErrorBody {
  code: string;
  reason?: string;
  message?: string;
  diagnostics?: SchematicDiagnostic[];
  candidates?: SchematicNamespaceCandidates;
}

export class SchematicsApiError extends Error {
  readonly status: number;
  readonly body: SchematicErrorBody;

  constructor(status: number, body: SchematicErrorBody) {
    super(body.message ?? body.code);
    this.name = "SchematicsApiError";
    this.status = status;
    this.body = body;
  }
}

export interface SchematicsRequestOptions {
  /** Session token. Only sent when the request goes to the upstream server. */
  token?: string;
  /** Base URL. Defaults to the same-origin BFF base. */
  base?: string;
}

export interface CreateSchematicInput {
  metadata: { name: string; namespace: string; resourceVersion?: string };
  spec: SchematicSpec;
}

export interface ImportSchematicInput {
  bundle: SchematicBundle;
  namespaceRemap?: Record<string, string>;
}

export interface DuplicateSchematicInput {
  targetNamespace: string;
  name?: string;
}

function buildHeaders(token: string | undefined, hasBody: boolean): Record<string, string> {
  const headers: Record<string, string> = { Accept: "application/json" };
  if (hasBody) {
    headers["Content-Type"] = "application/json";
  }
  if (token) {
    headers["Authorization"] = `Bearer ${token}`;
  }
  return headers;
}

async function parseError(response: Response): Promise<SchematicsApiError> {
  let body: SchematicErrorBody = { code: "unknown_error", message: response.statusText || "Request failed" };
  try {
    const parsed: unknown = await response.json();
    if (parsed && typeof parsed === "object" && "code" in parsed && typeof parsed.code === "string") {
      body = parsed as SchematicErrorBody;
    }
  } catch {
    // Non-JSON error bodies keep the generic message above.
  }
  return new SchematicsApiError(response.status, body);
}

async function requestJSON<T>(
  method: string,
  url: string,
  options: SchematicsRequestOptions,
  payload?: unknown,
): Promise<T> {
  const response = await fetch(url, {
    method,
    headers: buildHeaders(options.token, payload !== undefined),
    body: payload === undefined ? undefined : JSON.stringify(payload),
    cache: "no-store",
  });
  if (!response.ok) {
    throw await parseError(response);
  }
  return (await response.json()) as T;
}

function base(options: SchematicsRequestOptions): string {
  return (options.base ?? SCHEMATICS_BROWSER_BASE).replace(/\/$/, "");
}

function segment(value: string): string {
  return encodeURIComponent(value);
}

export function buildListQuery(filters: SchematicListFilters): string {
  const params = new URLSearchParams();
  if (filters.kind) params.set("kind", filters.kind);
  if (filters.tag) params.set("tag", filters.tag);
  if (filters.namespace) params.set("namespace", filters.namespace);
  const query = params.toString();
  return query ? `?${query}` : "";
}

export async function listSchematics(
  filters: SchematicListFilters = {},
  options: SchematicsRequestOptions = {},
): Promise<Schematic[]> {
  const body = await requestJSON<SchematicListResponse>(
    "GET",
    `${base(options)}${buildListQuery(filters)}`,
    options,
  );
  return body.items;
}

export function getSchematicPermissions(options: SchematicsRequestOptions = {}): Promise<SchematicPermissions> {
  return requestJSON<SchematicPermissions>("GET", `${base(options)}/permissions`, options);
}

export function getSchematic(
  namespace: string,
  name: string,
  options: SchematicsRequestOptions = {},
): Promise<Schematic> {
  return requestJSON<Schematic>("GET", `${base(options)}/${segment(namespace)}/${segment(name)}`, options);
}

/** Returns the portable bundle as a Blob plus the filename suggested by the server. */
export async function exportSchematicBundle(
  namespace: string,
  name: string,
  options: SchematicsRequestOptions = {},
): Promise<{ blob: Blob; filename: string }> {
  const response = await fetch(`${base(options)}/${segment(namespace)}/${segment(name)}/export`, {
    method: "GET",
    headers: buildHeaders(options.token, false),
    cache: "no-store",
  });
  if (!response.ok) {
    throw await parseError(response);
  }
  const disposition = response.headers.get("Content-Disposition") ?? "";
  const match = /filename="([^"]+)"/.exec(disposition);
  const filename = match?.[1] ?? `${name}.schematic.json`;
  return { blob: await response.blob(), filename };
}

export function createSchematic(
  namespace: string,
  input: CreateSchematicInput,
  options: SchematicsRequestOptions = {},
): Promise<Schematic> {
  return requestJSON<Schematic>("POST", `${base(options)}/${segment(namespace)}`, options, input);
}

export function updateSchematic(
  namespace: string,
  name: string,
  input: CreateSchematicInput,
  options: SchematicsRequestOptions = {},
): Promise<Schematic> {
  return requestJSON<Schematic>("PUT", `${base(options)}/${segment(namespace)}/${segment(name)}`, options, input);
}

export async function deleteSchematic(
  namespace: string,
  name: string,
  options: SchematicsRequestOptions = {},
): Promise<void> {
  const response = await fetch(`${base(options)}/${segment(namespace)}/${segment(name)}`, {
    method: "DELETE",
    headers: buildHeaders(options.token, false),
    cache: "no-store",
  });
  if (!response.ok) {
    throw await parseError(response);
  }
}

export function importSchematicBundle(
  namespace: string,
  input: ImportSchematicInput,
  options: SchematicsRequestOptions = {},
): Promise<Schematic> {
  return requestJSON<Schematic>("POST", `${base(options)}/${segment(namespace)}/import`, options, input);
}

export function duplicateSchematic(
  namespace: string,
  name: string,
  input: DuplicateSchematicInput,
  options: SchematicsRequestOptions = {},
): Promise<Schematic> {
  return requestJSON<Schematic>(
    "POST",
    `${base(options)}/${segment(namespace)}/${segment(name)}/duplicate`,
    options,
    input,
  );
}

/** Returns true when the Schematic is shipped with the server and cannot be modified or deleted. */
export function isBuiltinSchematic(schematic: Schematic): boolean {
  return schematic.metadata.labels?.[SCHEMATIC_BUILTIN_LABEL] === "true"
    || schematic.spec.origin?.source === "Builtin";
}

/** Converts any failure from the client into a message suitable for an Alert. */
export function describeSchematicError(error: unknown): string {
  if (error instanceof SchematicsApiError) {
    return error.body.message ?? error.body.code;
  }
  return error instanceof Error ? error.message : "Request failed";
}
