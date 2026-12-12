# Hoplock Control — Implementation Plan

> Status: living document. This is the single source of architectural truth for
> the **Hoplock Control**. Every implementation session MUST read this file and
> `docs/PROTOCOL.md` before starting work. Keep it current: if a prompt changes
> the architecture, the same PR updates this plan.
>
> The **proxy** has its own repository and its own `docs/PLAN.md`, and it owns
> the contract between the two (M1). Where this plan cites a `D`-numbered
> decision (D1–D12), that decision lives in the proxy's plan and is quoted
> here, not owned here.

---

## 1. Product summary

Hoplock Control is the **open-source control plane** for Hoplock: the Policy
Decision Point (PDP) for a fleet of Hoplock Proxy instances, and the system an
operator uses to manage infrastructure access.

Hoplock Proxy is deliberately thin: it terminates SSH, enforces a decision, and
reports what happened. Everything that makes the decision — who someone is, what
they may reach, over which route, with which channels, requests, destinations
and commands, for how long — lives here, together with everything that happens
afterwards: the audit record, the replayable session, and the answer to "why was
I denied?".

### The three repositories

| Repository | Role | Depends on |
| --- | --- | --- |
| `hoplock/proxy` | **Enforces** access. Data plane: SSH proxying, channel/command controls, port-forward policy, multi-hop relay, audit events. | nothing in this list |
| `hoplock/control` (this repo) | **Manages** access. Control plane: proxies, targets, identities, routes, policies, audit, API, console. | the proxy's API contract only |
| `hoplock/enterprise` | **Governs** access at organisational scale. Commercial extensions: approvals, compliance, retention, SIEM/SOAR, HA. | this repo (M15) |

Control never imports Enterprise, and the proxy never imports either. Hoplock
Proxy + Hoplock Control is a complete, useful, self-hosted infrastructure access
system on its own — that is a design constraint (M15), not a marketing claim.

### Two surfaces, one product

South-bound is a machine API serving proxies under hard latency constraints
(M5); north-bound is a human, CI and console API for authoring, investigating
and administering. They share a policy model and a database and nothing else —
different listeners, different authentication, different threat models (M2).

```
   identity provider                       operators, CI, GitOps
   (OIDC / SAML)                           (OIDC / API tokens)
            |                                     |
            v                                     v
     +------------------ Hoplock Control ------------------+
     |  policy engine | fleet graph | identity | grants     |
     |  audit store (append-only, hash-chained)             |
     |  ext/ <---- implemented by Hoplock Enterprise (M15)  |
     +------------------------+-----------------------------+
                              | policy + configuration (south-bound)
                              v
              Hoplock Proxy ------> Hoplock Proxy ------> target
                              ^
                              | audit events, host keys, revocation stream
```

### What one session looks like from this side

1. A proxy authenticates a user's certificate or password (+ MFA) against
   `/v1/auth/*`. This server owns the MFA conversation; the proxy only relays
   and polls.
2. The proxy calls `/v1/authorize` with the identity, the requested target,
   and connection metadata.
3. This server evaluates policy over: the identity's claims and groups, the
   target's labels, any live JIT grant, the time, the source network, and the
   fleet graph. It answers `401` or a **whole-connection policy snapshot** —
   route, channel/request/destination policy, filter policy, target credential
   method, hop direction, and optionally a cache hint.
4. It writes a **decision record** explaining exactly how it got there (M4).
5. The proxy enforces locally for the connection's lifetime and streams logs
   back to `/v1/logs/*`. Nothing on the data path asks this server anything.
6. If access is withdrawn mid-session, this server pushes a `session_kill` down
   the revocation stream the proxy is already holding open (M9).

---

## 2. Key decisions

Each decision has an ID so prompts and learnings can reference it. `M` for
management; the proxy's decisions keep their `D` numbers.

**Register.** One row per decision: what it settles, its current status, and
where it is rendered. The point is that a reader can see from here whether a
decision still says what it appears to say, without reading it
(`docs/PROTOCOL.md` §3). `Rendered in` lists the other sections of this plan
that carry the decision — §10 is the phase table, so it also says which phase
builds it. Update this table in the same PR that adds, amends, or withdraws a
decision.

| Decision | Settles | Status | Rendered in |
| --- | --- | --- | --- |
| **M1** | the contract is owned upstream and vendored read-only | live | §3, §4, §8, §11 |
| **M2** | two surfaces, two listeners, two credential types | live | §3, §4, §10 |
| **M3** | policy is data compiled into a decision program | live | §3, §5, §10 |
| **M4** | every decision is explainable, durable, addressable | live | §3, §5, §10 |
| **M5** | the decision path is stateless, bounded, cheap | live | §3, §10, §11 |
| **M6** | the fleet is a graph, not a list | amended by M17 | §3, §4, §5, §10 |
| **M7** | identity is federated and short-lived | live | §6, §10 |
| **M8** | audit is append-only and tamper-evident; retention never outruns a registered archive, and never waits on a sink | live | §3, §7, §10 |
| **M9** | revocation is fan-out with replay, and the kill switch | amended by M25 | §3, §5, §10, §11 |
| **M10** | JIT grants are policy inputs, not a bolt-on | live | §3, §5, §6, §10 |
| **M11** | `401` means deny; everything else means outage | live | §3, §4, §8 |
| **M12** | tenancy is in the schema from day one | amended by M18 | §10 |
| **M13** | tech choices (Go, Postgres, closed enum kinds) | live | §3 |
| **M14** | licensing: this repository is the open-source plane | live | §8 |
| **M15** | Enterprise extends this repository; it never forks it | amended by M27 | §3, §6, §7, §8, §10, §11 |
| **M16** | external access context is an input; its integrations are extensions | live | §3, §5, §6, §7, §10, §11 |
| **M17** | the fleet graph carries capabilities, not just reachability | live | §3, §4, §5, §10 |
| **M18** | tenancy is a request dimension, not a process constant | amended by M24 | §10, §11 |
| **M19** | a deployment has an identity and can be supervised | live | §3, §10, §11 |
| **M20** | the console is a product surface with a specified design | amended by M27 | §3, §10 |
| **M21** | the console is localisable; English is the only catalogue | live | §3, §10 |
| **M22** | a south-bound credential carries its tenant and names its proxy | live | §3, §10 |
| **M23** | Control is released as immutable tags of one module, and every phase is a release | live | §8, §10 |
| **M24** | a cross-tenant read is a route class the middleware resolves, and only a host serves one | amended by M27 | §3, §6, §10, §11 |
| **M25** | the event stream's state is in the store, and the cluster bus only wakes nodes | live | §3, §4, §5, §10, §11 |
| **M26** | every north-bound list is bounded by its caller and says where it stopped | live | §3, §7, §10 |
| **M27** | the north-bound listener is four namespaces — Control's API, a host's API, Control's console, a host's console — and no path is in two | live | §3, §10 |
| **M28** | a lock, a quarantine and the directory's deactivation are standing denials applied above the engine; an inbound action pulls only levers an operator can pull, held to the scope its handler hands over, and its unlock can lift only the lock it placed | live | §3, §5, §6, §7, §10 |
| **M29** | the wire posture of this server's own listeners is this server's to state and assert, not the ingress's to be trusted with | live | §3, §8, §9, §10 |

- **M1 — The contract is owned upstream; this repo vendors it read-only.** The
  PEP↔PDP contract is `api/control.yaml` in the Hoplock Proxy repository,
  `github.com/hoplock/proxy`. This repo keeps a pinned copy under `contract/`,
  together with the upstream commit it came from, and treats it as generated:
  nobody edits it here. A change
  starts in the Hoplock Proxy repository, lands there, and is pulled in with
  `make contract-sync`, which is also a CI check — a silently edited local copy
  is how two components stop agreeing while both test green.

  Conformance is proven, not asserted: `cmd/pdpconform` is a **black-box
  conformance suite** that drives any implementation of the contract over HTTP
  and is run in CI against both this server and Hoplock Proxy's
  `cmd/mock-control`. Running it against the mock is what keeps the suite
  honest — a suite only ever run against the implementation it was written
  beside tests agreement with itself.
- **M2 — Two surfaces, two listeners, two authentication models.** South-bound
  (proxies) and north-bound (humans, CI, GitOps) never share a port, a
  middleware chain, or a credential type. A proxy token that can reach a
  policy-authoring endpoint is privilege escalation from "can ask about
  decisions" to "can author them", and the cheapest way to guarantee it cannot
  happen is for the two never to be routable from the same listener. South-bound
  is a bearer token in the prototype with mTLS as the intended production form
  (the proxy's contract already treats this as a thin seam); north-bound is
  OIDC for humans and scoped API tokens for automation.

  What is *in* the south-bound token — and why it is not merely an opaque
  string — is **M22**.

  **The north-bound listener is bound by 0011, and 0019 completes its surface.**
  0011 is the credential model — an OIDC session or a scoped API token,
  carrying the set of tenants it may act in, checked by one middleware that
  resolves exactly one tenant and one permission per request (M18) — so the
  listener came up with the routes 0011 owns (federation, sessions, the
  certificate authority's operator surface), 0012 added the grant routes, and
  0019 adds the rest: the policy lifecycle, explain, inventory, the audit query,
  retention and the operator actions (§3). What M2 forbids is untouched: the two
  surfaces share no port, no middleware chain and no credential type,
  `TestNoContractRouteIsReachableOnThisListener` keeps that true from this side
  and `TestNoNorthBoundRouteIsReachable` from the other.

  **The rule is about surfaces, not about a count of ports, and every operator
  action is on the north-bound surface.** Two operator actions the contract
  states are not on `/v1` — because no proxy performs either — are what a
  conformance run needs: publishing a revocation event (gap recovery is not
  gradeable without it) and reading a stored record back (a priority ack's
  "stored" is graded by asking for the record straight afterwards). Both are
  north-bound routes under scoped credentials: `POST …/revocations`
  (`session:revoke`) and `GET …/audit/records/{record_id}` (`audit:read`). The
  two debug listeners 0009 and 0010 bound for them on ports of their own were
  superseded and **deleted** by 0019, config keys and all — a document naming
  `events.publish_listener` or `audit.read_listener` is refused as an unknown
  key — and `TestNoGoFileBindsADebugRoute` reads every Go file in the module,
  refusing a `/debug/` route pattern anywhere and a `/debug/` string literal in
  anything that ships, so that none comes back (`docs/PROTOCOL.md` §3).
- **M3 — Policy is data compiled into a decision program, not an embedded
  general-purpose language.** The policy input vocabulary is closed and known:
  subject, claims, groups, device posture, source network, time, target labels,
  channel type, in-channel request, forwarding destination, global request,
  command, and live grants. The output vocabulary is equally closed: a route, a
  channel/request/destination policy, a filter policy, a credential method, a
  cache hint, and obligations (record, approve, step up).

  Rego/OPA was considered and rejected **for the decision path**. A closed
  vocabulary buys four things this product sells: exhaustive validation at
  authoring time (an unreachable or contradictory rule is a compile error, not a
  runtime surprise), explanations that name a rule rather than a term binding,
  simulation over historical inputs that is guaranteed total, and a latency
  bound that does not depend on how someone wrote their policy. The compiler is
  a boundary, so a future customer demand for arbitrary logic can be met by
  adding a backend rather than by rewriting the engine.
- **M4 — Every decision is explainable, durable, and addressable.** Each
  evaluation produces a **decision record**: the inputs it saw, the rules it
  matched, the obligations it emitted, and the resulting snapshot, stored under
  the `decision_id` the contract already carries. This is the other half of the
  proxy's disclosure rule (proxy PLAN §4.3): the user is told "access
  denied" and a session id — deliberately vague, because a precise denial makes
  the proxy an oracle for probing the estate — and the operator resolves that
  id here into the whole story. Vague to the user, total to the auditor; that
  pair only works if this side is genuinely total.

  The same records back policy simulation ("what would this bundle have done to
  last week's traffic?"), which is what makes a policy change reviewable rather
  than a leap. Both are north-bound routes (§5.6): explain resolves a decision
  or a session into the story its record carries and refuses, loudly, a record
  that carries none; replay re-evaluates a window of records against a
  candidate, purely, and answers every decision that would flip.
- **M5 — The decision path is stateless, bounded, and cheap.** A proxy holds a
  user's SSH handshake open while this server answers, on every connection, per
  hop. So: no unbounded work in an authorize call, compiled policy served from
  memory, database reads on the decision path limited to what is indexed and
  small, and a hard server-side timeout that answers rather than hangs — a
  timeout the proxy classifies as an outage is strictly better than a slow
  answer that looks like one. Horizontal scale-out is the only scaling story;
  nothing on the decision path may be node-local state.

  **A node may remember shared state; it may not be the only place a fact
  lives.** Four memories sit on the decision path, and each is a copy whose
  authority is the store: the compiled program and the fleet graph, served for
  at most `decision.DefaultRefreshInterval` (5 s) before they are re-read;
  which proxy algorithm declaration the node last wrote, which saves the write
  for at most `fleet.DeclarationRecheck` (a minute); and which proxies hold an
  event subscription on another node, which the cache-hint gate reads and which
  is at most two `events.sync_interval`s (2 s) late (M25). Each can make a node
  late, never wrong for longer than its bound, whichever node a proxy reaches.
  The declaration's bound is the one easily left out: a node that remembered a
  write forever would leave a proxy's row wrong after a rollback to a build it
  recorded itself, while another node held the newer one. What may not exist is state
  that changes an answer and is kept nowhere else — a counter, a lease, a set
  of what has been seen — because the next call may land on another node.

  **The magnitude is not modest.** The first target deployment is a telco with
  ~300,000 network devices and ~50,000 Linux hosts. If machine-to-machine health
  checking of that estate runs over SSH on a one-minute interval, the decision
  path sees ~5,800 authorize calls per second **sustained**, plus the
  authenticate call the proxy may never cache (proxy §6.4). That figure is
  arithmetic rather than measurement — the proxy's scale-harness phase
  (0020, "replace the arithmetic with measurement") exists to replace it,
  and the SSH-versus-SNMP assumption underneath it may well collapse it by two
  orders of magnitude — but it is the right order of magnitude to design the
  decision path against, and it is the reason M5 is a decision rather than an
  aspiration. Anything that is "fine at a hundred a second" is not fine here.
- **M6 — The fleet is a graph, not a list.** Proxies enroll, heartbeat, and
  declare their zone, their reachability, and which connection directions they
  support (proxy D11: `dial` or an outbound-registered `relay`). A route is a
  **path computed over that graph** from the user's entry proxy to the target's
  zone, and the hop metadata the proxy receives is one step of it.

  This is what makes multi-hop invisible: the user types one hostname, and the
  fact that reaching it crosses an edge proxy, a regional gateway, and an
  enclave relay is this server's problem. It is also the only place that can
  choose `relay` correctly, because only this server knows which downstream
  proxies currently have a live outbound registration — which is exactly why
  direction is a routing decision and not a proxy config flag.

  **This server learns which registrations are live from the proxy that
  accepted them, and that report is not a liveness signal.** The upstream
  (D11's `chain.accept`) reports the complete set it holds, as a replacement
  (`Hoplock/proxy#83`; §4, "Relay registrations"). The report refreshes those
  registrations and nothing else. It is not a heartbeat: it stamps no health,
  and it makes neither the reporting proxy nor any proxy it names live. A relay
  hop needs both facts at once, the upstream live by its own signals and the
  registration live by its report. Counting the report as liveness would keep a
  hub routable while it went on reporting after the stream that carries its
  kills (M9) had gone, which is exactly the hub whose sessions this server can
  no longer end.

  **Each hop asks for itself, so each path is computed from the asking hop**
  (proxy D2, and its phase 0008 now sends this). The entry proxy is where the
  *user* arrived; the proxy asking on the second leg is one step further in, and
  the path it needs starts where it stands. `conn.proxy_id` says where that is
  and `conn.hop_trail` says how the session got there — so the same login and
  target legitimately answer `nexthop` at the edge and `direct` behind it, and
  answering the edge's route to the inner proxy would build a loop. §4 states
  the obligation; 0006 computes the path and 0008 serves it.
- **M7 — Identity is federated and short-lived.** OIDC and SAML are brokered
  here; the proxy never talks to an IdP (proxy D4 makes it identity-shaped
  precisely so that this can be added without touching it). IdP claims and
  groups map into policy attributes through an explicit, versioned mapping —
  never by trusting a raw claim name straight from a token. A directory that a
  registered identity sync provisions from is a second door, and the same
  mapping governs it: what the directory holds is offered to the mapping as
  claims, and only what it names reaches policy (0040, §6). A person is
  linked by the directory they come from (its source) and that directory's
  id for them, so one sync may feed several directories into a tenant
  (0042). A group entry of the mapping may list the directories it applies
  to, and a tenant may require that every directory group match only such an
  entry, so a directory reaches only the entries that name it; a new mapping
  version reaches every directory subject by itself (0043, §6). Local credentials
  exist for development and for break-glass only, are flagged as such in the
  audit record, and are never the production path.
- **M8 — Audit is append-only and tamper-evident.** Records are immutable, hash
  chained per stream so that a removed or altered record breaks verification, and
  ingest is idempotent on the client-assigned `record_id` the contract already
  defines (a proxy draining its disk buffer after an outage will resend). The
  audit store is the system of record; the SIEM export is a downstream consumer
  and is never read back as truth. Retention is a policy, applied by a documented
  job, that records every pass it completes: what it deleted, or that it deleted
  nothing.

  **Retention deletes a prefix and leaves the chain verifiable** (§7). It
  removes the oldest contiguous run of one stream's records, never the head,
  under the stream's append lock, and records where it stopped — the last
  deleted sequence and its hash — in a marker of its own and in an
  `operator.audit.retained` record on the control stream, written in the
  pass's own transaction so that neither commits without the other. A pass
  that deletes nothing writes no marker, since there is nothing new for one to
  vouch for, and is recorded all the same, naming the marker the stream already
  has (0070); a refused pass deletes, seals and records nothing. The verifier resumes
  from the marker, so a chain with its prefix retained verifies, and one with a
  record removed anywhere else still does not. Capture bytes are retained
  separately, leaving the digest the chain covers, and the verifier counts a
  retained capture rather than failing it.

  **Retention is signed, and the database cannot sign** (0024). Each marker,
  and a per-tenant watermark for capture passes, carries an Ed25519 signature
  by the tenant's retention key behind `ext.KeyStore`, and the verifier checks
  it against the key store's signer — never a public half a row holds — so a
  marker or a retained capture a writer of the database wrote is a break of its
  own kind. Without a key store, retention is refused. What this claims, and
  what it does not, is §7's.

  **With an archive registered, retention never removes what the archive has
  not confirmed** (0025). Control feeds a registered `ext.ArchiveStore` every
  committed record, per tenant and stream in ascending sequence, at least
  once, and each session capture once its record is confirmed, and it keeps
  how far the archive has confirmed each stream in the store, because that
  changes an answer and so may not live on one node (M5). A pass deletes no
  record, and empties no capture, beyond that confirmation, which it reads in
  its own transaction under the lock it already takes; a pass by sequence
  beyond it is refused, and a pass by instant stops at it. The feed runs off
  ingest and the decision path: an archive that is down holds retention back
  and never holds ingest (M5). With no archive registered, retention is what
  the paragraphs above say and nothing more — the point stays disabled (M15),
  and Control has no archive of its own (§11).

  **Control delivers to every registered sink, and retention never waits on
  one** (0026). Each registered `ext.AuditSink` is one more consumer of the
  archive's feed: every committed record of every tenant, per tenant and stream
  in ascending sequence, at least once, from a position per sink, tenant and
  stream kept in the store (M5), the sink named by its `Registration.Provider`.
  It runs off ingest and the decision path; one sink, tenant or stream that
  fails stalls no other; and delivery writes no audit record of its own, since a
  record about delivery would itself be delivered and a failing sink would grow
  the stream it cannot drain. A sink is the downstream consumer the first
  paragraph names, so no retention pass consults its position: keeping records
  past retention is the archive's, and a sink able to hold a pass back would be
  any integration's veto over a lawful deletion from the system of record. A
  sink a pass overtakes resumes after the marker, the records it missed are
  counted on its lag, and the pass's `operator.audit.retained` record — which
  the sink is handed like any other — is what explains the gap to it. With no
  sink registered, records stay in the local store and go nowhere else: the
  point is core (M15), and Control ships no sink (§11).
- **M9 — Revocation is fan-out with replay, and it is the kill switch
  (amended by M25, where its state lives).** The
  proxy holds one long-lived outbound NDJSON subscription (proxy §6.4). This
  server fans an operator action out to every proxy that needs it, survives a
  subscriber reconnecting with a `last_event_id`, and answers `resync` when it
  cannot replay. **Where that state lives is M25 (amends M9):** the log, its
  order and its floor, and which proxy holds a stream on which node, are in the
  store, so the stream is the same whichever node a proxy reaches and a restart
  replays rather than resyncs (`internal/revoke`).

  **A slow subscriber is dropped, not waited for.** Blocking the publisher
  would make one stalled proxy an outage for the fleet and growing its queue
  would make it an out-of-memory; a dropped subscriber reconnects into replay
  or `resync`, so it costs that proxy its cache and nothing else.

  Corollary the contract already states and this server honours: **a server
  that issues cache hints must serve this stream.** Issuing a hint without a
  working revocation path is issuing an access grant that cannot be withdrawn —
  which is why the hint gate reads live subscription state and why, before this
  stream existed, both responses that carry a hint answered without one.
- **M10 — JIT grants are policy inputs, not a bolt-on.** "Developer requests 30
  minutes on prod, on-call approves, access disappears afterwards" is modelled as
  a first-class **grant** object — subject; a scope, which is the name a rule
  matches with `grant.scopes` and a target, label and zone selector; a window;
  who created it and why; the approvers and the request that produced it — and
  the decision engine reads grants as another input. Not a special case
  bypassing the engine: a special case would be invisible to simulation and to
  "explain why", the two features that make the rest of the policy story
  credible.

  **Expiry is a predicate, not a job.** A grant is live exactly while the
  decision's own time input falls inside its window and it has not been revoked,
  so nothing has to run for one to expire and no stuck sweeper can leave
  production access standing. Revocation is the one state a clock cannot
  produce, so it is the only one stored; revoking a grant ends the sessions it
  backed with a `session_kill` whose reason the holder is shown (M9). An
  administrator revokes a grant, and so does the external system that asserted
  a window, by ending it (M16) — for that window only. Creating or revoking one
  is audited with its actor in the transaction that does it.

  **Governance is a seam, not a fork (M15).** Control alone lets an authorised
  administrator create a grant directly, which is a complete just-in-time story.
  With an approval workflow registered (`ext.GrantWorkflow`, Enterprise E8), an
  administrator's grant is a *request* the workflow decides: requests live apart
  from grants, so a pending one is never a decision input, and a workflow's "no"
  creates nothing.

  A registered workflow also opens the door this decision's first clause
  describes: **a developer asks for access for themselves.** A person holding
  `grant:request` (the `requester` role) raises a request whose holder is
  resolved from their credential, never named by them (§6), and reads and
  withdraws their own requests the same way — without `grant:write`, which would
  also let them revoke any grant in the tenant. The door exists **only** while a
  workflow is registered: with none, a requester's own request is refused
  (`grant_workflow_not_registered`) and nothing is stored, because a request
  nobody decides is a self-grant; an administrator grants directly instead.
  Either way the workflow is told whether the credential that raised a request
  was minted on the break-glass path (`ext.GrantRequest.BreakGlass`, M7), so an
  override — an IdP outage is when break-glass is used and when approvers may
  not be able to sign in — is designed inside the workflow, never as a route
  around it. It is also told the groups Control held for the person who raised
  the request, in the request's tenant, as kept on the request
  (`ext.GrantRequest.RequestedBy.Groups`): read from their subject row when the
  request is stored, never from the credential (M7), so every resubmission
  carries the same, and none for a machine token. So one rule for who may ask
  covers both doors, and applying it is the workflow's alone (M15); `Subject`'s
  groups are read afresh at each submission. And a decision is applied in
  **every tenant a proxy is live in**:
  the poller learns a tenant when one of its proxies opens its event
  subscription (M9, whose credential names the tenant, M22), so after a restart
  an approval there takes effect within one poll interval, though nobody read
  the request — and still without a store query spanning tenants, which M18
  rules out.
  `Status` stays the only answer a workflow gives; there is no push.

  Notifications go out through a notifier interface (Slack, Teams, email) that
  has no other job, beside Control's own webhook.

  A grant's **origin varies and is recorded**: an administrator created it by
  hand, an approval workflow produced it (Enterprise E8), or an external system
  asserted a window and a provider confirmed it (M16). All three are the same
  object to the engine — that is the point — but the record carries which one it
  was and, where it applies, the external reference (ticket, scan, incident) and
  the window that was asserted. "Explain why" that cannot name the ticket is not
  an explanation.
- **M11 — `401` means deny; everything else means outage.** The contract's
  ground rule binds this side hardest. A database timeout, a compile error, or a
  panic must never surface as `401`, because the proxy will faithfully tell a
  user "access denied" and the operator will spend the outage debugging
  permissions. Deny is a decision this server made on purpose; every other
  failure is a `5xx` with a message safe to disclose and a correlation id.
- **M12 — Tenancy is in the schema from day one.** The prototype is
  single-tenant and nothing in the API exposes tenancy. Every table still
  carries the tenant column and every query still filters on it. It is nearly
  free now, and retrofitting it into a populated audit store later is a
  migration nobody wants to run.

  Four tables have no tenant column, each named with its reason in
  `internal/store/schema_test.go`, and none holds a tenant's data:
  `schema_migrations`, and the three that describe the **deployment** rather
  than any tenant in it (0046, M19) — `deployment` (its one identity),
  `deployment_nodes` (its nodes' reports) and `supervision_log` (the feed it
  sends its operator's supervisor). Keying those by tenant would give one
  deployment an identity per tenant. Their repository,
  `store.DeploymentRepository`, is the one repository whose methods name no
  tenant, and it reads no tenant's rows.

  **One query reads tenant-owned rows without naming a tenant**, and it is not
  on a repository: `store.EnrolledProxiesByTenant` (0076), the enrolled
  proxies counted per tenant across the deployment. It returns a number per
  tenant and never a row. The deployment's tenant set holds only the tenants
  it has served, so counting tenant by tenant over it would undercount a fleet
  enrolled before its first request. `internal/instance` is its one reader,
  and a host sees the count only projected onto the tenants its request covers
  (M18, M24). Every other exported method of `*store.Store` is a repository
  accessor or names no tenant's data, and `TestTheStoreReadsAcrossTenantsOnceOnly`
  fails the build on any addition not listed with its reason.

  **Amended by M18**, which makes tenancy a dimension a caller selects rather
  than a constant the process is configured with. M12 bought the column; M18
  pays for the plumbing.
- **M13 — Tech choices.** Go (same floor policy as the proxy: the `go`
  directive is the minimum, CI tracks the latest stable, and the floor moves only
  when a dependency moves it). Postgres via `pgx`, with forward-only versioned
  migrations. YAML config. JSON over HTTPS. Structured logging. No ORM: the
  decision path's queries are few, hot, and worth reading.

  **Go is not chosen on its own merits; it is forced, and by decisions already
  taken here.** M15 has Enterprise import this module and implement `ext/`
  *in process* — a cross-repository plugin seam, which requires one language and
  one runtime on both sides. M1 makes it three repositories rather than two: the
  proxy is Go, `contract/` is vendored from it, and `cmd/pdpconform` must drive
  this server **and** the proxy's `cmd/mock-control`, so a non-Go control plane
  means the suite that keeps the two honest can share neither types nor
  fixtures with one of them. The SSH CA (proxy D6a) sharpens that: certificates
  must match the proxy byte for byte, and `x/crypto/ssh` is already on the far
  end. Add the deployment shape this category of software ships in — one static
  binary with the console embedded, no runtime for an operator to install — and
  a decision path that is I/O-bound fan-out rather than computation, with M9's
  long-lived per-proxy subscriptions being precisely what goroutines are for.

  **The cost is real and it lands on one package.** M3 promises a closed input
  and output vocabulary, an unreachable or contradictory rule caught at
  authoring time, and simulation that is guaranteed total. Those are sum-type
  promises, and Go has neither sum types nor exhaustive matching: add an
  obligation kind or an output axis and nothing in the language names the type
  switch you did not update. So `internal/policy`'s correctness rests on tests
  and lint rather than on the type system, and saying so is more useful than
  pretending otherwise. Three things follow, and they are requirements rather
  than suggestions:

  1. `exhaustive` is in the linter set (`.golangci.yml`) for this reason alone,
     configured so that a `default` clause does **not** excuse an unhandled
     member — defaulting is exactly how a newly added case silently inherits
     the old behaviour, which here means a policy output nobody authored.
  2. The compiled decision program is a **closed tagged representation**: each
     variant axis carries one named `Kind` enum with its members declared as
     constants, so the linter has something to check. Open interfaces where an
     enum would do defeat the only guard available (0005).
  3. `internal/policy` stays pure — no HTTP, no database, no ambient clock — so
     that M3's "the compiler is a boundary" remains a real escape hatch and not
     a slogan. If the evaluator ever has to be something other than Go, that
     boundary is where it gets replaced.

  Rust and Elixir were the two alternatives with an honest case — Rust for the
  compiler and for tail latency under M5, Elixir for M9's fan-out and
  supervision — and both lose on the same thing: they fork the estate away from
  a Go proxy and break M15's in-process seam. GC tail latency against M5's
  budget is a measurement question for the proxy's scale harness (its phase
  0020), not an argument to have here.
- **M14 — Licensing.** This repository is the **open-source** control plane;
  its licence is chosen at scaffold time (phase 0001) and applied per file via
  `docs/LICENSE-HEADER.md`. Hoplock Enterprise is separately licensed and
  carries its own entitlement machinery — no licence check, entitlement gate, or
  "upgrade to unlock" path belongs in this repository.

- **M15 — Hoplock Enterprise extends this repository; it never forks it
  (amended by M27: a host's routes and screens sit in namespaces of their
  own).** Commercial functionality lives in `github.com/hoplock/enterprise`,
  which imports this module as a library, implements the interfaces in `ext/`
  (phase 0004), and ships its own binary. That binary starts Control through
  the public **`server/`** package (phase 0015): `server.Main` is Control's
  whole command line, and `server.Options` hands it the host's populated
  registry, the top-level configuration sections the host owns, and the
  host's north-bound routes — tenant routes, or cross-tenant reads whose set
  of tenants Control resolves (M24) — mounted in Control's own route table, in
  a namespace of their own (M27), behind its authentication, tenant
  resolution and RBAC (M2, M18), naming permissions Control defines, and answering in Control's error envelope with
  codes the host declares — the host's console, mounted under its own
  `/host-console/<provider>/` (M27), whose catalogue Control's shell loads so
  that what the host registers is named in the host's words (M21), and whose
  screens the shell lists in its navigation and renders in its own chrome,
  built from Control's component set (M20) — and a start-up call on the
  daemon (`Started`), on whose context, as inside its routes for the tenants
  each request covers, the host reads how many proxies are enrolled
  (`server.ReadFleetSize`, 0076).
  `hoplock-control` is the same call with nothing added, so
  there is one start-up path and not two that drift. Two invariants make that
  work, and both are enforced by tests rather than by intention:

  1. **Control never imports Enterprise.** The dependency runs one way. An
     import-graph test fails the build if it ever does not.
  2. **Every extension point has a real answer here.** A seam is not a hole
     where core functionality used to be. Control alone must be a complete,
     self-hostable product: a deployment of Hoplock Proxy + Hoplock Control is
     a working infrastructure access system, not a demo waiting for a licence.

     That answer takes one of exactly three forms, and `ext.PointInfo` records
     which, so the claim is checkable rather than aspirational. **Core:**
     Control's own code path continues and the seam is purely additive — the
     local audit store, manual grants, its own software keys, the compiler's
     checks — and the catalogue names the phase that builds it. **Default:**
     everything above the seam goes through it, so Control's wiring registers an
     implementation behind it (`internal/extdefault`), and the registry refuses
     to seal if one was promised and is missing. **Disabled:** the point adds a
     capability Control never claimed — a long-term archive, directory
     provisioning, somebody else's automation pulling a lever an operator can
     already pull — and says so out loud. (For the action point that sentence is
     true of every `ActionKind` since 0039: M28. For the identity sync it is
     true since 0040: a registered sync provisions and de-provisions through
     Control's `ext.SyncSink`, and a deactivation takes effect when the
     directory says so.) A point that supplies nothing from
     Control and is not the third case fails the build, which is what stops
     "ships a real default" from decaying into a promise.

  The line is **governance and scale, not capability**. Control decides access,
  distributes policy, records what happened, and lets an operator explain any
  decision. Enterprise adds who-may-ask-and-who-must-approve, long-horizon
  retention and search, compliance reporting (the packs: Control lists and
  generates whatever pack is registered, §7 "Reports"), enterprise integrations
  (SCIM, SIEM/SOAR, HSM/KMS), and the operational shape large deployments need
  (HA, air-gapped, licensing). Where a feature could plausibly sit on either
  side, it goes here — an artificially crippled open-source core is a worse
  product and a worse business.

- **M16 — External access context is an input, and the integrations that supply
  it are extensions (new).** Some access is legitimate only while something
  outside Hoplock says so: a vulnerability scan is running against this host, a
  change ticket is approved and inside its window, an incident is open. Proxy
  D15 places that squarely here — the proxy stays ignorant of Qualys, of BMC
  Helix, and of whatever a customer builds, because a push that grants access
  and a probe that validates one are both **policy inputs**, consumed while this
  server decides.

  It arrives in two directions and they are **not redundant**:

  - **Push** — an external system tells Hoplock that a window has opened, or
    that one it opened has ended. Fast, and it is the only direction that works
    when the external system cannot be reached at decision time — and the only
    one that can end a live session, because a probe runs only when somebody
    connects. It is also spoofable and lossy.
  - **Probe** — Hoplock asks the external system whether the access is
    legitimate right now. Authoritative, and it costs a network round trip on
    the decision path, which M5 governs.

  So the default composition is: a **push opens a pending window**, and a
  **probe confirms at authorize time**; a deployment may run either alone. A
  probe has **three answers, not two** — confirmed, not confirmed, and *could
  not determine* — and the third is an outage of that provider, never "no
  window" (M11). What it means for a decision is the **policy's**: a bundle's
  `scopes:` section marks a grant scope `privileged` and gives it an
  `unanswered` answer — `closed` (the window does not count), `outage` (if the
  decision depends on the window, the call is an outage), or `open` (the pushed
  window counts unconfirmed). Unset takes the deployment's default
  (`access_context.unanswered`, `outage`), and a **privileged scope always falls
  closed**: the access this exists to gate is the access least safe to grant on
  a stale assertion. The decision record says which way each unanswered window
  fell.

  Three properties belong to the framework rather than to each integration, and
  a customer-written provider gets them for free precisely because they are not
  its job (`internal/accessctx`):

  1. **A push is untrusted input that names a target.** It is authenticated —
     the north-bound `access-context:push` permission, held only by the
     `integration` role, which reads nothing — and constrained to a
     **pre-registered scope binding**, one per provider per tenant: the
     subjects (ids or groups) it may grant to, the targets it may name (a grant
     scope's own selector), the one grant scope it produces, the longest window
     it may open, whether it may open privileged access at all, and the
     credentials that may push for it. A push outside it is refused and
     audited, `critical`, as an attempted privilege escalation. Without that
     constraint the push endpoint *is* an access-granting API with a vendor's
     software on the other end, which is proxy D15's warning and this
     repository's problem to answer. It is administrative in exactly the sense
     Enterprise E7 means, and more so: granting access is a larger privilege
     than ending a session. So the bindings are managed on the north-bound
     surface under permissions of their own — read under `access-context:read`
     beside the provider listing, written under `access-context:write`, which
     only an administrator holds, at
     `…/access-context/providers/{provider}/binding` — and each write is
     audited (`access_context.binding_put`, `access_context.binding_deleted`)
     with the credential that made it.
  2. **Replay, idempotency, and clock skew** are handled once. An assertion's
     own id is its idempotency key, unique per system: the same id twice is the
     same window, a different window under it is a conflict, and a revoked or
     ended window stays ended however often it is pushed again — including one
     whose end arrived before its open, because pushes are not delivered in
     order: that end's id is kept, and the open is refused. A ticket reopened
     or a scan re-run is a new window under a new id. An assertion older
     than `access_context.max_assertion_age`, or issued further ahead than
     `access_context.clock_skew`, is refused; a start within the skew is read as
     now. An integration that gets these wrong is the weakest link in a chain
     that includes every other integration.
  3. **A server-side ceiling on window length**, applied regardless of what the
     external system asserted: the shorter of the binding's maximum and
     `access_context.max_window`, measured from when the window opens. An
     integration may ask for less and never more — a longer window is
     **clamped, not refused**, and the clamp is recorded.

  A confirmed window **is a grant** (M10) — not a parallel path into the
  decision. A push becomes one through `internal/access`, origin `external`,
  audited with the credential that pushed it; a probe-only window becomes one
  for the decision that relied on it, with an id derived from the window. The
  engine reads it like any other grant and has no branch on where it came from,
  and simulation and "explain why" keep telling the truth, which is the entire
  reason M10 refused a bolt-on in the first place. So ending a window is
  revoking that grant, through `internal/access` — the same revocation an
  administrator makes, which ends the sessions it backed — audited with the
  credential that pushed the end, and the holder is shown Control's reason,
  never the vendor's text. An end passes the push's door (the credential, the
  binding, the rate) and nothing else: it is never refused for its age, its
  scope or its window, because ending access cannot widen it, and a window
  already expired is left expired rather than rewritten as revoked. A probe
  that stops confirming a pushed window stops it counting and revokes nothing,
  because the authorize path does not revoke (M5): ending a live session on a
  probe's answer would need the windows behind live sessions re-probed off
  that path, which is a phase of its own.

  A probe spends from the decision's budget, so it has a **fixed share** of it:
  every probe one decision makes runs concurrently under
  `access_context.probe_budget` (500 ms by default, at most half of
  `decision.budget`), and one that misses it is abandoned and recorded as
  undetermined. Answers are reused for the provider's TTL, capped, and
  concurrent decisions about one access share one call (§5.5).

  The seam is `ext.AccessContextProvider` (0004, revised by 0013): `Describe`
  names the external system and the directions it implements, `Probe` answers
  one access, `Interpret` reads one push. Per M15 it ships a **real default
  here**: a *declarative HTTP provider* configured rather than coded — a probe
  endpoint, its authentication, a request template, assertions over the
  response, and a cache TTL, plus a push field mapping — each configured
  integration registered as its own provider, and every connection held to an
  egress allow-list at dial time. That default is not a stub standing in for
  the product; it is how a self-hosting customer integrates a system nobody has
  heard of, and it covers most scanners and ITSM systems without anyone writing
  Go. Packaged, vendor-specific integrations — Qualys and BMC Helix first — are
  Enterprise's, and they are packaging and support rather than capability, which
  is exactly where M15 draws the line.

- **M17 — The fleet graph carries capabilities, not just reachability (amends
  M6, new).** M6 has proxies declare their zone, reachability, and connection
  directions, because only this server can compute a path. The same argument
  now applies one level down: a route may name a **credential method**, a
  **device platform**, an **expiry posture**, an **enforcement rung**, and a set
  of **additional device fields** (proxy D13, D14, and proxy phase 0016), and a
  proxy can satisfy those only if it has the
  driver, the local material, and a target that supports them.

  A decision naming something the enforcing proxy cannot provide is not a
  near-miss — it is a session that is denied as an outage, or worse, one whose
  audit record claims a control that was never applied. So enrollment and
  heartbeat carry the proxy's declared capabilities, the decision engine treats
  them as a constraint on what it may answer, and the north-bound API shows an
  operator why a policy cannot be satisfied on a given proxy **before** they
  publish it rather than after a user complains.

  Device fields sharpen that point rather than adding a new kind of problem. Each
  driver **declares the field names it accepts**, so what is carried is
  per-platform field names as well as methods — and the set is open, because the
  contract enumerates no names (proxy D13 makes customer-written drivers
  first-class). A rung naming a field its driver does not declare is a **skipped
  rung** on the proxy, not a dropped field: an unknown parameter may be a
  constraint, and a proxy that cannot honour one must not connect (proxy D14).
  That is what makes the addition safe, and it is also why the mismatch is worth
  catching here — a skipped rung is invisible in the response, so the ladder just
  gets shorter, and on a one-rung ladder the session is denied and no one
  authored the denial.

  This also makes proxy D14's ladder authorable with intent: knowing which
  methods a proxy actually has is what separates "prefer the strong method, fall
  back to the weaker one" from "write a ladder and hope".

  **The capability question is two-sourced, and the second source is the
  target.** An enforcement rung depends far more on the target than on the
  proxy — whether it runs systemd, whether cgroup v2 is mounted, whether SELinux
  is enforcing, whether netfilter is reachable, whether it is a Linux host at all
  — and none of that is knowable from a policy database. So capability facts now
  arrive on two paths and this registry holds both:

  - **Per proxy** — `AuthorizeRequest.capabilities`, the rungs a *build*
    implements, declared beside `policy_version` on the same pattern as the
    enrolled credential methods. Absent declares nothing. It also declares the
    `algorithm_floor` levels the build enforces, each with the key exchanges
    that level accepts **in that build** (`algorithm_floors`), and every
    algorithm the build can offer on the proxy→target leg, per axis
    (`algorithms`; both `Hoplock/proxy#69`). And it declares what each
    `algorithm_profile` the build accepts offers per axis, before any floor or
    ban (`algorithm_profiles`, `Hoplock/proxy#72`). Only a level the asking
    proxy declared may be sent to it, and a route whose bans leave an axis of
    the asking proxy's declared lists empty is refused to that proxy (§4,
    §5.2). During a rolling upgrade two builds may accept different exchanges
    for one level, or offer different lists under one profile, so the
    declaration is per-build truth and a fleet view shows it as such.
  - **Per target** — `POST /v1/capabilities/report` (§4), the rungs one *target*
    can take, discovered by probing it after login. Authorize happens before the
    proxy has ever touched the target, so a first-ever connection has nothing to
    put on the request; the report is how that fact arrives at all. The server
    owns the freshness of its own record and says so with
    `report_after_seconds` — a proxy may re-observe sooner, never later. The
    same endpoint carries a second observation with a date of its own: the
    target's **key-exchange level** (`kex`), which the proxy makes on every
    handshake and for every credential method. The two observations are merged
    by presence, and each is replaced only by a report that carries it (§4).

  The two are ANDed, and the fail-safe direction is the one that matters: a
  capability record that is stale, undated, or absent provides nothing that has to
  be **applied**, while leaving every rung that needs nothing of the target — the
  two proxy-side defaults, and an attested rung, which nobody applies — available.
  That is precisely how an appliance nobody can probe still carries a real
  enforcement claim rather than dropping to "none available".

  **"Before they publish it" is a finding that stops activation until it is
  accepted** (§5.6). A definite shortfall — no declaring proxy provides the
  route, a fresh target record says it cannot take the rung, a build that did
  not declare the floor level or whose profile a ban empties — is a *warning*,
  judged per build where the fact is per build and said once per rule, naming
  each build it holds for (§5.6), and the author accepts it by id or
  does not publish; the acceptance is on the activation's audit record. The
  absence of proof — a stale, undated or absent record, a proxy that declared
  nothing — is *advice*, for the same fail-safe reason as above: refusing on it
  would make an unprobeable appliance unauthorable. Control's checks never
  block; only a registered validator can, because what is true of every fleet
  is the compiler's to refuse and everything else is a fact that may change.

- **M18 — Tenancy is a request dimension, not a process constant (amends M12,
  new; amended by M24, the cross-tenant read).** M12 put the tenant column on every table and a filter on every query,
  and it was right about the cheap half. The expensive half is that
  `config.example.yaml` binds a whole *process* to one tenant — "the tenant this
  deployment operates as" — so the column is currently a constant the server
  writes, never a dimension a caller selects. That is the retrofit M12 set out to
  avoid, just one layer up: a schema ready for tenancy under a server that cannot
  express it.

  So tenancy becomes a dimension **resolved from the caller, never asserted by
  it**, and the resolution differs by surface because the threat models do (M2):

  - **North-bound** — from the authenticated principal's scope. A token or an
    OIDC session names the tenants it may act in; a tenant in a path or a body is
    a selector *within* that set, never a widening of it. A request resolves
    one tenant — or, on a cross-tenant read (M24), a set resolved by the same
    rule: every tenant in scope where the route's permission is held, narrowed
    by a selector and never widened. A caller that can name a tenant it was
    not granted is the whole vulnerability class this decision exists to close.
  - **South-bound** — from the proxy's enrolled identity. A proxy belongs to a
    tenant at enrollment and **the contract carries no tenant field**: a proxy
    asserting its own tenancy would be a caller asserting its own authority, and
    the answer to that is the same one §4 gives for `conn.hop_trail` — it may
    narrow, never widen. This is why multi-tenancy needs **no change to
    `hoplock/proxy`**, which is the strongest evidence the seam is in the right
    place.

  Four consequences are load-bearing, and each is a place where "filter on the
  column" is not enough:

  1. **The fleet graph is per tenant (M6).** Pathfinding must never route a
     session through another tenant's proxy. A cross-tenant hop is not an
     information leak, it is one customer's traffic traversing another
     customer's infrastructure.
  2. **The compiled decision program is per tenant (M3, M5).** Tenancy selects
     which program is served, at compile time; it is not a predicate evaluated
     per request. M5's budget does not have room for a tenant filter on the hot
     path, and a filter is the wrong shape anyway — a tenant is not a rule.
  3. **The audit chain is per tenant (M8).** Each tenant's stream is
     independently verifiable and independently exportable, because a customer
     leaving must be able to take a chain that still verifies. A single chain
     spanning tenants makes departure either a broken chain or a disclosure.
  4. **The SSH CA is per tenant (M7, proxy D6a).** One tenant's targets must not
     trust another tenant's CA. Key material is per tenant from the first
     issuance, for the same reason the audit chain is.

  Single-tenant operation stays the default and stays invisible: the config key
  remains, one tenant is resolved for every caller, and an operator who never
  wants tenancy never sees it. Cross-tenant isolation is a **test class**, not a
  review item — every repository, the graph, the compiler, and the audit chain
  each carry a two-tenant test that asserts one cannot reach the other.

  Governance on top of this — delegated administration, per-tenant entitlements,
  cross-tenant reporting — is Enterprise's (its E11). The mechanism is here,
  including the one route class a cross-tenant report is served from (M24),
  because the queries are here, and a seam that hands another module the job of
  filtering correctly is a seam that will eventually be used incorrectly. So a
  cross-tenant read's set is resolved by Control's middleware and handed to the
  handler, which never chooses, widens or filters it.

- **M19 — A deployment has an identity, and it can be supervised (new).** A
  Control deployment currently has no name for itself. That is fine while it is
  the only one an operator runs, and it is the blocker for everything above it:
  a managed-service provider running forty deployments, a customer with one per
  region, or an operator with a staging and a production instance all need to
  ask "which deployment am I looking at, what version does it speak, and is it
  healthy" before they can ask anything else.

  Three things land here, and the third is the one with a real design in it:

  1. **Instance identity, and health at every level it has.** A stable id, a
     display name, the software version, the contract version it vendors, and
     its tenant set — reported north-bound and rendered in the console.

     Identity and observability are **different questions and must not be
     collapsed into one answer.** The identity is the logical deployment's, and
     a node never appears in it: a supervisor that treats nodes as identities
     counts three customers where there is one. But health is reported at every
     level the deployment actually has — the deployment, each **node** in it, and
     the **proxy fleet** it serves — because "is this deployment healthy" is a
     question nobody can answer at the top level alone. A three-node cluster with
     one node down is *degraded*, and a summary that says only `healthy` or only
     `unreachable` has thrown away the fact that matters.

     So the north-bound surface reports, beneath one identity: node membership,
     each node's version (a rolling upgrade is legitimately mixed-version and
     must read as **in progress** rather than as a fault), which node holds each
     leader-elected job and the supervisory registration, event-bus and
     replication health, and the fleet summary M6 and 0006 already compute.
     Anyone operating this deployment — its own operator, or a supervisor they
     have consented to — is answering an incident with it.
  2. **The north-bound API is a compatibility promise.** Until now it has been
     an internal surface: operators, CI and the console, all shipping in lockstep
     with the server. A supervisor consuming many deployments meets **version
     skew** — one customer on 1.4, another on 1.7 — so the north-bound surface
     gets an explicit version, negotiated on the same principle as
     `policy_version` does south-bound (§4): the client names what it can read,
     and the server never answers outside it. **The two surfaces part ways
     here.** South-bound, proxy and server ship together and have no installed
     base, so this server serves exactly one `policy_version` and refuses every
     other (§4, 0064). North-bound, that stops being true the moment anyone
     operates a fleet of deployments: a supervisor reads many releases at once,
     so this surface keeps a range (`MinAPIVersion` to `APIVersion`) and its
     own negotiation. The two numbers move independently and for different
     reasons, and neither is folded into the other.
  3. **Outbound supervisory registration.** A supervised deployment sits behind
     NAT and the supervisor cannot dial in. Rather than invent a mechanism, use
     the one the fleet already proved one level down: proxy D11 has a downstream
     proxy **register outbound** and become reachable as a `relay`, and M9 has
     it hold one long-lived stream with replay and `resync`. A deployment
     registering outbound to a supervisor is the same shape, one level up, and
     it should be recognisably the same shape in the code.

  Four rules make it safe, and they are the framework's rather than each
  supervisor's, on M16's reasoning:

  - **Registration is opt-in, configured locally, and revocable locally.** A
    deployment is supervised because its operator configured it to be, and they
    can stop it without the supervisor's cooperation. Anything else is a
    back door with a business model.
  - **The supervisor's credential is scoped and its use is visible.** It is a
    north-bound token like any other (M2) — subject to M18's tenant scoping and
    the scope grammar — and every action taken through it is in *this*
    deployment's audit trail, attributed to the supervisor. The operator being
    supervised must be able to read what was done to them.
  - **A supervisor is never on the decision path.** It may not be an M16 probe
     source, it may not hold a lock the authorize path takes, and a supervisor
     that is unreachable, slow, or hostile must change nothing about whether a
     user reaches a machine. M11's distinction applies with no exceptions: a
     supervisory failure is an outage in a management view, never a deny.
  - **Registration is a cluster singleton.** Exactly one node per logical
     deployment holds it, or one deployment appears as N. It acquires the
     singleton through `ext.ClusterCoordinator` (0004) — whose default
     implementation already answers "I am the leader, there is one node" — so a
     single-node deployment needs no clustering and a clustered one gets a real
     election from Enterprise (its E9) with no second code path.

  Per M15 this ships a **real default**: the registration client and the
  identity endpoints are here, and they are how any operator points a deployment
  at their own dashboard. The supervisory plane that consumes many of them is
  Enterprise's (its E14). The line is the same one M16 draws — the seam and its
  honest default here, the packaged product on top of it there.

  **The shapes, as they stand** (0046, 0047, 0048; `internal/instance`, §3):

  - **Identity** is `GET …/instance`: `instance_id` (generated once, in the
    `deployment` row), `display_name` (`instance.display_name`), `versions`
    (`software`, `contract`, `contract_commit`, `north_api`,
    `north_api_min`) and `tenants`, filtered to the tenants the caller may
    read the surface in (`instance:read`), so a tenant-scoped supervisor does
    not learn another tenant exists.
  - **Health** is `GET …/instance/health`: a roll-up `state` and every
    `reason` beneath it; `deployment` (the database and its schema, the
    listeners); `nodes` (each member's version, report time, uptime, jobs,
    listeners and event-plane lag and failures, the jobs' holders, and
    `upgrade`); and the path tenant's `fleet` summary, whose drill-down is the
    paged fleet view. States are `healthy`, `degraded`, `in_progress`,
    `unknown` (absent: not run, not reported, not computable), `stale`
    (observed longer ago than its bound) and `left` (a node stopped on
    purpose, outside the roll-up). The roll-up is the worst state, and it
    never makes `unknown` or `stale` healthy.
  - **The north-bound version** is one integer, `9`, with `north_api_min`
    `1`, carried in `Hoplock-Api-Version` both ways; `docs/API-VERSIONING.md`
    is the promise and the history: what moves it, what "additive" means, and
    the deprecation window. `2` is the acting-operator header (below), `3` a
    record's capture read and the audit query's `principal` filter (§7),
    which is how an operator reads what a supervisor did to them, `4` the
    group reads and the holder filters the console's inventory reads (§6),
    `5` the claim mapping's `group_map` — the first member added after `1`,
    served to an older client only while it is absent — and
    `?record=missing` on the subject list (M28), `6` the CA custody codes,
    `7` what names a proxy of the wrong contract build (0064), and `8`
    policy's refusals as codes (M21): the first reshaped answer, which a
    client of `7` or older is still served in its old shape, and `9` the
    claim mapping's dry run and the tenant's directory sources, which its
    visual editor reads (0068, §6). A new route,
    request header or query parameter is additive, and moves the version so
    that a supervisor can tell whether a deployment honours it. A record's `attributes` is an open
    map whose keys are their writer's and never members of this surface, so a
    reader skips a key it does not know and a new key moves nothing.
  - **The registration** is one `POST` to `supervisor.endpoint` whose request
    and response bodies are both NDJSON: `hello`, then `resync` or the replay
    after the supervisor's `resume` id, then the feed's events and heartbeats
    out, and `revoked` last when the deployment's operator revoked it locally;
    `resume`, `heartbeat` and `rereport` in, and nothing else is acted on. The
    feed is `supervision_log`, with 0027's ids, epoch and floor, so the
    registration resumes across a change of node. It is held by the singleton
    `hoplock.supervision`.

    `hello` says the **registration protocol** version, `2`. It is a number of
    its own: nothing negotiates it, a supervisor skips a line kind or member it
    does not recognise and refuses none, and a new line kind or member, either
    way, moves it by one. A changed meaning is not covered. The rule and its
    history are in `docs/API-VERSIONING.md`, beside the north-bound version,
    which it never moves.

    **`revoked`** is `{"kind":"revoked","id":…,"at":…}`: the heartbeat's id
    form (a position named, not taken, never in the feed or replayed), `at`
    the instant the `deployment` row records, which a second revocation does
    not move, and no `by` — who revoked is the deployment's own record. A
    node sends it only when its check sees a local revocation, and then ends
    the request body cleanly and waits for the supervisor to end its response.
    A shutdown, a dropped connection, a failed write, a lost singleton and a
    silent supervisor send nothing, so its absence means nothing, and a
    deployment revoked while not connected sends nothing either.
  - **The supervisor's credential** is a north-bound token minted with
    `identity token-issue --supervisor`: the ordinary scope grammar
    (`tenant=role[,role];…`), a principal id beginning `sup-`, listed under
    `GET …/instance/supervisors` and revoked by `POST
    …/instance/supervisors/{principal}/revoke`.

    A supervisor's call may name the supervising operator it acts for, in
    `Hoplock-Acting-Operator`: the name's UTF-8, percent-encoded outside
    printable ASCII and at `%`, decoded to 1–128 printable characters with no
    control or format character and no leading or trailing space. It is
    checked once, by the north-bound middleware after authentication, and is
    `400 invalid_request` from any caller that is not a `sup-` principal
    (`not_supervisor`) and for a value it cannot record faithfully (`invalid`,
    `too_long`). The name is written as `acting_operator` beside
    `principal_id` on every audit record the call writes, in the hashed body,
    and on the access log line. It is the supervisor's word beside the
    attribution the second rule requires, never in its place: never a principal or
    a subject, never on a row, never a filter, and never read by RBAC, tenant
    resolution (M18) or the decision path, so it changes no answer. One
    credential per supervisor stays the shape: a token per person would
    verify nothing more — the plane chooses which to present either way — and
    would make every change to a provider's staff an act at every customer's
    deployment. A customer may still issue one per person, and the header
    names the operator on each. The registration itself is
    revoked by the deployment's operator, `hoplock-control supervision
    revoke`. It takes hold on every node within one heartbeat, and no node
    dials while it stands. The node holding the registration then delivers
    `revoked` and the end of the body within one more heartbeat: a supervisor
    that does not take them within it loses the connection at that bound,
    with no line, and nothing about the line keeps the registration open,
    waits on the supervisor, or dials again.

- **M20 — The console is a product surface, and its design is specified rather
  than improvised (new; amended by M27, which places it under `/console/` and
  a host's screens under `/host-console/<provider>/`).** Phases 0049–0059
  build an operator console — 0052 choosing its look with the operator, round
  by round, before the later screens are built — and 0060 audits every screen
  for one look and feel. A functional acceptance criterion asks only whether the screen works,
  whether RBAC holds, and whether `make build` runs without Node. Nothing in this plan said what the
  result should *look* like, and a phase whose criteria can all be met by
  unstyled HTML will, under `docs/PROTOCOL.md` §3's scope discipline, be met by
  unstyled HTML. That is the failure this decision closes, and it closes it the
  only way this repository closes anything: by writing it down where a session
  and a reviewer both have to read it.

  **`ui/DESIGN.md` is that document** — the token set, the type scale, the
  component inventory, the state matrix, and the enforcement — and it is durable
  truth in the sense of §9: a session that finds it wrong changes it in the same
  PR rather than diverging from it quietly.

  Three things make this a decision rather than a preference:

  1. **The console is where this product is judged.** A self-hoster evaluates
     Hoplock by opening it. Everything above — the explanation record (M4), the
     fleet graph (M6), simulation — is invisible until a screen renders it, and
     an operator who does not trust the surface does not trust the decision
     behind it. The "why was I denied" screen is the demo that sells the
     product (§7); it is also the screen someone reads at 02:00.
  2. **Some of the design is architecture wearing a different hat.** M11 says a
     deny is a decision and everything else is an outage — so the console must
     not paint them the same colour, or it re-creates in the UI the exact
     confusion M11 exists to prevent. M19 says a rolling upgrade is *in progress*
     and not a fault, so it must not render red. M18 says tenancy is invisible to
     a deployment that does not use it, so the chrome shows it only in scope.
     M17's "stale, undated or absent are one case" has a matching status that is
     neither healthy nor failed. These are not taste; they are decisions that
     have a visual consequence, and a console that gets them wrong is wrong.
  3. **"Looks good" is not reviewable; a token file and a screenshot set are.**
     So the design ships with the same kind of guard the rest of the repository
     uses — a lint that forbids a colour outside the token file, a contrast test
     over the tokens themselves in both themes, automated accessibility
     assertions on every screen, and a committed screenshot baseline that a
     deliberate change updates in the same PR. `exhaustive` is in the linter set
     because M13 admits Go cannot check M3's promises; the same reasoning
     applies here, and for the same reason it is a requirement rather than a
     suggestion.

  The constraint this must not break is the one M2 already sets: the console is
  a north-bound API client with no privilege of its own, and no amount of design
  earns it a private path to the database. It is served under `/console/` and
  nowhere else, a host's screens under that host's `/host-console/<provider>/`,
  and neither has a catch-all outside its own prefix (M27). Bundle budget, no
  runtime network fetches (an air-gapped deployment must render identically, and a security
  product must not report operator activity to a CDN), and the single-binary
  embed are part of the design, not exceptions to it.

- **M21 — The console is localisable from its first screen, and English is the
  only locale that ships (new).** What ships multilingual is the *machinery*: a
  string catalogue, ICU messages, `Intl` formatting, logical CSS properties, and
  layouts that absorb a longer translation. Exactly one catalogue is written —
  `en` — and no translation is commissioned here.

  The argument for doing it now rather than later is the one **M12** and **M18**
  already made for tenancy, and it is the same shape: a dimension retrofitted
  into a built system is a migration nobody wants to run. For a console it means
  revisiting every string, every control sized to its English label, every
  hand-formatted date and every `margin-left` at once. It is nearly free before
  the first screen exists and it is a rewrite afterwards.

  **The rule that makes it work: localisation is a property of rendering, never
  of storage or of the wire.** Four consequences, and each lands in a phase
  before the console:

  1. **Records store codes and data, never sentences (M8).** An audit record is
     append-only and hash-chained; a translated string inside one means the chain
     covers the translation, and a chain that verifies for an English reader and
     not a German one is not a chain. It could not be otherwise in any case:
     south-bound records arrive over a contract this repository does not own
     (M1), so rendering is the only layer where localisation *can* live.
  2. **The north-bound API answers with a stable code and typed parameters**, and
     the console owns the sentence (0019). M11's correlation id is unchanged and
     M19 makes this part of the compatibility promise — prose can be reworded
     between versions, a code cannot, which is what a client across a version skew
     needs. The surface's codes are one registry (`north.AllCodes`) and the
     publish-time findings' another (`authoring.ControlCodes`), each held by a
     test, so a code is added deliberately and never reused for a different
     condition.
  3. **Compiler rejections are structured the same way (0005).** "Every rejection
     names the rule, the line, and what to do instead" stays true and gains a
     code and parameters beside the English text, because that text is a product
     surface an author reads — in the console, in `policyctl`, and in CI. **No
     parameter is prose** (0065): a refusal the YAML library or a check would
     have worded is split into codes and typed parameters, and a parameter
     drawn from a closed set — why a document is not YAML, a value's shape, the
     vocabulary a value is not in — travels as an identifier that each side
     words itself (`model.Enumerations`). The same holds for the rest of the
     policy lifecycle's refusals: an unreplayable record's cause and a refused
     simulation's `{field, problem}`.
  4. **Operator-authored content is never translated.** Rule names, zone names,
     target labels, grant reasons and policy source are data, not UI strings.
     Translating a rule name would have "explain why" (M4) cite a rule that does
     not exist in the bundle, which breaks the one promise that view makes.

  **Server logs stay English**, deliberately. They are read by the operator and
  by whoever supports them, and a log the vendor cannot read is worse than one in
  a second language.

  **"Ready for a second locale" is proved, not asserted.** The claim is about
  locales nobody has written, so the only honest test is a **pseudolocale** — a
  build that accents every catalogue string and pads it by 40%. An unaccented
  string is a hardcoded one and a clipped layout is one that will not survive
  German, and both fail in CI today, with one catalogue committed. A mirrored
  pseudolocale does the same for RTL. This is the difference between a console
  that is localisable and one that says it is.

  One cost is stated rather than discovered: **M20 forbids runtime network
  fetches**, so a locale in a script the bundled faces do not cover — CJK,
  Arabic, Devanagari — requires bundling another face. That is a real size
  decision for whoever adds it, not a `<link>`, and it is the honest price of an
  air-gapped console.
- **M22 — A south-bound credential carries its tenant and names its proxy
  (new).** M2 settles that the proxy→server channel has a credential of its own
  and that it is a bearer token in the prototype. It does not settle what is in
  one, and "an opaque string" turned out to be the wrong answer twice over. So:

  > A south-bound token is `<tenant>.<secret>`, minted per proxy at enrollment,
  > stored only as the SHA-256 of its secret half, and bound to the proxy it was
  > issued to.

  **The tenant is in the credential because of M18.** Tenancy is a request
  dimension the caller selects, never a process constant — and south-bound the
  selector has to come from somewhere. The three candidates are a field on the
  wire, a header, or the credential. The first is refused by M1: the contract is
  owned upstream and grows no tenant field, and a proxy asserting its own
  tenancy would be a caller asserting its own authority. The second is the same
  thing wearing a hat. The third works because **this server minted it**: the
  tenant is parsed from the credential and the secret is then verified against
  the rows under that tenant, so a forged prefix simply fails the comparison in
  a tenant where no such token exists. Nothing looks a token up across tenants,
  and no repository method could express it (M18).

  That this needs no change to `hoplock/proxy` at all is the strongest evidence
  the seam is in the right place, and it is why multi-tenancy costs the wire
  contract nothing.

  **The proxy id is in the credential because a lease is attributable.** A
  granted uid block records the `lease_id` an incident resolves a uid back to
  (§4), and that answer is worthless if the credential presenting the request
  could name anybody. So a bound token is refused for another proxy's traffic.

  **A token with no proxy id is a real state and not a half-filled row**: it
  authenticates "a proxy of this tenant" and nothing narrower. It exists for
  bootstrapping and for the conformance harness, which drives two proxy ids
  through one listener because uid exclusivity is per *target* and a harness
  that could only present one proxy would not grade that. It is spelled out at
  the call site; a deployment's steady state is bound tokens, minted by
  enrollment.

  **The shape is the enrollment token's on purpose** (`fleet.EnrollmentToken`),
  because it answers the same question — which tenant is this credential good
  for — and two spellings of one answer is how they drift.

  Enrollment mints the token **inside the transaction that admits the proxy**. A
  fleet member admitted with no way to call the API is a half-enrollment an
  operator repairs by hand, and there is no endpoint it could have asked for one
  on.

  **What this does not settle** is mTLS, which M2 already names as the intended
  production form. The seam is one interface and one middleware, and a
  certificate carries a subject that can say both of these things — so mTLS
  replaces the transport of this decision without replacing the decision.

- **M23 — Control is released as immutable tags of one module, and every phase
  is a release (new).** Hoplock Enterprise imports this module and ships it in
  its own binary (M15), and takes a change only from a pinned, released
  version, bumped with the changelog read (its E3). So a release is not
  something that happens when somebody remembers one: every phase cuts one, CI
  cuts it, and its number says what it promises.

  1. **What a release is.** An annotated tag `vMAJOR.MINOR.PATCH` on a commit
     on `main`, of the one module (§8). `ext/`, and `server/` once 0015 adds
     it, are versioned with the module and never separately: there is no `ext`
     version and no second module.
  2. **How one is cut.** By merging a PR whose `CHANGELOG.md` names a version
     with no tag yet. CI's `release` job tags that merge commit once every
     other job has passed on it, publishes a GitHub Release with the same
     notes, and proves the version resolves through the public module proxy.
     No session and no person pushes a tag. The tag records what review
     approved, at the commit that was checked.

     **A release left behind is re-run, and re-homed only when it cannot
     be.** When the release job never tags the commit that introduced a
     version, every later pull request is refused until it does, and
     re-running that job is the remedy. It stops being one when a job the
     release waits on fails on that commit for good: a test fixed only after
     it, as v0.59.0's end-to-end flake was. Then a later pull request re-homes
     the version:
     - it rewrites the version's section to say what the release now
       contains;
     - the section opens with a line `Re-homed from <commit>`, naming exactly
       the commit that introduced the version;
     - the version is cut at that pull request's merge.

     `scripts/release-check.sh` accepts that and nothing looser. A tag is
     never moved: nothing was published at the commit left behind, and a
     version tagged anywhere is still refused elsewhere.
  3. **When.** Every numbered phase releases, in its own PR. A host embeds the
     whole server (M15), so every phase changes what Enterprise ships, not only
     the phases that touch `ext/`. A sync, an audit or the answer to a request
     changes nothing a consumer runs, and releases nothing. A fix between
     phases may release on its own.
  4. **What the number says.** MAJOR stays `0` until a decision of its own
     declares the public packages stable. Every major after `v1` changes the
     module path (Go's semantic import versioning), so it is never taken in
     passing. While MAJOR is `0`:
     - **MINOR** for a release that contains a phase, or an incompatible change
       to a public package;
     - **PATCH** for anything else.

     A release is the next MINOR or the next PATCH after the latest, so no
     number is skipped. Every incompatible change is listed under
     `### Breaking` in the release's changelog section.
  5. **What "incompatible" means.** Go's API-compatibility rules, read from the
     implementer's side as well as the caller's. Adding a method to an exported
     interface is incompatible, because Enterprise implements `ext`'s
     interfaces. The public packages are every package in the module that is
     neither under `internal/` nor `package main`, and they are derived, never
     listed.
  6. **Immutability.** A published version is never moved, re-pushed or
     deleted. The module is public (M14): the module proxy caches a version the
     first time anyone fetches it, and the checksum database records its hash.
     A moved tag is never seen by proxy users, and it is a checksum failure for
     everyone else. A bad release is superseded by a new one and listed in a
     `retract` directive in `go.mod`.
  7. **What it is not.** The module version is one of four version axes, and
     it is none of the other three: the vendored contract's (M1,
     `contract/UPSTREAM`), `policy_version` (§4, 0064), and the north-bound API
     version (M19, 0046). M19's "software version" **is** this one.

  `make release-check` holds every PR to this decision, and §8 says how. A
  build reports the version Go stamps from the tags, and when Control is built
  into another program it reports the version of Control that program depends
  on, never the program's own.

- **M24 — A cross-tenant read is a route class the middleware resolves, and only
  a host serves one (amends M18, new; amended by M27, which moves the class's
  prefix into the host's namespace).** E11 makes reporting across the
  divisions one instance hosts Enterprise's, and before this decision every
  north-bound request resolved exactly one tenant, so the aggregate had nowhere
  to be served. This decision gives it one place, and keeps the property M18
  exists for: the set a request covers is resolved by Control's middleware from
  the caller's own scope, and the handler never chooses it.

  1. **The instance operator is not a role or a principal kind.** No role spans
     tenants (`RoleSet` stays per tenant, §6). An instance operator is a
     principal holding a read in each tenant a report covers, granted tenant by
     tenant. Today that is an API token an operator mints on the box with a
     scope naming several tenants
     (`hoplock-control identity token-issue --scope 'a=auditor;b=auditor'`). A
     session, federated or break-glass, is scoped to the one tenant it signed in
     through, so on a cross-tenant read it covers that tenant. A session
     spanning tenants needs one identity linked across tenants that may
     federate from different IdPs — delegated administration, E11's governance
     on M18's mechanism, and a request of its own.
  2. **One class, `AccessCrossTenant`, at a host's
     `/api/v1/hosts/<provider>/cross-tenant/<pattern>` (M27).** That prefix
     holds this class and nothing else, and registration refuses
     the class outside it and every other class inside it, so an operator
     reading a log line can tell from the path which class answered. A pattern
     there never carries `{tenant}`: the set is not a path segment. It is
     named `AccessCrossTenant` and not `AccessTenants` because the two would
     differ by one letter on the line the isolation property lives on.
  3. **The middleware resolves the set; the handler is handed it.** With no
     selector, the set is every tenant in the caller's scope where it holds the
     route's permission; none is `403 forbidden` naming the permission. A
     selector — every `tenant` query value and every `X-Hoplock-Tenant` value —
     narrows it and never widens it, and **a named tenant that fails is
     refused, never dropped**: out of scope is `403 tenant_out_of_scope`, in
     scope without the permission `403 forbidden`, exactly as on a tenant
     route. Dropping it would answer a report that covers fewer tenants than
     were asked for and looks complete. No error code is added. The set
     reaches a handler sorted and never empty, and the access log names it.
  4. **Reads only: a permission the auditor role holds.** A write across
     tenants is one request making N changes, with N records in N independent
     chains (M8, M18's third consequence); nothing makes them atomic, and a
     partial outcome is neither a success nor a refusal M11 can name. The
     auditor is defined as "can read everything and change nothing", so its
     set is the definition of a read, and a list of this class's own would be
     a second definition that could drift. Every read rather than only
     `audit:read`, because the class grants nothing a caller could not get
     with N requests — the permission is held in every tenant the set
     contains — and the danger it adds, a missing filter, the middleware
     removes whichever read it is.
  5. **Only a host serves one (M15, E11).** Control registers none of its own,
     and registration refuses one with no provider; aggregating is
     Enterprise's. The isolation test class extends to it: the table tests
     enumerate the router, and a source test fails the build if anything but
     the middleware asks a principal for its set.

- **M25 — The event stream's state is in the store, and the cluster bus only
  wakes nodes (amends M9, new).** M9's broker kept its ids as a counter, its
  replay as a ring and its subscriptions as a map, all in one process, so a
  `session_kill` published on one node reached only the proxies whose streams
  that node held — and reported success. That failed unsafely, and it is why
  Control ran as one node. Everything the stream's guarantees rest on is now
  shared, and the only part that travels between nodes is a doorbell.

  1. **The log is in the store.** `event_log` holds every event a proxy may be
     replayed — `session_kill`, `cache_invalidate`, `resync`, `config_changed`
     — with its audience, per tenant. Positions come from one deployment-wide
     sequence (`event_log_seq`), and a publish takes its tenant's
     `event_streams` row `FOR UPDATE` before it takes one, so a tenant's
     positions commit in order: a reader that sees N sees every earlier one
     that will ever exist. A publish answers only once the event is committed,
     so **an acknowledged event is never lost** with the node that took it.
  2. **Ids name a position in that log.** `evt-<epoch>-<position>` for a
     logged event, the epoch being the tenant stream's, so an id another log
     minted — a restarted in-process broker, a release before this one,
     another deployment — is unknown and answered `resync`. A heartbeat, and
     the `resync` that answers one reconnect, name a position without taking
     one: `evt-<epoch>-<position>.<line>`, which sorts after the position and
     before the next, so a subscriber's ids only move forward.
  3. **The floor is in the store.** Each tenant keeps its newest
     `events.replay_buffer` events; the publish that prunes past them raises
     `event_streams.floor_seq` in the same transaction. A reconnect from below
     the floor is answered `resync` first and nothing older; from at or above
     it, on any node, it is replayed what it missed. A restart is a reconnect
     that replays, not a fleet-wide cache flush.
  4. **Fan-out is the log plus a wake-up.** The publishing node fans out to
     its own subscriptions before it answers, then publishes a wake-up on
     `ext.ClusterCoordinator`'s bus naming the tenant and position. A node
     holding subscriptions in that tenant reads the tenant's log after the
     last position it delivered and fans out what it finds — so the wake-up
     carries no event and none of the order. Every node also reads that log
     every `events.sync_interval` (1 s), which bounds a lost wake-up, and a
     publisher that died between its commit and its wake-up, to one interval.
  5. **Who holds a stream is in the store, and read from memory.** Each node
     writes the streams it holds to `event_subscriptions` and reads every
     other node's into a copy, so the cache-hint gate and the fleet's liveness
     read "subscribed anywhere" (§5.4). The decision path reads only this
     node's subscriptions and the copy, never the store (M5): another node's
     stream is in the copy within two sync intervals, its last-seen trails the
     holder's by at most one refresh (twice the heartbeat interval) more, and a
     dead node's rows age out where every stale subscription does. A failed
     read drops the tenant's copy, which withholds hints — M9's safe side.

  **Why the store and the coordinator, and not the alternatives.** Postgres
  `LISTEN`/`NOTIFY` would be a cross-node transport of Control's own, beside
  the seam that exists for one, and clustering is Enterprise's (§11, M15):
  two transports is two code paths, one of them untested by every deployment
  that registers a coordinator. The coordinator alone would need ordering,
  durable replay and a known floor that its bus does not promise; adding them
  to `ext.ClusterCoordinator` is a break Enterprise implements (M23), for
  state Control must read anyway. The store is where every other fact every
  node must agree on already lives. The periodic read is the bound on a lost
  wake-up, as 0021's announcer timer is for configuration — not membership,
  not an election: a deployment of several nodes still needs a clustered
  coordinator for its singletons (M19) and for delivery inside a heartbeat
  rather than inside a sync.

  **What the seam must deliver** is stated on `ext.ClusterCoordinator`, and
  Enterprise's implementation (its E9) is written against that text: at
  least once to every node, in any order; a subscription it cannot keep up
  with closed, never left open with events skipped; closed when its context
  ends; payloads opaque; and a node id unique and stable for the process.

  **Configuration rides the same log.** A `config_changed` is logged like any
  other event, so the node holding a proxy's stream delivers it and a
  reconnect replays it. 0021's `announced_hash` marker stays, because the
  desired document and its announcement are two transactions: the marker
  settles when the stream logs the announcement, and the announcer, on any
  node, retries one the stream never took.

  One path, and a single node takes it too: Control's single-node coordinator
  delivers the wake-ups in process. A bus built without a store keeps its log
  in its own process with a per-process epoch — exactly M9's broker — and the
  daemon never builds one; tests and a database-less embedding do.

- **M26 — Every north-bound list is bounded by its caller and says where it
  stopped (new).** Eight lists answered a whole tenant, sized by the estate
  rather than by the caller, and others were capped silently, so a caller could
  not tell a complete answer from a cut one (0023). One shape now holds every
  list on the north-bound surface, Control's and a host's (M15). It is settled
  before 0046 makes that surface a compatibility promise (M19), and phases
  0029–0037 built it, list by list (§10).

  1. **The limit is the caller's, within one maximum.** `?limit=` is an
     integer from 1 to 10 000, and absent it is 500. Zero, a negative or a
     non-integer is `400 invalid_request` `{field: limit, problem: invalid}`.
     Above the maximum it is `400 invalid_request` `{field: limit, problem:
     exceeds_maximum, limit: "10000"}`: refused, never clamped. So a page
     holds exactly `limit` items unless it is the last, and nothing answers
     shorter than asked without saying so. The numbers are the ones the
     audit reads always had (`store.DefaultPageLimit`, `store.MaxPageLimit`),
     one default and one maximum for every list, so a client has one rule.
  2. **The cursor is a keyset position, opaque by contract.** `?after=`
     continues a list after the last item the caller was handed, in the
     list's own order. It is never an offset, so a page is stable under
     inserts and deletes: an item added behind the position is not seen by
     later pages, one added ahead of it is, and the item at the position may
     be gone. A cursor is unpadded base64url of
     `{"v":1,"l":<list>,"f":<filter digest>,"k":[<key>]}`, where the key is
     the last item's sort key with each component a string. Callers must treat
     it as opaque, but nothing in it is hidden: it holds nothing the caller was
     not handed. It carries no MAC because a cursor minted on one node is
     presented to another (M5, M25), so a MAC would need a secret every node
     shares. It would buy nothing either: a forged position only reads a list
     the caller may already read whole.
     - **It binds the list, its filters and its order.** `l` names the list.
       `f` is a digest of the canonical filter values, including the order
       direction where a list offers two (`?order=asc`). A cursor from another
       list, under other filters or another order is refused rather than
       misread. So is one whose key has the wrong number of components, or a
       component that does not parse as its kind.
     - **It never carries the tenant (M18), nor a self route's subject.** Both
       are the middleware's, resolved from the caller, and the reader filters
       by them on every page. A cursor is a position, not a scope. Replayed
       under another tenant's path, it continues that tenant's list, which the
       middleware has already let the caller read or refused.
     - **An invalid cursor is `400 invalid_request` `{field: after, problem:
       invalid}`.** No code joins `north.AllCodes`. `invalid_request` with a
       field and a problem is the grammar every malformed parameter already
       uses (M21). A client does one thing with any cursor this server will not
       continue from: it drops the cursor and starts again. A cursor never
       expires. A change to its encoding bumps `v`, which refuses an old cursor
       loudly.
  3. **The answer says where it stopped.**
     `{<list>: [...], "truncated": bool, "next": "<cursor>"}`. `truncated` is
     always present, and `next` is present exactly when `truncated` is true.
     An empty page is `{<list>: [], "truncated": false}`, never `null` and
     never a missing member. Members that describe the list rather than the
     page — `roles`, `liveness`, `fleet_owned_keys`, `ttl_seconds`,
     `floor_levels`, `tenant` — stay, and are the same on every page.

     Some lists are bounded by what one object is, not by the estate or by
     time, and these **need only the signal**: the decisions of one session,
     the certificates one session presented, the records one session's
     algorithm summary reads, the decisions a grant's view samples, and the
     targets or proxies a publish-time finding names. Each keeps its
     server-side bound and takes no `limit` and no `after`. Each answers
     `truncated` when the bound cut it, or `decisions_truncated`,
     `targets_truncated` or `proxies_truncated` where the list sits inside one
     object. A finding's list keeps its first 100, beside `<name>_count`, the
     whole number.
  4. **Every list has one stable total order, and an index serves it.** The
     last component of the order is unique within the tenant, so the keyset is
     total. It is read with a row comparison in the list's direction. The store
     reads `limit+1` rows in one statement to learn whether the list continues,
     so a page is consistent with itself. The keys, by list:
     - **Inventory:** target id; subject id; role, holder kind and holder id
       for role bindings; the group name for groups.
     - **Fleet:** proxy id for proxies, rollouts and declarations; hostname,
       port and platform for rung observations; hostname and port for key
       exchanges.
     - **Policy, grants and the CA:** version, newest first, for bundles;
       created-at and grant id, newest first, for grants; requested-at and
       request id for grant requests; issued-at and serial for certificates.
     - **Audit:** recorded-at, stream and chain sequence for every audit read.

     Where no index served the order, the phase that pages the list adds one
     in a new migration: role bindings, grants and grant requests (their
     indexes had no tiebreak), outstanding certificates, and the audit query
     beyond its first key; and a filter that would otherwise walk the tenant
     gets one too — a group's members (`subjects_groups_idx`, a GIN index on
     the array, migration `0026`). Three orders have no index and are kept.
     `audit/negotiated` pages by each session's latest matching record,
     newest first, then the session id, an aggregate no index can serve, so
     each page re-reads the selection. Its two directions differ, so its
     keyset is written in `HAVING` rather than as a row comparison. That
     selection is a floor, a ban or a negotiated value over a window, narrow
     by construction, and ordering by session id instead would lose the
     recency the runbook reads. `groups` pages the distinct group names of
     the tenant — every name on a subject's groups, a role binding's group or
     a group record — so each page re-reads the tenant's names and keeps
     those after the position; that is bounded by the tenant's subjects
     rather than by the caller, the cost of a list whose items no table
     holds. And `subjects?record=missing` pages the ids a lock or the
     directory's deactivation holds with no subject row (M28): the union of
     the tenant's locks and deactivations, each row's absence checked by the
     subjects' primary key, so each page re-reads the tenant's standing
     denials — bounded by those, which are emergency acts and few, not by
     its subjects.
  5. **A list of two lists is two lists.** A target's rung observations and
     its key-exchange observations are keyed differently. One answer holding
     both would need two cursors and have no single `next`, and its two pages
     would cover different targets anyway. So they are
     `…/fleet/target-observations/rungs` and
     `…/fleet/target-observations/key-exchanges`, each a list, and no route
     answers them side by side.
  6. **A failure is never a short page (M11).** A store or service failure
     while reading a page is a `5xx` with its correlation id, as on every read.
     A page is never cut to what was read before the failure and answered as
     though the list had ended, and no paging answer is ever a `401`.
  7. **A host's lists take the same shape (M15).** `server` offers it, reading
     `limit` and `after` and minting `next`, so a host's list answers as
     Control's do and one client reads both (0030). Control cannot see which
     of a host's routes is a list, so nothing enforces the shape there, and
     `server.Route`'s doc comment says it is expected.

  **A test holds it.** `TestEveryListIsBoundedOrSaysWhyNot`
  (`internal/httpapi/north/bounded_test.go`) walks every `GET` route on the
  router. It fails on a route that is not a paged list, a signal-only list or
  an exemption with a reason, so a route added later fails it until it is one
  of the three, and there is no fourth: every `GET` route Control serves is
  one of them. A host's routes are not walked, because Control cannot see
  which of them is a list (7). Two kinds of route are exempt:
  - a route that answers one object;
  - a list bounded by configuration rather than by the estate. These are the
    sign-in methods, the trust bundle (answered whole or not at all), the
    registered report packs (one entry per registered provider, each its
    provider's catalogue), the extension registry (sealed; its action-handler row carries `started` and
    `start_error` as two fields, still one object per row), the access-context providers and their
    bindings (one per configured provider), and a session's loss (one row per
    gap cause, of which the contract names two).

- **M27 — The north-bound listener is four namespaces, and no path is in two of
  them (new; amends M15, M20, M24).** A host's tenant routes used to be mounted
  at `/api/v1/tenants/{tenant}/<pattern>`, beside every route of Control's, and
  what kept the two apart was a check at start-up against Control's table. That
  check was wrong until `v0.10.0` (0023), and even right it let a host
  wildcard, subtree or `{$}` claim every path Control had not served yet — and
  answer Control's `404` there in the host's own words (M21). A later release
  that served one of those paths either refused the host at start-up on its
  next pin bump or silently took the path from it. So the property holds by
  construction instead:

  | Namespace | Prefix | Holds |
  | --- | --- | --- |
  | Control's API | `/api/v1/`, outside `/api/v1/hosts/` | every route of Control's |
  | a host's API | `/api/v1/hosts/<provider>/` | `tenants/{tenant}/<pattern>` (`AccessTenant`) and `cross-tenant/<pattern>` (`AccessCrossTenant`, M24) |
  | Control's console | `/console/` | the console's shell, assets, deep links and catalogue (0049–0060) |
  | a host's console | `/host-console/<provider>/` | a host's screens, their assets, deep links and catalogue, loaded by Control's shell |

  1. **A tree of its own, carrying the provider.** `/api/v1/hosts/` is one
     prefix an ingress rule or a WAF matches without a wildcard tenant
     segment; the listing and a log line say whose route answered before they
     say which tenant; and the middleware resolves `{tenant}` exactly where it
     always has, from the caller's scope (M18). A reserved segment under the
     tenant prefix would have done neither of the first two. The provider is
     in the path so that two hosts' routes, listing entries and screens never
     collide, and it is `<owner>/<name>` — always two segments, lower-case
     letters, digits and hyphens — so no provider's root can sit inside
     another's. It is a literal, never a selector: no segment a host or its
     caller writes chooses a tenant.
  2. **Cross-tenant reads folded in.** Only a host serves one (M24), so the
     class lives in the host's namespace; a top-level `/api/v1/cross-tenant/`
     would leave a host path outside it and two hosts' reads sharing a
     prefix. The class is still told by its path.
  3. **The API under `/api/v1/`, the consoles side by side.** The API version
     (M19) is one segment for the whole surface, and nothing of Control's has
     a catch-all under it, so the host's API nests there at no cost. A
     console is a single-page app whose history fallback answers a deep link
     it does not know with its index; nested in another console's prefix,
     that fallback would cover the other. So the consoles are siblings, each
     fallback is a subtree of its own prefix, outside every prefix a path is
     Control's `404` envelope, and only the bare `/` redirects — to
     `/console/`, once Control's console is mounted. Every URL a console
     writes, filters included, is under its own prefix. Control's catalogue
     keys carry no `:`; a host's are `<provider>:<key>`, and one equal to
     Control's is refused when it is loaded (M21).
  4. **Held structurally, and walked.** The router refuses a route of
     Control's that can match any path under `/api/v1/hosts/` and a host route
     outside its own root or its class's subtree; the console mount refuses a
     pattern outside its own prefix. `TestEveryPathIsInsideItsOwnNamespaceAndNoOther`
     walks each side's own table — Control's routes, a host's, and each
     console's mounts — and `TestEveryWayAHostCanOverlapControlIsRefusedOrAnswersNothingOfControls`
     tries every overlap shape against every route of Control's at the request
     level. Start-up's check against Control's table — a pattern of Control's,
     a method beside one, a literal under one of its wildcards, a mux
     conflict — stays as defence in depth, held by a test of its own.

- **M28 — A lock, a quarantine and the directory's deactivation are standing
  denials applied above the engine, and an inbound action pulls only levers an
  operator can pull (new; completes M15's *disabled* form for the action point;
  0040 adds the deactivation, the third denial; 0041 confines an inbound
  action).** A **subject lock** and a
  **target quarantine** are standing denials an operator places and lifts on
  the north-bound API and that a registered `ext.ActionHandler` places through
  the same code. While one stands, every authorize call it covers is a deny —
  `EffectDeny`, never an outage (M11), with the reason code `subject_locked` or
  `target_quarantined` — whatever policy, grants or external windows say. The
  **directory's deactivation** of a subject (0040) is the third, below, with
  the reason code `subject_deactivated`.

  **They are not policy inputs.** A rule can match an input or ignore it, and a
  lock a policy author can write around is not a lock. M3 keeps the engine's
  vocabulary closed, and M17 is the precedent for a constraint the decision
  service applies on top of what policy answered. So the decision service reads
  them and decides, and the engine is not asked: the grants are not read, the
  external windows are not probed, and the compiled policy is not even needed,
  so a lock holds when the policy cannot be loaded.

  **They cost the decision path nothing (M5).** A lock is read in the statement
  that reads the subject, and a quarantine in the one that reads the target,
  each a primary-key join: the path sends the statements it sent before, and
  `TestStandingDenialsCostTheDecisionPathNoRoundTrip` counts them. The
  directory's deactivation is a third nullable join in the subject's statement,
  on `directory_links`' unique `(tenant, subject_id)` key, not another query.
  Each has a table of its own and no foreign key, so a login's upsert or `PUT
  …/subjects/{subject}` never clears a lock, a lock outlives a deleted subject
  row and holds for an id with no row at all, and deleting then re-creating a
  subject leaves it locked. A quarantine guards its target instead:
  `DELETE …/targets/{target}` on a quarantined target is `409
  target_quarantined`, because deleting the row would otherwise lift the
  quarantine silently.

  **They are recorded, explained and replayed (M4).** The decision record's
  inputs carry every standing denial that covered the call, whole — when it was
  placed, by whom, the incident and action behind it — and its explanation says
  the basis was `standing`, names the codes, and has no rule. `explain` renders
  that story and refuses a record whose explanation names a denial its inputs do
  not hold. Replay reproduces the deny from the record: a candidate bundle
  cannot allow what a lock denied, and is never reported as flipping it.

  **One service, two callers.** `internal/standing` places and lifts both, for
  the north-bound routes (`POST …/subjects/{subject}/lock` and `…/unlock`,
  `POST …/targets/{target}/quarantine` and `…/release`, all under
  `session:revoke`, the permission whose holders can already end every session
  in the tenant, which is the larger lever) and for the action executor. The
  row and its record (`operator.subject.locked`, `…unlocked`,
  `operator.target.quarantined`, `…released`) commit together; what the act
  owes the revocation stream is published after the commit. A **lock** drops the
  subject's cached decisions and ends their sessions with the holder's reason; a
  **quarantine** drops the tenant's cached decisions and ends none, because it
  stops *new* access (an operator who wants sessions ended has `POST
  …/revocations`). It is `all` for the tenant rather than the keys of the
  decisions made for that target because this server cannot name those keys
  cheaply: a cache key is issued per rule over the components the rule names,
  and the decision record carrying it is not indexed by target, which would
  cost M5 more on every call than a rare emergency act saves. A placed denial
  publishes twice, the second pass one decision budget later, as a grant's
  revocation does (M10): an authorize that read the world just before the commit
  may otherwise record a session or cache an allow after the first pass.
  Lifting publishes nothing — a deny is never cached as an allow — and a lock
  already standing is a `200` that says so and sends its kill again, because a
  publication that failed is only ever repaired by asking.

  **An inbound action is an operator's lever and nothing else.**
  `internal/action` implements `ext.ActionExecutor` over those services and over
  M9's stream and M10's revocation, for the five `ActionKind`s. It is
  idempotent per tenant on `ActionID` — a ledger row (`action_executions`)
  written in the transaction that does the act, serialised per id by an
  advisory lock, M16's rule for an assertion's id applied to an action's: the
  same action returns the first result, sends again what the first owed the
  stream, and writes no second record; another action under the id is
  `KindConflict`. The handler is the actor on every record and every grant row it
  touches (`action-handler:<provider>`, no person), and every execution is
  audited: the act's own record when it did something, `action.unchanged` when
  it found nothing to do, `action.refused` when it refused. An inbound action
  **cannot lock a break-glass subject** (M7): the break-glass path exists so
  that access survives the failure of everything else, and a third party able to
  lock it out holds a denial of service. An operator, acting deliberately,
  still can. Lifting a quarantine is an operator's act only, and a lock's expiry
  is the requester's to drive by executing `unlock_subject` with `IfPlacedBy`
  set to the action id that placed it: that unlock lifts the lock only if that
  action of this handler placed it (its `action_id` and its
  `locked_by_principal`, in one `DELETE`), and otherwise leaves it standing
  (`not_this_lock`), so an expiry cannot lift a lock an operator placed after
  the handler's was lifted. The condition is part of the action's identity in
  the ledger (`action_executions.if_placed_by`).

  **An action is held to the scope its handler hands over (0041).** A handler
  confines an action to what its requester may touch by setting
  `ext.Action.Within` — subject ids, target ids, target labels, each that is set
  holding for everything the action reaches — and Control checks the action's
  reach against it from its own data, inside the transaction that performs the
  act, after the ledger's lock and before the ledger answers, so a repeat is
  checked too. What a kind reaches is fixed: a kill by session, every subject
  and target on the session's decision records; a kill by subject, a lock and an
  unlock, that subject and every target; a revocation, the grant's subject and
  the targets its selector can reach; a quarantine, that target and every
  subject. A dimension a kind reaches whole fails a scope that confines it, and
  a grant's selector is inside a target scope only when it cannot reach outside
  it — it lists hostnames, each naming a held target the scope admits, unless
  its own labels require what the scope requires. The rows the check reads are
  held until the act (targets `FOR SHARE`, the grant as its revocation holds
  it), so nothing it read moves before the act; the decision path takes no such
  lock. An action outside is refused on purpose — `KindDenied`, `out_of_scope`,
  never an outage (M11) — and a confined requester learns nothing outside its
  scope: a selector Control holds nothing for is `out_of_scope` unless the scope
  names it by id alone, and the error names the scope field, never the id.
  The scope is who asked, not what was asked, so it is never stored. An
  operator's levers stay unconfined: an operator's scope is the RBAC of a
  person.

  **A handler that fails to start does not stop Control.** Access must not
  depend on somebody else's automation (M11), so a `Start` that errors,
  panics or does not return is logged at `ERROR` with its provider and the
  error's kind, the extension listing shows the handler registered and not
  started, and Control serves.

  **The directory's deactivation is a standing denial of its own (0040).** A
  registered `ext.IdentitySync` places it through Control's `ext.SyncSink`
  (`internal/provision`) — `DeactivateSubject`, or an upsert with `Active:
  false` — and only the directory lifts it, by an upsert with `Active: true`
  whose time is later than both the last applied write and the instant Control
  applied the deactivation, so a directory clock behind Control's delays a
  re-activation and never shortens one. It is not the lock, because the two are
  placed and lifted by different parties: an operator's unlock must not
  re-admit a person the directory de-provisioned, and the directory's
  re-activation must not lift a SOC's lock. Both can stand at once, and the
  record holds both, the lock first. It is stored on the directory's link row
  (`directory_links`), never on `subjects`, so a login's upsert cannot clear it,
  and a deactivation that arrives before the directory's create is kept there
  and the create provisions the subject already deactivated. The record names
  it whole: `placed_by` the sync (`identity-sync:<provider>`, no person), the
  directory's reason code, the directory's id for the person as its external
  reference and the directory's `source` beside it (0042: one `00u1` is two
  people once two directories feed a tenant), and the text the holder was
  shown. Once it commits, everything the
  subject holds is revoked through the services an operator's levers call,
  with the sync as the actor: its north-bound sessions, API tokens and
  outstanding certificates in the same transaction, then every live or
  scheduled grant (`access.Service.Revoke`, which ends the sessions each
  backed), every pending grant request (the cancel path), and its cached
  decisions and sessions (`cache_invalidate`, then `session_kill`, twice, the
  second pass one decision budget later). The holder sees Control's text, never
  the directory's code. A failure after the commit is `KindUnavailable` or
  `KindInternal`, the deny stands, and the same call finishes the rest; a
  re-activation restores nothing that was revoked (M10). A provisioned
  subject's login through any door is refused while it stands, and a
  north-bound credential of the subject stops authenticating (§6).
- **M29 — The wire posture of this server's own listeners is this server's to
  state and assert, not the ingress's to be trusted with.** Each listener can
  terminate TLS itself, from a `tls:` block in its own section (`south.tls`,
  `north.tls`), and when it does the posture is code here rather than an
  assumption about whatever sits in front: **TLS 1.3 only**; the key exchange is
  **the Go standard library's own set** (`CurvePreferences` nil), which offers
  `X25519MLKEM768` first, so a Go upgrade improves the posture and nothing here
  freezes it; and **`require_hybrid_kex`**, per listener and off by default,
  refuses a handshake whose negotiated group — `tls.ConnectionState.CurveID`,
  read in `VerifyConnection` — is not a hybrid post-quantum one. A block that
  cannot be honoured (a certificate and no key, a file that cannot be read, a
  requirement or a client CA on a listener with no certificate) **refuses the
  start**: a listener that fell back to plaintext because a path was wrong is
  the failure this exists to prevent. Each listener **states its posture on its
  start-up line** — `tls`, `min_tls_version`, and `post_quantum_kex`:
  `required`, `preferred`, or `not-stated-plaintext-listener`, which is the
  honest answer for a listener behind an ingress this server cannot see into.
  A listener with no certificate serves plaintext exactly as before, so no
  existing deployment gains a requirement.

  Why it is a decision: before it, nothing in this repository stated, tested or
  would notice a change in the wire posture, so "is this deployment
  post-quantum on the wire?" had no answer here. It is the key exchange that has
  the deadline — recorded traffic can be decrypted by whoever later has a
  quantum computer — while a signature is worth forging only while what it signs
  is trusted, and this server's target certificates live for minutes (§6). The
  two listeners build their configurations with one constructor
  (`internal/tlsconf`) and share nothing it returns: M2 forbids a shared chain,
  not a shared pure function. A `client_ca_file` requires a client certificate
  and authenticates the **transport only**; mTLS as the south-bound
  *credential* is still M2's intended production form and is not this decision.
  The proxy→target leg is not a listener's: its post-quantum posture is route
  policy, the `algorithm_floor` (§5.2), and its proof is per session, the
  stored `target.algorithms_negotiated` record (§7), so this decision adds no
  knob for it. An operator reads the listeners' posture from their start-up
  lines, the floor in force from the active policy and `GET …/fleet/algorithms`
  (the console's algorithms view, 0058), and what each session negotiated from
  `GET …/audit/negotiated` and the session's records (the console's audit and
  explain views, 0051).

---

## 3. Architecture & repository layout

```
control/
├── cmd/
│   ├── hoplock-control/    # the server binary: one call to server.Main
│   ├── pdpconform/         # black-box contract conformance suite (M1)
│   └── policyctl/          # CLI: validate, simulate, explain, apply a bundle
├── internal/
│   ├── daemon/             # the command line and the bring-up behind server/ (M15)
│   ├── config/             # YAML config loader, and the sections a host owns
│   ├── contract/           # hand-written Go types + handler interfaces for the vendored contract
│   ├── store/              # Postgres repositories, and migrations/ — the embedded SQL
│   ├── policy/
│   │   ├── model/          # the policy bundle: parse, validate, version
│   │   ├── compile/        # bundle -> decision program
│   │   └── eval/           # the evaluator + explanation records (M3, M4)
│   ├── fleet/              # proxy enrollment, heartbeat, zone graph, pathfinding (M6)
│   ├── identity/           # IdP brokers (OIDC/SAML), claim mapping, MFA orchestration
│   ├── credential/         # target-credential brokerage + SSH CA (proxy D6a)
│   ├── decision/           # authorize: assemble inputs, evaluate, snapshot, record; replay, explain
│   ├── authoring/          # the policy lifecycle: validate, upload, diff, activate, simulate (M4, M17)
│   ├── revoke/             # event bus, subscriptions, replay buffer (M9)
│   ├── audit/              # ingest, hash chain, query, retention (M8)
│   ├── archive/            # the audit feed: to a registered ext.ArchiveStore, and under every sink (M8, M5)
│   ├── export/             # delivery to every registered ext.AuditSink, on archive's feed (M8, M5)
│   ├── report/             # the registered report packs: listed, checked, generated, capped (M15, M5)
│   ├── access/             # time-boxed grants, workflow requests, revocation (M10)
│   ├── standing/           # the subject lock and the target quarantine: placed, lifted, published (M28)
│   ├── action/             # the ext.ActionExecutor and the registered handler's lifecycle (M15, M28)
│   ├── provision/          # the ext.SyncSink and the registered identity sync's lifecycle (M15, M7, M28)
│   ├── accessctx/          # external access context: bindings, push, probe; declarative/ (M16)
│   ├── notify/             # operator notifications: the webhook, registered notifiers (M15)
│   ├── extdefault/         # Control's own implementations behind the ext/ seam (M15)
│   ├── instance/           # deployment identity, supervisory registration (M19)
│   ├── console/            # the console's committed build (dist/), embedded and served under /console/ (M20, M27)
│   ├── tlsconf/            # each listener's own *tls.Config, built from its own section, and its stated posture (M29)
│   └── httpapi/
│       ├── south/          # proxy-facing handlers (the contract)
│       └── north/          # admin/operator/CI handlers
├── ext/                    # PUBLIC extension points — the seam Enterprise implements (M15)
├── server/                 # PUBLIC: how a host binary starts Control, adds config and routes (M15)
├── ui/                     # the operator console's source; built into internal/console/dist
│   └── DESIGN.md           # the console's design system — binding, not advisory (M20)
├── contract/               # VENDORED from the Hoplock Proxy repository — read-only (M1)
├── deploy/                 # docker-compose: this server + Postgres + a proxy
├── docs/                   # this plan, protocol, cross-repo protocol, learnings
└── prompts/                # queued and implemented phase prompts
```

The forward-only SQL lives in `internal/store/migrations/` rather than in a
top-level `migrations/`, and the reason is mechanical: `go:embed` cannot reach
outside its own package directory, so a top-level directory would need a
top-level *package* to embed it — and the module's only non-internal packages
are `ext/` and `server/`, each a compatibility promise to Hoplock Enterprise
(M15), which a directory of SQL has no business being. Reading the files off
disk at runtime was the alternative, and it gives up the one-binary deployment
for nothing.

### Component responsibilities

- **`internal/contract`** — the only package that knows the wire shapes of the
  south-bound API. Everything else speaks domain types, so a contract revision
  in the Hoplock Proxy repository lands in one package here. The types are
  **hand-written and tested against the vendored document** rather than
  generated from it: the contract's two open namespaces (`TargetAuth.params`
  and the `device_field.` names inside it) and its one `oneOf`
  (`grant_context.additional_context`, a string or an object and nothing else)
  are shapes a generator renders as `map[string]any`, which would put the
  absent-value discipline back in every caller's hands. What a generator would
  have caught — an enum drifting, a field renamed, a path removed — is caught
  instead by a test that reads `contract/control.yaml` and compares it with the
  constants, in both directions.
- **`internal/policy`** — pure. Parse → validate → compile → evaluate, no HTTP,
  no database, no clock of its own (time is an input). This is the package that
  must be exhaustively tested, because it is where the product's promises are
  kept — and, per M13, the package the language helps least, so its variants are
  closed `Kind` enums that the `exhaustive` linter can check rather than open
  interfaces that it cannot.
- **`internal/decision`** — the composition root for an authorize call: gather
  identity, target labels, grants, fleet path, and connection metadata; evaluate;
  build the snapshot; write the decision record; decide whether to issue a cache
  hint. Latency budget (M5) is enforced here, as a hard deadline on the call and
  by holding the compiled program and the fleet graph **in memory** — a bundle
  is compiled once per version and a graph is three whole-tenant reads, and
  neither belongs on a path a user's handshake is held open for. The decision
  record is written **synchronously**, before the answer is returned: a decision
  this server cannot explain afterwards is one it does not serve, on the allow
  path and the deny path alike (M4). A **standing denial** (M28) is read in
  the statements that read the subject and the target, and decides before the
  engine is asked: the call is a deny with `subject_locked`,
  `subject_deactivated` or `target_quarantined`, recorded with the lock, the
  directory's deactivation or the quarantine whole. The same
  package reads those records back: **replay** evaluates a candidate program over a window of them, pure
  and total — no clock, no store, no provider, every input taken from the
  record — and **explain** turns one into its story, refusing a record it
  cannot explain rather than guessing (§5.6).
- **`internal/authoring`** — the policy lifecycle behind the north-bound
  surface (§5.6): validate, upload, diff, activate (and roll back), apply, and
  simulate. It owns the **publish-time report**: the compiler's rejections
  verbatim, then Control's own findings — satisfiability against what each
  proxy build and each target declared (M17), the restricted-exec interpreter
  and cache-hint checks, the algorithm floor and bans per build — and then a
  registered `ext.PolicyValidator`'s, all in ext's severity vocabulary. A
  finding that names a rule of the bundle is placed at that rule's line,
  whoever said it: the package resolves the line once, from the program it
  compiled, so a validator names the rule by its id and nothing else. It
  reads the fleet and the stored observations and never writes them; what it
  writes is a bundle version, the active pointer, and the operator record of
  each act.
- **`internal/fleet`** — the graph, its liveness, and pathfinding. Owns which
  hop direction is possible right now.

  It also owns the two things that hang off the same rows, because both are
  properties of a proxy rather than of a policy: the **capability store** both
  sources write to (M17 — the proxy build's declared set, and the per-target
  reports `/v1/capabilities/report` accumulates, whose rung and key-exchange
  observations are stored side by side and replaced independently), and
  **configuration
  distribution** — a versioned document per zone and per proxy, composed into one
  effective document per proxy, with rollback and with drift between desired and
  running visible rather than derived. The running side is what the proxy says
  on `POST /v1/proxies/{proxy_id}/config/report`, and the only keys a document
  may carry are the ones proxy D18 makes fleet-owned (§4, "Configuration
  distribution").

  And it owns **everything a proxy reports about a target**, which is the same
  rule stated from the other side: the capability store above, the **host-key
  record** (`/v1/hostkeys/report`, proxy D7) and the **uid allocation cursor and
  its leases** (`/v1/uids/lease`, §4). All three are keyed by target, all three
  arrive on the south-bound listener, and all three are observations rather than
  decisions. Splitting them would put half of one answer in a second package;
  keeping them here is what makes "several names for one host are several
  records" a single known imprecision rather than three.

  It also answers the two proxy-credential questions, for the same
  one-source-of-truth reason: whether a presented **channel token** is one this
  server minted (M22), and whether an offered **key belongs to one of the
  fleet's own proxies** — the chain leg on `/v1/auth/cert` (proxy D11). The second reads the
  enrolled rows themselves through a column generated from `public_key`; a list
  of proxy key fingerprints maintained beside them would drift the first time a
  proxy re-enrolled with a new key, silently, in the direction that
  authenticates.

  The package is split so that the part worth proving is provable without a
  database: `Graph` and its `Path` are pure values over pure inputs, and
  `Registry` is what loads those inputs out of `internal/store` and applies the
  staleness rule. A path is a function of the nodes, the edges, the live relay
  registrations and the clock, and nothing else.
- **`internal/identity`** — who is asking: the south-bound authentication
  conversation, the IdP brokers, the claim mapping, RBAC's vocabulary, and the
  north-bound credential model. It resolves an offered key or a password to an
  identity and owns what the contract makes this server's alone: challenge
  lifetime, poll-rate enforcement, single use, and expiry as a deny (§6). The
  factor itself sits behind an `MFAProvider` seam and the identities behind a
  `Directory` one, and what must NOT move behind either seam is anything about
  the conversation, because that is the same whoever supplies the factor.

  It answers `(Outcome, error)` rather than `(Identity, error)`, and the split
  is M11 made structural: a non-nil error is an OUTAGE with nothing to inspect,
  and a deny is a field on the outcome that only code building one on purpose
  can set. The two cannot be mistaken for each other by a caller in a hurry.
  `BrokerError` is the same split one layer along, for a login: a refusal
  carries a code and a message safe to render, and everything else is an outage.

  `Mapping` is the one place an IdP's vocabulary becomes this server's, and it
  is an allow-list (§6). A directory's vocabulary goes through the same
  function (`Mapping.ApplyDirectory`, 0040), told the directory a subject's
  groups came from, so a group entry that lists directories matches only
  theirs and never a login (0043); and a login through a connector
  tied to the directory (`directory_claim` and `directory_source`) reaches the
  subject the directory provisioned under that source, rewrites nothing on
  it, or is refused. `Role`, `Permission` and `RoleSet` are the whole of
  RBAC's vocabulary, as constants rather than rows. `Principal` is what the
  north-bound middleware puts on a request: its scope map is **unexported**, so
  the questions a handler can ask are "may this principal act in tenant T" and
  "what roles does it hold there" — which is what stops a cross-tenant
  aggregate route from being easy to write (M18). The one question whose answer
  is a set, "in which tenants does it hold P" (`TenantsWith`), is the
  middleware's alone, for the cross-tenant read class, and a source test holds
  it to one caller (M24).
- **`internal/credential`** — the per-tenant SSH certificate authority (proxy
  D6a, §6). It mints over a public key the proxy generated, so no private key
  crosses this API; it holds its own through the `ext.KeyStore` seam, in the
  deployment's one key store (a registered `ext.KeyStore`, else the software
  custodian), so custody can move to an HSM with no second code path, and a key
  that store does not hold is refused (`credential.CustodyError`) rather than
  signed by another; and it says plainly what SSH can
  and cannot enforce rather than implying a hostname scope that does not exist.
  It reaches a proxy through the `brokered-certificate` method and
  `POST /v1/credentials/certificate` (§4, §6), both upstream's
  (`Hoplock/proxy#68`). `credential.LadderEntry` is the one renderer of a
  ladder entry, and a brokered-certificate entry carries policy only —
  `username`, and at most `key_type` and `lifetime_seconds`; a tripwire test
  fails the moment `certificate`, `certificate_serial` or `ca_public_keys`
  appears on one. `CA.IssueForSession` mints per session against a decision
  this server made, and never from memory.
- **`internal/httpapi/south`** — the proxy-facing transport, and the only place
  that speaks both the wire vocabulary and the domain one. It owns the
  middleware chain (correlation ids, the access log that never writes a body, a
  body limit, a request deadline, panic recovery, the proxy credential) and the
  **error mapper**, which is the single place a status code is chosen. Two
  source-level tests keep that structural rather than conventional: one fails
  the build if a third function can construct a 401, the other if a handler
  names a status constant.
- **`internal/httpapi/north`** — the operator-facing transport, and the place
  tenancy is resolved (M18). Its **route table is the enforcement point**: every
  route is registered with an access class and, where it resolves a tenant, one
  permission, and one middleware authenticates, resolves exactly one tenant from
  the principal's scope, and checks that permission before a handler runs. A
  self-scoped route (`AccessSelf`, 0016: a requester's own grant requests, under
  `…/me/`) then resolves the subject from the principal as well, and refuses a
  credential with no person behind it. A cross-tenant read (`AccessCrossTenant`,
  M24, under a host's `…/cross-tenant/` and only there) resolves a set instead of
  one tenant: every tenant in scope where the permission is held, narrowed by a
  selector and never widened, a named tenant that fails refused rather than
  dropped. A handler reads the tenant — on a self route the subject, on a
  cross-tenant read the set — from the request context or not at all, and the
  isolation tests enumerate the router rather than a hand-written list — so a
  route added in a later phase without isolation fails them on the day it is
  added.
  Its errors carry a stable code, typed parameters, an English message and the
  correlation id (M21), which is also why it owns its own 404 and 405 rather than
  letting `http.ServeMux` answer them in prose. Every body it writes goes
  through `writeJSON`, with one exception: a generated report's body
  (`reports.go`), served as the media type of the format asked for, never the
  provider's. Every request is bounded by `north.request_timeout`, except
  `POST …/reports/generate`, whose route carries its own bound
  (`north.report_timeout`, `Route.Timeout`); `withLimits` asks the router which
  route a request will reach, so no other route's bound moves. `withRecovery`
  lets `http.ErrAbortHandler` through untouched, so a report whose body fails
  after its status ends broken rather than with an envelope appended. Its subject and target views
  show a lock or a quarantine and its facts (`locked`, `lock`, `quarantined`,
  `quarantine`), and a subject the directory manages and any deactivation
  (`directory_managed`, `directory`, `deactivated`, `deactivation`), read for a
  page's own rows (M26); `PUT` and `DELETE` of a directory-managed subject are
  `409 subject_directory_managed`; and its extension listing shows whether the
  registered action handler and the registered identity sync started.

  Every list it answers is bounded by its caller and says where it stopped
  (M26). `readPage` (`page.go`) reads `limit` and `after` against the list's
  name, filters and key, and `answerPage` writes the page with `truncated` and
  `next`; the cursor codec beside them is the only one. Beneath them,
  `internal/store` reads `limit+1` rows after the keyset position
  (`store.Page`, `store.Paged`, and `page.go`'s helpers that check a page,
  render its row comparison and scan it), in the list's one total order, which
  an index serves. No paging rule lives in a handler or a reader of its own.
  `TestEveryListIsBoundedOrSaysWhyNot` walks the router and holds every `GET`
  route of Control's to one of three: a paged list, a signal-only list
  (`truncated` and no cursor, for a list bounded by one object), or an
  exemption with its reason, and to nothing else.

  Every answer it writes names every member (§8). `writeJSON` (`errors.go`)
  is the package's one writer, and the package's tests install a probe on it
  (`answerProbe`, nil in production and set only from `export_test.go`):
  `answer_names_test.go`'s `TestMain` walks every body those tests produce
  and fails the package on any exported field with no snake_case `json` tag.
  So a store, fleet or service struct rendered directly fails the build, and
  each answer is a view — `recordView`, `blockedView`, `lossView`,
  `proxyView`, `livenessView` and their kind.

  Control's own routes: federation and the caller's own session under
  `/api/v1/session…`, which run before authentication or need only a live
  principal; and every other one under `/api/v1/tenants/{tenant}/` with one
  permission — the certificate authority; grants and grant requests; the access-context push and the providers and bindings that
  constrain it (`…/access-context/providers/{provider}/binding`); the policy
  lifecycle and simulation (`…/policy/…`, §5.6) and explain (`…/decisions/{id}`,
  `…/sessions/{id}/decisions`); inventory — targets and their labels, subjects
  (a group's members with `?group=`), the tenant's group names (`…/groups`),
  role bindings (one role's or one holder's with `?role=`, `?subject=`,
  `?group=`), the claim mapping, proxies and their enrollment and
  withdrawal, fleet configuration with its rollouts and rollback, the
  algorithm declarations and the target observations; the audit query
  (`…/audit/…`, §7) and its retention; the operator actions (`…/revocations`,
  and the lock and quarantine of M28 under `…/subjects/{subject}/` and
  `…/targets/{target}/`); the registered report packs (`…/reports`, §7);
  and the extension listing (`…/extensions`, whose archive row carries a
  registered archive's lag for the caller's tenant as scalars). Reads take the `…:read`
  permission every reading role holds; each write takes the narrowest
  permission that names it (`policy:write` to upload, `policy:publish` to
  activate, `target:write`, `identity:write`, `fleet:write`,
  `access-context:write`, `session:revoke`, `audit:retain`), so a role's grant
  list reads as what it may change.

  A host binary's routes (M15) enter **the same table**, after Control's and
  through the same registration, **in a namespace of their own** (M27): each
  is `AccessTenant` under `/api/v1/hosts/<provider>/tenants/{tenant}/`, or a
  cross-tenant read under `/api/v1/hosts/<provider>/cross-tenant/` naming a
  permission the auditor holds (M24) — the only routes of that class, since
  Control serves none of its own. A host pattern is relative to that prefix
  and can never leave it (no leading `/`, no `.` or `..`, no empty segment
  before its end), so it takes no path Control serves today or later, and the
  router refuses a route of Control's that could match one of the host's. A
  route names a permission Control defines and answers through a writer that
  renders Control's codes and the ones the host declared — never a `401`,
  which is the middleware's alone (M11). Start-up still refuses a host pattern
  on a path Control serves (its pattern, a method beside it, or a literal under
  one of Control's wildcards), as defence in depth. There is no second router
  and no second chain, so the isolation test enumerates a host's routes on the
  day they are mounted, and the route listing names whose each route is, at
  its full path. The consoles are mounted beside the API through one mount
  point that refuses any pattern outside the console's own prefix —
  `/console/` for Control's, `/host-console/<provider>/` for the host's, which
  `server.Options.Console` hands over and which must serve its catalogue at
  `locales/en.json`, and the manifest of its screens at `screens.json` when
  it offers any — and `/` redirects to Control's once it is mounted (M27).
  A host's handler is handed Control's shell page in its request's context,
  and `north.ServeShell` serves it there and nowhere else: so a deep link to
  a host's screen is Control's page, answered by the host's own fallback
  inside its own prefix, and no path under that prefix is Control's to
  claim.
  `north.CheckConsoles` runs the same mount on a router nothing serves, so a
  host's console that could never mount is refused before start-up reads a
  file, against the real build's catalogue keys.
- **`internal/audit`** — append-only writer, chain verifier, and query API.
  Nothing else writes audit rows. One record is stored twice over: `body` holds
  the canonical JSON the chain hashed, as text rather than jsonb so a verifier
  re-hashes the stored bytes with nothing in between, and every other column on
  the row is a derived index recomputable from it. Session capture lives in a
  table of its own, covered by the chain through a digest inside the hashed
  body rather than by being in it. An operator's act is recorded here too, as
  `operator.<noun>.<verb>` on the control stream, written in the transaction
  that makes the change wherever there is one, naming the actor, the before
  and after, and any warning accepted with it. An inbound action's records name
  the action (`action_id`, `action_kind`, `external_ref`, `reason_code`,
  `provider`) with the handler as the actor (§7). A supervisor's call that
  names the operator it acts for carries `acting_operator` beside
  `principal_id` on every record it writes, as the supervisor's word and never
  as the actor (M19). The before is read in that
  transaction under the tenant's lock on what the act replaces (a policy
  version, a target, a subject, the claim mapping), so two operators writing
  at once leave a chain of records rather than two that each claim the same
  before. A revocation has no transaction — it is an event on the bus — and
  is recorded after it is published. Retention is the one job that deletes
  here, and every pass signs what it leaves behind with the tenant's retention
  key through `ext.KeyStore` (`audit.RetentionKeys`); the verifier checks those
  seals against the same key store, which the daemon and `audit-verify` both
  build from the configuration and the host's registry (§7). With an archive
  registered, a pass also reads how far the archive holds the stream — the
  feed's confirmation, and the captures it confirmed — in its own transaction,
  and deletes or empties nothing beyond it (M8). The chain's link itself is
  computed by `ext.ChainLink`, so an archive verifies what it was handed with
  the code Control's chain uses.
- **`internal/archive`** — the feed to a registered `ext.ArchiveStore` (0025),
  and the one implementation every consumer of the audit store runs on: a
  `Feed` per consumer, the archive's or a sink's (0026). Every committed
  record, one stream's records per batch in ascending sequence, read from the
  store after a position the store keeps per tenant, consumer and stream
  (`audit_feed_positions`), and for the archive alone each capture once its
  record is confirmed (`audit_captures.archived_at`). A nil return moves the
  position, durably and only forward; an error moves nothing and backs that
  stream off alone. A stream is fed by one node at a time by a lease in its
  position row, by the database's clock, so it is correct on several nodes
  without the shared event plane, and two nodes whose turns overlap cost a
  duplicate batch and never a skipped record. Every feed is bounded by the
  batches in flight to its consumer (`audit.archive.max_in_flight`,
  `audit.sinks.max_in_flight`), and a call abandoned at its deadline keeps its
  place until it returns, so a consumer that hangs stalls only its own feed. A
  sink's position begins at a stream's chain start, and one a retention pass
  overtakes is moved past what the pass removed, once, and the run counted in
  its row. It is off ingest and the decision path (M5): the ingester only
  reports the tenants it writes in, which is how a feed learns the tenants
  this process has seen, since the store cannot list them (M18).
  `internal/daemon` builds the archive's only when an archive is registered,
  starts it after the registry is sealed and before the listeners open, and
  stops it before the store closes.
- **`internal/export`** — delivery to every registered `ext.AuditSink` (0026):
  one `internal/archive` feed per sink, named by its `Registration.Provider`
  and keyed `sink:<provider>` in `audit_feed_positions`, so one sink's backlog
  never stalls another's, configured by `audit.sinks.*` alike for every sink.
  It owns no sink: the sinks are a host's (§11). `internal/daemon` builds it
  only when a sink is registered, and starts and stops it as it does the
  archive's feed.
- **`internal/report`** — every registered `ext.ReportProvider`, served
  (0044, §7 "Reports"). It lists each provider's `Reports` for a tenant, each
  provider asked concurrently under the caller's bound, a failed one its own
  entry's error and never a missing entry (M11); and it generates one report,
  asking `Reports` again first and holding the request to the descriptor
  listed for that tenant before `Generate` is called, then holding the
  `Report` to the format asked for. Every provider call runs on its own
  goroutine and a panic in it is a failure, so a provider that ignores its
  context is abandoned at the bound. A counting semaphore caps generations per
  node (`north.max_concurrent_reports`), acquired before either call and
  released when the body is closed — or, for an abandoned call, when the
  provider returns. It knows nothing of HTTP: `internal/httpapi/north` maps its
  kinds and streams the body. `internal/daemon` builds it over the sealed
  registry; with nothing registered it lists nothing and generates nothing.
- **`cmd/policyctl`** — the policy lifecycle from a terminal and from CI, over
  the north-bound API and nothing else: `validate`, `diff`, `apply`,
  `activate`, `versions`, `simulate`, `explain`. It holds an API token, never a
  database credential, and its output is one tab-separated record per line (or
  `-json`), with exit `0` for success, `1` for a refusal the server answered —
  invalid, unaccepted warnings, a flip under `-fail-on-flip` — and `2` for a
  usage or transport error or an outage (`5xx`), so a pipeline can tell "the
  policy is wrong" from "the server is unreachable".
- **`internal/revoke`** — subscriptions and fan-out. Owns event ids and replay,
  and the shared state that makes them the same on every node (M25): the log
  in the store, a per-tenant cursor of how far this node has fanned it out,
  the wake-ups it publishes and reads on `ext.ClusterCoordinator`'s bus, the
  sync that reads the log for a lost wake-up, and the copy of which proxies
  hold a stream on another node, which is what it answers
  `fleet.SubscriptionState` from. Built without a store it keeps its log in its
  own process, which only tests and a database-less embedding do.
- **`internal/access`** — grants: create, read and revoke them, and the requests
  a registered approval workflow decides (M10) — an administrator's, and a
  requester's own (0016), which it refuses while no workflow is registered and
  reads only by a query that names the holder. It is the only writer of
  `grants` and `grant_requests`, and it owns the one translation of a grant into
  the engine's input (`PolicyGrants`), which has no branch on origin. Every act
  is audited through `audit.Emitter` inside the act's own transaction.
  Revocation publishes through `internal/revoke` twice: once at once, and once
  more after one decision budget, so a session whose authorize raced the
  revocation is ended as well. It is split into the half that commits with its
  record (`RevokeWithin`) and the half that publishes (`Finish`), so an inbound
  action's ledger row can commit in the same transaction (0039). Its workflow poller walks the tenants this
  process has seen, because the store cannot enumerate them (M18): the
  configured one, every tenant a proxy has opened its event subscription in —
  reported by `internal/daemon`, which wraps the stream the south-bound listener
  is handed, so neither that listener nor `internal/revoke` imports this
  package — and any in which a request was raised or read.
- **`internal/standing`** — the subject lock and the target quarantine (M28):
  placing and lifting each, in the caller's transaction or its own, with the
  row and its `operator.subject.*` or `operator.target.*` record committed
  together, and what the act owes the revocation stream published after. It is
  the one implementation behind the north-bound lock, unlock, quarantine and
  release routes and behind `internal/action`, so an inbound action reaches no
  lever an operator cannot. It decides nothing on the decision path: that reads
  the rows through `internal/store` and applies them in `internal/decision`.
- **`internal/action`** — Control's side of the inbound action channel (M15,
  M28): `Executor` implements `ext.ActionExecutor` for the five `ActionKind`s
  over `internal/standing`, `internal/access` and `internal/revoke`, idempotent
  per tenant on `ActionID` through a ledger written in the act's transaction.
  A confined action (`ext.Action.Within`, 0041) is checked in that transaction
  before the ledger answers: a reach resolver per kind reads what the action
  reaches from the store — a session's decision records, the grant row and the
  targets its selector names, a target row — holding each row until the act,
  and an action that reaches outside is refused (`out_of_scope`);
  `Runner` calls the one registered `ext.ActionHandler`'s `Start` and `Stop` and
  reports whether it is running. With no handler registered neither exists.
- **`internal/provision`** — Control's side of identity provisioning (M15, M7,
  M28, 0040, 0042): `Sink` implements `ext.SyncSink` over the identity store,
  per tenant, joined on the directory's source and `ExternalID` by a link row
  (`directory_links`) and never on the username, every call idempotent on that
  key and ordered by `UpdatedAt` per key (Control's clock for a deactivation),
  a subject's groups resolved within its own source, with what
  the directory holds reaching `subjects` only through the tenant's claim
  mapping. It is the only writer of a provisioned subject, of the directory's
  links and groups (`directory_groups`), and of the deactivation, which it
  places as a standing denial and follows with every revocation an operator's
  levers make. Every applied call is recorded (`identity_sync.*`) with the sync
  as the actor. `Runner` calls the one registered `ext.IdentitySync`'s `Start`
  and `Stop` and reports whether it is running. With no sync registered neither
  exists. `Recalculator` is built whether or not one is (0043): it brings a
  tenant's directory subjects onto the active claim mapping, through the same
  `derive`, lock order and delivery as a sink write, started by a mapping
  written through the API and by a once-a-minute sweep of the tenants this
  process has seen — the configured one, each a proxy subscribes in, each
  whose mapping is written or read here, and each the sync writes in —
  because the store cannot list tenants (M18).
- **`internal/accessctx`** — external access context (M16): the provider set
  keyed by external system, the per-tenant scope bindings and their internal
  API, the push receiver that admits a window through its binding and creates
  the grant through `internal/access` — and ends one by revoking that grant
  through it, keeping an end that named no window so that an open under its id
  is refused — and the probe path the decision service
  runs inside its budget. It decides nothing about access: what reaches the
  engine is grants. `declarative/` is Control's own provider, configured under
  `access_context.providers` rather than coded.
- **`internal/notify`** — Control's outbound webhook and every registered
  `ext.Notifier`, with one queue and worker per destination: nothing waits on a
  notification and nothing fails because of one. It is Control's core answer at
  the Notifier seam (M15), so a registered notifier adds a channel beside the
  webhook rather than replacing it.
- **`internal/extdefault`** — Control's own side of the extension seam: what
  this repository registers into an `ext.Registry` before the server starts, so
  a deployment with no Hoplock Enterprise present is a complete product rather
  than a set of holes (M15). It is a separate package from `ext` because `ext`
  is what Enterprise imports and stays interface-only; a default belongs on this
  side of that line. Most of Control's answers are *not* here and that is the
  design: where Control's behaviour when nothing is registered is its own core
  code path — the local audit store, manual grants, its own software keys, the
  compiler's checks — the seam is additive and there is no default to register.
  What lands here is the narrower set where everything above the seam goes
  through it, which today is the single-node cluster coordinator.
- **`server`** — how a host binary starts Control (M15), and the second of the
  module's two public packages: a compatibility promise exactly as `ext` is. It
  is a façade — `Main`, `Run`, `Options` (with `Options.Started`), `Route`,
  `Access`, `Console`, `ServeShell`, `Caller`, `CallerFrom`, `WriteError`,
  `ReadList`, `List` (with `List.Write`), `DefaultListLimit`,
  `MaxListLimit`, `ReadFleetSize`, `FleetSize` and `ErrNoFleetSize`,
  forwarding into `internal/daemon` and `internal/httpapi/north`, where every
  check a host can fail lives. A host gets Control's whole command line,
  top-level configuration sections of its own, north-bound routes of its own
  behind Control's middleware — tenant routes and cross-tenant reads (M24),
  under `/api/v1/hosts/<provider>/` and nowhere else (M27) — Control's error
  envelope, a console of its own (`Options.Console`: patterns, the keys
  of its catalogue, whether it offers screens, one handler) under
  `/host-console/<provider>/` and nowhere else, served without Control's
  authentication as Control's console is, whose catalogue Control's shell
  loads and whose screens it lists and renders, each deep link to one
  answered with Control's page through `ServeShell` — and a count of the
  proxies enrolled with the deployment (`ReadFleetSize`, 0076): inside its
  routes and a report provider's calls for exactly the tenants the request
  covers, projected by north before the handler sees it (M18, M24), and on the
  context the daemon hands `Options.Started` for every tenant;
  `ErrNoFleetSize` everywhere else. Its lists
  answer in Control's bounded shape (M26.7): `ReadList` and `List.Write` go
  through north's `ReadHostPage` and `WriteHostPage` into the same `readPage`
  and page body Control's lists use, so one codec, one limit rule and one set
  of refusals serve both, and a host list's cursor names `<provider>:<name>`,
  which no Control list name (they have no `:`) can equal. Both fail closed as
  `WriteError` does. Control cannot see which host route is a list, so
  `Route`'s doc comment states the expectation and nothing enforces it. It does not get a cross-tenant write, a permission or role of
  its own, a `401`, a south-bound route, or a write into Control's audit
  chain. Nothing in this module but
  `cmd/hoplock-control` imports it, that command imports nothing else of the
  module's, and `ext` imports nothing from it: three import-graph tests.
- **`internal/daemon`** — the command line and the bring-up behind `server`:
  subcommand dispatch, both listeners, and the wiring of every service,
  including starting the registered action handler and the registered
  identity sync after the registry is sealed and before either listener opens,
  and stopping them before they drain, and then calling a host's
  `Options.Started` once, before either listener opens, on a context that is
  the server's lifetime and carries the deployment-wide read of the fleet's
  size (0076). A `Start` and `Started` alike that panics or has not returned in
  30 seconds is logged at ERROR and Control serves; no subcommand calls
  `Started`. Every
  way a host can be wrong is refused before the configuration file is read, a
  database opened or a port bound. A host's configuration sections are accepted
  by every subcommand, and handed to the host, before the registry is sealed,
  by the daemon and by the subcommands that need what a host registers — the
  retention commands, the `ca` commands, and `identity connector-put
  --directory-claim --directory-source`, which is refused while no identity
  sync is registered — so an extension a host builds
  from its section can still be registered. It resolves the deployment's key
  store once (`buildKeyStore`: a registered `ext.KeyStore`, else the software
  custodian, else none) and hands that one value to the certificate authority
  and to the retention keys, which a source test holds.
- **`internal/instance`** — this deployment's own identity and version set,
  its health at the three levels it has (the deployment, each node, each
  tenant's proxy fleet), the supervisory feed, and the outbound registration
  client that makes it supervisable (M19). The identity is one row in the store
  (`deployment`), never a node's; each node writes a report
  (`deployment_nodes`) every `instance.report_interval`; health is computed on
  demand through a store pool of its own (`instance.health_connections`) at most
  once per `instance.health_interval`, so no poller can reach a connection the
  decision path needs (M5). The enrolled count a host reads
  (`CountEnrolled`, 0076) is made the same way, through the same pool and at
  most once per the same interval, every caller inside it sharing one count
  made on a context of its own, a failure returned and never kept; it is every
  tenant's, and north projects it onto a request's tenants before a handler
  sees it. It is a *client* of something above it, which makes
  it the only package here that dials outward on the management plane; it may
  never be reachable from the decision path, and a test drives authorize while
  the supervisor is absent, unreachable, failing and hanging, and while a
  revoked registration ends to a supervisor that has stopped reading, to hold
  that. The north-bound API's version and its negotiation are
  `internal/httpapi/north`'s (`apiversion.go`); the registration protocol's
  version is this package's (`ProtocolVersion`, on `hello`); and
  `docs/API-VERSIONING.md` is the promise for both, the registration
  protocol's rule written beside the north-bound one.
- **`ui`** — the operator console, a north-bound API client with no privilege of
  its own (M2) and no database access at all, built from embedded assets so a
  deployment stays one binary. Its source is `ui/` (TypeScript, React, Vite);
  its build is committed to `internal/console/dist`, which `internal/console`
  embeds and serves under `/console/` (M27) — files and a history fallback,
  never a route — so `make build` needs no Node, and CI rebuilds it and fails
  on any difference. Every call it makes names a route of the north-bound
  table (`ui/src/api/routes.ts`) — or, from a host's screen, one of the
  host's own routes under its namespace — with the operator's own session
  cookie. Its other requests are a host's: its catalogue, and the manifest
  and modules of its screens. When the host hands Control a
  console, the shell's page names the host and its catalogue's directory on
  `<html>` before the first paint (`data-host`, `data-host-catalogue`, as it
  names the stripe), and the shell loads `<locale>.json` from there, keeping
  only `<provider>:<key>` keys (`ui/src/i18n/host.ts`); with no host console
  the page is the build byte for byte and nothing is requested under
  `/host-console/`. When the host offers screens the page names their
  manifest too (`data-host-screens`), and the shell lists each entry it
  accepts in its navigation, after Control's own, for an operator holding
  the permission the entry names, and renders the screen by importing its
  module from the host's prefix and handing its default export a kit —
  Control's React, its component set, the host's catalogue, the locale
  helpers, the API client, the tenant and links under either prefix
  (`ui/src/host/`; `kit.ts` is a promise to a host's screens as `server` is
  to its Go). The API client sends `Hoplock-Api-Version` only for a call
  that declares it (`Call.apiVersion`, M19): a host's screen declares, per
  call, the version it reads, on Control's routes and its host's alike,
  because it is served by whichever release its host pins; Control's own
  console declares none, because it ships with the API it calls. An entry
  it cannot accept, a manifest that cannot be loaded and a module that fails
  are each a named gap or the host's error state, never Control's outage
  (M11). Its visual design is governed by `ui/DESIGN.md`
  and is enforced rather than reviewed by eye (M20) — statically, and in a browser over a
  registry of screens against a server on a seeded database (`ui/e2e/`) — the
  fixture host `ui/e2e/fixture/host`, Control with an `ext.IdentitySync`, an
  `ext.ActionHandler`, two `ext.AuditSink`s and two `ext.ReportProvider`s
  registered as a host registers its own (M15), and a host console whose
  catalogue names a pack's report and parameter and which offers one screen
  of its own, so a directory's subjects are
  provisioned through the real sink, the Extensions and Reports screens read
  real registrations, and nothing the server binds is a test path; where the
  design encodes a
  decision from this plan — a deny and an outage are different things (M11), a
  rolling upgrade is in progress and not a fault (M19) — the design document
  says which decision and why. It is also the **only** layer that localises
  (M21): it holds the string catalogues, and everything beneath it stores and
  transmits codes.

---

## 4. The south-bound API (the contract)

The contract is upstream (M1). This server implements every endpoint the proxy
calls, and the conformance suite is the definition of "implements":

| Path | What this server must do |
| --- | --- |
| `POST /v1/auth/cert` | Resolve an offered key/certificate to an identity with claims, or deny — where the key may be a **user's** or one of the **fleet's own proxies'** (a chain leg, below) |
| `POST /v1/auth/password` | Verify, then own the MFA conversation: return `authenticated` or `mfa_required` + a challenge |
| `POST /v1/auth/mfa/poll` | Resolve an outstanding challenge; deny on expiry or unknown token |
| `POST /v1/authorize` | Evaluate policy **for the asking hop** (`conn.proxy_id` + `conn.hop_trail`); return `401` or the whole-connection snapshot + `decision_id` (+ optional cache hint) |
| `POST /v1/hostkeys/report` | Record a reported target host key and answer with the trust decision, plus an optional cache hint (§5.4) that lets the proxy stop re-reporting that exact key |
| `POST /v1/capabilities/report` | Record what the proxy observed of one **target**: the enforcement rungs it can take (dated by `observed_at`), its key-exchange level (`kex`, `Hoplock/proxy#69`), or both. Replace each stored observation only with one the report carries; answer `accepted` and, optionally, when to report next |
| `POST /v1/uids/lease` | Grant a proxy an **exclusive block of ephemeral uids for one target** out of a per-target allocation cursor that **only ever advances**; `409` when the cursor has reached the top of the range |
| `POST /v1/credentials/certificate` | Sign the public key a proxy generated for **one session**, as a user certificate bound to a decision this server made, for a route whose ladder names `brokered-certificate`; `401` when it will not mint for that decision, `503` when the tenant has no authority (§6; `Hoplock/proxy#68`) |
| `POST /v1/logs/batch` | Idempotent bulk ingest into the audit store; `202`. A `400` refuses the whole request and stores none of it, and it costs the proxy the refused record, which it sets aside and reports in a `logging.gap` rather than retrying (§7, `Hoplock/proxy#71`). `session_id: ""` is accepted on any kind |
| `POST /v1/logs/priority` | Single critical record, durable before the ack; `200`. A `400` costs the proxy that record, set aside and reported, as on the batch path |
| `GET /v1/proxies/{proxy_id}/events` | Long-lived NDJSON revocation stream with heartbeats, replay, and `resync` — and `config_changed`, which names a proxy's desired configuration document without carrying it (proxy D18) |
| `GET /v1/proxies/{proxy_id}/config` | Serve the proxy's **current** desired configuration document: `200` with the document and its `hash` as the `ETag`, `304` when `If-None-Match` names the hash still desired, `204` when nothing is published for it, `404` `not_enrolled` for an id the registry does not hold (proxy D18) |
| `POST /v1/proxies/{proxy_id}/config/report` | Record which document the proxy is **running** and what became of the desired one (`state`, `restart_required`, `last_error`); answer `accepted`. This is the running side of drift (proxy D18) |
| `POST /v1/proxies/{proxy_id}/relay-registrations/report` | Record the **complete** set of proxies holding a relay registration with the reporting one, as a replacement, and answer `accepted` with `report_after_seconds` (proxy D11, M6; `Hoplock/proxy#83`). The report is not a liveness signal: see "Relay registrations", below |

Seven obligations are easy to miss and are graded by the conformance suite:

- **The priority ack means durable.** The proxy acts on a critical security
  event knowing this server recorded it. Acking before the write lands turns
  that guarantee into a lie that only shows up after an incident.

  **Nothing on the contract reads a record back, and that is deliberate**
  (upstream `Hoplock/proxy#56`, merged): a proxy writes logs and never queries
  them, so an operator read API on `/v1` would be one every Hoplock Control
  implements and no proxy calls. The same answer covers publishing an event,
  which gap recovery needs in order to be gradeable at all. Both guarantees are
  therefore observable only through paths **this server** exposes outside `/v1`,
  and the conformance suite takes them as inputs — `logs.read_url` and
  `events.publish_url` — which this server serves on the north-bound surface
  under scoped API tokens (`GET …/audit/records/{record_id}`,
  `POST …/revocations`; M2). Neither is a licence to add the endpoint to `/v1`.
- **Answer within the vocabulary the proxy declared.** Every policy field is
  additive within a vocabulary and carries a documented absent-value default, and
  in exchange the proxy **fails a session closed on an authorize field it does not
  understand** rather than dropping it — an unknown field may be a restriction,
  and a dropped restriction is a silently widened session. The proxy therefore
  sends `policy_version` on the authorize request, naming the highest vocabulary
  it implements, and this server MUST NOT answer with policy fields introduced
  after it.

  This is the obligation that fails the worst: get it wrong and every session
  through a proxy of another build breaks at once, as an outage rather than a
  deny. A server holding policy it cannot express within the declared version
  says so (`5xx`, M11) instead of sending fields that will be refused.

  **This server serves exactly one vocabulary: the vendored document's** (0064).
  Hoplock Control ships with its proxy, and the two move together: there is no
  installed base of older proxies to answer, so a fleet mid-upgrade is a
  **rollout-ordering problem rather than a code path**. A vocabulary change is a
  coordinated cutover of proxy and server, and until a proxy of the other build
  is replaced every session through it is refused — loudly, and visibly before
  any user finds it (below). Three answers, and they stay three:

  - **`policy_version` absent, or below the field's `minimum`:** `400
    invalid_request` (below).
  - **`policy_version` is the one this server serves:** answered as the policy
    says. The assembly takes no version at all, so it has nothing to thin —
    `TestOnlyTheGateReadsTheDeclaredVocabulary` holds that only validation, the
    gate and the two records read the declared number.
  - **Any other `policy_version`, lower or higher:** a `5xx`
    (`policy_version_unsupported`) naming the number the proxy declared, the
    number this server serves, and the `proxy_id`, so the operator reading it
    concludes "this proxy is the wrong build" rather than "the server is
    broken". Never `401`, because a mismatch says nothing about the user (M11);
    never a thinned `200`, because dropping a permission is merely wrong and
    dropping a **restriction** is a breach. The gate runs after validation and
    before anything is read, so the answer is the same on every route — a
    route the policy denies included — and a wrong build is never told `401`
    on one target and `5xx` on the next.

  That is **stricter than the contract requires, never looser.** The contract
  sanctions a `5xx` naming the mismatch for a server that cannot express its
  policy in the declared vocabulary, and leaves a server free to answer an older
  vocabulary every route it can express — which the proxy's `cmd/mock-control`
  does, route by route. Until 0064 this server did the same, with tiers (`5` for
  a ladder naming `brokered-certificate`, `6` for a floor or a ban); every route
  a tier refused is refused here too, and so is every route a tier served below
  the current vocabulary. A future need to serve a second vocabulary — an
  installed base this product does not have — would bring that back as a
  deliberate decision, with a per-field table this server must then keep true
  for every field. It needs the argument above, not just the conclusion: the
  refusal is loud because a dropped restriction is a breach.

  **The wrong build is named before a user finds it.** What each proxy declares
  is recorded on its row as its `contract_version` before the gate can refuse
  it (`fleet.RecordDeclaredVocabulary`, bounded by M5 like the algorithm
  declaration), and one judgment, `fleet.VocabularyUnsupported`, says which
  proxies are refused: the fleet view marks each
  `contract_version_unsupported`, the tenant's fleet summary counts them and
  goes `degraded` with the reason `proxies_contract_unsupported`, the
  pre-publish query's verdict for each says it can serve no route, and the
  publish-time report warns `satisfiability.contract_version_unsupported`,
  naming each. A proxy that has declared nothing is none of these (M17).

  **The vocabulary is `6`, and the vendored document is `4.8.0`**
  (`hoplock/proxy@0dd808a`, vendored by 0074). Read both out of
  `contract/control.yaml`, never from this line. Each is spelled **once** in
  the tree, in `internal/contract/version.go` (`PolicyVersion`,
  `DocumentVersion`, and `PolicyVersionMinimum` for the field's `minimum`), and
  `TestTheNumbersAreTheVendoredDocuments` reads every statement of the current
  vocabulary, the field's `minimum` and `info.version` out of the vendored
  document and fails when any disagrees — so a `make contract-sync` that moves
  either number stops there, and a human decides what the new number means for
  this server. `TestNoSecondVersionLiteral` keeps every other file — code,
  fixtures, deployment manifests, seed data, the console's e2e fixtures — from
  spelling either. The history of the two numbers: `Hoplock/proxy#56` made the
  document `4.1.0` (a field on the event stream), `#65` `4.2.0` (fleet
  configuration, proxy D18), `#66` `4.3.0` (the `default` algorithm-profile
  tightening), `#68` `4.4.0` and vocabulary `5` (the `brokered-certificate`
  method, §6), `#69` `4.5.0` and vocabulary **`6`** (the algorithm floor and
  bans, §5.2), `#71` `4.6.0` (what a `400` from a log endpoint costs, and
  `session_id: ""` on any kind, §7), and `#72` `4.7.0`
  (`capabilities.algorithm_profiles`, §5.2, M17), and `#83` `4.8.0` (the
  relay-registration report; "Relay registrations", below). That the document moved
  while the vocabulary did not is the normal case rather than an anomaly.

  **`policy_version` is REQUIRED on the request, with no absent-value default.**
  A request that omits it is refused — `400 invalid_request`, not a guessed
  version and not a `401` (M11) — because a proxy that cannot say what it is
  able to read is one this server would have to guess for, and the guess decides
  which restrictions get silently dropped. That is a different answer from the
  mismatch `5xx` above and must not be folded into it: a declared wrong version
  is a rollout problem, an absent one is a malformed caller. 0008 builds both,
  0002 grades both.

  **The document version and the negotiated vocabulary are two numbers, and
  neither is derived from the other.** `policy_version` governs `/v1/authorize`
  **and nothing else** — that is the response the proxy decodes strictly, and so
  the only place an unknown field could be a dropped restriction. Three kinds of
  contract change therefore move `info.version` without moving the vocabulary,
  and this server must absorb all three:

  - **A field on another endpoint.** `HostKeyReportResponse.cache` (§5.4) is the
    contract's own worked example: a proxy that has never heard of it ignores it
    and keeps reporting every connection, which is correct behaviour rather than
    a thinned answer.
  - **A whole new endpoint.** `POST /v1/uids/lease` is outside the number
    entirely, because the number gates a vocabulary rather than a surface.
  - **A tightening.** `TargetAuth.params.username` is required on every
    credential method the contract defines (§5.2), and a route omitting it is
    refused at the first authorize call. A tightening adds no field and changes
    no field's meaning, so it is **not expressible through the version at all**:
    a proxy that was never told parses the route exactly as it always did. The
    contract announces it as a break instead. There is therefore no version at
    which omitting it is correct and nothing here may offer one — 0005 rejects
    it at authoring time, 0008 before the response is written, 0002 grades it.
    The contract carries a second break since `Hoplock/proxy#66`:
    `algorithm_profile: default` now means the SSH library's secure set
    (§5.2). No parser sees a difference, so it bites at the target's handshake
    rather than at the authorize call, and nothing on this side can refuse it
    early. What this side owes is guidance to the policy author (§5.2).
    `Hoplock/proxy#71` is a tightening of the other kind, on this server and
    on the log endpoints. A server MUST accept `session_id: ""` on any kind,
    and it may answer `400` only for a record it will never store, because the
    proxy now sets a refused record aside rather than retrying it (§7). No
    field changed on the authorize response, so the vocabulary did not move.

  One supported vocabulary is therefore **not** a promise that the answerable
  shapes stand still, and the tie keys off the vendored document, never off the
  number.

  **A fourth kind moves both numbers, and it is the kind the mechanism exists
  for.** A new field or a new enum value inside the authorize response is
  vocabulary. An unknown `target_auth_ladder[].method` refuses the whole
  response rather than being skipped as a rung, so a proxy that does not know
  a method must never be sent it. `#68`'s `brokered-certificate` is the live
  case for a value: it moved `policy_version` from `4` to `5`. `#69`'s
  `algorithm_floor` and `algorithm_bans` are the live case for fields: they
  moved it from `5` to `6` in one revision. What `#69` and `#72` added to the
  request's `capabilities`, and what `#69` added to the capability report,
  moved only the document, because the number governs none of it. The next such
  revision is a sync that moves `PolicyVersion` (the tie test stops it until it
  does) and, with it, which proxies this server answers: every proxy still
  declaring the old number is refused from that deploy on, and is named in the
  fleet view as it is.

  **The floor has a per-level form of the same rule, and it is a capability
  rather than a version.** This server MUST NOT send an `algorithm_floor`
  level that the asking proxy did not declare in
  `capabilities.algorithm_floors`, and an absent declaration declares none.
  The rule covers a level added in a later build, which the number alone
  cannot: a proxy declaring the served vocabulary may enforce fewer levels than
  the contract names. A route whose level the proxy did not declare is refused
  as a rung the build cannot provide is refused (M17, §5.2), and the operator
  looks at that proxy's build rather than at the rollout. The floor is never
  stripped to make the route fit.

  **A ban has the same per-proxy form** (`Hoplock/proxy#72`). The proxy
  refuses a route whose bans leave an axis nothing to offer, judged on its own
  build's lists, and it declares those lists on every request
  (`capabilities.algorithm_profiles` beside `algorithm_floors`). So this server
  judges a route's bans against the asking proxy's declaration and refuses the
  route to exactly the proxies on which an axis would be left empty, as a
  capability shortfall (M17, §5.2), whatever version they declared. The ban is
  never stripped to make the route fit.

  **The drift check keys off the checksum in `contract/UPSTREAM`, never off
  either number** (0002, 0064). Nor may anything assume the document version
  only rises: the collapse noted below moved it **down**, `4.3.0` → `4.0.0`,
  while the vocabulary stood still at `4`, and `#66` then moved it back to
  `4.3.0` — so two different contracts have carried that string, and a version
  string identifies no document. `#65` is also the contract's own proof that a
  new event **type** needs no bump: "a proxy ignores a type it does not
  recognise" was already in `RevocationEvent.type`, and it is what licenses
  `config_changed`.

  **The conformance suite grades this in two layers** (0002, 0064), and they
  must stay apart. The **contract's** cases run against every server: an absent
  `policy_version` is `400`; the lowest vocabulary the field admits is refused
  with a `5xx` naming it or answered with nothing dropped; a route carrying
  `brokered-certificate`, a floor or a ban is never answered to it. **This
  server's** cases run only where its expectation file says
  `authorize.vocabularies: single`: every other vocabulary, lower and higher, is
  refused on every route, a deny route included, naming both numbers and the
  proxy. The proxy's mock says `per-route`, and its one case of that layer —
  one vocabulary below the current one, a floor or a ban refused and everything
  else answered — runs only there. A case moved up a layer is how one of the two
  CI legs starts failing for no reason anyone can see.

  **One live vocabulary, and removing versions is not removing versioning.**
  Upstream `Hoplock/proxy#53` (merged) collapsed the contract: it deleted the
  superseded vocabularies and the entire revision history from `api/control.yaml`
  and `api/README.md`, so both documents now read in the present tense with no
  "since version N" annotation on any field and no revision sections to cite.
  Proxy and Control ship together and no older peer has ever been deployed, so a
  shape kept alive for one was debt bought for nothing. 0064 is the same argument
  made on this side.

  **What neither touched is the mechanism.** `policy_version` is still on the
  wire, still required, still read on every authorize request; the
  MUST-NOT-answer-above rule still stands; the `5xx` for a proxy this server
  cannot serve still stands, and is now the answer to every vocabulary but one.
  The mechanism is what carries the **next** vocabulary, and a revision
  *replaces* the current one rather than running beside it. A session that reads
  "one vocabulary" as "there is nothing to negotiate" would delete the only thing
  standing between a proxy of another build and a silently widened session:
  this server narrows what it *supports* to one value, and removing the field
  would take a contract change (§3.2 of `docs/CROSS-REPO-PROTOCOL.md`).

  **The `device_field.<name>` namespace is not a version axis** (§5.2). It is
  deliberately open, so a name inside it is not a new policy field and demands no
  bump, and one supported vocabulary is not one closed set of device fields:
  nothing version-shaped may gate a device field, because there is no version to
  gate it on, and collapsing the two would break every customer-written driver
  (proxy D13).

  What makes that openness safe is the layer below: the proxy skips a rung whose
  fields its driver does not declare, so a field an enforcing proxy cannot honour
  costs the rung rather than widening the session. Which proxy can honour which
  field is a **capability** question (M17), answered from the fleet registry, not
  from `policy_version` — and on a one-rung ladder the cost of getting it wrong is
  a denial, so the check belongs on the issue path. The enforcement vocabulary
  widens that question rather than changing it: an enforcement rung depends on the
  **target** far more than on the proxy, which is what the capability report below
  exists to answer.
- **A capability report is an observation, and it constrains rather than
  grants.** The proxy probes a target it has just logged into and reports, on
  `POST /v1/capabilities/report`, which enforcement rungs that
  target can actually take. This server accumulates those reports (0006, M17) and
  uses them — together with the proxy build's own `AuthorizeRequest.capabilities`
  — to constrain what a policy author may choose per route.

  It is the authorize response, never the report, that authorises a rung. That is
  what makes a **stale, undated, or entirely absent** record safe, and those three
  are deliberately **one case**: they provide nothing that has to be *applied*,
  they leave untouched every rung that needs nothing of the target (the two
  proxy-side defaults and an attested rung), and the proxy re-checks the rung
  against the live target when it provisions. So the worst a stale record can
  cause is a refused session — never a session running below the rung its own
  audit record claims. A stored record with no `observed_at` is treated as
  stale, because a capability with no date has no shelf life.

  **One endpoint carries two observations, each with its own date, and they are
  merged rather than clobbered** (`Hoplock/proxy#69`). Beside the rungs
  (`execution`, `reach` and `detail`, dated by `observed_at`), a report may
  carry the target's **key-exchange observation**, `kex` {`floor_met`,
  `negotiated`, `offered`, `observed_at`}. `floor_met` is the highest
  `algorithm_floor` level the target was seen to meet, or `none`. The proxy
  makes the observation on every handshake, for every credential method, and
  sends it as a report of its own, off the session path, only when it holds no
  fresh one or when `floor_met` changed. A report carries the rung observation
  exactly when it carries `observed_at`, and the key-exchange observation
  exactly when it carries `kex`. This server replaces each stored observation
  only with one the report carries. So a key-exchange report, which has no
  rungs in it, never reads as "this target can take no enforcement rungs", and
  a rung report never erases a target's key-exchange level. A report with
  rungs or `detail` and no `observed_at` is refused with `400`, because an
  undated observation cannot be placed against the one this server holds, and
  so is a report that carries neither observation. The key-exchange
  observation grants nothing either. The handshake re-checks the floor every
  time, so a stale observation costs a refused session and never a session
  below its floor. It is what lets an author see, before raising a route's
  floor, which targets the raise would break: the publish-time report warns
  from it, and `GET …/fleet/target-observations/key-exchanges` serves it a
  page at a time, beside the rung observations at `…/rungs` (M26.5). The
  console shows it where the decision is made: inside the publish-time
  report's floor findings (0058). The key-exchange observation is stored by host and port
  (`target_kex_observations`), never by platform, because the proxy's report
  names no platform.

- **The uid allocation cursor only ever advances, and nothing is ever
  reclaimed.** The non-reuse floor under an `ephemeral-user` account's uid lives
  **here**, not on the
  target: `POST /v1/uids/lease` grants a proxy an exclusive block
  `[uid_from, uid_to)` for one target, out of a per-target cursor this server
  advances **under a lock, on grant**. The whole storage requirement is one
  integer per target.

  The invariant is the entire endpoint:

  > A uid inside a granted block is never inside any other grant — for this
  > proxy or any other, ever again — whether the block was **used, abandoned,
  > or allowed to expire**.

  It follows that there is **no release call and nothing to reclaim**: a server
  that "recycled" an unused block to save uids would silently break the one
  guarantee the endpoint exists for, that a fresh ephemeral account never
  inherits ownership of the files a torn-down one left behind. `term_seconds`
  bounds how long the proxy keeps *allocating* from a block; it is not what
  makes the uids non-reusable, so an expired block is one this proxy stops
  using, never one this server hands to somebody else.

  Two consequences this server owns. **`observed_floor` may only ever raise the
  cursor, never lower it** — it is a target's word relayed by the proxy, so it
  is this server's to clamp or ignore, and the exposure is worth stating: root
  on a target can report a large floor and burn that target's range. That is
  the availability side of an invariant that already prefers refusing to
  reusing, and it reaches no other target. And **a cursor that has reached the
  top of its range answers `409`**, which the proxy treats exactly as an
  exhausted block: outage-class, nothing provisioned, and the remedy is the
  operator's.

  **This is not on the decision path and does not dent M5.** The call is made
  once per *block*, not once per session — there is no per-session write and no
  read-modify-write where latency is measured.

  **The floor is deliberately NOT a field on the authorize response**, and this
  is the reasoning to keep rather than the conclusion. `/v1/authorize` is
  **cacheable** (§5.4) and the proxy serves a cached decision while this server
  is unreachable — so a floor carried on it is replayed from whenever it was
  cached, and **a stale floor is a lowered floor**, which is precisely the uid
  reuse the mechanism exists to prevent. The same disqualifies anything else
  cacheable, including the `cache` hint on the host-key response: the property
  that rules it out is cacheability itself, not which endpoint it rode on. A
  lease is exempt for one reason only — it is **exclusive**, so replaying it
  grants the same block to the same proxy, and replay is harmless rather than
  merely unlikely.

  None of this is about `algorithm_floor` (§5.2), which shares only the word.
  That floor is authored policy rather than a high-water mark, so it rides the
  cacheable decision on purpose (§5.4).

  The operational consequence of not implementing the endpoint is stated rather
  than discovered: **a Control that does not serve it refuses every
  `ephemeral-user` route in practice**, because the proxy fails **closed**
  rather than falling back to a floor it cannot trust. It is the one place an
  otherwise purely additive revision is not optional for us.

- **Heartbeats are liveness, and their absence is a signal.** A proxy that
  stops hearing them reconnects and, past its staleness threshold, stops serving
  cached decisions entirely. A server that stalls its heartbeat writer degrades
  the whole fleet to uncached — correctly, but for the wrong reason.

  **This is two obligations, not one** (upstream `Hoplock/proxy#56`, merged).
  The stream now carries `RevocationEvent.heartbeat_interval_seconds` — the
  interval the server says it is keeping **now** — so "within the interval the
  server advertises" is a claim read off the wire rather than a number typed
  into a conformance harness. This server must keep the interval it advertises,
  **and** that interval must be within the ceiling of **10 seconds or less**, so
  that two consecutive intervals fit inside the proxy's 20s reconnect timeout
  and one lost heartbeat is not mistaken for a dead stream. Meeting either half
  alone is a failure: a server advertising 600s and honestly keeping to it
  passes its own claim and breaks every proxy in the fleet.

  Absent stays legal and means what every server did before the field existed —
  the reader falls back to its own timers — and the field **advertises rather
  than configures**: a reader may use it to notice a dead stream *sooner* than
  its own timeout and must never extend that timeout to accommodate a large
  advertised interval. Sooner always, later never, the same rule as
  `cache.ttl_seconds` and `report_after_seconds`; the inverse would let a broken
  or hostile server silence itself indefinitely by announcing that it intends
  to, which is §6.4's fail-closed rule turned upside down.

  **One number, both halves.** The interval this server keeps and the interval
  it advertises are configured as one value (`events.heartbeat_interval`,
  default 5s), because two numbers that can drift apart will and the drift is
  invisible until a fleet is already reconnecting; the advertisement is that
  value rounded **up** to the whole second, so this server never claims an
  interval it does not keep. A value whose advertisement would exceed the
  ceiling is refused when the configuration loads rather than clamped: the
  process does not start.
- **A chained hop is a caller, and this server is what makes chaining work.**
  Proxy phase 0008 (`Hoplock/proxy#6`, merged) turned multi-hop on, and it added
  no field to the contract: both halves are behaviour this server owes.

  On `/v1/auth/cert`, a key belonging to one of the fleet's own proxies is a
  **chain leg** (proxy D11, PLAN §6.1) — the hop in front offers its own key,
  never the user's, alongside the user's `login`. The answer is that **user's**
  identity, established here. The proxy asserts nothing about who is connecting;
  it relays a key and a login exactly as it does for a user's own client, so a
  compromised proxy can offer only its own key and this server decides what that
  key may reach. **Without this a chained hop cannot authenticate at all.**

  On `/v1/authorize`, `conn.hop_trail` — in the contract since phase 0002 —
  carries the proxy ids the session has already traversed, oldest first, empty on
  the user's first hop. Every hop asks for itself with the same identity and the
  same final target (proxy D2), so the trail plus `conn.proxy_id` is **the only
  thing that distinguishes the second leg of a chain from a fresh connection**,
  and therefore the only view of a chain this server has. It may narrow a
  decision — a loop or the hop cap is a refusal — and it may never widen one:
  every entry in it can only cause a refusal, which is exactly why it is safe to
  accept from a caller. The authority on a leg is the previous hop's key, above.

  Phases: 0007 and 0008 respectively; 0061 proves the pair against a real proxy.
- **A certificate is minted per session, never carried on a decision.**
  Upstream `Hoplock/proxy#68` (merged) answered 0011's request for a way to
  reach a proxy with the certificate authority (§6). The shape it chose is the
  one to build against.
  The route names **`brokered-certificate`**, and its ladder entry carries
  **policy only**: `username`, `key_type` and `lifetime_seconds`. Once per
  session, the proxy generates a key pair and sends the public half to
  **`POST /v1/credentials/certificate`**. This server answers with the
  **artifacts**: the certificate, its serial and, optionally, the CA bundle.

  The artifacts are kept off the entry for the reason the uid floor is kept
  off it (above). The decision is cacheable and served to every connection it
  covers, so a certificate on it would be presented past its own expiry. The
  certificate is also signed over a key that does not exist yet when the route
  is decided. Proxy PLAN §5.4 holds the reasoning, and this plan cites it.

  What this server does (`credential.CA.IssueForSession`, served by
  `internal/httpapi/south`):

  - **Sign exactly the submitted key, as a user certificate**, with the
    route's `username` as its principal.
  - **Bind it to a decision this server made.** Cross-check `decision_id`,
    `target` and `username` against the stored decision before signing; the
    decision must have allowed and must name a `brokered-certificate` rung.
    A channel token bound to a proxy may cite only a decision made for that
    proxy; an unbound one is held to its tenant. The decision must also be
    inside the window a session may be served under it: its cache hint's TTL,
    or none, plus `credential.DecisionSetupAllowance` (two minutes) for the
    setup between the answer and this call. A conforming proxy never cites an
    older one, and minting on one would hand out a fresh credential that the
    `cache_invalidate` and `session_kill` ending the decision's reuse do not
    reach. The request is cross-checked, never trusted, and each refusal is a
    `401` through the south-bound surface's third denier, `refuseToMint`.
  - **Bound its life by `lifetime_seconds`, and never let it run forever.**
    The bound is an upper one: the lifetime is the shorter of the route's
    bound and the CA's own validity, so a route bound above the CA default
    never lengthens it.
  - **Give `valid_before` as the certificate's own instant**, to the second.
  - **Send `serial` as a decimal string**, because a `uint64` does not survive
    a JSON number.
  - **Answer `503` when the tenant has no authority.**
  - **Issue once per session, and never answer from memory.** A decision
    reused across connections still produces one certificate per session.

  The proxy stamps the serial on the session's `provisioning` record as
  `credential_certificate_serial`. That is the join to `ssh_certificates`
  (§7).

  **Every non-`200` here is an outage to the proxy, a `401` included.** The
  session was already authorized, so a refusal to mint is not a second
  denial, and the proxy never walks on to a weaker rung (proxy D14). This is
  the contract's one stated exception to "`401` is a deny". It changes what
  the proxy does with the answer, not what this server may send. M11 binds
  unchanged: every `401` here is a deliberate refusal to mint, and a failure
  is a `5xx`.

  **The call is off the decision path (M5) but on the session's setup path.**
  It comes after the route is decided and before the target leg is dialled.
  Unlike the lease, it is made once per session rather than once per block.
  It also writes the certificate's row before answering, so a slow answer is
  a slow login.

  **The method moved the vocabulary, and the endpoint moved nothing.** A proxy
  that declared `4` must never be sent the method (the fourth kind of change,
  above).

### Configuration distribution (proxy D18)

An operator configures a fleet rather than N files (M6, phase 0006). Delivery
**reuses the event stream** rather than inventing a second channel, because
proxies already hold one outbound subscription and must not need a second
inbound path — the same reasoning that made the revocation stream outbound in
the first place (proxy §6.4).

**How it got here.** When 0006 was built, `RevocationEvent.type` could not say
"your desired configuration moved", and the contract is owned upstream and
vendored read-only (M1). So 0006 built everything below the wire, left
`fleet.ConfigPublisher` a visible no-op, and raised the need upstream
(`docs/CROSS-REPO-PROTOCOL.md` §3.2, `Hoplock/control#27`). The proxy answered
it as its phase 0042, merged as **`Hoplock/proxy#65`** (contract **`4.2.0`**,
`policy_version` still `4`), with a new decision, **proxy D18**, and 0019
re-vendored it and built this server's half of every part below.

**What is now true, and what it obliges here.** Cite proxy D18 for the
reasoning. Do not restate it. The wire has three parts, and this server owes
the server half of each:

- **`config_changed` names the document and never carries it.** The event has
  `version` and `hash`, and nothing else. The stream is replayable from a
  `last_event_id`, and a document carried on it would be replayed, which means
  a stale configuration applied as if it were current. `fleet.ConfigPublisher`
  therefore emits a notification per affected proxy, naming that proxy's
  composed document, on the stream 0009 built. On the wire, `version` is an
  **opaque string** and `hash` is an opaque content identifier the proxy only
  ever compares for equality (the contract's example is `sha256:<hex>`). This
  server's `int64` version and bare hex hash are rendered into those strings —
  `v<N>` and `sha256:<hex>` — in one place (`internal/fleet/configwire.go`),
  and parsed back there. The strings are not a second numbering.

  **Delivery does not depend on a reconnect.** A publish commits the desired
  document first and announces it after, and `proxy_config_state.announced_hash`
  records the last document the stream took. An announcement that failed, or a
  crash between the commit and the emit, leaves that marker behind the desired
  hash, and the announcer re-emits every such proxy at start and on a timer
  until the stream takes it or a report confirms the document. The proxy has
  no periodic fetch, so without this a notification lost while its stream stays
  healthy would leave it on the old document until something made it
  reconnect. It walks every tenant this process has seen — the configured
  one, each a proxy subscribes in, and each a publish or a rollback is made in
  — because the store cannot list tenants (M18). "The stream took it" means
  the stream logged it (M25): the node holding the proxy's stream delivers it,
  whichever node that is, and a proxy that reconnects anywhere is replayed it
  or answered `resync`, and fetches as it does on every reconnect. So the
  marker settles where the announcement was made, and every node's announcer
  may retry any owed proxy; two retrying one together cost the proxy a
  duplicate it drops without a fetch.

  **Nothing published is version 0, everywhere.** A proxy whose zone and own
  scope have never had a document desires no version: the fetch answers `204`,
  nothing is announced, and a proxy reporting its bootstrap file is not drift.
  The fetch, the announcer and the drift view read the same state row, so
  they cannot disagree about whether there is a document; the proxy's first
  document is `v1`.
- **`GET /v1/proxies/{proxy_id}/config` serves the document desired *now*.**
  It returns `200` with the `ProxyConfigDocument` and its `hash` as the `ETag`.
  It returns `304` with no body when `If-None-Match` names the hash still
  desired, which is what makes a replayed notification, and the fetch the proxy
  makes on every stream (re)connect and after `resync`, cost at most a `304`. It
  returns `204` when nothing is published for the proxy, and the proxy then
  runs on its bootstrap file. It returns `404` with the code `not_enrolled` for
  an id the registry does not hold. That is a registry fact and not a deny, so
  it is never `401` (M11).
- **`POST /v1/proxies/{proxy_id}/config/report` is the running side of
  drift.** It is the only proxy→server call that carries what a proxy runs. A
  document is reported running (`running_version`/`running_hash`) only when
  **every** setting in it is in force. `state` is `applied`,
  `pending_restart` (with `restart_required` naming the startup-only settings
  holding it back, and *nothing* in it applied), `rejected`, or `fetch_failed`,
  and the last two come with a `last_error` that names keys and never values.
  Drift and the fleet view's error are driven from this report, and from
  nothing else: the heartbeat's running-version number is gone, because a
  desired version compared against a heartbeat number cannot tell
  `pending_restart` or `rejected` from caught up. Reports repeat — after every
  sync, every reconnect and every `304` — so an unchanged one moves
  `last_reported_at` and nothing else, and one older than the stored
  `reported_at` overwrites nothing. A `pending_restart` proxy is never counted
  as caught up.

**Only fleet-owned settings may be published.** D18 draws the line: a setting
stays bootstrap-only if the proxy needs it to reach Hoplock Control or to be
recognised by it, if it names material on the host, if it binds a listener, or
if it is the proxy's own judgement of whether it can still hear Control
(`control.cache.stale_after`). A setting is **fleet-owned only by being
listed**. The list is `ProxyConfigDocument.settings` in the vendored
`contract/control.yaml`, keyed by dotted bootstrap key. Read it there and do
not copy it here, because a second copy drifts. A document naming any other
key is **rejected whole** by the proxy, so a publish that names one is refused
**at publish time**, naming the key (`config_key_not_fleet_owned`, or
`config_value_invalid` for a value not of its key's shape). Accepting it would
stage a rollout that could only ever be reported `rejected`. The one copy of the
list this server keeps is `fleet.FleetOwnedKeys`, and
`TestTheFleetOwnedKeysAreTheContracts` extracts the list from the vendored
document and fails when the two disagree, so a re-vendor that adds or removes
a key fails rather than slipping past. Composition's top-level key replacement
(0006) is exactly per-setting replacement over those flat dotted keys.

**A bad document never takes a proxy out of service**, and configuration is not
on the data path (D18). Nothing on this server's side of the delivery may end a
session, refuse a connection, or touch a cached decision. `config_changed`
shares the stream with revocations, but it is not a revocation.

**Publishing is not on the contract**, for the same reason reading a log back
is not (§4, above): an operator's publish is not proxy-facing. It is this
server's own north-bound route, `PUT …/fleet/config/{zone|proxy}/{id}`
(`fleet:write`), with `…/rollback` beside it and the rollout view at
`GET …/fleet/config/rollouts`. The conformance suite takes it as an input
(`config.publish_url`, `publish_method`, `publish_body`, `publish_token`), as it
does `events.publish_url`; against the proxy's mock it is `POST /debug/config`.

### Relay registrations (proxy D11)

`POST /v1/proxies/{proxy_id}/relay-registrations/report` is how this server
learns which relay registrations are live (M6). The proxy that **accepts**
registrations reports the complete set of proxy ids registered with it. It
reports when its listener starts, on every change, and at least every 20s,
and it sends `[]` on an orderly stop. Each report replaces the previous one.
The endpoint is in the contract since `Hoplock/proxy#83` (`4.8.0`,
`policy_version` still `6`), which answered the request 0061 raised from this
repository (`Hoplock/control#162`). The rules are the contract's, numbered 1–7
in the endpoint's description. Read them in the vendored document, never from
here.

- **It is authenticated like the configuration routes** (`configCaller`,
  `internal/httpapi/south/relay.go`). The tenant comes from the credential
  (M22), and a credential that does not authorise the path's proxy gets `401`
  (M11, rule 5), logged as a deny, since otherwise one hub could withdraw
  another's relays.
  - An id the registry does not hold in the caller's tenant is
    `404 not_enrolled`, never `401`.
  - A malformed set is `400`: missing, `null`, an empty id, or a duplicate.
    The request type holds the set as a pointer, because a plain `[]string`
    decodes all three of absent, `null` and `[]` to nil.
  - `[]` is a hub holding none, not a malformed set.
  - A store failure is a `5xx`.
- **A report replaces the hub's registrations and touches nothing else.**
  `fleet.Registry.ReportRelayRegistrations` checks the hub is a row in the
  tenant and calls `RelayRegistrations().ReplaceForUpstream`, in one
  transaction. It never goes through `Registry.Heartbeat`, and a heartbeat no
  longer carries registrations: the report is their one writer outside `seed`.
  It stamps no heartbeat or health and writes no `proxies` column, because it
  is not a liveness signal (M6).
- **`report_after_seconds` is a third of `fleet.relay_registration_ttl`**, in
  whole seconds rounded down (`Registry.RelayReportAfter`), so that three
  reports fit inside the window this server ages registrations by (rule 4):
  `20` at the default 60s. It is never `0`, which the proxy reads as "unset".
  The configuration refuses a TTL under 3s, the least whose third is a whole
  second. The proxy ignores anything above 20s, and the third is answered
  anyway: the ceiling is the proxy's.
- **A report makes an authored relay edge usable and never creates one**
  (rule 4). `internal/fleet/graph.go` holds this: a relay edge is viable only
  while its `next_proxy_id` is in the upstream node's `Relays`. An id that
  names no proxy, or a pair no edge joins, is stored and changes no route.
- **The topology learns its registration from `proxy-edge`, the hub** (§9).
  Nothing is seeded, the TTL is 30s, and the suite proves a registration
  dropping both by report (the registrant stops) and by age (the hub is
  killed, so it sends nothing).

---

## 5. Policy model & evaluation (M3, M4)

### 5.1 Inputs

| Axis | Examples |
| --- | --- |
| Subject | subject id, IdP source, groups, claims, authentication method, MFA |
| Device | posture attributes when an endpoint supplies them (optional) |
| Context | time of day, day of week, source network/geo, the proxy asking (`conn.proxy_id` — the entry proxy on a user's first hop, an inner hop on a chained one) |
| Target | hostname, labels (`env=prod`, `kind=appliance`, `owner=payments`), zone |
| Grants | live JIT grants for this subject and scope (M10), including windows confirmed from external context (M16) |
| External context | a scan, ticket, or incident an integration pushed or a probe confirmed (M16) — it reaches the engine only as a grant (§5.5), never as an axis of its own |

The **session axes** — channel type, in-channel request, forwarding destination,
global request, command — are outputs rather than inputs, and they are absent
from the table above on purpose. The proxy asks once and enforces for the
connection's lifetime (proxy D2): at the moment a decision is made no channel has
been opened and no command has been typed. What the engine emits is the
allow-list the proxy then enforces against each of them as it arrives (§5.2), so
a rule has nothing to match on and `internal/policy` offers no way to try.

### 5.2 Outputs

A **whole-connection snapshot**, because the proxy asks once and enforces for
the connection's lifetime (proxy D2):

- route: `direct` or `nexthop`, plus the next step and hop metadata including
  **connection direction** (proxy D11, computed from the fleet graph, M6);
- **channel types** permitted, in both directions;
- **in-channel requests** permitted, subsystems named individually;
- **forwarding destinations** permitted (host/CIDR + port);
- **global requests** permitted;
- **filter policy**: either an ordered rule list (guardrail) or a restricted-exec
  allow-list (boundary) — never both (proxy D12);
- **target credential method** and its parameters (proxy D6a) — an **ordered
  ladder** since proxy D14, so the PDP states its preference *and* what it will
  accept, with a one-entry ladder meaning "this method or nothing". Every entry
  names the account it will log in as: `username` is **required on every method
  the contract defines**, one of the contract's two tightenings (§4). That
  covers `ephemeral-user`, `ephemeral-account`, `static-key` and `brokered-key`,
  and `brokered-certificate` too since `Hoplock/proxy#68` (vocabulary `5`).
  It is never derived from the identity's `login`, which is
  a client-typed string. A route that omits it is refused by the proxy at the first authorize
  call rather than served, so the check belongs at authoring time (0005) and
  again before the response is written (0008). A `brokered-certificate` entry
  carries **policy only**: `username`, `key_type`, and `lifetime_seconds`, the
  last an upper bound on the certificate's life. It never carries the
  certificate, its serial or the CA bundle. Those come back per session from
  `POST /v1/credentials/certificate` (§4, §6);
- **device platform and expiry posture** on `ephemeral-account` routes (proxy
  D13), and a **per-route algorithm profile** (`algorithm_profile`), a named
  preset (`default`, `legacy-rsa-sha1`, `legacy-device`), absent ⇒ `default`,
  and anything else a deliberate weakening. The proxy applies it to **every**
  connection the route causes to the target: the session leg, the provisioning
  login, a device driver's CLI, and the teardown and orphan sweeps after them.
  **`default` is the SSH library's secure set** (`Hoplock/proxy#66`). It offers
  no SHA-1 key exchange, no `hmac-sha1-96`, and no `ssh-rsa` or `ssh-dss` host
  key. `legacy-rsa-sha1` adds `ssh-rsa`. `legacy-device` adds that plus the
  SHA-1 key exchanges, CBC ciphers, `hmac-sha1-96` and `ssh-dss` host keys. The
  contract's description is the authority for those lists, and nothing here
  copies them. So the guidance a policy author needs, and the publish-time
  report gives, is this: a device that speaks **only** SHA-1 key exchange,
  `ssh-rsa` or `ssh-dss` does not connect under `default` and needs a legacy
  profile. The proxy reports each such target as
  `target.algorithm_policy_unmet`, naming the axis and what the target offered
  (§7). That record is how an operator finds which routes need one. The
  profile in force is on the record either way (§7).

  **Two siblings of the profile narrow the same leg** (`Hoplock/proxy#69`,
  vocabulary `6`). They reach every connection the profile reaches, and they
  are siblings rather than values inside it because a route may want `default`
  *and* a minimum. The profile is the one way to **widen** the leg, and these
  are the two ways to **narrow** it: a list may narrow a route, never widen it.

  `algorithm_floor` is a minimum key exchange on an **ordered ladder**,
  `modern-kex` < `pq-hybrid-kex`, compared by rank; absent means no floor. Each
  level accepts a subset of what the level below it accepts, and that nesting
  is the contract's rule for adding a level. A regime whose accepted set does
  not nest (FIPS is the example) is not a level. **`pq-hybrid-kex` is ML-KEM-768
  hybrid, `mlkem768x25519-sha256`, and not `sntrup761x25519-sha512`**: the
  proxy's SSH library does not implement sntrup761, so a target offering only
  that hybrid does not meet the level, and in practice the level needs OpenSSH
  9.9 or later on the target. Which exchanges a level accepts in a given build
  is what that build declares (M17), and no list of them is kept here. A floor
  the target cannot meet fails the session as an outage and leaves
  `target.algorithm_policy_unmet` (§7). The proxy refuses `legacy-device` with
  any floor, because that profile widens the very axis the floor narrows, and
  accepts `legacy-rsa-sha1` with a floor, because that profile changes only
  signatures. This server sends a level only to a proxy that declared it (§4).

  `algorithm_bans` names SSH identifiers the proxy must not offer, per route and
  per axis (`key_exchanges`, `ciphers`, `macs`, `host_keys`, `public_key_auth`).
  Bans are applied **last**, after the profile and the floor, and subtracted
  from what the route would otherwise offer, so a ban always wins and never
  adds. `curve25519-sha256` and `curve25519-sha256@libssh.org` are one exchange,
  and a ban on either removes both. A ban "everywhere" is this server putting
  it on every route; no proxy setting can lift one. The proxy refuses, as a
  contract violation this server must not send, a ban that leaves an axis
  nothing to offer, one that removes every exchange the route's floor accepts,
  and an empty or repeated identifier. It accepts a name its build cannot
  offer, because that ban is already satisfied, and records it as unmatched. So
  a typo is caught by a warning against what the fleet declares it can offer
  (M17), never by a refusal. Refusing exactly what the proxy refuses needs what
  each profile offers, per axis, in each build. Since `Hoplock/proxy#72` each
  proxy declares it (`capabilities.algorithm_profiles`, beside
  `algorithm_floors`), which met the cross-repo dependency
  `Hoplock/control#41` raised. A ban is judged against one proxy's
  declared lists by the rule the contract states once (upstream
  `api/README.md`, "Capability advertisement"), including its step that the
  two curve25519 spellings are one exchange. Nothing here copies a list, and
  `legacy-device` is judged from its own entry rather than from the union in
  `algorithms`. The lists are per build, so the answer is too. Authorize
  refuses the route to each proxy whose own declaration shows an axis emptied
  (§4), and **the author sees a finding at publish time that names each
  such build, not a refusal**. That follows M17's line between a shortfall of the fleet and an
  error in the policy. And a ban is the first step of the runbook below, so it
  must reach every build that can enforce it while the route fails closed on
  the builds that cannot. A proxy whose declaration omits the route's profile,
  or omits `algorithm_profiles`, cannot be judged, and that is reported as
  unknown — advice at publish time, and answered as authored on the decision
  path — never as proof either way. A ban **everywhere** is authored as the
  bundle's own top-level `algorithm_bans`, which the compiler adds to every
  allow route's. The emergency runbook for an advisory is that ban
  (`POST …/policy/apply`), then `cache_invalidate` with `all`, then
  `session_kill` for the running sessions found by what they negotiated
  (`GET …/audit/negotiated`, following `next` until `truncated` is false,
  then `POST …/revocations` for every session listed; §7, 0058);
- **additional device fields** on `ephemeral-account` routes — the open
  `device_field.<name>` namespace that sits beside the five
  `ephemeral-account` parameters (proxy phase 0016). Some devices are not one
  target: a FortiGate running virtual domains is one unit partitioned into many,
  and `device_field.vdom` names the virtual domain a VDOM-scoped administrator is
  created in — absent, the administrator is **global**. The endpoint cannot carry
  this, because `host`/`port` is what DNS resolves, what the host key is pinned
  to, and what the audit record names.

  The contract does not enumerate the fields and never will (proxy D13 makes
  customer-written drivers first-class), so the set is as open as the set of
  platforms and this snapshot carries it as **data, opaque to the contract**.
  What is checked is the **shape**: `<name>` is lowercase letters, digits,
  hyphens and underscores, at most 64 characters; the value is non-empty and at
  most 256 characters; at most 16 fields ride on one ladder entry. They are
  policy metadata, never credential material, and they are audit facts (§7);
- **enforcement rung** per axis (`enforcement`), where the route
  stands somewhere other than proxy-side enforcement. There are **two axes**,
  because what a session may *execute* and what it may *reach* are separate
  questions with separate mechanisms, and a route may stand on a different rung
  of each:

  | `enforcement.execution` | `enforcement.reach` |
  | --- | --- |
  | `proxy-inspected` *(absent-value default)* | `proxy-channel-policy` *(absent-value default)* |
  | `no-interactive-shell` | `account-egress-restricted` |
  | `account-restricted` | `account-network-isolated` |
  | `account-confined` | `platform-attested` |
  | `platform-authorized` | |
  | `platform-attested` | |

  Four rules bind what this server may answer, and each is ours to enforce
  before the response is written rather than the proxy's to discover:

  - **Absent means proxy-side enforcement only** on both axes — exactly what a v3
    server produced. Emit the field only where the route genuinely stands
    somewhere else; an emitted default is noise in an audit record.
  - **Applied and attested are different kinds.** An *applied* rung is one the
    proxy configures per session and tears down, and it needs the proxy to
    administer the account — which only `ephemeral-user` and `ephemeral-account`
    do. An *attested* rung (`platform-attested`, either axis) is one the target
    enforces already, configured by somebody who is not this product; the proxy
    applies nothing and records who says so. So **an applied rung must never be
    chosen for a route whose every ladder entry is `brokered-key`,
    `brokered-certificate` or `static-key`**, since none of the three
    administers the account (proxy §5.4). The proxy refuses that response
    outright, and a policy that
    can only fail at connect time fails in front of a user. An **attested** rung
    on such a route is fine, and it is the enforcement claim the appliance estate
    actually carries: "none available" is the answer this vocabulary exists to
    stop giving.
  - **The rung is a property of the route, not of a ladder entry.** A ladder entry
    that cannot carry it is a *skipped rung* on the proxy (proxy D14) and the
    proxy walks on; it never runs the session without the rung its record would
    claim. One policy stating two different guarantees would leave the audit
    record unable to say which was in force.
  - **The claim must agree with the rest of the snapshot.** `no-interactive-shell`
    requires `permitted_requests` to be present and to deny both `shell` and
    `pty-req`; `account-restricted` and `account-confined` require
    `filter_policy.exec_mode: restricted`; `platform-authorized` requires
    `platform_role`; `account-egress-restricted` requires a non-empty
    `permitted_destinations`; an attested rung requires `attestation`
    (`asserted_by` and `reference`, both required) and no other rung may carry
    one. The proxy refuses a response that disagrees with itself, so the
    agreement is checked here.

  What a rung may be chosen at all is a **capability** question on two levels:
  the proxy build's (`AuthorizeRequest.capabilities`) and the target's (the
  reports of §4), and M17 is where both live;
- **session deadline** (`session_deadline`) — an **absolute instant**, not a
  duration, which the proxy enforces locally so it survives this server being
  unreachable (proxy D16). A duration would re-anchor on every hop of a chained
  route and silently multiply the window. A bundle authors a *maximum duration*
  and the engine resolves it against its time input, bounded by the expiry and
  the asserted window of any grant that supplied the access — which is what "this
  server sets it having already weighed the window" means below. Reaching it is neither a denial nor an
  outage: the session is closed and the close is explained;
- **required session capture** (`require_session_capture`) — the route runs only
  if the session is recorded, checked before the target leg is dialled. It is the
  compensating control that makes an unbounded-privilege grant defensible: root
  on a target can disable that target's auditing and scrub its traces, and cannot
  touch a session captured in the proxy;
- **concurrency caps** (`concurrency`) per subject and/or target, which only the
  proxy can count — it holds the session registry. Absent or `0` is uncapped, and
  exceeding a cap is a **policy denial**, never an outage: the estate is healthy
  and the answer is "no";
- **grant context** (`grant_context`) — the external system, its reference, and
  the window it asserted, plus `additional_context`, which admits a JSON **string
  or a JSON object** and nothing else. The proxy carries all of it opaquely into
  every log record for the session and **never parses it, never matches on it,
  and never makes a decision from it** — that decision was made here, before the
  response was written. `window_start`/`window_end` are recorded, not enforced;
  the bound the proxy enforces is `session_deadline`, which this server sets
  having already weighed the window;
- **cache hint**, issued deliberately (5.4);
- **obligations**: record the session, require approval, require step-up auth.
  Session recording stops being advisory on unbounded-privilege routes: proxy
  D16 makes it a requirement the proxy refuses to serve without.

### 5.3 Evaluation

Ordered rules over a closed vocabulary, first match wins, with an explicit
default-deny at the end that is always present and always logged as the reason
when it fires. Compilation rejects, at authoring time: unreachable rules,
contradictory obligations, references to labels or groups that do not exist,
and any policy that grants a channel axis it does not constrain (a rule
permitting `direct-tcpip` with no destination list is a mistake, not a
wildcard — and the compiler says so rather than silently opening the estate).

Every evaluation emits a decision record (M4) naming the matched rule, the
inputs that made it match, and the obligations emitted.

**What the layers above the engine decide.** The engine answers what policy
says, and the decision service applies two things on top of the answer. M17's
capability constraint turns an allow the estate cannot serve into an outage. A
**standing denial** (M28) decides before the engine is asked: a lock on the
subject, the directory's deactivation of the subject, or a quarantine on the
target makes the call a deny whatever any rule, grant or window says, so no
policy can be written around one. It is a deny, not
an outage (M11); its record has `basis: standing`, no rule, and the denials
whole in `inputs.standing`; and replay reproduces it from the record.

`conn.hop_trail` is deliberately **not** in the 5.1 table: it is a routing input,
not a policy-matching axis. It selects where the path starts and it refuses
loops and over-long chains (§4), and it may only ever narrow an answer — a rule
that *granted* on the strength of a hop id would turn a field any caller can
write into authority, which is the one thing the trail must never become. The
decision record stores it as an input all the same, because "which hop asked,
and what had it already been through" is unrecoverable afterwards.

### 5.4 Cache hints are a policy decision, not an optimisation

The proxy may reuse a decision only when this server attaches a hint (proxy
§6.4), and the lifetime is this server's to set. So the hint is part of policy,
authored per rule: omit it for anything sensitive and every connection is
re-decided. Two invariants this server must never violate:

- **A key is never shared across identities.** The key selects the sharing
  scope; one shared across subjects serves one user another user's policy.
- **Never issue a hint the revocation stream cannot withdraw** (M9). If the
  event path for a proxy is unhealthy, stop issuing hints to it — a cached
  allow with no way to revoke it is just a slower revocation.

**A cacheable response may never carry a monotonic floor**, which is the rule
that put the uid floor on its own endpoint rather than on a field (§4). A cached
decision is replayed from whenever it was taken, so any *high-water mark* riding
on one is served stale — and a stale floor is a **lowered** floor. That
disqualifies both responses this hint rides on, for the same reason and not
because of anything specific to authorize. The test is cacheability, not
endpoint: if a value is only safe when it is fresh, it does not belong on
anything this section governs.

`algorithm_floor` (§5.2) is not a monotonic floor, and it rides the decision on
purpose. It is policy, fixed when a rule is authored, rather than a mark that
advances with use. So a replayed decision carries exactly the floor that was in
force when it was taken ("a replayed floor is the same floor", in the
contract's words). Raising a floor is a policy change like tightening any other
restriction on the snapshot, and it reaches cached decisions the same way:
through the hint's lifetime, or at once through `cache_invalidate`. That is why
`cache_invalidate` is the emergency runbook's second step (§5.2).

**The same hint rides on two responses**: `/v1/authorize` and
`POST /v1/hostkeys/report`. It is the same object under the same rules — one opaque server key, a
server-owned lifetime, one revocation stream, and both invariants above, the M9
one included.

**The issue path is one function, and the M9 invariant is the gate on it.**
0008 built `fleet.Registry.CacheHint`: it takes the liveness read
(`EventStreamHealthy`), derives the opaque key from the components the rule
named, and clamps the lifetime downward to the server's ceiling. It lives in
`internal/fleet` rather than in either handler because two copies of "may I hint
this proxy right now" would be two places to get M9 wrong, and they would not
fail together.

**What the gate answers depends on the stream, and that is the whole of the M9
rule.** Liveness is a live event subscription (`internal/revoke` serves it and
implements `fleet.SubscriptionState`), so a proxy that holds one is hinted and a
proxy that does not is answered without a hint — on both responses, through the
one function. Today that second case is never reached for a proxy's own
authorize: liveness is a heartbeat or a live subscription, nothing reports a
heartbeat (the contract has none, so `fleet.Registry.Heartbeat` has no
production caller), and the router refuses an entry proxy that is not live
(`entry-not-live`, an outage). So a proxy whose stream is down is answered no
decision at all rather than one without a hint, which 0072 proved against the
real proxy; whether such a proxy should be decided without a hint is open. The subscription may be held on any node: the gate reads this
node's own and its copy of every other node's, which is at most two
`events.sync_interval`s late, one map lookup per hinted answer and never a
store read (M25, M5). Absent means what every server did before the field existed: the
proxy re-asks. Before 0009 wired the stream the answer was *no* on both, which
was the behaviour rather than a placeholder; 0009 turned hints on by supplying
the subscription source, not by changing the rule in front of them.

The host-key lifetime is this server's own (`fleet.host_key_cache_ttl`, default
5m, clamped downward by `decision.max_cache_ttl`), because a host-key answer has
no rule to author one; an authorize lifetime comes from the rule that decided
it.

What is specific to the host-key response is the shape the proxy
reuses it on, and three consequences this server owns:

- **The proxy keys host-key reuse on `target`, `target_port` and
  `host_key.fingerprint`, and on nothing wider.** What it reuses is therefore
  the answer to "may this target, presenting *this* key, be reached" — a target
  presenting a different key is a different lookup, misses, and is reported, so
  a man-in-the-middle, a rotated key and a rebuilt host all still reach this
  server on the first connection that sees the new key (proxy D7). Hinting here
  authorises exactly that and nothing more: the lookup shape belongs to the
  proxy, and only the permission to reuse it belongs to this server.
- **A `reject` and a `known: false` are never reused, however they are hinted.**
  A rejected host key is a security event this server must keep seeing, and
  reusing a first sighting would replay "trusted on first use" into the audit
  log for every later connection. So a hint on either is not a widening — it is
  dead weight, and this server does not issue one.
- **A subject-scoped `cache_invalidate` does not drop a host-key decision.** A
  host-key decision is not made for a subject, so `subject` cannot match one.
  Withdrawing a host-key decision means publishing that decision's own `key`, or
  `resync`, so the key is stored on the host-key record (`target_host_keys.
  cache_key`, migration 0005) and resolved from it rather than re-derived — a
  key recomputed under a later revision of the scope would match nothing any
  proxy holds, and the withdrawal would report success having dropped nothing.
  The operator surface therefore says on every publication **what it covered**,
  because a revocation that silently misses is worse than one that refuses.

### 5.5 External access context at decision time (M16)

The engine never sees a provider. What it sees is grants, and the layer above it
(`internal/decision`, calling `accessctx.Prober`) decides which external windows
are among them before it evaluates:

- **The three shapes.** A push-only window (`external_mode = 'push'`) is a stored
  grant and simply counts. A push-probe window counts only once its provider's
  probe confirms it for this subject and target — narrowed to the end the
  probe states, because the probe is the authoritative direction. A pushed
  window of either shape that its system ended is a revoked grant, and never
  counts again whatever a probe says. A probe-only
  window is asked about whenever an enabled `probe` binding covers the subject
  and target, and a confirmation becomes a grant built for this decision: the
  binding's scope, on this host, from now until the ceiling or the window's
  end, its id derived from the window.
- **The budget.** All of one decision's probes run at once under the probe
  budget, which configuration holds to at most half of the decision's. Nothing
  waits for a provider: the call waits for the deadline, and a provider that
  ignores its context costs its own goroutine — bounded per provider — and
  never the handshake.
- **The fall.** An undetermined window — timeout, unreachable, malformed,
  failed, saturated, or no provider able to probe — goes the way its scope's
  `unanswered` setting says. `open` counts a pushed window unconfirmed (a
  probe-only window has nothing to fall open to, so it falls closed). `outage`
  windows are never inputs: the decision is evaluated without them, and only
  if it denies is it evaluated again with them — denied without, allowed with,
  is a decision that depends on a fact nobody could learn, so the call answers
  `5xx` and the record is `unserved`. A denial that stands on its own stays a
  denial.
- **The record.** `inputs.grants[]` holds the grants the engine counted, each
  with its external `mode` and `assertion_id`. `inputs.external_context[]` holds
  one entry per window asked about: provider, mode, reference, scope and
  whether it is privileged, the outcome and its cause, whether the answer was
  cached and when it was fetched, the window the provider stated, its further
  assertions, which way an unanswered one fell, and whether it counted.
  `explanation.external` names the provider, reference and window of the grant
  that decided — and whether it was pushed, probed or both — and
  `explanation.unanswered` lists every window whose probe could not answer.

### 5.6 The policy lifecycle (M4, M17)

A bundle has three states and one pointer. **Uploaded** is a stored, numbered,
immutable version with the digest of its source (`sha256:<hex>`); an identical
source is the version already stored, never a duplicate, found by its digest.
**Active** is the one version the tenant's decisions are taken under, and
activating any stored version — newer or older — moves the pointer in one
transaction; activating an older one is a **rollback**, reported as such and
needing nothing else. Uploads and activations are serialised per tenant (a
transaction-scoped lock), so concurrent acts never mint a duplicate or record
the wrong `before`, and an activation that finds its version already active
changes and records nothing.
**Superseded** is every other version: kept, diffable, simulable, activatable.
No version is edited or deleted. `apply` is upload-then-activate in one call,
which is GitOps: a pipeline holding an API token with `policy:publish` applies
the file it reviewed.

**Validation answers two questions, in two vocabularies.** Whether the bundle
is *valid* is the compiler's (§5.3), and its rejections come back verbatim —
the rule, the line, a stable code and what to do instead (`422
policy_invalid`, which a candidate diff that does not parse answers too, with
the same rejections). Whether it is *advisable* is the publish-time report's, whose
findings use `ext.PolicyValidator`'s severities: Control's checks run first and
always, then every registered validator's, and the report lists them all by
severity and then id. A validator runs only on a source that compiles; its
error, or a severity outside the three, is an outage. **A finding about a rule
is placed at that rule's line, whoever said it** — the rule's `- id:` line,
where the compiler's rejections of it are set — and Control resolves the line
from the program it compiled, once, after every source has spoken: a
validator's finding is about a rule when its `Path` is that rule's id, and one
whose `Path` names no rule of the bundle (a document pointer, an id the bundle
does not hold, nothing) is listed and placed nowhere. Control never guesses a
place, and a validator never computes one:

- **advice** is shown and stops nothing. The absence of proof is advice: a
  target whose capability record is stale, undated or absent, a tenant whose
  proxies have declared nothing, a declaration that cannot judge a ban — or no
  build having declared what it offers, so a ban's spelling cannot be judged —
  and a read of the stored unmet records that stopped at its limit.
- **warning** stops activation **until the author accepts it by id** (`409
  findings_not_accepted`, listing each id). Acceptance is the override: never a
  silent pass, never a refusal, and the activation's audit record names every
  id accepted with it. A rung no declaring proxy provides, a fresh record
  saying a target cannot take a rung, an interpreter in a restricted
  allow-list, a cache hint that outlives the condition it was gated on, a cache
  hint on a rule gated by a source network (a proxy reuses a cached decision by
  identity, target, port, method and hop trail, never by client address, so no
  duration bounds it), a floor level a build did not declare, an axis a ban
  empties on a build, a ban no declaring build offers, a target observed below
  the floor, and a stored `target.algorithm_policy_unmet` for a target the
  route reaches — under the route's profile, which every route has, or the
  floor or ban it names.
- **blocking** stops activation outright (`422 policy_blocked`), and only a
  registered validator produces it: what is wrong whatever the fleet runs is a
  compiler error, and everything else is a fact about a fleet that may change.

A finding's id is its code and what it is about, joined with `/` (for a
validator's, its provider too), never its message, so it is stable for one bundle against one fleet and a CI
run can carry its acceptances forward. The report is computed again at
activation, against the fleet as it is then; an acceptance of a finding that
no longer arises accepts nothing. Proxies that declared nothing are left out of
every per-build judgement rather than counted as unable.

**A finding is sized by the bundle, never by the estate (M26.3).** What falls
short on many targets or many builds is one finding per rule — per rule and
axis for an emptied axis — whose id names neither, so one acceptance covers
the rule however many it reaches. Its parameters name the targets or proxies,
at most 100 in the check's own order, beside `targets_count` and
`targets_truncated` (or `proxies_…`), and its message gives the count. The one
finding per target is a stored unmet record's, bounded by the read that found
it, which says when it stopped.

**Simulation is two questions over one compiled candidate** — a source, a
stored version, or the active one (`POST …/policy/simulate`):

- **Dry-run** evaluates synthetic inputs and answers each with its effect,
  rule, line, matched terms and obligations. A case that would ask the engine
  a different question than the one written is refused: no `now`, a source
  address that does not parse, a grant with no expiry, an origin or an
  authentication method outside the vocabulary — each named by the request's
  path (`cases[0].now`) and the problem with it (`400 invalid_request {field,
  problem}`), never a sentence. External context enters as a grant of origin
  `external`, the form the engine reads it in.
- **Replay** re-evaluates the decisions recorded in a window — at most
  `10000`, and says when it stopped short — against the candidate, and
  answers how many it replayed, how many were unchanged, and every flip grouped
  by direction and by old and new rule. It is **pure and total**: no clock, no
  store read beyond the window, no provider called, every input taken from the
  stored record — including the external-context windows it counted, so a
  replay never probes. Its only access to state is the bounded window of
  records it is handed. A record that cannot be replayed faithfully — inputs or
  an explanation that do not decode, no recorded instant, a recorded address or
  grant instant that does not parse, a standing denial beside an explanation
  that allowed — is listed with its cause, a code and typed parameters, and
  the reason in English for `policyctl`, never skipped and never replayed as a
  different question. A relabel can be simulated
  alone, by overriding named targets' labels under the active bundle.

**Explain** resolves a decision id, or a session id to every decision taken for
it, into its story (`GET …/decisions/{id}`, `…/sessions/{id}/decisions`, which
answers a session's newest 100 and says `truncated` past them, M26.3): the
effect, the rule and its line, the claim-mapping version it was taken under and
the active one, with the directory a provisioned subject's groups came from
beside them (0043), the obligations, the grant that decided and its external
window, the inputs, the explanation and the snapshot exactly as stored, and why
it was unserved if it was. A record that cannot tell its own story is an
integrity fault, answered `500 decision_unexplainable` and logged at error —
never a partial story: inputs or an explanation that do not decode, no
recorded instant, no effect or one this server never writes, an allow the
engine did not make or that carries no snapshot, an unserved record that does
not say why, and a grant the explanation names that the inputs do not hold.

---

## 6. Identity, MFA, and credentials

- **Federation (M7).** OIDC and SAML brokers behind one interface
  (`identity.Broker`). The two protocols agree on the only thing this server
  needs — a browser goes somewhere, comes back carrying something, and what it
  carries names a person — so everything above the seam is written once:
  the flow row, its single use, the claim mapping, the session. That is what
  makes the mapping's guarantee provable rather than asserted: there is one
  place claims become attributes.

  **OIDC** is authorization code + PKCE only, with the ID token verified against
  the issuer's published keys. The implicit and hybrid flows are not implemented
  (they put a token in a URL, and therefore in a browser history, a referrer
  header and a proxy log) and PKCE is not optional. **SAML** is Web SSO,
  HTTP-Redirect out and HTTP-POST back, with a narrow profile stated rather than
  configured: no IdP-initiated login, no unsigned assertion under any
  configuration, and `InResponseTo` checked against the flow this server started.
  Encrypted assertions are not implemented and are a feature rather than an
  omission.

  **An explicit mapping** turns IdP claims and groups into policy attributes; it
  is versioned, validated at authoring time, and named in the decision record,
  because "why did Alice match the `sre` rule" is answered by the mapping as
  often as by the rule. It is an **allow-list, not a transform**: a claim it does
  not name does not become an attribute — not renamed, not passed through, not
  namespaced — and a claim may not be mapped onto a name this server sets for
  itself (`chain_hop_proxy_id`, anything under `hoplock.`). A group entry may
  list the directory sources it applies to (`directories`, 0043): one more
  exact key matched beside the group's name, so there is still no prefix rule,
  no pattern and no wildcard. Transformation
  languages are deliberately absent: a mapping language is a policy language,
  and this product already has one. Multi-IdP federation, complex
  claim-transformation rules and SCIM provisioning are Enterprise's, behind
  `ext.IdentitySync`; what a registered sync applies, and how, is Control's
  (the directory door, below).

  **A flow is a row, not process memory**, and single use — the same two rules
  the MFA challenges below live by, for the same two reasons: nothing makes a
  browser's callback land on the node that started the flow, and a replayed
  callback must be told "spent" rather than "never issued".

  **A claim mapping a tenant has not authored maps nothing.** That is the safe
  direction: identities arrive with no attributes and no groups, and a policy
  that grants on attributes grants nothing. A stored mapping that no longer
  parses is an **outage**, never an empty mapping — falling back would silently
  strip every attribute in the tenant, which reads as a permissions bug and
  would be debugged as one.

- **The directory door (M7, M15, M28, 0040, 0042, 0043).** A registered
  `ext.IdentitySync` provisions subjects ahead of their first login through
  Control's `ext.SyncSink` (`internal/provision`). Each identity and group
  names the directory it comes from, its **source**
  (`^[a-z0-9][a-z0-9-]{0,62}$`, required), and everything Control keeps about
  it is keyed by `(tenant, source, ExternalID)`: the link and the group, the
  ordering by `UpdatedAt`, a deactivation kept ahead of its create, a group's
  tombstone, the delivery a retry owes, and the per-identity lock. So one sync
  may feed several directories into a tenant, each keeping its own ids — two
  that both call somebody `00u1` provision two subjects — and a subject's
  groups resolve among the groups of its own source, never another's with the
  same id. Control allocates the subject id when it first links a source's
  `ExternalID` (`dir-…`, which has no `:` and so is never spelled like a
  federated `<connector>:<subject>`), and the link row is the join, never the
  username. A subject is still one identity in one directory: the link's
  subject id is unique per tenant, which is the key the decision path joins
  the deactivation by (M28).

  The word "source" means two things on a directory subject's read, and each
  is shown where it belongs: the subject's top-level `source` is what asserted
  it (a connector, `local`, or for a directory subject the sync's provider),
  unchanged since 0011; `directory.source` is the directory it comes from. Rows
  written before the source existed are keyed under `default`, which a sync
  rebuilt to send it carries on with.

  **The directory is the only writer of what it provisions.** A provisioned
  subject's groups, attributes and login name come from the directory: its
  attributes and email are offered to the tenant's claim mapping as claims, its
  groups resolved from id to the directory's group name and offered under the
  claim `groups.claim` names, and only what the mapping names becomes an
  attribute or a group, with the mapping's version on the row (M4). A group
  named N from directory S matches the entry that lists S under
  `external: N`, if one does; otherwise, unless `groups.require_directories`
  is set, the entry with `external: N` and no `directories`; otherwise
  nothing (0043). A login's group claim matches only entries with no
  `directories`. The scoped match is *instead of* the unscoped one, never as
  well as it, or scoping could add a group and never take one away; and
  requiring scoping is a key in the document rather than a rule that changes
  with how many directories have written, so the version a decision record
  names still says what it mapped. A renamed group maps nothing until the
  mapping names the new name.

  A provisioned subject's login names are exactly the
  directory's username, replaced on each write; one another subject in the
  tenant presents, from any source, is `KindConflict`, and an existing subject
  is never adopted or merged. So a person who moves from one directory to
  another is two subjects, and the second's login name is refused while the
  first still presents it. An
  operator's `PUT` or `DELETE` of it is `409 subject_directory_managed`; the
  lock, role bindings and local group membership remain an operator's, and
  local membership merges into its groups as it does for a federated subject.

  **A new mapping version reaches every directory subject by itself** (0043),
  because a directory that re-pushes unchanged data writes nothing and a
  person the directory never changes would otherwise keep what an older
  mapping gave them. A provisioned subject whose row names another version
  than the tenant's active one is stale, a deactivated one included, and is
  recalculated as a sink write recalculates one: in batches of 200 in subject
  order, each its own transaction under the tenant's directory-groups lock
  shared and each identity's own lock, through the mapping active as the
  batch runs, with the owed `cache_invalidate`s published after each commit as
  a group change publishes them (one per subject, or one for the tenant past
  64), and no session ended. The mapping's `PUT` never waits for it and its
  transaction writes no subject: it starts the tenant's run on the node that
  took it, and a sweep on every node runs each tenant this process has seen
  with a stale subject once a minute, which covers a mapping written by
  `identity mapping-put`, a node that stopped mid-run, and a restart. The
  tenants it has seen are the configured one, each a proxy subscribes in,
  each whose mapping is written or read there, and each the sync writes in,
  because the store cannot list tenants (M18); every tenant a decision can be
  taken in has a proxy. Progress is never stored, so overlapping runs cost
  only reads and a tenant always ends on its newest mapping, and a run also
  delivers an invalidation an earlier one committed and could not publish.
  No identity sync is needed. Each run that
  recalculated anything records `operator.claim_mapping.applied` with its
  counts, as the version's author, and `stale_directory_subjects` on the
  mapping's read counts what remains. The read also names each group entry in
  the document's order with the directories it is scoped to (`group_map`), so
  a reader — the console's claim-mapping screen among them — says which entry
  serves which directory without parsing the document. Federated and local
  subjects reach a new mapping at their next login.

  **A mapping can be tried before it is written** (0068). `POST
  …/identity/claim-mapping/validate` (identity:read) parses a document as the
  `PUT` does and refuses it as the `PUT` does; one that parses is answered with
  the digest a `PUT` of it would store, what it can produce, its group entries
  and up to 16 samples mapped through `Apply` for a sign-in and
  `ApplyDirectory` for a directory — the one mapping code both doors use, so a
  preview never re-implements matching. A sample may instead name a
  provisioned directory identity, mapped from what its directory last wrote
  through `provision.Mapped`, the recalculation's own path; what a directory
  wrote is not otherwise readable on this surface, and a document written to
  copy a field into an attribute would read it back, so that sample is
  answered to identity:write alone. It stores, records and starts nothing.
  `GET …/identity/directories` (identity:read) pages the sources that have
  written a link or a group in the tenant, by source, each with its
  provisioned identities and the deactivated ones among them counted (M26):
  what a scoped entry is chosen from. The console's claim-mapping screen
  edits a draft of the next version in two views of one document — visual,
  claims that become attributes and group names that become local groups, the
  entries for one name together; and its source — each edit the smallest
  change to the text (0066's document model), each typed name held to the
  server's own patterns and reserved names, generated from `identity.Rules()`
  into the file the console builds from; and the write, an activation,
  confirms by typing the tenant's id.

  **A connector may be tied to the directory.** Its `directory_claim` names the
  claim in its assertions that carries the directory's `ExternalID`, and its
  `directory_source` the source that id is unique in; it names both or
  neither. Both are validated when the connector is written (`identity
  connector-put --directory-claim --directory-source`), refused while no sync
  is registered, the source refused too while nothing in the tenant comes from
  it (the error names the sources the tenant has, so a misspelt source is
  caught then rather than at somebody's sign-in: provision first, then tie),
  and both are shown on the sign-in methods. A login through such a connector
  looks the link up by `(tenant, directory_source, claim value)`, reaches the
  subject the directory provisioned, links the federated identity to it and
  rewrites none of it; with no provisioned match it is refused
  (`federation.not_provisioned`)
  and nothing is created, because a subject made at login beside the
  directory's would be the second identity de-provisioning never reaches. A
  login through a connector not tied to the directory that resolves to a
  directory subject authenticates it the same way, and one that would add a
  login name a directory subject presents is refused
  (`federation.login_refused`).

  **A deactivation takes effect when the directory says so** (M28). A login
  that resolves to a deactivated subject, through any connector or the local
  path, is refused (`federation.subject_deactivated`) and recorded, and a
  north-bound credential of the subject stops authenticating, so one minted the
  instant before the deactivation committed is no way back in.

- **Users, groups, roles and RBAC (M7, M18).** Local users and groups are
  first-class records, so a deployment works before any IdP is connected and
  break-glass access exists when the IdP is down. Group membership from either
  source feeds policy identically — a rule cannot tell where a group came from,
  which is why the two are merged into one sorted list on the subject row and
  nothing downstream records which half was which. So an operator reads a
  group the same way policy does, as a name: `GET …/groups` lists every name
  on a subject's groups, a role binding's group or a group record, once, with
  its members counted and its roles; `?group=` on `…/subjects` answers its
  members, and `?group=`, `?subject=` and `?role=` on `…/role-bindings` what
  a holder holds directly or who holds a role (0054). A group record is
  reported where one exists, and its absence is not an error.

  **The role set is fixed and lives in code** (`internal/identity/rbac.go`):
  integration, requester, auditor, policy-author, grant-admin, fleet-admin,
  admin, over a closed permission enum. There is no `roles` table, because a role whose permissions
  are rows is a role whose permissions can be widened by an UPDATE. What *is*
  data is who holds which role, per tenant: a role granted in tenant A confers
  nothing in tenant B, including to an administrator, and that is the binding's
  primary key rather than a filter somebody remembers to apply.

  **RBAC is enforced in one place**: the north-bound route table
  (`internal/httpapi/north`). Every route is registered with an access class and,
  where it resolves a tenant, one permission; the middleware authenticates,
  resolves exactly one tenant from the principal's scope — or, on a
  cross-tenant read, the set of tenants where the permission is held (M24) —
  and checks that permission before a handler runs. A handler is never asked,
  because M18's failure mode is not a wrong decision in the middleware — it is
  one handler that read the tenant from the path itself, or chose its own set. The console (0049–0060) reaches it through the
  API, so there is no second enforcement point to keep in step.

  **"Own" is an access class, never a branch in a handler (0016).** A route
  about the caller's own records in a tenant — a requester's grant requests —
  is `AccessSelf`: the same one tenant and one permission, and then the
  **subject resolved from the principal**, never asserted by the caller, which
  is M18's rule for the tenant applied to the subject. Whose record a row is
  cannot be known until it is read, so a permission that depended on it would be
  one the handler decides; instead no path, query or body on such a route
  carries a subject, the store answers with the subject in its `WHERE` clause,
  and somebody else's record is not found rather than found and refused. A
  machine token has no own records and is refused (`subject_required`).

  **Two roles hold none of the read set** every other role carries, for
  different reasons. `integration` is somebody else's software and reads
  nothing on purpose (M16). `requester` holds exactly `grant:request`: it asks
  the registered workflow for access for itself, and reads and withdraws its
  own requests through the self routes and nowhere else — so it never changes
  anything blind, and it reads none of the tenant's audit, decisions or
  identities, which nobody needs in order to ask.

  **What each role may change beyond the read set** is a least-privilege
  decision per grant, and `TestTheRoleTableIsHeldWhole` holds the table whole.
  `policy-author` holds `policy:write`, `policy:publish` and `target:write`:
  a label is a policy input, and the author already changes every decision by
  publishing. `grant-admin` holds `grant:write`, `grant:approve` and
  `session:revoke`: every act on the revocation stream narrows access — the
  worst a desk can do with it is end sessions, which it already does by
  revoking grants — and each is recorded with its actor. A subject lock and a
  target quarantine (M28) sit under it for the same reason: both only narrow
  access, and the permission already ends every session in the tenant, which
  is the larger lever. `fleet-admin` holds
  `fleet:write` and `target:write`: it owns the estate it labels, and a
  relabel is diffed, simulable and recorded with its before, so a label that
  changes decisions is never a blind write. `admin` holds every permission,
  and is alone in holding `identity:write` (the claim mapping can grant
  groups), `ca:rotate` (it can invalidate every certificate), `audit:retain`
  (it removes evidence), `access-context:write` (a standing pre-approval for an
  external system to open access, larger than `grant:write`) and
  `report:write`.

  **A host names a permission; Control defines it (M15).** A host binary's
  routes (0015) name one of these codes and never declare one: declaring a code
  would also mean saying which fixed roles grant it, and then what `admin` means
  would depend on which binary is running. So the closed set carries the codes
  Hoplock Enterprise's routes need and Control's own do not — `report:write`
  (changing report schedules and campaigns: `admin` only, because the auditor
  changes nothing and no narrower role's meaning covers it) and `license:read`
  (licence and entitlement state: every role that holds the read set, because
  it is data about no one; `integration` and `requester` hold no read beyond
  their one permission). Control serves no route
  that needs either. A host surface no defined code fits is an upstream request
  for a new one, never a reason to open the set.

- **Break-glass is asserted, never inferred (M7).** A local credential is flagged
  at the moment it is minted; the flag travels on the principal, is stored on the
  credential row and on the subject row, and is written into the decision record
  and the audit record. A reader never has to conclude "break-glass" from
  `source == local`, because "local" will one day mean something else. The audit
  record is part of the login rather than a side effect of it: a break-glass
  login this server cannot write down is one it refuses, since an unrecorded one
  is worse than one that looks normal.
- **MFA orchestration.** The contract makes MFA entirely this server's concern:
  the proxy relays and polls. That means owning challenge lifetime, poll
  intervals, replay resistance, and the deny-on-expiry path — none of which is
  a provider's business, because all of it is the same whichever provider is in
  play. A provider supplies a factor and answers "how is it going"; everything
  else is `internal/identity`'s.

  Four rules that follow, and each has a test:

  - **A challenge is single use.** A resolved one is never replayable,
    whichever way it resolved — an approved one most of all, since replaying it
    turns one approval into an unlimited supply. The row is kept and refused
    rather than deleted, so a later poll is told "spent" rather than "never
    issued": two different facts that deserve two different audit records even
    though they share a status code.
  - **Expiry is a deny**, never a `200` that leaves the proxy polling.
  - **Challenges are rows, not process memory.** Nothing makes a proxy's polls
    land on the node that issued one, so an in-memory challenge answers
    "unknown token" — a deny — to a user who did nothing wrong, on a deployment
    that has merely been scaled out (M5).
  - **Poll rate and a poll budget are both bounded.** A poll inside the
    advertised interval is answered from the stored row without consulting the
    provider; past the budget the challenge is abandoned. A caller that ignores
    `poll_after_ms` is finite either way.

  Determinism matters for tests — the proxy's mock models it with a "pending
  polls" counter, and the conformance suite depends on that behaviour being
  reproducible here, so `identity.ScriptedMFA` mirrors that fixture field for
  field. It is a CI facility and not a second factor: a subject enrolled with
  it has one that answers the way its row says it will.
- **Credential brokerage (proxy D6a).** The route names the target credential
  method. Beyond selecting it, this server is the natural home for the
  credentials themselves: an SSH CA issuing short-lived, narrowly-scoped target
  certificates per session beats a long-lived management certificate sitting on
  every proxy's disk.

  **The CA is built** (`internal/credential`): per tenant, keyed through the
  `ext.KeyStore` seam so that custody can move to an HSM without a second code
  path. Its keys live in the deployment's **one key store**: a registered
  `ext.KeyStore` when there is one, else Control's software custodian, which
  holds the private half as AES-256-GCM ciphertext under a key-encryption key
  the database never sees; with neither there is no CA, and its routes answer
  `503 ca_not_configured` naming both. The daemon resolves that store once
  (`daemon.buildKeyStore`) and hands the same value to the CA and to the audit
  retention keys (§7), and the `ca` subcommands resolve it exactly as the daemon
  does, the host's registry included; a source test holds the one resolution.
  The CA generates every key there (`Ensure`, `Rotate`) and asks it for every
  signer. `tenant_ca_keys.private_ref` is the key's name in that store
  (`ssh-ca:<key id>`), never its custodian: where the private half lives is the
  store's to say (`ext.KeyInfo.Custodian`, asked of it), and `ca show` and
  `GET …/ca` say what it says. **The CA never asks another custodian.** An
  active key the store does not hold — one made before custody changed — or a
  key it holds under that name that is not the bundle's is refused, naming the
  key and the store: `503 ca_key_not_held` from issuance and from `GET …/ca`
  (north-bound version 6), never a `401` (M11), and nothing is signed. A store
  that cannot be asked is an outage told apart from it (`503
  key_store_unavailable` south-bound, `503 ca_key_store_unavailable`
  north-bound). Start-up logs either for the configured tenant
  and starts, and **`ca rotate` is the way out**: it generates the new key in
  the resolved store and needs nothing of the old one's private half, so a
  routine rotation keeps the old key in the bundle for the overlap and a
  compromise rotation still removes it and revokes what it signed. Nothing
  rotates on boot, because targets must trust a new key before it signs. There
  is no installed base, so no migration moves a key between custodians.
  Certificates are minted over a public key **the proxy generated** — no private key ever crosses
  this API — and are scoped to a principal, a target, a session and a window of
  minutes. What SSH can enforce is the principal, the window and the critical
  options; there is no hostname field, so target scoping is enforced at issuance
  and recorded in `ssh_certificates.target`, which is what makes it auditable.

  **The CA's algorithms are `ext.KeyAlgorithm`, a closed enum with no
  post-quantum member, on purpose.** OpenSSH defines no post-quantum signature
  for certificates and `x/crypto/ssh` implements none, so a member would be a
  key the CA could generate and never sign with. When one exists, adding it is
  a member, a branch in the software custodian and the CA, and a check that a
  target's sshd accepts the type; `exhaustive` names every switch that forgot,
  and a tripwire in `internal/credential` fails the build the day
  `x/crypto/ssh` offers one, naming those steps. A value outside the enum
  renders as `unknown`, never as a real algorithm.

  **Rotation answers the outstanding-certificate question rather than deferring
  it.** A routine rotation retires the key into the trust bundle for an overlap
  longer than the maximum certificate lifetime, so nothing it signed outlives the
  trust in it and no session drops. A compromise rotation removes it from the
  bundle at once and revokes every outstanding certificate it signed. "We rotate"
  without both answers is not a rotation story.

  **It reaches a proxy through `brokered-certificate`, in the shape upstream
  chose rather than the one 0011 asked for.** A method value and its
  parameters are the Hoplock Proxy repository's to define, and `contract/` is
  vendored read-only here (M1), so 0011 raised the need upstream and
  `Hoplock/proxy#68` (merged, contract `4.4.0`) answered it. The method is
  vocabulary, so it moved `policy_version` to `5` (§4). Its ladder entry
  carries policy only — `credential.LadderEntry` renders it, and a tripwire
  fails the moment a certificate, a serial or a CA bundle appears on one,
  because the entry rides a cacheable decision (proxy PLAN §5.4). The
  certificate comes back per session from `POST /v1/credentials/certificate`,
  signed by `CA.IssueForSession` over the key the proxy just generated, and its
  serial is stamped on the session's `provisioning` record as
  `credential_certificate_serial`, which joins to the certificate's row in
  `ssh_certificates` (§4, §7). An applied enforcement rung on a route whose
  only method is `brokered-certificate` is refused at authoring time, because
  the proxy creates nothing on the target to enforce it with.

---

## 7. Audit, telemetry, and export (M8)

- **Ingest** — idempotent on `record_id`, batch and priority paths, with the
  priority path durable before it acks (§4). Idempotency is the database's: the
  submitted ids are checked and the survivors inserted under a lock held on the
  stream, so concurrent writers on different nodes cannot both take a chain
  position. **A batch is all or nothing.** The contract documents `accepted` as
  "fewer than sent means the rest were duplicates; the proxy may drop them", so
  a count short by anything other than duplicates would tell the proxy to
  discard records this server never stored — a malformed record therefore fails
  its whole request with a `400` and stores none of it.
- **A `400` costs exactly the refused record** (the contract since
  `Hoplock/proxy#71`; proxy D8 as its phase 0046 amended it). The proxy isolates
  what this server refuses by resending halves of the batch, delivers the rest,
  and **sets aside** each record refused on its own. It never resends one, keeps
  it on its disk only until its window evicts it (first of all classes), and
  reports it in a `logging.gap` record (below). So a refusal never holds up the
  records behind it, and it is never a delay: a refused record is **lost to this
  store**. Every other failure is retried. That puts one rule on this server:
  answer `400` only for a record it will never store (malformed, or naming a
  tenant its proxy is not enrolled in), or for a request bound that halving
  cures (more than `audit.max_batch_records`, or a body over
  `south.max_log_body_bytes`, 4 MiB by default — the two log paths' own
  limit, larger than `south.max_body_bytes`, because a full default batch of
  a busy session's capture is about 2.7 MiB of JSON). Halving cures a body
  limit only while one storable record fits it, because a batch of one cannot
  be halved, so a `south.max_log_body_bytes` below one record the `audit:`
  bounds admit is refused at start-up (`config.MinLogBodyBytes`). Never answer
  it for a condition that passes. A
  timeout, a store failure or overload is a `5xx`, which costs the proxy
  latency and not records. M11 already forbids answering any of them with a
  `401`.
- **A record may belong to no session, and accepting it is the contract's rule**
  (`Hoplock/proxy#71`). `session_id: ""` means the record belongs to NO
  session, and a server MUST accept it on any `kind`. Three records arrive that
  way today. The first is an orphan sweep's `device.config.change`
  (`provisioning`, batch path), because a sweep belongs to nobody's session. The
  second is the sweep's own failure, `device.account.sweep_failed`. It is
  **`kind: policy_decision`, `severity: critical`, on the priority path**, and
  never an `error` record. The third is a `logging.gap` reporting on either
  (below). All three are stored as belonging to no session, and `""` is never
  looked up as a session. The by-session lookup and `explain` refuse it rather
  than return every session-less record in the tenant. The reason to accept
  is what a refusal costs (above). The proxy would set the sweep failure aside
  and never deliver it. That record is the only one that says a privileged
  administrator was left standing on a device (proxy D13), so refusing it loses
  it, and it is not merely late. `Parse` accepts `""` on every kind, and the
  by-session reads (`Reader.Session`, `SessionLoss`, `Algorithms`,
  `SessionCertificates`) and explain refuse it.
- **The kind and severity enums are closed, and a record outside either is
  refused** (`audit.Kinds`, `audit.Severities`, both the contract's). The kind
  is the one the refusal is for: it is what every query below filters by, so a
  kind nobody knows is a record nobody finds. The severity is refused here and
  not by the database, whose column carries no `CHECK` (0003), because a
  constraint violation would be a `5xx` the proxy retries rather than one
  refused record. **Refusing either is loud, and "loud" means one record.** The
  refused record is set aside on the proxy and lost to this store (above). What
  arrives in its place is a `logging.gap` with `gap_cause: refused`. The gap
  names the record (`gap_record_ids`), its kind (`gap_kinds`) and this server's
  own answer (`refusal_code` and `refusal_message`, whose text names the value
  refused). It sits in the session's own timeline, `critical` when the refused
  record was. That is the trade, taken knowingly. Accepting would keep the
  record where no query looks, and nothing would say so. Refusing loses the
  record, and the gap says so and names what was refused. An unknown kind or
  severity means the proxy runs a contract this server has not vendored yet, so
  the fix is a re-vendor and never a local addition: adding either is an
  upstream change (M1).
- **A gap in a proxy's stream is a record, and it is not a break in the chain**
  (proxy D8 as its phase 0046 amended it; `Hoplock/proxy#71`). A proxy loses a
  record to this server in exactly two ways, and it reports both in a
  **`logging.gap`** record: `kind: error`, `event: logging.gap`, one per
  affected session and cause. It carries that session's `session_id` (`""` for
  records that belonged to none) and the `subject`, `login` and `target` of the
  first missing record that had them. It is `critical` when anything missing was
  critical, because a blocked command absent from this store is itself a
  security fact, and `warn` otherwise. Its severity picks its path, as it does
  for any record. The two causes:
  - **`evicted`: this server never received the records.** The proxy's disk
    buffer is bounded by a window of bytes (`logging.buffer_max_bytes`,
    bootstrap, default 1 GiB). An outage past the window evicts whole files,
    oldest first within each class: records this server refused, then stream
    capture, then other batch records, then priority records. The records of a
    **pinned** session are never evicted. A session is pinned when its route
    carries `require_session_capture` (§5.2), or when its device account can be
    attributed only by its account-mapping event (proxy §5.3). The report
    arrives once delivery resumes, after the records that survived.
  - **`refused`: this server received the records and refused them itself**,
    with a `400` (above). The report is sent when the refusal happens. It names
    the refused records (`gap_record_ids`, at most 64, with
    `gap_record_ids_truncated` past that) and repeats this server's own
    `ErrorResponse` (`refusal_code`, `refusal_message`). The proxy keeps a
    refused record only up to its window and evicts it first of all classes.
    What it holds is kept for an operator, and it is not a queue that will be
    replayed: upstream names replaying it as a follow-up and has queued none,
    so nothing here may count on it.

  Both causes carry `gap_records`, `gap_bytes` (their size on the proxy's
  disk), `gap_kinds`, `gap_critical`, and the span, `gap_first_at` and
  `gap_last_at`. The span runs from the earliest to the latest `timestamp` among
  the missing records, RFC 3339 UTC to the nanosecond. Every key is query
  surface. Upstream `api/README.md`, "When records do not arrive", is the
  specification, and it is cited here, never restated. **A session can carry
  more than one report of one cause.** The proxy folds later losses into a
  report only until it first sends it. After that it never changes the report
  under its `record_id`, because this server de-duplicates on it, and the next
  loss starts another report. The reports count disjoint records, so a
  session's loss is their **sum**, never the latest report. A report's
  `timestamp` is when the proxy wrote it, not when the hole was. It arrives
  after the records around the hole, often after `session_end`, so a timeline
  places a gap **by its span**. **The chain says nothing about a record that
  never arrived.** It proves that what this server stored was not altered or
  removed. A gap is the proxy's own statement of what this server never stored.
  So a stream that verifies is not proof that nothing was lost, and a gap is not
  tampering: `audit-verify` reports a break, and the gap records report a hole.
  The gap records are stored and indexed by session, `gap_cause` and span
  (derived `gap_*` columns, with `gap_critical` a count), a session's loss is
  summed across its reports (`Reader.SessionLoss`), and the console's audit
  view shows them (0057): each gap at its span in a session's replay, the
  session partial, and the gaps of no session on the per-proxy view.
- **Storage** — append-only, hash-chained per tenant per stream; a verifier can
  prove no record was altered or removed, and reports the first break with the
  record, the position and both hashes. A **stream is the submitting proxy**:
  the unit that already writes in order, so serialising it costs nothing, where
  one chain per deployment would put the whole fleet behind one lock and one
  chain per session would make a deleted session undetectable. Session capture
  (pty streams) is stored in its own table so no query over the records drags a
  megabyte of terminal output along, and the chain covers it through a digest
  inside the hashed record.
- **What the chain does and does not defend against.** It detects anybody who
  can reach the database but cannot rewrite every later record in the stream: a
  stray `UPDATE`, an application bug, a restored row, a partially-successful
  attacker. It does **not** defend against one who can rewrite the whole chain,
  because the verifier's only input is the database. Closing that needs an
  anchor published outside this system on a schedule, which is future work and
  is deliberately not claimed: an audit store that overstates its guarantee is
  worse than one that states a smaller one, because the overstatement is what
  somebody builds a compliance claim on. Deleting a stream's newest records,
  or a whole stream, rewrites no later record either: the chain cannot see it,
  and only that anchor would.

  **Retention holds to the same guarantee because it is signed** (0024). A pass
  signs where it left the stream — the tenant, the stream, the sequence it
  deleted through and that record's hash (`audit.RetentionMessage`) — with the
  tenant's retention key, and a capture pass signs the instant before which
  captures may be gone. The key is per tenant (M18), Ed25519, named
  `audit-retention:<generation>`, and held by `ext.KeyStore`: a host's, or
  Control's software custodian, whose private half is ciphertext under a
  key-encryption key the database never sees — the one key store the CA's keys
  live in too (§6). The verifier checks each
  seal against the key store's signer and never against a public half a row
  holds, because a stored public key is replaced together with the marker it
  vouches for. So a writer of the database alone cannot make a deleted prefix,
  or an emptied capture, verify as lawful retention: an unsigned marker, a
  signature that does not check, a key the store does not hold, or a retained
  capture whose record — by the timestamp inside its hashed body — is not
  before a signed watermark, is a `retention-marker` break. **It claims no more
  than that.** Whoever holds the key — the key-encryption key and the
  database together, or the key store — or controls this server signs what it
  likes; the anchor above is what would close that too. A marker written before
  0024 is unsigned, cannot be told from a forgery, and is a break that no pass
  builds on; nothing is deployed, so no path signs one after the fact.
- **Redaction is recorded, not silent.** A password-shaped attribute is
  replaced before anything is hashed, and the key is listed in the record's own
  `redacted` field — a record carrying a credential is still a record of
  something that happened, so refusing it would delete the evidence of the bug
  that produced it, and removing the value without saying so would be a record
  that lies by omission.
- **Query** — by session, subject, target, decision id, proxy, the acting
  principal, time range, kind, severity, event name, grant reference and
  device field. "Show me every
  blocked command on `env=prod` last week, and who approved the access that
  made it possible" is one query joining audit to decisions and to targets —
  `env=prod` is a label, and labels live on the target rather than on the
  record — and it is the demo that sells the product. The north-bound surface
  serves it all under `audit:read`: the general query over every projection
  (`GET …/audit/records`), one record by id with its chain position and hash
  (`GET …/audit/records/{record_id}`, the read-back the conformance suite's
  durability assertion uses), one `stream` record's session capture for
  replay (`…/audit/records/{record_id}/capture`: the bytes in base64 beside
  the size and digest the record's hashed body carries, `retained: true` and
  no bytes once a retention pass emptied it, and a 404 for a record that
  never carried one), the showcase join, the drift feed, the unmet
  algorithm policy, the negotiated-value questions, the gaps and a session's
  loss, and the certificate join. The acting principal is
  `attributes.principal_id`, which every record this server writes for an
  act carries and no proxy's record does: `?principal=` answers what one
  operator, token or supervisor did here (M19), through a partial index of
  its own (`audit_records_principal_idx`) in the audit order. It is never the
  supervisor's `acting_operator`, which nothing filters on.

  Each of those lists is bounded by its caller (M26). The general query, the
  showcase join, the drift feed, the unmet policy, the gaps and the
  certificate join page by recorded-at, stream and chain sequence, newest
  first unless `?order=asc`. That key is total, and
  `audit_records_order_idx` serves it, replacing the index on recorded-at
  alone. A window narrows a page but is never the cursor, because many
  records share an instant. A cursor binds the whole selection the reader
  applies, and an item of the drift feed, the unmet policy or the gaps
  carries its record's `stream` and `chain_seq` beside its instant, because
  a cursor holds nothing its caller was not handed (M26.2). An item of the
  showcase join carries its record whole, under `record`, rendered exactly
  as an item of `…/audit/records`, with its target's `target_zone` and
  `target_labels` and the decision's `decision_id`, `grant_id` (absent when
  no grant supplied the access), `matched_rule`, `route_type` and
  `decided_at`; a decision the store no longer has is `decision_found:
  false` and none of those. A blocked command is a record whose `action` is
  `block_command`, of kind `policy_decision` — what the real proxy records,
  event `command.policy`, for either filtering tier — or `command`; and its
  decision is the one the record names or, since the proxy stamps
  `decision_id` on a session's `authorize` record and on no other, the one
  that record names for the same session on the same proxy, which also
  reaches the decision a cached session was served by.
  `audit/negotiated` counts sessions, and pages by each session's latest
  matching record, which each item carries as `latest_recorded_at` beside
  its `session_id`. The per-session reads keep their bound of 500 records
  and say `truncated` when it cut them: a session's certificates and its
  algorithm summary, which still summarises the first 500. A session's loss
  is one row per cause — `cause`, `reports`, `records`, `bytes` — and is
  never cut.
- **Reports** — a registered `ext.ReportProvider`'s packs, served by Control
  (0044, M15) under `audit:read`, because a report is the audit store,
  summarised. With nothing registered, the query above, explain and
  simulation are the reporting available. `GET …/reports` lists every
  provider in registration order — `provider`, `version`, and `reports`, each
  `report`, `formats` (wire codes) and `parameters` (`name`, `required`,
  `values`) — for the tenant the middleware resolved, answering `200`
  whenever Control can: a provider that failed, offered a descriptor Control
  cannot serve, or had not answered within the request's bound is listed with
  `error` (`report_provider_failed`, `report_provider_unavailable`) and no
  reports. It is exempt from M26's paging, sized by registrations, not the
  estate. `POST …/reports/generate` takes `{provider, report, from, to,
  parameters, format}` in the body, never the path (a provider is a module
  path). Control asks `Reports` again and generates only what is listed for
  the tenant (`404 not_found` otherwise), and refuses `400 invalid_request`
  naming the field for a format not listed, a required parameter missing, one
  not named, a value outside a closed set, or a period that is missing,
  unparseable, or does not start before it ends (`from` inclusive, `to`
  exclusive). Then `Generate`'s `Report` must be the format asked for in its
  media type (`application/json`, `text/csv; charset=utf-8`,
  `application/pdf`), or it is `502 report_provider_failed` and its body is
  closed unread. The body is streamed in that media type, with
  `X-Content-Type-Options: nosniff`, `Content-Disposition: attachment` (a
  filename in `[A-Za-z0-9._-]` from the id and the period), `Cache-Control:
  no-store` and no `Content-Length`. Its status waits for the first byte: an
  error before it is answered in the envelope, and one after it, or the bound
  running out, aborts the response, never a short report (M11). The route's
  bound is `north.report_timeout` (10 m, between `north.request_timeout` and
  1 h); `north.max_concurrent_reports` (2) caps generations per node beside
  the decision path (M5), one past it `503 report_generation_busy` with
  `Retry-After`. `Generate`'s `ErrNotFound` is `404`, its `ErrInvalid` `400`
  with its message, `ErrUnavailable` from either call `503
  report_provider_unavailable`, and anything else — `ErrDenied` included, for a
  provider never decides who may read — `502 report_provider_failed`; never a
  `401` or a provider's `403`. `server.CallerFrom` answers inside both calls,
  for attribution. Control records nothing of a generation, as it records
  nothing of a query. What stays a host's is in its own namespace (M27):
  schedules, campaigns and the history of generated reports.
- **Device fields are audit facts.** The ephemeral-account mapping record carries
  the `device_field.<name>` values the session was provisioned with (§5.2),
  because on a device that is one unit partitioned into many the
  target string alone does not say which partition the administrator was created
  in: `device_field.vdom` is the difference between an account scoped to one
  virtual domain and a **global** administrator on the same host. Storing them as
  opaque data is right; dropping them because the contract does not enumerate
  them is not.
- **The enforcement rung is an audit fact, and it is the rung that was in
  force** — never the one policy requested. The rung puts four fields on the
  record: `enforcement_execution`, `enforcement_reach`, `enforcement_verified`
  (`false` on an attested rung, because nothing here verified it), and
  `enforcement_attested_by`. Whether the record says `account-restricted` or
  `proxy-inspected` is the whole point of the vocabulary, so a session that ran on
  a different rung than the policy asked for must say so: a ladder degrades and a
  rung can be unavailable, and a record repeating the request would be a record
  that lies. The same holds for the credential method (proxy D14), which puts two
  more fields on the record: `credential_method` and `credential_rung`, the
  satisfied entry's position in `target_auth_ladder` **counting from 1**. A
  degraded credential is therefore rung `> 1`. These are the only names the
  proxy emits (`Hoplock/proxy#66`), and they are the only names this store
  reads, in its columns (`credential_method`, `credential_rung`) and on the
  north-bound surface. The value is kept exactly as it arrived; no stored row
  needed rewriting, because no producer ever sent anything but the 1-based
  `credential_rung`.
  Beside them sits `algorithm_profile` (§5.2), the profile **in force** on the
  target leg, because anything but `default` is a deliberate weakening of the
  proxy→target leg. The proxy stamps it on the session's `provisioning` record
  and on the `device.account.mapping` event **always, `default` included**. So
  an absent profile means the record is not about a target leg (a hop, or a
  failure before provisioning), never `default`, and a weakening is a query
  over one field. All three are **audit facts and never user-facing ones** —
  the single place §4.3's disclosure rule does not apply, because the rung in
  force is information about the estate rather than about the user's own
  request.
- **A brokered certificate is recorded by its serial, never by its bytes.** A
  `brokered-certificate` session's `provisioning` record (the one naming
  `credential_method`) also carries **`credential_certificate_serial`**. That
  is the decimal serial this server issued (`Hoplock/proxy#68`). It is `info`
  and arrives on the batch path. It joins a session to the row
  `ssh_certificates` keeps for the certificate the session presented, and the
  join answers both ways (`Reader.SessionCertificates`,
  `Reader.CertificateSessions`). The contract's own text says the serial goes on
  the "authorize record". The proxy writes it on the provisioning record,
  because the authorize record is written before issuance. The certificate and
  the session key are never on any record.
- **Every change the proxy makes on a device is a record.**
  `device.config.change` is `kind: provisioning`, `severity: info`, and it
  arrives on the **batch** path, one record per change: `platform`,
  `device_change_op` (`create`, `modify` or `delete`), the object as
  `target_account` plus `device_object_kind` when it is not an administrator,
  the route's `device_field.<name>` values, and the session id if there is
  one. A sweep's change carries no session id and no device fields, because a
  sweep has no route. It is the drift reconciliation feed: a
  customer's configuration monitoring sees every one of these changes, and this
  store is what lets a SIEM explain them (Enterprise E7 exports it). It is
  indexed by device, object and operation, as derived columns
  (`device_change_op`, `target_account`, `device_object_kind`).
- **A target the route's algorithm policy cannot reach is a record, not a
  mystery.** `target.algorithm_policy_unmet` is an `error` record at `warn`, on
  the batch path. It names the policy in force (`algorithm_profile`,
  `algorithm_floor` when there is one, and `algorithm_bans.<axis>` for each
  banned axis), `target_addr`, `algorithm_axis`, `algorithm_policy_cause` and
  `target_algorithms_offered`. The axis is `key_exchange`, `host_key`,
  `cipher`, `mac` or `compression`, or `public_key_auth` when the policy left
  the proxy's own key no signature algorithm the target accepts. The cause
  (`profile`, `floor` or `ban`) is the step of the expansion that removed the
  last algorithm the target offered on that axis, which says what to change.
  `target_algorithms_offered` is absent on `public_key_auth`, because the
  proxy's SSH library does not report the target's list there. The user is
  told only that it is an outage. It is how an operator finds the devices the
  secure `default` no longer reaches and the targets a floor or a ban has
  stranded (§5.2), and the publish-time report warns a policy author from it
  when a candidate route reaches that target under the policy it failed.
- **What the leg negotiated is a record, beside the policy it was dialled
  under** (`Hoplock/proxy#69`). Every session whose target leg came up has one
  `target.algorithms_negotiated` record: `kind: provisioning`, `info`, on the
  batch path, floor or no floor. It carries `target_kex_algorithm`,
  `target_host_key_algorithm`, `target_cipher_out`/`_in` and
  `target_mac_out`/`_in`, where out is proxy→target and a MAC is omitted in a
  direction whose cipher is AEAD. It also carries
  `target_public_key_algorithms_offered`, which names what the proxy
  **offered**, because the SSH library does not report which algorithm
  authentication used. The key exchange is `target_kex_algorithm`, not the
  `kex_algorithm` this repository once asked for: a record can describe three
  SSH legs, and every proxy→target fact carries the `target_` prefix. The
  device account-mapping event carries `target_kex_algorithm` too, from the
  driver's own privileged connection. The policy in force is stamped on every
  record that names the profile: the `provisioning` record, the mapping event,
  this record and the unmet record above. `algorithm_floor` is **omitted when
  there is none**, so absent means no floor, never an unknown one.
  `algorithm_bans.<axis>` is one attribute per banned axis, sorted and
  comma-joined, so "sessions under a ban on X" is a filter rather than a
  substring search. `algorithm_bans_unmatched` (`<axis>:<name>`,
  comma-joined, on the `provisioning` record) names the bans that build could
  never offer. These records are the only per-session proof that a floor or a
  ban held, and they are how the emergency runbook finds the sessions to end
  (`GET …/audit/negotiated`, whose limit counts sessions: the runbook's next
  step ends exactly the sessions listed, so a caller follows `next` until
  `truncated` is false before ending them). A walk lists each session once,
  at its latest matching record. A session that gains a newer one mid-walk
  moves behind the walk's position, so the next walk is the one that lists
  it again, or for the first time.
- **Grant context rides every record for a session** (`grant_context`),
  copied through by the proxy as opaque data. Store it as it arrives —
  including `additional_context`, which is a string **or** an object — and never
  parse it into policy: it is what lets an auditor answer "why was this allowed"
  without joining two systems by hand, and M16 is what puts it there.
- **Retention has to remove a chain's TAIL, never a record out of its middle.**
  Deleting a record leaves its successor pointing at a hash nothing produces,
  which is indistinguishable from tampering — the mechanism cannot tell a
  policy from an attacker, and it must not try. So a retention pass
  (`POST …/audit/retention`, `audit:retain`, the admin's alone) deletes a
  contiguous prefix of one stream — never its head, which the next record
  chains onto — under the stream's append lock, and records in
  `audit_retention` the sequence it deleted through and the hash of the last
  record it removed; verification then starts from there instead of from 1,
  `audit-verify` names the retained prefix in its OK line, and the deleted span
  is a documented fact rather than a break. The pass is itself an operator
  record on the control stream, committed in the pass's own transaction
  (`audit.Emitter.RetainPrefix`, `RetainCaptures`): a deletion the chain does
  not state, or a statement of one that never happened, would be exactly the
  silent gap M8 exists to rule out. Every pass that completes is recorded, one
  that deleted nothing too (0070), because it is still an operator's act: a
  pass by `before` that reaches no record past the stream's marker deletes
  nothing and writes no marker and no seal — there is nothing new for a seal to
  vouch for, so `audit-verify` sees no change — and its record says
  `operator.deleted` `0`, `after` the sequence the stream is already retained
  through (`0` with no marker), and the existing marker's `through_hash`, `key`
  and `signature`, or none of them with no marker. The marker carries the pass's seal and the
  key that made it (`audit_retention.key_name`, `signature`), so a marker signed
  before a rotation still verifies after it, and destroying a key makes every
  marker it signed a break that names it. A pass refuses to sign over a start
  that does not verify — a marker whose seal does not hold, a stream that no
  longer starts where its marker says, captures retained outside any signed
  pass (`409 retention_unverified`) — because a new seal there would launder
  it; and with no key store it is refused before anything is deleted
  (`503 retention_key_not_configured`, never a `401`, M11). Capture bytes are the exception
  that motivates it: a pty stream dwarfs everything else in the store, so
  "delete captures older than N days, keep the records" is the first retention
  rule anybody writes (`POST …/audit/captures/retention`) — and it is safe
  precisely because the record keeps the digest, so what is verifiable
  afterwards is that the capture is gone rather than that it was changed
  (`audit_captures.retained_at`) — and, by the tenant's signed watermark
  (`audit_capture_retention`), that a pass removed it. A capture pass ahead of
  the clock runs to now, because a watermark in the future would vouch for
  captures not yet recorded.

  **With an archive registered, retention waits on it** (M8, 0025). The
  archive holds a stream through the last sequence such that it confirmed
  every record through it and every capture of those records still here
  (`store.FeedRepository.ArchivedThrough`), and a pass reads that in its own
  transaction and again under the stream's append lock. Both halves only
  move forward, so the read can only under-delete. A pass by `through_seq`
  beyond it is refused whole — `409 retention_not_archived`, with `stream` and
  `archived_through_seq`, nothing deleted, sealed or recorded — because a pass
  by sequence names exactly what to delete, and deleting less while calling it
  done would be another act. A pass by `before` already means "as far as is
  lawful", so it deletes through the lesser of what the instant reaches and
  what the archive holds, and is sealed and recorded as any pass is. When the
  archive is at or behind the marker it deletes nothing, so it writes no marker
  and no seal, and it is still recorded, as held back. A capture pass runs no
  further than the `recorded_at` of the earliest capture the archive has not
  confirmed, read under the tenant's capture-retention lock, signs its
  watermark over the instant it ran to, and empties only confirmed captures,
  so a capture recorded earlier that arrives meanwhile is kept. Both answers
  carry `held_by_archive` (`false` with no archive), the prefix pass's also
  `archived_through_seq`, and `operator.audit.retained` the same facts.
- **Export** — the store's feed, and its consumers. Downstream consumers only
  (M8). A registered archive (`internal/archive`, 0025) and every registered
  sink (`internal/export`, 0026) are each handed every record of every tenant,
  per tenant and stream in ascending sequence, at least once, from a durable
  position per tenant, consumer and stream, off ingest and the decision path.
  What crosses the seam is what the record's link covers — `ext.AuditRecord`'s
  `Stream`, `Sequence`, `PrevHash`, `ChainHash` and the hashed `Body` — so
  either recomputes each link with `ext.ChainLink` and verifies a run without
  Control; a capture's bytes cross to the archive alone, after their record
  (`ext.ArchiveStore.ArchiveCaptures`), and to a sink never. A nil return
  confirms a batch; an error is retried after a backoff that grows to its cap,
  per consumer, tenant and stream. Per consumer, Control never has two calls
  of one stream in flight, and has calls of different streams in flight up to
  `audit.archive.max_in_flight` or `audit.sinks.max_in_flight`, so `Archive`,
  `ArchiveCaptures` and `Export` must be safe for concurrent use; a consumer
  that ignores its deadline holds a place until it returns and stalls only
  itself — the archive then holding retention back. Retention waits on the archive (above) and on no sink: a sink a
  pass overtakes resumes after the marker, the run is counted in its position
  row (`skipped_records`, and `skipped_behind` until it next catches up) and
  logged once at `WARN`, and the pass's `operator.audit.retained` record
  explains the gap. Delivery writes no audit record. `GET …/extensions` shows
  each consumer's lag for the caller's tenant, as scalars under one set of
  names — `streams_behind`, `oldest_unconfirmed_at`, `failing`, with the
  archive's `captures_waiting` and each sink's `skipped_by_retention` — on the
  archive's row and on each sink's registration. Control ships no sink: SIEM
  export itself is Enterprise's (§11).
- **Redaction** — the initial-auth password never reaches this server and must
  never be written even if a malformed record contains one. Assert it in tests,
  because "the proxy promises not to send it" is not a control on this side.

- **External access context is audited on this server's own chain** (M16).
  An accepted push is recorded as the grant it became — `grant.created`, with
  the credential that pushed it, the system, the assertion id, the mode, the
  window asserted, and the ceiling with whether it clamped
  (`grant_external_*`). An end that revoked one is `grant.revoked` with the
  credential that pushed it and `grant_external_ended`, plus what the end
  stated (`grant_external_ended_*`). Everything a push produced that is *not*
  an act on a grant is `access_context.push_refused`, or, for a push outside
  its integration's scope or from a credential the binding does not name,
  `access_context.escalation_attempt` at `critical`, or, for an end that named
  no window, `access_context.window_ended`. A binding written or
  removed is `access_context.binding_put` / `binding_deleted`, in the
  transaction that makes the change. None of these use the `grant_system` or
  `grant_reference` keys: those index a SESSION's grant context.

- **Standing denials and inbound actions are audited on this server's own
  chain** (M28, 0039). A lock or a quarantine placed or lifted is
  `operator.subject.locked` / `operator.subject.unlocked` and
  `operator.target.quarantined` / `operator.target.released`, written in the
  transaction that changes the row and only when it changed one, naming the
  actor and the reason code and text. An inbound action's every execution is
  recorded, and every record it writes carries `action_id`, `action_kind`,
  `external_ref`, `reason_code` and `provider`, with the actor
  `action-handler:<provider>` and no subject: the act's own record when it
  did something (those above, `grant.revoked`, or `operator.revocation.published`
  for a kill, written once the kill is published and only then);
  `action.unchanged` when it found nothing to act on, which is not the lever's
  event because that would claim an act that did not happen; `action.refused`
  when it refused, with the field at fault or the reason code
  (`break_glass_subject`, `out_of_scope`) and what was sent only where it is fit
  to be written. An `out_of_scope` refusal also carries `scope_field`
  (`subject_ids`, `target_ids` or `target_labels`) and `outside`: the first
  subject or target id found outside; `all_subjects` or `all_targets` for a
  dimension the kind reaches whole or a grant selector that lists no hostname;
  a grant selector's hostname as written, for a wildcard or a hostname with no
  target row; `unrecorded_target` for a session's hop to a hostname with no
  row; or, with `unknown_selector` naming the selector, the id of a session,
  grant or target Control holds nothing for. An unlock with `IfPlacedBy` that
  found a lock its action did not place is `action.unchanged` with
  `outcome_reason` `not_this_lock`, and the lock and its record stand. A repeat
  of an action writes nothing. The decision a standing denial made is
  a decision record like any other (§5.3).

- **A supervisor's named call is named on every record it writes** (M19,
  0048): `acting_operator`, the operator its `Hoplock-Acting-Operator` header
  named, beside the `sup-` `principal_id` that was verified, on the act's own
  records whichever service writes them — and on none written later by work the
  call started.

- **Identity provisioning is audited on this server's own chain** (0040).
  Every applied call of the registered identity sync is recorded on the
  tenant's control stream, in the transaction that makes the change, with the
  sync as the actor (`identity-sync:<provider>`, no person) and the
  `provider`, the directory's `source` and its `external_id` on every record
  (`identity_sync.refused` carries the source whenever the refused call named
  one):
  `identity_sync.subject_provisioned` and `identity_sync.subject_updated`, with
  the before and after of groups, claims and login names and the mapping
  version; `identity_sync.subject_deactivated`, with the reason code and the
  credentials and certificates it revoked, and
  `identity_sync.subject_reactivated`; `identity_sync.group_upserted` and
  `identity_sync.group_deleted`, with the members re-derived; and
  `identity_sync.refused`, with the field or the conflicting subject. The
  revocations a deactivation makes write the records their own services write
  (`grant.revoked`, `grant.request_closed`, `operator.revocation.published`),
  with the sync as the actor. A replay or a stale write writes nothing.

---

## 8. Cross-cutting conventions

- **Module path**: `github.com/hoplock/control` — it tracks
  the repository URL, not the product name, because a Go module path that does
  not resolve to its repository cannot be fetched by path. The component is still
  called Hoplock Control everywhere prose refers to it.
- **Go**: the `go` directive is the floor; CI builds on both the floor and the
  latest stable, with `GOTOOLCHAIN: local` so the floor is enforced rather than
  asserted. Same reasoning as the proxy's PLAN §8.
- **Config**: YAML, documented in `config.example.yaml`, strict decoding
  (unknown keys are an error). The one exception is a top-level key a host
  binary declares as its own (M15): it is accepted, handed to the host
  undecoded, and may never be a key Control defines. Every other unknown key is
  refused with the line of the file the operator wrote.
- **License (M14)**: Apache-2.0 `LICENSE` plus the per-file SPDX header in
  `docs/LICENSE-HEADER.md`.
- **Errors/logging**: no secrets, no credentials, no tokens in errors or logs.
  Every response carries a correlation id; every `5xx` says outage, never deny
  (M11).
- **Migrations**: forward-only, versioned, applied by an explicit command —
  `hoplock-control migrate` (`--dry-run` prints what would be applied and
  changes nothing), also reachable as `make migrate`. Never automatically on
  boot in production, where two nodes starting at once must not race; the
  server has no code path that migrates. A migration's checksum is recorded
  when it is applied, so editing a merged one is an error rather than a silent
  divergence between two deployments.
- **Testing**: unit tests per package; the policy engine tested exhaustively and
  in isolation; Postgres-backed tests against a real database in CI; the
  conformance suite (M1) run against this server **and** the proxy's mock.
- **Releases (M23)**: an annotated tag `vMAJOR.MINOR.PATCH` of the one module,
  cut by CI from the merged PR whose `CHANGELOG.md` names a version with no tag,
  and every phase releases in its own PR. `make release-check` says what a
  change releases and refuses a number it does not earn. It diffs the public
  packages, derived with `go list`, against the latest release with
  `golang.org/x/exp/cmd/apidiff`, pinned by `APIDIFF_VERSION` in the Makefile
  for the reason golangci-lint is pinned. `make release-check-guard` proves its
  refusals against a throwaway repository. A build reports the version Go
  stamps from the repository's tags; `make build VERSION=…` overrides it only
  for a build outside a git checkout.
- **CI**: build, vet, test, lint, migrations check, contract-drift check,
  conformance, `govulncheck`, and the release check with its guard, on every
  pull request and push. On a push to `main`, the `release` job runs after
  every other job has passed. It is the only job with `contents: write`, and
  it tags only the merge that introduced a version.
- **North-bound answers name every member.** Every answer is rendered
  through a view whose every field has a snake_case `json` tag, under the
  proxy's name where the proxy has one (M19). A store, fleet or service
  struct is never rendered directly, because its field names are Go's, and a
  rename inside Control would then change the wire without failing anything.
  An instant is RFC 3339 in UTC, and a zero instant is absent, never year
  one. The guard in `internal/httpapi/north` (§3) holds it over every answer the
  package's tests produce.
- **Each listener states and asserts its own wire (M29).** TLS, where a
  listener's `tls:` block names a certificate, is TLS 1.3 with the standard
  library's key-exchange set, hybrid post-quantum first; `require_hybrid_kex`
  refuses anything else; a block that cannot be honoured refuses the start; and
  each listener's start-up line says which. Tests prove it from
  `tls.ConnectionState.CurveID`, never from the absence of an error.

### What already survives a quantum adversary

Nothing below needs changing for a post-quantum adversary, and it is written
down so that nobody re-derives it or "fixes" it. Grover's algorithm at best
halves the effective strength of a hash or a symmetric cipher, and at these
sizes that leaves a margin NIST treats as adequate; none of these is a public-key
primitive, so Shor's algorithm does not apply.

- **The audit chain's SHA-256** (§7): collision and preimage resistance remain
  far beyond reach.
- **The CA key and the retention keys at rest, AES-256-GCM** under the
  key-encryption key (§6): a 256-bit key keeps at least 128 bits against a
  quantum search.
- **Credential digests** — south-bound and API tokens stored as SHA-256 — and
  **PBKDF2-SHA256** for passwords: the token's entropy and the work factor are
  what matter, and neither moves.

What does need a post-quantum answer is **key exchange**, which is on the wire:
this server's listeners (M29) and the proxy→target leg's `algorithm_floor`
(§5.2). The SSH CA's **signatures** wait for a standard (§6), which their
minutes-long lifetime makes the right order.

---

## 9. Test topology

The prototype's full topology runs in one CI job (`e2e`) with `docker compose`
(`deploy/`, built by 0061; `deploy/README.md` is the operator's guide to it):

| Node | Container |
| --- | --- |
| Postgres | stock image, migrated and seeded by an explicit start-up step |
| Management server | `hoplock-control` exactly, started as a host starts it (`test/e2e/host`), each listener serving TLS of its own (M29) |
| Proxy | Hoplock Proxy, built at the commit `deploy/PROXY_REVISION` pins |
| Protected-zone proxy | the same, accepting no inbound connection, reached over its outbound relay registration (D11) |
| Targets | `sshd` with the provisioning account, an appliance-like account and a CA-trusting account; a second and third `sshd` on the same host offering no hybrid key exchange and only `sntrup761`, for the algorithm floor |
| Client | OpenSSH, on a network that reaches no target |

The point of this topology is the thing neither repo can test alone: a **real
proxy** driven by a **real PDP**. The Hoplock Proxy repository proves it enforces what a
mock tells it; this repo proves it decides correctly in isolation; only here do
"decides" and "enforces" meet.

The suite (`test/e2e/`, build tag `e2e`) is one ordered run of product claims —
listed, each with what it proves, in `deploy/README.md` — and it ends on four
assertions over everything before it. The host registers two fake extensions,
an action handler and an identity sync, each calling only what Control handed
its `Start`, and the suite drives them through a spool directory inside the
container (`hoplock-control e2e-fake`), never through a route; the console's
connectors federate to a test OIDC provider (`test/e2e/idp`), and one scenario
breaks a proxy's event stream alone through a gate in front of the south-bound
listener (`test/e2e/gate`). The four closing assertions are: no uid issued twice, nothing leaked and
the standing accounts byte-identical, no `logging.gap` with `gap_cause:
refused`, and `audit-verify` passing. The third is what keeps the suite honest
since Hoplock/proxy#71: a record this server refuses no longer stalls the
proxy's delivery, so without it every other assertion could pass while a field
the two components spell differently was being dropped. The proxy pin is not
`contract/UPSTREAM`, but `deploy/build.sh` refuses a proxy whose
`api/control.yaml` differs from the vendored one.

Two neighbours answer what the suite cannot. `govulncheck` gates every PR,
because whether this server's dependencies are vulnerable today is a CI answer
rather than a chore, and it can go red with no code change. The scheduled
`contract upstream` workflow asks whether the vendored contract is behind
upstream — every PR check is pin-relative by construction — and reports the
gap, never gating a PR, because a pin behind is legitimate whenever a prompt
names the re-vendor.

The topology runs with TLS on both of this server's listeners — south
requiring a hybrid post-quantum key exchange, so every request a proxy makes is
a handshake that negotiated one, and north preferring one — and the suite
asserts the posture on the wire rather than reading it from the file. It also
proves the `pq-hybrid-kex` floor against the real proxy and real sshds, on
stored records: met with `mlkem768x25519-sha256` against the default OpenSSH,
and an outage with `target.algorithm_policy_unmet` (cause `floor`) against an
sshd with no hybrid and against one whose only hybrid is `sntrup761`.

The relay registration the protected zone is reached over is learnt from the
hub's report, never seeded, and the suite proves it lost both by report and by
age (§4, "Relay registrations"). What the topology cannot prove is said in
`deploy/README.md`: which session a chain leg belongs to, and everything one
node in one region cannot show (§11).

---

## 10. Phased delivery

One prompt = one PR = one phase (see `prompts/queued/`).

| # | Phase | Delivers |
| --- | --- | --- |
| 0001 | Project scaffold & conventions | module, layout, licence + headers, Makefile, CI skeleton, config loader |
| 0002 | Contract vendoring & conformance harness | `contract/`, drift check, `cmd/pdpconform` proven against Hoplock Proxy's mock |
| 0003 | Storage layer & migrations | Postgres repositories, forward-only migrations, tenancy columns (M12), the per-target uid allocation cursor |
| 0004 | **Extension points** | public `ext/` package, registration, import-graph guard (M15) |
| 0005 | Policy model & decision engine | bundle parse/validate/compile/evaluate + decision records (M3, M4) |
| 0006 | Fleet registry, health & config distribution | enrollment, heartbeat, zone graph, pathfinding, hop direction, versioned config rollout (M6), the capability store both sources write to (M17) |
| 0007 | South-bound authentication | the south-bound listener and its credential (M22), `/v1/auth/*`, MFA orchestration, host-key reporting (no cache hint until 0009 can withdraw one), `/v1/capabilities/report`, `/v1/uids/lease` and its monotonic cursor |
| 0008 | South-bound authorize & route | `/v1/authorize`: snapshot assembly, cache hints, latency budget (M5) |
| 0009 | Revocation & event fan-out | `/v1/proxies/{proxy_id}/events`, event bus, replay, resync, kill switch (M9) |
| 0010 | Audit ingest & tamper-evident store | batch + priority ingest, the per-tenant-per-stream hash chain and its verifier, redaction, the query layer, and the record read-back path 0019 deletes (M8) |
| 0011 | Identity, users, groups, roles & RBAC | local identity, groups, the fixed role set and its one enforcement point, OIDC/SAML brokers behind one interface, the versioned claim mapping, a real out-of-band MFA provider, the per-tenant SSH CA and its rotation story, and the north-bound listener's credential model — a caller never asserts its own tenant (M7, M18, M2) |
| 0012 | Access grants | time-boxed grants as policy inputs whose expiry is the decision's own clock; create, list, inspect and revoke on the north-bound API under `grant:write`/`grant:read`; revocation that ends the sessions a grant backed with the reason shown; every act audited with its actor; `ext.GrantWorkflow` routing — requests, polling, the grant a workflow approves; Control's outbound webhook notifier (M10, M15) |
| 0013 | External access context | `ext.AccessContextProvider` — `Describe`, `Probe`, `Interpret`, three answers; scope bindings per provider per tenant and their internal API; the push receiver behind the `integration` role, with replay, skew and a clamping ceiling; the probe path inside a fixed share of the authorize budget; a policy's `scopes:` declaration (`privileged`, `unanswered`); the declarative HTTP provider as the default (M16) |
| 0014 | Tagged releases | what Enterprise pins (its E3), at every phase rather than once. M23: a release is an immutable `vMAJOR.MINOR.PATCH` tag of the one module, cut by CI from the merged PR whose `CHANGELOG.md` names a version with no tag; every phase is a release; MINOR for a phase or an incompatible change to a public package, PATCH otherwise; a bad release is retracted and never moved. `CHANGELOG.md`; `make release-check`, which diffs the derived public packages against the latest release with a pinned `apidiff` and counts an added interface method as a break, and its guard against a throwaway repository; the `release` job, the only one that writes, which tags the merge that introduced a version once every other job has passed on it, publishes a GitHub Release, and proves the version resolves through the module proxy; one version per build, Control's own even inside a host's binary; `v0.1.0`, cut by this phase's own merge (M23, M15, M14, M19). Raised by `Hoplock/enterprise#8` |
| 0015 | Public server package & host routes | `server/`, a public package beside `ext/` and the "server package" M15 names: `server.Main`, Control's whole command line, which `cmd/hoplock-control` becomes one call to, and `server.Run`, the daemon alone, with the wiring moved to `internal/daemon`; host configuration sections accepted by the strict decoder in every subcommand and handed to the host by the daemon before its registry is sealed; a host's north-bound routes mounted in the one route table as `AccessTenant`, naming a permission Control defines (`report:write` and `license:read` added), seen through `server.CallerFrom` and answering through `server.WriteError` in the M21 envelope with codes the host declares, never a `401`; everything a host can get wrong refused before a file is read or a port bound; no cross-tenant host route; import guards holding one start-up path; `v0.2.0` (M15, M2, M18, M11, M21, M23). Raised by `Hoplock/enterprise#11` |
| 0016 | Self-service grant requests | a requester's own door into a registered approval workflow — `grant:request`, the `requester` role holding exactly that and no read set (and so not `license:read`), the `AccessSelf` class whose subject the middleware resolves from the credential (`subject_required` for a machine token), and four routes under `/api/v1/tenants/{tenant}/me/grant-requests` — create (`202`/`201`/`403 grant_request_denied`/`502 grant_workflow_failed`, and `403 grant_workflow_not_registered` with nothing stored while no workflow is registered), list, read and cancel, where somebody else's request is `404`; the subject a `WHERE` predicate (`GetForSubject`, `ListForSubject`, migration `0010`); `ext.GrantRequest.BreakGlass`, copied from the stored request so a resubmission keeps it; the poller learning every tenant a proxy subscribes in, wired in `internal/daemon` around the event stream, so a decision is applied across a restart without a cross-tenant read; `v0.3.0` (M10, M15, M18, M7, M11, M2, M9, M22, M23). Raised by `Hoplock/enterprise#10`; depends only on merged phases (0011, 0012, 0013) |
| 0017 | Ending an external window | `ext.WindowAssertion.Ended`: a push that ends the window its id opened, through the open's door (credential, binding, rate) and nothing else, revoking the grant it became through 0012's revocation (`access.Service.EndExternal`, one body with `Revoke`) — its sessions ended with `ExternalEndReason`, never the vendor's text, audited as `grant.revoked` with the credential that pushed and `grant_external_ended_*`; read by id alone and never refused for its age, scope or window; answered `200` `revoked` · `already_ended` · `recorded`, or `503 grant_revocation_undelivered`, push again to re-send; an end that arrives before its open kept (`access_context_window_ends`, migration `0011`, `access_context.window_ended`), and the open refused (`400 window_closed` on `id`) — both written under the assertion's advisory lock, so an id never has a grant and a kept end; an expired window never rewritten as revoked; the declarative provider's `push.ended`; a probe that stops confirming still revokes nothing; `v0.4.0` (M16, M10, M9, M5, M15, M11, M12, M18, M23). Raised by `Hoplock/enterprise#12`; depends only on merged phases (0009, 0012, 0013) |
| 0018 | Cross-tenant access class | one north-bound route class that spans tenants, for a host's reads (M24, new): `AccessCrossTenant`, mounted under one prefix that holds it and nowhere else (a host's `/api/v1/hosts/<provider>/cross-tenant/` since M27), with the middleware resolving every tenant in the caller's scope where it holds the route's permission (`identity.Principal.TenantsWith`, one caller, held by a source test), narrowed by a `tenant` query or `X-Hoplock-Tenant` selector and never widened, a named tenant that fails refused rather than dropped (`403 tenant_out_of_scope` / `403 forbidden`, no new code), and the set handed to the handler as `server.Caller.Tenants` and logged as `tenants`; `server.Access` (`AccessTenant`, the zero value, and `AccessCrossTenant`) and `server.Route.Access`; reads only — a permission the auditor role holds; Control registers none of its own; a session covers the one tenant it signed in through, so today a token minted on the box is the instance operator; the isolation test class extended to it; `v0.5.0` (M24, M18, M15, M2, M11, M8, M23). Raised by `Hoplock/enterprise#19`; depends only on merged phases (0011, 0015) |
| 0019 | North-bound API, inventory & policy lifecycle | authoring, versioning, validation, **simulation**, **explain**, targets/identities CRUD, GitOps (M2, M4), machine-readable error codes (M21); fleet configuration made deliverable — the contract re-vendored at `4.7.0`, `fleet.ConfigPublisher` wired to `config_changed`, the config fetch and report served, publish limited to proxy D18's fleet-owned keys; the records proxy phase 0043 emits (`Hoplock/proxy#66`) ingested and answered for — `session_id: ""` accepted on every kind (`Hoplock/proxy#71`), the drift feed indexed, `credential_method`/`credential_rung` (counting from 1) the only names, the weakening and degradation queries, and the `target.algorithm_policy_unmet` authoring warning; brokered certificates reach a proxy (`Hoplock/proxy#68`) — `policy_version` `5` with `brokered-certificate` never sent below it, a policy-only ladder entry with the tripwire changed to pin it, `POST /v1/credentials/certificate` served over the CA once per session and never from memory, and `credential_certificate_serial` joined to the certificate's row; the algorithm floor and bans reach a proxy (`Hoplock/proxy#69`) — `policy_version` `6` with neither sent below it and no floor level sent that the proxy did not declare, both authorable with the proxy's own refusals matched and no more, an emptied axis judged per proxy from what each build declares its profiles offer (`Hoplock/proxy#72`, which met the cross-repo dependency `Hoplock/control#41` raised) and shown to the author as a finding, the key-exchange observation merged beside the rungs rather than over them, the negotiated-algorithm records ingested under the proxy's names, an impact preview served from the stored observations, and every step of the emergency runbook callable; what a proxy could not deliver made findable (`Hoplock/proxy#71`) — `logging.gap` stored and indexed by session, cause and span, and a `400` answered only for a record this server will never store |
| 0020 | Audit of 0019, part 1: south-bound & decision path | every claim 0019 made about the contract, the vocabulary tiers, brokered-certificate issuance, the algorithm floor and bans on the decision path, the capability report, log ingest's `400` classes and the conformance suite, checked against the code with a verdict and evidence each, and every defect fixed under a test that failed first (M1, M5, M11, M17, M22) |
| 0021 | Audit of 0019, part 2: audit store & fleet configuration | the same for migration `0012`, the derived columns and readers, retention and the resumed verifier, fleet configuration delivery (D18), the store's changes, the deleted debug paths, `seed`, configuration and the daemon's wiring (M8, M6, M12, M2) |
| 0022 | Audit of 0019, part 3: the policy lifecycle | the same for the publish-time report and its severity model, finding ids, upload, activation and rollback, validators and `ext.FindingWarning`'s new meaning, diff, replay's purity, dry-run, explain and `policyctl` (M3, M4, M17, M21, M15) |
| 0023 | Audit of 0019, part 4: north-bound surface & the record | the same for the route table, RBAC, error codes, the operator audit of every write, each handler and a security review; then the record as a whole — the register, §3, §5.6, §10, `CHANGELOG.md` `v0.6.0` and what control#69 told `hoplock/enterprise` — reconciled after parts 1–3 (M2, M11, M18, M21, M24) |
| 0024 | Signed retention markers | retention a writer of the database alone cannot forge, chosen over a control-chain cross-check, an in-stream checkpoint, keyed links and an external anchor: `audit_retention` and a per-tenant capture watermark signed over versioned, length-prefixed bytes by a per-tenant Ed25519 key behind `ext.KeyStore`, checked against the key store's signer and never a stored public half, a seal that does not hold a `retention-marker` break, retention refused without a key store or over a start that does not verify, and `hoplock-control audit-retention` to show and rotate the key; what `v0.6.0`–`v0.10.0` wrote unsigned stays a break, with no installed base to migrate (M8, M7, M15, M23) |
| 0025 | An archive fed before retention deletes | `internal/archive`, the feed to a registered `ext.ArchiveStore`: every committed record, one stream's records per batch in ascending sequence, at least once, from a durable position per tenant, consumer and stream (migration `0014`, `audit_feed_positions`), each capture after its record (`audit_captures.archived_at`), one node per stream by a lease in the position row, off ingest and the decision path (M5), correct on several nodes without the event plane, bounded by `audit.archive.*`; `ext.AuditRecord` gains `Stream`, `PrevHash` and the hashed `Body`, and `ext.ChainLink` (with `ext.ChainVersion`) is the one link implementation `audit.Link` calls; `ext.Capture` and `ArchiveStore.ArchiveCaptures`, `v0.12.0`'s `### Breaking`; a prefix pass never deletes, and a capture pass never empties, what the archive has not confirmed — by sequence `409 retention_not_archived`, by instant held back, a capture pass run to the earliest unconfirmed capture and signed there, every answer saying `held_by_archive`; the archive's lag on `GET …/extensions` for the caller's tenant; with no archive registered, nothing changes (M8, M15, M5, M18, M11, M23). Raised by `Hoplock/enterprise#26`; depends only on merged phases (0010, 0019, 0024) |
| 0026 | Audit sink delivery | Control delivers to every registered `ext.AuditSink` (`internal/export`): every committed record of every tenant, per tenant and stream in ascending sequence, at least once, through 0025's feed generalised in `internal/archive` so the archive and each sink are consumers of one implementation, from a durable position per sink, tenant and stream (`audit_feed_positions`, key `sink:<provider>`, migration `0015`), the sink named by its `Registration.Provider` and begun at each stream's chain start; off ingest and the decision path (M5), one sink, tenant or stream that fails stalling no other, never two batches of one stream in flight to one sink and up to `audit.sinks.max_in_flight` of different streams, a call past its deadline holding its place until it returns — the archive's feed too, its four workers become `audit.archive.max_in_flight` and `ext.ArchiveStore` states its concurrency — and correct on several nodes without the event plane; retention never waits on a sink, and a sink a pass overtakes is moved past the marker once, the run counted in its row (`skipped_records`, `skipped_behind`) and logged once at `WARN`, explained by `operator.audit.retained`; delivery writes no audit record; each sink's lag (`streams_behind`, `oldest_unconfirmed_at`, `failing`, `skipped_by_retention`) on its registration in `GET …/extensions` for the caller's tenant, and the archive's lag gains `failing`; bounded by `audit.sinks.*`; no `ext` signature changes, `AuditSink`'s doc comment saying what is now true, its concurrency contract included; with no sink registered, nothing changes; `v0.13.0` (M8, M15, M5, M12, M18, M23). Raised by `Hoplock/enterprise#26`; depends on 0025 and on merged phases (0010, 0019) |
| 0027 | Shared event plane | the event stream correct on several nodes (M25, new, amending M9): the log, its one order per tenant from a deployment-wide sequence and its floor in the store (`event_log`, `event_streams`, migration `0016`), so a revocation and a `config_changed` reach a proxy whichever node holds its stream and a reconnect to any node, or across a restart, replays rather than resyncs; ids `evt-<epoch>-<position>`; fan-out by a wake-up on `ext.ClusterCoordinator`'s bus and a read of the log every `events.sync_interval`; the subscription set every node holds (`event_subscriptions`) copied into each node's memory for the cache-hint gate, at most two sync intervals late, and read per proxy; the delivery semantics the seam must provide stated on it, and Control's single-node coordinator closing a subscriber it drops; the announcer settled by the log; `v0.14.0` (M9, M5, M15, M18, M11, M23) |
| 0028 | Bounded lists: audit and plan | every list this server answers, found by enumerating the router and the store's readers rather than from memory — the eight 0023 found answering a whole tenant (`targets`, `subjects`, `role-bindings`, `policy/bundles`, `proxies`, `fleet/config/rollouts`, `fleet/algorithms`, `fleet/target-observations`), the audit reads and per-session reads capped silently, and earlier phases' lists — each classified with its reader, its bound and its verdict; one bounded-list shape (a limit, a keyset cursor, an answer that says where it stopped) recorded as a decision; and the implementing prompts queued right after it in chunks each sized to keep its session under 60% context, the first building the mechanism and an enumerating test whose pending list each later chunk empties. It changes no behaviour, and decides the shape as M26 (M26, M19, M21, M5, M18, M15, M23) |
| 0029 | Bounded lists 1: the mechanism, targets and subjects | the one paging path every north-bound list takes (M26): `store.Page`/`store.Paged` and the reader helper that reads `limit+1` rows after a keyset position, the handler helpers that read `limit` and `after` and write `truncated` and `next`, the cursor codec binding list, filters and order and never the tenant, `exceeds_maximum` above 10 000; `TestEveryListIsBoundedOrSaysWhyNot` walking every `GET` route, with its exemptions and the pending list later chunks empty; proven on `GET …/targets` and `GET …/subjects` (M26, M18, M11, M21, M5, M23) |
| 0030 | Bounded lists 2: the shape for a host's lists | `server.ReadList` and `server.List.Write`, forwarding to 0029's helpers, so a host's list reads `limit` and `after` and answers `truncated` and `next` as Control's do, its cursor's list named for its provider; `server.Route`'s doc comment says the shape is expected; additive, held by `make release-check`, and a downstream sync for `hoplock/enterprise` (M26, M15, M18, M23) |
| 0031 | Bounded lists 3: proxies and configuration rollouts | `GET …/proxies` paged by proxy id, its relay registrations and configuration state read for the page's proxies only; `GET …/fleet/config/rollouts` paged by proxy id, `?drifted=true` a predicate in the store rather than a filter after it (M26, M6, M5, M11) |
| 0032 | Bounded lists 4: algorithm declarations and target observations | `GET …/fleet/algorithms` paged by proxy id; `GET …/fleet/target-observations` split into `…/rungs` (hostname, port, platform) and `…/key-exchanges` (hostname, port), each a paged list, the combined route withdrawn (M26, M17) |
| 0033 | Bounded lists 5: grants and grant requests | `GET …/grants` and `GET …/me/grant-requests` paged newest first, the cursor never carrying the self route's subject, their silent clamp at 1 000 gone; a grant's view says `decisions_truncated`; a migration giving both orders an index with a tiebreak (M26, M10, M18) |
| 0034 | Bounded lists 6: role bindings and outstanding certificates | `GET …/role-bindings` paged by role, holder kind and holder id, and `GET …/ca/certificates` paged newest first, each over an index a migration adds; `hoplock-control ca certificates` reads every page (M26, M7, M18) |
| 0035 | Bounded lists 7: policy versions, a session's decisions and a finding's targets | `GET …/policy/bundles` paged newest first without reading a version's source; `GET …/sessions/{session}/decisions` says `truncated`; a publish-time finding names at most 100 targets or proxies with their count and `<name>_truncated`, and a build's shortfall is one finding per rule naming each build; `policyctl versions` follows `next`, `policyctl explain -session` reports a cut answer (M26, M4, M21) |
| 0036 | Bounded lists 8: the audit query | `GET …/audit/records`, `…/drift`, `…/algorithm-policy-unmet`, `…/gaps` and `…/certificates/{serial}/records` paged by recorded-at, stream and chain sequence in the query's direction, a limit above the maximum refused rather than clamped; `audit_records_order_idx` replacing the index on recorded-at alone (M26, M8, M21) |
| 0037 | Bounded lists 9: the audit joins, negotiated sessions and per-session reads | `GET …/audit/blocked-commands` paged on the audit key; `GET …/audit/negotiated` gains `next`, paged by each session's latest matching record; `…/sessions/{session}/certificates` and `…/algorithms` say `truncated`; the enumerating test's pending list deleted, leaving every `GET` route paged, signal-only or exempt with its reason (M26, M8) |
| 0038 | Host routes and the console in namespaces of their own | every way a host route can overlap a path Control serves, verified against the real route table and at the request level, with each guard proven by a mutation; then four namespaces on the north-bound listener, each under a prefix of its own — Control's API, a host's API of both classes, Control's console and a host's console screens — with no path in two, held pairwise by tests in both directions, both consoles reserved before either is built, no catch-all outside its own prefix, and start-up's refusal kept as defence in depth; a decision (M27), a `### Breaking` release (`v0.25.0`), and the sync `hoplock/enterprise` is owed (M15, M24, M18, M19, M20, M21, M23). Queued at the user's direction |
| 0039 | Inbound actions: the executor, a subject lock & a target quarantine | **M28.** Control's `ext.ActionExecutor` (`internal/action`), executing every `ActionKind` through the service an operator's route calls: `kill_session` by exactly one of a session or a subject through the event stream (M9), `revoke_grant` through 0012's revocation (M10, split into `RevokeWithin` and `Finish` so the ledger row commits with it), and `lock_subject`, `unlock_subject` and `quarantine_target` through a subject lock and a target quarantine (`internal/standing`; migration `0020`: `subject_locks`, `target_quarantines`, `action_executions`). A lock and a quarantine are standing denials applied above the engine — `subject_locked` and `target_quarantined`, a deny and never an outage — read in the statement that reads the subject and the target (no round trip added, counted by a test), holding for an id with no row, surviving an upsert, a delete and a re-create, recorded whole in `inputs.standing`, explained, and reproduced by replay. An operator places and lifts each on `POST …/subjects/{subject}/lock` / `unlock` and `POST …/targets/{target}/quarantine` / `release` under `session:revoke`; `GET` shows them, and `DELETE` of a quarantined target is `409 target_quarantined`. The executor is idempotent per tenant on `ActionID` (a different action under one id is `KindConflict`; a repeat returns the first result and sends again what it owed the stream), refuses to lock a break-glass subject (`KindDenied`, `break_glass_subject`), shows the holder `ReasonText` once validated or Control's own text, and records every execution with the handler as actor (`action-handler:<provider>`): the act's record, `action.unchanged`, or `action.refused`. The registered `ext.ActionHandler` is started after the registry is sealed and before the listeners open, stopped before they drain, and a `Start` that fails, panics or never returns is logged and shown on `GET …/extensions` (`started`, `start_error`) and never stops Control. No `ext` signature changes; `v0.26.0` (M15, M11, M12, M18, M23). Raised by `Hoplock/enterprise#26`; on one node it depends only on merged phases (0009, 0012, 0019) |
| 0040 | Identity sync: Control's sync sink & de-provisioning | **M28 extended.** Control's `ext.SyncSink` (`internal/provision`) over its identity store, handed to the registered `ext.IdentitySync`, which is started once after the registry is sealed and before the listeners open and stopped before they drain, a `Start` that fails, panics or never returns logged and shown on `GET …/extensions` (`started`, `start_error`) and never stopping Control. A provisioned subject is joined on `ExternalID` by a link row and never on the username (migration `0021`: `directory_links`, `directory_groups`, `idp_connectors.directory_claim`), its id allocated by Control (`dir-…`), its one login name the directory's username and unique in the tenant (`KindConflict`, never adopted); every method idempotent on `ExternalID` and ordered by `UpdatedAt`, with a deactivation or a group tombstone kept for an id not yet seen (0017's precedent) and Control's clock ordering a re-activation; what the directory holds reaching policy only through the tenant's claim mapping (`Mapping.ApplyDirectory`, M7), a renamed or deleted group re-deriving its members in the same transaction; the directory the only writer of what it provisions (`409 subject_directory_managed`); a connector's `directory_claim`, through which a login reaches the provisioned subject or is refused (`federation.not_provisioned`); a deactivation a standing denial of its own beside 0039's lock (`subject_deactivated`), read as a third join in the subject's statement (no round trip added, counted by a test), lifted only by the directory, refusing every login (`federation.subject_deactivated`) and every north-bound credential, and revoking credentials, certificates, grants, pending requests and live sessions through the services an operator's levers call, with a retry that finishes it; every applied call recorded on the control stream (`identity_sync.*`) with the sync as actor. No `ext` signature changes; `v0.27.0` (M7, M15, M9, M10, M5, M11, M12, M18, M23). Raised by `Hoplock/enterprise#26`; depends on 0039 and 0027, and on merged phases (0011, 0012, 0016, 0019) |
| 0041 | Confined inbound actions | **M28 extended.** `ext.Action` gains `Within *ext.ActionScope` (`SubjectIDs`, `TargetIDs` — the one field Control added to the ask — and `TargetLabels`; at most 1 000, 1 000 and 64, a non-nil empty scope `KindInvalid` on `within`) and `IfPlacedBy`. Control resolves what each kind reaches from its own data inside the action's transaction, after the ledger's lock and before the ledger answers (so a repeat is checked too): a session's subjects and targets from its decision records (`Decisions().SessionReach`), a kill by subject, a lock and an unlock reaching every target, a quarantine every subject, and a grant its subject and what its selector can reach — inside a target scope only when it lists hostnames each naming a held target the scope admits, matched case-insensitively, or its own labels require the scope's; the rows read are held until the act (`Targets().ForShare`, `ForShareByHostnames`, `Grants().GetForUpdate`). An action reaching outside is `KindDenied`, `out_of_scope`, recorded as `action.refused` with `scope_field` and `outside`, its error naming only the field; a selector Control holds nothing for is `out_of_scope` unless the scope names it by id alone. `unlock_subject` with `IfPlacedBy` lifts only a lock that action of this handler's principal placed, in one `DELETE` (`SubjectLocks().LiftIfPlacedBy`), and otherwise leaves it standing (`not_this_lock`, `action.unchanged`); the condition is part of the action's identity (migration `0022`: `action_executions.if_placed_by`; a changed one is `KindConflict`), the scope is not. No method added; `v0.28.0` (M28, M15, M23, M10, M11, M18). Raised by `Hoplock/enterprise#50`; depends on 0039 |
| 0042 | Directory source on the sync sink | **M7 and M28 revised in place, no decision added.** `ext.SyncedSubject` and `ext.SyncedGroup` gain a required `Source` (`^[a-z0-9][a-z0-9-]{0,62}$`, else `KindInvalid` on `source`, recorded) and `ext.DirectoryRef` (`Tenant`, `Source`, `ExternalID`) is what `SyncSink.DeactivateSubject(ctx, ref, reasonCode)` and `DeleteGroup(ctx, ref)` take; everything 0040 keyed on an `ExternalID` — link and group rows, the ordering, the kept deactivation, the tombstone, the owed delivery, the per-identity advisory lock, a group's members — keyed on `(tenant, source, ExternalID)` (migration `0023`: both primary keys, the members read still on 0021's GIN index), a subject's groups resolving within its own source, a login name still unique across sources (`KindConflict`), and `directory_links`' unique `(tenant, subject_id)` key kept, so the decision path reads the link's `source` in the join it already made and sends no more statements (M28, M5); a tied connector's `idp_connectors.directory_source` beside its claim (`identity connector-put --directory-source`), both or neither (a check constraint), refused for a source nothing in the tenant has written with the error naming up to twenty it has (`DirectoryLinks().HasSource`, `Sources`), a login looking the link up by `(tenant, directory_source, claim value)`, and both shown on the sign-in methods; `directory.source` on the subject read, `source` on the deactivation's standing entry (M4) and on every `identity_sync.*` record (`AttrSyncSource`); every existing row keyed under the source `default`. `v0.29.0`, a `### Breaking` MINOR (M7, M15, M23, M12, M18). Raised by `Hoplock/enterprise#51`, item 1; depends on 0040 |
| 0043 | Directory-scoped group entries | a `groups.map` entry in the claim mapping lists the `directories` it applies to (each a directory source, 0042) and matches a directory group of its name from a listed source instead of the unscoped entry, never a login's group claim; `groups.require_directories` makes every directory group match only an entry listing its own source, so unscoped entries serve logins only; no wildcard, three rejection codes (`mapping.directory_name`, `mapping.directories_empty`, `mapping.directory_duplicate`), a scoped entry counted once per directory it lists against the mapping's bound, and `schema_version` still `1`; every mapping write, scoped or not, reaching every directory subject by itself through `provision.Recalculator` — stale subjects (a row naming another version) recalculated after the write commits in batches of 200 under the sink's lock order and through its `derive`, at once on the node that took an API write and by a once-a-minute sweep of the tenants each node has seen (the store cannot list tenants, M18), with no sync needed, their cached decisions dropped as a group change drops them, and `operator.claim_mapping.applied` recording each run as the version's author; `directories`, `require_directories` and `stale_directory_subjects` on the claim-mapping read and in `identity mapping-put`/`mapping-show`, and `directory_source` on a decision record's subject and in `explain`, read from the link row the subject's statement already joins (M4, M5). No `ext` change and no migration: both stale reads are served by existing indexes. A MINOR, `v0.30.0` (M7, M4, M5, M9, M21, M23). Raised by `Hoplock/enterprise#51`, item 2; depends on 0042 |
| 0044 | Registered reports served | **Built, `v0.31.0`.** Every registered `ext.ReportProvider` served on Control's north-bound API for the tenant the middleware resolved, under `audit:read` (§7 "Reports"), by `internal/report`: `GET …/reports` lists each provider's `Reports(ctx, tenant)`, asked concurrently under the request's bound, a provider that failed or offered a descriptor Control cannot serve listed with its error rather than dropped (exempt from M26: sized by registrations); `POST …/reports/generate` takes `{provider, report, from, to, parameters, format}` in the body (a provider name is a module path, which a path segment cannot carry), asks `Reports` again and checks the request against the descriptor listed for that tenant before `Generate` is called, and streams the body in the format's own media type with `nosniff`, `attachment` and `no-store`, never the provider's; the route's own bound (`north.report_timeout`, 10 m, `Route.Timeout` chosen in `withLimits`) and a per-node ceiling (`north.max_concurrent_reports`, 2; past it `503 report_generation_busy` with `Retry-After`) beside the decision path (M5), a provider ignoring its context abandoned at the bound and keeping its place until it returns; a body that fails after its first byte aborts the response (`http.ErrAbortHandler`, let through by `withRecovery`, logged by the access log) rather than ending short; `server.CallerFrom` answering inside both calls, for attribution and never for authorisation, and nothing recorded of a generation; `ErrNotFound` `404`, `ErrInvalid` `400`, `ErrUnavailable` `503 report_provider_unavailable`, every other failure `502 report_provider_failed`, never a `401` or a `403` of a provider's. No `ext` or `server` signature changed (M11, M15, M18, M21, M2, M5, M23). Raised by `Hoplock/enterprise#26` |
| 0045 | North-bound answer names | **Built, `v0.32.0`.** Every north-bound answer rendered through a view whose every member is named in snake_case: the showcase join's items (`record` an audit record's item), a session's loss rows, the fleet view's proxies (a zero instant absent) and its `liveness` in seconds, and a refused claim mapping's `rejections`, which rendered store, fleet and identity structs under Go field names; a probe over every answer the package's tests produce, so a type rendered without its names fails the build — before 0046 makes the names a compatibility promise (M19, M26, M17, M23) |
| 0046 | Instance identity & supervisory registration | **Built, `v0.33.0`.** A deployment's one identity in the store, never a node's, with its version set (software, contract, north-bound API) and tenant set; health at the deployment, each node and each tenant's fleet, every value timestamped, absent never healthy, a rolling upgrade `in_progress` rather than a fault, computed through a pool of its own at a bounded rate; the north-bound API version (`Hoplock-Api-Version`, version `1`) negotiated on `policy_version`'s principle, a member added later left out for an older client only while it holds its absent value and a `5xx` otherwise; an opt-in outbound registration, a cluster singleton through `ext.ClusterCoordinator`, carrying identity, health and a coarse event feed out in 0009's stream shape with replay from a store-held log, and nothing that acts in; supervisor tokens attributed in the local audit trail, listed and revocable per tenant; local revocation without a restart (M19, M18, M2, M11, M15, M23, M25, M26, M12) |
| 0047 | A revoked registration says so | **Built, `v0.34.0`.** The supervisory registration's last line names a local revocation: when a node's heartbeat check sees `supervision revoke`'s instant it writes `revoked` (the heartbeat's id form, `at` the instant the `deployment` row holds, the first if revoked again, no `by`), ends the request body cleanly and waits for the supervisor to end its response, all within one heartbeat of the check, after which the connection is cut; never for a shutdown, a dropped connection, a failed write, a lost singleton or a silent supervisor, and nothing while not connected. `supervision_revoked` logs `revoked_at` and `told_supervisor`, true only when the supervisor ended its response after the line. `hello` says registration protocol `2`; its rule — a supervisor skips a line kind or member it does not recognise, `hello` names what can arrive, a new kind or member moves it, nothing negotiates it, a changed meaning is not covered — and its history are in `docs/API-VERSIONING.md` beside the north-bound API's, whose version does not move (M19, M2, M11, M15, M23). Raised by `Hoplock/enterprise#64`, item 1; depends on 0046 |
| 0048 | The supervising operator named in the instance's trail | **Built, `v0.35.0`.** A supervisor's north-bound call may name the operator it acts for in `Hoplock-Acting-Operator`: the name's UTF-8, percent-encoded outside printable ASCII and at `%`, decoded to 1–128 `unicode.IsPrint` characters with no leading or trailing space; checked once in the middleware after authentication, so a bad credential is `401` first and a refusal changes and records nothing; `400 invalid_request` on the header with `not_supervisor` from any caller that is not a `sup-` principal (a token, a session, an anonymous route), `too_long` (`limit` `128`), and `invalid` for anything else, a value sent twice included. Recorded as `acting_operator` beside `principal_id` on every record the call writes — `OperatorEvent`, `GrantEvent`, `ContextEvent`, and the `logout` of a supervisor ending its own token — inside the hashed body, carried from the one read in `actorFrom` on `access.Actor`, `audit.OperatorActor` and `standing.Actor`; never on a row, a filter, a subject or any input to RBAC, tenancy or a decision, so it changes no answer; logged on `northbound_request` and `northbound_refused`; `north.HostCaller` and `server.Caller` carry `ActingOperator` for a host's routes and a report provider's calls. North-bound version `2` for the header, `north_api_min` `1`; `docs/API-VERSIONING.md` states the header, that a new request header moves the version, and that a record's `attributes` is an open map whose keys are not members; every answer is held, in the package's tests, to project to each served version exactly as encoding/json writes it (M19, M2, M8, M18, M15, M23). Raised by `Hoplock/enterprise#64`, item 2; depends on 0046 |
| 0049 | Management console 1: the shell, the build and the design machinery | the console's foundation, served from the binary inside the console namespace 0038 reserves and nowhere else, with a host's screens under the host's (M27): the toolchain inside `ui/DESIGN.md` §11, embedded assets so `make build` needs no Node, the mount through `north.Options.Consoles` with 0038's namespace tests run against the real console, OIDC sign-in on the API's own session, `tokens.css` with both themes and both densities, the ICU catalogue machinery with `en.json` the only catalogue and the `en-XA`/`en-XB` pseudolocale builds, the deployment and tenant chrome (M18, M19), and the static checks — token lint, contrast, string lint, catalogue keys, bundle budget (M20, M21, M2, M23) |
| 0050 | Management console 2: the component set, the browser checks and Fleet | **Built, `v0.37.0`.** The component set in `ui/src/components/` — DESIGN.md §7's primitives and composites with every state, the one status component whose vocabulary (`STATUS`) encodes M11, M17 and M19, the four-state `ScreenFrame`, a `DataTable` showing one page of a bounded list and a cursor `Pagination` (M26), the one typed-name `ConfirmDialog`, and errors rendered from code and parameters with a fallback naming the code and the correlation id — shown in a test-only gallery (`ui/gallery/`, never in the product build). The browser checks run in CI as `console-e2e`, one job per rule, over the screen registry `ui/e2e/screens.ts` against a real server on a seeded database (`ui/e2e/fixture/`): axe, the committed screenshot baseline (`ui/e2e/baseline/`), every external origin blocked, reduced motion, `en-XA` (unaccented text, clipping at +40%) and `en-XB` (no physical property, every block mirrored). RBAC asserted at the API for each registered screen and role, and the route test holding `ui/src/api/routes.ts` against the server's table and every role (`ui/test/north-routes.json`, kept current by `TestTheConsolesRouteTableIsTheServers`). Fleet at `/console/fleet`: proxies by page, health, heartbeat, contract version, relay registrations, each configuration state as reported (never-reported its own state), one unreachable proxy partial, a hand-written SVG health chart, and withdrawing a proxy behind `fleet:write` (M20, M21, M26, M11, M17, M19, M23) |
| 0051 | Management console 3: Explain and the audit view | **Built, `v0.38.0`.** Explain at `/console/explain`: a pasted session id (`…/sessions/{session}/decisions`) or decision id (`d_…`, `…/decisions/{decision}`) is a deep link — `/console/explain/sessions/<id>`, `/console/explain/decisions/<id>`, `?decision=` for the hop a session opens on — and the whole story out: the session's outcome, a timeline of its decisions hop by hop, and for each the outcome and why (a rule, the default deny, a standing denial, or an unserved allow, which is an outage and never drawn as a deny), identity, matched rule and terms, the claim mapping version beside the active one, the grant, the obligations, the route, the hop path as a tree, and the stored record; a 404 is the empty state and `decision_unexplainable` an outage. Audit at `/console/audit/records` (by subject, target, session, decision, acting principal, kind, severity and an absolute or relative time range, newest or oldest first, every filter in the URL), a record drawer at `?record=`, the blocked-command view at `/console/audit/blocked-commands?label=`, and session replay at `/console/audit/sessions/<id>/replay` stepping through a session's records with each capture read as a terminal; every list one page of a bounded list (M26), with the page's counts by kind as hand-written SVG, the second of DESIGN.md §11's two charts. The supervised badge opens the audit view at `?principal=<sup-…>`, and `acting_operator` is shown beside its `sup-` principal as the supervisor's word, linked to nothing. The timeline and the time range picker joined the component set. To serve it, north-bound version `3`: `GET …/audit/records/{record}/capture` and the `principal` filter on `…/audit/records`, through `audit_records_principal_idx` (migration `0025`) (M4, M8, M19, M26, M11, M20, M21, M23) |
| 0052 | Management console 4: the console's look, chosen with the operator | **Built, `v0.39.0`.** Three directions shown as the same five screenshots of screens already built, each a complete token file passing the contrast test, then an interview with the operator over three rounds until they approved one: **Carbon**, dark first — near-black blue-black grounds with panels lifted one step, hairline borders, the console's 4/6/10 px corners, type a step denser (body 13px, cells 12px, labels 11px semibold), and an electric cyan accent, with the five status hues retuned within their meanings. Applied through `tokens.css` and `ui/DESIGN.md` §1, §3, §5 and §8 alone, and dark the default theme; the baseline rewritten. The operator's ask to replace the health bar's patterns is phase 0059 (M20, M21, M11, M17, M19, M23) |
| 0053 | Management console 5: Policy | **Built, `v0.40.0`.** Policy at `/console/policy`: the stored versions a page at a time, newest first (M26), with the active one named above them. A version at `/console/policy/versions/<n>` shows its source with each publish-time finding beneath its line; its changes against the active version, or `?against=` another, by rule and then line by line in the diff view the component set gained; its publish-time report by severity then id, each list a finding names cut at 100 beside its whole number; and a replay of recorded traffic over a window held in the URL. A candidate at `/console/policy/candidate[?from=<n>]` is validated — each compiler rejection rendered from its code and parameters beneath the line it names, never from the English — compared, simulated and uploaded. Activating and rolling back are one dialog: confirmed by typing the version's name, listing each warning to accept by its id, and reporting a refusal where the author is. It is offered only to a holder of `policy:publish` and refused by the API to anyone else. The console's sentences for every compiler and publish-time code are held to the server's codes by `ui/test/policy-codes.json`, which a Go test keeps current. What arrived as English only was answered by phase 0065 (M3, M4, M11, M21, M26, M23) |
| 0054 | Management console 6: Inventory | **Built, `v0.41.0`.** Inventory under `/console/inventory/`: targets and their labels (`?label=`), identities (`?group=`), groups, the fixed roles and grants (`?subject=`, `?state=`), each a list one page of a bounded list (M26) and a detail — a target with its newest audit records, an identity with the roles it holds directly and its grants, a group with its members and roles, a role with its holders, a grant with the decisions it supplied — each linking to the others and to the audit view by subject or target. Writing and removing a target (`target:write`), writing and removing an identity and binding and withdrawing a role (`identity:write`), and creating and revoking a grant (`grant:write`) are offered only to a role the API lets make them, and every one is in the RBAC harness, refused by the API to the rest; removing, withdrawing and revoking confirm by typing the object's id, and a refused write reports at the field the API names. A create the approval workflow decides says so. To serve it, north-bound version `4`: `GET …/groups` and `…/groups/{group}`, `?group=` on `…/subjects` through `subjects_groups_idx` (migration `0026`), and `?role=`, `?subject=`, `?group=` on `…/role-bindings` — the user's choice over reading one page as the tenant. The view links and a title-sized identifier joined the component set, and `Scheduled` the status vocabulary (M2, M7, M10, M26, M11, M20, M21, M23) |
| 0055 | Management console 7: locks, quarantines and the directory's subjects | **Built, `v0.42.0`.** A lock, a quarantine and the directory's deactivation read as deny-class states — `Locked`, `Quarantined`, `Deactivated` in the status vocabulary — wherever their subject or target is shown, in the list and the detail, with their facts (when, by whom, the reason code, the holder's text, the external reference, the inbound action), never as an outage (M11); a subject both locked and deactivated shows both, the lock first. Lock, unlock, quarantine and release are offered to a holder of `session:revoke` and to nobody else, each confirmed by typing the id; locking shows the holder's text before it is sent, a quarantine says it ends no session and points to a revocation, and `standing_denial_undelivered` reads as in force with a retry. A directory-managed subject shows its sync's provider, `directory.source` and the directory's id, and is offered no edit and no removal (`subject_directory_managed` reads "managed by your directory"); no control claims to lift a deactivation. The claim mapping has a screen at `/console/inventory/claim-mapping`: its facts, each group entry with the directories it is scoped to, the stale count while it is not zero, the sign-in connectors' `directory_claim` beside `directory_source`, and an editor whose refusals render every `mapping.*` code at its field; the sign-in page shows a tied connector's claim and directory, and Explain the directory a provisioned subject's groups came from. To serve it, north-bound version `5`: `group_map` on the claim mapping's read, the first `since` member, and `?record=missing` on `…/subjects`, the ids a standing denial holds with no row — the user's choice over parsing the document in the browser and over a list that changes membership. The browser checks run against a fixture host — Control plus one `ext.IdentitySync` — so the directory's subjects are real (M28, M7, M2, M11, M20, M21, M23, M26) |
| 0056 | Management console 8: Extensions and Reports | **Built, `v0.43.0`.** Extensions at `/console/extensions` (`extension:read`): every `ext` point, a host's registrations listed first under "In play", Control's own default where it has one; an action handler or identity sync that started reads `Running`, one whose `Start` failed `Not started` with the error's kind and never an outage (M11); an empty point `Not registered`, saying in the console's catalogue what Control does instead, and never broken (M15). Each sink's lag on its own registration — `Caught up`, `Behind`, or `Failing` (degraded, never an outage), streams behind, the oldest unconfirmed record, and the records a retention pass removed before it confirmed them with a link to the `operator.audit.retained` records that explain the gap (M8) — through `FeedLag`, the component the archive's lag shares (0057). Reports at `/console/reports[?provider=&report=]` (`audit:read`): every registered pack and its reports, a pack listed with an error `Unavailable` and never "no reports"; a form built from the descriptor — the period, each parameter (a closed set a choice, the required ones marked), its formats — posting `provider` and `report` exactly as listed and saving the file under the server's name; a body that breaks `Failed`, nothing saved; no pack registered is the audit view's answer, not broken. A report is named through its host's catalogue at `<host>:reports.<provider>.<report>` (M27), and by its code where none names it (M21); 0069 hands that catalogue to the shell. The browser checks run against the fixture host's action handler, two sinks and two packs. No API change (M15, M8, M11, M21, M27, M20, M23) |
| 0057 | Management console 9: stream gaps, the archive's lag and retention, in the audit view | **Built, `v0.44.0`.** A session's replay places each `logging.gap` at the start of its span — never at the report's timestamp — as a step of its own: `Evicted` (never received, outage-class, M11) or `Refused at ingest` (received and refused here, with this server's answer and the refused ids; the warn row, decided in DESIGN.md §6, neither a deny nor an outage); critical marked; the terminal shows the hole and never joins across it; the session partial, its loss per cause the sum of its reports (`…/audit/sessions/{session}/loss`), an unread loss named too. `/console/audit/gaps[?proxy=&cause=&scope=sessionless]` places each proxy's stream by span, session-less gaps included (`Hoplock/proxy#71`). `/console/audit/retention`: the archive's lag through `FeedLag` with an archive registered and nothing without; a pass by sequence or instant (`audit:retain`, typed-name confirm), `retention_not_archived` shown as a refusal that deleted nothing offering the pass by instant, a held-back pass said so, and the passes in the trail with `operator.held_by_archive`. The records view filters by `event`. The browser checks run against the fixture host's archive, held behind, and key store. No API change (M8, M11, M20, M21, M23) |
| 0058 | Management console 10: algorithm posture and the emergency runbook | **Built, `v0.45.0`.** Fleet's algorithms view at `/console/fleet/algorithms` (`fleet:read`): each `algorithm_floor` level with the key exchanges it accepts in each build and the proxies that cannot enforce it yet, what each profile a build accepts offers per axis, and the proxies that declared nothing — a build being the proxies that declared the same thing, builds that disagree `In progress` (M19), a proxy or build that said nothing there `Not reported` (M17), both lists read to their last page (M26) (`Hoplock/proxy#69`, `#72`). The floor's impact preview and a ban's per-build warning set out inside the publish-time report's finding cards — the targets a raise breaks with what each met, negotiated and offered and when, a stale or absent observation `Not reported`, the proxies that cannot enforce the level, `pq-hybrid-kex` explained and never sntrup761; the proxies a ban leaves an axis empty on with what each build offers there, `In progress` when the declaring builds disagree, a build that cannot judge it `Not judged` — each warning and never blocking. The emergency runbook at `/console/policy/runbook`: the ban written into the bundle's own `algorithm_bans` and applied after its report is read and its warnings accepted (`POST …/policy/apply`), `cache_invalidate` with `all`, then every session `GET …/audit/negotiated` lists to its last page ended with `session_kill` in batches, its `reason` shown before sending — each step offered only after the one before it answered, confirmed by typing a name, and showing its receipt (M11, M17, M19, M20, M21, M23, M26) |
| 0059 | Management console 11: Fleet's health bar without patterns | **Built, `v0.46.0`.** The operator's ask from 0052, in their words — "I don't like the patterns in thr bar showing the health" — answered as they chose it: Fleet's health bar is solid segments in their status hues, the surface showing through a `--chart-segment-gap` between two, each segment at least `--chart-label-min` wide carrying, on the segment and from its inline start, its status glyph and its count in `--text-on-status` (white in light, near-black in dark; at least 5.47:1 on every status hue in both themes, held as text by the contrast test), so the bar is read without colour and without patterns; a narrower segment is drawn at no less than `--chart-segment-min`, the width it takes coming out of the wider ones so the bar never runs past its track, and is named by the legend alone (`layoutBar` in `fleetModel.ts`, unit-tested over the bar's measured width and the three tokens as the page resolves them). The legend (less its patterned swatch), the order, the inline-start fill, the screen reader's sentence and the data source are unchanged; the browser checks hold no pattern, each label's glyph and count, five distinct glyph shapes in greyscale, a one-in-five-hundred segment, and the bar mirrored in `en-XB`; DESIGN.md §3.2, §3.6, §8 and §11 say how it reads (M20, M11, M17, M19, M21, M23) |
| 0060 | Management console 12: one look and feel across every screen | **Built, `v0.47.0`.** Every screen audited against `ui/DESIGN.md` and against every other, fourteen items each given a verdict with evidence (its learnings). Fixed at the source: a `Notice` for every note about a page (five screen-local shapes, two of them, none with a glyph), a `Timestamp` that copies as ISO-8601 UTC (eleven screen-local `<time>`s), a `TextButton` for a row's drawer and a source line, the sign-in page and the shell on the set's controls, break-glass one hue everywhere, Fleet's algorithms view compact as Fleet is, a destructive action's success a receipt that persists, one word per concept (DESIGN.md §9's glossary). Held by `ui/test/consistency.test.ts` (DESIGN.md §10.10) and a "widths" browser job — 1024 and 900px, Explain and Audit at 768 — each check proved by a mutation; `npm run contact-sheet` lays the baseline out for review by eye. The seven screen-local tables it found became the data table in 0071 (M20, M21, M11, M23) |
| 0061 | Cross-repo E2E topology, CI gate & hardening | **Built, `v0.48.0`.** `deploy/`: a real proxy at `deploy/PROXY_REVISION` (its `api/control.yaml` checked against the vendored one by `deploy/build.sh`) plus a protected-zone proxy reached only by its outbound relay registration, this server started as a host starts it (`test/e2e/host`), Postgres migrated and seeded by an explicit step, real sshd targets; `test/e2e/`'s nineteen scenarios as one ordered run (§9); the CI jobs `e2e`, `govulncheck` (gating, `make vulncheck`) and the scheduled, non-gating `contract upstream` notice. The showcase join now finds the real proxy's blocked commands and names each one's decision and grant (§7). The scenarios needing a test host's fake extensions, the uid-lease refusal, the fleet configuration round trip and the stream-unhealthy hint went to 0072. The relay-registration report it raised upstream (`Hoplock/control#162`) is `Hoplock/proxy#83` (`4.8.0`), and 0074 serves it: the topology's registration is the hub's report, not a seeded row (§4, "Relay registrations") (M1, M4, M8, M10, M11, M17, M23) |
| 0062 | CA custody through the key store | **Built, `v0.49.0`.** The certificate authority's keys held where retention's already are: a registered `ext.KeyStore` if any, else Control's software custodian over the key-encryption key, else no CA (`ca_not_configured`) — one resolution (`daemon.buildKeyStore`) for the CA, retention and the `ca` subcommands, which take the host's registry as `audit-verify` does; no installed base, so no migration: a key the resolved store does not hold is refused (a `5xx`, never a `401`) and never signed by another custodian, each key's custodian shown from the key store, and `ca rotate` the way into the resolved store (M15, M7, M18, M11, M23) |
| 0063 | Post-quantum posture | **M29**: TLS on this server's own listeners (`south.tls`, `north.tls`; `internal/tlsconf`), TLS 1.3 with the standard library's hybrid-first key exchange, the posture stated on each listener's start-up line and asserted rather than inherited from the ingress, a hybrid key exchange required where an operator says so (`require_hybrid_kex`), and a block that cannot be honoured refusing the start; the algorithm vocabulary plumbed so a post-quantum signature is an enum member rather than a redesign, with a tripwire for the day `x/crypto/ssh` has one (M2, M13); the proxy→target leg's `pq-hybrid-kex` floor asserted end to end from what the real proxy records (`Hoplock/proxy#69`) |
| 0064 | One contract version, end to end | **Built, `v0.51.0`.** One supported `policy_version` and one document version, each spelled once (`internal/contract/version.go`) and tied to the vendored document by a test that fails when either moves; no second literal anywhere in the tree (`TestNoSecondVersionLiteral`); every other declared vocabulary, lower or higher, refused before anything is read with a `500` naming both numbers and the `proxy_id`, an absent one `400`; the tiers folded in and no thinning path left; the conformance suite's negotiation cases split into the contract's layer and this server's (`authorize.vocabularies`); a proxy of the wrong build named in the fleet view, the fleet summary and health, the pre-publish query and the publish-time report (north API `7`) |
| 0065 | Policy's refusals as codes | **Built, `v0.52.0`.** The four places 0053 found the policy lifecycle answering in English only, each now a stable code and typed parameters the console renders: a document that does not decode is one of six codes, `policy.document_malformed` carrying the problem's kind, and the YAML library's English never leaves `internal/policy/model`; every other prose `detail` is a typed `field` (with the form, kind or argument it is about) or a code of its own; an unreplayable record names one of six causes; a refused simulation is `{field, problem}`; and a candidate diff that does not parse carries its rejections. A parameter drawn from a closed set travels as an identifier each side words itself. North-bound version `8`, every reshaped answer still given to a client of `7` in its old shape, so `north_api_min` stays `1` (M21, M3, M19, M23) |
| 0066 | Management console 13: a visual policy editor | **Built, `v0.53.0`.** A second view of 0053's candidate at `/console/policy/candidate?view=visual` ("Edit visually" from a version; a rule's editor at `&rule=<id>`): the rules in the order they are tried as cards — each its id, its effect as a status, its match as chips by axis, its route in one line, its obligations and cache hint — with the default deny last and fixed. Rules are added, removed, and reordered by drag and by keyboard, each move announced. Every enumerated field is a choice from the closed vocabulary (M3), read from a file generated from `internal/policy/model`'s kinds and held to them by a Go test; labels, values and groups are the bundle's own declarations, edited in a panel of their own; typed text is checked as the compiler checks it, with its codes. The editor edits the source itself through a YAML document model, each edit the smallest change to the text, so a round trip is byte-identical and a version is still its source (§5.6); what it does not model is shown read-only with "edit in source". Rejections and findings sit on the cards they name. "Where would this land?" dry-runs one request (`POST …/policy/simulate` with `cases`) and marks the rule, the terms that matched and the effect, or the default deny. No change to the schema, the compiler, storage or the API (M3, M4, M20, M21, M23) |
| 0067 | A registered validator's finding at its rule's line | **Built, `v0.54.0`.** The publish-time report places every finding whose `rule` names a rule of the compiled bundle at that rule's line, whoever said it: Control resolves it once from the program it compiled (`locate` in `Service.findings`, after every validator and before the sort), so a registered `ext.PolicyValidator`'s finding whose `Path` is a rule's id carries that rule's `line`, in every answer the report reaches (validate, upload, apply, and activation's `409 findings_not_accepted` and `422 policy_blocked`), and the console sets it beneath that line in a version's source and the candidate editor, where Control's own findings are. `Rule` stays `Path` and the id stays `<code>/<provider>/<path>`, so an acceptance carried forward still accepts it; a `Path` that names no rule is not placed. Three of Control's own findings that named a rule and no line (`satisfiability.no_proxy_provides`, `…target_cannot_take`, `…target_unproven`) are placed by the same step. `ext/` changes by `Finding.Path`'s doc comment alone — no `Line` field, which would make every validator parse positions the compiler already holds. `line` is a member every served version already has on a finding, with the meaning it always had, so the north-bound version does not move. Raised by `Hoplock/enterprise#76` and queued first, since it depends on nothing queued and Enterprise is waiting on it (M3, M4, M15, M17, M19, M21, M23) |
| 0068 | Management console 14: a visual claim-mapping editor | **Built, `v0.55.0`.** The claim-mapping screen's document is a draft of the next version in two views of one text, visual by default and source at `?view=source`: claims that become attributes, with their permitted values as chips, reordered by drag and by keyboard; group entries grouped by the name they read, each saying what it serves, scoped to directories chosen from the tenant's sources and producing a local group offered from its groups; every typed name held to the server's own patterns and reserved names (`ui/src/screens/claimMappingRules.json`, generated from `identity.Rules()` and held to `ParseMapping` by a Go test), and every `mapping.*` rejection on the row and field it names. Each edit is the smallest change to the text, through 0066's text-splice core, now `yamlDocument.ts` for both editors; the round trip is byte-identical over the fixture's mapping and a corpus held to every schema key. The API gains a dry run (`POST …/identity/claim-mapping/validate`, identity:read, storing and recording nothing, samples mapped through `Apply` and `ApplyDirectory`, a sample naming a directory identity answered to identity:write alone) and the tenant's directory sources (`GET …/identity/directories`, paged by source, M26); behind them, "What would this produce?" beside the active version, a change summary row by row, and the write confirmed by typing the tenant's id. `TextField` and `Suggestions` join the component set. North-bound version `9`, `north_api_min` `1`. No change to the schema, the semantics or storage (M7, M4, M19, M20, M21, M23, M26) |
| 0069 | A host's console reaches the shell | **Built, `v0.56.0`.** `server.Options.Console` (`server.Console`: `Patterns`, `Catalogue`, `Handler`; `daemon.Host.Console`) mounted through `north.Options.Consoles` under the host's own `/host-console/<provider>/`, every way it can be wrong — a pattern outside the prefix, a key equal to Control's or not `<provider>:<key>`, no pattern serving `locales/en.json`, no handler, no provider — refused before a file is read, by the mount's own checks run on a router nothing serves (`north.CheckConsoles`) against the build's real keys. The shell's page names the host and its catalogue's directory on `<html>` (`data-host`, `data-host-catalogue`) only when one is mounted, and is otherwise the build byte for byte; the shell loads the catalogue for the active locale, pseudolocalised under `en-XA`/`en-XB`, keeps only the host's keys, and provides it through `HostCatalogueContext`; Reports waits for it, names a report and its parameters in the host's words, and names the gap — every report by its code — when it cannot be loaded. The fixture host mounts a console naming `access-review` and its `scope`. Additive to `server` (M27, M15, M20, M21, M23) |
| 0070 | A retention pass that deleted nothing is recorded too | **Built, `v0.57.0`.** A pass by instant that deletes nothing — the instant reaches no record past the stream's marker, or an archive holds it back entirely — writes an `operator.audit.retained` record in its own transaction (`audit.Emitter.RetainPrefix`): `operator.stream`, `operator.deleted` `0`, `after` the marker's `through_seq` or `0`, the marker's `through_hash`, `key` and `signature` when there is one and none of them when there is none, and with an archive `operator.held_by_archive` and `operator.archived_through_seq`; it writes no marker and no seal, and the answer is unchanged. The capture pass already recorded one that emptied nothing; a refused pass still records nothing. Sinks and the archive are handed the record, which explains no gap. The console's retention trail shows such a pass (`Deleted` `0`, held where held) and the answer says it is recorded either way; the browser checks substitute the held answer, and run the real pass only in `mutations`. 0057 found a fully held pass leaving no trace; the user ruled it is recorded (M8, M11, M23) |
| 0071 | Every list through the data table | **Built, `v0.58.0`.** The seven tables a screen drew itself — the Deployment view's nodes, Fleet's algorithms levels and each build's profiles, a floor finding's targets and a ban's proxies, a policy replay's flips, the runbook's sessions — are `DataTable`, in the operator's density, and the three screen-local table styles are gone. The data table gained three members, in DESIGN.md §7: `rowData`, a row's own data attributes beside its `data-row` key, so every check keeps its selector (`tr[data-level]`, `tr[data-flip]`, …); `inset`, its form with no toolbar for a table set inside a card or a panel (in the gallery); and a column's `wrap`, for long values such as a node's version string. `ui/test/consistency.test.ts` allows one other `<table>`, the audit view's counts, a chart (M20, M23) |
| 0072 | E2E scenarios through a test host's extensions | **Built, `v0.59.0`.** Six scenarios added to 0061's ordered run, on its topology (§9): an inbound action ending a session with the handler's words or Control's, locking a subject (the vague deny, `explain` naming the lock and `action-handler:<provider>`, the held session ended) and unlocking it; the directory de-provisioning a person with a live session and a console session (Control's words on the terminal, `subject_deactivated` by `identity-sync:<provider>`, the console session refused, a new login `federation.subject_deactivated`); two directories feeding one tenant (two subjects for one `ExternalID`, each tied connector reaching its own, one deactivated beside the other, the shared group scoped away with no directory call and refused through the proxy); `ephemeral-user` refused outage-class when the uid range is exhausted, beside a working `brokered-key`; the fleet configuration round trip on what the real proxy reports; no cache hint while a proxy's stream is broken. `test/e2e/host` registers an `ext.ActionHandler` and an `ext.IdentitySync` driven by the suite through a spool directory in the container (its `e2e-fake` command), never a route; `test/e2e/idp` is the topology's OIDC provider and `test/e2e/gate` the broken event path, each a container. Found: nothing gives a directory-provisioned subject an SSH key (the suite writes it as `seed` would); the real proxy states its own uid range, which overrides `uids.range_*`; and a proxy without a stream is refused as `entry-not-live` rather than decided without a hint, because nothing reports a proxy's heartbeat (§5.4) (M9, M11, M15, M18, M28) |
| 0073 | A host's screens in Control's shell | **Built, `v0.60.0`.** `server.Console.Screens` (a manifest at `/host-console/<provider>/screens.json`, whose being served is refused at start-up when absent, and whose entries the shell judges) and `server.ServeShell` (a host's fallback answers a deep link to one of its screens with Control's page); the page names the manifest (`data-host-screens`) only when one is offered. The shell lists each accepted entry — `path`, `nav`, `permission` (one of Control's), `module`, `density` — after Control's own, for a holder of its permission, under the host's prefix and in the host's words; drops and names an entry outside the prefix or naming a permission Control lacks; names a manifest that cannot be loaded as a gap; and renders a screen by a same-origin `import()` of its module, handing its default export a kit (`ui/src/host/kit.ts`: Control's React, the component set, the host's catalogue with values, locale helpers, the API client — Control's routes and the host's — the tenant and links). An operator without the permission is refused without the module; a module that fails is the host's error state with a retry. The fixture host offers Access reviews to `grant:approve`, held to DESIGN.md §10's checks as `host-reviews` (M27, M15, M20, M21, M11, M23) |
| 0074 | The relay-registration report | **Built, `v0.61.0`.** The contract re-vendored at `4.8.0` (`Hoplock/proxy#83`, `policy_version` still `6`) and `POST /v1/proxies/{proxy_id}/relay-registrations/report` served south-bound (§4, "Relay registrations"): authenticated as the configuration routes are, with `401` for another proxy's id, `404 not_enrolled` and `400` for a malformed set; each report the hub's replacement set through `ReplaceForUpstream`, never a heartbeat and never liveness; `report_after_seconds` a third of `fleet.relay_registration_ttl` and never `0`; the edge rule and the endpoint's answers in the conformance suite; the e2e topology's seeded registration and year-long TTL retired with the proxy pin moved, and a registration proven to drop by report and by age (`registrant_stops`, `hub_dies`). Queued by the sync that followed `Hoplock/proxy#83` (M1, M6, M11, M22, M18, M23) |
| 0075 | A host's screen declares its API version through the kit | **Built, `v0.62.0`.** `Call.apiVersion` on the console's API client (`ui/src/api/client.ts`), sent as `Hoplock-Api-Version` by `call`, `hostCall` and `download` when a call declares it and never otherwise, a value that is not an integer of at least `1` thrown before any request; so a host's screen declares, per call, the north-bound version it reads on every `kit.api` path — Control's routes, its own tenant routes and cross-tenant reads, and a streamed file — with no new kit member and `KIT_VERSION` still `1`. A version outside the range is the screen's own `400 api_version_unsupported` (M11); a host's routes negotiate it in the same middleware as Control's, which a test now holds; Control's own console still declares none (0049); the fixture host's screen declares, and the browser checks see it sent; `docs/API-VERSIONING.md` names a host's screens among the clients that declare. No server behaviour changes and no north-bound version moves. Raised by `Hoplock/enterprise#97` (M19, M2, M11, M15, M20, M27, M23) |
| 0076 | A host reads how many proxies are enrolled | **Built, `v0.63.0`.** `server.ReadFleetSize` and `server.FleetSize` (`Total`, `ByTenant`, `ObservedAt`), and `server.ErrNoFleetSize`: the proxies enrolled with the deployment, the fleet summary's `enrolled` and no second definition (a test holds the two equal over the same rows), counted by `instance.Service.CountEnrolled` through the health pool, at most once per `instance.health_interval` on each node, shared by every caller inside it, a failure returned and never kept, and never capped (M5). The count is one grouped query, `store.EnrolledProxiesByTenant`, the one read of tenant-owned rows that names no tenant (M12): a number per tenant and never a row, read by `internal/instance` alone. It answers wherever `server.CallerFrom` does, projected by `internal/httpapi/north` onto exactly the tenants the request covers, never a total over others (M18, M24, M19); and on the context `server.Options.Started` hands a host, for every tenant, until the daemon stops. `Started` is called once on the daemon, after everything Control starts and before either listener opens, never by a subcommand, and one that panics or has not returned in 30 seconds is logged (`host_started_failed`) while Control serves; it needs `Provider`. Source tests hold who may call the store read, the whole count and its deployment-wide reader. It names no licence or limit (M14). No `ext`, north-bound or migration change. Raised by `Hoplock/enterprise#100` (M15, M18, M24, M19, M12, M5, M14, M6, M23) |
| 0077 | The asker's groups on a grant request | **Built, `v0.64.0`.** `ext.GrantRequest.RequestedBy.Groups` carries the groups Control held for the person who asked, in the request's tenant, through either door: read from the subject row in the transaction that inserts the request (the row `Authenticate` and `Subject` already read, never the credential, M7), kept on the request (`grant_requests.requested_by_groups`, migration `0027`) and copied on every submission, as `BreakGlass` is, so a resubmission carries the same; empty for a machine token, a supervisor's included, and for a subject with no row; a read that fails is an outage and stores nothing (M11). `Subject`'s groups are still read at each submission, and the `ext` comment says so. Nothing is backfilled. `ext` changes by doc comments alone; no north-bound read, notification or audit record changes, and `north_api` does not move. Raised by `Hoplock/enterprise#101` and queued before 0078, whose `requesters` it lets match through both doors (M10, M7, M15, M18, M11, M23) |
| 0078 | Approval rules in the policy bundle | `scopes.<name>.approval` in a tenant's bundle — `requesters`, `approvals` (`{from: {groups, subjects}, count}`, every entry met, one person one seat), `rejections`, `self_approval`, `max_window`, `break_glass` (`decide` · `approve`) — validated at publish with seven `scope.approval_*` codes, its groups held to `groups:` (M3), diffed and activated with the bundle, and evaluated by nothing in Control (M15). A request records the bundle active in its own transaction and that scope's rule, snapshotted (`grant_requests.policy_version`, `policy_digest`, `approval_rule`, migration `0028`), and a source that does not parse is an outage (M11). `ext.GrantRequest.Policy` (`ext.PolicyBundleRef`) and `.Approval` (`ext.GrantApprovalRule`) carry them, copied from the stored request so a resubmission carries the same. The administrator's request read shows both and the requester's own door neither. The advice `grant.approval_without_workflow` is shown while no workflow is registered. `north_api` moves by one. Decisions, simulation and explain are unchanged (M10). Raised by `Hoplock/enterprise#101` (M10, M3, M15, M16, M11, M5, M18, M21, M23) |

> **Audits are not in this table, and not in the queue.**
> `prompts/audit/` holds prompts that run repeatedly against the whole
> repository rather than once at a point in this sequence
> (`docs/PROTOCOL.md` §6). There is one today:
> `prompts/audit/cross-repo-impact.md`, which audits what `hoplock/proxy` has
> made true and this repository has not caught up with — every merged upstream
> PR that touched a shared surface, traced into these prompts, plus a check of
> the contract document itself that trusts no PR body. It is run when the user
> names it, **before** building on text the proxy may have moved underneath us.
>
> It exists because `docs/CROSS-REPO-PROTOCOL.md` §4.1 puts the downstream look on
> the upstream author at merge time, and two of those looks have now described
> text this repository did not contain. A check that runs once, from one side,
> needs a compensating pass from this one.

> **Renumbering note (asker-groups revision).** Phase 0077 is new: the asker's
> groups on a grant request. `hoplock/enterprise` asked for it (enterprise#101,
> `## Upstream request`, item 2). Its workflow applies "who may ask" through
> both doors, and `ext.GrantRequest.RequestedBy` carried an ID and no groups,
> so a rule naming groups refused every request raised on someone's behalf.
> It runs first in the queue:
> - it depends on nothing queued;
> - the approval-rules phase, now 0078, defines its `requesters` as matching
>   `RequestedBy` by ID or by group, which this phase is what fills, so it
>   runs before that phase;
> - the repository that asked is waiting on it, and it is small.
>
> Under `docs/PROTOCOL.md` §6 the one queued prompt after it was renumbered —
> **0077→0078** — and no implemented prompt moved. 0078's own text changed only
> where the move made it stale: its number, its learnings file, its migration
> (now the next one after 0077's), and its note on the asker's groups.
> Nothing in `hoplock/enterprise` or `hoplock/proxy` cited the old number.
> Anything written before this revision, such as control#214's description,
> resolves through the table below.

> **Renumbering note (registered-finding-line revision).** Phase 0067 is new:
> a registered validator's finding placed at its rule's line. `hoplock/enterprise`
> asked for it (enterprise#76, `## Upstream request`, item 1): its guardrails name
> the rule they are about in `ext.Finding.Path`, and the publish-time report
> copied that into `rule` and set no `line`, so the console listed them and never
> set them at the rule. It runs first in the queue because it depends on nothing
> queued, nothing queued depends on it, and the repository that asked is waiting
> on it; no queued phase touches the report, so none has a better claim to go
> before it. Under `docs/PROTOCOL.md` §6 the queued prompts after it were
> renumbered — **0067→0068, 0068→0069, 0069→0070, 0070→0071, 0071→0072** — and
> no implemented prompt moved. Their order among themselves is unchanged.
> Anything written before this revision — merged learnings, request files, and
> `hoplock/enterprise`'s citations until its sync lands — resolves through the
> table below.

> **Renumbering note (fleet-bar revision).** Phase 0059 is new: Fleet's
> health bar without its patterns. In 0052's interview the operator said of
> Fleet, "I don't like the patterns in thr bar showing the health", and chose
> what should replace them: solid segments, each labelled with its status
> glyph and count. That is a change to a component, which 0052 could not make
> (it changes tokens alone), so it is a phase of its own. It runs before the
> consistency audit, so the audit audits the bar the operator will use, and
> after the last console screen, so no screen is built around a bar that is
> about to change. Under `docs/PROTOCOL.md` §6 the queued prompts from the
> audit on were renumbered — **0059→0060, 0060→0061, 0061→0062, 0062→0063,
> 0063→0064** — and no implemented prompt moved. Their order among themselves
> is unchanged. The console is now twelve phases, 0049–0060: eleven build it
> and the twelfth audits it. Anything written before this revision resolves
> through the table below.

> **Renumbering note (console-look revision).** Phase 0052 is new: the
> console's visual identity, chosen with the operator. After 0051 the operator
> said the console did not look as they wanted — something sleeker, in the
> class of the consoles security teams already live in, in a colour of its
> own — and asked for a phase that shows three directions as screenshots of
> the screens already built and then iterates with them, round by round, until
> they are happy. It runs straight after 0051, before any more screens are
> built, so the screens 0053–0058 add are built in the chosen look rather than
> restyled after it, and so the consistency audit (0059) audits the look the
> operator chose. The design machinery 0049 and 0050 built — one token file, a
> contrast test, a screenshot baseline — is what makes the change a set of
> token values rather than a restyle of every screen. Under `docs/PROTOCOL.md`
> §6 the queued prompts after it were renumbered — **0052→0053, 0053→0054,
> 0054→0055, 0055→0056, 0056→0057, 0057→0058, 0058→0059, 0059→0060,
> 0060→0061, 0061→0062, 0062→0063** — and no implemented prompt moved. Their
> order among themselves is unchanged. The console is now eleven phases,
> 0049–0059. Anything written before this revision — merged learnings, request
> files, and `hoplock/enterprise`'s citations until its sync lands — resolves
> through the table below.

> **Renumbering note (console-split revision).** Phase 0049, the management
> console, is now ten phases, 0049–0058. Its prompt had grown to 563 lines as
> each phase that touched a surface the console shows added to it (0038, 0039,
> 0042, 0043, 0044, 0047, 0048), and building it in one session meant
> compacting the session's context several times. A compaction keeps "show the
> archive's lag" and drops the field names and the "never render X as Y" rules
> this console is made of, which is the failure `docs/PROTOCOL.md` §9 guards
> against. So its requirements are divided by screen, each phase reading only
> the decisions and learnings its own screens need, with none dropped: 0049 the
> shell and the design machinery, 0050 the component set, the browser checks
> and Fleet, 0051 Explain and the audit view, 0052 Policy, 0053 Inventory, 0054
> locks, quarantines and the directory's subjects, 0055 Extensions and
> Reports, 0056 stream gaps, the archive's lag and retention, and 0057
> algorithm posture and the emergency runbook. 0058 is new: an audit of every
> screen against `ui/DESIGN.md` and against every other, for one look and
> feel, because the checks `ui/DESIGN.md` §10 makes CI jobs look at one screen
> at a time and each of nine sessions saw only its own. Under
> `docs/PROTOCOL.md` §6 the queued prompts after it were renumbered —
> **0050→0059, 0051→0060, 0052→0061, 0053→0062** — and no implemented prompt
> moved.
>
> - **The shell and the component set first (0049, 0050).** Every later phase
>   builds its screens from them and registers each with the checks they
>   build, so no screen re-decides what a table, a status or an error looks
>   like.
> - **The screens' main bodies next, in the old prompt's priority order**
>   (Fleet with the component set, then Explain and the audit view, Policy and
>   Inventory), **then the parts that extend them, grouped by what each
>   reads**: 0054 after Inventory (0053) and Explain (0051), which it adds to;
>   0055 before 0056, whose archive lag reuses 0055's lag component; 0057 after
>   Fleet (0050) and Policy (0052), which it adds to, with the runbook beside
>   the floor and the bans it starts from.
> - **The audit last (0058).** It needs every screen to exist, and runs before
>   the E2E topology (0059) signs a person in to the console and before
>   Enterprise's screens are built on it.
> - **Before the E2E topology (0059), CA custody (0060), post-quantum posture
>   (0061) and one contract version (0062).** Their order among themselves is
>   unchanged. 0061 waits for the console to be served on the north-bound
>   listener before it changes that listener, and now names the series.
>
> A citation of 0049 as the console now means the series 0049–0058. The table
> below resolves it to 0049, the series' first phase, whose prompt lists the
> rest. Anything written before this revision resolves through that table.
> That includes merged learnings and request files, which are never edited,
> and `hoplock/enterprise`'s citations until its sync lands.

> **Renumbering note (operator-attribution revision).** Phase 0048 is new: a
> supervisor's north-bound call may name the operator it acts for, and the
> supervised deployment records that name, as the supervisor's word, on every
> audit record the call writes. It was raised by `hoplock/enterprise`
> (enterprise#64, item 2). At `v0.33.0`, and on `main` when this was queued,
> an act through a supervisor's credential is attributed to its `sup-`
> principal and to nobody behind it. So a customer's own trail says what their
> provider's credential did and not which of the provider's people did it, and
> Enterprise's 0013 builds the naming behind a seam, unwired, until this lands.
> Under `docs/PROTOCOL.md` §6 the queued prompts after it were renumbered —
> **0048→0049, 0049→0050, 0050→0051, 0051→0052, 0052→0053** — and no
> implemented prompt moved.
>
> - **After the revoked registration line (0047).** Neither depends on the
>   other, and both extend 0046, which is merged. Both were raised by the same
>   PR at the same moment, and 0047 already held the earlier place. Both write
>   `docs/API-VERSIONING.md`, 0047 the registration protocol's rule and this
>   phase the north-bound version's `2`, so running them in order means
>   neither rewrites the other's table.
> - **Before the console (0049).** The console says a deployment is supervised
>   and links to what the supervisor did. Its prompt now shows the name a
>   supervisor gave beside the `sup-` principal, as the supervisor's word, so
>   it is built once. The requesting repository is waiting.
> - **Before the E2E topology (0050).** It drives proxies and a real PDP, and
>   no supervisor.
> - **Before CA custody (0051), post-quantum posture (0052) and one contract
>   version (0053).** None touches the north-bound API's attribution. 0053's
>   prompt already leaves the north-bound version alone, and now says it is at
>   `2`.
>
> Nothing queued after it has a better claim. With it, both of enterprise#64's
> requests are queued here.
>
> Anything written before this revision resolves through the table below. That
> includes merged learnings and request files, which are never edited, and
> `hoplock/enterprise`'s citations until its sync lands.

> **Renumbering note (revoked-line revision).** Phase 0047 is new: a node
> that ends the supervisory registration because its operator revoked it
> locally says so on a last line, to a supervisor that declared it reads it.
> It was raised by `hoplock/enterprise` (enterprise#64, item 1). At
> `v0.33.0`, and on `main` when this was queued, a revoked registration ends
> exactly as a stopped deployment's or a lost network's does, so a supervisor
> cannot show it as revoked rather than unreachable, and Enterprise's 0012
> builds that state behind a seam, unwired, until this lands. Under
> `docs/PROTOCOL.md` §6 the queued prompts after it were renumbered —
> **0047→0048, 0048→0049, 0049→0050, 0050→0051, 0051→0052** — and no
> implemented prompt moved.
>
> - **Right after instance identity (0046).** It extends 0046's
>   registration, and that is the only phase it depends on. It is merged.
> - **Before the console (0048).** Neither depends on the other. The console
>   says that a deployment is supervised and by whom, not what the
>   registration's lines say, and `supervision status` is the operator's own
>   view of a revocation. The requesting repository is waiting, and the
>   console has no better claim on the earlier place.
> - **Before the E2E topology (0049).** It drives proxies and a real PDP, and
>   no supervisor.
> - **Before CA custody (0050), post-quantum posture (0051) and one contract
>   version (0052).** None touches the registration. 0052's prompt now says
>   the registration protocol is a number of its own, as the north-bound
>   API's is, so the phase that narrows the contract to one version leaves it
>   alone.
>
> Nothing queued after it has a better claim. The same PR's item 2, the
> supervising operator named in the instance's trail, waits in Enterprise's
> queue as a request of its own. Whichever session answers it places it.
>
> Anything written before this revision resolves through the table below. That
> includes merged learnings and request files, which are never edited, and
> `hoplock/enterprise`'s citations until its sync lands.

> **Renumbering note (group-scope revision).** Phase 0043 is new: a
> claim-mapping group entry lists the directories it applies to, and a tenant
> can require that every directory group match only such an entry. It was
> raised by `hoplock/enterprise` (enterprise#51, item 2). At `v0.27.0`, and on
> `main` when this was queued, a directory group reaches policy by its name
> alone through the tenant's one `groups.map`, so once two directories feed one
> tenant either can reach what the mapping gives the other's group of the same
> name. Enterprise's SCIM phase (its 0004) feeds a tenant from one directory
> until this and 0042 have both landed. Under `docs/PROTOCOL.md` §6 the queued
> prompts after it were renumbered — **0043→0044, 0044→0045, 0045→0046,
> 0046→0047, 0047→0048, 0048→0049, 0049→0050, 0050→0051** — and no implemented
> prompt moved.
>
> - **After the directory source (0042).** It matches a directory group by its
>   source, which 0042 puts on the group's row, and that is the only phase it
>   depends on. 0042 is queued, so this cannot run before it. Folding the two
>   into one phase was weighed, since the request allowed it, and not done:
>   0042 re-keys the sink and breaks two `ext` signatures, while this changes
>   the claim mapping (M7) and no `ext` signature, and each is reviewed and
>   released more safely alone.
> - **Right after 0042, not later.** Enterprise's 0004 lifts its one-directory
>   seam only when both have landed, so any phase between them would be one
>   more wait on a gap Enterprise cannot route around.
> - **Before reports (0044).** For 0042's reason: a report pack has a way
>   around its gap, its own routes, and this gap has none.
> - **Before answer names (0045) and instance identity (0046).** It adds
>   north-bound members, `directories` and `require_directories` on the
>   claim-mapping read and `directory_source` on a decision record's subject.
>   They should exist before 0046 makes the north-bound API a compatibility
>   promise. Answer names has no claim on the earlier place: it renames members
>   this phase does not touch.
> - **Before the console (0047) and the E2E topology (0048).** The console shows
>   the mapping and explains decisions, and the E2E topology drives two
>   directories into one tenant.
>
> Anything written before this revision resolves through the table below. That
> includes merged learnings and request files, which are never edited, and
> `hoplock/enterprise`'s citations until its syncs land.

> **Renumbering note (directory-source revision).** Phase 0042 is new: the
> identity sync names the directory each identity and group comes from, and
> Control keys what it keeps about a directory identity by
> `(tenant, source, ExternalID)`. It was raised by `hoplock/enterprise`
> (enterprise#51, item 1). At `v0.27.0`, and on `main` when this was queued,
> the sink joins on `(tenant, ExternalID)` and a tied connector's claim must
> carry that id verbatim, so two directories in one tenant can be kept apart
> only by rewriting every id into a string each IdP must emit at login, and
> Enterprise's SCIM phase (its 0004) refuses a second directory for a tenant
> until this lands. Under `docs/PROTOCOL.md` §6 the queued prompts after it
> were renumbered — **0042→0043, 0043→0044, 0044→0045, 0045→0046,
> 0046→0047, 0047→0048, 0048→0049, 0049→0050** — and no implemented prompt
> moved.
>
> - **After identity sync (0040).** It re-keys 0040's sink, and that is the
>   only phase it depends on. It is merged.
> - **After the confined inbound action (0041), not before it.** Neither
>   depends on the other, and each closes a gap Enterprise cannot route
>   around. 0041 answered the older request and is already queued under its
>   number in a sync waiting for Enterprise (control-PR#118), so moving it
>   would leave that sync's text stale before it runs. Enterprise's 0004 has
>   an honest seam until this lands: one directory per tenant.
> - **Before reports (0043).** Reports were placed after 0039, 0040 and 0041
>   because a report pack has a way around its gap, its own routes. This gap
>   has none. It also breaks two `SyncSink` signatures, which is cheapest
>   before Enterprise's 0004 is built against them, and that phase runs
>   before its 0009, the one that consumes reports.
> - **Before answer names (0044) and instance identity (0045).** It adds a
>   north-bound member, `directory.source` on the subject reads, and one on
>   the sign-in methods. Both should exist before 0045 makes the north-bound
>   API a compatibility promise. Answer names has no claim on the earlier
>   place: it renames members this phase does not touch.
> - **Before the console (0046) and the E2E topology (0047).** Each shows or
>   drives a directory subject, and should do so with its source.
>
> The same PR's item 2, group entries scoped to directories, depends on this
> phase and waits in Enterprise's queue as a request of its own. Whichever
> session answers it places it, after this one.
>
> Anything written before this revision resolves through the table below. That
> includes merged learnings and request files, which are never edited, and
> `hoplock/enterprise`'s citations until its sync lands.

> **Renumbering note (confined-action revision).** Phase 0041 is new: Control
> checks an inbound action against the scope its handler hands it, and lifts a
> lock only if the action that asks placed it. It was raised by
> `hoplock/enterprise` (enterprise#50). At `v0.27.0`, and on `main` when this
> was queued, `ext.Action` names what it acts on by id alone and
> `unlock_subject` lifts whatever lock stands. So Enterprise's SOAR phase (its
> 0007) cannot confine an integration to labels, cannot offer a scoped
> credential a kill by session or a grant revocation, and drives a lockout's
> expiry through an unlock that can lift a lock it did not place. Under
> `docs/PROTOCOL.md` §6 the queued prompts after it were renumbered —
> **0041→0042, 0042→0043, 0043→0044, 0044→0045, 0045→0046, 0046→0047,
> 0047→0048, 0048→0049** — and no implemented prompt moved.
>
> - **Right after the action executor (0039) and identity sync (0040).** It
>   extends 0039's executor, its ledger and its lock row, and everything it
>   depends on is merged.
> - **Before reports (0042).** Neither depends on the other. Reports were
>   placed after 0039 and 0040 because each of those closes a gap Enterprise
>   cannot route around, and a report pack has a way around, its own routes.
>   This gap is of the first kind. Until it lands, Enterprise's 0007 ships an
>   expiry that can lift an operator's lock, and refuses scopes it was asked to
>   offer. That phase also runs before its 0009, the one that consumes reports.
> - **Before answer names (0043) and instance identity (0044).** It adds no
>   north-bound route or member, so M19's promise is the same either way, and
>   neither phase has a better claim on the earlier place.
> - **Before the console (0045) and the E2E topology (0046).** Neither shows
>   or drives a scope: an operator's levers stay unconfined.
>
> Nothing queued after it has a better claim. The requesting repository is
> waiting.
>
> Anything written before this revision resolves through the table below. That
> includes merged learnings and request files, which are never edited, and
> `hoplock/enterprise`'s citations until its sync lands.

> **Renumbering note (answer-names revision).** Phase 0042 is new: four
> north-bound answers render Go structs that carry no `json` tags, so their
> members are Go field names — `Record`, `TargetZone`, `Cause`, `ProxyID`, a
> `liveness` of `HeartbeatTTL` in nanoseconds — where every other answer
> names its members in snake_case. 0037 found the first two while paging the
> showcase join. A walk of every answer the north package's tests produce,
> through every writer, found the other two and no more. Under
> `docs/PROTOCOL.md` §6 the queued prompts after it were renumbered —
> **0042→0043, 0043→0044, 0044→0045, 0045→0046, 0046→0047, 0047→0048** — and
> no implemented prompt moved.
>
> - **Before instance identity (0043).** That phase makes the north-bound API
>   a compatibility promise (M19). A member renamed after it costs a version
>   of the API; renamed before it, one MINOR with its `### Breaking`.
> - **Before the console (0044).** The console renders the fleet view and
>   the showcase join, and would otherwise be built to names this phase
>   changes.
> - **After reports (0041) and everything before it.** None of them reads or
>   changes these four answers, and each was placed for reasons that still
>   hold.
>
> Anything written before this revision resolves through the table below. That
> includes merged learnings and request files, which are never edited, and
> `hoplock/enterprise`'s citations until its sync lands.

> **Renumbering note (bounded-lists-chunks revision).** Phases 0029–0037 are
> new: the implementation of M26, which phase 0028 decided after finding every
> list this server answers. One session that changed all of them, with the
> mechanism, its tests and the record, would hold far more than
> `docs/PROTOCOL.md` §1's 60%. So 0028 queued the work in nine chunks, each
> sized by what its session must read and change. Under `docs/PROTOCOL.md` §6
> the queued prompts after them were renumbered — **0029→0038, 0030→0039,
> 0031→0040, 0032→0041, 0033→0042, 0034→0043, 0035→0044, 0036→0045,
> 0037→0046, 0038→0047** — and no implemented prompt moved.
>
> - **Right after 0028, and in this order.** 0029 builds the mechanism and
>   proves it on two plain lists. 0030 gives a host the same shape, early,
>   because Enterprise is building lists now. 0031–0035 page the inventory,
>   fleet, access, identity and policy lists. 0036 and 0037 page the audit
>   reads last, because their keys, ties and aggregate are the hardest, and
>   0037 deletes the enumerating test's pending list.
> - **Before host namespaces (0038).** Control's API keeps its paths there, so
>   nothing here waits on it. The enumerating test then holds every list on
>   the day the namespaces move a host's routes.
> - **Before the action executor (0039) and identity sync (0040).** Neither
>   reads a list these chunks change, and each closes a gap that is live
>   today, so this costs each of them nine places. It is paid for once: a list
>   either of them adds meets the enumerating test on its first day, rather
>   than becoming one more route a later chunk must reshape.
> - **Before reports (0041).** `GET …/reports` is a list, and 0041 was already
>   placed after bounded lists for that reason.
> - **Before instance identity (0042) and the console (0043).** That was 0028's
>   reason for running where it did: changing these response shapes after the
>   north-bound API becomes a promise (M19) would cost a version, and the
>   console renders these lists.
>
> Anything written before this revision resolves through the table below. That
> includes merged learnings and request files, which are never edited, and
> `hoplock/enterprise`'s citations until its sync lands.

> **Renumbering note (report-provider revision).** Phase 0032 is new: Control
> serves every registered `ext.ReportProvider` on the north-bound API, listing
> each provider's reports for the tenant and generating one on request. It was
> raised by `hoplock/enterprise` (enterprise#26). At `v0.6.0`, and on `main`
> when this was queued, nothing calls `Extensions.ReportProviders`,
> `Reports` or `Generate`, and no route lists or produces a provider's report.
> So a registered pack is listed by `GET …/extensions` and reaches nobody
> through Control, although `ext.ReportFormat`'s doc comment speaks of what
> "the north-bound API" can offer and `ext.ReportDescriptor`'s of the console's
> catalogue. Enterprise's compliance phase (its 0009) serves its packs through
> its own routes until this lands. Under `docs/PROTOCOL.md` §6 the queued
> prompts after it were renumbered — **0032→0033, 0033→0034, 0034→0035,
> 0035→0036, 0036→0037, 0037→0038** — and no implemented prompt moved.
>
> - **After identity sync (0031) and the action executor (0030).** Neither is
>   a dependency. Both have a better claim on the earlier place: each leaves a
>   person's access standing until it lands, and Enterprise has no way around
>   either. A report pack has one, its own routes, so its gap is that the
>   registration adds nothing, not that anything stays open.
> - **After bounded lists (0028) and every chunk it queues.** `GET …/reports`
>   is a list, and the enumerating test the first chunk adds fails on a list
>   that neither answers in the shape nor is listed exempt with a reason.
> - **After host namespaces (0029).** The `reports` family becomes Control's,
>   inside Control's API namespace, so it can never collide with a host's
>   report routes, which sit in the host's. Run first, the family would be
>   claimed while a host's literal under it is still a start-up refusal.
> - **Before instance identity (0033).** That phase makes the north-bound API
>   a compatibility promise (M19). The two routes and the three new codes join
>   the surface before the promise is made.
> - **Before the console (0034) and the E2E topology (0035).** The console
>   lists a registered pack and generates it, as the seam's own doc comment
>   expects of it.
>
> Nothing queued after it has a better claim. The requesting repository is
> waiting.
>
> Anything written before this revision resolves through the table below. That
> includes merged learnings and request files, which are never edited, and
> `hoplock/enterprise`'s citations until its sync lands.

> **Renumbering note (identity-sync revision).** Phase 0031 is new: Control
> implements `ext.SyncSink` over its identity store and starts the registered
> `ext.IdentitySync`, and a deactivation becomes a standing denial that only the
> directory lifts. It was raised by `hoplock/enterprise` (enterprise#26). At
> `v0.6.0`, and on `main` when this was queued, nothing calls
> `IdentitySync.Start` and nothing implements `SyncSink`, so a registered sync
> is listed by `GET …/extensions` and never started. `subjects` has no state
> for "no longer live", and a federated login creates a subject of its own
> that nothing joins to a directory's record. Enterprise's SCIM phase (its
> 0004) builds against a fake sink until this lands. Under
> `docs/PROTOCOL.md` §6 the queued prompts after it were renumbered —
> **0031→0032, 0032→0033, 0033→0034, 0034→0035, 0035→0036, 0036→0037** — and
> no implemented prompt moved.
>
> - **Right after the action executor (0030), and never before it.** A
>   deactivation is a second standing denial on a subject. It is read on the
>   round trip 0030 builds for the subject and its lock, it extends the
>   decision 0030 records, and the sync is shown started or not started in
>   the shape 0030 settles for the action handler. Run first, it would build
>   the read and the decision that 0030 then reworks.
> - **After the shared event plane (0027)**, for 0030's reason. A
>   deactivation publishes `session_kill` and `cache_invalidate`, which until
>   0027 reach only the node that published them, and Enterprise, the host
>   that registers a sync, runs Control on several nodes (its E9).
> - **After bounded lists (0028) and every chunk it queues.** The subject
>   reads gain the directory and deactivation fields, and those are lists
>   0028's chunks reshape. Enterprise's reconciliation reads the same list.
> - **After host namespaces (0029).** It adds no route, so nothing of it
>   moves.
> - **Before instance identity (0032).** That phase makes the north-bound API
>   a compatibility promise (M19). The subject fields, the
>   `subject_directory_managed` refusal and the connector field join the
>   surface before the promise is made.
> - **Before the console (0033) and the E2E topology (0034).** The console
>   shows a directory-managed and a deactivated subject, and the E2E suite
>   drives a de-provisioning end to end.
>
> Nothing queued earlier has a better claim on the place: each phase before it
> changes what it builds on. The requesting repository is waiting.
>
> Anything written before this revision resolves through the table below. That
> includes merged learnings and request files, which are never edited, and
> `hoplock/enterprise`'s citations until its sync lands.

> **Renumbering note (sink-delivery revision).** Phase 0026 is new: Control
> delivers every committed record to every registered `ext.AuditSink`. It was
> raised by `hoplock/enterprise` (enterprise#26). At `v0.6.0`, and on `main`
> when this was queued, nothing outside tests calls `Extensions.AuditSinks` or
> `AuditSink.Export`. So a registered sink is listed by `GET …/extensions` and
> never offered a batch, although `ext.AuditSink`'s own doc comment describes
> the delivery and its retries. Enterprise's SIEM phase (its 0006) builds its
> sinks against a fake feed until this lands. Under `docs/PROTOCOL.md` §6 the
> queued prompts after it were renumbered — **0026→0027, 0027→0028,
> 0028→0029, 0029→0030, 0030→0031, 0031→0032, 0032→0033, 0033→0034,
> 0034→0035, 0035→0036** — and no implemented prompt moved.
>
> - **Right after the archive feed (0025), and never before it.** It needs
>   what 0025 adds to `ext.AuditRecord`. `Stream` is what lets "ascending
>   `Sequence` per stream" be said to a sink at all, and `PrevHash` and `Body`
>   are what let a sink check what it was handed. It also reuses 0025's feed
>   and positions rather than building a second feed beside them. Run first,
>   it would build the feed twice or leave 0025 to rework it.
> - **Nothing else queued changes what it builds on.**
>   - It does not use the event stream. Its positions are rows in the store,
>     as the archive's are, so it is correct on several nodes without the
>     shared event plane (0027).
>   - The lag it shows is scalars per sink, not a list, so bounded lists
>     (0028) does not reshape it.
>   - It adds no route, so host namespaces (0029) moves nothing of it.
>   - It shares nothing with the action executor (0030).
> - **It is small once 0025 has merged**: one more consumer of a feed that
>   exists, and the requesting repository is waiting.
> - **Before instance identity (0031).** That phase makes the north-bound API a
>   compatibility promise (M19). This one adds each sink's lag to
>   `GET …/extensions`, so the fields join the surface before it is promised.
> - **Before the console (0032) and the E2E topology (0033).** The console's
>   extensions screen shows each sink's lag.
>
> The shared event plane loses one more place and nothing else. Control runs as
> one node until it lands, and §11 says so. The sink gap is open on one node,
> as soon as a host registers a sink.
>
> Anything written before this revision resolves through the table below. That
> includes merged learnings and request files, which are never edited, and
> `hoplock/enterprise`'s citations until its sync lands.

> **Renumbering note (archive-before-retention revision).** Phase 0025 is new:
> Control feeds a registered `ext.ArchiveStore`, and retention waits on it. It
> was raised by `hoplock/enterprise` (enterprise#26). At `v0.6.0`, and still at
> `v0.11.0`, no Control code hands a record to an archive, a retention pass
> does not wait on one, and capture bytes cannot cross the seam at all. So with
> an archive registered, the archive stays empty, and a pass deletes records
> and empties captures that were never archived. `ext.ArchiveStore`'s own doc
> comment says otherwise. Enterprise's archive phase (its 0005) is built
> against a fake feed until this lands. Under `docs/PROTOCOL.md` §6 the queued
> prompts were renumbered — **0025→0026, 0026→0027, 0027→0028, 0028→0029,
> 0029→0030, 0030→0031, 0031→0032, 0032→0033, 0033→0034, 0034→0035** — and no
> implemented prompt moved.
>
> - **First, because it depends only on merged phases.** It builds on the audit
>   store and its chain (0010), the retention routes and operator records
>   (0019), and signed retention (0024). That is why the phases
>   `hoplock/enterprise` raised have run first before (the queue-order and
>   cross-tenant notes), and the requesting repository is waiting.
> - **Nothing queued changes what it builds on.**
>   - It does not use the event stream. Its delivery positions are rows in the
>     store, as configuration delivery's markers are (0021). So it is correct
>     on several nodes without the shared event plane (0026).
>   - The retention answers it extends are not lists, so bounded lists (0027)
>     does not reshape them.
>   - It adds no route, so host namespaces (0028) moves nothing of it.
>   - It shares nothing with the action executor (0029).
> - **It is smaller than the shared event plane, and it reworks the code 0024
>   changed last**: the retention pass, its seal and its refusals.
> - **Before instance identity (0030).** That phase makes the north-bound API a
>   compatibility promise (M19). This one adds fields to both retention answers
>   and a refusal code, so they join the surface before it is promised.
> - **Before the console (0031) and the E2E topology (0032).** The console
>   shows the archive's lag and a pass the archive held back.
>
> The shared event plane loses one place and nothing else. Control runs as one
> node until it lands, and §11 says so. The archive gap is open on one node, as
> soon as a host registers an archive.
>
> Anything written before this revision resolves through the table below. That
> includes merged learnings and request files, which are never edited, and
> `hoplock/enterprise`'s citations until its sync lands.

> **Renumbering note (action-executor revision).** Phase 0028 is new:
> Control's `ext.ActionExecutor`, the registered `ext.ActionHandler` started,
> and the subject lock and target quarantine that both the executor and an
> operator pull. It was raised by `hoplock/enterprise` (enterprise#26). At
> `v0.6.0`, and on `main` when that was raised, nothing in Control implements
> `ext.ActionExecutor` or calls `ActionHandler.Start`, and nothing in Control
> can lock a subject out or quarantine a target. So Enterprise's SOAR phase
> (its 0007) builds an inbound channel that executes nothing. Under
> `docs/PROTOCOL.md` §6 the queued prompts after it were renumbered —
> **0028→0029, 0029→0030, 0030→0031, 0031→0032, 0032→0033, 0033→0034** —
> and no implemented prompt moved.
>
> - **After the shared event plane (0025).** A kill and a lock publish
>   `session_kill` and `cache_invalidate`, which until 0025 reach only the
>   node that published them. A kill a SOC sent that reached part of the
>   fleet would fail unsafely, and Enterprise, the host that registers a
>   handler, is also the one that runs Control on several nodes (its E9).
> - **After bounded lists (0026) and every chunk it queues.** This phase
>   shows a lock on the subject reads and a quarantine on the target reads,
>   and those are lists 0026's chunks reshape. It adds its fields to the final
>   shapes.
> - **After host namespaces (0027).** Its four routes are added inside
>   Control's own namespace, under tests that already hold it, rather than
>   being moved by them.
> - **Before instance identity (0029).** That phase makes the north-bound API
>   a compatibility promise (M19), so the routes and fields this phase adds
>   join the surface before the promise is made.
> - **Before the console (0030) and the E2E topology (0031).** The console
>   shows a lock and a quarantine and offers their release (Enterprise's 0007
>   relies on an operator releasing a lockout there), and the E2E suite drives
>   an action end to end.
>
> Nothing queued earlier has a better claim on the place than those three:
> each changes what this phase builds on. Everything after it builds on this
> phase. And the requesting repository is waiting.
>
> Anything written before this revision resolves through the table below. That
> includes merged learnings and request files, which are never edited, and
> `hoplock/enterprise`'s citations until its sync lands.

> **Renumbering note (host-namespace revision).** Phase 0027 is new. A host's
> routes share Control's own namespace: a tenant route is mounted at
> `/api/v1/tenants/{tenant}/<pattern>`, beside every route of Control's, and
> what keeps the two apart is start-up's refusal. That refusal was wrong
> until `v0.10.0`, which 0023 found, and it still lets a host wildcard or
> subtree (`{x...}`, `audit/{rest...}`, `targets/`) claim every path Control
> has not served yet. A later release that serves one either refuses the host
> at start-up or silently takes the path from it. The user asked for a host
> never to be able to take one of Control's API or console routes, and for
> the two to live where they cannot collide, so the fix is queued at the
> user's direction. Under `docs/PROTOCOL.md` §6 the queued prompts after it
> were renumbered — **0027→0028, 0028→0029, 0029→0030, 0030→0031,
> 0031→0032, 0032→0033** — and no implemented prompt moved.
>
> The console gets the same treatment, at the user's direction: it is not
> built yet, so this phase reserves a namespace for it and another for a
> host's screens. Each sits apart from the API and from each other, with no
> catch-all outside its own prefix.
>
> It runs before instance identity because that phase makes the north-bound
> API a compatibility promise (M19), and moving every host path after the
> promise would cost a version. It runs before the console, so the console is
> built into a namespace that is already reserved and tested. And it
> runs after bounded lists, which settles response shapes and moves no path.
> The chunks bounded lists queues are numbered right after it, ahead of this
> phase, and none of them depends on where a host's routes live.
>
> Anything written before this revision resolves through the table below.

> **Renumbering note (ca-custody revision).** Phase 0030 is new. 0024 found that
> the certificate authority never consults a registered `ext.KeyStore` — it holds
> its keys in Control's software custodian whatever a host registers, against
> what `ext.KeyStore` promises — and the fix is queued at the user's direction:
> the CA's keys in the registered key store if any, else the software custodian. Under
> `docs/PROTOCOL.md` §6 the queued prompts after it were renumbered —
> **0030→0031, 0031→0032** — and no implemented prompt moved.
>
> It runs before post-quantum posture because that phase plumbs the CA's
> algorithm vocabulary (`ext.KeyAlgorithm`), and an algorithm belongs on the
> custody it will be generated in; it runs after the E2E phase and everything
> before it because nothing there depends on where the CA's keys live, and moving
> it earlier would renumber five live phases for no ordering it needs.
>
> Anything written before this revision resolves through the table below.

> **Renumbering note (bounded-lists revision).** Phase 0026 is new: an audit
> of every list this server answers, the one shape a bounded list takes, and
> the implementing prompts queued in chunks after it. 0023 found eight
> north-bound lists that answer a whole tenant, and others capped silently;
> fixing all of them, and finding the rest, is more than one session holds
> under `docs/PROTOCOL.md` §1's budget, so this phase finds and decides, and
> the chunks it queues implement. Under `docs/PROTOCOL.md` §6 the queued
> prompts after it were renumbered — **0026→0027, 0027→0028, 0028→0029,
> 0029→0030, 0030→0031** — and no implemented prompt moved.
>
> It runs before instance identity because that phase makes the north-bound
> API a compatibility promise (M19), and changing eight response shapes after
> the promise is made would cost a version; and before the console, which
> renders these lists and should be built on their final shape. It runs after
> 0024 and 0025, which close gaps that are live today and touch none of these
> routes. The chunks 0026 queues are numbered right after it, which moves
> instance identity and everything after it again; that renumbering is 0026's
> own, with its own note.
>
> Anything written before this revision resolves through the table below.

> **Renumbering note (audit-findings revision).** Phases 0024 and 0025 are new.
> Both come from what the audit of 0019's audit store and fleet configuration
> (0021) found, and neither was covered by a queued phase: instance identity
> uses `ext.ClusterCoordinator` for one singleton and leaves clustering to
> Enterprise (its E9), and the E2E phase lists multi-node fan-out and external
> anchoring only as known gaps to write down. Under `docs/PROTOCOL.md` §6 the
> queued prompts after the audits were renumbered — **0024→0026, 0025→0027,
> 0026→0028, 0027→0029, 0028→0030** — and no implemented prompt moved.
>
> - **0024 signed retention markers.** Retention (0019) gave a writer of the
>   database alone a way to hide a deleted prefix: delete it, and write one
>   `audit_retention` row the verifier trusts. That undercuts what §7 says the
>   chain detects. It runs after the audits, because 0023 audits the retention
>   routes and what control#69 told Enterprise about the marker, and changing
>   either underneath it would move what it audits. It runs before instance
>   identity, because that phase starts promising the north-bound surface
>   across versions (M19), and refusing retention without a key is a change to
>   that surface that costs no version only if it lands first.
> - **0025 shared event plane.** A revocation reaches only the subscriptions of
>   the node that published it, and the subscription set the cache-hint gate
>   reads is per node (§11). Instance identity's supervisory registration is a
>   cluster singleton that reuses 0009's stream shape and replays from a
>   `last_event_id`; once leadership moves to another node, that replay has to
>   come from shared state, which is what 0025 builds. So instance identity is
>   built on the final shape rather than on an in-memory ring, and it reports
>   the health of a cluster whose event stream already works. It follows 0024,
>   which is smaller and closes a gap that is live today.
>
> Anything written before this revision resolves through the table below.

> **Renumbering note (session-audit revision).** Phases 0020–0023 are new:
> four audits of phase 0019, which was built in one session whose context was
> compressed twice. Each compression replaces earlier work with a summary, so
> what the session did afterwards was built on the summary rather than on the
> code. One defect of exactly that kind was found before its PR opened, and
> several of its own statements were corrected before they were committed.
> So everything 0019 states — code comments, this plan, its learnings, the
> `v0.6.0` changelog and what it told `hoplock/enterprise` — is audited as a
> claim before anything builds on it. Under `docs/PROTOCOL.md` §6 the queued
> prompts after it were renumbered — **0020→0024, 0021→0025, 0022→0026,
> 0023→0027, 0024→0028** — and no implemented prompt moved.
>
> - **Straight after 0019.** Every later phase builds on its surface: 0024
>   versions it, 0025 renders it, 0026 drives it end to end.
> - **Four, not one.** 0019's diff is about 22,000 lines; one session could not
>   read it and still audit it. The split is by area, and each part names its
>   files so that no two audit the same code.
> - **In this order.** The wire first, because a defect there reaches a proxy;
>   then what is durable (the chain, migrations, retention, configuration);
>   then the lifecycle; and the north-bound surface last, with the record as a
>   whole, because it sits on the other three and reconciles their corrections.
> - **Numbered, not in `prompts/audit/`.** Each runs once against one phase's
>   work, at one place in the order, which is what a number says (§6).
>
> Anything written before this revision resolves through the table below. That
> includes merged learnings and implemented request files, which are never
> edited, and `hoplock/enterprise`'s citations until its sync lands.

> **Renumbering note (cross-tenant revision).** Phase 0018 is new: one
> north-bound route class that spans tenants, for a host's reads. It was raised
> by `hoplock/enterprise` (enterprise#19), because the instance operator's
> cross-tenant reporting its E11 assigns it (its 0013) cannot be mounted while
> every host route resolves exactly one tenant. Under `docs/PROTOCOL.md` §6 the
> queued prompts from the north-bound API on were renumbered — **0018→0019,
> 0019→0020, 0020→0021, 0021→0022, 0022→0023, 0023→0024** — and no implemented
> prompt moved.
>
> - **Fifth, for the reason the four before it are first.** It depends only on
>   merged phases (0011's credential model and route table, 0015's host routes),
>   and the Enterprise phase that needs it builds around the gap until it lands.
> - **After 0016 and 0017.** Enterprise needs both sooner: its 0003 and 0008 run
>   before its 0013. 0016 also adds `AccessSelf` to the same closed `Access` enum
>   and the same middleware, so this phase adds its class beside one that is
>   already there rather than one that is about to move.
> - **Before the north-bound API (0019).** That phase needs nothing from this
>   one and is the largest in the queue. And its rule that cross-tenant reads do
>   not exist on this surface is the one sentence of it this phase revises, so
>   0019 is built from the revised rule rather than reworded after it.
>
> Anything written before this revision resolves through the table below. That
> includes merged migrations, learnings and implemented request files, which
> are never edited, and `hoplock/enterprise`'s citations until its sync lands.

> **Renumbering note (queue-order revision).** Four phases sat at the end of
> the queue although each said to run early: tagged releases, the public server
> package, self-service grant requests and ending an external window, the four
> that `hoplock/enterprise` raised (enterprise#8, #11, #10 and #12). Each was
> given the lowest unused number and a header asking to be run first, but the
> default kickoff takes the lowest-numbered prompt, so that order held only if
> somebody remembered to start them by hand. Under `docs/PROTOCOL.md` §6 every
> queued prompt was renumbered into the order it runs in — **0023→0014,
> 0021→0015, 0020→0016, 0022→0017, 0014→0018, 0015→0019, 0016→0020,
> 0017→0021, 0019→0022, 0018→0023** — and no implemented prompt moved.
>
> - **0014 tagged releases** first: Enterprise's first phase cannot pin Control
>   (its E3) until a release exists, and every phase after it releases under its
>   rule.
> - **0015 public server package** next: until it lands Enterprise's binary
>   cannot start, and it moves `cmd/hoplock-control` and opens the route table
>   that 0016 and 0018 both edit.
> - **0016 self-service grant requests**, then **0017 ending an external
>   window**: each depends only on merged phases, and Enterprise's approval and
>   access-context phases build around them until they exist. 0016 goes first
>   because Enterprise needs it first, and 0017 numbers its migration after it.
> - **0018 north-bound API**: nothing before it depends on it, and everything
>   after it does.
> - **0019 instance identity** versions that API, and the **0020 console**
>   consumes it and renders the identity.
> - **0021 E2E topology** drives the API end to end, and **0022 post-quantum
>   posture** extends that topology once the listeners stop moving (0018,
>   0020).
> - **0023 one contract version** stays last, as the note at the end of this
>   section explains.
>
> Anything written before this revision resolves through the table below. That
> includes the merged migrations, whose comments cite the old numbers and can
> never be edited (§8). Where a prompt still says "if" a later phase "has
> merged", it guards a session that runs out of order; it does not state the
> order.

> **Renumbering note (multi-instance revision).** Phase 0015 is new: a
> deployment that can be *supervised* needs its own identity, a north-bound
> surface it can promise across versions, and a way to register outbound to
> something above it (M19). It sits after the north-bound API because it is that
> API's compatibility story, and before the console because the console renders
> a deployment's identity. Under `docs/PROTOCOL.md` §6 the queued prompts below
> it were renumbered — **0015→0016, 0016→0017, 0017→0018** — and nothing is
> implemented yet, so no frozen name moved. Anything written before this
> revision that hands work to "0015" means the console, now **0016**; to "0016"
> means the E2E topology, now **0017**.
>
> Tenancy (M18) added no phase. It is woven into 0003, 0005, 0006, 0010, 0011
> and 0014 instead, for exactly M12's reason: a dimension retrofitted into a
> populated store is a migration nobody wants to run, and one retrofitted into a
> compiled policy program is worse.
>
> This revision is **downstream-driven**: `hoplock/enterprise` needs both seams
> to build a multi-instance supervisory plane (its E14). Per
> `docs/CROSS-REPO-PROTOCOL.md` §2 it merges here first, and Enterprise
> describes it only afterwards. It reached this plan with no flow to carry it —
> which is one of the two cases `docs/CROSS-REPO-PROTOCOL.md` §3.2 now names,
> and why that section is a flow with an owner and a runnable kickoff rather
> than a rule ending in "tell the user". A request arriving here today follows
> §3.2 and `docs/KICKOFF.md`'s "Upstream request" block, and the phase that
> answers it owes a downstream sync **back** to the repository that asked (§5).
> That is what phase 0015 would owe `hoplock/enterprise` once it merges.

> **Renumbering note (privileged-access revision).** Phase 0013 is new: external
> access context (M16) has to exist before the north-bound API is built, because
> that surface exposes provider registration, scope bindings, and the reason a
> grant exists. Under `docs/PROTOCOL.md` §6 the queued prompts below it were
> renumbered — **0013→0014, 0014→0015, 0015→0016** — and nothing is implemented
> yet, so no frozen name moved. Anything written before this revision that hands
> work to "0013" means the north-bound API, now **0014**.
>
> This revision follows an upstream one in `hoplock/proxy` (decisions D13–D17
> there). Per `docs/CROSS-REPO-PROTOCOL.md` §2 it must not merge before that one
> does.

**What an old number resolves to.** The notes above are the record of *why* each
renumber happened. This table is the answer to "a document says 0014 — what is
that now?", already composed so that nobody resolves an old number by composing
notes by hand (`docs/PROTOCOL.md` §6). Rows are grouped by revision, **oldest
first**, and each row's result is composed through every revision below it.
Regenerate it in the PR that renumbers.

| Revision | Written as | Is now | Phase |
| --- | --- | --- | --- |
| privileged-access | 0013 | 0019 | `0019-northbound-api-and-policy-lifecycle` |
| privileged-access | 0014 | 0049 | `0049-console-shell` |
| privileged-access | 0015 | 0061 | `0061-e2e-topology-and-ci` |
| multi-instance | 0015 | 0049 | `0049-console-shell` |
| multi-instance | 0016 | 0061 | `0061-e2e-topology-and-ci` |
| multi-instance | 0017 | 0064 | `0064-single-contract-version` |
| queue-order | 0014 | 0019 | `0019-northbound-api-and-policy-lifecycle` |
| queue-order | 0015 | 0046 | `0046-instance-identity-and-supervisory-registration` |
| queue-order | 0016 | 0049 | `0049-console-shell` |
| queue-order | 0017 | 0061 | `0061-e2e-topology-and-ci` |
| queue-order | 0018 | 0064 | `0064-single-contract-version` |
| queue-order | 0019 | 0063 | `0063-post-quantum-posture` |
| queue-order | 0020 | 0016 | `0016-self-service-grant-requests` |
| queue-order | 0021 | 0015 | `0015-public-server-package-and-host-routes` |
| queue-order | 0022 | 0017 | `0017-ending-external-windows` |
| queue-order | 0023 | 0014 | `0014-tagged-releases` |
| cross-tenant | 0018 | 0019 | `0019-northbound-api-and-policy-lifecycle` |
| cross-tenant | 0019 | 0046 | `0046-instance-identity-and-supervisory-registration` |
| cross-tenant | 0020 | 0049 | `0049-console-shell` |
| cross-tenant | 0021 | 0061 | `0061-e2e-topology-and-ci` |
| cross-tenant | 0022 | 0063 | `0063-post-quantum-posture` |
| cross-tenant | 0023 | 0064 | `0064-single-contract-version` |
| session-audit | 0020 | 0046 | `0046-instance-identity-and-supervisory-registration` |
| session-audit | 0021 | 0049 | `0049-console-shell` |
| session-audit | 0022 | 0061 | `0061-e2e-topology-and-ci` |
| session-audit | 0023 | 0063 | `0063-post-quantum-posture` |
| session-audit | 0024 | 0064 | `0064-single-contract-version` |
| audit-findings | 0024 | 0046 | `0046-instance-identity-and-supervisory-registration` |
| audit-findings | 0025 | 0049 | `0049-console-shell` |
| audit-findings | 0026 | 0061 | `0061-e2e-topology-and-ci` |
| audit-findings | 0027 | 0063 | `0063-post-quantum-posture` |
| audit-findings | 0028 | 0064 | `0064-single-contract-version` |
| bounded-lists | 0026 | 0046 | `0046-instance-identity-and-supervisory-registration` |
| bounded-lists | 0027 | 0049 | `0049-console-shell` |
| bounded-lists | 0028 | 0061 | `0061-e2e-topology-and-ci` |
| bounded-lists | 0029 | 0063 | `0063-post-quantum-posture` |
| bounded-lists | 0030 | 0064 | `0064-single-contract-version` |
| ca-custody | 0030 | 0063 | `0063-post-quantum-posture` |
| ca-custody | 0031 | 0064 | `0064-single-contract-version` |
| host-namespace | 0027 | 0046 | `0046-instance-identity-and-supervisory-registration` |
| host-namespace | 0028 | 0049 | `0049-console-shell` |
| host-namespace | 0029 | 0061 | `0061-e2e-topology-and-ci` |
| host-namespace | 0030 | 0062 | `0062-ca-custody-through-the-key-store` |
| host-namespace | 0031 | 0063 | `0063-post-quantum-posture` |
| host-namespace | 0032 | 0064 | `0064-single-contract-version` |
| action-executor | 0028 | 0046 | `0046-instance-identity-and-supervisory-registration` |
| action-executor | 0029 | 0049 | `0049-console-shell` |
| action-executor | 0030 | 0061 | `0061-e2e-topology-and-ci` |
| action-executor | 0031 | 0062 | `0062-ca-custody-through-the-key-store` |
| action-executor | 0032 | 0063 | `0063-post-quantum-posture` |
| action-executor | 0033 | 0064 | `0064-single-contract-version` |
| archive-before-retention | 0025 | 0027 | `0027-shared-event-plane` |
| archive-before-retention | 0026 | 0028 | `0028-bounded-lists-audit-and-plan` |
| archive-before-retention | 0027 | 0038 | `0038-host-route-namespace` |
| archive-before-retention | 0028 | 0039 | `0039-action-executor-lock-and-quarantine` |
| archive-before-retention | 0029 | 0046 | `0046-instance-identity-and-supervisory-registration` |
| archive-before-retention | 0030 | 0049 | `0049-console-shell` |
| archive-before-retention | 0031 | 0061 | `0061-e2e-topology-and-ci` |
| archive-before-retention | 0032 | 0062 | `0062-ca-custody-through-the-key-store` |
| archive-before-retention | 0033 | 0063 | `0063-post-quantum-posture` |
| archive-before-retention | 0034 | 0064 | `0064-single-contract-version` |
| sink-delivery | 0026 | 0027 | `0027-shared-event-plane` |
| sink-delivery | 0027 | 0028 | `0028-bounded-lists-audit-and-plan` |
| sink-delivery | 0028 | 0038 | `0038-host-route-namespace` |
| sink-delivery | 0029 | 0039 | `0039-action-executor-lock-and-quarantine` |
| sink-delivery | 0030 | 0046 | `0046-instance-identity-and-supervisory-registration` |
| sink-delivery | 0031 | 0049 | `0049-console-shell` |
| sink-delivery | 0032 | 0061 | `0061-e2e-topology-and-ci` |
| sink-delivery | 0033 | 0062 | `0062-ca-custody-through-the-key-store` |
| sink-delivery | 0034 | 0063 | `0063-post-quantum-posture` |
| sink-delivery | 0035 | 0064 | `0064-single-contract-version` |
| identity-sync | 0031 | 0046 | `0046-instance-identity-and-supervisory-registration` |
| identity-sync | 0032 | 0049 | `0049-console-shell` |
| identity-sync | 0033 | 0061 | `0061-e2e-topology-and-ci` |
| identity-sync | 0034 | 0062 | `0062-ca-custody-through-the-key-store` |
| identity-sync | 0035 | 0063 | `0063-post-quantum-posture` |
| identity-sync | 0036 | 0064 | `0064-single-contract-version` |
| report-provider | 0032 | 0046 | `0046-instance-identity-and-supervisory-registration` |
| report-provider | 0033 | 0049 | `0049-console-shell` |
| report-provider | 0034 | 0061 | `0061-e2e-topology-and-ci` |
| report-provider | 0035 | 0062 | `0062-ca-custody-through-the-key-store` |
| report-provider | 0036 | 0063 | `0063-post-quantum-posture` |
| report-provider | 0037 | 0064 | `0064-single-contract-version` |
| bounded-lists-chunks | 0029 | 0038 | `0038-host-route-namespace` |
| bounded-lists-chunks | 0030 | 0039 | `0039-action-executor-lock-and-quarantine` |
| bounded-lists-chunks | 0031 | 0040 | `0040-identity-sync-and-deprovisioning` |
| bounded-lists-chunks | 0032 | 0044 | `0044-registered-reports-served` |
| bounded-lists-chunks | 0033 | 0046 | `0046-instance-identity-and-supervisory-registration` |
| bounded-lists-chunks | 0034 | 0049 | `0049-console-shell` |
| bounded-lists-chunks | 0035 | 0061 | `0061-e2e-topology-and-ci` |
| bounded-lists-chunks | 0036 | 0062 | `0062-ca-custody-through-the-key-store` |
| bounded-lists-chunks | 0037 | 0063 | `0063-post-quantum-posture` |
| bounded-lists-chunks | 0038 | 0064 | `0064-single-contract-version` |
| answer-names | 0042 | 0046 | `0046-instance-identity-and-supervisory-registration` |
| answer-names | 0043 | 0049 | `0049-console-shell` |
| answer-names | 0044 | 0061 | `0061-e2e-topology-and-ci` |
| answer-names | 0045 | 0062 | `0062-ca-custody-through-the-key-store` |
| answer-names | 0046 | 0063 | `0063-post-quantum-posture` |
| answer-names | 0047 | 0064 | `0064-single-contract-version` |
| confined-action | 0041 | 0044 | `0044-registered-reports-served` |
| confined-action | 0042 | 0045 | `0045-north-bound-answer-names` |
| confined-action | 0043 | 0046 | `0046-instance-identity-and-supervisory-registration` |
| confined-action | 0044 | 0049 | `0049-console-shell` |
| confined-action | 0045 | 0061 | `0061-e2e-topology-and-ci` |
| confined-action | 0046 | 0062 | `0062-ca-custody-through-the-key-store` |
| confined-action | 0047 | 0063 | `0063-post-quantum-posture` |
| confined-action | 0048 | 0064 | `0064-single-contract-version` |
| directory-source | 0042 | 0044 | `0044-registered-reports-served` |
| directory-source | 0043 | 0045 | `0045-north-bound-answer-names` |
| directory-source | 0044 | 0046 | `0046-instance-identity-and-supervisory-registration` |
| directory-source | 0045 | 0049 | `0049-console-shell` |
| directory-source | 0046 | 0061 | `0061-e2e-topology-and-ci` |
| directory-source | 0047 | 0062 | `0062-ca-custody-through-the-key-store` |
| directory-source | 0048 | 0063 | `0063-post-quantum-posture` |
| directory-source | 0049 | 0064 | `0064-single-contract-version` |
| group-scope | 0043 | 0044 | `0044-registered-reports-served` |
| group-scope | 0044 | 0045 | `0045-north-bound-answer-names` |
| group-scope | 0045 | 0046 | `0046-instance-identity-and-supervisory-registration` |
| group-scope | 0046 | 0049 | `0049-console-shell` |
| group-scope | 0047 | 0061 | `0061-e2e-topology-and-ci` |
| group-scope | 0048 | 0062 | `0062-ca-custody-through-the-key-store` |
| group-scope | 0049 | 0063 | `0063-post-quantum-posture` |
| group-scope | 0050 | 0064 | `0064-single-contract-version` |
| revoked-line | 0047 | 0049 | `0049-console-shell` |
| revoked-line | 0048 | 0061 | `0061-e2e-topology-and-ci` |
| revoked-line | 0049 | 0062 | `0062-ca-custody-through-the-key-store` |
| revoked-line | 0050 | 0063 | `0063-post-quantum-posture` |
| revoked-line | 0051 | 0064 | `0064-single-contract-version` |
| operator-attribution | 0048 | 0049 | `0049-console-shell` |
| operator-attribution | 0049 | 0061 | `0061-e2e-topology-and-ci` |
| operator-attribution | 0050 | 0062 | `0062-ca-custody-through-the-key-store` |
| operator-attribution | 0051 | 0063 | `0063-post-quantum-posture` |
| operator-attribution | 0052 | 0064 | `0064-single-contract-version` |
| console-split | 0050 | 0061 | `0061-e2e-topology-and-ci` |
| console-split | 0051 | 0062 | `0062-ca-custody-through-the-key-store` |
| console-split | 0052 | 0063 | `0063-post-quantum-posture` |
| console-split | 0053 | 0064 | `0064-single-contract-version` |
| console-look | 0052 | 0053 | `0053-console-policy` |
| console-look | 0053 | 0054 | `0054-console-inventory` |
| console-look | 0054 | 0055 | `0055-console-standing-denials-and-directory` |
| console-look | 0055 | 0056 | `0056-console-extensions-and-reports` |
| console-look | 0056 | 0057 | `0057-console-audit-gaps-and-retention` |
| console-look | 0057 | 0058 | `0058-console-algorithm-posture-and-runbook` |
| console-look | 0058 | 0060 | `0060-console-consistency-audit` |
| console-look | 0059 | 0061 | `0061-e2e-topology-and-ci` |
| console-look | 0060 | 0062 | `0062-ca-custody-through-the-key-store` |
| console-look | 0061 | 0063 | `0063-post-quantum-posture` |
| console-look | 0062 | 0064 | `0064-single-contract-version` |
| fleet-bar | 0059 | 0060 | `0060-console-consistency-audit` |
| fleet-bar | 0060 | 0061 | `0061-e2e-topology-and-ci` |
| fleet-bar | 0061 | 0062 | `0062-ca-custody-through-the-key-store` |
| fleet-bar | 0062 | 0063 | `0063-post-quantum-posture` |
| fleet-bar | 0063 | 0064 | `0064-single-contract-version` |
| registered-finding-line | 0067 | 0068 | `0068-console-visual-claim-mapping-editor` |
| registered-finding-line | 0068 | 0069 | `0069-host-console-handover` |
| registered-finding-line | 0069 | 0070 | `0070-retention-records-a-pass-that-deleted-nothing` |
| registered-finding-line | 0070 | 0071 | `0071-every-list-through-the-data-table` |
| registered-finding-line | 0071 | 0072 | `0072-e2e-scenarios-through-a-test-host` |
| asker-groups | 0077 | 0078 | `0078-approval-rules-in-policy` |

No implemented prompt has ever moved: every row above renumbered a queued prompt
only.

Ordering rationale worth keeping: the conformance harness (0002) comes second so
that every later phase has a red/green target it did not write itself; the
policy engine (0005) precedes every endpoint that uses it and is pure, so it can
be made correct before HTTP exists; the fleet graph (0006) precedes authorize
(0008) because a route is a path over it; and the north-bound surface (0019)
comes after the south-bound one is real, because simulation and explanation need
decision records to have been produced by something. The five phases
`hoplock/enterprise` raised (0014–0018) come before it, because each depends
only on merged phases and each unblocks Enterprise work; tagged releases first
of all, so that every phase after it reaches Enterprise as a release, and the
rest in the order Enterprise's own phases need them (the queue-order and
cross-tenant notes, above).

Prompts may add or re-order later phases; any prompt that introduces new queued
prompts MUST preserve the numbering invariants in `docs/PROTOCOL.md`.

> **On 0064 running last.** It was an audit, and an audit wants everything that
> could hold a version number to exist first. It found one constant already in
> one place and the document version beside it, the tiers 0019 built in the gate
> 0008 left for the next vocabulary, four fixtures and two store tests spelling
> a number, and a stored `contract_version` nothing on the wire had ever set.
> What it owned is the decision that a mismatch is a **loud refusal** rather
> than a thinned answer, and the documents that still described a mid-upgrade
> fleet. Its learnings say how each was settled.

---

## 11. Out of scope for the prototype

**Hoplock Enterprise's, by design (M15)** — approval workflows around grants,
SCIM and advanced enterprise IdP, long-term audit retention/archive and session
search, compliance reporting, SIEM export and SOAR actions, HSM/KMS,
high availability and clustering, air-gapped deployment, licensing,
enterprise support tooling, and the **packaged Qualys and BMC Helix access-context
integrations** (M16 — the seam and its declarative default are here, in 0013;
the vendor packaging is not). Each has a seam in `ext/` (0004); none has a
crippled placeholder here.

Genuinely out of scope for now:

- Editing the contract here (M1 — it is upstream, always).
- Multi-tenant **governance** — delegated administration, per-tenant
  entitlements, cross-tenant reporting. The *mechanism* is here (M18: tenancy
  resolved from the caller, per-tenant graph, program, chain and CA; M24: the
  cross-tenant read class a host's report is served from, its set resolved by
  the middleware); the governance on top of it — the reporting itself, and a
  person holding scope across tenants — is Enterprise's (its E11).
- The **supervisory plane** itself — the thing that manages many deployments.
  This repository makes a deployment identifiable and supervisable (M19) and
  ships the registration client as its real default; aggregating a fleet of
  deployments is Enterprise's (its E14).
- HA/multi-region deployment. The decision path scales out (M5), and the event
  stream is correct on several nodes (M25): its log, floor and subscription set
  are in the store, so a revocation or a `config_changed` reaches a proxy
  whichever node holds its stream, and a reconnect to any node replays. What a
  clustered deployment still needs is `ext.ClusterCoordinator` (0004): its
  elections for singletons (M19), and its bus for delivery inside a heartbeat
  rather than inside `events.sync_interval`. That is clustering, and it is
  Enterprise's (its E9); Control registers its single-node coordinator, so on
  its own it is a complete one-node product. HA of Postgres and multi-region
  are out of scope.
- Endpoint agents and device posture collection. The policy model has a slot for
  posture attributes; nothing here collects them.
- Long-term storage tiering of session recordings.
