# Ruling: Local CLI DNS Lives in Standard `ze.conf`, and an Env-Only Option Selects the Default Config File

- **Date:** 2026-12-24
- **Owner:** Thomas Mangin
- **Subject:** Where local CLI DNS configuration lives (`ze.conf`) and selecting the default configuration file via an env-only setting with an automatic matching CLI option.

## Ruling

Stated on 2026-12-24 (voice-transcribed), answering D-1 while reviewing `plan/release/fixes/spec-names-never-through-resolv-conf.md`:

> D1 is a standard ze.conf. We should probably have another env value to change
> what configuration is being used by default. And obviously, it should also be
> a CLI. But there's no point to have it in the file because if you found the
> file you found the file.

## Consequences

1. Local CLI DNS configuration lives in the standard `ze.conf` (using
   `system { name-server ...; }`), not in a separate client-only file such as
   `cli.conf`, populated on demand by an explicit host-DNS bootstrap tool.
2. A bootstrap environment variable (with an automatic matching command-line
   option under `CLI > env` precedence, beside existing `ze.config.dir`)
   selects which configuration file is used by default. It has no leaf inside
   the configuration file itself, because it is read to locate the file.
