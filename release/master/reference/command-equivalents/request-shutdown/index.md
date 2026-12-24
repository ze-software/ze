# `request shutdown`

Gracefully shutdown\: drain routing protocols \(when configured\)\, close peers\, exit\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request shutdown`
- Registry path: `request shutdown`
- Mode: Daemon
- Wire method: `ze-plugin:system-daemon-shutdown`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save
- Pipes, when the answer has rows: status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Ze writes the accepted answer \(\'shutdown initiated\'\) first so teardown cannot close the requesting connection under its own reply\, then fences config reloads and runs the stop drain for every plugin with a configured drain\-on\-shutdown wait \(BGP RFC 8326 GRACEFUL\_SHUTDOWN\, OSPF RFC 6987 MaxLinkMetric and raised injected\-prefix metrics\, IS\-IS RFC 3787 overload and raised prefix metrics\) before tearing down sessions and sending BGP Cease\. With all waits at 0\, teardown starts immediately\. A daemon with no reactor uses the same hub stop sequence that SIGTERM triggers\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Stop the Ze daemon and leave the machine running

Category: Lifecycle

Ze does not power off the machine\, so the power\-off commands of the other systems are not equivalents\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
