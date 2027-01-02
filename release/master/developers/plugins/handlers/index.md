# Plugin Handlers

Handlers process engine-initiated callbacks during startup and at runtime.
They are registered on the `sdk.Plugin` before calling `Run()`.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- all On* methods -->

## Registration

Register handlers before calling `Run()`:

```go
p := sdk.NewWithConn("my-plugin", conn)

// Startup handlers (named handler types defined in sdk package)
p.OnConfigure(func(sections []sdk.ConfigSection) error { ... })
p.OnShareRegistry(func(commands []sdk.RegistryCommand) { ... })

// Runtime handlers
p.OnEvent(func(event string) error { ... })
p.OnExecuteCommand(func(serial, command string, args []string, peer string, pipe []sdk.PipeOperation) (string, any, error) { ... })
p.OnConfigVerify(func(sections []sdk.ConfigSection) error { ... })
p.OnConfigApply(func(diffs []sdk.ConfigDiffSection) error { ... })
// A plugin that applies nothing uses this call in place of OnConfigApply.
// p.DeclareAppliesNothing("why a reload has nothing for this plugin to apply")
p.OnValidateOpen(func(input *sdk.ValidateOpenInput) *sdk.ValidateOpenOutput { ... })
p.OnPeerReady(func(input *sdk.PeerReadyInput) *sdk.PeerReadyOutput { ... })
p.OnBye(func(reason string) error { ... })

// Post-startup callbacks (safe to make engine calls here)
p.OnStarted(func(ctx context.Context) error { ... })
p.OnRoutingActivate(func(ctx context.Context) error { ... })

// NLRI handlers
p.OnEncodeNLRI(func(family string, args []string) (string, error) { ... })
p.OnDecodeNLRI(func(family string, hex string, addPath, withdraw bool) (any, error) { ... })

p.Run(ctx, &sdk.Registration{...})
```

## Handler Reference

### OnCurrentSelection

<!-- source: pkg/plugin/sdk/sdk_current_selection.go -- OnCurrentSelection -->

Register this handler when a selecting plugin can answer its current desired
selection for a destination session and native keys. The SDK declares support
from the handler registration. This does not grant permission to send routes.
Return the exact requested scope and ordered key/revision echoes, the current
selection cut, and each key's explicit presence and current revision. Return no
candidate routes. An absent key has revision zero; a present key's revision
cannot exceed the cut.

The handler runs on a separate bounded worker and may overlap ordinary events,
execute-command and source-policy handlers. Read only a published snapshot;
never call engine RPC, perform I/O or take election or peer locks. Honor the
context. `Run` cancels and joins this worker before returning, so state remains
owned until that return.

### OnConfigure

Called during Stage 2 when the engine delivers config sections.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnConfigure -->

```go
p.OnConfigure(func(sections []sdk.ConfigSection) error {
    for _, s := range sections {
        // s.Root: config root name (e.g., "bgp")
        // s.Data: JSON-encoded config data
        var cfg MyConfig
        if err := json.Unmarshal([]byte(s.Data), &cfg); err != nil {
            return fmt.Errorf("parse config: %w", err)
        }
        // Store config for later use
    }
    return nil
})
```

**ConfigSection fields:**
<!-- source: pkg/plugin/rpc/types.go -- ConfigSection -->

