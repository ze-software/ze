# CLI Reference

Ze provides an interactive CLI and single-command execution for runtime queries and control. Interactive `ze cli` connects over the `ze-cli` SSH subsystem and renders `cli.Model` locally on your terminal, `ze ssh` (and plain `ssh user@router`) opens a server-hosted SSH PTY terminal rendered on the daemon, and `ze start --cli` attaches a console to the daemon it starts, in the same process.
<!-- source: internal/component/cli/client/main.go -- Run, RunAttached, runLocalInteractiveSession, runSSHInteractiveSession -->
<!-- source: internal/component/cli/localclient/local_session.go -- RunLocalInteractiveSession -->

## Usage

```bash
ze cli                                                          # Interactive CLI with tab completion
ze ssh --remote router --user admin                             # Server-hosted interactive SSH PTY terminal
ze cli -c "show bgp peer"                                       # Execute single command and exit
ze cli -c "show bgp peer | limit name Ze2"                     # Select the configured name
ze cli -c "show bgp peer Ze2"                                  # Shortcut for the same peer
ze cli -c "request peer upstream1 teardown 2"                   # One-shot command (full access)
ze start --cli                                                  # Start the daemon and attach a console
```

### Modes

| Command | Access | Use Case |
|---------|--------|----------|
| `ze cli` | Interactive, full | Local-render terminal over `ze-cli` (`cli.Model` runs locally) |
| `ze ssh` | Interactive, full | Server-hosted interactive SSH PTY terminal |
| `ze show <cmd>` | Read-only | Scripting, monitoring dashboards |
| `ze cli -c <cmd>` | Full | Automation, route injection (one-shot SSH `exec`) |
| `ze start --cli` | Interactive, full | Running the daemon and operating it from one terminal |

Interactive `ze cli` and live stored `ze config edit` authenticate once over SSH, open the `ze-cli` subsystem (`sshclient.OpenCLISubsystem`), and run Bubble Tea (`cli.Model`) locally on `/dev/tty` (`localclient.RunLocalInteractiveSession` -> `cli.NewRemoteModelSession`). Keystrokes, terminal resizing, viewport scrolling, diff gutters, static Tab completion, and live views/countdowns render locally with zero SSH round trips, while the daemon executes commands, enforces validation, secret masking, RBAC, and audit logging.
<!-- source: internal/component/cli/remote_session.go -- RemoteModelSession, NewRemoteModelSession -->
<!-- source: internal/component/cli/remote_editor.go -- RemoteEditorBackend -->

If the target router does not support `ze-cli` (an older Ze release), `ze cli` and live stored `ze config edit` fail closed before opening Bubble Tea with a 3-part `opererr` telling you to run `ze ssh` (such as `ze ssh --remote <host[:port]>`), never silently falling back to a server PTY.
<!-- source: internal/component/cli/sshclient/subsystem.go -- OpenCLISubsystem, ErrCLISubsystemUnsupported -->
<!-- source: internal/component/cli/client/main.go -- runLocalInteractiveSession -->

On connect, `ze cli` sends its compiled schema bundle hash in `hello` and caches fetched bundles under `$XDG_CACHE_HOME/ze/schemas/<hash>.json.gz` (default `~/.cache/ze/schemas/<hash>.json.gz`), verifying content hashes atomically on disk and falling back to an in-memory session copy if the cache directory is unwritable.
<!-- source: internal/component/cli/schema_cache.go -- SchemaCache, LocalSchemaBundle -->

`ze ssh` (and plain `ssh user@router`) opens the server-hosted interactive SSH PTY terminal using the same connection and AI flags as `ze cli` (`--remote`/`--host`, `--user`/`-u`, `--ai-profile`, `--no-ai`, `--ai-endpoint`, `--ai-model`). It refuses `-c` and unexpected positional arguments with a message pointing to `ze cli -c "<command>"` and `ze ssh --remote <host[:port]>`.
<!-- source: internal/component/cli/client/main.go -- runSSH, sshUsage, runInteractiveCLI -->
<!-- source: internal/component/cli/client/register.go -- init -->
<!-- source: internal/component/cli/sshclient/terminal.go -- RunInteractiveWithAI -->

