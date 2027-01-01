# Spec: static-route-lost-with-its-proof

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P1 |
| Subsystem | forwarding |
| Release reason | A commit that removes `connected`, or a crash of its process, takes a working static route out of the kernel for good. A commit that Ze refuses can do it too. |
| RFC gaps | - |
| Depends | spec-refused-commit-changes-nothing-2-plugins-that-act-because-they-run.md |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Every statement about the code was read on 2027-01-01. Nothing was run.

## Task

The system RIB programs a static route whose gateway no route covers. It records the install as unproved, because Linux may know a network that Ze does not. When a route that covers the gateway arrives, the install becomes proved. When that route goes, `cascadeRecompute` reads "proved before, unproved now" as a lost path and withdraws the static route. A route that is unproved and not installed is not installed again (`cascadeRecompute`), and the same route announced again changes nothing (`recomputeForwarding`). So it stays away until something covers its gateway again, or until the operator removes it and adds it again.

That is right when the network is gone. It is wrong when the network is still there and only the report of it ended:

| What happens | Why the route is lost |
|---|---|
| An accepted commit removes the last block that needs `connected`. The rollback of a `commit confirmed` that added the block is such a commit: it is an accepted reload to the earlier config | `connected` takes its networks out of the Loc-RIB when it stops (`withdrawLocalPaths`). The kernel still has them |
| The process of `connected` dies | The same. For a process of its own the engine takes the routes out (`withdrawPluginRoutes`) |
| A commit that removes `connected` is rejected by the hub at the end | `reloadConfig` stops `connected` before the last steps of the hub. The route goes, and comes back when `connected` runs again |
| A commit adds a route that covers the gateway, such as a default route through `ppp0`, and the commit fails after the applies | The static route becomes proved over the new route. The undo removes the new route, and the static route goes with it. `connected` takes no part |

The last two break the ruling of 2027-01-01 (`plan/records/ruling-refused-commit-changes-nothing.md`): a commit that fails leaves everything as it was.

Goal: a static route that the kernel can still forward stays in the kernel, or comes back at once, when the route that proved it goes.

**Why this is a spec of its own.** `plan/release/fixes/spec-refused-commit-changes-nothing-2-plugins-that-act-because-they-run.md` decides when a plugin acts, and with it a failed commit that adds `connected` or `bgp` touches no static route. The cases here are about what the system RIB does when a proof goes. They need other files, and two of them are about commits that Ze accepts and about crashes.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/rib/unified-locrib.md` - next-hop resolution, and the two readers of the Loc-RIB
  → Constraint: both readers, the local one and the one in a process of its own, queue prefixes and read the Loc-RIB again. A reason put on a change does not reach them.
  → Constraint: under "Authoritative selected views" the page says "Only those final values are published". A design that publishes a withdrawal and an install for one prefix departs from it.
- [ ] `docs/architecture/forked-route-install.md` - a route producer in a process of its own
  → Constraint: such a producer holds no Loc-RIB. The engine owns its routes and takes them out when the connection ends.

## Current Behavior

**Source files read:**
- [ ] `internal/component/sysrib/sysrib.go` - `cascadeRecompute`, `fibInstall`, `recomputeForwarding`. `installedPath.proved` says that a path was proved, and not by which source. `recomputeForwarding` and `recordOSInstalledWinner` drop the record of an install
- [ ] `internal/component/sysrib/nhresolver.go` - `ResolveWithTransport`: the walk ends at a path with no next hop. A route that names a device alone is such a path, as a connected network is
- [ ] `internal/plugins/connected/locrib.go` - `withdrawLocalPaths`
- [ ] `internal/component/plugin/server/dispatch_route.go` - `withdrawPluginRoutes`
- [ ] `internal/component/plugin/server/reload.go` - `reloadConfig` stops a removed plugin before the hub accepts

**Facts found in five rounds of design on the other spec:**
- A proved entry names the device that the walk found, and an unproved entry names none. Linux adds the device itself, so `ip route` gives the same text. VPP holds them as two different paths.
- A static route can have its gateway inside another static route. Its unproved entry names its own gateway, and Linux refuses that. A replacement that Linux refuses leaves the old entry in place, so a change to the unproved entry needs a withdrawal first. While the system RIB applies its config it holds one change for each prefix, and that would lose the withdrawal.
- A default route over a gateway on the same network gives no proof without `connected`: the walk finds the default route twice and ends with no path.
- A default route that names a device alone does give a proof. A static route with its gateway on the LAN is then programmed through that device. Ze does that today on a router without `connected`.
- A memory of what the route was before the proof is hard to keep. It is lost when a commit removes the route and the undo adds it again, when a connected network has the prefix of the route itself, and when the route first arrives while `connected` runs.
- A route that is kept after its source ended has to go later, when another route that it needs goes.

**Behavior to preserve:**
- A route whose gateway loses its address is withdrawn while `connected` runs
- A route leaves the kernel when the static, OSPF or BGP route that carried it goes, and nothing else reaches its gateway

**Behavior to change:**
- What the system RIB does when a proof goes and the plane can still forward

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Proved and unproved routes | `internal/component/sysrib/sysrib.go` `installedPath`, `cascadeRecompute` | Withdraws a route that lost its proof | Extends. How is open, see `## Design` |
| Routes that the system makes | `internal/core/redistevents/registry.go` `RegisterOSInstalled`, `OSInstalled` | `connected` declares that the kernel holds its routes without Ze | A candidate to tell a network that stays from a route that Ze takes out |
| A source that the Loc-RIB refuses | `internal/core/rib/locrib/refused_source.go` `RefuseSource` | One list of sources for all tables | The model for a list of ended sources, if the design needs one |

