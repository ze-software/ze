# Network instances

## Meta

| Field | Value |
|-------|-------|
| Name | Network instances |
| Page | docs/guide/network-instances.md |
| Kind | daemon |
| Subsystem | config-cli |
| Scope | partial |
| Scope gaps | Default-only BGP plugins and non-unicast BGP families (`bmp` plugin, `evpn`, `l3vpn`, `flowspec`, `ls-export`, `epe`, `healthcheck`, `watchdog`) in a named instance, default-only services (`REST`, `bus hub`, `as112`, `geodns`, `dns-resolver` listeners, `l2tp`, `BMP receiver`, `DHCP`, `TFTP`) and other outbound clients (`flow-export`, `peeringdb`, `rir`, `update-check`, `archive`, `address-group`, `flowtriq`, `container`, `mcp oauth`) in a named instance, DHCP client in a named instance, firewall rules on an interface of a named instance, cross-VRF route leaking, VPP data plane |
| Level | experimental |
| Components | internal/core/networkinstance, internal/plugins/networkinstance |
| Real-path tests | test/parse/ni-config-refusals.ci, test/parse/vrf-listener-refusals.ci, test/reload/network-instance-reload.ci, test/reload/ni-bfd-rename.ci, test/reload/ni-bgp-local-address.ci, test/reload/ni-bgp-one-restart.ci, test/reload/ni-address-move.ci, test/plugin/ni-static.ci, test/plugin/ni-static-bfd-clients.ci, test/plugin/ni-cli.ci, test/plugin/ni-isis.ci, test/plugin/ni-ospf.ci, test/plugin/ni-bfd-clients.ci, test/plugin/ni-basic.ci, test/plugin/ni-bgp-route-tables.ci, test/plugin/ni-address-detection.ci, test/plugin/ni-address-lost.ci, test/plugin/vrf-bgp-yang-config-validate.ci, test/plugin/vrf-pinned-external-endpoint.ci, test/plugin/commit-lockout-own-listener.ci, test/plugin/listener-closed-by-commit.ci, test/plugin/vrf-listen-variable.ci, test/plugin/vrf-mgmt-listener-device.ci, test/plugin/vrf-mgmt-listener-move.ci, test/plugin/vrf-mgmt-listener.ci, test/plugin/vrf-mgmt-move-confirmed.ci, test/plugin/vrf-mgmt-telemetry.ci |
| Docs | docs/guide/network-instances.md, docs/guide/policy-routing.md, docs/architecture/cli/command-namespacing.md |
| Doc review | 2026-12-27: compared docs/guide/network-instances.md, docs/guide/policy-routing.md, and docs/architecture/cli/command-namespacing.md with `validateNetworkInstanceTree`, `refuseListenerAddresses` (`internal/plugins/networkinstance/listener_address.go`), `RegisterListenerInstances` (`internal/component/config/listener_instance.go`), `ResolveManagementServiceListeners` (`internal/component/config/mgmt_listener_resolve.go`), `Listener` (`internal/core/vrffollow/listener.go`), `WebCertHostsInInstance` / `LoadOrGenerateCertInInstance` (`internal/core/selfcert/selfcert.go`), `judgeSessionListenerCommit` (`cmd/ze/hub/listener_lockout.go`), `parseInstanceStaticRoutes` / `setupBFDLocked` (`internal/plugins/static/`), `isisRuntime` (`internal/plugins/isis/instance.go`), `ospfRuntime` (`internal/plugins/ospf/vrf_runtime.go`), `Reactor` multi-VRF state (`internal/component/bgp/reactor/instance.go`), `validateInstanceBGPBlocks` (`internal/component/bgp/config/instance_validate.go`), `ribPlugin` (`internal/component/bgp/plugins/rib/rib_vrf_runtime.go`), `parseSingleEndpointConfig`, `validateEndpointNetworkInstances`, `enforceEndpointNetworkInstance`, `ze-bgp-conf.yang` (`grouping bgp-instance-config`), `resolveLine`, and `show network instance`. |

## Description

A network instance (VRF) gives a set of interfaces a routing table of its own. Every router runs `default`, in the kernel main table. On Linux with the kernel data plane, `network { instance <name> { table <id>; interface [ ... ]; } }` adds a named one, so two networks on one router stay apart and can use the same addresses. Ze refuses a named instance on VPP, on another system and on a kernel without VRF support.

