# Spec: software-version-mode-implements-two-of-four

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Accepted `require` and `refuse` capability modes on `session/capability/software-version/mode` must enforce the promised RFC 5492 session outcomes instead of silently behaving as `enable` and `disable`. |
| RFC gaps | - |
| Depends | Owned by this spec per owner decision T-4 (2026-11-24) on `plan/release/fixes/spec-yang-single-source-of-truth.md`. Sibling `bgp/rib/adj-rib-*` half of the 2026-09-04 `unwired-feature.md` row is owned by `plan/release/fixes/spec-bgp-rib-state-subtree-has-no-producer.md`. The enum mapping check is documented in `docs/architecture/config/yang-config-design.md` under “Checking Go values against a YANG enumeration”. |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**What the operator is promised.** `session/capability/software-version/mode`
(`internal/component/bgp/plugins/softver/yang/ze-softver.yang`) uses the shared
`bgp:capability-mode` enumeration (`enable`, `disable`, `require`, `refuse`).
The capability container (`internal/component/bgp/yang/ze-bgp-conf.yang`) states
the contract for every capability under it: `enable` advertises with no
enforcement, `disable` neither advertises nor enforces, `require` advertises and
refuses the session with an RFC 5492 Section 3 Unsupported Capability
NOTIFICATION when the peer does not offer it, and `refuse` does not advertise
and refuses the session with Unsupported Capability when the peer offers it.

**What Ze does instead.** `extractSoftverCapabilities` and `parseSoftverSetting`
(`internal/component/bgp/plugins/softver/softver.go`) collapse the four values
into one boolean (`mode != modeDisable && mode != modeRefuse`). `require`
behaves as `enable` (a peer without code 75 stays up) and `refuse` behaves as
`disable` (a peer sending code 75 stays up). The reactor already enforces
`RequiredCapabilities` and `RefusedCapabilities` in `validateCapabilityModes`
(`internal/component/bgp/reactor/session_validation.go`), but `rpc.CapabilityDecl`
(`pkg/plugin/rpc/types.go`) carries only `Code`, `Encoding`, `Payload`, and
`Peers`, so no plugin-owned capability can declare an enforcement mode across
the plugin boundary. Furthermore, `Negotiated.CheckRequiredCodes`
(`internal/core/bgp/capability/negotiated.go`) maps only core-known capability
codes and defaults all other codes to `false`, so a plugin-owned code would
fail closed even when the peer advertised it.

**What closing it means.** Per owner decision T-4 (2026-11-24), implement
`require` and `refuse` on `software-version/mode` generically across the plugin
capability boundary:

1. Add an optional `mode` field (`CapMode`: `enable`, `require`, `refuse`;
   omitted means `enable`) to `rpc.CapabilityDecl` (aliased as
   `sdk.CapabilityDecl`) and `plugin.InjectedCapability`.
2. Carry `mode` through `capabilitiesFromRPC` and `CapabilityInjector`
   (refusing conflicting modes on the same code and scope; allowing omitted
   encoding/payload when `mode` is `refuse`, since refused capabilities are not
   advertised in local OPEN).
3. Propagate plugin-declared `required` and `refused` capability codes into
   `pluginCapabilitySnapshot`, `preparedOpen`, and `Session` OPEN validation
   (`validateCapabilityModes`), and include enforcement mode in
   `pluginDeclarationIndex` / `pluginDeclarationsKept` so live config reloads
   that tighten enforcement against a running session restart it cleanly.
4. In `Negotiated.CheckRequiredCodes`, check core capabilities through their existing capability-specific negotiation
   rules and evaluate any non-core (plugin-owned) required code via
   `n.PeerAdvertised(code)`, without hardcoding code 75 in core.
5. Update `bgp-softver` (its capability extractor and its YANG module) to parse all four
   modes (refusing unknown values), emit `CapModeRequire` with payload for
   `require` and `CapModeRefuse` without payload for `refuse`, and update the
   YANG `mode` description to state the enforced behavior.

This spec is the sole owner of `software-version/mode` runtime enforcement and
the `software-version/mode` half of the 2026-09-04 `unwired-feature.md` journal
row.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/api/process-protocol.md`, Stage 3 `declare-capabilities`
  → Decision: `CapabilityDecl` is the published wire contract for plugin OPEN injection, internal and external alike
  → Constraint: adding an optional `mode` field with `omitempty` preserves wire compatibility for third-party plugins that omit it
- [ ] `docs/architecture/behavior/fsm-open-sent.md` and `docs/architecture/behavior/peer-lifecycle.md`
  → Decision: `validateCapabilityModes` enforces `RequiredCapabilities` and `RefusedCapabilities` on OPEN receipt; `pluginCapabilitiesKept` decides reload swap vs restart from the frozen OPEN proposal
  → Constraint: a reload that changes enforcement mode for a peer whose OPEN violates the new mode must restart the session rather than hot-swapping
- [ ] `docs/architecture/core-design.md`, Section 2 and Section 19
  → Decision: BGP core never hardcodes plugin capability codes; plugins register and declare capabilities generically
  → Constraint: `CheckRequiredCodes` evaluates plugin-owned codes generically via `PeerAdvertised` rather than adding a code-75 case
- [ ] `ai/doors/system.md`, `ai/doors/plugin-infra.md`, `ai/doors/bgp-engine.md`, `ai/doors/bgp-plugins.md`
  → Constraint: `pkg/plugin/rpc` and `pkg/plugin/sdk` are public API; external plugins must get identical enforcement over TLS RPC

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc5492.md` - Sections 3 and 5, Unsupported Capability NOTIFICATION
  → Constraint: NOTIFICATION error code 2 (OPEN Message Error), subcode 7 (Unsupported Capability), with Data carrying the causing capability TLV(s) encoded as in OPEN (from local OPEN for missing `require`, from peer OPEN for present `refuse`)
- [ ] `standards/rfc/short/draft-abraitis-bgp-version-capability.md` - Sections 3 and 4
  → Constraint: code 75 remains opt-in (default disabled when container absent); `draft` and `legacy` payload encodings remain unchanged

