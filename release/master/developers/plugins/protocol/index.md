# Plugin Protocol

Ze plugins communicate with the engine via newline-framed YANG RPCs over a single
bidirectional connection. Internal plugins use `net.Pipe()` for startup; external
plugins connect back via TLS.
<!-- source: pkg/plugin/sdk/sdk.go -- NewWithConn, NewFromTLSEnv -->

All messages use newline-delimited framing with the wire format `#<id> <verb> [<json>]\n`.
<!-- source: pkg/plugin/rpc/conn.go -- Conn doc comment -->

## Wire Format

Every message is a single newline-terminated line:

| Message type | Format |
|-------------|--------|
| Request | `#<id> <method> [<json-params>]\n` |
| Success response | `#<id> ok [<json-result>]\n` |
| Error response | `#<id> error [<json-error>]\n` |
| Record answer | `#<id> <kind> <positional fields>\n`: a head, one line for each record, and a terminator |

<!-- source: pkg/plugin/rpc/message.go -- AppendRequest, AppendResult, AppendError -->

The record answer applies to three methods. It replaces the single success line
with a head, zero or more records, and a terminator. Every other method keeps
the three forms above.

An answer line carries no verb and no key name. The field after the id is a
three-byte word saying what the line IS:

| Word | The line is |
|------|-------------|
| `top` | the head, which opens the answer |
| `row` | one record the command produced |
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
of characters.** A text of zero bytes is written `0:`, so a line's field count
never varies:

```
#43 top doc 0: 0:
|   |   |   |  |
|   |   |   |  +----- column names, 0 BYTES, so the records are not positional
|   |   |   +-------- envelope name, 0 BYTES, so the document carries its own
|   |   +------------ item type doc: the whole answer is one document
|   +---------------- kind top: the head, always the first line
+-------------------- correlation id 43, echoed from the request

#43 row 26:{"running":true,"peers":1}
|   |   |  |
|   |   |  +----- those 26 bytes, the handler's value byte for byte
|   |   +-------- 26, the payload's BYTE count, then its colon
|   +------------ kind row: one record the command produced
+---------------- correlation id 43

#43 end 1 0 0:
|   |   | | |
|   |   | | +----- message, 0 BYTES, so the command stated none
|   |   | +------- 0 rows rejected
|   |   +--------- 1 record produced
|   +------------- kind end: the terminator, always the last line
+----------------- correlation id 43
```

Neither the head nor the terminator states an outcome. The verdict is DERIVED
from what the terminator carries:

| The terminator | Verdict |
|----------------|---------|
| no rejected row and no message | `done` |
| `wrn`, no rejected row and no message | `warning` |
| records and rejected rows, no message | `partial` |
| a message over no record | `error` |
| a message over records | `aborted` |
| no terminator at all | `truncated` |

When the engine cannot build the answer to a `dispatch-command`, for example
because the command's payload is not a JSON object or array, it still writes a
head and a terminator whose message names the reason. Your plugin reads
`error` with that message rather than waiting for its timeout.

