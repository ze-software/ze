# Spec: show-rib-7-ospf

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P2 |
| Subsystem | ospf |
| Release reason | Rationalising the CLI command tree (one command per subject, old spellings deleted, such as the unified `show rib`) is release work filed under `plan/release/`: the commands that ship in the first release are the ones Ze then supports, so the tree is settled before it ships (`ai/META-DECISIONS-SITUATIONAL.md`, "Release scope and spec planning"; Thomas 2026-12-14, transcribed: "This work is a rationalisation before release so that we can make sure it is all support the cli once released") |
| RFC gaps | - |
| Depends | `spec-show-rib-3-sysrib` (which itself runs after `spec-show-rib-1-command-providers` and `spec-show-rib-2-plugin-declaration`): the provider registry, its Stage 1 twin, the forwarding, and the `show rib` shared keys and envelope this child plugs into |
| Phase | 4 of 4 (closure ready) |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Split from | `spec-show-rib-every-protocol` |
| Updated | 2026-12-18 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is child 7 of the `show-rib` spec set, whose umbrella is `plan/release/features/spec-show-rib-0-umbrella.md`; it carries the OSPF part of `spec-show-rib-every-protocol`, whose design Thomas approved on 2026-12-13. It delivers the `ospf` protocol provider on `show rib`: `show rib ospf` (the same answer as `show rib | limit protocol ospf`) answers the routes every OSPFv2 and OSPFv3 instance computed, in the unified `{"routes": [...]}` envelope of umbrella D-3 with canonical families (`ipv4/unicast` and `ipv6/unicast`, and `ipv4/multicast` and `ipv6/multicast` for the RFC 5838 multicast address families of OSPFv3) and OSPF's own fields under `attributes`, and `show rib ospf | fast-reroute` answers each primary next-hop with its LFA or TI-LFA backup. It deletes `show ospf route`, `show ospf route fast-reroute` and `show ospf ipv6 route`, and converts, in the same work, every user of those spellings and of the old row shape that the repository carries: the code senders (the interoplab and netlab OSPF checks, the terminal demo, the `fib-kernel` backup hint, the routing fixture), and the tests, demos, test data and pages (`ai/META-DECISIONS.md`, "Ze is pre-release"). Two rulings since the approval bind it (umbrella, Ruling 2 and Ruling 3): there is no backward compatibility, so each deleted spelling gets Ze's ordinary refusal for a word `show ospf` or `show ospf ipv6` does not take, and nothing recognises or names it (umbrella D-5); and Ze has no users, so no authorization-profile migration is owed.

| Command today | Served by | What it answers | After this child |
|---------------|-----------|-----------------|------------------|
| `show ospf route` | `ospf` plugin | OSPFv2 computed routes, `{"routes": [...]}`, each row `area`, `prefix`, `metric`, `type`, `origin`, `next-hops[]` (`next-hop`, `interface`) | `show rib ospf \| limit family ipv4/unicast` |
| `show ospf route fast-reroute` | `ospf` plugin | The same rows, each next-hop with `protected`, `backup`, `backup-class`, `repair-labels`; unprotected primaries shown as unprotected | `show rib ospf \| fast-reroute` |
| `show ospf ipv6 route` | `ospf` plugin | OSPFv3 computed routes of every address family (RFC 5838), each row adding `address-family` and `instance-id`; `\| limit address-family` narrows | `show rib ospf \| limit family <canonical family>` |

## Required Reading

### Architecture Docs
- [ ] `plan/release/features/spec-show-rib-0-umbrella.md` - decisions D-1 to D-8 and invariants I-1 to I-6 bind this child.
  -> Decision: D-2, a provider is registered by the plugin that owns the protocol, keyed by `(command, protocol)` with the protocol's `redistevents` name, declaring extra keys, extra views, supported canonical families and one hidden RPC.
  -> Decision: D-3, every row answer is the `routes` envelope with flat one-row-per-path rows, core fields at top level, protocol fields under `attributes`.
  -> Decision: D-4, `| limit family` takes canonical registered families only, narrowed to the provider's supported families.
  -> Decision: D-5, a deleted spelling is an ordinary word that gets the ordinary refusal and names no replacement.
  -> Constraint: I-1 and I-2, `sysrib` and `command` never name OSPF; a build without `ze_ospf` has no `ospf` provider.
- [ ] `ai/doors/system.md`.
  -> Constraint: the `ospf` plugin can run in another process, so the provider is reached through the dispatcher only ("A plugin can run in another process").
  -> Constraint: a feature registers from its own `init()` and is discovered ("The core knows nothing, and everything registers").
- [ ] `internal/plugins/ospf/README.md`, `docs/architecture/ospf/README.md`.
  -> Constraint: OSPF's commands are declared once by the plugin (`commandDecls`) and read both at `init()` and at Stage 1.
- [ ] `docs/architecture/api/commands.md` - "Design decisions".
  -> Decision: a word a command does not take gets the ordinary leftover refusal, and no message names a former spelling (2026-12-09, 2026-12-13).
- [ ] `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` - "Design decisions".
  -> Constraint: OSPF reports the backups SPF computed; it never claims a backup is installed or armed (fast-reroute metrics split by layer, 2026-12-04).
- [ ] `standards/rfc/full/rfc6549.txt` Section 3.2, `standards/rfc/short/rfc6549.md` rows `RFC6549-3.2-1`, `RFC6549-3.2-2`.
  -> Constraint: Instance ID 1 names the separate IPv4 multicast RPF table and Instance ID 2 a separate management table; Ze's install path puts both into `ipv4/unicast` (a recorded gap), and an OSPFv2 row reports the family the route is installed into.

