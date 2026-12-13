# Traffic Control Backends (`internal/plugins/traffic`)

Implements the concrete dataplane backends for `internal/component/traffic`: Linux tc/netlink (`netlink`, registered as `"kernel"`) and `ze_vpp`-gated VPP policer/classify (`vpp`, registered as `"vpp"`). Owns qdisc/class/filter/policer lowering, original root-qdisc snapshot/restore, commit-time backend verification, kernel capability checks, and GoVPP timeout/undo handling; does not own the shared traffic-control model, YANG config schema, or `show traffic control` formatting (`internal/component/traffic/`).

## Primary design document (read first)

- `docs/architecture/traffic/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag (`ze_vpp`) contracts |
| `ai/doors/forwarding.md` | Pluggable backend registry, exact-or-reject verification, tc ownership, and VPP traps |
| `docs/architecture/traffic/tc-original-qdisc-restore.md` | Persisting and restoring an interface's original root tc qdisc on withdrawal |
| `docs/architecture/traffic/cp-survival-3-egress-cs6-sched.md` | DSCP CS6 u32 selector for egress BGP priority scheduling |
| `docs/architecture/traffic/fw-7-traffic-vpp.md` | VPP traffic-control backend contract, exact-or-reject policy, and undo/reconcile rules |
| `docs/architecture/traffic/fw-7b-backend-hardening.md` | Context propagation, timeouts, and ops-seam unit testing for traffic backends |
| `docs/architecture/traffic/followup-vpp-traffic.md` | VPP classify-table attachment, DSCP/mark steering, and multi-class support |
| `docs/architecture/doctor-and-health-checks.md` | Kernel capability registration and doctor diagnostic codes |
| `docs/architecture/core-design.md` | Sections 14a/14b backend split and `ze:backend` commit-time capability gate |
| `docs/guide/traffic-control.md` | Operator `traffic-control { }` configuration and show output reference |
| `internal/component/traffic/README.md` | Companion component owning the backend-agnostic QoS model and `Backend` interface |
| `ai/digests/vpp-dataplane.md` | VPP process supervision and GoVPP binary API lifecycle |
| `ai/rules/platform-linux.md` | Linux-only netlink/VPP code, non-Linux stubs, and integration test markers |
| `ai/rules/protocol.md` | Exact-or-reject backend rules |

## Packages here

- `netlink` -- Linux tc/netlink `"kernel"` backend: qdisc/class/filter and ingress policer translation, original root-qdisc snapshot and restore, commit-time verifier, kernelcap checks, and non-Linux stub.
- `vpp` -- `ze_vpp`-gated VPP `"vpp"` backend (post-release): policer and classify-table lowering, commit-time verifier, GoVPP ops seam/timeouts, binapi blank-import anchor, and non-Linux stub.
