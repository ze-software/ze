# `show mpls forwarding`

Show MPLS forwarding entries installed in the data plane\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show mpls forwarding`
- Registry path: `show mpls forwarding`
- Mode: Read\-only
- Wire method: `ze-mpls:show-forwarding`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: fec\, next\-hop
- Column order: in\-label\, fec\, table\-id\, operation\, out\-labels\, next\-hop\, device
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `first <value>`: Cap the number of MPLS forwarding entries read
- Pipe aliases: none

Each entry shows the incoming label\, swap\/push\/pop operation\, and outgoing next\-hop\. Ze reads the data plane that \'interface backend\' selects\: the kernel MPLS table\, or VPP MPLS table 0\. Use \'\| first \<n\>\' to cap large tables\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### MPLS label forwarding table

Category: Routing protocols

## Vendor equivalents

### Junos MX
- `show route forwarding-table family mpls` (verified, junos\-forwarding\-table)
  - Intent: MPLS label forwarding table

### IOS XR
- `show mpls forwarding` (verified, iosxr\-mpls\-forwarding\-commands)
  - Intent: MPLS label forwarding table

### SR OS

No equivalent listed.

### VyOS
- `show mpls table` (verified, vyos\-isis)
  - Intent: MPLS label forwarding table