**Key insights:**
- The three route commands already answer a named `routes` envelope, so the change is the row shape (flat per path, canonical family, core fields, `attributes`) and the path, not a new data source.
- OSPFv3 carries IPv4 address families (RFC 5838), so `family` alone does not tell an OSPFv2 row from an OSPFv3 one: the row says which in `attributes`.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/ospf/cmd_show.go` - names `show ospf route`, `show ospf route fast-reroute` and `show ospf ipv6 route` among the `show ospf*` commands; `init()` registers `RegisterChildBoundary` on `show ospf`, `show ospf ipv6`, `show ospf database`, `show ospf ipv6 database` and `show ospf route`, and one builtin proxy RPC per command (`ze-ospf:show-route`, `ze-ospf:show-route-fast-reroute`, `ze-ospf:show-ospfv3-route`) whose `ospfViewForwarder` calls `Dispatcher.ForwardToPlugin`; `forwardToOSPF` refuses positional words through `refuseOSPFArgs`.
- [ ] `internal/plugins/ospf/register.go` - `commandDecls`: `show ospf route` and `show ospf route fast-reroute` are tables with columns `prefix`, `type`, `metric`, `area`, `origin`, `next-hops` (fast-reroute adds the `backup` address field); `show ospf ipv6 route` adds `address-family` and `instance-id` and takes `address-family` as its default selector. `show ospf` and `show ospf ipv6` declare no default selector.
- [ ] `internal/plugins/ospf/cmd_pipes.go` - `ospfRoutesEnvelope` wraps all three answers in `{"routes": [...]}`; `executeOSPFCommand` answers `show ospf route` from `routeSnapshot` and `show ospf route fast-reroute` from `fastRerouteSnapshot`; the only route pipe key is `| limit address-family` on `show ospf ipv6 route` (`addressFamilyLimitDecl`).
- [ ] `internal/plugins/ospf/instance_snapshots.go` - `routeSnapshot` and `fastRerouteSnapshot` read the SPF result's `Snapshot` and `FastRerouteSnapshot`.
- [ ] `internal/plugins/ospf/spf/route.go` - `RouteEntry` (`AreaID`, `Prefix`, `Metric`, `Type`, `Origin`, `NextHops`, `Labels`, `Backups`, `Tag`, `NSSA`); `Snapshot` renders `RouteSnapshotEntry` rows, `FastRerouteSnapshot` renders `FastRerouteSnapshotEntry` rows whose hops carry `protected`, `backup`, `backup-class` (`Backup.Class`), `repair-labels`; `RouteType` renders `intra-area`, `inter-area`, `external-type-1`, `external-type-2`, and neither snapshot shows `NSSA` or `Tag`. No per-route time is kept.
- [ ] `internal/plugins/ospf/spf/install.go` - `ribRouteType(t, nssa)` maps the SPF path type and the NSSA mark onto the Loc-RIB's `ribpolicy.OSPFRouteType` (an NSSA external is `OSPFNSSA1`/`OSPFNSSA2`).
- [ ] `internal/component/policy/match_route.go` - `routeTypeNames` and `RouteTypeName` spell those six types `intra-area`, `inter-area`, `external-1`, `external-2`, `nssa-1`, `nssa-2`, the `rib import` `route-type` vocabulary.
- [ ] `internal/plugins/ospf/yang/ze-ospf-cmd.yang` - the `route` container (with `fast-reroute` under it) under `show ospf`, and the `route` container under `show ospf ipv6`, whose description says each row names its address-family and instance-id.

**Behavior to preserve:**
- Every field today's three answers carry stays answerable through `show rib ospf` (core field or `attributes`), and every primary next-hop `show ospf route fast-reroute` lists, protected or not, stays listed by `show rib ospf | fast-reroute`.
- Every other `show ospf*` and `show ospf ipv6*` command keeps its path and answer.
- The routes OSPF offers to the system RIB, and their arbitration there, do not change; bare `show rib` keeps showing OSPF's Loc-RIB candidates (child 3).

**Behavior to change:**
- `show rib ospf` and `show rib | limit protocol ospf` answer OSPFv2 and OSPFv3 routes together in the D-3 envelope.
- `show rib ospf | fast-reroute` answers the backups.
- `show ospf route`, `show ospf route fast-reroute` and `show ospf ipv6 route` are deleted (D-5).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| OSPF command declarations | `internal/plugins/ospf/register.go` `commandDecls` | Declares every `show ospf*` command with its shape, columns, address fields and default selector, read at `init()` and sent at Stage 1 | Extends: the three route commands leave the list; the provider's hidden RPC joins it as a `Hidden` declaration, and the `ospf` provider declaration rides the same registration (child 2's Stage 1 member) |
| OSPF route snapshots | `internal/plugins/ospf/spf/route.go` `Snapshot`, `FastRerouteSnapshot`; `internal/plugins/ospf/instance_snapshots.go` `routeSnapshot`, `fastRerouteSnapshot` | Build today's route rows from the SPF result | Extends: the same SPF route set feeds the provider, reshaped into flat D-3 rows; no second route source |
| OSPF view proxies | `internal/plugins/ospf/cmd_show.go` `ospfViewForwarder`, `forwardToOSPF`; `internal/plugins/ospf/cmd_pipes.go` `executeOSPFCommand`, `ospfRoutesEnvelope` | Proxy and answer the three route commands | Replaces: the provider's hidden RPC answers instead; the three proxies, their switch cases, the `show ospf route` child boundary and the envelope go |
| Protocol provider registry | Child 1 (`internal/component/command`), child 2 (Stage 1, forwarding) | Holds each protocol's provider on `show rib` | Extended by registration only: OSPF registers its provider from its own plugin, keyed `ospf` (its `redistevents` name) |
| Redistribution protocol registry | `internal/core/redistevents/registry.go` `ProtocolNames`, `ProtocolIDOf` | Holds `ospf` when `ze_ospf` is linked | Does not change: the provider key is read from it, so a build without `ze_ospf` has no `ospf` (I-2) |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | AC-5: the provider is reached through the dispatcher's forwarding, in-process or forked, and answers the same JSON |
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "A compile tag is a boundary, and code MUST NOT reach across it." | agrees | The `ospf` provider is declared by the `ospf` plugin (`ze_ospf`); `sysrib` and `command` never name it (I-1, I-2) |
| `docs/architecture/api/commands.md` | Design decisions | derived | "a command path names the subject and stops" | agrees | OSPF routes become the `ospf` scope of the one `show rib` subject; family and prefix narrowing are `\| limit` keys after it |
| `docs/architecture/api/commands.md` | Design decisions | derived | "it never changes what the command does" | agrees | OSPF's `\| fast-reroute` extends OSPF's rows with their backups and its `\| limit` keys narrow them. The hand-off of `\| limit protocol ospf` to a registered provider is the row's own decision, and `ospf` is one provider registered under it |
| `docs/architecture/api/commands.md` | Design decisions | derived | "reserve storage for its restart marker before it is needed" | agrees | No storage or restart change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "a list holding a single object renders vertically as key-value rows" | agrees | No renderer change; the D-3 envelope's scalar counters above the `routes` list render under this rule |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`show bgp family` are retired into" | agrees | No `show bgp` change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Interface admin state" | agrees | No interface command |
| `docs/architecture/api/commands.md` | Design decisions | derived | "they change the machine's state directly, in place of the Unix commands" | agrees | No shell command change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Each operational subject owns one rich, logically nested data tree" | agrees | OSPF's route table becomes part of the one routing-table subject and is materialised only when `\| limit protocol ospf` selects it |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Ad-hoc single-key pipe names outside" | agrees | Every narrowing is a `\| limit` key; `\| fast-reroute` is a zero-argument view, not a single-key filter |
| `docs/architecture/api/commands.md` | Design decisions | derived | "fits the terminal horizontally" | agrees | No renderer change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Identity-keyed maps no longer exist" | agrees | OSPF rows are a flat list carrying identity fields (`prefix`, `family`, `protocol`, `next-hop`) |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Carry both fields with distinct meanings on all five commands" | agrees | No BGP peer row change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "nested attribute lookup" | agrees | OSPF's own fields sit under `attributes`, reached by `\| where attributes.area == 0.0.0.0` (AC-1) |
| `docs/architecture/api/commands.md` | Design decisions | derived | "keys declares one default selector" | agrees | `show rib`'s selector is child 3's; OSPF's hidden RPC is no operator command; `show ospf` and `show ospf ipv6` keep declaring no `\| limit` key and no default selector |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Ze runs that view" | agrees | `show rib ospf` reaches `\| fast-reroute` only through the pipe; no one-word view spelling is added under `show ospf` |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A word left over after a command's declared grammar" | agrees | AC-6: once deleted, `route` after `show ospf` or `show ospf ipv6` is a leftover word refused by the dispatcher |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The type belongs to the command's key" | agrees | `family` on `show rib` is the canonical registered family kind narrowed to OSPF's declared families (D-4); OSPF's former `address-family` key leaves with `show ospf ipv6 route` |
| `docs/architecture/api/commands.md` | Design decisions | derived | "are accepted nowhere and named by no message" | agrees | AC-3: `ipv6` is refused by the family kind and the fix names `ipv6/unicast` only |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | AC-6, AC-9: the three route spellings are deleted with no recognising code, and no help, message or page of current documentation names them. Two texts still do, and neither documents current behavior: the news fragment that announces the change, which must say what replaced what, and the 2026-11-15 `revision` statement of `ze-ospf-cmd.yang`, the module's own history (AC-9, AC-10) |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A command may not register a view" | agrees | `fast-reroute` names no child of `show rib` (`rpf`, `nexthop`); child 1's registry refuses such a clash |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The names warned about are derived from the command registry" | agrees | `show ospf` and `show ospf ipv6` select no object by a default key, so deleting their `route` child changes no warning |
| `docs/architecture/api/commands.md` | Design decisions | derived | "is an IP form and only an IP form" | agrees | No `show bgp rib` change here; the IP forms reach OSPF only through `show rib`'s selector and the shared keys (AC-4) |
| `docs/architecture/api/commands.md` | Design decisions | derived | "it filters any answer" | agrees | OSPF applies every `\| limit` before it answers; `\| fast-reroute` follows every `\| limit` (child 1's partition) |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The BGP peers are their own subject" | agrees | No BGP peer change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "answers the peer rows themselves, a list, not the overview record" | agrees | No BGP peer change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No BGP summary change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "takes the Junos" | agrees | No BGP summary change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A transition row of" | agrees | No BGP history change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected" | agrees | Every key of the row mapping is lowercase kebab-case English: the fourteen core keys and, under `attributes`, `area`, `origin`, `version`, `instance-id` (the Instance ID of RFC 5838 and RFC 6549), `tag`, `protected`, `backup`, `backup-class` and `repair-labels`. The provider declares no display-only heading, so `\| text` and `\| table` print those keys |
| `docs/architecture/core-design.md` | Design decisions | derived | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane verdict change |
| `docs/architecture/core-design.md` | Design decisions | derived | "is refused at daemon start as well as at commit" | agrees | No data-plane verdict change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs" | agrees | No selector change |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No egress change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "are BGP engine steps compiled into" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Within an export chain, explicit next-hop sets" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "applies only to forwarded routes and preserves" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every automatic filter-chain member Ze inserts" | agrees | No filter insertion change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The configuration of one service never makes" | agrees | No start behavior change |
| `docs/architecture/core-design.md` | Design decisions | derived | "is superseded for the start" | agrees | No start behavior change |
| `docs/architecture/core-design.md` | Design decisions | derived | "hold for the additional services only" | agrees | OSPF keeps its boot behavior; a malformed provider declaration is refused at Stage 1 like any bad plugin declaration (child 2) |
| `docs/architecture/core-design.md` | Design decisions | derived | "Each plugin registers its own implied entry" | agrees | No `mandatory` change |
| `docs/architecture/core-design.md` | Design decisions | derived | "ze keeps only the management plane running" | agrees | No boot behavior change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Keep existing plugin failure handling" | agrees | No plugin failure handling change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The reactor's subscriber of" | agrees | No reactor change |
| `docs/architecture/core-design.md` | Design decisions | derived | "An incomplete BGP peer definition" | agrees | No peer reporting change |
| `docs/architecture/core-design.md` | Design decisions | derived | "An accepted configuration commit retries every BGP neighbour" | agrees | No neighbor retry change |
| `docs/architecture/core-design.md` | Design decisions | derived | "are leaf-lists, so the config editor adds" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Table-0 MPLS ingress pushes flow through" | agrees | OSPF's Loc-RIB paths, their Prefix-SID labels and LDP decoration do not change; the provider only reads OSPF's own route set |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze provides the built-in" | agrees | `show rib ospf` is a read command, covered by `read-only` as `show rib` is |
| `docs/architecture/core-design.md` | Design decisions | derived | "A BGP prefix-list entry may name an address group" | agrees | No prefix-list change |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Every engine operation names the message it carries" | agrees | The provider declaration is a Stage 1 registration member (child 2) and the query rides the existing command forwarding; no engine operation is added here |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "never drops events on queue overflow" | agrees | No event delivery change |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "a plugin that only an optional dependency edge loads" | agrees | No boot or dependency change |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No bus grant change |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "checks only the kernel capabilities it actually requires" | agrees | No suite selection change; the interoplab OSPF checkers that send a deleted spelling are converted in this child (AC-10) |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison" | agrees | No comparison change |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race" | agrees | No helper change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "The short form at the edge of the tree is a screen display only" | agrees | No config printer change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A list the printer groups into one multi-entry block" | agrees | No config printer change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A validation hint whose line is the line that opens a context" | agrees | No editor view change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A deactivated list entry never shares its key" | agrees | No config list change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "refuses a config name the folder's store holds" | agrees | No editor change |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | derived | "fib-kernel itself rewrites each protected kernel route" | agrees | No takeover change; `fib-kernel`'s backup report hint naming the deleted spelling is converted in this child (AC-10) |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | derived | "Fast-reroute metrics are split by layer" | agrees | No metric change; `\| fast-reroute` reports the backups SPF computed (`protected`, `backup`, `backup-class`, `repair-labels`) and claims nothing about installation |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | derived | "external plugin which may need what the RIB need are out of scope ATM" | agrees | No system RIB decoding change; OSPF's rows carry only families the daemon implements |
| `docs/architecture/rib/unified-locrib.md` | The decisions | the section the row mapping relies on | "the store is keyed by (family, prefix) and carries no table" | agrees | Every OSPF path enters this store, which holds only main-table routes, so `table` is `default` on every `show rib ospf` row |
| `docs/architecture/le-tooling.md` | Design decisions | derived | "use the in-process adapter and verified reads" | agrees | No hook change; the `le` packages here change only the command spellings and rows they send and read |
| `docs/architecture/route-selection.md` | Design decisions | derived | "resolves next hops against directly connected networks" | agrees | No next-hop resolution change |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | derived | "Record the exact count, latest reason and time" | agrees | No refusal accounting change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "keeps the line intact and places an inline" | agrees | No `\| implied` change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Everything on the bus is a participant named by its configuration path" | agrees | No bus participant change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "replaces the destinations its messages have by registration" | agrees | No bus destination change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "limits who may address a participant" | agrees | No bus change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "exist on every participant: absent means everything declared" | agrees | No bus allow-list change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "compile into one filter per participant" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The bus does not arbitrate between participants" | agrees | No bus arbitration change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "One display shows every registered default" | agrees | No display change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No distribution change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "goes to a destination peer on the direct rail" | agrees | No rail change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The dissemination role graph is compiled once per input generation" | agrees | No role graph change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | No config session change |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | derived | "The RIB owes no order between different prefixes it sends together" | agrees | No RIB output change; the converted fixture keeps its assertions |
| `docs/architecture/resolve.md` | Design decisions | derived | "Ze itself never reads or uses" | agrees | No DNS change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "refuse to start Looking Glass unless auth-mode" | agrees | No looking-glass change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Login form + session cookie" | agrees | No login change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Gate the JSON API under the same per-user authentication" | agrees | No looking-glass API change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Enforce each authenticated user's RBAC profile against the underlying show commands" | agrees | No looking-glass dispatch change; it sends no OSPF route command |
| `docs/architecture/web-interface.md` | Design decisions | derived | "is sent to the login page and returned to the page it asked for" | agrees | No web login change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | No auth-mode change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | No looking-glass transport change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No API transport change |
| `docs/features/dns-resolver.md` | Design decisions | derived | "Ze itself never reads or uses" | agrees | No DNS change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "The looking glass may serve plain HTTP" | agrees | No listener change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "The web and looking glass use the shared" | agrees | No certificate selection change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "A certificate that cannot be presented never stops ze from starting" | agrees | No start change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "the people calling it choose which to use" | agrees | No API transport change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Start interfaces first, then configured SSH independently of BGP" | agrees | No start order change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Start eligible routing protocols in ascending order" | agrees | No start order change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Start configured SSH without waiting for VPP firewall programming" | agrees | No SSH start change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Stagger eligible routing protocol starts by one second" | agrees | No start change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | No apply order change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Order BGP in the routing configuration apply sequence" | agrees | No apply order change |
| `docs/architecture/fleet-config.md` | Design decisions | derived | "installs it on the running listener at that reload" | agrees | No fleet change |
| `docs/architecture/fleet-config.md` | Design decisions | derived | "Allow first provisioning and later edits" | agrees | No fleet change |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived | "After the configured offline grace period from declaration" | agrees | No fleet change |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | derived | "it warns and still starts VPP" | agrees | No VPP change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Static policy groups hold values without per-entry expiry" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "All firewall tables referencing a dynamic policy group share its learned addresses" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Refresh the shared expiry of a learned address" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "address group to at most one firewall table" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "group entries and remaining timeouts across unrelated firewall reloads" | agrees | No firewall change |
| `docs/architecture/address-group-owner.md` | Design decisions | derived | "with an address group: a list fed by DNS names" | agrees | No address group change |
| `docs/architecture/address-group-owner.md` | Design decisions | derived | "Move the bounded change log for sourced address groups" | agrees | No address group change |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "starts each declared external program in query mode" | agrees | No validation change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "answers a route refresh the way ExaBGP does" | agrees | No ExaBGP change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "Use the 5.0 format for API 4 neighbor inspection" | agrees | No ExaBGP change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No ExaBGP change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "The routes of a migrated ExaBGP script skip the RIB" | agrees | No ExaBGP change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "ExaBGP wrapper endpoints request" | agrees | No ExaBGP change |
| `docs/architecture/meta/role.md` | Design decisions | derived | "Follow the RFC, BIRD and FRR for a private-ASN OTC" | agrees | No OTC change |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "Configuration restore uses the active saved filter records" | agrees | No restore change |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "During a live configuration restore, stage the selected configuration" | agrees | No restore change |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "Keep the BGP graceful-restart marker beside the database" | agrees | No marker change |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Graceful Restart and Long-Lived Graceful Restart use symmetric" | agrees | No GR change |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Preserve LLGR_STALE on every further advertisement" | agrees | No GR change |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Toward an IBGP neighbour without LLGR" | agrees | No GR change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "Ze excludes BGP route-flap dampening" | agrees | No dampening change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | No re-advertisement change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | No re-advertisement change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "A peer's link scope is published by the watch fan-out" | agrees | No link scope change |
| `docs/architecture/update-building.md` | Design decisions | derived | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | No FlowSpec change |
| `docs/architecture/update-building.md` | Design decisions | derived | "A condition-flip rebuild of a direct row" | agrees | No rebuild change |
| `docs/contributing/running-commands.md` | Design decisions | derived | "Every Go command le starts, a test run included, keeps its temp dirs" | agrees | No temp directory change |
| `docs/contributing/running-commands.md` | Design decisions | derived | "The age floor below which the store trim" | agrees | No store trim change |
| `docs/architecture/config/system-update.md` | Design decisions | derived | "A Ze release is named YY.WW.DR" | agrees | No release naming change |
| `docs/architecture/config/system-update.md` | Design decisions | derived | "R in YY.WW.DR is the build's number within its UTC day" | agrees | The spec names no build or release version and changes no release naming |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "D-1, a VPP API loss with the process alive, is resolved by the VPP lifecycle rules" | agrees | No PPPoE or VPP change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "When Ze adopts the VPP, retained owners are read back" | agrees | No PPPoE or VPP change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "a reconnect to the same pidfd-proven process whose full readback matches" | agrees | No PPPoE or VPP change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "resolves on the VPP lifecycle's two recovery forms" | agrees | No PPPoE or VPP change |
| `docs/architecture/appliance/self-update.md` | Design decisions | derived | "The automatic update is for Linux only" | agrees | No update change |
| `docs/architecture/cli/command-completion.md` | Design decisions | derived | "completes its value from that declaration" | agrees | AC-3: Tab after `show rib ospf \| limit family` offers the families the key's type accepts, narrowed to OSPF's declared families, from the registry the check reads |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "Credit what ships" | agrees | No credits change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "Each credit carries name, version, licence" | agrees | No credits change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The curated list stays" | agrees | No credits change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The appliance image's own contents are a spec of their own" | agrees | No credits change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The router's web interface gets no dedicated page" | agrees | No credits change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The commands are spelled" | agrees | No credits change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The traffic-usage plugin is Ze's own code" | agrees | No credits change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The root certificate data inside" | agrees | No credits change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "Where upstream does not state all of a licence" | agrees | No credits change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "What the licence is matters more than who holds the copyright" | agrees | No credits change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "carries no per-work attribution" | agrees | No credits change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "The proposed alarm defaults apply together" | agrees | No fleet change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "End the old occurrence" | agrees | No fleet change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "When a critical alarm becomes visible again after its cause clears" | agrees | No fleet change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "Leave unstarted devices on their prior version" | agrees | No fleet change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "Add the device Alarms tab" | agrees | No fleet change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "Do not build the fleet interface in ze by default" | agrees | No fleet change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "check against it to prevent to use changed yang cache" | agrees | No YANG cache change; OSPF's command YANG is regenerated by the normal path |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A fresh download generates the built-in YANG cache on its first build" | agrees | No YANG cache change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The interactive CLI and config editor follow shell key conventions" | agrees | No key handling change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The YANG node that holds them MUST be defined by" | agrees | No config node change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No BFD change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Standardize all BFD clients on the BGP form" | agrees | No BFD change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The adoption offer is by identity (account and origin)" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "the one typing the same changes needs" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Only the sessions of the same user and the same origin are offered" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The config editor's session verbs are verb first" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The allow and deny source lists of a service are checked by the service itself" | agrees | No service list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "WireGuard, whose socket the kernel holds" | agrees | No WireGuard change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is Ze's one named list of addresses and prefixes" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "may stand alone in any address list and means nobody" | agrees | No address list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "whose own address list is the literal" | agrees | No address list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is superseded where it refuses a blocking rule naming a group that holds" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Every named definition a config references by" | agrees | No named definition change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group names each source of its members by the form of its entries" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A list may name a defined empty group alongside other members" | agrees | No address list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Alternate names for these lists or their literal entries" | agrees | No policy group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A nonempty group with no address of the table" | agrees | No firewall change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The longest matching prefix wins across service" | agrees | No service list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Equal-length matches on both service lists deny access" | agrees | No service list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A management access change that would lock out the committing session" | agrees | No commit change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Restricting this protection to policy statements alone" | agrees | No pruning change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Investigate chained set lookups and XFRM marks" | agrees | No IPsec change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group has at most one membership source among" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "accepts HTTP and HTTPS without a scheme warning" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "modifier for the complement of membership" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Empty or unavailable source data must never yield a universal match" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "matches every packet on an empty set and has no packet-path check" | agrees | No address group change |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An operator line `show rib ospf ...` or `show rib | limit protocol ospf ...` on any command surface.
- The `ospf` plugin's registration (in-tree `init()`, or Stage 1 when it runs external), carrying its provider declaration.

### Transformation Path
1. **Registration.** The `ospf` plugin declares one provider on `show rib`: protocol `ospf`, supported families `ipv4/unicast`, `ipv4/multicast`, `ipv6/unicast` and `ipv6/multicast` (the family OSPFv2 installs into, and the family of each RFC 5838 address family OSPFv3 runs; Key Design Decisions), extra view `fast-reroute`, and one hidden RPC, declared `Hidden` in OSPF's own command YANG, that answers the provider query.
2. **Judgment and partition** (children 1 and 3). `show rib ospf` becomes `show rib | limit protocol ospf`; OSPF's view merges; a shorthand family (`ipv6`) is refused by the family kind (D-4).
3. **Dispatch** (child 2). To OSPF's hidden RPC with the canonical line's `| limit` stages and view.
4. **Answer** (this child). The hidden RPC reads the OSPFv2 and OSPFv3 route sets, applies the shared `| limit` keys (`family`, `longest-match`, `exact`, `covering`, `longer`, `prefix`, `next-hop`, `table`), and answers flat D-3 rows. The `table` value reaches OSPF already judged by the `routing-table` kind in the daemon (child 3 E-3); since every OSPF row carries `table` `default`, `default` keeps every row and any other resolved table keeps none.

### Row mapping (this child's contract)

| Today | `show rib ospf` row |
|-------|---------------------|
| One row per route with a `next-hops` list | One flat row per (route, primary next-hop): each equal-cost next hop of a route is its own row (child 3 E-1). `ecmp-paths` is the route's equal-cost next-hop count, an integer of at least 2, on every row of a route with two or more next hops, and JSON null on the row of a single-next-hop route, never `0`, `1` or a list |
| `prefix` | `prefix` |
| (v2) IPv4 implied; (v3) `address-family` | `family`, canonical, the family the route is actually installed into (`engine.installFamily`, `internal/plugins/ospf/multiaf.go`): `ipv4/unicast` for every OSPFv2 route, whatever its RFC 6549 Instance ID; for an OSPFv3 route the family its RFC 5838 address family installs into (`ipv6/unicast`, `ipv6/multicast`, `ipv4/unicast`, `ipv4/multicast`). An OSPFv2 instance with Instance ID 1 or 2 is installed into `ipv4/unicast` against RFC 6549 Section 3.2, which gives those instances their own multicast RPF and management tables: the row reports that install as it is, so `\| limit family` matches what the kernel holds (Key Design Decisions, the RFC 6549 Section 3.2 row) |
| - | `protocol` = `ospf` |
| `type` (SPF snapshot names), and the route's NSSA mark, which today's rows do not show | `route-type`, the OSPF path type in the `rib import` filter vocabulary (child 3 C-1, umbrella D-3), from the source bare `show rib` writes it from: `spf.ribRouteType(RouteEntry.Type, RouteEntry.NSSA)` named by `policy.RouteTypeName`. Its six values: `intra-area`, `inter-area`, `external-1`, `external-2`, `nssa-1`, `nssa-2` (an external route from an NSSA Type 7 LSA is `nssa-1` or `nssa-2`, RFC 3101). The SPF snapshot names (`external-type-1`, `external-type-2`) are not written |
| - (today's rows do not show it) | `attributes.tag`: an external route's tag from its LSA (`RouteEntry.Tag` where `HasTag` is set), under `attributes` as bare `show rib` places `tag` (child 3 AC-1); absent on a route that carries none |
| `metric` | `metric` |
| hop `next-hop`, `interface` | `next-hop`, `interface` |
| - | `selected` = true on every row, each member of an equal-cost set included: OSPF's table holds one winning entry per prefix whose next hops are the equal-cost set SPF chose (`spf.selectBestRoutes` merges the next hops of equal-preference candidates into the winner), and a provider row's `selected` means that protocol chose the path (child 3 E-2); arbitration across protocols is bare `show rib`'s answer |
| - | `distance`: null on every row (child 3 E-1), because OSPF offers the Loc-RIB no per-route distance (the Loc-RIB ranks OSPF paths at the configured `rib distance ospf`); the resolved distance is what bare `show rib` reports |
| per-next-hop metadata | Under `attributes` of that next hop's own row, never in a core key (child 3 E-1): the fast-reroute backup fields below are the per-member metadata OSPF's rows carry |
| - | `table`: `default` on every row, because every OSPF route enters the Loc-RIB, which holds only main-table routes (`docs/architecture/rib/unified-locrib.md`, "The decisions", the paragraph opening "The sources."; child 3's E-3), so `show rib \| limit table default` keeps OSPF rows. This holds for the RFC 6549 Instance ID 1 and 2 instances too, whose routes enter the same main table (the RFC 6549 Section 3.2 deviation of the `family` row) |
| - | `age`: null, because OSPF keeps no per-route time (`spf.RouteEntry`); never a zero |
| - | `hidden` = false, `hidden-reason` null |
| any core field the provider has no value for | JSON null on every row, never omitted, so every provider's rows carry the same keys (the set's rule) |
| `area`, `origin` | `attributes.area`, `attributes.origin` |
| (v2) implied; (v3) `instance-id` | `attributes.version` (2 or 3) and `attributes.instance-id` on every row: the RFC 5838 Instance ID of the OSPFv3 instance, or the RFC 6549 Instance ID of the OSPFv2 instance (0 for the base instance). Every running OSPFv2 instance's routes are rows, the non-zero RFC 6549 instances included, which `show ospf route` never showed |
| fast-reroute hop `protected`, `backup`, `backup-class`, `repair-labels` | under `\| fast-reroute` only, on every primary-next-hop row: `attributes.protected`, `attributes.backup`, `attributes.backup-class`, `attributes.repair-labels` |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Plugin -> engine, registration | The provider declaration in `registerOSPF` (`command.RegisterProtocolProvider(ribProvider())`) and the hidden command `show ospf rib` in `commandDecls` (`internal/plugins/ospf/register.go`) | Yes (`TestOSPFProtocolProviderDeclared`, `test/ospf/show-rib-ospf-provider.ci`) |
| Engine -> plugin, provider dispatch | `Dispatcher.ForwardToPlugin` from `forwardShowRIBProvider` (`internal/plugins/ospf/cmd_show.go`) to `showRIBProvider` (`internal/plugins/ospf/show_rib_provider.go`) | Yes (`test/ospf/show-rib-ospf-provider.ci`, `test/ospf/show-rib-ospf-provider-forked.ci`) |

### Changed-Wire Census

**Search evidence:** 2026-12-14, `git grep -l -E 'show ospf (ipv6 )?route'` over `test docs internal cmd demos website`: 41 files. Positive control: `internal/plugins/ospf/cmd_show.go` (`cmdShowRoute`). The JSON rows were read at their producer, `internal/plugins/ospf/spf/route.go` (`RouteSnapshotEntry`, `FastRerouteSnapshotEntry`). The new wire's readers are the tests this child writes and the generic pipes of `internal/component/command` that act on any `routes` answer.

| Wire | Role (writer / reader) | Carrier (file + symbol, or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|------------------------------------------|-----------------|----------------------------------------|
| OSPF route commands and rows | writer | `internal/plugins/ospf/cmd_show.go` proxies, `register.go` `commandDecls`, `cmd_pipes.go` `executeOSPFCommand`, `spf/route.go` `Snapshot`, `FastRerouteSnapshot`, `yang/ze-ospf-cmd.yang` `route` containers | Read 2026-12-14 | Deleted; the `ospf` provider writes the `show rib ospf` rows instead |
| OSPF route commands and rows | reader | `internal/plugins/ospf` tests (`cmd_show_test.go`, `instance_view_test.go`, `ospf_stage4_test.go`, `v3_view_shape_test.go`, `spf/route_backup_test.go`, `yang/cmd_schema_test.go`) | grep above | Converted in this child (I-3) |
| OSPF route commands and rows | reader | `test/ospf/ospf-lfa-show.ci`, `test/ospf/ospf-multiaf-views.ci`, `test/ospf/ospf-route-daemon.ci` | grep above | Converted in this child (I-3), every assertion kept |
| OSPF route commands and rows | reader | `docs/guide/ospf.md`, `docs/guide/command-catalogue.md`, `docs/guide/command-reference.md`, `docs/comparison.md`, `docs/research/ospf-implementation-guide.md`, `website/use-cases/igp-edge/index.md`, `website/changes/fragments/ospfv3-views-every-address-family.md`, `test/interop/scenarios/ospf-import-policy-bird/README.md` | grep above | Reworded in this child (D-7) |
| OSPF route commands and rows | reader | `demos/terminal/ospf-adjacency/transcript.txt`, `demos/terminal/showcase/transcript.txt`, `demos/terminal/topics/ospf/show.tape` | grep above | Converted in this child (I-3); a transcript is re-recorded where its output changes |
| OSPF route command paths | writer | The command catalogue gh-pages published at commit 2fa8fa2ad, copied once into `internal/le/site/testdata/published-command-paths.txt` | `internal/le/site/docs_test.go` (the pinned pair comment) | Preserved: a historical publication, never regenerated |
| OSPF route command paths | reader | `internal/le/site/equivalents_test.go` `TestTheCommandSurfacesClaimOnlyPublishedRoutes`, over `published-command-paths.txt` | grep above | Preserved: the file is pinned to commit 2fa8fa2ad with its input half `published-routes.txt`; it sends no command and reads no row (AC-10 survivor) |
| OSPF route commands and rows | reader | `internal/component/command/registrywalk/census_kinds_test.go` | grep above | Converted in this child (I-3): a test naming the spelling, in child 1's directory |
| OSPF route commands and rows | reader | `internal/le/interoplab/bgp` (`checkers.go`, `check_import_policy_placement.go`, `check_ospf_redistribute_default_diagnostics.go`, `check_special.go` and their tests) | grep above | Converted in this child (AC-10): each checker sends `show rib ospf ...` and reads the D-3 rows |
| OSPF route commands and rows | reader | `internal/le/test/netlab/live_diagnostics.go`, `live_state_diagnostics_test.go` | grep above | Converted in this child (AC-10) |
| OSPF route commands and rows | reader | `internal/le/site/terminaldemo` (`cards.json`, `validate_topic_ospf.go`) | grep above | Converted in this child (AC-10); the demo validation reads the D-3 rows |
| OSPF route commands and rows | reader | `internal/plugins/fib/kernel/backup_report.go` (`fibBackupDiagnosticCode` hint) | grep above | Converted in this child (AC-10): the hint names `show rib ospf \| fast-reroute` |
| OSPF route commands and rows | reader | `internal/test/fixture/routing_fixture.go` | grep above | Converted in this child (AC-10): the fixture reads OSPF routes through `show rib ospf` |
| `show rib ospf` rows | writer | The `ospf` provider's hidden RPC in `internal/plugins/ospf` (new) | Row mapping above | New, the D-3 shape |
| `show rib ospf` rows | reader | `test/ospf/show-rib-ospf-provider.ci`, `show-rib-ospf-provider-forked.ci`, the converted `test/ospf` suites, the generic pipes (`where`, `sort`, `select`) in `internal/component/command` | Test plan below; umbrella D-3 | New readers written in this child; the generic pipes read any `routes` answer unchanged |

### Integration Points
- The provider registry of child 1, through the declaration child 2 carries.
- `Dispatcher` forwarding of child 2.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | The query reaches OSPF only through judgment, partition, canonical authorization and forwarding |
| No unintended coupling | Yes | OSPF names `show rib` only in its provider declaration (I-1) |
| No duplicated functionality | Yes | The provider reuses the SPF route set; the old route commands are deleted |
| Zero-copy preserved where applicable | N-A | Control-plane command answers only |
| Registration over hardcoding, outbound | Yes | The provider is registered by the `ospf` plugin; a build without `ze_ospf` has none |
| Registration over hardcoding, inbound | Yes | Nothing outside the plugin names `ospf` to reach it |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `route` is no default-selector value under `show ospf` or `show ospf ipv6` | `commandDecls` declares no `DefaultSelector` on either | The deleted word would select an object instead of being refused | `TestDeletedOSPFRouteSpellings` | confirmed (`commandDecls` in `internal/plugins/ospf/register.go` declares no `DefaultSelector` on `cmdShowProcess` or `cmdShowIPv6`; `TestDeletedOSPFRouteSpellings` and `test/ospf/show-rib-ospf-provider.ci` seq 32-35 prove ordinary leftover-word refusal) |
| A-2 | Every OSPF address family maps to a canonical registered family | The OSPFv3 `address-family` keyword (RFC 5838) | A route would have no canonical `family` | `TestOSPFRibRowsCanonicalFamily`, `TestOSPFProtocolProviderDeclared` | confirmed (`ribProviderFamilies` in `internal/plugins/ospf/show_rib_provider.go` derives all four canonical families `ipv4/unicast`, `ipv4/multicast`, `ipv6/unicast`, `ipv6/multicast` from `family.IPv4Unicast` and `afRangeOrder` in `internal/plugins/ospf/multiaf.go`; `TestOSPFProtocolProviderDeclared` and `TestOSPFRibRowsCanonicalFamily` verify) |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A backup field, or an unprotected primary, of today's fast-reroute answer is dropped | `ospf-lfa-show` conversion loses an assertion | AC-2 names every field; the converted test keeps each assertion |
| R-2 | An OSPFv2 and an OSPFv3 IPv4 route for one prefix are indistinguishable | Two identical rows | `attributes.version` and `attributes.instance-id` (row mapping) |
| R-3 | A sender of a deleted spelling is missed by the conversion | The AC-10 `git grep` finds a hit outside history records | The census grep is rerun at implementation and every hit is converted in this child |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | OSPF route and backup inspection on every surface; tests and demos reading OSPF route JSON. No OSPF wire behavior, SPF or route installation changes |
| How is it reverted? | Standard revert of the implementation commit |
| Who else touches this path? | Children 1, 2, 3 (registry, forwarding, envelope); the interoplab, netlab, terminal demo, `fib-kernel` and fixture senders this child converts |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| `show rib ospf`, `show rib ospf \| limit family ipv6/unicast`, `show rib ospf \| fast-reroute` | -> | `ospf` provider, hidden RPC, row mapping | `test/ospf/show-rib-ospf-provider.ci` |
| `show ospf route`, `show ospf route fast-reroute`, `show ospf ipv6 route` | -> | ordinary leftover-word refusal | `test/ospf/show-rib-ospf-provider.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `show rib ospf` and `show rib \| limit protocol ospf` with OSPFv2 routes and OSPFv3 routes of the IPv6 and IPv4 address families, one route ECMP, one AS-external route with a tag, and one NSSA external route (from a Type 7 LSA) | Both give identical answers: the D-3 envelope with one flat row per (route, primary next-hop), each equal-cost next hop of the ECMP route its own row, carrying the core fields of the row mapping, canonical `family`, `protocol` `ospf`, `ecmp-paths` the ECMP route's next-hop count (an integer of at least 2) on each of its rows and JSON null (never `1`) on every single-next-hop row, `selected` true on every row, each member of the ECMP route's equal-cost set included, `age`, `distance` and `hidden-reason` present as null on every row, `table` `default` on every row, `route-type` in the `rib import` vocabulary (`external-1` or `external-2` on the AS-external route, `nssa-1` or `nssa-2` on the NSSA route, never `external-type-1` or `external-type-2`) and equal to the `route-type` bare `show rib` writes for the same path, and `area`, `origin`, `version`, `instance-id` under `attributes`, with `tag` under `attributes` on the tagged external route; `\| where attributes.area == 0.0.0.0` and `\| sort metric` work on the rows | None |
| AC-2 | `show rib ospf \| fast-reroute` with LFA-protected, TI-LFA-protected and unprotected primaries | One row per primary next-hop of every route, each carrying `attributes.protected`, and for a protected one `attributes.backup`, `attributes.backup-class` and (TI-LFA) `attributes.repair-labels`, with the values today's `show ospf route fast-reroute` reports | None |
| AC-3 | `show rib ospf \| limit family ipv6/unicast`, `show rib ospf \| limit family ipv4/unicast`, `show rib ospf \| limit family ipv6`, `show rib ospf \| limit family <TAB>` | The canonical forms narrow to that family (OSPFv2 and OSPFv3 IPv4 rows together for `ipv4/unicast`); `ipv6` is refused by the family kind, and the fix's `\| limit family` value is `ipv6/unicast`, the registered family the kind names as nearest (`nearestAddressFamily`), kept because OSPF's provider answers it (`refusedValueFix`); the fix line is built from the command path and the stages before the refused one (it may read `show rib \| limit protocol ospf \| limit family ipv6/unicast`), so the criterion holds the family value and no exact line prefix; Tab offers OSPF's four declared families, `ipv4/multicast`, `ipv4/unicast`, `ipv6/multicast` and `ipv6/unicast`, and no other registered family | None |
| AC-4 | `show rib ospf \| limit longest-match 10.1.1.1`, `\| limit exact 10.0.0.0/24`, `\| limit covering 10.1.1.1`, `\| limit longer 10.0.0.0/8`, `\| limit prefix 10.0.`, `\| limit next-hop <addr>`; `show rib ospf \| limit table default`, `show rib ospf \| limit table blue` with a routing table `blue` configured, `show rib ospf \| limit table nosuch` with no table of that name; `show rib 10.1.1.1 \| limit protocol ospf` | Each shared key narrows OSPF's rows as it narrows bare `show rib`'s; `table default` keeps every OSPF row; `table blue`, a valid routing table no OSPF route sits in, answers the D-3 envelope with no row (`routes` empty, every counter 0); `table nosuch` is refused by the `routing-table` kind with a problem, a why and a fix, never answered with no rows (child 3 E-3); the last line answers as `show rib ospf \| limit longest-match 10.1.1.1` | None |
| AC-5 | The `ospf` plugin run forked, then in-process | `show rib ospf` and `show rib ospf \| fast-reroute` return identical JSON | None |
| AC-6 | `show ospf route`, `show ospf route fast-reroute`, `show ospf ipv6 route`, `show ospf ipv6 route \| limit address-family ipv6-unicast` | Each gets the ordinary refusal for a word `show ospf` or `show ospf ipv6` does not take, naming no replacement (D-5); every other `show ospf*` command still answers | None |
| AC-7 | OSPF's hidden provider RPC typed by an operator | Refused by child 2's direct-call refusal with the canonical line as its fix, `show rib \| limit protocol ospf` (child 2 D-9) | None |
| AC-8 | `show rib \| fast-reroute`, `show rib bgp \| fast-reroute` | Refused at partition naming the owning protocol, fix `show rib ospf \| fast-reroute` (child 1's refusal, fed by OSPF's declaration) | None |
| AC-9 | OSPF's help, YANG descriptions, refusal fixes (`refuseOSPFArgs` included), and the pages, demos and tests of this child's census rows | Name only living spellings; none names a deleted one | History records under `plan/learned/`, the journal, records; the 2026-11-15 `revision` statement of `ze-ospf-cmd.yang`, the module's own history; the news fragment `website/changes/fragments/show-rib-7-ospf.md`, which announces the change and must name the commands it replaces; the AC-6 tests, which type the deleted spellings to prove the refusal |
| AC-10 | Every code sender of the census: the interoplab OSPF checkers, the netlab live diagnostics, the terminal demo cards and OSPF topic validation, the `fib-kernel` backup report hint, the routing fixture; then `git grep -E 'show ospf (ipv6 )?route'` over the tree | Each sends `show rib ospf ...` (or names it in its fix) and reads OSPF routes from the D-3 rows; its existing tests pass unweakened; the grep finds no hit outside the survivors | History records; this spec set's own specs under `plan/`, until each closes; the AC-6 tests that assert the deleted spelling's ordinary refusal; the 2026-11-15 `revision` statement of `ze-ospf-cmd.yang`, the module's own history; the news fragment `website/changes/fragments/show-rib-7-ospf.md`, which announces the change and must name the commands it replaces; `internal/le/site/testdata/published-command-paths.txt`, a frozen copy of the command paths gh-pages published at commit 2fa8fa2ad that `TestTheCommandSurfacesClaimOnlyPublishedRoutes` pins to that commit (`internal/le/site/equivalents_test.go`, `docs_test.go`): it records what was published then, sends nothing, and changing it would break the pinned pair |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 3 (umbrella) | Inspects OSPFv3 routes and TI-LFA backups | `show rib ospf \| limit family ipv6/unicast`, `show rib ospf \| fast-reroute` -> `ospf` provider -> D-3 envelope | `test/ospf/show-rib-ospf-provider.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestOSPFProtocolProviderDeclared` | The declaration: protocol `ospf`, families `ipv4/multicast`, `ipv4/unicast`, `ipv6/multicast` and `ipv6/unicast`, view `fast-reroute`, a hidden RPC declared `Hidden` | written; run owed to the main thread |
| `TestOSPFRibRowsCanonicalFamily` | AC-1, AC-3: row mapping for OSPFv2, OSPFv3 IPv6 and OSPFv3 IPv4 routes, the ECMP split into one row per next hop, `ecmp-paths` the count (at least 2) on every ECMP row and null on a single-next-hop row, `selected` true on every equal-cost member, `route-type` from `ribRouteType` and `policy.RouteTypeName` (an intra-area, an inter-area, an AS-external and an NSSA external route among the cases, covering `nssa-1` or `nssa-2`), `attributes.tag` on a tagged external route, `age` and `distance` null, `table` `default`, canonical families | written; run owed |
| `TestOSPFRibFastRerouteRows` | AC-2: every primary next-hop, protected and unprotected, with every backup field | written; run owed |
| `TestOSPFRibSharedLimitKeys` | AC-4: each shared key over OSPF rows; `\| limit table default` keeps every row, another valid routing table answers the empty envelope, an unknown table is refused by the `routing-table` kind | written; run owed |
| `TestDeletedOSPFRouteSpellings` | AC-6: the ordinary refusal, no replacement named | written; run owed |
| `TestOSPFRibFastRerouteResolveNamesBackup` | AC-2 under `\| resolve`: on `show rib \| limit protocol ospf \| fast-reroute \| resolve \| json` the line selects the `ospf` provider, `\| resolve` is admitted by the address fields of the hidden command `show ospf rib`, and the LFA-protected row gains `attributes.backup-name` beside `attributes.backup` and `next-hop-name` beside `next-hop` (the 2026-12-17 note in Progress) | written 2026-12-17 by the main session's render change; run owed |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| (none) | No numeric input is added | | | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `show-rib-ospf-provider` | `test/ospf/` | AC-1 to AC-4, AC-6 to AC-8, story 3 | written as a draft (`test/draft/ospf/`), its fixture `ospf/show-rib-ospf-family-completion`; draft run, stress run and promotion owed to the main thread |
| `show-rib-ospf-provider-forked` | `test/ospf/` | AC-5 | written as a draft (`test/draft/ospf/`); draft run, stress run and promotion owed |
| Converted `ospf-lfa-show`, `ospf-multiaf-views`, `ospf-route-daemon` | `test/ospf/` | I-3, every assertion kept | converted as drafts (`test/draft/ospf/`); `ospf-lfa-show` also runs `TestOSPFRibFastRerouteRows` and `TestOSPFRibRowsCanonicalFamily`; runs and promotion owed |
| Converted sender tests: the interoplab checker tests (`check_import_policy_placement_test.go`, `check_ospf_redistribute_default_diagnostics_test.go`), `live_state_diagnostics_test.go`, the terminal demo OSPF topic validation, the `fib-kernel` backup report tests, the fixtures driven by `routing_fixture.go` | `internal/le/interoplab/bgp`, `internal/le/test/netlab`, `internal/le/site/terminaldemo`, `internal/plugins/fib/kernel`, `internal/test/fixture` | AC-10, every assertion kept | |

