# Spec: ExaBGP bridge neighbor inspection

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Migrated ExaBGP scripts cannot inspect their BGP peers through the bridge. The wrapper refuses the existing process API command. |
| RFC gaps | - |
| Depends | - |
| Phase | 3/3 |
| Handoff | - |
| Updated | 2026-12-06 |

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
- [ ] [Peer lifecycle and current state reasons](../../../docs/architecture/behavior/peer-lifecycle.md) (`spec-bgp-peer-state-fsm-and-reason`, closed)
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
| Peer-level authorization | `internal/component/plugin/server` `CompiledBus.MaySend`, `internal/component/bgp/reactor` `deliveryPeerPathForSettings`, `internal/plugins/exabgp/bridgerun` `deriveSendScope` | The compiled graph evaluates a message for a canonical target. The wrapper's route scope prioritizes the `cli:send bgp` rule. The `PermitSenderPeer` helper accepts an IP only. | Use the graph and the canonical peer path in the producer. The exact show target grant controls the result. |
| Command-owned data operation | `internal/component/command` `RegisterPipeFilters`, `ReadDispatchLine`, `partitionPipeChain`, and `ValidatedArgs.PipeOperations` | The plugin server's dispatcher calls the command parser and passes the declared operation to the handler with validated arguments. | Use the existing registration and argument path to select the scoped projection before the answer records are serialized. |
| Applied BGP settings | `internal/component/bgp/reactor` `GetConfigTree` and `PeersAndSkippedFromTree` | The running tree represents the applied configuration. The reactor snapshot walks built peers. The compiler reads resolved valid peer settings and separately reports skipped peers. | Join the authorized, resolved peer settings with the live snapshot to retain applicable configured-only rows. |
| Read-only graph preview | `internal/component/plugin/server` `PreviewDeliveryGraph`, `BuildDeliveryGraph`, and applied-config generation counter (`appliedGen` beside `txLock`), `internal/component/bgp/config` `disseminationPeersFromTree` | The configuration resolver produces canonical participant inputs. The preview delegates to the bus compiler. `txLock` is an exclusive write-transaction lock whose `tryAcquire()` fails concurrent operator commits immediately, so read commands must never acquire `txLock` directly. | Compile an unpublished read graph from captured peer and bus inputs under a read-side generation counter (`appliedGen`) bumped atomically on reload/rollback commit; refuse with retry-after-reload if a write transaction is active or `appliedGen` advances during compilation, without ever blocking operator commits. |
| Standalone response reader | `internal/exabgp/bridge` `muxRunner.Status` | Reads a verdict for standalone dispatch and gives a named refusal for a query that needs payload data. | Retain the named refusal pattern unless the design calls for adding standalone payload handling. |
| API process reply modes | `internal/exabgp/bridge` `StatusInJSON`, `StatusReply`, and `AckMode` | Selects status JSON for API 6 or a trailing `json`, formats the payload, and handles the terminator separately from the payload. | Reuse shared conventions. Keep the neighbor response distinct from the daemon status object and the asynchronous event envelope. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/exabgp-bridge.md` | Design decisions | Declared subsystems | "A peer with `rib from disable` answers a route refresh the way ExaBGP does: Ze re-sends the routes the scripts announced to it and its configured routes, and nothing else." | agrees | The inspection query reads peer state and session counters; route-refresh replay stays owned by the peer and bus configuration. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | Declared subsystems | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Both supported legacy releases use the 5.0 profile Thomas selected. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | Declared subsystems | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper; the bridge config section and the internal bridge" | agrees | The query uses the script’s ordinary bus endpoint and wrapper. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | Declared subsystems | "The routes of a migrated ExaBGP script skip the RIB, and the switch is on the bus, never on the BGP peer." | agrees | The query observes peers and session facts through the bus endpoint without changing route distribution or adding peer-level RIB switches. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | Declared subsystems | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5 `ready` using Ze's" | agrees | The new query uses structured command responses. UPDATE delivery continues through the existing event path. |
| `docs/architecture/core-design.md` | Design decisions | Declared subsystems | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux" | agrees | The wrapper reads peer state from BGP, outside data-plane admission. |
| `docs/architecture/core-design.md` | Design decisions | Declared subsystems | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload" | agrees | The wrapper reads the live reactor after startup and reload admission. |
| `docs/architecture/core-design.md` | Design decisions | Declared subsystems | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | The BGP peer snapshot reads no firewall capability. |
| `docs/architecture/core-design.md` | Design decisions | Declared subsystems | "Every data-plane selector names the plane it programs, `kernel` or `vpp`: `interface backend`, `firewall backend` and" | agrees | The wrapper uses BGP peer facts, independently of interface, firewall, and traffic-control backend naming. |
| `docs/architecture/core-design.md` | Design decisions | Declared subsystems | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Next-hop policy remains the responsibility of the export chain. |
| `docs/architecture/core-design.md` | Design decisions | Declared subsystems | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent exposed in" | agrees | The peer read uses snapshot values from the applied session settings. |
| `docs/architecture/core-design.md` | Design decisions | Declared subsystems | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into" | agrees | The query uses the existing daemon dispatch path for its own data route. |
| `docs/architecture/core-design.md` | Design decisions | Declared subsystems | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard" | agrees | The query reports peer and OPEN facts outside UPDATE forwarding. |
| `docs/architecture/core-design.md` | Design decisions | Declared subsystems | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop`" | agrees | The observational path does not derive route next hops. |
| `docs/architecture/core-design.md` | Design decisions | Declared subsystems | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on" | agrees | ExaBGP route commands keep the existing export policy path. |
| `docs/architecture/core-design.md` | Design decisions | Declared subsystems | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail," | agrees | The compatibility reply uses peer session facts. Existing config views own implied filter disclosure. |
| `docs/architecture/core-design.md` | Design decisions | Declared subsystems | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose" | agrees | The show operation observes the reactor that started under the normal service policy. |
| `docs/architecture/core-design.md` | Design decisions | Declared subsystems | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the" | agrees | Service-level admission happens before a peer query runs. |
| `docs/architecture/core-design.md` | Design decisions | Declared subsystems | "The two rows of 2026-11-26 above hold for the additional services only. The essential services, which are the" | agrees | The new read is routed to BGP only when the BGP command provider is loaded. |
| `docs/architecture/core-design.md` | Design decisions | Declared subsystems | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running: `sysctl`," | agrees | The query uses the existing command provider that is registered with the daemon. |
| `docs/architecture/core-design.md` | Design decisions | Declared subsystems | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers" | agrees | The peer query uses the reactor's published snapshots. Definition-change delivery keeps its peer-list contract. |
| `docs/architecture/core-design.md` | Design decisions | Declared subsystems | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is" | agrees | The query reports usable peer settings and the published state reason. |
| `docs/architecture/core-design.md` | Design decisions | Declared subsystems | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment," | agrees | The reply uses the applied peer state chosen by the reload owner. |
| `docs/architecture/core-design.md` | Design decisions | Declared subsystems | "A firewall term's `source-address` and `destination-address` are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | The peer inspection query reads BGP peer state and changes no firewall schema or editor syntax. |
| `docs/architecture/api/commands.md` | Design decisions | Declared subsystems | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it," | agrees | The view is a peer-detail data operation after a pipe. Existing peer grammar identifies the subject. |
| `docs/architecture/api/commands.md` | Design decisions | Declared subsystems | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it, or" | agrees | The command-owned operation projects and enriches the structured peer answer. |
| `docs/architecture/api/commands.md` | Design decisions | Declared subsystems | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed. If Ze cannot persist" | agrees | The query is observational and uses the current peer snapshot. |
| `docs/architecture/fleet-config.md` | Design decisions | Declared subsystems | "A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener at" | agrees | The query is handled on the device's ordinary bus endpoint. |
| `docs/architecture/fleet-config.md` | Design decisions | Declared subsystems | "Thomas chose" | agrees | The data operation reads the running Ze peer settings on that device. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Declared subsystems | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a" | agrees | SDK dispatch uses the declared command message and the current compiled bus filter. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Declared subsystems | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every subscribed network event" | agrees | The command answer and UPDATE event delivery use their existing transports. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Declared subsystems | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails," | agrees | The command operates after normal wrapper and BGP startup. |
| `docs/architecture/update-building.md` | Design decisions | Declared subsystems | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | The read path counts validated receive observations and writes no UPDATE. |
| `docs/architecture/update-building.md` | Design decisions | Declared subsystems | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write that carries the stored sent receipt" | agrees | The command acts as a local observation boundary between script lines. BGP refeed and replay keep their producers. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | Declared subsystems | "Record the exact count, latest reason and time for each peer and route refusal class. Update these together when a route" | agrees | The prefix counters record per-session NLRI observations. Refusal records have their own producers. |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | Declared subsystems | "The RIB owes no order between different prefixes it sends together: selected output to one destination owes no order between UPDATEs for different prefixes" | agrees | Peer inspection reads session counts and orders peers deterministically by address, port, and participant path; RIB prefix send order is untouched. |
| `docs/architecture/route-selection.md` | Design decisions | Declared subsystems | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block." | agrees | The wrapper reads the BGP peer snapshot. Route selection and connected next-hop resolution are owned by the RIB. |
| `docs/architecture/api/architecture.md` | Design decisions | Declared subsystems | "When `\| implied` modifies an existing config line (such as inserting automatic members into a `filters [ ... ];` list)," | agrees | The command view presents structured peer facts. It does not render implied configuration. |
| `docs/architecture/api/architecture.md` | Design decisions | Declared subsystems | "Everything on the bus is a participant named by its configuration path. A participant registers the messages it sends" | agrees | The wrapper is a named bus participant and uses a declared command. |
| `docs/architecture/api/architecture.md` | Design decisions | Declared subsystems | "A `send > to` list written on a participant replaces the destinations its messages have by registration; it never adds" | agrees | The daemon uses the current effective per-command send targets to authorize returned peers. |
| `docs/architecture/api/architecture.md` | Design decisions | Declared subsystems | "A `receive > from` list limits who may address a participant. Absent means everybody; present and empty means nobody" | agrees | Peer selection uses the sender’s command grant. The bus receives it under the normal compiled filter. |
| `docs/architecture/api/architecture.md` | Design decisions | Declared subsystems | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant: absent" | agrees | The daemon enforces the existing command allow-list before using the peer grants. |
| `docs/architecture/api/architecture.md` | Design decisions | Declared subsystems | "What is written on the participant and what is written in the `bus` section compile into one filter per participant. A" | agrees | The query uses the one compiled participant filter. |
| `docs/architecture/api/architecture.md` | Design decisions | Declared subsystems | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner. A" | agrees | The wrapper is an ordinary endpoint. It makes no arbitration decisions. |
| `docs/architecture/api/architecture.md` | Design decisions | Declared subsystems | "One display shows every registered default beside what the operator wrote, the defaults a written list replaced, and the" | agrees | The grant read uses the existing effective send rule and its diagnostic origin. |
| `docs/architecture/api/architecture.md` | Design decisions | Declared subsystems | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only, while continuing to require TLS on all non-loopback" | agrees | The query uses the plugin connection. gNMI transport is outside it. |
| `docs/architecture/api/architecture.md` | Design decisions | Declared subsystems | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer." | agrees | The query reads the compiled bus filter for peer authorization and adds no RIB or distribution setting on BGP peers. |
| `docs/architecture/config/syntax.md` | Design decisions | Declared subsystems | "The short form at the edge of the tree is a screen display only." | agrees | Legacy ExaBGP configuration output is formatted in the compatibility wrapper and leaves Ze's hierarchical config printer unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | Declared subsystems | "A list the printer groups into one multi-entry block prints its entry on the list's own line, on a screen an operator reads, values included" | agrees | The inspection query produces structured peer facts and ExaBGP compatibility replies without altering Ze's config printer. |
| `docs/architecture/config/syntax.md` | Design decisions | Declared subsystems | "A validation hint whose line is the line that opens a context (`peer edge {`, for a missing mandatory field or a duplicate remote address) is not shown in the view under that context's path" | agrees | The inspection query runs as a daemon command and does not change config-editor context views or validation hints. |
| `docs/architecture/config/syntax.md` | Design decisions | Declared subsystems | "A deactivated list entry never shares its key with another entry of the same list." | agrees | The query reads active resolved peer settings by canonical participant path and does not alter config key uniqueness or deactivation rules. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | Declared subsystems | "With no daemon running, a command that parses a config starts each declared external program in query mode, never its" | agrees | The query requires a running endpoint and uses the normal wrapper declaration. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | Declared subsystems | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support. This supersedes the dampening clause of the" | agrees | The new counters observe validated messages in the existing receive flow. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | Declared subsystems | "Interface and neighbor change re-advertisement runs the first flip immediately, then coalesces bursts behind a per-peer" | agrees | The peer query reads the reactor’s snapshot. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | Declared subsystems | "The unit of an interface or neighbor change re-advertisement is the candidate family toward the peer whose answer" | agrees | The query reports peers and does not schedule readvertisement. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | Declared subsystems | "A peer's link scope is published by the watch fan-out, the configuration reload and the establishment, each from the" | agrees | Configured address and transport facts come from the current peer producer. |
| `docs/guide/graceful-restart.md` | Design decisions | Declared subsystems | "Graceful Restart and Long-Lived Graceful Restart use symmetric `short-lived` and `long-lived` containers inside" | agrees | Report relevant configured and negotiated restart values from the session producer. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Declared subsystems | "we should use/store the hash of the yang we pre-compiled and check against it to prevent to use changed yang cache" | agrees | Use the peer command provider’s canonical declarations if its optional projected shape needs a YANG change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Declared subsystems | "A fresh download generates the built-in YANG cache on its first build. Git tracks the source and generator." | agrees | Use the generated YANG cache flow for source declarations. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Declared subsystems | "The interactive CLI and config editor follow shell key conventions: Ctrl+C cancels active overlays or confirmation" | agrees | The command is typed by a script and produces a normal response through the existing provider. |
| `docs/architecture/testing/interop.md` | Design decisions | Declared subsystems | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | The proposed wrapper proof uses the BGP test runtime requirements. |
| `docs/architecture/testing/interop.md` | Design decisions | Declared subsystems | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal. Thomas" | agrees | The test exercises show command data, a separate reference scenario from the historical FlowSpec comparison. |
| `docs/architecture/testing/interop.md` | Design decisions | Declared subsystems | "Repair the scoped VPN helper startup race in spec #4. Thomas chose" | agrees | The test adds positive show-reply assertions to its own scenario. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | Declared subsystems | "An install of Ze that is not a package lives under /usr/local, as the Filesystem Hierarchy Standard says, and several" | agrees | The wrapper runs the installed Ze entry point selected by the operator. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | Declared subsystems | "The launcher runs the latest installed version, unless an environment variable set in the shell that runs it names" | agrees | The compatible script API version is internal to the wrapper session. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | Declared subsystems | "The systemd unit that ze install systemd writes runs the launcher. In Thomas's words (voice-transcribed), asked what the" | agrees | The project’s standard Ze binary enters the wrapper. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | Declared subsystems | "Old versions are kept: installing a version removes no other. The ze script provides the uninstall, as ./le does." | agrees | The wrapper lifecycle uses the selected Ze executable. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | Declared subsystems | "The version commands take the spelling the CLI grammar requires (ai/rules/cli.md), with no exception for" | agrees | The script’s grammar is parsed in the compatibility layer. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | Declared subsystems | "There is no install.sh. The Linux tarball holds its files under the paths where they are installed, so extracting it" | agrees | The wrapper runs through the existing Ze endpoint entry point. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | Declared subsystems | "Ze does not require root to run. It runs as the ze user, provided the capabilities its programs need are available, and" | agrees | Read access comes from the endpoint's grants. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | Declared subsystems | "A first-release version directory holds ze alone: the VPP folder beside ze (/usr/lib/ze/<release>/vpp/ on a package" | agrees | This is a BGP compatibility query. |
| `docs/architecture/fleet-alarms.md` | Design decisions | Declared subsystems | "For a declared device that has never connected, Thomas chose" | agrees | Peer observations use the local session state, independently of fleet alarms. |
| `docs/architecture/web-interface.md` | Design decisions | Declared subsystems | "No default: refuse to start Looking Glass unless auth-mode (open, token, or user) is explicitly configured." | agrees | The script answers over its endpoint connection. |
| `docs/architecture/web-interface.md` | Design decisions | Declared subsystems | "Login form + session cookie (matching the web UI), plus header auth for scripts/programs." | agrees | The endpoint uses its bus credentials and compiled grants. |
| `docs/architecture/web-interface.md` | Design decisions | Declared subsystems | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | The endpoint checks per-peer authorization on the daemon. |
| `docs/architecture/web-interface.md` | Design decisions | Declared subsystems | "Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass dispatches (instead of" | agrees | The wrapper uses the process sender identity, with its own compiled grant. |
| `docs/architecture/web-interface.md` | Design decisions | Declared subsystems | "A browser that presents no credential to the web UI, or to a looking glass in `user` mode, is sent to the login page and" | agrees | Responses go to the helper's stdin. |
| `docs/architecture/web-interface.md` | Design decisions | Declared subsystems | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret` on every surface with" | agrees | The inspection handler relies on the same process identity as other bus requests. |
| `docs/architecture/web-interface.md` | Design decisions | Declared subsystems | "The looking glass is a public service that needs neither TLS nor authentication. In `open` mode it serves over plain" | agrees | This proposal uses the bus and does not expose a Looking Glass endpoint. |
| `docs/architecture/web-interface.md` | Design decisions | Declared subsystems | "The RFC 8522 API follows the same rule as the rest of the looking glass: in `open` mode it answers on every listener the" | agrees | The external script reads from its wrapper. The LG API owns its listener. |
| `docs/features/interfaces.md` | Design decisions | Declared subsystems | "`ze init` claims every discovered device by default, including the ones another program owns. `ze init --confirm` asks" | agrees | The query is read-only and runs against configured BGP peers. |
| `docs/features/interfaces.md` | Design decisions | Declared subsystems | "`ze init --confirm` takes only an explicit answer: `yes`, `y`, `no` or `n`. Anything else, an empty line included, is" | agrees | The query is read-only and runs against configured BGP peers. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | Declared subsystems | "An operational command token position after a shared prefix accepts fixed keywords or operator-supplied values. BGP" | agrees | The intent is expressed as a peer-detail pipe operation under the existing peer path. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | Declared subsystems | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`." | agrees | The selected BGP profiles are script formats inside the wrapper. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Declared subsystems | "The looking glass may serve plain HTTP, because what it publishes is public, and one looking glass serves HTTP and HTTPS" | agrees | The script endpoint uses the existing plugin transport. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Declared subsystems | "The web and looking glass use the shared `listenerTLSMaterial` precedence. The approved Fleet reload design shares" | agrees | The script endpoint uses the existing plugin transport. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Declared subsystems | "A certificate that cannot be presented never stops ze from starting. A web server whose certificate name does not" | agrees | The data operation requires the wrapper’s registered bus sender. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Declared subsystems | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener the operator configures," | agrees | The script receives its answer on stdin. |
| `docs/architecture/exabgp-bridge.md` | Facts | Pinned ExaBGP reference | "ExaBGP 4.2.25 and 5.0.15 serve `show neighbor` with three text modes. The 4.2.25 summary lists established peers. The 5.0.15 summary lists all reactor peers. An explicit `json` word in 5.0.15 requests an array of reactor peers regardless of mode or address." | agrees | Defines the legacy 5.0 reply and exposes the 4.2 summary difference. |
| `docs/architecture/exabgp-bridge.md` | Facts | Pinned ExaBGP reference | "ExaBGP API 6 answers `peer show` with one JSON array for every mode. API 4 on the same daemon requests JSON with a trailing `json`. The API 6 array includes configured neighbors without a live peer and uses an `fsm` field for the FSM label of each live peer." | agrees | Defines when the wrapper emits the JSON array and identifies the configured-only row. |
| `docs/architecture/exabgp-bridge.md` | Facts | Pinned ExaBGP reference | "ExaBGP 6.0 supplies `DISABLED` as the FSM label when the operator has disabled an Idle peer. ExaBGP 4.2.25 and 5.0.15 supply the FSM name in every case." | agrees | Defines the profile-dependent FSM label for the same native state. |
| `docs/architecture/exabgp-bridge.md` | Facts | Pinned ExaBGP reference | "The legacy `configuration` text reply can include the configured MD5 password and omits static routes." | agrees | The response allowlist gives the peer’s supported settings while keeping authentication fields private. |
| `docs/architecture/exabgp-bridge.md` | Facts | Pinned ExaBGP reference | "A bare ExaBGP 6.0 `peer show` can enumerate all configured neighbors. An explicit API 6 selector is resolved against the requesting service's peers." | agrees | The explicit selector is scoped to the script’s grant. The Ze wrapper also scopes the bare query. |
| `docs/architecture/exabgp-bridge.md` | Facts | Pinned ExaBGP reference | "ExaBGP 5.0.15 and 6.0 report message counts by kind and direction and reset them when the session closes. The 6.0 neighbor view also reports cumulative received and withdrawn NLRI counts for the session." | agrees | The snapshot ties its counter values to the sampled session. |
| `docs/architecture/exabgp-bridge.md` | Facts | Pinned ExaBGP reference | "ExaBGP 5.0.15 and 6.0 use a bare array for a JSON neighbor reply, with a top-level up/down state and a separate FSM label in each live row. The default plain acknowledgment follows the array on its own line." | agrees | The wrapper writes the bare payload before the normal acknowledgment. |
| `docs/architecture/exabgp-bridge.md` | Facts | Pinned ExaBGP reference | "ExaBGP 5.0.15 and 6.0 derive JSON up/down from nonzero whole-second uptime. When the peer is down, their duration field is the last reset time minus peer creation time." | agrees | The renderer uses the same up/down predicate and documents the difference in what Ze measures for down duration. |
| `docs/architecture/exabgp-bridge.md` | Facts | Delivery graph | "Ze uses canonical bus paths for named and grouped peers. The delivery graph drops the secondary IP path from both peers when two peers share an IP address." | agrees | Match the captured canonical path against the current command grant. |
| `docs/architecture/exabgp-bridge.md` | Facts | Delivery graph | "The server's graph preview reads bus configuration and endpoint declarations. During a reload those configuration inputs can be from a candidate that the daemon has not applied." | agrees | Take immutable inputs under the transaction admission guard and give those to the compiler explicitly. |
| `docs/architecture/exabgp-bridge.md` | `status` is answered by the bridge | Existing SDK query | "The peer list is read from `show bgp peer * detail`." | agrees | Use the status query pattern and give peer inspection an authorized projection. |
| `docs/architecture/exabgp-bridge.md` | `--encoder` says which format a script reads | Version detection | "The encoder is read together with the script's API version" | agrees | The wrapper selects the command profile with the same per-script API version. |
| `docs/architecture/api/commands.md` | A plugin declares a pipe operation the same way | Command data operation | "the plugin's counterpart of `RegisterPipeFilters`" | agrees | The built-in peer provider declares the observation operation on its existing path. |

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
| Messages | The existing detail result has directional OPEN, UPDATE, NOTIFICATION, KEEPALIVE, route-refresh and End-of-RIB values. Ze's `Peer.ClearStats` resets the per-kind values when its peer runner cleans up. ExaBGP resets them at session close. Verify a normal reconnect as well as peer removal before reusing each counter. |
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
| R-5 | Two Ze peers have the same address and different ports. | The address-keyed detail result overwrites a row or an IP-only grant check gives the wrong verdict. | Keep the canonical participant path with each identity through selection and producer authorization. Render one reply row for each permitted peer. |
| R-6 | A query executes out of order within one read batch. | A query after a control command reports the previous state. | Verify command ordering at the script entry point and define what the read observes when a prior accepted command settles asynchronously. |
| R-7 | The configured-only fallback repeatedly compiles the bus graph. | A normal live-only show request allocates or compiles a second graph. | Construct one read preview per eligible request only when a requested applied peer is absent from the live graph. Test an ordinary live-only query against the active graph. |
| R-8 | The read preview uses an in-flight grant that a reload later rolls back. | A query emits a configured-only peer during a paused candidate that would widen the endpoint's read scope. | Capture applied inputs with the transaction admission guard, then recheck their identities before serialization. Exercise the failed candidate and subsequent rollback with the same sender. |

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

