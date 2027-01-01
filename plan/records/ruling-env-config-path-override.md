# Ruling: Config-Path Environment Overrides (`ze.<path>`), Separator Precedence, and Boot-Time Warnings

- **Date:** 2026-12-24
- **Owner:** Thomas Mangin
- **Subject:** Referencing configuration leaves from environment variables by prepending `ze.`, separator precedence (dot over underscore), keeping `environment { ... }` for environment-only settings, and warning at boot on invalid `ze.*` variables.
- **Superseded in part, 2027-01-01:** `environment { ... }` keeps no setting, and is to be removed (`plan/records/ruling-environment-block-is-legacy.md`). The path names, the separators and the warnings below stand.

## Ruling

Stated on 2026-12-24 (voice-transcribed; "ARM section" for "`environment` section", "pass all the environment, found them all" for "parse all the environment, find them all", "ExabgP" for "ExaBGP"), while reviewing `plan/release/fixes/spec-names-never-through-resolv-conf.md`:

> I believe perhaps having an ARM section for things which are part of the
> configuration block is confusing, but we may we should be able to prepend And
> have for example env ze.system.name-server. To reference the part of the
> configuration we want to override by env is probably nicer and neater.
> However, it means that we need to pass all the environment, found them all,
> and if one is invalid, warn at the boot time that an environment is set up,
> which the user may think will change something, but that it will not work.
> Environment value which are only in the environment value may remain in the
> env section.

Followed immediately on 2026-12-24 by:

> We should allow underscore or dot for the separation on the environment. with
> the dot taking priority on the underscore, which is what ExabgP does.

## Consequences

1. Configuration settings remain in their own configuration block rather than
   being moved into `environment { ... }` solely to provide an environment
   variable override; only truly environment-specific settings remain in
   `environment { ... }`.
2. A configuration path is overridden from the environment by prepending
   `ze.` to its path (for example `ze.system.name-server`).
3. Both dot (`.`) and underscore (`_`) separators are accepted in environment
   variable names, with dot taking priority over underscore (matching ExaBGP,
   already implemented in `internal/core/env`).
4. At boot time, Ze parses all `ze.*` / `ZE_*` environment variables and warns
   (and reports in `ze doctor`) when any variable is invalid, unrecognized, or
   cannot override a setting, so an operator is never left believing an
   override took effect when it did not.