### Interop Tests (Scope: protocol)
N-A: no wire-visible OSPF behavior changes. The interoplab OSPF checkers that send a deleted spelling are converted in this child (AC-10), and their scenarios (`ospf-import-policy-bird` among them) stay green.

## Subsystems changed
- `internal/plugins/ospf` - the `ospf` provider declaration and its hidden RPC, the row mapping into the D-3 envelope, deletion of `show ospf route`, `show ospf route fast-reroute` and `show ospf ipv6 route` with their YANG, proxies and declarations
- `internal/plugins/fib/kernel` - the backup report hint names `show rib ospf | fast-reroute` (AC-10)
- `internal/le/interoplab/bgp` - the OSPF checkers send `show rib ospf ...` and read the D-3 rows (AC-10)
- `internal/le/test/netlab` - the live diagnostics send `show rib ospf ...` and read the D-3 rows (AC-10)
- `internal/le/site/terminaldemo` - the OSPF demo cards and topic validation use `show rib ospf ...` (AC-10)
- `internal/test/fixture` - the routing fixture reads OSPF routes through `show rib ospf` and the D-3 rows (AC-10)
- `internal/component/command/registrywalk` - the census-kinds test names no deleted OSPF spelling (AC-9)

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | OSPF's command YANG: the hidden provider RPC added, the three route containers deleted |
| YANG validation constraints | N-A | No config leaf changes |
| YANG custom validators | N-A | No config leaf changes |
| CLI commands/flags | Yes | Three commands deleted; `show rib ospf` reached through the provider |
| CLI grammar (keyword before value) | Yes | `./le cli grammar` over the changed declarations |
| Editor autocomplete | Yes | AC-3 family completion from OSPF's declared families |
| Functional test for new RPC/API | Yes | `show-rib-ospf-provider` |
| Pipe completeness | Yes | AC-1 generic pipes over the rows |
| Env var registration | N-A | None |
| Doctor check for runtime dependencies | N-A | No new runtime dependency |
| Doctor code per problem class | Yes | No new code; the `fib-kernel` backup diagnostic's fix names `show rib ospf \| fast-reroute` (AC-10) |
| Prometheus counters/metrics | N-A | None |
| BGP family surface | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `docs/guide/ospf.md` |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, `docs/guide/command-catalogue.md` |
| 4 | API/RPC added/changed? | Yes | The hidden RPC's description in OSPF's command YANG |
| 5 | Plugin added/changed? | Yes | `internal/plugins/ospf/README.md` (the `show ospf` handler line) |
| 6 | Has a user guide page? | Yes | `docs/guide/ospf.md` |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | No | Child 2 |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | Yes | Only the spellings and row reads of the interoplab checkers, netlab diagnostics and routing fixture (AC-10); no runner or harness mechanism changes |
| 11 | Affects daemon comparison? | Yes | `docs/comparison.md` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ospf/ospf-13-cli-diag-interop.md` (the `show ospf` command page that `cmd_show.go`'s `// Design:` header names), `docs/research/ospf-implementation-guide.md` |
| 13 | Route metadata keys added/changed? | Yes | The row mapping, in `docs/guide/ospf.md` |
| 14 | Prometheus counters/metrics changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | Command inventory, checked by `./le cli catalog check` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Repointed by the implementation |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | This child's census reader rows |