Use the existing peer-detail command through the normal dispatcher and
CommandContext. Register a command-owned `session-facts` data operation that
projects the detailed answer as a structured list of authorized peer
sessions. The wrapper sends this operation on a fixed command path under
`cli:show bgp peer`. The argument is the validated read selector and carries
no free-form commands or pipe syntax.
Build it from the reactor's peer snapshot and the applied peer settings,
retaining one row for each peer identity. Order by numeric address, then
configured port and canonical participant path. The snapshot carries neutral BGP fields.
The wrapper applies the ExaBGP profile and writes the response to the script
using the existing answer and acknowledgment path.

### Selection and access

- The daemon captures the compiled bus graph and checks the current sender,
  full admitted `CommandContext.BusCLIMessage` under the `cli:show bgp peer`
  prefix and each live peer's canonical participant
  path through `CompiledBus.MaySend`. Take that path from the resolved peer
  settings as `deliveryPeerPathForSettings` does. An address or synthesized
  address alias gives no authority over another named peer on the same IP.
  Run the check before constructing the response. Any residual output
  formatting and record serialization see only the authorized projection.
  Missing graph or sender authority causes a refusal. If the effective graph
  changes before authorization has produced the response, discard that
  snapshot and retry once or return the scoped refusal.
- For API 6 and legacy configuration text, read resolved static peers
  from the immutable applied BGP tree, through `GetConfigTree` and the
  registered BGP configuration resolver. Match them to the live snapshot by
  canonical path and configured address and port. The active graph contains
  instantiated peers only, so a resolved peer with no live object needs a
  separate read grant. Compile a read preview with `BuildDeliveryGraph`
  using the live participants and missing resolved participants as input.
  Deduplicate ambiguous secondary IP aliases across that combined set using
  the reactor's `dedupSecondaryPaths` rule and keep the canonical paths.
  Apply the compiler's target verdict to the configured peer's canonical
  path using the full admitted command message.
