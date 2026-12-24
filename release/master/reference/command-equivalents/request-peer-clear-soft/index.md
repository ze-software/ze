# `request peer <selector> clear soft`

Soft\-clear a peer without dropping the session\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request peer <selector> clear soft`
- Registry path: `request peer clear soft`
- Mode: Daemon
- Wire method: `ze-bgp:peer-clear-soft`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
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

Sends ROUTE\-REFRESH for every negotiated AFI\/SAFI\, causing the peer to re\-send all routes\. No session bounce\, no traffic impact\. The selector names one peer\: \*\, an exclusion and a selector matching several peers are refused\. refresh\, borr and eorr act on every peer the selector matches\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `selector` | string | yes | any value of this type | An address or peer name\; \* or a pattern for refresh\, borr\, eorr and flush | The value is an IP address\, a peer name\, an AS pattern such as as65001\, a glob\, or \* for every peer\. \'refresh\'\, \'borr\'\, \'eorr\' and \'flush\' act on every peer it matches\. \'teardown\'\, \'notify\'\, \'disable\'\, \'enable\'\, \'pause\'\, \'resume\' and \'clear soft\' act on one session\: they refuse \*\, an exclusion such as \!edge1\, and a selector that matches more than one peer\, and they accept a pattern or glob that matches exactly one peer\. |

## Mapping intents

### Ask one BGP peer to send all its routes again

Category: BGP

Ze requests every negotiated family\. For one family use request peer refresh\.

## Vendor equivalents

### Junos MX
- `clear bgp neighbor <peer> soft-inbound` (verified, junos\-clear\-bgp)
  - Intent: Ask one BGP peer to send all its routes again

### IOS XR

No equivalent listed.

### SR OS
- `clear router bgp neighbor <peer> soft-route-refresh` (verified, nokia\-cmst\-n)
  - Intent: Ask one BGP peer to send all its routes again

### VyOS

No equivalent listed.
