# Spec: fixit-ca-root-location

| Field | Value |
|-------|-------|
| Status | in-progress |
| Priority | P0 |
| Subsystem | mgmt-security |
| Release reason | A source change or recovery must preserve the trust anchor already distributed to plugins and managed clients. |
| Scope | config |
| Depends | - |
| Phase | 4/4, scenarios promoted and independent review passed. |
| Handoff | - |
| Updated | 2026-12-03 |

## Task

Let the operator choose the daemon's local certificate authority (CA) in
`pki local-ca`, using either a private absolute directory or an inline PEM
bundle. With the block absent, use the authority in the already opened ZeFS
live tree. A genuinely storeless stdin start with the block absent retains
its process-lifetime CA.

Select one authority for the process. External plugins must receive its public
certificate before their Stage 1 discovery runs. The managed listener that
needs a locally issued certificate and `show pki local-ca pem` use that same
authority. A rejected source or an automatic downgrade rollback cannot replace
the trust anchor clients already hold.

## Required Reading

- [ ] `docs/architecture/pki/pki-store.md`
  → Constraint: Read both stored halves. A partial pair is damage, not first boot. Keep certificate-only export.
- [ ] `docs/architecture/hub-architecture.md`
  → Constraint: The pre-fork scan and the full configuration parse share a compiled model and the held Stage 1 process.
- [ ] `docs/architecture/config/syntax.md`
  → Constraint: Join external schema before the full parse. Reuse the syntax of brace, set, and set-with-metadata input.
- [ ] `docs/architecture/storage-backends.md`
  → Constraint: Borrow the live tree from its writer. Import an old ZeFS artifact explicitly before boot.
- [ ] `docs/architecture/pki/tls-listeners.md`
  → Decision: Named listener certificates take precedence. Prepare reload before applying it.
- [ ] `docs/architecture/doctor-and-health-checks.md`
  → Constraint: Offline checks inspect inputs without applying them. Runtime checks can report the authority actually in use.
- [ ] `standards/rfc/short/rfc5280.md` requirements RFC5280-4.1.2.6-5 and RFC5280-7.1-2
  → Constraint: An issuer and its leaf need distinct subject DNs. Use the existing prepared comparison for matching DN string attributes.

## Current Behavior

The loose-file backend that created `meta/ca/` under the working directory
has been removed. `internal/core/resolve/resolve.go` `StorageFor` returns the
owned live tree. `internal/component/pki/ca.go` `LoadOrGenerateRootFor` reads
the two registered keys and refuses partial and unreadable pairs.

`cmd/ze/hub/main.go` `runYANGConfig` loads the authority before an early fork
when a plugin needs it. The full parse runs after schema publication and can
invoke `internal/component/config/stamp.go` `RecoverConfig`. That helper
reads compatible history, applies candidate environment, backs up the current
bytes, and promotes the first candidate the parser accepts.
`cmd/ze/hub/managed_server.go` `startManagedServer` supplies a separate lazy
authority loader. `internal/component/pki/doctor.go` `checkCARoot` uses
`Exists`, whose live-tree implementation can turn an open error into absence.
Doctor currently says an incomplete pair will be replaced at the next start.

## Existing Mechanisms