## Design presentation

### What changes
OSPF's routes move from three `show ospf` commands to `show rib ospf`, one table for OSPFv2 and OSPFv3 in the shape every `show rib` answer has, and the three old commands are deleted.

### Before and after
| Operator intent | Before | After |
|-----------------|--------|-------|
| OSPFv2 routes | `show ospf route` | `show rib ospf \| limit family ipv4/unicast` (with OSPFv3 IPv4 rows, told apart by `attributes.version`) |
| OSPFv3 routes | `show ospf ipv6 route` | `show rib ospf \| limit family ipv6/unicast` |
| TI-LFA backups | `show ospf route fast-reroute` | `show rib ospf \| fast-reroute` |

### Alternatives set aside
| Alternative | Why set aside |
|-------------|---------------|
| Two providers, `ospf` and `ospfv3` | One protocol name in `redistevents`; `\| limit family` and `attributes.version` already separate the rows |
| `fast-reroute` as a `\| limit` key | It extends every row with its backup, which is a view |
| Keep `show ospf route` beside `show rib ospf` | Two spellings of one answer (`ai/rules/no-layering.md`, Ruling 2) |
| Rows only for protected routes under `\| fast-reroute` | Today's answer lists unprotected primaries as unprotected; dropping them loses that fact |

### Documents departed from
None for this child (umbrella, "Documents departed from").

