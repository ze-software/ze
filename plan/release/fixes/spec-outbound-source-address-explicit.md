# Spec: outbound-source-address-explicit

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | config |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Ze today sends packets from an address the operator never stated, and says nothing. The correction changes where the setting is written, and a configuration form can change without conversion code only before the first release |
| RFC gaps | - |
| Depends | The shared groupings `source-address` and `ipv4-source-address` in `ze-types.yang` landed in aea8f4c38c, with no change of behavior. RADIUS login uses the first today and moves to the IPv4 one here. This spec lands first of the three, because it makes the shared type. `plan/release/fixes/spec-no-built-in-servers.md` and `plan/release/fixes/spec-ipsec-local-address-explicit.md` use that type and land after it, in either order. `plan/release/fixes/spec-names-never-through-resolv-conf.md` owns every name lookup and lands after this spec, because it uses the shared dialer, the shared UDP helper and the `system name-server` list made here. `plan/release/fixes/spec-start-from-an-accepted-configuration.md` replaces AC-6, AC-7 and AC-8 of `plan/release/fixes/spec-start-survives-a-refused-value.md` and owns what `ze start` does with a parse-refused source value or an unknown old-form word (section 5); this spec has no phase-ordering dependency on it and may land before or after it. Phase 1b here, the API paths, needs no other spec and lands before phase 2. |
| Phase | 8/8 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-24 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

When Ze opens a connection to a server the operator configured, the operator
must have said which local address Ze sends from: an IP address, or `auto`,
which lets the operating system choose. Today eight services have an optional
`source-address`, twelve more have no such setting, and where it is absent
the operating system chooses and nothing says so.

The work is three specs. The split is an agent's arrangement.

| Order | Spec | What it owns |
|-------|------|--------------|
| First | this one | The `source-address` type, and its requirement on every server entry the operator writes: seven of the eight services that have the leaf, and eight of the twelve that have none |
| After it | `plan/release/fixes/spec-no-built-in-servers.md` | No server that the configuration does not name, completion of the known servers, the clock check of `ze doctor`, the AS name lookup zone, and `source-address` on the five services that have a built-in server: `system irr`, PeeringDB, the RIR files, the container registry and Flowtriq |
| After it | `plan/release/fixes/spec-ipsec-local-address-explicit.md` | `local-address` of an IPsec peer Ze connects to |

Thomas's words, in order:

| # | Words | How received |
|---|-------|--------------|
| 1 | "same thing for source IP of outgoing packet, it must be setup" | voice-transcribed |
| 2 | "make auto mandatory and explicit for source IP address. So a user must have the IP or auto, so you cannot have it not clear" | voice-transcribed |
| 3 | "if this "ip source" is a templated yang section we import we should only have to change it in one place and the code where it is usedd" | relayed by another session |
| 4 | "yes when they INITITATE the connection", asked whether the address is set on each server, with two TACACS+ server lines as the example | typed |
| 5 | "We should explicitly configure them but have autocomplete for the known one. By default no DNS servers or no whois server would be contacted without an explicit configuration from the client. So people running the services cannot complain that we are sending traffic to them", asked whether Ze refuses to contact its built-in servers until a source address is written (Choice C-1). Owner: `spec-no-built-in-servers.md` | recorded on the decision page |
| 6 | "Agree. have the same rules, be consistent", asked whether an IPsec peer Ze connects to follows the rule, with a peer that has only `remote-address` as the example (Choice C-2). Owner: `spec-ipsec-local-address-explicit.md` | recorded on the decision page |
| 7 | "For DNS, please make sure we list Google, Cloudflare and things like that and they should have a comment in the autocomplete. For something for the whois". An agent reads the last sentence as: the same for whois. Owner: `spec-no-built-in-servers.md` | voice-transcribed |
| 8 | "so better if we express the concept and the logic of us, wanting to use the source IP used by the listener as the outgoing IP", then, asked how to express reusing a listener binding IP without duplicating it, "Option A (recommended): source-address accepts listener" | voice-transcribed, then selected |
| 9 | "Temporary departure: add ze.log.source-address now (env > config, no hand-wired flag) and let a dedicated follow-up spec derive CLI options automatically for all registered ze.* variables", asked how `ze.log.source-address` should stand against today's automatic CLI-option ruling | selected |

The decision page is `docs/architecture/config/yang-config-design.md`, "Design decisions".
Everything else in this spec is an agent's design.

The goal is one shared setting, on the entry of each server, that a commit, a
reload and `ze config validate` refuse to leave out, while `ze start` keeps
starting and a local account keeps its login.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/config/yang-config-design.md` - the five decisions of 2026-12-22, the shared grouping rule, and how startup leaves a block out
  → Decision: an address or `auto` on each server, required where Ze initiates.
  → Decision: no built-in server, and the same rule for IPsec peers. The two other specs implement these.
  → Constraint: a `refine` cannot change a type, so the IPv4 leaf has its own grouping.
- [ ] `docs/architecture/core-design.md` - Ze always starts
  → Constraint: one entry that cannot be served stays down and the others serve; a reload stays refused.
- [ ] `docs/architecture/aaa-tacacs.md` - what the login chain does when a backend cannot be built
  → Constraint: a backend that fails to build is dropped at start and local accounts still log in; a reload refuses.
- [ ] `docs/architecture/resolve.md` - the DNS client of the router
  → Constraint: Ze must never read `resolv.conf`; the servers come from the configuration or are learned. Lookups through Go's standard resolver still break this, and `spec-names-never-through-resolv-conf.md` corrects them.
- [ ] `docs/architecture/address-group-owner.md` - URL lists
  → Constraint: the owner stores what it fetched and consumers keep the last good copy.
- [ ] `docs/architecture/fleet-config.md` - the hub client block and the first start
  → Constraint: the first start has no configuration, only what `ze init --managed` stored.
- [ ] `docs/architecture/api/architecture.md` - the config sessions of REST, gRPC and gNMI
  → Constraint: the three share one session manager, so a path has one form there: the words gNMI passes today.

### RFC Summaries
- [ ] `standards/rfc/short/rfc2865.md`, `standards/rfc/short/rfc2866.md` - what names the NAS to a RADIUS server
  → Constraint: NAS-IP-Address or NAS-Identifier must be present, or both. Neither is required alone.
- [ ] `standards/rfc/short/rfc5176.md` - a CoA request can name the NAS by its address
  → Constraint: this spec keeps today's answer, error 401 for a request that carries NAS-IP-Address. `plan/post-release/features/spec-rfc5176-remaining-defect-classes.md` (S-3) owns the comparison with this NAS and error 403.

**Key insights:**
- `mandatory true` works inside a list entry and a presence container. Directly inside a plain container it would refuse every configuration that never uses the feature, because the walk enters absent plain containers.
- A missing mandatory leaf outside a registered service block makes `ze start` refuse. RADIUS login, TACACS+, BMP collectors, flow export, NTP and name servers are not registered today, so the refusal and the registration must land together.
- BGP values are inherited, and the mandatory walk does not count an inherited value. `connection local ip` keeps the check it has after inheritance.
- A missing leaf inside a wider registered block removes that wider block. `l2tp` and `service dns-resolver` are registered whole today, so one server without a source would take down all of L2TP or the whole resolver. The leaf needs a registration of its own: the longest matching path wins.
- Removing the servers of a list at start is unsafe when none is left. The L2TP RADIUS plugin refuses a block with no valid server and the LAN resolver refuses to run with nothing to ask, and a plugin that refuses its configuration fails the whole start. NTP and the router's name servers move to servers learned by DHCP. RPKI switches origin validation off.
- `policy address-group` is registered as a definition: at start a failing group is removed, and a firewall rule that names it then refuses the start. A missing source must therefore not count as a failure of the group.
- The start check skips every other section for as long as a failure lies under a definition list. A failure that is kept returns on each pass, so without a correction the other sections would never be checked, and nothing would say so.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/config/yang/coreyang/ze-types.yang` - the two groupings, optional, with no `auto`
- [ ] `internal/core/network/network.go` - `RealDialer.SetSourceAddress`: an empty text means the system chooses, and `auto` is refused as an address
- [ ] `internal/component/config/service_blocks.go` - `RegisterServiceBlock` removes one entry at start, `RegisterClosedBlock` keeps the block and reports it, and an unregistered failure refuses the start
- [ ] `internal/component/config/yang/validator_mandatory.go` - which absent nodes the mandatory walk enters
- [ ] `internal/component/config/validate_sections.go` - `validateCustomSectionsSchema` keeps the result of a `ze:validate` only for the sections in `validatedSections`, which leaves out `bgp`, `flow-export`, `environment` and `policy`. `mandatoryFailures` and `bgpMandatoryFailures` keep a missing mandatory leaf of those sections too
- [ ] `internal/component/config/tree_validators.go` - a registered tree check runs whatever the section. `ValidateCustomSections` runs it for validate, for the commit check of the editor (`ConfigValidator.sectionErrors`) and for each strict load, a reload included. `excludeInvalidServiceBlocks` runs it at start. An entry check reports the path of the entry
- [ ] `internal/component/radius/client.go` - one IPv4 UDP socket for each client, whatever the number of servers
- [ ] `internal/component/radius/aaa.go` - a RADIUS backend that cannot be built adds nothing, so login continues with the next backend
- [ ] `internal/component/tacacs/register.go` - accounting or authorization with no server is an error of the backend
- [ ] `internal/component/aaa/types.go` - `backendRegistry.Build` drops the backend that failed, composes the rest, and returns the error, which a reload refuses on
- [ ] `internal/component/tacacs/cli/main.go` - `ze tacacs show` dials with no source address
- [ ] `internal/component/l2tp/plugins/authradius/nasidentity.go` - NAS-IP-Address from the one source, and NAS-Identifier from the host name only when neither setting is written
- [ ] `internal/component/bgp/plugins/bmp/sender.go` - a source that does not parse is logged and the system's choice is used
- [ ] `internal/component/bgp/reactor/config_nexthop_form.go`, `internal/component/bgp/reactor/reactor_peers.go` - a configured peer without `local ip` is refused; a peer created at run time gets `auto` that nobody wrote
- [ ] `internal/component/bgp/plugins/cmd/peer/create.go` - `create bgp peer`
- [ ] `internal/component/resolve/dns/resolver.go`, `internal/component/config/system/system.go` - name servers as a list of texts, one DNS client for all
- [ ] `internal/plugins/ntp/ntp.go` - reads the servers of the configuration as addresses alone; `internal/plugins/ntp/query.go` opens the socket
- [ ] `internal/plugins/dnsresolver/forward.go`, `internal/plugins/flowexport/sender.go`, `cmd/ze/ze_core_start.go` - how each opens its socket
- [ ] `internal/core/slogutil/syslog.go` - `newSyslogHandler` dials `ze.log.destination` with no source, and writes to standard error when the dial fails
- [ ] `internal/core/crashlog/crashlog.go`, `internal/core/crashlog/seed.go`, `internal/core/crashlog/stderr.go` - a second syslog client. `Init`, or `InitSeed` in the process that prepares a session, reads `ze.log.destination` from the environment, before any configuration is read and whatever `ze.log.backend` says. `redirectStderr` then dials that address with no source and forwards every line of standard error to it, and `writeSyslogCrash` dials it again for a panic. `ApplyLogConfig` puts the configured destination in the environment of the daemon, so each forked plugin and the daemon that a self-update re-executes do both
- [ ] `internal/core/slogutil/slogutil.go` - `ApplyLogConfig` sets a key only while it is unset, on each load of the configuration, a reload included
- [ ] `internal/component/mtu/cmd/mtu.go` - `referenceAddress` answers `reference-address`, else the first `system name-server`. `internal/component/mtu/cmd/run.go` (`measureReference`) then sends ICMP to that address, and `internal/component/mtu/cmd/search.go` (`openWireProber`) opens the socket with no local address, so the system chooses it
- [ ] `internal/component/config/system/nameservers.go` - publishes the configured name servers to `show mtu`, as texts
- [ ] `internal/component/web/page_services.go` - the TACACS+ form posts the block-level `source-address`; the MCP form posts the authorization server and has no field for a source
- [ ] `internal/component/web/handler_config_form.go` - `parseConfigFormFields` refuses the whole request when one `field:` name is no leaf
- [ ] `internal/component/web/component_workbench_form.templ` - the entries of a list field are posted without the `field:` prefix, so the handler ignores them: no form edits a server entry
- [ ] `internal/component/web/page_ip_dns.go` - the DNS form shows the `name-server` leaf-list in such a list field
- [ ] `internal/component/web/handler_config_entry.go` - the dialog that adds an entry writes `auto` in each `ze:suggest` leaf left blank whose type accepts the word. BGP `connection/local/ip` is the one such leaf, for a peer and for a group's peer
- [ ] `internal/exabgp/migration/env.go` - `MapEnvToZe` copies the ExaBGP `log.destination` unchanged into `environment log destination`, whatever it means in ExaBGP, with no source. It writes nothing for an empty value
- [ ] `internal/component/config/mcp_target.go` - `KeepCredentialFix` prints the lines that set the authorization server
- [ ] `internal/core/networkinstance/interface_use.go`, `internal/component/config/infra/interface_use_coverage_test.go` - each of the eight services registers the config path of its `source-address`, and a commit refuses an address that only an interface of a named network instance holds. A test walks the schema for a leaf nobody registered. Both files belong to `plan/post-release/features/spec-vrf-3-linux-instances.md` and are now in main (211ef27576, e5965e4911)
- [ ] `internal/component/api/config_session.go`, `internal/component/api/requests.go` - `Set` and `Delete` of an API config session take one text and split it at every dot (`splitPath`), so a list key that holds a dot is cut into pieces. `SetSegments` and `DeleteSegments` take the words already apart
- [ ] `internal/component/api/rest/server.go`, `internal/component/api/rest/convert.go` - a REST set reads `path` as one text. A REST delete joins the parts of the URL with dots, and the session then splits them again
- [ ] `api/proto/ze.proto`, `internal/component/api/grpc/server.go`, `internal/component/api/grpc/convert.go` - `ConfigSetRequest` and `ConfigDeleteRequest` carry `path` as one text
- [ ] `internal/component/gnmi/set.go` - the only caller of `SetSegments` and `DeleteSegments`
- [ ] `internal/component/cli/editor_commands.go` - `refuseUnknownSetting` accepts any last word the schema holds. A set on the name of a list is therefore answered as done, and stores a value that no reader of the list sees. `SetValue` of a presence container is a real use: the SSH editor writes `true` there
- [ ] `internal/component/config/archive/cmd/archive.go` - when no archive is configured, the archive command prints `set system archive <name> location <url>`
- [ ] `internal/component/tacacs/client.go` - `allServersFailed` prints `set system authentication tacacs server <address> key <shared secret>` for a client with no server. The lines of `serverFailure.fix` change a server that exists

**What `0.0.0.0` and `::` do today**, read at each reader on 2026-12-22. No
reader of a `source-address` refuses them:

| Reader | Result today |
|--------|--------------|
| Shared TCP dialer (TACACS+, RPKI, BMP, hub client, IRR) | Accepted, and the system chooses the address, as with nothing written |
| Flow export | The same, on its own UDP socket |
| RADIUS login | `0.0.0.0`: the system chooses, and each request carries NAS-IP-Address 0.0.0.0, which identifies no router. `::` is no IPv4 address, and the client's socket is IPv4 only |
| L2TP RADIUS | `0.0.0.0`: as for login, and with no `nas-identifier` written the request carries no NAS-Identifier either. `::` is refused, because the leaf is IPv4 |
| BGP `connection local ip` | Accepted. Ze dials from the system's choice. With `accept true` it also listens on every address, at the peer's port (`Reactor.listenerSpecs`), while `auto` opens no listener |
| `create bgp peer` `local-address` | Accepted, with the result of the row above |

A search of the tests, `docs/`, the website, the Go code and the wiki found no
`source-address` with either value. One test writes `local ip 0.0.0.0` for BGP:
`test/plugin/bus-dynamic-peer.ci`, in dynamic groups that accept and never dial.
Every other `ip 0.0.0.0` or `ip ::` found is the listen address of a service.

**Behavior to preserve:**
- An address written today is the source of the packets, for each of the eight services that have it.
- BGP peers: `connection local ip` keeps its place, its two forms, its inheritance and its refusals. `0.0.0.0` and `::` stay accepted for a peer or group with `accept true`, which then listens on every address.
- The login chain, its order, and `strict-fallback`.
- Servers learned from DHCP, PPP and router advertisements stay in use.
- `file://` archives, local syslog and Unix-socket syslog need no source address.