| Field | Type | Description |
|-------|------|-------------|
| `Root` | `string` | Config root name (e.g., `"bgp"`) |
| `Data` | `string` | JSON-encoded config data |
| `Resolved` | `string` | Read-only JSON array for a root with [projected references](../protocol/index.md#stage-2-config-engine-to-plugin) |
| `NetworkInstance` | `string` | Network instance that holds the block. Empty for the default instance |
| `Table` | `uint32` | Kernel routing table of that instance |
| `Interfaces` | `[]string` | Interfaces of that instance, sorted |

A plugin that wants `network/instance/*/<block>` receives one section for each
instance. Compare `s.Key()`, which joins `Root` and `NetworkInstance`, and never
`Root` alone. An engine that opens sockets in an instance registers
`OnRoutingActivate` and opens them there, because the device of the instance can be
missing until then.
<!-- source: pkg/plugin/rpc/section_key.go -- SectionKey, ConfigSection.Key, ConfigDiffSection.Key -->

Return `nil` to accept the config, or an error to reject (aborts startup).

### OnShareRegistry

Called during Stage 4 when the engine shares the command registry.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnShareRegistry -->

```go
p.OnShareRegistry(func(commands []sdk.RegistryCommand) {
    for _, cmd := range commands {
        // cmd.Name: command name (e.g., "peer")
        // cmd.Plugin: plugin that registered it
        // cmd.Encoding: encoding format
    }
})
```

**RegistryCommand fields:**
<!-- source: pkg/plugin/rpc/types.go -- RegistryCommand -->

| Field | Type | Description |
|-------|------|-------------|
| `Name` | `string` | Command name |
| `Plugin` | `string` | Plugin that registered it |
| `Encoding` | `string` | Encoding format |

This handler does not return a value. The registry is informational.

### OnEvent

Register the handler before `Run` and [declare the messages](#declaring-event-subscriptions)
that the plugin receives. With JSON encoding and no extra event envelope,
the outer `type` identifies BGP. Read `bgp.message.type` for the event.
Try [Watch a BGP session](../index.md#watch-a-bgp-session)
to trigger a state change and an UPDATE in Go or Python.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnEvent, SetEnvelope -->
<!-- source: internal/component/bgp/format/text_json.go -- appendStateChangeJSON, appendFilterResultJSON -->

```go
p.OnEvent(func(event string) error {
    var evt struct {
        BGP struct {
            Message struct {
                Type string `json:"type"`
            } `json:"message"`
            State string `json:"state"`
        } `json:"bgp"`
    }
    if err := json.Unmarshal([]byte(event), &evt); err != nil {
        return fmt.Errorf("parse event: %w", err)
    }

    switch evt.BGP.Message.Type {
    case "state":
        log.Print("peer state: ", evt.BGP.State)
    case "update", "sent":
        log.Print(event)
    }
    return nil
})
```

Return `nil` to acknowledge, or an error to signal failure.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnEvent -->

### OnEventSettlement

Register this handler before `Run` when an event starts deferred work. The global
quiesce barrier calls it after earlier events were applied. Return only after
their downstream effects complete, and honor the supplied context. The handler
runs on an independent bounded worker, so events and nested engine calls can
continue while it waits. A synchronous observer needs no settlement handler.
<!-- source: pkg/plugin/sdk/sdk_event_settlement.go -- OnEventSettlement, EventSettlementHandler -->
<!-- source: internal/component/plugin/process/event_settlement.go -- SettleEventsApplied -->

### OnExecuteCommand

Called at runtime when the engine routes a command to the plugin.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnExecuteCommand -->
<!-- source: pkg/plugin/rpc/types.go -- ExecuteCommandInput, ExecuteCommandOutput -->

```go
p.OnExecuteCommand(func(serial, command string, args []string, peer string, pipe []sdk.PipeOperation) (status string, data any, err error) {
    // serial: request correlation ID
    // command: the command name (e.g., "rib adjacent status")
    // args: additional arguments
    // peer: peer address (if command is peer-scoped)
    // pipe: the pipe operations the command declares, in the order typed

    switch command {
    case "rib adjacent status":
        result, _ := json.Marshal(map[string]any{
            "running": true,
            "peers":   2,
        })
        return "done", string(result), nil

    default:
        return "", "", fmt.Errorf("unknown command: %s", command)
    }
})
```

**Parameters:**

| Parameter | Type | Description |
|-----------|------|-------------|
| `serial` | `string` | Request correlation ID |
| `command` | `string` | Full command name |
| `args` | `[]string` | Additional arguments |
| `peer` | `string` | Peer address (may be empty) |
| `pipe` | `[]sdk.PipeOperation` | The operations the command declares in its `Pipes` entries with an `argument`, in the order typed, each a `Name` and its decoded `Args`; never inside `args`. The engine applies the rest of the chain to the answer ([commands.md](../commands/index.md), "Declaring a Pipe Operation for Your Command") |

**Return values:**

| Return | Type | Description |
|--------|------|-------------|
| `status` | `string` | `"done"` or `"error"` |
| `data` | `any` | The value the command produced, marshaled once by the SDK, or an `sdk.Records` walk |
| `err` | `error` | Non-nil triggers error response |

A command that walks a large collection returns an `sdk.Records` for `data`. The
SDK then writes one line for each row rather than one document, so neither the
plugin nor the engine holds the whole answer. See
[commands.md](../commands/index.md), "Success with Rows".
<!-- source: pkg/plugin/records.go -- Records, Records.WriteAnswer -->

### OnExecuteInstanceCommand

Register this in place of `OnExecuteCommand` when a command of the plugin answers in a
[network instance](../commands/index.md#answering-for-one-network-instance), which it declares
with `CommandDecl.Instance`. The handler gets an `sdk.CommandInstance` before the
parameters of `OnExecuteCommand`: the `Name` the operator typed and the `TableID` of its
route table, both zero for the bare command. It returns the same values. The two calls
set one handler, so the last one stands. A handler set with `OnExecuteCommand` is never
handed an instance: the SDK answers such a request with an error.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnExecuteInstanceCommand, OnExecuteCommand, refuseInstance -->
<!-- source: pkg/plugin/rpc/types.go -- CommandInstance -->

### OnConfigVerify

Called during config reload to validate a candidate config. The plugin receives
the full candidate config sections and returns nil to accept or an error to reject.
If no handler is registered, config-verify accepts. Either way, a plugin that
registered neither `OnConfigApply` nor `DeclareAppliesNothing` is refused before
the handler runs: see "A plugin with no apply handler" below.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnConfigVerify, configVerifyCallback -->
<!-- source: pkg/plugin/rpc/types.go -- ConfigVerifyInput -->

```go
p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
    for _, s := range sections {
        var cfg MyConfig
        if err := json.Unmarshal([]byte(s.Data), &cfg); err != nil {
            return fmt.Errorf("invalid config: %w", err)
        }

        // Validate semantic constraints
        if cfg.HoldTime > 0 && cfg.HoldTime < 3 {
            return fmt.Errorf("hold-time must be 0 or >= 3, got %d", cfg.HoldTime)
        }
    }
    return nil // Accept
})
```

Return `nil` to accept the candidate config, or an error to reject the reload.

### OnConfigApply

Called during config reload to apply config changes. The plugin receives diff
sections describing what changed (added, removed, changed) and returns nil to
accept or an error to reject. A plugin that declares `WantsConfig` must register
it or call `DeclareAppliesNothing`; the handler must not be nil, and the call
panics on a nil one.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnConfigApply -->
<!-- source: pkg/plugin/rpc/types.go -- ConfigApplyInput, ConfigDiffSection -->

```go
p.OnConfigApply(func(diffs []sdk.ConfigDiffSection) error {
    for _, d := range diffs {
        // d.Root: config root name
        // d.Added: JSON-encoded added config (may be empty)
        // d.Removed: JSON-encoded removed config (may be empty)
        // d.Changed: JSON-encoded changed config (may be empty)

        if d.Added != "" {
            // Apply additions
        }
        if d.Removed != "" {
            // Apply removals
        }
        if d.Changed != "" {
            // Apply modifications
        }
    }
    return nil
})
```

**ConfigDiffSection fields:**
<!-- source: pkg/plugin/rpc/types.go -- ConfigDiffSection -->

| Field | Type | Description |
|-------|------|-------------|
| `Root` | `string` | Config root name (e.g., `"bgp"`) |
| `Added` | `string` | JSON-encoded added config |
| `Removed` | `string` | JSON-encoded removed config |
| `Changed` | `string` | JSON-encoded changed config |
| `Resolved` | `string` | Full replacement of the projected values. `[]` clears them |
| `NetworkInstance`, `Table`, `Interfaces` | `string`, `uint32`, `[]string` | The network instance of the change, as in `ConfigSection` |

When only the table or the interfaces of an instance changed, the diff has no
`Added`, `Removed` or `Changed`. Take the block from the section of the verify
that came before it.
<!-- source: internal/component/plugin/server/reload_tx.go -- declaredDiffSections -->

A change to a referenced definition can produce a diff with only `Root` and
`Resolved`. When the root has projected references, refuse missing or malformed
answers even if the config data alone would be valid.
<!-- source: internal/component/config/plugin_verify.go -- BuildEndpointDiffs -->

### DeclareAppliesNothing

A plugin that declares `WantsConfig` but holds nothing a reload can apply says
so in place of an apply handler. Use it when the plugin reads no leaf of its
roots, or reads only capability leaves. `DeclareCapabilitiesFrom` carries the
candidate declaration at config-verify, and the engine installs it when the
transaction applies, so the plugin has no separate capability state to apply.
Its `config-apply` is accepted, the rollback
gate opens as for any accepted apply, and a debug line names the plugin, the
changed roots and the reason. The reason must not be empty: the call panics on
an empty one. A plugin that reads a leaf it could apply registers
`OnConfigApply` instead.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- DeclareAppliesNothing -->
<!-- source: pkg/plugin/sdk/capability_declaration.go -- DeclareCapabilitiesFrom, composeCapabilityVerify -->
<!-- source: internal/component/plugin/server/config_tx_capabilities.go -- installStagedCapabilities -->

```go
p.DeclareCapabilitiesFrom(hostnameCapabilities)
p.DeclareAppliesNothing("the engine installs the candidate hostname capability declaration")
```

### A plugin with no apply handler

A plugin that registers neither `OnConfigApply` nor `DeclareAppliesNothing`
cannot apply a reload, so the SDK refuses one rather than accept a change the
plugin would never act on. Its `config-verify` answers an error before any
`OnConfigVerify` handler runs, and so does its `config-apply` if one arrives;
the refused apply opens no rollback gate. The reload is refused and the running
config stays in force. The text names the plugin, the roots that changed, and
the restart that delivers the change at startup instead:

```
plugin <name> cannot apply a change to <roots> while ze runs: it registered no config apply handler and does not declare that it applies nothing, so it would accept the change and keep running the old config
```
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- configVerifyCallback, refuseConfigApply, refuseWithoutApply -->

Two consequences follow for a third-party plugin that registers only
`OnConfigure`:

- A plugin that declares a shared root, such as `WantsConfig: []string{"bgp"}`,
  takes part in every reload that changes anything under that root, so it
  refuses every edit there, including one to a leaf it never reads. Register
  `OnConfigApply` (or `sdk.NewConfigTx(...).Register(p)`) when it reads a leaf
  a reload can change, or `DeclareAppliesNothing` when it reads none.
- Removing the plugin's root is refused too. The engine still sends the plugin
  a `config-verify` for a root the candidate no longer holds, with the section
  data `{}`, and the SDK refuses it like any other change.
<!-- source: internal/component/plugin/server/reload_compensation.go -- reloadConfigSections -->

### OnValidateOpen

Called when the engine receives an OPEN message and wants the plugin to validate
the session. When this handler is registered, `WantsValidateOpen` is automatically
set to `true` in the Stage 1 registration.

When the plugin starts while sessions are up, the engine calls the handler for
each of them with `input.Repeated` true. Store what you need from the OPEN, unless
you already hold a value of the same or a higher `input.Generation`. A refusal is
reported to the operator and does not end the session. Answer within 5 seconds: no
answer fails the start of the plugin. Your filters get no route before the last
of these calls returned.
<!-- source: internal/component/bgp/reactor/repeated_open.go -- repeatOpens -->
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnValidateOpen -->
<!-- source: pkg/plugin/rpc/types.go -- ValidateOpenInput, ValidateOpenOutput -->

```go
p.OnValidateOpen(func(input *sdk.ValidateOpenInput) *sdk.ValidateOpenOutput {
    // input.Peer: peer address
    // input.Local: local OPEN message (ASN, RouterID, HoldTime, Capabilities)
    // input.Remote: remote OPEN message

    // Check remote capabilities
    for _, cap := range input.Remote.Capabilities {
        if cap.Code == 64 { // Graceful Restart
            // Validate GR parameters
        }
    }

    // Accept or reject
    return &sdk.ValidateOpenOutput{Accept: true}

    // To reject:
    // return &sdk.ValidateOpenOutput{
    //     Accept:        false,
    //     NotifyCode:    2, // OPEN Message Error
    //     NotifySubcode: 6, // Unacceptable Hold Time
    //     Reason:        "hold time too low",
    // }
})
```

When a refusal leaves `NotifyCode` out, or sets it to 0, Ze sends OPEN Message Error
(2) with subcode 0, and ignores `NotifySubcode`. A code that you set is sent as it
is, with its subcode.

Name code 6 (Cease) with subcode 5 (Connection Rejected, RFC 4486) only for a refusal
by policy, when the OPEN itself is correct. Never name it for an error in the OPEN:
RFC 4271 Section 6.7 forbids a Cease there, and Ze cannot tell the two apart.
<!-- source: internal/component/bgp/server/validate.go -- openRefusal -->

**ValidateOpenInput fields:**
<!-- source: pkg/plugin/rpc/types.go -- ValidateOpenInput -->

| Field | Type | Description |
|-------|------|-------------|
| `Peer` | `string` | Peer address |
| `Local` | `ValidateOpenMessage` | Local OPEN message |
| `Remote` | `ValidateOpenMessage` | Remote OPEN message |

**ValidateOpenMessage fields:**
<!-- source: pkg/plugin/rpc/types.go -- ValidateOpenMessage -->

| Field | Type | Description |
|-------|------|-------------|
| `ASN` | `uint32` | AS number |
| `RouterID` | `string` | Router ID (IP string) |
| `HoldTime` | `uint16` | Hold time in seconds |
| `Capabilities` | `[]ValidateOpenCapability` | Capabilities (code + hex value) |

**ValidateOpenOutput fields:**
<!-- source: pkg/plugin/rpc/types.go -- ValidateOpenOutput -->

| Field | Type | Description |
|-------|------|-------------|
| `Accept` | `bool` | `true` to accept, `false` to reject |
| `NotifyCode` | `uint8` | NOTIFICATION code (on reject) |
| `NotifySubcode` | `uint8` | NOTIFICATION subcode (on reject) |
| `Reason` | `string` | Human-readable reason (on reject) |

If no handler is registered, OPEN validation returns `{accept: true}` (no-op).

### OnPeerReady

Says whether a peer may start. Register it when a filter of the plugin declares
`PeersWait`, because it judges routes against data it has to fetch first. `Run`
refuses a plugin that declares `PeersWait` without it. Ze asks before it dials a
peer, for each connection a peer opens, and again with the AS number once it has
read the peer's OPEN. It sends no OPEN while the answer is wait. It always asks once
more just before the session is Established, and ends the session when the answer is
not `PeerReadyStart`: `docs/architecture/api/process-protocol.md`, "Peer readiness".

```go
p.OnPeerReady(func(input *sdk.PeerReadyInput) *sdk.PeerReadyOutput {
    if input.RemoteAS == 0 {
        return &sdk.PeerReadyOutput{Answer: sdk.PeerReadyNeedsAS}
    }
    if lists.stored(input.RemoteAS) {
        return &sdk.PeerReadyOutput{Answer: sdk.PeerReadyStart}
    }
    return &sdk.PeerReadyOutput{
        Answer: sdk.PeerReadyWait,
        Reason: "the prefix list of this AS is not stored yet",
        Fix:    "ze request my-filter update", // the command that fetches it
    }
})
```

Answer from what the plugin holds. The handler runs on the plugin's event loop
and has 5 seconds, so it MUST NOT fetch. No answer, a nil answer and a wait
without a reason and a fix all make the peer wait.

Once the plugin has the data a waiting peer lacked, tell Ze to ask again. An answer
that was `PeerReadyStart` and is now a wait, for example after a commit, needs no
notice: the last question gets it. Declare
`{Message: "bgp:peer-readiness-changed"}` in Stage 1 `Sends`, and name each peer
as `input.Peer` gave it:

```go
_, err := p.EmitEvent(ctx, "bgp", "peer-readiness-changed", "", "", `{"peers":["edge1"]}`)
```
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnPeerReady, refuseUnansweredPeersWait -->
<!-- source: pkg/plugin/rpc/peer_ready.go -- PeerReadyInput, PeerReadyOutput -->

### Route filters

**Change local preference from 100 to 200.** Start the
[Go or Python session watcher](../index.md#watch-a-bgp-session).
Both programs declare the `prefer` import filter. Each reads
`local-preference` and returns a `modify` verdict only for a value of 100.
The filter takes effect when you add `watch:prefer` to a peer's import
policy. An event subscription alone only reports the route.
<!-- source: pkg/plugin/rpc/types.go -- FilterDecl, FilterUpdateOutput, MessageReceiveDecl -->
<!-- source: internal/component/bgp/config/external_filters.go -- judgeExternalChainRef -->

In terminal three, check the route that r1 received from r2.

```bash
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2221 --user lab -c "show rib bgp | limit prefix 198.51.100.0/24 | received | json"
```
<!-- source: test/plugin/policy-statement-per-range-localpref.ci -- prefix selection and received local preference -->

Find `local-preference` and check its `value`. Leave r2 running.
Press Ctrl+C in terminal one to stop r1. In that terminal, add the filter
under `peer r2` and start r1 with the new file.

```bash
awk '
    { print }
    /peer r2 \{/ {
        print "        filter {"
        print "            import {"
        print "                filters [ watch:prefer ];"
        print "                final accept;"
        print "            }"
        print "        }"
    }
' "$lab/r1.conf" > "$lab/filtered.conf" &&
./ze start "$lab/filtered.conf"
```
<!-- source: examples/quickstart/r1.conf -- peer r2 -->
<!-- source: test/plugin/filter-wire-python-plugin.ci -- peer import filter reference -->

When the session comes up again, repeat the command in terminal three.
Compare the same prefix in both replies.

| r1 import policy | Prefix from r2 | Local preference |
|---|---|---|
| Before adding the filter | `198.51.100.0/24` | 100 |
| With `watch:prefer` | `198.51.100.0/24` | 200 |
<!-- source: examples/quickstart/r2.conf -- advertised prefix -->
<!-- source: internal/component/bgp/policychain/external_attributes.go -- applyNumericSet -->

If the value stays at 100, check that r1 started from `filtered.conf` and
that the import list names `watch:prefer`. If the route is missing, check
the session and the plugin log. Declare `local-preference` in both `reads`
and `sets`. Send the value as a JSON number. Python must return one verdict for
each route in request order. Press Ctrl+C in terminals two and one to
stop the lab.
<!-- source: internal/component/bgp/policychain/external.go -- judgeExternal, externalMaySet, applyExternalSet -->
<!-- source: internal/component/bgp/policychain/external_attributes.go -- applyNumericSet -->
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- answerFilterBatch -->
<!-- source: test/plugin/filter-wire-python-plugin.ci -- ordered filter verdicts -->

#### Register an evaluator

A filter has one evaluator for both transports. Register it with
`p.OnFilter(eval)`, where `eval` takes one `*sdk.FilterRoute` and answers the
verdict and the sets (`*sdk.FilterUpdateOutput`), or an error that fails that
route under the filter's `on-error`.

| The plugin runs | The SDK installs `eval` as | The route carries |
|-----------------|----------------------------|-------------------|
| Internal (a goroutine in the daemon) | The typed `DirectBridge` filter slot, at Stage 5 | The engine's lazy view: `Fields()` encodes the declared fields only when called, `Raw()` the raw body, `Engine()` the engine's typed view for a filter compiled with it |
| Forked (any process) | The `filter-update` batch handler | The decoded input: `Fields()` and `Raw()` answer what the message carried, `Engine()` is nil |

A filter that needs to know which session it judges declares the session
facts in its `reads` (`peer-name`, `peer-group`, `peer-address`, `local-as`,
`peer-as`, `route-server-as`, `ibgp`, `rs-client`, `llgr-advertised`, and on
export the `source-peer-*` facts), and reads them from `Fields()` like a route
field, on both transports (protocol.md, "The Route Fields of filter-update").
It never keeps its own map of peers for this.

The slot is callable only from Stage 5 until the bridge closes. A stopped,
crashed or respawning plugin is unavailable: the engine applies the filter's
`on-error` and never answers from the old plugin's state.

**The fast-path contract.** Internal, `eval` runs on the engine's goroutines,
concurrently. It MUST be non-blocking and bounded, MUST be safe for
concurrent calls, MUST NOT keep the route, or any slice it answered, past its
return, and MUST read its state from a snapshot its own goroutines swap
atomically. Data it has not resolved yet takes the filter's `on-error`; once
resolved, the plugin asks Ze to re-judge the routes, which at HEAD is
`request peer <peer> refresh <family>` (RFC 2918).

**Forked, `eval` runs beside the other callbacks too.** One worker of the SDK
calls `eval`, one route at a time, in the order Ze asked. It does not wait for
`OnEvent`, `OnStarted` or any other callback. So:

- State that `eval` shares with another callback needs a lock or a snapshot on
  both transports.
- A question can be answered before the handler of an earlier event has
  returned. Ze waits for some events: a configuration, the check of an OPEN, a
  received OPEN, and the start and end of a session. Your handler has finished
  such an event before any question that Ze sends after that wait.
- A handler can wait for Ze to send a route that `eval` judges. `eval` MUST NOT
  wait for a handler that waits for Ze.
- Sixteen questions can wait behind the one that `eval` is judging. The SDK
  drops the next one and logs a warning in the plugin's log. The connection
  stays open, and the filter's `on-error` decides those routes after 5 seconds.
- An answer that waits those 5 seconds for the connection, behind other messages of
  the plugin, is dropped in the same way, with a warning.
- `Run` returns only after `eval` has returned. A panic in `eval` ends the
  plugin.
<!-- source: pkg/plugin/sdk/sdk_filter_worker.go -- filterWorker, startFilterWorker -->
<!-- test: pkg/plugin/sdk/sdk_filter_worker_test.go -- TestFilterAnsweredWhileEventHandlerIsHeld, TestFilterWorkerKeepsQuestionOrder, TestFilterWorkerFullQueueKeepsConnection, TestFilterWorkerStopsBeforeRunReturns -->

The SDK reuses one borrowed route wrapper within a batch, only after each
evaluator call returns. Decoded input bytes and collected verdicts remain in
separate storage; concurrent batch invocations do not share the wrapper.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- answerFilterBatch -->

**The conformance harness.** Every fast-path filter's test MUST pass
`sdk.CheckFilterConformance(t, name, eval, routes)` under `-race`. It refuses
a call past `sdk.FilterCallDeadline` in any clause, a repeat call that answers differently
(state written without a snapshot), a view read after its call returned or a
kept slice whose reuse changes an answer, a fast-path verdict that differs
from the forked transport's, and concurrent calls that answer otherwise,
each report naming the filter and the clause.
The deadline covers every initial, repeat, borrowed-view, forked and concurrent
invocation. A timeout refuses the filter without waiting for that evaluator to
return. Go cannot stop the timed-out call; tests with deliberately blocked
evaluators MUST release them in cleanup.

**Building the answer.** `eval` answers one `*sdk.FilterUpdateOutput` per
route, in one of three shapes. The wire form of each change, and every
reason a route fails, is `protocol.md`, "The Sets of a filter-update answer".

| Answer | `Action` | Carries | The filter declares |
|--------|----------|---------|---------------------|
| Keep or drop the route as received | `sdk.FilterAccept`, `sdk.FilterReject` | nothing else: `Sets` beside them fails the route | its `Reads` |
| Change named fields | `sdk.FilterModify` | `Sets`, one `rpc.FilterSet` per change | each field it changes in `Sets` |
| Replace the whole UPDATE body | `sdk.FilterModify` | `Raw`, the new body, and no `Sets` | `sdk.FilterFieldRaw` in `Reads` |

A field set holds the field name, an `rpc.FilterSetAction`, and the value as
JSON in the field's shape:

```go
out := &sdk.FilterUpdateOutput{Action: sdk.FilterModify, Sets: []rpc.FilterSet{
	{Field: "local-preference", Action: rpc.FilterSetActionSet, Value: json.RawMessage(`200`)},
	{Field: "community", Action: rpc.FilterSetActionAdd, Value: json.RawMessage(`"65000:100"`)},
}}
```

The `as-path`, `prefix` and `family` fields take intents rather than values,
because Ze resolves them with state the plugin does not hold:
`rpc.FilterSetActionPrepend` with a count, `rpc.FilterSetActionRemove` with
`"private"` or `"private-peer-as"` for the AS path, with one announced prefix
as the `prefix` field reads it, or with one family name. A prepend never names
an AS number, and a prefix remove never names an offset: Ze finds each entry
in the body NLRI and in MP_REACH_NLRI. Every set of a route fails with the
route when one of them is refused, so an answer never applies half its
changes.

A `Raw` rewrite is terminal. The later filters of the chain are not called,
and the rewrite is refused when an earlier filter already set a field, since
it was built from the received body. The engine keeps the rewrite past the
call, so on the fast path it copies the bytes you answered (`ownRawRewrite`):
building the rewrite in a scratch buffer you reuse on the next call is safe.
Every other slice of the answer is the engine's from your return, as a
forked plugin's decoded answer is, and you never write into `route.Raw()`.
<!-- source: pkg/plugin/rpc/types.go -- FilterUpdateOutput, FilterSet, FilterSetAction -->
<!-- source: pkg/plugin/rpc/filter_slot.go -- FilterSlotHandler, ownRawRewrite -->

`OnFilter` is the only registration of a filter. An evaluator that reads the
route as one `sdk.FilterUpdateInput` value calls `route.Input()`, which
returns its declared fields and raw bytes, or a field-read error. It is
still an evaluator under the contract above:
its calls run concurrently, so state it keeps is guarded or snapshotted, and
it does not block.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnFilter -->
<!-- source: pkg/plugin/rpc/filter_slot.go -- Input -->
<!-- source: pkg/plugin/sdk/filter_conformance.go -- CheckFilterConformance -->

A filter can also place itself. `Registration.FilterInsertions` lists the
peers' filter lists your filter joins without the operator naming it: each
`rpc.FilterInsertion` gives the reference, `import` or `export`, a priority,
and the config path under `bgp peer` whose presence (or one of whose values)
means a peer needs it. Ze inserts it ahead of the operator's members on
exactly those peers, group inheritance included. The path must be a node the
daemon compiled. Your plugin's own YANG is not compiled yet
(`schema.md`, "What works today"), so a third-party plugin conditions on a
path one of ze's modules defines; a plugin compiled into ze conditions only on
config its own module adds. In place of the path, an insertion can carry a
`session` condition: session facts of the peer that must all hold, such as
`ibgp` `false` and `rs-client` `false` for every bilateral eBGP session; a
dynamic peer is judged when its OPEN arrives. Declare the insertions in the `Registration` you
pass to `p.Run`: that Stage 1 declaration is all ze knows of a third-party
plugin, and ze places the members before any peer starts. Name your filter by
`<name>:<filter>`, using the endpoint name from
`bus { endpoint <name> { external { run "..."; } } }`. Ze uses that name to
route requests to your plugin. An insertion marked `required` carries a `reason`: the operator cannot
name, move or deactivate that member, and a config that does is refused at
verify with your reason, naming the peer, the chain and the reference (this is
how `bgp-role` keeps the RFC 9234 Section 5 procedures out of operator reach).
The fields and refusals are in
`docs/architecture/api/process-protocol.md`, "Filter Insertion", and
`internal/test/plugins/fakefilter` (`FilterInsertions`) is a worked example:
run under another name, it inserts `<name>:judge` where a peer sets
`fakefilter { insert-copy <name>; }`, and `<name>:session-judge`, which reads
the `peer-name` session fact, on the session condition `peer-name`
`<name>-peer`.
<!-- source: pkg/plugin/rpc/types.go -- FilterInsertion, FilterInsertionSchemaPath -->
<!-- source: internal/component/bgp/config/filter_insertion.go -- requiredInsertionRefusal -->
<!-- source: internal/test/plugins/fakefilter/fakefilter.go -- FilterInsertions, sessionInsertion -->
<!-- source: internal/component/config/schema_origin.go -- CheckFilterInsertionPaths -->

### OnInteractiveOpen

Register `OnInteractiveOpen` before `Run()` to serve commands declared with
`Interactive: true` and `InteractiveOneShot: rpc.InteractiveOneShotBounded`
([protocol.md](../protocol/index.md#interactive-command-sessions)). The SDK runs open,
input, resize, signal, and close callbacks strictly in FIFO order on a
per-session worker goroutine (`interactiveSessionQueueDepth = 64`), and parents
the session context under the plugin's `runCtx`.

```go
p.OnInteractiveOpen(func(ctx context.Context, sess *sdk.InteractiveSession, req sdk.InteractiveRequest) (sdk.InteractiveLimits, error) {
    sess.OnInput(func(data []byte, eof bool) error { ... })
    sess.OnResize(func(cols, rows int) error { ... })
    sess.OnSignal(func(sig string) error { ... })
    sess.OnClose(func(reason string) error { ... })
    return sdk.InteractiveLimits{
        IdleTimeout:     60 * time.Second,
        AbsoluteTimeout: 120 * time.Second,
    }, nil
})
```

Register `sess.OnInput`, `sess.OnResize`, `sess.OnSignal`, and `sess.OnClose`
inside `OnInteractiveOpen` before returning limits.

| Type | Key fields / methods |
|------|----------------------|
| `sdk.InteractiveRequest` | `SessionID`, `Command`, `Args`, `Caller`, `Surface`, `RemoteAddress`, `Terminal` (`*sdk.InteractiveTerminal`: `Term`, `Cols`, `Rows`) |
| `sdk.InteractiveLimits` | `IdleTimeout` (`30s..24h`), `AbsoluteTimeout` (`60s..24h`) |
| `sdk.InteractiveExit` | `ExitStatus` (`*int`), `Signal` (`string`), `Reason` (`string`) |
| `sdk.InteractiveSession` | `ID()`, `Context()`, `OnInput`, `OnResize`, `OnSignal`, `OnClose`, `WriteOutput(stream, data)` (waits for each chunk's ack), `SendExit(exit)` (ordered after in-flight output), `Close()` |

For compiled-in plugins that need surface parity and `ze cli -c` discovery
before Stage 1 completes, register a static proxy from `init()` with
`pluginserver.RegisterPluginInteractiveProxy(pluginName, commandPrefix, pluginserver.InteractiveOneShotBounded)`.
Stage 1 restatement from the same plugin is idempotent.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnInteractiveOpen -->
<!-- source: pkg/plugin/sdk/sdk_types.go -- InteractiveTerminal, InteractiveRequest, InteractiveLimits, InteractiveExit, InteractiveOpenHandler -->
<!-- source: pkg/plugin/sdk/interactive.go -- InteractiveSession, InteractiveSession.ID, InteractiveSession.Context, InteractiveSession.OnInput, InteractiveSession.OnResize, InteractiveSession.OnSignal, InteractiveSession.OnClose, InteractiveSession.WriteOutput, InteractiveSession.SendExit, InteractiveSession.Close -->
<!-- source: internal/component/plugin/dispatch/interactive_plugin.go -- RegisterPluginInteractiveProxy -->

### OnBye

Called when the engine sends `bye`: when it removes the plugin while the
daemon keeps running (reason `removed`), and when it stops a subsystem process.
A daemon stop sends no `bye`. It closes the connection, `Run` returns nil, and
cleanup the plugin owes on daemon stop runs after `Run` returns
(`docs/architecture/api/process-protocol.md`, "Shutdown"). On the pipe transport,
the SDK responds OK before invoking this callback. On the bridge transport,
the callback runs and then the result is sent back through the channel.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnBye -->

```go
p.OnBye(func(reason string) error {
    // Withdraw what this plugin installed. An error keeps the plugin
    // running, and the engine keeps its dependencies for a retry.
    return cleanUp(reason)
})
```

### OnStopping

Called once when the event loop of `Run` has ended, whatever ended it, and before
`Run` joins the event handler that still runs. End the context of that handler's
engine calls here, so that the stop of the plugin does not wait for them. The
function must not wait for a handler, and the engine can already refuse calls.
Clean up what the handlers use after `Run` returned.

It covers the event handler alone. A callback that runs on a worker of its own, such
as `OnEventSettlement` or `OnSourcePolicy`, is joined before this function runs. The
SDK cancels the context it gave that callback, so use that context for its engine
calls, not one of your own.
<!-- source: pkg/plugin/sdk/sdk_async_callback.go -- asyncCallbackWorkers.stop -->
<!-- source: pkg/plugin/sdk/sdk_stopping.go -- OnStopping -->

```go
ctx, cancel := context.WithCancel(context.Background())
p.OnStopping(cancel) // the handlers call the engine with ctx
```

### OnStarted

Called after the 5-stage startup completes but before the event loop begins.
Use this callback for engine work that requires the plugin to be ready.
`OnConfigure` can call owner operations explicitly declared configure-safe,
including `RouteViewOpen` and `RouteViewDistances`. Other engine methods receive
a refusal during configure. Engine calls from `OnShareRegistry` still wait for
the callback's response, so they belong in `OnStarted`.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnStarted -->
<!-- source: internal/component/plugin/server/startup_engine_op.go -- serveConfigureEngineOp -->

For example, the VPP plugin calls its runtime’s `Start` method from
`OnStarted` after the ready acknowledgement.
<!-- source: internal/component/vpp/register.go -- runVPPEngine -->

### OnRoutingActivate

Called for routing protocol plugins that defer opening sockets, forming
adjacencies, or installing startup routes until interfaces and hub management
(AAA and SSH) are running. Registering `OnRoutingActivate` makes the Go SDK
set `defer-routing-activate: true` in Stage 1 automatically. Pair it with
`RoutingDistanceKey` in `sdk.Registration` (matching `[a-z][a-z0-9-]*`, length
1 to 64).
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- RoutingActivateHandler, OnRoutingActivate -->
<!-- source: pkg/plugin/sdk/sdk.go -- Plugin.Run -->
<!-- source: pkg/plugin/rpc/types.go -- MethodRoutingActivate, RoutingActivateInput, RoutingActivateOutput -->

```go
p.OnRoutingActivate(func(ctx context.Context) error {
    return engine.OpenSocketsAndStart(ctx)
})

err := p.Run(ctx, &sdk.Registration{
    RoutingDistanceKey: "my-igp",
})
```

During boot and reload auto-load, the engine calls `OnRoutingActivate` in
ascending configured `rib distance` order with a one-second start-to-start
stagger across distinct protocols. On a crash restart after initial boot
activation has started, the engine calls `OnRoutingActivate` with zero stagger,
once the new process may send routes and commands. The handler can install its
routes from this callback. Returning a non-nil error refuses activation
unconditionally and aborts startup, rolls back the live reload, or fails the
restart and leaves the plugin stopped.
<!-- source: internal/component/plugin/server/routing_activate.go -- activateBootRoutingPlugins, activateRoutingNames -->
<!-- source: internal/component/plugin/server/restart.go -- admitPeerDeclarationReplacement, activateReplacementRouting -->

### NLRI Handlers

Plugins that handle address families register encode/decode handlers.

The decode handler takes two flags. `addPath` states whether each
NLRI in `hex` carries a 4-octet Path Identifier ahead of it. RFC 7911 Section 3
adds that field once the two speakers negotiate ADD-PATH for the family, and the
octets do not announce it. A handler that ignores the flag reads the Path
Identifier as the first bytes of the NLRI. `withdraw` selects withdrawal
semantics for MP_UNREACH. Pass both flags to the decoder.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnEncodeNLRI, OnDecodeNLRI, DecodeNLRIHandler -->

```go
// Encode NLRI from text arguments to hex
p.OnEncodeNLRI(func(family string, args []string) (string, error) {
    // args: component keywords (e.g., ["destination-ipv4", "10.0.0.0/24"])
    hex, err := encodeFlowSpec(family, args)
    return hex, err
})

// Decode NLRI from hex to data structure (SDK marshals once)
p.OnDecodeNLRI(func(family string, hex string, addPath, withdraw bool) (any, error) {
    result, err := decodeFlowSpec(family, hex, addPath, withdraw)
    return result, err
})
```

The SDK has no capability decode handler. A plugin decodes a capability only
for `ze bgp decode --plugin`, through its `--decode` line mode
(`docs/plugin-development/protocol.md`, "Runtime Callbacks (Engine to Plugin)").

## Pre-Run Configuration

These methods configure the plugin before calling `Run()`:

### Declaring event subscriptions

List the messages the plugin accepts in its Stage 1 `sdk.Registration`.
Each `Receives` entry names a message and can restrict senders and tags. The
server activates these subscriptions at ready, before peers start.

```go
reg.Receives = []sdk.MessageReceiveDecl{
    {Message: "bgp:update"},
    {Message: "bgp:state"},
}
```

Use `p.SetEventFormat`, `p.SetEncoding` and `p.SetEnvelope` before `Run()`
to configure how the process receives those events.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- SetEventFormat, SetEncoding, SetEnvelope -->
<!-- source: internal/component/plugin/server/bus_catalog.go -- registerReceiveDeclarations -->

### SetEncoding

Sets the event encoding preference (`"json"` or `"text"`). Text encoding uses
space-delimited output parseable by `strings.Fields` instead of nested JSON.
Call it before `Run()`.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- SetEncoding -->

```go
p.SetEncoding("text")
```

### DeclareCapabilitiesFrom

Registers the extractor that computes the plugin's capability declaration from
the config sections it receives. It is the only way a plugin declares
capabilities, and it must be called before `Run()`. A plugin whose set does not
come from config registers an extractor that ignores the sections.
<!-- source: pkg/plugin/sdk/capability_declaration.go -- DeclareCapabilitiesFrom, composeCapabilityVerify, CandidateCapabilities -->

`Run` calls the extractor on the Stage 2 configuration and sends its
capabilities at Stage 3. A runtime `configure` redelivery reaches
`OnConfigure` and never the extractor.

At config-verify the plugin's own `OnConfigVerify` handler answers first. When
it accepts, the SDK runs the extractor on the candidate sections and the answer
carries the whole candidate declaration (`capabilities` in the config-verify
answer). The engine installs it when the reload applies, so a peer the reload
adds sends its OPEN with its capabilities, and a running session whose
capability changed restarts when its peer advertised that code. A reload that
does not commit puts the previous declaration back. `sdk.CandidateCapabilities`
returns the declaration the answer carries, for a plugin's own tests.

```go
p.DeclareCapabilitiesFrom(func(sections []sdk.ConfigSection) (sdk.CapabilityDeclaration, error) {
    return sdk.CapabilityDeclaration{
        Capabilities: []sdk.CapabilityDecl{
            {Code: 64, Encoding: "hex", Payload: "0078", Peers: []string{"peer1"}},
        },
    }, nil
})
```

A plugin that reads the `bgp` root wraps its per-section extraction with
`configjson.BGPCapabilityExtractor`, which runs it on each `bgp` section and
refuses a section whose data is not JSON.

## Engine Methods (Plugin to Engine)

These methods are available at runtime (after startup) to call the engine:
<!-- source: pkg/plugin/sdk/sdk_engine.go -- all methods -->

### TryEngineNative

An owner with a native engine adapter can call
`TryEngineNative(ctx, method, input)` to exchange self-contained Go values without
JSON conversion. The result is `(value, handled, error)`. Only `handled == false`
with no error permits the caller's public RPC form, using that method's normal
wire input. The SDK does not construct or send this fallback. Native dispatch
requires an internal, activated bridge; startup and external callers use public
RPC. Once activated, a stopped or failed bridge returns an error. Owners MUST
validate native inputs, including typed nils, and use the same evaluator as their
required public handler. Inputs and results MUST NOT retain borrowed engine state.
<!-- source: pkg/plugin/sdk/sdk_native.go -- TryEngineNative, engineBridgeActive -->
<!-- source: internal/component/plugin/server/register_engine_op.go -- EngineOperation -->

### RouteViewOpen, RouteViewRead and routing-view acknowledgments

The six `RouteView*` methods use the ordinary engine RPC path: socket transport
for external plugins and DirectBridge after activation for internal plugins.
Each accepts its matching `rpc.RouteView*Input` and returns the corresponding
output plus an error. They decode replies and refuse missing, null, malformed or
oversized results; they do not maintain a projection or run a background reader.
<!-- source: pkg/plugin/sdk/sdk_route_view.go -- RouteViewOpen, RouteViewRead, RouteViewCandidates, RouteViewDistances, RouteViewPublish, RouteViewClose, routeViewResult -->

`RouteViewOpen` and `RouteViewDistances` may be called from `OnConfigure` during
Stage 2. Reads, candidate scans, forwarding publication and close require the
runtime stage. The caller owns snapshot application, reset handling and ordered
publication retries. It MUST pass the session returned by `RouteViewOpen`, retain
an unacknowledged operation and complete the initial snapshot before forwarding.
The [routing-view protocol](../protocol/index.md#system-routing-views) defines the value
metadata, bounds and acknowledgment contract.
<!-- source: internal/component/sysrib/register_route_view.go -- init -->
<!-- source: internal/component/sysrib/register_route_view_policy.go -- init -->
<!-- source: internal/component/sysrib/register_route_view_output.go -- init -->

### UpdateRoute

Injects a route update to matching peers.

```go
peers, routes, err := p.UpdateRoute(ctx, "192.168.1.1", "update text next-hop 10.0.0.1 nlri add 10.0.1.0/24")
```

### DispatchCommand

Dispatches a command through the engine's command dispatcher (inter-plugin communication).

```go
status, data, err := p.DispatchCommand(ctx, "rib adjacent inbound show")
```

Send the line an operator types, pipe chain included:
`show rib bgp | received | first 3 | count`. The engine hands the command the
operations it declares and runs the rest of the chain over the answer, the
same as on every other surface. A selection word typed as an argument
(`show rib bgp received`) is refused, with the pipe form as the fix. A pipe
inside double quotes is an ordinary argument value.
<!-- source: internal/component/plugin/dispatch/command.go -- Dispatcher.Dispatch -->
<!-- source: internal/test/fixture/plugin_fixture_16.go -- plugin16PipeFirstLast -->

A command that completed and stated a warning answers status `warning`. The
warning text, one line per entry, comes with `DispatchCommandResult`:

```go
result, err := p.DispatchCommandResult(ctx, "show config dump")
for _, line := range result.Warnings {
    slog.Warn("dispatched command warned", "line", line)
}
```

Every plugin receives those lines, whatever protocol version it declared: the
engine writes them in the `wrn` terminator to each plugin
(`docs/architecture/api/ipc_protocol.md`, "Answer Protocol").
<!-- source: pkg/plugin/sdk/sdk_engine.go -- DispatchCommandResult, DispatchResult -->

A partial or failed record answer also retains its data and warning lines in
the result, together with a Go error. `result.RecordAnswer` holds the original
produced and refused counts when a completed terminator is available. An
interrupted answer has no completed metadata; its result still retains the
progress already read.
<!-- source: pkg/plugin/sdk/sdk_engine.go -- answerValue, dispatchCommandResult -->
<!-- source: internal/component/plugin/dispatch.go -- WriteAnswer, answerWarnings -->

### EmitEvent

Pushes an event into the engine's delivery pipeline for plugin-to-plugin communication.

```go
delivered, err := p.EmitEvent(ctx, "bgp", "rpki", "received", "192.168.1.1", eventJSON)
```

The message MUST be declared in the Stage 1 `Sends`; the bus refuses an
undeclared emit. Engine subscribers run before `EmitEvent` returns, so a nil
error means they acted; `delivered` counts only the plugin processes the event
was queued for.

A filter plugin whose export filter definitions can change in its own config
emits `bgp:filter-definition-changed` in two phases, naming each changed filter
as `<plugin>:<filter>`:

1. Inside `OnConfigApply` (`phase: "apply"`) and `OnConfigRollback` (`phase:
   "rollback"`), install or restore the definition first, then emit a
   watermark-only notice before you return. The reactor advances matching
   peers' export watermarks and sends no UPDATEs during an uncommitted
   transaction:

```go
_, err := p.EmitEvent(ctx, "bgp", "filter-definition-changed", "", "",
	`{"refs":["my-filter:EXPORT"],"phase":"apply"}`)
```

2. Inside `OnConfigCommitted`, after the transaction commits (and never on
   rollback), emit `phase: "commit"`. The reactor then reconciles previously
   advertised routes on matching established peers asynchronously. Include
   optional `"peers"` (peer IP addresses or names) or `"groups"` (dynamic group
   names) arrays when the edit affects only specific peers or groups:

```go
_, err := p.EmitEvent(ctx, "bgp", "filter-definition-changed", "", "",
	`{"refs":["my-filter:EXPORT"],"phase":"commit","peers":["192.0.2.2"]}`)
```

A bare `{"refs":["my-filter:EXPORT"]}` notice with no `"phase"` triggers both
watermark advancement and export reconciliation at once. Emit bare notices only
outside tentative `OnConfigApply` (for example after commit or on an
out-of-band update). Never emit a bare notice from tentative apply, where a
rollback can discard the candidate. If an apply emit fails, restore the old
definition, emit `"phase":"rollback"` for those refs, clear any pending commit
notice, and return the error (`docs/architecture/api/process-protocol.md`,
"Export filter definition change"). In-tree filters wire this lifecycle through
`filterapi.DefinitionPublisher` and `filterapi.DefinitionTx`. A plugin that
never emits leaves advertised routes judged by its old definition until their
source sends them again.
<!-- source: internal/component/bgp/filterapi/definition_notice.go -- DefinitionPublisher.Publish, DefinitionPublisher.Committed, DefinitionTx -->
<!-- source: internal/core/bgp/events/events.go -- FilterDefinitionChanged, FilterDefinitionPhaseApply, FilterDefinitionPhaseRollback, FilterDefinitionPhaseCommit -->
<!-- source: internal/component/bgp/reactor/reactor_filter_events.go -- onFilterDefinitionChanged -->

### UnsubscribeEvents

`p.UnsubscribeEvents(ctx)` clears the process’s active subscriptions. Declare
the initial subscriptions in the registration’s `Receives` field.
<!-- source: pkg/plugin/sdk/sdk_engine.go -- UnsubscribeEvents -->
<!-- source: internal/component/plugin/server/dispatch_registry.go -- opUnsubscribeEvents -->

### DecodeNLRI / EncodeNLRI

Request NLRI encoding/decoding from the engine via the plugin registry.

```go
hex, err := p.EncodeNLRI(ctx, "ipv4/flow", []string{"destination-ipv4", "10.0.0.0/24"})
if err != nil {
    return err
}
decoded, err := p.DecodeNLRI(ctx, "ipv4/flow", hex, false, false)
```
<!-- source: pkg/plugin/sdk/sdk_engine.go -- EncodeNLRI, DecodeNLRI -->

### DecodeMPReach / DecodeMPUnreach

Request MP_REACH_NLRI or MP_UNREACH_NLRI decoding from the engine.

```go
out, err := p.DecodeMPReach(ctx, hexAttrValue, false)
// out.Family, out.NextHop, out.NLRI

out, err := p.DecodeMPUnreach(ctx, hexAttrValue, false)
// out.Family, out.NLRI
```

### DecodeUpdate

Request full UPDATE message decoding from the engine.

```go
json, err := p.DecodeUpdate(ctx, hexUpdateBody, false)
```

### OwnedBridgesReplace / OwnedLinkCreate / OwnedLinkRemove / FirewallTablesReplace

Manage plugin-owned network bridges, veth links into a target network
namespace, and contributed firewall tables through engine operations that work
identically for internal and forked in-tree plugins:

| SDK Method | Wire Method | Purpose |
|------------|-------------|---------|
| `OwnedBridgesReplace` | `ze-iface:owned-bridges-replace` | Replaces the caller's complete set of owned bridges (reconciled before return) |
| `OwnedLinkCreate` | `ze-iface:owned-link-create` | Creates one veth pair from an owned bridge into a target PID/namespace inode and returns its host-end name |
| `OwnedLinkRemove` | `ze-iface:owned-link-remove` | Removes every link recorded under one caller key |
| `FirewallTablesReplace` | `ze-firewall:tables-replace` | Replaces the caller's complete set of contributed firewall tables (empty withdraws all) |

Each call is authenticated to the calling plugin's compiled registration
identity. Before calling them, the plugin's `init()` must grant its device-name
prefixes with `iface.MustGrantOwnedDeviceNames` (for the bridge and link
methods) and reserve its `ze_`-prefixed table names with
`firewall.MustReserveTableNames` (for `FirewallTablesReplace`). Foreign
external programs hold no grant or reservation and are refused. See
[Owned interface devices and firewall table contribution](https://github.com/ze-software/ze/blob/main/docs/architecture/api/process-protocol.md#owned-interface-devices-and-firewall-table-contribution)
for request/response types, rollback semantics, and process-exit cleanup.
<!-- source: pkg/plugin/sdk/sdk_owned_devices.go -- OwnedBridgesReplace, OwnedLinkCreate, OwnedLinkRemove -->
<!-- source: pkg/plugin/sdk/sdk_firewall_tables.go -- FirewallTablesReplace -->
<!-- source: pkg/plugin/rpc/owned_devices.go -- MethodOwnedBridgesReplace, MethodOwnedLinkCreate, MethodOwnedLinkRemove -->
<!-- source: pkg/plugin/rpc/firewall_tables.go -- MethodFirewallTablesReplace -->
<!-- source: internal/component/iface/device_owner.go -- MustGrantOwnedDeviceNames -->
<!-- source: internal/component/firewall/reservation.go -- MustReserveTableNames -->

## Error Handling

Return clear, actionable errors:

```go
// Good: tells user what's wrong and how to fix
return fmt.Errorf("hold-time must be at least %d seconds, got %d",
    minHoldTime, cfg.HoldTime)

// Bad: cryptic
return fmt.Errorf("validation failed")
```

**Config verify/apply responses** use structured status:
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnConfigVerify, OnConfigApply, marshalStatusOK, marshalStatusError -->

| Situation | Response |
|-----------|----------|
| Handler returns nil | `{"status":"ok"}` |
| Handler returns error | `{"status":"error","error":"reason"}` |
| Neither `OnConfigApply` nor `DeclareAppliesNothing` registered | `{"status":"error","error":"plugin <name> cannot apply a change to <roots> while ze runs: ..."}` at config-verify and at config-apply |

**Unknown methods** are rejected with an error response:
<!-- source: pkg/plugin/sdk/sdk_dispatch.go -- eventLoop, bridgeEventLoop -->

```
#5 error {"code":"no-handler","message":"unknown method: ze-plugin-callback:foo"}
```
