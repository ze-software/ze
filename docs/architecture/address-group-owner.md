# The Address-Group Owner Plugin

The `address-group` plugin (`internal/plugins/addressgroup/`) owns Ze's live
`policy address-group` member sources (`url` and `dns`): downloading prefix
lists over HTTP/HTTPS, resolving DNS names through the hub resolver
(`resolve:dns`), persisting raw datasets, pointers, DNS answers, and bounded
change history in the managed store, and announcing each change on
`address-group/dataset-stored`.

Consumers (`internal/component/firewall`, and any future consumer whose leaf
declares `ze:sourced-address-group-reader`) never fetch: they read the stored
dataset through `internal/core/policygroup` under a read-only state grant and
pull on each notice. Both sides work identically in-process and forked, and
consumers keep enforcing the last good stored copy while the owner is stopped.

<!-- source: internal/plugins/addressgroup/register.go -- init -->
<!-- source: internal/plugins/addressgroup/owner.go -- owner, run -->
<!-- source: internal/plugins/addressgroup/fetch.go -- fetchURL -->
<!-- source: internal/plugins/addressgroup/parse_list.go -- parseAddressList -->
<!-- source: internal/plugins/addressgroup/dns_cache.go -- dnsStore -->
<!-- source: internal/plugins/addressgroup/dns_schedule.go -- dnsSchedule -->
<!-- source: internal/plugins/addressgroup/command.go -- handleCommand -->
<!-- source: internal/plugins/addressgroup/completion.go -- completeGroupName -->
<!-- source: internal/plugins/addressgroup/enrich.go -- enrichShow -->
<!-- source: internal/plugins/addressgroup/changelog.go -- historyStore -->
<!-- source: internal/plugins/addressgroup/doctor.go -- answerDoctorCheck -->
<!-- source: internal/plugins/addressgroup/metrics.go -- setMetricsRegistry -->
<!-- source: internal/plugins/addressgroup/live_restore.go -- registerRestore -->
<!-- source: internal/plugins/addressgroup/restore_inputs.go -- prepareRestoreAddressGroupInputs -->
<!-- source: internal/plugins/addressgroup/yang/ -- address-group YANG schemas -->
<!-- source: internal/plugins/addressgroup/yang/doc.go -- package yang -->
<!-- source: internal/plugins/addressgroup/yang/ze-address-group-conf.yang -- policy address-group url/dns and system address-group -->
<!-- source: internal/plugins/addressgroup/yang/ze-address-group-cmd.yang -- show/update/clear policy address-group -->

## Placement and autoload

`address-group` is an edge plugin under `internal/plugins/addressgroup/`:
nothing imports it, and it imports no firewall package. `policy` retains sole
ownership of `policy/address-group` (including static `cidr` and placeholder
groups). `address-group` owns `system/address-group`, reads `policy` via
`ConfigReads`, and attaches `registry.ConfigNeed` presence rules (`AnyValue`)
for `policy/address-group/*/url` and `policy/address-group/*/dns` so a
`cidr`-only configuration never auto-loads `address-group`, while any `url` or
`dns` group starts it even without a `firewall {}` or `system address-group`
block.

## Member sources

- **`url`:** Fetches plain address/prefix lists over HTTP or HTTPS without a
  scheme warning or opt-in (refusing other schemes, userinfo, redirects,
  environment proxies, unexpected `Content-Encoding`, and bodies reaching the
  64 MiB decompressed cap). Uses a custom `DialContext` that dials IP literals
  directly and resolves non-IP hostnames exclusively through the hub's
  `resolve:dns` RPC (never `/etc/resolv.conf` or `net.DefaultResolver`) while
  preserving HTTP `Host` and TLS `ServerName`. Sends stored `ETag` in
  `If-None-Match` and stored `Last-Modified` in `If-Modified-Since`
  (RFC 9110 §13.1.2, RFC 9111 §4.3.1, §4.3.4); a mismatched 304 preserves the
  stored copy, records `revalidate-mismatch`, and runs one immediate
  unconditional GET. Skips blank/`#` lines, parses the first field before
  whitespace or `;`, counts invalid lines, refuses 0 usable members
  (`failed-empty`) and >500,000 raw prefixes per family (`failed-oversize`).
- **`dns`:** Moves every behavior of the retired `firewall-domain` plugin into
  the owner: per-(group, name, family) schedule driven by TTL with `ttl-floor`
  (1..86400s, default 60s, capped at 24h), 64 addresses per name and family,
  authoritative NXDOMAIN emptying only that name, non-authoritative/transport
  failures keeping the last answer, start asking only for expired answers, and
  `enforceableLocked` publishing a complete negative answer as an empty raw
  dataset with an empty raw family bitmap so `invert yes` remains nobody.

## Stored keys, notice, and clear barrier

