# Testing Your Plugin

This guide covers testing strategies for ze plugins using the SDK (`pkg/plugin/sdk`).

## Checking That a Program Is a Valid Plugin

The conformance checker judges a plugin program in any language. It starts the
program in declare mode (`ZE_PLUGIN_MODE=declare`, described in
[protocol.md](../protocol/index.md), "Query Mode: Answering Without Starting") and judges
what the program wrote. It needs no daemon and no config file.

With no daemon running, the conformance checker and offline config commands
(`ze config validate`, `fmt`, `dump`, `diff`, `graph`) start declared external
programs in declare mode (`ZE_PLUGIN_MODE=declare`, never their run loop) to
read their Stage 1 YANG modules and bus declarations. `ze show plugin
declarations config <file>` lists an external endpoint with state
`not-available` offline and names this checker; in a `ze cli` session against a
running daemon, `show plugin declarations config <file>` queries the program in
declare mode and reports its declarations.
<!-- source: internal/component/plugin/declarations.go -- configuredDeclarationRow, unavailableDeclarationRow, queriedDeclarationRow -->

Two commands run the same checker and write the same rows:

```bash
# The shipped binary, for a plugin author or an operator.
ze show plugin conformance run "./my-plugin --flag"
ze show plugin conformance run "./my-plugin --flag" name acme-monitor

# The development launcher, inside the Ze repository.
./le plugin conformance check run "./my-plugin --flag"
./le plugin conformance check run "./my-plugin --flag" name acme-monitor
```

The value after `run` is the run string you would configure under
`bus { endpoint <name> { external { run ...; } } }`, as one quoted token. A shell starts
it, and a relative path is read from the directory you typed the command in.
`name` is the plugin name the checks use in their refusals. Without it, the
name is the file name of the program the run string starts. The program has the
budget `ze.plugin.query.timeout` sets, 5 seconds by default.
<!-- source: internal/component/plugin/conformance/register.go -- dataConformance -->
<!-- source: internal/le/plugin/conformance/actions.go -- runCheck -->
<!-- source: internal/component/plugin/conformance/conformance.go -- Run, DefaultName -->

A caller cancellation or deadline stops the query's isolated process group and
joins it before the checker answers. That interruption produces an error and no
completed conformance report; it does not claim that the plugin failed. If the
caller remains active and the query's own budget expires, the `exits-clean` row
still fails.
<!-- source: internal/component/plugin/conformance/conformance.go -- Run -->
<!-- source: internal/component/plugin/declarations.go -- QueryDeclaration, canceledDeclarationQuery -->

### Checking a configured plugin through the daemon

`ze show plugin conformance run` runs only in the local shell because a daemon
never executes an arbitrary command string supplied by a remote caller. To run
the same checker remotely (over SSH, `ze cli`, REST, gRPC, MCP, or web) against
an external bus endpoint already accepted in the running configuration, use
`request plugin conformance`:

```bash
request plugin conformance name acme-monitor
```

The daemon looks up `acme-monitor` in the external endpoints published by the
current accepted configuration generation, starts it in declare mode in the
accepted configuration's directory, and runs the same `conformance.Run` check
table. Unconfigured names, staged candidates, unpromoted disk edits, and
endpoints removed by reload are refused without starting any program. Edit
authorization is required; read-only callers are refused. Caller cancellation
and daemon shutdown both stop and join the query's isolated process group
without fabricating failed rows, while a completed failed check keeps its full
`checks` rows alongside its error status.
<!-- source: internal/component/plugin/conformance/request.go -- handleRequestConformance, completeAcceptedExternalPlugins -->
<!-- source: internal/component/plugin/server/conformance_targets.go -- SetAcceptedExternalPlugins, AcceptedExternalPlugin -->
<!-- source: internal/component/config/implied.go -- ExtractAcceptedExternalPlugins -->

### The report

The report holds one row for each check, in the order the protocol reaches
them. Each row carries these fields:

