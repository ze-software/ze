# `show firewall ruleset`

Show live firewall rulesets with per\-term counters\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show firewall ruleset`
- Registry path: `show firewall ruleset`
- Mode: Read\-only
- Wire method: `ze-firewall:show-ruleset`
- Backends: `kernel`
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: table\, family\, chains\, sets
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Narrow firewall rulesets by table name
- Pipe aliases: none

Joins applied desired state with kernel counters from the kernel backend\. Without a pipe filter\, returns every applied table\. Narrow to one table with \'show firewall ruleset \| limit name \<name\>\' \(the bare table name without the ze\_ backend prefix\)\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Show the firewall rules and their counters

Category: Firewall

Junos shows the counters of each filter\, not its rules\. IOS XR shows the rules\, and counts packets only with its hardware option\. The IOS XR and SR OS commands cover IPv4\.

## Vendor equivalents

### Junos MX
- `show firewall` (verified, junos\-13\-2\-show\-firewall)
  - Intent: Show the firewall rules and their counters

### IOS XR
- `show access-lists ipv4` (verified, iosxr\-acl\-commands)
  - Intent: Show the firewall rules and their counters

### SR OS
- `show filter ip <filter-id>` (verified, nokia\-filter\-show)
  - Intent: Show the firewall rules and their counters

### VyOS
- `show firewall` (verified, vyos\-firewall\-ipv4)
  - Intent: Show the firewall rules and their counters
