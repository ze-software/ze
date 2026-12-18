# `show vrrp`

Show VRRP virtual routers and counters\.

## Ze command

- Registry path: `show vrrp`
- Usage: `show vrrp`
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