| Field | Value |
|-------|-------|
| `check` | The name of the check |
| `stage` | The part of the protocol the check belongs to: `declare` for query mode, a stage number, or `transport`, `runtime`, `shutdown`, `schema` |
| `verdict` | `pass`, `fail` or `not-judged` |
| `reason` | What the check found. A passed row carries none |
| `fix` | The change that clears the row. A passed row carries none |
<!-- source: internal/component/plugin/conformance/conformance.go -- Row, Verdict -->

A `not-judged` row is a check that nobody ran, and its reason says why. A report
with no failed row is therefore not full conformance: read the `not-judged`
rows to learn what is still unproven.

The first four rows judge the declare-mode run itself:

| Check | It passes when |
|-------|----------------|
| `program-starts` | The run string starts a program. A shell exit of 126 or 127 means that no program started |
| `exits-clean` | The program exits 0 inside the budget and leaves no process holding its standard output |
| `declaration-line` | Standard output holds exactly one line: `#1 ze-plugin-engine:declare-registration` and the declaration as compact JSON, ended by one line feed |
| `declaration-decodes` | The JSON of that line decodes as a Stage 1 declaration, read as the daemon reads it: a key ze does not know fails the row with the daemon's own refusal, and the Stage 1 rows after it are not judged |
<!-- source: internal/component/plugin/conformance/checks.go -- programStarts, exitsClean, declarationLine, strictLine, declarationDecodes -->
<!-- source: internal/component/plugin/declarations.go -- queryExitOf -->

The next rows are the daemon's own Stage 1 checks, run over the declaration the
program wrote. The checker and the daemon read one table, so a row that fails
here is a declaration the daemon refuses, with the daemon's own reason. These
rows carry stage `1`: `protocol-version`, `replay-fence`, `dissemination`,
`filter-declarations`, `filter-insertions`, `filter-insertion-paths`, `drain`,
`resolver-caches`, `doctor-checks`, `drift-subsystems`, `enrichers`,
`pipe-aliases`, `answer-shapes`, `command-declarations`, `protocol-providers`, `help-texts`, `command-failures`,
`command-examples`, `command-timeouts`, `participant-nodes`, `bus-sends`, `bus-receives`,
`command-nodes-served` and `commands-are-nodes`. The row
`command-names` carries stage `5`. The daemon applies that rule at Stage 5,
where a bad name refuses the command and keeps the plugin.

`command-nodes-served` joins the YANG modules of the declaration to ze's own,
as the daemon does at `ze start`, and fails when a `ze:command` node of those
modules is not routed to a command the plugin declares: no declared command
reaches it on a word boundary, or the only one that does is a name the daemon
refuses at Stage 5. A module the join refuses fails the row with the join's
own refusal. The daemon also counts the commands other plugins registered
before this one, because the longest command that reaches a node takes it; the
checker runs one program, so it judges the declaration alone.

`commands-are-nodes` is the converse: it fails when a command the plugin
declares is the path of no `ze:command` node, either in the modules of the
declaration or in ze's own. A command with no node has no grammar, so the
daemon would refuse every word typed after it.
<!-- source: internal/component/plugin/server/stage1_commands.go -- refuseUnservedCommandNodes, commandModules, commandServed, refuseNodelessCommands, commandNodePaths -->
<!-- source: internal/component/plugin/server/command.go -- longestReach, commandReaches -->
<!-- source: internal/component/plugin/server/command_registry.go -- commandNameRefusal -->
<!-- source: internal/component/plugin/server/stage1_checks.go -- programAlone -->


When the program did not start, every later row is `not-judged`. When no
declaration was read, every Stage 1 row is `not-judged`. A row is never passed
for a declaration that nobody read.
<!-- source: internal/component/plugin/server/stage1_checks.go -- stage1Checks, JudgeDeclaration -->
<!-- source: internal/component/plugin/conformance/checks.go -- stage1Rows, judgedRow, notStartedRow -->

### What this version does not judge

These rows are `not-judged` in every report. Test each behavior under a
daemon: configure the plugin with `bus { endpoint <name> { external { run ...; } } }` and
start ze.