**Key insights:**
- `validateCapabilityModes` and `buildUnsupportedCapabilityDataCodes` already construct RFC 5492 Section 5 NOTIFICATION 2/7 data from `localCaps` (for missing required codes) and `peerCaps` (for present refused codes).
- `CheckRefusedCodes` already checks `n.peerCodes[code]` generically for any capability code; only `CheckRequiredCodes` had a closed map defaulting unlisted codes to `false`.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/plugins/softver/softver.go` - `parseSoftverSetting` sets `enabled: mode != modeDisable && mode != modeRefuse`, collapsing `require` to `enable` and `refuse` to `disable`; `extractSoftverCapabilities` emits a `CapabilityDecl` only when `enabled` is true
- [ ] `internal/component/bgp/plugins/softver/yang/ze-softver.yang` - `leaf mode` uses `bgp:capability-mode` with default `enable`; its `description` currently documents that `require` acts as `enable` and `refuse` acts as `disable`
- [ ] `pkg/plugin/rpc/types.go` and `pkg/plugin/rpc/enums.go` - `CapabilityDecl` has `Code`, `Encoding`, `Payload`, `Peers` and no enforcement `Mode` field
- [ ] `internal/component/plugin/registration.go` - `InjectedCapability` has `Code`, `Value`, `Plugin`, `PeerAddr`; `CapabilityInjector.planLocked` decodes payloads and checks `(code, value)` conflicts per scope
- [ ] `internal/component/plugin/server/startup.go` - `capabilitiesFromRPC` converts `rpc.DeclareCapabilitiesInput` into `*plugin.PluginCapabilities`
- [ ] `internal/component/bgp/reactor/peer.go` and `session_plugin_capabilities.go` - `Peer.pluginCapabilitySnapshot` turns every `InjectedCapability` into a wire `capability.NewPlugin` and indexes `(code -> values)` into `pluginCapabilitySnapshot.declarations`
- [ ] `internal/component/bgp/reactor/session_open_proposal.go` - defines `preparedOpen` (`message`, `settings`, `pluginDeclarations`) with no `pluginRequired` or `pluginRefused` fields yet
- [ ] `internal/component/bgp/grmarker/grmarker.go` - `SetRBit` copies code-64 entries via a struct literal omitting `Mode`, whereas `SetFBit` copies the full `plugin.InjectedCapability` struct before replacing `Value`
- [ ] `internal/component/bgp/reactor/session_negotiate.go` and `session_handlers.go` - `prepareOpen` freezes `proposal`; `session_handlers.go` passes `proposal.settings.RequiredCapabilities` and `RefusedCapabilities` to `validateCapabilityModes`
- [ ] `internal/component/bgp/reactor/session_validation.go` - `validateCapabilityModes` calls `neg.CheckRequiredCodes` and `neg.CheckRefusedCodes`, sending NOTIFICATION 2/7 via `buildUnsupportedCapabilityDataCodes` and closing the connection on mismatch
- [ ] `internal/core/bgp/capability/negotiated.go` - `CheckRequiredCodes` checks a 10-entry core map and defaults unlisted codes to `false`; `CheckRefusedCodes` checks `n.peerCodes[code]` for any code
- [ ] `internal/component/bgp/reactor/peer_settings_negotiation.go` - `pluginDeclarationsKept` restarts a session only when a code's wire value changed and the peer advertised that code

**Behavior to preserve:**
- `software-version` absent (no container configured): code 75 is neither advertised nor enforced (default disabled per draft Section 3).
- `mode enable` (default when container is present) and `mode disable`: exact existing OPEN advertisement, `draft`/`legacy` framing, and session behavior.
- Existing `CapabilityDecl` JSON payloads omitting `mode` behave identically to `enable`.
- Core capability `require`/`refuse` enforcement (`asn4`, `extended-message`, `route-refresh`, `graceful-restart`, `nexthop`, `add-path`) is unchanged.

**Behavior to change:**
- `software-version { mode require; }`: advertises code 75 and closes any session whose peer OPEN lacks code 75 with NOTIFICATION 2/7 carrying the local code-75 capability TLV.
- `software-version { mode refuse; }`: does not advertise code 75 and closes any session whose peer OPEN carries code 75 with NOTIFICATION 2/7 carrying the peer's code-75 capability TLV.
- Live config reload switching `software-version/mode` to `require` (when peer lacked code 75) or `refuse` (when peer advertised code 75) restarts the session so the new policy takes effect.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Reactor capability mode enforcement | `internal/component/bgp/reactor/session_validation.go` `validateCapabilityModes`, `buildUnsupportedCapabilityDataCodes` | Enforces `RequiredCapabilities` and `RefusedCapabilities`, emitting RFC 5492 Section 3/5 NOTIFICATION 2/7 | Extends: feeds plugin-declared required and refused codes into the same validator |
| Negotiated capability code checks | `internal/core/bgp/capability/negotiated.go` `CheckRequiredCodes`, `CheckRefusedCodes` | Checks required core codes against negotiated flags and refused codes against `n.peerCodes` | Extends: evaluates non-core required codes via `n.PeerAdvertised(code)` so plugin codes work without core hardcoding |
| Plugin capability injection | `pkg/plugin/rpc/types.go` `CapabilityDecl`; `internal/component/plugin/registration.go` `CapabilityInjector` | Carries plugin-declared capabilities from Stage 3 and reload verify into `Peer.pluginCapabilitySnapshot` | Extends: adds optional `Mode` (`CapMode`) to `CapabilityDecl` and `InjectedCapability`, with conflict checking and non-advertised `refuse` entries |
| Immutable OPEN proposal | `internal/component/bgp/reactor/session_open_proposal.go` `preparedOpen` | Freezes `message`, `settings`, and `pluginDeclarations` for OPEN admission and reload comparison | Extends: retains `pluginRequired` and `pluginRefused` slices alongside `pluginDeclarations` (with enforcement mode) so `validateCapabilityModes` and reload comparison read one frozen proposal |
| GR restart flag rewriting | `internal/component/bgp/grmarker/grmarker.go` `SetRBit`, `SetFBit` | Rewrites R and F bits on injected code-64 capabilities inside the restart window | Extends: updates `SetRBit` to copy the full `plugin.InjectedCapability` struct (matching `SetFBit`) so `Mode` is preserved across restart-flag rewriting |
| Reload capability swap decision | `internal/component/bgp/reactor/peer_settings_negotiation.go` `pluginCapabilitiesKept`, `pluginDeclarationsKept` | Decides whether a running session can keep running or must restart when plugin declarations change on reload | Extends: checks enforcement mode changes against `peerCaps` so tightening to `require` or `refuse` restarts violating sessions |
| Softver capability extractor | `internal/component/bgp/plugins/softver/softver.go` `parseSoftverSetting`, `extractSoftverCapabilities` | Parses `software-version` container and emits code 75 `CapabilityDecl` entries | Extends: maps all four `capability-mode` values (`enable`, `disable`, `require`, `refuse`) instead of collapsing to a boolean |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | the door every change reads | "A change under `pkg/` is a change to a published contract. A type, a field, a callback name and the bytes on the wire all count. The SDK stays generic and carries no plugin-specific code" | agrees | Adding optional `Mode` (`omitempty`) to `rpc.CapabilityDecl` is generic across all plugins, carries no softver-specific logic, and updates `docs/plugin-development/protocol.md` and `docs/architecture/api/process-protocol.md` in the same change |
| `docs/architecture/api/ipc_protocol.md` | One encoding, both directions | the // Design: page of files under `pkg/plugin/rpc/` | "Stage 3 `declare-capabilities` carries the BGP capabilities a plugin injects into OPEN and names no wire shape" | agrees | Optional `mode` on `CapabilityDecl` preserves the Stage 3 framing and command-answer encoding unchanged |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | the // Design: page of files under `pkg/plugin/rpc/`, `pkg/plugin/sdk/`, `internal/component/plugin/` and `internal/component/plugin/server/`; a page the Documentation Update Checklist updates | "A reload replaces the Stage 3 declaration through the config-verify answer." | agrees | Extends `CapabilityDecl` with optional `mode` (`omitempty`) on both Stage 3 `declare-capabilities` and reload `config-verify` answers, updating this page's Stage 3 `DeclareCapabilitiesInput` prose (while `docs/plugin-development/protocol.md` updates the `CapabilityDecl` field table) |
| `docs/architecture/core-design.md` | 18a. BGP Peer Reload: Swap or Restart | the // Design: page of files under `internal/component/bgp/reactor/`, `internal/component/bgp/plugins/softver/` and `internal/component/bgp/grmarker/`; a page the Documentation Update Checklist updates | "The Session's admitted remote OPEN is visible to this check before negotiation advances; a changed capability the remote did not advertise can remain." | departs | AC-4 tightens the reload rule: a changed capability whose mode becomes `require` when the remote did not advertise that code cannot remain and must restart the session so `validateCapabilityModes` rejects it with NOTIFICATION 2/7; this spec updates section 18a in the same change |
| `ai/doors/plugin-infra.md` | Who depends on it from outside | the door covering `pkg/plugin/rpc/`, `pkg/plugin/sdk/`, `internal/component/plugin/` | "A field or method name in `rpc` is wire, not Go: renaming a JSON tag breaks every plugin written in another language." | agrees | Preserves all existing `CapabilityDecl` JSON fields and adds `"mode"` as optional with `omitempty` so existing plugins in any language continue working unchanged |
| `docs/architecture/wire/capabilities.md` | Capability Defaults | the // Design: page of files under `internal/core/bgp/capability/` | ""Absent" means the capability is not advertised and has no enforcement — it's as if it doesn't exist. Setting it to `enable`, `require`, or `refuse` activates it." | agrees | Brings Software Version (code 75) into compliance with this documented contract so `require` and `refuse` enforce session outcomes while absent stays disabled |
| `ai/doors/bgp-engine.md` | Boundaries | the door covering `internal/core/bgp/capability/`, `internal/component/bgp/reactor/` and `internal/component/bgp/grmarker/` | "Never name a plugin package from the reactor." | agrees | Reactor reads generic `InjectedCapability.Mode` from the capability injector and `capability.CheckRequiredCodes` evaluates non-core codes generically with zero reference to `softver` or code 75 |
| `docs/architecture/behavior/peer-lifecycle.md` | One immutable proposal for each OPEN | the // Design: page of files under `internal/component/bgp/reactor/`; a page the Documentation Update Checklist updates | "Successful semantic admission retains the immutable remote OPEN under the Session lock before negotiation advances. Reload therefore judges a pending connection against its own accepted capabilities, including the rule that a changed declaration may remain when the peer did not advertise that code." | departs | Extends `pluginCapabilitySnapshot` and `preparedOpen` immutably, but AC-4 changes the unconditional rule that a changed declaration may remain when the peer did not advertise that code: reloading from `enable` to `require` when the peer omitted the code must restart the session; this spec updates this section in the same change |
| `docs/architecture/behavior/fsm-open-sent.md` | What `handleOpen` actually validates before firing `EventBGPOpen` | the // Design: page of files under `internal/component/bgp/reactor/` | "`validateCapabilityModes(...)` enforces `RequiredCapabilities` and `RefusedCapabilities`." | agrees | Feeds plugin-declared required and refused codes directly into `validateCapabilityModes` at this exact validation step |
| `docs/architecture/config/syntax.md` | Capability Section | anchored to files under `internal/component/bgp/reactor/` and `internal/component/plugin/` | "All capabilities support a four-mode vocabulary, declared once as the `capability-mode` typedef and reused by every mode leaf under `capability`" | agrees | Implements the documented four-mode `capability-mode` enforcement table (`enable`, `disable`, `require`, `refuse`, lines 1473–1478) for `software-version/mode` and honors the unknown-word refusal rule (lines 1550–1552: refusing any mode word outside that vocabulary rather than defaulting to `enable`) |
| `ai/doors/bgp-plugins.md` | Where it sits | the door covering `internal/component/bgp/plugins/softver/` | "The in-tree plugins hold no privilege over a third-party one" | agrees | `bgp-softver` declares `require` and `refuse` through the exact same `CapabilityDecl.Mode` wire field available to every third-party plugin |
| `ai/doors/le-tooling.md` | Boundaries | the door covering `test/plugin/` | "Run one package through `./le test unit pkg path <dir>/ [run <regex>] [vet]`, which takes the tags from the toolchain." | agrees | Goal Gates and Deliverables use `./le test unit pkg path` and `./le test functional plugin` with no `./le verify` command |
| `docs/plugin-development/protocol.md` | Stage 3: Capabilities (Plugin to Engine) | a page the Documentation Update Checklist updates | "Plugin sends `ze-plugin-engine:declare-capabilities` with a `DeclareCapabilitiesInput`" | agrees | Updates the `CapabilityDecl` field table in this section to document optional `"mode"` (`enable`, `require`, `refuse`; default `enable`) |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included" | agrees | Does not add or alter any CLI command or pipe operation |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it" | agrees | Does not alter pipe operations, command replacements of them, or any command answer shape |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "When `\| implied` modifies an existing config line (such as inserting automatic members into a `filters [ ... ];` list), it keeps the line intact and places an inline `# implied: ...` comment on the same line after the statement naming what was added and why, rather than placing a comment only above the line or splitting the list across multiple lines. In Thomas's words (2026-11-23): "No, it should be on the same line and say what was added"." | agrees | Does not touch `\| implied` rendering |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path. A participant registers the messages it sends and receives, events and commands alike, and with nothing written that registration is what runs" | agrees | `bgp-softver` keeps its existing bus participant registration unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `send > to` list written on a participant replaces the destinations its messages have by registration; it never adds to them. Present and empty means nobody" | agrees | Does not modify bus `send > to` filtering |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `receive > from` list limits who may address a participant. Absent means everybody; present and empty means nobody" | agrees | Does not modify bus `receive > from` filtering |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant: absent means everything declared, empty means nothing. The bus enforces them when it receives the message" | agrees | Does not modify bus message allow-lists |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the participant and what is written in the `bus` section compile into one filter per participant. A disagreement between the two places, or between an allow-list and a destination on one participant, is refused at commit naming both lines" | agrees | Does not modify bus filter compilation |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner. A plugin that must not duplicate another limits itself" | agrees | Capability conflict checking in `CapabilityInjector` already refuses conflicting capability declarations per code/scope and does not add bus arbitration |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote, the defaults a written list replaced, and the line that produced each effective entry" | agrees | Does not modify bus display output |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter" | agrees | Reuses the existing `ze-plugin-engine:declare-capabilities` engine operation without adding a new undeclared operation |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every subscribed network event losslessly" | agrees | Does not modify event delivery queues or overflow handling |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP. Two host-side uses stay accepted, so that mixed setups remain possible once VRFs are added: a `fib kernel` block beside a `fib vpp` block, which programs the Linux route table for the router's own traffic, and `sysctl`, which sets the Linux kernel's own tunables. A `fib kernel` block with no `fib vpp` block beside it is refused, for now." | agrees | BGP capability enforcement is data-plane agnostic and leaves VPP/kernel gating untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Does not modify data-plane mismatch validation |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP. The `ze:backend` annotation of `flow-offload` is deleted with theirs; `flow-offload` stays refused on VPP because VPP has no flowtable and the `flowtable` list keeps its `ze:backend "kernel"` annotation." | agrees | Unrelated to VPP firewall verification; untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs, `kernel` or `vpp`: `interface backend`, `firewall backend` and `traffic control backend` take `kernel` where they took `netlink`, `nft` and `tc`, and each defaults to `kernel`; the `fib` blocks already name `kernel` and `vpp`. The plane a registration declares and the value a `ze:backend` annotation names are the same word. A second implementation on the same plane, such as eBPF, takes a value of its own when it exists. In Thomas's words (voice-transcribed): "should tc and netfilter be renamed to kernel? so we have vpp and kernel?", then "please do it"." | agrees | Does not touch data-plane selector vocabulary |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration (`session { next-hop }`). Ze automatically appends `next-hop auto` at the end of the export chain when no earlier export filter has already set a next-hop outcome (`self`, `unchanged`, or an explicit address), so ordinary eBGP rewrites to self while iBGP and route-server clients preserve the received next hop. In Thomas's words (voice-transcribed): "I would think that all the rewrite should be in the prefix export and not under configuration. I believe we should automatically add to the export prefix list the auto at the end of the list if not defined with something else. So if no one, for example, used a self or unchanged, we should automatically change it on eBGP. Because otherwise we have two ways to modify packets on the way out to the peer.", then "Unify into the export chain it is the way I want it."" | agrees | Does not touch egress next-hop policy or `session { next-hop }` |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | Does not touch export chain next-hop configuration |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain` (parallel to `loop-detection`), never external plugin RPCs or a `pkg/plugin/rpc.FilterInsertion` tail extension. Config loading appends `next-hop:auto` at the tail of every export chain unless an unconditional `next-hop:self`, `next-hop:unchanged`, or `next-hop:auto` is already present, leaving `Policy.Configured()` false for unconfigured chains; operators override via `next-hop:unchanged`, and `inactive:next-hop:auto` is refused. Selected by Thomas on 2026-11-23 ("Option A: Built-in BGP engine step appended at config compile time (like loop-detection; zero RPC; override via next-hop:unchanged, no inactive:next-hop:auto)")." | agrees | Does not touch `policychain.Chain` or `FilterInsertion` |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding while the auto-appended trailing `next-hop:auto` acts only when next-hop is still unset. For a whole-UPDATE raw override (`wireOverride`), Ze compares each emitted next-hop field against the received UPDATE (matching `forward_med.go` provenance): trailing `auto` is skipped only when the raw override changed the next-hop bytes or an earlier chain member already selected `unchanged`/`self`/explicit. Selected by Thomas on 2026-11-23 ("Option A: Provenance check on raw overrides (like MED): skip trailing auto only when the raw override changed the next-hop bytes or an earlier member set unchanged/self")." | agrees | Does not touch export chain folding or raw override provenance |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress-only next-hop modes (`self`, `unchanged`, `auto`), whether written as built-in `next-hop:*` refs or inside `policy { statement }`, are refused on import chains at config load" | agrees | Does not touch `policychain.Sets.NextHop` |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes (static config routes, ExaBGP `announce`, API announcements). Explicit export-chain next-hop actions (`next-hop:self`, `modify { set { next-hop ... } }`) apply uniformly to both forwarded and locally originated routes. Selected by Thomas on 2026-11-23 ("Option A: Trailing next-hop:auto applies to forwarded routes only (preserves static/ExaBGP/API explicit next-hop); explicit next-hop:self / modify next-hop applies to both forwarded and originated routes")." | agrees | Does not touch route origination or forwarding next-hop rewriting |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam carrying direction, position, reference and `implied-by` reason so `\| implied` displays every extra chain member alongside the operator's written filter list. In Thomas's words (2026-11-23): "Can you make sure that \| implied show the extra chain members when it displays the filter ?"." | agrees | Does not touch implied filter publication |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose configuration cannot be served is not started, ze runs with its other services, and the service is reported with its fix by an error line in the log under a doctor code and by `ze doctor` under the same code. Examples are a web certificate name that does not resolve, a looking-glass `server` entry with no certificate to present, and a looking-glass address list that does not parse. Where a service has several endpoints, only the endpoint that cannot be served stays down and the others serve. A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve. In Thomas's words (voice-transcribed): "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; asked about a reload, "reload stay refused"; asked "Should only that endpoint stay down while the others serve", "yes". The reason is that a daemon that does not start brings up no networking, so the operator cannot reach the box to correct it." | agrees | Preserves `ze start` behavior and keeps invalid reload candidates refused whole (via `CapabilityInjector` atomic replacement) |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP "is refused at daemon start", is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix. A commit, a reload and `ze config validate` still refuse such a configuration, by the same verdict as before. Thomas was asked whether the rule that ze always starts replaces the refusal at start, "(a) yes, ze starts, that feature stays off and ze doctor reports the mismatch, while commit and reload still refuse it; (b) no", and answered "2a" (voice-transcribed). The reason is the one of the row above: a daemon that does not start brings up no networking, so the operator cannot reach the box to correct the mismatch." | agrees | Does not modify kernel/VPP startup mismatch behavior |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-11-23 | "With no daemon running, a command that parses a config starts each declared external program in query mode, never its run loop, and validates against its declaration" | agrees | `bgp-softver` Stage 1 declare-mode purity is preserved; `CapabilityDecl.Mode` is emitted only at Stage 3 / config-verify |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires (`Suite.KernelCapabilities` unioned with selected `ScenarioPlan.KernelCapabilities`); suites whose selected scenarios require none run without unrelated kernel features (such as SRv6 or IPsec)" | agrees | Does not modify Docker interop suite capability declarations |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in (`session { flowspec-redirect-next-hop true; }`, default `false`), written automatically by `ze exabgp migrate` when a migrated neighbor uses Simpson actions or serves an API process on a FlowSpec family" | agrees | Does not touch FlowSpec MP_REACH next-hop emission |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write" | agrees | Touches no UPDATE rebuild or replay; the change is confined to OPEN capability declaration and validation |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | Touches no MPLS, `locrib` or `sysrib` path |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot" | agrees | Adds no boot failure: an unknown `mode` value is already refused by the `bgp:capability-mode` YANG enumeration at parse, and `require` or `refuse` acts per session on OPEN receipt |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Changes no plugin boot-failure handling; a conflicting mode declaration is refused by `CapabilityInjector` like today's conflicting value |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "reaches the peers without the reactor lock `r.mu`" | agrees | The reactor changes sit on the OPEN proposal, OPEN validation and reload comparison paths; none is on the `bgp:filter-definition-changed` subscriber's path |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers" | agrees | A `require` or `refuse` mismatch closes only the affected session with NOTIFICATION 2/7; ze stays in service and the other peers are untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | This row covers changes to "negotiated capabilities": a reload that tightens `mode` restarts only a session whose peer OPEN violates the new mode, and a session the change does not violate keeps running, as the row's "A neighbour that can apply its change live keeps its session" requires |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Touches no firewall configuration |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only" | agrees | Touches no gNMI listener or TLS rule |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer" | agrees | `software-version/mode` is a capability setting, not a route-distribution setting; the spec adds no RIB or distribution setting on a peer |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | The `SetRBit` change only keeps `Mode` when the R bit is rewritten; it touches no restart-marker storage, restart, reboot or restore path |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a list holding a single object renders vertically as key-value rows" | agrees | Changes no text or table rendering |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "BGP peer `capabilities` and `statistics` views are declared command-owned pipe operations" | agrees | The `\| capabilities` view keeps its form; it shows code 75 as advertised or received, and the spec adds no view or subcommand |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "no `request interface` command" | agrees | Adds no `request` command |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "a plugin that only an optional dependency edge loads" | agrees | Changes no load or boot-failure rule for `bgp-softver` |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | The new optional `mode` field on `CapabilityDecl` is a capability declaration open to every plugin over both transports, not a grant, privilege or launch-command table |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | Refuses no route; an Unsupported Capability NOTIFICATION is a session refusal that the existing OPEN error logging records |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only" | agrees | Changes no YANG structure (only the `mode` description), so the screen and file forms of `software-version { mode require; }` are unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | Adds no list and changes no printer |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | Adds no validation hint |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list" | agrees | Changes no list keying or deactivation rule |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes it sends together" | agrees | Touches no RIB output |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal" | agrees | Touches no ExaBGP api-flow comparison; the `frr-software-version` scenario this spec relies on is a separate scenario |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4" | agrees | Touches no VPN interop helper |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "An install of Ze that is not a package lives under /usr/local" | agrees | The page is derived through `pkg/plugin/sdk/` and `internal/component/plugin/`; the change adds a capability mode and touches no install layout, launcher or program placement |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The launcher runs the latest installed version" | agrees | Changes no launcher and records no selected version |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The systemd unit that ze install systemd writes runs the launcher" | agrees | Changes no systemd unit |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Old versions are kept: installing a version removes no other" | agrees | Changes no install or uninstall behavior |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The version commands take the spelling the CLI grammar requires" | agrees | Adds and renames no command |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "There is no install.sh" | agrees | Adds no installer script and changes no tarball layout |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Ze does not require root to run" | agrees | Needs no privilege: the enforcement runs inside the BGP session that already exists |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "A first-release version directory holds ze alone" | agrees | Adds nothing to a version directory |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-06 | "the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | Changes no generated unit and loads no kernel module |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener" | agrees | The page is derived through `internal/component/plugin/` subpackages; the change touches no managed listener and no certificate |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "An authorized operator can commit the first or a later version of a declared device" | agrees | Touches no fleet web editing |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of the yang we pre-compiled" | agrees | The `mode` description edit in the `bgp-softver` YANG module changes a YANG input, so the precompiled schema hash no longer matches and the build regenerates it; the change adds no path that reuses a stale cache |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build" | agrees | Commits no generated YANG Go file and no cache manifest |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor follow shell key conventions" | agrees | Changes no editor key handling |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "Waiting for the first authenticated connection before starting the timer" | agrees | Touches no fleet alarm timer |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "A peer with `rib from disable` answers a route refresh the way ExaBGP does" | agrees | Changes no route-refresh answer |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Changes no neighbor inspection format |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | The ExaBGP wrapper writes `CapabilityDecl` without `mode`, which keeps the meaning `enable`, so its OPEN injection is unchanged and it gains no second runner |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB" | agrees | Changes no RIB or distribution switch |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64`" | agrees | Changes no UPDATE delivery format |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next hops against directly connected networks" | agrees | Touches no next-hop resolution |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | The page is derived through `internal/component/plugin/` subpackages; the change touches no looking glass |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching the web UI)" | agrees | Touches no web login |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | Touches no looking-glass API authentication |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile" | agrees | Touches no RBAC dispatch |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "is sent to the login page and returned to the page it asked for after login" | agrees | Touches no browser redirect |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | Adds no `auth-mode` value or leaf |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | Changes no looking-glass transport rule |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Changes no RFC 8522 API transport rule |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init` claims every discovered device by default" | agrees | Touches no `ze init` device discovery |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init --confirm` takes only an explicit answer" | agrees | Touches no `ze init --confirm` prompt |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-12-06 | "or `MigrateInterface` RPC exists" | agrees | Adds no interface mutation command or RPC |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "BGP family selection uses `show bgp family <afi> <safi>`" | agrees | Adds no command token |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "configuration paths are `bgp epe` and `bgp ls-export`" | agrees | Adds no configuration block; `software-version` keeps its path under `session/capability` |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | The page is derived through `internal/component/plugin/` subpackages; the change touches no listener |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | Touches no certificate selection |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting." | agrees | Adds no start refusal; a `require` or `refuse` mismatch closes one BGP session only |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener" | agrees | Changes no RFC 8522 API listener |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support." | agrees | Adds no route suppression |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | The reactor changes sit on the OPEN proposal, OPEN validation and reload comparison paths, not on re-advertisement |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | Changes no re-advertisement unit |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published by the watch fan-out" | agrees | Changes no link-scope publication |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "Graceful Restart and Long-Lived Graceful Restart use symmetric `short-lived` and `long-lived` containers" | agrees | Changes no GR configuration; the `SetRBit` change keeps the R-bit rewrite on code 64 as it is and only stops it dropping `Mode` |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Operator configuration at `bgp > peer|group > session > capability > software-version > mode` (load, commit, or SIGHUP reload), delivered to `bgp-softver` as Stage 2 config or reload `config-verify` JSON.
- Peer BGP OPEN message arriving at the reactor's `Session` OPEN handler.

