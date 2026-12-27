# LDP Plugin (internal/plugins/ldp)

Implements the Label Distribution Protocol (RFC 5036) in downstream unsolicited mode for MPLS label-switching routers. Owns UDP Hello discovery, TCP session FSM, Label Information Base (LIB), wire codec, remote FEC-to-label binding publication, MPLS transit label event emission, doctor checks, and `show ldp` handlers; does not program kernel or VPP MPLS tables directly (`fib-kernel` and `fib-vpp` consume `(mpls-fib, entry)` events).

## Primary design document (read first)

`docs/architecture/ldp/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag (`ze_ldp`) contracts |
| `docs/architecture/ldp/mpls-ldp.md` | Detailed LDP discovery, TCP session FSM, LIB, and MPLS FIB integration design |
| `docs/architecture/mpls/mpls-kernel.md` | Kernel AF_MPLS programming semantics and known test traps |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check registration and diagnostic codes |
| `docs/architecture/api/commands.md` | `show ldp` command registration and response shapes |
| `ai/digests/mpls-signaling.md` | End-to-end MPLS signaling and label forwarding flow |
| `ai/rules/rfc-compliance.md` | Mandatory RFC quotes, wire diagrams, and conformance gates |
| `ai/rules/protocol.md` | Wire protocol and peer interop requirements |

## Packages here

- `.` -- LDP plugin registration, wire codec, UDP discovery manager, TCP session FSM, LIB, local label allocation, MPLS FIB event emission, doctor checks, and `show ldp` handlers.
- `client/ospf/yang` -- Embedded compiled YANG configuration schema (`ze-ldp-ospf-conf.yang`) augmenting OSPF interface `ldp-sync` settings under `ze_ldp && ze_ospf`.
- `yang` -- Embedded compiled YANG command (`ze-ldp-cmd.yang`) and configuration (`ze-ldp-conf.yang`) schemas for LDP.
