# Policy Address Groups

## Meta

| Field | Value |
|-------|-------|
| Name | Policy Address Groups |
| Page | docs/guide/configuration.md#address-groups |
| Kind | daemon |
| Scope | partial |
| Scope gaps | Static CIDR groups, empty placeholders, explicit none, group inversion, external host projection, and LAN DNS resolver source access lists are implemented. Forwarding, BGP, remaining service consumers, and live DNS/URL member sources are tracked in sibling post-release specs. |
| Level | experimental |
| Components | internal/core/policygroup, internal/component/policy, internal/component/config/yang |
| Real-path tests | test/parse/address-group-bare-host.ci, test/parse/address-group-host-bits.ci, test/parse/address-group-nested-refused.ci, test/parse/address-group-none-and-empty.ci, test/parse/address-group-zone-refused.ci, test/ui/start-leaves-out-bad-address-group.ci, test/plugin/external-address-group-projection.ci, test/plugin/external-address-group-start.ci, test/plugin/external-address-group-commit.ci, test/plugin/external-address-group-query.ci, test/plugin/external-address-group-restore.ci |
| Docs | docs/guide/configuration.md, docs/guide/route-policy.md, docs/architecture/config/yang-config-design.md, docs/plugin-development/schema.md |

## Description

Define named lists of IPv4 and IPv6 addresses and prefixes once under
`policy { address-group <name> { cidr [ ... ]; } }` and reference them as
`@<name>` from any leaf using the shared `policy:address-member` typedef.
Bare hosts normalize to `/32` or `/128`, host bits on prefixes and zone
identifiers are refused with exact repair commands, explicit `none` matches
nobody, empty groups may stand beside other members as placeholders, and
`invert yes` complements each represented address family. External plugin
modules gain validation, tab completion, and host-projected resolved prefixes
on their own sections with no Go registration.
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- list address-group, typedef address-member -->
<!-- source: internal/core/policygroup/resolve.go -- Resolve, ResolveStatic -->
<!-- source: internal/component/policy/address_group.go -- addressGroupReference, checkEmptyGroups -->
<!-- source: internal/component/config/yang/projection.go -- ProjectionPlan.Project -->
