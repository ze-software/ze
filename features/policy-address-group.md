# Policy Address Groups

## Meta

| Field | Value |
|-------|-------|
| Name | Policy Address Groups |
| Page | docs/guide/configuration.md#address-groups |
| Kind | daemon |
| Subsystem | forwarding |
| Scope | partial |
| Scope gaps | Live sourced-group consumption outside firewall terms is tracked in sibling post-release specs |
| Level | experimental |
| Components | internal/core/policygroup, internal/component/policy, internal/plugins/addressgroup, internal/component/resolve/irr, internal/component/config, internal/component/config/yang, internal/component/bgp/blackholecfg, internal/component/bgp/config, internal/component/bgp/plugin, internal/component/bgp/policychain, internal/component/bgp/reactor, internal/component/bgp/plugins/cmd/announce, internal/component/bgp/plugins/filter_community, internal/component/bgp/plugins/filter_prefix, internal/component/bgp/plugins/rib, internal/component/bgp/plugins/rpki, internal/component/firewall, internal/plugins/firewall/nft, internal/component/lg, internal/plugins/copp, internal/plugins/mrt, internal/plugins/policyroute, internal/plugins/container/network, internal/component/iface, internal/plugins/anomaly/shape, internal/plugins/ddos/detect, internal/plugins/geodns, internal/plugins/rsvpte, internal/component/ike/ipsec, internal/component/ike/engine, internal/component/ike/wire |
| Real-path tests | test/parse/address-group-bare-host.ci, test/parse/address-group-host-bits.ci, test/parse/address-group-nested-refused.ci, test/parse/address-group-none-and-empty.ci, test/parse/address-group-source-not-a-reader.ci, test/parse/address-group-two-sources.ci, test/parse/address-group-url-scheme-refused.ci, test/parse/address-group-zone-refused.ci, test/parse/bgp-address-group-siblings.ci, test/parse/bgp-address-group-startup.ci, test/parse/bgp-host-bits-refused.ci, test/parse/firewall-domain-group-removed.ci, test/parse/firewall-dynamic-group.ci, test/parse/firewall-vpp-sourced-address-group-term-refused-at-commit.ci, test/parse/geoip-invalid.ci, test/parse/lg-next-hop-range-address-group.ci, test/parse/ipsec-certificate-url-allow-group.ci, test/parse/ipsec-selector-empty-group.ci, test/parse/service-host-bits-refused.ci, test/parse/selector-group-limits.ci, test/ui/address-group-source-completion.ci, test/ui/start-leaves-out-bad-address-group.ci, test/plugin/external-address-group-projection.ci, test/plugin/external-address-group-start.ci, test/plugin/external-address-group-commit.ci, test/plugin/external-address-group-query.ci, test/plugin/external-address-group-restore.ci, test/plugin/bgp-dynamic-range-address-group.ci, test/plugin/blackhole-prefixes-address-group.ci, test/plugin/lg-next-hop-range-address-group.ci, test/plugin/mrt-peer-filter-address-group.ci, test/plugin/policy-statement-address-group.ci, test/plugin/prefix-list-address-group.ci, test/plugin/anomaly-allowlist-address-group.ci, test/plugin/ddos-policy-address-group.ci, test/plugin/geodns-source-address-group.ci, test/plugin/rsvpte-reservation-policy-address-group.ci, test/plugin/address-group-clear.ci, test/plugin/address-group-consumer-start.ci, test/plugin/address-group-consumer-reload.ci, test/plugin/address-group-container-destination-view.ci, test/plugin/address-group-dns-update.ci, test/plugin/address-group-restart-keeps-answers.ci, test/plugin/address-group-restart-keeps-members.ci, test/plugin/address-group-show.ci, test/plugin/address-group-unfetched-refused.ci, test/plugin/address-group-url-not-modified.ci, test/plugin/address-group-url-refresh-followed.ci, test/plugin/address-group-url-schemes.ci, test/plugin/address-group-url-update.ci, test/plugin/geoip-refresh.ci, test/reload/bgp-address-group-recovery.ci, test/reload/prefix-list-address-group-edit.ci, test/firewall/copp-trusted-source-address-group.ci, test/firewall/firewall-cli-address-group-show.ci, test/firewall/firewall-dynamic-group.ci, test/firewall/geoip-invert.ci, test/firewall/geoip-source-destination.ci, test/firewall/pair-and-external-sets.ci, test/ipsec/certificate-url-group-fetch.ci, test/ipsec/spd-address-group.ci |
| Interop | bgp/address-group-url-nginx, ipsec/responder-address-group-subnets, ipsec/initiator-address-group-subnets |
| Docs | docs/guide/configuration.md, docs/guide/bgp-policy.md, docs/guide/route-policy.md, docs/guide/firewall.md, docs/guide/command-reference.md, docs/guide/mrt-analysis.md, docs/guide/looking-glass.md, docs/guide/policy-routing.md, docs/guide/anomaly.md, docs/guide/ddos-mitigation.md, docs/guide/rsvp-te.md, docs/guide/ipsec.md, docs/architecture/address-group-owner.md, docs/architecture/config/yang-config-design.md, docs/architecture/core-design.md, docs/architecture/firewall/README.md, docs/architecture/firewall/table-ownership-and-shutdown-flush.md, docs/architecture/web-interface.md, docs/architecture/dns/geodns.md, docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md, docs/architecture/testing/interop.md, docs/plugin-development/schema.md |

