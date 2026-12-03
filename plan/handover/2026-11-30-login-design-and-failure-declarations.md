# Handover: login identity design, failure declarations (2026-11-30)

The Mac rebase branch, `spec-login-identity-for-looking-glass-and-gnmi` (`86af40fcef`, `eff91fb66e`), `spec-config-archive-location-credentials` (`0c41a281ea`), and `spec-bgp-refresh-reapplies-export-policy` are all closed. `plan/release/fixes/spec-rfc2545-readvertise-on-condition-flip.md` is `ready`.

## Open

- Item 5: Design `plan/release/fixes/spec-command-failure-declarations.md`, judge it, and present it (`spec-rfc2545-readvertise-on-condition-flip.md` depends on it).
- Item 7: Reactor reds on main, owned: the four RFC 2545 re-advertisement tests (`spec-rfc2545-readvertise-on-condition-flip.md`) and three MRAI pacing probes (`plan/proposals/spec-bgp-mrai-pacing.md`).
- Item 8: Rule conflict to settle: the system door and `ai/rules/plugins.md` require YANG for every handler; `docs/architecture/api/commands.md` allows hidden plumbing without it.
- Item 10: `docs/architecture/pki/tls-listeners.md` line 25 (`## Design decisions` row of 2026-11-23) cites closed `plan/release/features/spec-fleet-1-device-registry.md` (requires owner `decision-change` authorization to edit a Design decisions row).
