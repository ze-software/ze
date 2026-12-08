# `ze interface` mutation commands follow the config, like the CLI

Thomas, 2026-12-08 (voice-transcribed), asked whether the 2026-12-06 ruling
(`plan/records/ruling-no-request-interface-mutations.md`) also covers the
offline `ze interface up`, `down`, `mtu` and `mac` commands:

> ffs can you stop asking stupid questions and fucking read your system. You
> should have documented that ze <cmd> expose the yang like the cli

`ze <verb> <path>` resolves against the same command tree as the CLI
(`docs/architecture/api/commands.md`), so the 2026-12-06 ruling applies to it:
interface admin state, MTU and MAC are changed by editing the configuration and
`commit`, never by a `ze interface` mutation command. `ze interface up`,
`down`, `mtu` and `mac` are removed; each names the config edit that replaces
it.
