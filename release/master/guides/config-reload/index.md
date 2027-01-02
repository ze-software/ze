# Configuration Reload

Ze supports live configuration reload without restarting the daemon. Changed peers are updated, new peers are added, and removed peers are disconnected.
<!-- source: cmd/ze/hub/main_reload.go -- handleSIGHUPReload, signalReload, doReloadContext -->
<!-- source: internal/component/bgp/reactor/peer_settings_apply.go -- applyHotSwappableSettings -->
<!-- source: internal/component/bgp/reactor/peer_derived_bindings.go -- bindProcesses, unbindProcesses, restartForBinding, diffEffectivePeerEdges -->
<!-- source: internal/component/plugin/busgraph/delivery_graph.go -- DeliveryGraph.HasEndpoint -->
<!-- source: internal/component/bgp/reactor/peer_bfd.go -- Peer.applyBFDOptInChange -->
<!-- source: internal/component/bgp/reactor/source_policy_relax.go -- swapImportRising, undoImportRelaxation, refuseRelaxationWithoutRefresh -->
<!-- source: internal/component/bgp/reactor/source_policy_reload.go -- swapImportFalling, prepareImportInvalidation -->

When a reload starts a newly enabled protocol runtime, that runtime uses the
complete candidate configuration, not an earlier boot snapshot. If activation
or later verification fails, the reload restores the previous running
configuration. An ordinary runtime restart uses the latest accepted settings,
including automatic filter references the operator left inactive.

## Triggering a Reload

```bash
ze signal reload                    # Via SSH command
kill -HUP $(pidof ze)               # Direct signal
```

## What Can Change Live

