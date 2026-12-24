# `request peer <selector> disable`

Hold a peer administratively down\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request peer <selector> disable [message <message>]`
- Registry path: `request peer disable`
- Mode: Daemon
- Wire method: `ze-bgp:peer-disable`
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

Ze closes a running session with Cease subcode 2\, Administrative Shutdown\, and opens none until \'request peer \<selector\> enable\'\. The words after disable are the RFC 9003 Shutdown Communication\, and the answer echoes the text that fits on the wire\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `selector` | string | yes | any value of this type | An address or peer name\; \* or a pattern for refresh\, borr\, eorr and flush | The value is an IP address\, a peer name\, an AS pattern such as as65001\, a glob\, or \* for every peer\. \'refresh\'\, \'borr\'\, \'eorr\' and \'flush\' act on every peer it matches\. \'teardown\'\, \'notify\'\, \'disable\'\, \'enable\'\, \'pause\'\, \'resume\' and \'clear soft\' act on one session\: they refuse \*\, an exclusion such as \!edge1\, and a selector that matches more than one peer\, and they accept a pattern or glob that matches exactly one peer\. |
| `message` | string | no | any value of this type | Shutdown communication | Ze joins the remaining words with one space\, including words that match a keyword\. A Shutdown Communication must fit in 128 UTF\-8 octets\. |

## Mapping intents

### Shut one BGP peer down and keep it down

Category: BGP

Ze acts at once on the running session and changes no configuration\. The vendors shut a peer down with a configuration statement\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
