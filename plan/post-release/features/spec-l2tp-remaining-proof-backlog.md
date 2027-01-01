# Spec: l2tp-remaining-proof-backlog

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | tooling |
| Priority | P3 |
| Subsystem | subscriber |
| Release reason | L2TP and PPPoE ship Experimental in the first release under the owner's scope rule, so this is post-release work. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-30 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Own the four remaining validation items carried over when `spec-finish-l2tp` closed (2026-11-23) after completing AC-2 (`l2tp-many-sessions-kl2tpd`) and AC-3 (`ppp-code-reject-xl2tpd` FF 03 proof for `RFC1661-6.6-1` and `RFC1661-6.6-2`).

Items homed here (zero items dropped; all other legacy `spec-finish-l2tp` items were verified either already completed on `main` or owned by `plan/release/fixes/spec-lifecycle-invariants.md`):

1. **Native netns L2TP-PPP release-proof run (L44):** Execute and record a release-proof run of `./le test deployment l2tp-ppp` (native Linux netns xl2tpd/pppd LAC + FRR lab) on a host/guest with `/dev/ppp` and `CONFIG_PPPOL2TP`. (Note: the Docker lab `docker-l2tp-ppp` has already run and passed on Linux 7.3; this item tracks the native netns target specifically.)
2. **accel-ppp LCP-Opened + MTU `.ci` (L162):** Add a functional/interop test exercising Ze LNS LCP-Opened and MTU negotiation against an `accel-ppp` L2TP LAC peer (requires `/dev/ppp` + root + `accel-ppp`). Note from the 2026-11-15 peer-source read in `spec-finish-l2tp`: `accel-ppp` LAC mode authenticates and assigns in PPP without completing full IPCP against Ze, so re-read the pinned `accel-ppp` source before writing assertions.
3. **offline-show-tunnels `.ci` (L194):** Add a `.ci` functional test exercising the `ze l2tp show tunnels` SSH client credentials round-trip (including `--user`/`-u` and `forwardToDaemon` in `internal/component/l2tp/cli/show.go`, complementing `test/plugin/l2tp-tunnels-show.ci` which queries the daemon through an external TLS plugin).
4. **PPPoE-at-scale interop (from `spec-finish-l2tp` scale item):** Add a many-sessions PPPoE interop scenario driving `pppd` 2.5.5's `pppoe` plugin (one `pppd` per session on its own macvlan, reusing the maintained LAC image), verifying distinct addresses, routes, traffic, and targeted teardown. Read `pppd/plugins/pppoe/discovery.c` at pppd 2.5.5 before designing assertions.

Two product defects added on 2026-12-29, found by reading the code and not reproduced yet (rows in `plan/journal/replacement-written-before-it-is-validated.md` and `plan/journal/validated-value-discarded-by-its-caller.md`):

5. **Any sender can move a tunnel's peer address:** `handle` (`internal/component/l2tp/reactor.go`) takes the source of any control datagram that names a known local tunnel ID as the tunnel's peer address, before the sequence numbers are checked. Tunnel IDs count up from the listener port, so they are easy to guess. The code comments call this a tolerance of a peer behind a NAT that rebinds; the design decides what of that tolerance stays.
6. **A dialed tunnel accepts any protocol version:** `handleSCCRP` (`internal/component/l2tp/tunnel_initiator.go`) never reads the Protocol Version that `parseSCCRP` decoded.

Three items added on 2026-12-30 from the RFC summary review (`plan/release/validation/spec-rfc-summary-review.md`):