| Check | Stage | Why the checker does not judge it |
|-------|-------|-----------------------------------|
| `ambiguous-registration` | `1` | The check compares the declaration with the other plugins the daemon runs |
| `doctor-check-declared-twice` | `1` | The check compares the declared doctor checks with the registry row of the operator's block |
| `respawn-agreement` | `1` | The check compares the declared failure policy with the `respawn` leaf of the operator's config |
| `schema-unchanged` | `1` | The check compares the declared YANG modules with the ones the daemon read from the plugin when it started |
| `dependencies` | `1` | The check looks for each declared dependency among the plugins the daemon configured or loaded |
| `registration-conflicts` | `1` | The check writes the plugin's names into the daemon's registries, where another plugin can hold the same name |
| `tls-connect-back` | `transport` | The checker starts no hub, so the TLS connect-back and the `#0 auth` exchange do not run |
| `stage-2-config` | `2` | The checker sends no configure message |
| `stage-3-capabilities` | `3` | The checker reads no declare-capabilities message |
| `stage-4-registry` | `4` | The checker sends no share-registry message |
| `stage-5-ready` | `5` | The checker reads no ready message, so the subscriptions are not judged |
| `config-callbacks` | `runtime` | The checker opens no config transaction, so it calls no verify, apply, rollback or committed callback |
| `execute-command-framing` | `runtime` | The checker sends no execute-command, so it reads no answer line |
| `bye-and-exit` | `shutdown` | The checker sends no bye |
| `schema` | `schema` | The checker joins the YANG modules in the `schemas` list of the declaration only for `command-nodes-served` and `commands-are-nodes`, which fail with the join's refusal; it parses no config against them |
<!-- source: internal/component/plugin/conformance/register.go -- init, the notJudged registrations -->
<!-- source: internal/component/plugin/server/stage1_checks.go -- stage1Checks, the entries with daemonState -->
<!-- source: internal/component/plugin/conformance/checks.go -- daemonStateRows, notJudged -->

### Exit codes

| Code | Meaning |
|------|---------|
| 0 | No row failed. Some rows are `not-judged` |
| 1 | One row or more failed |
| 2 | No completed report: no run string, no shell on this host, an invalid budget, a caller that is not local, or caller cancellation or deadline during the query |
<!-- source: internal/component/plugin/conformance/conformance.go -- ExitConforms, ExitViolation, ExitNoRun, Run -->

### A sample report

This is the report of a conforming program. The `reason` and `fix` columns are
left out here to keep the lines short.

```
check                        stage      verdict
program-starts               declare    pass
exits-clean                  declare    pass
declaration-line             declare    pass
declaration-decodes          declare    pass
protocol-version             1          pass
replay-fence                 1          pass
dissemination                1          pass
filter-declarations          1          pass
filter-insertions            1          pass
filter-insertion-paths       1          pass
drain                        1          pass
resolver-caches              1          pass
doctor-checks                1          pass
drift-subsystems             1          pass
enrichers                    1          pass
pipe-aliases                 1          pass
answer-shapes                1          pass
command-declarations         1          pass
protocol-providers           1          pass
help-texts                   1          pass
command-failures             1          pass
command-examples             1          pass
command-timeouts             1          pass
participant-nodes            1          pass
bus-sends                    1          pass
bus-receives                 1          pass
command-nodes-served         1          pass
commands-are-nodes           1          pass
command-names                5          pass
ambiguous-registration       1          not-judged
terminal-cleanup-agreement   1          not-judged
drained-by                   1          not-judged
doctor-check-declared-twice  1          not-judged
bus-declaration-agreement    1          not-judged
respawn-agreement            1          not-judged
schema-unchanged             1          not-judged
dependencies                 1          not-judged
registration-conflicts       1          not-judged
tls-connect-back             transport  not-judged
stage-2-config               2          not-judged
stage-3-capabilities         3          not-judged
stage-4-registry             4          not-judged
stage-5-ready                5          not-judged
config-callbacks             runtime    not-judged
execute-command-framing      runtime    not-judged
bye-and-exit                 shutdown   not-judged
schema                       schema     not-judged
```
<!-- source: internal/component/plugin/conformance/register.go -- init, the check order and the column order -->
<!-- source: internal/component/plugin/server/stage1_checks.go -- stage1Checks, JudgeDeclaration, the Stage 1 rows and their order -->

