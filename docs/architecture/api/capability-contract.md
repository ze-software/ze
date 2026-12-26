# API Capability Contract

## Implementation Status

| Feature | Status | Notes |
|---------|--------|-------|
| `msg-id` in events | ✅ Done | `internal/component/plugin/json.go` |
| `send bgp <sel> cached <id>` | ✅ Done | `internal/component/bgp/plugins/cmd/cache/` |
| `capability route-refresh` | ✅ Done | `internal/component/plugin/rr/` |
| `plugin session ready` | ✅ Done | `internal/component/plugin/plugin.go` |
| Refresh event handling | ✅ Done | `internal/component/plugin/rr/` |
| `bgp cache retain/release/expire <id>` | ✅ Done | `internal/component/bgp/plugins/cmd/cache/` |
| `bgp cache list` | ✅ Done | `internal/component/bgp/plugins/cmd/cache/` |
| Stage timeout | ✅ Done | Configurable per-plugin, default 5s |
| Config validation (GR/RR→API) | ✅ Done | Config validation |
| `borr`/`eorr` markers | ✅ Done | RFC 7313 full support, RIB plugin responds to refresh |
<!-- source: internal/component/bgp/reactor/reactor.go -- cache management -->

---

## TL;DR

| Concept | Description |
|---------|-------------|
| **Problem** | Some BGP capabilities (GR, RR) require API to resend routes |
| **Solution** | API owns RIB, controls cache lifetime via `bgp cache` |
| **Protocol** | `capability route-refresh` advertised at startup |
| **RIB** | API program owns all route storage |
| **Cache Control** | API retains cache entries for replay, releases when done |
| **Fail-fast** | GR/RR configured without capable API = refuse to start |

**Design history:** `plan/learned/DESIGN-HISTORY.md`, "Plugin system: architecture"
(retired summary 172). Its Evolution subsection carries the capability-declaration
chain and the RFC-scoped config-key rule; its Load-bearing invariants carry the
`PluginFailed()`/`proc.Stop()` obligation on every startup error path.

---

## Architecture

```
┌─────────────────────────────────────────────────────────────────────┐
│  Ze Engine (Minimal)                                              │
│  • FSM, parsing, wire I/O                                           │
│  • BGP cache (lifetime controlled by API via `bgp cache` commands)  │
│  • NO RIB, NO route storage                                         │
└─────────────────────────────────────────────────────────────────────┘
                    │ YANG RPC events + cached msg-ids
                    ▼
┌─────────────────────────────────────────────────────────────────────┐
│  API Process (Full RIB Owner)                                        │
│  • Route storage with pool deduplication                            │
│  • Best-path selection (if needed)                                  │
│  • Graceful restart state                                           │
│  • msg-id retain/release control                                    │
└─────────────────────────────────────────────────────────────────────┘
```

Engine delegates all route storage to API. Reference implementations: `bgp-rs`, `bgp-rib`.

---

## API-Dependent Capabilities

| Capability | API Responsibility |
|------------|-------------------|
| Route Refresh | Resend routes from RIB on `refresh` event |
| Enhanced Route Refresh | Send `borr`/`eorr` markers around resend |
| Graceful Restart | Retain routes across peer restart, replay on reconnect |

All other capabilities (ADD-PATH, 4-byte AS, etc.) are engine-handled.
<!-- source: internal/component/bgp/reactor/peer.go -- Peer capabilities -->

---

## BGP Cache Control

API controls BGP cache lifetime in engine:

| Command | Description |
|---------|-------------|
| `bgp cache retain <id>` | Keep in cache until released |
| `bgp cache release <id>` | Allow eviction (default 60s timeout) |
| `bgp cache expire <id>` | Remove immediately |
| `bgp cache list` | List cached msg-ids |
| `send bgp <sel> cached <id>` | Forward cached UPDATE to peers |

Cached forwarding and direct forwarding use the same destination attribute
treatment. The default is RFC 4271 Section 5: discard unknown non-transitive
optional attributes and pass unknown transitive optional attributes with
Partial set. A filter in a destination's export chain selects opaque
preservation by setting the forwarding treatment `preserve-opaque-attributes`.
The route-server plugin's `bgp-rs:transparency` step sets it toward configured
clients, implementing RFC 7947 Section 2.2 without making the cache depend on a
route-server role.
This selection does not change the plugin's ownership of cache lifetime.

### Graceful Restart Flow

