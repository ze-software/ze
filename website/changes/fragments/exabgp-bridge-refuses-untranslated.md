---
spec: exabgp-bridge-refuses-untranslated
topic: ExaBGP Migration
---

## Before

Migrating an ExaBGP configuration or running a helper script through `ze exabgp plugin` could silently lose behavior when Ze lacked a translation or a fallback hid missing input:

- `ze exabgp migrate` dropped unhandled ExaBGP configuration leaves or containers without error, replaced inherited template `capability`, `family`, and `nexthop` blocks whole instead of merging them, left omitted or `family { all; }` neighbors without explicit `--family` flags (so `ze exabgp plugin` silently narrowed to `ipv4/unicast`), and had no warning for a neighbor-level `operational` block.
- ExaBGP helper scripts announcing `as-path ( ... )` or `as-path [ 65001 ] ( 65002 65003 )` with an `AS_SET` segment failed translation or were withdrawn on send.
- Standalone `ze exabgp plugin` flush requests used a retired RPC name, unencodable subscribed events were dropped at Debug only, and the ExaBGP compatibility test runner silently ignored unknown `option=` lines.

## After

Every ExaBGP translation and migration path now consumes input explicitly and refuses or warns on what it does not translate:

- `ze exabgp migrate` tracks every consumed node in a runtime ledger and refuses untranslated settings with the ExaBGP path, reason, and fix, while emitting documented-difference notices pointing to `docs/exabgp/exabgp-differences.md` for `multi-session` and `operational` (including neighbor-level `operational` blocks).
- Inherited `capability`, `family`, and `nexthop` blocks merge keyword by keyword with the neighbor winning on conflict (matching ExaBGP 6.0), and nameless VPLS blocks and repeated FlowSpec route names migrate without loss.
- Migrated `ze exabgp plugin` endpoints always carry explicit `--family` flags for every effective neighbor family, and `ze exabgp plugin` refuses to start when `--family` is omitted rather than defaulting to `ipv4/unicast`.
- Migrated ExaBGP scripts running through a verified `ze exabgp plugin` endpoint can originate `AS_SET` segments (`as-path ( ... )`, `as-path [ ... ] ( ... )`) under the RFC 9774 Section 3 operator transition exemption via a daemon-side non-wire process grant, while Ze's own CLI, API, config, relayed routes, and arbitrary external plugins remain refused naming RFC 9774 Section 3.
- Standalone bridge flushes dispatch `request peer <sel> flush` and return the ExaBGP error answer on failure, explicit `announce eor` sends a marker after initial sync, unencodable subscribed events log a once-per-type warning under `doctor-exabgp-unencodable-event`, and the ExaBGP test runner refuses unknown `option=` directives.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
