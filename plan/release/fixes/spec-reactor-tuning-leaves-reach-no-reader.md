# Spec: reactor-tuning-leaves-reach-no-reader

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Accepted reactor tuning values must have an effective and truthful configuration contract. |
| Scope | config |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Owner decisions (2026-11-24)

| Leaf / env key | Decision |
|----------------|----------|
| `environment reactor speed` / `ze.bgp.reactor.speed` | Delete the YANG leaf, environment key registration, and `envPlumbingTable` entry. `ze exabgp migrate` accepts and drops it with a warning. |
| `environment reactor cache-ttl` / `ze.bgp.reactor.cache-ttl` | Delete the YANG leaf, environment key registration, and `envPlumbingTable` entry. Keep the encoding cache bounded by `cache-max` alone. |

## Task

**What the operator is promised.** Two leaves of the `environment/reactor`
container tune the BGP engine. `speed` says "Reactor loop cycle time
multiplier, from 0.1 to 10.0", and its help says a value under 1.0 lowers the
latency and raises the CPU cost. `cache-ttl` says "Seconds Ze keeps a built
UPDATE wire message in the encoding cache", and its help says 0 disables the
cache so Ze builds every UPDATE fresh. Both sit in the `augment
"/hub:environment"` block of `internal/component/bgp/yang/ze-bgp-conf.yang`. A
reader takes the first for a latency-against-CPU dial, and the second for an age
bound on the encoding cache. This spec covers those two leaves and no others.

**What Ze does instead.** Each value reaches an environment key and stops.
`ExtractEnvironment` (`internal/component/config/environment_extract.go`) copies
the `reactor` container into the `reactor` section. `ApplyEnvConfig`
(`internal/component/config/apply_env.go`) sets `ze.bgp.reactor.speed` and
`ze.bgp.reactor.cache-ttl` from `envPlumbingTable`, and
`internal/component/config/environment.go` registers both keys. No non-test file
in the tree reads either key, and no file under
`internal/component/bgp/reactor/` holds the identifier `speed`. The engine keeps
no age on the update cache: `New` (`internal/component/bgp/reactor/reactor.go`)
sizes the cache from `RecentUpdateMax` alone, which arrives from the sibling
leaf `cache-max`. The nine other leaves of the same container do reach behavior,
so the container is not dead and the plumbing is not broken. `New` reads
`ze.fwd.chan.size`, `ze.fwd.batch.limit`, `ze.fwd.pool.maxbytes`,
`ze.fwd.pool.headroom` and `ze.fwd.teardown.grace`. Session setup in
`internal/component/bgp/reactor/session_connection.go` reads `ze.buf.read.size`
and `ze.buf.write.size`. `newUpdateGroups`
(`internal/component/bgp/reactor/update_group.go`) reads
`ze.bgp.reactor.update-groups`, and
`internal/component/bgp/config/loader_create.go` reads
`ze.bgp.reactor.cache-max`.

**The fix, decided by the owner on 2026-11-24.** Both leaves are deleted, with
the environment key and the plumbing row of each. Neither describes behavior Ze
implements: the reactor has no loop a multiplier could scale, and the cache
holds no age. A configuration that names either leaf is then refused as an
unknown leaf, which is what Ze does with every word its schema does not
declare. `ze exabgp migrate` meets `speed` in an ExaBGP environment file
(`exabgp.reactor.speed`), so it accepts the key and writes a comment saying it
is no longer supported, the way it already does for every other ExaBGP key Ze
dropped.

## Required Reading

- [ ] `ai/doors/system.md` - the operator's contract is the YANG schema and the error text
  → Constraint: a config change is refused with a message that names the leaf; nothing is ignored in silence.
- [ ] `ai/doors/config-yang.md` - environment keys, the `environment` block, `envPlumbingTable`
  → Constraint: an env key spelled in `envPlumbingTable` and registered nowhere ends the daemon at the first `env.Set` (Traps), so the table row and the registration leave together, in one change.
  → Constraint: edit the YANG source; the compiled declarations are generated in the local cache (`./le yang glue update`), never edited.
  → Constraint: "A leaf rename breaks every saved config and every script that writes it": the deletion is the owner's decision, and every repository user of the two leaves is converted in the same change.
- [ ] `ai/doors/bgp-engine.md` - the engine owns the recent-UPDATE cache
  → Constraint: the cache keeps its count bound (`cache-max`); this spec changes no cache behavior.
- [ ] `ai/doors/system-plugins.md` - `ze exabgp migrate` and what an operator who ran it relies on
  → Constraint: the migration never writes a leaf the schema refuses, and it says what it dropped.
- [ ] `ai/rules/config.md` - an unknown key fails at every level; a tunable is a YANG leaf with a derivable env key
  → Decision: a leaf with no behavior behind it is removed from all three surfaces (YANG, env registry, plumbing), since the three names are one declaration.
- [ ] `docs/architecture/config/environment.md` and `environment-block.md` - the published list of env keys and of the `reactor` leaves
  → Constraint: both pages name `speed` and `cache-ttl` today, hand-written with source anchors to `environment.go` and `apply_env.go`, and are edited in the same change.

**Key insights:**
- The two leaves have three surfaces each (YANG leaf, registered env key, `envPlumbingTable` row) and no reader. Deleting one surface and keeping another leaves a dead name settable.
- `mapEnvKnownKey` (`internal/exabgp/migration/env.go`) answers `reactor.speed` today as "unknown ExaBGP setting". ExaBGP declares that key, so the truthful answer is the dropped-key line.
- An OS environment variable naming an unregistered key is held in the env cache and read by nothing: `ensureCache` (`internal/core/env/env.go`) loads all of `os.Environ()`, `env.Get` aborts on an unregistered key, and no producer scans the environment for unregistered `ze.*` names. After the fix a stale `ze_bgp_reactor_speed` in an operator's environment is ignored, exactly as it is today while registered and unread.

