# `show mpls forwarding`

Show MPLS forwarding entries installed in the data plane\.

## Ze command

- Registry path: `show mpls forwarding`
- Usage: `show mpls forwarding`
- Mode: Read\-only
- Wire method: `ze-mpls:show-forwarding`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: fec\, next\-hop
- Column order: in\-label\, fec\, operation\, out\-labels\, next\-hop\, device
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

### MPLS\, LDP\, and RSVP\-TE state

Category: Routing protocols

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
