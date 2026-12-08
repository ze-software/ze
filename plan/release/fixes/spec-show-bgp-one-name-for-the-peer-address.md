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
| Updated | 2026-12-08 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Owner decisions

The ruling this spec builds is a row of `docs/architecture/api/commands.md`,
`## Design decisions`: the 2026-11-24 row on `peer` and `address` across the
five `show bgp` peer-row commands (recorded by `9dd069326e`, source
`plan/records/ruling-show-bgp-peer-and-address-keys.md`). It is cited in
`## Design documents` and is not copied here.

## Task

**The problem.** A row that IS a peer names the peer's IP address two ways
across the `show bgp` tree. The `show bgp` summary rows and the `| statistics`
rows name it `address`. The `| capabilities` rows and the `show bgp health`
rows name it `peer`. The configured peer name has the same defect one step
further: the summary rows and the `show bgp peer` rows name it `name`, and the
other rows do not carry it at all. A chain or a script written for one answer
does not read the next one.

**The decision.** Thomas decided on 2026-11-24 (the row of
`docs/architecture/api/commands.md` named under Owner decisions) that every one
of these rows carries both facts under two names with one meaning each:
`address` holds the peer's IP address, and `peer` holds the configured peer
name.

**What the rulings settle beyond the row (decided 2026-12-08; each was put to
Thomas before).** The records answer these, so they are not asked
(`ai/META-DECISIONS.md`, "Look for the information before asking Thomas"):

- **D-1, the key `name` leaves the peer rows.** The row gives the configured
  name to `peer` on the `show bgp` row, which holds it under `name` today, so
  keeping `name` there leaves two keys for one fact on one row: a duplicate
  spelling, which `ai/rules/cli.md` replaces outright, and two names for one
  concept, which `docs/contributing/writing-style.md` ("Synonym rotation")
  excludes. The `show bgp peer` rows are views of the same subject (the
  2026-12-07 row of `docs/architecture/api/commands.md`: one data tree per
  subject, `show bgp peer*` folded into `show bgp`), and "One vocabulary per
  subject" (`docs/architecture/cli/output-and-pipes.md`) gives every view of a
  subject one field name, so they name the configured name `peer` too.
  `spec-show-bgp-operators-over-identity-keyed-rows` leaves `name` on the
  `show bgp peer` row for this spec to move (its `## Design documents` verdict
  on the 2026-11-24 `peer` and `address` row).
- **D-2, the action answers of the BGP peer command package follow.** Each
  writes the peer through the same constant, `fieldPeer`, as the peer rows. Its
  meaning becomes the configured name, and the ruling's record reads each fact
  as one key with one meaning, so an action answer that kept the IP address
  under `peer` would give the package's one key two meanings: a script that
  reads `peer` from `request peer edge1 teardown` would read `192.0.2.1` where
  `show bgp health` answers `edge1` for the same peer. "One vocabulary per
  subject" names the same rename ("Never rename `address` to `peer`"). So every
  answer of the package names the IP address `address` and the configured name
  `peer` (AC-10, AC-13 to AC-15). This spec converts these answers; the RIB's
  four action answers are D-4.
- **D-3, route rows.** Settled by `spec-show-bgp-rib-best-row-top-level-fields`,
  its D-5: a `show bgp rib` route row and a best row hold the peer's IP address
  under `address` and the configured name under `peer`. That spec converts them
  and their readers; this spec does not touch them.
- **D-4, the RIB's action answers follow, by the reading D-2 uses (decided
  2026-12-08 by the main session).** `request bgp rib inject`,
  `request bgp rib withdraw` and the hidden internal
  `request bgp rib refresh-selected` and `request bgp rib refeed-local` write
  the peer's IP address under `peer` today. D-2's argument holds for them word
  for word: the record gives each fact one key with one meaning, and a script
  that reads `peer` from `request bgp rib withdraw 192.0.2.1 ipv4/unicast
  10.0.0.0/24` would read `192.0.2.1` where `show bgp health` answers `edge1`.
  The other side was an acceptance criterion of
  `spec-show-bgp-rib-best-row-top-level-fields` (its former AC-21), which no
  owner approved: an agent's scope line is neither a ruling nor a page, so the
  rulings and the pages are not inconsistent and the question is not put to
  Thomas (`ai/META-DECISIONS.md`, "Look for the information before asking
  Thomas"). So the four answers name the IP `address` and the configured name
  the RIB holds for that session `peer`: that withdrawal answers
  `"address": "192.0.2.1", "peer": "edge1"`. That spec converts them, because
  it already splits the constant these four answers share with the route row
  (its D-5, its amended AC-21); this spec does not touch the RIB.
- **One convention for a peer with no configured name, in both specs.** The
  2026-11-24 row forbids a peer row "carrying one of the two facts without the
  other", so the key is written on every row and holds the empty string when
  the peer has no name (AC-8, AC-10). A row that left `peer` out would carry the
  address without the other key, and a table or a projection would read two
  row shapes in one answer. `spec-show-bgp-rib-best-row-top-level-fields`
  writes route rows, best rows and the RIB's action answers the same way (its
  D-5 and D-6, aligned on 2026-12-08 from leaving the key out).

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

**What the route server needs first.** The route server plugin does not know
the configured peer name today. It asks for the text encoding of BGP events,
and the text state event line states no name, while the JSON and the
structured forms of the same event do. The work therefore adds the name to the
text state line and carries it through every reader of that line.

**Readers outside the BGP peer command package.** The looking glass, the web
BGP summary page, the CLI dashboard, three peer completion readers, the ExaBGP
bridge's neighbor inspection and two website demo validators each read `name`
from a peer row. Each one moves to `peer` in the same work. None fails loudly
when the key is absent: each reads an empty name.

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
  → Decision: the 2026-11-24 rows: `peer` is the configured name and `address` the IP on the five peer-row answers; an identity-keyed map keeps the raw IP as its key and `| resolve` decorates inside the row
- [ ] `docs/architecture/cli/output-and-pipes.md` - "How to structure a command payload so pipes work", "One vocabulary per subject"
  → Constraint: every view of the `show bgp` subject, and every answer of the BGP peer command package, names the peer's IP `address` and its configured name `peer`; no view keeps `name` or an IP under `peer` (D-1, D-2)
- [ ] `ai/rules/cli.md` - one concept carries one name
  → Constraint: no alias for a retired key; JSON keys are kebab-case
- [ ] `ai/doors/bgp-engine.md` - an event field is a contract with plugins outside the repository
  → Constraint: a change to an event field is made on purpose, with its page, and the ExaBGP bridge is checked in the same change
- [ ] `ai/doors/system-plugins.md` - the ExaBGP wrapper
  → Constraint: the script sees ExaBGP's formats only; a key the bridge reads from a Ze answer is the bridge's to follow, and the answer it writes to the script does not change
- [ ] `docs/architecture/api/text-format.md` - Message Headers
  → Constraint: the state line is a sequence of keyword and value pairs after `state <state>`; the ExaBGP bridge does not read it, it consumes Ze JSON events
  → Constraint: the page's state layout and grammar list fewer fields than `appendStateChangeText` writes, so the page is corrected to the producer in the phase that adds the name
- [ ] `docs/architecture/api/process-protocol.md` - Text Event Formatting: the scratch discipline
  → Constraint: the text line is built with appends into the caller's scratch, with no format string and no intermediate string
- [ ] `ai/META-DECISIONS-SITUATIONAL.md` - ExaBGP compatibility
  → Decision: ExaBGP compatibility lives only in the bridge and the migration, and what it needs is done, not asked

**Key insights:** (minimal context to resume after compaction)
- The two keys are constants in one file, `fieldAddress` and `fieldPeer` (`fields.go`); `fieldName` is the third constant this work retires from peer rows.
- `fieldPeer` holds an IP address in every writer today and its meaning becomes "configured peer name" in all of them.
- The table label of `name` is already `Peer` and the label of `address` is `Neighbor` (`registerAliases`), so the rendered table header does not change.
- The route server reads text events. The text state line carries no name; the JSON peer object and the structured event do, and the RIB plugin already keeps the name from them (`recordPeerName`).
- A peer name is one token that can spell a keyword of the state line (`state`, `reason`), so every reader of the line reads the value after `name` as a value.
- The route reflector refuses a state line holding a field it does not know, so it changes in the same commit as the formatter.

## Current Behavior

