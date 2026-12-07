# Spec: show-bgp-one-name-for-the-peer-address

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Peer-address field contracts must be consistent across published command and pipe surfaces. |
| Scope | cli |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Owner decisions (2026-11-24)

| Topic | Decision |
|-------|----------|
| `peer` vs `address` field names across all five `show bgp` peer-row commands | Carry both fields with distinct meanings on all five commands (`show bgp`, `show bgp peer statistics`, `show bgp rs peers`, `show bgp peer capabilities`, `show bgp health`): `peer` holds the configured peer name (for example `"edge1"`) and `address` holds the peer's IP address (for example `"192.0.2.1"`). |

## Task

**The problem.** A row that IS a peer names the peer's IP address two ways
across the `show bgp` tree. The `show bgp` summary rows and the `| statistics`
rows name it `address`. The `| capabilities` rows and the `show bgp health`
rows name it `peer`. The configured peer name has the same defect one step
further: the summary rows and the `show bgp peer` rows name it `name`, and the
other rows do not carry it at all. A chain or a script written for one answer
does not read the next one.

**The decision.** Thomas decided on 2026-11-24 (table above) that every one of
these rows carries both facts under two names with one meaning each: `address`
holds the peer's IP address, and `peer` holds the configured peer name.

**What moved since the decision was recorded.** Two of the five commands the
decision names are no longer command paths. The commit `fa97a78301` made
`capabilities` and `statistics` pipe operations: `show bgp | capabilities`,
`show bgp | statistics`, and the same two on `show bgp family` and
`show bgp peer` (`docs/architecture/api/commands.md`, Design decisions, the
`capabilities` and `statistics` row of 2026-12-06). The rows and their builders
are unchanged, so the decision applies to them as written.

**The work.** Give every peer row of the BGP command tree the two keys with
the two meanings, retire the key `name` from those rows because `peer` now
holds that fact, and carry the change through every reader: the column orders,
the address-field declarations, the table labels, the looking glass, the test
fixtures and the documentation pages. The same two meanings are applied to the
answers of the action commands of the same package, because they write the
same constant: after this work no answer of the package writes an IP address
under `peer`.

Ze is unreleased, so the old keys are replaced outright and no alias is kept
(`ai/rules/cli.md`, "a retired or duplicate spelling MUST be replaced outright").

## Required Reading

- [ ] `ai/doors/system.md` - who outside the repository reads a command answer
  → Constraint: an API client and a script that reads `| json` hold the key names as a contract; the change is made on purpose, with its pages, in one piece of work
- [ ] `ai/doors/bgp-plugins.md` - the route server declares its commands twice
  → Constraint: `show bgp rs peers` declares its columns and address fields in the plugin's Stage 1 declaration, and `./le plugin declarations check` compares it with the registry declaration; both change together
- [ ] `ai/doors/commands-cli.md` - the JSON key contract
  → Constraint: a key is lowercase kebab-case and a script that reads `| json` breaks when a key changes spelling, so every reader the tree carries is converted in the same work
- [ ] `ai/doors/api-surfaces.md` - the looking glass is a thin adapter with an outside contract
  → Constraint: the birdwatcher answer the looking glass serves is normative and its keys do not change; only the keys the looking glass READS from `show bgp` change
- [ ] `docs/architecture/api/commands.md` - Design decisions
  → Decision: `capabilities` and `statistics` are pipe operations on `show bgp`, `show bgp family` and `show bgp peer`, never subcommands
  → Constraint: a pipe operation a command replaces answers the same data format as the generic one, so the `| capabilities` and `| statistics` rows stay arrays under `peers`
- [ ] `ai/rules/cli.md` - one concept carries one name
  → Constraint: no alias for a retired key; JSON keys are kebab-case

**Key insights:** (minimal context to resume after compaction)
- The two keys are constants in one file, `fieldAddress` and `fieldPeer` (`fields.go`); `fieldName` is the third constant this work retires from peer rows.
- `fieldPeer` holds an IP address in every writer today and its meaning becomes "configured peer name" in all of them.
- The table label of `name` is already `Peer` and the label of `address` is `Neighbor` (`registerAliases`), so the rendered table header does not change.

