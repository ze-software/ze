# `show firewall group`

Show members of a firewall address\/port group\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show firewall group`
- Registry path: `show firewall group`
- Mode: Read\-only
- Wire method: `ze-firewall:show-group`
- Backends: `kernel`
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, tables\, members
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Show the set elements of one firewall group
- Pipe aliases: none

Bare output lists all known groups\. Pipe through \'\| limit name \<group\>\' to show the set elements of one group\. Reads from the last applied config\, not the kernel\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Show the address and port groups firewall rules use

Category: Firewall

Ze lists every group\. Add \| limit name \<group\> for the members of one\. IOS XR and SR OS have one command for addresses and one for ports\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR
- `show object-group network ipv4 <name>` (verified, iosxr\-acl\-commands)
  - Intent: Show the address and port groups firewall rules use
- `show object-group port <name>` (verified, iosxr\-acl\-commands)
  - Intent: Show the address and port groups firewall rules use

### SR OS
- `show filter match-list ip-prefix-list` (verified, nokia\-filter\-show)
  - Intent: Show the address and port groups firewall rules use
- `show filter match-list port-list` (verified, nokia\-filter\-show)
  - Intent: Show the address and port groups firewall rules use

### VyOS
- `show firewall group` (verified, vyos\-firewall\-groups)
  - Intent: Show the address and port groups firewall rules use
