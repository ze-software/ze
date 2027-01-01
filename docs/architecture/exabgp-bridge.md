# ExaBGP Compatibility Wrapper

The ExaBGP compatibility wrapper (`ze exabgp plugin`) runs an ExaBGP-API script
as an ordinary external Ze bus endpoint, translating between ExaBGP's line
protocol and Ze's native bus messages. There is no `exabgp { bridge }` config
root and no compiled-in internal bridge runner: each script is one bus endpoint
whose `external { run "ze exabgp plugin ..."; }` line carries its options and
whose `receive` / `send` blocks carry its peer and message scope. A standalone
stdin/stdout runner (`ze exabgp plugin <command>` started with no hub token)
also remains for operators testing a script by hand.

<!-- source: internal/plugins/exabgp/main.go -- Run, cmdPlugin, parsePluginArgs -->
<!-- source: internal/plugins/exabgp/main_sdk.go -- runSDKMode -->
<!-- source: internal/plugins/exabgp/bridgerun/fleet.go -- Fleet, Script, Broadcast -->

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| ExaBGP 4.2.25 and 5.0.15 serve `show neighbor` with three text modes. The 4.2.25 summary lists established peers. The 5.0.15 summary lists all reactor peers. An explicit `json` word in 5.0.15 requests an array of reactor peers regardless of mode or address. | https://github.com/Exa-Networks/exabgp ee02a9e87d3e0a10d33231bf9b67bc4c3a0e496b lib/exabgp/reactor/api/command/neighbor.py show_neighbor, https://github.com/Exa-Networks/exabgp b70054ffdf210e3a6001e1dd282d08309d4552dd src/exabgp/reactor/api/command/neighbor.py show_neighbor | verified: read the callback branches and their peer iterators at the 4.2.25 and 5.0.15 tags | 2026-12-03 |
| ExaBGP API 6 answers `peer show` with one JSON array for every mode. API 4 on the same daemon requests JSON with a trailing `json`. The API 6 array includes configured neighbors without a live peer and uses an `fsm` field for the FSM label of each live peer. | https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/reactor/api/__init__.py API._answers_in_json, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/reactor/api/command/neighbor.py _show_json, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/bgp/neighbor/neighbor.py NeighborTemplate.as_dict | verified: traced format selection and both configured-neighbor branches at the 6.0 compatibility pin | 2026-12-03 |
| ExaBGP 6.0 supplies `DISABLED` as the FSM label when the operator has disabled an Idle peer. ExaBGP 4.2.25 and 5.0.15 supply the FSM name in every case. | https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/reactor/peer/peer.py, https://github.com/Exa-Networks/exabgp b70054ffdf210e3a6001e1dd282d08309d4552dd src/exabgp/reactor/peer.py, https://github.com/Exa-Networks/exabgp ee02a9e87d3e0a10d33231bf9b67bc4c3a0e496b lib/exabgp/reactor/peer.py | verified: compared the expressions that supply the FSM label to the neighbor template | 2026-12-03 |
| The legacy `configuration` text reply can include the configured MD5 password and omits static routes. | https://github.com/Exa-Networks/exabgp ee02a9e87d3e0a10d33231bf9b67bc4c3a0e496b lib/exabgp/bgp/neighbor.py Neighbor.__str__, https://github.com/Exa-Networks/exabgp b70054ffdf210e3a6001e1dd282d08309d4552dd src/exabgp/bgp/neighbor.py Neighbor.__str__ | verified: followed the configuration callback through the string renderer and checked the route and MD5 branches | 2026-12-03 |
| A bare ExaBGP 6.0 `peer show` can enumerate all configured neighbors. An explicit API 6 selector is resolved against the requesting service's peers. | https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/reactor/api/dispatch/v6.py dispatch_v6, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/reactor/api/command/neighbor.py _selected | verified: traced dispatch with and without a peer selector | 2026-12-03 |
| ExaBGP 5.0.15 and 6.0 report message counts by kind and direction and reset them when the session closes. The 6.0 neighbor view also reports cumulative received and withdrawn NLRI counts for the session. | https://github.com/Exa-Networks/exabgp b70054ffdf210e3a6001e1dd282d08309d4552dd src/exabgp/reactor/peer.py Peer.cli_data Peer._close, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/reactor/peer/peer.py Peer.cli_data Peer._close | verified: traced the per-kind reads and reset branches in both releases | 2026-12-03 |
| ExaBGP 5.0.15 and 6.0 use a bare array for a JSON neighbor reply, with a top-level up/down state and a separate FSM label in each live row. The default plain acknowledgment follows the array on its own line. | https://github.com/Exa-Networks/exabgp b70054ffdf210e3a6001e1dd282d08309d4552dd src/exabgp/reactor/api/command/neighbor.py show_neighbor, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e tests/api_daemon.py Daemon.send | verified: captured 5.0.15 callback output and 6.0 script replies in the pinned command harness with a synthetic established and down peer | 2026-12-03 |
| ExaBGP 5.0.15 and 6.0 derive JSON up/down from nonzero whole-second uptime. When the peer is down, their duration field is the last reset time minus peer creation time. | https://github.com/Exa-Networks/exabgp b70054ffdf210e3a6001e1dd282d08309d4552dd src/exabgp/reactor/peer.py Peer.cli_data, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/reactor/peer/peer.py Peer.cli_data | verified: read the duration producer and followed its values into NeighborTemplate.as_dict in both releases | 2026-12-03 |
| Ze uses canonical bus paths for named and grouped peers. The delivery graph drops the secondary IP path from both peers when two peers share an IP address. | internal/component/bgp/reactor/delivery_graph.go deliveryPeerPathForSettings dedupSecondaryPaths | verified: read the path derivation and the collision branch that removes the secondary path | 2026-12-03 |
| The server's graph preview reads bus configuration and endpoint declarations. During a reload those configuration inputs can be from a candidate that the daemon has not applied. | internal/component/plugin/server/delivery_graph.go PreviewDeliveryGraph SetBusConfigTree busEndpointInputs, internal/component/plugin/server/reload.go | verified: traced the preview input reads and the reload branches that install and restore candidate inputs | 2026-12-03 |
| ExaBGP 6.0 keeps the routes an API command announces in the outgoing table of each neighbor the command matches, and a new session of that neighbor is sent every route the table holds. | https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/configuration/configuration.py announce_route, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/rib/outgoing.py reset replace_restart, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/reactor/peer/peer.py Peer._restore_outgoing_rib | verified: read announce_route adding the route to the outgoing table of each matching neighbor, the comment and body of reset, and replace_restart adding every cached route again, which Peer._main reaches through _restore_outgoing_rib, at the 6.0 compatibility pin | 2026-12-04 |
| ExaBGP 5.0.15 sends a neighbor's new session every route its outgoing table holds. | https://github.com/Exa-Networks/exabgp b70054ffdf210e3a6001e1dd282d08309d4552dd src/exabgp/rib/outgoing.py reset replace_restart, https://github.com/Exa-Networks/exabgp b70054ffdf210e3a6001e1dd282d08309d4552dd src/exabgp/reactor/peer.py Peer._main | verified: read replace_restart adding every cached change again and its call in Peer._main at the 5.0.15 tag | 2026-12-04 |
| ExaBGP 4.2.25 sends a neighbor's new session the routes its outgoing table holds. | https://github.com/Exa-Networks/exabgp ee02a9e87d3e0a10d33231bf9b67bc4c3a0e496b lib/exabgp/rib/outgoing.py reset, https://github.com/Exa-Networks/exabgp ee02a9e87d3e0a10d33231bf9b67bc4c3a0e496b lib/exabgp/reactor/peer.py Peer._reset | unverified: reset carries the comment that it will resend all the routes once we reconnect and Peer._reset calls it, but the code that queues the cached routes again was not traced; reading updates and cached_changes of lib/exabgp/rib/outgoing.py at the 4.2.25 tag settles it | 2026-12-04 |
| ExaBGP 6.0 decides what happens to the routes of a helper that exited in this order: the on-exit word of its process block when one is written, then keep for a helper held to API 4, then withdraw for a helper held to API 6 and for one whose API is undecided. | https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/reactor/api/processes.py _on_exit _queue_exit | verified: read both functions at the 6.0 compatibility pin; _queue_exit hands the exit to the reactor only when the answer is withdraw | 2026-12-04 |
| ExaBGP 4.2.25 and 5.0.15 hold no on-exit word, no exit marker and no withdrawal of a helper's routes: the rule that decides what happens to an exited helper's routes exists from 6.0 only. | https://github.com/Exa-Networks/exabgp ee02a9e87d3e0a10d33231bf9b67bc4c3a0e496b lib/exabgp/reactor/api/processes.py, https://github.com/Exa-Networks/exabgp b70054ffdf210e3a6001e1dd282d08309d4552dd src/exabgp/reactor/api/processes.py | verified: searched lib/exabgp at the 4.2.25 tag and src/exabgp at the 5.0.15 tag for the exit marker EXITED, for withdraw_owner and for the word on-exit, and found none of the three | 2026-12-04 |
| ExaBGP has no syntax that deactivates a configuration statement: no source file of the 4.2, 5.0 or 6.0 line holds the word `inactive`. Ze's reader of an ExaBGP file is its own configuration parser over the ExaBGP schema, and that parser reads Ze's `inactive:` prefix in every schema. So a file ExaBGP accepts never carries a deactivated statement, and only a file edited by hand with Ze's prefix does. | https://github.com/Exa-Networks/exabgp b2ae4b7a9cfdf91e08c88b90929c23e8adba1649 lib/exabgp, https://github.com/Exa-Networks/exabgp 5424eecabd74772c5ca69b3aaeaa21013e51a313 src/exabgp, https://github.com/Exa-Networks/exabgp 924d9b4059cc684dc56f23f3d53145280717ec2a src/exabgp, internal/exabgp/migration/schema.go ParseExaBGPConfig, internal/component/config/parser.go Parser.Parse | verified: searched the three source trees at those commits for `inactive`, in any case, and found no file; read ParseExaBGPConfig calling config.NewParser on the ExaBGP schema, and the parser's handling of the prefix at the top level, which no schema switches off. What ExaBGP answers to a file that holds the prefix was not run | 2026-12-05 |
| ExaBGP 6.0 sends a neighbor no route it received from another neighbor: a received route is written to the incoming table of the neighbor it came from, and the writers of an outgoing table that were read take a configured route or an API command. | https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/reactor/peer/handlers/update.py _apply, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/configuration/configuration.py announce_route, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/reactor/peer/peer.py Peer._restore_outgoing_rib Peer._apply_reload | verified: read _apply writing rib.incoming alone, and searched src/exabgp at the 6.0 compatibility pin for outgoing.add_to_rib and outgoing.replace_; the callers are in configuration/configuration.py, configuration/setup.py, configuration/grammar/install.py, application/encode.py and reactor/peer/peer.py. announce_route and the two in peer.py were read and take an API route or the configured routes; the callers in the configuration parser and the encode tool were not read, and a writer that reaches an outgoing table under another name was not searched for | 2026-12-04 |
| ExaBGP 6.0 create neighbor and peer create take the api word any number of times, each followed by a process name, and record those names as the api processes of the neighbor they create. | https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/reactor/api/command/peer.py _parse_neighbor_params _build_neighbor neighbor_create | verified: read the api branch of _parse_neighbor_params collecting each name, the assignment of that list to the neighbor's api processes in _build_neighbor, and neighbor_create passing one to the other, at the 6.0 compatibility pin | 2026-12-04 |
| ExaBGP sends an End-of-RIB marker for every explicit `announce eor` command from a helper script, including after the session's initial-sync marker. | https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/reactor/api/command/announce.py announce_eor | unverified: cited by reactor_api_forward.go AnnounceEOR comment; reading announce_eor at the 6.0 compatibility pin settles whether any per-session dedup exists | 2026-12-06 |
| ExaBGP neighbor `family` configuration defaults to all known families when omitted or written as `family { all; }`, and restricts announced families to those explicitly listed otherwise. | https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/configuration/neighbor/family.py | unverified: inferred from test/exabgp-compat/etc corpus and migrate_bus.go; reading neighbor/family.py at the 6.0 compatibility pin settles the exact default family set | 2026-12-06 |
| ExaBGP ignores `auto-flush false` since 4.0.4 (commit d337e1519 deleted the only reader of `neighbor.flush` in `peer.py`) and sends every announced route at once; 4.2.25, 5.0.1 and 6.0 only parse, compare and print `auto-flush`, and `flush adj-rib out` resends the outgoing RIB without releasing held routes. | https://github.com/Exa-Networks/exabgp d337e1519 lib/exabgp/reactor/peer.py, https://github.com/Exa-Networks/exabgp ee02a9e87d3e0a10d33231bf9b67bc4c3a0e496b lib/exabgp/reactor/peer.py, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/reactor/peer/peer.py | verified: checked commit d337e1519 and searched 4.2.25, 5.0.1 and 6.0 pin for neighbor.flush readers on 2026-10-23 (recorded in spec-exabgp-bridge-refuses-untranslated A-3) | 2026-10-23 |
| ExaBGP 4.2, 5.0 and 6.0 parse parenthesized ASN lists such as `as-path ( 3 4 )` and `as-path [ 65001 ] ( 65002 65003 )` into BGP AS_SET segments in route announcements. | https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/configuration/static/parser.py as_path | unverified: observed in ExaBGP API syntax and old_allowed_test.go; reading static/parser.py as_path at the 4.2, 5.0 and 6.0 pins settles every accepted bracket/parenthesis form | 2026-12-06 |
| ExaBGP 4.2, 5.0 and 6.0 accept nameless `l2vpn { vpls { ... } }` blocks (each appending a separate route), repeated `flow { route <name> { ... } }` blocks (each appending a separate route), and recursive `inherit` merging of neighbor and template sections; on scalar conflicts 4.2 and 5.0 `Scope.transfer` let the template win whereas 6.0 `resolve.py` keeps the neighbor's value. | https://github.com/Exa-Networks/exabgp b70054ffdf210e3a6001e1dd282d08309d4552dd src/exabgp/configuration/l2vpn/vpls.py ParseVPLS.pre, https://github.com/Exa-Networks/exabgp b70054ffdf210e3a6001e1dd282d08309d4552dd src/exabgp/configuration/flow/route.py ParseFlowRoute.pre, https://github.com/Exa-Networks/exabgp b70054ffdf210e3a6001e1dd282d08309d4552dd src/exabgp/configuration/core/scope.py Scope.transfer, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/configuration/grammar/tree/l2vpn.py VPLS_BLOCK, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/configuration/grammar/tree/flow.py ROUTE_BLOCK, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/configuration/grammar/tree/resolve.py | verified: read during the 2026-12-05 migration survey cited by spec-exabgp-bridge-refuses-untranslated | 2026-12-05 |
| ExaBGP's neighbor option `md5-ip` is a local address that defaults to `local-address`. ExaBGP 4.2, 5.0 and 6.0 connect from it and bind the neighbor's `listen` port on it, and install the MD5 key for the peer-address. They accept a connection only when it arrives on `local-address`. They take an unset router-id from an IPv4 `local-address`, and `next-hop self` from `local-address` for a route of its address family. For an IPv4 route on an IPv6 neighbor, `next-hop self` is the router-id. With `local-address auto`, 5.0 and 6.0 ignore `md5-ip`, and 4.2 refuses the configuration. | https://github.com/Exa-Networks/exabgp b2ae4b7a9cfdf91e08c88b90929c23e8adba1649 lib/exabgp/reactor/protocol.py Protocol.connect, https://github.com/Exa-Networks/exabgp b2ae4b7a9cfdf91e08c88b90929c23e8adba1649 lib/exabgp/reactor/listener.py Listener._listen Listener.new_connections, https://github.com/Exa-Networks/exabgp b2ae4b7a9cfdf91e08c88b90929c23e8adba1649 lib/exabgp/reactor/loop.py Reactor.run, https://github.com/Exa-Networks/exabgp b2ae4b7a9cfdf91e08c88b90929c23e8adba1649 lib/exabgp/configuration/neighbor/__init__.py ParseNeighbor.post, https://github.com/Exa-Networks/exabgp b2ae4b7a9cfdf91e08c88b90929c23e8adba1649 lib/exabgp/bgp/neighbor.py Neighbor.ip_self, https://github.com/Exa-Networks/exabgp 7a5713051a336eb8d85e3bb4d838f9307f631f71 src/exabgp/reactor/protocol.py Protocol.connect, https://github.com/Exa-Networks/exabgp 7a5713051a336eb8d85e3bb4d838f9307f631f71 src/exabgp/reactor/listener.py Listener._listen Listener.new_connections, https://github.com/Exa-Networks/exabgp 7a5713051a336eb8d85e3bb4d838f9307f631f71 src/exabgp/reactor/loop.py Reactor._listen_for_neighbors, https://github.com/Exa-Networks/exabgp 7a5713051a336eb8d85e3bb4d838f9307f631f71 src/exabgp/configuration/neighbor/__init__.py ParseNeighbor._post_neighbor, https://github.com/Exa-Networks/exabgp 7a5713051a336eb8d85e3bb4d838f9307f631f71 src/exabgp/bgp/neighbor.py Neighbor.infer Neighbor.ip_self, https://github.com/Exa-Networks/exabgp d998c361b08acb7f6e5f2326bc9eea77ce06a646 src/exabgp/reactor/protocol.py Protocol.connect, https://github.com/Exa-Networks/exabgp d998c361b08acb7f6e5f2326bc9eea77ce06a646 src/exabgp/reactor/listener.py _matches, https://github.com/Exa-Networks/exabgp d998c361b08acb7f6e5f2326bc9eea77ce06a646 src/exabgp/reactor/loop.py Reactor._listen_for_neighbors, https://github.com/Exa-Networks/exabgp d998c361b08acb7f6e5f2326bc9eea77ce06a646 src/exabgp/bgp/neighbor/session.py Session.infer Session.ip_self | verified: read the connect, listen and connection matching code and the defaults of both addresses at those commits. Nothing was run | 2026-12-18 |
| Only `host:<location>` in ExaBGP's `log.destination` names a syslog server, and the help text of 4.2, 5.0 and 6.0 says so. 6.0 sends to it over UDP: it keeps a port written after the address, takes 514 without one, and needs brackets round an IPv6 address that has a port. With a location it cannot use, 6.0 warns and logs to stdout. 4.2 always sends to port 514 and reads all the text after `host:` as the host, so a written port breaks the address. 5.0 sends nothing: it writes to a file with the name `host:<location>`. | https://github.com/Exa-Networks/exabgp b2ae4b7a9cfdf91e08c88b90929c23e8adba1649 lib/exabgp/logger.py Logger.restart, https://github.com/Exa-Networks/exabgp f53e362b92e65bb7f6d428af8f03630b9cc93ea2 src/exabgp/logger/option.py option.load option.setup, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/logger/option.py option.load option._setup_remote_syslog, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/logger/handler.py remote_syslog_address | verified: read how each version reads the value and opens its log, 4.2 and 5.0 at those commits and 6.0 at the main branch commit 0c8883e95c34128396e9781e57022ad9c18889fb, whose remote syslog code the compatibility pin contains. Nothing was run | 2026-12-22 |
| ExaBGP 4.2 removes the space at both ends of the text after `host:` in `log.destination`, so `host: 192.0.2.1` and `host:192.0.2.1` name the same syslog server. | https://github.com/Exa-Networks/exabgp b2ae4b7a9cfdf91e08c88b90929c23e8adba1649 lib/exabgp/logger.py Logger.restart | verified: read the value given to the syslog handler at that commit. Nothing was run | 2026-12-23 |
| The other values of ExaBGP's `log.destination`: `stdout`, the default, and `stderr` are streams, and `syslog` is the local syslog daemon. An address, a name or `localhost` without `host:` is a file of that name in 4.2, and a warning and then stdout in 5.0 and 6.0. An empty value is the local syslog daemon in 4.2, and a warning and then stdout in 5.0 and 6.0. `file:<path>`, and a value that begins with `/` or `~`, is the file at that path in 5.0 and 6.0. The letter case counts: `STDOUT` and `HOST:` are none of these. | https://github.com/Exa-Networks/exabgp b2ae4b7a9cfdf91e08c88b90929c23e8adba1649 lib/exabgp/logger.py Logger.restart, https://github.com/Exa-Networks/exabgp f53e362b92e65bb7f6d428af8f03630b9cc93ea2 src/exabgp/logger/option.py option.load option.setup, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/logger/option.py option.load | verified: read how each version reads the value and opens its log, 4.2 and 5.0 at those commits and 6.0 at the main branch commit 0c8883e95c34128396e9781e57022ad9c18889fb. Nothing was run | 2026-12-23 |
| ExaBGP reads its environment file with Python's configparser, and one rule holds for every key. The section is `[exabgp.<name>]`, where the letter case counts. In the key it does not. The first `=` or `:` ends the key. A line that begins with `#` or `;` is a comment. A line indented deeper than the key above it continues that key's value. From the value ExaBGP removes the space around it, then every `'` and `"` at either end. The files ExaBGP writes itself hold text in single quotes, and with the default settings the file that 6.0 writes holds `pid = ''`. | https://github.com/Exa-Networks/exabgp b2ae4b7a9cfdf91e08c88b90929c23e8adba1649 lib/exabgp/configuration/environment.py _env environment.unquote, https://github.com/Exa-Networks/exabgp f53e362b92e65bb7f6d428af8f03630b9cc93ea2 src/exabgp/environment/environment.py Env.setup Env.iter_ini, https://github.com/Exa-Networks/exabgp f53e362b92e65bb7f6d428af8f03630b9cc93ea2 src/exabgp/environment/parsing.py unquote, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/environment/config.py Environment.setup Environment.iter_ini DaemonSection ConfigOption.parse | verified: read the reader and the writer of each version, 4.2 and 5.0 at those commits and 6.0 at the main branch commit 0c8883e95c34128396e9781e57022ad9c18889fb. The rules of configparser were run in Python 3.14. ExaBGP itself was not run | 2026-12-23 |
| A `#` after a value in ExaBGP's environment file starts a comment in 6.0 only, when a space stands before it. 6.0 cuts the value there before it removes the quotes, so it cuts inside quotes too. 4.2 and 5.0 on Python 3 keep the text as part of the value. A `;` after a value is part of it in all three on Python 3. | https://github.com/Exa-Networks/exabgp b2ae4b7a9cfdf91e08c88b90929c23e8adba1649 lib/exabgp/configuration/environment.py _env, https://github.com/Exa-Networks/exabgp f53e362b92e65bb7f6d428af8f03630b9cc93ea2 src/exabgp/environment/environment.py Env.setup, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/environment/config.py Environment.setup | verified: read the arguments each version gives configparser, at those commits, and ran configparser of Python 3.14 with them. ExaBGP itself was not run | 2026-12-23 |
| A key that ExaBGP's environment file does not hold keeps its default: `log.enable` is true, and `log.destination` is `stdout`. A key with nothing after the `=`, or with quotes alone, is an empty value and not the default. A boolean is true for `1`, `yes`, `on`, `enable` and `true`, in any letter case, and false for every other text, the empty one included. | https://github.com/Exa-Networks/exabgp b2ae4b7a9cfdf91e08c88b90929c23e8adba1649 lib/exabgp/configuration/environment.py _env environment.boolean, https://github.com/Exa-Networks/exabgp b2ae4b7a9cfdf91e08c88b90929c23e8adba1649 lib/exabgp/configuration/setup.py, https://github.com/Exa-Networks/exabgp f53e362b92e65bb7f6d428af8f03630b9cc93ea2 src/exabgp/environment/parsing.py boolean, https://github.com/Exa-Networks/exabgp f53e362b92e65bb7f6d428af8f03630b9cc93ea2 src/exabgp/environment/setup.py, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/environment/config.py ConfigOption.parse, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/environment/parsing.py | verified: read the defaults and the boolean reader of each version, 4.2 and 5.0 at those commits and 6.0 at the main branch commit 0c8883e95c34128396e9781e57022ad9c18889fb. ExaBGP itself was not run | 2026-12-23 |
| Only `log.enable` turns ExaBGP's log off. With it false, 4.2 opens no destination, and still prints the lines of the sources that have no topic key to its standard output. 5.0 and 6.0 open it, 6.0 sends nothing its programs log, and 5.0 still sends the lines of the sources that have no topic key. `log.all`, `log.level` and the topic keys choose lines and never turn the whole log off, and `log.all` does not bring back a log that `log.enable` turned off. | https://github.com/Exa-Networks/exabgp b2ae4b7a9cfdf91e08c88b90929c23e8adba1649 lib/exabgp/logger.py Logger.__init__ Logger.restart Logger._report, https://github.com/Exa-Networks/exabgp f53e362b92e65bb7f6d428af8f03630b9cc93ea2 src/exabgp/logger/option.py option.load option.setup option.log_enabled, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/logger/option.py option.load | verified: read which keys each version consults before it writes a line, 4.2 and 5.0 at those commits and 6.0 at the main branch commit 0c8883e95c34128396e9781e57022ad9c18889fb. ExaBGP itself was not run | 2026-12-23 |
| ExaBGP 4.2.25 (`ParseNeighbor.known`, same as 5.0.15 minus `source-interface`), 5.0.15 (`ParseNeighbor.known`), and 6.0 (`LEAVES`, `SECTIONS`) declare neighbor options `connect` and `listen` (ports 1-65535), `outgoing-ttl` and `incoming-ttl` (0-255 or `false`, `disable`, `disabled`), `md5-base64` (boolean; 4.2 and 5.0 also accept `auto`, 5.0 enforces `MAX_MD5_PASSWORD_LENGTH = 80`, while 6.0 removes `auto` with `MD5_BASE64_AUTO_REMOVED`), `peer-address` (`<ip>[/<mask>]`), `rate-limit` (0 or `disable`, `disabled`, or positive integer), `adj-rib-in`, and `adj-rib-out`; 5.0.15 and 6.0 add `source-interface`, and 6.0 adds `flow-validation` (`disable`, `enable`, `relaxed`), `route-target-filter`, `role` (`local`, `strict` and `add-meta` taking `enable` or `disable`, and `otc` refused via `ROLE_OTC_REMOVED`), `confederation` (`identifier`, `members`), and `tcp-ao` (`keyid`, `algorithm`, `password`, `base64`). ExaBGP 5.0.15 and 6.0 send `GTSM_SENDING_TTL` (255) via `sending_ttl` when `incoming-ttl` is non-zero (1-255) and `outgoing-ttl` is unset, zero, or disabled. ExaBGP 6.0 neighbor booleans accept `BOOLEAN_TRUE` (`true`, `enable`, `enabled`, `yes`, `1`), `BOOLEAN_FALSE` (`false`, `disable`, `disabled`, `no`, `0`), and a bare flag as true (`boolean(True)`). None of 4.2.25, 5.0.15, or 6.0 declares a `ttl-security` neighbor option. | https://github.com/Exa-Networks/exabgp ee02a9e87d3e0a10d33231bf9b67bc4c3a0e496b lib/exabgp/configuration/neighbor/__init__.py ParseNeighbor.known, https://github.com/Exa-Networks/exabgp b70054ffdf210e3a6001e1dd282d08309d4552dd src/exabgp/configuration/neighbor/__init__.py ParseNeighbor.known, https://github.com/Exa-Networks/exabgp b70054ffdf210e3a6001e1dd282d08309d4552dd src/exabgp/reactor/network/tcp.py GTSM_SENDING_TTL sending_ttl, https://github.com/Exa-Networks/exabgp b70054ffdf210e3a6001e1dd282d08309d4552dd src/exabgp/reactor/network/outgoing.py Outgoing._setup, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/configuration/grammar/tree/neighbor.py LEAVES SECTIONS MD5_BASE64 MD5_BASE64_AUTO_REMOVED, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/configuration/grammar/tree/session.py BOOLEAN_TRUE BOOLEAN_FALSE ROLE CONFEDERATION TCP_AO ROLE_OTC_REMOVED, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/configuration/grammar/types/network.py PORT TTL RATE_LIMIT IP_RANGE, https://github.com/Exa-Networks/exabgp f9bfb853b924e97deba646b0bd50693ab07c4f3e src/exabgp/reactor/network/tcp.py GTSM_SENDING_TTL sending_ttl | verified: read the neighbor option tables, block grammars, value parsers, and GTSM sending_ttl helpers directly in the 4.2.25, 5.0.15, and 6.0 compatibility-pin source files | 2026-12-27 |

