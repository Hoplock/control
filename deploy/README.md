# Deploy: the end-to-end topology

A **real** Hoplock Proxy enforcing decisions from a **real** Hoplock Control,
over Postgres and real `sshd` targets, on Docker networks that make the
segmentation claims checkable (PLAN §9). The proxy repository proves it
enforces what a mock tells it; this repository proves it decides correctly in
isolation; only here do "decides" and "enforces" meet.

## Running it

```
make e2e        # build, up, run the suite, tear down
make e2e-up     # build and bring it up, and leave it running
go test -tags e2e -count=1 -v ./test/e2e/                           # the suite, against a live topology
go test -tags e2e -count=1 -v -run 'TestTopology/multi_hop' ./test/e2e/
make e2e-down   # stop it and delete everything it generated
```

The topology's own OIDC provider answers on `http://127.0.0.1:18090` while it
is up (`idp`, below).

You need Docker with the compose plugin, Go, `git`, `ssh-keygen` and `openssl`.
`deploy/build.sh` fetches the proxy at the pinned commit into `deploy/.proxy/`;
set `HOPLOCK_PROXY_SRC=<checkout>` to build from a checkout you already have
(CI does). The north-bound API is on `https://127.0.0.1:18081`, over the TLS
this server terminates itself (below), with the token
`ht.default.e2e-operator-secret`, which is how the suite reads this server's
side and how you debug a failure:

```
docker compose -f deploy/compose.yaml logs control proxy-edge proxy-relay
curl -s --cacert deploy/keys/tls_ca.pem -H 'Authorization: Bearer ht.default.e2e-operator-secret' \
  https://127.0.0.1:18081/api/v1/tenants/default/sessions/<sess-…>/decisions
```