### Transformation Path
1. `bgp-softver` (`parseSoftverSetting`, `extractSoftverCapabilities`) parses `mode` (`enable`, `disable`, `require`, `refuse`) and `encoding` (`draft`, `legacy`), returning `[]sdk.CapabilityDecl` with `Mode` set for `require` (with payload) and `refuse` (without payload).
2. `sdk.Plugin` sends `DeclareCapabilitiesInput` at Stage 3 (`ze-plugin-engine:declare-capabilities`) and in reload `config-verify` answers.
3. `plugin/server` (`capabilitiesFromRPC`) maps `CapabilityDecl` into `plugin.PluginCapabilities`, and `CapabilityInjector` (`AddPluginCapabilities` / `ReplacePluginCapabilities`) validates mode and payload conflicts per scope (`global` or peer selector).
4. `Peer.pluginCapabilitySnapshot` extracts `declarations` (including enforcement mode), `required` codes (`CapModeRequire`), and `refused` codes (`CapModeRefuse`) before `restartFlagsFor`, preserves `Mode` inside `grmarker.SetRBit` (matching `SetFBit`), and builds wire `capabilities` from non-`refuse` entries.
5. `prepareOpen` freezes the snapshot on `preparedOpen`; `buildOpenFromSnapshot` puts only non-`refuse` wire capabilities into Ze's OPEN.
6. On peer OPEN receipt, the `Session` OPEN handler merges `proposal.pluginRequired`/`pluginRefused` with `proposal.settings.RequiredCapabilities`/`RefusedCapabilities` and runs `validateCapabilityModes`, which checks `neg.CheckRequiredCodes` (evaluating non-core codes via `n.PeerAdvertised`) and `neg.CheckRefusedCodes`, sending RFC 5492 NOTIFICATION 2/7 and closing the session on violation.
7. On live reload, `pluginCapabilitiesKept` checks whether any changed enforcement mode violates the live session's `peerCaps` (new `require` where peer lacks the code, or new `refuse` where peer advertised it) and restarts the session if so.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Plugin ↔ Engine (Stage 3 and reload verify) | JSON `CapabilityDecl` over `ze-plugin-engine:declare-capabilities` and `config-verify` output (internal DirectBridge and external TLS RPC) | No |
| Plugin infrastructure → BGP reactor | `Server.GetPluginCapabilitiesForSelectors` returning `[]plugin.InjectedCapability` | No |
| BGP speaker ↔ BGP peer (wire) | BGP OPEN (RFC 5492) and NOTIFICATION 2/7 Unsupported Capability | No |

