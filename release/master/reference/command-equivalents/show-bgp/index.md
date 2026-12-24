# `show bgp`

BGP data\, peers\, sessions\, RIB\, and protocol tools\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show bgp`
- Registry path: `show bgp`
- Mode: Read\-only
- Wire method: `ze-bgp:overview`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `decode`, `encode`, `healthcheck`, `irr`, `peer`, `reject-asn`, `rpki`, `rs`, `update-delay`
- Answer shape: tab
- Address fields: address\, local\-ip
- Column order: router\-id\, local\-as\, uptime\, table\-version\, rib\-entries\, peers\-configured\, peers\-established\, peers\-not\-established\, peers\-down\, peers\-admin\-down\, healthy\, count\, rib\-record\-bytes\, peer\-record\-bytes\, peer\-outgoing\-buffer\-bytes\, peers\; address\, name\, remote\-as\, peer\-type\, state\, peer\-state\, state\-reason\, reason\-detail\, next\-retry\, administrative\-down\, up\-down\, established\-at\, bgp\-version\, local\-as\, router\-id\, uptime\, hostname\, domain\, description\, group\, state\-changed\, last\-error\, messages\-received\, messages\-sent\, session\-messages\-received\, session\-messages\-sent\, incoming\-queue\-updates\, outgoing\-queue\-work\-items\, outgoing\-buffer\-bytes\, accepted\-prefixes\, sent\-prefixes\, routes\-received\, routes\-accepted\, routes\-sent\, updates\-received\, updates\-sent\, keepalives\-received\, keepalives\-sent\, eor\-received\, eor\-sent\, connections\-established\, connections\-dropped\, flap\-count\, connect\-retry\-counter\, connect\, accept\, timers\, messages\, capabilities\, statistics\; address\, name\, remote\-as\, bgp\-version\, state\, peer\-state\, state\-reason\, up\-down\, established\-at\, messages\-received\, messages\-sent\, incoming\-queue\-updates\, outgoing\-queue\-work\-items\, outgoing\-buffer\-bytes\, accepted\-prefixes\, sent\-prefixes\, routes\-received\, routes\-accepted\, routes\-sent\, administrative\-down\, flap\-count\, last\-error\, description\; address\, name\, remote\-as\, state\, peer\-state\, state\-reason\, reason\-detail\, next\-retry\, administrative\-down\, up\-down\, description\, last\-error
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `depth <value>`: Expand nested structures and lazy peer branches up to depth N; `get <value>`: Extract a nested branch and re\-root it; `recursive`: Expand all nested structures including lazy peer history and session facts; `status`: BGP health\: every configured peer\, administratively down peers counted apart; `summary`: The BGP summary\: router figures above a compact table of every configured peer
- Pipe aliases: none

Answers the whole BGP data\: the router id\, the local AS\, the peer counts over every configured peer \(administratively down peers counted apart\)\, the RIB figures\, and every configured peer\'s row under peers\, each holding address and the configured name under name\. It takes no peer word\: a word typed after it names one of its subjects \(\'show bgp peer\' for the peer rows\, and the RIB\, the startup hold and the BGP protocol tools\) or one of its two views\. Pipe to \'\| summary\' for the BGP summary\, the router figures above a compact table of every configured peer\, or \'\| status\' for the health check\; \'\| depth \<n\>\' or \'\| recursive\' expand the lazy history and session\-facts branches\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Show the BGP router ID\, local AS and peer summary

Category: BGP

`show bgp | summary`

VyOS shows the IPv4 sessions\. Use show bgp peer for the full peer records in Ze\.

## Vendor equivalents

### Junos MX
- `show bgp summary` (verified, junos\-bgp\-summary)
  - Intent: Show the BGP router ID\, local AS and peer summary

### IOS XR
- `show bgp summary` (verified, iosxr\-bgp\-commands)
  - Intent: Show the BGP router ID\, local AS and peer summary

### SR OS
- `show router bgp summary` (verified, nokia\-cmst\-s)
  - Intent: Show the BGP router ID\, local AS and peer summary

### VyOS
- `show bgp ipv4 summary` (verified, vyos\-bgp)
  - Intent: Show the BGP router ID\, local AS and peer summary
