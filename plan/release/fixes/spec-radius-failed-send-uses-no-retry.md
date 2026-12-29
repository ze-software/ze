# Spec: radius-failed-send-uses-no-retry

| Field | Value |
|---|---|
| Status | in-progress |
| Priority | P2 |
| Subsystem | mgmt-security |
| Release reason | A temporary local UDP failure can refuse a RADIUS login or lose an accounting record despite unused tries. |
| Scope | component |
| Depends | - |
| Phase | 1/1 |
| Handoff | - |
| Updated | 2026-12-29 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Use one configured try for a transient local UDP send failure. Wait on the existing schedule before another try on that server. When every send fails, return the server and send cause. Permanent failures still fail over promptly. A local failure alone must never report a server as silent.

## Required Reading

- `ai/doors/system.md`, `internal/component/radius/README.md`, `docs/architecture/aaa-tacacs.md` (Server order while a server is silent), `docs/guide/radius.md` and `docs/research/l2tpv2-ze-integration.md`
  → Constraint: preserve source selection, server order, observed writes, caller time budget and accounting independence.
- `standards/rfc/short/rfc2865.md`, `standards/rfc/short/rfc2866.md`, their full texts and `standards/rfc/full/rfc5080.txt` section 2.2.1
  → Constraint: reuse the packet path and existing exponential timer. Do not change the wire protocol, timer defaults, jitter policy or authenticator rules. Local send errors are a host transport decision.

## Current Behavior

At `a70ec34332`, `internal/component/radius/client.go` calls `writeRequest` in `Client.exchange`. Any error evicts a named VRF socket and returns immediately. Only the answer timer continues the loop. `askChosen` advances to the next server. The December 22 inspection found the early return. A deterministic failed first send will establish the effect. The live server monitor supersedes the skeleton's one-minute description.

## Existing Mechanisms

