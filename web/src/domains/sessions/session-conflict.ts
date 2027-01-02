import { APIError } from "../../platform/api";
import {
  CreateSessionFailureSchema,
  SessionConflictSchema,
  type CreateSessionFailure,
  type SessionConflict,
} from "../../contracts/schemas";

/** The session conflict a 409 carries, or undefined for any other failure. */
export function sessionConflict(err: unknown): SessionConflict | undefined {
  if (!(err instanceof APIError) || err.status !== 409) return undefined;
  const conflict = SessionConflictSchema.safeParse(err.body);
  return conflict.success ? conflict.data : undefined;
}

/** The failed step a create reports, with what it left behind. */
export function createFailure(err: unknown): CreateSessionFailure | undefined {
  if (!(err instanceof APIError)) return undefined;
  return CreateSessionFailureSchema.safeParse(err.body).data;
}

export function isDirectoryNotFoundError(err: unknown): boolean {
  return (
    err instanceof APIError &&
    err.status === 400 &&
    err.message.startsWith("directory:") &&
    err.message.includes("no such file or directory")
  );
}