| Mechanism | Where | What it does today | Reuse |
|-----------|-------|-------------------|-------|
| Early schema projection | `internal/component/config/first_pass.go` `FirstPass`, `internal/component/config/yang_schema.go` `PluginOnlySchema`, `internal/component/config/yang/join.go` `refuseFirstPassAddition` | Shares compiled schema and normal parsers, selects annotated roots, and reserves those roots before external augments. | Extend projection to an owned subtree; reserve only that subtree, leaving existing destinations for external augmentation valid. |
| Root storage and publication | `internal/component/pki/ca.go` `LoadOrGenerateRootFor`, `NewEphemeralRoot`, `loadedRoot` | Loads durable or ephemeral authority and publishes the selected object for certificate-only export. | Share the read-only pair check across sources; activate only the root selected for the daemon. |
| Safe directory and file access | `pkg/zefs` `OpenDirectory`, `internal/component/config/storage/tree.go` `openNode`, `secureNode`; `internal/appliance/ca.go` `applianceRootStore` | Opens data without following symlinks, checks the open file, and establishes the two CA PEM filenames. | Apply the existing guard and publication patterns to the configured directory. Keep the appliance storage contract. |
| Trust and issuance injection | `cmd/ze/hub/declared_plugins.go` `loadHubAuthority`, `internal/component/plugin/acceptor.go` `NewHubAcceptor`, `internal/component/plugin/server/managed_serve.go` `managedCertificate` | The plugin acceptor takes an injected issuer. The managed listener can take that issuer and gives a named certificate priority. | Pass the one boot authority through both existing inputs. |
| Config history and promotion | `internal/component/config/stamp.go` `RecoverConfig`, `internal/component/config/loader.go` `ReadConfig`, `cmd/ze/hub/config_source.go` `publishRecoveredConfig` | Reads rollback candidates, saves prior bytes, and publishes against the expected active configuration. | Add candidate admission to this loop. Use its read-only parser for inspection and keep the comparison at promotion. |
| Existing validator and delivery | `internal/component/config/tree_validators.go` `RegisterTreeValidator`, `internal/component/config/plugin_verify.go` `BuildPluginConfigSections` | Runs owner-registered checks on the parsed tree and projects roots for plugin delivery. | Register structural PKI validation once. Keep it unscoped so startup cannot prune an invalid explicit source and select the default. Register a daemon-only projection for the new block so plugin config delivery cannot copy the signing key. |
| Preparation and diagnostics | `cmd/ze/hub/main_reload.go` `diskConfigLoaders`, `internal/component/pki/doctor.go` `checkCARoot` | The reload loader has the candidate and running configuration before publication. Registered doctor checks declare their phase. | Compare boot-only CA selection before apply and present the same read outcomes in doctor. |
| Existing storage import and recovery | `internal/component/config/storage/import.go` `ImportBlob`, `RestoreBlob`; `internal/component/config/storage/cli/main.go` `writeKey` | Imports a full artifact or writes one offline key. | Keep full import and restore semantics. For a partial pair, describe how to restore the missing verified half or select a valid complete pair. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|------------------------------------|
| docs/architecture/core-design.md | Design decisions | 2026-11-23 | "A commit fails when it configures a feature that" | agrees | Data-plane capability admission keeps the existing verdict. |
| docs/architecture/core-design.md | Design decisions | 2026-11-23 | "A configuration that holds such a mismatch is refused" | agrees | Data-plane refusal and its subsequent service-exclusion rule keep their current scope. |
| docs/architecture/core-design.md | Design decisions | 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | The firewall verifier retains its VPP policy checks. |
| docs/architecture/core-design.md | Design decisions | 2026-11-23 | "Every data-plane selector names the plane it programs, `kernel`" | agrees | The configuration backend selectors retain their existing names and meanings. |
| docs/architecture/core-design.md | Design decisions | 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export" | agrees | Routing continues to configure next hop through the export chain. |
| docs/architecture/core-design.md | Design decisions | 2026-11-23 | "Egress export chains configure next-hop rewriting through one underlying" | agrees | The two next-hop authoring forms keep their shared route-policy intent. |
| docs/architecture/core-design.md | Design decisions | 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | Built-in next-hop stages remain in the BGP engine. |
| docs/architecture/core-design.md | Design decisions | 2026-11-23 | "Within an export chain, explicit next-hop sets (`self`, `unchanged`," | agrees | Export-chain folding and trailing automatic rewrite keep their priority. |
| docs/architecture/core-design.md | Design decisions | 2026-11-23 | "Explicit next-hop addresses in" | agrees | The route-policy codec retains its IPv4 and IPv6 next-hop handling. |
| docs/architecture/core-design.md | Design decisions | 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and" | agrees | Locally originated routes retain their originator-selected next hop. |
| docs/architecture/core-design.md | Design decisions | 2026-11-23 | "Every automatic filter-chain member Ze inserts — both built-in" | agrees | The configuration display continues to expose automatic filter members with their origin. |
| docs/architecture/core-design.md | Design decisions | 2026-11-26 | "Ze always starts. The configuration of one service never" | agrees | An independent boot keeps usable services while CA-dependent listeners report the cause. |
| docs/architecture/core-design.md | Design decisions | 2026-11-26 | "The rule of 2026-11-23 above, that a configuration which" | agrees | Existing startup handling of a data-plane mismatch retains its pre-apply guard. |
| docs/architecture/core-design.md | Design decisions | 2026-11-29 | "The two rows of 2026-11-26 above hold for the" | agrees | The CA path leaves essential-service admission in charge of who may enter service. |
| docs/architecture/core-design.md | Design decisions | 2026-11-30 | "When a plugin whose `mandatory` value is `yes` fails" | agrees | The existing post-release management-only lifecycle retains ownership of failed required plugin startup. |
| docs/architecture/core-design.md | Design decisions | 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers" | agrees | The reactor keeps its independently published peer list. |
| docs/architecture/core-design.md | Design decisions | 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family" | agrees | The peer-specific refusal and continued BGP operation retain their scope. |
| docs/architecture/core-design.md | Design decisions | 2026-12-01 | "An accepted configuration commit retries every BGP neighbour whose" | agrees | An ordinary accepted non-CA change still runs the existing commit and peer-retry path. |
| docs/architecture/fleet-config.md | Design decisions | 2026-11-23 | "A reload that changes the certificate a serving hub's" | agrees | Changing a named managed listener certificate still follows normal live preparation and apply. The separate issuer selection is boot configuration. |
| docs/architecture/fleet-config.md | Design decisions | 2026-11-25 | "Thomas chose “Allow first provisioning and later edits from" | agrees | Authorized per-device configuration keeps the existing editing and delivery contract. |
| docs/architecture/pki/tls-listeners.md | Design decisions | 2026-11-23 | "The looking glass may serve plain HTTP, because what" | agrees | Web and looking glass listener protocols retain their modeled selection. |
| docs/architecture/pki/tls-listeners.md | Design decisions | 2026-11-23 | "The web and looking glass use the shared `listenerTLSMaterial`" | agrees | The managed server takes the boot authority through the shared issuance path. Named material keeps precedence. |
| docs/architecture/pki/tls-listeners.md | Design decisions | 2026-11-26 | "A certificate that cannot be presented never stops ze" | agrees | An unservable optional listener stays down, while an independent named listener can still serve. |
| docs/architecture/pki/tls-listeners.md | Design decisions | 2026-11-30 | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/`" | agrees | The RFC 8522 API retains its existing authentication and transport policy. |
| docs/architecture/api/commands.md | Design decisions | 2026-08-21 | "The pipe wins: a command path names the subject" | agrees | Local CA export retains its command path and pipe behavior. |
| docs/architecture/api/commands.md | Design decisions | 2026-11-30 | "A pipe operation works on the answer of the" | agrees | Command output continues through its existing pipe handlers. |
| docs/architecture/api/commands.md | Design decisions | 2026-12-01 | "When BGP graceful restart is enabled, reserve storage for" | agrees | Restart and restore retain their current graceful-restart marker admission. |
| docs/architecture/web-interface.md | Design decisions | 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | The CA selection neither enables nor supplies looking-glass authentication. |
| docs/architecture/web-interface.md | Design decisions | 2026-11-24 | "Login form + session cookie (matching the web UI)," | agrees | The login and script authentication mechanisms keep their existing inputs. |
| docs/architecture/web-interface.md | Design decisions | 2026-11-24 | "Gate the JSON API under the same per-user authentication" | agrees | JSON and HTML continue to use the same authorization requirements. |
| docs/architecture/web-interface.md | Design decisions | 2026-11-24 | "Enforce each authenticated user's RBAC profile against the underlying" | agrees | Looking-glass commands keep their per-user RBAC checks. |
| docs/architecture/web-interface.md | Design decisions | 2026-11-30 | "A browser that presents no credential to the web" | agrees | Unauthenticated browser requests keep their existing login behavior. |
| docs/architecture/web-interface.md | Design decisions | 2026-11-30 | "The shared-secret authentication mode, and the leaf that holds" | agrees | The existing shared-secret configuration vocabulary still applies. |
| docs/architecture/web-interface.md | Design decisions | 2026-11-30 | "The looking glass is a public service that needs" | agrees | Open-mode listeners retain their explicit transport rules. |
| docs/architecture/web-interface.md | Design decisions | 2026-11-30 | "The RFC 8522 API follows the same rule as" | agrees | The RFC 8522 API keeps the transport policy of its enclosing listener. |
| docs/architecture/storage-backends.md | Design decisions | 2026-12-01 | "Configuration restore uses the active saved filter records in" | agrees | Automatic downgrade config admission does not modify explicit saved filter restore checks. |
| docs/architecture/storage-backends.md | Design decisions | 2026-12-01 | "During a live configuration restore, stage the selected configuration" | agrees | An accepted unrelated live config restore keeps the existing config and filter transaction. |
| docs/architecture/storage-backends.md | Design decisions | 2026-12-01 | "Keep the BGP graceful-restart marker beside the database: a" | agrees | The local CA keys stay in the existing tree and are separate from the BGP restart marker. |
| docs/architecture/api/architecture.md | Design decisions | 2026-11-23 | "When `\| implied` modifies an existing config line (such" | agrees | The CA setting uses standard YANG completion and does not insert any implied line. |
| docs/architecture/api/architecture.md | Design decisions | 2026-11-23 | "Everything on the bus is a participant named by" | agrees | No new bus participant is registered. |
| docs/architecture/api/architecture.md | Design decisions | 2026-11-23 | "A `send > to` list written on a participant" | agrees | The send override rule remains part of the existing delivery graph. |
| docs/architecture/api/architecture.md | Design decisions | 2026-11-23 | "A `receive > from` list limits who may address" | agrees | Receive-source admission stays in the delivery graph. |
| docs/architecture/api/architecture.md | Design decisions | 2026-11-23 | "A send and a receive allow-list of message names" | agrees | Message allow-lists keep their current absence and empty-list semantics. |
| docs/architecture/api/architecture.md | Design decisions | 2026-11-23 | "What is written on the participant and what is" | agrees | Participant filter construction and conflict handling keep their current inputs. |
| docs/architecture/api/architecture.md | Design decisions | 2026-11-23 | "The bus does not arbitrate between participants: no exclusive-role" | agrees | The operation does not assign or arbitrate a bus role. |
| docs/architecture/api/architecture.md | Design decisions | 2026-11-23 | "One display shows every registered default beside what the" | agrees | Existing implied defaults and their operator display retain their source and text. |
| docs/architecture/api/architecture.md | Design decisions | 2026-11-24 | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1)" | agrees | Named and default PKI sourcing leaves gNMI transport and loopback rules in place. |
| docs/architecture/config/yang-config-design.md | Design decisions | 2026-12-01 | "we should use/store the hash of the yang we" | agrees | The pre-fork model keeps using the compiled schema cache and its hash. |
| docs/architecture/config/yang-config-design.md | Design decisions | 2026-12-01 | "A fresh download generates the built-in YANG cache on" | agrees | The YANG source compiles through the existing first-build generator. |
| docs/architecture/config/yang-config-design.md | Design decisions | 2026-12-02 | "The interactive CLI and config editor follow shell key" | agrees | Config editor key behavior remains in the existing editor. |
| docs/architecture/plugin/plugin-system.md | Design decisions | 2026-12-01 | "With no daemon running, a command that parses a" | agrees | The early PKI projection starts no plugin. Offline commands retain the existing declare-only schema path. |
| docs/architecture/testing/interop.md | Design decisions | 2026-11-23 | "Each Docker interop suite and scenario checks only the" | agrees | CA readiness uses scoped product tests and does not add interop capability requirements. |
| docs/architecture/testing/interop.md | Design decisions | 2026-11-30 | "End the historical 4.2 api-flow comparison when the first" | agrees | The historical API-flow comparison retains its existing completion rule. |
| docs/architecture/testing/interop.md | Design decisions | 2026-11-30 | "Repair the scoped VPN helper startup race in spec" | agrees | VPN helper startup remains with its existing spec. |
| docs/architecture/api/process-protocol.md | Design decisions | 2026-11-23 | "Every engine operation names the message it carries or" | agrees | No new engine operation or authorization decision is introduced. Config projection uses existing request paths. |
| docs/architecture/api/process-protocol.md | Design decisions | 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow;" | agrees | The TLS/source change leaves event queues and delivery semantics intact. |
| docs/architecture/api/process-protocol.md | Design decisions | 2026-11-28 | "At boot, a plugin that only an optional dependency" | agrees | A failure of an existing optional dependency still uses its current startup handling. |
| docs/architecture/route-selection.md | Design decisions | 2026-11-28 | "The BGP RIB resolves next hops against directly connected" | agrees | The configuration projection keeps normal admin and startup selections for route providers. |
| docs/architecture/fleet-alarms.md | Design decisions | 2026-11-25 | "For a declared device that has never connected, Thomas" | agrees | Device presence timing and its alarm remain owned by the existing fleet flow. |
| docs/architecture/config/system-update.md | Design decisions | 2026-11-28 | "A Ze release is named by calendar version with" | agrees | Downgrade admission keeps the existing stamp and release ordering. |
| docs/architecture/appliance/self-update.md | Design decisions | 2026-11-28 | "The automatic update is for Linux only. The appliance" | agrees | The appliance image and the Linux update policy keep their existing scope. |
| docs/features/interfaces.md | Design decisions | 2026-11-22 | "`ze init` claims every discovered device by default, including" | agrees | The installer retains its default claim-all behavior. |
| docs/features/interfaces.md | Design decisions | 2026-11-22 | "`ze init --confirm` takes only an explicit answer: `yes`," | agrees | The interactive device confirmation keeps its accepted words and retry behavior. |
| docs/architecture/exabgp-bridge.md | Design decisions | 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Neighbor inspection keeps its selected ExaBGP API format. |
| docs/architecture/exabgp-bridge.md | Design decisions | 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that" | agrees | The wrapper remains an ordinary external bus endpoint. |
| docs/architecture/exabgp-bridge.md | Design decisions | 2026-11-27 | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at" | agrees | The wrapper retains its configured delivery and UPDATE wire grammar. |
| docs/architecture/cli/command-namespacing.md | Design decisions | 2026-12-01 | "An operational command token position after a shared prefix" | agrees | The BGP family selector and summary pipe retain their paths. |
| docs/architecture/cli/command-namespacing.md | Design decisions | 2026-12-01 | "The BGP Egress Peer Engineering and link-state exporter configuration" | agrees | The BGP EPE and link-state exporter keep their modeled paths. |
| docs/architecture/bgp/structural-forwarding.md | Design decisions | 2026-12-01 | "Record the exact count, latest reason and time for" | agrees | CA diagnostics add no work to per-route refusal tracking or accepted routes. |
| docs/architecture/fleet-interface.md | Design decisions | 2026-11-25 | "The proposed alarm defaults apply together. A missing relay" | agrees | Fleet alarm defaults remain in the fleet implementation. |
| docs/architecture/fleet-interface.md | Design decisions | 2026-11-25 | "Thomas chose the following rule for Resource high at" | agrees | Reconnect retains the existing fresh alarm sample rule. |
| docs/architecture/fleet-interface.md | Design decisions | 2026-11-25 | "When a critical alarm becomes visible again after its" | agrees | Visible fleet alarms keep their existing notification behavior. |
| docs/architecture/fleet-interface.md | Design decisions | 2026-11-25 | "For Force complete on a staged rollout, Thomas chose" | agrees | A forced fleet rollout keeps its existing target semantics. |
| docs/architecture/fleet-interface.md | Design decisions | 2026-11-25 | "Thomas chose “Add the device Alarms tab”. The post-release" | agrees | The Alarms tab continues to use the existing authorized alarm data. |
| docs/architecture/pki/pki-store.md | Decisions | PKI authority | "The root is persistent runtime state." | departs | Add explicit sources while retaining the default tree and keys. |
| docs/architecture/pki/pki-store.md | Decisions | Boot failure | "including a partial pair, stops startup" | departs | Keep the pair untouched. Fully valid configurations without a required CA-dependent startup path still serve independently. |
| docs/architecture/pki/pki-store.md | Decisions | Doctor phase | "It runs pre-config, since the root depends on no config" | departs | Inspect the selected source after parsing. Runtime checks use retained boot evidence. |
| docs/architecture/pki/pki-store.md | Decisions | Trust export | "The export command answers from the root this process loaded" | agrees | All accepted activation paths publish only the retained process issuer for the existing export. |
| docs/architecture/pki/pki-store.md | Decisions | Owned tree | "The authority borrows the daemon's owned handle through a narrow interface." | agrees | Default source continues to borrow the sole writer handle. |
| docs/architecture/pki/pki-store.md | Decisions | Stdin behavior | "Storeless stdin selects an ephemeral authority explicitly." | agrees | Keep the eligible absent-block path, subject to the legacy generation guard. |
| docs/architecture/config/syntax.md | The first pass: plugin declarations before the full parse | Early source | "The skip covers the top level of a whole file only." | departs | Allow sibling skips solely on ancestors of a compiled pre-fork subtree. Preserve strictness inside the selected subtree and in full parsing. |
| docs/architecture/config/syntax.md | Downgrade Recovery | History admission | "The first version that parses becomes the running config." | departs | The first compatible candidate that preserves the verified trust anchor becomes the running config. |
| docs/architecture/hub-architecture.md | What the daemon does at start | Startup order | "The daemon reads each plugin's Stage 1 request and keeps it unanswered." | agrees | Decide the CA before the fork and continue to hold the Stage 1 declaration through the existing barrier. |
| docs/architecture/hub-architecture.md | What the daemon does at start | Reload scope | "every other part of the config reloads without a restart." | departs | A change to the local CA selection requires an explicit start. Ordinary reloads and named listener certificate changes keep their existing path. |
| docs/architecture/hub-architecture.md | Store ownership and configuration authority | Open live tree | "The daemon owns one writable tree at" | agrees | Default issuance and rollback reuse the existing writer and source binding. |
| docs/architecture/doctor-and-health-checks.md | The phase decides what a check may read | Doctor context | "These checks must accept invalid semantics and must not apply config." | agrees | Structure and permitted source reads use parsed config. Active authority is runtime state. |
| docs/architecture/api/process-protocol.md | Mode 2: Subprocess (TLS connect-back) | TLS verifier | "builds the client config from `ZE_PLUGIN_CA_PEM` alone." | agrees | The variable continues to contain the certificate PEM of the one issuer. |
| docs/architecture/storage-backends.md | Opening and ownership | Open and import | "A second writer receives `ErrBusy`, including during startup and replacement." | agrees | Do not add another writer or turn a failed open into an ephemeral CA. |
| docs/architecture/storage-backends.md | Facts | File publication | "A file write can become visible before it is durable. A failed sync leaves durability uncertain, and a rename needs a successful sync of the containing directory for the new name to survive a crash." | agrees | Sync each staged file before publication and its containing directory afterward. Diagnose an interrupted pair. |
| standards/rfc/short/rfc5280.md | Compliance Checklist | Issuer subject | "[RFC5280-4.1.2.6-5] [MUST] The DN MUST be unique for each subject entity certified by the one CA as defined by the issuer field. (§4.1.2.6)" | agrees | Compare the actual issuer subject DN to each requested local leaf subject DN. |
| standards/rfc/short/rfc5280.md | Compliance Checklist | Prepared DN comparison | "[RFC5280-7.1-2] [MUST] Conforming implementations MUST use the LDAP StringPrep profile (including insignificant space handling), as specified in [RFC4518], as the basis for comparison of distinguished name attributes encoded in either PrintableString or UTF8String. (§7.1) {gap: Go crypto/x509 chains names by comparing the DER bytes of issuer and subject, and performs no RFC 4518 string preparation or caseIgnoreMatch; internal/component/ike/engine/cert_payload.go::getRemoteCert}" | agrees | Retain the existing prepared comparison for local issuance. The IKE peer-verification gap is outside this source change. |

## Data Flow

### Parse and protect the source

| Operator input | Source | Behavior |
|----------------|--------|----------|
| No `pki local-ca` block with an open persistent store | `meta/ca/cert` and `meta/ca/key` on the borrowed handle | Reuse the pair. Generate on normal first boot only after both reads establish absence and the legacy guard passes. |
| No block on eligible storeless stdin | Memory for this process | Preserve existing ephemeral eligibility. Its existing lifetime warning applies. A store that failed to open does not become storeless. |
| `type location` with an absolute `location` | `ca-cert.pem` and `ca-key.pem` in that directory | Load an existing pair. On first boot, a missing directory or a secure directory with neither file may receive a new pair. Guard the legacy files first. |
| `type blob` with a `blob` leaf | One `CERTIFICATE` PEM block and one matching ECDSA PKCS#8 `PRIVATE KEY` PEM block | Load the configured pair. Missing or extra blocks, a non-CA, and a mismatching key are validation errors. Write no CA file or store key. |

`local-ca` is optional. Its `type` is a mandatory enumeration. It selects
exactly the leaf of the same name and excludes the other leaf. The single
PKI-owned structural check validates the shape, absolute path, and inline
material. Verification and offline configuration validation perform no CA
generation, file creation, or activation. Startup and local validation of the
same start target use the shared read-only inspector for directory readiness.
Offline validation states which process ran the check. A remote validation
request for a different source checks its configuration and reports host
readiness as unverified. A daemon query must not open a new operator-supplied
path. A missing pair is eligible only when that source permits initial
generation. Commit and reload only accept the active CA
selection. Keep a changed selection in the operator's candidate when it is
refused, and explain how to validate and explicitly boot the intended file.

Mark the `local-ca` subtree as a pre-fork input in the compiled model.
Extend the first-pass projection to select that path without reserving its
siblings. Both parser formats skip sibling statements in the partial view and
apply strict syntax and schema inside the selected subtree. The full parser
still judges the entire config. External modules adding unrelated PKI
children keep their current behavior. Augments inside the reserved subtree
are refused when modules are joined. The config loader discovers pre-fork
paths from declarations. It does not name PKI fields.

Inline material is sensitive. Follow the established `$9$` serialization
and masked display paths. A config-file owner or backup reader that can
decode `$9$` can recover the key. The activation notice says so once.
Declare the whole `local-ca` subtree daemon-only for plugin config projection
at boot, verify, apply, rollback, diff, restore, and plugin inspection.
Project the full candidate and the previous tree before building sections or
diffs. Apply the same policy to exact, ancestor, wildcard, and path-based
plugin config reads. Keep named `pki` entries needed by IKE, RPKI and other
registered consumers. A plugin asking for the exact daemon-only path receives
no value. The public trust anchor in the existing plugin TLS
launch environment and the managed TLS chain remains certificate-only.
Authored config persistence, explicit ownership-scoped backup and per-device
config distribution continue to carry their input under existing permissions.
Redact inline values in all diagnostics, including parse refusal and rollback.
The restricted views also feed ordered-operation decomposition and the
snapshot used for reconfiguration and compensation. These paths can transmit
whole previous and candidate roots in addition to transaction diffs.

### Inspect and activate

Read each candidate pair once from its selected source. Distinguish absence,
partial pair, inaccessible source, and invalid material. Use the same existing
parse and expiry diagnostic policy for roots in the default live tree. For
operator-supplied material from either explicit source, check that it is a
currently valid CA with a matching signing key, that key usage permits
certificate signing if a Key Usage extension is present, and that it has no
unhandled critical extensions. Keep these checks read-only.

For an explicit CA, validate the first leaf produced by the existing issuer
for each selected CA-dependent listener. Use that listener's actual subject
and host names and verify the leaf as a TLS server certificate against the
selected public CA. This also checks constraints such as permitted names and
server authentication usage. Before an early plugin fork, perform this check
for the acceptor it will use. Apply the same check before enabling an unnamed
managed listener, including on reload. Name the unavailable consumer and the
reason for refusal before it serves or hands a plugin its trust anchor.
Host-aware local validation can use the same issuer to check an unpublished
leaf in memory. It writes no certificate, key, or runtime state.

The leaf uniqueness guard in `Root.IssueLeafFor` compares the leaf's DN with
the actual selected CA subject DN. Use the existing prepared string comparison
for matching attributes. A configured CA with just the normalized
`ze-plugin-hub` or `ze-managed-hub` CN collides with that consumer's CN-only
leaf. A root with the same CN and a different complete DN can serve. The
generated CA keeps its existing subject and uniqueness guard.

The path reader pins an
absolute directory descriptor and checks each opened file's owner, regular
type and mode. Refuse symlinks, devices, FIFOs, foreign ownership, group or
other access, and ambiguous read failures. Creation uses mode `0700` for the
directory and `0600` for each staged file, with durable atomic publication per
file. Serialize selection and publication for one location, including starts
sharing that directory. A partial publication remains a diagnosed partial pair
on retry. No caller repairs it by replacing the surviving half.

Before any automatic initial generation, check the historical loose paths
`<cwd>/meta/ca/cert` and `<cwd>/meta/ca/key` by name without opening file
contents. A found object or an inconclusive lookup blocks that generation.
Explain how to keep the pair, verify that both halves match, and install them
under a protected `type location` directory. For an incomplete pair, recover
the missing half from a matching backup. An already verified stored or
explicit pair can serve despite stray entries. Leave those entries untouched.
The normal store remains bound to the resolved configuration folder.

Load and retain the selected authority before any CA-dependent plugin fork.
If no such fork is needed, a successful full parse precedes activation. Pass
the retained issuer to the hub acceptor and to the managed listener via its
`Authority` input. Publish the same object to the show command, and clear the
publication on daemon teardown. In-place renewal continues to sign with that
object. The named managed certificate path remains an independent choice.

An invalid declared configuration is refused by the same rules as a normal
config validation. An unavailable operational source makes the CA-dependent
startup stage unavailable. No alternate CA is selected. A configuration
requiring Stage 1 external schemas still cannot enter service without the
authenticated startup path. In a fully validated config whose plugin startup
can run without that transport, keep independently configured services
serving, including a managed listener with a valid named certificate. The
unavailable plugin acceptor and issuer-dependent managed listeners stay down
and report the cause. Retain the pre-release startup refusal when a required
external plugin cannot authenticate. The broader management-plane fallback
for mandatory plugin failures belongs to
[the existing mandatory boot spec](../../post-release/features/spec-doctor-reports-failed-plugin-startup-1-mandatory-value-holds-boot.md).

### Downgrade recovery

Keep the current downgrade trigger and newest-first history order. Determine
the original authority from the object already given to the early plugin or,
if there was no early fork, from a read-only inspection of the active config's
selected source. In the latter case use the scoped parse even if a separate
early-pass section or the full parse failed. An unresolved original source or
a broken pair blocks automatic recovery. For a genuinely empty persistent
source, a compatible candidate may keep the exact same safely resolved
generation destination when no early fork was required. The legacy guard must
already permit generation. A config with a newer stamp can start a pre-fork
plugin only with an existing verified pair. With an empty pair, refuse before
creating CA files or forking a plugin and name the compatible-file recovery
path. This case refuses even when the newer-stamped config could have parsed
against the joined schema. A console operator can restore the existing
matching pair, run the newer binary, or explicitly start a reviewed compatible
file. Storeless stdin has no persistent rollback history.

Parse the original config and each historical candidate without publishing
environment until a fully validated configuration has been selected. Before
the backup write, inspect the candidate's pair without generating one. Admit
the candidate only when the validated public certificate DER is identical, or
when both policies select the same admissible empty destination with no early
root in use. A different path containing the same verified pair is valid.
Skip another CA, an unreadable or missing replacement, and any source whose
identity cannot be established. Retain existing promotion concurrency checks.
Apply the selected candidate's daemon environment only after successful
promotion. Each held external child keeps the environment that the original
first pass supplied at fork, as it does today. Reuse the early issuer if it
exists. Baseline the live configuration guard and tell doctor the source
declaration from the final accepted config, even when its source path differs
from the early one. If no candidate qualifies, preserve the
active configuration and history, stop held plugins, and print an explicit
recovery choice. A trust mismatch or read failure here is not grounds to
invalidate a managed cache or invoke `ConfigRefused`.

### Validation, reload and doctor

Reuse the registered PKI validator for CLI and configuration transaction
input. A valid CA selection can be staged for an explicit restart through
the file-based configuration path. Live commits, SIGHUP reload, managed push
and live config restore keep the boot selection. A candidate that changes the
selection or whose scoped CA parse cannot complete is refused before loading
the candidate with environment publication enabled. Use the existing reload
boundary that checks external declarations before `LoadReloadConfig`. A
corrected candidate with the same selection may apply. Compare the declaration to the retained boot
snapshot. Retain the issuer when the location's files change outside Ze.
Changes to the contents of the inline bundle must pass CA comparison in
candidate preparation. Keep the online check independent of file ownership
changes caused by the process dropping privileges after boot.

An explicit whole-store restore applies through the existing restart and
import contract. The next process accepts the restored source as the
operator's selected start. The automatic downgrade guard does not authorize
or change that explicit restore.

Move the source-check part of `pki-ca-root` to parsed configuration and
check it without writing anything. Invalid explicit sources must not produce
a default-source result. Online doctor uses the retained activation record
for the current source, before and after privilege drop. A different location
in a diagnostic request is checked structurally and named as unverified.
It never authorizes opening an operator-supplied path in the daemon. The
authorized offline doctor can read the location as its caller and attributes
permission failures accordingly. Use the daemon runtime view to report the
currently active certificate and any CA startup refusal. An offline check with no
configuration can inspect the default store only when it can reasonably
identify that start route. A guard that depends on boot working directory
is reported through the startup diagnostic and last-stop evidence, not a
probe of the directory where the operator ran `ze doctor`.

| Outcome | Diagnostic | Operator remedy |
|---------|------------|-----------------|
| Entire eligible pair absent | `doctor-pki-ca-root-missing` | Identify the location and tell the operator that an eligible start will generate a root. Describe the need to distribute its certificate. |
| Partial, unsafe or invalid selected source | `doctor-tls-invalid` | Name the failed guard or missing half. Restore the matching missing half offline, repair the permissions, or select a valid complete pair. Preserve the existing material. |
| Near or past expiry | `doctor-pki-ca-root-expiry` | Report the existing window and date. Arrange replacement and client trust update explicitly. |
| Legacy loose material blocks generation | `doctor-pki-ca-root-legacy` | Report the absolute path and a path-specific recovery procedure using a secure `location`. |
| Automatic rollback cannot retain trust | `doctor-pki-ca-root-recovery` | Identify the incompatible selection by source or public fingerprint. Return to the newer binary or start explicitly with a verified compatible config. |
| Source changed in the candidate | `doctor-config-reload-refused` | Keep this process's CA. Direct the operator to validate the chosen startup config and restart explicitly. |

The [access-security doctor spec](../validation/spec-doctor-coverage-3-access-security.md)
owns the new runtime warning for an already active ephemeral root. A failed
storage open continues to report under storage's own codes.

### Boundaries crossed

| Boundary | Contract |
|----------|----------|
| Parser to PKI | Scoped configuration values only; PKI owns source validation and secret contents. |
| PKI to hub and managed server | Process-local issuing interface and public certificate. |
| Hub to plugin TLS | Existing `ZE_PLUGIN_CA_PEM` producer `startChildCmd` and existing TLS verifiers. No field or format changes. |
| Plugin configuration projection | Existing ConfigSection map, operation envelope, and wire format. Startup, verification, reconfiguration, apply, rollback, compensation, inspection, and restore omit only the new local signing subtree. The diff and ordered-operation paths use the same restricted views. The receiver controls remain existing IKE/RPKI consumers of named entries. |
| Managed config and TLS | Existing config-file permissions and existing public certificate chain. Host key delivery to a remote managed client uses only explicitly authored data for that device. |

The source census covers `cmd`, `internal`, `pkg` and `test`, including
non-Go fixtures, searched for `ZE_PLUGIN_CA_PEM`, `meta/ca/cert`,
`meta/ca/key`, `BuildPluginConfigSections`, `ExtractConfigSubtree`,
`buildTxInputs`, `rootValue`, `decomposeRoot`, `compensateReload`, and
`show pki local-ca pem`.
Controls are `internal/component/plugin/process/process.go` `startChildCmd`
and `test/plugin/pki-ca-root-export.ci`. Default ZeFS keys, the public
launch environment, TLS wire and command grammar stay compatible. Use the
same projection for both initial and transition plugin config builders.

## Risks & Assumptions

| ID | Assumption and basis | If wrong | Validation |
|----|----------------------|----------|------------|
| A-1 | Existing external users may augment `pki` siblings; the join rule reserves a whole marked root today. | Marking `pki` as a whole would break those external configs. | Join a fixture that augments a sibling. Refuse an augment under `local-ca`. |
| A-2 | Host files may be unreadable to an offline doctor process with different privileges. | A read refusal could wrongly be called a missing pair or a daemon failure. | Test permission failure and report which process inspected it. |
| A-3 | There can be prior trust even without durable keys in the selected source, as shown by the historical loose-file producer. | Generating a fresh CA silently would break clients. | With a missing pair, put each legacy object at its old path and verify generation is blocked. |

| ID | Failure | Early signal | Mitigation |
|----|---------|--------------|------------|
| R-1 | Startup scans one source and full config selects another. | Source and validated certificate differ. | Before further use refuse ambiguity. Keep one active root. |
| R-2 | Candidate rollback changes configuration, environment or trust before admission. | Rejected candidate writes settings, history or root keys. | Parse read-only, check compatibility, then compare and promote. |
| R-3 | Location race or crash yields a partial pair. | One surviving half or directory identity changes. | Secure descriptor-relative I/O, serialize creation, classify absence separately, preserve both files on refusal. |
| R-4 | Private material reaches logs, plugin payload or certificate export. | Synthetic key sentinel appears outside its approved config/backup. | Mask errors and display, project out the subtree at plugin delivery, export certificate only. |
| R-5 | Early issuer unavailable with a declared external module. | Full parser cannot judge sections that require its schema. | Refuse authenticated plugin startup with the source repair, and keep unaffected services in runs that can validate without it. |

## Acceptance Criteria

| ID | Input | Observable outcome |
|----|-------|--------------------|
| AC-1 | Start twice from different directories with the same owned store and no block. | One stored CA certificate, same public DER after restart, and successful initial TLS issuance. No `meta/ca` is created under either working directory. An imported ZeFS artifact retains the same stored key pair. |
| AC-2 | Eligible stdin startup with no store and no block. | TLS uses one process-local root. Restart issues a different ephemeral root and the existing warning explains why. An inaccessible store is still refused. |
| AC-3 | Valid absolute `location` with an existing pair, or missing directory. | Existing bytes are preserved and their certificate is served. A genuinely new location creates mode `0700` and two mode `0600` files, then reuses that certificate after restart. |
| AC-4 | Partial, unreadable, unsafe, or mismatched pair in a persistent source. | The failing outcome identifies its source and gives matching-half or permission recovery. Local validation under the daemon's startup identity gives the same readiness outcome. The surviving bytes stay intact. An ordinary absent pair still generates under the conditions of AC-1/3. |
| AC-5 | Valid inline PEM in brace, set, and set-with-metadata input. A plugin requests `*`, `pki`, or `pki/local-ca`. | The certificate issues TLS and matches the public export. Config display masks the bundle and authored saved config round-trips it as sensitive. No plugin receives the block through startup, verify, apply, rollback, diff, restore or inspection. An IKE or RPKI fixture still gets its named PKI entries. |
| AC-6 | Missing, contradictory or malformed source settings with a usable durable default. | Validation, commit and boot reject the same explicit path and cause without echoing private data. Boot does not prune the explicit declaration or fall back to the usable default. Omitted block and an authorized valid source still parse. |
| AC-7 | A custom explicit CA with a distinct DN, an external Stage 1 schema, hub TLS, an unnamed managed listener and a named managed certificate fixture. | Real plugin and unnamed managed client TLS handshakes succeed using the configured public CA, and export matches. A valid named managed cert still wins. A sibling augment joins and an augment of reserved `local-ca` is refused. |
| AC-8 | A loose cert or key exists before first generation, including ephemeral startup. | Refuse creating a replacement, report the exact path, and preserve bytes. With the matching pair explicitly installed in a secure directory, startup uses the old certificate. An existing valid selected pair can serve despite the unrelated loose entry. |
| AC-9 | Downgrade candidates B, then A via another directory, with active authority A and distinct daemon environment values. | Admit and publish the compatible A candidate, retain the early issuer, apply only the selected daemon environment, and keep plugin TLS working. Skip B before backup or publication. Doctor shows the accepted location and a subsequent reload of that accepted declaration succeeds. |
| AC-10 | Downgrade with only B, an unreadable original source, or a newer-stamped, otherwise valid config with an empty pair and a required early fork. | Reject automatic recovery and report why. No rejected candidate changes the active file, history, environment or CA material. The empty-pair case forks no plugin and reports explicit compatible-file recovery. With no early fork, an eligible same-destination first generation after acceptance and a compatible non-CA downgrade still work. Existing concurrent promotion refusal remains. |
| AC-11 | Invalid selected pair, or a live candidate changes CA selection and an environment value. | With valid config and no required plugin control dependency, an independently configured listener and a valid named managed TLS endpoint remain usable. An unnamed issuer-dependent managed endpoint stays down and reports the CA cause in its own fixture. A required plugin transport cannot start with substitute trust. SIGHUP rejects the whole change and leaves the environment sentinel and active configuration in effect. Normal non-CA updates still apply. |
| AC-12 | Online and offline doctor inspect absent, partial, invalid, expiring and valid sources. Test post-drop permissions and a daemon request with another location. | Offline doctor reports the selected source, inspection privileges and applicable recovery steps with no mutation. Runtime export and diagnostics use the boot record even if the service user cannot reopen the protected files. A daemon request naming another directory receives a structural verdict without causing a host file read. |
| AC-13 | Run the hub boot regression `TestAPIBootWarnsExactlyWhenNoUsersAndNoToken`. Give the fixture a temporary working directory as well as its temporary owned tree. | It emits its expected warning and creates no package-directory CA material. The legacy-specific fixture covers the old path guard. Record the scoped proof against the owned journal row. |
| AC-14 | Try an explicit CA that lacks certificate-signing usage, is expired or not yet valid, carries an unhandled critical extension, cannot verify the listener's names or server use, or has the same prepared DN as that listener's leaf. | Local inspection or listener preparation identifies the cause before serving. A failed early hub check starts no plugin under that CA, and an unusable managed leaf never becomes ready. A CA with the same CN and an additional DN attribute passes the relevant real TLS handshake. Existing stored roots retain their load and expiry diagnostics. |

## Wiring Test

| Public entry point | Proof |
|--------------------|-------|
| `ze start` with configured source | `TestBootLocalCAOwnsPluginAndManagedTrust`, `TestStartLocalCALegacyRecovery`, `TestBootRejectsUnusableConfiguredLocalCA` |
| First-pass and full validation | `TestFirstPassKeepsPKISiblingAugment`, `TestLocalCAValidationAgreesAcrossEntryPoints` |
| Stored source and directory creation | `TestLocalCASelectedSourceLifecycle`, `TestLocalCAPartialPublicationPreservesSurvivor` |
| Automatic downgrade startup | `TestDowngradeSkipsDifferentLocalCA`, `TestDowngradeCARejectionLeavesBootInputsUntouched` |
| Commit and reload | `TestReloadRefusesLocalCAChangeBeforeApply` |
| `ze doctor` and public CA export | `TestDoctorUsesSelectedLocalCASource`, `TestExportRootPrintsTheCertificateOnly` |

## 🧪 TDD Test Plan

| Scope | Test | Checks |
|-------|------|--------|
| PKI unit | `TestLocalCASelectedSourceLifecycle`, `TestLocalCAPartialPublicationPreservesSurvivor`, `TestConfiguredLocalCAIssuerProfile` | AC-1–AC-5 and AC-14. Include invalid-PEM, non-CA, key mismatch, symlink, FIFO, owner/mode and interrupted writes. Exercise signing usage, validity bounds, critical extensions, and actual prepared DN matching. Keep the generated CA test for DN uniqueness. |
| Config unit | `TestFirstPassKeepsPKISiblingAugment`, `TestLocalCAValidationAgreesAcrossEntryPoints` | AC-5–AC-7. Run both forms, skipped siblings, inactive input, exact-path request and existing named PKI delivery in initial and transition output. |
| Hub unit | `TestDowngradeSkipsDifferentLocalCA`, `TestDowngradeCARejectionLeavesBootInputsUntouched`, `TestReloadRefusesLocalCAChangeBeforeApply` | AC-9–AC-11. Use different environment sentinels. Verify the allowed first-generation and invalid original cases with and without an early fork. |
| Functional | `test/plugin/pki-local-ca-boot.ci`, `test/plugin/pki-local-ca-legacy-recovery.ci`, `test/parse/pki-local-ca-validation.ci`, `test/ui/doctor-pki-ca-root-configured.ci` | Prove usable transport and certificate continuity, and compare refusal and recovery through real CLI routes. Existing managed CA trust and named certificate tests cover precedence. |
| Interop | N-A | Existing TLS verifiers and carried certificate remain unchanged. |

## Subsystems changed

- `internal/component/pki` – source parsing, inspection, publication, and diagnostics.
- `internal/component/config` – scoped first pass, plugin projection, and recovery admission.
- `internal/component/plugin/manager` – keep the plugin acceptor down when its authority is unavailable and no plugin needs it.
- `internal/component/plugin/server` – apply the restricted configuration view to plugin transaction and inspection paths.
- `cmd/ze/hub` – wire the boot authority into startup, managed and reload paths.
- `test/plugin` – prove boot and legacy recovery through the external plugin path.
- `test/parse` – prove source declarations through configuration validation.
- `test/ui` – prove doctor outcomes through the operator command.

### Integration Checklist

| Integration | Applies? | Evidence or reason |
|-------------|----------|--------------------|
| YANG schema and constraints | Yes | `ze-pki-conf.yang` owns the optional block, mandatory enum and sensitive leaf. |
| Custom validation | Yes | PKI registers the cross-leaf check through the shared tree-validator registry. |
| CLI command and grammar | Yes | Existing `set`, `edit`, and `show pki local-ca pem` paths cover the new leaves. Use the existing CA export RPC for unavailable-source evidence. |
| Editor completion | Yes | Model enumerates source choices. |
| Functional RPC proof | Yes | Boot and existing export command are exercised in the plugin tests. |
| Pipe completeness | N-A | Output schema and pipe behavior stay the same. |
| Environment registration | N-A | `local-ca` is a PKI setting. |
| Doctor and publication codes | Yes | Registered check, legacy and downgrade recovery cases, and existing source and reload codes follow the diagnostic table. |
| Metrics | N-A | Source failures use existing doctor and log surfaces. |
| BGP family | N-A | BGP wire and capability handling are unchanged. |

### Documentation Update Checklist

| # | Applies? | Evidence or planned update |
|---|----------|----------------------------|
| 1 | Yes | `features/pki-certificate-store.md` documents local sources and verification evidence. |
| 2 | Yes | Add modeled config in `docs/guide/configuration.md` and first-pass/downgrade rules in `docs/architecture/config/syntax.md`. |
| 3 | Yes | `docs/guide/command-reference.md` explains CA export on a configured or unavailable source. |
| 4 | N-A | API and RPC schemas are unchanged. |
| 5 | N-A | Existing plugin registry entries remain. |
| 6 | Yes | Configuration guide includes repair and restart examples. |
| 7 | N-A | Wire format stays unchanged. |
| 8 | N-A | SDK and protocol stay unchanged. |
| 9 | Yes | Review the RFC 5280 DN uniqueness and prepared comparison evidence against configured roots. Update the affected summary and rejudge or record any changed tagged proof through the existing RFC workflow. Certificate encoding and TLS wire stay unchanged. |
| 10 | N-A | Existing functional test runners are reused. |
| 11 | N-A | This work changes Ze's internal source policy. |
| 12 | Yes | Update boot, authority, TLS, managed, storage recovery and doctor behavior in their architecture pages. The PKI page owns source selection, guarding, and recovery examples. |
| 13 | N-A | Route metadata unchanged. |
| 14 | N-A | No metrics added. |
| 15 | N-A | Existing commands and plugins are reused. |
| 16 | Yes | Run the spec citation inventory and verify changed claims against `pki-store.md`, `hub-architecture.md`, `config/syntax.md`, `tls-listeners.md`, `fleet-config.md`, and `doctor-and-health-checks.md`. |
| 17 | Yes | Verify both new source examples through the modeled parser. |

Update the PKI keyword in `ai/INDEX.md`. The compiled model and diagnostic
registry are the source of completion and doctor discovery. Scoped tests and
the existing architecture doctor coverage check verify the bindings.

## Design presentation

### What changes

`pki local-ca` can select an absolute private directory or a sensitive
bundle. Without the block, the opened live store still supplies the root,
with the existing ephemeral exception for truly storeless stdin. Ze keeps
one issuing authority for its process. Automatic downgrade recovery accepts
another config only when it can keep the same CA.

### Before and after

| Operator situation | Before | After |
|--------------------|--------|-------|
| Start with an existing private CA in `/etc/ze/ca-current` | The daemon opens its own store authority. | A `location` selection reads the protected directory and exports the same certificate the process uses. |
| The latest parseable downgrade version points to `/etc/ze/ca-previous` with another CA | Config recovery may publish the version after plugin setup. | Skip it. An older candidate that can keep the active CA still works. If none qualifies, the operator gets an explicit recovery choice. |
| A newer-stamped config requires an external plugin before full parsing, and there is no existing root to give it | Boot can generate a root before deciding whether the config can run. | Ze stops before the fork and file writes. Start the newer binary, restore the known matching pair, or deliberately start a validated compatible config. |
| The live tree holds only the root certificate | Doctor says the next start replaces it. Startup refuses the incomplete pair. | Doctor identifies the missing key and directs the operator to its matching backup or a known complete pair. Startup retains the surviving certificate. |
| A reload changes `pki local-ca location` | That source selection does not exist. The hub reload contract reserves restarts for its listed settings. | Ze refuses the candidate as a whole and keeps the active CA and listeners. The operator can validate the new source and start explicitly. A named listener certificate still changes through its existing live path. |

### Alternatives set aside

| Alternative | Consequence |
|-------------|-------------|
| Reserve the whole `pki` root during the first pass | Simpler projection, with a wider ban on external YANG extensions. The narrower projection keeps sibling extensions available. |
| Reload or cleanly restart automatic recovery with another CA | The new process could use consistent TLS material, but managed devices would lose trust until they install the replacement certificate. |
| Create a provisional in-memory authority for a newer-stamped config with an empty source | This would keep a possible start available. It also adds provisional issuer publication and crash handling after plugin authentication. Require a verified issuer or explicit operator start for this case. |
| Continue on the default root when a selected source fails | Keeps some listeners running by swapping the identity the operator selected. Keep a refusal and recovery path instead. |

### Documents departed from

| Document | Before | After |
|----------|--------|-------|
| `docs/architecture/pki/pki-store.md` | The only persistent source is the live tree, an unreadable root stops startup, and doctor checks the store before config. | The operator can use a protected directory or inline material. An unreadable root leaves independent services available where the config and control transport allow. Doctor checks the selected source and reports the boot issuer in the daemon. |
| `docs/architecture/config/syntax.md` | Stage 1 reads whole known roots. Downgrade recovery promotes the first version the full parser accepts. | The partial parser reads the declared startup subtree and the full parse still checks every sibling. Before promotion, the first passing historical candidate must also preserve the existing CA. |
| `docs/architecture/hub-architecture.md` | The current startup section promises that configuration outside its listed exceptions reloads without a restart. | Add `pki local-ca` to those exceptions. The daemon uses one issuer for its lifetime, and an explicit start activates a changed selection. |

### Choices for Thomas

The approved design preserves the selected CA during automatic downgrade
recovery. Thomas recorded his approval on 2026-12-03 with the words
“I approve the revised CA root location design”.

## Implementation Steps

1. Add the modeled source and PKI-owned validation and projection. Show that
   full parse, partial parse and plugin delivery handle the same declarations
   without exposing the inline key.
2. Add read-only source inspection, guarded location bootstrap and legacy
   classification. Use one activation after decision and the original
   persistent/ephemeral selection rules. Exercise permission, crash, issuer
   profile and actual DN collision cases.
3. Connect the boot issuer to its existing consumer inputs. Admit downgrade
   candidates before side effects and guard live config changes. Prove trust
   against real startup certificates and both recovery outcomes.
4. Wire doctor and error messages to inspection results. Update the owning
   guides, use the existing discovery maps and run scoped PKI, config and hub
   units plus the named functional scenarios.

## Owned journal rows

| Journal | Date | Occurrence | Closure evidence |
|---------|------|------------|------------------|
| `test-artifacts-land-in-the-repository-root.md` | 2026-09-03 | `lg-pki-certificate`, hub boot test producing loose CA material | Confirm the fixture uses a temporary owned tree and the retired loose-file backend cannot reproduce the output. Mark the row fixed with that evidence. Preserve the two existing ignored files for their owner. |

## Implementation evidence

The scoped schema runs accepted an external PKI sibling augment and refused an
augment or deviation of the reserved subtree (A-1). The PKI checks exercised
read-only inspection, inaccessible sources, damaged pairs and guarded first
generation (A-2 and A-3). Synthetic plugin payload checks covered wildcard,
ancestor and exact-path requests through apply and compensation. Hub checks
covered certificate continuity, recovery admission and live reload refusal.
The API boot fixture passed its warning and loose-file absence assertions.
Both configured-source and absent-store doctor scenarios passed in the live
UI runner.

The four named functional scenarios passed in draft and each passed 80 stress
invocations before promotion. The hub and functional runs used the committed
BGP sources to isolate unrelated edits in the shared checkout. The CA changes
ran from the main checkout.

## Critical Review Checklist

| Area | What to verify |
|------|----------------|
| Correctness | Each CA source is selected and validated at startup. Rejected recovery candidates leave trust, configuration, history, and environment intact. |
| Simplicity | CA consumers take the retained issuer through their existing inputs. |
| Consistency | Boot, validation, and doctor distinguish absence, unsafe access, and damaged material. |
| Completeness | Plugin payloads and diagnostics protect the signing key. Existing named PKI consumers still receive their inputs. |
| Quality | Concurrent or interrupted publication preserves existing CA material. Operator messages identify the failing source and repair. |
| Tests and style | Scoped tests cover real TLS, startup and recovery, and incomplete material. Changed Go follows Ze’s style guide. |

## Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Default ZeFS authority persists across working directories and explicit store import. Eligible storeless stdin generates a process-local issuer (AC-1, AC-2). | Run `./le test unit pkg path ./internal/component/pki/ run TestLocalCADefaultPersistsAcrossWorkingDirectories` and `./le test unit pkg path ./internal/component/pki/ run TestLocalCAStorelessStartUsesNewIssuer`. |
| Configured location preserves an existing pair, creates a protected first pair, and gives source-specific readiness and repair diagnostics (AC-3, AC-4). | Run `./le test unit pkg path ./internal/component/pki/ run TestLocalCADirectory`, `./le test unit pkg path ./internal/component/pki/ run TestLocalCAPartialPublicationPreservesSurvivor`, and `./le test ui doctor-pki-ca-root-configured`. |
| Both configuration formats and set metadata carry the selected source. Inline material round-trips as a secret, and plugin delivery keeps the daemon-only block private while retaining named PKI entries (AC-5, AC-6, AC-7). | Run `./le test unit pkg path ./internal/component/pki/ run TestInlineLocalCAConfigRoundTrip`, `./le test unit pkg path ./internal/component/pki/ run TestLocalCASubtreeDoesNotReachPluginSections`, `./le test unit pkg path ./internal/component/plugin/server/ run TestReloadProjectsDaemonOnlyConfigFromPluginPayloads`, `./le test unit pkg path ./internal/component/config/ run TestFirstPassKeepsPKISiblingAugment`, `./le test unit pkg path ./internal/component/config/yang/ run TestJoinFirstPassNested`, and `./le test bgp parse pki-local-ca-validation`. |
| The accepted authority signs plugin and unnamed managed traffic, the named managed certificate keeps precedence, and unusable configured issuers fail before serving (AC-7, AC-11, AC-14). | Run `./le test bgp plugin pki-local-ca-boot`, `./le test managed managed-hub-ca-trust`, `./le test managed fleet-reload-certificate-rotated`, `./le test unit pkg path ./cmd/ze/hub/ run TestBootLocalCAOwnsPluginAndManagedTrust`, `./le test unit pkg path ./cmd/ze/hub/ run TestBootRejectsUnusableConfiguredLocalCA`, and `./le test unit pkg path ./internal/component/pki/ run TestConfiguredLocalCAIssuer`. |
| First generation stops at a legacy loose CA path and a verified matching pair can recover the original trust (AC-8). | Run `./le test bgp plugin pki-local-ca-legacy-recovery` and `./le test unit pkg path ./internal/component/pki/ run TestLocalCALegacyUnsafeNames`. |
| Automatic downgrade admits only compatible trust before promotion, and live reload preserves the boot declaration before environment publication (AC-9, AC-10, AC-11). | Run `./le test unit pkg path ./cmd/ze/hub/ run TestDowngrade`, `./le test unit pkg path ./cmd/ze/hub/ run TestNewerStampWithEmptyLocalCARefusesBeforeFork`, and `./le test unit pkg path ./cmd/ze/hub/ run TestReloadRefusesLocalCAChangeBeforeApply`. |
| Doctor distinguishes source readiness, retained runtime state, and failed startup. Export carries only the accepted public certificate (AC-12). | Run `./le test ui doctor-pki-ca-root-configured`, `./le test ui doctor-without-store`, `./le test bgp plugin pki-ca-root-export`, `./le test unit pkg path ./internal/component/pki/ run TestDoctor`, and `./le test unit pkg path ./internal/component/pki/ run TestLocalCAStartupFailureRetainsDiagnostic`. |
| The API boot fixture produces the expected warning without writing loose CA files into the checkout (AC-13). | Run `./le test unit pkg path ./cmd/ze/hub/ run '^TestAPIBootWarnsExactlyWhenNoUsersAndNoToken$'` and check the evidence on the owned `test-artifacts-land-in-the-repository-root.md` journal row. |

## Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Declaration validation and bounded PEM input (AC-4, AC-6, AC-14) | `ParseLocalCASource` rejects contradictory selections and unsafe paths before activation. Check the directory and inline readers enforce the material limit and accept only the required PEM blocks and matching key. An invalid explicit declaration cannot activate a default issuer. |
| Safe file traversal, ownership, and publication (AC-3, AC-4, AC-8, R-3) | Check that directory and PEM operations use pinned descriptors, refuse symlinks and unsafe owner, type, or mode, and serialize first creation. Publication preserves a surviving half and checks retired loose names without reading their contents. Review the concurrency, unsafe-file, and partial-publication tests. |
| Inline key confinement (AC-5, AC-6, R-4) | Trace the daemon-only projection through startup, verify, apply, rollback, diff, restore, and plugin inspection. Check wildcard, ancestor, and exact-path views omit the bundle while named entries reach their readers. Verify display and diagnostic redaction, authorized `$9$` config round-trips, and certificate-only export on a synthetic key. |
| Issuer suitability and independent TLS consumers (AC-7, AC-11, AC-14, R-1, R-5) | Check allowed signing usage, validity, critical extensions, listener name and TLS server-use checks, and prepared subject-DN comparison. Verify that a required plugin cannot start under substitute trust and that a valid named managed listener remains independent of the local CA. |
| Trust continuity and publication order (AC-9, AC-10, AC-11, R-1, R-2) | Trace downgrade admission and reload candidate preparation before backup, promotion, environment publication, or plugin startup requiring a new issuer. Rejection preserves the running trust and state. Explicit whole-store restore still uses its existing restart and import path. |
| Diagnostic caller authority (AC-12, A-2) | Check offline readiness reads under the caller's effective UID and reports inaccessible storage as such. On the daemon route, verify that doctor and validation use the retained boot result and give alternate sources an unverified host verdict without opening their directories. |

## Disposition

| Field | Evidence |
|-------|----------|
| Date | 2026-12-03 |
| Checked at | `f4dd1e00d3` |
| Verdict | REWORK |
| Design baseline | `e554359ea6` records the September design. `528855976a` updates release metadata. |
| Original write path | `ba67a8b89c` removes the loose-file backend. `resolve.StorageFor` opens the live tree in the resolved config folder. `store.WriteFile` sends the registered CA keys through the opened tree, under `database/`. Eligible stdin starts with no store use `NewEphemeralRoot`, which holds the authority in memory. The hub test named in the original report now creates its own temporary live store. |
| Startup order | `runYANGConfig` can call `loadHubAuthority` while preparing the external plugin fork, before `preparePKIConfig` can read the fully parsed config. See `c12ae908a5`. The hub retains that root across boot. Managed issuance still has a separate lazy load. |
| Configuration and diagnostics | `ze-pki-conf.yang` has no configurable `pki local-ca` source. `checkCARoot` still reads the store before config validation, and `caRootHalfWritten` says the next start replaces the surviving half even though `LoadOrGenerateRootFor` refuses to do so. The access-security doctor spec already owns the runtime warning for ephemeral roots. |
| Existing local artifacts | The two ignored loose files under `cmd/ze/hub/meta/ca/` still exist in this checkout. Their contents and provenance were not inspected. |
| Scoped baseline checks | `./le test unit pkg path ./internal/component/pki/ run 'TestEphemeralRootLifetime\|TestPersistentRootFailureNeverGeneratesReplacement'` and `./le test unit pkg path ./cmd/ze/hub/ run '^TestAPIBootWarnsExactlyWhenNoUsersAndNoToken$'` each passed. The unit test covers partial-pair refusal and the lifetime of an in-memory root. The hub test exercises boot with a temporary live store. |

Keep the selected `location` and `blob` options in scope. Rework the
default around the current owned tree and its explicit import path, and
account for storeless stdin separately. Ze no longer writes loose CA keys
relative to the process directory. An operator-selected relative config path
or `ze.config.dir` can still resolve from that directory. The configured
source needs to be available before external plugins receive their trust
anchor, and the root selected there needs to reach later consumers through
their existing authority inputs.

Reconcile the legacy loose-root refusal with the current startup and
management recovery rules. The rework must preserve existing trust and give
the operator an accurate recovery path for loose or partial pairs, with
boot, validation and doctor using the same authority policy. The spec stays
in design until those contracts and their checks are resolved.

### Rework research checkpoint

Source read at `7eb71a4650`. No tests ran for this checkpoint.

| Surface | Observed behavior | Constraint for the rework |
|---------|-------------------|---------------------------|
| First pass | `internal/component/config/first_pass.go` `parseFirstPass` handles brace, set, and set-with-metadata input. `internal/component/config/yang_schema.go` `PluginOnlySchema` derives a partial schema from annotated roots. | `internal/component/config/yang/join.go` `refuseFirstPassAddition` refuses external additions anywhere under a first-pass root. Marking all of `pki` would also reserve unrelated PKI config from external additions. |
| External plugin trust | `cmd/ze/hub/main.go` `runYANGConfig` selects a root before the fork and retains it. `internal/component/plugin/process/process.go` `startChildCmd` hands the child that root's public certificate. | The root needed before Stage 1 and the root used for the accepted boot must agree. `internal/component/config/yang/publish.go` `swapModuleSet` refuses a different external module set after publication. |
| Downgrade recovery | `runYANGConfig` can invoke `internal/component/config/stamp.go` `RecoverConfig` after the fork. The helper can publish a compatible older config from store history. `recoverableLoadError` excludes custom validation refusals. | Once config selects a CA, the rollback can select a different root after a plugin received the original one. The design must account for trust before accepting a rollback. |
| Managed issuance | `cmd/ze/hub/managed_server.go` `startManagedServer` supplies a separate store loader. `internal/component/plugin/server/managed_serve.go` `managedCertificate` already accepts an injected `Authority` and gives a named certificate precedence. | Reuse the existing authority input and keep the named certificate precedence. |
| Stored root diagnosis | `internal/component/pki/doctor.go` `checkCARoot` uses `Exists` before config validation. `internal/component/config/storage/tree.go` `treeEncoding.has` returns false for open errors. `internal/component/pki/ca.go` `LoadOrGenerateRootFor` treats a partial pair or a read error as a refusal. | Distinguish absence from failed reads and give the operator a recovery path that preserves the surviving material. The [access-security doctor spec](../validation/spec-doctor-coverage-3-access-security.md) owns the runtime warning for the ephemeral root. |
| Legacy storage | `internal/core/resolve/resolve.go` `StorageFor` opens the owned live tree. `internal/component/config/storage/import.go` `ImportBlob`, `RestoreBlob`, and `buildStage` copy all keys from a ZeFS artifact. | Loose PEM halves need a recovery path of their own. A full restore would replace the whole tree. |

The [Ze always starts ruling](../../records/ruling-ze-always-starts.md) keeps
an unservable additional service down, requires its fix in the log and
`ze doctor`, and leaves the running config in place after a refused reload.
The rework must reconcile that ruling with the old unconditional refusal for
loose files in the working directory, including when an explicit or stored
source is valid, and with the CA dependency before Stage 1.

**Question raised at the checkpoint.** If the active config selects root A and a compatible
downgrade rollback selects root B after a plugin received root A, when may Ze
accept that rollback and change the trust anchor?

## Implementation Summary

### What Was Implemented

- The compiled first pass reads `pki local-ca` before external schema discovery. The full parse keeps ownership of validation and persistence. Plugin delivery uses the registered view that omits the signing subtree.
- Startup inspects and activates the selected CA once. The external plugin acceptor, unnamed managed listeners and public CA export use the retained issuer. The default stays in the owned ZeFS store, with the existing storeless stdin path.
- The protected directory reader classifies both halves before publication. Automatic first generation checks historical loose paths. An incomplete pair retains its surviving material.
- Downgrade admission compares public certificates before backup and promotion. A live config change compares its declaration with the accepted startup source before applying settings.
- Offline doctor checks the selected source as the caller. Runtime doctor and export answer from the accepted startup result.

### Bugs Found/Fixed

- `TestAPIBootWarnsExactlyWhenNoUsersAndNoToken` checks the boot warning and the absence of loose CA output from an isolated working directory. The 2026-09-03 journal row records its scoped pass.
- `TestReloadProjectsDaemonOnlyConfigFromPluginPayloads` checks the actual apply and compensation inputs for signing material and the canonical inputs for preservation.
- `TestDowngradeHistoryExhaustionReportsRecoveryChoice` checks that unusable history reports the recovery instruction through actual startup and leaves the managed config callback alone.
- `TestLocalCADirectoryProfileRefusalNamesSource` and `TestLocalCALeafFailureReportsVerificationReason` check that the source and failed listener verification survive the error boundaries.
- `TestLocalCAInlineNoticeOnlyOnAcceptedActivation` checks that the signing-key notice is visible with default logging and carries no PEM data.

### Documentation Updates

- `776822ac13` describes the scoped first pass in `docs/architecture/config/syntax.md`. `eae826bf9d` describes the provider and transaction views in `docs/architecture/config/transaction-protocol.md`, `docs/architecture/config/yang-config-design.md` and `docs/architecture/api/process-protocol.md`.
- `abd057761f` documents source selection and publication in `docs/architecture/pki/pki-store.md` and the configured issuer's subject and validity in `standards/rfc/short/rfc5280.md`.
- `8c3c0b6a04` documents startup and downgrade admission, reload refusal, CA export, listener selection, operator recovery and doctor reporting. The operator entry points are in `docs/guide/configuration.md` and `docs/guide/command-reference.md`. `6e19181b80` documents the absent-store doctor's warning.
- Closure documents the default inline activation warning, updates the owning PKI and ZeFS anchors and the local CA row in `docs/guide/status.md`, and refreshes the source declaration's Doc review. The derived `docs/features.md` has no tracked copy.
- `le doc check all` reported 35 drift issues in the shared checkout. Its output named no changed CA guide or architecture page as an issue. `le spec citation check` exited 0 with the citer changes in place.

### Deviations from Plan

- The planned `TestStartLocalCALegacyRecovery` is the functional case `test/plugin/pki-local-ca-legacy-recovery.ci`. It checks the direct process refusal, the untouched paths, the offline diagnostic and the original public certificate after recovery.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | The transaction test read the mock's configured input to assert that the accepted tree had been applied. | The mock records the accepted tree in its `SetConfigTree` and `ApplyConfigDiff` calls. | The transaction assertion saw the original tree after apply. | Read the actual calls during apply and compensation. |
| approach | The publication fixture used a temporary directory whose permissions vary by host. | The directory reader accepts only owner-controlled material. | The fixture refused before reaching partial-pair publication. | Create a private directory in the fixture and keep the unsafe-permissions check separate. |
| approach | The first SIGHUP fixture expected a config-sourced process value to change after a second load. | `ApplyEnvConfig` keeps a populated process value. The runner owns the PID marker used to send the signal. | The fixture reached both SIGHUP requests and the accepted request left the existing value in effect. | Leave the sentinel unset at boot. Assert that the refused request leaves it unset and the accepted request supplies the value. Keep the test daemon's normal shutdown path. |
| approach | The first inline scenario used a launcher built before the fixture acquired its PKI projection probe. | The executable must contain the probe for the external plugin to start and configure. | The daemon timed out waiting for the inline fixture to become ready. | Rebuild the task launcher, then verify the fixture's named public CA and the absence of the daemon-only block. |

## Implementation Audit

### Requirements from Task

| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Select an explicit directory or inline bundle, with persistent and ephemeral defaults. | Done | `internal/component/pki/local_ca_config.go` `ParseLocalCASource`, `internal/component/pki/local_ca_source.go` `LocalCASource.Inspect` and `LocalCAInspection.Activate` | Parsing and readiness inspection leave the source unchanged. |
| Select one authority before external discovery and retain it for managed TLS and export. | Done | `cmd/ze/hub/main.go` `runYANGConfig`, `internal/component/plugin/server/managed_serve.go` `managedCertificate`, `internal/component/pki/show.go` `handleShowPKILocalCAPEM` | Receipt of the certificate by the external child precedes its Stage 1 request. |
| Preserve trust when source selection fails or the daemon considers downgrade history. | Done | `cmd/ze/hub/local_ca.go` `recoverBootConfig` and `inspectRecoveryLocalCA`, `internal/component/config/stamp.go` `RecoverConfig` | Candidate admission precedes backup and promotion. |

### Acceptance Criteria

| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestLocalCADefaultPersistsAcrossWorkingDirectories` and `managed-hub-ca-trust.ci` | Verifies reopen and import against original DER, absence of loose files and successful TLS after restart. |
| AC-2 | Done | `TestLocalCAStorelessStartUsesNewIssuer` and `pki-ca-root-export.ci` | Independent storeless activations produce distinct process-lifetime issuers. The functional scenario reaches export from a daemon started on stdin. |
| AC-3 | Done | `TestLocalCADirectoryLifecycle` and `pki-local-ca-boot.ci` | Concurrent activation yields one pair with owner-only modes. Both listener handshakes verify on each start. |
| AC-4 | Done | `TestLocalCAPartialPublicationPreservesSurvivor`, `TestLocalCADirectoryRejectsUnsafeFiles` and `doctor-pki-ca-root-configured.ci` | Preserves the survivor and names the exact file to restore. Validates the same path locally. |
| AC-5 | Done | `TestInlineLocalCAConfigRoundTrip`, `TestLocalCASubtreeDoesNotReachPluginSections`, `TestReloadProjectsDaemonOnlyConfigFromPluginPayloads` and `pki-local-ca-inline.ci` | Checks masking and exact persistence, named entries, wildcard and ancestor views, exact-path omission, and no signing value in operation snapshots. The running daemon supplies real TLS and omits signing material from the external plugin configuration. |
| AC-6 | Done | `TestLocalCAExplicitSourceRequired`, `TestLocalCAValidationAgreesAcrossEntryPoints` and `pki-local-ca-validation.ci` | Required type, mutual exclusion and invalid material preserve source refusal and redact the input. |
| AC-7 | Done | `pki-local-ca-boot.ci`, `TestBootLocalCAOwnsPluginAndManagedTrust`, `TestManagedCertificateRepairMergesCandidate` and `TestJoinFirstPassNestedRefusesChange` | Verifies real TLS with the chosen root, external schema admission, and a named certificate bound during a local CA failure. |
| AC-8 | Done | `pki-local-ca-legacy-recovery.ci`, `TestLocalCALegacyUnsafeNames`, `TestLocalCASelectedSourceLifecycle` and `TestLocalCAStorelessStartUsesNewIssuer` | Checks name-only generation refusal, restoration of the known pair, and valid selected CA reuse. |
| AC-9 | Done | `TestDowngradeSkipsDifferentLocalCA` and `TestStartEvolvesARecoveredRollback` | Promotes the same-DER candidate and applies its environment. The boot producer sends the accepted selection to doctor and reload and retains the existing early issuer. |
| AC-10 | Done | `TestDowngradeCARejectionLeavesBootInputsUntouched`, `TestDowngradeHistoryExhaustionReportsRecoveryChoice` and `TestNewerStampWithEmptyLocalCARefusesBeforeFork` | Checks candidate, original pair and early-generation refusals, and allows generation after same-destination admission. |
| AC-11 | Done | `pki-local-ca-reload.ci`, `TestReloadRefusesLocalCAChangeBeforeApply`, `TestManagedColdStartWithBrokenAuthority`, `TestManagedCertificateRepairMergesCandidate` and `TestBootRejectsUnusableConfiguredLocalCA` | Checks reload guard, named listener preservation, unavailable unnamed listener, and required plugin refusal. |
| AC-12 | Done | `doctor-pki-ca-root-configured.ci`, `TestDoctorClassifiesInactiveAndExpiredLocalCA` and `TestLocalCAStartupFailureRetainsDiagnostic` | Checks offline UID and repair, retained runtime readiness and refusal, and no host readiness verdict for an alternate source. |
| AC-13 | Done | `TestAPIBootWarnsExactlyWhenNoUsersAndNoToken` and `pki-local-ca-legacy-recovery.ci` | Checks the expected warning and both absent loose paths. The owned journal row records the result. |
| AC-14 | Done | `TestConfiguredLocalCAIssuerProfile`, `TestConfiguredLocalCAIssuerName`, `TestInlineLocalCAConfigRoundTrip` and `TestBootRejectsUnusableConfiguredLocalCA` | Checks signing usage, validity, extensions and TLS certificate constraints. The real handshake verifies an issuer with a distinct full DN. |

