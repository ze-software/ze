# `clear bgp rib out <selector>`

Re\-advertise all routes to a peer\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear bgp rib out <selector> [family <family>]`
- Registry path: `clear bgp rib out`
- Mode: Daemon
- Wire method: `ze-bgp:rib-clear-out`
- Backends: any backend
- Task support: forbidden: the MCP server never answers with a task handle
- Subcommands: none: this command takes no subcommand
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save
- Pipes, when the answer has rows: status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Triggers a full Adj\-RIB\-Out replay to the selected peers\. Useful after a policy change to push updated attributes without tearing down the session\. The selector is mandatory\: clear bgp rib out alone is refused\, and \* is the explicit form for every peer\. A family typed after its keyword\, as family ipv4\/unicast\, limits the replay to that family\. A route that export policy withdrew earlier is offered again\, and is sent if policy now permits it\. The answer lists a family under postponed\, with the reason and what ends the wait\, when its End\-of\-RIB is not sent yet on the session \(RFC 7313 Section 4\)\, when Ze has not recorded all the routes that it sent before\, when a route election has not decided one of its routes\, or while clear bgp rib out\-excluding\-owner sends it\. For a peer whose routes bgp\-rib selects\, the command only queues the refresh and lists nothing\, and the refresh waits in the same way\. When the refresh of a family fails\, the other peers and families are served\, and the command then answers an error that names the peer\, the family and the reason\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `selector` | string | yes | any value of this type | \* for every peer\, or an address\, a peer name or an AS pattern | Give an address\, a peer name\, an AS pattern such as as65001\, a glob\, a comma\-separated list of these\, or \* for every peer\. |
| `family` | string | no | any value of this type | Address family to replay\, such as ipv4\/unicast | Write the family after its keyword\, as family ipv4\/unicast\. Omit it to replay every family the session negotiated\. |

## Mapping intents

### Send all routes to a BGP peer again

Category: BGP

Ze takes a peer\, or \* for every peer\, and sends every family unless you add family ipv4\/unicast\. SR OS describes its command as running the export policies over the routes again\.

### Resend routes to a peer for one address family

Category: BGP

`clear bgp rib out <selector> family <family>`

Supply one negotiated family\, such as ipv4\/unicast\.

## Vendor equivalents

### Junos MX
- `clear bgp neighbor <peer> soft` (verified, junos\-clear\-bgp)
  - Intent: Send all routes to a BGP peer again

### IOS XR
- `clear bgp ipv4 unicast <peer> soft out` (verified, iosxr\-bgp\-commands)
  - Intent: Resend routes to a peer for one address family
  - Note: IPv4 unicast example\.

### SR OS
- `clear router bgp neighbor <peer> soft` (verified, nokia\-cmst\-n)
  - Intent: Send all routes to a BGP peer again

### VyOS
- `reset bgp ipv4 <peer> soft out` (verified, vyos\-bgp)
  - Intent: Resend routes to a peer for one address family
  - Note: IPv4 example\.
