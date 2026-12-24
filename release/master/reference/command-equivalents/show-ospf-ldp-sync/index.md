# `show ospf ldp-sync`

Show OSPF LDP\-IGP synchronization state \(RFC 5443\, RFC 6138\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show ospf ldp-sync`
- Registry path: `show ospf ldp-sync`
- Mode: Read\-only
- Wire method: `ze-ospf:show-ldp-sync`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: interface\, state\, effective\-metric\, holddown\-seconds\, remaining\-holddown\-seconds\, stuck
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Lists each ldp\-sync interface with its state \(not\-synchronized \/ hold\-down \/ synchronized\)\, remaining hold\-down\, effective metric\, and whether it is stuck not\-synchronized after having been synchronized\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### OSPF and LDP synchronization state

Category: Routing protocols

Junos and SR OS show the state among the other details of each OSPF interface\. The IOS XR command belongs to LDP and is not limited to OSPF\.

## Vendor equivalents

### Junos MX
- `show ospf interface extensive` (verified, junos\-ospf\-interface)
  - Intent: OSPF and LDP synchronization state

### IOS XR
- `show mpls ldp igp sync` (verified, iosxr\-ldp\-commands)
  - Intent: OSPF and LDP synchronization state

### SR OS
- `show router ospf interface detail` (verified, nokia\-cmst\-i)
  - Intent: OSPF and LDP synchronization state

### VyOS
- `show ip ospf mpls ldp-sync` (verified, vyos\-ospf)
  - Intent: OSPF and LDP synchronization state
