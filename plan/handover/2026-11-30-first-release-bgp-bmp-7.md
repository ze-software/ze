# Handover: first-release BGP and doctor specs, session 7 (2026-11-30, Linux server)

Ended on Thomas's order because tokens ran short. Session 6 (`plan/handover/2026-11-30-first-release-bgp-bmp-6.md`) has been retired: its open items are closed or carried below.

## Owner rulings this session (all recorded)

| Ruling | Where |
|--------|-------|
| A mandatory plugin failing at boot leaves only the management plane (sysctl, interface, iface-dhcp, firewall) running; ze exits only if one of those fails | docs/architecture/core-design.md Design decisions, 2026-11-30 row; child 1 C-11 (081d7ffaab, f5627271f4) |
| Messages to Thomas explain their terms and name the file he is asked about | ai/META-DECISIONS.md "Reports and messages" (00cf81a2a5) |
| A spec's design table carries rows only for documentation that bears on the change; the judge reads only those and the Design decisions sections | ai/META-DECISIONS.md (f534edf9c0); tooling fe0ab678c1 |
| BMP belongs to another session | not this line of work |
| Docker-host image and the bgp-protocol feature run wait (tokens; quiet hour) | unchanged |

## State

- `spec-doctor-coverage-6-bgp-engine` is **closed**.
- Two release doctor specs remain open:
  - `plan/post-release/features/spec-doctor-coverage-7-bgp-plugins.md` (status `in-progress`, owner-approved at digest `073c365f8b45`)
  - `plan/post-release/features/spec-doctor-coverage-14-system-plugins.md` (status `ready`, owner-approved at digest `c05456becb07`; first commit carrying it records `Design-approved`)

## Still open

- `bgp-protocol` feature run (`./le feature run feature bgp-protocol`): needs a quiet hour Thomas names. Then remove `.claude/worktrees/bgp-bmp-evidence` and `.claude/worktrees/item1`.
- `amd64` docker-host image build: waits on tokens.
- `docker create` took up to 1m47s under load, close to the 2-minute bound.

## Tool faults seen

- A plain `cat` of `tmp/spec-design/judged/...` was refused by the Bash hook as a write.
