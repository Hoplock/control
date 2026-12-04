# The north-bound API and registration protocol versions

The north-bound API (`/api/v1/…`) is a compatibility promise (PLAN **M19**). A
supervisor consumes many deployments at many releases, so the surface carries a
version of its own and says which one each answer is in. The supervisory
registration, the one connection a supervised deployment holds open to its
supervisor, carries a number of its own for its lines. This file is the
promise for both: the north-bound API first, then the registration protocol.
The code is `internal/httpapi/north/apiversion.go` and
`internal/instance/register.go`.

## Four numbers, none of which is another

| Number | What it versions | Where |
| --- | --- | --- |
| the module release, `vMAJOR.MINOR.PATCH` | the software (M23) | `GET …/instance` → `versions.software` |
| the contract's `info.version` | the proxy contract this build vendors (M1) | `versions.contract` |
| **the north-bound API version**, an integer | this surface | `Hoplock-Api-Version`, `versions.north_api` |
| **the registration protocol version**, an integer | the supervisory registration's lines, both ways | `hello`'s `protocol`, never `GET …/instance` |

A release can move any of them without the others. `policy_version` is a fifth,
and it is the proxy's (§4).

## Negotiation

- A client declares the version it reads: `Hoplock-Api-Version: N`.
- A client that declares nothing is served the **current** version. Only a
  client that ships with the API it calls should rely on that — Control's own
  console and `policyctl`, built from the same release as the server they
  call. **Every other client declares**, always.
- **A host's screens declare.** Each is written against one release of
  Control and served by whichever release its host pins (M15), so a pin bump
  that moved the version would change the answers under every one of them at
  once, with nothing to say so. A screen declares the version each call reads,
  per call, through the kit's `Call.apiVersion` (`ui/src/api/client.ts`, from
  `v0.62.0`): on Control's routes, on the host's own under
  `/api/v1/hosts/<host>/`, and for a file the API streams. A host's routes are
  negotiated by the same middleware as Control's, so a version outside the
  range is the same `400 api_version_unsupported` there, before the host's
  handler runs. The number versions what Control writes on that route — its
  envelope and its refusals — and never the host's own answer body.
- Every answer carries `Hoplock-Api-Version` naming the version it was served
  in.
- A declared version the server does not answer in — older than
  `versions.north_api_min`, newer than `versions.north_api`, or not a number —
  is `400 api_version_unsupported`, with `parameters.min` and `parameters.max`.
  The server never guesses.
- An answer the server cannot express in the declared version is `500
  api_version_unexpressible` with a correlation id: never a thinned body, and
  never a `401` (M11).

## What "additive" means

A change is **additive** when a client of the previous version is served exactly
what it was served before. Concretely:

- **A new member** of an answer, with a **documented absent value**, is
  additive. Its view field carries `since:"N"`. A client declaring an older
  version is not sent it while it holds its absent value — Go's zero value is
  the absent value on this surface — and is answered `500
  api_version_unexpressible` when it holds anything else, because leaving it
  out would tell that client something false. (This is the south-bound rule:
  a restriction an old reader cannot see is not silently dropped.)
- **An existing member set in more cases, with the meaning it always had,**
  moves nothing: a client of every served version already reads it, and it
  tells that client nothing it did not already mean. A publish-time
  finding's `line` is the example (0067, `v0.54.0`): Control's own findings
  have carried it since `1`, and a registered validator's finding about a
  rule now carries it too, still the line of the rule `rule` names. A member
  whose presence or absence comes to mean something else is a changed
  meaning (below), never this.
- **A new route** is additive. An older client does not call it.
- **A new request header** is additive, like a new route: an older client does
  not send it, and is served exactly as before. It still moves the version, so
  that a client can tell from `versions.north_api` whether a deployment honours
  it. Without that, a header sent to a deployment that predates it is ignored
  as any unknown header is, and nothing says so.
- **A record's `attributes` is an open map, and its keys are not members.** An
  audit record's `attributes` (the contract's `LogRecord.attributes`,
  `additionalProperties: string`) holds its writer's keys: the proxy's under
  the contract, which moves on its own version (M1), or this server's for its
  own records. So:
  - a reader skips a key it does not know, and refuses none;
  - a new key moves nothing, here or anywhere else, and is never a `since`
    member: an older client is served a record carrying it as it stands, never
    `500 api_version_unexpressible`;
  - a key whose meaning changes is a changed meaning (below).

  This is the registration protocol's skip rule, applied to one map.
- **A new error code**, or **a new value of a closed set** (a health state, a
  reason code, an event kind), moves the version: a client written against a
  closed set may refuse a value it does not know.
- **A changed meaning is never additive**, whatever it does to the JSON: the
  same member saying something different, a list in another order, a cursor
  that does not continue. It moves the version **and** raises
  `north_api_min` once the deprecation window has passed.
