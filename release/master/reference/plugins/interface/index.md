# `interface` plugin

OS network interface monitoring and management

## At a glance

| Field | Value |
|-------|-------|
| Registry area | Interface |
| Kind | Runtime plugin |
| Source path | `internal/component/iface` |
| YANG modules | 7 |

## Configuration

`interface`

## Dependencies

- Required: [`sysctl`](../sysctl/index.md)
- Optional: [`vpp`](../vpp/index.md)

## Used by

- Required dependency for: [`ddos-detect`](../ddos-detect/index.md), [`flow-export`](../flow-export/index.md), [`iface-dhcp`](../iface-dhcp/index.md), [`iface-ra`](../iface-ra/index.md), [`network-instance`](../network-instance/index.md), [`ospf`](../ospf/index.md), [`rsvp-te`](../rsvp-te/index.md), [`traffic-usage`](../traffic-usage/index.md), [`vrrp`](../vrrp/index.md)
- Optional dependency for: [`connected`](../connected/index.md), [`static`](../static/index.md)

## Startup ordering

Order only when both plugins are selected; never auto-loads a plugin.

- Start after: None
- Starts before: [`bfd`](../bfd/index.md), [`bgp`](../bgp/index.md), [`container`](../container/index.md), [`dhcpserver`](../dhcpserver/index.md), [`imageserver`](../imageserver/index.md), [`isis`](../isis/index.md), [`tftpserver`](../tftpserver/index.md)

## Repository artifacts

Package: `internal/component/iface`

YANG files: `internal/component/iface/yang/ze-iface-api.yang`, `internal/component/iface/yang/ze-iface-cmd.yang`, `internal/component/iface/yang/ze-iface-conf.yang`, `internal/component/iface/yang/ze-iface-interface-cmd.yang`, `internal/component/iface/yang/ze-iface-monitor-cmd.yang`, `internal/component/iface/yang/ze-iface-owned-api.yang`, `internal/component/iface/yang/ze-iface-show-cmd.yang`
Metadata source: `Registration`
