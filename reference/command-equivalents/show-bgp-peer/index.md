# `show bgp peer`

Show BGP peers\, or pipe to narrow or expand detail\.

## Ze command

- Registry path: `show bgp peer`
- Usage: `show bgp peer`
- Mode: Read\-only
- Wire method: `ze-bgp:peer-list`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `history`, `rib`
- Answer shape: tab
- Address fields: local\-ip\, peer\, address
- Column order: name\, hostname\, domain\, group\, remote\-as\, state\, peer\-state\, state\-reason\, reason\-detail\, next\-retry\, uptime\; name\, hostname\, domain\, group\, remote\-as\, local\-as\, peer\-type\, router\-id\, state\, peer\-state\, state\-reason\, reason\-detail\, next\-retry\, uptime\, last\-notification\, local\-ip\, timer\, capabilities\, connect\, accept\, messages\, connections\-established\, connections\-dropped\, flap\-count\, connect\-retry\-counter\; peer\, state\, peer\-state\, state\-reason\, reason\-detail\, next\-retry\, negotiation\-complete\, negotiated\; address\, remote\-as\, state\, peer\-state\, state\-reason\, reason\-detail\, next\-retry\, uptime\, updates\-received\, updates\-sent\, keepalives\-received\, keepalives\-sent\, eor\-received\, eor\-sent\, rate\-updates\-received\, rate\-updates\-sent\, rate\-keepalives\-received\, rate\-keepalives\-sent
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save\, match\, count\, first\, last\, display\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `capabilities`: Show negotiated capabilities per peer; `extensive`: Include full peer detail; `limit peer <value>`: Narrow peers by selector; `session-facts`: Project per\-session peer inspection facts in deterministic order; `statistics`: Show per\-peer update statistics with rates
- Pipe aliases: none

Shows configured BGP peers indexed by address\. Without a pipe\, each row is lightweight\: name\, address\, ASN\, session FSM state\, peer lifecycle\, current reason\, uptime\, and when available reason detail and scheduled retry time\. Pipe to \'\| limit peer \<selector\>\' to narrow peers by IP address\, peer name\, AS pattern \(such as as65001\)\, glob\, comma\-separated list\, exclusion\, or \*\. Pipe to \'\| extensive\' for full peer detail\: local ASN\, router ID\, peer type\, receive\/send hold\, keepalive and connect\-retry timers\, connect\/accept flags\, per\-direction message counters\, connect\-retry\-counter\, negotiated capabilities\.paths\-limit and capabilities\.fqdn\, and policies\. Pipe to \'\| capabilities\' for per\-peer negotiated capabilities\, \'\| statistics\' for per\-peer update counters and rates\, or \'\| session\-facts\' for ordered per\-session inspection facts\.

## Arguments

No command-specific arguments listed.

## Mapping intents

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

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