## Current Behavior

**Source files read:**
- [ ] `internal/component/bgp/plugins/cmd/peer/fields.go` - declares `fieldAddress = "address"`, `fieldPeer = "peer"` and `fieldName = "name"`; its comment records that `show bgp` and `| statistics` call the address `address` while `show bgp health` and `| capabilities` call it `peer`
- [ ] `internal/component/bgp/plugins/cmd/peer/summary.go` - the summary row loop writes `fieldAddress` and `fieldName`; `buildPeerCapabilitiesResponse` writes `fieldPeer` holding `peer.Address.String()` and no name; `buildPeerStatisticsResponse` writes `fieldAddress` and no name
- [ ] `internal/component/bgp/plugins/cmd/peer/health.go` - `handleShowBGPHealth` writes `fieldPeer` holding `p.Address.String()` and no name; `registerHealthShape` declares `fieldPeer` first in the column order and as the one address field
- [ ] `internal/component/bgp/plugins/cmd/peer/peer.go` - `registerColumns` orders the summary rows from `fieldAddress, fieldName`, the `show bgp peer` rows from `fieldName`, the `| capabilities` rows from `fieldPeer` and the `| statistics` rows from `fieldAddress`, and the `create bgp peer` record from `fieldPeer`; `registerShapes` declares the address fields `address` and `peer` for `show bgp` and `show bgp family`, and `local-ip`, `peer` and `address` for `show bgp peer`; `registerAliases` labels the table column `address` as `Neighbor` and `name` as `Peer`; `buildPeerDetailResponse` builds rows keyed by peer address
- [ ] `internal/component/bgp/plugins/cmd/peer/session_facts.go` - the live row builder writes `fieldAddress`, and `fieldName` when the peer has a name; `buildConfiguredOnlyFactsRow` writes `fieldAddress`
- [ ] `internal/component/bgp/plugins/cmd/peer/reset.go` - `resetPeerResult.row` writes the address under `fieldPeer` and the name under `fieldName`
- [ ] `internal/component/bgp/plugins/cmd/peer/admin.go` - `handlePeerDisable` and `handlePeerEnable` answer the peer address under `fieldPeer`
- [ ] `internal/component/bgp/plugins/rs/server_handlers.go`, `server.go` - `(*routeServer).peerStatus` writes the address under `tokenAddress` and no name; `commandDecls` declares the columns `address`, `remote`, `up` and the address field `address` for `show bgp rs peers`
- [ ] `internal/component/bgp/format/json.go` - `peerMap` writes `name` in the peer object of a BGP event, so the configured name reaches a plugin that subscribes to state events
- [ ] `internal/component/lg/handler_api.go` - `protocolID` reads a `show bgp` peer row by `name`; `peerAddress` reads it by `address`, with `peer-address` as a second spelling
- [ ] `internal/component/command/answer_shape.go`, `pipe_resolve.go` - `RegisterAddressFields` is the complete set of keys `| resolve` and `| origin` decorate; `resolveJSON` adds `<key>-name` beside a declared key whose value parses as an IP address

**Behavior to preserve:**
- Every answer keeps its shape, its envelope key (`peers`), its row count and its row order.
- `show bgp peer` rows stay keyed by peer address.
- `| resolve` and `| origin` keep decorating the peer address of every answer that carries it in a field.
- The rendered table header of `show bgp` stays `Neighbor` then `Peer`.
- `hostname` and `domain` (the FQDN capability the peer sent) stay: they are another fact than the configured name.
- The birdwatcher and RFC 8522 answers the looking glass serves keep their keys.
- `show bgp rib` route rows are not touched. Their `peer` key holds the peer address and is listed under `### Choices for Thomas`.