| Change | Effect |
|--------|--------|
| New peer added | Session initiated |
| Peer removed | Session torn down with NOTIFICATION |
| BGP peer, policy, or interface address changed inside a `network instance <name>` | Isolated to that network instance: disturbed-address ordering, BGP peer operations, GTSM/CoPP updates, and plugin config delivery affect only that VRF, leaving the default instance and other VRFs running undisturbed. Adding or removing a named instance's `bgp` block starts or drains only that instance's BGP engine and routes |
| A commit supplies a required field that was missing at startup | Ze starts the completed peer with its inherited group and BGP settings |
| A peer's effective local or remote TCP address, port or TCP MD5 configuration changes | Ze re-establishes that connection. If two peers exchange endpoints, both release their old connections before either replacement connects. Peers whose effective settings stay the same keep their sessions |
| A peer `create bgp peer` built, which the file does not declare | Nothing: the peer keeps its session. `delete bgp peer` removes it, and `update bgp config` writes it into the file |
| Peer settings changed, other than the in-place changes below | Session restarted with new config |
| Export policy `final` changed, including policy removal | The session stays up. `final deny` withdraws advertised routes. Acceptance restores eligible routes from retained sources, as described below |
| An Established EBGP peer whose import was rejected by RFC 8212's default (no explicit import policy) gains an accepting import policy | The session stays up. Ze publishes the policy, then sends one ROUTE-REFRESH per negotiated family on that same session, so the peer sends again the routes the default discarded. A session that did not negotiate Route Refresh cannot be asked, so the commit is refused at verify, before anything changes, and the error names the sequence that applies it: `request peer <address> disable`, wait until the session is down, commit, then `request peer <address> enable`. A ROUTE-REFRESH that cannot be sent fails the commit; a failed or rolled-back commit restores the rejecting policy and withdraws in place every route the accepting one admitted, so a late answer to the ROUTE-REFRESH is rejected too. When the input cannot be paused for that withdrawal, the rejecting policy is back but the routes stay, and the error says so and names the same disable and enable sequence. When the withdrawal fails part way, the rejecting policy stays and Ze asks again every route store that missed it; the commit reports nothing more when they all withdraw, and otherwise the error names each store whose routes stay and the same sequence. When the rejecting policy itself cannot be put back, the accepting one stays in effect and the error says so, with the same sequence. A session that went down while the ROUTE-REFRESH failed has the routes Graceful Restart kept for it purged |
| An Established EBGP peer loses its last accepting import policy | The session stays up, with or without Route Refresh. Ze pauses the session's input, withdraws in place every route it had admitted and the advertisements made from them, then resumes the input under the rejecting policy. The change needs a config transaction: a commit from the config editor is one, and a path without one refuses it before anything changes |
| Either import change on a peer that is not Established | Applied at once, and the peer's next session is admitted under the new policy. When the new policy rejects, routes Graceful Restart retained from the previous session are purged |
| A configured peer's `bus` delivery filter gains, loses or changes a receive-only endpoint edge (no send grant and no `bgp:open` reception change) | The peer keeps its session. An endpoint newly receiving from an up session receives a `state up` for the peer with reason `attached` before any message of the session. When its effective filter covers routes the peer sent and the peer already announced some, Ze sends one ROUTE-REFRESH per negotiated family so the endpoint learns them. A detached endpoint receives a `state down` for that peer alone, naming the still-running session as its `session-generation`, and one whose filter changed receives a down, then an up. When that endpoint is `bgp-rs`, the other peers lose the routes it forwarded from that peer (each is replaced by the best remaining route or withdrawn) even though the peer's session stays up |
| A `bus > endpoint` block stops an endpoint receiving `bgp:open` from a peer, for example with `message bgp:open { from ... }` | The peer keeps its session, and the endpoint receives a down, then an up, as for any other changed filter. An endpoint that starts receiving `bgp:open` this way restarts the session, because the OPEN it needs was already exchanged |
| A non-owner send plugin (such as `ddos-flowspec`) starts or stops during a reload without editing the peer's own `bus` filter | Existing BGP peers keep their sessions. The reactor publishes the updated delivery graph in place and revokes origin grants for the stopped plugin; an explicit `bus` filter edit that changes an existing participant's send edge still restarts the peer with Cease subcode 6 |
| The same change on a session that cannot catch the endpoint up | Session restarted with NOTIFICATION Cease subcode 6 (Other Configuration Change): the peer announced routes and did not advertise Route Refresh, or the filter covers routes Ze sent and Ze already advertised one, or the session reached Established while the reload ran |
| A peer gains, loses or edits a BFD opt-in (`connection bfd`) with no `strict true` before or after: added, removed, set `enabled false` or back, or its profile or mode changed | The peer keeps its session. An Established peer opens its BFD session at once; a removed or disabled opt-in releases it (when no other client holds that session, the BFD plugin puts it in AdminDown, RFC 5882 Section 8, see `bfd.md`); an edited opt-in releases the old session and opens one under the new profile. A peer that is not Established opens BFD when it next reaches Established |
| A BFD opt-in change with `strict true` before or after | Session restarted with NOTIFICATION Cease subcode 6: strict mode is announced in the OPEN and gates OpenConfirm, so only a new session can take it. The restart log names `BFD` |
| A dynamic group's template changed in a way a running session can take: a receive-only `bus` filter change, a filter chain, or a non-strict BFD opt-in | Every running dynamic peer of the group keeps its session and takes the change in place, with the same `state up` reason `attached`, ROUTE-REFRESH and restart cases as a configured peer (above), and the same import policy transitions and refusals. A refused import policy transition refuses the whole dynamic step before any dynamic peer is torn down. An import-chain edit applies to the routes received after the reload: a route the peer sent before it and that the new chain rejects stays in `show rib bgp | adj-rib-in` until the peer sends it again |
| A dynamic group's template changed in a way a running session cannot take | Each running dynamic peer of the group is torn down with NOTIFICATION Cease subcode 6 (Other Configuration Change) and is accepted under the new template when it reconnects |
| A dynamic group removed, or its range no longer covers a running dynamic peer | That peer is torn down with NOTIFICATION Cease subcode 3 (Peer De-configured) |
| A reload that fails after the dynamic groups were applied | The previous group set and every in-place change are restored. A dynamic peer the reload tore down is not rebuilt: it is accepted under the restored group when it reconnects |
| Plugin config changed | A plugin that registers config apply handlers takes the change at commit and restores its previous config if the commit fails. `policy` (`statement` and `defaults attribute`) and `bgp-filter-prefix`, `bgp-filter-aspath`, `bgp-filter-aspath-length`, `bgp-filter-community-match`, `bgp-filter-remove-private-as`, `bgp-filter-community`, `bgp-filter-family` and `bgp-filter-path-asn`: an edited, added or removed definition (`statement`, `prefix-list`, `as-path-list`, `as-path-length`, `community-match`, `remove-private-as`, `community` and a peer's community filter or blackhole agreement, `family-filter`, `defaults attribute`, `reject-asn`) applies to every UPDATE received or sent after the reload. On import, a stored route is not re-evaluated until the peer sends it again. On export, a committed edit reconciles previously advertised routes on every affected established peer and keeps sessions up, emitting updated UPDATEs when attributes change and withdrawals for routes now rejected. Ze does not send again a route it can tell the edit left as it was. During apply and rollback, `bgp-filter-community`, `bgp-filter-family`, `bgp-filter-remove-private-as`, `bgp-role` and `bgp-gr` (when `session advertise-llgr-stale` changes) emit `bgp:filter-definition-changed` synchronously (`phase: "apply"` or `"rollback"`) before they acknowledge, raising export watermarks so a held route or still-desired policy-withdrawn route reoffered on refresh (`ROUTE-REFRESH`, `clear bgp rib out`, stale readvertise) evaluates against the whole edited chain. Once the reload commits, those plugins emit `phase: "commit"` (narrowed to affected peers or groups where applicable) so the reactor reconciles affected established peers asynchronously. A rolled-back edit sends no UPDATEs and no withdrawals, with one exception for a route server or route reflector client ([BGP policy](../bgp-policy/index.md)), and unaffected peers get nothing. On explicit RS/RR destinations, ordinary received routes require `bgp-adj-rib-in` attached to their sources to re-evaluate, while FlowSpec and configured local routes reconcile without it. With `bgp-rs` as without it, a ROUTE-REFRESH from the receiving peer is answered from what Ze sent that peer, and Ze asks no other peer for its routes. `bgp-watchdog`: a pool entry the reload keeps stays announced or withdrawn as it was, an announced entry whose attributes changed is announced again with the new ones, an announced entry the reload removes is withdrawn, and a new entry starts as it would at startup. `bgp-healthcheck`: an unchanged probe keeps running, a removed or changed probe stops and withdraws its route without holding the commit, and a new or changed probe starts its checks after the stopped probe of the same name or group has withdrawn; a failed commit restarts the previous probes from INIT. `bgp-rib`: an edited `multipath maximum-paths` (back to 1 when removed; outside 1 to 256 the commit is refused), `multipath relax-as-path` or blackhole honoring rule reselects every stored prefix at the reload, without waiting for a new UPDATE, and a failed commit reselects under the previous rules; `as-notation` is recorded by the daemon when the reload commits. `bgp-role`: an edited `strict` takes effect at the peer's next OPEN, and a committed `export` or `upstream-asn` edit reconciles previously advertised routes on affected established peers and keeps sessions up; the role a peer declared in its OPEN, whether or not the peer has a `role` block, is forgotten only when a commit removes that peer (or, for a dynamic peer, its group), never by an edit elsewhere or a failed commit. A changed role value reaches the peer in the OPEN, as the capability row below says. `routing-table`: an edited table set is installed at commit, and `static` resolves a route's table against the tables of the same commit, so one commit can add a table and a route in it. `as112` and `geodns`: the edited `service as112` or `service geodns` config is installed at commit. A reload whose DNS listener (cleartext, DoT or DoH) cannot be bound, or whose DoT or DoH certificate cannot be loaded, fails, and the plugin keeps its previous config and listeners; at startup such a listener is logged and the others serve. A reload that leaves the DoT and DoH listeners unchanged keeps the certificate they serve even when it can no longer be loaded, and logs that; when they serve none, because their certificate did not load at startup, the reload fails until the certificate loads. The exception to keeping the previous listeners: when another process takes one of their ports while they are being bound again, the error names each listener that is not serving, the commit's rollback tries the previous config again, and if that also fails the plugin is restarted with the committed config. The reload's answer ends with one `Rollback:` line for each plugin that did not simply put its running config back, saying whether ze restarted it, refused to restart it (check `ze show system subsystem list` and the plugin's log lines; the refusal does not establish whether it is running), or could not restart it (the plugin is not running). A restarted plugin binds what it can, so a listener whose port is still in use stays down. Stop the program that holds the port, then restart that plugin with `ze request plugin restart <name>`. BGP sessions and other plugins keep running (see [plugins](../plugins/index.md)). Committing the running config again is no fix: it changes nothing, so no plugin receives it. as112 listens on port 53, so it reloads a listener change only where Ze may bind port 53. `dhcpserver`: a subnet whose prefix, ranges and static mappings are unchanged keeps its leases, even when its options or the PXE settings change; a subnet whose addresses change starts with no leases. A reload that names a `listen-interface` the server cannot bind fails, and the server keeps its previous config. `tftpserver`: `allow-from`/`deny-from` or referenced `policy address-group` edits swap atomically without rebinding or cutting transfers; other edits bind listeners again and cut a transfer already running, so the client fetches the file again under the new config. A reload that names a `listen-interface` the server cannot bind fails, and the server keeps its previous config. `imageserver`: `allow-from`/`deny-from` or referenced `policy address-group` edits swap atomically without rebinding or cutting downloads in flight; other edits replace the HTTP servers, which cuts a download in flight. A reload that names a `listen-interface` the server cannot resolve or bind fails, and the server keeps its previous config. The exception for these three servers is the one for DNS: when another process takes the port of a previous listener while it is being bound again, the listeners that bind serve, the error names each interface that is not serving, the commit's rollback tries the previous config again, and if that also fails the plugin is restarted with the committed config. The same `Rollback:` line and the same fix apply. For each of these, an edit elsewhere under `service` restarts nothing. `cos`: an edited `class-of-service` profile is installed at commit, and every existing VLAN unit whose maps change, because its profile or its own `ingress-qos-map` or `egress-qos-map` changed, is programmed with exactly the new maps; a unit whose maps are unchanged is left alone, and a failed commit programs the previous maps back. One commit can add a profile and a unit that uses it; removing a profile a unit still names is refused. A plugin that wants config but registers no apply handler, and does not declare that it applies nothing, refuses at config-verify every reload that changes a root it declares in `WantsConfig`: the commit fails, the running config stays in force, and the error names the plugin, the changed roots and the restart that delivers the change at startup (see `plugin-development/handlers.md`, "A plugin with no apply handler") |
| Static routes changed | New routes announced, old withdrawn |
| A peer capability ze builds into the OPEN itself changed | The peer's session restarts to renegotiate it, unless the change leaves what the two speakers negotiate the same, when the session takes it without a restart |
| A capability a plugin adds to the OPEN (`bgp-softver`, `bgp-hostname`, `bgp-role`, `bgp-llnh`, `bgp-gr`) added, changed or removed, a peer's `role` value included, or a peer added that carries one | The plugin answers the reload with its new declaration and ze installs it when the reload commits. A peer the reload adds sends its first OPEN with its capabilities. A running session whose capability changed restarts when its peer advertised that capability code, and otherwise keeps running and sends the new value in its next OPEN. A reload that does not commit puts the previous declaration back. Details are in [plugins](../plugins/index.md), "When a Reload Changes a Plugin's Capability" |
| A user given a new `plaintext-password` | Ze hashes the leaf during the load, and the user logs in with the new password |
| A user removed | The user stops authenticating at once on the web password, the web session cookie (`ze-session`), the looking-glass login form, HTTP Basic Auth, and `ze-lg-session` cookie, the SSH password, the SSH public key, `Bearer <user>:<pass>` over REST and gRPC, and `username`/`password` metadata on gNMI. Open gNMI `Subscribe` `STREAM` subscriptions and looking-glass `/lg/events` SSE streams for that local user terminate promptly without delivering post-reload updates |
| An API token added, rotated, or removed | The running REST and gRPC servers rebuild their credentials without rebinding |
| A web `certificate` reference changed | The listener serves the new chain on the next handshake with no rebind |
| A looking-glass `certificate` reference changed | The same, on the looking-glass listener. A name the new store does not define refuses the whole commit and puts the prior store back |
| A web or looking-glass `certificate` reference removed | The listener serves its self-signed certificate from the next handshake with no rebind, as a restart would. A looking glass running without a `database/` store has no self-signed certificate to return to: an entry that left `tls` unset serves plain HTTP from its next connection, with a warning, and when an entry says `tls true` the commit is refused, the web listener keeps the certificate of the running config even when the same commit changed it, and `ze init` then a restart lets the looking glass serve one |
| The `tls` leaf of a looking-glass `server` entry changed, or an entry added | The endpoint serves the new protocol, HTTPS or plain HTTP, from its next connection with no rebind, and a new entry is bound with the protocol it asks for. Open connections finish on the protocol they started with. A looking glass that served an entry over HTTP for want of a certificate serves it over HTTPS once the commit names one |

