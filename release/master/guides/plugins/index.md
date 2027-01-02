# Plugins

Ze uses a plugin architecture for all features beyond core BGP session management. Plugins handle RIB storage, route reflection, graceful restart, RPKI validation, NLRI encoding, and more.
<!-- source: internal/component/plugin/registry/registry.go -- plugin registry; internal/component/plugin/all/ -- blank imports -->

## Choosing plugins

| Use case | Plugins | Why |
|----------|---------|-----|
| Announce your own routes to upstream | `bgp-rib` | Stores routes and elects the route to advertise, including admitted local origins |
| Pass routes between peers (transit) | `bgp-rib` (loaded with BGP) | The RIB advertises the elected route through each destination's [export policy](../route-reflection/index.md#without-route-reflection). Keep the registered bus defaults so the RIB sees incoming routes, tracks sent routes and can answer refresh requests. |
| Route server (IXP) | `bgp-rib` + `bgp-rs` + `bgp-adj-rib-in` | Forward routes between clients, replay on reconnect |
| With RPKI validation | Add `bgp-rpki` + `bgp-adj-rib-in` | Validate origin AS against ROA cache |
| With merged RPKI events | Add `bgp-rpki-decorator` (+ above) | Receive UPDATE events pre-merged with RPKI state |
| With graceful restart | Add `bgp-gr` | Hold routes across restarts (RFC 4724) |
| Service healthcheck | `bgp-healthcheck` + `bgp-watchdog` | Monitor services, control route announcement via MED or withdraw. [Guide](../bgp-healthcheck/index.md) |
| Monitor only (no route export) | No optional plugin required | BGP loads `bgp-rib`; peer bindings determine which events it stores and whether it may send updates |
| Interface-aware BGP | `iface` + `bgp-rib` | React to OS interface changes -- start/stop BGP listeners when addresses appear/disappear |
| Static routes | (auto-loaded) | Config-driven static routes with ECMP, weighted load balancing, BFD failover. A route of the main table or of a network instance competes with other protocols on `rib { distance { static } }` and the FIB plugin programs the winner; a named-table route is programmed directly. [Guide](../static-routes/index.md) |
| Policy library | `policy` (auto-loaded) | Owns `policy {}`, including address groups. It discovers filter types from the `ze:filter` YANG marker and defines the route fields filter chains can use. A `policy {}` section loads it, as does every protocol with a filter attachment through `Dependencies`. Ze refuses to start if the selected data plane would drop any part of `policy {}` |
| OSPF edge plugin | (auto-loaded) | `ospf {}` or `network { instance <name> { ospf {} } }` loads one VRF-aware `ospf` plugin process serving the default instance and every configured named network instance, isolating per-instance OSPFv2/OSPFv3 engines, LSDBs, routing tables, redistribution, single-hop BFD sessions, Graceful Restart keys, and metrics. [Guide](../ospf/index.md) |
| IS-IS edge plugin | (auto-loaded) | `isis {}` or `network { instance <name> { isis {} } }` loads one VRF-aware `isis` plugin process serving the default instance and every configured named network instance, isolating per-instance engines, LSDBs, routing tables, redistribution, and metrics. [Guide](../isis/index.md) |
<!-- source: internal/component/bgp/plugins/rib/register.go -- ribBusReceives, ribBusSends -->
<!-- source: internal/component/bgp/plugins/rib/rib_advertise_capture.go -- commitAdvertise -->
<!-- source: internal/component/bgp/plugins/rib/rib_ordinary_destination.go -- updateSelectedDestination -->
<!-- source: internal/component/plugin/busgraph/dissemination.go -- ResolveDisseminationOwner -->

NLRI family plugins (bgp-nlri-evpn, bgp-nlri-vpn, etc.) are loaded automatically when you configure the corresponding address family. You don't need to declare them.
<!-- source: internal/component/bgp/plugins/nlri/ -- NLRI plugin registrations with Families field -->

## Config-Driven Loading

You can start Ze to manage interfaces and add BGP later. Configure the
services you need. Ze finds the plugin for each configuration path,
resolves its dependencies and loads the plugins for the address families
you select. You need no separate list of these plugins in `bus`.
<!-- source: internal/component/plugin/server/startup_autoload.go -- getConfigPathAutoLoaded, getUnclaimedFamilyAutoLoaded -->