## Current Behavior

**Source files read:** (2026-12-07, at HEAD `cdec009461`)
- [ ] `internal/component/bgp/yang/ze-bgp-conf.yang` - `container reactor` (lines 1542-1580) under `augment "/hub:environment"` declares eleven leaves; `speed` (string, default `1.0`) and `cache-ttl` (uint32, default 60) are the first two
- [ ] `internal/component/config/apply_env.go` - `envPlumbingTable` holds `{sectionReactor, "speed", "ze.bgp.reactor.speed"}` and `{sectionReactor, "cache-ttl", "ze.bgp.reactor.cache-ttl"}` (lines 56-57)
- [ ] `internal/component/config/environment.go` - `env.MustRegister` registers both keys (lines 98-99), with defaults `1.0` and `60`
- [ ] `internal/component/config/rfc7950_schema_defaults_test.go` - two table rows (lines 220-221) assert the YANG defaults of `environment/reactor/speed` and `environment/reactor/cache-ttl`
- [ ] `internal/exabgp/migration/env.go` - `mapEnvKnownKey` (lines 180-237) has no arm for `reactor.speed` and its `dropped` set does not hold it, so `MapEnvToZe` writes `# reactor.speed = <value> -- unknown ExaBGP setting`
- [ ] `internal/core/env/env.go` - `ensureCache` loads every OS variable; `env.Get` aborts on an unregistered key; `internal/core/env/registry.go` `IsRegistered` has no daemon caller that scans the environment
- [ ] `internal/component/bgp/config/removed_peer_leaves_test.go` - the precedent: a removed leaf is proven by `config.LoadConfig` refusing the config with a message that names the leaf, beside a control word no module ever declared
- [ ] `test/ui/cli-completion-env-reactor.ci` - asserts the completion under `environment/reactor` contains `speed`, `cache-ttl` and `cache-max`
- [ ] `internal/le/site/testdata/published-yang-config-tree.json`, `published-configuration.md` - the published-site fixtures carry both reactor leaves (`speed` at json line 10240 and md line 2490, `cache-ttl` at json line 10184 and md line 2476); `config_test.go` renders the md from the json fixture and compares, and no test compares either fixture with the live schema
- [ ] `docs/architecture/config/environment.md` (lines 82-83), `docs/architecture/config/environment-block.md` (lines 45 and 96), `docs/guide/environment-variables.md` (line 65), `ai/patterns/config-option.md` (line 338) - each names one or both leaves or keys as live
- [ ] ExaBGP source, read as behavior only: `5.0/src/exabgp/environment/setup.py` (the `reactor` section declares `speed` alone, read as a real, default `1.0`) and `main/src/exabgp/environment/config.py` (`ReactorSection` declares `speed` alone) in the ExaBGP checkout beside this repository (`exa-networks/exabgp`, `main` at `2d6190a2f`)

**Behavior to preserve:**
- The nine other `reactor` leaves (`cache-max`, `update-groups`, `forward-queue-size`, `forward-batch-limit`, `forward-pool-max-bytes`, `forward-pool-headroom`, `forward-teardown-grace`, `read-buffer-size`, `write-buffer-size`) keep their leaf, their env key and their reader. Each reader was found at HEAD: `loader_create.go` (`cache-max`), `update_group.go` (`update-groups`), `reactor.go` `New` (the five `ze.fwd.*` keys), `session_connection.go` (the two `ze.buf.*` keys).
- The recent-UPDATE cache stays bounded by `cache-max` alone.
- `ze exabgp migrate` keeps converting every ExaBGP environment key it converts today.

