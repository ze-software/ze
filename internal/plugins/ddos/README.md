# Volumetric DDoS Detection and Mitigation (internal/plugins/ddos)

Owns Ze's volumetric DDoS detection and auto-mitigation plugin suite: two-stage rate and characterization detector (`detect`), on-host nftables drop responder (`local`), upstream BGP FlowSpec/RTBH responder with leak-probe state machine (`flowspec`), bounded incident store (`observe`), and Flowtriq cloud reporter (`flowtriq`), together with each sub-plugin's configuration and command YANG modules. Does not own the shared event contract (`internal/core/ddosevent`), behavioral anomaly detection (`internal/plugins/anomaly`), or BGP FlowSpec wire encoding (`internal/core/bgp/nlri`).

## Primary design document (read first)

- `docs/architecture/ddos/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and EventBus contracts |
| `ai/doors/system-plugins.md` | Edge-tier plugin placement, SDK lifecycle, and verification gates |
| `ai/digests/flow-ddos.md` | End-to-end flow from telemetry/counters through DDoS detection to mitigation |
| `docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md` | Two-stage DDoS detection and auto-mitigation architecture and package roles |
| `docs/architecture/ddos/cp-survival-5-detect-5-characterization.md` | Stage 2 victim resolution, attack classification, and local vs upstream split |
| `docs/architecture/ddos/ddos-detect-enhancements.md` | Bandwidth trigger, baseline persistence across restarts, and confidence scoring |
| `docs/architecture/traffic/traffic-analysis-layers.md` | Separation between traffic telemetry facts and volumetric DDoS judgment |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Firewall table reservation and lifecycle rules for `ddos/local` |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check and diagnostic code registration for detector and responders |
| `docs/guide/ddos-mitigation.md` | Operator-facing DDoS detection, local drop, and FlowSpec mitigation workflows |
| `docs/integrations/flowtriq-api.md` | Flowtriq cloud reporting API contract used by `ddos/flowtriq` |
| `ai/rules/plugins.md` | Plugin self-containment and independent removability rules |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `detect` | Two-stage DDoS detector, rolling baseline with poisoning guards and persistence, Stage-2 characterization, metrics, and doctor checks |
| `detect/yang` | Embeds and registers the DDoS-detection configuration YANG schema module |
| `flowspec` | Upstream BGP FlowSpec/RTBH responder, vector-to-FlowSpec translation, leak-probe state machine, doctor checks, and `show ddos flowspec` |
| `flowspec/cmd/yang` | Embeds and registers the `ze-ddos-flowspec-cmd` YANG command schema module |
| `flowspec/yang` | Embeds and registers the `ze-ddos-flowspec-conf` YANG configuration schema module |
| `flowtriq` | Flowtriq cloud API client and DDoS event reporter |
| `flowtriq/yang` | Embeds and registers the `ze-ddos-flowtriq-conf` YANG configuration schema module |
| `local` | On-host nftables drop responder, vector-to-firewall term translation, table reservation, and `show ddos local` |
| `local/cmd/yang` | Embeds and registers the `ze-ddos-local-cmd` YANG command schema module |
| `local/yang` | Embeds and registers the `ze-ddos-local-conf` YANG configuration schema module |
| `observe` | Bounded DDoS incident lifecycle store and `show ddos` command surface |
| `observe/cmd/yang` | Embeds and registers the `ze-ddos-cmd` YANG command schema module |
| `observe/yang` | Embeds and registers the `ze-ddos-observe-conf` YANG configuration schema module |