An instance holds connected networks, static routes (including single-hop BFD next-hop tracking), IS-IS (Level 1 and Level 2, IPv4 and IPv6, with per-instance redistribution and `filter export`), OSPF (OSPFv2 and OSPFv3, with per-instance redistribution, `filter export`, and single-hop BFD), unicast BGP (`ipv4/unicast` and `ipv6/unicast`, with filters, AIGP, TCP-MD5, GTSM, CoPP, BFD, per-instance redistribution including `import connected`, local-address lifecycle, `ZGR2` per-table graceful restart, and single-process VRF-aware BGP plugins), a default route learned from an IPv6 router or a PPPoE session, policy routing, BFD sessions, and links to other instances (`interface cross-connect`). All seven remote management services (SSH, web, looking glass, gRPC, gNMI, MCP, and Prometheus) can listen in a named instance via `network-instance` in their `server` entries (with per-instance self-signed certificates on wildcard web/looking-glass listeners, live move and close on commit, automatic recovery when a VRF device is deleted and recreated, own-listener lockout checks, and instance-preserving listen variables), and outbound management clients (RADIUS, TACACS+, NTP, syslog, `system name-server`, `system irr`, `dns-resolver forward`, RPKI `cache-server`, and BMP sender `collector`) bind to a named instance via `network-instance` without falling back to `default` (with `vrffollow` immediate wake/teardown and `doctor-listener-instance-device` for NTP, RPKI, and BMP, `LogRing` ordered buffering and `vrffollow` wake for syslog, cross-VRF server failover for RADIUS and TACACS+, and instance-scoped `source-address listener` / `source-listener` for `dns-resolver forward`). External plugins and ExaBGP scripts can be pinned to a declared instance through `bus { endpoint <name> { network-instance <vrf>; external { ... } } }`. Non-unicast BGP families (`evpn`, `l3vpn`, `flowspec`, and the other non-unicast families), default-only BGP plugins (`bmp` plugin, `ls-export`, `epe`, `healthcheck`, `watchdog`), firewall rules, and default-only services (REST, `bus hub`, `as112`, `geodns`, `dns-resolver` listeners, `l2tp`, BMP receiver, DHCP, TFTP) still run in the default instance only, and Ze refuses one that targets a named instance or uses an interface of a named instance.
<!-- source: internal/component/ssh/listener_open.go -- openListener -->
<!-- source: internal/component/config/listener_instance.go -- RegisterListenerInstances -->
<!-- source: internal/component/config/mgmt_listener_resolve.go -- ResolveManagementServiceListeners -->
<!-- source: internal/core/vrffollow/listener.go -- Listener -->
<!-- source: internal/core/selfcert/selfcert.go -- WebCertHostsInInstance, LoadOrGenerateCertInInstance -->
<!-- source: cmd/ze/hub/listener_lockout.go -- judgeSessionListenerCommit -->
<!-- source: internal/plugins/networkinstance/listener_address.go -- refuseListenerAddresses -->
<!-- source: internal/plugins/isis/instance.go -- isisRuntime, vrfISIS -->
<!-- source: internal/plugins/ospf/vrf_runtime.go -- ospfRuntime, vrfOSPF -->
<!-- source: internal/component/bgp/reactor/instance.go -- instanceBGPConfig, peerKey, listenerKey -->
<!-- source: internal/component/bgp/config/instance_validate.go -- validateInstanceBGPBlocks, checkInstanceBGPFamilies, checkInstanceBGPPlugins -->
<!-- source: internal/component/bgp/plugins/rib/rib_vrf_runtime.go -- ribPlugin -->
<!-- source: internal/plugins/networkinstance/validate.go -- validateNetworkInstanceTree -->
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- leaf network-instance -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- grouping bgp-instance-config -->
<!-- source: internal/core/networkinstance/registry.go -- NewRegistry, DefaultName, DefaultTableID -->
<!-- source: internal/component/config/source_address.go -- SourceAddressRegistration.SupportsNetworkInstance -->
<!-- source: internal/core/slogutil/syslog.go -- SyslogPendingDevice, WakePendingSyslogInstance -->

`show network instance` lists the instances with their kernel table and their interfaces. It answers `default` on every router, with or without a `network` block, and lists there every configured interface that no instance has, except the loopback.
<!-- source: internal/plugins/networkinstance/cmd_show.go -- forwardShowNetworkInstance, instanceView.rows -->
