# Spec: vrf-management-listeners -- Management listeners in `network { instance }`

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | config |
| Priority | P3 |
| Subsystem | mgmt-security |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`); putting management listeners in a `network-instance` needs them first |
| RFC gaps | - |
| Depends | `plan/post-release/features/spec-vrf-3-linux-instances.md`, `plan/post-release/features/spec-vrf-4-protocols-and-services.md` (the device follower of child 4a), `plan/release/fixes/spec-env-cli-layering-and-system-log.md` (the last case of AC-16 of the Phase 4 spec). For AC-8 and AC-9 on VPP also `plan/post-release/features/spec-vrf.md`, `plan/post-release/features/spec-bgp-netns.md` |
| Phase | 4 |
| Handoff | - |
| Updated | 2026-12-24 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Phase 4 companion child of `plan/post-release/features/spec-vrf-0-umbrella.md`. It is child 4b of `spec-vrf-4-protocols-and-services.md`, which also holds the criteria of the lockout check and of `ze.web.listen` and its siblings (AC-10, AC-15, AC-16, AC-29, AC-31 for SSH, and AC-33 there). `internal/core/vrfnet` (`SO_BINDTODEVICE` helper) lands in Phase 3 (`spec-vrf-3-linux-instances.md`). `spec-vrf-4-protocols-and-services.md` owns outbound clients (`TACACS+`, `RADIUS`, `DNS`, `RPKI`, `NTP`, `syslog`). This child owns **inbound management listeners** (`ssh`, `web`, `rest`, `grpc`, `gnmi`, `mcp`, `lg`, `prometheus`, and every other `ze:listener` service):

- **Multi-listener per-instance syntax (owner choice, 2026-12-21):** Ze services already use named `list server` / `list listener` entries under `environment { <service> { ... } }` carrying `uses zt:listener`. Adding `leaf network-instance` (defaulting to `default`) to the shared `zt:listener` grouping lets one service bind **multiple IPs across different network-instances** (including the same IP and port in two different instances).
- **Reload migration keyed by `(network-instance, addr)`:** `cmd/ze/hub/listener_migrate.go` (`serviceChange` and `Reconfigurable`) currently diffs only `oldAddr` vs `newAddr`. Moving `0.0.0.0:2222` from `default` to `mgmt` leaves the address and port unchanged and would silently do nothing. Extend `serviceChange` and `Reconfigurable` to key and diff listeners by `(network-instance, addr)` so changing `network-instance` on an unchanged IP:port triggers a real rebind before commit returns, with rollback on bind failure.
- **Under `interface backend kernel`:** `vrfnet.Listen` binds `SO_BINDTODEVICE` to the Linux l3mdev VRF device (`default` or omitted binds no device). Requires `net.ipv4.tcp_l3mdev_accept=0`, `net.ipv4.udp_l3mdev_accept=0`, and `net.ipv4.raw_l3mdev_accept=0` (Phase 3, `spec-vrf-3-linux-instances.md`) so the same IP and port work in two instances and unbound default sockets never receive non-default instance traffic.
- **Under `interface backend vpp`:** depends on `plan/post-release/features/spec-bgp-netns.md` (changing `vpp.lcp.netns` default from `"dataplane"` to `""`, host namespace, because Ze cannot bind inside `"dataplane"`). `vpp.lcp.enabled` is a **router-wide** switch, and `spec-vrf.md` extends `SetupLCPPair` beyond `dummy`/`bond` to cover `ethernet` (and VLAN subinterfaces) while resolving the `linux_nl_plugin.so` route-copy vs local-multicast conflict cleanly on pinned VPP `v26.06`. Host-side return routes also require `fib kernel` enabled beside `fib vpp`. For any non-default `network-instance` hosting listeners when `vpp.lcp.enabled` is true, `vpp.lcp.netns == ""`, `fib kernel` is enabled, and the instance has LCP-shadowed interfaces, `spec-vrf.md` mirrors the instance onto a matching Linux l3mdev VRF device (same table ID `1000..1999`) for its TAP shadows so `vrfnet.Listen` `SO_BINDTODEVICE` works identically on both backends.
- **Exact-or-reject on VPP:** if a non-default `network-instance` is configured on any `ze:listener` under `interface backend vpp` while `vpp.lcp.enabled` is false, `vpp.lcp.netns != ""`, `fib kernel` is not enabled for host return routes, or the instance has no LCP-shadowed interfaces (or before LCP-VRF mirroring lands), config verify and `ze config validate` MUST refuse it with an error naming the instance, why VPP cannot bind the host socket in that instance, and the exact fix. It MUST never silently bind in the default host table. `network-instance default` (or omitted) stays accepted on VPP without LCP mirroring.

VyOS reference: T9559 (`~/Code/github.com/vyos/vyos-1x`), two fixes on 2026-11-05 that remain our pitfalls:

| VyOS commit | Defect | Ze criterion |
|-------------|--------|--------------|
| `1b5bdef24` | `vrf default` was taken as a device named `default`; binding the test socket failed and was reported as "port already used" | AC-3 |
| `0949562e1` | A missing or misspelt VRF made the port check report the port as free, so the error went unnoticed | AC-4 |

## Required Reading

### Architecture Docs
- [ ] `plan/post-release/features/spec-vrf-0-umbrella.md` - shared `network-instance` architecture and Phase 4 scope
- [ ] `docs/architecture/config/syntax.md` - listener conflict detection at parse time
- [ ] `docs/architecture/pki/tls-listeners.md` - TLS rotation does not rebind hub listeners
- [ ] `cmd/ze/hub/listener_migrate.go` - live listener migration and rollback

## Current Behavior (MANDATORY)

**Source files read:**
- [x] `internal/component/config/listener.go` - `ListenerEndpoint{Service, Protocol, IP, Port, Freebind, V6Only}`; `DiscoverListenerServices` walks every `ze:listener` list in the schema.
- [x] `internal/component/config/cli/cmd_validate.go` - `config.CollectListeners` then `config.FindListenerConflict`; a clash becomes `config-listener-conflict`.
- [x] `cmd/ze/hub/listener_migrate.go` - `serviceChange` and `Reconfigurable` compare only `oldAddr` vs `newAddr`, with no `network-instance` dimension.
- [x] `internal/component/ssh/yang/ze-ssh-conf.yang` and `internal/component/web/yang/ze-web-conf.yang` - already use named `list server` carrying `uses zt:listener`.
- [x] `internal/component/api/rest/server.go` and `internal/component/gnmi/server.go` - bind through `net.ListenConfig` without `vrfnet`.

**Behavior to preserve:**
- A listener with no `network-instance` (or `default`) binds as today.
- Conflict detection by protocol, address, and port inside one `network-instance`.
- Missing `network-instance` is judged from configuration, never by probing a socket.

**Behavior to change:**
- `zt:listener` carries `leaf network-instance` (defaulting to `default`), enabling multiple listeners per service across different instances.
- Conflict check keys on `(network-instance, protocol, ip, port)`.
- `listener_migrate.go` keys and diffs listeners by `(network-instance, addr)`.
- Every management listener binds through `internal/core/vrfnet`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| Listener discovery | `internal/component/config/listener.go` `DiscoverListenerServices` | Finds every listener from the schema | Extends: `network-instance` leaf comes from shared `zt:listener` |
| Listener conflict check | `internal/component/config/listener.go`, `cmd_validate.go` `FindListenerConflict` | Refuses two listeners on one protocol, address, and port | Extends: key gains `network-instance`; `default` equals omitted |
| VRF socket helper | Phase 3 (`spec-vrf-3-linux-instances.md`), `internal/core/vrfnet` | Listen and Dial bound to a VRF device via `SO_BINDTODEVICE` | Reuses: every management listener binds through it |
| Listener migration | `cmd/ze/hub/listener_migrate.go` `serviceChange`, `Reconfigurable` | Rebinds REST, gRPC, web, LG, MCP, and SSH by `oldAddr`/`newAddr` | Extends: keys and diffs by `(network-instance, addr)` so changing instance on `0.0.0.0:2222` rebinds and rolls back cleanly |
| Doctor | `internal/core/diagnostic/codes.go` `config-listener-conflict` | Names a listener conflict | Extends: missing `network-instance` gets its own code |
| VPP LCP TAP shadows | `internal/plugins/iface/vpp/lcp.go` `SetupLCPPair` | Host TAP shadows without l3mdev enslavement or Ethernet calls | Relies on Phase 3 (`spec-vrf.md`) and `spec-bgp-netns.md`: `vpp.lcp.netns == ""`, router-wide `vpp.lcp.enabled`, Ethernet `SetupLCPPair`, multicast-safe `linux-nl` / `fib-vpp` resolution on `v26.06`, `fib kernel` enabled, mirrored l3mdev VRF devices |
| Data-plane verdict gate | `internal/component/config/dataplane_verdict.go` | Evaluates kernel/VPP refusals at verify | Extends: refuses non-default `network-instance` on any `ze:listener` under `vpp` when `vpp.lcp.enabled` is false, `vpp.lcp.netns != ""`, `fib kernel` is missing, or the instance has no LCP-shadowed interfaces |

## Data Flow (MANDATORY)

### Entry Point
- Config: `leaf network-instance` inside shared `zt:listener` under `environment { <service> { server <name> { ... } } }`.

### Transformation Path
1. Parse: each listener endpoint carries its `network-instance`; `default` or omitted means no VRF device.
2. Validate: verify `network-instance` exists in `network { instance }` registry (never probing a socket); check conflicts per `(network-instance, protocol, ip, port)`; on VPP, refuse non-default instance when `vpp.lcp.enabled` is false, `vpp.lcp.netns != ""`, `fib kernel` is missing, or the instance has no LCP-shadowed interfaces.
3. Bind / reload: `listener_migrate.go` diffs `(network-instance, addr)` and binds through `vrfnet.Listen` (`SO_BINDTODEVICE`), rolling back on bind failure.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config to listener | `zt:listener` endpoint value | No |
| Listener reload | `(network-instance, addr)` diff in `listener_migrate.go` | No |
| Listener to kernel | `vrfnet.Listen` (`SO_BINDTODEVICE`) | No |

### Integration Points
- Every `ze:listener` service's bind call and `Reconfigurable` implementation
- `internal/component/config/listener.go` and `cmd_validate.go`
- `cmd/ze/hub/listener_migrate.go`
- `internal/core/diagnostic/codes.go`

## Risks & Assumptions

| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Moving SSH on `0.0.0.0:2222` to `mgmt` silently does nothing on reload | Reload reports no change | Key `serviceChange` and `Reconfigurable` by `(network-instance, addr)` |
| R-2 | Listener in `mgmt` stays reachable from `default` | AC-1 test reaches it | `SO_BINDTODEVICE`, proven in netns and QEMU tests |

## Wiring Test (MANDATORY)
| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| `environment { web { server mgmt { ip 0.0.0.0; port 3443; network-instance mgmt; } } }` | -> | `vrfnet.Listen` | `vrf-mgmt-listener.ci` (`test/plugin/`, `option=needs-linux`) |

## Acceptance Criteria
| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Web, SSH, gNMI, gRPC, MCP, LG, and exporter each with `network-instance mgmt` | Each answers in `mgmt` and is unreachable from `default` |
| AC-2 | One service binding two listeners on the same address and port in different instances (`default` and `mgmt`) | Accepted; no conflict; both listeners run simultaneously |
| AC-3 | Listener with `network-instance default` on a free port | Accepted identically to an omitted `network-instance`; never looks up a device named `default` |
| AC-4 | Listener naming `network-instance mgnt` that is not configured | Refused at verify and `ze config validate` from config (never socket probe), naming the missing instance |
| AC-5a | The configuration is valid, and something outside Ze removes the device of the instance, after the interfaces applied at a start or while the listener runs | The listener waits, and the other listeners serve. `show doctor` names the listener, the device and the fix. The listener opens when the device appears, with no commit |
| AC-5b | A commit or reload opens a listener in an instance, or moves one into it, while the device is absent. It changes nothing under `network` or `interface` | The commit is refused, the message names the listener and the device, and the running listeners stay as they were |
| AC-5c | The same commit or reload also changes something under `network` or `interface` | Ze makes the device again first, and the listener opens in the instance. If Ze cannot make the device, the commit is refused as in the row above |
| AC-6 | Reload changes `network-instance` on an unchanged address and port (`0.0.0.0:2222` from `default` to `mgmt`) | `listener_migrate.go` detects the `(network-instance, addr)` diff, rebinds in `mgmt` before commit returns, and rolls back on failure |
| AC-7 | Listener status from every surface | Shows its `network-instance` |
| AC-8 | Under `interface backend vpp` with `vpp.lcp.enabled` true, `vpp.lcp.netns == ""`, `fib kernel` enabled, and LCP-shadowed Ethernet/bond/dummy interfaces in `mgmt` | Each listener binds via `SO_BINDTODEVICE` to the mirrored Linux `mgmt` l3mdev device (with Phase 3's multicast-safe `linux-nl` / `fib-vpp` resolution) and is unreachable from VPP table `0` |
| AC-9 | Under `interface backend vpp` when `vpp.lcp.enabled` is false, `vpp.lcp.netns != ""`, `fib kernel` is missing, or `mgmt` has no LCP-shadowed interfaces | Refused at verify and `ze config validate` naming the instance and exact fix; never silently binds in default host table |
| AC-10 | Under `interface backend vpp`, listener with `network-instance default` or omitted | Accepted normally with no LCP mirroring requirement |

## TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestListenerConflictPerNetworkInstance` | `internal/component/config/listener_test.go` | AC-2 | |
| `TestDefaultInstanceIsNoVRF` | `internal/component/config/listener_test.go` | AC-3 | |
| `TestMissingInstanceNamedNotConflict` | `internal/component/config/listener_test.go` | AC-4 | |
| `TestListenerMigrateNetworkInstanceChange` | `cmd/ze/hub/listener_migrate_test.go` | AC-6 | |
| `TestListenerVPPRequiresLCPAndShadowedIface` | `internal/component/config/listener_test.go` | AC-9 | |
| `TestListenerVPPDefaultInstanceAllowed` | `internal/component/config/listener_test.go` | AC-10 | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `vrf-mgmt-listener` | `test/plugin/vrf-mgmt-listener.ci` | AC-1, AC-2, AC-5a, AC-5b, AC-5c, AC-6 in netns | |
| `vrf-listener-missing` | `test/parse/vrf-listener-missing.ci` | AC-3, AC-4 | |
| `vpp-vrf-mgmt-listener` | `test/vpp/vpp-vrf-mgmt-listener.ci` | AC-8, AC-9, AC-10 on VPP with Ethernet LCP | |

