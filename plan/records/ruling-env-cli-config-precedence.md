# Ruling: Precedence of Environment, Command Line, and Configuration, and Automatic CLI Options

- **Date:** 2026-12-24
- **Owner:** Thomas Mangin
- **Subject:** Precedence order for settings with environment variables, and automatic command-line options derived from environment settings.

## Ruling

Stated on 2026-12-24 (voice-transcribed; "common lag" for "command-line", "he should" for "it should"), while reviewing `plan/release/fixes/spec-names-never-through-resolv-conf.md`:

> Having a common lag argument to override it is a good idea.
> It should be first environment, second command line, third configuration. Make a rule of that layering of how a user can change settings when it's an environment. All environments should probably lead to an automatic command line option matching it automatically.
> Yes, he should and make a rule of it so that it's always the case when we have one.

## Consequences

1. Whenever a setting has an environment variable, precedence is strictly:
   (1) environment variable, (2) command-line option, (3) configuration (then
   default, if any).
2. Every registered environment setting automatically exposes a matching
   command-line option derived from its name rather than wiring flags one by
   one, so every environment setting stays overridable from the command line
   in that same precedence order.
3. For CLI DNS resolution, a command-line option overrides the local Ze
   configuration and is overridden by the environment variable.