- Capture the applied peer tree, bus config, endpoint declarations, active
  graph, exact requesting process registration, and an atomic/RWMutex-guarded
  applied-configuration generation counter (`appliedGen`) without acquiring the
  exclusive write-transaction `txLock` (acquiring `txLock` on a read command
  would let polling scripts fail concurrent operator commits via
  `txLock.tryAcquire()`). If a write transaction or compensation is currently
  active, refuse the read and tell the helper to retry after the reload
  settles. Compile the captured inputs outside any lock. Before handing the
  answer to the record writer, verify that no write transaction is active and
  that `appliedGen` and the sender identity are unchanged, or discard the
  response. A graph assembled with the live `PreviewDeliveryGraph` accessor can
  include candidate bus settings, so pass the captured inputs to the compiler.
  Keep the resulting read graph local to the request.
- A granted configured-only peer produces its configured addresses and ASNs
  in API 6 JSON, or its allowed settings in legacy configuration text. An
  incomplete skipped peer or addressless template contributes no result.
  Use the existing config diagnostics for skipped definitions. A refused
  graph preview cannot fall back to an unscoped configuration result.

The normal live query uses one compiled graph and one peer snapshot. Compile
one read preview only when a selected resolved peer needs the configured-only
fallback. Reuse existing validated session accounting for message counts and
NLRI iteration. The counter path must not allocate a temporary update or
decode the same NLRI again for this view.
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
- Enforce the same canonical per-peer authorization in `handleBgpPeerDetail`
  for non-operator / plugin senders (including the wrapper's `status` query via
  `show bgp peer * detail`): a restricted script (`send { to [ /bgp/peer/p1 ]; }`)
  must only see the peers its compiled `cli:show bgp peer` grant admits, never
  an unguarded global peer list that bypasses the isolation boundary. Operator
  callers continue to see all peers.

### Answer fields

| Output | Contract |
|--------|----------|
| API 4 summary | 5.0.15 header and six columns in the order above. Address and ASN have minimum widths 15 and 7, both left-aligned. Duration is right-aligned at 9. Lowercase FSM is left-aligned at 12. Sent and received UPDATE counts are right-aligned at 10. Include down peers with `down` as the duration. Format an available up duration at whole-second precision in the upstream day/hour/minute/second notation. |
| API 4 extensive | Use the 5.0.15 sections and order listed above. Show configured identities and both sides' OPEN identities, hold times, capability and family offers, per-direction ADD-PATH, and sent/received message counts. Preserve the 5.0.15 template's blank lines, field labels and padding in the reference fixtures. |
| API 4 configuration | Render an ExaBGP neighbor block for each selected configured peer. Allowlist neighbor address, configured local address, local AS, peer AS, router ID, hold time, passive mode, TTL settings, configured families and supported configured capabilities. Use the 5.0.15 spelling, ordering and omission rules for those fields. An automatic or absent value uses its upstream spelling. Omit authentication material and other processes' API configuration. This is an inspection view of the supported settings. |
| API 4 and 6 JSON | Emit one array with the selected profile's keys, ordering, scalar types and Python-style separators. Preserve the per-side maps. API 4 omits the 6.0-only prefix section. API 6 uses the configured-only row described above when no runtime peer exists. Use `[]` for an empty view. |
| FSM and duration | Map the six Ze FSM labels to `IDLE`, `CONNECT`, `ACTIVE`, `OPENSENT`, `OPENCONFIRM`, and `ESTABLISHED`. API 6 substitutes `DISABLED` only for `idle` with reason `operator-shutdown`. JSON `fsm` carries this name, and `state` carries `up` or `down` using the upstream whole-second duration rule. |
| OPEN data | Use the configured local address, AS, router ID and hold time for the local fields in both profiles. Read the admitted remote OPEN for peer ID and peer hold time. Local capabilities are configured, while remote capabilities come from the remote OPEN, except AS4 uses the negotiated result. The family map covers locally configured families. Its peer value is the common-family result, and its ADD-PATH values are the negotiated send and receive directions. Before OPEN, use unknown for the remote family and for ADD-PATH on families configured for it. Mark ADD-PATH disabled for families with no configuration. |
| Counts | Report OPEN, NOTIFICATION, KEEPALIVE, UPDATE and ROUTE-REFRESH by direction, followed by their sum. Both profiles reset these at session close. Count at the selected physical session's existing frame accounting points. The native peer aggregate includes OPENs from other admitted connections, including collision losers. Use counters from the selected session and keep late callbacks bound to their originating session. Count an End-of-RIB exactly once as an UPDATE in the corresponding direction. For API 6 prefixes, count accepted announced and withdrawn NLRI entries at the validated receive boundary before policy. Count each validated occurrence, including a re-announcement, and reset at the session boundary. |
| Capability rows | Both profiles order AS4, route refresh, multi-session, operational, ADD-PATH, extended message and graceful restart. JSON applies the template's `null` for unknown. The API 4 aggregate includes each remote-enabled capability, matching 5.0.15. API 6 requires both sides. Ze has no multi-session or OPERATIONAL producer. |
| Down duration | A runtime peer that has never established uses zero. A peer that has gone down uses elapsed time from the last established-session exit. This maps Ze's actual down duration into the legacy field. ExaBGP computes its value as last-reset time minus peer-creation time. |

