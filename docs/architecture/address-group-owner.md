# The Address-Group Owner Plugin

The `address-group` plugin (`internal/plugins/addressgroup/`) owns Ze's live
`policy address-group` member sources (`url`, `dns`, and `country`). It
downloads prefix lists over HTTP or HTTPS, resolves DNS names through the hub
resolver (`resolve:dns`), and reads the five Regional Internet Registry (RIR)
delegated-extended statistics files. It persists raw datasets, pointers, DNS
answers, chunked RIR files, and bounded change history in the managed store.
Then it announces each change on `address-group:dataset-stored`.

Consumers (`internal/component/firewall`, and any future consumer whose leaf
declares `ze:sourced-address-group-reader`) never fetch: they read the stored
dataset through `internal/core/policygroup` under a read-only state grant and
pull on each notice. Both sides work identically in-process and forked, and
consumers keep enforcing the last good stored copy while the owner is stopped.

<!-- source: internal/plugins/addressgroup/register.go -- init -->
<!-- source: internal/plugins/addressgroup/config.go -- parseOwnerConfig, countrySourceIdentity, resolveRIRSources, parseOneRIRSourceEntry -->
<!-- source: internal/plugins/addressgroup/iso3166.go -- iso3166Entries, validateCountryCodes, validateRIRImportFilename, validateCountryAddressGroupEntry, validateRIRDelegationSourceEntry -->
<!-- source: internal/plugins/addressgroup/rir_parse.go -- parseRIRDelegatedFile, parseRIRDataRow, isToleratedRIRCountryField, ipv4RangeToPrefixes, coalescePrefixes, parseCompanionMD5 -->
<!-- source: internal/plugins/addressgroup/rir_fetch.go -- fetchRIRSource, fetchRIRHTTP, fetchRIRLocal, readRootRegularFile -->
<!-- source: internal/plugins/addressgroup/rir_store.go -- rirStore, loadAll, reconcileRegistry, gcRegistryChunks, storeFile, gcUnusedAll, allReady, mergeCountries, showRows, findings, syncIssues -->
<!-- source: internal/plugins/addressgroup/owner.go -- owner, run, refreshRIRRegistry, rebuildCountryGroup, refreshCountryGroupNow -->
<!-- source: internal/plugins/addressgroup/fetch.go -- fetchURL, listServerTLS -->
<!-- source: internal/plugins/addressgroup/parse_list.go -- parseAddressList -->
<!-- source: internal/plugins/addressgroup/dns_cache.go -- dnsStore -->
<!-- source: internal/plugins/addressgroup/dns_schedule.go -- dnsSchedule -->
<!-- source: internal/plugins/addressgroup/command.go -- handleCommand, showGroupRow, showRIRRow -->
<!-- source: internal/plugins/addressgroup/completion.go -- completeGroupName -->
<!-- source: internal/plugins/addressgroup/enrich.go -- enrichShow -->
<!-- source: internal/plugins/addressgroup/changelog.go -- historyStore -->
<!-- source: internal/plugins/addressgroup/doctor.go -- answerDoctorCheck, evaluateStoredRIRDiagnostics -->
<!-- source: internal/plugins/addressgroup/metrics.go -- setMetricsRegistry -->
<!-- source: internal/plugins/addressgroup/live_restore.go -- registerRestore -->
<!-- source: internal/plugins/addressgroup/restore_inputs.go -- selectAddressGroupRestoreInputs, prepareRestoreAddressGroupInputs -->
<!-- source: internal/plugins/addressgroup/yang/ -- address-group YANG schemas -->
<!-- source: internal/plugins/addressgroup/yang/doc.go -- package yang -->
<!-- source: internal/plugins/addressgroup/yang/ze-address-group-conf.yang -- policy address-group country/url/dns, system address-group, and system rir delegation-source file/verify-md5 -->
<!-- source: internal/plugins/addressgroup/yang/ze-address-group-cmd.yang -- show/update/clear policy address-group -->

## Placement, process boundary, and autoload

`address-group` is an edge plugin under `internal/plugins/addressgroup/`:
nothing imports it, and it imports no firewall package. Running as its own
process isolates attacker-influenced HTTP and DNS parsers so a panic costs one
refresh cycle rather than the daemon, while `FailureRestart` restarts the
plugin with its stored datasets intact.

`policy` retains sole ownership of `policy/address-group` (including static
`cidr` and placeholder groups). `address-group` owns `system/address-group` and
reads `policy` and `system/rir` through `ConfigReads`. It attaches
`registry.ConfigNeed` presence rules (`registry.AnyValue`) for
`policy/address-group/*/url`, `policy/address-group/*/dns`, and
`policy/address-group/*/country`. A `cidr`-only configuration never auto-loads
`address-group`. Any `url`, `dns`, or `country` group starts it even with no
`firewall {}` or `system address-group` block.