## Description

Define named reusable lists once under `policy` and reference them as `@<name>`
from any leaf or list key carrying the matching typed typedef:

- `policy address-group <name> { cidr [ ... ]; url <http-or-https-url>; dns [ ... ]; country [ ... ]; dynamic { family ipv4\|ipv6; timeout 1..86400; size 1..65536; }; external { family ipv4\|ipv6; interval true\|false; size <n>; timeout <sec>; }; invert yes; }` (`policy:address-member`)
  defines IPv4 and IPv6 addresses and prefixes. Each populated group carries at
  most one source (`cidr`, `url`, `dns`, `country`, `dynamic`, or `external`).
  Bare hosts normalize to `/32` or `/128`, explicit `none` matches nobody, and
  empty groups act as placeholders. `invert yes` complements each family on
  `cidr`, `url`, `dns`, and `country` groups, and Ze refuses `invert yes` on
  `dynamic` and `external` groups.
  The `address-group` plugin owns live `url`, `dns`, and `country` sources
  with `system address-group` defaults, `system rir delegation-source` options,
  and chunked `statestore` persistence. It also provides
  `show`/`update`/`clear policy address-group` and Prometheus metrics.
- `policy address-pair-group <name> { pair <id> { source <addr>; destination <addr>; }; external { family ipv4\|ipv6; interval true\|false; size <n>; timeout <sec>; }; invert yes; }` (`policy:address-pair-member`)
  defines correlated `(source, destination)` host address or CIDR prefix pairs
  for firewall `when { source-destination-address @<name>; }` terms on the
  Linux `kernel` backend, lowered to per-family PIPAPO concatenated interval
  sets (`pg2v4_<name>` and `pg2v6_<name>`). Mixed IPv4/IPv6 within a single
  pair is refused, non-empty static pair groups support `invert yes`, and empty
  static or `external` pair groups refuse `invert yes`.
- `policy port-group <name> { port [ ... ]; }` (`policy:port-member`) for
  decimal ports and inclusive ranges (`1-65535`).
- `policy interface-group <name> { interface [ ... ]; }` (`policy:interface-member`)
  for exact Linux interface names (`1-15` bytes, no `*` wildcard).
- `policy mark-group <name> { mark [ ... ]; }` (`policy:mark-member`) for
  unsigned 32-bit decimal or `0x` hexadecimal marks without masks (definition
  only, no firewall match reads it yet).
- `policy mac-group <name> { mac [ ... ]; }` (`policy:mac-member`) for
  six-octet colon-separated hexadecimal MAC addresses (definition only, no
  firewall match reads it yet).