### Changed-Wire Census

**Search evidence:** scope `internal/`, `pkg/`, `cmd/`, `docs/`, `test/`; terms `CapabilityDecl`, `declare-capabilities`, `capabilitiesFromRPC`, `InjectedCapability`, `GetPluginCapabilitiesForSelectors`; positive controls: `softver.go:235`, `gr_capability.go:403`, `hostname.go:171`, `exabgp/main_sdk.go:60`, `plugin/server/startup.go:1533`, `plugin/registration.go:507`. Only the plugin IPC `CapabilityDecl` JSON object adds an optional field (`"mode",omitempty`); the BGP wire protocol (OPEN TLV and NOTIFICATION 2/7) follows existing RFC 5492 framing with no new wire format.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Plugin IPC `CapabilityDecl` (`ze-plugin-engine:declare-capabilities` and `config-verify` capability output) | writer | `rpc.CapabilityDecl` (`pkg/plugin/rpc/`), `extractSoftverCapabilities` (`bgp-softver`), other in-tree capability plugins (`gr`, `hostname`, `role`, `exabgp`), and third-party external plugins | `git grep CapabilityDecl` found all in-tree writers and `docs/plugin-development/protocol.md` | Additive optional field `"mode"` (`omitempty`); `softver` writes `"require"` or `"refuse"`; all other in-tree and third-party writers omitting `"mode"` keep identical bytes meaning `"enable"` |
| Plugin IPC `CapabilityDecl` (`ze-plugin-engine:declare-capabilities` and `config-verify` capability output) | reader | `capabilitiesFromRPC` and the reload capability transaction (`internal/component/plugin/server/`), `CapabilityInjector.planLocked` (`internal/component/plugin/`), `Peer.pluginCapabilitySnapshot` (`internal/component/bgp/reactor/`) | `git grep capabilitiesFromRPC` and `git grep AddPluginCapabilities` confirmed all readers go through `capabilitiesFromRPC` into `CapabilityInjector` | Updated to validate `"mode"` (`""`/`"enable"`/`"require"`/`"refuse"`), refuse unknown or conflicting modes, allow empty payload for `"refuse"`, and propagate `required`/`refused` codes to the reactor |