### Reference reply observations

The 5.0.15 callback ran with two configured peers at `192.0.2.1` and
`192.0.2.10`, local address and router ID `192.0.2.100`, local AS 65000,
peer AS 65001 and 65002, and IPv4 unicast. The first peer was Established for
61 seconds and had sent seven UPDATEs and received two. The other was Idle.
The callback wrote a header and two summary rows, ending with `done`.
Extensive produced 65 lines and configuration produced 79 lines including
`done`. The configuration count includes upstream-only settings outside Ze's
allowlist. JSON produced one array and `done`.

The 6.0 pin ran through its `tests/api_daemon.py` command harness. Its first
peer was Established for 61 seconds with seven sent UPDATEs, two received
UPDATEs and eight received prefixes. The second was disabled by the helper
and showed `DISABLED`. Bare show and all three mode markers produced
identical payloads. Removing the second peer from the harness's live peer
table returned its configured-only address and ASN row. The exact key order
was `state`, `duration`, `fsm`, `local`, `peer`, `messages`, `capabilities`,
`families`, `add-path`, then `prefixes`. The nested endpoint entries ordered
`capabilities`, `families`, `add-path`, `address`, `as`, `id`, `hold`.
Message maps ordered `open`, `notification`, `keepalive`, `update`,
`refresh`, `total`.

A second 6.0 probe populated both OPENs. The local ID was `10.0.0.1` with
hold time 180 and the remote ID was `10.0.0.2` with hold time 90. The
local side enabled route refresh and offered IPv4 and IPv6 unicast. The
remote side advertised neither route refresh nor IPv6 unicast. The reply
showed the distinct router IDs and hold times, a false remote route-refresh
value, an IPv6 unicast local flag of true and remote flag of false, and a
common family list containing only `ipv4 unicast`. ADD-PATH read
`disabled` for each family in the test.

| Observed fixture | SHA-256 of the callback's lines joined with LF, including final LF |
|------------------|--------------------------------------------------------------------|
| 5.0.15 summary | `5119d2cefbf38f647ce23dd85676efbb8989867cffd907cae8a8041f00464d7c` |
| 5.0.15 extensive | `c107cb89f2973cb1a52a26b3977fd62cb98c70b29d49527470c5b018d8201a02` |
| 5.0.15 configuration | `f4140740d7a7535965dfdbfba2d35d63e1f333de50a88336e937129d286c3fb3` |
| 5.0.15 JSON | `fece6774e5f6e5422a071722cc3dddd1a86c9f73448f3378fc106d4340d0cb60` |
| 6.0 JSON | `ba804163ccb21bd897dc1aeaf34107769353646c6712586dcf2b6ac6cf89974c` |

The implementation agent works from the recorded contract and derives the
test fixtures from the pinned command harness. Save only the reference
responses used as assertions, with their synthetic input and pin in the
test. The upstream program is the reference producer.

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
| Script stdout, ExaBGP commands | External helpers write text. The endpoint's script reader and `Bridge.pluginToZebgp` feed `ScriptLines.Batch`. The repository consumers found by searching Go, Python, shell, `.run`, and `.ci` for `peer show`, `show neighbor`, and addressed `show` forms are the Python `api-v6-comprehensive.run` and Go `comprehensiveCommands` helpers. | Both callers recognize the same grammar. Standalone responds with the named refusal. Replace the helpers' acceptance-only checks with body assertions wherever they test successful neighbor inspection. |
| Script stdin, ExaBGP replies | `AnswerBatch` and each wrapper writer produce the bytes. Migrated helpers, the comprehensive helpers, and test fixtures consume them. | Add neighbor payloads and keep the existing newline and acknowledgment conventions. |
| Endpoint to daemon and back | `scriptRunner` and SDK `DispatchCommand` write the query through the standard socket command path. `dispatchCommandPeerResponse` invokes the registered peer handler and the SDK reassembles the answer records. The CLI and API use the same registered structured answer. | Declare the added data operation's answer fields and use the existing request and answer record framing. |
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
| AC-2 | API 4 uses `json` and API 6 uses bare show and each mode, with the event encoder set to text and JSON in separate runs. An applied static peer with a concrete address and a read grant has no live peer object and is absent from the active graph. | Each receives its profile's valid array. The API 6 array includes the configured-only record authorized by the read preview and separate live records authorized by the active graph. The same peer is visible as a legacy configuration stanza when selected. The active graph still holds only its original live peers. | A resolved configured-only peer survives only when its canonical grant permits the admitted message. Live rows may use upstream unknown values for missing observations. |
| AC-3 | One peer is operator-disabled and Idle, one is ordinarily Idle, and one is Established. | API 6 `fsm` is `DISABLED`, `IDLE`, and `ESTABLISHED` respectively. API 4 uses `IDLE` for both Idle peers, with lowercase labels in summary. | An unavailable FSM in a configured-only row uses the existing configured-only shape because there is no runtime peer to describe. |
| AC-4 | Two addresses share a prefix. Two named peer participants share one IP and different ports. The script has a read grant for exactly one participant at that IP. | A grant-scoped wildcard, exact address, qualified address, and mixed bracket selector return only the intended authorized rows in deterministic order. The other same-IP peer and its facts are absent before serialization. A scope reload that swaps the grants swaps the returned peer. | With both canonical participants granted and selected, both rows appear because the IP can name two distinct peers. |
| AC-5 | An allowed peer has a synthetic TCP authentication key and a second script is attached. | Configuration shows the peer's address, ASNs, router ID and family with the allowed settings. The authentication key and other script's settings do not appear in payloads or diagnostics. | Authentication and other endpoint settings stay private. BGP session visibility remains available to the querying helper. |
| AC-6 | Script mixes the query with other lines, turns off acknowledgments, sends a malformed selector, or invokes standalone mode. | A supported query emits its complete reply in sequence before its enabled acknowledgment. Turning acknowledgments off preserves replies. Malformed selectors and unsupported standalone queries give the appropriate refusal. | Valid adjacent route and control commands still dispatch because the query only separates runs at its own position. Other unknown commands retain the untranslated refusal. |
| AC-7 | Send distinguishable announcements, re-announcements, withdrawals and EORs. Force an overlapping OPEN that loses collision resolution, then replace the session and deliver a late callback from the previous one. | The API 6 prefix section matches the validated additions and withdrawals on the selected session and resets on replacement. The winner's OPEN and EOR each count once in their message categories. Losing OPENs and late observations from earlier sessions contribute nothing to the winner's counts or OPEN facts. | The ordinary native lifetime and RIB counters remain distinct queries because they describe peer history and current routes. |
| AC-8 | A configured-only and a live peer share an IP. Start a candidate reload that would grant the configured-only peer, pause after staging its bus inputs, then reject it. Send the query at each stage and after an accepted grant change. | The combined preview resolves canonical names even with a shared IP. The paused request reports reload in progress and reveals no candidate data. The rolled-back view includes the originally granted live peer. The configured-only row appears after the explicit grant is applied. | Authorized live rows remain visible in a settled view because live grants come from the active graph. An ambiguous secondary alias grants no read to either name. |

## Test plan

| Test | Proves |
|------|--------|
| `TestShowNeighborParsingAndProfiles` | Profile and mode selection, precise selectors, invalid input, and empty matches. |
| `TestShowNeighborReplyBytes` | Individual 5.0.15 and 6.0 fixtures for both encoders, unknown values, labels, width, ordering, and the final newline. Compare the retained reference replies and the documented Ze differences. |
| `TestPeerInspectionRespectsShowGrant` | The real command dispatcher enforces the canonical target grant, including two same-IP participants with different grants and swapping those grants on reload. |
| `TestPeerInspectionPreservesConfiguredOnlyRows` | A resolved applied peer absent from the live graph produces the four configured fields under the read-only preview. An unresolved or ungranted definition produces no row. Inspect both graphs so the test proves the read did not publish forwarding or event permissions. |
| `TestPeerInspectionRejectsStagedBusGrants` | Pause the reload at the candidate bus input write, inspect during the pause, after rollback and after later publication. Include a shared IP between the granted live peer and the configured-only candidate. |
| `TestPeerInspectionUsesCurrentSessionFacts` | Distinct local/remote OPEN offers, session-bound counts across a collision and reconnect, and one UPDATE count per End-of-RIB. |
| `TestShowNeighborBatchOrder` | A query observes earlier completed commands and writes before its own ACK, including ACK disabled. |
| `exabgp-bridge-show-neighbor.ci` | Migrated-style helper connected through TLS produces the actual reply data with a real peer and a down peer, while preserving a subsequent normal route or control request. |

## Blast Radius

