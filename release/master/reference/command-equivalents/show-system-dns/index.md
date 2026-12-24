# `show system dns`

Learned DNS resolvers and each consumer\'s dns\-source selection\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show system dns`
- Registry path: `show system dns`
- Mode: Read\-only
- Wire method: `ze-system-dns:show-system-dns`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: addresses\, servers
- Column order: records\, consumers\; origin\, interface\, unit\, addresses\, received\-at\, expires\-at
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

The answer lists every learned resolver record \(its origin\, interface\, unit\, addresses\, when it was received and when it expires\)\, then every dns\-source consumer\'s selection\: the router\'s own under the consumer name system\, and each consumer that published one \(the LAN resolver\, each DHCP subnet\, each RA unit\, each subscriber pool\)\. Each selection carries its config path\, the instance it belongs to\, the sources and mode evaluated\, default true while the built\-in default list applies\, the classes used and the servers handed on\. A consumer that has not published yet is absent\: its plugin is not running or has not received the first snapshot\. A plugin removed while the daemon runs withdraws its selection\, so it is absent too\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Show the DNS servers the router uses

Category: System

Ze shows each learned resolver\, where it came from and which service uses it\. The IOS XR command also lists the cached names\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR
- `show hosts` (verified, iosxr\-host\-services)
  - Intent: Show the DNS servers the router uses

### SR OS
- `show router dns` (verified, nokia\-cmst\-26\-7\-d)
  - Intent: Show the DNS servers the router uses

### VyOS

No equivalent listed.
