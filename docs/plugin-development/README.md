# Ze Plugin Development Guide

Parent: [Ze Documentation](../README.md)

This guide explains how to create plugins for ze. Plugins extend ze's functionality by handling BGP events, providing commands, managing address families, and injecting custom capabilities.

## Quick Start (5 minutes)

### 1. Create a Plugin

```go
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func main() {
	reg := &sdk.Registration{
		Receives: []sdk.MessageReceiveDecl{{Message: "bgp:update"}},
	}
	os.Exit(sdk.RunOrDeclare(reg, func() int {
		if err := start(reg); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	}))
}

func start(reg *sdk.Registration) error {
	p, err := sdk.NewFromEnv("my-plugin")
	if err != nil {
		return err
	}
	defer p.Close()

	// Register event handler (receives BGP events as JSON strings).
	p.OnEvent(func(event string) error {
		fmt.Println("event:", event)
		return nil
	})

	// Register config handler (receives config sections during startup).
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		for _, s := range sections {
			fmt.Printf("config root=%s data=%s\n", s.Root, s.Data)
		}
		return nil
	})

	return p.Run(context.Background(), reg)
}
```
<!-- source: pkg/plugin/sdk/sdk_query.go -- RunOrDeclare -->
<!-- source: pkg/plugin/sdk/sdk.go -- NewFromEnv, Run, Plugin -->
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnEvent, OnConfigure, SetEventFormat, SetEncoding, SetEnvelope -->
<!-- source: pkg/plugin/sdk/sdk_types.go -- Registration, FamilyDecl, ConfigSection, MessageReceiveDecl -->

### 2. Build and Test

```bash
go build -o my-plugin
```

`ze plugin test [options] <config-file>` inspects plugin YANG loading and config delivery. It does not validate an arbitrary plugin binary. To exercise an external binary, run ze with a config that declares it in `bus { endpoint <name> { external { run ...; } } }`, or add a functional test that starts the plugin through the normal process manager.
<!-- source: internal/component/plugin/cli/test_cmd.go -- cmdPluginTest usage -->

To check that a program in any language behaves as a plugin, run the
conformance checker on its run string:

```bash
ze show plugin conformance run "./my-plugin"
```

The checker starts the program in declare mode and writes one row for each
check, with a verdict of `pass`, `fail` or `not-judged`. It exits 0 when no row
failed, 1 when a row failed, and 2 when the run did not happen. Inside the Ze
repository, `./le plugin conformance check run "./my-plugin"` runs the same
checker. A `not-judged` row is a behavior this version does not check, such as
the TLS connect-back and Stages 2 to 5, so test those under a daemon. The rows,
the exit codes and a sample report are in [testing.md](testing.md), "Checking
That a Program Is a Valid Plugin".
<!-- source: internal/component/plugin/conformance/register.go -- dataConformance, init -->
<!-- source: internal/le/plugin/conformance/actions.go -- runCheck -->

### 3. Configure Ze

```ze-bus-external
bus {
    hub {
        server local {
            ip 127.0.0.1;
            port 12700;
            secret "change-this-token-to-at-least-32-chars";
        }
    }

    endpoint my-plugin {
        external {
            run "./my-plugin";
        }
        encoding json;
    }
}
```