- **An answer reshaped for the newer version, and still given in its old
  shape to an older client, is additive.** A code split in two, a parameter
  that was prose replaced by typed ones: when the server answers a client of
  the older version exactly as it answered before, that client sees no
  change, so the version moves and `north_api_min` does not. The older shape
  is then kept for as long as that version is served. Version `8` is the
  first such change (policy's refusals, `policycodes.go`).

Every change that moves the version moves it by one, and the release that does it
says so in `CHANGELOG.md`.

## The acting operator: `Hoplock-Acting-Operator`

A supervisor holds one credential per deployment it supervises (M19), and its
plane acts through it for many people. So a supervisor's call may name the
supervising operator it acts for, and the deployment records that name, as the
supervisor's word, on every audit record the call writes. Since version `2`.

- **Who may send it.** A caller whose principal is a supervisor's (`sup-…`,
  minted by `identity token-issue --supervisor`). From any other caller — an
  ordinary token, a session, or nobody, on an anonymous route — it is `400
  invalid_request` with `{"field": "Hoplock-Acting-Operator", "problem":
  "not_supervisor"}`. An ordinary credential cannot put a name in a record.
- **The encoding.** The value is the name's UTF-8, with every octet outside
  printable ASCII, and `%` itself, percent-encoded (RFC 3986 §2.1): `José` is
  `Jos%C3%A9`, and `100%` is `100%25`. Printable ASCII other than `%` may be
  sent as it is. A raw octet outside printable ASCII is not a value this
  header can carry.
- **The checks**, on the decoded name: valid UTF-8; 1 to 128 characters
  (runes); every character printable (Go's `unicode.IsPrint`: letters, marks,
  numbers, punctuation, symbols and the ASCII space — no control or format
  character, so a bidirectional override is refused); no leading or trailing
  space. Over 128 is `problem: "too_long"` with `limit: "128"`. Anything else
  wrong — a value that does not decode, an empty one, one sent twice — is
  `problem: "invalid"`.
- **When.** After the credential is authenticated and before anything the
  request could change: a bad credential is `401` whatever the header says, and
  a refused header changes nothing and records nothing.