**Behavior to change:**
- A configuration naming `environment reactor speed` or `environment reactor cache-ttl` is refused as an unknown leaf, where it is accepted and ignored today.
- `ze.bgp.reactor.speed` and `ze.bgp.reactor.cache-ttl` leave the environment-key registry.
- `ze exabgp migrate` reports `reactor.speed` as no longer supported, where it reports it as unknown today.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Unknown-leaf refusal of the config loader | `internal/component/config/loader.go` `LoadConfig`, proven by `TestRemovedPeerLeavesAreRefusedRatherThanAccepted` | Refuses a config naming a leaf no module declares, with a message that names the word | Extends by use: deleting the two leaves hands them to this refusal. No new validator is written |
| Commit-time refusal of an unimplemented leaf | `internal/component/config/validators.go` `unimplementedVRFValidator` | Keeps a leaf in the schema and refuses any value for it | Does not apply: the owner chose deletion, and a leaf kept only to be refused is a schema entry, a doc line and a validator with no future behavior behind it |
| Environment plumbing table | `internal/component/config/apply_env.go` `envPlumbingTable`, `ApplyEnvConfig` | Copies each `environment` leaf to its registered `ze.*` key | Extends by removal: the two rows leave with the two registrations |
| Environment-key registry | `internal/core/env/registry.go` `MustRegister`, `Entries`; listed by `ze env` (`internal/plugins/env`), `internal/core/envcatalog`, `internal/component/aihelp` and the support bundle | Holds each key's name, type, default and description for every listing | Extends by removal: the two `MustRegister` calls leave, so every listing loses both keys with no edit of its own |
| ExaBGP dropped-key report | `internal/exabgp/migration/env.go` `mapEnvKnownKey`, the `dropped` set | Writes `# <key> = <value> -- no longer supported` for an ExaBGP key Ze does not carry | Extends: `reactor.speed` joins the set |
| Count bound of the recent-UPDATE cache | `internal/component/bgp/reactor/reactor.go` `New`, `RecentUpdateMax` from `cache-max` | Bounds the cache by entry count | Does not apply: unchanged, named here because it is the bound that remains |
| Config-leaf consumption report | `./le config claims` (`ai/doors/config-yang.md`, Gates) | Reports writable config subtrees that reach no consumer | Does not apply: the gate is owned by `plan/release/validation/spec-config-leaf-consumption-gate.md`; this spec removes two leaves that gate would name, and adds no gate |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/config-yang.md` | Traps | door covering `internal/component/config` | "An env key spelled as a literal in `envPlumbingTable` registers nothing," | agrees | The table row and the `env.MustRegister` call of each key are removed in the same change, so no row is left naming an unregistered key |
| `ai/doors/config-yang.md` | Boundaries | door covering `internal/component/config` | "Edit the YANG source." | agrees | The two leaves leave the `.yang` source; the generated declarations are regenerated with `./le yang glue update`, never edited |
| `docs/architecture/api/commands.md` | Design decisions | decision on `docs/architecture/api/commands.md` | "The pipe wins: a command path names the subject and stops" | agrees | Touches no command path or pipe: the spec deletes two config leaves and two env keys |
| `docs/architecture/api/commands.md` | Design decisions | decision on `docs/architecture/api/commands.md` | "A pipe operation works on the answer of the command before it" | agrees | Touches no pipe operation; no command answer changes shape |
| `docs/architecture/api/commands.md` | Design decisions | decision on `docs/architecture/api/commands.md` | "reserve storage for its restart marker before it is needed" | agrees | Touches no graceful-restart marker, restore or reboot path |
| `docs/architecture/api/commands.md` | Design decisions | decision on `docs/architecture/api/commands.md` | "renders its scalar key-value block above and each nested list full-width below" | agrees | Touches no output renderer; the env listings lose two entries and keep their layout |
| `docs/architecture/api/commands.md` | Design decisions | decision on `docs/architecture/api/commands.md` | "BGP peer `capabilities` and `statistics` views are declared command-owned pipe operations" | agrees | Touches no BGP show command |
| `docs/architecture/api/commands.md` | Design decisions | decision on `docs/architecture/api/commands.md` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative" | agrees | Adds no command of any kind; the change is a schema deletion |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision on `docs/architecture/config/yang-config-design.md` | "we should use/store the hash of the yang we pre-compiled" | agrees | The YANG edit is followed by `./le yang glue update`, so the compiled cache is regenerated against the changed source and its hash, never used stale |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision on `docs/architecture/config/yang-config-design.md` | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated YANG Go file or cache manifest is checked in; only the `.yang` source changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision on `docs/architecture/config/yang-config-design.md` | "The interactive CLI and config editor follow shell key conventions" | agrees | Touches no key handling; completion only loses two candidates because it follows the schema |
| `docs/architecture/config/syntax.md` | Design decisions | decision on `docs/architecture/config/syntax.md` | "The short form at the edge of the tree is a screen display only." | agrees | Touches no printer; the `environment reactor` block prints as before, without the two leaves |
| `docs/architecture/config/syntax.md` | Design decisions | decision on `docs/architecture/config/syntax.md` | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | Touches no list grouping; `reactor` is a container of leaves |
| `docs/architecture/config/syntax.md` | Design decisions | decision on `docs/architecture/config/syntax.md` | "A validation hint whose line is the line that opens a context" | agrees | Touches no validation hint placement; the refusal of a deleted leaf is the loader's existing unknown-leaf refusal |
| `docs/architecture/config/syntax.md` | Design decisions | decision on `docs/architecture/config/syntax.md` | "A deactivated list entry never shares its key with another entry of the same list." | agrees | Touches no list key or deactivation rule |
| `docs/architecture/core-design.md` | Design decisions | decision on `docs/architecture/core-design.md` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Touches no data-plane feature or VPP mismatch check |
| `docs/architecture/core-design.md` | Design decisions | decision on `docs/architecture/core-design.md` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | Adds no mismatch verdict; the unknown-leaf refusal this spec relies on is one parse, the same at start, commit, reload and `ze config validate` |
| `docs/architecture/core-design.md` | Design decisions | decision on `docs/architecture/core-design.md` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | Touches no firewall YANG annotation or VPP verifier |
| `docs/architecture/core-design.md` | Design decisions | decision on `docs/architecture/core-design.md` | "Every data-plane selector names the plane it programs" | agrees | Touches no backend selector |
| `docs/architecture/core-design.md` | Design decisions | decision on `docs/architecture/core-design.md` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Touches no next-hop rewriting; the reactor's forward path is unchanged |
| `docs/architecture/core-design.md` | Design decisions | decision on `docs/architecture/core-design.md` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | Touches no policy statement or chain reference |
| `docs/architecture/core-design.md` | Design decisions | decision on `docs/architecture/core-design.md` | "are BGP engine steps compiled into `policychain.Chain`" | agrees | Touches no built-in chain step |
| `docs/architecture/core-design.md` | Design decisions | decision on `docs/architecture/core-design.md` | "Within an export chain, explicit next-hop sets" | agrees | Touches no next-hop folding |
| `docs/architecture/core-design.md` | Design decisions | decision on `docs/architecture/core-design.md` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Touches no next-hop address handling |
| `docs/architecture/core-design.md` | Design decisions | decision on `docs/architecture/core-design.md` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Touches no route origination or forwarding rule |
| `docs/architecture/core-design.md` | Design decisions | decision on `docs/architecture/core-design.md` | "Every automatic filter-chain member Ze inserts" | agrees | Inserts no filter-chain member and touches no implied-filter seam |
| `docs/architecture/core-design.md` | Design decisions | decision on `docs/architecture/core-design.md` | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | No service's configuration is judged here. A saved config naming a deleted leaf meets the loader's existing unknown-leaf refusal, the treatment of every word the schema does not declare; this spec neither adds nor changes how start answers that refusal (R-4) |
| `docs/architecture/core-design.md` | Design decisions | decision on `docs/architecture/core-design.md` | "is superseded for the start: ze starts, that feature stays off" | agrees | Touches no data-plane mismatch at start |
| `docs/architecture/core-design.md` | Design decisions | decision on `docs/architecture/core-design.md` | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | Changes no essential service's boot behavior; the BGP reactor keeps every leaf that reaches it |
| `docs/architecture/core-design.md` | Design decisions | decision on `docs/architecture/core-design.md` | "ze keeps only the management plane running" | agrees | Touches no plugin's `mandatory` value or boot failure handling |
| `docs/architecture/core-design.md` | Design decisions | decision on `docs/architecture/core-design.md` | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | Touches no reactor lock or peer list |
| `docs/architecture/core-design.md` | Design decisions | decision on `docs/architecture/core-design.md` | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Touches no peer definition or its doctor report |
| `docs/architecture/core-design.md` | Design decisions | decision on `docs/architecture/core-design.md` | "An accepted configuration commit retries every BGP neighbour" | agrees | No peer definition changes, so no neighbour retry is triggered or suppressed |
| `docs/architecture/core-design.md` | Design decisions | decision on `docs/architecture/core-design.md` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Touches no firewall leaf |
| `docs/architecture/core-design.md` | Design decisions | decision on `docs/architecture/core-design.md` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | Touches no MPLS or RIB path |
| `docs/architecture/web-interface.md` | Design decisions | decision on `docs/architecture/web-interface.md` | "No default: refuse to start Looking Glass unless auth-mode" | agrees | Touches no looking-glass leaf |
| `docs/architecture/web-interface.md` | Design decisions | decision on `docs/architecture/web-interface.md` | "Login form + session cookie (matching the web UI)" | agrees | Touches no web authentication |
| `docs/architecture/web-interface.md` | Design decisions | decision on `docs/architecture/web-interface.md` | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | Touches no looking-glass API route |
| `docs/architecture/web-interface.md` | Design decisions | decision on `docs/architecture/web-interface.md` | "Enforce each authenticated user's RBAC profile" | agrees | Touches no RBAC dispatch |
| `docs/architecture/web-interface.md` | Design decisions | decision on `docs/architecture/web-interface.md` | "A browser that presents no credential to the web UI" | agrees | Touches no login redirect |
| `docs/architecture/web-interface.md` | Design decisions | decision on `docs/architecture/web-interface.md` | "are both named `secret` on every surface with an `auth-mode` leaf" | agrees | Touches no `auth-mode` leaf |
| `docs/architecture/web-interface.md` | Design decisions | decision on `docs/architecture/web-interface.md` | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | Touches no looking-glass transport |
| `docs/architecture/web-interface.md` | Design decisions | decision on `docs/architecture/web-interface.md` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Touches no RFC 8522 API transport |
| `docs/architecture/storage-backends.md` | Design decisions | decision on `docs/architecture/storage-backends.md` | "Configuration restore uses the active saved filter records in an existing backup." | agrees | Touches no restore path; a restored config naming a deleted leaf meets the same unknown-leaf refusal as any other load |
| `docs/architecture/storage-backends.md` | Design decisions | decision on `docs/architecture/storage-backends.md` | "During a live configuration restore, stage the selected configuration with its filter inputs." | agrees | Touches no restore staging or filter input |
| `docs/architecture/storage-backends.md` | Design decisions | decision on `docs/architecture/storage-backends.md` | "Keep the BGP graceful-restart marker beside the database" | agrees | Touches no graceful-restart marker |
| `docs/architecture/api/architecture.md` | Design decisions | decision on `docs/architecture/api/architecture.md` | "keeps the line intact and places an inline `# implied: ...` comment on the same line" | agrees | Touches no implied display |
| `docs/architecture/api/architecture.md` | Design decisions | decision on `docs/architecture/api/architecture.md` | "Everything on the bus is a participant named by its configuration path." | agrees | Touches no bus participant |
| `docs/architecture/api/architecture.md` | Design decisions | decision on `docs/architecture/api/architecture.md` | "A `send > to` list written on a participant replaces the destinations" | agrees | Touches no bus destination list |
| `docs/architecture/api/architecture.md` | Design decisions | decision on `docs/architecture/api/architecture.md` | "A `receive > from` list limits who may address a participant." | agrees | Touches no bus receive list |
| `docs/architecture/api/architecture.md` | Design decisions | decision on `docs/architecture/api/architecture.md` | "A send and a receive allow-list of message names" | agrees | Touches no bus allow-list |
| `docs/architecture/api/architecture.md` | Design decisions | decision on `docs/architecture/api/architecture.md` | "compile into one filter per participant" | agrees | Touches no bus filter compilation |
| `docs/architecture/api/architecture.md` | Design decisions | decision on `docs/architecture/api/architecture.md` | "The bus does not arbitrate between participants" | agrees | Adds no arbitration of any kind |
| `docs/architecture/api/architecture.md` | Design decisions | decision on `docs/architecture/api/architecture.md` | "One display shows every registered default beside what the operator wrote" | agrees | Touches no implied-relationship display; the two deleted leaves had defaults that no display relied on |
| `docs/architecture/api/architecture.md` | Design decisions | decision on `docs/architecture/api/architecture.md` | "Keep allowing plaintext gNMI on loopback" | agrees | Touches no gNMI listener |
| `docs/architecture/api/architecture.md` | Design decisions | decision on `docs/architecture/api/architecture.md` | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | Touches no RIB distribution setting; the ExaBGP migration change is one dropped environment key |
| `docs/architecture/fleet-config.md` | Design decisions | decision on `docs/architecture/fleet-config.md` | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | Touches no managed listener |
| `docs/architecture/fleet-config.md` | Design decisions | decision on `docs/architecture/fleet-config.md` | "An authorized operator can commit the first or a later version of a declared device" | agrees | Touches no fleet device editing |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision on `docs/architecture/plugin/plugin-system.md` | "starts each declared external program in query mode, never its run loop" | agrees | Touches no declared-schema publish; `ze config validate` refuses a deleted leaf through the same parse it runs today |
| `docs/architecture/testing/interop.md` | Design decisions | decision on `docs/architecture/testing/interop.md` | "checks only the kernel capabilities it actually requires" | agrees | Touches no interop suite; Scope is config and no wire behavior changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision on `docs/architecture/testing/interop.md` | "End the historical 4.2 api-flow comparison" | agrees | Touches no historical api-flow comparison |
| `docs/architecture/testing/interop.md` | Design decisions | decision on `docs/architecture/testing/interop.md` | "Repair the scoped VPN helper startup race in spec #4." | agrees | Touches no VPN helper |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision on `docs/architecture/api/process-protocol.md` | "Every engine operation names the message it carries" | agrees | Adds no engine operation |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision on `docs/architecture/api/process-protocol.md` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Touches no event delivery; `forward-queue-size` and its siblings keep their leaf and reader |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision on `docs/architecture/api/process-protocol.md` | "a plugin that only an optional dependency edge loads" | agrees | Touches no plugin boot policy |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision on `docs/architecture/api/process-protocol.md` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Touches no AS_SET grant; the migration change is limited to its environment-file mapping |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision on `docs/architecture/pki/tls-listeners.md` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | Touches no looking-glass listener; no env key of the looking glass changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision on `docs/architecture/pki/tls-listeners.md` | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | Touches no certificate selection |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision on `docs/architecture/pki/tls-listeners.md` | "A certificate that cannot be presented never stops ze from starting." | agrees | Touches no certificate handling |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision on `docs/architecture/pki/tls-listeners.md` | "answers on every listener the operator configures, HTTP or HTTPS, and the people calling it choose" | agrees | Touches no RFC 8522 API listener |
| `docs/architecture/route-selection.md` | Design decisions | decision on `docs/architecture/route-selection.md` | "The BGP RIB resolves next hops against directly connected networks" | agrees | Touches no RIB next-hop resolution |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision on `docs/architecture/fleet-alarms.md` | "For a declared device that has never connected" | agrees | Touches no fleet alarm timer |
| `docs/architecture/config/system-update.md` | Design decisions | decision on `docs/architecture/config/system-update.md` | "A Ze release is named by calendar version with a two-digit year" | agrees | Touches no release naming |
| `docs/architecture/appliance/self-update.md` | Design decisions | decision on `docs/architecture/appliance/self-update.md` | "The automatic update is for Linux only." | agrees | Touches no update backend |
| `docs/architecture/update-building.md` | Design decisions | decision on `docs/architecture/update-building.md` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | Touches no FlowSpec next-hop emission; `ze exabgp migrate` keeps writing `flowspec-redirect-next-hop` as it does |
| `docs/architecture/update-building.md` | Design decisions | decision on `docs/architecture/update-building.md` | "A condition-flip rebuild of a direct row (`refeed-local`)" | agrees | Touches no UPDATE rebuild; the recent-UPDATE cache keeps its count bound and gains no age bound |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision on `docs/architecture/plugin/rib-storage-design.md` | "The RIB owes no order between different prefixes it sends together" | agrees | Touches no RIB output order and no test asserting one |
| `docs/guide/graceful-restart.md` | Design decisions | decision on `docs/guide/graceful-restart.md` | "use symmetric `short-lived` and `long-lived` containers inside `graceful-restart`" | agrees | Touches no graceful-restart leaf |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision on `docs/architecture/exabgp-bridge.md` | "A peer with `rib from disable` answers a route refresh the way ExaBGP does" | agrees | Touches no route refresh |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision on `docs/architecture/exabgp-bridge.md` | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Touches no neighbor inspection format |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision on `docs/architecture/exabgp-bridge.md` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | The migration still writes scripts as bus endpoints; only its answer to the `reactor.speed` environment key changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision on `docs/architecture/exabgp-bridge.md` | "The routes of a migrated ExaBGP script skip the RIB" | agrees | The migration's `rib { to disable; from enable; }` lines are untouched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision on `docs/architecture/exabgp-bridge.md` | "ExaBGP wrapper endpoints request `base64`" | agrees | Touches no wrapper event transport |
| `docs/architecture/third-party-credits.md` | Design decisions | decision on `docs/architecture/third-party-credits.md` | "Credit what ships" | agrees | Adds and removes no shipped third-party work; ExaBGP's source was read for behavior only, and no code is copied |
| `docs/architecture/third-party-credits.md` | Design decisions | decision on `docs/architecture/third-party-credits.md` | "Each credit carries name, version, licence, copyright holder" | agrees | Touches no credit |
| `docs/architecture/third-party-credits.md` | Design decisions | decision on `docs/architecture/third-party-credits.md` | "The curated list stays `website/data/dependencies.json`" | agrees | Touches no dependency list |
| `docs/architecture/third-party-credits.md` | Design decisions | decision on `docs/architecture/third-party-credits.md` | "The appliance image's own contents are a spec of their own" | agrees | Touches no appliance image |
| `docs/architecture/third-party-credits.md` | Design decisions | decision on `docs/architecture/third-party-credits.md` | "The router's web interface gets no dedicated page" | agrees | Adds no web page |
| `docs/architecture/third-party-credits.md` | Design decisions | decision on `docs/architecture/third-party-credits.md` | "The commands are spelled `ze thanks` and `ze thanks licence`" | agrees | Touches no command spelling |
| `docs/architecture/third-party-credits.md` | Design decisions | decision on `docs/architecture/third-party-credits.md` | "The traffic-usage plugin is Ze's own code" | agrees | Touches no traffic-usage plugin |
| `docs/architecture/third-party-credits.md` | Design decisions | decision on `docs/architecture/third-party-credits.md` | "The root certificate data inside `golang.org/x/crypto/x509roots/fallback`" | agrees | Touches no certificate data credit |
| `docs/architecture/third-party-credits.md` | Design decisions | decision on `docs/architecture/third-party-credits.md` | "Where upstream does not state all of a licence" | agrees | Touches no licence statement |
| `docs/architecture/third-party-credits.md` | Design decisions | decision on `docs/architecture/third-party-credits.md` | "What the licence is matters more than who holds the copyright" | agrees | Touches no licence display |
| `docs/architecture/third-party-credits.md` | Design decisions | decision on `docs/architecture/third-party-credits.md` | "carries no per-work attribution" | agrees | Touches no `NOTICE` |
| `docs/architecture/fleet-interface.md` | Design decisions | decision on `docs/architecture/fleet-interface.md` | "The proposed alarm defaults apply together." | agrees | Touches no fleet alarm |
| `docs/architecture/fleet-interface.md` | Design decisions | decision on `docs/architecture/fleet-interface.md` | "End the old occurrence. Show a new alarm only if fresh samples qualify." | agrees | Touches no resource alarm |
| `docs/architecture/fleet-interface.md` | Design decisions | decision on `docs/architecture/fleet-interface.md` | "When a critical alarm becomes visible again after its cause clears" | agrees | Touches no alarm toast |
| `docs/architecture/fleet-interface.md` | Design decisions | decision on `docs/architecture/fleet-interface.md` | "For Force complete on a staged rollout" | agrees | Touches no rollout |
| `docs/architecture/fleet-interface.md` | Design decisions | decision on `docs/architecture/fleet-interface.md` | "The post-release device page offers the same authorized alarm rows" | agrees | Touches no fleet page |
| `docs/architecture/fleet-interface.md` | Design decisions | decision on `docs/architecture/fleet-interface.md` | "Do not build the fleet interface in ze by default" | agrees | Touches no build tag; the site fixtures this spec edits are test data of `internal/le/site`, which no shipped `ze` links |

