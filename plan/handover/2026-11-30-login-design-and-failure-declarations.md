# Handover: login identity design, failure declarations (2026-11-30)

Successor to `plan/handover/2026-11-29-mac-branch-rebase-and-designs.md`. Items of that handover not named below as done are still open there.

## Done in this session

- The branch `worktree-yang-enum-agreement` landed on main by rebase and fast-forward (main at 5d05863258 after the landing). The worktree is gone.
- `plan/release/fixes/spec-rfc2545-readvertise-on-condition-flip.md`: judge-approved (digest 03b282284a91) and approved by Thomas at the terminal. Status ready. The next commit touching it records Design-approved.
- Thomas's rule on failure declarations is in `ai/META-DECISIONS-SITUATIONAL.md` (b524cccf11). The skeleton `plan/release/fixes/spec-command-failure-declarations.md` carries it; it is not designed or judged.
- RFC 8522 audit records committed (45e914a686); the weak tests and the 307 defect are folded into the login spec (AC-28, AC-29).
- Rule: identifiers given to Thomas always come with a plain description (6219a0b26b, `ai/META-DECISIONS.md`; also in his global instructions).
- Login spec (`spec-login-identity-for-looking-glass-and-gnmi`, 995a60c487):
  - C-1 Thomas (a): a browser with no session is redirected to `GET /login`; the looking glass's `open` mode stays unauthenticated, the web UI is always protected.
  - C-2 and C-8 Thomas: the shared-secret mode and its leaf are named `secret` on the looking glass, gNMI and MCP (MCP `bearer`/`bearer-list`/`token` renamed, no alias; `show gnmi` field `token-set` becomes `secret-set`). AC-30.
  - C-3, C-4, C-5 decided by the main session (Thomas: these have an obvious RFC-defined answer): 401/403/429 on the RFC 8522 API; gNMI with no auth-mode means `user`; header auth is HTTP Basic.
  - C-6 closed, not asked (provenance only).
  - Two rows added to the Design decisions of `docs/architecture/web-interface.md`.

## Open

- Items 1, 2, 3, 4, 6, and 9 (`spec-login-identity-for-looking-glass-and-gnmi`, including OpenConfig gNMI authentication under `standards/rfc/`) are **closed** (landed in `86af40fcef` and `eff91fb66e`).
- Item 5: Design `spec-command-failure-declarations`, judge it, and present it (`spec-rfc2545-readvertise-on-condition-flip.md` depends on it).
- Item 7: Reactor reds on main after the landing, all owned: the four RFC 2545 re-advertisement tests (the RFC 2545 spec builds the behaviour), the double-prepend refresh test (`spec-bgp-refresh-reapplies-export-policy`), three MRAI pacing probes (`plan/proposals/spec-bgp-mrai-pacing.md`).
- Item 8: Rule conflict to settle: the system door and `ai/rules/plugins.md` require YANG for every handler; `docs/architecture/api/commands.md` allows hidden plumbing without it.
- Item 10: `docs/architecture/pki/tls-listeners.md` line 25 (`## Design decisions` row of 2026-11-23) cites closed `plan/release/features/spec-fleet-1-device-registry.md` (requires owner `decision-change` authorization to edit a Design decisions row).