**Behavior to change:**
- Every peer row carries the IP address under `address` and the configured name under `peer`.
- No peer row carries the configured name under `name`.
- No answer of the BGP peer command package writes an IP address under `peer`.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Named payload keys | `internal/component/bgp/plugins/cmd/peer/fields.go`, the `field*` constants | Names each key once so a declaration and a row builder cannot spell it two ways | extends: `fieldPeer` and `fieldAddress` each get one meaning in the constant's comment, and every writer follows it. No second set of constants is added |
| Column order declaration | `command.RegisterColumns`, called from `registerColumns` and `registerHealthShape` | Orders the columns of each answer by key name | extends: each peer-row order starts `address`, `peer` |
| Address-field declaration | `command.RegisterAddressFields`, called from `registerShapes` and `registerHealthShape` | Names the keys `\| resolve` and `\| origin` decorate | extends: every peer-row answer declares `address`; `peer` leaves every list because it no longer holds an address |
| Table column labels | `command.RegisterTableColumnLabels`, called from `registerAliases` | Labels `address` as `Neighbor` and `name` as `Peer` | extends: the `Peer` label moves from the key `name` to the key `peer` |
| Plugin answer-shape declaration | `rpc.CommandDecl` `Columns` and `AddressFields`, in the route server's `commandDecls` | Declares the columns and address fields of `show bgp rs peers` at Stage 1 | extends: the column list gains `peer`; the declaration format does not change |
| BGP event peer object | `internal/component/bgp/format/json.go` `peerMap` | Carries the configured name to every subscriber of a state event | extends: the route server keeps the name it already receives. No new event field and no call into the reactor |
| Key alias for a retired spelling | none exists for payload keys | - | does not apply: `ai/rules/cli.md` forbids an alias for a retired spelling before the first release |

## Design documents