**Source files read:**
- [ ] `internal/component/bgp/plugins/cmd/peer/fields.go` - declares `fieldAddress = "address"`, `fieldPeer = "peer"` and `fieldName = "name"`; its comment records that `show bgp` and `| statistics` call the address `address` while `show bgp health` and `| capabilities` call it `peer`
- [ ] `internal/component/bgp/plugins/cmd/peer/summary.go` - the summary row loop writes `fieldAddress` and `fieldName`; `buildPeerCapabilitiesResponse` writes `fieldPeer` holding `peer.Address.String()` and no name; `buildPeerStatisticsResponse` writes `fieldAddress` and no name
- [ ] `internal/component/bgp/plugins/cmd/peer/health.go` - `handleShowBGPHealth` writes `fieldPeer` holding `p.Address.String()` and no name; `registerHealthShape` declares `fieldPeer` first in the column order and as the one address field
- [ ] `internal/component/bgp/plugins/cmd/peer/peer.go` - `registerColumns` orders the summary rows from `fieldAddress, fieldName`, the `show bgp peer` rows from `fieldName`, the `| capabilities` rows from `fieldPeer` and the `| statistics` rows from `fieldAddress`, and the `create bgp peer` record from `fieldPeer`; `registerShapes` declares the address fields `address` and `peer` for `show bgp` and `show bgp family`, `local-ip`, `peer` and `address` for `show bgp peer`, and none for `show bgp peer history`; `registerAliases` labels the table column `address` as `Neighbor` and `name` as `Peer`; `handleBgpPeerList` and `buildPeerDetailResponse` build rows keyed by peer address and write `fieldName` only when the peer has a name
- [ ] `internal/component/bgp/plugins/cmd/peer/peer.go` (action handlers) - the teardown handler, `handleBgpPeerDelete` and `peerFlowControl` (pause, resume) answer the address under `fieldPeer`; each holds only the address `ResolveSinglePeer` returned. `handleBgpPeerFlush` answers four shapes: one flushed peer has its address under `fieldPeer`; several peers flushed for a caller restricted to some peers have `fieldPeer` holding `*` beside the addresses under `fieldPeers`; a flush of every peer has `fieldPeer` holding `*` and no list; a selector that names several peers has `fieldPeer` holding the selector text as typed, which can be an address list, beside the addresses under `fieldPeers`. `flushUnmatchedSelector` answers the typed address under `fieldPeer`. `handlePeerHistory` answers the address under `fieldPeer` beside `transitions` and `count`
- [ ] `internal/component/bgp/plugins/cmd/peer/session_facts.go` - the live row builder and `buildConfiguredOnlyFactsRow` each write `fieldAddress`, and `fieldName` when the peer has a name
- [ ] `internal/component/bgp/plugins/cmd/peer/reset.go` - `resetPeerResult.row` writes the address under `fieldPeer`, the name under `fieldName`, then `group`, `peer-owner`, `destination-session`, `action`, `result` and `reason`
- [ ] `internal/component/bgp/plugins/cmd/peer/register_reset.go` - the six reset commands declare the column order `fieldPeer, fieldName, fieldGroup, fieldAction, result, reason`
- [ ] `internal/component/bgp/plugins/cmd/peer/admin.go` - `handlePeerDisable` and `handlePeerEnable` answer the peer address under `fieldPeer`
- [ ] `internal/component/bgp/plugins/cmd/peer/notify.go` - the notify handler answers the peer address under `fieldPeer` beside `code` and `subcode`
- [ ] `internal/component/bgp/plugins/cmd/peer/create.go` - the create handler answers the peer address under `fieldPeer` beside `remote-as` and `message`
- [ ] `internal/component/bgp/plugins/rs/server_handlers.go`, `server.go` - `(*routeServer).peerStatus` writes the address under `tokenAddress` and no name; `commandDecls` declares the columns `address`, `remote`, `up` and the address field `address` for `show bgp rs peers`; `RunRouteServer` asks for the text encoding (`SetEncoding`)
- [ ] `internal/component/bgp/plugins/rs/server_text.go` - `parseTextState` reads the state line by keyword into `Event`, which has no name field; a token it does not know is skipped one token at a time, so the value after an unknown keyword is read as a keyword
- [ ] `internal/component/bgp/format/text_human.go` - `appendStateChangeText` writes `peer <address> remote as <asn> state <state>` and then optional keyword and value pairs (`peer-owner`, `connection-id`, `reason`, the close notification, `initial-replay`, `destination-session`, five flags, `session-generation`); it writes no name
- [ ] `internal/component/bgp/format/json.go` - `peerMap` writes `name` in the peer object of a BGP event in the JSON encoding only
- [ ] `internal/component/bgp/plugins/rib/rib_peer_name.go` - `recordPeerName` keeps the name a state event states, from the JSON event and from the structured event (`PeerName`), and removes it when the event states none
- [ ] `internal/component/bgp/plugins/rr/native_events.go` - `textState` reads the fields after the state value and refuses the event on a field it does not know ("unknown state metadata")
- [ ] `internal/component/bgp/plugins/watchdog/watchdog.go` - `parseStateEvent` scans the line for `state`, `reason` and `initial-replay` and skips every other token one at a time
- [ ] `internal/plugins/redistribute/register.go` - `parseStateEvent` scans the line for `state` and `reason` and skips every other token one at a time
- [ ] `internal/component/lg/handler_api.go` - `protocolID` reads a `show bgp` peer row by `name`; `peerAddress` reads it by `address`, with `peer-address` as a second spelling
- [ ] `internal/component/lg/handler_ui.go` - the peer lookup of the detail page matches its argument against the `address` and the `name` of each `show bgp` row
- [ ] `internal/exabgp/bridge/bridge_show_neighbor.go` - `showNeighborPeerDTO` decodes each `show bgp peer | session-facts` row, with the configured name read from `name`; `decodeShowNeighborPeer` copies it into `ShowNeighborPeer.Name`
- [ ] `internal/component/web/page_bgp_summary.go` - `fetchBGPSummaryPeers` asks `show bgp` and keys the live state of each peer by the row's `name`
- [ ] `internal/component/cli/model_dashboard_render.go` - the dashboard peer detail prints the `name` of a `show bgp peer | extensive` row
- [ ] `internal/component/cli/client/main.go` - `fetchPeerSelectorsFromDispatch` and `fetchPeerSelectors` read `name` from `show bgp peer` rows to offer the name as a selector
- [ ] `internal/plugins/completion/peers.go` - `peerEntry` reads `name` from `show bgp peer` rows for shell completion
- [ ] `internal/le/site/terminaldemo/scenarios_routing.go` - `policyTransitConnections` reads `name` from a `show bgp peer | extensive` row
- [ ] `internal/le/site/terminaldemo/validate_showcase.go` - `requireShowcasePeers` reads `name` from `show bgp peer` rows
- [ ] `internal/component/command/answer_shape.go`, `pipe_resolve.go` - `RegisterAddressFields` is the complete set of keys `| resolve` and `| origin` decorate; `resolveJSON` adds `<key>-name` beside a declared key whose value parses as an IP address

