# `update serve start`

Start the update server and answer its listen address\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `update serve start [listen <listen>] [archive <archive>]`
- Registry path: `update serve start`
- Mode: Daemon
- Wire method: `ze-update:update-serve-start`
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

The answer names the address the server listens on\, the bound port included when the listen leaf asked for port 0\. Pass archive to serve an explicit signed release \.tar\.gz archive with its \.statement and \.statement\.sig sidecars\. A second start while one server runs is refused\: stop it first with \'update serve stop\'\. Meant for build infrastructure rather than for a router in production\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `listen` | string | no | any value of this type | Listen on this address\:port \(\:8080\, 192\.0\.2\.1\:8080\, or localhost\:8080\; never a hostname\)\. | The TCP address the server listens on\: an empty host \(such as \:8080\) to listen on every address\, an IPv4 or bracketed IPv6 address \(such as 192\.0\.2\.1\:8080 or \[\:\:1\]\:8080\)\, or localhost\:port\. Never a hostname\: Ze resolves no DNS name for a listener\. Without it\, the server listens on \:8080\. |
| `archive` | string | no | any value of this type | Serve this signed release archive path\. | Path to a signed release archive \(\.tar\.gz\) to serve together with its \<archive\>\.statement and \<archive\>\.statement\.sig sidecars\. When omitted\, update serve looks for \<executable\>\.tar\.gz and falls back to the running executable\. |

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