| To run | What to configure |
|--------|-------------------|
| Interface management without BGP | Use an [interface](../configuration-model/index.md#interface-configuration) block. Leave out `bgp` and any explicit BGP endpoints. |
| BGP | Add a `bgp` block with a [peer](../bgp-peering/index.md#minimal-peer) at the top level or inside a [network instance](../network-instances/index.md). One VRF-aware `bgp` engine and one process per built-in unicast BGP plugin (`bgp-rib`, `bgp-rpki`, `bgp-rpki-decorator`, `bgp-adj-rib-in`, `bgp-rs`, `bgp-rr`, `bgp-gr`, `bgp-role`, `bgp-filter-*`, `bgp-hostname`, `bgp-softver`, `bgp-llnh`, `bgp-route-refresh`, `bgp-aigp`) serve the default instance and every named network instance together, keeping per-VRF RIBs, sessions, policies, and metrics isolated while sharing RPKI/IRR caches. External scripts that serve one VRF attach via `bus { endpoint <name> { network-instance <vrf>; external { ... } } }`. |
| OSPF | Add an [OSPF](../configuration-model/index.md#ospf) block at the top level or inside a [network instance](../network-instances/index.md). |
| IS-IS | Add an [IS-IS](../configuration-model/index.md#is-is) block at the top level or inside a [network instance](../network-instances/index.md). |
| Static routing | Configure [static routes](../static-routes/index.md). Ze selects the forwarding table writer for the data plane when a route producer needs one. Use [FIB settings](../configuration-model/index.md#fib-programming) to configure the writer explicitly. |
<!-- source: internal/component/iface/register.go -- configRootInterface -->
<!-- source: internal/component/bgp/plugin/register.go -- configRootBGP -->
<!-- source: internal/plugins/ospf/register.go -- registerOSPF -->
<!-- source: internal/component/plugin/server/startup_autoload.go -- appendDataPlaneWriterWithReason -->

### Add BGP to a running router

Use a lab router that already runs Ze from `ze.conf` and accepts CLI
connections. Save a copy of the file. Run `ze show plugin list` to check
that this binary includes BGP. The list reports what the binary carries.
To see which endpoints the file implies before starting BGP, use
`ze show config source ze.conf '|' implied`.
<!-- source: internal/component/plugin/register.go -- dataPlugins, pluginRows -->
<!-- source: internal/component/plugin/server/autoload_reasons.go -- AutoLoadedEndpoints, EvaluateImpliedEndpoints -->
<!-- source: internal/component/config/cli/implied.go -- renderImpliedEnvelopeText -->

Add the [minimal peer](../bgp-peering/index.md#minimal-peer) to the active file.
Use your local and remote addresses, AS numbers, address families and
route policies. Validate the file before requesting a reload. Run the
second command only if validation succeeds.

```bash
ze config validate ze.conf
ze signal reload
```
<!-- source: cmd/ze/hub/main_reload.go -- handleSIGHUPReload, signalReload -->
<!-- source: test/reload/reload-add-bgp.ci -- BGP starts on reload -->

Run `ze cli -c "show config running | implied"` to inspect the settings
Ze applied. Look for the new BGP endpoints and the reason Ze loaded
each one. Run `ze cli -c "show bgp peer"` and
[verify the session](../bgp-peering/index.md#verify-the-session). If the peer is
listed but has not reached Established, check its connection settings
and the remote peer before adding plugin declarations.
<!-- source: internal/component/plugin/server/autoload_reasons.go -- AutoLoadedEndpoints -->
<!-- source: internal/component/config/cli/running_rpc.go -- handleShowConfigRunning -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->

If a required plugin fails to start, Ze refuses the reload and stops
the plugins it started for that change. Check `ze doctor` and the reload
log for the cause. Correct the file before trying again. A refused reload
leaves your edits on disk.
<!-- source: internal/component/plugin/server/startup_autoload.go -- startAutoLoadedWithMode, autoStopStartedPlugins, autoLoadRefusalProblem -->
<!-- source: cmd/ze/hub/main_reload.go -- sighupReload -->

To remove BGP, first plan for its sessions to close. Restore the saved
file if the lab change was the only edit. Otherwise remove the BGP
block and the settings that depend on it. Validate and reload again.
Ze stops BGP and keeps the daemon running. A plugin with several
configuration roots can remain active while another root still needs it.
<!-- source: test/reload/reload-remove-bgp.ci -- BGP removal on SIGHUP -->
<!-- source: internal/component/plugin/server/startup_autoload.go -- rootRemovalStopsOwner, stopCollectedProcesses -->

This procedure applies to built-in plugins. Changes to the declarations
of external programs require a restart. See [Loading Plugins](#loading-plugins)
and [Configuration Reload](../config-reload/index.md).
<!-- source: internal/component/plugin/server/reload_declarations.go -- RefuseChangedDeclarations -->

### When a nested setting loads a plugin

A config root can also be a list path. Policy routing registers
`ConfigRoots ["policy/route"]`, so it loads only when the config holds a
`policy { route ... }` entry; a `policy {}` block that holds only filters loads
the `policy` plugin and leaves policy routing (and the firewall it needs) out.
The config tree reports the path of every non-empty list beside its
containers, which is what lets a list path match.
<!-- source: internal/component/config/tree.go -- collectPaths -->
<!-- source: internal/plugins/policyroute/register.go -- configRoot -->
<!-- source: internal/component/policy/register.go -- init, PluginName -->
<!-- source: internal/component/policy/registry.go -- RootName -->
<!-- source: internal/component/config/dataplane_start_exclude.go -- leavesOutBootHolder -->

## Loading Plugins

Optional plugins and external programs are declared as endpoints in the `bus { }`
block. Built-in plugins set `internal <plugin-name>;`, and external programs use
an `external { run "..."; }` block. BGP loads `bgp-rib` automatically; an
explicit endpoint declaration is useful when naming that instance, running it in
a separate process (`process separate;`), or attaching bus-side filters:

```ze
bus {
    endpoint rib {
        internal bgp-rib;
    }
    endpoint adj-rib-in {
        internal bgp-adj-rib-in;
    }
    endpoint gr {
        internal bgp-gr;
    }
}
```

For an external process, set `run` to the command that starts your plugin.
Replace the example paths with your installed programs before you validate
the configuration. Offline validation starts each program to read its
declaration.
<!-- source: internal/component/config/declared_schemas.go -- queryExternalDeclarations -->

```ze-bus-external
bus {
    endpoint collector {
        external {
            run ./collector.py;
        }
        encoding json;
    }
}
```

### Bus Endpoint Settings

The system RIB uses the registration name `rib`. To run it in a separate process
over TLS connect-back, declare `endpoint system-rib { internal rib; process
separate; }`. The equivalent in-daemon block omits `process` (default
`in-daemon`): `endpoint system-rib { internal rib; }`. Keep the same route
policy and distance configuration with either placement. `bgp-rib` is a
different plugin: it stores BGP routes. See
[Route Policy](../route-policy/index.md#internal-and-external-system-rib) for the
forwarding and recovery behavior.
<!-- source: internal/component/sysrib/register.go -- init, runRouteViewPlugin -->
<!-- source: internal/component/sysrib/route_view_client.go -- openRouteViewMonitoredClient -->

| Field | Scope | Description |
|-------|-------|-------------|
| `internal` | endpoint | Registry name of a built-in plugin shipped inside the `ze` binary (mutually exclusive with `external`) |
| `network-instance` | `external` endpoint | Optional declared network instance (VRF) name. Pins an unmodified external plugin or ExaBGP script to that VRF: the daemon delivers only that VRF's events (omitting `network-instance` on the wire), stamps absent `network-instance` on inbound RPCs with the pin, and refuses cross-VRF requests (`doctor-plugin-request-refused`). Refused on `internal` endpoints because built-in plugins serve all configured VRFs from one process |
| `process` | `internal` endpoint | `in-daemon` (default) runs inside the daemon over an in-memory pipe; `separate` forks the `ze` binary over TLS connect-back while keeping the same registration identity and grants |
| `external > run` | `external` endpoint | Command to start an external program. Ze runs it as `/bin/sh -c <run>`, so quoting, pipes and variable expansion work |
| `external > respawn` | `external` endpoint | Whether Ze restarts the process when it exits. Read the section below before you write it |
| `external > timeout` | `external` endpoint | Startup stall timeout for this endpoint (e.g., `10s`, `1m`) |
| `external > on-exit` | `external` endpoint | Disposition of routes originated by this endpoint on exit: `withdraw` or `keep`. When written, the operator's leaf wins; when omitted, a running plugin's runtime statement (`SetExitDisposition`) decides, else `withdraw`. A stop of ze is not an exit of the endpoint: ze withdraws nothing then, and the routes go when the BGP sessions end |
| `encoding` | endpoint | Wire encoding of delivered events: `json` (default) or `text` |
| `delivery-queue-max` | endpoint | Optional upper bound (`64..1048576`) on the bounded lossless FIFO delivery queue; defaults to `65536` for ordinary endpoints and `256` for cache-consumer forwarding plugins (`bgp-rs`, `bgp-rr`) |
| `rib` | `endpoint`, `participant` | Optional `rib { to enable\|disable; from enable\|disable; }` block (both `enable` by default). Controls whether an endpoint or BGP participant exchanges routes with the RIB; changing a running endpoint's `rib to` requires restarting `ze` |
| `receive`, `send` | endpoint | Optional direction-grouped bus filters (`allow`, `from`/`to`, per-message `message <name>`) |
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- delivery-queue-max, leaf network-instance -->
<!-- source: internal/component/config/bus_validate.go -- ValidateBusConfig, parseSingleEndpointConfig -->

### Pinning an External Plugin or ExaBGP Script to a Network Instance

To run an unmodified external plugin or ExaBGP script inside a named VRF, set
`network-instance <vrf>;` on its `external` endpoint after declaring the
instance under `network { instance <vrf> { ... } }`:

```ze-bus-external
network {
    instance red {
        table 1001;
    }
}

bus {
    endpoint my-plugin-red {
        network-instance red;
        external {
            run ./my-plugin.py;
        }
        encoding json;
    }
}
```

An ExaBGP script uses the same `network-instance red;` leaf alongside
`run "ze exabgp plugin ...";`. Ze refuses `network-instance` on an `internal`
endpoint and refuses any undeclared VRF name. See
[BGP in a network instance](../network-instances/index.md#bgp-in-a-network-instance) for the
sessions themselves.
<!-- source: internal/component/plugin/server/endpoint_network_instance.go -- enforceEndpointNetworkInstance, enforceEndpointNetworkInstanceJSON -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- grouping bgp-instance-config -->

An `external` endpoint needs a shell on the host, because the `run` string is
given to `/bin/sh -c`. A gokrazy appliance image carries none, so an appliance
runs its plugins from `internal` endpoints. `ze doctor` reports the missing shell
under `doctor-plugin-shell-missing`, and a start that meets it names the shell
rather than the plugin.
<!-- source: internal/component/plugin/shell.go -- Shell, ShellAvailable -->

An endpoint name is 1 to 64 letters, digits and hyphens, the first a letter
or a digit: `collector` and `looking-glass` are accepted, `my_plugin` and
`feed.v2` are not. The forked process authenticates to ze under that name, and
ze binds the process's token to it, so the commit refuses any other form with
an error that names the allowed form. A config written before that refusal
still fails its load, and `ze doctor` reports each such block under
`doctor-plugin-connect-back-refused`. A process that connects back under a
name the form refuses, or with a token ze did not issue for that name, is
refused too: the refusal names the claimed name, never the token, and `show
doctor` lists it under the same code.
<!-- source: internal/component/plugin/ipc/plugin_name.go -- PluginNameForm, CheckPluginName -->
<!-- source: internal/component/config/validators.go -- ExternalPluginNameValidator -->
<!-- source: internal/component/plugin/doctor/check_external.go -- checkExternalPluginNames -->
<!-- source: internal/component/plugin/ipc/connect_back_refusal.go -- reportConnectBackRefused -->

A plugin whose registration declares `RunsInProcessOnly` cannot run with
`process separate;` or as an `external` endpoint: a forked process does not hold
the daemon state it reaches. The commit refuses
`process separate;` for it. `ze doctor` reports an `external` block that runs it
under `doctor-plugin-external-unsupported`, with the
in-daemon `internal` endpoint that runs it instead. `ze plugin <name>`
exits 1 for such a plugin and prints why, with the same `internal` endpoint as
its fix, and the daemon log carries those lines when an `external` block runs the
command. `l2tp-pool` refuses with a log line of its own once it has connected.
<!-- source: internal/component/plugin/doctor/check_external.go -- checkExternalInProcess, inProcessOnlyRegistration -->
<!-- source: internal/component/plugin/cli/main.go -- Run, inProcessOnlyError -->

### External Plugins with Their Own YANG Schema and Commands

An external plugin can bring its own YANG modules in its Stage 1 `schemas` list: a `-conf` module for its own configuration root (or an `augment` of a shared container such as `service`), a `-cmd` module for its CLI commands and argument leaves, and an `-api` module for MCP, REST, and gRPC command parameters. At `ze start`, the daemon parses the `bus` and `environment` blocks first (`config.FirstPass`), starts every declared external endpoint, reads each plugin's Stage 1 `schemas` list while holding Stage 1 unanswered, joins and publishes those modules once for the daemon's life, and then parses the full configuration against the combined schema. Each plugin continues its five-stage handshake in its startup tier without being forked a second time, and receives its configuration section at start and on every commit.
<!-- source: cmd/ze/hub/declared_plugins.go -- joinDeclaredPlugins -->
<!-- source: internal/component/plugin/stage1/early_stage1.go -- HoldDeclaredPlugins -->
<!-- source: internal/component/config/yang/publish.go -- PublishExternalModules -->

External endpoint declarations and their YANG modules are fixed until `ze` restarts. A reload (`SIGHUP` or commit) that adds, removes, or changes a `bus { endpoint <name> { external { run ... } } }` declaration is refused whole under `doctor-config-reload-refused`, leaving the running configuration unchanged. If a running external plugin restarts and declares different YANG modules than the ones published at start, that plugin is failed at Stage 1 under `doctor-plugin-schema-changed` and its commands are released until `ze` restarts. Invalid, clashing, or unheld-registration modules refuse startup and record `doctor-plugin-schema-refused`; a declared plugin that fails to declare records `doctor-plugin-schema-undeclared`.
<!-- source: internal/component/plugin/server/reload_declarations.go -- RefuseChangedDeclarations -->
<!-- source: internal/component/plugin/stage1/stage1_schema.go -- RefuseChangedSchema -->
<!-- source: internal/component/plugin/stage1/doctor_codes.go -- CodeDoctorPluginSchemaChanged, CodeDoctorPluginSchemaRefused, CodeDoctorPluginSchemaUndeclared -->

When no `ze` daemon answers, offline configuration commands (`ze config validate`, `fmt`, `dump`, `diff`, `graph`, `migrate`, `completion`, and `edit`) use `PublishDeclaredSchemas` to start declared external programs in query mode (`ZE_PLUGIN_MODE=declare`, never running their main loop) so Ze publishes their YANG schemas and bus declarations before it parses the config. Offline inspection commands (`doctor`, `support`, and `show plugin declarations`) use best-effort declaration queries so missing or non-executable external binaries can still be diagnosed. Running an external plugin command from the shell (`ze show ...`) forwards to the running daemon and reports the command unavailable when no daemon is running. See [YANG Schema Authoring](../../developers/plugins/schema/index.md) and [Adding Commands](../../developers/plugins/commands/index.md) for module examples and rules.
<!-- source: internal/component/config/declared_schemas.go -- SchemaWithDeclaredPlugins, PublishDeclaredSchemas, PublishDeclaredSchemasForInspection, queryExternalDeclarations -->
<!-- source: internal/component/config/cli/daemon_route.go -- suppliedQuestion -->
<!-- source: cmd/ze/internal/cmdutil/unheld.go -- unheld path routing -->

## When a Plugin Fails

`doctor-plugin-cleanup` means a plugin's original resources have no confirmed
release. Run `ze show warnings` to read the original cause and exit outcome.
Repair the reported native condition and confirm the original resources are
released before restarting service. A healthy replacement does not clear that
old warning. Plugins without a terminal cleanup declaration keep their existing
exit behavior.
<!-- source: internal/component/plugin/process/terminal_cleanup.go -- finishTerminalCleanup -->

**The plugin decides, not the configuration.** Every plugin tells ze at startup
what its own failure means, and ze does that.

| The plugin declares | What ze does when it fails |
|---------------------|----------------------------|
| `restart` | starts the plugin again, up to 5 times in 60 seconds and 20 in the life of the daemon |
| `ignore` | retires the ended process and its commands, families, pipe aliases, and answer shapes, records `doctor-plugin-stopped`, and carries on without the plugin |
| `fatal` | stops ze, which exits 1 so a service manager sees a failure |
| nothing | retires the ended process and carries on, the same as `ignore` |

`fatal` is open to any plugin, including one you wrote or one you downloaded.
Running a plugin is accepting its terms. If you disagree with a plugin's policy,
do not configure it, or change its code.

The `respawn` leaf states what YOU expect. It can ask for less than the plugin
permits and never for more:

| You write | The plugin declares | Result |
|-----------|---------------------|--------|
| nothing | anything | the plugin's declaration decides |
| `respawn false` | `restart` | the ended process is retired and left stopped when it exits |
| `respawn true` | `restart` | the plugin is started again, which it already was |
| `respawn true` | `ignore`, `fatal`, or nothing | **ze does not start.** The error names the plugin and the policy it declared |

The last row is deliberate. Honoring the leaf would restart a plugin whose
author forbade it, and honoring the declaration would leave what you wrote with
no effect. Ze picks neither in silence: remove the leaf, or run a plugin that
declares `restart`.

The leaf is spelled the way ExaBGP spells it, because an ExaBGP process block
carries the same option and a migrated configuration keeps working.

When a plugin ends without a successor (`ignore`, undeclared policy, `respawn
false`, or past its restart bound), ze retires the ended generation: its dead
slot and loaded mark are cleared, its commands answer as unknown, and its
families, pipe aliases, pipe filters, answer shapes, and non-OPEN-policy
capabilities are released. If the plugin validates per-peer OPEN policy (such as
`bgp-role`), ze keeps its per-peer capability declarations so peers with that
policy still fail closed until the plugin runs again or an accepted reload
removes it. The plugin stays configured, its `doctor-plugin-crashed` error event
remains in `show errors`, and `show doctor` / `show health` report
`doctor-plugin-stopped`.

There are two ways back without restarting ze:

- `ze request plugin restart <name>` starts any configured down plugin again
  and is the only action that lifts a respawn-limit disable
  ([command reference](../command-reference/index.md#request-plugin-restart)).
- A configuration reload (`ze signal reload` or `commit`) starts a configured
  down plugin that is not disabled by the respawn limit (or removes it cleanly
  if the candidate configuration no longer needs it).
<!-- source: internal/component/plugin/server/failure_policy.go -- applyFailurePolicy, retirePolicyExit, retireRefusedExit, retireEndedGeneration -->
<!-- source: internal/component/plugin/server/register_plugin_restart.go -- handlePluginRestart -->
<!-- source: internal/component/plugin/process/manager.go -- RestartReenabled -->



## When a Reload Changes a Plugin's Config

A plugin that reads a section of the config is asked to check a reload's
candidate before anything is applied, then to apply it, and to put its previous
config back if the commit fails. A plugin that registers those handlers either
takes the change at commit or refuses the reload at that check, naming the leaf
and the restart steps. A plugin that registers no apply handler, and does not
declare that it applies nothing, refuses at that check every reload that
changes a section it reads: the commit fails, the running config stays in
force, and the error names the plugin, the changed sections and the restart
that delivers the change at startup. What each plugin does with a reload, and
which leaves need a restart, is listed once, in [config reload](../config-reload/index.md),
under "Plugin config changed" and "What Requires Restart".
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- configVerifyCallback, refuseWithoutApply -->

## When a Reload Changes a Plugin's Capability

A plugin that adds a capability to ze's OPEN (`bgp-softver`, `bgp-hostname`,
`bgp-role`, `bgp-llnh`, `bgp-gr`) answers each reload with
the capabilities the new config declares, and ze installs them when the reload
commits. A reload that does not commit puts the previous ones back.

The declarations are checked together after every affected plugin has answered.
One commit may move a capability from one plugin to another when the old owner
removes it in that same commit. A conflict with an unchanged owner, or two new
owners claiming the same capability for the same peer, refuses the commit before
any plugin applies it. Each OPEN built during replacement or rollback sees a
complete declaration set, never a temporary gap between owners.

| Reload | Result |
|--------|--------|
| A peer is added that carries one of these capabilities | Accepted: its first OPEN carries them |
| A capability's value changes, or is added or removed, on a peer that stays configured | Accepted. The session restarts to send the new OPEN when the peer advertised that capability code in its own OPEN, because the negotiated result can change. Otherwise the session keeps running, and its next OPEN carries the new value |
| A session family is added or removed on a `graceful-restart` peer with no `graceful-restart family` list | Accepted, under the row above: the Graceful Restart payload follows the session families. An explicit `family` list keeps the payload fixed |
| A peer is removed, or nothing these plugins declare changes | Accepted |
<!-- source: pkg/plugin/sdk/capability_declaration.go -- composeCapabilityVerify, CandidateCapabilities -->
<!-- source: internal/component/plugin/server/config_tx_capabilities.go -- stageVerifiedCapabilities, installStagedCapabilities, restoreCapabilities -->
<!-- source: internal/component/bgp/reactor/peer_settings_negotiation.go -- pluginDeclarationsKept -->

The restart steps a refusal ends with give the route for the ze that refused.
They name `sudo systemctl restart ze` only when Ze establishes, from its own
cgroup, that it runs under the `ze.service` unit the installer writes. A ze
started another way is told to run `ze signal stop`, then start ze again the
way it was started, because no single command restarts it. A ze that cannot
read its cgroup says so, then gives those same steps. A plugin's refusal
answers for the daemon: a plugin the daemon forks inherits the daemon's
cgroup, and an internal plugin is the daemon. The appliance route (`request
reboot` in the ze CLI, `ze signal reboot` from a shell) is always a line of
its own, because a plugin cannot tell an appliance: the setting that marks
one is not linked into every plugin.

`sudo systemctl restart ze` and `ze signal stop` end each session with a
normal teardown, so peers withdraw ze's routes until it is back. The appliance
routes write the Graceful Restart marker and stop without a NOTIFICATION, so
peers that negotiated Graceful Restart keep ze's routes for the restart time.
Under `ze.service`, the restart that keeps the marker is `ze signal restart`:
ze exits with status 75, which the unit restarts. A ze no unit started stays
stopped after `ze signal restart`, so it is not one of the routes.
<!-- source: pkg/plugin/sdk/restart_text.go -- RestartSteps, applianceRestartRoute -->
<!-- source: internal/core/privilege/membership.go -- DaemonServiceMembership, RestartRemedy -->
<!-- source: internal/plugins/systemd/unit.go -- BuildUnitFile -->
<!-- source: pkg/plugin/rpc/drain.go -- DaemonRestartExitStatus -->

## Message Bus Routing

Every participant on Ze's message bus — BGP peers (`/bgp/peer/<name>`), BGP
groups (`/bgp/group/<group>`), dynamic peers by remote IP (`/bgp/ip/<address>`),
bus endpoints (`/bus/endpoint/<name>`), and plugins with their own configuration
section (such as `/bgp/route-server`) — registers which messages it sends and
receives. With nothing written by the operator, every configured participant
automatically sends and receives what it registered for, and `show config running
| implied` prints those registered defaults beside what you wrote.
<!-- source: internal/component/config/cli/running_rpc.go -- handleShowConfigRunning -->

A BGP peer or group of a named [network instance](../network-instances/index.md#bgp-in-a-network-instance)
has the instance in its path: `/network/instance/<instance>/bgp/peer/<name>` and
`/network/instance/<instance>/bgp/group/<group>`. The `/bgp/ip/<address>` form
names a peer of the default instance only.
<!-- source: internal/component/plugin/busgraph/delivery_graph.go -- InstanceBusPath -->
<!-- source: internal/component/bgp/reactor/delivery_graph.go -- deliveryPeerFromSettingsWithAS -->

Write a `bus { ... }` block on a participant — or directly inside
`bus { endpoint <name> { ... } }` or centrally under
`bus { participant <path> { ... } }` — only when you want to override those
defaults: to narrow allowed message names (`allow`), restrict destinations
(`to`) or senders (`from`), or filter by message tags (`tag`).

```ze-bus-external
bus {
    endpoint rib {
        internal bgp-rib;
    }
    endpoint watcher {
        external {
            run ./watcher;
        }
        encoding json;
        receive {
            allow [ bgp:update bgp:state ];
            from [ /bgp/peer/transit-a ];
            message bgp:update {
                tag direction { value [ received ]; }
            }
        }
        send {
            allow [ none ];
        }
    }
}

bgp {
    router-id 192.0.2.1;
    peer transit-a {
        connection {
            local { ip 192.0.2.1; }
            remote { ip 192.0.2.2; }
        }
        session {
            asn {
                local 65000;
                remote 65001;
            }
        }
    }
}
```

The watcher receives state changes from `transit-a` and only the UPDATEs
that Ze receives from that peer. The `direction` tag describes the BGP
message on the wire. The endpoint's `receive` block controls delivery to the
watcher, so it can also select UPDATEs Ze sent by using `value [ sent ];`.
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- participant-bus receive message tag -->
<!-- source: internal/core/bgp/events/events.go -- EventUpdate -->

You can also restrict delivery on the peer or group. This example limits the
peer to receiving UPDATEs from the RIB and sending events to the RIB and watcher.
It excludes other plugins and blocks refresh requests from the RIB.

```ze-bus-external
bus {
    endpoint rib {
        internal bgp-rib;
    }
    endpoint watcher {
        external {
            run ./watcher;
        }
    }
}

bgp {
    router-id 192.0.2.1;
    peer transit-a {
        connection {
            local { ip 192.0.2.1; }
            remote { ip 192.0.2.2; }
        }
        session {
            asn {
                local 65000;
                remote 65001;
            }
        }
        bus {
            receive {
                allow [ bgp:update ];
                from  [ /bus/endpoint/rib ];
            }
            send {
                to [ /bus/endpoint/rib /bus/endpoint/watcher ];
            }
        }
    }
}
```
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- participant-bus -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- peer-fields -->

Two places to write compile into one filter per participant. If the same field
for the same message is written in both the participant's own section and the
central `bus` section with different content, commit refuses the config and
names both lines.

### Message Types

| Message | Description |
|---------|-------------|
| `bgp:update` | Route announcements and withdrawals. The `direction` tag selects `received` or `sent`. |
| `bgp:update-filtered` | Incoming UPDATE rejected by a route server client's import policy |
| `bgp:open` | OPEN message. The `direction` tag selects `received` or `sent`. |
| `bgp:notification` | NOTIFICATION message |
| `bgp:keepalive` | KEEPALIVE message |
| `bgp:refresh` | ROUTE-REFRESH message: a request (`refresh`) or a marker (`borr`, `eorr`), in the `received` or `sent` direction |
| `bgp:state` | Peer state changes (up/down) |
| `bgp:negotiated` | Capability negotiation results |
| `bgp:eor` | End-of-RIB marker |
| `bgp:raw` | Raw wire BGP message |
| `bgp:rpki` | RPKI validation results |
| `bgp:update-rpki` | Merged UPDATE + RPKI validation (from `bgp-rpki-decorator`) |
| `system-rib:route-install` | Install or remove routes in the system RIB |
| `cli:<command path>` | CLI command path prefixes dispatched through the engine |
<!-- source: internal/core/bgp/events/events.go -- EventUpdate, EventUpdateFiltered, EventOpen -->
<!-- source: internal/component/bgp/plugins/rpki_decorator/register.go -- rpkiDecoratorSends -->

A plugin declares its outgoing messages in `Sends` and the messages it accepts
in `Receives`. Each message has a qualified name such as `bgp:update`. Stage 1
adds new send declarations to the event registry and checks the tags of a
message that already exists.
<!-- source: internal/component/plugin/server/bus_catalog.go -- registerDeclaredBusSends, buildBusCatalog -->

### Event subscriptions

A Go plugin lists its subscriptions in its Stage 1 `Receives` declaration.
Each entry can restrict senders and message tags. At ready, the server
activates the declared receives using the process’s format, encoding and
envelope settings. A receive whose sender namespace or event type is absent
stays dormant.

The wire protocol also accepts `subscribe-events` after startup. Its event
list can contain `"*"` to select all event types currently registered in the
requested namespace. An empty namespace selects the protocol default.

By default, `OnEvent` receives the original payload string. Call
`SetEnvelope(true)` before startup when one handler needs to distinguish events
from several namespaces or event types. Delivery then wraps the payload:

```json
{
  "namespace": "vpn-ipsec",
  "event": "sa-up",
  "payload": {
    "peer": "branch-a"
  }
}
```

The envelope sits inside the existing event string, so single-event and batch
delivery use the same callback. Subscribers that do not opt in remain
byte-compatible with earlier releases.

<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- SetEventFormat, SetEnvelope -->
<!-- source: pkg/plugin/rpc/types.go -- SubscribeEventsInput, EventEnvelope -->
<!-- source: internal/component/plugin/server/dispatch.go -- wildcard expansion and enveloped delivery -->

### Directions and Tag Filters

An `allow` list narrows the registered messages to the names you list.
Use the message name and a tag filter in the configuration, even if an
internal event label includes the direction. Here the plugin receives state
changes from the transit group. For UPDATEs, the message's `from` overrides
the group selector so only incoming UPDATEs from `transit-a` reach the plugin.

```ze-bus-external
bus {
    endpoint my-plugin {
        external {
            run ./my-plugin.py;
        }
        receive {
            allow [ bgp:update bgp:state ];
            from [ /bgp/group/transit ];
            message bgp:update {
                from [ /bgp/group/transit/peer/transit-a ];
                tag direction { value [ received ]; }
            }
        }
        send {
            allow [ bgp:update ];
            to    [ /bgp/group/customers ];
        }
    }
}

bgp {
    router-id 192.0.2.1;
    session {
        asn { local 65000; }
    }
    group transit {
        connection {
            local { ip 192.0.2.1; }
        }
        peer transit-a {
            connection {
                remote { ip 192.0.2.2; }
            }
            session {
                asn { remote 65001; }
            }
        }
        peer transit-b {
            connection {
                remote { ip 192.0.2.3; }
            }
            session {
                asn { remote 65002; }
            }
        }
    }
    group customers {
        peer customer-a {
            connection {
                local { ip 192.0.2.1; }
                remote { ip 192.0.2.4; }
            }
            session {
                asn { remote 65003; }
            }
        }
    }
}
```
<!-- source: internal/component/bgp/config/bus_requirements.go -- peerCanonicalPath -->

The plugin can send UPDATEs only to the customers group. A `send > to` list
replaces the registered destinations. Without a `receive > from` restriction,
any sender can supply a permitted message. Use `none` in either list to block
all destinations or all senders. Both directions support per-message tag
filters such as `tag direction { value [ received ]; }`.
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- participant-bus -->

The two directions are independent. A program with `send { allow [ bgp:update ]; }`
and `receive { allow [ none ]; }` announces to peers and receives no events from
them. A program with `send { allow [ none ]; }` watches peers and cannot send
anything on the bus.

### Groups and dynamic peers

Write a `bus` block once on a group and every peer that group produces inherits
it item by item. A member that writes a field (`send > to`, `receive > from`,
`send > allow`, `receive > allow`, or a specific `message <name>` entry)
replaces ONLY that field from its group; fields the member omits still come from
its group.

The RIB needs state changes and UPDATEs from each peer. Keep it in both
destination lists. The looking glass also receives state changes from all
three peers and incoming UPDATEs from `transit-a` and `transit-b`.
`transit-c` overrides just the UPDATE destination.
<!-- source: internal/component/bgp/config/bus_requirements.go -- peerCanonicalPath -->
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- participant-bus send message -->

```ze-bus-external
bus {
    endpoint bgp-rib {
        internal bgp-rib;
    }
    endpoint looking-glass {
        external {
            run ./looking-glass.py;
        }
        encoding json;
        receive {
            message bgp:update {
                tag direction { value [ received ]; }
            }
        }
    }
}

bgp {
    router-id 192.0.2.1;
    group transit {
        connection {
            local { ip 192.0.2.1; }
        }
        session {
            asn {
                local 65000;
                remote 65001;
            }
        }
        bus {
            send {
                message bgp:update {
                    to [ /bus/endpoint/bgp-rib /bus/endpoint/looking-glass ];
                }
                message bgp:state { to [ /bus/endpoint/bgp-rib /bus/endpoint/looking-glass ]; }
            }
        }

        peer transit-a {
            connection {
                remote { ip 192.0.2.2; }
            }
        }
        peer transit-b {
            connection {
                remote { ip 192.0.2.3; }
            }
        }
        peer transit-c {
            connection {
                remote { ip 192.0.2.4; }
            }
            bus {
                send {
                    message bgp:update { to [ /bus/endpoint/bgp-rib ]; }
                }
            }
        }
    }
}
```

A peer a DYNAMIC group creates inherits the group's `bus` block too. Such a peer
is named by no config: ze generates `dyn-<address>` when it accepts the
connection. You can also target an individual future dynamic peer by its remote
IP using `/bgp/ip/<address>` (accepted at commit when `<address>` falls inside a
configured dynamic group's `range`, and dormant until that peer connects):

```ze-bus-external
bus {
    endpoint looking-glass {
        external {
            run ./looking-glass.py;
        }
        encoding json;
        receive {
            from [ /bgp/group/ix /bgp/ip/198.51.100.7 ];
        }
    }
}

bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
    group ix {
        connection {
            remote {
                ip dynamic
                connect false
                range 198.51.100.0/24
            }
            local {
                ip 198.51.100.1
                accept true
            }
        }
    }
}
```

Every member that connects from `198.51.100.0/24` feeds `looking-glass` its
registered messages. `show event delivery` lists them by the address each one
connected from.

<!-- source: internal/component/bgp/config/resolve.go -- ResolveBGPTree -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- buildDynamicPeerSettings -->

### Enforcement at the Bus

The bus enforces every participant's compiled `send` filter on every engine
operation, on both the socket rail and DirectBridge. A program that issues
`send bgp * update ...` reaches only the peers admitted by its compiled
`send > allow` (`bgp:update`), its `send > to`, and each destination peer's
`receive > allow` and `receive > from`. A peer not admitted is dropped from the
command, and ze writes one WARN naming the peer, the process and the message
type. When the selector names ONLY peers that refuse it, the whole command fails
and the program is told why.

| Message | Permits | Operations / Commands |
|---------|---------|-----------------------|
| `bgp:update` | originating routes toward the peer | `update-route`, `forward-cached`, `relay-stored-route`, `select-routes`, `select-refresh` |
| `bgp:refresh` | asking the peer to re-advertise | `peer <sel> refresh`, `borr`, `eorr`, `clear soft` |
| `bgp:raw` | writing a whole BGP message the program built itself | `inject-wire-route`, `send bgp <sel> raw ...` |
| `system-rib:route-install` | installing or removing system RIB routes | `route-install`, `route-remove` |
| `cli:<command path>` | dispatching a CLI command path | `dispatch-command`, `dispatch-command-args` |

`bgp:raw` is the widest BGP message, because the bytes can be any BGP message,
an OPEN or a NOTIFICATION included. `bgp:update` does not imply it.

An operator at the CLI, over SSH or through the REST API is not a plugin
participant and is not gated by this: their authority is the one AAA checks.

For `cli:show bgp peer` reads from external endpoints (including ExaBGP scripts
running under `ze exabgp plugin` that issue `show neighbor`, `peer show`, or
`status`), the peer handler enforces the same canonical per-peer bus
grant so a restricted endpoint sees only the peers its compiled bus policy
admits. See [ExaBGP Compatibility Wrapper — `show neighbor` and `peer show`](https://github.com/ze-software/ze/blob/main/docs/architecture/exabgp-bridge.md#show-neighbor-and-peer-show-are-answered-by-the-bridge)
for the wrapper's reply profiles, configuration allowlist, and standalone
behavior.

The counter `ze_bus_send_refused_total{participant,message}` counts refused bus
sends. For BGP it increments once per refused peer and the warning names that
peer. A send command with no identified sender increments once with participant
`unset` and reaches no peer.

<!-- source: internal/component/bgp/reactor/send_permission.go -- Peer.maySend, sendPermissionDenied, sendNoSenderDenied -->
<!-- source: internal/component/plugin/dispatch/bus_refusal.go -- RecordBusSendRefused -->
<!-- source: internal/component/bgp/plugins/cmd/peer/session_facts.go -- selectPeerEntries, collectAuthorizedSessionFacts, buildSessionFactsResponse -->

### Reading the delivery graph

`show event delivery` prints the effective participant-to-participant edges the
running config compiles: one block per peer, one row per endpoint edge, with the
message types delivered in each direction and any active tag filters.
`show config running | implied` prints the registered defaults beside what you
wrote and shows which line produced each effective entry.
<!-- source: internal/component/config/cli/running_rpc.go -- handleShowConfigRunning -->

The daemon builds this from the RESOLVED settings of each participant, so a
block a peer inherits from its group or receives from a central
`bus { participant <path> { ... } }` entry is shown on the peer.

These compiled edges DECIDE delivery. With nothing written by the operator,
every configured endpoint receives and sends what it registered for. When an
override removes a path or causes a runtime mismatch, the daemon reports it via
`show doctor` rather than dropping events in silence.

<!-- source: internal/component/plugin/busgraph/delivery_graph.go -- DeliveryGraph, Inspect -->
<!-- source: internal/component/cmd/show/show.go -- handleShowEventDelivery -->
<!-- source: internal/component/bgp/reactor/delivery_graph.go -- deliveryPeersFromSettings -->

### Changing delivery on a running peer

A reload can widen a peer's receive-only `bus` filter so an endpoint begins
receiving from a peer whose session is already up ([config reload](../config-reload/index.md)).
The endpoint then receives a `state up` for that peer with reason `attached`. That up
does not start the session: the peer's initial routing update already went out,
so the up carries no initial-replay token and holds back no End-of-RIB. A plugin
that replays routes toward a peer when it comes up must skip that replay on an
`attached` up, or it sends the peer routes it already holds. `bgp-rib`,
`bgp-rr`, `bgp-rs`, `bgp-watchdog`, `redistribute-orchestrator` and
`bgp-adj-rib-in` skip it. Routes the peer announced before the change reach the
endpoint through the ROUTE-REFRESH Ze sends after the up.

A reload that removes an endpoint from a peer's delivery sends it a `state down`
for that peer alone, and the session stays up for every other endpoint. The down
names the still-running session as its `session-generation`, as a real down
names the session it ended. The endpoint drops what it holds for the peer. When
that endpoint is `bgp-rs`, the other peers lose the routes it forwarded from
that peer, every one that session wrote included: each is replaced by the best
remaining route or withdrawn, although the peer's session never went down. An
endpoint whose effective filter changed receives a down, then an `attached` up.

<!-- source: pkg/plugin/rpc/enums.go -- ReasonAttached -->
<!-- source: internal/component/bgp/reactor/peer_derived_bindings.go -- bindProcesses, unbindProcesses -->


## Invocation Modes

| Mode | Config Syntax | Description |
|------|--------------|-------------|
| Internal (in-daemon) | `bus { endpoint rib { internal bgp-rib; } }` | Compiled-in plugin running as a goroutine via `net.Pipe` for startup and DirectBridge for hot paths |
| Internal (separate process) | `bus { endpoint rib { internal bgp-rib; process separate; } }` | Compiled-in plugin forked from the `ze` binary over TLS connect-back, keeping its registration identity and grants |
| External | `bus { endpoint feed { external { run "/usr/local/bin/my-plugin"; } } }` | External binary or script using TLS connect-back |

Internal mode (`internal <pluginname>;`) runs a compiled-in plugin as a goroutine within the ze process by default (`process in-daemon;`). Startup still uses the same YANG RPC handshake as external plugins, then DirectBridge bypasses socket I/O for supported hot paths. Setting `process separate;` forks the running `ze` binary over TLS connect-back while keeping the same compiled registration identity, state grants, and defaults. External mode starts a separate program Ze did not ship; that process connects back to the bus hub over TLS and authenticates with its per-endpoint token.
<!-- source: internal/component/plugin/server/ -- plugin invocation modes; internal/component/plugin/cli/cli.go -- RunPlugin -->

## Built-In Plugins

List available plugins:

```
ze show plugin list
```

## Reporting a Setup Outcome

A plugin that sets something up in its own `init()` records what happened, so
an operator can ask why a feature is absent. The `outcome` and `reason` columns
of `show plugin list` carry it:

```
ze show plugin list
```

The record is one call, made from the plugin's `init()` beside its
registration:

| Outcome | Meaning | Effect on the daemon |
|---------|---------|----------------------|
| `registry.SetupSucceeded` | The setup completed | None |
| `registry.SetupFailedSoft` | The feature is absent and the daemon runs correctly without it | The daemon starts |
| `registry.SetupFailedHard` | The daemon cannot run without it | The daemon refuses to start, naming every failing plugin |

The two writes a plugin makes from `init()`, `registry.Register` and
`registry.RecordSetup`, are keyed by the plugin name and neither reads the
other, so their order does not matter. Go initializes the files of one package
in filename order and no plugin author has to know it.

Recording is optional at the call site, and a plugin that records nothing is
listed as `unknown`. That is the signal that the plugin owes a record, not that
it is absent. `memlock` is the worked example: it locks the executable in
`init()` and records a soft failure carrying the cause and the remedy when
`RLIMIT_MEMLOCK` is too small. Its `memlock-rlimit` doctor check answers the
question this record cannot: whether the host could lock the executable at all,
BEFORE ze runs (`docs/architecture/doctor-and-health-checks.md`).

A reason string reaches CLI output as data, so never put a secret in one.
<!-- source: internal/component/plugin/registry/setup.go -- RecordSetup, SetupOutcome -->
<!-- source: internal/plugins/memlock/memlock_linux.go -- init, the worked example -->

### Storage and Policy

The tables summarize the registered messages. Leave `allow` unset to keep
all of them. If you copy a summary into an allow list, Ze can no longer
deliver messages omitted from the list, such as replay requests.
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- participant-bus -->
<!-- source: internal/component/bgp/plugins/rib/register.go -- ribBusReceives -->

| Plugin | Purpose | Selected bus defaults |
|--------|---------|-------------------------|
| `bgp-rib` | Mandatory Route Information Base with in-memory sent-history replay on reconnect | Tracks sent and received UPDATEs, state, negotiated capabilities and End-of-RIB. Receives ROUTE-REFRESH from peers. Sends UPDATEs and ROUTE-REFRESH. |
| `bgp-adj-rib-in` | Adj-RIB-In (keeps received routes, auto-replays on peer-up, retains pre-policy filtered UPDATEs for `rs-client true` peers, reads `policy` via `ConfigReads` for `community-list`/`as-path-list` inspection, and asks `bgp-rib` for path selection via `request bgp rib query-selected`) | Receives incoming `bgp:update` and `bgp:update-filtered` events and peer state changes. Requests path selection and sends UPDATEs. |
| `bgp-rs` | Route server (RFC 7947): forwards each UPDATE, and a client without ADD-PATH is sent the `bgp-rib`-elected route when sources contest a prefix | Tracks incoming UPDATEs and OPENs, peer state, GR retention and validation events. Sends UPDATEs. |
| `bgp-rr` | Route reflector (RFC 4456) | Tracks incoming UPDATEs and OPENs, peer state, GR retention and validation events. Sends UPDATEs. |
| `bgp-watchdog` | Deferred route announcement | Receives `bgp:state` and sends `bgp:update` (declared via `bus { endpoint ... }`) |
<!-- source: internal/component/bgp/plugins/rib/register.go -- bgp-rib registration -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/register.go -- bgp-adj-rib-in registration -->
<!-- source: internal/component/bgp/plugins/rs/register.go -- bgp-rs registration -->
<!-- source: internal/component/bgp/plugins/rr/register.go -- bgp-rr registration -->
<!-- source: internal/component/bgp/plugins/watchdog/register.go -- bgp-watchdog registration -->

#### Migrating from bgp-persist

`bgp-persist` has been removed. Delete any `bgp-persist` endpoint declaration.
BGP loads `bgp-rib` automatically with the bus settings it uses for replay.

If you restrict delivery, keep sent and received UPDATEs, peer state and
incoming ROUTE-REFRESH messages visible to the RIB. Without sent UPDATEs
the RIB cannot retain sent history. For replay, allow it to send `bgp:update`
to each destination peer. There is no compatibility alias, replacement cache
command or separate persistence store.
<!-- source: internal/component/bgp/plugins/rib/register.go -- ribBusReceives, ribBusSends -->

`bgp-rib` keeps sent history in process memory across a peer disconnect.
On peer-UP, its initial replay restores only eligible history. Forwarded routes
must still match their source-Peer incarnation, received path and message
revision in the authoritative RIB. Replay preserves native NLRI identity and
ADD-PATH identity rather than treating every route as a prefix. Locally
originated history is explicitly identified; missing source provenance does
not make a route local. Config-static routes are sent from the current
configuration by the reactor, not restored from old sent history.

Replay and its completion report use the `initial-replay` session token
captured from that peer-UP event. A stale or closed Initial replay session
cannot authorize a write on a replacement session, and restoration cannot
overwrite a route already accepted on the new session. A readiness report
means the replay attempts finished, not that every historical route was
delivered. See [replay authority](https://github.com/ze-software/ze/blob/main/docs/architecture/bgp/replay-cursor.md).

This is reconnect recovery, not durable storage: sent history does not survive
a daemon or RIB plugin restart. `clear bgp rib out` performs same-session
refresh; it does not grant Initial replay authority.
<!-- source: internal/component/bgp/plugins/rib/register.go -- ConfigRoots, SignalsSessionReady, FencesLiveForwards -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- checkInitialWrite, allow -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- outboundResend -->

A peer selector given to bgp-rib by name matches the configured name the
session's state events carried (`selectsPeer`), since bgp-rib keys sessions by
address. A session whose events named it nothing is selected by no name.
<!-- source: internal/component/bgp/plugins/rib/rib_peer_name.go -- selectsPeer -->
<!-- source: internal/component/bgp/plugins/rib/rib_replay.go -- replayGroupsContext, resendGroupsWithCursor -->

### Protocol

| Plugin | Purpose | Selected bus defaults |
|--------|---------|-----------------------|
| `bgp-gr` | Graceful Restart (RFC 4724) and Long-Lived GR (RFC 9494) | Tracks sent and received OPENs, peer state, End-of-RIB and `bgp-gr:retention-ended`. Sends retention and cleanup events and requests changes to the RIB. |
| `bgp-rpki` | RPKI origin validation (RFC 6811) | Tracks incoming UPDATEs, peer state, retention and cleanup events. Sends `bgp:rpki`. |
| `bgp-rpki-decorator` | Merged UPDATE and RPKI events | Combines incoming UPDATEs with `bgp:rpki` and sends `bgp:update-rpki`. |
| `bgp-route-refresh` | Route Refresh (RFC 2918) | Sends `bgp:refresh` (declared via `bus { endpoint ... }`) |
| `bgp-role` | BGP Role (RFC 9234) | No bus messages |
| `bgp-hostname` | FQDN capability | No bus messages |
| `bgp-softver` | Software version capability | No bus messages |
| `bgp-llnh` | Link-local next-hop (RFC 2545) | No bus messages |
| `bgp-bmp` | BMP receiver + sender (RFC 7854); collector supports [source access lists](../source-access-lists/index.md) (`ConfigReads` on `policy`) | Receives `bgp:state`, `bgp:update`, `bgp:open`, `bgp:notification`, `bgp:keepalive`, `bgp:refresh` (auto-loaded with `bmp {}`) |
<!-- source: internal/component/bgp/plugins/gr/register.go -- bgp-gr registration -->
<!-- source: internal/component/bgp/plugins/rpki/register.go -- bgp-rpki registration -->
<!-- source: internal/component/bgp/plugins/rpki_decorator/register.go -- bgp-rpki-decorator registration -->
<!-- source: internal/component/bgp/plugins/route_refresh/register.go -- bgp-route-refresh registration -->
<!-- source: internal/component/bgp/plugins/role/register.go -- bgp-role registration -->
<!-- source: internal/component/bgp/plugins/hostname/register.go -- bgp-hostname registration -->
<!-- source: internal/component/bgp/plugins/softver/register.go -- bgp-softver registration -->
<!-- source: internal/component/bgp/plugins/llnh/register.go -- bgp-llnh registration -->
<!-- source: internal/component/bgp/plugins/bmp/register.go -- bgp-bmp registration -->

### Stop Drain (`drain-on-shutdown`)

Before daemon teardown closes plugin connections, the hub runs one parallel stop
drain (`ze-plugin-callback:drain`) across every plugin that declared Stage-1
`DrainBudget` and `OnDrain` (bounded by the 60 s daemon ceiling). The SDK runs
each drain handler on a dedicated per-connection drain worker so operational
`show` commands stay responsive throughout the wait. Every route-producing
protocol registered with `redistevents.RegisterProtocol` declares whether it is
`drained by <plugin>` (verified against Stage-1 handlers at startup) or carries
no drain of its own (`static`, `connected`, `kernel`, `as112`, `ipsec`, `l2tp`,
`bmp`).

| Plugin | Config Leaf (default `0`) | Behavior on `stop` | Behavior on `restart` |
|--------|---------------------------|---------------------|------------------------|
| `bgp` | `bgp drain-on-shutdown <seconds>` | Tags covered eBGP, originated, and eBGP-to-iBGP routes with RFC 8326 `GRACEFUL_SHUTDOWN` (`65535:0`, plus `LOCAL_PREF 0` toward iBGP) at `Session.writeUpdateBody`, replays `bgp-rib` `ribOut`, waits, then teardown sends Cease 6/2 (reflected and route-server learned routes stay untagged; respects `session { community { send [ none ]; } }`) | Replies immediately without tagging or Cease to preserve RFC 4724 graceful restart |
| `ospf` | `ospf drain-on-shutdown <seconds>` | Originates RFC 6987 `MaxLinkMetric` (`0xffff`) across OSPFv2/OSPFv3 Router-LSAs, raises OSPFv2 stub links and OSPFv3 Router-referencing prefixes to `0xffff`, raises Ze-injected externals (Type 5/7 and defaults) to `0xfffffe` (type 2) and `0x7fffff` (type 1), and waits across all active instances concurrently | With the restarter role enabled, originates RFC 3623/5187 Grace-LSAs (reason 1 `in-place`, reason 2 `reboot`) and waits for neighbor acknowledgments across active instances. Otherwise drains as on `stop` |
| `isis` | `isis drain-on-shutdown <seconds>` | Sets the RFC 3787 overload bit in LSP 0, raises advertised IP reachability metrics (`0x7f000000` wide TLV 135/236, `63` narrow TLV 128/130), floods, and waits across all active instances concurrently | Drains as on `stop` (Ze implements no IS-IS graceful restart) |

<!-- source: internal/component/bgp/plugin/drain.go -- handleBGPDrain, verifyBGPDrainOnShutdown -->
<!-- source: internal/plugins/ospf/drain.go -- drainExternalMetric, graceReasonForCause -->
<!-- source: internal/plugins/isis/drain.go -- engine.drain, drainEngines -->
<!-- source: internal/core/redistevents/registry.go -- RegisterProtocol, DrainedBy, NoDrain -->

### Infrastructure

| Plugin | Description | Process Binding |
|--------|-------------|-----------------|
| `iface` | OS interface orchestration: loads backend, dispatches operations | -- (Bus events, no peer binding) |
| `iface-netlink` | Kernel backend for iface: manage, monitor, bridge, sysctl, mirror | -- (registered as iface backend) |
| `iface-dhcp` | DHCP client: DHCPv4/DHCPv6 lease acquisition and renewal | -- (Bus events) |
| `iface-ra` | IPv6 Router Advertisement sender (RFC 4861): advertises prefixes, flags, and RDNSS resolvers (RFC 8106) on a LAN unit. Hosts autoconfigure addresses, learn a default router, and learn resolvers. Linux and kernel backend only. [Guide](../configuration-model/index.md#ipv6-router-advertisements) | -- (Config-driven, raw ICMPv6 socket per unit) |
| `rib` | System RIB: resolves authoritative routes and publishes forwarding changes | Internal or external; no peer binding |
| `fib-kernel` | FIB kernel: programs OS routes from system RIB via netlink | -- (Bus events, no peer binding) |
| `fib-dummy` | FIB dummy: holds selected system RIB routes in memory and installs none. Refuses MPLS label batches so label protocols never advertise unforwarded labels. `show fib dummy`, `show fib dummy \| counters`, `ze_fibdummy_*` metrics. | -- (Bus events, no peer binding) |
| `fib-p4` | FIB P4: programs P4 switch from system RIB via gRPC/P4Runtime (noop backend) | -- (Bus events, no peer binding) |
| `fib-vpp` | FIB VPP: programs VPP FIB from system RIB via GoVPP. MPLS label push (IPRouteAddDel with LabelStack), swap/pop (MplsRouteAddDel), interface enable (SwInterfaceSetMplsEnable). | -- (Bus events, no peer binding) |
| `address-group` | Sourced `policy address-group` owner (`url`, `dns`, and `country` RIR delegated statistics, `system address-group` defaults, and `system rir delegation-source` `file`/`verify-md5`): downloads HTTP/HTTPS prefix lists with conditional `ETag`/`Last-Modified` requests, resolves DNS names through `resolve:dns` on TTL, fetches or locally imports the five RIR delegated-extended files explicitly configured under `system rir delegation-source` (no built-in registry URLs; each `url` requires `source-address`, while local `file` needs none) into chunked `statestore` keys, persists raw datasets and bounded change history, emits `address-group:dataset-stored`, enriches `show firewall ruleset`, and serves `show`/`update`/`clear policy address-group`. Auto-loads only when a `url`, `dns`, or `country` group or `system address-group` is configured (`ConfigReads` on `policy` and `system/rir`) | -- (Config-driven, `resolve:dns`, `address-group:dataset-stored`) |
| `firewall-vpp` | VPP ACL backend for firewall: translates ze Match/Action types to VPP ACL rules, read-merge-write bindings preserving foreign ACLs | -- (registered as firewall backend) |
| `firewall-wireguard` | Firewall-enforced [source access lists](../source-access-lists/index.md#wireguard-source-access-through-the-firewall) for `interface wireguard <name>`: augments WireGuard interfaces with `allow-from`/`deny-from` (`ConfigReads` on `policy`), lowers disjoint winning regions into reserved table `ze_wireguard_source_access`, holds boot on data-plane mismatch | -- (Config-driven, depends on firewall, in-process only) |
| `policy-routes` | Policy-based routing via nftables packet marking and kernel ip rules. Steers traffic to alternate routing tables or next-hops based on L3/L4 match criteria. [Guide](../policy-routing/index.md) | -- (Config-driven, depends on firewall) |
| `sysctl` | Kernel tunable management: three-layer precedence (config > transient > default), restore on stop. Named profiles (dsr, router, hardened, multihomed, proxy) for interface units. User-defined profiles. | -- (Bus events, CLI commands) |
| `dhcpserver` | DHCP server (RFC 2131/2132) with PXE boot support (RFC 4578): pool management, lease tracking, static mappings, PXE option injection (options 43/60/66/67/93) for BIOS/UEFI bootfile selection; option 6 from the subnet's `dns-source` list (default `source [ configured received ]`: the subnet's `dns-server`, else the learned resolvers) | -- (Config-driven, UDP listener) |
| `tftpserver` | Read-only TFTP server (RFC 1350): serves bootloader files for PXE provisioning in 512-byte blocks with stop-and-wait ACK, concurrent transfer limiting, path traversal protection, and [source access lists](../source-access-lists/index.md) (`ConfigReads` on `policy`; refused clients get TFTP `ERROR 2`) | -- (Config-driven, UDP listener on port 69) |
| `imageserver` | HTTP image server for PXE provisioning: serves gokrazy disk images, installer boot files, and pre-provisioned zefs databases with SSH credentials. One HTTP listener for each `listen-interface`, which an enabled server must name ([example](../ze-install/index.md#generated-config)), path traversal protection, Range request support, and [source access lists](../source-access-lists/index.md) (`ConfigReads` on `policy`) | -- (Config-driven, HTTP listener) |
| `geodns` | GeoDNS server (RFC 1035): DNS answers selected by client source IP. Client IP from EDNS0 client-subnet (RFC 7871) or packet source; CIDR longest-prefix selects a named host-set (A/AAAA/SRV records); synthesizes SOA/NS/glue; [source access lists](../source-access-lists/index.md) (`ConfigReads` on `policy`; refused clients get `RCODE REFUSED`). `show geodns`, `ze_geodns_*` metrics, UDP+TCP listeners (default 127.0.0.1:5300); compile-out-able with the `ze_geodns` build tag <!-- source: feature-gates.txt -- ze_geodns --> | -- (Config-driven, UDP+TCP listeners) |
| `as112` | AS112 anycast DNS node (RFC 7534, RFC 7535): authoritative-only sink for misdirected RFC 1918 / link-local reverse-DNS queries plus the EMPTY.AS112.ARPA DNAME-redirection zone. Four fixed anycast host addresses (never operator-typed) registered via the iface address-ownership registry, `IP_FREEBIND` listeners, shared `allow-from`/`deny-from` [source access lists](../source-access-lists/index.md) (`ConfigReads` on `policy`; loopback and the four anycast addresses always permitted). `show as112`, `request as112 healthcheck` (one-shot DNS probe), `ze_as112_*` metrics, UDP+TCP listeners on port 53. Now also a BGP redistribute source: `redistribute { destination bgp { import as112 } }` originates the four covering prefixes into BGP, with `asn` (origin AS, default 112), `community`, and a `watchdog` health-gate under `service { as112 }`. <!-- source: internal/plugins/as112/redistribute.go -- registerAS112Sources --> | -- (Config-driven, UDP+TCP listeners) |
| `dnsresolver` | LAN DNS resolver (RFC 1035, RFC 2181), configured under `service { dns-resolver }`: UDP and TCP listeners on the addresses the operator names, [source access lists](../source-access-lists/index.md) that read address groups from `policy` through `ConfigReads`, an ordered `forward server` list, and a `forward dns-source` list that chooses the upstreams from those servers and the resolvers Ze learned (default `source [ configured received ]`, `mode first-usable`; `docs/features/dns-resolver.md`). A commit is refused for a wildcard listener address, for an enabled resolver with no allowed address, and for one with no forward server whose `forward dns-source` names no `received` source. A query from an allowed client with RD set is answered from the cache or forwarded to the upstream servers in order, and SERVFAIL is returned when no upstream gives a usable answer within the timeout and the per-query work budget <!-- source: internal/plugins/dnsresolver/config.go -- parseConfig, checkEnabled --> <!-- source: internal/plugins/dnsresolver/resolve.go -- resolve, forward --> | -- (Config-driven, UDP+TCP listeners) |
| `traffic-usage` | eBPF TCX per-(port, protocol) and opt-in per-IP byte accounting (IPv4 and IPv6, monitoring only). Pure-Go assembled eBPF (cilium/ebpf asm.Instructions, no C/clang). Prometheus `ze_traffic_usage_*` metrics, `show traffic usage [| limit name <interface>]`. Linux >= 6.6. [Guide](../traffic-usage/index.md) | -- (Config-driven, Bus events) |
| `container` | OCI containers run by Ze itself, configured under `container { network <name>; instance <name>; shell { ... } }`. Implements resource limits (`memory`, `shared-memory`, `cpu`, `process-limit`), execution overrides (`entrypoint`, `argument`, `environment`, `hostname`), grants and isolation (`capability`, `capability-drop`, `host-namespace` including `host-namespace network`, `user`, `group`, `sysctl`, `device`, `tmpfs`, `volume`), periodic report-only `health-check` probes (`command`, `interval`, `timeout`, `retries`, `start-period`, live reload without restart, A1 piped entry with bounded capture and `-pgid` kill, no shell session slot), container networking (`network` bridges `zcn-NAME`, `port` publishing via reserved `ze_container`/`ze_container6` tables and `destination-local`, `name-server` inheritance, V-9 listener conflict checks), restart supervision with exponential backoff (`restart`), output capture (`log`), persistent state under `meta/container/state/{name}` and `meta/container/address/{network}`, config-reload diffing, `request container restart name <name>`, container shells (`request container shell name <name>`, `show container session list`, `delete container session id <id>`, `shell` limits `idle-timeout`/`absolute-timeout`/`session-limit`, daemon cap `16`), `show container network list`, `show container interface list`, host/runtime doctor checks plus all eight network sibling checks (orders 798–805, including `doctor-container-port-policy-indeterminate`) and six spanning checks (orders 806–811, including `doctor-container-session-process-survived`, `doctor-container-terminal-refused`, and `doctor-container-unhealthy`), twelve Prometheus metrics (including `ze_container_instance_oom_kills_total`, `ze_container_instance_healthy`, `ze_container_instance_health_checks_total`, and five shell session metrics), and kernel enrolments including `container-fib-ipv4`, `container-fib-ipv6`, and `CONFIG_CFS_BANDWIDTH`. The default daemon build and the appliance build link the image store, answering all ten image store commands (`show container image list`, `show container store` with `caps-enforced: false`, `show container volume list`, `create container image reference`, `update container image name`, `update container image rollback name`, `delete container image digest`, `delete container image all`, `delete container volume name`, `clear container layer name`), uncapped volumes, `registry trust-anchor` (`ze:reference "pki-ca"`), `store largest-image` (`1..65536` MiB, default `1024` MiB), report-bus fetch events, and non-mutating read-only/unwritable root checks; Phase 6 capped storage is deferred post-release. Compile-out-able with the `ze_container` build tag <!-- source: feature-gates.txt -- ze_container --> <!-- source: internal/component/plugin/all/all_ze_container.go -- imagestore import --> <!-- source: internal/plugins/container/imagestore/store.go -- Store, CheckStore, CheckStoreSpace, largestImageLimit, ListImages --> <!-- source: internal/plugins/container/imagestore/fetch.go -- FetchImage, reportFetchOutcome --> <!-- source: internal/plugins/container/imagestore/resolve.go -- Resolve, makeVolumeFolder --> <!-- source: internal/plugins/container/imagestore/generations.go -- UpdateImage, RollbackImage, ClearLayer --> <!-- source: internal/plugins/container/imagestore/delete.go -- DeleteImage, DeleteAllImages, ListVolumes, DeleteVolume, StoreTotals --> <!-- source: internal/plugins/container/network/command.go -- networkListDecl, interfaceListDecl --> <!-- source: internal/plugins/container/network/doctor.go -- manager.doctorChecks --> <!-- source: internal/plugins/container/register_network_kernelcap_linux.go -- init --> <!-- source: internal/plugins/container/shell.go -- shellCommandDecl, sessionListCommandDecl, deleteSessionCommandDecl --> <!-- source: internal/plugins/container/health.go -- healthRuntime, startHealthLoopLocked --> <!-- source: internal/plugins/container/doctor.go -- spanningDoctorChecks, orderSessionProcessSurvived, orderTerminalRefused, orderUnhealthy --> | -- (Config-driven) |
<!-- source: internal/plugins/container/register.go -- registerContainer -->
<!-- source: internal/plugins/trafficusage/register.go -- traffic-usage registration -->
<!-- source: internal/plugins/policyroute/register.go -- policy-routes registration -->
<!-- source: internal/component/sysctl/register.go -- sysctl registration -->
<!-- source: internal/plugins/dhcpserver/register.go -- dhcpserver registration -->
<!-- source: internal/plugins/tftpserver/register.go -- tftpserver registration -->
<!-- source: internal/plugins/geodns/register.go -- geodns registration -->
<!-- source: internal/plugins/as112/register.go -- as112 registration -->
<!-- source: internal/plugins/dnsresolver/register.go -- dnsresolver registration -->
<!-- source: internal/component/iface/register.go -- iface registration -->
<!-- source: internal/plugins/iface/netlink/register.go -- iface-netlink backend registration -->
<!-- source: internal/plugins/iface/dhcp/register.go -- iface-dhcp registration -->
<!-- source: internal/plugins/iface/ra/register.go -- iface-ra registration -->
<!-- source: internal/component/sysrib/register.go -- rib plugin registration -->
<!-- source: internal/plugins/fib/p4/register.go -- fib-p4 registration -->
<!-- source: internal/plugins/fib/kernel/register.go -- fib-kernel registration -->
<!-- source: internal/plugins/fib/dummy/register.go -- init, commandDecls -->
<!-- source: internal/plugins/addressgroup/register.go -- address-group registration -->
<!-- source: internal/plugins/firewall/vpp/register.go -- firewall-vpp backend registration -->
<!-- source: internal/component/firewall/plugins/wireguard/register.go -- firewall-wireguard registration -->
<!-- source: internal/plugins/imageserver/register.go -- imageserver registration -->

### L2TP

| Plugin | Description |
|--------|-------------|
| `l2tp-auth-local` | Static user/password authentication for L2TP PPP sessions (PAP/CHAP-MD5/MS-CHAPv2) |
| `l2tp-auth-radius` | RADIUS authentication (Access-Request), accounting (Start/Stop/Interim-Update), CoA/DM listener with [source access lists](../source-access-lists/index.md) (`ConfigReads` on `policy`, narrowing configured servers only per RFC 5176 Section 6.1), and Access-Accept attribute extraction (Framed-IP-Address, Framed-Pool, Framed-MTU, Session-Timeout, Idle-Timeout, Filter-Id, Acct-Interim-Interval) |
| `l2tp-pool` | Bitmap-backed IPv4 address pool with default and named pools; Framed-IP-Address chooses an address and reserves any containing pool, Framed-Pool selects the gateway and DNS profile; IPCP DNS from the pool's `dns-source` list (default `source [ radius configured received ]`: the Access-Accept's MS-Primary-DNS-Server and MS-Secondary-DNS-Server, else `dns-primary`/`dns-secondary`, else the learned resolvers) |
| `l2tp-shaper` | TC traffic shaping (TBF/HTB) on pppN interfaces with configured default rates, RADIUS CoA rate updates, and initial rate from Filter-Id at session establishment |

The pool applies committed range edits while subscribers remain connected.
It reserves live assignments in the replacement pools and retains an
assignment whose range was removed until that subscriber ends its session.
<!-- source: internal/component/l2tp/plugins/pool/reload.go -- installPoolConfiguration -->

These plugins register via the L2TP handler registry (`RegisterAuthHandler`,
`RegisterPoolHandler`). Auth handlers are ordered by `AuthPriority` (lower
non-zero wins): `l2tp-auth-local` registers `AuthPriorityLocal` (200) at init,
and `l2tp-auth-radius` registers `AuthPriorityRemote` (50) while configured and
unregisters it on removal, so configured RADIUS always takes precedence over
local authentication regardless of registration timing. The pool, the shaper
and RADIUS accounting subscribe to the `subscriber` session events on the
EventBus, which L2TP and PPPoE both publish, so each serves the sessions of
both transports.
<!-- source: internal/component/l2tp/plugins/shaper/shaper.go -- shaperPlugin.setEventBus -->
<!-- source: internal/component/l2tp/plugins/authradius/acct.go -- radiusAcct.subscribeEventBus -->

See [L2TP guide](../l2tp/index.md) for configuration details.

<!-- source: internal/component/l2tp/plugins/authlocal/register.go -->
<!-- source: internal/component/l2tp/plugins/authradius/register.go -->
<!-- source: internal/component/l2tp/plugins/pool/register.go -->
<!-- source: internal/component/l2tp/plugins/pool/radius.go -- reserveRADIUSAddressLocked -->
<!-- source: internal/component/l2tp/plugins/shaper/register.go -->

The `iface` plugin defines a `Backend` interface and loads a backend by name (YANG
`backend` leaf, default `kernel`). The `iface-netlink` backend handles all Linux
interface operations. `iface-dhcp` is a separate plugin for DHCP client lifecycle.
BGP reacts to address events by starting/stopping listeners. Uses a JunOS-style
two-layer model: physical interfaces + logical units (VLANs).

Bus topics published:

| Topic | When |
|-------|------|
| `interface/created` | Interface appeared |
| `interface/deleted` | Interface removed |
| `interface/up` | Link state to up |
| `interface/down` | Link state to down |
| `interface/addr/added` | IP assigned |
| `interface/addr/removed` | IP removed |

<!-- source: internal/component/iface/iface.go -- topic constants and payload types -->

The `rib` plugin consumes the daemon Loc-RIB's selected routes, after import
policy and administrative-distance selection. It resolves next hops, retains
equal-cost paths, and publishes forwarding changes through its authenticated
output lease. `show rib` queries the daemon's full candidate table,
including hidden and standby paths, in either placement.
<!-- source: internal/component/sysrib/register.go -- runRouteViewPlugin, routeViewCommandHandler -->
<!-- source: internal/component/sysrib/route_view_client.go -- openRouteViewClient -->
<!-- source: internal/component/sysrib/route_view_worker_operations.go -- Candidates -->

A separate-process placement runs the same compiled `rib` implementation over
TLS connect-back:

```ze
bus {
    endpoint sysrib-owner {
        internal rib;
        process separate;
        encoding json;
    }
}
```

For in-daemon placement, omit `process separate;` (`endpoint sysrib-owner {
internal rib; }`). Both placements apply their distance declaration at the daemon;
an external process never changes a disconnected local copy. Replay requests
subscribe at startup and wait for the consumer's complete view before output.
<!-- source: internal/component/sysrib/register.go -- runRouteViewPlugin -->
<!-- source: internal/component/sysrib/route_view_worker.go -- Start, consume, HandleEvent -->

The `fib-kernel` plugin programs OS routes from the system RIB into the kernel
via netlink (Linux). Uses a custom rtm_protocol ID (RTPROT_ZE=250) to identify
ze-installed routes. Crash recovery marks existing ze routes as stale at startup
and sweeps them after reconvergence. A kernel route monitor restores externally
deleted Ze routes with their accepted forwarding metadata. Recovery requires
matching ownership of the prefix, table and priority, so withdrawn routes stay
withdrawn. Conflicting foreign replacements are retained and reported.
<!-- source: internal/plugins/fib/kernel/fibkernel.go -- fibKernel, startupSweep, sweepInstance -->
<!-- source: internal/plugins/fib/kernel/monitor_linux.go -- kernel route monitor -->

Repair replays reassert each unchanged, successfully installed IPv4 route after
a fresh check of its exact kernel identity. The write cannot create a route or
replace a preferred foreign alias. Missing or modified routes use the full
ownership check and repair path. IPv6, startup routes, changed forwarding and
pending failures also retain that full path.
<!-- source: internal/plugins/fib/kernel/fibkernel_replay.go -- tryReplay, sameReplayRoute -->
<!-- source: internal/plugins/fib/kernel/backend_replay_linux.go -- reassertRichRoute, reassertOwnedRoute -->
<!-- source: internal/plugins/fib/kernel/backend_linux.go -- replaceOwnedRoute -->
<!-- test: internal/plugins/fib/kernel/backend_replay_integration_linux_test.go -- TestKernelReplayPlainRoute, TestKernelReplayUnchangedRoute, TestKernelReplayRepairsMissingRoute, TestKernelReplayRepairsModifiedRoute, TestKernelReplayPreservesForeignReplacement, TestKernelReplayForeignAliasOrder, TestKernelReplayIPv6Fallback, TestKernelReplayFullPathCleansPriorities -->

An IPv4 unicast route whose entire forwarding group names devices without
gateways uses link scope. It can therefore resolve a recursive gateway outside
the interface's configured subnet. A gateway in any primary, equal-cost or
backup path keeps universe scope, including gateways from another address
family. IPv6 and discard routes retain universe scope.
<!-- source: internal/plugins/fib/kernel/nexthop_linux.go -- buildRichRoute, forwardingScope -->
<!-- test: internal/plugins/fib/kernel/backend_scope_integration_linux_test.go -- TestKernelDeviceOnlyCoverResolvesGateway, TestBuildRichRouteScope -->

Every removal of a Ze route (a withdraw, the stale sweep, the stop flush) asks
the kernel for Ze's route on that prefix and table at any scope. Linux deletes
an IPv4 route only when the request names its scope or names none, so a delete
that named universe scope would miss a link-scope route and leave it installed.
<!-- source: internal/plugins/fib/kernel/backend_linux.go -- ownedRouteKey, delRoute, delOwnedRoute -->
<!-- source: internal/plugins/fib/kernel/nexthop_linux.go -- delRichRoute -->
<!-- test: internal/plugins/fib/kernel/flush_scope_integration_linux_test.go -- TestKernelFlushRemovesEveryScope, TestKernelWithdrawRemovesEveryScope -->

Shutdown closes IP forwarding admission before joining the route monitor. An
already admitted backend operation can finish, but a replay admits no later
entries. The writer joins that operation before closing the backend, including
when forwarding is retained. With `flush-on-stop true`, it then runs the owned
route cleanup. Ordinary repair replays still reassert installed routes.
<!-- source: internal/plugins/fib/kernel/fibkernel_stop.go -- beginStop -->
<!-- source: internal/plugins/fib/kernel/fibkernel.go -- processEvent, run, flushRoutes -->
<!-- test: internal/plugins/fib/kernel/fibkernel_stop_test.go -- TestFIBKernelReplayReassertsInstalledRoutes, TestFIBKernelStopEndsReplayAdmission -->

The cleanup removes every route the writer installed, from the table it was
installed in, every route a previous run left that startup retained and
the sweep has not yet removed, from each table startup listed it in, and any
superseded Ze route whose delete failed during a metric change. It then
lists the kernel's Ze routes in every table. A delete the kernel refused, or a
flushed route the kernel still lists in its table, raises one
`doctor-fib-flush-incomplete` error (subject `flush`) and one WARN log line under the same code,
both carrying the counts, the first route and its table, and the command that removes what
is left: `ip route flush proto 250 table all; ip -6 route flush proto 250 table all`.
When the listing itself fails, the error says the kernel could not be read and
carries the listing's error. It reports no count of routes left, because none
was taken.
<!-- source: internal/plugins/fib/kernel/fibkernel.go -- flushRoutes, flushOneLocked, flushResidueLocked, reportFlushLocked -->
<!-- test: internal/plugins/fib/kernel/fibkernel_flush_test.go -- TestFIBKernelFlushDeletesInTheInstalledTable, TestFIBKernelFlushReportsRoutesTheKernelKept, TestFIBKernelFlushReportsFailedDeletes, TestFIBKernelFlushRemovesRetainedRoutes -->
<!-- test: internal/plugins/fib/kernel/fibkernel_flush_list_test.go -- TestFIBKernelFlushReportsUnverifiedKernel, TestFIBKernelFlushCountsNothingItCouldNotList, TestFIBKernelSweepDeletesInTheListedTable -->

A route that fails FIB programming (or leaves a superseded route behind) raises
`fib-sync-failure` in both the error ring and the active warning set, degrading
the `fib` health probe. The writer parks the change for bounded exponential
backoff retry on its event-loop goroutine (up to 10 attempts, doubling from
500ms to 30s) and also makes one immediate retry pass over earlier pending
routes whenever another route in a later batch installs cleanly. Withdrawing a
pending prefix cancels retry immediately, and a clean install, replace, retry,
or withdraw clears the `fib-sync-failure` warning. A change that names no route
table is refused under the same code and is never parked.
<!-- source: internal/plugins/fib/kernel/pending_retry.go -- runRetryLoop, retryDuePending, retryPendingAfterProgressLocked -->
<!-- test: internal/plugins/fib/kernel/fibkernel_journal_fixes_test.go -- TestFIBKernelPendingInstallRetriesAndClearsSyncFailure, TestFIBKernelPendingInstallRetriedAfterCoveringRouteInSameBatch, TestFIBKernelPendingRetryIsBoundedByMaxAttempts, TestFIBKernelWithdrawClearsPendingInstallAndSyncFailure -->

Bus topics in the FIB pipeline:

| Topic | Publisher | Subscriber | Payload |
|-------|-----------|------------|---------|
| `system-rib/best-change` | `rib`, through its daemon output lease | FIB plugins | Batch of system-wide forwarding changes |
| `fib/external-change` | `fib-kernel` | monitoring | Another program's change to a route Ze manages. `prefix` and `table-id` name the route: one prefix in two route tables is two routes |
<!-- source: internal/component/sysrib/route_view_output.go -- publish, withdraw -->
<!-- source: internal/component/sysrib/events/events.go -- BestChangeBatch -->
<!-- source: internal/plugins/fib/kernel/monitor.go -- externalChangeEvent, publishExternalChange -->
<!-- source: internal/plugins/fib/kernel/fibkernel.go -- system-rib/best-change subscription -->

Bus topics in the sysctl pipeline:

| Topic | Publisher | Subscriber | Payload |
|-------|-----------|------------|---------|
| `sysctl/default` | `fib-kernel`, `iface` | `sysctl` | Plugin-required kernel default (key, value, source) |
| `sysctl/set` | CLI | `sysctl` | Transient value from user (key, value) |
| `sysctl/applied` | `sysctl` | any | Notification after kernel write (key, value, source) |
| `sysctl/show-request` | CLI | `sysctl` | Request active keys table (request-id) |
| `sysctl/show-result` | `sysctl` | requester | Active keys JSON (request-id, entries) |
| `sysctl/list-request` | CLI | `sysctl` | Request known keys table (request-id) |
| `sysctl/list-result` | `sysctl` | requester | Known keys JSON (request-id, entries) |
| `sysctl/clear-profile-defaults` | `iface` | `sysctl` | Clear stale profile defaults for an interface before re-emission. The keys in `next` keep their value until it comes (interface, next) |
| `sysctl/clear-source-defaults` | `iface`, `firewall`, `container` | `sysctl` | Withdraw every default of one source. The keys in `next` keep their value until it comes (source, next) |
<!-- source: internal/component/sysctl/events/events.go -- Namespace, EventDefault, EventSet, EventApplied -->
<!-- source: internal/component/sysctl/register.go -- EventBus subscribe/emit -->

### Route Filters

Plugins can declare named filters at stage 1 for import and/or export filtering.
A filter declares the route fields it reads, and the engine sends it exactly
those fields. See
[The Route Fields of filter-update](../../developers/plugins/protocol/index.md)
for the names and their value shapes. Filters respond accept, reject, or modify
(the fields they change). See [Route Filters and Redistribution](../redistribution/index.md) for configuration.

A single plugin can offer multiple named filters. Config references them as
`<plugin>:<filter>` (e.g., the built-in `bgp-filter-community:ingress`, or
`acme:validate` for a plugin of your own named `acme`). `<plugin>` is
the plugin's own registration name, not the endpoint alias that runs it: an
endpoint `endpoint gr { internal bgp-gr; }` serves `bgp-gr:<filter>`, and two
endpoints running the same filter plugin are refused.

| Category | Behavior | Example |
|----------|----------|---------|
| Mandatory | Ze inserts it when the peer's configuration needs it, and a chain cannot name, move or deactivate it | `bgp-role:otc-ingress`, on a peer with `role import` |
| Default | Ze inserts it, and a peer's chain can turn it off with `inactive:` | `bgp-rs:transparency`, toward a route-server client |
| User | Explicit in `filter {}` config | `bgp-filter-community:ingress` |
<!-- source: internal/component/bgp/plugins/role/otc_filter.go -- otcInsertions -->
<!-- source: internal/component/bgp/plugins/rs/transparency.go -- rsInsertions -->

<!-- source: internal/component/policy/chain.go -- ExtractChain -->
<!-- source: internal/component/bgp/config/redistribution.go -- canonicalizeFilterRefs -->

### Route Evaluators at the Loc-RIB

The Loc-RIB import chains (`isis`, `ospf`, `static`, `connected` and `rib`
`filter { import { ... } }`) run in the engine on every route insert, so they
never call a plugin process. A filter type works there only when its package
registers an in-process route evaluator with `policy.MustRegisterRouteEvaluator`
from its `init()`. `statement` and `family-filter` register one, so their
instances under `policy {}` can be named in those chains (with pure-data
`prefix-list` sets referenced from `statement` `when` blocks). A chain that names
a type with no evaluator is refused at load, and the message lists the types
that have one. A plugin whose config holds a Loc-RIB attachment declares it
with `policy.MustRegisterRIBImport`. See [Route Policy at the Loc-RIB](../route-policy/index.md).
<!-- source: internal/component/policy/rib.go -- MustRegisterRouteEvaluator, MustRegisterRIBImport -->
<!-- source: internal/component/policy/statement.go -- registerStatementType -->
<!-- source: internal/component/bgp/plugins/filter_family/register.go -- MustRegisterRouteEvaluator -->
<!-- source: internal/component/policy/rib_compile.go -- compileRIBChain -->

### Cross-Protocol Redistribute (`redistribute-orchestrator`)

`redistribute-orchestrator` sends route changes to each destination protocol
through its registered `RedistConsumer`. BGP, OSPF and IS-IS can receive
routes from other protocols. See [Route Redistribution](../redistribution/index.md#route-redistribution)
for the sources and destinations.
<!-- source: internal/plugins/redistribute/redistribute.go -- dispatchEntryToConsumer -->
<!-- source: internal/plugins/ospf/register.go -- registerOSPF -->
<!-- source: internal/plugins/isis/register.go -- registerISIS -->
<!-- source: internal/component/bgp/redistribute/register.go -- init -->

To redistribute routes into BGP, configure BGP and name it as the
destination. Here Ze imports all connected and static routes. It imports
only unicast routes from L2TP.
<!-- source: internal/component/bgp/redistribute/register.go -- bgpConfigRoot -->
<!-- source: internal/component/config/loader_redistribute.go -- RefuseRedistributeRules, importChain -->

```ze
bgp {
    router-id 192.0.2.1;
    peer core {
        connection {
            local { ip 192.0.2.1; }
            remote { ip 192.0.2.2; }
        }
        session {
            asn {
                local 65000;
                remote 65000;
            }
        }
    }
}
policy {
    statement redistribute-bgp-l2tp {
        rule allow-unicast {
            when { family [ ipv4/unicast ipv6/unicast ]; }
            action accept;
        }
    }
}
redistribute {
    destination bgp {
        import connected;
        import static;
        import l2tp {
            filters [ redistribute-bgp-l2tp ];
            final deny;
        }
    }
}
```

Each `import <source>` applies only to its enclosing `destination`.
Use the source name that the protocol registers with
`redistribute.RegisterSource`. To select address families, match them
in a policy statement and reference it in the import's `filters` list.
<!-- source: internal/component/config/redistribute/yang/ze-redistribute-conf.yang -- destination, import, filters -->
<!-- source: internal/component/config/loader_redistribute.go -- ExtractRedistributeRules -->

The orchestrator **auto-loads** when `redistribute {}` appears in the
config, at the top level or in a
[network instance](../redistribution/index.md#rules-in-a-network-instance). No `bus { endpoint redistribute-orchestrator { internal redistribute-orchestrator; } }`
block is required.

The rules need no per-peer `bus` plumbing either: registered bus defaults cover
both `bgp-rib` and `redistribute-orchestrator` automatically. A peer whose own
`bus` block narrows delivery keeps its override. When that override excludes a
message required by a redistribution rule, configuration validation refuses it,
naming the peer and the endpoint.

<!-- source: internal/component/plugin/server/delivery_reconcile.go -- reconcileDelivery, edgeDisagreements -->

| The rule | Effective bus delivery |
|----------|------------------------|
| `import bgp` | The Loc-RIB supplies the routes. `bgp-rib` sees sent and received UPDATEs, peer state and incoming ROUTE-REFRESH messages. |
| `destination bgp` | `redistribute-orchestrator` receives `bgp:state` and sends `bgp:update` toward peers, because that plugin puts the route on the peer's wire |

<!-- source: internal/component/bgp/config/bus_requirements.go -- checkRedistributionRequirements -->

Reactor per-peer NEXT_HOP substitution applies: when the producer leaves
`NextHop` zero, the reactor stamps each peer's local session address as the
NEXT_HOP. Producers that have an explicit address pass it through verbatim.

**Late-join replay:** a producer emits once, so whoever arrives after that emit
holds nothing. Two arrivals are late, and each fires a replay request carrying an
opaque `ReplayID` token that every producer echoes on a re-emit of its CURRENT
set. Producers stay target-agnostic: the orchestrator alone holds the
`ReplayID -> target` mapping, and it holds it for a TTL because an
out-of-process producer re-emits asynchronously.

| The late arrival | What the replay reaches |
|------------------|-------------------------|
| a BGP peer's down-to-up edge | that ONE peer, through the BGP consumer. This closes the gap for a dynamic or inbound peer not in the reactor map at injection time |
| a destination protocol's consumer becoming registered | that ONE consumer, with the ordinary all-peers fan-out. Nothing orders the plugin startup tiers, so a producer can emit before the consumer exists |

Counters: `ze_bgp_redistribute_events_received`, `_announcements`,
`_withdrawals`, `_filtered_protocol_total`,
`ze_redistribute_chain_rejected_total{destination,source}` (routes an import
rule's chain rejected), `ze_bgp_redistribute_replay_total{source}` (routes replayed, to a newly
established peer or to a consumer that registered late).

<!-- source: internal/plugins/redistribute/redistribute.go -- consumer plugin, watchConsumers -->
<!-- source: internal/plugins/redistribute/replay.go -- onPeerUp, onConsumerRegistered -->
<!-- source: internal/core/redistevents/registry.go -- ProtocolID + producer registration -->

### Prefix-List Data Set (`bgp-filter-prefix`)

`bgp-filter-prefix` registers the pure-data `policy { prefix-list NAME { ... } }`
schema and the `prefix-list` match condition for both BGP and Loc-RIB/IGP/redistribution
`policy { statement }` rules. Each list is an ordered sequence of named
`entry <name> { prefix <cidr>; ge ...; le ...; }` blocks carrying no `action`:
keying by name allows multiple length ranges on the same base CIDR (such as
`0.0.0.0/0 le 7` and `0.0.0.0/0 ge 25`) to coexist in one list. When neither
`ge` nor `le` is set, an entry matches its exact prefix length only (`ge` alone
matches `ge..family-max`; `le` alone matches `prefix-length..le`).

A chain reaches a list through a `statement` rule's `when { prefix-list CUSTOMERS; }`
condition, then `filters [ FROM-CUSTOMERS ]`. The daemon evaluates the statement
in process over the UPDATE or Loc-RIB route, so the plugin answers no
`filter-update`. A chain that names the list itself (`CUSTOMERS`,
`prefix-list:CUSTOMERS`, or `bgp-filter-prefix:CUSTOMERS`) is refused at config
load/commit. Simple single-prefix or range rules can also use inline
`when { prefix <cidr> { ge; le; } }` directly inside a `statement` rule with no
`prefix-list` wrapper ([Route Policy at the Loc-RIB](../route-policy/index.md)).

On BGP chains, a prefix-reading statement judges each prefix of the UPDATE on
its own, in legacy NLRI / Withdrawn Routes and in `MP_REACH_NLRI` /
`MP_UNREACH_NLRI`. When prefixes in a packed UPDATE hit rules with distinct
attribute edits, Ze partitions accepted prefixes by identical folded edits and
emits one rewritten UPDATE per group while dropping denied prefixes. A FlowSpec
UPDATE with a denied destination is rejected whole, because the engine does not
rewrite a FlowSpec NLRI ([BGP Policy](../bgp-policy/index.md)).

<!-- source: internal/component/bgp/plugins/filter_prefix/condition.go -- compileRouteCondition, compileBGPCondition -->
<!-- source: internal/component/bgp/policychain/statement.go -- compileBGPStatement, runStatementMember -->

### AS-Path List Data Set (`bgp-filter-aspath`)

`bgp-filter-aspath` registers the pure-data `policy { as-path-list NAME { entry REGEX; } }`
schema and the `as-path` match condition for BGP `policy { statement }` rules.
Entries carry no per-entry `action`: a route matches `when { as-path NAME; }`
when any entry's Go RE2 regex (linear time, inherently ReDoS-safe) matches its
space-separated decimal AS path.

Config authors should use `[0-9]` instead of `\d` in regex strings because
ze's config parser interprets backslash as an escape character.

A BGP chain reaches a list only through the `as-path` condition of a `statement`
rule (`when { as-path TRANSIT; }`), which the plugin registers; a chain naming
the list itself is refused at commit. Only a BGP chain judges it: a Loc-RIB
route carries no AS path, so a statement naming `as-path` there is refused. The
editor completes the configured lists, and a commit naming any other is refused.

<!-- source: internal/component/bgp/plugins/filter_aspath/condition.go -- compileBGPCondition -->
<!-- source: internal/component/bgp/plugins/filter_aspath/register.go -- MustRegisterMatchCondition -->
<!-- source: internal/component/bgp/policyview/aspath_text.go -- ASPathText -->

**The AS-path string every pattern matches against.** One reader produces it,
the route view's `ASPathText`, and the `as-path` condition takes it from
there. It is the
space-separated decimal ASNs with no brackets, for example `65001 65002 65003`.
Two properties of it are load-bearing for a pattern you write:

- **Every segment type is flattened into one list with no marker.**
  AS_SEQUENCE, AS_SET, AS_CONFED_SEQUENCE and AS_CONFED_SET all contribute
  their ASNs in order. A pattern therefore cannot ask which segment an ASN came
  from, and an ASN inside an AS_SET is matched like any other.
- **It is the path the route traversed, not the AS_PATH attribute as encoded.**
  A peer that did not negotiate the four-octet AS capability puts AS_TRANS
  (23456) in AS_PATH wherever a four-octet AS number belongs and sends the real
  numbers in AS4_PATH. The reactor reconstructs one path from the two before any
  filter sees the text (RFC 6793 Section 4.2.3), so a pattern and a hop count
  read the real AS numbers and never AS_TRANS.
- **A route with no AS_PATH gives the empty string**, and a route with one ASN
  gives that ASN alone, with no brackets around it.

<!-- source: internal/component/bgp/plugins/filter_aspath/match.go -- matchesASPathText -->
<!-- source: internal/component/bgp/reactor/filter_format.go -- asPathForFilter -->

### Reject-ASN Filter (`bgp-filter-path-asn`)

`bgp-filter-path-asn` drops a route whose AS_PATH carries a listed ASN at a
listed position, and leaves the session up. It is the cheap answer to a peer
leaking its transit, which the max-prefix limit otherwise stops by dropping the
whole session.

```ze
policy {
    reject-asn NO-TRANSIT {
        indirect [ 174 3356 ];
    }
    statement reject-asn-NO-TRANSIT {
        rule allow-clean {
            when { reject-asn NO-TRANSIT; }
            action continue;
        }
        default deny;
    }
}

bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
    peer peer-a {
        connection {
            local { ip 192.0.2.1; }
            remote { ip 192.0.2.2; }
        }
        session {
            asn { remote 65001; }
        }
        filter {
            import {
                filters [ reject-asn-NO-TRANSIT ];
                final accept;
            }
            export {
                filters [ reject-asn-NO-TRANSIT ];
                final accept;
            }
        }
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- filter-policy -->

A list is an unordered reject SET. A route matching any leaf-list is rejected,
and there is no first-match-wins, which is what keeps the type different from
`as-path-list`. Both types stay and can sit in one chain.

A list carries seven keywords, and the one an ASN is written under says WHERE in
the path it is unacceptable.

| Keyword | Rejects the ASN when it is |
|---------|---------------------------|
| `direct` | the peer you are talking to, prepends collapsed |
| `indirect` | anywhere it is NOT that peer: `transit` or `origin` |
| `transit` | between the peer and the route's origin |
| `origin` | the last ASN of the path |
| `anywhere` | anywhere in the path |
| `nth <n>` | at collapsed position n, counted from you, 1-based |
| `regex` | not an ASN at all. The values are Go RE2 patterns matched against the whole AS-path string |

Six are plain leaf-lists. `nth` takes a number, so it is written
`nth 2 [ 3491 ];`, and it counts RUNS rather than tokens: a run of consecutive
identical ASNs advances the count once, so a peer cannot move your rule by
prepending.

`indirect` is the everyday keyword, and it is worth the sentence it says: do not
give me anything you reached through a transit provider, and peering with that
provider directly is still fine. `direct` is the sending PEER's ASN, not the
first ASN in the path: a path `[3356 65001]` from AS65001 carries 3356 at index
zero and is still a leak, which is the route-server case RFC 7454 Section 9
names. `nth 1` asks the positional question instead, and catches that same 3356.

On an export chain the filter is told the DESTINATION peer, not who sent the
route, so nothing is `direct` there and `indirect` covers the whole path. That is
the export half of RFC 7454 Section 9: do not advertise a path through your
upstream to a peer you do not sell transit to.

The same ASN written under two keywords unions, so `indirect` plus `direct` is
`anywhere`.
A list that names nothing at all, whether its leaf-lists are absent or written
empty, is REFUSED at load: an empty reject set accepts every route while reading
in the config file like a safety filter. So is an `nth` entry with no ASN. A
pattern that does not compile and one longer than 512 characters are refused too,
naming the list. The ASN leaf-lists are `uint32`, an `nth` index is bounded
1..255, and the keywords are the schema's own, so a word where a number belongs
and a keyword nobody declared are both refused by the config parser.

Every reject logs the offending ASN or pattern, the position it matched at, the
list, the peer and the direction.

A BGP chain reaches a list through the `reject-asn` condition of a `statement`
rule (`when { reject-asn NO-TRANSIT; }`, which holds for clean routes not
rejected by the list; pair `action continue;` with `default deny;`), then
`filters [ NO-TRANSIT-IN ]`. A chain naming the list itself is refused at
commit.

Every reject also increments `ze_filter_path_asn_rejects_total`, labeled with
the direction, the position that matched and the reason. The peer stays in the
log line: a peer address in a label would grow the series count with the session
count.

Ze ships no ASN set. The operator lists the ASNs, and the list means exactly
what it says. `show bgp reject-asn known transit-free` prints the well-known
transit-free ASNs as a `indirect [ ... ];` block to paste, with the sources and the
curated date as comments, and after the paste the config holds the numbers.
`show bgp reject-asn` lists what each list holds, and
`show bgp reject-asn | limit name <name>` answers for one of them.

<!-- source: internal/component/bgp/plugins/filter_path_asn/condition.go -- compileBGPCondition, conditionCheck -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/command.go -- showRejectASN, showKnownTransitFree -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/metrics.go -- rejectCounter -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/config.go -- positionsByKey, parseRejectASNLists -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/match.go -- matchPositions, matchPattern -->

### Community Match Data Set (`bgp-filter-community-match`)

`bgp-filter-community-match` registers the pure-data
`policy { community-match NAME { entry COMMUNITY { type standard|large|extended; } } }`
schema and the `community-match` condition for BGP `policy { statement }` rules.
Entries carry no per-entry `action`: a route matches `when { community-match NAME; }`
when any listed community value is present in the matching attribute type
(`standard` by default).

Separate from the tag/strip community plugin (`bgp-filter-community`) because
intent differs: `community-match` supplies named pure-data sets for statement
matching (and `show rib bgp | limit community-list`), while `bgp-filter-community`
enforces ingress community hygiene and RFC 7999 agreement checks. They coexist
in the same deployment.

A BGP chain reaches a list through `when { community-match NAME; }` inside a
`statement` rule (`docs/guide/route-policy.md`, "Composable `statement` rules
and `when` conditions"). A chain naming the list itself is refused at commit.
Attribute modification (`set`, `del`, `increment`, `decrement`) runs in process
inside `policy { statement }` rules rather than in a separate modifier plugin
([Configuration guide](../configuration-model/index.md#policy-statements)).

Well-known community names (`no-export`, `no-advertise`, `blackhole`, etc.)
work as match values.

<!-- source: internal/component/bgp/plugins/filter_community_match/condition.go -- compileBGPCondition -->

### AS-Path Length Filter (`bgp-filter-aspath-length`)

`bgp-filter-aspath-length` checks routes based on AS_PATH hop count.
Configure named bounds with `min` and/or `max`:
`policy { as-path-length REJECT-LONG { max 30; } }`.
At least one of `max` or `min` is required. Path length counts every ASN of the
path: a member of an AS_SET and an ASN of a confederation segment each count as
one hop. That is the filter's own count, not the RFC 4271 Section 9.1.2.2 path
length best-path selection uses, which counts an AS_SET as 1.

A BGP chain reaches an instance only through the `as-path-length` condition of
a `statement` rule (`when { as-path-length REJECT-LONG; }`, which holds when the
hop count lies within the configured `min`/`max` bounds; pair `action continue;`
with `default deny;`); a chain naming the instance itself is refused at commit.
Only a BGP chain judges it: a Loc-RIB route carries no AS path, so a statement
naming `as-path-length` there is refused. The editor completes the configured
instances, and a commit naming any other is refused.

<!-- source: internal/component/bgp/plugins/filter_aspath_length/condition.go -- compileBGPCondition -->
<!-- source: internal/component/bgp/plugins/filter_aspath_length/register.go -- MustRegisterMatchCondition -->

<!-- source: internal/component/bgp/plugins/filter_aspath_length/aspath_length.go -- evaluateASPathLength, pathHops -->

### Remove Private AS (`bgp-filter-remove-private-as`)

`bgp-filter-remove-private-as` removes RFC 6996 Private Use ASNs from AS path
attributes in an import or export policy chain. Define named actions in
`policy { remove-private-as NAME { ... } }` and reference them from a
peer, group, or global filter chain by their unique name.

Default mode strips private ASNs from `AS_PATH` and `AS4_PATH`. The optional
`replace-with peer-as` mode replaces each private ASN with the destination peer
AS on export, or the source peer AS on import.

```ze
policy {
    remove-private-as STRIP {
    }
    remove-private-as REPLACE {
        replace-with peer-as
    }
}

bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
    peer transit-a {
        connection {
            local { ip 192.0.2.1; }
            remote { ip 192.0.2.2; }
        }
        session {
            asn { remote 65001; }
        }
        filter {
            export {
                filters [ STRIP ];
                final accept;
            }
        }
    }
}
```

Filter instance names are globally unique under the `policy` root. When a name is
unique, reference it directly (e.g. `STRIP`). The prefixed forms
`remove-private-as:STRIP` and `bgp-filter-remove-private-as:STRIP` remain
accepted for disambiguation or advanced use.

The plugin emits policy intent only: for a route whose AS_PATH or AS4_PATH
carries a Private Use ASN it answers the `as-path` remove intent (`private`,
or `private-peer-as` in `peer-as` mode), read from the route's declared
`as-path` field and raw body, through one evaluator whether it runs internal
or forked. A chain naming it runs on the in-process library chain, which
applies the intent. The reactor performs the wire rewrite so
AS_SEQUENCE, AS_SET, and confederation segment structure is preserved. On export
to EBGP peers, private-AS removal runs before the normal local-AS prepend. On
export to an IBGP peer (peer AS equals local AS, or equals the configured
migration AS, which RFC 7705 Section 4.2 makes internal) the removal is not applied:
RFC 4271 Section 5.1.2 forbids modifying the AS_PATH of a route advertised to
an internal peer, so the route leaves with its AS_PATH unchanged.

<!-- source: internal/component/bgp/reactor/filter_ordered.go -- runEgressPolicyChainASN4ForPeer -->
<!-- source: internal/component/bgp/plugins/filter_remove_private_as/filter_remove_private_as.go -- evaluateRemovePrivateAS -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- libraryASPathOps -->
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- export policy before EBGP prepend -->

To test what a filter would do without sending traffic, use `show policy test`:

```
ze cli -c "show policy test export filter STRIP update <BGP-UPDATE-HEX> | limit peer upstream1"
```

This returns per-filter trace output showing accept/reject/modify decisions and
changed attributes. See the [command reference](../command-reference/index.md) for full syntax.
<!-- source: internal/component/bgp/plugins/cmd/policy/handler.go -- handleShowPolicyTest -->

### NLRI Encoders/Decoders

NLRI plugins register address family support at init time via `family.MustRegister(afi, safi, afiStr, safiStr)`. The four base families (`ipv4/unicast`, `ipv6/unicast`, `ipv4/multicast`, `ipv6/multicast`) live in `internal/core/family/registry.go` itself; everything else is owned by its plugin's `types.go`. Plugins are loaded automatically when the corresponding family is configured.

| Plugin | Families |
|--------|----------|
| `bgp-nlri-vpn` | ipv4/mpls-vpn, ipv6/mpls-vpn |
| `bgp-nlri-evpn` | l2vpn/evpn |
| `bgp-nlri-vpls` | l2vpn/vpls |
| `bgp-nlri-flowspec` | ipv4/flow, ipv6/flow, ipv4/flow-vpn, ipv6/flow-vpn |
| `bgp-nlri-labeled` | ipv4/mpls-label, ipv6/mpls-label |
| `bgp-nlri-mup` | ipv4/mup, ipv6/mup |
| `bgp-nlri-mvpn` | ipv4/mvpn, ipv6/mvpn |
| `bgp-nlri-rtc` | ipv4/rtc |
| `bgp-nlri-ls` | bgp-ls/bgp-ls, bgp-ls/bgp-ls-vpn |
<!-- source: internal/component/bgp/plugins/nlri/vpn/types.go -- VPN family types -->
<!-- source: internal/component/bgp/plugins/nlri/evpn/types.go -- EVPN family types -->
<!-- source: internal/component/bgp/plugins/nlri/vpls/types.go -- VPLS family types -->
<!-- source: internal/component/bgp/plugins/nlri/flowspec/register.go -- FlowSpec family types -->
<!-- source: internal/component/bgp/plugins/nlri/labeled/types.go -- labeled unicast family types -->
<!-- source: internal/component/bgp/plugins/nlri/mup/types.go -- MUP family types -->
<!-- source: internal/component/bgp/plugins/nlri/mvpn/types.go -- MVPN family types -->
<!-- source: internal/component/bgp/plugins/nlri/rtc/types.go -- RTC family types -->
<!-- source: internal/core/bgp/nlri/bgpls/types.go -- BGP-LS family types -->
<!-- source: internal/core/family/registry.go -- family registry -->

`bgp-nlri-mup` also registers receive-side validation for Direct Segment
Discovery (`draft-ietf-bess-mup-safi` Section 3.3.6) and Interwork Segment
Discovery (Section 3.3.3) routes: routes arriving without a Prefix-SID attribute
(including after RFC 8669 Section 4 EBGP discard when `accept-srv6-prefix-sid`
is off) or whose next hop / ISD Address disagrees with the IS-IS SRv6 locator
originator published over `locator-origin:snapshot` are treated as withdrawn
(`doctor-bgp-mup-locator-mismatch`). When no IGP locator originator can be
resolved (for example, when IS-IS is not running or has no covering locator),
`bgp-nlri-mup` keeps the route unverified and warns with
`doctor-bgp-mup-locator-unresolved` (`ze show warnings` / `ze show doctor`).
<!-- source: internal/component/bgp/plugins/nlri/mup/rfc7606.go -- updateCheckFor, checkSegmentDiscovery -->
<!-- source: internal/component/bgp/plugins/nlri/mup/codes.go -- codeDoctorBGPMUPLocatorUnresolved, codeDoctorBGPMUPLocatorMismatch -->

## Hub Configuration

For external or separate-process endpoints that connect over TLS, configure the bus hub:

```ze
bus {
    hub {
        server local {
            ip 127.0.0.1;
            port 0;                               # auto-assign port
            secret change-this-token-to-at-least-32-chars;  # TLS auth token
        }
    }
}
```
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -->

Ze validates an explicit hub configuration before starting its components.
An invalid block stops startup with its name, the reason and a repair command.
Removing the hub settings selects automatic local transport when a plugin needs it.
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->

## Writing External Plugins

External plugins communicate with Ze through the same newline-framed YANG RPC
protocol as internal plugins: `#<id> <verb> [json]`. External processes connect
to the bus hub over TLS with the `ZE_PLUGIN_*` environment supplied by the
engine. That environment carries the hub address, a per-plugin token, and in
`ZE_PLUGIN_CA_PEM` the certificate authority root that issued the hub's
certificate. A plugin validates the hub's chain against that root and dials no
hub without it. The Go SDK in `pkg/plugin/sdk` is the reference implementation. A
plugin written in another language implements the same documented wire
protocol; no first-party Python launcher or helper is required.

An external plugin brings its own YANG modules in its Stage 1 declaration, as
a compiled-in plugin registers its own: a `-conf` module for its config
section, a `-cmd` module for its commands and their arguments, and an `-api`
module for the parameters MCP, REST and gRPC publish. Ze joins them when
`ze start` runs the plugin, and checks a command's arguments against the
module before it asks the plugin.

See [plugin-development/protocol.md](../../developers/plugins/protocol/index.md) for the
protocol, [plugin-development/commands.md](../../developers/plugins/commands/index.md)
for defining a command in YANG, and [`examples/plugin/go`](https://github.com/ze-software/ze/tree/main/examples/plugin/go)
(Go SDK) or [`examples/plugin/python`](https://github.com/ze-software/ze/tree/main/examples/plugin/python) (no SDK)
for a complete plugin.
<!-- source: pkg/plugin/sdk/sdk.go -- NewFromTLSEnv, Run -->
<!-- source: examples/plugin/go/main.go -- declaration, main -->
<!-- source: internal/component/config/yang/join_command.go -- refuseCommandConflicts -->

### Answering a command with rows

A command handler returns `(status string, data any, error)`. When `data` is a
built value, the operator gets that value. When the command walks a large
collection, return an `sdk.Records` instead. The SDK then writes one line for
each row past the first 256, and neither the plugin nor the engine holds the
whole answer. A walk that ends inside those 256 rows collapses to the one
document the command answered with before it produced rows at all.

```go
p.OnExecuteCommand(func(serial, command string, args []string, peer string, pipe []sdk.PipeOperation) (string, any, error) {
	return "done", sdk.Records{
		Key:  "sessions",
		Rows: sessionRows(),
	}, nil
})
```

`Key` names the envelope the rows belong under. `Rows` is an
`iter.Seq[sdk.Record]`, and each record carries one `Item` the command produced
or one `Fault` it rejected. A `Row` appends its own JSON into the buffer the
writer owns, so a walk of a million rows allocates for none of them. The row is
appended before the yield that carried it returns and nothing keeps a reference
to it, so a producer can hand back one row value for every row of the walk and
refill it in place.
<!-- source: pkg/plugin/records.go -- Row, Record, Records -->

`Fields` names the columns when every row of the walk shares one schema. Declare
them and each row is a JSON array of values in that order, so the names travel
once on the head instead of on every row:

```go
return "done", sdk.Records{
	Key:    "sessions",
	Fields: []string{"peer", "state", "uptime"},
	Rows:   sessionColumnRows(),
}, nil
```

An operator sees the same objects either way. The engine reads the names off the
head and puts each value back under its own name. Declaring a schema therefore
changes what the wire carries and never what the command answers.

A row MUST then carry exactly one value for each name, in the same order. The two
are read against each other by POSITION. A short row would gain a column it never
carried, and a long one would lose a value, so such a row is refused rather than
repaired.
<!-- source: pkg/plugin/rpc/answer_row.go -- checkRowArity, zipRow -->

Three rules bind a handler that answers this way.

| Rule | Why |
|------|-----|
| The walk is read before the handler's call returns. Do not store the sequence | It is the answer being written, not a collection that can be read again |
| Keep whatever the walk reads alive until that call returns | The SDK pulls a row at a time, so a released buffer reaches the operator as zeros |
| Do not name the envelope `errors` | That name holds the rejected rows, and both producers refuse the collision |

A row that no wire message can carry is reported as a rejected row and the walk
continues. The operator then reads the rows that were applied under `Key`, and
the row that was refused under `errors` beside them. A short walk whose rows
each fit and whose one collapsed document does not is refused the same way, and
the operator reads that rejection alone.
<!-- source: pkg/plugin/rpc/answer_write.go -- WriteRecordAnswer, boundedRecord -->
<!-- source: pkg/plugin/rpc/collapse.go -- CollapseRecords, AnswerErrorsKey -->

A plugin also READS a record answer. `Plugin.DispatchCommandAnswer` runs an
engine command and yields each row as it arrives, which is what bounds the memory
of a walk over a large table. `Plugin.DispatchCommand` reads the same answer as
one document for a caller that wants the whole payload.
<!-- source: pkg/plugin/sdk/sdk_engine.go -- Plugin.DispatchCommandAnswer, Plugin.DispatchCommand -->

### Declaring what your command's answer holds

Each `CommandDecl` carries an optional `Shape`, `Columns` and `AddressFields`.
Declare them and the CLI publishes the pipe operators your command supports, and
refuses the others BY NAME before your handler runs. Declare nothing and the CLI
waits for the answer, then refuses from what it has in hand.

The command is the path of a `ze:command` node in the `-cmd` module the same
`Registration` sends in `Schemas`; a declared command with no node fails
startup
([plugin-development/commands](../../developers/plugins/commands/index.md#declaring-and-handling-commands)).

```go
Commands: []sdk.CommandDecl{{
	Name:          "show my-plugin peers", // a ze:command node of the -cmd module in Schemas
	Shape:         "tab",
	Columns:       []string{"address", "state", "up"},
	AddressFields: []string{"address"},
}},
```

The shape MUST be `doc`, `map`, `tab` or `blob`, and a column or address-field list MUST
come with a shape. One command path carries one declaration, so make every
branch of your handler answer the same shape whatever argument it takes. The
field list, the bounds and the four refusals are in
[plugin-development/commands](../../developers/plugins/commands/index.md#declaring-what-your-answer-holds).
<!-- source: pkg/plugin/sdk/sdk_types.go -- CommandDecl, Registration -->
<!-- source: internal/component/plugin/stage1/stage1_validators.go -- ValidateShapeDecls -->

### Naming a pipe alias for your own command

A plugin declares a CLI pipe alias in the `Pipes` list of the same
`Registration`. An alias is the word an operator types after the pipe character,
and it stands for an operator chain. For standard catalog operators such as
`summary`, declare a pipe operation override (`Argument: "none"`) instead of an
alias. The BGP RPKI plugin declares a `summary` override on `show bgp rpki`, so
`show bgp rpki | summary` returns the seven counters directly and skips
`cache-servers` serialization.

```go
Pipes: []sdk.PipeDecl{{
	Command:     "my-plugin status",
	Name:        "totals",
	Description: "The counters, without the per-session rows",
	Expansion:   "select sessions-total sessions-established",
}},
```
<!-- source: pkg/plugin/sdk/sdk_types.go -- PipeDecl, Registration -->
<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- pipeDecls, handleCommandWithPipes, summaryCommand -->
<!-- source: internal/component/bgp/plugins/rpki/rpki_command.go -- showRPKICommand, overviewCommand -->

The pipe layer selects and re-sequences. It renames no key, adds no numbers and
counts no matching rows. So your handler MUST emit the aggregate fields beside
the detail rows, as siblings at one level. A command whose second view needs
computed data stays a subcommand, and so does one that takes a value.

`Command` MUST be one of the commands you declare in the same message. Three
holders refuse the name:

- a built-in pipe operator that carries it.
- a pipe filter on an overlapping command path that carries it.
- an alias on the exact same command path that carries it.

One refusal fails your whole startup, and the daemon log names the plugin, the
path and the name.

A declared alias resolves over `ze cli -c "<command>"` and in the interactive
session a plain ssh client reaches. It does NOT resolve in `ze cli` with no
command argument, which expands the chain in the client process and answers
`pipe error: unknown pipe operator: totals`.
<!-- source: internal/component/plugin/stage1/stage1_validators.go -- ValidatePipeDecls -->
<!-- source: internal/component/plugin/server/startup.go -- registerPluginPipes -->
<!-- source: internal/component/cli/model_mode.go -- executeOperationalCommand -->

## Dependencies

Plugins can declare dependencies on other plugins. The engine starts plugins in dependency order and delivers state/EOR events to dependents first. It waits until one plugin has finished with the event before it hands it to the next only at the start and the end of a session. It hands an End-of-RIB to each plugin in that order and does not wait, so a plugin MUST NOT assume that the plugins which depend on it have finished with that End-of-RIB.
<!-- source: internal/component/bgp/server/events.go -- deliverPeerState, onEORReceived -->

```
# bgp-gr depends on bgp-rib and policy
# bgp-rpki depends on bgp-adj-rib-in
# bgp-rs optionally uses bgp-adj-rib-in
```

Dependencies are declared in the plugin's registration, not in config. The engine resolves them automatically. Two kinds:

| Kind | Field | Behavior if missing |
|------|-------|----------------------|
| Hard | `Dependencies` | Ze refuses to start, before any plugin runs, at boot, at a config reload and for an explicit `bus { endpoint ... }` block. `ze config validate` and a commit refuse the same config with the same message, so a config that validates is one the daemon can start. The message names the plugin, the dependency and the build tags to rebuild with (or says the name is unknown to every build), and ends with the fix on its own line: rebuild with the tags, or remove the configuration that loads the plugin. A dependency an external program declares that nothing loads is refused at its startup, with the `bus { endpoint ... }` block to add as the fix. |
| Optional | `OptionalDependencies` | Silently skipped. Plugin owner handles runtime absence (typically a one-shot WARN + feature disabled). |

A block whose whole plugin was compiled out of the binary, such as `mrt { }`
or `bgp { }` in a build without `ze_bgp`, fails at parse, because the build has
no schema for it. The refusal says the keyword belongs to a plugin this build
lacks and names the build tag to rebuild with, on a `fix:` line. The same holds
for a nested block a compiled-out plugin owns, such as `fib { vpp { } }` in a
build without `ze_vpp`. A keyword no build knows (a typo) keeps the
closest-keyword hint.
<!-- source: internal/component/config/compiled_out_root.go -- KeywordHint -->

### The `policy` dependency

Every protocol that attaches filter chains lists `policy` in its hard
`Dependencies`: `bgp`, `isis`, `ospf`, `static`, `connected`, `rib` and the
redistribute orchestrator. Each filter-type plugin lists it too. Loading any of
them loads the policy library, and a build without it refuses the config with
the missing-dependency message rather than ignoring a `filter` block.
`TestFilterAttachmentOwnersDependOnPolicy` derives the set from the attachment
registrations and the registered filter types, so a new attachment without the
edge fails by name.
<!-- source: internal/component/policy/fields.go -- MustRegisterAttachment, AttachmentOwners -->
<!-- source: internal/component/plugin/all/policy_dependency_test.go -- TestFilterAttachmentOwnersDependOnPolicy -->

The BGP filter-type plugins (`bgp-filter-prefix`, `bgp-filter-family`,
`bgp-filter-aspath`, `bgp-filter-aspath-length`,
`bgp-filter-community-match`, `bgp-filter-remove-private-as` and
`bgp-filter-path-asn`) own the `bgp` root
(`ConfigRoots ["bgp"]`) and read the `policy` root (`ConfigReads ["policy"]`),
where their named instances live. They serve BGP chains only, so a `bgp { }`
block loads them, and a config holding `policy` with no `bgp` block loads
none of them: policy routing, or an IS-IS or OSPF import chain, starts without
BGP. Their configure and reload deliveries carry both sections, which
`bgp-filter-family` and `bgp-filter-path-asn` need for
their BGP settings. A Loc-RIB chain naming a `statement` (with any referenced
`prefix-list`) or `family-filter` does not need these plugins running: its
evaluators are linked in and run inside the `policy` plugin (see
[Route policy](../route-policy/index.md)).
`TestPolicyOnlyConfigLoadsNoBGP` derives the plugins a policy-only config
selects from the registry and refuses one that depends on `bgp`.
`bgp-filter-irr` owns the `bgp` root and depends on the `irr` plugin, which
fetches (from the explicitly configured `system irr server` and `source-address`,
with no built-in whois or PeeringDB default), schedules and stores the IRR prefix
lists it enforces, so a config using the filter starts `irr` before it; the
filter fetches nothing itself and reads the stored lists
(see [IRR filtering](../irr-filtering/index.md), "After a restart"). A peer that runs the
filter starts only once its lists are stored. A chain names it
alone, `bgp-filter-irr`, for each session's own AS-SET, or with one,
`bgp-filter-irr:AS-CUSTOMER`.
<!-- source: internal/component/bgp/plugins/filter_family/register.go -- ConfigRoots, ConfigReads -->
<!-- source: internal/component/plugin/all/policy_dependency_test.go -- TestPolicyOnlyConfigLoadsNoBGP -->
<!-- source: internal/component/policy/rib_compile.go -- compileRIBEvaluator -->
<!-- source: internal/component/bgp/plugins/filter_irr/register.go -- ConfigRoots, Dependencies -->
<!-- source: internal/component/bgp/plugins/filter_irr/filter_irr.go -- filterDecls -->
<!-- source: internal/component/policy/section.go -- SectionsParser -->

`StartAfter` is separate from either kind of dependency. It orders two plugins
only when both are already selected and never activates its target. BFD starts
after `interface` when interface configuration is present, so its logical names
bind before sessions start; a BFD-only configuration does not load an interface
backend. Cycles among selected plugins are refused for order-only edges too.

`bgp-rs` uses `bgp-adj-rib-in` optionally: when both are loaded, replay-on-peer-up works; when `bgp-adj-rib-in` is absent, forwarding still works and a single WARN log announces that replay is disabled. `bgp-rs` forwards via the typed `Plugin.ForwardCached` / `ReleaseCached` fast path (rs-fastpath-3) instead of the legacy text-RPC `send bgp <sel> cached <id>` pipeline. See [architecture/api/commands](../../architecture/api/commands/index.md#fast-path-typed-sdk-rs-fastpath-3) for the full SDK surface. At config load (`ze config validate`, commit, boot, and reload), `bgp-rs` refuses attaching an active import `policy { statement }` carrying `as-path-prepend` to any peer or dynamic group whose effective `session { rs-client }` is `true` (RFC 7947 Section 2.2.2.1), while non-RS peers, peers overriding `rs-client false`, export-chain `as-path-prepend`, and deactivated (`inactive`) import references remain allowed.
<!-- source: internal/component/plugin/registry/registry.go -- Registration.Dependencies, Registration.OptionalDependencies, Registration.StartAfter -->
<!-- source: internal/component/bfd/register.go -- StartAfter -->
<!-- source: internal/component/bgp/plugins/rs/server_forward.go -- flushBatch via Plugin.ForwardCached -->

## Exclusive Roles

When two plugins both implement a behavior but only one should run it, the plugin that takes over declares the role in its static registration (`Claims`), and the other stands down. The engine unions the claims of every plugin in the startup set and delivers the union on each plugin's Stage-2 configure callback; the standing-down plugin reads it with `sdk.Plugin.ClaimActive(role)` from its `OnConfigure` handler.

Stage 2 is part of the sequential handshake, so the decision is recorded before any plugin sends Stage-5 ready and therefore before the engine starts peers. A handler reading it during a runtime event always sees the final answer.

`bgp-rs` claims `bgp-peer-up-replay`; `bgp-adj-rib-in` stands its own replay down when that claim is active. The decision must not be re-derived from `OnAllPluginsReady`: that callback is fanned out on detached goroutines that race session establishment, and when the ownership decision was taken there both plugins replayed, so a peer received a byte-identical duplicate UPDATE. An unclaimed or unresolvable role reads `false`, which is the fail-closed direction: nobody promised to do this, so keep doing it yourself.
<!-- source: internal/component/plugin/registry/registry.go -- Registration.Claims -->
<!-- source: pkg/plugin/sdk/sdk.go -- Plugin.ClaimActive -->

### A claim is daemon-wide, and delivery is per-peer

A claim says a role has an owner in this daemon. It cannot say the owner will act on a given peer, because Stage 2 runs before any session exists. Two things make the claim wrong for one peer, and the plugin that stood down can see neither: the claimant takes no delivery of that peer's events because a `bus` filter override excludes it, or the claimant never reached Running at all.

So the engine RETRACTS the claim, per event, for the peers it does not cover. Each peer-scoped event carries the claimed roles that no process being fed this event holds: `StructuredEvent.UnheldRoles` for a plugin on the direct bridge, and the `unheld-roles` member of the state event for a JSON one. A plugin that stood a role down MUST run its own default behavior for an event that names it, because nothing else will. The list is absent whenever every claim holds, which is the common case and costs no bytes.

`bgp-adj-rib-in` reads it at peer-up: it replays a peer that `bgp-rs` is not fed, and stands down for the peers `bgp-rs` drives. Without the retraction such a peer was served by nobody, because `bgp-rs` replays and forwards only peers it takes `state` delivery of.
<!-- source: internal/component/plugin/server/startup_claims.go -- (*Server).UnheldRoles -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_claims.go -- (*AdjRIBInManager).replayDrivenElsewhere -->

## Peer-Up Barrier

A plugin that decides on the peer-up event whether a peer may receive traffic declares `PeerUpBarrier: true`. The engine then holds that peer's initial-sync End-of-RIB until every barrier-declaring plugin subscribed to state events has taken delivery of the peer-up event, so "End-of-RIB sent" means "every barrier plugin has registered this peer".

`bgp-rs` declares it: it registers the peer as a forward target on that event, and an UPDATE arriving before that is forwarded nowhere. The engine delivers the peer-up event to one plugin at a time and waits for each delivery's result before the peer's initial sync starts. A plugin whose delivery fails or is refused does not delay the End-of-RIB: the engine lowers the count to the acknowledgements it received and logs a WARN naming the peer and the shortfall. A barrier the sync still finds shut is bounded by a 2 second timeout, which logs its own WARN. The expected count is taken over the plugins the event is actually delivered to, so declaring the field without subscribing to state events does not stall anything. It is separate from the session-ready report below: merging them would let a route sender's report satisfy a registrar's obligation.
<!-- source: internal/component/plugin/registry/registry.go -- Registration.PeerUpBarrier -->
<!-- source: internal/component/bgp/reactor/peer.go -- waitPeerUpBarrier -->
<!-- source: internal/component/bgp/server/events.go -- deliverPeerState -->

## Session-Ready Report

A plugin that reports completion of its peer-up route replay declares `SignalsSessionReady: true` and dispatches `request peer <addr> plugin session ready session <captured-token>` when its replay attempts finish, including an empty replay. Capture the nonzero uint64 `initial-replay` token from the original peer-UP event before beginning that replay; never fetch a later session's token to finish old work. This report does not assert successful delivery. It delays the peer's End-of-RIB marker only when the plugin also declares the replay fence (below).

A plugin that pushes routes on its own schedule can omit the declaration. Permission to send `bgp:update` alone does not make the plugin a session-ready reporter.
<!-- source: internal/component/bgp/reactor/peer_run.go -- initialUpdateReporters -->

An external plugin has the same declaration under a different name. It is registered nowhere in this tree, so it declares `signals-session-ready` in its Stage-1 `declare-registration` instead, and the engine reads it off the running process. Declaring nothing stays the default there too.

The name your report is credited to is the endpoint name in `bus { endpoint <name> { ... } }`, whatever your plugin is called. `bus { endpoint rs { internal bgp-rs; } }` runs the endpoint as `rs`, and the engine resolves that alias back to the `bgp-rs` registration identity before it asks whether you declared. Your report carries the endpoint name, so it is credited to `rs` as well. Running the same compiled-in plugin with `process separate;` preserves the same registration identity and grants.

Three facts have to hold before a peer names your endpoint in its barrier, and each one is something you can check in your own config. The compiled bus filter admits `bgp:update` or `bgp:raw` toward the peer. The plugin declares the field. The compiled bus filter admits `bgp:state` from the peer, because the report answers the peer-up event: an endpoint the peer never tells about the session cannot push into that session's initial update, so it is never named.

Report once per establishment, from your peer-up handler, and report even when you had nothing to replay: completion accounting must distinguish "finished with nothing to send" from "still working".

**Declare the replay fence only when you send a part of the peer's initial update.** A reporter that also declares `FencesLiveForwards` (`fences-live-forwards` at Stage 1) holds two things until it reports: the live forwards to that peer, and Ze's automatic End-of-RIB. The marker tells the peer that the initial update is complete, so it follows your replay. Once all fence owners report, the live forwards that waited leave in their order, and the marker goes behind them.

A fence owner that never reports delays both. The fence falls when no first route was written or decided against for 150 seconds, or at once when the process exits. Ze then logs `doctor-bgp-replay-fence-released` with the name of the owner.

Without the declaration you hold nothing. A process that only creates routes counts as a peer when the marker is decided, and Ze does not wait for a peer's marker before sending its own. Routes such a process pushes after the marker are ordinary updates.
<!-- source: internal/component/plugin/registry/registry.go -- Registration.SignalsSessionReady -->
<!-- source: pkg/plugin/rpc/types.go -- DeclareRegistrationInput.SignalsSessionReady -->
<!-- source: internal/component/plugin/server/events.go -- (*Server).declaresSessionReady -->
<!-- source: internal/component/plugin/resolve.go -- RegistryNames -->
<!-- source: internal/component/bgp/reactor/peer_run.go -- Peer.initialUpdateReporters -->
<!-- source: internal/component/bgp/reactor/peer.go -- Peer.SignalAPIReady, lowerReplayFence -->
<!-- source: internal/component/bgp/reactor/peer_run.go -- replayFenceOwners -->
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go -- sendInitialRoutes -->

## Startup Timing

Each handshake stage is bounded by progress, not by wall clock. A stage fails only when the whole startup tier goes `ze.plugin.stage.timeout` (default 5s) without any plugin completing a stage; every completion re-arms the window. A BGP config puts twenty or more plugins in one tier (`bgp`, `bgp-bmp`, `bgp-rpki`, every `bgp-filter-*`), and a flat per-tier budget meant a CPU-starved or slow-disk host could lose all of them at once and come up with its BGP plugins missing.

The wait stays bounded three ways: a repeated stage completion is ignored, so a looping plugin cannot hold the window open; a wedged tier trips within one timeout of the last progress; and shutdown ends the wait. Worst case is `(plugins + 1) x timeout` per stage.
<!-- source: internal/component/plugin/startup_coordinator.go -- WaitForStageProgress -->
<!-- source: internal/component/plugin/stage1/early_stage1.go -- ze.plugin.stage.timeout -->

The `timeout` of an `external` endpoint takes the place of `ze.plugin.stage.timeout` for that endpoint. When an external plugin connects and sends no declaration in that time, Ze stops it. The message names the setting that gave the limit, so a plugin that is only slow to start needs a longer value there. When the endpoint has its own `timeout`, a change of `ze.plugin.stage.timeout` has no effect on it.
<!-- source: internal/component/plugin/stage1/early_stage1.go -- earlyDeclarationBound, silentRefusal -->

## Debugging Plugins

The plugin debug shell runs Ze commands over the plugin protocol. Use it when you debug plugin code, to see the answer that a plugin gets for a command.

```
ze bgp plugin cli
```

The debug shell:

1. Asks for a plugin name. Press Enter to accept the default, or give the name with `--name <name>`
2. Connects to the daemon via SSH, as the user that `--user <user>` names
3. Runs the 5-stage plugin handshake over the SSH channel
4. Reads one line at a time

| You type | What the shell does |
|----------|---------------------|
| a Ze command, such as `system command list` | Runs it as a plugin does, and writes the status and the data of the answer |
| `bye` | Disconnects |

The shell can run each command that the user may run, except to subscribe to events,
which never reach it. To watch them, run `ze cli -c "monitor event"`.
<!-- source: internal/component/bgp/cli/cmd_plugin.go -- cmdPluginCLI, runInteractive -->
<!-- test: test/plugin/plugin-cli-debug.ci -->

### Who may open it, and what it may do

To open the session, a user needs the right to run `plugin protocol`, which Ze judges
as a command that changes state. The built-in `admin` profile has that right and
`read-only` does not. In a profile that denies by default, allow it in the `edit`
section. With TACACS+ authorization on, the server decides. A router with no
authorization configured lets every user in, as it does for every other command.

```ze-security-profile
edit {
    default-action deny
    entry 10 {
        action allow
        match "plugin protocol"
    }
}
```

The session has no rights of its own. Each command it gives is the command of the user
who logged in: their profile or the TACACS+ server judges it, and the accounting record
has their name and address. A route update needs the right to run `send bgp`.

What the session declares is a second limit and never a grant. The shell declares no send,
so the rights of the user are the only limit on its commands. An SDK client can declare
sends in its Stage 1, to test the limits that its plugin will have. It can then dispatch
`system command list` from its `OnStarted` callback only when it declares
`cli:system command list`, the bus policy permits it, and the user may run that command.
A route update always needs its message declared. The session may declare the sends
`cli:<command>` and `bgp:update`. To run a command in a network instance,
write the instance in the command, as in the CLI: `show network instance red rib`. Ze
refuses the `network-instance` field of a request there.

Beside commands and route updates, the session can decode and encode NLRI. Ze refuses
every other plugin operation there, also to an administrator, and says so: to give a
command with its arguments apart (`dispatch-command-args`), pass on a stored route,
inject a raw route, subscribe to events, emit an event, install a route, store state, publish a metric or report an issue.
It also refuses a session that asks for a part of the configuration or for events, or that
declares another send, a family, a command, a filter or a capability. To test a plugin
that needs these, run it as an endpoint of the `bus` block.

When you take rights from a user whose session is open, their next command is judged by
the new rights.
<!-- source: internal/component/plugin/server/operator_session.go -- admitAdHocSession, identifyCommand, operatorDeclaredNoSend, operatorMaySend, RefuseOperatorSubscription, refuseOperatorOperation, refuseOperatorDeclaration, refuseOperatorCapabilities, refuseOperatorInstance -->
<!-- test: internal/component/plugin/server/operator_session_limits_test.go TestOperatorOperationRefused, TestOperatorSessionWantsNoConfiguration, TestOperatorReceivesNoCommit, TestOperatorDeclaresOnlySendsItCanUse, TestOperatorSessionWithoutSends -->
<!-- test: internal/component/plugin/server/operator_session_test.go TestAdHocSessionRefusesWithoutAGrant, TestAdHocSessionCommandsAreTheOperators -->
<!-- source: internal/component/plugin/server/adhoc.go -- HandleAdHocPluginSession -->
<!-- source: internal/component/plugin/server/bus_op_gate.go -- lookupPluginCommandProfile -->


## Related tasks

- [Plugin startup](https://ze-software.net/release/master/guides/plugins/#reporting-a-setup-outcome)
- [Command views](https://ze-software.net/release/master/guides/cli/#pipe-aliases-and-command-views)
- [Narrow a trace](https://ze-software.net/release/master/guides/debugging-tools/#5-granular-debug-runtime)
- [Reload configuration](https://ze-software.net/release/master/guides/config-reload/)
- [Build Ze](https://ze-software.net/release/master/guides/ubuntu-build-install/#2-build-ze)


## Feature overviews

- [Plugin System](https://ze-software.net/release/master/features/#feature-plugins)
- [Modular Deployment](https://ze-software.net/release/master/features/#feature-modular)


## Implementation evidence

- [Plugins](https://ze-software.net/release/master/reference/feature-status/#feature-plugins)
- [Plugin Setup Results](https://ze-software.net/release/master/reference/feature-status/#feature-plugin-setup-results)
- [Modular Deployment](https://ze-software.net/release/master/reference/feature-status/#feature-modular-deployment)


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