[ipc_protocol.md](https://github.com/ze-software/ze/blob/main/docs/architecture/api/ipc_protocol.md), "Answer Protocol",
carries the same grammar with the buffering threshold and the failure cases
beside it.
<!-- source: pkg/plugin/rpc/message.go -- AppendAnswerHead, AppendAnswerTerminator -->

| Method | The plugin | The engine |
|--------|-----------|-----------|
| `dispatch-command` | reads the answer | writes it |
| `dispatch-command-args` | reads the answer | writes it |
| `execute-command` | writes the answer | reads it |

One encoding covers both columns, on every connection. Nothing is declared and
nothing is negotiated, so a plugin author sets no field and reaches no option.
<!-- source: pkg/plugin/rpc/types.go -- DeclareCapabilitiesInput -->
<!-- source: pkg/plugin/rpc/answer_write.go -- WriteRecordAnswer, WriteDocumentAnswer -->

A plugin READS an engine answer in one of two ways, and both read the same
frame. `Plugin.DispatchCommandAnswer` yields each row as it arrives, which is
what bounds the memory of a walk over a large table. `Plugin.DispatchCommand`
and `Plugin.DispatchCommandArgs` collapse the same answer into the one document
a caller that wants the whole payload reads.
<!-- source: pkg/plugin/sdk/sdk_engine.go -- Plugin.DispatchCommandAnswer, Plugin.DispatchCommand, dispatchCommandValue -->

A plugin WRITES its own answer to `execute-command`, and the frame is the same
whatever the payload is. A handler that returns a `plugin.Records` writes one
line for each row of the walk. A handler that returns a built value writes that
value as the one record of a `doc` answer, byte for byte.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- executeCommandAnswer -->
<!-- source: pkg/plugin/records.go -- Records, Records.WriteAnswer -->

- `<id>` is a monotonically increasing uint64 correlation ID
- `<method>` uses YANG-style `<module>:<rpc-name>` naming (e.g., `ze-plugin-engine:declare-registration`)
- JSON payloads are optional (omitted when empty or null)
- Responses use `ok` or `error` as the verb; requests use the method name

**Routing:** `MuxConn` multiplexes a single connection for concurrent RPCs. A background
reader goroutine routes incoming lines by verb: `ok`/`error` responses go to the waiting
`CallRPC` caller by `#<id>`, while method-name requests go to the `Requests()` channel.
<!-- source: pkg/plugin/rpc/mux.go -- MuxConn, readLoop -->

**Examples:**

```
# Plugin sends declare-registration (Stage 1)
#1 ze-plugin-engine:declare-registration {"protocol-version":1,"families":[{"name":"ipv4/flow","mode":"both","afi":1,"safi":133}]}

# Engine answers the protocol version both sides speak
#1 ok {"protocol-version":1,"plugin-name":"flow-export"}

# Engine sends configure to plugin (Stage 2)
#1 ze-plugin-callback:configure {"sections":[{"root":"bgp","data":"{...}"}]}

# Plugin responds OK
#1 ok

# Engine sends event at runtime
#42 ze-plugin-callback:deliver-event {"event":"{\"type\":\"state\",...}"}

# Plugin responds OK
#42 ok

# Error response with payload
#5 error {"code":"error","message":"unknown family: ipv4/unknown"}
```

## Protocol Stages

The SDK handles the 5-stage startup protocol automatically via `Plugin.Run()`.
<!-- source: pkg/plugin/sdk/sdk.go -- Run -->

### Stage 1: Registration (Plugin to Engine)

Plugin sends `ze-plugin-engine:declare-registration` with a `DeclareRegistrationInput`:
<!-- source: pkg/plugin/rpc/types.go -- DeclareRegistrationInput -->

| Field | Type | Description |
|-------|------|-------------|
| `protocol-version` | `int` | REQUIRED. The highest plugin protocol version the plugin speaks (this engine speaks `1`) |
| `exit-confirms-cleanup` | `bool` | Declare only when exit zero confirms release of this original engine's native resources. The daemon reserves protected warning capacity at accepted Stage 1, before `OnStarted`. |
| `families` | `[]FamilyDecl` | Address families the plugin handles (name, mode, AFI, and SAFI) |
| `commands` | `[]CommandDecl` | Commands the plugin provides |
| `dependencies` | `[]string` | Plugin names that must also be loaded |
| `optional-dependencies` | `[]string` | Plugins this one starts after when both run. It loads nothing |
| `start-after` | `[]string` | Plugins this one starts after when both run, as an ordering edge alone. It loads nothing |
| `wants-config` | `[]string` | Config roots the plugin wants to receive. `network/instance/*/<block>` asks for that block in each network instance |
| `config-operations` | `[]ConfigOperationDecl` | Config operation callbacks the plugin supports, and the operation labels it emits for each root. The labels are the plugin's own: the engine keeps no list of them |
| `config-completion` | `bool` | Whether the plugin answers `config-complete`, the acknowledged cleanup after a whole reload was published or restored. The Go SDK sets it from `OnConfigComplete` |
| `source-policy-owner` | `bool` | Whether the plugin retains source state, declared apart from `source-policy` |
| `source-policy` | `bool` | Whether the plugin answers the acknowledged source-policy lifecycle callbacks |
| `origin-intake` | `bool` | Declares the scoped-origin mutation callback and joined cancellation. The SDK derives this flag from `OnOriginIntake`. |
| `current-selection` | `bool` | Whether the plugin answers the desired-selection snapshot callback |
| `current-export-offer` | `bool` | Whether the plugin answers `ze-plugin-callback:current-export-offer` on its original connection for renewed export authority after a cut gap. The Go SDK sets it from `OnCurrentExportOffer`; it grants no peer send permission |
| `origin-admission-lookup` | `bool` | Whether the plugin answers read-only original accepted-record lookup |
| `event-settlement` | `bool` | Whether the plugin acknowledges when its asynchronous work on an event is complete |
| `verify-budget` | `int` | Estimated verify time in seconds (`0` means trivial) |
| `apply-budget` | `int` | Estimated apply time in seconds (`0` means trivial) |
| `schemas` | `[]SchemaDecl` | The YANG modules the plugin brings, one entry for each module: a config module, a `-cmd` command module, an `-api` rpc module. Ze joins an external plugin's modules when it starts (`schema.md`) |
| `wants-validate-open` | `bool` | Whether plugin wants OPEN validation callbacks |
| `cache-consumer` | `bool` | Whether plugin consumes cached events |
| `cache-consumer-unordered` | `bool` | Whether unordered cache delivery is acceptable |
| `filters` | `[]FilterDecl` | Named route filters the plugin provides: each a `name` or a `name-pattern`, and the route fields it `reads` (`raw` for the UPDATE body) and `sets`, and whether an export filter also runs on two extra occasions, `readvertise` and `judges-final` ("Filter Run Occasions"); Stage 1 and config load judge them (`docs/architecture/api/process-protocol.md`, "Filter Declaration") |
| `filter-insertions` | `[]FilterInsertion` | Members the plugin asks the config loader to insert into a peer's filter list where the peer's config needs them (`docs/architecture/api/process-protocol.md`, "Filter Insertion") |
| `doctor-checks` | `[]DoctorCheckDecl` | Doctor checks the plugin provides, each with a `phase`: `pre-config`, `missing-config`, `parsed-config`, `post-config`, or `runtime`. Declare `runtime` (`sdk.DoctorPhaseRuntime`) for a check that reads your plugin's live state: only `show doctor` on the running daemon runs it, never a local `ze doctor` process, which holds no live state. A `runtime` check only reads; it changes nothing |
| `resolver-caches` | `[]string` | Resolver caches the plugin holds clients for: `peeringdb`, `irr`, `cymru`. Set by `OnResolverCacheClear`; any other name is refused |
| `enrichers` | `[]EnricherDecl` | Show enrichers the plugin provides |
| `pipes` | `[]PipeDecl` | CLI pipe aliases the plugin names for its own commands, and the pipe operations its handler runs |
| `protocol-providers` | `[]ProtocolProviderDecl` | The protocols the plugin answers on a command another owner opened to providers (`show rib`): each names the `command`, the `protocol` (a name ze registered), the `hidden-command` a selecting line is forwarded to (a command of this message whose node carries `ze:hidden`), and the `keys`, `views`, `families` and `redirect` it adds. At most 16 providers, 16 keys, 32 views, 16 families and 16 redirect entries each; a view description is one line of at most 256 bytes; each `why` 1 to 512 bytes with no control character. A view argument a pipe operation does not state, a protocol, kind, redirect key or family ze does not know, or a hidden command this message does not declare or does not hide, fails Stage 1 (the `protocol-providers` check); a second provider of one command and protocol, or a name the command already holds, fails it when ze registers the provider. Ze removes the providers when the plugin stops. An operator line that selects the protocol is forwarded to the hidden command (`docs/plugin-development/commands.md`, "Declaring a provider from an external plugin") |
| `claims` | `[]string` | Exclusive runtime roles the plugin takes over |
| `participant-nodes` | `[]ParticipantNodeDecl` | YANG schema nodes whose configured entries are participants of this plugin's kind on the message bus (empty means `/bus/endpoint/<name>`) |
| `sends` | `[]MessageSendDecl` | Bus messages (`<namespace>:<name>` or `cli:<prefix>`) this participant may send, with tags and default destinations |
| `receives` | `[]MessageReceiveDecl` | Bus messages (`<namespace>:<name>`) this participant is willing to receive, with default senders and registered tag filters |
| `dissemination` | `[]DisseminationDecl` | Peer-output roles and the explicit source/destination grants each needs; declaring a role grants no permission |
| `failure-policy` | `string` | What ze does when this plugin fails: `restart`, `ignore` or `fatal`. Omitting it means `ignore` |
| `drain-budget` | `int` | The longest time, in seconds, the plugin's drain handler takes to answer the stop drain. The engine stops waiting for this plugin's answer at that budget, counted from the start of the drain, or at the daemon's drain deadline when that is earlier; the drain request's `deadline` carries the moment that applies. Declared only with `drain-handler`; a budget above the ceiling `rpc.DrainCeilingSeconds`, or one with no handler, fails Stage 1 |
| `drain-handler` | `bool` | Whether the plugin answers the stop drain. The Go SDK sets it from `OnDrain` |
| `started-handler` | `bool` | You initialize local resources after ready; answer runtime-ready only after that initialization succeeds. The Go SDK derives it from OnStarted |
| `signals-session-ready` | `bool` | Your routes belong to a peer's initial routing update, and you report `plugin session ready` once they are out ("The session-ready report") |
| `fences-live-forwards` | `bool` | Hold live changes and Ze's automatic End-of-RIB behind your initial replay until the session-ready report, or until Ze stops waiting for you ("The session-ready report"); requires `signals-session-ready` |
| `routing-distance-key` | `string` | Optional `rib distance` key for routing protocol apply ordering (lowercase identifier `[a-z][a-z0-9-]*`, length 1 to 64). Stage 1 refuses malformed or unknown keys fail-closed against the linked `rib distance` YANG schema |
| `defer-routing-activate` | `bool` | Wait for `ze-plugin-callback:routing-activate` until the engine opens this protocol's slot for sockets or sessions. Requires `routing-distance-key` (or a compiled `RoutingDistance` declaration). The Go SDK sets it automatically when `OnRoutingActivate` is registered |

Stage 1 validation (`validateRoutingDistanceDecl`) refuses malformed or unknown
`routing-distance-key` values against the linked `rib distance` schema, and
refuses `defer-routing-activate: true` when no routing distance key is declared.
<!-- source: internal/core/ipc/yang/ze-plugin-engine.yang -- rpc declare-registration -->
<!-- source: internal/component/plugin/stage1/stage1_validators.go -- ValidateRoutingDistanceDecl -->
<!-- source: internal/component/plugin/stage1/stage1_providers.go -- ValidateProtocolProviderDecls, ProtocolProviderFromDecl -->

**Ze reads every key of a declaration, and refuses one it does not know.** A
key ze skipped would start your plugin without what the key declares, so a key
outside the tables of this section, at the top of the declaration or inside
any entry the tables define, fails Stage 1 with an error that names your
plugin and this section. The daemon, `show plugin declarations` and the
conformance check read a declaration the same way. A declaration that carries
no `protocol-version` gets the version refusal instead, the one that names its
real problem ("The protocol version", below).

**Replay settlement and `current-export-offer` negotiate in opposite directions.**
In its Stage 1 answer (`DeclareRegistrationOutput`), a host whose `update-route`
operation serves typed `replay-result` settlement includes optional
`"replay-result-version": 1`. Older hosts and non-engine hub hosts omit it
(zero), which `sdk.Plugin.SupportsReplayResult()` reports as false so a plugin
never sends extended replay controls to a host that cannot settle them; older
plugins that do not read `replay-result-version` ignore the extra JSON member
and keep working unchanged. In the plugin-to-engine direction, a role exporter
declares `"current-export-offer": true` only when it registers
`OnCurrentExportOffer`; an older strict host refuses the unknown declaration
key at Stage 1 instead of starting the exporter without the callback, while
plugins that omit `current-export-offer` work unchanged on both old and new
hosts.
<!-- source: pkg/plugin/rpc/declaration.go -- DecodeDeclaration, ReplayResultVersionV1, DeclareRegistrationOutput -->
<!-- source: pkg/plugin/sdk/sdk_identity.go -- ReplayResultVersion, SupportsReplayResult -->
<!-- source: internal/component/plugin/server/startup_driver.go -- runStartupHandshake -->
<!-- source: internal/component/plugin/stage1/early_stage1.go -- readEarlyDeclaration -->

**The failure policy is what your plugin asks ze to do when your plugin fails.**
It is voluntary, and a plugin that omits it is carried on without. A value that
is none of the three fails the whole registration, so ze never guesses.

| You declare | ze does | May ze start your plugin again? |
|-------------|---------|---------------------------------|
| `restart` | starts the plugin again, bounded at 5 in 60 seconds and 20 in the life of the daemon | Yes |
| `ignore` | logs it and carries on without the plugin | No |
| `fatal` | stops ze, which exits 1 | No |

`fatal` is open to any plugin, whether ze ships it or you wrote it (owner
directive, 2026-09-06). An operator who configures your plugin accepts its
terms.

Declaring anything other than `restart` also says your plugin must NOT be
started again. An operator whose `bus { endpoint <name> { external { ... } } }` block writes
`respawn true` for such a plugin gets a daemon that refuses to start, with an
error naming your plugin and the policy it declared. Declare `restart` when
your plugin can come back from a crash, which usually means its state lives
outside the process.

**The session-ready report says your share of a peer's initial routing update
is out.** It is voluntary. Declare `signals-session-ready` only when your
plugin pushes routes into a peer from that peer's peer-up event. A plugin that
pushes on its own schedule leaves it false and owes no report.

A peer counts your plugin only when three facts hold: its compiled bus filter
admits `bgp:update` or `bgp:raw` from your endpoint toward the peer, you
declared `signals-session-ready`, and your endpoint receives `bgp:state` from
the peer, so you see the peer-up event. Once your routes for that session are
sent, dispatch:

```
request peer <address> plugin session ready session <initial-replay>
```

`<initial-replay>` is the token from that peer-up event's `initial-replay`
field (`docs/architecture/api/json-format.md`). Send one report per peer-up,
even when you had nothing to send.

What the report does:

| Situation | What ze does |
|-----------|--------------|
| You report | ze credits the report to your process for that session, once. A second report is not credited again |
| You report with a token from an older session, or for a session that is going down | ze refuses it with an error naming the problem |
| You report for a peer ze does not have | ze credits it to nothing and logs a WARN naming the peer |
| You never report, and you declare no fence | Ze sends its End-of-RIB marker without waiting for you, and holds nothing |
| You never report, and you declare the fence | The End-of-RIB marker and live changes to that peer wait. Ze gives up when no first route was written or decided against for 150 seconds, or at once when your process exits, and logs a warning that names you |

To hold live forwarded changes and the End-of-RIB marker behind your initial replay,
also declare
`fences-live-forwards: true`. Stage 1 refuses that flag without
`signals-session-ready: true`. Send the captured session-ready report after
replay is out; it releases the hold for that session. Without the fence opt-in, your existing non-fencing behavior
remains. Neither flag grants an attachment, a receive subscription or send
permission. Removal or replacement ends the old process's declaration.
<!-- source: internal/component/plugin/stage1/stage1_validators.go -- ValidateReplayFenceDeclaration -->
<!-- source: internal/component/plugin/server/replay_fence.go -- declaresReplayFence -->
Ze uses your current authenticated Stage-1 flags even when your process name
also names a compiled plugin. Forked in-tree programs declare the flags too.
Only an Internal runner can use its compiled defaults.
<!-- source: internal/component/plugin/server/replay_fence.go -- sessionReplayDeclarations -->
<!-- source: internal/component/plugin/registry/registry.go -- SignalsSessionReady, FencesLiveForwards -->
<!-- source: pkg/plugin/rpc/types.go -- DeclareRegistrationInput.SignalsSessionReady -->
<!-- source: internal/component/bgp/reactor/peer.go -- Peer.SignalAPIReady, Peer.creditAPIReadyContext -->
<!-- source: internal/component/bgp/reactor/peer_run.go -- Peer.initialUpdateReporters, Peer.replayFenceOwners -->
<!-- source: internal/component/plugin/registry/registry.go -- registry.FencesLiveForwards -->



Each `CommandDecl` has these fields:
<!-- source: pkg/plugin/rpc/types.go -- CommandDecl, CommandFailureDecl, CommandTimeoutCeilingSeconds -->
<!-- source: internal/component/plugin/stage1/stage1_validators.go -- ValidateShapeDecls, ValidateFailureDecls, ValidateTimeoutDecls -->
<!-- source: internal/component/plugin/server/startup.go -- registerPluginShapes, registerPluginFailures -->

| Field | Type | Description |
|-------|------|-------------|
| `name` | `string` | Command path the plugin serves |
| `completable` | `bool` | Whether the command supports tab completion |
| `instance` | `bool` | Whether the command answers in a network instance. Ze then sends `instance` and `instance-table` in `execute-command` for a line that names one, and refuses the line when this is absent ([commands.md](../commands/index.md#answering-for-one-network-instance)) |
| `shape` | `string` | What the answer holds: `doc`, `map`, `tab` or `blob` |
| `columns` | `[]string` | The answer's keys, in the order a person reads them. Needs a `shape` that has rows. Maximum 64 |
| `address-fields` | `[]string` | The keys whose value holds an IP address or a prefix. Needs a `shape`. Maximum 16 |
| `failures` | `[]CommandFailureDecl` | Optional operational failure modes (`omitempty`). Each entry carries required `message`, optional `why` (`omitempty`), and required `fix` (the exact command or action alone, without a leading `fix: ` prefix). Maximum 64 entries per command, 1 to 512 bytes per field, one line with no control character, no duplicates. Pure value emitted in `ZE_PLUGIN_MODE=declare` |
| `examples` | `[]CommandExampleDecl` | Each example gives a command line without a leading `ze ` and a one-line summary |
| `timeout` | `int` | The command's own bound in whole seconds: how long Ze waits for your answer to one run of it. 1 to 3600. Absent or 0 means the default of 30 seconds. A negative value or one above 3600 fails Stage 1 (the `command-timeouts` check) and is never clamped. A long bound is no license to block: the SDK answers each command on the connection's read loop, so while your handler runs, the plugin answers no other callback (command, config, event). Answer within a few seconds and let longer work go on in a worker your plugin owns, as the container image fetch does: it waits 20 seconds, then answers that the fetch is still running and names the listing that shows its end |
| `after-queued-events` | `bool` | Whether the command runs after the events that already wait for your plugin. Ze then sends the command once your plugin has handled them, also when one of them failed. Set it on a command whose result depends on those events, such as one that removes routes an earlier UPDATE can replace. The wait counts toward `timeout`, and a command whose wait reaches it is refused and never sent. Do not dispatch such a command of your own from your event handler: it would wait for that handler. Absent means the command can overtake queued events |
| `interactive` | `bool` | Declares that this command holds a bidirectional session with input, resize, signals, and ordered output. Requires `interactive-one-shot` |
| `interactive-one-shot` | `string` | One-shot answer form derived for an interactive command on non-terminal surfaces. Must be `"bounded"` when `interactive` is true and empty when `interactive` is false |
| `default-selector` | `string` | What one word typed after the command stands for: a key of the command's `\| limit` operation (`show l2tp session 7` runs as `\| limit id 7`), or `first` for the count of `\| first <n>`. A selector naming neither, or one on a command whose `\| limit` operation declares no keys, fails Stage 1 (the `command-declarations` check) |
| `default-selector-choices` | `[]SelectorChoiceDecl` | In place of `default-selector`, list two or more typed keys in order. The first key whose type accepts the word takes its value |
| `leftover-redirect` | `[]RedirectEntryDecl` | Where a word left over after the command goes: each entry names a `\| limit` key, a value kind or both, and a one-line `why`. The first entry that takes the word decides the key the refusal's fix names. At most 16 entries; each `why` 1 to 512 bytes with no control character; each key one of the command's `\| limit` keys; each key and kind a lowercase token, no key twice, every entry naming a key or a kind, and each kind one ze registers. A longer list, a bad `why`, an undeclared key, a malformed entry or an unknown kind fails Stage 1 (the `command-declarations` check). Ze records the redirect under the plugin's name and removes it when the plugin stops |

If `| limit` has keys, supply either `default-selector` or
`default-selector-choices`. Omit both when there are no keys.
<!-- source: pkg/plugin/rpc/command_declarations.go -- ValidateCommandDeclarations -->

Help, visibility and arguments are declared on the command's node in its
`-cmd` module: `ze:help` for the one-line summary, `description` for the
explanation, `ze:hidden true` to hide the command and its descendants, and a
leaf for each argument with its type and constraints. Stage 1 decodes the
declaration strictly: a key it does not know in a `commands` entry gets the
ordinary unknown-key refusal, which names the key and the section of this
page that lists the keys.
<!-- source: pkg/plugin/rpc/declaration.go -- DecodeDeclaration -->

The `help-texts` check requires a nonblank summary on each external command
and each parent container that no compiled-in module defines. Use at most
256 bytes and no control characters. The explanation can include newlines
but no other control characters. Its limit is 4096 bytes.
<!-- source: internal/component/plugin/stage1/stage1_help.go -- RefuseNodeHelp -->

The pipe alias description also fits on one line. The `command-failures`
check enforces the one-line rule and byte limits for each failure field
and refuses duplicate entries or more than 64 entries.
<!-- source: internal/component/plugin/stage1/stage1_validators.go -- ValidateFailureDecls, ValidatePipeDecls -->

Each `PipeDecl` has these fields:
<!-- source: pkg/plugin/rpc/types.go -- PipeDecl -->
<!-- source: internal/component/plugin/stage1/stage1_validators.go -- ValidatePipeDecls -->
<!-- source: internal/component/plugin/server/startup.go -- registerPluginPipes -->

| Field | Type | Description |
|-------|------|-------------|
| `command` | `string` | Command path the alias sits on. MUST be one of this plugin's own declared commands |
| `name` | `string` | The word an operator types after the pipe character (kebab-case, 1-64 chars) |
| `description` | `string` | The one-line summary completion and `command help` show beside the name. At most 256 bytes, no control character |
| `expansion` | `string` | An alias: the operator chain the name stands for, as an operator would type it |
| `argument` | `string` | An operation: what the words after the name may be, one of `none`, `optional`, `text`, `count` (a positive whole number), `fields` (field names) or `path` |
| `keys` | `[]string` | Keyed operation: 1-16 unique lowercase ASCII tokens (`[a-z][a-z0-9-]*`, 1-64 bytes) accepted as `<key>` in `\| <name> <key> <value>`. Permitted only when `argument` is `text` |
| `key-values` | `[]KeyValueDecl` | The value kind of each key, `{key, kind}` (`{"key":"prefix","kind":"ip-prefix"}`): the check the daemon runs on `\| <name> <key> <value>` before your command runs. Permitted only where `keys` is; when present it types every key. An undeclared key, a key named twice and a kind no package in the build registers fail Stage 1 (the `command-declarations` check) |
| `replaces-answer` | `boolean` | Set to `true` for a custom operation that replaces the answer with a view, such as totals. This is the last operation sent to the handler. Later generic operators run on that view. Stage 1 refuses the flag on an alias, `limit` or a generic override. Defaults to `false`. |

An entry states exactly one of `expansion` and `argument`; both, or neither,
is refused by name. With `argument` the entry is a pipe OPERATION the
plugin's handler runs: the daemon validates the typed words against the kind
and sends the operation in the `pipe` list of `execute-command`
(`[{"name":"top-talkers","args":["5"]}]`, in the order typed, `args` absent
for an operation typed with none), which the Go SDK hands the
`OnExecuteCommand` handler as its `pipe` parameter. The words never reach
`args`, and the daemon runs every generic operation after them over the
answer. A command may override a generic operator only where the catalog
allows it. The override must keep the generic's argument kind and answer
shape and cannot declare keys. The catalog determines which overrides
replace the answer. A name an alias of an overlapping path or a
global alias holds, a command path that already holds another owner's
operations, one name twice in one message, and an operation or alias named
like a child command of its command (a word typed after the command runs the
child first, so the view would answer only through the pipe) are refused too,
and nothing of the list is recorded.

A pipe alias SELECTS and re-sequences the answer the command already returned.
It renames no key, sums no numbers and counts no rows, so the command MUST emit
the aggregate fields beside the detail rows. One bad entry refuses the whole
list and fails the plugin's startup. Read
`docs/architecture/api/commands.md` for the collision rules and the payload
obligation.

Each `FamilyDecl` has these fields:
<!-- source: pkg/plugin/rpc/types.go -- FamilyDecl -->
<!-- source: internal/component/plugin/server/startup.go -- registerPluginFamilies -->

| Field | Type | Description |
|-------|------|-------------|
| `name` | `string` | Canonical `afi/safi` name |
| `mode` | `string` | `encode`, `decode`, or `both` |
| `afi` | `uint16` | RFC 4760 Address Family Identifier |
| `safi` | `uint8` | RFC 4760 Subsequent Address Family Identifier |

Set `afi` and `safi` for a custom family. A built-in family can omit both numeric fields.

Each `SchemaDecl` is one YANG module. A plugin that brings several modules
sends one entry for each (`schema.md`):
<!-- source: pkg/plugin/rpc/types.go -- SchemaDecl -->

| Field | Type | Description |
|-------|------|-------------|
| `module` | `string` | The module's name, as its text states it |
| `namespace` | `string` | The module's namespace, as its text states it |
| `yang-text` | `string` | The text of the module, which holds that one module |
| `handlers` | `[]string` | Handler prefixes, read only by the subsystem handler |

Each `ConfigOperationDecl` has these fields:
<!-- source: pkg/plugin/rpc/types.go -- ConfigOperationDecl -->

| Field | Type | Description |
|-------|------|-------------|
| `root` | `string` | The config root the entry is about |
| `decompose` | `bool` | Whether the plugin answers `config-operation-decompose` for the root (`OnConfigOperationDecompose` in the Go SDK). The question carries this root alone: an entry cannot name further roots. For `network/instance/*/<block>` there is one question for each network instance that changed, and `network-instance` names it |
| `operations` | `[]string` | The operation labels the plugin emits for the root |

A plugin that a reload starts, and that declares operations for a root whose
changes are planned, gets the config from before the reload at Stage 2. Its root is
absent there when the reload adds it, and the plugin MUST accept that. The new
config then comes through `config-verify` and the operations. A plugin that defers
its routing activation gets the new config at Stage 2.
<!-- source: internal/component/plugin/server/reload_started.go -- startsOnRunning -->

Each `FilterDecl` has these fields (`docs/architecture/api/process-protocol.md`,
"Filter Declaration"):
<!-- source: pkg/plugin/rpc/types.go -- FilterDecl -->

| Field | Type | Description |
|-------|------|-------------|
| `name` | `string` | The filter's name; config refers to it as `<plugin>:<name>` |
| `name-pattern` | `string` | An RE2 expression a whole filter name matches, in place of `name` |
| `direction` | `string` | `import`, `export` or `both` |
| `reads` | `[]string` | The route fields the filter reads; `raw` for the UPDATE body |
| `sets` | `[]string` | The route fields the filter may set |
| `on-error` | `string` | `reject` (fail closed) or `accept` (fail open) |
| `overrides` | `[]string` | The default filters this filter replaces |
| `readvertise` | `bool` | An export filter also runs when a graceful-restart retention re-advertises its stale routes ("Filter Run Occasions") |
| `peers-wait` | `bool` | A peer that imports through the filter starts only once the plugin says it may (`docs/architecture/api/process-protocol.md`, "Peer readiness", which states what is in effect). The plugin MUST answer `peer-ready`. Refused on an export-only filter |
| `judges-final` | `bool` | An export filter runs again over the body the export chain rewrote, so a member behind it cannot undo what it owes the route ("Filter Run Occasions") |

Each `FilterInsertion` has these fields (`docs/architecture/api/process-protocol.md`,
"Filter Insertion"):
<!-- source: pkg/plugin/rpc/types.go -- FilterInsertion, FilterSessionFact -->

| Field | Type | Description |
|-------|------|-------------|
| `filter` | `string` | The chain reference the plugin serves: `<plugin>:<filter>` or `<type>:<instance>` |
| `direction` | `string` | `import` or `export`, exactly one |
| `priority` | `int` | 0 to 9999: a lower one runs first among inserted members |
| `config` | `[]string` | The path words under the peer's entry whose leaf places the member |
| `values` | `[]string` | The leaf equals one of these; empty means present |
| `session` | `[]FilterSessionFact` | Session facts that all hold, in place of `config`. Each has a `fact` and `values`, which the fact equals one of; empty means present |
| `scope` | `string` | Whose condition places the member: empty for the peer itself, `any-peer` for any peer |
| `required` | `bool` | The operator cannot name, move or deactivate the member |
| `reason` | `string` | Why the member is required; owed with `required` |

Each `DoctorCheckDecl` has these fields:
<!-- source: pkg/plugin/rpc/types.go -- DoctorCheckDecl -->

| Field | Type | Description |
|-------|------|-------------|
| `name` | `string` | The check's name, in kebab-case |
| `phase` | `string` | When it runs: `pre-config`, `missing-config`, `parsed-config`, `post-config` or `runtime` |
| `order` | `int` | Its order within the phase, 0 to 9999 |
| `dependencies` | `[]string` | The checks that run before it |
| `platforms` | `[]string` | The platforms it runs on; empty means any |
| `codes` | `[]string` | The diagnostic codes it reports, each starting `doctor-` |

Each `EnricherDecl` has a `command`, the show command path it enriches, and a
`key`, its kebab-case key, unique within that command.
<!-- source: pkg/plugin/rpc/types.go -- EnricherDecl -->

Each `DisseminationDecl` has a `namespace` and a `role`, and the grants the
role needs: `source-receive`, `destination-receive` and `destination-send`,
each a `[]string`.
<!-- source: pkg/plugin/rpc/dissemination.go -- DisseminationDecl -->

**Wire example:**

```
#1 ze-plugin-engine:declare-registration {"protocol-version":1,"families":[{"name":"ipv4/flow","mode":"both","afi":1,"safi":133}],"schemas":[{"module":"flow-export-cmd","namespace":"urn:example:flow-export:cmd","yang-text":"module flow-export-cmd { namespace \"urn:example:flow-export:cmd\"; prefix fe; import ze-extensions { prefix ze; } container show { config false; container flowspec { config false; ze:help \"Inspect FlowSpec.\"; description \"Check the FlowSpec service and its rules.\"; container status { config false; ze:command \"flow-export:show-flowspec-status\"; ze:help \"Show FlowSpec status.\"; description \"Check whether the FlowSpec service is running.\"; } } } }"}],"commands":[{"name":"show flowspec status"}],"wants-config":["bgp"]}
#1 ok {"protocol-version":1,"plugin-name":"flow-export"}
```

The `schemas` entry is the plugin's `-cmd` module, whose `ze:command` node is
the path of the command it declares: Stage 1 refuses a declared command that
is the path of no `ze:command` node ([commands.md](../commands/index.md)).

**The protocol version.** The engine answers Stage 1 with the version both
sides speak from then on: the lower of the plugin's `protocol-version` and its
own. A plugin declaring a version above the engine's speaks the answered
version. A declaration with no `protocol-version` is from the text era, before
filters declared the route fields they read, and the engine refuses it with
one error that names the plugin and the version to declare; the startup tier
then stops, as for any plugin failure. Version `1` is the first versioned
contract. The Go SDK declares it and refuses an engine that answers any other.
<!-- source: pkg/plugin/rpc/declaration.go -- NegotiateProtocolVersion -->
<!-- source: internal/component/plugin/server/startup_driver.go -- runStartupHandshake -->
<!-- source: pkg/plugin/sdk/sdk_version.go -- acceptProtocolVersion -->

The answer also includes `plugin-name`, the configured instance name of the
authenticated process. It can differ from the implementation's name. The Go
SDK exposes this through `Plugin.InstanceName()` before `OnConfigure` runs;
before the Stage 1 answer it is empty. Use that configured identity in recovery
commands that restart the plugin.
<!-- source: pkg/plugin/rpc/declaration.go -- DeclareRegistrationOutput -->
<!-- source: pkg/plugin/sdk/sdk_identity.go -- InstanceName -->

### Stage 2: Config (Engine to Plugin)

Engine sends `ze-plugin-callback:configure` with a `ConfigureInput`:
<!-- source: pkg/plugin/rpc/types.go -- ConfigureInput -->

| Field | Type | Description |
|-------|------|-------------|
| `sections` | `[]ConfigSection` | Config sections (root name + JSON data) |

Each `ConfigSection` has:
<!-- source: pkg/plugin/rpc/types.go -- ConfigSection -->

| Field | Type | Description |
|-------|------|-------------|
| `root` | `string` | Config root name (e.g., `"bgp"`) |
| `data` | `string` | JSON-encoded config data |
| `resolved` | `string` | JSON array of resolved references for a projected root. Omitted for other roots |
| `network-instance` | `string` | Network instance that holds the block. Omitted for the default instance |
| `table` | `uint32` | Kernel routing table of that instance. Omitted for the default instance |
| `interface` | `[]string` | Interfaces of that instance, sorted. Omitted for the default instance, and when the instance has none |

A plugin that asked for `network/instance/*/<block>` receives one section for
each instance that has the block, all with the same `root`. Find a section by
`root` and `network-instance` together. When the block of an instance goes, a
reload delivers its section with the data `{}`.
<!-- source: internal/component/config/declared_root.go -- DeclaredRootEntries -->

If your external module uses a projected type, request the enclosing root
in `wants-config`. Keep the tokens in `data` unchanged. Read `resolved` as a
complete replacement for this root, including on verify and apply. An empty
array clears previous answers. Refuse the callback if a required answer is
missing or malformed. Never infer permission from the original token.

Each record has a `source`, a `path` and ordered `values`. Each path segment
gives `module` and `name`. List segments also give `keys` in schema order,
each with `module`, `name` and `value`. Records follow schema path order,
then instance order. Each selected token keeps its original zero-based
`position`, including when other union branches have no record.

The `policy-address-group` source gives each value a `token`, a `kind`
(`literal`, `literal-none`, `group`, `group-none` or `empty-group`) and
ordered `ipv4` and `ipv6` prefix arrays. The `has-ipv4` and `has-ipv6`
flags describe membership before inversion. If `inverted` is true the
arrays already hold the complement for each represented family.
<!-- source: internal/component/config/yang/projection_walk.go -- projectionRecord, projectionSegment, projectionValue -->
<!-- source: internal/component/config/yang/projection.go -- ProjectionAnswer, Project -->
<!-- source: internal/component/policy/register_projection.go -- projectAddressGroup -->
<!-- test: internal/component/policy/address_projection_test.go TestAddressProjectionMixed -->

**Wire example:**

```
#1 ze-plugin-callback:configure {"sections":[{"root":"bgp","data":"{\"bgp\":{\"peer\":{...}}}"}]}
#1 ok
```

**Refusing the configuration.** Answer with `#1 error` and the reason when you
cannot take what you were sent. That answer is a refusal: ze stops your plugin,
and ze itself stops when your registration carries `FatalOnConfigError`, so an
operator who mistyped a value is told rather than left with a router silently
missing your feature. Return an error from your `OnConfigure` handler and the
Go SDK writes that response for you.

```
#1 ze-plugin-callback:configure {"sections":[...]}
#1 error {"code":"error","message":"address family \"ipv6-unicat\" is not a family"}
```

Never answer `ok` for a configuration you rejected, and never just close the
connection: a lost connection is a transport failure, which says nothing about
the configuration and so never stops ze.

### Stage 3: Capabilities (Plugin to Engine)

Plugin sends `ze-plugin-engine:declare-capabilities` with a `DeclareCapabilitiesInput`:
<!-- source: pkg/plugin/rpc/types.go -- DeclareCapabilitiesInput -->

| Field | Type | Description |
|-------|------|-------------|
| `capabilities` | `[]CapabilityDecl` | BGP capabilities for OPEN injection |
<!-- source: pkg/plugin/sdk/sdk.go -- Plugin.Run, Stage 3 declare-capabilities -->

Each `CapabilityDecl` has:
<!-- source: pkg/plugin/rpc/types.go -- CapabilityDecl -->

| Field | Type | Description |
|-------|------|-------------|
| `network-instance` | `string` | Optional network instance label (`omitempty`, 1..15 bytes; absent means `default`; explicit `""` or `null` is refused) |
| `code` | `uint8` | Capability code (e.g., 64 for Graceful Restart) |
| `encoding` | `string` | `"hex"`, `"b64"`, or `"text"` |
| `payload` | `string` | Encoded capability value |
| `peers` | `[]string` | Peer addresses to inject into (empty = all peers in that network instance) |

Do not declare code 65 (four-octet AS number). Ze writes it from the session's
local AS, and refuses the whole declaration when a plugin names it, whatever the
value. `session asn local` sets the AS Ze announces.
<!-- source: internal/component/plugin/registration.go -- planLocked, declaredASN4Error -->

**Wire example:**

```
#2 ze-plugin-engine:declare-capabilities {"capabilities":[{"code":64,"encoding":"hex","payload":"0078","peers":["192.168.1.1"]}]}
#2 ok
```

### Stage 4: Registry (Engine to Plugin)

Engine sends `ze-plugin-callback:share-registry` with a `ShareRegistryInput`:
<!-- source: pkg/plugin/rpc/types.go -- ShareRegistryInput -->

| Field | Type | Description |
|-------|------|-------------|
| `commands` | `[]RegistryCommand` | Registered commands from all plugins |

Each `RegistryCommand` has:
<!-- source: pkg/plugin/rpc/types.go -- RegistryCommand -->

| Field | Type | Description |
|-------|------|-------------|
| `name` | `string` | Command name |
| `plugin` | `string` | Plugin that registered it |
| `encoding` | `string` | Encoding format |

**Wire example:**

```
#2 ze-plugin-callback:share-registry {"commands":[{"name":"rib adjacent status","plugin":"bgp-adj-rib-in"},{"name":"peer","plugin":"bgp"}]}
#2 ok
```

### Stage 5: Ready (Plugin to Engine)

Plugin sends `ze-plugin-engine:ready` with an optional `ReadyInput`:
<!-- source: pkg/plugin/rpc/types.go -- ReadyInput -->

| Field | Type | Description |
|-------|------|-------------|
| `transport` | `string` | `"bridge"` for internal plugins; pipe closed after ack |
| `format` | `string` | Wire event format preference (`"full"`, `"parsed"`, `"json"`) |
| `encoding` | `string` | Wire event encoding preference (`"json"` or `"text"`) |
| `envelope` | `bool` | Wrap delivered events in `rpc.EventEnvelope` (`{namespace, event, payload}`) |

The `format`, `encoding`, and `envelope` fields carry the per-process wire
delivery parameters applied when the plugin's Stage 1 `receives` declarations
activate atomically before `SignalAPIReady`.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- SetEventFormat, SetEncoding, SetEnvelope -->

When `transport` is `"bridge"`, the engine publishes bridge callbacks on the
`PluginConn` before acknowledging ready. The SDK activates that bridge, runs
`OnStarted`, then closes the startup pipe and begins its bridge event loop.
Subsequent generic callbacks flow through `bridge.CallbackCh()` instead of the
MuxConn, so bridge activation alone is not initialization completion.
<!-- source: pkg/plugin/rpc/types.go -- ReadyInput.Transport -->

**Wire example:**

```
#3 ze-plugin-engine:ready {"format":"json","encoding":"json","transport":"bridge"}
#3 ok
```

After the ready acknowledgement, the SDK activates the DirectBridge for internal
plugins, initializes local resources through `OnStarted`, then enters its event
loop. If Stage 1 declared `started-handler`, the engine sends the empty
`ze-plugin-callback:runtime-ready` callback and waits for its answer before
starting a dependent tier. The ordinary callback queue can answer only after
initialization succeeds, including when the bridge already reports activated.

For an internal bridge, the engine also joins this answer when no initializer
was declared. The SDK default answers through its active bridge loop.
The final ready response alone does not prove that the SDK activated its typed
slots. This receipt joins activation before startup succeeds.

An initializer may make ordinary engine calls during that wait; socket startup
serves them through the same operation registry as the runtime connection.
Cross-plugin commands still belong in `OnAllPluginsReady`.

## Query Mode: Answering Without Starting

Ze can start your plugin to ask what it declares, with no hub to connect to.
These requests do it:

- `ze show plugin conformance run '<run string>'`, which needs no daemon, and
  `request plugin conformance name <endpoint>` in a running Ze.
- `show plugin declarations config <file>`, with a running Ze or with none. Your
  plugin's row carries the commands and pipes it declared, or why it gave no
  declaration.
- Every other command that parses a config with no daemon running, such as
  `ze config validate`, which needs the config schema you declare.

Each time, Ze sets `ZE_PLUGIN_MODE=declare` in your process's environment and
starts it in the directory of the config file, or in your own directory for
`conformance run`. Your plugin writes its Stage 1 declaration to stdout, exits 0, and
does none of a live start's work: no data initialization, no connection, no
bind, no listener, no timer.

### What you call

`sdk.RunOrDeclare` takes your declaration and your start function as two
arguments and returns the exit code:

```go
// declaration is what this plugin provides. It is a pure value: no file, no
// socket, no goroutine. cmdYANG is a -cmd module whose one ze:command node is
// the path of the declared command, `show acme-monitor status`: Stage 1
// refuses a command with no node, and a node no declared command reaches.
func declaration() *sdk.Registration {
    return &sdk.Registration{
        Schemas:  []sdk.SchemaDecl{{Module: "acme-monitor-cmd", Namespace: "urn:acme:monitor:cmd", YANGText: cmdYANG}},
        Commands: []sdk.CommandDecl{{Name: "show acme-monitor status"}},
    }
}

func main() {
    os.Exit(sdk.RunOrDeclare(declaration(), start))
}

// start does everything a live start does, and query mode never calls it.
func start() int {
    p, err := sdk.NewFromEnv("acme-monitor")
    if err != nil {
        return 1
    }
    defer p.Close()
    // ... register callbacks, open files, dial, start timers ...
    if err := p.Run(context.Background(), declaration()); err != nil {
        return 1
    }
    return 0
}
```

The declaration is the same `*sdk.Registration` you pass to `Plugin.Run`,
so query mode reads nothing new and adds no second list to keep in step.
<!-- source: pkg/plugin/sdk/sdk_query.go -- RunOrDeclare -->

### What the SDK guarantees

- Your start function is NOT called under the mode. Side-effecting code inside
  it is unreachable during a query, not merely discouraged.
- The line written is the Stage 1 `declare-registration` message in the
  protocol's own framing, so the reader parses one format.
- A declaration naming no command and no pipe still writes the line. "Declared
  nothing" and "sent nothing" are different answers.

### What it does not guarantee

- Work your `main` does BEFORE the call runs under a query too. The SDK cannot
  reach it. Put every side effect inside the start function.
- `Plugin.Run` derives `wants-validate-open` from the callbacks you registered.
  A query has no `Plugin`, so state that field in the declaration you pass here
  when you want it in the answer.
- A plugin that adopts neither this entry point nor the `ze plugin` route is
  reported as having sent nothing. Ze cannot make a binary it does not compile
  inert, so for third-party code this is enforcement for adopters and convention
  for everyone else.
- `QueryModeRequested()` reports the mode for a plugin that has its own reason
  to branch. It is a reader, not a guarantee: the branch is yours to place, and
  anything above it has already run.
<!-- source: pkg/plugin/sdk/sdk.go -- QueryModeRequested, EnvPluginMode, ModeDeclare -->

### Write the declaration line alone

In declare mode, write nothing to stdout except the declaration line. Send
every diagnostic, banner and log line to stderr.

The line is `#1 ze-plugin-engine:declare-registration`, one space, and the
declaration as compact JSON, ended by one line feed (LF). A carriage return, a
second line, a blank line and white space between the JSON tokens each break
the rule. `sdk.RunOrDeclare` writes the line in this form.

Two readers apply the rule differently. The reader behind `show plugin
declarations` finds the declaration line and skips each other line on stdout,
so the daemon side still reads a plugin that writes a banner. The conformance
checker is strict: its `declaration-line` row fails when stdout holds more than
the one line, and the row names the rule the output broke. A plugin that passes
the strict check is read correctly by every reader.
`ze show plugin conformance run "<run string>"` runs the check
([testing.md](../testing/index.md), "Checking That a Program Is a Valid Plugin").
<!-- source: internal/component/plugin/conformance/checks.go -- strictLine, declarationLine -->
<!-- source: internal/component/plugin/declarations.go -- declarationFromStdout -->
<!-- source: pkg/plugin/rpc/declaration.go -- WriteDeclaration -->

## Runtime Callbacks (Engine to Plugin)

After startup, the engine sends runtime RPCs to the plugin. The SDK dispatches
each wire method to its registered handler.
<!-- source: pkg/plugin/sdk/sdk_dispatch.go -- callbackBye through callbackPostStartup -->
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnEvent through OnAllPluginsReady -->
<!-- source: pkg/plugin/rpc/types.go -- callback input and output types -->

| Method | SDK handler | Input | Output | Purpose |
|--------|-------------|-------|--------|---------|
| `ze-plugin-callback:deliver-event` | `OnEvent` | `DeliverEventInput` | None | Deliver one event |
| `ze-plugin-callback:deliver-batch` | `OnEvent` | `{"events":[]}` | None | Deliver an event batch |
| `ze-plugin-callback:execute-command` | `OnExecuteCommand`, or `OnExecuteInstanceCommand` for commands that answer in a network instance | `ExecuteCommandInput` | a record answer | Run a command |
| `ze-plugin-callback:encode-nlri` | `OnEncodeNLRI` | `EncodeNLRIInput` | `EncodeNLRIOutput` | Encode NLRI |
| `ze-plugin-callback:decode-nlri` | `OnDecodeNLRI` | `DecodeNLRIInput` | `DecodeNLRIOutput` | Decode NLRI |
| `ze-plugin-callback:config-verify` | `OnConfigVerify` | `ConfigVerifyInput` | `ConfigVerifyOutput` | Verify candidate config |
| `ze-plugin-callback:config-apply` | `OnConfigApply` | `ConfigApplyInput` | `ConfigApplyOutput` | Apply a config diff |
| `ze-plugin-callback:config-rollback` | `OnConfigRollback` | `{"transaction-id":"..."}` | None | Roll back a config transaction. Reaches the handler only while an apply this plugin accepted is neither committed nor rolled back |
| `ze-plugin-callback:config-committed` | `OnConfigCommitted` | `{"transaction-id":"..."}` | None | The transaction committed; the SDK stops owing a rollback for its apply. Reaches the handler only while an apply this plugin accepted is neither committed nor rolled back |
| `ze-plugin-callback:config-operation-decompose` | `OnConfigOperationDecompose` | `ConfigOperationDecomposeInput` | `ConfigOperationDecomposeOutput` | Decompose a config transaction |
| `ze-plugin-callback:config-operation-verify` | `OnConfigOperationVerify` | `ConfigOperationVerifyInput` | `ConfigOperationVerifyOutput` | Verify a config operation |
| `ze-plugin-callback:config-operation-apply` | `OnConfigOperationApply` | `ConfigOperationApplyInput` | `ConfigOperationApplyOutput` | Apply a config operation |
| `ze-plugin-callback:config-operation-rollback` | `OnConfigOperationRollback` | `ConfigOperationRollbackInput` | `ConfigOperationRollbackOutput` | Roll back config operations |
| `ze-plugin-callback:config-operation-commit` | `OnConfigOperationCommit` | `ConfigOperationCommitInput` | `ConfigOperationCommitOutput` | Commit reversible operation state; retain undo through whole-reload acceptance |
| `ze-plugin-callback:config-complete` | `OnConfigComplete` | `ConfigCompleteInput` | `ConfigCompleteOutput` | Acknowledge cleanup for the named original transaction after acceptance or completed abort |
| `ze-plugin-callback:source-policy` | `OnSourcePolicy` | `rpc.SourcePolicyInput` | `rpc.SourcePolicyOutput` | Settle prepare/apply/abort/finalize for a captured retained source |
| `ze-plugin-callback:origin-intake` | `OnOriginIntake` | `rpc.OriginIntakeInput` | `rpc.UpdateRouteOutput` | Retain or remove one exact engine-authorized local contribution, joining cancellation and output barriers |
| `ze-plugin-callback:event-settlement` | `OnEventSettlement` | `rpc.EventSettlementInput` | `rpc.EventSettlementOutput` | Await asynchronous work after prior events were applied |
| `ze-plugin-callback:origin-admission-lookup` | `OnOriginAdmissionLookup` | `rpc.OriginAdmissionLookupInput` | `rpc.OriginAdmissionLookupOutput` | Read the exact original accepted redistribution record |
| `ze-plugin-callback:validate-open` | `OnValidateOpen` | `ValidateOpenInput` | `ValidateOpenOutput` | Validate an OPEN pair. With `provisional: true`, check policy without changing peer-scoped learned state. Selection repeats the retained pair once with false before peer-up; ordinary selected validation uses false initially. `repeated: true` marks the OPEN of a session that was up before the plugin started: a refusal does not end that session |
| `ze-plugin-callback:peer-ready` | `OnPeerReady` | `PeerReadyInput` | `PeerReadyOutput` | Say whether a peer may start, for a filter that declared `peers-wait`. The engine waits `rpc.PeerReadyTimeout` (5 s), and no answer means the peer waits |
| `ze-plugin-callback:filter-update` | `OnFilter` | `FilterUpdateBatchInput` (`routes`, each a `FilterUpdateInput`) | `FilterUpdateBatchOutput` (`verdicts`, each a `FilterUpdateOutput`) | Filter a batch of routes, one verdict per route in request order ("The filter-update batch"). The engine waits `rpc.FilterUpdateTimeout` (5 s) for the whole batch, then applies the filter's `on-error` policy to each of its routes, so a handler MUST NOT wait on its own data: it answers from what it holds, and a route it could not judge yet is re-judged later (for an import filter, by asking the peer with `request peer <peer> refresh <family>`, as `bgp-filter-irr` does) |
| `ze-plugin-callback:doctor-check` | `OnDoctorCheck` | `DoctorCheckInput` | `DoctorCheckOutput` | Run a doctor check. Each answered diagnostic carries `code`, `severity`, `message`, and `fix`: the command or config statement that clears the problem, alone and with no label (`show rpki cache`, not `fix: show rpki cache`). Set `fix` on every finding a command can clear; ze draws it on a line of its own under the message on every surface, and omits the key when you leave it empty |
| `ze-plugin-callback:resolver-cache-clear` | `OnResolverCacheClear` | `ResolverCacheClearInput` | `ResolverCacheClearOutput` | Clear a declared resolver cache of the plugin's current clients, answering the entries removed |
| `ze-plugin-callback:enrich-show` | `OnEnrichShow` | `EnrichShowInput` | `EnrichShowOutput` | Add data to show output |
| `ze-plugin-callback:routing-activate` | `OnRoutingActivate`, `OnRoutingActivateInput` | `rpc.RoutingActivateInput` (optional `network-instances`; `{}` when empty) | `rpc.RoutingActivateOutput` (empty) | Activate a deferred routing protocol (or a `network-instances` bucket of a multi-VRF plugin) in ascending `rib distance` order after Stage 2 management and Stage 3 handshakes complete |
| `ze-plugin-callback:post-startup` | `OnAllPluginsReady` | None | None | Signal that all plugins are ready |
| No wire method (DirectBridge only) | `OnStructuredEvent` | `[]any` of `*rpc.StructuredEvent` | None | Deliver structured events without JSON |
| `ze-plugin-callback:drain` | `OnDrain` | `rpc.DrainInput` | `rpc.DrainOutput` | Pre-stop routing drain before daemon teardown (`kind`: `stop` or `restart`, optional `restart-cause`: `in-place` or `reboot`, and `deadline`). Runs on a dedicated per-connection drain worker so the event loop keeps answering commands; a second stop-kind `drain` in state `stopping` is refused by the event loop |
| `ze-plugin-callback:bye` | `OnBye` | `ByeInput` | None | Notify the plugin of its live removal or a subsystem stop. A daemon stop sends none: it closes the connection |
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnConfigComplete, operation callback registration -->
<!-- source: pkg/plugin/rpc/types.go -- ConfigCompleteInput, ConfigCompleteOutput -->
<!-- source: pkg/plugin/sdk/sdk_origin_admission_lookup.go -- OnOriginAdmissionLookup -->

No runtime callback decodes a BGP capability. A plugin decodes capabilities
only for `ze bgp decode --plugin`, which runs it with `--decode` and writes
`decode capability <code> <hex>` lines to its stdin; it answers each with
`decoded json <json>` or `decoded unknown` on stdout. A plugin ze does not
carry is named by its path. The request and answer formats are in
`docs/architecture/api/process-protocol.md`, "Capability Decode API".
<!-- source: internal/component/bgp/cli/decode_plugin.go -- capabilityDecodeRequest, invokePluginPath, parseDecodedJSON -->

An `OnConfigComplete` handler automatically declares `config-completion` in
Stage 1. Its context carries the absolute `deadline-ms` work bound. Complete
cleanup before returning: callback queue admission is not a receipt. Keep
operation journals through `OnConfigOperationCommit`; discard only the matching
transaction on accepted completion. Rejected completion follows original undo,
after section-owned configuration and filters have been restored. A completion
error after acceptance reports an active candidate, not a rollback.
Requests and receipts MUST carry an explicit JSON boolean `accepted`, including
`false` for rejection. Missing or `null` decisions never invoke SDK cleanup and
never acknowledge completion to the engine; they are malformed messages.
<!-- source: pkg/plugin/sdk/sdk.go -- Plugin.Run -->
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnConfigComplete -->
<!-- source: internal/component/plugin/server/reload_tx.go -- completeBatches, finishWithLock -->

Plugins retaining source state MUST declare `source-policy-owner` in Stage 1,
even if they do not implement the lifecycle yet. That unsupported declaration
refuses policy changes before publication; pure observers are not owners.
In Go, a plugin with no handler sets `SourcePolicyOwner: true` in the
`sdk.Registration` it passes to `Run`; the engine then refuses the change and
tells the operator to take the peer down around it.

Plugins that defer work after returning from an event handler register
`OnEventSettlement(func(context.Context) error)` before `Run`. The SDK derives
the `event-settlement` declaration and starts one independent worker with at
most 16 waiting requests. The handler MUST finish downstream work before it
returns, honor its request deadline and synchronize shared state. Ordinary
callbacks and current-selection lookups remain live during this wait. The
engine first awaits event application; settlement never replaces that FIFO
receipt. A plugin written in another language declares the same support and
answers `event-settlement` with the echoed `deadline-ms`, explicit `status`
and a cause for failure. An error or missing outcome never confirms completion.
<!-- source: pkg/plugin/sdk/sdk_event_settlement.go -- OnEventSettlement, eventSettlementWorker -->
<!-- source: pkg/plugin/rpc/event_settlement.go -- EventSettlementInput, EventSettlementOutput -->
`OnSourcePolicy(func(context.Context, rpc.SourcePolicyInput) error)` automatically
declares both ownership and `source-policy` handler support. All four operations
use one registered callback on both transports, not the shutdown `OnDrain` path.

Requests carry a transaction, operation, captured source identity, target epoch
and absolute deadline. The engine sends the earlier of its caller's budget and
the request deadline, so the handler's context never outlives the caller. The
source identity comprises peer, peer incarnation,
session generation, original policy epoch, receive frontier and template
generation. Every field MUST be present and non-null; the last two may be zero.
Prepare/finalize require explicit target zero. Apply requires a fresh target
newer than the captured epoch. Abort carries target zero when the transaction was
prepared and never applied: release your prepare pins and change nothing else (no
restamp, no eligibility change, no downstream write). After apply, abort carries a
fresh target newer than the captured epoch, and you restamp restored state to it.
Refuse a zero abort after apply. The coordinator enforces monotonicity between calls.
The SDK rejects malformed, unknown and expired requests before calling the owner.

The engine strictly drains event application before prepare, but the handler
MUST additionally fence its own workers and downstream writes. It MUST honor the
context deadline and return only after the requested work settles. Keep prepare
pins through apply; abort restores them (a zero-target abort only releases them),
while finalize releases accepted pins.
The SDK returns an exact identity/target receipt only after the handler returns.
The engine checks the captured process and connection again after acknowledgement.
Neither this callback transport nor copied epoch fields alone invalidate routes.

The handler does not run on the callback loop. The Go SDK starts one
source-policy worker for the plugin's connection and stops it with the plugin,
on both transports, so a handler may wait for events delivered after its
request, or call the engine during prepare or apply, without blocking the loop
that delivers them. What that means for your handler:

- It runs concurrently with `OnEvent` and the other callbacks. Protect the
  state they share. Every event delivered before the request has already been
  applied when it starts.
- Calls never overlap and arrive in the order the engine sent them, so one
  source's prepare, apply, abort and finalize reach you in order.
- Its context ends at the request deadline or when the plugin stops. A request
  that expired while queued fails without calling you.
- At most 16 requests wait behind the running one. A request beyond that is
  answered at once with an error receipt saying the queue is full, and your
  handler never sees it.
- A panic fails the request, and nothing runs after it: every request already
  queued gets a failed receipt, then the plugin's connection ends with that
  error.
  A plugin written in another language owes the same: answer `source-policy`
  without stopping its event delivery.
<!-- source: pkg/plugin/sdk/sdk_source_policy.go -- SourcePolicyHandler, sourcePolicyWorker, sourcePolicyQueueDepth -->

A `StoredRoute` carries wire bytes: `attr`, `next-hop` and `nlri` in JSON, each
base64, and `Attr`, `NextHop` and `NLRI` (`[]byte`) in Go. Leave `attr` and
`next-hop` out when they are empty. `nlri` is always required. In the Go SDK,
keep the slices unchanged until `RelayStoredRoute` or `SelectRoutes` returns. A
route you return from a callback must own its bytes. The
[process protocol](https://github.com/ze-software/ze/blob/main/docs/architecture/api/process-protocol.md) says what each
member holds.
<!-- source: pkg/plugin/rpc/types.go -- StoredRoute -->

Retained/replayed received routes MUST preserve their original
`StoredRoute.SourcePolicyEpoch` (`source-policy-epoch`), never stamp the current
epoch onto old work. Zero is unrecorded, independently of session generation.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnSourcePolicy -->
<!-- source: pkg/plugin/rpc/source_policy.go -- SourcePolicyInput.Validate, UnmarshalJSON -->
<!-- source: internal/component/plugin/server/source_policy.go -- CaptureSourcePolicyOwnersOf, SourcePolicyOwner.Call -->


A peer's AS is not always known when an event is written. A dynamic peer's AS
comes from its OPEN, so the OPEN Ze sends, a NOTIFICATION Ze sends in
OpenSent and the FSM changes before OpenConfirm carry none. The JSON peer
object then omits `remote.as`, a text line says `remote as unknown`, and
`StructuredEvent.PeerAS` is the zero `rpc.RemoteAS`, which means "not yet
known" and never AS 0. Read it with `PeerAS.ASN()`, which answers
`(uint32, bool)`, and branch on the bool. An UPDATE always names the AS.
Rendered without a branch, it writes the number or `unknown` through `%v`, `%s`
and `log/slog`, and the number or `null` through `encoding/json`, where a field
tagged `omitzero` is omitted while the AS is unknown.
<!-- source: pkg/plugin/rpc/remote_as.go -- RemoteAS, ASN, MarshalJSON, IsZero, String, LogValue -->

Every peer event also carries the engine's stable Peer incarnation as numeric
`peer-owner` in JSON, `peer-owner <uint64>` in text, and
`StructuredEvent.PeerOwner` internally. It agrees with
`SourcePolicyIdentity.PeerOwner`. A reconnect retains that owner but receives
another `source-receipt`; removing and recreating a peer changes the owner.
The address, AS number and socket ports cannot identify the Peer incarnation.
Zero is unrecorded and supplies no source authority. A sent event's peer owner
identifies its recipient; its original route source remains separate provenance.

A session-down event names the session it ended: `session-generation` in the
JSON and text forms, `StructuredEvent.SessionGeneration` in the structured
one, a nonzero number captured when that session closed. An up carries none.
A forwarding plugin that asks the engine to withdraw or replace a departed
peer's routes (`recovery-source` meta on its `update` command) MUST name that
session as `recovery-generation` meta, a decimal string: the engine refuses a
departure without it, and with it owes only routes that session or an older
one wrote, so a down handled after the peer reconnected never takes the newer
session's routes (`docs/architecture/plugin/rib-storage-design.md`,
"Source-DOWN replacement and sent ordering").
<!-- source: pkg/plugin/rpc/bridge.go -- StructuredEvent -->
<!-- source: internal/component/bgp/plugins/cmd/update/recovery.go -- recoveryFromMeta -->

### The filter-update batch

One `filter-update` exchange carries a batch of routes. The request is
`{"routes":[...]}`, each entry one route as `FilterUpdateInput` describes it
(`filter`, `direction`, `peer`, `peer-as`, `fields`, `raw`). The
answer is `{"verdicts":[...]}`, one `FilterUpdateOutput` per route, at the
position of its route.

```
#7 ze-plugin-callback:filter-update {"routes":[{"filter":"lp","direction":"import","peer":"192.0.2.1","peer-as":65001,"fields":{"prefix":{"ipv4/unicast":["10.0.0.0/24"]}}},{"filter":"lp","direction":"import","peer":"192.0.2.1","peer-as":65001,"fields":{"prefix":{"ipv4/unicast":["10.0.1.0/24"]}}}]}
#7 ok {"verdicts":[{"action":"reject"},{"action":"modify","sets":[{"field":"med","action":"set","value":50}]}]}
```

- **What a batch holds.** Ze sends the routes queued for the plugin when the
  exchange starts, at most `rpc.FilterUpdateBatchMax` (64), and splits that
  FIFO group into contiguous exchanges that each fit the 16 MiB RPC request
  frame, including its JSON envelope, method and request ID. A lone route goes
  at once in a batch of one; routes that queue while an exchange is in flight
  go in the next group. Routes from one source stay in order within and across
  exchanges, and each verdict stays paired with its original route. A route
  whose serialized input cannot fit a frame even alone fails only itself
  under its filter's `on-error`, not its queued neighbors.
- **One timeout per batch.** `rpc.FilterUpdateTimeout` (5 s) bounds the whole
  exchange. When it expires, or the plugin answers an error, each route of the
  batch takes its filter's `on-error`, one outcome per route.
- **Queue admission and the typed slot.** Only the encoded transport creates a
  per-route `rpc.FilterUpdateTimeout` (5 s) deadline, before encoding the route
  and waiting for room in the bounded batch queue. An earlier caller deadline
  or cancellation still wins. Once admitted, the route waits behind the
  bounded queue's predecessors and any exchange in flight, then its own
  exchange, each bounded separately by the batch timeout. An activated typed
  slot calls the evaluator synchronously under the
  fast-path contract, with no unused route context or timer. A closed slot
  fails the route; it never falls back to the queue.
- **A question can come while the plugin handles an event.** A handler that
  waits for Ze to send a route waits for the plugin's own answer about that
  route. The Go SDK answers `filter-update` on a worker beside the handlers. A
  plugin in another language that waits for Ze inside a handler MUST go on
  reading its connection and answer `filter-update` meanwhile. Otherwise the
  question reaches the 5 s timeout and the filter's `on-error` decides the
  route.
- **One verdict per route.** A reply with more or fewer verdicts than the
  request held routes is malformed: no verdict of it is applied, and each
  route of the batch takes its filter's `on-error`. The next batch is judged
  normally.
- **A route the filter cannot judge.** A verdict carrying `error` (a string)
  fails that route alone under its filter's `on-error`; the other routes of
  the batch keep their verdicts. A nonempty `error` takes precedence over
  every other verdict field: no action, sets, raw rewrite or teardown is
  applied. The Go SDK answers this way when the evaluator fails:
  `answerFilterBatch` calls the evaluator `OnFilter` installed once per route,
  in request order, and an error it returns or a nil verdict fails that route
  alone, so a Go filter is written for one route. The same evaluator run
  internal, through the typed slot, gets the same answer: a returned error,
  nil verdict or nonempty verdict `error` fails that route alone, before raw
  ownership processing, and counts no completed typed judgment. The
  conformance harness compares these consumer-visible failures rather than
  the ignored fields of a failed verdict.
<!-- source: pkg/plugin/rpc/filter_slot.go -- CallFilterSlot -->
<!-- source: internal/component/plugin/ipc/filter_slot.go -- CallFilter -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- libraryCaller.CallFilter -->
<!-- source: pkg/plugin/rpc/types.go -- FilterUpdateBatchMax, FilterUpdateBatchInput, FilterUpdateBatchOutput -->
<!-- source: internal/component/plugin/ipc/filter_batch.go -- SendFilterUpdate, filterBatcher -->
<!-- source: internal/component/plugin/ipc/filter_batch_bytes.go -- exchange, frameFits, filterBatchWireFixedSize -->
<!-- source: pkg/plugin/rpc/filter_batch_size.go -- FilterUpdateInput.JSONSizeBound -->
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnFilter, answerFilterBatch -->
<!-- source: pkg/plugin/sdk/filter_conformance.go -- answerText -->

### The Route Fields of filter-update

`FilterUpdateInput.Fields` (`fields` on the wire) is one JSON object holding the
route fields the filter declared in `reads`, and no other. Each key is the
vocabulary field name, never the UPDATE event's `attr` key: `community`, not
`communities`. Each value takes the shape the event's `attr` map gives that
attribute (`docs/architecture/api/json-format.md`, "Attributes"), written by
the same formatter. The fields the `attr` table has no row for take these
shapes:

| Field | Shape | Example |
|-------|-------|---------|
| `prefix` | object: family to the list of announced NLRI, in the event's NLRI shapes (ADD-PATH adds `path-id`) | `{"ipv4/unicast":["10.0.0.0/24"]}` |
| `withdrawn` | object: family to the list of withdrawn NLRI (the body Withdrawn Routes, then MP_UNREACH_NLRI), in the event's withdrawal shapes (ADD-PATH adds `path-id`); the sections as received, whatever an earlier filter dropped. Read-only: no attachment lets a filter set it | `{"ipv4/unicast":["10.9.0.0/24"]}` |
| `family` | list of the announced families | `["ipv4/unicast","ipv6/unicast"]` |
| `next-hop` | object: family to the next hop of its announced routes | `{"ipv4/unicast":"192.0.2.1"}` |
| `protocol` | `"ebgp"` or `"ibgp"`: the session the route came from (import) or goes to (export) | `"ebgp"` |
| `origin-as` | the origin AS number, or `"none"` for RFC 6811's NONE | `65002` |

A filter may also declare the facts of the session the route is judged on.
The plain names describe the session's peer: the peer the route came from on
import, the peer it goes to on export. The `source-` names describe, on
export, the peer a forwarded route came from; a route Ze originated has none.
A fact the session does not hold is left out, never sent as a zero or an
empty string.

| Field | Shape | Left out when | Example |
|-------|-------|---------------|---------|
| `peer-name`, `source-peer-name` | string: the peer's config name | never, once the peer is known | `"edge"` |
| `peer-group`, `source-peer-group` | string: the peer's group | the peer is in no group | `"clients"` |
| `peer-address`, `source-peer-address` | string: the peer's address | never, once the peer is known | `"192.0.2.1"` |
| `local-as` | the local AS number on this session | the session has none yet | `65000` |
| `peer-as`, `source-peer-as` | the peer's AS number | a dynamic peer still resolving its AS | `65001` |
| `route-server-as` | the AS the route server acts on for a route-server client | the peer is not a route-server client | `64999` |
| `ibgp`, `source-ibgp` | boolean: an internal session, an RFC 7705 migration session included | never, once the peer is known | `false` |
| `rs-client`, `source-rs-client` | boolean: the peer is a configured route-server client | never, once the peer is known | `true` |
| `llgr-advertised` | boolean: the OPEN Ze sent this session carried the Long-Lived Graceful Restart Capability (RFC 9494 Section 3) | on export: only the received path knows it | `true` |
| `source-llgr-advertised` | boolean: the OPEN Ze sent the session an exported route came from carried the Long-Lived Graceful Restart Capability (RFC 9494 Section 3) | on import, and on export unless the route was rebuilt from storage (`rebuilt` is true): the live export rails carry the stale level in `stale` instead | `true` |
| `source-peer-owner` | the runtime identity of the peer an exported route came from, an exact unsigned 64-bit integer, the same across that peer's reconnects | on import, on a route Ze originated, and on an export rail that names no source | `17` |
| `source-connection-id` | the connection an exported route was received on, an exact unsigned 64-bit integer; a later connection of the same peer has a higher one | as `source-peer-owner` | `29` |
| `src-role`, `src-peer-role` | string: route metadata `bgp-role` registers, Ze's role toward the route's source peer and that peer's role toward Ze (`docs/architecture/meta/README.md`) | no ingress step set it | `"customer"` |
| `stale` | the route's stale level, route metadata `bgp-gr` registers (0 to 255; 2 marks an LLGR-stale route) | no ingress step set it | `2` |
| `rebuilt` | boolean: route metadata the engine registers, set on a route rebuilt from storage | a live route | `true` |
| `otc` | the route's Only to Customer attribute (RFC 9234 Section 5), an AS number, registered by `bgp-role`; a value that is not 4 octets fails the filter that reads it | the UPDATE carries no OTC | `65001` |

A route metadata field is also a set: a filter at `bgp import` that declared
it answers `{"field":"stale","action":"set","value":2}`, with the value in the
field's type (a string, an integer from 0 to 255, or `true` or `false`).
The engine writes it into the route's metadata map, so a later member of the
chain reads it and the received event carries it in `route-meta`. A filter at
`bgp export` reads the received route's map and may not set it: every
destination shares that map.

`otc` is a set only for a filter of `bgp-role`, the plugin that owns it: it
answers `{"field":"otc","action":"set","value":65001}` at either attachment.
A set of `otc` from any other plugin's filter fails the route.

For example, a filter that declared `community`, `as-path` and
`local-preference` reads
`"fields":{"community":["65001:100"],"as-path":[65001,65002],"local-preference":100}`.

- A declared field the route does not carry is left out of the object.
- A filter that declared no route field (a raw-only filter) is sent no
  `fields` member, and `raw` is sent only to a filter that declared `raw`.
- A field Ze cannot read, such as a malformed attribute, is never sent empty:
  the filter's `on-error` decides the route instead of the filter.
- Stage 1 refuses a declared BGP field this binary cannot write: the
  community fields need `bgp-filter-community`, `originator-id` and
  `cluster-list` need `bgp-rr`, and `aigp` needs `bgp-aigp`.
- The values are the route as the earlier members of the chain left it: a
  local-preference, med or community an earlier member set, in process or in
  a plugin, is what this filter reads. `raw` is still the received body. A
  filter that declared no `reads` fails the route under its `on-error`.
<!-- source: internal/component/bgp/policyview/fields_json.go -- AppendFields, CheckFieldWriter -->
<!-- source: internal/component/bgp/policyview/register_writers.go -- the field writers -->
<!-- source: internal/component/bgp/policyview/session.go -- ImportSession, ExportSession, the session fact answers -->
<!-- source: internal/component/bgp/policyview/metadata.go -- MustRegisterMetadata, readMetadata, SetMetadata -->
<!-- source: internal/component/bgp/policychain/sets_metadata.go -- applyExternalMetadata, metadataValue -->
<!-- source: internal/component/bgp/policyview/register.go -- sessionFacts -->
<!-- source: internal/component/bgp/format/announced_json.go -- AppendAnnouncedNLRIJSON, AppendWithdrawnNLRIJSON -->
<!-- source: internal/component/bgp/policychain/external.go -- judgeExternal -->

### The Sets of a filter-update answer

A filter answers its changes in `FilterUpdateOutput.Sets` (`sets` on the wire), with `"action":"modify"`.
Each entry names one field the filter declared in `sets`, how it changes, and
the value in the field's shape:

| Field | Actions | Value | Example |
|-------|---------|-------|---------|
| `local-preference` | `set`, `increment`, `decrement` | a number from 0 to 4294967295 | `{"field":"local-preference","action":"set","value":200}` |
| `med` | `set`, `increment`, `decrement` | a number from 0 to 4294967295 | `{"field":"med","action":"increment","value":10}` |
| `community` | `add`, `remove` | one community string | `{"field":"community","action":"add","value":"65000:100"}` |
| `med` | `remove` | `null`; honored on an import chain only (RFC 4271 Section 5.1.4), so on an export chain the route fails | `{"field":"med","action":"remove","value":null}` |
| `aigp` | `set`, `increment`, `decrement` | a number from 0 to 4294967295; an increment or decrement of a route with no AIGP changes nothing | `{"field":"aigp","action":"increment","value":10}` |
| `origin` | `set` | `"igp"`, `"egp"` or `"incomplete"` | `{"field":"origin","action":"set","value":"egp"}` |
| `next-hop` | `set` | `"self"`, `"unchanged"`, `"auto"`, one IPv4 address, or one global IPv6 address (validated via `attribute.ValidateGlobalNextHop`); `"self"`, `"unchanged"`, and `"auto"` are egress-only and refused on an import chain | `{"field":"next-hop","action":"set","value":"192.0.2.1"}`, `{"field":"next-hop","action":"set","value":"2001:db8::1"}`, `{"field":"next-hop","action":"set","value":"self"}` |
| `large-community` | `add`, `remove` | one large community string | `{"field":"large-community","action":"add","value":"65000:1:2"}` |
| `extended-community` | `add`, `remove` | one extended community string, in the form the UPDATE event writes | `{"field":"extended-community","action":"add","value":"target:65000:100"}` |
| `as-path` | `prepend` | a count of local AS copies, 1 to 32 | `{"field":"as-path","action":"prepend","value":2}` |
| `as-path` | `remove` | `"private"` removes the private-use AS numbers; `"private-peer-as"` replaces each with the peer AS | `{"field":"as-path","action":"remove","value":"private"}` |
| `prefix` | `remove` | one announced unicast, multicast or labeled-unicast NLRI, in the shape the `prefix` field is sent: the prefix string, under ADD-PATH `{"prefix":...,"path-id":...}`, and for labeled unicast `{"labels":[[label,entry],...],"prefix":...}`, with `"path-id"` between them under ADD-PATH | `{"field":"prefix","action":"remove","value":"10.0.9.0/24"}` |
| `family` | `remove` | one family name | `{"field":"family","action":"remove","value":"ipv6/unicast"}` |

- A later filter of the chain is sent the value an earlier filter's sets
  left, not the received one.
- An increment or decrement starts from the route's value, or from
  `bgp defaults attribute` when the route carries none, and stays within 0 and
  4294967295. The changes fold in chain order and produce the same UPDATE
  bytes.
- The route fails under the filter's `on-error`, logged and counted, with none
  of its sets applied, when an entry names a field the filter did not declare,
  a field the chain's attachment does not let a filter set, or a field no BGP
  chain sets; when the action is not one the field takes; or when the value has
  the wrong shape. The other routes are judged on their own.
- A `prefix` remove needs only that the filter declares it reads `prefix`, and
  a `family` remove that it reads `family`. Each drops only what the filter
  was shown, so neither is a set the filter declares, and both work at a BGP
  attachment, which lets no filter set `prefix` or `family`.
- The `as-path`, `prefix` and `family` entries are intents Ze resolves with
  state the plugin does not hold: a prepend uses the local AS and the
  session's AS number width, `"private-peer-as"` the peer AS, a prefix remove
  drops the entry from the body NLRI and from MP_REACH_NLRI (an MP_REACH_NLRI
  left empty leaves the UPDATE), and a family remove drops that family's
  MP_REACH_NLRI and MP_UNREACH_NLRI (the body NLRI and withdrawn routes for
  `ipv4/unicast`). Prepends add up across the chain to at most 32. A labeled
  remove drops the entry whose prefix and whole label stack match, label
  field included (RFC 8277 Section 2.3). A prefix the route does not
  announce, one with host bits set, or a value whose shape names another
  kind of NLRI (a label stack for a unicast entry, a plain prefix for a
  labeled one) fails the route.
- `"action":"withdraw"` removes the route rather than only stopping it: on
  import the engine treats the route's announcements as withdrawn by the peer
  that sent them, so a version accepted earlier leaves the RIB; on export the
  route is withdrawn toward that destination. Every route of the UPDATE is
  withdrawn: one whose MP_REACH_NLRI and MP_UNREACH_NLRI name two families is
  withdrawn as two UPDATEs, one per family, because one UPDATE carries one
  MP_UNREACH_NLRI. Both generated withdrawals carry the original policy
  decision: import does not run the filter again on the attribute-free
  follow-up. The later filters of the chain are not called.
- A filter that declares no `reads` is never called: Ze has no field to send
  it, so every route the chain asks it to judge fails, and the chain treats
  the failure as `on-error` `reject` whatever the filter declared. Declare at
  least one field the filter reads, or `raw`.
- The route fails the same way when the answer carries `sets` beside `accept`,
  `reject` or `withdraw`.
- A filter that declares `raw` among its reads may answer `"action":"modify"`
  with a whole-body `raw` rewrite and no `sets`. A valid rewrite is terminal:
  the later filters of the chain are not called, the chain's final still
  decides the route, and the rewrite is sent in place of the received body.
  Before it can end the chain, Ze checks the UPDATE section framing and
  applies the receive path's mandatory RFC 9012 Section 13 tunnel checks and
  normalization. A malformed rewrite is a named member failure, logged and
  counted on a live run, under that filter's `on-error`: `reject` drops the
  route; `accept` discards the failed rewrite and continues to later members
  with the route unchanged. A dry run follows the same decisions and records
  the member failure without logging or counting it. The same failure rule
  applies when the filter did not declare `raw`, when the body is shorter than
  its two 2-octet length fields or a section extends beyond it, and when an
  earlier member already set a field: a rewrite made from the received body
  would discard that change. It also applies when a filter answers `raw` on a
  pass over a body that differs from the chain's input ("Filter Run Occasions").
- `teardown` on an import route closes the session; on export it is ignored
  and the action stands.
<!-- source: internal/component/bgp/policychain/external.go -- externalAnswer, applyExternalSets, rawAnswer -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- libraryCaller.CallFilter, runLibraryChain -->
<!-- source: internal/component/bgp/reactor/filter_chain.go -- decodeFilterRawOverride, filterRawTunnelEncap -->
<!-- source: internal/component/bgp/policychain/external.go -- judgeExternal, errExternalNoReads -->
<!-- source: internal/component/bgp/policychain/chain.go -- Chain.run, the import-only teardown -->
<!-- source: internal/component/bgp/policychain/chain.go -- rawOutcome -->
<!-- source: internal/component/bgp/policychain/external_intents.go -- applyASPathIntent, applyPrefixIntent, applyFamilyIntent -->
<!-- source: internal/component/bgp/policychain/external.go -- externalIntentsOfReads -->
<!-- source: internal/component/bgp/policychain/external_attributes.go -- applyAttributeSet, removeMED -->
<!-- source: internal/component/bgp/policychain/chain_overlay_attributes.go -- overlayAttributes -->
<!-- source: internal/component/bgp/policyview/fields_json.go -- appendOverlaid -->
<!-- source: pkg/plugin/rpc/types.go -- FilterSet, FilterSetAction -->

### Filter Run Occasions

An export chain calls a filter once for each route. Two fields of the filter's
declaration add occasions, and both default to false. Stage 1 refuses each one
on an import-only filter. The request does not name the occasion: the same
`filter-update` message arrives each time.

| Field | When the filter also runs | Which members run | What decides the route |
|-------|---------------------------|-------------------|------------------------|
| `readvertise` | A graceful-restart retention re-advertises its stale routes (the stale readvertise rail) | Only the external members that declare it. The route's `stale` metadata is set | A route that reaches the end of those members is sent: the chain's final is not read. A `raw` answer ends the run and the final decides it, so a chain whose final is reject withholds a raw answer where it would send a set answer |
| `judges-final` | The export chain rewrote the body, by a set or by a `raw` answer | Only the external members that declare it, in chain order | The answer of the pass replaces the answer of the chain. A route that reaches the end of the pass is accepted, because the chain's final already decided it. A `raw` answer, allowed only when the rewritten body equals the chain's input, ends the pass and the final decides it |

A member whose declaration Ze cannot read, because its plugin has gone or no
longer declares the filter, runs on both occasions and fails under
`on-error`. Whether it opted in is unknown, and it may be the filter that
withholds the route.

**The stale readvertise rail.** The rail takes its body from what Ze already
sent, so the route has passed the chain once. If the destination's export policy
changed after the route was sent, the policy of that first run no longer
applies. Ze then runs every member that does not declare `readvertise`, then the
chain's final, then the members that declare it over that result, with `raw`
holding the body the rail started from.

**The pass over a rewritten body.** The pass reads `raw` as the route the chain
received, and every other field from the rewritten body. A filter that declares
`raw` compares the two to see what the chain took off. The pass may reject,
withdraw or set. A raw answer is refused when the pass runs over a body that
differs from the chain's input, because it would discard the rewrite. The refusal
is a member failure under that filter's `on-error`. `show policy test` shows the
pass.

The pass protects a member's answer from a member that does not declare
`judges-final`. It does not protect that answer from a member that does: the
last one in chain order has the last word.

On the stale rail, a member must declare both fields to run in the pass, unless
the policy changed, in which case every member that declares `judges-final`
runs. The rail skips the pass when it has one member and that member is the
chain's only `judges-final` member, because it already ran last.

**What repeats.** A `judges-final` filter that ran in the chain runs again on
every rewritten route. A `readvertise` filter answers again on bytes it already judged when the route was
first sent. A filter that declares both can run more times than that on one
route.

**What a filter author makes safe to repeat.** The filter MUST answer correctly
on a route it already changed:

- A verdict MUST hold on the rewritten body, not only on the body the filter
  first saw. Read `raw` to see the route before the chain changed it.
- A set that adds to the route applies again. A `prepend` of the AS path in the
  pass doubles the copies. Compare first, or set a value that the second run
  leaves as it is.
- A side effect in the filter (a counter, a log line, a lookup) happens on each
  run, so it cannot count routes.
<!-- source: internal/component/bgp/policychain/chain.go -- Chain.run, readvertiseRuns, Readvertises, judgesFinalRuns, HoldsFinalJudge, RailEndsOnFinalJudge -->
<!-- source: internal/component/bgp/policychain/external.go -- ExternalRoute, errExternalRawAfterSets -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- runFinalJudges, runLibraryChain -->
<!-- source: internal/component/bgp/reactor/stale_readvertise_chain.go -- runStaleChain -->
<!-- source: internal/component/bgp/reactor/policy_dryrun_library.go -- runFinalJudges -->
<!-- source: internal/component/plugin/registry/filter_declaration.go -- JudgesFinal on an import-only filter -->

## Runtime RPCs (Plugin to Engine)

### Optional `network-instance` scoping and VRF-pinned endpoints

All 14 BGP engine RPCs and all 8 BGP callbacks carry an optional
`network-instance` string (`json:"network-instance,omitempty"`, 1..15 bytes
matching YANG `network-instance-label`). Omitting `network-instance` targets
the `default` network instance so default-instance wire messages keep their
exact bytes. Explicit `""`, `null`, non-string values, or invalid labels are
refused on JSON decode by `checkWireNetworkInstance`. In BGP events delivered
to VRF-aware plugins, non-default VRFs emit `"network-instance":"<vrf>"`
immediately after `"peer"` in JSON and `network-instance <vrf>` before
`peer-owner` in text; `default` omits the field.

Unmodified external plugins and ExaBGP scripts run inside a named VRF without
code changes when the operator pins their bus endpoint via
`bus { endpoint <name> { network-instance <vrf>; external { ... } } }`: the
daemon delivers only `<vrf>` events formatted with `omitInstance = true`
(omitting `network-instance`), stamps absent `network-instance` on inbound RPCs
with `<vrf>`, accepts explicit matching `"<vrf>"`, and refuses any other VRF
fail-closed (`doctor-plugin-request-refused`). Go plugins targeting named VRFs
directly use the `*InInstance` SDK methods (`UpdateRouteSelWithMetaResultInInstance`,
`ReleaseCachedInInstance`, `RouteMetricsInInstance`,
`RouteMetricsProspectiveInInstance`, `InjectWireRouteInInstance`,
`DispatchCommandInInstance`, `DispatchCommandResultInInstance`,
`DispatchCommandArgsInInstance`, `DispatchCommandArgsResultInInstance`,
`EmitEventInInstance`, `EmitEventAppliedInInstance`, `ClearIssueInInstance`)
and `sdk.Issue.NetworkInstance` / `rpc.*Input.NetworkInstance`.
<!-- source: pkg/plugin/rpc/network_instance.go -- NetworkInstanceLabelMax, ValidateNetworkInstance, checkWireNetworkInstance -->
<!-- source: pkg/plugin/sdk/sdk_engine.go -- UpdateRouteSelWithMetaResultInInstance, ReleaseCachedInInstance, RouteMetricsInInstance, InjectWireRouteInInstance, DispatchCommandInInstance, DispatchCommandArgsInInstance, EmitEventInInstance -->
<!-- source: pkg/plugin/sdk/sdk_emit_applied.go -- EmitEventAppliedInInstance -->
<!-- source: pkg/plugin/sdk/report.go -- Issue, ClearIssueInInstance -->
<!-- source: internal/component/plugin/server/endpoint_network_instance.go -- enforceEndpointNetworkInstance, enforceEndpointNetworkInstanceJSON -->

Full update-route result methods preserve explicit retained/suppressed admission
with zero announced routes, warning reasons and partial failure counts. The
legacy count methods keep their count/error answer. A missing receipt cannot
be inferred from zero counts; direct origination and control commands may
return explicit count-only results. See [Update-route results](https://github.com/ze-software/ze/blob/main/docs/architecture/api/process-protocol.md#update-route-command-and-admission-results)
for the numeric result fields and the separation from selected-output authority.

Plugins call the engine during runtime through these SDK methods:
<!-- source: pkg/plugin/sdk/sdk_engine.go -- UpdateRoute through DecodeUpdate -->
<!-- source: pkg/plugin/rpc/types.go -- plugin-to-engine runtime RPC input and output types -->
<!-- source: pkg/plugin/rpc/bridge.go -- BatchValidateResult -->

| Method | SDK method | Input | Output | Purpose |
|--------|------------|-------|--------|---------|
| `ze-plugin-engine:update-route` | `UpdateRoute`, `UpdateRouteWithMeta`, `UpdateRouteSel`, `UpdateRouteSelWithMeta` | `UpdateRouteInput` | `UpdateRouteOutput` | Send a route update |
| `ze-plugin-engine:forward-cached` | `ForwardCached` | `ForwardCachedInput` | None | Forward cached UPDATEs |
| `ze-plugin-engine:release-cached` | `ReleaseCached` | `ReleaseCachedInput` | None | Release cached UPDATEs |
| `ze-plugin-engine:relay-stored-route` | `RelayStoredRoute` | `RelayStoredRouteInput` | None | Relay stored routes |
| `ze-plugin-engine:select-routes` | `SelectRoutes` | `SelectRoutesInput` | `SelectRoutesOutput` | Join final selected-output writes for one captured destination session |
| `ze-plugin-engine:select-refresh` | `SelectRefresh` | `SelectRefreshInput` | `SelectRefreshOutput` | Join one enhanced marker on the same captured selected-output destination |
| `ze-plugin-engine:cancel-request` | Used by `SelectRoutes` cancellation | `CancelRequestInput` | `CancelRequestOutput` | Join an opt-in request on this connection |
| `ze-plugin-engine:route-install` | `RouteInstall` | `RouteInstallInput` | `RouteInstallOutput` | Install routes in the Loc-RIB of the table each entry names ([`table-id`](https://github.com/ze-software/ze/blob/main/docs/architecture/api/process-protocol.md#forked-route-install-route-install--route-remove)) |
| `ze-plugin-engine:route-remove` | `RouteRemove` | `RouteRemoveInput` | `RouteRemoveOutput` | Remove the plugin's own routes from the Loc-RIB of the table each entry names |
| `ze-plugin-engine:route-metrics` | `RouteMetrics`, `RouteMetricsInInstance`, `RouteMetricsProspective`, `RouteMetricsProspectiveInInstance` | `RouteMetricsInput` (mandatory `table-id`: `254` or `1000..1999`) | `RouteMetricsOutput` | Query recursive next-hop distances and Loc-RIB revision for the named `table-id` |
| `ze-plugin-engine:inject-wire-route` | `InjectWireRoute`, `InjectWireRouteInInstance` | `InjectWireRouteInput` (mandatory `table-id`: `254` or `1000..1999`) | None | Inject a raw BGP UPDATE into the named `table-id` (VRF-pinned external endpoints are restricted to their pinned instance's table) |
| `ze-plugin-engine:batch-validate` | `BatchValidate` | `BatchValidateInput` | `BatchValidateResult` | Submit route validation decisions |
| `ze-plugin-engine:metrics-publish` | `DeclareSubject`, `MetricsRegistry`, `SetMetricsInterval`, `FlushMetrics` | `MetricsPublishInput` | `MetricsPublishOutput` | Declare metrics and publish their changes, at the plugin's interval (`docs/plugin-development/metrics.md`). A new metric is a subject: `about`, `states` and `complete` carry it (`docs/architecture/api/process-protocol.md`, "Plugin metrics") |
| `ze-plugin-engine:report-issue` | `RaiseIssue`, `ClearIssue` | `ReportIssueInput` | None | Raise or clear a problem on the daemon's report bus, where `show doctor` reads it (`docs/architecture/api/process-protocol.md`, "Plugin problems") |
| `ze-plugin-engine:dispatch-command` | `DispatchCommand` | `DispatchCommandInput` | `DispatchCommandOutput` | Dispatch a command string |
| `ze-plugin-engine:dispatch-command-args` | `DispatchCommandArgs` | `DispatchCommandArgsInput` | `DispatchCommandOutput` | Dispatch a command and pre-tokenized arguments |
| `ze-plugin-engine:emit-event` | `EmitEvent`, `EmitEventApplied` | `EmitEventInput` | `EmitEventOutput` | Queue an event or join captured subscribers |
| `ze-plugin-engine:subscribe-events` | None | `SubscribeEventsInput` | None | Subscribe to events |
| `ze-plugin-engine:unsubscribe-events` | `UnsubscribeEvents` | None | None | Unsubscribe from events |
| `ze-plugin-engine:decode-nlri` | `DecodeNLRI` | `DecodeNLRIInput` | `DecodeNLRIOutput` | Decode NLRI through the registry |
| `ze-plugin-engine:encode-nlri` | `EncodeNLRI` | `EncodeNLRIInput` | `EncodeNLRIOutput` | Encode NLRI through the registry |
| `ze-plugin-engine:decode-mp-reach` | `DecodeMPReach` | `DecodeMPReachInput` | `DecodeMPReachOutput` | Decode MP_REACH_NLRI |
| `ze-plugin-engine:decode-mp-unreach` | `DecodeMPUnreach` | `DecodeMPUnreachInput` | `DecodeMPUnreachOutput` | Decode MP_UNREACH_NLRI |
| `ze-plugin-engine:decode-update` | `DecodeUpdate` | `DecodeUpdateInput` | `DecodeUpdateOutput` | Decode a BGP UPDATE |

### Batch validation decisions

Validators answering a received UPDATE event MUST pass the event's non-zero
message ID (`bgp.message.id` in JSON events, `StructuredEvent.MessageID` on
`DirectBridge`), together with paired `peer-owner` and `connection-id` for an
owned peer, in every `ValidationDecision` (and in optional trailing
`<msgID> <peerOwner> <connectionID>` arguments on `accept-routes` /
`reject-routes`). A decision carrying a non-zero message ID buffers ahead of
its UPDATE if the validator runs ahead of `bgp-adj-rib-in` ingestion.

A decision with `MsgID` zero is unversioned: it applies only to a pending or
installed route currently stored for that source. When no route is stored, it is
not buffered, is dropped, and is counted in `BatchValidateResult.Dropped`
(`dropped`) and in `show rib bgp | adj-rib-in | status` (`validation-decisions-dropped`);
any route arriving later resolves on its own verdict or the fail-open timeout.
<!-- source: pkg/plugin/rpc/bridge.go -- ValidationDecision, BatchValidateResult -->
<!-- source: pkg/plugin/sdk/sdk_engine.go -- BatchValidate -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_validation.go -- storeEarlyDecision, applyDecision -->

### Applied event completion

Use `EmitEventApplied` for lifecycle coordination that requires subscriber
application and declared deferred work. Supply a context deadline and release
locks the recipients need. A matching subscription on the emitter refuses the
operation before publication. Ordinary `EmitEvent` retains queue-only behavior.
<!-- source: pkg/plugin/sdk/sdk_emit_applied.go -- EmitEventApplied -->

The same `emit-event` RPC carries `await-applied: true` and `deadline-ms`.
Success requires `applied: true` and the exact request deadline. A failed or
canceled call can leave partial application. It cannot authorize source cleanup
or confirm downstream output. Resolve the named failure before retrying.
<!-- source: internal/core/ipc/yang/ze-plugin-engine.yang -- emit-event -->
<!-- source: internal/component/plugin/server/emit_event_applied.go -- emitEventApplied -->
### Selected output receipts

<!-- source: pkg/plugin/sdk/sdk_selected.go -- SelectRoutes -->
<!-- source: pkg/plugin/rpc/selected.go -- selected DTOs, outcomes and frame sizing -->

`SelectRoutes` is the selected-owner operation; `RelayStoredRoute` keeps its
existing source-owned behavior. Supply the destination's exact UP
`initial-replay` token as `destination-session`, a monotonic nonzero revision,
and native `key-nlri` advertisement bytes without the source ADD-PATH prefix.
The engine derives semantic identity through the registered family codec.

Use kind `1` with a received `StoredRoute` and engine-issued source receipt,
kind `2` with an admitted origin and origin receipt, or kind `3` for selected
absence. The engine authenticates these handles; sending a number does not
create authority. Received paths preserve original message/policy provenance
and the explicit ADD-PATH distinction, including path identifier zero. Stale
levels are `1` fresh, `2` stale and `3` LLGR; absence has no stale level.
The complete field and validation contract is in
[`Selected-route output`](https://github.com/ze-software/ze/blob/main/docs/architecture/api/process-protocol.md#selected-route-output).

Keep the input unchanged until return and bound each exchange by
`rpc.SelectRoutesExchangeSize(input) <= rpc.MaxMessageSize`. This reserves
both request and worst-case final answer; absence receipts can be larger than
their input. `SelectRoutesFrameSize` continues to measure the request alone.
Both transports return one ordered final receipt per route. Outcome `1`
records a physical announcement. Outcome `5` records an ordinary local
origin whose identical output remains installed at the requested revision.
Keep that route eligible for withdrawal and refresh. Outcomes `2` (suppressed)
and `3` (absent) confirm retirement; outcome `3` may also carry `refusal` `4`
when a route lacks a valid family key. Outcome `4` (stale revision) requires
reconciliation. Outcome `7` (refused) says that Ze cannot send this route to this
peer and has withdrawn the earlier version. Its `refusal` field gives the cause:
`1` size, `2` next hop, `3` build, `4` key. Do not send the route again until it
changes. Outcome `8` (retry) reports a transient per-route refusal that did not
end the session; keep that key pending and retry it later without holding up
sibling keys.
Success must follow final writer
completion. Never wait for a sent-event callback to finish the RPC: a lifecycle
callback may already hold that plugin delivery loop. An unsupported reactor
returns an error.

When the destination's session has ended, `SelectRoutes` and `SelectRefresh`
answer `failure-cause` `1` in place of their receipts. The Go SDK also returns
an error that answers `errors.Is(err, rpc.ErrSelectedSessionEnded)`. Whatever
was written to that session ended with it and you owe it nothing more, so send
it no retry. Do not
wait for the peer's DOWN event either: the engine can end a session before that
event reaches you, and the event can be waiting for the work you are doing.
Retry any other refusal, because the session can still be established.

`SelectRefresh` answers `failure-cause` `2` to a begin that came before Ze's
End-of-RIB for the family (`rpc.ErrEndOfRIBNotSent`). Nothing was sent. If you owe Ze a
session-ready report for this session, send it first: the End-of-RIB waits for it.
Then ask again.
<!-- source: pkg/plugin/rpc/selected_failure.go -- SelectedFailureSessionEnded, ErrSelectedSessionEnded -->

An `update-route` request bound to one destination session has a `failure-cause`
of its own. `1` says that the session ended, so send it no retry
(`rpc.ErrTargetSessionRetired`). `2` answers a BoRR that came before Ze's
End-of-RIB for the family (`rpc.ErrEndOfRIBNotSent`). The session is alive and
nothing was sent. Send no route and no EoRR for that refresh, keep it, and start
again with a BoRR after the End-of-RIB. `3` answers a held route that you offered
again for a refresh when an export filter with `on-error` `reject` gave no answer
(`rpc.ErrExportFilterUnanswered`). The route was neither sent nor withdrawn, and the
peer still holds it. Offer the other routes, but send no EoRR for that family: the
peer would remove the route there. The failure text names the filter to repair.

`4` and `5` answer a held route that you offered again and that Ze left alone. `4`
says that Ze is choosing a new route for the prefix, or that a newer message replaced
the route (`rpc.ErrRouteUnsettled`). Offer it again a little later. `5` says that the
neighbor that sent the route to Ze can no longer send it (`rpc.ErrRouteSourceEnded`).
Wait until your copy of the route is replaced or removed. In both cases go on with the
other routes, and send no EoRR for the family before each route is settled.

`4` and `5` speak for the whole request. If it named several routes, Ze may have sent
some of them, and `announced` does not say which. Offer all of them again: Ze sends a
route again only while the peer still holds the version you name.

The answer to a BoRR that you send with `peer-marker` can carry `last-update-id`. It is the
message ID of the last UPDATE that left on that session before the BoRR. If you build your
list of sent routes from sent events, apply the event with that ID, or a later one of the
session, before you read the routes for the refresh. Do not wait for it inside an event
handler. If it does not come, send no EoRR: the peer would remove the routes that you do
not know.

The answer to the offer of a held route can also carry `filter-timed-out`, with or without a
failure. It says that Ze waited 5 seconds for a filter that did not answer. Put
`skip-plugin-filters` with the boolean `true` in the `meta` of each later offer of the
same refresh. Ze then asks no plugin's filter for it, and each filter's own `on-error`
decides. Ze refuses the value on any request that is no offer of a refresh.
<!-- source: internal/component/bgp/plugins/cmd/update/replay_filters.go -- replayFiltersOf -->
<!-- source: pkg/plugin/rpc/update_route_result.go -- UpdateRouteFailureTargetRetired, UpdateRouteFailureEndOfRIBNotSent, UpdateRouteFailureFilterUnanswered, UpdateRouteFailureUnsettled, UpdateRouteFailureSourceEnded -->

Use `SelectRefresh` to bracket a selected replay on that same owner's stream.
Preserve the captured address, `peer-owner` and `destination-session`, and name
one negotiated family. Action `1` begins and action `2` ends the replay. Await
Begin, every final route receipt, then End. Send the route batches with
`SelectRoutesInput.Refresh` set to `true`, including when Begin reports that
enhanced markers were not negotiated. Ordinary announcements and policy
reoffers omit `refresh`. Measure each batch with its actual flag.
The marker receipt echoes those
identities and action; outcome `1` means the marker was written, while `2`
means enhanced markers were not negotiated. Outcome `3` means the session did
not negotiate the family: drop the refresh, send none of its routes and no End,
and do not retry it. A zero or missing receipt fails.
The receipt of Begin can carry `last-update-id`. It names the last UPDATE before the BoRR
that Ze did not write for your `SelectRoutes`, because you have the receipts of those. In
the answer to a `peer-marker` BoRR the member names the last UPDATE of any kind.
If you replay routes that you learn from sent events, apply that event first, and send no
End when it does not come.
This uses the effective selecting role and its existing update send grant;
it grants no right to send a normal refresh request. If our own OPEN advertised GR, Begin
requires this connection's actual completed EOR for that family.
<!-- source: pkg/plugin/sdk/sdk_selected_refresh.go -- SelectRefresh -->
<!-- source: pkg/plugin/rpc/selected_refresh.go -- SelectRefreshInput, SelectRefreshOutput -->

The SDK sets the absolute `deadline-ms` from the caller's context, capped at
thirty seconds per batch. When that context ends, the socket form sends
`cancel-request` for its original correlation ID and method, and joins the
remote handler and final writer before returning cancellation. The separate
cancellation receipt budget is five seconds. A broken transport or failed join
returns `rpc.CancellationUnsettledError`; report the unresolved destination
instead of treating it as settled. A cancellation during a partial request
write ends that connection. Typed handlers receive the caller's bounded
context and must also finish their writer before returning.

### System routing views

Each selected path's `ecmp` list retains the owning source of every member.
The optional member `protocol` is a registered name for an owner different from
the primary. Omission means the primary's protocol owns that member. Consumers
resolve supplied names from existing registrations and reject an unknown name.
The authority keeps same-target members with different owners until the
consumer applies each owner's FIB permission, then renders the target group.
Member ownership never changes the primary protocol credited with the prefix.
<!-- source: pkg/plugin/rpc/route_view.go -- RouteViewNextHop -->
<!-- source: internal/component/sysrib/projection_path.go -- projectionPath -->

The system RIB owns the `ze-sysrib` namespace. Its routing view transfers the
daemon's selected routes as values to either an internal or an external
consumer. The daemon remains the authority for route admission, import policy,
administrative distance and selection.
<!-- source: pkg/plugin/rpc/route_view.go -- routing-view values and method names -->
<!-- source: pkg/plugin/rpc/route_view_codec.go -- reply presence and atomic decoding -->
<!-- source: internal/component/sysrib/yang/ze-sysrib-api.yang -- native RPC schema -->

| Method | SDK method | Input/output types | Available |
|--------|------------|--------------------|-----------|
| `ze-sysrib:route-view-open` | `RouteViewOpen` | `RouteViewOpenInput` / `RouteViewOpenOutput` | Stage 2 and runtime |
| `ze-sysrib:route-view-read` | `RouteViewRead` | `RouteViewReadInput` / `RouteViewReadOutput` | Runtime |
| `ze-sysrib:route-view-candidates` | `RouteViewCandidates` | `RouteViewCandidatesInput` / `RouteViewCandidatesOutput` | Runtime |
| `ze-sysrib:route-view-distances` | `RouteViewDistances` | `RouteViewDistancesInput` / `RouteViewDistancesOutput` | Stage 2 and runtime |
| `ze-sysrib:route-view-publish` | `RouteViewPublish` | `RouteViewPublishInput` / `RouteViewPublishOutput` | Runtime |
| `ze-sysrib:route-view-close` | `RouteViewClose` | `RouteViewCloseInput` / `RouteViewCloseOutput` | Runtime |
<!-- source: pkg/plugin/sdk/sdk_route_view.go -- RouteViewOpen, RouteViewRead, RouteViewCandidates, RouteViewDistances, RouteViewPublish, RouteViewClose -->
<!-- source: internal/component/sysrib/register_route_view.go -- init -->
<!-- source: internal/component/sysrib/register_route_view_policy.go -- init -->
<!-- source: internal/component/sysrib/register_route_view_output.go -- init -->

`open` accepts an optional `reader`: `selected-feed` or `local-authority`.
An empty input selects `selected-feed`. The authenticated process generation owns
the returned session token. Subsequent requests carry that token and cannot choose
another plugin's identity. A selected page carries the server epoch, cursor, explicit
`snapshot`, `delta` or `reset` phase, and completion flag. The consumer MUST finish
the initial snapshot before forwarding and MUST discard its projection on reset.
An empty delta preserves the current projection.
An explicit reset can advance the cursor to a newer fenced marker. It clears
readiness and authorizes no forwarding. Older reset cursors remain invalid.
<!-- source: internal/component/sysrib/projection.go -- validateSequence, Apply -->

Each selected entry carries `table-id`, the route table that holds the route,
and one prefix in two tables is two entries: a consumer MUST key its projection
by table, family and prefix. `next-hop-table-id` on a path or an equal-cost next
hop names the table that next hop is looked up in, and its absence means the
route's own table. Every entry names its
table, `254` for the main one. A candidate request or a published entry without
`table-id` is refused.

A path with `stale` true is a route of the previous run of Ze that its source has
not selected again. A consumer MUST NOT program it while the kernel still holds
that route, and MUST program the path that comes without the key afterwards, even
when every other field is equal.
<!-- source: pkg/plugin/rpc/route_view.go -- RouteViewEntry, RouteViewPath, RouteViewNextHop -->

A refused publication does not by itself authorize reopening. For a benign
selected-feed retention reset, a subsequent read on the exact refused session
may return `rejected-publication`, a positive operation identity. The consumer
MUST require its exact refused operation and validate the complete Reset page
before rebuilding. The proof cannot carry entries, a snapshot or completion.
Omission grants no proof; explicit zero and null are invalid. The daemon
retains one fully validated refused batch, and only its exact operation,
cursor and values can repeat that proof. Malformed attempts, output delivery
errors and foreign or replaced leases cannot acquire it. Internal local readers
do not use selected-feed publication recovery.
<!-- source: pkg/plugin/rpc/route_view.go -- RouteViewReadOutput -->
<!-- source: pkg/plugin/rpc/route_view_codec.go -- RouteViewReadOutput.UnmarshalJSON -->
<!-- source: internal/component/sysrib/route_view_output.go -- provePublicationReset -->
<!-- source: internal/component/sysrib/route_view_worker_output.go -- publicationReset -->

`local-authority` requires an authenticated internal system RIB with direct access
to the daemon's Loc-RIB. It retains no selected snapshot or delta journal.
Its direct reader is ready at logical cursor zero. Distance acknowledgment follows
authoritative reselection and returns zero. Selected reads require reopening with
`selected-feed`. Both transports provide the same reader choices and refusals.
External system RIBs use `selected-feed`.
<!-- source: internal/component/sysrib/route_view.go -- open, read -->
<!-- source: internal/component/sysrib/route_view_feed.go -- synchronize, validateConsumed -->

Requests require every mandatory field even when its value is zero. `read`
requires explicit `cursor` and `wait-ms` fields. Candidate reads and publications
also require an explicit cursor. Unknown request fields and null mandatory
fields fail before the session changes. An omitted distance list remains empty.
<!-- source: pkg/plugin/rpc/route_view_input_codec.go -- routing-view input decoding -->

The complete request must fit `rpc.MaxMessageSize`, including its method and
correlation ID. `rpc.RouteViewRequestBudget` reserves the widest ID and the
method header. Direct calls enforce the same bound.
<!-- source: pkg/plugin/rpc/route_view_input_codec.go -- RouteViewRequestBudget -->

`read` accepts a record limit from 1 through 4096 and a wait from 0 through
1000 milliseconds. The producer MUST also keep the complete encoded reply within
`rpc.MaxMessageSize`; `rpc.RouteViewResultBudget()` reserves framing for the
widest correlation ID. The same bounds apply to Direct calls. A selected path
includes its protocol name and instance, resolved distance, recursive metric and
BGP/AIGP metadata, primary and equal-cost targets, labels, SID and repair target.
Presence flags preserve zero tags and zero AIGP. Protocol IDs local to a process
never cross this boundary.
The selected path requires non-null `protocol`, `instance`, `distance` and
`metric` fields. Explicit zero ranking values remain valid. A distance row
requires non-null `protocol` and `distance`, including an explicit zero distance.
Malformed values leave the current decoded value unchanged.
<!-- source: pkg/plugin/rpc/route_view_codec.go -- RouteViewPath.UnmarshalJSON, RouteViewDistance.UnmarshalJSON -->

Candidate scans use their own snapshot and cursor. Each entry is one prefix and
every path offered for it, its own equal-cost next hops, hidden paths and a present zero
tag. A candidate scan does not feed selection. `distances` carries a complete
protocol distance declaration and an ordered operation ID. Its acknowledgment
follows authoritative application and reselection.
<!-- source: internal/component/sysrib/route_view_candidates.go -- readCandidates -->
<!-- source: internal/component/sysrib/route_view_distances.go -- applyDistances -->

`publish` wraps the unchanged system `best-change` JSON with the consumed cursor
and operation ID. The consumer MUST retain this operation until acknowledgment.
The owner MUST fence stale generations before emission and return an identical
retry's acknowledgment without emitting twice. A newer completed read preserves
that original acknowledgment. A new operation requires the latest consumed cursor.
<!-- source: internal/component/sysrib/route_view_output.go -- publish -->

Each publication accepts at most 4096 changes. The JSON adapter refuses
an excess row before decoding the remaining rows. Device and gateway-zone names
must contain valid UTF-8 through both transports.
<!-- source: internal/component/sysrib/register_route_view_output.go -- routeViewDecodeOutputBatch, routeViewOutputRows -->
<!-- source: internal/component/sysrib/route_view_output.go -- routeViewValidateOutputTarget -->

Publication withdrawals retain an explicit empty `protocol` field. Device-only
`ecmp-paths` and `backup` members retain an explicit empty `next-hop` and name
their `interface`. The publication schema accepts these existing event values.
Add and update still require a registered protocol, and each member requires a
gateway or interface. Selected-view addresses keep their nonempty address type.
<!-- source: internal/component/sysrib/events/events.go -- BestChangeEntry, ECMPPath -->
<!-- source: internal/component/sysrib/yang/ze-sysrib-api.yang -- route-view-publish, publication-member, next-hop -->
<!-- source: internal/component/sysrib/route_view_output.go -- routeViewValidateOutputEntry -->

`close` fences the session and releases its readers and pinned values before
acknowledgment. Its cleanup withdraws only owned prefixes, in separate family
batches of at most 4096 entries. Every emitted batch retains independent storage.
A failed withdrawal keeps its ledger entries and blocks replacement until retry
succeeds. Fencing releases the retained publication, and successful cleanup
releases the empty ledger.
<!-- source: internal/component/sysrib/route_view.go -- cleanupLocked -->
<!-- source: internal/component/sysrib/route_view_output.go -- withdraw -->

### Owned interface devices and firewall tables

A plugin compiled into ze that owns kernel state asks the interface and firewall
components to create it, so the same calls work internal and forked. Only a
plugin that granted itself device name prefixes (`iface.MustGrantOwnedDeviceNames`)
or reserved table names (`firewall.MustReserveTableNames`) from its `init()` is
accepted. A plugin built outside the ze binary cannot make either declaration,
so every call it makes is refused. The owner is the plugin's authenticated
name: a forked plugin MUST be declared under its registry name.
<!-- source: pkg/plugin/sdk/sdk_owned_devices.go -- OwnedBridgesReplace, OwnedLinkCreate, OwnedLinkRemove -->
<!-- source: pkg/plugin/sdk/sdk_firewall_tables.go -- FirewallTablesReplace -->

| Method | SDK method | Input/output types | Available |
|--------|------------|--------------------|-----------|
| `ze-iface:owned-bridges-replace` | `OwnedBridgesReplace` | `OwnedBridgesReplaceInput` / `OwnedBridgesReplaceOutput` | Stage 2 and runtime |
| `ze-iface:owned-link-create` | `OwnedLinkCreate` | `OwnedLinkCreateInput` / `OwnedLinkCreateOutput` | Stage 2 and runtime |
| `ze-iface:owned-link-remove` | `OwnedLinkRemove` | `OwnedLinkRemoveInput` / `OwnedLinkRemoveOutput` | Stage 2 and runtime |
| `ze-firewall:tables-replace` | `FirewallTablesReplace` | `FirewallTablesReplaceInput` / `FirewallTablesReplaceOutput` | Stage 2 and runtime |
<!-- source: pkg/plugin/rpc/owned_devices.go -- MethodOwnedBridgesReplace, MethodOwnedLinkCreate, MethodOwnedLinkRemove -->
<!-- source: pkg/plugin/rpc/firewall_tables.go -- MethodFirewallTablesReplace -->

The bridge and table calls replace the caller's complete set; an empty set
withdraws everything the caller holds. `FirewallTablesReplace` carries its
tables as a firewall config section, `{"firewall":{"table":{...}}}`, the form
the operator's firewall config takes. `OwnedLinkCreate` names the target
network namespace by a process id and that namespace's inode number together,
and is refused when they disagree.

The three interface calls answer with the kernel's outcome: the bridge set is
reconciled and the link is created before the call returns. `OwnedLinkCreate`
answers the host end's name, built from the plugin's first granted prefix, the
bridge's interface index and the slot. The peer end is created inside the
namespace with its name, hardware address and MTU, then given its addresses,
set up, and given one default route per gateway. A refused bridge set or link
changes nothing: the previous bridge set stays in place, and a link that fails
part way is deleted. When the plugin's process ends, the bridges and links it
declared are withdrawn and their devices deleted.

`FirewallTablesReplace` also answers with the kernel's outcome: the tables are
validated as an operator's firewall config is, registered under the plugin's
name and reconciled with every other owner's tables, the operator's included,
before the call returns. The answer names the kernel tables the plugin now
contributes. A refused set changes nothing: the previous set stays registered,
and Ze applies it again only when the kernel can hold another one. A config commit leaves contributed tables in
place, the tables of a plugin process that ended are withdrawn, and the
firewall's orderly stop removes them with every other Ze table
(`docs/architecture/api/process-protocol.md`, "Owned interface devices and
firewall table contribution").
<!-- source: internal/component/iface/owned_bridge_link.go -- ReplaceOwnedBridges, CreateOwnedLink, WithdrawOwnedDevices -->
<!-- source: internal/component/firewall/contribution.go -- replaceContributedTables, withdrawContributedTables -->

### Synchronous MPLS FIB label installation (`ze-plugin:mpls-fib-apply`)

Plugins that allocate and terminate MPLS labels across both in-process
DirectBridge and forked TLS transports (such as `bgp-rib` for L3VPN PE VRF
egress `OpPop` labels) install, remove, and replay MPLS forwarding entries
synchronously via `ze-plugin:mpls-fib-apply`, gated on bus send message
`mpls-fib:entry`. Every entry is validated via `mplsfib.ValidateEntry`
(including 20-bit label bounds `0..1048575`, nonzero `source`, valid `fec` and
`next-hop` literals, and disallowing replay mixing or extra fields on
`remove-label-source`) before touching the engine event bus, and the RPC returns
`{"applied": <count>}` only after the active data-plane writer (`fib-kernel` or
`fib-vpp`) acknowledges the batch. If no writer acknowledges or any entry fails,
the RPC fails closed with an error.

| SDK method | Wire RPC | Purpose |
|------------|----------|---------|
| `ApplyMPLSEntries` | `ze-plugin:mpls-fib-apply` | Install or remove a batch of `MPLSFIBEntry` values synchronously |
| `ApplyMPLSReplayEntries` | `ze-plugin:mpls-fib-apply` | Re-apply active MPLS entries tagged with a nonzero `replay-token` from `(mpls-fib, replay-request)` |
| `RemoveMPLSLabelSource` | `ze-plugin:mpls-fib-apply` | Retire all retained swap/pop labels for a nonzero `source` |
<!-- source: pkg/plugin/rpc/mplsfib.go -- MethodMPLSFIBApply, MPLSFIBEntry, MPLSFIBApplyInput, MPLSFIBApplyOutput -->
<!-- source: pkg/plugin/sdk/mplsfib.go -- Plugin.ApplyMPLSEntries, Plugin.ApplyMPLSReplayEntries, Plugin.RemoveMPLSLabelSource -->
<!-- source: internal/component/plugin/server/dispatch_mpls.go -- Server.opMPLSFIBApply -->
<!-- source: internal/component/plugin/server/bus_op_gate.go -- busMsgMPLSFIBEntry -->
<!-- source: internal/component/plugin/server/dispatch_registry.go -- engineOps -->

### Interactive command sessions

Commands declared with `"interactive": true` and `"interactive-one-shot": "bounded"`
use seven RPC methods instead of `execute-command`:

| Direction | Method | Fields |
|-----------|--------|--------|
| Engine -> Plugin | `ze-plugin-callback:interactive-open` | Request: `session-id`, `command`, `args` (optional), `caller`, `surface`, `remote-address` (optional, max 128 bytes), `terminal` (optional `{term, cols, rows}`). Reply: `idle-timeout-seconds` (`30..86400`), `absolute-timeout-seconds` (`60..86400`) |
| Engine -> Plugin | `ze-plugin-callback:interactive-input` | `session-id`, `data` (standard strict base64, `1..16384` raw bytes), `eof` (optional bool; empty `data` allowed only when `eof` is true) |
| Engine -> Plugin | `ze-plugin-callback:interactive-resize` | `session-id`, `cols` (`1..1000`), `rows` (`1..1000`) |
| Engine -> Plugin | `ze-plugin-callback:interactive-signal` | `session-id`, `signal` (from the closed signal set below) |
| Engine -> Plugin | `ze-plugin-callback:interactive-close` | `session-id`, `reason` (from the closed end-reason set below) |
| Plugin -> Engine | `ze-plugin-engine:interactive-output` | `session-id`, `stream` (from the closed stream set below), `data` (standard strict base64, `1..16384` raw bytes) |
| Plugin -> Engine | `ze-plugin-engine:interactive-exit` | `session-id`, `exit-status` (optional int), `signal` (optional string from the closed signal set), `reason` (from the closed end-reason set). `exit-status` and `signal` cannot both be set |

**Closed sets** (validated strictly on both sides; unknown values are refused):

| Field | Accepted values |
|-------|-----------------|
| `stream` | `pty`, `stdout`, `stderr` |
| `signal` | `HUP`, `INT`, `QUIT`, `TERM`, `KILL`, `USR1`, `USR2`, `WINCH`, `STOP`, `CONT` |
| `reason` | `exited`, `signaled`, `client-closed`, `idle-timeout`, `absolute-timeout`, `daemon-stopping`, `plugin-stopped`, `operator-closed`, `container-stopped`, `error` |
| `interactive-one-shot` | `bounded` |

All interactive messages must be single compact JSON lines with no embedded CR
or LF, no unknown fields, and no trailing tokens (`DecodeInteractiveMessage`).
Raw data chunks are capped at `1..16384` bytes (`InteractiveChunkMinBytes`..`InteractiveChunkMaxBytes`),
and senders wait for each chunk's acknowledgment before sending the next.
See [process-protocol.md](https://github.com/ze-software/ze/blob/main/docs/architecture/api/process-protocol.md#interactive-command-session-rpc-messages)
for session ownership, `DirectBridge` lifetime, and plugin-stop teardown.
<!-- source: pkg/plugin/rpc/interactive.go -- InteractiveOpenInput, InteractiveOpenOutput, InteractiveInputInput, InteractiveResizeInput, InteractiveSignalInput, InteractiveCloseInput, InteractiveOutputInput, InteractiveExitInput, ValidateInteractiveStream, ValidateInteractiveSignal, ValidateInteractiveEndReason, ValidateInteractiveOneShot, ValidateInteractiveDimensions, EncodeInteractiveChunk, DecodeInteractiveChunk, DecodeInteractiveMessage -->
<!-- source: pkg/plugin/rpc/types.go -- MethodInteractiveOpen, MethodInteractiveInput, MethodInteractiveResize, MethodInteractiveSignal, MethodInteractiveClose, MethodInteractiveOutput, MethodInteractiveExit -->
<!-- source: internal/component/plugin/stage1/stage1_validators.go -- ValidateInteractiveDecls -->

## Message Flow Example

```
Plugin                                             Engine
   |                                                  |
   |  STAGE 1: declare-registration                   |
   |-- #1 ze-plugin-engine:declare-registration {...}->|
   |<- #1 ok ---------------------------------------- |
   |                                                  |
   |  STAGE 2: configure                              |
   |<- #1 ze-plugin-callback:configure {...} ---------|
   |-- #1 ok ---------------------------------------->|
   |                                                  |
   |  STAGE 3: declare-capabilities                   |
   |-- #2 ze-plugin-engine:declare-capabilities {...}->|
   |<- #2 ok ---------------------------------------- |
   |                                                  |
   |  STAGE 4: share-registry                         |
   |<- #2 ze-plugin-callback:share-registry {...} ----|
   |-- #2 ok ---------------------------------------->|
   |                                                  |
   |  STAGE 5: ready                                  |
   |-- #3 ze-plugin-engine:ready {...} -------------->|
   |<- #3 ok ---------------------------------------- |
   |                                                  |
   |  RUNTIME: event delivery                         |
   |<- #42 ze-plugin-callback:deliver-batch {...} ----|
   |-- #42 ok ---------------------------------------->|
   |                                                  |
   |  RUNTIME: plugin sends route update              |
   |-- #4 ze-plugin-engine:update-route {...} -------->|
   |<- #4 ok {"announced":1,"withdrawn":0} ---------- |
   |                                                  |
   |  RUNTIME: command execution                      |
   |<- #43 ze-plugin-callback:execute-command {...} ---|
   |-- #43 top doc 0: 0: ---------------------------->|  head: doc, no envelope,
   |                                                  |  no column names
   |-- #43 row 26:{"running":true,"peers":1} -------->|  26 BYTES of payload
   |-- #43 end 1 0 0: ------------------------------->|  1 produced, 0 rejected,
   |                                                  |  no message
   |                                                  |
   |  REMOVAL: bye                                    |
   |<- #99 ze-plugin-callback:bye {"reason":"..."} ---|
   |-- #99 ok ---------------------------------------->|
   |  (plugin exits)                                  |
```

A daemon stop sends no `bye`: the engine closes the connection, and the
plugin's `Run` returns nil (`docs/architecture/api/process-protocol.md`,
"Shutdown").

## Error Handling

**Stage errors:** If any stage RPC fails (error response or timeout), the SDK returns
an error from `Run()` with context like `"stage 1 (declare-registration): ..."`.
<!-- source: pkg/plugin/sdk/sdk.go -- Run -->

**Runtime errors:** Callback handlers return errors via `#<id> error {"code":"...","message":"..."}`.
Unknown methods are rejected with `"unknown method: <method>"` under the code
`no-handler`, and a command sent to a plugin that set no command handler gets the
same code. The code says that no code of the plugin ran. For a command, the operator
is told that the plugin registered it and cannot run it. A plugin written without
the SDK answers the same code for a method it does not serve.
<!-- source: pkg/plugin/sdk/sdk_dispatch.go -- eventLoop, bridgeEventLoop -->

**Connection errors:** When the SDK is waiting for a callback, the engine
closes the socket to signal a clean shutdown. Canceling `Run` also stops the
loop cleanly when that cancellation interrupts a synchronous callback reply.
A reply that fails to write while `Run` is still active returns an error,
including when the peer disconnects during the callback.

All calls and replies of your plugin share one connection. One write that times out,
because Ze did not read, ends that connection for all of them. `Run` then returns an
error that wraps `os.ErrDeadlineExceeded` and says that a write did not end in time.
Exit with a non-zero status then, as for any other error of `Run`.

Keep reading while your handlers work: when your plugin does not take a whole message
within the time Ze has for it, 30 seconds at most, Ze closes the connection without a TLS
close alert, so your TLS library can report an unexpected end instead of a clean one.
<!-- source: pkg/plugin/rpc/write_cancel.go -- Conn.armWriteCancellation, closeWithoutAlert -->

A call whose context ends before its message is written costs nothing. It returns an
error that `errors.As` finds as `*rpc.NotSentError`, Ze has seen nothing of it, and you
can send it again on the same connection. A deadline that passes while the message is
being written leaves the write at least one second to end.
<!-- source: pkg/plugin/sdk/sdk_dispatch.go -- eventLoop, connectionEnd, isConnectionClosed -->
<!-- source: pkg/plugin/rpc/write_cancel.go -- NotSentError, writeInterruptGrace -->
<!-- test: pkg/plugin/sdk/sdk_write_expiry_test.go TestRunNamesTheWriteTimeout -->

**Config reload errors and risk warnings:** `config-verify` and `config-apply` return structured results
with `{"status":"ok"}` or `{"status":"error","error":"..."}`. A plugin with no
`OnConfigVerify` handler accepts at config-verify. A plugin that registered neither
`OnConfigApply` nor `DeclareAppliesNothing` answers both with an error naming the
plugin and the roots, so the reload is refused rather than accepted and ignored
(handlers.md, "A plugin with no apply handler").

Plugins that want to inspect the committing session origin and hub-resolved
`session-route` during verification register `OnConfigVerifyWithContext` or
`OnConfigOperationVerifyWithContext` instead of the legacy callback. Both receive
an optional `*rpc.VerifyOrigin` and return optional `[]rpc.VerifyWarning` rows
(`code`, `severity`, `subject`, `message`, `fix`). `composeCapabilityVerify`
preserves `Warnings` alongside candidate `Capabilities`. Legacy `OnConfigVerify`
handlers remain compatible and emit zero warnings. Warnings with severity
`"risk"` hold a plain remote `commit now` behind `commit confirmed <seconds>`,
`commit monitored <seconds>` or `commit now force`; direct ACL and VRF lockouts checked by
`sourceaccess.CheckCommitLockout` remain hard-gated on `commit confirmed`.
Unknown severities are normalized to `"info"` and logged.

`route-protocol` of `session-route` is the protocol that owns the route, such as
`static`. When it is absent, the owner is unknown, and a check judges the change as if
the route were its own. `vrf` names the network instance that holds the route, and is
absent for the default one. In Go, `VerifyOrigin.SessionRouteFor(<protocol>)` applies the
first rule. When `egress-interface`, `next-hop` or `route-prefix` is absent, it is unknown
too: judge everything that can carry the session, and say in the warning that it may.
`SessionRouteFor` answers whether the protocol can own the route now. A plugin that can add a
better route checks that too, whatever protocol owns the route, as static does. Never put a
configured value in a warning, because it can be a secret.
<!-- source: pkg/plugin/rpc/session_route.go -- VerifyOrigin.SessionRouteFor -->
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnConfigVerify, OnConfigApply, initCallbackDefaults, configVerifyCallback, refuseConfigApply -->
<!-- source: pkg/plugin/sdk/config_verify_context.go -- OnConfigVerifyWithContext, OnConfigOperationVerifyWithContext -->
<!-- source: pkg/plugin/rpc/types.go -- VerifyOrigin, SessionRoute, VerifyWarning -->

## Batched Event Delivery

Events are batched for efficiency. The engine collects pending events from a per-process
channel, JSON-quotes each one, and sends them in a single `deliver-batch` RPC.
<!-- source: pkg/plugin/rpc/batch.go -- WriteBatchFrame -->

```
#42 ze-plugin-callback:deliver-batch {"events":["<json-event-1>","<json-event-2>",...]}
#42 ok
```

The SDK unpacks the batch and dispatches each event to the `OnEvent` handler individually.
Both `deliver-event` and `deliver-batch` handlers are registered in the callback map
when `OnEvent` is called.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnEvent -->

For internal plugins with an active `DirectBridge`, event delivery bypasses the callback
channel entirely: `bridge.DeliverEvents(events)` calls the `onEvent` handler directly
(hot path). The callback channel is only used for non-event callbacks (execute-command,
config-verify, etc.) and bye.
<!-- source: pkg/plugin/sdk/sdk.go -- Run, bridge activation -->

### The routing table of a redistributed route

A plugin that offers its routes to `redistribute` emits a `RouteChangeBatch` as its
`route-change` event. Each entry MUST state the routing table of the route in `Table`. The
main table is `254`. State it on each announcement, each replay and each withdrawal. A
withdrawal removes the route of the table it states, and no other.

Table `0` names no table, and it is not another name for the main table. Ze gives such an
entry to no destination and reports `doctor-redistribute-no-table`, with the name of the
source and the first route it dropped.
<!-- source: internal/core/redistevents/events.go -- RouteChangeEntry.Table -->
<!-- source: internal/plugins/redistribute/table_diagnostic.go -- reportNoTable -->
<!-- test: internal/plugins/redistribute/table_scope_test.go TestRedistributionMainTableIsOneTable -->

### Original accepted redistribution records

`OnOriginAdmissionLookup` registers a read-only handler before `Run`. Stage 1
derives its support bit. The callback works through the typed bridge and the
same framed public RPC, independently of an ordinary command that awaits it.
<!-- source: pkg/plugin/sdk/sdk_origin_admission_lookup.go -- OnOriginAdmissionLookup, startOriginAdmissionLookupWorker -->

Answer only from the original published accepted record. Echo the requested
ID, canonical family and prefix, concrete peer and owner, and operation.
Missing or stale records return an error. A retiring record answers only its
exact withdrawal. Explicit peer scope, BGP class and distance presence prevent
missing values from acquiring a different meaning.
<!-- source: pkg/plugin/rpc/origin_admission_lookup.go -- OriginAdmissionLookupOutput, OriginAdmissionSnapshot, Validate -->

The original source metric differs from optional transformed wire MED. Zero
distance and initial rule generation are valid explicit facts. Transfer output
ownership to the SDK, including communities. The handler MUST honor its context,
perform no engine call or I/O, and read no election state under a blocking lock.
<!-- source: pkg/plugin/rpc/origin_admission_lookup.go -- OriginAdmissionSnapshot -->
<!-- source: pkg/plugin/sdk/sdk_origin_admission_lookup.go -- OriginAdmissionLookupHandler -->

A read deadline ends work, not the healthy connection. The SDK sends a refusal
within a fresh bounded process budget. Stop still cancels replies, and a real
writer failure still closes the connection. A snapshot permits at most 65535
communities, as declared by both Go validation and YANG.
<!-- source: pkg/plugin/sdk/sdk_origin_admission_lookup.go -- answer -->
<!-- source: pkg/plugin/rpc/origin_admission_lookup.go -- OriginAdmissionCommunityMax, Validate -->
<!-- source: internal/core/ipc/yang/ze-plugin-callback.yang -- origin-admission-snapshot -->

A successful lookup grants no origination or send authority. The engine caller
keeps the original process connection and separately verifies publisher,
accepted lifetime, actual grants and route build. The complete value contract
is in [the process protocol](https://github.com/ze-software/ze/blob/main/docs/architecture/api/process-protocol.md#original-redistribution-admission-lookup).
<!-- source: internal/component/plugin/ipc/origin_admission_lookup.go -- SendOriginAdmissionLookup -->

### Scoped origin intake

`OnOriginIntake` registers an optional mutation handler for a deciding plugin
before `Run`. Each call carries owned original local-build data and an
engine-issued receipt for one concrete peer.
<!-- source: pkg/plugin/rpc/origin_intake.go -- OriginIntakeInput and ValidateOriginIntakeOutput -->

An accepted loser returns the full update-route result with an explicit
retained receipt and zero `Announced`. A missing result or bare zero is not
acceptance. A removal returns its completed command count.
<!-- source: pkg/plugin/rpc/origin_intake.go -- OriginIntakeInput and ValidateOriginIntakeOutput -->

The handler MUST serialize exact source/key/scope mutations and refuse older
generations. It MUST honor cancellation and join every mutation and writer
barrier before it returns. The SDK provides a separate bounded worker.
`CurrentSelection` remains read-only and can run during engine calls from intake.
<!-- source: pkg/plugin/sdk/sdk_origin_intake.go -- OnOriginIntake and joined worker -->

The callback has both a typed slot and the same framed public RPC. Cancellation
joins the handler and response attempt before settlement. The complete value,
authority boundaries and activation dependencies are documented in
[the process protocol](https://github.com/ze-software/ze/blob/main/docs/architecture/api/process-protocol.md#mutating-local-origin-intake).
<!-- source: internal/component/plugin/ipc/origin_intake.go -- SendOriginIntake -->
<!-- source: pkg/plugin/sdk/sdk_origin_intake.go -- answer, runCancellations -->

The original `source-context` belongs to the engine. A reader decodes original
AS-path bytes only when `as-path-known` is true and uses `as-path-asn4` for their
width. A reader keeps bytes with unknown encoding opaque.
<!-- source: internal/component/bgp/reactor/origin_intake.go -- originIntakeValue -->

If a configured owner has not completed registration and startup, the engine
refuses origination. A known live legacy owner keeps direct origination, as
does a peer without an ordinary deciding owner.
<!-- source: internal/component/plugin/server/origin_intake.go -- OriginIntakeOwnerOf -->

The selected-origin writer reconstructs the issued build and uses the existing
export and socket writer.
<!-- source: internal/component/bgp/reactor/selected_origin.go -- selectOrigin -->
<!-- source: internal/component/bgp/reactor/selected_flush.go -- writeSelected -->

No in-tree provider currently enables this optional callback. Runtime activation
still requires the origin domain and its lifecycle barriers, plus a RIB candidate
provider. Configured and redistributed producers must preserve their original
source provenance before Ze can advertise origin arbitration.
<!-- source: internal/component/bgp/reactor/reactor.go -- Reactor.originReceipts -->
<!-- source: internal/component/bgp/reactor/origin_receipt.go -- newOriginReceiptStore -->
<!-- source: internal/component/bgp/reactor/origin_intake.go -- originBatchProducer, offerOriginToPeer -->
