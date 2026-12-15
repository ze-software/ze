# Policy Address Groups

## Meta

| Field | Value |
|-------|-------|
| Name | Policy Address Groups |
| Page | docs/guide/configuration.md#address-groups |
| Kind | daemon |
| Scope | partial |
| Scope gaps | Static CIDR groups, typed `port-group`, `interface-group`, `mark-group`, and `mac-group` definitions, empty placeholders, explicit `none`, group inversion, external host projection, LAN DNS resolver and service source access lists, forwarding consumers (firewall terms, policy routes, container `port-blocked`, and WireGuard `allowed-ips`), and BGP, route-policy, MRT, CoPP, and looking-glass consumers (`control-plane-protection bgp trusted-source`, BGP dynamic `range`, `blackhole prefixes`, `policy statement` `when prefix` and `when next-hop`, `policy prefix-list` `prefix`, `mrt peer-filter`, and `looking-glass next-hop-range`) are implemented. Live DNS/URL member sources, dynamic packet-filled groups, and remaining service consumers are tracked in sibling post-release specs. |
| Level | experimental |
| Components | internal/core/policygroup, internal/component/policy, internal/component/config, internal/component/config/yang, internal/component/bgp/blackholecfg, internal/component/bgp/config, internal/component/bgp/plugin, internal/component/bgp/policychain, internal/component/bgp/reactor, internal/component/bgp/plugins/cmd/announce, internal/component/bgp/plugins/filter_community, internal/component/bgp/plugins/filter_prefix, internal/component/bgp/plugins/rib, internal/component/bgp/plugins/rpki, internal/component/firewall, internal/component/lg, internal/plugins/copp, internal/plugins/mrt, internal/plugins/policyroute, internal/plugins/container/network, internal/component/iface |
| Real-path tests | test/parse/address-group-bare-host.ci, test/parse/address-group-host-bits.ci, test/parse/address-group-nested-refused.ci, test/parse/address-group-none-and-empty.ci, test/parse/address-group-zone-refused.ci, test/parse/bgp-address-group-siblings.ci, test/parse/bgp-address-group-startup.ci, test/parse/bgp-host-bits-refused.ci, test/parse/lg-next-hop-range-address-group.ci, test/ui/start-leaves-out-bad-address-group.ci, test/plugin/external-address-group-projection.ci, test/plugin/external-address-group-start.ci, test/plugin/external-address-group-commit.ci, test/plugin/external-address-group-query.ci, test/plugin/external-address-group-restore.ci, test/plugin/bgp-dynamic-range-address-group.ci, test/plugin/blackhole-prefixes-address-group.ci, test/plugin/lg-next-hop-range-address-group.ci, test/plugin/mrt-peer-filter-address-group.ci, test/plugin/policy-statement-address-group.ci, test/plugin/prefix-list-address-group.ci, test/reload/bgp-address-group-recovery.ci, test/reload/prefix-list-address-group-edit.ci, test/firewall/copp-trusted-source-address-group.ci |
| Docs | docs/guide/configuration.md, docs/guide/bgp-policy.md, docs/guide/route-policy.md, docs/guide/firewall.md, docs/guide/mrt-analysis.md, docs/guide/looking-glass.md, docs/guide/policy-routing.md, docs/architecture/config/yang-config-design.md, docs/architecture/core-design.md, docs/architecture/web-interface.md, docs/plugin-development/schema.md |

## Description

Define named reusable lists once under `policy` and reference them as `@<name>`
from any leaf or list key carrying the matching typed typedef:

- `policy address-group <name> { cidr [ ... ]; invert yes; }` (`policy:address-member`)
  for IPv4 and IPv6 addresses and prefixes. Bare hosts normalize to `/32` or
  `/128`, host bits on prefixes and zone identifiers are refused with exact
  repair commands, explicit `none` matches nobody, empty groups can stand
  beside other members as placeholders, and `invert yes` complements each
  represented address family.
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

Forwarding consumers — firewall terms (`source-address`, `destination-address`,
`source-port`, `destination-port`, `input-interface`, `output-interface`),
policy routes (`source-address`, `destination-address`, `source-port`,
`destination-port`), the container `port-blocked` doctor check, and WireGuard
peer `allowed-ips` — read these groups with static commit-only semantics: every
referenced group holds members present in the commit, and sourced groups are
refused at commit. The firewall and policy-routing backends build table-local
kernel sets automatically using the reserved prefixes `pg4_` (IPv4), `pg6_`
(IPv6), `pgp_` (ports), `pgi_` (interfaces), and `pgh_` (SHA-256 fallback when
the generated name would exceed 255 bytes), plus `pg4__empty`/`pg6__empty` for
address leaves resolving to nobody.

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

External plugin modules gain validation, tab completion, and host-projected
resolved prefixes on their own sections with no Go registration.
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- list address-group, list port-group, list interface-group, list mark-group, list mac-group, typedef address-member, port-member, interface-member, mark-member, mac-member -->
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
<!-- source: internal/component/config/yang/projection.go -- ProjectionPlan.Project -->
