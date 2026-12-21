# Network instances

## Meta

| Field | Value |
|-------|-------|
| Name | Network instances |
| Kind | daemon |
| Subsystem | config-cli |
| Scope | future |
| Components | internal/core/networkinstance, internal/plugins/networkinstance |
| Docs | docs/architecture/cli/command-namespacing.md |
| Doc review | 2026-12-21: read the VRF section of docs/architecture/cli/command-namespacing.md against the network-instance YANG modules |

## Description

A network instance (VRF) gives a set of interfaces a routing table of its own. Ze runs one, `default`, in the kernel main table, and cannot run a named one. The configuration grammar `network { instance <name> { table <id>; interface [ ... ]; } }` exists, and Ze refuses every config that declares an instance.
<!-- source: internal/plugins/networkinstance/validate.go -- validateNetworkInstanceTree -->
<!-- source: internal/core/networkinstance/registry.go -- NewRegistry, DefaultName, DefaultTableID -->

`show network instance` lists the instances with their kernel table. It answers `default` on every router, with or without a `network` block.
<!-- source: internal/plugins/networkinstance/cmd_show.go -- forwardShowNetworkInstance, handleShowNetworkInstance -->
