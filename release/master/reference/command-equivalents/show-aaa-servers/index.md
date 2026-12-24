# `show aaa servers`

Show which RADIUS and TACACS\+ servers are up or down\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show aaa servers`
- Registry path: `show aaa servers`
- Mode: Read\-only
- Wire method: `ze-aaa:show-servers`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: protocol\, purpose\, server\, state\, cause\, since\, next\-check
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Lists the RADIUS and TACACS\+ servers in use\, with the state of each one and the time of its last change\. A server that did not answer a request is down\, and its row says why\. Ze does not wait for it at a login while another method can decide\. It checks the server at once\, then every 30 seconds\, and uses it again when it answers\.

## Arguments

No command-specific arguments listed.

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