**Behavior to change:**
- A server entry with no source address is refused at validate, commit and reload. At start it stays in the configuration, Ze does not contact the server, and the report gives the fix.
- RADIUS login, L2TP RADIUS and TACACS+ state the address on each server.
- `system name-server` becomes a list whose entries carry the address.
- Eight services gain the setting: the router's name servers, the LAN DNS resolver, NTP, archive, address-group `url` lists, the update check, the MCP authorization server and syslog.
- RADIUS login takes an IPv4 source only. Today its leaf accepts an IPv6 address, which its IPv4 socket cannot bind.
- BMP no longer falls back, `create bgp peer` and the web dialog that adds a peer no longer invent `auto`, and `ze tacacs show` uses the written address.
- `show mtu` probes a name server only from the source written on its entry.
- The web form for TACACS+ loses its `source-address` field, and the one for MCP gains one.
- `source-address 0.0.0.0` and `source-address ::` are refused, because they are a second spelling of `auto`. BGP `local ip` refuses them only with `accept false`.
- REST and gRPC name a configuration path as a list of words, so a key that holds a dot can be named. The dotted text goes.
- A set that ends on the name of a list, or of a plain container, is refused on every interface. Today it is answered as done and changes no entry.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Shared source grouping | `internal/component/config/yang/coreyang/ze-types.yang`, `source-address` and `ipv4-source-address` | One optional leaf used by eight services | Extends: the type gains `auto` and the leaf becomes mandatory, in this one place |
| BGP address or `auto` | `internal/component/bgp/yang/ze-bgp-conf.yang`, `connection local ip` | A union written in place | Replaces the written union with the shared type; the behavior is unchanged |
| Shared dialer | `internal/core/network/network.go`, `RealDialer` | Binds an address and a network instance on a TCP connection | Extends: the source becomes a parsed value, and UDP callers use the same value |
| Mandatory walk | `internal/component/config/yang/validator_mandatory.go` | Refuses an entry with no value for a mandatory leaf | Extends nothing: it already does the work inside list entries |
| Scoped validators | `internal/component/config/tree_validators.go`, `RegisterEntryTreeValidator` and `RegisterScopedTreeValidator` | An owner refuses its own block, in any section | Extends: every owner registers the shared source check for its servers, on a list or on a single-server block. An entry check reports the path of the entry today, and this one reports the path of the leaf |
| `ze:validate` in YANG | `internal/component/config/validate_sections.go`, `validatedSections` | A value check named in the schema, kept only for the sections of that list | Does not apply: RPKI, BMP, flow export, NTP, syslog, MCP and address groups are outside the list. A tree check reaches them all, so this spec does not wait for AC-1 of `plan/release/fixes/spec-validation-walks-every-schema-section.md` |
| Service blocks | `internal/component/config/service_blocks.go` | Leaves one entry out at start and reports it. A closed block accepts a fixed path or a list path only | Extends: a closed block can name one leaf below a list entry, each owner registers that leaf, and a kept failure no longer hides the other sections (section 5) |
| Login chain | `internal/component/aaa/types.go`, `backendRegistry.Build` | Drops a backend that fails to build | Does not change: it already keeps local login |
| Name server selection | `internal/core/dnssource/record.go` and `system.ProcessResolvers` | Selects among configured and learned servers: under `first-usable` the first class that holds an address wins | Extends: a configured server carries its source, and one with no source still counts for its class but is never asked |
| Network instance check | `internal/core/networkinstance/interface_use.go`, `RegisterInterfaceUse` | Refuses, at commit, a source address that only an interface of a named network instance holds. Each owner registers the path of its leaf | Extends: the registrations follow the leaf to its new place, and the new places are registered (section 4) |
| Web service forms | `internal/component/web/handler_config_form.go`, `parseConfigFormFields` | Resolves each posted field against the schema, and refuses the save when one names no leaf | Does not change: the forms change (section 3), and a test resolves every field they post |
| Path words of an API config session | `internal/component/api/config_session.go`, `SetSegments` and `DeleteSegments` | gNMI passes the words of a path, so a key may hold a dot. REST and gRPC pass one text, which is split at every dot | Extends: REST and gRPC pass words too, and the split goes (section 3) |
| Setting name check | `internal/component/cli/editor_commands.go`, `refuseUnknownSetting` | Refuses a path the schema does not hold, for the web interface, REST, gRPC, gNMI and `load` | Extends: it also refuses a set whose last word is a list or a plain container (section 3) |
| Env var registry | `internal/core/env/registry.go`, `env.MustRegister` | Registers canonical `ze.*` keys for dot/underscore lookup and `InvalidValues` | Extends: registers `ze.log.source-address` beside `ze.log.destination` |
| Log env propagation | `internal/core/slogutil/slogutil.go`, `ApplyLogConfig` and `logConfigEntries` | Copies `environment log` keys to process and forked-plugin env without overwriting an already-set env var | Extends: adds an explicit `source-address` case so it exports `ze.log.source-address` instead of being read as a log level |
| MCP bind-remote loopback clamp | `internal/component/config/loader_extract.go` | Clamps every `environment mcp server` entry to `127.0.0.1` when `bind-remote` is `false` | Does not change: Option A listener resolution on `environment mcp` uses that same effective binding address |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Every service that contacts a configured server states the source address of its packets" | agrees | The design implements it, with a refusal that names the setting |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "The source address of the row above is set on each server, not once for the service" | agrees | The leaf moves onto each `server` entry, and listeners need none |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Ze has no built-in server. It contacts no outside service" | agrees | This spec adds no default server, and a server without a source is never replaced by a known one. `spec-no-built-in-servers.md` removes the built-in servers that exist today |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | The type that rule needs is made here. `spec-ipsec-local-address-explicit.md` applies it to the peer |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Completion lists the well-known public DNS servers" | agrees | `name-server` becomes a list here, and its key stays the address. `spec-no-built-in-servers.md` makes completion offer the known servers for that key |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "When the same YANG structure or type is needed in two places, factor it into a reusable grouping or typedef" | agrees | One type and two groupings serve every service and BGP |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "outbound `source-address` also accepts `listener` to send from the listener's binding address without duplicating it" | agrees | Section 1 adds the two listener-aware groupings and section 3 applies Option A (`source-address listener` and mutually exclusive `source-listener <name>`) on `service dns-resolver`, `environment mcp` and `l2tp auth radius`. Outbound-only services keep `<ip \| auto>` |
| docs/architecture/resolve.md | Design decisions | resolve | "Ze CLI commands obtain their DNS servers from the local Ze configuration rather than from the host's DNS" | agrees | `system name-server` becomes a list carrying each server's source and adds no reader of the host's DNS. Moving lookups and CLI commands off Go's resolver belongs to `spec-names-never-through-resolv-conf.md` |
| docs/architecture/resolve.md | Design decisions | resolve | "Local CLI DNS configuration lives in the standard `ze.conf` (using `system { name-server ...; }`), not in a separate client-only file" | agrees | `system name-server` stays in standard `ze.conf` as a list carrying each server's source; no client-only DNS file is added |
| docs/architecture/config/environment.md | Design decisions | config | "Whenever a setting has an environment variable, precedence is strictly: (1) environment variable, (2) command-line option, (3) configuration (then default, if any). Every registered environment setting automatically exposes a matching command-line option derived from its name rather than wiring flags one by one. In Thomas's words (voice-transcribed, 2026-12-24; "common lag" for "command-line", "he should" for "it should"): "Having a common lag argument to override it is a good idea. It should be first environment, second command line, third configuration. Make a rule of that layering of how a user can change settings when it's an environment. All environments should probably lead to an automatic command line option matching it automatically. Yes, he should and make a rule of it so that it's always the case when we have one."" | departs | Temporary departure approved by Thomas on 2026-12-24 (precedence order also superseded by the third 2026-12-24 row below): registers `ze.log.source-address` beside `ze.log.destination` (preserving `env > config` via `ApplyLogConfig` and wiring no hand-coded CLI flag), while automatic CLI-option derivation for every registered `ze.*` variable belongs to a dedicated follow-up spec |
| docs/architecture/config/environment.md | Design decisions | config | "Configuration settings remain in their own configuration blocks rather than being placed under `environment { ... }` solely to expose an environment variable" | agrees | Every service keeps its source setting in its own configuration block; only `environment log source-address` sits beside existing `environment log destination` under `environment { log { ... } }` because `crashlog` reads it before configuration is loaded; `ze.log.source-address` is registered with `env.MustRegister` so `internal/core/env` recognizes dot and underscore spellings (dot winning over underscore) as a known `TypeString` key (same as `ze.log.destination`; `crashlog` writes to real stderr naming `ze.log.source-address` when a host destination lacks a usable source, while the general boot-time `ze.*`/`ZE_*` scanner belongs to the follow-up env/CLI spec) |
| docs/architecture/config/environment.md | Design decisions | config | "Syslog accepts hostnames as well as addresses (resolving them through Ze's own DNS client once available, never via `/etc/resolv.conf`)" | agrees | Hostnames in `environment log destination` stay accepted here (section 4 treats any non-socket, non-stream text as a host destination and section 2 checks the source family against resolved addresses when dialing); moving hostname resolution off Go's resolver and adding the bounded in-memory syslog buffer, CLI access and flush-on-online belong to `spec-names-never-through-resolv-conf.md` |
| docs/architecture/config/environment.md | Design decisions | config | "The precedence order in the first 2026-12-24 row above is superseded: precedence is strictly (1) command-line option, (2) environment variable, (3) configuration (then default, if any), while automatic command-line options derived from environment settings stay required. When two overlapping environment keys are set for the same setting (such as dotted and underscore spellings, or canonical and alias keys), Ze raises a warning (`WARN`) while dot still takes priority over underscore. When a higher-priority layer overrides a lower-priority layer (such as a command-line option overriding an environment variable or configuration), Ze logs that at informational (`INFO`) level, never as a warning. In Thomas's words (voice-transcribed, 2026-12-24; "client" for "CLI"): "Again, if there is an overlap of two keys for the same thing, we should raise it as a warning. Also we should inform that an environment value was overrided by a conf a command line argument, but that is normal. Use case, it should not be flagged as something worrisome, it should just informational." and "No, the client is first, the env is second, the config is third."" | departs | Same temporary departure approved by Thomas on 2026-12-24: `ze.log.source-address` keeps `env > config` via `ApplyLogConfig` with no hand-coded CLI flag; automatic CLI-option derivation (under `CLI > env > config`), overlapping-key `WARN` and cross-layer `INFO` logging belong to the dedicated follow-up env/CLI spec |
| docs/architecture/config/environment.md | Design decisions | config | "An environment-only bootstrap variable (with its automatic matching command-line option under `CLI > env` precedence, beside existing `ze.config.dir`)" | agrees | Not touched: this spec adds no default-config-file selector |
| docs/architecture/core-design.md | Design decisions | internal/core | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | Every source leaf is registered as a closed block, except `system update-check` and `environment mcp`, which stay excluded whole as service blocks; the entry stays, only that server is not contacted, and no plugin receives a configuration it would refuse. A value the YANG type refuses and text the schema does not know are refused at parse time and lead to the rescue of `spec-start-from-an-accepted-configuration.md` (or exit 1 when no earlier configuration can run), and a file in the old form meets that (R-2) |
| docs/architecture/core-design.md | Design decisions | internal/core | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | No essential service loses configuration: every entry stays in the tree, and a `url` group without a source stays defined, so no firewall rule is left out |
| docs/architecture/aaa-tacacs.md | Design decisions | tacacs, radius | "A RADIUS or TACACS+ server that stops answering is handled as Nokia SR OS handles it" | agrees | A server without a source is never asked and never checked in the background: it is reported as not configured completely, not as silent. With no usable server a login goes to the next backend, as when every server is down |
| docs/architecture/resolve.md | Design decisions | resolve | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | The configured list changes shape, and this spec adds no reader of the file. The lookups that still reach it through Go's resolver belong to `spec-names-never-through-resolv-conf.md` |
| docs/architecture/config/yang-config-design.md | 11. Network Endpoints | config | "The local address a service sends from is the leaf `source-address`" | agrees | The leaf keeps its name and shared groupings (`source-address`, `ipv4-source-address`, and the listener-aware groupings `listener-source-address` and `ipv4-listener-source-address` with companion `source-listener`) |
| docs/architecture/fleet-config.md | Configuration | managed | "Optional local source IP for outbound hub connections" | departs | The value becomes an address or `auto`, and it is required |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "we should use/store the hash of the yang we pre-compiled" | agrees | The YANG of every service here changes, so its hash changes and the old cache is not used |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "A fresh download generates the built-in YANG cache on its first build" | agrees | The next build generates the cache from the changed YANG, and no generated file is committed |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "The interactive CLI and config editor follow shell key conventions" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "The settings a client gives feature X" | agrees | The module that defines each server entry carries its source, so a build without that feature has no such leaf |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | Not touched: BFD is outside |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "offers adoption when it opens" | agrees | Editor sessions are not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "The adoption offer is by identity (account and origin)" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Adopting requires the `config set` permission" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Only the sessions of the same user and the same origin" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "The config editor's session verbs are verb first" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "The allow and deny source lists of a service are checked by the service itself" | agrees | Those lists concern connections Ze receives, and this setting those it opens |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "WireGuard, whose socket the kernel holds" | agrees | WireGuard is outside this design for the same reason |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "is Ze's one named list of addresses and prefixes" | agrees | A source is one address, not a list, so it names no group |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | A `url` group without a source is refused at commit before any rule names it. At start its stored list is enforced, and with none stored the firewall holds the table back, as it does today for a list not fetched yet |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "may stand alone in any address list and means nobody" | agrees | The source is not an address list |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "A deny, drop or reject rule whose own address list is the literal" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "is superseded where it refuses a blocking rule naming a group" | agrees | A `url` group not fetched yet is not a group defined empty: the firewall holds its table back, with or without a source |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Every named definition a config references by `@name` lives under `policy`" | agrees | The list's source sits in the `policy` entry that has the URL |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "An address group names each source of its members by the form of its entries" | agrees | `source-address` is not a member source. It qualifies `url` |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "A list may name a defined empty group alongside other members" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | The names are kept |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "A nonempty group with no address of the table" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "The longest matching prefix wins across service" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Equal-length matches on both service lists deny access" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "A management access change that would lock out the committing session" | agrees | Not touched: a source address closes no listener |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | A missing source is not an invalid group definition, so it must not remove the group as `RegisterDefinitionBlock` does today. The leaf is a closed block of its own (section 5): the group stays defined and only its download does not run |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Investigate chained set lookups and XFRM marks" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "An address group has at most one membership source among" | agrees | Not changed: the new leaf adds no member |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "accepts HTTP and HTTPS without a scheme warning" | agrees | Both schemes take the source |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Use the group-level `invert yes` modifier" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Refuse inversion on an empty placeholder" | agrees | An inverted `url` group with no source and no stored list has unavailable data. The firewall holds its table back, so the group never matches everyone |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "The 2026-12-12 row above is narrowed under the Linux" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "address-pair-group <name>" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Not touched: an external group is filled by another program |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "The two 2026-12-18 rows above are superseded" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "for the fixed MSS in firewall and policy routing rules" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "a command path names the subject and stops" | agrees | No pipe or view changes |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "It may narrow that answer, extend it, transform it" | agrees | Not touched: no pipe operation changes |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "reserve storage for its restart marker before it is needed" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "a record holding scalar keys beside a nested list renders" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "are retired into `show bgp`" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "are declarative through configuration editing" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "Each operational subject owns one rich, logically nested data tree" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "are standard pipe commands across subjects" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "fits the terminal horizontally" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "Identity-keyed maps no longer exist in" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "Carry both fields with distinct meanings on all five" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "Uniform route payload shape and pipe lookup" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "declares one default selector: one of its" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "When the one word typed after a command names a view that command registers" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "A word left over after a command's declared grammar" | agrees | `create bgp peer` keeps its declared keywords. `local-address`, which is one of them, becomes required and also takes `auto` |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "Every command declares, for each of its" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "key has the BGP address family as its type" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | `create bgp peer` without a local address is refused with no transition |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "A command may not register a view" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "A configured object whose name is the word of a child command" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "is an IP form and only an IP form" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "is pre-processing: it narrows the command's own data" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "The BGP peers are their own subject" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "answers the peer rows themselves, a list, not the overview record" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "answers the BGP summary as the summary command of the other NOSes does" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "the state cell of each peer of" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "A transition row of" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | No key is added |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "the default key is `name`" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "we also want to be able to filter per the destination ip (ip)" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "selects peers in remote AS 65001" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "selects a configured name only" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | bgp/plugins/cmd/peer | "A named commit holds announcements through its own action" | agrees | Not touched |
| docs/architecture/plugin/rib-storage-design.md | Design decisions | bgp/plugins/rpki | "The RIB owes no order between different prefixes it sends together" | agrees | Not touched: only the RTR connection changes |
| docs/architecture/plugin/plugin-system.md | Design decisions | plugin | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | An external program whose module uses the shared grouping declares the mandatory leaf, so an offline check refuses its entry without a source |
| docs/architecture/mcp/overview.md | Design decisions | mcp | "MCP gives no access to a caller that did not log in" | agrees | An authorization server Ze may not contact gives no login, so access stays closed |
| docs/architecture/fleet-config.md | Design decisions | managed | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | Not touched: that is the listener |
| docs/architecture/fleet-config.md | Design decisions | managed | "Allow first provisioning and later edits from the device" | agrees | The first configuration must state the source in its hub entry |
| docs/architecture/hub-architecture.md | Design decisions | cmd/ze/hub | "Start interfaces first, then configured SSH independently of BGP" | agrees | Interfaces hold their addresses before a service binds one |
| docs/architecture/hub-architecture.md | Design decisions | cmd/ze/hub | "Start eligible routing protocols in ascending order of configured" | agrees | Not touched |
| docs/architecture/hub-architecture.md | Design decisions | cmd/ze/hub | "Start configured SSH without waiting for VPP firewall programming" | agrees | Not touched |
| docs/architecture/hub-architecture.md | Design decisions | cmd/ze/hub | "Stagger eligible routing protocol starts by one second" | agrees | Not touched |
| docs/architecture/hub-architecture.md | Design decisions | cmd/ze/hub | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | An address added in the same commit is applied before the service that uses it |
| docs/architecture/hub-architecture.md | Design decisions | cmd/ze/hub | "Order BGP in the routing configuration apply sequence by" | agrees | Not touched |
| docs/architecture/address-group-owner.md | Design decisions | addressgroup | "with an address group: a list fed by DNS names" | agrees | A `dns` group uses the router's name servers and needs no source of its own |
| docs/architecture/address-group-owner.md | Design decisions | addressgroup | "Move the bounded change log for sourced address groups" | agrees | Not touched |
| docs/architecture/config/syntax.md | Design decisions | config | "The short form at the edge of the tree is a screen display only" | agrees | The `name-server` list prints by the ordinary rules |
| docs/architecture/config/syntax.md | Design decisions | config | "A list the printer groups into one multi-entry block" | agrees | `name-server` follows it with no special case |
| docs/architecture/config/syntax.md | Design decisions | config | "A validation hint whose line is the line that opens a context" | agrees | The refusal of an entry is such a hint |
| docs/architecture/config/syntax.md | Design decisions | config | "A deactivated list entry never shares its key with another entry of the same list" | agrees | It holds for `name-server` once it is a list |
| docs/architecture/config/syntax.md | Design decisions | config | "refuses a config name the folder's store holds as a stored config" | agrees | Not touched |
| docs/architecture/config/syntax.md | Design decisions | config | "of a BGP peer, a group and a dynamic group holds `password` alone" | agrees | Not touched |
| docs/architecture/config/syntax.md | Design decisions | config | "A BGP configuration where the address of a single peer is inside the `range` of a dynamic group is refused" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | Not touched: a missing source is no data-plane mismatch |
| docs/architecture/core-design.md | Design decisions | internal/core | "The VPP firewall verifier, not a YANG annotation" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "Every data-plane selector names the plane it programs" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "are BGP engine steps compiled into" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "explicit next-hop sets" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "Explicit next-hop addresses in" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "Every automatic filter-chain member Ze inserts" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "The rule of 2026-11-23 above, that a configuration which holds a feature" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "Each plugin registers its own implied entry in" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "ze keeps only the management plane running" | agrees | A missing source never makes a plugin refuse its configuration: the plugin receives every server, and does not contact the one without a source (section 5) |
| docs/architecture/core-design.md | Design decisions | internal/core | "Keep existing plugin failure handling" | agrees | Kept |
| docs/architecture/core-design.md | Design decisions | internal/core | "reaches the peers without the reactor lock" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "An incomplete BGP peer definition, an undecodable peer family" | agrees | A peer without `local ip` keeps this handling |
| docs/architecture/core-design.md | Design decisions | internal/core | "An accepted configuration commit retries every BGP neighbour" | agrees | A changed `local ip` re-establishes its session as today |
| docs/architecture/core-design.md | Design decisions | internal/core | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | The firewall matches of the same name are other settings and stay |
| docs/architecture/core-design.md | Design decisions | internal/core | "Table-0 MPLS ingress pushes flow through" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | They judge commands when no TACACS+ server is usable at start |
| docs/architecture/core-design.md | Design decisions | internal/core | "A BGP prefix-list entry may name an address group" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused" | agrees | A source value the YANG type refuses and an unknown old-form word are refused at parse time and lead to the rescue of `spec-start-from-an-accepted-configuration.md`, never to a left-out block; a missing source, `0.0.0.0`/`::` and a family mismatch are post-parse checks that keep the entry closed without touching policy routes |
| docs/features/interfaces.md | Design decisions | internal/core/network | "claims every discovered device by default" | agrees | Not touched |
| docs/features/interfaces.md | Design decisions | internal/core/network | "takes only an explicit answer" | agrees | Not touched |
| docs/features/interfaces.md | Design decisions | internal/core/network | "are declarative through configuration" | agrees | Not touched |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | internal/core/network | "Ze excludes BGP route-flap dampening (RFC 2439)" | agrees | Not touched |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | internal/core/network | "runs the first flip immediately, then coalesces bursts" | agrees | Not touched |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | internal/core/network | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | Not touched |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | internal/core/network | "A peer's link scope is published by the watch fan-out" | agrees | Not touched |
| docs/architecture/route-selection.md | Design decisions | bgp/reactor | "The BGP RIB resolves next hops against directly connected networks" | agrees | Not touched |
| docs/architecture/update-building.md | Design decisions | bgp/reactor | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | Not touched |
| docs/architecture/update-building.md | Design decisions | bgp/reactor | "A condition-flip rebuild of a direct row" | agrees | Not touched |
| docs/architecture/testing/interop.md | Design decisions | radius, slogutil | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | The new scenarios need no other capability |
| docs/architecture/testing/interop.md | Design decisions | radius, slogutil | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| docs/architecture/testing/interop.md | Design decisions | radius, slogutil | "Repair the scoped VPN helper startup race in spec #4" | agrees | Not touched |
| docs/features/dns-resolver.md | Design decisions | dnssource | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | The configured servers change shape and this spec adds no reader of the file. The file Ze writes still receives the addresses alone |
| docs/architecture/api/process-protocol.md | Design decisions | dnssource, config/system | "Every engine operation names the message it carries" | agrees | Not touched |
| docs/architecture/api/process-protocol.md | Design decisions | dnssource, config/system | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | The `system-dns` snapshot gains a member and keeps its delivery |
| docs/architecture/api/process-protocol.md | Design decisions | dnssource, config/system | "a plugin that only an optional dependency edge loads" | agrees | A server without a source stays in the delivered section and is not contacted, so it causes no plugin failure |
| docs/architecture/api/process-protocol.md | Design decisions | dnssource, config/system | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Not touched |
| docs/architecture/config/system-update.md | Design decisions | config/system | "A Ze release is named YY.WW.DR" | agrees | Not touched |
| docs/architecture/config/system-update.md | Design decisions | config/system | "is the build's number within its UTC day" | agrees | Not touched |
| docs/architecture/appliance/self-update.md | Design decisions | config/system | "The automatic update is for Linux only" | agrees | The check's source follows the same limit |
| docs/architecture/api/architecture.md | Design decisions | bgp, cmd/ze/hub | "modifies an existing config line" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | bgp, cmd/ze/hub | "Everything on the bus is a participant named by its configuration path" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | bgp, cmd/ze/hub | "list written on a participant replaces the destinations" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | bgp, cmd/ze/hub | "list limits who may address a participant" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | bgp, cmd/ze/hub | "A send and a receive allow-list of message names" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | bgp, cmd/ze/hub | "compile into one filter per participant" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | bgp, cmd/ze/hub | "The bus does not arbitrate between participants" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | bgp, cmd/ze/hub | "One display shows every registered default beside what the operator wrote" | agrees | Not touched: the source has no default |
| docs/architecture/api/architecture.md | Design decisions | bgp, cmd/ze/hub | "Keep allowing plaintext gNMI on loopback" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | bgp, cmd/ze/hub | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | A server Ze does not contact gives no login |
| docs/architecture/api/architecture.md | Design decisions | bgp, cmd/ze/hub | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | bgp, cmd/ze/hub | "An origin NLRI that carries an explicit `path-information`" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | bgp, cmd/ze/hub | "The dissemination role graph is compiled once per input generation" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | bgp, cmd/ze/hub | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | How a session records and commits its changes stays. What changes is how REST and gRPC name a path: by words, as gNMI does, so an entry keyed by an address can be set and deleted there. The commit refuses a missing source on each interface |
| docs/architecture/bgp/structural-forwarding.md | Design decisions | bgp/reactor | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | Not touched |
| docs/architecture/meta/role.md | Design decisions | bgp/reactor | "Follow the RFC, BIRD and FRR for a private-ASN OTC" | agrees | Not touched |
| docs/architecture/exabgp-bridge.md | Design decisions | bgp/reactor | "answers a route refresh the way ExaBGP does" | agrees | Not touched |
| docs/architecture/exabgp-bridge.md | Design decisions | bgp/reactor | "Use the 5.0 format for API 4 neighbor inspection" | agrees | Not touched |
| docs/architecture/exabgp-bridge.md | Design decisions | bgp/reactor | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | A peer such a script creates states its local address, as any caller does |
| docs/architecture/exabgp-bridge.md | Design decisions | bgp/reactor | "The routes of a migrated ExaBGP script skip the RIB" | agrees | Not touched |
| docs/architecture/exabgp-bridge.md | Design decisions | bgp/reactor | "ExaBGP wrapper endpoints request `base64`" | agrees | Not touched |
| docs/architecture/bgp/filter-irr.md | Design decisions | bgp/reactor | "A peer filtered by IRR does not start until its list is downloaded" | agrees | Not touched: the source of `system irr` belongs to `spec-no-built-in-servers.md` |
| docs/architecture/bgp/filter-irr.md | Design decisions | bgp/reactor | "Lists refresh at the configured interval" | agrees | Not touched, for the same reason |
| docs/guide/graceful-restart.md | Design decisions | bgp | "Graceful Restart and Long-Lived Graceful Restart use symmetric" | agrees | Not touched |
| docs/guide/graceful-restart.md | Design decisions | bgp | "Preserve LLGR_STALE on every further advertisement" | agrees | Not touched |
| docs/guide/graceful-restart.md | Design decisions | bgp | "Toward an IBGP neighbour without LLGR" | agrees | Not touched |
| docs/architecture/rib/unified-locrib.md | Design decisions | bgp | "The RIB code the reactor code are based on the same commit compile" | agrees | Not touched |
| docs/architecture/fleet-alarms.md | Design decisions | managed | "For a declared device that has never connected" | agrees | A device whose hub entry has no source does not connect, and this alarm shows it |
| docs/architecture/cli/command-completion.md | Design decisions | cmd | "key that declares a value check completes its value from that declaration" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | cmd/ze | "An install of Ze that is not a package lives under /usr/local" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | cmd/ze | "The launcher runs the latest installed version" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | cmd/ze | "The systemd unit that ze install systemd writes runs the launcher" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | cmd/ze | "Old versions are kept: installing a version removes no other" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | cmd/ze | "The version commands take the spelling the CLI grammar requires" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | cmd/ze | "There is no install.sh" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | cmd/ze | "Ze does not require root to run" | agrees | Binding a source needs no privilege |
| docs/architecture/cli/plugin-modes.md | Design decisions | cmd/ze | "A first-release version directory holds ze alone" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | cmd/ze | "On vendor Linux kernels, the generated ze.service unit emits" | agrees | Not touched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | addressgroup | "Static policy groups hold values without per-entry expiry" | agrees | Not touched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | addressgroup | "All firewall tables referencing a dynamic policy group share its learned addresses" | agrees | Not touched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | addressgroup | "Refresh the shared expiry of a learned address" | agrees | Not touched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | addressgroup | "The 2026-12-13 cross-table row above is narrowed" | agrees | Not touched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | addressgroup | "Preserve learned `dynamic` group entries" | agrees | Not touched |
| docs/architecture/web-interface.md | Design decisions | cmd/ze/hub | "No default: refuse to start Looking Glass unless auth-mode" | agrees | Not touched |
| docs/architecture/web-interface.md | Design decisions | cmd/ze/hub | "Login form + session cookie" | agrees | Not touched |
| docs/architecture/web-interface.md | Design decisions | cmd/ze/hub | "Gate the JSON API under the same per-user authentication" | agrees | Not touched |
| docs/architecture/web-interface.md | Design decisions | cmd/ze/hub | "Enforce each authenticated user's RBAC profile" | agrees | Not touched |
| docs/architecture/web-interface.md | Design decisions | cmd/ze/hub | "A browser that presents no credential to the web UI" | agrees | Not touched |
| docs/architecture/web-interface.md | Design decisions | cmd/ze/hub | "The shared-secret authentication mode" | agrees | Not touched |
| docs/architecture/web-interface.md | Design decisions | cmd/ze/hub | "The looking glass is a public service" | agrees | Not touched |
| docs/architecture/web-interface.md | Design decisions | cmd/ze/hub | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Not touched |
| docs/architecture/plugin/feature-gates.md | Design decisions | plugin | "is a dependent gate of `ze_bgp`" | agrees | Not touched |
| docs/architecture/plugin/feature-gates.md | Design decisions | plugin | "Every shipped optional feature is default-on and compile-out-able" | agrees | Each check is registered by its own feature, so it leaves with it |
| docs/architecture/storage-backends.md | Design decisions | cmd/ze/hub | "Configuration restore uses the active saved filter records" | agrees | Not touched |
| docs/architecture/storage-backends.md | Design decisions | cmd/ze/hub | "During a live configuration restore, stage the selected configuration" | agrees | A restored file without the setting is refused, as a commit is |
| docs/architecture/storage-backends.md | Design decisions | cmd/ze/hub | "Keep the BGP graceful-restart marker beside the database" | agrees | Not touched |
| docs/architecture/cli/command-namespacing.md | Design decisions | cmd | "The token-position rule for operational commands stays unchanged" | agrees | Not touched |
| docs/architecture/cli/command-namespacing.md | Design decisions | cmd | "The BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | Not touched |
| docs/architecture/pki/tls-listeners.md | Design decisions | cmd/ze/hub | "The looking glass may serve plain HTTP" | agrees | Not touched |
| docs/architecture/pki/tls-listeners.md | Design decisions | cmd/ze/hub | "The web and looking glass use the shared `listenerTLSMaterial` precedence" | agrees | Not touched |
| docs/architecture/pki/tls-listeners.md | Design decisions | cmd/ze/hub | "A certificate that cannot be presented never stops ze from starting" | agrees | A missing source follows the same principle |
| docs/architecture/pki/tls-listeners.md | Design decisions | cmd/ze/hub | "In `open` mode the RFC 8522 API" | agrees | Not touched |
| docs/architecture/fleet-interface.md | Design decisions | cmd/ze/hub | "The proposed alarm defaults apply together" | agrees | Not touched |
| docs/architecture/fleet-interface.md | Design decisions | cmd/ze/hub | "Thomas chose the following rule for Resource high at reconnect" | agrees | Not touched |
| docs/architecture/fleet-interface.md | Design decisions | cmd/ze/hub | "When a critical alarm becomes visible again" | agrees | Not touched |
| docs/architecture/fleet-interface.md | Design decisions | cmd/ze/hub | "For Force complete on a staged rollout" | agrees | Not touched |
| docs/architecture/fleet-interface.md | Design decisions | cmd/ze/hub | "Add the device Alarms tab" | agrees | Not touched |
| docs/architecture/fleet-interface.md | Design decisions | cmd/ze/hub | "Do not build the fleet interface in ze by default" | agrees | Not touched |
| docs/architecture/provisioning/image-server.md | Design decisions | cmd/ze/hub | "An enabled image server names the interfaces it listens on" | agrees | The image server is a listener and does not change. The reason of that decision, that nothing happens which the operator did not write, is also the reason `auto` must be written |
| docs/architecture/ike/ipsec-7-ikev2-engine.md | Design decisions | config | "runs inside the daemon only, for now, and a process of its own" | agrees | Not touched: this spec changes how `config` reports a missing source, and not where a plugin runs. IPsec peers belong to `spec-ipsec-local-address-explicit.md` |
| ai/doors/system.md | One schema, one command registry, every interface | api | "**Config is YANG-modeled, and `ConfigProvider` is its single authority**" | agrees | Every setting of the schema can be set over REST and gRPC, an entry keyed by an address included. The section's rule on commands is applied to settings by an agent's reading |
| docs/architecture/testing/interop.md | Facts | tac_plus-ng client addresses | "tac_plus-ng looks a TCP client up by its source address among the networks that the `address` statements of the `host` and `device` entries list, and rejects the connection with "host unknown" when none matches. An entry whose only `address` is one address therefore admits that source alone." | agrees | The interop case gives the server's entry the configured source alone, so a login proves the source |
| docs/architecture/iface/management.md | Facts | WireGuard sockets | "The kernel of Linux v7.3 creates the UDP sockets of a WireGuard interface itself and binds them to every address. Its netlink API has no attribute for a source address: a device takes a listen port and a mark, and a peer takes its remote endpoint." | agrees | WireGuard is outside this design (section 8) |
| docs/architecture/config/environment.md | Facts | Go syslog client | "The syslog client of Go 1.27.5's standard library, `log/syslog`, takes no source address: `Dial` receives a network, a remote address, a priority and a tag, and the connection is opened with `net.Dial`, which lets the operating system choose the local address." | agrees | Ze writes the syslog datagram itself through the shared UDP helper (R-5) |
| docs/architecture/exabgp-bridge.md | Facts | fact section 10 rests on | "Only `host:<location>` in ExaBGP's `log.destination` names a syslog server, and the help text of 4.2, 5.0 and 6.0 says so. 6.0 sends to it over UDP: it keeps a port written after the address, takes 514 without one, and needs brackets round an IPv6 address that has a port. With a location it cannot use, 6.0 warns and logs to stdout. 4.2 always sends to port 514 and reads all the text after `host:` as the host, so a written port breaks the address. 5.0 sends nothing: it writes to a file with the name `host:<location>`." | agrees | The migration copies the text as today and gives it no meaning. `spec-names-never-through-resolv-conf.md` converts the `host:` form |
| docs/architecture/exabgp-bridge.md | Facts | fact section 10 rests on | "The other values of ExaBGP's `log.destination`: `stdout`, the default, and `stderr` are streams, and `syslog` is the local syslog daemon. An address, a name or `localhost` without `host:` is a file of that name in 4.2, and a warning and then stdout in 5.0 and 6.0. An empty value is the local syslog daemon in 4.2, and a warning and then stdout in 5.0 and 6.0. `file:<path>`, and a value that begins with `/` or `~`, is the file at that path in 5.0 and 6.0. The letter case counts: `STDOUT` and `HOST:` are none of these." | agrees | `stdout`, `stderr`, `syslog`, a value that begins with `/` and an empty value get no source. An address without `host:` gets one only because a commit of the copied text needs it, not because ExaBGP sends there |
| docs/architecture/api/architecture.md | Facts | fact section 3 rests on | "The `ServeMux` of Go 1.27.5's `net/http` cleans the escaped path of each request, `CONNECT` excepted, before it calls a handler. When the clean path differs, it answers 307 Temporary Redirect with the clean path in `Location`, and the handler does not run. Cleaning removes each empty word, resolves the words `.` and `..`, and keeps one last slash. So `/a//b` is redirected to `/a/b`, and `/a//` to `/a/`. The path `/a/` is already clean, and so is a path with `%2F` inside a word." | agrees | The table of section 3 gives the answer for each place of an empty word, and a key that holds a slash reaches the handler |
| docs/architecture/api/architecture.md | Facts | fact section 3 rests on | "In Go's protobuf library v1.36.12, a message field declared `repeated string` takes each text sent under its field number as one element. A proto3 client built when the field was a plain `string` sends a text that is not empty once, under that number, so the server reads a list with that one text." | agrees | The dotted text of an old gRPC client arrives as one word, and is refused as section 3 says |
| docs/architecture/resolve.md | Facts | fact section 5 rests on | "Go's resolver opens `/etc/resolv.conf` before it chooses how to look a name up, on Linux and the BSDs. A `Dial` function set on a `net.Resolver` does not prevent it: `Dial` is used only to connect to a server, after the file was read." | agrees | This spec adds no such lookup. `spec-names-never-through-resolv-conf.md` removes those that exist |
| docs/architecture/config/environment.md | Facts | fact sections 4 and 5 and AC-16 rest on | "Given an empty network, `log/syslog` of Go 1.27.5 never reaches a remote address: it does not use the address it was given. On Unix systems it tries a `unixgram` socket, then a `unix` one, each at `/dev/log`, `/var/run/syslog` and `/var/run/log` in that order, and keeps the first that opens. When none opens, `Dial` returns an error." | agrees | Ze gives an empty network for an empty or absent destination, so that block contacts no server and needs no source |
| docs/architecture/behavior/peer-lifecycle.md | Facts | fact section 1 and AC-29 rest on | "With no BPF socket-lookup program attached, Linux gives an incoming TCP connection to a listen socket bound on the connection's destination address and port when there is one, and to a socket bound on the wildcard address only when there is none: the listener lookup searches the sockets hashed on the destination address first and returns a match before it searches the wildcard address, for IPv4 (`INADDR_ANY`) and for IPv6 (`in6addr_any`)" | agrees | With `accept true`, BGP `local ip 0.0.0.0` or `::` listens on every address, except where another socket holds one address and the same port. It is a listen address there, so it stays accepted |
| docs/architecture/resolve.md | Facts | fact A-4 rests on | "Four more vendored packages that Ze links use `net.DefaultResolver`. gokrazy's packer is reached: `ze appliance build` runs it, and it looks up the name of the build machine. The AWS configuration loader looks up the host of a credential endpoint, which runs only with Bedrock credentials, and no caller in Ze configures them. The NTP library resolves its server only when the caller gives no dialer, and Ze gives one. The WireGuard control library parses the endpoint that a userspace device answers, which is an address and never a name." | agrees | The dialer that Ze gives opens the socket, so it can bind the source. `TestNTPQuerySource` settles A-4 |
| docs/architecture/core-design.md | Facts | fact section 2 rests on | "Linux v7.3 refuses with `EADDRNOTAVAIL` to bind a TCP or UDP socket to a unicast address, IPv4 or IPv6, that the host does not hold. Three settings lift the refusal: the sysctl `ip_nonlocal_bind` of the address family, and the socket options for a free bind and for a transparent socket." | agrees | An address the router does not hold passes the commit, and the connection then fails with an error that names it |
| docs/architecture/core-design.md | Facts | fact section 1 rests on | "A TCP or UDP socket that is bound to `0.0.0.0` or `::` and then connected sends from the address the route lookup of Linux v7.3 gives. A socket bound to the IPv4-mapped `::ffff:0:0` does so toward an IPv4 destination, and toward an IPv6 one the connect fails with `EAFNOSUPPORT`. Go 1.27.5 never binds that form: it turns it into `0.0.0.0` on an IPv4 socket and into `::` on an IPv6 one." | agrees | Each of these spellings lets the system choose, as `auto` does, so section 1 refuses them |
| standards/rfc/full/rfc9110.txt | 15.4.8.  307 Temporary Redirect | api | "MUST NOT change the request method if it performs an automatic" | agrees | A client that follows the redirect of a delete sends a delete |
| standards/rfc/full/rfc2865.txt | 4.1.  Access-Request | radius | "contain either a NAS-IP-Address attribute or a NAS-Identifier" | agrees | With an address Ze sends NAS-IP-Address, and with `auto` it sends NAS-Identifier, so one of the two is always present |
| standards/rfc/full/rfc2865.txt | 5.4.  NAS-IP-Address | radius | "This Attribute indicates the identifying IP Address of the NAS" | agrees | Ze sends the address the operator wrote for that server. An address the kernel chose is never sent, because it can change with the routes |
| standards/rfc/full/rfc2866.txt | 4.1.  Accounting-Request | l2tp/plugins/authradius | "Either NAS-IP-Address or NAS-Identifier MUST be present in a" | agrees | Accounting builds the same identity as authentication, for each server |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The configuration text: a `source-address` statement on a server entry, on a single-server block, or on a `url` block. The value is an address or `auto`, and on the three services that bind their own listeners (`service dns-resolver`, `environment mcp`, `l2tp auth radius`) also `listener`, or a mutually exclusive `source-listener <name>`.
- The command `create bgp peer`, whose keyword `local-address` takes an address today and also takes `auto` with this spec.
- A set or a delete in an API config session (REST, gRPC, gNMI), whose path is a list of words. The session hands the words to the editor, and the commit then follows the path below.