### Core-leaf extra-config-read seam (`policygroup`)

The firewall component never reads `system/rir` directly and holds no
`country`-specific code, and `internal/core/policygroup` remains a pure core
leaf with zero `internal/component/*` imports. Instead, `policygroup` exposes
`RegisterExtraConfigRead(root string) []string` and
`RegisterExtraConfigReader(plugin string) []string`. Each returns the other side
already registered, so a pair of a reader and a root is returned once, to
whichever registers second, and package `init()` order never matters. The caller
adds the read itself, in its own `init()`: the plugin registry seals when main
starts, and `./le plugin registration-sites check` refuses a registration made
from a callback. The seam also has
`ExtraConfigReads() []string`, and `RegisterSourceWithSectionsIdentity` /
`SourceIdentityFromNodeWithSections(name, group, extraSections)`:

- In `internal/plugins/addressgroup/register.go`, `init()` registers `country`
  with `countrySourceIdentity`, calls
  `policygroup.RegisterExtraConfigRead("system/rir")`, and adds `system/rir` to
  each reader it returns with `registry.AddConfigRead` and
  `storage.AddRestoreInputSelectorRoot`. It names no reader.
- In `internal/component/firewall/register.go`, `init()` calls
  `policygroup.RegisterExtraConfigReader(ConfigRoot)` after
  `registry.Register(reg)` and adds each root it returns the same way.
- `RestoreConfigRoots()` (`internal/component/firewall/producer_verify.go`)
  appends `policygroup.ExtraConfigReads()`, and the firewall passes its
  delivered `ExtraSections` into `policygroup.SourceIdentityFromNodeWithSections`
  on verify, startup, reload, and restore.

As a result, a mirror-only edit under `system rir delegation-source` delivers
the updated `system/rir` section to the firewall. It changes the candidate
`SourceIdentity` generically, and `firewall` never names `country` or
`system/rir`.

## One resolver, reached over RPC

The owner never builds its own DNS resolver and never reads `/etc/resolv.conf`
or calls `net.DefaultResolver`. Both the `dns` member source and the `url`
fetcher's custom HTTP `DialContext` resolve non-IP hostnames exclusively
through the hub's `resolve:dns` RPC (`MethodResolveDNS` in `pkg/plugin/rpc`,
dispatched by `opResolveDNS` in `internal/component/plugin/server/dispatch_resolve.go`,
wired to the hub's shared resolver in `cmd/ze/hub/main_system.go`).

`ResolveWithTTLWithin` (`internal/component/resolve/dns/resolver.go`) returns a typed
`dns.Status` alongside records and TTL (zero value `StatusUnspecified` on
error, `Authoritative` distinguishing name-level answers from server errors) so
a DNS outage never empties a live firewall rule.
<!-- source: pkg/plugin/rpc/types.go -- MethodResolveDNS -->
<!-- source: internal/core/network/lookup.go -- RegisterDNSClient, CurrentDNSClient -->
<!-- source: pkg/plugin/sdk/sdk_engine.go -- Plugin.ResolveDNS -->
<!-- source: internal/component/plugin/server/dispatch_resolve.go -- opResolveDNS -->
<!-- source: cmd/ze/hub/main_system.go -- registerPluginDNSResolver -->
<!-- source: internal/component/resolve/dns/resolver.go -- ResolveWithTTLWithin, Status -->

## Member sources

