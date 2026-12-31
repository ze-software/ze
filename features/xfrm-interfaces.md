# XFRM Interfaces

## Meta

| Field | Value |
|-------|-------|
| Name | XFRM Interfaces |
| Kind | daemon |
| Subsystem | ipsec |
| Scope | complete |
| Level | experimental |
| Components | internal/plugins/iface/netlink/xfrm_linux.go |
| Real-path tests | test/plugin/show-mtu-oversized-tunnels.ci, test/ui/doctor-ipsec-xfrm.ci |
| Interop | ipsec/mtu-tunnel-sizing-strongswan |
| Docs | docs/guide/ipsec.md |
| Doc review | 2026-12-31: `createXFRM`, the mandatory `if-id` leaf and the guide's section on XFRM interfaces match the description, on the kernel backend only. Earlier, 2026-11-28: Compared CreateXFRM in internal/plugins/iface/netlink/xfrm_linux.go and RequiresForwardPolicy in the IKE Linux dataplane with the guide’s per-interface policy database. Clarified what supplies protection. |
| Defect review | 2026-10-07: spec-ipsec-vti-bind-installs-if-id-zero is stale; journal rows naming a Component, not each re-verified here: unwired-feature.md:13 |
| Extra criteria | supported: each journal row naming a Component re-verified as fixed or not a defect = none yet |

## Description

Route-based IPsec via XFRM interfaces (`interface { xfrm <name> { if-id <N> } }`). The interface is created and deleted via netlink. To protect traffic, route it through the interface and bind an IPsec Child SA with matching policies to its interface ID. <!-- source: internal/plugins/iface/netlink/xfrm_linux.go -- XFRM interface lifecycle -->
