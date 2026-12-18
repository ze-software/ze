# DHCP Server Shared Segment

## Meta

| Field | Value |
|-------|-------|
| Name | DHCP Server Shared Segment |
| Kind | protocol |
| Subsystem | services |
| Scope | partial |
| Scope gaps | option 82 relay agent information, its link-selection sub-option (RFC 3527) and the server identifier override (RFC 5107) are not read, so a relayed request selects its segment by giaddr alone |
| Level | experimental |
| Components | internal/plugins/dhcpserver |
| Real-path tests | test/dhcp/dhcpserver-shared-segment-reservation.ci, test/dhcp/dhcpserver-request-states.ci, test/dhcp/dhcpserver-server-identifier.ci, test/dhcp/dhcpserver-relay-only-subnet.ci, test/dhcp/dhcpserver-no-segment-address.ci |
| Interop | bgp/dhcpv4-server-shared-segment-dhcpcd, topology/lan-services |
| RFCs | rfc2131 |
| Docs | docs/guide/configuration.md |
| Doc review | 2026-11-28: Compared the shared-network guide with resolveSegment, discover, selecting and serverID. Reservations, held addresses and available requested addresses precede fresh allocation. A relay can use the receiving device's primary address for option 54. |
| Defect review | 2026-11-08: no open journal row against internal/plugins/dhcpserver segment selection |

## Description

Several IPv4 subnets served on one LAN segment. The subnets of one `shared-network` share a segment; a request is served from the segment its listen interface is addressed in, or the one holding the relay's `giaddr`. The server first offers the client's reservation, existing binding, or an available address it requested. For a fresh allocation it tries the home subnet first, then the remaining subnets in the order shown in the configuration guide. Option 54 uses the configured `server-identifier` if the receiving interface holds it. Without that setting, it uses an interface address in the chosen subnet, or the interface's primary address for a relay-only subnet. A SELECTING request naming any of the server's addresses on the segment is accepted (RFC 2131 Section 4.1). <!-- source: internal/plugins/dhcpserver/segment.go -- resolveSegment -->
