# RSVP-TE Signaling Plugin (`internal/plugins/rsvpte`)

Owns the `ze_rsvpte` MPLS RSVP-TE signaling plugin (RFC 3209, RFC 2205, RFC 4090): raw IP protocol 46 transport, PATH/RESV/PathErr/ResvConf wire codec and validation, per-LSP FSM, bandwidth admission control, explicit routing and RRO recording, facility-backup Fast Reroute, MPLS FIB label emission, `show rsvp` handlers, doctor checks, and YANG schemas. Does not program kernel/VPP MPLS FIB entries directly (`internal/plugins/fib/`) or serve read-only MPLS forwarding views (`internal/component/mpls`).

## Primary design document (read first)

- `docs/architecture/rsvpte/mpls-rsvp-te.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag (`ze_rsvpte`) contracts |
| `ai/doors/routing-protocols.md` | Protocol boundaries, `NeedsDataPlane`, `(mpls-fib, entry)` bus contract, traps, and interop gates |
| `docs/architecture/rsvpte/README.md` | Index of RSVP-TE architecture documents |
| `docs/architecture/rsvpte/mpls-rsvp-te-fast-reroute.md` | Configured RFC 4090 facility-backup bypass LSPs, PLR repair, and merge-point identity |
| `docs/architecture/mpls/mpls-kernel.md` | Kernel AF_MPLS label programming and MTU metric traps |
| `docs/architecture/forked-route-install.md` | Table-0 ingress LSP route installation from a forked plugin via `routeinstall.Sink` |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check registration and diagnostic codes |
| `docs/architecture/api/commands.md` | `show` command registration, YANG RPC contracts, and answer shapes |
| `docs/guide/rsvp-te.md` | Operator configuration and `show` output reference |
| `ai/digests/mpls-signaling.md` | End-to-end MPLS signaling and label-programming flow |
| `standards/rfc/short/rfc3209.md` | RSVP-TE LSP tunnel extension requirements |
| `standards/rfc/short/rfc2205.md` | Core RSVP signaling, refresh, and error requirements |
| `ai/rules/rfc-compliance.md` | RFC quotes, wire diagrams, and discrimination-record obligations |
| `ai/rules/interop-and-goal-validation.md` | FreeRouter interop scenario and red/green discrimination rules |

## Packages here

- `.` -- RSVP-TE signaling engine, raw-IP transport, wire codec, message validation, per-LSP FSM, admission control, FRR/reroute, MPLS FIB/Loc-RIB integration, `show` handlers, doctor checks, and plugin registration.
- `yang` -- Embeds and registers the compiled `ze-rsvpte-cmd` and `ze-rsvpte-conf` YANG schema modules.