## Data Flow

### Entry Point
- A config file or a commit naming `environment { reactor { speed ...; cache-ttl ...; } }`, parsed against the YANG schema.
- An ExaBGP environment file given to `ze exabgp migrate`, holding `[exabgp.reactor]` `speed`.

### Transformation Path
1. The loader parses the config against the schema. With the leaves deleted, the parse stops at the undeclared word and returns the unknown-leaf refusal. Today the parse accepts both.
2. Today only: `ExtractEnvironment` copies the `reactor` section, `ApplyEnvConfig` sets the two keys from `envPlumbingTable`, and nothing reads them. After the fix neither row exists, so this stage carries the nine remaining leaves alone.
3. `MapEnvToZe` walks the ExaBGP entries and `mapEnvKnownKey` answers `reactor.speed` from the dropped set with a comment line in the migrated output.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Operator config ↔ YANG schema | the loader's unknown-leaf refusal | No |
| `environment` block ↔ env registry | `envPlumbingTable` rows and `env.MustRegister` | No |
| ExaBGP environment file ↔ migrated Ze config | `mapEnvKnownKey` | No |

### Changed-Wire Census

**Search evidence:** on 2026-12-07 at `cdec009461`, searched the checkout outside `plan/`, `tmp/`, `third_party/` and `.claude/worktrees/` for `reactor.speed`, `reactor.cache-ttl`, `reactor/speed`, `reactor/cache-ttl`, `cache-ttl 60`, `speed 1.0`, and every `.ci` or `.conf` under `test/` naming `reactor` together with `speed` or `cache-ttl`, in Go, YANG, `.ci`, `.conf`, Markdown, JSON, shell and YAML. Positive controls: the `envPlumbingTable` rows in `internal/component/config/apply_env.go` and the two `env.MustRegister` lines in `internal/component/config/environment.go` were found. The `cache-ttl` hits under `internal/component/config/system/`, `internal/component/web/page_ip_dns.go`, `docs/features/dns-resolver.md`, `test/parse/system-dns-tuning.ci` and the second `cache-ttl` of the site fixtures are the DNS resolver's own `system dns cache-ttl` leaf, and the second `speed` of the site fixtures is the serial console's baud rate: different leaves this spec does not touch. No shell, Python or embedded script names either leaf or key.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Config leaves `environment reactor speed` and `cache-ttl` | writer | An operator's config file (outside the repository) | The schema accepts both today | Refused with the leaf named. Ze is pre-release, and its own format owes no conversion code (`ai/META-DECISIONS.md`, "Ze is pre-release") |
| Config leaves `environment reactor speed` and `cache-ttl` | writer | Repository doc examples: `docs/architecture/config/environment-block.md`, `docs/guide/environment-variables.md` | Both show `cache-ttl 60` in an example block | Converted in this change: the example lines are removed |
| Config leaves `environment reactor speed` and `cache-ttl` | reader | `ExtractEnvironment` and `ApplyEnvConfig` (`internal/component/config`) | The two `envPlumbingTable` rows | Rows removed |
| Config leaves `environment reactor speed` and `cache-ttl` | reader | The CLI completer, proven by `test/ui/cli-completion-env-reactor.ci` | The test expects `speed` and `cache-ttl` among the candidates | Converted: the test asserts surviving leaves instead and that neither deleted leaf is offered (AC-6) |
| Config leaves `environment reactor speed` and `cache-ttl` | reader | The published-site fixtures under `internal/le/site/testdata/` | Both fixtures carry both leaves with their help text | Converted: the two leaf nodes leave the json fixture and the md fixture is re-rendered from it |
| Env keys `ze.bgp.reactor.speed` and `ze.bgp.reactor.cache-ttl` | writer | `ApplyEnvConfig`; the OS environment | `envPlumbingTable`, `env.MustRegister` | Registration and rows removed; an OS variable spelling either name is then held by the env cache and read by nothing, as it is today |
| Env keys `ze.bgp.reactor.speed` and `ze.bgp.reactor.cache-ttl` | reader | The registry listings: `ze env` (`internal/plugins/env`), `internal/core/envcatalog`, `internal/component/aihelp`, the support bundle (`internal/component/support`) | No non-test `env.Get` of either key under `internal/`, `pkg/`, `cmd/`; these listings read `env.Entries` | The listings lose both keys with their registration, with no edit of their own |
| ExaBGP environment key `reactor.speed` | writer | An operator's ExaBGP environment file (outside the repository) | ExaBGP 5.0 `setup.py` and main `config.py` declare `reactor.speed` | Preserved: still accepted |
| ExaBGP environment key `reactor.speed` | reader | `mapEnvKnownKey` (`internal/exabgp/migration/env.go`) | Falls through to the unknown-setting line today | Joins the dropped set |

