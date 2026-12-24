# `show class-of-service`

Show each class\-of\-service profile with its marking maps\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show class-of-service`
- Registry path: `show class-of-service`
- Mode: Read\-only
- Wire method: `ze-cos:show-class-of-service`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, ingress\, egress
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Lists each class\-of\-service profile with its ingress and egress marking maps\. The command takes no argument\: a word typed after it is refused\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Show the class\-of\-service marking maps

Category: Interfaces

Ze lists each profile with its ingress and egress maps\. Junos shows the ingress maps \(classifiers\) and the egress maps \(rewrite rules\) with two commands\. SR OS shows the maps of the network policy you name\.

## Vendor equivalents

### Junos MX
- `show class-of-service classifier` (verified, junos\-show\-class\-of\-service\-classifier)
  - Intent: Show the class\-of\-service marking maps
- `show class-of-service rewrite-rule` (verified, junos\-show\-class\-of\-service\-rewrite\-rule)
  - Intent: Show the class\-of\-service marking maps

### IOS XR

No equivalent listed.

### SR OS
- `show qos network <policy-id> detail` (verified, nokia\-cmst\-26\-7\-n)
  - Intent: Show the class\-of\-service marking maps

### VyOS

No equivalent listed.
