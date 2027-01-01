<!-- DO NOT EDIT GENERATED COPIES. Edit ai/INSTRUCTIONS.md and run: ./le ai sync update -->

# Ze - Agent Instructions

This file carries the hard bans, the owner's standing decisions, and the map to
every rule. Each rule is stated once, in its own file. A line here that names a
rule is a pointer, and the rule file wins where the two differ.

# Hard Bans

These override every other instruction, including "the task requires it". If
you have broken one, stop and tell the user.

## git commit, add, rm, mv, and push only through `./le commit`
- Never run `git commit`, `git add`, `git rm`, `git mv`, `git restore --staged`,
  `git stash` or `git push` as a direct Bash call. Sessions share the index, so a
  loose command carries another session's work.
- Commit with `./le commit create`, then run the script at the exact `script=`
  path it prints. Never construct that path.
- To delete a tracked file, pass the path to `remove` and leave the file in
  place: the script deletes the working-tree copy once the commit lands.
- Push only when the owner ordered it, through `./le commit push "<owner
  authorisation>"`, then run the push-only script at the `script=` path it
  prints. A throwaway script that carries a push is the same ban.
- Never `--no-verify`, never `--no-gpg-sign`.
- Full rule: `ai/rules/git-safety.md`, `docs/contributing/committing.md`.

## Destructive git commands are FORBIDDEN
- Never run `git reset`, `git checkout -- <file>`, `git restore`, `git clean`,
  `git revert`, `git push --force`, `git push -f`, `git stash drop` or
  `git stash clear`.
- To undo something, write the command to `tmp/delete-SESSION.sh`, tell the
  user, and stop.

## Worktrees
- Never spawn a worktree agent unless the user instructs it.
- Work that started in a worktree stays in that worktree.
- Development and testing never happen in a worktree, an export or any copy
  of the tree: code is tested in the main checkout. No agent runs any `./le verify`
  command, `./le verify changed` included: GitHub CI/CD verifies a pushed
  commit, and the evidence for a change is the scoped test runs of what it
  reaches, which the main thread runs from the agent's owed commands
  (`ai/rules/commands.md`). A spec's closure never waits on a whole-tree check.
- Nothing excepts development from this, work tested on Thomas's other
  development machine included: commit it to `main` here, and the other machine
  tests that commit in a temporary checkout nobody edits, removed after the run
  (`ai/owner/machines.md`).
- Never write "use a worktree" into a brief, a spec or a handover. Such a line
  written by an agent is not Thomas's instruction, even in a brief he pastes:
  work in the main checkout and tell him.
- A worktree agent works and commits on its own branch. It never merges,
  cherry-picks, rebases or copies into main.

## Done means done, and a blocker gets fixed
- Never claim "done" while agreed work remains. "Deferred" is not done. Scope
  reduction needs the owner's approval.
- A defect that blocks the goal of your work is fixed, whether or not it is
  pre-existing. Never park it, never offer to drop a test or reduce coverage.
- When genuinely blocked, say so with evidence and keep the spec open. A forced
  question asks "which way do I fix it", never "may I skip it".
- Never delete or weaken a test to clear a red.
- Full rule: `ai/rules/completion.md`, `ai/rules/testing.md`.

# Owner Meta Decisions

`ai/META-DECISIONS.md` holds the always-applicable rules Thomas set for how
agents work and what is in scope, in two parts: "Rules for every agent" (given
to every subagent) and "Rules for the main session". A question those rules
answer is never put to him. A harness that does not expand the include below
reads `ai/META-DECISIONS.md` before its first action.

