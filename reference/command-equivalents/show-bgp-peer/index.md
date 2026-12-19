# `show bgp peer`

Show the BGP peers and their sessions\.

## Ze command

- Registry path: `show bgp peer`
- Usage: `show bgp peer`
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
- Command pipes: `depth <value>`: Expand nested structures and lazy peer branches up to depth N; `get <value>`: Extract a nested branch or lazy peer view and re\-root it; `history`: Show FSM state transitions across matched peers; `limit <name|ip|family> <value>`: Narrow peers by name\, remote IP address or address family; `recursive`: Expand all nested structures including lazy peer history and session facts; `session-facts`: Project per\-session peer inspection facts in deterministic order
- Pipe aliases: `capabilities`: Each peer\'s negotiated capabilities\: select name address state capabilities (`select name address state capabilities`); `statistics`: Each peer\'s message statistics and rates\: select name address remote\-as state up\-down statistics (`select name address remote-as state up-down statistics`)

Lists one row for each configured BGP peer in a JSON array\. Each row shows the address\, configured name if present\, session state\, counters\, timers\, messages\, capabilities\, statistics and last notification\. A peer without a running session shows idle and the reason\. \'show bgp peer edge1\' runs as \'show bgp peer \| limit name edge1\'\. The name key accepts a peer selector\, including a configured name\, an IP address or an AS pattern such as as65001\. Use \'\| limit ip 127\.0\.0\.2\' to select a remote IPv4 or IPv6 address and \'\| limit family \<afi\/safi\>\' to narrow by address family\. The server selects the rows before \'\| select\' or \'\| where\'\. \'\| capabilities\' is short for \'\| select name address state capabilities\' and \'\| statistics\' for \'\| select name address remote\-as state up\-down statistics\'\. \'\| history\' and \'\| session\-facts\' show FSM transitions and session facts for the selected peers\. Use \'\| depth \<n\>\' or \'\| recursive\' to expand these branches\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### BGP session summary

Category: BGP

### BGP peer list

Category: BGP

### Detailed BGP peer state

Category: BGP

Each peer row includes full details\. Use \| limit name \<selector\> to narrow the list\.

### Negotiated BGP capabilities for a peer

Category: BGP

Use \| limit name \<selector\> \| capabilities to see the negotiated capabilities of the selected peers\.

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