`| json` gives the same rows under the key `checks`. The `le` command answers
one document that holds `plugin`, `run`, `verdict` and `checks`.
<!-- source: internal/component/plugin/conformance/register.go -- keyChecks -->
<!-- source: internal/component/plugin/conformance/conformance.go -- Report -->

### The `ze` command runs locally only

`ze show plugin conformance run` starts the program that the command line
names, so it runs in your own `ze` process, under your own identity. The daemon
starts no program that a remote caller names. Through the daemon (SSH, the web
UI, REST, gRPC, MCP), the command starts nothing and answers a refusal with
code 2. The refusal gives the reason and the command to run in your own shell
on the host that holds the program.
<!-- source: internal/component/plugin/conformance/register.go -- refuseRemoteCaller -->

The run string is one token, so quote it when it holds a space. When the words
after `run` give no single run string, for example two unquoted words, every
route refuses with code 2 and starts nothing. The refusal is the same locally
and through the daemon, and it names the command to type:
`ze show plugin conformance run "<run string>" name <plugin-name>`.
<!-- source: internal/component/plugin/conformance/register.go -- dataConformance -->

## Unit Testing with `net.Pipe`

The SDK is designed for testability. Use `net.Pipe()` to create a connected pair of
connections, then use `sdk.NewWithConn()` on one end and simulate the engine on the other.
<!-- source: pkg/plugin/sdk/sdk.go -- NewWithConn -->

```go
import (
    "net"
    "testing"

    "github.com/ze-software/ze/pkg/plugin/rpc"
    "github.com/ze-software/ze/pkg/plugin/sdk"
)

func newTestPair(t *testing.T) (*sdk.Plugin, *rpc.MuxConn) {
    t.Helper()

    pluginEnd, engineEnd := net.Pipe()
    t.Cleanup(func() {
        pluginEnd.Close()
        engineEnd.Close()
    })

    p := sdk.NewWithConn("test-plugin", pluginEnd)

    engineConn := rpc.NewConn(engineEnd, engineEnd)
    engineMux := rpc.NewMuxConn(engineConn)
    t.Cleanup(func() { engineMux.Close() })

    return p, engineMux
}
```
<!-- source: pkg/plugin/sdk/sdk_test.go -- newTestPair -->

The engine side uses `rpc.MuxConn` for bidirectional RPCs: it reads plugin requests
via `Requests()` and sends engine callbacks via `CallRPC`.
<!-- source: pkg/plugin/rpc/mux.go -- MuxConn, NewMuxConn, Requests, CallRPC -->
<!-- source: pkg/plugin/rpc/conn.go -- NewConn, Conn -->

## Testing Event Handlers

Register callbacks with `OnEvent`, `OnConfigure`, or `OnExecuteCommand`, then
run the plugin in a goroutine and simulate engine messages from the other end of the pipe.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnEvent, OnConfigure, OnExecuteCommand -->

```go
func TestEventHandler(t *testing.T) {
    p, engineMux := newTestPair(t)

    eventReceived := make(chan string, 1)
    p.OnEvent(func(event string) error {
        eventReceived <- event
        return nil
    })

    ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
    defer cancel()

    errCh := make(chan error, 1)
    go func() {
        errCh <- p.Run(ctx, &sdk.Registration{})
    }()

    // Complete the 5-stage startup from the engine side
    completeStartup(t, ctx, engineMux)

    // Deliver an event
    eventInput := struct {
        Event string `json:"event"`
    }{Event: `{"type":"bgp","bgp":{"peer":{"address":"10.0.0.1"}}}`}

    _, err := engineMux.CallRPC(ctx, "ze-plugin-callback:deliver-event", eventInput)
    require.NoError(t, err)

    select {
    case got := <-eventReceived:
        assert.Contains(t, got, "10.0.0.1")
    case <-time.After(time.Second):
        t.Fatal("event callback not called")
    }

    // Shutdown
    byeInput := struct {
        Reason string `json:"reason"`
    }{Reason: "test-done"}
    _, _ = engineMux.CallRPC(ctx, "ze-plugin-callback:bye", byeInput)

    require.NoError(t, <-errCh)
}
```
<!-- source: pkg/plugin/sdk/sdk_test.go -- TestSDKEventDelivery -->

