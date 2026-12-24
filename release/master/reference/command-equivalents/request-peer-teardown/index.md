# `request peer <selector> teardown <cease-subcode>`

Tear down a peer session\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request peer <selector> teardown <cease-subcode> [message <message>]`
- Registry path: `request peer teardown`
- Mode: Daemon
- Wire method: `ze-bgp:peer-teardown`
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

The subcode is the NOTIFICATION subcode for error code 6 and it takes 0 to 255\. Ze sends an RFC 9003 Shutdown Communication with subcode 2\, Administrative Shutdown\, and with subcode 4\, Administrative Reset\, and with no other subcode\. The message follows the subcode on the command line as UTF\-8\, and the answer echoes the text sent on the wire\. A message longer than 128 UTF\-8 octets or containing invalid UTF\-8 is refused without closing the session\, matching request peer notify \(RFC 9003 Sections 2 and 3\)\. With no message\, Ze sends the subcode\'s name\, such as Administrative Shutdown\, as the communication\. The selector names one peer\: \*\, an exclusion and a selector matching several peers are refused\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `selector` | string | yes | any value of this type | An address or peer name\; \* or a pattern for refresh\, borr\, eorr and flush | The value is an IP address\, a peer name\, an AS pattern such as as65001\, a glob\, or \* for every peer\. \'refresh\'\, \'borr\'\, \'eorr\' and \'flush\' act on every peer it matches\. \'teardown\'\, \'notify\'\, \'disable\'\, \'enable\'\, \'pause\'\, \'resume\' and \'clear soft\' act on one session\: they refuse \*\, an exclusion such as \!edge1\, and a selector that matches more than one peer\, and they accept a pattern or glob that matches exactly one peer\. |
| `cease-subcode` | uint | yes | any value of this type | BGP cease NOTIFICATION subcode | The value is a whole number from 0 to 255\, and a value outside that range is refused\. Ze puts it in the Cease NOTIFICATION it sends before it closes the session\. |
| `message` | string | no | any value of this type | Shutdown communication | Ze joins the remaining words with one space\, including words that match a keyword\. A Shutdown Communication must fit in 128 UTF\-8 octets\. |

## Mapping intents

### Close the session with one BGP peer so that it starts again

Category: BGP

Ze needs the subcode of the Cease message it sends\. Subcode 4 is Administrative Reset\.

## Vendor equivalents

### Junos MX
- `clear bgp neighbor <peer>` (verified, junos\-clear\-bgp)
  - Intent: Close the session with one BGP peer so that it starts again

### IOS XR
- `clear bgp <peer>` (verified, iosxr\-bgp\-commands\, iosxr\-8000\-bgp\-commands)
  - Intent: Close the session with one BGP peer so that it starts again

### SR OS
- `clear router bgp neighbor <peer>` (verified, nokia\-cmst\-n)
  - Intent: Close the session with one BGP peer so that it starts again

### VyOS
- `reset bgp ipv4 <peer>` (verified, vyos\-bgp)
  - Intent: Close the session with one BGP peer so that it starts again