### Integration Points
- `rpc.CapabilityDecl` and its `sdk` alias - public wire and SDK type.
- `plugin.CapabilityInjector` - stores, conflict-checks, and atomically replaces plugin capabilities on startup and reload.
- `Session.validateCapabilityModes` (reactor) - single enforcement site for required/refused capabilities.
- `capability.Negotiated.CheckRequiredCodes` - single negotiation check for required capability codes.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | `bgp-softver` -> `CapabilityDecl` -> `CapabilityInjector` -> `pluginCapabilitySnapshot` -> `validateCapabilityModes` |
| No unintended coupling (components stay isolated) | No | `plugin` and `capability` hold no code-75 or softver knowledge; `mode` is generic across all plugin capabilities |
| No duplicated functionality (extends existing, does not recreate) | No | Reuses `validateCapabilityModes`, `buildUnsupportedCapabilityDataCodes`, `CheckRequiredCodes`, `CheckRefusedCodes`, and `CapabilityInjector` |
| Zero-copy preserved where applicable (refs, not copies) | No | OPEN negotiation path only; no UPDATE forwarding hot-path change |
| Registration over hardcoding, outbound | No | Plugins declare enforcement mode via `CapabilityDecl`; engine enforces generically |
| Registration over hardcoding, inbound | No | Searched `CheckRequiredCodes`, `CapabilityInjector.planLocked`, `pluginCapabilitySnapshot`; no code-75 special case added |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | A peer's code-75 capability arrives in `peerCaps` as `capability.Unknown` and sets `n.peerCodes[75] = true` | `internal/core/bgp/capability/negotiated.go:208` tracks every parsed capability's code in `peerCodes`, including `Unknown` | `CheckRequiredCodes` / `CheckRefusedCodes` would miss peer code 75 | Unit test `TestCheckRequiredCodesPluginOpaqueCode` + functional test `softver-capability-mode.ci` | unvalidated |
| A-2 | `buildUnsupportedCapabilityDataCodes` encodes `capability.Plugin` (from `localCaps`) and `capability.Unknown` (from `peerCaps`) into valid RFC 5492 Section 5 TLVs | `session_validation.go:1020-1042` calls `cap.Len()` and `cap.WriteTo()` on every matching `capability.Capability` | NOTIFICATION 2/7 Data would be empty or malformed | Unit test asserting NOTIFICATION Data bytes for both `require` and `refuse` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Changing `CheckRequiredCodes` fallback from `false` to `n.PeerAdvertised(code)` could loosen a future core capability added without a map entry | A new core capability with asymmetric negotiation rules only checks peer presence | Document clearly in `CheckRequiredCodes` that core capabilities with asymmetric rules register in the map while opaque plugin capabilities use `PeerAdvertised`; keep all 10 existing core map entries intact |
| R-2 | Live reload from `enable` to `refuse` leaves an established session up if `pluginDeclarationsKept` only compares wire bytes | Session stays Established after reload when peer sent code 75 | Include enforcement mode in `pluginCapabilitySnapshot` and check reload violations explicitly in `pluginDeclarationsKept` |
| R-3 | External plugin omitting `mode` fails JSON unmarshal if `CapMode` rejects empty string | External plugin conformance tests fail at Stage 3 | Treat omitted or `""` `mode` as `CapModeEnable` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Sessions with `software-version { mode require; }` or `refuse` fail to establish when valid or fail to drop when violating; a bug in `CapabilityDecl` unmarshaling breaks Stage 3 for capability plugins |
| How is it reverted? | Single commit revert |
| Who else touches this path? | The `gr`, `hostname`, `role`, and `exabgp` plugins use `CapabilityDecl`. Once this spec implements all four modes, map the mode switch in `bgp-softver` to the `software-version/mode` leaf for `./le arch enumeration check`. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Config `session { capability { software-version { mode require; } } }` with peer lacking code 75 and peer sending code 75 | → | `extractSoftverCapabilities` → `CapabilityInjector` → `Peer.pluginCapabilitySnapshot` → `validateCapabilityModes` | `test/plugin/softver-capability-mode.ci` |
| Config `session { capability { software-version { mode refuse; } } }` with peer sending code 75 and peer omitting code 75 | → | `extractSoftverCapabilities` → `CapabilityInjector` → `Peer.pluginCapabilitySnapshot` → `validateCapabilityModes` | `test/plugin/softver-capability-mode.ci` |
| Reload switching `software-version` from `enable` to `refuse` on an established session whose peer sent code 75 | → | `ReplacePluginCapabilities` → `pluginCapabilitiesKept` → session restart → `validateCapabilityModes` | `test/plugin/softver-capability-mode.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Peer configured with `software-version { mode require; }` connects to a peer whose OPEN omits code 75, and separately to a peer whose OPEN carries code 75 | Ze advertises code 75 in its OPEN; rejects the peer lacking code 75 with NOTIFICATION 2/7 carrying Ze's local code-75 TLV and closes the session; reaches Established with the peer sending code 75 | None |
| AC-2 | Peer configured with `software-version { mode refuse; }` connects to a peer whose OPEN carries code 75, and separately to a peer whose OPEN omits code 75 | Ze omits code 75 from its OPEN; rejects the peer sending code 75 with NOTIFICATION 2/7 carrying the peer's code-75 TLV and closes the session; reaches Established with the peer omitting code 75 | None |
| AC-3 | Peer configured with `software-version { mode enable; }` or `mode disable;` (or container absent) | Preserves exact existing behavior: `enable` advertises code 75 without rejecting peers lacking it; `disable` and absent neither advertise nor reject | Existing `draft` and `legacy` encodings unchanged |
| AC-4 | An established session whose peer advertised code 75 under `mode enable` reloads to `mode refuse` (and vice versa: peer lacking code 75 under `mode enable` reloads to `mode require`) | `pluginCapabilitiesKept` detects the mode violation and restarts the session; the reconnected session is rejected with NOTIFICATION 2/7 | A reload changing `mode` when the live peer already satisfies the new mode (for example `enable` to `require` when peer sent code 75) may keep or restart without violating policy |
| AC-5 | Two plugins declare conflicting `Mode` values for the same capability code and scope (or a plugin declares an unknown `Mode` string, or `require`/`enable` with invalid payload) | `CapabilityInjector` refuses the declaration atomically with an `opererr` naming the code, scope, and fix, leaving the live injector store untouched | Two plugins declaring identical `(code, mode, value)` share ownership as today |
| AC-6 | External plugin (over TLS RPC) declares a `CapabilityDecl` with `mode: "require"` or `mode: "refuse"`, or omits `"mode"` | External plugin receives identical OPEN advertisement and `validateCapabilityModes` enforcement as an internal plugin; omitting `"mode"` behaves as `"enable"` | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Sets `software-version { mode require; }` on a peer | Config -> `bgp-softver` -> Stage 3 `CapabilityDecl{Mode: require}` -> `CapabilityInjector` -> OPEN + `validateCapabilityModes` -> NOTIFICATION 2/7 on missing code 75 | `test/plugin/softver-capability-mode.ci` |
| 2 | Sets `software-version { mode refuse; }` on a peer | Config -> `bgp-softver` -> Stage 3 `CapabilityDecl{Mode: refuse}` -> `CapabilityInjector` -> OPEN (no code 75) + `validateCapabilityModes` -> NOTIFICATION 2/7 on peer code 75 | `test/plugin/softver-capability-mode.ci` |
| 3 | Reloads a peer from `mode enable` to `mode refuse` while peer advertises code 75 | Reload verify -> `ReplacePluginCapabilities` -> `pluginCapabilitiesKept` returns false -> session restarts and rejects peer with NOTIFICATION 2/7 | `test/plugin/softver-capability-mode.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestParseSoftverModes` | `internal/component/bgp/plugins/softver/mode_test.go` | AC-1, AC-2, AC-3 (all 4 modes + unknown mode refusal) | |
| `TestCapabilityDeclModeJSONRoundTrip` | `pkg/plugin/rpc/types_test.go` | AC-5, AC-6 (`""` omitted = enable, require, refuse, unknown refused) | |
| `TestCapabilityInjectorModeConflictsAndRefuse` | `internal/component/plugin/registration_capability_test.go` | AC-5 (refuse allows empty payload, conflicting modes refused atomically) | |
| `TestCheckRequiredCodesPluginOpaqueCode` | `internal/core/bgp/capability/negotiated_test.go` | AC-1 (non-core code checked via `PeerAdvertised`, core map rules preserved) | |
| `TestSetRBitPreservesMode` | `internal/component/bgp/grmarker/rfc4724_grmarker_test.go` | AC-5 / reload safety (`SetRBit` preserves `InjectedCapability.Mode`, matching `SetFBit`) | |
| `TestSessionPluginCapabilityRequireAndRefuse` | `internal/component/bgp/reactor/session_handlers_test.go` | AC-1, AC-2 (NOTIFICATION 2/7 + exact Data TLV bytes for require and refuse) | |
| `TestReloadPluginCapabilityModeRestartsViolatingSession` | `internal/component/bgp/reactor/peer_settings_plugin_capability_test.go` | AC-4 (reload from enable to require/refuse restarts only when violated) | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| N-A | No numeric config inputs added (`mode` is a 4-value enum) | N/A | N/A | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `softver-capability-mode` | `test/plugin/softver-capability-mode.ci` | End-to-end daemon tests for `require` (rejects peer without code 75, accepts peer with code 75), `refuse` (rejects peer with code 75, accepts peer without code 75), and live reload enforcement | |

### Interop Tests (Scope: protocol)
N-A: this spec leaves the code 75 OPEN encoding unchanged. `test/interop/scenarios/frr-software-version` shows that FRR 10.7.1 reads Ze's whole version from both the legacy and the draft form, so the interop run no longer proves which form Ze sent; that proof rests on the `softver` unit tests and `test/plugin/softver-capability-mode.ci`. RFC 5492 Section 3/5 NOTIFICATION 2/7 framing uses the shared `validateCapabilityModes` / `buildUnsupportedCapabilityDataCodes` producer already covered by unit and functional tests against `internal/test/peer`.

## Subsystems changed

- `pkg/plugin/rpc/` - the `CapMode` type (`enable`, `require`, `refuse`) with its validation, and the optional `mode` member (`omitempty`) of `CapabilityDecl`; an omitted or empty `mode` means `enable`.
- `pkg/plugin/sdk/` - aliases of `CapMode` and its three constants beside the existing `CapabilityDecl` alias.
- `internal/component/plugin/` - `Mode` on `InjectedCapability`; `CapabilityInjector` refuses an unknown mode and two modes for one code in one scope, and accepts an empty payload for `refuse`.
- `internal/component/plugin/server/` - `capabilitiesFromRPC` carries `CapabilityDecl.Mode` into `PluginCapabilities`, on the Stage 3 and the reload `config-verify` paths.
- `internal/core/bgp/capability/` - `Negotiated.CheckRequiredCodes` keeps its rule for each core code and judges any other code by `PeerAdvertised`.
- `internal/component/bgp/grmarker/` - `SetRBit` copies the whole `InjectedCapability`, as `SetFBit` does, so `Mode` survives the restart-flag rewrite.
- `internal/component/bgp/reactor/` - required and refused plugin codes on `pluginCapabilitySnapshot` and `preparedOpen`; no `refuse` entry in Ze's OPEN; the union of settings and plugin codes handed to `validateCapabilityModes`; the enforcement mode in the reload comparison (`pluginDeclarationsKept`).
- `internal/component/bgp/plugins/softver/` - `parseSoftverSetting` maps all four modes and refuses an unknown one; `extractSoftverCapabilities` declares `require` with its payload and `refuse` without one; the mode switch carries its `// enumeration: yang` mapping to the `software-version/mode` leaf.
- `internal/component/bgp/plugins/softver/yang/` - the `mode` leaf description states the enforced `require` and `refuse`.
- `test/plugin/` - the `softver-capability-mode` functional test named in the TDD Test Plan.