- **`url`:** Fetches plain address/prefix lists over HTTP or HTTPS without a
  scheme warning or opt-in (refusing other schemes, userinfo, redirects,
  environment proxies, unexpected `Content-Encoding`, and bodies reaching the
  64 MiB decompressed cap). Requires an explicit `source-address` (`<ip | auto>`,
  registered via `config.RegisterSourceAddress` as a closed leaf on
  `policy/address-group[*]/source-address` with `networkinstance.InterfaceUse`).
  Validate, commit, and reload refuse a missing, unspecified (`0.0.0.0`, `::`,
  `::0`, `::ffff:0:0`), `listener`, or family-mismatched source. At `ze start`,
  the group stays defined with any stored dataset still enforced, no download is
  scheduled or run, and the log and `ze doctor` report
  `doctor-service-not-started` with `set policy address-group <name> source-address auto`.
  Uses a custom `DialContext` backed by `network.RealDialer.SetSourceAddress`
  (one pooled `http.Transport` per concrete source address) that dials IP
  literals directly and resolves non-IP hostnames exclusively through the hub's
  `resolve:dns` RPC for the source's address family while preserving HTTP `Host`
  and TLS `ServerName`. An HTTPS
  server is verified against the system roots and the RFC 5280 path rules
  (`listServerTLS`, `docs/architecture/pki/pki-store.md`, "Certification path
  rules"). Sends
  stored `ETag` in `If-None-Match` and stored `Last-Modified` in
  `If-Modified-Since` (RFC 9110 §13.1.2, RFC 9111 §4.3.1, §4.3.4); a mismatched
  304 preserves the stored copy, records `revalidate-mismatch`, and runs one
  immediate unconditional GET. Skips blank/`#` lines, parses the first field
  before whitespace or `;`, counts invalid lines, refuses 0 usable members
  (`failed-empty`) and >500,000 raw prefixes per family (`failed-oversize`).
- **`dns`:** Carries the full DNS-sourcing behavior under `policy address-group`:
  each `(group, name, family)` tuple (`dnsNameKey`) keeps its own TTL-driven
  schedule with `ttl-floor` (1..86400s, default 60s, capped at 24h) and up to
  64 addresses per name and family. One schedule worker sleeps until the
  earliest-due unit and starts only from `OnStarted` (never `OnConfigure`,
  because `resolve:dns` and state RPCs are not configure-safe). Every
  authoritative answer writes its entry to renew `expires-at` (up to 1,440
  in-place writes/day per family at the 60s floor) while keeping `resolved-at`
  stable on confirming answers; first answers (including NOERROR-empty) and
  failing-state flips write once. Authoritative NXDOMAIN empties only that
  name; SERVFAIL, REFUSED, and transport failures keep the last good answer.
  On restart, `schedule.reset` asks upstream only for entries whose stored
  `expires-at` has passed (or is missing/unreadable). `enforceableLocked`
  publishes a complete negative answer as an empty raw dataset with an empty
  raw family bitmap so `invert yes` remains nobody.
- **`country`:** Reads the five RIR delegated-extended statistics files
  (`afrinic`, `apnic`, `arin`, `lacnic`, `ripencc`) on a shared schedule.
  `system address-group country-refresh-interval` (default `86400` s) sets the
  refresh period, and failed registries retry with exponential backoff from
  `system address-group retry-interval`. It has no built-in registry URLs:
  every registry must be written explicitly under `system rir delegation-source`
  as either `url` + `source-address` (outbound HTTP bound through
  `network.RealDialer` and validated by `config.ValidateFetchURL`, logged via
  `redact.URL`) or local `file` (which contacts nobody and takes no
  `source-address`). Suggested official URLs live in one declaration
  (`irr.KnownRIRDelegationSources()`, `irr.RegistryTokens()`). A candidate
  verifier (`verifyCountryGroupsHaveAllRIRSources`, registered via
  `config.RegisterCandidateVerifier`) refuses validate, commit, reload, and
  restore when any active `country` group lacks an active entry (or a usable
  `source-address` on a `url` entry) for any of the five registries, naming
  only the missing registries and their `set system rir delegation-source`
  lines.

  At `ze start` (where candidate verifiers do not run), a `country` group with
  missing registries stays defined rather than being pruned, logs an error
  under `code=config-plugin-verify` with the missing registry lines, never
  suggests `update policy address-group` in doctor findings while any registry
  is unwritten, and reports `source: ""` for each unwritten registry in
  `show policy address-group`. `countrySourceIdentity` returns a non-error
  partial `policygroup.SourceIdentity` (non-nil `Partial *PartialSource`,
  carrying the base country key, written sub-source digests, and missing
  sub-source names). Every
  reader — firewall verify/startup/restore and the address-group owner — asks
  the single shared decision function `policygroup.PointerMatchesSource`
  (through `ReadPointerForSourceMode` / `ReadGroupMode`): strict modes
  (commit, reload, restore) refuse partial sources, while `MatchModeStart`
  keeps a stored list when zero registries are written (matching group, kind,
  and country codes) or when some registries are written and every written
  registry's digest matches `Pointer.SubSourceDigests`. For legacy lists stored
  before per-registry digests existed, `backfillCountryPointerDigests` reads
  the five stored `rirManifest` records at start and, when all five exist and
  none has `FetchedAt` after `Pointer.ValidatedAt`, fills `SubSourceDigests`,
  persists, and emits a notice so the firewall enforces the list. A cleared
  country group stays cleared and `paused` across refused `update` commands and
  across a commit that writes the five registries for the first time
  (`shouldReleasePauseOnSourceChange`); only a non-refused `update` or a commit
  changing country codes or an already-written registry releases the pause.
  `ze-address-group-conf.yang` augments `system rir delegation-source` with
  optional `file` (mutually exclusive with `url`) and
  `verify-md5` (default `true`). Local `file` imports accept one clean relative
  filename (`validateRIRImportFilename`, 1..255 bytes, no separators, `..`,
  leading `.`, or control characters). `fetchRIRLocal` opens it inside
  `<config-dir>/rir-import/` through `os.Root` with `O_NOFOLLOW`, requires a
  regular file, and caps reads at 64 MiB + 1 byte (4 KiB + 1 byte for companion
  `.md5`, accepting BSD and GNU/ARIN syntaxes).

  `parseRIRDelegatedFile` validates version `2` and `2.3` headers and checks
  `asn`, `ipv4`, and `ipv6` summary totals across all rows. It tolerates and
  counts `EU`, `AP`, `UK`, and blank `cc` rows (`available` and `reserved`) and
  skips them for all ISO country buckets. It decomposes non-power-of-two IPv4
  counts into exact minimal CIDR covers (`ipv4RangeToPrefixes`, refusing uint32
  overflow) and validates IPv6 prefix lengths (`0..128`, host bits masked).
  Operator config (`validateCountryCodes`) admits only the 249 assigned
  uppercase ISO 3166-1 alpha-2 codes and refuses `EU`, `AP`, `UK` (suggesting
  `GB`), lowercase, duplicates, and unknown codes. Once all five registries hold
  valid data matching configured sources (`allReady`), `mergeCountries` merges
  ranges into sorted raw prefixes (`<= 500,000` per family). Zero records across
  both families refuses publication even under `invert yes`. The owner stores
  raw prefixes and the raw family bitmap so the firewall lowers `invert yes` at
  the half-open interval level (`<= N+1` intervals).

## Stored keys, notice, and clear barrier

| Key or event | Writer | Reader | Holds |
|--------------|--------|--------|-------|
| `meta/address-group/data/{group}/{digest}` | `address-group` | `firewall`, `address-group`, doctor, restore | Raw (uninverted) IPv4/IPv6 prefix dataset + raw family bitmap, SHA-256 digest checked (`zefs.DatasetValueMax`) |
| `meta/address-group/set/{group}` | `address-group` | `firewall`, `address-group`, doctor, restore | JSON pointer carrying source identity, digest, generation, HTTP validators, times, outcome, and durable clear tombstone (`Removed`) |
| `meta/address-group/generation` | `address-group` | `firewall` | Monotonic 4-byte counter raised on every pointer write or clear |
| `meta/address-group/dns/{group}/{name}/{family}` | `address-group` | `address-group`, doctor, restore | Last-good per-name/family DNS answer and `expires-at` |
| `meta/address-group/history/{group}` | `address-group` | `address-group` (`show \| get history`) | Bounded JSONL membership change log (`zefs.AddressGroupHistoryValueMax`, 64 KiB, separate from the operator audit log) |
| `meta/address-group/rir/{registry}/{digest}/{index}` | `address-group` | `address-group`, restore | Owner-only immutable 256 KiB chunk (`zefs.AddressGroupRIRChunkValueMax`, up to 256 chunks = 64 MiB) of a validated RIR delegated-extended file. The firewall holds no grant |
| `meta/address-group/rir-current/{registry}` | `address-group` | `address-group`, doctor, restore | Owner-only active JSON manifest (`zefs.AddressGroupRIRManifestValueMax`, 16 KiB) carrying registry, source identity, redacted location, SHA-256 digest, byte length, chunk count, file date, serial, record count, and fetch timestamp. The firewall holds no grant |
| event `address-group:dataset-stored` | `address-group` | `firewall` | Group name, generation, digest, removed flag |

### Chunked RIR persistence, ambiguous-write recovery, and bounded GC

`rirStore` persists each registry's validated raw file using only existing SDK
state RPCs (`StateGet`, `StatePut`, `StateRemove`, `StateList`) with no server
completion-barrier RPC:

- **Write order:** Inside the single refresh worker, `storeFile` writes and
  confirms every content-addressed chunk `0..chunkCount-1` first. Then it swaps
  `meta/address-group/rir-current/{registry}`. A definite chunk write failure
  cleans up newly written unpinned chunks and leaves the previous manifest
  active.
- **Ambiguous manifest write recovery:** If the manifest `StatePut` returns an
  error (transport failure, timeout, or cancellation), `storeFile` pins both the
  previous digest and the candidate digest in memory (`st.pinned`). It marks the
  registry `ambiguous` so derived publication and GC stay suspended for that
  registry. On the next worker cycle or startup, `reconcileRegistry` reads back
  the active manifest with `StateGet`. It reassembles chunks `0..chunkCount-1`,
  verifies byte length, SHA-256, and RIR syntax, and either promotes the new
  generation or keeps the previous one. If the manifest or chunks are corrupt or
  missing, publication and GC stay suspended, previously enforced group datasets
  stay active, and doctor reports the failure.
- **Per-registry bounded GC (`<= 2` generations):** `gcRegistryChunks` lists
  only one registry's prefix `meta/address-group/rir/{registry}/` (never a
  global `meta/address-group/rir/` listing). Each registry is capped at
  `rirMaxGenerationsOnDisk = 2` distinct digest generations (at most 512 keys
  per registry, far below `rpc.StateListMax` = 4,096). `storeFile` runs
  `gcRegistryChunks` before it stages new chunks. If GC is blocked and 2
  distinct digests remain on disk, it refuses a third generation
  (`errRIRGCBlocked`) and surfaces the finding in doctor.