A defect can misreport peer state, expose unauthorized peer data or reorder
the script's answer stream. The change observes the existing BGP packet
path and adds a script reply. The peer-state spec changes the data source and the
untranslated-command spec shares the parser and refusal path. Keep the new
query test independent of these specs' existing checks.

## Subsystems changed

- `internal/exabgp/bridge` parses both command spellings and renders the selected profile.
- `internal/plugins/exabgp/bridgerun` uses the SDK query path and orders the reply with other script commands.
- `internal/component/bgp/plugins/cmd/peer` registers and authorizes the peer inspection data operation.
- `internal/component/bgp/reactor` supplies the observational data for peer inspection.
- `internal/component/plugin` carries the extra read-side facts through the existing introspector.

### Integration Checklist

| Integration point | Applies? | Location or reason |
|-------------------|----------|--------------------|
| YANG schema | Yes | The peer command provider owns the existing peer-detail operation. Declare the optional structured session data alongside its answer shape. |
| YANG validation constraints | Yes | Reuse its peer selector and use bounded typed selector values. The command-owned data operation validates qualifiers before reading a snapshot. |
| YANG custom validators | N-A | The data operation uses the existing command argument binder and validates the legacy command in the wrapper parser. |
| CLI commands or flags | No | The wrapper handles the new script forms on its existing runner. |
| CLI grammar | Yes | Add the declared data operation after a pipe on the existing peer-detail path. |
| Editor autocomplete | Yes | The provider's pipe registration surfaces the new operation through the standard catalog and completion. |
| Functional API proof | Yes | `test/plugin/exabgp-bridge-show-neighbor.ci` exercises the launched wrapper. |
| Pipe completeness | Yes | The peer scope and projection are a command-owned operation. Keep the answer structured for generic formatting and downstream operators. |
| Environment registration | No | Use the existing API version and encoder settings. |
| Doctor check for runtime dependencies | No | The endpoint and command provider already require the daemon connection. |
| Doctor code for refusals | Yes | Bus admission and peer authorization use the existing plugin request refusal event and doctor code. Invalid helper input uses the existing command error response. Normalize an unreadable daemon reply into that existing failure path and avoid echoing reply data. |
| Prometheus counters | No | The required session counts are answer fields. |
| BGP family surface | No | The query observes existing family and capability registrations. |

Discovery is through the ExaBGP entry in `ai/INDEX.md`, the bridge architecture
page and the normal CLI pipe inventory. The provider's registry is the
authority for discovery and completion. Verify those entries with the pipe
operation and dispatcher tests. Lookup by source and document follows
`ai/CODE-TO-DOCS.md` and `ai/DOCS-TO-CODE.md`.

### Documentation Update Checklist

| # | Applies? | Evidence or update during implementation |
|---|----------|------------------------------------------|
| 1 | Yes | `features/exabgp-compatibility.md` describes the new proof at its experimental level. |
| 2 | No | The bus and API version settings already exist. |
| 3 | Yes | The command reference describes the peer-detail data operation and its scope. |
| 4 | Yes | `docs/architecture/api/commands.md` describes the peer data operation. Correct the legacy “Show Neighbor” example to distinguish the script reply from native Ze output. |
| 5 | Yes | `docs/guide/plugins.md` links to the wrapper's peer query behavior where it describes ExaBGP. |
| 6 | Yes | `docs/exabgp/exabgp-migration.md` and `docs/exabgp/exabgp-differences.md` document the profile, configuration allowlist and standalone behavior. |
| 7 | Yes | `docs/architecture/exabgp-bridge.md` describes the script's line reply and ACK order. The BGP wire format has no change. |
| 8 | No | The SDK uses its registered command dispatch and record answers. |
| 9 | No | The FSM vocabulary follows the dependency. The wrapper changes no RFC behavior. |
| 10 | No | Use the existing functional wrapper test harness. |
| 11 | Yes | The ExaBGP differences page names the exact legacy and authority differences. |
| 12 | Yes | The bridge page records the two runners, authorization and live field sources. |
| 13 | No | No route metadata field is consulted or added by the command. |
| 14 | No | The response counters have no Prometheus registration. |
| 15 | Yes | The existing peer command's declared pipe inventory gains the new view. Verify it through the standard catalog. |
| 16 | Yes | Use the derived anchor list to update claims affected by the edited source. In particular check the bridge query and peer detail sections in `docs/architecture/exabgp-bridge.md` and `docs/architecture/api/commands.md`. |
| 17 | Yes | Exercise the wrapper examples in the live helper test and check the command reference and migration examples. |

## Design presentation

### What changes

The wrapper answers a peer inspection request using current, authorized
Ze peer data. API 4 gets the agreed 5.0 format and API 6 gets the 6.0 array.
For API 6, an ordinary Idle peer shows `IDLE`, and an operator-shut Idle peer
shows `DISABLED`. Legacy configuration returns the supported, non-secret
settings of the selected peer.

The peer-detail handler (`handleBgpPeerDetail`) enforces the same canonical
per-peer bus authorization for non-operator plugin senders — including the
wrapper's `status` query — while operator callers continue to see all peers.
Read-only configured-peer graph previews check a non-blocking applied-config
generation counter (`appliedGen`) instead of acquiring the exclusive write
transaction lock (`txLock`), so polling scripts cannot fail concurrent operator
commits.

### Before and after

| Script input and situation | Today | Proposed |
|----------------------------|-------|----------|
| `show neighbor summary` with one established peer and one down peer | `error` | The 5.0 summary header and two peer rows, then `done` with acknowledgments enabled. |
| `peer 192.0.2.1 show extensive` for a peer the operator shut down | `error` | One JSON array row for that peer, with `state` `down` and `fsm` `DISABLED`. |
| `show neighbor 192.0.2.1 configuration` on an authenticated peer | `error` | A stanza for that peer with its allowed settings, then `done`. |
| `status` from a script restricted to one peer (`send { to [ /bgp/peer/p1 ]; }`) | Returns all peers via unguarded `show bgp peer * detail` | Returns only the peers admitted by the script's compiled `cli:show bgp peer` grant; operator callers still see all peers. |

### Alternatives set aside

| Approach | Trade-off |
|----------|-----------|
| Add a dedicated hidden read command to the peer provider | Reuses the producer and bus authorization machinery. Adds a command path for a different view of the same peer facts. |
| Declare a peer-detail data operation (proposed) | Reuses the producer and peer subject. Applies the narrower authorization and adds the read-side facts at the producer when the operation is present. This follows the established command-owned pipe mechanism. |

### Documents departed from

No departure is proposed from a Ze design decision. The upstream differences
are the scoped selector, the configuration allowlist, peer ordering, and the
use of actual Ze down duration.

### Choices for Thomas

On 2026-12-03 Thomas chose “Use the 5.0 format for API 4” when presented
with a 5.0 summary containing the down peer and a 4.2 summary excluding it.

The proposed legacy configuration view omits credentials and other scripts'
settings. An addressed legacy query uses exact remote-address matching in
every mode. These differences and the standalone refusal must be visible
when the design is presented for approval.

## Implementation Steps

1. Wiring. Register the data operation with the peer command provider and
   connect a parsed wrapper query to its structured result. Make the wiring
   tests fail on the current refusal before implementing the view.
2. Observation and access. Add the snapshot fields and enforce the current
   command and target grants before returning authorized rows.