### Tests from TDD Plan

| Test | Status | Location | Notes |
|------|--------|----------|-------|
| PKI source, publication and profile | Done | `internal/component/pki/local_ca_test.go`, `internal/component/pki/local_ca_directory_test.go` | All three named TDD tests exist. Separate table cases cover directory modes, malformed source input, default persistence and inline formats. |
| First-pass and validation agreement | Done | `internal/component/config/first_pass_test.go`, `internal/component/config/yang/join_first_pass_test.go`, `internal/component/pki/doctor_test.go` | Both named tests exist. Projection and real CLI tests cover the complementary configuration paths. |
| Recovery and reload | Done | `cmd/ze/hub/local_ca_test.go` | All three named TDD tests exist. The test for exhausted history reaches the actual startup error boundary. |
| Legacy boot recovery | Changed | `test/plugin/pki-local-ca-legacy-recovery.ci` | Replaces the planned Go test name with an executable startup and repair scenario. |
| Other functional paths | Done | `test/plugin/pki-local-ca-boot.ci`, `test/parse/pki-local-ca-validation.ci`, `test/ui/doctor-pki-ca-root-configured.ci` | These cover the listener trust chain, safe validation error and separation of offline readiness from active state. Closure added live inline trust and SIGHUP cases to check the default notice, key confinement and unchanged running state after refusal. |

