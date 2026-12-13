# API and IPC Architecture

Parent: [Architecture Documentation](../README.md)

Contracts and wire formats for Ze's API surfaces, plugin IPC protocol, and text and JSON encodings.

| Document | Summary |
|----------|---------|
| [architecture.md](architecture.md) | Command input and encoding rules across REST, gRPC, MCP, and HTML forms |
| [birdwatcher-compat.md](birdwatcher-compat.md) | Normative specification of Ze's Birdwatcher-compatible Looking Glass JSON API |
| [capability-contract.md](capability-contract.md) | Plugin capability-declaration contract and RFC-scoped config-key rules |
| [commands.md](commands.md) | API command reference for ExaBGP compatibility |
| [ipc_protocol.md](ipc_protocol.md) | Canonical specification for Ze inter-process communication |
| [json-format.md](json-format.md) | Ze JSON output format for plugin communication |
| [process-protocol.md](process-protocol.md) | Plugin process protocol, `EmitEvent`, and `EmitEventApplied` lifecycle semantics |
| [text-coverage.md](text-coverage.md) | Coverage of the text format across message types, attributes, and NLRI families |
| [text-format.md](text-format.md) | High-performance text IPC encoding used on the route-server hot path |
| [text-parser.md](text-parser.md) | Route-server text parser architecture and shared tokenization |
| [update-syntax.md](update-syntax.md) | Text and wire (hex and base64) UPDATE command syntax |
| [wire-format.md](wire-format.md) | Line-framed UTF-8 IPC wire format rules |
