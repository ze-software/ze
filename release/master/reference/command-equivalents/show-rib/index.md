# `show rib`

Show every path each protocol offered the Loc\-RIB\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show rib`
- Registry path: `show rib`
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
- Command pipes: `best`: Show the selected rows\: the path the RIB selected for each prefix and its equal\-cost members; `ecmp`: Show the selected rows of the prefixes that forward over equal\-cost paths; `hidden`: Show the paths an import chain hid\, with the chain that hid each; `histogram`: Count the prefixes by prefix length for each family; `limit <protocol|family|longest-match|covering|next-hop|exact|longer|prefix|table|table-id> <value>`: Narrow the routes by protocol\, family\, longest match\, covering address\, next hop\, exact prefix\, longer prefixes\, prefix text\, routing table\, or routing table number; `totals`: Count the rows\, prefixes and selected rows by protocol and family
- Pipe aliases: none
- Protocol pipes: `limit <peer|asn|path|regexp|community|community-list|as-path-list|origin|rpki|stale> <value>` (protocol `bgp`): Keys the protocol bgp adds to \| limit; `received` (protocol `bgp`): Select received routes\, the default; `advertised` (protocol `bgp`): Select advertised routes; `sent-received` (protocol `bgp`): Select received and advertised routes; `candidates` (protocol `bgp`): Select accepted and locally originated route candidates; `reason` (protocol `bgp`): Explain best\-path selection \(RFC 4271 Section 9\.1\.2\); `adj-rib-in` (protocol `bgp`): Show raw Adj\-RIB\-In routes from bgp\-adj\-rib\-in; `pre-policy` (protocol `bgp`): Show pre\-import routes retained by bgp\-adj\-rib\-in; `status` (protocol `bgp`): Show RIB or Adj\-RIB\-In status\, peer counts\, and graceful restart state; `summary` (protocol `bgp`): Show compact RIB totals without dumping routes; `count` (protocol `bgp`): Count matching routes without serializing rows; `first <value>` (protocol `bgp`): Take first N routes; `last <value>` (protocol `bgp`): Take last N routes; `match <value>` (protocol `bgp`): Cross\-field structured match; `depth <value>` (protocol `bgp`): Expand nested structures and route provenance up to depth N; `recursive` (protocol `bgp`): Expand all nested structures including route provenance; `cidr-only` (protocol `bgp`): Select IPv4 unicast routes with non\-classful masks; `graph` (protocol `bgp`): Render AS\-path topology graph; `limit <peer|asn|path|regexp|community> <value>` (protocol `bmp`): Keys the protocol bmp adds to \| limit; `status` (protocol `bmp`): Show BMP RIB status and route counts; `summary` (protocol `bmp`): Show compact BMP RIB totals without dumping routes; `count` (protocol `bmp`): Count matching BMP routes without serializing rows; `graph` (protocol `bmp`): Render AS\-path topology graph; `fast-reroute` (protocol `ospf`): Show each OSPF primary next hop with the LFA or TI\-LFA backup SPF computed for it \(RFC 5286\); `skipped` (protocol `static`): Show the static routes the plugin could not program\, each with the reason

Lists every path a protocol offered the Loc\-RIB\, one row per path and per equal\-cost next hop\: the selected paths and their equal\-cost members\, the paths standing by and the paths an import chain hid\, each marked selected or hidden\, a hidden path with the chain that hid it\. \| best keeps the selected rows\, \| hidden the hidden ones and \| ecmp the selected rows of equal\-cost groups\. One word typed after the command is an address \(the longest match\)\, a prefix\, the start of a prefix or a registered protocol\, run as the \| limit key that takes it\; any other word is refused\. The words rpf and nexthop are the child commands below\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Routes one BGP peer sent\, before import policy

Category: BGP

`show rib | limit protocol bgp | limit peer <peer> | pre-policy`

Ze keeps these routes only for the peers listed under bgp pre\-policy\-rib\. IOS XR and VyOS need inbound soft reconfiguration for the peer\.

### Routes accepted from one BGP peer

Category: BGP

`show rib | limit protocol bgp | limit peer <peer> | received`

These are the routes the import policy let in\. Despite its name\, \| received does not list the routes the policy denied\.

### Routes advertised to one BGP peer

Category: BGP

`show rib | limit protocol bgp | limit peer <peer> | advertised`

### List every BGP path\, the best ones and the others

Category: BGP

`show rib | limit protocol bgp | candidates`

Ze lists every address family\. Add \| limit family ipv4\/unicast for IPv4 alone\, as the IOS XR and VyOS commands do\.

### List the best BGP path for each prefix

Category: BGP

`show rib | limit protocol bgp | best`

This is BGP’s own selection\. A route from another protocol can win in the system routing table\.

### List BGP routes selected in the system routing table

Category: BGP

`show rib | best | where protocol == bgp`

Ze selects the winning routes across all protocols before filtering by protocol\. A static route can win even when BGP has a best path\.

### Show the BGP paths for one prefix

Category: BGP

`show rib | limit protocol bgp | limit exact <prefix> | candidates`

Ze answers for exactly that prefix\. Do not use \| limit prefix here\: it matches text\, so it also lists longer prefixes that start the same way\.

### Show the routing table

Category: Routing

`show rib | best`

In Ze\, show route lists the routes of the Linux kernel\, and show rib \| best lists the routes Ze selected from every protocol\, for IPv4 and IPv6\. The VyOS command covers IPv4\.

### Find the route for an address in the routing table

Category: Routing

`show rib | limit longest-match <address>`

Ze also shows the paths that were not selected for that prefix\. Add \| best for the selected ones only\.

### List the static routes

Category: Routing

`show rib | limit protocol static`

Ze lists IPv4 and IPv6 static routes\, selected or not\.

### Routes computed by IS\-IS

Category: Routing protocols

`show rib | limit protocol isis`

The short form is show rib isis\.

### Routes hidden by the import policy of the routing table

Category: Routing

`show rib | hidden`

Ze names the policy that hid each path\. This covers static\, connected\, IS\-IS and OSPF routes and the central rib import policy\. For BGP routes an import filter rejected\, use show rib bgp \| adj\-rib\-in\.

### Route counts by protocol

Category: Routing

`show rib | totals`

Ze counts every address family\. The IOS XR and VyOS commands count IPv4\: add ipv6 after show route on IOS XR\, and use show ipv6 route summary on VyOS\.

### Connected routes

Category: Routing

`show rib | limit protocol connected`

Ze lists IPv4 and IPv6 together\. The IOS XR and VyOS commands list IPv4\: add ipv6 after show route on IOS XR\, and use show ipv6 route connected on VyOS\.

### IPv4 routes computed by OSPF

Category: Routing protocols

`show rib | limit protocol ospf | limit family ipv4/unicast`

### IPv6 routes computed by OSPFv3

Category: Routing protocols

`show rib | limit protocol ospf | limit family ipv6/unicast`

## Vendor equivalents

### Junos MX
- `show isis route` (verified, junos\-show\-isis\-route)
  - Intent: Routes computed by IS\-IS
- `show ospf route` (verified, junos\-ospf\-route)
  - Intent: IPv4 routes computed by OSPF
- `show ospf3 route` (verified, junos\-ospf\-route)
  - Intent: IPv6 routes computed by OSPFv3
- `show route` (verified, junos\-route)
  - Intent: Show the routing table
- `show route <address>` (verified, junos\-route)
  - Intent: Find the route for an address in the routing table
- `show route advertising-protocol bgp <peer>` (verified, junos\-show\-route\-advertising\-protocol)
  - Intent: Routes advertised to one BGP peer
- `show route best <address>` (verified, junos\-show\-route\-best)
  - Intent: Find the route for an address in the routing table
- `show route protocol bgp` (verified, junos\-route\-protocol)
  - Intent: List every BGP path\, the best ones and the others
- `show route protocol bgp <prefix>` (verified, junos\-12\-2\-show\-route\-protocol)
  - Intent: Show the BGP paths for one prefix
- `show route protocol direct` (verified, junos\-route\-protocol)
  - Intent: Connected routes
- `show route protocol static` (verified, junos\-route\-protocol)
  - Intent: List the static routes
- `show route receive-protocol bgp <peer>` (verified, junos\-show\-route\-receive\-protocol)
  - Intent: Routes one BGP peer sent\, before import policy
- `show route summary` (verified, junos\-route\-summary)
  - Intent: Route counts by protocol

### IOS XR
- `show bgp ipv4 unicast` (verified, iosxr\-bgp\-guide)
  - Intent: List every BGP path\, the best ones and the others
- `show bgp ipv4 unicast <prefix>` (verified, iosxr\-ncs5500\-bgp\-guide)
  - Intent: Show the BGP paths for one prefix
- `show bgp neighbors <peer> advertised-routes` (verified, iosxr\-bgp\-tasks)
  - Intent: Routes advertised to one BGP peer
- `show bgp neighbors <peer> received routes` (verified, iosxr\-bgp\-commands)
  - Intent: Routes one BGP peer sent\, before import policy
- `show bgp neighbors <peer> routes` (verified, iosxr\-bgp\-tasks)
  - Intent: Routes accepted from one BGP peer
- `show isis route` (verified, iosxr\-isis\-commands)
  - Intent: Routes computed by IS\-IS
- `show ospf routes` (verified, iosxr\-ospf\-commands)
  - Intent: IPv4 routes computed by OSPF
- `show ospfv3 routes` (verified, iosxr\-ospfv3\-commands)
  - Intent: IPv6 routes computed by OSPFv3
- `show route` (verified, iosxr\-rib\-commands)
  - Intent: Show the routing table
- `show route <address>` (verified, iosxr\-rib\-commands)
  - Intent: Find the route for an address in the routing table
- `show route bgp` (verified, iosxr\-rib\-commands)
  - Intent: List BGP routes selected in the system routing table
- `show route connected` (verified, iosxr\-rib\-commands)
  - Intent: Connected routes
- `show route static` (verified, iosxr\-rib\-commands)
  - Intent: List the static routes
- `show route summary` (verified, iosxr\-rib\-commands)
  - Intent: Route counts by protocol

### SR OS
- `show router bgp neighbor <peer> advertised-routes` (verified, nokia\-cmst\-n)
  - Intent: Routes advertised to one BGP peer
- `show router bgp routes` (verified, nokia\-cmst\-r)
  - Intent: List every BGP path\, the best ones and the others
- `show router bgp routes <prefix>` (verified, nokia\-cmst\-r)
  - Intent: Show the BGP paths for one prefix
- `show router isis routes` (verified, nokia\-cmst\-r)
  - Intent: Routes computed by IS\-IS
- `show router ospf routes` (verified, nokia\-cmst\-r)
  - Intent: IPv4 routes computed by OSPF
- `show router ospf3 routes` (verified, nokia\-cmst\-r)
  - Intent: IPv6 routes computed by OSPFv3
- `show router route-table` (verified, nokia\-cmst\-r)
  - Intent: Show the routing table
- `show router route-table <address>` (verified, nokia\-cmst\-r)
  - Intent: Find the route for an address in the routing table
- `show router route-table protocol bgp` (verified, nokia\-cmst\-r)
  - Intent: List BGP routes selected in the system routing table
- `show router route-table protocol local` (verified, nokia\-cmst\-r)
  - Intent: Connected routes
- `show router route-table summary` (verified, nokia\-cmst\-r)
  - Intent: Route counts by protocol
- `show router static-route` (verified, nokia\-cmst\-24\-7\-s2)
  - Intent: List the static routes

### VyOS
- `show bgp ipv4` (verified, vyos\-bgp)
  - Intent: List every BGP path\, the best ones and the others
- `show bgp ipv4 <prefix>` (verified, vyos\-bgp)
  - Intent: Show the BGP paths for one prefix
- `show bgp ipv4 neighbors <peer> advertised-routes` (verified, vyos\-bgp)
  - Intent: Routes advertised to one BGP peer
- `show bgp ipv4 neighbors <peer> received-routes` (verified, vyos\-bgp)
  - Intent: Routes one BGP peer sent\, before import policy
- `show bgp ipv4 neighbors <peer> routes` (verified, vyos\-bgp)
  - Intent: Routes accepted from one BGP peer
- `show ip ospf route` (verified, vyos\-ospf)
  - Intent: IPv4 routes computed by OSPF
- `show ip route` (verified, vyos\-cli)
  - Intent: Show the routing table
- `show ip route <address>` (verified, vyos\-ip\-doc)
  - Intent: Find the route for an address in the routing table
- `show ip route bgp` (verified, vyos\-ip\-doc)
  - Intent: List BGP routes selected in the system routing table
  - Note: IPv4 routing table\.
- `show ip route connected` (verified, vyos\-ip\-doc)
  - Intent: Connected routes
- `show ip route static` (verified, vyos\-ip\-doc)
  - Intent: List the static routes
- `show ip route summary` (verified, vyos\-ip\-doc)
  - Intent: Route counts by protocol
- `show ipv6 ospfv3 route` (verified, vyos\-ospf)
  - Intent: IPv6 routes computed by OSPFv3
- `show isis route` (verified, vyos\-src\-show\-isis)
  - Intent: Routes computed by IS\-IS
