# How Ze exposes commands through MCP

An AI assistant can use the Model Context Protocol (MCP) to ask Ze which
routes it advertised to a BGP peer. Ze answers from its own routing
table. To find out which routes the peer accepted, the assistant needs
evidence from that peer.<a id="mcp-integration"></a>
<!-- source: internal/plugins/help/help_ai.go -- printRIBPipeline -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig, mcpDispatch -->

[Connect an MCP client to Ze](../../guides/mcp/overview/index.md) starts with a
read-only request on loopback. For a client on another machine, see
[MCP remote access](../../guides/mcp/remote-access/index.md).<a id="starting-the-mcp-server"></a>

## Discoverable command tools

A client needs to answer three different questions before it acts.

| Question | What Ze provides |
|----------|------------------|
| What does this build support? | `ze_reference` returns the commands, plugins, address families and schemas in this binary. |
| What can I call on this daemon? | `tools/list` returns the current tool names and input schemas. A group can offer several actions. | <!-- doc-links: ignore (MCP method name) -->
| Can I run this command? | Ze checks the caller's permissions when the client calls a tool. A tool can be visible to a caller who cannot run it. |
<!-- source: internal/component/aihelp/aihelp.go -- Build -->
<!-- source: internal/component/mcp/streamable_tools.go -- allTools, resolveToolCall, checkCommandScope -->

The daemon supplies two fixed tools.<a id="ai-command-reference"></a> `ze_reference` describes the binary.
`ze_execute` accepts a daemon command string. Ze builds the other tools
from registered commands. A client can use named inputs where the schema
provides them and apply the same pipe operations an operator uses to
filter the answer.
<!-- source: internal/component/mcp/tools.go -- handcraftedTools, groupCommands, buildToolDef, generatedCommand -->

The command list leaves out hidden commands and streaming operations that
cannot give a single answer over MCP. An interactive terminal view can
also have a different daemon command. A notification in the reference
describes its fields. It does not subscribe the client to events.
<!-- source: cmd/ze/hub/command_meta.go -- buildCommandMeta -->
<!-- source: internal/component/command/surface.go -- AnswerSurface, answerView -->
<!-- source: internal/component/mcp/streamable_tools.go -- dispatchMethod -->

## Where read access ends

An assistant with only `mcp.read` in a secret list can inspect a BGP session
and its advertised routes. If the operator asks it to announce a missing
route, Ze refuses the change.<a id="example-ai-driven-route-announcement"></a>
The command needs `mcp.write`. An assistant that must also check the
result needs both scopes.
<!-- source: internal/component/mcp/streamable_tools.go -- checkExecuteToolScope, isCommandReadOnly, identityHasToolScope -->

For example, this policy separates a monitoring assistant from an
automation client that only sends changes. The two clients have different
secrets. The monitor cannot send an update. The sender cannot read the
route table to check it.

```ze
environment {
    mcp {
        enabled true
        auth-mode secret-list
        identity monitor {
            secret replace-with-monitor-secret
            scope [ mcp.read ]
        }
        identity sender {
            secret replace-with-sender-secret
            scope [ mcp.write ]
        }
    }
}
```
<!-- source: internal/component/mcp/yang/ze-mcp-conf.yang -- identity, scope -->
<!-- source: internal/component/mcp/streamable_tools.go -- checkCommandScope, requiredScopeForReadOnly -->

This distinction also applies to a command that starts with `show`. For
example, a pipe that saves the answer to a file changes the router's
filesystem. Ze checks the complete command before it runs, even when
the client supplied the command as a set of typed arguments.
<!-- source: internal/component/mcp/streamable_tools.go -- resolveToolCall, checkCommandScope, chainSaves -->

The guide shows [how to announce and withdraw a route in a lab](../../guides/mcp/overview/index.md#announce-and-withdraw-a-lab-route)
and [how to limit each identity](../../guides/mcp/overview/index.md#authentication).

## Protocol (2026-07-28)

Ze accepts one revision of MCP over Streamable HTTP. Each request carries
its own credentials and client capabilities. A client can send a single
request without opening a session. Ze checks every request, but it
validates OAuth tokens locally. Revoking a token at its issuer does not
immediately stop its use on the router.
<!-- source: internal/component/mcp/streamable.go -- ProtocolVersion, supportedProtocolVersions, handlePOST, authenticate -->
<!-- source: internal/component/mcp/meta.go -- parseRequestMeta -->

A client can still hold a conversation with the operator. If a command is
missing, a client that supports [form input](../../guides/mcp/elicitation/index.md)
can receive a question in the result and retry with the answer. For a
[background task](../../guides/mcp/tasks/index.md), the client receives a handle and
polls for the result. In both cases the client sends the next request.
<!-- source: internal/component/mcp/mrtr.go -- inputRequiredForMissingCommand, elicitationFormSupported -->
<!-- source: internal/component/mcp/streamable_tools.go -- callTool, createTask, tasksGet -->

### Client compatibility

A client that requires the older `initialize` handshake cannot connect.
The [client verification record](https://github.com/ze-software/ze/blob/main/docs/contributing/mcp-client-verification.md#results)
lists the versions tried. On 2026-11-11, Claude Code 2.1.322 called
`ze_reference`. Codex 0.167.1 used the earlier handshake.
<!-- source: internal/component/mcp/headers.go -- initializeEraError -->
<!-- source: docs/contributing/mcp-client-verification.md -- Results -->

### Cacheable results

A client can reuse the tool list for one minute. A configuration reload
can remove a tool during that minute. Refresh the list if a call fails
after a reload. Cache entries are private to the caller. The
[cache lifetimes](../../guides/mcp/overview/index.md#result-caching) distinguish
live data from embedded files.
<!-- source: internal/component/mcp/caching.go -- cacheTTLByMethod, cacheScopePrivate, stampCacheHints -->

### MCP Apps

A host that supports MCP Apps can display an embedded panel alongside
a tool. Ze includes a panel link when the host declares support for
the panel's HTML format. Other hosts can call the same tool without
displaying the panel.
<!-- source: internal/component/mcp/apps.go -- clientSupportsUIApps, gateUIMeta -->
<!-- source: internal/component/mcp/tools.go -- groupUIResource -->

### Resources

A resource lets a client read data by URI. For example, `ze://diagnostics`
returns the same live JSON snapshot as `show system diagnostics` and requires
the same command scope. A `ui://` resource contains an embedded file.
Reading these resources does not require MCP Apps support.
<!-- source: internal/component/mcp/resources.go -- resourcesList, resourcesRead, readDiagnosticsResource -->

## Testing

The [MCP test client](../../guides/mcp/overview/index.md#testing) can compare the
result of a generated tool with the same command sent as text. It can
also measure the tool list and exercise protocol errors without an AI
assistant.
<!-- source: internal/test/cli/cmd_mcp.go -- directive, sizeDirective, probeDirective -->
<!-- source: test/plugin/mcp-derived-tool-pipe-list.ci -- generated and text forms of the route count -->
