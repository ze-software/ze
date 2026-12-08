---
spec: plugin-smoke-run
topic: Plugins
---

## Before

`show system subsystem list` and `system subsystem list` returned subsystem
names, stages, running flags, and command counts. Neither command showed
whether a plugin ran inside the daemon or in a separate process. Neither
command showed the OS PID of a forked plugin.

When a plugin callback panicked in the SDK bridge, recovery dropped the panic
value and stack trace. Four plugin-boundary recovery sites wrote no crash
record. A forked plugin that exited with a non-zero status logged no warning.

## After

`show system subsystem list` and `system subsystem list` now include
`process-mode` (`internal` or `external`) on every row. Forked rows also
include `pid` when the child process has a live OS PID. Both commands share one
builder across CLI, SSH, web, REST, gRPC, and MCP.

Recovered panics at SDK bridge callbacks, source-policy workers, plugin
delivery loops, and engine event subscribers now keep the panic value. Each
site logs the stack trace at error level and writes a recovered-panic crash
record in the crash directory. Forked plugins that exit non-zero now log a
`doctor-plugin-crashed` warning matching in-daemon plugins.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