Behind an egress proxy that refuses the Debian mirror, `E2E_BASE_IMAGE` names
another base for every image (each Dockerfile's `BASE_IMAGE`); CI uses the
default, `debian:stable-slim`.

## The nodes and networks

| Service | Role | Networks |
| --- | --- | --- |
| `postgres` | the store | `db` |
| `control-init` | migrates, seeds, prints the CA bundle, exits — migrations are an explicit step (PLAN §8) | `db` |
| `control` | this server: `test/e2e/host`, i.e. `hoplock-control` exactly, started as a host starts it (through `internal/daemon`, which `server.Main` forwards to); both listeners serve TLS of their own | `north`, `db`, `south-edge`, `south-zone` |
| `proxy-edge` | the proxy users reach; reaches `core` itself and accepts the relay registration | `south-edge`, `edge`, `core`, `relay` |
| `proxy-relay` | the protected zone's proxy: SSH bound to loopback, no published port, reached only over the registration it opens **outbound** (D11) | `south-zone`, `relay`, `zone` |
| `target` | three sshds (22, 2222, 2223), under the names `target`, `appliance`, `certified`, `ladder`, `restricted`, `cached`, `pq`, `pq-classical`, `pq-sntrup`, `classical`, `sntrup` | `core` |
| `target-zone` | the same image as `zone-host`, inside the protected zone | `zone` |
| `client` | the OpenSSH client every scenario runs | `edge` |
| `probe` | the client image, run by `wire_posture` for one TLS handshake at a time (`compose run --rm probe`); profile `probe`, so `make e2e-up` never starts it | `south-edge` |
| `idp` | the OIDC provider the console's connectors federate to (`test/e2e/idp`): discovery, keys and token endpoint at `http://idp:8090` for this server, its authorization endpoint on the host's `127.0.0.1:18090` for the suite, which is the browser; it signs in the people in `idp/users.json` by the login hint | `north` |
| `control-gate` | a reverse proxy in front of `control:8080` that passes every south-bound call through except the one opening a proxy's revocation stream (`test/e2e/gate`); profile `gate`, started and removed by `stream_unhealthy_no_hint` alone | `south-edge` |

Every network but `north` is `internal`. The client is not on `core`, so a
target is reachable only through a proxy; `proxy-edge` is not on `zone`, so a
session that reached `zone-host` went through `proxy-relay`; and the protected
zone shares nothing with the edge but `relay`. The `isolation` scenario asserts
each of these rather than inferring them from a session that worked.

A target is one sshd under several names because a route is selected by the
name the user types: each name is a target row (`control/seed.template.yaml`)
and one rule (`control/policy.yaml`). Its accounts: `root` with the management
key (`ephemeral-user`, D6), `netadmin` with the fleet key (`brokered-key`, D6a,
the appliance stand-in) and `causer`, which trusts this server's tenant CA
through `TrustedUserCAKeys` and has no key at all (`brokered-certificate`). The
CA bundle is what `hoplock-control ca show` printed at start-up, through the
`ca` volume. Its OpenSSH is 9.9 or later, so the default algorithm profile
reaches it (Hoplock/proxy#66) and its sshd on 22 offers `mlkem768x25519-sha256`.

The same host runs two more sshds with the same accounts and keys, differing
only in key exchange (`target/entrypoint.sh`): **2222** offers classical
exchanges only, and **2223** offers `sntrup761x25519-sha512@openssh.com` as its
only hybrid, as OpenSSH 9.0 to 9.8 do. The `pq*` names' routes carry
`algorithm_floor: pq-hybrid-kex` against 22, 2222 and 2223; `classical` and
`sntrup` reach 2222 and 2223 with no floor, so a floor's outage there is the
floor's alone.

## TLS on this server's listeners

Both listeners serve TLS from `control/control.yaml` (PLAN M29), with a
certificate `gen-material.sh` signs from a throwaway CA for `control` and
`127.0.0.1`; the CA's private half is deleted once it has signed. **South
requires** a hybrid post-quantum key exchange (`require_hybrid_kex: true`), so
every request a proxy makes in the run is a handshake that negotiated one;
**north prefers** one, so the suite sees `X25519MLKEM768` with a default client
and a classical-only client still served. The proxies trust the CA through
`SSL_CERT_FILE` (`compose.yaml`), which Go reads on Linux, so nothing on the
proxy is configured for it, and their `base_url` is `https://control:8080`.

## The test host's fakes, and how the suite drives them

`test/e2e/host` registers two fake extensions in its registry, as a host
registers its own (M15): an `ext.ActionHandler` (`hoplock/e2e-soar`) whose only
job is to call the executor its `Start` was handed, and an `ext.IdentitySync`
(`hoplock/e2e-directory`) whose only job is to call the sink its `Start` was
handed. The suite drives them through a **spool directory inside the control
container** (`/var/lib/hoplock-e2e/spool`): it runs the host binary's one
extra command there,

```
echo '{"action":{"kind":"lock_subject","action_id":"…","subject_id":"carol@e2e.example"}}' |
  docker compose -f deploy/compose.yaml exec -T control hoplock-control e2e-fake execute
```

which writes a request file, waits for the answer the running server's fake
writes beside it, and prints it (`{"result":…}` or `{"error_kind":…}`). The
other operations are `upsert_subject`, `upsert_group`, `deactivate_subject`
and `delete_group`, each the sink call of that name. The channel binds no
port, adds no route to either listener, is reachable only by whoever can exec
into the container, and exists only in this binary, built under the `e2e` tag.

## Seed and fixtures

`gen-material.sh` generates every key into `deploy/keys/` — the listeners'
TLS certificate and its CA among them — the tenant CA's
key-encryption key into `deploy/.env`, and renders `control/seed.yaml` from
`control/seed.template.yaml` — none of it committed. `seed` is the
database-direct bootstrap (0019): four subjects (`alice` sre, `bob` contractor,
`carol` sre for the lock scenario, `svc` automation), the targets, the fleet
graph with each proxy's chain identity, one south-bound token per proxy (M22),
one operator API token, and `control/policy.yaml`, one rule per scenario,
each saying which. `control/control.yaml` is the server's configuration;
`proxy/*.yaml` the proxies'. `control/connectors/*.json` are the two OIDC
connectors' documents (public clients: no secret), which the directory
scenarios write with `identity connector-put --directory-claim ext_id
--directory-source <corp|lab>` once the sync has provisioned that source.
`dave`, `erin` and `frank` are not in the seed: the sync provisions them, and
the scenario then registers each one's key (below, "What this topology cannot
prove").

Two scenarios restart a component under a second configuration, which they
write next to the first from it — `proxy/proxy-edge.e2e-*.yaml` — and select
with `E2E_PROXY_EDGE_CONFIG` (and `E2E_CONTROL_CONFIG` for this server) when
they recreate the service; `make e2e-down` deletes them.

## The scenarios (`test/e2e/`)

One ordered run, `TestTopology`, because some scenarios restart a component and
the uid assertion spans all of them.

| Scenario | What it proves |
| --- | --- |
| `isolation` | the network restrictions the multi-hop claim rests on |
| `direct_route` | exec and a shell; the decision record explains the allow; the session's output is replayable from the store |
| `multi_hop_relay` | the relay route with no inbound rule; the edge decided `nexthop`/`relay`, the inner proxy authorized for itself with `hop_trail: [proxy-edge]` and was answered with the user's identity; both legs in the audit trail |
| `denied_and_explained` | the vague message to the user, the exact rule to the operator through `explain` (M4) |
| `outage_is_not_a_deny` | a stopped server is an outage with a session id, never "access denied" (M11) |
| `policy_axes` | `sftp` refused beside a shell; one tunnel permitted, another refused; `tcpip-forward` refused with no listener |
| `filtering_tiers` | filtered exec's honest limit (`sh -c` walks past it), restricted exec refusing the same wrapper, each record naming its tier |
| `credential_methods` | `ephemeral-user` creates and removes the account; `brokered-key` changes nothing |
| `uid_floor_survives_restarts` | the uid is strictly higher after a proxy restart, and after a server restart (0007) |
| `brokered_certificate` | a certificate minted per session, its serial on the record resolving to the row, two serials under one cached decision |
| `failed_issuance_is_an_outage` | a cached ladder with this server stopped: an outage, and no `brokered-key` session |
| `revocation` | an operator kills a live session and the user is told why; an invalidated cache is re-decided |
| `jit_grant` | denied, granted, allowed — with the grant on the showcase row — then denied again at expiry (M10) |
| `audit` | the showcase join; the provisioning record's names; the negotiated record and its by-value query; both target observations |
| `declared_algorithm_profiles` | the recorded declaration names every contract profile, every axis non-empty (Hoplock/proxy#72) |
| `wire_posture` | north negotiates `X25519MLKEM768` (from `ConnectionState.CurveID`), still serves a classical-only client, and answers no plaintext; south negotiates `X25519MLKEM768` with the probe and refuses an `X25519`-only handshake, logging why; each listener's start-up line states its posture (M29) |
| `algorithm_floor` | `pq-hybrid-kex` met on the default sshd, the stored negotiated record naming `mlkem768x25519-sha256` beside the floor; an outage, never a deny, with `target.algorithm_policy_unmet` (`key_exchange`, cause `floor`) and nothing provisioned, against the classical sshd and the `sntrup761`-only one; no floor connects to both on `curve25519-sha256`; each sshd's key-exchange observation stored by host and port, beside the host's rungs (Hoplock/proxy#69) |
| `inbound_action` | the handler's `kill_session` ends carol's real session with its `ReasonText` on her terminal, and with Control's words when it gives none; `lock_subject` ends the session she still held and refuses the next with the vague message, `explain` naming `subject_locked`, `action-handler:hoplock/e2e-soar`, the action id and the external reference; `unlock_subject` lets her back in; each act recorded with the handler as actor (0039, M28) |
| `directory_deprovisions` | the sync provisions dave ahead of any login; he holds a real session and a console session through the connector tied to his directory; `DeactivateSubject` ends the session with Control's words, never the directory's code, refuses the next with the vague message (`explain`: `subject_deactivated`, `identity-sync:hoplock/e2e-directory`, the source), stops the console session and refuses a new login `federation.subject_deactivated`; the deactivation and its revocations recorded with the sync as actor (0040, M28) |
| `two_directories` | one `ExternalID` in two sources is two subjects, each reached by a console login through its own source's connector; deactivating one ends that person's session and leaves the other's open and authorizing; each gets its own directory's `admins` and both the shared group; scoping the shared entry to one directory, with no directory call after it, waits for `stale_directory_subjects` to reach zero and is refused through the proxy, with `operator.claim_mapping.applied` recorded and the decision's subject carrying `directory_source` (0042, 0043) |
| `uid_lease_refused` | with the uid range exhausted, `ephemeral-user` is an outage with a session id after an allow, never "access denied"; `brokered-key` beside it succeeds; once the range is back the next uid is above every earlier one (M11) |
| `fleet_config_round_trip` | a live setting reported `applied`; a startup-only one `pending_restart` naming it, not caught up, then `applied` after a restart; a document published while the proxy was stopped fetched on its next stream connect; a session mid-rollout succeeds (proxy D18) |
| `stream_unhealthy_no_hint` | with only proxy-edge's event stream broken, no decision carries a hint and every connection is an outage, never a deny; with the stream back the hint is back (M9, M11; and see below) |
| `no_uid_issued_twice` | every uid the run produced, strictly increasing per target |
| `nothing_leaked` | no ephemeral account or home survives; the standing accounts are byte-identical |
| `no_refused_gap` | no `logging.gap` with `gap_cause: refused`: nothing the real proxy emitted was refused |
| `audit_chain_verifies` | `audit-verify` over every stream after the run |

Three things the phase-0072 rows prove differently from how their claims were
first written, each because the real proxy or this server does something else:

- **The uid range is exhausted from the proxy's side.** The real proxy states
  its own range on every lease (2000000–2999999 when its file names none), and
  a stated range overrides this server's `uids.range_*`, so a narrower
  configuration of this server changes nothing a real proxy sees.
  `uid_lease_refused` recreates proxy-edge with a range topped at the last uid
  issued.
- **A startup-only setting is published at a value the proxy does not run.**
  The real proxy reports one equal to its running value `applied`, since
  nothing needs a restart; so `fleet_config_round_trip` publishes
  `logging.batch_size: 16` against a bootstrap of 8, as the proxy's own
  scenario does, and its last step (the empty document, fetched on reconnect)
  puts the bootstrap values back.
- **A proxy with no stream is not decided without a hint; it is not decided.**
  Below.

## The proxy pin

`deploy/PROXY_REVISION` names the proxy commit the topology builds. It is not
`contract/UPSTREAM`, which pins the document this server implements, but
`deploy/build.sh` refuses a pair whose `api/control.yaml` differ, so a failure
is attributable to one side. **Moving the pin:** put the new commit in the file,
run `make e2e`, and commit the pin with whatever the suite needed, in one PR. A
pin past a contract change needs the re-vendor first (`make contract-sync`).

## What this topology cannot prove

- **A relay registration's liveness.** The contract has carried a report of
  the registrations a proxy holds since Hoplock/proxy#83 (4.8.0). This server
  does not serve it yet, and the vendored contract and the pinned proxy both
  predate it. So the seed writes the one registration, and
  `fleet.relay_registration_ttl` is a year. A registration that drops is
  invisible to routing until that TTL. Until this server serves the report, a
  real deployment has no way to keep a registration believed at all. Phase
  0074 serves the report and retires this bullet, the seed row and the TTL.
- **A directory-provisioned person's SSH key.** Nothing in Control gives a
  subject the sync provisioned a key: `subject_keys` has one writer, `seed`,
  which upserts the subject row too and would overwrite what the directory
  wrote. The directory scenarios write each person's key into the store as
  `seed` does, once the sync has provisioned them. In a real deployment such a
  person can sign in to the console and cannot open a session.
- **A proxy decided without a hint.** PLAN §5.4 says a proxy whose event
  stream is unhealthy is answered without a cache hint. But a proxy is live
  only while it holds its stream — the contract has no proxy heartbeat, so
  `fleet.Registry.Heartbeat` has no production caller — and the router refuses
  an entry proxy that is not live (`entry-not-live`). So with its stream down
  every authorize from it is an outage, and `stream_unhealthy_no_hint` proves
  the invariant that survives (no hint, never a deny), not that every
  connection is re-decided.
- **Which session a chain leg belongs to.** The inner proxy mints its own
  session id for its leg; `explain` on the id the user quotes shows the edge
  leg only, and the inner leg is found by subject, target and time.
- **Multi-node event fan-out, HA, external anchoring of the audit chain,
  device posture, real scale and geography.** One node, one region, one
  Postgres, an audit chain anchored nowhere. These are the known gaps that seed
  the next prompts (PLAN §11).
