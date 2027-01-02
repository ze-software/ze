# Ze IPC Protocol Specification

**Status:** Canonical reference for Ze inter-process communication

---

## Overview

Ze uses correlated, bidirectional RPC between the engine and plugins. Every
request carries a `uint64` ID and receives an `ok` or `error` response. The same
connection carries engine callbacks and plugin-to-engine requests.
<!-- source: pkg/plugin/rpc/conn.go -- Conn -->
<!-- source: pkg/plugin/rpc/mux.go -- MuxConn.readLoop -->

---

## Concepts

### Subsystems

A **subsystem** is a protocol component that follows the ZE API for plugin communication:

| Subsystem | Description |
|-----------|-------------|
| `bgp` | BGP protocol subsystem |
| `rib` | RIB subsystem (protocol-agnostic) |
| Future | `bmp`, `rpki`, etc. |

### Event Subscription

Plugins declare their receive messages in Stage 1. The engine activates these
subscriptions at ready. A wire client can also call `ze-plugin-engine:subscribe-events` after startup. Structured event delivery
identifies each event by `rpc.EventKind`, including `EventKindUpdateFiltered`
(`"update-filtered"`) for pre-policy route-server client UPDATE retention
(RFC 7947 Section 2.1).
<!-- source: pkg/plugin/rpc/enums.go -- EventKind, EventKindUpdateFiltered -->
<!-- source: internal/component/plugin/server/bus_catalog.go -- registerReceiveDeclarations -->
<!-- source: pkg/plugin/rpc/types.go -- SubscribeEventsInput -->
<!-- source: pkg/plugin/sdk/sdk.go -- Plugin.Run -->
<!-- source: pkg/plugin/rpc/types.go -- ReadyInput -->

### Plugin-Provided Commands

Plugins register command paths in `ze-plugin-engine:declare-registration`.
The engine command dispatcher invokes the registered callback.

Engine provides reactor methods, and plugins register commands that use them.

The same message carries a `pipes` list. Each `PipeDecl` names a pipe word for
one of that plugin's own commands, with the command path, the name and its
description, and exactly one of two fields. An `expansion` makes it a pipe
alias, the operator chain the name stands for, which the engine parses once, at
registration. An `argument` (`none`, `optional`, `text`, `count`, `fields` or
`path`) makes it a pipe operation the plugin's handler runs: the engine records
it among the command's own operations and hands it to the handler in the `pipe`
list of `execute-command`, `"pipe":[{"name":"top-talkers","args":["5"]}]`,
absent when the line declared none. An entry with both fields, or neither, is
refused by name, and the engine refuses the whole list when one entry is wrong.

Each command entry also carries an optional `shape`, `columns` and
`address-fields`. They say what the command's answer holds, so the CLI refuses
an operator the answer cannot support before the command runs.

The engine validates the three fields against a closed set and a bound at
registration. One wrong entry refuses the whole list. See
`docs/architecture/api/process-protocol.md` for the fields and their bounds.

An entry with `"instance":true` says that the command answers in a network instance.
The engine then names the instance and its route table in `execute-command`, and
refuses such a line for any other command. See
`docs/architecture/api/process-protocol.md`, "Command Execution".
<!-- source: pkg/plugin/rpc/types.go -- CommandDecl.Instance, ExecuteCommandInput.Instance -->

The same message carries `failure-policy`, which is what the plugin asks the
engine to do when the plugin fails: `restart`, `ignore` or `fatal`. Omitting it
is read as `ignore`, and a fourth spelling fails the whole registration. See
`docs/architecture/api/process-protocol.md`, "Failure-Policy Declaration".
<!-- source: pkg/plugin/rpc/enums.go -- FailurePolicy -->
<!-- source: pkg/plugin/rpc/types.go -- PipeDecl, CommandDecl, DeclareRegistrationInput -->
<!-- source: internal/component/plugin/stage1/stage1_validators.go -- ValidatePipeDecls, ValidateShapeDecls -->
<!-- source: internal/component/plugin/server/startup.go -- registerPluginPipes, registerPluginShapes -->

### Authoritative routing values

The system RIB's six `ze-sysrib:route-view-*` methods use the existing RPC
framing. Public `RouteView*Input` and `RouteView*Output` values carry sessions,
cursors, bounded selected pages, candidate snapshots, distance declarations and
forwarding acknowledgments. Selected paths carry registered protocol names,
presence bits and owned forwarding metadata. Every selected entry, published
entry and candidate request names its route table in `table-id`, 254 for the main
table, and one that names none is refused. Process-local IDs and borrowed
Loc-RIB storage do not cross the connection.
<!-- source: pkg/plugin/rpc/route_view.go -- RouteViewPath, RouteViewNextHop, RouteViewReadOutput, RouteViewEntry, RouteViewCandidatesInput -->

