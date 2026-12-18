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
- Command pipes: `depth <value>`: Expand nested structures and lazy peer branches up to depth N; `get <value>`: Extract a nested branch or lazy peer view and re\-root it; `history`: Show FSM state transitions across matched peers; `limit <peer|family> <value>`: Narrow peers by selector or address family; `recursive`: Expand all nested structures including lazy peer history and session facts; `session-facts`: Project per\-session peer inspection facts in deterministic order
- Pipe aliases: `capabilities`: Each peer\'s negotiated capabilities\: select name address state capabilities (`select name address state capabilities`); `statistics`: Each peer\'s message statistics and rates\: select name address remote\-as state up\-down statistics (`select name address remote-as state up-down statistics`)

Lists the BGP peers as rows\, a JSON array\, one row for every configured peer\, each holding address and the configured name under name beside the session state\, counters and nested timers\, messages\, capabilities\, statistics\, and last\-notification branches\; a configured peer with no running session is a row in state idle with the reason it is not running\. One word typed after the command selects peers\: \'show bgp peer edge1\' runs as \'show bgp peer \| limit peer edge1\'\. Pipe to \'\| limit peer \<selector\>\' or \'\| limit family \<afi\/safi\>\' to narrow on the server\; \'\| select\'\, \'\| where\' and the other row operators act on the rows\; \'\| capabilities\' is short for \'\| select name address state capabilities\' and \'\| statistics\' for \'\| select name address remote\-as state up\-down statistics\'\; \'\| history\' and \'\| session\-facts\' work out the FSM transitions and the session facts of the selected peers\; \'\| depth \<n\>\' or \'\| recursive\' expand the lazy history and session\-facts branches\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### BGP session summary

Category: BGP

### BGP peer list

Category: BGP

### Detailed BGP peer state

Category: BGP

Use \| extensive \(and \| limit peer \<selector\>\) for detailed peer state\.

### Negotiated BGP capabilities for a peer

Category: BGP

Use \| capabilities \(and \| limit peer \<selector\>\) for negotiated BGP capabilities\.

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
