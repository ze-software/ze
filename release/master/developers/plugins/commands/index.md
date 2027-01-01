# Adding Commands

Run the monitor in [Python](../index.md#run-the-python-example)
or [Go](../index.md#use-the-go-sdk) to try the commands on this
page. Both examples define the command path and its arguments in YANG.
Ze checks the arguments before it calls the handler.
<!-- source: examples/plugin/go/main.go -- cmdYANG, declaration, monitor.command -->
<!-- source: examples/plugin/python/acme_monitor.py -- status, target -->
<!-- source: test/plugin/external-yang-command-python.ci -- target argument check before dispatch -->

A command takes three things:

| What | Where | What it gives |
|------|-------|---------------|
| The command path, its help and its arguments | A `-cmd` module | The command in the tree, its help text, and the check of each argument |
| The parameters the API surfaces publish | The selected `-cmd` path's typed leaves; the named `-api` rpc input when that path has no typed CLI leaves | The exact parameter names, types and placement MCP, REST and gRPC use for that command |
| The route to your plugin | An entry in the Stage 1 `commands` list, and a handler | Ze asks your plugin when an operator runs the command |

<!-- source: internal/component/config/yang/join_command.go -- refuseCommandConflicts, refuseRPCLinks -->
<!-- source: internal/component/plugin/server/startup.go -- the Stage 1 commands registered for the process -->

Each command alias publishes its own typed CLI leaves. A command whose CLI
leaf is named `id` publishes `id`, even when its named RPC uses `session-id`.
The RPC input remains the fallback for a path without typed CLI leaves.
An `empty` leaf is a presence-only flag: structured `false` omits it.
A `boolean` leaf carries its explicit `true` or `false` value instead.
<!-- source: cmd/ze/hub/command_meta.go -- buildParamMeta -->
<!-- source: internal/component/command/invocation_flags.go -- NormalizeInvocationFlags -->

## Defining a Command in YANG

This is the command module of the example plugin
([`examples/plugin/python/acme_monitor.py`](https://github.com/ze-software/ze/blob/main/examples/plugin/python/acme_monitor.py),
and its Go twin [`examples/plugin/go/main.go`](https://github.com/ze-software/ze/blob/main/examples/plugin/go/main.go)).
It defines `show acme-monitor status` and `show acme-monitor target <name>`:

```yang
module acme-monitor-cmd {
    namespace "urn:acme:monitor:cmd";
    prefix acmecmd;
    import ze-extensions { prefix ze; }

    container show {
        config false;

        container acme-monitor {
            config false;
            ze:help "Inspect the acme monitor.";

            container status {
                config false;
                ze:command "acme-monitor:show-status";
                ze:help "Show the target and the probe interval.";
            }

            container target {
                config false;
                ze:command "acme-monitor:show-target";
                ze:rpc "acme-monitor-api:show-target";
                ze:help "Show the configured target of the acme monitor.";

                leaf name {
                    type string {
                        length "1..16";
                    }
                    mandatory true;
                    ze:help "Name of the target.";
                }
            }
        }
    }
}
```

And the rpc that describes the argument of `target`:

```yang
module acme-monitor-api {
    namespace "urn:acme:monitor:api";
    prefix acmeapi;
    import ze-extensions { prefix ze; }

    rpc show-target {
        ze:help "Show the configured target of the acme monitor.";
        input {
            leaf name {
                type string {
                    length "1..16";
                }
                mandatory true;
                ze:help "Name of the target.";
            }
        }
    }
}
```
<!-- source: internal/test/externalyang/externalyang.go -- commandsText, apiText -->

How Ze reads the module:

- **The name ends in `-cmd`.** Ze takes commands only from a module with that
  suffix.
- **A command is a `config false` container that holds `ze:command`.** Every
  container on the way to it is `config false` too, and the first one is a
  verb (`show`, `request`, `clear`, ...). The path of the container is the
  command: `show acme-monitor target`.
- **The containers on the way are shared.** `show` is the verb container every
  module uses, and `acme-monitor` can hold commands from other modules too. A
  command path is yours alone: a path another module declares refuses the
  start.
- **`ze:command` names the command's wire method**, `<word>:<word>`, which no
  other module may declare.
- **Each leaf is an argument.** Its type, `length`, `range`, pattern or
  enumeration is what Ze checks the value against, and `mandatory true`
  makes it required.
- **`ze:help` is the one-line summary** shown in listings and completion, and
  `description` is the longer text, as for a config leaf
  ([schema.md](../schema/index.md), "Best Practices").
- **`ze:rpc "<module>:<rpc>"` names the rpc whose `input` describes the
  command's parameters**, in a module your plugin brings. Ze publishes the
  command with the parameters of that rpc. Give the input the same leaves as
  the command container, with the same types.

<!-- source: internal/component/config/yang/join.go -- refuseIdleModules, idleModuleRefusal -->
<!-- source: internal/component/config/yang/join_command.go -- claimCommand, refuseRPCLinks -->
<!-- source: internal/component/config/yang/rpc_publish.go -- PublishedRPCs -->

Your plugin sends every module in its Stage 1 `schemas` list, one entry for
each, beside its config module ([schema.md](../schema/index.md), "Registering a
Schema"). In Python, call `plugin.schema()` once for each module.

## Declaring and Handling Commands

Ze asks your plugin only for a command its Stage 1 `commands` list names.
List each command your `-cmd` module defines, by its path, and register a
handler. Put all help text on the YANG node.

Every `ze:command` node your modules bring must be reached by a command your
Stage 1 `commands` list declares: the declared command is the node's path, or
the path of a shallower `ze:command` node it starts with on a word boundary
(when `show acme-monitor` is itself a command node, it reaches
`show acme-monitor status`). Ze sends a typed command to the longest
registered command it starts with, whichever plugin registered it, so a node
no declared command reaches could never be answered, and the start is refused:

```
plugin "acme-monitor" brings command "show acme-monitor target" in module "acme-monitor-cmd", and declares no command at Stage 1 that reaches it
```

Only a name Ze registers counts: a name with leading or trailing spaces, in
upper case, or that breaks the command grammar, and a name a command of `ze`
already holds, reach nothing. In the daemon, a longer command another plugin
registered before yours takes the node from your shorter one.
`ze show plugin conformance run "<run string>"` reports a node no declared
command reaches in its `command-nodes-served` row, before the plugin is ever
started ([testing.md](../testing/index.md)).

The converse holds too: every command your Stage 1 `commands` list declares
must be the path of a `ze:command` node, in a `-cmd` module your plugin sends
or in `ze`'s own schema. Ze judges each word typed after a command against the
leaves of its node, so a command with no node would have no grammar: every
word typed after it would be refused, and help, completion and the command
catalog would have nothing to read. The start is refused:

```
plugin "acme-monitor" declares command "show acme-monitor reset" at Stage 1, and no ze:command node has that path, in the modules it brings or in ze's own
```

The fix is the node: declare it in your `-cmd` module, with `ze:command` on it
and a leaf for each word your handler reads. A node another external plugin
brings is that plugin's, so it does not count for yours.
`ze show plugin conformance run "<run string>"` reports such a command in its
`commands-are-nodes` row ([testing.md](../testing/index.md)).
<!-- source: internal/component/plugin/stage1/stage1_commands.go -- RefuseUnservedCommandNodes, commandServed, unservedCommandRefusal, RefuseNodelessCommands, commandNodePaths, nodelessCommandRefusal -->
<!-- source: internal/component/plugin/dispatch/command.go -- Dispatcher.dispatchPlugin, Dispatcher.resolveLine, ErrUnknownCommand -->
<!-- source: internal/component/plugin/stage1/stage1_commands.go -- LongestReach, CommandNameRefusal -->

A plugin compiled into `ze` is held to the same rule when `ze` is built. Each
command its registration declares, and each builtin that forwards to one of
its commands, must be the path of a `ze:command` node in the plugin's `-cmd`
module, with a leaf for each word its handler reads.
`TestEveryPluginCommandIsItsNodePath` fails for a compiled-in command with no
such node.
<!-- source: internal/component/plugin/server/grammar_audit_test.go -- TestEveryPluginCommandIsItsNodePath -->

In Go:

```go
p.OnExecuteCommand(func(serial, command string, args []string, peer string, pipe []sdk.PipeOperation) (string, any, error) {
    switch command {
    case "show acme-monitor status":
        return "done", map[string]string{"target": cfg.Target, "interval": cfg.intervalText()}, nil
    case "show acme-monitor target":
        // Ze checked the value against the leaf `name`: args holds it.
        if args[0] != cfg.Target {
            return "", nil, fmt.Errorf("acme-monitor has no target %s\nfix: show acme-monitor status", args[0])
        }
        return "done", map[string]string{"target": args[0], "interval": cfg.intervalText()}, nil
    }
    return "", nil, fmt.Errorf("acme-monitor does not serve %q", command)
})

err := p.Run(ctx, &sdk.Registration{
    Schemas: []sdk.SchemaDecl{
        {Module: "acme-monitor-conf", Namespace: "urn:acme:monitor:conf", YANGText: confYANG},
        {Module: "acme-monitor-cmd", Namespace: "urn:acme:monitor:cmd", YANGText: cmdYANG},
        {Module: "acme-monitor-api", Namespace: "urn:acme:monitor:api", YANGText: apiYANG},
    },
    WantsConfig: []string{"acme-monitor"},
    Commands: []sdk.CommandDecl{
        {Name: "show acme-monitor status"},
        {Name: "show acme-monitor target"},
    },
})
```
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnExecuteCommand -->
<!-- source: pkg/plugin/sdk/sdk_types.go -- Registration, CommandDecl, SchemaDecl -->
<!-- source: examples/plugin/go/main.go -- declaration, monitor.command -->

In Python, one decorator both lists the command at Stage 1 and serves it:

```python
@plugin.command("show acme-monitor target")
def target(args):
    name = args[0]
    if name != state["target"]:
        raise CommandError("acme-monitor has no target %s" % name, fix="show acme-monitor status")
    return {"target": name, "interval": _interval_text()}
```
<!-- source: examples/plugin/python/ze_plugin.py -- Plugin.command, CommandError -->

The handler gets the values in `args`, as the operator typed them, and only
after Ze accepted them. It does not check the type again, and it writes no
usage message: Ze refuses a bad line before the handler runs. It still answers
for what only it knows, such as a name the config does not hold, with an
error whose last line is `fix: ` and the command that clears it.

## What the Operator Gets

For the [monitor lab](../index.md#run-the-python-example), open
a session from terminal two and try the commands in the table.

```bash
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2223 --user lab
```
<!-- source: internal/component/cli/client/main.go -- runBGP, runInteractiveCLI, runLocalInteractiveSession -->

| Command in the session | What to look for |
|---|---|
| `show acme-monitor target web.example.net` | The handler returns the configured target and interval `3`. |
| `show acme-monitor target nosuch` | The name fits the YANG limit. The plugin reports an unknown target. |
| `show acme-monitor target this-name-is-far-too-long` | Ze refuses the name before the handler runs. The leaf accepts 1 to 16 characters. |
<!-- source: examples/plugin/go/main.go -- cmdYANG, monitor.command -->
<!-- source: examples/plugin/python/acme_monitor.py -- target -->
<!-- source: test/plugin/external-yang-command-python.ci -- configured, unknown and overlong targets -->

In the Python lab, look for `acme-monitor: asked for target` in terminal
one. Only the first two commands reach the handler.
<!-- source: examples/plugin/python/acme_monitor.py -- target -->

If your CLI already connects to the correct daemon, you can also run a
single command from the shell.

```
$ ze cli -c "show acme-monitor target web.example.net"
```

A value the leaf's type refuses is refused by Ze, your plugin is not asked,
and the command exits 1:

```
$ ze cli -c "show acme-monitor target this-name-is-far-too-long"
error: show acme-monitor target name: "this-name-is-far-too-long" is outside the accepted length (25 characters)
name accepts 1..16 characters
fix: show acme-monitor target <1..16 characters>
```

A line with the mandatory leaf missing is refused before the plugin is asked,
with the whole command as its correction:

```
error: required argument missing: name
This command needs name: The target name, from 1 to 16 characters.
fix: show acme-monitor target name <name>
```
<!-- source: test/plugin/external-yang-command-argument.ci -- the refusals and the value the plugin receives -->

MCP, REST and gRPC list the command with the parameters of the rpc its
`ze:rpc` names, and send it to the same dispatcher, so the same check runs
before your plugin is asked. Each parameter carries the leaf's `ze:help` as
its summary, its `description`, and whether it is mandatory, as a compiled-in
command's parameters do; the leaf's length or range is not published.
<!-- source: internal/component/config/yang/join_command.go -- refuseRPCLinks, the publication rule -->
<!-- source: cmd/ze/hub/command_meta.go -- buildCommandMeta, the parameters of a command only a plugin serves -->

`ze show acme-monitor target web.example.net` typed in the shell, with no `cli -c`, asks
the running Ze and gets the answer `ze cli -c` gives. With no Ze running it is
reported as not available, with the fix `ze start`
([commands.md](../../../architecture/api/commands/index.md#a-path-the-ze-binary-does-not-hold-an-external-plugins-command),
"A path the `ze` binary does not hold").
<!-- source: cmd/ze/internal/cmdutil/unheld.go -- unheldRoute.answer, refuseNotAvailable -->

## Refusals at Startup

Ze judges your modules when `ze start` runs your plugin, before it parses the
config, by the rules the modules compiled into `ze` obey. A refusal stops the
start, names your plugin and module and the change that fixes it, and carries
the doctor code `doctor-plugin-schema-refused` ([schema.md](../schema/index.md)). The
first line of each refusal:

| You wrote | The refusal starts |
|-----------|--------------------|
| A command path another module declares | `Module "acme-monitor-cmd" of plugin "acme-monitor" declares command "<path>", which module "<other>" ... already declares` |
| A `ze:command` wire method another module declares | `Module "acme-monitor-cmd" of plugin "acme-monitor" declares wire method "<method>" at "<path>", which module "<other>" ... already declares` |
| A `ze:rpc` that names an rpc its module does not define, a `ze:rpc` on a container with no `ze:command`, or a malformed wire method | `The commands that the YANG modules of plugin "acme-monitor" declare do not match their rpcs` |
| A `ze:rpc` that names a module neither your plugin nor `ze` brings | `A command that plugin "acme-monitor" declares names an rpc in a module ze does not hold: ...` |
| A module that holds definitions ze reads nowhere: no config, no command, no rpc, and no other module imports it (a `-cmd` module with neither a `ze:command` nor a `ze:help`, or commands in a module whose name does not end in `-cmd`). A module that declares nothing at all is accepted | `Module "<module>" of plugin "acme-monitor" adds nothing to the config schema, the commands or the rpcs` |

<!-- source: internal/component/config/yang/join_command.go -- claimCommand, refuseRPCLinks -->
<!-- source: internal/component/config/yang/join.go -- idleModuleRefusal -->

## At Restart

Your modules change only when `ze` restarts. When Ze starts your plugin again
(`request plugin restart <name>`, or `failure-policy restart` after it ended),
the plugin MUST declare the same modules, each with the same name, namespace
and text. A changed command module is refused like a changed config module:
Ze does not run the plugin, and raises `doctor-plugin-schema-changed`, whose
fix is the restart of `ze` ([schema.md](../schema/index.md), "What works today").
<!-- source: internal/component/plugin/stage1/stage1_schema.go -- RefuseChangedSchema, SchemaDifference -->

## Wire Format

Commands are delivered to the plugin as `execute-command` RPCs over the MuxConn connection. The wire format uses `#<id> <verb> [<json>]` framing.
<!-- source: pkg/plugin/rpc/message.go -- AppendRequest, AppendResult, AppendError -->
<!-- source: pkg/plugin/rpc/types.go -- ExecuteCommandInput, ExecuteCommandOutput -->

### Request (engine to plugin)

```
#17 ze-plugin-callback:execute-command {"serial":"abc123","command":"show my-plugin status","args":[],"peer":""}
```

### Success Response (plugin to engine)

The answer is a head, its records and a terminator, on every connection. The
frame is the same whatever the payload is, so a handler that built one value
takes the same three lines as a handler that walked a table.

An answer line carries no verb and no key name. The field after the id is a
three-byte word saying what the line IS:

| Word | The line is |
|------|-------------|
| `top` | the head, which opens the answer |
| `row` | one record your command produced |
| `bad` | one record it rejected. The walk goes on |
| `end` | the terminator, which ends the answer |
| `wrn` | the terminator of a command that completed and states a warning |
| `sum` | the terminator of a streamed answer that states scalars beside its rows, such as a count of them |
| `nay` | the whole answer to a command text naming no command |

The head carries a second three-byte word saying how the records read:

| Word | The records are |
|------|-----------------|
| `doc` | one document. The whole answer is that one value |
| `map` | one map of names to values for each record |
| `tab` | one positional row for each record, read against the column names |

Every field after those is positional and takes one of two shapes. A NUMBER is
decimal digits closed by a space or by the end of the line. A TEXT is decimal
digits, a colon, then that many BYTES. **The count is a BYTE count, never a count
of characters.** A text of zero bytes is written `0:`, present and empty, so a
line's field count never varies.

```
#17 top doc 0: 0:
|   |   |   |  |
|   |   |   |  +----- column names, 0 BYTES, so the records are not positional
|   |   |   +-------- envelope name, 0 BYTES, so the document carries its own
|   |   +------------ item type doc: the whole answer is one document
|   +---------------- kind top: the head, always the first line
+-------------------- correlation id 17, echoed from the request

#17 row 34:{"status":"running","uptime":3600}
|   |   |  |
|   |   |  +----- those 34 bytes, what your handler returned, byte for byte
|   |   +-------- 34, the payload's BYTE count, then the colon every text carries
|   +------------ kind row: one record the command produced
+---------------- correlation id 17

#17 end 1 0 0:
|   |   | | |
|   |   | | +----- message, 0 BYTES, so the command stated none
|   |   | +------- 0 rows rejected
|   |   +--------- 1 record produced
|   +------------- kind end: the terminator, always the last line
+----------------- correlation id 17
```
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- executeCommandAnswer -->
<!-- source: pkg/plugin/rpc/answer_write.go -- WriteDocumentAnswer -->

The engine reads that sequence back into one `ExecuteCommandOutput`: the record
is its `data`, and its `status` is derived from the terminator, which is the one
line an answer states an outcome on. A handler that returns status `warning`
has its terminator spelled `wrn`, and the engine reads `warning` back.
<!-- source: internal/component/plugin/ipc/rpc.go -- ExecuteCommandValue -->
<!-- source: pkg/plugin/rpc/types.go -- ExecuteCommandOutput -->

### Error Response (plugin to engine)

```
#17 error {"message":"execute-command not supported"}
```

## Return Values

The `OnExecuteCommand` handler returns three values: `(status string, data any, err error)`.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnExecuteCommand, executeCommandOutput -->

### Success with Data

```go
return "done", map[string]any{
    "count": 42,
    "items": []string{"a", "b"},
}, nil
```

The SDK marshals this value once and sends it as the one record of the answer.
The three lines read exactly as the decoded ones above. The `doc` head names no
envelope and no columns, the `row` states 30 bytes and then the marshaled value,
and the terminator counts one record, no rejection and no message.
```
#17 top doc 0: 0:
#17 row 30:{"count":42,"items":["a","b"]}
#17 end 1 0 0:
```
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- executeCommandOutput, executeCommandAnswer -->

### Success without Data

```go
return "done", nil, nil
```

Response. A command that reported nothing writes no record, and the terminator
says so: zero records produced, zero rejected, and a message of zero bytes.
Nothing is not the same answer as an empty collection:
```
#17 top doc 0: 0:
#17 end 0 0 0:
```
<!-- source: pkg/plugin/rpc/answer_write.go -- WriteDocumentAnswer, writeDocumentLines -->

### Success with Rows

A command that walks a large collection returns an `sdk.Records` rather than a
built value. The SDK writes one line for each row, so neither the plugin nor the
engine holds the whole answer:

```go
return "done", sdk.Records{Key: "sessions", Rows: sessionRows()}, nil
```

Set `Scalars` to state a fact about the rows beside them, such as their count. The
SDK calls it once, after the last row, and the answer carries what it returns
beside `sessions` whether the walk was short or streamed.
<!-- source: pkg/plugin/records.go -- Records.Scalars -->

```
#17 top map 8:sessions 0:
|   |   |   | |        |
|   |   |   | |        +----- column names, 0 BYTES, so the rows are not positional
|   |   |   | +-------------- those 8 bytes: sessions, your Key
|   |   |   +---------------- 8, the envelope name's BYTE count, then its colon
|   |   +-------------------- item type map: each record is one map of names to values
|   +------------------------ kind top: the head
+---------------------------- correlation id 17

#17 row 26:{"id":1,"peer":"10.0.0.1"}
#17 row 26:{"id":2,"peer":"10.0.0.2"}
#17 end 2 0 0:
```

Each `row` states the 26 bytes of its payload and then those bytes. The
terminator counts two records produced, none rejected, and no message.

`Key` names the envelope the rows belong under. A handler MUST NOT name it
`errors`, because that name holds the rows the walk rejected. `Rows` is walked
once, before the handler's call returns. A handler MUST NOT store the sequence,
and MUST keep whatever it reads alive until then. A row that no wire message can
carry is reported as a rejected row, and the walk continues.

A walk of 256 rows or fewer collapses to one `doc` record, which is the
JSON the command answered with before it produced rows at all. The encoder
decides that from the walk, and the handler states nothing about the wire. That
document is one line as well, so rows that each fit and collapse into something
no line can carry earn the same rejected row, and the head then states `map`.
<!-- source: pkg/plugin/records.go -- Row, Record, Records, Records.WriteAnswer -->
<!-- source: pkg/plugin/rpc/answer_write.go -- WriteRecordAnswer, boundedRecord -->
<!-- source: pkg/plugin/rpc/collapse.go -- CollapseRecords, AnswerErrorsKey -->

### Handler Error

If the handler returns a non-nil error, the SDK sends an error response:

```go
return "", nil, fmt.Errorf("operation failed: database timeout")

```
Response:
```
#17 error {"message":"operation failed: database timeout"}
```
<!-- source: pkg/plugin/rpc/message.go -- FormatError, NewErrorPayload -->

## ExecuteCommandInput Fields

The engine sends these fields in the `execute-command` RPC:
<!-- source: pkg/plugin/rpc/types.go -- ExecuteCommandInput -->

| Field | Type | Purpose |
|-------|------|---------|
| `serial` | string | Correlation ID for the request |
| `command` | string | Command name (e.g., `"show my-plugin status"`) |
| `args` | []string | The words after the command path, as the operator typed them, once Ze accepted them (may be empty) |
| `peer` | string | Peer selector (may be empty) |
| `pipe` | []PipeOperation | The pipe operations your command declares, in the order typed, each a `name` and its decoded `args`; absent when the line names none. The handler receives it as its `pipe` parameter |
| `instance` | string | The network instance the operator named; absent for the bare command. See "Answering for One Network Instance" |
| `instance-table` | uint32 | The number of the route table of that instance; absent when `instance` is |

## Naming Conventions

| Pattern | Example | Purpose |
|---------|---------|---------|
| `show <plugin> status` | `show acme-monitor status` | Get current state |
| `show <plugin> <item> <name>` | `show acme-monitor target web` | Get one item, named by an argument leaf |
| `request <plugin> <action>` | `request acme-monitor probe` | Perform an action |
| `clear <plugin> <counters>` | `clear acme-monitor statistics` | Reset counters |

**Rules:**
- Start with a verb, then the plugin name, to avoid conflicts
- Use kebab-case for multi-word commands
- Keep commands short and memorable

## CommandDecl Fields

Each entry of the Stage 1 `commands` list has these fields. `Name` is the path
of a `ze:command` node your `-cmd` module defines, and it is all the entry
needs: the module carries the help and the arguments.
<!-- source: pkg/plugin/rpc/types.go -- CommandDecl -->

| Field | Type | Required | Purpose |
|-------|------|----------|---------|
| `Name` | string | Yes | Command path (for example, `"show acme-monitor status"`). The first word MUST be one of the canonical verbs (`show`, `request`, `clear`, ...): the engine refuses any other name at registration |
| `Completable` | bool | No | Whether the command supports tab completion |
| `Failures` | []CommandFailureDecl | No | Operational failures with a message, an optional explanation and a fix |
| `Timeout` | int | No | Time to wait for the answer in seconds, from 1 to 3600. Omit it or set it to zero for the 30-second default |
| `AfterQueuedEvents` | bool | No | Whether the command runs after the events that already wait for your plugin. The wait counts toward `Timeout`. Omit it for a command that can overtake them. Wire key `after-queued-events` |
| `Shape` | string | No | What the answer holds: `doc`, `map`, `tab` or `blob` |
| `Columns` | []string | No | The answer's keys, in the order a person reads them. Needs a `Shape` that has rows |
| `AddressFields` | []string | No | The keys whose value holds an IP address or a prefix. Needs a `Shape` |
| `Examples` | []CommandExampleDecl | No | Canonical example invocations (`Command` without a leading `ze ` prefix and single-line `Summary`), at most 16 entries per command |
| `DefaultSelector` | string | Yes, when the command's `limit` operation has `Keys`, unless `DefaultSelectorChoices` is set | What one word typed after the command stands for: one of those keys, or `first` for the count of `\| first <n>`. Wire key `default-selector`. See "Typing Your `limit` Keys and the One-Word Spelling" |
| `DefaultSelectorChoices` | []SelectorChoiceDecl | No | In place of `DefaultSelector`, two or more keys one word may be the value of, each `{Key, Kind}`, tried in order. Wire key `default-selector-choices`. Same section |
| `Instance` | bool | No | Whether the command answers in a network instance. See "Answering for One Network Instance" |

A command's help, visibility and arguments live on its command node
(`ze:help`, `description`, `ze:hidden true`, and a typed leaf for each
argument), never in `CommandDecl`. Stage 1 decodes the declaration strictly,
so a key it does not know is refused as an unknown key, naming the key.
<!-- source: pkg/plugin/rpc/declaration.go -- DecodeDeclaration -->

## Declaring What Your Answer Holds

Declare a shape and the CLI publishes the pipe operators your command supports,
and refuses the others BY NAME before your handler runs. Declare nothing and the
CLI waits for the answer, then refuses from what it has in hand.

<!-- source: internal/component/command/pipe.go -- validateDeclaredShape -->

| Shape | Your handler answers |
|-------|----------------------|
| `doc` | one document or one value. No row operator applies |
| `map` | rows that carry their own keys, such as a map of name to object |
| `tab` | rows read against the column names you declare |

The command is declared at the path of its `ze:command` node, in the `-cmd`
module the same registration sends (see "Declaring and Handling Commands"
above); a command with no node fails startup. The examples below send that
module too.

```go
err := p.Run(ctx, &sdk.Registration{
    // cmdYANG holds the ze:command node "show my-plugin peers".
    Schemas: []sdk.SchemaDecl{
        {Module: "my-plugin-cmd", Namespace: "urn:example:my-plugin:cmd", YANGText: cmdYANG},
    },
    Commands: []sdk.CommandDecl{{
        Name:          "show my-plugin peers",
        Shape:         "tab",
        Columns:       []string{"address", "state", "up"},
        AddressFields: []string{"address"},
    }},
})
```

Four rules decide whether the engine accepts the declaration:

- The shape MUST be `doc`, `map`, `tab` or `blob`. Any other spelling fails startup.
- A `Columns` or `AddressFields` list MUST come with a `Shape`.
- A column name MUST be a key your handler writes, in the same spelling. The
  engine cannot check this, and a name that names nothing orders nothing.
- One command declares at most 64 columns and 16 address fields, each name 1 to
  64 bytes.

Declare one shape for every argument the command takes. A command answering a
row set with no argument, and one bare object with an argument, declares neither
branch truthfully. Make both branches answer rows.

`AddressFields` is an admission gate. It decides whether `| resolve` and
`| origin` run at all. It does not decide which values they decorate: both walk
every key of the answer and decorate each string that parses as an address.

<!-- source: pkg/plugin/rpc/types.go -- CommandDecl -->
<!-- source: internal/component/plugin/stage1/stage1_validators.go -- ValidateShapeDecls -->
<!-- source: internal/component/command/pipe_resolve.go -- resolveJSON -->
<!-- source: internal/component/command/pipe_origin.go -- originJSON -->

## Declaring Canonical Command Examples

Declare optional `Examples` on a `CommandDecl` so operators see verified example
invocations in `show command help`, `ze help command`, `ze <cmd> --help`, and
generated catalogs:

```go
err := p.Run(ctx, &sdk.Registration{
    // cmdYANG holds the ze:command node "show my-plugin peers".
    Schemas: []sdk.SchemaDecl{
        {Module: "my-plugin-cmd", Namespace: "urn:example:my-plugin:cmd", YANGText: cmdYANG},
    },
    Commands: []sdk.CommandDecl{{
        Name:    "show my-plugin peers",
        Shape:   "tab",
        Columns: []string{"address", "state", "up"},
        Examples: []sdk.CommandExampleDecl{
            {Command: "show my-plugin peers", Summary: "Show all sessions."},
            {Command: "show my-plugin peers | json", Summary: "Show all sessions as JSON."},
        },
    }},
})
```
<!-- source: pkg/plugin/sdk/sdk_types.go -- CommandExampleDecl, CommandDecl -->
<!-- source: internal/component/plugin/stage1/stage1_validators.go -- ValidateExampleDecls -->
<!-- source: internal/component/plugin/server/startup.go -- registerPluginExamples -->
<!-- source: internal/component/command/example.go -- ValidateCommandExamples, MaxExamplesPerCommand, MaxExampleFieldBytes -->

The engine validates every declared example at Stage 1 before storage:

- At most 16 examples per command (`command.MaxExamplesPerCommand`), each field
  non-empty once whitespace is trimmed and 1 to 512 bytes
  (`command.MaxExampleFieldBytes`).
- Both `Command` and `Summary` MUST be single-line text with no control
  characters (`< 0x20` or `0x7f`).
- `Command` MUST omit any leading `ze ` prefix and MUST start with the owning
  command path (exact match or followed by a space or `|`).
- Duplicate `Command` values within one command are refused.
<!-- source: internal/component/command/example.go -- ValidateCommandExamples -->

## Naming a Pipe Alias for Your Command

A pipe alias is the word an operator types after the pipe character, standing
for an operator chain they would otherwise type in full. Declare one in the
`Pipes` list of the same `Registration`:
<!-- source: pkg/plugin/sdk/sdk_types.go -- PipeDecl, Registration -->

```go
err := p.Run(ctx, &sdk.Registration{
    // cmdYANG holds the ze:command node "show my-plugin status".
    Schemas: []sdk.SchemaDecl{
        {Module: "my-plugin-cmd", Namespace: "urn:example:my-plugin:cmd", YANGText: cmdYANG},
    },
    Commands: []sdk.CommandDecl{
        {Name: "show my-plugin status"},
    },
    Pipes: []sdk.PipeDecl{{
        Command:     "show my-plugin status",
        Name:        "totals",
        Description: "The counters, without the per-session rows",
        Expansion:   "select sessions-total sessions-established",
    }},
})
```

| Field | Type | Required | Purpose |
|-------|------|----------|---------|
| `Command` | string | Yes | Command path the alias sits on. MUST be one of your own declared commands |
| `Name` | string | Yes | The word typed after the pipe character (kebab-case) |
| `Description` | string | No | The line completion and `command help` show beside the name |
| `Expansion` | string | Yes, for an alias | The operator chain the name stands for. An entry that states `Argument` instead is a pipe operation (below); an entry with both, or neither, is refused by name |
| `Argument` | string | Yes, for an operation | What the words after the name may be; see "Declaring a Pipe Operation for Your Command" |
| `Keys` | []string | No (`Argument: "text"` only) | Key tokens accepted as the first word of a keyed operation (`\| limit <key> <value>`): 1-16 unique lowercase ASCII tokens (`[a-z][a-z0-9-]*`, 1-64 bytes). Enables Tab completion and key validation |
| `KeyValues` | []KeyValueDecl | Yes, where `Keys` is | The value kind of each key, `{Key, Kind}`: the check Ze runs on the value before your handler is asked. When present it types every key of `Keys`. Wire key `key-values`. See "Typing Your `limit` Keys and the One-Word Spelling" |
| `ReplacesAnswer` | bool | No | Set `ReplacesAnswer: true` when your custom operation returns a view such as totals. Your handler receives operations through that view. Ze runs later generic operators on its answer. Stage 1 refuses this setting on an alias, `limit` or a generic override. Wire key `replaces-answer`. |

Three rules decide whether your command CAN have an alias.
<!-- source: internal/component/command/alias.go -- RegisterPluginAliases, checkAlias -->

- **The pipe layer selects. It does not compute.** `select` keeps named keys and
  drops the rest, and no operator renames a key, adds two numbers, or counts
  matching rows. Your handler MUST emit the aggregate fields beside the detail
  rows, as siblings at one level. `show host | cpu` (`get cpu`) is the
  worked alias example, while `show bgp rpki | summary` uses a declared
  `summary` override (`Argument: "none"`) to skip serializing `cache-servers`.
- **The name MUST be free.** It cannot be a built-in operator name, a pipe filter
  name on an overlapping command path, or an alias name the exact same command
  path already carries. One refusal fails your whole Stage 1 registration.
- **The alias takes no argument, and names no other alias.** Its expansion parses
  to built-in operators alone.

The engine stops the alias reaching a command below the one it sits on. Declare
`show my-plugin status detail` in the same message and it inherits nothing.

The alias resolves in the daemon: over `ze cli -c "<command>"`, in the
interactive session `ze cli` or a plain ssh client opens, and for a plugin's
`dispatch-command`, MCP, REST and gRPC. An operational command typed in
`ze config edit` reads its chain in the client process, where your alias is
not registered, so it answers `pipe error: unknown pipe operator: totals`
there.
<!-- source: internal/component/config/cli/cmd_edit.go -- sshCommandExecutor -->

## Declaring a Pipe Operation for Your Command

A pipe operation is a word after the pipe character that your handler runs
itself, before the answer exists: a selection the daemon should not compute by
serializing every row, such as `show x | top-talkers 5`. Declare it in the same
`Pipes` list, with `Argument` in place of `Expansion`:

```go
Pipes: []sdk.PipeDecl{{
    Command:     "show my-plugin sessions",
    Name:        "top-talkers",
    Description: "The N sessions with the most traffic",
    Argument:    "count",
}},
```

`Argument` is what the words after the name may be: `none`, `optional`,
`text`, `count` (a positive whole number), `fields` or `path`. Ze validates
the typed words against it, so your handler never meets a missing number.
For a keyed narrowing operation such as `| limit <key> <value>`, set
`Argument: "text"` and list the accepted key names in `Keys`:

```go
Pipes: []sdk.PipeDecl{{
    Command:     "show my-plugin sessions",
    Name:        "limit",
    Description: "Narrow sessions by peer or prefix",
    Argument:    "text",
    Keys:        []string{"peer", "prefix"},
}},
```

Stage 1 enforces that `Keys` is set only when `Argument` is `"text"`.
It allows at most 16 unique keys, each 1 to 64 bytes matching `[a-z][a-z0-9-]*`.
After registration, Ze Tab-completes the declared keys after `| limit `.
It rejects unknown keys and missing values before your handler runs.

Your handler receives the operations the line typed in its `pipe` parameter,
in order, each with its decoded words, and never among `args`. A word you
declare is refused when typed as an argument, with the pipe form as the fix.
The rest of the chain, the generic operators, Ze applies to your answer.

A declared operation is taken only while no generic operator precedes it:
`show my-plugin sessions | table | top-talkers 5` is refused with the line
reordered. A view that replaces your answer is the last operation you are
handed: your override of `count`, `status` or `summary`, or an operation of
your own name you declare with `"replaces-answer": true` (a counters or
totals view, never `limit` and never an alias). After it, an operation of
your own name is refused with the line fixed: `show my-plugin sessions |
status | limit peer edge1` with `show my-plugin sessions | limit peer edge1 |
status`, and a second view carrying the mark with the later view alone. A
generic operator after it, `| where` included, runs over the view's answer.
You can declare any overridable generic data operator's name
(`status`, `summary`, `get`, `depth`, `recursive`, `where`, `match`, `exclude`,
`sort`, `count`, `first`, `last`, `select`, `hide`, `fill`, `resolve`, `origin`)
to compute it in the handler. Your answer is then held to the generic's shape:

- `count` answers one object holding an integer `count`.
- `first N` and `last N` answer at most N of your rows.
- `status` and `summary` answer one JSON object document.
- `get`, `depth`, and `recursive` answer any valid structured JSON value.
- The other row operators answer your rows.

A format, an orientation modifier (`transpose`, `vertical`, `wide`), `no-more`,
`save`, or `log` cannot be declared. `show command help "<command>"` lists each
operation with `source` `command` or `override`.

In-tree Go handlers that declare `depth`, `recursive`, or `get` for lazy
evaluation read the parsed operations with `command.PipeDepth(ops)` and
`command.PipeGetPaths(ops)` alongside `command.HasPipeOperation` and
`command.PipeKeyValues`. External plugins read the same `Name` and `Args`
entries from `pipe []sdk.PipeOperation` in `OnExecuteCommand`.
<!-- source: pkg/plugin/rpc/types.go -- PipeDecl, PipeOperation, ExecuteCommandInput -->
<!-- source: internal/component/command/pipe_filter_plugin.go -- RegisterPluginPipeFilters -->
<!-- source: internal/component/command/pipe_filter.go -- PipeDepth, PipeGetPaths, HasPipeOperation, PipeKeyValues -->
<!-- source: internal/component/command/pipe_partition.go -- partitionPipeChain, CheckOverrideAnswer -->

## Typing Your `limit` Keys and the One-Word Spelling

A command with a keyed `limit` operation declares two more things (the
one-word spelling takes one of two forms), so Ze
judges every word typed after the command and your handler judges none:

| Member | On | Wire key | What it declares |
|--------|----|----------|------------------|
| `KeyValues` | the `limit` entry of `Pipes` | `key-values` | The value kind of each key |
| `DefaultSelector` | the command's entry of `Commands` | `default-selector` | What one word typed after the command stands for |
| `DefaultSelectorChoices` | the command's entry of `Commands` | `default-selector-choices` | In place of `DefaultSelector`, the keys one word may stand for, tried in order |

The command is the path of a `ze:command` node in the `-cmd` module the same
registration sends in `Schemas`, as every declared command is.

```go
Commands: []sdk.CommandDecl{{
    Name:            "show my-plugin sessions", // a ze:command node of the -cmd module in Schemas
    DefaultSelector: "peer", // `show my-plugin sessions edge1` runs as `| limit peer edge1`
}},
Pipes: []sdk.PipeDecl{{
    Command:   "show my-plugin sessions",
    Name:      "limit",
    Argument:  "text",
    Keys:      []string{"peer"},
    KeyValues: []rpc.KeyValueDecl{{Key: "peer", Kind: "name"}},
}},
```
<!-- source: internal/plugins/vrrp/cmd_show.go -- commandDecls, pipeDecls: an in-tree plugin declaring both -->

### The value kind of each key

A value kind is a check that another package registered in the `ze` build:
`name` for one word naming something you hold, or a kind such as an IP
address or a BGP address family. Ze runs the key's check on
`| limit <key> <value>` before your handler is asked, and refuses a value the
check does not accept with the kind's own problem, why and fix, so an
operator never gets an empty answer for a malformed value. Give every key of
`Keys` a kind: `KeyValues` that leaves a key without one fails Stage 1, and
Stage 1 does not yet refuse a keyed `limit` operation that sends no
`KeyValues` at all. A kind no package in the
build registers fails your Stage 1 registration, and that refusal lists the
kinds the build holds. A kind accepts a value of the right form; whether you
hold it (a peer that exists) is still your handler's answer.
<!-- source: pkg/plugin/rpc/command_declarations.go -- KeyValueDecl, validateKeyValues -->
<!-- source: internal/component/plugin/stage1/stage1_validators.go -- ValidateCommandDeclarations -->
<!-- source: internal/component/command/value_kind.go -- ValueKind, JudgeKeyValue -->

### The one-word spelling

`DefaultSelector` names one of the keys of your `limit` operation, or
`first`. One word typed after the command is then the value of that key, or
the count of `| first <n>`, and Ze rewrites the line into its pipe form before
your handler is asked: `show my-plugin sessions edge1` reaches your handler as
`show my-plugin sessions | limit peer edge1`, judged by the key's kind. The
word is judged in this order: a child command you registered under that name,
then a view of the command (one of its pipe operations or aliases), then the
selector's value. Any other word is refused, as every word a command does not
take is. Two words are refused with the `| limit`
form as the fix.

A selector naming neither a key nor `first`, or one on a command whose
`limit` operation declares no keys, fails Stage 1. A command with `limit` keys
MUST declare one. Stage 1 does not yet refuse a command that declares none,
and no word typed after such a command is read as a key's value.

When one word may be the value of several keys, told apart by its form,
declare `DefaultSelectorChoices` in place of `DefaultSelector`: the keys in the
order they are tried, each `{Key, Kind}`. The word becomes the value of the
first choice whose kind accepts it, and a word no choice accepts is refused,
its fix the `| limit` form of the key the command's leftover-word redirect
takes the word as (below), or else the first choice's pipe form. `Kind` empty judges the word by the key's own kind
from `KeyValues`. A `Kind` of its own, a registered kind narrower than the
key's, judges the word first, and the key's own kind then judges its answer,
so the rewritten line passes what the pipe form typed in full passes. This is
the same selector an in-process command declares with
`command.SelectByFirstAccepting`.

```go
Commands: []sdk.CommandDecl{{
    Name: "show my-plugin routes", // a ze:command node of the -cmd module in Schemas
    // `show my-plugin routes 10.1.1.1` runs as `| limit covering 10.1.1.1`,
    // `show my-plugin routes 10.0.0.0/8` as `| limit exact 10.0.0.0/8`.
    DefaultSelectorChoices: []rpc.SelectorChoiceDecl{{Key: "covering"}, {Key: "exact"}},
}},
Pipes: []sdk.PipeDecl{{
    Command:   "show my-plugin routes",
    Name:      "limit",
    Argument:  "text",
    Keys:      []string{"covering", "exact"},
    KeyValues: []rpc.KeyValueDecl{{Key: "covering", Kind: "ip-address"}, {Key: "exact", Kind: "ip-prefix"}},
}},
```

Stage 1 refuses choices sent beside `DefaultSelector`, on a command whose
`limit` operation declares no keys, or fewer than two of them (one key is
`DefaultSelector`); a choice naming a key the `limit` operation does not
declare, a key named twice, or a key with no kind in `KeyValues` (an untyped
key would take every word and leave the choices after it unjudged); and a
choice `Kind` that is not a lowercase token or that no package in the build
registers.
<!-- source: pkg/plugin/rpc/command_declarations.go -- DefaultSelectorFirst, validateDefaultSelector, validateSelectorChoices, SelectorChoiceDecl -->
<!-- source: internal/component/plugin/stage1/stage1_validators.go -- ValidateCommandDeclarations -->
<!-- source: internal/component/command/command_scope.go -- RegisterPluginCommandDeclarations, declaredSelector, SelectByFirstAccepting -->

### The leftover-word redirect

A word no choice takes is often the value of another of the command's keys:
`show rib bgp member-a` names a peer, `show rib bgp 65000` an AS number. The
command's owner declares which, beside its selector, as an ordered
leftover-word redirect: each entry (`command.RedirectEntry`) the `limit` key
the word is the value of, the value kind that recognises the word (looked up
by name when the word is judged; empty, the key's own kind), and the sentence
the refusal's why adds. The first entry whose kind takes the word, and whose
key the command's `limit` declares with a kind that accepts it, decides the
fix (`show rib bgp | limit peer member-a`). An entry naming no key and only a
kind marks a mistyped form of the selector's own choices: a word it takes
stops the search, and the fix shows the choices' forms. Ze reads no value
kind for this: the order is the owner's, written once.

A compiled-in plugin registers a command's redirect from `init()` with
`command.RegisterLeftoverRedirect`, or on a protocol provider via
`ProtocolProvider.Redirect` as BGP does for `show rib bgp` (`show_rib_provider.go`). An
external plugin declares it at Stage 1 in `CommandDecl.LeftoverRedirect`
(`leftover-redirect`), beside its `DefaultSelectorChoices`, each entry an
`sdk.RedirectEntryDecl{Key, Kind, Why}`. Here the `limit` operation of the
example above also declares the key `peer`, typed `name` in its `KeyValues`:

```go
Commands: []sdk.CommandDecl{{
    Name:                   "show my-plugin routes",
    DefaultSelectorChoices: []rpc.SelectorChoiceDecl{{Key: "covering"}, {Key: "exact"}},
    // `show my-plugin routes edge1` is refused with the fix
    // `show my-plugin routes | limit peer edge1`.
    LeftoverRedirect: []sdk.RedirectEntryDecl{
        {Key: "peer", Why: "a peer is selected by its name"},
    },
}},
```

The engine converts the entries in their declared order
(`command.RedirectEntriesFromDecls`), records them under the plugin's name
with its selector (`PluginCommandDeclaration.LeftoverRedirect`, recorded by
`RegisterPluginCommandDeclarations`), and withdraws them with the plugin's
other declarations when it stops. Every redirect, wherever it comes from, is
judged by one shape check (`command.ValidateLeftoverRedirect`): each entry
names a key or a kind, each a lowercase token, and no key twice. Stage 1 also
refuses more than 16 entries, a `Why` that is empty, longer than 512 bytes or
holds a control character, a key the command's own `limit` operation does
not declare, and a kind no package in the build registers (the
`command-declarations` check). For a compiled-in owner, its keys and kinds
are judged once every registration has run.
<!-- source: internal/component/command/leftover_redirect.go -- RedirectEntry, RegisterLeftoverRedirect, ValidateLeftoverRedirect, readRedirect -->
<!-- source: internal/component/command/command_scope.go -- RedirectEntriesFromDecls, PluginCommandDeclarationsFromDecls -->
<!-- source: pkg/plugin/rpc/command_declarations.go -- validateLeftoverRedirect -->
<!-- source: internal/component/plugin/stage1/stage1_validators.go -- validateLeftoverRedirectKinds -->
<!-- source: internal/component/bgp/plugin/register_rib_value_kinds.go -- init -->

## Answering for Your Protocol on a Shared Command

A command its owner opens to protocol providers
(`command.RegisterProviderCommand`) answers for every protocol without naming
any: the plugin that owns a protocol registers a provider on it, and a line
that selects the protocol, with `| limit protocol <p>` or with the one word
`<command> <p>` its selector rewrites to that stage, is answered by that
provider. No command in the tree is open to providers yet: the examples use
`show rib` and `bgp`, the command and the protocol it is built for. A provider
(`command.ProtocolProvider`) declares:

| Field | What it declares |
|-------|------------------|
| `Command` | The command path its owner opened |
| `Protocol` | The protocol, as the redistribution protocol registry names it: a lowercase token of 1 to 64 bytes |
| `HiddenCommand` | The command a line selecting the protocol is forwarded to |
| `Keys` | The `limit` keys the provider adds, each with its value kind (`ProviderKey{Key, Kind}`) |
| `Views` | The views the provider adds, each declared as a command declares its own pipe operations, without keys |
| `Families` | The address families it answers; a line selecting it is refused a `\| limit family` outside them, and Tab offers only them. None narrows nothing |
| `Redirect` | Its leftover-word redirect, read on a line that selects it, and, after the command's own, on a line that selects no protocol |

The provider's keys and views join the command's only on a line that selects
its protocol. On any other line they are refused, naming the protocol that
owns them, with the line that selects it as the fix (`show rib | limit peer
edge1` is fixed as `show rib bgp | limit peer edge1`), or, when several
providers declare the name, the why naming each one's line and the fix
`show command help "<command>"`, whose answer lists each provider's keys and
views under its protocol. Tab and help read the same merged set.

A compiled-in plugin registers its provider from `init()` with
`command.RegisterProtocolProvider`. `command.RegisterPluginProtocolProviders`
is the entry for a plugin owner, which records the providers under the
owner's name and refuses the whole batch when one is refused, and
`command.UnregisterPluginProtocolProviders` withdraws them; an external
plugin reaches that entry through its Stage 1 `ProtocolProviders` member
(below). Both entries judge a declaration with the one validator,
`command.ValidateProtocolProvider` (the paths, the protocol, keys and kinds as
lowercase tokens, views a command may declare, nothing named twice, the
redirect's shape), then refuse a second provider of one command and protocol
(the first keeps it), and a protocol or view named like a child command or a
view of the command, a view shadowing a pipe alias, or a key the command's
own `limit` declares; the plugin-owner entry also refuses a command not open
to providers. A compiled-in registration cannot see what registers after it,
so the test walk of every registered command judges, once every `init()` has
run, whether the command is open, the protocol is registered, the hidden
command exists, each kind is registered, each redirect key is declared, and
each family is one the kind of the command's `| limit family` key accepts.
<!-- source: internal/component/command/protocol_provider.go -- ProtocolProvider, ProviderKey, RegisterProviderCommand, RegisterProtocolProvider, RegisterPluginProtocolProviders, UnregisterPluginProtocolProviders, ValidateProtocolProvider -->
<!-- source: internal/component/command/provider_merge.go -- operationsForProtocol, lineOperations.ownerRefusal, providerOperationEntries -->

### Declaring a provider from an external plugin

An external plugin declares its providers in the Stage 1 `ProtocolProviders`
member, one `sdk.ProtocolProviderDecl` for each protocol, with the same fields
as `command.ProtocolProvider`. The protocol must be a name this build of ze
registers: a plugin cannot add a protocol name. The hidden command is one of
the plugin's own commands, declared in the same message and hidden in its
`-cmd` module:

```yang
container request {
    config false;

    container acme {
        config false;
        ze:hidden true;
        ze:help "Plumbing of the acme plugin.";

        container rib {
            config false;
            ze:command "acme:rib-query";
            ze:help "Answer show rib for the acme protocol.";
        }
    }
}
```

```go
err := p.Run(ctx, &sdk.Registration{
    Schemas: []sdk.SchemaDecl{
        {Module: "acme-cmd", Namespace: "urn:acme:cmd", YANGText: cmdYANG},
    },
    Commands: []sdk.CommandDecl{{Name: "request acme rib"}},
    ProtocolProviders: []sdk.ProtocolProviderDecl{{
        Command:       "show rib",
        Protocol:      "as112", // a name ze registers that no other plugin provides
        HiddenCommand: "request acme rib",
        Keys:          []rpc.KeyValueDecl{{Key: "zone", Kind: "name"}},
        Views:         []sdk.ProviderViewDecl{{Name: "served", Description: "Routes the acme servers announce.", Argument: "none"}},
        Families:      []string{"ipv4/unicast", "ipv6/unicast"},
        Redirect:      []sdk.RedirectEntryDecl{{Key: "zone", Why: "a zone is selected by its name"}},
    }},
})
```

`show rib as112 | limit zone example | served` and `show rib | limit protocol
as112 | limit zone example | served` are the same line. After the operator's
profile allows it, ze forwards the line to `request acme rib`, and the
handler receives in `pipe`, in typed order, the operations the command and the
provider declare, without the `limit protocol as112` stage that selected the
provider:

```go
p.OnExecuteCommand(func(serial, command string, args []string, peer string, pipe []sdk.PipeOperation) (string, any, error) {
    if command != "request acme rib" {
        return "", nil, fmt.Errorf("acme does not serve %q", command)
    }
    // pipe holds {limit [zone example]} then {served}.
    return "done", acmeRoutes(pipe), nil
})
```

Answer in the data format of the command the provider answers, so ze runs the
other operations of the line over the answer as it does over the command's own
answer. A line that selects no protocol, or another one, runs the command's
own handler, and so does a line that selects `as112` while the plugin is
stopped: ze removes its providers with its other declarations.

An operator who types `request acme rib` is refused, with the line that
selects the provider as the fix (`show rib | limit protocol as112`). Another
plugin's dispatch of the hidden command still reaches it. The operator's
profile judges the line as read, with the `limit protocol` stage first among
the `limit` stages, so an entry that matches `show rib | limit protocol
as112` governs every spelling of it, and the hidden command needs no entry of
its own.

Stage 1 refuses the provider (the `protocol-providers` check) when it fails
`command.ValidateProtocolProvider`, and also when it declares more than 16
providers in one message, or more than 16 keys, 32 views, 16 families or 16
redirect entries on one provider; a view whose argument is not one a pipe
operation states, or whose description is not one line of at most 256 bytes;
a redirect `Why` that is empty, longer than 512 bytes or holds a control
character; a protocol, key kind or redirect kind this build does not
register; a redirect key that is neither one of the command's `limit` keys
nor one of the provider's; a family neither registered nor declared in the
same message's `Families`; and a hidden command the message does not declare,
or whose node in the plugin's own modules is missing or not hidden. When ze
registers the provider, it refuses what the registry already holds: a second
provider of one command and protocol, a command not open to providers, and a
name the command already holds. `docs/architecture/api/process-protocol.md`,
"Protocol Provider Declaration (Stage 1)", gives the wire form.
<!-- source: pkg/plugin/rpc/protocol_providers.go -- ProtocolProviderDecl, ProviderViewDecl, RedirectEntryDecl -->
<!-- source: pkg/plugin/sdk/sdk_types.go -- ProtocolProviderDecl, ProviderViewDecl, RedirectEntryDecl -->
<!-- source: internal/component/plugin/stage1/stage1_providers.go -- ValidateProtocolProviderDecls, ProtocolProviderFromDecl, providerBoundsRefusal, providerArrivalRefusal, providerHiddenCommandRefusal, RegisterPluginProtocolProviders -->
<!-- source: internal/component/plugin/dispatch/provider_forward.go -- forwardToProvider, withoutProviderSelection, hiddenProviderRefusal -->
<!-- source: internal/component/command/dispatch_line.go -- readDispatchLine -->

## Answering for One Network Instance

An operator asks for the answer of one
[network instance](../../../guides/network-instances/index.md) with `network instance <name>`
after the first word of a command. `show network instance red acme-monitor routes`
is your command `show acme-monitor routes` for the instance `red`. Ze takes these
words out of the line, so your `-cmd` module declares no second path.

Ze refuses that line until your command declares that it answers in an instance. Set
`Instance` on its declaration, and register `OnExecuteInstanceCommand` in place of
`OnExecuteCommand`:

```go
p.OnExecuteInstanceCommand(func(instance sdk.CommandInstance, serial, command string, args []string, peer string, pipe []sdk.PipeOperation) (string, any, error) {
    if command != "show acme-monitor routes" {
        return "", nil, fmt.Errorf("acme-monitor does not serve %q", command)
    }
    if instance.Name == "" {
        return "done", allRoutes(), nil // the bare command
    }
    return "done", routesOfTable(instance.TableID), nil
})
```

```go
Commands: []sdk.CommandDecl{
    {Name: "show acme-monitor routes", Instance: true},
},
```

`sdk.CommandInstance` holds the name and the number of the route table, so your plugin
needs no list of the instances. It is the zero value for the bare command. The instance
`default` can be named too, and arrives as any other.

- **Answer a named instance with the data of that instance alone.** Where you cannot,
  return an error, and never the answer of the bare command.
- Ze refuses a name that no instance has before your handler runs.
- A plugin that declares `Instance` and keeps `OnExecuteCommand` answers each named
  instance with an error: the SDK refuses the request before your handler.
- The completion request of a `Completable` command names the instance in the same way.
- For a protocol provider, declare `Instance` on the hidden command. The shared command
  must declare it too.
- Ze refuses the declaration on an interactive command at Stage 1 and names the command.
  The `sdk.InteractiveRequest` your handler gets has no instance, so the session would be
  that of the bare command.

In another language, send `"instance":true` in the entry of the command, and read
`instance` and `instance-table` in the request.

The operator's profile is compared with the bare command, `show acme-monitor routes`. A
`deny` entry for the full line can then refuse one instance
([Commands for one network instance](../../../guides/authorization/index.md#commands-for-one-network-instance)).
A line you send with `DispatchCommand` can name an instance too, and the message your
plugin must be allowed to send is that of the bare command.
<!-- source: pkg/plugin/rpc/types.go -- CommandDecl.Instance, ExecuteCommandInput.Instance, CommandInstance -->
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnExecuteInstanceCommand, refuseInstance -->
<!-- source: pkg/plugin/sdk/sdk_types.go -- CommandInstance, InteractiveRequest -->
<!-- source: internal/component/plugin/stage1/stage1_validators.go -- ValidateInteractiveDecls -->
<!-- source: internal/component/plugin/dispatch/instance_command.go -- InstanceRefusal, InstanceTableOf, deniesInstance -->
<!-- source: internal/component/plugin/dispatch/provider_forward.go -- providerAnswer -->
<!-- source: internal/component/plugin/server/dispatch.go -- dispatchCommandPeerResponseInInstance, dispatchCommandArgsResponseInInstance -->
<!-- test: pkg/plugin/sdk/sdk_execute_instance_test.go TestExecuteCommandInstanceReachesOnlyAHandlerThatTakesOne -->

## Complex Responses

Return structured JSON data for API consumers:

```go
p.OnExecuteCommand(func(serial, command string, args []string, peer string, pipe []sdk.PipeOperation) (string, any, error) {
    if command == "monitor metrics" {
        data := struct {
            Checks    int     `json:"checks"`
            Failures  int     `json:"failures"`
            LatencyMs float64 `json:"latency-ms"`
            LastCheck string  `json:"last-check"`
        }{
            Checks:    state.checks,
            Failures:  state.failures,
            LatencyMs: state.latency,
            LastCheck: state.lastCheck.Format(time.RFC3339),
        }
        return "done", data, nil
    }
    return "error", map[string]string{"error": "unknown command"}, nil
})
```
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnExecuteCommand -->
<!-- source: pkg/plugin/rpc/types.go -- ExecuteCommandOutput -->

Note: JSON keys use kebab-case per ze conventions (`"latency-ms"`, not `"latency_ms"`).

## Dispatching Commands to Other Plugins

Plugins can invoke commands on other plugins through the engine's command dispatcher:
<!-- source: pkg/plugin/sdk/sdk_engine.go -- DispatchCommand -->

```go
p.OnStarted(func(ctx context.Context) error {
    status, data, err := p.DispatchCommand(ctx, "rib show-in ipv4/unicast")
    if err != nil {
        return err
    }
    fmt.Printf("rib response: status=%s data=%s\n", status, data)
    return nil
})
```

The engine routes the command by longest-match registry lookup and returns the full `{status, data}` response from the target handler.
<!-- source: pkg/plugin/rpc/types.go -- DispatchCommandInput, DispatchCommandOutput -->

Use `DispatchCommandResult` or `DispatchCommandArgsResult` to retain warning
lines and the optional original `RecordAnswer` counts. A partial or failed
record answer returns a Go error and keeps its completed data and refused
records in `result.Data`. Check that data even when the command failed. Counts
come from the original terminator, rather than from the document's keys.
<!-- source: pkg/plugin/sdk/sdk_engine.go -- DispatchResult, DispatchCommandResult, DispatchCommandArgsResult -->

## Help Text

Write `ze:help` on each command and each container your module adds on
the path to it. Keep the summary to one line of at most 256 bytes with no
control characters. Use `description` for the explanation, up to 4096 bytes.
A newline is the only control character allowed in the explanation.
Stage 1 names the module and node if a required summary is missing or blank.
<!-- source: internal/component/plugin/stage1/stage1_help.go -- RefuseNodeHelp -->

Give each argument leaf its own summary and explanation. Ze derives the
usage line from the leaves and prints it in the `fix:` for an invalid
invocation. The session menu, `system command help`, MCP, REST and gRPC
read the command's help from the same node. To hide a command from discovery,
set `ze:hidden true` on it or on a parent to hide the whole branch.
<!-- source: internal/component/command/usage.go -- Usage, UsageLine -->
<!-- source: internal/component/plugin/dispatch/command_registry.go -- Register -->
<!-- source: internal/component/plugin/stage1/stage1_commands.go -- RefuseNodelessCommands -->
<!-- source: internal/component/plugin/stage1/stage1_help.go -- RefuseUnsummarizedCommandNodes -->