ExaBGP logging compatibility (`internal/exabgp/topics` <!-- doc-links: ignore (internal/exabgp/topics was intentionally dropped) --> and `[exabgp.log]`
env-file translation) is dropped: `ze exabgp migrate --env` emits
`# log.<key> = <value> -- no longer supported` comments for all `[exabgp.log]`
keys rather than mapping ExaBGP log topics or destinations into Ze's logging
configuration. Non-logging ExaBGP compatibility keys such as `exabgp.api.ack`
and `exabgp.api.version` remain preserved (`docs/architecture/config/environment.md`,
`Design decisions`).
<!-- source: internal/exabgp/migration/env.go -- MapEnvToZe -->
<!-- test: internal/exabgp/migration/env_log_drop_wiring_test.go TestMigrateEnvDropsExaBGPLogCompatibility -->

## The bridge translates in two directions

An ExaBGP script writes text commands down to ze, and ze sends events up to the
script. Each direction has its own translator.

Down, `TranslateLine` reads one ExaBGP line and writes one ze CLI command.
`neighbor <address> announce route <prefix> next-hop <nh>` becomes
`send bgp <address> update text nhop <nh> nlri add <prefix>`.
Twelve sites in `bridge_command.go` build a command of the shape
`send bgp <selector> update text ...`, where the selector is one address or `*`.

`TranslateLine` answers a `Translation`, not a string. It carries the command,
the selector that command addresses, and whether the command puts an UPDATE on a
wire. The caller flushes with that selector. It does not read the selector back
out of the command, and the next section says what that cost.

Up, `bridge_event.go` reads one ze event into a `bridge.Event`. Each encoder
renders that. `exabgpJSON` writes one JSON object per event, in envelope version
6.0.0. `AppendText` writes ExaBGP's one-event-per-line text. The wrapper's
`--encoder` flag on the endpoint's `run` line (written by `ze exabgp migrate`
from the ExaBGP process's `encoder` leaf) decides which one it gets.

Every JSON line's `neighbor` states `address` and `asn`, both halves, and
`router-id` when the session has one. Only a BGP message (open, update,
notification, keepalive, route-refresh) states its `direction`: a state, an FSM
change, a signal and the negotiated block do not travel, and ExaBGP 6.0 writes
no `direction` on them (`Response.JSON._neighbor` is handed `None` for each).
API 4 lines follow 6.0 here, so a 4.2 helper meets the `router-id` that 5.0
and 6.0 write and 4.2 did not.

