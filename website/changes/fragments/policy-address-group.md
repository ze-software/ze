---
spec: policy-address-group
topic: Config
feature: policy-address-group
---

## Before

Named address lists existed only inside individual firewall tables and could not be shared across services, protocols, or external plugins. Bare-host normalization and host-bits refusal lived inside the firewall parser alone, there was no explicit `none` keyword to mean nobody, and a mistyped member in an address list could abort startup before service scoping ran.

## After

Operators can define named lists of IPv4 and IPv6 addresses and prefixes once under `policy { address-group <name> { cidr [ ... ]; } }` and reference them as `@<name>` from any leaf using the shared `policy:address-member` type. Bare hosts normalize to `/32` or `/128` on every write path (including list keys), prefixes with host bits and IPv6 zone identifiers are refused with exact repair commands, explicit `none` stands alone to mean nobody at any position, defined empty groups may stand beside other members as placeholders while sole empty references and empty consumer lists are refused, and `invert yes` complements each represented address family. At startup, an invalid address group is isolated as a definition block and reported under `doctor-service-not-started` with its own fix, and any excluded service naming it carries that group's fix. External plugin modules that import `policy:address-member` gain offline validation, tab completion, and host-projected resolved prefixes on their own sections across configure, reload, rollback, and restore without reading the raw `policy` root or registering Go code in the daemon.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
