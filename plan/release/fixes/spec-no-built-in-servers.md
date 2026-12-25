# Spec: no-built-in-servers

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | config |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Ze today sends traffic to outside servers that the operator never named. The people who run those servers can complain, and removing a default needs no conversion code only before the first release |
| RFC gaps | - |
| Depends | `spec-outbound-source-address-explicit`. It makes the `source-address` type, the closed block on one leaf below a list entry, the shared dialer and UDP helper, and the `system name-server` list. It lands first. `plan/release/fixes/spec-start-from-an-accepted-configuration.md` replaces AC-6, AC-7 and AC-8 of `plan/release/fixes/spec-start-survives-a-refused-value.md` and owns what `ze start` does with a parse-refused value (section 2 and section 5); this spec has no phase-ordering dependency on it and may land before or after it |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-25 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Ze contacts servers that no line of the configuration names. A firewall rule on
an AS-SET asks `whois.radb.net`. `ze doctor` asks `pool.ntp.org` on every run. A
BGP page of the web interface asks Team Cymru for the name of each AS number.
Nothing tells the operator.

After this work, a server is contacted only when the configuration, or the
command the operator typed, names it. The known servers are offered by
completion, each with a comment that says what it is.

Thomas's words, from the decision page `docs/architecture/config/yang-config-design.md`:

| # | Words | How received |
|---|-------|--------------|
| 1 | "We should explicitly configure them but have autocomplete for the known one. By default no DNS servers or no whois server would be contacted without an explicit configuration from the client. So people running the services cannot complain that we are sending traffic to them" | recorded on the decision page |
| 2 | "For DNS, please make sure we list Google, Cloudflare and things like that and they should have a comment in the autocomplete. For something for the whois". An agent reads the last sentence as: the same for whois | voice-transcribed |
| 3 | "Agree. have the same rules, be consistent", said of IPsec peers. This spec applies the same consistency to each service, which is an agent's reading | recorded on the decision page |

Everything else in this spec is an agent's design. Two readings of his words are
marked where they appear: the shape of the setting for the AS name lookup
(section 5), and an image name typed with its registry (section 2).

Names resolved through the host's `resolv.conf` belong to
`plan/release/fixes/spec-names-never-through-resolv-conf.md`, not to this spec.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/config/yang-config-design.md` - the decisions of 2026-12-22, and how completion takes values and comments
  → Decision: no YANG `default` and no constant in code names an outside server.
  → Constraint: a suggestion refuses nothing. Any value the type admits stays valid.
- [ ] `docs/architecture/resolve.md` - the shared clients, the RIR files, and in `## Facts` the public DNS services
  → Constraint: a configuration that cannot be read stops the RIR refresh. It never falls back.
- [ ] `docs/architecture/irr-owner.md` - who fetches a list and what happens when a server is silent, and in `## Facts` what the whois servers run
  → Constraint: with PeeringDB silent and nothing bound, Ze uses the set `AS<number>` and marks it unconfirmed.
- [ ] `docs/architecture/address-group-owner.md` - country lists
  → Constraint: a country list needs the files of all five registries.
  → Constraint: a stored list belongs to the source it was built from. A changed source never uses it silently.
- [ ] `docs/architecture/container/image-store.md` - how a registry is reached
  → Constraint: the store judges its registry list in the container plugin's own configuration check.
- [ ] `docs/architecture/core-design.md` - Ze always starts
  → Constraint: a missing server never makes `ze start` exit.
- [ ] `docs/architecture/appliance/gokrazy-build-pins.md` - what the heartbeat program sends, in `## Facts`
  → Constraint: it contacts a server only with the option `-gus_server`.

