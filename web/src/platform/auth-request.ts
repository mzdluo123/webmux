import { z } from "zod";
import {
  SetupPasskeyFinishResponseSchema,
  WebAuthnCreationOptionsSchema,
  type SetupPasskeyFinishResponse,
} from "../contracts/auth-schemas";
import { ErrorSchema } from "../contracts/schemas";
import { APIError, store } from "./api";
import { checkFrontendBuildResponse } from "./build-version";
import { authenticationHeaders } from "./relay-auth";
import { activeHostInheritsAuth, storeRoot } from "./storage";
import { currentTransport, primaryBrowserTransport } from "./transport";
import {
  createPasskey,
  defaultDeviceLabel,
  type PasskeyRegistrationPayload,
} from "./webauthn";

export const VoidSchema = z.undefined();

export function storeAuthKey(key: string, value: string | null): void {
  if (activeHostInheritsAuth()) storeRoot(key, value);
  else store(key, value);
}

export async function authRequest<T extends z.ZodType>(
  path: string,
  schema: T,
  options: {
    method?: string;
    body?: unknown;
    authenticated?: boolean;
    stepUpToken?: string;
    signal?: AbortSignal;
  } = {},
): Promise<z.output<T>> {
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
  };
  if (options.authenticated) {
    Object.assign(headers, authenticationHeaders());
  }
  if (options.stepUpToken) {
    headers["X-WebMux-Step-Up"] = options.stepUpToken;
  }
  const transport = activeHostInheritsAuth()
    ? primaryBrowserTransport()
    : currentTransport();
  const response = await transport.fetch(path, {
    method: options.method ?? "GET",
    signal: options.signal,
    headers,
    body: options.body === undefined ? undefined : JSON.stringify(options.body),
  });
  checkFrontendBuildResponse(response, () => transport.origin);
  if (!response.ok) {
    const raw = await response.json().catch(() => null);
    const parsed = ErrorSchema.safeParse(raw);
    if (options.authenticated && response.status === 401) {
      window.dispatchEvent(new Event("webmux:auth"));
    }
    throw parsed.success
      ? new APIError(
          response.status,
          parsed.data.error,
          parsed.data.reason,
          parsed.data.notPersisted,
          raw,
        )
      : new APIError(response.status, response.statusText);
  }
  return schema.parse(
    response.status === 204 ? undefined : await response.json(),
  );
}

export function passkeyAttestationBody(
  challengeId: string,
  name: string,
  attested: PasskeyRegistrationPayload,
  extra: Record<string, string> = {},
) {
  return {
    ...extra,
    challengeId,
    name,
    clientDataJson: attested.clientDataJson,
    attestationObject: attested.attestationObject,
    transports: attested.transports,
  };
}

export async function registerPasskeyAt(
  beginPath: string,
  finishPath: string,
  passkeyName: string,
  beginBody: Record<string, string> = {},
  authenticated = false,
): Promise<SetupPasskeyFinishResponse> {
  const creationOptions = await authRequest(
    beginPath,
    WebAuthnCreationOptionsSchema,
    { method: "POST", body: beginBody, authenticated },
  );
  const attested = await createPasskey(creationOptions);
  const result = await authRequest(
    finishPath,
    SetupPasskeyFinishResponseSchema,
    {
      method: "POST",
      authenticated,
      body: passkeyAttestationBody(
        creationOptions.challengeId,
        passkeyName,
        attested,
        { deviceName: defaultDeviceLabel() },
      ),
    },
  );
  storeAuthKey("token", result.sessionToken);
  return result;
}
