# `show system kernel`

Show running Linux kernel metadata\, mitigations\, and provenance\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show system kernel`
- Registry path: `show system kernel`
- Mode: Read\-only
- Wire method: `ze-host:show-system-kernel`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: installation\-mode\, runtime\, provenance\, verification\, unavailable\; installation\-mode\, release\, architecture\, machine\, provenance\, build\-id\, upstream\-version\, source\-revision\, status\, checks\, discrepancies\, unavailable\; release\, architecture\, machine\, build\-id\, build\-date\, compiler\, config\-sha256\, tainted\, microcode\-revision\, command\-line\, command\-line\-redacted\, version\, security\-flags\, mitigations\; status\, manifest\-path\, reason\, schema\-version\, kernel\-release\, architecture\, upstream\-version\, source\-revision\, build\-id\, build\-date\, compiler\, config\-sha256\, vmlinuz\-sha256\, source\-url\, source\-sha256\, builder\, profile\, patches\, security\-backports\; name\, status\, detail\; name\, sha256\, subject\, security\-backports\; id\, patch\, upstream\-commit\, description\; status\, checks\, discrepancies\; name\, status\, runtime\, expected\, detail\; field\, runtime\, expected\, detail\; item\, reason
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `depth <value>`: Expand kernel audit branches up to depth N; `get <value>`: Extract a single kernel audit branch or nested field; `recursive`: Expand every nested kernel audit branch; `status`: Show kernel installation mode\, provenance\, and verification status; `summary`: Show compact running kernel and provenance summary
- Pipe aliases: `mitigations`: Show CPU vulnerability mitigations reported by sysfs (`get runtime.mitigations`); `patches`: Show ordered kernel patches from build provenance (`get provenance.patches`); `provenance`: Show appliance kernel build provenance manifest (`get provenance`); `runtime`: Show live running kernel metadata and mitigations (`get runtime`); `verification`: Show running\-versus\-installed kernel verification checks (`get verification`)

Returns running Linux kernel identity\, vulnerability mitigations\, redacted command line\, appliance build provenance from \/etc\/ze\/kernel\-manifest\.json\, running\-versus\-installed verification checks\, and explicit unavailable items\. Use \'\| status\' or \'\| summary\' for compact views\, \'\| depth \<n\>\' or \'\| recursive\' to expand nested branches\, or a branch pipe \(\'\| runtime\'\, \'\| provenance\'\, \'\| mitigations\'\, \'\| patches\'\, \'\| verification\'\, \'\| get \<branch\>\'\) to project one section\.

## Arguments

No command-specific arguments listed.

## Examples

| Command | Summary |
| --- | --- |
| `show system kernel` | Show running kernel metadata\, mitigations\, provenance\, and verification |
| `show system kernel \| status` | Show kernel installation mode\, provenance\, and verification status |
| `show system kernel \| mitigations` | Show CPU vulnerability mitigations reported by sysfs |
| `show system kernel \| provenance` | Show appliance kernel build provenance manifest |
| `show system kernel \| json` | Show the full kernel audit document as JSON |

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
