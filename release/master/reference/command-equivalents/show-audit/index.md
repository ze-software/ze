# `show audit`

Show who did what and when on this box\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show audit`
- Registry path: `show audit`
- Mode: Read\-only
- Wire method: `ze-cmd:show-audit`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: remote\-addr
- Column order: timestamp\, action\, actor\, surface\, outcome\, remote\-addr\, operation\-id\, detail
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `first <value>`: Limit returned audit entries to the first N matching records; `limit <action|actor|surface|since|until|operation> <value>`: Filter audit entries by action\, actor\, surface\, since\, until\, or operation ID
- Pipe aliases: none

Returns audit log entries with timestamps\, actors\, and actions\. Narrow with \'\| limit action \<type\>\'\, \'\| limit actor \<name\>\'\, \'\| limit surface \<name\>\'\, \'\| limit since \<RFC3339\>\'\, \'\| limit until \<RFC3339\>\'\, \'\| limit operation \<id\>\'\, and \'\| first \<N\>\'\. Actions include config\-commit\, login\, peer\-teardown\, and more\.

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
