# `show bgp peer rib`

Show RIB data for BGP peers\.

## Ze command

- Registry path: `show bgp peer rib`
- Usage: `show bgp peer rib`
- Mode: Read\-only
- Wire method: `ze-bgp:peer-rib`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: peer\, next\-hop
- Column order: peer\, direction\, family\, prefix\, next\-hop\, path\-id\, as\-path\, origin\, local\-preference\, med\, community
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save\, match\, count\, first\, last\, display\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `advertised`: Select advertised routes; `as-path-list <value>`: Select routes permitted by a configured AS\-path list; `aspath <value>`: Filter by AS path\, another spelling of path; `candidates`: Select accepted and locally originated route candidates; `cidr-only`: Select IPv4 unicast routes with non\-classful masks; `community <value>`: Filter by standard community; `community-list <value>`: Select routes permitted by a configured community\-match list; `count`: Count matching routes without serializing rows; `covering <value>`: Received routes whose prefix contains an IP address; `detail <value>`: Show paths for one exact prefix or longest address match; `exact <value>`: Received routes of exactly one prefix; `family <value>`: Filter by AFI\/SAFI; `first <value>`: Take first N routes; `graph`: Render AS\-path topology graph; `histogram`: Count routes by family and prefix length; `last <value>`: Take last N routes; `limit peer <value>`: Narrow routes by peer selector; `match <value>`: Cross\-field structured match; `path <value>`: Filter by AS path; `prefix <value>`: Filter by prefix; `received`: Select received routes; `regexp <value>`: Match an AS\-path regular expression; `sent`: Select advertised routes\, another spelling of advertised; `sent-received`: Select received and advertised routes\, the default; `totals`: Count distinct destinations and individual matching paths
- Pipe aliases: none

Forwards to the RIB plugin so the RIB plugin MUST be loaded for it to answer\. Narrow routes to specific peers with \'\| limit peer \<selector\>\'\. The direction is a pipe operation\: \'\| received\' reads the routes the peer sent to Ze\, \'\| sent\' or \'\| advertised\' the routes Ze sent to it\, and \'\| sent\-received\'\, the default\, both\. The other pipe operations of \'show bgp rib\' apply too\, such as \'\| prefix\'\, \'\| count\' and \'\| first\'\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Routes received from one BGP peer

Category: BGP

### Routes advertised to one BGP peer

Category: BGP

Ze uses pipe filters on the peer RIB command for received and advertised views\.

## Vendor equivalents

### Junos MX
- `show route advertising-protocol bgp <peer>` (verified, junos\-route)
  - Intent: Routes advertised to one BGP peer
- `show route receive-protocol bgp <peer>` (verified, junos\-route)
  - Intent: Routes received from one BGP peer

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
