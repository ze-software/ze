# Network instances

## Meta

| Field | Value |
|-------|-------|
| Name | Network instances |
| Page | docs/guide/network-instances.md |
| Kind | daemon |
| Subsystem | config-cli |
| Scope | partial |
| Scope gaps | Live BGP sessions in a named instance (schema and plugin-host VRF foundation only; live sessions land in `4e-2+`), BFD for static routes and services other than SSH in a named instance, DHCP client in a named instance, firewall rules on an interface of a named instance, cross-VRF route leaking, VPP data plane |
| Level | experimental |
| Components | internal/core/networkinstance, internal/plugins/networkinstance |
| Real-path tests | test/parse/ni-config-refusals.ci, test/reload/network-instance-reload.ci, test/plugin/ni-static.ci, test/plugin/ni-cli.ci, test/plugin/ni-isis.ci, test/plugin/ni-ospf.ci, test/plugin/ni-bfd-clients.ci, test/plugin/vrf-bgp-yang-config-validate.ci, test/plugin/vrf-pinned-external-endpoint.ci |
| Docs | docs/guide/network-instances.md, docs/guide/policy-routing.md, docs/architecture/cli/command-namespacing.md |
| Doc review | 2026-12-26: compared docs/guide/network-instances.md, docs/guide/policy-routing.md, and docs/architecture/cli/command-namespacing.md with `validateNetworkInstanceTree`, `parseInstanceStaticRoutes`, `isisRuntime` (`internal/plugins/isis/instance.go`), `ospfRuntime` (`internal/plugins/ospf/vrf_runtime.go`), `parseSingleEndpointConfig`, `validateEndpointNetworkInstances`, `enforceEndpointNetworkInstance`, `ze-bgp-conf.yang` (`grouping bgp-instance-config`), `resolveLine`, and `show network instance`. `ni-static.ci`, `ni-cli.ci`, `ni-isis.ci`, `ni-isis-frr`, `ni-ospf.ci`, `ni-bfd-clients.ci`, `ni-ospf-frr`, `vrf-bgp-yang-config-validate.ci`, and `vrf-pinned-external-endpoint.ci` prove named instances with static, IS-IS, OSPF, BFD clients, shared `/network/instance/*/bgp` YANG validation, and VRF-pinned external bus endpoints on a Linux kernel. |

## Description

A network instance (VRF) gives a set of interfaces a routing table of its own. Every router runs `default`, in the kernel main table. On Linux with the kernel data plane, `network { instance <name> { table <id>; interface [ ... ]; } }` adds a named one, so two networks on one router stay apart and can use the same addresses. Ze refuses a named instance on VPP, on another system and on a kernel without VRF support.

An instance holds connected networks, static routes, IS-IS (Level 1 and Level 2, IPv4 and IPv6, with per-instance redistribution and `filter export`), OSPF (OSPFv2 and OSPFv3, with per-instance redistribution, `filter export`, and single-hop BFD), a default route learned from an IPv6 router or a PPPoE session, policy routing, BFD sessions, and links to other instances (`interface cross-connect`). SSH can listen in an instance, with `network-instance` in its `server` entry. External plugins and ExaBGP scripts can be pinned to a declared instance via `bus { endpoint <name> { network-instance <vrf>; external { ... } } }`, and `/network/instance/*/bgp` shares BGP's YANG schema grouping (`grouping bgp-instance-config` plus per-VRF sub-plugin augments) as the plugin-host foundation; live multi-VRF BGP sessions land in `4e-2+`, so active BGP peering, firewall rules, and the other services of the router still run in the default instance only, and Ze refuses one that uses an interface of a named instance.
<!-- source: internal/component/ssh/listener_open.go -- openListener -->
<!-- source: internal/plugins/isis/instance.go -- isisRuntime, vrfISIS -->
<!-- source: internal/plugins/ospf/vrf_runtime.go -- ospfRuntime, vrfOSPF -->
<!-- source: internal/plugins/networkinstance/validate.go -- validateNetworkInstanceTree -->
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- leaf network-instance -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- grouping bgp-instance-config -->
<!-- source: internal/core/networkinstance/registry.go -- NewRegistry, DefaultName, DefaultTableID -->

`show network instance` lists the instances with their kernel table and their interfaces. It answers `default` on every router, with or without a `network` block, and lists there every configured interface that no instance has, except the loopback.
<!-- source: internal/plugins/networkinstance/cmd_show.go -- forwardShowNetworkInstance, instanceView.rows -->
