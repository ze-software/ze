# Ruling: Syslog Buffers Logs in a CLI-Accessible Memory Buffer Until Online (Configured Outside `environment`)

- **Date:** 2026-12-24
- **Owner:** Thomas Mangin
- **Subject:** Handling syslog before DNS or the remote syslog collector is reachable (C-1 of `plan/release/fixes/spec-names-never-through-resolv-conf.md`), configuring the memory buffer, and placing logging outside `environment { ... }`.

## Ruling

Stated on 2026-12-24 (voice-transcribed), answering choice C-1 (whether `environment log destination` accepts a hostname or requires an IP address):

> I think we should log to a buffer, memory buffer we can access via a command
> line/cli until we can push it to the syslog if the syslog never come online,
> we will rotate when memory pressure exists.

Followed immediately on 2026-12-24 by:

> But yes, require a setting.
> And it shouldn't be under environment because we're redesigning it.

## Consequences

1. Syslog accepts hostnames (not only IP addresses) and resolves them through
   Ze's own DNS client once available, never via `/etc/resolv.conf`.
2. While syslog cannot yet be reached (including early boot before DNS is
   ready, or during a collector outage), Ze buffers pending log entries in a
   bounded in-memory buffer accessible from the CLI, and pushes/flushes them
   to syslog once it comes online.
3. If syslog never comes online, the in-memory buffer rotates under memory
   pressure / bounded capacity rather than growing without bound.
4. The buffer has an explicit configuration setting, and it (with logging
   configuration) does not live under `environment { ... }` because
   `environment { ... }` is being redesigned to hold only environment-specific
   settings.