When the state store refuses a write, the owner keeps memory and store equal:
the previous answer stays enforced, no change-log entry is appended, and the
failure is recorded under `doctor-address-group-unsaved` on both the Stage 1
runtime check (`address-group-runtime`) and the daemon report bus via SDK
`RaiseIssue`/`ClearIssue` (so forked plugins surface warnings in `show warnings`).

On `clear policy address-group <name>`, the owner cancels in-flight work for
the group, writes a clear tombstone at a raised generation, and emits
`address-group:dataset-stored`. Then it calls the hidden
`request firewall address-group clear-barrier` command (30s timeout) outside
store locks so storage and enforcement outcomes report separately. For a
`country` group, clear removes only that group's derived dataset and pointer. It
keeps the shared raw RIR manifests and chunks so other configured `country`
groups stay intact. `gcUnusedAll` removes all stored RIR manifests and chunks
once no `country` group remains in configuration. Polling resumes only on an
explicit `update policy address-group <name>`.

## Firewall verify, cold start, hold-back, and restore

- **Commit verify:** `OnConfigVerify` reads each referenced sourced group's
  stored pointer (matching its candidate source identity) with no network I/O
  and refuses a commit when nothing is stored (`ErrNotStored`), naming
  `update policy address-group <name>`. Source edits on a referenced group also
  refuse because the new source identity has no stored dataset.
