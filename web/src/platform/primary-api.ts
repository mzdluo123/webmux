import { resolveWorktreeUpstream } from "./worktree-upstream";
import { z } from "zod";
import { ErrorSchema } from "../contracts/schemas";
import { RelayAuthReasonSchema } from "../contracts/relay-schemas";
import {
  authenticationHeaders,
  clearRelayAuth,
  relayAuthRevision,
  relayAuthStatus,
} from "./relay-auth";
import { recordApiTiming } from "./perf";
import { checkFrontendBuildResponse } from "./build-version";
import {
  hostBrowserTransport,
  primaryBrowserTransport,
  type ClientTransport,
} from "./transport";

export class APIError extends Error {
  constructor(
    public status: number,
    message: string,
    // Machine-readable cause some endpoints add, such as push 409 reasons.
    public reason?: string,
    // Emergency tunnel shutdown can succeed even when its disk write fails.
    public notPersisted?: boolean,
    // The parsed error body, for endpoints whose 409 carries choices (such
    // as hybrid recovery candidates); validate it before use.
    public body?: unknown,
  ) {
    super(message);
  }
}

export function responseError(
  status: number,
  body: unknown,
  fallback: string,
  authRevision: number,
  options: { ignoreAuthEvent?: boolean } = {},
) {
  const detail = ErrorSchema.safeParse(body);
  const relay = z
    .object({ relay: z.literal(true), reason: RelayAuthReasonSchema })
    .safeParse(body);
  if (
    !options.ignoreAuthEvent &&
    authRevision === relayAuthRevision() &&
    (status === 401 || (status === 503 && relay.success))
  ) {
    const auth = relayAuthStatus();
    if (auth.relay && (auth.authenticated || auth.reason === "reconnecting"))
      clearRelayAuth(relay.success ? relay.data.reason : "reconnecting");
    window.dispatchEvent(new Event("webmux:auth"));
  }
  return detail.success
    ? new APIError(
        status,
        detail.data.error,
        detail.data.reason,
        detail.data.notPersisted,
        body,
      )
    : new APIError(status, fallback, undefined, undefined, body);
}

export async function requestWithTransport(
  transport: ClientTransport,
  path: string,
  method = "GET",
  body?: unknown,
  signal?: AbortSignal,
  options: { ignoreAuthEvent?: boolean } = {},
): Promise<Response> {
  const authRevision = relayAuthRevision();
  const started = performance.now();
  const response = await transport.fetch(path, {
    method,
    signal,
    headers: {
      ...authenticationHeaders(),
      "Content-Type": "application/json",
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  checkFrontendBuildResponse(response, () => transport.origin);
  recordApiTiming(
    method,
    path,
    performance.now() - started,
    response.status,
    response.headers.get("Server-Timing"),
  );
  if (!response.ok)
    throw responseError(
      response.status,
      await response.json().catch(() => null),
      response.statusText,
      authRevision,
      options,
    );
  return response;
}

export async function requestJson<T extends z.ZodType>(
  send: (payload: unknown) => Promise<Response>,
  schema: T,
  body?: unknown,
  signal?: AbortSignal,
  bodySchema?: z.ZodType,
  retryNetwork = false,
): Promise<z.output<T>> {
  let payload = bodySchema ? bodySchema.parse(body) : body;
  for (;;) {
    try {
      const response = await send(payload);
      return schema.parse(
        response.status === 204 ? undefined : await response.json(),
      );
    } catch (error) {
      if (retryNetwork && error instanceof TypeError) {
        retryNetwork = false;
        continue;
      }
      if (!(error instanceof APIError) || error.status !== 409) throw error;
      const next = await resolveWorktreeUpstream(error.body, payload, signal);
      if (next === undefined) throw error;
      payload = bodySchema ? bodySchema.parse(next) : next;
    }
  }
}

/** Calls an API endpoint pinned to the primary entry origin (ignoring active host basePath). */
export async function primaryApi<T extends z.ZodType>(
  path: string,
  schema: T,
  method = "GET",
  body?: unknown,
  signal?: AbortSignal,
  bodySchema?: z.ZodType,
): Promise<z.output<T>> {
  const payload = bodySchema ? bodySchema.parse(body) : body;
  const response = await requestWithTransport(
    primaryBrowserTransport(),
    path,
    method,
    payload,
    signal,
  );
  return schema.parse(
    response.status === 204 ? undefined : await response.json(),
  );
}

/** Calls an API endpoint targeting one specific host baseUrl (empty/null for primary). */
export async function hostApi<T extends z.ZodType>(
  baseUrl: string | null,
  path: string,
  schema: T,
  method = "GET",
  body?: unknown,
  signal?: AbortSignal,
  options: { bodySchema?: z.ZodType; ignoreAuthEvent?: boolean } = {},
): Promise<z.output<T>> {
  const transport = hostBrowserTransport(baseUrl);
  return requestJson(
    (payload) =>
      requestWithTransport(transport, path, method, payload, signal, options),
    schema,
    body,
    signal,
    options.bodySchema,
  );
}