```
1. Peer A announces route (msg-id 123)
2. Engine sends event to API
3. API stores in RIB, sends: bgp cache retain 123
4. ... Peer A goes down ...
5. ... Peer A reconnects ...
6. Engine sends state event: peer A up
7. API replays: send bgp A cached 123
8. API sends: peer A eor ipv4/unicast
```

### Long Outage (cache expired)

If cache was cleared (shouldn't happen with retain), API can re-announce from pool:

```
send bgp 192.0.2.1 raw hex <update-payload-hex> type update
```

---

## Startup Protocol (✅ DONE)

> **Status:** 5-stage startup with configurable per-plugin timeout.

1. Engine spawns process
2. Process completes 5 stages: Declaration → Config → Capability → Registry → Running
3. Each stage must complete within timeout (default 5s, configurable per-plugin)
4. All plugins must complete each stage before any can proceed
5. On timeout/failure: plugin marked failed, startup aborted

**Timeout configuration:**
```
bus {
    endpoint myapp {
        external {
            run ./myapp;
            timeout 10s;    # per-stage timeout (default: 5s)
        }
    }
}
```
<!-- source: internal/component/plugin/process/process.go -- Process timeout -->

See `docs/architecture/config/syntax.md` for full bus endpoint config options.

---

## Config Validation (✅ DONE)

> **Status:** Implemented in `validatePeerProcessCapsOnGraph`.
<!-- source: internal/component/bgp/config/bus_requirements.go -- validatePeerProcessCapsOnGraph -->

`validatePeerProcessCapsOnGraph` reads the peer's compiled bus filters (`DeliveryGraph`)
whenever a peer enables `graceful-restart` or `route-refresh`. When a
route-pushing plugin (declaring `bgp:update` or `bgp:raw`) is loaded, its
registered defaults satisfy the check with nothing written. If no loaded
participant can push routes to the peer — or if an operator's `bus` override
cuts every route-pushing sender from that peer — validation refuses the config
naming the overriding `bus` line and the fix:

```
peer 192.168.1.1: route-refresh requires a bus participant permitted to send bgp:update or bgp:raw to this peer
  ...
```

The capability needs a program that can re-advertise the routes a refresh asks
for. Either rail satisfies that requirement: ze builds the UPDATE from the
participant's route operation (`bgp:update`), or the participant hands over a
whole message it built itself (`bgp:raw`). The check reads the same compiled
bus filter predicate (`MayPushRoutes`) that `Peer.initialUpdateReporters` reads,
so a config that passes this check is a config whose announce will not be
refused.
<!-- source: internal/component/bgp/config/bus_requirements.go -- validatePeerProcessCapsOnGraph -->
<!-- source: internal/component/plugin/busgraph/delivery_graph.go -- DeliveryGraph -->

---

## Refresh Commands (✅ DONE)

> **Status:** Full RFC 7313 Enhanced Route Refresh support implemented.

**Router → API:** ✅ Implemented. The text event carries the uniform header, so
its `remote as` is the peer's AS, or `unknown` while a dynamic peer's AS is not
yet negotiated. The type token is `refresh`, `borr` or `eorr`:
```
peer 10.0.0.1 remote as 65001 received refresh 7 family ipv4/unicast
```

**API → Router:** ✅ Done (`refresh.go`, `reactor.go`)
```
peer peer-east borr ipv4/unicast
update text next-hop self nlri add 10.0.0.0/24
peer peer-east eorr ipv4/unicast
```
**RFC 7313 compliance:**
- Enhanced Route Refresh capability check before sending BoRR/EoRR
- Config `route-refresh` enables both RouteRefresh and EnhancedRouteRefresh capabilities
<!-- source: internal/component/bgp/format/text.go -- AppendRouteRefresh -->

---

## JSON Format

When `encoding json`:

```json
{"type":"bgp","bgp":{"message":{"type":"refresh","direction":"received"},"peer":{"address":"192.168.1.1","local":{"address":"192.168.1.2","as":65000},"remote":{"address":"192.168.1.1","as":65001}},"refresh":{"afi":"ipv4","safi":"unicast"}}}
{"type":"bgp","bgp":{"message":{"type":"borr","direction":"received"},"peer":{"address":"192.168.1.1","local":{"address":"192.168.1.2","as":65000},"remote":{"address":"192.168.1.1","as":65001}},"borr":{"afi":"ipv4","safi":"unicast"}}}
{"type":"bgp","bgp":{"message":{"type":"eorr","direction":"received"},"peer":{"address":"192.168.1.1","local":{"address":"192.168.1.2","as":65000},"remote":{"address":"192.168.1.1","as":65001}},"eorr":{"afi":"ipv4","safi":"unicast"}}}
```

A message Ze sent has the same shape with `"direction":"sent"`, in this format
and in the text one ([Process Protocol](process-protocol.md#5-stage-startup-protocol)).

---

## Per-Network-Instance Capability Scoping

`CapabilityInjector` scopes both global and per-peer OPEN capabilities by
normalized `network-instance` (`""` = `default` via
`networkinstance.ScopeFromWire`): `globalCaps` is keyed by instance name and
`peerCaps` is keyed by `capPeerKey{instance, selector}` so overlapping peer
addresses across VRFs never share or overwrite each other's capabilities.
`PluginCapability` and `InjectedCapability` carry `NetworkInstance`, and
`*InInstance` methods (`AddGlobalCapabilityInInstance`,
`AddPeerCapabilityInInstance`, `CapabilitiesForPeerInInstance`,
`PluginsWithPerPeerOpenPolicyInInstance`) query and mutate one VRF directly
while default-instance methods delegate cleanly.

`ReplacePluginCapabilities` and `ReplaceRPCPluginCapabilities` replace a
plugin's full multi-VRF declaration set atomically across instances without
self-conflict and without dropping surviving VRF OPEN-policy entries when a
reload or restart updates one VRF.
<!-- source: internal/component/plugin/registration.go -- CapabilityInjector, capPeerKey, PluginCapability, InjectedCapability, ReplacePluginCapabilities, ReplaceRPCPluginCapabilities, CapabilitiesForPeerInInstance, PluginsWithPerPeerOpenPolicyInInstance -->

---

## Design Decisions

1. **Timeout**: Default 5s per stage, configurable per-plugin via `timeout` keyword
2. **Startup**: All-or-nothing (any process failure = reactor fails)
3. **Respawn**: Re-confirm capability on every spawn. Stage 3 installs capabilities via `CapabilityInjector.ReplacePluginCapabilities`, so a restarted generation replaces any kept declarations from its predecessor atomically without self-conflict and drops stale peer entries.
4. **OPEN-policy survival while down**: When a configured plugin that declared `WantsValidateOpen` and per-peer capabilities exits, fails a restart, or is mid-restart, its per-peer capability declarations remain injected and its name is recorded in `openPolicyOwedRecord` (`releaseOrKeepOpenPolicyCapabilities`). `PluginsWithPerPeerOpenPolicy` reads both live slots and that record so Ze still advertises the declared capability (RFC 9234 Section 4.1) and refuses incoming peer OPENs fail-closed with NOTIFICATION 2/11 (RFC 9234 Section 4.2) until a replacement reaches `StageRunning` (`clearOpenPolicyOwedForRunning`) or an accepted reload removes the plugin (`finishRemovalScope` / `unconfigureProcessless` via `clearOpenPolicyOwed`; a rejected reload preserves both). Non-validator plugins release their capabilities immediately at retire.
5. **RIB in API**: Engine has NO route storage - API owns all
6. **Cache Control**: API decides cache lifetime via `bgp cache` commands
7. **Polyglot**: API can be Go, Python, Rust, etc.
<!-- source: internal/component/plugin/server/startup.go -- engineStartupSink.onCapabilities -->
<!-- source: internal/component/plugin/registration.go -- CapabilityInjector.ReplacePluginCapabilities -->
<!-- source: internal/component/plugin/server/restart.go -- openPolicyOwedRecord, releaseOrKeepOpenPolicyCapabilities, clearOpenPolicyOwedForRunning, clearOpenPolicyOwed -->
<!-- source: internal/component/plugin/server/server.go -- PluginsWithPerPeerOpenPolicy -->
<!-- source: internal/component/plugin/server/startup_removal.go -- finishRemovalScope, unconfigureProcessless -->

---

## Reference Implementations

| Plugin | Use Case | RIB Type |
|--------|----------|----------|
| `bgp-rs` | Route Server (multi-peer) | ribIn (routes FROM peers) |
| `bgp-rib` | Full RIB (Adj-RIB-In/Out) | Both ribIn and ribOut |
<!-- source: internal/component/bgp/plugins/rs/ -- route server plugin -->
<!-- source: internal/component/bgp/plugins/rib/ -- RIB plugin -->

See `plan/spec-api-rr.md` for implementation details.

---

**Last Updated:** 2026-01-12 (configurable per-plugin stage timeout)