3. Rendering and sequencing. Reproduce the selected profiles using the
   reference fixtures. Verify selectors, errors, batch order and ACK
   behavior through the real wrapper. Update the compatibility and command
   references in the same work.

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/exabgp-bridge-show-neighbor-f7b1ef99-07cf-44c6-91e9-ac79deb3d3aa.md` |
| `./le spec review check` | `review_gate: OK (43 code files, clean, hashes match tmp/review/exabgp-bridge-show-neighbor-f7b1ef99-07cf-44c6-91e9-ac79deb3d3aa.md)` |
| Rounds | 2 (Run 1: 3 ISSUEs fixed by `ze-work` closer `f17aeee0`; Run 2: CLEAN — 0 BLOCKER, 0 ISSUE, 0 NOTE by independent `research` reviewer `9f95479e`) |
| Reviewer lenses used | logic+wiring, security+edge-cases, design-documents, Go style 7-question pass, `/ze-review-spec` |

### Run 2 Verdict (Final)

- **Reviewer:** Independent `research` (`ze-read`) subagent `9f95479e-64ab-4d12-a10a-d95f3c0651c7`
- **Verdict:** `CLEAN (0 BLOCKER, 0 ISSUE, 0 NOTE)`
- **Checks verified:** Go style 7-question pass (zero peer-reachable panics, bounded retry loops, no transitional shims), `collectAuthorizedSessionFacts` shared-IP alias dedup + `appliedGen` TOCTOU guard, `asn.Parse` RFC 5396 asdot qualifiers, news fragment schema, citer cleanup, and all closure tables.

### Findings fixed

| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | ISSUE | `applyShowNeighborQualifier` parsed `local-as` and `peer-as` with `strconv.ParseUint(..., 10, 32)` instead of `asn.Parse`, failing `./le repo check` (`numberparse-allowlist`) and rejecting RFC 5396 asdot AS numbers in API 6 selectors. | `internal/exabgp/bridge/bridge_show_neighbor.go:applyShowNeighborQualifier` | Switched both cases to `asn.Parse(val)` (`internal/core/bgp/asn`) and added `api6-asdot-selector-qualifiers` regression subtest in `TestShowNeighborParsingAndProfiles` (`bridge_show_neighbor_test.go`). |
| 2 | ISSUE | `collectAuthorizedSessionFacts` passed selector-filtered `missingStatic` to `CompileReadOnlyDeliveryPreview` and skipped preview when `selectedMissingStatic` was empty, allowing an ambiguous `/bgp/ip/<addr>` alias grant to match a peer by name when an unselected configured-only peer shared that IP. | `internal/component/bgp/plugins/cmd/peer/session_facts.go:collectAuthorizedSessionFacts` | Passed `allMissingStatic` to `CompileReadOnlyDeliveryPreview` and triggered preview whenever `len(selectedMissingStatic) > 0` or `hasSharedIPWithMissing(selectedLive, allMissingStatic)` (preserving zero previews for normal live-only queries), with name-selector regression assertions in `TestPeerInspectionRejectsStagedBusGrants` (`peer_inspection_auth_test.go`). |
| 3 | ISSUE | Go style pass: type-suffixed names (`selectorStr`, `addrStr`, `rtStr`) and leftover Phase 1→2 transitional duplicate JSON keys (`hold-time`, `remote-as`, `messages`, `capabilities`) + dead decoder fallback branches. | `internal/component/bgp/plugins/cmd/peer/session_facts.go`, `internal/component/bgp/reactor/reactor_api_session_facts.go`, `internal/exabgp/bridge/bridge_show_neighbor.go` | Renamed variables to `selector`, `localAddr`, `restartTimeText`; removed transitional duplicate JSON keys and dead fallback DTO fields/branches. |

## Design approval

On 2026-12-03 an independent review identified three gaps in the proposed
projection. AC-2 now obtains configured-only settings and authorization
through the applied settings resolver and an unpublished graph preview.
AC-4 requires canonical participant authorization with one
authorized peer at a shared IP. AC-7 requires selected-session counters across
collision, End-of-RIB and reconnect. AC-8 adds the proof for staged and
rolled-back grants and for an ambiguous secondary IP alias. The independent
reviewer verified the targeted corrections in follow-up review.

Antigravity recorded an independent approval on 2026-12-03 for digest
`1b7572fde4c0ad1eb3cc762b06b49d864f0d549a87dcdb88269a81866b5fc701`.
Thomas approved that digest from his terminal on 2026-12-03 with the words
“I approve the ExaBGP neighbor inspection design”.

Updated 2026-12-05: the peer-state producer dependency (`spec-bgp-peer-state-fsm-and-reason`)
is now closed and shipped (`peer-state` and `state-reason` in `internal/component/bgp/plugins/cmd/peer/peer.go`,
`addPeerStateFields`). Follow-up review updates above closed the `status` authorization bypass in
`handleBgpPeerDetail` and replaced exclusive `txLock` acquisition on read paths with a non-blocking
`appliedGen` generation check; re-approve the updated digest before implementation.

Updated 2026-12-06: refreshed stale and newly added design-document rows and added the two December 5 refinements to the design presentation. An independent Antigravity judge (`antigravity+385ac2c7-913c-41bb-8d38-e5ac65c95521`) recorded approval for digest `2ad756a3009c68db9b1860a2e16c7826f76c02bd5083cad66e5138468d6a7929`. Thomas approved that digest from his terminal on 2026-12-06 with the words “I approve the updated ExaBGP neighbor inspection design”.

---

## Implementation Summary

### What Was Implemented
- **Reactor & plugin observation (`833803efdc`):** Added neutral session-inspection types (`PeerCapabilityOffer`, `PeerAddPathDirections`, `SessionMessageCounts`, `SessionPrefixCounts`, `AppliedPeerBusInfo`, `AppliedPeerInfo`, `AppliedPeerSettingsProvider`) on `internal/component/plugin/types_bgp.go`; selected-session atomic message counters (`sessionMessageCounts` hooked at `Session.observeReceivedFrame` and `observedBGPWriter.complete`, counting EOR once as UPDATE) and single-pass validated receive-boundary NLRI counters (`sessionPrefixCounts` inside `Session.checkPrefixLimits`); bidirectional negotiated ADD-PATH retention (`NegotiatedCapabilities.addPath`); `populateSessionFactsSnapshot` and `reactorAPIAdapter.AppliedStaticPeers` (allowlisted non-secret fields only, wired via `SetStaticPeersFromTreeFunc` in `CreateReactorFromTree`).
- **Non-blocking read preview & canonical per-peer authorization (`833803efdc` + closure fix):** Added `Server.AppliedGen`, `Server.ReloadInProgress`, `CaptureAppliedBusSnapshot`, `CompileReadOnlyDeliveryPreview` (with `dedupDeliveryPeerSecondaryPaths`, never mutating `Server.deliveryGraph`), and `VerifyAppliedBusSnapshot` in `internal/component/plugin/server/read_preview.go` without acquiring `Server.txLock`. Registered `session-facts` (`command.ArgNone`) on `show bgp peer detail` (`internal/component/bgp/plugins/cmd/peer/peer.go`), enforced canonical per-peer bus authorization in both `handleBgpPeerDetail` (`authorizeLiveDetailPeers`, closing the restricted-script `status` bypass) and `handleBgpPeerSessionFacts` (`collectAuthorizedSessionFacts`), with fail-closed zero-sender refusal and deterministic `(address, configured-port, canonical-path)` ordering.
- **ExaBGP bridge parser, renderers, batching, and tests (`d9e125a737` + closure fix):** Added API 4 `show neighbor [<ip>] [summary|extensive|configuration] [json]` and API 6 `peer [<selector>] show [summary|extensive|configuration]` parsing in `internal/exabgp/bridge/bridge_show_neighbor.go` (using `asn.Parse` for AS qualifiers, bypassing route-scoping `servedSelector`), ExaBGP 5.0.15 and 6.0 rendering in `internal/exabgp/bridge/bridge_show_neighbor_render.go` (`DISABLED` vs `IDLE`, non-secret configuration allowlist, pinned SHA-256 fixtures), `LineRunner.ShowNeighbor` batch settling in `internal/exabgp/bridge/bridge_lines.go`, standalone named refusal in `internal/exabgp/bridge/bridge.go` (`muxRunner.ShowNeighbor`), bus endpoint dispatch in `internal/plugins/exabgp/bridgerun/script.go` (`script.showNeighbor`), strengthened body assertions in `test/exabgp-compat/etc/run/api-v6-comprehensive.run` and `internal/le/interoplab/bgp/exabgp_helpers.go`, and promoted end-to-end TLS bus-endpoint proof `test/plugin/exabgp-bridge-show-neighbor.ci`.

### Bugs Found/Fixed
- **Restricted-script `status` global peer list leak:** Closed in `handleBgpPeerDetail` via `authorizeLiveDetailPeers` (`internal/component/bgp/plugins/cmd/peer/session_facts.go`), covered by `TestPeerInspectionRespectsShowGrant` and `test/plugin/exabgp-bridge-show-neighbor.ci` (`scoped.status`).
- **RFC 5396 AS-number parse violation in selector qualifiers:** Found by `./le repo check` in closure Step 5 Run 1 (`applyShowNeighborQualifier`); switched from `strconv.ParseUint` to `asn.Parse` and covered by `TestShowNeighborParsingAndProfiles/api6-asdot-selector-qualifiers`.
- **Single-name selector bypassing ambiguous IP-alias dedup across live + configured-only peers:** Found in closure Step 5 Run 1 (`collectAuthorizedSessionFacts`); fixed to pass `allMissingStatic` to `CompileReadOnlyDeliveryPreview` and trigger preview on shared-IP collision with missing static peers, covered by `TestPeerInspectionRejectsStagedBusGrants`.

### Documentation Updates
- `docs/architecture/exabgp-bridge.md` — documented `show neighbor` / `peer show` profiles, authorization, field sources, configuration allowlist, standalone refusal, and updated anchors (`internal/exabgp/bridge/bridge_show_neighbor.go`, `bridge_show_neighbor_render.go`, `internal/plugins/exabgp/bridgerun/script.go`, `internal/component/bgp/reactor/reactor_api_session_facts.go`, `internal/component/plugin/server/read_preview.go`).
- `docs/architecture/api/commands.md` — documented `show bgp peer <selector> detail | session-facts`, canonical per-peer authorization on `handleBgpPeerDetail`, and corrected the Show Commands section (`internal/component/bgp/plugins/cmd/peer/peer.go`, `session_facts.go`, `internal/component/plugin/server/read_preview.go`).
- `docs/guide/command-reference.md` — added `show bgp peer <sel> detail | session-facts` row (`internal/component/bgp/plugins/cmd/peer/session_facts.go -- handleBgpPeerSessionFacts`).
- `docs/guide/plugins.md` — documented `cli:show bgp peer` canonical per-peer authorization for external endpoints (`internal/component/bgp/plugins/cmd/peer/session_facts.go -- authorizeLiveDetailPeers, handleBgpPeerSessionFacts`).
- `docs/exabgp/exabgp-migration.md` & `docs/exabgp/exabgp-differences.md` — documented 5.0.15 API 4 / 6.0 API 6 neighbor inspection profiles, configuration allowlist, down-duration difference, and standalone refusal.
- `features/exabgp-compatibility.md` & `docs/features/exabgp-compatibility.md` — added `test/plugin/exabgp-bridge-show-neighbor.ci` to `Real-path tests` and documented bus-endpoint peer inspection.
- `website/changes/fragments/exabgp-bridge-show-neighbor.md` — operator-facing news fragment for weekly update / release notes.
- `plan/records/release-user-defects-by-impact.md` — cleared citer on row 57 (bare stem `spec-exabgp-bridge-show-neighbor`, status `closed`).
- `./le doc check all`: 0 issues in any of the 8 edited docs or our anchors (`checked 6524 code paths, 949 packages`; `All commands validated`; `Every command states its grammar in the model`; unrelated dirty-tree drift in `dataplane-features.md` and `request peer teardown` belongs to other sessions).

### Deviations from Plan
- None from the approved design (`2ad756a3009c68db9b1860a2e16c7826f76c02bd5083cad66e5138468d6a7929`).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `applyShowNeighborQualifier` used `strconv.ParseUint(val, 10, 32)` for `local-as` / `peer-as`. | Ze requires `asn.Parse` (`internal/core/bgp/asn`) for all AS numbers so RFC 5396 asdot/asdot+ spellings are accepted and `./le repo check` passes. | Closure Step 5 Run 1 (`./le repo check`) | Switched to `asn.Parse` and added asdot unit test. |
| approach | Phase 2 kept transitional Phase 1 JSON keys (`hold-time`, `remote-as`, `messages`, `capabilities`) in `session_facts.go` and Phase 3 left dead fallback branches in `bridge_show_neighbor.go`. | Compatibility shims are forbidden (`docs/contributing/ze-go-style.md`) and duplicate keys risk drift. | Closure Step 5 Run 1 Go style pass | Removed transitional keys and dead fallback branches. |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Answer ExaBGP `show neighbor` (API 4, 5.0.15 profile) in `summary`, `extensive`, `configuration`, `json`, and bare usage | Done | `internal/exabgp/bridge/bridge_show_neighbor.go:parseShowNeighborV4`, `bridge_show_neighbor_render.go:ShowNeighborReply` | Exact 5.0.15 formatting and pinned SHA-256 fixtures verified |
| Answer ExaBGP `peer [<selector>] show` (API 6, 6.0 JSON array) across bare/mode/text forms | Done | `internal/exabgp/bridge/bridge_show_neighbor.go:parseShowNeighborV6`, `bridge_show_neighbor_render.go:renderShowNeighborJSON` | Always emits JSON array; `text` ignored |
| API 6 `DISABLED` for `idle` + `operator-shutdown`, `IDLE` for ordinary Idle; API 4 always FSM name | Done | `internal/exabgp/bridge/bridge_show_neighbor_render.go:showNeighborFSMLabel` | Verified in unit and live `.ci` tests |
| Keep ExaBGP translation in compatibility wrapper; neutral BGP fields in daemon `session-facts` pipe | Done | `internal/component/bgp/plugins/cmd/peer/session_facts.go:handleBgpPeerSessionFacts`, `internal/plugins/exabgp/bridgerun/script.go:script.showNeighbor` | Zero ExaBGP formatting in daemon |
| Preserve ExaBGP process reply & ACK sequence (including `disable-ack`/`silence-ack`) | Done | `internal/exabgp/bridge/bridge_lines.go:ScriptLines.Batch`, `bridge_ack.go:AckMode.apply` | Earlier batch commands settle first; reply ahead of ACK |
| Enforce canonical per-peer bus authorization on `session-facts` and `handleBgpPeerDetail` (`status`), plus non-secret allowlist | Done | `internal/component/bgp/plugins/cmd/peer/session_facts.go:authorizeLiveDetailPeers,collectAuthorizedSessionFacts`, `internal/component/plugin/server/read_preview.go` | Non-blocking `appliedGen` guard, zero `txLock` acquisition |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestShowNeighborReplyBytes`, `test/plugin/exabgp-bridge-show-neighbor.ci` (`s4.summary`, `s4.extensive`, `s4.config`) | 5.0.15 SHA-256 summary, extensive sections, allowlisted configuration |
| AC-2 | Done | `TestShowNeighborReplyBytes`, `TestPeerInspectionPreservesConfiguredOnlyRows`, `test/plugin/exabgp-bridge-show-neighbor.ci` | API 4/6 JSON under both encoders; configured-only row via read-only preview without mutating active graph |
| AC-3 | Done | `TestShowNeighborReplyBytes`, `test/plugin/exabgp-bridge-show-neighbor.ci` (`s4.summary`, `s4.json`, `s6.json`) | `DISABLED` vs `IDLE` vs `ESTABLISHED` in API 6; `IDLE` in API 4 |
| AC-4 | Done | `TestShowNeighborParsingAndProfiles`, `TestPeerInspectionRespectsShowGrant`, `test/plugin/exabgp-bridge-show-neighbor.ci` (`scoped.*`) | Exact IP, same-IP multi-port canonical grant, reload swap, `status` scoping |
| AC-5 | Done | `TestShowNeighborReplyBytes/5.0.15-configuration-allowlist-and-zero-secrets`, `TestPeerInspectionUsesCurrentSessionFacts`, `test/plugin/exabgp-bridge-show-neighbor.ci` (`s4.config`) | MD5/TCP-AO secrets and sibling endpoints absent from payload and stderr |
| AC-6 | Done | `TestShowNeighborBatchOrder`, `TestStandaloneShowNeighborRefusesByName`, `TestShowNeighborParsingAndProfiles`, `test/plugin/exabgp-bridge-show-neighbor.ci` | Batch ordering, `disable-ack`/`silence-ack`, malformed selector refusal, named standalone refusal |
| AC-7 | Done | `TestPeerInspectionUsesCurrentSessionFacts` (`internal/component/bgp/reactor/session_facts_test.go`) | Distinct OPEN offers, collision loser excluded, EOR counted once as UPDATE, validated NLRI counts reset on replacement, late callbacks isolated |
| AC-8 | Done | `TestPeerInspectionRejectsStagedBusGrants`, `TestAppliedBusSnapshotNonBlockingAndDetectsInterveningChanges` | Paused reload refusal, rollback, deferred acceptance, shared-IP ambiguous alias rejection (wildcard and by-name), zero `txLock` blocking |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestShowNeighborParsingAndProfiles` | Done | `internal/exabgp/bridge/bridge_show_neighbor_test.go:69` | Covers profiles, modes, selectors, asdot ASNs, invalid inputs, empty matches |
| `TestShowNeighborReplyBytes` | Done | `internal/exabgp/bridge/bridge_show_neighbor_test.go:280` | Covers 5.0.15 SHA-256 fixtures, 6.0 JSON, secret exclusion, both encoders |
| `TestPeerInspectionRespectsShowGrant` | Done | `internal/component/bgp/plugins/cmd/peer/peer_inspection_auth_test.go:114` | Covers canonical grant, same-IP multi-port, reload swap, `status`, fail-closed zero sender |
| `TestPeerInspectionPreservesConfiguredOnlyRows` | Done | `internal/component/bgp/plugins/cmd/peer/peer_inspection_auth_test.go:285` | Covers configured-only preview, R-7 zero-preview live path, active graph immutability |
| `TestPeerInspectionRejectsStagedBusGrants` | Done | `internal/component/bgp/plugins/cmd/peer/peer_inspection_auth_test.go:408` | Covers paused reload, rollback, deferred acceptance, shared-IP alias (wildcard + by-name) |
| `TestPeerInspectionUsesCurrentSessionFacts` | Done | `internal/component/bgp/reactor/session_facts_test.go:42` | Covers distinct OPENs, ADD-PATH send/recv, collision, EOR, reconnect reset, late callbacks |
| `TestShowNeighborBatchOrder` | Done | `internal/exabgp/bridge/bridge_show_neighbor_test.go:660` | Covers batch settling, reply-before-ACK, `disable-ack`/`silence-ack`, adjacent commands |
| `TestStandaloneShowNeighborRefusesByName` | Done | `internal/exabgp/bridge/bridge_show_neighbor_test.go:34` | Wiring test row 2: named standalone refusal and bus endpoint fix |
| `exabgp-bridge-show-neighbor.ci` | Done | `test/plugin/exabgp-bridge-show-neighbor.ci` | Wiring test row 1: 80/80 PASS under load, promoted to `test/plugin/` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/exabgp/bridge/*` (`bridge_show_neighbor.go`, `bridge_show_neighbor_render.go`, `bridge_show_neighbor_test.go`, `bridge.go`, `bridge_ack.go`, `bridge_command.go`, `bridge_lines.go`, `bridge_neighbor.go`, `bridge_selector.go`, `bridge_status.go`, `bridge_v6_control.go`, `bridge_version.go`, `bridge_control_test.go`, `bridge_corpus_test.go`, `bridge_group_test.go`) | Done | Declared subsystem `internal/exabgp/bridge` |
| `internal/plugins/exabgp/bridgerun/script.go` | Done | Declared subsystem `internal/plugins/exabgp/bridgerun` |
| `internal/component/bgp/plugins/cmd/peer/*` (`peer.go`, `session_facts.go`, `session_facts_test.go`, `peer_inspection_auth_test.go`, `dispatch_test.go`, `mock_reactor_test.go`) | Done | Declared subsystem `internal/component/bgp/plugins/cmd/peer` |
| `internal/component/bgp/reactor/*` (`negotiated.go`, `peer_stats.go`, `reactor_api.go`, `reactor_api_session_facts.go`, `reload_tree.go`, `selected_refresh_eor.go`, `session.go`, `session_prefix.go`, `session_read.go`, `session_facts_test.go`) + `internal/component/bgp/config/loader_create.go` | Done | Declared subsystem `internal/component/bgp/reactor` + `CreateReactorFromTree` wiring |
| `internal/component/plugin/types_bgp.go`, `internal/component/plugin/server/*` (`server.go`, `delivery_graph.go`, `reload_tx.go`, `reload_compensation.go`, `read_preview.go`, `read_preview_test.go`) | Done | Declared subsystem `internal/component/plugin` |
| `internal/le/interoplab/bgp/exabgp_helpers.go`, `exabgp_helpers_test.go`, `test/exabgp-compat/etc/run/api-v6-comprehensive.run` | Done | Changed-wire census helpers strengthened with body assertions |
| `test/plugin/exabgp-bridge-show-neighbor.ci` | Done | Functional wiring proof |
| 8 documentation/feature pages + `website/changes/fragments/exabgp-bridge-show-neighbor.md` + `plan/records/release-user-defects-by-impact.md` | Done | Docs, news fragment, and citer cleanup |

