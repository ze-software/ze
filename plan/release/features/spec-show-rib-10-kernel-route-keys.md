# Spec: show-rib-10-kernel-route-keys

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P2 |
| Subsystem | config-cli |
| Release reason | Rationalising the CLI command tree (one command per subject, one vocabulary for one concept, such as the unified `show rib` and the route keys it shares with `show route`) is release work filed under `plan/release/`: the commands and answers that ship in the first release are the ones Ze then supports, so the tree is settled before it ships (`ai/META-DECISIONS-SITUATIONAL.md`, "Release scope and spec planning"; Thomas 2026-12-14, transcribed: "This work is a rationalisation before release so that we can make sure it is all support the cli once released") |
| RFC gaps | - |
| Depends | - (child 10 of the set runs at any time, `spec-show-rib-0-umbrella` "The split") |
| Phase | 1/1 |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Split from | `spec-show-rib-every-protocol` |
| Updated | 2026-12-18 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is child 10 of the `show-rib` spec set, whose umbrella is `plan/release/features/spec-show-rib-0-umbrella.md`; the set splits `spec-show-rib-every-protocol`, whose design Thomas approved on 2026-12-13. This child delivers one thing: the rows `show route` answers (the OS kernel routing table, served by the `iface` component) name a route's prefix, gateway and egress interface with the keys `prefix`, `next-hop` and `interface`, the core field names every `show rib` row carries (umbrella D-3), in place of today's `destination`, `nexthop` and `device`. `show route` and `show route lookup` stay their own subject, apart from `show rib` and `show fib *`. Under Ruling 2 of the set (no backward compatibility, `docs/architecture/api/commands.md` Design decisions row of 2026-12-13, and Thomas 2026-12-14, transcribed: "spec-cli-retired-command-hint is post release ATM we do not need this feaure for the rib move") the old keys are deleted outright, with no alias key and no period where both are emitted. Under Ruling 3 (Ze has no users, `ai/META-DECISIONS.md` "Ze is pre-release", Thomas 2026-12-14: "ZE IS NOT IN PRODUCTION ... THERE IS NO USERS TO WORRY ABOUT") no reader outside the repository is owed a migration. Every reader of the `show route` row keys the repository carries is converted in this child, in the same work: the iface fixture that `test/plugin/iface-route-protocol-name.ci` and `test/plugin/iface-learned-route-metric.ci` run, and the Looking Glass RFC 8522 kernel-route lines. The rule is `ai/META-DECISIONS.md`, "Ze is pre-release": a change to what Ze does, an output format included, converts in the same work every user of it the repository carries (configs, `.ci` bodies, fixtures, benchmarks, interop scenarios and docs). So the conversion window of umbrella D-6, where a child lands before child 11 converts the senders, does not apply to this child, and `spec-show-rib-11-senders` carries no reader of the `show route` row keys. Converting the Looking Glass reader also fixes a defect it has today: it reads the gateway from `gateway`, a key no producer emits, so its RFC 8522 text lines never show a kernel route's gateway, and on `show route` rows it never shows the interface either.

Widened during implementation (a small fix found in the work, `ai/rules/completion.md`): the offline route table `ze interface routes` prints (the `iface` CLI) headed its columns `DESTINATION NEXTHOP DEVICE`, a second spelling of the same three fields; it now heads them `PREFIX NEXT-HOP INTERFACE`, the `show route` row keys in upper case (AC-6).

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/iface/README.md` - the interface component's design index (management, name resolution, netlink monitor, offload, VLAN QoS maps); none of its pages names the `show route` row keys.
  -> Constraint: `iface` owns the backend-agnostic model (`KernelRoute`); the netlink and VPP backends under `internal/plugins/iface/` fill it, so a change to the model's JSON keys reaches both backends without editing them (`internal/component/iface/README.md`).
- [ ] `ai/doors/system.md`.
  -> Constraint: a command is declared once and reaches every interface (CLI, SSH, web, REST, gRPC, MCP), so the `show route` answer keys are a contract every API client reads ("One schema, one command registry, every interface").
- [ ] `docs/architecture/api/commands.md` - "Design decisions".
  -> Decision: before the first release Ze owes no backward compatibility to its own earlier spellings, so the old keys get no alias (2026-12-13).
  -> Decision: every operational answer uses lists of rows carrying identity fields (2026-12-08); `show route` already answers a `routes` list.
- [ ] `plan/release/features/spec-show-rib-0-umbrella.md` - D-3 (core field names `prefix`, `next-hop`, `interface`), D-6 (senders in another child's subsystems), D-7 (a child that makes a page wrong edits it), I-3, I-5.
  -> Decision: `show route` and `show fib *` stay apart from `show rib` (umbrella "Alternatives set aside").

**Key insights:**
- `show route lookup` already answers `prefix`, `next-hop` and `interface` (both backends build its map with those keys), and uses `destination` for the looked-up address. `show route` rows use `destination` for the route's prefix. After this child one key means one thing across both commands: `destination` is only ever the address a lookup asked about.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/iface/iface.go` - `KernelRoute` is declared here, not in `internal/component/iface/cmd/show_route.go` as the umbrella's Existing Mechanisms row "Kernel route display" says (the coordinator corrects the umbrella). It carries `Destination` (JSON `destination`), `NextHop` (JSON `nexthop`, omitted when empty), `Device` (JSON `device`, omitted when empty), `Protocol`, `Metric`, `Family` (`ipv4`/`ipv6`), `Source` (omitted when empty).
- [ ] `internal/component/iface/cmd/show_route.go` - `init()` declares the row keys twice more besides the JSON tags: `command.RegisterColumns` sets the `show route` column order to `destination`, `nexthop`, `device`, `protocol`, `metric`, `family`, and `command.RegisterAddressFields` names `destination` and `nexthop` as the fields `| resolve` and `| origin` decorate. `handleShowRoute` asks `iface.ListKernelRoutes` for up to `limit+1` rows and answers `{"routes": [KernelRoute...]}`, adding `truncated` and `limit` when it cut the list.
- [ ] `internal/component/command/answer_shape.go` - `RegisterAddressFields` declares which of a command's fields hold an IP address; `| resolve` and `| origin` transform only those field names, so a field missing from the declaration is left undecorated.
- [ ] `docs/guide/command-reference.md` - "show route / show neighbor" says connected routes have an empty `nexthop`.
- [ ] `docs/guide/command-catalogue.md` - generated from `ze help command '|' json`; its `show route` entry lists `destination`, `nexthop` under Address fields and `destination`, `nexthop`, `device`, `protocol`, `metric`, `family` under Column orders.
- [ ] `internal/component/iface/cmd/show_route_lookup.go` - `handleRouteLookup` answers the map `iface.RouteLookup` returns, unchanged.
- [ ] `internal/component/iface/dispatch.go` - `RouteLookup` and `ListKernelRoutes` call the active backend.
- [ ] `internal/plugins/iface/netlink/route_linux.go` - `RouteLookup` builds `destination` (the asked address), `prefix`, `next-hop`, `interface`, `protocol`, `metric`, `table` (read as evidence only; not changed).
- [ ] `internal/plugins/iface/vpp/fib.go` - `RouteLookup` builds the same keys from `routeV2ToKernelRoute` (read as evidence only; not changed).
- [ ] `internal/component/lg/handler_rfc8522.go` - the RFC 8522 `show route` handler asks `show route | limit prefix <cidr>` for a prefix and `show route lookup <ip>` for an address, and in text format renders both through `formatRFC8522KernelRouteLines`. That function reads `dst`, then `prefix`, then `destination` for the prefix, `gateway` for the next hop and `interface` for the device. No producer emits `dst` or `gateway`, so today it never prints a gateway (from `show route` rows or from `show route lookup`), and it prints no interface for a `show route` row, whose key is `device`.
- [ ] `internal/component/lg/rfc8522_handler_test.go` - the dispatcher stub answers `show route | limit prefix ...` and `show route lookup ...` with rows keyed `dst` and `gateway`, a shape no producer emits, so `TestRFC8522MandatoryCommands` passes over a reader that is broken on the real producers. The test carries `RFC requirement:` tags (RFC8522-3.2.1-1).
- [ ] `internal/test/fixture/plugin_fixture_08_iface.go` - `showRoutes08` matches rows on `destination`; `ifaceLearnedRouteMetric08` and `ifaceRouteProtocol08` read `nexthop` and `device`. `ifaceRouteProtocol08` is the fixture `test/plugin/iface-route-protocol-name.ci` runs, and `ifaceLearnedRouteMetric08` the one `test/plugin/iface-learned-route-metric.ci` runs.

**Behavior to preserve:**
- `show route` and `show route lookup` keep their paths, their `| limit prefix` and `| first` operations, and their `routes` envelope with `truncated` and `limit`.
- `protocol`, `metric`, `family` and `source` keep their keys and values; `next-hop` and `interface` stay absent from a row that has none, as `nexthop` and `device` are today.
- `show route lookup` keeps its keys, `destination` included.