### Choices for Thomas
None open.

## Implementation Steps

1. **Phase: provider** -- declaration, hidden RPC, row mapping, shared keys.
   - Tests: `TestOSPFProtocolProviderDeclared`, `TestOSPFRibRowsCanonicalFamily`, `TestOSPFRibFastRerouteRows`, `TestOSPFRibSharedLimitKeys`.
2. **Phase: deletion** -- the three route commands, their proxies, YANG containers, switch cases, child boundary and envelope.
   - Tests: `TestDeletedOSPFRouteSpellings`.
3. **Phase: conversion (I-3, AC-10)** -- every census reader row, code senders included, by script.
   - Tests: `show-rib-ospf-provider`, `show-rib-ospf-provider-forked`, the converted `test/ospf` suites.
4. **Phase: pages (D-7)** -- the documentation checklist rows.

### Progress (2026-12-17)

| Phase | State |
|-------|-------|
| 1 provider, 2 deletion | Written (`show_rib_provider.go`, deletions); the main thread's unit run found the empty answer writing `"routes": null` and four `spf` tests calling the deleted `Computer.Snapshot`: fixed at the shared producer (`ribrows.RoutesOf` writes `[]` for no row) and by converting the tests to `Computer.Routes`; re-run owed |
| 3 conversion | Code senders converted: `fib/kernel` backup hint, interoplab `bgp` (placement, diagnostics, LFA fast-reroute reader `ospfFastRerouteRows`, multi-AF IPv4 route step), netlab live diagnostics, terminal demo validator, cards, tape and transcripts, routing fixture (`ospfRIBRows`, `ospfMultiAFRIBTagged`), `registrywalk` census row, `command` test fakes, `spec-ospf-nssa-single-abr-producer.md`. `.ci` written as drafts under `test/draft/ospf/` (2026-12-17): converted `ospf-lfa-show.ci` (adds `TestOSPFRibFastRerouteRows` and `TestOSPFRibRowsCanonicalFamily`), `ospf-multiaf-views.ci` and `ospf-route-daemon.ci` (headers), new `show-rib-ospf-provider.ci` (AC-1 to AC-4, AC-6 to AC-8) and `show-rib-ospf-provider-forked.ci` (AC-5); the Tab fixture `ospf/show-rib-ospf-family-completion` shares `showRIBProviderFamilyCompletion` with the IS-IS one (`internal/test/fixture`). The test judge's additions to the Go test conversions are written (pairing in `TestFastRerouteConfigEnablesLFAPass`, the provider's payloads in the stage4 contract test, the plain and OSPFv3 variants in `TestOSPFStage4RouteAddressFields`), except the `cmdShowRIBProvider` case of `assertOSPFStage4Payload`, which the auto-mode classifier refused, and the rename of `TestOSPFStage4PayloadContractsAll25Commands`, which the weakening gate refused without a judge's record. Open: that case, the draft runs, stress runs and promotions, the demo re-recording, `./le cli catalog` |
| 4 pages | Converted: `docs/guide/ospf.md` (Routes section), `command-reference.md`, `docs/comparison.md`, `docs/research/ospf-implementation-guide.md`, `docs/architecture/cli/output-and-pipes.md` (providers paragraph), `website/use-cases/igp-edge/index.md`, `website/changes/fragments/ospfv3-views-every-address-family.md`, the `ospf-import-policy-bird` README, `plan/release/fixes/spec-fib-lfa-backup-takeover.md`, `internal/plugins/ospf/README.md`; new news fragment `website/changes/fragments/show-rib-7-ospf.md`. Open: `command-catalogue.md` (generated: `./le cli catalog`). The AC-10 grep still finds the 2026-11-15 `revision` statement of `ze-ospf-cmd.yang`, the module's own history, left as written. The `ipv6` refusal of AC-3 carries `ipv6/unicast` as its fix's family value: `nearestAddressFamily` (`internal/component/sysrib/register_route_value_kinds.go`) maps a bare AFI name to that AFI's unicast family, and `refusedValueFix` (`internal/component/command/value_kind.go`) keeps that nearest value because OSPF's provider answers `ipv6/unicast`, falling back to the kind's example only when the provider would refuse it. The draft `show-rib-ospf-provider.ci` asserts `fix: show rib.*\| limit family ipv6/unicast`, which holds the family value and leaves the line's prefix open, since the fix is built from the path and the stages before the refused one |
| Note (2026-12-17) | Defect found and fixed by the main session's render change, uncommitted and not run: `show rib ospf \| fast-reroute \| resolve` never added `backup-name`, because every renderer, the residual `\| resolve`/`\| origin` binding and the residual admission read `show rib`'s declarations, so the `backup` address field the hidden command `show ospf rib` declares was read by nothing. A line that selects a provider now renders, binds, admits and completes by the provider's hidden command (`pipePartition.renderCommand()`, `internal/component/command/pipe_partition.go`; the decision and its reason are in `spec-show-rib-4-bgp-commands`, Key Design Decisions, and `docs/architecture/cli/output-and-pipes.md`, "One command for many protocols: protocol providers"). Proven by `TestOSPFRibFastRerouteResolveNamesBackup` (TDD plan), run owed |

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1 to AC-10 hold |
| Correctness | Every field of today's three answers is in the row mapping |
| Naming | `ospf` is the `redistevents` name; `fast-reroute` the one view word |
| Data flow | OSPF reached only through the dispatcher |
| Operator errors | No refusal names a deleted spelling (I-6) |
| Rule: no-layering | I-5: no alias from a deleted spelling |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `ospf` provider | `show-rib-ospf-provider` |
| Deleted spellings | `TestDeletedOSPFRouteSpellings`, `./le cli catalog check` |
| Converted users | `git grep -E 'show ospf (ipv6 )?route'` leaves only the survivors AC-10 lists |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Authorization | The hidden RPC refuses a direct operator call (AC-7); authorization runs on the canonical line (child 2) |
| Input validation | Every `\| limit` value is checked by its kind before it reaches OSPF |

