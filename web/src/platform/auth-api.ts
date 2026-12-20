import { updateAddress } from "./navigation";
import { logoutBrowserActor } from "./browser-actor";
import { browserExpectedContext } from "./web-base";
import {
  APITokenListResponseSchema,
  AuthLoginResponseSchema,
  AuthPasskeySchema,
  AuthStatusSchema,
  CreateAPITokenResponseSchema,
  PairCreateResponseSchema,
  PasskeyListResponseSchema,
  RecoveryCodesResponseSchema,
  RevokeOthersResponseSchema,
  SessionListResponseSchema,
  StepUpFinishResponseSchema,
  WebAuthnAssertionOptionsSchema,
  WebAuthnCreationOptionsSchema,
  type AuthLoginResponse,
  type AuthPasskey,
  type AuthStatus,
  type CreateAPITokenResponse,
  type PairCreateResponse,
  type SetupPasskeyFinishResponse,
} from "../contracts/auth-schemas";
import {
  authRequest,
  passkeyAttestationBody,
  registerPasskeyAt,
  storeAuthKey,
  VoidSchema,
} from "./auth-request";
import {
  createPasskey,
  defaultDeviceLabel,
  getPasskeyAssertion,
} from "./webauthn";

// Consumes `#setup=` or `#code=` from the URL hash and immediately removes it
// from the address bar and history without sending it to the server.
export function consumeAuthFragment(prefix: "#setup=" | "#code="): string {
  const hash = location.hash;
  if (!hash.startsWith(prefix)) return "";
  updateAddress(location.pathname + location.search);
  try {
    return decodeURIComponent(hash.slice(prefix.length)).trim();
  } catch {
    return "";
  }
}

let lastAuthStatus: AuthStatus | null = null;

export function cachedAuthStatus(): AuthStatus | null {
  return lastAuthStatus;
}

export async function fetchAuthStatus(
  signal?: AbortSignal,
): Promise<AuthStatus> {
  const status = await authRequest("/auth/status", AuthStatusSchema, {
    signal,
  });
  lastAuthStatus = status;
  return status;
}

export async function setupWithPassword(
  password: string,
  code = "",
): Promise<AuthLoginResponse> {
  const result = await authRequest(
    "/auth/setup/password",
    AuthLoginResponseSchema,
    {
      method: "POST",
      body: {
        password,
        ...(code ? { code } : {}),
        deviceName: defaultDeviceLabel(),
      },
    },
  );
  storeAuthKey("token", result.sessionToken);
  return result;
}

export function setupWithPasskey(
  passkeyName: string,
  code = "",
): Promise<SetupPasskeyFinishResponse> {
  return registerPasskeyAt(
    "/auth/setup/passkey/begin",
    "/auth/setup/passkey/finish",
    passkeyName,
    code ? { code } : {},
  );
}

export async function upgradeWithPassword(
  password: string,
): Promise<AuthLoginResponse> {
  const result = await authRequest(
    "/auth/upgrade/password",
    AuthLoginResponseSchema,
    {
      authenticated: true,
      method: "POST",
      body: { password, deviceName: defaultDeviceLabel() },
    },
  );
  storeAuthKey("token", result.sessionToken);
  return result;
}

export function upgradeWithPasskey(
  passkeyName: string,
): Promise<SetupPasskeyFinishResponse> {
  return registerPasskeyAt(
    "/auth/upgrade/passkey/begin",
    "/auth/upgrade/passkey/finish",
    passkeyName,
    {},
    true,
  );
}

export async function loginWithPassword(
  password: string,
): Promise<AuthLoginResponse> {
  const result = await authRequest(
    "/auth/login/password",
    AuthLoginResponseSchema,
    {
      method: "POST",
      body: { password, deviceName: defaultDeviceLabel() },
    },
  );
  storeAuthKey("token", result.sessionToken);
  return result;
}