**Behavior to change:**
- A `show route` row names its prefix `prefix`, its gateway `next-hop` and its egress interface `interface`; `destination`, `nexthop` and `device` no longer appear in it.
- The `show route` column order becomes `prefix`, `next-hop`, `interface`, `protocol`, `metric`, `family`, and its address fields become `prefix` and `next-hop` (the same two fields as today, renamed), so `| table`, `| resolve` and `| origin` keep working on the renamed rows.
- The iface fixture reads `show route` rows by `prefix`, `next-hop` and `interface`.
- The Looking Glass RFC 8522 kernel-route lines read the prefix from `prefix`, the gateway from `next-hop` and the interface from `interface`, the keys both `show route` and `show route lookup` emit, and no longer read `dst`, `destination` or `gateway`, which no producer emits for a route; a route with a gateway prints ` via <next-hop>`, and a route with an interface prints ` dev <interface>`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Kernel route display | `internal/component/iface/iface.go` `KernelRoute`, `internal/component/iface/cmd/show_route.go` `handleShowRoute` | Emits `destination`, `nexthop`, `device` on `show route` | Replaced in place: the three JSON keys become `prefix`, `next-hop`, `interface`; no alias is kept (I-5) |
| Column order | `command.RegisterColumns`, called from `internal/component/iface/cmd/show_route.go` `init` | Orders `show route` columns `destination`, `nexthop`, `device`, `protocol`, `metric`, `family` | Kept, with its values renamed: `prefix`, `next-hop`, `interface`, `protocol`, `metric`, `family` |
| Address fields | `command.RegisterAddressFields` (`internal/component/command/answer_shape.go`), called from `internal/component/iface/cmd/show_route.go` `init` | Names `destination` and `nexthop` as the fields `\| resolve` and `\| origin` decorate | Kept, with its values renamed: `prefix` and `next-hop` |
| Kernel route lookup | `internal/component/iface/cmd/show_route_lookup.go` `handleRouteLookup`, backend `RouteLookup` | Already emits `prefix`, `next-hop`, `interface` | Does not apply: it is the vocabulary `show route` aligns to |
| Looking Glass kernel-route text | `internal/component/lg/handler_rfc8522.go` `formatRFC8522KernelRouteLines` | Renders `show route` rows and the `show route lookup` answer as RFC 8522 text lines, reading `dst`/`prefix`/`destination`, `gateway`, `interface` | Corrected in place to read the producer keys `prefix`, `next-hop`, `interface` only; the keys no producer emits are dropped, not kept as fallbacks (`ai/rules/no-layering.md`) |
| iface functional fixture | `internal/test/fixture/plugin_fixture_08_iface.go` `showRoutes08` | Reads `show route` rows through the daemon for two `.ci` tests | Converted in place to the new keys |
| Unified route core fields | `spec-show-rib-0-umbrella` D-3 | Names `prefix`, `next-hop`, `interface` as `show rib`'s core row fields | Extended to the kernel table's row keys only; `show route` does not join the `show rib` envelope or its `family` vocabulary |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | The change is to the JSON keys of the dispatched answer, so an in-process and a forked caller read the same keys |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "`ze init` claims every discovered device by default, including the ones" | agrees | No interface configuration, `ze init` or mutation command changes; three keys of the `show route` answer are renamed |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "`ze init --confirm` takes only an explicit answer: `yes`, `y`, `no` or" | agrees | No interface configuration, `ze init` or mutation command changes; three keys of the `show route` answer are renamed |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP" | agrees | No interface configuration, `ze init` or mutation command changes; three keys of the `show route` answer are renamed |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "A commit fails when it configures a feature that programs only the Linux" | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "A configuration that holds such a mismatch is refused at daemon start as" | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state`" | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`:" | agrees | Three keys of the `show route` answer are renamed; no selector or backend name changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "BGP egress next-hop rewriting belongs exclusively in the export filter" | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are" | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`," | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "Every automatic filter-chain member Ze inserts — both built-in BGP engine" | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "Ze always starts. The configuration of one service never makes `ze start`" | agrees | Three keys of the `show route` answer are renamed; no start behaviour changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "The rule of 2026-11-23 above, that a configuration which holds a feature" | agrees | Three keys of the `show route` answer are renamed; no start behaviour changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | Three keys of the `show route` answer are renamed; no start behaviour changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | Three keys of the `show route` answer are renamed; no plugin failure handling changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps" | agrees | Three keys of the `show route` answer are renamed; no plugin failure handling changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "Keep existing plugin failure handling. This supersedes both plugin proposals" | agrees | Plugin failure handling is kept as it is |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`)" | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic" | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "An accepted configuration commit retries every BGP neighbour whose effective" | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "A firewall term's `source-address` and `destination-address` are leaf-lists," | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid" | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Three keys of the `show route` answer are renamed; authorization of `show route` is unchanged |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/iface` | "A BGP prefix-list entry may name an address group (`policy address-group`)" | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "The pipe wins: a command path names the subject and stops; scope, presentation" | agrees | No command path or subcommand is added; `show route` keeps its pipes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "A pipe operation works on the answer of the command before it. It may narrow" | agrees | No pipe operation changes; the generic pipes act on the renamed keys (AC-2) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "When BGP graceful restart is enabled, reserve storage for its restart marker" | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "In `\| text` and `\| table` output, a record holding scalar keys beside a" | agrees | No rendering change; the structured payload keeps its shape with renamed keys |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP" | agrees | No interface mutation command is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay: they" | agrees | No interface mutation command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "Each operational subject owns one rich, logically nested data tree. Its" | agrees | `show route` stays one subject with one answer; no subcommand is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "`\| status` and `\| summary` are standard pipe commands across subjects." | agrees | No pipe is added or renamed; `\| select` and `\| where` act on the renamed keys |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally." | agrees | No rendering change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze. Every" | agrees | `show route` answers a list of rows that carry their identity (`prefix`), unchanged in shape; its declared address fields are renamed with the keys (`prefix`, `next-hop`), so `\| resolve` and `\| origin` keep decorating the same two fields on the row array (AC-5) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "`peer` vs `address` field names across all five `show bgp` peer-row commands:" | agrees | Three keys of the `show route` answer are renamed; no BGP peer row changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "Uniform route payload shape and pipe lookup: every BGP route row," | agrees | Not a BGP route answer; `show route` takes the same core field names (`prefix`, `next-hop`, `interface`) and adds no nesting |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "Every command that has `\| limit` keys declares one default selector: one" | agrees | `show route`'s `\| limit prefix` key and default selector are unchanged |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "When the one word typed after a command names a view that command registers" | agrees | No view or one-word spelling changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "A word left over after a command's declared grammar, and after the view-word" | agrees | No grammar or refusal changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | `show route`'s key types are unchanged; the renamed fields are answer keys, not `\| limit` keys |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family as its type" | agrees | `show route` keeps its own `family` answer value and adds no `\| limit family` key |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "Before the first release Ze owes no backward compatibility to its own earlier" | agrees | The old keys are deleted with no alias, and no message, help or doc names them |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "A command may not register a view (a pipe operation or a pipe alias of" | agrees | No view or child command is registered |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "A configured object whose name is the word of a child command, below a" | agrees | No child command word changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "The one word typed after `show bgp rib` is an IP form and only an IP form," | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "`\| limit` is pre-processing: it narrows the command's own data, in the" | agrees | `\| limit prefix` on `show route` still narrows in the handler; `\| where` filters the renamed keys |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "The BGP peers are their own subject, `show bgp peer`, singular as every" | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "`show bgp peer` answers the peer rows themselves, a list, not the overview" | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "`show bgp \| summary` answers the BGP summary as the summary command of" | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "In `\| text` and `\| table`, the state cell of each peer of `show bgp \| summary`" | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "A transition row of `show bgp peer \| history` names the configured peer" | agrees | Three keys of the `show route` answer are renamed; nothing this row governs changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/iface` | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected (`kebab-case`)" | agrees | `show route` keys are lowercase kebab-case (`prefix`, `next-hop`, `interface`); commit `644878dd6e` aligned `writeRouteTable` (`internal/component/iface/cli/routes.go`) to print lowercase `prefix next-hop interface protocol metric family` directly |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/iface` | "Every engine operation names the message it carries or `none` with a reason," | agrees | No engine operation changes; `show route` keeps its path and dispatch |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/iface` | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints" | agrees | No event delivery changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/iface` | "At boot, a plugin that only an optional dependency edge loads (one the" | agrees | No plugin boot handling changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/iface` | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess`" | agrees | No grant changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "we should use/store the hash of the yang we pre-compiled and check against" | agrees | No YANG or configuration change; three keys of an operational answer are renamed |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "A fresh download generates the built-in YANG cache on its first build." | agrees | No YANG or configuration change; three keys of an operational answer are renamed |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The interactive CLI and config editor follow shell key conventions: Ctrl+C" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The settings a client gives feature X (the BFD timers or the BFD profile" | agrees | No YANG or configuration change; three keys of an operational answer are renamed |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together" | agrees | No YANG or configuration change; three keys of an operational answer are renamed |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes: Standardize" | agrees | No YANG or configuration change; three keys of an operational answer are renamed |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "A session editor (SSH, attached console) offers adoption when it opens:" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The adoption offer is by identity (account and origin). It does not check" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Adopting requires the `config set` permission, the one typing the same" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Only the sessions of the same user and the same origin are offered for" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The config editor's session verbs are verb first: `show sessions` lists" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The allow and deny source lists of a service are checked by the service" | agrees | No service source-list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "WireGuard, whose socket the kernel holds, offers the same allow and deny" | agrees | No WireGuard or firewall change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "`policy { address-group <name> }` is Ze's one named list of addresses and" | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Refuse the commit: a deny, drop or reject rule that names an empty address" | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "One keyword, `none`, may stand alone in any address list and means nobody:" | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "A deny, drop or reject rule whose own address list is the literal `[ none ]`" | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The row above that begins "One keyword, `none`" is superseded where it" | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Every named definition a config references by `@name` lives under `policy`," | agrees | No named definition change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "An address group names each source of its members by the form of its entries:" | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "A list may name a defined empty group alongside other members." | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group`" | agrees | No policy group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "A nonempty group with no address of the table’s family is refused even" | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | No service source-list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Equal-length matches on both service lists deny access. This applies to" | agrees | No service source-list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "A management access change that would lock out the committing session requires" | agrees | No management access change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | No startup pruning change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Investigate chained set lookups and XFRM marks before setting any expansion" | agrees | No IPsec policy change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "An address group has at most one membership source among `cidr`, `dns`," | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit:" | agrees | No address-group change |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/iface` | "With no daemon running, a command that parses a config starts each declared" | agrees | No config parsing or validation path changes |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/iface` | "A reload that changes the certificate a serving hub's managed listener" | agrees | No listener or certificate change |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/iface` | "Thomas chose “Allow first provisioning and later edits from the device’s" | agrees | No fleet configuration change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze refuses to run VPP unmanaged. When VPP is external, the operator accepts" | agrees | No VPP lifecycle change; the VPP backend fills the same `KernelRoute` model and is not edited |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze knows how to manage and restart an external VPP: through a systemd unit," | agrees | No VPP lifecycle change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "After a failure, when the VPP process is alive, forwarding continued, and" | agrees | No VPP lifecycle change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "When VPP could have crashed or stopped forwarding, Ze reflects it in its" | agrees | No VPP lifecycle change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "One timer: the alive test and the loss declaration use the same time, and" | agrees | No VPP lifecycle change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "As soon as a loss is declared, Ze makes sure the process is terminal (kill" | agrees | No VPP lifecycle change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | ""Recovered" has exactly two forms. (1) Inside the single timer Ze reconnects" | agrees | No VPP lifecycle change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Blackholing during the restart is accepted. Routes are withdrawn (VPP-backed" | agrees | No VPP lifecycle change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "systemd configuration: Ze cannot be sure that an OS update will not change" | agrees | No VPP lifecycle change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Two limits. The alive test and the loss declaration use the same time:" | agrees | No VPP lifecycle change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Form (1) adopts on the presence of data ("We should take the presence of" | agrees | No VPP lifecycle change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A recovery deadline and a crash-loop limit (N restarts inside a window)" | agrees | No VPP lifecycle change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "After a withdrawal Ze keeps retrying recovery with a growing backoff. When" | agrees | No VPP lifecycle change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "The VPP loss itself triggers no withdrawal: no VPP-backed interface goes" | agrees | No VPP lifecycle change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A process on VPP's API socket whose pidfd does not resolve to the configured" | agrees | No VPP lifecycle change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze's own VPP build is always installed with Ze: no installation of Ze is" | agrees | No VPP packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze starts only its own VPP, the one installed with Ze. When Ze finds no" | agrees | No VPP packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Every Ze patch is ported to VPP version 26, and that one version is used" | agrees | No VPP packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Every appliance image carries Ze's VPP, test images included, by one path" | agrees | No VPP packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "The DEB "built the usual Debian way" of the row "Ze's own VPP build is" | agrees | No packaging change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "VPP is post-release. The first release ships the Linux kernel data plane" | agrees | No VPP work; the change is the same on both backends because it is in the shared model, and this child presents nothing about VPP |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/iface` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an" | agrees | No BGP UPDATE building change |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/iface` | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session" | agrees | No BGP UPDATE building change |
| `docs/features/dns-resolver.md` | Design decisions | `internal/component/iface` | "Ze itself never reads or uses `resolv.conf` on any platform: it obtains" | agrees | No DNS resolver change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` | "No default: refuse to start Looking Glass unless auth-mode (open," | agrees | Looking Glass authentication, TLS and listeners are unchanged; only the keys its RFC 8522 text lines read change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` | "Login form + session cookie (matching the web UI), plus header" | agrees | Looking Glass authentication is unchanged |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` | "Gate the JSON API under the same per-user authentication as HTML" | agrees | Looking Glass authentication is unchanged |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` | "Enforce each authenticated user's RBAC profile against the underlying" | agrees | The RFC 8522 handler still dispatches `show route` and `show route lookup` under the user's identity; only how it renders their answer changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` | "A browser that presents no credential to the web UI, or to a" | agrees | Looking Glass authentication is unchanged |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` | "The shared-secret authentication mode, and the leaf that holds" | agrees | No auth mode or leaf changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` | "The looking glass is a public service that needs neither TLS" | agrees | No TLS or authentication change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/lg` | "The RFC 8522 API follows the same rule as the rest of the looking" | agrees | The RFC 8522 API keeps its transport rule; only its kernel-route text lines change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "modifies an existing config line (such as inserting automatic members into a `filters [ ... ];` list)" | agrees | No bus, participant, gNMI or config-session change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Everything on the bus is a participant named by its configuration" | agrees | No bus, participant, gNMI or config-session change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A `send > to` list written on a participant replaces the destinations" | agrees | No bus, participant, gNMI or config-session change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A `receive > from` list limits who may address a participant." | agrees | No bus, participant, gNMI or config-session change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A send and a receive allow-list of message names (`send > allow`," | agrees | No bus, participant, gNMI or config-session change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "What is written on the participant and what is written in the" | agrees | No bus, participant, gNMI or config-session change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The bus does not arbitrate between participants: no exclusive-role" | agrees | No bus, participant, gNMI or config-session change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "One display shows every registered default beside what the operator" | agrees | No bus, participant, gNMI or config-session change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only," | agrees | No bus, participant, gNMI or config-session change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Route distribution that is not normal BGP distribution is controlled" | agrees | No bus, participant, gNMI or config-session change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "An origin NLRI that carries an explicit `path-information` (Path" | agrees | No bus, participant, gNMI or config-session change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The dissemination role graph is compiled once per input generation" | agrees | No bus, participant, gNMI or config-session change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "An API config session (REST, gRPC, gNMI) commits its recorded" | agrees | No bus, participant, gNMI or config-session change |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | derived | "The RIB owes no order between different prefixes it sends together:" | agrees | The `show route` keys and their readers change; nothing this row governs changes |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | derived | "Record the exact count, latest reason and time for each peer" | agrees | The `show route` keys and their readers change; nothing this row governs changes |
| `docs/architecture/resolve.md` | Design decisions | derived | "Ze itself never reads or uses `resolv.conf` on any platform:" | agrees | No DNS resolver change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "The looking glass may serve plain HTTP, because what it publishes" | agrees | No listener or TLS change; only the RFC 8522 kernel-route text lines change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "The web and looking glass use the shared `listenerTLSMaterial`" | agrees | No certificate selection change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "A certificate that cannot be presented never stops ze from starting." | agrees | No certificate or start behaviour change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/`" | agrees | The RFC 8522 API keeps its transport rule; only its kernel-route text lines change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Start interfaces first, then configured SSH independently of" | agrees | No startup or apply order change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Start eligible routing protocols in ascending order of configured" | agrees | No startup or apply order change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Start configured SSH without waiting for VPP firewall programming." | agrees | No startup or apply order change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Stagger eligible routing protocol starts by one second, starting" | agrees | No startup or apply order change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "The three ordering decisions of 2026-12-13 govern configuration" | agrees | No startup or apply order change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Order BGP in the routing configuration apply sequence by `rib distance ebgp`" | agrees | No startup or apply order change |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived | "For a declared device that has never connected, Thomas chose" | agrees | No fleet alarm change |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | derived | "When Ze does not believe the host has enough resources for VPP" | agrees | No VPP change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Static policy groups hold values without per-entry expiry. This" | agrees | No firewall or policy group change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "All firewall tables referencing a dynamic policy group share" | agrees | No firewall or policy group change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Refresh the shared expiry of a learned address on each successful" | agrees | No firewall or policy group change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "The 2026-12-13 cross-table row above is narrowed under the Linux" | agrees | No firewall or policy group change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Preserve learned `dynamic` group entries and remaining timeouts" | agrees | No firewall or policy group change |
| `docs/architecture/address-group-owner.md` | Design decisions | derived | "Replace `firewall domain-group` with an address group: a list" | agrees | No address-group change |
| `docs/architecture/address-group-owner.md` | Design decisions | derived | "Move the bounded change log for sourced address groups from `<config-dir>/firewall-domain-group.dns.jsonl`" | agrees | No address-group change |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Each Docker interop suite and scenario checks only the kernel" | agrees | No interop scenario changes; the fixture change is to a functional `.ci` fixture |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison when the first route" | agrees | No interop scenario changes |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race in spec #4. Thomas" | agrees | No interop scenario changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "A peer with `rib from disable` answers a route refresh the way" | agrees | No ExaBGP bridge change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "Use the 5.0 format for API 4 neighbor inspection." | agrees | No ExaBGP bridge change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper;" | agrees | No ExaBGP bridge change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "The routes of a migrated ExaBGP script skip the RIB, and the" | agrees | No ExaBGP bridge change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`)" | agrees | No ExaBGP bridge change |
| `docs/architecture/meta/role.md` | Design decisions | derived | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet" | agrees | No BGP role change |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "Configuration restore uses the active saved filter records in" | agrees | No storage or restore change |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "During a live configuration restore, stage the selected configuration" | agrees | No storage or restore change |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "Keep the BGP graceful-restart marker beside the database: a private" | agrees | No storage or restore change |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Graceful Restart and Long-Lived Graceful Restart use symmetric" | agrees | No graceful-restart change |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Preserve LLGR_STALE on every further advertisement of a route" | agrees | No graceful-restart change |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Toward an IBGP neighbour without LLGR whose `send-community`" | agrees | No graceful-restart change |
| `docs/architecture/route-selection.md` | Design decisions | derived | "The BGP RIB resolves next hops against directly connected networks" | agrees | No route selection change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in" | agrees | No BGP reaction change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "Interface and neighbor change re-advertisement runs the first" | agrees | No BGP reaction change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "The unit of an interface or neighbor change re-advertisement" | agrees | No BGP reaction change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "A peer's link scope is published by the watch fan-out, the configuration" | agrees | No BGP reaction change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "The short form at the edge of the tree is a screen display only." | agrees | No config syntax or printer change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A list the printer groups into one multi-entry block prints its" | agrees | No config syntax or printer change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A validation hint whose line is the line that opens a context" | agrees | No config syntax or printer change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A deactivated list entry never shares its key with another entry" | agrees | No config syntax or printer change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "`ze config edit -f` refuses a config name the folder's store" | agrees | No config editor change |
| `docs/contributing/running-commands.md` | Design decisions | derived | "Every Go command le starts, a test run included, keeps its temp" | agrees | No tooling change |
| `docs/contributing/running-commands.md` | Design decisions | derived | "The age floor below which the store trim and `./le scratch clean`" | agrees | No tooling change |
| `docs/architecture/config/system-update.md` | Design decisions | derived | "A Ze release is named YY.WW.DR: the two-digit ISO 8601 week-numbering" | agrees | No release naming change |
| `docs/architecture/config/system-update.md` | Design decisions | derived | "R in YY.WW.DR is the build's number within its UTC day," | agrees | No release naming change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "D-1, a VPP API loss with the process alive, is resolved by the" | agrees | No PPPoE or VPP change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "When Ze adopts the VPP, retained owners are read back by exact" | agrees | No PPPoE or VPP change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "Adoption happens only inside the single VPP loss timer: a reconnect" | agrees | No PPPoE or VPP change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "D-1 (a VPP API loss with the process alive) resolves on the VPP" | agrees | No PPPoE or VPP change |
| `docs/architecture/appliance/self-update.md` | Design decisions | derived | "The automatic update is for Linux only. The appliance is immutable" | agrees | No update change |
| `docs/architecture/cli/command-completion.md` | Design decisions | derived | "that declares a value check completes its value from that declaration" | agrees | No completion change; the renamed fields are answer keys, not `\| limit` keys |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | derived | "The RIB code the reactor code are based on the same commit compile" | agrees | No Loc-RIB or reactor family decoding change; only `show route` row keys and their readers change |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An operator line `show route`, `show route | limit prefix <cidr>`, or `show route | first <n>` on any command surface (CLI, SSH, web, REST, MCP), entering the daemon dispatcher.

### Transformation Path
1. The dispatcher runs `handleShowRoute` in `iface/cmd`.
2. `iface.ListKernelRoutes` asks the active backend (netlink or VPP) for `KernelRoute` rows.
3. The handler wraps the rows in `{"routes": [...]}`, and the response is serialized with the `KernelRoute` JSON keys, now `prefix`, `next-hop`, `interface`.
4. Generic pipes (`| where`, `| select`, `| sort`, `| json`) see the renamed keys.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine -> operator surface | The `show route` response JSON | Yes |

### Changed-Wire Census

**Search evidence:** On 2026-12-14, searched `test`, `docs`, `internal`, `cmd`, `demos` and `website/content` for files naming `show route` that also name `"destination"`, `"nexthop"` or `"device"`, and for `where`/`select`/`sort`/`hide` over `destination`, `nexthop` or `device`. Positive control: `internal/component/iface/cmd/show_route.go`. Readers found: `internal/test/fixture/plugin_fixture_08_iface.go`, `internal/component/lg/handler_rfc8522.go`; no `.ci` body and no doc reads the old keys (the `.ci` files that run `show route` delegate their assertions to the fixture); `internal/component/web/page_ip_routes.go` reads the Go fields, not the JSON keys.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `show route` row keys (`KernelRoute`) | writer | `internal/component/iface/iface.go` `KernelRoute`, `internal/component/iface/cmd/show_route.go` `handleShowRoute` | Emits `destination`, `nexthop`, `device` | Renamed to `prefix`, `next-hop`, `interface` (this child) |
| `show route` row keys (`KernelRoute`) | writer | `internal/component/iface/cmd/show_route.go` `init`: `command.RegisterColumns` | Column order `destination`, `nexthop`, `device`, `protocol`, `metric`, `family` | Renamed to `prefix`, `next-hop`, `interface`, `protocol`, `metric`, `family` (this child) |
| `show route` row keys (`KernelRoute`) | writer | `internal/component/iface/cmd/show_route.go` `init`: `command.RegisterAddressFields` | Address fields `destination`, `nexthop` | Renamed to `prefix`, `next-hop` (this child) |
| `show route` row keys (`KernelRoute`) | reader | `\| resolve`, `\| origin` and `\| table` in `internal/component/command`, through the two registrations above | Decorate and order by the declared names | No code change; they follow the renamed declarations (AC-5) |
| `show route` row keys (`KernelRoute`) | reader | `docs/guide/command-reference.md` "show route / show neighbor" | Says connected routes have an empty `nexthop` | Reworded to `next-hop` (this child) |
| `show route` row keys (`KernelRoute`) | reader | `docs/guide/command-catalogue.md` `show route` entry (generated from `ze help command '\|' json`) | Lists the old keys under Address fields and Column orders | Regenerated by its generator after the registrations change, never hand-edited (this child) |
| `show route` row keys (`KernelRoute`) | reader | The `show route` tests under `internal/component/iface/cmd` | Assert the row keys | Converted in this child |
| `show route` row keys (`KernelRoute`) | reader | `internal/test/fixture/plugin_fixture_08_iface.go` `showRoutes08`, `ifaceLearnedRouteMetric08`, `ifaceRouteProtocol08`, run by `test/plugin/iface-route-protocol-name.ci` and `test/plugin/iface-learned-route-metric.ci` | Read `destination`, `nexthop`, `device` | Converted in this child, in the same work (`ai/META-DECISIONS.md` "Ze is pre-release"); both `.ci` stay green |
| `show route` row keys (`KernelRoute`) | reader | `internal/component/lg/handler_rfc8522.go` `formatRFC8522KernelRouteLines` | Reads `dst`/`prefix`/`destination`, `gateway`, `interface` | Converted in this child: reads `prefix`, `next-hop`, `interface` only |
| `show route` row keys (`KernelRoute`) | reader | `internal/component/lg/rfc8522_handler_test.go` dispatcher stub | Answers with `dst`, `gateway`, `interface` | Converted in this child to the keys the producers emit |
| `show route` row keys (`KernelRoute`) | reader | API clients and operators outside the repository | None exist (Ruling 3) | No migration owed |

### Integration Points
- The row keys are declared in three places, all in `internal/component/iface`, and all three change together: the `iface.KernelRoute` JSON tags (the answer), `command.RegisterColumns` for `show route` (the `| table` column order), and `command.RegisterAddressFields` for `show route` (the fields `| resolve` and `| origin` decorate).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Same handler and backend path; only the serialized key names change |
| No unintended coupling (components stay isolated) | Yes | No new import; the Go field names stay, so neither backend nor the web page changes |
| No duplicated functionality (extends existing, does not recreate) | Yes | The keys are renamed where they are declared today (the JSON tags, the column order and the address fields of `show route`); no new declaration is added, and the three stay in the one `init()` and type of `iface` |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Operator command answer only |
| Registration over hardcoding, outbound (`ai/rules/plugins.md`) | N-A | No new command, view or handler |
| Registration over hardcoding, inbound (`ai/rules/principles.md`) | N-A | No list learns a new name |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | No reader outside the census reads the old keys | Census search above | A reader would silently miss the prefix, gateway or interface | `git grep` for the old keys next to `show route` at implementation | confirmed 2026-12-16: `git grep` over every tracked file naming `show route` with `destination`, `nexthop` or `device` found the census readers only; `internal/component/support/support.go` `collectRoutes` serializes the same `KernelRoute` (its keys follow the tags, no reader of them in the tree), `internal/test/fixture/misc_fixture_observers.go` reads `show route lookup` (unchanged), and `internal/component/web/page_ip_routes.go` reads the Go fields |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A reader of the old keys is missed and reads nothing | A `.ci` or LG test red on a missing field | Every reader in the census is converted here; A-1's `git grep` at implementation. Evidence 2026-12-16: the iface fixture (`showRoutes08`, `ifaceLearnedRouteMetric08`, `ifaceRouteProtocol08`) now reads `prefix`, `next-hop`, `interface`; a second `git grep` over every tracked non-history file naming `show route` (Go, `.ci` bodies, fixtures, docs, website, demos) found no other reader of `destination`, `nexthop` or `device` on a `show route` row: the `dst`/`gateway` structs in `internal/le/interoplab/bgp/check_fib_depth.go` decode iproute2's `ip -j route`, and `internal/component/iface/cli/routes.go` and `internal/component/web/page_ip_routes.go` read the Go fields. Closed 2026-12-18: re-grepped at closure (`49e91a52bb`), zero remaining readers, and both `test/plugin/iface-route-protocol-name.ci` (5.2s) and `test/plugin/iface-learned-route-metric.ci` (4.9s) passed in QEMU on `claude` |
| R-2 | Changing the stub of an RFC-tagged LG test lowers what it proves | `./le rfc check` refuses a stale record | The new stub keys are the producers' keys, so the test proves more; the change goes to `ze-test-judge`, and the discrimination record is re-taken with `./le rfc record` by the main thread. Closed 2026-12-16 (`9d0e80c1f6`): `rfc8522MockDispatch` (`internal/component/lg/rfc8522_handler_test.go`) answers producer keys `prefix`, `next-hop`, `interface`; `ze-test-judge` approved via `RFC-approved:` trailer in `9d0e80c1f6`; `standards/rfc/discrimination/rfc8522/RFC8522-3.2.1-1.json` re-taken for both polarities (`./le rfc check` owed to main thread before commit) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Operators and tools reading `show route` JSON, the Looking Glass kernel route lines, the iface fixture |
| How is it reverted? | Revert the commit; no stored state changes |
| Who else touches this path? | No other child of the set: `spec-show-rib-11-senders` carries no reader of the `show route` row keys |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| `show route` dispatched in the handler | -> | `KernelRoute` keys | `TestShowRouteKernelRouteKeys` |
| `show route \| limit prefix` from a bus plugin against a running daemon and a real kernel route | -> | `handleShowRoute` -> netlink backend -> `KernelRoute` keys | `test/plugin/iface-route-protocol-name.ci`, `test/plugin/iface-learned-route-metric.ci` |
| `GET /.well-known/looking-glass/v1/show/route/<cidr>` and `/<ip>` in text format | -> | RFC 8522 handler -> `show route` / `show route lookup` -> `formatRFC8522KernelRouteLines` | `TestRFC8522KernelRouteLinesReadProducerKeys` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `show route` with a gatewayed route and a connected route | Each row carries `prefix`, `protocol`, `metric`, `family`; the gatewayed row carries `next-hop` and `interface`; no row carries `destination`, `nexthop` or `device`; `show route` / `show route lookup` and `show fib *` remain separate commands | None |
| AC-2 | `show route \| select prefix next-hop interface` and `show route \| where interface == <dev>` | The generic pipes act on the new keys | None |
| AC-3 | The iface fixture (`showRoutes08`, `ifaceLearnedRouteMetric08`, `ifaceRouteProtocol08`) reads `show route` rows | It matches rows on `prefix` and reads `next-hop` and `interface`; `test/plugin/iface-route-protocol-name.ci` and `test/plugin/iface-learned-route-metric.ci` stay green; no fixture reads `destination`, `nexthop` or `device` from a `show route` row | None |
| AC-4 | The RFC 8522 `show route` API in text format, for a prefix (`show route` rows) and for an address (`show route lookup`), answered by the keys the producers emit, with a gateway and an interface | Each line prints the prefix, ` via <next-hop>` and ` dev <interface>`; the test fails against the old reader, which reads `gateway` and so prints no ` via` (and, on a `show route` row keyed `device`, no ` dev`); the reader reads no `dst`, `destination` or `gateway` | None |
| AC-5 | `show route \| resolve`, `show route \| origin` and `show route \| table` | `\| resolve` and `\| origin` decorate `prefix` and `next-hop` and no other field; `\| table` orders the columns `prefix`, `next-hop`, `interface`, `protocol`, `metric`, `family`; the generated `docs/guide/command-catalogue.md` lists those names under Address fields and Column orders | None |
| AC-6 | `ze interface routes` prints the offline route table for a gatewayed route and a connected route | The header reads `PREFIX NEXT-HOP INTERFACE PROTOCOL METRIC FAMILY` and names no `DESTINATION`, `NEXTHOP` or `DEVICE`; the gatewayed row prints its prefix, gateway and interface under those columns; the connected row prints `-` under `NEXT-HOP` | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Reads the kernel table with the same field names `show rib` uses | `show route` -> `handleShowRoute` -> `KernelRoute` rows | `test/plugin/iface-route-protocol-name.ci` |
| 2 | Asks the Looking Glass RFC 8522 API for a route in text format and sees its gateway and interface | RFC 8522 handler -> `show route` / `show route lookup` -> `formatRFC8522KernelRouteLines` | `TestRFC8522KernelRouteLinesReadProducerKeys` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestShowRouteKernelRouteKeys` | AC-1, AC-2: `show route` emits `prefix`, `next-hop`, `interface` and none of the old keys; pipes act on the new keys | PASS (`49e91a52bb`, Linux `claude`) |
| `TestShowRouteDeclaredColumnsAndAddressFields` | AC-5: `show route \| resolve` and `\| origin` decorate `prefix` and `next-hop`; `\| table` orders `prefix`, `next-hop`, `interface`, `protocol`, `metric`, `family` | PASS (`49e91a52bb`, Linux `claude`) |
| `TestRouteTableNamesTheShowRouteKeys` (in `internal/component/iface/cli`) | AC-6: the offline `ze interface routes` table heads its columns `prefix`, `next-hop`, `interface`, `protocol`, `metric`, `family` (lowercased from `PREFIX`... by `644878dd6e` per 2026-12-17 decision) and fills them from the route | PASS (`49e91a52bb`, Linux `claude`) |
| `TestRFC8522KernelRouteLinesReadProducerKeys` (in `internal/component/lg`) | AC-4: through the RFC 8522 handler, a `show route` row and a `show route lookup` answer keyed as the producers emit them render ` via <next-hop>` and ` dev <interface>`; red against the current reader | PASS (`49e91a52bb`, Linux `claude`) |
| `TestRFC8522MandatoryCommands` (existing, RFC-tagged) | AC-4: its dispatcher stub answers with the producers' keys in place of `dst` and `gateway`; its assertions on the prefix and gateway stay (judged by `ze-test-judge`, record re-taken) | PASS (`49e91a52bb`, Linux `claude`) |

### Boundary Tests (numeric inputs)
N-A: no numeric input is added or changed.

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `iface-route-protocol-name` | `test/plugin/` | AC-1, AC-3, story 1: the daemon answers `show route \| limit prefix` over a real kernel route; its fixture reads `prefix`, `next-hop` and `interface` | PASS (5.2s, QEMU on `claude` at `49e91a52bb`) |
| `iface-learned-route-metric` | `test/plugin/` | AC-3: the same fixture file reads the static and learned routes by `prefix` and `next-hop` | PASS (4.9s, QEMU on `claude` at `49e91a52bb`) |

### Interop Tests (Scope: protocol)
N-A: no wire-visible protocol behavior changes.

## Subsystems changed
- `internal/component/iface` - rename the `KernelRoute` JSON keys on `show route` to `prefix`, `next-hop`, `interface`
- `internal/test/fixture` - the iface fixture reads the `show route` rows by the new keys
- `internal/component/lg` - the RFC 8522 kernel-route lines read the gateway and interface from `next-hop` and `interface`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No command added or removed |
| YANG validation constraints | N-A | No config change |
| YANG custom validators | N-A | No config change |
| CLI commands/flags | Yes | `show route` answer keys change |
| CLI grammar (keyword before value) | N-A | No grammar change |
| Editor autocomplete | N-A | No completion change |
| Functional test for new RPC/API | N-A | No new RPC; the existing `.ci` covers the changed answer |
| Pipe completeness | Yes | AC-2 |
| Env var registration | N-A | None |
| Doctor check for runtime dependencies | N-A | None |
| Doctor code per problem class | N-A | None |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Same feature, renamed keys |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` "show route / show neighbor" (connected routes have an empty `next-hop`, today `nexthop`); `docs/guide/command-catalogue.md` regenerated from `ze help command '\|' json` (Address fields and Column orders of `show route`), never hand-edited |
| 4 | API/RPC added/changed? | Yes | Any page showing `show route` JSON, found by `git grep` at implementation |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | No | `docs/guide/looking-glass.md` names the RFC 8522 `show/route` endpoint and the commands it queries, and shows no output keys or text lines, so it stays correct |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | No | None |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | No | None |
| 11 | Affects daemon comparison? | No | None |
| 12 | Internal architecture changed? | No | None |
| 13 | Route metadata keys added/changed? | Yes | The `KernelRoute` doc comment, and any page naming the `show route` keys |
| 14 | Prometheus counters/metrics changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived at implementation with `./le spec citation anchors spec plan/release/features/spec-show-rib-10-kernel-route-keys.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Convert every example naming the old keys |

## Design presentation

### What changes

`show route` rows name the prefix, gateway and egress interface with the keys `show rib` rows and `show route lookup` already use: `prefix`, `next-hop`, `interface`. The old keys are deleted with no alias.

### Before and after

| Operator intent | Before | After |
|-----------------|--------|-------|
| Kernel route prefix, gateway, interface in `show route` JSON | `destination`, `nexthop`, `device` | `prefix`, `next-hop`, `interface` |

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Merge `show route` into `show rib` | Control-plane RIB, OS kernel table and dataplane FIB are distinct layers (umbrella) |
| Emit both old and new keys for a while | Ruling 2 and `ai/rules/no-layering.md` |
| Rename the Go fields of `KernelRoute` too | The JSON key is the contract; renaming the fields changes both backends and the web page, outside this child's subsystem, and changes no answer |
| Move `family` to canonical `ipv4/unicast` as `show rib` does | The kernel table holds no SAFI, so the canonical family names nothing the kernel knows; the original AC-13 renames three keys only |

### Documents departed from

None.

### Choices for Thomas

None open.

## Implementation Steps

1. **Phase: keys and every reader, one change** -- write `TestShowRouteKernelRouteKeys` and `TestRFC8522KernelRouteLinesReadProducerKeys` (both red first), rename the three `KernelRoute` JSON keys and the same names in the `show route` column order and address fields, keep `omitempty` on `next-hop` and `interface`, regenerate `docs/guide/command-catalogue.md`, write `TestShowRouteDeclaredColumnsAndAddressFields`, convert the iface fixture, correct `formatRFC8522KernelRouteLines` to the producer keys, convert the LG test stub, and convert the `iface` tests and the pages that name the old keys.
   - Tests: `TestShowRouteKernelRouteKeys`, `TestRFC8522KernelRouteLinesReadProducerKeys`, `TestRFC8522MandatoryCommands`, the existing `iface/cmd` tests, `test/plugin/iface-route-protocol-name.ci`, `test/plugin/iface-learned-route-metric.ci`
   - Verify: `show route` JSON carries the new keys only, and no reader in the repository reads the old ones

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1 to AC-5 each have an implementation at file:line |
| Correctness | No row carries `destination`, `nexthop` or `device`; `show route lookup` unchanged; the LG reader reads no key a producer does not emit |
| Naming | Keys match D-3 exactly |
| Rule: no-layering | No alias key |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `show route` rows with the new keys only | `TestShowRouteKernelRouteKeys`, `test/plugin/iface-route-protocol-name.ci` |
| Zero readers of the old keys | `git grep` over the census terms; `test/plugin/iface-learned-route-metric.ci` green |
| LG kernel-route lines show gateway and interface | `TestRFC8522KernelRouteLinesReadProducerKeys` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Authorization | Unchanged: same command path |
| Input validation | Unchanged: no input added |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood -> RESEARCH |
| Lint failure | Fix inline. If architectural -> DESIGN |
| Functional test fails | Check the AC: wrong AC -> DESIGN, correct AC -> IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- `show route lookup` already spoke the `show rib` vocabulary; only `show route` rows did not, and they used `destination` for what the lookup calls `prefix`.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Rename the three JSON keys, keep the Go fields | Rename fields too; keep both keys | The keys are the contract; the change stays inside `iface` and keeps one spelling |
| This child converts every reader of the `show route` row keys (the iface fixture, the LG kernel-route lines and the LG test stub) in the same work; umbrella D-6's conversion window does not apply to it, and child 11 carries none of these readers | Leave the fixture and LG to child 11 and name the red in the commit body | `ai/META-DECISIONS.md`, "Ze is pre-release": a change to what Ze does, an output format included, converts every user of it the repository carries in the same work; decided by the coordinator for this child on 2026-12-14 |
| The LG reader reads only `prefix`, `next-hop`, `interface` | Keep `dst`, `destination`, `gateway` as fallbacks | No producer emits them for a route; a fallback on a key nobody writes is a second spelling that hides a broken reader, as `gateway` did (`ai/rules/no-layering.md`) |

## Known Limitations
- `show route` keeps `family` as `ipv4`/`ipv6` (see "Alternatives set aside").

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
- [ ] AC-1..AC-5 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/iface/...`, `./le test unit pkg path ./internal/component/lg/`, `./le rfc check` for the re-taken RFC 8522 record, and the plugin suite holding `test/plugin/iface-route-protocol-name.ci` (`./le test functional plugin`)
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/features/spec-show-rib-10-kernel-route-keys.md` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
- Landed in commit `9d0e80c1f6` (`iface: show route answers prefix, next-hop and interface`) and follow-up test-harness commit `49e91a52bb` (`test/plugin: mark iface route fixtures daemon=root for per-test netns`), plus table-heading lowercase alignment in `644878dd6e` (`cli: render lowercase kebab-case keys directly as table headings`):
- Renamed `iface.KernelRoute` (`internal/component/iface/iface.go`, `KernelRoute`) JSON tags from `destination`, `nexthop`, `device` to `prefix`, `next-hop,omitempty`, `interface,omitempty` (no legacy aliases).
- Updated `show route` column order and address-field registrations in `internal/component/iface/cmd/show_route.go` (`fieldNextHop`, `init`) to `prefix`, `next-hop`, `interface`, `protocol`, `metric`, `family` and `prefix`, `next-hop`; shared `fieldNextHop` with `internal/component/iface/cmd/show_route_lookup.go` (`init`) while preserving `show route lookup`'s `destination` key.
- Extracted `writeRouteTable` in `internal/component/iface/cli/routes.go` (`cmdRoutes`, `writeRouteTable`): `9d0e80c1f6` replaced `DESTINATION`/`NEXTHOP`/`DEVICE` with `PREFIX`/`NEXT-HOP`/`INTERFACE`; `644878dd6e` subsequently lowercased headings to `prefix`, `next-hop`, `interface`, `protocol`, `metric`, `family` per Thomas's 2026-12-17 decision in `docs/architecture/api/commands.md`.
- Fixed `formatRFC8522KernelRouteLines` (`internal/component/lg/handler_rfc8522.go`, `formatRFC8522KernelRouteLines`) to read `prefix`, `next-hop`, `interface` directly and removed the dead `dst`, `destination`, `gateway` fallbacks.
- Updated `rfc8522MockDispatch` (`internal/component/lg/rfc8522_handler_test.go`, `rfc8522MockDispatch`) to emit producer keys (`RFC-approved:` trailer recorded in `9d0e80c1f6`, discrimination record re-taken in `standards/rfc/discrimination/rfc8522/RFC8522-3.2.1-1.json`).
- Converted `showRoutes08`, `ifaceLearnedRouteMetric08`, and `ifaceRouteProtocol08` (`internal/test/fixture/plugin_fixture_08_iface.go`) to read `prefix`, `next-hop`, `interface`.
- Added `:daemon=root` to `test/plugin/iface-route-protocol-name.ci` and `test/plugin/iface-learned-route-metric.ci` (`49e91a52bb`) so `/sbin/ip link add` and `/sbin/ip route add` succeed under QEMU per-test netns mode.
- Added unit tests `TestShowRouteKernelRouteKeys`, `TestShowRouteDeclaredColumnsAndAddressFields` (`internal/component/iface/cmd/show_route_test.go`), `TestRouteTableNamesTheShowRouteKeys` (`internal/component/iface/cli/routes_test.go`), and `TestRFC8522KernelRouteLinesReadProducerKeys` (`internal/component/lg/rfc8522_handler_test.go`).

### Bugs Found/Fixed
- Looking Glass RFC 8522 kernel-route text lines (`internal/component/lg/handler_rfc8522.go`, `formatRFC8522KernelRouteLines`) read `gateway` (which no producer emitted) and never printed ` via <next-hop>` for any kernel route or ` dev <interface>` for `show route` rows; fixed and covered by `TestRFC8522KernelRouteLinesReadProducerKeys` (`internal/component/lg/rfc8522_handler_test.go`).
- Offline `ze interface routes` table (`internal/component/iface/cli/routes.go`, `writeRouteTable`) used legacy `DESTINATION`/`NEXTHOP`/`DEVICE` headings; fixed and covered by `TestRouteTableNamesTheShowRouteKeys` (`internal/component/iface/cli/routes_test.go`).
- Under QEMU per-test netns mode, `test/plugin/iface-route-protocol-name.ci` and `test/plugin/iface-learned-route-metric.ci` failed at `ip link add ... type dummy: Operation not permitted` because `/sbin/ip` lacks file capabilities when the runner drops to `ZE_TEST_UID`; fixed by declaring `option=needs-linux:caps=net-admin:daemon=root` in commit `49e91a52bb` and verified green in QEMU on `claude` (5.2s and 4.9s).

### Documentation Updates
- `docs/guide/command-reference.md` ("show route / show neighbor", `9d0e80c1f6`): documented `show route` row keys `prefix`, `next-hop`, `interface`, connected-route omission of `next-hop`, and `show route lookup` contrast, with anchors `<!-- source: internal/component/iface/iface.go -- KernelRoute -->` and `<!-- source: internal/component/iface/cmd/show_route.go -- init, handleShowRoute -->`.
- `docs/guide/command-catalogue.md` (`show route` entry, `9d0e80c1f6`): regenerated `show route` entry showing `Address fields: prefix, next-hop` and `Column orders: prefix, next-hop, interface, protocol, metric, family`.
- `docs/architecture/diagnostics/active-probes.md` ("Route lookup", `9d0e80c1f6`): updated Route lookup section to `show route lookup <dest>` and `show route` with `destination`, `prefix`, `next-hop`, `interface`, `protocol`, `metric`, `table`.
- `docs/architecture/api/commands.md` (`| text` and `| table` section, `644878dd6e`): added source anchor `<!-- source: internal/component/iface/cli/routes.go -- writeRouteTable -->` matching the lowercase kebab-case offline table headings.
- `./bin/le-show-rib/le doc check all` (2026-12-18): every in-repo check passed (YANG/handler contract, command usage/help shape, source anchors, rules render/round-trip/gate-map/format/digest, discovery indexes, doc hierarchy/coverage, 3189 digest anchors); the only 2 failures were sandbox `operation not permitted` reading sibling external checkouts `../wiki/command-catalog.md` and `../gh-pages/data/cli-commands.json`.

### Deviations from Plan
- Scope widened during implementation (`9d0e80c1f6`) to add AC-6 for the offline `ze interface routes` table (`internal/component/iface/cli/routes.go`, `writeRouteTable`, and `internal/component/iface/cli/routes_test.go`, `TestRouteTableNamesTheShowRouteKeys`).
- After `9d0e80c1f6` landed uppercase `PREFIX NEXT-HOP INTERFACE PROTOCOL METRIC FAMILY` on 2026-12-16, Thomas's 2026-12-17 decision row in `docs/architecture/api/commands.md` standardized all CLI table headings on lowercase kebab-case, and commit `644878dd6e` updated `writeRouteTable` and `TestRouteTableNamesTheShowRouteKeys` to `prefix`, `next-hop`, `interface`, `protocol`, `metric`, `family`. AC-6's original uppercase spelling is superseded by that decision and satisfied in lowercase at HEAD.
- Commit `9d0e80c1f6` was committed under `Spec-work: show-rib-2-plugin-declaration` and `49e91a52bb` under `Spec-work: show-rib-5-bgp-rib`, so closure Commit A carries the spec closure record and news fragment while `git show 9d0e80c1f6` and `git show 49e91a52bb` hold the already-landed code, tests, RFC discrimination record, and docs.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `9d0e80c1f6` landed before `iface-route-protocol-name.ci` and `iface-learned-route-metric.ci` could pass in QEMU per-test netns mode because `/sbin/ip` ran as dropped `ZE_TEST_UID` | `option=needs-linux:caps=net-admin:daemon=root` keeps root credentials inside the per-test netns for helpers like `/sbin/ip` (`docs/architecture/testing/ci-format.md`) | QEMU failure `ip link add ... type dummy: Operation not permitted` | Fixed in `49e91a52bb`; both `.ci` tests verified PASS on `claude` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| `show route` rows use `prefix`, `next-hop`, `interface` with no legacy aliases | Done | `internal/component/iface/iface.go`, `KernelRoute` | `omitempty` preserved on `next-hop`, `interface`, `source`; `protocol`, `metric`, `family` unchanged |
| `show route` and `show route lookup` stay separate from `show rib` and `show fib *` | Done | `internal/component/iface/cmd/show_route.go` (`init`, `handleShowRoute`), `show_route_lookup.go` (`init`, `handleRouteLookup`) | `ze-iface:show-route` and `ze-iface:show-route-lookup` unchanged; lookup keeps `destination` |
| `show route` column order and address fields updated | Done | `internal/component/iface/cmd/show_route.go`, `init` | `prefix`, `next-hop`, `interface`, `protocol`, `metric`, `family` and `prefix`, `next-hop` |
| Every in-repo reader of `show route` row keys converted in same work | Done | `internal/test/fixture/plugin_fixture_08_iface.go` (`showRoutes08`, `ifaceLearnedRouteMetric08`, `ifaceRouteProtocol08`), `internal/component/lg/handler_rfc8522.go` (`formatRFC8522KernelRouteLines`) | Re-verified by `git grep` census at closure |
| Looking Glass RFC 8522 kernel-route lines fixed to read producer keys only | Done | `internal/component/lg/handler_rfc8522.go`, `formatRFC8522KernelRouteLines` | Reads `prefix`, `next-hop`, `interface`; `dst`, `destination`, `gateway` removed |
| Offline `ze interface routes` table uses `show route` row keys | Done | `internal/component/iface/cli/routes.go`, `writeRouteTable` | Lowercase kebab-case per 2026-12-17 decision (`644878dd6e`) |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `internal/component/iface/cmd/show_route_test.go` (`TestShowRouteKernelRouteKeys`), `test/plugin/iface-route-protocol-name.ci` | Verifies `prefix`, `next-hop`, `interface`, connected omission of `next-hop`, and absence of `destination`/`nexthop`/`device` |
| AC-2 | Done | `internal/component/iface/cmd/show_route_test.go` (`TestShowRouteKernelRouteKeys`, subtests `select` and `where`) | Exercises `\| select prefix next-hop interface` and `\| where interface == eth1` |
| AC-3 | Done | `internal/test/fixture/plugin_fixture_08_iface.go` (`showRoutes08`, `ifaceLearnedRouteMetric08`, `ifaceRouteProtocol08`), `test/plugin/iface-route-protocol-name.ci`, `test/plugin/iface-learned-route-metric.ci` | Both `.ci` PASS in QEMU on `claude` at `49e91a52bb` (5.2s, 4.9s); zero remaining fixture readers of old keys |
| AC-4 | Done | `internal/component/lg/rfc8522_handler_test.go` (`TestRFC8522KernelRouteLinesReadProducerKeys`, `TestRFC8522MandatoryCommands`) | Verifies ` via <next-hop>` and ` dev <interface>` on IPv4/IPv6 `show route` and `show route lookup`; `RFC8522-3.2.1-1.json` re-taken |
| AC-5 | Done | `internal/component/iface/cmd/show_route_test.go` (`TestShowRouteDeclaredColumnsAndAddressFields`), `docs/guide/command-catalogue.md` (`show route`) | Verifies `ColumnsForCommand` and `AddressFieldsForCommand` for both `show route` and `show route lookup`, plus regenerated catalogue |
| AC-6 | Changed | `internal/component/iface/cli/routes_test.go` (`TestRouteTableNamesTheShowRouteKeys`) | Implemented uppercase in `9d0e80c1f6`, then lowercased to `prefix next-hop interface protocol metric family` in `644878dd6e` per Thomas's 2026-12-17 decision (recorded in Deviations) |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestShowRouteKernelRouteKeys` | Done | `internal/component/iface/cmd/show_route_test.go`, `TestShowRouteKernelRouteKeys` | PASS (`49e91a52bb`, Linux `claude`) |
| `TestShowRouteDeclaredColumnsAndAddressFields` | Done | `internal/component/iface/cmd/show_route_test.go`, `TestShowRouteDeclaredColumnsAndAddressFields` | PASS (`49e91a52bb`, Linux `claude`) |
| `TestRouteTableNamesTheShowRouteKeys` | Done | `internal/component/iface/cli/routes_test.go`, `TestRouteTableNamesTheShowRouteKeys` | PASS (`49e91a52bb`, Linux `claude`) |
| `TestRFC8522KernelRouteLinesReadProducerKeys` | Done | `internal/component/lg/rfc8522_handler_test.go`, `TestRFC8522KernelRouteLinesReadProducerKeys` | PASS (`49e91a52bb`, Linux `claude`) |
| `TestRFC8522MandatoryCommands` | Done | `internal/component/lg/rfc8522_handler_test.go`, `TestRFC8522MandatoryCommands` | PASS (`49e91a52bb`, Linux `claude`); `RFC-approved:` in `9d0e80c1f6` |
| `iface-route-protocol-name` | Done | `test/plugin/iface-route-protocol-name.ci` | PASS (5.2s, QEMU on `claude` at `49e91a52bb`) |
| `iface-learned-route-metric` | Done | `test/plugin/iface-learned-route-metric.ci` | PASS (4.9s, QEMU on `claude` at `49e91a52bb`) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/iface/iface.go` | Done | `KernelRoute` JSON tags (`9d0e80c1f6`) |
| `internal/component/iface/cmd/show_route.go` | Done | `fieldNextHop`, columns, address fields (`9d0e80c1f6`) |
| `internal/component/iface/cmd/show_route_lookup.go` | Done | Shares `fieldNextHop` constant (`9d0e80c1f6`) |
| `internal/component/iface/cmd/show_route_test.go` | Done | AC-1, AC-2, AC-5 unit tests (`9d0e80c1f6`) |
| `internal/component/iface/cli/routes.go` | Done | `writeRouteTable` (`9d0e80c1f6`, lowercased in `644878dd6e`) |
| `internal/component/iface/cli/routes_test.go` | Done | AC-6 unit test (`9d0e80c1f6`, lowercased in `644878dd6e`) |
| `internal/component/lg/handler_rfc8522.go` | Done | `formatRFC8522KernelRouteLines` (`9d0e80c1f6`) |
| `internal/component/lg/rfc8522_handler_test.go` | Done | Stub + AC-4 unit test (`9d0e80c1f6`) |
| `internal/test/fixture/plugin_fixture_08_iface.go` | Done | `showRoutes08`, `ifaceLearnedRouteMetric08`, `ifaceRouteProtocol08` (`9d0e80c1f6`) |
| `test/plugin/iface-route-protocol-name.ci` | Done | `:daemon=root` for per-test netns (`49e91a52bb`) |
| `test/plugin/iface-learned-route-metric.ci` | Done | `:daemon=root` for per-test netns (`49e91a52bb`) |
| `standards/rfc/discrimination/rfc8522/RFC8522-3.2.1-1.json` | Done | Discrimination record re-taken for both polarities (`9d0e80c1f6`) |
| `docs/guide/command-reference.md` | Done | Updated `show route` section + source anchors (`9d0e80c1f6`) |
| `docs/guide/command-catalogue.md` | Done | Regenerated `show route` entry (`9d0e80c1f6`) |
| `docs/architecture/diagnostics/active-probes.md` | Done | Updated Route lookup section (`9d0e80c1f6`) |
| `website/changes/fragments/show-rib-10-kernel-route-keys.md` | Done | Operator news fragment (Commit A) |

### Audit Summary
- **Total items:** 29 (6 task requirements + 6 ACs + 7 tests + 10 core/doc deliverables)
- **Done:** 28
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (AC-6 heading casing aligned to lowercase kebab-case by `644878dd6e` per Thomas's 2026-12-17 decision)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| `show route` rows name prefix, gateway, and egress interface `prefix`, `next-hop`, `interface` with no old keys and working pipes/decorations | unit + functional `.ci` | `TestShowRouteKernelRouteKeys` and `TestShowRouteDeclaredColumnsAndAddressFields` PASS (`internal/component/iface/cmd/show_route_test.go`, `49e91a52bb`); `test/plugin/iface-route-protocol-name.ci` PASS (5.2s, QEMU on `claude`) reading real kernel routes via `ze-iface:show-route` |
| Every in-repo reader of `show route` row keys is converted in the same work | functional `.ci` + source census | `test/plugin/iface-route-protocol-name.ci` (5.2s) and `test/plugin/iface-learned-route-metric.ci` (4.9s) PASS in QEMU on `claude` at `49e91a52bb`; `git grep -l 'show route'` + `destination\|nexthop\|device` on 2026-12-18 returned zero remaining readers of old `show route` row keys |
| Looking Glass RFC 8522 kernel-route text lines read producer keys only and print gateway and egress interface | unit + RFC discrimination | `TestRFC8522KernelRouteLinesReadProducerKeys` and `TestRFC8522MandatoryCommands` PASS (`internal/component/lg/rfc8522_handler_test.go`, `49e91a52bb`), asserting exact `bgp 192.0.2.0/24 via 198.51.100.1 dev eth0 metric 100` and IPv6/lookup outputs; `standards/rfc/discrimination/rfc8522/RFC8522-3.2.1-1.json` re-taken for both polarities |
| Offline `ze interface routes` table uses the same `show route` field names | unit test | `TestRouteTableNamesTheShowRouteKeys` PASS (`internal/component/iface/cli/routes_test.go`, `49e91a52bb`), verifying `prefix`, `next-hop`, `interface`, `protocol`, `metric`, `family` headers, gatewayed values, connected `-`, and absence of `destination`/`nexthop`/`device` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | All in-scope deliverables (AC-1 through AC-6), readers, docs, and tests are implemented and verified | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/show-rib-10-kernel-route-keys-f52ea00f-b50d-44eb-98d6-2d1ee3f3ae96.md` |
| `./le spec review check` | clean (verified after final spec edit) |
| Rounds | 1 |
| Reviewer lenses used | code+wiring+style (`/ze-review`), security+edge-cases+RFC8522 (`/ze-review`), spec+design-documents+docs (`/ze-review-spec`) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| code-1 | NOTE | AC-6 prose in the spec quoted uppercase `PREFIX NEXT-HOP INTERFACE` from 2026-12-16, whereas `644878dd6e` aligned `writeRouteTable` (`internal/component/iface/cli/routes.go`) and `TestRouteTableNamesTheShowRouteKeys` (`internal/component/iface/cli/routes_test.go`) to lowercase kebab-case `prefix next-hop interface` under Thomas's 2026-12-17 decision in `docs/architecture/api/commands.md` | `plan/release/features/spec-show-rib-10-kernel-route-keys.md`, `internal/component/iface/cli/routes.go` (`writeRouteTable`) | Recorded in Deviations from Plan, Implementation Summary, and `## Design documents` (NOTE only; 0 BLOCKER, 0 ISSUE) |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/iface/iface.go` | Yes | `ls -la`: `24947 17 Dec 11:13 internal/component/iface/iface.go` |
| `internal/component/iface/cmd/show_route.go` | Yes | `ls -la`: `6195 17 Dec 11:13 internal/component/iface/cmd/show_route.go` |
| `internal/component/iface/cmd/show_route_lookup.go` | Yes | `ls -la`: `1896 17 Dec 11:13 internal/component/iface/cmd/show_route_lookup.go` |
| `internal/component/iface/cmd/show_route_test.go` | Yes | `ls -la`: `9151 17 Dec 11:13 internal/component/iface/cmd/show_route_test.go` |
| `internal/component/iface/cli/routes.go` | Yes | `ls -la`: `4141 17 Dec 11:54 internal/component/iface/cli/routes.go` |
| `internal/component/iface/cli/routes_test.go` | Yes | `ls -la`: `1916 17 Dec 11:54 internal/component/iface/cli/routes_test.go` |
| `internal/component/lg/handler_rfc8522.go` | Yes | `ls -la`: `43563 17 Dec 11:54 internal/component/lg/handler_rfc8522.go` |
| `internal/component/lg/rfc8522_handler_test.go` | Yes | `ls -la`: `61194 17 Dec 11:13 internal/component/lg/rfc8522_handler_test.go` |
| `internal/test/fixture/plugin_fixture_08_iface.go` | Yes | `ls -la`: `25212 17 Dec 11:13 internal/test/fixture/plugin_fixture_08_iface.go` |
| `test/plugin/iface-route-protocol-name.ci` | Yes | `ls -la`: `4511 18 Dec 01:11 test/plugin/iface-route-protocol-name.ci` |
| `test/plugin/iface-learned-route-metric.ci` | Yes | `ls -la`: `5200 18 Dec 01:11 test/plugin/iface-learned-route-metric.ci` |
| `standards/rfc/discrimination/rfc8522/RFC8522-3.2.1-1.json` | Yes | `ls -la`: `1059 17 Dec 11:13 standards/rfc/discrimination/rfc8522/RFC8522-3.2.1-1.json` |
| `website/changes/fragments/show-rib-10-kernel-route-keys.md` | Yes | Created in closure Commit A (`spec: show-rib-10-kernel-route-keys`, `topic: CLI`) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | `show route` emits `prefix`, `next-hop`, `interface`, omits `next-hop` on connected routes, emits no old keys | Read `internal/component/iface/iface.go` (`KernelRoute`: `json:"prefix"`, `json:"next-hop,omitempty"`, `json:"interface,omitempty"`); `TestShowRouteKernelRouteKeys` PASS on `claude` at `49e91a52bb` |
| AC-2 | `\| select prefix next-hop interface` and `\| where interface == <dev>` work on `show route` rows | Read `internal/component/iface/cmd/show_route_test.go` (`TestShowRouteKernelRouteKeys` subtests `select` and `where`); PASS on `claude` at `49e91a52bb` |
| AC-3 | `showRoutes08`, `ifaceLearnedRouteMetric08`, `ifaceRouteProtocol08` read `prefix`, `next-hop`, `interface`; `.ci` green; no old-key readers remain | Read `internal/test/fixture/plugin_fixture_08_iface.go` (`showRoutes08`, `ifaceLearnedRouteMetric08`, `ifaceRouteProtocol08`); QEMU `iface-route-protocol-name.ci` PASS (5.2s) and `iface-learned-route-metric.ci` PASS (4.9s) on `claude` at `49e91a52bb`; `git grep` census found 0 remaining readers |
| AC-4 | RFC 8522 `show route` text lines read only `prefix`, `next-hop`, `interface` and print ` via` and ` dev` | Read `internal/component/lg/handler_rfc8522.go` (`formatRFC8522KernelRouteLines`); `TestRFC8522KernelRouteLinesReadProducerKeys` and `TestRFC8522MandatoryCommands` PASS on `claude` at `49e91a52bb` |
| AC-5 | `\| resolve`, `\| origin` decorate `prefix`, `next-hop`; `\| table` orders `prefix`, `next-hop`, `interface`, `protocol`, `metric`, `family`; catalogue regenerated | Read `internal/component/iface/cmd/show_route.go` (`init`) and `docs/guide/command-catalogue.md` (`show route`); `TestShowRouteDeclaredColumnsAndAddressFields` PASS on `claude` at `49e91a52bb` |
| AC-6 | `ze interface routes` offline table uses `show route` row keys and prints `-` for connected `next-hop` | Read `internal/component/iface/cli/routes.go` (`writeRouteTable`: lowercase `prefix`, `next-hop`, `interface`, `protocol`, `metric`, `family` per 2026-12-17 decision) and `routes_test.go` (`TestRouteTableNamesTheShowRouteKeys`); PASS on `claude` at `49e91a52bb` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `show route` dispatched via `ze-iface:show-route` -> `handleShowRoute` -> `KernelRoute` JSON | Unit entry point `TestShowRouteKernelRouteKeys` (`internal/component/iface/cmd/show_route_test.go`) + `test/plugin/iface-route-protocol-name.ci` | Yes: read `show_route.go` (`init`, `handleShowRoute`) and `iface-route-protocol-name.ci`; exercises `ze -` daemon with `interface { backend kernel }` and external fixture calling `show route \| limit prefix` |
| `show route \| limit prefix` from bus plugin against live daemon and real kernel routes | `test/plugin/iface-route-protocol-name.ci`, `test/plugin/iface-learned-route-metric.ci` | Yes: read both `.ci` files and `plugin_fixture_08_iface.go` (`showRoutes08`, `ifaceLearnedRouteMetric08`, `ifaceRouteProtocol08`); both PASS in QEMU on `claude` at `49e91a52bb` (5.2s, 4.9s) |
| `GET /.well-known/looking-glass/v1/show/route/<cidr>` and `/<ip>` text format -> `handleRFC8522ShowRoute` -> `formatRFC8522KernelRouteLines` | Unit HTTP handler entry point `TestRFC8522KernelRouteLinesReadProducerKeys` (`internal/component/lg/rfc8522_handler_test.go`) | Yes: read `handler_rfc8522.go` (`handleRFC8522ShowRoute`, `formatRFC8522KernelRouteLines`); drives full `srv.server.Handler.ServeHTTP` chain for IPv4 CIDR, IPv6 CIDR, and IP lookup |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Re-ran `git grep -l 'show route' -- internal/ cmd/ test/ docs/ demos/ website/content/ \| xargs grep -n -E '"(destination\|nexthop\|device)"'` on 2026-12-18: only hits are `show route lookup` (`destination` asked address), `NeighborInfo.Device`/`RouteInfo.Destination`, `show fleet *` (`device` selector), GoBGP CLI flags, and the negative assertions in `show_route_test.go` (`TestShowRouteKernelRouteKeys`) and `routes_test.go` (`TestRouteTableNamesTheShowRouteKeys`). Zero remaining readers of old `show route` row keys |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| CLI command reference (`docs/guide/command-reference.md`, "show route / show neighbor") | Verified against `internal/component/iface/iface.go` (`KernelRoute`) and `internal/component/iface/cmd/show_route.go` (`init`, `handleShowRoute`); anchors resolve | Yes |
| Generated command catalogue (`docs/guide/command-catalogue.md`, `show route`) | `grep` of `show route` entry shows `Address fields: prefix, next-hop` and `Column orders: prefix, next-hop, interface, protocol, metric, family` | Yes |
| Route lookup architecture doc (`docs/architecture/diagnostics/active-probes.md`, "Route lookup") | Verified against `internal/component/iface/cmd/show_route_lookup.go` (`init`) and `show_route.go` (`init`) | Yes |
| CLI table heading anchor (`docs/architecture/api/commands.md`) | `<!-- source: internal/component/iface/cli/routes.go -- writeRouteTable -->` verified against `routes.go` (`writeRouteTable`) | Yes |
| Other doc source anchors (`docs/` grep for changed source files) | `git grep` over `docs/` for all 6 changed non-test source files returned 15 anchors; all other 10 anchors (`core-design.md`, `logical-name-resolution.md`, `management.md`, `vlan-qos-map.md`, `tls-listeners.md`, `interfaces.md`, `looking-glass.md`, `plugins.md`) cover unrelated symbols (`AddrInfo`, `InterfaceInfo`, `handleRFC8522` transport/rate-limit) and stay accurate | Yes |
| Non-applicable categories (config syntax, wire format, plugin SDK, metrics, doctor checks, comparison table) | `git show --stat 9d0e80c1f6` and `git show 49e91a52bb` touch zero YANG files, zero `pkg/` files, zero metrics, zero runtime dependencies, zero feature declarations | Yes |
