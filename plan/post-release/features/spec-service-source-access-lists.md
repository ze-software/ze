# Spec: service-source-access-lists

| Field | Value |
|-------|-------|
| Status | blocked |
| Scope | config |
| Priority | P3 |
| Subsystem | mgmt-security |
| Release reason | Adds a capability absent from the supported release: per-service source address allow and deny lists for every client-facing service. |
| RFC gaps | - |
| Depends | `spec-policy-address-group` (closed in 8baed458a8) |
| Phase | 8/8 |
| Handoff | - |
| Updated | 2026-12-14 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

<!-- RESEARCH done 2026-12-10. DESIGN and WRITE (up to, not including, the
     judge) done 2026-12-11, revised after the judge's two REFUSE verdicts
     (F-1 to F-4) and the split into spec (a) `spec-policy-address-group.md`.
     Rewritten 2026-12-12 against the rewritten foundation: the member sources
     `cidr`, `dns` and `url`; the typed policy groups and the one
     `policy.Registry`; no Go position provider; the shared address-member
     reference that judges a value against its sibling values; the tenth
     ruling (a defined empty group may stand beside other members); C-5
     settled by the verified loopback fact. Foundation landed in 10243cd708 /
     8baed458a8; Phases 1-8 landed in fa178b3f14 and a6a62d2431. -->

## Blocker

Resolved: `spec-policy-address-group` landed in `10243cd708` and closed in
`8baed458a8`. All Phases 1-8 of this spec have been implemented and verified
across commits `fa178b3f14` and `a6a62d2431`, and Review Gate Round 3 passed
CLEAN (`4cc12c35`). Ready for Commit B spec closure.

## Task

Thomas asked (transcribed): "can you make sure all our services have a allow
and deny cidr list (with an option to use defined list like for firewall).
please consider the architecture before doing anything to prevent code/feature
duplication".

Goal: every client-facing service Ze runs accepts an operator-configured list
of source prefixes to allow and a list to deny. Each list may name members
directly (CIDR prefixes) or reference a named list defined once, the way a
firewall term references a named set. The mechanism is shared: a service gets
it from the machinery every service already uses, never from code of its own.

### Scope agreed at the SCOPE gate (2026-12-10), corrected at DESIGN (2026-12-11)

| In scope | Why |
|----------|-----|
| The services declared with `ze:listener` in YANG whose socket Ze holds: SSH, web, REST, gRPC, gNMI, MCP, looking glass, Prometheus exporter, plugin hub, DNS resolver, AS112, GeoDNS, L2TP, BMP collector | Already discovered from the schema by the config listener registry, so a schema check derived from that registry refuses a future service that carries no lists |
| TFTP server, image server, RADIUS dynamic authorisation listener | Client-facing services outside the registry (they bind by `listen-interface`, or on a fixed wildcard); they carry the same lists. Joining the listener registry is not needed for the lists and is not part of this work (corrected at DESIGN: the SCOPE-time note said "they join it") |

| Out of scope | Why |
|--------------|-----|
| Routing protocols (BGP, OSPF, IS-IS, LDP, BFD, RSVP-TE) | They accept only configured neighbours; BGP's source filter is control-plane protection, and its extension to other protocols is `plan/post-release/features/spec-dataplane-seams-5-copp-non-tcp.md` |
| DHCP server | A DHCPv4 client has no address when it asks, so a source prefix list cannot describe it |
| NTP server | Ze has none: the `ntp` plugin is a client (research correction Thomas accepted) |

WireGuard is in scope by another route: the kernel (or VPP) owns its UDP socket
and Ze holds none, so it carries the same lists and the firewall enforces them
(second ruling of 2026-12-11 below).

### Ruling at the DESIGN gate (2026-12-11)

Asked where the lists are enforced, Thomas answered (voice-transcribed, relayed
by the main session): "it is not a firewall, it is when there is a UDP/TCP
connection to look at the source IP of the packet and use it against the list."
The record is `plan/records/ruling-service-source-lists-checked-on-the-socket.md`
and the decision row is in `docs/architecture/config/yang-config-design.md`.
The main session's reading: enforcement is in the service's own socket path
(each accepted TCP connection, each received UDP datagram); no kernel table, no
firewall producer and no control-plane-protection extension for a service
whose socket Ze holds; one shared check every service calls, identical in a
forked plugin; a named list is still defined once and referenced.

Told that WireGuard has no Ze socket, he ruled the same day (voice-transcribed,
relayed by the main session): "wireguard should allow this rule and merge it
with the firewall if the firewall is compiled, if the firewall is not present,
then it should not be provided. it will be a simpler way to configure the
firewall". The main session's reading: WireGuard offers the same lists (the
same shared definition, the same named-list references); the firewall enforces
them, through its existing producer and table mechanism and its own sets and
terms; the WireGuard leaves are provided by the firewall side, so they exist
only where the firewall does. Both rulings are rows of the same page.

### Split at the revision (2026-12-11)

Two further owner rulings of 2026-12-11
(`plan/records/ruling-policy-address-group-everywhere.md`) made the named list
Ze's one named address list, referenced from every address match, and let a BGP
prefix-list entry name a group. The work was split three ways:

| Part | Spec | What it owns |
|------|------|--------------|
| (a) | `spec-policy-address-group` (closed in 8baed458a8) (the foundation) | `policy { address-group <name> }` with its member sources (`cidr [ ... ]`, `dns [ ... ]`, `url <url>`), the shared definition lookup in `internal/core/policygroup` (forwarding adds the other four group kinds), the one member rule, the `@name` syntax, the shared address-member type that carries the group reference, the reference check that judges a value against its sibling values, the member-source registry for stored data, the leaf context that remote-group uses to check reader support, deletion-in-use refusal, delivery |
| (b) | this spec | the per-service `allow-from` and `deny-from` lists, the one source check, each service's enforcement, WireGuard's lists through the firewall. It is (a)'s first consumer: its two leaf-lists take (a)'s shared type, and it parses no member, resolves no group and judges no empty or `none` value with code of its own |
| (c) | consumer specs | every other address-matching leaf (firewall terms, BGP prefix-list entries, the rest of the census), per the rulings |

What this spec's ACs say about `@name`, `none` and empty groups (AC-5 to AC-9,
AC-37, AC-38) is observed through a service's lists; the mechanism behind it is
(a)'s. This spec states only what a service does with the value (a)'s
resolution hands it.

### Nobody, empty and absent, as a service list sees them

The rulings of 2026-12-11 and 2026-12-12
(`plan/records/ruling-policy-address-group-everywhere.md`, the third, fourth,
sixth, seventh and tenth rulings) fix what each shape of a list means. The
foundation's reference check enforces every refusal below at commit, at reload,
in `ze config validate` and in the start walk; the service only consumes the
result.

| What the operator writes | Commit | What the service does |
|--------------------------|--------|-----------------------|
| No `allow-from` and no `deny-from` | accepted | every source admitted, as today |
| `allow-from [ none ]` | accepted | nobody admitted but the service's always-admitted set |
| `deny-from [ none ]` | accepted (sixth ruling: explicit, for example a placeholder) | nobody denied |
| `allow-from [ @quarantine ]` or `deny-from [ @quarantine ]`, `quarantine` holding `cidr [ none ]` | accepted, on the deny list too (seventh ruling) | as the literal `[ none ]` |
| `deny-from [ @standby 10.0.0.0/8 ]`, `standby` defined and holding nothing | accepted (tenth ruling) | 10.0.0.0/8 denied; adding `cidr [ 192.0.2.7 ]` to `standby` later denies that host too, with no edit to the list |
| `allow-from [ @quarantine 192.0.2.0/24 ]`, `quarantine` holding `cidr [ none ]` | accepted | 192.0.2.0/24 admitted: a group saying nobody contributes no member, the real members match |
| `allow-from [ @standby ]` or `deny-from [ @standby @spare ]`, every named group defined and empty | refused, with the fix to write `none` or add members | - |
| `allow-from [ @nco ]`, no group `nco` | refused, always, alone or beside other members | - |
| `allow-from [ none 192.0.2.0/24 ]` | refused: `none` stands alone | - |

A written list resolving to nobody, including the complement of a whole
family, remains a written list. It never becomes the unrestricted default.
The resolver reports empty complements separately from placeholders.
An unknown reference fails before service policy construction.

### Amendment to another spec

`plan/post-release/features/spec-tftp-server-uploads.md` planned a private
`allow-from` for write requests (its D-6). It is amended to use the shared
lists of this spec on its `upload` container instead of a third private copy:
the same grouping, the same members and `@name` references, the same check,
with its own rule that an enabled upload needs an `allow-from` that resolves to
at least one address. That spec gains a dependency on this one.

## Required Reading

<!-- NEVER tick [ ] to [x] -- these checkboxes are template markers, not progress.
     Capture what you learned as -> Decision: / -> Constraint: annotations, which
     survive compaction; track reading progress in the session state file. -->

### Architecture Docs
- [ ] `ai/doors/system.md` - process boundary, registration over enumeration
  → Constraint: a plugin can run in another process; a plain Go call into another component's package silently does nothing from a forked plugin, so a list reaches a forked DNS, TFTP or image-server plugin only through config delivery, the SDK or an RPC
  → Constraint: a feature registers from its own `register.go` and is discovered; a central list naming the services is the defect `ai/rules/principles.md` names
- [ ] `docs/architecture/config/yang-config-design.md` - schema, `ConfigReads`, the offline verifier
  → Constraint: a plugin reads another root only through `ConfigReads`; a change under a read root reaches every running reader (`internal/component/plugin/registry/registry.go`, the comment on `ConfigSectionRootsMap`)
  → Constraint: `ze config validate` runs only `InProcessConfigVerifier` and YANG checks, never a live `OnConfigVerify`; a list refusal written only in `OnConfigVerify` passes offline and fails at start
- [ ] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` - firewall producers and backends (binds the WireGuard path)
  → Constraint: the table registry is local to the daemon. A forked producer needs an RPC to reach it.
  → Constraint: exact or refuse at verify: a backend that cannot match the config exactly refuses it, so a WireGuard list a backend cannot lower is refused at commit
  → Constraint: Ze owns an nft table by its `ze_` name prefix, and a producer reserves its table name from its own `init()` (`docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, Rules 2 and 2b)
- [ ] `internal/component/ssh/README.md`, `internal/component/api/README.md`, `internal/component/cli/README.md`, `internal/component/ike/README.md`, `internal/core/README.md`, `internal/appliance/README.md`, `docs/architecture/plugin/plugin-system.md`, `internal/component/bgp/plugins/bmp/README.md`, `docs/architecture/hub-architecture.md` - the owners of the in-scope services
  → Constraint: every API surface "carries its own authentication and TLS"; a source list is an additional gate, never a replacement for authentication
  → Constraint: always-on code never imports a gated surface; a check shared by the hub's gated surfaces (`ze_ssh`, `ze_web`, `ze_rest`, `ze_grpc`, `ze_gnmi`, `ze_mcp`, `ze_lg`, `ze_telemetry`) belongs in an always-on leaf (`internal/core/`) or behind a registry
  → Constraint: a core leaf imports neither components nor plugins and has no registry side effect; `internal/core/authlimit` is the existing shape of a per-source mechanism shared by two gated surfaces
  → Constraint: an `enabled` gate on config extraction once dropped a surface's security settings for an env-started listener (`cmd/ze/README.md`); the lists are read whether or not `enabled` is set
- [ ] `docs/architecture/traffic/cp-survival-2-copp-port179.md` - copp (read at RESEARCH for the kernel alternative)
  → Decision: "Any future control-plane protection (OSPF, LDP, SSH) extends this plugin with another protocol block under `control-plane-protection { ... }`" (Consequences). A source list is not control-plane protection (ruling of 2026-12-11), so this spec leaves copp unchanged
- [ ] `internal/component/firewall/yang/ze-firewall-conf.yang` - named sets
  → Constraint: `list set` lives inside `list table`; "A reference never crosses a table"; a `@name` member of `source-address` must be the only member and name a set of type ipv4 or ipv6 of the same table. The `@name` spelling is the one an operator already knows for "a named list here"
- [ ] `docs/guide/migrating-from-vyos.md` - firewall group rows
  → Decision: a VyOS `address-group` or `network-group` converts to a `set` declared "in every table that names the group", rated equivalent
- [ ] `internal/component/config/yang/reference_source.go` - `ze:reference`
  → Constraint: a leaf or leaf-list that names something defined elsewhere uses `ze:reference "<source>"`; the owner registers the source from `init()` with `yang.RegisterReferenceSource`, and one source decides both completion and the commit refusal; `ReferenceAnswer.Check` judges one value where membership in `Names` is not the whole rule
- [ ] `docs/architecture/config/yang-config-design.md`, section 11 "Network Endpoints" - how a service declares its listener
  → Constraint: an inbound bind is `uses zt:listener` plus the `ze:listener` extension, with `refine` for per-service defaults; the source lists are declared the same way, by one grouping of the policy module
