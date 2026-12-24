# Developers

The public plugin SDK lets you extend Ze. These pages explain how plugins communicate with the daemon and how to contribute a change to the project.

## Build extensions

- [Write your first plugin](plugins/). Run a Python plugin, change the output of a CLI command and verify it from a second terminal. You can also [run the same commands in Go](plugins/#use-the-go-sdk).
- [Watch a BGP session](plugins/#watch-a-bgp-session). Log a peer coming up and the route it announces in Go or Python.
- [Write a route filter](plugins/handlers/#route-filters). Change local preference from 100 to 200 and check the received route.
- [Protocol](plugins/protocol/): connect a plugin to the daemon and manage its startup and shutdown.
- [Configuration schemas](plugins/schema/): define plugin configuration with YANG.
- [Handlers](plugins/handlers/): receive events and implement plugin behavior.
- [Commands](plugins/commands/): add commands to CLI, web, API, gRPC, and MCP.
- [Metrics](plugins/metrics/): publish operational measurements.
- [Plugin testing](plugins/testing/): test plugin registration and behavior while Ze runs.
<!-- source: pkg/plugin/sdk/sdk.go -- NewFromEnv, Plugin.Run -->
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnConfigure, OnEvent, OnExecuteCommand, OnFilter -->
<!-- source: pkg/plugin/sdk/metrics.go -- MetricsPublisher -->
<!-- source: pkg/plugin/rpc/types.go -- DeclareRegistrationInput, CommandDecl, SchemaDecl -->

## Contribute to Ze

- [Developer setup](../contribute/developer-setup/): build, test, and debug the source tree.
- [Contributor guide](../../../contribute/guide/): prepare and submit a change.
- [Contributor testing](../contribute/testing/): choose tests that exercise the behavior you changed.
- [RFC implementation guide](../contribute/rfc-implementation-guide/): implement and verify a standard.
- [Documentation testing](../contribute/documentation-testing/): keep examples tied to executable evidence.
- [Style guide](../../../style-guide/): follow the website's visual and content conventions.