<!-- source: internal/component/config/transaction/orchestrator.go -- brokenRollbackLine -->
<!-- source: internal/component/plugin/server/register_plugin_restart.go -- handlePluginRestart -->
<!-- source: internal/component/cmd/show/system.go -- handleShowSystemSubsystemList -->
<!-- source: pkg/plugin/sdk/capability_declaration.go -- DeclareCapabilitiesFrom, composeCapabilityVerify -->
<!-- source: internal/component/plugin/server/config_tx_capabilities.go -- stageVerifiedCapabilities, installStagedCapabilities, restoreCapabilities -->
<!-- source: internal/component/bgp/reactor/peer_settings_negotiation.go -- pluginCapabilitiesKept, pluginCapabilityConfigSettings -->
<!-- source: internal/component/bgp/reactor/peer_settings_negotiation.go -- pluginDeclarationsKept -->
<!-- source: internal/component/bgp/reactor/reactor_api.go -- reactorAPIAdapter.ReloadRunning, withPeerEntries -->
<!-- source: internal/component/config/lg_transport.go -- ResolveEffectiveLG and the looking-glass certificate gate -->
<!-- source: cmd/ze/hub/lg_transport.go -- planLGTransports, the protocol of each looking-glass entry -->
<!-- source: cmd/ze/hub/listener_migrate.go -- checkLGTransport, updateLGTransport, applyLGPlan -->
<!-- source: internal/component/bgp/filterapi/definition_notice.go -- DefinitionPublisher.Publish, DefinitionPublisher.Committed, DefinitionTx -->
<!-- source: internal/component/bgp/reactor/reactor_filter_events.go -- onFilterDefinitionChanged -->
<!-- source: internal/component/bgp/reactor/policy_reload_reconcile.go -- runExportReconcileWorker, reconcilePeerExportPolicy, CompleteExportReconcileTx -->