## Files to Modify
- `internal/component/config/listener.go`, `internal/component/config/cli/cmd_validate.go`
- `cmd/ze/hub/listener_migrate.go` - key `serviceChange` and `Reconfigurable` by `(network-instance, addr)`
- Shared `zt:listener` YANG grouping (`network-instance` leaf) and each management listener's bind call via `internal/core/vrfnet`
- `docs/architecture/config/syntax.md`

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Judge a missing `network-instance` from config, not by probing a socket | Probe-bind in the VRF (VyOS) | Probe confuses a missing device with a busy or free port (T9559) |
| Key listeners and reload diffs by `(network-instance, addr)` | Diff address strings only | Moving `0.0.0.0:2222` to `mgmt` otherwise looks like a no-op |
| Outbound clients (`TACACS+`, `RADIUS`, `DNS`, `RPKI`, `NTP`, `syslog`) owned by `spec-vrf-4-protocols-and-services.md` (`vrfnet` owned by Phase 3 `spec-vrf-3-linux-instances.md`) | Leave outbound clients unowned | SSH in `mgmt` cannot authenticate via TACACS+ in `mgmt` without dialing in `mgmt` |

## Checklist
- [ ] Tests written and passing
- [ ] `vrf-mgmt-listener` and `vpp-vrf-mgmt-listener` pass