The change renames payload keys and the readers of them. Most decision rows
below govern config, the bus, forwarding or listeners, which this spec does
not touch; each still carries its verdict.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | the door every change reads | "The command registry and its declared answer shapes, the YANG schema, the JSON format" | agrees | The key change is deliberate, every reader the repository carries is converted in the same work, and the pages that show the answers change with it |
| `ai/doors/api-surfaces.md` | Who depends on it from outside | the door covering `internal/component/lg` | "which is normative: endpoints, envelope, snake_case keys" | agrees | The looking glass changes only the key it reads the configured name from; the birdwatcher answer it writes keeps every key |
| `ai/doors/bgp-plugins.md` | Boundaries | the door covering `internal/component/bgp/plugins` | "A plugin declares its commands twice, and both must agree." | agrees | The route server's column list gains `peer` in both declarations, and the name comes from the state event, never from a call into the reactor |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | No command path, selector or pipe operation changes; only keys inside the rows |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "Every pipe operation has a generic implementation that works on any answer" | agrees | `display`, `resolve` and `origin` stay generic and read the new keys through the existing declarations; the `capabilities` and `statistics` replacements keep rows under `peers` |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | Restart, reboot and restore are not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a list holding a single object renders vertically as key-value rows" | agrees | The layout rules are not touched and the structured formats keep their shape; only two key names change |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "never subcommands under `show bgp peer`" | agrees | The design names the two views as the pipe operations they are and adds no subcommand |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "no `request interface` command" | agrees | No interface command is added |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No commit verdict is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "by one verdict that is the same at each" | agrees | No start, commit, reload or validate verdict is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation" | agrees | The firewall is not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | No backend selector is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No export chain or session setting is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "exposed in two authoring forms" | agrees | No policy syntax is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No chain step is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "use standard last-write-wins folding" | agrees | No next-hop folding is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No next-hop set is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No forwarding behavior is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "is published through one queryable implied-filter seam" | agrees | The implied display is not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | No start path is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start" | agrees | No start path is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "hold for the additional services only" | agrees | No boot ordering is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | No boot failure handling is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor publishes a read-only peer list" | agrees | The handlers keep reading peers through `Reactor().Peers()` on the command path; the subscriber path is not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "is reported for the affected peers" | agrees | Peer failure reporting is not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No commit or session behavior is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | The firewall schema is not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | MPLS is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "keeps the line intact and places an inline `# implied: ...` comment" | agrees | The implied display is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path" | agrees | No bus registration changes; the route server reads a field of an event it already receives |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "replaces the destinations its messages have by registration" | agrees | No send list is touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "limits who may address a participant" | agrees | No receive list is touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | No allow-list is touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "compile into one filter per participant" | agrees | No bus filter is touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | No arbitration is added |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | That display is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | gNMI is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "is controlled on the bus only, never on a BGP peer" | agrees | Route distribution is not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | No engine operation is added; the command answer and the Stage 1 declaration keep their formats |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "never drops events on queue overflow" | agrees | Event delivery is not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "is dropped when it fails, and ze starts without it" | agrees | Plugin start is not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "mints one internal, non-wire boolean grant" | agrees | No grant is touched |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes it sends together" | agrees | The RIB and its output order are not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "starts each declared external program in query mode" | agrees | Offline validation is not touched; the route server's declaration stays a pure value |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | Refusal accounting is not touched |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "use symmetric `short-lived` and `long-lived` containers" | agrees | Graceful restart config is not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "answers a route refresh the way ExaBGP does" | agrees | Route refresh is not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection" | agrees | The bridge's neighbor answer is built by the bridge and is not one of the rows this spec changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | The wrapper is not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB" | agrees | Migration is not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "over pooled `WriteBatchFrame` `MuxConn` batching" | agrees | Event transport is not touched; the event's peer object keeps its fields |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "installs it on the running listener at that reload" | agrees | Listeners are not touched |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "can commit the first or a later version of a declared device" | agrees | Fleet editing is not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | Looking-glass authentication is not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching the web UI)" | agrees | Login is not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | The API gate is not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "against the underlying show commands Looking Glass dispatches" | agrees | The looking glass dispatches the same `show bgp` command under the same identity; only the key it reads in the answer changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "is sent to the login page and returned to the page it asked for after login" | agrees | Login redirects are not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "are both named `secret` on every surface with an `auth-mode` leaf" | agrees | No auth leaf is touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | Transport is not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Transport is not touched; the RFC 8522 answer keeps its keys |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "one looking glass serves HTTP and HTTPS at the same time" | agrees | Listeners are not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "use the shared `listenerTLSMaterial` precedence" | agrees | Certificates are not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting" | agrees | Certificates are not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "Serving the API, in `secret` or `user` mode, on a non-loopback listener without TLS" | agrees | Transport is not touched |

## Data Flow

### Entry Point
- An operator, a script or an API client runs `show bgp`, `show bgp family <family>`, `show bgp peer`, `show bgp health` or `show bgp rs peers`, with or without `| capabilities`, `| statistics`, `| extensive` or `| session-facts`, or an action command of the BGP peer package.

### Transformation Path
1. The dispatcher routes the command to its handler: a builtin handler of the BGP peer command package, or the route server plugin over the plugin protocol.
2. The handler builds one row for each peer from `plugin.PeerInfo` (or, in the route server, from its own `PeerState`), keyed by the `field*` constants.
3. `ApplyPipes` reads the declared shape, column order, address fields and table labels of the command, and renders or narrows the answer.
4. The looking glass asks `show bgp` through the dispatcher and reads each row by key to draw its peer pages and its birdwatcher answer.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Handler to pipe layer | a row map, read by the declared key names | No |
| Engine to route server plugin | the command answer as JSON, and the Stage 1 declaration of columns and address fields | No |
| Daemon to looking glass, REST, gRPC, MCP, SSH and web clients | the JSON answer | No |

### Changed-Wire Census

