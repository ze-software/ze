# Healthcheck

Ze's healthcheck plugin monitors service availability by running shell commands and controls BGP route announcement/withdrawal via watchdog groups. It is the successor to ExaBGP's healthcheck program.
<!-- source: internal/component/bgp/plugins/healthcheck/healthcheck.go -- runHealthcheckPlugin -->

## Quick Start

```ze
bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
    healthcheck {
        probe dns {
            command "dig @127.0.0.1 example.com +short"
            group hc-dns
        }
    }
    peer upstream {
        connection {
            local { ip 192.0.2.1 }
            remote { ip 192.0.2.2 }
        }
        session {
            asn { remote 65001 }
            family { ipv4/unicast { prefix { maximum 1000 } } }
        }
        filter {
            import { final deny }
            export { final accept }
        }
        update {
            attribute { origin igp; next-hop self; }
            nlri { ipv4/unicast add 10.0.0.1/32; }
            watchdog { name hc-dns; withdraw true; }
        }
    }
}
```

The `bgp-healthcheck` plugin depends on `bgp-watchdog` -- both are loaded automatically when healthcheck config is present.

The example sets `withdraw true` so the route stays held until the probe
announces it. If `withdraw` is omitted or set to `false`, the watchdog route
is announced when the BGP session reaches Established, matching ExaBGP.
Reload preserves the runtime state of an existing route; a newly added route
uses its configured initial state.
<!-- source: internal/component/bgp/plugins/watchdog/config.go -- collectWatchdogRoutes reads the boolean value -->
<!-- source: internal/component/bgp/plugins/watchdog/config_tx.go -- carryEntryState preserves existing state on reload -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- update-block watchdog withdraw default -->

The probe runs `dig` every 5 seconds (default). After 3 consecutive successes, the route `10.0.0.1/32` is announced. After 3 consecutive failures, the route is withdrawn.

## Configuration Reference

All leaves go under `bgp { healthcheck { probe <name> { ... } } }`.

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| `command` | string | (required) | Shell command. Exit 0 = success, non-zero = failure. |
| `group` | string | (required) | Watchdog group name. Must be unique across all probes. |
| `interval` | uint32 | 5 | Seconds between checks. 0 = check every `fast-interval` until the probe is UP or DOWN, then stay dormant. A probe with `disable true` runs no check at any value. |
| `fast-interval` | uint32 | 1 | Seconds between checks during RISING/FALLING states. |
| `timeout` | uint32 | 5 | Command timeout in seconds. Process group killed on timeout. |
| `rise` | uint32 | 3 | Consecutive successes before UP. |
| `fall` | uint32 | 3 | Consecutive failures before DOWN. |
| `withdraw-on-down` | boolean | false | When true, withdraw route on DOWN/DISABLED. When false, re-announce with down-metric/disabled-metric. |
| `disable` | boolean | false | Admin disable. Probe enters DISABLED immediately. |
| `debounce` | boolean | false | When true, dispatch a watchdog command on a state change, not after every check. A command that failed is sent again after the next check. |
| `up-metric` | uint32 | 100 | MED value when UP. |
| `down-metric` | uint32 | 1000 | MED value when DOWN (when withdraw-on-down is false). |
| `disabled-metric` | uint32 | 500 | MED value when DISABLED (when withdraw-on-down is false). |
<!-- source: internal/component/bgp/plugins/healthcheck/yang/ze-healthcheck-conf.yang -- YANG leaves -->

### IP Management (internal mode only)

```ze-routing-probe
ip-setup {
    interface lo
    dynamic false
    ip 10.0.0.1/32
    ip 10.0.0.2/32
}
```

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| `interface` | string | - | Target interface for VIPs. |
| `dynamic` | boolean | false | When true, remove IPs on DOWN/DISABLED, restore on UP. |
| `ip` | leaf-list | - | VIP addresses in CIDR notation. |

The `interface` is one of the default instance: Ze refuses an interface that a named
[network instance](../network-instances/index.md) lists, because BGP announces the addresses
from the default instance.
<!-- source: internal/component/bgp/plugins/healthcheck/register_interface_use.go -- init -->

IPs are added at probe startup (before the first check), regardless of the `dynamic` setting. Non-dynamic probes keep IPs present through all states except EXIT. Not available in external plugin mode.
<!-- source: internal/component/bgp/plugins/healthcheck/ip.go -- ipTracker -->

### Hooks

```ze-routing-probe
on-up "curl -X POST http://notify/up"
on-down "curl -X POST http://notify/down"
on-disabled "curl -X POST http://notify/disabled"
on-change "logger -t healthcheck state=$STATE"
```

Each hook is a leaf-list (multiple commands per event). Hooks execute asynchronously in goroutines with a 30-second timeout and process group kill. The `STATE` environment variable is set to the current state name (UP, DOWN, DISABLED, etc.). State-specific hooks fire before on-change hooks.
<!-- source: internal/component/bgp/plugins/healthcheck/hooks.go -- runHooks -->

