# Behavioral Anomaly Detection and Shaping (internal/plugins/anomaly)

Owns Ze's behavioral anomaly security chain: report-only EWMA anomaly detection over `trafficfeature` facts (`detect`), shadow-first per-source firewall shaping response (`shape`), and bounded incident lifecycle observation (`observe`), together with each sub-plugin's configuration and command YANG schemas. Does not own feature extraction (`internal/component/trafficfeature`), the shared event contract (`internal/core/anomalyevent`), or volumetric DDoS detection (`internal/plugins/ddos`).

## Primary design document (read first)

- `docs/architecture/anomaly/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/system-plugins.md` | Edge-tier plugin placement, EventBus boundaries, and verification gates |
| `docs/architecture/anomaly/anomaly-1-detect.md` | Report-only EWMA baselines, entity kinds, and scoring rules |
| `docs/architecture/anomaly/anomaly-2-shape.md` | Shadow-first autonomous responder and firewall table translation |
| `docs/architecture/anomaly/anomaly-3-observe.md` | Bounded incident lifecycle ring and `show anomaly observe` surface |
| `docs/architecture/anomaly/anomaly-4-interop-harness.md` | In-process test composition seam and end-to-end harness |
| `docs/architecture/traffic/traffic-analysis-layers.md` | Separation between traffic feature facts and anomaly judgment |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Firewall table reservation and lifecycle rules for `anomaly/shape` |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check and diagnostic code registration conventions |
| `docs/guide/anomaly.md` | Operator-facing behavioral anomaly configuration and commands |
| `ai/rules/plugins.md` | Plugin self-containment, declaration, and process-boundary obligations |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `detect` | Report-only behavioral anomaly detector reading `trafficfeature` snapshots, scoring entities, and serving `show anomaly` |
| `detect/cmd/yang` | Embeds and registers the anomaly-detection command YANG schema module |
| `detect/yang` | Embeds and registers the anomaly-detection configuration YANG schema module |
| `observe` | Bounded behavioral anomaly incident lifecycle store, sweep worker, and `show anomaly observe` command |
| `observe/cmd/yang` | Embeds and registers the `ze-anomaly-observe-cmd` YANG command schema module |
| `observe/yang` | Embeds and registers the `ze-anomaly-observe-conf` YANG configuration schema module |
| `shape` | Shadow-first autonomous anomaly responder translating anomalous source entities into firewall tables |
| `shape/cmd/yang` | Embeds and registers the anomaly-shaping command YANG schema module |
| `shape/yang` | Embeds and registers the anomaly-shaping configuration YANG schema module |
