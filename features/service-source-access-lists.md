# Service Source Access Lists

## Meta

| Field | Value |
|-------|-------|
| Name | Service Source Access Lists |
| Page | docs/guide/source-access-lists.md |
| Kind | daemon |
| Subsystem | mgmt-security |
| Scope | complete |
| Level | experimental |
| Components | internal/core/sourceaccess, internal/component/policy/yang, internal/component/config, internal/component/ssh, internal/component/web, internal/component/api/rest, internal/component/api/grpc, internal/component/gnmi, internal/component/mcp, internal/component/lg, internal/component/telemetry/exporter, internal/component/plugin/ipc, internal/component/bgp/plugins/bmp, internal/component/l2tp, internal/component/l2tp/plugins/authradius, internal/component/firewall/plugins/wireguard, internal/plugins/dnsresolver, internal/plugins/as112, internal/plugins/geodns, internal/plugins/tftpserver, internal/plugins/imageserver |
| Real-path tests | test/firewall/wireguard-source-access.ci, test/parse/source-access-empty-group-beside-members.ci, test/parse/source-access-exposure-unchanged.ci, test/parse/source-access-group-in-use.ci, test/parse/source-access-host-bits.ci, test/parse/source-access-none-beside-member.ci, test/parse/source-access-only-empty-groups.ci, test/parse/source-access-unknown-group.ci, test/parse/wireguard-source-access-backend-mismatch.ci, test/plugin/as112-deny-from.ci, test/plugin/dns-resolver-acl-refused.ci, test/plugin/dns-resolver-deny-from.ci, test/plugin/source-access-address-group.ci, test/plugin/source-access-bmp.ci, test/plugin/source-access-commit-lockout.ci, test/plugin/source-access-dual-stack.ci, test/plugin/source-access-empty-group-beside-member.ci, test/plugin/source-access-empty-group-beside-member-external.ci, test/plugin/source-access-env-listener.ci, test/plugin/source-access-geodns.ci, test/plugin/source-access-gnmi.ci, test/plugin/source-access-grpc.ci, test/plugin/source-access-image-server.ci, test/plugin/source-access-l2tp.ci, test/plugin/source-access-looking-glass.ci, test/plugin/source-access-mcp.ci, test/plugin/source-access-none.ci, test/plugin/source-access-plugin-hub.ci, test/plugin/source-access-prometheus.ci, test/plugin/source-access-radius-coa.ci, test/plugin/source-access-resolver-external.ci, test/plugin/source-access-rest.ci, test/plugin/source-access-ssh.ci, test/plugin/source-access-start-bad-definition.ci, test/plugin/source-access-start-coa-dropped.ci, test/plugin/source-access-start-env-listener-down.ci, test/plugin/source-access-start-host-bits.ci, test/plugin/source-access-start-hub-dropped.ci, test/plugin/source-access-start-malformed.ci, test/plugin/source-access-start-quoted.ci, test/plugin/source-access-start-resolver-empty.ci, test/plugin/source-access-start-unresolved.ci, test/plugin/source-access-tftp.ci, test/plugin/source-access-web.ci, test/plugin/wireguard-source-access-start-refused.ci, test/reload/source-access-reload.ci |
| Docs | docs/guide/source-access-lists.md, docs/guide/configuration.md, docs/guide/monitoring.md, docs/guide/authentication.md, docs/guide/firewall.md, docs/guide/dns-resolver.md, docs/guide/as112.md, docs/architecture/config/yang-config-design.md, docs/architecture/firewall/table-ownership-and-shutdown-flush.md |

## Description

Every client-facing service Ze runs supports `allow-from` and `deny-from` from
the shared `policy:source-access` YANG grouping: SSH, web UI, REST, gRPC, gNMI,
MCP, looking glass, Prometheus exporter, plugin hub, BMP collector, image
server, LAN DNS resolver, AS112, GeoDNS, L2TP, TFTP server, RADIUS CoA/DM, and
WireGuard. Lists accept bare host addresses, canonical CIDR prefixes, lone
`none`, and `@name` references to `policy address-group`. Longest-prefix wins
with deny resolving ties, policy updates swap atomically on reload without
rebinding sockets or dropping established sessions, remote management commits
refuse self-lockout unless confirmed, and WireGuard lists lower into the
reserved firewall table `ze_wireguard_source_access`.
<!-- source: internal/core/sourceaccess/policy.go -- Build, checkLists.lookup -->
<!-- source: internal/core/sourceaccess/listener.go -- Listener.Accept, Listener.SetPolicy -->
<!-- source: internal/core/sourceaccess/commit_guard.go -- CheckCommitLockout -->
<!-- source: internal/component/firewall/plugins/wireguard/table.go -- tableName, buildTables -->