### Files from Plan

| File | Status | Notes |
|------|--------|-------|
| `internal/component/pki`, `internal/component/config` | Done | Source validation, inspection, compiled projection, secret view, recovery and doctor. |
| `internal/component/plugin/manager`, `internal/component/plugin/server`, `cmd/ze/hub` | Done | Issuer inputs, early TLS, restricted plugin operations, failure record and live selection guard. |
| `internal/component/plugin/doctor/check_lifecycle_local.go` | Done | The existing last-stop reader renders the new dependency refusal written for offline doctor. |
| `test/plugin`, `test/parse`, `test/ui`, `test/reload`, `internal/test/fixture/pki_local_ca_tls.go` | Done | Public boot, validation, doctor and reload scenarios and the TLS probe they drive. |

### Audit Summary

- **Total items:** 26 grouped entries.
- **Done:** 25.
- **Partial:** 0.
- **Skipped:** 0.
- **Changed:** 1 test moved to the functional runner.

## Goal Validation

| Goal | Evidence type | Concrete evidence |
|------|---------------|-------------------|
| Select an explicit local CA and keep the default storage and stdin behavior. | Functional and scoped PKI tests | `pki-local-ca-boot.ci` starts twice and compares the certificates. `pki-local-ca-inline.ci` checks both set formats then starts from brace form. `TestLocalCADefaultPersistsAcrossWorkingDirectories` checks reopen and import, and `TestLocalCAStorelessStartUsesNewIssuer` checks separate ephemeral roots. |
| Use the same CA across external plugin startup, unnamed managed TLS and export. | Functional TLS | `pki-local-ca-boot.ci` verifies both listeners against the exported CA using a TLS 1.3 client. The external schema is active and the public root survives restart. |
| Protect existing trust through refusal and recovery. | Functional refusal and scoped recovery tests | `pki-local-ca-legacy-recovery.ci` proves no fork or CA write on refusal, then compares the export with the surviving certificate after repair. `pki-local-ca-reload.ci` compares running configuration, environment and CA after both SIGHUP outcomes. `TestDowngradeSkipsDifferentLocalCA` checks same-DER admission. `TestDowngradeCARejectionLeavesBootInputsUntouched` compares the active file, history and surviving CA. |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None | | |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/fixit-ca-root-location-01a23c1a-11f3-7b00-bf6c-c0f36991f677.md` |
| `./le spec review check` | CLEAN. The native check matched the content hash and mode for all 90 reviewable files. |
| Rounds | 5. The final round had 0 BLOCKER and 0 ISSUE. |
| Reviewer lenses used | Entry points and test proof, trust and secret boundaries, source safety and design alignment. |

### Findings fixed

| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | ISSUE | Exhausted history without a parsed candidate fell through to ordinary config refusal and could invoke the managed cache callback. | `cmd/ze/hub/local_ca.go` `recoverBootConfig` | Return a typed recovery refusal with the operator's recovery choices. Exercise the actual startup path with empty and schema-invalid history and the ordinary refusal control. |
| 2 | ISSUE | Inline source activation omitted the single recoverability notice. Logging the first repair at Info still hid it at the default log level. | `internal/component/pki/local_ca_observation.go` `PublishLocalCAObservation` | Report once at Warn after selecting the usable inline authority. Verify under default logging. |
| 3 | ISSUE | A directory profile refusal omitted the source path, and doctor lost the public leaf-verification cause from typed errors. | `internal/component/pki/local_ca_directory_unix.go` `readLocalCADirectory`, `internal/component/pki/doctor.go` `localCAFailure` | Keep the directory profile's type and source. Copy the typed public verifier cause into the diagnostic. |
| 4 | ISSUE | The old daemon CA constructor exports were reachable only from tests and published before selection. Absence was implicit in two pair readers. | `internal/component/pki/ca.go` and `internal/component/pki/local_ca_source.go` | Keep the daemon constructors private and publish only through the retained root. Distinguish pair absence explicitly from read and validation failures. Preserve the appliance entry point and existing tagged assertion. |
| 5 | ISSUE | The guide and storage anchors still described only the retired constructor, and the feature's Doc review dated from before the change. | `docs/guide/status.md`, `docs/architecture/zefs-format.md`, `docs/architecture/pki/pki-store.md`, `features/pki-certificate-store.md` | Point the guides and architecture to current producers and verify the canonical feature declaration through the native feature report. |
| 6 | BLOCKER | The tests did not exercise a real inline daemon start with the default notice and a consuming external plugin. | `cmd/ze/hub/main.go` `runYANGConfig` and `internal/component/config/plugin_verify.go` `BuildPluginConfigSections` | `test/plugin/pki-local-ca-inline.ci` checks both TLS listeners, the external plugin's named CA and omission of the signing block, the masked running config, and one startup notice. |
| 7 | BLOCKER | The reload unit called the loader directly, leaving the real SIGHUP refusal and retained runtime state untested. | `cmd/ze/hub/main_reload.go` `handleSIGHUPReload` and `parseReloadConfigText` | `test/reload/pki-local-ca-reload.ci` checks completed failed and applied signal reloads through the live daemon. |
| 8 | ISSUE | Recovery used a pair of nils for a startup that never attempts recovery. Lint also found a context-free TLS test dial, a string conversion for byte comparison and a fixture parameter every caller passed as nil. | `cmd/ze/hub/local_ca.go` `recoverBootConfig` and `cmd/ze/hub/local_ca_test.go` | Keep recovery eligibility at `runYANGConfig`, and use direct byte comparison, a context-aware TLS dial and the actual fixture inputs. The tagged reload test bodies retain their assertions. |
| 9 | ISSUE | Commit preflight refused both reuse branches because each tested the negation of an absence flag before returning its root. | `internal/component/pki/ca.go` `loadOrGenerateStoredLocalCA` and `internal/component/pki/local_ca_directory_unix.go` `activateLocalCADirectory` | Return positive presence only for a complete, verified pair and check it after the error. Both absent names still permit guarded first generation. Partial and unreadable pairs still refuse it. |

## Pre-Commit Verification

The closure draft and stress runs used the current main checkout for all CA
files. To isolate the concurrent reactor edits, they substituted the corresponding
`ab179d630c` content of `peer.go`, `peer_forward_facts.go`,
`peer_static_wire.go`, `policy_final_kinds.go` and `reactor_readvertise_test.go`
under `internal/component/bgp/reactor/`, and excluded the untracked
`reactor_readvertise.go` in that directory. The five substituted file hashes
matched that commit. The overlay left the working files in place.

Both closure functional drafts passed and each produced 80 named PASS results
under `any-failure iterations 80 parallel 4 burners 2`. The stress runner
reported no reproduction. The promoted files retained the tested SHA-256 values:

- `test/plugin/pki-local-ca-inline.ci` `cf7163c97f80d30ad4693b5c0a9dd558be5123ba14cf82c486e17f6d286508a3`
- `test/reload/pki-local-ca-reload.ci` `0c5dd9c36eecb7a98b52adb012a4dfdeaf13e48847e24db5378335de6db66352`

The promoted cases passed in the normal working tree with no Go overlay.
`pki-local-ca-inline` passed as plugin test 1006. `pki-local-ca-reload`
passed as reload test 111.

The final named unit run passed in `cmd/ze`, `cmd/ze/hub`,
`internal/appliance` and `internal/test/fixture` with no Go overlay.
It included downgrade exhaustion and trust continuity, the reload guard,
both tagged RFC 7950 reload cases, and the affected boot, managed and
appliance fixtures. The prior scoped run passed in PKI, SDK, managed client,
plugin, IPC and init. That run included the default notice, both default
source paths, certificate-only export and the TLS client trust controls.
The named hub run passed again after moving recovery eligibility to the
caller and simplifying the reload test fixture. Both tagged reload cases ran.

The repository and test-relaxation scans reported no findings in the CA change.
The broader hub sweep reported missing runc symbols, an unavailable Darwin
interface backend, and the non-Linux `writeResolvFile` stub. The scoped package
and functional evidence covers the CA paths.
The final scoped hub lint removed all five CA findings. It still reported
22 unrelated issues in each of the host, Linux integration, capability and
appliance passes, and 21 in compile-out.
After the pair readers switched to positive presence, the named PKI,
appliance and hub tests passed. The PKI lint reported zero findings for
host and Linux integration. `le arch refuse-by-default check` inspected 79
Go files and refused none.

`le rfc update` regenerated the local RFC indexes from 236 shards.
`le rfc check` exited 1 on corpus findings outside the CA changes. It
reported no fault for RFC7950-8.1-2 or any RFC 5280 row. The two stale
RFC 7950 audit verdicts concern `sectionErrors` in the CLI validator and
`compileFiles` and `CheckDaemonYANGInputs` in the glue tool.

### Files Exist

| File | Exists | Evidence |
|------|--------|----------|
| `cmd/ze/hub/local_ca.go`, `cmd/ze/hub/local_ca_test.go` | Yes | `ls -l` showed 7,407 and 15,261 bytes. |
| `internal/component/config/plugin_config_view.go`, `internal/component/config/target_validators.go` | Yes | `ls -l` showed 3,823 and 2,575 bytes. |
| `internal/component/pki/local_ca_config.go`, `local_ca_source.go`, `local_ca_issuer.go`, `local_ca_validation.go`, `local_ca_observation.go` under the same package | Yes | `ls -l` found all five source, verifier and observation files. |
| `internal/component/pki/local_ca_directory_unix.go`, `local_ca_directory_other.go`, `local_ca_legacy_unix.go` under the same package | Yes | `ls -l` found the Unix reader and writer, the unsupported-platform stub and the legacy name guard. |
| `internal/component/pki/register_local_ca_validation.go`, `register_local_ca_projection.go` under the same package | Yes | `ls -l` showed the two registrations at 537 and 358 bytes. |
| `internal/component/pki/local_ca_test.go`, `local_ca_directory_test.go`, `local_ca_projection_test.go` under the same package | Yes | `ls -l` found the source, publication and plugin tests. |
| `internal/component/plugin/server/reload_plugin_projection_test.go`, `internal/test/fixture/pki_local_ca_tls.go` | Yes | `ls -l` showed 3,607 and 3,510 bytes. |
| `test/parse/pki-local-ca-validation.ci`, `test/plugin/pki-local-ca-boot.ci`, `test/plugin/pki-local-ca-legacy-recovery.ci`, `test/ui/doctor-pki-ca-root-configured.ci` | Yes | `ls -l` showed 2,312, 2,814, 3,579 and 3,825 bytes. |
| `test/plugin/pki-local-ca-inline.ci`, `test/reload/pki-local-ca-reload.ci` | Yes | `ls -l` showed 5,115 and 4,407 bytes. Both SHA-256 values match the stress inputs. |

### AC Verified

| AC ID | Claim | Fresh evidence |
|-------|-------|----------------|
| AC-1 | The stored pair survives a working-directory change and import. | The source reads `zefs.KeyCACert` and `zefs.KeyCAKey` through the borrowed store. `TestLocalCADefaultPersistsAcrossWorkingDirectories` compares DER and completes a TLS handshake after reopening and importing. |
| AC-2 | Storeless stdin uses a distinct ephemeral issuer per start. | `run` refuses storage errors except `ErrNoStore` on stdin. The ephemeral branch of `LocalCAInspection.Activate` logs the changed lifetime and `TestLocalCAStorelessStartUsesNewIssuer` compares successive DER values. |
| AC-3 | Directory startup safely creates and reuses the pair. | `activateLocalCADirectory` holds the exclusive directory lock, stages and syncs each file and publishes with `zefs.RenameNoReplace`. The live boot scenario compares both exports. |
| AC-4 | Read failures preserve material and explain the remedy. | `readLocalCAPair` checks both read outcomes before classifying absence. `doctor-pki-ca-root-configured.ci` compares the surviving file and proves local validation names the missing key. |
| AC-5 | Inline signing material stays out of plugin delivery and display. | `ExtractConfigSubtree` and `DiffConfigViews` omit the registered subtree. `operationPlan.decomposeRoots` reaches that extractor through `marshalOperationRoot`. The inline boot case checks the external plugin callback and the masked running config. The transaction case covers verify, apply, operation and compensation views. |
| AC-6 | A malformed explicit source is refused. | `validateLocalCASource` registers as an unscoped tree validator. `loadConfig` refuses it at startup and the parse scenario checks three malformed forms with a redaction sentinel. |
| AC-7 | The selected issuer supplies external and managed TLS. | `startChildCmd` passes the acceptor's public PEM. `managedCertificate` resolves a named certificate first or calls `NewServingLeaf` with the injected authority. The boot case asserts a working external schema before checking both TLS sockets. |
| AC-8 | Retired names stop first generation without mutation. | `CheckLegacyLocalCA` reads historical names with `Fstatat` and no-follow flags. The legacy scenario checks the refused child exits before the configured directory or plugin marker exists. |
| AC-9 | A historical file can change the source path while preserving the CA. | `inspectRecoveryLocalCA` compares DER and `RecoverConfig` writes the backup only after admission. The accepted `recovered.source` feeds `PublishLocalCAObservation` and `diskConfigLoaders`. |
| AC-10 | Exhausted history and early empty trust refuse. | `localCAForEarlyPlugins` rejects the newer-stamped empty pair before `PrepareDeclaredTransport`. `TestDowngradeHistoryExhaustionReportsRecoveryChoice` checks file, history, environment, callback and last-stop against the real startup path. |
| AC-11 | Live source changes are refused before settings change. | `parseReloadConfigText` calls `refuseLocalCAReload` before `LoadReloadConfig`. The live reload case verifies the failed SIGHUP leaves the sentinel unset and the accepted same-source SIGHUP applies it. Both return the original root. |
| AC-12 | Online doctor uses boot evidence. | `checkCARoot` returns before host inspection when the daemon has an observation. The UI scenario moves the accepted key away, then checks SSH doctor still shows the active source and marks a different directory unverified. |
| AC-13 | API startup warning remains and the fixture produces no loose CA. | `TestAPIBootWarnsExactlyWhenNoUsersAndNoToken` changes to a temporary working directory and checks the expected warning and both old paths. |
| AC-14 | The authority and each explicit TLS leaf meet their profiles. | `checkLocalCAProfile` guards signing eligibility. `Root.verifyLocalCALeaf` verifies server use and host identities. The profile, same-DN and extra-DN tests exercise both refusal and verified TLS. |

### Wiring Verified

| Entry point | Functional or wiring test | Verified |
|-------------|---------------------------|----------|
| `ze start` with configured issuer | `test/plugin/pki-local-ca-boot.ci`, `test/plugin/pki-local-ca-legacy-recovery.ci` and `TestBootRejectsUnusableConfiguredLocalCA` | The named scenarios start real daemons, verify external config and compare the installed public issuer. The unit checks that an unusable early issuer cannot start the transport. |
| First pass and full parse | `test/parse/pki-local-ca-validation.ci` and `TestFirstPassKeepsPKISiblingAugment` | The CLI check selects each format. The first-pass case retains the known subtree and joins a separate PKI sibling. |
| Store import and directory creation | `test/plugin/pki-local-ca-boot.ci`, `TestLocalCADefaultPersistsAcrossWorkingDirectories` and `TestLocalCAPartialPublicationPreservesSurvivor` | Deferred directory creation appears on live boot. Tests compare the imported pair and the preserved half after interrupted publication. |
| Downgrade startup | `TestStartEvolvesARecoveredRollback`, `TestDowngradeSkipsDifferentLocalCA`, `TestDowngradeCARejectionLeavesBootInputsUntouched` and `TestDowngradeHistoryExhaustionReportsRecoveryChoice` | The hub enters recovery in real startup. The focused tests verify same-DER admission and protect rejected state. |
| Commit and reload | `test/reload/pki-local-ca-reload.ci`, `TestReloadRefusesLocalCAChangeBeforeApply` and `test/managed/fleet-reload-certificate-rotated.ci` | The live test waits for each SIGHUP's completed reload record and reads the running state. The managed control changes a named listener certificate through its existing live route. |
| Doctor and certificate export | `test/ui/doctor-pki-ca-root-configured.ci` and `test/plugin/pki-ca-root-export.ci` | Offline and SSH doctor exercise distinct readiness paths. The plugin receives certificate-only export through the command RPC. |

### Assumptions Resolved

| ID | Final status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestJoinFirstPassNestedAllowsSibling` joins an external PKI sibling. `TestJoinFirstPassNestedRefusesChange` refuses augment and deviation of the reserved subtree. |
| A-2 | confirmed | `TestLocalCAValidationAgreesAcrossEntryPoints` contrasts the UID-scoped local refusal with the daemon's unverified alternate location. `doctor-pki-ca-root-configured.ci` checks the UID label and active snapshot through CLI and SSH. |
| A-3 | confirmed | `TestLocalCALegacyUnsafeNames` covers inconclusive historical names. `pki-local-ca-legacy-recovery.ci` checks a real retired path before generation and verifies the original trust after repair. |