**Search evidence:** searched `internal`, `cmd`, `pkg`, `scripts` and `test` in Go, Python, shell, templ and `.ci` files for the command strings `show bgp health`, `show bgp rs peers`, `| capabilities`, `| statistics` and the wire method `ze-bgp:show-health`, and the BGP plugins tree for every use of `fieldPeer`, `fieldAddress`, `fieldName` and `tokenAddress`. Positive control: the search for `show bgp health` found the handler's own constant in `health.go`. The looking glass and the web component were searched for row reads by the keys `peer`, `address`, `name` and `peer-address`; the web component holds none. No Python or shell reader of these answers was found. Not searched: the test readers of the action answers (the red unit test of AC-12 and the scoped `.ci` runs find them), and `website/` beyond listing the pages that show the commands.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|---------------------------------------|
| peer-row keys of the BGP peer command package | writer | `summary.go`, the summary row loop | writes `fieldAddress`, `fieldName` | migrates: `name` becomes `peer` |
| peer-row keys of the BGP peer command package | writer | `summary.go` `buildPeerCapabilitiesResponse` | writes the address under `fieldPeer` | migrates: address under `address`, name under `peer` |
| peer-row keys of the BGP peer command package | writer | `summary.go` `buildPeerStatisticsResponse` | writes `fieldAddress` | migrates: gains `peer` |
| peer-row keys of the BGP peer command package | writer | `health.go` `handleShowBGPHealth` | writes the address under `fieldPeer` | migrates: address under `address`, name under `peer` |
| peer-row keys of the BGP peer command package | writer | `peer.go` `handleBgpPeerList`, `buildPeerDetailResponse` | write `fieldName` | migrates: `name` becomes `peer`; the map key stays the address |
| peer-row keys of the BGP peer command package | writer | `session_facts.go`, the live row builder and `buildConfiguredOnlyFactsRow` | write `fieldAddress`, `fieldName` | migrates: `name` becomes `peer` |
| peer-row keys of the BGP peer command package | reader | `peer.go` `registerColumns`, `registerShapes`, `registerAliases`; `health.go` `registerHealthShape` | name the keys by constant | migrates with the writers |
| peer-row keys of the BGP peer command package | reader | `internal/component/lg/handler_api.go` `protocolID`, `peerAddress`, and the same reads in `handler_ui.go` | read `name` and `address` | migrates: reads `peer` for the name; `address` is unchanged |
| peer-row keys of the BGP peer command package | reader | fixtures under `internal/test/fixture` (`ui_fixture_show_bgp_peer_rows.go`, `ui_fixture_show_bgp_declared_shapes.go`, `plugin_fixture_03_bgp.go`) and the `.ci` files that run them | assert on the keys | migrates: each assertion follows the new key |
| peer-row keys of the BGP peer command package | reader | a script or API client outside the repository that reads `\| json` | none in the tree | no migration: Ze is unreleased and the documentation pages state the keys |
| `show bgp rs peers` row keys | writer | `rs/server_handlers.go` `(*routeServer).peerStatus` | writes `tokenAddress` | migrates: gains `peer` |
| `show bgp rs peers` row keys | reader | `rs/server.go` `commandDecls` | declares `address`, `remote`, `up` | migrates: gains `peer` |
| `show bgp rs peers` row keys | reader | fixtures `ui_fixture_show_bgp_plugin_shapes.go`, `plugin_fixture_04_route_server.go`, `incoming_open_learned.go`, `mup_locator_origin_fixture.go` | read the rows | preserved: `address` keeps its key; a fixture that lists every key gains `peer` |
| action-answer keys of the BGP peer command package | writer | `admin.go` `handlePeerDisable`, `handlePeerEnable`; `notify.go`; `create.go`; `reset.go` `resetPeerResult.row`; the teardown, pause, resume and flush handlers in `peer.go` | write the address under `fieldPeer` | migrates: address under `address`, name under `peer` |
| action-answer keys of the BGP peer command package | reader | `register_reset.go` and `peer.go` `registerColumns` (the reset and `create bgp peer` column orders) | name `fieldPeer` first | migrates with the writers |
| action-answer keys of the BGP peer command package | reader | a script or API client outside the repository | none in the tree | no migration: Ze is unreleased |