Changing the export final decision reconciles advertisements without a new source UPDATE.
For ordinary destinations, the configured selecting owner reoffers its current
learned selections on the same session and waits for final writer receipts.
It uses no optional receive-store replay and never sends losing candidates.
Internal sessions distinguish learned and local routes: adding an accepting
export policy restores the retained learned selections, and removing it withdraws
those learned advertisements. The existing local/API/static/default/plugin
routes are neither withdrawn nor resent by that learned-only change. It is
settled when the reload applies and schedules no pass after the commit, so each
restored learned route is announced once.
A change to the local route disposition also reconciles configured static,
default and plugin routes. An original API input retained by an opted-in selecting
provider keeps its existing receipt. Ze offers the route of an API program that sends
directly to the neighbor again too, when the old policy rejected it and the new one
accepts it. The program does not have to announce it twice. Explicit RS/RR forwarding keeps its
legacy authorized retained-source replay. Ordinary families on that path need
`bgp-adj-rib-in` attached to their sources, while FlowSpec uses its currently
authorized selecting RIB paths and does not require the receive store.
Removing an accepting final does not reset the delivered static-route set. A
simultaneous static-route removal still sends its withdrawal. Only a transition
out of rejection requires restoration.
If reconciliation fails, static and dynamic reload transactions report the error
and restore the previous settings, including an apply that failed before the
journal recorded its inverse. If that restoration also fails, the affected
connection is retired rather than left advertising uncertain state.

Committed non-`final` export-policy edits (filter chains, built-in `next-hop:*`
steps, compiled conditions, or `defaults attribute`) and external egress
filter-definition edits also reconcile previously advertised routes on affected
established peers and keep sessions up. Synchronous apply and rollback
watermarks remain in force. Wire reconciliation runs asynchronously on the
reactor's export-reconcile worker only after the reload commits. The worker
reconciles configured static, default, and plugin routes, ordinary selected
destinations (`bgp-rib`), non-selected RS/RR destinations (`bgp-adj-rib-in` for
ordinary families plus FlowSpec, logging a warning with the `bgp-adj-rib-in`
fix when ordinary received routes cannot be re-evaluated without it), and
non-selected local `bgp-rib` `ribOut` entries. Import-policy edits remain
next-update-only, a rolled-back edit sends no UPDATEs or withdrawals (with the
exception for route server and route reflector clients in
[BGP policy](../bgp-policy/index.md)), unaffected peers get nothing, and fail-closed filter errors preserve held routes.
<!-- source: internal/component/bgp/reactor/policy_reload.go -- reconcileExportFinal, reconcileExportFinalKinds, replayNonSelectedRoutes, policyReplayOwner -->
<!-- source: internal/component/bgp/reactor/policy_reload_reconcile.go -- runExportReconcileWorker, reconcilePeerExportPolicy, reconcileLocalRIBOutExport, CompleteExportReconcileTx -->
<!-- source: internal/component/bgp/reactor/peer_static_wire.go -- reconcileConfiguredRoutes -->
<!-- source: internal/component/bgp/reactor/reactor_filter_events.go -- onFilterDefinitionChanged -->
<!-- source: internal/component/bgp/plugins/rib/rib_reconcile_local.go -- reconcileExportLocalCommand -->