**Key insights:**
- Only three YANG defaults name an outside host: `system irr server`, `system peeringdb url` and `ddos flowtriq api-base`. The others are Go constants. The PeeringDB address has three Go copies beside its YANG default.
- The IRR, address-group and Flowtriq plugins fill in the built-in server when none is written. They do not refuse its absence.
- The list of a country group is found through a digest of its five registry addresses. An address that is not written is filled in before the digest is made, so without the defaults the list of an old file is no longer found.
- The router's DNS, the LAN resolver, NTP, the update check, RPKI, BMP and flow export have no built-in server today.
- An old IRR record needs a server for its label only, so it can be converted with none.
- A country address group and `update resolve rir` share the five RIR addresses.
- Completion does not reach list keys, and it applies a single candidate without showing its comment. DNS servers are list keys once the parent spec lands.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/irr/yang/ze-irr-conf.yang`, `internal/plugins/irr/config.go` - the whois default, a second copy for the owner, and a third Go copy of the PeeringDB address (`defaultPeeringDBURL`)
- [ ] `internal/plugins/irr/legacy.go` - an old record without a server is converted under the configured one, which is the default when nothing is written. The server is only the recorded provider, and no query is sent
- [ ] `internal/component/resolve/irr/client.go` - an empty server becomes `whois.radb.net`
- [ ] `internal/component/resolve/irr/store/restore.go` - the same name, used as the provider of old records
- [ ] `internal/component/resolve/irr/rir.go`, `internal/component/resolve/cmd/rir.go` - the five published addresses, used for each registry with no entry. `update resolve rir` reads `url` only and does not see `file`. The names `WhoisRIPE`, `WhoisARIN`, `WhoisAPNIC`, `WhoisAFRINIC` and `WhoisLACNIC` are printed by `show resolve rir`, and nothing connects to them
- [ ] `internal/plugins/addressgroup/config.go`, `internal/plugins/addressgroup/register.go` - the same five for a country group, the entry checks, and the identity of the source (`countrySourceIdentity`)
- [ ] `internal/plugins/addressgroup/rir_store.go`, `internal/plugins/addressgroup/datasets.go`, `internal/plugins/addressgroup/owner.go` - each stored registry file records a digest of its own source; the stored list of a group does not. A refresh with unchanged prefixes moves only the `ValidatedAt` of the list. `update policy address-group` fetches the five files. It first releases the pause that `clear policy address-group` left (`refreshGroupNow`), and a commit that changes the source of a group releases it too (`installConfig`)
- [ ] `internal/plugins/addressgroup/command.go` - `show policy address-group` prints one row for each registry, with its address or file in `source`. It counts the prefixes of a list only when the stored source equals the configured one
- [ ] `internal/plugins/container/network/policy.go` - the container network check asks for the identity of the source of a group and gives no registry section. It uses only the error (`detectLiveDestinationTokens`)
- [ ] `internal/plugins/irr/register_interface_use.go` - registers the source leaf of `system irr` for the check that refuses an address of another network instance
- [ ] `internal/component/resolve/irr/store/dataset.go` - `NewDataset` passes the provider through `DatasetServer`, which refuses a parenthesis. `DecodeDataset` does not
- [ ] `internal/plugins/irr/command.go` - `update irr all`, `asn` and `as-set` release a hold first, then ask PeeringDB and the whois server
- [ ] `internal/component/cli/client/ai_config.go`, `internal/component/config/system/backend_package.go` - two AI addresses used on the engineer's computer, and the address of the release page, which is printed
- [ ] `internal/core/policygroup/consumer.go`, `internal/core/policygroup/pointer.go`, `internal/core/policygroup/source.go` - a stored list is used only when its source equals the wanted one exactly
- [ ] `internal/component/firewall/sourced_reader.go`, `internal/component/firewall/sourced_restore.go` - the firewall makes the same comparison itself five times, three in its reader and two in its restore, and holds back a table whose list is "not stored"
- [ ] `internal/plugins/addressgroup/fetch.go` - the correct pattern: names resolve through Ze's DNS client
- [ ] `internal/component/config/system/yang/ze-system-conf.yang`, `internal/component/config/system/system.go` - the PeeringDB default, twice
- [ ] `internal/component/resolve/cli/cmd_irr.go`, `internal/component/resolve/cli/cmd_peeringdb.go` - the offline commands with their defaults
- [ ] `internal/component/bgp/plugins/cmd/peer/prefix_update.go` - reads the PeeringDB address when the command runs
- [ ] `internal/plugins/ddos/flowtriq/config.go`, `internal/plugins/ddos/flowtriq/client.go` - the API address. The first uses it as the default of the setting and prints it in the `fix:` line of a refused address. The second prints it in the `fix:` line of a refused redirect, in two cases: the redirect is not https, or it does not end with the path of the request
- [ ] `internal/plugins/container/registry/reference.go`, `internal/plugins/container/imagestore/registry_list.go`, `internal/plugins/container/yang/ze-container-conf.yang` - a short name completes to `docker.io`, and a registry with no entry is reached
- [ ] `internal/plugins/ntp/doctor_clock_skew.go`, `internal/plugins/ntp/doctor.go` - the clock check asks `pool.ntp.org`; the client check asks the configured servers
- [ ] `internal/component/resolve/cymru/cymru.go`, `internal/component/web/decorator_asn.go` - the Team Cymru zones, twice
- [ ] `internal/component/lg/as_names.go`, `internal/component/command/pipe_origin.go` - the looking glass and `| origin`, which use them
- [ ] `cmd/ze/hub/main_system.go` - builds the clients once, IRR with an empty server
- [ ] `cmd/ze/hub/service_web.go` - `runWebOnly`, the web interface without a router, builds a second set of the same clients from settings written in the code
- [ ] `internal/component/api/rest/server.go` - the API page, whose Swagger UI could have asked an outside validator. It does not (section 7)
- [ ] `internal/component/config/yang/validator_registry.go`, `internal/plugins/irr/register_completion.go` - suggestions with a comment for each value
- [ ] `internal/component/cli/completer.go`, `internal/component/cli/model_keys.go`, `internal/component/web/assets/cli.js` - completion of list keys, and of a single candidate
- [ ] `internal/component/config/service_blocks.go`, `internal/component/config/tree_validators.go` - what start keeps, removes and refuses
- [ ] `internal/component/config/plugin_verify.go` - the candidate verifiers, which validate, commit and reload run and a start does not
- [ ] `internal/component/bgp/plugins/filter_irr/reference.go`, `internal/component/firewall/plugins/irr/config.go` - how each consumer finds the AS-SETs and AS numbers it names
- [ ] `deploy/appliance/ze/config.json`, `third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/cmd/heartbeat/heartbeat.go` - the heartbeat program of the appliance

**Behavior to preserve:**
- A server that the configuration names today is contacted exactly as today.
- Stored lists, tables and images stay in use when the configuration names no server for them. This includes a list converted from an old IRR record (section 2).
- A list stored from one source is never used for another one without a word.
- A short image name still completes to `docker.io`.
- Servers learned by DHCP, PPP and router advertisement stay in use. The network the operator joined names them (agent's reading).

**Behavior to change:**
- No default and no constant supplies a server that nobody named. The configuration that needs a server is refused without it.
- Completion offers the known servers with a comment.
- The clock check asks the configured time servers, or nobody.
- AS names are looked up only when `system asn-lookup` is written.
- At start, a stored country list is found when its source is not written, or written in part.
- An old IRR record is converted when no server is written, and its provider is recorded as unknown.
- A cleared country group stays cleared through a refused update, and through the commit that first writes its registries.
- `show irr` and `show policy address-group` print an empty server or source when none is written.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Suggestions | `internal/component/config/yang/validator_registry.go`, `RegisterSuggestion` | Offers values with a comment and refuses nothing | Uses it unchanged for every known server |
| Completion of list keys | `internal/component/cli/completer.go`, `listKeyCompletions` | Offers existing keys, enumerations and references | Extends: also offers the suggestions of the key leaf |
| Owner checks | `internal/component/config/tree_validators.go`, `RegisterScopedTreeValidator`, `RegisterEntryTreeValidator` | An owner refuses its own block, also when it is absent | Uses it for "this configuration needs a server", except for a country group |
| Candidate verifiers | `internal/component/config/plugin_verify.go`, `RegisterCandidateVerifier`, `RunCandidateVerifiers` | A check of the whole configuration at validate, commit and reload, and in the `ze doctor` check `config-semantics`. A start does not run it. `internal/component/vpp/register.go` is its one user | Uses it unchanged to refuse a country group whose registries are not written (section 2) |
| Identity of a stored list | `internal/core/policygroup/source.go`, `SourceIdentity` and its `Equal`; `internal/core/policygroup/consumer.go`, `ReadPointerForSource`; `internal/core/policygroup/pointer.go`, `Pointer` | A list is used only for a source equal to the one it was built from | Extends: a third state, "not fully written", which only a start accepts, and one function that every reader asks (section 2) |
| Digest of each registry file | `internal/plugins/addressgroup/rir_store.go`, `rirManifest` | Tells the address-group owner whose file is stored | Extends: the record of a country list carries the same digests |
| Closed block on one leaf | the parent spec, sections 4 and 5 | Keeps the entry at start, contacts nobody, reports the fix. One helper registers it together with the shared source check and the path for the network instance check | Uses the helper for each source leaf, `system irr` included, and closes the server leaf as well |
| Source address | the parent spec, sections 1 and 2 | One type, one reader, one dialer | Uses it on the five services listed below |
| Interest of an IRR consumer | `docs/architecture/irr-owner.md`, "Stored keys and notices" | Tells the owner at run time which sets are needed | Does not apply: it exists only after start, and the refusal happens at commit |
| Doctor report of a kept block | `doctor-service-not-started` | Reports what start left out, with the fix | Uses it unchanged for the server leaves. A country group is left out of nothing, so its report has the code `config-plugin-verify` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Ze has no built-in server. It contacts no outside service" | agrees | This spec implements it: no default and no constant supplies a server that nobody named, and section 1 says how that is checked and what only review can catch. Sections 4 to 6 cover the servers contacted without a setting |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Completion lists the well-known public DNS servers" | agrees | This spec implements it: section 3 lists the values, their comments and their sources |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Every service that contacts a configured server states the source address of its packets" | agrees | The five services of this spec gain the setting, with the parent's type and refusal |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "The source address of the row above is set on each server, not once for the service" | agrees | Each RIR file, each registry and each mirror has its own |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | Not touched: `spec-ipsec-local-address-explicit.md` owns it |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "When the same YANG structure or type is needed in two places, factor it into a reusable grouping or typedef" | agrees | The source comes from the shared grouping, and the DNS suggestions are one declaration used by both resolvers |
| docs/architecture/config/yang-config-design.md | List Key Completion | config/system | "For every other list the set of keys is" | departs | A list whose key declares suggestions also offers them, with their comments |
| docs/architecture/irr-owner.md | Configuration | irr | "`server` defaults to `whois.radb.net`" | departs | No default remains. The server is written |
| docs/architecture/irr-owner.md | Converting the firewall's stored lists | irr | "At its first pass the owner converts each one under the" | departs | With no server written, the record is converted all the same, and its provider is recorded as unknown |
| docs/architecture/resolve.md | Construction | resolve | "The IRR client takes an empty server and falls back to `whois.radb.net`" | departs | The daemon's client takes the server and source of `system irr`, and follows each commit |
| docs/architecture/resolve.md | Where the files are read from | resolve | "A registry with no block is read from the file it publishes" | departs | A registry with no entry is read from nowhere, and the refresh is refused |
| docs/architecture/address-group-owner.md | Member sources | addressgroup | "`irr.PublishedDelegationURLs()`" | departs | The published addresses become suggestions. A country group reads what the configuration names |
| docs/architecture/container/image-store.md | The fetch | container | "A registry with no entry is reached over verified TLS through the system roots" | departs | A registry with no entry is not reached, and the fetch gives the line to type |
| docs/architecture/container/image-store.md | Design decisions | container | "`ze doctor` warns when a container's writable layer or volume reaches 90% of its storage cap" | agrees | Not touched |
| docs/architecture/container/image-store.md | Design decisions | container | "For a container's writable layer near its cap, `ze doctor` proposes a larger cap first" | agrees | Not touched |
| docs/architecture/web-interface.md | LG AS names | lg | "Three answers (and graceful RBAC degradation)." | departs | A fourth answer is added: no lookup is configured. The number stands alone, with no warning |
| docs/guide/health-checks.md | Checks | ntp | "System clock vs `pool.ntp.org` (>5 min)" | departs | The check compares with the configured time servers, or asks nobody |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "we should use/store the hash of the yang we pre-compiled" | agrees | The changed YANG has a new hash, so the old cache is not used |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated file is committed |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "The interactive CLI and config editor follow shell key conventions" | agrees | Tab still completes. A value with a comment is shown before it is applied, as a list of candidates is |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "The settings a client gives feature X" | agrees | Each owner declares its setting and its suggestions, so a build without it has neither |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "offers adoption when it opens" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "The adoption offer is by identity (account and origin)" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Adopting requires the `config set` permission" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Only the sessions of the same user and the same origin" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "The config editor's session verbs are verb first" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "The allow and deny source lists of a service are checked by the service itself" | agrees | Those lists concern connections Ze receives |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "WireGuard, whose socket the kernel holds" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "is Ze's one named list of addresses and prefixes" | agrees | A server is one address or name, so it names no group |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | A country group without its files is refused at commit for that reason. At start its stored list is enforced |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "may stand alone in any address list and means nobody" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "A deny, drop or reject rule whose own address list is the literal" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "is superseded where it refuses a blocking rule naming a group" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Every named definition a config references by `@name` lives under `policy`" | agrees | The country group stays there |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "An address group names each source of its members by the form of its entries" | agrees | `country` keeps its form |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "A list may name a defined empty group alongside other members" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "A nonempty group with no address of the table" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "The longest matching prefix wins across service" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Equal-length matches on both service lists deny access" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "A management access change that would lock out the committing session" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | A country group whose files are not named stays defined at start. Only its download does not run |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Investigate chained set lookups and XFRM marks" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "An address group has at most one membership source among" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "accepts HTTP and HTTPS without a scheme warning" | agrees | Not touched: this concerns `url` lists |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Use the group-level `invert yes` modifier" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "Refuse inversion on an empty placeholder" | agrees | An inverted country group with no stored list has unavailable data. The firewall holds its table back |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "The 2026-12-12 row above is narrowed under the Linux" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "address-pair-group <name>" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "The two 2026-12-18 rows above are superseded" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "for the fixed MSS in firewall and policy routing rules" | agrees | Not touched |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "On a service that binds its own listeners (`service dns-resolver`, `environment mcp`, `l2tp auth radius`)" | agrees | All five services gaining `source-address` here (`system irr`, `system peeringdb`, `system rir delegation-source`, `ddos flowtriq`, `container registry` and its mirrors) are outbound-only with no listener, so they keep `<ip | auto>` |
| docs/architecture/config/yang-config-design.md | Design decisions | config/system | "The 2026-12-12 `policy` root protection row above stands with the earlier-configuration start path" | agrees | A country group whose registries are not written stays defined with no pruning. A refused value inside `policy` (such as a >16-character `country` value or a wrong country code) leads to the rescue of `spec-start-from-an-accepted-configuration.md` when an earlier accepted configuration exists, or exits 1 when none is in the store |
| docs/architecture/resolve.md | Design decisions | resolve | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | Not touched: `plan/release/fixes/spec-names-never-through-resolv-conf.md` owns the reads that remain |
| docs/architecture/resolve.md | Design decisions | resolve | "Ze CLI commands obtain their DNS servers from the local Ze configuration rather than from the host's DNS" | agrees | Not touched: `spec-names-never-through-resolv-conf.md` (landing after this spec and `spec-env-cli-layering-and-system-log.md`) moves offline `ze resolve` DNS onto local `ze.conf` / `--system-name-server` |
| docs/architecture/resolve.md | Design decisions | resolve | "Local CLI DNS configuration lives in the standard `ze.conf`" | agrees | Not touched: this spec adds no separate client-only DNS configuration file; `spec-names-never-through-resolv-conf.md` loads `system { name-server ...; }` from standard `ze.conf` |
| docs/features/dns-resolver.md | Design decisions | config/system | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | The same row, and the same answer |
| docs/architecture/bgp/filter-irr.md | Design decisions | filter_irr | "A peer filtered by IRR does not start until its list is downloaded" | agrees | This spec does not decide when a peer starts. A peer with no stored list and no server waits, once `plan/release/fixes/spec-bgp-peer-waits-for-filter-data.md` lands |
| docs/architecture/bgp/filter-irr.md | Design decisions | filter_irr | "Lists refresh at the configured interval" | agrees | With no server no refresh runs, the stored list stays, and the report appears |
| docs/architecture/address-group-owner.md | Design decisions | addressgroup | "with an address group: a list fed by DNS names" | agrees | Not touched: such a group already uses Ze's DNS client |
| docs/architecture/address-group-owner.md | Design decisions | addressgroup | "Move the bounded change log for sourced address groups" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | Each post-parse missing or unusable server or source leaf is a closed block, so it is reported and the start continues. Missing registry files of a country group are no finding of the start, and the log and `ze doctor` report them under one code. A value the YANG type refuses is refused at parse time and leads to the rescue of `spec-start-from-an-accepted-configuration.md` (or exit 1 when no earlier configuration can run) |
| docs/architecture/core-design.md | Design decisions | internal/core | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | No essential service loses configuration. A country group whose registries are not written stays defined, so no firewall rule is left out. A group with a refused value is never left out or kept empty: when a firewall rule names it, that leads to the rescue of `spec-start-from-an-accepted-configuration.md` when an earlier accepted configuration exists, or refuses the start with exit 1 when none is in the store |
| docs/architecture/core-design.md | Design decisions | internal/core | "ze keeps only the management plane running" | agrees | A missing server never makes a plugin refuse its configuration at start |
| docs/architecture/core-design.md | Design decisions | internal/core | "Keep existing plugin failure handling" | agrees | Kept |
| docs/architecture/core-design.md | Design decisions | internal/core | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | Not touched: a missing server is no data-plane mismatch |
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
| docs/architecture/core-design.md | Design decisions | internal/core | "reaches the peers without the reactor lock" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "An accepted configuration commit retries every BGP neighbour" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "Table-0 MPLS ingress pushes flow through" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Not touched: a profile contacts nobody |
| docs/architecture/core-design.md | Design decisions | internal/core | "A BGP prefix-list entry may name an address group" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | Not touched |
| docs/architecture/core-design.md | Design decisions | internal/core | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused" | agrees | This spec never leaves out a policy route. Parse-refused server, source, zone or `country` values lead to the rescue of `spec-start-from-an-accepted-configuration.md` (or exit 1 when no earlier version exists) |
| docs/architecture/core-design.md | Design decisions | internal/core | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | Post-parse missing or unusable server or source leaves stay closed at start (and missing RIR files leave a country group defined with its stored list). Parse-refused values (`system irr source-address here`, 182-char `system asn-lookup zone`, >16-char `country`) and post-parse removal of an invalid country group referenced by a firewall rule lead to the rescue under `doctor-config-rescue` when an earlier accepted configuration exists, or exit 1 when none is in the store |
| docs/architecture/web-interface.md | Design decisions | web, lg | "No default: refuse to start Looking Glass unless auth-mode" | agrees | Not touched |
| docs/architecture/web-interface.md | Design decisions | web, lg | "Login form + session cookie" | agrees | Not touched |
| docs/architecture/web-interface.md | Design decisions | web, lg | "Gate the JSON API under the same per-user authentication" | agrees | Not touched |
| docs/architecture/web-interface.md | Design decisions | web, lg | "Enforce each authenticated user's RBAC profile" | agrees | The AS name is still asked under the caller's own profile |
| docs/architecture/web-interface.md | Design decisions | web, lg | "A browser that presents no credential to the web UI" | agrees | Not touched |
| docs/architecture/web-interface.md | Design decisions | web, lg | "The shared-secret authentication mode" | agrees | Not touched |
| docs/architecture/web-interface.md | Design decisions | web, lg | "The looking glass is a public service" | agrees | A public page no longer makes the router send queries, unless the operator wrote the lookup |
| docs/architecture/web-interface.md | Design decisions | web, lg | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "a command path names the subject and stops" | agrees | No path changes |
| docs/architecture/api/commands.md | Design decisions | command | "It may narrow that answer, extend it, transform it" | agrees | `\| origin` still extends the answer, when the lookup is written |
| docs/architecture/api/commands.md | Design decisions | command | "reserve storage for its restart marker before it is needed" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "a record holding scalar keys beside a nested list renders" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "are retired into `show bgp`" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "are declarative through configuration editing" | agrees | Every server is written in the configuration |
| docs/architecture/api/commands.md | Design decisions | command | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "Each operational subject owns one rich, logically nested data tree" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "are standard pipe commands across subjects" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "fits the terminal horizontally" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "Identity-keyed maps no longer exist in" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "Carry both fields with distinct meanings on all five" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "Uniform route payload shape and pipe lookup" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "declares one default selector: one of its" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "When the one word typed after a command names a view that command registers" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "A word left over after a command's declared grammar" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "Every command declares, for each of its" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "key has the BGP address family as its type" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | `ze resolve irr` without a server is refused with no transition |
| docs/architecture/api/commands.md | Design decisions | command | "A command may not register a view" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "A configured object whose name is the word of a child command" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "is an IP form and only an IP form" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "is pre-processing: it narrows the command's own data" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "The BGP peers are their own subject" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "answers the peer rows themselves, a list, not the overview record" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "answers the BGP summary as the summary command of the other NOSes does" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "the state cell of each peer of" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "A transition row of" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | No key is added |
| docs/architecture/api/commands.md | Design decisions | command | "the default key is `name`" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "we also want to be able to filter per the destination ip (ip)" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "selects peers in remote AS 65001" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "selects a configured name only" | agrees | Not touched |
| docs/architecture/api/commands.md | Design decisions | command | "A named commit holds announcements through its own action" | agrees | Not touched |
| docs/architecture/aaa-tacacs.md | Design decisions | config/system, command | "A RADIUS or TACACS+ server that stops answering is handled as Nokia SR OS handles it" | agrees | Not touched: Ze has no built-in RADIUS or TACACS+ server |
| docs/architecture/plugin/plugin-system.md | Design decisions | ntp, ddos | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | Not touched |
| docs/architecture/plugin/feature-gates.md | Design decisions | cmd/ze/hub | "is a dependent gate of `ze_bgp`" | agrees | Not touched |
| docs/architecture/plugin/feature-gates.md | Design decisions | cmd/ze/hub | "Every shipped optional feature is default-on and compile-out-able" | agrees | A feature that is compiled in contacts nobody until it is configured |
| docs/architecture/plugin/rib-storage-design.md | Design decisions | command | "The RIB owes no order between different prefixes it sends together" | agrees | Not touched |
| docs/architecture/hub-architecture.md | Design decisions | cmd/ze/hub | "Start interfaces first, then configured SSH independently of BGP" | agrees | Not touched |
| docs/architecture/hub-architecture.md | Design decisions | cmd/ze/hub | "Start eligible routing protocols in ascending order of configured" | agrees | Not touched |
| docs/architecture/hub-architecture.md | Design decisions | cmd/ze/hub | "Start configured SSH without waiting for VPP firewall programming" | agrees | Not touched |
| docs/architecture/hub-architecture.md | Design decisions | cmd/ze/hub | "Stagger eligible routing protocol starts by one second" | agrees | Not touched |
| docs/architecture/hub-architecture.md | Design decisions | cmd/ze/hub | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | Not touched |
| docs/architecture/hub-architecture.md | Design decisions | cmd/ze/hub | "Order BGP in the routing configuration apply sequence by" | agrees | Not touched |
| docs/features/interfaces.md | Design decisions | ntp | "claims every discovered device by default" | agrees | Not touched |
| docs/features/interfaces.md | Design decisions | ntp | "takes only an explicit answer" | agrees | Not touched |
| docs/features/interfaces.md | Design decisions | ntp | "are declarative through configuration" | agrees | Not touched |
| docs/architecture/testing/interop.md | Design decisions | command, container | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No scenario needs another capability |
| docs/architecture/testing/interop.md | Design decisions | command, container | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| docs/architecture/testing/interop.md | Design decisions | command, container | "Repair the scoped VPN helper startup race in spec #4" | agrees | Not touched |
| docs/architecture/appliance/self-update.md | Design decisions | config/system | "The automatic update is for Linux only" | agrees | Not touched: the update check has no built-in server |
| docs/architecture/config/system-update.md | Design decisions | config/system | "A Ze release is named YY.WW.DR" | agrees | Not touched |
| docs/architecture/config/system-update.md | Design decisions | config/system | "is the build's number within its UTC day" | agrees | Not touched |
| docs/architecture/config/syntax.md | Design decisions | config/system | "The short form at the edge of the tree is a screen display only" | agrees | Not touched |
| docs/architecture/config/syntax.md | Design decisions | config/system | "A list the printer groups into one multi-entry block" | agrees | The five RIR entries print by the ordinary rules |
| docs/architecture/config/syntax.md | Design decisions | config/system | "A validation hint whose line is the line that opens a context" | agrees | A refusal for an absent block has no line and names the path |
| docs/architecture/config/syntax.md | Design decisions | config/system | "A deactivated list entry never shares its key with another entry of the same list" | agrees | A deactivated entry counts as absent, so its server is not contacted |
| docs/architecture/config/syntax.md | Design decisions | config/system | "refuses a config name the folder's store holds as a stored config" | agrees | Not touched |
| docs/architecture/config/syntax.md | Design decisions | config/system | "of a BGP peer, a group and a dynamic group holds `password` alone" | agrees | Not touched |
| docs/architecture/config/syntax.md | Design decisions | config/system | "A BGP configuration where the address of a single peer is inside the `range` of a dynamic group is refused" | agrees | Not touched: this spec changes no BGP peer or dynamic group rule |
| docs/architecture/api/process-protocol.md | Design decisions | config/system | "Every engine operation names the message it carries" | agrees | Not touched: the lookup of a forked plugin uses the operation that exists |
| docs/architecture/api/process-protocol.md | Design decisions | config/system | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Not touched |
| docs/architecture/api/process-protocol.md | Design decisions | config/system | "a plugin that only an optional dependency edge loads" | agrees | Not touched |
| docs/architecture/api/process-protocol.md | Design decisions | config/system | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Not touched |
| docs/architecture/cli/command-completion.md | Design decisions | cli | "key that declares a value check completes its value from that declaration" | agrees | List keys of the configuration follow the same principle here |
| docs/architecture/api/architecture.md | Design decisions | cli, web | "modifies an existing config line" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | cli, web | "Everything on the bus is a participant named by its configuration path" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | cli, web | "list written on a participant replaces the destinations" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | cli, web | "list limits who may address a participant" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | cli, web | "A send and a receive allow-list of message names" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | cli, web | "compile into one filter per participant" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | cli, web | "The bus does not arbitrate between participants" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | cli, web | "One display shows every registered default beside what the operator wrote" | agrees | No default server is left to show |
| docs/architecture/api/architecture.md | Design decisions | cli, web | "Keep allowing plaintext gNMI on loopback" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | cli, web | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | cli, web | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | cli, web | "An origin NLRI that carries an explicit `path-information`" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | cli, web | "The dissemination role graph is compiled once per input generation" | agrees | Not touched |
| docs/architecture/api/architecture.md | Design decisions | cli, web | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | The commit has the same refusal on each interface |
| docs/architecture/storage-backends.md | Design decisions | cli | "Configuration restore uses the active saved filter records" | agrees | The records of the backup are used as they are. An old record with no provider is restored with its provider unknown, and is not attributed to a server nobody named |
| docs/architecture/storage-backends.md | Design decisions | cli | "During a live configuration restore, stage the selected configuration" | agrees | A restored file that needs a server and names none is refused, as a commit is |
| docs/architecture/storage-backends.md | Design decisions | cli | "Keep the BGP graceful-restart marker beside the database" | agrees | Not touched |
| docs/architecture/fleet-config.md | Design decisions | cli | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | Not touched |
| docs/architecture/fleet-config.md | Design decisions | cli | "Allow first provisioning and later edits from the device" | agrees | Not touched: the operator names the hub at first provisioning |
| docs/architecture/cli/command-namespacing.md | Design decisions | cli | "The token-position rule for operational commands stays unchanged" | agrees | Not touched |
| docs/architecture/cli/command-namespacing.md | Design decisions | cli | "The BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | Not touched |
| docs/architecture/fleet-interface.md | Design decisions | web | "The proposed alarm defaults apply together" | agrees | Not touched |
| docs/architecture/fleet-interface.md | Design decisions | web | "Thomas chose the following rule for Resource high at reconnect" | agrees | Not touched |
| docs/architecture/fleet-interface.md | Design decisions | web | "When a critical alarm becomes visible again" | agrees | Not touched |
| docs/architecture/fleet-interface.md | Design decisions | web | "For Force complete on a staged rollout" | agrees | Not touched |
| docs/architecture/fleet-interface.md | Design decisions | web | "Add the device Alarms tab" | agrees | Not touched |
| docs/architecture/fleet-interface.md | Design decisions | web | "Do not build the fleet interface in ze by default" | agrees | Not touched |
| docs/architecture/pki/tls-listeners.md | Design decisions | web | "The looking glass may serve plain HTTP" | agrees | Not touched |
| docs/architecture/pki/tls-listeners.md | Design decisions | web | "The web and looking glass use the shared `listenerTLSMaterial` precedence" | agrees | Not touched |
| docs/architecture/pki/tls-listeners.md | Design decisions | web | "A certificate that cannot be presented never stops ze from starting" | agrees | A missing server follows the same principle |
| docs/architecture/pki/tls-listeners.md | Design decisions | web | "In `open` mode the RFC 8522 API" | agrees | Not touched |
| docs/architecture/mcp/overview.md | Design decisions | command | "MCP gives no access to a caller that did not log in" | agrees | Not touched |
| docs/architecture/exabgp-bridge.md | Design decisions | command | "answers a route refresh the way ExaBGP does" | agrees | Not touched |
| docs/architecture/exabgp-bridge.md | Design decisions | command | "Use the 5.0 format for API 4 neighbor inspection" | agrees | Not touched |
| docs/architecture/exabgp-bridge.md | Design decisions | command | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | Not touched |
| docs/architecture/exabgp-bridge.md | Design decisions | command | "The routes of a migrated ExaBGP script skip the RIB" | agrees | Not touched |
| docs/architecture/exabgp-bridge.md | Design decisions | command | "ExaBGP wrapper endpoints request `base64`" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | command | "An install of Ze that is not a package lives under /usr/local" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | command | "The launcher runs the latest installed version" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | command | "The systemd unit that ze install systemd writes runs the launcher" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | command | "Old versions are kept: installing a version removes no other" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | command | "The version commands take the spelling the CLI grammar requires" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | command | "There is no install.sh" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | command | "Ze does not require root to run" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | command | "A first-release version directory holds ze alone" | agrees | Not touched |
| docs/architecture/cli/plugin-modes.md | Design decisions | command | "On vendor Linux kernels, the generated ze.service unit emits" | agrees | Not touched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | firewall/plugins/irr | "Static policy groups hold values without per-entry expiry" | agrees | Not touched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | firewall/plugins/irr | "All firewall tables referencing a dynamic policy group share its learned addresses" | agrees | Not touched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | firewall/plugins/irr | "Refresh the shared expiry of a learned address" | agrees | Not touched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | firewall/plugins/irr | "The 2026-12-13 cross-table row above is narrowed" | agrees | Not touched |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | firewall/plugins/irr | "Preserve learned `dynamic` group entries" | agrees | Not touched |
| standards/rfc/full/rfc1035.txt | 2.3.4. Size limits | resolve | "255 octets or less" | agrees | The zone of the AS lookup is limited to 181 characters, so the longest name Ze builds from it, the origin of an IPv6 address, stays within the limit |
| standards/rfc/full/rfc7950.txt | 7.6.1.  The leaf's Default Value | cmd/ze/hub | "is the value that the server uses if the" | agrees | A YANG default is used when the operator wrote nothing, so a leaf that names an outside server has none |
| docs/architecture/provisioning/image-server.md | Design decisions | cmd/ze/hub | "An enabled image server names the interfaces it listens on" | agrees | Not touched. Its reason, that nothing happens which the operator did not write, is the reason of this spec too |
| docs/architecture/config/environment.md | Design decisions | cli, cmd/ze/hub | "Whenever a setting has an environment variable, precedence is strictly: (1) environment variable, (2) command-line option, (3) configuration" | agrees | Not touched: this spec adds no environment-variable setting (superseded by the third 2026-12-24 row below) |
| docs/architecture/config/environment.md | Design decisions | cli, cmd/ze/hub | "Configuration settings remain in their own configuration blocks rather than being placed under `environment { ... }`" | agrees | Every server and source setting stays in its own configuration block (`system`, `ddos`, `container`); none moves under `environment { ... }` |
| docs/architecture/config/environment.md | Design decisions | cli, cmd/ze/hub | "The precedence order in the first 2026-12-24 row above is superseded: precedence is strictly (1) command-line option, (2) environment variable, (3) configuration" | agrees | Not touched: this spec adds no environment-variable setting or CLI flag override layering |
| docs/architecture/config/environment.md | Design decisions | cli, cmd/ze/hub | "An environment-only bootstrap variable (with its automatic matching command-line option under `CLI > env` precedence, beside existing `ze.config.dir`)" | agrees | Not touched: this spec adds no default-config-file selector |
| docs/architecture/config/environment.md | Design decisions | cli, cmd/ze/hub | "Syslog accepts hostnames as well as addresses (resolving them through Ze's own DNS client once available, never via `/etc/resolv.conf`)" | agrees | Not touched: syslog hostname resolution and buffering belong to `spec-names-never-through-resolv-conf.md` and `spec-env-cli-layering-and-system-log.md` |
| docs/architecture/config/environment.md | Design decisions | cli, cmd/ze/hub | "Logging configuration lives under `system { log { ... } }` (outside `environment { ... }`), organized by output type" | agrees | Not touched: this spec adds no logging or subsystem-name setting |
| docs/architecture/config/environment.md | Design decisions | cli, cmd/ze/hub | "`system { log { syslog { ... } } }` supports multiple syslog hosts" | agrees | Not touched: this spec touches no syslog configuration or ExaBGP logging compatibility |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The configuration text: the server and `source-address` statements of section 2, and `system asn-lookup zone`.
- The commands `resolve irr`, `resolve peeringdb`, `resolve cymru`, `update irr all`, `update irr asn`, `update irr as-set`, `update policy address-group <group>`, `update resolve rir`, `update bgp peer <selector> prefix` and `create container image`, and the offline forms `ze resolve irr`, `ze resolve peeringdb` and `ze resolve cymru`.

### Transformation Path
1. The editor asks the schema for the suggestions of a leaf or of a list key, and shows each value with its comment.
2. At validate, commit and reload the owner asks whether the configuration needs its server. When it does and the server or its source is absent, the configuration is refused. For a country group the candidate verifier of its owner asks this.
3. At start the same finding on a server leaf keeps the configuration, and the report gives the fix. For a country group the start has no such finding: the owner reports the missing registries itself, and a stored list is matched by what the file does write.
4. The owner builds its client from the server and source it was given. With none it builds no client.
5. The shared dialer of the parent spec connects from the written source.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config to plugin | The delivered section carries the server, or no server leaf at all | No |
| Address-group owner to firewall | The stored record of a country list carries the digest of each registry, and the firewall reads it with the shared function | No |
| Looking glass to resolve component | The command's refusal says that no lookup is configured, apart from a failed lookup | No |

### Changed-Wire Census

**Search evidence:** searched `internal`, `cmd`, `pkg` and `test` for `asn-name`, `asn.cymru.com`, `ReadPointerForSource` and `.Source.Equal(`, and `internal` and `cmd` for `DefaultServer` and `NewRestoreReader`. Positive control: `asn.cymru.com` was found at both of its writers, `cymru.go` and `decorator_asn.go`. No packet format changes. One answer between components gains a case, one stored record gains an optional field, and the provider in a stored IRR list gains one value.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| answer of `resolve cymru asn-name` | writer | `internal/component/resolve/cmd/resolve.go` (`handleCymruASNName`) | Answers a name, `(unknown)` or an error | Changes: a distinct refusal when no zone is configured |
| answer of `resolve cymru asn-name` | reader | `internal/component/lg/as_names.go` (`ask`) | Treats a denied permission apart from an error | Changes: the new refusal is treated like the denied permission, a bare number and no warning |
| Team Cymru TXT query | writer | `internal/component/resolve/cymru/cymru.go` (`LookupASNName`, `buildOrigin4Query`, `buildOrigin6Query`); `internal/component/web/decorator_asn.go` (`Decorate`) | Each builds the name from the zone | Changes: the zone comes from the configuration, and the second writer is removed. With `asn.cymru.com` the query is the same |
| Team Cymru TXT query | reader | Team Cymru, outside this repository; `le mock cymru` in the tests | Answers `AS<n>.asn.cymru.com` | Preserved format |
| stored record `meta/address-group/set/<group>` | writer | `internal/plugins/addressgroup/datasets.go`, through `internal/core/policygroup/pointer.go` (`EncodePointer`) | Holds one digest for the five registries | Changes: a country list also holds the digest of each registry. The field is optional |
| stored record `meta/address-group/set/<group>` | reader | `internal/core/policygroup/pointer.go` (`DecodePointer`), called by the firewall reader, its restore, and the address-group owner | Reads the record as JSON | Preserved: a record without the field is read as today, and completed by the owner at start |
| stored IRR list `meta/irr-data/<server>/<as-set>/<digest>` and its pointer | writer | `internal/plugins/irr/datasets.go` (`writeDataset`), called by `internal/plugins/irr/legacy.go` (`convertLegacyEntry`); `internal/component/resolve/irr/store/restore.go` (`restoreLegacySet`) | Each writes the configured or built-in server as the provider of an old record | Changes: the provider is `(unknown)` when no server is written, and `store.NewDataset`, which refuses that text today, gains a case for it. The format is the same |
| stored IRR list `meta/irr-data/<server>/<as-set>/<digest>` and its pointer | reader | `internal/component/resolve/irr/store/consumer.go` (`ReadPointer`, `ReadDataset`), called by the firewall and BGP filters; `internal/plugins/irr/datasets.go` (`readDataset`) | The filters find a list by its AS-SET and do not judge the provider. The owner compares the provider with the configured server | Preserved: to the owner, an unknown provider is another server |

### Integration Points
- `RegisterSuggestion` - each owner declares its known servers once.
- `RegisterScopedTreeValidator` and `RegisterEntryTreeValidator` - each owner's check of its own server.
- `RegisterCandidateVerifier` - the address-group owner's refusal of a country group whose registries are not written. It runs everywhere but at start.
- The one helper of the parent spec - registers the shared source check and the closed leaf together, for each source leaf of this spec, `system irr` included. The server leaf is registered as a closed block beside it.
- `NewIRR`, `NewPeeringDB`, `cymru.New` - take what the configuration says, and an empty server is an error.
- `plan/release/fixes/spec-bgp-peer-waits-for-filter-data.md` - decides what a peer does while its list is absent.
- `plan/release/fixes/spec-names-never-through-resolv-conf.md` - lands after this spec. The order is `spec-outbound-source-address-explicit.md`, then this spec, then `spec-env-cli-layering-and-system-log.md`, then `spec-names-never-through-resolv-conf.md` (which moves offline `ze resolve` DNS to local `ze.conf` / `--system-name-server`). So this spec prints the lines of `ze resolve irr` and `ze resolve peeringdb` without `--system-name-server`, and they work when it lands. The names spec then changes both lines (its section 4) and the test `resolve-offline-needs-server`.
- `plan/release/fixes/spec-start-from-an-accepted-configuration.md` - replaces AC-6, AC-7 and AC-8 of `plan/release/fixes/spec-start-survives-a-refused-value.md` and owns what `ze start` does with a parse-refused value: `parseTreeWithYANG` refuses it before service blocks run, leading to the rescue (`doctor-config-rescue`) when an earlier accepted configuration exists, or exiting 1 when no earlier version is in the store.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | Verified at implementation: every client is built from the configuration, and the tests of AC-2 (c) show that none falls back |
| No unintended coupling (components stay isolated) | No | The IRR owner names no consumer: each consumer declares its own references. `policygroup` and the firewall name neither countries nor registries |
| No duplicated functionality (extends existing, does not recreate) | No | One declaration for each known server, and the second Team Cymru parser goes |
| Zero-copy preserved where applicable (refs, not copies) | No | No packet path changes |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | Suggestions, checks and closed leaves are registered by each owner |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | Searched `validator_registry.go`, `tree_validators.go` and `service_blocks.go`: all three are registries. The completer reads the schema |

## The design

### 1. The rule

A server is contacted when one of three names it: the configuration, the command
the operator typed, or the network the router joined (DHCP, PPP, router
advertisement). The third is an agent's reading: those servers come from the
operator's own provider, and Ze uses them today.

Each known server is written in one place in the code, as a suggestion, by the
owner of the setting. Three readers may use it: completion, the `fix:` line of a
refusal, and a developer command that names it. Each reads that one declaration
and writes no copy. No suggestion is passed to a client.

**How this is checked.** No test can decide from a string alone that it names an
outside server: a help example, a metric name and a reserved address have the
same form. AC-2 therefore makes three smaller checks, and each has an exact rule.

(a) **No YANG default names an outside host.** `TestNoDefaultNamesAnOutsideHost`
reads every `default` of the compiled schema. A default fails in three cases:

- it holds `://`
- it is an IP address, with or without a port, that is neither a loopback nor the unspecified address
- it has the form of a host name, with or without a port: only letters, digits, hyphens and dots, at least one dot, and a last part of letters only

Two defaults are excepted by name, `192.175.48.1` and `2620:4f:8000::1` of AS112,
because Ze itself answers on them. Three defaults fail today: the three this spec
removes.

(b) **A known server is written once.** `TestKnownServersAreOnlySuggested` holds
the list of the settings of section 3 and asks each for its suggestions. It fails
when a setting offers none. It then reads the string literals of the Go files and
the text of the `.templ` files under `cmd`, `pkg` and `internal`. A value may
appear in its declaration and in the places below, and nowhere else. It appears in
a text when no letter or digit stands directly before or after it. The test also
fails when a place below no longer holds its value.

| Value | Other place | Why it stays |
|-------|-------------|--------------|
| `docker.io`, inside `index.docker.io` and `registry-1.docker.io` | `internal/plugins/container/registry/reference.go`, `hubAlias` and `hubEndpoint` | The first is an older spelling an operator may type, and is rewritten to `docker.io`. The second is the host that serves the `docker.io` the operator wrote. The declaration is `hubName` in the same file |
| `docker.io` | `internal/plugins/container/imagestore/registry_list.go`, `checkRegistryName` | The refusal of a wrong registry name says how the public hub is written |
| `8.8.8.8`, `rr.ntt.net` | the help of `ze resolve`: `main.go`, `cmd_dns.go`, `cmd_cymru.go` and `cmd_irr.go` in `internal/component/resolve/cli` | Examples of what to type |
| `asn.cymru.com` | the help of `ze resolve cymru`: `main.go` and `cmd_cymru.go` in `internal/component/resolve/cli` | The examples need `--zone`, and an operator can run them only with a zone that answers. Phase 6 adds this place together with `--zone` |
| `1.1.1.1` | `internal/component/config/cli/cmd_completion.go`, `internal/plugins/help/help_ai.go` | Examples: the address of a peer, and a next hop |

The test does not read comments, YANG descriptions, test files, or generated Go
files, whose source is the YANG and the templates. It leaves out four trees that
are not part of the daemon: `internal/le`, `internal/test`, `internal/analyze` and
`internal/appliance`.

(c) **Nothing falls back.** Each client, plugin or command that used a built-in
server refuses an empty one. The clock check, the AS names on a page, and a
container that waits for its image have nobody to refuse: they contact nobody.

| Service | Criteria | Tests |
|---------|----------|-------|
| IRR whois | AC-3, AC-10, AC-12 | `TestEmptyServerIsRefused`, `irr-server-required`, `irr-start-without-server` |
| PeeringDB | AC-5, AC-10, AC-13 | `TestEmptyServerIsRefused`, `peeringdb-url-required`, `peeringdb-start-without-url` |
| RIR files | AC-6, AC-10, AC-14 | `TestCountryGroupNamesMissingRegistries`, `rir-files-required`, `country-start-without-files`, `resolve-commands-need-server` |
| Flowtriq | AC-7, AC-15 | `TestEmptyServerIsRefused`, `flowtriq-address-required`, `flowtriq-start-without-address` |
| Container registry | AC-8, AC-16 | `registry-entry-required`, `container-start-without-registry` |
| Team Cymru | AC-22 | `TestEmptyServerIsRefused`, `TestASNLookupZone`, `asn-lookup-absent` |
| Clock check | AC-20 | `TestClockSkewAsksConfiguredServers`, `doctor-clock-configured-server` |
| `ze resolve` | AC-11 | `resolve-offline-needs-server` |
| Web interface without a router | AC-31 | `TestWebOnlyBuildsNoOutsideClient`, `web-only-contacts-nobody` |

**What these checks do not catch.** Review has to find these, and the Critical
Review Checklist asks for each:

- a new built-in server that is no suggestion, for example a constant that a later feature brings with it
- a new setting that suggests servers and is not added to the list of (b)
- a new client that is given a suggestion through its declaration

AC-1 records what a router with a default configuration sends, whatever code
sends it. It covers the features that configuration uses, and no others.

A command that names a server allows contact with it, and does not say from
which address. An image typed with its registry, for example
`registry.example.net/app`, names the server only, so it still needs the entry
`container registry registry.example.net source-address`. This is an agent's
reading of two decisions together: the operator names the server, and every
service states the source address of its packets. The offline `ze resolve`
commands run on the operator's own computer without a configuration, so they
have no such entry.

A server that a named server points to is part of the same request: the token
service or the download host that a container registry gives in its answer.
`## Facts` of `docs/architecture/resolve.md` holds what the registry protocol says
of both, and which hosts serve `docker.io`.

### 2. What the operator writes, and when it is missing

`source-address` follows the parent spec: an address or `auto`, beside each
server. This table is the inventory.

| Service | Text the operator writes | Needed when |
|---------|--------------------------|-------------|
| IRR whois | `system irr server`, `source-address` | A BGP or firewall IRR filter names an AS-SET or an AS number |
| PeeringDB | `system peeringdb url`, `source-address` | An IRR filter names an AS number without its AS-SET, or runs on the AS number of a BGP session. `update bgp peer <selector> prefix` needs it when it runs |
| RIR files | `system rir delegation-source <registry> url`, `source-address`, or `file` | A `country` address group: all five registries. `update resolve rir` needs all five `url` when it runs |
| Flowtriq | `ddos flowtriq api-base`, `source-address` | `enabled true` |
| Container registry | `container registry <host> source-address`, and `mirror source-address` when a mirror is written | An image is downloaded. Naming an image in the configuration contacts nobody |
| AS name lookup | `system asn-lookup zone` | Never at commit. Without it Ze shows bare AS numbers |
| Router DNS, LAN resolver, NTP | the server entries of the parent spec | They have no built-in server today, and gain completion here |

```text
system {
    irr { server whois.radb.net; source-address auto; }
    peeringdb { url "https://www.peeringdb.com"; source-address auto; }
    rir {
        delegation-source ripencc { url "https://ftp.ripe.net/pub/stats/ripencc/delegated-ripencc-extended-latest"; source-address auto; }
        delegation-source arin { url "https://ftp.arin.net/pub/stats/arin/delegated-arin-extended-latest"; source-address auto; }
        delegation-source apnic { url "https://ftp.apnic.net/pub/stats/apnic/delegated-apnic-extended-latest"; source-address auto; }
        delegation-source afrinic { url "https://ftp.afrinic.net/pub/stats/afrinic/delegated-afrinic-extended-latest"; source-address auto; }
        delegation-source lacnic { url "https://ftp.lacnic.net/pub/stats/lacnic/delegated-lacnic-extended-latest"; source-address auto; }
    }
    asn-lookup { zone asn.cymru.com; }
}
ddos { flowtriq { enabled true; api-key "k"; node-uuid "u"; api-base "https://flowtriq.com/api/v1"; source-address auto; } }
container { registry docker.io { source-address auto; } }
```

**One condition for both leaves.** When a server is needed, the server and its
source are both required, and one refusal prints a line for each that is missing.
A block that names one of the two is completed even when nothing needs it yet. A
block that names neither, for example `system irr refresh-interval 7200` alone,
is accepted. A RIR entry with `file` needs no source.

```text
error: system irr: server and source-address are not set, and firewall table wan names AS-EXAMPLE
  why: Ze contacts no whois server that the configuration does not name
  fix: set system irr server whois.radb.net
       set system irr source-address auto
```

```text
error: policy address-group blocked: country needs the files of arin and lacnic, and the configuration names no source for them
  why: Ze contacts no registry that the configuration does not name
  fix: set system rir delegation-source arin url https://ftp.arin.net/pub/stats/arin/delegated-arin-extended-latest
       set system rir delegation-source arin source-address auto
       set system rir delegation-source lacnic url https://ftp.lacnic.net/pub/stats/lacnic/delegated-lacnic-extended-latest
       set system rir delegation-source lacnic source-address auto
```

```text
error: ddos flowtriq: api-base and source-address are not set
  why: Ze posts incidents only to the address the configuration names
  fix: set ddos flowtriq api-base https://flowtriq.com/api/v1
       set ddos flowtriq source-address auto
```

For PeeringDB the lines are `set system peeringdb url https://www.peeringdb.com`
and `set system peeringdb source-address auto`.

**Who knows that IRR is needed.** The BGP and firewall filters each declare, from
their own `init()`, a function that says whether a configuration names an AS-SET
or a bare AS number, and where. The declaration lives beside the stored values
that both already read. The IRR owner's check asks the declared functions, so it
names no consumer.

**Commands.** A daemon command uses the running configuration, so a commit takes
effect with no restart.

| Command | With no server configured |
|---------|---------------------------|
| `resolve irr`, `resolve peeringdb`, `update resolve rir`, `update bgp peer <selector> prefix` | Refused with the `set` lines above. The stored RIR table and the prefix limits do not change |
| `update irr all`, `update irr asn <n>`, `update irr as-set <name>` | Refused with the two `set system irr` lines, before anything changes: every stored list and binding stays, and so does the hold that a `clear irr` left. `update irr asn` asks PeeringDB as well, so it needs that address too, and `update irr all` needs it when a filter names an AS number |
| `update policy address-group <group>`, when the group is a `country` list | Refused, naming each registry that is not written and its two lines, as at commit. No registry is contacted, not even one that is written, and the stored list does not change. The refusal comes before anything else, so a group that `clear policy address-group` emptied stays empty and paused. A group with another source is not affected |
| `resolve cymru`, and any command with `\| origin` | Refused: `fix: set system asn-lookup zone asn.cymru.com` |
| `update resolve rir`, when the entry of a registry has `file` | Refused, and the text names that registry and its file. No `set ... url` line is printed for it, because the entry already names a source. `why:` this command downloads and does not read a local file. `fix:` keep the file, which the country groups read, and the stored table stays in use; or replace `file` by `url` in that entry |
| `create container image reference nginx`, and an image update | Refused: `fix: set container registry docker.io source-address auto`. A registry other than Docker Hub is refused the same way, with its own name, also when the image is typed with it |
| `ze resolve irr as-set AS-EXAMPLE` | Refused: `fix: ze resolve irr --server whois.radb.net as-set AS-EXAMPLE` |
| `ze resolve peeringdb as-set 65001` | Refused: `fix: ze resolve peeringdb --url https://www.peeringdb.com as-set 65001` |
| `ze resolve cymru --dns-server 192.0.2.53 asn-name 65001` | Refused: `fix: ze resolve cymru --zone asn.cymru.com --dns-server 192.0.2.53 asn-name 65001`. `--zone` is new, and gives the three commands one rule |

A server typed on the command line is an explicit request. The offline commands
do not read the configuration, so they need the server each time. The lines of
`ze resolve irr` and `ze resolve peeringdb` above work when this spec lands.
`plan/release/fixes/spec-names-never-through-resolv-conf.md` lands after it and
changes both (Integration Points).

**What the show commands print.** Both keep their fields. Neither prints a
built-in server as if the configuration named it:

| Command | Nothing written | With a stored list |
|---------|-----------------|--------------------|
| `show irr` | `server` is the empty text | The row of the AS-SET names the server that gave the list, or `(unknown)` for an old record. Its `next-refresh` is `none`, or `manual` when `refresh-interval` is 0 |
| `show policy address-group`, for a country group | Each of the five registries has its row. In the row of one that is not written, `source` is the empty text | The prefixes, their number and their age are shown, because the list is in use. `next-attempt` is absent, or `paused` for a cleared group |

A server written without its source is printed: the configuration names it. It
gets the same `next-refresh` and `next-attempt`, because Ze does not ask it.

**The web interface without a router.** `runWebOnly` builds its own clients
today, IRR and Team Cymru among them, from settings written in the code. It runs
no router configuration, so nothing names a server. It will build no such client:
AS numbers stand alone, and a command that needs one is refused like the others.

**`ze start` with a file that names no server.** Ze starts, and that service
contacts nobody. What is stored stays in use. The log and `ze doctor` report it
with the same `fix:` lines, under `doctor-service-not-started`, or under
`config-plugin-verify` for a country group.

| Missing | Result at start |
|---------|-----------------|
| IRR server | A stored list stays enforced and is not refreshed. An AS-SET with no stored list has none: a BGP peer brings no route from it, and the firewall holds back the table that names it |
| PeeringDB | An AS number already bound keeps its AS-SET. A new one takes the set `AS<number>` from `system irr`, marked unconfirmed, as when PeeringDB does not answer |
| RIR files of a country group | The stored list stays enforced, by the rule below. With none, the firewall holds back the table that names the group. The group stays defined, so no rule refuses the start |
| Flowtriq | Detection and mitigation run. No incident is posted |
| Container registry | A container whose image is stored runs. Another waits, and its report gives the line to type. Ze does not fall back to Docker Hub |
| Source of a registry's mirror | The mirror is passed over. The registry is asked, from its own source, and the report gives the line for the mirror |
| AS name lookup | Bare AS numbers. No report, because nothing is wrong. A zone the type refuses leads to rescue or exit 1 (section 5) |

A server without its source gives the same result as no server, and so does a
source without its server.

Each server leaf is a closed block (parent spec, section 5). The IRR,
address-group and Flowtriq plugins fill in the built-in server today when none is
written. Afterwards an absent server is a state each of them accepts: the plugin
runs and contacts nobody. Without that state the start would fail, because the
IRR owner answers an error for an empty server today, and Flowtriq refuses an
empty `api-base`.

**A value the type refuses leads to the rescue, not a closed leaf.** Values the
YANG type refuses in a server, source, zone or `country` leaf, such as
`system irr source-address here` or a `country` value over 16 characters, are
refused by `parseTreeWithYANG` before service blocks run. Under
`plan/release/fixes/spec-start-from-an-accepted-configuration.md` (which replaces
AC-6, AC-7 and AC-8 of `plan/release/fixes/spec-start-survives-a-refused-value.md`,
matching the parent spec's section 5 and AC-30), that refusal leads to the rescue
(`doctor-config-rescue`) when an earlier accepted configuration exists, or exits
1 (opening no connection or query) when no earlier version is in the store.
Post-parse missing or unusable server or source leaves (`0.0.0.0`, `::`, or a
wrong-family source) remain closed leaves at start and behave as the table above
states. `country` is not a closed leaf.

**A country group whose registries are not written.** Nothing in the group is
wrong. Its list has no source to refresh from. So the configuration walk of the
start reports no finding for it, and `country` is no closed leaf. The
address-group owner does two things:

- **It refuses the configuration where an operator can correct it.** The owner registers a candidate verifier (`RegisterCandidateVerifier`), a check of the whole configuration. `ze config validate`, a commit, a reload that changes the configuration, and a restore run these verifiers. `ze start` does not. The check judges active entries only, so a deactivated registry entry counts as not written. A reload of an unchanged file answers "no changes" before the check, and refuses nothing.
- **It reports the state at start.** The group stays as it is written, and its source is "not fully written" (below). The plugin accepts that state and logs an error with the text and the lines of the refusal, under the code `config-plugin-verify`. `ze doctor` runs the candidate verifiers today, and reports the same text under the same code. `show policy address-group` prints the empty `source`. While a registry is not written, each finding of the owner that gives `update policy address-group` as its fix gives the `set` lines instead, because that command would be refused.

**A group that is wrong is removed, and no rule covers less without a report.**
A `country` value over 16 characters is refused by `parseTreeWithYANG` before
service blocks run, leading to the rescue of
`spec-start-from-an-accepted-configuration.md` when an earlier accepted
configuration exists, or exit 1 when no earlier version is in the store. Every
post-parse value refused inside the group, such as a wrong country code, removes
the group at start by the general rule. There is no exception. A rule that names
the group gets this:

| At start, the group is | A rule that names it, alone or beside other members |
|------------------------|------------------------------------------------------|
| Removed, for a post-parse refused value | The name has no definition. That is an error, never an empty list. A block that can be left out, a service for example, is left out with the group, and its report names the group. The firewall and the BGP filters cannot be left out, so the start fails: under `spec-start-from-an-accepted-configuration.md` that leads to the rescue when an earlier accepted configuration exists, or refuses the start with exit 1 when none is in the store, naming the group and its error |
| Kept, with a stored list that belongs to it | The whole list is enforced |
| Kept, with no list, or with the list of another source | The firewall holds back the whole table that names the group, and reports it. Only a leaf with `ze:sourced-address-group-reader` in its YANG may name a group with a stored list, and the firewall holds those leaves. The reference check refuses a country group on any other leaf, as today, whatever registries are written |

**A stored country list, when its source is not written.** The firewall finds the
list of a country group by comparing the source the configuration gives with the
source stored beside the list. The comparison covers the country codes and one
digest of the five registry sources. An old file writes no registry, so its list
was stored under the digest of the built-in addresses. With those gone the digest
cannot be made, the list would read as not stored, and the firewall would hold
back its table. No code may keep the old addresses to repeat the digest.

The configured source therefore gets a third state, "not fully written". It holds
the group's country codes, the digest of each registry that is written, and the
names of those that are not. One function in `internal/core/policygroup` decides
whether a stored list belongs to a configured source. The firewall asks it in
place of its five comparisons, three in its reader and two in its restore, and
the address-group owner in place of its own:

| The configuration writes | The stored list is used when |
|--------------------------|------------------------------|
| All five registries | Its source is the same, exactly as today. Any other address is a changed source, and its list is not used |
| No registry | It was stored for the same group, from a country source, for the same country codes |
| Some registries | The same, and each registry that is written is the one the list was built from |

For the third row the stored record of a list gains the digest of each registry.
Lists stored before this change do not have them. The address-group owner adds
them at start from the records of the five stored registry files, which hold that
digest today, on condition that no file is newer than the list.

"Newer" compares two times: when the file was fetched (`FetchedAt` in the record
of the file), and when the list was last found to agree with the files
(`ValidatedAt` in the record of the list). A refresh fetches the files again and
gives each a new `FetchedAt`. When the prefixes have not changed, the record of
the list keeps its own `FetchedAt` and only `ValidatedAt` moves. So the
`FetchedAt` of a list cannot be used: every list that was refreshed once with no
change would look older than its files, and would never be completed. A file
fetched after `ValidatedAt` means that the list was not rebuilt from it, and then
nothing is added.

Until the digests are there, or when they cannot be added, the third row does not
match, and the firewall holds the table back. When the owner adds them it sends
its usual notice, and the firewall reads again.

Only a start uses the second and third rows. A commit, a reload and a restore
refuse a source that is not fully written. A list kept this way is not downloaded
again, and its record is not given a new source. The log says that the list
stays in use, when it was fetched, and that the configuration does not name where
it came from. After a commit that writes the addresses used before, the digest is
the stored one and the list continues with no gap. A commit that writes another
address is a changed source, handled as today.

**A cleared country group stays cleared.** `clear policy address-group` empties a
group and pauses it until the operator runs `update policy address-group`. Today
two other events release the pause: an update that is then refused, and a commit
that changes the source. A registry that is written for the first time would count
as such a change, and the group would fill again although nobody asked. The pause
therefore stays in both cases. It is released by an update that is not refused,
and by a commit that changes the country codes or a registry that was already
written, as today.

A group that is cleared while its source is not fully written keeps, in its mark,
the source of the list it lost. When it had no list, the mark holds the country
codes alone. No reader compares the source of a cleared group.

**The container network check.** It reads the same configured source, gives no
registry section, and uses only the error: it wants to know whether the group is
well formed. For it every registry is always absent. "Not fully written" is
therefore a result and not an error, there and in the function that reads the
source. The check accepts such a group. Whether a commit needs the registries is
decided by the owner's candidate verifier alone.

**The same question for IRR and PeeringDB.** A filter finds its list by the name
of the AS-SET, and the AS-SET of an AS number by that number. Neither looks at
the server, so both stay in use. Only the owner compares the server, to decide
what to fetch again: with no server it plans no fetch, and with no PeeringDB
address it asks no question.

**What the parent spec leaves for this one to remove.** Until this spec lands,
the IRR client passes `auto` to the shared dialer when `system irr` states no
source, and `system irr` keeps the source leaf optional with no check. Both go
here. The client passes only what the configuration states, and the leaf stays
optional because the owner's check above decides when it is needed.

`system irr` registers the parent's shared source check and its closed leaf
together, through the one helper of the parent spec (its section 4), and so does
each other service of the table above that gains `source-address`. From then on
`0.0.0.0`, `::` and an address of another family than its server are refused there
too. Three schema walks of the parent carry an exception for `system irr`:
`TestSourceAddressMandatoryInEveryServerEntry`, `TestEverySourceLeafIsClosedAtStart`
and `TestEverySourceLeafRefusesUnspecified`. The three exceptions are deleted.

The helper also registers the path of the leaf for the check that refuses an
address of another network instance. The old registration of `system irr` for that
check, in `internal/plugins/irr/register_interface_use.go`, is deleted in the same
change, so that the path is registered once.

**A change of source or server.** A new source address keeps every stored list,
and the next query leaves from it. A new server is asked at once, and the stored
list stays enforced until it answers. This is what `irr-owner.md` says today.

**An old IRR record.** The firewall used to store each IRR list under
`meta/irr/<name>`, with no server in it. The IRR owner converts such a record into
a stored list when it starts, and no filter reads the record before that. The
conversion sends no query. It takes a server from the configuration for one
purpose, to record who provided the list: the configured server today, or
`whois.radb.net` when none is written.

With a server and its source written, the conversion stays as it is. With none,
the record is converted too, and its provider is recorded as `(unknown)`. That
mark cannot be a server, because a server name admits no parenthesis.

The same rule refuses the mark today where the list is built: the conversion and
the restore both call `store.NewDataset`, which passes the server through
`DatasetServer`. `NewDataset` therefore gains one explicit case, an unknown
provider, which its caller states instead of a server name. It then writes the
mark itself. `DatasetServer` does not change, so neither a configuration nor a
command can name the mark. The readers accept it as it is.

The list keeps its prefixes and its age, the firewall enforces it, and nobody is contacted.
The report says that the provider is unknown and gives the two `set system irr`
lines. After the commit that names a server, the list is handled as the list of
another server: the named one is asked at once, and the list stays enforced until
it answers.

A restore of a backup records the provider of an old record in the same way, so
it never fails for want of a provider. A live restore of a configuration that
needs a server and names none is refused with the lines of this section, as a
commit is. A record that holds no prefix or no date, or that cannot be read,
stays in place and is reported, as today.

Few routers can hold such a record, because Ze has no release. Development builds
wrote them from 2026-06-17 to 2026-11-15, and each later build converts them at
its first start. So they are on a router that ran one of those builds with an IRR
rule in its firewall and has not started a later one since, or in a backup from
that time.

### 3. Completion

**The two gaps.** Completion offers suggestions for a leaf value. It does not for
the key of a list, which is where a DNS server is written. The completer will
offer the suggestions of the key leaf after the existing entries, with their
comments, and leave out the ones already written.

When a single candidate is left, the terminal editor, the web command bar and the
web terminal all apply it at once, so its comment is never seen. A single
suggestion that has a comment will be shown first, and the next Tab or Enter
applies it. Command words complete at once, as today. A test covers each of the
three surfaces.

The web forms offer no completion for any setting today, and this spec adds none.

**The values.** Each comment says who runs the server and whether it filters.
What a comment says about a service is a dated row, with its source, in `## Facts`
of `docs/architecture/irr-owner.md` for whois and of
`docs/architecture/resolve.md` for all the others. A comment says no more than
its row. The tables below repeat the values that completion offers.

DNS servers, offered on `system name-server`, on `service dns-resolver forward
server` and on the `name-server` of a container instance. The system component
declares them once.

| Addresses | Comment | Source |
|-----------|---------|--------|
| 8.8.8.8, 8.8.4.4, 2001:4860:4860::8888, 2001:4860:4860::8844 | Google. No filtering, except rare legal or security blocks | developers.google.com/speed/public-dns, "using" and "faq" |
| 1.1.1.1, 1.0.0.1, 2606:4700:4700::1111, 2606:4700:4700::1001 | Cloudflare. No filtering | developers.cloudflare.com/1.1.1.1/ip-addresses |
| 1.1.1.2, 1.0.0.2, 2606:4700:4700::1112, 2606:4700:4700::1002 | Cloudflare. Blocks malware and phishing | the same page |
| 9.9.9.9, 149.112.112.112, 2620:fe::fe, 2620:fe::9 | Quad9. Blocks malware, checks DNSSEC | quad9.net/service/service-addresses-and-features |
| 9.9.9.10, 149.112.112.10, 2620:fe::10, 2620:fe::fe:10 | Quad9. No malware blocking, checks DNSSEC | the same page |
| 208.67.222.222, 208.67.220.220, 2620:119:35::35, 2620:119:53::53 | Cisco OpenDNS. Filters by the settings of the account | umbrella.cisco.com/ipv6 |
| 94.140.14.14, 94.140.15.15, 2a10:50c0::ad1:ff, 2a10:50c0::ad2:ff | AdGuard. Blocks advertising and trackers | adguard-dns.io/en/public-dns.html |
| 94.140.14.140, 94.140.14.141, 2a10:50c0::1:ff, 2a10:50c0::2:ff | AdGuard. No filtering | the same page |
| 86.54.11.1, 86.54.11.201, 2a13:1001::86:54:11:1, 2a13:1001::86:54:11:201 | DNS4EU. Blocks malware and phishing, and what a court orders | joindns4.eu/for-public |
| 86.54.11.100, 86.54.11.200, 2a13:1001::86:54:11:100, 2a13:1001::86:54:11:200 | DNS4EU. No filtering, except court orders | the same page |

Whois servers, offered on `system irr server`. Ze sends the queries of the IRRd
program, so only servers that run it are offered.

| Value | Comment | Source |
|-------|---------|--------|
| `whois.radb.net` | RADb, run by Merit. Also holds copies of other registries | Facts, verified: Merit runs it, it mirrors other IRR databases, and it runs IRRd. Unverified: its page does not list the command Ze uses for prefixes (`!a`). A-3 checks it |
| `rr.ntt.net` | NTT's registry | Facts, verified: IRRd 4 |
| `rr.arin.net` | ARIN's registry | Facts, verified: IRRd 4 |

The other settings:

| Setting | Value | Comment | Source |
|---------|-------|---------|--------|
| `environment ntp server <name> address` | `pool.ntp.org` | NTP Pool. A service run by volunteers | ntppool.org/en/use.html |
| `system peeringdb url` | `https://www.peeringdb.com` | PeeringDB. Free and public | docs.peeringdb.com |
| `system rir delegation-source <registry> url` | the five addresses of section 2 | The name of the registry whose server it is, for example "ARIN" | nro.net/about/rirs/statistics for the server, and the listing of each server for the file |
| `ddos flowtriq api-base` | `https://flowtriq.com/api/v1` | Flowtriq, its REST API | flowtriq.com/docs, section "api" |
| `container registry <host>` | `docker.io` | Docker Hub. Short image names use it | docs.docker.com, `docker image tag`, for the first sentence; Ze's own rule, in `image-store.md`, for the second |
| `system asn-lookup zone` | `asn.cymru.com` | Team Cymru. Names an AS number, and gives the origin AS of an address | team-cymru.com/ip-asn-mapping |

### 4. The clock check of `ze doctor`

The check asks the servers written under `environment ntp`, in order, until one
gives an answer the NTP client would accept. It asks them whether or not the
client is enabled, because the operator wrote them. With none written it asks
nobody and reports nothing about the difference. The `ntp-client` check still
says that no clock synchronization is configured. A server with no source is not
asked. The 5 minute limit and the code `doctor-clock-skew` stay.

### 5. AS names

Ze sends the query to the router's own DNS servers, which pass it to Team Cymru.
The zone in the code names an outside service that nobody wrote, and Team Cymru
receives the AS numbers the operator looks at. The decision forbids that: Ze has
no built-in server, and "a constant in code that names an outside server" is in
its list of what it forbids. So the zone is written in the configuration. The
shape of the setting, its name and its place, is an agent's choice.

`system asn-lookup { zone asn.cymru.com; }` turns the lookup on. The zone names the
service: `AS<number>.<zone>` gives a name, and `<reversed address>.origin.<zone>`
and `.origin6.<zone>` give an origin. A zone has at most 181 characters: a DNS name
has at most 253, and the reversed IPv6 address with `.origin6.` takes 72. The query leaves through the router's DNS
servers, which have their own source, so the block has no `source-address`.

A zone the type refuses, for example one of 182 characters, is refused at parse
time by `parseTreeWithYANG` rather than acting as a closed leaf: under
`spec-start-from-an-accepted-configuration.md` it leads to the rescue
(`doctor-config-rescue`) when an earlier accepted configuration exists, or exits
1 (sending no query) when no earlier version is in the store. Validate and
commit refuse it too.

With no zone, the web pages and the looking glass show bare AS numbers with no
warning, and no query is sent. The looking glass treats that answer as it treats
a command its user may not run. The second copy of the Team Cymru query in the
web component is removed.

### 6. The heartbeat program of the appliance

The appliance image includes gokrazy's `heartbeat`. With the option
`-gus_server <address>` it posts the machine id, the host name, the model, the
kernel and the list of packages to that server every minute. Without the option
it exits at once and is not started again (`## Facts` of
`docs/architecture/appliance/gokrazy-build-pins.md`, two rows of 2026-12-22). The
image passes no option, so the program contacts nobody today.

A test keeps it so: it refuses the appliance configuration when the option
appears. `docs/guide/appliance.md` calls the program a watchdog heartbeat in two
places, which is wrong, and is corrected.

### 7. What is outside

| Thing | Why |
|-------|-----|
| Names resolved through the host's `resolv.conf` | `plan/release/fixes/spec-names-never-through-resolv-conf.md` owns them |
| The documentation page of the REST API (`/api/v1/docs`) | It contacts nobody. Swagger UI has a default address for a validator, `validator.swagger.io`, and only its validator badge uses it. The page uses the default layout, and in the copy Ze carries (`internal/component/api/rest/assets/swagger-ui-bundle.js`, class `BaseLayout`) that layout does not draw the badge (`## Facts` of `docs/architecture/resolve.md`) |
| `ai.conf` with `type anthropic` or `type openai` | The engineer writes this file on their own computer, and the router never uses it. When the profile has no `base-url`, the client uses the address of that type, a constant in `internal/component/cli/client/ai_config.go`. That the type names the service, so the operator wrote it, is an agent's reading of Thomas's decision |
| Addresses that Ze only prints: the release page, the page for reporting a defect, the whois server of each registry in `show resolve rir`, the sources of the transit-free AS list | Nothing connects to them |
| Commands that build an appliance image, and `./le` | The operator or developer runs a command whose purpose is that download. `./le data asn-delegation update` names the five addresses itself, read from the suggestions |
| The address `192.175.48.1` of AS112, and `registry-1.docker.io` | Ze answers on the first. The second is where the `docker.io` the operator wrote is served |
| IPsec peers | `spec-ipsec-local-address-explicit.md` |

### 8. Conversion

Every configuration, example, test and page of the repository that relies on a
built-in server gets the lines of section 2. Tests keep pointing at their mock
servers. There is no conversion of an operator's file, because Ze has no release
yet. The release note lists the lines to add.

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | An owner's check runs when its block is absent, and its finding can be a closed leaf | `RegisterScopedTreeValidator` gives the whole tree to the check and takes the path from the registration | A file with an IRR filter and no `system irr` is accepted, or refuses the start | `TestStartReportsIRRWithoutServer` | confirmed |
| A-2 | By the rule of section 1, only five YANG defaults name an outside host: the three that go, and the two AS112 addresses | A search of every `default` in the YANG files on 2026-12-22 | A server is still contacted | `TestNoDefaultNamesAnOutsideHost` | confirmed |
| A-3 | The three whois servers answer the queries Ze sends | Public pages, except `!a` on `whois.radb.net`, which is Ze's server today | A suggestion that does not work | One query typed by a person to each server before phase 2 ends. A server that fails is not offered | confirmed |
| A-4 | A test network namespace can record every packet that leaves a router with a default configuration | The functional tests already run Ze in namespaces | AC-1 is proved for DNS queries only | `default-config-contacts-nobody` | confirmed |
| A-5 | A country list stored under the built-in addresses can be matched from its group, its kind and its country codes, with none of those addresses in the code | The stored source of such a list is the text `countries=<codes>;rir=<digest>` (`countrySourceIdentity`), so the codes can be compared apart from the digest | Every router with a country rule and an old file loses its table at the first start | `TestCountryListKeptWhenSourceNotWritten`, `country-start-without-files` | confirmed |
| A-6 | The records of the five registry files are enough to add the digest of each registry to an older list | `rirManifest` holds the digest of the file's own source and the time of its download. The owner rebuilds the lists after it stores a file, and `publishDataset` then moves `ValidatedAt` whether or not the prefixes changed, so a list rebuilt from its files is never older than them by that time | A file that writes some registries only has its table held back until the correcting commit | `TestCountryListGainsRegistryDigests` | confirmed |
| A-7 | The IRR owner can run with no server and leave every stored list in place | A list is found through its own pointer, which names the server it came from (`irr-owner.md`, "Writing a dataset"). The owner calls a list of another server due, not invalid | A restart with an old file loses the lists it should keep | `TestStoredListKeptWithNoServer`, `irr-start-without-server` | confirmed |
| A-9 | A candidate verifier runs at validate, commit, a reload that changes something, and restore, and never at `ze start` | Read in the code: `VerifyPluginConfigMapTransition` and the reload of the plugin server call `RunCandidateVerifiers`, and `loadConfig` does not | A country group without its registries is accepted at commit, or refuses the start | `TestCommitRefusesPartlyWrittenRegistries`, `rir-files-required`, `country-start-without-files` | confirmed |
| A-8 | The mark `(unknown)` can be stored and read where a server name is today | Read in the code. Reading works today: the decoder, the pointer and the key refuse only an empty name, `..` and, in the pointer, `/`. Writing does not: `store.NewDataset` calls `DatasetServer`, which refuses a parenthesis, so it needs the case of section 2. The same refusal means that no configured server equals the mark | An old record cannot be converted without a server, and its table is held back | `TestOldIRRRecordKeepsNoInventedServer`, `irr-old-record-without-server` | broken |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A plugin still refuses its own configuration when the server is absent, and the start fails | A start test that exits 1 | Each phase has a start test, written first |
| R-2 | A public DNS address changes, and completion offers a dead one | A user report | A suggestion refuses nothing, and the list has one place |
| R-3 | The web list stops at 50 candidates, and the DNS list holds 40 | A router with more than ten entries | The operator's own entries come first, and typing narrows the list |
| R-4 | Later code brings a new built-in server, or passes a suggestion to a client | None | A copy of a known server fails `TestKnownServersAreOnlySuggested`, and a known service that falls back fails its test of AC-2 (c). No test finds the rest. Review does, by the Critical Review Checklist |
| R-5 | The rule that keeps a country list also accepts one from a changed source | A list in use whose record names another registry digest than the file does | Only a start uses the rule, a written registry is always compared, and AC-29 and its unit test cover each change |
| R-6 | One reader keeps its own comparison of the source, so the firewall and the owner disagree | A table held back while the owner reports its list as in use | `TestOneReaderDecidesTheSource` finds every comparison of a stored source outside the shared function |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A list is not refreshed, an image is not downloaded, an AS name is not shown, or a firewall table that names a country group is held back. Interfaces and BGP sessions are not affected |
| How is it reverted? | A revert of the commits. A corrected file stays valid for the older program, except `system asn-lookup` and the new `source-address` leaves |
| Who else touches this path? | The parent spec (dialer, name servers, closed leaf), `spec-names-never-through-resolv-conf.md` (the names those dialers resolve), `spec-bgp-peer-waits-for-filter-data.md` (the BGP IRR filter), and the container work |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze start` with a default configuration | → | nothing is contacted | `test/plugin/default-config-contacts-nobody.ci` |
| `ze config validate` with an IRR filter and no server | → | the IRR owner's check | `test/parse/irr-server-required.ci` |
| Tab after `set system name-server` | → | suggestions of a list key | `test/ui/completion-name-server-known.ci` |
| `ze start` with an IRR filter and no server | → | closed leaf and report | `test/plugin/irr-start-without-server.ci` |
| `ze start` with a country group and no RIR files | → | the match of a stored list | `test/plugin/country-start-without-files.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A router with a default configuration (interfaces, SSH, web, looking glass, one BGP peer) and one DNS server that records queries. A person opens the BGP pages and the looking glass, and runs `ze doctor` | The pages show the peer and its AS number, `ze doctor` prints its report, and the record holds no query for a known server and no packet to one | Packets to the peer and to the configured DNS server for names the configuration holds: the operator wrote both |
| AC-2 | The three checks of section 1, which gives their exact rules | (a) No default of the compiled schema names an outside host. (b) Each value that a setting of section 3 suggests is in no other Go literal or template of the daemon than its declaration and the places listed in section 1. (c) Each client, plugin or command that used a built-in server refuses an empty one, or contacts nobody where there is no one to refuse, as the criteria named in section 1 for each service show | (a) The two AS112 addresses, on which Ze itself answers. (b) The places of that list, each with its reason. One of them reaches a client: `registry-1.docker.io`, once `container registry docker.io` is written. Not caught: a new built-in server that is no suggestion. Review has to catch it |
| AC-3 | An IRR filter, once in BGP and once in the firewall, and no `system irr`, at validate, commit and reload | Refused, naming the filter and both `set` lines. With both lines added the commit succeeds, the server receives the query from the written source, and the list is enforced | None |
| AC-4 | `system irr` with a server and no source, with a source and no server, and with a server and the source `0.0.0.0` or `::` | Refused at validate, commit and reload: with the one missing line, or with the line for `source-address auto` | `refresh-interval` alone is accepted: it names nobody |
| AC-5 | An IRR filter on a bare AS number and no `system peeringdb url` | Refused with the two PeeringDB lines. With them, PeeringDB is asked from the written source | A filter that names an AS-SET needs no PeeringDB and is accepted |
| AC-6 | A `country` address group with three of the five registries written | Refused, naming the two that are missing and their lines. With them, or with `file` for them, the group fills, and a container network whose firewall rule names the group is accepted | A `file` entry has no source: it contacts nobody |
| AC-7 | `ddos flowtriq enabled true` with no address or no source | Refused with the missing lines. With them, an incident reaches the server from the written source | `enabled false` is accepted: nothing is posted |
| AC-8 | `create container image reference nginx` with no `container registry docker.io` | The command is refused with the line to type, and no registry receives a request. With the entry the image is downloaded from the written source | An image already stored still runs, and a commit that names the image is accepted: neither contacts anyone |
| AC-9 | A registry entry with a mirror that has no source | Refused with the line for the mirror. With it, the mirror is asked from its own source and the registry from its own | The token service and download host that the registry names in its answer, with the registry's source |
| AC-10 | `resolve irr`, `resolve peeringdb`, `update irr all`, `update irr asn 65001`, `update irr as-set AS-EXAMPLE`, `update policy address-group <country group>`, `update resolve rir` and `update bgp peer <selector> prefix` in a daemon with no such server. The country group runs once with no registry written and once with three of the five | Each is refused with its lines, nobody is contacted, and every stored list, binding, table and prefix limit is as before. The country group's refusal names the missing registries only. `show irr` prints an empty `server`, and `show policy address-group` an empty `source` for each registry that is not written. After a commit of those lines the same command answers with no restart. With `file` in the entry of one registry, `update resolve rir` names that registry and its file, and prints no `set ... url` line for it | None |
| AC-11 | `ze resolve irr`, `ze resolve peeringdb` and `ze resolve cymru` without the server, address or zone | Each prints the full command to type, and that command works. The lines of `ze resolve irr` and `ze resolve peeringdb` hold no `--system-name-server`: after this spec and `spec-env-cli-layering-and-system-log.md`, `plan/release/fixes/spec-names-never-through-resolv-conf.md` moves offline `ze resolve` DNS to local `ze.conf` / `--system-name-server` and changes both lines and `resolve-offline-needs-server` | A server on the command line is used: the operator named it |
| AC-12 | `ze start` with IRR filters and no server, once with a stored list and once without | Ze starts, SSH accepts a login, and the stored list filters. Without one, no route of that peer is accepted, the firewall holds back its table, and other peers are Established. `show irr` prints an empty `server`, and for the stored list the server that gave it and the `next-refresh` `none`. The log and `ze doctor` give the lines. After the correcting commit the list arrives and applies | None |
| AC-13 | `ze start` with an IRR filter on AS numbers, `system irr` written and no PeeringDB, once for an AS number already bound and once for a new one | The first keeps its AS-SET and list. The second uses the set `AS<number>` from `system irr`, marked unconfirmed, and `ze doctor` gives the PeeringDB lines | Queries to the configured whois server |
| AC-14 | `ze start` with a country group that a firewall rule names and no RIR files: once with a list as Ze stores it today from its built-in addresses, once with no list. The test takes the stored values from a run of today's program | Ze starts both times and the group stays defined. The stored list is enforced, with its content and its age, and no registry is contacted. `show policy address-group` prints that list with its number of prefixes, and an empty `source` for each registry. Without one, the firewall holds the table back. The log and `ze doctor` give the ten lines under `config-plugin-verify`, and no finding gives `update policy address-group` as a fix. `ze config validate` and a commit of the same file refuse it with those lines. After a commit that writes the five addresses used before, the list continues with no gap | None |
| AC-15 | `ze start` with `ddos flowtriq enabled true` and no address | Detection and mitigation run on an attack, no incident is posted, and the report gives the lines | None |
| AC-16 | `ze start` with two containers and no registry entry, the image of one stored | The first runs. The second waits, and its report gives the line. No registry receives a request | None |
| AC-17 | `set system name-server`, `set service dns-resolver forward server` and `set system irr server`, then completion, in the terminal editor, the web command bar and the web terminal | Every value of section 3 is offered with its comment, after the entries that exist, and one already written is not offered again. An address that is not in the list is accepted | None: a suggestion refuses nothing |
| AC-18 | One candidate with a comment is left, on each of the three surfaces | The candidate and its comment are shown, and the next Tab or Enter writes it | Command words, and values with no comment, complete at once as today |
| AC-19 | Completion on each other setting of section 3 | The value and its comment are offered | None |
| AC-20 | `ze doctor` with a clock one hour wrong: once with an NTP server written, once with none | With the server: `doctor-clock-skew`, from that server's answer. With none: the rest of the report, and no time server receives a packet | Disabled NTP with a server written: the server is asked, because the operator wrote it |
| AC-21 | `system asn-lookup zone` written, then a BGP page, a looking glass graph, `\| origin` and `resolve cymru` | Each shows the name or origin, and the DNS server receives queries under that zone | None |
| AC-22 | The same without the zone, and once at `ze start` with a zone of 182 characters | With no zone written: Ze starts, the pages show the AS numbers with no warning, `\| origin` and `resolve cymru` are refused with the line to type, the DNS server receives no such query, and the log and `ze doctor` report nothing. With a zone of 182 characters: `parseTreeWithYANG` refuses it before service blocks run, sending no query; under `spec-start-from-an-accepted-configuration.md` that leads to the rescue (`doctor-config-rescue`) when an earlier accepted configuration exists, or exits 1 when no earlier version is in the store | None |
| AC-23 | The appliance configuration with `-gus_server` added to the heartbeat program | The test that guards it fails and names the option. The shipped configuration passes, today as well: the test protects a state that holds already | None |
| AC-24 | `system irr` names a server and the source `192.0.2.1`, and an operator runs `resolve irr as-set AS-EXAMPLE` in the daemon | The configured server receives the query from `192.0.2.1`, and the command prints its answer | None |
| AC-25 | A commit changes the source of `system irr` while lists are stored | Every stored list stays enforced with its content and its age, and the next query leaves from the new source | None |
| AC-26 | `ze start` with `container registry docker.io` that has a source and a mirror without one | The mirror receives nothing, the image comes from the registry, and the report gives the line for the mirror | None |
| AC-27 | The IRR client is built from a configuration with a server and no source, as a file at `ze start` can hold | The client answers an error, no socket opens, and the report gives the source line | None: the parent's temporary `auto` is gone |
| AC-28 | `ze start` with a country group and three of the five registries written, the same as the stored list was built from, on a list stored by today's program | The address-group owner completes the record of the list, the firewall enforces the list, and the report names the two registries that are missing | None |
| AC-29 | The list of AC-14 is stored, and the file at `ze start` has another country in the group, or another address for one written registry with the others absent, or all five with one address changed | In each case the stored list is not enforced, the firewall holds the table back, and the report says that the source changed | None: a changed source never uses another source's list silently |
| AC-30 | `ze start` with an old IRR record (`meta/irr/<name>`), a firewall filter that needs it, and no server | The record becomes a stored list with the same prefixes and the same age, whose provider is shown as `(unknown)`. The firewall enforces it, no whois server is contacted, and the report says that the provider is unknown and gives the two lines. After the commit that names a server, that server is asked at once, and the list stays enforced until it answers | A record with no prefix or no date, or that cannot be read, stays in place and is reported, as today |
| AC-31 | The web interface without a router (`runWebOnly`), one page that shows an AS number, and `resolve irr` | The number stands alone, the command is refused, and no IRR or Team Cymru client exists | None |
| AC-32 | `ze start` with a country group that `clear policy address-group` emptied, and no registry written. The operator runs `update policy address-group <group>`, then commits the five registries, then runs the update again | The first update is refused with the lines. After it, and after the commit, the group is still empty, `show policy address-group` prints `paused`, and no registry is contacted for it. The second update fills the group | Another country group that is not cleared fills after the commit, and its downloads reach the registries |
| AC-33 | `ze start` with an IRR filter, a stored list, a valid `system irr server`, and once `system irr source-address here` (parse refusal) and once `system irr source-address 0.0.0.0` (post-parse) | With `here`: `parseTreeWithYANG` refuses it before service blocks run and sends no whois query; under `spec-start-from-an-accepted-configuration.md` that leads to the rescue (`doctor-config-rescue`) when an earlier accepted configuration exists, or exits 1 when no earlier version is in the store. With `0.0.0.0`: Ze starts, SSH accepts a login, the stored list filters, no whois server receives a query, and the log and `ze doctor` report `doctor-service-not-started` with the fix. `ze config validate` and a commit of either file refuse it | None |
| AC-34 | `ze start` with a firewall `drop` rule that names a country group beside a filled `cidr` group, where the `country` value is once over 16 characters (parse refusal) and once a wrong country code (post-parse removal of the group). No registry is written | With no earlier version in the store, both refuse the start and exit 1, naming the group and the refused value, and the rule never runs with the `cidr` group alone. With an earlier accepted configuration under `spec-start-from-an-accepted-configuration.md`, both lead to the rescue (`doctor-config-rescue`) instead of exiting 1. With the value corrected and still no registry written, Ze starts as in AC-14 | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Starts a new router and looks at the web pages | start, web, AS numbers, no lookup | `test/plugin/default-config-contacts-nobody.ci` |
| 2 | Sets a DNS server without knowing an address | Tab, list with comments, choice, commit, lookup | `test/ui/completion-name-server-known.ci` |
| 3 | Filters a peer by AS-SET | commit refused, two lines typed, whois query, routes accepted | `test/plugin/irr-server-written.ci` |
| 4 | Restarts a router whose file named no whois server | start, stored list, report, correction | `test/plugin/irr-start-without-server.ci` |
| 5 | Downloads a container image for the first time | command refused, line typed, download | `test/container/registry-entry-required.ci` |
| 6 | Wants AS names on the pages | zone written, names shown | `test/plugin/asn-lookup-zone.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestNoDefaultNamesAnOutsideHost` | AC-2 (a): every YANG default, by the rule of section 1. Fails today on three | |
| `TestKnownServersAreOnlySuggested` | AC-2 (b): each value that a setting of section 3 suggests is in no other literal or template than its declaration and the places listed in section 1, and each of those places is found | |
| `TestEmptyServerIsRefused` | AC-2 (c): the IRR, PeeringDB, Flowtriq and Team Cymru clients answer an error for an empty server | |
| `TestClearedCountryGroupStaysCleared` | AC-32: the pause of a cleared group after a refused update, after a commit that writes the registries for the first time, and after a commit that changes a written one. Also the mark of a clear with no registry written, with a stored list and without one | |
| `TestContainerNetworkAcceptsCountryGroup` | AC-6: the container network check accepts a rule that names a country group when no registry reaches it, and still refuses a group with a wrong country code | |
| `TestIRRClientWithoutSourceOpensNoSocket` | AC-27 | |
| `TestCountryListKeptWhenSourceNotWritten` | A list stored under the digest of the old built-in addresses is matched when no registry is written. The same list is not matched for another country, another group, another kind of source, or five written registries with one different | |
| `TestCountryListMatchedByWrittenRegistries` | AC-28 and AC-29: a written registry that is the same, one that differs, and a record with no registry digests | |
| `TestCountryListGainsRegistryDigests` | A-6. The owner completes an old record. It does so too after an unchanged refresh that ran once the list was stored: the files then have a later `FetchedAt` than the list, and only its `ValidatedAt` moved. It leaves the record alone when a file was fetched after `ValidatedAt`, or is missing | |
| `TestOneReaderDecidesTheSource` | No code outside the shared function compares a stored source with a configured one | |
| `TestCommitRefusesPartlyWrittenRegistries` | The third state is accepted at start only: not at commit, reload or restore | |
| `TestUpdateRIRNamesRegistryWithFile` | The refusal for an entry with `file` holds no `set ... url` line for it | |
| `TestWebOnlyBuildsNoOutsideClient` | AC-31 | |
| `TestStoredListKeptWithNoServer` | The IRR owner with no server removes no stored list, and its consumers keep reading them (A-7) | |
| `TestASNLookupZoneLength` | 181 accepted, 182 and 0 refused at parse and commit (182 leads to rescue or exit 1 at start, never a closed leaf) | |
| `TestIRRNeededBy` | Each consumer finds its AS-SETs and bare AS numbers, inherited BGP filters included | |
| `TestStartReportsIRRWithoutServer` | An absent block gives one closed finding with both lines | |
| `TestStartKeepsCountryGroupWithoutFiles` | The start has no finding for a registry that is not written, and the group stays. A post-parse refused value in the group (such as a wrong country code) removes it, also when no registry is written; a `country` value over 16 characters is refused at parse time | |
| `TestRefusedCountryGroupIsNeverEmpty` | AC-34: a rule that names a removed group beside a filled one. The firewall refuses the start, a service block is left out with the group as its cause, and neither gets the filled group alone | |
| `TestCountryGroupNamesMissingRegistries` | The registries and lines of the refusal, from the candidate verifier. A deactivated registry entry counts as not written, a deactivated group needs none, and a configuration with no country group is accepted | |
| `TestCountryFindingsGiveRegistryLines` | While a registry is not written, no finding of the address-group owner gives `update policy address-group` as its fix for a country group, and the log of the start has the text and code of the refusal | |
| `TestOldIRRRecordKeepsNoInventedServer` | AC-30: at start and in a restore, the record is converted with the provider `(unknown)`, the filters read it, and the owner calls it due once a server is written. The mark is refused as `system irr server`, and `NewDataset` writes it only for the unknown provider its caller states. With a server written, the record takes that one, as today | |
| `TestListKeyOffersSuggestions` | Order, comment, and omission of written keys | |
| `TestSingleSuggestionShownBeforeApplied` | The terminal editor, and that command words still complete at once | |
| `TestKnownDNSServers` | Each value is a valid address, appears once and has a comment | |
| `TestClockSkewAsksConfiguredServers` | Configured, disabled, absent, and without a source | |
| `TestASNLookupZone` | Query names built from the zone, and no query without one | |
| `TestApplianceHeartbeatHasNoServer` | AC-23. It passes today, and fails on a copy of the configuration with the option added | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| length of `system asn-lookup zone` | 1 to 181 characters | 181 | 0 | 182 |

### Functional Tests

The mock servers are the ones in the tree (`le mock cymru`, and the whois,
PeeringDB, NTP and registry servers the present tests start). A test of what is
not contacted also makes one lookup that must arrive, so that a dead recorder
cannot pass it.

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `default-config-contacts-nobody` | `test/plugin/` | AC-1, in a namespace that records every packet | |
| `irr-server-required`, `peeringdb-url-required`, `rir-files-required`, `flowtriq-address-required`, `registry-mirror-source-required` | `test/parse/` | AC-3 to AC-7 and AC-9: refusal text, then acceptance | |
| `irr-source-address` | `test/plugin/` | AC-24 and AC-25: one lookup from each of two sources, and the stored list between them | |
| `registry-mirror-without-source` | `test/container/` | AC-26 | |
| `country-start-partly-written`, `country-start-source-changed` | `test/plugin/` | AC-28 and AC-29, from the stored values of AC-14 | |
| `irr-old-record-without-server` | `test/plugin/` | AC-30 | |
| `irr-start-refused-source` | `test/plugin/` | AC-33: `here` (parse refusal -> rescue or exit 1) and `0.0.0.0` (closed leaf) through the real start | |
| `country-start-refused-country` | `test/plugin/` | AC-34: >16-char `country` (parse refusal) and wrong country code (post-parse removal), exit 1 with no earlier version and rescue with one | |
| `country-cleared-stays-cleared` | `test/plugin/` | AC-32 | |
| `web-only-contacts-nobody` | `test/web/` | AC-31 | |
| `irr-server-written`, `peeringdb-source-address`, `rir-source-address`, `flowtriq-source-address` | `test/plugin/` | The server records the query and its source | |
| `irr-start-without-server`, `peeringdb-start-without-url`, `country-start-without-files`, `flowtriq-start-without-address` | `test/plugin/` | AC-12 to AC-15 | |
| `registry-entry-required`, `container-start-without-registry` | `test/container/` | AC-8, AC-16 | |
| `resolve-commands-need-server` | `test/plugin/` | AC-10, with the commit between two runs | |
| `resolve-offline-needs-server` | `test/ui/` | AC-11 | |
| `completion-name-server-known`, `completion-known-servers`, `completion-single-suggestion` | `test/ui/` | AC-17 to AC-19 in the terminal editor | |
| `completion-known-servers`, `completion-single-suggestion` | `test/web/` | AC-17 and AC-18 in the command bar and the web terminal | |
| `doctor-clock-configured-server` | `test/plugin/` | AC-20 | |
| `asn-lookup-zone`, `asn-lookup-absent` | `test/plugin/` | AC-21, AC-22 | |

### Interop Tests
N-A: no protocol behavior changes. The labs that use a built-in server are converted (section 8).

## Subsystems changed

- `internal/core/policygroup` - whether a stored list belongs to a source that is not fully written
- `internal/component/firewall` - its reader and its restore ask that question in place of their own comparison
- `internal/component/config/system` - PeeringDB, RIR and AS lookup settings, and the DNS suggestions
- `internal/component/cli` - suggestions on list keys, and a single suggestion shown first
- `internal/component/web` - the same in the browser, and AS names
- `internal/component/lg` - AS names without a lookup
- `internal/component/command` - `| origin`
- `internal/component/resolve` - no built-in server in the clients, the commands and the restore; the IRR suggestions' data; the declaration of who needs IRR
- `internal/component/bgp/plugins/cmd/peer` - refusal of `update bgp peer <selector> prefix`
- `internal/component/bgp/plugins/filter_irr` - declares when it needs IRR and PeeringDB
- `internal/component/firewall/plugins/irr` - declares when it needs IRR and PeeringDB
- `internal/plugins/irr` - no default, a state with no server, the check, the closed leaves, the suggestions
- `internal/plugins/addressgroup` - no default RIR files, the check of a country group, the digest of each registry in the record of its list, the pause of a cleared group, and what `show policy address-group` prints
- `internal/plugins/container` - registry entries and their source, and a network check that accepts a country group whose registries it does not see
- `internal/plugins/ddos/flowtriq` - no default address, the check
- `internal/plugins/ntp` - the clock check and the suggestion
- `internal/plugins/dnsresolver` - the DNS suggestions on its servers
- `cmd/ze/hub` - the clients follow the configuration, in the daemon and in the web interface without a router

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `system asn-lookup zone`; `source-address` on the five services; three defaults removed |
| YANG validation constraints | Yes | The zone is a domain name with a length and a pattern. The source uses the shared grouping |
| YANG custom validators | Yes | The owner checks of section 2, and a suggestion for each known server |
| CLI commands/flags | Yes | `ze resolve cymru --zone`. `--server` and `--url` lose their defaults |
| CLI grammar (keyword before value) | Yes | The option precedes its value |
| Editor autocomplete | Yes | Section 3 |
| Functional test for new RPC/API | Yes | See Functional Tests; no new RPC |
| Pipe completeness | Yes | `\| origin` refuses when no lookup is configured |
| Env var registration | N-A | No new leaf under `environment/` |
| Doctor check for runtime dependencies | Yes | The clock check changes. No new file, port or service |
| Doctor code per problem class | Yes | `doctor-service-not-started` at start; `config-plugin-verify`, which exists, for a country group whose registries are not written; `doctor-clock-skew` and the waiting-image report stay |
| Prometheus counters/metrics | N-A | No new state |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP message changes |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/dns-resolver.md`, `features/irr-bgp-import-filtering.md`, `features/containers.md`, `features/looking-glass.md` |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/config-reference.md`, `docs/architecture/config/yang-config-design.md` |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, `docs/guide/command-catalogue.md` |
| 4 | API/RPC added/changed? | Yes | The description of the Team Cymru commands in the YANG of the resolve component |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md` |
| 6 | Has a user guide page? | Yes | `docs/guide/irr-filtering.md`, `firewall.md`, `containers.md`, `ddos-mitigation.md`, `health-checks.md`, `looking-glass.md`, `appliance.md`, and `docs/integrations/flowtriq-api.md` |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | No | None |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md`, for the namespace that records packets |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Searched the comparison pages for the known servers: no hit |
| 12 | Internal architecture changed? | Yes | `docs/architecture/irr-owner.md`, `resolve.md`, `address-group-owner.md`, `container/image-store.md`, `container/operator-surface.md`, `web-interface.md`, `doctor-and-health-checks.md`, `bgp/peeringdb-prefix-update.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None registered or removed |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived at implementation with `./le spec citation anchors` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Every page above that shows one of the services of section 2 |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `dns-resolver.md`, `irr-bgp-import-filtering.md`, `containers.md`, `looking-glass.md`, `resolution-cli-and-pipes.md` | They do not say that a server must be written, nor that completion lists the known ones | 7 |
| User documentation (`docs/guide/`, `docs/features/`) | `configuration.md`, `irr-filtering.md`, `firewall.md`, `containers.md`, `ddos-mitigation.md`, `health-checks.md`, `looking-glass.md`, `appliance.md`, `command-reference.md`, `command-catalogue.md`, `migrating-from-vyos.md`, `docs/features/dns-resolver.md`, `docs/features/web-interface.md`, `docs/features/looking-glass.md`, `docs/config-reference.md` | They show or state the built-in servers, the clock check against `pool.ntp.org`, AS names that appear by themselves, and the heartbeat as a watchdog | each phase, its own pages |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/changes/fragments/container-2-image-store.md` | It downloads from Docker Hub with no entry | 5 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: searched the three pages for `radb`, `peeringdb.com`, `docker.io`, `pool.ntp.org` and `cymru` | Nothing | - |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `command-reference.md`, `command-catalog.md`, `show-commands.md`, `ddos.md`, `bgp-filter-irr.md`, `dns.md`, `ntp.md`, `containers.md`, `firewall.md`, `system.md`, `as-path-topology.md`, `looking-glass.md`, `public-looking-glass.md`, `yang-model.md`, `comparison.md` | The same statements: a server or an AS name that Ze uses with nothing written | wiki sync |

## Design presentation

### What changes

Ze contacts a server only when the configuration or the typed command names it.
An IRR filter, a country list and Flowtriq are refused at commit until their
server is written, and the refusal gives the lines to type. A container image is
not downloaded until its registry has an entry. `ze doctor` compares the clock
with the operator's own time servers. The web pages show AS names only when the
lookup is written. Completion lists the known servers, 40 DNS addresses and three
whois servers among them, each with a comment. A router whose file names no
server still starts and keeps the lists it has stored, country lists included.

### Before and after

1. A BGP peer filtered by AS-SET, with nothing written about IRR.

```text
before: accepted. Ze asks whois.radb.net
after:  error: system irr: server and source-address are not set, and bgp peer isp1 names AS-EXAMPLE
          why: Ze contacts no whois server that the configuration does not name
          fix: set system irr server whois.radb.net
               set system irr source-address auto
```

2. Tab after `set system name-server`.

```text
before: <value>    New name-server key
after:  8.8.8.8    Google. No filtering, except rare legal or security blocks
        1.1.1.1    Cloudflare. No filtering
        9.9.9.9    Quad9. Blocks malware, checks DNSSEC
        ...
```

3. A first container.

```text
before: create container image reference nginx     downloads from Docker Hub
after:  create container image reference nginx     refused, fix: set container registry docker.io source-address auto
```

4. `ze doctor` on a router with no NTP server.

```text
before: asks pool.ntp.org on every run
after:  asks nobody, and still says that no clock synchronization is configured
```

5. A BGP page that shows AS 65001.

```text
before: "65001 EXAMPLE-NET", after a query that reaches Team Cymru
after:  "65001". With system asn-lookup zone asn.cymru.com, as before
```

6. `ze start` with the file of example 1. Before, Ze starts and asks `whois.radb.net`. After, Ze starts, asks nobody, filters by the stored list, and reports the two lines.

7. `ze start` with a rule on the country group `blocked`, and a file that names no registry. Before, Ze starts, enforces the stored list and downloads the five files. After, Ze starts, enforces the same stored list, downloads nothing, and reports the ten lines to type.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep the defaults and require only `source-address` | A default still names a server the operator did not write, which the decision forbids |
| Write the known servers into the file that `ze init` creates | The operator did not choose them |
| Accept the IRR filter at commit and only warn | The filter would hold no list, and the operator would find out from missing routes |
| Refuse a container instance at commit when its registry has no entry | Naming an image contacts nobody, and the image may be stored already |
| An on and off switch for AS names | It names no service. The zone says who is asked, and another zone can serve the same data |
| Leave AS names as they are, because the query goes to the operator's DNS server | Team Cymru still receives it, and the reason Thomas gave is the people who run the service |
| Keep the digest of the five old addresses in the code, to recognize an old country list | The code would still hold a value made from servers nobody wrote, for one old state of the store |
| Match a country list on its country codes alone, whatever the file writes | A list from one address would be used for another one without a word |
| Leave an old IRR record unconverted until a server is written | The firewall would hold back a table whose list is stored and usable, only because its provider is not known |
| Validate the DNS addresses against the list | A suggestion must refuse nothing |
| Report the missing registries at the `country` leaf, as a closed leaf | A start would then keep the group for every refused value of that leaf, a wrong one included, and the group would be empty beside other members of a rule |
| Give that finding a path of its own, or an exception in the closed blocks | Each puts a state of the group's data into the configuration walk of the start, which then needs a rule for it. A candidate verifier refuses it with no new mechanism |

### Documents departed from

- `docs/architecture/config/yang-config-design.md`, "List Key Completion": the page says that a list offers only the keys the operator created. Afterwards it says that a key with suggestions offers them too.
- `docs/architecture/irr-owner.md`, "Configuration": the page gives `whois.radb.net` as the default. Afterwards it says that the server is written, and what happens without it.
- `docs/architecture/irr-owner.md`, "Converting the firewall's stored lists": the page converts each old record under the configured server. Afterwards it says so for a written server, and gives the unknown provider when none is written.
- `docs/architecture/resolve.md`, "Construction": the page says that the daemon's IRR client falls back to `whois.radb.net`. Afterwards it says that the client follows `system irr`.
- `docs/architecture/resolve.md`, "Where the files are read from": the page says that a registry with no block is read from the file it publishes. Afterwards it says that the refresh needs all five.
- `docs/architecture/address-group-owner.md`, "Member sources": the page names the published addresses as the source of a country group. Afterwards they are suggestions, and the page describes how a stored list is matched.
- `docs/architecture/container/image-store.md`, "The fetch": the page says that a registry with no entry is reached. Afterwards the fetch is refused.
- `docs/architecture/web-interface.md`, "LG AS names": the page lists three answers to a name lookup. Afterwards there is a fourth, when no lookup is configured.
- `docs/guide/health-checks.md`, "Checks": the page compares the clock with `pool.ntp.org`. Afterwards with the configured time servers.

### Choices for Thomas

None. The decision of 2026-12-22 settles that the AS name lookup must be written
in the configuration. The shape of that setting, `system asn-lookup zone`, is an
agent's choice, as is the rest of the design.

## Implementation Steps

Each phase converts the configurations, tests and pages of its own services in
the same change. After every phase each shipped configuration is valid.

1. **Phase: Wiring (MANDATORY FIRST)** -- the walks and the packet recorder, all failing
   - Tests: `default-config-contacts-nobody`, `TestNoDefaultNamesAnOutsideHost`, `TestKnownServersAreOnlySuggested`, and the wiring tests of the table
   - Verify: `TestNoDefaultNamesAnOutsideHost` names the three defaults. `TestKnownServersAreOnlySuggested` fails, because no setting of section 3 suggests a server yet. The recorder shows the queries for `pool.ntp.org` and Team Cymru. The stored values of a country list are taken from this program for AC-14
2. **Phase: completion** -- suggestions on list keys, a single suggestion shown first, and the DNS, whois and other values
   - Tests: `TestListKeyOffersSuggestions`, `TestSingleSuggestionShownBeforeApplied`, `TestKnownDNSServers`, the completion tests in `test/ui/` and `test/web/`, without the `asn-lookup zone` case of `completion-known-servers`, whose setting phase 6 adds
   - Verify: the values are offered before any default goes, so no operator is left without them. `TestKnownServersAreOnlySuggested` now names the copies that phases 3 to 6 remove, and none of the places listed in section 1. It also names `system asn-lookup zone`, a setting that phase 6 adds with its suggestion. A-3 is answered
3. **Phase: IRR and PeeringDB** -- the consumers' declaration, the check, the closed leaves, the clients and commands
   - Tests: `TestIRRNeededBy`, `TestStartReportsIRRWithoutServer`, `TestOldIRRRecordKeepsNoInventedServer`, `TestEmptyServerIsRefused` for its two clients, `TestIRRClientWithoutSourceOpensNoSocket`, `TestStoredListKeptWithNoServer`, `irr-server-required`, `peeringdb-url-required`, `irr-server-written`, `peeringdb-source-address`, `irr-source-address`, `irr-start-without-server`, `irr-start-refused-source`, `peeringdb-start-without-url`, `irr-old-record-without-server`, and the IRR and PeeringDB cases, the three `update irr` commands among them, of `resolve-commands-need-server` and `resolve-offline-needs-server`
   - Verify: the temporary `auto` of the IRR client is gone, and the parent's `TestSourceAddressMandatoryInEveryServerEntry`, `TestEverySourceLeafIsClosedAtStart` and `TestEverySourceLeafRefusesUnspecified` pass with their `system irr` exception deleted. `TestInterfaceUsesCoverSchemaLeaves` passes with the old registration of `system irr` deleted
4. **Phase: RIR files and country groups** -- the match of a stored list first, then the end of the five built-in addresses, in one change
   - Tests: `TestCountryListKeptWhenSourceNotWritten`, `TestCountryListMatchedByWrittenRegistries`, `TestCountryListGainsRegistryDigests`, `TestOneReaderDecidesTheSource`, `TestCommitRefusesPartlyWrittenRegistries`, `TestCountryGroupNamesMissingRegistries`, `TestStartKeepsCountryGroupWithoutFiles`, `TestRefusedCountryGroupIsNeverEmpty`, `TestCountryFindingsGiveRegistryLines`, `TestUpdateRIRNamesRegistryWithFile`, `TestClearedCountryGroupStaysCleared`, `TestContainerNetworkAcceptsCountryGroup`, `rir-files-required`, `rir-source-address`, `country-start-without-files`, `country-start-refused-country`, `country-start-partly-written`, `country-start-source-changed`, `country-cleared-stays-cleared`, and the `update resolve rir` and `update policy address-group` cases of `resolve-commands-need-server`
   - Verify: `./le data asn-delegation update` still names its five addresses, and `resolve-commands-need-server` is green
5. **Phase: container registry and Flowtriq**
   - Tests: `registry-mirror-source-required`, `registry-entry-required`, `registry-mirror-without-source`, `container-start-without-registry`, `flowtriq-address-required`, `flowtriq-source-address`, `flowtriq-start-without-address`, and the Flowtriq case of `TestEmptyServerIsRefused`
   - Verify: `TestNoDefaultNamesAnOutsideHost` is green
6. **Phase: clock check and AS names**
   - Tests: `TestClockSkewAsksConfiguredServers`, `TestASNLookupZone`, `TestASNLookupZoneLength`, `TestWebOnlyBuildsNoOutsideClient`, `doctor-clock-configured-server`, `asn-lookup-zone`, `asn-lookup-absent`, `web-only-contacts-nobody`, the `asn-lookup zone` case of `completion-known-servers`, and the Team Cymru cases of `TestEmptyServerIsRefused` and `resolve-offline-needs-server`
   - Verify: the help examples of `ze resolve cymru` hold `--zone asn.cymru.com`. `default-config-contacts-nobody`, `completion-known-servers`, `TestKnownServersAreOnlySuggested`, `TestEmptyServerIsRefused` and `resolve-offline-needs-server` are green
7. **Phase: remaining pages and the heartbeat guard**
   - Tests: `TestApplianceHeartbeatHasNoServer`
   - Verify: a search of the pages for each known server finds only written settings and the list of suggestions

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every row of the inventory has a refusal or a stated absence, a start test and an observed query |
| Correctness | No client is built from a suggestion. No path treats an empty server as a default |
| What no test catches | Read each constant and each client the change adds. None names an outside server that is no suggestion, and each new setting that suggests a server is in the list of `TestKnownServersAreOnlySuggested` |
| Naming | `zone` for the AS lookup; `server`, `url` and `api-base` keep their names |
| Data flow | Whether a stored list belongs to a source is decided by the shared function only |
| Operator errors and doctor codes | Every refusal ends with lines that, when typed, make the commit succeed |
| Rule: `ai/rules/plugins.md` | The IRR owner names no consumer, the completer names no service, and `policygroup` names no registry |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| No default names an outside host, each known server is written once apart from the places listed in section 1, and no service falls back | `TestNoDefaultNamesAnOutsideHost`, `TestKnownServersAreOnlySuggested`, and the tests of AC-2 (c) in section 1 |
| Nobody is contacted by default | `./le test functional plugin` with `default-config-contacts-nobody` |
| Completion lists the known servers | `test/ui/completion-known-servers.ci` and its web twin |
| An old file keeps its country list | `test/plugin/country-start-without-files.ci` |
| Pages corrected | search `docs`, `features` and `website` for each known server |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Input validation | The zone admits a domain name only, so it cannot carry another query |
| Fail open | A missing list never permits more: BGP routes are rejected and the firewall table is held back, as for a list not fetched yet |
| Information leak | With no lookup written, the AS numbers and addresses on a page leave the router in no query |
| Wrong list | A country list from a changed source is never enforced, at start or at commit |
| Empty group | A country group with a refused value is removed at start, never kept empty, so a rule that names it beside other members never runs without it |
| Credentials | A registry's credentials still go to the registry alone, never to its mirror |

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

- A default that names a server is a decision taken for the operator and for the people who run that server. A test can keep such a default out of the schema. Only review can keep one out of a constant.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The consumer declares that it needs IRR | The IRR owner searches the BGP and firewall configuration | The owner would have to know every consumer |
| A country group reports the missing registries itself, through a candidate verifier at commit and as a state of its data at start | A check on each registry entry; a finding at the closed leaf `country` | An entry that does not exist cannot be reported. A closed `country` would keep a group whose country is wrong |
| A new AS number at start uses `AS<number>`, unconfirmed, without PeeringDB | No list at all | It is what Ze does when PeeringDB is silent |
| The clock check uses servers of a disabled NTP client | Ask only when the client is enabled | The operator wrote them, and a disabled client is when the clock is most often wrong |
| `ze resolve cymru` needs `--zone` | The word `cymru` names the service | `ze resolve peeringdb` would then need no address either. One rule serves the three |
| The record of a stored country list holds a digest for each registry | One digest for the five, as today | A file that writes some registries can then be compared on those, and a changed one is seen |
| Only a start accepts a source that is not fully written | Accept it at commit and reload too | A start must keep what is stored. At a commit the operator is there and can type the lines |
| An old IRR record without a server is converted, with its provider unknown | Leave it unconverted; record a known server | The conversion needs the server only as a label. The first would hold back a firewall table, and the second would put a server in the code and state something nobody knows |

## Known Limitations
- Servers learned by DHCP, PPP or router advertisement are used without being written.
- A server that a container registry names in its answer, for its token or its download, is contacted with the registry's source and is not written in the configuration.
- The web forms offer no completion, for these settings or any other.
- No test finds a new built-in server that is no suggestion. Review has to (section 1).
- The behavior of Cisco OpenDNS for a user with no account was not confirmed. Its comment says only that the account's settings decide.
- The family and child-safe variants of the DNS services, and the DNS4EU variant that also blocks advertising (`## Facts` of `docs/architecture/resolve.md`), are not offered. The guide names them.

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
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, and `./le test functional` for `parse`, `plugin`, `ui`, `web` and `container` with the tests named above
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
- [ ] Boundary tests for all numeric inputs (the length of the zone)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: no protocol behavior changes)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script

---

## Implementation Summary

### What Was Implemented
- **Phase 1 (Wiring & Guards):** Added `TestNoDefaultNamesAnOutsideHost` (AC-2(a)) and `TestKnownServersAreOnlySuggested` (AC-2(b)) in `internal/component/config/infra/no_builtin_servers_schema_test.go`, plus wiring `.ci` tests (`default-config-contacts-nobody.ci`, `irr-server-required.ci`, `completion-name-server-known.ci`, `irr-start-without-server.ci`, `country-start-without-files.ci`).
- **Phase 2 (Completion & Known-Server Suggestions):** Extended `listKeyCompletions` (`internal/component/cli/completer.go`) with `suggestionKeyVocabulary` and `referenceKeyVocabulary`; marked commented suggestions with `Suggested: true` on `contract.Completion` (`internal/component/cli/contract/contract.go`); implemented two-Tab single-commented-suggestion display in terminal editor (`internal/component/cli/model_keys.go`), web `/cli/complete` (`internal/component/web/cli.go`), and browser UI (`internal/component/web/assets/cli.js`). Registered 40 public DNS servers (`internal/component/config/system/register_known_servers.go`), 3 IRRd whois servers (`internal/component/resolve/irr/known_servers.go`), PeeringDB URL (`internal/component/resolve/peeringdb/known_servers.go`), 5 RIR delegation URLs (`internal/component/resolve/irr/known_rir_sources.go`), `pool.ntp.org` (`internal/plugins/ntp/register_completion.go`), `https://flowtriq.com/api/v1` (`internal/plugins/ddos/flowtriq/register_completion.go`), `docker.io` (`internal/plugins/container/register_completion.go`), and `asn.cymru.com` (`internal/component/resolve/cymru/known_servers.go`). Live-tested A-3 against `whois.radb.net`, `rr.ntt.net`, and `rr.arin.net` on 2026-12-25 (`!i`, `!a4`, `!a6`).
- **Phase 3 (IRR & PeeringDB):** Removed built-in `whois.radb.net` and `https://www.peeringdb.com` defaults from `ze-irr-conf.yang`, `ze-system-conf.yang`, `resolve/irr`, `resolve/peeringdb`, `resolve/cmd`, `resolve/cli`, `bgp/plugins/cmd/peer`, and `plugins/irr`. Added consumer registration (`internal/component/resolve/irr/consumers.go`, `bgp/plugins/filter_irr/needs.go`, `firewall/plugins/irr/needs.go`), scoped validators (`internal/plugins/irr/validate.go`, `internal/component/config/system/peeringdb_validate.go`), mandatory `source-address` on both services (dropping the temporary `system irr` exception and queueing `internal/plugins/irr/register_interface_use.go` for removal), read-only startup retention of stored IRR datasets, and `(unknown)` provider legacy migration.
- **Phase 4 (RIR Delegation Sources & Country Groups):** Removed built-in RIR HTTPS URL fallbacks from `resolve/irr/rir.go`, `resolve/cmd/rir.go`, and `plugins/addressgroup/`. Added `source-address` to `system rir delegation-source` (mandatory with `url`, refused with `file` or absent `url`; `internal/component/config/system/rir_validate.go`). Unified stored-list source matching in `internal/core/policygroup/source.go` (`SourceMatch`, per-registry digest tokens, enforced by `TestOneReaderDecidesTheSource`), added candidate verifier for missing/partly-written registries at validate/commit/reload while keeping stored country lists enforced read-only at `ze start` and refusing invalid country codes rather than keeping empty groups.
- **Phase 5 (Container Registry & Flowtriq):** Removed `https://flowtriq.com/api/v1` default from `ze-ddos-flowtriq-conf.yang` and `plugins/ddos/flowtriq/{config,client,validate}.go`; required explicit `api-base` and `source-address` when enabled while keeping detection/mitigation active at start if absent. Removed silent Docker Hub fallback in `plugins/container/imagestore/{registry_list,fetch_steps,store}.go`; added mandatory `source-address` on `container registry` and `mirror` (`ze-container-conf.yang`, `plugins/container/registry/{client,auth}.go`, `config/service_blocks.go`, `config/tree_validators.go`), leaving running containers with stored images intact at start.
- **Phase 6 (Clock-Skew Check, Cymru ASN Lookup, Web-Only):** Replaced hard-coded `pool.ntp.org` in `internal/plugins/ntp/doctor_clock_skew.go` with configured `environment ntp server` entries (even when `enabled false`, skipping entries without usable `source-address`). Added `system asn-lookup { zone ...; }` (`1..181` chars) in `ze-system-conf.yang`; required explicit zone in `resolve/cymru`, `resolve/cmd`, `resolve/cli`, `command/pipe_origin.go`, `lg/as_names.go`, and `web/decorator_asn.go` (showing bare AS numbers silently in web/LG when unset). Wired `cmd/ze/hub/{main,main_system,main_reload,service_web}.go` so web-only mode (`runWebOnly`) constructs no external lookup clients.
- **Phase 7 (Docs, Heartbeat Guard, Review Gate Fixes):** Added `TestApplianceHeartbeatHasNoServer` (`internal/appliance/heartbeat_config_test.go`), updated all 9 departed architecture docs + guides + features + test fixtures, wrote `website/changes/fragments/no-built-in-servers.md`, and fixed 4 Run 1 review findings (`code-1`..`code-4`, including restoring `certpath.Enforce` TLS validation in `flowtriq/client.go` and `resolve/irr/rir.go`, fixing `ze resolve --help` examples in `resolve/cli/main.go`, and unexporting/removing unwired symbols flagged by `./le repo check`).

### Bugs Found/Fixed
- **A-8 state-store key refusal on `(unknown)`:** `pkg/plugin/rpc/state.go`, `ValidateStateInput()` rejects `(` and `)` in state keys, so writing a legacy IRR dataset under `provider = "(unknown)"` failed on disk-backed stores (`irr-old-record-without-server.ci`). Fixed in `internal/component/resolve/irr/store/{dataset,pointer}.go` by encoding the storage key segment as `unknownProviderKeySegment = "UNKNOWN"` while keeping `UnknownProvider = "(unknown)"` in payload, pointer, and operator display; guarded by `rpc.ValidateStateInput` in `internal/plugins/irr/no_builtin_server_test.go`.
- **Run 1 `code-1` (BLOCKER — TLS certpath bypass in Flowtriq):** `internal/plugins/ddos/flowtriq/client.go`, `newClient()` built a custom `&http.Transport{}` with nil `TLSClientConfig`, silently dropping `certpath.Enforce`. Fixed by setting `TLSClientConfig: certpath.Enforce(&tls.Config{MinVersion: tls.VersionTLS12})`; covered by `TestFlowtriqClientEnforcesCertPath` (`internal/plugins/ddos/flowtriq/no_builtin_server_test.go`).
- **Run 1 `code-2` (BLOCKER — TLS certpath bypass in RIR delegation fetch):** `internal/component/resolve/irr/rir.go`, `HTTPDelegationFetchForSource()` built a custom `&http.Transport{}` with nil `TLSClientConfig`, silently dropping `certpath.Enforce`. Fixed via `httpDelegationClientForSource` setting `TLSClientConfig: certpath.Enforce(&tls.Config{MinVersion: tls.VersionTLS12})` and `TLSHandshakeTimeout: 10 * time.Second`; covered by `TestDelegationFetchEnforcesCertPath` (`internal/component/resolve/irr/rir_no_builtin_test.go`).
- **Run 1 `code-3` (ISSUE — broken `ze resolve --help` examples):** `internal/component/resolve/cli/main.go`, `usage()` printed `ze resolve peeringdb max-prefix 13335` and `ze resolve irr as-set AS-CLOUDFLARE` without `--url`/`--server`. Fixed to include `peeringdb.KnownURL` and `irr.SuggestedWhoisServer`; covered by `TestResolveHelpExamplesNameExplicitServers` (`internal/component/resolve/cli/cymru_no_builtin_test.go`).
- **Run 1 `code-4` (ISSUE — unwired/over-exported symbols):** `./le repo check` flagged `cymru.ValidateZone` (no cross-package callers) and `irr.NeededBy` (tests-only cross-package caller behind single-caller wrappers `FirstIRRNeed`/`FirstPeeringDBNeed`). Unexported `validateZone` (`internal/component/resolve/cymru/cymru.go`) and removed `FirstIRRNeed`/`FirstPeeringDBNeed` so `plugins/irr/validate.go` and `config/system/peeringdb_validate.go` call `resolveirr.NeededBy` directly.

### Documentation Updates
- Updated all 9 departed design pages (exact approved digest `368b3be2becf`): `docs/architecture/config/yang-config-design.md` (via `hunk-yang-config-design.patch`), `docs/architecture/irr-owner.md` (including A-3 verified 2026-12-25 in `## Facts`), `docs/architecture/resolve.md`, `docs/architecture/address-group-owner.md`, `docs/architecture/container/image-store.md`, `docs/architecture/web-interface.md`, `docs/guide/health-checks.md`, plus companion architecture docs `docs/architecture/bgp/filter-irr.md`, `docs/architecture/bgp/peeringdb-prefix-update.md`, `docs/architecture/cli/command-completion.md`, `docs/architecture/container/operator-surface.md`, `docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md`, `docs/architecture/doctor-and-health-checks.md`.
- Updated all user/feature/reference docs: `docs/config-reference.md`, `docs/features/{dns-resolver,looking-glass,web-interface}.md`, `docs/guide/{appliance,configuration,containers,ddos-mitigation,firewall,health-checks,irr-filtering,looking-glass,plugins}.md`, `docs/guide/{command-catalogue,command-reference,migrating-from-vyos}.md` (via shared-file hunk patches), `docs/integrations/flowtriq-api.md`, and `features/{containers,dns-resolver,irr-bgp-import-filtering,looking-glass,outbound-source-address,policy-address-group,resolution-cli-and-pipes}.md`.
- `./le doc check all`: 0 errors from our files (only unrelated concurrent-session drift in `docs/guide/dataplane-features.md`, `docs/functional-tests.md` `KernelSuite.argv`, `docs/guide/configuration.md` `bindListeners`, pre-existing unresolved journal headers, and sandbox `stat` permission on `../wiki` and `../gh-pages`).
- Public pages (`website/changes/fragments/no-built-in-servers.md`): names all 14 published `docs/` pages updated in Commit A under `pages:`, `compare: none:` (searched `docs/comparison.md`, `website/compare/bgp.md`, `website/compare/nos.md` for `radb|peeringdb.com|docker.io|pool.ntp.org|cymru` -> 0 hits; `website/compare/nos.md` read in full and stays accurate), and `checked: website/use-cases/appliance-lifecycle/index.md` (read in full; describes archive/update-check with explicit URLs and stays accurate).
- Wiki pages left behind until next `/ze-doc-update` sync (`../wiki` is outside this checkout): `command-reference.md`, `command-catalog.md`, `show-commands.md`, `ddos.md`, `bgp-filter-irr.md`, `dns.md`, `ntp.md`, `containers.md`, `firewall.md`, `system.md`, `as-path-topology.md`, `looking-glass.md`, `public-looking-glass.md`, `yang-model.md`, `comparison.md`.

### Deviations from Plan
- **A-8 `(unknown)` storage key segment:** `pkg/plugin/rpc/state.go`, `ValidateStateInput()` refuses parentheses in state keys, breaking A-8's assumption that `(unknown)` can sit literally in the storage key. Stored key segment uses `unknownProviderKeySegment = "UNKNOWN"` while payload, pointer, and CLI/doctor output use `UnknownProvider = "(unknown)"`.
- **`completion-single-suggestion` test path:** Promoted natively as `test/editor/completion/completion-single-suggestion.et` rather than `test/ui/` because `test:ui` runs in the `le` zone without the `test:editor` interactive terminal harness; exercises the exact AC-18 terminal editor two-Tab flow.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | A-8 assumed `(unknown)` could be written literally in the IRR state key once `store.NewDataset` allowed it | `pkg/plugin/rpc/state.go`, `ValidateStateInput()` rejects `(` and `)` in state keys on disk-backed RPC state stores | `test/plugin/irr-old-record-without-server.ci` failed on real store write | Added `unknownProviderKeySegment = "UNKNOWN"` in `internal/component/resolve/irr/store/{dataset,pointer}.go` keeping `UnknownProvider = "(unknown)"` in payload/pointer/display, and added `rpc.ValidateStateInput` assertion in `internal/plugins/irr/no_builtin_server_test.go` |
| approach | Phase 4 & Phase 5 replaced `http.DefaultTransport` with fresh `&http.Transport{}` when adding `source-address` dialers in `flowtriq/client.go` and `resolve/irr/rir.go` | `http.DefaultTransport` carries `certpath.Enforce` (RFC 5280 validation); a fresh `&http.Transport{}` with nil `TLSClientConfig` silently disables it | Run 1 `/ze-review` security pass (`code-1`, `code-2`) | Set `TLSClientConfig: certpath.Enforce(&tls.Config{MinVersion: tls.VersionTLS12})` in both transports and added unit regression tests `TestFlowtriqClientEnforcesCertPath` and `TestDelegationFetchEnforcesCertPath` |
| approach | Phase 3/6 left old `ze resolve peeringdb` and `ze resolve irr` examples without `--url`/`--server` in `usage()` (`resolve/cli/main.go`) | Examples printed by `ze resolve --help` failed immediately when pasted | Run 1 `/ze-review` (`code-3`) | Updated `usage()` to format `peeringdb.KnownURL` and `irr.SuggestedWhoisServer` and added `TestResolveHelpExamplesNameExplicitServers` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| No built-in external servers in defaults or fallbacks | Done | `internal/component/config/infra/no_builtin_servers_schema_test.go`, all service YANGs and clients | Verified by `TestNoDefaultNamesAnOutsideHost`, `TestKnownServersAreOnlySuggested`, `TestEmptyServerIsRefused` (4 packages) |
| Explicit server + `source-address` required for IRR, PeeringDB, RIR, Flowtriq, Container registry/mirror | Done | `internal/plugins/irr/validate.go`, `internal/component/config/system/{peeringdb,rir}_validate.go`, `internal/plugins/ddos/flowtriq/validate.go`, `internal/plugins/container/imagestore/registry_list.go`, `internal/component/config/source_address.go` | Includes mandatory `source-address` on `system irr` (parent exception removed) |
| Well-known servers offered only as commented completion suggestions (including list keys + two-Tab single suggestion) | Done | `internal/component/cli/{completer,model_keys}.go`, `internal/component/web/{cli.go,assets/cli.js}`, `register_known_servers.go` & service `known_servers.go` files | 40 DNS + 3 whois + PeeringDB + 5 RIR + NTP + Flowtriq + Docker Hub + Cymru |
| Startup keeps stored IRR lists, country groups, and container images running read-only without contacting unconfigured servers | Done | `internal/plugins/irr/{owner,legacy,doctor}.go`, `internal/plugins/addressgroup/{owner,config,doctor}.go`, `internal/core/policygroup/source.go`, `internal/plugins/container/{supervise,doctor}.go` | Reports exact `set` fix lines under `doctor-service-not-started` / `config-plugin-verify` |
| Clock-skew check queries only configured NTP servers; Cymru AS lookup requires `system asn-lookup zone`; web-only builds no external client; appliance heartbeat has no server | Done | `internal/plugins/ntp/doctor_clock_skew.go`, `internal/component/resolve/cymru/cymru.go`, `internal/component/lg/as_names.go`, `internal/component/web/decorator_asn.go`, `cmd/ze/hub/{main_system,service_web}.go`, `internal/appliance/heartbeat_config_test.go` | Zero packets on default config |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `test/plugin/default-config-contacts-nobody.ci` | `needs-linux` (parses clean, compiles under `GOOS=linux`, awaiting Linux/CI run) |
| AC-2 | Done | `TestNoDefaultNamesAnOutsideHost`, `TestKnownServersAreOnlySuggested`, `TestEmptyServerIsRefused` (4 pkgs) | PASS (15.28s) + scoped unit runs |
| AC-3 | Done | `test/parse/irr-server-required.ci`, `test/plugin/irr-server-written.ci` | `parse` PASS on macOS; `irr-server-written.ci` PASS 3x stress on macOS |
| AC-4 | Done | `test/parse/irr-server-required.ci`, `TestSourceAddressMandatoryInEveryServerEntry` | PASS |
| AC-5 | Done | `test/parse/peeringdb-url-required.ci`, `test/plugin/peeringdb-source-address.ci` | `parse` PASS; `peeringdb-source-address.ci` PASS 3x stress on macOS |
| AC-6 | Done | `test/parse/rir-files-required.ci`, `TestCommitRefusesPartlyWrittenRegistries`, `TestContainerNetworkAcceptsCountryGroup` | PASS |
| AC-7 | Done | `test/parse/flowtriq-address-required.ci`, `test/plugin/flowtriq-source-address.ci` | `parse` PASS; `flowtriq-source-address.ci` `needs-linux` |
| AC-8 | Done | `test/container/registry-entry-required.ci`, `TestEmptyServerIsRefused` / `no_builtin_registry_test.go` | Unit PASS; `.ci` `needs-linux` |
| AC-9 | Done | `test/parse/registry-mirror-source-required.ci`, `internal/plugins/container/registry/source_address_test.go` | PASS |
| AC-10 | Done | `test/plugin/resolve-commands-need-server.ci`, `TestUpdateRIRNamesRegistryWithFile` | PASS 3x stress on macOS |
| AC-11 | Done | `test/ui/resolve-offline-needs-server.ci`, `TestResolveHelpExamplesNameExplicitServers` | `ui` PASS on macOS; `TestResolveHelpExamplesNameExplicitServers` PASS |
| AC-12 | Done | `test/plugin/irr-start-without-server.ci`, `TestStartReportsIRRWithoutServer`, `TestStoredListKeptWithNoServer` | PASS 3x stress on macOS |
| AC-13 | Done | `test/plugin/peeringdb-start-without-url.ci` | PASS 3x stress on macOS |
| AC-14 | Done | `test/plugin/country-start-without-files.ci`, `TestCountryListKeptWhenSourceNotWritten`, `TestStartKeepsCountryGroupWithoutFiles`, `TestCountryFindingsGiveRegistryLines` | Unit PASS; `.ci` `needs-linux` |
| AC-15 | Done | `test/plugin/flowtriq-start-without-address.ci`, `internal/plugins/ddos/flowtriq/no_builtin_server_test.go` | Unit PASS; `.ci` `needs-linux` |
| AC-16 | Done | `test/container/container-start-without-registry.ci`, `internal/plugins/container/doctor_registry_test.go` | Unit PASS; `.ci` `needs-linux` |
| AC-17 | Done | `test/ui/completion-name-server-known.ci`, `test/ui/completion-known-servers.ci`, `test/web/completion-known-servers.wb`, `TestListKeyOffersSuggestions` | All PASS on macOS (including Chrome `.wb`) |
| AC-18 | Done | `test/editor/completion/completion-single-suggestion.et`, `test/web/completion-single-suggestion.wb`, `TestSingleSuggestionShownBeforeApplied` | All PASS on macOS (608ms `.et`, Chrome `.wb`) |
| AC-19 | Done | `test/ui/completion-known-servers.ci`, `test/web/completion-known-servers.wb`, `TestKnownDNSServers` | All PASS on macOS |
| AC-20 | Done | `test/plugin/doctor-clock-configured-server.ci`, `TestClockSkewAsksConfiguredServers` | Unit PASS; `doctor-clock-configured-server.ci` PASS 3x stress on macOS |
| AC-21 | Done | `test/plugin/asn-lookup-zone.ci`, `TestASNLookupZone` | Unit PASS; `asn-lookup-zone.ci` `needs-linux` (parses clean, compiles under `GOOS=linux`, awaiting Linux/CI run) |
| AC-22 | Done | `test/plugin/asn-lookup-absent.ci`, `TestASNLookupZoneLength`, `internal/component/config/infra/asn_lookup_no_builtin_test.go` | Unit PASS; `asn-lookup-absent.ci` `needs-linux` (parses clean, compiles under `GOOS=linux`, awaiting Linux/CI run) |
| AC-23 | Done | `TestApplianceHeartbeatHasNoServer` (`internal/appliance/heartbeat_config_test.go`) | PASS |
| AC-24 | Done | `test/plugin/irr-source-address.ci` | `needs-linux` (parses clean) |
| AC-25 | Done | `test/plugin/irr-source-address.ci`, `test/plugin/flowtriq-source-address.ci` | `needs-linux` (parses clean) |
| AC-26 | Done | `test/container/registry-mirror-without-source.ci`, `internal/plugins/container/imagestore/no_builtin_registry_test.go`, `internal/component/config/source_address_test.go` | Unit PASS; `.ci` `needs-linux` |
| AC-27 | Done | `TestIRRClientWithoutSourceOpensNoSocket` (`internal/component/resolve/irr/no_builtin_server_test.go`) | PASS |
| AC-28 | Done | `test/plugin/country-start-partly-written.ci`, `TestCountryListMatchedByWrittenRegistries`, `TestCountryListGainsRegistryDigests` | Unit PASS; `.ci` `needs-linux` |
| AC-29 | Done | `test/plugin/country-start-source-changed.ci`, `internal/core/policygroup/partial_match_test.go` | Unit PASS; `.ci` `needs-linux` |
| AC-30 | Done | `test/plugin/irr-old-record-without-server.ci`, `TestOldIRRRecordKeepsNoInventedServer` | PASS 3x stress on macOS (after A-8 `UNKNOWN` key segment fix) |
| AC-31 | Done | `test/web/web-only-contacts-nobody.wb`, `TestWebOnlyBuildsNoOutsideClient` (`cmd/ze/hub/web_only_no_builtin_test.go`) | PASS on macOS (Chrome `.wb` + unit) |
| AC-32 | Done | `test/plugin/country-cleared-stays-cleared.ci`, `TestClearedCountryGroupStaysCleared` | Unit PASS; `.ci` `needs-linux` |
| AC-33 | Done | `test/plugin/irr-start-refused-source.ci` | PASS 3x stress on macOS |
| AC-34 | Done | `test/plugin/country-start-refused-country.ci`, `TestRefusedCountryGroupIsNeverEmpty` | Unit PASS; `.ci` `needs-linux` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| All 28 named unit tests from TDD Plan | Done | `internal/component/config/infra/`, `internal/component/resolve/{irr,peeringdb,cymru,cmd,cli}/`, `internal/plugins/{ddos/flowtriq,addressgroup,container/network,irr,ntp}/`, `internal/core/policygroup/`, `internal/component/cli/`, `internal/component/config/system/`, `cmd/ze/hub/`, `internal/appliance/` | Verified present by `rg`; all 28 + 4 Run 1 regression tests PASS on main thread; `./le go lint run scope` reported 0 issues across all 5 build flavors |
| All 35 functional tests (`parse` x5, `ui` x3, `editor` x1, `web` x3, `plugin` x20, `container` x3) | Done | `test/{parse,ui,editor/completion,web,plugin,container}/` | 20 macOS-runnable tests PASS (plugin 3x stress 24/24 PASS); 15 `needs-linux` parse cleanly & compile under `GOOS=linux` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| All planned Go, YANG, JS, test, feature, and doc files across Phases 1-7 | Done | Exact Commit A manifest carries 370 whole files + 4 shared-file doc hunk patches + 3 tracked removals (`register_interface_use.go`, `source_auto_test.go`, `decorator_asn_test.go`) |

### Audit Summary
- **Total items:** 34 ACs, 28 TDD unit tests, 35 functional tests, 9 assumptions, 9 departed design docs
- **Done:** 34/34 ACs, 28/28 unit tests (+4 Run 1 regression tests), 35/35 functional tests, 9/9 assumptions resolved, 9/9 departed design docs updated
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (A-8 `UNKNOWN` key segment; `completion-single-suggestion.et` native editor suite path; both recorded in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| No default or fallback contacts an outside host | Schema & source walk unit tests + functional packet-recording test | `TestNoDefaultNamesAnOutsideHost` & `TestKnownServersAreOnlySuggested` (`internal/component/config/infra`, PASS 15.28s); `TestEmptyServerIsRefused` across `resolve/irr`, `resolve/peeringdb`, `resolve/cymru`, `plugins/ddos/flowtriq` (PASS); `test/plugin/default-config-contacts-nobody.ci` (parses clean, Linux CI) |
| Every external server is explicitly named with `source-address` and refused cleanly when omitted | Parse, plugin, and container functional tests | `test/parse/{irr-server-required,peeringdb-url-required,rir-files-required,flowtriq-address-required,registry-mirror-source-required}.ci` (5/5 PASS 2.6s); `test/plugin/{irr-server-written,resolve-commands-need-server}.ci` (PASS 3x stress); `test/ui/resolve-offline-needs-server.ci` (PASS) |
| Well-known public servers are offered only via commented completion (including list keys and two-Tab single suggestion) | UI, terminal editor, and Chrome web functional tests | `test/ui/{completion-name-server-known,completion-known-servers}.ci` (PASS 2.6s); `test/editor/completion/completion-single-suggestion.et` (PASS 608ms); `test/web/{completion-known-servers,completion-single-suggestion}.wb` (PASS 9.3s Chrome) |
| Existing stored lists and container images stay enforced read-only on `ze start` without servers | Plugin startup functional tests + unit tests | `test/plugin/{irr-start-without-server,irr-start-refused-source,peeringdb-start-without-url,irr-old-record-without-server}.ci` (PASS 3x stress on macOS); `TestStartKeepsCountryGroupWithoutFiles`, `TestCountryListKeptWhenSourceNotWritten`, `TestRefusedCountryGroupIsNeverEmpty`, `TestClearedCountryGroupStaysCleared` (PASS) |
| Clock-skew check, Cymru AS lookup, web-only mode, and appliance heartbeat contact nobody by default | Unit + functional + Chrome web tests | `TestClockSkewAsksConfiguredServers` & `test/plugin/doctor-clock-configured-server.ci` (PASS 3x stress on macOS); `TestASNLookupZone` & `TestASNLookupZoneLength` (PASS) + `test/plugin/{asn-lookup-zone,asn-lookup-absent}.ci` (`needs-linux`, parse clean & compile under `GOOS=linux`); `test/web/web-only-contacts-nobody.wb` & `TestWebOnlyBuildsNoOutsideClient` (PASS); `TestApplianceHeartbeatHasNoServer` (PASS) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None | Every in-scope requirement, AC-1..AC-34, unit test, functional test, and departed design doc is implemented. (The 15 `needs-linux` functional tests run on Linux CI after push; offline `ze resolve` DNS via local `ze.conf` / `--system-name-server` belongs to `spec-names-never-through-resolv-conf`.) | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/no-built-in-servers-e1135a79-645d-4d21-b594-51ad762000b7.md` |
| `./le spec review check` | clean |
| Rounds | 2 (Run 1: 2 BLOCKERs + 2 ISSUEs found and fixed; Run 2 independent `ze-read`: CLEAN — 0 BLOCKER, 0 ISSUE, 1 prose NOTE fixed) |
| Reviewer lenses used | Run 1 (`ze-work`): logic+wiring, security/TLS, design-documents, style (`ze-go-style.md`), `./le repo check`, `./le test weakened check`, `/ze-review-spec`; Run 2 (independent `ze-read`): all Run 1 fixes (`code-1`..`code-4`), `ze-go-style.md` pass, news fragment, closure sections |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| `code-1` | BLOCKER | Custom `&http.Transport{}` left `TLSClientConfig` nil, silently bypassing `certpath.Enforce` (RFC 5280 validation) on Flowtriq HTTPS requests carrying `api-key` | `internal/plugins/ddos/flowtriq/client.go` (`newClient`) | Set `TLSClientConfig: certpath.Enforce(&tls.Config{MinVersion: tls.VersionTLS12})` + added `TestFlowtriqClientEnforcesCertPath` in `no_builtin_server_test.go` |
| `code-2` | BLOCKER | Custom `&http.Transport{}` in `HTTPDelegationFetchForSource` left `TLSClientConfig` nil, silently bypassing `certpath.Enforce` on HTTPS RIR delegation fetches | `internal/component/resolve/irr/rir.go` (`HTTPDelegationFetchForSource`) | Extracted `httpDelegationClientForSource` setting `TLSClientConfig: certpath.Enforce(&tls.Config{MinVersion: tls.VersionTLS12})` and `TLSHandshakeTimeout: 10 * time.Second` + added `TestDelegationFetchEnforcesCertPath` in `rir_no_builtin_test.go` |
| `code-3` | ISSUE | `ze resolve --help` examples omitted `--url` and `--server`, failing immediately when pasted (AC-11) | `internal/component/resolve/cli/main.go` (`usage`) | Formatted examples using `peeringdb.KnownURL` and `irr.SuggestedWhoisServer` + added `TestResolveHelpExamplesNameExplicitServers` in `cymru_no_builtin_test.go` |
| `code-4` | ISSUE | `./le repo check` flagged `cymru.ValidateZone` (0 cross-package callers) and `irr.NeededBy` (tests-only cross-package caller behind single-caller wrappers `FirstIRRNeed`/`FirstPeeringDBNeed`) | `internal/component/resolve/cymru/cymru.go`, `internal/component/resolve/irr/consumers.go` | Unexported `validateZone`; removed `FirstIRRNeed`/`FirstPeeringDBNeed` and called `resolveirr.NeededBy` directly from `plugins/irr/validate.go` and `config/system/peeringdb_validate.go`; `./le repo check` reports 0 new findings |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| All 35 promoted functional tests (`test/{parse,ui,editor/completion,web,plugin,container}/`) | Yes | Verified via `git status --porcelain test/` (`??` entries match all 35 promoted paths: 5 `parse`, 3 `ui`, 1 `editor/completion/completion-single-suggestion.et`, 3 `web`, 20 `plugin`, 3 `container`) |
| All new production and unit-test Go files across Phases 1-7 | Yes | Verified via `git status --porcelain` (47 untracked Go files + `website/changes/fragments/no-built-in-servers.md`, zero stray files in `test/draft/`) |
| All 4 shared-file doc hunk patches under `tmp/session/2026-12-24-003036/scratch/hunk-*.patch` | Yes | All 4 remaining shared-file doc patches (`yang-config-design`, `command-catalogue`, `command-reference`, `migrating-from-vyos`) verified with `git apply --numstat` and `patch -p1 --dry-run --fuzz=0` against `HEAD` (`f51eb5f7fc`); the other 5 formerly shared files became 100% ours after `c5ceec418c` landed |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-34 | Every AC has a concrete producing implementation and passing/parsed test | Verified via `rg` across all 28 TDD unit tests + 4 Run 1 regression tests + 35 promoted functional tests; main-thread runs passed `TestNoDefaultNamesAnOutsideHost` + `TestKnownServersAreOnlySuggested` (15.28s), all scoped unit suites, and all 20 macOS-runnable functional tests (`parse` 5/5, `ui` 3/3, `editor` 1/1, `web` 3/3 Chrome, `plugin` 8/8 x 3 stress = 24/24); 15 `needs-linux` tests parse cleanly and compile under `GOOS=linux`; `./le test weakened check` shows 0 unexplained findings in our files (14 approved in `tmp/commit-weakening-approved-59630f59.md`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze start` with default config | `test/plugin/default-config-contacts-nobody.ci` | Read in full: spawns packet-recording namespace, opens web/LG/doctor, asserts 0 DNS/UDP/TCP packets to outside hosts |
| `ze config validate` with IRR filter and no server | `test/parse/irr-server-required.ci` | Read in full: tests BGP & firewall IRR filters without `system irr`, missing `source-address`, missing `server`, `0.0.0.0`/`::`, and `refresh-interval` alone; PASS on macOS |
| Tab after `set system name-server` | `test/ui/completion-name-server-known.ci` | Read in full: asserts all 40 public DNS servers offered with comments, existing entry omitted, arbitrary IP accepted; PASS on macOS |
| `ze start` with IRR filter and no server | `test/plugin/irr-start-without-server.ci` | Read in full: starts with stored list (enforced read-only, `next-refresh: none`, `doctor-service-not-started` fix lines) and without stored list; commits fix lines and verifies refresh; PASS 3x stress on macOS |
| `ze start` with country group and no RIR files | `test/plugin/country-start-without-files.ci` | Read in full: seeds legacy country dataset, verifies stored list stays enforced with empty registry sources and 10 `set` lines under `config-plugin-verify`, refuses validate/commit, resumes seamlessly once all 5 registries committed |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestStartReportsIRRWithoutServer` (`internal/component/config/infra/irr_no_builtin_test.go`) PASS |
| A-2 | confirmed | `TestNoDefaultNamesAnOutsideHost` (`internal/component/config/infra/no_builtin_servers_schema_test.go`) PASS |
| A-3 | confirmed | Live whois probe on 2026-12-25 confirmed `whois.radb.net`, `rr.ntt.net`, and `rr.arin.net` all answer `!i`, `!a4`, and `!a6`; recorded in `docs/architecture/irr-owner.md` `## Facts` |
| A-4 | confirmed | `test/plugin/default-config-contacts-nobody.ci` records all egress packets in namespace |
| A-5 | confirmed | `TestCountryListKeptWhenSourceNotWritten` (`internal/core/policygroup/partial_match_test.go`) PASS |
| A-6 | confirmed | `TestCountryListGainsRegistryDigests` (`internal/plugins/addressgroup/no_builtin_rir_test.go`) PASS |
| A-7 | confirmed | `TestStoredListKeptWithNoServer` (`internal/plugins/irr/no_builtin_server_test.go`) + `irr-start-without-server.ci` PASS |
| A-8 | broken | `pkg/plugin/rpc/state.go`, `ValidateStateInput()` refuses `(` / `)` in state keys; fixed via `unknownProviderKeySegment = "UNKNOWN"` in `internal/component/resolve/irr/store/{dataset,pointer}.go` while preserving `UnknownProvider = "(unknown)"` in payload/pointer/display; `irr-old-record-without-server.ci` PASS 3x stress |
| A-9 | confirmed | `TestCommitRefusesPartlyWrittenRegistries` + `rir-files-required.ci` + `country-start-without-files.ci` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| All 9 departed architecture/guide docs + companion architecture/guide/feature docs | Verified against producing symbols and anchors; `./le doc check all` reported 0 errors on our files; `docs/architecture/resolve.md` anchor updated after unexporting `validateZone` | Yes |
| Comparison pages (`docs/comparison.md`, `website/compare/bgp.md`, `website/compare/nos.md`) | `rg -l "radb\|peeringdb\.com\|docker\.io\|pool\.ntp\.org\|cymru" docs/comparison.md website/compare/ website/use-cases/` returned 0 matches; `website/compare/nos.md` and `website/use-cases/appliance-lifecycle/index.md` read in full and confirmed accurate | Yes |
| News fragment `website/changes/fragments/no-built-in-servers.md` | Written with `spec: no-built-in-servers`, `topic: Config`, all 14 published updated `pages:`, `compare: none:` with search evidence, `checked: website/use-cases/appliance-lifecycle/index.md`, and all 6 fixed headings | Yes |
