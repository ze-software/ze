# `show bgp peer`

Show the BGP peers and their sessions\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show bgp peer`
- Registry path: `show bgp peer`
- Mode: Read\-only
- Wire method: `ze-bgp:peers`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: address\, local\-ip
- Column order: address\, name\, remote\-as\, peer\-type\, state\, peer\-state\, state\-reason\, reason\-detail\, next\-retry\, administrative\-down\, family\-negotiated\, up\-down\, established\-at\, bgp\-version\, local\-as\, router\-id\, uptime\, hostname\, domain\, description\, group\, state\-changed\, last\-error\, messages\-received\, messages\-sent\, session\-messages\-received\, session\-messages\-sent\, incoming\-queue\-updates\, outgoing\-queue\-work\-items\, outgoing\-buffer\-bytes\, accepted\-prefixes\, sent\-prefixes\, routes\-received\, routes\-accepted\, routes\-sent\, updates\-received\, updates\-sent\, keepalives\-received\, keepalives\-sent\, eor\-received\, eor\-sent\, connections\-established\, connections\-dropped\, flap\-count\, connect\-retry\-counter\, connect\, accept\, timers\, messages\, capabilities\, statistics
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `depth <value>`: Expand nested structures and lazy peer branches up to depth N; `get <value>`: Extract a nested branch or lazy peer view and re\-root it; `history`: Show FSM state transitions across matched peers; `limit <name|ip|asn|family> <value>`: Narrow peers by name\, remote IP address\, remote AS or address family; `recursive`: Expand all nested structures including lazy peer history and session facts; `session-facts`: Project per\-session peer inspection facts in deterministic order
- Pipe aliases: `capabilities`: Each peer\'s negotiated capabilities\: select name address state capabilities (`select name address state capabilities`); `statistics`: Each peer\'s message statistics and rates\: select name address remote\-as state up\-down statistics (`select name address remote-as state up-down statistics`)

Lists one row for each configured BGP peer in a JSON array\. Each row shows the address\, configured name if present\, session state\, counters\, timers\, messages\, capabilities\, statistics and last notification\. A peer without a running session shows idle and the reason\. \'show bgp peer edge1\' runs as \'show bgp peer \| limit name edge1\'\. Use \'\| limit name as65001\' for a peer named as65001 and \'\| limit asn 65001\' for peers whose remote AS is 65001\. The asn key accepts decimal and asdot\. Use \'\| limit ip 127\.0\.0\.2\' for a remote IPv4 or IPv6 address\. The short form \'show bgp peer 127\.0\.0\.2\' selects the same address\. The ip key also accepts comma\-separated addresses\, IPv4 patterns such as 192\.0\.2\.\* and \* for all peers\. Prefix a name\, address or pattern with \! to exclude it\. Use \'\| limit family \<afi\/safi\>\' for an address family\. Each row must match every limit\. The server selects the rows before \'\| select\' or \'\| where\'\. \'\| capabilities\' is short for \'\| select name address state capabilities\' and \'\| statistics\' for \'\| select name address remote\-as state up\-down statistics\'\. \'\| history\' and \'\| session\-facts\' show FSM transitions and session facts for the selected peers\. Use \'\| depth \<n\>\' or \'\| recursive\' to expand these branches\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### List BGP peers and their session states

Category: BGP

Ze lists every configured peer\, whatever its address family\. The VyOS command covers IPv4\. For the router figures above the peers\, use show bgp \| summary\.

### Show everything about one BGP peer

Category: BGP

`show bgp peer | limit ip <peer>`

Ze also selects a peer by its configured name with \| limit name \<name\>\, or by its remote AS with \| limit asn \<asn\>\.

### Show the capabilities negotiated with one BGP peer

Category: BGP

`show bgp peer | limit ip <peer> | capabilities`

The vendor commands show the capabilities among the rest of the neighbor detail\.

## Vendor equivalents

### Junos MX
- `show bgp neighbor <peer>` (verified, junos\-bgp\-neighbor)
  - Intent: Show everything about one BGP peer
- `show bgp summary` (verified, junos\-bgp\-summary)
  - Intent: List BGP peers and their session states

### IOS XR
- `show bgp neighbors <peer>` (verified, iosxr\-bgp\-tasks)
  - Intent: Show everything about one BGP peer
- `show bgp summary` (verified, iosxr\-bgp\-tasks)
  - Intent: List BGP peers and their session states

### SR OS
- `show router bgp neighbor <peer>` (verified, nokia\-cmst\-n)
  - Intent: Show everything about one BGP peer
- `show router bgp summary` (verified, nokia\-bgp\-show)
  - Intent: List BGP peers and their session states

### VyOS
- `show bgp ipv4 neighbors <peer>` (verified, vyos\-bgp)
  - Intent: Show everything about one BGP peer
- `show bgp ipv4 summary` (verified, vyos\-bgp)
  - Intent: List BGP peers and their session states
