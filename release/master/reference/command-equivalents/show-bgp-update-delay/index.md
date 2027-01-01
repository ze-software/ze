# `show bgp update-delay`

Show the startup convergence hold and what it waits for\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show bgp update-delay`
- Registry path: `show bgp update-delay`
- Mode: Read\-only
- Wire method: `ze-bgp:update-delay`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: configured\, holding\, released\, reason\, expected\-peers\, peers\-held\, peers\-converged\, max\-delay\-seconds\, max\-delay\-default\, establish\-wait\-seconds
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

The command takes no argument\, because the hold belongs to a network instance and not to a peer\. This is the hold of the default instance\, and show network instance NAME bgp update\-delay answers the one of NAME\. configured says an operator set bgp update\-delay max\-delay\. max\-delay\-default says the hold runs with the default bound of 120 seconds\, because BGP restarted\, a peer has graceful restart and no max\-delay is set\. holding says this instance is withholding its first advertisement right now\, and released says the hold has ended\. reason names the condition that ended it\: converged\, establish\-wait\, max\-delay\, or selection\-not\-reported when no plugin said in time that the routes are selected\. While every expected peer has converged and holding is still true\, Ze waits for that selection\. establish\-wait\-seconds is 0 when establish\-wait cannot end the hold\, as after a restart with graceful restart\. expected\-peers\, peers\-held and peers\-converged say what the hold is still waiting for\, so you can name the neighbor that has not finished\. Read this command when a speaker has come up and advertised nothing\: it separates a hold that is working from a daemon that is wedged\.

## Arguments

No command-specific arguments listed.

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
