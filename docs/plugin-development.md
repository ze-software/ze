# Write a plugin

Add a configuration section and a CLI command to Ze. Run the Python
plugin, change its output and check the result from a second terminal.
You can also [run the command in Go](#use-the-go-sdk). In the BGP lab,
use either language to [watch a session](#watch-a-bgp-session) and
[change a route's local preference](plugin-development/handlers.md#route-filters).
<!-- source: examples/plugin/go/main.go -- declaration, monitor.command -->
<!-- source: examples/plugin/python/acme_monitor.py -- status -->

## Run the Python example

For the [Python example](https://github.com/ze-software/ze/blob/main/examples/plugin/python/acme_monitor.py), you need Python 3.9 or later,
two terminals and a free TCP port 2223 on an isolated Linux lab host.
Follow [Build from source](guide/quickstart.md#build-from-source) first.
Start both terminals in the root of the Ze checkout. Use a path without
spaces for this example.
<!-- source: examples/plugin/python/README.md -- Python prerequisites and modules -->
<!-- source: examples/plugin/python/acme_monitor.py -- status, target -->

In the first terminal, copy the plugin and its Python library to a private
lab directory and start Ze. Keep this terminal open for the next step.
The shell puts the full path to the plugin in the configuration. The
SSH listener binds to loopback. Use these public credentials only in the lab.

```bash
lab=$(mktemp -d /tmp/ze-plugin.XXXXXXXX) && (
    set -e
    umask 077
    cp examples/plugin/python/acme_monitor.py examples/plugin/python/ze_plugin.py "$lab/"
    printf 'Plugin lab directory: %s\n' "$lab"
    cat > "$lab/ze.conf" <<EOF
environment {
    ssh {
        enabled true
        server main {
            ip 127.0.0.1
            port 2223
        }
    }
}
system {
    dns {
        resolv-conf-path ""
    }
    authentication {
        user lab {
            plaintext-password lab
        }
    }
}
bus {
    endpoint acme-monitor {
        external {
            run "python3 $lab/acme_monitor.py";
        }
        encoding json;
    }
}
acme-monitor {
    target web.example.net
    interval 3
}
EOF
    ./ze start "$lab/ze.conf"
)
```
<!-- source: examples/quickstart/r1.conf -- loopback SSH, lab user and DNS settings -->
<!-- source: test/plugin/external-yang-command-python.ci -- python.conf and external command registration -->

Wait for `Ze running.` in the first terminal. In the second, ask the plugin
for its current settings.

```bash
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2223 --user lab -c "show acme-monitor status"
```

Look for target `web.example.net` and interval `3`. The answer confirms
that Ze loaded the plugin's schema, applied the configuration and dispatched
your command to Python. It does not test connectivity to the target.
<!-- source: examples/plugin/python/acme_monitor.py -- apply, _store, status -->
<!-- source: test/plugin/external-yang-command-python.ci -- startup and status response -->
<!-- source: internal/component/cli/client/main.go -- remote SSH command execution -->

If the connection fails, check the startup log for a busy port or a missing
Python executable. If you get an unknown command, check that you connected
to this instance and look for `acme-monitor: applied` in the log.
Press Ctrl+C in the first terminal to stop Ze.
<!-- source: examples/plugin/python/acme_monitor.py -- apply -->
<!-- source: cmd/ze/hub/main.go -- waitLoop -->

### Change the command output

In the first terminal, open `"$lab/acme_monitor.py"` in your editor.
The `@plugin.command("show acme-monitor status")` decorator connects the
CLI command to the `status` function. Replace only the return line in that
function, keeping the check for an unconfigured target.

```python
    return {"target": state["target"], "interval": _interval_text(), "lab": "local"}
```

Save the file and restart Ze in the same terminal.

```bash
./ze start "$lab/ze.conf"
```

Repeat the remote CLI command in the second terminal. Look for `local`
alongside the target and interval.
Press Ctrl+C to stop Ze. Keep the private directory for the Go example.
<!-- source: examples/plugin/python/acme_monitor.py -- status -->

## Use the Go SDK

The [Go monitor](../examples/plugin/go/main.go) defines the same commands
and configuration as the Python monitor. Its `declaration` lists the YANG
modules and commands. In `start`, `OnExecuteCommand` connects both commands
to `monitor.command`.
<!-- source: examples/plugin/go/main.go -- declaration, start, monitor.command -->

To start directly with Go, use the [first terminal block](#run-the-python-example)
with two changes. Replace `cp` with the build command below, omitting
the trailing `&&`. Set the endpoint's run line to `run "$lab/acme-monitor";`.

If you ran the Python example, stop it first. In terminal one, run the
whole block below from the checkout root. This reuses the `lab` directory
and changes only the program that Ze starts.

```bash
CGO_ENABLED=0 go build -mod=vendor -o "$lab/acme-monitor" examples/plugin/go/main.go &&
sed "s|python3 $lab/acme_monitor.py|$lab/acme-monitor|" "$lab/ze.conf" > "$lab/go.conf" &&
./ze start "$lab/go.conf"
```
<!-- source: examples/plugin/go/main.go -- main, start -->
<!-- source: go.mod -- Ze module and Go toolchain -->

When Ze is running, use the second terminal to look up the configured target.

```bash
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2223 --user lab -c "show acme-monitor target web.example.net"
```

Expect `web.example.net` and interval `3`. Try `nosuch` as the last word.
The plugin reports the unknown target and suggests `show acme-monitor status`.
See [Adding commands](plugin-development/commands.md#what-the-operator-gets)
to compare this error with an argument that Ze refuses before dispatch.
Stop Ze with Ctrl+C. You can now remove the monitor lab directory.
<!-- source: examples/plugin/go/main.go -- monitor.command -->
<!-- source: test/plugin/external-yang-command-python.ci -- configured and unknown targets -->

## Watch a BGP session

Use this lab independently of the monitor. The `watch` plugin logs peer
state changes and UPDATEs. Its `prefer` import filter changes local preference
from 100 to 200 and accepts other values unchanged. First, leave the filter
out of the policy to observe the original route.
<!-- source: pkg/plugin/rpc/types.go -- DeclareRegistrationInput, MessageReceiveDecl, FilterDecl -->

Use three terminals at the checkout root on an isolated Linux host.
[Build Ze](guide/quickstart.md#build-from-source) first. The
[two-peer lab](guide/quickstart.md#local-two-peer-lab) uses loopback ports
1179, 2179, 2221 and 2222. Use the public credentials `lab` / `lab` only in this lab.
In terminal one, create a private directory and choose **one** implementation.
<!-- source: examples/quickstart/r1.conf -- r1 listener and peer -->
<!-- source: examples/quickstart/r2.conf -- r2 listener and peer -->

```bash
lab=$(mktemp -d /tmp/ze-watch.XXXXXXXX)
printf 'Save the plugin in %s\n' "$lab"
```

### Go event and filter callbacks

Save this program as `"$lab/watch.go"`. The SDK uses `Receives` to
subscribe and `OnEvent` to handle each message. `RunOrDeclare` answers
a declaration query without opening a connection. On a live start,
`NewFromEnv` reads the token from `ZE_PLUGIN_HUB_TOKEN` and the certificate
authority root from `ZE_PLUGIN_CA_PEM`. Let Ze start the plugin so that
it supplies both values.
<!-- source: pkg/plugin/sdk/sdk_query.go -- RunOrDeclare, runOrDeclare -->
<!-- source: pkg/plugin/sdk/sdk.go -- NewFromEnv, dialAndAuth, Plugin.Run -->
<!-- source: internal/component/plugin/server/bus_catalog.go -- registerReceiveDeclarations -->

```go
package main

import (
    "context"
    "encoding/json"
    "fmt"
    "os"

    "github.com/ze-software/ze/pkg/plugin/rpc"
    "github.com/ze-software/ze/pkg/plugin/sdk"
)

func main() {
    reg := &sdk.Registration{
        Receives: []sdk.MessageReceiveDecl{
            {Message: "bgp:state"},
            {Message: "bgp:update"},
        },
        Filters: []sdk.FilterDecl{{
            Name: "prefer", Direction: sdk.FilterImport,
            Reads: []string{"local-preference"},
            Sets: []string{"local-preference"},
        }},
    }
    os.Exit(sdk.RunOrDeclare(reg, func() int {
        if err := start(reg); err != nil {
            fmt.Fprintln(os.Stderr, "watch:", err)
            return 1
        }
        return 0
    }))
}

func start(reg *sdk.Registration) error {
    p, err := sdk.NewFromEnv("watch")
    if err != nil {
        return err
    }
    defer p.Close()

    p.OnEvent(func(event string) error {
        _, err := fmt.Fprintln(os.Stderr, "watch:", event)
        return err
    })
    p.OnFilter(func(route *sdk.FilterRoute) (*sdk.FilterUpdateOutput, error) {
        fields, err := route.Fields()
        if err != nil {
            return nil, err
        }
        var attrs struct {
            Preference uint32 `json:"local-preference"`
        }
        if err := json.Unmarshal(fields, &attrs); err != nil {
            return nil, err
        }
        if attrs.Preference != 100 {
            return &sdk.FilterUpdateOutput{Action: sdk.FilterAccept}, nil
        }
        return &sdk.FilterUpdateOutput{
            Action: sdk.FilterModify,
            Sets: []rpc.FilterSet{{
                Field: "local-preference", Action: rpc.FilterSetActionSet,
                Value: json.RawMessage("200"),
            }},
        }, nil
    })
    return p.Run(context.Background(), reg)
}
```
<!-- source: pkg/plugin/sdk/sdk_types.go -- Registration, MessageReceiveDecl, FilterDecl, FilterImport, FilterModify -->
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnEvent, OnFilter, answerFilterBatch -->
<!-- source: pkg/plugin/rpc/filter_slot.go -- FilterRoute.Fields -->
<!-- source: internal/component/bgp/policyview/fields_json.go -- AppendFields, writeLocalPreference -->
<!-- source: pkg/plugin/rpc/types.go -- FilterSet, FilterSetActionSet -->

Build the file and continue at [Start the peers](#start-the-peers).

```bash
CGO_ENABLED=0 go build -mod=vendor -o "$lab/watch" "$lab/watch.go" &&
run="$lab/watch"
```

### Python event and filter callbacks

Save this program as `"$lab/watch.py"`. The Python example library handles
startup and command dispatch. This lab extends its internal `_callbacks`
table to handle single events, batches and filter requests. Use the
library from the same checkout.
<!-- source: examples/plugin/python/ze_plugin.py -- Plugin.__init__, Plugin.registration, Plugin._dispatch -->

```python
from ze_plugin import Plugin


class Watch(Plugin):
    def __init__(self):
        super().__init__("watch")
        self._callbacks["ze-plugin-callback:deliver-event"] = self.event
        self._callbacks["ze-plugin-callback:deliver-batch"] = self.batch
        self._callbacks["ze-plugin-callback:filter-update"] = self.prefer

    def registration(self):
        reg = super().registration()
        reg["receives"] = [{"message": "bgp:state"}, {"message": "bgp:update"}]
        reg["filters"] = [{"name": "prefer", "direction": "import",
                           "reads": ["local-preference"],
                           "sets": ["local-preference"]}]
        return reg

    def event(self, request_id, params):
        self.log("watch: " + params["event"])

    def batch(self, request_id, params):
        for event in params["events"]:
            self.log("watch: " + event)

    def prefer(self, request_id, params):
        return {"verdicts": [self.verdict(route) for route in params["routes"]]}

    def verdict(self, route):
        if route["fields"].get("local-preference") != 100:
            return {"action": "accept"}
        change = {"field": "local-preference", "action": "set", "value": 200}
        return {"action": "modify", "sets": [change]}


Watch().run()
```
<!-- source: internal/component/plugin/ipc/rpc.go -- SendDeliverEvent, SendDeliverBatch -->
<!-- source: test/plugin/filter-wire-python-plugin.ci -- Python filter-update batch and verdicts -->

Copy the library beside the program. Use Python 3.9 or later.

```bash
cp examples/plugin/python/ze_plugin.py "$lab/" &&
run="python3 $lab/watch.py"
```
<!-- source: examples/plugin/python/README.md -- Python prerequisites -->

### Start the peers

In terminal one, add the chosen program to a copy of r1's bus configuration.
Keep the existing `bgp-rib` endpoint for the route check.

```bash
awk -v run="${run:?Choose and prepare a plugin first}" '
    { print }
    /^bus \{/ {
        print "    endpoint watch {"
        print "        external {"
        print "            run \"" run "\";"
        print "        }"
        print "        encoding json;"
        print "    }"
    }
' examples/quickstart/r1.conf > "$lab/r1.conf" &&
./ze start "$lab/r1.conf"
```
<!-- source: examples/quickstart/r1.conf -- bus and bgp-rib endpoint -->
<!-- source: test/plugin/external-yang-command-python.ci -- external program and JSON encoding -->

When r1 reports `Ze running.`, start r2 in terminal two. Give r2 a
separate directory for its store. Set its advertised local preference
to 100 so you can measure the effect of the filter.

```bash
peer=$(mktemp -d /tmp/ze-peer.XXXXXXXX) &&
sed '/next-hop 192\.0\.2\.2/a\                local-preference 100' examples/quickstart/r2.conf > "$peer/r2.conf" &&
./ze start "$peer/r2.conf"
```
<!-- source: examples/quickstart/r2.conf -- peer r1, update attribute and NLRI -->
<!-- source: test/plugin/bgp-as-migration-ibgp-treatment.ci -- explicit update local-preference -->

In terminal one, look for `watch:` followed by a state event with
`"state":"up"`. Look for `198.51.100.0/24` in the UPDATE from r2.
Ze relays the plugin's standard error to its log.
<!-- source: internal/component/bgp/format/text_json.go -- appendStateChangeJSON, appendFilterResultJSON -->
<!-- source: internal/component/plugin/process/process.go -- relayStderrFrom, classifyStderrLine -->

If the log stays quiet, run this command in terminal three. If the session
is down, check both terminals for port conflicts. If it is established,
check the `watch` endpoint's run path and the two `receives` names.

```bash
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2221 --user lab -c "show bgp peer"
```
<!-- source: internal/component/plugin/server/bus_catalog.go -- registerReceiveDeclarations -->
<!-- source: internal/component/cli/client/main.go -- runBGP -->

Keep both peers running to [compare the route before and after filtering](plugin-development/handlers.md#route-filters).
To finish here, press Ctrl+C in terminals two and one. You can then
remove the two private lab directories.

## Guide set

| Guide | Purpose |
|-------|---------|
| [Protocol](plugin-development/protocol.md) | Five-stage registration, runtime framing, requests, responses, and shutdown |
| [Schemas](plugin-development/schema.md) | Register YANG configuration and constraints |
| [Handlers](plugin-development/handlers.md) | Configure, verify, apply, event, and codec callbacks |
| [Commands](plugin-development/commands.md) | Declare commands and return structured results |
| [Testing](plugin-development/testing.md) | SDK harness, functional scenarios, and failure cases |
| [Metrics](plugin-development/metrics.md) | Register and expose plugin metrics without a second telemetry path |

The [plugin operator guide](guide/plugins.md) covers loading, dependencies, process bindings, subscriptions, filters, and the built-in catalog.

## Security model

- Each external process receives a token bound to its configured plugin name.
- The SDK validates the engine certificate chain against the supplied authority root, and refuses to dial without one.
- Configuration verification must fail closed on invalid candidate state.
- Commands remain subject to the shared dispatcher and authorization path.
- Plugin output must be structured and bounded because it crosses process and operator boundaries.
<!-- source: internal/component/plugin/ipc/tls.go -- authenticateWithName, TLSConfigWithRoot -->
<!-- source: pkg/plugin/sdk/sdk.go -- dialAndAuth -->
<!-- source: examples/plugin/go/main.go -- parseMonitor -->
<!-- source: examples/plugin/python/ze_plugin.py -- Plugin._on_execute_command -->

## Development workflow

1. Implement one registration or callback surface.
2. Test the callback with the SDK harness.
3. Add a functional scenario through the normal plugin process manager.
4. Verify malformed requests and unavailable dependencies.
5. Run the plugin against a minimal Ze configuration.
6. Check command discovery, YANG registration, events, shutdown, and reload.

Do not invent a private configuration parser, command transport, or metrics server. Register with the shared engine so the same surface remains available through CLI, web, REST, gRPC, and MCP.
