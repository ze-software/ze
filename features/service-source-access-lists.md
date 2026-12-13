# Service Source Access Lists

## Meta

| Field | Value |
|-------|-------|
| Name | Service Source Access Lists |
| Page | docs/guide/source-access-lists.md |
| Kind | daemon |
| Scope | partial |
| Scope gaps | The LAN DNS resolver uses the shared lists. Other services are covered by spec-service-source-access-lists. |
| Level | experimental |
| Components | internal/core/sourceaccess, internal/plugins/dnsresolver, internal/component/policy/yang |
| Real-path tests | test/plugin/dns-resolver-deny-from.ci, test/plugin/source-access-resolver-external.ci, test/parse/source-access-unknown-group.ci, test/parse/source-access-empty-group-beside-members.ci |
| Docs | docs/guide/source-access-lists.md, docs/guide/dns-resolver.md, docs/architecture/dns/lan-resolver.md |

## Description

The LAN DNS resolver checks each query against `allow-from` and `deny-from`.
Both lists take hosts, networks and named address groups. The longest match
wins and a tie denies access. A group change takes effect on the next query.
<!-- source: internal/plugins/dnsresolver/server.go -- resolver.admit -->