- [ ] Design decision rows that bind this work (each derived page's section read whole at DESIGN; the verdicts are in `## Design documents`)
  → Constraint: `docs/architecture/config/yang-config-design.md`, row 2026-12-11: the lists are checked by the service on the connection or datagram it receives, never through a kernel table
  → Constraint: `docs/architecture/core-design.md`, row 2026-11-26 "Ze always starts": a service whose list cannot be served stays down with a doctor code; only that service stays down; a reload that cannot be served stays refused
  → Constraint: [SSH admission](../../../docs/architecture/hub-architecture.md#management-before-routing) applies from the first connection, independently of routing and VPP readiness.
  → Constraint: `docs/architecture/core-design.md`, row 2026-12-04: a list of addresses is a leaf-list the editor edits one member at a time, never comma text
  → Constraint: `docs/architecture/config/yang-config-design.md`, row 2026-10-12: a setting that belongs to feature X is defined by X's module and never by the client's
  → Constraint: `docs/architecture/api/architecture.md`, rows 2026-11-23 (bus `receive > from`): "Absent means everybody; present and empty means nobody"; a different subject, and the nearest recorded owner ruling on what an allow list means

### RFC Summaries (Scope: protocol)
- [ ] `internal/plugins/dnsresolver/server.go` - existing DNS refusal in `(*resolver).admit`
  → Constraint: preserve RCODE REFUSED as tested by `dns-resolver-acl-refused`.
- [ ] `standards/rfc/short/rfc5176.md` - RADIUS dynamic authorisation (the summary exists)
  → Constraint: Section 2.3 "The Dynamic Authorization Server MUST use the source IP address of the RADIUS UDP packet to decide which shared secret to use" and Section 6.1 "MUST silently discard ... from untrusted sources" (both quoted in `coa.go`); an operator list can only narrow the CoA sources, never widen them

**Key insights:** (minimal context to resume after compaction)
- No shared listen or accept helper exists: each in-scope service builds its own `net.ListenConfig` and its own accept or read loop (about fifteen call sites). The listener registry (`DiscoverListenerServices`, `CollectListeners`) is a config-time inventory; nothing reads it at accept time.
- The ruling of 2026-12-11 settles enforcement: in process, by the service, on its own socket. The kernel-table design (an extension of copp through the firewall producer registry) is set aside.
- One core leaf holds the check. A TCP service wraps its listener; a UDP or DNS service asks per datagram or query and keeps its own refusal (REFUSED, HTTP 403, silence, TFTP ERROR 2).
- WireGuard, whose socket the kernel holds, carries the same lists through an augment a firewall plugin owns; that plugin lowers them into one reserved firewall table (second ruling of 2026-12-11). It is the only kernel enforcement in this spec.
- A named list is `policy { address-group <name> }` (spec (a)), whose members are written `cidr [ ... ]` (or come from a `dns` or `url` member source), referenced as `@name` through (a)'s shared address-member type, delivered to a forked plugin by `ConfigReads` on `policy`, resolved through the shared definition lookup, and validated and completed by (a)'s reference check, which judges each value beside its sibling values: an unknown name always fails, a list whose only members are defined empty groups fails, a defined empty group beside real members contributes nothing, and an explicit `none` (written, or held by a group) is accepted alone, on a deny list too.
- Services read their lists from the committed configuration. Neither leaf carries the reader extension. The reference walk refuses a group fed by `dns` or `url` on either leaf, even with stored addresses, because the group can change between commits. The fix names the leaf and suggests a group with `cidr` entries. The remote-group spec tests this boundary in AC-19.
- The WireGuard firewall plugin holds the boot (`HoldsBoot`, nested root `interface/wireguard`), so a data-plane mismatch refuses the start with the commit verdict rather than pruning the lists while the interface comes up.
- At start, a list that cannot be built leaves only its service down: every list refusal this spec owns is produced by a walk `LoadConfigForStart` scopes (the reference walk at the list leaf, or a scoped tree validator), under a service block that holds the service's listener, so the block is dropped, the service is reported under `doctor-service-not-started`, and every hub surface keeps a listener an environment variable or flag asks for down when its block was dropped. WireGuard's lists are firewall configuration and register no block, so their failure refuses the start (row 2026-11-29). The per-service table is under Current Behavior, "Start-time outcome".
- Three copies of a per-service source list existed or were planned (resolver `allow-from`, AS112 `allow-from`, the TFTP-upload `allow-from`), plus the CoA exact-address filter. Each becomes a user of the one check; the `allow-from` spelling and position stay, so no configuration changes its text.

## Current Behavior (MANDATORY)

**Source files read:** (must read BEFORE you write this spec)
- [ ] `internal/component/config/listener.go` - `DiscoverListenerServices` walks the schema for `ze:listener` lists and names each service from its container path; `CollectListeners` reads the raw tree and keeps only entries with an explicit ip and port; `RegisterListenerProtocols`, `RegisterListenerFreebind`, `RegisterListenerV6Only` are per-service registrations from each owner's `register.go`. A flat `listen-port` list (WireGuard) has no `ip` child. Every use is config-time
- [ ] `internal/component/config/yang/coreyang/ze-types.yang` `grouping listener` - `ip` and `port` only, no transport, no source leaves; `internal/component/config/yang/coreyang/ze-extensions.yang` `extension listener` "Marks a list entry as a network listener endpoint for port conflict detection at config parse time"
- [ ] `internal/component/config/listener_defaults.go` `RegisterBuiltinListenerDefaults` - a central table of hub service default endpoints; its only non-test caller is the doctor
- [ ] `internal/plugins/dnsresolver/server.go` `(*resolver).admit` - a source denied by `pol.access` is answered RCODE REFUSED, counted as `refuseACL`; the per-client rate check runs only after it
- [ ] `internal/plugins/dnsresolver/state.go` `newPolicy`, `source_access.go` `buildResolverAccess` and `requireAddress` - phase 1 uses the shared policy. The enabled resolver needs at least one allowed address. During reload `sourceaccess.Compose` enforces both policies.
- [ ] `internal/plugins/as112/server.go` `allowed`, `isOnBox`, `answerQuery`; `internal/plugins/as112/config.go` - an absent list answers every source; loopback and the four anycast addresses are always admitted (the healthcheck carve-out, with its documented spoofing limitation); a refused source gets no reply, counted as `deniedTotal{source-not-allowed}`
- [ ] `internal/core/dnsserver/matcher.go` `BuildMatcher`, `Matcher`, `Lookup`, `Scope`; `internal/core/dnsserver/client.go` `RemoteAddr` - the longest-prefix label matcher shared by the three DNS plugins (GeoDNS uses the label and the RFC 7871 scope; the resolver and AS112 use it only as a yes or no); `RemoteAddr` unmaps an IPv4-mapped source
- [ ] `internal/core/dnsserver/secure.go` (DoH handler) - "The handler declined to answer (e.g. as112 allow-from denied the source). Cleartext DNS silently drops; DoH ... 403"
- [ ] `internal/core/dnsserver/manager.go` `(*Manager).bind` - the one UDP and TCP bind of the three DNS plugins; the handler is the plugin's answer function
- [ ] `internal/core/dnsserver/connlimit.go` `connLimitListener`; `internal/component/ssh/listener_start.go` `registeredListener` - the existing shape of a `net.Listener` wrapper that acts at `Accept` (a connection past the cap is closed there, counted, and never returned)
- [ ] `internal/plugins/copp/translate.go` `translatePolicy`, `internal/plugins/copp/register.go`, `internal/plugins/copp/register_table_builder.go` `buildCoppTablesFromTree`, `internal/plugins/copp/register_tables.go` - the kernel alternative's producer (read at RESEARCH; unchanged by this spec)
- [ ] `internal/component/firewall/registry.go` `RegisterTables`, `internal/component/firewall/validate.go` `validateMatch`, `internal/component/firewall/provided_sets.go` `ProvidedSetOwner` - firewall sets are table-local and the registry is process-local (read at RESEARCH; unchanged by this spec)
- [ ] `internal/component/firewall/address_list.go` `ParseAddressList` - a firewall address leaf-list: a bare host becomes its /32 or /128, host bits are refused with the fix, and the kernel-set limits (128 members, one family, no covered member) apply
- [ ] `internal/component/firewall/plugins/domain/yang/ze-firewall-domain-group.yang` - `augment "/fw:firewall" { list domain-group }`: a list defined once and referenced by name from terms
- [ ] `internal/component/bgp/plugins/filter_prefix/yang/ze-filter-prefix.yang` - `augment "/policy:policy" { list prefix-list }`, referenced through `ze:reference "policy-prefix-list"`; entries carry `ge` and `le` route-length bounds, and the module is gated by `ze_bgp`
- [ ] `internal/component/config/yang/reference_source.go` `RegisterReferenceSource`, `ReferenceAnswer`
- [ ] `internal/core/network/exposure.go` `Exposure`, `Plan` - the management-listener exposure rule judges the bind address against authentication and TLS; it never looks at a client source
- [ ] `internal/component/l2tp/plugins/authradius/coa.go` `newCoAListener`, `isAllowedSource` - binds UDP4 0.0.0.0 on `coa-port`; discards a source that is not one of `AllowedSources` (exact IP equality, the configured RADIUS servers; empty answers no)
- [ ] `internal/component/l2tp/listener.go` `(*UDPListener).Start` - binds with `SO_REUSEPORT`; once a tunnel reaches the kernel data plane, every datagram of that peer's 4-tuple is delivered to the tunnel's connected socket and no longer to this listener (the comment above the control reader)
- [ ] `internal/plugins/tftpserver/socket_linux.go` `listenTFTP` - UDP4 `:69` with `SO_BINDTODEVICE` per `listen-interface`; IPv4 only
- [ ] `internal/plugins/imageserver/register.go` `serveTarget` - TCP on the IPv4 address of each `listen-interface` at `listen-port`
- [ ] `internal/plugins/iface/netlink/wireguard_linux.go` `buildWireguardConfig`; `internal/plugins/iface/vpp/wireguard.go` - WireGuard `listen-port` is handed to the kernel (wgctrl) or VPP; Ze opens no socket. The port is optional. Linux sets it only when `ListenPortSet` is true, so a firewall rule cannot assume a default.
- [ ] `internal/plugins/ntp/ntp.go` - client only
- [ ] `internal/component/config/dataplane_verdict.go` `evaluateDataPlaneEntries`, `featureMatchVerdictEntry` - one verdict per mismatched data-plane feature; for the whole-root in-use kind (copp's) the entry removes the owner's whole `ConfigRoots`, for the predicate kind it carries the feature's `DisablePaths`
- [ ] `internal/component/config/dataplane_start_exclude.go` `excludeDataPlaneMismatches`, `bootHolders`, `leavesOutBootHolder` - at start a mismatched feature is left off, except that an entry touching (by removed root, removed path, disabled path or disabled leaf) a root of any linked registration that declares `HoldsBoot` refuses the start with the commit verdict; `bootHolders` walks every linked registration, selected or not
- [ ] `internal/component/plugin/registry/registry.go` `Registration.HoldsBoot`; `internal/component/firewall/register.go`, `internal/component/firewall/conntrack_helpers.go` - the firewall declares roots `firewall` and `system/conntrack`. Policy also sets `HoldsBoot` in `internal/component/policy/register.go`.
- [ ] `internal/component/config/loader.go` `LoadConfigForStart` - returns the boot holder's refusal as the start error. The secondary `firewall` selector emits the firewall's own entry only when a `firewall` or `system conntrack` block is present or `firewall backend` is written, so with `interface backend vpp`, neither block and the backend unwritten, a WireGuard list's feature entry is the only one, and without `HoldsBoot` on its plugin the lists would be disabled while the interface comes up
- [ ] `internal/component/ssh/ssh.go` `bindListeners`, `internal/component/web/server.go` `listenAddr`, `internal/component/api/rest/server.go` `(*RESTServer).listen`, `internal/component/api/grpc/server.go` `(*GRPCServer).listen`, `internal/component/gnmi/server.go`, `cmd/ze/hub/service_mcp.go`, `internal/component/lg/server.go`, `internal/component/telemetry/exporter/server.go`, `internal/component/plugin/ipc/tls.go` `(*PluginAcceptor).acceptLoop`, `internal/component/bgp/plugins/bmp/receiver.go` `bindReceiverListeners`, `acceptLoop` - each binds with its own `net.ListenConfig` and accepts in its own loop
- [ ] `internal/component/config/service_blocks.go` `RegisterServiceBlock`, `matchServiceBlock`, `excludeInvalidServiceBlocks`, `groupScopedFailures`, `ExcludedBlock` - a service registers, from its own `init()`, the config path of its block (a fixed subtree such as `environment/web`, or a list wildcard such as `bus/hub/server[*]`). At start, `excludeInvalidServiceBlocks` runs the scoped tree validators and the schema and reference walk; each failure is matched to the longest registered block and that concrete path is removed from the in-memory tree and recorded as an `ExcludedBlock`, pass after pass until the tree validates. A failure that matches no block (an empty `blockPath` of a tree validator, or a section failure `matchServiceBlock` cannot place) makes `groupScopedFailures` answer false, and the strict error is returned: ze does not start. A fixed registration removes exactly its own path, a wildcard the one entry
- [ ] `internal/component/config/tree_validators.go` `RegisterScopedTreeValidator`, `validateOriginalTreeAll` - a validator registered with a block path: strict callers refuse on its failure, start removes that block path
- [ ] `internal/component/config/validate_sections.go` `validateCustomSectionsSchema`, `referenceFailures` - the start walk includes the require-instance and `ze:reference` walk over the whole tree, each failure reported at the path of the referring leaf, so an unknown `@name` or a member a reference source's `Check` refuses is a section failure under the list's own path
- [ ] `internal/component/config/loader.go` `loadConfig` (start mode) - only the two walks above are scoped; the in-process verifiers are not on the start path
- [ ] `internal/component/config/plugin_verify.go` `VerifyPluginConfigMapTransition` - runs each `InProcessConfigVerifier`; its callers are `ze config validate`, the editor's commit validator, `validate_semantic.go` and the hub's API config path, never `LoadConfigForStart`
- [ ] `internal/component/plugin/server/startup_optional.go` `optionalOnlyStartups`, `requiredRoots`, `dropOptionalStartup` - at boot only a plugin that an optional dependency edge alone loads is left out when it fails; a plugin whose root the config holds is a required root, so its Stage 2 refusal fails the tier and the start. No path there leaves a configured service plugin down
- [ ] `cmd/ze/hub/service_not_started.go` `serviceNotStarted`, `notStarted`, `blockUnservable`, `reportServiceNotStarted`, `checkServicesNotStarted` - the start's record of what it left down: one error line on the log, the same text on the terminal, and one finding of the runtime doctor check. `reportServiceNotStarted` logs `doctor-dataplane-mismatch` for a data-plane record and `doctor-service-not-started` for every other record, whatever `code` the record carries; only `dataPlaneExcluded` sets a code today, so log and finding agree
- [ ] `cmd/ze/hub/main.go` (start path: the `ExcludedBlocks` loop that reports each block through `notStarted` and `blockUnservable`; the web and MCP address resolution from `--web`, `ze.web.listen`, `ze.web.enabled`, `ze.mcp.listen`, `ze.mcp.enabled`; the looking-glass and gNMI starts, which alone test `excludedBlocks`; the SSH start that falls back to the `ze.ssh.ephemeral` loopback listener when the tree holds no SSH config) - with its block dropped, web, MCP and SSH (ephemeral) can still be started by the environment, with no list
- [ ] `cmd/ze/hub/api_infra.go` `planAPIListeners` - `ze.api-server.rest.enabled` and `ze.api-server.grpc.enabled` start a transport on `0.0.0.0` when no block names one
- [ ] `cmd/ze/hub/infra_setup.go` `infraSetup` - the second place the ephemeral SSH listener is chosen when `HasConfig` is false
- [ ] `internal/component/config/loader_extract.go` `ExtractHubConfig` - a tree with no `bus hub` server answers an empty hub configuration
- [ ] `internal/plugins/dnsresolver/config.go`, `internal/plugins/tftpserver/config.go`, `internal/plugins/imageserver/config.go` - each answers its zero, disabled configuration when its block is absent from the delivered `service` section
- [ ] `internal/component/telemetry/exporter/exporter.go` `Start` - starts nothing unless the extracted configuration is enabled
- [ ] `internal/component/bgp/plugins/bmp/bmp.go` - the BMP collector (receiver) owns `environment/bmp`; `bgp/bmp` is the sender

**Service inventory (observed unless marked):**

| Service | Transport | Bind and accept producer | Process | Where the check runs | Answer to a refused source |
|---------|-----------|--------------------------|---------|----------------------|----------------------------|
| SSH | TCP | `internal/component/ssh/ssh.go` `bindListeners` | hub (`ze_ssh`) | Accept | connection closed |
| Web | TCP | `internal/component/web/server.go` `listenAddr` | hub (`ze_web`) | Accept, before TLS | connection closed |
| REST | TCP | `internal/component/api/rest/server.go` `(*RESTServer).listen` | hub (`ze_rest`) | Accept | connection closed |
| gRPC | TCP | `internal/component/api/grpc/server.go` `(*GRPCServer).listen` | hub (`ze_grpc`) | Accept | connection closed |
| gNMI | TCP | `internal/component/gnmi/server.go` | hub (`ze_gnmi`) | Accept | connection closed |
| MCP | TCP | `cmd/ze/hub/service_mcp.go` | hub (`ze_mcp`) | Accept | connection closed |
| Looking glass | TCP | `internal/component/lg/server.go` | hub (`ze_lg`) | Accept, before TLS | connection closed |
| Prometheus exporter | TCP | `internal/component/telemetry/exporter/server.go` | hub (`ze_telemetry`) | Accept | connection closed |
| Plugin hub | TCP + TLS | `internal/component/plugin/ipc/tls.go` `acceptLoop` | hub | Accept; Ze's own forked plugins always admitted (A-4) | connection closed |
| DNS resolver | UDP + TCP | `internal/core/dnsserver/manager.go` `(*Manager).bind` | plugin `dnsresolver`, may run forked | per query, `admit` | RCODE REFUSED (unchanged) |
| AS112 | UDP + TCP, DoT, DoH | same harness, `internal/core/dnsserver/secure.go` | plugin `as112`, may run forked | per query, `answerQuery` | no reply; HTTP 403 on DoH (unchanged) |
| GeoDNS | UDP + TCP | same harness | plugin `geodns`, may run forked | per query, its answer function | RCODE REFUSED |
| L2TP | UDP 1701 | `internal/component/l2tp/listener.go` `(*UDPListener).Start` | daemon subsystem (`ze_l2tp`) | per datagram on the listening socket | no reply |
| BMP collector | TCP | `internal/component/bgp/plugins/bmp/receiver.go` `acceptLoop` | BGP plugin (`ze_bgp`, `ze_bmp`) | Accept | connection closed |
| TFTP server | UDP4 69 | `internal/plugins/tftpserver/socket_linux.go` `listenTFTP` | plugin (`ze_pxe`), may run forked | per request | TFTP ERROR 2 (access violation) |
| Image server | TCP (IPv4) | `internal/plugins/imageserver/register.go` `serveTarget` | plugin (`ze_pxe`), may run forked | Accept | connection closed |
| RADIUS dynamic authorisation | UDP4 `coa-port` | `internal/component/l2tp/plugins/authradius/coa.go` `newCoAListener` | L2TP plugin | per datagram | silent discard (unchanged, RFC 5176 Section 6.1) |
| WireGuard | UDP `listen-port` | kernel netdev or VPP, no Ze socket (`list wireguard` carries `ze:listener` and `ze:backend "kernel vpp"`) | kernel or VPP | in the firewall, by a table the firewall plugin for WireGuard produces | datagram dropped and counted |

**Start-time outcome (designed here; the registrations marked "today" were read):**

A list that cannot be built at start has these causes: a member the shared
address-member reference refuses (host bits or malformed text), an `@name` that names no group, a
list whose only members are defined empty groups, `none` beside another member,
a group fed by a live source on a leaf without the reader extension (all failures of the reference
walk at the list leaf, judged by the foundation), and a service's own rule over
its lists (the resolver's "needs one allowed address"). Each is produced by a
walk `LoadConfigForStart` scopes, so the start drops one block and ze runs. The shared type accepts any token at parse time. The walk rejects malformed members, including a quoted token containing spaces (A-26). The block is the one that holds the
service's listener: a block holding only the lists would leave the listener
serving with no list.

| Service | Block dropped at start (registered by) | Where its lists sit | What runs without it |
|---------|----------------------------------------|---------------------|----------------------|
| SSH | `environment/ssh` (hub, today) | `environment ssh` | The box has no SSH server, configured or the `ze.ssh.ephemeral` loopback one; the other services, the web UI included, serve |
| Web | `environment/web` (web, today) | `environment web` | No web server, even when `--web`, `ze.web.listen` or `ze.web.enabled` asks for one |
| REST | `environment/api-server/rest` (hub, today) | `environment api-server rest` | No REST listener, even when `ze.api-server.rest.*` asks; gRPC serves |
| gRPC | `environment/api-server/grpc` (gRPC, today) | `environment api-server grpc` | No gRPC listener, even when `ze.api-server.grpc.*` asks; REST serves |
| gNMI | `environment/gnmi` (gNMI, today) | `environment gnmi` | No gNMI server; the start already tests the dropped block |
| MCP | `environment/mcp` (MCP, today) | `environment mcp` | No MCP listener, even when `ze.mcp.*` asks |
| Looking glass | `environment/looking-glass` (looking glass, today) | `environment looking-glass` | No looking glass; the start already tests the dropped block |
| Prometheus exporter | `telemetry/prometheus` (exporter, new) | `telemetry prometheus` | No exporter; nothing else starts it |
| Plugin hub | `bus/hub`, as the block made of its `server` list and its two lists (plugin hub, new; the `bus/hub/server[*]` entry block the managed component registers today stays for a failure inside one entry) | `bus hub` | No configured hub listener, so neither the plugin CLI nor a remote managed client connects; the `client` list (this daemon's own config source) is kept, and Ze's own forked plugins connect over the auto-generated hub (random secret, loopback) that `ensureAcceptor` builds when forked plugins exist and no server entry does (A-24) |
| DNS resolver | `service/dns-resolver` (resolver, new) | `service dns-resolver` | The resolver plugin is delivered a `service` section without its block and answers its zero, disabled configuration; AS112, GeoDNS, TFTP and the image server under the same root serve |
| AS112 | `service/as112` (AS112, today) | `service as112` | No AS112 answers; the other `service` blocks serve |
| GeoDNS | `service/geodns` (GeoDNS, today) | `service geodns` | No GeoDNS answers |
| L2TP | `environment/l2tp` (L2TP, today), the container of its `server` listener list | `environment l2tp` | No L2TP listener: with no `server` entry L2TP is not in use (`l2tpDataPlaneInUse`) and its default port applies per entry only; the `l2tp` block (subscriber authentication and pools, shared with PPPoE), RADIUS and PPPoE serve |
| BMP collector | `environment/bmp` (BMP, new) | `environment bmp` | No collector; the BMP sender under `bgp bmp` runs |
| TFTP server | `service/tftp-server` (TFTP, new) | `service tftp-server` | No TFTP; the image server serves |
| Image server | `service/image-server` (image server, new) | `service image-server` | No image server; TFTP serves |
| RADIUS dynamic authorisation | `l2tp/auth/radius`, as the block made of `coa-port`, `coa-require-message-authenticator` and the two lists (RADIUS plugin, new) | `l2tp auth radius` | No CoA listener; L2TP, and RADIUS authentication and accounting, serve |
| WireGuard | none: the lists are firewall configuration, and row 2026-11-29 forbids "A service block, or a start-time exclusion, that drops the firewall's configuration" | `interface wireguard <name>` | The start is refused with the strict error, as a firewall configuration that fails is today |

The plugin hub and the CoA listener share their container with settings of
another service (the hub's `client` list; RADIUS authentication), so neither a
fixed block (it would drop the other service) nor a block on the list leaves
alone (it would leave the listener open) is right. They take one extension of
the service-block registration: a block declared as named children of one
container, where a failure under any of the children removes all of them and
nothing else.

**Research findings that corrected the Task (settled with Thomas):**

| Claim | What the source shows | Source |
|-------|-----------------------|--------|
| "NTP server" is a client-facing service | Ze has no NTP server; the `ntp` plugin is a client | `internal/plugins/ntp/ntp.go`, `feature-gates.txt` |
| `allow-from` is "enforced in process (DNS answers REFUSED)" | True of the DNS resolver only. AS112 sends no reply, treats an absent list as "answer everyone", and always admits loopback and its own anycast addresses | `internal/plugins/dnsresolver/server.go` `(*resolver).admit`; `internal/plugins/as112/server.go` `allowed`, `answerQuery` |
| "an empty list refuses every client on the resolver" | The resolver never runs with an empty list: verify refuses an enabled resolver with no `allow-from` prefix | `internal/plugins/dnsresolver/config.go` |
| The RADIUS dynamic-authorisation listener is a service to give a list | It already filters by source (RFC 5176 Section 6.1), and an empty source list answers no | `internal/component/l2tp/plugins/authradius/coa.go` `(*coaListener).isAllowedSource` |

**Behavior to preserve:** (unless the user explicitly said to change it)
- DNS resolver: a source outside `allow-from` gets RCODE REFUSED (`test/plugin/dns-resolver-acl-refused.ci` asserts it, and stays as written), and an enabled resolver with no allowed address is refused at verify
- AS112: with no list it is the public sink; loopback and the anycast addresses are always admitted so `request as112 healthcheck` works; a refused query gets no reply
- DoH answers a refused query with HTTP 403
- RADIUS CoA discards every source that is not a configured server (RFC 5176 Sections 2.3 and 6.1)
- The `allow-from` spelling and its position in `service dns-resolver` and in AS112's container: every existing configuration keeps its text
- copp, the operator's firewall tables and their sets: unchanged. The firewall gains one producer and one reserved table, present only while a WireGuard interface carries a list
- The exposure rule: a non-loopback management listener still needs authentication and, where required, TLS, whatever source list it carries
- A service with no list admits every source, as today

**Behavior to change:** (only what the user asked for)
- Every in-scope service gains `allow-from` and `deny-from`, whose members are prefixes, host addresses, the lone `none`, or `@name` references to a `policy address-group` (the group, the member rule, `none` and the `@name` reference are spec (a)'s)
- A list member with host bits set (10.0.0.1/24) is refused with its fix, by (a)'s member rule, as a firewall address is; the resolver and AS112 silently cleared them before
- An empty written list (`allow-from [ ]`, where the syntax can express it) and a list naming only defined empty groups are refused at commit with the fix to write `none` (fourth and tenth rulings); before this work an empty resolver `allow-from` was refused only by the resolver's own "needs one allowed address" rule

## Existing Mechanisms (MANDATORY)

A design starts from the mechanisms Ze already has. The sources are
`ai/doors/system.md`, the subsystem READMEs, the architecture pages (`docs/architecture/`) and
`plan/learned/DESIGN-HISTORY.md` (searched for copp, listener, allow-from,
access list and exposure: no abandoned approach on this topic was found).

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Listener grouping and registry | `ze-types.yang` `grouping listener`; `internal/component/config/listener.go` `DiscoverListenerServices` | One grouping declares every service's bind endpoint; the registry inventories the `ze:listener` lists | Extends. The lists are declared by `policy:source-access` in `ze-policy-conf.yang`. Policy already imports `ze-types`, so putting a grouping that uses `policy:address-member` in `ze-types` would create a cycle. The grouping is used by each service container beside `uses zt:listener`. The registry drives the schema check that refuses a `ze:listener` service with endpoint leaves and no lists |
| DNS resolver source lists | `internal/plugins/dnsresolver/source_access.go` `buildResolverAccess`, `state.go` `newPolicy`, `server.go` `(*resolver).admit` | Phase 1 applies both source lists before the rate check and returns REFUSED on denial. | Reuse the shared check for later services. Keep the requirement for an allowed address specific to DNS. |
| AS112 `allow-from` | `internal/plugins/as112/config.go`, `server.go` `allowed`, `isOnBox` | Allow list, silent drop, absent means everyone, on-box always admitted | Replaces. Same replacement; `isOnBox` becomes the always-admitted set AS112 hands the shared check |
| DNS harness prefix matcher | `internal/core/dnsserver/matcher.go` `BuildMatcher`, `Lookup`, `Scope` | Longest-prefix label matcher; GeoDNS reads the label and the RFC 7871 scope | Does not apply to access. It answers "which label", and GeoDNS keeps it for that. Its two uses as a yes-or-no access list (resolver, AS112) are replaced by the shared check, so no service keeps a matcher of its own for access |
| RADIUS CoA source filter | `internal/component/l2tp/plugins/authradius/coa.go` `isAllowedSource` | Exact-IP filter against the configured RADIUS servers, required by RFC 5176 | Replaces the loop, keeps the rule. The configured servers become a policy of the shared check, composed with the operator's lists by intersection, so an operator list only narrows |
| Planned TFTP-upload `allow-from` | `plan/post-release/features/spec-tftp-server-uploads.md` (D-6) | A third private copy, planned | Replaced before it is built: that spec's D-6 is amended to use the shared grouping and check on its `upload` container |
| `ze:reference` registry | `internal/component/config/yang/reference_source.go` `RegisterReferenceSource`, `ReferenceAnswer.Check` | A leaf names an object defined elsewhere; one source drives completion and the commit refusal; the source is handed the whole data tree and the referring leaf's path, so it can read the leaf's sibling values | Uses spec (a)'s address-member reference and adds nothing here: the two leaf-lists take (a)'s shared type, which carries the reference, so completion of `@name`, the refusal of an unknown name, and the judgement of `none` and empty groups against the sibling values (the "Nobody, empty and absent" table) come with the type. No Go provider is registered for this spec's leaves, so an out-of-tree consumer of the type gets the same answers |
| `policy` root, its named lists and `policy.Registry` | `internal/component/policy/yang/ze-policy-conf.yang`; `ze-filter-prefix.yang` `prefix-list`; `policy.Registry` (`BuildRegistry`, `LookupData`, `NamesOf`); `ConfigReads: policy` in twelve registrations | The always-on root of named match data, already delivered to plugins that read it; the one namespace of its named entries | Uses (a)'s `address-group` list and its resolution through `internal/core/policygroup`, and adds nothing to `policy`; each service plugin declares `ConfigReads` on `policy` so a forked one uses the shared lookup over the delivered section without importing the policy component. `prefix-list` does not apply: its entries carry route-length bounds (`ge`, `le`, exact match by default) and it exists only in a `ze_bgp` build |
| Firewall named sets | `ze-firewall-conf.yang` `list set` inside `list table`; `validate.go` `validateMatch` | Per table and per family element sets; a reference never crosses a table | Does not apply. The eighth ruling moves every named definition under `policy` and removes `list set` (`spec-address-group-consumers-1-forwarding.md`); a service list is not a firewall either way. The WireGuard table names no operator set: it builds its own sets from the resolved groups |
| Firewall global domain group | `ze-firewall-domain-group.yang` (`firewall { domain-group }`) | A list defined once under `firewall`, materialised as sets in each table that names it | Does not apply here. The fifth ruling replaces it by the `dns` member source of an address group (`spec-firewall-remote-group.md`); the reference walk refuses it on service lists that read only committed addresses |
| Firewall address-list parser | `internal/component/firewall/address_list.go` `ParseAddressList` | Parses a term's address leaf-list under the kernel-set limits | Does not apply here. Spec (a) declares the member rule (a bare host is its /32 or /128, host bits refused with the fix) once; this spec's lists take it through the shared type, and the parser keeps only its kernel-set limits (128 members, one family, no covered member) |
| Data-plane verdict | `internal/component/config/dataplane_verdict.go` `evaluateDataPlaneEntries`, `featureMatchVerdictEntry`; `registry.DataPlaneFeature` (`FollowsSelector`, `InUseKind`) | One verdict refuses at commit, reload and validate a feature whose plane differs from its selector's; at start it yields the exclusion entries | Extends by one declared feature: the WireGuard firewall plugin's, following the `firewall` selector with the predicate in-use kind (in use when a WireGuard entry carries a list) and `DisablePaths` on its two leaves. copp's whole-root kind (`DataPlaneInUseConfigRoot`) would prune the whole `interface` root, so it is not used |
| Start-time data-plane exclusion | `internal/component/config/dataplane_start_exclude.go` `excludeDataPlaneMismatches`, `bootHolders`, `leavesOutBootHolder` | At start, leaves a mismatched feature off; refuses the start with the commit verdict when an exclusion touches a root of a linked boot holder | Applies unchanged: the WireGuard plugin is a boot holder whose root `interface/wireguard` the exclusion's `DisablePaths` touch, so a mismatch refuses the start (AC-31) |
| Boot-holder declaration | `registry.Registration.HoldsBoot` (`internal/component/plugin/registry/registry.go`); declared by the firewall and policy | Marks a registration whose configuration must never be pruned at start | Adds the WireGuard firewall plugin, whose nested root `interface/wireguard` follows the `system/conntrack` precedent |
| Firewall producer registry and config-time builder | `internal/component/firewall/registry.go` `RegisterTables`, `ApplyAll`; `producer_verify.go` `RegisterConfigTableBuilder`; `reservation.go` `MustReserveTableNames`; `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | How a feature that is not the firewall installs, verifies and reserves tables, under the candidate's firewall backend and its verifier; process-local | Extends, for WireGuard only (second ruling). A new firewall plugin is one more producer: it reserves one table, registers a config-time builder so the table is verified at commit, reload, start and `ze config validate`, and applies through `RegisterTables` and `ApplyAll`. It builds its sets and terms from the firewall's own model; no other packet-filter path is added |
| Firewall sub-plugins | `internal/component/firewall/plugins/domain`, `plugins/irr` | Features of the firewall that ship their own YANG augment and register with the firewall as a dependency | Extends: the WireGuard plugin is a third one, and its augment is what gives a WireGuard interface the lists, so removing the firewall removes them |
| CoPP `trusted-source` | `internal/plugins/copp/translate.go` `translatePolicy` | A kernel input-chain ACL for TCP to protected ports, opt-in under `control-plane-protection` | Does not apply. The first ruling excludes it for services with a Ze socket, and the second names the firewall, not copp, for WireGuard. Its table shape (chain policy accept, a drop term naming only the protected port) is the one the WireGuard table follows |
| Shared per-source limiter | `internal/core/authlimit` (`Limiter`), used by gNMI and the looking glass | Per-source failed-auth throttling shared by two gated surfaces | Placement precedent. The shared check is a core leaf of the same kind, `internal/core/sourceaccess` |
| `net.Listener` wrappers | `internal/core/dnsserver/connlimit.go` `connLimitListener`; `internal/component/ssh/listener_start.go` `registeredListener` | Act at `Accept` without the server knowing | Extends the shape: the shared check ships one such wrapper, which closes and counts a refused connection and never returns it |
| Management-listener exposure rule | `internal/core/network/exposure.go` `Exposure.Plan` | Judges a bind address against authentication and TLS | Does not apply to client sources, and is not relaxed by a list (AC-21) |
| Editing-session identity | `internal/component/cli/model.go` audit fields, `web/handler_config_commit.go` `handleCommitPost`, `api/config_session.go` `ConfigSessionManager.Commit`, `gnmi/set.go`, `internal/component/config/confirm` | Web calls `runCommit` and gNMI calls `sessions.Commit` before recording the remote address in audit. | Carry trusted transport identity into the shared pre-commit guard before any persistence. Audit alone is too late. |
| Config service blocks | `internal/component/config/service_blocks.go` `RegisterServiceBlock`, `matchServiceBlock`, `excludeInvalidServiceBlocks`, `groupScopedFailures`, `ExcludedBlock`; `loader.go` `LoadConfigForStart` | At start, removes from the in-memory tree the registered block a validation failure falls under and records it; a failure under no block refuses the start. Blocks exist today for SSH, web, REST, gRPC, gNMI, MCP, the looking glass, AS112, GeoDNS, L2TP, PPPoE, IPsec, the hub's `server` and `client` entries, RPKI cache servers, archives and the update check | Extends. Five owners register the block they lack (`service/dns-resolver`, `service/tftp-server`, `service/image-server`, `environment/bmp`, `telemetry/prometheus`), each from its own `register.go`. One registration form is added: a block declared as named children of one container, which the plugin hub (`bus/hub`: `server`, `allow-from`, `deny-from`) and the CoA listener (`l2tp/auth/radius`: `coa-port`, `coa-require-message-authenticator`, `allow-from`, `deny-from`) use, because their container also holds another service's settings. No list of services is kept anywhere: each owner declares its own block |
| Scoped tree validators | `internal/component/config/tree_validators.go` `RegisterScopedTreeValidator` | A validator owned by a block refuses invalid commits and excludes the invalid block at startup. | Phase 1 registers `validateResolverAccess` for `service/dns-resolver` in `internal/plugins/dnsresolver/register.go`. Reuse this pattern for other services. |
| Service-not-started record and its doctor check | `cmd/ze/hub/service_not_started.go` `serviceNotStarted`, `notStarted`, `blockUnservable`, `reportServiceNotStarted`, `checkServicesNotStarted`; the `ExcludedBlocks` loop of `cmd/ze/hub/main.go` | Reports every dropped block: an error line under `doctor-service-not-started`, the same text on the terminal, and a `ze doctor` finding under the same code whose fix names the block and `ze config validate` | Applies unchanged. A list that cannot be built is reported through it, with the reference source's or the validator's refusal as the cause; no code of its own is added (the `doctor-source-access-not-served` code of the earlier revision is dropped), so the record carries no `code` and its log line and finding stay under one code |
| Hub start gate on a dropped block | `cmd/ze/hub/main.go`: the looking-glass and gNMI starts test `excludedBlocks` | A dropped block keeps the looking glass and gNMI down even when an environment variable asks for a listener | Extends to every hub surface: SSH (the configured server and the `ze.ssh.ephemeral` listener), web, REST, gRPC and MCP keep a listener a flag or an environment variable asks for down when their block was dropped. Without it a dropped block, which is how a list failure is left out, would start the surface from the environment with no list |
| Optional plugin startup | `internal/component/plugin/server/startup_optional.go` `optionalOnlyStartups`, `requiredRoots` | Leaves out at boot only a plugin an optional dependency edge alone loads | Does not apply: a service plugin the config names is a required root, so nothing there leaves it down. The design keeps every list refusal before the plugins start, in the two scoped walks |

## Design documents

The pages are DERIVED:
`./le spec design documents spec plan/post-release/features/spec-service-source-access-lists.md`
(run 2026-12-11; every decision row it lists has a row below, the two rulings of that day included).

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "it is not a firewall, it is when there is a UDP/TCP connection to look at the source IP of the packet and use it against the list" | agrees | Every service whose socket Ze holds checks the source of the connection or datagram it receives, through one shared check; none of them is enforced by a kernel table, a firewall producer or copp, and none keeps a parser or matcher of its own |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`, `mark-group` with `mark` and `mac-group` with `mac` under `policy`" | agrees | The shared address type and forwarding group types retain the selected names. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups" | agrees | Forwarding checks each group against the table before merging alternatives. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "The longest matching prefix wins across service `allow-from` and `deny-from`" | agrees | Service lookup preserves the original prefix lengths until it selects the winner. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "Equal-length matches on both service lists deny access" | agrees | The same service decision resolves equal matches for sockets and WireGuard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback" | agrees | The management commit guard checks its own source before publication. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | The policy owner holds boot for its full root. Definition errors retain their narrower scope. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "Investigate chained set lookups and XFRM marks before setting any expansion limit on local IPsec bypass or discard policies" | agrees | The protocol consumer must compare enforcement paths before proposing a local bound. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | The source registry enforces exclusivity. Consumers union list members and intersect distinct conditions. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "An address group `url` accepts HTTP and HTTPS without a scheme warning" | agrees | The URL worker accepts both schemes silently and verifies HTTPS. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "Use the group-level `invert yes` modifier for the complement of membership" | agrees | The policy definition owns a single modifier applied after the source union. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | shared policy contract | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | The shared check rejects inverted placeholders and nobody. Live sources guard empty results before complementing. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "wireguard should allow this rule and merge it with the firewall if the firewall is compiled, if the firewall is not present, then it should not be provided" | agrees | A firewall plugin's module augments each WireGuard interface with the same grouping, so the leaves leave the schema with the firewall; the plugin lowers the lists into one reserved firewall table through the producer registry, with the firewall's sets and terms, verified by the candidate's firewall backend. A list no backend can enforce is refused at commit |
| `standards/rfc/short/rfc5176.md` | Compliance Checklist | RADIUS CoA | "[RFC5176-2.3-4] [MUST] The Dynamic Authorization Server MUST use the source IP address" | agrees | Preserve secret selection by source IP after admission. |
| `standards/rfc/short/rfc5176.md` | Compliance Checklist | RADIUS CoA | "[RFC5176-6.1-1] [MUST] A Dynamic Authorization Server MUST silently discard" | agrees | Discard untrusted requests silently even when an operator list names the source (AC-18). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The client module MUST NOT define X's settings itself" | agrees | The consumer of `allow-from` is the service itself, so the leaf exists exactly where its consumer does: each service's own module uses `policy:source-access`, so the leaf is present in a build exactly when its service is. No service module defines the leaves itself; the grouping of the policy module defines them once. The grouping is attached by `uses`, as `zt:listener` is, and not by `augment`: an augment would make one module import and enumerate every gated service module. The WireGuard leaves, whose consumer is the firewall, are defined by the firewall plugin's module and attached by `augment` |
| `docs/architecture/config/yang-config-design.md` | 11. Network Endpoints | `internal/component/config` | "An endpoint, a place to bind or a remote to connect to, is two structured fields" | agrees | The lists join that section's pattern: an inbound service uses the listener grouping and the source-access grouping; the section is extended in this work |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "we should use/store the hash of the yang we pre-compiled" | agrees | Different subject (the YANG cache); the new YANG goes through the same generation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A fresh download generates the built-in YANG cache on its first build" | agrees | Different subject; no generated file is checked in |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The interactive CLI and config editor follow shell key conventions" | agrees | Different subject (editor keys) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Different subject (BFD leaves) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Standardize all BFD clients on the BGP form" | agrees | Different subject (BFD client grammar) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | Different subject (session adoption); the commit check of AC-19 does not touch adoption |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The adoption offer is by identity (account and origin)" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "the one typing the same changes needs" | agrees | Different subject (adoption permission) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | Different subject |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The config editor's session verbs are verb first" | agrees | Different subject; this design adds no editor verb |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "is Ze's one named list of addresses and prefixes" | agrees | This spec adds no named list. `allow-from` and `deny-from` on every service, and on a WireGuard interface, take spec (a)'s shared address-member type, so `@name` names a `policy address-group` and is completed and checked by (a)'s reference; neither the shared check nor the WireGuard plugin resolves `@name` with code of its own: both take the resolved prefixes from (a)'s resolution through `internal/core/policygroup` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | As qualified by the tenth ruling: a `deny-from` whose only members are defined empty groups is refused at commit with the fix, by (a)'s reference check reading the list's sibling values; a defined empty group beside real members is accepted (AC-8) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | `none` stands alone in either list and means nobody (AC-37); an empty written list and a list of only empty groups are refused with the fix to write `none`; an absent list means no restriction (AC-1). The clause refusing a blocking rule that names a group holding `none` is superseded by the seventh ruling's row, which this design follows |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | `deny-from [ none ]` is accepted and denies nobody (AC-37) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody" | agrees | `deny-from [ @quarantine ]` with `quarantine` holding `cidr [ none ]` is accepted and denies nobody; beside real members it contributes nothing and the real members match (AC-38) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Every named definition a config references by `@name` lives under `policy`" | agrees | The service lists name only `policy` groups and keep no registry or resolver of their own: every owner resolves through the shared definition lookup. The WireGuard table builds its kernel sets from the resolved groups, as the firewall does for any group a table references |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group names each source of its members by the form of its entries" | agrees | Every example and fix in this spec writes a group's members as `cidr [ ... ]` (`set policy address-group <name> cidr <prefix>`); the walk refuses `dns` and `url` groups on these leaves because the service cannot apply later updates |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A list may name a defined empty group alongside other members" | agrees | `deny-from [ @standby 127.0.0.2 ]` with `standby` defined and empty denies 127.0.0.2, and adding a member to `standby` later extends the list with no edit to it (AC-8); a sole empty reference fails, an unknown name always fails, `none` still means nobody |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Stagger eligible routing protocol starts by one second" | agrees | SSH admission is in place before routing configuration takes effect. The one-second gap applies only between routing protocols. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Start configured SSH without waiting for VPP firewall programming" | agrees | SSH enforces its source list at accept. A blocked SSH configuration cannot enable the ephemeral listener. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Start eligible routing protocols in ascending order" | agrees | SSH enforces its source lists before routing configuration takes effect, regardless of distance overrides. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | Apply SSH access settings after interface changes and before routing changes. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Start interfaces first, then configured SSH independently of BGP" | agrees | SSH must enforce its configured source lists when the listener opens, even if BGP never starts. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Keep existing plugin failure handling" | agrees | Service lists use existing service blocking and preserve plugin startup behavior. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Each plugin registers its own implied entry" | agrees | The 2026-12-14 decision supersedes this proposal. No registration change is required for startup failure handling. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The socket check programs nothing in the kernel: it judges the connection that reached the service's own socket, on either data plane. The WireGuard table is a firewall producer table: it follows the `firewall backend` selector and declares its data-plane feature on the two WireGuard leaves, with the predicate in-use kind and `DisablePaths` on those leaves (copp's whole-root kind would prune the whole `interface` root), so a WireGuard list on an interface that runs on a plane the firewall backend does not program is refused by that same verdict (AC-28) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "by one verdict that is the same at each" | agrees | The WireGuard table is judged by the config-time builder at commit, reload, start and `ze config validate` alike, and a data-plane mismatch of the lists refuses the start with the commit verdict because the plugin holds the boot (AC-28, AC-31); list refusals of the socket check are the same at commit, reload and validate (AC-6, AC-9) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | Different subject (firewall on VPP) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Every data-plane selector names the plane it programs" | agrees | Different subject; the lists add no selector |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Different subject (BGP next hop) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "are BGP engine steps compiled into" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "use standard last-write-wins folding" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Explicit next-hop addresses in" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Every automatic filter-chain member Ze inserts" | agrees | Different subject (implied filters); the design inserts nothing implied |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Ze always starts. The configuration of one service never makes" | agrees | Every list refusal this spec owns (a member the reference source's `Check` refuses, an unknown `@name`, a service's own rule over its lists, including a malformed token under A-26) is produced by a walk the start scopes to a registered block that holds the service's listener (Current Behavior, "Start-time outcome"): the five services that had no block register one, the plugin hub and the CoA listener a block made of their own children, so a list that cannot be built leaves that one service down while ze and the other services run (AC-32), and an endpoint that can be served is not taken down (the CoA listener alone, not L2TP; the hub's listeners, not its `client` list). It is reported through the existing record, an error line under `doctor-service-not-started` and the `ze doctor` finding under the same code. It never serves on an approximation: a dropped block keeps every hub surface down even when the environment asks for a listener (AC-33). A reload that cannot be served stays refused (AC-6, AC-9) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "is superseded for the start: ze starts, that feature stays off" | agrees | The socket services have no data-plane feature, so the row does not reach them. The WireGuard list is firewall configuration (second ruling of 2026-12-11), and the row of 2026-11-29 limits the 2026-11-26 rows to the additional services, so a mismatch of a WireGuard list refuses the start with the commit verdict rather than staying off (AC-31); commit, reload and `ze config validate` refuse it as this row requires (AC-28) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "The essential services, which are the interfaces, the firewall, the FIB" | agrees | No socket service is essential, so none of their lists holds the boot, and SSH among them: its list failing leaves the box without SSH while ze, the interfaces, the firewall and routing run, which is what the row's "Every other service could be missing and it would not prevent the engineer to fix it" allows; running SSH without the list instead is the approximation the 2026-11-26 row forbids. The WireGuard lists are the firewall's configuration on an interface, and the row forbids "A service block, or a start-time exclusion, that drops the firewall's configuration": they register no service block, so a WireGuard list that cannot be built refuses the start, and the WireGuard firewall plugin declares `HoldsBoot` with its nested root `interface/wireguard`, so an exclusion that would disable its two leaves refuses the start (AC-31) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "ze keeps only the management plane running" | agrees | The 2026-12-14 decision supersedes this proposal. Existing startup failures retain their current effect. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "reaches the peers without the reactor lock" | agrees | Different subject (BGP reactor) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "An accepted configuration commit retries every BGP neighbour" | agrees | Different subject |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "This was chosen over comma text such as the port leaves use" | agrees | `allow-from`, `deny-from` and a group's `cidr` are leaf-lists, edited one member at a time |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Table-0 MPLS ingress pushes flow through" | agrees | Different subject (MPLS) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "may name them with no definition" | agrees | Different subject (authorization profiles); like that row, the group names reach the config engine only through a `ze:reference` source, spec (a)'s |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "A BGP prefix-list entry may name an address group" | agrees | Different subject (BGP prefix-lists): this spec matches a source address against prefixes, never a route, and reads no `ge` or `le`; it neither replaces a prefix-list nor copies a group's prefixes into one |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "it keeps the line intact and places an inline" | agrees | Different subject (implied display) |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "Everything on the bus is a participant named by its configuration path" | agrees | Different subject (the bus) |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "replaces the destinations its messages have by registration" | agrees | Different subject (bus destinations) |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "limits who may address a participant" | agrees | That row governs bus `from` lists, which this design does not touch; its deny form stays forbidden there. A service's allow list follows the same reading for its absent and explicit-nobody forms: not written admits everybody, and `[ none ]` admits nobody; an empty written list is refused with the fix to write `none`, by the address-group rulings, which are later and specific to address lists. The deny list on services is what Thomas asked for in this Task |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "A send and a receive allow-list of message names" | agrees | Different subject (bus message names) |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "compile into one filter per participant" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "The bus does not arbitrate between participants" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "One display shows every registered default beside what the operator wrote" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "Keep allowing plaintext gNMI on loopback" | agrees | A source list relaxes no TLS rule: the exposure rule is untouched (AC-21) |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "goes to a destination peer on the direct rail" | agrees | Different subject |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "The dissemination role graph is compiled once per input generation" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "The pipe wins: a command path names the subject and stops" | agrees | The design adds no command; the resolver's and AS112's status answers gain one field |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "It may narrow that answer, extend it, transform it, or deliver it somewhere" | agrees | Different subject; no pipe is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "A configured object whose name is the word of a child command" | agrees | Different subject; no command and no configured object name is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | Different subject (`show bgp rib`) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "`\| limit` is pre-processing" | agrees | Different subject; no pipe or limit key is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "reserve storage for its restart marker before it is needed" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | Different subject (rendering) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "continues to confine" | agrees | Different subject (`show bgp`) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "are declarative through configuration editing and" | agrees | Different subject; the lists are configuration too |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "they change the machine's state directly, in place of the Unix commands" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Each operational subject owns one rich, logically nested data tree" | agrees | No subcommand or view is added; `deny-from` joins the tree of the subject that already prints `allow-from` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "are standard pipe commands across subjects" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "fits the terminal horizontally" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Identity-keyed maps no longer exist" | agrees | The added field is a list of values, never a keyed map |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Carry both fields with distinct meanings on all five commands" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Uniform route payload shape and pipe lookup" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "declares one default selector" | agrees | Different subject; no command or limit key is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "names a view that command registers" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "is refused by the dispatcher with a problem, a why and a fix" | agrees | Different subject; the design's own refusals carry a problem, a why and a fix too |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "the type of the key's value, and has its default key" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "is a registered BGP address-family name only" | agrees | Different subject |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | Different subject; no spelling is retired |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "A command may not register a view" | agrees | Different subject |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/web`, `internal/component/lg` | "No default: refuse to start Looking Glass unless auth-mode" | agrees | A list does not replace or imply an `auth-mode` |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/web`, `internal/component/lg` | "Login form + session cookie (matching the web UI)" | agrees | Different subject (login) |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/web`, `internal/component/lg` | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | The list gates the connection, before any route; authentication is unchanged |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/web`, `internal/component/lg` | "Enforce each authenticated user's RBAC profile" | agrees | Different subject (RBAC) |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/web`, `internal/component/lg` | "is sent to the login page and returned to the page it asked for after login" | agrees | A refused source never reaches HTTP; an admitted one is redirected as before |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/web`, `internal/component/lg` | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | Different subject (naming of `secret`) |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/web`, `internal/component/lg` | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | The looking glass has no list unless the operator writes one, so it stays open by default |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/web`, `internal/component/lg` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | The list is judged at Accept, so every route of a listener follows it alike |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config`, `cmd/ze/hub` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | The list applies to the looking glass's HTTP and HTTPS listeners alike and changes no protocol choice |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config`, `cmd/ze/hub` | "The approved Fleet reload design shares" | agrees | Different subject (certificate selection) |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config`, `cmd/ze/hub` | "A certificate that cannot be presented never stops ze from starting" | agrees | Same rule applied to lists: the service that cannot be served stays down, ze starts (Current Behavior, "Start-time outcome"); the one exception is a WireGuard list, firewall configuration that holds the boot under row 2026-11-29 of `core-design.md` |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config`, `cmd/ze/hub` | "A looking glass protected by a password" | agrees | A list relaxes no TLS requirement |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/ipc` | "Every engine operation names the message it carries or" | agrees | No engine operation is added; the lists and the groups reach a plugin as config sections |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/ipc` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Different subject |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/ipc` | "a plugin that only an optional dependency edge loads" | agrees | Different subject; reading `policy` loads no plugin |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/ipc` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Different subject |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/config` | "starts each declared external program in query mode, never its run loop" | agrees | Offline validation of the lists runs in the in-process verifiers and the reference walk; no program is run for it |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | The converted resolver scenario needs no kernel capability beyond what it has |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config` | "End the historical 4.2 api-flow comparison" | agrees | Different subject |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config` | "Repair the scoped VPN helper startup race in spec #4" | agrees | Different subject |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "The proposed alarm defaults apply together" | agrees | Different subject (fleet alarms) |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "End the old occurrence. Show a new alarm only if fresh samples qualify" | agrees | Different subject |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "When a critical alarm becomes visible again after its cause clears" | agrees | Different subject |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "For Force complete on a staged rollout" | agrees | Different subject |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "The post-release device page offers the same authorized alarm rows" | agrees | Different subject |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/component/web` | "Do not build the fleet interface in ze by default" | agrees | Different subject; the check is always-on core and links nothing gated |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/config`, `cmd/ze/hub` | "installs it on the running listener at that reload" | agrees | Same shape for lists: a reload swaps the policy on the running listener, which keeps its socket and its sessions (AC-17) |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/config`, `cmd/ze/hub` | "An authorized operator can commit the first or a later version" | agrees | Different subject (fleet device editing) |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/component/cli` | "completes its value from that declaration" | agrees | Different subject (pipe keys); `@name` completion comes from the `ze:reference` source, not from a list in the completer |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "The short form at the edge of the tree is a screen display only" | agrees | Different subject (printing); the new nodes print by the same rules |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A list the printer groups into one multi-entry block" | agrees | Different subject |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A validation hint whose line is the line that opens a context" | agrees | Different subject |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A deactivated list entry never shares its key with another entry of the same list" | agrees | `address-group` is an ordinary keyed list and follows that rule |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "refuses a config name the folder's store holds as a stored config" | agrees | Different subject |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/component/l2tp` | "is resolved by the VPP lifecycle rules" | agrees | Different subject (PPPoE on VPP) |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/component/l2tp` | "of the same pidfd-proven process, and cleaned there" | agrees | Different subject |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/component/l2tp` | "single VPP loss timer: a reconnect to the same" | agrees | Different subject |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/component/l2tp` | "resolves on the VPP lifecycle's two recovery forms" | agrees | Different subject |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Configuration restore uses the active saved filter records in an existing backup" | agrees | Different subject (restore) |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "During a live configuration restore, stage the selected configuration with its filter inputs" | agrees | Different subject |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Keep the BGP graceful-restart marker beside the database" | agrees | Different subject; the check keeps no runtime state |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/config` | "The BGP RIB resolves next hops against directly connected networks" | agrees | Different subject |
| `docs/architecture/fleet-alarms.md` | Design decisions | `internal/component/config` | "For a declared device that has never connected" | agrees | Different subject |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` | "A Ze release is named YY.WW.DR" | agrees | Different subject |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/component/config` | "The automatic update is for Linux only" | agrees | Different subject |
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | The check is a library linked into whichever process owns the socket, fed only by the config sections that process is delivered; nothing calls across a process |
| `docs/architecture/traffic/cp-survival-2-copp-port179.md` | Consequences | added beyond the derivation | "Any future control-plane protection (OSPF, LDP, SSH) extends this plugin with" | agrees | This spec adds no control-plane protection and leaves copp unchanged; a source list is not one (rulings of 2026-12-11). A later kernel pre-filter for SSH would still extend copp |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Rule 2b: a producer's table name is reserved | added beyond the derivation | "a producer that is compiled out reserves" | agrees | The plugin reserves its `ze_`-prefixed table name from its own `init()`, with the control that names what decides its rules and the command that shows them, so no operator table and no other producer merges into it; compiled out, it reserves nothing and installs nothing |
| `docs/architecture/testing/runner-architecture.md` | Facts | added beyond the derivation | "On the Linux test server, the kernel routes 127.0.0.0/8 through the loopback device. The resolver distinguishes a client at 127.0.0.2 from one at 127.0.0.1 with only the default loopback address configured." | agrees | The ACs and the functional tests use 127.0.0.1 and 127.0.0.2 as two clients on loopback. The fact is verified (2026-12-12: `local 127.0.0.0/8 dev lo` in the local table, and `./le test bgp plugin dns-resolver-acl-refused` passed with the resolver refusing 127.0.0.2 and answering 127.0.0.1), which settles the former Choice C-5 |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Config: the operator writes `allow-from` and `deny-from` in a service's container (and the `address-group` entries under `policy` that spec (a) defines), in the config file, the editor, or an API config session; the YANG schema and (a)'s reference walk over the shared member type validate them
- Wire: a client connection (TCP) or datagram (UDP) reaches a socket a Ze service holds

### Transformation Path
1. Parse and reference check (spec (a)'s walk, unchanged by this spec): each member of a list is a prefix, a host address, the lone `none`, or `@name`, by (a)'s shared address-member type. (a)'s reference check, reading the list's sibling values, refuses an unknown `@name`, a member that breaks the member rule, `none` beside another member, an empty written list, a list whose only members are defined empty groups, and a group fed by a live source on a leaf without the reader extension, at commit, reload, start and in `ze config validate`; it offers the defined names to completion and refuses the deletion of a group a list still names.
2. Verify: the owner of the service resolves its two lists through (a)'s resolution over the shared definition lookup over the delivered `policy` section, which answers, per list, "not written" or a written per-family prefix set (empty for explicit `none` or an empty complement), and hands that to the shared check's build. A resolution that fails is the same refusal step 1 gives, so the owner's `InProcessConfigVerifier` and live verify never accept what the walk refused; the shared check parses no member and resolves no name.
3. Delivery: a hub surface gets its members from the config tree the hub holds. A plugin gets its own root and, through `ConfigReads`, the `policy` root; a forked plugin holds exactly those sections and builds the same policy from them.
4. Apply: the built policy is immutable and published by one atomic swap. No listener is rebound for a list change.
5. Unmap IPv4-mapped IPv6 sources before lookup. With lists, refuse an unreadable source. Preserve the service’s existing always-admitted exceptions and independent mandatory checks. For each family build a prefix trie retaining every distinct prefix until both lists are present. At an identical prefix retain deny. For each source use the deepest matching node. If no prefix matches, admit only when `allow-from` is absent. An explicit nobody contributes zero prefixes and still counts as a written list. Compile old and new policies independently before intersecting during reload. Use the same lookup for the committing session, including a group-only edit. A plain commit that would lock it out fails. A confirmed commit can proceed with automatic rollback.
   - Carry trusted transport surface and peer from SSH, web (including terminal), REST, gRPC, gNMI Set and any remote command bridge through the commit request to a common guard before publication or persistence. Take the current committing connection, never a client-supplied address, a proxy header or an editor's original creator. Check every remote commit path, including direct API sessions, against the resolved candidate for that surface.
   - Only a positively identified local operation is exempt. If remote metadata is absent or invalid and the candidate can change access to that surface, require confirmed commit. If the surface is unknown check for changes to any management access policy. A path without confirmation support must refuse the unsafe edit and point to a confirmed-capable session. Unrelated changes remain possible.
6. Answer: an admitted source is served as before. A refused source gets the service's own refusal (the inventory table above), and the refusal is counted by service and reason.

At daemon start, steps 1 and 2 run inside `LoadConfigForStart` before any
plugin or listener starts:

S1. `excludeInvalidServiceBlocks` runs the reference walk and the scoped tree validators. A list member the reference source refuses, or an `@name` with no group, fails at the list leaf's path; the resolver's "needs one allowed address" fails in its scoped validator on `service/dns-resolver`.
S2. Each failure is matched to the registered block that holds the service's listener (the "Start-time outcome" table); that block, and for a children block every named child, is removed from the in-memory tree and recorded as an `ExcludedBlock`. A failure under no block (a WireGuard list) returns the strict error and ze does not start.
S3. The hub reports each `ExcludedBlock` through `reportServiceNotStarted`: an error line under `doctor-service-not-started` whose cause is the list refusal with its fix, the same text on the terminal, and the runtime doctor finding under the same code. The configuration on disk keeps the block (a pruned tree is never written back).
S4. A hub surface whose block was dropped stays down whatever a flag or environment variable asks for; a plugin service receives a section without its block and answers its disabled configuration; a forked plugin is never asked to judge a list the start already dropped.

WireGuard takes another path after step 1, because no Ze code reads its socket:

7. At commit, reload, start and `ze config validate`, refuse either list without an explicit nonzero `listen-port`. Name the interface and ask for a fixed port. On reload retain the previous configuration. At start this is a boot refusal. The firewall plugin for WireGuard registers the nested root `interface/wireguard` in its `ConfigRoots` (beside the interface component that owns `interface`; the precedent is the firewall's own nested root `system/conntrack`), `firewall` as a dependency, `HoldsBoot`, and one data-plane feature that follows the `firewall` selector with the predicate in-use kind (in use when a WireGuard entry carries a list) and `DisablePaths` on its two leaves. It reads the `interface` and `policy` sections, and for each WireGuard interface that carries a list it resolves the members through spec (a)'s resolution (the same member rule, the same groups), which answers the allowed and denied prefixes per family.
8. Walk the same trie to produce disjoint winning allow and deny regions. Subtract child winners before merging adjacent regions of equal disposition. A narrower allow must be absent from the denied set and vice versa. Verify the resulting backend limits before apply. Refuse excess with a fix to simplify the lists. It lowers these regions into one reserved table of the firewall model: an input chain whose policy is accept, and for each such interface, in this order, a term that drops and counts UDP to its `listen-port` from the denied set, then, only when `allow-from` is written, a term that accepts UDP to that port from the allowed set and a term that drops and counts every other UDP datagram to that port. The terms name that port and nothing else, so no other traffic is touched, and they hold no connection-state match, so a denied source is dropped whether or not a flow is tracked for it. Per family, omit the denied-source drop if there are no denied prefixes and the allowed-source accept if there are no allowed prefixes. A written allow list always keeps the final port drop, including `allow-from [ none ]`. A deny-only `none` produces no filtering terms.
9. The table is verified by the config-time builder under the candidate's firewall backend and that backend's verifier, at commit, reload, start and `ze config validate`, and applied through the producer registry. A data-plane mismatch (the interfaces on one plane, the firewall backend on the other) is refused at commit, reload and `ze config validate` by the data-plane verdict. At start the same mismatch yields an exclusion whose `DisablePaths` touch the root of a linked boot holder (`bootHolders`, `leavesOutBootHolder`), so `LoadConfigForStart` refuses the start with the commit verdict: the lists are never disabled while the interface comes up unfiltered. This covers the one case the firewall's own boot holding does not: `interface backend vpp` with no `firewall` block, no `system conntrack` block and `firewall backend` left to its default, where only the WireGuard feature's entry is emitted. With no list on any WireGuard interface the plugin registers no table.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ forked plugin (DNS plugins, TFTP, image server, BMP, RADIUS) | config sections over the plugin protocol: the plugin's own root, and `policy` by `ConfigReads`; no RPC is added | Yes for the mechanism (`ConfigSectionRootsMap` comment); the reload path is A-10 |
| Config component ↔ service owners | one YANG grouping (`uses`) whose leaf-lists take spec (a)'s shared member type and its reference source | Yes for the mechanism (`reference_source.go`, `validator_instance.go` `walkLeaf`); the reference carried by the type is (a)'s A-1 |
| Hub ↔ gated management surfaces | the hub hands each surface a policy value of the core leaf; no surface imports another | Yes for placement (`internal/core/authlimit` precedent) |
| Editor ↔ shared check | the commit asks the check with the session's own source | A-12, A-13 |
| Firewall plugin for WireGuard ↔ firewall component | `RegisterConfigTableBuilder`, `RegisterTables`, `ApplyAll`, `MustReserveTableNames`, in process | Yes for the mechanism (copp and policy routing use it); the plugin's own load path, through the nested root `interface/wireguard`, is A-19 |
| Firewall plugin for WireGuard ↔ config load at start | `HoldsBoot`, read by `bootHolders` over every linked registration; the data-plane feature's `DisablePaths` | Yes (`dataplane_start_exclude.go`, read 2026-12-11) |
| Ze ↔ kernel netfilter (or VPP) | the firewall backend's `Apply` of the reserved table | A-20, A-21 |
| Config load at start ↔ each service owner | the service blocks each owner registers from `init()`; the `ExcludedBlocks` record the hub reports | Yes (`service_blocks.go`, `loader.go`, `main.go` read 2026-12-11) |

### Changed-Wire Census

**Search evidence:** scope `git grep -I -e allow-from -e AllowFrom -e allowFrom` over the whole tree except `vendor/`, run 2026-12-10; positive control `internal/plugins/dnsresolver/config.go` `parseAllowFrom` (found). Unrelated hits classified out: `internal/component/plugin/server/bus_filter.go` (`resolveAllowFromLayers`, bus message filters), `internal/le/ai/hooks/fixture_grounding_test.go` and `.claude/hooks/README.md` (a hook test name), `docs/architecture/testing/interop.md` (Knot lab host). The design changes two wires: the config tree, and, for WireGuard only, the firewall tables Ze programs (one new reserved table). It adds no RPC and changes no plugin protocol message. Config delivery carries one more root (`policy`) to the plugins that declare it.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Commit transport identity | writer | SSH, web commit handler, CLI terminal, REST and gRPC adapters, gNMI Set, remote command bridges | AC-19 | Bind the current connection before commit. |
| Commit transport identity | reader | shared pre-commit check in the editor and API session paths | AC-19 | Refuse lockout without a confirmed transaction. |
| Config leaf `dns-resolver allow-from` | reader | `internal/plugins/dnsresolver/source_access.go` `buildResolverAccess`, `state.go` `newPolicy`, `config_tx.go`, `show.go`, `metrics.go` | Phase 1 in `0f791df075` | Keep shared admission and the intersection during reload. |
| Config leaf `dns-resolver allow-from` | writer | `test/parse/dns-resolver-boundary-refused.ci`, `dns-source-class-refused.ci`, `dns-source-mode-required-consumers.ci`, `dns-source-mode-required-consumers-boot.ci`; `test/plugin/dns-resolver-*.ci` (acl-refused, config-refused, failover, forward, forward-default, forward-dhcpv4-default, forward-received, listener-conflict, show, timeout, timeout-recovers), `external-yang-augment-owner-keeps-section.ci`, `show-system-dns.ci`, `show-system-dns-withdraw-on-removal.ci`; `test/pppoe/dns-resolver-forward-ppp-lease.ci`, `dns-resolver-forward-ppp-replay.ci`; `test/reload/dns-resolver-reload.ci`; `internal/plugins/dnsresolver/testdata/smoke.ci`; interop `test/interop/scenarios/dns-resolver-dhcp-lan/ze.conf`, `dns-resolver-forward-unbound/ze.conf`, `test/interop-l2tp/scenarios/dns-resolver-l2tp-subscriber/ze.conf`; lab code `internal/le/interoplab/bgp/check_dns_resolver.go`, `internal/le/interoplab/l2tp/l2tp.go`; docs `docs/guide/dns-resolver.md`, `configuration.md`, `migrating-from-vyos.md`, `plugins.md`, `status.md`, `command-catalogue.md`, `docs/architecture/dns/lan-resolver.md`, `secure-transports.md`, `docs/architecture/api/commands.md`, `ai/digests/dns-services.md`, `features/lan-dns-resolver.md`, `website/compare/nos.md`, `website/use-cases/fttp-cpe/index.md`, `internal/le/site/testdata/published-*` | grep hits | Preserve the text: the leaf keeps its name and place, so every carrier parses unchanged. Re-validate in the same work: each carrier is checked for a member with host bits set, which the new rule refuses, and corrected (A-16); `dns-resolver-dhcp-lan/ze.conf` is converted to reference an `address-group`, as the interop proof; the docs gain `deny-from` and `@name` |
| Config leaf `as112 allow-from` | reader | `internal/plugins/as112/config.go` (`asStringList(a, "allow-from")`), `state.go`, `server.go` `allowed`, `show.go`, `metrics.go` | grep hits; parser and check read | Migrate: the private parse and `allowed` are deleted; `isOnBox` feeds the always-admitted set; the counter `deniedTotal{source-not-allowed}` stays |
| Config leaf `as112 allow-from` | writer | `test/parse/as112-config.ci`; docs `docs/guide/as112.md`, `docs/architecture/dns/as112.md`, `features/as112-anycast-dns.md` | grep hits | Preserve the text; re-validate for host bits; the docs gain `deny-from` and `@name` |
| Config leaf `allow-from` (both modules), schema and command surfaces | writer and reader | `internal/plugins/dnsresolver/yang/ze-dns-resolver-conf.yang`, `ze-dns-resolver-cmd.yang`; `internal/plugins/as112/yang/ze-as112-conf.yang`, `ze-as112-cmd.yang`; core harness comments `internal/core/dnsserver/client.go`, `secure.go` | grep hits | Migrate: each `-conf` module replaces its own `leaf-list allow-from` by the shared grouping, keeping its service-specific description by `refine`; each `-cmd` module's status answer gains `deny-from`; the two comments are reworded to name the shared check |
| Config leaf `allow-from`, tests and records | writer and reader | Go tests `internal/plugins/dnsresolver/*_test.go`, `internal/plugins/as112/*_test.go`, `internal/core/dnsserver/client_test.go`, `secure_test.go`, `internal/le/interoplab/l2tp/dns_resolver_test.go`; records and pages `standards/rfc/audit/rfc7871/RFC7871-7.5-6.json`, `standards/rfc/short/rfc8484.md`, `docs/contributing/navigating-the-code.md`, `docs/features/plugins.md`, `docs/functional-tests.md`, `docs/guide/plugins.md`, `docs/labs/l2tp-interop.md`, `docs/plugin-overview.md`, `docs/research/ripe-best-common-practices.md`; specs `spec-container-3-network.md`, `spec-dns-resolver-split-dns.md`, `spec-tftp-server-uploads.md`, `plan/release/fixes/spec-network-services-one-off-defects.md` | grep hits; the split between resolver and AS112 was made by file name | Tests that assert the private parser or the matcher-as-access-list move to the shared check's tests or assert through the plugin's entry point; a test of what a refused source is answered stays as written. Records are history and are not rewritten. Pages that state the rule gain the new members; `spec-tftp-server-uploads.md` is amended (Task) |
| Answer to a refused DNS source | writer | `internal/plugins/dnsresolver/server.go` `admit` (RCODE 5); `internal/plugins/as112/server.go` `answerQuery` (no reply); `internal/core/dnsserver/secure.go` DoH handler (HTTP 403) | read | Preserve, all three |
| Answer to a refused DNS source | reader | DNS clients outside the repository; `test/plugin/dns-resolver-acl-refused.ci` (asserts REFUSED) | the `.ci` header read | Preserve; the test stays as written |
| RADIUS CoA from an untrusted source | writer | `internal/component/l2tp/plugins/authradius/coa.go` (discard, no reply) | read | Preserve (RFC 5176 Section 6.1) |
| RADIUS CoA from an untrusted source | reader | the operator's Dynamic Authorization Client, outside the repository | RFC 5176 | Preserve |
| Config nodes added by this design (`allow-from` and `deny-from` on each in-scope service) | writer | the operator's configuration; the new `.ci` files of the test plan | this design | New; no existing carrier writes them. `policy address-group` is spec (a)'s node and its census |
| Config nodes added by this design (`allow-from` and `deny-from` on each in-scope service) | reader | each service owner, through the shared check; spec (a)'s reference source, through the shared member type | this design | New |
| Stage 2 delivery of the `policy` config section | writer | the plugin server's config delivery (`internal/component/plugin/registry/registry.go` `ConfigSectionRootsMap`, joined by `joinConfigReads` in `plugin/server/startup.go`) | the comment on `ConfigSectionRootsMap` read | Preserve: the section format and the delivery are unchanged |
| Stage 2 delivery of the `policy` config section | reader | the plugins that newly declare `ConfigReads` on `policy`: `dnsresolver`, `as112`, `geodns`, `tftpserver`, `imageserver`, `bmp`, `authradius` | `registry.Registration.ConfigReads` | New readers of an existing section format; the plugin protocol is unchanged |
| Config nodes `allow-from` and `deny-from` on a WireGuard interface (augmented by the firewall plugin) | writer | the operator's configuration; `test/firewall/wireguard-source-access.ci` | this design | New; no existing carrier writes them |
| Config nodes `allow-from` and `deny-from` on a WireGuard interface (augmented by the firewall plugin) | reader | the firewall plugin for WireGuard, through the shared build | this design | New. The interface plugin does not read them |
| Firewall table reserved for WireGuard source lists | writer | the firewall plugin for WireGuard, through `firewall.RegisterTables` and the backend's `Apply` | `internal/component/firewall/registry.go` `RegisterTables` read | New table under a reserved `ze_` name; no existing table changes |
| Start report of a dropped service block (`doctor-service-not-started`) | writer | `cmd/ze/hub/main.go` (the `ExcludedBlocks` loop), `cmd/ze/hub/service_not_started.go` `reportServiceNotStarted`, `blockUnservable` | read | Preserve the format and the code; new causes only (a list refusal), from blocks five owners newly register and two children blocks |
| Start report of a dropped service block (`doctor-service-not-started`) | reader | `cmd/ze/hub/service_not_started.go` `checkServicesNotStarted` (the runtime doctor check, `ze doctor`); the operator; the new `.ci` files of AC-32 and AC-33 | read | Preserve: the check reads the record unchanged; no reader is keyed on a list-specific code |
| Firewall table reserved for WireGuard source lists | reader | the kernel's netfilter (or VPP, when its verifier accepts the table); the plugin's doctor check, which reads the tables back through the backend as `copp-input-chain` does; `show firewall ruleset` | the copp page, Consequences, read | New |

### Integration Points
- `firewall.RegisterConfigTableBuilder`, `firewall.RegisterTables`, `firewall.ApplyAll`, `firewall.MustReserveTableNames` - the WireGuard table
- `policy:source-access` grouping (new) in `ze-policy-conf.yang` - used by each in-scope service container
- Spec (a)'s shared address-member type (it carries the group reference and its sibling-value check) and its group resolution through `internal/core/policygroup`
- `registry.Registration.HoldsBoot` and `registry.DataPlaneFeature` - the WireGuard plugin's boot holding and its data-plane feature
- `registry.Registration.ConfigReads` - `policy`, on each service plugin
- `DiscoverListenerServices` - the population the schema check walks
- The editing session's surface and remote address - the commit check of AC-19

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The list reaches a service only as its own config; the decision is taken where the socket is read |
| No unintended coupling (components stay isolated) | Yes | Services import one core leaf; no service imports another, the firewall or copp |
| No duplicated functionality (extends existing, does not recreate) | Yes | Three private copies and one planned copy become users of one check; `prefix-list` and firewall sets were judged and do not apply (Existing Mechanisms) |
| Zero-copy preserved where applicable (refs, not copies) | Yes | The lookup takes an address value and allocates nothing; a policy is built once per commit |
| Registration over hardcoding, outbound | Yes | The group names reach the config engine through a registered reference source |
| Registration over hardcoding, inbound | Yes | No list of services exists: each owner uses the grouping, and the schema check derives its population from the listener registry |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | An nftables rule cannot reference a set of another table | `registry.go` comment | Nothing here depends on it: the WireGuard table declares its own sets | - | not needed |
| A-2 | Ze creates a WireGuard device in the network namespace the daemon runs in, which is the one the firewall backend programs, so the device's UDP socket is filtered by an input-hook table there, whatever VRF the packet's ingress interface belongs to | `internal/plugins/iface/netlink/wireguard_linux.go` holds no namespace handling (searched); input hook filters daemon namespace | Confirmed: WireGuard devices live in the daemon's network namespace and `ze_wireguard_source_access` nftables input chain drops disallowed/denied handshakes | Verified in `internal/component/firewall/plugins/wireguard/kernel_integration_linux_test.go` (`TestWireguardSourceAccessDropsInKernel`) on Linux `7.3.0-ze` | confirmed |
| A-3 | Under the VPP interface backend the socket check is unaffected: it judges whatever connection reaches a Ze socket | the check reads only the accepted connection | - | - | holds by construction |
| A-4 | The plugin hub's own forked plugins connect from a loopback address | `docs/architecture/api/process-protocol.md` (TLS connect-back to `ZE_PLUGIN_HUB_HOST`) | Confirmed: `forkedPluginSources` (`internal/component/plugin/ipc/source_access.go`) derives always-admitted loopback sources (`127.0.0.1/32`, `::1/128`) for forked plugins | Verified by `test/plugin/source-access-plugin-hub.ci` and `test/plugin/source-access-start-hub-dropped.ci` | confirmed |
| A-5 | A listener started from an environment variable still reads its service's lists from the config while the block is present, and stays down when the block was dropped | Present block: `cmd/ze/hub/main.go`, `api_infra.go`, `service_mcp.go`, `source_access.go`; dropped block: `excludedBlocks` gate on all hub surfaces | Confirmed: env-started listeners read config lists when present and stay down when their block is dropped | Verified by `test/plugin/source-access-env-listener.ci`, `test/plugin/source-access-start-env-listener-down.ci`, and `cmd/ze/hub/source_access_test.go` (`TestDroppedBlockKeepsSurfaceDown`) | confirmed |
| A-6 | After tunnel setup, L2TP traffic of that peer uses the kernel's connected socket, not the listening socket | comment above control reader in `internal/component/l2tp/listener.go` | Confirmed: source-access gate runs on new tunnel datagrams reaching the listening socket; established connected-socket tunnels remain undisturbed | Verified by `internal/component/l2tp/listener.go` and `test/plugin/source-access-l2tp.ci` | confirmed |
| A-7 | A firewall table producer is never run forked | `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` (in-process producers) | Confirmed: `firewall-wireguard` registers with `ProcessMode: registry.ProcessInternal` matching `copp` and `firewall-domain` | Verified in `internal/component/firewall/plugins/wireguard/register.go` | confirmed |
| A-8 | The BMP plugin can run forked | `ai/doors/system.md`, "A plugin can run in another process" | Confirmed: `bgp-bmp` declares `ConfigReads: []string{"policy"}` and builds `sourceaccess.Policy` from delivered sections in both modes | Verified in `internal/component/bgp/plugins/bmp/register.go` and `test/plugin/source-access-bmp.ci` | confirmed |
| A-9 | The reference walk checks every member of a leaf-list, and a source's `Check` may accept a member that is not a name; and a reference carried by a typedef reaches the leaves of that type | `validator_instance.go` `walkLeaf`; `ReferenceAnswer.Check`; typedef reference from spec (a) | Confirmed: landed in `spec-policy-address-group` (`10243cd708` / `8baed458a8`) | Verified by `test/parse/source-access-unknown-group.ci`, `source-access-host-bits.ci`, `source-access-only-empty-groups.ci`, `source-access-none-beside-member.ci` | confirmed (via spec (a)) |
| A-10 | A commit that changes only `policy` reaches every running plugin that reads it | `ConfigSectionRootsMap` and `joinConfigReads` (`internal/component/plugin/server/startup.go`) | Confirmed: policy-only edits deliver updated `policy` section to all `ConfigReads: ["policy"]` plugins in both internal and forked modes | Verified by `test/plugin/source-access-empty-group-beside-member.ci`, `test/plugin/source-access-empty-group-beside-member-external.ci`, and `test/reload/source-access-reload.ci` | confirmed |
| A-11 | An empty leaf-list (`allow-from [ ]`) may or may not be expressible in Ze's syntax | `parser_list.go` `storeBracketLeafList` | Confirmed: foundation reference check refuses empty written lists with fix to write `none` | Verified by `spec-policy-address-group` (`10243cd708`) and `test/parse/source-access-only-empty-groups.ci` | confirmed (via spec (a)) |
| A-27 | Neither service leaf subscribes to updates from a member source | Foundation passes reader extension to reference source; remote-group AC-19 refuses sourced groups without it | Confirmed: `source-access` grouping carries no live-source subscription extension | Confirmed in `internal/component/policy/yang/ze-policy-conf.yang` | confirmed |
| A-12 | Remote edits need a transport identity before commit | Web, SSH, REST, gRPC, gNMI Set, and CLI session commit paths carry transport surface + peer IP | Confirmed: trusted transport surface and peer IP are threaded from every remote surface into `sourceaccess.CheckCommitLockout` / `checkDaemonConfigLockout` | Verified by `internal/component/cli/commit_lockout_test.go`, `internal/core/sourceaccess/commit_guard_test.go`, and `test/plugin/source-access-commit-lockout.ci` | confirmed |
| A-13 | The commit path can tell a confirmed commit from a plain one | `internal/component/config/confirm` | Confirmed: commit request carries `Confirmed` flag; lockout check allows confirmed commit with automatic rollback while refusing plain commit | Verified by `TestConfirmedCommitAcceptsOwnSource` (`internal/component/cli/commit_lockout_test.go`) and `test/plugin/source-access-commit-lockout.ci` | confirmed |
| A-14 | At start, an unknown `@name` and a member the reference source refuses fail in the reference walk at the list leaf's path, inside the walk `LoadConfigForStart` scopes to service blocks | `validate_sections.go` `validateCustomSectionsSchema` and `excludeInvalidServiceBlocks` | Confirmed: start mode drops only the failing service block and records `ExcludedBlock` under `doctor-service-not-started` | Verified by `internal/component/config/children_blocks_test.go` (`TestStartDropsBlockOfUnresolvableList`) and `test/plugin/source-access-start-unresolved.ci` | confirmed |
| A-15 | A core leaf's counts can be exported as metrics from the daemon and from a forked plugin | `docs/plugin-development/metrics.md` and `metrics.Registry` | Confirmed: each service binds `ze_<service>_source_refused_total{reason}` through its `metrics.Registry` (both daemon and forked plugins) | Verified by `internal/core/sourceaccess/policy_test.go` (`TestRefusalCountedByReason`) and per-service metrics wiring | confirmed |
| A-16 | No configuration the repository carries writes an `allow-from` member with host bits set | Census re-validation across all `.ci`, `.conf`, and `.ze` fixtures | Confirmed: all repository fixtures carry canonical CIDR prefixes or bare host addresses | Verified across all 46 `.ci` tests and `test/parse/source-access-host-bits.ci` | confirmed |
| A-17 | The `policy` root exists in every build | `feature-gates.txt` holds no row for `internal/component/policy` | Confirmed: `internal/component/policy` is always-on across all build flavors | Verified by `./le arch tier check` and always-on `ze-policy-conf.yang` | confirmed |
| A-18 | Each hub surface can take a new policy at reload without rebinding | `cmd/ze/hub/listener_migrate.go` (`stageSourceAccessForMigration`, `applySourceAccess`, `installSourceAccessPolicies`) and `sourceaccess.Listener.SetPolicy` | Confirmed: policy swaps atomically on running listeners without rebinding sockets or dropping established TCP connections | Verified by `internal/core/sourceaccess/listener_test.go` (`TestListenerSwapsPolicyWithoutRebind`) and `test/reload/source-access-reload.ci` (5/5 under 64-burner `stress-repro`) | confirmed |
| A-19 | The firewall plugin for WireGuard declares the nested root `interface/wireguard` in its `ConfigRoots`, beside the interface component that owns `interface`, and `firewall` as a dependency. It is then selected, at boot, at commit and by `ze config validate`, for every configuration that holds a WireGuard interface, whether or not it holds a `firewall` block, and its in-process verifier runs there | `internal/component/firewall/plugins/wireguard/register.go` and `config.RegisterTreeValidator` | Confirmed: nested root `interface/wireguard` selects `firewall-wireguard` even with no `firewall` block; `config.RegisterTreeValidator` also enforces port/backend rules on kernel builds without VPP verifier | Verified by `test/firewall/wireguard-source-access.ci`, `test/parse/wireguard-source-access-backend-mismatch.ci`, and `test/plugin/wireguard-source-access-start-refused.ci` | confirmed |
| A-20 | The firewall component and its kernel backend are in every build | `feature-gates.txt` gates only VPP firewall backend and `flowspec-firewall` | Confirmed: `internal/component/firewall` and `internal/plugins/firewall/nft` are always linked | Verified by `internal/component/plugin/all/all.go` and `TestWireguardLeavesComeWithThePlugin` | confirmed |
| A-21 | The VPP firewall verifier either lowers the WireGuard table exactly or refuses it | `internal/plugins/firewall/vpp` verifier + `firewall-wireguard` data-plane feature registration | Confirmed: `firewall-wireguard` declares data-plane feature following `firewall` selector; plane mismatch or unsupported lowering is refused with exact fix at all four gates | Verified by `test/parse/wireguard-source-access-backend-mismatch.ci` and `test/plugin/wireguard-source-access-start-refused.ci` | confirmed |
| A-22 | The firewall model expresses the three terms (drop from a set, accept from a set, drop the rest, each for UDP to one port) and per-term counters | `internal/component/firewall/model.go` | Confirmed: existing firewall `Table`/`Chain`/`Term`/`Set` model expresses all three UDP port terms and per-term counters with zero model changes | Verified by `internal/component/firewall/plugins/wireguard/table_test.go` (`TestWireguardTableTermsAndSets`, `TestWireguardTableAgreesWithTheCheck`) | confirmed |
| A-24 | A configuration whose `bus hub` holds no `server` entry runs Ze's own forked plugins over an auto-generated hub, so dropping the hub's children block leaves the plugins connected | `internal/component/plugin/manager/manager.go` `ensureAcceptor` and `cmd/ze/hub` Phase 0 hub initialization | Confirmed (after fixing Phase 0 `FirstPass` hub acceptor binding before `LoadConfigForStart` exclusion): dropping `bus/hub` children leaves `client` entries intact and forked plugins connected over the automatic local hub | Verified by `test/plugin/source-access-start-hub-dropped.ci` | confirmed |
| A-25 | With `coa-port` absent the CoA listener does not start | `internal/component/l2tp/plugins/authradius/config.go` (`CoAPort == 0` disables listener) | Confirmed: dropping `l2tp/auth/radius` children leaves CoA unbound while L2TP + RADIUS auth/acct continue running | Verified by `test/plugin/source-access-start-coa-dropped.ci` | confirmed |
| A-26 | Malformed address members reach the scoped reference walk | Foundation's `member-token` fallback + `policy-address-group` reference source | Confirmed: `banana` and `"bad address"` reach the scoped reference walk and drop only the affected service block at start | Verified by `test/plugin/source-access-start-malformed.ci`, `test/plugin/source-access-start-quoted.ci`, and `test/plugin/source-access-start-unresolved.ci` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A refusal changes what a DNS client is answered | `dns-resolver-acl-refused.ci` | The check runs in the service, which keeps its own answer; that test stays as written |
| R-2 | A list on SSH or the web shuts the operator out | a commit whose candidate refuses the committing session's source | AC-19 refuses that commit unless it is a confirmed commit (Choice C-3); the guide says to use a confirmed commit for any list change on a management surface |
| R-3 | The local `ze cli` reaches the daemon over the SSH listener on loopback, so an `allow-from` without loopback cuts the console path too | `ze cli` refused after a commit | The same commit check sees the local session's loopback source; the guide states that a list is applied to loopback like any source |
| R-4 | Diverging `allow-from` semantics survive beside the shared list (layering) | two parsers for one leaf | The private parsers are deleted in the phase that converts each service (AC-23) |
| R-5 | A named group is not delivered to a forked plugin | a forked DNS plugin that resolves no group | Each service plugin declares `ConfigReads` on `policy`; `source-access-resolver-external.ci` proves it forked |
| R-6 | A list on the plugin hub refuses Ze's own forked plugins | plugins fail to connect after a commit | The hub declares its own plugins' source always admitted (AC-16, A-4) |
| R-7 | A source list is mistaken for authentication; a UDP source can be forged | - | The guide says so; no authentication or TLS rule is relaxed (AC-21); AS112's documented anycast-source limitation stays documented |
| R-8 | A list that cannot be built leaves a service open, or stops ze | a service serving while its list was refused; a start that exits over one service's list | Fail closed per service: every list refusal this spec owns is produced by a walk the start scopes to the block holding the service's listener, so the block is dropped and the service is reported under `doctor-service-not-started` (AC-32); a dropped block keeps every hub surface down whatever the environment asks (AC-33); a refused reload keeps the running policy. A list rule kept only in a verifier would reach a required plugin's Stage 2 and stop ze, so none is kept there (AC-36) |
| R-9 | Behind a reverse proxy or a load balancer the source is the proxy's | every client shares one source | Known limitation: the check reads the transport source only and never a forwarded-for header |
| R-10 | A future service binds a socket without the `zt:listener` endpoint leaves and escapes the schema check, as TFTP, the image server and CoA do today | a client-facing service with no lists | Section 11 of `yang-config-design.md` states the rule for every inbound service; the check covers every `ze:listener` list with endpoint leaves |
| R-11 | The per-datagram lookup slows the DNS path with a large group | resolver latency with a long list | The policy is compiled once per commit into a prefix trie. Address width bounds lookup and it allocates nothing (`TestLookupAllocatesNothing`) |
| R-12 | A flood from a refused source floods the log | log volume | A refusal is counted, never logged at warn or above per connection |
| R-13 | A reload races an accept | a connection judged by a half-built policy | A policy is immutable and replaced by one atomic swap |
| R-14 | Refusing host bits breaks a configuration that loaded before, in the repository or on an operator's box | a config refused after upgrade | Only the resolver and AS112 carry a list before this work. The repository's carriers are corrected in the same work (A-16). An operator's existing resolver or AS112 config with a host-bits member is refused at commit and validate, and at start its block (`service/dns-resolver`, new; `service/as112`, today) is dropped: ze starts, that one service stays down, and the log line and `ze doctor` finding carry the refusal whose fix names the exact replacement member (AC-32). No conversion code is written: the code that converts one format change waits for a stable release (`ai/META-DECISIONS.md`, "Ze is pre-release") |
| R-21 | A dropped block is read as an absent one, so a flag or an environment variable starts the surface with no list | a web, REST, gRPC, MCP or SSH listener up after its block was reported dropped | The hub tests the dropped-block record for every surface, as it does today for the looking glass and gNMI (AC-33) |
| R-22 | A block removes too little (the lists only, leaving the listener open) or too much (another service's settings) | a CoA listener serving after its lists failed; managed client config lost after a hub list failure | The block is the one that holds the listener; the plugin hub and CoA use a block of named children so the `client` list and RADIUS authentication stay (AC-35); A-24 and A-25 are read first |
| R-23 | A WireGuard list that cannot be built stops ze from starting | a start refused naming `interface wireguard` | By design (row 2026-11-29: a WireGuard list is firewall configuration on an interface, both essential); the refusal is the strict error with the reference source's fix, and commit and `ze config validate` refuse the same list first |
| R-24 | Losing SSH at start leaves no way to reach the box's CLI, since `ze cli` reaches the daemon over SSH | `ze cli` cannot connect after a start that reported SSH dropped | The other services run (the web UI's CLI included where configured); the report names the fix (correct the block as `ze config validate` reports, then restart); the refusal can only arise from a file written outside a commit, since commit and validate refuse the same list. Running SSH without its list is the approximation row 2026-11-26 forbids |
| R-15 | Every `policy` commit now reaches seven more plugins | verify time of a routing-policy commit | Each reader rebuilds only when its own inputs changed; the build is linear in the list size |
| R-16 | The judge reads the 2026-10-12 YANG row as a departure (`uses` in place of `augment`) | the judge's verdict | The row is then a `departs` row presented to Thomas; the design does not change, because an augment would enumerate every gated service in one module |
| R-17 | The list rule is stated twice: once in the shared check, once in the order of the WireGuard table's terms | the two disagree on a source in both lists, or on an allow list that is explicitly nobody | Both read the prefixes from the one shared build, and one table-driven test feeds the same cases to the check and to the lowered table (`TestWireguardTableAgreesWithTheCheck`) |
| R-18 | A WireGuard list is accepted, or left off, where nothing enforces it: the interface on VPP with the firewall on the kernel, a firewall backend that cannot lower the table, a start-time exclusion that disables the lists while the interface comes up, the plugin not loaded | a peer from a denied source completes a handshake | At commit, reload and `ze config validate`: the data-plane verdict the plugin's declared feature feeds (AC-28), and the backend verifier run over the plugin's builder (A-21). At start: the plugin holds the boot, so an exclusion that touches `interface/wireguard` refuses the start with the commit verdict, never pruned (AC-31). Not loaded: an unloaded plugin verifies nothing, so this is closed by the nested root `interface/wireguard` selecting the plugin for every configuration with a WireGuard interface (A-19), and the wiring test runs with no `firewall` block to prove it. |
| R-19 | An operator's own firewall table accepts the WireGuard port, and the operator expects that to override the list | - | A drop in any base chain at a hook is final (the copp page, Consequences), so the list holds; the guide says the list and the operator's tables both apply |
| R-20 | The WireGuard table drops a roaming peer whose source changed | a peer that stops connecting after it moved network | Documented: a list on WireGuard fixes where peers may come from, which roaming peers do not satisfy; WireGuard has no list unless the operator writes one |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | An operator locked out of SSH or the web, or a service left open to a source the operator denied. A service with no list is untouched |
| How is it reverted? | Deleting the lists restores today's behaviour for a service; the code is reverted per phase, each service's conversion being its own commit |
| Who else touches this path? | `spec-tftp-server-uploads.md` (amended to use the shared lists), `spec-ssh-server-hardening.md` (per-source throttling on the same Accept path), `spec-dns-resolver-split-dns.md` (names `allow-from`), `spec-dataplane-seams-5-copp-non-tcp.md` (the kernel side, untouched) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Config file with `environment ssh allow-from` and `deny-from`, loaded by `ze start` | → | the listener wrapper of the shared check on the SSH listener | `test/plugin/source-access-ssh.ci` |
| Config with `policy address-group` and a list naming `@name`, through `ze config validate` | → | the `policy-address-group` reference source | `test/parse/source-access-unknown-group.ci` |
| A DNS query from a second loopback address to the resolver | → | the shared check asked from `(*resolver).admit` | `test/plugin/dns-resolver-acl-refused.ci` (existing, unchanged) and `test/plugin/dns-resolver-deny-from.ci` |
| The resolver run as an external process, with a list naming a group | → | the policy built in the forked process from the delivered `policy` section | `test/plugin/source-access-resolver-external.ci` |
| A commit that changes a group's members | → | the atomic policy swap | `test/reload/source-access-reload.ci` |
| A commit typed in an SSH editing session | → | the commit check in the editor | `test/plugin/source-access-commit-lockout.ci` |
| Config with `interface wireguard wg0 allow-from`, loaded by `ze start` | → | the firewall plugin for WireGuard, its builder and the firewall backend | `test/firewall/wireguard-source-access.ci` |
| Config with a WireGuard list on a data-plane mismatch, loaded by `ze start` | → | the plugin's `HoldsBoot` and the start-time exclusion's boot-holder refusal | `test/plugin/wireguard-source-access-start-refused.ci` |
| A file whose resolver list names no group, loaded by `ze start` | → | the reference walk, the new `service/dns-resolver` block, the `ExcludedBlocks` report | `test/plugin/source-access-start-unresolved.ci` |
| A file whose web list names no group, with `ze.web.listen` set, loaded by `ze start` | → | the hub's dropped-block gate on each surface | `test/plugin/source-access-start-env-listener-down.ci` |
| A file whose CoA list, or plugin hub list, names no group, loaded by `ze start` | → | the children-block registration of the RADIUS plugin and of the plugin hub | `test/plugin/source-access-start-coa-dropped.ci`, `test/plugin/source-access-start-hub-dropped.ci` |
| A file whose resolver allow list names a group holding explicit `none`, loaded by `ze start` | → | the resolver's scoped tree validator | `test/plugin/source-access-start-resolver-empty.ci` |

## Acceptance Criteria

Addresses in the examples: 127.0.0.1 and 127.0.0.2 are two loopback clients
(Linux answers all of 127.0.0.0/8 on `lo`), as the existing resolver test uses
them.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A service with neither `allow-from` nor `deny-from` | Every source is served exactly as before this work | Everything: the feature refuses nothing until a list is written |
| AC-2 | `allow-from [ 127.0.0.1 ]` on a service | A client from 127.0.0.1 is served; a client from 127.0.0.2 gets that service's refusal (inventory table) | Sources inside a member: the list names who may use the service |
| AC-3 | `deny-from [ 127.0.0.2 ]` and no `allow-from` | A client from 127.0.0.2 is refused; a client from 127.0.0.1 is served | Every source outside the deny members: with no allow list, everybody else is admitted |
| AC-4 | `allow-from [ 127.0.0.2 ]` and `deny-from [ 127.0.0.0/8 ]`, then reverse them, then put the same host in both | The host is served, refused, then refused. Repeat with IPv6, groups, inverted CIDRs, an allow /8 containing a deny /16 containing an allow /24, and both member orders. Require identical outcomes at the socket, WireGuard and lockout check. | A source with no matching entry follows the existing absent versus written allow rule. |
| AC-5 | `policy address-group noc { cidr [ 127.0.0.1 2001:db8::/32 ] }` and `allow-from [ @noc 192.0.2.0/24 ]` | Sources inside the group's members of either family and inside 192.0.2.0/24 are served; others refused | The union of the literal members and every referenced group's members |
| AC-6 | A list names `@missing` and no such group exists, alone and then beside `127.0.0.1` | Both commits and `ze config validate` are refused with a problem, a why and a fix naming `set policy address-group missing cidr <prefix>`; Tab after `@` in the editor offers the defined groups | None: an unknown name is refused whatever stands beside it, and never reads as an empty or an open list |
| AC-7 | A commit deletes a group a list still names | The commit is refused, naming the list that references it | A group no list names is deleted freely |
| AC-8 | `policy address-group standby { }` (defined, no member). First `deny-from [ @standby ]` alone, and `allow-from [ @standby ]` alone; then `deny-from [ @standby 127.0.0.2 ]`; then `set policy address-group standby cidr 127.0.0.3` committed with the list unchanged | The two lone uses are refused at commit and by `ze config validate`, naming the list and the group, why (a list holding only empty groups means nothing on its own) and the fix (add members to `standby`, or write `none` if nobody is intended). The mixed list is accepted: 127.0.0.2 is refused and 127.0.0.1 and 127.0.0.3 are served. After the group edit 127.0.0.3 is refused too, with no edit to the list and no listener rebind | A source in no real member of the deny list; a defined empty group contributes nothing (tenth ruling) |
| AC-9 | A member `10.0.0.1/24`; a member `10.0.0.1`; a member `banana` | The first is refused with the fix that replaces it by `10.0.0.0/24`; the second is accepted as 10.0.0.1/32 (an IPv6 host as /128); the third is refused as no address | Canonical prefixes and bare hosts |
| AC-10 | A service bound on `::` dual-stack, `allow-from [ 127.0.0.1 ]`, an IPv4 client from 127.0.0.1 | The client is served: its IPv4-mapped source is matched as IPv4 | IPv4 clients matched by IPv4 members on every service; an IPv6 member never matches an IPv4 source |
| AC-11 | Each TCP service (SSH, web, REST, gRPC, gNMI, MCP, looking glass, Prometheus exporter, plugin hub, BMP collector, image server) with `allow-from [ 127.0.0.1 ]` | From 127.0.0.1 the service answers as usual (the SSH banner, a TLS handshake, an HTTP response, a BMP session). From 127.0.0.2 the connection is closed before the service reads or writes one byte | Admitted sources reach authentication unchanged; the list replaces no login |
| AC-12 | The DNS resolver with `allow-from [ 127.0.0.1 ]`, `deny-from` unset; then `allow-from [ 127.0.0.0/8 ]`, `deny-from [ 127.0.0.2 ]` | A refused source is answered RCODE REFUSED over UDP and TCP and its question does not reach the upstream; an admitted source is resolved. `test/plugin/dns-resolver-acl-refused.ci` passes as written | Admitted LAN clients; REFUSED stays the answer (RFC 1035 Section 4.1.1) |
| AC-13 | An enabled resolver with no `allow-from`; with `allow-from [ none ]`; with `allow-from [ @quarantine ]`, `quarantine` holding `cidr [ none ]` | Each is refused at commit, reload, start (AC-36) and `ze config validate` by the resolver's own rule, with the fix naming `allow-from <LAN or subscriber prefix>`, as today for the first | None: the resolver's rule that it serves at least one address stays its own, beside the foundation's acceptance of `none` (a resolver that answers nobody is a configuration mistake the rule already names) |
| AC-14 | AS112 with no list; with `deny-from [ 0.0.0.0/0 ::/0 ]` | With no list every source is answered. With that deny list a remote source gets no reply (HTTP 403 on DoH) and `request as112 healthcheck` still succeeds | Loopback and the node's own anycast sources: the healthcheck must never be blocked |
| AC-15 | GeoDNS with `deny-from [ 127.0.0.2 ]` | 127.0.0.2 is answered RCODE REFUSED; 127.0.0.1 gets its geo answer | Every source outside the deny members |
| AC-16 | The plugin hub with `allow-from [ 192.0.2.0/24 ]` and an external plugin configured | Ze's own forked plugin connects and completes its handshake; a connection from another source outside the list is closed | Ze's own plugins: the daemon cannot be cut off from the processes it started |
| AC-17 | A running service with an established TCP connection from 127.0.0.2; a commit adds `deny-from [ 127.0.0.2 ]`, or removes 127.0.0.2 from a group the list names | A new connection from 127.0.0.2 is refused; the listener keeps its socket; the established connection stays up | Established connections: the list judges a connection when it arrives |
| AC-18 | L2TP with `allow-from [ 127.0.0.1 ]`; TFTP with the same; the RADIUS dynamic-authorisation listener with `deny-from` naming one configured RADIUS server and `allow-from` naming an address that is no configured server | L2TP: a tunnel-opening datagram from 127.0.0.1 opens a tunnel and one from 127.0.0.2 gets no reply. TFTP: a request from an admitted source is served and one from a refused source is answered ERROR 2. CoA: a request from a configured server the lists admit is answered; the denied server's request is discarded, and so is a request from the allowed address that is no configured server | L2TP: a tunnel already established. CoA: only a configured server that the lists admit (RFC 5176 Section 6.1: an operator list narrows, never widens) |
| AC-19 | An SSH editing session from 127.0.0.1 commits `environment ssh allow-from [ 192.0.2.1 ]` | The commit is refused: the problem names the session's own address and the service, the why says the session could not reconnect, the fix names adding the address or using a confirmed commit. The same change as a confirmed commit is accepted. Repeat over web, REST, gRPC, gNMI and remote command bridges, including group-only edits. Missing or malformed remote identity never bypasses the guard. Refuse unsafe changes on paths lacking confirmation. A verified local console may commit | A commit that keeps the committing source admitted; a confirmed commit, because it rolls back by itself |
| AC-20 | A management surface whose `enabled` leaf is unset and whose listener is started from its environment variable, with `allow-from [ 127.0.0.1 ]` in the config | That listener serves 127.0.0.1 and closes a connection from 127.0.0.2 | None: every listener of a service applies the lists the config writes for it |
| AC-21 | A non-loopback management listener that lacks authentication, plus `allow-from [ 192.0.2.0/24 ]` | `ze config validate` reports the same exposure breach, in the same words, as for the same configuration with the list removed; a loopback address of that surface still serves a source the list admits | None: a list relaxes no authentication or TLS rule |
| AC-22 | Any `ze:listener` list with endpoint leaves whose container lacks `allow-from` or `deny-from` | The schema check fails naming that service; with every in-scope service converted it passes | WireGuard's `ze:listener` list, which holds no address Ze binds: its lists come from the firewall plugin's augment (AC-29), not from this check |
| AC-23 | The tree after the work | Each of the resolver, AS112 and the RADIUS dynamic-authorisation listener reaches its decision through the shared check, and the status answers of the resolver and AS112 print `deny-from` beside `allow-from`; the resolver's `parseAllowFrom`, AS112's `allowed` matcher path and the CoA address loop are gone | `dnsserver.Matcher`, which GeoDNS uses for labels and the RFC 7871 scope |
| AC-24 | A refused connection or datagram on any service | A counter for that service and reason (denied, not allowed) increases by one, and the refusal writes a debug line at most | Admitted traffic is not counted as refused |
| AC-25 | The resolver run as an external process with `allow-from [ @lan ]` | It admits and refuses exactly as it does in process | The same sources |
| AC-26 | `interface wireguard wg0 { listen-port 51820; allow-from [ @noc 192.0.2.0/24 ]; deny-from [ 192.0.2.66 ] }` on the kernel firewall backend | `show firewall ruleset` shows the reserved table: an input chain with policy accept and, for UDP to port 51820, a counted drop from the denied set, an accept from the allowed set, then a counted drop of the rest; the sets hold disjoint winning regions per family. A WireGuard interface with no list has no term, and with no list on any interface the table is absent | Refuse an absent or zero port at all four gates when either list is present. Without lists preserve optional ports. With a fixed port, deny nobody emits no denied-source drop and allow nobody emits only the final drop when deny is absent |
| AC-27 | The same configuration with a peer at 192.0.2.10, a second host at 192.0.2.66 and a third at 203.0.113.5, in the kernel (QEMU) | The peer at 192.0.2.10 completes a handshake and passes traffic. Handshake initiations from 192.0.2.66 and from 203.0.113.5 are dropped and each increases its term's counter, including when the denied host was exchanging packets before the list was committed | Peers from an allowed source that is in no deny member |
| AC-28 | A WireGuard list while `interface backend` and `firewall backend` name different planes, or on a firewall backend whose verifier cannot lower the table | The commit, the reload, `ze config validate` and the daemon start are refused with the same message, naming the list, why no backend can enforce it there, and the fix (delete the list, or select the matching backend); the start case included where the configuration holds no `firewall` block and writes no `firewall backend` | A WireGuard list on a backend that lowers it exactly |
| AC-29 | A build or schema without the firewall plugin for WireGuard | `interface wireguard <name>` offers no `allow-from` and no `deny-from`: writing one is refused as an unknown leaf, and the schema with the plugin linked offers both | None: the leaves exist only where the firewall can enforce them |
| AC-30 | A commit removes the last list from every WireGuard interface, or the daemon stops | The reserved table is removed from the kernel, and the `wireguard-source-access-table` doctor check reports nothing; while a list is configured and the table is missing from the kernel, that check names the missing part and its fix under `doctor-wireguard-access-missing` | The operator's own tables and every other producer's table |
| AC-32 | `ze start` on a file (written outside a commit) holding `environment ssh` with a server on 127.0.0.1 and `service dns-resolver { enabled true; allow-from [ @missing ]; }` with no group `missing`; repeat with `allow-from [ 127.0.0.5/8 ]`, `allow-from [ banana ]` and `allow-from [ "bad address" ]` in separate files | ze starts and stays running; the SSH server answers 127.0.0.1 with its banner; the resolver answers nothing on its port. The log holds one error line under `doctor-service-not-started` naming `service dns-resolver`, why (ze never starts a service on an approximation of its configuration) and the fix (correct it as `ze config validate <file>` reports, then restart), with the reference source's refusal and its own fix (`set policy address-group missing cidr <prefix>`; for the second file, the replacement member `127.0.0.0/8`, and for the other two, replace the malformed token with a valid prefix) as the cause; `ze doctor` reports one finding under the same code with the same fix; the file on disk still holds the block | Every other service of the file (SSH here): one service's list never stops ze or another service |
| AC-33 | The file of AC-32 with `environment web { allow-from [ @missing ]; }` in place of the resolver, started with `ze.web.listen` set to a free 127.0.0.1 port; then `environment api-server rest { allow-from [ @missing ]; }` started with `ze.api-server.rest.enabled` | Nothing listens on the web port, nor on the REST port; each is reported under `doctor-service-not-started` naming its block; SSH answers with its banner | None of the dropped surface: a dropped block never comes back from a flag or an environment variable, so no listener serves without the lists the config writes |
| AC-35 | `ze start` on a file whose `l2tp auth radius` holds `coa-port 3799` and `allow-from [ @missing ]`, with an L2TP listener; then a file whose `bus hub` holds a `server` entry, a `client` entry and `allow-from [ @missing ]`, with one external plugin configured | First file: L2TP opens a tunnel from 127.0.0.1 and nothing listens on UDP 3799; the report names the RADIUS dynamic-authorisation block. Second file: the configured hub listener does not listen, the external plugin completes its handshake over the automatic local transport, and the `client` entry still fetches its config; the report names `bus hub` | L2TP with RADIUS authentication and accounting; Ze's own forked plugins and the hub's `client` list: only the endpoint the failed lists guard stays down |
| AC-36 | `ze start` on a file holding `policy address-group quarantine { cidr [ none ]; }` and `service dns-resolver { enabled true; allow-from [ @quarantine ]; }`, beside SSH (the reference check accepts the list; only the resolver's own rule refuses it) | ze starts; SSH answers; the resolver is not started and is reported under `doctor-service-not-started` with AC-13's refusal and fix as the cause; the same file is refused by `ze config validate` with that refusal | Every other service: the resolver's own rule is judged where start can drop its block, never only in a verifier the start does not run |
| AC-37 | `allow-from [ none ]` on the looking glass; `deny-from [ none ]` on SSH; `allow-from [ none 127.0.0.1 ]` on SSH | The looking glass closes a connection from 127.0.0.1 and from 127.0.0.2 before any byte. SSH with `deny-from [ none ]` is accepted at commit and answers 127.0.0.1 and 127.0.0.2 with its banner. `[ none 127.0.0.1 ]` is refused at commit: `none` stands alone, and the fix deletes `none` or the other members | Only the always-admitted set of a service that declares one: explicit nobody is honoured on either list (sixth ruling) |
| AC-38 | `policy address-group quarantine { cidr [ none ]; }`; `deny-from [ @quarantine ]` on SSH; `allow-from [ @quarantine 127.0.0.1 ]` on the looking glass | Both commits are accepted. SSH denies nobody (127.0.0.1 and 127.0.0.2 get the banner). The looking glass serves 127.0.0.1 and closes 127.0.0.2: the group saying nobody contributes no member, and the real member matches | Every source on the deny case; the real members on the mixed allow case (seventh ruling; the mixed reading is the foundation's) |
| AC-31 | With the WireGuard firewall plugin linked, `ze start` on a configuration whose start-time data-plane exclusion would disable any node under `interface wireguard` (`interface backend vpp`, no `firewall` block, a list on `wg0`) | The start is refused with the exact message the commit of the same configuration prints (AC-28), naming the list, why and the fix; the plugin's registration carries `HoldsBoot` and its nested root `interface/wireguard` | The same configuration without any WireGuard list: the plugin's feature is not in use, and a mismatch of another feature under another root still leaves that feature off while ze starts (core-design row 2026-11-26) |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Restricts SSH to the NOC and bans one host | config → hub → SSH listener wrapper → Accept | `test/plugin/source-access-ssh.ci` |
| 2 | Defines the NOC range once and names it from SSH, the web and the resolver | `policy address-group` → reference check → each service's policy | `test/plugin/source-access-address-group.ci` |
| 3 | Edits the group; every service that names it follows without a restart | commit → config delivery → atomic swap | `test/reload/source-access-reload.ci` |
| 4 | Types a group name that does not exist | reference source → commit refusal with the fix | `test/parse/source-access-unknown-group.ci` |
| 5 | Almost locks himself out of SSH | editor commit → shared check on the session's source → refusal; confirmed commit accepted | `test/plugin/source-access-commit-lockout.ci` |
| 6 | Keeps a LAN resolver closed to one compromised host | `deny-from` → `admit` → REFUSED | `test/plugin/dns-resolver-deny-from.ci` |
| 7 | Limits a WireGuard port to the NOC without writing a firewall table | `interface wireguard allow-from` → firewall plugin → reserved table → kernel | `test/firewall/wireguard-source-access.ci` and the kernel test of AC-27 |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestPolicyAbsentAllowAdmitsEverybody` (`internal/core/sourceaccess`) | AC-1, AC-3 | |
| `TestPolicyLongestMatchAndDenyTies` | AC-4, both orders of specificity, ties and comparison with WireGuard regions | |
| `TestPolicyExplicitNobodyAllowAdmitsOnlyAlwaysAdmitted`, `TestPolicyExplicitNobodyDenyDeniesNobody` | AC-37, AC-38: the build takes "not written" and "written, explicitly nobody" as two distinct inputs and never confuses them | |
| `TestBuildEmptyGroupBesideMembersContributesNothing` | AC-8: a mixed list whose group resolved to no member admits and refuses exactly as its real members do | |
| `TestPolicyUnmapsIPv4Mapped`, `TestPolicyFamiliesNeverCross` | AC-10 | |
| `TestBuildMixedMembersAndGroups` | AC-5: a policy built from literal members and two groups resolved through the shared definition lookup admits their union. The member rule, the unknown-group refusal and the sibling-value judgement of `none` and empty groups are (a)'s tests; AC-6, AC-8's refusals, AC-9 and AC-37's refusal are observed here through the service lists by the `test/parse/` files | |
| `TestAlwaysAdmittedBeatsDeny` | AC-14, AC-16 | |
| `TestComposeIsIntersection` | the resolver reload window and the CoA base set (AC-18) | |
| `TestListenerClosesRefusedAndReturnsNext`, `TestListenerRefusesUnreadableSource`, `TestListenerSwapsPolicyWithoutRebind` | AC-11, AC-17 | |
| `TestLookupAllocatesNothing` | R-11 | |
| `TestRefusalCountedByReason` | AC-24 | |
| `TestEveryListenerServiceCarriesSourceAccess` (`internal/component/config`) | AC-22 | |
| `TestResolverRequiresAnAllowedAddress` (`internal/plugins/dnsresolver`) | AC-13, including a group holding explicit `none` | |
| `TestAS112OnBoxAlwaysAdmitted` (`internal/plugins/as112`) | AC-14 | |
| `TestCoAOperatorListOnlyNarrows` (`internal/component/l2tp/plugins/authradius`) | AC-18 | |
| `TestCommitRefusesOwnSource`, `TestConfirmedCommitAcceptsOwnSource`, `TestVerifiedLocalConsoleMayCommitWithoutRemoteAddress`, `TestRemoteCommitMissingIdentityRequiresConfirmation` (`internal/component/cli`) | AC-19 | |
| `TestWireguardTableTermsAndSets`, `TestWireguardNoListNoTable`, `TestWireguardSourceListRequiresPortAtEveryGate`, `TestWireguardSourceListNone` (`internal/component/firewall/plugins/wireguard`) | AC-26 | |
| `TestWireguardTableAgreesWithTheCheck` | R-17: one table of cases judged by the shared check and by the lowered terms | |
| `TestWireguardLeavesComeWithThePlugin` | AC-29: the schema offers the leaves only with the plugin's module | |
| `TestWireguardPluginHoldsBoot` (`internal/component/firewall/plugins/wireguard`) | AC-31: the registration declares `HoldsBoot`, the nested root `interface/wireguard`, and a predicate data-plane feature whose `DisablePaths` are the two leaves | |
| `TestStartDropsBlockOfUnresolvableList` (`internal/component/config`) | AC-32: start mode over a tree whose resolver list names no group, and one whose member has host bits, returns the tree without `service/dns-resolver`, one `ExcludedBlock` carrying the reference refusal, and no error; the same tree through `LoadConfig` returns the strict error | |
| `TestChildrenBlockRemovesItsChildrenOnly` (`internal/component/config`) | AC-35: a failure under any named child of a children block removes every named child and leaves the container's other children (`client`, the RADIUS authentication leaves) | |
| `TestEveryServiceListSitsUnderABlockHoldingItsListener` (`internal/component/config`) | AC-32, R-22: for every schema node that uses the `source-access` grouping, outside WireGuard's firewall augment, a registered block covers the lists' container, derived from the schema and the block registry; where that container holds a `ze:listener` list the block covers it too. TFTP, the image server and CoA bind from leaves no extension marks, so their listener half is proven by their start `.ci` (AC-35 for CoA) and by `source-access-start-unresolved.ci` run over each, never by a list of their bind leaves | |
| `TestDroppedBlockKeepsSurfaceDown` (`cmd/ze/hub`) | AC-33: for each surface with an environment or flag start (SSH ephemeral, web, REST, gRPC, MCP), a dropped block answers no listener whatever the environment holds | |
| `TestResolverNeedsAnAddressIsScoped` (`internal/plugins/dnsresolver`) | AC-36: the rule is a scoped tree validator on `service/dns-resolver` | |
| `TestStartRefusesWireguardListExclusion` (`internal/component/config`) | AC-31: with the plugin's registration present, the start-time exclusion of a WireGuard list returns the commit verdict's error; with no list, a mismatch under another root is left off and the start goes on | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| IPv4 prefix length of a member | 0-32 | 32 | N/A | 33 |
| IPv6 prefix length of a member | 0-128 | 128 | N/A | 129 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `source-access-ssh` | `test/plugin/source-access-ssh.ci` | SSH admits 127.0.0.1 with its banner and closes 127.0.0.2 before the banner | |
| `source-access-web`, `-rest`, `-grpc`, `-gnmi`, `-mcp`, `-looking-glass`, `-prometheus`, `-plugin-hub`, `-bmp`, `-image-server` | `test/plugin/source-access-<service>.ci`, one file each | The same pair of clients against each TCP service (AC-11, AC-16) | |
| `source-access-geodns`, `-l2tp`, `-tftp`, `-radius-coa` | `test/plugin/source-access-<service>.ci`, one file each | AC-15, AC-18 | |
| `dns-resolver-acl-refused` | `test/plugin/dns-resolver-acl-refused.ci` (existing, unchanged) | REFUSED to a source outside `allow-from` | |
| `dns-resolver-deny-from` | `test/plugin/dns-resolver-deny-from.ci` | AC-12, second case | |
| `as112-deny-from` | `test/plugin/as112-deny-from.ci` | AC-14 | |
| `source-access-address-group` | `test/plugin/source-access-address-group.ci` | One group named from two services (AC-5) | |
| `source-access-resolver-external` | `test/plugin/source-access-resolver-external.ci` | AC-25 | |
| `source-access-dual-stack` | `test/plugin/source-access-dual-stack.ci` | AC-10 | |
| `source-access-env-listener` | `test/plugin/source-access-env-listener.ci` | AC-20 | |
| `source-access-exposure-unchanged` | `test/parse/source-access-exposure-unchanged.ci` | AC-21 | |
| `source-access-unknown-group`, `source-access-host-bits`, `source-access-group-in-use`, `source-access-only-empty-groups`, `source-access-none-beside-member` | `test/parse/`, one file each | AC-6, AC-9, AC-7, AC-8 (the lone empty group on each list), AC-37 (the refusal) | |
| `source-access-empty-group-beside-members` | `test/parse/source-access-empty-group-beside-members.ci` | Wiring with a real service leaf. Validate `deny-from [ @standby 10.0.0.0/8 ]` successfully, then refuse `deny-from [ @standby ]` for the same empty definition. | |
| `source-access-empty-group-beside-member`, `source-access-none` | `test/plugin/`, one file each | AC-8 (the mixed list, then the group edit), AC-37 and AC-38 (explicit nobody alone and through a group, on each list) | |
| `source-access-reload` | `test/reload/source-access-reload.ci` | AC-17 | |
| `source-access-commit-lockout` | `test/plugin/source-access-commit-lockout.ci` | AC-19, run the ingress matrix and validate rollback, group-only changes and missing identity | |
| Interop: `dns-resolver-dhcp-lan` | `test/interop/scenarios/dns-resolver-dhcp-lan` (existing scenario, its `ze.conf` converted to `allow-from [ @lan ]`) | A real DHCP client's resolver queries are admitted through a named group; the scenario goes red with the group emptied | |

| `wireguard-source-access` | `test/firewall/wireguard-source-access.ci` | AC-26, AC-30: the table an operator sees for a WireGuard list, and its removal | |
| `wireguard-source-access-backend-mismatch` | `test/parse/wireguard-source-access-backend-mismatch.ci` | AC-28, through `ze config validate` | |
| `wireguard-source-access-start-refused` | `test/plugin/wireguard-source-access-start-refused.ci` | AC-28 and AC-31 at start: `ze start` with `interface backend vpp`, no `firewall` block and a list on `wg0` is refused with the commit's message | |
| `source-access-start-unresolved` | `test/plugin/source-access-start-unresolved.ci` | AC-32: ze starts, SSH answers, the resolver is down, one log line and one `ze doctor` finding under `doctor-service-not-started` | |
| `source-access-start-env-listener-down` | `test/plugin/source-access-start-env-listener-down.ci` | AC-33 | |
| `source-access-start-coa-dropped`, `source-access-start-hub-dropped` | `test/plugin/`, one file each | AC-35 | |
| `source-access-start-resolver-empty` | `test/plugin/source-access-start-resolver-empty.ci` | AC-36 | |
| Kernel proof: `TestWireguardSourceAccessDropsInKernel` | the firewall plugin's Linux integration test, run by `./le test integration firewall` and inside `./le test qemu all` | AC-27: a real WireGuard device, three sources, counters read back | |

The socket check owes no kernel proof: it programs nothing in the kernel. The
WireGuard table owes the kernel proof above, and a VPP `.ci` once A-21 is
settled.

## Subsystems changed
- `internal/core/sourceaccess` - new core leaf: the one source check (the policy built from the per-list values each owner resolves through spec (a)'s resolution over the delivered policy section, "not written" kept distinct from "written, explicitly nobody"; its lookup, composition of policies, the `net.Listener` wrapper, the decision counts); it imports no component, parses no member and resolves no group itself
- `internal/component/policy/yang` - define `source-access` with two leaf-lists of type `address-member`.
- `internal/component/config` - the schema check over the listener registry; the management surfaces' config extraction carries the list members to the hub; the service-block registration gains the children-block form (a block made of named children of one container), and the check that every service list sits under a block holding its listener
- `internal/core/dnsserver` - the matcher's documentation (it stops being an access list; GeoDNS keeps it for labels) and the DoH refusal comment
- `internal/plugins/dnsresolver` - `allow-from` moves to the shared grouping and gains `deny-from`; the private parser and the matcher used as an access list go; registers the service block `service/dns-resolver`, and its "needs one allowed address" rule becomes a scoped tree validator on it
- `internal/plugins/as112` - the same replacement; the on-box sources become its declared always-admitted set
- `internal/plugins/geodns` - gains the lists, checked in its answer function
- `internal/plugins/tftpserver` - gains the lists, checked per request; registers the service block `service/tftp-server`
- `internal/plugins/imageserver` - gains the lists, checked at Accept; registers the service block `service/image-server`
- `internal/component/ssh` - gains the lists, checked at Accept
- `internal/component/web` - gains the lists, checked at Accept before TLS
- `internal/component/api/rest` - gains the lists, checked at Accept
- `internal/component/api/grpc` - gains the lists, checked at Accept
- `internal/component/gnmi` - gains the lists, checked at Accept
- `internal/component/mcp` - gains the lists in its YANG
- `internal/component/lg` - gains the lists, checked at Accept before TLS
- `internal/component/telemetry/exporter` - gains the lists, checked at Accept; registers the service block `telemetry/prometheus`
- `internal/component/plugin/ipc` - the plugin hub gains the lists, checked at Accept, with its own forked plugins always admitted; registers the children block `bus/hub` (`server`, `allow-from`, `deny-from`)
- `internal/component/l2tp` - the L2TP listener gains the lists (the datagram that opens a tunnel); the RADIUS dynamic-authorisation listener gains them and its exact-address filter becomes a policy of the shared check; the RADIUS plugin registers the children block `l2tp/auth/radius` (`coa-port`, `coa-require-message-authenticator`, `allow-from`, `deny-from`)
- `internal/component/bgp/plugins/bmp` - the BMP collector gains the lists, checked at Accept; registers the service block `environment/bmp`
- `cmd/ze/hub` - the MCP listener wraps at Accept; the hub hands each management surface its policy at start and swaps it on reload; every surface with a flag or environment start (SSH, its ephemeral listener included, web, REST, gRPC, MCP) stays down when its block was dropped, as the looking glass and gNMI do
- `internal/component/cli` - the commit refuses a candidate whose lists would refuse the committing session's own source
- `internal/component/firewall/plugins/wireguard` - new firewall plugin: the augment that gives each WireGuard interface the lists, and the producer that lowers them into a reserved firewall table

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | The `source-access` grouping in `ze-policy-conf.yang`; one `uses` in each in-scope service's `-conf` module; the firewall plugin's own module, which augments the WireGuard interface list with the same grouping. `list address-group` is spec (a)'s |
| YANG validation constraints | Yes | Both leaf-lists take spec (a)'s shared member type, which accepts any token for validation by the `policy-address-group` reference; no constraint or reference is declared on the leaves themselves |
| YANG custom validators | No | The reference source and the shared build carry the rules; no `ze:validate` is added |
| CLI commands/flags | No | No command is added |
| CLI grammar (keyword before value) | N-A | No command is added |
| Editor autocomplete | Yes | `@name` completion from the reference source |
| Functional test for new RPC/API | N-A | No RPC is added; the config surface is proven by the `.ci` files of the test plan |
| Pipe completeness | N-A | No command is added |
| Env var registration | No | No env var: the lists are configuration only |
| Doctor check for runtime dependencies | Yes | The socket check adds no runtime dependency. The WireGuard table depends on the kernel holding it: the firewall plugin for WireGuard registers the check `wireguard-source-access-table`, which reads the tables back through the firewall backend as `copp-input-chain` does |
| Doctor code per problem class | Yes | A service left down at start because its lists could not be built: `doctor-service-not-started`, the existing code, through the existing record (`cmd/ze/hub/service_not_started.go`), at start, for the block the config load dropped; the record carries no code of its own, so `reportServiceNotStarted` logs it under the code the runtime doctor check reports (AC-32, AC-33, AC-35, AC-36). A WireGuard list that cannot be built refuses the start with the strict error, so it raises no doctor code. `doctor-wireguard-access-missing` for a configured WireGuard list whose table, chain, term or set the kernel does not hold, at runtime. List refusals at commit and validate are `opererr` errors with their fix |
| Prometheus counters/metrics | Yes | Refused connections and datagrams by service and reason (AC-24); the resolver's and AS112's existing refusal counters stay |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP family work |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | a new `features/` entry for service source access lists, its level read from `./le feature report` |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`; `docs/architecture/config/yang-config-design.md` section 11 |
| 3 | CLI command added/changed? | No | - |
| 4 | API/RPC added/changed? | No | - |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md` rows of the DNS, PXE and BMP plugins (the lists, `ConfigReads` on `policy`) |
| 6 | Has a user guide page? | Yes | a new `docs/guide/source-access-lists.md`; `docs/guide/dns-resolver.md`, `docs/guide/as112.md`, `docs/guide/authentication.md` (a list is not authentication), `docs/guide/firewall.md` and the WireGuard section of the interfaces guide (the lists on a WireGuard interface and the table they produce), and the guide page of each other in-scope service; `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` gains the new producer and its reserved table |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | No | - |
| 9 | RFC behavior implemented, changed, or newly proven? | No | The REFUSED and CoA discard behaviours are preserved, not changed |
| 10 | Test infrastructure changed? | No | - |
| 11 | Affects daemon comparison? | Yes | `website/compare/nos.md` (per-service access lists) and `docs/guide/migrating-from-vyos.md` (service `allow-from` rows; the `address-group` and `network-group` rows keep their firewall mapping until the firewall consumer spec of (a) changes them) |
| 12 | Internal architecture changed? | Yes | `docs/architecture/dns/lan-resolver.md`, `docs/architecture/dns/as112.md`, `docs/architecture/dns/server-harness.md` (the matcher is no longer an access list); `ai/digests/dns-services.md` |
| 13 | Route metadata keys added/changed? | No | - |
| 14 | Prometheus counters added/changed? | Yes | `docs/guide/monitoring.md` |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | The `ConfigReads` of seven registrations change; the generated inventories are refreshed |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | found per phase with `./le doc check all` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | the resolver and AS112 examples gain a `deny-from` and a group example |

## Design presentation

### What changes

Every client-facing service whose socket Ze holds gets two leaf-lists in its own
configuration: `allow-from` and `deny-from`. A member is a prefix, a host
address, the lone word `none` (nobody), or `@name`, the name of an address
group defined once under `policy` (the group and its rules come from
`spec-policy-address-group.md`, on which this spec depends). A group defined
with no member yet can stand beside real members and be filled later; a list
naming only empty groups, or a name that does not exist, is refused at commit.
When a TCP connection or a UDP datagram arrives, the service looks at its source
address and asks one shared check. The longest matching prefix wins. Equal
matches deny access. An unmatched address passes only if `allow-from` is absent.
A refused TCP connection is closed before the service says anything; a refused
DNS, TFTP, L2TP or RADIUS request gets the refusal that protocol already has.
The resolver's and AS112's `allow-from` keep their name and place, so no
existing configuration changes. For these services nothing is programmed in the
kernel.

When ze starts from a file whose list cannot be built (a group that does not
exist, a member with host bits, a list naming only empty groups, a resolver
list that admits nobody), only that
service stays down: ze and every other service run, and the log and
`ze doctor` report it under `doctor-service-not-started` with the fix. A flag
or an environment variable never brings such a service back without its list.
Commit and `ze config validate` refuse the same list first, so this happens
only for a file written outside a commit or carried across an upgrade.

WireGuard is the one service whose socket the kernel holds. It carries the same
two lists, written on the WireGuard interface, and the firewall enforces them:
a firewall plugin gives the interface its leaves and turns them into one
firewall table that drops, for that interface's UDP port only, what the lists
refuse. It is a short way to write a firewall rule for WireGuard, and it exists
only where the firewall does. The operator's own firewall tables and copp are
untouched.

### Before and after

1. SSH. Before: `environment { ssh { enabled true; server main { ip 0.0.0.0; port 22; } } }` admits a connection from any source to the login prompt. After: with `policy { address-group noc { cidr [ 198.51.100.0/24 2001:db8:100::/48 ]; } }` and `environment { ssh { enabled true; allow-from [ @noc 192.0.2.0/24 ]; deny-from [ 192.0.2.66 ]; server main { ip 0.0.0.0; port 22; } } }`, a connection from 198.51.100.7 or 192.0.2.10 reaches the login prompt, a connection from 192.0.2.66 is closed with no banner (denied), and a connection from 203.0.113.5 is closed with no banner (not allowed).
2. DNS resolver. Before: `service { dns-resolver { allow-from [ 192.168.1.0/24 ]; } }` answers that LAN and REFUSED to others; one bad host inside the LAN cannot be excluded. After: the same line still works, and `deny-from [ 192.168.1.66 ];` beside it answers that host REFUSED.
3. A name that does not exist. After: `set environment ssh allow-from @nco` followed by `commit` is refused: "environment ssh allow-from names the address group nco, which is not defined. A list that names an unknown group cannot be checked. Fix: set policy address-group nco cidr <prefix>, or delete environment ssh allow-from @nco".
9. A group kept ready. After: `policy { address-group standby { } }` and `environment { ssh { deny-from [ @standby 203.0.113.0/24 ]; } }` commit, and SSH refuses 203.0.113.0/24 only. When an incident needs it, `set policy address-group standby cidr 198.51.100.66` and `commit` make SSH refuse that host too; the SSH list is never edited. `deny-from [ @standby ]` alone is refused at commit: "environment ssh deny-from names only address groups that hold no member, so it means nothing on its own. Fix: add members to policy address-group standby, or write deny-from none if nobody is intended".
10. Nobody, on purpose. After: `deny-from [ none ]` is accepted as a placeholder that denies nobody; `allow-from [ none ]` on the looking glass admits nobody; `policy { address-group quarantine { cidr [ none ]; } }` named alone works the same way, and beside real members contributes nothing.
4. A prefix with host bits. Before: the resolver accepted `allow-from 192.168.1.5/24` and silently used 192.168.1.0/24. After: it is refused with the fix `delete ... allow-from 192.168.1.5/24`, then `set ... allow-from 192.168.1.0/24`, as a firewall address is.
5. Lock-out. After: an operator logged in over SSH from 198.51.100.7 who commits `allow-from [ 192.0.2.1 ]` on SSH is refused: "this commit would refuse your own address 198.51.100.7 on ssh, so this session could not reconnect. Fix: add 198.51.100.7 to environment ssh allow-from, or use a confirmed commit to try the change with an automatic rollback".
6. Editing a group. After: adding a prefix to `policy address-group noc` and committing changes who SSH, the web and the resolver admit at once; no listener restarts and established sessions stay up.
7. WireGuard. Before: limiting who may reach a WireGuard port means writing a firewall table, a chain, a term and, for a named list, a set in that table. After: `interface { wireguard wg0 { listen-port 51820; allow-from [ @noc ]; deny-from [ 198.51.100.66 ]; } }` is enough. `show firewall ruleset` then shows one table Ze owns with three terms for UDP port 51820: drop from the denied set, accept from the allowed set, drop the rest. A handshake from 198.51.100.7 succeeds; one from 198.51.100.66 or from 203.0.113.5 is dropped and counted. With `interface backend vpp` and `firewall backend kernel`, the commit is refused, because no backend could enforce the list there, and `ze start` on a file that holds that configuration is refused with the same message rather than starting with the WireGuard port unfiltered.
8. A list that cannot be built at start. Before: the resolver had no service block, so a refusal the start walk finds under `service dns-resolver` ends the start, and its "needs one allowed address" rule lives only in the resolver's own verification, which the config load at start does not run. After: `ze start` on a file with `service { dns-resolver { enabled true; allow-from [ @lan ]; } }` and no group `lan` starts ze; SSH, the web UI and every other service answer; the resolver does not, and the terminal, the log and `ze doctor` say: "The DNS resolver cannot start: `service dns-resolver` cannot be served as written. ze never starts a service on an approximation of its configuration. Fix: Correct `service dns-resolver` as `ze config validate <file>` reports, then restart ze", with the unknown-group refusal and its fix as the cause. The same with `environment web` and `ze.web.listen` set: no web server starts on that address.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| One kernel table for every service, through the firewall producer registry, as an extension of the control-plane-protection plugin | Thomas ruled it out for services with a Ze socket: "it is not a firewall, it is when there is a UDP/TCP connection to look at the source IP of the packet and use it against the list" (2026-12-11). The research had also found that a kernel drop turns the resolver's REFUSED and DoH's 403 into silence, that the producer registry is unreachable from a forked plugin, and that a table derived from the config tree misses default endpoints, port 0, the DoT and DoH ports, env-started listeners and `listen-interface` services |
| WireGuard left out, filtered only by firewall rules the operator writes | Thomas ruled it in: "wireguard should allow this rule and merge it with the firewall" (2026-12-11) |
| The WireGuard lists as a `wireguard` block of the control-plane-protection plugin | The ruling names the firewall; copp is opt-in under its own root, so a list written on the interface would be enforced only when another block exists; and a list is not control-plane protection |
| The WireGuard leaves defined by the interface module, with the interface plugin registering the table | The leaves would exist in a build without the firewall, which the ruling forbids, and the interface plugin would depend on the firewall |
| The lists inside `grouping listener`, one pair per listener entry | Every `zt:listener` service would inherit them with no YANG edit, but the resolver's and AS112's `allow-from` would move from the service to each listener (every carrier of the census rewritten), AS112's DoT and DoH ports and the three `listen-interface` services have no listener entry to carry them, and Thomas asked for a list per service |
| A named list that is a firewall table's set | A set is one table's kernel object of one family; using a table as a holder for service data makes the enforcement look like a firewall, which the ruling excludes, and a runtime-filled set cannot be read by a service |
| Reusing `policy prefix-list` | Its entries are route matches (`ge` and `le` bounds, exact length by default), so a host source would not match a covering entry, and the list exists only in a `ze_bgp` build |
| A separate leaf for group names (`allow-group`) beside the prefix leaf | Four leaves per service where two suffice; `@name` inside the address list is the spelling the firewall already taught |
| Every source on loopback always admitted | It would make a list untestable on loopback, where the functional tests run two clients, and would hide a rule the operator did not write; only the two services that need it declare always-admitted sources |
| Keeping each service's own parser behind a shared interface | Layering: two parsers for one leaf. The private copies are deleted |
| A code of its own for a service whose lists cannot be built (`doctor-source-access-not-served`, the earlier revision) | Every dropped block is already reported with its cause under `doctor-service-not-started`; a second code would have the config loader classify one feature's causes, and the hub's report logs only two codes today, so the line and the finding could disagree |
| A CoA list failure dropping the whole L2TP subsystem, under the `l2tp` block that already covers it | Row 2026-11-26 forbids "Taking down the endpoints of a service that can be served because one endpoint cannot" |
| A block on the list leaves alone, for the plugin hub and CoA | Removing only the lists leaves the listener serving with none, which is the approximation the same row forbids |
| Moving the CoA settings into a container of their own (`coa-port` into a new node) so a plain fixed block covers them | Renames two leaves with about thirty carriers, RFC 5176 tests and interop scenarios among them, to reach what one registration form gives |
| Leaving a list failure to the service plugin's own verify at Stage 2 | A plugin the config names is required at boot (`startup_optional.go`), so its refusal stops ze |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Overlapping lists | Longest prefix wins. Deny resolves a tie. | Decided 2026-12-12, decisions 4 and 4a |
| C-3 | A candidate excludes the committing session | Require confirmed commit and automatic rollback. | Decided 2026-12-12, decision 5 |
The former C-2 (where a named list lives) and C-4 (whether a firewall term may
name a group) were settled by Thomas's rulings of 2026-12-11
(`plan/records/ruling-policy-address-group-everywhere.md`) and moved to spec
(a) and its consumer specs. The former C-5 (whether two loopback addresses give
two client sources) is settled: the fact is verified on
`docs/architecture/testing/runner-architecture.md`, Facts, row of 2026-12-12.
What `none`, an empty group and a missing name mean in a list was settled by
the sixth, seventh and tenth rulings and is the foundation's to enforce; the
mixed reading of a group holding `none` beside real members (AC-38) is shown
to Thomas with the foundation, not here.

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** - starts once spec (a) has landed (the group, the member rule, the shared member type and its reference source); the core leaf `internal/core/sourceaccess` with its unit tests, taking its prefixes from (a)'s `internal/core/policygroup`; the `source-access` grouping, whose leaf-lists take (a)'s shared type; the DNS resolver converted end to end (its `allow-from` now the grouping, `deny-from`, a group reference, `ConfigReads` on `policy`). Proof: `dns-resolver-acl-refused.ci` unchanged and green, `dns-resolver-deny-from.ci`, `source-access-unknown-group.ci`, `source-access-group-in-use.ci`, `source-access-empty-group-beside-members.ci`, `source-access-resolver-external.ci`. The resolver's private parser and its matcher-as-access-list are deleted in this phase.
2. **Phase: AS112 and GeoDNS** - AS112 converted (always-admitted set, private path deleted); GeoDNS gains the lists.
3. **Phase: Management surfaces** - SSH, web, REST, gRPC, gNMI, MCP, looking glass, Prometheus exporter: the grouping in each module, the wrapper at each Accept, the hub handing each its policy at start and on reload, the lists read whether or not `enabled` is set.
4. **Phase: Plugin hub, BMP, image server** - the remaining TCP services; the hub's always-admitted set (A-4 validated first).
5. **Phase: UDP services** - L2TP, TFTP, the RADIUS dynamic-authorisation listener (its address loop replaced by a composed policy).
6. **Phase: Commit check** - the editor refuses a commit that would refuse its own session (after Choice C-3; A-12 and A-13 validated first).
7. **Phase: WireGuard through the firewall** - The firewall plugin for WireGuard: its augment, its registration (nested root `interface/wireguard`, `firewall` dependency, `HoldsBoot`, the predicate data-plane feature with `DisablePaths` on its two leaves), its config-time builder and reserved table, its verifier, its doctor check. A-2, A-7, A-19, A-21 and A-22 are validated first. Proof: `wireguard-source-access.ci`, the backend-mismatch `.ci`, `wireguard-source-access-start-refused.ci`, the kernel test of AC-27, and the test that the lowered table agrees with the shared check.
8. **Phase: Schema check, census, pages** - `TestEveryListenerServiceCarriesSourceAccess`; the census re-validation for host bits; the interop scenario converted; each page of the Documentation checklist not already edited by its phase.

Each phase that gives a service its lists also gives it its start-time block
(the "Start-time outcome" table) and its start test: phase 1 the resolver's
block, its scoped validator and the children-block form (AC-32, AC-36);
phase 3 the Prometheus block and the hub's dropped-block gate (AC-33);
phase 4 the plugin hub's children block and the BMP and image-server blocks;
phase 5 the CoA children block and the TFTP block (AC-35). Phase 8's
`TestEveryServiceListSitsUnderABlockHoldingItsListener` closes the set.

Each phase edits the pages its change makes wrong before the next phase starts.
Each A-N marked unvalidated is confirmed or broken at the start of the phase
that relies on it.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Operator errors and doctor codes | Every refusal is an `opererr` error with its fix on the last line, every `Warn`/`Error` line and raise names the code the Integration Checklist's doctor row lists, and each doctor check carries `Fix` at the phase that holds its state (`ai/rules/user-facing-errors.md`) |
| One check | No in-scope service parses a list member or matches a source with code of its own |
| Forked parity | Each plugin service is proven in an external process, or shares the path of one that is |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The shared check | its unit tests, named in the test plan |
| The seventeen services with a Ze socket carrying the lists | one functional test per service, named in the test plan |
| `@name` in a service list (spec (a)'s group, observed through `allow-from`) | the three `test/parse/` files and `source-access-address-group.ci` |
| The private copies deleted | AC-23, by reading the three owners |
| The commit check | `source-access-commit-lockout.ci` |
| The schema check | `TestEveryListenerServiceCarriesSourceAccess` |
| WireGuard's lists through the firewall | `wireguard-source-access.ci`, the backend-mismatch `.ci`, `wireguard-source-access-start-refused.ci`, the kernel test of AC-27, `TestWireguardTableAgreesWithTheCheck`, `TestWireguardPluginHoldsBoot` |
| Start leaves only the service down | `source-access-start-*.ci` (AC-32, AC-33, AC-35, AC-36), `TestEveryServiceListSitsUnderABlockHoldingItsListener` |
| The pages | `./le doc check all` on the edited pages |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Prefix parsing, host bits, the `@name` pattern, a group with no member, a member that is no address |
| Fail-open | A written list that holds no address, an unresolved name, a failed build and an unreadable source address each refuse; none reads as "allow everyone". At start, a dropped block takes the listener with it and no flag or environment variable restarts it (AC-33); the plugin hub and CoA drop their listener with their lists (AC-35) |
| Order of checks | The source check runs before TLS, before authentication and before any rate limiter keyed on the source |
| Always-admitted sets | Only AS112 and the plugin hub declare one, and each names why |
| Forged sources | The guide says a UDP source can be forged and a list is not authentication |
| WireGuard table | The terms name one UDP port each and nothing wider; the chain policy stays accept; a denied source is dropped with a tracked flow; a list no backend enforces is refused at commit, reload, validate and start, never left off at start |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The principled boundary is who holds the socket. A service Ze binds judges a source itself and answers in its own protocol. A socket the kernel holds can only be filtered by the firewall, so WireGuard's lists are a firewall feature in every respect but their spelling: the firewall owns their leaves, their table and their proof.
- What the two paths share is the declaration, not the enforcement: one grouping, one member rule, one group resolution, one statement of what the two lists mean. A test holds the lowered table to the shared check.
- Keeping the `allow-from` spelling and place is what makes the replacement of the two DNS copies free for every existing configuration: the leaf's definition moves, its text does not.
- A policy is a value: built once, immutable, swapped atomically, composed by intersection. The resolver's reload window and the CoA rule of RFC 5176 are both that one composition.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Enforcement in process, by the socket owner, through one core leaf | A kernel table through copp for every service | First ruling of 2026-12-11; it also keeps each protocol's refusal and works forked |
| WireGuard's lists are leaves a firewall plugin augments onto the interface, lowered by that plugin into one reserved firewall table | Left to the operator's firewall rules; a copp block; leaves in the interface module | Second ruling of 2026-12-11: same lists, enforced by the firewall, present only where the firewall is. The producer registry already gives verification under the candidate backend, table ownership and teardown |
| The WireGuard terms carry no connection-state match and sit in their own table | Terms added to an operator table; an established-accept term first, as copp has | A denied source must be dropped even when a flow is tracked for it; a reserved table cannot be merged with an operator's, and a drop in any base chain is final |
| Lists per service, from one grouping of the policy module | Lists per listener inside `grouping listener`; one central table keyed by service name | Thomas asked for a list per service; the resolver and AS112 already write it there; a central table would separate a list from the service it guards |
| Leaf names `allow-from` and `deny-from` | New names | `allow-from` exists on two services and in every carrier of the census |
| Members and groups in one leaf-list, `@name` for a group | A separate group leaf | The firewall's spelling for a named list; two leaves per service |
| Longest prefix wins, deny wins ties | Deny always taking priority | A narrow exception can admit one host inside a denied range while ensuring deterministic ties. |
| Not written admits everybody; written and holding no address admits nobody | An empty list refused at verify | The reading of the bus allow-list row; a service that must not be open (the resolver, TFTP uploads) adds its own "needs one address" rule |
| Host bits refused with the fix | Silently masked, as the resolver did | One rule for an address list across Ze, the firewall's |
| A refused TCP connection is closed at Accept, before TLS | An HTTP 403 or a protocol error per service | One behaviour for every TCP service, no handshake cost for a refused source, nothing learned by it |
| Each DNS, TFTP, L2TP and RADIUS service keeps its protocol's refusal | One silent drop everywhere | REFUSED preserves resolver behaviour and RFC 5176 requires silent CoA discard; TFTP ERROR 2 is what the upload spec already chose |
| Named groups are spec (a)'s `policy address-group`, used through its shared member type | A group defined here; a firewall set; `prefix-list` | Owner rulings of 2026-12-11: one named address list for all of Ze |
| The WireGuard firewall plugin holds the boot, with the nested root `interface/wireguard` and a predicate data-plane feature | Pruning the lists at start as the 2026-11-26 rule does for additional services; copp's whole-root feature kind | The lists are firewall configuration on an essential service (row 2026-11-29); pruning them at start leaves the port unfiltered; a whole-root kind would prune the whole `interface` root |
| Established connections survive a list change | Closing them | The list judges an arrival; it lets a confirmed commit be confirmed from the session that made it |
| No universal loopback exemption | Loopback always admitted | Testability on loopback and no unwritten rule; AS112 and the plugin hub declare what they need |
| Fail closed on a build failure | Serve without lists | "Ze always starts" allows a service to stay down, never to run on an approximation of its configuration; a WireGuard list is firewall configuration, so its failure refuses the start instead (row 2026-11-29) |
| A list failure at start drops the block that holds the service's listener, through the existing service blocks, and is reported under `doctor-service-not-started` | A code of its own; leaving it to the plugin's Stage 2 verify; dropping L2TP for a CoA list | Every refusal is in a walk the start scopes; the existing record reports it; a required plugin's Stage 2 refusal would stop ze; only the endpoint the lists guard goes down (row 2026-11-26) |
| A children block for the plugin hub and CoA | A fixed block over the shared container; a block over the list leaves; moving the CoA leaves into a new container | The container also holds another service's settings, and a block over the lists alone leaves the listener open |
| A dropped block keeps every hub surface down whatever the environment asks | Reading a dropped block as absent | Otherwise a flag or variable serves the surface with no list (R-21) |

## Known Limitations
- The check reads the transport source address. Behind a reverse proxy or a NAT, every client has the proxy's address; no forwarded-for header is read.
- A UDP source can be forged. A list narrows who is answered; it authenticates nobody.
- A list change does not close established TCP connections or established L2TP tunnels.
- A refused WireGuard datagram is dropped in the firewall and counted there; WireGuard itself answers nothing, and the count is read with `show firewall ruleset`, not from the socket check's counters.
- A WireGuard list is refused where no firewall backend can enforce it (the interface on one plane and the firewall on another, or a backend that cannot lower the table), at commit, reload, validate and start: at start this means ze does not start, as for the firewall's own configuration.
- An operator's firewall term cannot reference a `policy address-group` until the firewall consumer spec of (a) lands; until then a range used by a service list and by an operator's term is written in both places. The WireGuard table is not such a term: Ze builds its sets from the groups.
- At start, a list that cannot be built leaves its whole service down (SSH included, which then leaves `ze cli` without its path), never the list alone; it can only arise from a file written outside a commit, since commit and `ze config validate` refuse the same list first.
- A WireGuard list that cannot be built stops ze from starting, as any firewall configuration that fails does (row 2026-11-29).
- TFTP, the image server and the RADIUS dynamic-authorisation listener are outside the listener registry, so the schema check does not cover a future service of their kind (R-10).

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
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests of each changed package, `./le test functional plugin`, `./le test functional parse`, `./le test functional reload` and `./le test firewall` for the `.ci` files of the test plan, and `./le test integration firewall` for the kernel proof of AC-27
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
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
- **Phase 1 (Wiring & DNS resolver, landed in `fa178b3f14`):** Added core leaf `internal/core/sourceaccess` (prefix trie longest-prefix match with deny-wins-ties, inverted-group `/0` specificity preservation, disjoint winning-region extraction, IPv4-mapped IPv6 unmapping, `Policy.Compose` intersection, `Listener` atomic-swap wrapper, refusal counters, and pre-commit lockout guard), `grouping source-access` in `internal/component/policy/yang/ze-policy-conf.yang`, children-block support in `internal/component/config/service_blocks.go`, and migrated `service dns-resolver` to the shared policy with `ConfigReads: ["policy"]`, scoped validator on `service/dns-resolver`, and deletion of its private parser.
- **Phase 2 (AS112 & GeoDNS, landed in `a6a62d2431`):** Migrated `service as112` onto `sourceaccess` with `as112AlwaysAdmitted` (preserving loopback/anycast healthcheck admission, removing its private matcher path) and added `allow-from`/`deny-from` to `service geodns` with RCODE REFUSED on refused queries.
- **Phase 3 (Management surfaces, landed in `a6a62d2431`):** Added `grouping source-access` and pre-TLS/pre-auth `Accept` enforcement across SSH, web, REST, gRPC, gNMI, MCP, looking glass, and Prometheus exporter (`telemetry/prometheus` service block), wired live policy hot-swap on reload (`cmd/ze/hub/listener_migrate.go`), ensured env-started listeners read config lists, and gated all hub surfaces against `ExcludedBlocks` so dropped blocks never come back via env vars or flags.
- **Phase 4 (Plugin hub, BMP, image server, landed in `a6a62d2431`):** Added `source-access` to `bus hub` (with `forkedPluginSources` always-admitted loopback set and `bus/hub` children block preserving `client` entries), `environment bmp` (`environment/bmp` service block, `ConfigReads: ["policy"]`), and `service image-server` (`service/image-server` service block, `ConfigReads: ["policy"]`).
- **Phase 5 (UDP services, landed in `a6a62d2431`):** Added `source-access` to `l2tp` (new tunnel datagrams on the listening socket), `service tftp-server` (ERROR 2 refusal, `service/tftp-server` block, `ConfigReads: ["policy"]`), and `l2tp auth radius` CoA (composed intersection narrowing configured RADIUS server addresses per RFC 5176 Section 6.1, `l2tp/auth/radius` children block preserving L2TP and RADIUS auth/acct, `ConfigReads: ["policy"]`).
- **Phase 6 (Commit lockout guard, landed in `a6a62d2431`):** Threaded trusted transport surface and peer IP from SSH, web, REST, gRPC, gNMI Set, and remote command bridges into the shared pre-commit lockout guard (`internal/core/sourceaccess/commit_guard.go`, `internal/component/cli/commit_lockout.go`), refusing plain commits that lock out the committing session while permitting confirmed commits with automatic rollback and exempting verified local consoles.
- **Phase 7 (WireGuard via firewall, landed in `a6a62d2431`):** Added `internal/component/firewall/plugins/wireguard` (`firewall-wireguard` plugin) augmenting `interface/wireguard` with `grouping source-access`, declaring nested root `interface/wireguard`, `firewall` dependency, `HoldsBoot: true`, predicate data-plane feature with `DisablePaths` on `allow-from`/`deny-from`, reserved table `ze_wireguard_source_access`, config-time table builder + tree validator, and `wireguard-source-access-table` doctor check (`doctor-wireguard-access-missing`).
- **Phase 8 (Schema guards, interop, functional suite & docs, landed in `a6a62d2431`):** Added schema-derived completeness tests (`TestEveryListenerServiceCarriesSourceAccess`, `TestEveryServiceListSitsUnderABlockHoldingItsListener`), converted `test/interop/scenarios/dns-resolver-dhcp-lan/ze.conf` to `allow-from [ @lan ]`, promoted all 46 functional `.ci` tests, verified Linux kernel enforcement (`TestWireguardSourceAccessDropsInKernel`), and updated all 22 documentation pages, feature record, and news fragment.

### Bugs Found/Fixed
- **Inverted-group LPM `/0` specificity (`internal/core/sourceaccess/policy.go`):** An inverted group expanding to a complement covering `/0` could shadow or lose specificity against explicit prefixes; fixed trie insertion/resolution and disjoint region subtraction so longest-prefix and deny-wins-ties stay identical across socket lookup, WireGuard table lowering, and commit lockout checks (`TestPolicyLongestMatchAndDenyTies`, `TestWireguardTableAgreesWithTheCheck`).
- **Fail-open risk on lockout config parse error (`internal/component/cli/commit_lockout.go`):** `checkDaemonConfigLockout` now fails closed on `ErrLockoutConfigParse` so unparseable candidate config never silently bypasses the lockout guard (`internal/component/cli/commit_lockout_test.go`).
- **Phase 0 hub acceptor binding before `LoadConfigForStart` exclusion (`cmd/ze/hub/main.go`):** `FirstPass` bound the configured `bus hub server` before start-time service-block exclusion could drop `bus/hub` children; deferred configured hub acceptor binding past exclusion so a failed `bus hub` source list drops only `server` + list leaves while forked plugins connect over the automatic local transport (`test/plugin/source-access-start-hub-dropped.ci`).
- **`ManagedServer.ApplyManagedListeners` vs `SetSourceAccess` race (`internal/component/web`, `internal/component/lg`, `cmd/ze/hub/listener_migrate.go`):** Staged and applied source-access policies cleanly around listener migration so newly bound or migrated listeners never observe a nil/stale policy window (`TestListenerSwapsPolicyWithoutRebind`, `test/reload/source-access-reload.ci` 5/5 under 64-burner `stress-repro`).
- **SSH `session_factory` remote-client lockout scoping (`internal/component/ssh/session_factory.go`, `cmd/ze/hub/session_editor.go`):** Scoped commit transport identity strictly to the active SSH connection peer rather than editor creator metadata so remote SSH edits cannot bypass the lockout guard (`test/plugin/source-access-commit-lockout.ci`).
- **Per-surface `buildBootHubSourceAccessPolicies` isolation (`cmd/ze/hub/source_access.go`):** Ensured one dropped management surface's failure never interferes with building policies for sibling hub surfaces (`TestDroppedBlockKeepsSurfaceDown`, `test/plugin/source-access-start-env-listener-down.ci`).
- **WireGuard `config.RegisterTreeValidator` on kernel backend (`internal/component/firewall/plugins/wireguard/register.go`):** When VPP verifier is absent on kernel-default builds, `config.RegisterTreeValidator` ensures WireGuard `listen-port` and backend-mismatch refusals still run uniformly at commit, reload, `ze config validate`, and start (`test/parse/wireguard-source-access-backend-mismatch.ci`, `test/plugin/wireguard-source-access-start-refused.ci`).

### Documentation Updates
- Updated 22 documentation pages plus generated contract/feature/news pages: `docs/guide/source-access-lists.md` (with verified anchors `internal/plugins/as112/source_access.go -- as112AlwaysAdmitted`, `internal/plugins/as112/server.go -- answerQuery`, `internal/component/plugin/ipc/source_access.go -- forkedPluginSources`, `internal/core/policygroup/complement.go -- complement`, `cmd/ze/hub/listener_migrate.go -- stageSourceAccessForMigration, applySourceAccess, installSourceAccessPolicies`), `docs/guide/monitoring.md`, `docs/guide/configuration.md`, `docs/guide/authentication.md`, `docs/guide/firewall.md` (including `firewall-wireguard` in selector-matching table producers), `docs/guide/plugins.md`, `docs/guide/migrating-from-vyos.md`, `docs/guide/dns-resolver.md`, `docs/guide/as112.md`, `docs/guide/web-interface.md`, `docs/guide/api.md`, `docs/guide/gnmi.md`, `docs/guide/mcp/overview.md`, `docs/guide/mcp/remote-access.md`, `docs/guide/looking-glass.md`, `docs/guide/operations.md`, `docs/guide/operator-access-rbac.md`, `docs/guide/bmp.md`, `docs/guide/l2tp.md`, `docs/guide/fleet-config.md`, `docs/guide/ze-install.md`, `docs/guide/health-checks.md`, `docs/guide/config-reload.md`, `docs/guide/dataplane-features.md` (regenerated via `./le doc yang-contract update`), `docs/plugin-development/metrics.md`, `docs/architecture/config/yang-config-design.md`, `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, `docs/architecture/dns/lan-resolver.md`, `docs/architecture/dns/as112.md`, `docs/architecture/dns/server-harness.md`, `ai/digests/dns-services.md`, `ai/INDEX.md`, `website/compare/nos.md`, `features/service-source-access-lists.md`, and `website/changes/fragments/service-source-access-lists.md`.
- `./le doc check all` passed with zero broken links or stale anchors; `./le feature report feature service-source-access-lists` passed cleanly.

### Deviations from Plan
- No scope reductions or behavioral deviations.
- Extracted `internal/component/web/serviceblock` (`register.go`) to register the `environment/web` service block without introducing a test-only import cycle between `config` tests and `web`.
- Placed `TestEveryListenerServiceCarriesSourceAccess` and `TestEveryServiceListSitsUnderABlockHoldingItsListener` in `internal/component/config/infra/source_access_schema_test.go` (rather than `internal/component/config/` root) to preserve `config`'s `plugin/all`-free root package boundary while exercising the full registered schema and block registry.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Hub Phase 0 `FirstPass` bound `bus hub server` listeners before `LoadConfigForStart` ran `excludeInvalidServiceBlocks`. | A `bus hub` config with an unresolvable `allow-from` must drop its configured `server` + list children before binding, leaving only the automatic local hub for forked plugins. | Running `test/plugin/source-access-start-hub-dropped.ci` during Phase 8 verification. | Deferred configured hub listener binding past start-time block exclusion in `cmd/ze/hub/main.go`. |
| approach | Initial placement of full-schema completeness tests in `internal/component/config/` root required importing `internal/component/plugin/all`, colliding with `config`'s root package boundary. | Full-registry schema tests belong in `internal/component/config/infra/` where `plugin/all` is already imported by convention. | Compile/import boundary check during Phase 8 schema-test authoring. | Placed `TestEveryListenerServiceCarriesSourceAccess` and `TestEveryServiceListSitsUnderABlockHoldingItsListener` in `internal/component/config/infra/source_access_schema_test.go` and extracted `internal/component/web/serviceblock`. |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Shared per-service `allow-from` and `deny-from` YANG grouping using `policy-address-group` member type | Done | `internal/component/policy/yang/ze-policy-conf.yang` (`grouping source-access`) | Single grouping reused across all 18 in-scope services |
| One shared in-process socket source check (`internal/core/sourceaccess`) with no per-service parsers | Done | `internal/core/sourceaccess/policy.go`, `listener.go`, `regions.go`, `commit_guard.go` | Private parsers deleted from `dnsresolver`, `as112`, and `authradius` CoA |
| All 14 `ze:listener` socket services + 3 non-registry socket services (TFTP, image-server, RADIUS CoA) enforced | Done | `internal/plugins/{dnsresolver,as112,geodns,tftpserver,imageserver}`, `internal/component/{ssh,web,api/rest,api/grpc,gnmi,mcp,lg,telemetry/exporter,plugin/ipc,l2tp,bgp/plugins/bmp}`, `cmd/ze/hub` | All 17 socket services wired with live reload and refusal metrics |
| WireGuard lists provided by firewall plugin and lowered into reserved table `ze_wireguard_source_access` | Done | `internal/component/firewall/plugins/wireguard/` | Exists only where firewall plugin is linked; `HoldsBoot: true`; kernel-proven |
| Pre-commit self-lockout guard across all remote commit surfaces | Done | `internal/core/sourceaccess/commit_guard.go`, `internal/component/cli/commit_lockout.go`, `cmd/ze/hub/` | Refuses plain lockout commits; allows confirmed commits with automatic rollback |
| Start-time service-block exclusion under `doctor-service-not-started` without approximations | Done | `internal/component/config/service_blocks.go`, `cmd/ze/hub/source_access.go`, `cmd/ze/hub/service_not_started.go` | Drops only failing service/children block; env/flags never revive dropped surfaces |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestPolicyAbsentAllowAdmitsEverybody` (`internal/core/sourceaccess/policy_test.go`) | Absent lists admit all sources unchanged |
| AC-2 | Done | `test/plugin/source-access-ssh.ci`, `test/plugin/dns-resolver-acl-refused.ci` | `allow-from` admits listed sources and applies service refusal to others |
| AC-3 | Done | `TestPolicyAbsentAllowAdmitsEverybody`, `test/plugin/dns-resolver-deny-from.ci`, `test/plugin/source-access-geodns.ci` | `deny-from` alone denies listed sources and admits all others |
| AC-4 | Done | `TestPolicyLongestMatchAndDenyTies`, `TestWireguardTableAgreesWithTheCheck` | Longest prefix wins, deny wins ties across IPv4/IPv6/groups/inverted CIDRs |
| AC-5 | Done | `TestBuildMixedMembersAndGroups`, `test/plugin/source-access-address-group.ci` | Named `@group` shared across multiple services |
| AC-6 | Done | `test/parse/source-access-unknown-group.ci` | Unknown `@name` refused alone and beside real members with fix |
| AC-7 | Done | `test/parse/source-access-group-in-use.ci` | Deleting referenced group refused naming referencing list |
| AC-8 | Done | `TestBuildEmptyGroupBesideMembersContributesNothing`, `test/parse/source-access-only-empty-groups.ci`, `test/parse/source-access-empty-group-beside-members.ci`, `test/plugin/source-access-empty-group-beside-member.ci`, `test/plugin/source-access-empty-group-beside-member-external.ci` | Lone empty group refused; empty group beside real member accepted and live-updated on group edit |
| AC-9 | Done | `test/parse/source-access-host-bits.ci` | Host bits refused with canonical replacement fix; bare host accepted; malformed token refused |
| AC-10 | Done | `TestPolicyUnmapsIPv4Mapped`, `TestPolicyFamiliesNeverCross`, `test/plugin/source-access-dual-stack.ci` | Dual-stack `::` listener unmaps IPv4-mapped sources cleanly |
| AC-11 | Done | `TestListenerClosesRefusedAndReturnsNext`, `test/plugin/source-access-{ssh,web,rest,grpc,gnmi,mcp,looking-glass,prometheus,plugin-hub,bmp,image-server}.ci` | All 11 TCP services admit 127.0.0.1 and close 127.0.0.2 before protocol bytes |
| AC-12 | Done | `test/plugin/dns-resolver-acl-refused.ci`, `test/plugin/dns-resolver-deny-from.ci` | Refused DNS resolver queries return REFUSED on UDP/TCP without hitting upstream |
| AC-13 | Done | `TestResolverRequiresAnAllowedAddress` (`internal/plugins/dnsresolver/source_access_test.go`), `test/plugin/source-access-start-resolver-empty.ci` | Enabled resolver without at least one allowed address refused at all four gates |
| AC-14 | Done | `TestAS112OnBoxAlwaysAdmitted` (`internal/plugins/as112/source_access_test.go`), `test/plugin/as112-deny-from.ci` | On-box/loopback always admitted for `request as112 healthcheck`; denied remote gets silence/403 |
| AC-15 | Done | `test/plugin/source-access-geodns.ci` | GeoDNS answers REFUSED to denied source and geo answer to admitted source |
| AC-16 | Done | `TestAlwaysAdmittedBeatsDeny`, `test/plugin/source-access-plugin-hub.ci` | Forked plugins connect over always-admitted loopback while disallowed external peers are closed |
| AC-17 | Done | `TestListenerSwapsPolicyWithoutRebind`, `test/reload/source-access-reload.ci` | Policy swaps atomically on reload without rebind; established connection stays open |
| AC-18 | Done | `TestCoAOperatorListOnlyNarrows`, `test/plugin/source-access-l2tp.ci`, `test/plugin/source-access-tftp.ci`, `test/plugin/source-access-radius-coa.ci` | L2TP silent drop, TFTP ERROR 2, RADIUS CoA silent discard narrowing configured servers |
| AC-19 | Done | `TestCommitRefusesOwnSource`, `TestConfirmedCommitAcceptsOwnSource`, `TestVerifiedLocalConsoleMayCommitWithoutRemoteAddress`, `TestRemoteCommitMissingIdentityRequiresConfirmation`, `test/plugin/source-access-commit-lockout.ci` | Lockout guard enforced across SSH/web/REST/gRPC/gNMI/remote bridges; confirmed commit allowed |
| AC-20 | Done | `test/plugin/source-access-env-listener.ci` | Env-started listener with `enabled` unset enforces configured `allow-from`/`deny-from` |
| AC-21 | Done | `test/parse/source-access-exposure-unchanged.ci` | Exposure/auth/TLS rules unchanged by presence of source access lists |
| AC-22 | Done | `TestEveryListenerServiceCarriesSourceAccess` (`internal/component/config/infra/source_access_schema_test.go`) | Every `ze:listener` service with endpoint leaves carries `allow-from` and `deny-from` |
| AC-23 | Done | `internal/plugins/dnsresolver/`, `internal/plugins/as112/`, `internal/component/l2tp/plugins/authradius/` | Private parsers/loops deleted; status commands expose `deny-from` beside `allow-from` |
| AC-24 | Done | `TestRefusalCountedByReason` (`internal/core/sourceaccess/policy_test.go`) and per-service `ze_*_source_refused_total{reason}` metrics | Refusals counted by service and reason, never logged above debug |
| AC-25 | Done | `test/plugin/source-access-resolver-external.ci`, `test/plugin/source-access-empty-group-beside-member-external.ci` | Forked resolver builds and enforces `@group` identically to internal mode |
| AC-26 | Done | `TestWireguardTableTermsAndSets`, `TestWireguardNoListNoTable`, `TestWireguardSourceListRequiresPortAtEveryGate`, `TestWireguardSourceListNone`, `test/firewall/wireguard-source-access.ci` | Reserved `ze_wireguard_source_access` input table with disjoint regions and per-term counters |
| AC-27 | Done | `TestWireguardSourceAccessDropsInKernel` (`internal/component/firewall/plugins/wireguard/kernel_integration_linux_test.go`) | Proven on real Linux `7.3.0-ze` kernel with real WireGuard device and nftables counters |
| AC-28 | Done | `test/parse/wireguard-source-access-backend-mismatch.ci`, `test/plugin/wireguard-source-access-start-refused.ci` | Plane mismatch refused identically at commit, reload, validate, and start |
| AC-29 | Done | `TestWireguardLeavesComeWithThePlugin` (`internal/component/firewall/plugins/wireguard/table_test.go`) | WireGuard leaves exist only when `firewall-wireguard` module is linked |
| AC-30 | Done | `test/firewall/wireguard-source-access.ci`, `internal/component/firewall/plugins/wireguard/doctor_test.go` | Table removed when last list removed; `doctor-wireguard-access-missing` reports drift |
| AC-31 | Done | `TestWireguardPluginHoldsBoot`, `TestStartRefusesWireguardListExclusion`, `test/plugin/wireguard-source-access-start-refused.ci` | `HoldsBoot: true` + `interface/wireguard` refuses start with commit verdict on mismatch |
| AC-32 | Done | `TestStartDropsBlockOfUnresolvableList`, `TestEveryServiceListSitsUnderABlockHoldingItsListener`, `test/plugin/source-access-start-unresolved.ci`, `source-access-start-host-bits.ci`, `source-access-start-malformed.ci`, `source-access-start-quoted.ci`, `source-access-start-bad-definition.ci` | Invalid service list drops only its block at start and reports `doctor-service-not-started` |
| AC-33 | Done | `TestDroppedBlockKeepsSurfaceDown`, `test/plugin/source-access-start-env-listener-down.ci` | Dropped web/REST/SSH/gRPC/MCP blocks stay down even when env vars ask to start them |
| AC-35 | Done | `TestChildrenBlockRemovesItsChildrenOnly`, `test/plugin/source-access-start-coa-dropped.ci`, `test/plugin/source-access-start-hub-dropped.ci` | Children blocks drop only CoA / hub servers while preserving L2TP and hub `client` + forked plugins |
| AC-36 | Done | `TestResolverNeedsAnAddressIsScoped`, `test/plugin/source-access-start-resolver-empty.ci` | Resolver empty-allow rule runs as scoped tree validator so start drops only resolver block |
| AC-37 | Done | `TestPolicyExplicitNobodyAllowAdmitsOnlyAlwaysAdmitted`, `TestPolicyExplicitNobodyDenyDeniesNobody`, `test/parse/source-access-none-beside-member.ci`, `test/plugin/source-access-none.ci` | Explicit `none` honored on allow and deny; `none` beside real member refused |
| AC-38 | Done | `TestPolicyExplicitNobodyDenyDeniesNobody`, `test/plugin/source-access-none.ci` | `@quarantine` (`cidr [ none ]`) accepted alone on deny and beside real members on allow |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestPolicyAbsentAllowAdmitsEverybody` | Done | `internal/core/sourceaccess/policy_test.go` | Passing |
| `TestPolicyLongestMatchAndDenyTies` | Done | `internal/core/sourceaccess/policy_test.go` | Passing |
| `TestPolicyExplicitNobodyAllowAdmitsOnlyAlwaysAdmitted`, `TestPolicyExplicitNobodyDenyDeniesNobody` | Done | `internal/core/sourceaccess/policy_test.go` | Passing |
| `TestBuildEmptyGroupBesideMembersContributesNothing` | Done | `internal/core/sourceaccess/policy_test.go` | Passing |
| `TestPolicyUnmapsIPv4Mapped`, `TestPolicyFamiliesNeverCross` | Done | `internal/core/sourceaccess/policy_test.go` | Passing |
| `TestBuildMixedMembersAndGroups` | Done | `internal/core/sourceaccess/policy_test.go` | Passing |
| `TestAlwaysAdmittedBeatsDeny` | Done | `internal/core/sourceaccess/policy_test.go` | Passing |
| `TestComposeIsIntersection` | Done | `internal/core/sourceaccess/policy_test.go` | Passing |
| `TestListenerClosesRefusedAndReturnsNext`, `TestListenerRefusesUnreadableSource`, `TestListenerSwapsPolicyWithoutRebind` | Done | `internal/core/sourceaccess/listener_test.go` | Passing |
| `TestLookupAllocatesNothing` | Done | `internal/core/sourceaccess/policy_test.go` | 0 allocs/op verified |
| `TestRefusalCountedByReason` | Done | `internal/core/sourceaccess/policy_test.go` | Passing |
| `TestEveryListenerServiceCarriesSourceAccess` | Done | `internal/component/config/infra/source_access_schema_test.go` | Passing |
| `TestResolverRequiresAnAllowedAddress` | Done | `internal/plugins/dnsresolver/source_access_test.go` | Passing |
| `TestAS112OnBoxAlwaysAdmitted` | Done | `internal/plugins/as112/source_access_test.go` | Passing |
| `TestCoAOperatorListOnlyNarrows` | Done | `internal/component/l2tp/plugins/authradius/coa_source_access_test.go` | Passing |
| `TestCommitRefusesOwnSource`, `TestConfirmedCommitAcceptsOwnSource`, `TestVerifiedLocalConsoleMayCommitWithoutRemoteAddress`, `TestRemoteCommitMissingIdentityRequiresConfirmation` | Done | `internal/component/cli/commit_lockout_test.go` | Passing |
| `TestWireguardTableTermsAndSets`, `TestWireguardNoListNoTable`, `TestWireguardSourceListRequiresPortAtEveryGate`, `TestWireguardSourceListNone` | Done | `internal/component/firewall/plugins/wireguard/table_test.go` | Passing |
| `TestWireguardTableAgreesWithTheCheck` | Done | `internal/component/firewall/plugins/wireguard/table_test.go` | Passing |
| `TestWireguardLeavesComeWithThePlugin` | Done | `internal/component/firewall/plugins/wireguard/table_test.go` | Passing |
| `TestWireguardPluginHoldsBoot` | Done | `internal/component/firewall/plugins/wireguard/table_test.go` | Passing |
| `TestStartDropsBlockOfUnresolvableList` | Done | `internal/component/config/children_blocks_test.go`, `internal/plugins/dnsresolver/source_access_test.go` | Passing |
| `TestChildrenBlockRemovesItsChildrenOnly` | Done | `internal/component/config/service_children_test.go` | Passing |
| `TestEveryServiceListSitsUnderABlockHoldingItsListener` | Done | `internal/component/config/infra/source_access_schema_test.go` | Passing |
| `TestDroppedBlockKeepsSurfaceDown` | Done | `cmd/ze/hub/source_access_test.go` | Passing |
| `TestResolverNeedsAnAddressIsScoped` | Done | `internal/plugins/dnsresolver/source_access_test.go` | Passing |
| `TestStartRefusesWireguardListExclusion` | Done | `internal/component/config/dataplane_start_exclude_test.go` | Passing |
| 46 functional `.ci` tests (`test/parse/`, `test/plugin/`, `test/firewall/`, `test/reload/`) | Done | `test/{parse,plugin,firewall,reload}/` (full list in `features/service-source-access-lists.md`) | All 46 passing; `source-access-reload` 5/5 under 64-burner `stress-repro` |
| Interop `dns-resolver-dhcp-lan` | Done | `test/interop/scenarios/dns-resolver-dhcp-lan/ze.conf` | Converted to `allow-from [ @lan ]` |
| Kernel integration `TestWireguardSourceAccessDropsInKernel` | Done | `internal/component/firewall/plugins/wireguard/kernel_integration_linux_test.go` | Proven on Linux `7.3.0-ze` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/core/sourceaccess/` (`policy.go`, `listener.go`, `regions.go`, `commit_guard.go`, tests) | Done | Core leaf package, zero component imports |
| `internal/component/policy/yang/ze-policy-conf.yang` | Done | `grouping source-access` added |
| `internal/component/config/` & `internal/component/config/infra/source_access_schema_test.go` | Done | Children blocks, extraction, and schema completeness guards |
| `internal/plugins/{dnsresolver,as112,geodns,tftpserver,imageserver}/` | Done | All 5 plugin services wired with `ConfigReads: ["policy"]` |
| `internal/component/{ssh,web,web/serviceblock,api/rest,api/grpc,gnmi,mcp,lg,telemetry/exporter,plugin/ipc,l2tp,bgp/plugins/bmp,cli}/` | Done | All component services, lockout guard, and service/children blocks |
| `cmd/ze/hub/` (`source_access.go`, `listener_migrate.go`, `service_mcp.go`, `main.go`, `service_not_started.go`) | Done | Hub startup, reload policy swap, and dropped-block surface gates |
| `internal/component/firewall/plugins/wireguard/` | Done | Augment YANG, table lowering, verifier, tree validator, doctor check, kernel integration test |
| `test/{parse,plugin,firewall,reload}/` (46 `.ci` files) + `test/interop/scenarios/dns-resolver-dhcp-lan/ze.conf` | Done | Full end-to-end functional and interop coverage |
| Documentation pages, `features/service-source-access-lists.md`, `website/changes/fragments/service-source-access-lists.md` | Done | All checklist rows updated and verified via `./le doc check all` |

### Audit Summary
- **Total items:** 73 (6 Task requirements + 37 ACs + 30 TDD unit/functional/interop/kernel test groups)
- **Done:** 73
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 structural placements recorded in Deviations (`internal/component/web/serviceblock`, `internal/component/config/infra/source_access_schema_test.go`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Every client-facing service accepts shared `allow-from`/`deny-from` with literal CIDRs, hosts, `none`, and `@name` policy groups | Unit + Functional `.ci` + Schema guard | `TestEveryListenerServiceCarriesSourceAccess`, `TestEveryServiceListSitsUnderABlockHoldingItsListener`, and all 46 promoted `.ci` tests across `test/parse/` (8), `test/plugin/` (36), `test/firewall/` (1), and `test/reload/` (1) |
| One shared mechanism with zero duplicated parsers and forked-plugin parity | Unit + Functional `.ci` | `internal/core/sourceaccess/*_test.go` (including `TestLookupAllocatesNothing` 0 allocs/op), `test/plugin/source-access-resolver-external.ci`, `test/plugin/source-access-empty-group-beside-member-external.ci`, private parsers deleted from `dnsresolver`, `as112`, `authradius` |
| Live reload without listener rebind or session drop under load | Functional `.ci` + Stress | `test/reload/source-access-reload.ci` passed 5/5 runs under 64-burner `stress-repro` |
| WireGuard source access lists lowered into reserved nftables table and enforced in the Linux kernel | Functional `.ci` + Kernel integration | `test/firewall/wireguard-source-access.ci`, `test/parse/wireguard-source-access-backend-mismatch.ci`, `test/plugin/wireguard-source-access-start-refused.ci`, and `TestWireguardSourceAccessDropsInKernel` passed on Linux `7.3.0-ze` |
| Self-lockout protection on remote commits and safe start-time block exclusion | Unit + Functional `.ci` | `internal/component/cli/commit_lockout_test.go`, `test/plugin/source-access-commit-lockout.ci`, `test/plugin/source-access-start-{unresolved,env-listener-down,coa-dropped,hub-dropped,resolver-empty,host-bits,malformed,quoted,bad-definition}.ci` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | All 18 in-scope services and all 37 ACs are implemented and verified. Out-of-scope follow-ups (firewall operator term `@group` consumption, BGP prefix-list `@group` consumption, CoPP non-TCP) were separated by owner ruling before implementation. | `plan/post-release/features/spec-dataplane-seams-5-copp-non-tcp.md` (out-of-scope CoPP) |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | Recorded by main thread via `./le spec review record` (`4cc12c35` Round 3 CLEAN + independent Phase-1 closure pass over the 52 earlier files) |
| `./le spec review check` | Verified by main thread before Commit B |
| Rounds | 3 (Round 1: `16275ba9`, `f8bbaac2`; Round 2: `78c44cf7`; Round 3: `4cc12c35` CLEAN) |
| Reviewer lenses used | Code review (logic, wiring, security, concurrency, edge cases), Spec conformance review (`/ze-review-spec`), and independent Phase-1 closure pass |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | BLOCKER | Inverted-group LPM `/0` specificity mismatch between trie and region subtraction | `internal/core/sourceaccess/policy.go`, `regions.go` | Preserved `/0` specificity and disjoint subtraction in `a6a62d2431` (Round 1 -> Round 2) |
| 2 | BLOCKER | `checkDaemonConfigLockout` could fail open on candidate parse error | `internal/component/cli/commit_lockout.go` | Returned fail-closed `ErrLockoutConfigParse` in `a6a62d2431` (Round 1 -> Round 2) |
| 3 | BLOCKER | `ManagedServer.ApplyManagedListeners` vs `SetSourceAccess` race + Phase 0 `FirstPass` hub acceptor binding before exclusion | `cmd/ze/hub/main.go`, `cmd/ze/hub/listener_migrate.go` | Staged policy around migration and deferred configured hub acceptor binding past `LoadConfigForStart` exclusion in `a6a62d2431` (Round 1 -> Round 2) |
| 4 | ISSUE | SSH `session_factory` remote-client lockout scoping and per-surface `buildBootHubSourceAccessPolicies` isolation | `internal/component/ssh/session_factory.go`, `cmd/ze/hub/source_access.go` | Bound active peer identity per SSH session and isolated per-surface boot builds in `a6a62d2431` (Round 1 -> Round 2) |
| 5 | ISSUE | Three `.ci` probe/assertion issues (`source-access-bmp`, `source-access-geodns`, `wireguard-source-access-start-refused`), `:refused=` tags, and AC-32/AC-33/AC-35/SSH `.ci` coverage gaps | `test/plugin/`, `test/parse/` | Fixed probes/assertions, tagged intentionally-refused fixtures, and added remaining AC cases in `a6a62d2431` (Round 1 -> Round 2) |
| 6 | ISSUE | Stale doc source anchors (`isOnBox`, `applySourceAccessPolicy`, `ForkedPluginSources`, `Complement`, `applySourceAccessAfterMigration`) and missing service guide cross-links / `firewall-wireguard` producer note | `docs/guide/source-access-lists.md`, `docs/guide/fleet-config.md`, `docs/guide/firewall.md`, service guides, `website/compare/nos.md`, `ai/INDEX.md` | Updated anchors, added guide cross-links, and regenerated `docs/guide/dataplane-features.md` in `a6a62d2431` (Round 1 & Round 2 -> Round 3 CLEAN) |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/core/sourceaccess/{policy,listener,regions,commit_guard}.go` and `*_test.go` | Yes | Landed in `fa178b3f14` / `a6a62d2431`; verified on disk |
| `internal/component/firewall/plugins/wireguard/{register,table,doctor,kernel_integration_linux_test}.go` and `yang/ze-firewall-wireguard-conf.yang` | Yes | Landed in `a6a62d2431`; verified on disk |
| `internal/component/config/infra/source_access_schema_test.go`, `internal/component/config/{children_blocks_test,service_children_test,dataplane_start_exclude_test}.go`, `internal/component/web/serviceblock/register.go` | Yes | Landed in `fa178b3f14` / `a6a62d2431`; verified on disk |
| 46 functional `.ci` files under `test/{parse,plugin,firewall,reload}/` | Yes | Verified on disk: 1 in `test/firewall/`, 8 in `test/parse/`, 36 in `test/plugin/`, 1 in `test/reload/` |
| `test/interop/scenarios/dns-resolver-dhcp-lan/ze.conf` | Yes | Verified on disk with `allow-from [ @lan ];` |
| `features/service-source-access-lists.md` & `website/changes/fragments/service-source-access-lists.md` | Yes | Verified on disk; `./le feature report feature service-source-access-lists` exits 0 |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-10, AC-24 | Shared `sourceaccess` policy semantics, LPM + deny-wins-ties, groups, host bits, dual-stack, refusal counters | `internal/core/sourceaccess/{policy,listener,regions}_test.go` and 8 `test/parse/source-access-*.ci` / `wireguard-*.ci` files |
| AC-11..AC-18, AC-20, AC-21, AC-23, AC-25 | All 17 socket services enforced, env listeners covered, exposure unchanged, forked parity, private parsers deleted | 26 `test/plugin/source-access-*.ci` + `dns-resolver-*.ci` + `as112-deny-from.ci` + `test/reload/source-access-reload.ci` (5/5 under 64-burner `stress-repro`) |
| AC-19 | Remote commit lockout guard across all surfaces + confirmed commit bypass | `internal/component/cli/commit_lockout_test.go`, `internal/core/sourceaccess/commit_guard_test.go`, `test/plugin/source-access-commit-lockout.ci` |
| AC-22, AC-32, AC-33, AC-35, AC-36 | Schema completeness, start-time service/children block exclusion, env-listener down gate, resolver scoped validator | `internal/component/config/infra/source_access_schema_test.go`, `cmd/ze/hub/source_access_test.go`, `test/plugin/source-access-start-*.ci` |
| AC-26..AC-31 | WireGuard reserved firewall table, Linux kernel enforcement, plane mismatch refusal at all 4 gates, `HoldsBoot`, doctor check | `internal/component/firewall/plugins/wireguard/{table,doctor,kernel_integration_linux}_test.go`, `test/firewall/wireguard-source-access.ci`, `test/parse/wireguard-source-access-backend-mismatch.ci`, `test/plugin/wireguard-source-access-start-refused.ci` |
| AC-37, AC-38 | Explicit `none` and `@quarantine` (`cidr [ none ]`) alone and beside real members | `test/parse/source-access-none-beside-member.ci`, `test/plugin/source-access-none.ci` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| SSH `allow-from`/`deny-from` at Accept | `test/plugin/source-access-ssh.ci` | Yes (exercises both `allow-from` and `deny-from` on SSH banner vs immediate close) |
| `@group` reference validation & shared group across services | `test/parse/source-access-unknown-group.ci`, `test/plugin/source-access-address-group.ci` | Yes (refusal + fix, and one `@noc` group shared by two services) |
| DNS resolver internal & forked with `@group` | `test/plugin/dns-resolver-acl-refused.ci`, `dns-resolver-deny-from.ci`, `source-access-resolver-external.ci` | Yes (internal + external process modes both verified) |
| Live reload policy swap without rebind | `test/reload/source-access-reload.ci` | Yes (established TCP session survives group edit; 5/5 under 64-burner stress) |
| Editor commit lockout guard & confirmed commit | `test/plugin/source-access-commit-lockout.ci` | Yes (plain lockout refused with fix; confirmed commit accepted) |
| WireGuard reserved firewall table & start mismatch refusal | `test/firewall/wireguard-source-access.ci`, `test/plugin/wireguard-source-access-start-refused.ci` | Yes (reserved table created/removed; `HoldsBoot` refuses start on VPP/kernel mismatch) |
| Start-time service/children block exclusion & env-listener gate | `test/plugin/source-access-start-unresolved.ci`, `source-access-start-env-listener-down.ci`, `source-access-start-coa-dropped.ci`, `source-access-start-hub-dropped.ci`, `source-access-start-resolver-empty.ci` | Yes (each failing block stays down under `doctor-service-not-started` while healthy services keep running) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1, A-8 | not needed / confirmed | WireGuard table owns its own sets; `bgp-bmp` declares `ConfigReads: ["policy"]` and works internal and forked |
| A-2, A-7, A-19, A-20, A-21, A-22 | confirmed | `internal/component/firewall/plugins/wireguard/` (`ProcessInternal`, `interface/wireguard` nested root, `HoldsBoot`, `TestWireguardSourceAccessDropsInKernel` on Linux `7.3.0-ze`) |
| A-3 | holds by construction | Socket check reads only accepted connection/datagram remote address |
| A-4, A-24 | confirmed | `forkedPluginSources` (`internal/component/plugin/ipc/source_access.go`), `test/plugin/source-access-plugin-hub.ci`, `test/plugin/source-access-start-hub-dropped.ci` |
| A-5, A-18 | confirmed | `cmd/ze/hub/{source_access,listener_migrate}.go`, `TestDroppedBlockKeepsSurfaceDown`, `test/plugin/source-access-env-listener.ci`, `source-access-start-env-listener-down.ci`, `test/reload/source-access-reload.ci` |
| A-6, A-25 | confirmed | `internal/component/l2tp/listener.go`, `internal/component/l2tp/plugins/authradius/config.go`, `test/plugin/source-access-l2tp.ci`, `source-access-start-coa-dropped.ci` |
| A-9, A-11, A-14, A-26, A-27 | confirmed | Landed foundation (`10243cd708`) + `test/parse/source-access-*.ci` + `test/plugin/source-access-start-{unresolved,malformed,quoted}.ci` |
| A-10, A-15, A-16, A-17 | confirmed | `source-access-empty-group-beside-member{-external,}.ci`, `TestRefusalCountedByReason`, canonical repo fixtures, always-on `policy` root |
| A-12, A-13 | confirmed | `internal/component/cli/commit_lockout_test.go`, `test/plugin/source-access-commit-lockout.ci` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Feature record & news fragment | `features/service-source-access-lists.md` (all 46 promoted `.ci` files; `./le feature report` clean), `website/changes/fragments/service-source-access-lists.md` | Yes |
| User guide & service guides (22 pages) | `docs/guide/source-access-lists.md` plus all in-scope service guides, `monitoring.md`, `configuration.md`, `authentication.md`, `firewall.md`, `plugins.md`, `migrating-from-vyos.md`, `health-checks.md`, `config-reload.md`, `dataplane-features.md` | Yes (`./le doc check all` clean) |
| Architecture, digests & comparison | `docs/architecture/config/yang-config-design.md`, `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, `docs/architecture/dns/{lan-resolver,as112,server-harness}.md`, `docs/plugin-development/metrics.md`, `ai/digests/dns-services.md`, `ai/INDEX.md`, `website/compare/nos.md` | Yes (`./le doc check all` clean) |
| No-change categories (CLI commands, RPCs, wire format, SDK, RFC behavior, test infra, route metadata) | No new CLI verb/RPC/wire opcode/SDK method added; existing DNS REFUSED and RFC 5176 CoA discard preserved | Yes |

## Core Insight

Who owns the socket determines where access enforcement belongs: every service whose socket Ze binds shares one zero-allocation in-process prefix-trie policy (`internal/core/sourceaccess`) delivered via config roots (`ConfigReads: ["policy"]`) so internal and forked processes enforce identical rules without kernel coupling, while WireGuard—whose UDP socket lives in the kernel—lowers the exact same prefix-trie winning regions into a reserved firewall table owned by `firewall-wireguard`. Routed to `docs/architecture/config/yang-config-design.md` ("Service source access lists") and `docs/guide/source-access-lists.md`.