### Transformation Path
1. The YANG type accepts an address or `auto` (or `listener` on the three listener-bearing services) and refuses anything else, when the text is parsed. The shared source check, registered by the owner of each server, then refuses an address that means any address, refuses setting both `source-address` and `source-listener`, resolves `listener` or `source-listener <name>` against that service's own listeners, and refuses an entry with neither (the mandatory leaf refuses absence on outbound-only list entries).
2. The check of the owner refuses a single-server block that Ze would contact with no source, an ambiguous, missing, wildcard or dangling listener selection, and any address whose family differs from the family of a server written as an address.
3. At start, an entry with no usable source (missing, `0.0.0.0`/`::`, wrong family, or an unresolvable/ambiguous/wildcard/conflicting listener selection) stays in the tree in memory and is reported. A value the YANG type refuses in step 1 stops the parse before the service blocks are looked at and leads to the rescue of `plan/release/fixes/spec-start-from-an-accepted-configuration.md` (running the last configuration that ran on this router, or exiting 1 when none can run; section 5). At commit and reload the whole configuration is refused.
4. The owner parses the text once into the shared source value: `auto`, `listener`, or an address, resolving `listener` or `source-listener <name>` to the concrete binding IP. The zero value is none of these, and it opens no socket.
5. The shared dialer, or the shared UDP helper, binds the address, or binds nothing for `auto`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config to plugin | The delivered section carries the text as written; the plugin parses it with the shared reader | No |
| Engine to resolver watchers | Each resolver of the `system-dns` snapshot carries its source, or none when it was learned | No |
| Forked plugin | The same delivered section and the same reader, so a forked process behaves as an internal one | No |

### Changed-Wire Census

**Search evidence:** searched `internal`, `cmd`, `pkg` and `test` for `source-address`, `SourceAddress`, `name-server`, `NAS-IP-Address`, `AttrNASIPAddress` and `system-dns`. Positive control: `AttrNASIPAddress` was found at its three writers (login, server check, L2TP). For the API paths, searched `internal`, `cmd`, `api`, `docs` and the wiki for `config/sessions`, `ConfigSetRequest`, `ConfigDeleteRequest`, `SetSegments` and `splitPath`. No packet format changes. Two carriers change content, and the API requests that set or delete a path change form.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| RADIUS NAS-IP-Address | writer | `internal/component/radius/authenticator.go`, `internal/component/radius/silent_server.go`, `internal/component/l2tp/plugins/authradius/nasidentity.go` (`appendNASIdentity`) | Each adds the one source of the client | Changes: the address of the server asked, so a failover can carry another value |
| RADIUS NAS-IP-Address | reader | The RADIUS server, outside this repository; the mock and the FreeRADIUS labs in `test/interop-radius` and `test/interop-radius-subscriber` | RFC 2865 Section 5.4 | Preserved format |
| `system-dns` resolver snapshot | writer | `internal/component/config/system/resolv.go` (`Resolvers`) | Publishes the servers of the router | Changes: a configured server gains an optional source member |
| `system-dns` resolver snapshot | reader | `internal/core/dnssource/follow.go` (`Follower`), used by the DHCP server and `internal/plugins/dnsresolver/register.go` | Reads learned servers only | Preserved: a reader that needs the address alone reads it as before |
| REST and gRPC config session requests | writer | API clients outside this repository; `internal/test/fixture`; the examples in `docs/guide/api.md` and the wiki page `rest-api.md` | Each writes `path` as one dotted text, or as parts of a URL | Changes: a list of words. The callers in this repository are converted in phase 1b |
| REST and gRPC config session requests | reader | `internal/component/api/rest/server.go`, `internal/component/api/grpc/server.go`, `api/proto/ze.proto` | Each hands one text to `Set` or `Delete` | Changes: each hands the words to `SetSegments` or `DeleteSegments`. The dotted text is refused |

### Integration Points
- `ConfigSessionManager.SetSegments` and `ConfigSessionManager.DeleteSegments` - the one way for REST, gRPC and gNMI to name a path.
- `RealDialer.SetSourceAddress` - takes the parsed value; `auto` binds nothing and an absent value is an error.
- `RegisterClosedBlock` - each owner registers the source leaf of its own servers.
- `system.ProcessResolvers` - each configured server carries its source.
- `plan/post-release/features/spec-rfc5176-remaining-defect-classes.md` compares the NAS-IP-Address of a CoA request with the address Ze sends as its own. That spec reads one address for the L2TP block; after this one there is one for each server, and none under `auto`. Whichever lands second reads the sources of all configured servers.
- The spec `plan/post-release/features/spec-vrf-4-protocols-and-services.md` adds `network-instance` beside `source-address` on the same entries, and extends the one check to ask whether an interface of that instance holds the address.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | Verified at implementation: every outbound socket of a listed service takes the shared value |
| No unintended coupling (components stay isolated) | No | The value lives in `internal/core/network`, which every service may import |
| No duplicated functionality (extends existing, does not recreate) | No | One type, one reader, one check |
| Zero-copy preserved where applicable (refs, not copies) | No | No packet path changes |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | Each owner registers its blocks and its check from its own `init()` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | Searched `service_blocks.go` and `tree_validators.go`: both are registries. `auto` completes from the enumeration |

## The design

### 1. Shared source types and four groupings

`ze-types.yang` gains two types: an IP address or the word `auto`, and an IPv4
address or the word `auto`. The groupings `source-address` and
`ipv4-source-address` take them, and their leaf becomes `mandatory true`. A
service that uses the grouping in a server entry writes no leaf of its own. A
block where the source is needed only under a condition (section 3) uses the same
grouping and refines the leaf to optional, and its owner checks the condition.

For the three services that bind their own listeners (`service dns-resolver`,
`environment mcp`, `l2tp auth radius`), `ze-types.yang` also gains two
listener-aware groupings: `listener-source-address` (IPv4 or IPv6, for
`service dns-resolver` and `environment mcp`) and `ipv4-listener-source-address`
(IPv4 only, for `l2tp auth radius`). Each holds `source-address` accepting an
address, `auto`, or `listener`, and a companion `source-listener` (`string`,
length 1..255) that names one listener of that service for Tab completion. Both
leaves are optional in YANG because setting `source-listener <name>` satisfies
the requirement without `source-address`; the owner's shared check enforces
that exactly one of the two is set. Outbound-only services with no listener keep
`source-address` or `ipv4-source-address` (`<ip | auto>`) and never accept
`listener` or `source-listener`.

One place for the setting follows a sentence of Thomas that another session
relayed. It is conditional: "if this "ip source" is a templated yang section we
import we should only have to change it in one place and the code where it is
usedd". The setting is such a section today, so the condition holds. That the
sentence covers the new type and the mandatory leaf is this agent's reading.

BGP `connection local ip` takes the first type and not the grouping, because its
name differs and its value can be inherited.

**`0.0.0.0` and `::` are refused.** They mean any address, so as a source they
are a second spelling of `auto`, and the operator would not have said clearly
that the system chooses. One shared check in Go refuses them, and each owner
registers it for its servers (section 4). It is not a `ze:validate` on the
groupings: that one never runs for `bgp`, `flow-export`, `environment` and
`policy`. The reader of section 2 refuses the same values. The check judges the
parsed address, not the text: `::0`, `0:0:0:0:0:0:0:0` and the IPv4-mapped
`::ffff:0:0` also mean any address and are refused too. The refusal:

```text
error: system authentication radius server 192.0.2.10: source-address 0.0.0.0 is not an address Ze can send from
  why: it means any address, and the word for that is auto
  fix: set system authentication radius server 192.0.2.10 source-address auto, or give an address of this router
```

At start such a value has the result of a missing source (section 5).

BGP `local ip` is different, because it is also the address the peer listens on.
`auto` opens no listener of its own, and `0.0.0.0` with `accept true` listens on every address of the
router. That is another meaning and not a second spelling, and `auto` cannot
replace it, so it stays accepted. With `accept false` the peer only dials, and
`0.0.0.0` means what `auto` means: it is refused with the text above. The check
runs in `applyLocalAddress`, after inheritance, where `accept` is known. The
type accepts both values for this reason.
This BGP line is an agent's reading of Thomas's rule, not his words.

`auto` is a word and not an absent value, so `show config` always answers the
question.

### 2. One reader and one check in Go

`internal/core/network` holds one value with three states: not stated, `auto`,
an address. One function reads the text, and refuses an address that means any
address (section 1). A value that is not stated opens no
socket: the dialer answers an error. A forgotten read therefore fails instead of
sending from an address nobody chose.

One function checks a source against a server. Now it compares the families
when both are addresses. A server written as a name is checked when Ze dials
it: Ze asks only the resolved addresses of the source's family. The VRF work adds
one question to this function, whether an interface of the service's network
instance holds the address, and every service gets it.

An address that the router does not hold is accepted at commit, as today,
because an interface can receive it later. The connection then fails and the
error names the address.

### 3. Where the setting is written

| Feature | Place | Mechanism |
|---------|-------|-----------|
| RADIUS login | `system authentication radius server <address>` | grouping in the entry, IPv4 |
| L2TP RADIUS | `l2tp auth radius server <name>` | listener-aware grouping in the entry, IPv4 (`ipv4-listener-source-address`) |
| TACACS+ | `system authentication tacacs server <address>` | grouping in the entry |
| DNS servers of the router | `system name-server <address>` | the leaf-list becomes a list, in the operator's order |
| LAN DNS resolver | `service dns-resolver forward server <address>` | listener-aware grouping in the entry (`listener-source-address`) |
| NTP | `environment ntp server <name>` | grouping in the entry |
| RPKI, BMP sender, flow export, hub client | the entry that has it today | the grouping alone changes |
| Archive | `system archive <name>` | optional leaf, required when `location` is not `file://` |
| Address-group list | `policy address-group <name>`, beside `url` | optional leaf, required with `url` |
| Update check, syslog | the block that names the server | optional leaf, required when Ze would contact the server |
| MCP authorization server | `environment mcp oauth` | optional listener-aware grouping (`listener-source-address`), required when `authorization-server` is set |

**Reusing a listener binding address (Option A).** Only the three services that
bind their own listeners accept `source-address listener` and
`source-listener <name>`:

| Service | Listeners read from | Outbound entries |
|---------|---------------------|------------------|
| `service dns-resolver` | `service dns-resolver listener <name>` | `service dns-resolver forward server <ip>` |
| `environment mcp` | `environment mcp server <name>` (honoring the `bind-remote false` clamp to `127.0.0.1`) | `environment mcp oauth authorization-server` |
| `l2tp auth radius` | `environment l2tp server <name>` (adds `environment` to `ConfigReads` and extends `parseRadiusSections` and config decoding in `internal/component/l2tp/plugins/authradius/register.go`) | `l2tp auth radius server <name>` (IPv4 only) |

Resolution rules, enforced by the shared helper of section 4 at validate,
commit, reload and start:

- **Presence and mutual exclusion:** on a listener-aware entry, the operator sets either `source-address` (`<ip | auto | listener>`) or `source-listener <name>`, never both and never neither. Setting both is refused, naming both leaves.
- **`source-address listener`:** collects the service's declared listeners whose effective binding address is non-wildcard (`0.0.0.0` and `::` are excluded) and matches the target's address family. When the target is a hostname on a dual-stack service (`environment mcp`), it collects all non-wildcard listeners of that service; on IPv4-only `l2tp auth radius` (`ipv4-listener-source-address`), a hostname target collects non-wildcard IPv4 listeners from `environment l2tp server`. Exactly one match resolves to that listener's binding IP. Zero matches, or two or more matches, are refused and the message names `source-listener <name>`, `source-address auto`, or an explicit IP.
- **`source-listener <name>`:** looks up that listener name in the table above. A dangling name that no listener of the service declares is refused, listing the declared names. A listener whose effective binding address is a wildcard (`0.0.0.0` or `::`) is refused, naming the listener and advising a concrete binding IP or `source-address auto`. A listener whose family differs from the target's address family is refused, naming both addresses. On `environment mcp`, when `bind-remote` is `false`, the effective binding address of every server entry is `127.0.0.1`, matching the loopback clamp.
- **Completion:** Tab completion for `source-listener` lists the declared listener names of that service (from `service dns-resolver listener`, `environment mcp server`, or `environment l2tp server`).
- **Outbound-only services** have no listener and keep `source-address` / `ipv4-source-address` (`<ip | auto>`). Writing `listener` or `source-listener` there is refused by the YANG schema.

Example on `service dns-resolver`:

```text
service {
    dns-resolver {
        enabled true;
        listener lan { ip 192.0.2.1; port 53; }
        forward {
            server 198.51.100.53 { source-address listener; }
        }
    }
}
```

When a second non-wildcard IPv4 listener exists (`listener dmz { ip 203.0.113.1; port 53; }`), the operator chooses one with `source-listener lan;` instead of `source-address listener;`.

`spec-no-built-in-servers.md` adds the setting to the five services that have a
built-in server: `system irr`, PeeringDB, the RIR files, the container registry
with its mirror, and Flowtriq. Until it lands they work as today.

Two other features read `system name-server`, and Ze sends nothing to those
servers for them: a container that names no server inherits the addresses
(`parseSystemNameServers` in `internal/plugins/container/network/verify.go`), and
the web page of the DNS settings shows them
(`internal/component/web/page_ip_dns.go`). Each takes the addresses of the new
list in its order, whether an entry has a source or not, so its result is the one
of today. `show mtu` reads the list too and does send to a server of it: section
5 gives its rule.

**The web interface.** Its forms are written by hand, and the handler refuses
the whole save when one posted field names no leaf (`parseConfigFormFields` in
`internal/component/web/handler_config_form.go`). A form that still posts a
removed leaf could therefore save nothing.

| Form | Result |
|------|--------|
| TACACS+ (`buildTACACSFormData`) | The block-level `source-address` field goes, in phase 2 |
| MCP (`buildMCPFormData`) | A text field for the source of the authorization server (`<ip \| auto \| listener>`) and an optional `source-listener` field are added beside that server, in phase 5 |
| DNS (`buildDNSWorkbenchForm`) | It shows the addresses of the `name-server` list, in phase 4. It never posted that setting |
| RADIUS login, L2TP RADIUS, NTP, LAN resolver, syslog, archive, update check, RPKI, BMP, flow export, hub client, address group | None has a form of its own, and the L2TP form holds none of the RADIUS settings. The pages built from the schema show the new leaf with no code |

The operator sets the source of one server on the page of its entry, which the
web interface builds from the schema, for example
`/show/system/authentication/tacacs/server/192.0.2.20/`. The TACACS+ and DNS
forms list the servers and cannot edit an entry, so the description of that list
says where the source of each server is set. An entry added without a source is
refused at commit, with the line to type, as a TACACS+ server without a `key` is
today. The server lists get no `ze:suggest`: section 9 gives the reason.

