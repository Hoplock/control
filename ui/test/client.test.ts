import { describe, expect, it } from "vitest";
import { ApiClient, type Fetch } from "../src/api/client";
import { ROUTES, wildcards } from "../src/api/routes";

function respond(status: number, body?: unknown): Fetch {
  return async () => new Response(body === undefined ? null : JSON.stringify(body), { status });
}

describe("the API client (M2, M11)", () => {
  it("calls only the routes it names, each under /api/v1/", () => {
    for (const [name, r] of Object.entries(ROUTES)) {
      expect(r.pattern.startsWith("/api/v1/"), name).toBe(true);
      expect(r.pattern.startsWith("/api/v1/hosts/"), name).toBe(false);
    }
    expect(ApiClient.url("instance", { params: { tenant: "a b" } })).toBe("/api/v1/tenants/a%20b/instance");
    expect(wildcards(ROUTES.federatedStart.pattern)).toEqual(["connector"]);
    expect(() => ApiClient.url("instance")).toThrow();
  });

  it("sends the call as the route's method with the session cookie and no other credential", async () => {
    let seen: RequestInit | undefined;
    const api = new ApiClient(async (_, init) => {
      seen = init;
      return new Response(null, { status: 204 });
    });
    await api.call("endSession");
    expect(seen?.method).toBe("DELETE");
    expect(seen?.credentials).toBe("same-origin");
    expect(JSON.stringify(seen?.headers)).not.toMatch(/authorization/i);
  });

  it("keeps a refusal and an outage apart", async () => {
    const refused = await new ApiClient(respond(403, { code: "forbidden", correlation_id: "c" })).call("session");
    expect(refused).toMatchObject({ kind: "refused", status: 403, error: { code: "forbidden" } });
    const outage = await new ApiClient(respond(503, { code: "unavailable" })).call("session");
    expect(outage.kind).toBe("outage");
    const unreadable = await new ApiClient(respond(502)).call("session");
    expect(unreadable).toMatchObject({ kind: "outage", error: { code: "internal" } });
    const down = await new ApiClient(async () => {
      throw new TypeError("failed to fetch");
    }).call("session");
    expect(down).toMatchObject({ kind: "outage", status: 0, error: { code: "network" } });
  });

  it("signs the operator out on an unauthenticated answer, except where it is a failed sign-in", async () => {
    let out = 0;
    const api = new ApiClient(respond(401, { code: "unauthenticated" }), () => out++);
    await api.call("session");
    expect(out).toBe(1);
    await api.call("localLogin", { body: {} });
    expect(out).toBe(1);
  });
});

describe("a call declares the north-bound version it reads only when its caller does (M19, 0075)", () => {
  const HOST = "hoplock/enterprise";
  type Seen = { url: string; init: RequestInit };
  const header = (init: RequestInit, name: string) => new Headers(init.headers).get(name);

  /** A client over a fetch that records what it was sent and answers `answer`. */
  function recording(answer: () => Response = () => new Response("{}", { status: 200 })) {
    const seen: Seen[] = [];
    const api = new ApiClient(async (url, init) => {
      seen.push({ url, init });
      return answer();
    });
    return { api, seen };
  }

  // The four ways a call leaves the client: a route of Control's by name, a
  // host's tenant route, a host's cross-tenant read (M24), and a file.
  const ways: [string, (api: ApiClient, apiVersion?: number) => Promise<unknown>][] = [
    ["call", (api, apiVersion) => api.call("reports", { params: { tenant: "default" }, apiVersion })],
    ["hostCall, a tenant route", (api, apiVersion) => api.hostCall(HOST, { kind: "tenant", tenant: "default" }, "POST", "approvals", { body: {}, apiVersion })],
    ["hostCall, a cross-tenant read", (api, apiVersion) => api.hostCall(HOST, { kind: "crossTenant" }, "GET", "reports/all", { apiVersion })],
    ["download", (api, apiVersion) => api.download("reportGenerate", { params: { tenant: "default" }, body: { provider: "p", report: "r" }, apiVersion })],
  ];

  it.each(ways)("%s sends Hoplock-Api-Version when declared, and only then", async (_, send) => {
    const undeclared = recording();
    await send(undeclared.api);
    const declared = recording();
    await send(declared.api, 4);

    const [before, after] = [undeclared.seen[0] as Seen, declared.seen[0] as Seen];
    expect(header(before.init, "Hoplock-Api-Version")).toBeNull();
    expect(header(after.init, "Hoplock-Api-Version")).toBe("4");
    // The header is the only difference: the same URL, method, cookie and no other credential.
    expect(after.url).toBe(before.url);
    expect(after.init.method).toBe(before.init.method);
    expect(after.init.credentials).toBe("same-origin");
    expect(after.init.body).toBe(before.init.body);
    const rest = (init: RequestInit) => [...new Headers(init.headers)].filter(([k]) => k !== "hoplock-api-version");
    expect(rest(after.init)).toEqual(rest(before.init));
    expect(JSON.stringify(after.init.headers)).not.toMatch(/authorization/i);
  });

  it.each(ways)("%s throws for a version that is not an integer of at least 1, before any request", async (_, send) => {
    for (const bad of [0, -1, 1.5, Number.NaN, Number.POSITIVE_INFINITY]) {
      const { api, seen } = recording();
      await expect(send(api, bad), String(bad)).rejects.toThrow(/not an API version/);
      expect(seen, String(bad)).toEqual([]);
    }
  });

  it.each(ways)("%s answers a version outside the server's range as a refusal, and does not sign the operator out", async (_, send) => {
    let out = 0;
    const api = new ApiClient(
      async () =>
        new Response(
          JSON.stringify({ code: "api_version_unsupported", correlation_id: "c", parameters: { declared: "99", min: 1, max: 9 } }),
          { status: 400, headers: { "Hoplock-Api-Version": "9" } },
        ),
      () => out++,
    );
    expect(await send(api, 99)).toMatchObject({ kind: "refused", status: 400, error: { code: "api_version_unsupported", parameters: { min: 1, max: 9 } } });
    expect(out).toBe(0);
  });
});