7. **A PPPoE session cannot run on IPv6 alone:** an access concentrator that rejects IPCP before it first opens, or during an LCP restart, ends the client's whole session, even with IPv6CP open (`negotiateIPCP` in `internal/component/l2tp/pppoeclient/session.go`, `negotiatePhases` in `phases.go`). A session that is already connected keeps IPv6 (`protocolRejected`, `ipcp_independent.go`). RFC 7084 Section 4.2 WLL-3 says the NCPs "MUST be treated as independent of each other and start and terminate independently", and `RFC7084-4.2-10` is judged weak for this. `docs/architecture/l2tp/cpe-1-pppoe-client.md` states today's behavior and changes with the fix.
8. **No functional test of a refused MS-CHAPv2 login:** unit tests alone cover the Failure packet a subscriber receives.
9. **No functional test of a required encryption policy:** an Access-Accept whose MS-MPPE-Encryption-Policy is 2 refuses the login (`internal/component/l2tp/plugins/authradius/encryption_policy.go`), and unit tests alone cover it.

Three items added on 2027-01-01 from `spec-rfc-evidence-strength-2-revert-upgrade-burndown`, read in the code and not run:

10. **The PPPoE client has no Max-Terminate:** `closeIdleLCP` (`internal/component/l2tp/pppoeclient/ipcp_independent.go`) and `openedLCP.terminate` (`lcp_opened.go`) each send one LCP Terminate-Request and wait for no answer, and the client has no `max-terminate` setting. RFC 1661 Section 4.6: "Max-Terminate MUST be configurable". `RFC1661-4.6-2` is judged weak for the client alone, and its row owes a `{partial}` annotation until the fix.
11. **The IPCP Configure-Nak returns acceptable options:** `buildNakOrReject` (`internal/component/l2tp/ppp/ncp.go`) writes Ze's DNS servers into every Nak, so a request with a bad address and correct DNS options gets the DNS options back too. RFC 1661 Section 5.3: "All acceptable Configuration Options are filtered out of the Configure-Nak". The values sent are correct.
12. **The PPPoE client's IPCP Restart timer is fixed:** `ipcpRestartInterval` (`internal/component/l2tp/pppoeclient/session.go`) is a constant of 3 seconds.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`, `ai/doors/access-security.md`, `ai/doors/le-tooling.md`
- [ ] `docs/labs/l2tp-interop.md` - existing L2TP Docker lab scenarios and peers
- [ ] `docs/architecture/testing/interop.md` - interop suite registration and kernel capabilities

### Source files
- [ ] `internal/le/test/deployment/actions.go` - `l2tp-ppp` native deployment target
- [ ] `internal/component/l2tp/cli/show.go` and `internal/component/l2tp/cli/register.go` - `ze l2tp show` SSH credential path
- [ ] `test/plugin/l2tp-tunnels-show.ci` - existing plugin-path tunnel display test

## Current Behavior (MANDATORY)

**Source files read:** (re-read at design time)
- [ ] `internal/component/l2tp/cli/show.go` - forwards `show l2tp` over SSH using `sshclient.LoadCredentialsWithFlags`
- [ ] `internal/le/test/deployment/actions.go` - defines native `l2tp-ppp` deployment proof

**Behavior to preserve:**
- All existing L2TP/PPPoE interop scenarios, deployment proofs, and CLI tests.

**Behavior to change:**
- Add only the missing proof runs and test scenarios enumerated in Task.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Native L2TP deployment proof | `internal/le/test/deployment/actions.go` (`l2tp-ppp`) | Runs xl2tpd/pppd LAC + FRR against Ze LNS in Linux netns | Extends: records release-proof evidence on Ze's kernel (L44) |
| L2TP and PPPoE Docker interop labs | `internal/le/interoplab/l2tp/`, `internal/le/interoplab/pppoe/`, `test/interop-l2tp/` | Registers Docker scenarios and maintained `pppd` 2.5.5 LAC image | Extends: adds `accel-ppp` LCP/MTU (L162) and `pppd` macvlan PPPoE-at-scale scenarios |
| Functional `.ci` test runner | `internal/test/runner/`, `test/l2tp/`, `test/plugin/` | Runs daemon + CLI `.ci` fixtures | Extends: adds `ze l2tp show tunnels` SSH-credentials round-trip `.ci` (L194) |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Native Linux netns lab (`./le test deployment l2tp-ppp`), Docker interop selectors, and `ze l2tp show tunnels` CLI over SSH.

