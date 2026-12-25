# Network instances

## Meta

| Field | Value |
|-------|-------|
| Name | Network instances |
| Page | docs/guide/network-instances.md |
| Kind | daemon |
| Subsystem | config-cli |
| Scope | partial |
| Scope gaps | BGP in a named instance, BFD for static routes and services other than SSH in a named instance, DHCP client in a named instance, firewall rules on an interface of a named instance, cross-VRF route leaking, VPP data plane |
| Level | experimental |
| Components | internal/core/networkinstance, internal/plugins/networkinstance |
| Real-path tests | test/parse/ni-config-refusals.ci, test/reload/network-instance-reload.ci, test/plugin/ni-static.ci, test/plugin/ni-cli.ci, test/plugin/ni-isis.ci |
| Docs | docs/guide/network-instances.md, docs/guide/policy-routing.md, docs/architecture/cli/command-namespacing.md |
| Doc review | 2026-12-24: compared docs/guide/network-instances.md and docs/architecture/cli/command-namespacing.md with the config check (`validateNetworkInstanceTree`), the static routes of an instance (`parseInstanceStaticRoutes`), the reading of a command line (`resolveLine`) and `show network instance`. `ni-static.ci` and `ni-cli.ci` create instances on a Linux kernel; the two other tests prove the refusals and the row of `default` |

## Description

A network instance (VRF) gives a set of interfaces a routing table of its own. Every router runs `default`, in the kernel main table. On Linux with the kernel data plane, `network { instance <name> { table <id>; interface [ ... ]; } }` adds a named one, so two networks on one router stay apart and can use the same addresses. Ze refuses a named instance on VPP, on another system and on a kernel without VRF support.

An instance holds connected networks, static routes, IS-IS (Level 1 and Level 2, IPv4 and IPv6, with per-instance redistribution and `filter export`), OSPF (OSPFv2 and OSPFv3, with per-instance redistribution, `filter export`, and single-hop BFD), a default route learned from an IPv6 router or a PPPoE session, policy routing, BFD sessions, and links to other instances (`interface cross-connect`). SSH can listen in an instance, with `network-instance` in its `server` entry. BGP, firewall rules, and the other services of the router run in the default instance only, and Ze refuses one that uses an interface of a named instance.
<!-- source: internal/component/ssh/listener_open.go -- openListener -->
<!-- source: internal/plugins/isis/instance.go -- isisRuntime, vrfISIS -->
<!-- source: internal/plugins/ospf/vrf_runtime.go -- ospfRuntime, vrfOSPF -->
<!-- source: internal/plugins/networkinstance/validate.go -- validateNetworkInstanceTree -->
<!-- source: internal/core/networkinstance/registry.go -- NewRegistry, DefaultName, DefaultTableID -->

`show network instance` lists the instances with their kernel table and their interfaces. It answers `default` on every router, with or without a `network` block, and lists there every configured interface that no instance has, except the loopback.
<!-- source: internal/plugins/networkinstance/cmd_show.go -- forwardShowNetworkInstance, instanceView.rows -->