### Integration Points
- `command.RegisterColumns`, `command.RegisterAddressFields`, `command.RegisterTableColumnLabels` - each declaration that names a retired key follows the writer.
- The route server's `commandDecls` - the column list of `show bgp rs peers`.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | The route server receives the configured peer name in the state event it already subscribes to | `peerMap` in `internal/component/bgp/format/json.go` writes `name` in the peer object; the route server's event decoder was not read | read the route server's event decoder at implementation; keep the name in `PeerState` from that event | unvalidated |
| A-2 | A peer with no configured name exists (a dynamic peer) | the live `session-facts` builder writes `fieldName` only when the name is not empty | AC-8 fixes the answer for that peer | unvalidated |
| R-1 | A reader of a retired key is missed and silently reads nothing | a looking-glass page shows no peer name; a fixture reads an empty string | `TestNoPeerAnswerWritesAnAddressUnderPeer` over every builder, and the census rows above each carry a test | open |
| R-2 | The flush answer loses the selector the operator typed | a fixture that asserts `peer` holds `*` goes red | AC-10 states the new answer; the flushed peers stay listed under `peers` | open |
| R-3 | A sibling spec edits the same declarations | `spec-show-bgp-operators-over-identity-keyed-rows` and `spec-show-bgp-rib-best-row-top-level-fields` touch address-field declarations | this spec changes peer rows only; route rows and identity keys are theirs | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `show bgp health \| display address peer \| json` through `ze cli -c` | → | `handleShowBGPHealth` | `test/ui/show-bgp-peer-address-name.ci` |
| `show bgp rs peers \| json` through `ze cli -c` | → | `(*routeServer).peerStatus` | `test/ui/show-bgp-peer-address-name.ci` |
| the looking-glass peers page | → | the looking glass's reader of `show bgp` rows | `TestPeersPageReadsPeerName` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `show bgp \| json` with a peer `edge1` at `192.0.2.1` | the row holds `address` `192.0.2.1` and `peer` `edge1`, and holds no key `name` | `hostname` and `domain` stay: they hold the FQDN the peer announced, another fact than the configured name |
| AC-2 | `show bgp \| capabilities \| json` and `show bgp peer \| capabilities \| json` | each row holds `address` `192.0.2.1` and `peer` `edge1` | the `negotiated` object keeps its keys, `hostname` included: it is the capability content |
| AC-3 | `show bgp \| statistics \| json` | each row holds `address` `192.0.2.1` and `peer` `edge1` | every counter and rate key stays as it is: none names the peer |
| AC-4 | `show bgp health \| json` | each row holds `address` `192.0.2.1` and `peer` `edge1` | the aggregate keys `count` and `not-established` stay beside the rows |
| AC-5 | `show bgp rs peers \| json` on a daemon that runs the route server | each row holds `address` `192.0.2.1` and `peer` `edge1` | `remote`, `up`, `peer-owner` and the connection id stay: `peer-owner` names an owner id and not the peer's address or name |
| AC-6 | `show bgp peer \| json` and `show bgp peer \| extensive \| json` | the row under the key `192.0.2.1` holds `peer` `edge1` and no key `name`; a `\| session-facts` row holds `address` and `peer` | the map key stays the peer address: `spec-show-bgp-operators-over-identity-keyed-rows` owns how operators read it |
| AC-7 | the chains `\| display address peer` and `\| resolve`, typed after `show bgp`, `show bgp \| capabilities`, `show bgp \| statistics`, `show bgp health` and `show bgp rs peers` | all five accept both chains; `display` answers the two fields of each row, and `resolve` adds `address-name` beside `address` | `resolve` adds nothing beside `peer`: it holds a name, and it is in no address-field list |
| AC-8 | a peer with no configured name | its row holds `address` and holds `peer` as the empty string, so every row of an answer has one set of keys | none: a row without the `peer` key is not permitted, because a table and a `display` then read two row shapes |
| AC-9 | `show bgp \| table` | the header reads `Neighbor` over the addresses and `Peer` over the names | none: the two labels are what the table printed before the change |
| AC-10 | an action command of the package that names one peer (teardown, pause, resume, enable, disable, notify, create, a reset row, a flush of one peer) | the answer holds the peer's address under `address` and its configured name under `peer`; a flush of several peers lists their addresses under `peers` | the other keys of each answer (`admin-state`, `action`, `code`, `subcode`, `message`) stay: none names the peer |
| AC-11 | the looking-glass peers page, peer detail page and `GET /api/looking-glass/protocols/bgp` | each peer is shown and listed with its configured name and its address, read from `peer` and `address` | the birdwatcher and RFC 8522 keys the looking glass writes stay as they are: that contract is normative |
| AC-12 | every row builder and action answer of the BGP peer command package and the route server's `peerStatus`, run over a peer named `edge1` at `192.0.2.1` | every value under `address` is `192.0.2.1` and every value under `peer` is `edge1` | a key `name` survives where it names another thing than the peer (a capability name, a signal name) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestPeerRowsCarryAddressAndPeer` (BGP peer command package) | AC-1, AC-2, AC-3, AC-4, AC-6: red today on `\| capabilities` and health, whose address sits under `peer` | |
| `TestPeerRowWithoutNameCarriesEmptyPeer` | AC-8 | |
| `TestNoPeerAnswerWritesAnAddressUnderPeer` | AC-10, AC-12: red today on every writer of `fieldPeer` | |
| `TestPeerRowDeclarationsNameAddressAndPeer` | AC-7, AC-9: every peer-row command declares `address` as its address field and never `peer`; the `Peer` label sits on `peer` | |
| `TestRouteServerPeerStatusCarriesPeerName` (route server package) | AC-5 | |
| `TestPeersPageReadsPeerName` (looking glass package) | AC-11 | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `show-bgp-peer-address-name` | `test/ui/show-bgp-peer-address-name.ci` | an operator types `\| display address peer` and `\| resolve` after each of the five answers and reads the same two keys in each | | <!-- doc-links: ignore (file this spec plans and has not created yet) -->
| `show-bgp-peer-rows`, `show-bgp-declared-shapes`, `bgp-health-show`, `bgp-peer-fqdn-display`, `rs-extended-open-families` | `test/ui/`, `test/plugin/` | existing scenarios, converted to the new keys with no assertion removed | |

