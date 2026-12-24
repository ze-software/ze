# `request l2tp outgoing-call remote <remote> called <called>`

Place an LNS\-side outgoing call \(RFC 2661 S10\.4\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request l2tp outgoing-call remote <remote> called <called>`
- Registry path: `request l2tp outgoing-call remote called`
- Mode: Daemon
- Wire method: `ze-l2tp:outgoing-call`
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

Dials the named remote \(which must have outgoing\-calls enabled\)\, sends OCRQ\, and blocks until the call establishes or fails\. On failure the cause and RFC 2661 Result Code are reported \(auth reject\, tie\-breaker loss\, peer CDN\, or timeout\)\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `remote` | string | yes | any value of this type | Configured l2tp\/remote dial\-target name\. | The name of an l2tp\/remote entry\, which supplies the address and the shared secret Ze dials with\. An unknown name\, or an entry without outgoing\-calls\, is refused before any packet is sent\. |
| `called` | string | yes | any value of this type | Called Number for the OCRQ\. | The number the remote LAC dials\, as free text\. Ze copies it into the Called Number AVP of the OCRQ without validation\, so its form is what the LAC accepts\. |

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