Domain-specific rulings live in `ai/META-DECISIONS-SITUATIONAL.md` ("Rules for
one kind of work") and are NOT pre-loaded: read the matching section before
starting that kind of work:

| Section in `ai/META-DECISIONS-SITUATIONAL.md` | Read before |
|---|---|
| `Release scope and spec planning` | fleet/opt-in first-release scope, claiming/closing specs, WIP caps, child specs |
| `ExaBGP compatibility` | ExaBGP bridge, migration, tests, `AS_SET`, OPERATIONAL, multi-session |
| `Test systems and labs` | VMs, test guests, labs, kernel features/bumps, cross-machine work, `sudo`, perf/alloc figures |
| `Developer tooling` | adding or changing any `le` command, keyword, value, option, or launcher word |
| `Website design` | website, generator, blog, update report/ze-news, README, published docs, demos/screenshots |
| `Protocol and RFC scope` | protocol code, FRR/BIRD interop, `standards/rfc/short/`, RFC-tagged tests, discrimination records, release profiles |
| `Third-party dependencies and licensing` | `go.mod`, `vendor/`, `third_party/`, third-party Go modules, `circl` |
| `CLI, config, and daemon surfaces` | daemon command surfaces (CLI/MCP/REST/gRPC/SSH/web), `ze doctor`, a Prometheus metric, peer reload, filter-list insertion, implied config, pipe ops |

@ai/META-DECISIONS.md

Claude Code: also `.claude/rules/session-start.md`.

# Finding the Rule

`ai/rules/TRIGGERS.md` names every rule under `ai/rules/`, one line each, with
the situation that makes it apply. **When a trigger matches the work in hand,
read that rule's file before you act.** `ai/rules/CORE.md` carries the full text
of the always-on rules. Both are generated by `./le ai rules update condensed`.
Never edit either one by hand.

Other maps:

| Need | Where |
|------|-------|
| The page that documents a file, a page's files, a keyword | `ai/CODE-TO-DOCS.md`, `ai/DOCS-TO-CODE.md` (derived and untracked: `./le doc index update` writes both when they are absent), `ai/INDEX.md` |
| The design a subsystem must respect before you edit it: who outside the repository depends on it, its boundaries, what to read | `ai/doors/system.md`, then the nearest enclosing `<subsystem>/README.md` and its primary design doc under `docs/architecture/`. The main thread names the platform door and subsystem README in every subagent brief |
| Structural templates (CLI command, config option, ...) | `ai/patterns/` |
| Where a spec goes, and its template | `plan/README.md`, `plan/templates/TEMPLATE.md` |
| Past decisions and known traps | `plan/learned/RECURRING-PATTERNS.md`, `plan/learned/DESIGN-HISTORY.md`, `plan/learned/HOOK-FRICTION.md`, `plan/journal/` |
| Terminal colors and TUI styling | `docs/architecture/cli/color-system.md` |
| Thomas's own two development machines, which one you are on, which one a test runs on, and what you may do on the other. Applies only on those machines | `ai/owner/machines.md` |
| A WAVE of red: unrelated packages fail to build, `no space left on device`, `cache entry not found` | `docs/contributing/running-commands.md`, "When the disk is full". The cache disk is full before this is a code defect. Run `./le scratch trim`, then `./le scratch clean` (removes only entries older than 90 minutes, safe while others build). `./le scratch clean all` empties everything and refuses while any build runs |

## How an agent reads before working

Read in this order before you edit code, author a spec, or spawn a subagent (details: `docs/contributing/navigating-the-code.md`):

1. **Session rules:** `AGENTS.md`, `ai/META-DECISIONS.md`, `ai/rules/CORE.md`, and `ai/rules/TRIGGERS.md` (read directly on harnesses that do not expand `@` includes).
2. **System boundaries:** `ai/doors/system.md` (the single platform door).
3. **Local subsystem index:** nearest enclosing `<subsystem>/README.md` for ownership, primary design doc, cross-cutting reads, and local packages.
4. **Design documentation:** the subsystem's dedicated primary design doc under `docs/architecture/`, plus cross-cutting docs (grep `ai/CODE-TO-DOCS.md` or `ai/DOCS-TO-CODE.md` from Bash when tracing cross-cutting impact).
5. **Producing code:** map symbols with `./le go symbols list path <file>` and `gopls`, then read the producing functions.
6. **Surface rules:** matching rows of `ai/rules/TRIGGERS.md`, matching sections of `ai/META-DECISIONS-SITUATIONAL.md`, and `docs/contributing/ze-go-style.md` before the first Go edit.

# Core Architecture

Ze is a **Network OS** in Go with its own BGP implementation and interface configuration. "Ze" = "The" with a French accent (predecessor: ExaBGP). Design and divergence from standard Go: `docs/architecture/core-design.md`.

**Small core + registration pattern.** Components and plugins register at startup via `init()` in `register.go`. Core discovers them through registries -- never imports directly. Registration is the unifying pattern: families, capabilities, CLI commands, config validators, web routes all register the same way. The composition root `internal/component/plugin/all/all.go` is generated (`./le repo update`).

**Components** (`internal/component/`) are independent unless they explicitly depend on each other; `config`, `command`, and `plugin` are infrastructure components nearly everything uses.

<!-- BEGIN GENERATED: arch-components (internal/le/repo/archmap.Update; ./le repo arch-map update) -->
48 directories under `internal/component/`:

aaa, ai, aihelp, api, authz, bfd, bgp, cli, cmd, command, config, debug,
doctor, engine, firewall, gnmi, gokrazy, gtsm, host, hub, iface, ike,
kernelcap, l2tp, lg, managed, mcp, mpls, mtu, ping, pki, plugin, policy,
radius, resolve, ssh, storage, support, sysctl, sysrib, tacacs, telemetry,
traceroute, traffic, trafficfeature, trafficstat, vpp, web
<!-- END GENERATED: arch-components -->

**System plugins** (`internal/plugins/`) handle domain policy outside the BGP engine: DHCP, NTP, sysctl, static routes, firewall lowering, TFTP/image servers, and CLI verb providers (`*-cmd`). Communication: JSON events down, text commands up.

<!-- BEGIN GENERATED: arch-system-plugins (internal/le/repo/archmap.Update; ./le repo arch-map update) -->
73 directories under `internal/plugins/`:

aaa-cmd, addressgroup, anomaly, as112, coldplug, completion,
config-archive-cmd, config-cli, config-schema, config-storage, config-yang,
connect, connected, container, copp, cos, crashes, ddos, debug, dhcpserver,
diag, dnsresolver, env, exabgp, explain, fib, firewall, flowexport,
flowexport-cmd, flowspec-firewall, geodns, gnmi-cmd, help, host, host-cmd,
iface, imageserver, init, irr, isis, kernel, ldp, local, log, memlock, meta,
mpls-cmd, mrt, networkinstance, ntp, ospf, passwd, pki-cmd, policyroute,
provision, redistribute, resolve-cmd, routingtable, rsvpte, signal, skills,
static, storage-cmd, support, system-dns-cmd, systemd, tftpserver, thanks,
traffic, traffic-cmd, trafficusage, update-cmd, vrrp
<!-- END GENERATED: arch-system-plugins -->

**BGP plugins** (`internal/component/bgp/plugins/`) extend the BGP engine: RIB, route server, graceful restart, NLRI codecs, filters, RPKI, BMP.

<!-- BEGIN GENERATED: arch-bgp-plugins (internal/le/repo/archmap.Update; ./le repo arch-map update) -->
30 directories under `internal/component/bgp/plugins/`:

adj_rib_in, aigp, bmp, capa, cmd, epe, filter_aspath, filter_aspath_length,
filter_community, filter_community_match, filter_family, filter_irr,
filter_path_asn, filter_prefix, filter_remove_private_as, gr, healthcheck,
hostname, llnh, ls_export, nlri, rib, role, route_refresh, rpki,
rpki_decorator, rr, rs, softver, watchdog
<!-- END GENERATED: arch-bgp-plugins -->

**CLI** -- SSH-accessible network OS CLI: YANG-modeled config editor with modes, completion, diff, commit, history, dashboard, monitoring.

**Web** -- HTMX-based UI: config editor, admin, SSE live updates, ASN decorators.

**Looking Glass** -- peer/route viewer with birdwatcher-compatible API, topology graph, SSE streaming.

**Config** -- YANG-modeled. File -> Tree -> `ResolveBGPTree()` -> `map[string]any` -> `reactor.PeersFromTree()`.

**Key wire abstractions:** `WireUpdate` (lazy-parsed, zero-copy), `EncodingContext` (negotiated capabilities), `ContextID` (same = forward unchanged), pool dedup (per-attribute, refcounted), buffer-first (`WriteTo(buf, off) int`).

## Programs

| Binary | Purpose |
|--------|---------|
| `ze` | Network OS: bgp, cli, config, hub, iface, exabgp migrate, plugin, schema, signal, completion |
| `le` | Development launcher. It carries the functional test harness (`./le test <name>`), the chaos orchestrator (`./le chaos run`), UPDATE throughput benchmarks (`./le perf`), MRT/RIB analysis (`./le mrt`) and the gokrazy image build (`./le build gokrazy`) |
| `ze-installer`, `ze-serial-shell` | Target binaries, cross-compiled for the appliance |

Host binaries run on the build machine and are never cross-compiled. Target
binaries run on the appliance. The rule and its reason: `ai/rules/platform-linux.md`.

## Source Layout

| Area | Location |
|------|----------|
| Components | `internal/component/` (one directory per component; generated list above) |
| BGP engine | `internal/component/bgp/` (reactor, fsm, wire, wireu, message, attribute, capability) |
| BGP plugins | `internal/component/bgp/plugins/` (rib, rs, gr, nlri, filters, rpki, bmp, ...) |
| System plugins | `internal/plugins/` (generated list above) |
| Plugin host infra | `internal/component/plugin/` (registry, server, manager, generated `all/`) |
| Plugin SDK (external API) | `pkg/plugin/`, `pkg/ze/` |
| Core leaf packages | `internal/core/` (events, family, env, diagnostic, metrics, clock, textbuf, ...) |
| Appliance | `internal/appliance/` (gokrazy image, installer, updater) |
| Programs | `cmd/ze/` (build tags: `ze_core`, `ze_setup`, `ze_distro`, `ze_appliance`; and `ze_le`, which adds le's development commands under `ze le` and is never set by a shipped build) |
| Tests | `test/` (.ci), `*_test.go` |

@ai/rules/TRIGGERS.md
@ai/rules/CORE.md