- **What is recorded.** The name, decoded and exactly as sent (no case
  folding, no normalisation, no trimming), as `acting_operator` in the
  `attributes` of every audit record the call writes, beside `principal_id`.
  It is inside the hashed body, so it is as tamper-evident as the principal,
  and every reader of the record sees it: `GET …/audit/records`, a sink, the
  archive. Records written later by work the call started (a claim mapping's
  `operator.claim_mapping.applied`, a sink's delivery) are not the call's, and
  carry no name. The access log line (`northbound_request`) and
  `northbound_refused` carry it beside `principal_id`.
- **What it is.** The supervisor's assertion, not this server's verification.
  What was verified is the `sup-` principal, and nothing about it changes. The
  name is never a principal, a subject (`actor_subject`) or the record's
  `subject`; it is never on a row (a grant's `created_by`, a standing
  denial's actor, a binding's `updated_by`); it is never a filter; and nothing
  — RBAC, tenant resolution, the decision path — reads it. **It changes no
  answer**: the same call returns the same status and body with or without it.
- **At any declared version.** It is honoured whatever version a call
  declares, since it changes no answer. A client that relies on it reads
  `versions.north_api` first: at `2` or later the name is recorded, and at `1`
  (`v0.33.0`, `v0.34.0`) the header is ignored and the act is recorded with no
  name — so a client sends none to such a deployment, and says that it cannot
  record who acted.

## The bounded-list shape is promised list by list

Every list answers `{<list>, truncated, next}` and takes `?limit=` and `?after=`
(M26). That shape, each list's order and the continuity of its cursor are part
of the version: a client paging a list at version N pages it the same way at
N+1.

## Deprecation window

When a version stops being served (`north_api_min` rises past it):

1. The release that introduces its successor names, in `CHANGELOG.md`, every
   change a client of the old version must make.
2. The old version is served for **at least two further MINOR releases and at
   least 180 days** after the release that superseded it, whichever is later.
3. The release that stops serving it lists that under `### Breaking`.

A client learns the range from `GET …/instance` (`versions.north_api`,
`versions.north_api_min`) and from any `api_version_unsupported` answer, never
by breaking.

## History

| Version | First served in | What it is |
| --- | --- | --- |
| 1 | `v0.33.0` | the surface as it stood at 0046: every route and member until then, plus `…/instance`, `…/instance/health` and `…/instance/supervisors` |
| 2 | `v0.35.0` | the `Hoplock-Acting-Operator` request header, from a supervisor alone, with the problems `not_supervisor`, `invalid` and `too_long` on `invalid_request`; and the `acting_operator` attribute it writes on every record the call writes. No member, route or code is added, and `north_api_min` stays `1`: a client of `1` is served exactly as before, records carrying `acting_operator` included |
| 3 | `v0.38.0` | `GET …/audit/records/{record}/capture`, one record's session capture for replay (`record_id`, `session_id`, `capture_bytes`, `capture_sha256`, `retained`, and `payload` in base64 unless `retained`), audit:read; and the `principal` query parameter on `GET …/audit/records`, the records naming that principal as their actor (`attributes.principal_id`), which the list's cursor binds. No member of an existing answer and no code is added, and `north_api_min` stays `1`: a client of `1` or `2` is served exactly as before |
| 4 | `v0.41.0` | `GET …/groups`, every group name in the tenant — on a subject's groups, as a role binding's holder, or as a group record — once, by name, each with `member_count`, `roles` and, where a record exists, `record` (M26, paged); and `GET …/groups/{group}`, one of them, `404 not_found` for a name the tenant does not hold; both identity:read. The `group` query parameter on `GET …/subjects`, a group's members; and `role`, `subject` and `group` on `GET …/role-bindings`, one role's holders or what one holder holds directly (`400 invalid_request` with `{field: role, problem: invalid}` for a role this build does not define, and `{field: group, problem: at_most_one_of_subject_or_group}` for both holders); each list's cursor binds its filters. No member of an existing answer and no code is added, and `north_api_min` stays `1`: a client of `1` to `3` is served exactly as before |
| 5 | `v0.42.0` | `group_map` on `GET …/identity/claim-mapping` (`since:"5"`, the first member added after version 1): the document's group entries in its order, each `{external, group, directories}`, `directories` absent on an unscoped entry, and `group_map` absent when the mapping maps no group. A client of `1` to `4` reading a mapping with no group entry is served exactly as before; one reading a mapping that has any is answered `500 api_version_unexpressible`, never a thinned body, because the entries say which directory each serves and an answer without them would not. And the `record` query parameter on `GET …/subjects`, whose one value, `missing`, lists the ids a lock or the directory's deactivation holds with no subject row (a lock that outlived its subject, a deactivation ahead of its create), each answered as `GET …/subjects/{subject}` answers it with `record_missing` set, by id (M26), its cursor binding the filter; another value is `400 invalid_request {field: record, problem: invalid}`, and `group` beside it `{field: record, problem: at_most_one_of_group_or_record}`. No route and no code is added, and `north_api_min` stays `1` |
| 6 | `v0.49.0` | two codes on the certificate-authority routes, both `503` and never `401`, each with the parameters `ca_key_id`, `key_ref` (the key's name in the key store) and `key_store` (the store asked): `ca_key_not_held` on `GET …/ca` when the deployment's key store answers it does not hold the tenant's active CA key, or holds a different key under its name — `POST …/ca/rotate` is the way out and still answers; and `ca_key_store_unavailable` on `GET …/ca` and `POST …/ca/rotate` when the key store could not be asked. And `extension_point` (`KeyStore`) beside `config_key` on `ca_not_configured`, which a registered key store now answers as well as the key-encryption key. No route and no member of an answer is added, and `north_api_min` stays `1`: a client of `1` to `5` is served these codes as they stand, which is why they move the version |
| 7 | `v0.51.0` | what names a proxy of the wrong contract build (0064). This server serves one policy vocabulary, so a proxy that last declared any other has every authorize request refused, and three things now say so: `contract_version_unsupported` on a proxy in `GET …/proxies` (`since:"7"`, `true` when the proxy's `contract_version` is a vocabulary this server does not serve, absent otherwise — a proxy that has declared nothing included); `contract_version_unsupported` in a tenant's fleet `summary` on `GET …/instance/health` (`since:"7"`, how many enrolled proxies, absent at zero); and the health reason `proxies_contract_unsupported`, with `tenant` and `count`, which makes that tenant's fleet `degraded`. The publish-time report gains Control's finding `satisfiability.contract_version_unsupported`, a warning naming each such proxy. `contract_version` itself now carries what each proxy last declared on `/v1/authorize`, which no route set before. A client of `1` to `6` reading a fleet with no such proxy is served exactly as before; one reading a proxy or a summary that holds a non-zero value is answered `500 api_version_unexpressible`, never a body that leaves it out, because that body would call a refused proxy healthy. No route is added, and `north_api_min` stays `1` |
| 8 | `v0.52.0` | every policy refusal as a code and typed parameters, never prose (0065): the compiler's rejections with no `detail` — `policy.document_malformed` carries `problem`, valid YAML outside the schema has six codes of its own (`policy.key_unknown`, `policy.key_duplicate`, `policy.value_wrong_type`, `policy.value_unknown`, `policy.duration_malformed`, `match.invalid_time_window`), `route.filter_rule_invalid` and `route.restricted_command_invalid` carry `field`, three restricted-exec codes are added, and `obligation.contradicts_route` carries `field` with `obligation.approvers_unexpected` beside it; `code` and `parameters` on an unreplayable record (`since:"8"`, six `unreplayable.*` causes); a refused simulation's `{field, problem}` with the problems `nothing_asked` and `not_in_vocabulary` beside access's; and a candidate diff that does not parse answered with its `rejections` and `digest`. A client of `1` to `7` is served each exactly as before — the earlier codes with their prose `detail`, an unreplayable record's `reason` alone, `{field: body, problem: invalid, reason}`, and `{reason}` (`internal/httpapi/north/policycodes.go`) — so nothing is unexpressible to it, no route is added, and `north_api_min` stays `1` |
| 9 | `v0.55.0` | the claim mapping editor's two reads (0068), both identity:read and neither storing nor recording anything. `POST …/identity/claim-mapping/validate`, a dry run of a document: body `{document, samples?}`, each sample `{claims: {name: value}, groups: [name], directory_source?}` or `{subject}` alone — a provisioned directory identity, mapped from what its directory last wrote as the recalculation would map it, answered to identity:write only (`403 forbidden` with `permission: identity:write` otherwise, and `{field: samples[i].subject, problem: invalid}` for one beside anything else or no directory provisioned) — at most 16 (`400 invalid_request {field: samples, problem: too_many, limit: "16"}`, and `{field: samples[i].directory_source, problem: invalid}` for a source outside its pattern); a document the `PUT` refuses is refused exactly as the `PUT` refuses it (`400 invalid_request`, `{field: document, problem: required}` or `{field: document, problem: invalid, rejections}`), and one that parses is answered `{digest, attributes, groups, directories, require_directories, group_map, samples}` — the read's members as the read would answer them for that document, `group_map` always present (`[]` when it maps no group), and each sample `{attributes: {name: value}, groups: [name], directory_source?}` as the mapping's own code maps it (`directory_source` the door it was mapped through, absent for a sign-in), a sign-in's groups under `groups.claim` and a sample naming a directory as that directory's identity. And `GET …/identity/directories`, every directory source that has written a link or a group in the tenant, once, by source, each `{source, linked, deactivated}` (the identities it has provisioned, and the deactivated ones among them; M26, paged, its cursor binding no filter). No member of an existing answer and no code is added, and `north_api_min` stays `1`: a client of `1` to `8` is served exactly as before |

## The registration protocol

The supervisory registration is one `POST` to the supervisor whose request and
response bodies are both newline-delimited JSON (M19). The comment at the head
of `internal/instance/register.go` lists every line, and the version it
arrived in.

- **What it versions:** the lines of one registration, in both directions:
  which kinds can arrive, and the members each carries. The `data` of
  `hello`, `resync` and `report` is the north-bound views, at the north-bound
  version `hello`'s identity names (`versions.north_api`), so it moves with
  that number and not this one.
- **Carried, not negotiated.** `hello`'s `protocol` is the version this
  deployment speaks. It is informational: nothing negotiates it, no line says
  which version the supervisor reads, and the deployment sends every line its
  version has. A supervisor reads it to know which lines can arrive.
- **The skip rule.** A supervisor skips a line of a kind it does not
  recognise, and a member it does not recognise on a line it does, and never
  refuses either. The deployment keeps the same rule inbound: a supervisor line
  of a kind it does not act on is logged and ignored. This is what lets a
  supervisor written against version N read a deployment at N+1.
- **What moves it:** a new line kind, or a new member on a line, in either
  direction. Each moves it by one, so `hello` keeps saying what can arrive.
  The north-bound version, the contract version and the module release do not
  move with it, and it does not move with them.
- **What it does not cover:** a changed meaning of an existing line or member.
  Skipping cannot make that safe: it would need the supervisor to say which
  version it reads, and nothing does. The phase that first needs such a change
  designs that negotiation; none is planned.

### Registration protocol history

| Version | First sent in | What it adds |
| --- | --- | --- |
| 1 | `v0.33.0` | the registration as 0046 built it. Out: `hello`, `resync`, the feed's events, `report`, `heartbeat`. In: `resume`, `heartbeat`, `rereport` |
| 2 | `v0.34.0` | out, `revoked`: `{"kind":"revoked","id":…,"at":…}`, the last line of a registration whose deployment's operator revoked it locally (`supervision revoke`). `id` is a heartbeat's (`evt-<epoch>-<seq>.<line>`): it names a position without taking one, and is never logged in the feed or replayed. `at` is the instant the deployment records, the first one if it was revoked again; there is no `by`. The request body then ends cleanly, within one heartbeat of the check that saw the revocation, and a supervisor that does not take the line within it loses the connection at that bound. It is sent for nothing else, so a connection that ends without it says nothing about why, and a deployment revoked while not connected sends nothing. A deployment whose `hello` says `1` never sends it |
