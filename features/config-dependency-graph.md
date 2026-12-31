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
| Doc review | 2026-12-31: `graphAnswer` and `graphBytesAnswer` still prune inactive nodes and encode the graph as JSON, as the guide says; the description now says so. |
| Defect review | 2026-10-07: no open spec or journal row found naming config graph |

## Description

`ze config graph` prints the dependency relationships of a configuration as a JSON graph.
