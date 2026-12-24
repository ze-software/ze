# Ruling: CLI > Environment > Configuration Precedence, Overlap Warnings, and Informational Override Logging

- **Date:** 2026-12-24
- **Owner:** Thomas Mangin
- **Subject:** Superseding precedence order (`CLI > env > config`), warning on overlapping environment keys for the same setting, and informational logging for normal cross-layer overrides.

## Ruling

Clarified on 2026-12-24 (voice-transcribed; "overrided" for "overridden", "client" for "CLI"), while reviewing `plan/release/fixes/spec-names-never-through-resolv-conf.md` and the earlier `plan/records/ruling-env-cli-config-precedence.md`:

> Again, if there is an overlap of two keys for the same thing, we should raise
> it as a warning.
> Also we should inform that an environment value was overrided by a conf a
> command line argument, but that is normal. Use case, it should not be flagged
> as something worrisome, it should just informational.

Asked to confirm whether precedence stays `OS env var > CLI option > config` or switches to `CLI option > OS env var > config`, Thomas answered (voice-transcribed, 2026-12-24):

> No, the client is first, the env is second, the config is third.

## Consequences

1. Supersedes the precedence order in `plan/records/ruling-env-cli-config-precedence.md`:
   precedence is strictly **(1) command-line option, (2) environment variable,
   (3) configuration** (then default, if any). Automatic command-line options
   derived from environment settings remain required.
2. When two overlapping environment keys are set for the same setting (for
   example both dotted `ze.system.name-server` and underscore
   `ZE_SYSTEM_NAME_SERVER`, or canonical and alias keys), Ze raises a warning
   (`WARN`) while dot still takes priority over underscore.
3. When a higher-priority layer overrides a lower-priority layer (such as a
   command-line option overriding an environment variable or configuration
   value, or an environment variable overriding configuration), Ze logs that
   at informational (`INFO`) level as a normal use case, never as a warning.