Packet-learned `dynamic` groups run on the Linux `kernel` firewall backend and
fail verify on `vpp`. Firewall address match leaves opt into reading them with
`ze:packet-set-address-group-reader`, and `add-to-group group` targets them
through `ze:packet-set-address-group-target`. Filter terms populate them with
`add-to-group` lowered to `expr.Dynset` (`NFT_DYNSET_OP_UPDATE`) in a `_ze_dyn_`
helper chain ahead of the single-counted verdict rule. Each `dynamic` group
belongs to at most one firewall table with at least one writer term. Unrelated
reloads and filter-input restores update the table in place to keep live entries
and remaining timeouts, flushing only when `size` or `family` changes. Learned
membership does not persist across reboot or daemon shutdown, and
`show firewall group` and `show firewall ruleset` report live occupancy
(`count`) and remaining `expires`.

Externally populated `external` groups (augmented onto `policy address-group`
and `policy address-pair-group` by `ze-firewall-conf.yang` with
`ze:backend "kernel"`) create empty table-scoped kernel sets (`pg4_`, `pg6_`,
`pg2v4_`, `pg2v6_`) populated out-of-band over netlink. Like `dynamic` groups,
each `external` group belongs to at most one firewall table, refuses `invert
yes`, is refused by non-firewall consumers and VPP, survives unrelated firewall
reloads and restore rollbacks in place (refusing incompatible pre-existing
out-of-band kernel sets rather than silently wiping them), and exposes live
elements via `show firewall group` and `show firewall ruleset` without
triggering drift.

Forwarding consumers — firewall terms (`source-address`, `destination-address`,
`source-port`, `destination-port`, `input-interface`, `output-interface`),
policy routes (`source-address`, `destination-address`, `source-port`,
`destination-port`), the container `port-blocked` doctor check, and WireGuard
peer `allowed-ips` — read static groups from the commit, and firewall term
address leaves additionally declare `ze:sourced-address-group-reader` so
firewall terms follow `url`, `dns`, and `country` sourced groups live without a commit
(reading `address-group`'s stored datasets and `address-group:dataset-stored`
notices in both internal and forked modes), while the container `port-blocked`
doctor check queries `show firewall applied-destinations` for sourced
destination groups. Policy routes, WireGuard `allowed-ips`, service lists,
BGP, and protocol consumers without `ze:sourced-address-group-reader` refuse
sourced groups at commit and in `ze config validate`. The firewall and
policy-routing backends build table-local kernel sets automatically using the
reserved prefixes `pg4_` (IPv4), `pg6_` (IPv6), `pg2v4_` (IPv4 pairs), `pg2v6_`
(IPv6 pairs), `pgp_` (ports), `pgi_` (interfaces), and `pgh_` (SHA-256 fallback
when the generated name would exceed 255 bytes), plus `pg4__empty`/`pg6__empty`
for address leaves resolving to nobody.

BGP, route-policy, MRT, CoPP, and looking-glass consumers read static CIDR
address groups through the same `policy:address-member` type and commit-only
resolution:

- `control-plane-protection bgp trusted-source` accepts `@group` beside literal
  prefixes and deduplicates resolved prefixes into trusted input terms.
- `bgp group <name> connection remote range` accepts `@group` through the shared
  `config.BGPRemoteRanges` reader used by BGP peer resolution, bus participants,
  GTSM, and CoPP neighbor derivation.
- `bgp [group [peer]] blackhole prefixes` resolves `@group` at each inheritance
  level before merging across RIB, RPKI, community filtering, announcement, and
  diagnostic readers.
- `policy statement <name> rule <rule> when prefix <member>` and
  `policy prefix-list <name> entry <entry> prefix <member>` expand each member
  of `@group` (including complemented prefixes from `invert yes`) against that
  key's or entry's `ge` and `le` bounds, and `when next-hop` matches any
  resolved member prefix.
- `mrt peer-filter` accepts `@group` and matches BGP peer addresses by prefix
  containment while failing closed on `none` or empty complements.
- `environment looking-glass next-hop-range <member>` accepts `@group` as a list
  key, applies the entry's `name` to each expanded range, refuses duplicate
  expanded ranges across distinct keys, and enforces the 256-entry limit on both
  written keys and expanded ranges independently.

