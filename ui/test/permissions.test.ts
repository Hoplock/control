// Control's permissions, as the console knows them, are the server's (0073):
// a host's screen names one of them, and the shell refuses one that is not.

import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { isPermission, PERMISSIONS } from "../src/api/permissions";
import { root } from "./source";

const table = JSON.parse(readFileSync(join(root, "test", "north-routes.json"), "utf8")) as {
  routes: { permission: string }[];
  roles: Record<string, string[]>;
};

describe("Control's permissions", () => {
  it("are the server's: every one the administrator holds, and no other", () => {
    expect([...PERMISSIONS].sort()).toEqual([...(table.roles.admin ?? [])].sort());
  });
  it("cover every permission a route of the server's names", () => {
    for (const r of table.routes) if (r.permission) expect(isPermission(r.permission), r.permission).toBe(true);
  });
  it("refuse anything else", () => {
    for (const v of ["", "grant", "grant:*", "Grant:read", "approvals:read", 1, null, undefined]) expect(isPermission(v)).toBe(false);
  });
});
