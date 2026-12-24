---
spec: pre-upgrade-config-validation
topic: Config
feature: self-update
pages: docs/guide/self-update.md, docs/guide/operations.md, docs/guide/configuration.md
compare: none: no comparison page tracks pre-upgrade configuration validation before release activation
found-by: review
---

## Before

When self-update downloaded a signed release that removed a deprecated field or
tightened a validator rule, Ze ran only `<staging>/ze version` before renaming
the new version directory into place and restarting. A router whose active
configuration the new release refused exited with status 1 on boot and required
console access to recover. In addition, `ze config validate` always forwarded
configurations declaring external plugins to the running daemon over SSH
first, so running a newly installed binary while an older daemon was still up
checked against the old daemon's schema instead of the new release's schema.

## After

Before self-update publishes a staged release directory or restarts into it,
it runs `<staging>/ze [--plugin <name>...] config validate --local <file|->`
with `ZE_VERSION` stripped, `cmd.Dir` set to the daemon's configuration
directory, and a 15-second timeout. Stored-config daemons pipe the active
configuration bytes read-only over stdin (`-`) without taking a store write
lock; explicit-file daemons pass the file path; stdin-launched daemons with no
persistent configuration skip the check. If validation fails or times out, Ze
removes the staging directory without renaming or restarting, records
`failed-config-incompatible` in `show system update history`, raises
`doctor-update-config-incompatible` with a redacted, bounded refusal summary
and fix, and keeps the running release serving. A later passing validation
clears the warning.

`ze config validate --local` skips daemon SSH forwarding so the invoked binary
always checks with its own compiled schema and local external-plugin declare
mode; omitting `--local` keeps the existing daemon-first behavior. Manual
`ze install release` now prints the exact
`ZE_VERSION=<release> ze config validate --local <config-file>` command after
placing a release directory. Immutable gokrazy appliances continue to run
pre-upgrade validation on the bastion before `ze appliance push` alongside
`--testboot`.

## Corrects

none

## Exposure

Direct `/usr/local` Linux hosts with `system update-check` configured to
auto-apply or applying releases manually with `update system firmware apply`
against a release that refuses the active configuration. Package-managed
installs (`deb`, `rpm`, `homebrew`) and gokrazy appliances do not run
self-update.

## Upstream

none

## Asked by

none