**Behavior to preserve:**
- Every answer keeps its shape, its envelope key (`peers`), its row count and its row order.
- `show bgp peer` rows stay keyed by peer address.
- `| resolve` and `| origin` keep decorating the peer address of every answer that carries it in a field.
- The rendered table header of `show bgp` stays `Neighbor` then `Peer`.
- `hostname` and `domain` (the FQDN capability the peer sent) stay: they are another fact than the configured name.
- The birdwatcher and RFC 8522 answers the looking glass serves keep their keys.
- `show bgp rib` route rows and best rows are not touched here: `spec-show-bgp-rib-best-row-top-level-fields` gives them `address` and `peer` with the same meanings (its D-5, this spec's D-3). The answers of the RIB's action commands (`request bgp rib inject`, `withdraw`, `refresh-selected`, `refeed-local`) are not touched here either: that spec gives them `address` and `peer` with the same meanings (its amended AC-21, this spec's D-4).

- The ExaBGP answer the bridge writes for `show neighbor` and `peer show` keeps every byte.
- The text state line keeps every field it has, in the order it has them, and a peer with no configured name gets the line it gets today.
- The JSON and structured forms of the state event are not touched.

**Behavior to change:**
- Every peer row of a list answer (`show bgp`, `| capabilities`, `| statistics`, `show bgp health`, `show bgp rs peers`, `| session-facts`) carries the IP address under `address` and the configured name under `peer`. The keyed views, `show bgp peer` and its `| extensive`, carry the IP as the map key of each row and the configured name under `peer` inside it (AC-6); they gain no `address` key, because the key already holds that fact and the 2026-11-24 row on decoration keeps it the key. How an operator reads that key is owned elsewhere: `spec-show-bgp-operators-over-identity-keyed-rows` declares it under the name `address` for `| resolve` and `| origin`, which write `address-name` inside the row, and `spec-show-bgp-structured-tree` turns those views into `peers[]` rows holding `address` and `peer` (its AC-K1). Until then a projection such as `| display address peer` after `show bgp peer` reads `peer` from each row and the address only as the key.
- No peer row carries the configured name under `name`.
- No answer of the BGP peer command package writes an IP address, a wildcard or a selector under `peer`.
- The text state line states the configured peer name.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Named payload keys | `internal/component/bgp/plugins/cmd/peer/fields.go`, the `field*` constants | Names each key once so a declaration and a row builder cannot spell it two ways | extends: `fieldPeer` and `fieldAddress` each get one meaning in the constant's comment, and every writer follows it. No second set of constants is added |
| Column order declaration | `command.RegisterColumns`, called from `registerColumns` and `registerHealthShape` | Orders the columns of each answer by key name | extends: each peer-row order starts `address`, `peer` |
| Address-field declaration | `command.RegisterAddressFields`, called from `registerShapes` and `registerHealthShape` | Names the keys `\| resolve` and `\| origin` decorate | extends: every peer-row answer declares `address`; `peer` leaves every list because it no longer holds an address |
| Table column labels | `command.RegisterTableColumnLabels`, called from `registerAliases` | Labels `address` as `Neighbor` and `name` as `Peer` | extends: the `Peer` label moves from the key `name` to the key `peer` |
| Plugin answer-shape declaration | `rpc.CommandDecl` `Columns` and `AddressFields`, in the route server's `commandDecls` | Declares the columns and address fields of `show bgp rs peers` at Stage 1 | extends: the column list gains `peer`; the declaration format does not change |
| Peer name in the state event | `internal/component/bgp/format/json.go` `peerMap` (JSON), the structured event's `PeerName`, read by `internal/component/bgp/plugins/rib/rib_peer_name.go` `recordPeerName` | States the configured name to a subscriber that takes the JSON or the structured form; the RIB plugin keeps it from there. The text form states no name | extends: the text form states the name too, so the three encodings of one event state the same facts, and the route server keeps it the way the RIB plugin does. No call into the reactor |
| Text state event line | `internal/component/bgp/format/text_human.go` `appendStateChangeText`; `docs/architecture/api/text-format.md`, "Message Headers" | Writes the state and a run of optional keyword and value pairs, appended without a format string | extends: one more optional pair, `name <name>`, written when the peer has a configured name |
| Plugin config delivery | `Registration.WantsConfig`, used by the route server for the `bgp` root (`internal/component/bgp/plugins/rs/server.go`) | Hands the plugin the `bgp` config tree, which holds each peer's name and remote address | does not apply: reading the name from the tree would resolve name to address a second time, group inheritance included, beside the reactor that already holds the pairing, and the two could disagree |
| Command dispatch from a plugin | `DispatchCommand` (`docs/architecture/api/process-protocol.md`, "Inter-Plugin Communication") | Lets a plugin run `show bgp peer` and read its answer | does not apply: it would make the route server's answer depend on another plugin's rows and add a dispatch to each `show bgp rs peers` |
| Key alias for a retired spelling | none exists for payload keys | - | does not apply: `ai/rules/cli.md` forbids an alias for a retired spelling before the first release |

## Design documents

The change renames payload keys and the readers of them. Most decision rows
below govern config, the bus, forwarding or listeners, which this spec does
not touch; each still carries its verdict.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | the door every change reads | "The command registry and its declared answer shapes, the YANG schema, the JSON format" | agrees | The key change is deliberate, every reader the repository carries is converted in the same work, and the pages that show the answers change with it |
| `ai/doors/api-surfaces.md` | Who depends on it from outside | the door covering `internal/component/lg` | "which is normative: endpoints, envelope, snake_case keys" | agrees | The looking glass changes only the key it reads the configured name from; the birdwatcher answer it writes keeps every key |
| `ai/doors/bgp-plugins.md` | Boundaries | the door covering `internal/component/bgp/plugins` | "A plugin declares its commands twice, and both must agree." | agrees | The route server's column list gains `peer` in both declarations. The name reaches the plugin in the text state event, which gains it in this work, never through a call into the reactor |
| `ai/doors/bgp-engine.md` | Who depends on it from outside | the door covering `internal/component/bgp/format` | "Change it on purpose, with its page, and check the ExaBGP bridge in the same change." | agrees | The text state line gains one field on purpose, `docs/architecture/api/text-format.md` changes in the same phase, and the bridge was checked: it reads Ze JSON events and never this line |
| `ai/doors/system-plugins.md` | Who depends on it from outside | the door covering `internal/exabgp` | "The script was written against ExaBGP, and Ze's own CLI does not reach it" | agrees | The script sees the bridge's ExaBGP answer, which keeps every byte; only the key the bridge reads from Ze's `session-facts` rows changes |
| `docs/architecture/api/text-format.md` | Message Headers | the page of the text state line | "This is Ze's native IPC format, not the ExaBGP script protocol." | agrees | The new field is a field of Ze's own format. The bridge does not forward it and no ExaBGP script sees it |
| `docs/architecture/api/text-format.md` | Message Headers | the page of the text state line | "State events dispatch directly on `state`" | agrees | `name <name>` follows the state value, so the line still starts `peer <address> remote as <asn> state <state>` and a reader dispatches as before. The page's layout and grammar gain the field |
| `docs/architecture/api/process-protocol.md` | Text Event Formatting: the scratch discipline | the page of the text event path | "No format strings." | agrees | The name is appended to the caller's scratch as bytes, like the reason beside it |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | No command path, selector or pipe operation changes; only keys inside the rows |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "Every pipe operation has a generic implementation that works on any answer" | agrees | `display`, `resolve` and `origin` stay generic and read the new keys through the existing declarations; the `capabilities` and `statistics` replacements keep rows under `peers` |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | Restart, reboot and restore are not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a list holding a single object renders vertically as key-value rows" | agrees | The layout rules are not touched and the structured formats keep their shape; only two key names change |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "never subcommands under `show bgp peer`" | agrees | The design names the two views as the pipe operations they are and adds no subcommand |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "no `request interface` command" | agrees | No interface command is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No interface command, shell or CLI, is added, removed or changed; the change is the keys inside BGP peer rows and action answers |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree" | agrees | No command path, view subcommand or sub-table is added, and no bare default changes what it prints beyond the key names and the `peer` column that the `\| capabilities`, `\| statistics`, `show bgp health` and `show bgp rs peers` rows gain: the work names keys inside rows that already exist. Inside the `show bgp` subject every list view (the summary rows, `\| capabilities`, `\| statistics`, `show bgp health`, `\| session-facts`, `show bgp rs peers`) names the peer with the same two keys, so `\| get` and a row operator read one vocabulary whichever of them they re-root. The keyed views, `show bgp peer` and its `\| extensive`, hold the configured name under `peer` and the address as the map key of each row (AC-6): `spec-show-bgp-operators-over-identity-keyed-rows` names that key `address` for the decorating operators, and `spec-show-bgp-structured-tree` turns them into `peers[]` rows holding `address` (its AC-K1), after which a row operator reads both keys there too. Folding `show bgp health`, `show bgp rs peers` and `show bgp peer` into one tree is `spec-show-bgp-structured-tree`'s work; this spec gives those rows the keys the folded tree keeps |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "`\| status` and `\| summary` are standard pipe commands across subjects" | agrees | No pipe operator is added, renamed or removed. `\| limit peer <sel>` keeps its key: it names the selector, not a row field. The row keys serve the generic operators: `\| where peer = edge1` and `\| select address peer`, once `spec-cli-pipe-column-modifiers` builds them, read the same two keys on all five answers. AC-7 and the Wiring Test type `\| display address peer`, the projection that exists at HEAD (`pipeCatalog`); when `\| select` replaces it, that spec moves every chain that types `display`, these included |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally" | agrees | The `\| capabilities`, `\| statistics`, `show bgp health` and `show bgp rs peers` rows gain one column, `peer`, and the `show bgp` and reset rows exchange `name` for `peer` with no change of width. The rendered table follows the renderer's fit, whatever it is when this lands, and the structured formats change key names only, never shape with width |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Keep the raw IP address as the map key" | agrees | `show bgp peer` rows stay keyed by the peer's IP address (AC-6). The decoration `\| resolve` adds lands inside the row as `address-name`, beside `address` on the list answers; `spec-show-bgp-operators-over-identity-keyed-rows` owns the decoration of the map key itself. `peer` holds a name and is in no address-field list, so nothing decorates it |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "`peer` holds the configured peer name" | agrees | This spec builds the row: each of the five answers, and every other peer row and action answer of the BGP peer command package (D-1, D-2), holds the IP address under `address` and the configured name under `peer` (AC-1 to AC-5, AC-10, AC-12 to AC-15). No row of them holds the IP under `peer`, and none carries one fact without the other: a peer with no configured name answers `peer` as the empty string (AC-8), the convention `spec-show-bgp-rib-best-row-top-level-fields` follows on route rows and on the RIB's action answers (D-4). The two pipe views keep the decision as the row names them, since only their paths moved |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Nest `show bgp rib` path attributes under `attributes`" | agrees | Route rows are not touched here: `spec-show-bgp-rib-best-row-top-level-fields` nests their attributes and gives them `address` and `peer` (its D-5, this spec's D-3) |
| `docs/architecture/cli/output-and-pipes.md` | How to structure a command payload so pipes work | the section the design relies on for one name for each fact across the views of `show bgp` | "Use the same kebab-case field name across every view of a subject." | agrees | After the work every view of the `show bgp` subject names the peer's IP address `address` and its configured name `peer`; today two views name the IP `peer`, the rule's own forbidden example ("Never rename `address` to `peer`"), and two name the configured name `name` (D-1, D-2) |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "Preserve LLGR_STALE on every further advertisement" | agrees | No advertisement, community handling or graceful-restart path is touched; the page is derived from the BGP plugins, where only answer keys and the text state line change |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "the Section 4.6 NO_EXPORT the GR egress filter adds is not dropped by the Suppress" | agrees | No egress filter or `send-community` handling is touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X" | agrees | No YANG node is added or moved; the change is answer keys and an event field |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No BFD leaf is touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Standardize all BFD clients on the BGP form" | agrees | No BFD client grammar is touched |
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
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | No engine operation is added and none changes the message it carries: the state event keeps its name and gains one field in its text form. The command answer and the Stage 1 declaration keep their formats |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "never drops events on queue overflow" | agrees | Delivery is not touched: the state line is a few bytes longer for a named peer and is queued and delivered as before |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "is dropped when it fails, and ze starts without it" | agrees | Plugin start is not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "mints one internal, non-wire boolean grant" | agrees | No grant is touched |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes it sends together" | agrees | The RIB and its output order are not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "starts each declared external program in query mode" | agrees | Offline validation is not touched; the route server's declaration stays a pure value |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | Refusal accounting is not touched |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "use symmetric `short-lived` and `long-lived` containers" | agrees | Graceful restart config is not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "answers a route refresh the way ExaBGP does" | agrees | Route refresh is not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection" | agrees | The answer the bridge writes to the script stays in the 5.0 format with every byte it has. The bridge builds it from Ze's `show bgp peer \| session-facts` rows, and its reader of those rows moves from `name` to `peer` with the rows |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | The wrapper stays an ordinary endpoint; only a key its neighbor inspection reads changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB" | agrees | Migration is not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "over pooled `WriteBatchFrame` `MuxConn` batching" | agrees | The bridge takes its session events as JSON, whose peer object keeps its fields, and its UPDATEs as `base64`. It never receives the text state line, so the new text field does not reach it |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "the entry in the bin directory is a launcher script, never a symbolic link" | agrees | The install layout is not touched; the page is derived from the completion package, where only a JSON key read changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The launcher runs the latest installed version" | agrees | The launcher is not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The systemd unit that ze install systemd writes runs the launcher" | agrees | The unit is not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Old versions are kept: installing a version removes no other" | agrees | Version handling is not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The version commands take the spelling the CLI grammar requires" | agrees | No command is added or respelled |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "There is no install.sh" | agrees | No release artifact is touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Ze does not require root to run" | agrees | Privileges are not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "A first-release version directory holds ze alone" | agrees | The version directory is not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-06 | "emits the root-privileged kernel-module loading pre-step" | agrees | The unit is not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only" | agrees | No config printer or parser is touched; the page is derived from packages where only a row key read changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No config printer is touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "is not shown in the view under that context's path" | agrees | The editor views are not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list" | agrees | No list entry handling is touched; a peer keeps one name, which is the value the rows now carry under `peer` |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "The proposed alarm defaults apply together" | agrees | The fleet interface is not touched; the web change is the BGP summary page of `ze` |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "following rule for Resource high at reconnect" | agrees | Alarms are not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "show its toast to an authorized viewer of the affected device" | agrees | Toasts are not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "For Force complete on a staged rollout" | agrees | Rollouts are not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "The post-release device page offers the same authorized alarm rows" | agrees | The device page is not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-12-07 | "Do not build the fleet interface in ze by default" | agrees | No build tag or link set changes; the fleet package is not edited |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "store the hash of the yang we pre-compiled" | agrees | No YANG changes, so no precompiled schema changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated YANG file is touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "follow shell key conventions" | agrees | No key handling is touched; the CLI change is the key two completion readers and the dashboard read from a row |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "uses the active saved filter records in an existing backup" | agrees | Restore is not touched |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "stage the selected configuration with its filter inputs" | agrees | Restore is not touched |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside the database" | agrees | The marker is not touched |
| `docs/contributing/running-commands.md` | Design decisions | decision of 2026-12-07 | "keeps its temp dirs in one directory on the drive that holds the per-user cache" | agrees | No command le starts is changed |
| `docs/contributing/running-commands.md` | Design decisions | decision of 2026-12-07 | "never remove a build cache entry, whatever the budget" | agrees | No cache cleaner is touched |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "checks only the kernel capabilities it actually requires" | agrees | No interop suite is touched; the page is derived from the website demo validators, where only a row key read changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison" | agrees | That comparison is not touched |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4" | agrees | That helper is not touched |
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
4. A reader inside the tree asks one of these commands through the dispatcher, or over SSH, and reads each row by key: the looking glass, the web BGP summary page, the CLI dashboard and completion, the shell completion, the ExaBGP bridge and the website demo validators.

**How the name reaches the route server.** When a session changes state, the BGP server formats the state event once for each encoding a subscriber asked for (`AppendStateChange`). The route server asked for text, so it receives the line `appendStateChangeText` writes and reads it with `parseTextState`. The line gains `name <name>` directly after the state value when the peer has a configured name. The route server keeps the name in the peer state it already keeps for that session, on an up and on a down, and drops it when a later event states none, as `recordPeerName` does in the RIB plugin. `peerStatus` writes it under `peer`.

**The text state line after the change.** `peer <address> remote as <asn> state <state> [name <name>]`, then the optional fields the line has today, in today's order. A peer name matches the pattern of the `name` leaf of `bgp peer` and of a group's peer, so it is one token with no space. It can spell a keyword of the line, such as `state` or `reason`. A reader therefore reads the token after `name` as a value and never as a keyword, and every reader in the tree does.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Handler to pipe layer | a row map, read by the declared key names | Yes: the declarations and the row builders read in Current Behavior name the same constants |
| Engine to a text-encoding plugin | the text state event line | Yes: `appendStateChangeText` writes no name today, and the four readers were read |
| Engine to route server plugin | the command answer as JSON, and the Stage 1 declaration of columns and address fields | Yes: `commandDecls` and `peerStatus` |
| Daemon to looking glass, REST, gRPC, MCP, SSH and web clients | the JSON answer | Yes for the readers the census lists; an outside client is not in the tree |
| Daemon to the ExaBGP bridge | the JSON answer of `show bgp peer \| session-facts` | Yes: `showNeighborPeerDTO` |

### Changed-Wire Census

**Search evidence:** four searches over `internal`, `cmd`, `pkg`, `scripts` and `test`, in Go, templ, Python, shell, `.ci`, `.et` and `.wb` files, for the constants `fieldPeer`, `fieldName` and `tokenAddress`, for reads of the keys `name`, `peer` and `peer-address` from a decoded answer, for the command strings of the changed answers, and for the keywords and parser names of the text state line. Positive controls: `health.go` `handleShowBGPHealth` (writers), `lg/handler_api.go` `protocolID` (readers), `rs/server_text.go` `parseTextState` (text line). The four searches and what each found:

1. Writers: every use of `fieldPeer` and `fieldName` in the non-test Go files of the BGP peer command package, and `tokenAddress` in the route server.
2. Readers of the answers in Go and templ: `internal/component/web`, `internal/component/cli`, `internal/component/lg`, `internal/plugins/completion`, `internal/le/interoplab`, `internal/le/site/terminaldemo`, `internal/le/test/netlab`, `internal/chaos`, `internal/component/mcp`, `internal/component/api`, `internal/exabgp`, `internal/plugins/exabgp`, the `healthcheck`, `gr` and `rs` plugins and `cmd`, for a read of the key `name`, `peer` or `peer-address` from a decoded answer (a map index, a struct tag, a string getter). Each hit was read at its command. The hits under `internal/le/interoplab/bgp` read `peer` from `show bgp rib` route rows, `show bfd sessions` or their own records, and none reads a peer row. `internal/component/mcp` and `internal/component/api` pass answers through and read no row key.
3. Readers outside Go: Python and shell under `scripts`, `test` and `internal` for `show bgp` and `session-facts`: none. `.ci`, `.et` and `.wb` files that run one of these commands and name the key `name` or `peer`: 15 under `test/plugin`, one under `test/ui`, one under `test/web`.
4. Readers of the text state line: the line's keywords and the parser names. Plugins that ask for the text encoding (`SetEncoding`): the route server, the route reflector, the watchdog and the redistribute plugin, and the test fixture `plugin_fixture_signal_event.go`, which reads no state line. The ExaBGP bridge asks for JSON and `base64` (`docs/architecture/exabgp-bridge.md`, the decision of 2026-11-27) and has no reader of the line.

Not searched: `website/` beyond the demo validators, and programs outside the repository.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|---------------------------------------|
| peer-row keys of the BGP peer command package | writer | `summary.go`, the summary row loop | writes `fieldAddress`, `fieldName` | migrates: `name` becomes `peer` |
| peer-row keys of the BGP peer command package | writer | `summary.go` `buildPeerCapabilitiesResponse` | writes the address under `fieldPeer` | migrates: address under `address`, name under `peer` |
| peer-row keys of the BGP peer command package | writer | `summary.go` `buildPeerStatisticsResponse` | writes `fieldAddress` | migrates: gains `peer` |
| peer-row keys of the BGP peer command package | writer | `health.go` `handleShowBGPHealth` | writes the address under `fieldPeer` | migrates: address under `address`, name under `peer` |
| peer-row keys of the BGP peer command package | writer | `peer.go` `handleBgpPeerList`, `buildPeerDetailResponse` | write `fieldName` | migrates: `name` becomes `peer`; the map key stays the address |
| peer-row keys of the BGP peer command package | writer | `session_facts.go`, the live row builder and `buildConfiguredOnlyFactsRow` | write `fieldAddress`, `fieldName` | migrates: `name` becomes `peer` |
| peer-row keys of the BGP peer command package | reader | `peer.go` `registerColumns`, `registerShapes`, `registerAliases`; `health.go` `registerHealthShape` | name the keys by constant | migrates with the writers |
| peer-row keys of the BGP peer command package | reader | `internal/component/lg/handler_api.go` `protocolID`, `peerAddress`, and the peer lookup in `handler_ui.go` | read `name` and `address` | migrates: reads `peer` for the name; `address` is unchanged |
| peer-row keys of the BGP peer command package | reader | `internal/exabgp/bridge/bridge_show_neighbor.go` `showNeighborPeerDTO`, `decodeShowNeighborPeer` | reads `name` from `session-facts` rows; a missing key decodes as an empty name with no error | migrates: reads `peer`. ExaBGP compatibility lives in the bridge, so the bridge follows Ze's key and the answer it writes to the script keeps every byte |
| peer-row keys of the BGP peer command package | reader | `internal/exabgp/bridge/bridge_status.go` `statusDetailRow` | reads `local-ip`, `local-as`, `remote-as`, `router-id` and `state` from `show bgp peer` rows, keyed by address | preserved: it reads no key this spec changes |
| peer-row keys of the BGP peer command package | reader | `internal/component/web/page_bgp_summary.go` `fetchBGPSummaryPeers` | keys the live state of each `show bgp` row by `name` | migrates: reads `peer` |
| peer-row keys of the BGP peer command package | reader | `internal/component/cli/model_dashboard_render.go`, the peer detail rows | prints `name` of a `show bgp peer \| extensive` row | migrates: reads `peer` |
| peer-row keys of the BGP peer command package | reader | `internal/component/cli/model_dashboard.go` `parseDashboardSnapshot` | reads `address` and counters of `show bgp` rows | preserved: it reads no key this spec changes |
| peer-row keys of the BGP peer command package | reader | `internal/component/cli/client/main.go` `fetchPeerSelectorsFromDispatch`, `fetchPeerSelectors` | read `name` of `show bgp peer` rows | migrates: reads `peer` |
| peer-row keys of the BGP peer command package | reader | `internal/plugins/completion/peers.go` `peerEntry` | reads `name` of `show bgp peer` rows | migrates: reads `peer` |
| peer-row keys of the BGP peer command package | reader | `internal/le/site/terminaldemo/scenarios_routing.go` `policyTransitConnections`, `validate_showcase.go` `requireShowcasePeers` | read `name` of `show bgp peer` rows | migrates: reads `peer` |
| peer-row keys of the BGP peer command package | reader | unit tests of the package: `peer_shape_test.go`, `summary_test.go`, `peer_test.go`, `peer_inspection_auth_test.go`, `save_test.go` | assert on `name`, `peer` or the constants | migrates: each assertion follows the new key, none removed |
| peer-row keys of the BGP peer command package | reader | unit tests of the readers: the looking glass tests and `cmd/ze/hub/service_lg_test.go`, `internal/component/web/handler_bgp_test.go`, `internal/component/cli/client/main_test.go`, `internal/plugins/completion/peers_test.go`, `internal/le/site/terminaldemo/scenarios_showcase_test.go`, the bridge's show-neighbor tests | build peer rows with `name` as their input | migrates: each input row is written in the shape the producer now writes, so no test stays green on a row the daemon no longer answers |
| peer-row keys of the BGP peer command package | reader | fixtures under `internal/test/fixture` (`ui_fixture_show_bgp_peer_rows.go`, `ui_fixture_show_bgp_declared_shapes.go`, `plugin_fixture_03_bgp.go`, and the 26 `plugin_fixture_*`, `plugin_claim_permission.go`, `pending_refusal_daemon_fixture.go`, `plugin_narrow_grant_corpus.go` and `rfc8212_policy.go` files search 3 names) and the `.ci` files that run them | some assert on the keys of a peer row or an action answer; others name `name` or `peer` in another answer | migrates where the key belongs to a peer row or an action answer of this spec; each such assertion follows the new key, none removed |
| peer-row keys of the BGP peer command package | reader | a script or API client outside the repository that reads `\| json` | none in the tree | no migration: Ze is unreleased and the documentation pages state the keys |
| `show bgp rs peers` row keys | writer | `rs/server_handlers.go` `(*routeServer).peerStatus` | writes `tokenAddress` | migrates: gains `peer` |
| `show bgp rs peers` row keys | reader | `rs/server.go` `commandDecls` | declares `address`, `remote`, `up` | migrates: gains `peer` |
| `show bgp rs peers` row keys | reader | fixtures `ui_fixture_show_bgp_plugin_shapes.go`, `plugin_fixture_04_route_server.go`, `incoming_open_learned.go`, `mup_locator_origin_fixture.go` | read the rows | preserved: `address` keeps its key; a fixture that lists every key gains `peer` |
| action-answer keys of the BGP peer command package | writer | `admin.go` `handlePeerDisable`, `handlePeerEnable`; `notify.go`; `create.go`; the teardown handler, `handleBgpPeerDelete` and `peerFlowControl` in `peer.go` | write the address under `fieldPeer` | migrates: address under `address`, name under `peer` |
| action-answer keys of the BGP peer command package | writer | `peer.go` `handleBgpPeerFlush`, `flushUnmatchedSelector` | write an address, `*` or the selector text under `fieldPeer`, and a list of addresses under `fieldPeers` | migrates: AC-13 |
| action-answer keys of the BGP peer command package | writer | `reset.go` `resetPeerResult.row` | writes the address under `fieldPeer` and the name under `fieldName` | migrates: AC-14 |
| action-answer keys of the BGP peer command package | writer | `peer.go` `handlePeerHistory` | writes the address under `fieldPeer` beside `transitions` and `count` | migrates: AC-15 |
| action-answer keys of the BGP peer command package | reader | `register_reset.go` and `peer.go` `registerColumns` (the reset and `create bgp peer` column orders) | name `fieldPeer` first, and the reset order names `fieldName` second | migrates with the writers |
| action-answer keys of the BGP peer command package | reader | unit tests of the package: `peer_ops_test.go` (teardown, flush of several peers asserting `*`, flush by selector), `peer_test.go`, `dispatch_test.go`, `summary_test.go`, `create_test.go` | assert the address, `*` or a selector under `peer` | migrates: each assertion follows the new answer, none removed |
| action-answer keys of the BGP peer command package | reader | the ExaBGP bridge, which flushes `<a>,<b>` after a route aimed at two neighbors | reads the status of the flush answer and no key of it (search 2 found no read of `peer` or `peers` from a flush answer in `internal/exabgp`) | preserved |
| action-answer keys of the BGP peer command package | reader | a script or API client outside the repository | none in the tree | no migration: Ze is unreleased |
| text state event line | writer | `internal/component/bgp/format/text_human.go` `appendStateChangeText`, reached through `AppendStateChange` from `internal/component/bgp/server` | writes no name | migrates: writes `name <name>` after the state value for a named peer |
| text state event line | reader | `internal/component/bgp/plugins/rs/server_text.go` `parseTextState` | skips an unknown token one token at a time | migrates: reads the name into the event and keeps it in the peer state |
| text state event line | reader | `internal/component/bgp/plugins/rr/native_events.go` `textState` | refuses the event on an unknown field | migrates: reads past `name` and its value |
| text state event line | reader | `internal/component/bgp/plugins/watchdog/watchdog.go` `parseStateEvent` | skips an unknown token one token at a time | migrates: reads past `name` and its value, so a peer named `state` or `reason` is not misread |
| text state event line | reader | `internal/plugins/redistribute/register.go` `parseStateEvent` | skips an unknown token one token at a time | migrates: reads past `name` and its value |
| text state event line | reader | unit tests that assert the whole line: `internal/component/bgp/format/text_test.go` (`TestFormatStateChange` and its neighbours) and the state tests under `internal/component/bgp/server` | compare the line for a `PeerInfo` | preserved where the peer has no name; a test whose peer is named follows the new line, no assertion removed |
| text state event line | reader | the ExaBGP bridge | none: it takes JSON session events | preserved |
| text state event line | reader | a third-party plugin that asks for the text encoding | none in the tree | no migration: Ze is unreleased, and `docs/architecture/api/text-format.md` states the field and the rule that its value is never a keyword |

### Integration Points
- `command.RegisterColumns`, `command.RegisterAddressFields`, `command.RegisterTableColumnLabels` - each declaration that names a retired key follows the writer.
- The route server's `commandDecls` - the column list of `show bgp rs peers`.
- `format.AppendStateChange` - the one formatter of the state event for every text subscriber.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | The route server does not receive the configured peer name today, and the text state line is where it can | read at the producer: the route server asks for text (`SetEncoding`), `appendStateChangeText` writes no name, `parseTextState` fills an `Event` with no name field, and `peerMap` writes `name` on the JSON path only | AC-17 adds the field; AC-5 proves the row | validated by reading |
| A-2 | A peer with no configured name exists (a dynamic peer) | five builders write `fieldName` only when the name is not empty: the two `show bgp peer` builders and the two `session-facts` builders, and the summary writes it always | AC-8 fixes the answer for that peer | validated by reading |
| A-3 | A peer name is one token of the text line | the `name` leaf of `bgp peer` and of a group's peer in `ze-bgp-conf.yang` is a string restricted to letters, digits, underscore, hyphen and dot | AC-17 covers a name that spells a keyword | validated by reading |
| A-4 | The handlers that hold only an address can name the peer | `ResolveSinglePeer` returns an address, and the reactor's peer list (`Reactor().Peers()`) holds the name of the peer at an address | AC-10; a delete reads the name before it removes the peer | unvalidated: the lookup is written at implementation |
| R-1 | A reader of a retired key is missed and silently reads nothing | a looking-glass page shows no peer name; a completion offers no name; a fixture reads an empty string | the census names each reader with its test; `TestNoPeerAnswerWritesAnAddressUnderPeer` covers every writer | open |
| R-2 | The flush answer loses the selector the operator typed | a test that asserts `peer` holds `*` goes red | AC-13 moves it to `selector`; the flushed peers stay listed under `peers` | open |
| R-4 | A reader of the text state line reads a peer name as a keyword | a peer named `state` or `reason` leaves a plugin with the wrong state, or the route reflector refuses the event and never sees the peer come up | every reader in the tree reads the token after `name` as a value (AC-17), and the page states the rule for a third-party reader | open |
| R-5 | The formatter and a reader of the line land in different commits | the route reflector refuses every state event of a named peer | the formatter and the four readers change in one commit (Implementation Steps, phase 3) | open |
| R-6 | A test fake feeds a reader a row the daemon no longer writes and stays green | a looking-glass or bridge unit test passes with `name` in its input while the page shows no name | each reader's unit test input moves to the producer's shape, and the functional scenarios of the Wiring Test read the real daemon | open |
| R-3 | A sibling spec edits the same declarations | `spec-show-bgp-operators-over-identity-keyed-rows` and `spec-show-bgp-rib-best-row-top-level-fields` touch address-field declarations | this spec changes peer rows and the BGP peer package's action answers only; route rows and the RIB's action answers are the RIB spec's (D-3, D-4), and identity keys are the operators spec's | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `show bgp health \| display address peer \| json` through `ze cli -c` | → | `handleShowBGPHealth` | `test/ui/show-bgp-peer-address-name.ci` |
| `show bgp rs peers \| json` through `ze cli -c` | → | `(*routeServer).peerStatus` | `test/ui/show-bgp-peer-address-name.ci` |
| the looking-glass peers page | → | the looking glass's reader of `show bgp` rows | `TestPeersPageReadsPeerName` |
| a session of a named peer comes up on a daemon that runs the route server | → | `appendStateChangeText`, then `parseTextState` | `test/ui/show-bgp-peer-address-name.ci` (the `show bgp rs peers` row holds the name only if the line carried it) |
| an ExaBGP script sends `show neighbor` through `ze exabgp plugin` | → | the bridge's reader of `session-facts` rows | `test/plugin/exabgp-bridge-show-neighbor.ci` |
| peer-selector completion in `ze cli` | → | the completion readers of `show bgp peer` rows | `test/ui/cli-completion-peer-edit-targets.ci` |
| `request peer edge1 flush` and `request peer * flush` through `ze cli -c` | → | `handleBgpPeerFlush` | `test/ui/show-bgp-peer-address-name.ci` |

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
| AC-10 | an action command of the package that acts on one peer `edge1` at `192.0.2.1`: teardown, pause, resume, enable, disable, notify, delete, create, and a flush that drains one peer | the answer holds `address` `192.0.2.1` and `peer` `edge1`; a delete answers the name the peer had; a peer with no name answers `peer` as the empty string; the `create bgp peer` record is ordered `address`, `peer`, `remote-as`, `message` | the other keys of each answer (`admin-state`, `action`, `code`, `subcode`, `data`, `shutdown-message`, `remote-as`, `message`) stay: none names the peer |
| AC-11 | the looking-glass peers page, peer detail page and `GET /api/looking-glass/protocols/bgp` | each peer is shown and listed with its configured name and its address, read from `peer` and `address` | the birdwatcher and RFC 8522 keys the looking glass writes stay as they are: that contract is normative |
| AC-12 | every row builder and action answer of the BGP peer command package and the route server's `peerStatus`, run over a peer named `edge1` at `192.0.2.1` | every value under `address` is `192.0.2.1` and every value under `peer` is `edge1`; no answer holds an address, `*` or a selector under `peer` | a key `name` survives where it names another thing than the peer (a capability name, a signal name) |
| AC-13 | a flush that drains several peers: `request peer * flush` from a caller restricted to `edge1` and `edge2`, and `request peer 192.0.2.1,192.0.2.2 flush` | the answer holds `action` `flush`, `selector` holding what the caller typed (`*`, or `192.0.2.1,192.0.2.2`), and `peers` holding one row for each drained peer with `address` and `peer`; it holds no key `peer` at its top level | a flush of every peer by an unrestricted caller answers `action` and `selector` `*` with no `peers` list, as it lists none today: the pool is drained whole and no per-peer result exists. A flush of an address no live peer has (`flushUnmatchedSelector`) answers `action` `flush`, `address` holding the typed address (in the form `netip.Addr.String` prints it, as today's `peer` does), and `peer` as the empty string: no live peer holds a name for it |
| AC-14 | a row of `request bgp reset` (all, external, peer-group hard, soft in, soft out, soft both) for `edge1` at `192.0.2.1` in group `transit` | the row holds `address` `192.0.2.1`, `peer` `edge1` and `group` `transit`, and no key `name`; the declared column order is `address`, `peer`, `group`, `action`, `result`, `reason` | `group`, `peer-owner`, `destination-session`, `action`, `result` and `reason` stay: the group is another fact than the peer name, the two identifiers name the session, and the last three say what was done |
| AC-15 | `show bgp peer history \| limit peer edge1 \| json` | the answer holds `address` `192.0.2.1` and `peer` `edge1` beside `transitions` and `count` | the transition rows keep `timestamp`, `from`, `to` and `reason`, and the command still declares no address field: the address sits beside the rows, not in them |
| AC-16 | an ExaBGP script sends `show neighbor` through the bridge, on a daemon with a peer `edge1` | the bridge reads the configured name `edge1` from `peer` in the `session-facts` row, and the answer it writes to the script is byte for byte the answer it writes today | every other key the bridge reads from the row stays, `address` included: this spec changes none of them |
| AC-17 | a peer `edge1` at `192.0.2.1`, AS 65001, comes up and goes down, delivered to a plugin that asked for the text encoding | the up line starts `peer 192.0.2.1 remote as 65001 state up name edge1` and the down line `peer 192.0.2.1 remote as 65001 state down name edge1`, each followed by the fields the line has today; for a peer named `reason` that goes down with reason `hold-timer-expired`, the route server, the route reflector, the watchdog and the redistribute plugin each read state `down` and reason `hold-timer-expired` | a peer with no configured name gets today's line with no `name` field. Every other field and its order stay. The JSON and structured forms stay as they are: they already state the name |
| AC-18 | the web BGP summary page, the CLI dashboard peer detail, peer-selector completion in `ze cli`, shell completion of peers, and the two website demo validators, on a daemon with a peer `edge1` | each shows, offers or matches the name `edge1`, read from `peer` | the keys each reads beside the name (`state`, `uptime`, counters, `remote-as`, `peer-state`, `connections-established`) stay: this spec changes none of them |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestPeerRowsCarryAddressAndPeer` (BGP peer command package) | AC-1, AC-2, AC-3, AC-4, AC-6: red today on `\| capabilities` and health, whose address sits under `peer` | |
| `TestPeerRowWithoutNameCarriesEmptyPeer` | AC-8 | |
| `TestNoPeerAnswerWritesAnAddressUnderPeer` | AC-10, AC-12: red today on every writer of `fieldPeer` | |
| `TestPeerRowDeclarationsNameAddressAndPeer` | AC-7, AC-9: every peer-row command declares `address` as its address field and never `peer`; the `Peer` label sits on `peer` | |
| `TestRouteServerPeerStatusCarriesPeerName` (route server package) | AC-5: a text state line with `name edge1` gives a `peerStatus` row holding `peer` `edge1`; red today, the row has no `peer` | |
| `TestPeersPageReadsPeerName` (looking glass package) | AC-11 | |
| `TestFlushOfSeveralPeersAnswersSelectorAndRows` (BGP peer command package) | AC-13: red today, `peer` holds `*` or the selector | |
| `TestResetRowCarriesAddressAndPeer` (BGP peer command package) | AC-14: red today, the row holds the address under `peer` and the name under `name` | |
| `TestPeerHistoryAnswersAddressAndPeer` (BGP peer command package) | AC-15 | |
| `TestParseShowNeighborPeersReadsPeerName` (ExaBGP bridge package) | AC-16: a `session-facts` row holding `peer` `edge1` decodes to the name `edge1`; red today, the decoder reads `name` | |
| `TestTextStateLineCarriesPeerName` (BGP format package) | AC-17: the up and down lines of a named peer, and the unchanged line of an unnamed one | |
| `TestParseTextStateReadsNameAsValue` (route server package) | AC-17: a peer named `reason` and one named `state` | |
| `TestTextStateReadsPastPeerName` (route reflector package) | AC-17: red once the formatter writes the field, the reader refuses it as unknown state metadata | |
| `TestParseStateEventReadsPastPeerName` (watchdog package, and the same name in the redistribute package) | AC-17: a peer named `state` and one named `reason` | |
| `TestBGPSummaryReadsPeerName` (web package) | AC-18 | |
| `TestDashboardDetailShowsPeerName` (CLI package) | AC-18 | |
| `TestFetchPeerSelectorsOffersPeerName` (CLI client package) | AC-18 | |
| `TestPeerCompletionsReadPeerName` (completion package) | AC-18 | |
| `TestShowcasePeersReadPeerName` (website demo package) | AC-18 | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `show-bgp-peer-address-name` | `test/ui/show-bgp-peer-address-name.ci` | an operator types `\| display address peer` and `\| resolve` after each of the five answers and reads the same two keys in each | | <!-- doc-links: ignore (file this spec plans and has not created yet) -->
| `show-bgp-peer-rows`, `show-bgp-declared-shapes`, `bgp-health-show`, `bgp-peer-fqdn-display`, `rs-extended-open-families` | `test/ui/`, `test/plugin/` | existing scenarios, converted to the new keys with no assertion removed | |
| `exabgp-bridge-show-neighbor` | `test/plugin/exabgp-bridge-show-neighbor.ci` | an ExaBGP script inspects its neighbors through the bridge and gets the answer it got before (AC-16) | |
| `cli-completion-peer-edit-targets`, `cli-completion-peer-set-all` | `test/ui/` | an operator completes a peer selector and is offered the peer names (AC-18) | |
| the 17 scenarios search 3 of the census found | `test/plugin/`, `test/ui/`, `test/web/` | each scenario that names `name` or `peer` on a changed answer follows the new key, with no assertion removed | |

## Subsystems changed
- `internal/component/bgp/plugins/cmd/peer` - every peer row and action answer writes `address` and `peer` with one meaning each; the column orders, address-field lists and table labels follow; `name` leaves the peer rows
- `internal/component/bgp/plugins/rs` - the text state event reader keeps the configured name; the `show bgp rs peers` row gains `peer`, and the Stage 1 column list follows
- `internal/component/bgp/format` - the text state event line states the configured peer name, as the JSON and structured forms of the same event already do
- `internal/component/bgp/plugins/rr` - the reader of the text state event line reads past the new name field, where it refuses an unknown one today
- `internal/component/bgp/plugins/watchdog` - the reader of the text state event line reads past the new name field
- `internal/plugins/redistribute` - the reader of the text state event line reads past the new name field
- `internal/component/lg` - the reader of `show bgp` rows reads the configured name from `peer`
- `internal/exabgp/bridge` - the reader of `show bgp peer | session-facts` rows reads the configured name from `peer`; the ExaBGP answer it writes does not change
- `internal/component/web` - the BGP summary page reads the configured name of a `show bgp` row from `peer`
- `internal/component/cli` - the dashboard peer detail and the two peer-selector completion readers of `show bgp peer` read the configured name from `peer`
- `internal/plugins/completion` - the shell completion reader of `show bgp peer` reads the configured name from `peer`
- `internal/le/site/terminaldemo` - the two showcase validators that read `show bgp peer` rows read the configured name from `peer`

### Integration Checklist
- [ ] YANG: N-A, no leaf or command changes. CLI grammar: N-A, no token changes. Pipe completeness: Yes, the address-field and column declarations of every changed answer. Doctor check: N-A, no new problem class. Plugin declarations: Yes, the route server's two declarations of `show bgp rs peers` (`./le plugin declarations check`). Event format: Yes, the text state line gains `name`, with its page and its four readers; the JSON and structured forms and `pkg/plugin/rpc` are not changed. Interop: N-A, no BGP message on the wire changes; the bridge's answer to an ExaBGP script is proved unchanged by `test/plugin/exabgp-bridge-show-neighbor.ci`

### Documentation Update Checklist
- [ ] `docs/architecture/api/commands.md` (the answers of `show bgp`, `show bgp health`, the `capabilities` and `statistics` views), `docs/guide/command-reference.md`, `docs/guide/bgp-peering.md`, `docs/guide/cli.md`, `docs/features/cli-commands.md` and `docs/features/api-commands.md`: each example and key table that shows a peer row follows the new keys, in the phase that changes the writer. The same phase checks the peer-row and action-answer examples of `docs/guide/api.md`, `docs/guide/rpki.md`, `docs/guide/bfd.md`, `docs/guide/mcp/overview.md`, `docs/plugin-development/commands.md`, `docs/plugin-development/protocol.md`, `docs/architecture/api/json-format.md`, `docs/architecture/api/ipc_protocol.md` and `docs/architecture/diagnostics/production-diagnostics.md`, which a search for a `name` or `peer` value beside one of these commands found.
- [ ] `docs/architecture/api/text-format.md`, "Message Headers" and "BNF Grammar": the state layout and the `<state-event>` rule gain `name <name>` and the rule that its value is never read as a keyword, in the phase that changes the formatter. The same edit brings the layout to the fields `appendStateChangeText` writes, since the page lists only `reason`, `initial-replay` and `session-generation` today. The state line examples of `docs/architecture/api/architecture.md`, `docs/architecture/api/ipc_protocol.md` and `docs/architecture/api/json-format.md` are checked in the same phase
- [ ] `docs/architecture/exabgp-bridge.md`: the passage on neighbor inspection names the key the bridge reads the configured name from, where it names one `./le spec citation anchors spec plan/release/fixes/spec-show-bgp-one-name-for-the-peer-address.md` lists the anchored claims

## Design presentation

### What changes
- Every peer row of the BGP command tree carries the peer's IP address under `address` and the configured peer name under `peer`.
- The key `name` leaves the peer rows, because `peer` now holds that fact.
- The answers of the action commands of the same package follow the same two meanings. A flush of several peers answers what the caller typed under `selector` and one row for each drained peer under `peers`.
- The text state event line states the configured peer name, as the JSON and structured forms of the event already do. This is how the route server learns the name. The four plugins that read the line follow.
- Every reader in the tree follows in the same work: the looking glass, the web BGP summary page, the CLI dashboard and completion, the shell completion, the ExaBGP bridge's neighbor inspection, the website demo validators, the fixtures and the documentation. No alias is kept for a retired key.

### Before and after
- **Before:** `show bgp | json` answers a row holding `address` `192.0.2.1` and `name` `edge1`. `show bgp health | json` answers a row holding `peer` `192.0.2.1` and no name. `show bgp | capabilities | json` answers `peer` `192.0.2.1`. `show bgp | statistics | json` answers `address` `192.0.2.1` and no name. No single `display` chain reads the address in all four.
- **After:** all four, and `show bgp rs peers`, answer a row holding `address` `192.0.2.1` and `peer` `edge1`. One chain, `| display address peer`, reads all five. `| resolve` adds `address-name` in all five.
- **Table:** `show bgp | table` prints `Neighbor` and `Peer` as its first two headers before and after.
- **Flush of several peers, before:** `request peer * flush`, from a caller restricted to two peers, answers `"action": "flush", "peer": "*", "peers": ["192.0.2.1", "192.0.2.2"]`.
- **Flush of several peers, after:** it answers `"action": "flush", "selector": "*", "peers": [{"address": "192.0.2.1", "peer": "edge1"}, {"address": "192.0.2.2", "peer": "edge2"}]`.
- **Reset row, before:** `"peer": "192.0.2.1", "name": "edge1", "group": "transit"`. **After:** `"address": "192.0.2.1", "peer": "edge1", "group": "transit"`.
- **Text state line, before:** `peer 192.0.2.1 remote as 65001 state up` and the fields that follow. **After:** `peer 192.0.2.1 remote as 65001 state up name edge1` and the same fields. A peer with no name gets the line it gets today.
- **ExaBGP script:** `show neighbor` through the bridge answers the same bytes before and after.

### Alternatives set aside
- **Keep `name` for the configured name and add no `peer` key.** One name for each fact as well, with a smaller diff. Set aside because the decision of 2026-11-24 names `peer` as the key of the configured name.
- **Add `peer` beside `name`.** Two keys for one fact on the same row, which is the defect this spec removes.
- **Change the five show rows and leave the action answers.** Smaller. Set aside because the action answers write the same constant, so `peer` would hold a name in one answer of the package and an address in the next.
- **Keep an alias for the retired keys.** `ai/rules/cli.md` forbids it before the first release.
- **The route server reads the name from the `bgp` config tree it already receives.** No event changes. Set aside because the plugin would pair names with addresses a second time, group inheritance included, beside the reactor that owns the pairing, and a text plugin outside the repository would still have no name.
- **The route server asks `show bgp peer` through the dispatcher when it answers.** No event changes. Set aside because the route server's answer would depend on another plugin being loaded and on its row keys, and each `show bgp rs peers` would cost a second command.
- **Keep `*` or the selector under `peer` in a flush of several peers.** Smaller. Set aside because `peer` would then hold a name in one flush answer and a wildcard or an address list in the next. The documentation calls what the caller typed the selector, so the key is `selector`.

### Documents departed from
none

### Choices for Thomas
None.

Decided and removed from this list on 2026-12-08:
- **The RIB's action answers.** Decided as D-4 (Task), by the reading D-2 uses: `request bgp rib inject`, `withdraw`, `refresh-selected` and `refeed-local` answer the IP under `address` and the configured name under `peer`, so `request bgp rib withdraw 192.0.2.1 ipv4/unicast 10.0.0.0/24` answers `"address": "192.0.2.1", "peer": "edge1"`. The scope line that kept them out was an unapproved acceptance criterion of `spec-show-bgp-rib-best-row-top-level-fields`, not a ruling; that spec is amended (its D-6, AC-21, census, R-5) and converts them.
- **The key `name` on peer rows.** Decided as D-1 (Task): `name` gives way to `peer` on every peer row, by `ai/rules/cli.md` (no duplicate spelling), "Synonym rotation" in `docs/contributing/writing-style.md`, and "One vocabulary per subject" with the 2026-12-07 one-tree row.
- **The action answers of the BGP peer command package.** Decided as D-2 (Task): they follow, because they write the same constant and the ruling's record gives each fact one key with one meaning; "One vocabulary per subject" names the rename by its words.
- **Route rows.** Decided by `spec-show-bgp-rib-best-row-top-level-fields`, its D-5 (this spec's D-3): `address` holds the peer's IP address and `peer` the configured name on route rows and best rows, converted by that spec.
- **Where the decision of 2026-11-24 is recorded.** Not a design choice: it is a row of `docs/architecture/api/commands.md` (`9dd069326e`), cited under Owner decisions and in `## Design documents`.

## Implementation Steps

1. **Phase: Wiring** -- write the unit tests of the test plan against the current rows and see each one red for the reason its row states. Write `show-bgp-peer-address-name.ci` outside `test/` first (`/ze-test`).
2. **Phase: Peer rows and their readers** -- give `fieldPeer` and `fieldAddress` their one meaning in the BGP peer command package: the show rows, then the declarations and the table label, then the action answers, the flush shapes, the reset row and the history answer. In the same commit move every reader the census lists to `peer`: the looking glass, the web summary page, the CLI dashboard and completion, the shell completion, the ExaBGP bridge and the website demo validators, each with its unit test input in the producer's shape. Convert the fixtures and `.ci` files that read these answers, with no assertion removed. Update the documentation pages that show the rows in this phase. The writers and the readers land together, because a reader left behind reads an empty name with no error.
3. **Phase: Text state line and route server** -- add `name <name>` to the text state line and, in the same commit, make the route server keep it and the route reflector, the watchdog and the redistribute plugin read past it (R-5). Write the name in `peerStatus` and add `peer` to both declarations of `show bgp rs peers`. Correct `docs/architecture/api/text-format.md` in this phase.
4. **Phase: Prove** -- the scoped package tests under the feature tags, the named `.ci` scenarios, `./le plugin declarations check`, `./le doc check all` and the changed-code lint of each changed package, run by the main thread.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path internal/component/bgp/plugins/cmd/peer/`, the same for each other directory under Subsystems changed, `./le test functional ui`, `./le test functional plugin`, `./le test functional web`, `./le test functional exabgp`, and `./le go lint run scope` for each changed package
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