Service and protocol consumers also read static CIDR address groups through
`policy:address-member` and commit-only resolution, with scoped startup blocks
(`anomaly/shape`, `ddos/detect`, `service/geodns`, `rsvp-te`, `vpn/ipsec`):

- `anomaly shape allowlist` resolves `@group`, bare hosts, and `none`, and
  refuses malformed entries rather than dropping them.
- `ddos detect policy rule <prefix>` expands each `@group` key into per-member
  rules carrying the entry's `action`, `match`, and `scope`, merges identical
  settings, and refuses colliding prefixes with different settings.
- `service geodns source <prefix>` expands each `@group` key to its `host-set`,
  merges identical mappings, and refuses conflicting host-sets for one prefix.
- `rsvp-te reservation-policy rule <index>` accepts `@group`, bare IPv4 hosts,
  and `none` on `sender-prefix` and `endpoint-prefix`, enforcing IPv4-only
  membership ahead of empty complements while keeping omitted leaves distinct
  from explicit nobody.
- `vpn ipsec site-to-site peer <name> authentication certificate-url-allow`
  resolves `@group`, bare hosts, and `none` for both the certificate fetcher
  and `ze doctor`.
- `vpn ipsec policy <name>` expands `local prefix` and `remote prefix` into
  flat XFRM same-family pairs up to 256 pairs per entry (`MaxSPDPolicyPairs`),
  checking family compatibility ahead of empty-complement inertness.
- `vpn ipsec site-to-site peer <name> traffic-selector <n>` expands `local
  prefix` and `remote prefix` into distinct same-family pairs up to 64 pairs
  per peer (`MaxPeerTrafficSelectorPairs`), keeps transport mode at one entry
  and one host pair, refuses an explicitly written list yielding zero pairs,
  and guards TSi/TSr wire counts (1 to 255) and buffer lengths before writing.