**The API config sessions.** The source now sits in an entry whose key is often
an address, and REST and gRPC cannot name such an entry: they split the path at
every dot. The system door (`ai/doors/system.md`, "One schema, one command
registry, every interface") asks that every interface can do it. gNMI passes the
words of the path to `SetSegments` and `DeleteSegments`, and REST and gRPC now
pass words too. No second way is added. The form is this agent's design:

| Interface | A path is written as | Example, for the source of a name server |
|-----------|----------------------|-------------------------------------------|
| REST `PUT` body | A JSON list with one text for each word | `{"path":["system","name-server","192.0.2.53","source-address"],"value":"auto"}` |
| REST `DELETE` | One URL part for each word. A character that a URL reserves is percent-encoded, so a `/` inside a key is `%2F` | `DELETE /api/v1/config/sessions/<id>/system/name-server/192.0.2.53` |
| gRPC set and delete | `path` becomes a repeated text with one element for each word, under its present field number | `path: "system" path: "name-server" path: "192.0.2.53" path: "source-address"` |
| gNMI | As today | No change |

The server splits the URL into words before it decodes them. An empty word is
refused in a REST body and over gRPC. In the URL of a REST delete it depends on
the place of the word, because Go's `ServeMux` cleans the path before Ze sees the
request (`docs/architecture/api/architecture.md`, "Facts"):

| URL after the session | What the client gets |
|-----------------------|----------------------|
| `/system//name-server`, an empty word before another word | 307 Temporary Redirect, with the path without the empty word in `Location`. The handler does not run, so this request deletes nothing. A client that follows the redirect sends a new delete for the shorter path (RFC 9110 Section 15.4.8), which is judged as any other |
| `/system//`, two empty words at the end | 307 to `/system/`. A client that follows it gets the answer of the next row |
| `/system/`, or `/` alone: an empty word at the end | The path reaches the handler, which refuses it with HTTP 400. `/` alone is not read as the request that discards the session |

The dotted text goes, with no conversion, because Ze has no release yet. A REST
body whose `path` is a text is refused. A gRPC client built from the old
definition sends its dotted text once under the same field number, so the server
reads it as one word (the same "Facts"). A set is then refused because it names
no setting below a block, and a delete because the schema has no such word. A
REST delete written with slashes works as before, and one written with dots is
refused as an unknown word. Each refusal shows the new form of its own
interface with the words of the request. On REST:

```text
error: path "bgp.router-id" is one text
  why: a path is a list of words, because a key such as 192.0.2.53 holds dots
  fix: {"path":["bgp","router-id"],"value":"10.0.0.1"}
```

The word list in the fix is the text cut at its dots, so it is right for a path
with no dot inside a key. For the others the reason tells the caller what to
join.

**A set on the name of a list is refused.** Today such a set is
answered as done and no entry exists. Once `name-server` is a list, `system
name-server` with the value `192.0.2.53` would have that result. `refuseUnknownSetting` refuses a set whose last word
is a list or a plain container. A plain container is one that is not a presence
container, a flex container (`config.FlexNode`) or a freeform block
(`config.FreeformNode`). The web interface, REST, gRPC, gNMI and `load` all pass
through it. A presence container, and the lists whose entry is written on one
line, take a value there today and keep it. A flex container and a freeform block
do not change either. Only the schema of the ExaBGP migration uses them
(`internal/exabgp/migration/yang/exabgp.yang`), and no schema of the router does.

```text
error: system name-server is a list, so it takes no value
  why: each entry has a key, and a value is set on a setting of the entry
  fix: set system name-server <address> <setting> <value>
```

Text the operator writes:

```text
system {
    name-server 192.0.2.53 { source-address auto; }
    name-server 2001:db8::53 { source-address 2001:db8::1; }
    authentication {
        radius {
            server 192.0.2.10 { key "s3cret"; source-address 192.0.2.1; }
            server 198.51.100.10 { key "s3cret"; source-address auto; }
        }
        tacacs {
            server 192.0.2.20 { key "s3cret"; source-address 192.0.2.1; }
            server 2001:db8::20 { key "s3cret"; source-address auto; }
        }
    }
    update-check { url "https://updates.example.net/ze.json"; source-address auto; }
    archive offsite { location "https://backup.example.net/ze"; source-address 192.0.2.1; }
    archive local { location "file:///var/backups/ze"; }
}
environment {
    ntp { server time1 { address 192.0.2.123; source-address auto; } }
    log { backend syslog; destination 192.0.2.60:514; source-address auto; }
}
service { dns-resolver { forward { server 192.0.2.53 { source-address auto; } } } }
l2tp { auth { radius { server isp1 { address 192.0.2.30; source-address 192.0.2.1; } } } }
policy { address-group blocklist { url "https://lists.example.net/drop.txt"; source-address auto; } }
flow-export { collector nms { address 192.0.2.70; source-address auto; } }
bgp {
    rpki { cache-server 192.0.2.80 { source-address auto; } }
    bmp { sender { collector mon { address 192.0.2.81; source-address auto; } } }
}
```

The old block-level `source-address` of `radius`, `tacacs` and the L2TP
`radius` block is removed. Validate, commit and reload refuse it as any unknown
word. Section 5 gives the result at start.

### 4. How absence is refused

- Inside a list entry or a presence container the YANG `mandatory true` refuses it. No entry means no requirement, so a configuration that does not use the feature is untouched.
- In a plain container the owner registers a check that uses one shared helper. The condition is "Ze would contact this server": a host syslog destination, an `authorization-server`, a `url`. A host destination is any written text except an empty one, one that begins with `/`, and the words `stdout`, `stderr` and `syslog`, which name no server. `log backend` does not count, because `crashlog` sends to the destination whatever the backend is. The check reads what is written and not the default of the leaf.
- For BGP the check stays after inheritance, so a group can state it for its peers.

**One registration for each place.** `internal/component/config` gains one helper.
The owner gives it the path of its servers, the name of the service and what Ze
does while the source is wrong. The helper registers two things together, so that
one cannot land without the other:

- A scoped tree check. It refuses `0.0.0.0` and `::`, a family that differs from the server's, and, for a block with a condition or a listener-aware entry, a missing source. On listener-aware entries (`service dns-resolver`, `environment mcp`, `l2tp auth radius`) it also enforces mutual exclusion between `source-address` and `source-listener`, resolves `listener` and `source-listener <name>` against that service's listeners (honoring `bind-remote false` on MCP), and refuses zero, ambiguous, wildcard or dangling matches. It runs whatever the section, at validate, commit, reload and start, and it reports each failure at the path of the source leaf (`source-address`, or `source-listener` when that leaf holds the error).
- The closed leaf of section 5, at that same path. For listener-aware lists (`service dns-resolver forward server`, `l2tp auth radius server`), the helper registers both `source-address` and `source-listener` as closed leaves (`environment mcp` stays whole-block excluded).

`l2tp-auth-radius` adds `environment` to `ConfigReads` and extends `parseRadiusSections` (and config decoding) in `internal/component/l2tp/plugins/authradius/register.go` so it can read `environment l2tp server <name>` when resolving `source-address listener` or `source-listener <name>`.

They must land together. At start, a scoped failure that no closed block covers
removes exactly the path it names (`groupScopedFailures`), so a check without its
closed leaf would delete the operator's value and nothing else.

Syslog is served by core packages, which cannot import the configuration
component. `internal/component/config/infra` therefore makes the registration for
it, as it does today for the authorization profile.

The update check and the MCP server are service blocks that are left out whole.
Their check reports the path of the block, and they register no closed leaf.

**The network instance check follows the leaf.** `spec-vrf-3-linux-instances.md`
makes a commit refuse a source address that only an interface of a named network
instance holds, because these services run in the default instance. Each owner
registers the path of its leaf for that check. Three paths move here (RADIUS
login, L2TP RADIUS, TACACS+), and eight places are new. A registration that keeps
the old path reads nothing, and the commit would accept the address. So the
helper above registers the path of the leaf for this check too, for every place
of section 3, and the owners' own registrations of a `source-address` go, with
the phase of each feature. `auto` names no address and is not judged.
`system irr` keeps its own registration. `TestInterfaceUsesCoverSchemaLeaves`
fails for a leaf that is not registered and for a registered path that is not in
the schema. Its exception for `system/name-server` moves to the key of the new
list. Those registrations are already in main, so each phase of this spec updates them as its leaves move or are added.

**A new service that forgets the registration is caught by a test.**
`TestEverySourceLeafRefusesUnspecified` walks the compiled schema for each leaf
named `source-address` that has one of the shared source-address types
(including the listener-aware groupings), writes `0.0.0.0`
there, and expects two results: strict validation refuses it and names the
leaf, and a start either keeps the entry and reports it, or leaves the whole
block out. The test names no service. It links every plugin and fails when the
feature tags are absent, as `TestEveryValidatorSectionIsWalkedOrExcused` does.
`system irr` is its one exception, which `spec-no-built-in-servers.md` deletes.
Until then the reader refuses such a value in `system irr` when Ze opens the
connection.

The refusal, at validate, commit and reload:

```text
error: system authentication radius server 192.0.2.10: source-address is not set
  why: Ze opens this connection, so the configuration states the address it sends from
  fix: set system authentication radius server 192.0.2.10 source-address auto
```

### 5. What `ze start` does

An error line and `ze doctor` report every case below under
`doctor-service-not-started`, with the fix.

**One rule for every server.** A server with no source stays in the
configuration. Ze counts it as configured and never contacts it, so it behaves
like a configured server that does not answer. No list becomes empty, so no
plugin refuses its configuration, and Ze never moves to a server the operator did
not choose, for example one learned by DHCP. The same holds for `0.0.0.0`, for
`::`, for an address of the wrong family for its server, and on listener-aware
entries for a conflicting, missing, ambiguous, wildcard or dangling
`source-address listener` or `source-listener <name>`. This spec alone gives
those results.

**A value the type refuses leads to the rescue.** Examples are `any`, an
interface name, and an IPv6 address in an IPv4 leaf. `loadConfig` in
`internal/component/config/loader.go` returns the error of `parseTreeWithYANG`
before it looks at the service blocks, in start mode too. Under
`plan/release/fixes/spec-start-from-an-accepted-configuration.md` (which replaces
AC-6, AC-7 and AC-8 of `plan/release/fixes/spec-start-survives-a-refused-value.md`),
that refusal leads to the rescue: Ze runs the last configuration that ran on this
router, leaves the refused text untouched, and reports the line to correct, or
exits 1 when no earlier configuration can run. Before that spec lands,
`ze start` exits 1 as it does for any parse refusal today. This spec adds no
parse-error bypass.

**A file written in the old form holds text that the schema no longer knows.**
No closed leaf covers it, so the parser refuses it before any service block is
looked at. Under `plan/release/fixes/spec-start-from-an-accepted-configuration.md`
that refusal leads to the rescue, or to exit 1 when no earlier configuration can
run:

| Old text | Parser result | Result at start |
|----------|---------------|-----------------|
| `source-address` directly in `system authentication radius` or `system authentication tacacs` | Refused as an unknown word | Rescue of `spec-start-from-an-accepted-configuration.md`, or exit 1 when no earlier configuration can run |
| `source-address` directly in `l2tp auth radius` | Refused as an unknown word | Rescue of `spec-start-from-an-accepted-configuration.md`, or exit 1 when no earlier configuration can run |
| `system name-server [ ... ]`, the bracket form | Refused, because a list entry begins with its key | Rescue of `spec-start-from-an-accepted-configuration.md`, or exit 1 when no earlier configuration can run |
| `system name-server 192.0.2.53;` | It is an entry of the new list, with no source | The entry is kept and not asked, as any entry without a source |

R-2 accepts these results.

Three parts make the one rule for every server work:

- **The leaf is the closed block.** Each owner registers the source leaf of its servers, and `RegisterClosedBlock` accepts one fixed leaf below a list entry, whatever characters the operator's key holds. The mandatory walk and the shared source check both report a wrong source at the path of that leaf. The longest path wins, so any other error in the entry or its block has the result it has today.
- **The owner asks only the servers it can use.** It keeps the full list, for every question about what is configured, and opens no connection for a server whose source is not stated.
- **The start check looks at every section.** Today it skips the other sections while a failure lies under a definition list, because the entry is about to be removed. A failure that is kept no longer causes the skip. A group that is removed for another error still does, for that pass only.

**A `url` group with a second error of its own.** The group is removed for that
error, as today. Its closed leaf then has nothing to keep, so the start makes one
report, for the removed group, with both errors and both fixes. No report says
that the group is kept. Today the two would be reported apart, because
`excludedAncestor` never joins a failure to the entry of a definition list. The
rule holds for every removed entry, also when the removal comes in a later pass.

`system update-check` and `environment mcp` are service blocks today and stay so.
Each names one server and nothing takes its place: the update check does not run,
and the MCP server does not start.

With one usable server left in a list, that server does the work. With none:

| Servers without a source | Result at start |
|--------------------------|-----------------|
| Every RADIUS login server | RADIUS adds nothing to the chain; TACACS+ and local accounts log in |
| Every TACACS+ server, `authorization` or `accounting` true | The backend fails to build and is dropped, which is what the chain does today for a server with no key. Local accounts log in and the local profiles judge commands |
| The same, with `strict-fallback true` | The same result, and the one exception to "like a server that does not answer". `strict-fallback` belongs to the TACACS+ authorizer, which does not exist here. Refusing every command would leave the operator logged in and unable to correct the file |
| Every L2TP RADIUS server | The plugin runs and refuses each session that sends a login, as when no server answers. The local L2TP user list does not take over |
| Every `forward` server of the LAN resolver | A query that needs one gets SERVFAIL. Learned servers are not asked under `first-usable` |
| Every NTP server | Ze asks nobody, and does not ask the servers DHCP offers. The clock is not set by NTP |
| Every `system name-server` | The router's resolver resolves no name. Learned servers are not asked under `first-usable`, the default. Under `mode merge` they are, because the operator wrote that. `resolv.conf` receives only servers Ze can ask |
| Every RPKI cache | Origin validation stays on, with the result it has while no cache answers |
| Every flow or BMP collector | Nothing is sent to them. BGP sessions are not affected |
| The hub of a managed device | The device runs its own configuration and does not connect to the hub. The correction is made on the device |
| An archive | Nothing is uploaded to it. Other archives are |
| A `url` address group | Its stored list stays enforced. With none stored, the firewall holds back the table that names it, as it does for a list not fetched yet. `ze start` does not refuse |
| Syslog | Log lines go to standard error, as when the connection fails today. No process of Ze forwards them to the collector (below) |

`spec-no-built-in-servers.md` states the result for the services it owns, a
country address group included.

**Syslog has two clients, and both follow the rule.** The log handler
(`slogutil`) and the crash capture (`crashlog`) dial the same destination.
`crashlog` starts before a configuration is read, so it knows only the
environment.

- `ApplyLogConfig` carries `ze.log.source-address` in the environment, as it carries `ze.log.destination`, and `LogConfigEntries` gives it to a plugin that Ze forks before the full parse. For each key a value the operating system already set wins, as today. The key needs its own case in `logConfigEntries`, which both use, because an unknown key of the `log` section is read as a log level.
- Both clients dial a host destination through the shared UDP helper with that source, and a new dial after a failed write uses it too.
- With a host destination and no usable source, neither opens a network connection. This holds for a source that is absent, `0.0.0.0`, `::` or no address, and whoever set the destination: the configuration or the operating system. `crashlog` writes one line to the real standard error that names `ze.log.source-address`. The real standard error and the crash file keep every record.
- A Unix socket needs no source and works as today. So does an empty or absent destination: with `backend syslog` the log goes to the local syslog daemon, through a Unix socket and never to a remote address (`docs/architecture/config/environment.md`, "Facts"), and `crashlog` uses no syslog.
- `log { backend syslog; }` with no destination is therefore accepted with no source, and logs to the local syslog daemon. The schema shows the default `stdout` for that leaf, but `ExtractEnvironment` (`internal/component/config/environment_extract.go`) passes on written leaves only, so the default never reaches either client. `plan/release/fixes/spec-names-never-through-resolv-conf.md` removes it.
- With `stdout`, `stderr` or `syslog` written as the destination, neither client opens a connection. The log goes to standard error, as when a connection fails today.
- A reload sets each key that is still unset, as `ApplyLogConfig` does today. A destination or source written for the first time therefore reaches the log handlers built after that reload, and the plugins forked after it. A handler already built keeps its connection, or its standard error.
- A key that already has a value keeps it. A changed or deleted destination or source therefore reaches the running process, and the daemon a self-update re-executes, only when Ze is started anew, as for the destination today.
- `crashlog` reads its settings once in a process. `Init` reads them, or `InitSeed` (`internal/core/crashlog/seed.go`) in the short-lived process that prepares a session. Only one of the two takes effect, and both read the source beside the destination. A setting written later reaches `crashlog` only in a process that starts after it.

**Every other client of a setting uses its source too.** A service is not only
its main connection. Each row was read in the code on 2026-12-22:

| Setting | Other clients | Today | With this spec |
|---------|---------------|-------|----------------|
| RADIUS login | `ze doctor` (`radiusAdminReachable`), the check of a silent server | The one source of the block | The source of the server asked |
| L2TP RADIUS | the accounting client, `ze doctor` (`udpServerReachable`) | The one source of the block | The source of the server asked |
| TACACS+ | `ze tacacs show`, `ze doctor` (`tacacsTCPReachable`) | No source | The source of the server asked |
| `system name-server` | `ze doctor` (`dnsServerResponds`) | No source | The source of the server asked |
| `system name-server` | `show mtu` with no reference address set (`measureReference`), which sends ICMP to the first server | No source | The source of the server probed. An entry with no usable source is not probed (below) |
| LAN DNS resolver | `ze doctor` (`probeUpstream`) | No source | The source of the server asked |
| NTP | `ze doctor` (`probeNTPServer`) | No source | The source of the server asked |
| RPKI, BMP | `ze doctor` (`rpkiTCPReachable`, `bmpTCPReachable`) | No source | The source of the server asked |
| Hub client | `ze doctor` (`hubReachable`) | The written source | Unchanged, with the shared value |
| Archive | `ze doctor`, through `archiveClient` | No source | The source of the archive |
| Update check | the self-update download (`newUpdateClient`), `ze doctor` (`updateCheckHTTPHead`) | No source | The source of the block |
| MCP authorization server | the key download (`newJWKSCache`) | No source | The source of the block |

A probe of `ze doctor` for a server with no usable source sends nothing and gives
the report of the missing source, not "unreachable".

**`show mtu` and the name servers.** A default run measures one address outside
the tunnels. When `environment mtu reference-address` is not set, that address is
a name server. The rules are this agent's design:

- Ze takes the first `system name-server`, in the order written, whose entry has a usable source: `auto`, or an address of the server's family that is not `0.0.0.0` or `::`. It passes over an entry without one and sends nothing to it.
- The ICMP socket binds that source. With `auto` it binds nothing. The published list of name servers therefore carries the source of each entry.
- Only that one server is measured. When it does not answer, or the router does not hold the source, the run says so as today and tries no other server.
- With no usable entry the run is refused before any probe, also when tunnel peers could be measured, as it is today with no name server.
- A tunnel peer that has the address of a name server is measured as a peer, as today: the tunnel names it.
- An address the operator chooses for this purpose is no server entry. `show mtu host <address>`, `reference-address` and `ze.mtu.reference-address` work as today, and the system chooses the source.

```text
error: show mtu has no reference address: no system name-server has a usable source-address
  why: Ze sends to a name server only from the source written on its entry
  fix: set system name-server 192.0.2.53 source-address auto, or set environment mtu reference-address <address>
```

With no name server at all, the refusal of today stays, and its line becomes
`set system name-server <address> source-address auto`. The help texts of
`system name-server` and of `reference-address` say today that `show mtu` measures
the first server. Both change to the first server with a usable source.

**Names are looked up as today** until
`plan/release/fixes/spec-names-never-through-resolv-conf.md` lands, and that spec
owns the change. Until then `resolveRequestAddress` of the RADIUS client, and each
dial by name, ask Go's standard resolver. It reads the host's `resolv.conf`
(`docs/architecture/resolve.md`, "Facts"), and Ze gives it no source address.

### 6. RADIUS NAS-IP-Address and NAS-Identifier

RFC 2865 Section 4.1 and RFC 2866 Section 4.1 ask for NAS-IP-Address or
NAS-Identifier, or both. RFC 2865 Section 5.4 calls NAS-IP-Address "the
identifying IP Address of the NAS" and says that it "SHOULD be unique to the NAS
within the scope of the RADIUS server".

- With an address, Ze sends that address as NAS-IP-Address to that server, as now.
- On L2TP RADIUS, `source-address listener` and `source-listener <name>` resolve to the concrete IPv4 binding address of the selected `environment l2tp server` entry; Ze binds that address and sends it as NAS-IP-Address.
- With `auto`, Ze sends no NAS-IP-Address and always sends NAS-Identifier: the configured one on L2TP, or the host name. An address the kernel chose can change with the routes, so it does not identify the router.
- The attribute is set when the request is built for each server, so a failover to a second server carries that server's address. The check of a silent server does the same.
- A CoA or Disconnect request that names the NAS is answered as today, with error 401. Under `auto` Ze has no address to compare with, and Thomas's decision does not ask for this comparison. `plan/post-release/features/spec-rfc5176-remaining-defect-classes.md` owns it.

The RADIUS client opens one socket for each distinct source and matches an
answer to the socket that sent the request.

### 7. Servers that no entry names

- Learned servers (DHCP, PPP, router advertisement) have no entry, so nothing can carry the setting. The system chooses, and the guide says so.
- Built-in servers go away: `spec-no-built-in-servers.md` owns them (Choice C-1).
- The first contact of a managed device with its hub happens before a configuration exists. The system chooses, and the guide says so. The configuration the hub then sends must state it.

### 8. What is outside

| Protocol | Why |
|----------|-----|
| BGP | Inside already: the peer states `local ip`, an address or `auto` |
| IPsec | The same rule holds for a peer Ze connects to (Choice C-2). `spec-ipsec-local-address-explicit.md` applies it, with the type of section 1 |
| LDP | Neighbors are discovered. `plan/post-release/features/spec-network-services-3-ldp-rsvpte-defects.md` keeps `transport-address` optional and advertises the router id, so requiring it here would contradict that spec |
| BFD | A session follows the protocol that asked for it, and both ends send |
| L2TP dial-out and PPPoE relay | The packets leave from the listener's address, which is configured |
| WireGuard | The kernel owns the socket and offers no source setting |
| OSPF, IS-IS, VRRP, RSVP-TE, router advertisements, DHCP client, PPPoE | They speak on an interface, not to a configured server |
| Certificate status and certificate download addresses | They come from a certificate, not from the configuration |
| Commands an operator runs with no daemon (`ze resolve`) | They read no configuration. The server they use when the command line names none is a built-in one, which `spec-no-built-in-servers.md` owns |

### 9. The four small defects

1. BMP: a source that cannot be used keeps the collector down, and the log names it. It never dials from another address.
2. `create bgp peer`: the keyword `local-address`, optional today and limited to an address, becomes required and also takes `auto`. Nothing is filled in.
3. `ze tacacs show` probes each server from its configured source.
4. The web dialog that adds a BGP peer writes `auto` in `connection local ip` when the operator leaves the field blank. It writes nothing any more: the entry is created without the value, as `yang-config-design.md` says of `ze:suggest`, and the commit refuses a peer that also inherits none, naming the two forms. In a group that states `local ip` the dialog shows the group's value in the field. An operator who clears it leaves it blank, and the peer inherits the value. While the dialog has this rule, a `ze:suggest` on a server list would write `auto` for the operator, so no server list gets one.

### 10. Conversion

Every configuration in the repository that names a server gets the setting:
functional tests, interop labs, demonstrations, appliance seeds, Go tests with
embedded text, `docs/`, and the website. A program that writes a server entry
writes the setting with it. The configuration `ze init` generates and the managed
bootstrap name no server today, so they do not change.

- `ze exabgp migrate --env` copies the ExaBGP `log.destination` as it does today. It adds `source-address auto` only where a commit would otherwise refuse the text, which is a host destination of section 4. So `stdout`, `stderr`, `syslog`, a value that begins with `/` and an empty value get none. It judges the value as the configuration reads it, so quotes around it do not count. This is an interim step that keeps the output valid. It does not say what the value means: in ExaBGP only `host:<location>` names a syslog server (`docs/architecture/exabgp-bridge.md`, "Facts"), and Ze cannot use that form as an address. `plan/release/fixes/spec-names-never-through-resolv-conf.md` (section 6, AC-28) owns what each value means and what the command then writes.
- A line that Ze prints for the operator to type must give an entry that a commit accepts. The table below lists the lines that write a new server, and each gains the source.
- A line that corrects one value of a server that exists keeps the source of that entry, so it does not name one. Such are the redirect and `location` corrections of an archive, the redirect correction of the update check, the port and key lines of a TACACS+ server that failed, and the `url` lines of an address group. The address-group lines write `url` alone because the refused group already has a `url`: the line replaces its value, and a group without a source gets the refusal of section 4 for that.
- The tests that use `name-server` as their example of a leaf-list, in `internal/component/config`, `internal/component/cli` and `test/editor`, move to another leaf-list and keep what they prove.

| Printed text | What it gains | Phase |
|--------------|---------------|-------|
| The TACACS+ client with no server (`allServersFailed`) | The line `set system authentication tacacs server <address> source-address auto` beside the one for `key`. Ze does not build a client with an empty list, so an operator does not see this text today. It is corrected all the same, so that no printed line is wrong | 2 |
| The refusal of `show mtu` with no name server | The source, on the same line | 4 |
| The name server refusal of the container network (`parseSystemNameServers`) | The source, on the same line | 4 |
| The refusal of the class `self` in a `dns-source` list: `routerDNSSourceRefusals` in `internal/component/config/system/dns_source.go` for the router, `forwardRefusals` in `internal/plugins/dnsresolver/config.go` for the LAN resolver | The source, on the same line | 4 |
| The refusal of a LAN resolver with nowhere to resolve (`checkEnabled` in `internal/plugins/dnsresolver/config.go`). It prints ``add `forward server <upstream resolver address>` ``, in the form of the file | The line becomes `forward server <upstream resolver address> { source-address auto; }` | 4 |
| The refusal of a `forward` that is no container (`parseForwardSources`, same file). It prints `service dns-resolver forward { server <address>; }`, in the form of the file | The line becomes `service dns-resolver forward { server <address> { source-address auto; } }` | 4 |
| The archive command with no archive configured (`selectArchiveEntry`) | A second line, `set system archive <name> source-address auto`, with the words "unless the location begins with file://" | 5 |
| `KeepCredentialFix` for MCP | The source of the authorization server | 5 |

**A test finds the lines that hold `set`.** `TestServerFixLinesStateSource`
reads the string literals of the Go source, tests excluded, and joins those of
one expression in their order. It looks in each for `set` followed by a path
that the compiled schema resolves to a server place, which is a place registered
with the helper of section 4. Each line it finds needs an entry in the test:
either the values for its placeholders, and the test then types the line as
printed and commits, or the reason why the line writes no new server. A line with no
entry fails the test, as an unregistered leaf fails
`TestInterfaceUsesCoverSchemaLeaves`. The places grow with the phases, because
each feature registers its own.

The test has two limits. It does not see a line without `set`, and it does not
see a line whose path is itself put together at run time. For the first limit,
the string literals of the Go code under `internal` and `cmd`, tests and
generated files excluded, were searched on 2026-12-23. The search looked for the
words `add`, `write`, `name`, `configure`, `declare` and `give` near a server
entry of section 3, and for text in the form of the file. It found two lines an
operator can type, both of the LAN resolver and both in the table. The functional
test `dns-resolver-config-refused` types both as printed, with an address in
place of the placeholder, and `ze config validate` accepts each. No configuration
file reaches the second refusal, so `TestParseForwardSourcesAbsentAndWrongType`
proves that it prints that text.

The other hits name an entry in a sentence and give no line to type, so they do
not change: the command that clears the LAN resolver's cache when no resolver runs,
the NTP error for a server that is not synchronized, the refusal of an unknown
address group, the two RIB views that ask for an RTR cache server, and the fleet
messages about the hub's client block. A line without `set` that is added later is
found by review, not by a test.

There is no conversion of an operator's file and no second spelling, because Ze
has no release yet.

A test that asserts a source uses an address the test itself added, and a second
address on the same host, so that `auto` and the address give different packets.

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | A union of an address type and an enumeration completes and validates in every reader of the schema | `connection local ip` has that shape | The editor offers no `auto` | `TestSourceAddressCompletesAuto` | unvalidated |
| A-2 | The mandatory walk reaches a leaf that a grouping brings into a list entry | `ingress-priority` and `collector-address` are such groupings | Absence is accepted | `TestSourceAddressMandatoryInEveryServerEntry` | unvalidated |
| A-3 | A program that reads `system name-server` as a list of texts is found by a search for the path and for the field | search of `internal` and `cmd` | A reader sees no server | `TestNameServerListOtherReaders`, `TestShowMTUReferenceSource`, the resolver tests and `system-name-server-source.ci` | unvalidated |
| A-4 | The NTP library binds a local address given to its query | Ze already gives the library a dial function of its own (`internal/plugins/ntp/query.go`), which can bind the address | The query leaves from the system's choice | `TestNTPQuerySource` | unvalidated |
| A-5 | A closed block can name one leaf below a list entry, and the longest path then wins over the definition block of the group | `service_blocks.go` picks the longest matching path; it accepts only a path that is fixed or ends in a list today | A group without a source is removed, and a firewall rule that names it refuses the start | `TestStartKeepsURLGroupWithoutSource` | unvalidated |
| A-6 | An existing use of the grouping can stay optional while its feature waits for conversion | The compiler applies `mandatory` in a `refine` (RFC 7950 Section 7.13.2; `yang-config-design.md`, "Refining a grouping") | Phase 1 refuses shipped configurations | `TestSourceAddressOptionalUntilConverted` | unvalidated |
| A-7 | Every owner keeps a server with no source in its list and opens nothing for it | Read for each owner on 2026-12-22: each opens its socket from the entry it holds | An owner refuses its configuration and the start fails, or falls to another server | `source-address-start-none-usable` | unvalidated |
| A-8 | A source value the YANG type refuses (such as `any` or an IPv6 address in an IPv4 leaf) and an old-form unknown word are handled by the rescue of `plan/release/fixes/spec-start-from-an-accepted-configuration.md`, not by a per-leaf parse exception | That spec replaces AC-6, AC-7 and AC-8 of `spec-start-survives-a-refused-value.md` per Thomas's 2026-12-23 ruling | Before the rescue lands, a parse-refused source exits 1 at start, which is today's behavior for every parse error | `source-address-start-refused-value` (fresh start with no earlier version) and `spec-start-from-an-accepted-configuration.md` AC-1 and AC-8 | unvalidated |
| A-9 | A failure that a tree check reports at a leaf path reaches the closed block of that leaf | `matchTreeFailure` hands a path that does not end at an entry to `matchServiceBlock`, which picks the longest registered path. Phase 1 lets that path be a leaf below an entry | The value is deleted from the tree, or the start is refused | `TestSourceCheckReachesClosedLeaf` | unvalidated |
| A-10 | The tac_plus-ng interop case can show the server the source that Ze bound | Not known: the suite reaches the container through a published port, and the container software can replace the source there | The server refuses the login, or sees one address for every source | The case first reads the client address in the server's log. When it is replaced, the case dials the container's own address. That fallback runs on Linux only, where the host reaches the container's network. Elsewhere the case is skipped, and the skip names that reason | unvalidated |
| A-11 | Nothing in Ze sets a value on the name of a list or of a plain container and relies on it | Read at the callers of `SetValue` on 2026-12-22: the SSH editor sets a presence container, and `load` sets the values of a parsed tree | A web save or a `load` that works today is refused | `TestSetRefusesListName`, with the existing suites of `internal/component/cli` and `internal/component/web` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A mandatory leaf lands before its closed block is registered, and the router does not start | A start test that exits 1 | Each phase registers the leaf before it makes it mandatory, and `TestEverySourceLeafIsClosedAtStart` walks the schema |
| R-2 | A file in the old form does not start as before. The old `source-address` directly in `radius`, `tacacs` or `l2tp auth radius`, and the bracket form of `system name-server`, are refused by the parser at start and lead to the rescue of `spec-start-from-an-accepted-configuration.md` (or exit 1 when no earlier configuration can run; section 5) | `ze config validate` on the file | Accepted by the rule in `ai/META-DECISIONS.md`, "Ze is pre-release": a form that is replaced before the first release is removed, and "The old form gets the refusal any unknown value gets". The release note tells the owner of each running router to correct the file first |
| R-3 | Answers from two RADIUS sockets are matched to the wrong request | A login that times out in the two-source test | The socket is part of the key of a waiting request |
| R-4 | The conversion misses a fixture, and a suite starts Ze with a server it does not contact | A test that waits for a service | The start log line is an error, so the scoped suites show it |
| R-5 | A syslog connection with a source needs code the standard library lacks, and Ze has two syslog clients, `slogutil` and `crashlog` | A search for `syslog.Dial` with a host destination finds a caller | Both write the datagram through the shared UDP helper, a new dial after a failed write included |
| R-6 | A script that sends a dotted path over REST or gRPC stops working | The API answers the refusal of section 3 | Accepted by the same pre-release rule as R-2. The refusal shows the new form, and the release note and `docs/guide/api.md` give it |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A server is not contacted: logins fall to local accounts, a feed stops refreshing, a clock is not set. Interfaces and BGP sessions are not affected |
| How is it reverted? | A revert of the commits. A file already corrected carries words the older program refuses |
| Who else touches this path? | `spec-no-built-in-servers.md` and `spec-ipsec-local-address-explicit.md` (both use the type and land after this spec), `spec-names-never-through-resolv-conf.md` (every name lookup, after this spec), `spec-start-from-an-accepted-configuration.md` (owns the rescue when `ze start` meets a parse-refused source value or an old-form unknown word; can land before or after this spec), `spec-validation-walks-every-schema-section.md` (the walk of the start check), `spec-vrf-3-linux-instances.md` and `spec-vrf-4-protocols-and-services.md` (both read `source-address` of these entries), `spec-api-config-session-commit-conflicts.md` (it changes how the same API config sessions commit, in the same file; neither needs the other, and the second to land keeps the path words), API clients that send a dotted path, and the shared RADIUS client used by login and L2TP |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze config validate` on a server entry | → | mandatory leaf of the grouping | `test/parse/source-address-required.ci` |
| `ze start` with one server lacking it | → | closed block on the leaf | `test/plugin/source-address-start-one-server.ci` |
| `ze config validate` on `source-address 0.0.0.0` | → | shared source check, registered by the owner | `test/parse/source-address-unspecified.ci` |
| `ze start` on `source-address any` (no earlier version) | → | YANG type refusal before service blocks | `test/plugin/source-address-start-refused-value.ci` |
| A login over SSH | → | RADIUS client socket for each source | `test/plugin/radius-server-source-address.ci` |
| A command authorization | → | TACACS+ dialer | `test/plugin/tacacs-server-source-address.ci` |
| A lookup by the router's resolver | → | DNS client | `test/plugin/system-name-server-source.ci` |
| `show mtu` with no reference address set | → | ICMP socket bound to the source of the name server | `test/plugin/show-mtu-name-server-source.ci` |
| A save of the TACACS+ form in the web interface | → | form fields resolved against the schema | `test/web/service-form-tacacs-save.wb` |
| A set and a delete in a REST config session | → | path words to `SetSegments` and `DeleteSegments` | `test/plugin/rest-config-session-server-entry.ci` |
| A set and a delete in a gRPC config session | → | path words to `SetSegments` and `DeleteSegments` | `test/plugin/grpc-config-session-server-entry.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A server entry of any feature in section 3 has no `source-address` (and on the three listener-bearing services of AC-43, no `source-listener` either), at validate, commit and reload | The configuration is refused. The message names the path, the reason and the `set` line that corrects it. After a refused reload the running services keep their servers | None: every entry Ze initiates to owes it |
| AC-2 | A configuration that uses none of these features, for example interfaces, SSH and a BGP peer that states `local ip` | The commit succeeds and the configured services run as before: the interfaces keep their addresses, SSH accepts a login and the BGP session is Established. No line about a source address is asked for | Absent blocks, because Ze contacts nobody for them |
| AC-3 | `source-address auto` | The connection opens and the operating system chooses the address. `show config` prints `auto` | The kernel's choice may be any local address: that is what the operator asked for |
| AC-4 | `source-address` with an address the router holds, for each feature | The packet that reaches the server carries that address as its source | The port is chosen by the system |
| AC-5 | A value that is neither an address nor `auto`, at validate, commit and reload (AC-30 is the start with no earlier version; with one, `spec-start-from-an-accepted-configuration.md` runs the rescue) | Refused, naming the two accepted forms | None |
| AC-6 | An IPv4 source with an IPv6 server written as an address, or the reverse | Refused at commit, naming both addresses | A server written as a name is accepted; Ze then dials its addresses of the source's family |
| AC-7 | Two TACACS+ servers, one IPv4 with an IPv4 source and one IPv6 with an IPv6 source | Each connection leaves from its own source, and the second answers when the first is down | None |
| AC-8 | Two RADIUS servers with two sources, the first silent | The login succeeds through the second, whose packets carry the second source and the second source as NAS-IP-Address | The first server's requests carry the first address |
| AC-9 | A RADIUS server with `auto`, for login, for accounting and for the check of a silent server | The request carries NAS-Identifier and no NAS-IP-Address, and the server answers it | NAS-Identifier is the host name when none is configured |
| AC-10 | `ze start` with a `url` address group that has no source and, in the same file, a second unrelated error: once in a registered service, once in a block no service registered | First file: Ze starts, and the log and `ze doctor` report both errors, each with its fix. Second file: Ze refuses to start and names the second error | The start that fails, which is what that error does alone |
| AC-11 | `ze start` with one RADIUS server lacking the setting and one that has it | Ze starts, the second server judges logins, and the log and `ze doctor` report the first with its fix | None |
| AC-12 | `ze start` with every RADIUS and TACACS+ server lacking it, `authorization true` and `strict-fallback true` | Ze starts, a local administrator logs in over SSH and can commit the correction, after which the servers judge logins | Local profiles judge commands until then |
| AC-13 | `ze start` with a name server, an NTP server, a BMP collector or a flow collector lacking it, beside one that has it | The other one is used, and BGP sessions reach Established | None |
| AC-14 | Name servers learned by DHCP, with no `name-server` written | Names resolve through the learned servers | The system chooses the source: no entry exists to state it |
| AC-15 | Several `name-server` entries | They are asked in the order written, each from its own source, and `resolv.conf` receives the addresses in that order | None |
| AC-16 | A `file://` archive, syslog to a Unix socket, `backend syslog` with no destination, an address group with `cidr` | Accepted with no source, and the feature works | These send no packet to a server |
| AC-17 | A BGP group states `local ip auto` and its peer states none | Accepted, and the session comes up | Inherited values count for BGP |
| AC-18 | `create bgp peer` with no `local-address` | Refused with the two forms the command takes. With an address, the session leaves from it | None |
| AC-19 | A BMP collector whose source the router does not hold | The log names the collector and the address, and the collector receives a connection only once the router holds the address | Retries continue |
| AC-20 | `ze tacacs show` on a file with sources | Each probe reaches the server from the source written for it | None |
| AC-21 | `ze start` with a `url` address group that has no source and that a firewall rule names, once with a stored list and once without | Ze starts both times and the group stays defined. With a stored list the rule enforces it. Without one the firewall holds the table back. No download runs, and the log and `ze doctor` give the fix | The table held back, which is what Ze does for a list not fetched yet |
| AC-22 | `ze start` with every L2TP RADIUS server lacking it, and a local L2TP user list | Ze starts, and SSH and BGP run. An L2TP session that sends a login is refused, also for a name in the local list. The report gives the fix | None |
| AC-23 | `ze start` with every `forward` server of the LAN resolver lacking it, and a server learned by DHCP | Ze starts. A client's query gets SERVFAIL, and the learned server receives no query | None under `first-usable` |
| AC-24 | `ze start` with every NTP server lacking it, and an NTP server offered by DHCP | Ze starts, and neither the configured nor the offered server receives a request | None |
| AC-25 | `ze start` with every `system name-server` lacking it, and a server learned by DHCP | Ze starts, the router's resolver resolves no name, and the learned server receives no query from it. With `mode merge` written, the learned server answers | Queries to learned servers under `mode merge`, which the operator wrote. Lookups that go through Go's standard resolver, until `spec-names-never-through-resolv-conf.md` lands |
| AC-26 | `ze start` with every RPKI cache lacking it | Ze starts, BGP sessions reach Established, and origin validation is on and gives the result it gives while no cache answers | None |
| AC-27 | `ze start` with every flow collector, BMP collector, hub client and archive lacking it | Ze starts, BGP sessions reach Established, a local login works, and none of these servers receives a connection or a packet | None |
| AC-28 | `source-address` is `0.0.0.0`, `::`, `::0` or `::ffff:0:0`, for each feature of section 3, at validate, commit, reload and start | Validate, commit and reload refuse it. The message names the value and gives a fix with `auto` or an address. `ze start` starts, does not contact that server, and reports the same fix in the log and in `ze doctor` | An IPv4 leaf refuses the three IPv6 spellings as not IPv4, because its type judges them first. At start that parse refusal follows AC-30 (and `spec-start-from-an-accepted-configuration.md` when an earlier version ran). The update check and the MCP server are left out whole at start, as for a missing source |
| AC-29 | BGP `local ip 0.0.0.0` or `::`, stated on the peer or inherited from its group, once with `accept false` and once with `accept true`; and the same address given to `create bgp peer` | With `accept false`: refused with the text of AC-28 for `local ip`. With `accept true`: accepted, and Ze listens on every address at the port of the peer | The accepted case, where the address is the written way to listen on every address. At start a refused `local ip` has the result any refused `local ip` has today |
| AC-30 | `ze start` with `source-address any` on one RADIUS server, with no earlier version in the store | The parser refuses the configuration before starting any service, naming `any` and the two accepted forms (an address or `auto`); Ze exits 1 and opens no connection | When an earlier configuration ran on the router and `spec-start-from-an-accepted-configuration.md` is present, the rescue runs that earlier configuration (owned by that spec's AC-1) |
| AC-31 | `ze start` with a `url` address group that has no source and, in the same group, a second error for which the group is removed today | The group is removed. One report names it and gives both errors with both fixes, and no report says that the group is kept | None |
| AC-32 | A host syslog destination, for the daemon, a forked plugin and a re-executed daemon, writing log lines, plain lines on standard error and a panic. Once with a source, once with none | With a source: every datagram at the collector carries it. With none: the collector receives nothing, the real standard error and the crash file hold the records, and one line names `ze.log.source-address` | Syslog to a Unix socket, which needs no source |
| AC-33 | `ze doctor` on a file with a source for each server, and on one without | Each probe leaves from the written source. Without one, no probe is sent and the report names the missing source | Services with no probe today gain none |
| AC-34 | `show mtu` with no reference address set, on a router started with two name servers. First file: the first entry has no source, the second states an address. Second file: neither has a usable source. Third file: the first entry states `auto` | First: the second server is measured, each probe reaches it from the written address, and the first server receives nothing. Second: the command is refused with the text of section 5, and neither server receives a packet. Third: the first server is measured, from the system's choice | `show mtu host <address>`, `reference-address` and `ze.mtu.reference-address` send from the system's choice, because the operator names an address and no server entry. A tunnel peer with the same address is measured as a peer |
| AC-35 | In the web interface: a save of each service form, a source set on the page of a TACACS+ server entry, and `auto` in the new MCP field | Each save is accepted and the values are in the draft. The TACACS+ form shows no source field, and its server list says where the source is set | None |
| AC-36 | A source address that only an interface of a named network instance holds, for each feature of section 3, at commit | The commit is refused, and the message names the path of the leaf where it now sits | `auto`, which names no address. It needs the check of `spec-vrf-3-linux-instances.md` |
| AC-37 | `ze exabgp migrate --env` on a file whose `log.destination` is, in turn, `192.0.2.60:514`, `/var/log/exabgp.log`, `stdout`, `'stdout'`, `stderr`, `syslog` and empty | Each value is copied as today, and an empty one writes no destination. Only `192.0.2.60:514` gets `source-address auto` beside it, because a commit would refuse it alone. `ze config validate` accepts each result | What the copied text means in ExaBGP is not judged here. AC-28 of `plan/release/fixes/spec-names-never-through-resolv-conf.md` replaces this result |
| AC-38 | Each line of the table of section 10, typed as printed with its placeholders filled in. A line that holds `set` is typed in the editor. The two lines of the LAN resolver in the form of the file are written in a configuration file. The archive line runs twice: with an `https://` location and its source line, and with a `file://` location and no source line | A `set` line: the commit succeeds, and the committed configuration holds the entry with its source. A line in the form of the file: `ze config validate` accepts the file | The `file://` archive, which has no source because it sends nothing. A line that neither the scan nor the search of section 10 can see: one added later without `set`, or one whose path is put together at run time |
| AC-39 | A BGP peer added in the web dialog with a blank `connection local ip`: once in a group that states it, where the operator clears the value the dialog shows, and once with nothing to inherit | The peer is in the draft without a `local ip` of its own. The first commit succeeds and the peer uses the group's value. The second commit is refused, and the message names the two forms | None |
| AC-40 | In one config session, once over REST and once over gRPC, on a router with two RADIUS servers and two name servers: add the name server `192.0.2.53` with its source, set the source of one RADIUS server, delete the other name server `192.0.2.54`, commit | Each request is accepted and the commit succeeds. `show config` prints both sources as sent, `192.0.2.54` is gone, and every other entry is unchanged | None |
| AC-41 | A set on the name of a list, `system name-server` with the value `192.0.2.53`, over REST, gRPC and gNMI | Refused with the text of section 3: HTTP 400 on REST, `InvalidArgument` on gRPC and gNMI. The draft is unchanged | A set on a presence container, on a list whose entry is written on one line, and on a flex container or a freeform block, which no schema of the router holds |
| AC-42 | A dotted path: a REST body whose `path` is a text, a gRPC request with one dotted word, a REST delete with dots; and an empty word in a REST body, in a gRPC request, and at the end of the URL of a REST delete | Refused, and the draft is unchanged. The refusal of a dotted path shows the list of words | A REST delete written with slashes, which is the new form already. A REST delete with an empty word before another word, or with two at the end (`/system//`), gets 307 with the shorter path in `Location`, and the draft is unchanged |
| AC-43 | Option A listener-source reuse on `service dns-resolver`, `environment mcp` and `l2tp auth radius`, and an outbound-only service (e.g. NTP or TACACS+): (a) `source-address listener` with one non-wildcard listener of the target family; (b) `source-address listener` with zero or two or more matching non-wildcard listeners; (c) `source-listener <name>` with two listeners, with a dangling name, with a wildcard listener (`0.0.0.0` or `::`), and with a family mismatch; (d) both `source-address` and `source-listener` set on the same entry; (e) `environment mcp` with `bind-remote false` and a non-loopback `server` ip; (f) `l2tp auth radius` with `source-address listener` / `source-listener`; (g) `source-address listener` or `source-listener` on an outbound-only service; (h) `ze start` on (b), (c) or (d) | (a) Accepted and packets leave from that listener's binding IP without duplicating it. (b) Refused at validate, commit and reload, naming `source-listener <name>`, `source-address auto`, or an explicit IP. (c) Valid named listener accepted and used; dangling, wildcard and family-mismatch refused with specific fix. (d) Refused, naming both leaves. (e) Resolves to `127.0.0.1` (honoring the loopback clamp). (f) Resolves the `environment l2tp server` IPv4 binding IP, binds it and sends it as `NAS-IP-Address`. (g) Refused by the YANG schema. (h) `ze start` keeps starting, holds only the offending server entry (or holds `environment mcp` out whole), and reports the fix | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Adds a RADIUS server and forgets the source | commit, mandatory leaf, refusal with the line to type | `test/parse/source-address-required.ci` |
| 2 | Pins TACACS+ to a management address | commit, dialer, packet at the server | `test/plugin/tacacs-server-source-address.ci` |
| 3 | Restarts a router whose file lacks the setting | start, server not contacted, SSH login by local account, commit of the correction | `test/plugin/source-address-start-local-login.ci` |
| 4 | Runs an IPv4 and an IPv6 name server | list entries, resolver, two sources | `test/plugin/system-name-server-source.ci` |
| 5 | Sets a server and its source from a program | REST or gRPC config session, path words, editor, commit | `test/plugin/rest-config-session-server-entry.ci`, `test/plugin/grpc-config-session-server-entry.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestParseSource` | `auto`, `listener`, addresses, empty and wrong text |
| `TestListenerSourceResolution` | AC-43: single match, zero match, ambiguous match, named `source-listener`, dangling name, wildcard listener, family mismatch, mutual exclusion with `source-address`, and MCP `bind-remote false` loopback clamp | |
| `TestUnstatedSourceOpensNoSocket` | The zero value is an error at the dialer and at the UDP helper | |
| `TestCheckSourceFamily` | Family mismatch for addresses, and acceptance of names. A name with addresses of both families is dialed only at those of the source's family | |
| `TestSourceRefusesUnspecified` | The reader and the shared source check refuse every spelling of AC-28, for both types, and the message names `auto` | |
| `TestSourceCheckReachesClosedLeaf` | With a list registered by the test: a wrong source is reported at the leaf, the value stays in the tree, and strict validation refuses it | |
| `TestEverySourceLeafRefusesUnspecified` | Walks the schema: every source leaf has a registered check, with the two results of section 4. It fills the other mandatory leaves of each entry with a valid value first, so that the source is the only error | |
| `TestCrashlogSyslogSource` | Relay and panic, armed by `Init` and by `InitSeed`: the written source reaches the socket, also after a failed write. With no usable source no socket is opened, and the real standard error and the crash file hold the record | |
| `TestApplyLogConfigCarriesSource` | The source reaches the environment of the process and of a forked plugin, and is not read as a log level | |
| `TestDoctorProbeSource` | In each package of the second table of section 5: the probe leaves from the written source, and none is sent without one | |
| `TestSourceAutoBeforeConversion` | Each of the eight readers of today takes `auto` as it takes an absent leaf | |
| `TestStartRemovedGroupCarriesItsSourceReport` | AC-31, also when the removal comes in a later pass | |
| `TestSourceAddressCompletesAuto` | Editor completion offers `auto` | |
| `TestSourceAddressMandatoryInEveryServerEntry` | Walks the schema: every use of the groupings in an entry is mandatory, or refined with a registered owner's check, `system irr` excepted | |
| `TestEverySourceLeafIsClosedAtStart` | Walks the schema: every source leaf has a registered closed block, or lies in a service block that is left out whole. `system irr` is a named exception, which `spec-no-built-in-servers.md` deletes | |
| `TestSourceAddressOptionalUntilConverted` | A refined use accepts absence, and an unrefined use refuses it | |
| `TestClosedLeafBelowListEntry` | The leaf is matched for a key that holds a slash or a bracket, and another error in the entry is not | |
| `TestStartKeepsURLGroupWithoutSource` | The group stays defined, and any other error in it still removes it | |
| `TestStartKeptFailureHidesNoOtherSection` | A kept failure under a definition list and a second error elsewhere: a registered service is reported, an unregistered block refuses the start | |
| `TestNameServerWithoutSourceHoldsItsClass` | Under `first-usable` a learned server is not selected; under `merge` it is | |
| `TestRADIUSSocketForEachSource` | Two sources, two sockets, answers matched to the right request | |
| `TestRADIUSNASIdentityForEachServer` | NAS-IP-Address by server and NAS-Identifier under `auto`, on login, check and accounting | |
| `TestTACACSBuildWithNoUsableServer` | The chain keeps local login | |
| `TestNTPQuerySource`, `TestDNSClientSource`, `TestSyslogSource` | The bound address reaches the socket | |
| `TestNameServerListOtherReaders` | In the packages of the container network and the web page: each reads the addresses of the list in order, with and without a source | |
| `TestShowMTUReferenceSource` | AC-34: which entry is chosen, the local address the socket is opened with, an entry of the wrong family passed over, and no prober opened on a refusal. `reference-address` and `host` open the socket with no local address. The two tests of today that name the first server and the refusal (`reference_test.go`) state a source and the new line | |
| `TestBuildTACACSFormData` | Changed: the form has no source field, and its server list says where the source is set | |
| `TestBuildMCPFormData`, `TestBuildMCPFormData_SensitiveFields` | Changed: the form has the source of the authorization server, shows a written value, and still masks the same two fields | |
| `TestServiceFormFieldsResolve` | Renders every workbench form with the compiled schema, collects each `field:` name it posts, and resolves it as the save handler does. A form that posts an unknown leaf fails. The test fails when a caller of `workbenchForm` is not in its set | |
| `TestExaBGPDestinationStatesSource` | AC-37, one case for each value. The source is written exactly where the check of section 4 refuses the copied text without one | |
| `TestServerFixLinesStateSource` | AC-38, in `internal/component/config/infra`, where every plugin is linked. It finds the lines that hold `set` in the Go source itself (section 10), and fails on a line that has no entry in the test. It also fails when it finds none | |
| `TestParseForwardSourcesAbsentAndWrongType` | AC-38. Changed: the refusal of a `forward` that is no container prints the entry with its source | |
| `TestConfigSessionPathWords` | In the packages of the API, REST and gRPC: a key with dots, a key with a slash and a key with a colon reach the editor as one word, on set and on delete. The refusals of AC-42. On REST, a delete goes through the server's own `ServeMux`: an empty word before another word gets 307 and its `Location`, `/system//` gets 307 to `/system/`, an empty word at the end gets 400, and after each the draft and the session are unchanged. The tests of today that send a dotted text send words, and the test of `splitPath` goes with it | |
| `TestSetRefusesListName` | AC-41, at `SetValue`: a list and a plain container are refused and the draft is unchanged; a presence container, a one-line list entry, a flex container and a freeform block are accepted | |
| `TestInterfaceUsesCoverSchemaLeaves`, and the refusal table beside it | AC-36. Both exist: the paths of the moved leaves change, and each new place gets a case | |
| `TestSyslogWithoutDestinationReachesLocalDaemon` | AC-16, on Linux. In a mount namespace of its own (`userns.Enter`), the test mounts a private tmpfs on `/dev`, because `Enter` makes only `/run/netns` private, so the syslog of the machine is never reached. With a listener of the test on `/dev/log` and no log variable in the environment, a file with `log { backend syslog; }` alone is loaded, and the listener receives a line that Ze logs. The receipt follows `startVPPShutdownSyslog` in `internal/test/fixture/misc_fixture_vpp_shutdown_test.go`, with a datagram socket | |
| `TestVPPShutdownOwnsDiagnosticCapture` | AC-16, for a destination that begins with `/`. Exists and stays green unchanged: its listener on a Unix socket receives the line, with no source set | |
| `TestLogConfigReloadKeepsSetKeys` | A second load sets a source that was unset and leaves one that was set | |
| `TestAddPeerFormFields` | AC-39. Changed: a blank `connection/local/ip` stays absent, and the commit gives the refusal. In a group that states `local ip` the test first checks that the field shows the group's value, clears it, and posts it blank. Its check that no `name` leaf is written stays | |
| `TestCreatePeerNeedsLocalAddress` | No value is invented | |
| `TestLocalAddressUnspecifiedNeedsAccept` | `0.0.0.0` and `::`, stated and inherited: refused with `accept false`; with `accept true`, accepted and the listener is present | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| IPv4 source | Every IPv4 address but the lowest | First accepted: `0.0.0.1` | Last refused: `0.0.0.0` | N/A: this spec sets no upper limit |
| IPv6 source | Every IPv6 address but the lowest and its IPv4-mapped form | First accepted: `::1` | Last refused: `::` | N/A: this spec sets no upper limit |

### Functional Tests

Each test binds the server on one loopback address and gives Ze a second one the
test added, so the source is visible. The mock servers record the client address.
Each `*-source-address` test runs once with that address and once with `auto`, for
AC-3 and AC-4.

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `source-address-required` | `test/parse/` | Each feature refused without the setting, and accepted with `auto`; AC-43 cases for `source-address listener` and `source-listener <name>` on the three listener-bearing services and refusal on outbound-only services | |
| `source-address-family-mismatch` | `test/parse/` | AC-5: a word that is no address is refused with the two accepted forms. AC-6: the two addresses are named, and a server written as a name is accepted | |
| `source-address-not-needed` | `test/parse/` | AC-2 and AC-16: a file that uses none of the features, `file://`, Unix socket, `backend syslog` with no destination, and `cidr` are accepted. The existing tests that run such files stay green unchanged | |
| `source-address-unspecified` | `test/parse/` | AC-28, one case for each row of section 3. RPKI, BMP sender, flow export, NTP, syslog, MCP and address group each have their own, because no `ze:validate` reaches them. Then the refused and accepted BGP cases of AC-29 | |
| `radius-server-source-address` | `test/plugin/` | Two servers, two sources, failover, NAS-IP-Address (and AC-43 `source-address listener` / `source-listener` on L2TP RADIUS resolving to the IPv4 listener binding IP and `NAS-IP-Address`) | |
| `tacacs-server-source-address` | `test/plugin/` | Login, authorization and accounting from the source. AC-7: an IPv4 and an IPv6 server, with failover. AC-20: `ze tacacs show` from the source | |
| `source-address-start-one-server` | `test/plugin/` | Start with one server of each kind lacking it, beside one that has it; and the start case of AC-28, the same with `0.0.0.0`: one for each service, with its own for RPKI, BMP sender, flow export, NTP, syslog, MCP and address group; and AC-43 start cases for ambiguous, dangling, wildcard or conflicting `listener` / `source-listener`. Syslog, MCP and the update check name one server, so their case has no second one | |
| `source-address-start-refused-value` | `test/plugin/` | AC-30: start with `source-address any` on a fresh store (no earlier version) exits 1 naming the value and opens no connection | |
| `source-address-start-none-usable` | `test/plugin/` | One case for each of AC-22 to AC-27: no server is usable, and a learned one receives nothing | |
| `source-address-start-local-login` | `test/plugin/` | Local login, then the correcting commit | |
| `address-group-start-without-source` | `test/plugin/` | AC-21: start with a firewall rule naming a `url` group that has no source | |
| `source-address-start-second-error` | `test/plugin/` | AC-10, both files | |
| `source-address-reload-refused` | `test/reload/` | The running servers stay | |
| `system-name-server-source` | `test/plugin/` | AC-15: order and source of each server, and the order in `resolv.conf`. AC-14: with no entry written, a learned server answers | |
| `ntp-server-source-address`, `dns-forward-source-address`, `syslog-source-address`, `archive-source-address`, `update-check-source-address`, `mcp-authorization-source-address`, `address-group-source-address` | `test/plugin/` | The server records the source (including AC-43 `source-address listener` and `source-listener <name>` in `dns-forward-source-address` and `mcp-authorization-source-address`) | |
| `bgp-local-address-stated` | `test/plugin/` | AC-17: a group states `local ip auto` and its peer comes up. AC-18: `create bgp peer` is refused without `local-address`, and with an address the session leaves from it | |
| `syslog-source-address-forked-plugin` | `test/plugin/` | AC-32: a forked plugin writes to standard error, and the daemon re-executes itself. The collector records the written source, and records nothing when there is none | |
| `show-mtu-name-server-source` | `test/plugin/` | AC-34, over network namespaces as the other `show-mtu-*` tests: the far side records the source of each echo request, and records none for the entry that is passed over | |
| `service-form-tacacs-save` | `test/web/` | AC-35: change the timeout in the TACACS+ form and save, then set the source on the page of the server entry, then commit | |
| `rpki-source-address`, `bmp-source-address`, `flow-export-source-address`, `hub-client-source-address` | `test/plugin/`, `test/flow-export/`, `test/managed/` | The server records the source, for the four that had the leaf. The BMP test also holds AC-19 | |
| `rest-config-session-server-entry`, `grpc-config-session-server-entry` | `test/plugin/` | AC-40, with the refusals of AC-41 and AC-42. In phase 1b each sets the `port` of a RADIUS server and deletes another one, both keyed by an address. Phase 2 adds the source of the RADIUS server, and phase 4 the name server | |
| `gnmi-set-list-name-refusal` | `test/plugin/` | AC-41 over gNMI | |
| `dns-resolver-config-refused` | `test/plugin/` | Exists, and changes in phase 4 for AC-38. Its three `server` entries state a source. The refusal with no forward server is expected with the new line in full. Two cases are added: the refused file with that line typed in, and the refused file with the line of `parseForwardSources` typed in. Both are accepted | |

### Interop Tests
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `radius-login-source-auto` | `test/interop-radius/` | FreeRADIUS | A request with NAS-Identifier alone is accepted | |
| `radius-subscriber-two-sources` | `test/interop-radius-subscriber/` | FreeRADIUS | Login and accounting with a source for each server | |
| A new case of `TestTacPlusNGInterop` (`internal/component/tacacs/tacplusng_docker_test.go`) | `test/interop-tacacs/` (`Dockerfile.tacplusng`, no scenario directory) | tac_plus-ng | The server's `device` entry, which admits every address today, admits only the configured source in this case, and the login succeeds. A login from a second source is rejected (A-10) | |

## Subsystems changed

- `internal/component/config/yang/coreyang` - the two types and the two groupings
- `internal/component/config` - a closed block on one leaf below a list entry, a start check that a kept failure does not cut short, the leaf path in the report of an entry check, and the helper that registers the source check with its closed leaf
- `internal/core/network` - the source value, its reader, the check, the dialer and the UDP helper
- `internal/core/slogutil` - the syslog connection, and the source in the environment
- `internal/core/crashlog` - the syslog connections of the standard error relay and of a panic
- `internal/core/diagnostic` - the reachability probes of `ze doctor` take a source
- `internal/core/dnssource` - a resolver record carries its source
- `internal/component/config/system` - name servers, archive and update-check settings and checks
- `internal/component/config/archive` - the upload connection
- `internal/component/radius` - source for each server, sockets, NAS identity
- `internal/component/tacacs` - source for each server, and the probe command
- `internal/component/l2tp/plugins/authradius` - source for each server, NAS identity
- `internal/component/bgp/yang` - the shared type for `local ip`
- `internal/component/bgp/reactor` - no invented `auto`
- `internal/component/bgp/plugins/cmd/peer` - the keyword of `create bgp peer`
- `internal/component/bgp/plugins/bmp` - no fallback, and the block registration
- `internal/component/bgp/plugins/rpki` - the shared value
- `internal/component/resolve/dns` - the DNS client
- `internal/component/resolve/irr` - passes `auto` to the shared dialer when `system irr` states no source, so it works as today
- `internal/component/managed` - the hub connection
- `internal/component/plugin/yang` - the hub client entry
- `internal/component/mcp` - the authorization server contact
- `internal/component/hub/yang` - the syslog setting
- `internal/plugins/flowexport` - the shared value
- `internal/plugins/ntp` - the setting and the query
- `internal/plugins/dnsresolver` - the setting and the exchange
- `internal/plugins/addressgroup` - the download of a `url` list
- `internal/plugins/container/network` - reads the addresses of the `name-server` list
- `internal/component/web` - the TACACS+ and MCP forms, the DNS page that reads the `name-server` list, and the dialog that adds an entry
- `internal/component/mtu/cmd` - the name server `show mtu` probes, and the source of the probe
- `internal/component/mtu/yang` - the help text of `reference-address`
- `internal/exabgp/migration` - the source beside a copied log destination that a commit would otherwise refuse
- `internal/component/api` - config session paths as words, with the REST and gRPC servers below it and their definition in `api/proto/ze.proto`
- `internal/component/cli` - the refusal of a set on the name of a list or of a plain container
- `cmd/ze/hub` - construction of the shared DNS resolver

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `ze-types.yang` and the YANG of each owner |
| YANG validation constraints | Yes | A union of the address types and an enumeration, and `mandatory true` |
| YANG custom validators | Yes | No `ze:validate`. One tree check, registered by each owner for its list or block: a missing source where a condition applies, the family, and `0.0.0.0` and `::` |
| CLI commands/flags | Yes | `create bgp peer` requires `local-address` |
| CLI grammar (keyword before value) | Yes | The keyword precedes the value |
| Editor autocomplete | Yes | From the enumeration |
| Functional test for new RPC/API | Yes | See Functional Tests. No new RPC: the set and delete requests of a config session change the form of `path` |
| Pipe completeness | N-A | No command answer changes |
| Env var registration | Yes | `ze.log.source-address`, because `ze.log.destination` can name a server. The list entries have no environment form |
| Doctor check for runtime dependencies | No | No new file, port or service. The existing reachability checks probe from the written source |
| Doctor code per problem class | Yes | `doctor-service-not-started` at start; a refusal is reported by configuration validation; each connection failure keeps its service's code |
| Prometheus counters/metrics | N-A | No new state |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP message changes |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/outbound-source-address.md` |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md`, `docs/architecture/config/yang-config-design.md` |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` (`create bgp peer`) |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md`, for the same command. `docs/guide/api.md`, for the paths of REST and gRPC config sessions, and its example `ospf.redistribute.bogus.nssa-propagate`. `docs/architecture/api/architecture.md`, "gNMI Transport", which says that the dotted split would break on addresses |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md` |
| 6 | Has a user guide page? | Yes | `docs/guide/radius.md`, `tacacs.md`, `l2tp.md`, `bmp.md`, `rpki.md`, `flow-export.md`, `fleet-config.md`, `dns-resolver.md`, `operations.md` (the table of environment variables) |
| 7 | Wire format changed? | No | RADIUS attributes keep their format |
| 8 | Plugin SDK/protocol changed? | No | The delivered section is the configuration text |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc2865.md`, `rfc2866.md` |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md`, for the client address the mock servers record. The same page and `docs/architecture/testing/ci-format.md`, for the syslog source the runner sets |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Searched the two comparison pages for "source address": no hit |
| 12 | Internal architecture changed? | Yes | `docs/architecture/resolve.md`, `docs/architecture/fleet-config.md`, `docs/architecture/aaa-tacacs.md`. `docs/architecture/diagnostics/path-mtu.md`, "The reference address", which says that the first name server is the reference. `docs/architecture/web-workbench-pages.md`, for the TACACS+, MCP and DNS forms. `docs/architecture/exabgp-bridge.md`, if it describes the migrated syslog destination. `docs/architecture/diagnostics/crash-capture.md`, which says that everything Go code writes to standard error is forwarded to syslog whenever `ze.log.destination` is configured: a host destination now also needs a source. `docs/architecture/config/environment.md` and `docs/architecture/config/environment-block.md`, for `ze.log.source-address` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None registered or removed |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived at implementation with `./le spec citation anchors` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Every page that shows a server entry of section 3 |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/outbound-source-address.md` | It says optional, and names five services | 8 |
| User documentation (`docs/guide/`, `docs/features/`) | `configuration.md`, `radius.md`, `tacacs.md`, `l2tp.md`, `bmp.md`, `rpki.md`, `flow-export.md`, `fleet-config.md`, `dns-resolver.md`, `migrating-from-vyos.md`, `command-reference.md`, `plugins.md`, `production-diagnostics.md`, `operations.md`, `api.md`, `docs/features/dns-resolver.md`, `docs/features/interfaces.md` | Examples lack the setting, and the old section says that omission is allowed. `api.md` shows a dotted path (phase 1b) | each phase, its own pages |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/use-cases/transit-edge-rpki/index.md`, `fttp-cpe/index.md`, `route-server/index.md`, `appliance-lifecycle/index.md` | Their configurations would be refused | 8 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: searched the three pages for "source address" and "source-address" | Nothing | - |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `radius.md`, `tacacs.md`, `dns.md`, `rpki.md`, `bgp-rpki.md`, `flow-export.md`, `fleet.md`, `l2tp.md`, `system.md`, `transit-edge-with-rpki.md`, `route-server-at-an-ixp.md`, `rest-api.md`, `grpc-api.md` | The same examples, and the dotted path in `rest-api.md`. `grpc-api.md` lists `SetConfig` and `DeleteConfig` and does not say that a path is a list of words | wiki sync |

## Design presentation

### What changes

Every server Ze connects to says which local address Ze uses: an address, or
`auto` for the system's choice. On the three services that bind their own
listeners (`service dns-resolver`, `environment mcp`, `l2tp auth radius`),
`source-address` also accepts `listener` (or the mutually exclusive
`source-listener <name>`) so the operator does not duplicate a listener's
binding IP (item 16). Ze refuses a commit that leaves it out and gives
the line to type. RADIUS, TACACS+ and L2TP RADIUS state it for each server
instead of once, and `system name-server` becomes a list so that each name server
can state it. A router whose file lacks it still starts: the server concerned is
not used, `ze doctor` says so, and local accounts still log in. A file that still
states the address for the whole RADIUS, TACACS+ or L2TP RADIUS block, lists the
name servers in brackets, or holds a parse-refused value such as `source-address any`,
is refused by the parser at start; under `spec-start-from-an-accepted-configuration.md`,
Ze runs the last configuration that ran on this router (or exits 1 when none can run;
items 9 and 11).

A program that configures Ze over REST or gRPC names a path as a list of words
and no longer as one dotted text, because an address used as a key holds dots
(item 14). `ze exabgp migrate --env` adds `source-address auto` where a commit
would otherwise refuse the log destination it copies (item 15).

### Before and after

1. One address for all servers becomes one for each.

```text
before: radius { source-address 192.0.2.1; server 192.0.2.10 { key "k"; } }
after:  radius { server 192.0.2.10 { key "k"; source-address 192.0.2.1; } }
```

2. A name server gets a block.

```text
before: name-server [ 192.0.2.53 2001:db8::53 ];
after:  name-server 192.0.2.53 { source-address auto; }
        name-server 2001:db8::53 { source-address auto; }
```

3. An NTP server with nothing written about the source.

```text
before: accepted
after:  error: environment ntp server time1: source-address is not set
          why: Ze opens this connection, so the configuration states the address it sends from
          fix: set environment ntp server time1 source-address auto
```

4. `ze start` on that file.

```text
before: starts, and the system chooses the address
after:  starts, does not ask time1, and reports it in the log and in ze doctor with the same fix
```

5. A peer created by command: `local-address` must be given, an address or `auto`. Before, Ze used `auto` without saying so.

6. A RADIUS server with `auto` receives the router's name (NAS-Identifier) and no NAS-IP-Address.

7. `ze start` when no server of a list has the setting. Ze starts and contacts none of them. It does not ask another server in their place, for example one learned by DHCP.

```text
file:   environment { ntp { server time1 { address 192.0.2.123; } } }
        DHCP offers the NTP server 192.0.2.200
result: Ze asks neither, the clock is not set by NTP, and ze doctor gives the line to type
```

8. `0.0.0.0` and `::` as a source.

```text
file:   system authentication radius server 192.0.2.10 source-address 0.0.0.0
before: accepted, and the system chooses the address
after:  error: system authentication radius server 192.0.2.10: source-address 0.0.0.0 is not an address Ze can send from
          why: it means any address, and the word for that is auto
          fix: set system authentication radius server 192.0.2.10 source-address auto, or give an address of this router
```

BGP `local ip 0.0.0.0` stays accepted with `accept true`, where it makes Ze listen on every address. With `accept false` it is refused. This is an agent's reading, not Thomas's words.

9. `ze start` on a value that is no address, for example `source-address any`.

```text
before: Ze does not start
after:  the parser refuses the value; under spec-start-from-an-accepted-configuration.md
        Ze runs the last configuration that ran on this router and reports the line to
        correct, or exits 1 when no earlier configuration can run
```

10. `strict-fallback true` when no TACACS+ server has a source.

```text
file:   tacacs { authorization true; strict-fallback true; server 192.0.2.20 { key "k"; } }
before: the system chooses the address, and Ze refuses each command that no server judges
after:  at validate, commit and reload: refused
        at start: no TACACS+ server is asked, local accounts log in, and the local profiles judge their commands until the source is written
```

11. `ze start` on a file that still has the old form.

```text
file:   system authentication radius source-address 192.0.2.1
before: starts
after:  refused by the parser as an unknown word; leads to the rescue of
        spec-start-from-an-accepted-configuration.md, or exits 1 when no earlier
        configuration can run

file:   l2tp auth radius source-address 192.0.2.1
before: starts
after:  refused by the parser as an unknown word; leads to the rescue of
        spec-start-from-an-accepted-configuration.md, or exits 1 when no earlier
        configuration can run

file:   system name-server [ 192.0.2.53 ]
before: starts
after:  refused by the parser, because a list entry begins with its key; leads to the
        rescue of spec-start-from-an-accepted-configuration.md, or exits 1 when no
        earlier configuration can run
```

12. `show mtu` with no reference address set, on a router that started with a name server without a source. This is an agent's design.

```text
file:   system { name-server 192.0.2.53; name-server 192.0.2.54 { source-address 192.0.2.1; } }
before: probes 192.0.2.53 from the address the system chooses
after:  sends nothing to 192.0.2.53, and probes 192.0.2.54 from 192.0.2.1

file:   system { name-server 192.0.2.53; }
after:  error: show mtu has no reference address: no system name-server has a usable source-address
          why: Ze sends to a name server only from the source written on its entry
          fix: set system name-server 192.0.2.53 source-address auto, or set environment mtu reference-address <address>
```

13. The web interface. The TACACS+ form has no source field any more: the source of each server is set on the page of that server. The MCP form gains a field for the source. A BGP peer added with a blank `local ip` is no longer given `auto`: it takes the value of its group, and with none the commit asks for it.

14. A path in a REST or gRPC config session. The form is an agent's design.

```text
REST set
before: {"path":"system.name-server","value":"192.0.2.53"}
        no path can name what lies below 192.0.2.53
after:  {"path":["system","name-server","192.0.2.53","source-address"],"value":"auto"}

REST delete
before: DELETE .../system/name-server/192.0.2.53 looks for "192", "0", "2" and "53"
after:  the same request deletes the entry 192.0.2.53

gRPC set
before: path: "system.name-server"
after:  path: "system" path: "name-server" path: "192.0.2.53" path: "source-address"

a dotted text on either
before: {"path":"bgp.router-id","value":"10.0.0.1"} is accepted
after:  refused, and the refusal shows {"path":["bgp","router-id"],"value":"10.0.0.1"}

system authentication tacacs server set to 192.0.2.20, on any interface
before: answered as done, and no server exists
after:  error: system authentication tacacs server is a list, so it takes no value
```

15. `ze exabgp migrate --env` copies ExaBGP's `log.destination` unchanged, as today. It adds a source only where a commit would otherwise refuse the text.

```text
file:   log.destination is 192.0.2.60:514
before: environment log destination 192.0.2.60:514
after:  environment log destination 192.0.2.60:514
        environment log source-address auto

file:   log.destination is stdout
before: environment log destination stdout
after:  the same, with no source
```

`stderr`, `syslog`, a value that begins with `/` and an empty value get no source either. This is an interim step. ExaBGP itself does not read `192.0.2.60:514` as a syslog server: only `host:<location>` names one there. `plan/release/fixes/spec-names-never-through-resolv-conf.md` decides what each value becomes, and lands after this spec.

16. Reusing a listener's binding IP without duplicating it (Option A), on `service dns-resolver`, `environment mcp` and `l2tp auth radius`.

```text
file:   service dns-resolver {
            listener lan { ip 192.0.2.1; port 53; }
            forward { server 198.51.100.53 { source-address listener; } }
        }
result: forwards from 192.0.2.1; changing listener lan's ip moves the source automatically

file:   two non-wildcard IPv4 listeners (lan and dmz) with source-address listener
after:  error: service dns-resolver forward server 198.51.100.53: source-address listener matches multiple IPv4 listeners (dmz, lan)
          why: Ze will not pick one listener silently
          fix: set service dns-resolver forward server 198.51.100.53 source-listener <name>, source-address auto, or an explicit IP
```

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| One source for the service, with an override for a server | Thomas said "yes" to an address on each server, and one address cannot serve IPv4 and IPv6 servers |
| `default auto` | It applies without being written, which the decision forbids |
| Keep `name-server` as a leaf-list and add one address for each family | It is one address for a list of servers |
| Turn every single-server block into a list with one entry | It makes the check native YANG, and changes three blocks to hold a list that can never have two entries |
| Send the address the kernel chose as NAS-IP-Address under `auto` | It changes when a route changes, and NAS-Identifier already satisfies the RFC |
| Leave the whole RADIUS or TACACS+ block out at start when one server is wrong | It takes away a server that works |
| Remove from the list, at start, each server without a source | An empty list fails the start for L2TP RADIUS and the LAN resolver, moves NTP and name servers to learned servers, and turns RPKI validation off |
| Let the address-group owner accept a missing source at start and report it itself | It needs a second way to refuse and a second way to report, and every other list needs the closed leaf in any case |
| Read NAS-IP-Address in a CoA request with this spec | Thomas's decision does not need it, `auto` leaves no address to compare with, and another spec owns it |
| Refuse every command at start when `strict-fallback true` and no TACACS+ server is left | The operator could log in and not correct the file |
| Make `connection local ip` mandatory in YANG | The mandatory walk does not count inherited values, so a group could not state it |
| Refuse `0.0.0.0` and `::` in the type, for BGP too | A dynamic group has no other way to listen on every address, because `auto` opens no listener |
| Refuse them with a `ze:validate` on the groupings | It never runs for `bgp`, `flow-export`, `environment` and `policy`, and would wait for another spec |
| Read `0.0.0.0` and `::` as `auto` | It keeps two spellings of one choice, and the operator would not have said clearly that the system chooses |
| Quote or escape a key inside the dotted text of REST and gRPC | It is a second grammar to learn and to parse, and gNMI already passes words |
| Keep the dotted text beside the list of words | Two spellings of one path, and the dotted one still cannot name an address |
| Write a REST or gRPC path as the words of a `set` line, with spaces | A key that holds a space needs quoting again |
| Always require `source-listener <name>` with no bare `source-address listener` | Most services bind a single listener per family; `source-address listener` keeps the common case terse while `source-listener <name>` handles multiple listeners explicitly |

### Documents departed from

- `docs/architecture/fleet-config.md`, "Configuration": the page calls the hub client's `source-address` optional. Afterwards it says that it is an address or `auto`, and required.
- `docs/architecture/config/environment.md`, "Design decisions" (the two 2026-12-24 precedence and automatic-CLI-option rows: `plan/records/ruling-env-cli-config-precedence.md` and its superseding row `plan/records/ruling-cli-over-env-precedence-and-overlap-logging.md`):
  - Before (rulings): every newly registered environment variable automatically exposes a matching CLI option derived from its name (under `CLI > env > config` precedence), warns on overlapping env keys, and logs normal cross-layer overrides at `INFO`.
  - After (temporary departure approved by Thomas on 2026-12-24): `ze.log.source-address` is registered with `env.MustRegister` beside `ze.log.destination`, preserving `env > config` precedence via `ApplyLogConfig` and wiring no hand-coded flag, until a dedicated follow-up spec implements automatic CLI-option derivation (under `CLI > env > config`), overlapping-key `WARN`, and cross-layer `INFO` logging for all registered `ze.*` variables.

### Choices for Thomas

Both are answered. No choice is open in this spec.

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Ze has built-in servers that no line of the configuration names: `whois.radb.net`, PeeringDB, the five RIR files, Flowtriq, Docker Hub. Example: a peer with an IRR filter and no `system irr` block. Must the operator write the source? | (a) yes: Ze does not contact the server until its source is written; (b) no: the built-in server uses the system's choice until the operator writes its block | Answered 2026-12-22: "We should explicitly configure them but have autocomplete for the known one. By default no DNS servers or no whois server would be contacted without an explicit configuration from the client. So people running the services cannot complain that we are sending traffic to them". The answer goes further than option (a): the server must be written too. An agent derived from it that the rule covers every built-in server, not DNS and whois alone, and that a spec of its own does the work: `plan/release/fixes/spec-no-built-in-servers.md` |
| C-2 | An IPsec peer is not a server, but Ze can start the connection to it. Today `local-address` may be absent: Ze then uses the first IPv4 address of `vpn ipsec interface`, or the system's choice. Example: `peer branch { remote-address 198.51.100.9; }` | (a) the same rule, `local-address <address>` or `auto`, for a peer Ze connects to; (b) leave IPsec as it is | Answered 2026-12-22: "Agree. have the same rules, be consistent", so option (a). An agent placed it in a spec of its own: `plan/release/fixes/spec-ipsec-local-address-explicit.md` |

## Implementation Steps

Each phase converts the configurations, tests and pages of its own features in
the same change, and registers the closed leaf before it makes the leaf mandatory.
After every phase each shipped configuration is valid.

The shared dialer refuses a source that is not stated from phase 1 on. A feature
not converted yet therefore passes `auto` to it when its leaf is absent, and the
phase that converts the feature deletes that. The IRR client keeps it at the end
of this spec, and `spec-no-built-in-servers.md` deletes it.

Phase 1 makes the leaf of the groupings mandatory, and refines it to optional at
each of today's eight uses. The phase that converts a feature deletes its refine.
At the end only the blocks with a condition (section 3) keep one, each with its
owner's check, and `system irr`, whose check comes with
`spec-no-built-in-servers.md`.

Five tests grow with the phases, and each phase adds the cases of its own
features: `source-address-required`, `source-address-unspecified`,
`source-address-family-mismatch`, `source-address-start-one-server` and
`source-address-start-none-usable`. `source-address-required` is written in phase
1 with the RADIUS login case alone. It is red until phase 2, whose last step turns
it green, and it is green at the end of each later phase.

Each owner registers the shared source check and its closed leaf with the one
helper of section 4, in the phase of its feature. From then on `0.0.0.0` and `::`
are refused there at validate, commit and reload, and held at start.
`source-address-unspecified` grows in the same way: it is written in phase 1 with
the RADIUS login case alone, is red until phase 2, and each phase adds the cases of
its own features, there and in `source-address-start-one-server`. Between phase 1
and the phase of a feature, the reader refuses such a value when the feature opens
its connection. No shipped configuration holds one.

The type accepts the word `auto` from phase 1 on, so phase 1 moves the eight
readers of today to the shared reader. There `auto` gives what an absent leaf
gives today. Five of them bind through the shared dialer. RADIUS login, L2TP
RADIUS and flow export bind a socket of their own and do not know the word today.

A phase that converts a feature also converts its other clients (the second table
of section 5), with their cases of `TestDoctorProbeSource`. Phase 5 converts both
syslog clients, `slogutil` and `crashlog`. The test runner sets
`ze.log.destination` for the daemons it starts
(`internal/test/runner/runner_exec.go`, in two places), so phase 5 makes it set
`ze.log.source-address` too. Without that, no test would receive a syslog line.

This spec has no phase-ordering dependency on
`plan/release/fixes/spec-start-from-an-accepted-configuration.md` (AC-30 covers
the fresh-start refusal that exits 1 both before and after the rescue spec
lands). Phase 1b stands apart because it converts API paths and no server, and
lands before phase 2.

1. **Phase: Wiring (MANDATORY FIRST)** -- the types, the mandatory leaf with its eight refines, the two listener-aware groupings (`listener-source-address`, `ipv4-listener-source-address`), the source value, the reader, the shared source check and listener-resolution helper with the helper that registers them, the closed leaf below a list entry (covering both `source-address` and `source-listener` where listener-aware), and the corrected start check, with the two failing wiring tests
   - Tests: `TestParseSource`, `TestListenerSourceResolution`, `TestUnstatedSourceOpensNoSocket`, `TestCheckSourceFamily`, `TestSourceRefusesUnspecified`, `TestSourceAddressCompletesAuto`, `TestSourceAddressOptionalUntilConverted`, `TestSourceAutoBeforeConversion`, `TestClosedLeafBelowListEntry`, `TestStartKeptFailureHidesNoOtherSection` and `TestSourceCheckReachesClosedLeaf` (each with a list registered by the test), `TestStartRemovedGroupCarriesItsSourceReport`, `source-address-unspecified`, `source-address-required`
   - Verify: every shipped configuration is accepted unchanged, an IRR lookup with no source and one with `auto` both reach the server, and the two parse tests fail because a RADIUS server with no source, or with `0.0.0.0`, is still accepted

   **Phase 1b: API paths** -- REST and gRPC pass path words to `SetSegments` and `DeleteSegments`, `splitPath` and the dotted form go, and a set on the name of a list or of a plain container is refused. The gRPC code is generated again from `api/proto/ze.proto`. The callers in the tests and in `internal/test/fixture`, and `docs/guide/api.md`, are converted. It needs nothing from phase 1 and lands before phase 2, because phase 2 moves settings into entries that REST and gRPC cannot name today
   - Tests: `TestConfigSessionPathWords`, `TestSetRefusesListName`, `rest-config-session-server-entry`, `grpc-config-session-server-entry`, `gnmi-set-list-name-refusal` (with a list of today until phase 4, then `system name-server`), and the existing suites of the API, the editor and the web interface
   - Verify: over REST and over gRPC, one RADIUS server keyed by an address is changed and another is deleted, and the commit succeeds. A dotted path and a set on a list name are refused
2. **Phase: login servers** -- RADIUS, TACACS+, L2TP RADIUS. The setting leaves the block and the grouping, not refined, enters each `server` entry (`ipv4-listener-source-address` on L2TP RADIUS, adding `environment` to `ConfigReads`, updating `parseRadiusSections` and config decoding in `internal/component/l2tp/plugins/authradius/register.go`, and resolving `listener`/`source-listener`), so the schema refuses absence. The web form for TACACS+ loses its `source-address` field in the same change, because the form can save nothing once the leaf is gone. The printed line of the TACACS+ client gains the source
   - Tests: `TestServerFixLinesStateSource`, written here with the places of these three features, the RADIUS source in `rest-config-session-server-entry` and `grpc-config-session-server-entry`, `TestBuildTACACSFormData`, `TestServiceFormFieldsResolve`, `service-form-tacacs-save`, the three moved paths of `TestInterfaceUsesCoverSchemaLeaves`, `TestRADIUSSocketForEachSource`, `TestRADIUSNASIdentityForEachServer`, `TestTACACSBuildWithNoUsableServer`, `TestDoctorProbeSource`, `radius-server-source-address`, `tacacs-server-source-address`, `source-address-start-local-login`, `source-address-reload-refused`, `source-address-start-refused-value`, the five growing tests with the cases of these three features, and the three interop scenarios
   - Verify: login and failover from two sources, and `source-address-required` and `source-address-unspecified` are green
3. **Phase: entries that have the leaf** -- RPKI, BMP, flow export, hub client: their refines go
   - Tests: the four `*-source-address` tests, and their cases in `TestDoctorProbeSource` and the growing tests
   - Verify: only `system irr` still refines the leaf
4. **Phase: name servers** -- the list, the resolver, the snapshot, the LAN resolver (`listener-source-address` on `service dns-resolver forward server` with resolution against `service dns-resolver listener`), the other readers of the list (section 3), the probe of `show mtu` (section 5), the printed lines of section 10 that name a server, with the two of the LAN resolver in the form of the file (`checkEnabled`, `parseForwardSources`), and the help texts of `name-server` and `reference-address`, which say "the first server" today
   - Tests: `TestShowMTUReferenceSource`, `show-mtu-name-server-source`, the name server and LAN resolver lines in `TestServerFixLinesStateSource`, `dns-resolver-config-refused` and `TestParseForwardSourcesAbsentAndWrongType` for the two lines without `set`, the name server in `rest-config-session-server-entry`, `grpc-config-session-server-entry` and `gnmi-set-list-name-refusal`, `TestDNSClientSource`, `TestNameServerWithoutSourceHoldsItsClass`, `TestNameServerListOtherReaders`, `system-name-server-source`, `dns-forward-source-address`, and their cases in `TestDoctorProbeSource` and the growing tests
   - Verify: order kept; learned servers used when none is written, and not used when one is written without a source
5. **Phase: NTP, syslog with crash capture, archive, update check, MCP** -- with `listener-source-address` and `listener`/`source-listener` resolution (honoring `bind-remote false` loopback clamp) on `environment mcp oauth`, the `source-address` and `source-listener` fields of the web form for MCP, its printed line, the line of the archive command, and the source beside the log destination that `ze exabgp migrate --env` copies
   - Tests: `TestBuildMCPFormData`, `TestBuildMCPFormData_SensitiveFields`, `TestExaBGPDestinationStatesSource`, `TestSyslogWithoutDestinationReachesLocalDaemon`, `TestVPPShutdownOwnsDiagnosticCapture`, `TestLogConfigReloadKeepsSetKeys`, the MCP, archive and update check lines in `TestServerFixLinesStateSource`, `TestNTPQuerySource`, `TestSyslogSource`, `TestCrashlogSyslogSource`, `TestApplyLogConfigCarriesSource`, `ntp-server-source-address`, `syslog-source-address`, `syslog-source-address-forked-plugin`, `archive-source-address`, `update-check-source-address`, `mcp-authorization-source-address`, `source-address-not-needed`, and their cases in `TestDoctorProbeSource` and the growing tests
   - Verify: each server records the source, and the syslog server records it from the daemon and from a forked plugin. The existing `expect=syslog:` tests are green
6. **Phase: address-group `url` lists**
   - Tests: `address-group-source-address`, the address-group lines in `TestServerFixLinesStateSource`, the `cidr` case of `source-address-not-needed`, the cases of the growing tests, `TestStartKeepsURLGroupWithoutSource`, `address-group-start-without-source`, `source-address-start-second-error`, and the three schema walks `TestSourceAddressMandatoryInEveryServerEntry`, `TestEverySourceLeafIsClosedAtStart` and `TestEverySourceLeafRefusesUnspecified`, which can pass only when the last list is converted
   - Verify: a download leaves from the written source, and every refine that remains has its owner's check, `system irr` excepted
7. **Phase: BGP** -- the shared type, `create bgp peer`, and the web dialog that adds a peer
   - Tests: `TestAddPeerFormFields`, `TestCreatePeerNeedsLocalAddress`, `TestLocalAddressUnspecifiedNeedsAccept`, `bgp-local-address-stated`, the BGP cases of AC-29 in `source-address-unspecified`, and the existing BGP suites
   - Verify: no behavior change for a configured peer, except the refusal of `0.0.0.0` and `::` with `accept false`; `test/plugin/bus-dynamic-peer.ci` is green unchanged
8. **Phase: remaining pages** -- the feature declaration, the guide section and the website pages

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every row of section 3 has a refusal, a start test and an observed source |
| Correctness | No outbound socket of a listed service opens without the shared value |
| Naming | The leaf is `source-address` everywhere but BGP `local ip` |
| Data flow | The text is parsed once, by its owner, with the shared reader |
| Operator errors and doctor codes | Every refusal ends with the exact `set` line |
| Rule: `ai/rules/plugins.md` | No core file names a feature |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| One declaration of the leaf | search the YANG files for a `source-address` leaf that is not from the groupings; only firewall and policy matches remain |
| No silent choice | `TestUnstatedSourceOpensNoSocket` |
| One spelling of the system's choice | `TestSourceRefusesUnspecified`, `TestEverySourceLeafRefusesUnspecified`, `source-address-unspecified` |
| Start keeps working | `source-address-start-one-server`, `source-address-start-none-usable`, `source-address-start-refused-value`, `source-address-start-second-error` |
| Repository configurations converted | the scoped suites start with no `doctor-service-not-started` line that a test does not expect |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Input validation | The type refuses anything but an address or `auto`, and the shared source check of each owner refuses every spelling of `0.0.0.0` and `::`. The reader refuses the same values, so a text that reaches it without the check opens no socket |
| Login | A server that is not contacted never lets a user in that a usable server would refuse: the usable servers are still asked first. L2TP sessions are refused when none is usable |
| Fail open | A server without a source receives nothing, and Ze never falls to a learned server in its place, unless the operator wrote `mode merge`. RPKI validation stays on |
| RADIUS answers | An answer is accepted only on the socket that sent the request |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior |
| Lint failure | Fix inline |
| Functional test fails | Check the AC |
| Audit finds a missing AC | Back to the relevant phase |
| 3 fix attempts failed | Stop, report, ask |

## Design Insights

- The comment in `radius/aaa.go` says a backend error drops the whole login bundle. The registry no longer does that: it drops the one backend. The comment is corrected in phase 2.
- `strict-fallback` protects against servers that do not answer. It cannot cover a TACACS+ backend that was never built, because it is a property of that backend.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Mandatory in the grouping, not in each service | Mandatory in each use | One place to change. Thomas's relayed sentence is conditional on the setting being a shared section, which it is (section 1) |
| A value that is not stated is an error at the socket | Treat it as `auto` | A missed reader fails instead of choosing silently |
| At start a server without a source stays in the configuration and is not contacted | Remove it from its list | An empty list fails a plugin's start, or sends Ze to a learned server. One rule serves every list, block and group |
| NAS identity for each server | One identity for the client | The request's address and its attribute stay equal |
| REST and gRPC name a path as a list of words | An escaped dotted text, or both forms | gNMI does it already, and a key can hold any character |
| `name-server` keyed by its address | A named entry with an address | The address is what the operator writes today, and it is unique |

## Known Limitations
- The first contact of a managed device with its hub uses the system's choice, because no configuration exists yet.
- Learned servers use the system's choice.
- A server written as a name is looked up as today, through the host's `resolv.conf`, until `plan/release/fixes/spec-names-never-through-resolv-conf.md` lands.
- A link-local IPv6 source is not accepted, because the type carries no interface. This is the behavior of today; BGP has its own zone handling.
- RADIUS runs over IPv4 only, as today: the client opens IPv4 sockets, although the login server key accepts an IPv6 address.
- Whether the router holds a written address is not checked at commit, except that an address only an interface of a named network instance holds is refused (section 4). A service cannot run in a named instance yet: `plan/post-release/features/spec-vrf-4-protocols-and-services.md` builds that on the check of section 2.
- `ze.log.source-address` has no automatic matching CLI option yet (temporary departure approved by Thomas on 2026-12-24): it preserves `env > config` via `ApplyLogConfig`, and automatic CLI-option derivation (under `CLI > env > config`), overlapping-key `WARN`, and cross-layer `INFO` logging for all registered `ze.*` variables are deferred to a dedicated follow-up spec implementing `plan/records/ruling-env-cli-config-precedence.md` and `plan/records/ruling-cli-over-env-precedence-and-overlap-logging.md`.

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
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, and `./le test functional parse`, `./le test functional plugin`, `./le test functional reload`, `./le test functional managed` and `./le test functional flow-export` for the tests named above, and the interop scenarios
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
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script

---

## Implementation Summary

### What Was Implemented
- **Phase 1 (`f7b3f69686`) — wiring & shared types:** Added `source-address-value`, `ipv4-source-address-value`, `listener-source-address-value`, and `ipv4-listener-source-address-value` plus mandatory `source-address`/`ipv4-source-address` and listener-aware `listener-source-address`/`ipv4-listener-source-address` groupings in `internal/component/config/yang/coreyang/ze-types.yang`; added typed `SourceAddress`, `ParseSourceAddress`, `CheckSourceFamily`, `ListenUDP`, and `DialUDP` in `internal/core/network/source.go` (extracted to leaf `internal/core/network/source/source.go` in `f862675a61`); added `RegisterSourceAddress` and `ResolveListenerSource` in `internal/component/config/source_address.go`; extended `internal/component/config/service_blocks.go` for closed leaves below list entries, non-skipping `validateStartSections`, and same/later-pass removal report merging (AC-31); migrated all 8 existing readers.
- **Phase 1b (`80cd67220b`) — API path words & `SetValue` refusal:** Changed `ConfigSetRequest.path` and `ConfigDeleteRequest.path` to `repeated string` in `api/proto/ze.proto`, removed `splitPath` in `internal/component/api/config_session.go`, updated REST (`internal/component/api/rest/server.go`, `handleConfigSet`/`handleConfigDeleteOrDiscard`) and gRPC (`internal/component/api/grpc/server.go`, `validateGRPCConfigPath`) to pass path word slices, refused `SetValue` on `*config.ListNode` and plain `*config.ContainerNode` in `internal/component/cli/editor_commands.go:refuseUnknownSetting`, and converted fixtures/tests/docs (`docs/guide/api.md`, `docs/architecture/api/architecture.md`).
- **Phases 2 & 3 (`be76d27791`) — RADIUS, L2TP RADIUS (Option A), TACACS+, RPKI, BMP, flow-export, hub client:** Moved mandatory `source-address` onto each `server` entry of RADIUS login (IPv4 only, socket-per-source + `responseKey.socket`, per-server NAS identity), L2TP auth RADIUS (`ipv4-listener-source-address`, Option A against `environment l2tp server`), and TACACS+ (per-server dialer, `ze tacacs show` binding, dropped block-level web form field); removed `mandatory false` refines and registered `config.RegisterSourceAddress` on RPKI, BMP (no OS-default fallback, AC-19), flow-export, and managed hub client; updated doctor probes (AC-33), interop scenarios (`radius-login-source-auto`, `radius-subscriber-two-sources`, `TestTacPlusNGInteropSourceAddress`), `source-address-reload-refused.ci`, and refreshed 90/90 RFC proofs.
- **Phase 4 (`cdc90a3e56`) — router `system name-server`, LAN `service dns-resolver` (Option A), `show mtu`:** Converted `system name-server` to an ordered list with mandatory `source-address`; added `dnssource.SelectWithHeld` and `ConsumerSelection.ServerSources`; updated `internal/component/resolve/dns/resolver.go` (`SetServerEntries`, `queryServer` via `network.DialUDP`), `internal/component/mtu/cmd/{mtu,run,search}.go` (first usable entry, bound ICMP probe, AC-34), `internal/plugins/container/network/verify.go`, `internal/component/web/page_ip_dns.go`, `internal/plugins/dnsresolver/` (Option A `listener-source-address`, AC-23, AC-38 printed lines), `internal/component/config/infra/server_fix_lines_source_test.go`, and leaf-list tests moved to `system conntrack module`.
- **Phase 5 (`f862675a61`) — NTP, syslog/crashlog, archive, update-check, MCP (Option A), ExaBGP migrate:** Registered `ze.log.source-address` in `internal/core/slogutil/slogutil.go` under the approved temporary departure (`env > config`, no hand-wired CLI flag); moved `SourceAddress`/`DialUDP` to vrfnet-free leaf `internal/core/network/source`; guarded host syslog destinations in `slogutil` and `crashlog` (`Init` and `InitSeed`); injected `ze.log.source-address=auto` in `internal/test/runner/runner_exec.go`; converted `environment ntp server` (AC-24), `system archive` (mandatory unless `file://`, AC-16, AC-27, AC-38), `system update-check` (`WholeBlock: true`, AC-33 via `diagnostic.DoctorHTTPReachableFrom`), `environment mcp oauth` (Option A honoring `bind-remote false` clamp to `127.0.0.1`, `KeepCredentialFix`, web MCP form AC-35), and `internal/exabgp/migration/env.go` (AC-37); refreshed 7/7 RFC proofs.
- **Phase 6 (`b4c33de890`) — `policy address-group` `url` lists & 3 repo-wide schema walks:** Added optional `uses zt:source-address` required with `url` in `internal/plugins/addressgroup/yang/ze-address-group-conf.yang`, registered closed leaf `source-address` (not `WholeBlock`) via `config.RegisterSourceAddress`, implemented per-source `http.Client` cache and hostname family filtering in `fetch.go`, kept un-sourced `url` groups defined without fetching (AC-21) with `doctor-service-not-started`, merged second-error removal reports (AC-31), and passed `TestSourceAddressMandatoryInEveryServerEntry`, `TestEverySourceLeafIsClosedAtStart`, and `TestEverySourceLeafRefusesUnspecified`.
- **Phase 7 (`177a269d91`) — BGP `local ip`, `create bgp peer`, web add-peer dialog:** Switched `ze-bgp-conf.yang` and `ze-bgp-api.yang` to `zt:source-address-value`; refused `0.0.0.0`, `::`, `::0`, and `::ffff:0:0` when `accept false` in `internal/component/bgp/reactor/config_nexthop_form.go:applyLocalAddress` and `reactor_peers.go:addPeerLocked` (keeping `accept true` wildcard listeners); stopped `AddDynamicPeerWithGrant` from inventing `auto`; required `local-address <ip|auto>` in `internal/component/bgp/plugins/cmd/peer/create.go:parsePeerCreateSpec`; removed `suggestAutoDefault` from `internal/component/web/handler_config_entry.go` (AC-39).
- **Phase 8 (`aa5232b149`) & closure repairs:** Updated `features/outbound-source-address.md`, `docs/guide/{bmp,l2tp,migrating-from-vyos}.md`, and 4 `website/use-cases/*/index.md` pages; at closure, repaired stale sections in `docs/guide/configuration.md` and `website/use-cases/fleet-management/index.md`, corrected `Real-path tests` filenames in `features/outbound-source-address.md`, cleared exact-path citers in `docs/architecture/core-design.md` and all 6 sibling specs (leaving `docs/architecture/config/yang-config-design.md` row 44 untouched for Thomas's terminal `decision-change` repoint to `1cb2f6f1df`, matching `7891ccae1a`), and wrote `website/changes/fragments/outbound-source-address-explicit.md`.
- **Closure fix 1 (`6ba0070424`) — `ze_bgp` build tag split:** Split `TestAddPeerFormFields` and the `_ "github.com/ze-software/ze/internal/component/bgp/config"` blank import verbatim into `internal/component/web/handler_config_bgp_test.go` (`//go:build ze_bgp`) so `compile-out` builds without `ze_bgp` compile cleanly (verified byte-for-byte 4827 bytes under `ze-test-judge` approval, `go style: OK`, `compile=OK (8)`, `lint=OK (1)`).
- **Closure fix 2 (`153b6c84b3`) — RFC audit verdicts:** Resealed 98 shifted verdicts across 10 stems and independently re-audited/re-stamped 57 stale verdicts across 12 stems (155 JSON files strictly under `standards/rfc/audit/`, 0 status regressions, `./le rfc update` exit 0, `./le rfc check` dropped `436 -> 280` with 0 stale/shifted belonging to our commits).

### Bugs Found/Fixed
- **BMP silent OS fallback:** `internal/component/bgp/plugins/bmp/sender.go` previously fell back to OS-chosen source on invalid `source-address`; fixed in `f7b3f69686` and `be76d27791` (logs collector + `source-address`, keeps collector down, retries). Covered by `source_auto_test.go` and `test/plugin/bmp-source-address.ci`.
- **List/container `SetValue` silent no-op:** `internal/component/cli/editor_commands.go:refuseUnknownSetting` accepted setting values on list names and plain containers; fixed in `80cd67220b`. Covered by `TestSetRefusesListName` and `test/plugin/gnmi-set-list-name-refusal.ci`.
- **Start check cut short by kept definition-list failure:** `internal/component/config/service_blocks.go:validateStartSections` and `excludeInvalidServiceBlocks` skipped other sections while a closed-leaf failure sat under a definition list and split reports on later-pass removal; fixed in `f7b3f69686`. Covered by `TestStartKeptFailureHidesNoOtherSection` and `TestStartRemovedGroupCarriesItsSourceReport`.
- **`slogutil` -> `network` -> `vrfnet` -> `events` -> `report` -> `slogutil` import cycle:** Extracted vrfnet-free leaf `internal/core/network/source/source.go` in `f862675a61`. Covered by `TestSyslogSource` and `TestCrashlogSyslogSource`.
- **Stale `docs/guide/configuration.md` & `website/use-cases/fleet-management/index.md`:** Phase 8 left old optional/block-level `source-address` prose and examples in `docs/guide/configuration.md` (TACACS+, flow-export, `show mtu`, `system name-server`, LAN DNS resolver, `bus hub client`, `## Outbound Source Address`) and omitted `source-address auto;` in `website/use-cases/fleet-management/index.md`; repaired in closure Commit A.
- **Wrong `.ci` filenames in `features/outbound-source-address.md`:** Replaced 6 mismatched test names in `Real-path tests` with actual existing paths on disk in closure Commit A.

### Documentation Updates
- Updated across landed commits: `features/outbound-source-address.md`, `features/policy-address-group.md`, `docs/guide/{api,bmp,command-reference,config-archive,dns-resolver,firewall,flow-export,l2tp,logging,migrating-from-vyos,operations,radius,rpki,self-update,tacacs}.md`, `docs/features/dns-resolver.md`, `docs/architecture/{address-group-owner,exabgp-bridge,fleet-config,resolve,web-workbench-pages}.md`, `docs/architecture/api/{architecture,commands}.md`, `docs/architecture/config/{environment,environment-block}.md`, `docs/architecture/diagnostics/{crash-capture,path-mtu}.md`, `docs/architecture/testing/ci-format.md`, `standards/rfc/short/{rfc2865,rfc2866}.md`, and `website/use-cases/{appliance-lifecycle,fttp-cpe,route-server,transit-edge-rpki}/index.md`.
- Updated at closure (Commit A): `docs/guide/configuration.md` (7 sections + `## Outbound Source Address` with updated `source:` anchors), `features/outbound-source-address.md` (`Real-path tests`), `website/use-cases/fleet-management/index.md` (HEAD-based patch `closure-fleet-management.patch`), `docs/architecture/core-design.md` (bare stem), 6 sibling specs (bare stem), and `website/changes/fragments/outbound-source-address-explicit.md`. `docs/architecture/config/yang-config-design.md` row 44 (`## Design decisions`, added in `1cb2f6f1df`) is left untouched for Thomas's terminal `decision-change` repoint to `1cb2f6f1df` (matching `7891ccae1a`).
- `./le doc index check`: regenerated `ai/DOCS-TO-CODE.md` (659 design docs) and `ai/CODE-TO-DOCS.md` (19006 code paths, 1240 packages); only 1 unrelated pre-existing anchor issue (`docs/functional-tests.md`, `KernelSuite.argv`).
- Public pages (`### Public Pages`): all 17 published `docs/` pages updated across `80cd67220b`..`aa5232b149` and closure Commit A (`docs/guide/configuration.md`); `website/use-cases/fleet-management/index.md` updated in closure Commit A; 4 other use-cases updated in `aa5232b149`; 7 linked website/compare pages (`website/compare/bgp.md`, `website/compare/nos.md`, `website/faq/faq.md`, `website/labs/looking-glass-graph/index.html`, `website/project/index.md`, `website/quality/functional-ci.md`, `website/quality/quality.md`) read and confirmed accurate (not listed under `checked:` in the fragment because `HEAD`'s `newsKeys` does not yet include `checked`).
- Wiki pages left behind until next wiki sync (`../wiki` returned `Operation not permitted` in sandbox): `radius.md`, `tacacs.md`, `dns.md`, `rpki.md`, `bgp-rpki.md`, `flow-export.md`, `fleet.md`, `l2tp.md`, `system.md`, `transit-edge-with-rpki.md`, `route-server-at-an-ixp.md`, `rest-api.md`, `grpc-api.md`.

### Deviations from Plan
- **Approved departure — `docs/architecture/fleet-config.md` ("Configuration"):** Updated in `be76d27791` so `bus/hub/client/<name>/source-address` states required `<ip | auto>` (`0.0.0.0` and `::` refused).
- **Approved temporary departure — `docs/architecture/config/environment.md` (two 2026-12-24 Design decisions rows):** `f862675a61` added prose in `environment.md` documenting `ze.log.source-address` (`env > config`, no hand-wired CLI flag); automatic CLI-option derivation (`CLI > env > config`), overlapping-key `WARN`, and cross-layer `INFO` logging belong to `plan/release/fixes/spec-env-cli-layering-and-system-log.md`.
- **Leaf package extraction (`f862675a61`):** Extracted `internal/core/network/source` to break the `slogutil -> network -> vrfnet -> events -> report -> slogutil` import cycle; `internal/core/network/source.go` re-exports the same types and functions.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Phase 8 left `docs/guide/configuration.md` (TACACS+, flow-export, `show mtu`, `system name-server`, LAN DNS resolver, `bus hub client`, `## Outbound Source Address`) and `website/use-cases/fleet-management/index.md` describing the old optional/block-level behavior | Both pages are published and describe changed settings/examples; `fleet-management/index.md` is also tied via `<!-- source:` links | Closure step 4 doc review and website-page source-link scan | Repaired both pages in closure Commit A (`closure-fleet-management.patch` for shared dirty file) |
| approach | `features/outbound-source-address.md` listed 6 `.ci` test paths that did not match the filenames created by Phases 2–4 | Actual paths are `radius-server-source-address.ci`, `tacacs-server-source-address.ci`, `system-name-server-source.ci`, `dns-forward-source-address.ci`, etc. | Closure step 4 `ls` verification | Updated `Real-path tests` in `features/outbound-source-address.md` |
| build-tag | `internal/component/web/handler_config_test.go` imported `internal/component/bgp/config` and ran `TestAddPeerFormFields` without `//go:build ze_bgp` | Builds without `ze_bgp` (`compile-out`) cannot import `bgp/config` | Phase 7 deferred lint flavor 4 (`compile-out`) | Split `TestAddPeerFormFields` and the blank import verbatim into `internal/component/web/handler_config_bgp_test.go` (`//go:build ze_bgp`, `6ba0070424`) |
| rfc-audit | Phases 1–7 changed files hashed by `standards/rfc/audit/` entries without resealing/re-auditing them | `./le rfc check` requires every shifted and stale audit verdict to be resealed or re-judged | Closure `./le rfc check` run | Resealed 10 shifted stems (98 verdicts) and independently re-audited/re-stamped 57 stale verdicts across 12 stems with 0 regressions (`153b6c84b3`) |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Shared `source-address` type and groupings (`<ip \| auto>`, IPv4, Option A listener-aware) | Done | `internal/component/config/yang/coreyang/ze-types.yang` | 4 groupings; single declaration of leaf |
| Mandatory per-server source on 7 existing + 8 new services | Done | Phases 2–6 commits `be76d27791`, `cdc90a3e56`, `f862675a61`, `b4c33de890` | `system irr` deferred to `spec-no-built-in-servers.md` |
| Option A `listener` / `source-listener` on `service dns-resolver`, `environment mcp`, `l2tp auth radius` | Done | `internal/component/config/source_address.go:ResolveListenerSource` | Outbound-only services reject `listener` |
| Refuse `0.0.0.0`, `::`, `::0`, `::ffff:0:0` (BGP only when `accept false`) | Done | `internal/core/network/source/source.go:ParseSourceAddress`, `internal/component/bgp/reactor/config_nexthop_form.go:applyLocalAddress` | `accept true` retains wildcard listener |
| `ze start` keeps un-sourced entries closed and uncontacted; local accounts log in | Done | `internal/component/config/service_blocks.go`, owner `RegisterSourceAddress` calls | `update-check` and `mcp` remain whole-block |
| REST and gRPC config sessions take path words; `SetValue` refuses list/plain container | Done | `internal/component/api/config_session.go`, `rest/server.go`, `grpc/server.go`, `cli/editor_commands.go:refuseUnknownSetting` | Phase 1b (`80cd67220b`) |
| `ze.log.source-address` carried to `slogutil`, `crashlog`, forked plugins | Done | `internal/core/slogutil/{slogutil,syslog}.go`, `internal/core/crashlog/{crashlog,seed,stderr,recovered}.go` | Approved temporary departure (`env > config`) |
| Conversion of repo configs, fix lines, `ze exabgp migrate --env`, docs | Done | Commits `be76d27791`..`aa5232b149` + closure Commit A | All exact-path citers cleared |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1..AC-6 | Done | `source-address-required.ci`, `source-address-not-needed.ci`, `source-address-family-mismatch.ci`, `TestParseSource`, `TestCheckSourceFamily` | All 15 converted services |
| AC-7..AC-9 | Done | `TestTacacsPerServerSourceIPv4IPv6Failover`, `TestRADIUSSocketForEachSource`, `TestRADIUSNASIdentityForEachServer`, `radius-server-source-address.ci` | Interop scenarios added |
| AC-10..AC-13 | Done | `source-address-start-second-error.ci`, `source-address-start-local-login.ci`, `source-address-start-one-server.ci`, `TestTACACSBuildWithNoUsableServer` | `strict-fallback` local login works |
| AC-14..AC-16 | Done | `system-name-server-source.ci`, `source-address-not-needed.ci`, `TestSyslogWithoutDestinationReachesLocalDaemon`, `TestVPPShutdownOwnsDiagnosticCapture` | Order kept; `file://`/Unix/`backend syslog` exempt |
| AC-17..AC-20 | Done | `bgp-local-address-stated.ci`, `TestCreatePeerNeedsLocalAddress`, `bmp-source-address.ci`, `tacacs-server-source-address.ci` | Note `bgp-local-address-stated` is `needs-linux` on macOS |
| AC-21..AC-27 | Done | `address-group-start-without-source.ci`, `source-address-start-none-usable.ci`, `TestStartKeepsURLGroupWithoutSource`, `TestForwardServerWithoutSourceHoldsClass`, `TestNameServerWithoutSourceHoldsItsClass`, `TestNTPUnusableServerHoldsOffDHCP`, `TestArchiveSchedulerSkipsUnusableSourceAndKeepsHealthy` | Zero usable servers hold class / refuse L2TP |
| AC-28..AC-31 | Done | `source-address-unspecified.ci`, `TestLocalAddressUnspecifiedNeedsAccept`, `source-address-start-refused-value.ci`, `TestStartRemovedGroupCarriesItsSourceReport` | Parse-refused rescue closed separately |
| AC-32..AC-35 | Done | `syslog-source-address.ci`, `syslog-source-address-forked-plugin.ci`, `TestCrashlogSyslogSource`, `TestDoctorProbeSource`, `show-mtu-name-server-source.ci`, `TestShowMTUReferenceSource`, `TestBuildTACACSFormData`, `TestBuildMCPFormData`, `TestServiceFormFieldsResolve`, `service-form-tacacs-save.wb` | All doctor probes and forms updated |
| AC-36..AC-39 | Done | `TestInterfaceUsesCoverSchemaLeaves`, `TestExaBGPDestinationStatesSource`, `TestServerFixLinesStateSource`, `TestParseForwardSourcesAbsentAndWrongType`, `dns-resolver-config-refused.ci`, `TestAddPeerFormFields` | Note unrelated wireguard leaf failure in `TestInterfaceUsesCoverSchemaLeaves` |
| AC-40..AC-43 | Done | `TestConfigSessionPathWords`, `TestSetRefusesListName`, `rest-config-session-server-entry.ci`, `grpc-config-session-server-entry.ci`, `gnmi-set-list-name-refusal.ci`, `TestListenerSourceResolution`, `dns-forward-source-address.ci`, `mcp-authorization-source-address.ci`, `radius-server-source-address.ci` | All Option A cases covered |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Unit tests (core/config/cli/services/web/api/bgp/exabgp/mtu) | Done | Commits `f7b3f69686`..`177a269d91` | All named unit tests exist; `TestSplitPathEdgeCases` and Phase 1 `SourceAutoBeforeConversion` replaced under `ze-test-judge` approval |
| Functional `.ci` & `.wb` tests | Done | `test/{parse,plugin,flow-export,managed,reload,web}/` | All 32 files verified on disk via `ls -1` |
| Interop tests | Done | `test/interop-radius/scenarios/radius-login-source-auto`, `test/interop-radius-subscriber/scenarios/radius-subscriber-two-sources`, `internal/component/tacacs/tacplusng_docker_test.go` | Verified on disk |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| All 33 directories under `## Subsystems changed` | Done | Landed in `f7b3f69686`, `80cd67220b`, `be76d27791`, `cdc90a3e56`, `f862675a61`, `b4c33de890`, `177a269d91`, `aa5232b149`, plus closure fixes `6ba0070424` (2 files) and `153b6c84b3` (155 `standards/rfc/audit/` files) |
| Closure doc/fragment/citer files | Done | 12 files in Commit A (8 whole-file + 4 `hunks` patches): `docs/guide/configuration.md`, `features/outbound-source-address.md`, `website/use-cases/fleet-management/index.md` (patch), `docs/architecture/core-design.md`, 6 sibling specs (3 patches), `website/changes/fragments/outbound-source-address-explicit.md`; `yang-config-design.md` row 44 left for Thomas's `decision-change` repoint to `1cb2f6f1df` |

### Audit Summary
- **Total items:** 43 acceptance criteria, 11 assumptions, 32 functional/web tests, 3 interop scenarios, 3 approved `departs` rows.
- **Done:** All 43 ACs implemented and committed; all closure docs, fragment, and exact-path citers cleared.
- **Partial:** None.
- **Skipped:** None.
- **Changed:** 3 approved design departures recorded in Deviations from Plan; `internal/core/network/source` leaf package extraction.

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| One shared setting, required on every server entry Ze initiates to | Schema walk + functional | `internal/component/config/yang/coreyang/ze-types.yang` (4 groupings), `TestSourceAddressMandatoryInEveryServerEntry`, `TestEverySourceLeafRefusesUnspecified`, `TestEverySourceLeafIsClosedAtStart`, `test/parse/source-address-required.ci`, `test/parse/source-address-unspecified.ci` |
| Validate/commit/reload refuse omission with exact `set` line | Functional + reload | `test/parse/source-address-required.ci`, `test/reload/source-address-reload-refused.ci`, `TestServerFixLinesStateSource` |
| `ze start` keeps starting, leaves un-sourced entries closed, and keeps local login | Functional | `test/plugin/source-address-start-one-server.ci`, `test/plugin/source-address-start-none-usable.ci`, `test/plugin/source-address-start-local-login.ci`, `test/plugin/source-address-start-second-error.ci`, `test/plugin/address-group-start-without-source.ci`, `test/plugin/source-address-start-refused-value.ci` |
| Packets leave from configured IP (or `listener` / `auto`) across services | Unit + functional + interop | `radius-server-source-address.ci`, `tacacs-server-source-address.ci`, `rpki-source-address.ci`, `bmp-source-address.ci`, `flow-export-source-address.ci`, `hub-client-source-address.ci`, `system-name-server-source.ci`, `show-mtu-name-server-source.ci`, `dns-forward-source-address.ci`, `ntp-server-source-address.ci`, `syslog-source-address.ci`, `syslog-source-address-forked-plugin.ci`, `archive-source-address.ci`, `update-check-source-address.ci`, `mcp-authorization-source-address.ci`, `address-group-source-address.ci`, `bgp-local-address-stated.ci`, `radius-login-source-auto`, `radius-subscriber-two-sources`, `TestTacPlusNGInteropSourceAddress` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| `system irr` optional source (and other built-in servers) | Choice C-1 split into its own spec | `plan/release/fixes/spec-no-built-in-servers.md` |
| `ze.log.source-address` automatic CLI flag, `CLI > env > config`, overlap `WARN`, cross-layer `INFO` | Approved temporary departure on 2026-12-24 | `plan/release/fixes/spec-env-cli-layering-and-system-log.md` |
| Hostname lookups off `/etc/resolv.conf` and ExaBGP `log.destination` `host:` mapping | Separate scope owned by follow-up spec | `plan/release/fixes/spec-names-never-through-resolv-conf.md` |
| IPsec peer `local-address` | Choice C-2 split into its own spec | `plan/release/fixes/spec-ipsec-local-address-explicit.md` |
| RFC 5176 CoA `NAS-IP-Address` comparison | Explicit non-goal (section 6) | `plan/post-release/features/spec-rfc5176-remaining-defect-classes.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/outbound-source-address-explicit-3d5bc0ff-a8a6-4dc5-93a2-92f6915fd04e.md` |
| `./le spec review check` | Verified CLEAN immediately prior to Commit A |
| Rounds | 2 (Run 1 inline via `cb7fd59c` + Run 2 independent `ze-read` verification of `6ba0070424`, `153b6c84b3`, and Commit A closure edits; 0 BLOCKER, 0 ISSUE) |
| Reviewer lenses used | logic+wiring, security+edge-cases, design-documents+docs+style |

### Run 2
- **Reviewer:** `b7a05282-e814-49ed-ad09-7c30f6190cf6` (`Spec Outbound Close Reviewer Run 2`, independent `ze-read`)
- **Verdict:** `CLEAN` — BLOCKER: 0, ISSUE: 0, NOTE: 2
- **Verified:** `6ba0070424` (byte-for-byte 4828B verbatim move under `//go:build ze_bgp`, style pass clean); `153b6c84b3` (155 JSON files strictly under `standards/rfc/audit/`, 0 verdict/status regressions); all 8 whole-file closure diffs/fragment (`docs/guide/configuration.md` 5 `source:` symbols verified, `features/outbound-source-address.md` 32/32 tests on disk, news fragment 22 `pages:` on disk, with uncommitted `checked:` key removed to match `HEAD`'s `newsKeys`); the 4 carried `closure-*.patch` files apply cleanly against `HEAD` via `git apply --check --cached`; 0 remaining full-path `plan/release/fixes/spec-outbound-source-address-explicit.md` citers outside the spec itself and `docs/architecture/config/yang-config-design.md` row 44 (left untouched for Thomas's terminal `decision-change` repoint to `1cb2f6f1df`, matching `7891ccae1a`).
- **NOTEs:** (1) `cite-1` row self-references the full path inside this spec (removed by Commit B); (2) 16 bare-filename (no `plan/` prefix) `spec-outbound-source-address-explicit.md` references remain in 6 sibling specs.

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | ISSUE | Stale optional/block-level `source-address` prose, `name-server` leaf-list, `tacacs.source-address`, and `## Outbound Source Address` table | `docs/guide/configuration.md` | Rewrote all 7 sections and updated `source:` anchors in closure Commit A |
| doc-2 | ISSUE | `client edge-01` example lacked required `source-address auto;` | `website/use-cases/fleet-management/index.md` | Added `source-address auto;` (HEAD-based patch `closure-fleet-management.patch`) |
| doc-3 | ISSUE | 6 `.ci` test paths in `Real-path tests` did not match filenames on disk | `features/outbound-source-address.md` | Updated `Real-path tests` to exact filenames on disk |
| cite-1 | ISSUE | Exact-path citations of `plan/release/fixes/spec-outbound-source-address-explicit.md` in `core-design.md` and `yang-config-design.md` | `docs/architecture/core-design.md`, `docs/architecture/config/yang-config-design.md` | Replaced `core-design.md` with bare stem `spec-outbound-source-address-explicit`; `yang-config-design.md` row 44 (`## Design decisions`, `1cb2f6f1df`) dropped from Commit A and left untouched for Thomas's terminal `decision-change` repoint to `1cb2f6f1df` (matching `7891ccae1a`) |
| cite-2 | ISSUE | Exact-path citations in 6 sibling specs | `plan/post-release/features/spec-vrf-4-protocols-and-services.md`, `plan/release/fixes/spec-{env-cli-layering-and-system-log,ipsec-local-address-explicit,names-never-through-resolv-conf,no-built-in-servers,start-survives-a-refused-value}.md` | Replaced with bare stem `spec-outbound-source-address-explicit` in closure Commit A (`hunks` for 3 dirty specs) |
| style-1 | NOTE | All `panic("BUG: ...")` added across Phases 1–7 sit inside `init()` startup registration only; zero peer-reachable `panic()`, zero `TODO`/`FIXME`/`HACK`, zero unbounded `make()` allocations | Phases 1–7 diff scan | No fix needed |
| repo-1 | NOTE | `./le repo check` reported 19 unrelated pre-existing issues (none introduced by this spec); `./le test weakened check` reported 18 weakened RFC tests strictly in foreign dirty files (`role/`, `ike/engine/`, `l2tp/pppoeclient/`) | Repo-wide pre-checks | No fix needed |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| All 32 functional `.ci`/`.wb` tests + 2 interop scenario dirs | Yes | `ls -1` verified all 32 paths under `test/{parse,plugin,flow-export,managed,reload,web}/` and both `test/interop-radius*/scenarios/*/` directories exist |
| `website/changes/fragments/outbound-source-address-explicit.md` | Yes | Created in closure Commit A with exact front matter and 6 fixed headings |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-43 | All 43 ACs covered by landed commits `f7b3f69686`..`aa5232b149` and verified on disk | Single YANG declaration verified (`git grep -n 'leaf source-address' -- '*.yang'` returns only `ze-types.yang` groupings + unrelated `ze-firewall-cmd.yang` and foreign `ze-iface-conf.yang`); all 8 `Spec-work: outbound-source-address-explicit` commits confirmed via `git log` |
| AC-32, AC-35, AC-38, AC-40..AC-43 | Doc examples match code | `docs/guide/configuration.md`, `website/use-cases/fleet-management/index.md`, and `features/outbound-source-address.md` reconciled in closure Commit A |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze config validate` / `ze start` / unspecified / refused value | `test/parse/source-address-required.ci`, `test/plugin/source-address-start-one-server.ci`, `test/parse/source-address-unspecified.ci`, `test/plugin/source-address-start-refused-value.ci` | Exists on disk; wired via `ze-types.yang` + `config.RegisterSourceAddress` + `service_blocks.go` |
| RADIUS / TACACS+ / DNS / `show mtu` / web form / REST / gRPC | `radius-server-source-address.ci`, `tacacs-server-source-address.ci`, `system-name-server-source.ci`, `show-mtu-name-server-source.ci`, `service-form-tacacs-save.wb`, `rest-config-session-server-entry.ci`, `grpc-config-session-server-entry.ci` | All 7 exist on disk and match producing handlers |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `internal/component/cli/completer.go` reads union enum values via `yang.EnumValueNames`; `TestSourceAddressCompletesAuto` |
| A-2 | confirmed | `internal/component/config/yang/validator_mandatory.go:requireMandatoryChildren` checks `model.True`; `TestSourceAddressMandatoryInEveryServerEntry` (`b4c33de890`) |
| A-3 | confirmed | All readers of `system name-server` converted in `cdc90a3e56`: `container/network/verify.go`, `web/page_ip_dns.go`, `mtu/cmd/mtu.go`, `resolve/dns/resolver.go` |
| A-4 | confirmed | `internal/plugins/ntp/query.go:queryServerFrom` binds via `network.DialUDP`; `TestNTPQuerySource` (`f862675a61`) |
| A-5 | confirmed | `internal/component/config/service_blocks.go:matchClosedLeaf` wins over definition block; `TestStartKeepsURLGroupWithoutSource` (`b4c33de890`) |
| A-6 | confirmed | `refine.Mandatory` applied by `internal/component/config/yang/compiler/refine_property.go`; Phase 1 shipped with 8 refines (`f7b3f69686`) |
| A-7 | confirmed | All owners retain entries with `SourceErr` and never open sockets; `source-address-start-none-usable.ci` |
| A-8 | confirmed | `ze start` exits 1 on parse-refused `source-address any` with fresh store (`source-address-start-refused-value.ci`); rescue closed in `9c0f0b8a36` |
| A-9 | confirmed | `service_blocks.go:matchTreeFailure` resolves leaf-path failures to closed leaf; `TestSourceCheckReachesClosedLeaf` (`f7b3f69686`) |
| A-10 | confirmed | `TestTacPlusNGInteropSourceAddress` (`be76d27791`) verifies source-IP admission against tac_plus-ng |
| A-11 | confirmed | `TestSetRefusesListName` (`80cd67220b`) plus API/CLI/web suites preserve presence/inline/flex/freeform sets |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| All 17 Documentation Update Checklist categories | Commits `80cd67220b`..`aa5232b149` + closure Commit A (`docs/guide/configuration.md`, `features/outbound-source-address.md`, `website/use-cases/fleet-management/index.md`, `website/changes/fragments/outbound-source-address-explicit.md`) | Yes |
| Departed pages (3 `departs` rows) | `docs/architecture/fleet-config.md` (`be76d27791`), `docs/architecture/config/environment.md` (`f862675a61`) | Yes |
| Index / source anchors | `./le doc index check` (659 docs, 19006 paths, 1240 packages; only unrelated `docs/functional-tests.md`, `KernelSuite.argv`) | Yes |
| Exact-path citations cleared | `docs/architecture/core-design.md` and all 6 sibling specs cleared to bare stem `spec-outbound-source-address-explicit`; `docs/architecture/config/yang-config-design.md` row 44 (`## Design decisions`, `1cb2f6f1df`) left for Thomas's terminal `decision-change` repoint to `1cb2f6f1df` (matching `7891ccae1a`) | Yes |