### Documentation Verified

| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Feature level | `features/pki-certificate-store.md`, `le feature report feature pki-certificate-store` | Experimental. The report has no Doc review refusals. |
| Operator source, restart and recovery syntax | `docs/guide/configuration.md`, `docs/guide/command-reference.md`, `docs/architecture/config/syntax.md` | `ParseLocalCASource`, `refuseLocalCAReload` and `handleShowPKILocalCAPEM` agree with the examples and commands. |
| Process startup, TLS, managed, storage and doctor | `docs/architecture/hub-architecture.md`, `docs/architecture/pki/pki-store.md`, `docs/architecture/pki/tls-listeners.md`, `docs/architecture/fleet-config.md`, `docs/architecture/storage-backends.md`, `docs/architecture/doctor-and-health-checks.md` | `runYANGConfig`, `managedCertificate`, `LocalCAInspection.Activate` and `checkRuntimeCARoot` select and report the retained source. |
| PKI source boundaries and API | `docs/architecture/api/process-protocol.md`, `docs/architecture/config/transaction-protocol.md` | `startChildCmd` still sends public PEM in the same environment field. `ExtractConfigSubtree` keeps the existing config section envelope. |
| Certificate requirements | `standards/rfc/short/rfc5280.md` | `Root.IssueLeafFor` compares the selected issuer DN and clamps the issued leaf's expiry. The generated CA retains its existing profile and tagged proofs. |
| YANG running configuration proof | `standards/rfc/audit/rfc7950/RFC7950-8.1-2.json` | The untagged `reloadThroughDisk` helper changed to use the live CA-aware loader. Guarded reseal advanced the two enclosing file hashes to `c33b595396989765` after the final fixture change. The five tagged unit and requirement fingerprints stayed the same. |
| No SDK, wire, route metadata or metric changes | The spec commits contain no files under `pkg/plugin`, the wire reference or route metadata. The changed Go introduces no metric registrations. | Existing ABI and wire consumers retain their shapes. |
| Source discovery and citations | `ai/INDEX.md`, `plan/post-release/engineering/spec-test-sandbox.md`, `plan/records/release-user-defects-by-impact.md` | The live reference points to its owning page. The dated snapshot retains the historical spec stem without linking to the file removed by closure. |