### Transformation Path
1. Fill at design time per selected item.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| LAC / PPPoE client -> Ze | L2TP/PPPoE + PPP over kernel sockets | No |
| `ze l2tp show` -> daemon | SSH client credentials + RPC dispatch | No |

### Integration Points
- `internal/le/test/deployment/`
- `internal/le/interoplab/l2tp/` and `internal/le/interoplab/pppoe/`
- `test/l2tp/` or `test/plugin/`

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Each homed item remains needed when picked up for design | Carried over from closed `spec-finish-l2tp` (2026-11-23) | Re-verify against `main` at design time and retire items already superseded | source check at design time | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | `accel-ppp` LAC mode behaviour differs from expectations | Peer stops before IPCP or lacks expected MTU option | Read pinned `accel-ppp` source before writing L162 assertions |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Native `l2tp-ppp` deployment run | → | Ze LNS + kernel PPPoL2TP + FRR | (fill at design time) |
| `ze l2tp show tunnels` SSH client | → | `cmdShow` + `forwardToDaemon` | (fill at design time) |
| Multi-session PPPoE clients | → | PPPoE server + PPP driver + pool + observer | (fill at design time) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Native Linux netns `./le test deployment l2tp-ppp` on Ze kernel (L44) | Full PPP/NCP/FRR proof completes green with recorded output | (define at design time) |
| AC-2 | `accel-ppp` L2TP LAC scenario (L162) | LCP reaches Opened with negotiated MTU verified against peer | (define at design time) |
| AC-3 | `ze l2tp show tunnels` SSH-credentials `.ci` (L194) | Authenticated CLI round-trip returns live tunnel state and supports `--user`/`-u` | (define at design time) |
| AC-4 | Multi-session PPPoE scale scenario | Multiple `pppd` PPPoE clients on distinct macvlans establish, pass traffic, and tear down independently | (define at design time) |
| AC-5 | A control datagram from another address names a live tunnel's ID, with sequence numbers that are out of window, a duplicate, or in order | Ze sends every later control message of the tunnel to the address the tunnel was established with. RFC 2661 Section 8.1: "Once the source and destination ports and addresses are established, they MUST remain static for the life of the tunnel." | (define at design time) |
| AC-6 | Ze dials a tunnel and the SCCRP carries a Protocol Version other than 1.0 | Ze sends a StopCCN and the tunnel does not establish (RFC 2661 Section 7.2.1, row `RFC2661-7.2.1-1`); a tagged test covers the dialing side | (define at design time) |
| AC-7 | Two accounting servers, the first one silent (added 2026-12-29, row in `plan/journal/guard-added-to-one-half-of-a-pair.md`) | The record the second server receives carries an Acct-Delay-Time that counts the seconds since Ze first tried to send it, the time spent on the first server included (RFC 2866 Section 5.2). Today failover starts the value at 0 again | (define at design time) |
| AC-8 | A PPPoE client with IPv6 enabled, whose access concentrator rejects IPCP (a) before it first opens and (b) during an LCP restart, and opens IPv6CP (added 2026-12-30, row in `plan/journal/ncp-started-behind-another-ncp.md`) | The session comes up, or stays up, with IPv6 on the interface and no IPv4 address; the status and the doctor finding say that the access concentrator refused IPv4. A later IPCP Configure-Request from the peer starts IPv4 (RFC 7084 Section 4.2 WLL-3). `RFC7084-4.2-10` is judged `weak` and its row carries no annotation: until an auditor judges it `enforced`, it owes one that names this case | A client with no IPv6 configured still ends the session: no NCP is left to run |
| AC-9 | An MS-CHAPv2 subscriber with a wrong password, against a RADIUS server, through a running daemon (added 2026-12-30, row in `plan/journal/test-type-not-backfilled.md`) | The peer receives the MS-CHAPv2 Failure packet with the `E=`, `R=`, `C=`, `V=` and `M=` fields of RFC 2759 Section 6, no session opens, and a right password then opens one | (define at design time) |
| AC-10 | An Access-Accept with MS-MPPE-Encryption-Policy 2, through a running daemon (added 2026-12-30, same row) | The login is refused and the log names the policy as the cause; the same Accept with policy 1 opens the session | (define at design time) |
| AC-11 | A PPPoE client with `max-terminate` configured, whose access concentrator answers no LCP Terminate-Request (added 2027-01-01) | The client sends exactly the configured number of Terminate-Requests, one per Restart timer period, and stops early on a Terminate-Ack. An independent auditor then judges `RFC1661-4.6-2` `enforced`. Until then the row in `standards/rfc/short/rfc1661.md` owes a `{partial}` annotation that names the client | (define at design time) |
| AC-12 | An IPCP Configure-Request with an address Ze refuses and DNS options Ze accepts (added 2027-01-01) | The Configure-Nak holds the address option alone | A DNS option with a wrong value or a wrong Length still goes back in the Nak |
| AC-13 | A PPPoE client with the PPP Restart timer configured (added 2027-01-01) | IPCP repeats its Configure-Request at the configured interval | (define at design time) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| (define at design time) | (define at design time) | per selected item | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| (define at design time) | `test/l2tp/`, `test/interop-l2tp/`, `test/interop-pppoe/` | L44, L162, L194, PPPoE-at-scale | |

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `replacement-written-before-it-is-validated.md` | 2026-12-29 | L2TP `handle` (`internal/component/l2tp/reactor.go`) |
| `validated-value-discarded-by-its-caller.md` | 2026-12-29 | L2TP `handleSCCRP` (`internal/component/l2tp/tunnel_initiator.go`) |
| `guard-added-to-one-half-of-a-pair.md` | 2026-12-29 | RADIUS accounting failover, `askChosen` and `exchange` (`internal/component/radius/client.go`) |
| `ncp-started-behind-another-ncp.md` | 2026-12-30 | PPPoE client: IPCP rejected ends a session whose IPv6CP is open (AC-8) |
| `test-type-not-backfilled.md` | 2026-12-30 | MS-CHAPv2 refusal and encryption policy 2 have unit tests alone (AC-9, AC-10) |