`asn.peer` is the remote AS ze named. While a dynamic peer's AS is not yet
negotiated ze omits `remote.as`, and the bridge writes `0`, the value ExaBGP
writes for a `peer-as auto` neighbor (`exabgp-differences.md`, "A peer AS not
yet known").

<!-- source: internal/exabgp/bridge/bridge_event.go -- exabgpEnvelope -->

`marshalExabgpJSON` serializes the JSON object in ExaBGP's own spacing,
`{ "key": value, "key": value }` and `[ a, b ]`, on both the fleet and the
single-event path. ExaBGP builds its JSON by hand that way, and scripts match on
substrings of it: upstream's api-rr script tests `'"nlri": "192.168.0.0/32"'`,
which Go's compact form never contains.

<!-- source: internal/exabgp/bridge/bridge_event_json.go -- marshalExabgpJSON -->

An `announce route-refresh <afi> <safi>` line becomes `request peer <selector>
refresh <afi>/<safi>`, which sends the peer a ROUTE-REFRESH (RFC 2918 Section 3).
It is read before the route forms, whose `announce route` prefix would otherwise
take it as a route.

<!-- source: internal/exabgp/bridge/bridge_route_forms.go -- convertRouteRefresh -->

An `announce eor <afi> <safi>` line becomes `update text mp <family> eor`
(`update text nlri eor` for IPv4 unicast). A bare `announce eor` is IPv4 unicast
alone, because ExaBGP's `api_eor` answers `Family(AFI.ipv4, SAFI.unicast)` when
no family token follows; any other token count is refused. Each line sends its
marker, however many the session already carried, as ExaBGP does.

Both lines carry no route, so the `<afi> <safi>` pair may name any family ze
carries, `l2vpn vpls`, `l2vpn evpn` and `bgp-ls bgp-ls` included. The pair is
looked up in the family registry, with ExaBGP's `nlri-mpls` and `mcast-vpn`
read as ze's `mpls-label` and `mvpn`. A pair no linked plugin registers is
refused with the families ze does carry.

<!-- source: internal/exabgp/bridge/bridge_route_forms.go -- convertEOR -->
<!-- source: internal/exabgp/bridge/bridge_family_pair.go -- pairFamily -->

An `announce vpls` or `withdraw vpls` line becomes
`update text <attributes> mp l2vpn/vpls add|del rd <rd> ve-id <n>
ve-block-offset <n> ve-block-size <n> label-base <n>`, the RFC 4761 Section 3.2.2
NLRI. ExaBGP names the fields `rd`, `endpoint`, `offset`, `size` and `base`, and
writes them among the attributes in any order, so they are taken out by name and
every other word goes to the attribute parser. All five are required: a line
missing one is refused by name, never sent with a zero in its place. A trailing
`withdraw` flag on an announce is read and dropped, and the route is announced,
as it is for every family: in ExaBGP the flag is the internal INTERNAL_WITHDRAW
attribute, which only a watchdog reads and which is never packed, so
4.2 and 5.0 announce every `announce ... withdraw` line an API script writes.

<!-- source: internal/exabgp/bridge/bridge_vpls.go -- convertVPLSRoute -->

ExaBGP 6.0's `announce ipv4 mpls-vpn <prefix> ... rd <rd> label <n>` is the
family-stating spelling of `announce route <prefix> ... rd <rd> label <n>`, and
both become one `mp ipv4/mpls-vpn` section with the same bytes (SAFI 128).
`announce ipv4 rtc origin-as <asn> route-target <rt> next-hop <ip>` and
`announce ipv4 rtc default next-hop <ip>` become an `mp ipv4/rtc` section, which
the rtc plugin encodes as the RFC 4684 Section 4 membership; `withdraw ipv4 rtc`
sends the same words under `del`. Both SAFI words are rows of `bridgeSAFI`.

<!-- source: internal/exabgp/bridge/bridge_family.go -- bridgeSAFI -->


Inside `ze`, the BGP event dispatcher formats each event once per distinct
format across all matching external endpoints (`fmtCache` in
`internal/component/bgp/server/events.go`). In `ze_bgp` builds, each
`ze exabgp plugin` endpoint requests `format=base64` at Stage 5 `ready`, so
BGP UPDATEs travel inside pooled `WriteBatchFrame` `deliver-batch` frames as
quote-free positional space-delimited `upd` lines while low-frequency control and
session events (`state`, `negotiated`, `open`, `notification`, `keepalive`,
`refresh`) remain JSON. Because each ExaBGP script runs as its own
`ze exabgp plugin` endpoint process (E-1), TLS delivery, positional `upd`
parsing (`ReadBase64Update`, avoiding `json.Unmarshal`), direct unicast
`[]byte` rendering (`Sessions.RenderRawUpdate`), and wire-backed `Event`
fallback for non-unicast families and split/decode errors happen once per
script process rather than once across a shared fleet. The measured cost of 1,
5, and 20 full-table scripts is recorded in [Measured per-script cost (Q-E7)](#measured-per-script-cost-q-e7).
<!-- source: internal/exabgp/bridge/bridge_base64.go -- ReadBase64Update, Sessions.RenderRawUpdate -->
<!-- source: internal/plugins/exabgp/bridgerun/fleet.go -- Fleet.Broadcast -->

The ExaBGP side is an external contract. An operator writes a script against
ExaBGP, so a change to ze's own CLI does not reach that script through the
translated forms.

<!-- source: internal/exabgp/bridge/bridge_command.go -- TranslateLine, Translation, convertRoute -->
An End-of-RIB is rendered as ExaBGP renders it, `{"eor": {"afi": ..., "safi": ...}}`
inside `message`, and never as an update with the member missing. `exabgpJSON`
used to write `message` only when the converted update was non-empty, and an
End-of-RIB converts to nothing, so the marker reached a script as an event with
no message at all. A ported ExaBGP script reads that line, matches none of its
keywords and takes its failure branch.

<!-- source: internal/exabgp/bridge/bridge_event.go -- ReadEvent, Event, exabgpJSON, the eor arm of the update case -->
<!-- source: internal/exabgp/bridge/bridge_event_text.go -- Event.AppendText, TextForm -->

A family operation whose NLRI field did not split into routes reaches the bridge
as ze writes it, with an `error` member, `"parsed": false` and the field's bytes
in place of its `nlri` list (`docs/architecture/api/json-format.md`, "Operation
Format"). Neither ExaBGP encoding has a member for that, so both encoders leave
the operation out, and the bridge logs a warning on the `exabgp-bridge` logger
naming the peer, the family, the action, the reason, what to check next
(the family and ADD-PATH negotiation, through `show bgp peer | limit ip <address> |
capabilities`) and the field's bytes. The bytes stop at 256 hex characters,
with `raw-octets` giving the whole length, because a peer can repeat the field
in every UPDATE. The JSON encoder creates an `announce` family only with its
first route. It used to create the family before reading any route, so the error operation reached a
script as `"ipv6 unicast": {}`, an announce of nothing.

One NLRI inside a list that did split can still be unreadable: its family's
decoder refused the octets, or no loaded plugin decodes the family. ze writes
that element in the same convention, and both encoders leave the element out
while the routes beside it pass. The bridge logs one warning for it, with the
same members and the same 256-character bound on the bytes.

<!-- source: internal/exabgp/bridge/bridge_event.go -- convertUpdateIPC2, unsplitOperation, undecodedNLRI -->
<!-- source: internal/exabgp/bridge/bridge_event_text.go -- Event.appendUpdateText, appendUpdateOperation -->

## The text encoder is ExaBGP's own, ported

A process declaring `encoder text` gets ExaBGP's line format, ported from
`Response.Text` in `src/exabgp/reactor/api/response/text.py`. The v4 encoder in
`response/v4/text.py` answers byte-identical lines, so there is one format
rather than two.

```
neighbor 127.0.0.1 up
neighbor 127.0.0.1 down - closing connection
neighbor 127.0.0.1 receive update start
neighbor 127.0.0.1 receive update announced 0.0.0.0/32 next-hop 127.0.0.1 origin igp local-preference 100
neighbor 127.0.0.1 receive update withdrawn 10.0.0.0/24
neighbor 127.0.0.1 receive update end
neighbor 127.0.0.1 send keepalive
neighbor 127.0.0.1 send notification code 6 subcode 2 data 0x53687574646F776E20436F6D6D756E69636174696F6E3A202262796522
neighbor 127.0.0.1 send open version 4 asn 65001 hold_time 90 router_id 1.1.1.1 capabilities [multiprotocol(ipv4 unicast), route refresh, extended message(65535), asn4(65001)]
neighbor 127.0.0.1 receive route-refresh afi 1 safi 1 0
```

One event is one line. So every value a PEER chose is escaped before it is
written. A shutdown reason carrying a newline would otherwise forge a whole
event on the script's stdin. That is the CWE-116 ExaBGP's own `oneline()` exists
to close.

A `down` states why the session ended in the words ExaBGP's reactor hands its
encoders, on the text line and as the JSON `reason` member: ze's `tcp-failure`,
`local-close` and `adj-rib-in-invalid` are `closing connection`, a peer removed from the
configuration is `stop, message [removed]`, and a session a NOTIFICATION ended
is `notification sent (6,4)` or `notification received (4,0)`, from the
direction and codes ze's down event carries. One table keyed by the reactor's
reason maps the others, a NOTIFICATION down that names no direction is
`notification`, and a reason the table does not name is written as ze stated
it (`docs/exabgp/exabgp-differences.md`, "The reason of a down").

Ze's `connected` event is ExaBGP's state `connected` under `neighbor-changes`
(`neighbor 192.0.2.1 connected` on the text line), and ze's `fsm` event is
ExaBGP's `fsm` with the state entered, under the `fsm` key. Ze's `signal`
event is ExaBGP's `signal`, `"code": "15", "name": "SIGTERM"` inside
`neighbor`, under the `signal` key, and gets no text line, as in ExaBGP. When the engine stops a bus endpoint wrapper (`ze exabgp plugin` over TLS,
via `ProcessManager.Stop` or `SIGTERM`/`SIGINT`), the wrapper's `bridgerun`
runner (`Fleet.Shutdown`) writes the script ExaBGP's shutdown line in the
script's own format, whatever its api block grants:
`{"notification": "shutdown", "type": "notification"}` in JSON and
`shutdown <pid> <ppid>` in text, the ids being the wrapper's own pid and ppid.
(The standalone stdin/stdout runner `bridge.Bridge` exits on stdin EOF without
writing a shutdown line.) The line is delivered on the script's prioritized
control path behind earlier control replies, then the script's stdin closes,
and the runner waits for the script to read up to that EOF and exit before it
kills it. The wait is one second, and a script still running when it ends is
logged and killed. ExaBGP gives a script the same chance: it writes the line,
then sends SIGTERM and waits up to two seconds before it kills. The external
runner gets that chance only on Linux: elsewhere the engine kills a stopped
plugin's process group at once (`docs/architecture/api/process-protocol.md`),
so its scripts seldom see the line, and `exabgp-bridge-shutdown-external.ci`
runs in the Linux guest.
<!-- source: internal/exabgp/bridge/bridge_event_fsm.go -- writeSignal -->
<!-- source: internal/exabgp/bridge/bridge_shutdown.go -- ShutdownLine -->
<!-- source: internal/plugins/exabgp/bridgerun/fleet.go -- Fleet.Shutdown -->
<!-- source: internal/exabgp/bridge/bridge_event_fsm.go -- readConnected -->

<!-- source: internal/exabgp/bridge/bridge_event_state.go -- exabgpDownReasons -->

`negotiated`, `fsm` and `signal` get NO line, which is what ExaBGP's own text
encoder answers for them. The encoder names that answer apart from "this kind is
unknown to me", so a gap reaches a log rather than a silence.

An attribute whose value is an EMPTY LIST is written not at all. ExaBGP renders
a list attribute through `str(attribute)` and skips it when that answers the
empty string, which `ASPath.string` does for a path with no segments. A route
this speaker originated has an empty AS_PATH and ze reports it as
`"as-path": []`, so without the skip every announced line carried an
` as-path [ ]` ExaBGP never writes. `api-check` compares the whole line, so that
one token failed the case.

The capability list of an `open` line is ExaBGP's `str(Capabilities)`,
lowercased: one entry per code, in code order, joined by `, `, each in the words
its capability class writes (`multiprotocol(ipv4 unicast,ipv6 unicast)`,
`graceful restart flags 0x0 time 120 ipv4/unicast=0x80`, `asn4(65001)`). The
words are built from the same per-code body the JSON encoder writes, so a
payload ExaBGP would refuse is `unknown <name>` on both. A payload whose order
matters (the families of Graceful Restart, Add-Path, Multiple Labels) is read in
wire order. The `asn` is the OPEN's My Autonomous System field, AS_TRANS when the
speaker's AS needs four octets, as on the JSON line.

<!-- source: internal/exabgp/bridge/bridge_event_open_text.go -- appendCapabilitiesText, appendCapabilityText -->

The routes of a text UPDATE are written from the ExaBGP JSON document the bridge
builds for a JSON script (`convertUpdateIPC2` plus the wire overlay), never from
ze's own members, so the text and the JSON line of one UPDATE state the same
route. Each route is the `extensive()` of the ExaBGP class its SAFI selects:

| SAFI | Text |
|---|---|
| unicast, multicast, nlri-mpls, mpls-vpn | `<prefix>[ path-information <id>][ label <n>\| label [ <n> <m> ]] next-hop <nh>[ rd <rd>]`; a withdrawn route carries no label |
| flow, flow-vpn | the route's `string` member, which Flow.json fills from `extensive()`: `flow <rules>[ rd <rd>][ next-hop <nh>]` |
| vpls | `vpls rd <rd> endpoint <n> base <n> offset <n> size <n> next-hop <nh>` |
| every other (mup, mcast-vpn, evpn, rtc, bgp-ls) | `afi <afi> safi <safi>`, Family.extensive, with no next hop, whatever the route type and whether ze decoded it |

A community, large community or extended community list is written as
Communities.__repr__ does: a list of one bare, a longer one inside `[ ]` and
sorted by the community octets, read off the UPDATE's own bytes
(`Event.Packet`). An extended community is named by the JSON document's
`string`, so `0x0800` reads `redirect-to-nexthop` or `copy-to-nexthop` on both
lines. MP_REACH_NLRI and MP_UNREACH_NLRI are never written as attributes:
ExaBGP's attribute collection never holds them. A BGP Prefix-SID carrying a
label index is `bgp-prefix-sid [ <index> ]`, or
`bgp-prefix-sid [ <index>, [ ( <base>,<range> ), ... ] ]` with an SRGB.

One place diverges from ExaBGP, because the ze event carries less than
ExaBGP's own objects do.

| What | ze writes | Why |
|---|---|---|
| An attribute with no registered JSON key | ` attribute [ 0xCC <value> ]` | the event carries no attribute flags on this path |

<!-- source: internal/exabgp/bridge/bridge_event_text.go -- appendUpdateText, appendOneline, textAttributes -->
<!-- source: internal/exabgp/bridge/bridge_event_text_nlri.go -- appendExtensive, textRoutes -->
<!-- source: internal/exabgp/bridge/bridge_event_text_community.go -- textAttributeWire.communities -->
<!-- source: internal/exabgp/bridge/bridge_event_text_prefixsid.go -- appendPrefixSIDText -->

## A line that names no neighbor goes to the peers that feed the script

`splitNeighborSelector` reads a destination off the front of the line. A line
that carries none names no destination. ExaBGP sends such a line to the peers
whose `api { processes [ ... ] }` list names the process that wrote it
(`Reactor.peers(service)`, `src/exabgp/reactor/loop.py`). The bridge reads it the
same way. `Translator.Peers` carries those addresses, so `announce route
<prefix>` becomes
`send bgp 127.0.0.1,192.0.2.1 update text nlri add <prefix>`.

A translator with no peers sends to every peer, `send bgp * ...`. That is what
one script and one neighbor means, and it is what the bridge did for every
script until 2026-09-06. Until then a two-process config put each script's
routes on both sessions. `api-multiple-api` is the case for it.

## The destination keyword is `neighbor` or `peer`

ExaBGP spells the keyword twice. Its v4 API writes `neighbor <address>` and its
v6 API writes `peer <address>`, its own selector parser takes either ("Accept
both 'neighbor' (v4) and 'peer' (v6) prefixes", `extract_neighbors`,
`src/exabgp/reactor/api/command/limit.py`), and the bridge reads both. One
script is held to one of them: its first `neighbor` line holds it to API 4 and its
first `peer` line to API 6, and from then on a line in the other spelling is
answered with its reason and `error`, and reaches no peer ("`encoder` says which format a script
reads" below).

v6 also holds every address in ONE bracket rather than repeating the keyword
after each comma, so `peer [A router-id X, B] announce route ...` names the two
sessions `neighbor A router-id X, neighbor B announce route ...` names. A list
holding `*` is `*`, because ExaBGP unions the entries and ze's own selector
parser reads a comma list as addresses alone.

The bridge read `neighbor` alone until 2026-09-13, and ExaBGP's healthcheck
application is what measured it. That application writes
`peer * announce route <ip> next-hop <nh> med <n>`, so every line it wrote was
refused by name, nothing was announced, and the script read the refusal as a
failed check. `api-healthcheck-module` is the case.

The rest of the v6 vocabulary is read in its v4 spelling. v6 is target-first,
so it writes `daemon shutdown`, `session ack disable`, `rib flush out`,
`rib clear in`, `peer create <ip> ...` and `peer delete <ip>` where v4 wrote
`shutdown`, `disable-ack`, `flush adj-rib out`, `clear adj-rib in`,
`create neighbor <ip> ...` and `delete neighbor <ip>`. ExaBGP translates each
v4 line into its v6 form (`translate_v4_to_v6`, `dispatch/v4.py`); the bridge
reads the same table the other way, so the two spellings of a word reach one
translation. A word whose v4 spelling the bridge does not translate
(`daemon reload`, `session reset`, `system version`, `rib show in`, ...) is
refused in both spellings with the same reason. `api-v6-vocabulary` is the case.

<!-- source: internal/exabgp/bridge/bridge_selector.go -- bridgeSelectorKeyword, splitBracketSelector, selectorForAddresses -->
<!-- source: internal/exabgp/bridge/bridge_neighbor.go -- convertNeighborControl -->
<!-- source: internal/exabgp/bridge/bridge_v6_control.go -- v6ControlSpellings, v4ControlSpelling -->

## Clearing and flushing the adj-rib-out

| ExaBGP line | ze command | What ExaBGP does at the pin |
|-------------|------------|-----------------------------|
| `clear adj-rib out` | `clear bgp rib advertised <sel>` | `OutgoingRIB.withdraw`: withdraws every route the adj-rib-out holds |
| `flush adj-rib out` | `clear bgp rib out <sel>` | `OutgoingRIB.resend`: sends them all again, between a BoRR and an EoRR when Enhanced Route Refresh was negotiated |
| `clear adj-rib in` | `clear bgp rib in <sel>` | clears the adj-rib-in |

The selector is the line's neighbor, or every peer the process serves. A
selector that matches no peer is answered `error`, as ExaBGP answers "no
neighbor matching the command".

`clear adj-rib out` also nets the batch it is read in. ExaBGP's withdraw pops
every route still queued for the peer, so a route the script wrote for the
cleared peers earlier in the same read never reaches the wire, and a route
written after the clear is queued after it. `Net` cancels the earlier route
commands whose selector the clear covers, and nets each run between clears on
its own, so the clear dispatches where it was written. A route aimed wider
than the clear (written for `*`, cleared for one neighbor) is kept: it reaches
the wire and the clear then withdraws it from the cleared peer
(`docs/exabgp/exabgp-differences.md`). `TestBridgeAdjRIBOutClearCancelsEarlierRoutes`
is the case. No functional case drives it: `api-rib` and `api-rr-rib` waited on
the clock until upstream ExaBGP commit 49f00bc15, which made their scripts wait
on the events a route reaching the wire raises and dropped the step that
announced a route and cleared it in one write, because whether the clear lands
in the same batch cannot be made deterministic on the wire.

<!-- source: internal/exabgp/bridge/bridge_command.go -- convertControl -->
<!-- source: internal/exabgp/bridge/bridge_batch.go -- Net, netRun, adjRIBOutClearCovers -->
<!-- test: internal/exabgp/bridge/bridge_adjribout_test.go TestBridgeAdjRIBOutClearCancelsEarlierRoutes -->

## A bare address is a host route

ExaBGP writes a host route as an address alone. Its `prefix` parser splits on
`/` and takes 32 on failure, or 128 when the address holds a colon, and the API
reuses that parser. So `announce route 1.2.3.4 next-hop 5.6.7.8` means
1.2.3.4/32.

Ze reads a prefix, and answered `invalid prefix: 1.2.3.4`. The bridge therefore
completes the token before it builds the command. It does so only for the SAFIs
whose NLRI is a plain prefix: `unicast`, `multicast`, `mpls-label` and
`mpls-vpn`. The set is keyed by ze's family words, because the bridge has
already built the family for update text: a route with a bare `label` and no
`rd` is sent under `mpls-label`, ze's name for SAFI 4, which ExaBGP calls
`nlri-mpls`. A family whose NLRI is a field list is left alone, because `mvpn`
writes `shared-join rp 10.99.199.1 group 239.251.255.228` and those bare
addresses are values rather than prefixes.

The set is an allow-list rather than a subtraction, so a SAFI added later gets
no prefix length until somebody decides it should.

<!-- source: internal/exabgp/bridge/bridge_route_forms.go -- defaultPrefixLengths, bridgePrefixSAFI -->

## Extended community type words ze spells otherwise

Two extended community spellings ExaBGP reads have no ze word, so the bridge
rewrites the item before ze parses it. A bare `<asn>:<n>` is a route target, as
ExaBGP's decoder renders it back (`target:<asn>:<n>`). `target4:<a>:<n>` and
`origin4:<a>:<n>` are the IPv4 address specific route target and route origin
(RFC 4360 Section 4, type 0x01), whatever `<a>` is written as: ExaBGP packs a
number there into the four octets of the administrator, so `target4:71200:12000`
leaves as `target:0.1.22.32:12000`, the bytes 5.0 sends. A dotted
administrator is kept as written. A value ExaBGP would refuse reaches ze as
written, and ze refuses it by name.

<!-- source: internal/exabgp/bridge/bridge_attribute.go -- qualifyExtCommunity, bridgeIPv4AdministratorTypes, ipv4AdministratorCommunity -->

`convertRoute` is the one place that decides what the bridge translates, and it
answers the same set of forms for a line that names a neighbor and for a line
that does not. The set is the ExaBGP vocabulary: `announce route`,
`withdraw route`, `announce ipv[46] <safi>` and `withdraw ipv[46] <safi>`, with
the SR-Policy shape of each, and `announce vpls` and `withdraw vpls`.

An announce and its withdraw differ in ONE token, the NLRI verb, so each pair is
one function taking that verb: `convertFamilyRoute` for a family-stating route
and `convertFlowSpec` for `flow route { ... }`. Both pairs were two functions and
both had diverged, dropping on the withdraw side what the announce side read. The
FlowSpec pair discarded the `then { ... }` block, so
`withdraw flow route { match { ... } then { rate-limit 1; } }` reached ze with no
rate-limit extended community.
<!-- source: internal/exabgp/bridge/bridge_command.go -- convertFamilyRoute, convertFlowSpec -->

## `help` is the only line that passes through

A line the translator reads becomes a ze command. Every other line is REFUSED,
and the refusal quotes the line the script wrote. `help` is the one exception: it
is the bridge's own word rather than a route, ze declares it as `ze-meta:bgp-help`,
and it is spelled the same on both sides.

The passthrough used to be wider, and what it carried is gone. ze declared a bare
form for each `announce` and `withdraw` command, a script reached those forms
through the passthrough, and no ExaBGP spelling collided with one of them because
ExaBGP spells its own forms `route` or a family. Those six wire methods remain
Ze's own operator CLI origination commands (`send bgp <selector> unicast ...`,
etc.), while the translator converts every ExaBGP route announcement and
withdrawal (`announce route`, `withdraw route`, and the family forms) into
`send bgp <selector> update text ...` (`peer-update`), so a genuine ExaBGP
script reaches the BGP engine by writing ExaBGP. That is a gain rather than a
break, because the bare ExaBGP form did not work at all before the translator
learned it.

What remained of the passthrough after that was an untyped path from a script's
stdout to ze's dispatcher, by which a script could type any ze command. A line
sent down it died as an unknown command with no mention of the bridge.

Removing it is a behavior change, and this page is where it is recorded: the
bridge no longer carries a way for a script process to reach an arbitrary ze
command. Nothing in the repository used that path
(`spec-fixit-send-names-its-destination` enumerated the lines a script can send
before the narrowing landed).

| Wire method | How a script reaches it | What a rename costs |
|---|---|---|
| `announce-unicast`, `announce-blackhole`, `announce-flowspec`, `withdraw-tag`, `withdraw-id`, `withdraw-all` | not emitted by the translator; these are Ze's own operator CLI commands (`send bgp <selector> unicast`, etc.). ExaBGP `announce route`, `withdraw route`, and family forms translate to `peer-update` | nothing for a script |
| `help` | passthrough, with one spelling on both sides | a break for a script that asks for help |
| `peer-update` | translator output, from `announce route`, `withdraw route`, `neighbor <address> announce`, and the family forms | one edit in the translator, done: the translator writes `send bgp <selector> update text ...` |
| `peer-raw` | neither, because the translator never writes the word `raw` | one edit, done |

`ze-meta:bgp-help` is the one member `bridgeSurface` keeps, so the eight BGP methods
above it are checked by the verb-first grammar gate rather than exempted from it.

## `ping` is answered by the bridge

ExaBGP 6.0's health check, `ping` (v6 spelling `session ping`), reaches no ze
command: the bridge answers it, as it answers the ack words. The answer is
ExaBGP's bytes, then `done`:

| Line | Answer line |
|------|-------------|
| `ping`, `session ping`, `ping <client-uuid> <client-start-time>` | `{"pong": "<uuid>", "active": true}` |
| any of these with the word `text` | `pong <uuid> active=true` |

The UUID is a version 4 UUID drawn once per wrapper process (`ze exabgp plugin`):
unlike ExaBGP's single reactor-wide `daemon_uuid`, each endpoint wrapper process
draws its own UUID and keeps it stable for the lifetime of that wrapper
(`docs/exabgp/exabgp-differences.md`, "One wrapper endpoint per script").
`active` is always true: ExaBGP keeps no list of clients and answers
true. The answer line is written whatever the ack state, and only the `done`
follows it, because ExaBGP writes the pong with `processes.write` and the
`done` with `answer_done_sync`.

<!-- source: internal/exabgp/bridge/bridge_ping.go -- writePong, pingAction, daemonUUID -->
<!-- source: internal/exabgp/bridge/bridge_ack.go -- AnswerLocal -->

## `status` is answered by the bridge

`status` (v6 spelling `daemon status`), the other half of ExaBGP's health pair,
is answered by the bridge too, with ExaBGP's bytes, then `done`. The answer is
JSON when the script is held to API 6 or the line ends in `json`, and text
otherwise, as ExaBGP's `_answers_in_json` decides:

```
ExaBGP Daemon Status
====================
Version: 6.0.0
UUID: <the wrapper's ping UUID>
PID: <the wrapper's pid>
Uptime: 0h 1m 5s
Peers: 1
  - neighbor 127.0.0.1 local-ip 127.0.0.1 local-as 65535 peer-as 65535 router-id 127.0.0.1 family-allowed in-open: ESTABLISHED
```

```
{"version": "6.0.0", "uuid": "<uuid>", "pid": 4242, "uptime": 65, "start_time": 1760960000.2499998, "peers": {"<name>": "ESTABLISHED"}}
```

The peer list is read from `show bgp peer`, whose answer is the list of peer
rows, each carrying its detail fields (`local-ip`, `local-as`, `remote-as`,
`router-id`, `state`). For plugin callers, the `show bgp peer` handler admits
only the `cli:show bgp peer` bus message (or a path beneath it) and enforces
canonical per-peer bus authorization on it. The script declares the
`cli:show bgp peer` send prefix and no wider one, because every read the bridge
dispatches is a `show bgp peer` line, so a restricted endpoint sees only the
peers its bus policy admits (operator callers continue to see all peers). An
operator's `send > allow` list for such an endpoint names `cli:show bgp peer`:
`cli:show bgp` is wider than what the endpoint declares and is refused.
Each name is ExaBGP's
`Neighbor.name()`, with `auto` for an absent local address or AS. The bridge
reads the peer's lowercase `state` and uses the RFC 4271 Section 8.2.2 state
name as ExaBGP prints it (`IDLE`, `ACTIVE`, `CONNECT`, `OPENSENT`,
`OPENCONFIRM`, `ESTABLISHED`). ExaBGP
lists its peers in configuration order; ze's row list does not follow it, so
the bridge lists them by address. A row without its state, or an answer that
is not the row list, answers the line with `error`, never with a guessed state
or an empty peer list.

The bus endpoint wrapper answers this query. The standalone runner reads the
verdict from the dispatch terminator and discards the response records. It
refuses `status` by name in its log and answers `error`.

<!-- source: internal/exabgp/bridge/bridge_status.go -- StatusPeers, StatusReply, StatusInJSON, errStatusStandalone -->
<!-- source: internal/plugins/exabgp/bridgerun/script.go -- script.status -->
<!-- source: internal/component/bgp/plugins/cmd/peer/session_facts.go -- selectPeerEntries, collectAuthorizedSessionFacts -->
<!-- source: internal/exabgp/bridge/bridge.go -- Bridge.zebgpToPluginWithScanner, muxRunner.Status -->

## `show neighbor` and `peer show` are answered by the bridge

Legacy `show neighbor [<ip>] [summary|extensive|configuration] [json]` (API 4)
and API 6 `peer [<selector>] show [summary|extensive|configuration]` are parsed
before `v4ControlSpelling` and `servedSelector` so each API keeps its own
semantics and uses its daemon `cli:show bgp peer` read grant rather than its
route-sending scope.

| API / Input | Reply format | Notes |
|-------------|--------------|-------|
| API 4 bare `show neighbor [<ip>]` (no mode, no `json`) | Usage line (`usage: show neighbor ...`) | Followed by `done` when ACKs are enabled |
| API 4 `summary` / `extensive` / `configuration` | ExaBGP 5.0.15 text profile | Precedence: `summary` > `extensive` > `configuration`. Summary and extensive list live runtime peers (always using the FSM name, never `DISABLED`); configuration renders allowlisted settings for live and configured-only static peers |
| API 4 with `json` anywhere as a distinct option | ExaBGP 5.0.15 bare JSON array | Omits configured-only rows and API 6 `prefixes`; top-level `capabilities` includes each remote-enabled capability; always uses FSM name |
| API 6 `peer [<selector>] show ...` (any mode, even with `text`) | ExaBGP 6.0 bare JSON array | Includes `prefixes` (`received`, `withdrawn`), maps `idle` + `operator-shutdown` to `DISABLED` (ordinary Idle stays `IDLE`), requires both sides enabled in top-level `capabilities`, and emits the 4-field flat object (`peer-address`, `local-address`, `peer-as`, `local-as`) for authorized configured-only static peers |

<!-- source: internal/exabgp/bridge/bridge_show_neighbor.go -- parseShowNeighbor, ShowNeighborCommand, ParseShowNeighborPeers, filterShowNeighborPeers -->
<!-- source: internal/exabgp/bridge/bridge_show_neighbor_render.go -- ShowNeighborReply, renderShowNeighborSummary, renderShowNeighborExtensive, renderShowNeighborConfiguration, renderShowNeighborJSON -->

For a single exact remote address, the bus endpoint wrapper queries
`show bgp peer | limit ip <address> | session-facts`. Otherwise it queries
`show bgp peer | session-facts`. The wrapper evaluates API 6 single and
bracketed conjunction qualifiers and `family-allowed in-open` itself. An explicit API 6 narrowing selector with no
permitted match returns `error`; an admitted legacy address query with no
permitted match returns `[]`, the summary header alone, or empty text. The
legacy address filter matches the remote address exactly in every view, never a
prefix or local address.

On the daemon, `selectPeerEntries` and `buildSessionFactsResponse` return neutral per-session facts
ordered deterministically by `(address, configured-port, canonical-path)`. Live
peers authorize against the active compiled delivery graph with zero preview
compilation. When a selected applied static peer has no live object, a plugin
query captures applied inputs under the non-blocking `appliedGen` generation
counter (refusing, with the work in progress named, while a reload, a commit or
plugin work can still change the applied grants, without ever acquiring
`txLock`), compiles one request-local read-only preview
graph, and verifies the snapshot before serializing. Message counters come from
the selected physical session (reset on reconnect, counting End-of-RIB once as
UPDATE) and API 6 prefix counters count validated receive-boundary NLRIs before
policy. Configuration text renders only an explicit non-secret allowlist
(addresses with `auto` when configured local address is absent, ASNs, router
ID, hold time, passive, TTL/GTSM, configured capabilities, and configured
families); authentication material and other endpoints' API settings are never
included.

In `ScriptLines.Batch`, a `LocalShowNeighbor` line flushes and answers all
earlier commands in the batch first, runs the query at its original position,
and writes the complete reply bytes before any enabled `done` acknowledgment
(still writing the complete payload when acknowledgments are disabled via
`disable-ack` or `silence-ack`). Subsequent commands in the batch dispatch
normally after it. The standalone stdin/stdout runner refuses both forms by
name (`errShowNeighborStandalone`), logs `doctor-plugin-request-refused` naming
the bus endpoint remedy, dispatches nothing, and answers `error`.

<!-- source: internal/exabgp/bridge/bridge_lines.go -- LineRunner.ShowNeighbor, ScriptLines.Batch -->
<!-- source: internal/plugins/exabgp/bridgerun/script.go -- scriptRunner.ShowNeighbor, script.showNeighbor -->
<!-- source: internal/exabgp/bridge/bridge.go -- muxRunner.ShowNeighbor -->
<!-- source: internal/component/bgp/plugins/cmd/peer/session_facts.go -- selectPeerEntries, buildSessionFactsResponse, collectAuthorizedSessionFacts -->
<!-- source: internal/component/plugin/server/read_preview.go -- CaptureAppliedBusSnapshot, CompileReadOnlyDeliveryPreview, VerifyAppliedBusSnapshot -->
<!-- source: internal/component/bgp/reactor/reactor_api_session_facts.go -- populateSessionFactsSnapshot, AppliedStaticPeers -->

<!-- source: internal/component/command/grammar/checker.go -- bridgeSurface, ExemptCategory -->

## A neighbor command is one of three things

ExaBGP's API drives a neighbor as well as its routes. The three verbs do not
share one answer, and `convertNeighborControl` decides which answer each one
gets.

| ExaBGP line | Answer |
|---|---|
| `neighbor <ip> teardown [<code>] [<subcode>] [<text>]` | `request peer <ip> notify <code> <subcode> [hex <octets>]` |
| `neighbor <ip> disable [<message>]` | `request peer <ip> disable [message <message>]` |
| `neighbor <ip> enable` | `request peer <ip> enable` |
| `create neighbor <ip> ...` | `create bgp peer <ip> asn <asn> ...` |
| `delete neighbor <ip>` | `delete bgp peer <ip>` |
| `neighbor <ip> receive update ...` | refused: this is an event, not a command |

The teardown grammar is the pinned ExaBGP's `teardown_notification`
(`neighbor.py`). The words after the verb are split the way ExaBGP splits them
(quotes group words). Up to two leading all-digit words are numbers, each from
0 to 255: none means Cease, Administrative Shutdown (6, 2), one is a Cease
subcode, two are a code and a subcode. The words left, joined with one space,
are the text. Every form reaches ze's `notify`, with the code and the subcode,
and the Data field in its `hex` form. ze's own `teardown` is not used, because
it sends a Cease only and names the subcode when no text is given.

The bridge builds the Data field the pin's `Notify._wire_text` builds
(`teardownWireData`), so for an ASCII text the peer receives the octets
ExaBGP 6 sends. ExaBGP 6 reads a script's stdout as ASCII and drops the process
on any other octet, while the bridge sends the NOTIFICATION
(`docs/exabgp/exabgp-differences.md`, "Refusals and keep-first"). Under
Cease 2 and 4 it is the RFC 9003 Shutdown Communication: a length octet, then
the text's UTF-8 octets cut to the pin's 128 (`SHUTDOWN_COMM_MAX_LEGACY`, RFC
9003 Section 3), back to the last whole character. Under every other pair it is
the text encoded as Python's `encode('ascii', 'backslashreplace')` encodes it:
an ASCII character as it is, any other as `\xNN`, `\uNNNN` or `\UNNNNNNNN`. No
text sends an empty Data field, and every Data field is cut to the pin's 4075
octets (`DATA_MAX_OCTETS`). The hex form sends those octets as they are, so the
text never passes through ze's command tokenizer: a `"`, a backslash and a run
of spaces reach the peer as the script wrote them. The refusals carry ExaBGP's
own text: `expected a code or a subcode, got '<word>'`, `'<n>' is not a value
from 0 to 255`, and `No closing quotation`. The `api-teardown` compatibility
test passes against ze and against the pinned ExaBGP alike.
<!-- source: internal/exabgp/bridge/bridge_neighbor.go -- convertTeardown, teardownWireData -->
<!-- source: internal/component/bgp/plugins/cmd/peer/notify.go -- handlePeerNotify, notifyData -->

ExaBGP 6 `disable` and `enable` (`neighbor.py`) map one to one: `disable` holds the
peer down and sends Cease subcode 2 with the rest of the line, split the way
ExaBGP splits it (quotes group words), as the RFC 9003 Shutdown Communication;
`enable` releases the hold and takes nothing after it.
<!-- source: internal/exabgp/bridge/bridge_neighbor.go -- convertDisable, convertEnable -->

`create neighbor` reaches `create bgp peer`, the command `ze-bgp:peer-create`
answers. The peer ze builds lives in the running daemon, and like ExaBGP's own
dynamic peer it is not written to the configuration file. A commit or a reload
whose configuration does not declare it keeps it running. `delete neighbor`
reaches `delete bgp peer`, the counterpart `ze-bgp:peer-delete` answers.

Each parameter maps to the `create bgp peer` keyword that means the same thing.

| ExaBGP parameter | ze keyword |
|---|---|
| `local-address`, `local-ip` | `local-address` |
| `local-as` | `local-as` |
| `peer-as` | `asn` |
| `router-id` | `router-id` |
| `family-allowed ipv4-unicast/ipv6-unicast` | `family ipv4/unicast,ipv6/unicast` |
| `graceful-restart <seconds>` | `graceful-restart <seconds>` |
| `group-updates true\|false` | `group-updates true\|false` |
| `api <process>`, repeated | `endpoint <ze-endpoint>[,<ze-endpoint>...]` (mapped via `--api-endpoint <exabgp>=<endpoint>`) |

Each repeated `api <process>` word is resolved through the wrapper's
`--api-endpoint <exabgp-name>=<ze-endpoint-name>` map (written on the wrapper's
`run` line by `ze exabgp migrate` for every migrated process; a run line without
`--api-endpoint` maps the wrapper's own endpoint name alone) and emitted as a
comma-separated `endpoint <ze-endpoint>[,<ze-endpoint>...]` argument on
`create bgp peer` (deduplicated in order). An `api <process>` name that has no mapped endpoint refuses the whole
command by name and creates no peer. When the daemon creates the peer, its
creator and every named `endpoint` receive that created peer as a send target
beside any written `send > to` list, while keeping their own `send > allow` and
`rib` settings.
<!-- source: internal/exabgp/bridge/bridge_neighbor.go -- Translator.convertNeighborCreate, Translator.resolveAPIEndpoint -->
<!-- source: internal/exabgp/bridge/bridge_command.go -- Translator.SetAPIEndpointMap -->
<!-- source: internal/plugins/exabgp/main.go -- parseAPIEndpointFlags -->

Four lines are refused, and each refusal names what it refused rather than
dropping it. `family-allowed in-open` is ExaBGP's "let the OPEN decide the
families", and ze states the families its OPEN offers, so the word names no ze
behavior. A parameter the table does not carry is refused by name. A line
missing `local-address`, `local-as` or `peer-as` is refused, because ExaBGP
refuses it too, so the script reads the same answer from either daemon. And
`delete neighbor <ip> <filter>` is refused, because `delete bgp peer` takes the
selector alone and a filter would reach a peer the script did not name.

`receive` is not a command. It is ExaBGP's own EVENT vocabulary, written by the
text response encoder, and it travels UP from the daemon to the script. The
`api-check` script reads such a line on its stdin. The refusal names the
direction, so that a reader opens the event encoder rather than the translator.

<!-- source: internal/exabgp/bridge/bridge_neighbor.go -- convertNeighborControl, convertTeardown -->

## One write is one batch, and a batch nets before it reaches the wire

An operator migrating an ExaBGP script writes several API commands in ONE
`write(2)`. ExaBGP reads its processes once per reactor cycle and holds what
that read returned in its outgoing RIB, where the commands cancel each other
before anything is encoded. A script that writes four lines in one write
therefore puts the frames of ONE netted set on the wire, not four.

The bridge is the same unit for ze. Its reader takes the complete lines of one
read, carries any partial line into the next batch, and hands the batch to a
dispatcher. A line is read as UTF-8, as ExaBGP reads a helper's output since
2f909aa14: a character cut by a read is joined with the rest of its line, and
an octet that is not UTF-8 becomes U+FFFD, one for each maximal subpart as
Python's `replace` writes it (`scriptLineText`). The script is not stopped and
the line and the rest of its read are kept, so a teardown text that is not
ASCII is sent as its RFC 9003 Shutdown Communication. Five rules then decide
what leaves.

Each row states what the batch DISPATCHES. What a dispatched withdrawal then
puts on the wire is the reactor's answer, not the netting's: a session that has
advertised nothing is written nothing at all
(`docs/architecture/update-building.md`, "A Withdrawal Names a Route This
Connection Advertised"). The rules together are what make `api-fast` batch 1
produce one frame.

| Rule | What it does |
|------|--------------|
| A route is withdrawn at most ONCE per batch | `withdraw X`, `announce X`, `withdraw X` dispatches one withdrawal, and it answers the line that wrote it first |
| A withdrawal cancels an announce of the same route EARLIER in the batch | `announce X` then `withdraw X` dispatches the withdrawal alone, and the announce never reaches ze |
| An announce cancels nothing | `withdraw X` then `announce X` dispatches both |
| Withdrawals dispatch before announces | whatever order the script wrote them in |
| A command that carries no route keeps its write order | an End-of-RIB names no route, so it cancels nothing and nothing cancels it |

The first rule is upstream's dict: a withdrawal is queued under the NLRI index,
so a second write of the same line replaces the first rather than adding to it.
`api-flow` is the recording. Its script withdraws one flow route, announces it,
withdraws it again and announces it again, all in one write, and reads back one
withdrawal and one announce.

The route each command carries is stated by the translator that WROTE the
command, on `Command.Key`. No consumer reads it back out of the command text: a
second reading of the `send bgp` grammar drifts the moment that grammar moves,
with no test red.

The reader does no wire work. It hands each batch to the dispatcher goroutine
and returns to the pipe at once, so the next write a script makes becomes its
own batch rather than joining the one still being dispatched. That is what keeps
ze's batches no coarser than ExaBGP's, which is the standard the compatibility
fixtures were recorded against. `api-fast` is the recording: its first write of
four lines produces ONE frame, and its second write of three produces two, with
the withdrawal first.

<!-- source: internal/exabgp/bridge/bridge_batch.go -- BatchReader, Net -->
<!-- source: internal/exabgp/bridge/bridge_command.go -- Command, RouteKey -->

## A group is applied at its end

ExaBGP 6.0 lets a script send several routes as one set. `group start` opens a
block; every line after it that starts with `announce` or `withdraw`, and an
API 6 `peer <selector> announce|withdraw` of a route kind (`route`, `ipv4`,
`ipv6`, `flow`, `vpls`, `attributes`), is held and answered `done` alone.
`group end` applies them. `group <command> ; <command>` is a group of its own
on one line, for every peer of the script unless `peer <selector> group ...`
names them. The line is split where ExaBGP's lexer ends a statement: at a `;`
outside quotes and braces, read with its backslash escapes resolved, so a `;`
inside a quoted word cannot start a command. An End-of-RIB or a route-refresh
written as API 6 is sent as it comes.

The first `attributes ...` command of a group gives its attributes to every
route after it that does not write them, and its next-hop to every route that
gives none. The routes of a closed group are translated, netted and sent as one
set, and route commands that differ only in their one prefix are sent as ONE ze
command, so they leave in one UPDATE as they do from ExaBGP's RIB. A route
whose NLRI is several words (a flow rule, an RD and a label) is never run
together with another.

The answers are ExaBGP's own (`command/group.py`), in text, or in JSON for an
API 6 script or a line ending in `json`:

| Line | Answer |
|------|--------|
| `group start` | `group started`, then `done`; inside an open group `error: already in group block (nested groups not allowed)`, then `error` |
| `group end` | `group processed: <n> announced, <m> withdrawn`, then `done`; with `, <k> errors` and `error` when a command could not be applied (the others are); `group ended (0 commands)` for an empty group; `error: not in group block` with none open |
| `group a ; b` | as `group end`; `error: empty group` when it holds no command |

A group holds at most 100000 commands and 100 MiB, ExaBGP's bounds, and is
discarded past either. Each script has its own group, emptied when its child
exits. Every runner reads its lines through one shared path,
`bridge.ScriptLines.Batch`, and differs only in how it hands ze a command, so the
group, the netting and the answers cannot drift between them. `api-group` and
`api-group-inline` are the cases.

<!-- source: internal/exabgp/bridge/bridge_group.go -- Group.read, SplitCommands, Translator.group, mergeShared, groupApply.answer -->
<!-- source: internal/exabgp/bridge/bridge_lines.go -- ScriptLines.Batch, ScriptLines.applyGroup, ScriptLines.dispatch, mergeHead -->

## The selector travels with the command

After a batch's route commands, the bridge injects one flush per selector the
batch reached and blocks until each forward pool drains. The peer it flushes is
`Translation.Selector`, the selector the translator used when it built the
command. A list such as `<a>,<b>` drains every peer it names
(`handleBgpPeerFlush`). A flush ze refuses or does not answer fails every route
line of that selector, so the script reads `error`, never `done` for a barrier
that did not hold (`failSelectorLines`).

It was read back out of the finished command until 2026-09-05, by
`ExtractPeerAddress`, which required a literal leading token and answered the
empty string for anything else. Its three callers read that empty string as
"nothing to flush" and continued, while `IsRouteCommand` answered on the
substring `update text`, which survives any change of leading token. So the two
disagreed the moment the token moved: every route was still recognized as one,
and every flush after it was skipped, with no error and no log line. Both helpers
are gone. The fact is stated once, by the builder that already knew it.

One script line can split across peers with different next hops. For example, an
IPv4 `next-hop self` announce can reach both IPv4 and IPv6 peers. Each
emitted `Command` then carries its own `Command.Selector`. `dispatchSelector`
returns `Command.Selector` when non-empty and falls back to
`Translation.Selector`. `Net`, `BatchSelectors`, `setText`, and
`failSelectorLines` read `dispatchSelector`. Each partition nets, flushes,
and attributes failures separately, and `AnswerBatch` writes one answer for
the script line.

<!-- source: internal/exabgp/bridge/bridge_command.go -- Translation, Command, TranslateLine -->
<!-- source: internal/exabgp/bridge/bridge_batch.go -- dispatchSelector, Net, BatchSelectors, AnswerBatch -->
<!-- source: internal/exabgp/bridge/bridge_lines.go -- ScriptLines.dispatch, ScriptLines.setText, failSelectorLines -->
<!-- source: internal/exabgp/bridge/bridge.go -- pluginToZebgp -->

## One bus endpoint per ExaBGP process

An ExaBGP config declares any number of `process <name> { run ...; }` blocks,
and a neighbor names the ones it wants in `api { processes [ a b ] }`. On Ze,
each ExaBGP script is an ordinary `bus { endpoint <name> { ... } }` stanza
running `ze exabgp plugin`:

```
bus {
    endpoint public {
        external {
            run "ze exabgp plugin --encoder text ./run/api-multiple-public.run";
        }
        receive {
            allow [ bgp:update ];
            from [ /bgp/peer/p1 ];
        }
        send {
            to [ /bgp/peer/p1 ];
        }
    }
    endpoint private {
        external {
            run "ze exabgp plugin ./run/api-multiple-private.run";
            respawn false;
        }
        receive {
            allow none;
        }
        send {
            to [ /bgp/peer/p2 ];
        }
    }
}
```

Endpoint names must satisfy `ipc.CheckPluginName` (1 to 64 letters, digits, or
hyphens starting with a letter or digit); `ze exabgp migrate` normalizes
ExaBGP process names to valid endpoint names.

ExaBGP takes the program and every word after it on its `run` line and hands
that list to `subprocess.Popen` with no shell (4.2 and 5.0
`configuration/process/parser.py`). `ze exabgp migrate` preserves that argv by
shell-quoting each word onto the wrapper's `run` line, so
`run python3 /opt/inject.py "two words";` becomes
`run "ze exabgp plugin ... python3 /opt/inject.py 'two words'"` and the script
receives the exact argv ExaBGP would have given it.

<!-- source: internal/exabgp/bridge/bridge_command_line.go -- JoinCommandLine -->
<!-- source: internal/exabgp/bridge/bridge_neighbor.go -- SplitCommandLine -->
<!-- source: internal/plugins/exabgp/main.go -- parsePluginArgs -->

Each endpoint runs one wrapper process that forks its script child, reads
commands from the child's stdout, and forwards events the bus delivered to it.
Ack state is per script: each script writes a line and blocks for its own
`done`, and `disable-ack` silences that script alone.

A script command the wrapper cannot fork, because its program is not on PATH or
is not executable, fails startup and logs one ERROR line naming the endpoint,
the script command, the exec error, PATH, and the fix.

<!-- source: internal/plugins/exabgp/bridgerun/script.go -- script.logStartFailure -->

### Pinning an unmodified ExaBGP script to a named VRF

An operator runs an unmodified ExaBGP script inside a named VRF by setting
`network-instance <vrf>;` on its `external` bus endpoint (refused on `internal`
endpoints and for undeclared VRFs):

```
bus {
    endpoint exabgp-red {
        network-instance red;
        external {
            run "ze exabgp plugin -- ./my-script.py";
        }
    }
}
```

The daemon keeps the endpoint single-name in `ProcessManager` with zero ghost
copies, filters outbound events strictly to `<vrf>` with `omitInstance = true`
so standard JSON, text, and base64 `upd` frames reach the wrapper byte-for-byte
unchanged, stamps absent `network-instance` on inbound RPCs from `exabgp-red`
with `<vrf>`, and refuses any cross-VRF mismatch fail-closed
(`doctor-plugin-request-refused`). Verified direct `ze exabgp plugin` endpoints
pinned to a VRF retain the internal, non-wire `Process.AllowsASSetOrigination`
grant without exposing it on the wire.
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- leaf network-instance -->
<!-- source: internal/component/plugin/server/endpoint_network_instance.go -- enforceEndpointNetworkInstance, enforceEndpointNetworkInstanceJSON -->
<!-- source: internal/component/plugin/process/process.go -- Process.NetworkInstance, Process.AllowsASSetOrigination -->

## The negotiated block rides on a granted script's message lines

ExaBGP writes the session's `negotiated` block inside the `neighbor` object of
a message line (decoded, packet or consolidated, sent and received) only for a
process the neighbor grants `negotiated`, whatever the API version. ExaBGP
5.0.1 decided so (`src/exabgp/reactor/protocol.py`, `read_message`:
"negotiated = self.negotiated if self.neighbor.api.get('negotiated', False)
else None"), and the pin f9bfb853b decides so again (`Protocol._api_negotiated`:
"return self.negotiated if self._api.get('negotiated', False) else
Negotiated.UNSET", which `Response.JSON` writes as no block). A granted process
is handed the Protocol's own session even before the OPENs are exchanged, so
the packet line of an OPEN then carries the empty session: no family, hold time
0, message size 4096, `asn4` false, `refresh` absent.

Ze states the block once, in its own `bgp:negotiated` event, so the wrapper
keeps it per `(peer, connectionID)` in `bridge.Sessions`, from that event to
the peer's `down`, ensuring reconnects never reuse a stale `negotiated` block
even if `bgp:state` is not delivered. `"asn4"` is stamped on `bgp:update`
events (`internal/component/bgp/format/text_update.go`) so `overlayASPath`
needs no hidden `bgp:negotiated` subscription. The engine emits `negotiated` on entry to OpenConfirm, before the
KEEPALIVE that answers the peer's OPEN (`Peer.announceNegotiated`), so both
OpenConfirm KEEPALIVE lines carry the session's block, as the pin writes them,
and the OPEN lines of a first session carry the empty session. A session that
waited for BFD strict mode differs: the KEEPALIVE that BFD releases goes out
before the event, and a release that goes from OpenSent straight to Established
emits the event there, before the up. `Event.ForGrant`
then follows whether the endpoint's compiled filter admits `bgp:negotiated` for
that peer, for both API versions: admitted, every line that carries the block
carries it (the empty session where none has arrived yet); omitted, no line
carries it. The `negotiated` event writes the same block inside `neighbor` too.

The block is ExaBGP's: `message_size`, `hold_time`, `asn4`, `refresh`,
`families` in the order ze's event carries them, the peer's OPEN order that
ExaBGP writes too (`negotiated.py`, `Negotiated.received`), `nexthop` (one
`<afi> <safi> <next-hop afi>` per RFC 8950 tuple, in the order of `families`,
because ze's event carries the tuples as an object) and `add_path` with both
lists always written, each in the order of `families`.
`multisession` and `operational` are false on every ze session (Ze supports neither), so a
4.2 or 5.0 line that said true is an ALLOWED difference in `TestOldResponses50`.

<!-- source: internal/exabgp/bridge/bridge_negotiated.go -- Sessions.Note, convertNegotiated, Event.ForGrant, unexchangedNegotiated -->
<!-- source: internal/plugins/exabgp/bridgerun/fleet.go -- Fleet.Broadcast -->
<!-- source: internal/component/bgp/reactor/peer_derived_bindings.go -- Peer.announceNegotiated -->

## A message as its packet: `packets`, `consolidate`, `parsed`

An ExaBGP direction block says how its messages are written as well as which:
`parsed` asks for the decoded line, `packets` for the packet line, and
`consolidate` for the decoded line carrying the packet. `ze exabgp migrate`
carries these rendering modifiers onto the wrapper's `run` line using
repeatable `--form <[neighbor:]direction-form>` flags (`receive-packets`,
`receive-consolidate`, `send-packets`, and their siblings). It writes `parsed`
only beside one of the other two, because a direction that names no form is
written the decoded line.

`bridge.FormsFor` reads them back as the pin's `Protocol._tell_api_received`
and `Protocol._to_api` decide:

| Granted | Received message | Sent message |
|---|---|---|
| `consolidate` | the decoded line with `header` and `body` | the decoded line |
| `consolidate` and `packets` | the decoded line with `header` and `body` | the decoded line with `header` and `body` |
| `packets` | the packet line | the packet line |
| `packets` and `parsed` | the packet line, then the decoded line | the same |
| `parsed`, or no form word | the decoded line | the decoded line |

The packet line is `Response.packets`: in text `neighbor <peer> <direction>
<type code> header 0x<hex> body 0x<hex>`, in JSON a `message` object of
`category`, `header` and `body`, with the session's negotiated block, typed
`route-refresh` for a ROUTE-REFRESH. A consolidated JSON line carries `header`
and `body` at its top; a consolidated text UPDATE writes ` header .. body ..` on
a line of its own before `update end`. An empty body is left out everywhere but
the packet JSON, which writes `0x`, as ExaBGP does.

The bytes come from the engine: in `ze_bgp` builds, the wrapper requests
`base64` (`FormatBase64`, `docs/architecture/api/json-format.md`) whenever its
compiled filter admits `bgp:update` (carrying wire UPDATE bytes directly on
positional `upd` lines and `"raw": {"message": "<hex>"}` on non-UPDATE
JSON events, so AS_PATH segments, extended community values, unknown attribute
flags, and packet forms all come from wire bytes — see "Three UPDATE members
come from the wire bytes" in `docs/exabgp/exabgp-differences.md`). In
non-`ze_bgp` builds, or when `bgp:update` is not admitted and a `--form`
modifier asks for `packets` or `consolidate`, the wrapper requests `full`
(`FormatFull`). A `ze` binary links the wrapper only beside `ze_bgp`, because
`feature-gates.txt` declares `ze_exabgp requires ze_bgp`, so the non-`ze_bgp`
branch (`bridge_base64_stub.go`) is compiled only by a build of the bridge
package itself without that tag. When the endpoint receives neither UPDATEs nor packet forms, it
subscribes `parsed` so the engine does not encode wire bytes for nothing. The
wrapper derives the header from the body length and the type. An OPERATIONAL
message has no producer, so neither form is written for one.
<!-- source: internal/plugins/exabgp/bridgerun/forms.go -- EventFormat -->
<!-- source: internal/exabgp/bridge/bridge_base64.go -- SupportsRawWire -->
<!-- source: internal/exabgp/bridge/bridge_event_packets.go -- FormsFor -->

Two differences from ExaBGP remain. ExaBGP reads `consolidate` and `parsed` for
the neighbor, from any process that asked, and ze reads them per endpoint, which
differs only when two processes of one neighbor ask different forms. A direction
that admits a message and names no `--form` modifier is written nothing by
ExaBGP and the decoded line by ze.

<!-- source: internal/exabgp/bridge/bridge_event_packets.go -- FormsFor, Event.Lines -->
<!-- source: internal/plugins/exabgp/bridgerun/script.go -- script.forms -->
<!-- source: internal/exabgp/migration/migrate_api_events.go -- appendFormGrants -->

## Bus scoping replaces ExaBGP's neighbor `api` block

An ExaBGP `api` block names BOTH the processes a neighbor feeds and the message
kinds it feeds them. On Ze, there is no `feed` block: the bus itself filters
per peer and per message kind using the endpoint's `receive` and `send` blocks
(`receive > allow`, `receive > from`, `receive > message <name> > from`, and
direction tags such as `message bgp:update { tag direction [ received ]; }`,
plus `send > to`).

| ExaBGP API key | Bus message & tag filter |
|----------------|--------------------------|
| `neighbor-changes` | `bgp:state`, `bgp:connected` |
| `receive-update` | `bgp:update` with `tag direction [ received ]` |
| `send-update` | `bgp:update` with `tag direction [ sent ]` |
| `receive-open` / `send-open` | `bgp:open` with `tag direction [ received ]` / `[ sent ]` |
| `receive-notification` / `send-notification` | `bgp:notification` with direction tag |
| `receive-keepalive` / `send-keepalive` | `bgp:keepalive` with direction tag |
| `receive-refresh` / `send-refresh` | `bgp:refresh` with direction tag |
| `negotiated`, `fsm`, `signal` | `bgp:negotiated`, `bgp:fsm`, `bgp:signal` |

The bus hands each participant its compiled filter generically at Stage 2 and
whenever a rebuild changes its projection, carrying each resolved peer's
remote IP beside its configuration path. Before the wrapper launches its
helper from post-startup, the server confirms that the wrapper's connection
has acknowledged the current projection. This covers a peer whose address
became available after Stage 2. The wrapper uses that peer list to narrow explicit
`neighbor *` / `peer *` commands (`Translator.servedSelector`) so a script only
addresses the peers its compiled filter admits. An ExaBGP `api { processes [ p ]; }`
block with no direction grants translates to `receive { allow none; }` (or
`from none;`) so the script receives nothing from that peer while retaining its
`send > to` scope. A peer created at run time via `create neighbor` / `peer
create` is also added to the send targets of its creator and of every endpoint
named by `api <process>` (translated to `endpoint <ze-endpoint>`), beside any
written `send > to` list, for the lifetime of that created peer.

<!-- source: internal/exabgp/migration/migrate_api_events.go -- apiBlockEvents -->
<!-- source: internal/plugins/exabgp/bridgerun/fleet.go -- deriveSendScope, collectTargetAddresses -->
<!-- source: internal/exabgp/bridge/bridge_command.go -- Translator.servedSelector -->

## A route is acked after its flush

A route command owes the script two answers, and their order is the contract.
`done` means the command is done. A route is not done until it is on the wire.
So the bridge dispatches the per-peer flush FIRST and acks after it. ExaBGP
orders them the same way: `announce_route` awaits every peer's flush event and
calls `answer_done` after it.

Acking first let a script send its next command while the previous route's flush
was still running. The two then reached the wire in whichever order they
finished. `api-ipv4`, `api-ipv6`, `api-mvpn` and `api-vpnv4` each announce and
withdraw one NLRI and read the frames in order. Each of them caught it.

A batch keeps that rule. Every command of the batch dispatches, then one flush
for each selector the batch reached, then one answer for each LINE the script
wrote. The answers run in write order for a second reason: `disable-ack` is
itself acked and silences what FOLLOWS it, so a batch answered in dispatch order
would silence the wrong lines. One line whose dispatch failed is answered
`error` on its own and the rest of the batch keeps its answers, because a script
blocked for an answer that never comes stops there. A route refresh cuts the
batch: the lines up to it are answered before the rest is dispatched ("A refresh
is answered before the routes it asked for" below).

A refused line, whether ze's dispatcher refused it, the translator could not
read it, or the script's API version does not know it, is answered with its
reason and then the `error` marker, as ExaBGP's `answer_error_sync` writes it:
`{"error": "<why>"}` (quoted as Python's `json.dumps` quotes it) to a script
held to API 6, `error: <why>` to an API 4 or undecided one. The form is the
version the script was held to when it wrote that line (`BatchLine.Version`),
because ExaBGP answers a line before it reads the next. With ack disabled
neither line is written. ExaBGP writes the marker alone for an unknown command
and a selector matching no peer; Ze gives the reason there too
(`docs/exabgp/exabgp-differences.md`, "A refused line names its reason").

<!-- source: internal/exabgp/bridge/bridge_batch.go -- AnswerBatch, BatchSelectors, BatchLine.Version -->
<!-- source: internal/exabgp/bridge/bridge_ack.go -- AckMode.WriteError -->
<!-- source: internal/exabgp/bridge/bridge_lines.go -- ScriptLines.Batch, ScriptLines.answer -->

## A refresh is answered before the routes it asked for

`announce route-refresh` makes the peer send its routes again. The peer's first
UPDATE can reach the wrapper before ze's answer to the command does, or between
that answer and the `done` the wrapper writes for it. A script reads one line
after the command and expects `done`, so it took that UPDATE for its answer and
failed (`api-rr`).

Both runners therefore hold the script's events from before the refresh is
dispatched until its `done` or `error` is written. The held events follow in the
order they arrived. Writing queued replies before events is not enough: when the
UPDATE arrives first, no reply is queued yet.

| Case | What happens |
|------|--------------|
| A write that holds a refresh and other lines | The commands `Net` puts ahead of the refresh are dispatched and flushed first, with no hold. The refresh is then dispatched, and every line up to it is answered. The lines after it follow. Nothing is reordered, so a slow route flush never holds an event |
| The script does not read its stdin | The hold never waits for the script. In the bus endpoint runner the held events are in memory, and the 1000-line queue keeps its room. The standalone runner writes events from the goroutine that reads ze, so a full stdin pipe blocks that reader with or without a refresh |
| 8192 events are held (`HeldEventsMax`) and the refresh is still unanswered | They are written before the answer, and one warning says so. No event is dropped for the hold |
| The script is stopped, or ze's stream ends | The held events are written before the script's stdin closes |

Only a refresh holds events. Any other command can still have an event it caused
written before its answer.

<!-- source: internal/exabgp/bridge/bridge_lines.go -- ScriptLines.answer -->
<!-- source: internal/exabgp/bridge/bridge_event_hold.go -- EventHolder, eventHold, HeldEventsMax -->
<!-- source: internal/plugins/exabgp/bridgerun/script.go -- script.Hold, script.Release, script.writeEvent, script.writeControl -->
<!-- test: internal/plugins/exabgp/bridgerun/refresh_hold_test.go TestScriptReadsRefreshAnswerBeforeItsEvents -->
<!-- test: internal/exabgp/bridge/bridge_event_hold_test.go TestStandaloneRefreshAnswerPrecedesItsEvents -->

## FlowSpec value lists

ExaBGP 6.0 reads `destination-port [ =80 =443 ]` as 80 OR 443, and
`>8080&<8088` as one AND term (configuration/grammar/types/flow.py,
`_bracketed` and `_expression`). Ze's update text reads successive values as
OR and `&` as AND (`docs/architecture/api/architecture.md`, "FlowSpec NLRI"),
so the bridge drops the brackets and passes every term through unchanged, in
the family form (`announce ipv4 flow ... destination-port [ =80 =443 ]`) and in
`flow route`: both reach ze as `destination-port =80 =443`. Before 2026-10-21
ze's update text ANDed successive numeric values, so such a route was sent as
80 AND 443, which matches no packet, and the family form sent the brackets,
which ze refused.
<!-- source: internal/exabgp/bridge/bridge_command.go -- parseFlowSpecBridgeRoute -->
<!-- source: internal/exabgp/bridge/bridge_flow.go -- flowRouteList, readComponent -->

## FlowSpec redirect and copy

A `flow route` line's redirect and copy actions follow the ExaBGP 6.0 grammar
(configuration/grammar/types/flow.py), the same table the migration follows
(`docs/architecture/config/exabgp-syntax.md`): `redirect <ip>`,
`redirect-to-nexthop <ip>` and `redirect-to-nexthop-ietf <ip>` send
`redirect-to-nexthop <ip>`, `copy <ip>` sends `copy-to-nexthop <ip>`, and the next
hop is left alone; `redirect-simpson <ip>` and `copy-simpson <ip>` set the next hop
and send the 0x0800 `redirect-to-nexthop-draft` or `copy-to-nexthop`; a bare
`redirect-to-nexthop` and `redirect-to-nexthop-simpson` send
`redirect-to-nexthop-draft`. An IPv6 address goes in IPV6_EXTENDED_COMMUNITIES
(`docs/architecture/api/update-syntax.md`). `redirect [<ipv6>]:<nn>` is the RFC
8956 Section 6.1 IPv6 route-target redirect (ExaBGP's `TrafficRedirectIPv6`) and
is sent as `redirect:[<ipv6>]:<nn>`, the 20-octet type 0x000D community in
IPV6_EXTENDED_COMMUNITIES.
`test/exabgp-compat/api/api-flow-redirect.ci` holds `redirect <ipv4>`,
`copy <ipv4>`, `redirect [<ipv6>]` and `redirect-simpson <ipv4>` to the octets
the ExaBGP pin sends.
<!-- source: internal/exabgp/bridge/bridge_flow.go -- readRedirect, readIETFRedirect, readSimpson -->

## `as-path` AS_SET send translation and launch-verified grant

ExaBGP 4.2, 5.0 and 6.0 allow helper scripts to originate `AS_SET` segments in
`as-path` using parenthesized ASN groups such as `as-path ( 3 4 )`,
`as-path [ 65001 ] ( 65002 65003 )`, or `as-path [ 65001 ( 65002 65003 ) ]`.
The bridge's `arityASPath` attribute reader (`takeASPathValue`,
`takeASPathSegments`, `takeASPathDelimited` in `bridge_attribute.go`) parses
every bracketed and parenthesized segment group and normalizes them into
bracketed `update text` syntax (`as-path [ 65001 ( 65002 65003 ) ]` or
`as-path [ ( 3 4 ) ]`).

RFC 9774 Section 3 prohibits advertising BGP UPDATEs containing `AS_SET` or
`AS_CONFED_SET` unless explicitly configured by a network operator for a
transition phase. To limit that transition exemption strictly to migrated
ExaBGP scripts (never Ze's CLI, config, or arbitrary external plugins), the
daemon's process manager mints an internal, immutable, non-wire grant on
`process.Process` (`AllowsASSetOrigination`) only when launching an external
endpoint whose verified command is a direct `ze exabgp plugin` invocation
(`docs/architecture/api/process-protocol.md`). `handleUpdateText` checks
`ctx.Process.AllowsASSetOrigination()` before accepting parenthesized `as-path`
tokens via `attribute.ParseASPathArgsWithSets`, preserving the full
multi-segment `*attribute.ASPath` and marking only batches carrying an `AS_SET`
with internal-only `AllowASSet`. Non-bridge callers are refused naming RFC 9774
Section 3. In the reactor, `Session.writeUpdateBody`
(`writeUpdateBodyWithOptions`) exempts only originated bridge routes carrying
that grant, keeping every relayed, static and non-bridge API/plugin `AS_SET`
withdrawn, on first send and on replay. The grant is stored with the
bridge-originated route, so a replay of that route keeps its `AS_SET`
(`standards/rfc/short/rfc9774.md`).

<!-- source: internal/exabgp/bridge/bridge_attribute.go -- takeASPathValue, takeASPathSegments, takeASPathDelimited -->
<!-- source: internal/component/plugin/process/process.go -- Process.AllowsASSetOrigination, isVerifiedExaBGPPluginCommand -->
<!-- source: internal/component/bgp/plugins/cmd/update/update_text.go -- handleUpdateText, parseCommonAttributeText, errASSetNotAllowed -->
<!-- source: internal/component/bgp/reactor/session_write.go -- Session.writeUpdateBody, Session.writeUpdateBodyAllowASSet, Session.writeUpdateBodyWithOptions -->

## What the bridge refuses, and what it keeps

ExaBGP 6.0 refuses some lines 5.0 took, and keeps 5.0's leniency on the API
for two others. The bridge answers each the way ExaBGP 6.0 does.

| Line | Answer |
|------|--------|
| A route no selected peer has the family of | refused with ze's reason |
| A selector that names no peer this process feeds | refused, nothing dispatched |
| `flow route` with no `match` | refused |
| A flow route, braced or flat, announce or withdraw, matching an ICMP type or code and a port | refused before ze sees it, answered `error` as ExaBGP 6.0 answers it (its `propagated` drops the route as the line is parsed, so `api_flow` returns none), with a warning naming the route: RFC 8955 Section 4.2 says no packet matches it and it SHOULD NOT be propagated |
| `flow route` with `mark` given anything but decimal digits, or `action` given a value holding neither `sample` nor `terminal` | refused, naming the value, as ExaBGP refuses it. A valid `mark <dscp>` is sent as `mark:<dscp>` and `action <words>` as `traffic-action:<sample\|terminal\|sample-terminal>` |
| `flow route` whose last word is a condition keyword with no value (`... discard destination-port`) | sent without that component, as ExaBGP 4.2, 5.0 and 6.0 send it: their condition reader yields no rule for an empty value. A prefix keyword with no value is refused |
| `copy`, `redirect-simpson`, `copy-simpson` or `redirect-to-nexthop-ietf` given something that is not an address | refused, naming the value |
| An `interface-set:` item inside `extended-community`, on a flow route or any other route | refused, naming the `interface-set` keyword to write it with: ExaBGP has no such extended community type |
| An interface-set whose transitivity is neither `transitive` nor `non-transitive`, or whose AS number holds a period | refused, transitivity judged first as ExaBGP does |
| An attribute written with no value (`path-information`) | refused, naming the value to write |
| `aggregator` with more than one word, or with a bracket left open, doubled or unmatched (`aggregator ( 65001:192.0.2.1`, `aggregator 65001:192.0.2.1)`) | refused, naming the form to write: one `<asn>:<router-id>`, bare or in brackets, as ExaBGP's `AggregatorType` reads it |
| A prefix whose mask is no number (`10.0.0.0/x`) | refused, naming the mask |
| `announce operational` with an unknown kind, or none | refused, naming the command and the kinds |
| `announce operational` with a known kind | refused: Ze does not send OPERATIONAL |
| An attribute that is not a list written twice (`next-hop 1.1.1.1 next-hop 2.2.2.2`) | the first is sent, the line is done, a warning names the dropped value |
| `community`, `extended-community` or `large-community` written twice | the second list is merged into the first, the line is done, no warning |
| `label`, `rd` or `path-information` written twice | the last is sent, the line is done, no warning |
| A route line holding a `\u` escape without four hexadecimal digits | refused, naming the escape and the two ways to write it |
| `split /<n>` shorter than the prefix | the prefix is sent whole, the line is done, a warning says so |
| `watchdog` or `name` as the last word of a route line | the route is sent with neither, as ExaBGP reads the empty word there; for `watchdog` a warning says the route went to no watchdog and names the fix, `watchdog <name>` |
| `watchdog <name>` on an API route | the route is the watchdog's, as at the 6.0 pin (`announce_route` gives it to `add_to_rib_watchdog` with its owner, ExaBGP c43f90f79): the bridge hands it to the `bgp-watchdog` plugin with `request bgp watchdog give`, which sends it now, or, with the `withdraw` flag, holds it until `announce watchdog <name>`. `announce watchdog <name>` and `withdraw watchdog <name>` move it with the watchdog's configured routes. A withdrawal of the route ignores the watchdog, as `withdraw_route` does. A refused send (for example, `bgp-watchdog` is not declared as a `bus > endpoint` or its bus policy refuses sending updates to the peer) is answered `error`, never `done`. 5.0.1 and 4.2 sent such a route at once (`inject_change`); a script written for them that names a watchdog now waits on it |
| `announce watchdog <name>` or `withdraw watchdog <name>` for a watchdog no route names | the line is done and nothing is sent, as at the 6.0 pin (`announce_watchdog` and `withdraw_watchdog` skip an unknown name, `rib/outgoing.py`, and `reactor/api/command/watchdog.py` answers `done`). `bgp-watchdog` refuses such a group, so the bridge sends `request bgp watchdog announce if-exists name <name>`, or `withdraw`, which asks for a success instead. The name is last, after its keyword, so a watchdog called `name` or `peer` is not read as the keyword |
| The script that gave a watchdog routes exits, with `on-exit withdraw` | the BGP engine withdraws the endpoint's originated routes, and `bgp-watchdog` reacts to the generic `bus:participant-exit` lifecycle message by withdrawing the given routes it holds announced, restoring a configured route of the same prefix, and forgetting them all, so a later `announce watchdog <name>` does not bring them back (`_forget_watchdog_owner`, `withdraw_owner`, `rib/outgoing.py` at the pin) |

The route with no carrying peer is refused by Ze itself, as ExaBGP refuses it:
`update text` asks the reactor whether any selected peer is configured for each
announced family (`SelectedPeersCarry`, the families Ze's OPEN offers that
peer) and answers an error before any route of the command is sent. A route a
selected peer is configured for is accepted whatever its session state, which
is ExaBGP's answer too; when no session has the family negotiated Ze answers
status `warning`, and the bridge answers `done`. The standalone runner releases
a dispatch at the answer's terminator, whose message is the failure. Each of the
three terminator kinds releases it, read by its own fields: `end`, `wrn`, whose
text is warning lines and never a failure, and `sum`, which ends an answer that
states counters beside its rows (`docs/architecture/api/ipc_protocol.md`, "Answer
Protocol").
`api-family-carry-v4` covers both directions on a down peer.

Keep-first is the bridge's own work. Ze's update-text parser keeps the LAST of
a repeated attribute, so the bridge forwards only the first, keyed on the ze
keyword. The warnings go to the bridge's log as `exabgp-bridge route line`.
Keep-first covers only the attributes that are not lists. ExaBGP 6.0 merges a
list given twice (`LIST_ATTRIBUTES` and `add_attribute`,
`configuration/grammar/tree/static.py`), so the bridge merges the communities,
the extended communities and the large communities into the first value. A
repeated large community stays in the merged list, which ExaBGP drops as it
merges: Ze drops it on the way out, as RFC 8092 Section 3 requires
("Duplicate BGP Large Community values MUST NOT be transmitted"). A label, an
RD and a path identifier are fields of the NLRI, which ExaBGP sets as it reads
them, so the last one written is the route's. So is the next-hop of a mup or
an mcast-vpn route: ExaBGP reads those two families through `SelectLine`,
which sets the next hop each time it reads one
(`configuration/grammar/tree/select.py`), as 5.0 did, while every other family
keeps the first. ExaBGP 4.2 merged no
list and 5.0 merged only the extended communities. The bridge follows 6.0, so a 4.2 or
5.0 script meets what it would meet on upgrading ExaBGP.

A next hop of the other address family follows ExaBGP's three rules
(`familyNextHop`, `bridge_attribute.go`):

| Route | Next hop | What is sent |
|-------|----------|--------------|
| IPv6 unicast, multicast, labeled, VPN, flow, mup | an IPv4 address | the address IPv4-mapped, `::ffff:<ipv4>`, 16 octets (VPN: behind its zero RD), as ExaBGP's encoder and its `MupNextHop` map it. RFC 2545 Section 3 gives an IPv6 next hop no four octet form |
| IPv6 mcast-vpn, sr-policy | an IPv4 address | the four octets, which these families' next hop allows |
| IPv6 | `self` on an IPv4 session | nothing: the engine refuses the session's address for the route's family (`next hop <address> cannot be sent for route family ipv6/unicast to peer <name>`, with the fixes on its last line, `resolveNextHop` in `reactor/peer.go`), and the script is answered an error, as ExaBGP answers it one |
| IPv4 | `self` on an IPv6 session | the peer's local IPv4 `router-id` (`nhop <router-id>` on traditional IPv4 `nlri add` for `ipv4/unicast`, whether or not Extended Next Hop was negotiated), matching ExaBGP's `Neighbor.ip_self` and `Session.ip_self`. Any IPv4 peer in the same selector keeps `nhop self` |
| IPv4 | an IPv6 address | the route, only to a peer that negotiated the Extended Next Hop capability for the family (RFC 8950 Section 4); otherwise the script is answered an error |

`bridge.Translator` carries `PeerRouterIDs` (peer remote IP to local IPv4
BGP `router-id`) and `WildcardPeers` (targets for an unscoped `*` selector).
For IPv4 `next-hop self` announces (`ipv4/*`), `partitionIPv4NextHopSelf`
partitions targets in order and preserves Ze's native `send bgp ... nhop self`
meaning. Each partition carries `Command.Selector`, so the runner flushes every
partition selector and answers the line once.

In `internal/plugins/exabgp/bridgerun/script.go`, `script.batch` calls
`batchHasNextHopSelf` first. When an IPv6 peer lacks a cached `router-id` or an
unscoped script lacks `WildcardPeers`, `ensurePeerRouterIDs` queries `show bgp
peer | session-facts` once via `Dispatcher`. It caches IPv4 router-IDs from
`bridge.ParseShowNeighborPeers`. When a batch runs `create` or `delete`
neighbor (`batchMutatesNeighbors`), `invalidateRouterIDs` clears the cache. The
next `next-hop self` batch then reads the updated peer set.

<!-- source: internal/exabgp/bridge/bridge_command.go -- Translator, Command, Translator.partitionIPv4NextHopSelf, Translator.routeCommands -->
<!-- source: internal/exabgp/bridge/bridge_batch.go -- dispatchSelector, BatchSelectors, AnswerBatch -->
<!-- source: internal/plugins/exabgp/bridgerun/script.go -- script.batch, script.ensurePeerRouterIDs, script.invalidateRouterIDs -->

ExaBGP 4.2 and 5.0 sent the four octets of an IPv4 next hop in an AFI 2
MP_REACH_NLRI, a malformed UPDATE a peer resets the session on (RFC 7606
Section 7.11), so a 4.2 or 5.0 script meets the mapped form on upgrade. `ze
exabgp migrate` writes the same mapped next hop into a migrated configuration
(`mapIPv6RouteIPv4NextHop`, `internal/exabgp/migration/migrate_routes.go`).

A route line's backslash escapes are resolved before it is split into words,
as every ExaBGP release reads a route command (`unescape` in
`configuration/grammar/lexer.py`; `tokens` in 4.2 and 5.0). `\b`, `\f`, `\n`,
`\r` and `\t` are those characters, `\uXXXX` is the character it names, and
any other escaped character is itself, so `med 100\n` sends MED 100. A
backslash ending the line escapes the space ExaBGP adds before the `;` it
closes an API command with (`read_command`, `configuration/grammar/read.py`),
so it is no word, and `next-hop self \` sends the route alone, as 5.0 did. Only a
route, flow, vpls or attributes line is read that way. A neighbor control, a
refresh or an operational line reaches its converter with its backslashes as
written, as ExaBGP reads those with `shlex.split` on the raw text.

An SRv6 service group that names a SID and no endpoint behavior
(`bgp-prefix-sid-srv6 ( l3-service 2001:db8:1:1:: )`) is sent with the
behavior 0xFFFF, ExaBGP's default for that group. Ze's update text reads an
omitted behavior as 0, so the bridge writes it out. RFC 9252 Section 3.1: "The
opaque SRv6 Endpoint Behavior (i.e., value 0xFFFF) MAY be used when the
advertising router wishes to abstract the actual behavior of its locally
instantiated SRv6 SID."

The label-index Prefix-SID, `bgp-prefix-sid [ <index> ]` or
`bgp-prefix-sid [ <index>, [ ( <base>,<range> ) ... ] ]`, is passed through
unchanged: update text reads the same keyword in the same spelling and writes
the Label-Index and Originator SRGB TLVs (RFC 8669 Sections 3.1 and 3.2).

`bgp-prefix-sid` and `bgp-prefix-sid-srv6` both write the Prefix-SID
(attribute 40), which is not a list attribute, so a line that gives both keeps
the first and warns that the second was dropped, as ExaBGP's API does
(`add_attribute`, configuration/grammar/tree/static.py at f9bfb853b). Ze's own
update text refuses the pair instead.
<!-- source: internal/exabgp/bridge/bridge_attribute.go -- codeRepeat -->

The generic attribute, `attribute [ 0x<code> 0x<flag> 0x<data> ]`, is passed
through as written: update text reads the same keyword in the same spelling
(`docs/architecture/api/update-syntax.md`, "Path Attributes"). It decodes a code
one of its keywords writes into that keyword's typed form (`attribute [ 0x04
0x80 0x00000064 ]` is `med 100`), refuses a malformed value of such a code, and
refuses flags RFC 4271 Section 4.3 forbids a sender, such as `0x60` or `0x70` on
an unknown code, which ExaBGP sends. A generic NEXT_HOP is passed on for update
text to refuse, and never drops the line's `next-hop`. The line keeps one attribute of each type code, as ExaBGP's
`add_attribute` does: a generic attribute after the keyword of the same code,
that keyword after a generic attribute, and a second generic attribute of one
code are each dropped with a warning naming the code in hex and telling the
operator to remove one, the first kept. Two generic attributes of different
codes are both sent.

`api-refusals-v4`, `api-repeated-attributes-v4`, `api-route-forms-v4` and
`api-generic-attribute-v4` are the cases.

<!-- source: internal/exabgp/bridge/bridge_dispatch_answer.go -- terminatorResult -->
<!-- source: internal/component/bgp/reactor/reactor_api_carry.go -- SelectedPeersCarry -->
<!-- source: internal/exabgp/bridge/bridge_attribute.go -- parseRouteAttributes, warnRouteLine, attrValueName, mergedListValue, srv6WithBehavior, genericCode -->
<!-- source: internal/exabgp/bridge/bridge_escape.go -- resolveLineEscapes, errBadEscape -->
<!-- source: internal/exabgp/bridge/bridge_route_forms.go -- splitPrefix, refuseMaskNotNumber -->
<!-- source: internal/exabgp/bridge/bridge_operational.go -- convertOperational -->
<!-- source: internal/exabgp/bridge/bridge_command.go -- Translator.servedSelector, errSelectorMatchesNoPeer -->

## `--encoder` says which format a script reads

`--encoder` (`text` or `json`) is a flag on `ze exabgp plugin`, matching
ExaBGP's `encoder` leaf. An absent flag defaults to `text`, ExaBGP's own
default (`configuration.get('encoder', 'text')`). Each endpoint runs its own
wrapper process, so one daemon can run text and JSON scripts side by side.

The encoder is read together with the script's API version, as ExaBGP main
reads it since e2142a435. The API version is strictly internal to each
translator process (per script): it is never shared between endpoints, never a
bus message, and never an endpoint setting. A script is held to the API of the
first command that tells (`command_api_version` in ExaBGP's
`dispatch/version.py`, `bridge.CommandAPIVersion` here): a first word in
`daemon`, `session`, `system`, `rib`, `peer` is API 6; `neighbor`, or a word
ExaBGP's `translate_v4_to_v6` translates (`announce`, `withdraw`, `teardown`,
`help`, `api version`, `show adj-rib in`, ...), is API 4; anything else,
`group` and a typing mistake included, decides nothing. The hold lasts until
the script exits: when Ze's process manager restarts the endpoint, the new
translator starts fresh from the configured environment setting.

| API version | `--encoder text` (or absent) | `--encoder json` |
|-------------|------------------------------|------------------|
| undecided | 5.x text | 6.0 JSON, envelope `6.0.0` |
| 4 | 5.x text | 5.x JSON, envelope `4.0.1` |
| 6 | 6.0 JSON, and one warning that text is ignored | 6.0 JSON |

A held script writing the other API's command is answered with the reason and
`error`, and the line reaches no peer, as ExaBGP answers its `UnknownCommand`.
`environment { exabgp { api { version auto|4|6; } } }` sets the inherited
`exabgp.api.version` environment variable (read under ExaBGP's spellings,
`exabgp.api.version` before `exabgp_api_version`): `auto` detects per script,
`4` or `6` holds the script from its start, and an invalid value exits the
wrapper at start. A script's `api version` line answers `API version:
<setting> (this helper: <version>)`, and `api version <v>` changes the setting
for that translator process alone.

The version state is one type, `bridge.ScriptVersion`, shared by both the bus
endpoint runner and the standalone runner (`ze exabgp plugin <command>` started
with no hub token, speaking MuxConn on stdin and stdout via `bridge.Bridge`).
The standalone runner reads `exabgp.api.version` from its environment at start,
detects and refuses as above, and answers `api version` itself.

The two APIs read an OPEN and a NOTIFICATION differently, as ExaBGP main writes
them (`response/json.py`, `Notification.v4_data`):

| Field | API 4 (JSON, and the text line) | API 6 JSON |
|-------|---------------------------------|------------|
| `open.capabilities` | keyed by code, `"1"`, `"65"`, body without `code` | keyed by name, `"multiprotocol"`, `"asn4"`, `code` inside the body |
| `notification.data` | hex of the Shutdown Communication decoded (`Shutdown Communication: "bye"`), else of the wire | hex of the wire, length octet included |
| `notification.message` | the Data field made readable | the same |
| `label` of a labeled or VPN route | `[[100]]`, the label alone | `[[100, 1601]]`, with the raw label entry |
| `string` of a flow route | ends with ` next-hop <ip>` when the route has one | the rules alone |
| a labeled or VPN route on a text line | `10.0.0.0/24 label 100 next-hop 1.2.3.4 rd 65000:1` (labels without raw value, next hop before the RD) | (no text) |

Hex is ExaBGP's `hexstring`, `0x` and uppercase. ze's OPEN event carries each
capability as a code, a name and a value, and the translator rebuilds ExaBGP's
body per code from it: the value ze structures for six capabilities, the
payload in hex for every other one. `asn` is the two-octet My AS field, so a
four-octet AS reads 23456, AS_TRANS, as in ExaBGP. An ADD-PATH capability with a
mode RFC 7911 does not define reaches the event as its octets, because ze ignores
it. The translator reads them and shows each family in ExaBGP's words,
`disabled` for 0 and `invalid (<n>)` past 3 (`addPathEntries`).

A `--encoder` value that names neither `text` nor `json` is REFUSED by the
wrapper and by `ze exabgp migrate`.

<!-- source: internal/exabgp/bridge/bridge_encoder.go -- Encoder, ParseEncoder -->
<!-- source: internal/exabgp/bridge/bridge_version.go -- CommandAPIVersion, FormatFor, APIVersionRequest.Answer -->
<!-- source: internal/exabgp/bridge/bridge_event_open.go -- Event.openJSON, openCapabilitiesJSON, capabilityBody -->
<!-- source: internal/exabgp/bridge/bridge_event_notification.go -- notificationData.v4Data, notificationData.readable -->
<!-- source: internal/exabgp/bridge/bridge_event.go -- exabgpNLRIObject, labelValuesOnly, appendFlowStringNextHop -->
<!-- source: internal/exabgp/bridge/bridge_event_text_nlri.go -- appendPrefixExtensive, appendLabelsText -->
<!-- source: internal/exabgp/bridge/bridge_script_version.go -- ScriptVersion.Detect, ScriptVersion.Reset, Event.Line -->
<!-- source: internal/exabgp/bridge/bridge.go -- Bridge.Start, Bridge.dispatchBatch, Bridge.translateAndForward -->
<!-- source: internal/plugins/exabgp/bridgerun/fleet.go -- Fleet.Start, Fleet.Broadcast -->
<!-- source: internal/exabgp/bridge/bridge_lines.go -- ScriptLines.Batch, LineRunner -->
<!-- source: internal/plugins/exabgp/bridgerun/script.go -- script.batch, scriptRunner, script.writeLoop -->

## Script exit, respawn, and route ownership

The translator mirrors the script it runs: when the script exits, the
translator exits with the script's outcome. The translator does not supervise
or respawn its child; Ze's own process manager restarts the endpoint
(translator and script together) according to the endpoint's configured
`external { respawn }` leaf (`respawn false;` leaves it stopped, matching
ExaBGP's `respawn disable`). The wrapper declares `failure-policy: restart` at
Stage 1 so an endpoint without `respawn false;` is restarted by the process
manager and re-declares its virtual session capabilities when it reconnects.

Route ownership belongs to the BGP engine per participant, the same way the
engine owns routes per peer: every route an endpoint announces is held under
that endpoint's authenticated sender identity. Two endpoints announcing the
same prefix hold two independent entries, so one exiting leaves the other's
route intact. When an endpoint process exits, the engine withdraws its
originated routes by default (and `bgp-watchdog` forgets any routes given by
that endpoint upon receiving the generic bus participant-exit lifecycle
message), restoring configured static routes where applicable.

When an endpoint wrapper adopts an ExaBGP API version for its script — at start
when `exabgp.api.version` is pinned, or on the script's first deciding command
when `auto` (`ScriptVersion.SetOnAdopt` -> `script.bindExitDisposition`) — it
states its incarnation's runtime exit disposition through
`ze-plugin-engine:set-exit-disposition` (`sdk.Plugin.SetExitDisposition`):
`keep` for API 4 and `withdraw` for API 6, before the script's first route is
dispatched. An explicit `external { on-exit keep; }` or `external { on-exit
withdraw; }` leaf written by the operator overrides that runtime statement (and
when omitted with no runtime statement, the engine withdraws on exit). Because
the wrapper states `keep` at run time whenever its script is held to API 4,
`ze exabgp migrate` copies `on-exit` verbatim (`keep` and `withdraw` alike) and
leaves the leaf omitted when the ExaBGP process block omitted it. The standalone
runner (`ze exabgp plugin <command>`) mirrors its script's exit and writes no
withdrawals to stdout.

<!-- source: internal/plugins/exabgp/main_sdk.go -- runSDKMode -->
<!-- source: internal/plugins/exabgp/bridgerun/script.go -- script.bindExitDisposition -->
<!-- source: internal/exabgp/bridge/bridge_script_version.go -- ScriptVersion.SetOnAdopt, ScriptVersion.adopt -->
<!-- source: internal/component/bgp/reactor/peer_static_restore.go -- restoreConfigured -->
<!-- source: internal/component/plugin/server/failure_policy.go -- (*Server).applyFailurePolicy -->
<!-- source: internal/exabgp/migration/migrate.go -- exabgpOnExit -->
<!-- source: internal/exabgp/migration/migrate_bus.go -- resolveEndpointOnExit -->

## One script cannot stall another

Each script runs in its own endpoint process with its own bounded stdin event
queue (1000 lines), a prioritized lossless control channel for command replies
(`done`, `error`, `pong`, `status`, `show neighbor`, `peer show`) and the shutdown line, and a single writer
goroutine. A script that stops reading fills only its own pipe and event queue,
where excess BGP events are dropped and counted without blocking other endpoints
or the daemon's event loop, while command replies and shutdown notices are never
dropped behind an event burst. Having one writer goroutine also guarantees that
an event and an ack never interleave on a single line.

<!-- source: internal/plugins/exabgp/bridgerun/script.go -- queueDepth, script.send, script.sendControl -->

## Configured route fields

`ze exabgp migrate` builds the same [NLRI rows](config/syntax.md#nlri-grammar)
that Ze reads from a file. It translates VPLS `endpoint`, `base`, `offset`,
`size` and `route-distinguisher` into `ve-id`, `label-base`, `ve-block-offset`,
`ve-block-size` and `rd`. EVPN `mac-advertisement` and `mac-ip-advertisement`
become `mac-ip`, `ethernet-auto-discovery` becomes `ethernet-ad`, and
`multicast-etag` becomes `multicast`. Flex `announce { ipv4|ipv6 { flow ... } }`
routes split bracketed lists and qualify bare `source`/`destination` prefixes by
family. Each repeated block produces its own update. A route that cannot be
rendered fails the command (including `--dry-run`) before it prints a partial
configuration.
<!-- source: internal/exabgp/migration/migrate_routes.go -- addNLRI -->
<!-- source: internal/exabgp/migration/migrate_serialize.go -- Render -->

## Virtual session capabilities and migration output

A script's virtual session capabilities are declared in the plugin protocol
from the wrapper's `run`-line flags, never from a bridge config section:
address families (`--family`) are declared at Stage 1 (`buildRegistration`),
while route refresh (`--route-refresh`) and ADD-PATH (`--add-path`) are
declared at Stage 3 (`buildCapabilityDecls`, scoped to the peers permitted by
`send > to`). `ze exabgp migrate` reads them from the ExaBGP configuration and
writes them onto each endpoint's `run` line. When two
endpoints declare the same capability code with identical payload bytes toward
one peer, the wire OPEN deduplicates them cleanly; differing values of one
capability code toward one real peer are refused at start and at verify naming
both endpoints, the capability, the two values, and the fix. Because external
endpoint declarations are fixed for the life of the daemon, editing an external
endpoint's `run` line on reload is refused (`RefuseChangedDeclarations`),
naming a restart of `ze`.

`ze exabgp migrate` emits standard `bus { endpoint ... }` stanzas alongside
explicit import and export `final accept` policies on each migrated peer
(including IBGP and template-expanded neighbors) to preserve ExaBGP's exchange
intent under RFC 8212. No global or group accept is added, and a hand-written
Ze configuration must supply explicit policy for intended EBGP exchange just
like any native plugin.

<!-- source: internal/plugins/exabgp/main_sdk.go -- buildCapabilityDecls -->
<!-- source: internal/exabgp/migration/migrate.go -- migrateSingleNeighbor -->
<!-- source: internal/exabgp/migration/migrate_serialize.go -- serializeTreeIndent -->
<!-- source: internal/component/plugin/server/reload_declarations.go -- RefuseChangedDeclarations -->

## Measured per-script cost (Q-E7)

Measured on an Apple M4 Max (`Darwin arm64`, 16 host cores / 64 GiB RAM) running
the `ze` Colima Docker host (`4 vCPUs`, `7.75 GiB` RAM, kernel `7.3.0-ze`) via
`./le perf run dut ze` with `PERF_CONFIGS_DIR` overlays. Each script ran as an
independent external bus endpoint
(`ze exabgp plugin --encoder json -- /bin/sh -c 'cat >/dev/null'`) subscribed to
`bgp:update`, `bgp:state`, and `bgp:negotiated` from `perf-sender` (`send { allow
none; }`). Every run completed with `0` lost routes.

### Optimization progression (5 and 20 scripts)

| Date | Commit | Transport / Change | 100k × 5 Live | 100k × 20 Live | 1M × 5 Live | 1M × 20 Live | 1M × 20 RIB Prop. | 1M `ze` Peak VmRSS (20s) |
|---|---|---|---:|---:|---:|---:|---:|---:|
| 2026-11-25 | `f88708e4dc` | Baseline (`FormatFull` JSON + `map[string]any` + 64-slot `eventChan`) | 279 ms (358k r/s) | 907 ms (110k r/s) | 3,796 ms (263k r/s) | 9,773 ms (102k r/s) | 9,419 ms (106k r/s) | 4,143 MiB |
| 2026-11-26 | `8e17d9a02d` | `FormatBase64` positional `upd` + pooled `MuxConn.CallBatchRPC` + direct unicast renderer | 180 ms (556k r/s) | 301 ms (332k r/s) | 1,713 ms (584k r/s) | 2,679 ms (373k r/s) | 6,178 ms (162k r/s) | 3,232 MiB |
| 2026-11-26 | `9c5da9e2b8` | + Growable lossless `eventQueue` (64→65,536) & 512-event batch drain | **136 ms (735k r/s, 2.05×)** | **266 ms (376k r/s, 3.41×)** | **1,504 ms (665k r/s, 2.52×)** | **2,654 ms (377k r/s, 3.68×)** | **5,490 ms (182k r/s, 1.72×)** | *(not re-sampled)* |

### Full-table feed: 1,000,000 IPv4/unicast routes (`DUT_REPEAT=1` + 1 warmup, `9c5da9e2b8`)

| Scripts | Live Conv. | Live Throughput | Delta vs 0 | Live p99 | Live Withdraw | RIB Prop. Conv. | RIB Prop. Throughput | RIB Prop. Withdraw |
|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 0 | 1,257 ms | 795,544 r/s | baseline | 1,078 ms | 30,070 ms* | 5,534 ms | 180,701 r/s | 1,880 ms |
| 1 | 1,285 ms | 778,210 r/s | −2.2% | 1,084 ms | 1,737 ms | 5,260 ms | 190,114 r/s | 1,834 ms |
| 5 | 1,504 ms | 664,893 r/s | −16.4% | 1,253 ms | 1,932 ms | 5,391 ms | 185,494 r/s | 2,028 ms |
| 20 | 2,654 ms | 376,789 r/s | −52.6% | 2,396 ms | 2,924 ms | 5,490 ms | 182,149 r/s | 31,176 ms* |

*\*An occasional 30 s withdrawal drain spike occurs at 1M routes even at 0 scripts (`1M × 0` live `30,070 ms`; `1M × 20` RIB-prop `31,176 ms`), while `1M × 1/5/20` live withdrawals completed in `1,737 / 1,932 / 2,924 ms`.*

### Standard `./le perf` scale: 100,000 IPv4/unicast routes (`DUT_REPEAT=3` + 1 warmup, `9c5da9e2b8`)

| Scripts | Live Conv. | Live Throughput | Delta vs 0 | Live p99 | Live Withdraw | RIB Prop. Conv. | RIB Prop. Throughput | RIB Prop. Withdraw |
|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 0 | 128 ± 1 ms | 781,250 ± 6,103 r/s | baseline | 85 ms | 596 ms | 513 ± 6 ms | 194,931 r/s | 597 ms |
| 1 | 125 ± 11 ms | 800,000 ± 70,400 r/s | +2.4% | 89 ms | 591 ms | 515 ± 0 ms | 194,174 r/s | 594 ms |
| 5 | 136 ± 16 ms | 735,294 ± 86,505 r/s | −5.9% | 102 ms | 612 ms | 529 ± 4 ms | 189,035 r/s | 624 ms |
| 20 | 266 ± 20 ms | 375,939 ± 28,266 r/s | −51.9% | 209 ms | 726 ms | 543 ± 13 ms | 184,162 r/s | 721 ms |

### Cost breakdown

- **CPU and forwarding backpressure:** Combining `FormatBase64` positional
  counted `upd` lines, pooled `MuxConn.CallBatchRPC`, direct `[]byte` unicast
  rendering (`8e17d9a02d`), and the growable lossless `eventQueue` (`64` initial
  slots growing up to `65,536` by default, configurable via
  `bus > endpoint > delivery-queue-max`, shrinking back to `64` once drained,
  with `512`-event `eventDeliveryBatchMax` drains at `9c5da9e2b8`) eliminated
  lockstep channel blocking on `onMessageBatchReceived`:
  - At **1–5 scripts**, live forwarding is now within `2–6%` of 0 scripts at
    100k (`735k–800k r/s`, **2.05×** baseline at 5 scripts) and **665k r/s** at
    1M × 5 (**2.52×** baseline, faster than the original 0-script baseline of
    `628k r/s`).
  - At **20 scripts**, 1M RIB propagation fully recovered to 0-script speed
    (`182,149 r/s` vs `180,701 r/s`, **1.72×** baseline), 1M live withdrawal
    dropped from `9,657 ms` to `2,924 ms` (**3.3×** faster), and live
    convergence reached **266 ± 20 ms** at 100k (**3.41×** baseline, p99 `855` →
    `209 ms`) and **2,654 ms** at 1M (**3.68×** baseline, `376,789 r/s`). The
    remaining 20-script live delta reflects 4-vCPU contention across `ze` plus 20
    concurrent wrapper processes rather than channel blocking. A slow child
    script still drops at its 1,000-line stdin queue without blocking `ze`.
- **Memory (measured at `8e17d9a02d`):** Eliminating daemon-side `FormatFull`
  JSON and `map[string]any` batch marshaling reduced `ze` peak `VmRSS` at
  1M × 20 scripts by **911 MiB** (`4,143 MiB` → `3,232 MiB`, staying below the
  0-script peak) and cut 100k × 20 peak CPU from `377.7%` to `135.6%`.
  Per-wrapper `VmRSS` remains `~137–158 MiB` because each endpoint execs
  `/usr/local/bin/ze` (read-only text/rodata pages shared in the page cache),
  with actual private physical memory (`docker stats` cgroup delta at 100k) at
  **`~78–93 MiB` per script** plus `~2.4 MiB` for the child `sh`/`cat`.

<!-- source: internal/component/bgp/server/events.go -- onMessageBatchReceived -->
<!-- source: internal/component/plugin/process/delivery.go -- DeliverContext, deliveryLoop -->
<!-- source: internal/component/plugin/process/event_queue.go -- eventQueue, eventDeliveryBatchMax -->
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- deliverChan -->
<!-- source: internal/component/bgp/format/base64.go -- appendBase64Update -->
<!-- source: internal/exabgp/bridge/bridge_raw_render.go -- RenderRawUpdate -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| A peer with `rib from disable` answers a route refresh the way ExaBGP does: Ze re-sends the routes the scripts announced to it and its configured routes, and nothing else. A route-server client with that setting gets the same answer, with no rule of its own and no refusal, because ExaBGP is not a route server and has no behaviour of its own to copy there. Thomas: "ExaBGP cannot be a valid route server. So, don't worry about trying to make it work with Ze because it doesn't work with EXABGP", then "if we copy the current exabgp behavior, we have it's okay" (voice-transcribed) | A special refresh answer for a route-server client with `rib from disable`; refusing that combination at commit | plan/release/fixes/spec-exabgp-origin-intake-compatibility.md | 2026-12-04 |
| Use the 5.0 format for API 4 neighbor inspection. | A separate 4.2 format setting or automatic detection of a 4.2 response profile | plan/release/fixes/spec-exabgp-bridge-show-neighbor.md | 2026-12-03 |
| An ExaBGP script is an ordinary bus endpoint that runs the wrapper; the bridge config section and the internal bridge mode do not exist | A second config root or a second runner for ExaBGP scripts | plan/release/fixes/spec-explicit-plugin-and-attach-config.md | 2026-11-23 |
| The routes of a migrated ExaBGP script skip the RIB, and the switch is on the bus, never on the BGP peer. Each script endpoint that `ze exabgp migrate` writes carries `rib { to disable; from enable; }`: its commands go to the peer exactly as written, withdrawal attributes and grouping kept. Each peer it converts carries the same two lines under `bus { participant <peer path> }`: the routes the peer sends do not enter the RIB. Migration writes `from enable` rather than `from disable`, so the operator sees the switch: no migrated source feeds the RIB, so the RIB has nothing of its own to send a converted peer, and the line matters only once a peer, or a dynamic group's template, sends its received routes to the RIB. Both directions default to `enable`, and each is written on its own. Thomas: "the control of the route should be only done on the bus, not on the peer", then "Yes, it is the right design" for the syntax, then "we do not have to have nothing FROM the rib disable for exabgp - we want option placed there" and "rib { to disable; from enable }: correct" (voice-transcribed) | A RIB or distribution setting in the `bgp` block or on a BGP peer. Sending a migrated script's routes through the RIB's election. Deriving the switch from the wrapper that runs the script. One direction implying the other. Migration writing `from disable`, or leaving the `from` line out | plan/release/fixes/spec-exabgp-origin-intake-compatibility.md | 2026-12-05 |
| ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5 `ready` using Ze's positional wire grammar (`upd <flags> <local-as> <remote-as> <conn-id> <peer> <local> <router-id> <extra-addpath> <n>:<b64-body>`, zero key names, `-` for absent metadata tokens, `0:` for an empty body) over pooled `WriteBatchFrame` `MuxConn` batching while keeping low-frequency control/session events as JSON; `ze exabgp plugin` renders hot IPv4/IPv6 unicast UPDATEs directly into a `[]byte` buffer from wire bytes and falls back to the wire-backed `Event` renderer for non-unicast families and error cases | Requiring operator config changes for raw UPDATE transport, keyword-value wire headers on the UPDATE hot path, netstring `<n>:` length prefixes on short bounded metadata tokens, adding a duplicate `raw-b64` wire-format enum beside `base64`, or routing high-volume unicast UPDATEs through `FormatFull` JSON and `map[string]any` reflection | website/changes/fragments/exabgp-raw-text-event-transport.md | 2026-11-27 |