- **Two-step startup and hold-back blast radius:** Because the firewall sets
  `HoldsBoot: true`, `OnConfigure` programs all static tables and holds sourced
  tables pending; `OnStarted` binds the read-only state client, lowers sourced
  tables from stored datasets (using interval-level inversion for `invert yes`),
  and applies them through `applyEngineTables`. On a cold start or after `clear`, any table
  naming an unpopulated sourced group is held back whole (matching
  `dropTablesMissingAProvidedSet`) with a WARN, report-bus issue, and
  `doctor-firewall-sourced-group-pending`, and programs automatically once the
  owner publishes data. The finding names `update policy address-group <name>`,
  or, when the group's source is not fully written, the commands its owner put in
  `PartialSource.Fix`, because that update would be refused. The report-bus
  warning names `show doctor` when those commands do not fit its fix field.
  Because holding back a table withholds every other rule
  in that same table until the feed lands, operators should keep baseline
  safety and management rules in a separate table from sourced-group rules, and
  keep in mind that any permit rule keyed on a URL or DNS name trusts whoever
  serves it.
- **Configuration restore:** The firewall selects the saved pointer and dataset
  for each sourced group its rules use. For each selected DNS group, the owner
  reads the saved A and AAAA answers for every configured name under its own
  grant. It keeps the original expiry and outage times. An authoritative empty
  answer is valid. A missing or invalid answer stops the restore before staging,
  even when the destination has a valid answer. Unused DNS groups and old names
  in the backup stay out of the selection.
  <!-- source: internal/component/firewall/sourced_restore.go -- selectSourcedGroupRestoreInputs -->
  <!-- source: internal/plugins/addressgroup/restore_inputs.go -- selectAddressGroupRestoreInputs, captureDNSAnswers -->
  <!-- source: internal/plugins/addressgroup/dns_cache.go -- decodeSavedAnswer -->

  For country groups, the owner captures the matching datasets and pointers
  and all five verified RIR manifests and chunk sets. The destination assigns
  generations and writes RIR chunks before manifests. During live restore,
  the owner holds refresh and clear operations while the firewall switches
  the complete ruleset. On acceptance, the owner loads the published DNS
  answers and RIR state and starts the new schedule. On refusal, it resumes
  the previous schedule.
  <!-- source: internal/plugins/addressgroup/restore_inputs.go -- prepareRestoreAddressGroupInputs -->
  <!-- source: internal/plugins/addressgroup/live_restore.go -- fenceRestore, completeRestore, adoptRestoredState -->

## Show, completion, enricher, metrics, and doctor