## Simulating the 5-Stage Startup

The `Run()` method performs the 5-stage startup protocol before entering the event
loop. Tests must simulate all five stages from the engine side.
<!-- source: pkg/plugin/sdk/sdk.go -- Run -->

Stage 1 must answer the negotiated protocol version, not an empty `ok`: the SDK
refuses a missing or different version before continuing to Stage 2.
<!-- source: pkg/plugin/sdk/sdk_version.go -- acceptProtocolVersion -->

```go
func completeStartup(t *testing.T, ctx context.Context, engineMux *rpc.MuxConn) {
    t.Helper()

    // Stage 1: read declare-registration, answer the protocol version
    req := <-engineMux.Requests()
    assert.Equal(t, "ze-plugin-engine:declare-registration", req.Method)
    require.NoError(t, engineMux.SendResult(ctx, req.ID,
        &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}))

    // Stage 2: send configure
    configInput := struct {
        Sections []sdk.ConfigSection `json:"sections"`
    }{}
    _, err := engineMux.CallRPC(ctx, "ze-plugin-callback:configure", configInput)
    require.NoError(t, err)

    // Stage 3: read declare-capabilities, respond OK
    req = <-engineMux.Requests()
    assert.Equal(t, "ze-plugin-engine:declare-capabilities", req.Method)
    require.NoError(t, engineMux.SendOK(ctx, req.ID))

    // Stage 4: send share-registry
    registryInput := struct {
        Commands []sdk.RegistryCommand `json:"commands"`
    }{}
    _, err = engineMux.CallRPC(ctx, "ze-plugin-callback:share-registry", registryInput)
    require.NoError(t, err)

    // Stage 5: read ready, respond OK
    req = <-engineMux.Requests()
    assert.Equal(t, "ze-plugin-engine:ready", req.Method)
    require.NoError(t, engineMux.SendOK(ctx, req.ID))
}
```
<!-- source: pkg/plugin/sdk/sdk_test.go -- completeStartup -->

The five stages are:

| Stage | Direction | RPC Method |
|-------|-----------|------------|
| 1 | Plugin to Engine | `ze-plugin-engine:declare-registration` |
| 2 | Engine to Plugin | `ze-plugin-callback:configure` |
| 3 | Plugin to Engine | `ze-plugin-engine:declare-capabilities` |
| 4 | Engine to Plugin | `ze-plugin-callback:share-registry` |
| 5 | Plugin to Engine | `ze-plugin-engine:ready` |

<!-- source: pkg/plugin/sdk/sdk.go -- Run (stages 1-5) -->

## Testing Command Execution

