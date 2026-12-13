# Firewall Backends (internal/plugins/firewall)

Implements the concrete dataplane backends for `internal/component/firewall`: Linux nftables (`nft`, registered as `"kernel"`) and VPP ACL/NAT44-ED/classify (`vpp`, registered as `"vpp"` behind `ze_vpp`). Owns kernel/VPP lowering, atomic apply, readback, deadlines, and backend-specific verification, show handlers, and health checks; does not own the shared firewall model or multi-owner table registry.

## Primary design document (read first)

- `docs/architecture/firewall/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/forwarding.md` | Dataplane ownership rules, exact-or-reject verification, and kernel/VPP traps |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | `ze_` ownership prefix, legacy sweep, atomic batching, and filter-input restore |
| `docs/architecture/firewall/backend-command-dispatch.md` | Backend-dispatched `show firewall ruleset` and health-check registration |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | VPP ACL, NAT44-ED, classify lowering, rejection matrix, and read-merge-write bindings |
| `docs/architecture/doctor-and-health-checks.md` | Kernel capability registration and doctor diagnostic codes |
| `ai/digests/firewall.md` | End-to-end nftables apply ordering (sets before chains, chains before rules) |
| `ai/rules/platform-linux.md` | Linux-only integration test markers and build tags |
| `ai/rules/protocol.md` | Exact-or-reject backend rules |

## Packages here

- `nft` -- Linux nftables `"kernel"` backend (`google/nftables` lowering, atomic flush, deadlines, host-netns safety guard, readback, restore, `show firewall`, health and kernelcap checks)
- `vpp` -- VPP `"vpp"` backend (post-release, `ze_vpp`-gated: ACL, NAT44-ED, and classify lowering, commit-time verifier, and GoVPP reply timeout)