| Key or event | Writer | Reader | Holds |
|--------------|--------|--------|-------|
| `meta/address-group/data/{group}/{digest}` | `address-group` | `firewall`, `address-group`, doctor, restore | Raw (uninverted) IPv4/IPv6 prefix dataset + raw family bitmap, SHA-256 digest checked (`zefs.DatasetValueMax`) |
| `meta/address-group/set/{group}` | `address-group` | `firewall`, `address-group`, doctor, restore | JSON pointer carrying source identity, digest, generation, HTTP validators, times, outcome, and durable clear tombstone (`Removed`) |
| `meta/address-group/generation` | `address-group` | `firewall` | Monotonic 4-byte counter raised on every pointer write or clear |
| `meta/address-group/dns/{group}/{name}/{family}` | `address-group` | `address-group`, doctor, restore | Last-good per-name/family DNS answer and expiry |
| `meta/address-group/history/{group}` | `address-group` | `address-group` (`show \| get history`) | Bounded JSONL change log (`zefs.AddressGroupHistoryValueMax`, 64 KiB) replacing `<config-dir>/firewall-domain-group.dns.jsonl` |
| event `address-group:dataset-stored` | `address-group` | `firewall` | Group name, generation, digest, removed flag |

On `clear policy address-group <name>`, the owner cancels in-flight work for
the group, writes a durable clear tombstone at a raised generation, emits
`address-group:dataset-stored`, and calls the hidden
`request firewall address-group clear-barrier` command (30s timeout) outside
store locks so storage and firewall enforcement outcomes are reported
separately. Polling resumes only on an explicit `update policy address-group <name>`.

## Show, completion, enricher, metrics, and doctor

- `show policy address-group` declares `name` as its default selector and
  rejects unknown names with the configured sourced groups as the fix.
- `update` and `clear policy address-group <name>` complete configured sourced
  group names via registered command completion (never static `cidr`-only
  groups).
- The `address-group` show enricher augments `show firewall ruleset` by
  matching set names via `policygroup.SetNames` (the single rule firewall
  lowering calls).
- Prometheus metrics: `ze_address_group_refresh_outcomes_total{source,outcome}`,
  `ze_address_group_members{group,family}`, and
  `ze_address_group_data_age_seconds{group}`.
- Doctor codes (`doctor-address-group-*`) cover stale data, missing data,
  unreadable stored records, unsaved writes, change-log access failures, fetch
  failures, and oversized lists.
