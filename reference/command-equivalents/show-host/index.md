# `show host`

Hardware inventory for this box\.

## Ze command

- Registry path: `show host`
- Usage: `show host`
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

### CPU and memory usage

Category: System

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show hardware cpu` (verified, vyos\-cli)
  - Intent: CPU and memory usage
- `show system memory` (verified, vyos\-cli)
  - Intent: CPU and memory usage
