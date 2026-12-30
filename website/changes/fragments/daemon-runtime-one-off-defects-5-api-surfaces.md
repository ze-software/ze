---
spec: daemon-runtime-one-off-defects-5-api-surfaces
topic: MCP
feature: mcp-integration
pages: none: internal architecture documentation and feature defect review updated; published user guides remain accurate.
compare: none: comparison tables remain accurate without changes.
checked: docs/features/mcp-integration.md, website/compare/nos/management.md, website/faq/faq.md, website/project/index.md
---

## Before

Consecutive MCP `tools/list` responses could vary in serialized JSON byte order across requests when Go map iteration order changed in command-metadata extraction or tool schema generation, breaking client and prompt caching even when no registered command had changed. During MCP server startup, clients polling `tools/list` before the listener printed its ready line could race startup readiness. <!-- doc-links: ignore (tools/list is an MCP JSON-RPC method name, not a repository path) -->

## After

The command-metadata and MCP tool generation paths iterate map keys and sort derived parameter and group slices canonically (preserving YANG leaf declaration order within each command's parameters and keeping `action` first in multi-action `required` arrays), so `tools/list` returns byte-identical JSON across repeated calls for an unchanged command set. The MCP startup path wires the dispatcher and command lister into the Streamable HTTP server before binding listeners and printing the listening readiness line, serving `ze_execute` and all derived tools on the first accepted `tools/list` request. <!-- doc-links: ignore (tools/list is an MCP JSON-RPC method name, not a repository path) -->

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