### Failure Routing
| Failure | Route To |
|---------|----------|
| A child 1, 2 or 3 contract does not fit OSPF | Fix in that child; the decision -> DESIGN of the umbrella |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- OSPFv3's IPv4 address family makes `version` a row attribute rather than a provider split.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| One `ospf` provider for OSPFv2 and OSPFv3 | Two providers | One `redistevents` name; families and `version` separate the rows |
| `selected` true on every OSPF row | Mirror Loc-RIB's choice | OSPF's table holds only its SPF-selected paths; cross-protocol selection is bare `show rib`'s answer |
| `age` null | Zero | OSPF keeps no per-route time; a zero would be a silently wrong value |
| `\| fast-reroute` keeps unprotected primaries | Protected rows only | Today's answer shows them as unprotected |
| The provider declares four families: `ipv4/unicast`, `ipv4/multicast`, `ipv6/unicast`, `ipv6/multicast` (derived from `afRangeOrder`, never listed by hand) | `ipv4/unicast` and `ipv6/unicast` only, as the design first wrote | RFC 5838 Section 2.1 assigns OSPFv3 Instance ID ranges to four address families (IPv6 unicast 0-31, IPv6 multicast 32-63, IPv4 unicast 64-95, IPv4 multicast 96-127), each a separate OSPFv3 instance; Ze runs all four (`ze-ospf-conf.yang`) and each installs into its own family (`addressFamily.family`). Declaring two would leave the multicast rows in an answer `\| limit family` cannot select, a silently wrong narrowing. It follows from the RFC, so it is the design's decision, not a question for Thomas |
| Every running OSPFv2 instance answers, each row carrying `attributes.instance-id` | The base instance only, as `show ospf route` did | RFC 6549 defines the OSPFv2 Instance ID "to enable separate OSPFv2 protocol instances on the same interface"; Ze runs them (`instanceManager`), and `show rib ospf` answers the routes OSPF computed, so a non-zero instance's routes are OSPF routes too. Leaving them out would hide routes OSPF offers the Loc-RIB |
| RFC 6549 Section 3.2: an OSPFv2 row's `family` and `table` report where its route is installed, `ipv4/unicast` and `default` for every Instance ID, 1 and 2 included. This names a deviation of the install path, not of this answer: Section 3.2 says Instance ID 1 "corresponds to the separate IPv4 routing table used for the Reverse Path Forwarding (RPF) checking performed on IPv4 multicast traffic" and Instance ID 2 "corresponds to a separate IPv4 routing table used for network management applications", while `engine.installFamily` (`internal/plugins/ospf/multiaf.go`) returns `family.IPv4Unicast` for every OSPFv2 engine, so those instances' routes enter the unicast table. Recorded as gaps `RFC6549-3.2-1` and `RFC6549-3.2-2` (`standards/rfc/short/rfc6549.md`) and as the 2026-12-17 row of `plan/journal/rfc-extension-not-implemented.md`, owned by `plan/post-release/features/spec-ospfv3-views-every-address-family-ospfv2-instances.md`, which fixes the install | Write the family Section 3.2 assigns (`ipv4/multicast` for Instance ID 1, a management table for 2) while the route sits in `ipv4/unicast`; or fix the install path in this child | The row describes the route Ze has, and `\| limit family` and `\| limit table` select what the Loc-RIB and the kernel hold; a family the route is not in would make the narrowing silently wrong. Fixing the install needs a design for the IPv4 multicast RPF table and the in-band management table, which this child does not change (it changes no route installation, Blast Radius), and the install path predates it. Once the owning spec installs each instance into its own table, these rows follow with no change here, because they read the installed family |

## Known Limitations
- Every sender of the deleted spellings converts in this child (AC-10).
- RFC 6549 Section 3.2: OSPFv2 instances with Instance ID 1 or 2 are installed into `ipv4/unicast` and the main table, not the separate multicast RPF and management tables the section names, and `show rib ospf` reports that install as it is (Key Design Decisions). The install path is fixed by `plan/post-release/features/spec-ospfv3-views-every-address-family-ospfv2-instances.md` (gaps `RFC6549-3.2-1`, `RFC6549-3.2-2`).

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
- [ ] Required Reading carries `-> Decision:` / `-> Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1 to AC-10 all demonstrated
- [ ] Story 3 has a working path and a passing test
- [ ] Wiring Test table complete
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/plugins/ospf/`, `./le test unit pkg path ./internal/plugins/fib/kernel/`, `./le test unit pkg path ./internal/le/interoplab/bgp/`, `./le test unit pkg path ./internal/le/test/netlab/`, `./le test unit pkg path ./internal/le/site/terminaldemo/`, `./le test unit pkg path ./internal/le/site/`, `./le test unit pkg path ./internal/test/fixture/`, `./le test unit pkg path ./internal/component/command/registrywalk/`, `./le test ospf`, `./le cli dispatch check`, `./le cli catalog check`, `./le cli grammar`
- [ ] Integration and Documentation checklists answered with evidence
- [ ] Architectural Verification table filled
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features: N-A, no wire-visible change

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit:** `remove plan/release/features/spec-show-rib-7-ospf.md` once closed

---

## Implementation Summary

### What Was Implemented
- **RFC 6549 Section 3.2 gap disclosure** (commit `bc79afd6d1`): recorded gaps `RFC6549-3.2-1` (Instance ID 1 multicast RPF table) and `RFC6549-3.2-2` (Instance ID 2 management table) in `standards/rfc/short/rfc6549.md` and `standards/rfc/extraction/rfc6549.json`, plus the 2026-12-17 journal row in `plan/journal/rfc-extension-not-implemented.md` owned by `plan/post-release/features/spec-ospfv3-views-every-address-family-ospfv2-instances.md`.
- **`ospf` protocol provider of `show rib`** (commit `aae1306530`): added `internal/plugins/ospf/show_rib_provider.go` (`ribProvider`, `ribProviderFamilies`, `showRIBProvider`, `parseRIBProviderQuery`, `ribRouteSources`, `ribProviderAnswer`, `appendRIBRows`, `addRIBBackup`, `ribRouteTypeName`), registered via `command.RegisterProtocolProvider(ribProvider())` in `internal/plugins/ospf/register.go` (`registerOSPF`), declaring protocol `ospf` from `redistevents.ProtocolName(ospfspf.ProtocolID())`, the four canonical families (`ipv4/unicast`, `ipv4/multicast`, `ipv6/unicast`, `ipv6/multicast`) derived from `afRangeOrder`, view `fast-reroute`, and hidden command `show ospf rib` (`ze:hidden true`, `ze-ospf:show-rib` in `internal/plugins/ospf/yang/ze-ospf-cmd.yang`, proxied by `forwardShowRIBProvider` in `internal/plugins/ospf/cmd_show.go`, dispatched in `executeOSPFCommand` in `internal/plugins/ospf/cmd_pipes.go`). Exported `RouteEntry.RIBRouteType` in `internal/plugins/ospf/spf/install.go` so `show rib ospf` and Loc-RIB installation share one OSPF route-type mapping.
- **Deletion of old route commands** (commit `aae1306530`): deleted `show ospf route`, `show ospf route fast-reroute`, and `show ospf ipv6 route` from `cmd_show.go` (proxies, constants, `show ospf route` child boundary), `register.go` (`commandDecls`), `cmd_pipes.go` (`ospfRoutesEnvelope`, `pipeDecls`, `executeOSPFCommand`), `debug_wiring.go`, `instance_snapshots.go`, `yang/ze-ospf-cmd.yang`, `spf/route.go` (`Snapshot`, `FastRerouteSnapshot`, `RouteSnapshotEntry`, `FastRerouteSnapshotEntry`), `spf/computer.go`, and `internal/component/plugin/all/testdata/wire-methods.snapshot`.
- **Tests and fixtures** (commits `aae1306530`, `e78b5dc8b7`): added unit tests in `internal/plugins/ospf/show_rib_provider_test.go` and `show_rib_provider_resolve_test.go`, functional tests `test/ospf/show-rib-ospf-provider.ci` and `test/ospf/show-rib-ospf-provider-forked.ci`, Tab-completion fixture `internal/test/fixture/register_ospf_show_rib_family_completion.go` and shared helper `show_rib_provider_family_completion.go`, and converted every census reader (`internal/plugins/ospf/*_test.go`, `spf/*_test.go`, `yang/cmd_schema_test.go`, `test/ospf/ospf-lfa-show.ci`, `ospf-multiaf-views.ci`, `ospf-route-daemon.ci`, `test/plugin/redistribute-bgp-to-ospf-no-plumbing.ci`, `internal/test/fixture/routing_fixture.go`, `internal/plugins/fib/kernel/backup_report.go`, `internal/le/test/netlab/live_diagnostics.go`, `internal/le/interoplab/bgp/*`, `internal/le/site/terminaldemo/*`, `demos/terminal/*`, `internal/component/command/registrywalk/census_kinds_test.go`).
- **News fragment** (commit `aae1306530`): added `website/changes/fragments/show-rib-7-ospf.md`.

### Bugs Found/Fixed
- Empty OSPF answer initially wrote `"routes": null` instead of `"routes": []`; fixed at the shared producer (`ribrows.RoutesOf`) and proven by `TestOSPFRibSharedLimitKeys` (`internal/plugins/ospf/show_rib_provider_test.go`).
- `show rib ospf | fast-reroute | resolve` omitted `attributes.backup-name` because residual render/bind read `show rib`'s address fields instead of the selected provider's hidden command; fixed in `pipePartition.renderCommand` (`internal/component/command/pipe_partition.go`) and proven by `TestOSPFRibFastRerouteResolveNamesBackup` (`internal/plugins/ospf/show_rib_provider_resolve_test.go`).
- Four `internal/plugins/ospf/spf` tests still called deleted `Computer.Snapshot`; converted to `Computer.Routes` in `aae1306530`.

### Documentation Updates
- `docs/architecture/ospf/ospf-13-cli-diag-interop.md` (commit `aae1306530`): added section "Decision: OSPF routes are the ospf provider of `show rib`" with source anchors `show_rib_provider.go`, `cmd_show.go`, `register.go`, `spf/install.go`.
- `docs/architecture/rib/unified-locrib.md` (commit `aae1306530`): documented provider view extension (`| fast-reroute`) with source anchor `internal/plugins/ospf/show_rib_provider.go -- parseRIBProviderQuery, addRIBBackup`.
- `docs/guide/ospf.md` (commit `aae1306530`): updated Operational Commands and Routes section with source anchor `internal/plugins/ospf/show_rib_provider.go -- ribProvider, appendRIBRows, addRIBBackup`.
- `docs/guide/command-reference.md` and `docs/guide/command-catalogue.md` (commit `e78b5dc8b7`): replaced old OSPF route descriptions with `show rib ospf` and `show rib ospf | fast-reroute` (source anchor `show_rib_provider.go`) and regenerated command catalogue (22 surviving `show ospf*` commands, 0 deleted route entries).
- `docs/comparison.md`, `docs/research/ospf-implementation-guide.md`, `internal/plugins/ospf/README.md`, `test/interop/scenarios/ospf-import-policy-bird/README.md`, `website/use-cases/igp-edge/index.md`, `website/changes/fragments/ospfv3-views-every-address-family.md` (commit `aae1306530`): converted all living references to `show rib ospf`.
- `./bin/le-show-rib/le doc check all` (2026-12-18): every in-repo check passed (YANG/handler contract 574 commands validated, command usage contract, command help shape, source anchors, rules render/round-trip/gate-map/format/digest, discovery indexes, documentation hierarchy, documentation coverage, 3189 digest anchors). Only the two external sibling checkouts (`../wiki/command-catalog.md`, `../gh-pages/data/cli-commands.json`) were blocked by sandbox filesystem permissions.