- `show policy address-group` declares `name` as its default selector, rejects
  unknown names with the configured sourced groups as the fix, and nests
  per-RIR `registries` rows (`showRIRRow`: `registry`, `source`, `fetched-at`,
  `file-date`, `records`, `last-error`) under each `country` group.
- `update` and `clear policy address-group <name>` complete configured sourced
  group names via registered command completion (never static `cidr`-only
  groups), and `configyang.RegisterSuggestion("iso-country-code", ...)` offers
  all 249 assigned ISO 3166-1 alpha-2 codes in the config editor.
- The `address-group` show enricher (`EnricherDecl{Command: "show firewall ruleset", Key: "address-group"}`)
  augments `show firewall ruleset` with DNS provenance without adding a
  per-feature field to `firewall.SetElement`, matching set names via
  `policygroup.SetNames` (the single rule firewall lowering calls).
- Prometheus metrics:
  - `ze_address_group_refresh_outcomes_total{source,outcome}` (Counter, where `source` is `url`, `dns`, or `country`)
  - `ze_address_group_members{group,family}` (Gauge)
  - `ze_address_group_data_age_seconds{group}` (Gauge)
- Doctor codes:
  - Owner post-config and Stage 1 runtime check (`address-group-data`,
    `address-group-runtime`): `doctor-address-group-stale`,
    `doctor-address-group-no-data`, `doctor-address-group-unreadable`,
    `doctor-address-group-unsaved`, `doctor-address-group-change-log`,
    `doctor-address-group-fetch-failed`, `doctor-address-group-oversize`
    (covering URL, DNS, and per-RIR fetch, checksum, parse, corruption, and
    blocked-GC findings), plus `doctor-service-not-started` when a `url` group
    lacks a usable `source-address`.
  - Firewall consumer runtime check: `doctor-firewall-sourced-group-pending`,
    `doctor-firewall-sourced-group-unreadable`,
    `doctor-firewall-sourced-group-apply-failed`.