<!-- source: internal/core/policygroup/consumer.go -- StateReader, ReadPointerForSource, ReadDataset, ReadGroup -->
<!-- source: internal/core/policygroup/dataset.go -- v1 binary dataset codec, RawFamilies bitmap, DatasetFamilyMax -->
<!-- source: internal/core/policygroup/interval.go -- AddrInterval, MergeIntervals, ComplementIntervals, IntervalsContain -->
<!-- source: internal/core/policygroup/notice.go -- OwnerPlugin, EventDatasetStored, DatasetNotice -->
<!-- source: internal/core/policygroup/pointer.go -- Pointer, PointerKey, GenerationKey, DNSAnswerKey, HistoryKey -->
<!-- source: internal/core/policygroup/setname.go -- SetNames single-source rule -->
<!-- source: internal/core/policygroup/source.go -- SourceIdentity, RegisterSourceWithIdentity, SourceIdentityFromNode -->
<!-- source: pkg/zefs/keys.go -- KeyAddressGroupDataset, KeyAddressGroupSet, KeyAddressGroupGeneration, KeyAddressGroupDNS, KeyAddressGroupHistory, DatasetValueMax, AddressGroupHistoryValueMax -->
<!-- source: internal/component/resolve/irr/store/dataset.go -- DatasetFamilyMax sharing core policygroup bound -->
<!-- source: internal/component/config/yang/coreyang/ze-extensions.yang -- ze:sourced-address-group-reader extension -->
<!-- source: internal/component/config/yang/metadata_extensions.go -- HasSourcedAddressGroupReader -->
<!-- source: internal/component/config/yang/reference_context.go -- ReadsSourcedAddressGroups -->
<!-- source: internal/component/policy/address_group.go -- G-4 refusal of sourced groups on non-reader leaves -->
<!-- source: internal/component/plugin/registry/config_need.go -- AnyValue live-source autoload predicate -->
<!-- source: internal/component/plugin/registry/registry.go -- AddConfigNeed -->
<!-- source: internal/component/config/optional_provider.go -- AnyValue presence evaluation -->
<!-- source: internal/component/config/retired.go -- retired domain-group, source-domain-group, destination-domain-group migration hints -->
<!-- source: internal/component/firewall/yang/ze-firewall-conf.yang -- ze:sourced-address-group-reader on firewall term address leaves -->
<!-- source: internal/component/firewall/yang/ze-firewall-cmd.yang -- applied-destinations and address-group-clear-barrier hidden commands -->
<!-- source: internal/component/firewall/applied_destinations.go -- read-only applied destination view for container network -->
<!-- source: internal/component/firewall/config.go -- sourced group parsing and domain-group removal -->
<!-- source: internal/component/firewall/engine.go -- two-step OnConfigure/OnStarted sourced table startup -->
<!-- source: internal/component/firewall/policy_group.go -- policygroup.SetNames delegation and pointer-passed leaf lowering -->
<!-- source: internal/component/firewall/producer_verify.go -- verifyCandidate delegation for sourced groups -->
<!-- source: internal/component/firewall/provided_sets.go -- removal of domain_v4_/domain_v6_ provided set prefix -->
<!-- source: internal/component/firewall/register.go -- read-only address-group state grants and dataset-stored subscription -->
<!-- source: internal/component/firewall/register_doctor_codes.go -- doctor-firewall-sourced-group-* codes -->
<!-- source: internal/component/firewall/registry.go -- domain-group comment cleanup -->
<!-- source: internal/component/firewall/reservation.go -- domain-group reservation cleanup -->
<!-- source: internal/component/firewall/sourced_doctor.go -- Stage 1 runtime check for sourced firewall groups -->
<!-- source: internal/component/firewall/sourced_group.go -- interval-level inversion and mixed live-list lowering -->
<!-- source: internal/component/firewall/sourced_reader.go -- live verify, notice follow, generation-gap recovery, and clear barrier -->
<!-- source: internal/component/firewall/sourced_restore.go -- staged filter-restore selection and atomic table switch -->
<!-- source: internal/component/firewall/validate.go -- removal of domain-group set-match leaf branch -->
<!-- source: internal/plugins/firewall/nft/cmd_show.go -- address-group show ruleset enricher dispatch -->
<!-- source: internal/plugins/policyroute/sets.go -- pointer-passed ResolvedAddressLeaf callers -->
<!-- source: internal/plugins/container/register.go -- cli:show firewall applied-destinations send declaration -->
<!-- source: internal/plugins/container/sibling_engine.go -- DispatchCommand on EngineClient -->
<!-- source: internal/plugins/container/network/apply.go -- applied destination view plumbing -->
<!-- source: internal/plugins/container/network/policy.go -- container port check over sourced destination groups (AC-28) -->
<!-- source: internal/plugins/container/network/register.go -- container network destination-view query wiring -->
<!-- source: test/plugin/dns-stub-lookup.ci -- DNS stub NOERROR-without-records contract required by DNS-sourced address groups -->
<!-- source: test/web/admin-command-posts-argument.wb -- admin form argument posting against clear policy address-group -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Replace `firewall domain-group` with an address group: a list fed by DNS names becomes a member source of `policy address-group` (`policy { address-group cdn { dns [ example.net ]; } }`), and `firewall domain-group`, its commands and its plugin are removed, with every config, test and doc that uses it converted in the same work. Asked whether to remove `firewall domain-group`, Thomas chose "Yes, replace it". | Keeping `firewall domain-group`, its commands or its plugin beside `policy address-group`; a DNS-fed named address list of any kind other than a member source of an address group; a config, test or doc left naming `domain-group` | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-11 |
| Move the bounded change log for sourced address groups from `<config-dir>/firewall-domain-group.dns.jsonl` into managed `statestore` under `meta/address-group/history/{group}` (`ValueMax` 64 KiB) via SDK `StatePut` so the owner plugin works identically internal and forked without a raw-disk path or `fspersistence.go` exemption. | Writing a raw disk change-log file outside `statestore` or retaining a `fspersistence.go` exemption for address-group history | plan/post-release/features/spec-firewall-remote-group.md | 2026-12-14 |

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| All five delegated-extended feeds at the RIPE mirror fit below 64 MiB and matched companion MD5 files. Headers used versions 2 and 2.3. Data rows had seven or eight fields and statuses allocated, assigned, available or reserved. | https://ftp.ripe.net/pub/stats/ 2026-12-12 delegated-extended-latest and .md5 per registry | verified: read each `<rir>/delegated-<rir>-extended-latest` and `.md5` via HTTPS. AFRINIC 1012229 bytes, APNIC 9338783, ARIN 12958847, LACNIC 4598703, RIPE NCC 18161960. Counted records against headers. ARIN used digest then a dated filename. Others used `MD5 (name) = digest`. LACNIC and RIPE NCC omitted the opaque identifier on some rows. | 2026-12-12 |
| Two published address blocklists each answer a request with one HTTP validator and not the other: the Spamhaus DROP list (`drop/drop_v4.json`) sends `Last-Modified` and no `ETag`, and the FireHOL level 1 list on GitHub (`firehol_level1.netset`) sends `ETag` and no `Last-Modified` | https://www.spamhaus.org 2026-12-11 drop/drop_v4.json, https://raw.githubusercontent.com 2026-12-11 firehol/blocklist-ipsets/master/firehol_level1.netset | verified: a HEAD request to each answered 200 with the validator named and without the other | 2026-12-11 |