With `ze.cli.transcript` enabled, `ze cli -c` records the command and its rendered
answer under `$XDG_DATA_HOME/ze/transcripts/`. This includes commands served
locally, which need no SSH credentials or running daemon. See
[transcript recording](../configuration-model/index.md#environment-block) for file ownership and defaults.
<!-- source: internal/component/cli/client/main.go -- runBGP, runOne, openOneShotTranscript -->

### SSH idle timeout

`environment ssh idle-timeout` sets how many seconds an SSH connection can stay
silent. The default is 600 seconds. Receiving or sending data restarts the idle
period, so an active terminal or monitor can stay connected beyond that duration.

The `ze.ssh.idle-timeout` environment variable (`ZE_SSH_IDLE_TIMEOUT`), set
before ze starts, overrides the configured value. Setting `ZE_SSH_IDLE_TIMEOUT=0`
disables the idle timeout. A negative, overflowing, or unparsable value is
ignored in favor of the configured leaf (or 600 seconds) and reported by
`ze doctor` under `doctor-env-invalid-value`.
<!-- source: internal/component/ssh/ssh.go -- Server.Start, Server.IdleTimeout -->
<!-- source: internal/component/ssh/idle_timeout.go -- IdleTimeoutEnvKey, resolveIdleTimeout -->
<!-- source: internal/component/ssh/yang/ze-ssh-conf.yang -- environment/ssh/idle-timeout -->

### SSH heartbeat

[`commit monitored`](../config-editor/index.md#commit-monitored) uses these settings. It rolls a
change back when your client misses too many heartbeats of the router in a row.

When you work over a slow or unreliable connection, you can ask for more time on
your own machine. The router has the same two settings
([SSH heartbeat](../configuration-model/index.md#ssh-heartbeat)). Ze uses the two values of one
side, yours or the router's, and never mixes them: it takes the side whose interval
times loss limit is longer. A setting that you leave out counts as its default, 1 or 3.
If both times are equal, or you set neither, the router's values apply. So a higher
loss limit of your own changes something only when it makes your time the longer one:
with 2 and 10 on the router, which is 20 seconds, a loss limit of 15 changes nothing.

The period that you type must be longer than that time. With a loss limit of 20, Ze
refuses `commit monitored 15`, applies nothing and names the shortest period that works
([How long the period must be](../config-editor/index.md#how-long-the-period-must-be)).

| Setting | Option | Variable | Range |
|---------|--------|----------|-------|
| Seconds between two heartbeats | `--system-ssh-heartbeat-interval` | `ze.system.ssh.heartbeat.interval` | 1 to 60 |
| Losses in a row that roll a change back | `--system-ssh-heartbeat-loss-limit` | `ze.system.ssh.heartbeat.loss-limit` | 1 to 60 |

Type an option before the command:

```bash
ze --system-ssh-heartbeat-loss-limit 20 cli
```

To keep a value for every session, write it in the `ze.conf` of your own machine:

```ze
system {
    ssh {
        heartbeat {
            loss-limit 20;
        }
    }
}
```

An option wins over a variable, and a variable wins over `ze.conf`. `ze cli`, `ze ssh` and `ze config edit`
all read these settings.

Ze refuses an option out of range before it connects. A variable out of range, or
a `ze.conf` that Ze cannot read, does not stop the session. It opens with a
warning that names the variable or the file, why Ze cannot use it, and the command that
shows or repairs it. Ze does not use that value. In place
of a refused variable it uses the value in your `ze.conf`, when there is one.
`ze ssh` prints the warning before the session takes the screen, so you see it
again when you leave.

On a router, the default `ze.conf` is the router's own configuration. When your account
has no right to read it, Ze uses no heartbeat setting from it and gives no warning,
because there is nothing for you to repair. To use settings of your own there, write them
in a file and name it:

```bash
ze --config-file "$HOME/ze.conf" cli
```

A file or a folder that you name yourself, with `--config-file`, `--config-dir` or their
variables, always gives a warning when Ze cannot read it. A file that does not exist gives none.
<!-- source: internal/component/cli/sshclient/heartbeat_settings.go -- unreadableConfigWarning, unreadableConfigFix -->
<!-- source: internal/component/resolve/cli/local_config.go -- ReadLocalConfig, LocalConfigError -->
<!-- test: internal/component/cli/sshclient/heartbeat_warning_test.go TestUnreadableConfigWarning -->
<!-- source: internal/component/cli/sshclient/heartbeat_settings.go -- operatorHeartbeatSettings, writeHeartbeatWarnings -->
<!-- source: internal/component/cli/localclient/local_session.go -- settingsLoginWarnings -->

### SSH login mode

A plain `ssh` login to the daemon opens on the operational prompt (`ze>`).
To open logins in the configuration editor (`ze#`) instead, set:

```ze
set environment ssh login-mode configuration
```

Run `commit` in the editor, then open another SSH session to check the prompt.

The web interface offers the same choice as Login Mode on its Services > SSH
page.
<!-- source: internal/component/web/page_services.go -- sshLoginModeField -->

The setting is read at each login, so a commit applies to the next one and
sessions already open keep their mode. The `ze.ssh.login-mode` environment
variable (`ZE_SSH_LOGIN_MODE`), set before ze starts, overrides the
configured value. A value that names no mode is not used: the login opens
operational and its welcome screen says which value was refused and how to fix
it.

`ze cli` requests the operational prompt. Over SSH, `ze config edit`,
`configure` and automatic entry through an editing command such as `set`
all require [`config enter`](../authorization/index.md#configuration-mode). If the
profile denies entry, a plain SSH login starts at `ze>` even when the
default is the editor. An explicit request to start in the editor fails.
<!-- source: internal/component/ssh/login_mode.go -- ResolveLoginMode -->
<!-- source: cmd/ze/hub/session_factory.go -- buildSessionModelFactory, configuredLoginMode -->
<!-- source: internal/component/ssh/yang/ze-ssh-conf.yang -- environment/ssh/login-mode -->
<!-- source: internal/component/cli/model_mode.go -- ShouldEnterConfigMode -->

### The attached console

`ze start --cli` starts the daemon and attaches an interactive console to it.
The console dispatches each command in the daemon process, so it needs no SSH
server and it works in a build with SSH compiled out.

The console opens at the operational prompt. Type `configure` to reach
configuration mode, and `commit now` there reloads the running daemon, as it does
over SSH. Type `exit`, or press Ctrl-D, to detach the console and leave the
daemon running.

The console authenticates nobody, so it names the change author from the `USER`
environment variable, and `unknown` when that variable is empty. The name is
what `show | blame` reports for the changes the console commits.
<!-- source: internal/component/cli/client/main.go -- RunAttached, newAttachedModel -->
<!-- source: cmd/ze/hub/session_editor.go -- attachedConsoleEditorWithHooks, attachedConsoleUser -->

## Reading command output

Every `show` subject answers with one structured data tree, and you shape what
you see with pipe operators typed after `|`. The model takes its ideas from
Nushell, without variables, closures or sigils. This section teaches it task
by task. The complete operator list, with each operator's argument and what a
second use in one chain does, is generated from the product:
[pipe operators](https://github.com/ze-software/ze/blob/main/docs/features/pipe-operators.generated.md). Output formats,
scripting with `| raw`, `ze pipe` and `| save` are in
[Output Formatting](../../features/formatting/index.md). Why the model is built this
way is in [CLI output design](https://github.com/ze-software/ze/blob/main/docs/architecture/cli/output-and-pipes.md).
<!-- source: internal/component/command/pipe_catalog.go -- pipeCatalog -->

### Start with the bare command

A bare command prints the overview an operator needs most of the time:
`show bgp peer`, `show interface`, `show host`, `show ospf`, `show isis`,
`show bfd`, `show vrrp`, `show l2tp`, `show vpn ipsec`, `show ddos`. A view,
a filter or a nested section is never a word of the command. It is a pipe
operator, such as `show interface | summary` or `show host | cpu`. A view
word typed alone after its command runs as that view: `show interface summary`
answers what `show interface | summary` answers, and the pipe stays the
spelling this guide uses. A view word inside a longer line is refused with the
pipe form to type, and any other word the command does not take is refused
with its problem, why and fix.
<!-- source: internal/component/command/tail_judgment.go -- judgeTailWords, isViewOf, operationWordRefusal -->

A record that carries totals beside a list (such as `show bgp`) prints the
totals as key-value rows first, and each list full-width below under its
`<key>:` heading. A list that holds one object renders as key-value rows, and
a list of several renders as a table. Rendering stops at a bounded depth
(depth `1` for a table, depth `2` for a single record) and prints a compact
summary for each deeper object or list, such as `roas: 482100 entries`,
rather than a table inside a cell.
<!-- source: internal/component/command/pipe_table.go -- tableStyle.renderRecord, tableStyle.renderList -->
<!-- source: internal/component/command/pipe_table_layout.go -- summarizeMap, summarizeSlice -->
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- buildBgpOverviewResponse -->

### Choose an output format

To change one answer, append a format to the command. To change the
rest of an interactive session, use `set cli format` at the operational
prompt. Run it without a value to read the current choice.

```text
set cli format table
show version
show version | json
set cli format
```
<!-- source: internal/component/cli/session_format.go -- ExecuteSessionFormat, effectiveSessionFormat -->
<!-- source: internal/component/cli/model_keys.go -- handleSetCLIFormat -->

The first answer to `show version` uses a table. The next uses JSON.
The last command still reports `cli format: table`. Choose `text` for
plain columns, `table` for borders, or `json`, `yaml` or `ndjson` for
structured output. An invalid choice leaves the current format in place.
<!-- source: internal/component/cli/session_format.go -- ExecuteSessionFormat -->
<!-- source: internal/component/command/pipe.go -- configuredDefault, ProcessPipesDefaultFormatChecked -->

For a script, quote the complete command so the shell passes the pipe
to Ze. The first command below returns JSON. The explicit pipe in the
second command selects YAML even with `--format json`.

```bash
ze cli --format json -c "show version"
ze cli --format json -c "show version | yaml"
```
<!-- source: internal/component/cli/client/main.go -- runOne, commandWithFormat -->
<!-- source: test/ui/cli-format-default.ci -- daemon default and explicit output formats -->

To set the default for future sessions, add this block to the daemon's
configuration and [commit the change](../config-editor/index.md#editor-commands). Open a new
session and run `set cli format`. Expect `cli format: table`. Without
a configured preference, the default is `text`.

```ze
environment {
    cli {
        format {
            default table
        }
    }
}
```
<!-- source: internal/component/cli/model_keys.go -- cliFormatLeafPath -->
<!-- source: internal/component/cli/session_format.go -- effectiveSessionFormat -->
<!-- source: internal/component/command/pipe.go -- configuredDefault -->

If an answer still uses another format, check for an explicit pipe,
a session preference or a script's `--format` option. Commands that
return file bytes preserve them by default. For scripts that need
the original response, see [Output Formatting](../../features/formatting/index.md).
<!-- source: internal/component/command/pipe.go -- defaultFormatFor, HasFormatPipe -->
<!-- source: internal/component/cli/client/main.go -- commandWithFormat -->

### Pipe syntax

Append `| <operator>` after the command. Operators chain, each behind its own
`|`, and a chain takes at most one format operator (`text`, `table`, `json`,
`yaml`, `ndjson` or `raw`): two are refused.

A value in double quotes is one argument, after a pipe as before it:
`show log recent | match "link down"` matches the two words together, and
`| match "error|warn"` matches the text `error|warn` rather than starting a
second operator. The quotes are removed. Inside them, `\"` and `\\` stand for
a quote and a backslash. Outside quotes a backslash is an ordinary character,
so `| match a\b` matches `a\b`. A quote left open is refused with its column.
<!-- source: internal/component/command/invocation_scan.go -- scanChain -->

Which operators a command takes is a property of the command.
`show command help "<command>"` lists every operation the command answers to,
each marked `generic`, `override`, `command` or `alias`, and
`ze help command '|' json` publishes the same contract for every command. An
operator the answer cannot support is refused by name rather than answered
wrongly.
<!-- source: internal/plugins/help/help_command.go -- pipeOperationsFor, collectCommands -->
<!-- source: internal/component/command/pipe.go -- validateDeclaredShape -->

### Zoom into one branch: `| get` and branch aliases

`| get <field[.sub]>` extracts one nested object, list or value and makes it
the new root, so the next operators act on its rows. A command can name a
branch with a short alias that stands for `get <branch>`:

```
show host | get cpu        # the CPU section of the host tree
show host | cpu            # the same, through the alias
show host | nics           # also memory, storage, thermal, dmi, kernel, platform
show ddos | incidents      # the recent incident ring, newest first
show bgp | get peers | count
```

A heavy branch is collected only when you ask for it: the bare `show host`
summarizes its sections, and `| cpu` reads the CPU section alone.
<!-- source: internal/component/command/pipe_tree_ops.go -- applyGet -->
<!-- source: internal/plugins/host-cmd/cmd/show_host.go -- registerShowHost -->
<!-- source: internal/plugins/ddos/observe/show.go -- aliasIncidents -->

### Expand nested data: `| depth` and `| recursive`

`| depth <n>` (`1` to `64`) expands nested objects and lists up to level `n`,
and `| recursive` expands everything:

```
show host | recursive              # every hardware section, expanded
show ospf neighbor | recursive     # every neighbor field, nested ones included
show isis database | depth 2       # each LSP one level deeper
show bgp peer | depth 3
```
<!-- source: internal/component/command/pipe_filter.go -- PipeDepth -->
<!-- source: internal/plugins/ospf/cmd_pipes.go -- pipeDecls -->
<!-- source: internal/plugins/isis/register.go -- pipeDecls -->

### Standard views: `| status`, `| summary` and their siblings

`| status` answers the health of a subject and `| summary` a compact
overview. A command that declares its own view answers it; any other command
gets the generic flat document view. Some subjects add views of the same
kind, such as `| statistics`, `| counters`, `| errors` and `| history`:

```
show bgp | status
show interface | summary           # one line per interface
show interface | errors            # interfaces with nonzero error or drop counters
show vrrp | statistics
show l2tp | statistics
show fib dummy | counters
show system reload | history
```
<!-- source: internal/component/command/pipe_tree_ops.go -- applyStatus, applySummary -->
<!-- source: internal/component/iface/cmd/show_interface.go -- init -->
<!-- source: internal/component/iface/show_interface.go -- NewShowInterfaceQuery -->

### Narrow in the daemon: `| limit <key> <value>` and `| first <n>`

`| limit <key> <value>` keeps the rows whose key holds the value, and it runs
inside the daemon or the plugin before any row is serialized. Each command
declares the keys it takes, and Tab after `| limit` offers them. `| first <n>`
keeps the first `n` rows. One chain can carry several `| limit` operators:

```
show interface | limit name eth0 | extensive
show interface | limit name eth0 | counters
show bfd | limit address 192.0.2.2
show ospf database | limit type router
show rib isis | limit family ipv6/unicast
show vpn ipsec | limit peer responder
show log recent | limit level warn | limit component bgp | first 20
show audit | limit actor alice | limit since 2026-05-24T10:00:00Z
```

The value is one argument. Quote a value that holds spaces:
`ze thanks licence | limit name "Go standard library and runtime"`.
<!-- source: internal/component/command/pipe_partition.go -- partitionPipeChain, validateDeclaredArgument -->
<!-- source: internal/component/command/pipe_filter.go -- PipeKeyValues -->

`| limit` and `| where` (below) both keep rows. `| limit` reads an index the
command owns, so a narrow over a million-route RIB never serializes the rows
it drops. `| where` works on any command's rows with no code in the command.

### Filter, search, sort and count rows

```
show bgp peer | where state == established
show bgp peer | where uptime > 1h
show bgp peer | where peer-state == established | sort uptime desc
show bgp peer | match established
show bgp peer | exclude idle | count
show rib bgp | last 10
```

- `| where <field> <op> <value>` keeps matching rows using `=`, `==`, `!=`,
  `~` (case-insensitive RE2 regex), `>`, `<`, `>=`, or `<=`, with numeric and
  duration comparisons when values parse as numbers or durations.
- `| match <text>` keeps rows that hold the text as a case-insensitive
  substring of their values, and `| exclude <text>` drops them. A match after
  a line format reads rendered lines. It reads the payload numbers as
  written, so a 64-bit counter matches on its exact digits rather than on a
  rounded value.
- `| sort <field> [asc|desc]` performs stable numeric, duration, or string
  sorting and places rows missing the field last.
- `| first <n>`, `| last <n>` and `| count` slice and count the rows.
<!-- source: internal/component/command/pipe_where_sort.go -- applyWhere, applyExcludeShown, applyExcludeLines, applySort -->
<!-- source: internal/component/command/pipe.go -- applyMatch, applyMatchLines, applyCount, applyTake -->

### Choose the columns: `| select`, `| hide`, and `| fill`

A nineteen-column table answers many questions at once. `| select` cuts it to
the question you asked, and `| hide` drops specific columns and keeps the
rest in declared order:

```
show bgp peer | select state name
show bgp peer | hide router-id local-ip
```

With `| select`, those named columns render in that order, and no other column
does. Press Tab after `| select` or `| hide` and the CLI offers the field names
the command declared.

`| fill` brings the rest back, behind what you selected:

```
show bgp peer | select state | fill        # then the command's own order
show bgp peer | select state | fill alpha  # then by field name
show bgp peer | fill alpha reverse         # every column, reverse by name
```

| Written | The remaining columns come back |
|---------|--------------------------------|
| nothing | not at all |
| `fill` | in the order the command declares, and by name when it declares none |
| `fill alpha` | by field name, whatever the command declares |
| `fill ... reverse` | in the same way, flipped |

The two operators are independent. `| select` names the fields that lead, and
`| fill` says what happens to the ones it did not name. With no `| select`
every column is a remaining column, so `| fill alpha` sorts the whole table.
A nested record that holds none of the fields you selected is kept whole, in
the command's own order: `show bgp | select peers` keeps every peer column,
and each row still leads with the peer's address.

Each takes one type of argument, and that is deliberate: `| select` and `| hide`
take field names (including dot paths such as `attributes.local-pref`), and
`| fill` takes keywords. A token that is a field name in one position and a
keyword in another is a token you cannot complete and cannot read.

A third way was removed on 2026-08-19. `| fill overall` ordered the columns by
the width they render at, and that width is known only after every cell of the
whole answer has been rendered, so the first row could not be written until the
last had been read. A streamed answer cannot do that. `overall` is now refused
by name, and `| fill` and `| fill alpha` are unaffected.

**`| select` and `| hide` reach `| json`, `| ndjson` and `| yaml`. `| fill` does not.**
Which fields to answer with is a question you asked out loud, so a program gets
the answer you asked for. The sequence of JSON keys carries no meaning for a
program, so it stays alphabetical.

```
show bgp peer | select state name | json  # two fields per peer
```
<!-- source: internal/component/command/pipe_columns.go -- parseSelect, parseHide, parseFill, applySelect, applyHide -->
<!-- source: internal/component/command/pipe_table.go -- tableStyle.orderKeys, fillKeys -->

### Fit the screen: `| transpose`, `| vertical`, and `| wide`

When a terminal width is available, `text` and `table` switch from horizontal
columns to a transposed layout (items across the top, fields down the left) or
to stacked vertical blocks, rather than wrapping borders across lines. This
also holds when you pipe the output to a pager, as in `ze thanks | more`. In a
script, read `| json` or `| ndjson`: the human layouts are not made to be split
into fields. To pick rows by a word, use Ze's own `| match` rather than `grep`,
or add `| wide` to keep one row per line.
`| transpose`, `| vertical` and `| wide` force one orientation. Structured
formats (`json`, `yaml`, `ndjson`, `raw`) never change with terminal width or
depth.
<!-- source: internal/component/command/pipe_table_layout.go -- tableStyle.renderAutoFitMatrix, tableStyle.renderTransposedMatrix, tableStyle.renderVerticalBlocks -->

### Pipe aliases and command views

An alias is a short name for a chain, fixed when the command registers it.
`show host | cpu` expands to `show host | get cpu`. An alias:

- takes no argument. `| cpu 0` is refused by name.
- never stands for another alias, so what you see is one substitution.
- is expanded before the command runs, so `| json`, `| text` and every other
  format carry it.

`| summary` and `| status` are catalog operators that a command may override
in its handler. `show bgp`, `show rib bgp`, `show bgp rpki`, `show bgp rs`,
`show bgp irr` and `show bgp healthcheck` override `| summary`. On `show bgp`
the override answers the router and table aggregates plus a compact peer
session table; on `show bgp rpki` it answers the seven validation counters
and skips the cache server rows:

```
show bgp | summary        # router and table counters, and a compact session table
show bgp rpki             # the counters and one row for each cache server
show bgp rpki | summary   # the seven counters alone
```

A custom alias declared by a plugin is registered in the daemon and resolves
over `ze cli -c "<command>"` and SSH sessions. A local client-side pipe parser
knows only the built-in catalog operators and the compiled-in aliases such as
`show host | cpu`.
<!-- source: internal/component/command/alias.go -- RegisterAliases, RegisterPluginAliases, AliasesForCommand -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPipes, registerBgpPeerPipes -->
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- handleBgpOverview, projectSummaryPeerRow -->
<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- pipeDecls, handleCommandWithPipes, summaryCommand -->
<!-- source: internal/component/cli/model_mode.go -- executeOperationalCommand -->

A command operation, such as `| limit`, a view like `| summary`, or an
override of `count`, `first`, `last` or `match`, is handed to the command
before it runs, so it stops rows being produced rather than filtering them
afterward. The command line is never rewritten: typing one as a word of the
command (`show rib bgp received count`) is refused with the pipe form as the
fix. A command operation comes before the first generic operator:
`show rib bgp | table | limit peer 10.0.0.1` is refused with the reordered
line, and `count`, `first`, `last` or `match` typed after a generic operator
runs as the generic over the answer in hand. An override answers what its
generic answers (`count` one object with an integer `count`, `first N` at
most N rows), so a script reads the same shape either way.
<!-- source: internal/component/command/pipe_partition.go -- partitionPipeChain, lookupFilter, validateDeclaredArgument -->

## Peer Commands

| Command | Description |
|---------|-------------|
| `show bgp` | The whole BGP data: router figures, peer counts, RIB figures and every configured peer's row |
| `show bgp \| summary` | BGP summary: the speaker header above a compact table of every configured peer |
| `show bgp \| status` | Health check: peer counts (administratively down peers apart) and one row per peer |
| `show bgp peer` | One row per peer with full details, including `routes-received` (before import policy), `routes-accepted` (after it) and `routes-sent`. Narrow with `\| limit name <name>`, `\| limit ip <addr>`, `\| limit asn <number>` or `\| limit family <afi/safi>`. |
| `request peer <sel> teardown <code>` | Graceful session closure with NOTIFICATION |
| `delete bgp peer <name>` | Remove peer |
| `update bgp config` | Write the running peer set to the configuration file |
| `request peer <sel> pause` | Pause reading from peer (flow control) |
| `request peer <sel> resume` | Resume reading from peer |
| `show bgp peer \| limit name <name> \| capabilities` | Show negotiated capabilities, short for `\| select name address state capabilities` (omit `\| limit name` for all peers) |
| `show bgp peer \| limit name <name> \| statistics` | Show per-peer update statistics with rates, short for `\| select name address remote-as state up-down statistics` (omit `\| limit name` for all peers) |
| `show bgp peer \| limit name <name> \| history` | Show FSM state transitions of the selected peers |
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->

Use `show bgp peer | limit name Ze2` or its shorthand `show bgp peer Ze2`
to see the peer named `Ze2`.
Use `show bgp peer | limit name as65001` for the peer named `as65001`.
Use `show bgp peer | limit asn 65001` for all peers in remote AS 65001.
<!-- source: internal/component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang -- module ze-peer-cmd -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->
<!-- source: internal/component/bgp/plugins/cmd/peer/session_facts.go -- selectSessionFactPeers, peerMatchesSelector, appliedPeerMatchesSelector -->

Use `show bgp peer | limit ip 127.0.0.2` or its shorthand `show bgp peer 127.0.0.2`
to select peers by remote address. The `ip` key also takes a comma-separated
list of addresses, an IPv4 pattern such as `192.0.2.*` or `*` for all peers.
Prefix a name, address or pattern with `!` to exclude it.
<!-- source: internal/core/selector/selector.go -- ParsePeerName, ParsePeerIP -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes, peerLimitSelectors -->

Each peer must match every limit. For example,
`show bgp peer | limit ip 127.0.0.2 | limit family ipv4/unicast`
shows peers at that address configured for IPv4 unicast.
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes, peerLimitSelectors -->
<!-- source: internal/component/bgp/plugins/cmd/peer/session_facts.go -- selectPeerEntries -->

## Route Commands

| Command | Description |
|---------|-------------|
| `send bgp <sel> update text <attrs> (nlri | mp <family>) <op> <prefix>` | Text-format UPDATE |
| `send bgp <sel> update hex <hex>` | Hex-format UPDATE |
| `show rib bgp [\| limit peer <selector>] [\| limit family <family>] \| received` | Show Adj-RIB-In (default scope of `show rib bgp`) |
| `show rib bgp [\| limit peer <selector>] [\| limit family <family>] \| advertised` | Show Adj-RIB-Out |
| `show rib bgp \| limit longest-match <address>` | Show the received paths of the most specific prefix containing the address, over every selected peer, each marked `selected` (IPv4 and IPv6 prefix families) |
| `show rib bgp \| limit covering <address> \| received` | Show every received route whose prefix contains the address, most specific first within each peer (IPv4 and IPv6 prefix families) |
| `show rib bgp \| limit exact <prefix> \| received` | Show the received routes of exactly that prefix, every ADD-PATH path of it, from every selected peer (IPv4 and IPv6 prefix families) |
| `show rib bgp \| limit path <pattern>` | Show the routes whose AS path matches the pattern: AS numbers joined by commas, with `^` first to tie them to the start of the path and `$` last to tie them to its end |
| `show rib bgp \| limit regexp <expression>` | Match an RE2 expression against the AS path as space-separated decimal ASNs. A plain underscore matches a boundary |
| `show rib bgp \| cidr-only` | Show IPv4 unicast prefixes with a non-classful mask |
| `clear bgp rib in <selector>` | Clear Adj-RIB-In (`*` for all peers) |
| `clear bgp rib out <selector> [family <family>]` | Resend Adj-RIB-Out (`*` for all peers) |
<!-- source: internal/component/bgp/plugins/cmd/rib/yang/ze-rib-cmd.yang -- request/bgp/rib/provider-query, clear/bgp/rib; internal/component/bgp/plugins/cmd/rib/show_rib_provider.go -- ribProvider, ribProviderKeys, ribProviderViews -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_covering.go -- receivedWalk, longestMatchRead, convertCoveringAddress, convertLongestMatchAddress, convertExactPrefix, walkConflictRefusal, longestMatchConflict, refuseCoveringScope, refuseLongestMatchScope, refuseExactScope -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline.go -- parsePipelineOperations (a lookup with no scope typed reads the received routes) -->
<!-- source: internal/component/sysrib/register_route_value_kinds.go -- checkExactPrefix, checkRoutePrefixText -->

The scope, the filters and the reducers of a RIB read are pipe operations
typed after the command, each behind its own `|`, never words of the command
itself: `show rib bgp received` is refused, with `show rib bgp | received` as
the line to type.

`limit covering` takes one address with no mask:
`show rib bgp | limit covering 192.0.2.1 | received` lists `192.0.2.0/24`, then `192.0.0.0/22`, then `0.0.0.0/0` when a
peer holds all three. It reads received routes only: with no scope typed it
reads them, and on `advertised` or `sent-received` it is refused with
the received form to type.

`limit longest-match` takes one address with no mask and answers the longest
match, as `show ip bgp <address>` does on other routers: of the routes the line
selects, only the paths of the most specific prefix containing the address,
one prefix per address family, each row marked `best` or not. The longest
prefix is taken over every selected peer, so with `192.0.2.0/24` held by one
peer and `192.0.0.0/22` by another, `show rib bgp | limit longest-match
192.0.2.1` lists the `/24` paths alone. An address no route contains answers
no row. Like `limit covering` it reads received routes only, and one command
takes one of `limit covering`, `limit longest-match` and `limit exact`.

`limit exact` takes one prefix with its mask and answers that prefix alone:
`show rib bgp | limit exact 192.0.0.0/2 | received` lists the routes of `192.0.0.0/2` and not
`192.0.0.0/24`. A bare address, a zone and a prefix with host bits set are refused before the
command runs, the bare address with the `limit covering` form to type; a prefix
with host bits set (`10.0.0.1/8`) is never masked, because Ze would then answer
a prefix you did not write. It reads received routes only, like `limit covering`.

`limit prefix` stays a text filter on the prefix string, so it can also match longer
prefixes that share its leading text: `limit prefix 10.0` matches `10.0.0.0/24` and
not `10.10.0.0/16`, and `limit prefix 192.0.0.0/2` matches `192.0.0.0/24` too. Use
`limit exact` to ask for one prefix.

One word typed after `show rib` is an IP form or a registered protocol name. Ze
judges it in this order:

| Typed | Runs as |
|-------|---------|
| An address: `show rib 10.1.1.1` | `show rib \| limit longest-match 10.1.1.1` |
| A prefix: `show rib 10.0.0.0/8` | `show rib \| limit exact 10.0.0.0/8` |
| The start of a prefix: `show rib 10.0.`, `show rib 2001:db8:` | `show rib \| limit prefix 10.0.` |
| A registered protocol: `show rib bgp`, `show rib bmp`, `show rib ospf` | `show rib \| limit protocol bgp` |

The start of a prefix is written as Ze prints prefixes: IPv4 octets from 0 to
255 joined by dots, or IPv6 groups of one to four hex digits with at least one
colon, with no leading zero and a mask only after a whole address. A word with
no colon is read as IPv4, so `fe80` is refused and `fe80:` is taken. Any word
typed after `show rib bgp` is a second word and is refused with the explicit
`| limit` form BGP's provider redirect names: `show rib bgp member-a` is fixed by
`show rib bgp | limit peer member-a`, `show rib bgp 65000` by
`show rib bgp | limit asn 65000`, `show rib bgp 10.1.1.1` by
`show rib bgp | limit longest-match 10.1.1.1`, and `show rib bgp received` by
`show rib bgp | received`.

`limit asn` takes an AS number in plain or dotted form and keeps the routes
learned from the peers whose remote AS is that number: `limit asn 65001`
selects the same peers as `limit peer as65001`. A line takes `limit asn` or
`limit peer`, never both.

`limit path` takes AS numbers joined by commas, each in any spelling of an AS number
(`65546` or `1.10`). It lists the routes whose AS path holds those numbers in
that order with nothing between them, anywhere in the path: `limit path 65010,65001`.
Two anchors tie the run to an end of the path.

| Pattern | Routes listed |
|---------|---------------|
| `limit path 65001` | AS 65001 is anywhere in the path |
| `limit path 65010,65001` | 65010 is directly followed by 65001, anywhere in the path |
| `limit path ^65010` | The path starts with 65010: the routes that neighbor AS sent |
| `limit path 65001$` | The path ends with 65001: the routes AS 65001 originates. A route that only crosses AS 65001 is not listed |
| `limit path ^65010,65001$` | The path is exactly 65010 then 65001. A longer path that holds the pair is not listed |

The `$` is read only once, directly after the last AS number. A pattern that
holds it anywhere else (`65001$,65002`, `65001 $`, `$` alone) is refused, and
the refusal names the pattern.

The comparison is literal, and prepending stays as received. `limit path 65001$`
lists a route whose path ends `65001 65001 65001`, because its last AS is
65001. `limit path ^65010,65001$` does not list the path `65010 65001 65001`: write
each repeat, `limit path ^65010,65001,65001$`.

The filter reads the AS path as one list of AS numbers in the order received,
the members of an AS_SET and of a confederation segment included. A path that
ends with an AS_SET therefore ends, for `$`, with the last member of the set.
<!-- source: internal/core/bgp/aspathmatch/aspathmatch.go -- ParsePattern, Pattern.Matches -->

### RIB pipe operations

`show rib bgp` takes its scope, filters and reducers as command operations
after the pipe ([Pipe aliases and command views](#pipe-aliases-and-command-views)):

| Filter | Description |
|--------|-------------|
| `received` / `advertised` / `sent-received` | Select the Adj-RIB-In side (the default), the Adj-RIB-Out side, or both |
| `candidates` | Select accepted BGP paths and local origination contributions. A local row identifies the destination to which its origination applies |
| `best` / `reason` | Select the winning best path and multipath siblings for each prefix in the unified `routes` envelope (`selected: true`), and explain best-path selection (`\| best \| reason`) |
| `hidden` / `ecmp` | Shared `show rib` views: rows excluded from candidacy with their `hidden-reason` (`\| hidden`), or selected equal-cost multipath rows with `ecmp-paths >= 2` (`\| ecmp`) |
| `adj-rib-in` / `pre-policy` | Select raw Adj-RIB-In routes or pre-import retained routes from `bgp-adj-rib-in` |
| `status` / `summary` | Show RIB or Adj-RIB-In status (`\| status`) or compact RIB totals (`\| summary`) |
| `limit peer <selector>` | Narrow to routes for matching peer(s) |
| `limit asn <asn>` | Narrow to routes learned from the peers whose remote AS is the number |
| `limit family <afi/safi>` | Narrow by canonical address family |
| `limit origin <igp\|egp\|incomplete>` | Narrow by BGP ORIGIN attribute |
| `limit rpki <valid\|invalid\|not-found>` | Narrow by RPKI validation state |
| `limit stale <gr\|llgr>` | Narrow to Graceful Restart or Long-Lived Graceful Restart stale paths |
| `limit prefix <pattern>` | Narrow by prefix text |
| `limit covering <address>` / `limit exact <prefix>` / `limit longer <prefix>` | Received routes whose prefix contains the address, of exactly that prefix, or more specific than that prefix. Combine with `\| recursive` (or `\| depth 2`) to attach route provenance, learned-path selection, and advertised peers |
| `limit path <pattern>` / `limit regexp <expression>` | Narrow by AS path pattern or bounded RE2 expression over space-separated decimal ASNs |
| `limit community <value>` | Narrow by standard community |
| `limit community-list <name>` / `limit as-path-list <name>` | Select routes that the named Ze policy list permits. These filters read candidates by default and also take the `received` scope |
| `cidr-only` | Select IPv4 unicast prefixes whose lengths differ from their natural IPv4 class masks |
| `match <pattern>` | An override of the generic `match`, with the generic's meaning: it keeps the routes whose row holds the pattern as a case-insensitive substring of the row's values. The row is the one the command answers for the route, so every value it shows is searched (including fields under `attributes`, such as direction, large and extended communities) and nothing the row does not show |
| `count` | Count matching routes without serializing rows, an override of the generic `count` |
| `first <n>` / `last <n>` | Take first or last N routes, overrides of the generic `first` and `last` |
| `totals` | Count routes, distinct prefixes, and selected routes (`ribrows.Totals`) |
| `histogram` | Count prefixes per prefix length (`ribrows.Histogram`) |
| `graph` | Answer the AS-path topology as `nodes` and `edges`. The text format draws it as a box diagram and `\| json` shows the structure. More than 100 ASes is refused: narrow it with a filter first |
<!-- source: internal/component/bgp/plugins/cmd/rib/show_rib_provider.go -- ribProvider, ribProviderKeys, ribProviderViews -->
<!-- source: internal/component/bgp/plugins/rib/rib_topology.go -- graphTerminal, renderGraphText -->

`show rib bgp | limit peer 10.0.0.1 | count` counts only that peer's routes in
the RIB iterator. It does not serialize every route and count the answer.
`show rib bmp` (or `show rib | limit protocol bmp`) queries BMP's provider, and
`show rib bgp | best` rejects scope words and `limit covering` /
`limit exact`, and accepts `reason`.
<!-- source: internal/component/bgp/plugins/cmd/rib/show_rib_provider.go -- ribProvider -->

See [Route Injection guide](../route-injection/index.md) for UPDATE syntax details.

## System RIB Commands

`show rib` reads the Loc-RIB, the paths of every protocol in one list, and its
answer is `{"routes": [...], "routes-total", "prefixes-total",
"routes-selected"}`, one flat row per path and per equal-cost next hop.

| Command | Description |
|---------|-------------|
| `show rib` | Every path each protocol offered, selected, standing by or hidden by an import chain |
| `show rib <address>` | The paths of the most specific prefix containing the address (`\| limit longest-match`) |
| `show rib <prefix>` | The paths of exactly that prefix (`\| limit exact`) |
| `show rib <protocol>` | The paths of one registered protocol (`\| limit protocol`) |
| `show rib \| limit table-id <number>` | The rows of one route table, by its kernel number; without it the main table (`254`) |
| `show rib \| limit table <name>` | The same by name: `default`, or the name of a [network instance](../network-instances/index.md) |
| `show rib \| best` | The selected rows only; `show rib best` runs it too |
| `show rib \| hidden` | The rows an import chain hid, with their `hidden-reason` |
| `show rib \| ecmp` | The selected rows of equal-cost groups, one per member, `ecmp-paths` carrying the member count |
| `show rib nexthop` | The next hops the resolver tracks and how each resolves, under `next-hops` |
| `show rib rpf family <family> address <address>` | The selected path a reverse-path check of the address uses |
| `show network instance <name> rib` | The rows of one [network instance](../network-instances/index.md#run-a-command-in-one-instance); `rib rpf`, `rib connected` and `rib static` work after the name too |
<!-- source: internal/component/sysrib/show_rib.go -- ShowRIB -->
<!-- source: internal/component/sysrib/show_rib_children.go -- showRIBNexthop, showRIBRPF -->

## Cache Commands

| Command | Description |
|---------|-------------|
| `show cache` | List cached messages |
| `request cache retain <id>` | Prevent cache eviction |
| `request cache release <id>` | Release a cached message |
| `request cache expire <id>` | Remove a cached message immediately |
| `send bgp <peer> cached <id>` | Forward a cached message to a peer |
<!-- source: internal/component/bgp/plugins/cmd/cache/yang/ze-cli-cache-cmd.yang -- module ze-cli-cache-cmd -->

## Event Subscription

| Command | Description |
|---------|-------------|
| `monitor bgp` | Show the live peer dashboard; with a `\| limit` filter, stream events narrowed by it (see [Monitoring guide](../monitoring/index.md)) |
| `monitor event \| limit peer <addr> \| limit event <type> \| limit direction <dir>` | Stream filtered events |
<!-- source: internal/component/bgp/plugins/cmd/monitor/yang/ze-monitor-cmd.yang -- module ze-monitor-cmd; internal/plugins/meta/yang/ze-command-monitor-cmd.yang -- module ze-command-monitor-cmd; internal/component/plugin/server/event_monitor.go -- ParseMonitorLimits -->

## Commit Workflow

Named update windows that hold route changes until you end them:

| Command | Description |
|---------|-------------|
| `request commit start <name>` | Begin named update window |
| `request commit end <name>` | End window and send updates |
| `request commit eor <name>` | Send End-of-RIB for window |
| `request commit rollback <name>` | Discard changes |
| `request commit withdraw <name> route <prefix>` | Hold one prefix withdrawal |
| `request commit announce <name> peer <selector> text <update text>` | Hold announcements for the selected peers |
| `request commit show <name>` | Show commit status |
| `request commit list` | List named commits |

## RPKI Commands

| Command | Description |
|---------|-------------|
| `show bgp rpki` | Validation counters with one row for each cache server |
| `show bgp rpki \| status` | RTR session count, sync state, VRP counts, and effective actions |
| `show bgp rpki \| cache` | Cache server connection details and protocol timers |
| `show bgp rpki \| roas` | Materialize ROA table entries (narrow with `\| limit prefix` or `\| limit asn`) |
| `show bgp rpki \| summary` | Validation statistics without cache server rows |
| `show bgp rpki \| aspas` | Materialize ASPA entries (narrow with `\| limit asn`) |
| `request bgp rpki validate <prefix> <origin-asn>` | Validate one prefix against the ROA cache |
<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- handleCommandWithPipes, statusCommand, cacheCommand, summaryCommand -->

`show bgp rpki | summary` answers the counters without the cache server rows,
through a pipe alias the plugin declares. It resolves over `ze cli -c "..."` and
over ssh, and NOT inside `ze cli` with no command argument
(`docs/guide/rpki.md`).

## Resolution Commands

| Command | Description |
|---------|-------------|
| `show resolve rir <asn>` | Which Regional Internet Registry holds an AS number, and its whois host |
| `update resolve rir` | Refresh the RIR delegation table from the five registry delegation files |
<!-- source: internal/plugins/resolve-cmd/yang/ze-resolve-cmd.yang -- show > resolve > rir, update > resolve > rir -->

The lookup reads a table the binary ships as embedded data, so it answers with
no network. `update resolve rir` stores a fresh table under
`meta/rir/delegation`, and the lookup prefers that copy while its generation
date is later than the shipped table's. The refresh is all or nothing: a
registry that does not answer leaves the previous table in place and the error
names the file it could not read. The same lookup runs on the host with no
daemon, as `ze resolve rir <asn>`.

Ze contacts no registry that the configuration does not name. `update resolve rir`
needs one `delegation-source` block for each of the five registries under
`system/rir`, with a `url` and a `source-address`. The URL can name a mirror, which
is HTTPS, or plain HTTP when it runs on the router itself.
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- system/rir/delegation-source -->
<!-- source: internal/component/resolve/irr/stored.go -- preferStoredDelegation -->
<!-- source: internal/component/resolve/cmd/rir.go -- handleRIRASN, handleRIRRefresh -->

## Daemon Control

| Command | Description |
|---------|-------------|
| `request shutdown` | Graceful shutdown |
| `request peer <selector> refresh <family>` | Send a route refresh request. A family this router does not know is refused with the families it knows and the fix `request peer <selector> refresh family ipv4/unicast`, or the first family in name order in a build without `ipv4/unicast`. A peer whose session does not carry the family is not asked for it: when no selected peer carries it, the command sends nothing and is refused, and when another one does, the log names each peer left out. `borr` and `eorr` answer the same way |
| `help` | List all commands |
| `system command list` | All commands with descriptions |
| `show command help <name>` | Detailed help for a command |
| `show event list` | List available event types |
<!-- source: internal/component/bgp/plugins/route_refresh/yang/ze-refresh-cmd.yang -- module ze-refresh-cmd; internal/component/bgp/plugins/route_refresh/handler/refresh.go -- handleRefreshMarker -->
<!-- source: internal/plugins/meta/yang/ze-command-meta-cmd.yang -- module ze-command-meta-cmd -->

## Signals

| Command | Description |
|---------|-------------|
| `ze signal reload` | Reload configuration |
| `ze signal stop` | Graceful shutdown (no GR marker) |
| `ze signal restart` | Graceful restart (with GR marker) |
| `ze signal quit` | Goroutine dump and exit |
| `ze status` | Check if daemon is running |
<!-- source: internal/plugins/signal/main.go -- Run, RunStatus -->

## Interactive Features

In `ze cli` interactive mode:

- **Tab completion** for commands, peer names, address families, and log levels.
  In local-render `ze cli`, `RemoteCompleter` serves static operational, pipe,
  and YANG config completions locally from the cached schema bundle and shadow
  candidate tree with zero round trips, and asks the daemon (`cmd.complete`)
  only for dynamic runtime values: `request plugin restart` offers every
  configured plugin, each marked as running or not running
  <!-- source: internal/component/cli/remote_completer.go -- RemoteCompleter -->
  <!-- source: internal/component/cli/client/inject.go -- wireDaemonArgCompletion -->

- **Pipe operators** with per-command availability, and Tab completion after
  `| select`, `| hide`, `| get`, `| where`, `| sort` and `| limit`
  ([Reading command output](#reading-command-output)).
  `ze help command '|' json` publishes the exact operator contract for each
  command. Each row also carries the command's one-line summary under
  `short-help` and its long explanation under `description`. Neither is derived
  from the other, and no row is cut at a sentence or a newline.
  <!-- source: internal/component/command/completer.go -- completePipeForCommand, completePipeArg -->
  <!-- source: internal/plugins/help/help_command.go -- pipeOperationsFor, collectCommands -->
- **History** is immediately browsable and published across sessions without
  blocking input. Graceful session close drains queued history; abrupt process
  death can lose commands still waiting for publication.
  Storage failures remain visible in the session's close result; reconnect after
  checking the disk holding the configuration store to restore saved recall.
  <!-- source: internal/component/cli/history.go -- Save, Close -->
- **Ctrl-C** cancels an active monitor, overlay, or confirmation and clears the input line without quitting; **Ctrl-D** on an empty line acts like `exit` (returning to operational mode from config mode, or exiting the session from operational mode) and deletes forward when text is present; **Ctrl-U**, **Ctrl-W**, and **Ctrl-K** delete before the cursor, the previous word, and after the cursor
  <!-- source: internal/component/cli/model_keys.go -- handleKeyMsg, clearInputLine, exitSession -->

### Keys that reveal help

Every command declares two help texts: a one-line summary and a long
explanation. Tab and `?` reach both, so an operator reads what a command does
and stays at the prompt. Two message lines sit above the prompt, and the second
one carries the summary.

| Key | What it does |
|-----|--------------|
| Tab, with more to complete | Completes the command. Two candidates or more open the menu |
| Up or Down | Moves the selection in the menu. The second message line shows the selected command's summary |
| Tab, with nothing left to complete | Shows the command's long explanation in a box above the prompt |
| Tab, on a command that declares no explanation | The second message line reads `<command>: no explanation is declared` |
| `?`, with a candidate highlighted | Shows that candidate's long explanation, in the box Tab uses. The menu stays open under it |
| `?`, on a config key in configuration mode | Shows that key's whole YANG description in the box. A description is often a paragraph, and the message line holds one row |
| `?`, on a candidate that declares no text | The second message line reads `<command>: no explanation is declared` |
| `?`, with no candidate highlighted | Completes, as Tab does |
| `?`, inside a double-quoted value | Types a `?`. Quote any value that carries one, such as a URL with a query string: `description "https://example.net/a?b=1"` |
| Enter, with the menu open | Puts the selected command in the input |
| Enter, with the explanation on the screen | Runs the command as typed |
| Escape, with the explanation on the screen | Removes the explanation. The typed command stays, and so does a menu under it |
| Escape, with the menu open | Closes the menu |
| Escape, with nothing revealed | Clears the typed command. An empty input asks to quit |
| Ctrl-C | Cancels any overlay, confirmation, or running monitor and clears the typed command without quitting |
| Ctrl-D, on an empty input | Acts like `exit`: leaves config mode for operational mode, or exits the session from operational mode (prompting when changes are pending) |
| Any text key, or Backspace | Removes the menu or the explanation. The key still reaches the input |
<!-- source: internal/component/cli/model_keys.go -- handleTab, revealExplanation, revealCandidateExplanation, handleEnter, cursorInQuote -->
<!-- source: internal/component/cli/model_render.go -- warningText -->

Escape removes one thing for each press. The explanation goes first, and the
typed command stays until the next press.
<!-- source: internal/component/cli/model_keys.go -- handleKeyMsg, the Escape descent -->

A menu row is the command name alone. The summary has the second message line to
itself, so no width cuts it. Ze invents no explanation: a command that declares
none says so.
<!-- source: internal/component/cli/model_render.go -- renderDropdownBox, renderExplanationBox -->


## Related features

### Output Formatting

- [Jump to Output Formatting](https://ze-software.net/release/master/guides/cli/#choose-an-output-format)
- [Output Formatting overview and evidence](https://ze-software.net/release/master/features/#feature-output-formatting)
- [Filter command output](https://ze-software.net/release/master/guides/cli/#pipe-syntax)
- [Command views](https://ze-software.net/release/master/guides/cli/#pipe-aliases-and-command-views)
- [Formatting options](https://ze-software.net/release/master/features/formatting/)


### SSH CLI

- [SSH CLI overview and evidence](https://ze-software.net/release/master/features/#feature-ssh-cli)
- [Set up SSH keys](https://ze-software.net/release/master/guides/authentication/#ssh-public-key-authentication)
- [Operator access](https://ze-software.net/release/master/guides/operator-access-rbac/)
- [Edit configuration](https://ze-software.net/release/master/guides/config-editor/)
- [CLI commands](https://ze-software.net/release/master/features/cli-commands/)
- [Record a CLI session](https://ze-software.net/release/master/guides/configuration-model/#environment-block)
- [Interactive launcher](https://ze-software.net/release/master/guides/command-reference/#ze)


### Reverse Path Lookup

- [Jump to Reverse Path Lookup](https://ze-software.net/release/master/guides/cli/#system-rib-commands)
- [Reverse Path Lookup overview and evidence](https://ze-software.net/release/master/features/#feature-rpf)
- [Apply route policy](https://ze-software.net/release/master/guides/route-policy/)
- [Check the session](https://ze-software.net/release/master/guides/bgp-peering/#verify-the-session)


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