### Integration Points
- `config.LoadConfig` - the refusal an operator meets.
- The env registry - every listing reads it, so the two keys leave each listing with their registration.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | No reader of either env key exists outside tests | Search recorded in the census | The scoped tests of `internal/component/config` and `internal/component/bgp/reactor` compile and pass with the registrations gone | unvalidated |
| A-2 | An OS environment variable that spells a removed key is ignored, as any unregistered `ze.*` name is | `ensureCache` and `env.Get` in `internal/core/env/env.go`, and no daemon caller of `IsRegistered`, read 2026-12-07 | Read at the producer; the environment page states it when its two rows are removed | validated |
| A-3 | ExaBGP declares `reactor.speed` and no other reactor key Ze should map | `5.0/src/exabgp/environment/setup.py` `reactor` section and `main/src/exabgp/environment/config.py` `ReactorSection`, read 2026-12-07: each declares `speed` alone. The 4.2 line was not in the checkout | 5.0 and main read; 4.2 has no other reactor key the migration names today, and a key ExaBGP 4.2 alone declared would fall to the unknown-setting line, which names it | validated for 5.0 and main |
| R-1 | A repository config, `.ci` body or doc example still names a deleted leaf and starts failing | A parse or doc-check failure naming `speed` or `cache-ttl` | The census search is re-run at implementation and every hit converted in the same change | open |
| R-2 | The published-site fixtures keep describing the deleted leaves | No test compares them with the live schema, so nothing goes red | Remove the two leaf nodes from `published-yang-config-tree.json` and re-render `published-configuration.md` through the site test's `-update` flag, in the same change, as earlier YANG text changes did | open |
| R-4 | An operator's saved config that names a deleted leaf no longer loads, at `ze start` as at commit | The loader's unknown-leaf refusal names `speed` or `cache-ttl` | The refusal names the leaf; deleting the line restores the config. Ze is pre-release, so no conversion code is written for its own format (`ai/META-DECISIONS.md`, "Ze is pre-release"), and the repository's own configs are converted (R-1) | open |
| R-3 | `rfc7950_schema_defaults_test.go` loses two rows and `cli-completion-env-reactor.ci` loses two expectations, which lowers what those tests list | The weakening gate flags the edits | Each removed expectation names a leaf that no longer exists; the edits go through `ze-test-judge` with this spec as their source, and the completion test gains a `reject` of each deleted leaf | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze config validate` on a file naming `environment reactor speed` | → | schema without the leaf, loader refusal | `test/parse/env-reactor-removed-leaves.ci` |
| `ze config completion --context environment/reactor` | → | completer over the schema without the two leaves | `test/ui/cli-completion-env-reactor.ci` |
| `ze exabgp migrate` on an environment file holding `[exabgp.reactor] speed` | → | `mapEnvKnownKey` dropped set | `TestMigrateEnvReportsReactorSpeedAsDropped` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A config holding `environment { reactor { speed 2.0; } }` is loaded, validated or committed | It is refused, and the message names `speed` | The same file without that line loads: the test's baseline proves it first, so the refusal is the leaf's |
| AC-2 | A config holding `environment { reactor { cache-ttl 30; } }` is loaded, validated or committed | It is refused, and the message names `cache-ttl` | `system { dns { cache-ttl ... } }` still loads: it is the DNS resolver's leaf, which has a reader |
| AC-3 | A config holding each of the nine other `reactor` leaves | It loads, and each value is readable from the env key it reached before | All nine survive, because each has a reader |
| AC-4 | The environment-key registry is listed | It holds `ze.bgp.reactor.cache-max` and `ze.bgp.reactor.update-groups`, and holds neither `ze.bgp.reactor.speed` nor `ze.bgp.reactor.cache-ttl` | Every other registered key survives: only the two with no reader leave |
| AC-5 | `ze exabgp migrate` reads an ExaBGP environment file holding `[exabgp.reactor]` with `speed = 2.0` | The output holds the line `# reactor.speed = 2.0 -- no longer supported`, holds no `speed` leaf, and loads as a Ze config | Every other key of the file converts as it did, because only this key's answer changes |
| AC-6 | The CLI completes under `environment reactor` | The candidates include `cache-max` and `update-groups`, and include neither `speed` nor `cache-ttl` | The nine remaining leaves are offered; nothing else changes because completion follows the schema |
| AC-7 | The docs and the published-site fixtures are read after the change | `docs/architecture/config/environment.md`, `docs/architecture/config/environment-block.md`, `docs/guide/environment-variables.md`, `ai/patterns/config-option.md` and the two site fixtures list the nine remaining leaves and their keys | No page or fixture lists either deleted reactor leaf or key; the DNS `cache-ttl` and the console `speed` stay; `ai/patterns/config-option.md` keeps its naming example by using a reactor leaf that exists |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRemovedReactorLeavesAreRefusedRatherThanAccepted` (BGP config package, beside `removed_peer_leaves_test.go`) | AC-1, AC-2: baseline loads, a never-declared word is refused (control), `speed` and `cache-ttl` are each refused by name. Red before the fix: both load | to write |
| `TestReactorLeavesStillReachTheirEnvKeys` (config package) | AC-3 | to write |
| `TestRemovedReactorEnvKeysAreNotRegistered` (config package) | AC-4. Red before the fix: both keys are registered | to write |
| `TestMigrateEnvReportsReactorSpeedAsDropped` (ExaBGP migration package) | AC-5. Red before the fix: the line reads "unknown ExaBGP setting" | to write |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `env-reactor-removed-leaves` | `test/parse/` | An operator validates a config naming `speed`, then one naming `cache-ttl`; each fails with the leaf named, and the same config with `cache-max` passes | to write, through `/ze-test` |
| `cli-completion-env-reactor` | `test/ui/` | Completion under `environment reactor` offers `cache-max` and `update-groups` and rejects `speed` and `cache-ttl` (AC-6). Red before the fix on the two `reject` lines | to convert, through `/ze-test` and `ze-test-judge` |

### Interop Tests (Scope: protocol)
N-A: Scope is config. No wire behavior changes.

## Subsystems changed
- `internal/component/bgp/yang` - the two leaves leave `container reactor`, and a revision statement records the removal
- `internal/component/config` - the two env registrations and the two `envPlumbingTable` rows leave; the schema-defaults test table loses the two rows
- `internal/component/bgp/config` - the refusal test for the removed leaves
- `internal/exabgp/migration` - `reactor.speed` joins the dropped keys
- `internal/le/site` - the two published-site fixtures in its test data lose the two leaves

### Integration Checklist
- [ ] YANG: two leaves removed, revision added, no new leaf. CLI grammar, doctor check, metrics: N-A, nothing is added. Env var registration: two keys removed. Editor completion: follows the schema (AC-6).

### Documentation Update Checklist
- [ ] `docs/architecture/config/environment.md`, `docs/architecture/config/environment-block.md`, `docs/guide/environment-variables.md`, `ai/patterns/config-option.md` edited in the same change; `./le spec citation anchors spec plan/release/fixes/spec-reactor-tuning-leaves-reach-no-reader.md` run and each listed page answered.

## Overlaps

| Spec | What it says | How this spec stands |
|------|--------------|----------------------|
| `plan/release/validation/spec-config-leaf-consumption-gate.md` (around line 70) | Names `speed` and `cache-ttl` as the two reactor leaves with no non-test reader, and names this spec as their owner | This spec removes them. That spec's sentence cites this spec, so commit A of this spec's closure repoints it (`ai/rules/planning.md`, Spec Lifecycle); its gate design is not changed here |

## Design presentation

### What changes
- Ze stops accepting two reactor tuning settings that never did anything, `speed` and `cache-ttl`, in the config and as environment keys, and the ExaBGP migration says `speed` is no longer supported.

### Before and after
- **Before:** `set environment reactor speed 0.5` commits. Nothing changes in the daemon. `set environment reactor cache-ttl 0` commits, and the cache the help text says is now disabled keeps working as before.
- **After:** the same two lines are refused, each with a message naming the leaf as unknown. `set environment reactor cache-max 500000` works as before. Migrating an ExaBGP environment file with `speed = 2.0` under `[exabgp.reactor]` gives a Ze config holding the comment `# reactor.speed = 2.0 -- no longer supported`.