## FSM States

| State | Description |
|-------|-------------|
| INIT | Initial state at startup. |
| RISING | Consecutive successes accumulating (count < rise). |
| UP | Service healthy. Routes announced with up-metric. |
| FALLING | Consecutive failures accumulating (count < fall). |
| DOWN | Service unhealthy. Routes withdrawn or re-announced with down-metric. |
| DISABLED | Admin disabled via config. Check command not executed. |
| EXIT | Shutdown. Routes withdrawn, IPs removed. |
| END | State decided with `interval 0`, checks over. Routes and IPs left in place. |

A probe in END still counts as the state it decided. When that is DOWN,
`show bgp healthcheck | status` answers `healthy` false and `ze show doctor` reports
the probe. It runs no more checks, so after you repair the service, run
`ze clear bgp healthcheck <name>`.
<!-- source: internal/component/bgp/plugins/healthcheck/healthcheck.go -- decidedState, handleShowWithPipes -->
<!-- source: internal/component/bgp/plugins/healthcheck/doctor.go -- probeDownFinding -->

## Modes

**Withdraw mode** (`withdraw-on-down true`): Routes are announced when UP, withdrawn when DOWN or DISABLED.

**MED mode** (`withdraw-on-down false`, default): Routes are always announced. MED is set to `up-metric` when UP, `down-metric` when DOWN, `disabled-metric` when DISABLED. Upstream routers prefer the path with the lowest MED.

## CLI Commands

| Command | Description |
|---------|-------------|
| `show bgp healthcheck` | One row per probe inside `{"probes": [...]}` with all ten probe fields (also `\| status` and `\| summary`). |
| `show bgp healthcheck \| limit name <name>` | One row, with the ten fields of that probe. |
| `clear bgp healthcheck <name>` | Withdraw current route, reset FSM to INIT, re-check once the withdraw is done. The reply can return before the withdraw has run. Returns error if probe is DISABLED. |

`show bgp healthcheck` answers a `{"probes": [...]}` table and declares the
`tab` shape with a 10-column order. All row operators (`| count`, `| first`,
`| last`, `| match`, `| exclude`, `| where`, `| sort`, `| select`, `| hide`,
and `| fill`) act on its rows. The rows come back in ascending probe name.
<!-- source: internal/component/bgp/plugins/healthcheck/healthcheck.go -- handleShowWithPipes, commandDecls, pipeDecls -->

To announce or withdraw a watchdog group by hand, use
`request bgp watchdog announce <name>` or `request bgp watchdog withdraw <name>`.
See [Watchdog Commands](../command-reference/index.md#watchdog-commands).

If no peer has the group of a probe, Ze cannot announce or withdraw its routes.
`ze show doctor` reports the probe until a command succeeds. Add the group to a
peer, or correct `group`.

The probe sends the refused command again until it succeeds, so a group that a
reload adds gets the state the probe is in, with no state change:

| Probe | When it sends a refused command again |
|-------|---------------------------------------|
| UP or DOWN, `interval` above 0, with or without `debounce` | After its next check, every `interval` |
| `disable true`, `interval` above 0 | Every `interval` |
| `interval 0`, with or without `disable true` | Every `fast-interval`. The probe goes to END when the command succeeds. |

The plugin logs one warning for each state change. Ze also logs one error,
`dispatch-command-args failed`, each time the command is refused, and `ze show errors`
carries `doctor-plugin-request-refused` for the plugin while the refusals last.
<!-- source: internal/component/bgp/plugins/healthcheck/healthcheck.go -- runProbe, resendRefusedCommand -->
<!-- source: internal/component/bgp/plugins/healthcheck/doctor.go -- reportWatchdogDispatchFailed, runtimeDoctorCheck -->
<!-- source: internal/component/plugin/server/dispatch.go -- dispatchCommandArgsResponseInInstance -->
<!-- source: internal/component/bgp/plugins/watchdog/server.go -- handlePoolAction -->

## Migration from ExaBGP

Ze's healthcheck replaces ExaBGP's `healthcheck.py` program. Key differences:

- Route attributes (communities, as-path, next-hop) are defined in BGP config, not in healthcheck config.
- MED override via a single watchdog group replaces per-state route definitions.
- Disable via `ze config set ... disable true` replaces file-poll mechanism.
- Hooks have a 30-second timeout (ExaBGP hooks can hang forever).
- Per-state community and as-path variation is not supported. Use separate watchdog groups if needed.
<!-- source: internal/component/bgp/plugins/healthcheck/hooks.go -- hookTimeout, the 30-second hook bound -->
<!-- source: internal/component/bgp/plugins/healthcheck/config.go -- Disable and the watchdog metric fields -->


## Feature overview

- [AS112 Anycast DNS](https://ze-software.net/release/master/features/#feature-as112) — Answer queries for special-use reverse DNS zones at an anycast node.


## Main guide

- [AS112 Anycast DNS guide](https://ze-software.net/release/master/guides/as112/)


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