## Subsystems changed
- `internal/component/bgp/plugins/cmd/peer` - every peer row and action answer writes `address` and `peer` with one meaning each; the column orders, address-field lists and table labels follow; `name` leaves the peer rows
- `internal/component/bgp/plugins/rs` - the `show bgp rs peers` row gains `peer`, and the Stage 1 column list follows
- `internal/component/lg` - the reader of `show bgp` rows reads the configured name from `peer`

### Integration Checklist
- [ ] YANG: N-A, no leaf or command changes. CLI grammar: N-A, no token changes. Pipe completeness: Yes, the address-field and column declarations of every changed answer. Doctor check: N-A, no new problem class. Plugin declarations: Yes, the route server's two declarations of `show bgp rs peers` (`./le plugin declarations check`)

### Documentation Update Checklist
- [ ] `docs/architecture/api/commands.md` (the answers of `show bgp`, `show bgp health`, the `capabilities` and `statistics` views), `docs/guide/command-reference.md`, `docs/guide/bgp-peering.md`, `docs/guide/cli.md`, `docs/features/cli-commands.md` and `docs/features/api-commands.md`: each example and key table that shows a peer row follows the new keys, in the phase that changes the writer. `./le spec citation anchors spec plan/release/fixes/spec-show-bgp-one-name-for-the-peer-address.md` lists the anchored claims

## Design presentation

### What changes
- Every peer row of the BGP command tree carries the peer's IP address under `address` and the configured peer name under `peer`.
- The key `name` leaves the peer rows, because `peer` now holds that fact.
- The answers of the action commands of the same package follow the same two meanings.
- The looking glass, the fixtures and the documentation follow in the same work. No alias is kept for a retired key.