## Design

Open. Two shapes are known, and neither is judged for this spec:

| Shape | For it | Against it |
|---|---|---|
| A route that loses its proof is withdrawn, and then installed again as unproved. So it is what it would be on a router where nothing ever proved it | No memory and no mark of a source. It covers all four cases of the task in one rule | The route is away for a moment. Linux refuses the install when the network is really gone, and Ze then warns with `fib-sync-failure`. VPP takes the install, and then drops the packets that a shorter route carried before. It departs from "Only those final values are published" |
| The Loc-RIB marks a source that ended, and the system RIB keeps the routes that it proved | The route never leaves the kernel | It needs the mark in both readers, so a field in the page of the routing view. A kept route has to go later with the route that carried it. It does not cover the last case of the task |

The first one is the one to try first, because it is the smaller. It has to be checked on VPP.

## Data Flow

### Entry Point
- The stop or the death of `connected`, and the undo of a commit

### Transformation Path
1. The covering route leaves the Loc-RIB
2. Each reader of the system RIB gets the prefix, and the cascade works out the routes that depend on it
3. The FIB writers get the change

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ Plugin | The feed of a system RIB in a process of its own, and the end of the connection of a forked `connected` | No |

### Integration Points
- `cascadeRecompute` - the one reader of `installedPath.proved`

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A reload that removes `connected` | → | the cascade | `test/reload/removed-connected-keeps-static-route.ci` |
| A reload that adds a default route through a device, and fails after the applies | → | the cascade | `test/reload/refused-commit-keeps-route-it-covered.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A static route has its gateway on a connected network. A commit adds `connected` and is accepted, and a later commit removes it | The static route is in the kernel after each of the two | None: both commits keep the static route in the config |
| AC-2 | AC-1 with the process of `connected` killed in place of the second commit, with `connected` in the daemon and in a process of its own, and with the system RIB in one | The same | The same |
| AC-3 | AC-1 and AC-2 on a router that also has a static default route over another gateway on the same network | Both static routes are in the kernel, each over its own gateway | None: the config keeps both |
| AC-4 | `connected` runs, and a commit that removes it is rejected by the hub at the end | `ip route` gives the same text before and after the commit | The routes that the config holds |
| AC-5 | No `connected` runs, and a static route has its gateway on the LAN. A commit adds a default route through a device, and fails after the applies | `ip route` gives the same text before and after the commit, with the static route in it | The static route: the config holds it |
| AC-6 | `connected` runs, and the address that covers the gateway is removed | The static route leaves the kernel, as today | Routes with another gateway |
| AC-7 | Static route A has its gateway inside static route B. A commit removes B, once with `connected` running and once without it | A leaves the kernel, as today | Routes that do not need B |
| AC-8 | OSPF runs in a process of its own, a static route has its gateway inside an OSPF route, and the process is killed | The static route leaves the kernel, as today | None: Ze takes the OSPF route out |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRouteOutlivesItsProof` (`internal/component/sysrib`) | AC-1 to AC-5, with the local and the forked reader | |
| `TestRouteGoesWithTheRouteThatCarriedIt` (`internal/component/sysrib`) | AC-6 to AC-8, with the local and the forked reader | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `removed-connected-keeps-static-route` | `test/reload/removed-connected-keeps-static-route.ci` | AC-1, AC-2 | |
| `refused-commit-keeps-route-it-covered` | `test/reload/refused-commit-keeps-route-it-covered.ci` | AC-5 | |

## Subsystems changed
- `internal/component/sysrib` - what a lost proof means

## Implementation Steps

1. **Phase: Wiring** -- the two `.ci` files, which show whether the four cases of `## Task` happen as the code reads
2. **Phase: design** -- choose the shape on what phase 1 showed, on Linux and on VPP

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output): `./le test unit pkg path ./internal/component/sysrib/` and `./le test functional reload`, run by the main thread