## Files to Modify
- (define at design time)

## Files to Create
- (define at design time)

## Implementation Steps

1. (define at design time, one phase per item of the Task)

## Checklist

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)

## Notes
- Created 2026-11-23 when closing `spec-finish-l2tp` so its unselected open validation items keep a visible, countable spec home (`plan/README.md`, "Deferred work remains a visible spec").
- Legacy `spec-finish-l2tp` items NOT moved here because they are already done or owned elsewhere:
  - L41 (`addAddrP2PErr`): done in `TestIPCPBackendAddressFailureFailsSession` (`internal/component/l2tp/ppp/ncp_test.go`).
  - L42 (renegotiation after Opened): owned by `plan/release/fixes/spec-lifecycle-invariants.md`.
  - L43 (IPCP DNS Configure-Reject absorb): done in `TestIPCPDNSIsOptional` (`internal/component/l2tp/ppp/ncp_test.go`) and `TestIPCPDNSRequestWithoutServer` (`internal/component/l2tp/ppp/ncp_dns_reject_test.go`).
  - L163 (LCP restart counter / IRC-ZRC + AckRcvd): done by closed `spec-lcp-restart-counters` (`f4bb002b35`, `internal/component/l2tp/ppp/rfc1661_lcp_restart_counter_test.go`).
  - L164 (`docs/architecture/core-design.md` `ppp` row): done (`docs/architecture/core-design.md`, section 19 component-imports table).
  - `RFC2661-4.1-1` AVP reserved bits 2-5 on receive: done (`internal/component/l2tp/avp.go`, `rfc2661_avp_test.go`, `standards/rfc/discrimination/rfc2661/RFC2661-4.1-1.json`).
  - Fencing `test/l2tp/rfc2661-emitted-control-shape.ci`: done in commit `89af0cc45e`.