<!-- source: internal/core/policygroup/consumer.go -- StateReader, ReadPointerForSource, ReadPointerForSourceMode, ReadDataset, ReadGroup, ReadGroupMode -->
<!-- source: internal/core/policygroup/dataset.go -- v1 binary dataset codec, RawFamilies bitmap, DatasetFamilyMax -->
<!-- source: internal/core/policygroup/interval.go -- AddrInterval, MergeIntervals, ComplementIntervals, IntervalsContain -->
<!-- source: internal/core/policygroup/notice.go -- OwnerPlugin, EventDatasetStored, DatasetNotice -->
<!-- source: internal/core/policygroup/pointer.go -- Pointer, SubSourceDigests, PointerKey, GenerationKey, DNSAnswerKey, HistoryKey -->
<!-- source: internal/core/policygroup/setname.go -- SetNames single-source rule -->
<!-- source: internal/core/policygroup/source.go -- PartialSource, SourceIdentity, SourceMatchMode, PointerMatchesSource, SameConfiguredSource, RegisterSourceWithIdentity, RegisterSourceWithSectionsIdentity, SourceIdentityFromNode, SourceIdentityFromNodeWithSections, RegisterExtraConfigRead, RegisterExtraConfigReader, ExtraConfigReads -->
<!-- source: pkg/zefs/keys.go -- KeyAddressGroupDataset, KeyAddressGroupSet, KeyAddressGroupGeneration, KeyAddressGroupDNS, KeyAddressGroupHistory, KeyAddressGroupRIRChunk, KeyAddressGroupRIRManifest, DatasetValueMax, AddressGroupHistoryValueMax, AddressGroupRIRChunkValueMax, AddressGroupRIRManifestValueMax -->
<!-- source: internal/component/resolve/irr/rir.go -- RegistryTokens -->
<!-- source: internal/component/resolve/irr/known_rir_sources.go -- KnownRIRDelegationSources, SuggestedRIRDelegationURL -->
<!-- source: internal/plugins/addressgroup/config.go -- verifyCountryGroupsHaveAllRIRSources -->
<!-- source: internal/plugins/addressgroup/datasets.go -- backfillCountryPointerDigests, logCountryGroupsAtStart -->
<!-- source: internal/plugins/addressgroup/owner.go -- shouldReleasePauseOnSourceChange -->
<!-- source: internal/component/resolve/irr/store/dataset.go -- DatasetFamilyMax sharing core policygroup bound -->
<!-- source: internal/component/config/yang/coreyang/ze-extensions.yang -- ze:sourced-address-group-reader extension -->
<!-- source: internal/component/config/yang/metadata_extensions.go -- HasSourcedAddressGroupReader -->
<!-- source: internal/component/config/yang/reference_context.go -- ReadsSourcedAddressGroups -->
<!-- source: internal/component/policy/address_group.go -- G-4 refusal of sourced groups on non-reader leaves -->
<!-- source: internal/component/plugin/registry/config_need.go -- AnyValue live-source autoload predicate -->
<!-- source: internal/component/plugin/registry/registry.go -- AddConfigNeed, AddConfigRead -->
<!-- source: internal/component/config/optional_provider.go -- AnyValue presence evaluation -->
<!-- source: internal/component/config/retired.go -- retired config migration hints -->
<!-- source: internal/component/firewall/yang/ze-firewall-conf.yang -- ze:sourced-address-group-reader on firewall term address leaves -->
<!-- source: internal/component/firewall/yang/ze-firewall-cmd.yang -- applied-destinations and address-group-clear-barrier hidden commands -->
<!-- source: internal/component/firewall/applied_destinations.go -- read-only applied destination view for container network -->
<!-- source: internal/component/firewall/config.go -- sourced group parsing -->
<!-- source: internal/component/firewall/engine.go -- applyEngineTables, two-step OnConfigure/OnStarted sourced table startup -->
<!-- source: internal/component/firewall/policy_group.go -- policygroup.SetNames delegation and pointer-passed leaf lowering -->
<!-- source: internal/component/firewall/producer_verify.go -- RestoreConfigRoots, verifyCandidate delegation for sourced groups -->
<!-- source: internal/component/firewall/provided_sets.go -- provided set owner registration -->
<!-- source: internal/component/firewall/register.go -- read-only address-group state grants, RegisterExtraConfigReader registration, and dataset-stored subscription -->
<!-- source: internal/component/firewall/register_doctor_codes.go -- doctor-firewall-sourced-group-* codes -->
<!-- source: internal/component/firewall/registry.go -- applyPass, dropTablesMissingAProvidedSet -->
<!-- source: internal/component/firewall/reservation.go -- MustReserveTableNames, refuseReservedTableNames -->
<!-- source: internal/component/firewall/sourced_doctor.go -- Stage 1 runtime check for sourced firewall groups -->
<!-- source: internal/component/firewall/sourced_group.go -- interval-level inversion and mixed live-list lowering -->
<!-- source: internal/component/firewall/sourced_reader.go -- live verify, notice follow, generation-gap recovery, and clear barrier -->
<!-- source: internal/component/firewall/sourced_restore.go -- staged filter-restore selection and atomic table switch -->
<!-- source: internal/component/firewall/validate.go -- validateMatch -->
<!-- source: internal/plugins/firewall/nft/cmd_show.go -- address-group show ruleset enricher dispatch -->
<!-- source: internal/plugins/policyroute/sets.go -- pointer-passed ResolvedAddressLeaf callers -->
<!-- source: internal/plugins/container/register.go -- cli:show firewall applied-destinations send declaration -->
<!-- source: internal/plugins/container/sibling_engine.go -- DispatchCommand on EngineClient -->
<!-- source: internal/plugins/container/network/apply.go -- applied destination view plumbing -->
<!-- source: internal/plugins/container/network/policy.go -- container port check over sourced destination groups (AC-28) -->
<!-- source: internal/plugins/container/network/register.go -- container network destination-view query wiring -->
<!-- source: test/plugin/dns-stub-lookup.ci -- DNS stub NOERROR-without-records contract required by DNS-sourced address groups -->
<!-- source: test/web/admin-command-posts-argument.wb -- admin form argument posting against clear policy address-group -->
<!-- source: test/parse/address-group-source-not-a-reader.ci -- AC-19 refusal of sourced address groups on non-reader leaves -->
<!-- source: test/parse/address-group-two-sources.ci -- AC-17 refusal of multiple member sources on one address group -->
<!-- source: test/parse/address-group-url-scheme-refused.ci -- AC-21 refusal of non-http/https URL schemes at commit -->
<!-- source: test/parse/firewall-domain-group-removed.ci -- AC-11 retired firewall domain-group refusal with migration hints -->
<!-- source: test/parse/firewall-vpp-sourced-address-group-term-refused-at-commit.ci -- AC-11 VPP refusal of sourced address groups -->
<!-- source: test/plugin/address-group-url-update.ci -- AC-1 URL fetch, statestore persistence, nftables lowering, and show -->
<!-- source: test/plugin/address-group-url-refresh-followed.ci -- AC-2 live firewall refresh follow in internal and forked modes -->
<!-- source: test/plugin/address-group-url-not-modified.ci -- AC-7/AC-8 ETag/Last-Modified conditional 304 and mismatch fallback -->
<!-- source: test/plugin/address-group-restart-keeps-members.ci -- AC-13 restart loads stored URL members without network -->
<!-- source: test/plugin/address-group-unfetched-refused.ci -- AC-12 live commit refusal for unfetched sourced groups -->
<!-- source: test/plugin/address-group-dns-update.ci -- AC-11 DNS update, nftables replacement, and statestore history -->
<!-- source: test/plugin/address-group-clear.ci -- AC-11 clear tombstone, pause, firewall withdrawal, and resume -->
<!-- source: test/plugin/address-group-restart-keeps-answers.ci -- AC-11 restart preserves stored DNS answers offline -->
<!-- source: test/plugin/address-group-show.ci -- AC-24 show policy address-group fields, selector parity, and refusal -->
<!-- source: test/plugin/address-group-url-schemes.ci -- AC-21 plain HTTP and verified HTTPS transport without HTTP fallback -->
<!-- source: test/plugin/address-group-container-destination-view.ci -- AC-28 container port check over applied firewall destinations -->
<!-- source: test/plugin/address-group-source-address.ci -- AC-1/AC-3/AC-4/AC-6/AC-28 URL address-group source-address validation -->
<!-- source: test/plugin/address-group-start-without-source.ci -- AC-21 URL address-group kept at start without source-address -->
<!-- source: test/plugin/source-address-start-second-error.ci -- AC-10 kept URL source-address error does not hide second section error -->
<!-- source: test/firewall/firewall-cli-address-group-show.ci -- AC-11 show firewall ruleset DNS provenance enrichment -->
<!-- source: test/ui/address-group-source-completion.ci -- AC-18 dynamic SSH tab completion of sourced address-group names -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Replace `firewall domain-group` with an address group: a list fed by DNS names becomes a member source of `policy address-group` (`policy { address-group cdn { dns [ example.net ]; } }`), and `firewall domain-group`, its commands and its plugin are removed, with every config, test and doc that uses it converted in the same work. Asked whether to remove `firewall domain-group`, Thomas chose "Yes, replace it". | Keeping `firewall domain-group`, its commands or its plugin beside `policy address-group`; a DNS-fed named address list of any kind other than a member source of an address group; a config, test or doc left naming `domain-group` | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-11 |
| Move the bounded change log for sourced address groups from `<config-dir>/firewall-domain-group.dns.jsonl` into managed `statestore` under `meta/address-group/history/{group}` (`ValueMax` 64 KiB) via SDK `StatePut` so the owner plugin works identically internal and forked without a raw-disk path or `fspersistence.go` exemption. | Writing a raw disk change-log file outside `statestore` or retaining a `fspersistence.go` exemption for address-group history | plan/post-release/features/spec-firewall-remote-group.md | 2026-12-14 |
| When a downloaded address list (URL, DNS, country, or IRR) has no stored data at startup or after a clear, Ze loads the firewall table with that list treated as empty rather than holding the whole table back; a rule that allows traffic by that list allows nobody in until the list arrives, operator included, and an alarm names the missing list and fetch command. Commits naming an unpopulated list remain refused. Asked whether Ze should load all rules with a missing downloaded address list empty (with that lockout caveat stated and "Yes" recommended), Thomas answered "ok". | Holding an entire firewall table out of the kernel at startup because one downloaded address list has no stored data; letting an unpopulated list match everybody (including with invert yes); accepting a commit that names an unpopulated list | plan/records/ruling-firewall-address-list-missing-at-startup.md | 2027-01-02 |

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| All five delegated-extended feeds at the RIPE mirror fit below 64 MiB and matched companion MD5 files. Headers used versions 2 and 2.3. Data rows had seven or eight fields and statuses allocated, assigned, available or reserved. | https://ftp.ripe.net/pub/stats/ 2026-12-12 delegated-extended-latest and .md5 per registry | verified: read each `<rir>/delegated-<rir>-extended-latest` and `.md5` via HTTPS. AFRINIC 1012229 bytes, APNIC 9338783, ARIN 12958847, LACNIC 4598703, RIPE NCC 18161960. Counted records against headers. ARIN used digest then a dated filename. Others used `MD5 (name) = digest`. LACNIC and RIPE NCC omitted the opaque identifier on some rows. | 2026-12-12 |
| Two published address blocklists each answer a request with one HTTP validator and not the other: the Spamhaus DROP list (`drop/drop_v4.json`) sends `Last-Modified` and no `ETag`, and the FireHOL level 1 list on GitHub (`firehol_level1.netset`) sends `ETag` and no `Last-Modified` | https://www.spamhaus.org 2026-12-11 drop/drop_v4.json, https://raw.githubusercontent.com 2026-12-11 firehol/blocklist-ipsets/master/firehol_level1.netset | verified: a HEAD request to each answered 200 with the validator named and without the other | 2026-12-11 |
