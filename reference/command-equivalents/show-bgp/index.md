# `show bgp`

BGP peers\, sessions\, RIB\, and protocol tools\.

## Ze command

- Registry path: `show bgp`
- Usage: `show bgp`
- Mode: Read\-only
- Wire method: `ze-bgp:overview`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `decode`, `encode`, `family`, `health`, `irr`, `peer`, `reject-asn`, `rib`, `update-delay`
- Answer shape: tab
- Address fields: address\, peer
- Column order: address\, name\, hostname\, domain\, description\, group\, remote\-as\, peer\-type\, state\, peer\-state\, state\-reason\, reason\-detail\, next\-retry\, administrative\-down\, family\-negotiated\, up\-down\, established\-at\, bgp\-version\, local\-as\, uptime\, state\-changed\, last\-error\, messages\-received\, messages\-sent\, session\-messages\-received\, session\-messages\-sent\, incoming\-queue\-updates\, outgoing\-queue\-work\-items\, outgoing\-buffer\-bytes\, accepted\-prefixes\, sent\-prefixes\, routes\-received\, routes\-accepted\, routes\-sent\, updates\-received\, updates\-sent\, keepalives\-received\, keepalives\-sent\, eor\-received\, eor\-sent\, connections\-established\, connections\-dropped\; router\-id\, local\-as\, uptime\, peers\-configured\, peers\-established\, family\, peers\-in\-family\, table\-version\, rib\-entries\, rib\-record\-bytes\, peer\-record\-bytes\, peer\-outgoing\-buffer\-bytes\, peers\; peer\, state\, peer\-state\, state\-reason\, reason\-detail\, next\-retry\, negotiation\-complete\, negotiated\; address\, remote\-as\, state\, peer\-state\, state\-reason\, reason\-detail\, next\-retry\, uptime\, updates\-received\, updates\-sent\, keepalives\-received\, keepalives\-sent\, eor\-received\, eor\-sent\, rate\-updates\-received\, rate\-updates\-sent\, rate\-keepalives\-received\, rate\-keepalives\-sent
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save\, match\, count\, first\, last\, display\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `capabilities`: Show negotiated capabilities per peer; `statistics`: Show per\-peer update statistics with rates
- Pipe aliases: `peers`: The peer rows\, without the aggregate fields (`display peers`); `summary`: Router statistics and a compact per\-peer session table (`display address name remote-as bgp-version state peer-state state-reason up-down established-at messages-received messages-sent incoming-queue-updates outgoing-queue-work-items outgoing-buffer-bytes accepted-prefixes sent-prefixes administrative-down family-negotiated description router-id local-as uptime family peers-configured peers-established peers-in-family table-version rib-entries rib-record-bytes peer-record-bytes peer-outgoing-buffer-bytes peers`)

Lists the router and every configured peer\. The summary pipe shows session status and route counts\. Use the family command to limit the view to one address family\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### BGP session summary

Category: BGP

## Vendor equivalents

### Junos MX
- `show bgp summary` (verified, junos\-bgp\-summary)
  - Intent: BGP session summary

### IOS XR
- `show bgp ipv4 unicast summary` (verified, iosxr\-bgp\-commands)
  - Intent: BGP session summary
- `show bgp summary` (verified, iosxr\-bgp\-commands)
  - Intent: BGP session summary

### SR OS
- `show router bgp summary` (verified, nokia\-bgp\-show)
  - Intent: BGP session summary

### VyOS
- `show bgp ipv4 summary` (verified, vyos\-bgp)
  - Intent: BGP session summary
- `show ip bgp summary` (legacy, vyos\-bgp)
  - Intent: BGP session summary
