# `show bgp family`

Show the BGP peer overview for one address family\.

## Ze command

- Registry path: `show bgp family`
- Usage: `show bgp family <afi> <safi>`
- Mode: Read\-only
- Wire method: `ze-bgp:overview-family`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: address
- Column order: address\, name\, hostname\, domain\, description\, group\, remote\-as\, peer\-type\, fsm\-state\, administrative\-down\, family\-negotiated\, up\-down\, established\-at\, bgp\-version\, local\-as\, state\, uptime\, state\-changed\, last\-error\, messages\-received\, messages\-sent\, session\-messages\-received\, session\-messages\-sent\, incoming\-queue\-updates\, outgoing\-queue\-work\-items\, outgoing\-buffer\-bytes\, accepted\-prefixes\, sent\-prefixes\, routes\-received\, routes\-accepted\, routes\-sent\, updates\-received\, updates\-sent\, keepalives\-received\, keepalives\-sent\, eor\-received\, eor\-sent\, connections\-established\, connections\-dropped\; router\-id\, local\-as\, uptime\, peers\-configured\, peers\-established\, family\, peers\-in\-family\, table\-version\, rib\-entries\, rib\-record\-bytes\, peer\-record\-bytes\, peer\-outgoing\-buffer\-bytes\, peers
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save\, match\, count\, first\, last\, display\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: `peers`: The peer rows\, without the aggregate fields (`display peers`); `summary`: Router statistics and a compact per\-peer session table (`display address name remote-as bgp-version fsm-state up-down established-at messages-received messages-sent incoming-queue-updates outgoing-queue-work-items outgoing-buffer-bytes accepted-prefixes sent-prefixes administrative-down family-negotiated description router-id local-as uptime family peers-configured peers-established peers-in-family table-version rib-entries rib-record-bytes peer-record-bytes peer-outgoing-buffer-bytes peers`)

Lists sessions configured to carry the selected AFI and SAFI\, including peers whose sessions are down or have not negotiated that family\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `afi` | string | yes | any value of this type | Address family name\. | Registered address family identifier\, such as ipv4\, ipv6 or l2vpn\. |
| `safi` | string | yes | any value of this type | Subsequent address family name\. | Registered subsequent address family\, such as unicast or evpn\. |

## Mapping intents

No vendor equivalent has been curated yet for this Ze command.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
