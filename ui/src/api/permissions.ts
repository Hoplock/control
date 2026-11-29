// EVERY PERMISSION CONTROL DEFINES (PLAN M2, M15; internal/identity's
// AllPermissions).
//
// The console holds no privilege and asks for none: it reads the session's
// permissions to decide what to offer, and a host's screen names one of these
// for the operators it is offered to (0073), as a host's route names one
// (M15). A host names no permission of its own, so an entry of a host's
// manifest naming one that is not here is refused. test/permissions.test.ts
// holds this list to the server's, through the route table the server writes
// for the console (test/north-routes.json: the administrator holds every
// permission).

export const PERMISSIONS = [
  "policy:read",
  "policy:write",
  "policy:publish",
  "grant:read",
  "grant:write",
  "grant:approve",
  "grant:request",
  "fleet:read",
  "fleet:write",
  "target:write",
  "identity:read",
  "identity:write",
  "ca:read",
  "ca:rotate",
  "audit:read",
  "audit:retain",
  "decision:read",
  "session:revoke",
  "access-context:push",
  "access-context:read",
  "access-context:write",
  "extension:read",
  "report:write",
  "license:read",
  "instance:read",
] as const;

export type Permission = (typeof PERMISSIONS)[number];

/** Whether a value names one of Control's permissions. */
export function isPermission(value: unknown): value is Permission {
  return typeof value === "string" && (PERMISSIONS as readonly string[]).includes(value);
}