| Mechanism | Where | Current role | Use |
|---|---|---|---|
| Request loop | `client.go` Client.exchange | One buffer, socket and waiter, exponential wait | Use its retry timer for transient local failures with tries left. |
| Actual send | `client_write.go` Client.sendRequest | Checks cancellation, sets and clears deadlines, reports actual bytes | Identify only a failed zero-byte send with a clean deadline reset as eligible. |
| First receipt | `client_observed.go` SendToServersObserved | Calls the observer once outside the lock | Leave the initial error observable after recovery. |
| Failover | `client.go` askChosen, serverFailures | Collects causes in server order | Preserve terminal errors, VRF eviction and the next server. |
| Server state | `silent_server.go` requestEnded, noteResult | Distinguishes silence from local errors | Count waiting only after an actual send. |
| Packet identity | `client.go` setAcctDelayTime, encodeRequest, newResponseWaiter, publishWaiterLocked | Refreshes stamped accounting packets | Reuse the encoder and publish each waiter only after a successful send. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|---|---|---|---|---|---|
| `standards/rfc/short/rfc2865.md` | Compliance Checklist | Access | "[RFC2865-2.5-1] [MUST] If the NAS is retransmitting a RADIUS request" | agrees | Keep the buffer and socket on a transient failure. |
| `standards/rfc/short/rfc2866.md` | Compliance Checklist | Accounting | "[RFC2866-3-3] [MUST] For retransmissions where the contents are identical" | agrees | Preserve the existing accounting retry branch and the omission path. |
| `docs/architecture/aaa-tacacs.md` | Design decisions | 2026-12-22 | "A RADIUS or TACACS+ server that" | agrees | Only a request the server could answer can be silent. Preserve the monitor, recovery checks and method order. |
| `docs/research/l2tpv2-ze-integration.md` | Design decisions | 2026-12-24 | "The rate of a subscriber has" | agrees | The first actual write stays observable once. Subscriber shaping and rate configuration are unchanged. |
| `docs/architecture/testing/interop.md` | Design decisions | 2026-11-23 | "Each Docker interop suite and scenario" | agrees | Only the local socket writer and unit tests change. No Docker lab, capabilities, helper or scenario changes. |
| `docs/architecture/testing/interop.md` | Design decisions | 2026-11-30 | "End the historical 4.2 api-flow comparison" | agrees | Only the local socket writer and unit tests change. No Docker lab, capabilities, helper or scenario changes. |
| `docs/architecture/testing/interop.md` | Design decisions | 2026-11-30 | "Repair the scoped VPN helper startup" | agrees | Only the local socket writer and unit tests change. No Docker lab, capabilities, helper or scenario changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-01 | "we should use/store the hash of" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-01 | "A fresh download generates the built-in" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-02 | "The interactive CLI and config editor" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-10-12 | "The settings a client gives feature" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-11-24 | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`):" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-11-24 | "BFD client grammar across BGP, OSPFv2/OSPFv3," | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-08 | "A session editor (SSH, attached console)" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-08 | "The adoption offer is by identity" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-08 | "Adopting requires the `config set` permission," | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-08 | "Only the sessions of the same" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-09 | "The config editor's session verbs are" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-11 | "The allow and deny source lists" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-11 | "WireGuard, whose socket the kernel holds," | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-11 | "`policy { address-group <name> }` is" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-11 | "Refuse the commit: a deny, drop" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-11 | "One keyword, `none`, may stand alone" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-11 | "A deny, drop or reject rule" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-11 | "The row above that begins "One" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "Every named definition a config references" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "An address group names each source" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "A list may name a defined" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "Keep `address-group` with `cidr`, `port-group` with" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "A nonempty group with no address" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "The longest matching prefix wins across" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "Equal-length matches on both service lists" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "A management access change that would" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "Protect the entire `policy` root against" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "Investigate chained set lookups and XFRM" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "An address group has at most" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "An address group `url` accepts HTTP" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "Use the group-level `invert yes` modifier" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-12 | "`invert yes` applies to `cidr`, `dns`," | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-14 | "The 2026-12-12 row above is narrowed" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-18 | "Add `policy { address-pair-group <name> { pair <id> { source <cidr\|host>; destination <cidr\|host>; } } }`" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-18 | "Add `external` as a 6th mutually" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-20 | "The two 2026-12-18 rows above are" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-21 | "When the same YANG structure or" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-21 | "Use `tcp-mss` for the fixed MSS" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-22 | "Every service that contacts a configured" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-22 | "The source address of the row" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-22 | "Ze has no built-in server. It" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-22 | "An IPsec peer that Ze connects" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-22 | "Completion lists the well-known public DNS" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-24 | "On a service that binds its" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-24 | "The 2026-12-12 `policy` root protection row" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "The shared draft of the session" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "Pending changes carry no numbers: a" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "When Ze cannot tell what the" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "An entry renamed, saved, and renamed" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "When you delete an entry in" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "`discard saved all` clears a shared" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "`discard force <path>` confirms a discard" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | 2026-12-27 | "Resuming a session that clashes with" | agrees | The client uses the existing server list, explicit sources and retry settings. No schema, editor, policy or listener change. |

## Data Flow

1. Login or subscriber accounting calls the same client. Keep the configured source, resolved address, secret and socket for the exchange.
2. At a failed UDP write of zero bytes with deadline cleanup successful, allow a finite list of wrapped network or host unreachable/down, buffering, interruption, temporary unavailable, refused and timeout errors. Do not retry invalid arguments, denied access, closed sockets, short writes, setup and cleanup errors or unknown causes. Return permanent and final failures with the address and wrapped cause immediately, retaining the existing named VRF eviction on terminal failure.
3. Use the normal backoff wait only when another attempt remains after a local failure. Cancellation and close interrupt the wait. Do not count a local-only wait as server silence or accept a reply for an unsent request. Preserve the possibility of a late reply to an earlier sent Access-Request. Preserve silence detection after a real unanswered send. No extra wait follows a final failed send.
4. Reuse Access-Request bytes and port. Accounting with Acct-Delay-Time uses elapsed time since the first attempt and refreshes the identifier, authenticator and waiter. Preserve omission behavior. Observe only the first actual write, then return a valid answer or the ordered failures.

### Changed-Wire Census

**Search evidence:** Searched `internal/component/radius` for WriteToUDP, encodeRequest, setAcctDelayTime, dispatchResponse, requestEnded and SendToServersObserved. The only production request writer is Client.sendRequest. Client.openSocketLocked binds writeToUDP to the UDP socket. Client.readLoop and dispatchResponse deliver verified datagrams to registered waiters. The old writeRequest and registerWaiter names are test helpers only.

The search for SendToServers and SendToServersObserved in `internal/` found the subscriber writer `radiusAcct.sendAcctPacket` in `internal/component/l2tp/plugins/authradius/acct.go`. It uses SendToServers. The observer is tested separately through SendToServersObserved. Neither the accounting record nor any reply changes format. The shell and Python fixtures under `test/` need no new wire field or error syntax.

### Standards

RFC 2865 section 2.5 says "If the NAS is retransmitting a RADIUS request to the same server as before, and the attributes haven't changed, you MUST use the same Request Authenticator, ID, and source port." RFC 2866 section 4.1 says "Note that if Acct-Delay-Time is included in the attributes of an Accounting-Request then the Acct-Delay-Time value will be updated when the packet is retransmitted, changing the content of the Attributes field and requiring a new Identifier and Request Authenticator." These are preservation checks. No new conformance claim.

## Risks & Assumptions

| ID | Assumption | Basis | Check | Status |
|---|---|---|---|---|
| A-1 | The native writer can fail transiently with zero bytes | A wrapped UDP send error | Linux network namespace with no route on the first write, then the route restored | confirmed |

| ID | Risk | Mitigation |
|---|---|---|
| R-1 | A deadline during backoff marks a healthy server down | Start the silence clock only for sent traffic. Test a deadline before a successful write, close and the existing silence tests. |
| R-2 | An uncertain write duplicates a record | Only a zero-byte actual send with a transient cause qualifies. |

## Wiring Test

| Entry point | → | Feature code | Test |
|---|---|---|---|
| Admin login | → | AuthenticateWith, request, sendLogin, askChosen, exchange | `test/plugin/aaa-radius-admin.ci` reaches login. TestSendFailureLogin fails the first send and receives an Access-Accept. |
| Login services | → | lsFixtureRadius, radiusBackend.Build, AuthenticateWith | `test/plugin/login-service-radius.ci` requires an SSH login and a terminal web refusal using the same credentials. |
| Accounting | → | sendAcctPacket, SendToServers, askChosen, exchange | TestAccountingOverlappingBirthsKeepDistinctRecords checks subscriber records. TestSendFailureAccounting drives the same exchange through SendToServersObserved and checks the first receipt. |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|---|---|---|---|
| AC-1 | One server, first Access-Request write fails transiently | Authenticate through a real UDP reply on a later configured try. Compare the bytes on both attempts. | The server receives one request because the failed write sent none. |
| AC-2 | First accounting send fails transiently | Deliver one record with elapsed delay, fresh identifier and valid authenticator. Preserve the failed first receipt. | An explicit omission still reuses the original packet. |
| AC-3 | Every write fails across two servers | Use the configured tries in order and return both addresses with their send causes within the schedule. | Server state stays unchanged because neither received a request. |
| AC-4 | Permanent error, caller cancellation, deadline or client close | Return the cause promptly and clean up pending waiters. | A permanent failure permits failover. An ended context stops it. |
| AC-5 | A sent request gets no answer | Preserve the current server monitor behavior, including after a transient first failure. | Accounting never changes login health. |

## 🧪 TDD Test Plan

Add a per-client or per-socket write seam wired to the real UDP writer by default. Inject failures only in tests. First run the new recovery and exhaustion tests against the early return. Keep real loopback replies and existing wire, observer, VRF and silence coverage. Run the complete package and scoped lint.

## Subsystems changed

- `internal/component/radius/` owns the socket, retry loop and package tests.

### Integration Checklist

| Surface | Applies | Reason |
|---|---|---|
| Authentication and accounting | Yes | Exercise both through the client and real local replies. |
| Schema and server configuration | No | Existing settings bound all attempts. |

### Documentation Update Checklist

| # | Surface | Applies | Evidence |
|---|---|---|---|
| 1 | Feature declaration | Yes | `features/radius-admin-aaa.md` Description and Doc review cover failed sends. Scope and level stay partial and experimental. |
| 2 | Configuration | No | The timeout and retries leaves in ze-radius-conf.yang are unchanged. |
| 3 | CLI | No | The monitor still supplies show aaa servers. No command change. |
| 4 | API or RPC | No | The send error stays wrapped. No method or event changes. |
| 5 | Plugins | No | Subscriber callers still use SendToServers. |
| 6 | Guide | Yes | `docs/guide/radius.md`, Shared UDP transport, explains retry timing, failover and the first write receipt. |
| 7 | Wire | No | Existing encodeRequest and dispatchResponse paths. No change to fields. |
| 8 | Plugin SDK | No | The new writer and waiter are private to the RADIUS package. |
| 9 | RFC coverage | No | Only the local error path changes. Existing RFC 2865 and 2866 checks and proof tags stand. |
| 10 | Test infrastructure | No | The socket seam is local to RADIUS. An existing fixture now sets source-address auto. No fixture API or runner change. |
| 11 | Comparison | No | See Public Pages. |
| 12 | Architecture | Yes | `docs/architecture/aaa-tacacs.md`, Server order while a server is silent, explains the start of the answer wait. |
| 13 | Route metadata | No | No route producer or reader. |
| 14 | Metrics | No | Existing discard counters count only matching replies. No new metric or label. |
| 15 | Inventory | No | No registration, command, capability or dependency changes. |
| 16 | Existing source anchors | Yes | The two guide anchors now name Client.sendRequest. Links in authentication, L2TP, config-reference, BNG attributes and interop still describe the unchanged server order, signatures and encoding. |
| 17 | Examples | No | The existing timeout 3 and retries 3 example matches the schema and NewClient defaults. |

### Public Pages

| Surface | Page, or search | What the change makes wrong or missing | Phase |
|---|---|---|---|
| Feature declaration | `features/radius-admin-aaa.md` | Explain when a local failure uses one try. | Closure |
| User documentation | `docs/guide/radius.md` | Explain the wait, final error and first write receipt. | Closure |
| User documentation | `docs/guide/configuration.md` | Checked. The server still needs an IPv4 source or auto. The login-service leaf is unchanged. | Review |
| Comparison | `website/compare/nos/security.md` | Checked. Separate subscriber and admin login support remains accurate. Admin session accounting remains absent. | Review |
| Website-only | none: searched website for RADIUS, radius.retries and show aaa servers outside blog and changes | No separate page describes retry after a local send failure. | Closure |
| Comparison | none: searched docs/comparison.md, website/compare and website/data/comparisons for RADIUS and retries | The NOS table describes separate login and subscriber configuration. No claim about send errors. | Closure |
| Wiki | `radius.md`, `feature-inventory.md` | The guide and derived feature entry follow the next sync. | wiki sync |

## Design presentation

### What changes

Use one configured try for a transient local UDP send failure. Wait on the existing schedule before another try on that server. When every send fails, return the server and send cause. Permanent failures still fail over promptly. A local failure alone must never report a server as silent.

### Before and after

A login has three tries. If a route is absent for the first write and returns before the second, the same server can answer. Previously the first write ended the exchange.

### Alternatives set aside

| Alternative | Why set aside |
|---|---|
| Retry all errors | A permanent refusal would consume the login budget. |
| Start a second loop | Extra sends would escape the configured bound. |

### Documents departed from

None.

### Choices for Thomas

None.

## Implementation Steps

1. Prove the early return with controlled writes.
2. Classify the actual send and reuse the existing wait and packet logic.
3. Exercise recovery, exhaustion, cancellation and refusal. Update the guide.

### Deliverables Checklist

| Deliverable | Verification method |
|---|---|
| Client and operator behavior | TestSendFailureLogin and TestSendFailureAccounting, the Linux route recovery probe and seven aaa-radius daemon scenarios. See Pre-Commit Verification for checks. |

### Security Review Checklist

| Boundary | Verification method |
|---|---|
| Local errors | Client.sendRequest wraps only a transient zero-byte write after successful deadline cleanup. Client.exchange retains the address and cause. The log gains no credential, key or packet. |
| Replies and bounds | Client.dispatchResponse sees only published waiters and verifies responses. A four-entry channel and the configured attempts bound work per packet. No new input parser, permissions, files, external service or goroutine. |

### Critical Review Checklist

| Check | What to verify |
|---|---|
| Lifecycle | Check lock release, one observation, bounded waits and waiter cleanup. |
| Delivery | Check response identity, source, accounting delay and server mark. |

## Owned journal rows

| Class file | Date | Surface (short) |
|---|---|---|
| `transient-failure-treated-as-fatal` | 2026-12-22 | RADIUS client `exchange` returns on the first failed send |

## Implementation Summary

### What Was Implemented

The shared RADIUS client spends a configured try on a transient local write error only when the socket accepted zero bytes and the deadline reset succeeded. The existing timer controls the next try. Client.exchange still evicts the named VRF socket on a terminal send error. Client.askChosen keeps one cause per server.

### Bugs Found/Fixed

- A local error ended the exchange at once. TestSendFailureLogin and TestSendFailureAccounting now recover through a real UDP reply.
- The first revision allowed an unsigned datagram to raise a warning before any send succeeded. TestSendFailureNoDiscardBeforeSend caught this. Client.sendRequest now publishes the waiter after a successful send while it still holds the reader's lock.
- The existing login service fixture got HTTP 200 instead of 401 on the web request. Its only RADIUS server had no source address. With no usable server, radiusBackend.Build returned no authenticator and the unrestricted local account could log in. The independent test judge approved adding `source-address auto` to lsFixtureRadius. The fixture still requires HTTP 401.

### Documentation Updates

- The Shared UDP transport section of `docs/guide/radius.md` and the description in `features/radius-admin-aaa.md` follow Client.sendRequest and Client.exchange.
- The server order section in `docs/architecture/aaa-tacacs.md` follows Client.publishWaiterLocked and Client.requestEnded. The separate decision edit is outside this change. The selected hunk is in `tmp/session/2026-12-28-195235/scratch/radius-guide.patch` for review and commit only. Remove it after the commit lands.
- The news fragment records the route loss example. Public Pages lists the comparison and website searches. The next wiki sync updates radius.md and feature-inventory.md.
- The main session's page list also identified `docs/guide/configuration.md` and `website/compare/nos/security.md`. Both are recorded as checked in the fragment. The feature report still lists RADIUS admin AAA as experimental with partial scope.

### Deviations from Plan

The socket call and publication must share a lock so an immediate answer cannot pass the reader before registration. The old helper names remain only in tests for isolated writes and replies. No change to server order, configured sources, packet format, login budget or retry defaults.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|---|---|---|---|---|
| approach | Keeping the waiter visible before a successful send allowed a false unsigned reply warning. | A failed first send has no answer to check. | TestSendFailureNoDiscardBeforeSend | Publish on the first successful send. |
| approach | The guide named the old writer in two anchors. | Production now calls Client.sendRequest. | Source anchor search | Corrected the anchors and documented the timing and observer result. |
| approach | The local socket test carried an RFC naming marker on a file without an RFC number. | This test makes no new RFC claim. | RFC check | Replaced the marker with a link to the writer. No test body changed. |
| approach | The login fixture omitted the required source on its only RADIUS server. | An unrestricted local account could answer instead. | login-service-radius.ci returned HTTP 200. | Fixed the server entry while preserving the refusal assertion. |

## Implementation Audit

### Requirements from Task

| Requirement | Status | Location | Notes |
|---|---|---|---|
| Retry transient zero-byte sends within the existing budget | Done | client_write.go Client.sendRequest and client.go Client.exchange | No separate retry loop. |
| Keep the send cause and fail over on terminal errors | Done | client.go Client.askChosen and serverFailures.Unwrap | Preserve server order and the last write cause for each server. |
| Distinguish local delay from server silence | Done | silent_server.go Client.requestEnded and Client.noteResult | Only an actual Access-Request can start the reply wait. DNS timeout handling stays separate. |

### Acceptance Criteria

| AC ID | Status | Demonstrated By | Notes |
|---|---|---|---|
| AC-1 | Done | TestSendFailureLogin | Two identical attempts, one packet received and the operator profile returned. |
| AC-2 | Done | TestSendFailureAccounting | The stamped retry updates the delay, ID and authenticator. Omission keeps identical bytes. |
| AC-3 | Done | TestSendFailureExhaustion | Three attempts per server. Two ordered errors, no server marked down. |
| AC-4 | Done | TestSendFailurePermanent, TestSendFailureDeadline, TestSendFailureInterrupted, TestSendFailureUncertain | Immediate failover, deadline, cancellation, close, short writes and cleanup errors. |
| AC-5 | Done | TestSendFailureThenSilence, TestSendFailureAfterSilence | Preserve silence after a real login send, even when the last send fails. Accounting leaves login health alone. |

### Tests from TDD Plan

| Test | Status | Location | Notes |
|---|---|---|---|
| Recovery and exhaustion | Done | client_send_failure_test.go | Before repair, the login, both accounting cases, exhaustion, deadline, interrupt and silence tests failed. The main session reports the full RADIUS package passed after repair. |
| Reply identity | Done | client_send_failure_test.go | TestSendFailureNoAnswerBeforeSend, TestSendFailureNoDiscardBeforeSend and TestSendFailureLateAnswer distinguish an unsent request from a delayed answer. |

### Files from Plan

| File | Status | Notes |
|---|---|---|
| internal/component/radius/client.go | Done | Retry, waiter publication and cleanup |
| internal/component/radius/client_write.go | Done | Socket result and transient cause classification |
| internal/component/radius/silent_server.go | Done | Exclude the time before a successful write |
| internal/component/radius/client_send_failure_test.go | Done | Scripted socket errors and real replies |
| internal/test/fixture/login_service_modes.go | Done | Restore the RADIUS login service fixture's required source setting. |

### Audit Summary

- **Total items:** 15
- **Done:** 15
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0

## Goal Validation

| Goal (from Task) | Evidence Type | Concrete Evidence |
|---|---|---|
| Recover after a temporary local failure | Linux network namespace, two tries, 1.1 second timeout | At a70ec34332 a zero-byte ENETUNREACH ended the exchange even when the observer restored the route. The main session repeated the probe after repair. It received verified Access-Accept (2) and Accounting-Response (5), a delay of one second and one first-write receipt per call. |
| Use only the remaining scheduled tries | Fault injection | TestSendFailureExhaustion checks one then two timeout intervals between sends, in order across two servers. The final errors preserve EHOSTUNREACH and ECONNREFUSED. |
| Move on after a permanent error | Fault injection | TestSendFailurePermanent gets a reply from the second server within a deadline shorter than the retry interval. |
| Keep local failure separate from silence | Fault injection and daemon | TestSendFailureDeadline leaves both servers up. TestSendFailureAfterSilence retains both the write error and the earlier silence. The daemon reports a silent server in aaa-radius-server-down.ci. |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|---|---|---|

## Review Gate

| Field | Value |
|---|---|
| Artifact | `tmp/review/radius-failed-send-uses-no-retry-01a2be35-dc2e-7e23-a840-6c156c2b4f21.md` |
| `./le spec review check` | `review_gate: OK` (5 code files, clean, hashes match). The record includes the selected AAA documentation hunk. |
| Rounds | 2 |
| Reviewer lenses used | Logic and wiring, security and lifetime, packet identity and spec coverage. Manual Go style review covered the four RADIUS files and the fixture change. |

### Run 1

Independent source review found 0 BLOCKER and 0 ISSUE. The send path adds no peer-controlled allocation, goroutine or panic. The lock covers the write, deadline cleanup and waiter publication. The observer runs after unlock. Waiting for a retry still admits a valid answer to a previous successful Access-Request. No changed wire field, RFC tag, doctor dependency or design departure. The two stale guide anchors were corrected during documentation review.

### Run 2

Review covered the fixture correction and new test header. The three production files match the first review hashes. Replacing only the second line of client_send_failure_test.go in memory recovered its original review hash. No assertion changed. The single fixture edit adds `source-address auto` to its RADIUS server. The test still requires SSH success, HTTP 401, the RADIUS source and login gate logs and both NAS-Port-Id values. The correction restores the intended path through parseServerSource, HasUsableServers and radiusBackend.Build. Independent source review found 0 BLOCKER and 0 ISSUE.

### Findings fixed

| # | Severity | Finding | Location | Fixed by |
|---|---|---|---|---|
| fixture-1 | ISSUE | The server omitted its source, so the fixture never exercised the RADIUS login service check. | internal/test/fixture/login_service_modes.go lsFixtureRadius | Set source-address auto on the mock server. Kept the local account and all original assertions. |

## Pre-Commit Verification

The main session reports all 12 TestSendFailure tests passed in 4.403s and again in 4.393s after the header correction. The full RADIUS package passed in 23.107s. The AAA package passed in 1.298s. In TestCoAOperatorListOnlyNarrows the CoA listener answered the first request. The test helper sendCoAFrom could not bind the second source, 127.0.0.2, on macOS. The subscriber package passed on Linux, including that test in 0.62s. The Linux route probe passed again.

The old runner returned HTTP 200 instead of 401 with both clients. The control build used a compile overlay with the three original RADIUS client files from a70ec34332. With the corrected fixture, both clients passed login-service-radius.ci (case 1029, one executed and zero skipped for each client). The final guest runner included concurrent PPPoE and help fixes without overlays. All ten RADIUS plugin cases passed on the revised client across the selected runs, including the seven aaa-radius cases, login services, source address validation and CoA access control.

Both RADIUS lint targets reported zero issues. All five Go files passed `./le go style check`. The full fixture package failed in TestInstallNativeKernelFixtures (worker kernel manifest) and TestPluginObserversWaitForTheScriptedPeer (LLGR waits). The two fixture lint passes reported 31 and 23 issues, none in login_service_modes.go. After the header change `./le rfc check` reported 327 violations, none in the selected files.

The first baseline build encountered an incomplete concurrent edit to aaa_full_line.go. The global weakened test check reported 13 findings outside this change. Repository checks reported unrelated documentation drift, a stale listen_override.go anchor in configuration.md, feature refusals and a VPP tier failure. These checks do not establish a clean tree.

### Files Exist (ls)

| File | Exists | Evidence |
|---|---|---|
| RADIUS regressions | Yes | `internal/component/radius/client_send_failure_test.go` |
| Change fragment | Yes | `website/changes/fragments/radius-failed-send-uses-no-retry.md` |
| Login fixture | Yes | `test/plugin/aaa-radius-admin.ci` |
| Server state fixture | Yes | `test/plugin/aaa-radius-server-down.ci` |
| Login service fixture | Yes | `test/plugin/login-service-radius.ci` |
| Source validation | Yes | `test/plugin/radius-server-source-address.ci` |
| CoA access | Yes | `test/plugin/source-access-radius-coa.ci` |

### AC Verified (grep/test)

| AC ID | Claim | Fresh Evidence |
|---|---|---|
| AC-1 | Reuse Access-Request | Client.exchange calls `c.sendRequest(ctx, sock, buf[:n], addr, observe, waiter)` with the same buffer and socket. |
| AC-2 | Rebuild only stamped records | `if attempt > 0 && stampsAcctDelayTime` guards setAcctDelayTime, NextID, encodeRequest and newResponseWaiter. |
| AC-3 | Stop on the last failure | `canRetry := transient && attempt+1 < c.config.Retries` precedes the timer. Client.askChosen appends each error in order. |
| AC-4 | Cancel and release | `case <-ctx.Done()` and `case <-c.done` stop the timer. Client.exchange defers unregisterWaiter for the current waiter. |
| AC-5 | Mark only real silence | `if started.IsZero()` in Client.requestEnded excludes local backoff. Client.askChosen calls noteResult only for CodeAccessRequest. |

### Wiring Verified (end-to-end)

| Entry Point | .ci File | Verified |
|---|---|---|
| Admin login | test/plugin/aaa-radius-admin.ci | Requires NAS-Port-Id ssh and auth success with source=radius. The main session reports all seven aaa-radius cases passed in Linux arm64 QEMU. |
| Server state | test/plugin/aaa-radius-server-down.ci | Requires the RADIUS down warning and rejects a RADIUS login success. |
| Login services | test/plugin/login-service-radius.ci | Passed on both clients with the corrected fixture. lsFixtureRadius requires SSH success and HTTP 401 with the same password, unchanged NAS-Port-Id values and a login service refusal. |
| Server source | test/plugin/radius-server-source-address.ci | Passed. Checks accepted and refused admin and subscriber source settings. |
| CoA access | test/plugin/source-access-radius-coa.ci | Passed. An allowed source received a Disconnect-NAK. The denied and unconfigured sources received no answer. |
| Subscriber accounting | TestAccountingOverlappingBirthsKeepDistinctRecords in acct_original_task_test.go | The subscriber test captures two Starts and two matching Stops. The separate TestSendFailureAccounting exercises the first-write failure and verified response through the shared transport. The Linux probe supplies the real local failure that the daemon fixtures cannot inject. |

### Assumptions Resolved

| ID | Final Status | Evidence |
|---|---|---|
| A-1 | confirmed | The Linux route probe observed zero bytes with ENETUNREACH and a verified reply after the route returned. |

### Documentation Verified

| Documentation claim or category | Source evidence | Verified |
|---|---|---|
| Guide and feature | Client.sendRequest classifies only the actual send after deadline cleanup. Client.exchange doubles timeout between tries. | Yes |
| Server state | Client.publishWaiterLocked sets the first successful send time. Client.requestEnded ignores a zero start. | Yes |
| Unchanged surfaces | The source search for client.go, client_write.go and silent_server.go found unchanged signature and server order claims in authentication, L2TP, config reference, BNG and interop pages. The Go diff changes no schema, command, RPC, plugin, wire field, metric or route metadata. | Yes |
