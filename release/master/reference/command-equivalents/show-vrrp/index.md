# `show vrrp`

Show VRRP virtual routers and counters\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show vrrp`
- Registry path: `show vrrp`
- Mode: Read\-only
- Wire method: `ze-vrrp:show-vrrp`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: virtual\-addresses
- Column order: interface\, unit\, group\, vrid\, family\, state\, priority\, effective\-priority\, virtual\-addresses\, device\, version\, is\-owner\, preempt\, accept\-mode\, configured\-interval\-milliseconds\, active\-interval\-milliseconds\, since
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Select virtual routers hosted on one parent interface; `statistics`: Show per\-virtual\-router advertisement and packet\-error counters; `status`: Show VRRP operational health and instance counts; `summary`: Show compact VRRP virtual\-router totals
- Pipe aliases: none

Per virtual router\: its group name\, VRID\, address family\, state \(initialize\, backup\, master\)\, configured and effective priority\, virtual addresses\, and the macvlan device that carries the virtual MAC\. The answer wraps the virtual routers in an instances array\. Narrow by parent interface with \'\| limit name \<interface\>\'\, or view counters\, health\, or compact totals with \'\| statistics\'\, \'\| status\'\, or \'\| summary\'\.

## Arguments

No command-specific arguments listed.

## Examples

| Command | Summary |
| --- | --- |
| `show vrrp` | Show all VRRP virtual routers |
| `show vrrp \| limit name eth0` | Show virtual routers on parent interface eth0 |
| `show vrrp \| statistics` | Show per\-virtual\-router counters |
| `show vrrp \| status` | Show VRRP operational health and virtual routers |
| `show vrrp \| summary` | Show compact VRRP virtual\-router totals |

## Mapping intents

### VRRP virtual router state

Category: Routing protocols

Use \| limit name \<interface\> for the virtual routers of one interface\.

### VRRP advertisement and error counters

Category: Routing protocols

`show vrrp | statistics`

Ze counts for each virtual router\. Junos shows the counters among the rest of its extensive output\, and SR OS shows three error counters for the whole router\.

## Vendor equivalents

### Junos MX
- `show vrrp` (verified, junos\-vrrp)
  - Intent: VRRP virtual router state
- `show vrrp extensive` (verified, junos\-vrrp)
  - Intent: VRRP advertisement and error counters

### IOS XR
- `show vrrp` (verified, iosxr\-vrrp\-commands)
  - Intent: VRRP virtual router state
- `show vrrp statistics` (verified, iosxr\-vrrp\-commands)
  - Intent: VRRP advertisement and error counters

### SR OS
- `show router vrrp instance` (verified, nokia\-cmst\-i)
  - Intent: VRRP virtual router state
- `show router vrrp statistics` (verified, nokia\-cmst\-s)
  - Intent: VRRP advertisement and error counters

### VyOS
- `show vrrp` (verified, vyos\-vrrp)
  - Intent: VRRP virtual router state
- `show vrrp statistics` (verified, vyos\-src\-vrrp)
  - Intent: VRRP advertisement and error counters