The pages this change updates are named in the Documentation Update Checklist.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | The `bgp-softver` YANG module (`internal/component/bgp/plugins/softver/yang/`): `mode` description updated; the enum already declares all four values |
| YANG validation constraints | No | Existing `bgp:capability-mode` enumeration already constrains the leaf |
| YANG custom validators | No | None |
| CLI commands/flags | No | None |
| CLI grammar (keyword before value) | No | Config leaf only, no CLI command changed |
| Editor autocomplete | No | Already derives all four `bgp:capability-mode` values from YANG |
| Functional test for new RPC/API | Yes | `test/plugin/softver-capability-mode.ci` |
| Pipe completeness | No | No command answer added or changed |
| Env var registration | No | None |
| Doctor check for runtime dependencies | No | No new runtime dependency |
| Doctor code per problem class | No | Session rejections use existing BGP NOTIFICATION logging (`logNotificationReceived`/FSM) |
| Prometheus counters/metrics | No | Existing NOTIFICATION counters already count sent 2/7 notifications |
| BGP family surface | No | Existing capability code 75; no new SAFI or attribute |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|----------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Existing capability mode contract fixed to match YANG |
| 2 | Config syntax changed? | No | Syntax unchanged; `require` and `refuse` already existed in YANG |
| 3 | CLI command added/changed? | No | None |
| 4 | API/RPC added/changed? | No | None |
| 5 | Plugin added/changed? | No | Existing `bgp-softver` plugin behavior fixed |
| 6 | Has a user guide page? | No | No dedicated softver guide page |
| 7 | Wire format changed? | No | Existing RFC 5492 OPEN and NOTIFICATION 2/7 framing |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md` (optional `mode` field on `CapabilityDecl`) |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/draft-abraitis-bgp-version-capability.md` (Ze Implementation notes) |
| 10 | Test infrastructure changed? | No | None |
| 11 | Affects daemon comparison? | No | None |
| 12 | Internal architecture changed? | Yes | `docs/architecture/api/process-protocol.md` (Stage 3 `DeclareCapabilitiesInput` prose), `docs/architecture/behavior/peer-lifecycle.md` (`One immutable proposal for each OPEN`), `docs/architecture/core-design.md` (`18a. BGP Peer Reload: Swap or Restart`) |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived with `./le spec citation anchors spec plan/release/fixes/spec-software-version-mode-implements-two-of-four.md`. Declared by changed files: `docs/architecture/api/process-protocol.md` (updated: Stage 3 `DeclareCapabilitiesInput` prose notes optional `CapabilityDecl.Mode`), `docs/architecture/behavior/peer-lifecycle.md` (updated: `One immutable proposal for each OPEN` notes the `require` reload-restart exception when the peer omitted the code), `docs/architecture/core-design.md` (updated: `18a. BGP Peer Reload: Swap or Restart` notes the `require` reload-restart exception when the remote OPEN omitted the capability), `docs/architecture/api/ipc_protocol.md` (unaffected: Stage 3 framing and command-answer encoding do not change), `docs/architecture/api/commands.md` (unaffected: no command or pipe behavior changes), `docs/architecture/wire/capabilities.md` (unaffected: already states `require`/`refuse` activation contract for Software Version code 75) |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/plugin-development/protocol.md` (`CapabilityDecl` field table) and `docs/architecture/api/process-protocol.md` (Stage 3 `DeclareCapabilitiesInput` prose) updated |

## Design presentation

### What changes

Operators configuring `session { capability { software-version { mode require; } } }`
or `mode refuse;` get the session enforcement the YANG model promises instead of
silent fallback to `enable` and `disable`. Any capability plugin — `bgp-softver`
and third-party external plugins alike — can now declare an optional `mode`
(`enable`, `require`, `refuse`) on `CapabilityDecl`, and the BGP reactor enforces
it through the same RFC 5492 Unsupported Capability NOTIFICATION (2/7) path used
for core capabilities, both on initial OPEN and on live config reload.

### Before and after

1. **`software-version { mode require; }` against a peer without code 75.**
   Before: Ze advertises code 75 and the session reaches Established even though the peer omitted code 75.
   After: Ze advertises code 75, receives the peer's OPEN without code 75, sends NOTIFICATION Error 2 Subcode 7 carrying Ze's code-75 TLV, and closes the session.
2. **`software-version { mode refuse; }` against a peer sending code 75.**
   Before: Ze omits code 75 and the session reaches Established even though the peer advertised code 75.
   After: Ze omits code 75, receives the peer's OPEN carrying code 75, sends NOTIFICATION Error 2 Subcode 7 carrying the peer's code-75 TLV, and closes the session.
3. **Reloading `software-version` from `mode enable;` to `mode refuse;` on an established session whose peer advertised code 75.**
   Before: Reload succeeds and the established session remains up.
   After: Reload detects the enforcement violation against the peer's OPEN, restarts the session, and rejects reconnection with NOTIFICATION 2/7 until the peer stops advertising code 75.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Narrow `ze-softver.yang` `mode` enum to `enable` and `disable` | Removes operator control over one capability merely because it lives in a plugin; Thomas's T-4 ruling (2026-11-24) explicitly chose implementing `require` and `refuse` |
| Parse `software-version/mode` directly inside `reactor/config_capabilities.go` | Violates `ai/doors/bgp-engine.md` and `core-design.md` ("core knows nothing, and everything registers"): the reactor must not hardcode plugin-owned capability config leaves |
| Add a code-75 case inside `capability.CheckRequiredCodes` | Hardcodes a plugin-owned capability code inside `internal/core/bgp/capability`; evaluating non-core codes via `n.PeerAdvertised(code)` supports every plugin capability generically |

### Documents departed from

1. **`docs/architecture/behavior/peer-lifecycle.md` (`One immutable proposal for each OPEN`, lines 295–298)**
   - **Before:** "Successful semantic admission retains the immutable remote OPEN under the Session lock before negotiation advances. Reload therefore judges a pending connection against its own accepted capabilities, including the rule that a changed declaration may remain when the peer did not advertise that code."
   - **After:** Reload still judges a pending or established connection against its accepted remote OPEN, and a changed non-enforcing declaration whose code the peer did not advertise may still remain, except when the reload sets `mode require` for a code the peer did not advertise (or `mode refuse` for a code the peer did advertise), which MUST restart the session so `validateCapabilityModes` rejects it with RFC 5492 NOTIFICATION 2/7.
2. **`docs/architecture/core-design.md` (`18a. BGP Peer Reload: Swap or Restart`, lines 4018–4025)**
   - **Before:** "The Session's admitted remote OPEN is visible to this check before negotiation advances; a changed capability the remote did not advertise can remain."
   - **After:** The Session's admitted remote OPEN is visible to this check before negotiation advances; a changed capability the remote did not advertise can remain unless the reload requires that capability (making the peer's OPEN non-compliant and forcing a restart), just as refusing a capability the remote advertised forces a restart.

### Choices for Thomas

none

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add `Mode` to `rpc.CapabilityDecl`, `plugin.InjectedCapability`, and `pluginCapabilitySnapshot`; write failing unit tests and failing `test/plugin/softver-capability-mode.ci`.
2. **Phase: Plugin IPC and CapabilityInjector** -- implement `CapMode` JSON marshaling/validation, conflict checks, and non-advertised `CapModeRefuse` storage in `pkg/plugin/rpc/`, `pkg/plugin/sdk/`, `internal/component/plugin/` (`CapabilityInjector`) and `internal/component/plugin/server/` (`capabilitiesFromRPC`).
3. **Phase: Reactor and Core Capability Enforcement** -- in `internal/core/bgp/capability/`, `internal/component/bgp/grmarker/` and `internal/component/bgp/reactor/`, update `Negotiated.CheckRequiredCodes`, `SetRBit`, `Peer.pluginCapabilitySnapshot`, `preparedOpen` and `prepareOpen`, the OPEN handler's call of `validateCapabilityModes`, and `pluginDeclarationsKept` for initial OPEN and live reload enforcement.
4. **Phase: Softver Plugin and Docs** -- update `parseSoftverSetting`, `extractSoftverCapabilities` and the `mode` description in `internal/component/bgp/plugins/softver/` and its `yang/` directory, update each page the Documentation Update Checklist names, verify all unit and functional tests pass.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-6 has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | `refuse` never injects code 75 into local OPEN; `require` injects code 75 and includes local code-75 TLV in NOTIFICATION 2/7 Data; `refuse` includes peer's code-75 TLV in NOTIFICATION 2/7 Data |
| Naming | JSON field `"mode"` and values `"enable"`, `"require"`, `"refuse"` match `ze-bgp-conf.yang` `capability-mode` |
| Data flow | No softver or code-75 knowledge added to `plugin` or `core/bgp/capability` |
| Operator errors and doctor codes | Conflicting or unknown `CapMode` refusals use `opererr` naming code, scope, and fix |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `CapabilityDecl.Mode` + `CapabilityInjector` mode handling | `./le test unit pkg path ./pkg/plugin/rpc/ && ./le test unit pkg path ./internal/component/plugin/` |
| Generic `CheckRequiredCodes` + `grmarker.SetRBit` + reactor enforcement + reload restart | `./le test unit pkg path ./internal/core/bgp/capability/ && ./le test unit pkg path ./internal/component/bgp/grmarker/ && ./le test unit pkg path ./internal/component/bgp/reactor/` |
| Softver 4-mode parsing + functional proof | `./le test unit pkg path ./internal/component/bgp/plugins/softver/ && ./le test functional plugin` (`softver-capability-mode.ci`) |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Unknown `CapMode` strings from an external plugin are refused at Stage 3 / verify; `require` with empty/invalid payload is refused before OPEN encoding |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

## Owned journal rows

Moved here on 2026-11-26 from `plan/release/fixes/spec-yang-single-source-of-truth.md` (sole owner of the `software-version/mode` half per T-4; the `bgp/rib/adj-rib-in`/`adj-rib-out` half is owned by `plan/release/fixes/spec-bgp-rib-state-subtree-has-no-producer.md`).

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `unwired-feature.md` | 2026-09-04 | `session/capability/software-version/mode` offers four values, implements two |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Add generic optional `Mode` (`CapMode`) to `rpc.CapabilityDecl` | Narrow YANG enum to 2 values; parse `software-version/mode` in reactor | Preserves operator capability control, honors T-4, keeps BGP core ignorant of plugin capabilities, and works identically for internal and external plugins |
| Evaluate non-core required capability codes via `Negotiated.PeerAdvertised(code)` | Hardcode code 75 in `CheckRequiredCodes` | Registration over hardcoding: supports `bgp-softver` and any future or third-party plugin capability without core edits |
| Allow empty payload on `CapModeRefuse` and omit it from local OPEN | Require dummy payload on `refuse` | A refused capability is never advertised in local OPEN; carrying no payload avoids fabricating wire bytes |

## Known Limitations
- `ZeVersion = "Ze/0.1.0"` build-stamp tracking is outside this spec's scope (this spec enforces `mode` only).
- The `bgp/rib/adj-rib-in` and `adj-rib-out` config-false subtree mentioned in the same 2026-09-04 journal row is owned by `plan/release/fixes/spec-bgp-rib-state-subtree-has-no-producer.md`.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 5492 §§3, 5 | Unrecognized capabilities ignored by default; when policy requires or refuses a capability, OPEN Message Error NOTIFICATION (2/7) carries the causing capability TLV(s) encoded as in OPEN | `mode enable` (advertise, no enforcement), `mode disable` (do not advertise, no enforcement), `mode require`, `mode refuse` | `TestSessionPluginCapabilityRequireAndRefuse`, `test/plugin/softver-capability-mode.ci` | `TestParseSoftverModes`, `test/plugin/softver-capability-mode.ci` |
| draft-abraitis-bgp-version-capability §§3, 4 | Capability 75 disabled by default when container is absent; `draft` UTF-8 framing is default when enabled | `encoding legacy` (1-octet length prefix for FRR/ExaBGP interop, owner deviation D-13) | Existing `softver` unit tests + `test/plugin/softver-capability-mode.ci` | Existing `frr-software-version` interop scenario + `softver` unit tests |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | - |
| `./le spec review check` | not run |
| Rounds | 0 |
| Reviewer lenses used | - |

### Findings fixed

| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | ab1b1789a4 |
| Verdict | CURRENT |
| Evidence | `parseSoftverSetting` in `softver/softver.go` still sets `enabled: mode != modeDisable && mode != modeRefuse` |
| Evidence | The `mode` description in `ze-softver.yang` still says "Ze treats require as enable and refuse as disable" |
| Evidence | `rpc.CapabilityDecl` in `pkg/plugin/rpc/types.go` still carries only `Code`, `Encoding`, `Payload` and `Peers`; `plugin.InjectedCapability` carries no mode |
| Evidence | `Negotiated.CheckRequiredCodes` still maps a closed set of ten core codes and reports every other code missing |
| Evidence | `SetRBit` in `grmarker.go` still rebuilds the struct field by field; `pluginDeclarationsKept` still compares declared values only |

`require` and `refuse` still behave as `enable` and `disable` at HEAD, so the
defect occurs and the design still fits. The commits since the baseline
(993da23f6b) touched the plugin registration and protocol files for other
fields (command timeouts, owned YANG modules, Stage 1 checks) and left the
capability path as Current Behavior describes it. The stale `core-design.md`
and `commands.md` rows are replaced by the rows those pages now hold, and the
2026-12-01 neighbour-retry decision is recorded as agreeing with the reload
behavior this spec specifies.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints

### Goal Gates (MUST pass)
- [ ] AC-1..AC-6 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./pkg/plugin/rpc/`, `./le test unit pkg path ./internal/component/plugin/`, `./le test unit pkg path ./internal/core/bgp/capability/`, `./le test unit pkg path ./internal/component/bgp/grmarker/`, `./le test unit pkg path ./internal/component/bgp/reactor/`, `./le test unit pkg path ./internal/component/bgp/plugins/softver/`, `./le test functional plugin`, and the suites `./le repo changed scope print both` reaches. No `./le verify` command
- [ ] Feature code integrated (`internal/*`, `pkg/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests N-A (no numeric inputs)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests N-A (OPEN encoding unchanged; FRR 10.7.1 reads Ze's version from both forms in `frr-software-version`, so the form Ze sends is proven by the `softver` unit tests and `test/plugin/softver-capability-mode.ci`, not by the interop run)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] **Commit A:** code + tests + docs + edited spec + journal row marked `fixed:`
- [ ] **Commit B:** `remove plan/release/fixes/spec-software-version-mode-implements-two-of-four.md` only
