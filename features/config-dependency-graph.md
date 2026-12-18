# Config Dependency Graph

## Meta

| Field | Value |
|-------|-------|
| Name | Config Dependency Graph |
| Kind | daemon |
| Subsystem | config-cli |
| Scope | complete |
| Level | experimental |
| Components | internal/component/config/cli/cmd_graph.go |
| Real-path tests | test/parse/cli-config-graph.ci |
| Docs | docs/features/configuration.md |
| Doc review | 2026-11-29: The level is experimental under the first-release ruling that only BGP and BMP are Supported (`ai/META-DECISIONS-SITUATIONAL.md`, "Release scope and spec planning"). The 2026-11-28 review stands: `graphAnswer` and `graphBytesAnswer` parse the supplied configuration, prune inactive nodes and serialize a graph. A caller with external plugin declarations asks the daemon through `graphAsking`. |
| Defect review | 2026-10-07: no open spec or journal row found naming config graph |

## Description

`ze config graph` visualizes config dependency relationships.
