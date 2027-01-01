# `firewall` plugin

Packet filter and NAT rules (nftables on Linux)

## At a glance

| Field | Value |
|-------|-------|
| Registry area | Firewall |
| Kind | Runtime plugin |
| Source path | `internal/component/firewall` |
| YANG modules | 3 |

## Configuration

`firewall`, `system/conntrack`

## Dependencies

- Required: None
- Optional: [`vpp`](../vpp/index.md)

## Used by

- Required dependency for: [`anomaly-shape`](../anomaly-shape/index.md), [`copp`](../copp/index.md), [`ddos-local`](../ddos-local/index.md), [`firewall-irr`](../firewall-irr/index.md), [`firewall-wireguard`](../firewall-wireguard/index.md), [`flowspec-firewall`](../flowspec-firewall/index.md), [`ike`](../ike/index.md), [`policy-routes`](../policy-routes/index.md)
- Optional dependency for: [`network-instance`](../network-instance/index.md)

## Startup ordering

Order only when both plugins are selected; never auto-loads a plugin.

- Start after: None
- Starts before: [`bgp`](../bgp/index.md), [`container`](../container/index.md), [`vrrp`](../vrrp/index.md)

## Repository artifacts

Package: `internal/component/firewall`

YANG files: `internal/component/firewall/yang/ze-firewall-api.yang`, `internal/component/firewall/yang/ze-firewall-cmd.yang`, `internal/component/firewall/yang/ze-firewall-conf.yang`
Metadata source: `Registration`
