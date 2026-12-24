# `show host`

Hardware inventory for this box\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show host`
- Registry path: `show host`
- Mode: Read\-only
- Wire method: `ze-host:show-all`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `trend`
- Answer shape: doc
- Address fields: none
- Column order: host\, platform\, kernel\, cpu\, memory
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `depth <value>`: Expand hardware inventory sections up to depth N; `get <value>`: Extract a single hardware section or nested field lazily; `recursive`: Collect and expand every hardware inventory section; `status`: Show host health\, platform\, and memory status; `summary`: Show compact host overview
- Pipe aliases: `cpu`: Show CPU topology\, frequencies\, and flags (`get cpu`); `dmi`: Show SMBIOS\/DMI system\, board\, and BIOS identity (`get dmi`); `kernel`: Show running kernel release\, cmdline\, and flags (`get kernel`); `memory`: Show installed memory\, hugepages\, and ECC health (`get memory`); `nics`: Show physical NICs\, drivers\, and link speed (`get nics`); `platform`: Show runtime platform type and capabilities (`get platform`); `storage`: Show block devices\, transport\, and SMART status (`get storage`); `thermal`: Show temperature sensors and throttle counters (`get thermal`)

Returns the host hardware inventory as one structured tree\. Bare \'show host\' returns the fast overview \(host\, platform\, kernel\, cpu\, memory\)\; use \'\| recursive\' or \'\| depth 2\' to expand every section\, \'\| status\' or \'\| summary\' for compact views\, or a branch pipe \(\'\| cpu\'\, \'\| nics\'\, \'\| memory\'\, \'\| storage\'\, \'\| thermal\'\, \'\| dmi\'\, \'\| kernel\'\, \'\| platform\'\, \'\| get \<section\>\'\) to collect one section lazily\. \'show host trend\' lists the host resources the daemon watches for growth that ends in exhaustion\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Time since the machine booted

Category: System

`show host | get host`

Ze reports it in seconds\, as uptime\-seconds\. On Junos\, read the System booted line\. IOS XR prints the uptime with the software version\.

### Processor model\, cores and features

Category: System

`show host | cpu`

### Memory of the machine\, total and free

Category: System

`show host | memory`

SR OS also splits the memory by protocol\. In Ze\, show system memory answers another question\: the memory the Ze process uses\.

### Kind of platform Ze runs on and what it supports

Category: System

`show host | platform`

## Vendor equivalents

### Junos MX
- `show system memory` (verified, junos\-show\-system\-memory)
  - Intent: Memory of the machine\, total and free
- `show system uptime` (verified, junos\-show\-system\-uptime)
  - Intent: Time since the machine booted

### IOS XR
- `show memory summary` (verified, iosxr\-process)
  - Intent: Memory of the machine\, total and free
- `show version` (verified, iosxr\-show\-version)
  - Intent: Time since the machine booted

### SR OS
- `show system memory-pools` (verified, nokia\-cmst\-m)
  - Intent: Memory of the machine\, total and free
- `show uptime` (verified, nokia\-cmst\-u)
  - Intent: Time since the machine booted

### VyOS
- `show hardware cpu` (verified, vyos\-src\-show\-hardware)
  - Intent: Processor model\, cores and features
- `show system memory` (verified, vyos\-src\-show\-system)
  - Intent: Memory of the machine\, total and free
- `show system uptime` (verified, vyos\-src\-show\-system)
  - Intent: Time since the machine booted
