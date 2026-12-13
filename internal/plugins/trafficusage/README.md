# Traffic Usage eBPF Accounting Plugin (`internal/plugins/trafficusage`)

Owns the `traffic-usage` system plugin: pure-Go assembled eBPF TCX programs (`github.com/cilium/ebpf` `asm.Instructions`, zero C/clang/.o artifacts on disk) for per-(port, protocol) and opt-in per-IP IPv4/IPv6 byte accounting on operator-selected interfaces, Prometheus metrics export, `show traffic usage` command handling, doctor checks, and YANG schemas augmenting `traffic/usage`. Does not modify or drop packets, and does not own shared `trafficstat` aggregation (`internal/component/trafficstat`) or sampled flow export (`internal/plugins/flowexport`).

## Primary design document (read first)

- `docs/architecture/traffic/traffic-usage.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and YANG config transaction contracts |
| `ai/doors/system-plugins.md` | System-plugin lifecycle, dependencies (`interface`), and command ownership |
| `docs/architecture/traffic/traffic-usage-monitor.md` | Shared `trafficstat` aggregation layer consuming traffic usage metrics |
| `docs/architecture/traffic/traffic-analysis-layers.md` | Separation between traffic measurement facts and DDoS/anomaly verdicts |
| `docs/architecture/observation-feed.md` | Observation feed contract published from `monitor.go` |
| `docs/architecture/config/yang-config-design.md` | YANG augmentation under the shared `traffic` container |
| `docs/architecture/api/commands.md` | `show traffic usage` registration, column order, and `\| limit name` narrowing |
| `docs/guide/traffic-usage.md` | Operator configuration, metrics, and show output reference |
| `ai/digests/observation-telemetry.md` | End-to-end traffic observation and telemetry flow |
| `ai/patterns/plugin.md` | Plugin registration and file layout pattern |
| `ai/rules/platform-linux.md` | Linux eBPF TCX attachment, non-Linux stubs, and QEMU `BPF_PROG_TEST_RUN` testing |

## Packages here

- `.` -- `traffic-usage` plugin registration, pure-Go eBPF program assembly (`program_linux.go`), TCX attachment/stub, config parsing, polling monitor, Prometheus metrics, `show traffic usage` handler, and doctor checks.
- `yang` -- Embeds and registers the compiled `ze-traffic-usage-cmd` and `ze-traffic-usage-conf` YANG schema modules.