These methods return ordinary `ok` or `error` responses. They do not use the
command record-answer format. Request and result budgets include framing
overhead, and Direct callers enforce the same limits. The
[process protocol](process-protocol.md#system-routing-views) defines admission,
reset and acknowledgment rules.
<!-- source: pkg/plugin/sdk/sdk_route_view.go -- routeViewResult -->
<!-- source: pkg/plugin/rpc/route_view_input_codec.go -- RouteViewRequestBudget -->
<!-- source: pkg/plugin/rpc/route_view.go -- RouteViewResultBudget -->

A selected Reset may carry the optional positive `rejected-publication`
operation. It proves that the same lease refused that validated publication
before emission; it is not a publication acknowledgment. Consumers validate
the exact operation and reset page before reconstruction. The ordinary error
response remains unchanged, and its human-readable text grants no recovery.
<!-- source: pkg/plugin/rpc/route_view.go -- RouteViewReadOutput -->
<!-- source: internal/component/sysrib/route_view_worker_output.go -- publicationReset -->

### Message Cache

The engine exposes separate SDK RPCs for cached and stored UPDATEs:

- `ze-plugin-engine:forward-cached` forwards cached UPDATE IDs.
- `ze-plugin-engine:release-cached` releases cached UPDATE IDs.
- `ze-plugin-engine:relay-stored-route` relays routes that a plugin stores.
<!-- source: pkg/plugin/rpc/types.go -- MethodForwardCached, MethodReleaseCached, MethodRelayStoredRoute -->

---

## Plugin Transports

`rpc.Conn` supports one socket for both directions, separate read and write
connections, or standard input and standard output. All transports use the same
plugin RPC frames. `NewConn` / `NewFrameReader` enforce `MaxMessageSize` (16 MiB);
callers that need a tighter inbound line bound (such as the managed fleet hub
listener) use `NewConnWithMaxRead` / `NewFrameReaderMax`, returning an error
wrapping `ErrMessageTooLong` when a line exceeds the configured maximum.
<!-- source: pkg/plugin/rpc/conn.go -- Conn, NewConn, NewConnWithMaxRead -->
<!-- source: pkg/plugin/rpc/framing.go -- FrameReader, NewFrameReaderMax, ErrMessageTooLong -->

Recovery's applied-event drain reads known transport failure without sending a
probe. `PluginConn.Err` reads bridge delivery admission or the mux reader's
completion; a non-mux connection exposes its reader's terminal error through
`Conn.Err`. These observations neither restart a reader nor reserve the
connection's future lifetime. Successful application still comes from the FIFO
delivery receipt, not from transport liveness alone.
<!-- source: internal/component/plugin/ipc/rpc.go -- PluginConn.Err -->
<!-- source: pkg/plugin/rpc/conn.go -- Conn.Err -->
<!-- source: pkg/plugin/rpc/bridge.go -- DirectBridge.DeliveryError -->

Asynchronous event work has a separate declared `event-settlement` callback.
Its request carries a future absolute `deadline-ms`; its receipt echoes that
deadline with `status` and the cause of a failed settlement. The SDK admits
these requests to an independent bounded FIFO so event application and nested
engine requests continue while settlement waits. A receipt acknowledges the
handler's completed work, not its queue admission.
<!-- source: pkg/plugin/rpc/event_settlement.go -- EventSettlementInput, EventSettlementOutput -->
<!-- source: pkg/plugin/sdk/sdk_event_settlement.go -- eventSettlementWorker -->

The engine sender uses the same captured `PluginConn` on both transports and
puts the earlier of the work and caller deadlines into the request. Its bounded
reply wait can follow work expiry so a failed receipt can still name unfinished
destinations; the original caller deadline remains its absolute ceiling. A
success after work expiry is refused, and an expiry failure retains both its
detail and deadline cause. The Process reserves reply time within the caller's
remaining budget, capped by the SDK's existing one-second answer-write allowance
and half that remaining budget. It checks the exact echo, outcome and error
fields before acknowledging; even a valid success cannot complete a canceled
caller. The Process composition first joins
strict FIFO application, then waits outside delivery and lifecycle locks, and
checks the original connection and process again. A failed downstream attempt
can be retried without poisoning the successful event-application receipt.
<!-- source: internal/component/plugin/ipc/event_settlement.go -- SendEventSettlement -->
<!-- source: internal/component/plugin/process/event_settlement.go -- SettleEventsApplied -->

---

## Wire Format

### Message Framing

All plugin RPC messages are UTF-8, newline-delimited lines:

```
#<id> <verb> [<json>]\n
```

Each line is a complete message. The `#` prefix and decimal `uint64` ID are
required, and one space closes the ID. A digit run a space terminates is
unambiguous, so the ID carries no count in front of it and one fused loop reads
its value while it walks to that space. A uint64 occupies 20 digits at most, and
an ID wider than that is refused. The optional payload is compact JSON.

A COUNT belongs on a field whose value can hold the delimiter, which is the
record payload and every other text field below. It never belonged on the ID,
and it never belonged in front of a digit run either.
<!-- source: pkg/plugin/rpc/framing.go -- FrameReader, FrameWriter -->
<!-- source: pkg/plugin/rpc/message.go -- ParseLine -->

### RPC Request (Either Direction)

```
#42 ze-plugin-engine:subscribe-events {"events":["update"]}
#43 ze-plugin-callback:deliver-batch {"events":[{"type":"bgp"}]}
```

For a request, the verb is a method name. A plugin-to-engine method uses the
`ze-plugin-engine:` prefix. An engine callback uses the
`ze-plugin-callback:` prefix.
<!-- source: pkg/plugin/rpc/message.go -- AppendRequest -->

All 14 BGP engine RPCs in `internal/core/ipc/yang/ze-plugin-engine.yang` and all
8 BGP callback RPCs in `internal/core/ipc/yang/ze-plugin-callback.yang` include
an optional `network-instance` leaf via `grouping network-instance-scope`
(`type zt:network-instance-label`, 1..15 bytes; `relay-stored-route`,
`select-routes`, and `current-export-offer` also carry optional
`source-network-instance` via `grouping stored-source-network-instance`).
Omitting the leaf targets the `default` network instance; explicit `""`, `null`,
or labels over 15 bytes are refused on decode by `checkWireNetworkInstance`.
<!-- source: internal/core/ipc/yang/ze-plugin-engine.yang -- grouping network-instance-scope, grouping stored-source-network-instance -->
<!-- source: internal/core/ipc/yang/ze-plugin-callback.yang -- rpc filter-update, rpc validate-open, rpc peer-ready, rpc source-policy, rpc origin-intake, rpc current-selection, rpc current-export-offer, rpc origin-admission-lookup -->
<!-- source: pkg/plugin/rpc/network_instance.go -- checkWireNetworkInstance -->

### RPC Response (Either Direction)

```
#42 ok
#43 error {"code":"invalid-event","message":"unknown event"}
```

| Component | Requirement |
|-----------|-------------|
| `#<id>` | Echoes the request ID, closed by one space |
| `ok` | The only success response verb |
| `error` | The only error response verb |
| `<json>` | Optional result or error payload |

`done`, `warning`, `ack`, and partial response frames are not plugin RPC
response verbs. They can occur only inside a command-dispatch result payload.
<!-- source: pkg/plugin/rpc/message.go -- AppendResult, AppendError -->
<!-- source: pkg/plugin/rpc/mux.go -- MuxConn.readLoop, interpretResponse -->

If the peer sends a response and then closes, `MuxConn.CallRPC` consumes that
queued response before returning the reader's terminal error. A peer that
closes without responding still fails the call. Waiting calls remain cancelable
through their context.
<!-- source: pkg/plugin/rpc/mux.go -- MuxConn.CallRPC, MuxConn.queuedResponse -->

One connection carries the messages of many callers, so the expiry of one
caller's context does not end a connection whose peer reads. The rule is the
same for the engine and for a plugin, and for a single message and a batch:

| When the caller's context ends | What the sender does |
|--------------------------------|----------------------|
| Before the write begins, the wait behind another writer included | It writes nothing and returns `NotSentError`, which wraps the context error. The connection stays open |
| During the write | The write keeps at least one second from the moment it began, so a peer that reads still gets the whole line |

On a transport with write deadlines, the write of a caller ends no later than one
second past the caller's deadline, and never later than 30 seconds after it began
(`WriteTimeMax`). A caller can wait minutes for its answer, as a config callback does,
and its write would otherwise hold the connection for as long. A line of 16 MiB
therefore needs a peer that reads 560 KB in a second. The wait behind other writers is
not bounded by the caller's deadline: a caller learns that its deadline passed only when
it gets the connection.

The engine sends a batch of events that was never written again, until the plugin takes
it, its connection ends or its process stops. The connection stays open, so the plugin
would otherwise go on without those events. The first try has
`ze.plugin.delivery.timeout`. Each repeat has twice the time of the one before, up to 60
seconds, or up to the setting when that is longer: the wait for the connection uses up
this time, and the write ahead can hold the connection for 30 seconds. One goroutine
sends all events of a process, so their order stands. A WARN line under
`doctor-plugin-delivery-failed` names the plugin and the time that has passed, after the
first try and then at most once in 30 seconds. An event that was written is not sent
again.
<!-- source: internal/component/plugin/process/delivery.go -- Process.deliverUntilSent, longerDeliveryTimeout -->
<!-- test: internal/component/plugin/process/delivery_unsent_test.go TestUnsentEventsAreSentAgain, TestRepeatsOfUnsentEventsGetMoreTime, TestStopEndsTheRepeats -->
<!-- test: pkg/plugin/rpc/conn_write_expiry_test.go TestNoWriteGetsMoreThanItsCap -->

A write that times out, because the peer did not read, closes both halves of the
connection at once. A WARN line under `doctor-plugin-crashed` names the other side: a
plugin, a hub or a managed device. A write that stops part-way through a line ends the
connection in the same way.

A timed-out caller with a deadline gets its context error. One
without a deadline has 30 seconds, and gets an error that wraps
`os.ErrDeadlineExceeded`. The next caller is told that the connection is closed, and
why. The sender never goes on after such a write: TLS returns the same timeout for every
later write, and a line cannot follow a part of another one. The transport under TLS is
closed first, because a TLS close alert would wait five more seconds for a peer that does
not read.

`CloseCause` keeps the timeout. `Run` of a plugin returns it, so the plugin does not exit
as after a stop by the engine. When the engine was the side that closed, the
`doctor-plugin-crashed` event says so first, and then how the process ended.

The two acknowledged-cancellation calls below give up the one second: their context
interrupts a write that has begun at once. The 30 seconds bound them too. They close the connection without the WARN
line, and the `CancellationUnsettledError` of the caller names the write.
<!-- source: pkg/plugin/rpc/conn.go -- Conn.writeFrame, Conn.writeBatchWithDeadline, Conn.writeFailure -->
<!-- source: pkg/plugin/rpc/write_cancel.go -- NotSentError, callEnded, Conn.armWriteCancellation, Conn.finishWrite, Conn.CloseCause, closeWithoutAlert -->
<!-- source: pkg/plugin/sdk/sdk_dispatch.go -- Plugin.connectionEnd -->
<!-- source: internal/component/plugin/process/manager.go -- ProcessManager.RecordCrash -->
<!-- test: pkg/plugin/rpc/conn_write_expiry_test.go TestConnSurvivesACallerWhoseDeadlinePassed, TestConnSurvivesAnExpiryDuringTheWrite, TestConnClosesWhenThePeerNeverReads -->
<!-- test: pkg/plugin/sdk/sdk_write_expiry_test.go TestRunNamesTheWriteTimeout, TestUnsentAnswerKeepsTheConnection -->
<!-- test: internal/component/plugin/process/process_connection_cause_test.go TestCrashReportNamesTheWriteTimeout -->

Batched event delivery (`ze-plugin-callback:deliver-batch`) on external TLS
connections runs through `MuxConn.CallBatchRPC`, which formats frames into a
pooled buffer via `rpc.WriteBatchFrame` without intermediate `map[string]any`
marshaling. Batches that would exceed `MaxMessageSize` are split sequentially in
FIFO order so every frame stays within the limit, while any single event larger
than the frame budget is refused upfront before registering a pending call or
writing bytes (below).

A split batch can stop between two frames while the connection stays good. The call then
returns `BatchCutError` and not `NotSentError`. It counts the events that were written,
and the engine goes on after them, so the plugin gets the rest.

| Why the batch stopped | `BatchCutError.Failure` | Result of the batch once the rest is sent |
|-----------------------|-------------------------|--------------------------------------------|
| The caller's context ended before the next frame was written | nil | Success |
| The plugin answered a frame late | The context error | That error |
| The plugin refused a frame | The `RPCCallError` | That error |

An event that fits in no frame, even alone, refuses the batch before anything is written:
`EventsTooLargeError` names the place and the size of each such event. The engine drops
those events alone, logs a WARN line with the start and the size of each, and sends the
others in order. Only the caller of a dropped event gets that error. The callers of the
others get the result of the batch, which a dropped event does not fail, so the engine
does not stop a plugin over it. `DrainEventsApplied` fails after a dropped event.

The first failed frame is the result of a split batch, whatever comes after it, so `DrainEventsApplied` never
reports such a batch as applied. A caller that waits for the result hears that failure at
once, while the engine still sends the rest. The engine stops a plugin that missed the
state of a peer, which ends the batch, so a plugin that reads and does not answer costs
that caller one `ze.plugin.delivery.timeout`. When nobody waits, the plugin is not stopped,
and each frame that it does not answer costs one timeout. The timeout after a failed frame
is the configured one again. A frame whose write failed, and
a connection that ended, give their own error: nothing can follow. A `Conn` with no
`MuxConn` on it cannot match a late answer to its call. It returns `BatchCutError` only
for the first row of the table.
<!-- source: pkg/plugin/rpc/write_cancel.go -- BatchCutError, splitBatchError -->
<!-- source: internal/component/plugin/process/delivery.go -- Process.deliverUntilSent, firstFailure, dropOversized, answerWaiters -->
<!-- source: pkg/plugin/rpc/batch.go -- EventsTooLargeError, refuseOversized -->
<!-- test: pkg/plugin/rpc/conn_write_expiry_test.go TestSplitBatchThatStopsNamesWhatWasSent, TestSplitBatchNamesAFailedPart -->
<!-- test: internal/component/plugin/process/delivery_unsent_test.go TestSplitBatchGoesOnWhereItStopped, TestSplitBatchGoesOnAfterAFailedPart, TestFailedPartGivesBackTheConfiguredTimeout, TestWaiterHearsTheFirstFailureAtOnce, TestOversizedEventIsDroppedAlone -->
<!-- source: pkg/plugin/rpc/mux.go -- MuxConn.CallBatchRPC -->
<!-- source: pkg/plugin/rpc/batch.go -- WriteBatchFrame -->
<!-- source: internal/component/plugin/ipc/rpc.go -- PluginConn.CallBatchRPC -->

Operations that explicitly support acknowledged cancellation use
`MuxConn.CallRPCCancellable`. Their receiver enrolls the request on its
authenticated connection before concurrent dispatch. On context cancellation
the caller sends `ze-plugin-engine:cancel-request` with the original method
and ID, and waits for its final settlement receipt. Live entries are removed
on completion; another connection's identical ID has no authority. A missing
receipt or transport failure returns `CancellationUnsettledError`, never a
successful remote join. A partial cancellable frame ends the connection rather
than leaving a reusable stream with incomplete framing. The selected-output
contract specifies its work and cancellation deadlines. The recipient answers the
canceled request before it acknowledges the cancellation. `CallRPCCancellable` drops
that answer and returns the context error; `CallCachedWrite` returns it, because it is
the receipt that the writers of a cached write ended.

A request that arrives after its deadline is refused before its handler runs. An
operation whose handler answers such a request itself says so in its scope
(`RequestScope.AnswerExpired`): the receiver then enrolls the request with a context that
has ended, and the handler begins no work. The bound cached writes do this, so a late one
gets its receipt
([cached-write errors](process-protocol.md#cached-write-errors-and-joined-output)).
<!-- source: pkg/plugin/rpc/request_receiver.go -- RequestScope.AnswerExpired, RequestReceiver.Admit -->
<!-- source: internal/component/plugin/server/dispatch_cached_bound.go -- cachedWriteScope -->

The peer can read a complete request before the sender's `Write` returns.
For these two calls, on a transport with write deadlines, cancellation
interrupts the write with an immediate deadline. A call whose deadline passed
before its write began writes nothing, and the connection stays open. The sender
joins the interrupt of a write that has begun before clearing the deadline. A
successful full write can then send the cancellation request on
the same connection. A short or failed write closes both halves before the
next writer can use the stream. If a transport lacks deadline support or
refuses the interrupt, the sender closes both halves to unblock the write.
If the transport accepts the interrupt but the write remains blocked for
one second, the sender also closes both halves. A write that returns first
disarms this fallback before releasing the stream to the next writer.

Every live request also reserves its correlation ID until its response attempt
ends. A duplicate live ID, from any method, ends the connection and cancels and
joins admitted work; the daemon never answers the duplicate under an ID the
original call still owns. Completed IDs are not retained as history.
<!-- source: pkg/plugin/rpc/cancel.go -- CancelRequestInput, CancelRequestOutput, CancellationUnsettledError -->
<!-- source: pkg/plugin/rpc/mux_cancel.go -- MuxConn.CallRPCCancellable, MuxConn.CallCachedWrite, cancelAndJoin -->
<!-- source: pkg/plugin/rpc/write_cancel.go -- Conn.armWriteCancellation, Conn.installWriteInterrupt, Conn.finishWrite -->

### Event Format (Engine → Plugin)

JSON with `type` field indicating which key contains the payload. The `peer` field is at the `bgp` level; event type is in `bgp.message.type`; event-specific data is nested under the event type key:

```json
{
  "type": "bgp",
  "bgp": {
    "message": {"type": "update", "id": 123, "direction": "received"},
    "peer": {"address": "10.0.0.1", "group": "transit", "local": {"address": "10.0.0.2", "as": 65000}, "name": "upstream1", "remote": {"address": "10.0.0.1", "as": 65001}},
    "update": {
      "attr": {"origin": "igp", "as-path": [65001]},
      "nlri": {"ipv4/unicast": [{"action": "add", "next-hop": "10.0.0.1", "nlri": ["10.0.0.0/24"]}]}
    }
  }
}
```

**Exception:** State events use a simple string value for `state` instead of a container:

```json
{"type": "bgp", "bgp": {"message": {"type": "state"}, "peer": {...}, "state": "up"}}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `type` | string | Always | `"bgp"`, `"rib"` - indicates payload key |
| `bgp` | object | If type=bgp | BGP event payload |
| `rib` | object | If type=rib | RIB event payload |

**BGP event payload (`bgp` key):**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `message` | object | Always | `{"type":"<event>"}` with optional `"id"` and `"direction"` fields |
| `peer` | object | Always | `{"address":"<ip>", "local":{"address":"<local-ip>","as":<local-asn>}, "remote":{"address":"<ip>","as":<asn>}}` - at bgp level. Optional `"name"` and `"group"` when configured. |
| `network-instance` | string | Non-default VRF only | Emitted immediately after `"peer"` for non-default VRFs when delivered to VRF-aware plugins. Omitted for `default` and for VRF-pinned external endpoints (`omitInstance = true`). |
| `<type>` | object/string | Usually | Event data nested under event type key (string for state events) |
<!-- source: internal/component/bgp/format/json.go -- peerMap -->
<!-- source: internal/component/bgp/format/text.go -- appendPeerJSON -->

**Message metadata fields (inside `bgp.message`):**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `type` | string | Always | `update`, `open`, `notification`, `keepalive`, `refresh`, `state`, `negotiated` |
| `id` | int | If > 0 | Message identifier |
| `direction` | string | If set | `"received"` or `"sent"` |

**BGP event data fields (inside `bgp.<type>` object, except state):**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `attr` | object | For UPDATE | Path attributes (origin, as-path, etc.) |
| `nlri` | object | For UPDATE | `{"<family>": [operations...]}` |
| `raw` | object | If format=full | Wire bytes (see Raw Format below) |

**State events:** Use simple `"state": "up"` string at bgp level (no container). Down events include `"reason": "..."` field and `"session-generation": "<n>"`, the decimal forward generation of the session the down ended, which a forwarding plugin echoes as `recovery-generation` meta on its departure. The down of a connection whose session never came up carries `"negotiated-only": true`. An up carries `"reason": "attached"` when a reload attached the process to a session that was already up: it is sent to that process alone and carries no `initial-replay` token, and a plugin MUST NOT run its peer-up replay toward the peer for it.
<!-- source: internal/component/bgp/format/text_json.go -- appendStateChangeJSON -->

**RIB event payload (`rib` key):**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `type` | string | Always | `cache`, `route` |
| `action` | string | Always | `new`, `evict`, `add`, `remove` |
| `msg-id` | uint64 | For cache events | Message cache ID |
| `peer` | object | Always | `{"address":"<ip>", "local":{"address":"<local-ip>","as":<local-asn>}, "remote":{"address":"<ip>","as":<asn>}}`. Optional `"name"` and `"group"` when configured. |

**Message object fields (BGP wire messages only):**

| Field | Type | Description |
|-------|------|-------------|
| `id` | uint64 | Message cache ID (0 for locally-originated) |
| `direction` | string | `"received"` or `"sent"` |

**Raw object fields (format=full only):**

| Field | Type | Description |
|-------|------|-------------|
| `attributes` | string | Hex-encoded path attributes wire bytes |
| `nlri` | object | `{"<family>": "<hex>"}` - NLRI wire bytes per family |
| `withdrawn` | object | `{"<family>": "<hex>"}` - Withdrawn wire bytes per family |

Events are only sent to plugins that have subscribed.
<!-- source: internal/component/bgp/format/text_human.go -- appendFilterResultText -->
<!-- source: internal/component/bgp/format/text.go -- AppendOpen, AppendNotification -->

---

## Correlation and Command Dispatch

Every plugin RPC request has a `#<uint64>` correlation ID, written in decimal and
closed by one space. The peer returns a response with the same ID. Most requests receive exactly one response line.
Three carry a command answer, and each of those receives a sequence of lines:
`dispatch-command` and `dispatch-command-args` from the engine, and
`execute-command` from the plugin. See Answer Protocol below.
<!-- source: pkg/plugin/rpc/message.go -- ParseLine, AppendRequest, AppendResult, AppendError -->

The command dispatcher is a payload protocol inside plugin RPC:

```
#1 ze-plugin-engine:dispatch-command {"command":"show bgp peer"}
```

The request line is the plugin RPC frame, and the `command` member inside it
belongs to `DispatchCommandInput`. The answer arrives as the sequence Answer
Protocol describes, and a caller that reads that sequence as one value gets the
`status` and `data` members of `DispatchCommandOutput`. The payload does not
change RPC framing.
<!-- source: pkg/plugin/rpc/types.go -- DispatchCommandInput, DispatchCommandOutput -->
<!-- source: pkg/plugin/sdk/sdk_engine.go -- Plugin.dispatchCommandValue, answerValue -->
<!-- source: internal/core/ipc/message.go -- MapResponse -->

---

## Answer Protocol

A command answer is a sequence of lines: a head, zero or more records, and a
terminator. One code path writes every answer, whatever its record count, so a
reader follows one path and nothing declares a shape the payload can contradict.
<!-- source: pkg/plugin/rpc/message.go -- AppendAnswerHead, AppendAnswerItem, AppendAnswerFault, AppendAnswerTerminator -->

Each line is `#<id> <kind> <fields>`, and its fields are positional, so a
reader decides how to take the answer without a JSON decoder and without reading
a key name. On the SSH exec channel there is no id field at all: one command owns
the channel, so nothing needs to be told apart.
<!-- source: pkg/plugin/rpc/message.go -- AnswerNoID, ParseAnswerLine -->

### One encoding, both directions

A command answer has one encoding on every connection, and nothing declares it.
The engine writes the head, the records and the terminator to every peer, and it
reads that same sequence back from every plugin. Stage 3
`declare-capabilities` carries the BGP capabilities a plugin injects into OPEN
and names no wire shape:

```
#2 ze-plugin-engine:declare-capabilities {"capabilities":[]}
#2 ok
```
<!-- source: pkg/plugin/rpc/types.go -- DeclareCapabilitiesInput, CapabilityDecl -->
<!-- source: pkg/plugin/rpc/answer_write.go -- WriteRecordAnswer, WriteDocumentAnswer -->
<!-- source: internal/component/plugin/server/dispatch_registry.go -- recordAnswer, opDispatchCommand, opDispatchCommandArgs -->
<!-- source: internal/component/plugin/ipc/rpc.go -- PluginConn.SendExecuteCommandAnswer -->

**The frame is the same whatever the payload is.** All three methods below
answer with a head, their records and a terminator, a built value included. A
reader knows which frame is arriving before it reads the first line, so the
payload cannot choose it. A payload built whole is the one document a bounded
walk collapses to, and the terminator counts one record.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- executeCommandAnswer -->

Three methods take this path:

| Method | Who asks | Who writes the answer |
|--------|----------|-----------------------|
| `ze-plugin-engine:dispatch-command` | the plugin | `WriteAnswer`, `internal/component/plugin/dispatch.go` |
| `ze-plugin-engine:dispatch-command-args` | the plugin | the same writer |
| `ze-plugin-callback:execute-command` | the engine | `Records.WriteAnswer`, `pkg/plugin/records.go` |
<!-- source: internal/component/plugin/server/dispatch_registry.go -- serveEngineOpJSON, recordAnswer.write -->
<!-- source: pkg/plugin/sdk/sdk_dispatch.go -- Plugin.answerExecuteCommand -->

A dispatched command whose response the engine cannot build still gets an
answer. A payload `plugin.RawJSON` refuses, such as a bare JSON string, is one
case. `WriteAnswer` then writes a head and a terminator whose message names the
reason, and no record. A message over no record derives to `error`, so the
plugin reads the failure at once instead of waiting for its own timeout. The
build error is still returned, so the transport logs that the answer was lost.
<!-- source: internal/component/plugin/dispatch.go -- WriteAnswer, writeUnbuiltAnswer -->

Every other engine op returns its own typed output on one line, and so does
every startup RPC.

The in-process `DirectBridge` is the one transport with no line to carry a
record on. It replaces the pipe for an internal plugin, so its dispatch result
is the single marshaled `DispatchCommandOutput` value the answer collapses to.
An in-process caller that wants the records themselves takes the typed answer
slot instead.
<!-- source: internal/component/plugin/server/dispatch_registry.go -- serveEngineOpDirect -->
<!-- source: pkg/plugin/rpc/bridge.go -- DirectBridge.DispatchCommandAnswer -->

The grammar is closed. `ParseAnswerTail` refuses a kind it does not know and a
line carrying bytes past its last field, so anything added to a line makes that
whole line unreadable to a peer built against the grammar without it.
<!-- source: pkg/plugin/rpc/message.go -- ParseAnswerTail, parseAnswerHead, parseAnswerTerminator -->

### The kind says what the line is

The field after the id is a three-byte kind token, and it states what the line
IS. A reader knows that before it reads one byte of the tail, so no consumer
parses a payload to find out what it holds.

| Kind | The line |
|------|----------|
| `top` | opens the answer and states how its records are read |
| `row` | one row the command produced |
| `bad` | one row the command rejected. The walk goes on |
| `end` | ends the answer and carries its counts |
| `wrn` | ends the answer of a command that completed and states a warning. Its fields are `end`'s |
| `sum` | ends a streamed answer whose envelope carries scalars beside its rows: `end`'s fields, the warning lines and the scalars |
| `nay` | the whole answer to a command text naming no command |
<!-- source: pkg/plugin/rpc/message.go -- AnswerKindHead, AnswerKindRecord, AnswerKindFault, AnswerKindTerminator, AnswerKindWarning, AnswerKindSummary, AnswerKindNotUnderstood -->

**A three-letter word MUST be followed by a space, and MUST NOT be followed by
the line terminator.** That holds for the kind token and for the head's item
type alike. It is what makes the four bytes of a word always present, so a
reader loads them as one integer and one compare proves three things: the token
is one this build knows, it is closed by a space, and no longer word merely
opening with those three letters is read as it.
<!-- source: pkg/plugin/rpc/message.go -- answerKindOfWord, answerTypeOfWord -->
<!-- source: internal/core/textbuf/parse.go -- Word4, MakeWord4 -->

Every kind is three bytes, so a reader reaches it by arithmetic and searches no
line for a separator. The offset differs per channel and is fixed within one:

| Channel | The kind sits at |
|---------|------------------|
| plugin connection | one byte past the space that closes the id field |
| SSH exec channel | offset zero, because that channel carries one answer and writes no `#<id>` |
<!-- source: pkg/plugin/rpc/message.go -- answerKindWidth, answerKindAt, ParseAnswerLine -->

Each kind is a whole word rather than a stump, because a person reads a captured
session by eye, and byte 0 is distinct inside the set, so a machine switches on
one load.

### Fields

No key name reaches the wire. Every field sits at a fixed position for its kind,
and every variable-width field states its own width, so a reader reaches each one
by arithmetic and searches no line for a separator.

| Field shape | Written as | Used by |
|-------------|-----------|---------|
| word | three bytes, no count | the kind, and the head's item type |
| counted number | decimal digits, closed by a space or by the end of the line | the terminator's two counts |
| counted text | `<n>:<bytes>`, where `<n>` is the BYTE count of the bytes after the colon | the envelope name, the column names, every message, the error code, and the record payload |

The canonical zero-allocation primitives for these three field shapes live in
`internal/core/textbuf/parse.go` (`Word4` for space-closed three-byte words,
fused single-pass `ReadUint` / `ReadUintSpace` for counted numbers, and
`CountedBytes` / `CountedStr` / `PeekCountedHeader` / `ReadCountedBytes*` /
`ReadCountedString*` for counted text; see
[textbuf-string-building.md](../textbuf-string-building.md)).
<!-- source: pkg/plugin/rpc/message.go -- AppendAnswerHead, AppendAnswerItem, AppendAnswerTerminator, ParseAnswerTail -->
<!-- source: internal/core/textbuf/parse.go -- Word4, ReadUint, ReadCountedBytes, PeekCountedHeader, CountedBytes, CountedStr -->

The count on a counted text is a BYTE count and never a count of characters. A
value MAY hold multi-byte utf-8, and a reader slices the bytes that arrived rather
than the text they decode to: a box-drawing glyph is three bytes and one
character, and a reader counting characters would take such a value two bytes
short of each one.

The colon is what tells the two apart, and it is ALWAYS there on a counted text,
an empty one included. So a number never carries one and a text always does. A
number whose digits are followed by `:`, and a text whose digits are not, are
each refused by name: the two fields differ by that byte alone, and reading one
as the other mis-slices every field that follows.
<!-- source: pkg/plugin/rpc/message.go -- errCountedNumberColon, errCountedTextUnclosed -->

### A line ends at exactly one newline

An answer line states its own width: a number field is the digits a space closes
and a text field states its byte count, so a reader sums what the fields state
and takes the line by that number. The byte after it MUST be exactly one `\n`.

That is what lets a value carry a raw newline or a carriage return. Neither is a
frame boundary, so neither is rewritten on the way to the wire, and an operator's
data reaches a consumer byte for byte. A terminator message spelled over two
lines arrives as two lines.

A line MUST NOT be terminated by `\r\n`, and a reader MUST NOT strip a trailing
`\r`: a stripped byte would leave a stated count disagreeing with what arrived,
and it would take a `\r` a producer meant as data. A `\r` where the newline
belongs is refused by name, and so is a count that disagrees with the bytes
behind it or one past the 16 MB maximum.
<!-- source: pkg/plugin/rpc/framing.go -- ScanAnswerLines, scanStatedLineMax -->
<!-- source: pkg/plugin/rpc/message.go -- answerLineWidth, answerLineShapes -->

A text of zero bytes is present and empty, never omitted: it is written `0:`, so
the field count of a kind never varies. Neither field states an outer length of
its own, because a digit run is closed by a byte no digit can be, so a count in
front of it would tell a reader what the terminator already tells it. A text
therefore carries a value of any length, and no field is capped by its own
encoding.

### Lines

| Line | Kind | Fields, in order | Position |
|------|------|------------------|----------|
| head | `top` | item type, envelope name, column names | first line for this id |
| result record | `row` | the row the command produced, counted | between head and terminator |
| error record | `bad` | the row the command rejected, counted | between head and terminator |
| terminator | `end` | records produced, rows rejected, message | last line for this id |
| warning terminator | `wrn` | records produced, rows rejected, warning lines | last line for this id, in place of `end` |
| summary terminator | `sum` | records produced, rows rejected, message, warning lines, envelope scalars | last line for this id, in place of `end` or `wrn` |
| not understood | `nay` | error code, message | the only line for this id |
<!-- source: pkg/plugin/rpc/message.go -- AppendAnswerHead, AppendAnswerItem, AppendAnswerFault, AppendAnswerTerminator, AppendAnswerWarning, AppendAnswerNotUnderstood -->
<!-- source: pkg/plugin/rpc/envelope_scalars.go -- AppendAnswerSummary -->

**An envelope can carry scalars beside its rows**: a counter of them, or another
fact the producer knows only once the walk has ended. `Records.Scalars` answers
them after the last row. A bounded answer carries each one in its document,
after the rows and the rejected rows:
`{"routes":[...],"routes-total":3,"routes-selected":null}`. A streamed answer
carries them as one JSON object in the last field of its terminator, spelled
`sum`, and a reader that collapses the records writes them beside the rows, so
both answers are one document. A parsed `sum` line is a terminator, as a `wrn`
line is, and `Answer.EnvelopeScalars` returns its scalars.

```
#7 sum 300 0 0: 0: 43:{"routes-total":300,"routes-selected":null}
|  |   |   | |  |  |
|  |   |   | |  |  +-- the scalars, one JSON object, behind its BYTE count
|  |   |   | |  +----- warning lines, 0 BYTES, so the command stated no warning
|  |   |   | +-------- message, 0 BYTES, so the walk stated none
|  |   |   +---------- no row rejected
|  |   +-------------- 300 records produced
|  +------------------ kind sum: the terminator of an answer with scalars
+--------------------- correlation id 7
```

The kind is its own because the field count of a kind never varies, and an
answer that states no scalar ends on `end` or `wrn` as it always did. The
warning field is empty when the command states no warning and `2:[]` when it
states one with no line. A scalar is a number, a string, a boolean or null under
a lowercase, hyphen-connected key. One that names the rows' key, `errors`, or a
key already stated is refused at the producer. Both encode and decode enforce at
most `EnvelopeScalarsMax` (64) scalars per answer and at most
`EnvelopeScalarKeyLenMax` (128) bytes per key.
<!-- source: pkg/plugin/rpc/envelope_scalars.go -- EnvelopeScalar, EnvelopeScalarsMax, EnvelopeScalarKeyLenMax, CheckEnvelopeScalars, parseAnswerSummary, Answer.EnvelopeScalars -->
<!-- source: pkg/plugin/rpc/collapse.go -- CollapseRecordsScalars -->
<!-- source: pkg/plugin/records.go -- Records.Scalars -->

EVERY value is counted, the record payload included, so a JSON value that holds
`=` or a space needs no escaping and a reader never looks for the newline to
find where a payload stops. The count is the payload's own byte count and never
the whole line's: the prefix in front of it differs per channel, and a payload
count is the same number on both.

**The head states no outcome.** The terminator carries the whole outcome, and two
lines stating one outcome can disagree. The head is written AFTER the body on the
SSH exec channel, so a status there was never a fact a consumer could commit to
on the first line either.
<!-- source: pkg/plugin/rpc/message.go -- AppendAnswerHead, Verdict -->
<!-- source: internal/component/plugin/dispatch.go -- answerMessage -->

A `bad` record is a row the walk rejected, and it does not end the walk. The
records after it still arrive, and the terminator counts the two collections
separately:

```
#7 top map 5:peers 0:
|  |   |   | |     |
|  |   |   | |     +----- column names, 0 BYTES, so the records are not positional
|  |   |   | +----------- those 5 bytes: peers
|  |   |   +------------- 5, the envelope name's BYTE count, then its colon
|  |   +----------------- item type map: each record is one map of names to values
|  +--------------------- kind top: the head
+------------------------ correlation id 7

#7 row 41:{"peer":"10.0.0.1","state":"established"}
|  |   |  |
|  |   |  +----- those 41 bytes
|  |   +-------- 41, the payload's BYTE count, then its colon
|  +------------ kind row: a record the walk produced
+--------------- correlation id 7

#7 bad 60:{"path":"bgp/peer/10.0.0.2","message":"nexthop unreachable"}
|  |   |  |
|  |   |  +----- those 60 bytes
|  |   +-------- 60, the payload's BYTE count, then its colon
|  +------------ kind bad: a record the walk rejected
+--------------- correlation id 7

#7 end 1 1 0:
|  |   | | |
|  |   | | +----- message, 0 BYTES, so the walk stated none
|  |   | +------- 1 row rejected
|  |   +--------- 1 record produced
|  +------------- kind end: the terminator
+---------------- correlation id 7
```
<!-- source: pkg/plugin/rpc/message_test.go -- TestAnswerLineTableMatchesDoc -->

`TestAnswerLineTableMatchesDoc` builds each of those lines with the shipped
appenders and requires this file to carry it byte for byte, so the published
grammar cannot drift from the writer.

A record too wide for one line is rejected the same way. Every record is one
line, and a line holds at most 16 MB, so a wider record has no wire form at all.
The encoder writes a `bad` record in its place, which names the record by its
position in the walk and states the two sizes, and the walk continues to its
terminator. The rejected row quotes none of the record, because a row that
carried 16 MB would not fit the line either.

```
#7 bad 117:{"message":"answer record does not fit one wire message","record":12,"encoded-bytes":16777300,"limit-bytes":16777216}
|  |   |   |
|  |   |   +----- those 117 bytes: the walk position, the size, and the limit
|  |   +--------- 117, the fault's BYTE count, then its colon
|  +------------- kind bad: the record the encoder refused
+---------------- correlation id 7
```
<!-- source: pkg/plugin/rpc/answer_write.go -- appendAnswerRow, boundedRecord, appendAnswerRecordTooLargeFault -->

The DOCUMENT a bounded answer carries is one line too, and it is measured the
same way. A walk that ends inside the buffer threshold collapses into a single
`row` line, so 256 rows that each fit can still collapse into a document that
does not. The encoder writes the same rejected row in its place, named record
one, because a document is the answer's only record.

The head of such an answer states `map` and not `doc`. A document has nowhere
to carry a rejected row beside itself, so an answer whose document has no line
is not a document answer: what reaches the consumer is the head, the one `bad`
record, and a terminator counting no record and one rejection. That is the shape
a streamed answer already uses for a rejection, so no reader meets a new one,
and the verdict derives to `error`.
<!-- source: pkg/plugin/rpc/answer_write.go -- writeDocumentLines, WriteRecordAnswer -->
<!-- source: pkg/plugin/rpc/collapse.go -- CollapseAnswer -->

### The terminator states no status

The verdict is DERIVED from the counts the terminator already carries. A stated
status would be a second source of truth for a fact the counts hold, and two
sources can disagree.

The one outcome the counts cannot hold is a warning: a command that completed,
produced its record, rejected nothing, and still did not do what was asked. A
route accepted and sent to no peer (`update text` for a family no selected peer
has negotiated) is the case. Its terminator is spelled `wrn` instead of `end`,
with the same fields, so the kind states the one fact no count carries and no
reader that waits for the end of an answer can miss it. A parsed `wrn` line is a
terminator with `Warning` set. A failure or a rejected row outranks the
warning, because the counts are what an operator acts on first.

A `wrn` line's third field carries the warning text rather than a failure: the
lines the command stated about the answer it still gave, as a compact JSON
array of strings (`#9 wrn 1 0 22:["config line 3: x"]`), or `0:` when it states
none. The parsed line holds them as `Warnings` and leaves `Message` empty. A
failure is never spelled `wrn`: a producer that holds both a failure and a
warning writes `end` with the failure, which derives the same verdict, so the
field is never ambiguous. A reader that cannot decode the array refuses the
line rather than read a completed command as failed. `Answer.Warnings` returns
the lines after the range over the records has ended.

The engine writes the lines to every plugin, with no version negotiation. A
plugin built on an SDK from before them parsed a `wrn` line with the `end`
grammar and reads the text as the command's failure; before the first release
the plugin protocol owes no compatibility to such a plugin, which is rebuilt
against the SDK of the same Ze release.
<!-- source: pkg/plugin/rpc/answer_write.go -- appendAnswerTerminatorOf, warningLines -->
<!-- source: pkg/plugin/rpc/message.go -- parseAnswerWarning -->
<!-- source: pkg/plugin/rpc/types.go -- Answer.Warnings -->
<!-- source: internal/component/plugin/dispatch.go -- answerWarnings -->

| Terminator | Verdict |
|------------|---------|
| N records, no rejected row, no message | `done` |
| `wrn`, no rejected row, no message | `warning`, the command completed and states a warning |
| N records and M rejected, N more than 0, no message | `partial` |
| no record and M rejected, no message | `error`, nothing succeeded |
| a message over no record and no rejected row | `error`, the command failed before it produced anything |
| a message over records or rejected rows | `aborted`, and the count states how far the walk got |
| no terminator | `truncated` |
<!-- source: pkg/plugin/rpc/message.go -- Verdict, doneOrWarning, VerdictDone, VerdictWarning, VerdictPartial, VerdictError, VerdictAborted, VerdictTruncated -->
<!-- source: internal/component/plugin/dispatch.go -- answerWarning -->

Every socket consumer reads `warning` where the in-process `DirectBridge` hands
the same caller `warning`: the SDK's `DispatchCommand`, the engine reading a
plugin's `execute-command` answer, and the SSH exec client. The ExaBGP bridge
answers a `wrn` terminator `done`, its warning lines included, as ExaBGP answers a
route for a configured family it cannot send yet. It reads a `sum` terminator as
it reads `end`: `done`, or the failure its message states.
<!-- source: pkg/plugin/sdk/sdk_engine.go -- answerValue -->
<!-- source: internal/component/plugin/ipc/rpc.go -- ExecuteCommandValue -->
<!-- source: internal/component/cli/sshclient/answer.go -- readAnswerFrame -->
<!-- source: internal/exabgp/bridge/bridge_dispatch_answer.go -- terminatorResult -->

The message makes an aborted walk expressible when no row faulted.
`end 417 0 20:rib snapshot expired` is neither done nor partial, and the
counts alone cannot say so. The count is also what tells a command that failed
outright from a walk that stopped part way: both state a message, and only the
second one produced rows.

A missing terminator makes truncation detectable. A connection that dies part way
leaves the records that arrived. No line then states how many there were.

### The item type says what each record IS

| Item type | Each record carries |
|-----------|---------------------|
| `doc` | the whole answer as one JSON document |
| `map` | one map of names to values |
| `tab` | one tabular row, read against the head's column names |
<!-- source: pkg/plugin/rpc/message.go -- AnswerTypeDocument, AnswerTypeMap, AnswerTypeTable, checkAnswerType -->

The column names carry the schema of a `tab` answer, in column order. A reader
zips each positional row back into an object against it.
<!-- source: pkg/plugin/rpc/answer_row.go -- zipRow, quoteFields -->
<!-- source: pkg/plugin/rpc/collapse.go -- CollapseRecords -->

Each token is a whole word, and each says what a record IS rather than naming a
serialization. That is what ends the collision this page used to apologize for:
`| json` and `| ndjson` are renderings an operator asked for, and no item type
shares a word with one.

A `| ndjson` chain over a bounded answer renders one line per record from a `doc`
body. A `| table` chain over a long answer renders one table from a `map` answer.
<!-- source: internal/component/command/render_records.go -- RenderRecords, streamsPerRecord -->

### The encoder decides the type, never the command

A handler returns a row generator and states nothing about the wire. The encoder
holds up to `AnswerBufferThreshold` records while it decides.

| The walk | Head | Body |
|----------|------|------|
| ends at or under 256 records | `doc`, no envelope name | one record holding the whole document, or none when the command reported nothing |
| passes 256, no columns declared | `map` under the envelope name | one record per row |
| passes 256, columns declared | `tab` under the envelope name and the column names | one positional record per row |
<!-- source: pkg/plugin/rpc/message.go -- AnswerBufferThreshold -->
<!-- source: internal/component/plugin/dispatch.go -- WriteAnswer -->
<!-- source: pkg/plugin/rpc/answer_write.go -- WriteRecordAnswer, WriteDocumentAnswer, AnswerStreamType -->

A walk that passes the threshold flushes the held records in walk order ahead of
the rest. A bounded answer therefore keeps the JSON its command answered with
before it produced records at all, and a long answer never materializes.

The terminator counts the records the walk produced, never the `row` lines, so it
means the same thing whichever type carried them. A payload that is not a
generator is one document, and the count is 1. A command that answered with no
data at all writes no `row` line and counts 0.

The head of a `doc` answer names no envelope. The document already holds the
envelope, and two statements of one fact can disagree.

The threshold is a constant, not a config knob. An operator who tuned it would
choose the wire shape of every command's answer for every consumer at once. The
two shapes carry the same data, so there is nothing to prefer.

`| first 10` never reaches the decision point. The chain runs before the
threshold is measured, so ten records is a bounded answer however long the walk
behind it is. The consumer stops the generator inside the buffering window.
<!-- source: internal/component/command/pipe_records.go -- applyPipesRecords, recordsFirst -->

### Not understood against understood-then-failed

| The daemon | Answer |
|-----------|--------|
| did not understand the command | a `nay` line carrying the reason, with an optional error code. The only line for this id |
| understood it and it failed | a `top` line, then an `end` line carrying the reason over a count of zero |
<!-- source: pkg/plugin/rpc/message.go -- AppendAnswerNotUnderstood, AnswerKindNotUnderstood -->
<!-- source: internal/component/ssh/answer.go -- writeExecFailure -->

On the SSH exec channel, a command whose configured plugin is down is one the
daemon understood, so it gets the second answer. The daemon can have done part
of it: `clear bgp rib out` asks the reactor as well as `bgp-rib`. A plugin
command gets a `nay` line when the daemon cannot name a configured endpoint that
runs its plugin.
<!-- source: internal/component/ssh/answer.go -- namesNoCommand -->
<!-- source: internal/component/plugin/dispatch/plugin_command_absence.go -- ErrConfiguredPluginNotRunning, forwardRefusal -->
<!-- test: internal/component/ssh/answer_failure_test.go TestACommandWhosePluginIsDownIsAFailedCommandOverTheExecChannel -->

```
#7 nay 0: 155:unknown command "shwo bgp peers"
no registered command takes these words: no command starts with the word "shwo": unknown command
fix: show command catalog
|  |   |  |   |
|  |   |  |   +---- those 155 bytes, the reason an operator reads
|  |   |  +-------- 155, the message's BYTE count, then its colon
|  |   +----------- error code, 0 BYTES, so this answer names none
|  +--------------- kind nay: the whole answer, and the only line for this id
+------------------ correlation id 7
```

The message is the whole operator error: the problem, the reason and the fix,
one per line. Its byte count covers the line breaks inside it, so a reader takes
the message by its count and never by the end of a line.
<!-- source: internal/component/plugin/dispatch/unknown_command.go -- unknownCommandRefusal -->
<!-- source: internal/core/opererr/opererr.go -- Error.Error -->

A client therefore offers completion for the first, and an operational message
for the second.

### Faults on the buffered path

The `CommandDispatcher.JSON` consumers (web, MCP, REST, gRPC, looking glass) read
the whole answer as one string. The collapse puts rejected rows under a SIBLING
key rather than dropping them.

| Answer | Buffered rendering |
|--------|--------------------|
| rows, no rejected row | `{"peers":[...]}`, or a bare `[...]` when the handler names no envelope. Unchanged |
| rows and rejected rows | `{"peers":[...],"errors":[...]}` |
| rejected rows, no envelope key | `{"data":[...],"errors":[...]}` |
| rows and envelope scalars | `{"routes":[...],"routes-total":3}`, the scalars after the rows and the rejected rows |
| envelope scalars, no envelope key | `{"data":[...],"routes-total":3}` |
| the handler names its envelope `errors` | refused on both paths |
<!-- source: internal/component/plugin/types.go -- Records.MarshalJSON -->
<!-- source: pkg/plugin/records.go -- Records.MarshalJSON -->
<!-- source: pkg/plugin/rpc/collapse.go -- CollapseRecords, CollapseRecordsScalars, AnswerErrorsKey, AnswerDefaultKey, ErrReservedEnvelopeKey -->

Collapsing a record walk into one document changes its representation, not its
produced or refused counts. The value form of execute-command carries those
original counts and its tail metadata explicitly. Reconstructing an Answer
from that value retains the original terminator, including a walk containing
only refused rows and a completed walk containing zero rows.

<!-- source: pkg/plugin/rpc/execute_record_answer.go -- ExecuteCommandOutput.UnmarshalJSON, executeCommandRecordField.UnmarshalJSON -->
<!-- source: internal/component/plugin/ipc/rpc.go -- ExecuteCommandValue, valueAnswer -->

`errors` appears only when a row faulted, so an ordinary answer keeps the shape
it had. `data` is where the rows go when the handler names no envelope and a row
faulted or the answer states a scalar: a bare array has nowhere to carry a
sibling.

A commit that applied 97 leaves and rejected 3 renders both on a web page. The 97
are no longer lost with the error.

### SSH exec channel

The exec channel splits the answer across its two streams, because the daemon
renders. The format an operator sees comes from `ze.cli.format` in the daemon's
configuration, and four of the six renderings run to several lines. Rendered text
cannot travel inside a `row` record, which is one line by construction.

| Stream | Carries | When |
|--------|---------|------|
| stdout | the rendering, written as the records arrive | always |
| stderr | plain warning or error lines | when the command warns or fails |
| stderr | head, terminator, or the `nay` line | when the client opts in via `ZE_ANSWER_FRAME=1` (`sshclient.EnvAnswerFrame`) |
<!-- source: internal/component/ssh/answer.go -- answerFrame, writeExecAnswer, writeExecRecords, writeExecDocument -->
<!-- source: internal/component/ssh/session.go -- execAnswerFramed -->

Here the head's item type describes what the ANSWER turned out to be. It does
not describe the rendering on stdout, which the operator's chain decides.

Answer framing on the SSH exec channel is opt-in. Ze's SSH clients
(`sshclient.ExecCommandStream`, `sshclient.ExecCommand`) set the SSH session
environment request `ZE_ANSWER_FRAME=1` before running a command so they
receive the frame and detect truncation. A plain `ssh <host> <command>` leaves
the key unset and receives zero frame lines on stderr, so piping output to a
parser sees only the command's rendered payload. A duplicate or unknown
`ZE_ANSWER_FRAME` value is refused before any command runs.
<!-- source: internal/component/ssh/answer.go -- newAnswerFrame -->
<!-- source: internal/component/cli/sshclient/answer.go -- ExecCommandStream, readAnswerFrame, ErrAnswerTruncated -->
<!-- source: internal/component/cli/sshclient/terminal.go -- EnvAnswerFrame, AnswerFrameEnabled -->

The head is written after the body, because the type is read from the walk. The
two streams are read independently, so no reader can order them anyway.

The exec writer reads a forwarded record outcome after its finite source walk
ends. A selection such as `| first 1` stops rendering further rows, then drains
the unselected suffix without retaining or rendering it. The existing command
deadline and session cancellation bound that drain, and a failed transport
write stops it. Late failure text and warning lines reach stderr before the frame.
The frame keeps the renderer's pipe-selected counts for a generated answer.
Refused records in the unselected suffix remain refused beside those counts.
Presentation preserves a completed document's original counts. Selection and
count pipes report their actual selected output before final presentation.
A failed command keeps its completed data on stdout and exits with status 1.

A command that answers an error without a record outcome still has its warnings
written. They go to stderr, one line each, above the error line, and never to
stdout. Its data is written on stdout in two cases: the command wrote its refusal
whole (`RefusalError`), or it said that the data is an answer to read beside the
error (`Response.KeepAnswerBesideError`), as `request data repair` does with the
report of a salvage whose history stays broken, and `show config artifact check`
with the findings of a source that failed its check. Only a handler in the daemon
can say it: the mark is not on the plugin wire, where a plugin's failed answer
keeps its data through its record outcome. A caller the daemon denied the command
reads the refusal and no warning.
<!-- source: internal/component/ssh/answer.go -- writeExecFailure, execFailureWarnings, writeExecRefusedAnswer -->
<!-- source: internal/component/plugin/types.go -- Response.KeepAnswerBesideError, Response.AnswersBesideError -->
<!-- source: internal/component/config/storage/cli/data_rpc_repair.go -- repairAnswerWithFix, repairReportRefusalWithFix -->
<!-- source: internal/component/config/cli/artifact_raw.go -- artifactCheck -->
<!-- test: internal/component/ssh/answer_kept_test.go TestARepairWithBrokenHistoryKeepsItsReportOverTheExecChannel -->
<!-- test: internal/component/ssh/answer_failure_test.go TestAFailedCommandKeepsItsWarningsOverTheExecChannel, TestADeniedCommandShowsNoWarningOverTheExecChannel -->

The envelope scalars of a streamed answer travel in the rendering on stdout,
because the daemon renders, so the frame's terminator is `end` or `wrn` and never
`sum`. A rendered document carries them beside its rows. `| ndjson` writes them as
one last canonical JSON line after the rows at every size, streamed and collapsed
alike (alphabetical key order, `<`, `>`, `&` unescaped), which the terminator's
count leaves out; declared command-owned operations (`| limit ...`, views) keep
this streamed shape, while a residual row-selection chain such as
`| first 5 | ndjson` stays one document carrying its `pipe` metadata. The drain
above is what makes a counter cover every row under `| first 1`. A walk that
failed, or that the session broke off, states no scalar, and neither does a chain
that answers for itself (`| count`) or that transforms the lines after `| ndjson`.
An operator that names fields leaves the scalars it leaves of a document:
`| select` keeps none, and `| hide` drops the one it names.
<!-- source: internal/component/ssh/answer.go -- writeExecRecordsWithOptions, execRecordWalk.scalars -->
<!-- source: internal/component/command/render_records.go -- RenderRecordsWithOptions, chainScalars, writeScalarsLine -->
<!-- source: internal/component/ssh/answer.go -- writeExecAnswer, writeExecRecords, writeExecDocument, execAnswerCompletion -->
<!-- source: internal/component/ssh/ssh.go -- execMiddleware -->
<!-- source: internal/component/command/render_counted_document.go -- RenderCountedDocumentWithOptions -->

A counted document is rendered before transport writes start. A pipe refusal
therefore receives a complete failure frame with its reason. A failed transport
write still leaves the answer incomplete, without an invented terminator.
<!-- source: internal/component/ssh/answer.go -- writeExecDocumentRefusal, writeExecErrorLine -->

The SSH clients retain observed output when the command fails. The streaming
client keeps warnings beside a partial or failed verdict, and the collected
helper returns its output together with the failure. `ze cli -c` flushes a
short held rendering, prints warnings and records the transcript before
returning failure. An empty failed answer prints no `OK` placeholder.
For a completed warning verdict with no diagnostic text, `ze cli -c` prints
`Warning` on stderr and still exits zero. This is a display label: the original
warning lines and failure message stay empty, and the payload and transcript
keep their original contents. Explicit warning text is printed on its own.
<!-- source: internal/component/cli/sshclient/answer.go -- ExecCommandStream, readAnswerFrame, answerText -->
<!-- source: internal/component/cli/sshclient/client.go -- ExecCommand -->
<!-- source: internal/component/cli/client/main.go -- cliClient.execute -->
<!-- source: internal/component/cli/client/answer.go -- daemonOutput.CloseFailure -->

Exit codes are unchanged: 0 for success, 1 for failure. The verdict is on the
frame, never in the exit status.
<!-- source: internal/component/cli/client/main.go -- runBGP -->

### What produces records today

Two kinds of handler answer with a row generator. `system command list` is the
engine's. A plugin command handler is the SDK's: it returns a `plugin.Records`
and the SDK writes one line for each row of the walk. Every other command
returns a built payload, which the encoder answers as one `doc` record.
<!-- source: internal/component/plugin/server/system.go -- handleSystemCommandList, commandRows -->
<!-- source: pkg/plugin/records.go -- Records, Records.WriteAnswer -->

`Records.Fields` is what makes an answer a `tab` one. A handler that sets it
yields each row as a JSON array of values in column order, and the head carries
the names once instead of every row carrying them. A handler that leaves it
empty yields self-describing objects and the head says `map`. Which of the two a
walk produces is the handler's, and whether that walk streams at all is still
the encoder's, decided from the record count.

The declaring producer in the tree is `le mock record-plugin`, whose
`show test records table` answers the same data its `show test records object`
answers and differs only in the schema. `test/plugin/stream-answer-renders-table.ci`
compares the two documents an operator receives, which is what says the names on
the head reached the zip.
<!-- source: internal/component/plugin/types.go -- Records.Fields -->
<!-- source: internal/test/cli/cmd_record_plugin.go -- recordTableColumns, recordColumnRows -->

A consumer never zips a row itself. `CollapseRecords` reads the head's names
over each row's values, in column order, and that is the one place the two
halves meet. An arity that disagrees with the schema is refused at the producer
rather than repaired at the consumer, on the wire path and the buffered path
alike.
<!-- source: pkg/plugin/rpc/answer_row.go -- checkRowArity, zipRow, quoteFields -->

The column order a RENDERER applies is a separate registry and stays separate:
`RegisterColumns` orders columns for a person, and `Records.Fields` declares a
schema for a program.
<!-- source: internal/component/command/column_order.go -- RegisterColumns -->

---

## Command-Dispatch Namespaces

The names in this section are command dispatcher paths. A plugin sends a path
inside `ze-plugin-engine:dispatch-command`. These paths are not plugin RPC
methods or response verbs.
<!-- source: pkg/plugin/sdk/sdk_engine.go -- Plugin.DispatchCommand -->

The plugin RPC methods themselves are tabulated in
`docs/architecture/api/process-protocol.md`. Some of them are engine SERVICES
rather than routing: `ze-plugin-engine:resolve-dns` answers a name lookup from
the daemon's single DNS resolver, so a plugin that needs one never builds a
second resolver and a second cache.
<!-- source: pkg/plugin/rpc/types.go -- MethodResolveDNS, ResolveDNSInput, ResolveDNSOutput -->

### Plugin Namespace

Plugin lifecycle operations:

| Command | Description |
|---------|-------------|
| `plugin help` | List plugin subcommands |
| `plugin command help name "<cmd>"` | Command details |
| `plugin command complete partial "<partial>"` | Completion |
| `plugin session ready` | Signal plugin init complete |
| `plugin session ping` | Health check. The answer carries the daemon process id as `{"pid": N}` |
| `plugin session bye` | Disconnect |
<!-- source: internal/core/ipc/yang/ze-plugin-api.yang -- plugin lifecycle RPCs -->

Per-peer replay completion is separate from process startup:
`request peer <addr> plugin session ready session <captured-token>`.
The token is the lossless nonzero decimal `initial-replay` value captured from
that replay's peer-UP event (including an empty replay). The current Session and
sending process are checked atomically before its replay/live-forward fence is
released. Missing, old or retired receipts fail; a late worker cannot obtain a
replacement token to finish old work. Explicit operator readiness is a no-op.
Ze's automatic End-of-RIB waits for this fence too, and for no process outside it
([what the marker orders](../behavior/peer-lifecycle.md#what-the-end-of-rib-marker-orders-and-what-it-does-not)).
<!-- source: internal/component/bgp/reactor/initial_sync_marker.go -- awaitFirstRoutes -->
<!-- source: internal/component/bgp/plugins/cmd/peer/session.go -- handlePeerSessionReady -->
<!-- source: internal/component/bgp/reactor/peer.go -- creditAPIReadyContext -->

### BGP Namespace

**Introspection:**

| Command | Description |
|---------|-------------|
| `bgp help` | List bgp subcommands |
| `bgp command list` | List bgp commands |
| `bgp command help "<cmd>"` | Command details |
| `bgp command complete "<partial>"` | Completion |
| `bgp event list` | List available BGP event types |

**Plugin Configuration:**

| Command | Description |
|---------|-------------|
| `bgp plugin encoding json\|text` | Set event encoding format |
| `bgp plugin format hex\|base64\|parsed\|full` | Set wire bytes format |
| `bgp plugin ack sync\|async` | Set ACK timing |
<!-- source: internal/component/bgp/yang/ze-bgp-api.yang -- plugin-encoding, plugin-format, plugin-ack -->

Format relationship:
- `encoding text` → always parsed (human readable)
- `encoding json` → format applies (`hex`, `base64`, `parsed`, or `full`; under `base64`, BGP UPDATEs use the positional space-delimited `upd` wire line below while low-frequency control/session events stay JSON with `raw.message`)

| Format | Wire Bytes | Parsed Fields | Use Case |
|--------|------------|---------------|----------|
| `hex` | ✅ as hex string | ❌ | Wire-level debugging |
| `base64` | ✅ as base64 (`upd` line) / hex (`raw.message`) | ❌ (UPDATEs) / ✅ (control) | High-throughput wire consumers (e.g. `ze exabgp plugin`) |
| `parsed` | ❌ | ✅ | Most plugins (default) |
| `full` | ✅ as hex | ✅ | Debugging + analysis |

**Positional `base64` UPDATE line:**

```
upd <flags> <local-as> <remote-as> <conn-id> <peer> <local> <router-id> <extra-addpath> <n>:<b64-body>
```

Each line uses zero key names, a 4-byte `"upd "` kind prefix, decimal integers
(`<flags>` packing direction, `has-asn4`, `asn4`, `has-remote-as`, and
IPv4/IPv6 unicast ADD-PATH bits), plain space-delimited metadata tokens (`-`
when absent), a byte-counted `<n>:<b64-body>` payload (`0:` when empty) carrying
standard base64 of the UPDATE body after the 19-octet header (up to RFC 8654's
65,516 octets), zero quotes or backslashes, and one trailing `\n`.
<!-- source: internal/component/bgp/format/base64.go -- appendBase64Update -->

**Timing:** Encoding applies at event delivery time. Subscribe first, configure encoding later—events use current encoding when delivered.

**Peer Operations:**

Selector patterns: `*` (all), `<ip>` (specific), `!<ip>` (all except)

| Command | Description |
|---------|-------------|
| `bgp peer <sel> list` | List matching peers (brief) |
| `bgp peer <sel> show` | Show matching peers (detailed) |
| `request peer <sel> teardown <cease-subcode> [<message>]` | Send a Cease NOTIFICATION and close one session |
| `request peer <sel> notify <code> <subcode> [<text>]` | Send a NOTIFICATION with text or use `hex <octets>` for raw data |
| `request peer <sel> disable [<message>]` | Hold one peer administratively down |
| `send bgp <sel> update text\|hex\|base64 ...` | Announce/withdraw routes |
| `bgp peer <sel> borr <family>` | Begin-of-Route-Refresh (RFC 7313) |
| `bgp peer <sel> eorr <family>` | End-of-Route-Refresh (RFC 7313) |
| `bgp peer <sel> ready` | Signal peer replay complete |
| `bgp peer <sel> tcp reset` | Force TCP RST |
| `bgp peer <sel> tcp ttl <num>` | Set TTL (multi-hop) |
<!-- source: internal/component/bgp/yang/ze-bgp-api.yang -- peer RPCs -->

**Watchdog:**

| Command | Description |
|---------|-------------|
| `request bgp watchdog announce <name> [med <N>] [peer <peer>] [if-exists]` | Send all routes in pool |
| `request bgp watchdog withdraw <name> [peer <peer>] [if-exists]` | Withdraw all routes in pool |

**Commits (Batching):**

| Command | Description |
|---------|-------------|
| `request commit start <name>` | Begin batch |
| `request commit withdraw <name> route <prefix>` | Queue one withdrawal |
| `request commit end <name>` | Flush batch |
| `request commit eor <name>` | Flush + send EOR |
| `request commit rollback <name>` | Discard batch |
| `request commit show <name>` | Show queued count |
| `request commit list` | List active batches |

The action comes first and the name after it; a line whose first word is no
action is refused (`docs/architecture/api/commands.md`, "Named Commits
(Batching)").
<!-- source: internal/component/bgp/transaction/commit_manager.go -- CommitManager -->
<!-- source: internal/component/bgp/plugins/cmd/commit/commit.go -- commit handlers -->

**Raw Passthrough:**

| Command | Description |
|---------|-------------|
| `bgp raw <enc> <data> [type <type>]` | Send raw BGP message |
<!-- source: internal/component/bgp/plugins/cmd/raw/ -- raw passthrough handler -->

### System Namespace

| Command | Description |
|---------|-------------|
| `system help` | List system subcommands |
| `system command list` | List system commands |
| `system command help name "<cmd>"` | Command details |
| `system command complete partial "<partial>"` | Completion |
| `show system subsystem list` | List available subsystems (`name`, `stage`, `running`, `command-count`, `process-mode`, and `pid` when forked) |
| `system version software` | Ze version |
| `system version api` | IPC protocol version |
| `request shutdown` | Gracefully shutdown: fence config reloads, run parallel `ze-plugin-callback:drain` across drain-registered plugins, then tear down and send BGP Cease |
| `request restart` | Restart the daemon in place after the accepted response; keep the host running |
| `show status` | Show process status |
| `request reload` | Reload the configuration |
<!-- source: internal/core/ipc/yang/ze-system-api.yang -- system RPCs -->
<!-- source: internal/component/plugin/dispatch/handler.go -- APIVersion -->

### RIB Namespace

**Built-in:**

| Command | Description |
|---------|-------------|
| `rib help` | List rib subcommands |
| `rib command list` | List rib commands |
| `rib command help "<cmd>"` | Command details |
| `rib command complete "<partial>"` | Completion |
| `rib event list` | List available RIB event types |
| `show rib bgp [\| limit peer <selector>] \| received` | Show Adj-RIB-In |
| `clear bgp rib in <selector>` | Clear Adj-RIB-In (`*` for all peers) |

**Future (BGP cache in bgp subsystem):**

| Command | Description |
|---------|-------------|
| `send bgp <sel> cached <id>` | Forward cached UPDATE to peers |
| `send bgp <sel> cached <id1>,<id2>,...,<idN>` | Batch forward (comma-separated IDs) |
| `bgp cache retain <id>` | Keep in cache until released |
| `bgp cache release <id>` | Allow eviction (TTL-based) |
| `bgp cache release <id1>,<id2>,...,<idN>` | Batch release |
| `bgp cache expire <id>` | Remove immediately |
| `bgp cache list` | List cached IDs |
<!-- source: internal/component/bgp/reactor/reactor.go -- cache management -->

---

## Event Subscription

Plugins subscribe to events via commands (not config).

### Subscription Commands

```
request subscribe [peer <sel> | plugin <name>] [<namespace>] event <type> [direction received|sent|both]
request unsubscribe [peer <sel> | plugin <name>] [<namespace>] event <type> [direction received|sent|both]
```

The namespace is required unless `peer` is given, which implies `bgp`. Every
other value follows its keyword, and a word the grammar does not declare is
refused (`docs/architecture/api/commands.md`, "Event Subscription Commands").
<!-- source: internal/component/plugin/server/subscribe.go -- ParseSubscription -->

Selector patterns:
- `peer <sel>` - filter by peer: `*` (all), `<ip>` (specific), `!<ip>` (all except)
- `plugin <name>` - filter by plugin name

Direction (for message events):
- `received` - messages received from peer
- `sent` - messages sent to peer
- `both` - both directions (default if omitted)

Examples:

```
request subscribe bgp event update                              # all peers, both directions
request subscribe bgp event update direction received           # all peers, received only
request subscribe peer upstream1 event update                   # specific peer, both directions
request subscribe peer * event state                            # explicit all peers
request subscribe peer !upstream1 event update direction sent   # all except one, sent only
request subscribe plugin bgp-rib bgp-rib event cache           # events from specific plugin
request subscribe bgp-rib event route                           # RIB route events
```

### BGP Event Types

| Event | Has Direction | Description |
|-------|---------------|-------------|
| `update` | ✅ | UPDATE message |
| `open` | ✅ | OPEN message |
| `notification` | ✅ | NOTIFICATION message |
| `keepalive` | ✅ | KEEPALIVE message |
| `refresh` | ✅ | ROUTE-REFRESH message |
| `state` | ❌ | Peer state change (up/down) |
| `negotiated` | ❌ | Capability negotiation complete |

### RIB Event Types

| Event | Description |
|-------|-------------|
| `cache` | Msg-id cache event (new entry, eviction) |
| `route` | Route change (add/remove) |

RIB events include `peer` field indicating which peer caused the event.
<!-- source: internal/component/bgp/plugins/rib/yang/ze-rib-api.yang -- RIB event types -->

### Event Examples

**BGP UPDATE received from peer:**
```json
{
  "type": "bgp",
  "bgp": {
    "type": "update",
    "peer": {"address": "192.0.2.1", "local": {"address": "192.0.2.2", "as": 65000}, "remote": {"address": "192.0.2.1", "as": 65001}},
    "update": {
      "message": {"id": 123, "direction": "received"},
      "attr": {
        "origin": "igp",
        "as-path": [65001, 65002],
        "local-preference": 100
      },
      "nlri": {
        "ipv4/unicast": [
          {"action": "add", "next-hop": "192.0.2.1", "nlri": ["10.0.0.0/24"]}
        ]
      }
    }
  }
}
```

**BGP UPDATE sent to peer (locally-originated):**
```json
{
  "type": "bgp",
  "bgp": {
    "type": "update",
    "peer": {"address": "192.0.2.1", "local": {"address": "192.0.2.2", "as": 65000}, "remote": {"address": "192.0.2.1", "as": 65001}},
    "update": {
      "message": {"id": 0, "direction": "sent"},
      "attr": {
        "origin": "igp",
        "as-path": [65000]
      },
      "nlri": {
        "ipv4/unicast": [
          {"action": "add", "next-hop": "192.0.2.254", "nlri": ["172.16.0.0/16"]}
        ]
      }
    }
  }
}
```

**Note:** `bgp.update.message.id: 0` indicates locally-originated route (no cache entry for forwarding).

**BGP UPDATE with raw wire bytes (format=full):**
```json
{
  "type": "bgp",
  "bgp": {
    "type": "update",
    "peer": {"address": "192.0.2.1", "local": {"address": "192.0.2.2", "as": 65000}, "remote": {"address": "192.0.2.1", "as": 65001}},
    "update": {
      "message": {"id": 123, "direction": "received"},
      "attr": {
        "origin": "igp",
        "as-path": [65001]
      },
      "nlri": {
        "ipv4/unicast": [
          {"action": "add", "next-hop": "192.0.2.1", "nlri": ["10.0.0.0/24"]}
        ]
      },
      "raw": {
        "attr": "40010100400200040001fde8",
        "nlri": {"ipv4/unicast": "180a0000"},
        "withdrawn": {}
      }
    }
  }
}
```

**Peer state change (up):**
```json
{
  "type": "bgp",
  "bgp": {
    "type": "state",
    "peer": {"address": "192.0.2.1", "local": {"address": "192.0.2.2", "as": 65000}, "remote": {"address": "192.0.2.1", "as": 65001}},
    "state": "up"
  }
}
```

**Peer state change (down with reason):**
```json
{
  "type": "bgp",
  "bgp": {
    "type": "state",
    "peer": {"address": "192.0.2.1", "local": {"address": "192.0.2.2", "as": 65000}, "remote": {"address": "192.0.2.1", "as": 65001}},
    "state": "down",
    "reason": "hold timer expired"
  }
}
```

**RIB cache event:**
```json
{
  "type": "rib",
  "rib": {
    "type": "cache",
    "action": "new",
    "msg-id": 12345,
    "peer": {"address": "192.0.2.1", "local": {"address": "192.0.2.2", "as": 65000}, "remote": {"address": "192.0.2.1", "as": 65001}}
  }
}
```

---

## Plugin Startup Protocol

Five-stage synchronized startup with barriers:

```
Stage 1: REGISTRATION     Plugin → Engine: declare cmd/conf/receive, declare done
Stage 2: CONFIG           Engine → Plugin: config peer <addr> <key> <value>, config done
Stage 3: CAPABILITY       Plugin → Engine: capability hex <code> <value>, capability done
Stage 4: REGISTRY         Engine → Plugin: registry cmd <name>, registry done
Stage 5: READY            Plugin → Engine: plugin session ready
```

**Note:** During startup stages 1-4, plugins use minimal commands (`declare`, `capability`, `config`). After `plugin session ready`, the full command namespace is available.

**After ready:** Plugin configures itself and subscribes to events:

```
plugin session ready

bgp plugin encoding json
bgp plugin format full
bgp plugin ack async

request subscribe bgp event update direction received
request subscribe bgp event update direction sent
request subscribe peer * event state
request subscribe bgp-rib event cache
request subscribe bgp-rib event route
```

**Barrier semantics:** All plugins must complete each stage before any proceed to next.
<!-- source: internal/core/ipc/yang/ze-plugin-engine.yang -- startup RPCs -->
<!-- source: internal/core/ipc/yang/ze-plugin-callback.yang -- callback RPCs -->

**Stop drain registration and callback:** Plugins opting into the daemon's
pre-stop drain declare `drain-budget` (seconds, bounded by `rpc.DrainCeilingSeconds`,
60 s) and `drain-handler` in Stage 1 `declare-registration`. Before daemon
teardown closes any connection, the engine sends one `ze-plugin-callback:drain`
RPC (`rpc.DrainInput` with `kind`, optional `restart-cause`, and `deadline`) in
parallel to each drain-registered plugin; the SDK runs `OnDrain` on a dedicated
per-connection drain worker so command RPCs continue to be answered during the
wait.
<!-- source: pkg/plugin/rpc/drain.go -- MethodDrain, DrainInput, DrainOutput, DrainCeilingSeconds -->
<!-- source: internal/component/plugin/stage1/stage1_validators.go -- ValidateDrainDecl -->
<!-- source: internal/component/plugin/server/drain.go -- BeginDrain, DrainRound.Run -->

**Timeout:** 5s per stage (configurable via `timeout` in plugin config).

**Subscription timing:** Subscriptions receive FUTURE events only. To get current state:
1. Subscribe to events first
2. Query `bgp peer * show` for existing peer states
3. Process both query results and incoming events

---

## Subsystem Discovery

Before subscribing to events from a subsystem, plugins should check availability:

```
show system subsystem list
```

Response (built by `SystemSubsystemListResponse`):
```json
{
  "type": "response",
  "response": {
    "status": "done",
    "data": {
      "subsystems": [
        {"name": "bgp-hostname", "stage": "Running", "running": true, "command-count": 0, "process-mode": "internal"},
        {"name": "my-ddos", "stage": "Running", "running": true, "command-count": 3, "process-mode": "external", "pid": 12345}
      ],
      "count": 2
    }
  }
}
```
Each row carries `process-mode` (`"internal"` for in-daemon plugins or `"external"` for forked processes) and includes `pid` only for forked processes with a live OS PID.
<!-- source: internal/component/plugin/server/system.go -- SystemSubsystemListResponse -->

Subscribing to unavailable subsystem returns error:
```json
{"type":"response","response":{"status":"error","data":"rib not available"}}
```

---

## Event Discovery

Each subsystem that supports events provides an `event list` command:

```
bgp event list
```

Response:
```json
{"type":"response","response":{"status":"done","data":{"events":["update","open","notification","keepalive","refresh","state","negotiated"]}}}
```

```
rib event list
```

Response:
```json
{"type":"response","response":{"status":"done","data":{"events":["cache","route"]}}}
```

---

## Error Codes

Errors are returned as strings in `data` field:

| Error Message | Cause |
|---------------|-------|
| `unknown command` | Unrecognized verb |
| `invalid peer address` | Malformed IP in selector |
| `no peers match selector` | No peers found for selector |
| `no peers have family negotiated` | No peers support requested AFI/SAFI |
| `stale re-advertise withheld the route: a readvertise filter could not answer` | An LLGR (RFC 9494) stale re-advertise ran a readvertise filter of the peer's export chain (bgp-gr's `llgr-egress`) that could not answer, because its plugin's call failed or the plugin is gone, so nothing was decided for that peer |
| `stale re-advertise withheld the route: the modified UPDATE body could not be built` | The filter decided (Section 4.6 depreference), and the modified body could not be encoded |
| `invalid attribute` | Unrecognized attribute name |
| `missing required attribute` | Required field not provided |
| `parse error: <detail>` | Syntax error in command |
| `timeout` | Request timed out (default 30s) |
| `process not ready` | Plugin not yet at READY stage |
| `queue full` | Write queue backpressure triggered |
| `<subsystem> not available` | Subsystem not configured |

---

## Backpressure

| Constant | Value | Description |
|----------|-------|-------------|
| `WRITE_QUEUE_HIGH_WATER` | 1000 | Pause writes at this queue depth |
| `WRITE_QUEUE_LOW_WATER` | 100 | Resume when drained to this level |
| `PENDING_REQUEST_LIMIT` | 100 | Max pending requests per process |
| `DEFAULT_TIMEOUT` | 30s | Request timeout |
| `COMPLETION_TIMEOUT` | 500ms | Tab completion timeout |
| `RESPAWN_LIMIT` | 5 | Max restarts per 60s, after which the plugin is disabled |
| `MAX_TOTAL_RESPAWNS` | 20 | Max restarts over the life of the daemon |
<!-- source: internal/component/plugin/process/process.go -- Process backpressure -->

When backpressure triggers:
1. Events dropped for affected process
2. Warning logged
3. Counter incremented
4. Resumes when queue drains

---

## Text Format (Alternative Encoding)

When `bgp plugin encoding text` is set, events use human-readable text format (not JSON wrapper):

```
peer <ip> remote as <asn> <direction> <type> <msg-id> <fields...>
```

State events use `peer <ip> remote as <asn> state <state> [reason <reason>]`. Text format intentionally stays flat for human readability. No JSON wrapping is applied. `state up reason attached` is the up a reload sends to a process it attached to a session already up. For non-default VRFs delivered to VRF-aware plugins (`omitInstance = false`), text format inserts `network-instance <vrf>` before `peer-owner`; default-instance and VRF-pinned external streams omit it to stay byte-identical.
<!-- source: internal/component/bgp/format/text_human.go -- appendStateChangeText, appendFilterResultText -->
<!-- source: internal/component/bgp/format/text.go -- AppendOpen, AppendNotification, AppendKeepalive, AppendRouteRefresh -->

Examples:

```
peer 192.0.2.1 remote as 65001 state up
peer 192.0.2.1 remote as 65001 received update 1 origin igp path 65001 next 192.0.2.1 nlri ipv4/unicast add 10.0.0.0/24
peer 192.0.2.1 remote as 65001 sent keepalive 42
```

---

## Plugin Wire Format

All plugins use the unified `#<id> <verb> [<json>]\n` wire format (see `wire-format.md`).
There is no separate text mode. The same newline-delimited framing is used for both
the 5-stage startup handshake and post-startup concurrent RPCs.
<!-- source: pkg/plugin/rpc/mux.go -- MuxConn -->

---

## Plugin Registration

At Stage 1 a plugin sends the command paths it serves in the `commands`
list of `ze-plugin-engine:declare-registration`. A command entry names a
`ze:command` node. The node's `ze:help`, `description`, `ze:hidden` and
argument leaves supply the help and usage that Ze publishes. A command entry
carries none of them: Stage 1 decodes it strictly and gives a key it does not
know the ordinary unknown-key refusal, naming the key.
The `args` of an execution request carry the values an operator typed.

Ze removes the commands when the plugin process exits. See
[Plugin Commands](architecture.md#plugin-commands) for an example.

<!-- source: pkg/plugin/rpc/declaration.go -- DecodeDeclaration -->
<!-- source: internal/component/plugin/server/dispatch.go -- cleanupProcess -->

---

## Local-Render CLI Subsystem (`ze-cli` v1)

The `"ze-cli"` SSH subsystem reuses the `#<id>` correlated newline-JSON
request/response grammar (`#<id> <method> [<json>]`, `#<id> ok [<json>]`,
`#<id> error [<json>]`) and adds a stream-scoped server push frame
(`!<sid> <event> [<json>]`) for multiplexed UI deltas.
<!-- source: internal/component/cli/protocol/messages.go -- SubsystemName, ProtocolVersion, MaxControlBytes, MaxFrameBytes, MaxDecompressedBytes, CompressThreshold, MaxActiveStreams, EventStreamRingSize -->
<!-- source: internal/component/cli/protocol/codec.go -- DecodeFrame, EncodeFrame, FrameReader, OperErrToPayload, PayloadToOperErr -->

### Bounds and Compression

| Limit / Rule | Value | Behavior |
|--------------|-------|----------|
| `MaxControlBytes` | 65536 (64 KiB) | Maximum incoming client request line (excluding `\n`); oversized lines fail closed with `ErrControlTooLarge` |
| `MaxFrameBytes` | 4194304 (4 MiB) | Maximum server response or push frame (excluding `\n`) |
| `MaxDecompressedBytes` | 4194304 (4 MiB) | Enforced via `io.LimitReader(gz, MaxDecompressedBytes+1)`, rejecting decompression bombs at byte `4 MiB + 1` with `ErrDecompressedTooLarge` |
| `CompressThreshold` | 1024 bytes | Payloads >= 1024 bytes when `gzip: true` wrap in `{"encoding":"gzip+base64","data":"..."}` |
| `MaxActiveStreams` | 8 | Maximum concurrent `!<sid>` streams per session; a 9th `stream.open` returns `#<id> error` |
| State stream queue | depth 1 | `dashboard` and `confirm` coalesce to the latest snapshot/delta without blocking producers |
| Event stream queue | 64-entry ring | `ping`, `traceroute`, `monitor`, `ai`, and `editor` drop the oldest event on overflow and report `dropped` in the next `!<sid> data` frame |

### Methods, Deltas, and Push Events

- **Session & commands:** `hello` (protocol version negotiation exchanging
  `client-version` and `server-version`, schema hash match, and on
  `protocol-version` mismatch a 3-part `opererr` naming the router's Ze release
  version (`version.Release()`) alongside `ze ssh`), `schema.get` (optionally
  gzipped schema/command bundle), `cmd.exec`, `cmd.complete`, `cmd.history`, and
  `ping`.
- **Configuration deltas:** `config.enter`, `config.exec`, `config.tree`, and
  `config.exit` track canonical candidate hashes (`HashLines`) and incremental
  `tree-delta` line patches (`ComputeTreeDelta`, `ApplyTreeDelta`), falling back
  to `full-resync` when patch size exceeds threshold or generations mismatch.
- **Streams:** `stream.open` and `stream.close` multiplex `!<sid> data` and
  `!<sid> end` push frames; `dashboard` streams diff consecutive snapshots via
  `ComputeDashboardDelta` and emit changed/removed peer rows only.
- **Confirmed-commit window:** each `confirm` payload carries the daemon's own
  status line for the user of the session (`line`) and whether that user started
  the window (`own`). The owner reads a local countdown. Every other user reads
  whose window it is. When the window ends, `line` says how: its deadline
  reverted it, or another session closed it. `monitored` says that the open window
  is a `commit monitored`, which its owner does not have to confirm, and
  `confirm-monitored` says the same in the `hello` answer. `apply` carries the
  watched commit number (`confirm.HeartbeatStatus.Apply`) of an open monitored
  commit so `ze cli` compares it against its connection's heartbeat apply number
  instead of guessing ownership. `keep-failed` says that the
  period of a monitored commit ended well and that the store did not let Ze make the
  change permanent: the window is still `pending`, and `line` says what to type.
- **What other sessions did:** the client opens the `editor` stream when it
  enters configuration mode. The daemon looks at the shared draft and at the
  window every 2 seconds, and pushes only what is new: a `notice` for the
  operator, `window-end` with the line that says how a window ended when no `confirm`
  stream told it, `changed` when the client must fetch `config.tree` again, and
  `confirm-pending` when a window opened. The client sends no request to ask, so
  an idle session still meets the SSH idle timeout.
- **Leaving the editor:** `exit-safe` in the `config.enter`, `config.exec` and
  `config.tree` answers says that leaving loses nothing. The session has no
  change of its own, or the draft holds every one. Without it, a client with
  pending changes asks before it leaves.
- **Heartbeats are not in this protocol:** `ServerSession` answers one request at a
  time, so a heartbeat would wait behind a long command. The client's announcement
  at login and the heartbeats of `commit monitored` are SSH global requests on the
  same connection
  ([SSH Architecture](../ssh/README.md#heartbeat-requests-of-commit-monitored)).
- **Refusals:** a refusal carries `problem`, `why` and `fix`. `cause` is the text
  of the error it wraps, such as the line and the key a parser refused, and the
  client shows it after `why`.
<!-- source: cmd/ze/hub/cli_subsystem_streams.go -- confirmWindowView -->
<!-- source: cmd/ze/hub/cli_subsystem_editor_stream.go -- editorStreamWorker, editorStreamPayload -->
<!-- source: internal/component/cli/model_shared_news.go -- PollShared, ExitSafe, remoteEditorWatch -->
<!-- source: internal/component/cli/protocol/messages.go -- OperErrPayload, StreamKindEditor -->
<!-- source: internal/component/cli/protocol/delta.go -- HashLines, ComputeTreeDelta, ApplyTreeDelta, ComputeDashboardDelta, ApplyDashboardDelta -->
<!-- source: internal/component/cli/protocol/stream.go -- streamQueue, ClientStream -->
<!-- source: internal/component/cli/protocol/server.go -- ServerSession, NewServerSession, ServerSession.Run -->
<!-- source: internal/component/cli/protocol/client.go -- ClientSession, NewClientSession -->

---

## References

- `architecture.md` - Full API architecture
- `process-protocol.md` - Plugin startup details
- `commands.md` - Command syntax details
- `cli.md` - JSON output format details
- `capability-contract.md` - GR/RR capability handling
