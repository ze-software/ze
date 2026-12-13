# MPLS Forwarding Inspection (internal/component/mpls)

Owns the read-only `show mpls forwarding` command surface (`ze_mpls` feature gate) and the Linux kernel `AF_MPLS` netlink table reader registered with `internal/core/mplsfib`. Does not own MPLS label signaling protocols (`internal/plugins/ldp`, `internal/plugins/rsvpte`) or MPLS FIB programming (`internal/plugins/fib/kernel`, `internal/plugins/fib/vpp`).

## Primary design document (read first)

- `docs/architecture/mpls/mpls-kernel.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/routing-protocols.md` | MPLS forwarding boundaries, `ze_mpls` feature gate, and traps |
| `docs/architecture/mpls/README.md` | MPLS architecture directory index |
| `docs/architecture/ldp/mpls-ldp.md` | LDP label bindings and `(mpls-fib, entry)` producer flow |
| `docs/architecture/rsvpte/mpls-rsvp-te.md` | RSVP-TE LSP label entries and bypass tables |
| `docs/architecture/api/commands.md` | Builtin command registration and answer-shape contract |
| `docs/guide/mpls.md` | Operator-facing `show mpls forwarding` surface |
| `ai/digests/mpls-signaling.md` | End-to-end label signaling and forwarding table code flow |
| `standards/rfc/short/rfc3032.md` | MPLS label stack encoding and TTL propagation requirements |
| `ai/rules/platform-linux.md` | Linux-only netlink code and non-Linux refusal conventions |

## Packages here

- `.` (`internal/component/mpls`) -- `show mpls forwarding` command handler, Linux kernel `AF_MPLS` netlink reader, and non-Linux refusal stub
