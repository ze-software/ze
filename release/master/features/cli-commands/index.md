# CLI Commands

### Every command starts with its verb

Registered operational commands start with a verb. For example, `show`
reads state, `create` adds a runtime resource, and `send` transmits a message.
The words after the verb follow the command's declared path. Some commands also
take `network instance <name>` right after the verb, and then answer for that
[network instance](../../guides/network-instances/index.md#run-a-command-in-one-instance)
alone: `show network instance red rib`. Ze refuses the others. A bare form with no verb is not in the
command tree, and the dispatcher answers `unknown command` for it. `daemon
reload` is now `request reload`, `daemon status` is `show status`, `daemon quit`
is `request halt`, `daemon shutdown` is `request shutdown`, and `bgp summary` is
`show bgp peer`.
<!-- source: internal/component/command/verbs.go -- Verbs -->
<!-- source: internal/component/command/instance_line.go -- SplitInstance, AnswersInInstance -->

`stop`, `restart`, and `reboot` retain their bare SSH exec spelling as controls.
The adapter sends their canonical `request shutdown`, `request restart` and
`request reboot` commands through the authenticated session executor. Interactive
stop/restart controls require confirmation before that same dispatch.
<!-- source: internal/plugins/signal/main.go -- Commands table ExecCommand column -->
<!-- source: internal/component/ssh/ssh.go -- execMiddleware lifecycle interception -->

Every subcommand of `ze show`, `ze clear`, `ze monitor`, `ze request`, `ze set`,
and `ze delete` resolves against the daemon's own registrations. The verb-relative
tree is built from the same registration set the dispatcher is keyed on, so the
client and the daemon cannot disagree about which words are a command.
<!-- source: internal/component/cli/client/verb_tree.go -- BuildVerbCommandTree, AbsoluteVerbPath -->

A local in-process handler is refused for any argv that reaches a declared
command below it. `show interface` is registered at two words and takes an
interface name, so `scan`, `rate`, `pppoe-client` and `delegated-prefix` go to
the daemon rather than being read as interface names.
<!-- source: internal/component/command/local.go -- LookupLocal prefix refusal -->

### Peer selectors on a destructive command

A command that acts on one peer can take a name, an address or an AS
selector such as `as65001`. On `show bgp peer`, use `| limit asn 65001`
to select peers in that AS. The filter `| limit name as65001` selects
a peer named `as65001`.
<!-- source: internal/component/plugin/dispatch/command.go -- ResolveSinglePeer -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes, peerLimitSelectors -->

A command that acts on ONE peer refuses a wildcard (`*` or empty), refuses an
exclusion selector (`!edge1`, `!as65001`, `!10.0.0.0/24`), and refuses a selector
that matches more than one peer. It never guesses which peer was meant. An
unresolvable selector is an error with the selector quoted, rather than a no-op
reported as success. A `show` command that narrows a list still accepts an
exclusion, because a complement is a good answer when the command filters rather
than acts.
<!-- source: internal/component/plugin/dispatch/command.go -- ResolveSinglePeer, ErrExcludePeerSelector -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- handleTeardown, handleBgpPeerFlush -->

### Positional arguments

Every declared argument kind takes part in positional matching, typed kinds
included, and mandatory definitions are offered a token before optional ones. A
`uint16` port no longer skips its token and then fails with `required argument
missing`, and an optional string can no longer starve a required argument of its
value. One spare token becomes the peer selector when the command declares that
it requires one, no selector arrived out of band, and exactly one token is spare,
which is what makes `delete bgp peer 127.0.0.1` work, and
`create bgp peer 127.0.0.1 asn 65001` with it: the keyword-value pairs are
consumed first, so the address is the one token left over.

A SECOND fault in the tail (a keyword with no value, a value its leaf refuses,
a word no leaf takes) leaves the selector unbound, and the answer names that
fault: `create bgp peer 192.0.2.7 asn 65002 router-id` says `router-id requires
a value`. The selector guard speaks only when the selector is the one thing
missing. A line with several faults is refused once, with each fault on a line
of its own and the fix last, so fixing the first fault does not lead to a
second refusal for the next one. Each mandatory argument the line leaves out
is one of those faults, named with the words that supply it, so `create bgp
peer` alone is told both that the selector and that asn are missing, and,
because nothing else is wrong, is given the whole command to type:

```
this command has 2 faults, so Ze did not run it
Ze runs a command only when every word of it is valid, and each line below is one fault:
- create bgp peer requires a selector: create bgp peer <selector> (Address of the peer to create)
- required argument missing: asn, as in 'asn <asn>'
fix: create bgp peer <selector> asn <asn>
```

Every route gives the same fix: a plugin's command, a subsystem's, and a
command answered in the `ze` process itself (`ze <verb>` writes the command
with its `ze` prefix). A single missing mandatory argument follows the same
correction path, without a count of faults:

```
required argument missing: asn
This command needs asn: The value is 1 to 4294967295, in asplain or asdot notation. Ze stores the
decimal form whichever notation you typed. AS 0 is refused, because RFC 7607 reserves it.
fix: create bgp peer 192.0.2.7 asn <asn>
```

A line that holds any other fault, such as a keyword with no value, keeps the
general fix. `clear l2tp session id 7 cause invalid actor` answers:

```
this command has 2 faults, so Ze did not run it
Ze runs a command only when every word of it is valid, and each line below is one fault:
- clear l2tp session id cause: "invalid" is not an unsigned integer
  cause accepts a value in 0..4294967295
- actor requires a value: it is the last word, so nothing follows it to read as its value; write the value right after the keyword, as in 'actor <actor>'
fix: correct each fault listed above, then type the command again
```
<!-- source: internal/component/plugin/dispatch/command.go -- Dispatch, argFaultOutsideSelector -->
<!-- source: internal/component/command/argfaults.go -- ArgumentFaults, newArgumentFaults -->
<!-- source: internal/component/plugin/dispatch/arg_faults.go -- restateArgumentFaults -->
<!-- source: internal/component/command/argfaults.go -- RestatedForLine -->

A value that sits BETWEEN two keywords reaches the leaf the model anchored to
the first of them. A leaf declared on a grouping container carries that
container's name. That name is the word the operator types the value after, so
`send bgp <selector> unicast <prefix>` binds the selector and leaves the
prefix to the handler. The shape-based fallback stays for a command that
anchors nothing, and both refuse ambiguity: two candidates name none.
<!-- source: internal/component/plugin/dispatch/command.go -- matchCommandTokens, anchoredDef, implicitSelectorDef -->
<!-- source: internal/component/command/argbind.go -- ValidateArgs, positionalDef -->
<!-- source: internal/component/config/yang/command.go -- appendAnchored -->

### A command declares what its answer holds

A command declares whether its answer holds rows or one document, and which of
its fields hold an IP address. The CLI refuses an operator that declaration
cannot support, by name, before the command runs:

```
show bgp update-delay | count
count cannot apply here: this command answers one document, and count acts on rows; to act on the rendered lines instead, use | text | count
```

`ze help command "<path>" '|' json` lists the operators a declared command
supports, and it reads the same declaration, so the published list and the
runtime cannot disagree. `| resolve` and `| origin` are listed only where the
command declares a field that holds an address.

Every `show bgp` command declares one. Go compiled into the daemon declares
eight paths (`show bgp peer`, `show bgp update-delay`, `show bgp irr`,
`show bgp irr check`, `show bgp reject-asn`,
`show bgp reject-asn known transit-free`, `show bgp decode`, and
`show bgp encode`). BGP's RIB provider declares its shape, columns, table cells,
and address fields on its hidden command `request bgp rib provider-query`
(`show rib bgp`). A plugin process declares the other three `show bgp` paths in
its startup message: `show bgp rpki`, `show bgp rs`, and `show bgp healthcheck`. An
undeclared command still refuses what it cannot support, from the answer it has
in hand, after it runs.
No operator selects one list out of an answer that holds several, so that
refusal names the route the CLI does offer: a row operator placed after
`| text` acts on the rendered lines.

```
match needs rows, and this answer has none: it holds several lists (edges, nodes)
no pipe operator selects one of these lists, but after '| text' match acts on the rendered lines instead
fix: | text | match peer/upstream
```
<!-- source: internal/component/command/pipe.go -- validateDeclaredShape -->
<!-- source: internal/component/command/pipe.go -- rowOperatorRefusal -->
<!-- source: internal/component/command/answer_shape.go -- RegisterShape, RegisterAddressFields, RegisterPluginShapes -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerShapes -->
<!-- source: internal/component/plugin/server/startup.go -- registerPluginShapes -->

### Protocol Tools

| Command | Description |
|---------|-------------|
| `ze bgp decode` | Decode BGP message from hex to JSON |
| `ze bgp encode` | Encode text route command to BGP wire hex |

<!-- source: internal/component/bgp/cli/main.go -- bgp decode/encode dispatch -->

### Configuration Management

| Command | Description |
|---------|-------------|
| `ze config validate <file>` | Validate configuration file |
| `ze config edit` | Interactive configuration editor |
| `ze config migrate` | Rewrite a config in the set or hierarchical form |
| `ze config fmt` | Format and normalize config file |
| `ze config dump` | Dump parsed configuration tree |
| `ze config diff <a> <b>` | Compare two configuration files |
| `ze config set` | Set a configuration value programmatically |
| `ze config import` | Import a configuration file into ze |
| `ze config rename` | Rename a configuration element |
| `ze config archive <name>` | Archive config to a named destination ([guide](../../guides/config-archive/index.md)) |
| `ze config history` | List rollback revisions |
| `ze config rollback <N>` | Restore revision N |

<!-- source: internal/component/config/cli/main.go -- config subcommand dispatch -->
<!-- source: internal/component/config/cli/cmd_archive.go -- archive subcommand -->
<!-- source: internal/component/config/cli/cmd_validate.go -- validate command -->
<!-- source: internal/component/config/cli/cmd_migrate.go -- migrate command -->
<!-- source: internal/component/config/cli/cmd_dump.go -- dump command -->
<!-- source: internal/component/config/cli/cmd_diff.go -- diff command -->

`ze config diff` compares every root of the two configurations: the `bgp`
block as resolved values after template expansion, every other root as
written (for example, `~ bus/hub/client/edge-01/address: 10.0.0.1 -> 10.0.0.2`).
It also reports entry-order changes for every YANG `ordered-by user` list,
including nested lists outside BGP. Plain-list reorder alone reports
`No differences`. Comparisons need no BGP block.
<!-- source: internal/component/config/infra/diff.go -- DiffConfigs --> Ordered sequences use the existing
`@<list-name>` metadata key at their full config path: text shows, for example,
`~ firewall/table/wan/chain/input/@term: [b a] -> [a b]`; JSON puts that path
under `changed` with `old` and `new` arrays. Inserting or deleting entries changes
the sequence too; adding or removing the whole list uses `added` or `removed`.
Files, stored sources and
rollback revisions use the same comparison, and changed secret values remain
masked in both output shapes. The text of a configuration template is shown with
each secret in it masked. When a secret in it changed and the two masked texts do
not show it, the text line ends with ` (secret changed)` and the JSON entry holds
`secret-changed`.
<!-- source: internal/component/config/cli/cmd_diff.go -- compareDiffInputs -->
<!-- source: internal/component/config/infra/diff.go -- diffListOrders, maskDiffSecrets -->

Interactive `ze config edit` and `ze cli` authenticate over SSH and open the
`ze-cli` subsystem to run `cli.Model` locally on the client terminal
(`internal/component/cli/localclient.RunLocalInteractiveSession` ->
`cli.NewRemoteModelSession` with `RemoteCompleter` and `RemoteEditorBackend`).
Keystrokes, resizing, scrolling, diff gutters, and static Tab completion run
locally while the daemon owns drafts, candidate validation, secret masking,
commits, RBAC, and command history. Connecting to a daemon without `ze-cli`
fails closed with a 3-part `opererr` naming `ze ssh`. `ze ssh` and plain
`ssh user@router` continue to run their models in the daemon over an SSH PTY. A
named stored config selects that config, not another config with the daemon's
active path. Invalid or missing selections are refused.

`ze config edit -f <file>` edits a loose file offline. It does not bypass an
active writer's store lock. For a running daemon, omit `-f`. It refuses a name
the folder's store holds as a stored config, naming `ze config edit <name>`.
<!-- source: internal/component/config/cli/editor_stdin.go -- refuseFileModeStoredConfig -->
<!-- source: internal/component/config/cli/cmd_edit.go -- runStoredEditor -->
<!-- source: internal/component/cli/localclient/local_session.go -- RunLocalInteractiveSession -->
<!-- source: internal/component/cli/remote_session.go -- RemoteModelSession, NewRemoteModelSession -->
<!-- source: internal/component/cli/remote_completer.go -- RemoteCompleter -->
<!-- source: internal/component/cli/remote_editor.go -- RemoteEditorBackend -->
<!-- source: internal/component/cli/sshclient/terminal.go -- RunInteractive -->
<!-- source: internal/component/ssh/session.go -- parseSessionRequest -->
<!-- source: cmd/ze/hub/session_factory.go -- buildSessionModelFactory -->

### Schema Discovery

| Command | Description |
|---------|-------------|
| `ze schema list` | List all registered YANG schemas |
| `ze schema show <module>` | Show YANG content for a module |
| `ze schema handlers` | List handler→module mapping |
| `ze schema methods [module]` | List RPCs from YANG modules |
| `ze schema events` | List notifications from YANG |
| `ze schema protocol` | Show protocol version and format info |

<!-- source: internal/component/config/yang/cli/main.go -- schema subcommand dispatch -->

### Daemon Control

| Command | Description |
|---------|-------------|
| `ze start <config-file>` | Start daemon with configuration |
| `ze signal reload` | Send SIGHUP and reload configuration |
| `ze signal stop` | Graceful shutdown (no GR marker) |
| `ze signal restart` | Graceful restart (writes GR marker, then shuts down) |
| `ze signal status` | Dump process status (SIGUSR1 equivalent) |
| `ze signal quit` | Send SIGQUIT, dump goroutines, and halt |
| `ze status` | Check if daemon is running |

Each `ze signal` subcommand sends one SSH exec command to the daemon. `reload`
sends `request reload`, `status` sends `show status`, and `quit` sends `request
halt`. `stop`, `restart`, and `reboot` keep their bare spelling on the SSH wire;
the adapter maps them to the canonical lifecycle request before authorization,
accounting and response completion.
<!-- source: internal/plugins/signal/main.go -- Commands registry, ExecCommand column -->

### Runtime Interaction

| Command | Description |
|---------|-------------|
| `ze cli` | Local-render interactive CLI over `ze-cli` (`cli.Model` via `RemoteModelSession`, `RemoteCompleter`, `RemoteEditorBackend`; `-c <cmd>` for one-shot SSH `exec`) |
| `ze ssh` | Server-hosted interactive SSH PTY terminal (shares `--remote`/`--user`/`--ai-*` flags; refuses `-c`, pointing to `ze cli -c`) |
| `ze show <command>` | Read-only daemon commands |

<!-- source: internal/component/cli/client/main.go -- runSSH, runBGP, runLocalInteractiveSession, runSSHInteractiveSession -->
<!-- source: internal/component/cli/client/register.go -- init -->

**Ping and traceroute:** `show ping` and `show traceroute` run one-shot ICMP checks from the router itself using ze's internal engine -- no daemon required, they work as local handlers. `monitor ping` and `monitor traceroute` open a live, continuously-updating view (Ctrl-C to stop); pipe either through `| log` for scrollback, or add `| resolve` / `| origin` to enrich traceroute hops with reverse DNS or ASN info. They send from the default [network instance](../../guides/network-instances/index.md) only.
`size` sets the ICMP payload length (1-65507), not the total packet: unlike `ping(8)`'s "64 bytes" (56 payload + 8 header), `size 1400` sends 1400 payload bytes on top of the ICMP and IP headers. Both `show ping` and `monitor ping` take `count` (1-100) and `size`; omitting `count` on `monitor ping` is what makes it stream until Ctrl-C, and it additionally takes `interval` (100ms-30s).
```
ze show ping 8.8.8.8 count 5 timeout 3s
ze show ping 8.8.8.8 size 1400
ze show traceroute 8.8.8.8 max-hops 10 probes 1
ze cli -c "monitor ping 8.8.8.8 interval 500ms"
ze cli -c "monitor ping 8.8.8.8 count 5 size 1400"
ze cli -c "monitor traceroute 8.8.8.8 | log | resolve"
```
<!-- source: internal/component/ping/cmd/register.go -- showPingLocal, monitorPingLocal -->
<!-- source: internal/component/traceroute/cmd/register.go -- showTracerouteLocal -->
<!-- source: internal/component/cli/model_ping_test.go -- parsePingMonitorArgs -->
<!-- source: internal/component/cli/model_traceroute_test.go -- parseTracerouteMonitorArgs -->

**Live peer dashboard:** the bare `monitor bgp` in the interactive CLI opens a live dashboard showing router identity, a sortable colour-coded peer table with update rates, and a drill-down detail view. It refreshes every second. Use j/k to move, s/S to sort, Enter for detail, and Esc to exit. The State column shows Established in green, Connect, Active, OpenSent and OpenConfirm in yellow, and Idle in red. Reason shows the code and, when a retry is pending, a countdown such as `connect-refused (retry 12s)`. A prefix limit that stops a session with no reconnect configured shows Idle with reason `prefix-limit`. The peer commands report its lifecycle as `idle-hold`. A `monitor bgp` line with a pipe operation or a word after it, such as `monitor bgp | limit peer 192.0.2.1`, starts an event stream narrowed by its filters instead.
<!-- source: internal/component/cli/model_dashboard.go -- isDashboardCommand -->
<!-- source: internal/component/cli/model_dashboard_render.go -- dashboardStateName, stateColor, dashboardReason -->

### Demo: Check a connection to another router

Routers use the Border Gateway Protocol (BGP) to exchange routes. We’ll find one neighbour on the dashboard and check whether its connection is up.

[Download the asciicast recording](../../../../assets/demos/cli-dashboard.cast?v=699b284491) · [Plain-text transcript](../../../../assets/demos/cli-dashboard.txt?v=4f47cea2bb)

Recorded with Ze dev-26.51.50 on macOS and Linux using Ze recorder. Duration: 33 seconds.

```console
$ ssh ze-demo
ze> monitor bgp

The dashboard polls three local BGP sessions. Press "s" to sort by the next column, use the arrow keys to select a peer, and press Enter for live session details. Press Escape to return and "q" to leave the dashboard.
```


**Commit confirmed:** The editor supports `commit confirmed <seconds>` for safe remote changes. The config is applied immediately but auto-reverts if `commit accept` is not issued within the timeout window (1-3600 seconds). Use `commit abort` to revert manually. A plain commit is `commit now`; `commit verify` validates without applying. Modeled after Junos commit confirmed.
<!-- source: internal/component/cli/model_load.go -- cmdCommitConfirmed -->

**Commit monitored:** `commit monitored <seconds>` applies a change that can cut you off, and watches your connection for that time. Ze rolls the change back when your client misses too many heartbeats in a row, or when a new SSH login does not work. If both hold until the end, the change is permanent, and you type no second command.

- You need a client of Ze: `ze cli`, `ze config edit <name>` or `ze ssh`. Ze refuses the command from another SSH client, such as OpenSSH, and in the web editor, and applies nothing.
- Your client logs in a second time. A one-time password cannot do that, so use `commit confirmed` with one.
- The time must be longer than the heartbeat interval times the loss limit. With the defaults, 1 second and 3 losses, the range is 4 to 3600 seconds.

[Commit Monitored](../../guides/config-editor/index.md#commit-monitored) describes the messages, the settings for a slow line, and what the command does not promise.
<!-- source: internal/component/config/confirm/monitored.go -- Window.Monitored -->
<!-- source: internal/component/ssh/heartbeat_admit.go -- monitoredSession.Admit, refusePeriod -->
<!-- source: internal/component/cli/commit_window.go -- WindowCommit.RunMonitored -->

**Command history persistence:** Both `ze config edit` and `ze cli` persist command history to the `database/` store. History survives graceful session close and application restarts, is stored per-mode (config vs operational) and per-user, with consecutive dedup and a configurable rolling window (default 100, max 10000). Accepted commands are immediately browsable; storage publication runs on one session-owned worker rather than blocking input, timers or command results. Waiting whole snapshots coalesce to the newest for each mode. Graceful model shutdown drains them before releasing the store; abrupt process death can lose queued history. With no store, history stays in memory. This does not change draft, configuration or commit durability, and independent sessions retain their existing whole-snapshot overwrite behavior rather than merging histories.
The SSH model owner's `Server.Stop` waits for admitted model cleanup before its caller may release the store, including disconnected channels. Its network shutdown timeout does not discard accepted history. Concurrent terminal channels on one SSH connection each close their own model.
The daemon retains hook-built SSH through the plugin server's `OnStop` callbacks. `runYANGConfig` owns one immediately deferred `sync.OnceFunc` stop, so normal shutdown and startup failure both join SSH cleanup before its caller releases the store. Hook admission seals and joins an in-flight constructor; callback order does not matter.
<!-- source: internal/component/ssh/ssh.go -- Stop, sessionCloseMiddleware -->
<!-- source: internal/component/ssh/model_lifetime.go -- modelSessions, modelSession -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: cmd/ze/hub/infra_setup.go -- setupHubManagement -->
<!-- source: internal/component/cli/history.go -- History type -->

History publication failures reach the model's close error. The latest completed
write outcome is retained separately for each mode; a successful later write
clears that mode's failure. Configuration and operational recall follow the same
eligibility policy on browser and SSH entry: automatic configuration entry
records under configuration mode, while mode/exit and lifecycle controls do not
add entries. Browser HTTP adapters use the same History producer and keys, with
bounded owners that survive editor discard; independently opened SSH and browser
owners keep the documented whole-snapshot overwrite behavior.
<!-- source: internal/component/cli/history.go -- LastWriteError -->
<!-- source: internal/component/cli/history_policy.go -- HistoryCommandMode -->
<!-- source: internal/component/web/editor_history.go -- RecordHistory, Close -->

**Login warnings:** When an operator connects via SSH, ze checks for conditions requiring attention and displays warnings in the welcome area. Each warning includes a message and an actionable command. Currently checks for stale prefix data (peers with `prefix-updated` older than 6 months); run `update bgp peer * prefix` to refresh from PeeringDB.
<!-- source: internal/component/ssh/session.go -- createSessionModel login warning collection -->

**Fleet device registry, reporting, metric history, and alarms:** On a hub serving managed clients, `show fleet devices` lists every declared or recorded device with its connection state, configuration state, labels, versions, and timestamps; `show fleet devices | limit label <key>=<value>` narrows the table by declared label; `show fleet device | limit name <name>` returns one device's full detail document; `show fleet device inventory` lists the last reported hardware and software summary of every device, and `| limit name <name>` narrows that list to one device; `show fleet device health` lists the last reported per-component health of every device, and `| limit name <name>` narrows that list to one device; `show fleet health` summarizes healthy, degraded, down, and unreported counts across declared devices; `show fleet sample latest` returns latest per-device metric observations (with `device`, `label`, `figure`, `reduce`, and `rank` pipes); `show fleet sample series` returns dual-resolution time series (with `declared`, `device`, `label`, `label-absent`, `version`, `figure`, `from`, `until`, `reduce`, and `points` pipes, plus `whole-period` and `part-period` counts on reduced set rows); `show fleet sample storage` reports hub-wide history budgets, retention, checkpoint health, and caller-scoped device byte usage; `show fleet alarm` returns bounded pages of open hub-derived alarms (with derived `hidden-behind` cause IDs, `severity`, `kind`, `device`, `hidden`, `cursor`, and `first` pipes plus full authorized counts); and `show fleet alarm history | limit name <name>` returns bounded pages of one device's retained alarm openings and clearings (with derived `hidden`, `hidden-behind`, and `hidden-unknown` overlap markers and `cursor`/`first` pipes). All eleven commands are builtin RPCs served identically on CLI, SSH, MCP, REST, gRPC, and the web command line, with caller-scoped local device visibility and key completion (`name`) after `| limit ` on the per-device commands.
<!-- source: internal/component/managed/cmd_devices.go -- handleFleetDevices, handleFleetDevice, requireFleetDeviceLimit -->
<!-- source: internal/component/managed/cmd_reports.go -- handleFleetDeviceInventory, handleFleetDeviceHealth, handleFleetHealth -->
<!-- source: internal/component/managed/cmd_history.go -- handleFleetSampleLatest, handleFleetSampleSeries, handleFleetSampleStorage -->
<!-- source: internal/component/managed/cmd_alarms.go -- handleFleetAlarm, handleFleetAlarmHistory -->

**Plugin debug shell:** `ze bgp plugin cli` connects to the daemon via SSH, runs the 5-stage plugin handshake, and then runs each line as a Ze command, within the rights of the user who logged in. Developers can see the answer that a plugin gets for a command. `--name` sets the plugin name. The shell receives no events: `ze cli -c "monitor event"` shows them.
<!-- source: internal/component/bgp/cli/cmd_plugin.go -- cmdPluginCLI -->

### Other

| Command | Description |
|---------|-------------|
| `ze plugin <name>` | Run a registered plugin |
| `ze exabgp plugin` | Run ExaBGP plugin with ze bridge |
| `ze exabgp migrate` | Convert ExaBGP config to ze |
| `ze completion bash/zsh/fish/nushell` | Generate shell completion scripts |
| `ze show plugin list` | List the plugins compiled into this binary |

<!-- source: internal/plugins/completion/main.go -- completion subcommand -->
<!-- source: internal/component/plugin/cli/main.go -- plugin subcommand -->
<!-- source: internal/plugins/exabgp/main.go -- exabgp subcommand -->