export async function loginWithPasskey(): Promise<AuthLoginResponse> {
  const assertionOptions = await authRequest(
    "/auth/login/begin",
    WebAuthnAssertionOptionsSchema,
    { method: "POST" },
  );
  const assertion = await getPasskeyAssertion(assertionOptions);
  const result = await authRequest(
    "/auth/login/finish",
    AuthLoginResponseSchema,
    {
      method: "POST",
      body: {
        challengeId: assertionOptions.challengeId,
        credentialId: assertion.credentialId,
        clientDataJson: assertion.clientDataJson,
        authenticatorData: assertion.authenticatorData,
        signature: assertion.signature,
        deviceName: defaultDeviceLabel(),
      },
    },
  );
  storeAuthKey("token", result.sessionToken);
  return result;
}

export async function pairDeviceWithPasskey(
  code: string,
  passkeyName: string,
): Promise<AuthLoginResponse> {
  const creationOptions = await authRequest(
    "/auth/pair/begin",
    WebAuthnCreationOptionsSchema,
    { method: "POST", body: { code } },
  );
  const attested = await createPasskey(creationOptions);
  const result = await authRequest(
    "/auth/pair/finish",
    AuthLoginResponseSchema,
    {
      method: "POST",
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

export async function loginWithRecoveryCode(
  code: string,
): Promise<AuthLoginResponse> {
  const result = await authRequest("/auth/recovery", AuthLoginResponseSchema, {
    method: "POST",
    body: { code, deviceName: defaultDeviceLabel() },
  });
  storeAuthKey("token", result.sessionToken);
  return result;
}

let cachedStepUpToken = "";
let cachedStepUpExpires = 0;

export function clearCachedStepUp() {
  cachedStepUpToken = "";
  cachedStepUpExpires = 0;
}

export function hasValidCachedStepUp(): boolean {
  return Boolean(
    cachedStepUpToken && Date.now() + 15_000 < cachedStepUpExpires,
  );
}

export async function stepUpWithPassword(password: string): Promise<string> {
  const finished = await authRequest(
    "/auth/step-up/password",
    StepUpFinishResponseSchema,
    {
      method: "POST",
      authenticated: true,
      body: { password },
    },
  );
  cachedStepUpToken = finished.stepUpToken;
  cachedStepUpExpires = Date.parse(finished.expiresAt);
  return cachedStepUpToken;
}

export async function obtainPasskeyStepUpToken(): Promise<string> {
  if (hasValidCachedStepUp()) {
    return cachedStepUpToken;
  }
  const assertionOptions = await authRequest(
    "/auth/step-up/begin",
    WebAuthnAssertionOptionsSchema,
    { method: "POST", authenticated: true },
  );
  const assertion = await getPasskeyAssertion(assertionOptions);
  const finished = await authRequest(
    "/auth/step-up/finish",
    StepUpFinishResponseSchema,
    {
      method: "POST",
      authenticated: true,
      body: {
        challengeId: assertionOptions.challengeId,
        credentialId: assertion.credentialId,
        clientDataJson: assertion.clientDataJson,
        authenticatorData: assertion.authenticatorData,
        signature: assertion.signature,
      },
    },
  );
  cachedStepUpToken = finished.stepUpToken;
  cachedStepUpExpires = Date.parse(finished.expiresAt);
  return cachedStepUpToken;
}

async function ensureStepUpToken(explicitToken?: string): Promise<string> {
  if (explicitToken) return explicitToken;
  return obtainPasskeyStepUpToken();
}

export async function setPassword(
  password: string,
  explicitStepUp?: string,
): Promise<void> {
  const stepUpToken = await ensureStepUpToken(explicitStepUp);
  await authRequest("/auth/password", VoidSchema, {
    method: "POST",
    authenticated: true,
    stepUpToken,
    body: { password },
  });
}

export async function removePassword(explicitStepUp?: string): Promise<void> {
  const stepUpToken = await ensureStepUpToken(explicitStepUp);
  await authRequest("/auth/password", VoidSchema, {
    method: "DELETE",
    authenticated: true,
    stepUpToken,
  });
}

export async function logoutCurrentSession(): Promise<void> {
  try {
    await authRequest("/auth/logout", VoidSchema, {
      method: "POST",
      authenticated: true,
    });
  } finally {
    clearCachedStepUp();
    storeAuthKey("token", null);
    storeAuthKey("connected", null);
    window.dispatchEvent(new Event("webmux:auth"));
  }
}

// The ordinary managed gateway intentionally disables per-worker credential
// administration. Sign-out is a distinct cookie-authenticated gateway action.
export async function logoutManagedBrowserSession(): Promise<void> {
  if (!browserExpectedContext())
    throw new Error("Managed session is unavailable");
  await authRequest("/auth/logout", VoidSchema, {
    method: "POST",
    authenticated: true,
  });
  clearCachedStepUp();
  logoutBrowserActor();
}

export function listPasskeys() {
  return authRequest("/auth/passkeys", PasskeyListResponseSchema, {
    authenticated: true,
  });
}

export async function addPasskey(
  name: string,
  explicitStepUp?: string,
): Promise<AuthPasskey> {
  const stepUpToken = await ensureStepUpToken(explicitStepUp);
  const creationOptions = await authRequest(
    "/auth/passkeys/begin",
    WebAuthnCreationOptionsSchema,
    { method: "POST", authenticated: true, stepUpToken },
  );
  const attested = await createPasskey(creationOptions);
  return authRequest("/auth/passkeys/finish", AuthPasskeySchema, {
    method: "POST",
    authenticated: true,
    stepUpToken,
    body: passkeyAttestationBody(creationOptions.challengeId, name, attested),
  });
}

export async function deletePasskey(
  id: string,
  explicitStepUp?: string,
): Promise<void> {
  const stepUpToken = await ensureStepUpToken(explicitStepUp);
  await authRequest(`/auth/passkeys/${encodeURIComponent(id)}`, VoidSchema, {
    method: "DELETE",
    authenticated: true,
    stepUpToken,
  });
}

export async function createPairingCode(
  targetUrl = "",
  explicitStepUp?: string,
): Promise<PairCreateResponse> {
  const stepUpToken = await ensureStepUpToken(explicitStepUp);
  return authRequest("/auth/pair/create", PairCreateResponseSchema, {
    method: "POST",
    authenticated: true,
    stepUpToken,
    body: targetUrl ? { targetUrl } : {},
  });
}

export function listAuthSessions() {
  return authRequest("/auth/sessions", SessionListResponseSchema, {
    authenticated: true,
  });
}

export function revokeAuthSession(id: string) {
  return authRequest(`/auth/sessions/${encodeURIComponent(id)}`, VoidSchema, {
    method: "DELETE",
    authenticated: true,
  });
}

export function revokeOtherAuthSessions() {
  return authRequest(
    "/auth/sessions/revoke-others",
    RevokeOthersResponseSchema,
    { method: "POST", authenticated: true },
  );
}

export function listAPITokens() {
  return authRequest("/auth/tokens", APITokenListResponseSchema, {
    authenticated: true,
  });
}

export async function createAPIToken(
  name: string,
  expiresDays: number,
  explicitStepUp?: string,
): Promise<CreateAPITokenResponse> {
  const stepUpToken = await ensureStepUpToken(explicitStepUp);
  return authRequest("/auth/tokens", CreateAPITokenResponseSchema, {
    method: "POST",
    authenticated: true,
    stepUpToken,
    body: { name, expiresDays },
  });
}

export function revokeAPIToken(id: string) {
  return authRequest(`/auth/tokens/${encodeURIComponent(id)}`, VoidSchema, {
    method: "DELETE",
    authenticated: true,
  });
}

export async function regenerateRecoveryCodes(
  explicitStepUp?: string,
): Promise<string[]> {
  const stepUpToken = await ensureStepUpToken(explicitStepUp);
  const res = await authRequest(
    "/auth/recovery-codes/regenerate",
    RecoveryCodesResponseSchema,
    { method: "POST", authenticated: true, stepUpToken },
  );
  return res.recoveryCodes;
}