External plugin modules gain validation, tab completion, and host-projected
resolved prefixes on their own sections with no Go registration.
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- list address-group, list port-group, list interface-group, list mark-group, list mac-group, typedef address-member, port-member, interface-member, mark-member, mac-member -->
<!-- source: internal/plugins/addressgroup/yang/ze-address-group-conf.yang -- country, url, dns, refresh-interval, retry-interval, ttl-floor, system address-group, system rir delegation-source file/verify-md5 -->
<!-- source: internal/plugins/addressgroup/register.go -- init -->
<!-- source: internal/plugins/addressgroup/iso3166.go -- iso3166Entries, validateCountryCodes, validateRIRImportFilename -->
<!-- source: internal/plugins/addressgroup/rir_parse.go -- parseRIRDelegatedFile, ipv4RangeToPrefixes, parseCompanionMD5 -->
<!-- source: internal/plugins/addressgroup/rir_fetch.go -- fetchRIRSource, fetchRIRLocal, readRootRegularFile -->
<!-- source: internal/plugins/addressgroup/rir_store.go -- rirStore, storeFile, reconcileRegistry, gcRegistryChunks, gcUnusedAll -->
<!-- source: internal/core/policygroup/source.go -- RegisterExtraConfigRead, RegisterExtraConfigReader, ExtraConfigReads, RegisterSourceWithSectionsIdentity, SourceIdentityFromNodeWithSections -->
<!-- source: internal/component/resolve/irr/rir.go -- RegistryTokens, PublishedDelegationURLs -->
<!-- source: internal/component/firewall/sourced_reader.go -- sourcedReader -->
<!-- source: internal/component/firewall/applied_destinations.go -- appliedDestinations -->
<!-- source: internal/component/firewall/yang/ze-firewall-conf.yang -- container dynamic, container add-to-group -->
<!-- source: internal/component/firewall/dynamic_group.go -- parseDynamicPacketSet, parseAddToGroupAction, BuildDynamicAddressGroupSet, buildTermWithDynamicHelpers, validateDynamicSingleTable, validateDynamicTableWriters, validateAddToGroupCompanions, validateTableJumpDepth -->
<!-- source: internal/core/policygroup/packetset.go -- RegisterPacketSetSource, ParsePacketSet, ResolveWithPacketSets -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerSet, lowerAddToGroup -->
<!-- source: internal/plugins/firewall/nft/backend_linux.go -- backend.Apply, nftBatch.applyTableInPlace, nftBatch.addChainRules -->
<!-- source: internal/plugins/firewall/nft/restore_linux.go -- backend.PrepareTableRestore, stageNftRestoreBatchInPlace -->
<!-- source: internal/plugins/firewall/nft/readback_linux.go -- backend.readTables, raiseTableChains, backend.ReadDynamicSetElements, raiseKernelSet -->
<!-- source: internal/plugins/firewall/nft/cmd_show.go -- handleShowFirewallRuleset, handleShowFirewallGroup -->
<!-- source: internal/core/policygroup/resolve.go -- Resolve, ResolveStatic -->
<!-- source: internal/core/policygroup/typed.go -- ResolvePort, ResolveInterface, KindPort, KindInterface, KindMark, KindMAC -->
<!-- source: internal/component/policy/address_group.go -- addressGroupReference, checkEmptyGroups -->
<!-- source: internal/component/policy/typed_group.go -- portGroupReference, interfaceGroupReference, markGroupReference, macGroupReference -->
<!-- source: internal/component/firewall/policy_group.go -- GroupSetPrefixIPv4, GroupSetPrefixIPv6, GroupSetPrefixPort, GroupSetPrefixInterface, GroupSetPrefixHash, GroupSetName -->
<!-- source: internal/component/config/bgp_neighbor_sources.go -- BGPRemoteRanges, BGPNeighborSources -->
<!-- source: internal/component/config/lg_next_hop_ranges.go -- ExtractLGNextHopRanges, ValidateLGNextHopRanges -->
<!-- source: internal/component/bgp/blackholecfg/blackholecfg.go -- Extract, Raw.Resolve, Parse -->
<!-- source: internal/component/policy/match_prefix.go -- ParsePrefixBounds, ExpandPrefixBounds, CompilePrefixEntries -->
<!-- source: internal/component/bgp/plugins/filter_prefix/config.go -- parsePrefixLists, parseOneEntry -->
<!-- source: internal/plugins/copp/config.go -- parseCoppSections, parseTrustedSources -->
<!-- source: internal/plugins/mrt/component.go -- New, Component.shouldRecord -->
<!-- source: internal/plugins/anomaly/shape/config.go -- ParseConfigWithGroups, resolveAllowlist, validateShapeTree -->
<!-- source: internal/plugins/ddos/detect/config.go -- parsePolicyWithGroups, mergeExpandedRule, validateDetectTree -->
<!-- source: internal/plugins/geodns/source.go -- parseGeoDNSSources, validateGeoDNSSources, expandGeoDNSSources -->
<!-- source: internal/plugins/rsvpte/policy.go -- parseReservationPolicy, parseReservationPolicySide, validateRSVPTEReservationPolicy -->
<!-- source: internal/component/ike/ipsec/policy_group.go -- MaxPeerTrafficSelectorPairs, MaxSPDPolicyPairs -->
<!-- source: internal/component/ike/ipsec/config_auth_policy.go -- parseCertificatePolicy -->
<!-- source: internal/component/ike/ipsec/spd_policy.go -- parseSPDPolicy, SPDPolicy.EffectivePairs -->
<!-- source: internal/component/ike/ipsec/traffic_selector.go -- parseTrafficSelectors -->
<!-- source: internal/component/ike/engine/spd_policy.go -- spdEntryPolicies, reconcileSPDPolicies, installSPDPoliciesAtStart -->
<!-- source: internal/component/ike/wire/payload_ts.go -- PayloadTS.Validate, PayloadTS.CheckedWriteTo, PayloadTS.WriteTo -->
<!-- source: internal/le/interoplab/ipsec/address_group_subnets.go -- checkResponderAddressGroupSubnets, checkInitiatorAddressGroupSubnets -->
<!-- source: internal/component/config/yang/projection.go -- ProjectionPlan.Project -->
