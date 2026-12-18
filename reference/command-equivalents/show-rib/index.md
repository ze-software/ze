# `show rib`

Show every path each protocol offered the Loc\-RIB\.

## Ze command

- Registry path: `show rib`
- Usage: `show rib`
- Mode: Read\-only
- Wire method: `ze-sysrib:show-rib`
- Backends: any backend
- Task support: required: the MCP server always answers with a task handle
- Subcommands: `nexthop`, `rpf`
- Answer shape: tab
- Address fields: prefix\, next\-hop
- Column order: prefix\, family\, protocol\, selected\, next\-hop\, interface\, distance\, metric\, age\, table\, route\-type\, hidden\, hidden\-reason\, ecmp\-paths
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `best`: Show the selected rows\: the path the RIB selected for each prefix and its equal\-cost members; `ecmp`: Show the selected rows of the prefixes that forward over equal\-cost paths; `hidden`: Show the paths an import chain hid\, with the chain that hid each; `histogram`: Count the prefixes by prefix length for each family; `limit <protocol|family|longest-match|covering|next-hop|exact|longer|prefix|table> <value>`: Narrow the routes by protocol\, family\, longest match\, covering address\, next hop\, exact prefix\, longer prefixes\, prefix text\, or routing table; `totals`: Count the rows\, prefixes and selected rows by protocol and family
- Pipe aliases: none
- Protocol pipes: `limit <peer|asn|path|regexp|community|community-list|as-path-list|origin|rpki|stale> <value>` (protocol `bgp`): Keys the protocol bgp adds to \| limit; `received` (protocol `bgp`): Select received routes\, the default; `advertised` (protocol `bgp`): Select advertised routes; `sent-received` (protocol `bgp`): Select received and advertised routes; `candidates` (protocol `bgp`): Select accepted and locally originated route candidates; `reason` (protocol `bgp`): Explain best\-path selection \(RFC 4271 Section 9\.1\.2\); `adj-rib-in` (protocol `bgp`): Show raw Adj\-RIB\-In routes from bgp\-adj\-rib\-in; `pre-policy` (protocol `bgp`): Show pre\-import routes retained by bgp\-adj\-rib\-in; `status` (protocol `bgp`): Show RIB or Adj\-RIB\-In status\, peer counts\, and graceful restart state; `summary` (protocol `bgp`): Show compact RIB totals without dumping routes; `count` (protocol `bgp`): Count matching routes without serializing rows; `first <value>` (protocol `bgp`): Take first N routes; `last <value>` (protocol `bgp`): Take last N routes; `match <value>` (protocol `bgp`): Cross\-field structured match; `depth <value>` (protocol `bgp`): Expand nested structures and route provenance up to depth N; `recursive` (protocol `bgp`): Expand all nested structures including route provenance; `cidr-only` (protocol `bgp`): Select IPv4 unicast routes with non\-classful masks; `graph` (protocol `bgp`): Render AS\-path topology graph; `limit <peer|asn|path|regexp|community> <value>` (protocol `bmp`): Keys the protocol bmp adds to \| limit; `status` (protocol `bmp`): Show BMP RIB status and route counts; `summary` (protocol `bmp`): Show compact BMP RIB totals without dumping routes; `count` (protocol `bmp`): Count matching BMP routes without serializing rows; `graph` (protocol `bmp`): Render AS\-path topology graph; `fast-reroute` (protocol `ospf`): Show each OSPF primary next hop with the LFA or TI\-LFA backup SPF computed for it \(RFC 5286\); `skipped` (protocol `static`): Show the static routes the plugin could not program\, each with the reason

Lists every path a protocol offered the Loc\-RIB\, one row per path and per equal\-cost next hop\: the selected paths and their equal\-cost members\, the paths standing by and the paths an import chain hid\, each marked selected or hidden\, a hidden path with the chain that hid it\. \| best keeps the selected rows\, \| hidden the hidden ones and \| ecmp the selected rows of equal\-cost groups\. One word typed after the command is an address \(the longest match\)\, a prefix\, the start of a prefix or a registered protocol\, run as the \| limit key that takes it\; any other word is refused\. The words rpf and nexthop are the child commands below\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Routes received from one BGP peer

Category: BGP

Ze lists routes received from a BGP peer with show rib bgp \| limit peer \<peer\> \| received \(short for show rib \| limit protocol bgp \| limit peer \<peer\> \| received\)\.

### Routes advertised to one BGP peer

Category: BGP

Ze names the peer and the view with pipes\: show rib bgp \| limit peer \<peer\> \| received for the routes received from it\, \| advertised for the routes advertised to it\.

### Best BGP routes

Category: BGP

Ze lists best BGP routes with show rib bgp \| best \(short for show rib \| limit protocol bgp \| best\)\.

### BGP route for a prefix

Category: BGP

Ze narrows BGP routes by prefix with show rib bgp \| limit prefix \<prefix\> \(add \| best for the best path\)\.

### Static route configuration or state

Category: Routing

Ze lists static routes as one protocol of its route table\: show rib static\, the short form of show rib \| limit protocol static\.

### IS\-IS neighbors\, database\, routes\, and interfaces

Category: Routing protocols

IS\-IS routes are one protocol of the route table\: show rib isis\, the short form of show rib \| limit protocol isis\.

## Vendor equivalents

### Junos MX
- `show route <prefix> protocol bgp` (verified, junos\-route)
  - Intent: BGP route for a prefix
- `show route advertising-protocol bgp <peer>` (verified, junos\-route)
  - Intent: Routes advertised to one BGP peer
- `show route protocol bgp` (verified, junos\-route)
  - Intent: Best BGP routes
- `show route receive-protocol bgp <peer>` (verified, junos\-route)
  - Intent: Routes received from one BGP peer

### IOS XR
- `show bgp ipv4 unicast` (verified, iosxr\-bgp\-commands)
  - Intent: Best BGP routes
- `show bgp ipv4 unicast <prefix>` (verified, iosxr\-bgp\-commands)
  - Intent: BGP route for a prefix

### SR OS

No equivalent listed.

### VyOS
- `show ip bgp <prefix>` (legacy, vyos\-bgp)
  - Intent: BGP route for a prefix