### Before and after
- **Before:** `show bgp | json` answers a row holding `address` `192.0.2.1` and `name` `edge1`. `show bgp health | json` answers a row holding `peer` `192.0.2.1` and no name. `show bgp | capabilities | json` answers `peer` `192.0.2.1`. `show bgp | statistics | json` answers `address` `192.0.2.1` and no name. No single `display` chain reads the address in all four.
- **After:** all four, and `show bgp rs peers`, answer a row holding `address` `192.0.2.1` and `peer` `edge1`. One chain, `| display address peer`, reads all five. `| resolve` adds `address-name` in all five.
- **Table:** `show bgp | table` prints `Neighbor` and `Peer` as its first two headers before and after.

### Alternatives set aside
- **Keep `name` for the configured name and add no `peer` key.** One name for each fact as well, with a smaller diff. Set aside because the decision of 2026-11-24 names `peer` as the key of the configured name.
- **Add `peer` beside `name`.** Two keys for one fact on the same row, which is the defect this spec removes.
- **Change the five show rows and leave the action answers.** Smaller. Set aside because the action answers write the same constant, so `peer` would hold a name in one answer of the package and an address in the next.
- **Keep an alias for the retired keys.** `ai/rules/cli.md` forbids it before the first release.

### Documents departed from
none

### Choices for Thomas
- **The key `name` on peer rows.** The decision of 2026-11-24 says `peer` holds the configured name. The `show bgp` and `show bgp peer` rows already hold it under `name`. This design renames `name` to `peer` on those rows (recommended: one key for the fact, and the table already labels it `Peer`). The other answer is to keep `name` there and accept two keys for the configured name in the tree. Example: `show bgp peer | json` answers `"192.0.2.1": {"peer": "edge1", ...}` after the change, where it answers `"name": "edge1"` today.
- **The action answers.** The decision names five show answers. This design also changes the answers of the action commands of the same package, for example `request peer edge1 teardown` answers `"address": "192.0.2.1", "peer": "edge1"` where it answers `"peer": "192.0.2.1"` today (recommended). The other answer is to leave them, with `peer` holding an address there.
- **Route rows are not in this spec.** `show bgp rib` rows hold the peer address under `peer`, `show bgp rib best` rows under `best-peer`, and `| limit peer` selects on it. After this spec `peer` is a name on a peer row and an address on a route row. Recommended: give the route rows the same two keys in `plan/release/fixes/spec-show-bgp-rib-best-row-top-level-fields.md`, which already moves every reader of the route rows. The other answer is to leave the route rows as they are. Example: a route row would answer `"address": "192.0.2.1", "peer": "edge1"` where it answers `"peer": "192.0.2.1"` today.
- **Where the decision of 2026-11-24 is recorded.** It is recorded in this spec only. `ai/rules/documentation.md` puts an owner decision in the `## Design decisions` section of `docs/architecture/api/commands.md`, and that row is Thomas's to add.

## Implementation Steps

1. **Phase: Wiring** -- write the unit tests of the test plan against the current rows and see each one red for the reason its row states. Write `show-bgp-peer-address-name.ci` outside `test/` first (`/ze-test`).
2. **Phase: Peer rows** -- give `fieldPeer` and `fieldAddress` their one meaning in the BGP peer command package: the show rows, then the declarations and the table label, then the action answers. Convert the fixtures and `.ci` files that read these answers, with no assertion removed. Update the documentation pages that show the rows in this phase.
3. **Phase: Route server and looking glass** -- keep the configured name in the route server's peer state from the state event (A-1), write it in `peerStatus`, add it to both declarations, and move the looking glass's reader to `peer`.
4. **Phase: Prove** -- the scoped package tests under `ze_bgp`, the named `.ci` scenarios, `./le plugin declarations check`, `./le doc check all` and the changed-code lint of the three packages, run by the main thread.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path internal/component/bgp/plugins/cmd/peer/`, the same for `internal/component/bgp/plugins/rs/` and `internal/component/lg/`, `./le test functional ui`, `./le test functional plugin`, and `./le go lint run scope` for each of the three packages
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
