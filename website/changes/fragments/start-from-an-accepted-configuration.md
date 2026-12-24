---
spec: start-from-an-accepted-configuration
topic: Config
feature: config-rescue
pages: docs/guide/authentication.md, docs/guide/bgp-policy.md, docs/guide/config-editor.md, docs/guide/config-reload.md, docs/guide/configuration.md, docs/guide/health-checks.md, docs/guide/operations.md, docs/guide/policy-routing.md, website/faq/faq.md
compare: website/compare/nos.md
---

## Before

A single refused value or syntax error in a configuration file, such as
`order ten` in a policy route, made `ze start` exit with status 1, leaving the
router without interfaces, SSH, or routing. A policy route referencing a
missing group was left out at startup while Ze started the rest of the
configuration, changing forwarding behavior silently. After a pushed
configuration failed at start, the health monitor could still hold exit for up
to 30 seconds and mark the pushed text as good even though it never ran.

## After

When `ze start` refuses the text of its configuration (including a refused
value inside an additional or essential service, an invalid `plugin hub` or
`pki local-ca`, a refused external plugin module schema, a failed schema
evolution, or a policy route referencing a missing group), it finishes
teardown, executes the same binary once in place with the startup environment,
and runs the last configuration version that ran on this router (tracked by the
`recovery` pointer). The refused text stays untouched, no change made after
that earlier version is in force, and Ze reports the situation under
`doctor-config-rescue` on the terminal, in the error log, in `ze show doctor`,
and at every SSH CLI login without showing any refused value. Configuration
commits are refused until a corrected configuration is accepted by
`ze signal reload`, or on a stored configuration by `ze config import`,
`ze config rollback`, `request data config rollback`, restore, or fleet hub
push. When no earlier configuration is recorded, on `ze -`, or when the
earlier version is refused too, Ze exits with status 1 and names what to
correct. When the hub returns, the pushed-configuration health monitor stops
immediately without waiting or writing `meta/config/last-known-good-pushed`.

Run `ze config validate <file>` with a new release before restarting. Note
that `ze config cat` and `show config cat` print raw configuration text,
including secrets in plain text.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