### Deviations from Plan
- **Four declared families instead of two**: `ribProviderFamilies` declares `ipv4/unicast`, `ipv4/multicast`, `ipv6/unicast`, and `ipv6/multicast` (derived from `afRangeOrder`) rather than unicast-only, matching RFC 5838 Section 2.1 (already recorded in Key Design Decisions).
- **Compiled-in provider registration**: per `pkg/plugin/rpc/protocol_providers.go`, compiled-in plugins register protocol providers in `init()` (`command.RegisterProtocolProvider(ribProvider())`) and send none in Stage 1 (`sdk.Registration.ProtocolProviders` is reserved for external out-of-tree plugins); forked OSPF execution works through the daemon's builtin proxy `ze-ospf:show-rib` forwarding over `Dispatcher.ForwardToPlugin` (proven by `test/ospf/show-rib-ospf-provider-forked.ci`).
- **Shared-file sender conversions landed in `e78b5dc8b7`**: interoplab OSPF checkers (`internal/le/interoplab/bgp/`), terminal demo (`internal/le/site/terminaldemo/`, `demos/terminal/`), `registrywalk/census_kinds_test.go`, `test/plugin/redistribute-bgp-to-ospf-no-plumbing.ci`, and `docs/guide/command-catalogue.md` rode in `e78b5dc8b7` because those shared files also carried BGP conversions.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | A-2 initially anticipated only two families (`ipv4/unicast`, `ipv6/unicast`) | OSPFv3 runs all four RFC 5838 address families (`afRangeOrder`), including multicast | Reading `internal/plugins/ospf/multiaf.go` during design/implementation | Derived `ribProviderFamilies` from `afRangeOrder` so all four canonical families are declared and completable |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| `ospf` protocol provider on `show rib` answering OSPFv2 and OSPFv3 routes in D-3 envelope | Done | `internal/plugins/ospf/show_rib_provider.go` (`ribProvider`, `showRIBProvider`, `ribRouteSources`, `ribProviderAnswer`), `internal/plugins/ospf/register.go` (`registerOSPF`) | Covers all OSPFv2 instances (RFC 6549) and all OSPFv3 AFs (RFC 5838) |
| Canonical families (`ipv4/unicast`, `ipv4/multicast`, `ipv6/unicast`, `ipv6/multicast`) and OSPF attributes | Done | `internal/plugins/ospf/show_rib_provider.go` (`ribProviderFamilies`, `ribRowAttributes`, `appendRIBRows`) | `area`, `origin`, `version`, `instance-id`, optional `tag` under `attributes` |
| `show rib ospf \| fast-reroute` answering every primary next-hop with LFA/TI-LFA backup | Done | `internal/plugins/ospf/show_rib_provider.go` (`parseRIBProviderQuery`, `addRIBBackup`) | Unprotected primaries carry `attributes.protected` false; protected carry `backup`, `backup-class`, `repair-labels` |
| Delete `show ospf route`, `show ospf route fast-reroute`, `show ospf ipv6 route` with no alias/redirect | Done | `internal/plugins/ospf/cmd_show.go`, `register.go`, `cmd_pipes.go`, `yang/ze-ospf-cmd.yang`, `spf/route.go` | Ordinary leftover-word refusal, no replacement named |
| Convert every census reader, sender, demo, test, and doc page | Done | Commits `aae1306530` and `e78b5dc8b7` | `git grep -E 'show ospf (ipv6 )?route'` leaves only the 8 permitted AC-10 survivors |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestOSPFRibRowsCanonicalFamily`, `TestOSPFRibProviderAnswersThroughExecuteCommand` (`show_rib_provider_test.go`), `test/ospf/show-rib-ospf-provider.ci` seq 3-4, 24-28 | Flat per-hop rows, all 14 core keys, `ecmp-paths` count/null, `selected` true, `age`/`distance`/`hidden-reason` null, `table` `default`, `rib import` `route-type` (`external-2`, `nssa-1`), `attributes.tag`, generic pipes |
| AC-2 | Done | `TestOSPFRibFastRerouteRows` (`show_rib_provider_test.go`), `TestOSPFRibFastRerouteResolveNamesBackup` (`show_rib_provider_resolve_test.go`), `test/ospf/ospf-lfa-show.ci`, `test/ospf/show-rib-ospf-provider.ci` seq 5 | LFA, TI-LFA, and unprotected primaries plus `\| resolve` `backup-name` |
| AC-3 | Done | `TestOSPFProtocolProviderDeclared`, `TestOSPFRibRowsCanonicalFamily`, `TestOSPFRibSharedLimitKeys` (`show_rib_provider_test.go`), `test/ospf/show-rib-ospf-provider.ci` seq 6-13, `register_ospf_show_rib_family_completion.go` | All 4 canonical families accepted; `ipv6`/`ipv6-unicast` refused with `ipv6/unicast` fix; `ipv4/flow` refused naming the 4 OSPF families; Tab offers exact 4 families |
| AC-4 | Done | `TestOSPFRibSharedLimitKeys` (`show_rib_provider_test.go`), `test/ospf/show-rib-ospf-provider.ci` seq 14-23 | All shared `\| limit` keys (`longest-match`, `exact`, `covering`, `longer`, `prefix`, `next-hop`, `table default`/`blue`/`nosuch`) and `show rib 10.1.1.1 \| limit protocol ospf` |
| AC-5 | Done | `test/ospf/show-rib-ospf-provider-forked.ci` seq 3-6 | Runs `ospf` with `process separate` (`process-mode: external`) and asserts byte-identical JSON for plain and `\| fast-reroute` |
| AC-6 | Done | `TestDeletedOSPFRouteSpellings` (`show_rib_provider_test.go`), `test/ospf/show-rib-ospf-provider.ci` seq 32-36 | All 4 deleted command forms refused as unknown words naming no replacement; `show ospf` still answers |
| AC-7 | Done | `TestOSPFProtocolProviderDeclared` (`show_rib_provider_test.go`), `TestOSPFCommandSchemaCarriesAddressFamily` (`yang/cmd_schema_test.go`), `test/ospf/show-rib-ospf-provider.ci` seq 29 | `show ospf rib` carries `ze:hidden true` and is refused when typed with `fix: show rib \| limit protocol ospf` |
| AC-8 | Done | `TestOSPFProtocolProviderDeclared` (`show_rib_provider_test.go`), `test/ospf/show-rib-ospf-provider.ci` seq 30-31 | `show rib \| fast-reroute` and `show rib bgp \| fast-reroute` refused naming `ospf` and `fix: show rib ospf \| fast-reroute` |
| AC-9 | Done | `git grep -E 'show ospf (ipv6 )?route'` (2026-12-18), `docs/guide/command-catalogue.md`, `internal/plugins/ospf/cmd_pipes.go` (`refuseOSPFArgs`) | Zero living help, YANG description, refusal, doc, or demo hits outside permitted survivors |
| AC-10 | Done | `git grep -E 'show ospf (ipv6 )?route'` (2026-12-18), commits `aae1306530` and `e78b5dc8b7` | All code senders converted (`fib/kernel`, `interoplab/bgp`, `netlab`, `site/terminaldemo`, `test/fixture`, `registrywalk`); grep returns only the 8 permitted survivors |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestOSPFProtocolProviderDeclared` | Done | `internal/plugins/ospf/show_rib_provider_test.go` | Exact name; green in `aae1306530` |
| `TestOSPFRibRowsCanonicalFamily` | Done | `internal/plugins/ospf/show_rib_provider_test.go` | Exact name; green in `aae1306530` |
| `TestOSPFRibFastRerouteRows` | Done | `internal/plugins/ospf/show_rib_provider_test.go` | Exact name; green in `aae1306530` |
| `TestOSPFRibSharedLimitKeys` | Done | `internal/plugins/ospf/show_rib_provider_test.go` | Exact name; green in `aae1306530` |
| `TestDeletedOSPFRouteSpellings` | Done | `internal/plugins/ospf/show_rib_provider_test.go` | Exact name; green in `aae1306530` |
| `TestOSPFRibFastRerouteResolveNamesBackup` | Done | `internal/plugins/ospf/show_rib_provider_resolve_test.go` | Exact name; green in `aae1306530` |
| `TestOSPFRibProviderAnswersThroughExecuteCommand` | Done | `internal/plugins/ospf/show_rib_provider_test.go` | Extra dispatch coverage added in `aae1306530` |
| `show-rib-ospf-provider` | Done | `test/ospf/show-rib-ospf-provider.ci` | Promoted to `test/ospf/` in `aae1306530` |
| `show-rib-ospf-provider-forked` | Done | `test/ospf/show-rib-ospf-provider-forked.ci` | Promoted to `test/ospf/` in `aae1306530` |
| Converted `ospf-lfa-show`, `ospf-multiaf-views`, `ospf-route-daemon` | Done | `test/ospf/ospf-lfa-show.ci`, `test/ospf/ospf-multiaf-views.ci`, `test/ospf/ospf-route-daemon.ci` | Promoted in `aae1306530`; `redistribute-bgp-to-ospf-no-plumbing.ci` also updated in `e78b5dc8b7` and passed on Linux (`claude`, 1.9s) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/plugins/ospf` (provider, deletion, YANG, SPF, tests) | Done | `aae1306530` (29 files under `internal/plugins/ospf/`) |
| `internal/plugins/fib/kernel/backup_report.go` | Done | `aae1306530`: hint updated to `ze show rib ospf \| fast-reroute` |
| `internal/le/interoplab/bgp/` | Done | `e78b5dc8b7`: `zeShowRIBOSPF`, `ospfFastRerouteRows`, placement & default diagnostics checkers |
| `internal/le/test/netlab/` | Done | `aae1306530`: `live_diagnostics.go`, `live_state_diagnostics_test.go` |
| `internal/le/site/terminaldemo/` and `demos/terminal/` | Done | `e78b5dc8b7`: `cards.json`, `validate_topic_ospf.go`, `show.tape`, transcripts |
| `internal/test/fixture/` | Done | `aae1306530`: `routing_fixture.go`, `register_ospf_show_rib_family_completion.go`, `show_rib_provider_family_completion.go` |
| `internal/component/command/registrywalk/census_kinds_test.go` | Done | `e78b5dc8b7`: deleted `show ospf ipv6 route` census row |
| `standards/rfc/short/rfc6549.md`, `plan/journal/rfc-extension-not-implemented.md` | Done | `bc79afd6d1`: RFC 6549 Section 3.2 gap disclosure |
| `website/changes/fragments/show-rib-7-ospf.md` | Done | `aae1306530`: operator news fragment |

### Audit Summary
- **Total items:** 25 (5 Task requirements, 10 ACs, 10 TDD/functional test items)
- **Done:** 25
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0 (four-family declaration and compiled-in init registration are noted in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| `show rib ospf` / `show rib \| limit protocol ospf` answers OSPFv2 and OSPFv3 routes in D-3 envelope with canonical families and `attributes` | Unit + functional `.ci` | `TestOSPFRibRowsCanonicalFamily`, `TestOSPFRibSharedLimitKeys` (`internal/plugins/ospf/show_rib_provider_test.go`), `test/ospf/show-rib-ospf-provider.ci` seq 3-28, `test/ospf/ospf-multiaf-views.ci`, `test/ospf/ospf-route-daemon.ci`; `test/plugin/redistribute-bgp-to-ospf-no-plumbing.ci` passed on Linux (`claude`, 1.9s) |
| `show rib ospf \| fast-reroute` answers primary next-hops with LFA/TI-LFA backups and works forked | Unit + functional `.ci` | `TestOSPFRibFastRerouteRows`, `TestOSPFRibFastRerouteResolveNamesBackup`, `test/ospf/ospf-lfa-show.ci`, `test/ospf/show-rib-ospf-provider.ci` seq 5/30-31, `test/ospf/show-rib-ospf-provider-forked.ci` seq 3-6 |
| Delete `show ospf route`, `show ospf route fast-reroute`, `show ospf ipv6 route` with ordinary refusal and convert every repository user | Unit + functional `.ci` + repo-wide grep | `TestDeletedOSPFRouteSpellings`, `test/ospf/show-rib-ospf-provider.ci` seq 32-36, `git grep -E 'show ospf (ipv6 )?route'` (2026-12-18) leaving only the 8 permitted AC-10 survivors |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None | Every in-scope item of `spec-show-rib-7-ospf` is implemented. (RFC 6549 Section 3.2 separate multicast-RPF and management install tables were out of scope and predated this child.) | `plan/post-release/features/spec-ospfv3-views-every-address-family-ospfv2-instances.md` (RFC 6549 Section 3.2 install path only) |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/show-rib-7-ospf-f52ea00f-b50d-44eb-98d6-2d1ee3f3ae96.md` |
| `./le spec review check` | `review_gate: OK (38 code files, clean, hashes match tmp/review/show-rib-7-ospf-f52ea00f-b50d-44eb-98d6-2d1ee3f3ae96.md)` |
| Rounds | 1 |
| Reviewer lenses used | Inline `/ze-review` (wiring, functional tests, doc drift, design-documents, removed-behavior, logic, security, allocations, style pass) + `/ze-review-spec` (AC-1..AC-10, TDD plan, changed-wire census, subsystems); `./bin/le-show-rib/le go style check` (`go style: OK`, 12 Go files); `./bin/le-show-rib/le test weakened check base origin/main` (`clean`, 359 test files); `./bin/le-show-rib/le repo check` (0 OSPF issues) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| none | - | 0 BLOCKER, 0 ISSUE, 0 NOTE on commits `bc79afd6d1`, `aae1306530`, and closure files | `internal/plugins/ospf/show_rib_provider.go`, `register.go`, `cmd_show.go`, `cmd_pipes.go`, `yang/ze-ospf-cmd.yang`, `test/ospf/show-rib-ospf-provider*.ci`, `website/changes/fragments/show-rib-7-ospf.md` | - |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/plugins/ospf/show_rib_provider.go` | Yes | `-rw-r--r--@ 1 thomas staff 12198 17 Dec 06:13 internal/plugins/ospf/show_rib_provider.go` |
| `internal/plugins/ospf/show_rib_provider_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 17991 17 Dec 04:46 internal/plugins/ospf/show_rib_provider_test.go` |
| `internal/plugins/ospf/show_rib_provider_resolve_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 3584 17 Dec 06:11 internal/plugins/ospf/show_rib_provider_resolve_test.go` |
| `internal/test/fixture/register_ospf_show_rib_family_completion.go` | Yes | `-rw-r--r--@ 1 thomas staff 948 17 Dec 05:10 internal/test/fixture/register_ospf_show_rib_family_completion.go` |
| `internal/test/fixture/show_rib_provider_family_completion.go` | Yes | `-rw-r--r--@ 1 thomas staff 2292 17 Dec 05:10 internal/test/fixture/show_rib_provider_family_completion.go` |
| `test/ospf/show-rib-ospf-provider.ci` | Yes | `-rw-r--r--@ 1 thomas staff 13265 17 Dec 05:30 test/ospf/show-rib-ospf-provider.ci` |
| `test/ospf/show-rib-ospf-provider-forked.ci` | Yes | `-rw-r--r--@ 1 thomas staff 3464 17 Dec 05:15 test/ospf/show-rib-ospf-provider-forked.ci` |
| `test/ospf/ospf-lfa-show.ci` | Yes | `-rw-r--r--@ 1 thomas staff 1321 17 Dec 12:01 test/ospf/ospf-lfa-show.ci` |
| `test/ospf/ospf-multiaf-views.ci` | Yes | `-rw-r--r--@ 1 thomas staff 2945 17 Dec 12:01 test/ospf/ospf-multiaf-views.ci` |
| `test/ospf/ospf-route-daemon.ci` | Yes | `-rw-r--r--@ 1 thomas staff 1584 17 Dec 12:01 test/ospf/ospf-route-daemon.ci` |
| `website/changes/fragments/show-rib-7-ospf.md` | Yes | `-rw-r--r--@ 1 thomas staff 2121 17 Dec 05:17 website/changes/fragments/show-rib-7-ospf.md` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | D-3 envelope, flat per-hop rows, core keys, `rib import` `route-type`, OSPF `attributes`, `tag`, generic pipes | `appendRIBRows`, `ribRouteTypeName`, `ribProviderAnswer` (`internal/plugins/ospf/show_rib_provider.go`); `TestOSPFRibRowsCanonicalFamily` (`show_rib_provider_test.go`); `test/ospf/show-rib-ospf-provider.ci` seq 3-4 and 24-28 |
| AC-2 | `\| fast-reroute` on every primary next-hop, protected and unprotected, with `backup`, `backup-class`, `repair-labels`, and `\| resolve` `backup-name` | `parseRIBProviderQuery`, `addRIBBackup` (`internal/plugins/ospf/show_rib_provider.go`); `TestOSPFRibFastRerouteRows` (`show_rib_provider_test.go`); `TestOSPFRibFastRerouteResolveNamesBackup` (`show_rib_provider_resolve_test.go`); `test/ospf/ospf-lfa-show.ci` |
| AC-3 | Canonical family narrowing, `ipv6` refusal with `ipv6/unicast` fix, non-OSPF family refusal, exact 4-family Tab completion | `ribProviderFamilies` (`internal/plugins/ospf/show_rib_provider.go`); `TestOSPFProtocolProviderDeclared`, `TestOSPFRibSharedLimitKeys`; `test/ospf/show-rib-ospf-provider.ci` seq 6-13; `showRIBOSPFFamilyCompletion` (`internal/test/fixture/register_ospf_show_rib_family_completion.go`) |
| AC-4 | Shared `\| limit` keys (`longest-match`, `exact`, `covering`, `longer`, `prefix`, `next-hop`, `table`) and `show rib <ip> \| limit protocol ospf` | `ribProviderAnswer` calling `ribrows.Answer` (`show_rib_provider.go`); `TestOSPFRibSharedLimitKeys` (`show_rib_provider_test.go`); `test/ospf/show-rib-ospf-provider.ci` seq 14-23 |
| AC-5 | Forked OSPF answers identical JSON to in-process | `forwardShowRIBProvider` calling `Dispatcher.ForwardToPlugin` (`cmd_show.go`); `test/ospf/show-rib-ospf-provider-forked.ci` seq 3-6 |
| AC-6 | Deleted route spellings get ordinary refusal naming no replacement; other `show ospf*` still answer | `cmd_show.go` (22 surviving commands), `yang/ze-ospf-cmd.yang` (no `route` containers); `TestDeletedOSPFRouteSpellings` (`show_rib_provider_test.go`); `test/ospf/show-rib-ospf-provider.ci` seq 32-36 |
| AC-7 | Hidden `show ospf rib` refused when typed directly, fix `show rib \| limit protocol ospf` | `container rib` with `ze:hidden true` (`yang/ze-ospf-cmd.yang`); `TestOSPFCommandSchemaCarriesAddressFamily` (`yang/cmd_schema_test.go`); `test/ospf/show-rib-ospf-provider.ci` seq 29 |
| AC-8 | `show rib \| fast-reroute` and `show rib bgp \| fast-reroute` refused naming `ospf` | `ribProvider` (`show_rib_provider.go`); `test/ospf/show-rib-ospf-provider.ci` seq 30-31 |
| AC-9 | Living help, YANG descriptions, refusals, docs, demos name no deleted spelling | `git grep -n 'show ospf' docs/guide/command-catalogue.md` (0 route entries); `refuseOSPFArgs` (`cmd_pipes.go`); `git grep -l -E 'show ospf (ipv6 )?route'` (8 files, all permitted survivors) |
| AC-10 | All code senders converted; repo-wide grep leaves only permitted survivors | `git grep -l -E 'show ospf (ipv6 )?route'` returns only `published-command-paths.txt`, `show_rib_provider_test.go`, `ze-ospf-cmd.yang` (2026-11-15 revision), `plan/journal/view-reads-one-instance-of-several.md`, `spec-show-rib-0-umbrella.md`, `spec-show-rib-7-ospf.md`, `show-rib-ospf-provider.ci`, `website/changes/fragments/show-rib-7-ospf.md`; `git grep -n 'show rib ospf'` confirms conversions in `fib/kernel/backup_report.go` (`fibBackupDiagnosticCode`), `interoplab/bgp/check_special.go` (`zeShowRIBOSPF`), `netlab/live_diagnostics.go`, `terminaldemo/validate_topic_ospf.go` (`checkTopicOSPF`), `test/fixture/routing_fixture.go` (`ospfRIBCommand`), and `demos/terminal/` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `show rib ospf`, `show rib ospf \| limit family ipv6/unicast`, `show rib ospf \| fast-reroute`, Tab family completion, hidden RPC refusal, view ownership refusal | `test/ospf/show-rib-ospf-provider.ci` | Yes (read full file; boots `ze start`, exercises SSH CLI seq 2-31 + `ospf/show-rib-ospf-family-completion` fixture) |
| `show ospf route`, `show ospf route fast-reroute`, `show ospf ipv6 route`, `show ospf ipv6 route \| limit address-family ipv6-unicast` | `test/ospf/show-rib-ospf-provider.ci` | Yes (read seq 32-36; asserts exit=1, leftover-word refusal, no `show rib` hint, and `show ospf` still answers) |
| Forked `ospf` plugin (`process separate`) answering `show rib ospf` and `show rib ospf \| fast-reroute` | `test/ospf/show-rib-ospf-provider-forked.ci` | Yes (read full file; verifies `"process-mode":"external"` at seq 3 and exact JSON bytes at seq 4-6) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `commandDecls` (`internal/plugins/ospf/register.go`) declares no `DefaultSelector` on `cmdShowProcess` or `cmdShowIPv6`; `TestDeletedOSPFRouteSpellings` (`show_rib_provider_test.go`) and `test/ospf/show-rib-ospf-provider.ci` seq 32-35 assert ordinary leftover-word refusal |
| A-2 | confirmed | `ribProviderFamilies` (`internal/plugins/ospf/show_rib_provider.go`) derives all four canonical registered families (`ipv4/unicast`, `ipv4/multicast`, `ipv6/unicast`, `ipv6/multicast`) from `family.IPv4Unicast` and `afRangeOrder` (`internal/plugins/ospf/multiaf.go`); `TestOSPFProtocolProviderDeclared` (`show_rib_provider_test.go`) asserts every `afRangeOrder` family is declared |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| 1 & 6 & 13. User guide & route metadata (`docs/guide/ospf.md`) | Read Operational Commands and Routes sections: documents `show rib ospf`, `\| fast-reroute`, all core fields and `attributes`, anchored to `show_rib_provider.go` (commit `aae1306530`) | Yes |
| 2 & 7 & 8 & 14. Config syntax, wire format, plugin SDK, Prometheus metrics (No) | `git show --stat aae1306530 bc79afd6d1` touches no config YANG (`ze-ospf-conf.yang`), wire codec, `pkg/plugin/`, or metric series | Yes |
| 3 & 15. CLI reference & command catalogue (`docs/guide/command-reference.md`, `docs/guide/command-catalogue.md`) | Read OSPF routes block in `command-reference.md` (anchored to `show_rib_provider.go`); `git grep -n 'show ospf' docs/guide/command-catalogue.md` shows 22 surviving commands and 0 deleted route entries | Yes |
| 4. API/RPC (`internal/plugins/ospf/yang/ze-ospf-cmd.yang`) | Read `container rib` under `show > ospf`: carries `ze:hidden true`, `ze:command "ze-ospf:show-rib"`, and operator description; `doc check all` validated all 574 YANG commands | Yes |
| 5. Plugin README (`internal/plugins/ospf/README.md`) | Read Packages section: names `ospf` protocol provider of `show rib` (`show rib ospf` and `\| fast-reroute`) (commit `aae1306530`) | Yes |
| 9. RFC compliance (`standards/rfc/short/rfc6549.md`) | Read Compliance Checklist: `RFC6549-3.2-1` and `RFC6549-3.2-2` recorded as gaps in `bc79afd6d1`; no OSPF protocol wire behavior changed | Yes |
| 10. Test infrastructure (`interoplab/bgp`, `netlab`, `test/fixture`) | Read `check_special.go` (`zeShowRIBOSPF`, `ospfFastRerouteRows`), `routing_fixture.go` (`ospfRIBRows`), `live_diagnostics.go`: only OSPF spellings and row readers converted; no runner change | Yes |
| 11. Comparison table (`docs/comparison.md`) | `git grep -n 'show rib ospf' docs/comparison.md` confirms RFC 5286 row updated to `show rib ospf \| fast-reroute` (commit `aae1306530`) | Yes |
| 12. Internal architecture (`docs/architecture/ospf/ospf-13-cli-diag-interop.md`, `docs/architecture/rib/unified-locrib.md`, `docs/research/ospf-implementation-guide.md`) | Read "Decision: OSPF routes are the ospf provider of `show rib`" in `ospf-13-cli-diag-interop.md` and provider view paragraph in `unified-locrib.md`, anchored to `show_rib_provider.go` (commit `aae1306530`) | Yes |
| 16 & 17. Source anchors & examples (`./bin/le-show-rib/le doc check all`, `website/`) | `doc check all` passed Source anchors and 3189 digest anchors; `website/use-cases/igp-edge/index.md`, `website/changes/fragments/ospfv3-views-every-address-family.md`, `website/changes/fragments/show-rib-7-ospf.md` verified | Yes |