### Audit Summary
- **Total items:** 31 (6 Task requirements, 8 ACs, 9 Tests, 8 File groups)
- **Done:** 31
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Answer ExaBGP 4.2/5.0 `show neighbor` (`summary`, `extensive`, `configuration`, `json`) in 5.0.15 format via bus endpoint | Functional + unit fixtures | `test/plugin/exabgp-bridge-show-neighbor.ci` (`s4.summary`, `s4.extensive`, `s4.config`, `s4.json`, 80/80 load PASS); `TestShowNeighborReplyBytes` SHA-256 `5119d2ce...` (summary) and `fece6774...` (JSON) |
| Answer ExaBGP API 6 `peer [<selector>] show` in 6.0 JSON array with `DISABLED` vs `IDLE`, session counters, and configured-only rows | Functional + unit | `test/plugin/exabgp-bridge-show-neighbor.ci` (`s6.json`, `s6.one`); `TestShowNeighborReplyBytes`; `TestPeerInspectionUsesCurrentSessionFacts`; `TestPeerInspectionPreservesConfiguredOnlyRows`; `TestComprehensiveProfileValidatesPeerShowBody` |
| Keep ExaBGP translation in wrapper and preserve reply/ACK ordering (including ACK disabled and standalone refusal) | Functional + unit | `internal/component/bgp/plugins/cmd/peer/session_facts.go` emits neutral kebab-case JSON; `TestShowNeighborBatchOrder`; `TestStandaloneShowNeighborRefusesByName`; `test/plugin/exabgp-bridge-show-neighbor.ci` (`s4.noack`, `s4.ann`, `s6.ann`) |
| Enforce canonical per-peer bus authorization and non-secret allowlist across `session-facts`, `status`, and reloads without blocking operator commits | Functional + unit | `TestPeerInspectionRespectsShowGrant`; `TestPeerInspectionRejectsStagedBusGrants`; `TestAppliedBusSnapshotNonBlockingAndDetectsInterveningChanges`; `test/plugin/exabgp-bridge-show-neighbor.ci` (`scoped.show`, `scoped.denied`, `scoped.status`, `s4.config` rejecting `SYNTHETIC-SHOW-NEIGHBOR-SECRET`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None — all in-scope Task requirements and AC-1 through AC-8 are implemented. | N/A | N/A |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/bgp/plugins/cmd/peer/session_facts.go` | Yes | `-rw-r--r--@ 1 thomas staff 30552 6 Dec 02:50 internal/component/bgp/plugins/cmd/peer/session_facts.go` |
| `internal/component/bgp/plugins/cmd/peer/session_facts_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 3670 6 Dec 01:33 internal/component/bgp/plugins/cmd/peer/session_facts_test.go` |
| `internal/component/bgp/plugins/cmd/peer/peer_inspection_auth_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 21969 6 Dec 02:50 internal/component/bgp/plugins/cmd/peer/peer_inspection_auth_test.go` |
| `internal/component/bgp/reactor/reactor_api_session_facts.go` | Yes | `-rw-r--r--@ 1 thomas staff 10138 6 Dec 02:50 internal/component/bgp/reactor/reactor_api_session_facts.go` |
| `internal/component/bgp/reactor/session_facts_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 11371 6 Dec 02:18 internal/component/bgp/reactor/session_facts_test.go` |
| `internal/component/plugin/server/read_preview.go` | Yes | `-rw-r--r--@ 1 thomas staff 8042 6 Dec 01:56 internal/component/plugin/server/read_preview.go` |
| `internal/component/plugin/server/read_preview_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 3784 6 Dec 01:00 internal/component/plugin/server/read_preview_test.go` |
| `internal/exabgp/bridge/bridge_show_neighbor.go` | Yes | `-rw-r--r--@ 1 thomas staff 31745 6 Dec 02:49 internal/exabgp/bridge/bridge_show_neighbor.go` |
| `internal/exabgp/bridge/bridge_show_neighbor_render.go` | Yes | `-rw-r--r--@ 1 thomas staff 24482 6 Dec 01:22 internal/exabgp/bridge/bridge_show_neighbor_render.go` |
| `internal/exabgp/bridge/bridge_show_neighbor_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 39344 6 Dec 02:50 internal/exabgp/bridge/bridge_show_neighbor_test.go` |
| `test/plugin/exabgp-bridge-show-neighbor.ci` | Yes | `-rw-r--r--@ 1 thomas staff 15358 6 Dec 01:28 test/plugin/exabgp-bridge-show-neighbor.ci` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | API 4 5.0.15 `summary`/`extensive`/`configuration` | `bridge_show_neighbor_render.go:renderShowNeighborSummary,renderShowNeighborExtensive,renderShowNeighborConfiguration`; `TestShowNeighborReplyBytes` SHA-256 `5119d2ce...`; `test/plugin/exabgp-bridge-show-neighbor.ci` L173-224 |
| AC-2 | API 4/6 JSON under both encoders + configured-only preview | `bridge_show_neighbor_render.go:renderShowNeighborJSON`; `session_facts.go:collectAuthorizedSessionFacts`; `read_preview.go:CompileReadOnlyDeliveryPreview`; `TestPeerInspectionPreservesConfiguredOnlyRows` + `TestShowNeighborReplyBytes` |
| AC-3 | `DISABLED` only for API 6 `idle`+`operator-shutdown` | `bridge_show_neighbor_render.go:showNeighborFSMLabel`; `test/plugin/exabgp-bridge-show-neighbor.ci` L182, 240, 262-265; `TestShowNeighborReplyBytes` L512-534 |
| AC-4 | Canonical per-peer auth, same-IP multi-port, exact selectors, `status` scoping | `session_facts.go:authorizeLiveDetailPeers,handleBgpPeerSessionFacts`; `bridge_show_neighbor.go:peerMatchesShowSelector`; `TestPeerInspectionRespectsShowGrant`; `test/plugin/exabgp-bridge-show-neighbor.ci` L276-294 |
| AC-5 | Non-secret configuration allowlist, zero MD5/sibling leaks | `reactor_api_session_facts.go:populateSessionFactsSnapshot,AppliedStaticPeers`; `bridge_show_neighbor_render.go:writeConfigurationPeer`; `test/plugin/exabgp-bridge-show-neighbor.ci` L221-223, 392 |
| AC-6 | Batch order, reply before ACK, ACK-disabled, malformed & standalone refusal | `bridge_lines.go:ScriptLines.Batch`; `bridge_ack.go:AckMode.apply`; `bridge.go:muxRunner.ShowNeighbor`; `TestShowNeighborBatchOrder`; `TestStandaloneShowNeighborRefusesByName` |
| AC-7 | Session-bound OPEN, message, EOR, and validated NLRI counters | `peer_stats.go:sessionMessageCounts,sessionPrefixCounts`; `session_read.go:observeReceivedFrame`; `selected_refresh_eor.go:observedBGPWriter.complete`; `session_prefix.go:checkPrefixLimits`; `TestPeerInspectionUsesCurrentSessionFacts` (20x `-race` PASS) |
| AC-8 | Non-blocking `appliedGen` guard, staged/rolled-back/deferred reload refusal, shared-IP alias dedup | `read_preview.go:CaptureAppliedBusSnapshot,CompileReadOnlyDeliveryPreview,VerifyAppliedBusSnapshot`; `session_facts.go:collectAuthorizedSessionFacts,hasSharedIPWithMissing`; `TestPeerInspectionRejectsStagedBusGrants` (including by-name regression); `TestAppliedBusSnapshotNonBlockingAndDetectsInterveningChanges` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Script launched by a Ze bus endpoint (`ze exabgp plugin`) | `test/plugin/exabgp-bridge-show-neighbor.ci` | Yes — read full 400-line `.ci`; runs 3 real TLS bus endpoints (`s4`, `s6`, `scoped`) against live `edge1` (`le test peer`), `downpeer`, and `shutpeer` (with MD5), verifies all replies + `daemon status` + subsequent BGP UPDATEs (`seq=2`, `seq=3`). |
| Script launched by standalone wrapper (`Bridge.pluginToZebgp`) | `TestStandaloneShowNeighborRefusesByName` (`internal/exabgp/bridge/bridge_show_neighbor_test.go:34`) | Yes — drives `Bridge.pluginToZebgp` end-to-end for both `show neighbor summary` and `peer show`, verifying zero `zeOut` dispatch, `error\n` to script stdin, and `errShowNeighborStandalone` + `CodeDoctorPluginRequestRefused` log. |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Thomas's 2026-12-03 decision in `docs/architecture/exabgp-bridge.md` ("Use the 5.0 format for API 4 neighbor inspection"); 4.2 vs 5.0 differences documented in `docs/exabgp/exabgp-migration.md` and `docs/exabgp/exabgp-differences.md`; 5.0.15 SHA-256 fixtures verified in `TestShowNeighborReplyBytes`. |
| A-2 | confirmed | `internal/exabgp/bridge/bridge.go:muxRunner.ShowNeighbor` logs `errShowNeighborStandalone` naming the bus endpoint fix and returns failed `BatchAnswer`; verified by `TestStandaloneShowNeighborRefusesByName` and documented in `docs/architecture/exabgp-bridge.md` and `docs/exabgp/exabgp-differences.md`. |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Feature declaration (`features/exabgp-compatibility.md`, `docs/features/exabgp-compatibility.md`) | Lists `test/plugin/exabgp-bridge-show-neighbor.ci` under `Real-path tests` and describes API 4/6 peer inspection | Yes (`./le doc check all` clean) |
| Command & API docs (`docs/architecture/api/commands.md`, `docs/guide/command-reference.md`) | Anchored to `peer.go`, `session_facts.go`, `read_preview.go`; distinguishes ExaBGP `show neighbor` from native `show bgp peer <sel> detail \| session-facts` | Yes (`./le doc check all` clean) |
| Bridge & migration docs (`docs/architecture/exabgp-bridge.md`, `docs/exabgp/exabgp-migration.md`, `docs/exabgp/exabgp-differences.md`, `docs/guide/plugins.md`) | Anchored to `bridge_show_neighbor.go`, `bridge_show_neighbor_render.go`, `bridgerun/script.go`, `reactor_api_session_facts.go`, `read_preview.go`, `session_facts.go` | Yes (`./le doc check all` clean) |
| News fragment (`website/changes/fragments/exabgp-bridge-show-neighbor.md`) | Front matter (`spec: exabgp-bridge-show-neighbor`, `topic: ExaBGP Migration`, `feature: exabgp-compatibility`) and six fixed headings | Yes |
| Citer cleanup (`plan/records/release-user-defects-by-impact.md:90`) | Repointed to bare stem `spec-exabgp-bridge-show-neighbor`, status `closed` (`./le spec citation OK`) | Yes |
| Non-applicable categories (config syntax, SDK protocol, RFC status, test harness, route metadata, Prometheus counters) | Grep over `git show --stat 833803efdc d9e125a737`: zero YANG config/RPC schema changes, zero `pkg/plugin/` wire changes, zero RFC-tagged unit edits, zero Prometheus registrations, zero new runtime dependencies needing doctor checks | Yes |