With nothing else written, the plugin receives and sends the messages it
declared in Stage 1 (`Receives` and `Sends`). To restrict delivery to specific
peers or messages, the operator adds a `receive` or `send` filter on the
endpoint (for example `receive { from [ /bgp/peer/transit-a ]; allow [ bgp:update bgp:state ]; }`)
or a `bus` block on the peer itself. To run an unmodified external plugin or
ExaBGP script inside a named VRF, add `network-instance <vrf>;` inside the
`endpoint` block: the daemon delivers only that VRF's events (with
`network-instance` omitted on the wire) and stamps inbound requests to that
VRF. See `docs/guide/plugins.md` and [protocol.md](protocol.md#optional-network-instance-scoping-and-vrf-pinned-endpoints).
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- leaf network-instance -->
<!-- source: internal/component/plugin/server/endpoint_network_instance.go -- enforceEndpointNetworkInstance -->

The engine sets these environment variables before launching the plugin process:

| Variable | Purpose |
|----------|---------|
| `ZE_PLUGIN_HUB_HOST` | TLS host to connect to (default 127.0.0.1) |
| `ZE_PLUGIN_HUB_PORT` | TLS port to connect to (default 12700) |
| `ZE_PLUGIN_HUB_TOKEN` | Per-plugin auth token (unique per plugin, cleared from env after read) |
| `ZE_PLUGIN_CA_PEM` | PEM certificate authority root that issued the engine's TLS certificate |
| `ZE_PLUGIN_NAME` | Plugin name as configured in ze |

Each plugin receives its own unique auth token. The token is bound to the plugin name: a plugin cannot use its token to authenticate as a different plugin. The token is automatically cleared from the OS environment after the SDK reads it, so it is not visible in `/proc/<pid>/environ`.

`ZE_PLUGIN_CA_PEM` is required. The SDK validates the engine's certificate chain against that root and against nothing else, so a man in the middle needs a certificate the engine's own authority issued. An absent or unparsable root is an error before the dial, not a connection with verification turned off.
<!-- source: pkg/plugin/sdk/sdk.go -- NewFromTLSEnv, env var registrations -->
<!-- source: internal/component/plugin/process/process.go -- startExternal env var setup -->

## What Can Plugins Do?

- **Handle BGP events** -- Receive UPDATE, OPEN, peer state changes as JSON
- **Provide commands** -- Expose custom commands via the API
- **Manage address families** -- Encode/decode NLRI for custom address families
- **Extend configuration** -- Add config sections with YANG schemas
- **Validate config changes** -- Accept or reject config during reload
- **Apply config diffs** -- React to config changes at runtime
- **Inject capabilities** -- Add BGP capabilities to OPEN messages
- **Validate OPEN messages** -- Accept or reject peer sessions
- **Emit events** -- Push events for other plugins to consume
- **Dispatch commands** -- Invoke commands on other plugins through the engine
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnEvent, OnConfigure, OnExecuteCommand, OnEncodeNLRI, OnDecodeNLRI, OnConfigVerify, OnConfigApply, OnValidateOpen -->

The decode handler an address family registers takes an add-path flag and a
withdraw flag beside the hex:
`func(family string, hex string, addPath, withdraw bool) (any, error)`. RFC 7911
Section 3 puts a 4-octet Path Identifier ahead of each NLRI once ADD-PATH is
negotiated, and the octets do not announce it. `docs/plugin-development/handlers.md`,
"NLRI Handlers", carries the example.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- DecodeNLRIHandler, OnDecodeNLRI -->
<!-- source: pkg/plugin/sdk/sdk_engine.go -- EmitEvent, DispatchCommand -->

## Architecture

```
Ze Engine                          Plugin
    |                                |
    |<-- Stage 1: declare-registration ---|  Plugin declares families, commands, YANG modules
    |--- ok ---------------------------->|
    |                                |
    |--- Stage 2: configure ------------>|  Engine sends config sections
    |<-- ok -----------------------------|
    |                                |
    |<-- Stage 3: declare-capabilities ---|  Plugin declares BGP capabilities
    |--- ok ---------------------------->|
    |                                |
    |--- Stage 4: share-registry ------->|  Engine shares command registry
    |<-- ok -----------------------------|
    |                                |
    |<-- Stage 5: ready ------------------|  Plugin completes the startup handshake
    |--- ok ---------------------------->|
    |                                |
    |--- deliver-batch --------------->|  Runtime: BGP events
    |<-- ok ----------------------------|
    |                                |
    |--- execute-command ------------->|  Runtime: command execution
    |<-- head, records, terminator ----|
    |                                |
    |<-- update-route ------------------|  Runtime: plugin sends routes
    |--- ok {"peers-affected":2} ----->|
    |                                |
    |--- bye -------------------------->|  Live removal
    |<-- ok ----------------------------|
```

A daemon stop sends no `bye`: the engine closes the connection and `Run`
returns nil.
After Stage 5, the SDK calls the optional `OnStarted` handler before entering
the event loop. A handler error makes `Run` return an error.
<!-- source: pkg/plugin/sdk/sdk.go -- Run (stages 1-5) -->
<!-- source: pkg/plugin/rpc/types.go -- DeclareRegistrationInput, ConfigureInput, DeclareCapabilitiesInput, ShareRegistryInput, ReadyInput, ExecuteCommandInput, UpdateRouteInput, ByeInput -->

External plugins communicate via a single bidirectional TLS connection using the `#<id> <verb> [<json>]` wire format. MuxConn multiplexes concurrent RPCs by distinguishing responses (`ok`/`error`) from requests (method name as verb).
<!-- source: pkg/plugin/rpc/message.go -- ParseLine, AppendRequest, AppendResult, AppendError -->

For internal plugins (running as goroutines inside the engine), startup uses a `net.Pipe`, and after Stage 5 DirectBridge bypasses the pipe for supported hot paths.
<!-- source: pkg/plugin/sdk/sdk.go -- NewWithConn, bridge discovery -->

## Documentation

| Guide | Description |
|-------|-------------|
| [protocol.md](protocol.md) | 5-stage protocol details |
| [schema.md](schema.md) | YANG schema authoring |
| [handlers.md](handlers.md) | Config verify/apply handlers |
| [commands.md](commands.md) | Adding commands |
| [metrics.md](metrics.md) | Registering Prometheus metrics in plugins |
| [testing.md](testing.md) | Testing your plugin |

## Example Plugins

- [Go Example](../../examples/plugin/go/) -- The example plugin on the Go SDK:
  its config, command and rpc modules, and the two commands they define
- [Python Example](../../examples/plugin/python/) -- The same plugin with no Go
  SDK: a one-file library over the wire protocol, and a plugin that brings the
  same three YANG modules and answers the same two commands

## SDK Reference

The Go SDK (`pkg/plugin/sdk`) provides:
<!-- source: pkg/plugin/sdk/sdk.go -- Plugin struct -->
<!-- source: pkg/plugin/sdk/sdk_types.go -- all type aliases -->

### Core Types

| Type | Purpose |
|------|---------|
| `sdk.Plugin` | Main plugin struct, created via `NewFromEnv` or `NewWithConn` |
| `sdk.Registration` | Stage 1 declaration (= `rpc.DeclareRegistrationInput`), passed to `Run` and `RunOrDeclare` by pointer. `Run` copies it at entry and refuses `nil` |
| `sdk.FamilyDecl` | Address family declaration (`Name` + `Mode`) |
| `sdk.CommandDecl` | `Name` gives the command path. Optional fields describe the answer, completion, examples, failures and timeout. The command's YANG node defines its help, visibility and arguments |
| `sdk.SchemaDecl` | One YANG module the plugin brings (`Module` + `Namespace` + `YANGText` + `Handlers`). `Registration.Schemas` holds one entry for each module |
| `sdk.ConfigSection` | Config section (`Root`, `Data` and optional `Resolved`) |
| `sdk.ConfigDiffSection` | Config diff (`Root`, `Added`, `Removed`, `Changed` and optional `Resolved`) |
| `sdk.CapabilityDecl` | BGP capability for OPEN injection |
| `sdk.RegistryCommand` | Command in the shared registry |
<!-- source: pkg/plugin/sdk/sdk_types.go -- Registration, FamilyDecl, CommandDecl, SchemaDecl, ConfigSection, ConfigDiffSection, CapabilityDecl, RegistryCommand -->
<!-- source: pkg/plugin/rpc/types.go -- DeclareRegistrationInput, FamilyDecl, CommandDecl, SchemaDecl, ConfigSection, CapabilityDecl, RegistryCommand -->

### Constructors

| Function | Purpose |
|----------|---------|
| `sdk.NewFromEnv(name)` | Connect via TLS using the `ZE_PLUGIN_*` env vars above. Returns `(*Plugin, error)` |
| `sdk.NewWithConn(name, conn)` | Create from existing `net.Conn` (internal plugins, testing) |

<!-- source: pkg/plugin/sdk/sdk.go -- NewFromEnv, NewWithConn -->

### Callback Registration (call before `Run`)

| Method | Handler Type | When Called |
|--------|-------------|------------|
| `OnConfigure` | `ConfigureHandler` | Stage 2: engine delivers config |
| `OnShareRegistry` | `ShareRegistryHandler` | Stage 4: engine shares command registry |
| `OnEvent` | `EventHandler` | Runtime: BGP event delivery |
| `OnExecuteCommand` | `ExecuteCommandHandler` | Runtime: command execution |
| `OnEncodeNLRI` | `EncodeNLRIHandler` | Runtime: NLRI encoding request |
| `OnDecodeNLRI` | `DecodeNLRIHandler` | Runtime: NLRI decoding request |
| `OnConfigVerify` | `ConfigVerifyHandler` | Reload: validate candidate config |
| `OnConfigApply` | `ConfigApplyHandler` | Reload: apply config diff. A plugin with `WantsConfig` registers it or calls `DeclareAppliesNothing(reason)`; with neither, every reload that reaches it is refused |
| `OnValidateOpen` | `ValidateOpenHandler` | Runtime: validate OPEN messages |
| `OnPeerReady` | `PeerReadyHandler` | Runtime: say whether a peer may start, required with a filter that declares `PeersWait` |
| `OnBye` | `ByeHandler` | Live removal (reason `removed`) or a subsystem stop. A daemon stop sends no `bye`: it closes the connection and `Run` returns |
| `OnStarted` | `StartedHandler` | Post-startup: safe to make engine calls |
| `OnStopping` | `func()` | The event loop has ended and `Run` is about to join the event handler that still runs: end the engine calls of that handler |

<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- all On* methods -->
<!-- source: pkg/plugin/sdk/sdk_stopping.go -- OnStopping -->

### Configuration Methods (call before `Run`)

| Method | Purpose |
|--------|---------|
| `SetEventFormat(format string)` | Wire event format preference (`"full"`, `"parsed"`, `"json"`) applied when Stage 1 `Receives` activate |
| `SetEncoding(enc string)` | Set event encoding preference (`"json"` or `"text"`) |
| `SetEnvelope(enabled bool)` | Wrap delivered events in `rpc.EventEnvelope` (`{namespace, event, payload}`) |
| `DeclareCapabilitiesFrom(extract CapabilityExtractor)` | Register the extractor whose Stage 2 output is the Stage 3 capability declaration; each reload's config-verify answer carries its output for the candidate, which the engine installs |

<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- SetEventFormat, SetEncoding, SetEnvelope -->
<!-- source: pkg/plugin/sdk/capability_declaration.go -- DeclareCapabilitiesFrom -->

### Engine Calls (call after startup, typically in `OnStarted` or `OnEvent`)

| Method | Purpose |
|--------|---------|
| `UpdateRoute(ctx, peerSelector, command)` | Inject route updates to matching peers |
| `DispatchCommand(ctx, command)` | Route a command through the engine's dispatcher |
| `DispatchCommandResult(ctx, command)` | The same, with the warning lines the command stated |
| `EmitEvent(ctx, namespace, eventType, direction, peerAddress, event)` | Push events to subscribers |
| `UnsubscribeEvents(ctx)` | Stop event delivery |
| `DecodeNLRI(ctx, family, hex, addPath, withdraw)` | Decode NLRI via engine registry |
| `EncodeNLRI(ctx, family, args)` | Encode NLRI via engine registry |
| `DecodeMPReach(ctx, hex, addPath)` | Decode MP_REACH_NLRI attribute |
| `DecodeMPUnreach(ctx, hex, addPath)` | Decode MP_UNREACH_NLRI attribute |
| `DecodeUpdate(ctx, hex, addPath)` | Decode full UPDATE message body |
| `RaiseIssue(ctx, Issue)` | Raise a problem on the daemon's report bus under the plugin's name, with the command that fixes it; `show doctor` reports it |
| `ClearIssue(ctx, code, subject)` | Clear the active warning `RaiseIssue` raised |
| `*InInstance(...)` helpers | VRF-scoped variants (`UpdateRouteSelWithMetaResultInInstance`, `ReleaseCachedInInstance`, `RouteMetricsInInstance`, `RouteMetricsProspectiveInInstance`, `InjectWireRouteInInstance`, `DispatchCommandInInstance`, `DispatchCommandResultInInstance`, `DispatchCommandArgsInInstance`, `DispatchCommandArgsResultInInstance`, `EmitEventInInstance`, `EmitEventAppliedInInstance`, `ClearIssueInInstance`) plus `Issue.NetworkInstance` for multi-VRF plugins (`""` = `default`) |
| `ResolveDNS(ctx, name, qtype)` | Resolve a DNS name through the daemon's central DNS client (`ze-plugin-engine:resolve-dns`). In a forked plugin process, `sdk.Plugin.Run` automatically registers `p.ResolveDNS` in `internal/core/network` so any name dialed through Ze's shared dialer asks the hub rather than `/etc/resolv.conf` |

<!-- source: pkg/plugin/sdk/sdk_engine.go -- all exported methods, UpdateRouteSelWithMetaResultInInstance, DispatchCommandInInstance, EmitEventInInstance, ResolveDNS -->
<!-- source: pkg/plugin/sdk/sdk_emit_applied.go -- EmitEventAppliedInInstance -->
<!-- source: pkg/plugin/sdk/sdk.go -- Plugin.Run DNS client registration -->
<!-- source: pkg/plugin/sdk/report.go -- Issue, RaiseIssue, ClearIssue, ClearIssueInInstance -->

For DNS resolution inside a forked plugin, Ze keeps one central registration in
`internal/core/network` (`RegisterDNSClient`); the earlier `pkg/plugin/rpc`
DNS resolver registration was removed. When `sdk.Plugin.Run` starts an external
plugin process, it registers `p.ResolveDNS` into `internal/core/network` for
the lifetime of `Run` so outbound hostname dials go through the hub's cached
DNS client and never touch `/etc/resolv.conf`.
<!-- source: internal/core/network/source/lookup.go -- RegisterDNSClient, LookupHost -->
<!-- source: pkg/plugin/sdk/dns_lookup_test.go -- TestSDKRegistersTheHubLookup -->

A plugin reports a problem with `RaiseIssue`, never with
`internal/core/report` directly: a forked plugin's own report bus is a copy in
its process that nothing reads. `Issue.Code` is a registered event code, and
the engine refuses any other, a field past its bound, a raise flood and a new
warning past the plugin's share of active warnings
(`docs/architecture/api/process-protocol.md`, "Plugin problems").
Unlike the other engine calls, `RaiseIssue` and `ClearIssue` may be called
before startup ends, from `OnConfigure` or a worker it started: while `Run`
drives the handshake the SDK holds them, in order, and sends them once the
engine has accepted ready. Any other engine call made then is served only
when it is a configure-safe operation; the engine answers every other one with
an error, and startup goes on (`process-protocol.md`, "Engine calls between
configure and ready").

### Lifecycle

| Method | Purpose |
|--------|---------|
| `Run(ctx, Registration)` | Execute 5-stage startup + event loop. Returns `nil` on clean shutdown |
| `Close()` | Close connections. Safe to call multiple times |

<!-- source: pkg/plugin/sdk/sdk.go -- Run, Close -->

Every error `Run` returns before stage 5 completes is a `*sdk.StartupError`
naming the stage (`Stage`, `Method`) and wrapping the cause; no error after it
is. Tell a plugin that never started from one that started and then stopped
with `errors.As`, never by reading the message, and log each under its own
doctor code: `doctor-plugin-startup-phase-failed` for a startup failure,
`doctor-plugin-stopped` for a later one. A connection the engine closes during
stage 5 is a clean shutdown, and `Run` returns `nil`.

```go
if err := p.Run(ctx, &sdk.Registration{}); err != nil {
	if _, startup := errors.AsType[*sdk.StartupError](err); startup {
		log.Error("plugin startup failed", "code", "doctor-plugin-startup-phase-failed", "error", err)
	} else {
		log.Error("plugin stopped", "code", "doctor-plugin-stopped", "error", err)
	}
}
```

<!-- source: pkg/plugin/sdk/startup_error.go -- StartupError, startupFailure -->
<!-- test: pkg/plugin/sdk/startup_error_test.go TestRunMarksStartupFailure -->
<!-- test: pkg/plugin/sdk/startup_error_test.go TestRunPostReadyFailureUnmarked -->

### Complete Example

```go
p, err := sdk.NewFromEnv("my-plugin")
if err != nil {
    log.Fatal(err)
}
defer p.Close()

// Register callbacks.
p.OnConfigure(func(sections []sdk.ConfigSection) error {
    // Process config during startup.
    return nil
})

p.OnEvent(func(event string) error {
    // Handle BGP events (UPDATE, peer state, etc.).
    return nil
})

p.OnExecuteCommand(func(serial, command string, args []string, peer string, pipe []sdk.PipeOperation) (string, any, error) {
    // Handle command execution. Return (status, data, error).
    return "done", `{"status":"running"}`, nil
})

// Run the plugin (Stage 1 Receives declares which bus messages to receive).
// Each declared command is the path of a ze:command node of the plugin's -cmd
// module (myCmdYANG here holds `show my-plugin status`), or Stage 1 refuses it.
err = p.Run(context.Background(), &sdk.Registration{
    Families: []sdk.FamilyDecl{{Name: "ipv4/unicast", Mode: "both"}},
    Receives: []sdk.MessageReceiveDecl{{Message: "bgp:update"}},
    Commands: []sdk.CommandDecl{{Name: "show my-plugin status"}},
    Schemas: []sdk.SchemaDecl{
        {Module: "my-plugin-conf", Namespace: "urn:example:my-plugin:conf", YANGText: myYANG, Handlers: []string{"my-prefix"}},
        {Module: "my-plugin-cmd", Namespace: "urn:example:my-plugin:cmd", YANGText: myCmdYANG},
    },
})
```

The command module ([commands.md](commands.md)) is the node of the command
the example declares:

```yang
module my-plugin-cmd {
    namespace "urn:example:my-plugin:cmd";
    prefix mycmd;
    import ze-extensions { prefix ze; }

    container show {
        config false;
        container my-plugin {
            config false;
            ze:help "Inspect my-plugin.";
            description "Check the state of the plugin and its services.";
            container status {
                config false;
                ze:command "my-plugin:show-status";
                ze:help "Show plugin status.";
                description "Check whether my-plugin is ready to serve requests.";
            }
        }
    }
}
```
<!-- source: pkg/plugin/sdk/sdk.go -- Run -->
<!-- source: pkg/plugin/sdk/sdk_types.go -- Registration, FamilyDecl, CommandDecl, SchemaDecl -->
