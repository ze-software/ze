# Handover: login identity design, failure declarations (2026-11-30)

Successor to `plan/handover/2026-11-29-mac-branch-rebase-and-designs.md`. Items of that handover not named below as done are still open there.

## Done in this session

- The branch `worktree-yang-enum-agreement` landed on main by rebase and fast-forward (main at 5d05863258 after the landing). The worktree is gone.
- `plan/release/fixes/spec-rfc2545-readvertise-on-condition-flip.md`: judge-approved (digest 03b282284a91) and approved by Thomas at the terminal. Status ready. The next commit touching it records Design-approved.
- Thomas's rule on failure declarations is in `ai/META-DECISIONS-SITUATIONAL.md` (b524cccf11). The skeleton `plan/release/fixes/spec-command-failure-declarations.md` carries it; it is not designed or judged.
- RFC 8522 audit records committed (45e914a686); the weak tests and the 307 defect are folded into the login spec (AC-28, AC-29).
- Rule: identifiers given to Thomas always come with a plain description (6219a0b26b, `ai/META-DECISIONS.md`; also in his global instructions).
- Login spec (`plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md`, 995a60c487):
  - C-1 Thomas (a): a browser with no session is redirected to `GET /login`; the looking glass's `open` mode stays unauthenticated, the web UI is always protected.
  - C-2 and C-8 Thomas: the shared-secret mode and its leaf are named `secret` on the looking glass, gNMI and MCP (MCP `bearer`/`bearer-list`/`token` renamed, no alias; `show gnmi` field `token-set` becomes `secret-set`). AC-30.
  - C-3, C-4, C-5 decided by the main session (Thomas: these have an obvious RFC-defined answer): 401/403/429 on the RFC 8522 API; gNMI with no auth-mode means `user`; header auth is HTTP Basic.
  - C-6 closed, not asked (provenance only).
  - Two rows added to the Design decisions of `docs/architecture/web-interface.md`.

## Open

1. Login C-7: Thomas's approval of each `departs` row in the spec's Design documents. The rows that only write in his own answers (C-1 to C-5, C-8) need no new approval. Present the others one at a time with before/after: TLS required for a non-loopback `secret` or `user` listener (api-surfaces door, the two `tls-listeners.md` rows); a change to the looking-glass or gNMI auth settings needs a restart (hub-engine door, `hub-architecture.md`); an RBAC denial answers 403 (`birdwatcher-compat.md` 3.1); the `doctor-and-health-checks.md` row.
2. Ask Thomas whether "token is a bad word" also covers the REST/gRPC shared token (the spec keeps that name today).
3. After C-7: run `ze-design-judge` (opus, reading in ranges) on the login spec, then present it for terminal approval.
   The judge's digest is stale: it judged d2ea30c9a7b5, and the spec has changed since (Thomas's 2026-11-30 ruling that the RFC 8522 API may be HTTP or HTTPS in `open` mode, AC-31 and C-9, added on that day). `./le spec design check` also reported two defects, both fixed in the spec in the same commit: the `docs/architecture/api/commands.md` Design decisions row (about spec line 372) quoted two fragments where the check wants one verbatim span, and now quotes the row's first two sentences whole; the `docs/architecture/mcp/overview.md` "Authentication" `departs` row had no entry under "Documents departed from", which now carries it as item 14. After those fixes the check reports only the stale digest. C-9 (does the API answer on a listener that serves HTTP only for want of a certificate) is open for the main session to decide before the judge runs.
4. Login spec line 55 cites the old path `plan/spec-login-identity-for-looking-glass-and-gnmi.md` (flagged by `./le spec citation check`).
5. Design `spec-command-failure-declarations` (fable), judge it, present it. The RFC 2545 spec depends on it.
6. The openconfig gNMI authentication documents under `rfc/` belong to the `standards/<publisher>/` move (main-95, `plan/handover/standards-folder-move.md`); repoint the login spec's citations by script when they move.
7. Reactor reds on main after the landing, all owned: the four RFC 2545 re-advertisement tests (the RFC 2545 spec builds the behaviour), the double-prepend refresh test (`spec-bgp-refresh-reapplies-export-policy`, a session is on it), three MRAI pacing probes (`plan/proposals/spec-bgp-mrai-pacing.md`).
8. Rule conflict to settle: the system door and `ai/rules/plugins.md` require YANG for every handler; `docs/architecture/api/commands.md` allows hidden plumbing without it.

9. Login spec C-9 (RFC 8522 API on a listener whose `tls` is unset and that fell back to plain HTTP for lack of a certificate): decided by the main session on 2026-11-30, to be written into the spec's C-9 row before the judge runs. The API answers there too, with the existing plain-HTTP warning. Reason: Thomas's ruling that in open mode the API answers on every listener the operator configures, HTTP or HTTPS ("No the API can be HTTP or HTTPS people using it can decide"); the operator configured that listener, and the warning already says it is plain HTTP. `rfc/short/rfc8522.md` records Section 6 as a divergence on any plain-HTTP listener.
10. `docs/architecture/pki/tls-listeners.md` line 25 cites `plan/release/features/spec-fleet-1-device-registry.md`, which no longer exists (`./le doc consistency`); not caused here.
