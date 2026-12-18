# `show crashes`

View saved crash reports\, and whether kernel capture is armed\.

## Ze command

- Registry path: `show crashes`
- Usage: `show crashes`
- Mode: Read\-only
- Wire method: `ze-crashes:show-crashes`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: crashes\, count\, dir\, readiness\, message\, content
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `latest`: Read the newest stored crash report; `limit name <value>`: Read one stored crash report by its file name
- Pipe aliases: none

Lists every stored report with its kind\: \'panic\' for a Go panic this daemon caught\, \'kernel\' for a kernel fault recovered from the reserved region on the following boot\. The listing also carries a readiness block\, which reports configured and armed separately because the reservation is a kernel boot argument and a commit alone does not arm it\. Pipe through \'\| latest\' to read the newest report or \'\| limit name \<filename\>\' to print one\. Send the output to support when reporting a crash\.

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