The reload runs the same loader as daemon start, so it applies the password transform
with no branch of its own. Every load that hashes a leaf warns that the file still
holds the plaintext. Refer to
[Passwords in a config file](../authentication/index.md#passwords-in-a-config-file).
<!-- source: internal/component/config/loader.go -- LoadConfig calls ApplyPasswordHashing, warnPlaintextOnDisk -->

## Moving a Management Listener

A reload moves the web server, the looking glass, the MCP server, the gNMI server,
and the Prometheus exporter to a new address, port, or network instance with no
restart. Change the `ip`, `port`, or `network-instance` of a `server` entry
under `environment { web }`, `environment { looking-glass }`, `environment { mcp }`,
`environment { gnmi }`, or `telemetry { prometheus }`, then commit or reload. The
REST and gRPC listeners of `api-server` move the same way (with `network-instance`
supported on gRPC), and so do the SSH server's `server` entries under
`environment { ssh }`. Removing a `server` entry, setting `enabled false`, or
removing the service block closes every listener that a fresh start with that
configuration would not open, prints each closed listener, and keeps the server
alive with zero listeners so a later commit or confirmed-commit rollback reopens
it without a restart.
<!-- source: cmd/ze/hub/listener_migrate.go -- buildChanges, reloadListeners, setSSH, setGNMI, setPrometheus -->
<!-- source: internal/component/ssh/ssh.go -- Server.Reconfigure -->
<!-- source: internal/component/gnmi/server.go -- Server.Reconfigure -->
<!-- source: internal/component/telemetry/exporter/server.go -- Exporter.Reconfigure -->

```ze
environment {
    web {
        enabled true;
        server main {
            ip 127.0.0.1;
            port 9443;
        }
    }
}
```

| Step or case | What Ze does |
|--------------|--------------|
| New address | Ze binds the new address and serves on it before it closes the old one |
| Old address | It stops accepting new connections. A connection it already accepted stays open and is served to its end |
| Removed entry, `enabled false`, or removed block | Ze closes every listener that a fresh start with that configuration, environment variables, and CLI options would not open, prints each closed listener, and keeps the server alive with no listener so a later commit or rollback can reopen it |
| An address that is already in use | The bind fails, the reload fails, and the service keeps every listener it had |
| Another `network-instance` for a VRF-capable management listener | The listener moves to that [network instance](../configuration-model/index.md#network-instance-of-a-listener) (SSH, web, looking glass, gRPC, gNMI, MCP, and Prometheus), also when the address and the port stay the same. If the VRF device of the instance does not exist, the reload fails and the service keeps every listener it had |
| One service fails after another moved | Ze moves the services that already moved back to their old addresses (with waiting-for-device fallback on named instances so a lost VRF device never blocks rollback), and the whole reload fails |
| One service takes an address another gives up | Ze moves those two services last and logs `sequenced listener migration (brief gap expected)`. An address cannot be bound before it is released, so a bind that fails here fails the reload as above |
| The reload leaves a running MCP, REST or gRPC server without a credential to check | The reload is refused on any address, loopback included (a closed service with zero listeners is not refused for a missing login) |
| An enabled `environment mcp` block names a non-loopback address without TLS while MCP runs | The reload is refused, also when `--mcp` or `ze.mcp.listen` supplies the address MCP binds |
| A web server in insecure mode | The reload is refused if it would move that server to a non-loopback address |
| A looking glass | An unchanged `auth-mode open` looking glass can move to public listen addresses. A `secret` or `user` looking glass requires TLS on every non-loopback address |
<!-- source: internal/component/ssh/listener_open.go -- openListener, refuseAbsentDevice -->
<!-- source: internal/component/web/server.go -- WebServer.Reconfigure -->
<!-- source: internal/component/lg/server.go -- LGServer.Reconfigure -->
<!-- source: internal/component/gnmi/server.go -- Server.Reconfigure -->
<!-- source: internal/component/telemetry/exporter/server.go -- Exporter.Reconfigure -->
<!-- source: cmd/ze/hub/service_mcp.go -- mcpServerHandle.Reconfigure -->
<!-- source: cmd/ze/hub/listener_migrate.go -- migrateListeners, rollbackAppliedListeners, detectConflicts, checkReloadExposure, checkServiceExposure -->
<!-- source: cmd/ze/hub/mgmt_auth_reload.go -- checkMCPWrittenExposure -->

## BGP Globals

A reload applies a changed global `router-id` and global local AS
(`session { asn { local } }`). `show bgp` and the `ze_info` metric report the
new values. A peer whose effective BGP Identifier changes is restarted: ze
sends NOTIFICATION Cease "Other Configuration Change" and the next OPEN carries
the new Identifier (RFC 4271 Section 4.2). A peer that sets its own
`session { router-id }` keeps its session. A peer added at run time inherits
the new values. A changed `session { allow-shared-router-id }` applies to the
next OPEN and restarts no peer; `true` also clears the shared router-id
warnings. A reload that fails restores the previous values.
<!-- source: internal/component/bgp/reactor/reload_globals.go -- applyGlobalsJournaled -->
<!-- source: internal/component/bgp/reactor/reactor_api.go -- reconcilePeersJournaled -->

## What Requires Restart

| Change | Why |
|--------|-----|
| Hub listen address/port | Listener cannot be changed at runtime |
| SSH server settings other than its `server` addresses and `allow-from`/`deny-from` | A reload moves the SSH listeners (`Server.Reconfigure`) and swaps `allow-from`/`deny-from` (or referenced `policy address-group` members) atomically without rebinding; every other setting of `environment ssh` is read when the server is built. `system ssh heartbeat` needs no restart: Ze reads it for each [monitored commit](../config-editor/index.md#commit-monitored) |
| The web or MCP authentication MODE | Both choose it once, when they are built. A reload that asks for a different mode fails the whole commit before anything is applied (`enabled` on a running MCP server can be toggled live) |
| Running gNMI `auth-mode`, `secret`, `tls.cert`, or `tls.key` | A running gNMI server keeps its boot authentication and TLS settings until `ze` restarts. A reload that changes any of them is refused before PKI install or plugin apply, naming the changed leaf and the restart remedy (`cmd/ze/hub/mgmt_auth_reload.go` `checkGNMIAuthReload`). Listen addresses, `network-instance`, and config-driven `enabled` state reload live |
| Running looking-glass `auth-mode` or `secret` | A running looking glass keeps its boot `auth-mode` and `secret` until `ze` restarts. A reload that changes either is refused before PKI install or plugin apply, naming the changed leaf and the restart remedy (`cmd/ze/hub/mgmt_auth_reload.go` `checkLGAuthReload`). An unchanged `open`-mode looking glass can still migrate its listen addresses live |
| Adding, removing, or changing an external bus endpoint (`bus { endpoint <name> { external { run ... } } }`), including ExaBGP scripts run via `ze exabgp plugin` | External endpoint declarations and their YANG modules are fixed until `ze` restarts. The reload is refused under `doctor-config-reload-refused` |

A user removal governs NEW connections on every surface, and additionally
terminates open gNMI `Subscribe` `STREAM` subscriptions and looking-glass
`/lg/events` SSE streams promptly without delivering post-reload updates (the
same applies on local `UserGeneration` rotation or `login-service` exclusion).
An open SSH session and an open web UI SSE stream still survive user removal by
design, because an operator may be editing their own user. A session a remote
backend granted (RADIUS, TACACS+) is not revoked by the local user list, which
never authenticated it, and is re-checked only against its `login-service` set.
<!-- source: cmd/ze/hub/main_servers.go -- liveLocalUsers -->
<!-- source: cmd/ze/hub/mgmt_auth_reload.go -- checkGNMIAuthReload, checkLGAuthReload -->
<!-- source: internal/component/gnmi/auth.go -- Server.streamCallerAllowed -->
<!-- source: internal/component/lg/auth.go -- LGServer.callerSessionStillValid -->
<!-- source: internal/component/web/auth.go -- SessionStore.validateToken, webSession -->
<!-- source: internal/component/ssh/pubkey.go -- authenticatePublicKeyResult -->
<!-- source: cmd/ze/hub/ssh_heartbeat.go -- routerHeartbeat -->

## Error Handling

If the new configuration fails to parse:
- The daemon continues running with the previous configuration
- An error is logged with details about the parse failure
- No peers are affected

The same applies when the configuration parses, but a registered value validator
refuses one of its values (an IS-IS hostname outside 7-bit ASCII, an invalid
NET, an unregistered internal plugin name) or when a compiled-in plugin's
in-process verifier (`VerifyPluginConfigMapTransition`) refuses a candidate
root — including a root the reload adds whose plugin has not started yet (for
example, a `traffic control` `tbf` qdisc declaring a class). `Server.reloadConfig`
runs `config.VerifyPluginConfigMapTransition` before restarting any held-down
plugin or auto-loading any newly added plugin, raises `doctor-config-reload-refused`,
and refuses the reload with the same message `ze config validate` prints while
leaving the running configuration and running plugins untouched. There is no
override and no force flag. The message is
`reload error: reload: config validation failed: ...` (or the verifier refusal
directly) and names the section, the leaf and the rule. See "Upgrading from a
release that validated only on demand" in `docs/guide/configuration.md`. If Ze
started from an earlier configuration because startup refused the text, a
successful `ze signal reload` of the corrected configuration applies it without a
restart, clears `doctor-config-rescue`, and enables commits again.
<!-- source: internal/component/config/loader.go -- LoadConfig refuses through ValidateCustomSections -->
<!-- source: internal/component/plugin/server/reload.go -- Server.reloadConfig -->
<!-- source: internal/component/config/plugin_verify.go -- VerifyPluginConfigMapTransition -->
<!-- source: cmd/ze/hub/main_reload.go -- runReload loadErr branch, before ReloadConfig -->

A SIGHUP and a commit never undo each other. The reload stages its candidate
from the config source in one step, under the config lock every commit also
takes. A commit that staged first finishes, and the SIGHUP is refused with
`candidate config already staged`; a commit that finished first is in the
source the reload applies; a commit that starts while the reload's candidate
is staged is refused the same way. Send the refused SIGHUP, or retry the
refused commit, once the other has reported.
<!-- source: internal/component/config/storage/pointer.go -- StageSourceCandidate -->
<!-- source: cmd/ze/hub/main_reload.go -- stageSIGHUPCandidate -->

If a plugin reload fails:
- The daemon logs the error
- In-process BGP continues with the old plugin state

A reload whose filter chain names a plugin filter the plugin does not declare,
or one whose declared reads or sets the attachment refuses, is refused before
anything is applied, and the running configuration stays in force. When the
plugin is already running or is compiled into Ze, the chain is judged at config
load and the message names the chain, as in "A chain that names a plugin filter"
in `docs/guide/bgp-policy.md`. When the reload starts any other plugin, the
plugin's first stage judges it, and the message ends with `; the reload is refused and
the running config stays in force: correct the chain reference in the config,
or the plugin's filter declaration, then reload again`.
<!-- source: internal/component/bgp/config/external_filters.go -- checkExternalChainRefWith, judgeExternalChainRef -->
<!-- source: internal/component/plugin/server/startup_autoload.go -- reloadChainRefusal -->

## Signals

| Signal | Effect |
|--------|--------|
| `SIGHUP` | Reload configuration (add/remove/update peers) |
| `SIGTERM` / `SIGINT` | Graceful shutdown (NOTIFICATION Cease to all peers) |
| `SIGUSR1` | Dump status to stderr |
<!-- source: cmd/ze/hub/main.go -- signal.Notify for SIGINT/SIGTERM/SIGHUP -->

A SIGTERM that arrives while a reload is running does not cut it short. Shutdown
waits up to 3 seconds for the reload to report `sighup reload complete` or
`reload error: ...`, so the answer to a SIGHUP is never lost with the process. A
reload still running after those 3 seconds is canceled: the daemon prints
`shutdown: canceling config reload after 3s; waiting for cleanup`, then waits for
the canceled reload to release the daemon's resources before it exits.

A reload that a commit started (an SSH or web `commit`, an API full reload, a
managed commit) gets the same 3 seconds. A commit still running after them is
canceled, and the daemon waits for it to release the store before it exits. The
canceled commit rolls nothing back and restarts no plugin, because the daemon is
stopping every plugin anyway. Whoever issued it is answered:

```
the configuration change was interrupted because ze is stopping
ze ended the change before it was complete, so it may not be saved. After ze starts again, check the configuration it runs and commit the change again if it is missing
fix: show config running
```

A commit that arrives once shutdown has begun is refused with `daemon is
shutting down; config reload refused`: re-run it against the restarted daemon.

Shutdown also stands the config TRANSACTION down before it closes any plugin
connection. A closed connection is indistinguishable from a crashed plugin, so
closing first made the orchestrator elect a rollback and restart plugins the same
shutdown was about to kill, printing a burst of WARN lines saying plugins had
crashed when none had. The cancellation names shutdown as its cause, and a
transaction cancelled for that cause emits no abort and no rollback: there is no
running system left to restore. The wait is bounded at 3 seconds. Every other
cancellation still rolls back, including a reload that exceeds its own 30-second
deadline.
<!-- source: internal/component/config/transaction/orchestrator.go -- ErrShutdown cause handling -->
<!-- source: internal/component/plugin/server/reload.go -- stopTransaction before cleanup -->
<!-- source: cmd/ze/hub/main_reload.go -- awaitReloadWorker, reloadShutdownGrace -->
<!-- source: internal/component/bgp/reactor/signal.go -- SignalHandler, SIGUSR1 status dump -->

## Reload Workflow

1. Ze reads the config file from disk
2. Parses and validates against YANG schemas, then applies the registered
   `ze:validate` value validators. A refusal stops the reload here, before any
   diff is computed
3. Computes the diff between old and new config
4. For each removed peer: sends NOTIFICATION Cease, closes session
5. For each new peer: creates session, initiates connection
6. For each changed peer: tears down old session, starts new one
7. Plugins receive config-verify then config-apply callbacks
<!-- source: internal/component/bgp/config/resolve.go -- ResolveBGPTree -->
<!-- source: internal/component/bgp/reactor/config.go -- PeersFromTree, config diff -->

## The Order of a Commit

`commit` in the config editor and `ze signal reload` reach the same reload, so
the order below is the same for both. The editor sends the
`ze-plugin:system-daemon-reload` request over the daemon socket, and the daemon runs
the reload that SIGHUP runs.
<!-- source: internal/component/cli/reload.go -- newSocketReloadNotifier -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig, SetFullReloadFunc -->
<!-- source: cmd/ze/hub/main_reload.go -- newRequestReloadFunc, handleSIGHUPReload, signalReload, doReloadContext -->

Ze applies one commit in this order:

1. Ze reads and validates the whole new configuration. A refusal stops the
   commit here, and nothing on the host changes.
2. Sessions the new configuration removes are stopped.
3. Addresses the new configuration removes are taken off their interface.
4. Addresses the new configuration adds are put on their interface.
5. Sessions the new configuration adds are started.

Steps 2 to 5 hold because a session declares the local address it binds. Ze
keeps an address on the host until the last session bound to it is stopped. Ze
puts a new address on the host before it starts a session that binds it.
<!-- source: internal/component/config/transaction/depgraph.go -- addDerivedEdges -->

The commit bounds the interruption, with one exception:
[a policy drop that stays after a failed move](../policy-routing/index.md#a-commit-that-moves-an-interface).
The sessions stop, the addresses
change, and the sessions come back.

### Which Changes Interrupt a Session

| The change | The effect on a protocol bound to the address |
|------------|-----------------------------------------------|
| The interface MTU, or its description | No interruption. The address does not move |
| The address is removed, and the same commit removes the sessions on it or gives them another address | The sessions are stopped, in step 2. Those with another address start again in step 5 |
| The address is removed, and BGP still names it | The commit is refused. Read [the section below](#an-address-that-bgp-still-uses) |
| Any address is removed or moves, and a BGP peer has `connection local ip auto` | The session stops and starts again, because Ze cannot tell whether the kernel uses that address for it |
| A new address, with new sessions on it | The address is on the host before the first session starts |
| The address moves to another interface, or its prefix length changes | The BGP sessions bound to it stop in step 2 and start again in step 5, in one commit |
| The interface moves to another [network instance](../network-instances/index.md), or the `table` of its instance changes | Ze removes the addresses, moves the interface and adds the addresses again. The VLAN units on the same card can stop too, and a [policy route](../policy-routing/index.md#a-commit-that-moves-an-interface) on it drops the packets it matches meanwhile. A session or a service that works in the default instance only cannot use the interface afterwards |
<!-- source: internal/component/iface/instance_operation.go -- registerInstanceRules -->
<!-- source: internal/component/bgp/plugin/operation.go -- decomposeBGPOperations, peerBindingDisturbed, peerAddressConsumesInInstance -->
<!-- source: internal/component/bgp/config/local_address_removed.go -- verifyLocalAddressKept -->

The DHCP server is an example of a listener an address move does not reach at
all. It binds every address on one device rather than one address, so an address
that moves does not invalidate its socket.
<!-- source: internal/plugins/dhcpserver/socket_linux.go -- listenDHCP -->

The full order, with its reasons, is in
[Config apply ordering](https://github.com/ze-software/ze/blob/main/docs/architecture/config/apply-ordering.md).

### An Address That BGP Still Uses

Ze refuses a commit that takes an address off its interface while BGP names that
address. The running configuration and the sessions stay as they are:

```
bgp peer customer-a connection local ip: this commit removes 192.0.2.1 from interface uplink, and no other interface has it
the BGP session of customer-a uses this address and could not come back without it
fix: keep the address on an interface, or change the peer in the same commit: "set bgp peer customer-a connection local ip <address>" or "delete bgp peer customer-a"
```
<!-- source: internal/component/bgp/config/local_address_removed.go -- localAddressJudge.refusal, whyAndFix -->

The check covers `connection local ip` and `session link-local` of a peer, a group
and a peer of a group, and the `next-hop` of an aggregate. It refuses a commit that
deletes or disables the interface or the unit too, and one that moves the interface
to a [network instance](../network-instances/index.md): the first line then says so in
parentheses. A VRRP `virtual-address` counts as an address of its interface.
<!-- source: internal/component/bgp/config/register_interface_use.go -- localAddressUses -->
<!-- source: internal/core/networkinstance/instance_addresses.go -- AddressesOf, Fate -->

Every way to commit is judged alike: the editor, the web interface, the API, a
SIGHUP reload, `commit confirmed` and `rollback <N>`. These are not judged:

| Not judged | Why |
|------------|-----|
| `ze config validate <file>`, and the start of the daemon | There is one configuration, so nothing is removed from another |
| An address that no interface has in the configuration, such as a DHCP lease | The commit does not remove it |
| A peer with `auto`, no address, `0.0.0.0` or `::` | It is tied to no address |
| The return to the earlier configuration when a confirm window ends or you type `commit abort` | A return must always be possible |
<!-- source: internal/component/bgp/config/local_address_removed.go -- verifyLocalAddressKept -->

When the earlier configuration cannot be read, for example because a newer Ze no
longer knows one of its settings, Ze cannot tell what the commit removes. The editor
says so in a warning, and `commit now force` commits over it. A commit through the API
is accepted, and the warning is in the log with the code `config-plugin-verify`.
<!-- source: internal/component/config/previous_config.go -- ParsePreviousForValidation, logUncomparedCommit -->
<!-- source: internal/component/cli/validator.go -- ValidateTransition -->

## Best Practices

- Always validate before reload: `ze config validate config.conf`
- Use `ze config diff old.conf new.conf` to preview changes
- Run `ze cli -c "monitor bgp | limit event state"` during reload to watch sessions


## Related tasks

- [Confirm a commit](https://ze-software.net/release/master/guides/config-editor/#commit-confirmed) — Set a deadline for confirming remote changes.
- [Roll back a change](https://ze-software.net/release/master/guides/config-editor/#rollback) — Return to a previous configuration.
- [Bind a listener](https://ze-software.net/release/master/guides/configuration-model/#named-listeners) — Choose the addresses and ports Ze listens on.


## Feature overview

- [Configuration Reload](https://ze-software.net/release/master/features/#feature-reload) — Apply configuration changes while the daemon is running.


## Implementation evidence

- [Configuration Reload](https://ze-software.net/release/master/reference/feature-status/#feature-configuration-reload) — Check support, known limits and tests.
- [Graceful Listener Migration](https://ze-software.net/release/master/reference/feature-status/#feature-graceful-listener-migration) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