### Alternatives set aside
- Build an age bound for the cache behind `cache-ttl`. Set aside by the owner's decision of 2026-11-24: the cache is bounded by count, and nobody asked for a second bound.
- Keep each leaf and refuse any value at commit, as `unimplementedVRFValidator` does for `vrf`. Set aside: that shape fits a leaf whose behavior is planned. These two have none planned, so the leaf, its doc line and its validator would exist only to say no.
- Delete the YANG leaves and keep the env keys. Set aside: the key would stay settable from the OS environment and equally dead.

### Documents departed from
none

### Choices for Thomas
none

## Implementation Steps

1. **Phase: Wiring and proof first** -- write the four unit tests, the parse functional test and the converted completion test; the refusal tests, the registry test, the completion `reject` lines and the migration test fail against HEAD.
2. **Phase: Remove the three surfaces** -- delete the two leaves and add the revision statement, delete the two registrations and the two plumbing rows in one change, add `reactor.speed` to the dropped set, and regenerate the compiled YANG declarations with `./le yang glue update`.
3. **Phase: Convert every user** -- re-run the census search, convert each repository config, `.ci` body and doc example that names either leaf or key, edit the four pages, and update the two site fixtures (json by removal, md re-rendered). The schema-defaults rows and the completion expectations go through `ze-test-judge`.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path ./internal/component/config/`, `./le test unit pkg path ./internal/component/bgp/config/`, `./le test unit pkg path ./internal/exabgp/migration/`, `./le test unit pkg path ./internal/le/site/`, the two functional tests, `./le yang glue check`, and `./le go lint run scope` for each changed package
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
