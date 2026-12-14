# Policy Address Groups

## Meta

| Field | Value |
|-------|-------|
| Name | Policy Address Groups |
| Page | docs/guide/configuration.md#address-groups |
| Kind | daemon |
| Scope | partial |
| Scope gaps | Static CIDR groups, typed `port-group`, `interface-group`, `mark-group`, and `mac-group` definitions, empty placeholders, explicit `none`, group inversion, external host projection, LAN DNS resolver and service source access lists, and forwarding consumers (firewall terms, policy routes, container `port-blocked`, and WireGuard `allowed-ips`) are implemented. BGP, live DNS/URL member sources, and dynamic packet-filled groups are tracked in sibling post-release specs. |
| Level | experimental |
| Components | internal/core/policygroup, internal/component/policy, internal/component/config/yang, internal/component/firewall, internal/plugins/policyroute, internal/plugins/container/network, internal/component/iface |
| Real-path tests | test/parse/address-group-bare-host.ci, test/parse/address-group-host-bits.ci, test/parse/address-group-nested-refused.ci, test/parse/address-group-none-and-empty.ci, test/parse/address-group-zone-refused.ci, test/ui/start-leaves-out-bad-address-group.ci, test/plugin/external-address-group-projection.ci, test/plugin/external-address-group-start.ci, test/plugin/external-address-group-commit.ci, test/plugin/external-address-group-query.ci, test/plugin/external-address-group-restore.ci |
| Docs | docs/guide/configuration.md, docs/guide/route-policy.md, docs/guide/firewall.md, docs/guide/policy-routing.md, docs/architecture/config/yang-config-design.md, docs/plugin-development/schema.md |

## Description

Define named reusable lists once under `policy` and reference them as `@<name>`
from any leaf carrying the matching typed typedef:

- `policy address-group <name> { cidr [ ... ]; invert yes; }` (`policy:address-member`)
  for IPv4 and IPv6 addresses and prefixes. Bare hosts normalize to `/32` or
  `/128`, host bits on prefixes and zone identifiers are refused with exact
  repair commands, explicit `none` matches nobody, empty groups may stand
  beside other members as placeholders, and `invert yes` complements each
  represented address family.
- `policy port-group <name> { port [ ... ]; }` (`policy:port-member`) for
  decimal ports and inclusive ranges (`1-65535`).
- `policy interface-group <name> { interface [ ... ]; }` (`policy:interface-member`)
  for exact Linux interface names (`1-15` bytes, no `*` wildcard).
- `policy mark-group <name> { mark [ ... ]; }` (`policy:mark-member`) for
  unsigned 32-bit decimal or `0x` hexadecimal marks without masks (definition
  only; no firewall match reads it yet).
- `policy mac-group <name> { mac [ ... ]; }` (`policy:mac-member`) for
  six-octet colon-separated hexadecimal MAC addresses (definition only; no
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
address leaves resolving to nobody. External plugin modules gain validation,
tab completion, and host-projected resolved prefixes on their own sections with
no Go registration.
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- list address-group, list port-group, list interface-group, list mark-group, list mac-group, typedef address-member, port-member, interface-member, mark-member, mac-member -->
<!-- source: internal/core/policygroup/resolve.go -- Resolve, ResolveStatic -->
<!-- source: internal/core/policygroup/typed.go -- ResolvePort, ResolveInterface, KindPort, KindInterface, KindMark, KindMAC -->
<!-- source: internal/component/policy/address_group.go -- addressGroupReference, checkEmptyGroups -->
<!-- source: internal/component/policy/typed_group.go -- portGroupReference, interfaceGroupReference, markGroupReference, macGroupReference -->
<!-- source: internal/component/firewall/policy_group.go -- GroupSetPrefixIPv4, GroupSetPrefixIPv6, GroupSetPrefixPort, GroupSetPrefixInterface, GroupSetPrefixHash, GroupSetName -->
<!-- source: internal/component/config/yang/projection.go -- ProjectionPlan.Project -->
