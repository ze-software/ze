# `show fleet devices`

List the hub\'s managed devices\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show fleet devices`
- Registry path: `show fleet devices`
- Mode: Read\-only
- Wire method: `ze-managed:fleet-devices`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: source\-address
- Column order: name\, connected\, config\-state\, labels\, hub\-version\, device\-version\, running\-version\, last\-fetch\, last\-fetch\-result\, connected\-since\, last\-seen\, source\-address\, ever\-connected\, diverged\, removed\, unreadable\, relay\-grant\, relay\-profile
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit label <value>`: Select devices with a key\=value label
- Pipe aliases: none

List the devices this hub declares or remembers\.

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
