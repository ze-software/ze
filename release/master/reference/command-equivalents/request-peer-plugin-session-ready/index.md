# `request peer <selector> plugin session <session> ready`

Signal that per\-peer plugin setup is complete\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request peer <selector> plugin session <session> ready`
- Registry path: `request peer plugin session ready`
- Mode: Daemon
- Wire method: `ze-bgp:plugin-session-peer-ready`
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

The daemon closes this sending process\'s share of the peer\'s live\-forward replay fence only for the captured peer\-UP session token\. Missing\, stale or retired process receipts fail without releasing queued work\. An explicit operator request is a no\-op\; it cannot credit a named process\. A peer of \'\*\'\, and an empty peer\, signal nothing\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `selector` | string | yes | any value of this type | An address or peer name\; \* or a pattern for refresh\, borr\, eorr and flush | The value is an IP address\, a peer name\, an AS pattern such as as65001\, a glob\, or \* for every peer\. \'refresh\'\, \'borr\'\, \'eorr\' and \'flush\' act on every peer it matches\. \'teardown\'\, \'notify\'\, \'disable\'\, \'enable\'\, \'pause\'\, \'resume\' and \'clear soft\' act on one session\: they refuse \*\, an exclusion such as \!edge1\, and a selector that matches more than one peer\, and they accept a pattern or glob that matches exactly one peer\. |
| `session` | string | no | any value of this type | Captured peer\-UP initial\-replay token\. | The opaque nonzero uint64 initial\-replay token captured from the peer\-UP event whose replay this process finished\. Never fetch a new token to finish old replay work\. |

## Mapping intents

No vendor equivalent has been curated yet for this Ze command.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