Plugins register command handlers with `OnExecuteCommand`. The handler receives
a serial, command name, args, and peer address, and returns status, data, and error.
Each command the plugin declares at Stage 1 is the path of a `ze:command` node
in the `-cmd` module it sends in `Schemas`
([commands.md](../commands/index.md#declaring-and-handling-commands)). The test engine
below answers Stage 1 without judging the declaration, so
`ze show plugin conformance run "<run string>"` is what proves the daemon
accepts it.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnExecuteCommand -->

```go
func TestCommandHandler(t *testing.T) {
    p, engineMux := newTestPair(t)

    p.OnExecuteCommand(func(serial, command string, args []string, peer string, pipe []sdk.PipeOperation) (string, any, error) {
        if command == "show my-plugin status" {
            return "done", `{"status":"healthy"}`, nil
        }
        return "error", "unknown command", nil
    })

    ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
    defer cancel()

    errCh := make(chan error, 1)
    go func() {
        errCh <- p.Run(ctx, &sdk.Registration{
            // cmdYANG holds the ze:command node "show my-plugin status": a
            // daemon refuses a declared command that is no node's path.
            Schemas: []sdk.SchemaDecl{
                {Module: "my-plugin-cmd", Namespace: "urn:example:my-plugin:cmd", YANGText: cmdYANG},
            },
            Commands: []sdk.CommandDecl{
                {Name: "show my-plugin status"},
            },
        })
    }()

    completeStartup(t, ctx, engineMux)

    // Send execute-command
    cmdInput := struct {
        Serial  string   `json:"serial"`
        Command string   `json:"command"`
        Args    []string `json:"args,omitempty"`
        Peer    string   `json:"peer,omitempty"`
    }{Serial: "1", Command: "show my-plugin status"}

    out := executeCommand(t, ctx, engineMux, cmdInput)
    assert.Equal(t, "done", out.Status)
    assert.Contains(t, string(out.Data), "healthy")
}
```
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnExecuteCommand -->

`CallRPC` cannot read this answer. A plugin answers `execute-command` with a
head, its records and a terminator, so a test that reads one JSON result takes
the head line's tail for its payload. Read the answer with `CallAnswer` and
collapse it, which is the engine's own three steps:

```go
func executeCommand(t *testing.T, ctx context.Context, mux *rpc.MuxConn, input any) *rpc.ExecuteCommandOutput {
    t.Helper()

    answer, err := mux.CallAnswer(ctx, "ze-plugin-callback:execute-command", input)
    require.NoError(t, err)

    document, collapseErr := rpc.CollapseAnswer(answer)
    require.NoError(t, answer.Err(), "the answer must reach its terminator")
    require.NoError(t, collapseErr)
    return &rpc.ExecuteCommandOutput{Status: answer.Status, Data: document}
}
```

`answer.Err()` is read AFTER the collapse, because the walk is what fills it.
<!-- source: pkg/plugin/rpc/mux.go -- MuxConn.CallAnswer -->
<!-- source: pkg/plugin/rpc/collapse.go -- CollapseAnswer -->
<!-- source: internal/component/plugin/ipc/rpc.go -- PluginConn.SendExecuteCommandAnswer, ExecuteCommandValue -->
<!-- source: pkg/plugin/rpc/types.go -- ExecuteCommandInput, ExecuteCommandOutput -->

## Testing Configuration Handling

The `OnConfigure` callback receives config sections during Stage 2.
The `OnConfigVerify` and `OnConfigApply` callbacks handle config reload. A test
pair that wants config and exercises config-verify or config-apply must register
`OnConfigApply` or call `DeclareAppliesNothing`: without either the SDK refuses
the reload, and `TestConfigApplyWithoutHandlerIsRefused` in
`pkg/plugin/sdk/sdk_callbacks_test.go` asserts that refusal.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnConfigure, OnConfigVerify, OnConfigApply, DeclareAppliesNothing -->

```go
func TestConfigHandler(t *testing.T) {
    p, engineMux := newTestPair(t)

    var receivedConfig []sdk.ConfigSection
    p.OnConfigure(func(sections []sdk.ConfigSection) error {
        receivedConfig = sections
        return nil
    })

    ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
    defer cancel()

    errCh := make(chan error, 1)
    go func() {
        errCh <- p.Run(ctx, &sdk.Registration{
            WantsConfig: []string{"bgp"},
        })
    }()

    // Stage 1: answer the protocol version
    req := <-engineMux.Requests()
    require.NoError(t, engineMux.SendResult(ctx, req.ID,
        &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}))

    // Stage 2: send config
    configInput := struct {
        Sections []sdk.ConfigSection `json:"sections"`
    }{
        Sections: []sdk.ConfigSection{
            {Root: "bgp", Data: `{"router-id":"1.2.3.4"}`},
        },
    }
    _, err := engineMux.CallRPC(ctx, "ze-plugin-callback:configure", configInput)
    require.NoError(t, err)

    assert.Equal(t, 1, len(receivedConfig))
    assert.Equal(t, "bgp", receivedConfig[0].Root)
}
```
<!-- source: pkg/plugin/rpc/types.go -- ConfigSection -->
<!-- source: pkg/plugin/sdk/sdk_version.go -- acceptProtocolVersion -->

## Table-Driven Tests

Test multiple scenarios efficiently using Go table-driven test patterns:

```go
func TestCommandDispatch(t *testing.T) {
    tests := []struct {
        name       string
        command    string
        wantStatus string
        wantData   string
    }{
        {"known command", "show-routes", "done", `{"count":42}`},
        {"unknown command", "invalid", "error", "unknown command"},
        {"empty args", "show-routes", "done", `{"count":42}`},
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            p, engineMux := newTestPair(t)

            p.OnExecuteCommand(func(serial, cmd string, args []string, peer string, pipe []sdk.PipeOperation) (string, any, error) {
                if cmd == "show-routes" {
                    return "done", `{"count":42}`, nil
                }
                return "error", "unknown command", nil
            })

            ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
            defer cancel()

            go func() { _ = p.Run(ctx, &sdk.Registration{}) }()
            completeStartup(t, ctx, engineMux)

            cmdInput := struct {
                Serial  string `json:"serial"`
                Command string `json:"command"`
            }{Serial: "1", Command: tt.command}

            out := executeCommand(t, ctx, engineMux, cmdInput)
            assert.Equal(t, tt.wantStatus, out.Status)
            assert.JSONEq(t, tt.wantData, string(out.Data))
        })
    }
}
```
<!-- source: pkg/plugin/sdk/sdk_types.go -- ExecuteCommandOutput -->
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnExecuteCommand -->
<!-- source: pkg/plugin/rpc/mux.go -- MuxConn, CallRPC -->

## In-Tree Plugin Smoke Fixture

Every new in-tree shipped plugin registered through `registry.Register` owes a
smoke fixture at `<package>/testdata/smoke.ci`. The fixture provides a minimal
`running.conf` that starts the plugin and wakes its background workers or
timers. `./le test smoke` then verifies that the plugin stays `Running` in
`show system subsystem list | json` without crashes, races, or unclean stops.

Verify the fixture before you land the plugin:

```bash
./le test smoke check
./le test smoke run plugin <plugin-name>
```

`./le test smoke check` fails if any registered shipped plugin lacks
`<package>/testdata/smoke.ci` or carries an empty `# smoke-opt-out:` reason.
Full fixture rules and directives are in
[`../architecture/testing/smoke-run.md`](https://github.com/ze-software/ze/blob/main/docs/architecture/testing/smoke-run.md).
<!-- source: internal/le/test/smoke/discover.go -- DiscoverPlugins, FixturePath, CheckFixtures, ParseFixtureDirectives -->
<!-- source: internal/le/test/smoke/actions.go -- actions, RunSmoke -->

## CI Integration

```yaml
# .github/workflows/test.yml (or Forgejo/Woodpecker equivalent)
jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v3

      - name: Set up Go
        uses: actions/setup-go@v4
        with:
          go-version: '1.21'

      - name: Test
        run: go test -race -v ./...

      - name: Build plugin
        run: go build -o my-plugin
```

## Coverage

Run with coverage:

```bash
go test -race -cover -coverprofile=coverage.out ./...
go tool cover -html=coverage.out
```

Target at least 80% coverage on handlers.

## Debugging

Enable debug logging with ze's hierarchical log system:
<!-- source: pkg/plugin/sdk/sdk.go -- NewFromEnv -->

```bash
# Set the base log level (ze.log); ze.log.<subsystem> sets one subsystem
export ZE_LOG=debug
./my-plugin
```

Or add structured logging in your plugin:

```go
import "log/slog"

p.OnEvent(func(event string) error {
    slog.Debug("event received", "event", event)
    // ...
    return nil
})
```
