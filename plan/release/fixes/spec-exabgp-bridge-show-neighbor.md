# Spec: ExaBGP bridge neighbor inspection

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Migrated ExaBGP scripts cannot inspect their BGP peers through the bridge. The wrapper refuses the existing process API command. |
| RFC gaps | - |
| Depends | `spec-bgp-peer-state-fsm-and-reason.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-03 |

## Task

Answer ExaBGP scripts that inspect their neighbors in `summary`, `extensive`, or
`configuration` mode. Cover `show neighbor` for ExaBGP 4.2 and 5.0 and `peer show`
for ExaBGP API 6. Keep the translation in the ExaBGP compatibility wrapper.

Thomas agreed to a separate release-fix spec on 2026-10-31 (`e893855b9f`).
The untranslated command spec owns the refusal boundary. The BGP peer-state
spec owns the native state and reason. For API 6, the wrapper renders `DISABLED` when the
FSM state is `idle` and its reason is `operator-shutdown`. The legacy API renders
the FSM name in that case.

The command is a read of live Ze peer data. Preserve the ExaBGP process reply
and acknowledgment sequence, and apply the wrapper's authorization boundary
to the peers and fields exposed to the requesting script.

## Required Reading

- [ ] [ExaBGP compatibility wrapper](../../../docs/architecture/exabgp-bridge.md), “Facts,” “`status` is answered by the bridge,” and “`--encoder` says which format a script reads”
  → Constraint: API detection is per script and has levels 4 and 6. Command replies use the command's format rules. The event encoder alone cannot select the reply format.
- [ ] [API commands](../../../docs/architecture/api/commands.md), “Peer Commands”
  → Constraint: the external endpoint obtains its structured result through the command dispatcher. Keep ExaBGP formatting outside the Ze command and its API clients.
- [ ] [BGP peer state and reason](spec-bgp-peer-state-fsm-and-reason.md), requirement E-6
  → Decision: render the agreed FSM state and operator-shutdown mapping from the producer's fields.

## Current Behavior

The wrapper normalizes `peer show` to `show neighbor`. Both forms reach the
untranslated-command refusal. `bridge_control_test.go` tests that refusal.
The bus endpoint can already return a structured peer query to a script.
The standalone bridge consumes the acknowledgment verdict and discards the
response records. That runner cannot render a peer view through its existing
query path.

| Source | Current behavior |
|--------|------------------|
| `internal/exabgp/bridge/bridge_version.go` `CommandAPIVersion` and `bridge_v6_control.go` `v4ControlSpelling` | Detect both API spellings and fold the bare API 6 spelling into the legacy grammar. Addressed API 6 show needs to be recognized after the peer selector is parsed. |
| `internal/plugins/exabgp/bridgerun/script.go` `script.status` and `internal/exabgp/bridge/bridge_status.go` `StatusPeers` | Query `show bgp peer * detail`, read the structured payload, and render a local reply. Status currently uses a global list. |
| `internal/component/bgp/plugins/cmd/peer/peer.go` `handleBgpPeerDetail` | Returns rows keyed by peer IP with AS, local IP, one router ID, timers, current FSM, message counters, and negotiated capability and family fields. Includes whether MD5 is enabled. The response cannot reconstruct both sides' OPEN data or the effective configured neighbor stanza. |
| `internal/exabgp/bridge/bridge.go` `muxRunner.Status` and the standalone answer reader | Refuse the unsupported query by name because the standalone dispatch path drops peer data before it reaches the script runner. |

### Upstream command and reply behavior

The references are the upstream tags `4.2.25` and `5.0.15` and Ze's ExaBGP
6.0 compatibility pin `f9bfb853b924e97deba646b0bd50693ab07c4f3e`. The
[bridge facts](../../../docs/architecture/exabgp-bridge.md#facts) record the
immutable sources for the differences.

| API/profile | Summary text | Extensive text | Configuration text | JSON |
|-------------|--------------|----------------|--------------------|------|
| 4.2.25 | Header and established peers. Optional IP matches the remote address exactly. | Live peer details. The optional word matches a substring of the full neighbor name. | Configured neighbor stanzas. Same substring filter. | The command registers a text handler. |
| 5.0.15 | Header and all reactor peers. Optional IP matches exactly. | Live peer details with the legacy substring filter. | Configured neighbor stanzas with the legacy substring filter. | An explicit `json` word selects one array of all reactor peers. The text mode and address do not constrain that array. |
| 6.0 pin | Available in API 4 and lists reactor peers. | Available in API 4 and includes configured neighbors without a peer. Adds prefix statistics. | Available in API 4 and lists configured neighbors. | API 6 always returns one array, including for the three mode words. API 4 selects it with a trailing `json`. The array retains configured neighbors without a live peer. |

The 5.0 text summary orders the columns as address, peer AS, up/down duration,
FSM, UPDATEs sent, and UPDATEs received. The state is lowercase in the summary.
Extensive text lays out session, setup, capabilities, families, and message
counters, with a local and remote column where applicable. The 6.0 JSON live
row uses `state` for up/down and `fsm` for the FSM label. It carries
`duration`, `local` and `peer` objects, `messages` by direction,
negotiated `capabilities` and `families`, per-family `add-path`, and
`prefixes` when available. A configured neighbor without a live peer uses
the flat `peer-address`, `local-address`, `peer-as`, and `local-as` fields.
Take the formatting contract from the pinned template and caller together:
the handler selects peers and writes the line breaks, and the template controls
labels, spacing, values, and order. The acknowledgment follows the reply and
uses the script's acknowledgment mode.

## Existing Mechanisms

| Mechanism | Where | What it does today | Use in this spec |
|-----------|-------|--------------------|------------------|
| Version, command parsing and selector | `internal/exabgp/bridge` `ScriptVersion`, `Translator.Line`, `servedSelector` | Holds a version per script, normalizes spellings, and intersects route targets with the endpoint's scope. | Extend the parser. Check the exact peer scope for the read command before using a route-scoping helper. |
| Bridge query and answer path | `internal/plugins/exabgp/bridgerun` `scriptRunner.Status`, `internal/exabgp/bridge` `ScriptLines.Batch` and `AnswerBatch` | Dispatches a typed local query, writes the response to the requesting script, and applies acknowledgment policy. | Extend the existing query and reply seam with a peer inspection request. |
| Structured peer data | `internal/component/bgp/plugins/cmd/peer` `handleBgpPeerDetail` | The dispatcher supplies a peer snapshot in structured rows. | Reuse peer snapshot data. Identify a producer for the additional fields and a peer-level authorization check for the new read. |
| Peer-level authorization | `internal/component/bgp/plugins/cmd/peer` `handleBgpPeerFlush`, `internal/plugins/exabgp/bridgerun` `deriveSendScope` | Peer commands can check the sender's grant per target. The wrapper's cached route scope prioritizes the `cli:send bgp` rule. | Check the peer-read grant at the producer. A route target list can differ from a show target list, and a filter reload can change either list. |
| Standalone response reader | `internal/exabgp/bridge` `muxRunner.Status` | Reads a verdict for standalone dispatch and gives a named refusal for a query that needs payload data. | Retain the named refusal pattern unless the design calls for adding standalone payload handling. |
| API process reply modes | `internal/exabgp/bridge` `StatusInJSON`, `StatusReply`, and `AckMode` | Selects status JSON for API 6 or a trailing `json`, formats the payload, and handles the terminator separately from the payload. | Reuse shared conventions. Keep the neighbor response distinct from the daemon status object and the asynchronous event envelope. |

## Data Flow

The script writes a command to its wrapper. The wrapper holds that script's API
version, parses its selector and mode, and selects a local query. The bus
endpoint calls a Ze peer data producer through the existing dispatcher.
The reply is rendered for that request and sent to the same script before its
acknowledgment. The standalone reader needs a named refusal because it exposes
only the verdict of the dispatch to its script runner.

| Field group | Evidence and design work |
|-------------|--------------------------|
| Peer and local identity | Use the peer IP and typed AS values from the peer snapshot. Trace the configured local address and both BGP identifiers so an unset field follows the profile's own empty-value rule. |
| FSM and duration | Use the dependency's `state` and `state-reason`. Map the six FSM states to the profile's spelling. Read up/down duration from the peer lifetime state. A runtime peer in Idle still has an FSM. In the upstream JSON a configured neighbor without a runtime peer has only addresses and ASNs. |
| Messages | The existing detail result has directional OPEN, UPDATE, NOTIFICATION, KEEPALIVE, route-refresh and End-of-RIB values. Trace the meaning of every legacy counter before mapping it. |
| Families, capabilities and timers | Separate configured, advertised and negotiated values. An agreement between local and remote cannot establish either endpoint's full advertisement. |
| Prefixes | Trace the session's cumulative received and withdrawn NLRI counts before choosing a producer. Current RIB size and UPDATE counts measure different quantities. |
| Configuration | Produce a peer-specific read of effective session and family settings. The upstream string formatter can reveal authentication material. The design must define a field allowlist before accepting any config query. |

## Risks & Assumptions

| ID | Assumption | Basis | If wrong | Validate |
|----|------------|-------|----------|----------|
| A-1 | Real legacy helpers tolerate the selected 5.0 profile. | Thomas chose “Use the 5.0 format for API 4” on 2026-12-03. Ze already uses 5.x text for API 4 events. | A script that expects only established rows or the 4.2 column layout can read a different result after migration. | Compare an established and a down peer in reference replies from both tags. Document the difference in the migration guide. |
| A-2 | The standalone runner can continue to refuse data queries by name. | It does not expose dispatch results to its script runner, and the bus endpoint is the supported migration path. | Supporting standalone would require a second response transport path in the scope of this fix. | Exercise both entry points and assert the named standalone refusal. |

| ID | Risk | Early signal | Mitigation |
|----|------|--------------|------------|
| R-1 | A global query exposes peer rows outside the script's scope. | A narrow endpoint reads a second peer by a wildcard or alternative selector. | Test positive reads and denials through the actual bus endpoint, including mixed and empty selections. Enforce the relevant peer authorization at the producer, including during a scope reload. |
| R-2 | A configuration reply exposes sensitive settings. | The test authentication value or other unapproved config appears in a reply or log. | Restrict data at the producer to the approved non-secret fields and test a peer with authentication configured. |
| R-3 | A view looks complete but describes the wrong BGP state. | An Idle peer that is waiting to connect renders as disabled, or text/JSON disagree on the FSM. | Verify ordinary Idle and operator-shutdown Idle through the live query and both API profiles. |
| R-4 | Tests pass after returning any successful line. | A test accepts a header or a bare acknowledgment with no peer data. | Assert selected peer rows and exact shape and acknowledgment order. Inspect the existing `api-v6-comprehensive` script and its native command list before changing their expected results. |
| R-5 | Two Ze peers have the same address and different ports. | The address-keyed native detail result overwrites one row. | Keep the producer's distinct peer identities through selection. Decide how to render both rows in a format whose primary key is the remote address. |
| R-6 | A query executes out of order within one read batch. | A query after a control command reports the previous state. | Verify command ordering at the script entry point and define what the read observes when a prior accepted command settles asynchronously. |

## Proposed design

Extend the existing wrapper query path. The wrapper accepts legacy
`show neighbor [<address>] [summary|extensive|configuration] [json]` and API 6
`peer [<selector>] show [summary|extensive|configuration]`. Preserve the API 4
usage reply when the command has neither a mode nor `json`. The API 4 profile
is ExaBGP 5.0.15. The `json` word, wherever it occurs as a distinct option,
selects that profile's JSON. In text, mode precedence is summary, extensive,
then configuration. API 6 always returns the 6.0 JSON view. A `text` option
in an API 6 command does not change it. Apply `ScriptVersion` before
normalizing the spelling.

Use a typed request to the existing BGP peer command provider under
`cli:show bgp peer`, with the normal dispatcher and CommandContext. Add a
read-only inspection view that emits a structured list of authorized peers.
Build it from the reactor's peer snapshot and the applied peer settings,
retaining one row for each peer identity. Order by numeric address, then
configured port and peer identity. The snapshot carries neutral BGP fields.
The wrapper applies the ExaBGP profile and writes the response to the script
using the existing answer and acknowledgment path.

### Selection and access

- The daemon checks the request against the current `cli:show bgp peer` rule
  and its target grant for each returned peer. An unauthorized peer cannot
  contribute a row, count, name, config stanza, or error detail. A missing
  filter for a bus sender refuses the query. A scope change during response
  preparation causes the producer to discard the result and retry or refuse
  before handing data to the wrapper.
- A bare query or an explicit wildcard considers every peer in that grant.
  API 6 accepts single and bracket-list selectors. Evaluate each entry's
  address or wildcard and its local address, local AS, peer AS, router ID,
  and family qualifiers as a conjunction. Union the matching entries by peer
  identity. The family qualifier matches `in-open` on Ze. An exact address
  never also matches a longer address or a local address.
- An explicit API 6 selector with no permitted match returns the existing
  no-match error. An admitted legacy address query with no permitted match
  renders an empty array, the summary header alone, or an empty text view.
  A denied command follows the standard dispatch error path. Test a mixed
  selector with one allowed and one denied peer, and a wildcard with only one
  allowed peer.
- The legacy address filter applies to every view. This preserves specificity
  where ExaBGP 5.0 searched the compound name or ignored the address for JSON.
  Keep the existing global behavior of the separate `status` command.

### Answer fields

| Output | Contract |
|--------|----------|
| API 4 summary | 5.0.15 header and six columns in the order above. Address and ASN have minimum widths 15 and 7, both left-aligned. Duration is right-aligned at 9. Lowercase FSM is left-aligned at 12. Sent and received UPDATE counts are right-aligned at 10. Include down peers with `down` as the duration. Format an available up duration at whole-second precision in the upstream day/hour/minute/second notation. |
| API 4 extensive | Use the 5.0.15 sections and order listed above. Show configured identities and both sides' OPEN identities, hold times, capability and family offers, per-direction ADD-PATH, and sent/received message counts. Preserve the 5.0.15 template's blank lines, field labels and padding in the reference fixtures. |
| API 4 configuration | Render an ExaBGP neighbor block for each selected configured peer. Allowlist neighbor address, configured local address, local AS, peer AS, router ID, hold time, passive mode, TTL settings, configured families and supported configured capabilities. Use the 5.0.15 spelling, ordering and omission rules for those fields. An automatic or absent value uses its upstream spelling. Omit authentication material and other processes' API configuration. This is an inspection view of the supported settings. |
| API 4 and 6 JSON | Emit one array with the selected profile's keys, ordering, scalar types and Python-style separators. Preserve the per-side maps. API 4 omits the 6.0-only prefix section. API 6 uses the configured-only row described above when no runtime peer exists. Use `[]` for an empty view. |
| FSM and duration | Map the six Ze FSM labels to `IDLE`, `CONNECT`, `ACTIVE`, `OPENSENT`, `OPENCONFIRM`, and `ESTABLISHED`. API 6 substitutes `DISABLED` only for `idle` with reason `operator-shutdown`. JSON `fsm` carries this name, and `state` carries `up` or `down` using the upstream whole-second duration rule. |
| OPEN data | Use the snapshot's configured local address for configuration and its selected local address for live output. Read the local OPEN proposal and the admitted remote OPEN for individual offers, IDs and hold times. Preserve the distinction between absence of an OPEN and an OPEN that omits a capability. Read the established session's negotiated families and ADD-PATH from that session. An absent offer uses the upstream unknown representation. |
| Counts | Use the peer counters for like-for-like API 4 lifetime values. For the API 6 prefix section, count accepted announced and withdrawn NLRI entries at the validated receive boundary before policy, with the same session lifetime as ExaBGP. Use the existing decoded NLRI iteration and distinguish re-announcements from the current RIB size. A new session starts with zero counts. Capture the exact directional message-counter reset and increment behavior from the profile fixtures before choosing a snapshot field. |

Collect byte fixtures from the pinned upstream versions before implementation
writes the renderer. Use synthetic peers for unset and negotiated values.
The upstream fixture run is research. The implementation agent receives
the fixture and input/output contract with no upstream source dependency.

### Ordering and standalone

Run the query at its original position in the batch. Settle earlier
dispatched commands before obtaining the peer snapshot. Return the snapshot
visible at the ordinary daemon command boundary, independent of later
lines or a subsequent BGP state transition. Keep the response bytes ahead of
the acknowledgment and emit the payload when acknowledgments are disabled.
Use the runner's existing named refusal in standalone mode with the bus
endpoint remedy. Leave route, control, encoding and grouping behavior for
other commands on their existing paths.

### Changed-wire census

| Carrier | Producer and readers | Disposition |
|---------|----------------------|-------------|
| Script stdout, ExaBGP commands | External helpers write text. `script.scanLoop` and `Bridge.pluginToZe` feed `ScriptLines.Batch`. Repository consumers found by searching Go, Python, shell, `.run`, and `.ci` for `peer show`, `show neighbor`, and addressed `show` forms include the Python and Go comprehensive helpers. | Both callers recognize the same grammar. Standalone responds with the named refusal. Replace the helpers' acceptance-only checks with body assertions wherever they test successful neighbor inspection. |
| Script stdin, ExaBGP replies | `AnswerBatch` and each wrapper writer produce the bytes. Migrated helpers, the comprehensive helpers, and test fixtures consume them. | Add neighbor payloads and keep the existing newline and acknowledgment conventions. |
| Endpoint to daemon and back | `scriptRunner` and SDK `DispatchCommand` write the query through the standard socket command path. `dispatchCommandPeerResponse` invokes the registered peer handler and the SDK reassembles the answer records. The CLI and API use the same registered structured answer. | Add a distinct command result schema. Keep the existing request, answer record framing and existing command shapes. |
| BGP transport and event feed | The reactor owns negotiated state, validation and event delivery. The wrapper's event encoders consume those events separately from command replies. | Add local read-side facts and counters. Preserve BGP packet bytes and wrapper event envelopes. |

## Wiring Test

| Entry point | Feature path | Test |
|-------------|--------------|------|
| Script launched by a Ze bus endpoint | API parser → registered scoped peer query → real reactor snapshot → per-script response | `exabgp-bridge-show-neighbor.ci` |
| Script launched by standalone wrapper | API parser → named refusal → failure marker | `TestStandaloneShowNeighborRefusesByName` |

## Acceptance Criteria

| ID | Condition | Expected behavior | Permitted survivors and why |
|----|-----------|-------------------|----------------------------|
| AC-1 | API 4 script sends each text mode against an established peer and a down peer. | Produce the selected 5.0.15 format. Summary includes both peers. Extensive reports the specified session facts. Configuration returns the allowlisted settings for the selected peer. | An explicitly scoped request retains only matching authorized rows. Text settings outside the allowlist are excluded to keep the query within its read grant. |
| AC-2 | API 4 uses `json` and API 6 uses bare show and each mode, with the event encoder set to text and JSON in separate runs. | Each receives its profile's valid array. The API 6 array includes the configured-only shape and a complete live row. | The original event encoder controls event traffic. The live row may contain upstream unknown values for missing observations. |
| AC-3 | One peer is operator-disabled and Idle, one is ordinarily Idle, and one is Established. | API 6 `fsm` is `DISABLED`, `IDLE`, and `ESTABLISHED` respectively. API 4 uses `IDLE` for both Idle peers, with lowercase labels in summary. | An unavailable FSM in a configured-only row uses the existing configured-only shape because there is no runtime peer to describe. |
| AC-4 | Two addresses share a prefix, two sessions share one address, and one peer is outside the endpoint's read grant. | A grant-scoped wildcard, exact address, qualified address, and mixed bracket selector return only the intended authorized rows in deterministic order. A scope reload restricts subsequent results. | Both authorized Ze peer identities for the same address may appear because one address can name two transport endpoints. Other rows survive only where they match the selection and grant. |
| AC-5 | An allowed peer has a synthetic TCP authentication key and a second script is attached. | Configuration shows the peer's address, ASNs, router ID and family with the allowed settings. The authentication key and other script's settings do not appear in payloads or diagnostics. | Authentication and other endpoint settings stay private. BGP session visibility remains available to the querying helper. |
| AC-6 | Script mixes the query with other lines, turns off acknowledgments, sends a malformed selector, or invokes standalone mode. | A supported query emits its complete reply in sequence before its enabled acknowledgment. Turning acknowledgments off preserves replies. Malformed selectors and unsupported standalone queries give the appropriate refusal. | Valid adjacent route and control commands still dispatch because the query only separates runs at its own position. Other unknown commands retain the untranslated refusal. |
| AC-7 | Send distinguishable announcements, re-announcements and withdrawals, then replace the session. | The API 6 prefix section matches the validated additions and withdrawals on the sampled session and resets on replacement. Extant negotiated fields and counters belong to the same session. | Existing native lifetime counters and current RIB counts remain available to their original readers because they answer distinct questions. |

## Test plan

| Test | Proves |
|------|--------|
| `TestShowNeighborParsingAndProfiles` | Profile and mode selection, precise selectors, invalid input, and empty matches. |
| `TestShowNeighborReplyBytes` | Individual 5.0.15 and 6.0 fixtures for both encoders, unknown values, labels, width, ordering, and the final newline. Materialize fixtures from the pinned programs as part of design validation. |
| `TestPeerInspectionRespectsShowGrant` | The real command dispatcher enforces message-specific per-peer scope, including wildcard, mixed selectors, disjoint apply/reload, two port identities, and empty matches. |
| `TestPeerInspectionUsesCurrentSessionFacts` | Distinct local/remote OPEN offers, message counts, prefix counters and session generation. |
| `TestShowNeighborBatchOrder` | A query observes earlier completed commands and writes before its own ACK, including ACK disabled. |
| `exabgp-bridge-show-neighbor.ci` | Migrated-style helper connected through TLS produces the actual reply data with a real peer and a down peer, while preserving a subsequent normal route or control request. |

## Subsystems changed

- `internal/exabgp/bridge` parses both command spellings and renders the selected profile.
- `internal/plugins/exabgp/bridgerun` uses the SDK query path and orders the reply with other script commands.
- `internal/component/bgp/plugins/cmd/peer` registers and authorizes the peer inspection query.
- `internal/component/bgp/reactor` supplies the observational data for peer inspection.
- `internal/component/plugin` carries the extra read-side facts through the existing introspector.

## Design presentation

### What changes

The wrapper answers a peer inspection request using current, authorized
Ze peer data. API 4 gets the agreed 5.0 format and API 6 gets the 6.0 array.
For API 6, an ordinary Idle peer shows `IDLE`, and an operator-shut Idle peer
shows `DISABLED`. Legacy configuration returns the supported, non-secret
settings of the selected peer.

### Before and after

| Script input and situation | Today | Proposed |
|----------------------------|-------|----------|
| `show neighbor summary` with one established peer and one down peer | `error` | The 5.0 summary header and two peer rows, then `done` with acknowledgments enabled. |
| `peer 192.0.2.1 show extensive` for a peer the operator shut down | `error` | One JSON array row for that peer, with `state` `down` and `fsm` `DISABLED`. |
| `show neighbor 192.0.2.1 configuration` on an authenticated peer | `error` | A stanza for that peer with its allowed settings, then `done`. |

### Alternatives set aside

| Approach | Trade-off |
|----------|-----------|
| Add an explicit view argument to `show bgp peer ... detail` | Reuses the detail route. Adds a response mode with its own authorization and schema to an existing query that serves the global daemon status view. |
| Add a scoped inspection command under the existing peer command provider (proposed) | Reuses the same producer and dispatch machinery, with a separate read shape and explicit scope. Adds one registration and a declared output shape. |

### Documents departed from

Design document derivation and independent judgment are pending.

### Choices for Thomas

On 2026-12-03 Thomas chose “Use the 5.0 format for API 4” when presented
with a 5.0 summary containing the down peer and a 4.2 summary excluding it.

The proposed legacy configuration view omits credentials and other scripts'
settings. An addressed legacy query uses exact remote-address matching in
every mode. These differences and the standalone refusal must be visible
when the design is presented for approval.

## Implementation Steps

1. Wiring. Register the peer read view under the peer command provider and
   connect a parsed wrapper query to its structured result. Make the wiring
   tests fail on the current refusal before implementing the view.
2. Observation and access. Add the snapshot fields and enforce the current
   command and target grants before returning authorized rows.
3. Rendering and sequencing. Reproduce the selected profiles using the
   reference fixtures. Verify selectors, errors, batch order and ACK
   behavior through the real wrapper. Update the compatibility and command
   references in the same work.

## Review Gate

| Round | Scope | Result | Evidence |
|-------|-------|--------|----------|

## Design work remaining

Collect reference replies for every profile and mode, including established
and down peers and unset values. Verify the session counter mapping and the
derived design document checks. Review the resulting design independently
before Thomas's terminal approval. The peer-state producer dependency
remains open.
