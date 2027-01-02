# Routing-Dependent Plugin Exceptions in Apply Order

Thomas decided it on 2 January 2027.

## What he was asked and shown

In `plan/release/fixes/spec-refused-commit-changes-nothing-1-apply-order.md` ("Choices for
Thomas", Questions 1 and 2), he was asked two questions before building the dependency
apply order:

1. Should BGP filters keep changing before BGP, as today? (Communities, IRR, families,
   AS-path and private-AS filters; moving them after BGP means a restarted BGP session
   briefly runs with the previous filter.)
   Recommendation: Yes.
2. Should the other kept plugins that depend on a routing protocol (`bgp-role`, `bgp-rpki`,
   `bgp-rpki-decorator`, `bgp-gr`, `bgp-hostname`, `bgp-llnh`, `bgp-route-refresh`,
   `bgp-softver`, `bgp-watchdog`, `bgp-healthcheck`, `ddos-flowspec`,
   `redistribute-orchestrator`, `as112`, `bgp-ls-export`, `network-instance`,
   `routing-table`) stay where they are for now?
   Recommendation: Yes.

## His answer

"ok" (2 January 2027) to both questions.

## What it settles

- BGP filters keep applying before BGP as an explicit exception to the 2026-04-07
  dependency order.
- The other kept plugins that depend on a routing protocol stay before routing in this
  spec (`plan/release/fixes/spec-refused-commit-changes-nothing-1-apply-order.md`), so
  apply-order implementation proceeds without moving them now.
