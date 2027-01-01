# Ruling: the `environment` block is legacy and is to be removed

- **Date:** 2027-01-01
- **Owner:** Thomas Mangin
- **Subject:** No setting is added to `environment { ... }`. What it holds moves to the block that owns it, and the block goes.

## Ruling

Stated on 2027-01-01 (voice-transcribed; "place-to-pet settings" for "place to put settings", "systems" for "`system`"), on a design of `commit monitored` that put its settings under `environment ssh`:

> Currently, the SSH is under environment. We have decided that we were not
> going to use environment as the place-to-pet settings, so it's probably under
> system you want to have it, and systems can still lead to environment based on
> the location. We have stopped using environment as a place to store data, and
> its legacy and to be removed. Make sure that design decision is correctly
> recorded

## Consequences

1. A new setting goes in the block that owns it, and never in `environment { ... }`.
   For a service of the router itself, such as SSH, that block is under `system`.
2. A setting outside `environment` is still set from the environment. Its variable
   and its command-line option come from its path: `system ssh heartbeat interval`
   gives `ze.system.ssh.heartbeat.interval` and `--system-ssh-heartbeat-interval`.
3. This supersedes the sentence of 2026-12-24 that settings which exist only in the
   environment "may remain in the env section"
   (`plan/records/ruling-env-config-path-override.md`). The rest of that ruling
   stands: names by path, dot before underscore, and the warnings at start.
4. The settings that `environment { ... }` holds today still work from there. They
   move before the block is removed, and no alias keeps the old place, because Ze
   is before its first release.

The reading that SSH as a whole moves to `system ssh` is the main session's. Thomas
said "probably under system" of the new settings.
