# Spec: doctor-reports-failed-plugin-startup-5-fatal-on-config-error-removed

| Field | Value |
|-------|-------|
| Status | deferred |
| Scope | plugin |
| Priority | P3 |
| Subsystem | daemon |
| Release reason | Withdrawn. No implementation or approval pending. |
| RFC gaps | - |
| Depends | - |
| Phase | Withdrawn by owner. Historical design only. |
| Handoff | - |
| Updated | 2026-12-14 |

## Withdrawn on 2026-12-14

The [owner’s ruling](../../records/ruling-essential-services-hold-boot.md#current-scope-2026-12-14)
withdraws this proposal. Do not implement it or require it for another spec.
The text below preserves the earlier design for reference. The separate
[configuration apply order](../../../docs/architecture/config/apply-ordering.md#management-and-routing)
remains in force with existing plugin failure handling.

## Task

Remove the unused registration field `FatalOnConfigError`, its lookup
`registry.IsFatalOnConfigError` and the five settings in BGP registrations.
Child 1 replaces the server’s decision in `configRefusalIsFatal` with the
effective `plugin { mandatory { } }` value. Child 4 supplies the default.
This child removes the obsolete declaration without changing startup,
reload or any plugin’s refusal message.

## Required Reading

### Architecture Docs
- [ ] `plan/records/ruling-essential-services-hold-boot.md`, requirement 10, for the operator’s control over startup.
- [ ] `ai/doors/system.md` and `ai/rules/no-layering.md` for registration ownership and removal of replaced mechanisms.
- [ ] `internal/component/plugin/README.md` and `docs/architecture/plugin/plugin-system.md`, Registration fields, for the boundary between the internal registration and the public declaration.
- [ ] `internal/component/config/README.md` and `docs/architecture/config/yang-config-design.md` for configuration validation.
- [ ] `internal/component/bgp/README.md` and the local indexes in `internal/component/bgp/plugins/gr`, `llnh`, `rpki` and `rs` for plugin ownership and build tags.
- [ ] `plan/post-release/features/spec-doctor-reports-failed-plugin-startup-1-mandatory-value-holds-boot.md`, AC-3, AC-12 and AC-14, for startup behavior, the BGP boot test and the pages child 1 corrects.
- [ ] `plan/post-release/features/spec-doctor-reports-failed-plugin-startup-4-mandatory-declaration.md` for the effective default when a plugin omits the value.

## Current Behavior

**Source files read**

- [ ] `internal/component/plugin/registry/registry.go` defines `Registration.FatalOnConfigError`. The lookup `IsFatalOnConfigError` reads the field and returns false for an unknown name.
- [ ] `internal/component/plugin/server/startup.go` uses that lookup in `configRefusalIsFatal` for a registered plugin’s Stage 2 refusal. Child 1 removes this production reader and updates the server tests and their comments, including `startup_alias_test.go`, `startup_config_refusal_test.go` and `startup_poststartup_refusal_test.go`.
- [ ] A search on 2026-12-14 for `FatalOnConfigError` and `configRefusalIsFatal` across `internal`, `pkg`, `cmd`, `docs`, `ai` and `test` found five production settings. The `register.go` files under Subsystems changed identify them.
- [ ] `internal/component/bgp/plugins/rs/config_refusal_test.go` checks the field in the registration subtest of `TestRouteServerRefusesInboundASPathPrepend`. Its `assertRSPrependRefusal` already checks the structured refusal and fix. The separate no-prepend test in `internal/component/bgp/config/statement_validation_test.go`, `TestNoPrependRefusesInboundStatementASPathPrepend`, checks statements and needs no field change.
- [ ] `internal/test/plugins/optionalboot/optionalboot_test.go` checks the absence of the flag in `TestOwnerReachesProviderThroughOneOptionalEdge`. The owner and provider each have a package comment in their respective `register.go`.

**Behavior to preserve**

Child 1 owns the startup outcome. By default a mandatory BGP failure
prevents entry into service. Ze keeps management running when it can.
The operator can override the default. This child preserves all five
plugins’ existing configuration checks.

**Behavior to change**

A plugin author can no longer set the obsolete field or query it.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Config-refusal flag | `registry.Registration.FatalOnConfigError`, `registry.IsFatalOnConfigError` | Child 1 removes the only production caller | Delete the field, lookup and five settings. |
| The registration's default | The `mandatory` default of `registry.Registration` (child 4) | Declares `yes` for every plugin of the tree | Does not apply: the five plugins already default to `yes`; nothing is added to their registrations in place of the flag |
| Config refusal at Stage 2 | Each plugin's `OnConfigure` callback | Refuses a configuration the plugin cannot serve | Does not apply: untouched |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a" | agrees | Each plugin removes its own field. No central list replaces it. |
| `docs/architecture/plugin/plugin-system.md` | Registration fields | `internal/component/plugin/registry`; this spec changes the page | "Each plugin registers exactly one `registry.Registration` from its `init()`." | agrees | Remove only the obsolete field row after child 1 retires the reader. |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin/registry`, `internal/test/plugins/optionalboot` | "A Stage 2 error response is a REFUSAL, and a dead transport is not." | agrees | Child 1 replaces the startup rule. A refusal remains distinct from a delivery failure. |
| `docs/architecture/api/architecture.md` | Plugin Auto-Loading | `internal/component/plugin/registry` (`registry.go`) | "has zero dependencies on plugin implementations" | agrees | The registry retains its dependency direction. Child 1 updates the startup text and source anchor. |
| `docs/architecture/plugin/plugin-relationships.md` | bgp | `internal/component/bgp/plugin` (`register.go`); this spec changes the page | "BGP routing daemon" | agrees | Remove only the obsolete field row from the BGP registration table. |
| `docs/functional-tests.md` | Kernel Capability and Module-Loader Fixture Overrides | `internal/test/plugins/optionalboot` | "one edge to `fake-optional-provider`" | agrees | Keep the optional edge and the provider’s refusal. Child 1 updates the boot outcomes in the guide. |
| `docs/architecture/core-design.md` | 1. System Architecture | `internal/component/bgp/plugin` (`register.go`) | "Phase 1: config-path plugins (BGP, iface, fib via ConfigRoots)." | agrees | BGP retains its configuration roots and startup phase. |
| `docs/guide/graceful-restart.md` | What Ze Advertises | `internal/component/bgp/plugins/gr` | "startup rather than leaving the daemon running without Graceful Restart" | agrees | Child 1 qualifies the startup outcome by the mandatory value. The default still prevents entry into service after a refusal. |
| `docs/architecture/wire/capabilities.md` | 9c. Link-Local Next Hop (Code 77) | `internal/component/bgp/plugins/llnh` (`llnh.go`) | "both at commit (config-verify) and at startup, where the" | agrees | Child 1 updates the startup explanation. Commit validation and the mandatory default stay intact. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/plugin/registry` | "With no daemon running, a command that parses a config" | agrees | Removing an internal field leaves offline queries and external declarations unchanged. |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/bgp/plugins/rpki` | "The RIB owes no order between different prefixes it sends" | agrees | The RPKI registration loses a field. RIB ordering stays intact. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/bgp/plugins/rs` | "Record the exact count, latest reason and time for each" | agrees | The route server still records the same route refusals. The deleted field concerned plugin startup. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/plugin/registry` | "Start interfaces first, then configured SSH independently of BGP, then" | agrees | The plugin server keeps the same interface, SSH and routing sequence. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/plugin/registry` | "Start eligible routing protocols in ascending order of configured `rib distance`" | agrees | The five registrations retain their dependencies and routing priorities. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/plugin/registry` | "Start configured SSH without waiting for VPP firewall programming. Enforce" | agrees | SSH readiness and the enforcement of its source lists are unchanged. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/plugin/registry` | "Stagger eligible routing protocol starts by one second, starting the" | agrees | Removing an unused field leaves the routing start timer unchanged. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/registry` | "Every engine operation names the message it carries or `none`" | agrees | The field has no wire representation. Engine operation declarations and profiles stay intact. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/registry` | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints" | agrees | No queue or event delivery path reads the field. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/registry` | "At boot, a plugin that only an optional dependency edge" | agrees | Child 1 owns the change to optional dependency handling. This deletion preserves its outcome and the fixture’s optional edge. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/registry` | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints" | agrees | The change leaves the ExaBGP grant and process identity checks intact. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "A commit fails when it configures a feature that programs" | agrees | The data-plane compatibility check runs independently of this field. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "A configuration that holds such a mismatch is refused at" | agrees | Startup and commit still use the same data-plane checks with the later startup qualifications. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | The firewall verifier and its supported fields stay intact. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "Every data-plane selector names the plane it programs, `kernel` or" | agrees | The change adds no backend name or alias. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "BGP egress next-hop rewriting belongs exclusively in the export filter" | agrees | The BGP registration retains its export chain and next-hop handling. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets`" | agrees | Both policy authoring forms remain available. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled" | agrees | No built-in filter step moves across a process boundary. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`" | agrees | The field does not participate in folding next-hop actions. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | The route server keeps the same import and export validation. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves" | agrees | The change leaves route origination and forwarding untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "Every automatic filter-chain member Ze inserts — both built-in BGP" | agrees | The deletion leaves implied filters and their display unchanged. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "Ze always starts. The configuration of one service never makes" | agrees | Child 1 owns the startup rule. This deletion leaves additional service exclusions and reporting intact. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "The rule of 2026-11-23 above, that a configuration which holds" | agrees | The deletion has no effect on data-plane mismatch handling. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "The two rows of 2026-11-26 above hold for the additional" | agrees | Essential service defaults and explicit overrides remain as defined by children 4 and 1. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | Each plugin retains its own default. Removing the obsolete flag leaves the operator’s value in control. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "When a plugin whose `mandatory` value is `yes` fails at" | agrees | Child 1 retains management after a mandatory BGP failure. This child changes no recovery or exit path. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without" | agrees | The reactor’s subscriber and its peer list are unchanged. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "An incomplete BGP peer definition, an undecodable peer family or" | agrees | The change preserves peer-specific failures and doctor reports. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "An accepted configuration commit retries every BGP neighbour whose effective" | agrees | The change leaves the accepted-commit retry path alone. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "A firewall term's `source-address` and `destination-address` are leaf-lists, so the" | agrees | The deleted field has no effect on address list editing. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in" | agrees | The BGP registrations leave MPLS route selection and installation alone. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "Ze provides the built-in `admin` and `read-only` authorization profiles that" | agrees | The authorization profiles and their reference source stay intact. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry` | "A BGP prefix-list entry may name an address group (`policy address-group`" | agrees | The change preserves prefix-list expansion and length checks. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/registry` | "When `\| implied` modifies an existing config line (such as" | agrees | Child 2 owns the display of mandatory defaults. The removed flag has no display. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/registry` | "Everything on the bus is a participant named by its" | agrees | The change removes no participant or message declaration. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/registry` | "A `send > to` list written on a participant replaces" | agrees | The five registrations retain the same destinations. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/registry` | "A `receive > from` list limits who may address a" | agrees | Participant access checks are unchanged. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/registry` | "A send and a receive allow-list of message names (`send > allow`" | agrees | The bus still distinguishes an absent list from an empty one. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/registry` | "What is written on the participant and what is written" | agrees | The change preserves participant filter compilation. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/registry` | "The bus does not arbitrate between participants: no exclusive-role rule" | agrees | The registry gains no role arbitration. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/registry` | "One display shows every registered default beside what the operator" | agrees | The mandatory defaults remain available to the implied display. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/registry` | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only" | agrees | The gNMI listener and transport checks stay intact. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/registry` | "Route distribution that is not normal BGP distribution is controlled" | agrees | Dissemination settings and routing policy are unchanged. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/registry` | "An origin NLRI that carries an explicit `path-information` (Path Identifier" | agrees | The change leaves path identifiers and their ownership alone. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/registry` | "The dissemination role graph is compiled once per input generation" | agrees | The graph builder receives the same dissemination inputs. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "a command path names the subject and stops" | agrees | No command path or pipe declaration changes. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "Every pipe operation has a generic implementation" | agrees | The registry keeps all command handlers and pipe implementations. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "When BGP graceful restart is enabled, reserve storage for its" | agrees | The GR plugin keeps its restart marker reservation and failure checks. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "In `\| text` and `\| table` output, a record holding" | agrees | The deleted flag has no effect on command output layout. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "`show bgp peer` and `show bgp family` are retired into" | agrees | The BGP registration retains its command paths and pipe boundaries. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration" | agrees | The deletion adds no interface command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "The shell commands `ze interface up`, `down`, `mtu` and `mac`" | agrees | The shell and CLI keep their respective interface controls. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "Each operational subject owns one rich, logically nested data tree" | agrees | The registry retains the same operational subjects and answer shapes. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "`\| status` and `\| summary` are standard pipe commands across" | agrees | No selector or view becomes a subcommand. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "Human rendering (`\| text` and `\| table`) fits the terminal" | agrees | The change affects neither human rendering nor structured data. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere" | agrees | Operational rows retain their identity fields. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "`peer` vs `address` field names across all five `show bgp`" | agrees | The BGP command handlers keep their peer and address fields. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "Uniform route payload shape and pipe lookup: Nest `show bgp rib`" | agrees | The RIB answers retain their nested attributes. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "Every command that has `\| limit` keys declares one default" | agrees | The registrations keep their default selectors. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "When the one word typed after a command names a" | agrees | The dispatcher’s child, view and selector precedence is unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "A word left over after a command's declared grammar, and" | agrees | The command grammar and refusal of extra words remain intact. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "Every command declares, for each of its `\| limit` keys" | agrees | The deletion leaves the registered types of limit keys unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "On `show bgp` and `show bgp rib`, whose `\| limit family`" | agrees | The BGP family validator and completion retain their inputs. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "Before the first release Ze owes no backward compatibility to" | agrees | The deletion adds no command alias or migration hint. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "A command may not register a view (a pipe operation" | agrees | View and child name validation stays in place. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "A configured object whose name is the word of a" | agrees | Configured names retain the same checks against command children. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "The one word typed after `show bgp rib` is an" | agrees | The RIB selector and longest-match lookup are unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry` | "`\| limit` is pre-processing: it narrows the command's own data" | agrees | The change preserves pipeline validation and limit ordering. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/plugin/registry` | "The short form at the edge of the tree is" | agrees | The deletion does not affect configuration display or storage. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/plugin/registry` | "A list the printer groups into one multi-entry block prints" | agrees | The configuration printer keeps the same list keys. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/plugin/registry` | "A validation hint whose line is the line that opens" | agrees | Validation hints and their locations stay intact. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/plugin/registry` | "A deactivated list entry never shares its key with another" | agrees | No list key or deactivation rule changes. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/plugin/registry` | "`ze config edit -f` refuses a config name the folder's" | agrees | Offline editing keeps its file ownership checks. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "we should use/store the hash of the yang we pre-compiled" | agrees | The field is internal Go metadata. No YANG input or cache check changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "A fresh download generates the built-in YANG cache on its" | agrees | The schema generator and its build inputs stay intact. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "The interactive CLI and config editor follow shell key conventions" | agrees | The editor’s key handling is unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "The settings a client gives feature X (the BFD timers" | agrees | Registration cleanup moves no feature setting between modules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together with" | agrees | The BFD augment and its build gates stay intact. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes: Standardize" | agrees | The change leaves all BFD client settings alone. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "A session editor (SSH, attached console) offers adoption when it" | agrees | The editor keeps the same session adoption offer. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "The adoption offer is by identity (account and origin). It" | agrees | The change has no effect on session identity or origin. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "Adopting requires the `config set` permission, the one typing the" | agrees | The editor retains its permission checks. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "Only the sessions of the same user and the same" | agrees | The change leaves session visibility and adoption boundaries intact. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "The config editor's session verbs are verb first: `show sessions`" | agrees | No session command or alias changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "The allow and deny source lists of a service are" | agrees | Service source checks still run at their sockets. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "WireGuard, whose socket the kernel holds, offers the same allow" | agrees | WireGuard retains its firewall-owned enforcement. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "`policy { address-group <name> }` is Ze's one named list" | agrees | The change introduces no address matcher or group resolver. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "Refuse the commit: a deny, drop or reject rule that" | agrees | The change leaves blocking rules subject to the existing validation and later exceptions. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "One keyword, `none`, may stand alone in any address list" | agrees | The change preserves the distinction between absent lists, empty lists and explicit nobody. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "A deny, drop or reject rule whose own address list" | agrees | Blocking rules keep the explicit nobody case. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "Only a group holding nothing at all is refused" | agrees | The change leaves groups holding explicit nobody valid in blocking rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "Every named definition a config references by `@name` lives under" | agrees | No named definition or reference changes ownership. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "An address group names each source of its members by" | agrees | The change preserves the names of membership sources. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "A list may name a defined empty group alongside other" | agrees | Defined placeholders retain their mixed-list behavior. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`" | agrees | The change introduces no group name or spelling. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "A nonempty group with no address of the table’s family" | agrees | The firewall still checks family compatibility per group. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "The longest matching prefix wins across service `allow-from` and `deny-from`" | agrees | The deletion leaves service prefix comparison alone. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "Equal-length matches on both service lists deny access. This applies" | agrees | The change preserves the denial of equal-length ties. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "A management access change that would lock out the committing" | agrees | The change leaves confirmed commit and lockout checks intact. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | The change preserves startup protection of the entire policy root. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "Investigate chained set lookups and XFRM marks before setting any" | agrees | No IPsec policy backend or expansion limit changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "An address group has at most one membership source among" | agrees | Group source checks and match composition are unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "An address group `url` accepts HTTP and HTTPS without a" | agrees | The change leaves URL validation and transport checks intact. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "Use the group-level `invert yes` modifier for the complement of" | agrees | The change preserves group-level inversion. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/registry` | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | The deletion leaves empty-source safeguards in place. |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/plugin/registry` | "The BGP RIB resolves next hops against directly connected networks" | agrees | The RIB keeps its connected dependency and implied display. |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/plugin` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit" | agrees | The BGP registration retains FlowSpec settings and negotiation. |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/plugin` | "A condition-flip rebuild of a direct row (`refeed-local`) is a" | agrees | The change preserves the ownership and revision of sent routes. |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/plugins/gr` | "Graceful Restart and Long-Lived Graceful Restart use symmetric `short-lived` and" | agrees | The GR plugin retains its YANG containers. |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/plugins/gr` | "Preserve LLGR_STALE on every further advertisement of a route whose" | agrees | GR retains the same community preservation behavior. |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/plugins/gr` | "Toward an IBGP neighbour without LLGR whose `send-community` suppresses standard" | agrees | The change leaves GR export filtering and NO_EXPORT handling intact. |

## Data Flow

No data moves differently. Before this child a registration carries a boolean
that the server ignores. The registration drops that boolean.

### Entry Point
- A compiled-in plugin's `registry.Register` call from `init()`.

### Transformation Path
1. Each of the five plugins hands the registry a registration without the flag.
2. At boot the plugin server resolves the plugin's `mandatory` value (child 1) from the operator’s override or the registration’s default (child 4).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Plugin package ↔ registry | The registration value handed over at `init()` | No |

### Integration Points
- `registry.Registration` - one field fewer.

### Changed-Wire Census

No wire changes: `FatalOnConfigError` is a field of the in-process
`registry.Registration` and was never part of the Stage 1 declaration
(`rpc.DeclareRegistrationInput` holds no such field, see `pkg/plugin/rpc/types.go`), so
no external plugin, script or fixture sends or receives it over the wire.

## Risks & Assumptions

| ID | Kind | Statement | Early signal | Mitigation or validation |
|----|------|-----------|--------------|--------------------------|
| A-1 | Assumption | Child 1 has landed, so `configRefusalIsFatal` is gone and the server no longer reads the flag | A compile error in `internal/component/plugin/server` naming `IsFatalOnConfigError` | The Depends row; the implementation searches for a reader before it deletes |
| R-1 | Risk | Replacing assertions could weaken a test | A flag assertion disappears without checking the effective default | Check the default in both registrations, preserve the refusal and dependency assertions and obtain independent `ze-test-judge` verdicts. |
| R-2 | Risk | A comment or a page keeps describing the flag | A search for the name finds a hit outside `plan/` | AC-16 is that search |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Each of the five registrations | → | `registry.Register` accepts the remaining metadata | Build all flavors. Check the effective default in the route-server and optional provider tests. Child 1 exercises `test/plugin/bgp-refuses-config-boot-refused.ci`. |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-16 | The tree after child 1 and this deletion | All flavors build. Searching `internal/`, `pkg/`, `cmd/`, `docs/`, `ai/` and `test/` for `FatalOnConfigError` (including `IsFatalOnConfigError`) and `configRefusalIsFatal` finds no occurrence. Both registration tests below verify the effective default `yes`. All refusal, rollback and dependency checks still pass. | Historical records in `plan/` retain the names. Child 1 tests the BGP startup outcome in AC-12. |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRouteServerRefusesInboundASPathPrepend` in `rs` checks the effective `yes` default in `registration_metadata`. Keep the refusal text, fix, verifier, policy read, dependency and reload checks. | AC-16, R-1 | |
| `TestOwnerReachesProviderThroughOneOptionalEdge` in `optionalboot` checks the provider’s effective `yes` default in place of the lookup. Preserve the edge and root checks and `TestProviderRefusesEveryConfiguration`. | AC-16, R-1 | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| none | - | No outcome changes: `bgp-refuses-config-boot-refused` moved to child 1 (its AC-12) on 2026-11-30 | |

## Subsystems changed
- `internal/component/plugin/registry` - the field `FatalOnConfigError` and the lookup `IsFatalOnConfigError` are deleted.
- `internal/component/bgp/plugin` - its setting removed.
- `internal/component/bgp/plugins/gr` - its setting removed; the three comments that cite the flag or its reader (`gr.go`, `register.go`, `gr_capability.go`) and the two comments of `gr_capability_family_test.go` rewritten to name the `mandatory` value. No `gr` test asserts the field.
- `internal/component/bgp/plugins/llnh` - remove the setting, correct the startup comment in `llnh.go` and remove the obsolete field from the local `README.md` reading list.
- `internal/component/bgp/plugins/rpki` - its setting removed.
- `internal/component/bgp/plugins/rs` - remove the setting and update the registration assertion and its description in `config_refusal_test.go`.
- `internal/test/plugins/optionalboot` - replace the unit test’s lookup and correct its comments. Child 1 owns the owner package comment.
- `internal/test/plugins/optionalboot/provider` - correct the provider package comment in `register.go` to describe the mandatory default and override.

Pages edited in the same phase: `docs/architecture/plugin/plugin-system.md`
(the field's row) and `docs/architecture/plugin/plugin-relationships.md` (the
BGP row), each as child 1 left it. The other four pages that name the flag
(`docs/architecture/api/architecture.md`, `docs/architecture/api/process-protocol.md`,
`docs/plugin-development/protocol.md`, `docs/functional-tests.md`) are
rewritten by child 1, which makes their sentences false; this child edits
none of them.

## Design presentation

### What changes

Remove `FatalOnConfigError`, its lookup and the five settings. A plugin
author can no longer set a flag the server ignores. Operators keep the
startup behavior defined in child 1.

### Before and after

After child 1, BGP still sets the obsolete flag, but the server already
uses the effective mandatory value. After this deletion the registration
keeps its default of `yes`. A BGP refusal prevents entry into service and
leaves management running if available. An operator who sets
`plugin { mandatory { bgp no; } }` can start without BGP. Both outcomes
are the same before and after this deletion.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Delete the field and its reader in child 1 | Separating the declaration cleanup keeps the startup change and its tests together. |
| Keep the field as documentation of intent | A field nothing reads is a second, false declaration of who decides (no-layering) |

### Documents departed from

none

### Choices for Thomas

none

## Implementation Steps

1. **Phase: Delete**. Check that child 1 removed the server reader. Remove the field, lookup and five settings. Update the comments, registration tests and pages listed above. Have `ze-test-judge` assess each test change before committing.
   - Tests: the Unit Tests rows
   - Verify: AC-16.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| none | - | - |

## Checklist

- [ ] Design judged by `ze-design-judge`
- [ ] AC-16 demonstrated
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Confirm child 1 owns the functional startup scenario. This deletion adds no runtime behavior.
- [ ] The main thread runs `./le test unit pkg path ./internal/component/plugin/registry/` and the same scoped command for each package under Subsystems changed with BGP enabled. GitHub CI checks the committed tree in each flavor.
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
